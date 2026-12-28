package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"mediacluster/internal/agent"
	"mediacluster/internal/asr"
	"mediacluster/internal/fsx"
	"mediacluster/internal/guard"
	"mediacluster/internal/intake"
	"mediacluster/internal/media"
	"mediacluster/internal/proc"
	"mediacluster/internal/queue"
	"mediacluster/internal/settings"
	"mediacluster/internal/wire"
)

type addOptions struct {
	preset, cq  string
	hold, check bool
}

func (o *addOptions) flags(f *flag.FlagSet) {
	f.StringVar(&o.preset, "preset", "мой", "набор настроек")
	f.StringVar(&o.cq, "cq", "", "качество: меньше число, лучше картинка")
	f.BoolVar(&o.hold, "hold", false, "добавить, но не начинать")
	f.BoolVar(&o.check, "check", false, "только для полигона: проверочная работа")
}

func (o addOptions) params() (media.Params, error) {
	p, ok := media.Presets[strings.ToLower(o.preset)]
	if !ok {
		return p, fmt.Errorf("нет набора %q", o.preset)
	}
	if o.cq != "" {
		v, err := strconv.ParseFloat(strings.ReplaceAll(o.cq, ",", "."), 64)
		if err != nil {
			return p, fmt.Errorf("качество %q — не число", o.cq)
		}
		p.CQ = v
	}
	return p, p.Check()
}

func videoCards(ctx context.Context) ([]agent.Card, error) {
	exe, _ := os.Executable()
	t, err := media.FindTools(filepath.Dir(exe), guard.ToolsDir(dir))
	if err != nil {
		return nil, err
	}
	var l []agent.Card
	for _, c := range t.Cards(ctx) {
		name := c.Name + " #" + c.ID[max(0, len(c.ID)-4):]
		fmt.Println("[Media-Cluster] сжимает:", name)
		l = append(l, agent.Card{Name: name, Stat: c.Stat, Runners: map[string]agent.Runner{"video": media.Encoder{Tools: t, Card: c}}})
	}
	if settings.Load(dir).ASR != "" || asr.Installed(dir) {
		l = append(l, agent.Card{Name: "Речь в текст", Runners: map[string]agent.Runner{"subs": asr.Runner{FFmpeg: t.FFmpeg, Dir: dir}}})
	}
	if len(l) == 0 {
		fmt.Println("[Media-Cluster] подходящей видеокарты нет: этот ПК только отдаёт и принимает свои файлы")
	}
	return l, nil
}

func add(ctx context.Context, c *wire.Client, o addOptions, args []string) error {
	p, err := o.params()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	s := settings.Load(dir)
	intake.Use(s.OutDir, s.Suffix)
	found, err := intake.Collect(args, nil, o.check)
	if err != nil {
		return err
	}
	kind := "video"
	if o.check {
		kind, raw = "check", nil
	}
	n, skip, err := intake.Submit(ctx, c, dir, kind, raw, !o.hold, args, found)
	for _, s := range skip {
		fmt.Printf("пропущен  %s: %s\n", s.Path, s.Why)
	}
	fmt.Printf("Добавлено: %d, пропущено: %d\n", n, len(skip))
	return err
}

// runLocal сжимает без сервера, на первой подходящей карте.
func runLocal(ctx context.Context, o addOptions, args []string) error {
	p, err := o.params()
	if err != nil {
		return err
	}
	found, err := intake.Collect(args, nil, false)
	if err != nil {
		return err
	}
	files := found.Files
	proc.Bind()
	cards, err := videoCards(ctx)
	if err != nil {
		return err
	}
	if len(cards) == 0 {
		return errors.New("сжимать не на чем")
	}
	e, ok := cards[0].Runners["video"].(media.Encoder)
	if !ok {
		return errors.New("сжимать не на чем")
	}
	bad := 0
	for _, f := range files {
		if err := oneLocal(ctx, e, p, f); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			bad++
			fmt.Printf("\r%s: %v\n", f.Path, err)
		}
	}
	if bad > 0 {
		return fmt.Errorf("не вышло файлов: %d из %d", bad, len(files))
	}
	return nil
}

func oneLocal(ctx context.Context, e media.Encoder, p media.Params, f queue.New) error {
	if _, err := os.Lstat(f.Out); err == nil {
		fmt.Printf("%s: результат уже есть, пропускаю\n", f.Path)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(f.Out), 0o755); err != nil {
		return err
	}
	part := f.Out + ".mc-part"
	defer os.Remove(part)
	r, err := e.Compress(ctx, p, f.Path, part, func(q queue.Progress) {
		fmt.Printf("\r%5.1f%%  %4.0f к/с  %4.1f×   ", q.Percent, q.FPS, q.Speed)
	})
	if err != nil {
		return err
	}
	t := time.Unix(0, f.MTime)
	if err := os.Chtimes(part, t, t); err != nil {
		return err
	}
	sha, _, err := fsx.HashFile(ctx, part)
	if err != nil {
		return err
	}
	if err := fsx.Place(ctx, part, f.Out, sha, ""); err != nil {
		return err
	}
	fmt.Printf("\r%s: %s  %s\n", filepath.Base(f.Path), summary(r), r.Note)
	return nil
}

func summary(r media.Result) string {
	mb := func(n int64) string {
		return strings.Replace(strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64), ".", ",", 1)
	}
	s := fmt.Sprintf("%s → %s МБ (%.0f%%)", mb(r.In.Size), mb(r.Out.Size), 100*float64(r.Out.Size)/float64(max(r.In.Size, 1)))
	if r.Speed > 0 {
		s += fmt.Sprintf(", %.1f×", r.Speed)
	}
	return s
}
