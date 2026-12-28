package journal

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func load(t *testing.T, dir string) (*Journal, map[string]string, error) {
	t.Helper()
	m := map[string]string{}
	j, err := Open(dir, func(c Change) error {
		if c.Data == nil {
			delete(m, c.ID)
		} else {
			m[c.ID] = string(c.Data)
		}
		return nil
	})
	if j != nil {
		t.Cleanup(func() { j.Close() })
	}
	return j, m, err
}

func put(t *testing.T, j *Journal, id string, v any) {
	t.Helper()
	c, err := Put("x", id, v)
	if err == nil {
		err = j.Commit(c)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// Питание пропало в любой точке последней записи: подтверждённое цело, хвоста нет.
func TestОбрывНаКаждомБайте(t *testing.T) {
	dir := t.TempDir()
	j, _, err := load(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	put(t, j, "a", 1)
	keep := j.Size()
	a, _ := Put("x", "b", 2)
	b, _ := Put("x", "c", 3)
	if err := j.Commit(a, b); err != nil {
		t.Fatal(err)
	}
	j.Close()
	full, _ := os.ReadFile(filepath.Join(dir, "log-000000.jsonl"))
	for n := keep; n < int64(len(full)); n++ {
		d2 := t.TempDir()
		os.WriteFile(filepath.Join(d2, "log-000000.jsonl"), full[:n], 0o600)
		j2, m, err := load(t, d2)
		if err != nil {
			t.Fatalf("обрыв на %d: %v", n, err)
		}
		if len(m) != 1 || m["a"] != "1" {
			t.Fatalf("обрыв на %d: операция применилась частично: %v", n, m)
		}
		put(t, j2, "d", 4) // после обрыва журнал снова пишется
		j2.Close()
		if _, m, err = load(t, d2); err != nil || len(m) != 2 {
			t.Fatalf("обрыв на %d: после дозаписи %v %v", n, m, err)
		}
	}
}

func TestПорчаВСерединеНеСкрывается(t *testing.T) {
	dir := t.TempDir()
	j, _, _ := load(t, dir)
	for i := range 5 {
		put(t, j, fmt.Sprint(i), i)
	}
	j.Close()
	p := filepath.Join(dir, "log-000000.jsonl")
	b, _ := os.ReadFile(p)
	b[15] ^= 1
	os.WriteFile(p, b, 0o600)
	if _, _, err := load(t, dir); err == nil {
		t.Fatal("порча подтверждённой записи прошла незамеченной")
	}
	if after, _ := os.ReadFile(p); len(after) != len(b) {
		t.Fatal("повреждённый журнал был обрезан")
	}
}

func TestСнимок(t *testing.T) {
	dir := t.TempDir()
	j, _, _ := load(t, dir)
	st := map[string]int{}
	snap := func() {
		t.Helper()
		if err := j.Compact(func(y func(Change) error) error {
			for k, v := range st {
				c, _ := Put("x", k, v)
				if err := y(c); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 4 {
		k := fmt.Sprint(i)
		st[k] = i
		put(t, j, k, i)
		snap()
	}
	put(t, j, "after", 9)
	if err := j.Commit(Del("x", "0")); err != nil {
		t.Fatal(err)
	}
	j.Close()
	// Недописанный снимок от прерванного сжатия не должен мешать.
	os.WriteFile(filepath.Join(dir, "snap-000005.jsonl.tmp"), []byte("мусор"), 0o600)
	_, m, err := load(t, dir)
	if err != nil || len(m) != 4 || m["after"] != "9" {
		t.Fatalf("%v %v", m, err)
	}
	if g, _ := generations(dir); len(g) != 2 {
		t.Fatalf("должны остаться два поколения, есть %v", g)
	}
}
