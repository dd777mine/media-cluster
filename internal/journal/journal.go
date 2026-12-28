// Пакет journal хранит состояние hub без базы данных: снимок и журнал с дозаписью.
//
// Одна запись журнала — одна строка «crc32 json» и одна неделимая операция.
// Оборванный хвост (выключили питание) отбрасывается. Порча в середине — ошибка:
// молча терять подтверждённые записи нельзя.
package journal

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Change — новое состояние одной сущности. Data == nil означает удаление.
type Change struct {
	Kind string          `json:"k"`
	ID   string          `json:"i"`
	Data json.RawMessage `json:"d,omitempty"`
}

// Put готовит запись о новом состоянии сущности.
func Put(kind, id string, v any) (Change, error) {
	b, err := json.Marshal(v)
	return Change{kind, id, b}, err
}

// Del готовит запись об удалении.
func Del(kind, id string) Change { return Change{Kind: kind, ID: id} }

// ErrBroken — журнал больше не принимает записи: диск вернул ошибку.
var ErrBroken = errors.New("журнал состояния недоступен для записи")

const footer = "end"

// Journal — открытый журнал одного поколения.
type Journal struct {
	mu     sync.Mutex
	dir    string
	gen    int
	f      *os.File
	size   int64 // длина до последней удачной записи
	broken bool
}

func (j *Journal) name(kind string, gen int) string {
	return filepath.Join(j.dir, fmt.Sprintf("%s-%06d.jsonl", kind, gen))
}

// Open читает состояние и передаёт каждую запись в apply по порядку.
func Open(dir string, apply func(Change) error) (*Journal, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	j := &Journal{dir: dir}
	gens, err := generations(dir)
	if err != nil {
		return nil, err
	}
	// Берём самый новый целый снимок. Недописанный остаётся с именем .tmp и сюда не попадает.
	if n := len(gens); n > 0 {
		j.gen = gens[n-1]
		if err := readSnapshot(j.name("snap", j.gen), apply); err != nil {
			return nil, fmt.Errorf("снимок %d повреждён: %w (предыдущее поколение лежит рядом)", j.gen, err)
		}
	}
	f, err := os.OpenFile(j.name("log", j.gen), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	good, err := replay(f, apply)
	if err == nil {
		err = f.Truncate(good)
	}
	if err == nil {
		_, err = f.Seek(good, io.SeekStart)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	j.f, j.size = f, good
	return j, nil
}

func generations(dir string) ([]int, error) {
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var gens []int
	for _, e := range es {
		s, ok := strings.CutPrefix(e.Name(), "snap-")
		if s, ok2 := strings.CutSuffix(s, ".jsonl"); ok && ok2 {
			if n, err := strconv.Atoi(s); err == nil {
				gens = append(gens, n)
			}
		}
	}
	sort.Ints(gens)
	return gens, nil
}

func encode(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, "%08x %s\n", crc32.ChecksumIEEE(b), b), nil
}

func decode(line []byte, v any) error {
	line = bytes.TrimSuffix(line, []byte("\n"))
	if len(line) < 10 || line[8] != ' ' {
		return errors.New("неверный формат строки")
	}
	sum, err := strconv.ParseUint(string(line[:8]), 16, 32)
	if err != nil || uint32(sum) != crc32.ChecksumIEEE(line[9:]) {
		return errors.New("не сошлась контрольная сумма")
	}
	return json.Unmarshal(line[9:], v)
}

// replay возвращает длину целой части журнала.
func replay(f *os.File, apply func(Change) error) (int64, error) {
	r := bufio.NewReaderSize(f, 1<<20)
	var good int64
	for {
		line, err := r.ReadBytes('\n')
		if err == io.EOF {
			return good, nil // пустой остаток или строка без конца: запись не была подтверждена
		}
		if err != nil {
			return good, err
		}
		var cs []Change
		if derr := decode(line, &cs); derr != nil {
			if _, perr := r.Peek(1); perr == io.EOF {
				return good, nil // испорчена только последняя строка
			}
			return good, fmt.Errorf("журнал повреждён на байте %d: %w", good, derr)
		}
		for _, c := range cs {
			if err := apply(c); err != nil {
				return good, err
			}
		}
		good += int64(len(line))
	}
}

func readSnapshot(name string, apply func(Change) error) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	n := 0
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return errors.New("нет завершающей записи")
		}
		var c Change
		if err := decode(line, &c); err != nil {
			return err
		}
		if c.Kind == footer {
			if c.ID != strconv.Itoa(n) {
				return fmt.Errorf("записей %d, ожидалось %s", n, c.ID)
			}
			return nil
		}
		if err := apply(c); err != nil {
			return err
		}
		n++
	}
}

// Commit записывает изменения одной неделимой операцией и ждёт, пока диск их сохранит.
// После ошибки состояние в памяти менять нельзя.
func (j *Journal) Commit(cs ...Change) error {
	if len(cs) == 0 {
		return nil
	}
	line, err := encode(cs)
	if err != nil {
		return err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.broken {
		return ErrBroken
	}
	if _, err = j.f.Write(line); err == nil {
		err = j.f.Sync()
	}
	if err != nil {
		// Откатываем недописанное. Не вышло — дальше писать опасно.
		if j.f.Truncate(j.size) != nil {
			j.broken = true
		} else if _, e := j.f.Seek(j.size, io.SeekStart); e != nil {
			j.broken = true
		}
		return fmt.Errorf("запись состояния: %w", err)
	}
	j.size += int64(len(line))
	return nil
}

// Size — длина журнала с последнего снимка.
func (j *Journal) Size() int64 {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.size
}

// Compact пишет новый снимок и начинает чистый журнал. Предыдущее поколение
// остаётся запасным, более старые удаляются. Вызывающий держит состояние неизменным.
func (j *Journal) Compact(all func(yield func(Change) error) error) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.broken {
		return ErrBroken
	}
	next := j.gen + 1
	tmp := j.name("snap", next) + ".tmp"
	if err := writeSnapshot(tmp, all); err != nil {
		os.Remove(tmp)
		return err
	}
	// Журнал нового поколения готовим до снимка: появление снимка — точка переключения.
	nf, err := os.OpenFile(j.name("log", next), os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, j.name("snap", next)); err != nil {
		nf.Close()
		os.Remove(tmp)
		return err
	}
	syncDir(j.dir)
	j.f.Close()
	old := j.gen
	j.f, j.gen, j.size = nf, next, 0
	for g := old - 1; g >= 0; g-- {
		e1 := os.Remove(j.name("snap", g))
		e2 := os.Remove(j.name("log", g))
		if e1 != nil && e2 != nil {
			break
		}
	}
	return nil
}

func writeSnapshot(name string, all func(func(Change) error) error) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriterSize(f, 1<<20)
	n := 0
	put := func(c Change) error {
		b, err := encode(c)
		if err == nil {
			_, err = w.Write(b)
		}
		n++
		return err
	}
	if err := all(put); err != nil {
		return err
	}
	if err := put(Change{Kind: footer, ID: strconv.Itoa(n)}); err != nil {
		return err
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return f.Sync()
}

// syncDir закрепляет переименование в каталоге. На Windows каталоги так не
// синхронизируются, ошибка там ожидаема и ни на что не влияет.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}

// Close закрывает журнал.
func (j *Journal) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.broken = true
	return j.f.Close()
}
