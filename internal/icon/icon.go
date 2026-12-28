// Пакет icon рисует значок программы: для файла, окна и трея. Картинок в проекте нет.
package icon

import (
	"encoding/binary"
	"image"
	"image/color"
	"math"
)

// State — что показывает значок.
type State int

const (
	Idle    State = iota // ждёт
	Work                 // сжимает
	Pause                // пауза или ПК занят хозяином
	Bad                  // нужно решение
	Offline              // нет связи
)

type rgb struct{ r, g, b float64 }

var (
	dark  = rgb{20, 24, 28}
	white = rgb{255, 255, 255}
	grey  = rgb{120, 126, 134}
	dots  = map[State]rgb{Work: {47, 129, 247}, Pause: {214, 158, 46}, Bad: {220, 60, 50}}
)

// Draw рисует значок со сглаживанием.
func Draw(size int, s State) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, size, size))
	const n = 4
	for y := range size {
		for x := range size {
			var c rgb
			var a float64
			for i := range n * n {
				p, ok := at((float64(x)+(float64(i%n)+.5)/n)/float64(size), (float64(y)+(float64(i/n)+.5)/n)/float64(size), s)
				if ok {
					c.r, c.g, c.b, a = c.r+p.r, c.g+p.g, c.b+p.b, a+1
				}
			}
			if a > 0 {
				im.SetNRGBA(x, y, color.NRGBA{uint8(c.r / a), uint8(c.g / a), uint8(c.b / a), uint8(255 * a / (n * n))})
			}
		}
	}
	return im
}

// at — цвет точки в квадрате 1×1: тёмная плитка, две сходящиеся стрелки, точка состояния.
func at(x, y float64, s State) (rgb, bool) {
	if d, ok := dots[s]; ok {
		if r := math.Hypot(x-.77, y-.77); r < .19 {
			return d, true
		} else if r < .25 {
			return rgb{}, false // зазор, чтобы точка читалась на любом фоне
		}
	}
	const r = .2
	dx, dy := math.Max(0, math.Abs(x-.5)-(.5-r)), math.Max(0, math.Abs(y-.5)-(.5-r))
	if math.Hypot(dx, dy) > r {
		return rgb{}, false
	}
	// Треугольники сверху и снизу смотрят друг на друга: «сжать».
	v := math.Abs(y - .5)
	if u := math.Abs(x - .5); v > .08 && v < .34 && u < (v-.08)*1.05 {
		if s == Offline {
			return dark, true
		}
		return white, true
	}
	if s == Offline {
		return grey, true
	}
	return dark, true
}

// DIB — значок в том виде, в каком его хранит Windows.
func DIB(size int, s State) []byte {
	im := Draw(size, s)
	mask := (size + 31) / 32 * 4 * size
	b := make([]byte, 40, 40+size*size*4+mask)
	binary.LittleEndian.PutUint32(b, 40)
	binary.LittleEndian.PutUint32(b[4:], uint32(size))
	binary.LittleEndian.PutUint32(b[8:], uint32(2*size))
	binary.LittleEndian.PutUint16(b[12:], 1)
	binary.LittleEndian.PutUint16(b[14:], 32)
	for y := size - 1; y >= 0; y-- {
		for x := range size {
			c := im.NRGBAAt(x, y)
			b = append(b, c.B, c.G, c.R, c.A)
		}
	}
	return append(b, make([]byte, mask)...)
}
