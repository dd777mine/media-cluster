package release

import (
	"encoding/json"
	"os"
	"path/filepath"

	"mediacluster/internal/fsx"
)

// Стадии обновления на ПК.
const (
	Download = "download" // скачивается
	Wait     = "wait"     // скачана, ждёт конца текущего файла
	Trial    = "trial"    // новая версия запущена, ждём, что она заработает
	Failed   = "failed"   // не заработала, вернулась прежняя
)

// State — где остановилось обновление. Переживает перезапуск.
type State struct {
	State   string `json:"state,omitempty"`
	Version string `json:"version,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Tries   int    `json:"tries,omitempty"` // сколько раз запускали новую версию на пробу
	Again   int64  `json:"again,omitempty"` // какое по счёту разрешение владельца использовано
}

func statePath(dir string) string { return filepath.Join(dir, "update.json") }

func LoadState(dir string) (s State) {
	if b, err := os.ReadFile(statePath(dir)); err == nil {
		json.Unmarshal(b, &s)
	}
	return
}

func (s State) Save(dir string) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return fsx.WriteFile(statePath(dir), b)
}

// Health — отметка агента «я связался с сервером и работаю».
type Health struct {
	Version string `json:"version"`
	Cards   int    `json:"cards"`
}

func healthPath(dir string) string { return filepath.Join(dir, "health.json") }

func LoadHealth(dir string) (h Health) {
	if b, err := os.ReadFile(healthPath(dir)); err == nil {
		json.Unmarshal(b, &h)
	}
	return
}

func (h Health) Save(dir string) error {
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	return fsx.WriteFile(healthPath(dir), b)
}
