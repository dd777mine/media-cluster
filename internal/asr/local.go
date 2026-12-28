package asr

// Свой Tachyscribe: скачивается по кнопке и запускается, когда есть работа.

import (
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"mediacluster/internal/proc"
	"mediacluster/internal/settings"
)

const (
	release = "https://github.com/dd777mine/tachyscribe/releases/download/v0.9.0/tachyscribe-0.9.0-windows-x64.zip"
	zipSum  = "27ef8733a4aba8102e053e6451d144bcfe718e85fecf1a56b5a6f02234a661f6"
	models  = "https://raw.githubusercontent.com/dkaraush/tinyasr/27a9038d667b49350b529dfcadb45c210f98be75/models/"
)

// Суммы проверенных с движком моделей (после распаковки). Определитель языка не берём:
// он нужен при нескольких моделях, а у нас одна.
var modelSums = [][2]string{
	{"en-ru-uk.tzf", "78ab8bfdf294829dcc804ec9403283bb9ce4e69483ea59812c49ea5934b7ee69"},
	{"silero_vad.onnx", "f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31"},
}

func home(dir string) string { return filepath.Join(dir, "asr") }

// CanInstall: готовая сборка есть только под Windows и видеокарту NVIDIA.
func CanInstall() bool {
	if runtime.GOOS != "windows" {
		return false
	}
	_, err := exec.LookPath("nvidia-smi")
	return err == nil
}

// Installed: всё скачано. Метка ставится последней.
func Installed(dir string) bool {
	_, err := os.Stat(filepath.Join(home(dir), "ready"))
	return err == nil
}

// Install скачивает движок и модели в папку состояния. pct получает проценты.
func Install(ctx context.Context, dir string, pct func(int)) error {
	h := home(dir)
	if err := os.MkdirAll(filepath.Join(h, "models"), 0o700); err != nil {
		return err
	}
	pct(1)
	z := filepath.Join(h, "tachyscribe.zip")
	if err := fetch(ctx, release, z, zipSum, false); err != nil {
		return err
	}
	pct(15)
	if err := unzip(z, filepath.Join(h, "app")); err != nil {
		return err
	}
	os.Remove(z)
	for i, m := range modelSums {
		pct(20 + i*40)
		if err := fetch(ctx, models+m[0]+".gz", filepath.Join(h, "models", m[0]), m[1], true); err != nil {
			return err
		}
	}
	if _, err := exe(dir); err != nil {
		return err
	}
	pct(100)
	return os.WriteFile(filepath.Join(h, "ready"), nil, 0o600)
}

// fetch кладёт файл на место только после совпадения контрольной суммы.
func fetch(ctx context.Context, url, to, sum string, gz bool) error {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("не скачивается, проверь интернет: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("не скачивается: сервер ответил %d", resp.StatusCode)
	}
	var r io.Reader = resp.Body
	if gz {
		g, err := gzip.NewReader(r)
		if err != nil {
			return err
		}
		r = g
	}
	f, err := os.Create(to + ".part")
	if err != nil {
		return err
	}
	defer os.Remove(to + ".part")
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(r, 1<<30))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != sum {
		return errors.New("скачанный файл не совпал с проверенным, не ставлю")
	}
	return os.Rename(to+".part", to)
}

func unzip(from, to string) error {
	z, err := zip.OpenReader(from)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if !filepath.IsLocal(f.Name) {
			return errors.New("плохой архив")
		}
		p := filepath.Join(to, f.Name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		w, err := os.Create(p)
		if err != nil {
			r.Close()
			return err
		}
		_, err = io.Copy(w, r)
		r.Close()
		if err = errors.Join(err, w.Close()); err != nil {
			return err
		}
	}
	return nil
}

func exe(dir string) (string, error) {
	for _, g := range []string{"app/tachyscribe.exe", "app/*/tachyscribe.exe", "app/*/*/tachyscribe.exe"} {
		if l, _ := filepath.Glob(filepath.Join(home(dir), filepath.FromSlash(g))); len(l) > 0 {
			return l[0], nil
		}
	}
	return "", errors.New("в архиве нет tachyscribe.exe")
}

var srv struct {
	sync.Mutex
	cmd       *exec.Cmd
	addr, key string
	done      chan struct{}
}

// local отдаёт адрес и ключ своего сервера, запуская его при необходимости.
// Процесс привязан к нам (proc.Tie) и закрывается вместе с программой.
func local(ctx context.Context, dir string) (string, string, error) {
	srv.Lock()
	defer srv.Unlock()
	if srv.done != nil {
		select {
		case <-srv.done:
		default:
			return srv.addr, srv.key, nil
		}
	}
	bin, err := exe(dir)
	if err != nil {
		return "", "", err
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", "", err
	}
	host := l.Addr().String()
	l.Close()
	var k [24]byte
	rand.Read(k[:])
	key := hex.EncodeToString(k[:])
	m := filepath.Join(home(dir), "models")
	out, err := os.Create(filepath.Join(home(dir), "log.txt"))
	if err != nil {
		return "", "", err
	}
	c := exec.Command(bin, "--serve", filepath.Join(m, "en-ru-uk.tzf"), filepath.Join(m, "silero_vad.onnx"), "--http", host, "--max-upload", "0")
	c.Env = append(os.Environ(), "TACHYSCRIBE_API_KEY="+key)
	c.Stdout, c.Stderr = out, out
	proc.Child(c)
	if err := c.Start(); err != nil {
		out.Close()
		return "", "", err
	}
	proc.Tie(c)
	srv.cmd = c
	done := make(chan struct{})
	go func() { c.Wait(); out.Close(); close(done) }()
	addr := "http://" + host
	for range 120 {
		req, _ := http.NewRequestWithContext(ctx, "GET", addr+"/health", nil)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				srv.addr, srv.key, srv.done = addr, key, done
				log.Printf("[Media-Cluster] распознавание запущено: %s", addr)
				return addr, key, nil
			}
		}
		select {
		case <-ctx.Done():
			c.Process.Kill()
			return "", "", ctx.Err()
		case <-done:
			b, _ := os.ReadFile(filepath.Join(home(dir), "log.txt"))
			return "", "", fmt.Errorf("распознавание не запустилось: %s", strings.TrimSpace(string(b[max(0, len(b)-300):])))
		case <-time.After(500 * time.Millisecond):
		}
	}
	c.Process.Kill()
	return "", "", errors.New("распознавание не ответило за минуту")
}

// Endpoint — куда слать речь: сервер из настроек или свой движок.
func Endpoint(ctx context.Context, dir string) (string, string, error) {
	if s := settings.Load(dir); s.ASR != "" {
		return s.ASR, s.ASRKey, nil
	}
	if !Installed(dir) {
		return "", "", errors.New("сначала скачай распознавание: настройки, «Субтитры»")
	}
	return local(ctx, dir)
}

// Web — папка веб-клиента из скачанного пакета.
func Web(dir string) (string, error) {
	bin, err := exe(dir)
	if err != nil {
		return "", errors.New("сначала скачай распознавание: настройки, «Субтитры»")
	}
	return filepath.Join(filepath.Dir(bin), "web"), nil
}

// Stop закрывает свой движок.
func Stop() {
	srv.Lock()
	defer srv.Unlock()
	if srv.cmd != nil && srv.cmd.Process != nil {
		srv.cmd.Process.Kill()
	}
}
