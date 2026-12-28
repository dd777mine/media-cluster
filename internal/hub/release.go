package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"

	"mediacluster/internal/access"
	"mediacluster/internal/blob"
	"mediacluster/internal/fsx"
	"mediacluster/internal/queue"
	"mediacluster/internal/release"
	"mediacluster/internal/wire"
)

// GuardEnv: программа запущена сторожем и умеет обновляться сама.
const GuardEnv = "MC_GUARD"

// rollout — текущая версия и ход её установки.
type rollout struct {
	mu     sync.Mutex
	files  *blob.Store
	signed release.Signed
	man    release.Manifest
	first  string    // ПК, который пробует версию раньше остальных
	since  time.Time // когда ему разрешили
	good   time.Time // когда на нём впервые заработало
	bad    string    // почему раздача остановлена
	again  int64     // меняется, когда владелец разрешает попробовать снова
}

// ReleaseReq — вопрос ПК, есть ли для него новая версия.
type ReleaseReq struct {
	Signed *release.Signed `json:"signed,omitempty"` // только владелец: выложить версию
	Retry  bool            `json:"retry,omitempty"`  // только владелец: снова разрешить раздачу
}

type ReleaseResp struct {
	Signed  *release.Signed `json:"signed,omitempty"`
	Go      bool            `json:"go"`
	Again   int64           `json:"again,omitempty"`   // отметка повтора: прежние неудачи не считаются
	Missing []release.File  `json:"missing,omitempty"` // каких файлов ещё нет на сервере
}

// ReleaseView — строка об обновлении на экране.
type ReleaseView struct {
	Version string `json:"version"`
	Bad     string `json:"bad,omitempty"`
	Server  string `json:"server"` // версия самого сервера
	Manual  bool   `json:"manual,omitempty"`
}

func relName(sha string) string { return "rel-" + sha }

// ReleaseFile — где сервер хранит файл версии. Нужен сторожу на том же ПК.
func ReleaseFile(hubDir, sha string) string {
	return filepath.Join(hubDir, "releases", relName(sha))
}

// ReadRelease читает выложенную версию с диска сервера.
func ReadRelease(hubDir string) (release.Signed, error) {
	var s release.Signed
	b, err := os.ReadFile(filepath.Join(hubDir, "release.json"))
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	return s, err
}

// ReleaseMark меняется, когда владелец выкладывает версию или разрешает попробовать снова.
func ReleaseMark(hubDir string) int64 {
	if st, err := os.Stat(filepath.Join(hubDir, "release.json")); err == nil {
		return st.ModTime().UnixNano()
	}
	return 0
}

func (h *Hub) openReleases() error {
	r := &h.rel
	var err error
	// Программа весит мегабайты: запас, отложенный под видео, ей мешать не должен.
	if r.files, err = blob.Open(filepath.Join(h.opt.Dir, "releases"), min(h.opt.Reserve, 1<<30)); err != nil {
		return err
	}
	if s, err := ReadRelease(h.opt.Dir); err == nil {
		if m, err := s.Open(); err == nil {
			r.signed, r.man, r.again = s, m, ReleaseMark(h.opt.Dir)
		} else {
			log.Printf("[Media-Cluster] выложенная версия не принята: %v", err)
		}
	}
	return nil
}

func (h *Hub) releases() {
	on(h, "release", func(_ context.Context, w access.Who, _ none) (any, error) { return h.offer(w), nil })
	owner(h, "release-put", h.putRelease)
	h.mux.HandleFunc("/release/{sha}", func(w http.ResponseWriter, r *http.Request) {
		who, body, err := h.auth(r)
		var v any
		if err == nil {
			v, err = h.releaseFile(r, who, body)
		}
		h.srv.Reply(w, r, v, err)
	})
	h.mux.HandleFunc("GET /get/{code}/{os}", h.download)
}

// offer решает, можно ли этому ПК обновляться: сначала сервер, потом один ПК, потом остальные.
func (h *Hub) offer(w access.Who) ReleaseResp {
	r := &h.rel
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.man.Version == "" {
		return ReleaseResp{}
	}
	out := ReleaseResp{Signed: &r.signed, Again: r.again}
	now := time.Now()
	switch {
	case r.bad != "" || w.Device.Web != "":
	case release.Newer(r.man.Version, release.Version) && r.man.Files[release.Key("media-cluster")].SHA != "":
	case h.trial(): // сервер сам ещё на пробе: он может вернуться к прежней версии
	case !r.good.IsZero() && now.Sub(r.good) >= h.opt.Soak:
		out.Go = true
	case r.first == "" || r.first != w.Device.ID && now.Sub(r.since) > 15*time.Minute && r.good.IsZero():
		r.first, r.since = w.Device.ID, now
		out.Go = true
	default:
		out.Go = r.first == w.Device.ID
	}
	return out
}

// trial: сторож этого сервера ещё не подтвердил новую версию.
func (h *Hub) trial() bool {
	return os.Getenv(GuardEnv) != "" && release.LoadState(filepath.Dir(h.opt.Dir)).State == release.Trial
}

// noteVersion следит, заработала ли новая версия на первом ПК.
func (h *Hub) noteVersion(w access.Who, l *Live) {
	r := &h.rel
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.man.Version == "" {
		return
	}
	if l.Failed == r.man.Version && r.bad == "" && l.Again == r.again {
		r.bad = fmt.Sprintf("на ПК «%s» версия %s не заработала, вернулась прежняя", w.Device.Name, r.man.Version)
		log.Print("[Media-Cluster] раздача остановлена: ", r.bad)
	}
	if l.Version == r.man.Version && r.good.IsZero() {
		r.good = time.Now()
	}
}

func (h *Hub) putRelease(in ReleaseReq) (any, error) {
	r := &h.rel
	if in.Retry {
		r.mu.Lock()
		defer r.mu.Unlock()
		now := time.Now()
		err := os.Chtimes(filepath.Join(h.opt.Dir, "release.json"), now, now)
		r.bad, r.first, r.good, r.again = "", "", time.Time{}, ReleaseMark(h.opt.Dir)
		return ReleaseResp{}, err
	}
	if in.Signed == nil {
		return nil, queue.ErrBad
	}
	m, err := in.Signed.Open()
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if release.Newer(r.man.Version, m.Version) {
		return nil, fmt.Errorf("на сервере уже новее: %s", r.man.Version)
	}
	var out ReleaseResp
	for _, f := range m.Files {
		n, done := r.files.Offset(relName(f.SHA))
		if !done && n >= f.Size {
			done = r.files.Finish(h.ctx, relName(f.SHA), f.Size, f.SHA) == nil
		}
		if !done {
			out.Missing = append(out.Missing, f)
		}
	}
	if len(out.Missing) > 0 {
		return out, nil
	}
	b, err := json.Marshal(in.Signed)
	if err == nil {
		err = fsx.WriteFile(filepath.Join(h.opt.Dir, "release.json"), b)
	}
	if err != nil {
		return nil, err
	}
	r.signed, r.man, r.bad, r.first, r.good, r.again = *in.Signed, m, "", "", time.Time{}, ReleaseMark(h.opt.Dir)
	keep := map[string]bool{}
	for _, f := range m.Files {
		keep[relName(f.SHA)] = true
	}
	es, _ := os.ReadDir(filepath.Join(h.opt.Dir, "releases"))
	for _, e := range es {
		if !keep[e.Name()] {
			os.Remove(filepath.Join(h.opt.Dir, "releases", e.Name()))
		}
	}
	log.Printf("[Media-Cluster] выложена версия %s", m.Version)
	return out, nil
}

func (h *Hub) releaseFile(r *http.Request, who access.Who, body []byte) (any, error) {
	name := relName(r.PathValue("sha"))
	off, _ := strconv.ParseInt(r.URL.Query().Get("off"), 10, 64)
	switch r.Method {
	case http.MethodPut:
		if !who.Member.Owner {
			return nil, access.ErrDenied
		}
		if off+int64(len(body)) > 2<<30 {
			return nil, queue.ErrBad
		}
		n, err := h.rel.files.Write(name, off, body)
		return map[string]int64{"off": n}, err
	case http.MethodGet:
		if r.URL.Query().Has("pos") {
			n, _ := h.rel.files.Offset(name)
			return map[string]int64{"off": n}, nil
		}
		return h.rel.files.ReadAt(name, off, wire.Chunk)
	}
	return nil, queue.ErrBad
}

// download отдаёт программу, в конец которой дописаны адрес сервера и код приглашения.
func (h *Hub) download(w http.ResponseWriter, r *http.Request) {
	code, goos := r.PathValue("code"), r.PathValue("os")
	if !h.book.ValidInvite(code, time.Now()) {
		http.Error(w, "Ссылка больше не действует. Попроси новую.", http.StatusNotFound)
		return
	}
	if goos != "windows" && goos != "linux" {
		http.NotFound(w, r)
		return
	}
	name := "media-cluster" + release.Ext(goos)
	h.rel.mu.Lock()
	sha := h.rel.man.Files[goos+"-amd64/"+name].SHA
	h.rel.mu.Unlock()
	path := ReleaseFile(h.opt.Dir, sha)
	if sha == "" {
		if goos != runtime.GOOS || runtime.GOARCH != "amd64" {
			http.Error(w, "Программы для этой системы на сервере пока нет.", http.StatusNotFound)
			return
		}
		path, _ = os.Executable()
	}
	f, err := os.Open(path)
	if err != nil {
		http.Error(w, "Файл программы не открылся.", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	_, n, _ := release.ReadOffer(f)
	tail := release.Offer{Addr: "http://" + r.Host, Code: code, Hub: h.Public()}.Tail()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", strconv.FormatInt(n+int64(len(tail)), 10))
	if _, err := io.Copy(w, io.NewSectionReader(f, 0, n)); err == nil {
		w.Write(tail)
	}
}

func (h *Hub) releaseView() *ReleaseView {
	r := &h.rel
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.man.Version == "" {
		return nil
	}
	return &ReleaseView{Version: r.man.Version, Bad: r.bad, Server: release.Version, Manual: os.Getenv(GuardEnv) == ""}
}

// SelfResp — коротко о себе для значка в трее.
type SelfResp struct {
	Name    string `json:"name"`
	Pause   bool   `json:"pause"` // этот ПК или весь кластер на паузе
	Last    bool   `json:"last"`
	Until   bool   `json:"until"` // ПК занят хозяином
	Working int    `json:"working"`
	Left    int    `json:"left"`
	Done    int    `json:"done"`
	Bad     int    `json:"bad"`
}

func (h *Hub) self(_ context.Context, w access.Who, _ none) (any, error) {
	s, all, m := h.ctl.Get(w.Device.ID), h.ctl.Get("*"), h.q.Counts(see(w))
	return SelfResp{Name: w.Device.Name, Pause: s.Pause || all.Pause, Last: s.Last || all.Last, Until: time.Now().Before(s.Until),
		Working: len(h.q.On(w.Device.ID)), Left: m[queue.Queued] + m[queue.Leased] + m[queue.Deliver], Done: m[queue.Done], Bad: m[queue.Failed]}, nil
}
