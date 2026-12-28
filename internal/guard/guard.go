// Пакет guard: сторож. Держит агента и свой сервер запущенными, обновляет программу, показывает трей.
package guard

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"

	"mediacluster/internal/agent"
	"mediacluster/internal/asr"
	"mediacluster/internal/fsx"
	"mediacluster/internal/hub"
	"mediacluster/internal/proc"
	"mediacluster/internal/release"
	"mediacluster/internal/settings"
	"mediacluster/internal/setup"
)

// Options — настройки сторожа.
type Options struct {
	Dir    string        // папка состояния
	Exe    string        // своя программа
	Args   []string      // дополнительные ключи агента, для полигона
	Tray   bool          // показывать значок
	Poll   time.Duration // как часто спрашивать о новой версии
	Health time.Duration // за сколько новая версия обязана заработать
}

// Guard — работающий сторож.
type Guard struct {
	opt    Options
	ctx    context.Context
	stop   context.CancelFunc
	unlock func()
	log    *logFile
	mu     sync.Mutex
	kids   map[string]*child
	wg     sync.WaitGroup
	next   func() error // чем заняться после остановки: запустить другую версию
}

type child struct {
	in    io.WriteCloser
	done  chan struct{}
	drain bool // просили закончить и больше не запускать
}

var ErrRunning = errors.New("программа на этом ПК уже запущена")

func lockPath(dir string) string { return filepath.Join(dir, "guard.lock") }

// Running сообщает, работает ли сторож.
func Running(dir string) bool {
	unlock, err := fsx.Lock(lockPath(dir))
	if err == nil {
		unlock()
	}
	return err != nil
}

// Quit просит работающего сторожа закрыться и ждёт этого.
func Quit(dir string) error {
	if !Running(dir) {
		return nil
	}
	if err := os.WriteFile(filepath.Join(dir, "quit"), nil, 0o600); err != nil {
		return err
	}
	for range 150 {
		if !Running(dir) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("программа не закрылась за 15 секунд")
}

// Run работает, пока не попросят закрыться.
func Run(ctx context.Context, o Options) error {
	if o.Poll == 0 {
		o.Poll = time.Minute
	}
	if o.Health == 0 {
		o.Health = 3 * time.Minute
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return err
	}
	unlock, err := fsx.Lock(lockPath(o.Dir))
	for i := 0; err != nil && i < 50; i++ { // прежняя версия могла ещё не закрыться
		time.Sleep(100 * time.Millisecond)
		unlock, err = fsx.Lock(lockPath(o.Dir))
	}
	if err != nil {
		return ErrRunning
	}
	os.Remove(filepath.Join(o.Dir, "quit"))
	g := &Guard{opt: o, unlock: unlock, kids: map[string]*child{}, log: &logFile{path: filepath.Join(o.Dir, "log.txt")}}
	log.SetOutput(io.MultiWriter(g.log, os.Stderr))
	g.ctx, g.stop = context.WithCancel(ctx)
	defer g.stop()
	log.Printf("[Media-Cluster] сторож %s запущен", release.Version)

	if g.begin() {
		g.keep("hub", g.hubArgs)
		g.keep("agent", g.agentArgs)
		g.wg.Go(g.updates)
		g.wg.Go(g.watchQuit)
		if o.Tray {
			g.wg.Go(g.tray)
		}
	}
	<-g.ctx.Done()
	g.wg.Wait()
	unlock()
	log.Print("[Media-Cluster] сторож закрыт")
	g.mu.Lock()
	next := g.next
	g.mu.Unlock()
	if next != nil {
		return next()
	}
	return nil
}

func (g *Guard) watchQuit() {
	for g.sleep(500 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(g.opt.Dir, "quit")); err == nil {
			g.stop()
		}
	}
}

func (g *Guard) sleep(d time.Duration) bool {
	select {
	case <-g.ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func (g *Guard) hubArgs() []string {
	s, ok := setup.LoadServer(g.opt.Dir)
	if !ok {
		return nil
	}
	return []string{"hub", "-dir", setup.HubDir(g.opt.Dir), "-listen", s.Listen, "-reserve", strconv.FormatInt(s.Reserve, 10)}
}

func (g *Guard) agentArgs() []string {
	if _, err := agent.Load(g.opt.Dir); err != nil {
		return nil
	}
	a := []string{"agent", "-dir", g.opt.Dir}
	u := settings.Load(g.opt.Dir).ASR
	if u == "" && asr.Installed(g.opt.Dir) {
		u = "local"
	}
	if u != "" {
		a = append(a, "-asr", u)
	}
	return append(a, g.opt.Args...)
}

// keep держит программу запущенной. args решает, нужна ли она и с какими ключами.
func (g *Guard) keep(name string, args func() []string) {
	g.wg.Go(func() {
		runtime.LockOSThread() // на Linux ребёнок живёт, пока жив запустивший его поток
		defer runtime.UnlockOSThread()
		pause := time.Second
		for g.ctx.Err() == nil {
			a := args()
			g.mu.Lock()
			held := g.kids[name] != nil && g.kids[name].drain
			g.mu.Unlock()
			if a == nil || held {
				g.sleep(300 * time.Millisecond)
				continue
			}
			at := time.Now()
			err := g.run(name, a, args)
			if g.ctx.Err() != nil {
				return
			}
			g.mu.Lock()
			asked := g.kids[name].drain
			g.mu.Unlock()
			if err == errChanged || asked {
				continue
			}
			if time.Since(at) > time.Minute {
				pause = time.Second
			}
			log.Printf("[Media-Cluster] %s остановился (%v), запускаю снова через %v", name, err, pause)
			g.sleep(pause)
			pause = min(2*pause, time.Minute)
		}
	})
}

var errChanged = errors.New("настройки изменились")

func (g *Guard) run(name string, a []string, args func() []string) error {
	c := exec.Command(g.opt.Exe, a...)
	c.Env = append(os.Environ(), hub.GuardEnv+"=1")
	c.Stdout, c.Stderr = g.log, g.log
	proc.Child(c)
	in, err := c.StdinPipe()
	if err != nil {
		return err
	}
	k := &child{in: in, done: make(chan struct{})}
	g.mu.Lock()
	if old := g.kids[name]; old != nil && old.drain { // только что попросили не запускать
		g.mu.Unlock()
		in.Close()
		return nil
	}
	if err := c.Start(); err != nil {
		g.kids[name] = &child{done: k.done}
		close(k.done)
		g.mu.Unlock()
		return err
	}
	g.kids[name] = k
	g.mu.Unlock()
	proc.Tie(c)
	go func() {
		defer in.Close() // закрытый вход — просьба выйти
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-k.done:
				return
			case <-g.ctx.Done():
			case <-t.C:
				if same(args(), a) {
					continue
				}
			}
			in.Close()
			select {
			case <-k.done:
			case <-time.After(10 * time.Second):
				c.Process.Kill()
			}
			return
		}
	}()
	err = c.Wait()
	close(k.done)
	if !same(args(), a) {
		return errChanged
	}
	return err
}

func same(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// quiet просит программу закончить текущие дела, выйти и больше не запускаться.
func (g *Guard) quiet(name string) bool {
	g.mu.Lock()
	k := g.kids[name]
	if k == nil {
		k = &child{done: make(chan struct{})}
		close(k.done)
		g.kids[name] = k
	}
	k.drain = true
	g.mu.Unlock()
	if k.in != nil {
		io.WriteString(k.in, "drain\n")
	}
	select {
	case <-k.done:
		return true
	case <-g.ctx.Done():
		return false
	}
}

func (g *Guard) resume(name string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if k := g.kids[name]; k != nil {
		k.drain = false
	}
}

// Orders слушает просьбы сторожа: закончить дела или выйти сразу.
func Orders(ctx context.Context) (context.Context, <-chan struct{}) {
	drain := make(chan struct{})
	if os.Getenv(hub.GuardEnv) == "" {
		return ctx, drain
	}
	ctx, stop := context.WithCancel(ctx)
	go func() {
		s := bufio.NewScanner(os.Stdin)
		for asked := false; s.Scan(); {
			if s.Text() == "drain" && !asked {
				asked = true
				close(drain)
			}
		}
		stop()
	}()
	return ctx, drain
}

// logFile — общий журнал. Больше 5 МБ не растёт: прежний остаётся рядом один раз.
type logFile struct {
	mu   sync.Mutex
	path string
}

func (l *logFile) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if st, err := os.Stat(l.path); err == nil && st.Size() > 5<<20 {
		os.Rename(l.path, l.path+".1")
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	return f.Write(b)
}
