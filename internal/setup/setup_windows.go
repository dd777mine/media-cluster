package setup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

const goos = "windows"

var (
	advapi  = syscall.NewLazyDLL("advapi32.dll")
	regSet  = advapi.NewProc("RegSetKeyValueW")
	regDel  = advapi.NewProc("RegDeleteKeyValueW")
	regGet  = advapi.NewProc("RegGetValueW")
	ole     = syscall.NewLazyDLL("ole32.dll")
	coInit  = ole.NewProc("CoInitializeEx")
	coDone  = ole.NewProc("CoUninitialize")
	coNew   = ole.NewProc("CoCreateInstance")
	runKey  = `Software\Microsoft\Windows\CurrentVersion\Run`
	current = uintptr(0x80000001)
)

// Default — обычная установка для этого пользователя.
func Default() Place {
	local, _ := os.UserCacheDir()
	conf, _ := os.UserConfigDir()
	return Place{Root: filepath.Join(local, "Programs", "media-cluster"), State: filepath.Join(conf, "media-cluster", "agent"), Name: "Media Cluster"}
}

func u16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func ptr(s string) uintptr { return uintptr(unsafe.Pointer(u16(s))) }

// SetAuto включает или выключает запуск при входе в Windows.
func (p Place) SetAuto(on bool) error {
	if !on {
		if r, _, _ := regDel.Call(current, ptr(runKey), ptr(p.Name)); r != 0 && r != 2 {
			return fmt.Errorf("автозапуск не выключился: ошибка %d", r)
		}
		return nil
	}
	v, _ := syscall.UTF16FromString(`"` + p.Exe() + `" guard`)
	if r, _, _ := regSet.Call(current, ptr(runKey), ptr(p.Name), 1, uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)*2)); r != 0 {
		return fmt.Errorf("автозапуск не включился: ошибка %d", r)
	}
	return nil
}

// Auto сообщает, включён ли автозапуск именно этой программы.
func (p Place) Auto() bool {
	var b [2048]uint16
	n := uint32(len(b) * 2)
	r, _, _ := regGet.Call(current, ptr(runKey), ptr(p.Name), 2, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n)))
	return r == 0 && strings.Contains(strings.ToLower(syscall.UTF16ToString(b[:])), strings.ToLower(p.Exe()))
}

func (p Place) linkPaths() []string {
	conf, _ := os.UserConfigDir()
	win := filepath.Join(conf, "Microsoft", "Windows")
	return []string{filepath.Join(win, "Start Menu", "Programs", p.Name+".lnk"), filepath.Join(win, "SendTo", p.Name+".lnk")}
}

// links кладёт ярлык в «Пуск» и пункт в «Отправить».
func (p Place) links() error {
	var err error
	for _, l := range p.linkPaths() {
		err = errors.Join(err, shortcut(l, p.Exe(), "window"))
	}
	return err
}

type com struct{ vt *[32]uintptr }

func (c *com) call(i int, a ...uintptr) error {
	if r, _, _ := syscall.SyscallN(c.vt[i], append([]uintptr{uintptr(unsafe.Pointer(c))}, a...)...); int32(r) < 0 {
		return fmt.Errorf("ярлык не создан: 0x%08x", uint32(r))
	}
	return nil
}

func shortcut(link, exe, args string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if r, _, _ := coInit.Call(0, 2); int32(r) >= 0 {
		defer coDone.Call()
	}
	tail := [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}
	id, face, file := syscall.GUID{Data1: 0x00021401, Data4: tail}, syscall.GUID{Data1: 0x000214F9, Data4: tail}, syscall.GUID{Data1: 0x0000010B, Data4: tail}
	var s, f *com
	if r, _, _ := coNew.Call(uintptr(unsafe.Pointer(&id)), 0, 1, uintptr(unsafe.Pointer(&face)), uintptr(unsafe.Pointer(&s))); int32(r) < 0 {
		return fmt.Errorf("ярлык не создан: 0x%08x", uint32(r))
	}
	defer s.call(2)
	if err := errors.Join(s.call(20, ptr(exe)), s.call(11, ptr(args)), s.call(9, ptr(filepath.Dir(exe))), s.call(0, uintptr(unsafe.Pointer(&file)), uintptr(unsafe.Pointer(&f)))); err != nil {
		return err
	}
	defer f.call(2)
	return f.call(6, ptr(link), 1)
}

// Start возвращает false: на Windows сторожа запускает сама программа.
func (p Place) Start() bool { return false }

// Stop, см. Start.
func (p Place) Stop() bool { return false }

// Remove убирает автозапуск и ярлыки. Очередь, настройки и видео не трогает.
func (p Place) Remove() error {
	err := p.SetAuto(false)
	for _, l := range p.linkPaths() {
		if e := os.Remove(l); e != nil && !os.IsNotExist(e) {
			err = errors.Join(err, e)
		}
	}
	return err
}
