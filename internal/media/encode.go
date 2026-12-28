package media

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"mediacluster/internal/agent"
	"mediacluster/internal/proc"
	"mediacluster/internal/queue"
)

const (
	stall   = 90 * time.Second // столько ffmpeg может не двигаться
	needMB  = 800              // меньше свободной видеопамяти — не начинаем
	poorWin = 0.92             // результат почти не меньше: сжать сильнее
	extraCQ = 8
	maxCQ   = 45
)

// Result уходит в отчёт задачи.
type Result struct {
	In    Info    `json:"in"`
	Out   Info    `json:"out"`
	CQ    float64 `json:"cq,omitempty"`
	FPS   float64 `json:"fps,omitempty"`   // средний
	Max   float64 `json:"max,omitempty"`   // самый высокий за 2 секунды
	Speed float64 `json:"speed,omitempty"` // во сколько раз быстрее длительности
	Kept  bool    `json:"kept,omitempty"`  // оставлен оригинал: сжатие не выигрывает
	Note  string  `json:"note,omitempty"`
}

// Encoder сжимает видео на одной карте.
type Encoder struct {
	Tools Tools
	Card  Card
}

func busy(f string, a ...any) error { return agent.Fault{Class: queue.Busy, Err: fmt.Errorf(f, a...)} }

// Run реализует работу «video».
func (e Encoder) Run(ctx context.Context, j queue.Job, in, out string, progress func(queue.Progress)) (json.RawMessage, error) {
	p, err := Parse(j.Params)
	if err != nil {
		return nil, err
	}
	r, err := e.Compress(ctx, p, in, out, progress)
	if err != nil {
		return nil, err
	}
	return json.Marshal(r)
}

// Compress сжимает in в out и проверяет результат. in не меняется никогда.
func (e Encoder) Compress(ctx context.Context, p Params, in, out string, progress func(queue.Progress)) (Result, error) {
	var r Result
	if err := p.Check(); err != nil {
		return r, err
	}
	st, err := os.Stat(in)
	if err != nil {
		return r, err
	}
	if st.Size() < 1024 {
		return r, agent.Fault{Class: queue.Broken, Err: errors.New("битый исходник: файл пустой")}
	}
	if r.In, err = e.Tools.Probe(ctx, in); err != nil {
		if !errors.Is(err, errNotVideo) {
			return r, err
		}
		return r, agent.Fault{Class: queue.Broken, Err: fmt.Errorf("битый исходник: %w", err)}
	}
	r.In.Size = st.Size()
	if r.In.Codec == "av1" && r.In.Duration > 0 && float64(st.Size())*8/r.In.Duration < 2e6 {
		return e.keep(ctx, r, in, out, "AV1 уже сжат")
	}
	if m := e.Card.free(ctx); m >= 0 && m < needMB {
		return r, busy("мало видеопамяти: свободно %d МБ", m)
	}
	if err := e.attempt(ctx, p, &r, in, out, progress); err != nil {
		return r, err
	}
	if float64(r.Out.Size) >= poorWin*float64(r.In.Size) && p.CQ < maxCQ {
		p.CQ = math.Min(p.CQ+extraCQ, maxCQ)
		if err := e.attempt(ctx, p, &r, in, out, progress); err != nil {
			return r, err
		}
	}
	if r.Out.Size >= r.In.Size {
		return e.keep(ctx, r, in, out, "сжатие не выигрывает")
	}
	return r, nil
}

// attempt — одна попытка вместе с проверкой. Не вышло с раскодированием на карте — повтор без него.
func (e Encoder) attempt(ctx context.Context, p Params, r *Result, in, out string, progress func(queue.Progress)) error {
	hw := e.Card.Kind == NVIDIA && (r.In.Codec == "h264" || r.In.Codec == "hevc")
	for {
		begin := time.Now()
		top, avg := 0.0, 0.0
		err := e.ffmpeg(ctx, e.Card.args(p, r.In, in, out, hw), r.In, func(q queue.Progress) {
			top, avg = max(top, q.Now), q.FPS
			progress(q)
		})
		if err == nil {
			took := time.Since(begin).Seconds()
			progress(queue.Progress{Stage: "проверка", Percent: 100})
			if err = e.verify(ctx, p, r, out); err == nil {
				if avg == 0 { // ролик кончился раньше первого замера
					avg = r.Out.Duration * r.Out.FPS / took
				}
				r.FPS, r.Max = math.Round(avg), math.Round(max(top, avg))
				r.CQ, r.Speed = p.CQ, math.Round(10*r.In.Duration/took)/10
				return nil
			}
		}
		var f agent.Fault
		if ctx.Err() != nil || errors.As(err, &f) || !hw {
			return err
		}
		hw = false
	}
}

func (e Encoder) ffmpeg(ctx context.Context, args []string, in Info, progress func(queue.Progress)) error {
	// На Linux ребёнок привязан к потоку, который его создал.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	cmd := exec.CommandContext(ctx, e.Tools.FFmpeg, args...)
	e.Card.prepare(cmd)
	tail := &tailBuf{}
	cmd.Stderr = tail
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	var moved atomic.Int64
	moved.Store(time.Now().UnixNano())
	stop := make(chan struct{})
	go func() {
		proc.Awake()
		t, n := time.NewTicker(500*time.Millisecond), 0
		still := false
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
			}
			if n++; n%60 == 0 {
				proc.Awake()
			}
			if f := agent.Frozen(ctx); f != still {
				still = f
				proc.Freeze(cmd.Process, f)
			}
			if still {
				moved.Store(time.Now().UnixNano())
			}
			if time.Since(time.Unix(0, moved.Load())) > stall {
				cancel(errStall)
			}
		}
	}()
	read(pipe, in, func(p queue.Progress) { moved.Store(time.Now().UnixNano()); progress(p) })
	err = cmd.Wait()
	close(stop)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	msg := tail.last()
	low := strings.ToLower(msg)
	for _, s := range []string{"out of memory", "openencodesessionex failed", "no space left", "not enough space"} {
		if strings.Contains(low, s) {
			return busy("%s", msg)
		}
	}
	return fmt.Errorf("ffmpeg: %s", msg)
}

var errStall = errors.New("ffmpeg завис на 90 секунд")

// read разбирает ход работы. out вызывается, только если кадры действительно идут.
func read(r io.Reader, in Info, out func(queue.Progress)) {
	s := bufio.NewScanner(r)
	p := queue.Progress{Stage: "сжатие"}
	var frame, last, mark int64 = 0, -1, 0
	at := time.Now()
	for s.Scan() {
		k, v, _ := strings.Cut(s.Text(), "=")
		v = strings.TrimSpace(v)
		f, _ := strconv.ParseFloat(strings.TrimSuffix(v, "x"), 64)
		switch k {
		case "frame":
			frame = int64(f)
		case "fps":
			p.FPS = f
		case "total_size":
			p.Bytes = int64(f)
		case "speed":
			p.Speed = f
		case "out_time_us":
			if in.Duration > 0 && f > 0 {
				p.Percent = math.Min(99.9, f/1e4/in.Duration)
				p.ETA = 0
				if p.Speed > 0 {
					p.ETA = math.Max(0, (in.Duration-f/1e6)/p.Speed)
				}
			}
		case "progress":
			if frame != last {
				last = frame
				if d := time.Since(at).Seconds(); d >= 2 {
					p.Now = float64(frame-mark) / d
					at, mark = time.Now(), frame
				}
				out(p)
			}
		}
	}
	io.Copy(io.Discard, r)
}

// tailBuf хранит только конец сообщений ffmpeg.
type tailBuf struct{ b []byte }

func (t *tailBuf) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 8192 {
		t.b = append([]byte(nil), t.b[len(t.b)-4096:]...)
	}
	return len(p), nil
}

func (t *tailBuf) last() string {
	l := bytes.Split(bytes.TrimSpace(t.b), []byte("\n"))
	if len(l) > 3 {
		l = l[len(l)-3:]
	}
	if s := strings.ToValidUTF8(string(bytes.TrimSpace(bytes.Join(l, []byte("; ")))), ""); s != "" {
		return s
	}
	return "завершился без объяснения"
}

// verify проверяет, что результат полный и открывается до самого конца.
func (e Encoder) verify(ctx context.Context, p Params, r *Result, out string) error {
	o, err := e.Tools.Probe(ctx, out)
	if err != nil {
		return fmt.Errorf("проверка результата: %w", err)
	}
	st, err := os.Stat(out)
	if err != nil {
		return err
	}
	o.Size = st.Size()
	if o.Codec != p.Codec {
		return fmt.Errorf("проверка результата: кодек %s вместо %s", o.Codec, p.Codec)
	}
	if want := len(r.In.Audio); p.Audio != "none" && len(o.Audio) != want {
		return fmt.Errorf("проверка результата: дорожек звука %d вместо %d", len(o.Audio), want)
	}
	if d := math.Abs(o.Duration - r.In.Duration); r.In.Duration > 0 && d > math.Max(1, r.In.Duration*0.01) {
		return fmt.Errorf("проверка результата: длительность %.1f с вместо %.1f", o.Duration, r.In.Duration)
	}
	if err := e.decodes(ctx, out, math.Max(0, o.Duration-3)); err != nil {
		return err
	}
	r.Out, r.Note = o, ""
	if r.In.Created != "" && o.Created != r.In.Created {
		r.Note = "проверь дату съёмки"
	}
	return nil
}

func (e Encoder) decodes(ctx context.Context, name string, from float64) error {
	msg, err := output(ctx, 5*time.Minute, e.Tools.FFmpeg, "-hide_banner", "-nostdin", "-v", "error", "-ss", num(from), "-i", name, "-f", "null", "-")
	if err != nil || strings.TrimSpace(msg) != "" {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		t := tailBuf{[]byte(msg)}
		return fmt.Errorf("проверка результата: конец файла не читается: %s", t.last())
	}
	return nil
}

// keep кладёт вместо сжатого сам оригинал. Другой контейнер — переупаковка без пережатия.
func (e Encoder) keep(ctx context.Context, r Result, in, out, why string) (Result, error) {
	r.Kept, r.Note, r.CQ, r.Speed = true, "оставлен оригинал: "+why, 0, 0
	if strings.EqualFold(filepath.Ext(in), ".mp4") {
		if err := copyFile(ctx, in, out); err != nil {
			return r, err
		}
	} else if msg, err := output(ctx, time.Hour, e.Tools.FFmpeg, "-hide_banner", "-nostdin", "-y", "-v", "error", "-i", in, "-map", "0:v:0", "-map", "0:a?",
		"-map_metadata", "0", "-c", "copy", "-movflags", "+use_metadata_tags+faststart", "-f", "mp4", out); err != nil {
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		t := tailBuf{[]byte(msg)}
		return r, fmt.Errorf("%s, а в mp4 без пережатия не помещается: %s", why, t.last())
	}
	var err error
	if r.Out, err = e.Tools.Probe(ctx, out); err != nil {
		return r, err
	}
	return r, nil
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(b []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(b)
}

func copyFile(ctx context.Context, from, to string) error {
	r, err := os.Open(from)
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, ctxReader{ctx, r})
	return errors.Join(err, w.Close())
}
