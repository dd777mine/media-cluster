package hub

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"mediacluster/internal/access"
	"mediacluster/internal/blob"
	"mediacluster/internal/queue"
	"mediacluster/internal/release"
	"mediacluster/internal/wire"
)

const maxWait = 25 * time.Second

// JoinReq — подключение нового устройства по коду.
type JoinReq struct {
	Code string            `json:"code"`
	Name string            `json:"name"`
	OS   string            `json:"os"`
	Key  ed25519.PublicKey `json:"key"`
}

// ClaimReq — свободная карта просит работу.
type ClaimReq struct {
	Card  string   `json:"card"`
	Kinds []string `json:"kinds"`
	Wait  int      `json:"wait"` // сколько секунд готов ждать
}

// ClaimResp — выданная задача или ничего.
type ClaimResp struct {
	Job *queue.Job `json:"job"`
}

type SyncReq struct {
	Held []queue.Held `json:"held"`
	Live *Live        `json:"live,omitempty"` // только у агента
}

// Live — что ПК сообщает о себе. Живёт в памяти.
type Live struct {
	Version string     `json:"version"`
	Free    int64      `json:"free"` // место на диске программы
	Cards   []CardLive `json:"cards"`
	Update  string     `json:"update,omitempty"` // стадия обновления
	Failed  string     `json:"failed,omitempty"` // версия, которая здесь не заработала
	Again   int64      `json:"again,omitempty"`
	Note    string     `json:"note,omitempty"` // что мешает работать
	seen    time.Time
}

// CardLive — карта и её датчики. Нет данных — нули.
type CardLive struct {
	Name  string `json:"name"`
	Temp  int    `json:"temp,omitempty"`
	Load  int    `json:"load,omitempty"`
	Free  int    `json:"free,omitempty"` // МБ
	Total int    `json:"total,omitempty"`
}

type AddReq struct {
	Start bool        `json:"start"`
	Files []queue.New `json:"files"`
}

type ActReq struct {
	Action string          `json:"action"`
	IDs    []string        `json:"ids"`
	All    bool            `json:"all,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
}

// JobReq — сообщение о конкретной задаче.
type JobReq struct {
	ID      string       `json:"id"`
	Token   uint64       `json:"token,omitempty"`
	Ver     int          `json:"ver,omitempty"`
	Card    string       `json:"card,omitempty"`
	Size    int64        `json:"size,omitempty"`
	MTime   int64        `json:"mtime,omitempty"`
	SHA     string       `json:"sha,omitempty"`
	Missing bool         `json:"missing,omitempty"`
	Class   queue.Class  `json:"class,omitempty"`
	Reason  string       `json:"reason,omitempty"`
	Report  queue.Report `json:"report,omitzero"`
}

type ChangesReq struct {
	Since uint64 `json:"since"`
}

type ChangesResp struct {
	Rev     uint64       `json:"rev"`
	Full    bool         `json:"full"`
	More    bool         `json:"more"` // есть ещё, запросить сразу
	Jobs    []queue.View `json:"jobs"`
	Removed []string     `json:"removed,omitempty"`
}

type InviteReq struct {
	Member string `json:"member"`
	Hours  int    `json:"hours"`
	Uses   int    `json:"uses"`
}

type DeviceReq struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Off  bool   `json:"off"`
}

type AccessResp struct {
	Me      string          `json:"me"`
	Members []access.Member `json:"members"`
	Devices []access.Device `json:"devices"`
	Groups  []access.Group  `json:"groups"`
}

type none struct{}

// on регистрирует обработчик: подпись проверена, участник известен.
func on[T any](h *Hub, path string, f func(context.Context, access.Who, T) (any, error)) {
	c := func(ctx context.Context, who access.Who, body []byte) (any, error) {
		var in T
		if json.Unmarshal(body, &in) != nil {
			return nil, queue.ErrBad
		}
		return f(ctx, who, in)
	}
	h.calls[path] = c
	h.mux.HandleFunc("POST /api/"+path, func(w http.ResponseWriter, r *http.Request) {
		who, body, err := h.auth(r)
		if err != nil {
			h.srv.Reply(w, r, nil, err)
			return
		}
		out, err := c(r.Context(), who, body)
		h.srv.Reply(w, r, out, err)
	})
}

type call func(context.Context, access.Who, []byte) (any, error)

// owner — то же, но только для владельца.
func owner[T any](h *Hub, path string, f func(T) (any, error)) {
	on(h, path, func(_ context.Context, who access.Who, in T) (any, error) {
		if !who.Member.Owner {
			return nil, access.ErrDenied
		}
		return f(in)
	})
}

func (h *Hub) auth(r *http.Request) (access.Who, []byte, error) {
	var who access.Who
	_, body, err := h.srv.Check(r, func(dev string, _ []byte) (ed25519.PublicKey, error) {
		var err error
		who, err = h.book.Identify(dev)
		return who.Device.Key, err
	})
	return who, body, err
}

func see(w access.Who) func(owner, source string) bool {
	return func(owner, source string) bool {
		return w.Member.Owner || w.Member.SeeAll || owner == w.Member.ID || source == w.Device.ID
	}
}

func (h *Hub) routes() {
	h.mux.HandleFunc("GET /api/hello", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"app": "media-cluster", "key": h.Public(), "version": release.Version})
	})
	h.mux.HandleFunc("POST /api/ask", h.ask)
	owner(h, "answer", func(in AnswerReq) (any, error) { return h.answer(context.Background(), in) })
	// ПК уходит сам: отключаем его ключ и возвращаем его задачи в очередь.
	on(h, "leave", func(_ context.Context, w access.Who, _ none) (any, error) {
		if err := h.book.SetDevice(w.Device.ID, "", true); err != nil {
			return nil, err
		}
		return none{}, h.q.Release(w.Device.ID, "")
	})
	h.mux.HandleFunc("POST /api/join", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 4096) // сюда стучатся ещё не знакомые
		var in JoinReq
		_, _, err := h.srv.Check(r, func(_ string, b []byte) (ed25519.PublicKey, error) {
			if json.Unmarshal(b, &in) != nil {
				return nil, queue.ErrBad
			}
			return in.Key, nil
		})
		if err != nil {
			h.srv.Reply(w, r, nil, err)
			return
		}
		d, err := h.book.Join(in.Code, in.Name, in.OS, in.Key, time.Now())
		h.srv.Reply(w, r, d, err)
	})

	on(h, "sync", func(_ context.Context, w access.Who, in SyncReq) (any, error) {
		now := time.Now()
		if in.Live != nil {
			in.Live.seen = now
			h.live.Store(w.Device.ID, *in.Live)
			h.noteVersion(w, in.Live)
		}
		o := h.q.Sync(w.Device.ID, in.Held, now)
		for _, x := range in.Held {
			if j, err := h.q.Holding(x.ID, w.Device.ID, x.Token); err == nil {
				if _, frozen := h.ctl.Work(w.Device.ID, j.Lease.Card, now); frozen {
					o.Freeze = append(o.Freeze, x.ID)
				}
			}
		}
		return o, nil
	})
	on(h, "claim", h.claim)
	on(h, "mine", func(_ context.Context, w access.Who, _ none) (any, error) { return h.q.Waiting(w.Device.ID), nil })
	on(h, "add", func(_ context.Context, w access.Who, in AddReq) (any, error) {
		if !h.book.CanSubmit(w.Member.ID) {
			return nil, access.ErrDenied
		}
		return h.q.Add(w.Member.ID, w.Device.ID, in.Start, in.Files, time.Now())
	})
	on(h, "act", func(_ context.Context, w access.Who, in ActReq) (any, error) {
		return h.q.Act(in.Action, in.IDs, in.All, in.Params, func(j queue.Job) bool {
			return w.Member.Owner || w.Member.Control || j.Owner == w.Member.ID
		})
	})
	on(h, "changes", func(_ context.Context, w access.Who, in ChangesReq) (any, error) {
		return h.changes(w, in.Since), nil
	})
	on(h, "counts", func(_ context.Context, w access.Who, _ none) (any, error) { return h.q.Counts(see(w)), nil })

	on(h, "source-ready", func(ctx context.Context, w access.Who, in JobReq) (any, error) {
		j, err := h.source(in.ID, w, in.Ver)
		if err != nil {
			return nil, err
		}
		if err := h.blobs.Finish(ctx, srcName(in.ID, in.Ver), j.Size, in.SHA); err != nil {
			return nil, err
		}
		return none{}, h.q.SourceReady(in.ID, w.Device.ID, in.Ver, j.Size, in.SHA)
	})
	on(h, "source-changed", func(_ context.Context, w access.Who, in JobReq) (any, error) {
		return none{}, h.q.SourceChanged(in.ID, w.Device.ID, in.Size, in.MTime, in.Missing)
	})
	on(h, "complete", func(ctx context.Context, w access.Who, in JobReq) (any, error) {
		// Отчёт исполнителя сверяем с тем, что реально приехало.
		if _, err := h.q.Holding(in.ID, w.Device.ID, in.Token); err == nil {
			if err := h.blobs.Finish(ctx, outName(in.ID, in.Token), in.Report.Size, in.Report.SHA); err != nil {
				return nil, err
			}
		}
		return none{}, h.q.Complete(in.ID, w.Device.ID, in.Token, in.Report)
	})
	on(h, "complete-own", func(_ context.Context, w access.Who, in JobReq) (any, error) {
		return none{}, h.q.CompleteOwn(in.ID, w.Device.ID, in.Card, in.Size, in.MTime, in.Report, time.Now())
	})
	on(h, "delivered", func(_ context.Context, w access.Who, in JobReq) (any, error) {
		return none{}, h.q.Delivered(in.ID, w.Device.ID, in.Token, time.Now())
	})
	on(h, "deliver-failed", func(_ context.Context, w access.Who, in JobReq) (any, error) {
		return none{}, h.q.DeliverFailed(in.ID, w.Device.ID, in.Token, in.Reason)
	})
	on(h, "fail", func(_ context.Context, w access.Who, in JobReq) (any, error) {
		return none{}, h.q.Fail(in.ID, w.Device.ID, in.Token, in.Class, in.Reason, time.Now())
	})

	on(h, "access", func(_ context.Context, w access.Who, _ none) (any, error) {
		if !w.Member.Owner {
			return AccessResp{Me: w.Member.ID, Members: []access.Member{w.Member}, Devices: []access.Device{w.Device}}, nil
		}
		r := AccessResp{Me: w.Member.ID}
		r.Members, r.Devices, r.Groups = h.book.List()
		return r, nil
	})
	owner(h, "member", func(m access.Member) (any, error) {
		m, err := h.book.SaveMember(m)
		if err == nil && m.Off {
			_, ds, _ := h.book.List()
			for _, d := range ds {
				if d.Member == m.ID {
					err = errors.Join(err, h.q.Release(d.ID, ""))
				}
			}
		}
		return m, err
	})
	owner(h, "group", func(g access.Group) (any, error) { return h.book.SaveGroup(g) })
	owner(h, "device", func(in DeviceReq) (any, error) {
		err := h.book.SetDevice(in.ID, in.Name, in.Off)
		if err == nil && in.Off {
			err = h.q.Release(in.ID, "")
		}
		return none{}, err
	})
	owner(h, "invite", func(in InviteReq) (any, error) {
		ttl := time.Duration(in.Hours) * time.Hour
		if in.Hours == 0 {
			ttl = access.Forever
		}
		return h.book.Invite(in.Member, ttl, in.Uses, time.Now())
	})
	owner(h, "revoke", func(in InviteReq) (any, error) { return none{}, h.book.RevokeInvites(in.Member) })

	h.panel()
	h.releases()
	on(h, "self", h.self)
	h.mux.HandleFunc("/blob/{kind}/{id}/{ver}", h.blob)
}

func (h *Hub) claim(ctx context.Context, w access.Who, in ClaimReq) (any, error) {
	deadline := time.Now().Add(min(time.Duration(in.Wait)*time.Second, maxWait))
	for {
		wake := h.q.Wake()
		if ctx.Err() != nil { // агент уже не слушает: не выдавать в пустоту
			return nil, ctx.Err()
		}
		if _, err := h.book.Identify(w.Device.ID); err != nil { // могли отключить, пока ждали
			return nil, err
		}
		var j queue.Job
		var ok bool
		var err error
		take, _ := h.ctl.Work(w.Device.ID, in.Card, time.Now())
		if take {
			j, ok, err = h.q.Claim(w.Device.ID, in.Card, in.Kinds, time.Now())
		}
		if err != nil {
			return nil, err
		}
		if ok {
			return ClaimResp{&j}, nil
		}
		left := time.Until(deadline)
		if left <= 0 {
			return ClaimResp{}, nil
		}
		select {
		case <-wake:
			// Изменений много, перебирать очередь на каждое незачем.
			select {
			case <-time.After(100 * time.Millisecond):
			case <-ctx.Done():
			case <-h.ctx.Done():
				return ClaimResp{}, nil
			}
		case <-time.After(left):
		case <-ctx.Done():
		case <-h.ctx.Done():
			return ClaimResp{}, nil
		}
	}
}

// changes режет длинный список на части, чтобы ответ не разрастался.
func (h *Hub) changes(w access.Who, since uint64) ChangesResp {
	jobs, removed, rev, full, more := h.q.Changes(since, 4<<20, see(w))
	return ChangesResp{Rev: rev, Full: full, More: more, Jobs: jobs, Removed: removed}
}

func srcName(id string, ver int) string    { return fmt.Sprintf("src-%s-%d", id, ver) }
func outName(id string, tok uint64) string { return fmt.Sprintf("out-%s-%d", id, tok) }

// source: этот ПК — хозяин оригинала, и hub его ждёт.
func (h *Hub) source(id string, w access.Who, ver int) (queue.Job, error) {
	j, err := h.q.Get(id)
	if err != nil {
		return j, err
	}
	if j.Source != w.Device.ID {
		return j, access.ErrDenied
	}
	if j.Status != queue.Queued || j.SrcVer != ver {
		return j, queue.ErrStale
	}
	return j, nil
}

// BlobPos — сколько принято.
type BlobPos struct {
	Offset int64 `json:"offset"`
	Done   bool  `json:"done"`
}

// blob: GET — кусок файла, HEAD-подобный GET с ?pos=1 — сколько принято, PUT — дописать кусок.
// Доступ есть только у двух ПК: того, кто держит задачу, и хозяина оригинала.
func (h *Hub) blob(w http.ResponseWriter, r *http.Request) {
	who, body, err := h.auth(r)
	if err != nil {
		h.srv.Reply(w, r, nil, err)
		return
	}
	v, err := h.blobDo(r, who, body)
	h.srv.Reply(w, r, v, err)
}

func (h *Hub) blobDo(r *http.Request, who access.Who, body []byte) (any, error) {
	id, kind := r.PathValue("id"), r.PathValue("kind")
	ver, err := strconv.ParseUint(r.PathValue("ver"), 10, 63)
	if err != nil {
		return nil, queue.ErrBad
	}
	off, _ := strconv.ParseInt(r.URL.Query().Get("off"), 10, 64)
	pos := r.URL.Query().Has("pos")
	write := r.Method == http.MethodPut
	if !write && r.Method != http.MethodGet {
		return nil, queue.ErrBad
	}
	var name string
	var limit int64
	switch kind {
	case "src":
		name = srcName(id, int(ver))
		if write || pos {
			j, err := h.source(id, who, int(ver))
			if err != nil {
				return nil, err
			}
			limit = j.Size
			break
		}
		j, err := h.q.Get(id)
		if err != nil {
			return nil, err
		}
		if j.Status != queue.Leased || j.Lease.Device != who.Device.ID || j.SrcVer != int(ver) {
			return nil, queue.ErrStale
		}
	case "out":
		name = outName(id, ver)
		if write || pos {
			j, err := h.q.Holding(id, who.Device.ID, ver)
			if err != nil {
				return nil, err
			}
			limit = 2*j.Size + 64<<20 // результат, вдвое больше оригинала, никому не нужен
			break
		}
		j, err := h.q.Get(id)
		if err != nil {
			return nil, err
		}
		if j.Source != who.Device.ID {
			return nil, access.ErrDenied
		}
		if j.Status != queue.Deliver || j.Token != ver {
			return nil, queue.ErrStale
		}
	default:
		return nil, queue.ErrBad
	}
	if pos {
		n, done := h.blobs.Offset(name)
		return BlobPos{n, done}, nil
	}
	if write {
		if off < 0 || off+int64(len(body)) > limit || len(body) == 0 || len(body) > wire.Chunk {
			return nil, queue.ErrBad
		}
		n, err := h.blobs.Write(name, off, body)
		return BlobPos{Offset: n}, err
	}
	b, err := h.blobs.ReadAt(name, off, wire.Chunk)
	if errors.Is(err, blob.ErrAbsent) {
		if e := h.q.BlobLost(id); e != nil {
			return nil, e
		}
		return nil, queue.ErrStale
	}
	return b, err
}
