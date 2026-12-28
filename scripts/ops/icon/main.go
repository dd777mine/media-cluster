// Кладёт значок внутрь программы Windows: go run ./scripts/ops/icon
// Создаёт cmd/media-cluster/icon_windows_amd64.syso, сборщик Go подхватывает его сам.
package main

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"os"

	"mediacluster/internal/icon"
)

var le = binary.LittleEndian

func main() {
	sizes := []int{16, 20, 24, 32, 48, 256}
	var data [][]byte
	group := []byte{0, 0, 1, 0, byte(len(sizes)), 0}
	for i, s := range sizes {
		b := icon.DIB(s, icon.Idle)
		if s == 256 {
			var w bytes.Buffer
			png.Encode(&w, icon.Draw(s, icon.Idle))
			b = w.Bytes()
		}
		data = append(data, b)
		group = append(group, byte(s), byte(s), 0, 0, 1, 0, 32, 0)
		group = le.AppendUint32(group, uint32(len(b)))
		group = le.AppendUint16(group, uint16(i+1))
	}
	data = append(data, group)

	// Дерево ресурсов: тип → номер → язык → описание → байты.
	n := len(sizes)
	dir := func(count int) []byte {
		b := make([]byte, 16)
		le.PutUint16(b[14:], uint16(count))
		return b
	}
	const D, E = 16, 8
	names := D + 2*E          // каталог номеров картинок
	groups := names + D + n*E // каталог номеров групп
	langs := groups + D + E   // языки, по одному на ресурс
	leafs := langs + (n+1)*(D+E)
	raw := leafs + (n+1)*16
	var r []byte
	add := func(id, off uint32) { r = le.AppendUint32(le.AppendUint32(r, id), off) }
	const sub = 1 << 31
	r = append(r, dir(2)...)
	add(3, uint32(names)|sub)
	add(14, uint32(groups)|sub)
	r = append(r, dir(n)...)
	for i := range n {
		add(uint32(i+1), uint32(langs+i*(D+E))|sub)
	}
	r = append(r, dir(1)...)
	add(1, uint32(langs+n*(D+E))|sub)
	for i := range n + 1 {
		r = append(r, dir(1)...)
		add(1033, uint32(leafs+i*16))
	}
	var reloc []byte
	off := raw
	for i, b := range data {
		reloc = le.AppendUint32(reloc, uint32(leafs+i*16))
		reloc = le.AppendUint32(reloc, 0)
		reloc = le.AppendUint16(reloc, 3) // адрес относительно начала программы
		r = le.AppendUint32(r, uint32(off))
		r = le.AppendUint32(r, uint32(len(b)))
		r = append(r, make([]byte, 8)...)
		off += (len(b) + 7) &^ 7
	}
	for _, b := range data {
		r = append(r, b...)
		r = append(r, make([]byte, (8-len(b)%8)%8)...)
	}

	const head = 20 + 40
	var o []byte
	o = le.AppendUint16(o, 0x8664)
	o = le.AppendUint16(o, 1)
	o = le.AppendUint32(o, 0)
	o = le.AppendUint32(o, uint32(head+len(r)+len(reloc)))
	o = le.AppendUint32(o, 1)
	o = append(o, 0, 0, 0, 0)
	o = append(o, ".rsrc\x00\x00\x00"...)
	o = append(o, make([]byte, 8)...)
	o = le.AppendUint32(o, uint32(len(r)))
	o = le.AppendUint32(o, head)
	o = le.AppendUint32(o, uint32(head+len(r)))
	o = le.AppendUint32(o, 0)
	o = le.AppendUint16(o, uint16(len(data)))
	o = le.AppendUint16(o, 0)
	o = le.AppendUint32(o, 0x40000040)
	o = append(append(o, r...), reloc...)
	o = append(o, ".rsrc\x00\x00\x00"...)
	o = append(o, 0, 0, 0, 0, 1, 0, 0, 0, 3, 0)
	o = le.AppendUint32(o, 4)
	if err := os.WriteFile("cmd/media-cluster/icon_windows_amd64.syso", o, 0o644); err != nil {
		panic(err)
	}
}
