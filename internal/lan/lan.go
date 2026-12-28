// Пакет lan: поиск главного ПК в домашней сети. Только «я здесь», без ключей и данных.
package lan

import (
	"context"
	"encoding/json"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
)

const hello = "media-cluster?1"

// Found — найденный в сети сервер.
type Found struct {
	Name string `json:"name"`
	Addr string `json:"addr"` // http://адрес:порт
}

type answer struct {
	App  string `json:"app"`
	Name string `json:"name"`
}

// Home — адрес из домашней сети, а не из интернета.
func Home(ip net.IP) bool {
	return ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast())
}

// Serve отвечает ищущим на том же номере порта, что и сервер. Работает до отмены ctx.
func Serve(ctx context.Context, port int, name string) error {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{Port: port})
	if err != nil {
		return err
	}
	defer context.AfterFunc(ctx, func() { c.Close() })()
	defer c.Close()
	out, _ := json.Marshal(answer{"media-cluster", name})
	b := make([]byte, 64)
	for {
		n, from, err := c.ReadFromUDP(b)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			time.Sleep(100 * time.Millisecond) // Windows сообщает так об отказе адресата
			continue
		}
		if string(b[:n]) == hello && Home(from.IP) {
			c.WriteToUDP(out, from)
		}
	}
}

// Find опрашивает сеть и собирает ответы за время wait.
func Find(ctx context.Context, port int, wait time.Duration) ([]Found, error) {
	c, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	to := targets()
	send := func() {
		for _, ip := range to {
			c.WriteToUDP([]byte(hello), &net.UDPAddr{IP: ip, Port: port})
		}
	}
	send()
	again := time.AfterFunc(wait/3, send) // один пакет мог потеряться
	defer again.Stop()
	c.SetReadDeadline(time.Now().Add(wait))
	defer context.AfterFunc(ctx, func() { c.SetReadDeadline(time.Now()) })()
	found := []Found{}
	b := make([]byte, 512)
	for {
		n, from, err := c.ReadFromUDP(b)
		if err != nil {
			if e, ok := err.(net.Error); ok && e.Timeout() {
				break
			}
			if ctx.Err() != nil {
				break
			}
			continue
		}
		var a answer
		if json.Unmarshal(b[:n], &a) != nil || a.App != "media-cluster" || !Home(from.IP) {
			continue
		}
		f := Found{Name: a.Name, Addr: "http://" + net.JoinHostPort(from.IP.String(), strconv.Itoa(port))}
		// Один сервер отвечает с нескольких адресов — показываем один раз.
		if !slices.ContainsFunc(found, func(x Found) bool { return strings.EqualFold(x.Name, f.Name) }) {
			found = append(found, f)
		}
	}
	return found, ctx.Err()
}

// targets — куда слать вопрос: всем сетям этого ПК и ему самому.
func targets() []net.IP {
	l := []net.IP{net.IPv4bcast, net.IPv4(127, 0, 0, 1)}
	as, _ := net.InterfaceAddrs()
	for _, a := range as {
		n, ok := a.(*net.IPNet)
		if !ok || n.IP.To4() == nil || !n.IP.IsPrivate() || len(n.Mask) != net.IPv4len {
			continue
		}
		ip := n.IP.To4()
		b := make(net.IP, 4)
		for i := range b {
			b[i] = ip[i] | ^n.Mask[i]
		}
		l = append(l, b)
	}
	return l
}
