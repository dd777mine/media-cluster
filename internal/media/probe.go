// Пакет media: сжатие видео через ffmpeg и проверка результата.
package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"mediacluster/internal/proc"
)

// Tools — где лежат ffmpeg и ffprobe.
type Tools struct{ FFmpeg, FFprobe string }

// FindTools ищет их рядом с программой и в системе.
func FindTools(near ...string) (Tools, error) {
	var t Tools
	for _, x := range []struct {
		name string
		to   *string
	}{{"ffmpeg", &t.FFmpeg}, {"ffprobe", &t.FFprobe}} {
		for _, d := range near {
			if p, err := exec.LookPath(filepath.Join(d, x.name)); err == nil && *x.to == "" {
				*x.to = p
			}
		}
		if *x.to == "" {
			p, err := exec.LookPath(x.name)
			if err != nil {
				return t, fmt.Errorf("не найден %s: положи его рядом с программой", x.name)
			}
			*x.to = p
		}
	}
	return t, nil
}

// Info — главное о видео.
type Info struct {
	Codec    string   `json:"codec"`
	Width    int      `json:"w"`
	Height   int      `json:"h"`
	PixFmt   string   `json:"pix,omitempty"`
	Rotation int      `json:"rot,omitempty"`
	FPS      float64  `json:"fps,omitempty"`
	Duration float64  `json:"dur"`
	Size     int64    `json:"size"`
	Audio    []string `json:"audio,omitempty"`
	Created  string   `json:"created,omitempty"`
}

var errNotVideo = errors.New("в файле нет видео или он повреждён")

// Probe читает сведения о файле.
func (t Tools) Probe(ctx context.Context, name string) (Info, error) {
	ctx, stop := context.WithTimeout(ctx, time.Minute)
	defer stop()
	c := exec.CommandContext(ctx, t.FFprobe, "-v", "error", "-show_format", "-show_streams", "-of", "json", name)
	proc.Prepare(c)
	b, err := c.Output()
	var in Info
	if err != nil {
		if ctx.Err() != nil {
			return in, ctx.Err()
		}
		return in, errNotVideo
	}
	var r struct {
		Format struct {
			Duration string            `json:"duration"`
			Size     string            `json:"size"`
			Tags     map[string]string `json:"tags"`
		} `json:"format"`
		Streams []struct {
			Type   string `json:"codec_type"`
			Codec  string `json:"codec_name"`
			Width  int    `json:"width"`
			Height int    `json:"height"`
			Pix    string `json:"pix_fmt"`
			Rate   string `json:"avg_frame_rate"`
			Side   []struct {
				Rotation float64 `json:"rotation"`
			} `json:"side_data_list"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return in, err
	}
	for _, s := range r.Streams {
		switch {
		case s.Type == "audio":
			in.Audio = append(in.Audio, s.Codec)
		case s.Type == "video" && in.Codec == "":
			in.Codec, in.Width, in.Height, in.PixFmt = s.Codec, s.Width, s.Height, s.Pix
			for _, d := range s.Side {
				if d.Rotation != 0 {
					in.Rotation = int(d.Rotation)
				}
			}
			if a, d, ok := strings.Cut(s.Rate, "/"); ok {
				x, _ := strconv.ParseFloat(a, 64)
				if y, _ := strconv.ParseFloat(d, 64); y > 0 {
					in.FPS = x / y
				}
			}
		}
	}
	in.Duration, _ = strconv.ParseFloat(r.Format.Duration, 64)
	in.Size, _ = strconv.ParseInt(r.Format.Size, 10, 64)
	in.Created = r.Format.Tags["creation_time"]
	if in.Codec == "" || in.Width == 0 || in.Height == 0 {
		return in, errNotVideo
	}
	return in, nil
}
