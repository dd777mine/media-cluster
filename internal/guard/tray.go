package guard

import (
	"context"
	"fmt"
	"log"
	"os/exec"
	"sync"
	"time"

	"mediacluster/internal/agent"
	"mediacluster/internal/hub"
	"mediacluster/internal/icon"
	"mediacluster/internal/proc"
	"mediacluster/internal/tray"
)

const title = "Media Cluster"

// tray показывает значок и раз в несколько секунд узнаёт у сервера, что делать.
func (g *Guard) tray() {
	var mu sync.Mutex
	var me hub.SelfResp
	online := false
	call := func(path string, in, out any) error {
		conf, err := agent.Load(g.opt.Dir)
		if err != nil {
			return err
		}
		c, err := conf.Client(g.opt.Dir)
		if err != nil {
			return err
		}
		defer c.HTTP.CloseIdleConnections()
		ctx, stop := context.WithTimeout(g.ctx, 8*time.Second)
		defer stop()
		return c.Call(ctx, path, in, out)
	}
	var t *tray.Tray
	refresh := func(tell bool) {
		var s hub.SelfResp
		err := call("/api/self", struct{}{}, &s)
		mu.Lock()
		was, had := me, online
		me, online = s, err == nil
		mu.Unlock()
		st, tip := icon.Idle, "ждёт файлов"
		switch {
		case err != nil:
			st, tip = icon.Offline, "нет связи с сервером"
		case s.Bad > 0:
			st, tip = icon.Bad, fmt.Sprintf("нужно решение: %d", s.Bad)
		case s.Pause:
			st, tip = icon.Pause, "пауза"
		case s.Until:
			st, tip = icon.Pause, "ПК занят тобой"
		case s.Working > 0:
			st, tip = icon.Work, fmt.Sprintf("сжимает, осталось файлов: %d", s.Left)
		}
		t.Set(st, title+": "+tip)
		if tell && had && err == nil {
			if s.Bad > was.Bad {
				t.Notify("Нужно твоё решение", fmt.Sprintf("Файлов, которые не получились: %d. Открой «Внимание».", s.Bad))
			} else if was.Left > 0 && s.Left == 0 && s.Done > was.Done {
				t.Notify("Всё готово", "Очередь закончилась, сжатые копии лежат рядом с оригиналами.")
			}
		}
	}
	open := func() {
		c := exec.Command(g.opt.Exe, "window", "-dir", g.opt.Dir)
		proc.Detach(c)
		if err := c.Start(); err != nil {
			log.Printf("[Media-Cluster] окно не открылось: %v", err)
			return
		}
		go c.Wait()
	}
	do := func(what string, hours int) func() {
		return func() {
			conf, err := agent.Load(g.opt.Dir)
			if err == nil {
				err = call("/api/control", hub.ControlReq{Device: conf.Device, Do: what, Hours: hours}, nil)
			}
			if err != nil {
				t.Notify("Не получилось", err.Error())
			}
			refresh(false)
		}
	}
	menu := func() []tray.Item {
		mu.Lock()
		s, on := me, online
		mu.Unlock()
		l := []tray.Item{{Text: "Открыть", Do: open, Bold: true}, {}}
		if s.Pause || s.Last || s.Until {
			l = append(l, tray.Item{Text: "Вернуть этот ПК в работу", Do: do("run", 0), Off: !on})
		}
		return append(l,
			tray.Item{Text: "Пауза этого ПК", Do: do("pause", 0), Off: !on || s.Pause, Check: s.Pause},
			tray.Item{Text: "Стоп после текущего файла", Do: do("last", 0), Off: !on || s.Last, Check: s.Last},
			tray.Item{Text: "Занять этот ПК на 2 часа", Do: do("reserve", 2), Off: !on, Check: s.Until},
			tray.Item{},
			tray.Item{Text: "Выход", Do: func() {
				mu.Lock()
				n := me.Working
				mu.Unlock()
				if n == 0 || tray.Ask(title, "Сейчас сжимается видео. Если выйти, этот файл потом начнётся заново.\n\nВыйти?") {
					g.stop()
				}
			}})
	}
	var err error
	if t, err = tray.New(title, menu, open); err != nil {
		log.Printf("[Media-Cluster] %v", err)
		return
	}
	defer t.Close()
	for {
		refresh(true)
		if !g.sleep(4 * time.Second) {
			return
		}
	}
}
