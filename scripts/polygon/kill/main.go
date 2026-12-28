// Полигон: настоящие hub и два агента, которых случайно убивают без предупреждения.
// Запуск: go run ./scripts/polygon/kill -bin bin/media-cluster.exe -dir <временная папка>
package main

import (
	"bytes"
	"flag"
	"fmt"
	"math/rand"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"mediacluster/internal/worker"
)

func must(err error) {
	if err != nil {
		stopAll()
		fmt.Println("ПРОВАЛ:", err)
		os.Exit(1)
	}
}

type proc struct {
	name string
	args []string
	cmd  *exec.Cmd
	log  *os.File
}

var all []*proc

func stopAll() {
	for _, p := range all {
		p.kill()
	}
}

func (p *proc) start(bin string) {
	p.cmd = exec.Command(bin, p.args...)
	p.cmd.Stdout, p.cmd.Stderr = p.log, p.log
	must(p.cmd.Start())
}

func (p *proc) kill() {
	if p.cmd != nil {
		p.cmd.Process.Kill()
		p.cmd.Wait()
		p.cmd = nil
	}
}

func main() {
	bin := flag.String("bin", "", "")
	dir := flag.String("dir", "", "")
	secs := flag.Int("secs", 25, "сколько секунд ронять")
	count := flag.Int("n", 40, "файлов")
	flag.Parse()
	must(os.MkdirAll(*dir, 0o755))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(err)
	addr := l.Addr().String()
	l.Close()

	mk := func(name string, args ...string) *proc {
		f, err := os.Create(filepath.Join(*dir, name+".log"))
		must(err)
		p := &proc{name: name, args: args, log: f}
		all = append(all, p)
		return p
	}
	d := func(n string) string { return filepath.Join(*dir, n) }
	run := func(args ...string) string {
		b, err := exec.Command(*bin, args...).CombinedOutput()
		if err != nil {
			must(fmt.Errorf("%v: %w: %s", args, err, b))
		}
		return string(b)
	}
	code := regexp.MustCompile(`/i/([A-Z0-9-]+)`)
	link := func(s string) string {
		m := code.FindStringSubmatch(s)
		if m == nil {
			must(fmt.Errorf("нет кода: %s", s))
		}
		return "http://" + addr + "/i/" + m[1]
	}
	h := mk("hub", "hub", "-dir", d("hub"), "-listen", addr, "-reserve", "0")
	h.start(*bin)
	time.Sleep(time.Second)
	out, _ := os.ReadFile(d("hub.log"))
	run("join", "-dir", d("a"), "-name", "дом", link(string(out)))
	run("join", "-dir", d("b"), "-name", "сервер", link(run("invite", "-dir", d("a"), "Сервер")))
	a := mk("a", "agent", "-dir", d("a"), "-check-delay", "60ms")
	b := mk("b", "agent", "-dir", d("b"), "-check-delay", "20ms")

	src := map[string][]byte{}
	args := []string{"add", "-check", "-dir", d("a")}
	must(os.MkdirAll(d("видео"), 0o755))
	for i := range *count {
		buf := make([]byte, 1+rand.Intn(12<<20))
		rand.Read(buf)
		p := filepath.Join(d("видео"), fmt.Sprintf("файл %02d.mp4", i))
		must(os.WriteFile(p, buf, 0o644))
		src[p] = buf
		args = append(args, p)
	}
	run(args...)
	a.start(*bin)
	b.start(*bin)

	kills := map[string]int{}
	begin := time.Now()
	for time.Since(begin) < time.Duration(*secs)*time.Second {
		time.Sleep(time.Duration(200+rand.Intn(900)) * time.Millisecond)
		p := all[rand.Intn(len(all))]
		p.kill()
		kills[p.name]++
		time.Sleep(time.Duration(rand.Intn(300)) * time.Millisecond)
		p.start(*bin)
	}
	fmt.Println("убито:", kills)
	time.Sleep(time.Second)
	ready := regexp.MustCompile(`готово +(\d+)`)
	st := ""
	for end := time.Now().Add(90 * time.Second); ; time.Sleep(time.Second) {
		st = run("status", "-dir", d("a"))
		if m := ready.FindStringSubmatch(st); m != nil && m[1] == fmt.Sprint(*count) {
			break
		}
		if time.Now().After(end) {
			fmt.Println(run("list", "-dir", d("a")))
			must(fmt.Errorf("не всё готово:\n%s", st))
		}
	}
	fmt.Printf("все %d готовы через %.0f с\n", *count, time.Since(begin).Seconds())
	time.Sleep(time.Second)
	for _, p := range all {
		o, _ := exec.Command("powershell", "-NoProfile", "-Command", fmt.Sprintf("$p=Get-Process -Id %d; '{0:n1} МБ, процессор {1:n2} с' -f ($p.WorkingSet64/1MB),$p.CPU", p.cmd.Process.Pid)).Output()
		fmt.Printf("%s: %s\n", p.name, strings.TrimSpace(string(o)))
	}
	stopAll()
	for p, want := range src {
		got, err := os.ReadFile(filepath.Join(filepath.Dir(p), "compressed", strings.TrimSuffix(filepath.Base(p), ".mp4")+".compressed.mp4"))
		must(err)
		worker.Flip(got)
		orig, err := os.ReadFile(p)
		must(err)
		if !bytes.Equal(got, want) || !bytes.Equal(orig, want) {
			must(fmt.Errorf("%s повреждён", p))
		}
	}
	es, err := os.ReadDir(filepath.Join(d("видео"), "compressed"))
	must(err)
	if len(es) != *count {
		must(fmt.Errorf("в compressed лишнее: %d вместо %d", len(es), *count))
	}
	fmt.Println("ВСЁ ЦЕЛО: результаты и оригиналы сверены, мусора нет")
}
