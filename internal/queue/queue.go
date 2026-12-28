package queue

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"mediacluster/internal/access"
	"mediacluster/internal/journal"
)

// Rights — правило, можно ли считать задачи участника на этом ПК.
type Rights interface {
	CanSend(member, device string) bool
}

type entry struct {
	Job
	rev  uint64
	want string // для какого ПК оригинал едет на hub
	prog *Progress
}

type key struct{ device, path string }

// pathKey: сжатие и субтитры одного файла — разные задачи.
func pathKey(device, path, kind string) key {
	if kind == "video" {
		kind = ""
	}
	return key{device, norm(path) + "|" + kind}
}

type gone struct {
	id    string
	owner string
	rev   uint64
}

// Queue — очередь задач. Безопасна для одновременного использования.
type Queue struct {
	mu     sync.Mutex
	j      *journal.Journal
	rights Rights
	jobs   map[string]*entry
	byPath map[key]string // последняя задача на этот файл
	byOut  map[key]string // занятые имена результатов
	seq    uint64
	rev    uint64
	gone   []gone
	floor  uint64 // изменения старше этого номера уже забыты
	seen   map[string]time.Time
	wait   map[key]time.Time // {ПК, задача} — до какого времени не выдавать
	wake   chan struct{}
}

func Create(r Rights) *Queue {
	return &Queue{rights: r, jobs: map[string]*entry{}, byPath: map[key]string{}, byOut: map[key]string{},
		seen: map[string]time.Time{}, wait: map[key]time.Time{}, wake: make(chan struct{})}
}

// Attach подключает журнал. Аренды продлеваются: пока hub лежал, ПК работали.
func (q *Queue) Attach(j *journal.Journal, now time.Time) {
	q.j = j
	for _, e := range q.jobs {
		if e.Lease != nil {
			l := *e.Lease
			l.Until = now.Add(2 * LeaseTime)
			e.Lease = &l
		}
	}
}

// Apply восстанавливает запись. false — запись не относится к очереди.
func (q *Queue) Apply(c journal.Change) (bool, error) {
	if c.Kind != "job" {
		return false, nil
	}
	if c.Data == nil {
		q.unset(c.ID)
		return true, nil
	}
	var j Job
	if err := json.Unmarshal(c.Data, &j); err != nil {
		return true, err
	}
	q.set(j)
	return true, nil
}

// Freeze держит состояние неизменным, пока идёт снимок. Порядок замков во всей
// программе один: очередь, книга доступа, журнал.
func (q *Queue) Freeze(f func(dump func(func(journal.Change) error) error) error) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	return f(q.dump)
}

func (q *Queue) dump(y func(journal.Change) error) error {
	for id, e := range q.jobs {
		c, err := journal.Put("job", id, e.Job)
		if err == nil {
			err = y(c)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// fold: на Windows имена файлов не различают регистр.
func fold(p string) string { return strings.ToLower(strings.ReplaceAll(p, "/", `\`)) }

func norm(p string) string {
	if len(p) > 1 && p[1] == ':' || strings.HasPrefix(p, `\\`) {
		return fold(p)
	}
	return p
}

func (q *Queue) set(j Job) {
	e := q.jobs[j.ID]
	if e == nil {
		e = &entry{}
		q.jobs[j.ID] = e
	}
	e.Job = j
	if j.Status != Queued {
		e.want = ""
	}
	if j.Status != Leased {
		e.prog = nil
	}
	q.seq = max(q.seq, j.Seq)
	q.byPath[pathKey(j.Source, j.Path, j.Kind)] = j.ID
	q.byOut[key{j.Source, norm(j.Out)}] = j.ID
	q.touch(e)
}

func (q *Queue) touch(e *entry) { q.rev++; e.rev = q.rev }

func (q *Queue) unset(id string) {
	e := q.jobs[id]
	if e == nil {
		return
	}
	delete(q.jobs, id)
	if k := pathKey(e.Source, e.Path, e.Kind); q.byPath[k] == id {
		delete(q.byPath, k)
	}
	if k := (key{e.Source, norm(e.Out)}); q.byOut[k] == id {
		delete(q.byOut, k)
	}
	q.rev++
	q.gone = append(q.gone, gone{id, e.Owner, q.rev})
	if len(q.gone) > 100_000 {
		n := len(q.gone) / 2
		q.floor = q.gone[n-1].rev
		q.gone = slices.Clone(q.gone[n:])
	}
}

// commit: сначала диск, потом память.
func (q *Queue) commit(set []Job, del []string) error {
	cs := make([]journal.Change, 0, len(set)+len(del))
	for _, id := range del {
		cs = append(cs, journal.Del("job", id))
	}
	for _, j := range set {
		c, err := journal.Put("job", j.ID, j)
		if err != nil {
			return err
		}
		cs = append(cs, c)
	}
	if err := q.j.Commit(cs...); err != nil {
		return err
	}
	for _, id := range del {
		q.unset(id)
	}
	for _, j := range set {
		q.set(j)
	}
	q.ring()
	return nil
}

// Ring будит карты: изменилось что-то вне очереди.
func (q *Queue) Ring() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ring()
}

// ring будит карты, которые ждут работу.
func (q *Queue) ring() {
	close(q.wake)
	q.wake = make(chan struct{})
}

func (q *Queue) save(j Job) error { return q.commit([]Job{j}, nil) }

// Wake возвращает канал, который закроется при следующем изменении очереди.
func (q *Queue) Wake() <-chan struct{} {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.wake
}

// Add ставит файлы в очередь. Дубли и занятые имена результатов отсекаются с причиной.
func (q *Queue) Add(owner, source string, start bool, files []New, now time.Time) ([]Added, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	res := make([]Added, len(files))
	var set []Job
	var del []string
	prev := ""
	paths, outs := map[string]bool{}, map[string]bool{} // внутри этой же пачки
	seq := q.seq
	for i, f := range files {
		if f.Kind == "" || f.Path == "" || f.Out == "" || f.Size < 0 || len(f.Params) > 4<<10 || len(f.Path)+len(f.Out) > 4<<10 {
			return nil, ErrBad
		}
		p, o := norm(f.Path), norm(f.Out)
		prev = ""
		if p == o {
			res[i].Skip = "результат совпал бы с оригиналом"
			continue
		}
		if paths[p+"|"+f.Kind] {
			res[i].Skip = "уже в очереди"
			continue
		}
		if old := q.jobs[q.byPath[pathKey(source, p, f.Kind)]]; old != nil {
			same := old.Size == f.Size && old.MTime == f.MTime
			switch {
			case old.Active():
				res[i].Skip = "уже в очереди"
			case old.Status == Done && same:
				res[i].Skip = "уже готово"
			case old.Status != Done:
				res[i].Skip = "уже в списке, ждёт решения"
			}
			if res[i].Skip != "" {
				res[i].ID = old.ID
				continue
			}
			del = append(del, old.ID) // файл изменился после обработки
			if old.Result != nil {
				prev = old.Result.SHA
			}
		}
		if other := q.jobs[q.byOut[key{source, o}]]; outs[o] || other != nil && norm(other.Path) != p {
			res[i].Skip = "имя результата уже занято другим файлом"
			continue
		}
		seq++
		j := Job{ID: access.NewID(), Seq: seq, Owner: owner, Source: source, Kind: f.Kind, Path: f.Path, Out: f.Out,
			Size: f.Size, MTime: f.MTime, Params: f.Params, Prev: prev, Status: Hold, Added: now}
		if start {
			j.Status = Queued
		}
		paths[p+"|"+f.Kind], outs[o] = true, true
		res[i].ID = j.ID
		set = append(set, j)
	}
	if len(set) == 0 {
		return res, nil
	}
	return res, q.commit(set, del)
}

// Get возвращает копию задачи.
func (q *Queue) Get(id string) (Job, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if e := q.jobs[id]; e != nil {
		return e.Job, nil
	}
	return Job{}, ErrAbsent
}

// Changes отдаёт изменения после since. full — прошлый список надо выбросить.
// Большой список режется по порядку изменений: rev — до какого места отдано, more — есть ещё.
func (q *Queue) Changes(since uint64, limit int, visible func(owner, source string) bool) (jobs []View, removed []string, rev uint64, full, more bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	full = since == 0 || since < q.floor || since > q.rev
	var es []*entry
	for _, e := range q.jobs {
		if (full || e.rev > since) && visible(e.Owner, e.Source) {
			es = append(es, e)
		}
	}
	slices.SortFunc(es, func(a, b *entry) int { return cmp.Compare(a.rev, b.rev) })
	rev = q.rev
	size := 0
	for _, e := range es {
		if size += 1000 + 2*len(e.Path) + 2*len(e.Out) + len(e.Params) + 2*len(e.Error); size > limit {
			more = true
			break
		}
		rev = e.rev
		v := View{Job: e.Job, Want: e.want != ""}
		if e.prog != nil {
			p := *e.prog
			v.Progress = &p
		}
		jobs = append(jobs, v)
	}
	if !more {
		rev = q.rev
	}
	if !full {
		for _, g := range q.gone {
			if g.rev > since {
				removed = append(removed, g.id)
			}
		}
	}
	return jobs, removed, rev, full, more
}

// Counts — число задач по состояниям.
func (q *Queue) Counts(visible func(owner, source string) bool) map[Status]int {
	q.mu.Lock()
	defer q.mu.Unlock()
	m := map[Status]int{}
	for _, e := range q.jobs {
		if visible(e.Owner, e.Source) {
			m[e.Status]++
		}
	}
	return m
}

// Act выполняет действие над задачами. may решает, можно ли трогать задачу.
// all — все доступные задачи, без списка. params нужны действию edit.
func (q *Queue) Act(action string, ids []string, all bool, params json.RawMessage, may func(Job) bool) (int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if all {
		ids = ids[:0:0]
		for id, e := range q.jobs {
			if may(e.Job) {
				ids = append(ids, id)
			}
		}
	}
	if action == "edit" && (len(params) == 0 || len(params) > 4<<10) {
		return 0, ErrBad
	}
	var set []Job
	var del []string
	seen := map[string]bool{}
	for _, id := range ids {
		e := q.jobs[id]
		if e == nil || seen[id] {
			continue
		}
		seen[id] = true
		if !may(e.Job) {
			return 0, access.ErrDenied
		}
		j := e.Job
		switch action {
		case "start":
			if j.Status != Hold && j.Status != Stopped {
				continue
			}
			j = requeue(j)
		case "hold":
			if j.Status != Queued {
				continue
			}
			j.Status, j.SrcSHA = Hold, ""
		case "edit":
			if j.Status == Leased || j.Status == Deliver || j.Status == Done {
				continue
			}
			j.Params = params
		case "seen":
			j.Seen = true
		case "clean":
			if j.Status == Done {
				del = append(del, id)
			}
			continue
		case "stop":
			if j.Status != Hold && j.Status != Queued && j.Status != Leased {
				continue
			}
			j.Status, j.Lease, j.SrcSHA = Stopped, nil, ""
		case "retry":
			if j.Status != Failed && j.Status != Done && j.Status != Stopped {
				continue
			}
			if j.Status == Done && j.Result != nil {
				j.Prev = j.Result.SHA
			}
			j = requeue(j)
			j.Fails, j.Lost, j.Prio, j.Result, j.By, j.Finished, j.Seen = nil, 0, 1, nil, nil, time.Time{}, false
		case "first":
			j.Prio = 1
		case "last":
			j.Prio = -1
		case "remove":
			del = append(del, id)
			continue
		default:
			return 0, fmt.Errorf("%w: действие %q", ErrBad, action)
		}
		set = append(set, j)
	}
	if len(set)+len(del) == 0 {
		return 0, nil
	}
	return len(set) + len(del), q.commit(set, del)
}

func requeue(j Job) Job {
	j.Status, j.Lease, j.Error = Queued, nil, ""
	return j
}

func (q *Queue) own(id, device string) (*entry, error) {
	e := q.jobs[id]
	if e == nil {
		return nil, ErrAbsent
	}
	if e.Source != device {
		return nil, access.ErrDenied
	}
	return e, nil
}

// Holding проверяет, что именно этот ПК держит задачу с этим номером аренды.
func (q *Queue) Holding(id, device string, token uint64) (Job, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	e, err := q.holding(id, device, token)
	if err != nil {
		return Job{}, err
	}
	return e.Job, nil
}

func (q *Queue) holding(id, device string, token uint64) (*entry, error) {
	e := q.jobs[id]
	if e == nil || e.Status != Leased || e.Lease == nil || e.Lease.Device != device || e.Token != token {
		return nil, ErrStale
	}
	return e, nil
}

// Needs говорит, какие файлы задачи ещё нужны на hub.
func (q *Queue) Needs(id string) (srcVer int, src bool, token uint64, out bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	e := q.jobs[id]
	if e == nil {
		return
	}
	return e.SrcVer, e.Status == Queued || e.Status == Leased && e.SrcSHA != "",
		e.Token, e.Status == Leased || e.Status == Deliver
}

func addFail(m map[string]int, device string) map[string]int {
	m = maps.Clone(m)
	if m == nil {
		m = map[string]int{}
	}
	m[device]++
	return m
}

// IsRefusal: отказ по правилам, а не сбой. Повторять такой запрос бесполезно.
func IsRefusal(err error) bool {
	return errors.Is(err, ErrStale) || errors.Is(err, ErrAbsent) || errors.Is(err, ErrBad) || errors.Is(err, access.ErrDenied)
}
