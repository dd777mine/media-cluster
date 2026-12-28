package media

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"mediacluster/internal/hub"
	"mediacluster/internal/proc"
)

type Kind string

const (
	NVIDIA Kind = "nvidia"
	AMD    Kind = "amd"
)

// Card — видеокарта, на которой сжатие проверено пробным кодированием.
type Card struct {
	ID     string // постоянный номер: UUID у NVIDIA
	Name   string
	Kind   Kind
	Simple bool   // старая карта без новых функций кодирования
	index  string // номер для ffmpeg у AMD
}

func output(ctx context.Context, wait time.Duration, name string, args ...string) (string, error) {
	ctx, stop := context.WithTimeout(ctx, wait)
	defer stop()
	c := exec.CommandContext(ctx, name, args...)
	proc.Prepare(c)
	b, err := c.CombinedOutput()
	return string(b), err
}

// Cards находит видеокарты и проверяет каждую делом, а не по названию.
func (t Tools) Cards(ctx context.Context) []Card {
	var l []Card
	out, err := output(ctx, 10*time.Second, "nvidia-smi", "--query-gpu=uuid,name", "--format=csv,noheader")
	if err == nil {
		for _, s := range strings.Split(strings.TrimSpace(out), "\n") {
			if id, name, ok := strings.Cut(strings.TrimSpace(s), ", "); ok {
				l = append(l, Card{ID: id, Name: name, Kind: NVIDIA})
			}
		}
	}
	if runtime.GOOS == "windows" {
		re := regexp.MustCompile(`Using device 1002:\w+ \((.+?)\)`)
		for i := range 8 {
			n := strconv.Itoa(i)
			out, err := output(ctx, 10*time.Second, t.FFmpeg, "-hide_banner", "-v", "verbose", "-init_hw_device", "d3d11va=g:"+n, "-f", "lavfi", "-i", "nullsrc=s=64x64", "-frames:v", "1", "-f", "null", "-")
			if err != nil {
				break
			}
			if m := re.FindStringSubmatch(out); m != nil {
				l = append(l, Card{ID: "amd-" + n, Name: m[1], Kind: AMD, index: n})
			}
		}
	}
	var good []Card
	for _, c := range l {
		if t.try(ctx, c) {
			good = append(good, c)
		} else if c.Simple = true; c.Kind == NVIDIA && t.try(ctx, c) {
			good = append(good, c)
		}
	}
	return good
}

func (t Tools) try(ctx context.Context, c Card) bool {
	ctx, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	a := c.args(Presets["мой"], Info{}, "color=s=640x360:d=0.2", os.DevNull, false)
	for i := range a { // источник — пустая картинка, а не файл
		if a[i] == "-i" {
			a = append(a[:i:i], append([]string{"-f", "lavfi"}, a[i:]...)...)
			break
		}
	}
	a = append(a[:len(a)-2], "null", "-") // вместо «mp4 файл»
	cmd := exec.CommandContext(ctx, t.FFmpeg, a...)
	c.prepare(cmd)
	return cmd.Run() == nil
}

// prepare привязывает ffmpeg к этой карте: чужие он просто не увидит.
func (c Card) prepare(cmd *exec.Cmd) {
	proc.Prepare(cmd)
	if c.Kind == NVIDIA {
		cmd.Env = append(os.Environ(), "CUDA_VISIBLE_DEVICES="+c.ID)
	}
}

// free — свободная видеопамять в МБ, -1 если узнать нельзя.
func (c Card) free(ctx context.Context) int {
	if c.Kind != NVIDIA {
		return -1
	}
	out, err := output(ctx, 10*time.Second, "nvidia-smi", "-i", c.ID, "--query-gpu=memory.free", "--format=csv,noheader,nounits")
	n, e := strconv.Atoi(strings.TrimSpace(out))
	if err != nil || e != nil {
		return -1
	}
	return n
}

// Stat читает датчики карты.
func (c Card) Stat(ctx context.Context) (l hub.CardLive) {
	if c.Kind != NVIDIA {
		return
	}
	out, err := output(ctx, 10*time.Second, "nvidia-smi", "-i", c.ID, "--query-gpu=temperature.gpu,utilization.encoder,memory.free,memory.total", "--format=csv,noheader,nounits")
	f := strings.Split(strings.TrimSpace(out), ", ")
	if err != nil || len(f) != 4 {
		return
	}
	for i, to := range []*int{&l.Temp, &l.Load, &l.Free, &l.Total} {
		*to, _ = strconv.Atoi(f[i])
	}
	return
}
