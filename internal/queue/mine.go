package queue

import "slices"

// Waiting — свои задачи ПК, ждущие карту: он запоминает их на случай пропажи сервера.
func (q *Queue) Waiting(device string) []Job {
	q.mu.Lock()
	defer q.mu.Unlock()
	l := []Job{}
	for _, e := range q.jobs {
		if e.Source == device && e.Status == Queued {
			l = append(l, e.Job)
		}
	}
	slices.SortFunc(l, func(a, b Job) int {
		if a.Prio != b.Prio {
			return b.Prio - a.Prio
		}
		return int(a.Seq) - int(b.Seq)
	})
	return l[:min(len(l), 500)]
}
