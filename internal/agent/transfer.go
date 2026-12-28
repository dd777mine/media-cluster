package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"mediacluster/internal/blob"
	"mediacluster/internal/fsx"
	"mediacluster/internal/hub"
	"mediacluster/internal/queue"
	"mediacluster/internal/wire"
)

func blobURL(kind, id string, ver uint64) string { return fmt.Sprintf("/blob/%s/%s/%d", kind, id, ver) }

// upload отправляет файл, продолжая с места обрыва.
func (a *Agent) upload(ctx context.Context, url, name string) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	var pos hub.BlobPos
	if err := a.retry(ctx, func() error { return a.get(ctx, url+"?pos=1", &pos) }); err != nil || pos.Done {
		return err
	}
	buf := make([]byte, wire.Chunk)
	for off := pos.Offset; ; {
		n, err := f.ReadAt(buf, off)
		if n == 0 {
			if err == io.EOF {
				return nil
			}
			return err
		}
		err = a.retry(ctx, func() error {
			_, err := a.c.Raw(ctx, "PUT", fmt.Sprintf("%s?off=%d", url, off), buf[:n])
			return err
		})
		if errors.Is(err, blob.ErrOffset) { // кусок дошёл, а ответ потерялся
			if err = a.get(ctx, url+"?pos=1", &pos); err != nil {
				return err
			}
			if pos.Done {
				return nil
			}
			off = pos.Offset
			continue
		}
		if err != nil {
			return err
		}
		off += int64(n)
	}
}

func (a *Agent) get(ctx context.Context, url string, out any) error {
	b, err := a.c.Raw(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// download скачивает файл с докачкой и сверяет его целиком.
func (a *Agent) download(ctx context.Context, url, name, sha string, size int64) error {
	f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	off := st.Size()
	if off > size {
		off = 0
	}
	for off < size {
		var b []byte
		if err := a.retry(ctx, func() (err error) {
			b, err = a.c.Raw(ctx, "GET", fmt.Sprintf("%s?off=%d", url, off), nil)
			return
		}); err != nil {
			return err
		}
		if len(b) == 0 {
			break
		}
		if _, err := f.WriteAt(b, off); err != nil {
			return err
		}
		off += int64(len(b))
	}
	if err := f.Truncate(off); err != nil {
		return err
	}
	f.Close()
	got, n, err := fsx.HashFile(ctx, name)
	if err != nil {
		return err
	}
	if got != sha || n != size {
		os.Remove(name)
		return blob.ErrSum
	}
	return nil
}

// final: повторять бесполезно, hub ответил отказом по существу.
func final(err error) bool {
	return queue.IsRefusal(err) || errors.Is(err, blob.ErrOffset) || errors.Is(err, blob.ErrSum)
}
