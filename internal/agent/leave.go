package agent

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"mediacluster/internal/fsx"
)

// Leave отключает ПК. Ничего не удаляет: прежние настройки переименовываются.
// Сторож видит, что подключения нет, и сам закрывает агента и свой сервер.
func Leave(dir string) error {
	stamp := time.Now().Format("20060102-150405")
	for _, name := range []string{"server.json", "agent.json"} {
		from := filepath.Join(dir, name)
		if err := os.Rename(from, from+".old"); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	// Следующее подключение возможно только после того, как прежний агент вышел.
	for i := 0; Running(dir); i++ {
		if i == 200 {
			return errors.New("прежняя работа ещё не закончилась, подожди минуту")
		}
		time.Sleep(100 * time.Millisecond)
	}
	// Недосланные результаты принадлежат прежнему кластеру.
	out := filepath.Join(dir, "outbox")
	if es, _ := os.ReadDir(out); len(es) > 0 {
		return os.Rename(out, out+".old-"+stamp)
	}
	return nil
}

// Restore возвращает прежнее подключение, если оно было к серверу с этим ключом.
func Restore(dir string, key ed25519.PublicKey) bool {
	var c Config
	b, err := os.ReadFile(confPath(dir) + ".old")
	if err != nil || json.Unmarshal(b, &c) != nil || !c.Hub.Equal(key) {
		return false
	}
	return fsx.WriteFile(confPath(dir), b) == nil
}
