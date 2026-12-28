package agent

// Без главного ПК: список своих задач хранится на диске, и они считаются на месте.

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"slices"

	"mediacluster/internal/fsx"
	"mediacluster/internal/queue"
)

// remember обновляет список своих ждущих задач, пока главный ПК на связи.
func (a *Agent) remember(ctx context.Context) {
	var last []byte
	for {
		var l []queue.Job
		if err := a.c.Call(ctx, "/api/mine", struct{}{}, &l); err == nil {
			b, err := json.Marshal(l)
			if err == nil && string(b) != string(last) && fsx.WriteFile(a.path("mine.json"), b) == nil {
				last = b
			}
		}
		if !sleep(ctx, 10*a.opt.Pause) {
			return
		}
	}
}

// local выбирает следующую свою задачу из сохранённого списка.
func (a *Agent) local(kinds []string) (queue.Job, bool) {
	var l []queue.Job
	b, err := os.ReadFile(a.path("mine.json"))
	if err != nil || json.Unmarshal(b, &l) != nil {
		return queue.Job{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, j := range l {
		if j.Source != a.conf.Device || !slices.Contains(kinds, j.Kind) || a.tried[j.ID] || a.held[j.ID] != nil {
			continue
		}
		if _, err := os.Stat(a.path("outbox", j.ID+".json")); err == nil {
			continue
		}
		a.tried[j.ID] = true
		log.Printf("[Media-Cluster] главный ПК недоступен, считаю свой файл: %s", j.Path)
		return j, true
	}
	return queue.Job{}, false
}
