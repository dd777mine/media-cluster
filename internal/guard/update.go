package guard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"mediacluster/internal/agent"
	"mediacluster/internal/fsx"
	"mediacluster/internal/hub"
	"mediacluster/internal/media"
	"mediacluster/internal/proc"
	"mediacluster/internal/release"
	"mediacluster/internal/setup"
	"mediacluster/internal/wire"
)

// maxTries: столько раз новая версия может упасть, прежде чем вернётся старая.
const maxTries = 3

func (g *Guard) old() string { return g.opt.Exe + ".old" }

// begin разбирается, чем закончилось прошлое обновление. false — работать не нужно, уже передаём дело.
func (g *Guard) begin() bool {
	s := release.LoadState(g.opt.Dir)
	switch {
	case s.State == release.Trial && s.Version == release.Version:
		s.Tries++
		if s.Tries > maxTries {
			return !g.rollback("новая версия несколько раз упала")
		}
		if err := s.Save(g.opt.Dir); err != nil {
			log.Printf("[Media-Cluster] %v", err)
		}
	case s.State != "" && s.State != release.Failed: // прервали скачивание или ожидание
		release.State{Again: s.Again}.Save(g.opt.Dir)
	}
	os.Remove(g.opt.Exe + ".bad")
	return true
}

func (g *Guard) updates() {
	for end := time.Now().Add(g.opt.Health); ; {
		s := release.LoadState(g.opt.Dir)
		if s.State != release.Trial {
			break
		}
		if err := g.healthy(); err == nil {
			log.Printf("[Media-Cluster] обновлено до %s", release.Version)
			release.State{Again: s.Again}.Save(g.opt.Dir)
			break
		} else if time.Now().After(end) {
			if g.rollback("новая версия не заработала: " + err.Error()) {
				return
			}
			break
		}
		if !g.sleep(500 * time.Millisecond) {
			return
		}
	}
	for {
		if err := g.check(); err != nil && g.ctx.Err() == nil {
			log.Printf("[Media-Cluster] обновление: %v", err)
		}
		if !g.sleep(g.opt.Poll) {
			return
		}
	}
}

// healthy: и сервер, и агент этой версии действительно работают.
func (g *Guard) healthy() error {
	if s, ok := setup.LoadServer(g.opt.Dir); ok {
		if v := hubVersion(s.Local()); v != release.Version {
			return errors.New("сервер не отвечает")
		}
	}
	if _, err := agent.Load(g.opt.Dir); err == nil && release.LoadHealth(g.opt.Dir).Version != release.Version {
		return errors.New("агент не связался с сервером")
	}
	return nil
}

func hubVersion(addr string) string {
	r, err := (&http.Client{Timeout: 3 * time.Second}).Get("http://" + addr + "/api/hello")
	if err != nil {
		return ""
	}
	defer r.Body.Close()
	var v struct{ Version string }
	json.NewDecoder(r.Body).Decode(&v)
	return v.Version
}

// source — откуда берутся версии: свой сервер на этом диске или общий по сети.
type source struct {
	hubDir string
	c      *wire.Client
}

func (g *Guard) source() (source, release.Signed, bool, int64, error) {
	if _, ok := setup.LoadServer(g.opt.Dir); ok {
		d := setup.HubDir(g.opt.Dir)
		s, err := hub.ReadRelease(d)
		if os.IsNotExist(err) {
			return source{}, s, false, 0, nil
		}
		return source{hubDir: d}, s, err == nil, hub.ReleaseMark(d), err
	}
	conf, err := agent.Load(g.opt.Dir)
	if err != nil {
		return source{}, release.Signed{}, false, 0, nil // ещё не подключён
	}
	c, err := conf.Client(g.opt.Dir)
	if err != nil {
		return source{}, release.Signed{}, false, 0, err
	}
	var r hub.ReleaseResp
	if err := c.Call(g.ctx, "/api/release", struct{}{}, &r); err != nil || r.Signed == nil {
		return source{}, release.Signed{}, false, 0, nil // нет связи: об этом уже пишет агент
	}
	return source{c: c}, *r.Signed, r.Go, r.Again, nil
}

func (g *Guard) check() error {
	if release.Pub == "" {
		return nil
	}
	src, signed, ok, again, err := g.source()
	if err != nil || len(signed.Body) == 0 {
		return err
	}
	m, err := signed.Open()
	if err != nil {
		return err
	}
	if err := g.tools(src, m); err != nil {
		log.Printf("[Media-Cluster] ffmpeg: %v", err)
	}
	st := release.LoadState(g.opt.Dir)
	f := m.Files[release.Key("media-cluster")]
	if !ok || f.SHA == "" || !release.Newer(m.Version, release.Version) ||
		st.State == release.Failed && st.Version == m.Version && st.Again == again {
		return nil
	}
	next := g.opt.Exe + ".new"
	set := func(s string) error { return release.State{State: s, Version: m.Version, Again: again}.Save(g.opt.Dir) }
	fail := func(why error) error {
		os.Remove(next)
		return errors.Join(why, release.State{State: release.Failed, Version: m.Version, Reason: why.Error(), Again: again}.Save(g.opt.Dir))
	}
	if err := set(release.Download); err != nil {
		return err
	}
	log.Printf("[Media-Cluster] скачиваю версию %s", m.Version)
	if err := src.fetch(g.ctx, f, next); err != nil {
		return err
	}
	if err := os.Chmod(next, 0o755); err != nil {
		return err
	}
	if err := g.selfcheck(next, m.Version); err != nil {
		return fail(fmt.Errorf("версия %s не прошла проверку: %w", m.Version, err))
	}
	if err := set(release.Wait); err != nil {
		return err
	}
	log.Printf("[Media-Cluster] версия %s проверена, жду конца текущей работы", m.Version)
	if !g.quiet("agent") || !g.quiet("hub") {
		return nil
	}
	if err := set(release.Trial); err != nil {
		g.resume("hub")
		g.resume("agent")
		return err
	}
	if err := setup.Swap(g.opt.Exe, next); err != nil {
		g.resume("hub")
		g.resume("agent")
		return fail(err)
	}
	g.handoff(g.opt.Health + 30*time.Second)
	return nil
}

// selfcheck запускает новую версию отдельно, пока старая работает.
func (g *Guard) selfcheck(exe, version string) error {
	ctx, stop := context.WithTimeout(g.ctx, 90*time.Second)
	defer stop()
	c := exec.CommandContext(ctx, exe, append([]string{"selfcheck", "-dir", g.opt.Dir, "-version", version}, g.opt.Args...)...)
	proc.Child(c)
	b, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v %s", err, b)
	}
	return nil
}

// args — с какими ключами запустить сторожа другой версии.
func (g *Guard) args() []string {
	a := []string{"guard", "-dir", g.opt.Dir, "-poll", g.opt.Poll.String(), "-health", g.opt.Health.String()}
	if !g.opt.Tray {
		a = append(a, "-notray")
	}
	if len(g.opt.Args) > 0 {
		a = append(a, "-agent-args", g.opt.Args[0])
	}
	return a
}

// handoff закрывает эту версию и запускает ту, что теперь лежит на её месте.
func (g *Guard) handoff(watch time.Duration) {
	args := g.args()
	g.mu.Lock()
	g.next = func() error {
		if err := proc.Replace(g.opt.Exe, args); !errors.Is(err, errors.ErrUnsupported) {
			return err
		}
		// Windows: ждём рядом, пока новая версия не заработает, и поднимаем её, если упала.
		end := time.Now().Add(watch)
		for n := 0; n <= maxTries+1; n++ {
			c := exec.Command(g.opt.Exe, args...)
			proc.Detach(c)
			if err := c.Start(); err != nil {
				return g.undo(err)
			}
			gone := make(chan struct{})
			go func() { c.Wait(); close(gone) }()
			for alive := true; alive; {
				select {
				case <-gone:
					alive = false
				case <-time.After(300 * time.Millisecond):
				}
				if release.LoadState(g.opt.Dir).State != release.Trial {
					return nil
				}
				if time.Now().After(end) { // сама она уже должна была решить; значит, висит
					c.Process.Kill()
					<-gone
					return g.undo(errors.New("новая версия зависла"))
				}
			}
			time.Sleep(500 * time.Millisecond)
		}
		return g.undo(errors.New("новая версия падает при запуске"))
	}
	g.mu.Unlock()
	g.stop()
}

// undo: новая программа даже не запустилась. Возвращаем свою и продолжаем ей.
func (g *Guard) undo(why error) error {
	log.Printf("[Media-Cluster] новая версия не запустилась: %v", why)
	s := release.LoadState(g.opt.Dir)
	s.State, s.Reason = release.Failed, why.Error()
	os.Rename(g.opt.Exe, g.opt.Exe+".bad")
	err := errors.Join(os.Rename(g.old(), g.opt.Exe), s.Save(g.opt.Dir))
	c := exec.Command(g.opt.Exe, g.args()...)
	proc.Detach(c)
	return errors.Join(err, c.Start())
}

// rollback возвращает прежнюю версию. false — возвращать нечего, работаем дальше на этой.
func (g *Guard) rollback(why string) bool {
	s := release.LoadState(g.opt.Dir)
	s.State, s.Reason, s.Tries = release.Failed, why, 0
	if _, err := os.Stat(g.old()); err != nil {
		log.Printf("[Media-Cluster] %s, но прежней версии рядом нет", why)
		release.State{}.Save(g.opt.Dir)
		return false
	}
	log.Printf("[Media-Cluster] %s. Возвращаю прежнюю", why)
	g.quietNow()
	bad := g.opt.Exe + ".bad"
	os.Remove(bad)
	if err := os.Rename(g.opt.Exe, bad); err != nil {
		log.Printf("[Media-Cluster] %v", err)
		return false
	}
	if err := os.Rename(g.old(), g.opt.Exe); err != nil {
		os.Rename(bad, g.opt.Exe)
		log.Printf("[Media-Cluster] %v", err)
		return false
	}
	if err := s.Save(g.opt.Dir); err != nil {
		log.Printf("[Media-Cluster] %v", err)
	}
	g.handoff(0)
	return true
}

// quietNow запрещает поднимать программы: сторож сейчас закроется и закроет их сам.
func (g *Guard) quietNow() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, k := range g.kids {
		k.drain = true
	}
}

// fetch получает файл версии и сверяет его. После обрыва продолжает с того же места.
func (s source) fetch(ctx context.Context, f release.File, to string) error {
	if sha, _, err := fsx.HashFile(ctx, to); err == nil && sha == f.SHA {
		return nil
	}
	part := to + ".part"
	w, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o755)
	if err != nil {
		return err
	}
	defer w.Close()
	st, err := w.Stat()
	if err != nil {
		return err
	}
	for off := st.Size(); off < f.Size; {
		var b []byte
		if s.hubDir != "" {
			b, err = chunk(hub.ReleaseFile(s.hubDir, f.SHA), off)
		} else {
			b, err = s.c.Raw(ctx, "GET", fmt.Sprintf("/release/%s?off=%d", f.SHA, off), nil)
		}
		if err != nil {
			return err
		}
		if len(b) == 0 {
			break
		}
		if _, err := w.Write(b); err != nil {
			return err
		}
		off += int64(len(b))
	}
	if err := w.Sync(); err != nil {
		return err
	}
	w.Close()
	if sha, n, err := fsx.HashFile(ctx, part); err != nil || sha != f.SHA || n != f.Size {
		os.Remove(part)
		return errors.Join(err, errors.New("файл повредился в пути, скачаю заново"))
	}
	os.Remove(to)
	return os.Rename(part, to)
}

func chunk(name string, off int64) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b := make([]byte, wire.Chunk)
	n, _ := f.ReadAt(b, off)
	return b[:n], nil
}

// ToolsDir — ffmpeg, который программа скачала сама.
func ToolsDir(dir string) string { return filepath.Join(dir, "tools") }

// tools докачивает ffmpeg, если на ПК его нет, а сервер его раздаёт.
func (g *Guard) tools(src source, m release.Manifest) error {
	if _, err := agent.Load(g.opt.Dir); err != nil {
		return nil
	}
	if _, err := media.FindTools(filepath.Dir(g.opt.Exe), ToolsDir(g.opt.Dir)); err == nil {
		return nil
	}
	a, b := m.Files[release.Key("ffmpeg")], m.Files[release.Key("ffprobe")]
	if a.SHA == "" || b.SHA == "" {
		return nil
	}
	if err := os.MkdirAll(ToolsDir(g.opt.Dir), 0o755); err != nil {
		return err
	}
	for name, f := range map[string]release.File{"ffmpeg": a, "ffprobe": b} {
		to := filepath.Join(ToolsDir(g.opt.Dir), filepath.Base(release.Key(name)))
		if err := errors.Join(src.fetch(g.ctx, f, to), os.Chmod(to, 0o755)); err != nil {
			return err
		}
	}
	log.Print("[Media-Cluster] ffmpeg скачан, перезапускаю агента")
	if g.quiet("agent") {
		g.resume("agent")
	}
	return nil
}
