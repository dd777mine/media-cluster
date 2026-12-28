// Пакет fsx: действия с файлами, где ошибка стоит дорого.
package fsx

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ErrTaken — на месте результата лежит чужой файл. Перезаписывать нельзя.
var ErrTaken = errors.New("на месте результата уже лежит другой файл")

// HashFile считает sha256 и размер файла.
func HashFile(ctx context.Context, name string) (string, int64, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 1<<20)
	var n int64
	for {
		if err := ctx.Err(); err != nil {
			return "", n, err
		}
		k, err := f.Read(buf)
		h.Write(buf[:k])
		n += int64(k)
		if err == io.EOF {
			return hex.EncodeToString(h.Sum(nil)), n, nil
		}
		if err != nil {
			return "", n, err
		}
	}
}

// Sync дожидается, пока содержимое файла окажется на диске.
func Sync(name string) error {
	f, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// Place переносит готовый part на место out. Чужой файл не трогает никогда,
// заменить можно только собственный прежний результат с хешем prev.
// Повторный вызов после сбоя безопасен.
func Place(ctx context.Context, part, out, sha, prev string) error {
	if st, err := os.Lstat(out); err == nil {
		if !st.Mode().IsRegular() {
			return ErrTaken
		}
		have, _, err := HashFile(ctx, out)
		if err != nil {
			return err
		}
		if have == sha {
			os.Remove(part)
			return nil
		}
		if prev == "" || have != prev {
			return ErrTaken
		}
		if err := Sync(part); err != nil {
			return err
		}
		return os.Rename(part, out)
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := Sync(part); err != nil {
		return err
	}
	err := renameNew(part, out)
	if errors.Is(err, os.ErrExist) {
		return ErrTaken
	}
	return err
}

// Inside проверяет, что путь лежит в одной из разрешённых папок. Ссылки раскрываются.
func Inside(path string, roots []string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	real := resolve(filepath.Clean(path))
	for _, r := range roots {
		rel, err := filepath.Rel(resolve(filepath.Clean(r)), real)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// resolve раскрывает ссылки у существующей части пути.
func resolve(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	dir := filepath.Dir(p)
	if dir == p {
		return p
	}
	return filepath.Join(resolve(dir), filepath.Base(p))
}

// WriteFile атомарно записывает маленький файл.
func WriteFile(name string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(name), ".tmp-*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), name)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
