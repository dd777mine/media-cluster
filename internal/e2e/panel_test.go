package e2e

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"mediacluster/internal/access"
	"mediacluster/internal/hub"
	"mediacluster/internal/queue"
)

func (p *pc) do(t *testing.T, r hub.ControlReq) {
	t.Helper()
	if err := p.call("/api/control", r, nil); err != nil {
		t.Fatal(r, err)
	}
}

func (p *pc) pulse(t *testing.T) (r hub.PulseResp) {
	t.Helper()
	if err := p.call("/api/pulse", hub.ChangesReq{}, &r); err != nil {
		t.Fatal(err)
	}
	return
}

func (p *pc) percent(t *testing.T) float64 {
	for _, j := range p.pulse(t).Jobs {
		if j.Progress != nil {
			return j.Progress.Percent
		}
	}
	return -1
}

// Пауза замораживает работу, а не теряет её. «Занять ПК» возвращает файл в очередь.
func TestПаузаИЗанятыйПК(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a, _ := w.pair()
	f, d := a.file("a.mp4", 60<<20)
	id := a.add(f)[0]
	a.run(30 * time.Millisecond)
	busy := func(m map[queue.Status]int) bool { return m[queue.Leased] == 1 }
	a.wait(10*time.Second, "файл в работе", busy)
	me := a.conf.Device

	a.do(t, hub.ControlReq{Device: me, Card: "0", Do: "pause"})
	time.Sleep(600 * time.Millisecond)
	x := a.percent(t)
	time.Sleep(600 * time.Millisecond)
	if y := a.percent(t); x < 0 || x >= 100 || y != x {
		t.Fatalf("на паузе работа идёт: %.0f и %.0f", x, y)
	}
	a.do(t, hub.ControlReq{Device: me, Card: "0", Do: "run"})

	a.do(t, hub.ControlReq{Device: me, Do: "reserve", Hours: 2})
	a.wait(5*time.Second, "файл вернулся в очередь", func(m map[queue.Status]int) bool { return m[queue.Queued] == 1 })
	w.down() // бронь переживает перезапуск сервера
	w.up(nil)
	time.Sleep(500 * time.Millisecond)
	if p := a.pulse(t); p.Jobs[0].Status != queue.Queued || p.Devices[0].State.Until.IsZero() {
		t.Fatal("занятый ПК взял файл", p.Jobs[0].Status)
	}
	a.do(t, hub.ControlReq{Device: me, Do: "run"})
	a.wait(10*time.Second, "файл снова в работе", busy)

	// «Стоп после файла»: текущий доделать, следующий не брать.
	a.do(t, hub.ControlReq{Device: "*", Do: "last"})
	g, _ := a.file("b.mp4", 1000)
	a.add(g)
	a.wait(20*time.Second, "первый готов, второй ждёт", func(m map[queue.Status]int) bool { return m[queue.Done] == 1 && m[queue.Queued] == 1 })
	time.Sleep(300 * time.Millisecond)
	a.wait(time.Second, "второй всё ещё ждёт", func(m map[queue.Status]int) bool { return m[queue.Queued] == 1 })
	check(t, f, d)
	a.do(t, hub.ControlReq{Device: "*", Do: "run"})
	a.wait(10*time.Second, "оба готовы", func(m map[queue.Status]int) bool { return m[queue.Done] == 2 })
	_ = id
}

// Браузер входит по ссылке. Чужая страница и чужой человек ничего не могут.
func TestБраузер(t *testing.T) {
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
	f, _ := a.file("личное.mp4", 5000)
	id := a.add(f)[0]

	post := func(path, mark string, c *http.Cookie, in any) (*http.Response, string) {
		t.Helper()
		b, _ := json.Marshal(in)
		r, _ := http.NewRequest("POST", "http://"+w.addr+path, bytes.NewReader(b))
		if mark != "" {
			r.Header.Set("X-Mc", mark)
		}
		if c != nil {
			r.AddCookie(c)
		}
		x, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer x.Body.Close()
		var out bytes.Buffer
		out.ReadFrom(x.Body)
		return x, out.String()
	}
	for _, p := range []string{"/", "/app-нет", "/i/" + code, "/style.css", "/base.js"} {
		r, err := http.Get("http://" + w.addr + p)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if want := p != "/app-нет"; (r.StatusCode == 200) != want || !strings.Contains(r.Header.Get("Content-Security-Policy"), "script-src 'self'") {
			t.Error(p, r.StatusCode)
		}
	}
	if r, _ := post("/web/pulse", "1", nil, 0); r.StatusCode != 401 {
		t.Error("без входа", r.StatusCode)
	}
	r, s := post("/web/join", "1", nil, hub.JoinReq{Code: code, Name: "Телефон"})
	if r.StatusCode != 200 || len(r.Cookies()) != 1 {
		t.Fatal("вход", r.StatusCode, s)
	}
	c := r.Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Error("ключ браузера доступен странице")
	}
	if r, _ := post("/web/join", "1", nil, hub.JoinReq{Code: code, Name: "Ещё"}); r.StatusCode == 200 {
		t.Error("ссылка сработала дважды")
	}
	if r, _ := post("/web/pulse", "", c, struct{}{}); r.StatusCode == 200 {
		t.Error("команда чужого сайта принята")
	}
	if r, s := post("/web/pulse", "1", c, struct{}{}); r.StatusCode != 200 || strings.Contains(s, "личное") || strings.Contains(s, a.conf.Device) {
		t.Error("друг видит лишнее", r.StatusCode, s)
	}
	for path, in := range map[string]any{
		"/web/control": hub.ControlReq{Device: "*", Do: "pause"},
		"/web/act":     hub.ActReq{Action: "remove", IDs: []string{id}},
		"/web/job":     hub.JobReq{ID: id},
		"/web/member":  access.Member{ID: m.ID, Name: "x", ToAll: true},
		"/web/invite":  hub.InviteReq{Member: m.ID, Hours: 1, Uses: 1},
		"/web/claim":   struct{}{},
		"/web/add":     hub.AddReq{},
	} {
		if r, s := post(path, "1", c, in); r.StatusCode == 200 {
			t.Error("разрешено лишнее", path, s)
		}
	}
	if err := a.call("/api/control", hub.ControlReq{Device: "нет", Do: "pause"}, nil); !errors.Is(err, access.ErrAbsent) {
		t.Error(err)
	}
	m.Off = true
	if err := a.call("/api/member", m, nil); err != nil {
		t.Fatal(err)
	}
	if r, _ := post("/web/pulse", "1", c, struct{}{}); r.StatusCode != 401 {
		t.Error("отключённый участник вошёл")
	}
}
