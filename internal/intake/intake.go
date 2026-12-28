// Пакет intake: поиск видео, имена результатов и отправка в очередь.
package intake

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"mediacluster/internal/agent"
	"mediacluster/internal/hub"
	"mediacluster/internal/media"
	"mediacluster/internal/queue"
	"mediacluster/internal/wire"
)

var ext = []string{".mp4", ".mov", ".mkv", ".3gp", ".m4v"}

// IsVideo судит по расширению.
func IsVideo(name string) bool { return slices.Contains(ext, strings.ToLower(filepath.Ext(name))) }

// Имена результатов задаются настройками.
var naming atomic.Pointer[[2]string]

// Use применяет настройки: подпапка и приписка к имени.
func Use(dir, suffix string) { naming.Store(&[2]string{dir, suffix}) }

func names() (dir, suffix string) {
	if n := naming.Load(); n != nil {
		return n[0], n[1]
	}
	return "compressed", ".compressed"
}

// Kinds переводит выбор «что делать» в виды задач.
func Kinds(what string) []string {
	switch what {
	case "subs":
		return []string{"subs"}
	case "both":
		return []string{"video", "subs"}
	}
	return []string{"video"}
}

// DefaultParams — настройки сжатия, если их не выбрали.
func DefaultParams() json.RawMessage {
	b, _ := json.Marshal(media.Presets["мой"])
	return b
}

// SubsName — субтитры лежат рядом с видео под тем же именем, так их находят проигрыватели.
func SubsName(p string) string {
	if twin(p) {
		return p + ".srt"
	}
	return strings.TrimSuffix(p, filepath.Ext(p)) + ".srt"
}

// CollectKind — как Collect, но для выбранного вида работы.
func CollectKind(kind string, args []string, excluded func(string) bool) (Found, error) {
	if kind != "subs" {
		return Collect(args, excluded, false)
	}
	f, err := Collect(args, excluded, true)
	if err != nil {
		return f, err
	}
	l := f.Files[:0]
	for _, x := range f.Files {
		out := SubsName(x.Path)
		switch {
		case x.Size < 1024:
			f.skip(x.Path, "пустой файл")
		case time.Since(time.Unix(0, x.MTime)) < 10*time.Second:
			f.skip(x.Path, "ещё записывается")
		default:
			if _, err := os.Stat(out); err == nil {
				f.skip(x.Path, "субтитры уже есть")
				continue
			}
			x.Out = out
			l = append(l, x)
		}
	}
	f.Files = l
	return f, nil
}

// Skipped — файл, который не попал в очередь, и причина.
type Skipped struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

// Found — что нашлось.
type Found struct {
	Files []queue.New `json:"files"`
	Skip  []Skipped   `json:"skip"`
}

func (f *Found) skip(p, why string) { f.Skip = append(f.Skip, Skipped{p, why}) }

// Ready ищет готовый результат, в том числе от старой программы.
func Ready(p string) string {
	dir := outDir(p)
	stem := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	for _, n := range []string{filepath.Base(ResultName(p)), stem + ".compressed.mp4", stem + ".mp4"} {
		if st, err := os.Stat(filepath.Join(dir, n)); err == nil && st.Size() > 0 {
			if n != filepath.Base(ResultName(p)) && twin(p) { // непонятно, от какого из одноимённых файлов
				continue
			}
			return filepath.Join(dir, n)
		}
	}
	return ""
}

func outDir(p string) string {
	dir := filepath.Dir(p)
	if strings.EqualFold(filepath.Base(dir), "to compress") { // раскладка старой программы
		dir = filepath.Dir(dir)
	}
	out, _ := names()
	return filepath.Join(dir, out)
}

// twin: рядом лежит файл с тем же именем и другим расширением.
func twin(p string) bool {
	e := filepath.Ext(p)
	for _, x := range ext {
		if !strings.EqualFold(x, e) {
			if _, err := os.Stat(strings.TrimSuffix(p, e) + x); err == nil {
				return true
			}
		}
	}
	return false
}

// ResultName: compressed/имя.compressed.mp4. У одноимённых a.mp4 и a.mov расширение остаётся в имени.
func ResultName(p string) string {
	name := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	if twin(p) {
		name = filepath.Base(p)
	}
	_, suffix := names()
	return filepath.Join(outDir(p), name+suffix+".mp4")
}

// Walk обходит папку и отдаёт каждое видео. Папки с результатами и исключённые пропускает.
func Walk(ctx context.Context, root string, excluded func(string) bool, f func(p string, st fs.FileInfo, err error)) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			f(p, nil, err)
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			out, _ := names()
			if p != root && (strings.EqualFold(d.Name(), "compressed") || strings.EqualFold(d.Name(), out) || excluded != nil && excluded(p)) {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && IsVideo(p) {
			st, err := d.Info()
			f(p, st, err)
		}
		return nil
	})
}

func compressed(p string) bool {
	stem := strings.ToLower(strings.TrimSuffix(p, filepath.Ext(p)))
	_, suffix := names()
	return strings.HasSuffix(stem, ".compressed") || strings.HasSuffix(stem, strings.ToLower(suffix))
}

// Collect раскрывает папки и объясняет, что не подходит.
func Collect(args []string, excluded func(string) bool, any bool) (Found, error) {
	out := Found{Files: []queue.New{}, Skip: []Skipped{}}
	seen := map[string]bool{}
	take := func(p string, st fs.FileInfo, err error) {
		switch {
		case err != nil:
			out.skip(p, "не читается: "+err.Error())
		case seen[p]:
		case compressed(p) && !any:
			out.skip(p, "уже сжатый файл")
		case st.Size() < 1024 && !any:
			out.skip(p, "пустой файл")
		case time.Since(st.ModTime()) < 10*time.Second && !any:
			out.skip(p, "ещё записывается")
		case Ready(p) != "" && !any:
			out.skip(p, "результат уже есть")
		default:
			out.Files = append(out.Files, queue.New{Path: p, Out: ResultName(p), Size: st.Size(), MTime: st.ModTime().UnixNano()})
		}
		seen[p] = true
	}
	for _, a := range args {
		root, err := filepath.Abs(a)
		if err != nil {
			return out, err
		}
		st, err := os.Stat(root)
		if err != nil {
			return out, fmt.Errorf("%s: нет такого файла или папки", root)
		}
		if st.IsDir() {
			if err := Walk(context.Background(), root, excluded, take); err != nil {
				return out, err
			}
		} else if any || IsVideo(root) {
			take(root, st, nil)
		} else {
			out.skip(root, "не видео")
		}
	}
	return out, nil
}

// Submit разрешает программе эти папки и ставит файлы в очередь.
func Submit(ctx context.Context, c *wire.Client, dir, kind string, params json.RawMessage, start bool, args []string, f Found) (int, []Skipped, error) {
	skip := f.Skip
	for _, a := range args {
		root, err := filepath.Abs(a)
		if err != nil {
			return 0, skip, err
		}
		if st, err := os.Stat(root); err == nil && !st.IsDir() {
			root = filepath.Dir(root)
		}
		if strings.EqualFold(filepath.Base(root), "to compress") {
			root = filepath.Dir(root)
		}
		if err := agent.Allow(dir, root); err != nil {
			return 0, skip, err
		}
	}
	added := 0
	for l := f.Files; len(l) > 0; {
		n := min(len(l), 1000)
		for i := range l[:n] {
			l[i].Kind, l[i].Params = kind, params
		}
		var r []queue.Added
		if err := c.Call(ctx, "/api/add", hub.AddReq{Start: start, Files: l[:n]}, &r); err != nil {
			return added, skip, err
		}
		for i, a := range r {
			if a.Skip != "" {
				skip = append(skip, Skipped{l[i].Path, a.Skip})
			} else {
				added++
			}
		}
		l = l[n:]
	}
	return added, skip, nil
}
