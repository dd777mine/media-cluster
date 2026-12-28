package queue

import (
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

	"mediacluster/internal/access"
	"mediacluster/internal/journal"
)

type rights func(m, d string) bool

func (r rights) CanSend(m, d string) bool { return r(m, d) }

var all = rights(func(string, string) bool { return true })

func open(t testing.TB, dir string, r Rights, now time.Time) *Queue {
	t.Helper()
	q := Create(r)
	j, err := journal.Open(dir, func(c journal.Change) error { _, e := q.Apply(c); return e })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { j.Close() })
	q.Attach(j, now)
	return q
}

var t0 = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
var good = Report{Size: 10, SHA: strings.Repeat("ab", 32)}
var kinds = []string{"video"}

func file(n string) New {
	return New{Kind: "video", Path: `E:\v\` + n + ".mkv", Out: `E:\v\compressed\` + n + ".mp4", Size: 100, MTime: 5}
}

func add(t testing.TB, q *Queue, src string, fs ...New) []string {
	t.Helper()
	r, err := q.Add("я", src, true, fs, t0)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(r))
	for i, a := range r {
		if ids[i] = a.ID; a.Skip != "" {
			t.Fatal(a.Skip)
		}
	}
	return ids
}

func claim(t testing.TB, q *Queue, dev string, now time.Time) Job {
	t.Helper()
	j, ok, err := q.Claim(dev, "0", kinds, now)
	if err != nil || !ok {
		t.Fatalf("задача не выдана: %v", err)
	}
	return j
}

func noClaim(t testing.TB, q *Queue, dev string, now time.Time, why string) {
	t.Helper()
	if j, ok, err := q.Claim(dev, "0", kinds, now); ok || err != nil {
		t.Fatalf("%s: выдана %s, %v", why, j.Path, err)
	}
}

func status(t testing.TB, q *Queue, id string, want Status) Job {
	t.Helper()
	j, err := q.Get(id)
	if err != nil || j.Status != want {
		t.Fatalf("состояние %q, ожидалось %q (%s) %v", j.Status, want, j.Error, err)
	}
	return j
}

func TestЧужойФайлЦеликом(t *testing.T) {
	q := open(t, t.TempDir(), all, t0)
	id := add(t, q, "A", file("1"))[0]
	noClaim(t, q, "B", t0, "источник ещё не выходил на связь")
	q.Sync("A", nil, t0)
	noClaim(t, q, "B", t0, "оригинала на hub нет")
	o := q.Sync("A", nil, t0)
	if len(o.Upload) != 1 {
		t.Fatal("источник не попросили отправить файл")
	}
	if err := q.SourceReady(id, "B", 0, 100, "x"); !errors.Is(err, access.ErrDenied) {
		t.Fatal("чужой ПК подменил оригинал", err)
	}
	if err := q.SourceReady(id, "A", 0, 100, "x"); err != nil {
		t.Fatal(err)
	}
	j := claim(t, q, "B", t0)
	if err := q.Complete(id, "B", j.Token, good); err != nil {
		t.Fatal(err)
	}
	status(t, q, id, Deliver)
	if err := q.Complete(id, "B", j.Token, good); err != nil {
		t.Fatal("повтор после потерянного ответа", err)
	}
	if o = q.Sync("A", nil, t0); len(o.Deliver) != 1 {
		t.Fatal("результат не предложен источнику")
	}
	if err := q.Delivered(id, "A", j.Token, t0); err != nil {
		t.Fatal(err)
	}
	status(t, q, id, Done)
}

func TestПропавшийИсполнитель(t *testing.T) {
	q := open(t, t.TempDir(), all, t0)
	id := add(t, q, "A", file("1"))[0]
	old := claim(t, q, "A", t0)
	late := t0.Add(LeaseTime + time.Second)
	if err := q.Expire(late); err != nil {
		t.Fatal(err)
	}
	status(t, q, id, Queued)
	if o := q.Sync("A", []Held{{ID: id, Token: old.Token}}, late); len(o.Cancel) != 1 {
		t.Fatal("опоздавшему не велели бросить")
	}
	if err := q.Fail(id, "A", old.Token, File, "", late); !errors.Is(err, ErrStale) {
		t.Fatal("опоздавший изменил задачу", err)
	}
	for i := range maxLost - 1 {
		late = late.Add(time.Hour)
		claim(t, q, "A", late)
		q.Expire(late.Add(2 * LeaseTime))
		_ = i
	}
	if j := status(t, q, id, Failed); j.Error == "" {
		t.Fatal("нет причины")
	}
}

func TestОтменённоеНеВоскресает(t *testing.T) {
	q := open(t, t.TempDir(), all, t0)
	id := add(t, q, "A", file("1"))[0]
	j := claim(t, q, "A", t0)
	yes := func(Job) bool { return true }
	if _, err := q.Act("stop", []string{id}, false, nil, yes); err != nil {
		t.Fatal(err)
	}
	if err := q.Fail(id, "A", j.Token, File, "", t0); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	status(t, q, id, Stopped)
	noClaim(t, q, "A", t0.Add(time.Hour), "остановленная задача")
	if _, err := q.Act("stop", []string{id}, false, nil, func(Job) bool { return false }); !errors.Is(err, access.ErrDenied) {
		t.Fatal("действие без прав", err)
	}
}

func TestНеудачи(t *testing.T) {
	q := open(t, t.TempDir(), all, t0)
	id := add(t, q, "A", file("1"))[0]
	now := t0
	for range 6 { // нет памяти: файл не виноват, сколько бы раз ни повторилось
		j := claim(t, q, "A", now)
		q.Fail(id, "A", j.Token, Busy, "мало видеопамяти", now)
		noClaim(t, q, "A", now, "сразу после неудачи")
		now = now.Add(retryAfter + time.Second)
	}
	status(t, q, id, Queued)
	for range maxFails {
		j := claim(t, q, "A", now)
		q.Fail(id, "A", j.Token, File, "битый кадр", now)
		now = now.Add(retryAfter + time.Second)
	}
	if j := status(t, q, id, Failed); j.Error != "битый кадр" {
		t.Fatal(j.Error)
	}
	q.Act("retry", []string{id}, false, nil, func(Job) bool { return true })
	j := claim(t, q, "A", now)
	q.Fail(id, "A", j.Token, Broken, "нет видео", now)
	status(t, q, id, Failed)
}

func TestОригиналИзменился(t *testing.T) {
	q := open(t, t.TempDir(), all, t0)
	id := add(t, q, "A", file("1"))[0]
	j := claim(t, q, "A", t0)
	if err := q.SourceChanged(id, "A", 200, 6, false); err != nil {
		t.Fatal(err)
	}
	if err := q.Complete(id, "A", j.Token, good); !errors.Is(err, ErrStale) {
		t.Fatal("принят результат старой версии", err)
	}
	if err := q.CompleteOwn(id, "A", "0", 100, 5, good, t0); !errors.Is(err, ErrStale) {
		t.Fatal("принят результат старой версии", err)
	}
	if err := q.CompleteOwn(id, "A", "0", 200, 6, good, t0); err != nil {
		t.Fatal(err)
	}
}

func TestБезСвязиСHub(t *testing.T) {
	q := open(t, t.TempDir(), all, t0)
	id := add(t, q, "A", file("1"))[0]
	if err := q.CompleteOwn(id, "B", "0", 100, 5, good, t0); !errors.Is(err, access.ErrDenied) {
		t.Fatal("чужой ПК закрыл задачу", err)
	}
	if err := q.CompleteOwn(id, "A", "0", 100, 5, good, t0); err != nil {
		t.Fatal(err)
	}
	status(t, q, id, Done)
}

func TestДублиИИмена(t *testing.T) {
	q := open(t, t.TempDir(), all, t0)
	add(t, q, "A", file("1"))
	up := file("1")
	up.Path = strings.ToUpper(up.Path)
	clash := file("2")
	clash.Out = file("1").Out
	self := file("3")
	self.Out = self.Path
	r, err := q.Add("я", "A", true, []New{up, clash, self, file("4"), file("4")}, t0)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"уже в очереди", "занято", "совпал", "", "уже в очереди"} {
		if !strings.Contains(r[i].Skip, want) || (want == "") != (r[i].Skip == "") {
			t.Errorf("%d: %q, ожидалось %q", i, r[i].Skip, want)
		}
	}
	add(t, q, "B", file("1")) // тот же путь на другом ПК — другой файл
}

func TestПраваПриВыдаче(t *testing.T) {
	ok := true
	q := open(t, t.TempDir(), rights(func(m, d string) bool { return d == "A" && ok }), t0)
	id := add(t, q, "A", file("1"))[0]
	q.Sync("A", nil, t0)
	noClaim(t, q, "B", t0, "нет права")
	if o := q.Sync("A", nil, t0); len(o.Upload) != 0 {
		t.Fatal("файл просят отправить ради ПК без права")
	}
	j := claim(t, q, "A", t0)
	ok = false
	if o := q.Sync("A", []Held{{ID: id, Token: j.Token}}, t0); len(o.Cancel) != 1 {
		t.Fatal("право отозвано, а работа идёт")
	}
	status(t, q, id, Queued)
}

func TestИзмененияДляПанели(t *testing.T) {
	q := open(t, t.TempDir(), all, t0)
	ids := add(t, q, "A", file("1"), file("2"))
	see := func(string, string) bool { return true }
	l, _, rev, full, _ := q.Changes(0, 1<<20, see)
	if len(l) != 2 || !full {
		t.Fatal(len(l), full)
	}
	first, _, part, _, more := q.Changes(0, 1500, see)
	rest, _, _, full2, more2 := q.Changes(part, 1<<20, see)
	if len(first) != 1 || !more || len(rest) != 1 || full2 || more2 {
		t.Fatal("список по частям", len(first), more, len(rest), full2, more2)
	}
	if l, _, _, _, _ = q.Changes(rev, 1<<20, see); len(l) != 0 {
		t.Fatal("ничего не менялось")
	}
	q.Act("remove", ids[:1], false, nil, func(Job) bool { return true })
	l, del, _, full, _ := q.Changes(rev, 1<<20, see)
	if len(l) != 0 || len(del) != 1 || full {
		t.Fatal(l, del, full)
	}
}

// Случайные события, перезапуски hub и опоздания. После любых сбоев:
// карта держит не больше одной задачи, подтверждённое не теряется, работа доходит до конца.
func TestСлучайныеСбои(t *testing.T) {
	for seed := range int64(20) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewSource(seed))
			dir, now := t.TempDir(), t0
			q := open(t, dir, all, now)
			devs := []string{"A", "B", "C"}
			for i := range 12 {
				add(t, q, devs[i%2], file(fmt.Sprint(i)))
			}
			held := map[string]Job{}
			done := map[string]bool{}
			step := func(calm bool) {
				d := devs[r.Intn(3)]
				now = now.Add(time.Duration(r.Intn(20)) * time.Second)
				o := q.Sync(d, heldBy(held, d), now)
				for range o.Cancel {
					delete(held, d)
				}
				for _, j := range o.Upload {
					q.SourceReady(j.ID, d, j.SrcVer, j.Size, "x")
				}
				for _, j := range o.Deliver {
					if q.Delivered(j.ID, d, j.Token, now) == nil {
						done[j.ID] = true
					}
				}
				j, has := held[d]
				switch n := r.Intn(10); {
				case !has:
					if j, ok, err := q.Claim(d, "0", kinds, now); err != nil {
						t.Fatal(err)
					} else if ok {
						held[d] = j
					}
				case n < 5 || calm:
					var err error
					if j.Source == d {
						err = q.CompleteOwn(j.ID, d, "0", j.Size, j.MTime, good, now)
					} else {
						err = q.Complete(j.ID, d, j.Token, good)
					}
					if err != nil && !errors.Is(err, ErrStale) {
						t.Fatal(err)
					}
					if err == nil && j.Source == d {
						done[j.ID] = true
					}
					delete(held, d)
				case n == 5:
					q.Fail(j.ID, d, j.Token, Busy, "", now)
					delete(held, d)
				case n == 6:
					delete(held, d) // агент упал и забыл задачу
				case n == 7:
					now = now.Add(2 * LeaseTime) // ПК уснул
				case n == 8: // hub перезапустился
					q.j.Close()
					q = open(t, dir, all, now)
				}
				q.Expire(now)
				cards := map[string]int{}
				for _, e := range q.jobs {
					if (e.Status == Leased) != (e.Lease != nil) {
						t.Fatal("аренда не соответствует состоянию", e.Job)
					}
					if e.Lease != nil {
						if cards[e.Lease.Device]++; cards[e.Lease.Device] > 1 {
							t.Fatal("две задачи на одной карте")
						}
					}
				}
				for id := range done {
					status(t, q, id, Done)
				}
			}
			for range 300 {
				step(false)
			}
			q.Act("retry", failed(q), false, nil, func(Job) bool { return true })
			for range 600 {
				step(true)
			}
			for _, e := range q.jobs {
				if e.Status != Done {
					t.Fatalf("задача застряла: %s %s", e.Status, e.Error)
				}
			}
		})
	}
}

func heldBy(m map[string]Job, d string) []Held {
	if j, ok := m[d]; ok {
		return []Held{{ID: j.ID, Token: j.Token}}
	}
	return nil
}

func failed(q *Queue) (ids []string) {
	for id, e := range q.jobs {
		if e.Status == Failed {
			ids = append(ids, id)
		}
	}
	return
}

func BenchmarkВыдача50000(b *testing.B) {
	q := open(b, b.TempDir(), all, t0)
	fs := make([]New, 50_000)
	for i := range fs {
		fs[i] = file(fmt.Sprint(i))
	}
	add(b, q, "A", fs...)
	b.ResetTimer()
	for range b.N {
		q.Claim("A", "0", kinds, t0)
	}
}
