package hub

// Просьба подключиться без ссылки: новый ПК просит, владелец на главном ПК разрешает.

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"mediacluster/internal/lan"
	"mediacluster/internal/ui"
)

const (
	askLife = 10 * time.Minute
	askMax  = 5
)

// Ask — ПК, ждущий разрешения.
type Ask struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	OS     string `json:"os"`
	From   string `json:"from"`
	Code   string `json:"code"` // четыре цифры, те же на обоих экранах
	at     time.Time
	invite string
	denied bool
}

type asks struct {
	mu sync.Mutex
	l  []*Ask
}

// AskReq — сообщение нового ПК. Secret придумывает он сам и по нему же узнаёт ответ.
type AskReq struct {
	Name   string `json:"name"`
	OS     string `json:"os"`
	Secret string `json:"secret"`
}

// AskResp — что ответить новому ПК.
type AskResp struct {
	State  string `json:"state"` // wait, ok или no
	Code   string `json:"code"`
	Invite string `json:"invite,omitempty"`
}

// AnswerReq — решение владельца.
type AnswerReq struct {
	ID string `json:"id"`
	OK bool   `json:"ok"`
}

func askID(secret string) (id, code string) {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:8]), fmt.Sprintf("%04d", binary.BigEndian.Uint32(h[8:])%10000)
}

func (a *asks) drop(now time.Time) {
	a.l = slices.DeleteFunc(a.l, func(x *Ask) bool { return now.Sub(x.at) > askLife })
}

func (a *asks) waiting() []Ask {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.drop(time.Now())
	l := []Ask{}
	for _, x := range a.l {
		if x.invite == "" && !x.denied {
			l = append(l, *x)
		}
	}
	return l
}

func (h *Hub) ask(w http.ResponseWriter, r *http.Request) {
	out, err := func() (any, error) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		if !lan.Home(net.ParseIP(host)) {
			return nil, errors.New("подключиться так можно только из домашней сети")
		}
		var in AskReq
		if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil || len(in.Secret) < 32 {
			return nil, errors.New("неверный запрос")
		}
		id, code := askID(in.Secret)
		name := []rune(strings.TrimSpace(in.Name))
		name = name[:min(len(name), 40)]
		now := time.Now()
		h.asks.mu.Lock()
		defer h.asks.mu.Unlock()
		h.asks.drop(now)
		i := slices.IndexFunc(h.asks.l, func(x *Ask) bool { return x.ID == id })
		if i < 0 {
			if len(h.asks.l) >= askMax {
				return nil, errors.New("слишком много запросов на подключение, подожди 10 минут")
			}
			i = len(h.asks.l)
			h.asks.l = append(h.asks.l, &Ask{ID: id, Code: code, Name: string(name), OS: in.OS, From: host, at: now})
		}
		x := h.asks.l[i]
		res := AskResp{State: "wait", Code: x.Code, Invite: x.invite}
		switch {
		case x.denied:
			res.State = "no"
		case x.invite != "":
			res.State = "ok"
		}
		return res, nil
	}()
	ui.Reply(w, out, err)
}

func (h *Hub) answer(_ context.Context, in AnswerReq) (any, error) {
	h.asks.mu.Lock()
	defer h.asks.mu.Unlock()
	h.asks.drop(time.Now())
	i := slices.IndexFunc(h.asks.l, func(x *Ask) bool { return x.ID == in.ID })
	if i < 0 {
		return nil, errors.New("этот запрос уже устарел, повтори на новом ПК")
	}
	x := h.asks.l[i]
	if !in.OK {
		x.denied = true
		return none{}, nil
	}
	code, err := h.OwnerInvite()
	if err != nil {
		return nil, err
	}
	x.invite = code
	return none{}, nil
}

// OwnerInvite — одноразовый код для ПК владельца.
func (h *Hub) OwnerInvite() (string, error) {
	m, err := h.book.EnsureOwner()
	if err != nil {
		return "", err
	}
	return h.book.Invite(m.ID, askLife, 1, time.Now())
}
