// mc-release собирает, подписывает и выкладывает новую версию на сервер.
//
//	go run ./cmd/mc-release -version 2.0.1 -note "что нового"
//
// Закрытый ключ создаётся при первом запуске и остаётся только на этом ПК. Сделай его копию:
// без него уже установленные программы не примут ни одного обновления.
package main

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"mediacluster/internal/agent"
	"mediacluster/internal/fsx"
	"mediacluster/internal/hub"
	"mediacluster/internal/release"
	"mediacluster/internal/setup"
	"mediacluster/internal/wire"
)

func main() {
	conf, _ := os.UserConfigDir()
	version := flag.String("version", "", "номер, например 2.0.1")
	note := flag.String("note", "", "что нового")
	key := flag.String("key", filepath.Join(conf, "media-cluster-key", "release.key"), "закрытый ключ")
	out := flag.String("out", "bin", "куда собрать")
	dir := flag.String("dir", setup.Default().State, "папка состояния этого ПК, от его имени идёт отправка")
	win := flag.String("ffmpeg-windows", "", "папка с ffmpeg.exe и ffprobe.exe, чтобы раздавать их новым ПК")
	lin := flag.String("ffmpeg-linux", "", "папка с ffmpeg и ffprobe для Linux")
	local := flag.Bool("build", false, "только собрать, никуда не отправлять")
	flag.Parse()
	if err := run(*version, *note, *key, *out, *dir, *win, *lin, *local); err != nil {
		fmt.Fprintln(os.Stderr, "[Media-Cluster]", err)
		os.Exit(1)
	}
}

func run(version, note, keyFile, out, dir, win, lin string, local bool) error {
	if !release.Valid(version) {
		return errors.New("нужен номер версии: -version 2.0.1")
	}
	if err := os.MkdirAll(filepath.Dir(keyFile), 0o700); err != nil {
		return err
	}
	_, statErr := os.Stat(keyFile)
	key, err := hub.LoadKey(keyFile)
	if err != nil {
		return err
	}
	if statErr != nil {
		fmt.Println("Создан ключ подписи. Сделай его копию в надёжном месте:", keyFile)
	}
	pub := hex.EncodeToString(key.Public().(ed25519.PublicKey))
	release.Pub = pub

	files := map[string]string{} // имя в составе → путь
	for _, goos := range []string{"windows", "linux"} {
		name := "media-cluster" + release.Ext(goos)
		path := filepath.Join(out, goos, name)
		flags := "-s -w -X mediacluster/internal/release.Version=" + version + " -X mediacluster/internal/release.Pub=" + pub
		if goos == "windows" {
			flags += " -H windowsgui"
		}
		c := exec.Command("go", "build", "-trimpath", "-ldflags", flags, "-o", path, "./cmd/media-cluster")
		c.Env = append(os.Environ(), "GOOS="+goos, "GOARCH=amd64", "CGO_ENABLED=0")
		if b, err := c.CombinedOutput(); err != nil {
			return fmt.Errorf("сборка %s: %v\n%s", goos, err, b)
		}
		files[goos+"-amd64/"+name] = path
	}
	for goos, d := range map[string]string{"windows": win, "linux": lin} {
		for _, n := range []string{"ffmpeg", "ffprobe"} {
			if d != "" {
				n += release.Ext(goos)
				files[goos+"-amd64/"+n] = filepath.Join(d, n)
			}
		}
	}
	ctx := context.Background()
	m := release.Manifest{Version: version, Time: time.Now().UTC(), Note: note, Files: map[string]release.File{}}
	by := map[string]string{}
	for n, p := range files {
		sha, size, err := fsx.HashFile(ctx, p)
		if err != nil {
			return err
		}
		m.Files[n], by[sha] = release.File{SHA: sha, Size: size}, p
		fmt.Printf("%-34s %6.1f МБ\n", n, float64(size)/(1<<20))
	}
	if local {
		return nil
	}
	s, err := release.Sign(key, m)
	if err != nil {
		return err
	}
	conf, err := agent.Load(dir)
	if err != nil {
		return fmt.Errorf("собрано в %s, но отправить некуда: %w", out, err)
	}
	c, err := conf.Client(dir)
	if err != nil {
		return err
	}
	for range 2 {
		var r hub.ReleaseResp
		if err := c.Call(ctx, "/api/release-put", hub.ReleaseReq{Signed: &s}, &r); err != nil {
			return fmt.Errorf("сервер не принял: %w", err)
		}
		if len(r.Missing) == 0 {
			fmt.Printf("Версия %s выложена. Сначала обновится сервер, потом один ПК, потом остальные.\n", version)
			return nil
		}
		for _, f := range r.Missing {
			if err := send(ctx, c, by[f.SHA], f); err != nil {
				return err
			}
		}
	}
	return errors.New("сервер так и не получил все файлы, повтори команду")
}

func send(ctx context.Context, c *wire.Client, path string, f release.File) error {
	r, err := os.Open(path)
	if err != nil {
		return err
	}
	defer r.Close()
	var at struct{ Off int64 }
	if b, err := c.Raw(ctx, "GET", "/release/"+f.SHA+"?pos=1", nil); err == nil {
		fmt.Sscanf(strings.TrimSpace(string(b)), `{"off":%d}`, &at.Off)
	}
	buf := make([]byte, wire.Chunk)
	for off := at.Off; off < f.Size; {
		n, _ := r.ReadAt(buf, off)
		if n == 0 {
			return errors.New("файл изменился во время отправки")
		}
		if _, err := c.Raw(ctx, "PUT", fmt.Sprintf("/release/%s?off=%d", f.SHA, off), buf[:n]); err != nil {
			return err
		}
		off += int64(n)
	}
	return nil
}
