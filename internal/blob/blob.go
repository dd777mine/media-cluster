// Пакет blob: файлы в пути. Приём с докачкой, сверка целого файла по sha256.
package blob

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"mediacluster/internal/fsx"
)

var (
	ErrOffset = errors.New("кусок не с того места")
	ErrSum    = errors.New("файл повредился в пути, нужна повторная отправка")
	ErrSpace  = errors.New("на hub мало места")
	ErrAbsent = errors.New("файла нет на hub")
	errName   = errors.New("неверное имя файла")
)

var nameRe = regexp.MustCompile(`^((src|out)-[0-9a-f]{16}-[0-9]{1,20}|rel-[0-9a-f]{64})$`)

// Store — папка с файлами в пути.
type Store struct {
	dir     string
	reserve int64 // столько места не занимаем никогда
	mu      sync.Mutex
	open    map[string]*part
}

type part struct {
	mu sync.Mutex
	h  hash.Hash
	n  int64 // сколько байт учтено в h
}

func Open(dir string, reserve int64) (*Store, error) {
	return &Store{dir: dir, reserve: reserve, open: map[string]*part{}}, os.MkdirAll(dir, 0o700)
}

func (s *Store) path(name string) string { return filepath.Join(s.dir, name) }

func (s *Store) part(name string) *part {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.open[name]
	if p == nil {
		p = &part{h: sha256.New()}
		s.open[name] = p
	}
	return p
}

func size(name string) int64 {
	if st, err := os.Stat(name); err == nil {
		return st.Size()
	}
	return -1
}

// Offset — сколько байт уже принято. done — файл принят целиком.
func (s *Store) Offset(name string) (n int64, done bool) {
	if n = size(s.path(name)); n >= 0 {
		return n, true
	}
	return max(0, size(s.path(name)+".part")), false
}

// Write дописывает кусок и возвращает новую длину.
func (s *Store) Write(name string, off int64, data []byte) (int64, error) {
	if !nameRe.MatchString(name) {
		return 0, errName
	}
	p := s.part(name)
	p.mu.Lock()
	defer p.mu.Unlock()
	have, done := s.Offset(name)
	if done || have != off {
		return have, ErrOffset
	}
	if free, err := fsx.Free(s.dir); err == nil && free-int64(len(data)) < s.reserve {
		return have, ErrSpace
	}
	f, err := os.OpenFile(s.path(name)+".part", os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return have, err
	}
	defer f.Close()
	if _, err = f.WriteAt(data, off); err != nil {
		f.Truncate(off)
		return off, err
	}
	if p.n == off { // хеш считаем на лету, если не было перезапуска
		p.h.Write(data)
		p.n += int64(len(data))
	}
	return off + int64(len(data)), nil
}

// Finish сверяет файл целиком и открывает его для чтения. Повтор безопасен.
func (s *Store) Finish(ctx context.Context, name string, want int64, sha string) error {
	if !nameRe.MatchString(name) {
		return errName
	}
	p := s.part(name)
	p.mu.Lock()
	defer p.mu.Unlock()
	n, done := s.Offset(name)
	if n < want && !done {
		return ErrOffset
	}
	src := s.path(name)
	if !done {
		src += ".part"
	}
	got := hex.EncodeToString(p.h.Sum(nil))
	if p.n != n {
		var err error
		if got, _, err = fsx.HashFile(ctx, src); err != nil {
			return err
		}
	}
	if n != want || got != sha {
		os.Remove(src)
		p.h, p.n = sha256.New(), 0
		return ErrSum
	}
	if done {
		return nil
	}
	if err := fsx.Sync(src); err != nil {
		return err
	}
	return os.Rename(src, s.path(name))
}

// ReadAt читает кусок принятого файла. Пустой ответ — конец.
func (s *Store) ReadAt(name string, off int64, max int) ([]byte, error) {
	if !nameRe.MatchString(name) || off < 0 {
		return nil, errName
	}
	f, err := os.Open(s.path(name))
	if os.IsNotExist(err) {
		return nil, ErrAbsent
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b := make([]byte, max)
	n, err := f.ReadAt(b, off)
	if err == io.EOF {
		err = nil
	}
	return b[:n], err
}

// Clean удаляет файлы, которые больше не нужны ни одной задаче.
func (s *Store) Clean(needed func(kind, id, ver string) bool) {
	es, _ := os.ReadDir(s.dir)
	for _, e := range es {
		name := strings.TrimSuffix(e.Name(), ".part")
		if !nameRe.MatchString(name) {
			continue
		}
		f := strings.Split(name, "-")
		if needed(f[0], f[1], f[2]) {
			continue
		}
		p := s.part(name)
		p.mu.Lock()
		err := os.Remove(s.path(e.Name()))
		p.mu.Unlock()
		if err == nil {
			s.mu.Lock()
			delete(s.open, name)
			s.mu.Unlock()
		}
	}
}
