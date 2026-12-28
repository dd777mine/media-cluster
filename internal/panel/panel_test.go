package panel

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fresh(t *testing.T) *Panel {
	p := &Panel{dir: t.TempDir(), token: "секрет", host: "127.0.0.1:1"}
	p.token = strings.Repeat("a", 64)
	p.routes()
	return p
}

// Другие программы и сайты не должны достучаться до окна.
func TestТолькоСвоёОкно(t *testing.T) {
	p := fresh(t)
	for _, x := range []struct {
		name, method, path, host, cookie, mark string
		code                                   int
	}{
		{"вход по ключу", "GET", "/?k=" + p.token, p.host, "", "", 303},
		{"чужой ключ", "GET", "/?k=x", p.host, "", "", 403},
		{"без ключа", "POST", "/local/state", p.host, "", "1", 403},
		{"подмена адреса", "POST", "/local/state", "evil.example", p.token, "1", 403},
		{"чужая страница", "POST", "/local/state", p.host, p.token, "", 403},
		{"страница", "GET", "/", p.host, p.token, "", 200},
		{"своё окно", "POST", "/local/state", p.host, p.token, "1", 200},
		{"лишний вызов", "POST", "/web/claim", p.host, p.token, "1", 400},
		{"обход пути", "POST", "/web/x/pulse", p.host, p.token, "1", 400},
	} {
		r := httptest.NewRequest(x.method, x.path, strings.NewReader("{}"))
		r.Host = x.host
		if x.cookie != "" {
			r.AddCookie(&http.Cookie{Name: "mcl", Value: x.cookie})
		}
		if x.mark != "" {
			r.Header.Set("X-Mc", x.mark)
		}
		w := httptest.NewRecorder()
		p.ServeHTTP(w, r)
		if w.Code != x.code {
			t.Errorf("%s: %d вместо %d %s", x.name, w.Code, x.code, w.Body)
		}
	}
}

func TestСканер(t *testing.T) {
	p := fresh(t)
	root := t.TempDir()
	put := func(name string) {
		f := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, make([]byte, 2000), 0o644)
	}
	for _, f := range []string{"a/1.mp4", "a/2.MOV", "a/compressed/1.compressed.mp4", "b/WhatsApp Video/3.mp4", "c/заметка.txt"} {
		put(f)
	}
	x := p.prefs()
	x.Names = "whatsapp*"
	if err := p.savePrefs(x); err != nil {
		t.Fatal(err)
	}
	if err := p.startScan(root); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		m := p.folders().(map[string]any)
		if m["busy"].(bool) && time.Now().Before(end) {
			continue
		}
		l := m["list"].([]Folder)
		if len(l) != 2 || l[0].N != 2 || l[0].Done != 1 || l[0].Off || l[1].N != 1 || !l[1].Off {
			t.Fatalf("%+v", l)
		}
		break
	}
	p.scan.List = nil // как после перезапуска
	if l := p.folders().(map[string]any)["list"].([]Folder); len(l) != 2 {
		t.Error("результат не сохранился", l)
	}
}
