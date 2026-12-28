// Пакет release: подписанные версии программы. Закрытый ключ есть только у владельца,
// поэтому даже взломанный сервер не сможет разослать чужую программу.
package release

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Version и Pub подставляет сборщик cmd/mc-release.
var (
	Version = "2.0.0-dev"
	Pub     = "" // открытый ключ, которому верит эта программа
)

var (
	ErrOff  = errors.New("обновления выключены: программа собрана без ключа")
	ErrSign = errors.New("подпись версии не сошлась")
	verRe   = regexp.MustCompile(`^\d{1,4}\.\d{1,4}\.\d{1,4}(-dev)?$`)
	shaRe   = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// File — один файл версии.
type File struct {
	SHA  string `json:"sha"`
	Size int64  `json:"size"`
}

// Manifest — состав версии. Имена файлов: windows-amd64/media-cluster.exe.
type Manifest struct {
	Version string          `json:"version"`
	Time    time.Time       `json:"time"`
	Note    string          `json:"note,omitempty"`
	Files   map[string]File `json:"files"`
}

// Signed — состав и подпись под точными байтами.
type Signed struct {
	Body []byte `json:"body"`
	Sig  []byte `json:"sig"`
}

func text(body []byte) []byte { return append([]byte("media-cluster release 1\n"), body...) }

// Sign подписывает версию.
func Sign(k ed25519.PrivateKey, m Manifest) (Signed, error) {
	b, err := json.Marshal(m)
	return Signed{b, ed25519.Sign(k, text(b))}, err
}

// Open проверяет подпись встроенным ключом и разбирает состав.
func (s Signed) Open() (Manifest, error) {
	var m Manifest
	pub, _ := hex.DecodeString(Pub)
	if len(pub) != ed25519.PublicKeySize {
		return m, ErrOff
	}
	if !ed25519.Verify(pub, text(s.Body), s.Sig) {
		return m, ErrSign
	}
	if err := json.Unmarshal(s.Body, &m); err != nil {
		return m, err
	}
	if !verRe.MatchString(m.Version) {
		return m, errors.New("неверный номер версии")
	}
	for n, f := range m.Files {
		if !shaRe.MatchString(f.SHA) || f.Size <= 0 || f.Size > 2<<30 || strings.Contains(n, "..") {
			return m, errors.New("неверный состав версии")
		}
	}
	return m, nil
}

// Valid проверяет номер версии.
func Valid(v string) bool { return verRe.MatchString(v) }

func parts(v string) (n [4]int) {
	p, dev := strings.CutSuffix(v, "-dev")
	if !dev {
		n[3] = 1
	}
	for i, s := range strings.SplitN(p, ".", 3) {
		n[i], _ = strconv.Atoi(s)
	}
	return
}

// Newer: версия a новее b. Назад программа сама не обновляется.
func Newer(a, b string) bool {
	x, y := parts(a), parts(b)
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

// Ext — расширение программ.
func Ext(goos string) string {
	if goos == "windows" {
		return ".exe"
	}
	return ""
}

// Key — имя файла программы в составе версии для этого ПК.
func Key(name string) string {
	return runtime.GOOS + "-" + runtime.GOARCH + "/" + name + Ext(runtime.GOOS)
}
