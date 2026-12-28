// Пакет proc: запуск внешних программ так, чтобы они не мешали и не оставались сиротами.
package proc

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"
)

var (
	kernel32   = syscall.NewLazyDLL("kernel32.dll")
	createJob  = kernel32.NewProc("CreateJobObjectW")
	setJob     = kernel32.NewProc("SetInformationJobObject")
	assignJob  = kernel32.NewProc("AssignProcessToJobObject")
	suspend    = syscall.NewLazyDLL("ntdll.dll").NewProc("NtSuspendProcess")
	resume     = syscall.NewLazyDLL("ntdll.dll").NewProc("NtResumeProcess")
	shellExec  = syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")
	attach     = kernel32.NewProc("AttachConsole")
	execState  = kernel32.NewProc("SetThreadExecutionState")
	noWindow   = uint32(0x08000000)
	belowUsual = uint32(0x00004000)
)

type jobLimits struct {
	procTime, jobTime  int64
	flags              uint32
	minWS, maxWS       uintptr
	active             uint32
	affinity           uintptr
	priority, schedule uint32
	io                 [6]uint64
	mem                [4]uintptr
}

// Bind: если эту программу убьют, Windows закроет и всё, что она запустила.
func Bind() {
	self, _ := syscall.GetCurrentProcess()
	assignJob.Call(group(), uintptr(self))
}

// group — задание Windows, которое закрывается вместе с этой программой. Номер намеренно не закрываем.
var group = sync.OnceValue(func() uintptr {
	h, _, _ := createJob.Call(0, 0)
	l := jobLimits{flags: 0x2000} // KILL_ON_JOB_CLOSE
	setJob.Call(h, 9, uintptr(unsafe.Pointer(&l)), unsafe.Sizeof(l))
	return h
})

// Child: без чёрного окна, с обычным приоритетом.
func Child(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: noWindow}
}

// Tie: дочерняя программа закроется, даже если эту убьют.
func Tie(c *exec.Cmd) {
	h, err := syscall.OpenProcess(0x0101, false, uint32(c.Process.Pid)) // PROCESS_SET_QUOTA | PROCESS_TERMINATE
	if err == nil {
		assignJob.Call(group(), uintptr(h))
		syscall.CloseHandle(h)
	}
}

// Replace есть только на Linux: там новая программа встаёт на место старой.
func Replace(string, []string) error { return errors.ErrUnsupported }

// Console подключает вывод к окну команд, из которого запустили программу.
func Console() {
	if h, _ := syscall.GetStdHandle(syscall.STD_OUTPUT_HANDLE); h != 0 && h != syscall.InvalidHandle {
		return // вывод уже направлен в файл или другую программу
	}
	if r, _, _ := attach.Call(^uintptr(0)); r == 0 {
		return
	}
	if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		os.Stdout, os.Stderr = f, f
	}
}

// Prepare: без чёрного окна и с пониженным приоритетом.
func Prepare(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: noWindow | belowUsual}
}

// Freeze останавливает и продолжает программу, не закрывая её.
func Freeze(p *os.Process, on bool) {
	h, err := syscall.OpenProcess(0x0800, false, uint32(p.Pid)) // PROCESS_SUSPEND_RESUME
	if err != nil {
		return
	}
	defer syscall.CloseHandle(h)
	if on {
		suspend.Call(uintptr(h))
	} else {
		resume.Call(uintptr(h))
	}
}

// Detach: программа продолжит работать после закрытия окна.
func Detach(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: noWindow | 0x00000200}
}

// Open открывает файл или папку привычной программой.
func Open(path string) error { return shell(path, "") }

// Show показывает файл в Проводнике.
func Show(path string) error { return shell("explorer.exe", `/select,"`+path+`"`) }

func shell(file, args string) error {
	op, _ := syscall.UTF16PtrFromString("open")
	f, err := syscall.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	a, err := syscall.UTF16PtrFromString(args)
	if err != nil {
		return err
	}
	if r, _, _ := shellExec.Call(0, uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(f)), uintptr(unsafe.Pointer(a)), 0, 1); r <= 32 {
		return errors.New("Windows не смогла это открыть")
	}
	return nil
}

// Awake откладывает сон ПК. Вызывать раз в полминуты, пока идёт работа.
func Awake() { execState.Call(1) }
