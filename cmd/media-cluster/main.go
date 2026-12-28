// media-cluster — одна программа для сервера, ПК и командной строки.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"mediacluster/internal/access"
	"mediacluster/internal/agent"
	"mediacluster/internal/guard"
	"mediacluster/internal/hub"
	"mediacluster/internal/media"
	"mediacluster/internal/panel"
	"mediacluster/internal/proc"
	"mediacluster/internal/queue"
	"mediacluster/internal/setup"
	"mediacluster/internal/tray"
	"mediacluster/internal/watch"
	"mediacluster/internal/wire"
	"mediacluster/internal/worker"
)

const usage = `media-cluster <команда>

  window                  открыть окно (так же и без команды)
  hub                     запустить сервер-координатор
  join <ссылка>           подключить этот ПК
  install [ссылка]        установить на этот ПК и включить автозапуск
  install hub             то же, но с сервером для всей домашней сети
  uninstall               убрать автозапуск и ярлыки; очередь и видео остаются
  quit                    закрыть программу до следующего входа в систему
  log                     последние записи журнала
  agent                   запустить только работу, без сторожа
  add <файл|папка>...     поставить видео в очередь
                          -preset мой|качество|баланс|место|h264|максимум|турбо  -cq 28,5  -hold
  run <файл|папка>...     сжать прямо здесь, без сервера (те же -preset и -cq)
  cards                   какие видеокарты подходят
  status                  сколько задач и в каком состоянии
  list                    список задач
  start|stop|retry|first|last|remove <номер>...
  devices                 участники и ПК
  invite <имя>            подключить новый ПК: создаст участника и код

Общий флаг: -dir <папка состояния>`

var dir string

func main() {
	proc.Console()
	log.SetOutput(os.Stderr)
	if len(os.Args) < 2 {
		os.Args = append(os.Args, "window") // двойной щелчок по программе
	}
	if a := os.Args[1]; a == "help" || a == "-h" || a == "--help" {
		fmt.Println(usage)
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1], os.Args[2:]); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "[Media-Cluster]", err)
		if os.Args[1] == "window" {
			tray.Alert("Media Cluster", err.Error())
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, cmd string, args []string) error {
	place := setup.Default()
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	state := place.State
	if cmd == "hub" {
		state = setup.HubDir(state)
	}
	fs.StringVar(&dir, "dir", state, "папка состояния")
	switch cmd {
	case "hub":
		listen := fs.String("listen", ":8095", "адрес и порт")
		reserve := fs.Int64("reserve", 10, "сколько ГБ диска не занимать")
		fs.Parse(args)
		return runHub(ctx, *listen, *reserve<<30)
	case "join":
		name := fs.String("name", "", "имя ПК")
		fs.Parse(args)
		if fs.NArg() != 1 {
			return errors.New("нужна ссылка-приглашение")
		}
		c, err := agent.Join(ctx, dir, fs.Arg(0), *name)
		if err == nil {
			fmt.Printf("Подключено. Этот ПК в кластере: %s\n", c.Name)
		}
		return err
	case "agent":
		delay := fs.Duration("check-delay", 0, "только для полигона: проверочная работа вместо видео, пауза на каждый МБ")
		fs.String("asr", "", "только чтобы сторож перезапустил агента при смене адреса")
		fs.Parse(args)
		proc.Bind()
		cards := []agent.Card{{Name: "проверка", Runners: map[string]agent.Runner{"check": worker.Check{Delay: *delay}}}}
		note := ""
		if *delay == 0 {
			var err error
			if cards, err = videoCards(ctx); err != nil { // без ffmpeg ПК всё равно раздаёт и принимает файлы
				log.Printf("[Media-Cluster] %v", err)
				note = err.Error()
			}
		}
		ctx, drain := guard.Orders(ctx)
		a, err := agent.New(agent.Options{Dir: dir, Cards: cards, Note: note, Drain: drain})
		if err != nil {
			return err
		}
		log.Print("[Media-Cluster] агент запущен")
		go watch.Run(ctx, dir)
		return a.Run(ctx)
	case "window":
		debug := fs.String("listen", "", "только показать адрес страницы, без окна")
		fs.Parse(args)
		return panel.Run(ctx, dir, *debug, installable(place), fs.Args())
	case "guard", "selfcheck", "install", "uninstall", "quit", "log":
		return service(ctx, cmd, fs, args, place)
	case "cards":
		fs.Parse(args)
		_, err := videoCards(ctx)
		return err
	}
	var o addOptions
	if cmd == "add" || cmd == "run" {
		o.flags(fs)
	}
	fs.Parse(args)
	if cmd == "run" {
		return runLocal(ctx, o, fs.Args())
	}
	conf, err := agent.Load(dir)
	if err != nil {
		return err
	}
	c, err := conf.Client(dir)
	if err != nil {
		return err
	}
	switch cmd {
	case "add":
		return add(ctx, c, o, fs.Args())
	case "status":
		var m map[queue.Status]int
		if err := c.Call(ctx, "/api/counts", struct{}{}, &m); err != nil {
			return err
		}
		for _, s := range []queue.Status{queue.Hold, queue.Queued, queue.Leased, queue.Deliver, queue.Done, queue.Stopped, queue.Failed} {
			fmt.Printf("%-16s %d\n", names[s], m[s])
		}
		return nil
	case "list":
		return list(ctx, c)
	case "start", "stop", "retry", "first", "last", "remove":
		var n int
		err := c.Call(ctx, "/api/act", hub.ActReq{Action: cmd, IDs: fs.Args()}, &n)
		if err == nil {
			fmt.Println("Изменено задач:", n)
		}
		return err
	case "devices":
		var r hub.AccessResp
		if err := c.Call(ctx, "/api/access", struct{}{}, &r); err != nil {
			return err
		}
		return print(r)
	case "invite":
		if fs.NArg() != 1 {
			return errors.New("нужно имя участника")
		}
		var m access.Member
		if err := c.Call(ctx, "/api/member", access.Member{Name: fs.Arg(0)}, &m); err != nil {
			return err
		}
		var code string
		if err := c.Call(ctx, "/api/invite", hub.InviteReq{Member: m.ID, Hours: 1, Uses: 1}, &code); err != nil {
			return err
		}
		fmt.Printf("Действует 1 час, на один ПК. Пока только считает, отправлять не может.\nОткрой на новом ПК, программа скачается уже настроенной:\n\n%s/i/%s\n", conf.Addrs[0], code)
		return nil
	}
	return fmt.Errorf("нет такой команды: %s\n\n%s", cmd, usage)
}

var names = map[queue.Status]string{queue.Hold: "ждут старта", queue.Queued: "в очереди", queue.Leased: "считаются",
	queue.Deliver: "едут обратно", queue.Done: "готово", queue.Stopped: "остановлены", queue.Failed: "нужно внимание"}

func print(v any) error {
	e := json.NewEncoder(os.Stdout)
	e.SetIndent("", "  ")
	return e.Encode(v)
}

func runHub(ctx context.Context, listen string, reserve int64) error {
	ctx, drain := guard.Orders(ctx)
	h, err := hub.Open(hub.Options{Dir: dir, Reserve: reserve})
	if err != nil {
		return err
	}
	defer h.Close()
	l, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	code, err := h.OwnerCode()
	if err != nil {
		return err
	}
	os.WriteFile(ownerFile(dir), []byte(code), 0o600)
	log.Printf("[Media-Cluster] hub слушает %s", l.Addr())
	if code != "" {
		_, port, _ := net.SplitHostPort(l.Addr().String())
		fmt.Println("\nПервый запуск. Подключи свой ПК как владелец (сутки, один раз):")
		for _, ip := range append([]string{"127.0.0.1"}, setup.LocalIPs()...) {
			fmt.Printf("  media-cluster join http://%s/i/%s\n", net.JoinHostPort(ip, port), code)
		}
		fmt.Println()
	}
	defer context.AfterFunc(ctx, h.Close)()
	go func() {
		select {
		case <-drain:
			h.Close()
		case <-ctx.Done():
		}
	}()
	return h.Serve(l)
}

func list(ctx context.Context, c *wire.Client) error {
	for since, more := uint64(0), true; more; {
		var r hub.ChangesResp
		if err := c.Call(ctx, "/api/changes", hub.ChangesReq{Since: since}, &r); err != nil {
			return err
		}
		for _, j := range r.Jobs {
			p := ""
			if j.Progress != nil {
				p = fmt.Sprintf(" %.0f%%", j.Progress.Percent)
			}
			note := j.Error
			var r media.Result
			if j.Result != nil && json.Unmarshal(j.Result.Info, &r) == nil && r.Out.Size > 0 {
				note = summary(r) + "  " + r.Note
			}
			if j.By != nil {
				note += "  " + j.By.Card
			}
			fmt.Println(strings.TrimSpace(fmt.Sprintf("%s  %-14s%s  %s  %s", j.ID, names[j.Status], p, j.Path, note)))
		}
		since, more = r.Rev, r.More
	}
	return ctx.Err()
}
