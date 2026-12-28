package release

import (
	"crypto/ed25519"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestПодпись(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(nil)
	_, other, _ := ed25519.GenerateKey(nil)
	defer func() { Pub = "" }()
	m := Manifest{Version: "2.1.0", Files: map[string]File{"windows-amd64/a.exe": {SHA: strings.Repeat("a", 64), Size: 5}}}
	good, _ := Sign(key, m)
	if _, err := good.Open(); err != ErrOff {
		t.Fatal("без ключа обновлений быть не должно:", err)
	}
	Pub = hex.EncodeToString(pub)
	if g, err := good.Open(); err != nil || g.Version != "2.1.0" {
		t.Fatal(err)
	}
	if s, _ := Sign(other, m); true {
		if _, err := s.Open(); err != ErrSign {
			t.Fatal("чужая подпись принята")
		}
	}
	bad := good
	bad.Body = append([]byte{}, good.Body...)
	bad.Body[15] ^= 1
	if _, err := bad.Open(); err != ErrSign {
		t.Fatal("изменённый состав принят")
	}
	m.Version = "../2"
	if s, _ := Sign(key, m); true {
		if _, err := s.Open(); err == nil {
			t.Fatal("кривой номер принят")
		}
	}
}

func TestНомера(t *testing.T) {
	for _, x := range [][2]string{{"2.0.1", "2.0.0"}, {"2.0.10", "2.0.9"}, {"2.1.0", "2.0.99"}, {"2.0.0", "2.0.0-dev"}, {"3.0.0-dev", "2.9.9"}} {
		if !Newer(x[0], x[1]) || Newer(x[1], x[0]) || Newer(x[0], x[0]) {
			t.Error(x)
		}
	}
}

func TestДанныеСервера(t *testing.T) {
	d := t.TempDir()
	pub, _, _ := ed25519.GenerateKey(nil)
	a, b := filepath.Join(d, "a"), filepath.Join(d, "b")
	body := strings.Repeat("программа", 1000)
	read := func(p string) (Offer, int64, bool) {
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		return ReadOffer(f)
	}
	os.WriteFile(a, []byte(body), 0o644)
	if _, n, ok := read(a); ok || n != int64(len(body)) {
		t.Fatal("нашлось то, чего нет")
	}
	os.WriteFile(a, append([]byte(body), Offer{"http://10.0.0.1:8095", "код", pub}.Tail()...), 0o644)
	if o, n, ok := read(a); !ok || n != int64(len(body)) || o.Code != "код" || !o.Hub.Equal(pub) {
		t.Fatal("данные не прочитались")
	}
	if err := Copy(a, b); err != nil {
		t.Fatal(err)
	}
	if c, _ := os.ReadFile(b); string(c) != body {
		t.Fatal("установленная копия должна быть без данных приглашения")
	}
	for _, s := range []string{"", mark, "\xff\xff\xff\xff" + mark, "xx\x02\x00\x00\x00" + mark} {
		os.WriteFile(a, []byte(s), 0o644)
		if _, _, ok := read(a); ok {
			t.Errorf("принято %q", s)
		}
	}
}
