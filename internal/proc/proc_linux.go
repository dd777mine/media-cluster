// Пакет proc: запуск внешних программ так, чтобы они не мешали и не оставались сиротами.
package proc

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// Bind: на Linux за детьми следит сам Prepare и systemd.
func Bind() {}

// Prepare: дочерняя программа завершится вместе с нами.
func Prepare(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL} }

// Freeze останавливает и продолжает программу, не закрывая её.
func Freeze(p *os.Process, on bool) {
	if on {
		p.Signal(syscall.SIGSTOP)
	} else {
		p.Signal(syscall.SIGCONT)
	}
}

// Child: закроется вместе с нами. Поток, который запустил программу, должен жить дольше неё.
func Child(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL} }

// Tie на Linux не нужен, см. Child.
func Tie(*exec.Cmd) {}

// Replace ставит новую программу на место этой, номер процесса не меняется.
func Replace(exe string, args []string) error {
	return syscall.Exec(exe, append([]string{exe}, args...), os.Environ())
}

// Console нужен только на Windows.
func Console() {}

// Detach: программа продолжит работать после закрытия окна.
func Detach(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// Open открывает файл, папку или адрес привычной программой.
func Open(path string) error { return exec.Command("xdg-open", path).Start() }

// Show открывает папку с файлом.
func Show(path string) error { return Open(filepath.Dir(path)) }

// Awake: сервер на Linux сам не засыпает.
func Awake() {}
