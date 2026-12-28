// Пакет watch: следит за папками и ставит новые видео в очередь.
package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"mediacluster/internal/agent"
	"mediacluster/internal/fsx"
	"mediacluster/internal/intake"
	"mediacluster/internal/settings"
)

// Run обходит папки раз в полминуты, пока не отменят.
func Run(ctx context.Context, dir string) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		if err := Once(ctx, dir); err != nil && ctx.Err() == nil {
			log.Printf("[Media-Cluster] слежение за папками: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Once ставит в очередь то, чего ещё не ставили. Убранное из списка руками заново не добавляется.
func Once(ctx context.Context, dir string) error {
	s := settings.Load(dir)
	if len(s.Watch) == 0 {
		return nil
	}
	conf, err := agent.Load(dir)
	if err != nil {
		return err
	}
	c, err := conf.Client(dir)
	if err != nil {
		return err
	}
	intake.Use(s.OutDir, s.Suffix)
	seenFile := filepath.Join(dir, "watched.json")
	seen := map[string]bool{}
	if b, err := os.ReadFile(seenFile); err == nil {
		json.Unmarshal(b, &seen)
	}
	changed := false
	for _, w := range s.Watch {
		for _, kind := range intake.Kinds(w.What) {
			found, err := intake.CollectKind(kind, []string{w.Path}, nil)
			if err != nil {
				log.Printf("[Media-Cluster] слежение: %v", err)
				continue
			}
			var keys []string
			fresh := found.Files[:0]
			for _, f := range found.Files {
				k := fmt.Sprintf("%s|%s|%d|%d", kind, f.Path, f.Size, f.MTime)
				if !seen[k] {
					fresh, keys = append(fresh, f), append(keys, k)
				}
			}
			if len(fresh) == 0 {
				continue
			}
			found.Files = fresh
			params := w.Params
			if kind != "video" {
				params = nil
			} else if len(params) == 0 {
				params = intake.DefaultParams()
			}
			n, _, err := intake.Submit(ctx, c, dir, kind, params, true, []string{w.Path}, found)
			if err != nil {
				return err
			}
			if n > 0 {
				log.Printf("[Media-Cluster] слежение: добавлено %d из %s", n, w.Path)
			}
			for _, k := range keys {
				seen[k], changed = true, true
			}
		}
	}
	if !changed {
		return nil
	}
	b, err := json.Marshal(seen)
	if err != nil {
		return err
	}
	return fsx.WriteFile(seenFile, b)
}
