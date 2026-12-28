package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"mediacluster/internal/agent"
	"mediacluster/internal/guard"
	"mediacluster/internal/hub"
	"mediacluster/internal/proc"
	"mediacluster/internal/release"
	"mediacluster/internal/setup"
)

func ownerFile(hubDir string) string { return filepath.Join(hubDir, "owner.txt") }

// installable: в чужой папке состояния программа ничего на ПК не ставит.
func installable(p setup.Place) *setup.Place {
	if dir != p.State {
		return nil
	}
	return &p
}

func service(ctx context.Context, cmd string, fs *flag.FlagSet, args []string, place setup.Place) error {
	poll := fs.Duration("poll", 0, "как часто проверять обновления")
	health := fs.Duration("health", 0, "за сколько новая версия обязана заработать")
	extra := fs.String("agent-args", "", "только для полигона: ключ агента")
	noTray := fs.Bool("notray", false, "без значка возле часов")
	version := fs.String("version", "", "ожидаемая версия")
	delay := fs.Duration("check-delay", 0, "только для полигона")
	fs.Parse(args)
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	switch cmd {
	case "guard":
		o := guard.Options{Dir: dir, Exe: exe, Tray: !*noTray && *extra == "", Poll: *poll, Health: *health}
		if *extra != "" {
			o.Args = []string{*extra}
		}
		err := guard.Run(ctx, o)
		if errors.Is(err, guard.ErrRunning) && *extra == "" {
			return nil // второй запуск не нужен и не ошибка
		}
		return err
	case "selfcheck":
		return selfcheck(ctx, *version, *delay > 0)
	case "quit":
		if place.Stop() {
			return nil
		}
		return guard.Quit(dir)
	case "uninstall":
		if err := errors.Join(place.Remove(), guard.Quit(dir)); err != nil {
			return err
		}
		fmt.Printf("Автозапуск и ярлыки убраны. Программу можно удалить: %s\nОчередь и настройки остались: %s\n", place.Root, dir)
		return nil
	case "log":
		f, err := os.Open(filepath.Join(dir, "log.txt"))
		if err != nil {
			return errors.New("журнала ещё нет")
		}
		defer f.Close()
		if st, err := f.Stat(); err == nil && st.Size() > 8000 {
			f.Seek(-8000, io.SeekEnd)
		}
		b, err := io.ReadAll(f)
		if i := bytes.IndexByte(b, '\n'); i >= 0 && len(b) == 8000 {
			b = b[i+1:]
		}
		os.Stdout.Write(b)
		return err
	}
	return install(ctx, fs.Arg(0), exe, place)
}

func install(ctx context.Context, what, exe string, place setup.Place) error {
	server := what == "hub"
	_, err := agent.Load(dir)
	joined := err == nil
	switch o, ok := release.OwnOffer(); {
	case server:
		if _, ok := setup.LoadServer(dir); !ok {
			if err := (setup.Server{Listen: setup.OpenAddr, Reserve: 10}).Save(dir); err != nil {
				return err
			}
		}
	case joined:
	case what != "":
		_, err = agent.Join(ctx, dir, what, "")
	case ok:
		_, err = agent.Join(ctx, dir, o.Addr+"/i/"+o.Code, "", o.Hub)
	default:
		return errors.New("нужна ссылка-приглашение или слово hub: media-cluster install <ссылка|hub>")
	}
	if !server && err != nil {
		return err
	}
	if err := guard.Quit(dir); err != nil && !place.Stop() {
		return err
	}
	if err := place.Install(exe); err != nil {
		return err
	}
	if !place.Start() {
		c := exec.Command(place.Exe(), "guard", "-dir", dir)
		proc.Detach(c)
		if err := c.Start(); err != nil {
			return err
		}
	}
	fmt.Println("Установлено, запускается вместе с системой:", place.Exe())
	if server && !joined {
		s, _ := setup.LoadServer(dir)
		for range 100 {
			if b, err := os.ReadFile(ownerFile(setup.HubDir(dir))); err == nil {
				if len(b) > 0 {
					fmt.Println("\nОткрой на своём ПК или телефоне, чтобы стать владельцем (сутки, один раз):")
					for _, l := range s.Links() {
						fmt.Printf("  %s/i/%s\n", l, b)
					}
				}
				return nil
			}
			time.Sleep(100 * time.Millisecond)
		}
		return errors.New("сервер не запустился, смотри media-cluster log")
	}
	return nil
}

// selfcheck: новая версия доказывает, что на этом ПК она сможет работать. Старая при этом ещё работает.
func selfcheck(ctx context.Context, want string, polygon bool) error {
	if want != "" && want != release.Version {
		return fmt.Errorf("это версия %s, а не %s", release.Version, want)
	}
	if _, ok := setup.LoadServer(dir); ok {
		tmp, err := os.MkdirTemp("", "mc-check-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		src := filepath.Join(setup.HubDir(dir), "state")
		if _, err := os.Stat(src); err == nil {
			if err := os.CopyFS(filepath.Join(tmp, "state"), os.DirFS(src)); err != nil {
				return err
			}
		}
		h, err := hub.Open(hub.Options{Dir: tmp})
		if err != nil {
			return fmt.Errorf("не читается состояние сервера: %w", err)
		}
		h.Close()
	}
	conf, err := agent.Load(dir)
	if err != nil {
		return nil
	}
	c, err := conf.Client(dir)
	if err != nil {
		return err
	}
	if err := c.Call(ctx, "/api/self", struct{}{}, nil); err != nil {
		return fmt.Errorf("сервер не ответил: %w", err)
	}
	if had := release.LoadHealth(dir).Cards; had > 0 && !polygon {
		cards, err := videoCards(ctx)
		if err != nil {
			return err
		}
		if len(cards) < had {
			return fmt.Errorf("видеокарт стало меньше: было %d, видно %d", had, len(cards))
		}
	}
	return nil
}
