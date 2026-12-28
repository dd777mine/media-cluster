package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mediacluster/internal/blob"
	"mediacluster/internal/fsx"
	"mediacluster/internal/hub"
	"mediacluster/internal/queue"
	"mediacluster/internal/release"
	"mediacluster/internal/wire"
)

// Runner выполняет один вид работы: читает in, пишет и проверяет out.
type Runner interface {
	Run(ctx context.Context, j queue.Job, in, out string, progress func(queue.Progress)) (json.RawMessage, error)
}

// Fault — неудача с указанием, чья это вина.
type Fault struct {
	Class queue.Class
	Err   error
}

func (f Fault) Error() string { return f.Err.Error() }
func (f Fault) Unwrap() error { return f.Err }

// Card — видеокарта и работы, которые она умеет.
type Card struct {
	Name    string // понятное и постоянное имя, по нему hub различает карты ПК
	Runners map[string]Runner
	Stat    func(context.Context) hub.CardLive // датчики, может отсутствовать
}

// Options — настройки агента.
type Options struct {
	Dir   string
	Cards []Card
	Beat  time.Duration // как часто отмечаться у hub
	Pause time.Duration // первая пауза между повторами
	Note  string        // что мешает считать, видно на экране «Устройства»
	// Drain: закончить текущие файлы, новых не брать и выйти.
	Drain <-chan struct{}
}

type task struct {
	job    queue.Job
	frozen atomic.Bool
	cancel context.CancelCauseFunc
	prog   queue.Progress
}

// Agent — работающая программа на ПК.
type Agent struct {
	opt     Options
	conf    Config
	c       *wire.Client
	mu      sync.Mutex
	held    map[string]*task
	busy    map[string]bool // идущие отправки и доставки
	bg      sync.WaitGroup
	live    atomic.Pointer[hub.Live]
	offline atomic.Bool
	tried   map[string]bool // свои задачи, посчитанные без главного ПК
}

var errDropped = errors.New("задача отменена или передана другому ПК")

func New(o Options) (*Agent, error) {
	if o.Beat == 0 {
		o.Beat = 3 * time.Second
	}
	if o.Pause == 0 {
		o.Pause = time.Second
	}
	conf, err := Load(o.Dir)
	if err != nil {
		return nil, err
	}
	c, err := conf.Client(o.Dir)
	if err != nil {
		return nil, err
	}
	a := &Agent{opt: o, conf: conf, c: c, held: map[string]*task{}, busy: map[string]bool{}, tried: map[string]bool{}}
	for _, d := range []string{"work", "outbox", "parts"} {
		if err := os.MkdirAll(a.path(d), 0o700); err != nil {
			return nil, err
		}
	}
	return a, nil
}

func (a *Agent) path(p ...string) string { return filepath.Join(append([]string{a.opt.Dir}, p...)...) }

// Run работает до отмены ctx.
func (a *Agent) Run(ctx context.Context) error {
	unlock, err := fsx.Lock(a.path("agent.lock"))
	for i := 0; err != nil && i < 5; i++ { // окно могло на миг проверять, запущен ли агент
		sleep(ctx, 100*time.Millisecond)
		unlock, err = fsx.Lock(a.path("agent.lock"))
	}
	if err != nil {
		return errors.New("агент на этом ПК уже запущен")
	}
	defer unlock()
	a.tidy()
	all, stop := context.WithCancel(ctx)
	defer stop()
	take, enough := context.WithCancel(ctx) // пока жив, карты берут новые файлы
	defer enough()
	go func() {
		select {
		case <-a.opt.Drain:
			enough()
		case <-take.Done():
		}
	}()
	ctx = all
	var wg, cards sync.WaitGroup
	for _, card := range a.opt.Cards {
		cards.Go(func() { a.card(ctx, take, card) })
	}
	wg.Go(func() {
		<-take.Done()
		cards.Wait()
		stop()
	})
	wg.Go(func() { a.watch(ctx) })
	wg.Go(func() { a.beat(ctx) })
	wg.Go(func() { a.flush(ctx) })
	wg.Go(func() { a.remember(ctx) })
	wg.Wait()
	a.bg.Wait()
	return nil
}

// tidy убирает за прошлым запуском только то, что создала сама программа.
func (a *Agent) tidy() {
	es, _ := os.ReadDir(a.path("parts"))
	for _, e := range es {
		if _, err := os.Stat(a.path("outbox", e.Name()+".json")); err == nil {
			continue // готовый результат ещё не поставлен на место
		}
		if b, err := os.ReadFile(a.path("parts", e.Name())); err == nil && strings.HasSuffix(string(b), ".mc-part") {
			os.Remove(string(b))
		}
		os.Remove(a.path("parts", e.Name()))
	}
	es, _ = os.ReadDir(a.path("work"))
	for _, e := range es {
		os.RemoveAll(a.path("work", e.Name()))
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// retry повторяет до ответа hub по существу. Нет связи — ждём сколько нужно.
func (a *Agent) retry(ctx context.Context, f func() error) error {
	d := a.opt.Pause
	for {
		err := f()
		if err == nil || final(err) {
			return err
		}
		if !sleep(ctx, d) {
			return context.Cause(ctx)
		}
		d = min(d*2, 30*time.Second)
	}
}

type frozenKey struct{}

// WithFreeze связывает работу с признаком паузы.
func WithFreeze(ctx context.Context, b *atomic.Bool) context.Context {
	return context.WithValue(ctx, frozenKey{}, b)
}

// Frozen сообщает исполнителю, что работу попросили приостановить.
func Frozen(ctx context.Context) bool {
	b, _ := ctx.Value(frozenKey{}).(*atomic.Bool)
	return b != nil && b.Load()
}

// watch обновляет сведения о картах. Датчики опрашиваем редко: это запуск отдельной программы.
func (a *Agent) watch(ctx context.Context) {
	for {
		l := hub.Live{Version: release.Version, Cards: []hub.CardLive{}, Note: a.opt.Note}
		l.Free, _ = fsx.Free(a.opt.Dir)
		for _, c := range a.opt.Cards {
			s := hub.CardLive{}
			if c.Stat != nil {
				s = c.Stat(ctx)
			}
			s.Name = c.Name
			l.Cards = append(l.Cards, s)
		}
		switch s := release.LoadState(a.opt.Dir); s.State {
		case release.Failed:
			l.Failed, l.Again = s.Version, s.Again
		default:
			l.Update = s.State
		}
		a.live.Store(&l)
		if !sleep(ctx, 15*time.Second) {
			return
		}
	}
}

func (a *Agent) beat(ctx context.Context) {
	quiet, healthy := false, false
	for {
		a.mu.Lock()
		in := hub.SyncReq{Live: a.live.Load()}
		for id, t := range a.held {
			in.Held = append(in.Held, queue.Held{ID: id, Token: t.job.Token, Progress: t.prog})
		}
		a.mu.Unlock()
		var o queue.Orders
		err := a.c.Call(ctx, "/api/sync", in, &o)
		if err != nil && !quiet && ctx.Err() == nil {
			log.Printf("[Media-Cluster] нет связи с hub, продолжаю текущую работу: %v", err)
		}
		if err == nil && quiet {
			log.Printf("[Media-Cluster] связь с hub есть")
		}
		if err == nil && !healthy { // сторож ждёт этой отметки после обновления
			healthy = release.Health{Version: release.Version, Cards: videoCount(a.opt.Cards)}.Save(a.opt.Dir) == nil
		}
		quiet = err != nil
		a.offline.Store(quiet)
		a.mu.Lock()
		for _, id := range o.Cancel {
			if t := a.held[id]; t != nil {
				t.cancel(errDropped)
			}
		}
		if err == nil {
			for id, t := range a.held {
				t.frozen.Store(slices.Contains(o.Freeze, id))
			}
		}
		a.mu.Unlock()
		for _, j := range o.Upload {
			a.once(ctx, "src-"+j.ID, func() error { return a.sendSource(ctx, j) })
		}
		for _, j := range o.Deliver {
			a.once(ctx, "out-"+j.ID, func() error { return a.receive(ctx, j) })
		}
		pause := a.opt.Beat
		if len(in.Held) > 0 { // во время работы пауза и стоп должны доходить быстро
			pause /= 3
		}
		if !sleep(ctx, pause) {
			return
		}
	}
}

// videoCount: проверка обновления считает только видеокарты, не распознавание.
func videoCount(l []Card) (n int) {
	for _, c := range l {
		if c.Runners["video"] != nil || c.Runners["check"] != nil {
			n++
		}
	}
	return n
}

// once запускает поручение в фоне, если оно ещё не идёт.
func (a *Agent) once(ctx context.Context, key string, f func() error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.busy[key] || len(a.busy) >= 4 || ctx.Err() != nil {
		return
	}
	a.busy[key] = true
	a.bg.Go(func() {
		if err := f(); err != nil && ctx.Err() == nil && !errors.Is(err, queue.ErrStale) {
			log.Printf("[Media-Cluster] %s: %v", key, err)
		}
		a.mu.Lock()
		delete(a.busy, key)
		a.mu.Unlock()
	})
}

// allowed: hub не может заставить ПК читать или писать вне разрешённых папок.
func (a *Agent) allowed(j queue.Job) error {
	c, err := Load(a.opt.Dir) // папки могли добавить, пока агент работает
	if err != nil {
		return err
	}
	if !fsx.Inside(j.Path, c.Roots) || !fsx.Inside(j.Out, c.Roots) {
		return errors.New("папка не разрешена на этом ПК")
	}
	return nil
}

// same проверяет, что оригинал тот же, что при добавлении.
func (a *Agent) same(ctx context.Context, j queue.Job) (bool, error) {
	st, err := os.Stat(j.Path)
	if err == nil && st.Mode().IsRegular() && st.Size() == j.Size && st.ModTime().UnixNano() == j.MTime {
		return true, nil
	}
	in := hub.JobReq{ID: j.ID}
	switch {
	case err == nil:
		in.Size, in.MTime = st.Size(), st.ModTime().UnixNano()
	case os.IsNotExist(err):
		in.Missing = true
	default:
		return false, err
	}
	return false, a.retry(ctx, func() error { return a.c.Call(ctx, "/api/source-changed", in, nil) })
}

func (a *Agent) sendSource(ctx context.Context, j queue.Job) error {
	if err := a.allowed(j); err != nil {
		return err
	}
	if ok, err := a.same(ctx, j); !ok {
		return err
	}
	if err := a.upload(ctx, blobURL("src", j.ID, uint64(j.SrcVer)), j.Path); err != nil {
		return err
	}
	sha, _, err := fsx.HashFile(ctx, j.Path)
	if err != nil {
		return err
	}
	if ok, err := a.same(ctx, j); !ok { // меняли, пока отправляли
		return err
	}
	return a.retry(ctx, func() error {
		return a.c.Call(ctx, "/api/source-ready", hub.JobReq{ID: j.ID, Ver: j.SrcVer, SHA: sha}, nil)
	})
}

func partName(j queue.Job) string {
	return filepath.Join(filepath.Dir(j.Out), "."+j.ID+".mc-part")
}

// begin заводит временный файл рядом с результатом и запоминает его для уборки.
func (a *Agent) begin(j queue.Job) (string, error) {
	part := partName(j)
	if err := fsx.WriteFile(a.path("parts", j.ID), []byte(part)); err != nil {
		return "", err
	}
	return part, os.MkdirAll(filepath.Dir(j.Out), 0o755)
}

func (a *Agent) end(j queue.Job) {
	os.Remove(partName(j))
	os.Remove(a.path("parts", j.ID))
}

// receive забирает готовый результат и кладёт его рядом с оригиналом.
func (a *Agent) receive(ctx context.Context, j queue.Job) error {
	if err := a.allowed(j); err != nil {
		return err
	}
	if j.Result == nil {
		return queue.ErrStale
	}
	// Оригинал могли уже удалить руками: тогда результат тем более нужен.
	if _, err := os.Stat(j.Path); !os.IsNotExist(err) {
		if ok, err := a.same(ctx, j); !ok {
			return err
		}
	}
	part, err := a.begin(j)
	if err != nil {
		return err
	}
	if have, _, err := fsx.HashFile(ctx, j.Out); err != nil || have != j.Result.SHA { // уже могли положить до сбоя
		if err := a.download(ctx, blobURL("out", j.ID, j.Token), part, j.Result.SHA, j.Result.Size); err != nil {
			return err
		}
	}
	if err := a.place(ctx, j, part, j.Result.SHA); err != nil {
		if errors.Is(err, fsx.ErrTaken) {
			a.end(j)
			return a.retry(ctx, func() error {
				return a.c.Call(ctx, "/api/deliver-failed", hub.JobReq{ID: j.ID, Token: j.Token, Reason: err.Error()}, nil)
			})
		}
		return err
	}
	a.end(j)
	return a.retry(ctx, func() error {
		return a.c.Call(ctx, "/api/delivered", hub.JobReq{ID: j.ID, Token: j.Token}, nil)
	})
}

// place кладёт результат на место с датой оригинала.
func (a *Agent) place(ctx context.Context, j queue.Job, part, sha string) error {
	if _, err := os.Stat(part); err == nil {
		t := time.Unix(0, j.MTime)
		if err := os.Chtimes(part, t, t); err != nil {
			return err
		}
	}
	// Файл мог на миг занять антивирус или проводник.
	for i := 0; ; i++ {
		err := fsx.Place(ctx, part, j.Out, sha, j.Prev)
		if err == nil || errors.Is(err, fsx.ErrTaken) || os.IsNotExist(err) || i == 5 || !sleep(ctx, a.opt.Pause) {
			return err
		}
	}
}

func (a *Agent) card(ctx, take context.Context, card Card) {
	var kinds []string
	for k := range card.Runners {
		kinds = append(kinds, k)
	}
	d := a.opt.Pause
	for take.Err() == nil {
		// Пока hub не узнал о готовом, он счёл бы эту работу брошенной.
		if es, _ := os.ReadDir(a.path("outbox")); len(es) > 0 && !a.offline.Load() {
			sleep(ctx, a.opt.Pause/4)
			continue
		}
		if a.offline.Load() {
			if j, ok := a.local(kinds); ok {
				a.do(ctx, card, j)
				continue
			}
		}
		var r hub.ClaimResp
		if err := a.c.Call(take, "/api/claim", hub.ClaimReq{Card: card.Name, Kinds: kinds, Wait: 25}, &r); err != nil {
			sleep(take, d)
			d = min(d*2, 30*time.Second)
			continue
		}
		d = a.opt.Pause
		if r.Job != nil {
			a.do(ctx, card, *r.Job)
		} else {
			sleep(ctx, 50*time.Millisecond)
		}
	}
}

func (a *Agent) do(ctx context.Context, card Card, j queue.Job) {
	jctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	t := &task{job: j, cancel: cancel}
	jctx = WithFreeze(jctx, &t.frozen)
	a.mu.Lock()
	a.held[j.ID] = t
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.held, j.ID)
		a.mu.Unlock()
	}()
	err := a.work(jctx, card, t)
	if err == nil || jctx.Err() != nil || errors.Is(err, queue.ErrStale) {
		return // готово, отменено или программа закрывается: аренду hub вернёт сам
	}
	f := Fault{Class: queue.File, Err: err}
	errors.As(err, &f)
	if errors.Is(err, blob.ErrSpace) || errors.Is(err, blob.ErrSum) {
		f.Class = queue.Busy
	}
	log.Printf("[Media-Cluster] %s: %v", j.Path, err)
	if j.Token == 0 {
		return // считали без главного ПК: аренды нет, сообщать нечего
	}
	a.retry(jctx, func() error {
		return a.c.Call(jctx, "/api/fail", hub.JobReq{ID: j.ID, Token: j.Token, Class: f.Class, Reason: err.Error()}, nil)
	})
}

func (a *Agent) work(ctx context.Context, card Card, t *task) error {
	j := t.job
	run := card.Runners[j.Kind]
	if run == nil {
		return Fault{queue.Busy, fmt.Errorf("этот ПК не умеет %q", j.Kind)}
	}
	progress := func(p queue.Progress) {
		a.mu.Lock()
		t.prog = p
		a.mu.Unlock()
	}
	if j.Source == a.conf.Device {
		return a.workOwn(ctx, card.Name, j, run, progress)
	}
	dir := a.path("work", fmt.Sprintf("%s-%d", j.ID, j.Token))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Fault{queue.Busy, err}
	}
	defer os.RemoveAll(dir)
	if free, err := fsx.Free(dir); err == nil && free < 2*j.Size+1<<30 {
		return Fault{queue.Busy, errors.New("мало места на диске исполнителя")}
	}
	// Имя с чужого ПК в путь не пускаем, берём только безопасное расширение.
	in, out := filepath.Join(dir, "in"+safeExt(j.Path)), filepath.Join(dir, "out"+safeExt(j.Out))
	progress(queue.Progress{Stage: "скачивание"})
	if err := a.download(ctx, blobURL("src", j.ID, uint64(j.SrcVer)), in, j.SrcSHA, j.Size); err != nil {
		return err
	}
	info, err := run.Run(ctx, j, in, out, progress)
	if err != nil {
		return err
	}
	progress(queue.Progress{Stage: "отправка", Percent: 100})
	rep, err := report(ctx, out, info)
	if err != nil {
		return err
	}
	for try := 0; ; try++ {
		if err := a.upload(ctx, blobURL("out", j.ID, j.Token), out); err != nil {
			return err
		}
		err := a.retry(ctx, func() error {
			return a.c.Call(ctx, "/api/complete", hub.JobReq{ID: j.ID, Token: j.Token, Report: rep}, nil)
		})
		if !errors.Is(err, blob.ErrSum) || try == 2 {
			return err
		}
	}
}

func safeExt(p string) string {
	e := strings.ToLower(filepath.Ext(p))
	if len(e) < 2 || len(e) > 8 {
		return ".bin"
	}
	for _, c := range e[1:] {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return ".bin"
		}
	}
	return e
}

func report(ctx context.Context, out string, info json.RawMessage) (queue.Report, error) {
	sha, n, err := fsx.HashFile(ctx, out)
	if err == nil && n == 0 {
		err = errors.New("результат пустой")
	}
	return queue.Report{Size: n, SHA: sha, Info: info}, err
}

// letter — готовый результат своего файла, о котором hub ещё не знает.
type letter struct {
	Job    queue.Job    `json:"job"`
	Card   string       `json:"card"`
	Report queue.Report `json:"report"`
}

// workOwn считает свой файл прямо на месте. Готовое не зависит от связи с hub.
func (a *Agent) workOwn(ctx context.Context, card string, j queue.Job, run Runner, progress func(queue.Progress)) error {
	if err := a.allowed(j); err != nil {
		return err
	}
	if ok, err := a.same(ctx, j); !ok {
		return errors.Join(err, queue.ErrStale)
	}
	if _, err := os.Lstat(j.Out); err == nil && j.Prev == "" {
		return fsx.ErrTaken // узнать до сжатия, а не после
	}
	part, err := a.begin(j)
	if err != nil {
		return Fault{queue.Busy, err}
	}
	keep := false
	defer func() {
		if !keep {
			a.end(j)
		}
	}()
	info, err := run.Run(ctx, j, j.Path, part, progress)
	if err != nil {
		return err
	}
	rep, err := report(ctx, part, info)
	if err != nil {
		return err
	}
	if ok, err := a.same(ctx, j); !ok {
		return errors.Join(err, queue.ErrStale)
	}
	b, err := json.Marshal(letter{j, card, rep})
	if err != nil {
		return err
	}
	// Сначала запись о готовности, потом файл на место: после сбоя flush доведёт дело до конца.
	if err := fsx.WriteFile(a.path("outbox", j.ID+".json"), b); err != nil {
		return Fault{queue.Busy, err}
	}
	keep = true
	err = a.settle(ctx, a.path("outbox", j.ID+".json"))
	if err != nil && !final(err) && !errors.Is(err, fsx.ErrTaken) {
		log.Printf("[Media-Cluster] %s готов, сообщу hub позже: %v", j.Path, err)
		return nil
	}
	return err
}

// settle доводит готовый результат: файл на место, сообщение на hub.
func (a *Agent) settle(ctx context.Context, name string) error {
	b, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	var l letter
	if err := json.Unmarshal(b, &l); err != nil {
		return err
	}
	done := func() { a.end(l.Job); os.Remove(name) }
	if err := a.place(ctx, l.Job, partName(l.Job), l.Report.SHA); err != nil {
		if ctx.Err() == nil {
			done()
		}
		return err
	}
	st, err := os.Stat(l.Job.Path)
	in := hub.JobReq{ID: l.Job.ID, Card: l.Card, Size: l.Job.Size, MTime: l.Job.MTime, Report: l.Report}
	if err == nil {
		in.Size, in.MTime = st.Size(), st.ModTime().UnixNano()
	}
	err = a.c.Call(ctx, "/api/complete-own", in, nil)
	if err == nil {
		done()
		return nil
	}
	if final(err) {
		// Задачу отменили или файл уже другой. Свой же ненужный результат убираем.
		if sha, _, e := fsx.HashFile(ctx, l.Job.Out); e == nil && sha == l.Report.SHA && l.Job.Prev == "" {
			os.Remove(l.Job.Out)
		}
		done()
	}
	return err
}

// flush досылает готовое после возвращения связи.
func (a *Agent) flush(ctx context.Context) {
	for {
		es, _ := os.ReadDir(a.path("outbox"))
		for _, e := range es {
			id := strings.TrimSuffix(e.Name(), ".json")
			a.mu.Lock()
			_, now := a.held[id]
			a.mu.Unlock()
			if now || !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			if err := a.settle(ctx, a.path("outbox", e.Name())); err != nil && ctx.Err() == nil && !queue.IsRefusal(err) {
				break
			}
		}
		if !sleep(ctx, 5*a.opt.Pause) {
			return
		}
	}
}
