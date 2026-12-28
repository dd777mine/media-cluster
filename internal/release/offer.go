package release

import (
	"crypto/ed25519"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
)

// Offer — данные сервера, дописанные в конец скачанной программы.
type Offer struct {
	Addr string            `json:"addr"`
	Code string            `json:"code"` // временный код, а не постоянный ключ
	Hub  ed25519.PublicKey `json:"hub"`
}

const mark = "MCOFFER1"

// Tail готовит окончание файла: данные, их длина и метка.
func (o Offer) Tail() []byte {
	b, _ := json.Marshal(o)
	n := len(b)
	b = binary.LittleEndian.AppendUint32(b, uint32(n))
	return append(b, mark...)
}

// ReadOffer достаёт данные сервера. size — длина самой программы без окончания.
func ReadOffer(f *os.File) (o Offer, size int64, ok bool) {
	st, err := f.Stat()
	if err != nil {
		return
	}
	size = st.Size()
	var end [12]byte
	if size < 12 {
		return
	}
	if _, err := f.ReadAt(end[:], size-12); err != nil || string(end[4:]) != mark {
		return
	}
	n := int64(binary.LittleEndian.Uint32(end[:4]))
	if n > 4096 || n+12 > size {
		return
	}
	b := make([]byte, n)
	if _, err := f.ReadAt(b, size-12-n); err != nil || json.Unmarshal(b, &o) != nil {
		return Offer{}, size, false
	}
	return o, size - 12 - n, true
}

// OwnOffer читает данные из самой запущенной программы.
func OwnOffer() (Offer, bool) {
	exe, err := os.Executable()
	if err != nil {
		return Offer{}, false
	}
	f, err := os.Open(exe)
	if err != nil {
		return Offer{}, false
	}
	defer f.Close()
	o, _, ok := ReadOffer(f)
	return o, ok
}

// Copy кладёт программу без данных сервера в новый файл.
func Copy(from, to string) error {
	r, err := os.Open(from)
	if err != nil {
		return err
	}
	defer r.Close()
	_, n, _ := ReadOffer(r)
	w, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, io.NewSectionReader(r, 0, n))
	if err == nil {
		err = w.Sync()
	}
	if e := w.Close(); err == nil {
		err = e
	}
	return err
}
