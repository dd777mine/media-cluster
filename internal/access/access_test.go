package access

import (
	"crypto/ed25519"
	"errors"
	"testing"
	"time"

	"mediacluster/internal/journal"
)

func open(t *testing.T, dir string) *Book {
	t.Helper()
	b := New()
	j, err := journal.Open(dir, func(c journal.Change) error { _, e := b.Apply(c); return e })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { j.Close() })
	b.Attach(j)
	return b
}

func key() ed25519.PublicKey { p, _, _ := ed25519.GenerateKey(nil); return p }

func TestПриглашение(t *testing.T) {
	b, now := open(t, t.TempDir()), time.Now()
	o, _ := b.EnsureOwner()
	code, err := b.Invite(o.ID, time.Hour, 1, now)
	if err != nil {
		t.Fatal(err)
	}
	k := key()
	if _, err := b.Join("AAAA-BBBB-CCCC-DDDD", "x", "linux", k, now); !errors.Is(err, ErrInvite) {
		t.Fatal("чужой код принят", err)
	}
	if _, err := b.Join(code, "x", "linux", k, now.Add(2*time.Hour)); !errors.Is(err, ErrInvite) {
		t.Fatal("истёкший код принят", err)
	}
	d, err := b.Join(code, "x", "linux", k, now)
	if err != nil {
		t.Fatal(err)
	}
	if d2, err := b.Join(code, "x", "linux", k, now); err != nil || d2.ID != d.ID {
		t.Fatal("повтор после потерянного ответа должен вернуть то же устройство", err)
	}
	if _, err := b.Join(code, "y", "linux", key(), now); !errors.Is(err, ErrInvite) {
		t.Fatal("код сработал второй раз", err)
	}
}

func TestПрава(t *testing.T) {
	dir := t.TempDir()
	b, now := open(t, dir), time.Now()
	o, _ := b.EnsureOwner()
	code, _ := b.Invite(o.ID, time.Hour, 3, now)
	home, _ := b.Join(code, "дом", "windows", key(), now)
	llm, _ := b.Join(code, "llm", "linux", key(), now)
	m, err := b.SaveMember(Member{Name: "Друг", Owner: true})
	if err != nil || m.Owner {
		t.Fatal("участник сделал себя владельцем", err)
	}
	if b.CanSend(m.ID, home.ID) || b.CanSubmit(m.ID) {
		t.Fatal("новый участник не должен никуда отправлять")
	}
	g, _ := b.SaveGroup(Group{Name: "Домашние", Devices: []string{home.ID}})
	m.Groups = []string{g.ID}
	if m, err = b.SaveMember(m); err != nil {
		t.Fatal(err)
	}
	check := func(b *Book, when string) {
		if !b.CanSend(m.ID, home.ID) || b.CanSend(m.ID, llm.ID) || !b.CanSend(o.ID, llm.ID) {
			t.Fatal("права неверны:", when)
		}
	}
	check(b, "сразу")
	b.j.Close()
	b = open(t, dir)
	check(b, "после перезапуска")

	if err := b.SetDevice(home.ID, "", true); err != nil {
		t.Fatal(err)
	}
	if b.CanSend(m.ID, home.ID) {
		t.Fatal("отключённый ПК получает задачи")
	}
	if _, err := b.Identify(home.ID); !errors.Is(err, ErrOff) {
		t.Fatal("отключённый ключ работает")
	}
	if err := b.SetDevice(llm.ID, "", true); err == nil {
		t.Fatal("отключилось последнее устройство владельца")
	}
}
