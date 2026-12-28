// Пакет wire: подписанные запросы и ответы. Каждая сторона доказывает, кто она,
// ключом Ed25519; пароли и токены по сети не ходят. Содержимое не шифруется:
// вне домашней сети связь идёт через WireGuard.
package wire

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mediacluster/internal/access"
	"mediacluster/internal/blob"
	"mediacluster/internal/queue"
)

const (
	Chunk   = 4 << 20         // кусок файла
	MaxBody = 8 << 20         // больше не принимаем ни в запросе, ни в ответе
	window  = 2 * time.Minute // допустимое расхождение часов
	hDev    = "Mc-Dev"
	hTime   = "Mc-Time"
	hNonce  = "Mc-Nonce"
	hSig    = "Mc-Sig"
)

var (
	ErrTime = errors.New("часы расходятся с hub")
	ErrSign = errors.New("подпись не сошлась")
	ErrHub  = errors.New("ответил не твой hub: подпись не сошлась")
)

// codes связывает ошибки с их именами в ответе.
var codes = []struct {
	name   string
	status int
	err    error
}{
	{"stale", 409, queue.ErrStale}, {"absent", 404, queue.ErrAbsent}, {"bad", 400, queue.ErrBad},
	{"denied", 403, access.ErrDenied}, {"off", 403, access.ErrOff}, {"unknown", 401, access.ErrUnknown},
	{"invite", 403, access.ErrInvite}, {"noentry", 404, access.ErrAbsent}, {"time", 401, ErrTime}, {"sign", 401, ErrSign},
	{"offset", 409, blob.ErrOffset}, {"sum", 422, blob.ErrSum}, {"space", 507, blob.ErrSpace}, {"noblob", 404, blob.ErrAbsent},
}

type fault struct {
	Code string `json:"code"`
	Text string `json:"error"`
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func reqText(hub ed25519.PublicKey, method, uri, dev, ts, nonce string, body []byte) []byte {
	return []byte(strings.Join([]string{"mc1", hex.EncodeToString(hub), method, uri, dev, ts, nonce, sum(body)}, "\n"))
}

func respText(nonce string, status int, now string, body []byte) []byte {
	return []byte(strings.Join([]string{"mc1r", nonce, strconv.Itoa(status), now, sum(body)}, "\n"))
}

// Server проверяет запросы и подписывает ответы.
type Server struct {
	Key  ed25519.PrivateKey
	Now  func() time.Time
	boot int64
	mu   sync.Mutex
	seen map[string]int64
	next int64
}

func NewServer(key ed25519.PrivateKey) *Server {
	return &Server{Key: key, Now: time.Now, boot: time.Now().UnixMilli(), seen: map[string]int64{}}
}

// Check читает тело и сверяет подпись ключом key(dev, body).
func (s *Server) Check(r *http.Request, key func(dev string, body []byte) (ed25519.PublicKey, error)) (dev string, body []byte, err error) {
	body, err = io.ReadAll(io.LimitReader(r.Body, MaxBody+1))
	if err != nil {
		return "", nil, err
	}
	if len(body) > MaxBody {
		return "", nil, queue.ErrBad
	}
	dev = r.Header.Get(hDev)
	ts, nonce := r.Header.Get(hTime), r.Header.Get(hNonce)
	pub, err := key(dev, body)
	if err != nil {
		return dev, nil, err
	}
	sig, _ := base64.StdEncoding.DecodeString(r.Header.Get(hSig))
	if len(pub) != ed25519.PublicKeySize || len(nonce) != 32 ||
		!ed25519.Verify(pub, reqText(s.Key.Public().(ed25519.PublicKey), r.Method, r.URL.RequestURI(), dev, ts, nonce, body), sig) {
		return dev, nil, ErrSign
	}
	t, _ := strconv.ParseInt(ts, 10, 64)
	now := s.Now().UnixMilli()
	// Запросы старше запуска не принимаем: список использованных номеров был в памяти.
	if d := now - t; d > window.Milliseconds() || d < -window.Milliseconds() || t < s.boot {
		return dev, nil, ErrTime
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if now > s.next {
		for n, at := range s.seen {
			if now-at > 2*window.Milliseconds() {
				delete(s.seen, n)
			}
		}
		s.next = now + window.Milliseconds()
	}
	if _, dup := s.seen[nonce]; dup {
		return dev, nil, ErrSign
	}
	s.seen[nonce] = now
	return dev, body, nil
}

// Reply подписывает и отправляет ответ: []byte как есть, остальное в JSON.
func (s *Server) Reply(w http.ResponseWriter, r *http.Request, v any, err error) {
	status := 200
	var body []byte
	if err == nil {
		if b, ok := v.([]byte); ok {
			body = b
		} else if body, err = json.Marshal(v); err == nil && len(body) > MaxBody {
			err = errors.New("слишком большой ответ")
		}
	}
	if err != nil {
		status = 500
		f := fault{"fail", err.Error()}
		for _, c := range codes {
			if errors.Is(err, c.err) {
				f.Code, status = c.name, c.status
				break
			}
		}
		body, _ = json.Marshal(f)
	}
	now := strconv.FormatInt(s.Now().UnixMilli(), 10)
	sig := ed25519.Sign(s.Key, respText(r.Header.Get(hNonce), status, now, body))
	w.Header().Set(hTime, now)
	w.Header().Set(hSig, base64.StdEncoding.EncodeToString(sig))
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	w.Write(body)
}

// Client ходит к hub по одному из адресов.
type Client struct {
	Addrs  []string
	Hub    ed25519.PublicKey
	Device string
	Key    ed25519.PrivateKey
	HTTP   *http.Client
	cur    atomic.Int32
	skew   atomic.Int64
}

func NewClient(addrs []string, hub ed25519.PublicKey, dev string, key ed25519.PrivateKey) *Client {
	return &Client{Addrs: addrs, Hub: hub, Device: dev, Key: key, HTTP: &http.Client{Transport: &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 15 * time.Second}).DialContext,
		ResponseHeaderTimeout: 60 * time.Second, IdleConnTimeout: 90 * time.Second, MaxIdleConnsPerHost: 8,
	}}}
}

// Call отправляет JSON и разбирает JSON-ответ.
func (c *Client) Call(ctx context.Context, path string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	b, err = c.Raw(ctx, "POST", path, b)
	if err != nil || out == nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// Raw отправляет байты и возвращает проверенный ответ.
func (c *Client) Raw(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	b, err := c.once(ctx, method, path, body)
	if errors.Is(err, ErrTime) { // поправка часов уже учтена
		b, err = c.once(ctx, method, path, body)
	}
	return b, err
}

func (c *Client) once(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	if len(c.Addrs) == 0 {
		return nil, errors.New("не задан адрес hub")
	}
	ctx, stop := context.WithTimeout(ctx, 3*time.Minute)
	defer stop()
	i := c.cur.Load()
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.Addrs[int(i)%len(c.Addrs)], "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	var r [16]byte
	rand.Read(r[:])
	nonce, ts := hex.EncodeToString(r[:]), strconv.FormatInt(time.Now().UnixMilli()+c.skew.Load(), 10)
	req.Header.Set(hDev, c.Device)
	req.Header.Set(hTime, ts)
	req.Header.Set(hNonce, nonce)
	req.Header.Set(hSig, base64.StdEncoding.EncodeToString(ed25519.Sign(c.Key, reqText(c.Hub, method, req.URL.RequestURI(), c.Device, ts, nonce, body))))
	resp, err := c.HTTP.Do(req)
	if err != nil {
		c.cur.CompareAndSwap(i, i+1) // в следующий раз пробуем другой адрес
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return nil, err
	}
	now := resp.Header.Get(hTime)
	sig, _ := base64.StdEncoding.DecodeString(resp.Header.Get(hSig))
	if !ed25519.Verify(c.Hub, respText(nonce, resp.StatusCode, now, b), sig) {
		c.cur.CompareAndSwap(i, i+1)
		return nil, ErrHub
	}
	if resp.StatusCode == 200 {
		return b, nil
	}
	var f fault
	json.Unmarshal(b, &f)
	if f.Code == "time" {
		t, _ := strconv.ParseInt(now, 10, 64)
		c.skew.Store(t - time.Now().UnixMilli() + 1)
	}
	for _, k := range codes {
		if k.name == f.Code {
			return nil, k.err
		}
	}
	return nil, fmt.Errorf("hub: %s", f.Text)
}
