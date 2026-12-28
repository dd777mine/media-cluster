package e2e

import (
	"os"
	"testing"
	"time"

	"mediacluster/internal/queue"
)

// Главный ПК пропал: второй доделывает все свои файлы и потом сдаёт их.
func TestБезГлавногоДоделывает(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a, _ := w.pair()
	f1, d1 := a.file("a.mp4", 6<<20)
	f2, d2 := a.file("b.mp4", 2<<20)
	f3, d3 := a.file("c.mp4", 2<<20)
	a.add(f1, f2, f3)
	a.run(100 * time.Millisecond)
	a.wait(5*time.Second, "начал", func(m map[queue.Status]int) bool { return m[queue.Leased] == 1 })
	time.Sleep(400 * time.Millisecond) // агент успел запомнить свои задачи
	w.down()
	for range 500 {
		n := 0
		for _, f := range []queue.New{f1, f2, f3} {
			if _, err := os.Stat(f.Out); err == nil {
				n++
			}
		}
		if n == 3 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	check(t, f1, d1)
	check(t, f2, d2)
	check(t, f3, d3)
	w.up(nil)
	a.wait(15*time.Second, "сдал все", func(m map[queue.Status]int) bool { return m[queue.Done] == 3 })
	clean(t, a)
}
