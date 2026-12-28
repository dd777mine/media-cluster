// badver — намеренно сломанная версия для проверки отката. Собирается с -X main.mode=…
//
//	agent: сторож и сервер работают, агент падает
//	guard: проверку проходит, а сам сторож падает сразу
//	hang:  сторож молча висит и ничего не делает
package main

import (
	"context"
	"flag"
	"net"
	"os"
	"time"

	"mediacluster/internal/guard"
	"mediacluster/internal/hub"
)

var mode = "agent"

func main() {
	cmd := os.Args[1]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	dir := fs.String("dir", "", "")
	poll := fs.Duration("poll", 0, "")
	health := fs.Duration("health", 0, "")
	extra := fs.String("agent-args", "", "")
	listen := fs.String("listen", "", "")
	fs.Int64("reserve", 0, "")
	fs.String("version", "", "")
	fs.Duration("check-delay", 0, "")
	fs.Bool("notray", false, "")
	fs.Parse(os.Args[2:])
	switch {
	case cmd == "selfcheck":
	case cmd == "guard" && mode == "hang":
		time.Sleep(5 * time.Minute)
	case cmd == "guard" && mode == "agent":
		exe, _ := os.Executable()
		guard.Run(context.Background(), guard.Options{Dir: *dir, Exe: exe, Args: []string{*extra}, Poll: *poll, Health: *health})
	case cmd == "hub":
		ctx, _ := guard.Orders(context.Background())
		h, err := hub.Open(hub.Options{Dir: *dir})
		if err != nil {
			os.Exit(1)
		}
		l, err := net.Listen("tcp", *listen)
		if err != nil {
			os.Exit(1)
		}
		context.AfterFunc(ctx, h.Close)
		h.Serve(l)
	default:
		os.Exit(1)
	}
}
