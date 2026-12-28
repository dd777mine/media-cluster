// Пакет worker: исполнители работ. Пока один, проверочный.
package worker

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"time"

	"mediacluster/internal/agent"
	"mediacluster/internal/queue"
)

// Check копирует файл, меняя каждый байт. Нужен, чтобы проверить весь путь задачи без ffmpeg.
type Check struct{ Delay time.Duration }

func (c Check) Run(ctx context.Context, j queue.Job, in, out string, progress func(queue.Progress)) (json.RawMessage, error) {
	r, err := os.Open(in)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	w, err := os.Create(out)
	if err != nil {
		return nil, err
	}
	defer w.Close()
	buf := make([]byte, 1<<20)
	var n int64
	for {
		for agent.Frozen(ctx) && ctx.Err() == nil {
			time.Sleep(10 * time.Millisecond)
		}
		if c.Delay > 0 {
			select {
			case <-ctx.Done():
			case <-time.After(c.Delay):
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		k, err := r.Read(buf)
		Flip(buf[:k])
		if _, err := w.Write(buf[:k]); err != nil {
			return nil, err
		}
		n += int64(k)
		progress(queue.Progress{Stage: "проверка", Percent: 100 * float64(n) / float64(max(j.Size, 1))})
		if err == io.EOF {
			return nil, w.Close()
		}
		if err != nil {
			return nil, err
		}
	}
}

// Flip — обратимое изменение, по нему видно, что файл действительно обработан.
func Flip(b []byte) {
	for i := range b {
		b[i] ^= 0x5a
	}
}
