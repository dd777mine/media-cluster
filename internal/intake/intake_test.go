package intake

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestЧтоПопадётВОчередь(t *testing.T) {
	root := t.TempDir()
	put := func(name string, size int, age time.Duration) {
		p := filepath.Join(root, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, make([]byte, size), 0o644)
		at := time.Now().Add(-age)
		os.Chtimes(p, at, at)
	}
	h := time.Hour
	put("a/новое.MP4", 5000, h)
	put("a/пустое.mp4", 10, h)
	put("a/пишется.mkv", 5000, 0)
	put("a/готово.mp4", 5000, h)
	put("a/compressed/готово.compressed.mp4", 5000, h)
	put("a/старое.mov", 5000, h)
	put("a/compressed/старое.mp4", 5000, h)
	put("a/x.compressed.mp4", 5000, h)
	put("пара/к.mp4", 5000, h)
	put("пара/к.mov", 5000, h)
	put("пара/compressed/к.compressed.mp4", 5000, h) // от какого из двух, неизвестно
	put("Съёмка/to compress/клип.mp4", 5000, h)
	put("нельзя/личное.mp4", 5000, h)
	f, err := Collect([]string{root}, func(d string) bool { return filepath.Base(d) == "нельзя" }, false)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, x := range f.Files {
		a, _ := filepath.Rel(root, x.Path)
		b, _ := filepath.Rel(root, x.Out)
		got[filepath.ToSlash(a)] = filepath.ToSlash(b)
	}
	want := map[string]string{
		"a/новое.MP4":                 "a/compressed/новое.compressed.mp4",
		"пара/к.mp4":                  "пара/compressed/к.mp4.compressed.mp4",
		"пара/к.mov":                  "пара/compressed/к.mov.compressed.mp4",
		"Съёмка/to compress/клип.mp4": "Съёмка/compressed/клип.compressed.mp4",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s → %q вместо %q", k, got[k], v)
		}
	}
	if len(got) != len(want) || len(f.Skip) != 5 {
		t.Error(got, f.Skip)
	}
}
