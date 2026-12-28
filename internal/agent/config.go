// Пакет agent: рабочая часть на каждом ПК. Все соединения исходящие.
package agent

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"mediacluster/internal/access"
	"mediacluster/internal/fsx"
	"mediacluster/internal/hub"
	"mediacluster/internal/wire"
)

// Config — всё, что ПК знает о кластере.
type Config struct {
	Device string            `json:"device"`
	Name   string            `json:"name"`
	Hub    ed25519.PublicKey `json:"hub"`
	Addrs  []string          `json:"addrs"`
	Roots  []string          `json:"roots"` // папки, которые программе можно читать
}

func confPath(dir string) string { return filepath.Join(dir, "agent.json") }

// Load читает настройки.
func Load(dir string) (Config, error) {
	var c Config
	b, err := os.ReadFile(confPath(dir))
	if os.IsNotExist(err) {
		return c, errors.New("этот ПК ещё не подключён: media-cluster join <ссылка>")
	}
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	return c, err
}

func (c Config) save(dir string) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return fsx.WriteFile(confPath(dir), b)
}

// Client создаёт подписанное соединение от имени этого ПК.
func (c Config) Client(dir string) (*wire.Client, error) {
	key, err := hub.LoadKey(filepath.Join(dir, "agent.key"))
	if err != nil {
		return nil, err
	}
	return wire.NewClient(c.Addrs, c.Hub, c.Device, key), nil
}

// Allow добавляет папку, с которой программе можно работать.
func Allow(dir, root string) error {
	c, err := Load(dir)
	if err != nil || slices.Contains(c.Roots, root) {
		return err
	}
	c.Roots = append(c.Roots, root)
	return c.save(dir)
}

// Running сообщает, работает ли агент с этой папкой.
func Running(dir string) bool {
	unlock, err := fsx.Lock(filepath.Join(dir, "agent.lock"))
	if err == nil {
		unlock()
	}
	return err != nil
}

// Join подключает ПК по ссылке http://адрес/i/КОД. pin — ключ сервера, если он известен заранее.
func Join(ctx context.Context, dir, link, name string, pin ...ed25519.PublicKey) (Config, error) {
	var c Config
	if _, err := os.Stat(confPath(dir)); err == nil {
		return c, errors.New("этот ПК уже подключён к кластеру")
	}
	u, err := url.Parse(link)
	if err != nil || u.Host == "" || !strings.HasPrefix(u.Path, "/i/") {
		return c, errors.New("ссылка должна быть вида http://адрес/i/КОД")
	}
	addr, code := u.Scheme+"://"+u.Host, strings.TrimPrefix(u.Path, "/i/")
	req, err := http.NewRequestWithContext(ctx, "GET", addr+"/api/hello", nil)
	if err != nil {
		return c, err
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return c, fmt.Errorf("hub не отвечает: %w", err)
	}
	defer resp.Body.Close()
	// Ключ hub запоминается при первом подключении и дальше меняться не может.
	var hello struct {
		App string            `json:"app"`
		Key ed25519.PublicKey `json:"key"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&hello) != nil || hello.App != "media-cluster" || len(hello.Key) != ed25519.PublicKeySize {
		return c, errors.New("по этому адресу не Media Cluster")
	}
	if len(pin) > 0 && !pin[0].Equal(hello.Key) {
		return c, errors.New("это не тот сервер, с которого скачана программа")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return c, err
	}
	key, err := hub.LoadKey(filepath.Join(dir, "agent.key"))
	if err != nil {
		return c, err
	}
	if name == "" {
		name, _ = os.Hostname()
	}
	var d access.Device
	cl := wire.NewClient([]string{addr}, hello.Key, "", key)
	if err := cl.Call(ctx, "/api/join", hub.JoinReq{Code: code, Name: name, OS: runtime.GOOS, Key: key.Public().(ed25519.PublicKey)}, &d); err != nil {
		return c, err
	}
	c = Config{Device: d.ID, Name: d.Name, Hub: hello.Key, Addrs: []string{addr}}
	return c, c.save(dir)
}
