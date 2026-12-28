//go:build !windows

package fsx

import (
	"errors"
	"os"
	"syscall"
)

// renameNew переименовывает и отказывается, если имя занято.
func renameNew(from, to string) error {
	err := os.Link(from, to)
	if err == nil {
		return os.Remove(from)
	}
	if errors.Is(err, os.ErrExist) {
		return err
	}
	// Диск без жёстких ссылок (exFAT, часть сетевых).
	if _, e := os.Lstat(to); e == nil {
		return os.ErrExist
	}
	return os.Rename(from, to)
}

// Free — свободное место на диске с этой папкой.
func Free(dir string) (int64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(dir, &s); err != nil {
		return 0, err
	}
	return int64(s.Bavail) * int64(s.Bsize), nil
}

// Lock не даёт запустить вторую копию с той же папкой состояния.
func Lock(name string) (release func(), err error) {
	f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}
