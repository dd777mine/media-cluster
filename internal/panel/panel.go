// Пакет panel: местный сервер страниц для окна. Доступен только этому ПК и только с ключом.
package panel

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"mediacluster/internal/agent"
	"mediacluster/internal/asr"
	"mediacluster/internal/guard"
	"mediacluster/internal/hub"
	"mediacluster/internal/proc"
	"mediacluster/internal/queue"
	"mediacluster/internal/setup"
	"mediacluster/internal/ui"
	"mediacluster/internal/window"
	"mediacluster/internal/wire"
)

// Panel обслуживает одно открытое окно.
type Panel struct {
	dir     string
	token   string
	host    string
	native  bool
	place   *setup.Place // nil — пробная папка, ничего не устанавливать
	paths   []string     // что добавить сразу: пришло из «Отправить»
	mu      sync.Mutex
	client  *wire.Client
	scan    scanState
	trialMu sync.Mutex
	asr     asrJob
	calls   map[string]func(context.Context, []byte) (any, error)
}

// Run открывает окно и ждёт, пока его закроют. listen — режим без окна, для проверки и Linux.
func Run(ctx context.Context, dir, listen string, place *setup.Place, open []string) error {
	var r [32]byte
	rand.Read(r[:])
	p := &Panel{dir: dir, token: hex.EncodeToString(r[:]), native: listen == "", place: place, paths: open}
	addr := listen
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	if !l.Addr().(*net.TCPAddr).IP.IsLoopback() {
		l.Close()
		return errors.New("окно работает только на этом ПК: нужен адрес 127.0.0.1")
	}
	p.host = l.Addr().String()
	p.routes()
	s := &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second}
	defer s.Close()
	defer asr.Stop()
	go s.Serve(l)
	if err := p.wake(); err != nil {
		fmt.Println("[Media-Cluster]", err)
	}
	url := "http://" + p.host + "/?k=" + p.token
	if p.native {
		cache, err := os.UserCacheDir()
		if err != nil {
			return err
		}
		err = window.Run(window.Options{Title: "Media Cluster", URL: url, DataDir: filepath.Join(cache, "media-cluster", "webview"), Width: 1366, Height: 800,
			Message: func(_ string, paths []string) any { return map[string]any{"drop": paths} }})
		if !errors.Is(err, window.ErrNoRuntime) {
			return err
		}
		p.native = false
		if err := proc.Open(url); err != nil {
			fmt.Println("[Media-Cluster] открой в браузере:")
		}
	}
	fmt.Println(url)
	<-ctx.Done()
	return nil
}

func (p *Panel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Проверка Host закрывает подмену адреса чужим сайтом.
	if r.Host != p.host {
		http.Error(w, "", http.StatusForbidden)
		return
	}
	if r.URL.Path == "/" && r.URL.Query().Get("k") == p.token {
		http.SetCookie(w, &http.Cookie{Name: "mcl", Value: p.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if c, err := r.Cookie("mcl"); err != nil || c.Value != p.token {
		http.Error(w, "Открой окно программы", http.StatusForbidden)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/tachy/") {
		p.tachy(w, r)
		return
	}
	if r.Method == http.MethodGet {
		ui.Handler().ServeHTTP(w, r)
		return
	}
	if r.Method != http.MethodPost || r.Header.Get("X-Mc") != "1" {
		http.Error(w, "", http.StatusForbidden)
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, wire.MaxBody))
	if err != nil {
		ui.Reply(w, nil, err)
		return
	}
	if f := p.calls[r.URL.Path]; f != nil {
		v, err := f(r.Context(), b)
		ui.Reply(w, v, err)
		return
	}
	name := filepath.Base(r.URL.Path)
	if r.URL.Path != "/web/"+name || !slices.Contains(ui.Calls, name) {
		ui.Reply(w, nil, queue.ErrBad)
		return
	}
	c, err := p.hub()
	if err != nil {
		ui.Reply(w, nil, err)
		return
	}
	ctx, stop := context.WithTimeout(r.Context(), 20*time.Second)
	defer stop()
	out, err := c.Raw(ctx, "POST", "/api/"+name, b)
	ui.Reply(w, json.RawMessage(out), err)
}

func (p *Panel) hub() (*wire.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client == nil {
		c, err := agent.Load(p.dir)
		if err != nil {
			return nil, err
		}
		if p.client, err = c.Client(p.dir); err != nil {
			return nil, err
		}
	}
	return p.client, nil
}

func call[T any](p *Panel, name string, f func(context.Context, T) (any, error)) {
	p.calls["/local/"+name] = func(ctx context.Context, b []byte) (any, error) {
		var in T
		if json.Unmarshal(b, &in) != nil {
			return nil, queue.ErrBad
		}
		return f(ctx, in)
	}
}

// spawn запускает сторожа, который переживёт окно.
func (p *Panel) spawn(exe string) error {
	c := exec.Command(exe, "guard", "-dir", p.dir)
	proc.Detach(c)
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}

// ask просит главный ПК принять этот. Страница повторяет вызов, пока там не ответят.
func (p *Panel) ask(ctx context.Context, addr, secret string) (any, error) {
	if _, err := agent.Load(p.dir); err == nil {
		return nil, errors.New("этот ПК уже подключён: сначала отключись в настройках")
	}
	addr, err := normalize(addr)
	if err != nil {
		return nil, err
	}
	name, _ := os.Hostname()
	body, _ := json.Marshal(hub.AskReq{Name: name, OS: runtime.GOOS, Secret: secret})
	ctx, stop := context.WithTimeout(ctx, 8*time.Second)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, "POST", addr+"/api/ask", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, errors.New("главный ПК по адресу " + addr + " не отвечает. Проверь, что он включён, на нём открыта программа и разрешено подключение других ПК (и брандмауэр Windows это не запретил)")
	}
	defer resp.Body.Close()
	var out struct {
		hub.AskResp
		Error string `json:"error"`
	}
	if resp.StatusCode == http.StatusNotFound || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&out) != nil {
		return nil, errors.New("по адресу " + addr + " не Media Cluster или там старая версия")
	}
	if out.Error != "" {
		return nil, errors.New(out.Error)
	}
	if out.State == "ok" {
		if _, err := agent.Join(ctx, p.dir, addr+"/i/"+out.Invite, ""); err != nil {
			return nil, err
		}
		p.forget()
		if err := p.settle(); err != nil {
			return nil, err
		}
		out.Invite = ""
	}
	return out.AskResp, nil
}

// normalize дополняет то, что человек набрал руками: 192.168.1.5 → http://192.168.1.5:8095.
func normalize(addr string) (string, error) {
	addr = strings.TrimSpace(addr)
	if !strings.Contains(addr, "://") {
		addr = "http://" + addr
	}
	u, err := url.Parse(addr)
	if err != nil || u.Hostname() == "" {
		return "", errors.New("адрес не распознан, пример: 192.168.1.5")
	}
	port := u.Port()
	if port == "" {
		port = strconv.Itoa(setup.Port)
	}
	return "http://" + net.JoinHostPort(u.Hostname(), port), nil
}

// leave отключает этот ПК от кластера. Видео, очередь и настройки сервера остаются на диске.
func (p *Panel) leave(ctx context.Context) error {
	if c, err := p.hub(); err == nil {
		ctx, stop := context.WithTimeout(ctx, 3*time.Second)
		c.Call(ctx, "/api/leave", struct{}{}, nil) // сервера может уже не быть: уходим всё равно
		stop()
	}
	if err := agent.Leave(p.dir); err != nil {
		return err
	}
	p.forget()
	return nil
}

func (p *Panel) forget() {
	p.mu.Lock()
	p.client = nil
	p.mu.Unlock()
}

// wake поднимает сторожа, если этот ПК уже настроен. Дальше всё держит он.
func (p *Panel) wake() error {
	if _, err := agent.Load(p.dir); err != nil || guard.Running(p.dir) {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if p.place != nil && p.place.Installed() {
		if p.place.Start() {
			return nil
		}
		exe = p.place.Exe()
	}
	return p.spawn(exe)
}

// settle ставит программу на постоянное место и запускает её.
func (p *Panel) settle() error {
	if p.place != nil {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if err := p.place.Install(exe); err != nil {
			fmt.Println("[Media-Cluster] установка:", err)
		}
	}
	return p.wake()
}

// solo настраивает всё на одном ПК: свой сервер, своё подключение.
func (p *Panel) solo(ctx context.Context) error {
	if _, err := agent.Load(p.dir); err == nil {
		return errors.New("этот ПК уже подключён")
	}
	l, err := net.Listen("tcp", setup.SoloAddr)
	if err != nil {
		return errors.New("адрес " + setup.SoloAddr + " занят другой программой")
	}
	h, err := hub.Open(hub.Options{Dir: setup.HubDir(p.dir)})
	if err != nil {
		l.Close()
		return err
	}
	done := make(chan struct{})
	go func() { h.Serve(l); close(done) }()
	// Если этот ПК уже был у своего сервера, возвращаем прежнее подключение.
	if !agent.Restore(p.dir, h.Public()) {
		var code string
		if code, err = h.OwnerInvite(); err == nil {
			_, err = agent.Join(ctx, p.dir, "http://"+setup.SoloAddr+"/i/"+code, "")
		}
	}
	if err == nil {
		err = setup.Server{Listen: setup.SoloAddr, Reserve: 10}.Save(p.dir)
	}
	h.Close()
	<-done
	if err != nil {
		return err
	}
	return p.settle()
}
