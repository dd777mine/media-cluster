// Пакет window: окно программы на системном WebView2, без сторонних библиотек.
package window

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")

	pRegisterClass    = user32.NewProc("RegisterClassExW")
	pCreateWindow     = user32.NewProc("CreateWindowExW")
	pDefWindowProc    = user32.NewProc("DefWindowProcW")
	pGetMessage       = user32.NewProc("GetMessageW")
	pTranslateMessage = user32.NewProc("TranslateMessage")
	pDispatchMessage  = user32.NewProc("DispatchMessageW")
	pPostQuit         = user32.NewProc("PostQuitMessage")
	pDestroyWindow    = user32.NewProc("DestroyWindow")
	pGetClientRect    = user32.NewProc("GetClientRect")
	pLoadCursor       = user32.NewProc("LoadCursorW")
	pSetDpiContext    = user32.NewProc("SetProcessDpiAwarenessContext")
	pSetWindowPos     = user32.NewProc("SetWindowPos")
	pCoInitialize     = ole32.NewProc("CoInitializeEx")
	pCoTaskMemFree    = ole32.NewProc("CoTaskMemFree")
	pRegGetValue      = advapi32.NewProc("RegGetValueW")
	pLstrlen          = kernel32.NewProc("lstrlenW")
)

// Options — что показать и что делать с перетащенными файлами.
type Options struct {
	Title   string
	URL     string // адрес страницы, пусто — показать HTML
	HTML    string
	DataDir string // где WebView2 хранит свои файлы
	Width   int
	Height  int
	// Message вызывается из страницы: текст и настоящие пути перетащенных файлов.
	// Возвращённое значение уходит обратно странице.
	Message func(text string, paths []string) any
}

type rect struct{ l, t, r, b int32 }

type wndClass struct {
	size, style              uint32
	proc                     uintptr
	extra1, extra2           int32
	inst, icon, cursor, back uintptr
	menu, name               *uint16
	small                    uintptr
}

type msg struct {
	hwnd, message, w, l uintptr
	time                uint32
	x, y                int32
	_                   uint32
}

// com — любой чужой COM-объект: первое поле указывает на таблицу функций.
type com struct{ vt *[64]uintptr }

func (c *com) call(i int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(c.vt[i], append([]uintptr{uintptr(unsafe.Pointer(c))}, args...)...)
	if int32(r) < 0 {
		return fmt.Errorf("WebView2: ошибка 0x%08x", uint32(r))
	}
	return nil
}

func (c *com) release() { c.call(2) }

func (c *com) as(g *syscall.GUID) (*com, error) {
	var out *com
	err := c.call(0, uintptr(unsafe.Pointer(g)), uintptr(unsafe.Pointer(&out)))
	return out, err
}

// str читает строку, которую вернул метод i, и освобождает её.
func (c *com) str(i int) (string, error) {
	var p *uint16
	if err := c.call(i, uintptr(unsafe.Pointer(&p))); err != nil || p == nil {
		return "", err
	}
	defer pCoTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	n, _, _ := pLstrlen.Call(uintptr(unsafe.Pointer(p)))
	return syscall.UTF16ToString(unsafe.Slice(p, n)), nil
}

// handler — наш COM-объект с одним методом Invoke.
type handler struct {
	vt     *[4]uintptr
	invoke func(a, b *com) error
}

const (
	sOK   = 0
	eFail = 0x80004005
)

var handlerVT = [4]uintptr{
	syscall.NewCallback(func(this *handler, id, out uintptr) uintptr {
		*(**handler)(*(*unsafe.Pointer)(unsafe.Pointer(&out))) = this
		return sOK
	}),
	// Объекты живут столько же, сколько окно, поэтому счётчик ссылок не нужен.
	syscall.NewCallback(func(*handler) uintptr { return 1 }),
	syscall.NewCallback(func(*handler) uintptr { return 1 }),
	syscall.NewCallback(func(this *handler, a, b *com) uintptr {
		if err := this.invoke(a, b); err != nil {
			return eFail
		}
		return sOK
	}),
}

var (
	iidArgs2 = syscall.GUID{Data1: 0x06fc7ab7, Data2: 0xc90c, Data3: 0x4297, Data4: [8]byte{0x93, 0x89, 0x33, 0xca, 0x01, 0xcf, 0x6d, 0x5e}}
	iidFile  = syscall.GUID{Data1: 0xf2c19559, Data2: 0x6bc1, Data3: 0x4583, Data4: [8]byte{0xa7, 0x57, 0x90, 0x02, 0x1b, 0xe9, 0xaf, 0xec}}
)

// ErrNoRuntime — на ПК нет WebView2, интерфейс надо открыть в браузере.
var ErrNoRuntime = errors.New("на этом ПК нет WebView2")

func u16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

// runtimeDLL ищет установленный WebView2 в реестре.
func runtimeDLL() (string, error) {
	const key = `Microsoft\EdgeUpdate\ClientState\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	arch := map[string]string{"amd64": "x64", "arm64": "arm64", "386": "x86"}[runtime.GOARCH]
	for _, k := range []struct {
		root uintptr
		path string
	}{{0x80000002, `SOFTWARE\WOW6432Node\` + key}, {0x80000002, `SOFTWARE\` + key}, {0x80000001, `SOFTWARE\` + key}} {
		var buf [1024]uint16
		n := uint32(len(buf) * 2)
		r, _, _ := pRegGetValue.Call(k.root, uintptr(unsafe.Pointer(u16(k.path))), uintptr(unsafe.Pointer(u16("EBWebView"))), 2, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
		if r != 0 {
			continue
		}
		dll := filepath.Join(syscall.UTF16ToString(buf[:]), "EBWebView", arch, "EmbeddedBrowserWebView.dll")
		if _, err := os.Stat(dll); err == nil {
			return dll, nil
		}
	}
	return "", ErrNoRuntime
}

// Run показывает окно и возвращается, когда его закрыли.
func Run(o Options) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dll, err := runtimeDLL()
	if err != nil {
		return err
	}
	create := syscall.NewLazyDLL(dll).NewProc("CreateWebViewEnvironmentWithOptionsInternal")
	if err := create.Find(); err != nil {
		return ErrNoRuntime
	}
	if err := os.MkdirAll(o.DataDir, 0o700); err != nil {
		return err
	}
	pSetDpiContext.Call(^uintptr(3)) // чёткий текст на любом мониторе
	pCoInitialize.Call(0, 2)

	var hwnd uintptr
	var ctl, view *com
	var fail error
	quit := func(err error) error {
		fail = err
		pDestroyWindow.Call(hwnd)
		return err
	}
	resize := func() {
		if ctl != nil {
			var r rect
			pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
			if runtime.GOARCH == "arm64" {
				ctl.call(6, *(*uintptr)(unsafe.Pointer(&r)), *(*uintptr)(unsafe.Add(unsafe.Pointer(&r), 8)))
			} else {
				ctl.call(6, uintptr(unsafe.Pointer(&r)))
			}
		}
	}
	proc := syscall.NewCallback(func(h, m, w, l uintptr) uintptr {
		switch m {
		case 0x0005: // WM_SIZE
			resize()
		case 0x0003: // WM_MOVE
			if ctl != nil {
				ctl.call(23)
			}
		case 0x0007: // WM_SETFOCUS
			if ctl != nil {
				ctl.call(12, 0)
			}
		case 0x02E0: // WM_DPICHANGED: система подсказывает новый размер
			r := (*rect)(*(*unsafe.Pointer)(unsafe.Pointer(&l)))
			pSetWindowPos.Call(h, 0, uintptr(r.l), uintptr(r.t), uintptr(r.r-r.l), uintptr(r.b-r.t), 0x14)
			return 0
		case 0x0002: // WM_DESTROY
			if ctl != nil {
				ctl.call(24)
			}
			pPostQuit.Call(0)
			return 0
		}
		r, _, _ := pDefWindowProc.Call(h, m, w, l)
		return r
	})
	cur, _, _ := pLoadCursor.Call(0, 32512)
	class := u16("MediaClusterWindow")
	wc := wndClass{proc: proc, cursor: cur, back: 6, name: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	pRegisterClass.Call(uintptr(unsafe.Pointer(&wc)))
	const useDefault = 0x80000000
	hwnd, _, err = pCreateWindow.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(u16(o.Title))), 0x10CF0000,
		useDefault, useDefault, uintptr(o.Width), uintptr(o.Height), 0, 0, 0, 0)
	if hwnd == 0 {
		return fmt.Errorf("окно не создано: %w", err)
	}

	onMessage := &handler{&handlerVT, func(_, args *com) error {
		text, paths, err := readMessage(args)
		if err != nil {
			return err
		}
		if o.Message == nil {
			return nil
		}
		b, err := json.Marshal(o.Message(text, paths))
		if err != nil {
			return err
		}
		return view.call(32, uintptr(unsafe.Pointer(u16(string(b)))))
	}}
	onController := &handler{&handlerVT, func(code, c *com) error {
		if c == nil {
			return quit(fmt.Errorf("WebView2 не запустился: 0x%08x", uint32(uintptr(unsafe.Pointer(code)))))
		}
		c.call(1) // оставляем себе
		ctl = c
		if err := c.call(25, uintptr(unsafe.Pointer(&view))); err != nil {
			return quit(err)
		}
		resize()
		var token int64
		if err := view.call(34, uintptr(unsafe.Pointer(onMessage)), uintptr(unsafe.Pointer(&token))); err != nil {
			return quit(err)
		}
		method, what := 5, o.URL
		if what == "" {
			method, what = 6, o.HTML
		}
		if err := view.call(method, uintptr(unsafe.Pointer(u16(what)))); err != nil {
			return quit(err)
		}
		return nil
	}}
	onEnv := &handler{&handlerVT, func(code, env *com) error {
		if env == nil {
			return quit(fmt.Errorf("WebView2 не запустился: 0x%08x", uint32(uintptr(unsafe.Pointer(code)))))
		}
		if err := env.call(3, hwnd, uintptr(unsafe.Pointer(onController))); err != nil {
			return quit(err)
		}
		return nil
	}}
	// WebView2 держит эти объекты по адресу, который сборщик мусора Go не видит.
	var pin runtime.Pinner
	defer pin.Unpin()
	for _, h := range []*handler{onMessage, onController, onEnv} {
		pin.Pin(h)
	}
	if r, _, _ := create.Call(1, 0, uintptr(unsafe.Pointer(u16(o.DataDir))), 0, uintptr(unsafe.Pointer(onEnv))); int32(r) < 0 {
		return fmt.Errorf("WebView2 не запустился: 0x%08x", uint32(r))
	}
	var m msg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return fail
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

var (
	clsidOpen = syscall.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE, Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidOpen   = syscall.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768, Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	pCoCreate = ole32.NewProc("CoCreateInstance")
	pCoUninit = ole32.NewProc("CoUninitialize")
	pFront    = user32.NewProc("GetForegroundWindow")
)

// Pick показывает системный выбор файлов или папок. Пустой ответ — человек передумал.
func Pick(folders bool) ([]string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pCoInitialize.Call(0, 2)
	defer pCoUninit.Call()
	var d *com
	if r, _, _ := pCoCreate.Call(uintptr(unsafe.Pointer(&clsidOpen)), 0, 1, uintptr(unsafe.Pointer(&iidOpen)), uintptr(unsafe.Pointer(&d))); int32(r) < 0 || d == nil {
		return nil, fmt.Errorf("не открылось окно выбора: 0x%08x", uint32(r))
	}
	defer d.release()
	flags := uintptr(0x200 | 0x40 | 0x800) // несколько, только настоящие файлы, должны существовать
	title := "Видео для сжатия"
	if folders {
		flags |= 0x20
		title = "Папки с видео"
	} else {
		type spec struct{ name, mask *uint16 }
		s := []spec{{u16("Видео"), u16("*.mp4;*.mov;*.mkv;*.3gp;*.m4v")}, {u16("Все файлы"), u16("*.*")}}
		d.call(4, uintptr(len(s)), uintptr(unsafe.Pointer(&s[0])))
	}
	d.call(9, flags)
	d.call(17, uintptr(unsafe.Pointer(u16(title))))
	owner, _, _ := pFront.Call()
	if d.call(3, owner) != nil {
		return nil, nil
	}
	var list *com
	if err := d.call(27, uintptr(unsafe.Pointer(&list))); err != nil {
		return nil, err
	}
	defer list.release()
	var n uint32
	if err := list.call(7, uintptr(unsafe.Pointer(&n))); err != nil {
		return nil, err
	}
	var out []string
	for i := range n {
		var it *com
		if list.call(8, uintptr(i), uintptr(unsafe.Pointer(&it))) != nil || it == nil {
			continue
		}
		if p, err := it.shellPath(); err == nil && p != "" {
			out = append(out, p)
		}
		it.release()
	}
	return out, nil
}

func (c *com) shellPath() (string, error) {
	var p *uint16
	if err := c.call(5, 0x80058000, uintptr(unsafe.Pointer(&p))); err != nil || p == nil {
		return "", err
	}
	defer pCoTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	n, _, _ := pLstrlen.Call(uintptr(unsafe.Pointer(p)))
	return syscall.UTF16ToString(unsafe.Slice(p, n)), nil
}

func readMessage(args *com) (string, []string, error) {
	text, err := args.str(5)
	if err != nil {
		return "", nil, err
	}
	a2, err := args.as(&iidArgs2)
	if err != nil { // старый WebView2 без передачи файлов
		return text, nil, nil
	}
	defer a2.release()
	var list *com
	if err := a2.call(6, uintptr(unsafe.Pointer(&list))); err != nil || list == nil {
		return text, nil, err
	}
	defer list.release()
	var n uint32
	if err := list.call(3, uintptr(unsafe.Pointer(&n))); err != nil {
		return text, nil, err
	}
	var paths []string
	for i := range n {
		var item *com
		if err := list.call(4, uintptr(i), uintptr(unsafe.Pointer(&item))); err != nil || item == nil {
			continue
		}
		if f, err := item.as(&iidFile); err == nil {
			if p, err := f.str(3); err == nil && p != "" {
				paths = append(paths, p)
			}
			f.release()
		}
		item.release()
	}
	return text, paths, nil
}
