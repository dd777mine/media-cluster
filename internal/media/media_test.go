package media

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mediacluster/internal/queue"
)

var found = sync.OnceValues(func() (Tools, []Card) {
	t, err := FindTools(".")
	if err != nil {
		return t, nil
	}
	return t, t.Cards(context.Background())
})

func setup(t *testing.T) Encoder {
	t.Helper()
	tools, cards := found()
	if _, err := exec.LookPath("nvidia-smi"); err == nil && tools.FFprobe != "" && len(cards) == 0 {
		t.Fatal("видеокарта есть, но пробное кодирование не прошло")
	}
	if len(cards) == 0 {
		t.Skip("нет ffmpeg или подходящей видеокарты")
	}
	return Encoder{tools, cards[0]}
}

// clip делает короткий простой ролик.
func clip(t *testing.T, e Encoder, name string, args ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	a := append([]string{"-v", "error", "-y"}, args...)
	if b, err := exec.Command(e.Tools.FFmpeg, append(a, p)...).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	return p
}

var pic = []string{"-f", "lavfi", "-i", "testsrc2=s=1280x720:r=60:d=4"}
var x264 = []string{"-c:v", "libx264", "-preset", "ultrafast", "-crf", "10"}

func join(l ...[]string) (r []string) {
	for _, x := range l {
		r = append(r, x...)
	}
	return
}

func do(t *testing.T, e Encoder, p Params, in string) (Result, string, error) {
	t.Helper()
	before, _ := os.ReadFile(in)
	out := in + ".part"
	n := 0
	r, err := e.Compress(context.Background(), p, in, out, func(queue.Progress) { n++ })
	if after, _ := os.ReadFile(in); !bytes.Equal(before, after) {
		t.Fatal("оригинал изменился")
	}
	if err == nil && !r.Kept && n == 0 {
		t.Error("хода работы не видно")
	}
	return r, out, err
}

func TestПресеты(t *testing.T) {
	e := setup(t)
	src := clip(t, e, "a.mp4", join(pic, []string{"-f", "lavfi", "-i", "sine=d=4"}, x264, []string{"-c:a", "aac", "-metadata", "creation_time=2024-07-04T12:14:17.000000Z"})...)
	b, _ := os.ReadFile(src)
	for name, p := range Presets {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := filepath.Join(t.TempDir(), "a.mp4")
			os.WriteFile(in, b, 0o644)
			r, _, err := do(t, e, p, in)
			if err != nil {
				t.Fatal(err)
			}
			if r.Kept || r.Out.Size >= r.In.Size || r.Out.Codec != p.Codec || r.Out.Created != "2024-07-04T12:14:17.000000Z" || r.Note != "" {
				t.Errorf("%+v", r)
			}
			if p.Turbo && (r.Out.FPS < 29 || r.Out.FPS > 31) {
				t.Errorf("турбо: %.1f кадров", r.Out.FPS)
			}
		})
	}
}

func TestОсобыеФайлы(t *testing.T) {
	e := setup(t)
	my := Presets["мой"]
	t.Run("две дорожки звука, mkv", func(t *testing.T) {
		t.Parallel()
		r, _, err := do(t, e, my, clip(t, e, "a.mkv", join(pic, []string{"-f", "lavfi", "-i", "sine=d=4", "-f", "lavfi", "-i", "sine=f=900:d=4", "-map", "0", "-map", "1", "-map", "2"}, x264, []string{"-c:a:0", "aac", "-c:a:1", "ac3"})...))
		if err != nil || strings.Join(r.Out.Audio, ",") != "aac,aac" {
			t.Error(r.Out, err)
		}
	})
	t.Run("вертикальное с телефона", func(t *testing.T) {
		t.Parallel()
		flat := clip(t, e, "f.mp4", join(pic, x264)...)
		in := clip(t, e, "r.mp4", "-display_rotation", "90", "-i", flat, "-c", "copy")
		for _, p := range []Params{my, Presets["турбо"], {CQ: 31, Preset: "p4", Codec: "hevc", Audio: "copy", Height: 480}} {
			r, _, err := do(t, e, p, in)
			if err != nil || r.In.Rotation == 0 || r.Out.Height <= r.Out.Width {
				t.Errorf("%+v %v", r, err)
			}
			if p.Height > 0 && r.Out.Width != p.Height {
				t.Errorf("меньшая сторона %d вместо %d", r.Out.Width, p.Height)
			}
		}
	})
	t.Run("10 бит HEVC", func(t *testing.T) {
		t.Parallel()
		in := clip(t, e, "a.mp4", join(pic, []string{"-c:v", "libx265", "-preset", "ultrafast", "-crf", "8", "-pix_fmt", "yuv420p10le", "-x265-params", "log-level=error"})...)
		r, _, err := do(t, e, my, in)
		if err != nil || !strings.Contains(r.Out.PixFmt, "10") {
			t.Error(r.Out, err)
		}
		if _, _, err = do(t, e, Presets["h264"], in); err != nil {
			t.Error("в H.264:", err)
		}
	})
	t.Run("AV1 уже сжат", func(t *testing.T) {
		t.Parallel()
		in := clip(t, e, "a.mkv", "-f", "lavfi", "-i", "color=c=gray:s=640x360:d=4", "-c:v", "libsvtav1", "-preset", "12")
		r, _, err := do(t, e, my, in)
		if err != nil || !r.Kept || r.Out.Codec != "av1" {
			t.Error(r, err)
		}
	})
	t.Run("сжатие не выигрывает", func(t *testing.T) {
		t.Parallel()
		in := clip(t, e, "a.mp4", "-f", "lavfi", "-i", "testsrc2=s=320x240:r=30:d=4", "-c:v", "libx264", "-preset", "veryslow", "-crf", "51")
		r, out, err := do(t, e, Presets["максимум"], in)
		if err != nil || !r.Kept {
			t.Fatal(r, err)
		}
		a, _ := os.ReadFile(in)
		if b, _ := os.ReadFile(out); !bytes.Equal(a, b) {
			t.Error("вместо оригинала что-то другое")
		}
	})
	t.Run("битые", func(t *testing.T) {
		t.Parallel()
		for name, b := range map[string][]byte{"пустой.mp4": nil, "мусор.mp4": bytes.Repeat([]byte("не видео "), 1000)} {
			in := filepath.Join(t.TempDir(), name)
			os.WriteFile(in, b, 0o644)
			if _, _, err := do(t, e, my, in); err == nil || !strings.Contains(err.Error(), "битый") {
				t.Error(name, err)
			}
		}
	})
	t.Run("отмена", func(t *testing.T) {
		t.Parallel()
		in := clip(t, e, "a.mp4", join([]string{"-f", "lavfi", "-i", "testsrc2=s=1920x1080:r=60:d=12"}, x264)...)
		ctx, stop := context.WithCancel(context.Background())
		begin := time.Now()
		_, err := e.Compress(ctx, Presets["максимум"], in, in+".part", func(queue.Progress) { begin = time.Now(); stop() })
		if err == nil || time.Since(begin) > 2*time.Second {
			t.Error("отмена", time.Since(begin), err)
		}
	})
}

func TestНастройки(t *testing.T) {
	for _, s := range []string{`{}`, `{"cq":28,"preset":"p9","codec":"hevc","audio":"copy"}`, `{"cq":99,"preset":"p4","codec":"hevc","audio":"copy"}`, `{"cq":28,"preset":"p4","codec":"x -y","audio":"copy"}`} {
		if _, err := Parse(json.RawMessage(s)); err == nil {
			t.Error("принято", s)
		}
	}
}
