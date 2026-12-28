package e2e

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"mediacluster/internal/access"
	"mediacluster/internal/agent"
	"mediacluster/internal/fsx"
	"mediacluster/internal/guard"
	"mediacluster/internal/hub"
	"mediacluster/internal/queue"
	"mediacluster/internal/release"
	"mediacluster/internal/setup"
	"mediacluster/internal/wire"
)

// builds — настоящие сборки разных версий, подписанные временным ключом.
type builds struct {
	key  ed25519.PrivateKey
	path map[string]string
}

func build(t *testing.T, list map[string][2]string) builds {
	d := t.TempDir()
	pub, key, _ := ed25519.GenerateKey(nil)
	b := builds{key, map[string]string{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for name, x := range list { // имя → что собрать, какой номер внутри
		wg.Go(func() {
			out := filepath.Join(d, name+release.Ext(runtime.GOOS))
			pkg, mode, _ := strings.Cut(x[0], ":")
			flags := "-X mediacluster/internal/release.Version=" + x[1] + " -X mediacluster/internal/release.Pub=" + hex.EncodeToString(pub) + " -X main.mode=" + mode
			c := exec.Command("go", "build", "-ldflags", flags, "-o", out, pkg)
			c.Dir = "../.."
			if o, err := c.CombinedOutput(); err != nil {
				t.Errorf("%s: %v %s", name, err, o)
			}
			mu.Lock()
			b.path[name] = out
			mu.Unlock()
		})
	}
	wg.Wait()
	if t.Failed() {
		t.FailNow()
	}
	return b
}

// box — один ПК: своя папка состояния, своя программа, свой сторож.
type box struct {
	t        *testing.T
	env      []string
	dir, exe string
}

func newBox(t *testing.T, root, name, from string) *box {
	b := &box{t, nil, filepath.Join(root, name, "state"), filepath.Join(root, name, "app", "media-cluster"+release.Ext(runtime.GOOS))}
	os.MkdirAll(filepath.Dir(b.exe), 0o755)
	if err := release.Copy(from, b.exe); err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *box) start() *exec.Cmd {
	c := exec.Command(b.exe, "guard", "-dir", b.dir, "-poll", "300ms", "-health", "12s", "-notray", "-agent-args", "-check-delay=1500ms")
	c.Env = append(os.Environ(), b.env...)
	if err := c.Start(); err != nil {
		b.t.Fatal(err)
	}
	go c.Wait()
	b.t.Cleanup(func() {
		if err := guard.Quit(b.dir); err != nil {
			b.t.Error(err)
		}
		if b.t.Failed() {
			l, _ := os.ReadFile(filepath.Join(b.dir, "log.txt"))
			b.t.Logf("%s\n%s", b.dir, l)
		}
	})
	return c
}

func soon(t *testing.T, what string, d time.Duration, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(d); !ok(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("не дождались: " + what)
		}
	}
}

func TestОбновленияНастоящие(t *testing.T) {
	t.Parallel()
	b := build(t, map[string][2]string{
		"v1": {"./cmd/media-cluster", "2.0.1"}, "v2": {"./cmd/media-cluster", "2.0.2"},
		"wrong": {"./cmd/media-cluster", "2.0.2"}, "agent": {"./scripts/polygon/badver:agent", "2.0.4"},
		"guard": {"./scripts/polygon/badver:guard", "2.0.5"}, "hang": {"./scripts/polygon/badver:hang", "2.0.5"}, "v6": {"./cmd/media-cluster", "2.0.6"},
	})
	// У каждой поломки свой кластер, поэтому проверяются одновременно.
	for name, v := range map[string]string{"wrong": "2.0.3", "agent": "2.0.4", "guard": "2.0.5", "hang": "2.0.5"} {
		t.Run(name, func(t *testing.T) { t.Parallel(); broken(t, b, name, v) })
	}
}

// broken: хорошее обновление, потом сломанное с откатом, потом исправленное.
func broken(t *testing.T, b builds, bad, badV string) {
	ctx, root := context.Background(), t.TempDir()
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()

	// Сервер с агентом на одном ПК и второй ПК, который знает только адрес сервера.
	srv, pc := newBox(t, root, "server", b.path["v1"]), newBox(t, root, "pc", b.path["v1"])
	if err := (setup.Server{Listen: addr}).Save(srv.dir); err != nil {
		t.Fatal(err)
	}
	first := srv.start()
	owner := filepath.Join(setup.HubDir(srv.dir), "owner.txt")
	var code []byte
	soon(t, "код владельца", 15*time.Second, func() bool { code, _ = os.ReadFile(owner); return len(code) > 0 })
	join := func(x *box, code string) (agent.Config, *wire.Client) {
		var c agent.Config
		var err error
		soon(t, "подключение", 10*time.Second, func() bool {
			c, err = agent.Join(ctx, x.dir, "http://"+addr+"/i/"+code, filepath.Base(filepath.Dir(x.dir)))
			return err == nil
		})
		cl, err := c.Client(x.dir)
		if err != nil {
			t.Fatal(err)
		}
		return c, cl
	}
	me, c := join(srv, string(code))
	call := func(path string, in, out any) {
		t.Helper()
		if err := c.Call(ctx, path, in, out); err != nil {
			t.Fatal(path, ": ", err)
		}
	}
	var m access.Member
	call("/api/member", access.Member{Name: "второй"}, &m)
	var inv string
	call("/api/invite", hub.InviteReq{Member: m.ID, Hours: 1, Uses: 1}, &inv)
	join(pc, inv)
	pc.env = []string{"PATH="} // на втором ПК нет ffmpeg
	pc.start()

	versions := func() (srvV, pcV string, rel *hub.ReleaseView) {
		var r struct {
			Devices []hub.DeviceView
			Release *hub.ReleaseView
		}
		if c.Call(ctx, "/api/pulse", struct{}{}, &r) != nil {
			return
		}
		for _, d := range r.Devices {
			if d.Live == nil || !d.Online {
				continue
			}
			if d.ID == me.Device {
				srvV = d.Live.Version
			} else {
				pcV = d.Live.Version
			}
		}
		return srvV, pcV, r.Release
	}
	both := func(v string) func() bool {
		return func() bool { a, b, _ := versions(); return a == v && b == v }
	}
	soon(t, "оба ПК на связи", 15*time.Second, both("2.0.1"))

	tool := func(n string) string { // подделка вместо настоящего ffmpeg: важна только доставка
		p := filepath.Join(root, n)
		os.WriteFile(p, []byte("это "+n), 0o755)
		return p
	}
	publish := func(v, name string) {
		t.Helper()
		files, bodies := map[string]release.File{}, map[string][]byte{}
		for k, p := range map[string]string{"media-cluster": b.path[name], "ffmpeg": tool("ffmpeg"), "ffprobe": tool("ffprobe")} {
			sha, n, err := fsx.HashFile(ctx, p)
			if err != nil {
				t.Fatal(err)
			}
			files[release.Key(k)] = release.File{SHA: sha, Size: n}
			bodies[sha], _ = os.ReadFile(p)
		}
		s, _ := release.Sign(b.key, release.Manifest{Version: v, Files: files})
		var r hub.ReleaseResp
		call("/api/release-put", hub.ReleaseReq{Signed: &s}, &r)
		for _, f := range r.Missing {
			body := bodies[f.SHA]
			for off := 0; off < len(body); off += wire.Chunk {
				if _, err := c.Raw(ctx, "PUT", fmt.Sprintf("/release/%s?off=%d", f.SHA, off), body[off:min(len(body), off+wire.Chunk)]); err != nil {
					t.Fatal(err)
				}
			}
		}
		r = hub.ReleaseResp{}
		if call("/api/release-put", hub.ReleaseReq{Signed: &s}, &r); len(r.Missing) > 0 {
			t.Fatal("файлы не дошли")
		}
	}

	// Хорошая версия приходит посреди работы: файл должен досчитаться с первой попытки.
	work := t.TempDir()
	if err := agent.Allow(srv.dir, work); err != nil {
		t.Fatal(err)
	}
	n := 0
	add := func() string {
		n++
		src := filepath.Join(work, fmt.Sprintf("видео%d.bin", n))
		os.WriteFile(src, make([]byte, 3<<20), 0o644)
		st, _ := os.Stat(src)
		out := filepath.Join(work, "compressed", fmt.Sprintf("%d.bin", n))
		call("/api/add", hub.AddReq{Start: true, Files: []queue.New{{Kind: "check", Path: src, Out: out, Size: st.Size(), MTime: st.ModTime().UnixNano()}}}, nil)
		var ch hub.ChangesResp
		call("/api/changes", hub.ChangesReq{}, &ch)
		for _, j := range ch.Jobs {
			if j.Path == src {
				return j.ID
			}
		}
		t.Fatal("файл не добавился")
		return ""
	}
	job := func(id string) queue.View {
		var ch hub.ChangesResp
		c.Call(ctx, "/api/changes", hub.ChangesReq{}, &ch)
		for _, j := range ch.Jobs {
			if j.ID == id {
				return j
			}
		}
		return queue.View{}
	}
	id := add()
	soon(t, "файл взят", 15*time.Second, func() bool { return job(id).Status == queue.Leased })
	publish("2.0.2", "v2")
	soon(t, "обновились оба", 60*time.Second, both("2.0.2"))
	soon(t, "ffmpeg приехал на второй ПК", 10*time.Second, func() bool {
		x, _ := os.ReadFile(filepath.Join(guard.ToolsDir(pc.dir), filepath.Base(release.Key("ffmpeg"))))
		y, _ := os.ReadFile(filepath.Join(guard.ToolsDir(pc.dir), filepath.Base(release.Key("ffprobe"))))
		return string(x) == "это ffmpeg" && string(y) == "это ffprobe"
	})
	soon(t, "файл готов", 15*time.Second, func() bool { return job(id).Status == queue.Done })
	if j := job(id); j.Token > 1 {
		t.Errorf("обновление прервало файл: попыток %d", j.Token)
	}
	soon(t, "старая копия сторожа ушла", 10*time.Second, func() bool { return first.ProcessState != nil || runtime.GOOS != "windows" })

	// Сломанная версия: возвращается 2.0.2, второй ПК не тронут.
	publish(badV, bad)
	soon(t, "раздача остановлена", 80*time.Second, func() bool { _, _, r := versions(); return r != nil && r.Version == badV && r.Bad != "" })
	soon(t, "вернулись на 2.0.2", 20*time.Second, both("2.0.2"))
	if s := release.LoadState(pc.dir); s.State != "" {
		t.Errorf("второй ПК трогал сломанную версию: %+v", s)
	}
	if s := release.LoadState(srv.dir); s.State != release.Failed || s.Version != badV || s.Reason == "" {
		t.Errorf("%+v", s)
	} else {
		t.Log(s.Reason)
	}
	id = add()
	soon(t, "после откатов работа идёт", 30*time.Second, func() bool { return job(id).Status == queue.Done })
	publish("2.0.6", "v6")
	soon(t, "исправленная версия встала", 60*time.Second, both("2.0.6"))
}

func TestСторожПоднимаетИЗакрывает(t *testing.T) {
	t.Parallel()
	b := build(t, map[string][2]string{"v1": {"./cmd/media-cluster", "2.0.1"}})
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	x := newBox(t, t.TempDir(), "pc", b.path["v1"])
	if err := (setup.Server{Listen: addr}).Save(x.dir); err != nil {
		t.Fatal(err)
	}
	up := func() bool {
		r, err := (&http.Client{Timeout: time.Second}).Get("http://" + addr + "/api/hello")
		if err != nil {
			return false
		}
		io.Copy(io.Discard, r.Body)
		r.Body.Close()
		return true
	}
	down := func() bool { return !up() }
	g := x.start()
	soon(t, "сервер поднялся", 15*time.Second, up)
	if err := exec.Command(x.exe, "guard", "-dir", x.dir, "-notray").Run(); err != nil {
		t.Error("второй запуск должен тихо выйти:", err)
	}
	g.Process.Kill() // сторожа убили: сервер не должен остаться сиротой
	soon(t, "сервер закрылся вместе со сторожем", 10*time.Second, down)
	x.start()
	soon(t, "сервер снова поднялся", 15*time.Second, up)
	l, _ = net.Listen("tcp", "127.0.0.1:0") // так же работает кнопка «Открыть сервер для других»
	addr = l.Addr().String()
	l.Close()
	if err := (setup.Server{Listen: addr}).Save(x.dir); err != nil {
		t.Fatal(err)
	}
	soon(t, "сервер перешёл на новый адрес", 15*time.Second, up)
	if err := guard.Quit(x.dir); err != nil {
		t.Fatal(err)
	}
	soon(t, "всё закрыто", 5*time.Second, down)
}
