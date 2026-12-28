package setup

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

// Настоящие автозапуск и «Пуск» не трогаем: своя ветка реестра и своя папка.
func TestУстановка(t *testing.T) {
	runKey = `Software\MediaClusterTest`
	defer advapi.NewProc("RegDeleteTreeW").Call(current, ptr(runKey))
	d := t.TempDir()
	t.Setenv("AppData", d)
	win := filepath.Join(d, "Microsoft", "Windows")
	os.MkdirAll(filepath.Join(win, "Start Menu", "Programs"), 0o755)
	os.MkdirAll(filepath.Join(win, "SendTo"), 0o755)
	src := filepath.Join(d, "скачано.exe")
	os.WriteFile(src, []byte("первая"), 0o755)
	p := Place{Root: filepath.Join(d, "Папка с пробелом"), State: d, Name: "Media Cluster проверка"}
	if p.Auto() || p.Installed() {
		t.Fatal("ещё ничего не ставили")
	}
	for _, text := range []string{"первая", "вторая"} { // второй раз — поверх
		os.WriteFile(src, []byte(text), 0o755)
		if err := p.Install(src); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(p.Exe()); string(b) != text {
			t.Fatalf("%s", b)
		}
	}
	if err := p.Install(p.Exe()); err != nil { // запустили уже установленную
		t.Fatal(err)
	}
	if !p.Auto() {
		t.Fatal("автозапуск не включился")
	}
	var b [1024]uint16
	n := uint32(len(b) * 2)
	regGet.Call(current, ptr(runKey), ptr(p.Name), 2, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n)))
	if v := syscall.UTF16ToString(b[:]); v != `"`+p.Exe()+`" guard` {
		t.Fatal(v)
	}
	for _, l := range p.linkPaths() {
		c := exec.Command("powershell", "-NoProfile", "-Command", "[Console]::OutputEncoding=[Text.Encoding]::UTF8; $s=(New-Object -ComObject WScript.Shell).CreateShortcut($env:MC_LINK); $s.TargetPath+'|'+$s.Arguments")
		c.Env = append(os.Environ(), "MC_LINK="+l)
		o, err := c.Output()
		if got := strings.TrimSpace(string(o)); err != nil || got != p.Exe()+"|window" {
			t.Errorf("%s: %q %v", l, got, err)
		}
	}
	if err := p.SetAuto(false); err != nil || p.Auto() {
		t.Fatal(err)
	}
	if err := p.Remove(); err != nil {
		t.Fatal(err)
	}
	for _, l := range p.linkPaths() {
		if _, err := os.Stat(l); err == nil {
			t.Error("ярлык остался", l)
		}
	}
}
