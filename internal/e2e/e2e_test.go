// Сквозные проверки: настоящий hub, настоящие агенты, настоящие файлы и сеть, которая рвётся.
package e2e

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mediacluster/internal/access"
	"mediacluster/internal/agent"
	"mediacluster/internal/hub"
	"mediacluster/internal/queue"
	"mediacluster/internal/wire"
	"mediacluster/internal/worker"
)

func init() { log.SetOutput(io.Discard) }

// world — кластер, части которого можно ронять по отдельности.
type world struct {
	t     testing.TB
	dir   string
	addr  string
	h     *hub.Hub
	srv   *http.Server
	drops atomic.Int32 // каждая N-я передача рвётся; 0 — связь ровная
	n     atomic.Int32
}

func newWorld(t testing.TB) *world {
	w := &world{t: t, dir: t.TempDir()}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	w.addr = l.Addr().String()
	w.up(l)
	t.Cleanup(w.down)
	return w
}

func (w *world) up(l net.Listener) {
	w.t.Helper()
	var err error
	for i := 0; l == nil; i++ {
		if l, err = net.Listen("tcp", w.addr); err != nil && i > 50 {
			w.t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if w.h, err = hub.Open(hub.Options{Dir: filepath.Join(w.dir, "hub"), Tick: 20 * time.Millisecond, Compact: 20_000}); err != nil {
		w.t.Fatal(err)
	}
	h := w.h
	w.srv = &http.Server{ErrorLog: log.New(io.Discard, "", 0), Handler: http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		d := w.drops.Load()
		if d == 0 || w.n.Add(1)%d != 0 {
			h.ServeHTTP(rw, r)
			return
		}
		if rand.Intn(2) == 0 { // запрос выполнен, а ответ потерялся
			h.ServeHTTP(&lost{http.Header{}}, r)
		}
		panic(http.ErrAbortHandler)
	})}
	go w.srv.Serve(l)
}

type lost struct{ h http.Header }

func (l *lost) Header() http.Header         { return l.h }
func (l *lost) Write(b []byte) (int, error) { return len(b), nil }
func (l *lost) WriteHeader(int)             {}

func (w *world) down() {
	if w.h != nil {
		w.srv.Close()
		w.h.Close()
		w.h = nil
	}
}

type pc struct {
	w    *world
	dir  string
	work string
	c    *wire.Client
	conf agent.Config
	stop func()
}

func (w *world) join(name, code string) *pc {
	w.t.Helper()
	p := &pc{w: w, dir: filepath.Join(w.dir, name), work: filepath.Join(w.dir, name+"-видео"), stop: func() {}}
	os.MkdirAll(p.work, 0o755)
	var err error
	if p.conf, err = agent.Join(context.Background(), p.dir, "http://"+w.addr+"/i/"+code, name); err != nil {
		w.t.Fatal(err)
	}
	if err := agent.Allow(p.dir, p.work); err != nil {
		w.t.Fatal(err)
	}
	if p.c, err = p.conf.Client(p.dir); err != nil {
		w.t.Fatal(err)
	}
	return p
}

func (p *pc) run(delay time.Duration) {
	p.w.t.Helper()
	a, err := agent.New(agent.Options{Dir: p.dir, Beat: 30 * time.Millisecond, Pause: 20 * time.Millisecond,
		Cards: []agent.Card{{Name: "0", Runners: map[string]agent.Runner{"check": worker.Check{Delay: delay}}}}})
	if err != nil {
		p.w.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	p.stop = sync.OnceFunc(func() {
		cancel()
		if err := <-done; err != nil {
			p.w.t.Error(err)
		}
	})
	p.w.t.Cleanup(p.stop)
}

func (p *pc) call(path string, in, out any) error {
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	return p.c.Call(ctx, path, in, out)
}

func (p *pc) file(name string, size int) (queue.New, []byte) {
	p.w.t.Helper()
	b := make([]byte, size)
	rand.Read(b)
	path := filepath.Join(p.work, name)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		p.w.t.Fatal(err)
	}
	st, _ := os.Stat(path)
	return queue.New{Kind: "check", Path: path, Out: filepath.Join(p.work, "compressed", name), Size: st.Size(), MTime: st.ModTime().UnixNano()}, b
}

func (p *pc) add(fs ...queue.New) []string {
	p.w.t.Helper()
	var r []queue.Added
	if err := p.call("/api/add", hub.AddReq{Start: true, Files: fs}, &r); err != nil {
		p.w.t.Fatal(err)
	}
	var ids []string
	for _, a := range r {
		ids = append(ids, a.ID)
	}
	return ids
}

func (p *pc) wait(limit time.Duration, what string, ok func(map[queue.Status]int) bool) {
	p.w.t.Helper()
	var m map[queue.Status]int
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		m = nil
		if p.call("/api/counts", struct{}{}, &m) == nil && ok(m) {
			return
		}
	}
	var r hub.ChangesResp
	p.call("/api/changes", hub.ChangesReq{}, &r)
	for _, j := range r.Jobs {
		p.w.t.Logf("%s %s %s", j.Status, j.Path, j.Error)
	}
	p.w.t.Fatalf("не дождался: %s, есть %v", what, m)
}

func check(t testing.TB, f queue.New, src []byte) {
	t.Helper()
	got, err := os.ReadFile(f.Out)
	if err != nil {
		t.Fatal(err)
	}
	worker.Flip(got)
	if !bytes.Equal(got, src) {
		t.Fatalf("%s: результат повреждён", f.Out)
	}
	if orig, err := os.ReadFile(f.Path); err != nil || !bytes.Equal(orig, src) {
		t.Fatalf("%s: оригинал изменился", f.Path)
	}
	if st, _ := os.Stat(f.Out); st.ModTime().UnixNano()/1e6 != f.MTime/1e6 {
		t.Fatalf("%s: дата не сохранена", f.Out)
	}
}

func clean(t testing.TB, p *pc) {
	t.Helper()
	es, _ := os.ReadDir(filepath.Join(p.work, "compressed"))
	for _, e := range es {
		if strings.Contains(e.Name(), "mc-part") {
			t.Errorf("остался мусор %s", e.Name())
		}
	}
}

func (w *world) pair() (a, b *pc) {
	w.t.Helper()
	code, err := w.h.OwnerCode()
	if err != nil {
		w.t.Fatal(err)
	}
	a = w.join("дом", code)
	var acc hub.AccessResp
	if err := a.call("/api/access", struct{}{}, &acc); err != nil {
		w.t.Fatal(err)
	}
	if err := a.call("/api/invite", hub.InviteReq{Member: acc.Me, Hours: 1, Uses: 1}, &code); err != nil {
		w.t.Fatal(err)
	}
	return a, w.join("сервер", code)
}

// Сеть рвётся, hub и агенты перезапускаются. Каждый файл должен дойти целым.
func TestПлохаяСетьИПерезапуски(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a, b := w.pair()
	w.drops.Store(7)
	var fs []queue.New
	var data [][]byte
	for i := range 14 {
		f, d := a.file(fmt.Sprintf("видео %d.mp4", i), 1+rand.Intn(9<<20))
		fs, data = append(fs, f), append(data, d)
	}
	for {
		var r []queue.Added
		if a.call("/api/add", hub.AddReq{Start: true, Files: fs}, &r) == nil {
			break
		}
	}
	a.run(8 * time.Millisecond)
	b.run(8 * time.Millisecond)
	for i := range 6 {
		time.Sleep(250 * time.Millisecond)
		switch i % 3 {
		case 0:
			w.down()
			time.Sleep(100 * time.Millisecond)
			w.up(nil)
		case 1:
			b.stop()
			b.run(8 * time.Millisecond)
		case 2:
			a.stop()
			a.run(8 * time.Millisecond)
		}
	}
	a.wait(40*time.Second, "все готовы", func(m map[queue.Status]int) bool { return m[queue.Done] == len(fs) })
	for i := range fs {
		check(t, fs[i], data[i])
	}
	a.stop()
	b.stop()
	clean(t, a)
	time.Sleep(50 * time.Millisecond)
}

// Работает только чужой ПК: файл едет туда и обратно, на hub ничего не остаётся.
func TestЧужойПК(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a, b := w.pair()
	f, d := a.file("большой.mkv", 21<<20)
	a.add(f)
	b.run(0)
	// Источник только раздаёт: карта у него есть, но такой работы он не умеет.
	ag, err := agent.New(agent.Options{Dir: a.dir, Beat: 30 * time.Millisecond, Pause: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { ag.Run(ctx); close(done) }()
	defer func() { stop(); <-done }()
	a.wait(20*time.Second, "файл готов", func(m map[queue.Status]int) bool { return m[queue.Done] == 1 })
	check(t, f, d)
	for range 100 {
		if es, _ := os.ReadDir(filepath.Join(w.dir, "hub", "blobs")); len(es) == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("на hub остались файлы")
}

// hub умер надолго посреди файла: ПК доделывает своё и сдаёт, когда связь вернётся.
func TestHubУпалПосредиФайла(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a, _ := w.pair()
	f, d := a.file("a.mp4", 6<<20)
	a.add(f)
	a.run(40 * time.Millisecond)
	a.wait(5*time.Second, "начал", func(m map[queue.Status]int) bool { return m[queue.Leased] == 1 })
	w.down()
	for range 200 {
		if _, err := os.Stat(f.Out); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	check(t, f, d)
	w.up(nil)
	a.wait(10*time.Second, "сдал", func(m map[queue.Status]int) bool { return m[queue.Done] == 1 })
}

// Чужой файл на месте результата не перезаписывается, повтор заменяет только своё.
func TestНеПерезаписывать(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a, _ := w.pair()
	f, d := a.file("a.mp4", 1000)
	g, _ := a.file("b.mp4", 1000)
	os.MkdirAll(filepath.Dir(g.Out), 0o755)
	os.WriteFile(g.Out, []byte("моё"), 0o644)
	ids := a.add(f, g)
	a.run(0)
	a.wait(10*time.Second, "один готов", func(m map[queue.Status]int) bool { return m[queue.Done] == 1 && m[queue.Leased] == 0 })
	if b, _ := os.ReadFile(g.Out); string(b) != "моё" {
		t.Fatal("чужой файл перезаписан")
	}
	if err := a.call("/api/act", hub.ActReq{Action: "retry", IDs: ids[:1]}, nil); err != nil {
		t.Fatal(err)
	}
	a.wait(10*time.Second, "повтор", func(m map[queue.Status]int) bool { return m[queue.Done] == 1 && m[queue.Leased] == 0 })
	check(t, f, d)
}

// Посторонние и участники без прав ничего не получают.
func TestБезопасность(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a, _ := w.pair()
	var m access.Member
	if err := a.call("/api/member", access.Member{Name: "Друг"}, &m); err != nil {
		t.Fatal(err)
	}
	var code string
	if err := a.call("/api/invite", hub.InviteReq{Member: m.ID, Hours: 1, Uses: 1}, &code); err != nil {
		t.Fatal(err)
	}
	fr := w.join("друг", code)
	f, _ := a.file("личное.mp4", 5000)
	id := a.add(f)[0]
	deny := func(what string, err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Errorf("%s: %v", what, err)
		}
	}
	ff, _ := fr.file("x.mp4", 10)
	deny("друг отправляет без права", fr.call("/api/add", hub.AddReq{Files: []queue.New{ff}}, nil), access.ErrDenied)
	deny("друг выдаёт приглашения", fr.call("/api/invite", hub.InviteReq{Member: m.ID, Hours: 1, Uses: 1}, nil), access.ErrDenied)
	deny("друг меняет права", fr.call("/api/member", access.Member{ID: m.ID, Name: "x", ToAll: true}, nil), access.ErrDenied)
	deny("друг останавливает чужое", fr.call("/api/act", hub.ActReq{Action: "stop", IDs: []string{id}}, nil), access.ErrDenied)
	var ch hub.ChangesResp
	if err := fr.call("/api/changes", hub.ChangesReq{}, &ch); err != nil || len(ch.Jobs) != 0 {
		t.Error("друг видит чужие файлы", len(ch.Jobs), err)
	}
	_, err := fr.c.Raw(context.Background(), "GET", "/blob/src/"+id+"/0?off=0", nil)
	deny("друг качает чужой файл", err, queue.ErrStale)
	_, err = fr.c.Raw(context.Background(), "PUT", "/blob/src/"+id+"/0?off=0", []byte("x"))
	deny("друг подменяет чужой файл", err, access.ErrDenied)
	for _, p := range []string{"/blob/src/..%2f..%2fhub.key/0?off=0", "/blob/x/" + id + "/0?off=0"} {
		if b, err := a.c.Raw(context.Background(), "GET", p, nil); err == nil {
			t.Errorf("%s отдал %d байт", p, len(b))
		}
	}
	_, evil, _ := ed25519.GenerateKey(nil)
	deny("чужой ключ", wire.NewClient(a.conf.Addrs, a.conf.Hub, a.conf.Device, evil).Call(context.Background(), "/api/counts", struct{}{}, nil), wire.ErrSign)
	deny("поддельный hub", wire.NewClient(a.conf.Addrs, evil.Public().(ed25519.PublicKey), a.conf.Device, evil).Call(context.Background(), "/api/counts", struct{}{}, nil), wire.ErrHub)
	if r, err := http.Post("http://"+w.addr+"/api/changes", "application/json", strings.NewReader("{}")); err != nil || r.StatusCode != 401 {
		t.Error("запрос без подписи принят")
	}
	if err := a.call("/api/device", hub.DeviceReq{ID: fr.conf.Device, Off: true}, nil); err != nil {
		t.Fatal(err)
	}
	deny("отключённый ПК", fr.call("/api/counts", struct{}{}, nil), access.ErrOff)
}

// Перехваченный запрос нельзя повторить, даже байт в байт.
func TestПовторЗапроса(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a, _ := w.pair()
	var saved *http.Request
	var body []byte
	a.c.HTTP = &http.Client{Transport: tap(func(r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		saved = r.Clone(context.Background())
	})}
	if err := a.call("/api/counts", struct{}{}, nil); err != nil {
		t.Fatal(err)
	}
	saved.Body = io.NopCloser(bytes.NewReader(body))
	r, err := http.DefaultTransport.RoundTrip(saved)
	if err != nil || r.StatusCode != 401 {
		t.Fatal("повтор принят", err)
	}
	r.Body.Close()
}

type tap func(*http.Request)

func (f tap) RoundTrip(r *http.Request) (*http.Response, error) {
	f(r)
	return http.DefaultTransport.RoundTrip(r)
}
