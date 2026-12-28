package tray

import (
	"errors"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"mediacluster/internal/icon"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	notify   = syscall.NewLazyDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	register = user32.NewProc("RegisterClassExW")
	create   = user32.NewProc("CreateWindowExW")
	destroy  = user32.NewProc("DestroyWindow")
	defProc  = user32.NewProc("DefWindowProcW")
	get      = user32.NewProc("GetMessageW")
	dispatch = user32.NewProc("DispatchMessageW")
	post     = user32.NewProc("PostMessageW")
	quit     = user32.NewProc("PostQuitMessage")
	broad    = user32.NewProc("RegisterWindowMessageW")
	newMenu  = user32.NewProc("CreatePopupMenu")
	addMenu  = user32.NewProc("AppendMenuW")
	defItem  = user32.NewProc("SetMenuDefaultItem")
	track    = user32.NewProc("TrackPopupMenu")
	delMenu  = user32.NewProc("DestroyMenu")
	cursor   = user32.NewProc("GetCursorPos")
	front    = user32.NewProc("SetForegroundWindow")
	makeIcon = user32.NewProc("CreateIconFromResourceEx")
	delIcon  = user32.NewProc("DestroyIcon")
	metrics  = user32.NewProc("GetSystemMetrics")
	box      = user32.NewProc("MessageBoxW")
	dpi      = user32.NewProc("SetProcessDpiAwarenessContext")
)

const (
	wmTray  = 0x8001
	wmClose = 0x8002
)

type class struct {
	size, style              uint32
	proc                     uintptr
	extra1, extra2           int32
	inst, icon, cursor, back uintptr
	menu, name               *uint16
	small                    uintptr
}

// data повторяет NOTIFYICONDATAW.
type data struct {
	size           uint32
	wnd            uintptr
	id, flags, msg uint32
	icon           uintptr
	tip            [128]uint16
	state, mask    uint32
	info           [256]uint16
	version        uint32
	title          [64]uint16
	infoFlags      uint32
	guid           [16]byte
	balloon        uintptr
}

type message struct {
	wnd    uintptr
	msg    uint32
	w, l   uintptr
	time   uint32
	pt     [2]int32
	unused uint32
}

// Tray — значок и его меню.
type Tray struct {
	wnd   uintptr
	menu  func() []Item
	open  func()
	mu    sync.Mutex
	d     data
	icons map[icon.State]uintptr
	done  chan struct{}
}

func u16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

func put(to []uint16, s string) {
	u, _ := syscall.UTF16FromString(s)
	n := copy(to[:len(to)-1], u)
	to[n] = 0
}

// New показывает значок. open — по щелчку, menu — по правой кнопке.
func New(tip string, menu func() []Item, open func()) (*Tray, error) {
	t := &Tray{menu: menu, open: open, icons: map[icon.State]uintptr{}, done: make(chan struct{})}
	ready := make(chan error)
	go t.loop(tip, ready)
	return t, <-ready
}

func (t *Tray) loop(tip string, ready chan error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(t.done)
	dpi.Call(^uintptr(3))
	again, _, _ := broad.Call(uintptr(unsafe.Pointer(u16("TaskbarCreated"))))
	name := u16("MediaClusterTray")
	c := class{name: name, proc: syscall.NewCallback(func(h, m, w, l uintptr) uintptr {
		switch {
		case m == wmTray && l&0xffff == 0x0202: // левая кнопка
			go t.open()
		case m == wmTray && l&0xffff == 0x0205:
			t.popup()
		case m == wmClose:
			destroy.Call(h)
		case m == 0x0002:
			quit.Call(0)
		case m == again: // Проводник перезапустился
			t.show(0)
		default:
			r, _, _ := defProc.Call(h, m, w, l)
			return r
		}
		return 0
	})}
	c.size = uint32(unsafe.Sizeof(c))
	register.Call(uintptr(unsafe.Pointer(&c)))
	t.wnd, _, _ = create.Call(0, uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	if t.wnd == 0 {
		ready <- errors.New("значок в трее не создан")
		return
	}
	t.mu.Lock()
	t.d = data{wnd: t.wnd, id: 1, flags: 7, msg: wmTray, icon: t.icon(icon.Offline)}
	t.d.size = uint32(unsafe.Sizeof(t.d))
	put(t.d.tip[:], tip)
	t.mu.Unlock()
	t.show(0)
	ready <- nil
	var m message
	for {
		if r, _, _ := get.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
			return
		}
		dispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (t *Tray) icon(s icon.State) uintptr {
	if t.icons[s] == 0 {
		n, _, _ := metrics.Call(49) // размер маленького значка на этом экране
		b := icon.DIB(int(max(16, n)), s)
		t.icons[s], _, _ = makeIcon.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 1, 0x30000, 0, 0, 0)
	}
	return t.icons[s]
}

func (t *Tray) show(op uintptr) {
	t.mu.Lock()
	defer t.mu.Unlock()
	notify.Call(op, uintptr(unsafe.Pointer(&t.d)))
}

// Set меняет картинку и подсказку.
func (t *Tray) Set(s icon.State, tip string) {
	t.mu.Lock()
	t.d.icon, t.d.flags = t.icon(s), 7
	put(t.d.tip[:], tip)
	t.mu.Unlock()
	t.show(1)
}

// Notify показывает уведомление Windows.
func (t *Tray) Notify(title, text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	d := t.d
	d.flags = 0x10
	d.infoFlags = 0x80 // не показывать, пока человек в игре или на показе
	put(d.title[:], title)
	put(d.info[:], text)
	notify.Call(1, uintptr(unsafe.Pointer(&d)))
}

// Close убирает значок.
func (t *Tray) Close() {
	t.show(2)
	post.Call(t.wnd, wmClose, 0, 0)
	<-t.done
	for _, h := range t.icons {
		delIcon.Call(h)
	}
}

func (t *Tray) popup() {
	l := t.menu()
	m, _, _ := newMenu.Call()
	defer delMenu.Call(m)
	for i, x := range l {
		f := uintptr(0)
		if x.Text == "" {
			f = 0x800
		}
		if x.Off {
			f |= 1
		}
		if x.Check {
			f |= 8
		}
		addMenu.Call(m, f, uintptr(i+1), uintptr(unsafe.Pointer(u16(x.Text))))
		if x.Bold {
			defItem.Call(m, uintptr(i+1), 0)
		}
	}
	var p [2]int32
	cursor.Call(uintptr(unsafe.Pointer(&p)))
	front.Call(t.wnd) // иначе меню не закроется щелчком мимо
	n, _, _ := track.Call(m, 0x100|2, uintptr(p[0]), uintptr(p[1]), 0, t.wnd, 0)
	post.Call(t.wnd, 0, 0, 0)
	if n > 0 && int(n) <= len(l) && l[n-1].Do != nil {
		go l[n-1].Do()
	}
}

// Ask задаёт вопрос «да или нет».
func Ask(title, text string) bool {
	r, _, _ := box.Call(0, uintptr(unsafe.Pointer(u16(text))), uintptr(unsafe.Pointer(u16(title))), 4|0x30|0x40000)
	return r == 6
}

// Alert сообщает об ошибке, когда больше негде.
func Alert(title, text string) {
	box.Call(0, uintptr(unsafe.Pointer(u16(text))), uintptr(unsafe.Pointer(u16(title))), 0x10|0x40000)
}
