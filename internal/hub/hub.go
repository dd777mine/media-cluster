// Пакет hub: сервер-координатор. Сам видео не считает.
package hub

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"mediacluster/internal/access"
	"mediacluster/internal/blob"
	"mediacluster/internal/control"
	"mediacluster/internal/fsx"
	"mediacluster/internal/journal"
	"mediacluster/internal/lan"
	"mediacluster/internal/queue"
	"mediacluster/internal/wire"
)

// Options — настройки hub.
type Options struct {
	Dir     string        // папка состояния
	Reserve int64         // сколько места на диске не трогать
	Tick    time.Duration // как часто проверять аренды
	Compact int64         // при какой длине журнала делать снимок
	Soak    time.Duration // сколько новая версия должна проработать на первом ПК
}

// Hub собирает очередь, доступ, файлы и протокол.
type Hub struct {
	opt    Options
	j      *journal.Journal
	q      *queue.Queue
	book   *access.Book
	ctl    *control.Board
	calls  map[string]call
	live   sync.Map // номер ПК → Live
	blobs  *blob.Store
	rel    rollout
	asks   asks
	srv    *wire.Server
	mux    *http.ServeMux
	unlock func()
	stop   context.CancelFunc
	ctx    context.Context
	wg     sync.WaitGroup
	once   sync.Once
}

// Open поднимает состояние с диска.
func Open(o Options) (*Hub, error) {
	if o.Tick == 0 {
		o.Tick = 5 * time.Second
	}
	if o.Soak == 0 {
		o.Soak = 2 * time.Minute
	}
	if o.Compact == 0 {
		o.Compact = 16 << 20
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, err
	}
	unlock, err := fsx.Lock(filepath.Join(o.Dir, "hub.lock"))
	if err != nil {
		return nil, errors.New("hub с этой папкой уже запущен")
	}
	key, err := LoadKey(filepath.Join(o.Dir, "hub.key"))
	if err != nil {
		unlock()
		return nil, err
	}
	h := &Hub{opt: o, book: access.New(), ctl: control.New(), calls: map[string]call{}, srv: wire.NewServer(key), mux: http.NewServeMux(), unlock: unlock}
	h.q = queue.Create(h.book)
	h.j, err = journal.Open(filepath.Join(o.Dir, "state"), func(c journal.Change) error {
		if ok, err := h.q.Apply(c); ok || err != nil {
			return err
		}
		if ok, err := h.ctl.Apply(c); ok || err != nil {
			return err
		}
		_, err := h.book.Apply(c)
		return err
	})
	if err != nil {
		unlock()
		return nil, err
	}
	h.book.Attach(h.j)
	h.ctl.Attach(h.j)
	h.q.Attach(h.j, time.Now())
	h.blobs, err = blob.Open(filepath.Join(o.Dir, "blobs"), o.Reserve)
	if err == nil {
		err = h.openReleases()
	}
	if err != nil {
		h.j.Close()
		unlock()
		return nil, err
	}
	h.ctx, h.stop = context.WithCancel(context.Background())
	h.routes()
	h.wg.Add(1)
	go h.loop()
	return h, nil
}

// LoadKey читает ключ или создаёт новый.
func LoadKey(name string) (ed25519.PrivateKey, error) {
	b, err := os.ReadFile(name)
	if os.IsNotExist(err) {
		_, k, err := ed25519.GenerateKey(nil)
		if err != nil {
			return nil, err
		}
		return k, fsx.WriteFile(name, []byte(hex.EncodeToString(k.Seed())))
	}
	if err != nil {
		return nil, err
	}
	seed, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("повреждён файл ключа " + name)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// Public — открытый ключ hub.
func (h *Hub) Public() ed25519.PublicKey { return h.srv.Key.Public().(ed25519.PublicKey) }

// OwnerCode возвращает код владельца, пока ни одного его устройства нет.
func (h *Hub) OwnerCode() (string, error) {
	if h.book.HasOwner() {
		return "", nil
	}
	m, err := h.book.EnsureOwner()
	if err != nil {
		return "", err
	}
	if err := h.book.RevokeInvites(m.ID); err != nil { // прежний код из старого вывода больше не действует
		return "", err
	}
	return h.book.Invite(m.ID, 24*time.Hour, 1, time.Now())
}

func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.mux.ServeHTTP(w, r) }

// Serve обслуживает запросы до закрытия.
func (h *Hub) Serve(l net.Listener) error {
	s := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 3 * time.Minute, IdleTimeout: 2 * time.Minute}
	defer context.AfterFunc(h.ctx, func() { s.Close() })()
	// Открытый для сети сервер откликается на поиск с других ПК.
	if a, ok := l.Addr().(*net.TCPAddr); ok && !a.IP.IsLoopback() {
		name, _ := os.Hostname()
		go func() {
			if err := lan.Serve(h.ctx, a.Port, name); err != nil {
				log.Printf("[Media-Cluster] поиск по сети не отвечает: %v", err)
			}
		}()
	}
	err := s.Serve(l)
	if h.ctx.Err() != nil {
		return nil
	}
	return err
}

// Close останавливает hub. Состояние уже на диске.
func (h *Hub) Close() {
	h.once.Do(func() {
		h.stop()
		h.wg.Wait()
		h.j.Close()
		h.unlock()
	})
}

func (h *Hub) loop() {
	defer h.wg.Done()
	t := time.NewTicker(h.opt.Tick)
	defer t.Stop()
	for n := 0; ; n++ {
		select {
		case <-h.ctx.Done():
			return
		case <-t.C:
		}
		if err := h.q.Expire(time.Now()); err != nil {
			log.Printf("[Media-Cluster] проверка аренд: %v", err)
		}
		if n%12 == 0 {
			h.blobs.Clean(func(kind, id, ver string) bool {
				sv, src, tok, out := h.q.Needs(id)
				if kind == "src" {
					return src && ver == strconv.Itoa(sv)
				}
				return out && ver == strconv.FormatUint(tok, 10)
			})
		}
		if h.j.Size() > h.opt.Compact {
			if err := h.compact(); err != nil {
				log.Printf("[Media-Cluster] снимок состояния: %v", err)
			}
		}
	}
}

type dump = func(func(journal.Change) error) error

func (h *Hub) compact() error {
	return h.q.Freeze(func(jobs dump) error {
		return h.book.Freeze(func(people dump) error {
			return h.ctl.Freeze(func(orders dump) error {
				return h.j.Compact(func(y func(journal.Change) error) error {
					return errors.Join(people(y), orders(y), jobs(y))
				})
			})
		})
	})
}
