// Пакет setup: установка на ПК, автозапуск, удаление. Права администратора не нужны.
package setup

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mediacluster/internal/fsx"
	"mediacluster/internal/release"
)

// Place — куда ставится программа и где лежит её состояние.
type Place struct {
	Root  string // папка программы
	State string // папка состояния
	Name  string // имя записи автозапуска
}

// Exe — путь установленной программы.
func (p Place) Exe() string { return filepath.Join(p.Root, "media-cluster"+release.Ext(goos)) }

// Installed сообщает, установлена ли программа.
func (p Place) Installed() bool { _, err := os.Stat(p.Exe()); return err == nil }

// Install кладёт программу src на постоянное место, включает автозапуск и ярлыки.
func (p Place) Install(src string) error {
	if err := os.MkdirAll(p.Root, 0o755); err != nil {
		return err
	}
	a, err1 := os.Stat(src)
	b, err2 := os.Stat(p.Exe())
	if err1 != nil {
		return err1
	}
	if err2 != nil || !os.SameFile(a, b) {
		next := p.Exe() + ".new"
		if err := release.Copy(src, next); err != nil {
			return err
		}
		if err := Swap(p.Exe(), next); err != nil {
			return err
		}
	}
	return errors.Join(p.SetAuto(true), p.links())
}

// Swap ставит next на место exe. Прежняя программа остаётся рядом как .old:
// работающую Windows не даёт удалить, но даёт переименовать.
func Swap(exe, next string) error {
	old := exe + ".old"
	os.Remove(old)
	err := os.Rename(exe, old)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for i := 0; ; i++ { // новый файл на миг может держать антивирус
		if err = os.Rename(next, exe); err == nil || i == 20 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		os.Rename(old, exe)
	}
	return err
}

// Server — свой сервер на этом ПК. Нет файла — нет сервера.
type Server struct {
	Listen  string `json:"listen"`
	Reserve int64  `json:"reserve"` // ГБ, которые не занимать
}

// Port — порт сервера: по нему же другие ПК ищут его в сети.
const Port = 8095

const (
	SoloAddr = "127.0.0.1:8095" // только этот ПК
	OpenAddr = ":8095"          // вся домашняя сеть
)

func HubDir(state string) string { return filepath.Join(state, "hub") }

func LoadServer(state string) (s Server, ok bool) {
	b, err := os.ReadFile(filepath.Join(state, "server.json"))
	return s, err == nil && json.Unmarshal(b, &s) == nil && s.Listen != ""
}

func (s Server) Save(state string) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(state, 0o700); err != nil {
		return err
	}
	return fsx.WriteFile(filepath.Join(state, "server.json"), b)
}

// Local — адрес сервера с этого же ПК.
func (s Server) Local() string {
	if strings.HasPrefix(s.Listen, ":") {
		return "127.0.0.1" + s.Listen
	}
	return s.Listen
}

// LocalIPs — адреса этого ПК в домашней сети.
func LocalIPs() []string {
	var out []string
	as, _ := net.InterfaceAddrs()
	for _, a := range as {
		if n, ok := a.(*net.IPNet); ok && n.IP.IsPrivate() && n.IP.To4() != nil {
			out = append(out, n.IP.String())
		}
	}
	return out
}

// Links — адреса сервера для других ПК. Пусто, если сервер только для этого.
func (s Server) Links() []string {
	l := []string{}
	if port, ok := strings.CutPrefix(s.Listen, ":"); ok {
		for _, ip := range LocalIPs() {
			l = append(l, "http://"+net.JoinHostPort(ip, port))
		}
	}
	return l
}
