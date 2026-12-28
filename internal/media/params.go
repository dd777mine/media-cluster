package media

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
)

// Params — настройки сжатия. Фиксируются в задаче при добавлении.
type Params struct {
	CQ     float64 `json:"cq"`
	Preset string  `json:"preset"`           // p1..p7 у NVIDIA
	Codec  string  `json:"codec"`            // hevc или h264
	Height int     `json:"height,omitempty"` // предел меньшей стороны, 0 — без него
	Audio  string  `json:"audio"`            // copy, 160, 128, none
	Turbo  bool    `json:"turbo,omitempty"`  // 30 кадров, быстрее всего
}

// Presets — готовые наборы.
var Presets = map[string]Params{
	"мой":      {CQ: 28.5, Preset: "p4", Codec: "hevc", Audio: "copy"},
	"качество": {CQ: 24, Preset: "p5", Codec: "hevc", Audio: "copy"},
	"баланс":   {CQ: 28, Preset: "p4", Codec: "hevc", Audio: "copy"},
	"место":    {CQ: 31, Preset: "p4", Codec: "hevc", Audio: "copy", Height: 1080},
	"h264":     {CQ: 24, Preset: "p4", Codec: "h264", Audio: "copy"},
	"максимум": {CQ: 22, Preset: "p7", Codec: "hevc", Audio: "copy"},
	"турбо":    {CQ: 29, Preset: "p2", Codec: "hevc", Audio: "copy", Turbo: true},
}

// Parse проверяет настройки, пришедшие в задаче.
func Parse(b json.RawMessage) (Params, error) {
	var p Params
	if err := json.Unmarshal(b, &p); err != nil {
		return p, errors.New("неверные настройки сжатия")
	}
	return p, p.Check()
}

func (p Params) Check() error {
	ok := p.CQ >= 1 && p.CQ <= 51 && len(p.Preset) == 2 && p.Preset[0] == 'p' && p.Preset[1] >= '1' && p.Preset[1] <= '7' &&
		(p.Codec == "hevc" || p.Codec == "h264") && (p.Height == 0 || p.Height >= 240 && p.Height <= 4320) &&
		(p.Audio == "copy" || p.Audio == "160" || p.Audio == "128" || p.Audio == "none")
	if !ok {
		return errors.New("неверные настройки сжатия")
	}
	return nil
}

func num(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// args собирает команду ffmpeg. hw — раскодировать на видеокарте.
func (c Card) args(p Params, in Info, src, dst string, hw bool) []string {
	a := []string{"-hide_banner", "-nostdin", "-y", "-v", "error", "-progress", "pipe:1", "-stats_period", "0.5"}
	full := p.Turbo && hw && c.Kind == NVIDIA && in.Rotation == 0 && p.Height == 0 // кадры не покидают карту
	if c.Kind == AMD {
		a = append(a, "-init_hw_device", "d3d11va=g:"+c.index, "-filter_hw_device", "g")
	} else if hw {
		a = append(a, "-hwaccel", "cuda")
		if full {
			a = append(a, "-hwaccel_output_format", "cuda")
		}
	}
	a = append(a, "-i", src, "-map", "0:v:0", "-map", "0:a?", "-map_metadata", "0")
	vf := ""
	if p.Height > 0 && min(in.Width, in.Height) > p.Height {
		h := p.Height
		vf = fmt.Sprintf("scale='if(gte(iw,ih),-2,%d)':'if(gte(iw,ih),%d,-2)'", h, h)
	}
	if p.Turbo && in.FPS > 30.5 {
		if vf != "" {
			vf += ","
		}
		vf += "fps=30"
	}
	if vf != "" {
		a = append(a, "-vf", vf)
	}
	if p.Codec == "h264" && !full {
		a = append(a, "-pix_fmt", "yuv420p")
	}
	switch {
	case c.Kind == AMD:
		q := strconv.Itoa(int(p.CQ + 0.5))
		a = append(a, "-c:v", p.Codec+"_amf", "-quality", "speed", "-rc", "cqp", "-qp_i", q, "-qp_p", q)
	case p.Turbo:
		a = append(a, "-c:v", p.Codec+"_nvenc", "-preset", p.Preset, "-tune", "hq", "-rc", "vbr", "-cq", num(p.CQ), "-b:v", "0", "-multipass", "disabled", "-spatial-aq", "1")
	case c.Simple:
		a = append(a, "-c:v", p.Codec+"_nvenc", "-preset", "medium", "-rc", "vbr", "-cq", num(p.CQ), "-b:v", "0", "-spatial-aq", "1")
	default:
		a = append(a, "-c:v", p.Codec+"_nvenc", "-preset", p.Preset, "-tune", "hq", "-rc", "vbr", "-cq", num(p.CQ), "-b:v", "0",
			"-bf", "3", "-rc-lookahead", "32", "-spatial-aq", "1", "-temporal-aq", "1", "-multipass", "fullres")
	}
	if p.Codec == "hevc" {
		a = append(a, "-tag:v", "hvc1") // иначе не открывается на iPhone и Mac
	}
	if p.Audio == "none" {
		a = append(a, "-an")
	}
	for i, codec := range in.Audio {
		s := strconv.Itoa(i)
		switch {
		case p.Audio == "none":
		case p.Audio == "copy" && codec == "aac":
			a = append(a, "-c:a:"+s, "copy")
		case p.Audio == "128":
			a = append(a, "-c:a:"+s, "aac", "-b:a:"+s, "128k")
		default:
			a = append(a, "-c:a:"+s, "aac", "-b:a:"+s, "160k")
		}
	}
	return append(a, "-movflags", "+use_metadata_tags+faststart", "-f", "mp4", dst)
}
