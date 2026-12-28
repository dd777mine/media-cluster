package queue

import (
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"mediacluster/internal/access"
)

// online: ПК выходил на связь недавно, значит сможет отдать оригинал.
func (q *Queue) online(device string, now time.Time) bool {
	return now.Sub(q.seen[device]) < LeaseTime
}

// Claim выдаёт задачу карте. Порядок: важность, затем свои файлы, затем то, что
// уже лежит на hub, затем порядок добавления. Если считать нечего, просит
// подвезти оригинал с другого ПК.
func (q *Queue) Claim(device, card string, kinds []string, now time.Time) (Job, bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.seen[device] = now
	// Карта свободна, а аренда на ней числится: агент перезапустился или ответ потерялся.
	for _, e := range q.jobs {
		if e.Lease != nil && e.Lease.Device == device && e.Lease.Card == card {
			if err := q.save(requeue(e.Job)); err != nil {
				return Job{}, false, err
			}
		}
	}
	var best, far *entry
	var bestLoc, ready, coming int
	for _, e := range q.jobs {
		if e.want == device {
			coming++
		}
		if e.Status != Queued || !has(kinds, e.Kind) || now.Before(q.wait[key{device, e.ID}]) || !q.rights.CanSend(e.Owner, device) {
			continue
		}
		loc := 1
		if e.Source == device {
			loc = 0
			if e.want != "" { // уже едет другому, берём в последнюю очередь
				loc = 2
			}
		} else if e.SrcSHA == "" {
			if e.want == "" && q.online(e.Source, now) && (far == nil || before(e, 0, far, 0)) {
				far = e
			}
			continue
		}
		ready++
		if best == nil || before(e, loc, best, bestLoc) {
			best, bestLoc = e, loc
		}
	}
	if ready < 2 && coming < 1 && far != nil { // следующий файл везём заранее, чтобы карта не стояла
		far.want = device
		q.touch(far)
	}
	if best == nil {
		return Job{}, false, nil
	}
	j := best.Job
	j.Status, j.Token, j.Error = Leased, j.Token+1, ""
	j.Lease = &Lease{device, card, now.Add(LeaseTime), now}
	return j, true, q.save(j)
}

func has(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func before(a *entry, la int, b *entry, lb int) bool {
	if a.Prio != b.Prio {
		return a.Prio > b.Prio
	}
	if la != lb {
		return la < lb
	}
	return a.Seq < b.Seq
}

// Sync продлевает аренды и возвращает поручения для ПК.
func (q *Queue) Sync(device string, held []Held, now time.Time) Orders {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.online(device, now) {
		q.ring() // ПК вернулся: его файлы снова можно везти
	}
	q.seen[device] = now
	var o Orders
	for _, h := range held {
		e, err := q.holding(h.ID, device, h.Token)
		if err == nil && !q.rights.CanSend(e.Owner, device) { // право отозвали посреди работы
			if serr := q.save(requeue(e.Job)); serr == nil {
				err = ErrStale
			}
		}
		if err != nil {
			o.Cancel = append(o.Cancel, h.ID)
			continue
		}
		// Срок в памяти: писать на диск каждые секунды незачем, после перезапуска hub даёт отсрочку.
		l := *e.Lease
		l.Until = now.Add(LeaseTime)
		e.Lease = &l
		p := h.Progress
		e.prog = &p
		q.touch(e)
	}
	for _, e := range q.jobs {
		if e.Source != device {
			continue
		}
		if e.want != "" && e.Status == Queued && e.SrcSHA == "" {
			o.Upload = append(o.Upload, e.Job)
		}
		if e.Status == Deliver {
			o.Deliver = append(o.Deliver, e.Job)
		}
	}
	return o
}

// Expire возвращает в очередь задачи пропавших ПК.
func (q *Queue) Expire(now time.Time) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	var set []Job
	for _, e := range q.jobs {
		if e.want != "" && (!q.online(e.Source, now) || !q.online(e.want, now)) {
			e.want = ""
			q.touch(e)
		}
		if e.Status == Leased && now.After(e.Lease.Until) {
			j := e.Job
			j.Lost++
			if j.Lost >= maxLost {
				j.Status, j.Lease = Failed, nil
				j.Error = fmt.Sprintf("исполнитель пропадал %d раз подряд: возможно, файл роняет программу", j.Lost)
			} else {
				j = requeue(j)
			}
			set = append(set, j)
		}
	}
	for k, t := range q.wait {
		if now.After(t) {
			delete(q.wait, k)
		}
	}
	if len(set) == 0 {
		return nil
	}
	return q.commit(set, nil)
}

// Release сразу возвращает в очередь то, что держит ПК. card пусто — все карты.
func (q *Queue) Release(device, card string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	var set []Job
	for _, e := range q.jobs {
		if e.Lease != nil && e.Lease.Device == device && (card == "" || e.Lease.Card == card) {
			set = append(set, requeue(e.Job))
		}
	}
	if len(set) == 0 {
		return nil
	}
	return q.commit(set, nil)
}

// SourceReady: оригинал целиком на hub.
func (q *Queue) SourceReady(id, device string, ver int, size int64, sha string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	e, err := q.own(id, device)
	if err != nil {
		return err
	}
	if e.Status != Queued || e.SrcVer != ver || size != e.Size {
		return ErrStale
	}
	j := e.Job
	j.SrcSHA = sha
	return q.save(j)
}

// SourceChanged: оригинал изменился или пропал. Всё посчитанное отбрасывается.
func (q *Queue) SourceChanged(id, device string, size, mtime int64, missing bool) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	e, err := q.own(id, device)
	if err != nil {
		return err
	}
	if !e.Active() {
		return nil
	}
	j := e.Job
	if missing {
		j.Status, j.Lease, j.SrcSHA, j.Error = Failed, nil, "", "исходник пропал: файл переместили или удалили"
		return q.save(j)
	}
	if j.Size == size && j.MTime == mtime {
		return nil
	}
	if j.Status != Hold {
		j = requeue(j)
	}
	j.Size, j.MTime, j.SrcSHA, j.Result, j.By = size, mtime, "", nil, nil
	j.SrcVer++
	return q.save(j)
}

// BlobLost: файла задачи на hub не оказалось. Возвращаем её на шаг назад.
func (q *Queue) BlobLost(id string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	e := q.jobs[id]
	if e == nil || e.SrcSHA == "" && e.Status != Deliver {
		return nil
	}
	j := requeue(e.Job)
	j.SrcSHA, j.Result, j.By = "", nil, nil
	return q.save(j)
}

// DeliverFailed: результат нельзя положить на место, нужно решение человека.
func (q *Queue) DeliverFailed(id, device string, token uint64, reason string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	e, err := q.own(id, device)
	if err != nil {
		return err
	}
	if e.Status != Deliver || e.Token != token {
		return ErrStale
	}
	j := e.Job
	j.Status, j.Error = Failed, reason
	return q.save(j)
}

func (r Report) valid() bool {
	b, err := hex.DecodeString(r.SHA)
	return err == nil && len(b) == 32 && r.Size > 0
}

func sameResult(j Job, device string, r Report) bool {
	return j.Result != nil && j.Result.SHA == r.SHA && j.Result.Size == r.Size && j.By != nil && j.By.Device == device
}

// Complete принимает результат чужого файла: он уже лежит на hub и сверен вызывающим.
func (q *Queue) Complete(id, device string, token uint64, r Report) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !r.valid() {
		return ErrBad
	}
	if e := q.jobs[id]; e != nil && e.Token == token && (e.Status == Deliver || e.Status == Done) && sameResult(e.Job, device, r) {
		return nil // повтор после потерянного ответа
	}
	e, err := q.holding(id, device, token)
	if err != nil {
		return err
	}
	if e.Source == device {
		return ErrBad
	}
	j := e.Job
	j.Status, j.By, j.Lease, j.Result, j.SrcSHA = Deliver, e.Lease, nil, &r, ""
	return q.save(j)
}

// CompleteOwn принимает результат, который ПК посчитал сам для своего файла и уже
// положил на место. Аренда не нужна: так сдаётся работа, сделанная без связи с hub.
func (q *Queue) CompleteOwn(id, device, card string, size, mtime int64, r Report, now time.Time) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !r.valid() {
		return ErrBad
	}
	e, err := q.own(id, device)
	if err != nil {
		return err
	}
	if e.Status == Done {
		return nil
	}
	if e.Size != size || e.MTime != mtime {
		return ErrStale // считали старую версию файла
	}
	j := e.Job
	j.Status, j.Lease, j.SrcSHA, j.Error, j.Result, j.Finished = Done, nil, "", "", &r, now
	j.By = &Lease{Device: device, Card: card}
	if e.Lease != nil {
		j.By.At = e.Lease.At
	}
	return q.save(j)
}

// Delivered: результат лежит рядом с оригиналом.
func (q *Queue) Delivered(id, device string, token uint64, now time.Time) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	e, err := q.own(id, device)
	if err != nil {
		return err
	}
	if e.Status == Done {
		return nil
	}
	if e.Status != Deliver || e.Token != token {
		return ErrStale
	}
	j := e.Job
	j.Status, j.Finished = Done, now
	return q.save(j)
}

// Fail возвращает задачу после неудачи и решает, пробовать ли ещё.
func (q *Queue) Fail(id, device string, token uint64, c Class, reason string, now time.Time) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	e, err := q.holding(id, device, token)
	if err != nil {
		return err
	}
	if len(reason) > 2000 {
		reason = strings.ToValidUTF8(reason[:2000], "")
	}
	j := requeue(e.Job)
	j.Error = reason
	switch c {
	case Busy:
	case Source:
		if e.Source != device {
			return access.ErrDenied
		}
		j.Status, j.SrcSHA = Failed, ""
	case Broken:
		j.Status, j.SrcSHA = Failed, ""
	case File:
		j.Fails = addFail(j.Fails, device)
		total := 0
		for _, n := range j.Fails {
			total += n
		}
		if len(j.Fails) >= 2 || total >= maxFails {
			j.Status, j.SrcSHA = Failed, ""
		}
	default:
		return ErrBad
	}
	if err := q.save(j); err != nil {
		return err
	}
	q.wait[key{device, id}] = now.Add(retryAfter)
	return nil
}

// On — задачи, которые сейчас держит ПК.
func (q *Queue) On(device string) (l []Job) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, e := range q.jobs {
		if e.Lease != nil && e.Lease.Device == device {
			l = append(l, e.Job)
		}
	}
	return
}
