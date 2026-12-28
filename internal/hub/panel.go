package hub

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"mediacluster/internal/access"
	"mediacluster/internal/control"
	"mediacluster/internal/queue"
	"mediacluster/internal/ui"
	"mediacluster/internal/wire"
)

// DeviceView — ПК на экране.
type DeviceView struct {
	ID     string        `json:"id"`
	Name   string        `json:"name"`
	Member string        `json:"member"`
	OS     string        `json:"os"`
	Off    bool          `json:"off,omitempty"`
	Online bool          `json:"online"`
	Seen   time.Time     `json:"seen,omitzero"`
	May    bool          `json:"may"` // можно управлять
	Live   *Live         `json:"live,omitempty"`
	State  control.State `json:"state"`
	Busy   []string      `json:"busy,omitempty"` // карты, занятые чужими файлами
}

// PulseResp — всё, что меняется на экране, одним ответом.
type PulseResp struct {
	ChangesResp
	Now     time.Time     `json:"now"`
	Me      access.Member `json:"me"`
	Device  string        `json:"device"`
	All     control.State `json:"all"`
	Devices []DeviceView  `json:"devices"`
	Release *ReleaseView  `json:"release,omitempty"`
	Asks    []Ask         `json:"asks,omitempty"` // ПК ждут разрешения, видит владелец
}

// ControlReq — распоряжение для ПК, карты или всего кластера.
type ControlReq struct {
	Device string `json:"device"` // * — все
	Card   string `json:"card,omitempty"`
	Do     string `json:"do"`
	Hours  int    `json:"hours,omitempty"`
}

func boss(w access.Who) bool { return w.Member.Owner || w.Member.Control }

func (h *Hub) panel() {
	on(h, "pulse", func(_ context.Context, w access.Who, in ChangesReq) (any, error) {
		r := PulseResp{ChangesResp: h.changes(w, in.Since), Now: time.Now(), Me: w.Member, Device: w.Device.ID,
			All: h.ctl.Get(control.All), Devices: h.devices(w), Release: h.releaseView()}
		if w.Member.Owner {
			r.Asks = h.asks.waiting()
		}
		return r, nil
	})
	on(h, "job", func(_ context.Context, w access.Who, in JobReq) (any, error) {
		j, err := h.q.Get(in.ID)
		if err == nil && !see(w)(j.Owner, j.Source) {
			err = queue.ErrAbsent
		}
		return j, err
	})
	on(h, "control", h.control)

	h.mux.Handle("/", ui.Handler())
	h.mux.HandleFunc("GET /i/{code}", func(w http.ResponseWriter, r *http.Request) { ui.Page(w, "invite.html") })
	h.mux.HandleFunc("POST /web/join", h.webJoin)
	h.mux.HandleFunc("POST /web/{name}", h.web)
}

func (h *Hub) devices(w access.Who) []DeviceView {
	_, ds, _ := h.book.List()
	now, sees := time.Now(), see(w)
	l := []DeviceView{}
	for _, d := range ds {
		mine := d.Member == w.Member.ID
		if d.Web != "" || !mine && !boss(w) && !w.Member.SeeAll && !h.book.CanSend(w.Member.ID, d.ID) {
			continue
		}
		v := DeviceView{ID: d.ID, Name: d.Name, Member: d.Member, OS: d.OS, Off: d.Off, May: mine || boss(w), State: h.ctl.Get(d.ID)}
		if x, ok := h.live.Load(d.ID); ok {
			x := x.(Live)
			v.Live, v.Seen, v.Online = &x, x.seen, now.Sub(x.seen) < 20*time.Second
		}
		for _, j := range h.q.On(d.ID) {
			if !sees(j.Owner, j.Source) {
				v.Busy = append(v.Busy, j.Lease.Card)
			}
		}
		l = append(l, v)
	}
	return l
}

func (h *Hub) control(_ context.Context, w access.Who, in ControlReq) (any, error) {
	if in.Device == control.All {
		if !boss(w) {
			return nil, access.ErrDenied
		}
	} else {
		_, ds, _ := h.book.List()
		i := slices.IndexFunc(ds, func(d access.Device) bool { return d.ID == in.Device })
		if i < 0 {
			return nil, access.ErrAbsent
		}
		if ds[i].Member != w.Member.ID && !boss(w) {
			return nil, access.ErrDenied
		}
	}
	if len(in.Card) > 200 {
		return nil, queue.ErrBad
	}
	var f func(*control.State)
	drop := false
	switch {
	case in.Card != "" && in.Device != control.All:
		switch in.Do {
		case control.Paused, control.Off:
			f, drop = func(s *control.State) { s.Cards[in.Card] = in.Do }, in.Do == control.Off
		case "run":
			f = func(s *control.State) { delete(s.Cards, in.Card) }
		}
	case in.Card == "":
		switch in.Do {
		case "pause":
			f = func(s *control.State) { s.Pause = true }
		case "last":
			f = func(s *control.State) { s.Last, s.Pause = true, false }
		case "run":
			f = func(s *control.State) { s.Pause, s.Last, s.Until = false, false, time.Time{} }
		case "reserve":
			if in.Device == control.All || in.Hours < 0 || in.Hours > 24*30 {
				return nil, queue.ErrBad
			}
			d := time.Duration(in.Hours) * time.Hour
			if d == 0 {
				d = control.Forever
			}
			f, drop = func(s *control.State) { s.Until = time.Now().Add(d) }, true
		}
	}
	if f == nil {
		return nil, queue.ErrBad
	}
	if err := h.ctl.Change(in.Device, f); err != nil {
		return nil, err
	}
	h.q.Ring()
	if drop {
		return none{}, h.q.Release(in.Device, in.Card)
	}
	return none{}, nil
}

const cookie = "mc"

// web — те же вызовы для браузера: вход по ключу в cookie, без подписи.
func (h *Hub) web(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	out, err := func() (any, error) {
		// Чужой сайт не может поставить этот заголовок, значит не может и отправить команду.
		if r.Header.Get("X-Mc") != "1" {
			return nil, access.ErrDenied
		}
		c, err := r.Cookie(cookie)
		if err != nil {
			return nil, access.ErrUnknown
		}
		who, err := h.book.Web(c.Value)
		if err != nil {
			return nil, err
		}
		f := h.calls[name]
		if f == nil || !slices.Contains(ui.Calls, name) {
			return nil, queue.ErrAbsent
		}
		b, err := io.ReadAll(io.LimitReader(r.Body, wire.MaxBody))
		if err != nil {
			return nil, err
		}
		return f(r.Context(), who, b)
	}()
	ui.Reply(w, out, err)
}

func (h *Hub) webJoin(w http.ResponseWriter, r *http.Request) {
	var in JoinReq
	if r.Header.Get("X-Mc") != "1" || json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil {
		ui.Reply(w, nil, queue.ErrBad)
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		ui.Reply(w, nil, errors.New("укажи имя"))
		return
	}
	t, err := h.book.JoinWeb(in.Code, in.Name, time.Now())
	if err == nil {
		http.SetCookie(w, &http.Cookie{Name: cookie, Value: t, Path: "/", MaxAge: 365 * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	}
	ui.Reply(w, none{}, err)
}
