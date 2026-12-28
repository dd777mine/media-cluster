package panel

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"mediacluster/internal/agent"
	"mediacluster/internal/fsx"
	"mediacluster/internal/hub"
	"mediacluster/internal/intake"
	"mediacluster/internal/lan"
	"mediacluster/internal/media"
	"mediacluster/internal/proc"
	"mediacluster/internal/queue"
	"mediacluster/internal/release"
	"mediacluster/internal/setup"
	"mediacluster/internal/window"
)

// Prefs — настройки окна на этом ПК.
type Prefs struct {
	Profile  string                  `json:"profile"`
	Params   media.Params            `json:"params"`
	Mine     map[string]media.Params `json:"mine,omitempty"` // свои профили
	Excluded []string                `json:"excluded,omitempty"`
	Names    string                  `json:"names,omitempty"` // исключения по имени папки, через ;
	Root     string                  `json:"root,omitempty"`
	Theme    string                  `json:"theme,omitempty"`
}

func (p *Panel) prefs() Prefs {
	x := Prefs{Profile: "мой", Params: media.Presets["мой"]}
	if b, err := os.ReadFile(filepath.Join(p.dir, "window.json")); err == nil {
		json.Unmarshal(b, &x)
	}
	return x
}

func (p *Panel) savePrefs(x Prefs) error {
	if err := x.Params.Check(); err != nil {
		return err
	}
	for _, m := range x.Mine {
		if err := m.Check(); err != nil {
			return err
		}
	}
	b, err := json.MarshalIndent(x, "", "  ")
	if err != nil {
		return err
	}
	return fsx.WriteFile(filepath.Join(p.dir, "window.json"), b)
}

// excluded: папка исключена сама или по имени.
func (x Prefs) excluded(dir string) bool {
	for _, e := range x.Excluded {
		if strings.EqualFold(e, dir) || strings.HasPrefix(strings.ToLower(dir), strings.ToLower(e)+string(filepath.Separator)) {
			return true
		}
	}
	name := strings.ToLower(filepath.Base(dir))
	for _, m := range strings.Split(strings.ToLower(x.Names), ";") {
		if ok, _ := filepath.Match(strings.TrimSpace(m), name); ok {
			return true
		}
	}
	return false
}

type none struct{}

type pathsReq struct {
	Paths  []string     `json:"paths"`
	Params media.Params `json:"params"`
	Start  bool         `json:"start"`
	What   string       `json:"what,omitempty"` // video, subs или both
	Folder bool         `json:"folder"`
}

type jobReq struct {
	ID   string `json:"id"`
	What string `json:"what"` // out или src
	How  string `json:"how"`  // open, show или dir
}

func (p *Panel) routes() {
	p.calls = map[string]func(context.Context, []byte) (any, error){}
	p.settings()
	p.extraRoutes()
	call(p, "state", func(context.Context, none) (any, error) {
		c, err := agent.Load(p.dir)
		s, server := setup.LoadServer(p.dir)
		p.mu.Lock()
		open := p.paths
		p.paths = nil
		p.mu.Unlock()
		offer := ""
		if err != nil {
			if o, ok := release.OwnOffer(); ok {
				offer = o.Addr
			}
		}
		return map[string]any{"joined": err == nil, "device": c.Device, "name": c.Name, "addrs": c.Addrs, "roots": c.Roots, "solo": server,
			"lan": s.Links(), "offer": offer, "open": open, "install": p.place != nil, "auto": p.place != nil && p.place.Auto(),
			"agent": agent.Running(p.dir), "native": p.native, "prefs": p.prefs(), "presets": media.Presets, "version": release.Version}, nil
	})
	call(p, "prefs", func(_ context.Context, x Prefs) (any, error) { return none{}, p.savePrefs(x) })
	call(p, "join", func(ctx context.Context, in struct{ Link, Name string }) (any, error) {
		_, err := agent.Join(ctx, p.dir, strings.TrimSpace(in.Link), in.Name)
		if err == nil {
			p.forget()
			err = p.settle()
		}
		return none{}, err
	})
	call(p, "find", func(ctx context.Context, _ none) (any, error) {
		l, err := lan.Find(ctx, setup.Port, 1500*time.Millisecond)
		if s, ok := setup.LoadServer(p.dir); ok { // свой сервер себе не предлагаем
			me, _ := os.Hostname()
			if len(s.Links()) > 0 {
				l = slices.DeleteFunc(l, func(f lan.Found) bool { return strings.EqualFold(f.Name, me) })
			}
		}
		return l, err
	})
	call(p, "ask", func(ctx context.Context, in struct{ Addr, Secret string }) (any, error) {
		return p.ask(ctx, in.Addr, in.Secret)
	})
	call(p, "leave", func(ctx context.Context, _ none) (any, error) { return none{}, p.leave(ctx) })
	call(p, "accept", func(ctx context.Context, _ none) (any, error) {
		o, ok := release.OwnOffer()
		if !ok {
			return nil, queue.ErrBad
		}
		_, err := agent.Join(ctx, p.dir, o.Addr+"/i/"+o.Code, "", o.Hub)
		if err == nil {
			err = p.settle()
		}
		return none{}, err
	})
	call(p, "auto", func(_ context.Context, in struct{ On bool }) (any, error) {
		if p.place == nil || !p.place.Installed() {
			return nil, errors.New("сначала установи программу: media-cluster install")
		}
		return none{}, p.place.SetAuto(in.On)
	})
	call(p, "share", func(context.Context, none) (any, error) {
		s, ok := setup.LoadServer(p.dir)
		if !ok {
			return nil, errors.New("сервер работает на другом ПК")
		}
		s.Listen = setup.OpenAddr
		return none{}, s.Save(p.dir)
	})
	call(p, "solo", func(ctx context.Context, _ none) (any, error) { return none{}, p.solo(ctx) })
	call(p, "wake", func(context.Context, none) (any, error) { return none{}, p.wake() })
	call(p, "pick", func(_ context.Context, in pathsReq) (any, error) {
		l, err := window.Pick(in.Folder)
		return append([]string{}, l...), err
	})
	call(p, "inspect", func(_ context.Context, in pathsReq) (any, error) {
		p.settings()
		f, err := intake.CollectKind(intake.Kinds(in.What)[0], in.Paths, p.prefs().excluded)
		if err != nil {
			return nil, err
		}
		var size int64
		for _, x := range f.Files {
			size += x.Size
		}
		why := map[string]int{}
		for _, s := range f.Skip {
			w, _, _ := strings.Cut(s.Why, ":")
			why[w]++
		}
		free := int64(-1)
		if len(f.Files) > 0 {
			free, _ = fsx.Free(filepath.Dir(f.Files[0].Path))
		}
		return map[string]any{"count": len(f.Files), "size": size, "skip": why, "free": free}, nil
	})
	call(p, "add", func(ctx context.Context, in pathsReq) (any, error) {
		s := p.settings()
		if err := in.Params.Check(); err != nil {
			return nil, err
		}
		raw, err := json.Marshal(in.Params)
		if err != nil {
			return nil, err
		}
		c, err := p.hub()
		if err != nil {
			return nil, err
		}
		added, skipped := 0, 0
		for _, kind := range intake.Kinds(in.What) {
			params := json.RawMessage(raw)
			if kind == "subs" {
				if s.ASR == "" && in.What == "subs" {
					log.Print("[Media-Cluster] субтитры: этот ПК речь не распознаёт, задачу возьмёт другой")
				}
				params = nil
			}
			f, err := intake.CollectKind(kind, in.Paths, p.prefs().excluded)
			if err != nil {
				return nil, err
			}
			n, skip, err := intake.Submit(ctx, c, p.dir, kind, params, in.Start, in.Paths, f)
			added, skipped = added+n, skipped+len(skip)
			if err != nil {
				return nil, err
			}
		}
		return map[string]any{"added": added, "skipped": skipped}, nil
	})
	call(p, "open", p.open)
	call(p, "opendir", func(_ context.Context, in struct{ Path string }) (any, error) {
		st, err := os.Stat(in.Path)
		if err != nil || !st.IsDir() {
			return nil, errors.New("такой папки нет")
		}
		return none{}, proc.Open(in.Path)
	})
	call(p, "scan", func(_ context.Context, in struct{ Root string }) (any, error) { return none{}, p.startScan(in.Root) })
	call(p, "folders", func(context.Context, none) (any, error) { return p.folders(), nil })
}

// open открывает только видео этого ПК и только из разрешённых папок.
func (p *Panel) open(ctx context.Context, in jobReq) (any, error) {
	c, err := p.hub()
	if err != nil {
		return nil, err
	}
	var j queue.Job
	if err := c.Call(ctx, "/api/job", hub.JobReq{ID: in.ID}, &j); err != nil {
		return nil, err
	}
	conf, err := agent.Load(p.dir)
	if err != nil {
		return nil, err
	}
	path := j.Path
	if in.What == "out" {
		path = j.Out
	}
	if j.Source != conf.Device {
		return nil, errors.New("файл лежит на другом ПК")
	}
	if !intake.IsVideo(path) && !(in.What == "out" && strings.HasSuffix(path, ".srt")) || !fsx.Inside(path, conf.Roots) {
		return nil, errors.New("папка не разрешена на этом ПК")
	}
	if in.How == "dir" {
		return none{}, proc.Open(filepath.Dir(path))
	}
	if _, err := os.Stat(path); err != nil {
		return nil, errors.New("файла на месте нет")
	}
	if in.How == "show" {
		return none{}, proc.Show(path)
	}
	return none{}, proc.Open(path)
}

// Folder — папка с видео.
type Folder struct {
	Path string `json:"path"`
	N    int    `json:"n"`
	Size int64  `json:"size"`
	Done int    `json:"done"`
	Off  bool   `json:"off,omitempty"`
}

type scanState struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	Root   string    `json:"root"`
	At     time.Time `json:"at,omitzero"`
	Busy   bool      `json:"busy"`
	Seen   int       `json:"seen"` // папок и файлов просмотрено
	Error  string    `json:"error,omitempty"`
	List   []Folder  `json:"list"`
}

func (p *Panel) scanFile() string { return filepath.Join(p.dir, "scan.json") }

// folders отдаёт последний результат, в том числе от прошлого запуска.
func (p *Panel) folders() any {
	s := &p.scan
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.List == nil {
		if b, err := os.ReadFile(p.scanFile()); err == nil {
			json.Unmarshal(b, s)
			s.Busy = false
		}
	}
	x, l := p.prefs(), make([]Folder, len(s.List))
	copy(l, s.List)
	for i := range l {
		l[i].Off = x.excluded(l[i].Path)
	}
	return map[string]any{"root": s.Root, "at": s.At, "busy": s.Busy, "seen": s.Seen, "error": s.Error, "list": l}
}

func (p *Panel) startScan(root string) error {
	root, err := filepath.Abs(strings.TrimSpace(root))
	if err != nil {
		return err
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return errors.New("такой папки нет")
	}
	x := p.prefs()
	x.Root = root
	if err := p.savePrefs(x); err != nil {
		return err
	}
	s := &p.scan
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel, s.Busy, s.Seen, s.Error = cancel, true, 0, ""
	go func() {
		m := map[string]*Folder{}
		err := intake.Walk(ctx, root, nil, func(f string, st fs.FileInfo, err error) {
			if err != nil || st.Size() < 1024 || strings.HasSuffix(strings.ToLower(strings.TrimSuffix(f, filepath.Ext(f))), ".compressed") {
				return
			}
			d := filepath.Dir(f)
			x := m[d]
			if x == nil {
				x = &Folder{Path: d}
				m[d] = x
			}
			x.N++
			x.Size += st.Size()
			if intake.Ready(f) != "" {
				x.Done++
			}
			s.mu.Lock()
			if ctx.Err() == nil {
				s.Seen++
			}
			s.mu.Unlock()
		})
		if ctx.Err() != nil {
			return // начали новый поиск
		}
		l := make([]Folder, 0, len(m))
		for _, f := range m {
			l = append(l, *f)
		}
		sort.Slice(l, func(i, j int) bool { return l[i].Path < l[j].Path })
		s.mu.Lock()
		defer s.mu.Unlock()
		s.Busy, s.List, s.Root, s.At = false, slices.Clip(l), root, time.Now()
		if err != nil {
			s.Error = err.Error()
			return
		}
		if b, err := json.Marshal(map[string]any{"root": root, "at": s.At, "list": l}); err == nil {
			fsx.WriteFile(p.scanFile(), b)
		}
	}()
	return nil
}
