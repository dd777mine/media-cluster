//go:build !windows

// Пакет window: на Linux интерфейс открывается в браузере, своего окна нет.
package window

import "errors"

type Options struct {
	Title, URL, HTML, DataDir string
	Width, Height             int
	Message                   func(text string, paths []string) any
}

var ErrNoRuntime = errors.New("на этой системе интерфейс открывается в браузере")

func Run(Options) error { return ErrNoRuntime }

func Pick(bool) ([]string, error) {
	return nil, errors.New("введи путь к папке в поле")
}
