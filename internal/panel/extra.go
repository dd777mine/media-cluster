package panel

// Настройки ПК, слежение за папками и проба на 20 секунд.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"mediacluster/internal/asr"
	"mediacluster/internal/intake"
	"mediacluster/internal/media"
	"mediacluster/internal/proc"
	"mediacluster/internal/queue"
	"mediacluster/internal/settings"
	"mediacluster/internal/window"
)

func (p *Panel) settings() settings.Settings {
	s := settings.Load(p.dir)
	intake.Use(s.OutDir, s.Suffix)
	return s
}

// asrJob — ход скачивания распознавания.
type asrJob struct {
	sync.Mutex
	busy bool
	pct  int
	err  string
}

func (p *Panel) asrState() any {
	p.asr.Lock()
	defer p.asr.Unlock()
	return map[string]any{"installed": asr.Installed(p.dir), "can": asr.CanInstall(), "busy": p.asr.busy, "pct": p.asr.pct, "error": p.asr.err}
}

func (p *Panel) extraRoutes() {
	call(p, "asrstate", func(context.Context, none) (any, error) { return p.asrState(), nil })
	call(p, "asrinstall", func(context.Context, none) (any, error) {
		if !asr.CanInstall() {
			return nil, errors.New("на этом ПК нет видеокарты NVIDIA: субтитры посчитает другой ПК кластера")
		}
		p.asr.Lock()
		start := !p.asr.busy
		if start {
			p.asr.busy, p.asr.pct, p.asr.err = true, 0, ""
		}
		p.asr.Unlock()
		if start {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
				defer cancel()
				err := asr.Install(ctx, p.dir, func(n int) { p.asr.Lock(); p.asr.pct = n; p.asr.Unlock() })
				p.asr.Lock()
				defer p.asr.Unlock()
				p.asr.busy = false
				if err != nil {
					p.asr.err = err.Error()
				}
			}()
		}
		return p.asrState(), nil
	})
	call(p, "settings", func(context.Context, none) (any, error) { return p.settings(), nil })
	call(p, "setsettings", func(_ context.Context, in settings.Settings) (any, error) {
		in.Watch = p.settings().Watch // папки меняются своими командами
		if err := in.Save(p.dir); err != nil {
			return nil, err
		}
		return p.settings(), nil
	})
	call(p, "watchadd", func(_ context.Context, in settings.Watch) (any, error) {
		path := strings.TrimSpace(in.Path)
		if path == "" {
			l, err := window.Pick(true)
			if err != nil || len(l) == 0 {
				return p.settings(), err
			}
			path = l[0]
		}
		path, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		if st, err := os.Stat(path); err != nil || !st.IsDir() {
			return nil, errors.New("такой папки нет")
		}
		s := p.settings()
		s.Watch = slices.DeleteFunc(s.Watch, func(w settings.Watch) bool { return strings.EqualFold(w.Path, path) })
		in.Path = path
		s.Watch = append(s.Watch, in)
		if err := s.Save(p.dir); err != nil {
			return nil, err
		}
		return s, nil
	})
	call(p, "watchdel", func(_ context.Context, in settings.Watch) (any, error) {
		s := p.settings()
		s.Watch = slices.DeleteFunc(s.Watch, func(w settings.Watch) bool { return w.Path == in.Path })
		return s, s.Save(p.dir)
	})
	call(p, "trial", func(ctx context.Context, in pathsReq) (any, error) { return p.trial(ctx, in) })
	call(p, "trialopen", func(_ context.Context, in struct{ What string }) (any, error) {
		name := "before.mp4"
		if in.What == "after" {
			name = "after.mp4"
		}
		f := filepath.Join(p.dir, "trial", name)
		if _, err := os.Stat(f); err != nil {
			return nil, errors.New("сначала сделай пробу")
		}
		return none{}, proc.Open(f)
	})
}

// trial вырезает 20 секунд из середины первого видео и сжимает их. Оригинал только читается.
func (p *Panel) trial(ctx context.Context, in pathsReq) (any, error) {
	p.trialMu.Lock()
	defer p.trialMu.Unlock()
	p.settings()
	found, err := intake.Collect(in.Paths, p.prefs().excluded, true)
	if err != nil {
		return nil, err
	}
	if len(found.Files) == 0 {
		return nil, errors.New("подходящих видео нет")
	}
	src := found.Files[0].Path
	exe, _ := os.Executable()
	tools, err := media.FindTools(filepath.Dir(exe), filepath.Join(p.dir, "tools"))
	if err != nil {
		return nil, err
	}
	cards := tools.Cards(ctx)
	if len(cards) == 0 {
		return nil, errors.New("на этом ПК нет подходящей видеокарты, пробу делать не на чем")
	}
	info, err := tools.Probe(ctx, src)
	if err != nil {
		return nil, fmt.Errorf("не читается как видео: %w", err)
	}
	dir := filepath.Join(p.dir, "trial")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	before, after := filepath.Join(dir, "before.mp4"), filepath.Join(dir, "after.mp4")
	os.Remove(before) // свои же файлы прошлой пробы
	os.Remove(after)
	from := max(0, info.Duration/2-10)
	c := exec.CommandContext(ctx, tools.FFmpeg, "-v", "error", "-nostdin", "-ss", fmt.Sprintf("%.2f", from), "-t", "20", "-i", src,
		"-map", "0:v:0", "-map", "0:a?", "-c", "copy", "-y", before)
	proc.Child(c)
	if b, err := c.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("не вышло вырезать кусок: %s", strings.TrimSpace(string(b)))
	}
	start := time.Now()
	r, err := media.Encoder{Tools: tools, Card: cards[0]}.Compress(ctx, in.Params, before, after, func(queue.Progress) {})
	if err != nil {
		return nil, err
	}
	a, err := os.Stat(before)
	if err != nil {
		return nil, err
	}
	b, err := os.Stat(after)
	if err != nil {
		return nil, err
	}
	full := found.Files[0].Size
	return map[string]any{"name": filepath.Base(src), "before": a.Size(), "after": b.Size(), "full": full,
		"estimate": int64(float64(full) * float64(b.Size()) / float64(max(a.Size(), 1))), "seconds": time.Since(start).Seconds(), "note": r.Note}, nil
}
