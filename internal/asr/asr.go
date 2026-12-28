// Пакет asr: субтитры через Tachyscribe — отдельную программу, доступную по HTTP.
package asr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"mediacluster/internal/agent"
	"mediacluster/internal/proc"
	"mediacluster/internal/queue"
	"mediacluster/internal/settings"
)

// Runner делает субтитры srt.
type Runner struct {
	FFmpeg string
	Dir    string // папка состояния: настройки читаются перед каждым файлом
}

// Params — настройки задачи.
type Params struct {
	Lang string `json:"lang,omitempty"`
}

func (r Runner) Run(ctx context.Context, j queue.Job, in, out string, progress func(queue.Progress)) (json.RawMessage, error) {
	s := settings.Load(r.Dir)
	if s.ASR == "" {
		if !Installed(r.Dir) {
			return nil, agent.Fault{Class: queue.Busy, Err: errors.New("распознавание не скачано и адрес не задан")}
		}
		addr, key, err := local(ctx, r.Dir)
		if err != nil {
			return nil, agent.Fault{Class: queue.Busy, Err: err}
		}
		s.ASR, s.ASRKey = addr, key
	}
	p := Params{Lang: s.Lang}
	if len(j.Params) > 0 {
		json.Unmarshal(j.Params, &p)
	}
	tmp, err := os.MkdirTemp("", "mc-asr-")
	if err != nil {
		return nil, agent.Fault{Class: queue.Busy, Err: err}
	}
	defer os.RemoveAll(tmp)
	wav := filepath.Join(tmp, "audio.wav")
	progress(queue.Progress{Stage: "извлечение звука", Percent: 5})
	c := exec.CommandContext(ctx, r.FFmpeg, "-v", "error", "-nostdin", "-i", in, "-vn", "-ac", "1", "-ar", "16000", "-y", wav)
	proc.Child(c)
	if b, err := c.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("не вышло извлечь звук (есть ли он в файле?): %s", strings.TrimSpace(string(b)))
	}
	progress(queue.Progress{Stage: "распознавание", Percent: 30})
	start := time.Now()
	srt, err := transcribe(ctx, s, p.Lang, wav)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(srt)) == 0 {
		srt = []byte("1\n00:00:00,000 --> 00:00:01,000\n(речи не найдено)\n")
	}
	if err := os.WriteFile(out, srt, 0o644); err != nil {
		return nil, agent.Fault{Class: queue.Busy, Err: err}
	}
	progress(queue.Progress{Percent: 100})
	return json.Marshal(map[string]any{"seconds": time.Since(start).Seconds()})
}

func transcribe(ctx context.Context, s settings.Settings, lang, wav string) ([]byte, error) {
	f, err := os.Open(wav)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// Звук идёт потоком: длинная запись не должна целиком ложиться в память.
	pr, pw := io.Pipe()
	m := multipart.NewWriter(pw)
	go func() {
		m.WriteField("response_format", "srt")
		if lang != "" {
			m.WriteField("language", lang)
		}
		w, err := m.CreateFormFile("file", "audio.wav")
		if err == nil {
			_, err = io.Copy(w, f)
		}
		if err == nil {
			err = m.Close()
		}
		pw.CloseWithError(err)
	}()
	req, err := http.NewRequestWithContext(ctx, "POST", s.ASR+"/v1/audio/transcriptions", pr)
	if err != nil {
		pr.Close()
		return nil, err
	}
	req.Header.Set("Content-Type", m.FormDataContentType())
	if s.ASRKey != "" {
		req.Header.Set("Authorization", "Bearer "+s.ASRKey)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, agent.Fault{Class: queue.Busy, Err: fmt.Errorf("распознавание не отвечает по адресу %s", s.ASR)}
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("распознавание ответило %d: %.200s", resp.StatusCode, b)
		if resp.StatusCode == 503 || resp.StatusCode == 401 {
			return nil, agent.Fault{Class: queue.Busy, Err: err}
		}
		return nil, err
	}
	return b, nil
}
