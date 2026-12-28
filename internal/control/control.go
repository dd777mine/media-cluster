// Пакет control: пауза, стоп после файла, бронь ПК и выключенные карты. Переживает перезапуск.
package control

import (
	"encoding/json"
	"errors"
	"maps"
	"sync"
	"time"

	"mediacluster/internal/journal"
)

const (
	All     = "*" // весь кластер
	Paused  = "pause"
	Off     = "off"
	kind    = "control"
	Forever = 100 * 365 * 24 * time.Hour
)

// State — распоряжения для одного ПК или всего кластера.
type State struct {
	Pause bool              `json:"pause,omitempty"` // процессы заморожены
	Last  bool              `json:"last,omitempty"`  // новых файлов не брать
	Until time.Time         `json:"until,omitzero"`  // ПК занят хозяином
	Cards map[string]string `json:"cards,omitempty"` // карта: pause или off
}

// Board — все распоряжения.
type Board struct {
	mu sync.Mutex
	j  *journal.Journal
	m  map[string]State
}

func New() *Board { return &Board{m: map[string]State{}} }

func (b *Board) Attach(j *journal.Journal) { b.j = j }

func (b *Board) Apply(c journal.Change) (bool, error) {
	if c.Kind != kind {
		return false, nil
	}
	var s State
	if c.Data != nil {
		if err := json.Unmarshal(c.Data, &s); err != nil {
			return true, err
		}
	}
	b.m[c.ID] = s
	return true, nil
}

// Freeze держит состояние неизменным на время снимка.
func (b *Board) Freeze(f func(dump func(func(journal.Change) error) error) error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return f(func(y func(journal.Change) error) error {
		for id, s := range b.m {
			c, err := journal.Put(kind, id, s)
			if err == nil {
				err = y(c)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// Get возвращает распоряжения.
func (b *Board) Get(id string) State {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.m[id]
	s.Cards = maps.Clone(s.Cards)
	return s
}

// Change меняет распоряжения одной операцией.
func (b *Board) Change(id string, f func(*State)) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.m[id]
	s.Cards = maps.Clone(s.Cards)
	if s.Cards == nil {
		s.Cards = map[string]string{}
	}
	f(&s)
	if len(s.Cards) > 64 {
		return errors.New("слишком много карт")
	}
	c, err := journal.Put(kind, id, s)
	if err != nil {
		return err
	}
	if err := b.j.Commit(c); err != nil {
		return err
	}
	b.m[id] = s
	return nil
}

// Work сообщает, может ли карта брать новые файлы и должна ли замереть.
func (b *Board) Work(device, card string, now time.Time) (take, frozen bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	a, d := b.m[All], b.m[device]
	frozen = a.Pause || d.Pause || d.Cards[card] == Paused
	take = !frozen && !a.Last && !d.Last && d.Cards[card] == "" && !now.Before(d.Until)
	return
}
