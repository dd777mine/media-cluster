// Пакет settings: настройки этого ПК, общие для окна, агента и команд.
package settings

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"mediacluster/internal/fsx"
)

// Watch — папка под слежением: новые видео ставятся в очередь сами.
type Watch struct {
	Path   string          `json:"path"`
	What   string          `json:"what"` // video, subs или both
	Params json.RawMessage `json:"params,omitempty"`
}

// Settings лежит в settings.json папки состояния.
type Settings struct {
	OutDir string  `json:"out_dir"` // подпапка для сжатых копий
	Suffix string  `json:"suffix"`  // приписка к имени
	ASR    string  `json:"asr"`     // адрес tachyscribe, пусто — этот ПК речь не распознаёт
	ASRKey string  `json:"asr_key,omitempty"`
	Lang   string  `json:"lang"` // язык речи, auto
	Watch  []Watch `json:"watch,omitempty"`
}

func path(dir string) string { return filepath.Join(dir, "settings.json") }

// Load отдаёт настройки, пропуски заполнены значениями по умолчанию.
func Load(dir string) Settings {
	var s Settings
	if b, err := os.ReadFile(path(dir)); err == nil {
		json.Unmarshal(b, &s)
	}
	s.fill()
	return s
}

func (s *Settings) fill() {
	if s.OutDir == "" {
		s.OutDir = "compressed"
	}
	if s.Suffix == "" {
		s.Suffix = ".compressed"
	}
	if s.Lang == "" {
		s.Lang = "auto"
	}
}

// Save проверяет и записывает.
func (s Settings) Save(dir string) error {
	s.OutDir, s.Suffix, s.ASR = strings.TrimSpace(s.OutDir), strings.TrimSpace(s.Suffix), strings.TrimRight(strings.TrimSpace(s.ASR), "/")
	s.fill()
	// Имя подпапки и приписка не должны уводить результат в другое место.
	for _, v := range []string{s.OutDir, s.Suffix} {
		if strings.ContainsAny(v, `\/:*?"<>|`) || strings.Trim(v, ". ") == "" || len(v) > 60 {
			return errors.New("имя папки и приписка: без знаков \\ / : * ? \" < > |")
		}
	}
	if !strings.HasPrefix(s.Suffix, ".") && !strings.HasPrefix(s.Suffix, "_") && !strings.HasPrefix(s.Suffix, "-") {
		s.Suffix = "." + s.Suffix
	}
	if s.ASR != "" {
		if !strings.Contains(s.ASR, "://") {
			s.ASR = "http://" + s.ASR
		}
		if u, err := url.Parse(s.ASR); err != nil || u.Host == "" {
			return errors.New("адрес распознавания не понят, пример: 192.168.1.10:8080")
		}
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return fsx.WriteFile(path(dir), b)
}
