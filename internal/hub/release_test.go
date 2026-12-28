package hub

import (
	"crypto/ed25519"
	"encoding/hex"
	"io"
	"log"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mediacluster/internal/access"
	"mediacluster/internal/release"
)

func who(id string) access.Who { return access.Who{Device: access.Device{ID: id, Name: id}} }

func TestПорядокРаздачи(t *testing.T) {
	log.SetOutput(io.Discard)
	pub, key, _ := ed25519.GenerateKey(nil)
	release.Pub, release.Version = hex.EncodeToString(pub), "2.0.1"
	defer func() { release.Pub, release.Version = "", "2.0.0-dev" }()
	state := t.TempDir()
	h, err := Open(Options{Dir: filepath.Join(state, "hub"), Soak: 80 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	put := func(v string) {
		t.Helper()
		s, _ := release.Sign(key, release.Manifest{Version: v})
		if _, err := h.putRelease(ReleaseReq{Signed: &s}); err != nil {
			t.Fatal(err)
		}
	}
	goes := func(id string) bool { return h.offer(who(id)).Go }
	put("2.0.2")
	t.Setenv(GuardEnv, "1")
	release.State{State: release.Trial, Version: "2.0.2"}.Save(state)
	if goes("a") {
		t.Fatal("сервер на пробе не должен раздавать версию")
	}
	release.State{}.Save(state)
	if !goes("a") || goes("b") || goes("c") || !goes("a") {
		t.Fatal("первым обновляется ровно один ПК")
	}
	h.noteVersion(who("a"), &Live{Version: "2.0.2"})
	if goes("b") {
		t.Fatal("остальные ждут, пока версия поработает")
	}
	time.Sleep(100 * time.Millisecond)
	if !goes("b") || !goes("c") {
		t.Fatal("версия проверена, можно всем")
	}
	h.noteVersion(who("c"), &Live{Version: "2.0.1", Failed: "2.0.2", Again: h.offer(who("c")).Again})
	if goes("b") || h.releaseView().Bad == "" {
		t.Fatal("одна неудача останавливает раздачу")
	}
	old := h.offer(who("c")).Again
	time.Sleep(20 * time.Millisecond)
	if _, err := h.putRelease(ReleaseReq{Retry: true}); err != nil {
		t.Fatal(err)
	}
	h.noteVersion(who("c"), &Live{Version: "2.0.1", Failed: "2.0.2", Again: old})
	if !goes("c") {
		t.Fatal("прежняя неудача не должна мешать повтору")
	}
	s, _ := release.Sign(key, release.Manifest{Version: "2.0.1"})
	if _, err := h.putRelease(ReleaseReq{Signed: &s}); err == nil {
		t.Fatal("старая версия поверх новой принята")
	}
	s.Sig[0] ^= 1
	if _, err := h.putRelease(ReleaseReq{Signed: &s}); err != release.ErrSign {
		t.Fatal(err)
	}
}

func TestСкачиваниеПоСсылке(t *testing.T) {
	h, err := Open(Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	code, err := h.OwnerCode()
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://10.1.1.1:8095"+path, nil))
		return w
	}
	r := get("/get/" + code + "/" + strings.TrimSuffix(release.Key(""), "-amd64/"+release.Ext("windows")))
	if r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	f, _ := os.Create(t.TempDir() + "/x")
	defer f.Close()
	f.Write(r.Body.Bytes())
	o, _, ok := release.ReadOffer(f)
	if !ok || o.Addr != "http://10.1.1.1:8095" || o.Code != code || !o.Hub.Equal(h.Public()) {
		t.Fatalf("%v %+v", ok, o)
	}
	if c := get("/get/чужой/windows").Code; c != 404 {
		t.Fatal("чужой код отдал программу:", c)
	}
	if c := get("/get/" + code + "/plan9").Code; c != 404 {
		t.Fatal(c)
	}
}
