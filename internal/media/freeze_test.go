package media

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"mediacluster/internal/agent"
	"mediacluster/internal/queue"
)

// На паузе ffmpeg действительно стоит, а после неё даёт целый файл.
func TestПауза(t *testing.T) {
	e := setup(t)
	in := clip(t, e, "a.mp4", join([]string{"-f", "lavfi", "-i", "testsrc2=s=1920x1080:r=60:d=25"}, x264)...)
	var stop atomic.Bool
	var frames atomic.Int64
	go func() {
		for frames.Load() == 0 {
			time.Sleep(20 * time.Millisecond)
		}
		stop.Store(true)
		time.Sleep(3 * time.Second)
		stop.Store(false)
	}()
	var last time.Time
	gap := time.Duration(0)
	r, err := e.Compress(agent.WithFreeze(context.Background(), &stop), Presets["максимум"], in, filepath.Join(t.TempDir(), "b.mp4"), func(q queue.Progress) {
		if !last.IsZero() {
			gap = max(gap, time.Since(last))
		}
		last = time.Now()
		if q.FPS > 0 {
			frames.Add(1)
		}
	})
	if err != nil || r.Kept {
		t.Fatal(r, err)
	}
	if gap < 1500*time.Millisecond {
		t.Errorf("пауза не остановила работу: самый длинный перерыв %v", gap)
	}
	if r.FPS <= 0 || r.Max < r.FPS {
		t.Errorf("скорость не измерена: %+v", r)
	}
}
