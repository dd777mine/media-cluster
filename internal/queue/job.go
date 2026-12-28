// Пакет queue: задачи, аренда и все переходы между состояниями.
// Состояние меняется только здесь и только после записи в журнал.
package queue

import (
	"encoding/json"
	"errors"
	"time"
)

// Status — состояние задачи.
type Status string

const (
	Hold    Status = "hold"    // ждёт старта
	Queued  Status = "queued"  // возьмёт первая свободная карта
	Leased  Status = "leased"  // считается
	Deliver Status = "deliver" // результат на hub, едет к оригиналу
	Done    Status = "done"
	Stopped Status = "stopped"
	Failed  Status = "failed" // нужно внимание
)

// Class — вид неудачи. От него зависит, что делать дальше.
type Class string

const (
	Busy   Class = "busy"   // занята память, мало места: подождать, файл не виноват
	File   Class = "file"   // не вышло обработать файл
	Source Class = "source" // исходник пропал
	Broken Class = "broken" // исходник битый: повторять бесполезно
)

// Lease — кто и до какого времени держит задачу.
type Lease struct {
	Device string    `json:"device"`
	Card   string    `json:"card"`
	Until  time.Time `json:"until"`
	At     time.Time `json:"at,omitzero"` // когда начал
}

// Report — отчёт исполнителя о проверенном результате.
type Report struct {
	Size int64           `json:"size"`
	SHA  string          `json:"sha"` // sha256 результата
	Info json.RawMessage `json:"info,omitempty"`
}

// Job — задача. Настройки (Params) фиксируются при добавлении.
type Job struct {
	ID       string          `json:"id"`
	Seq      uint64          `json:"seq"`
	Owner    string          `json:"owner"`  // участник
	Source   string          `json:"source"` // ПК, где лежит оригинал
	Kind     string          `json:"kind"`
	Path     string          `json:"path"`
	Out      string          `json:"out"`
	Size     int64           `json:"size"`
	MTime    int64           `json:"mtime"` // unix, нс
	Params   json.RawMessage `json:"params,omitempty"`
	Status   Status          `json:"status"`
	Prio     int             `json:"prio,omitempty"`
	Token    uint64          `json:"token,omitempty"` // растёт с каждой арендой: отсекает опоздавших
	Lease    *Lease          `json:"lease,omitempty"`
	SrcVer   int             `json:"src_ver,omitempty"` // растёт, когда оригинал изменился
	SrcSHA   string          `json:"src_sha,omitempty"` // копия оригинала лежит на hub
	Fails    map[string]int  `json:"fails,omitempty"`   // неудачи по ПК
	Lost     int             `json:"lost,omitempty"`    // сколько раз исполнитель пропал
	Error    string          `json:"error,omitempty"`
	Seen     bool            `json:"seen,omitempty"` // человек видел замечание и согласен
	Prev     string          `json:"prev,omitempty"` // наш прежний результат: только его можно заменить
	Result   *Report         `json:"result,omitempty"`
	By       *Lease          `json:"by,omitempty"` // кто посчитал
	Added    time.Time       `json:"added"`
	Finished time.Time       `json:"finished,omitzero"`
}

// Active: задача ещё в работе или ждёт её.
func (j Job) Active() bool {
	return j.Status == Hold || j.Status == Queued || j.Status == Leased || j.Status == Deliver
}

// New — запрос на добавление.
type New struct {
	Kind   string          `json:"kind"`
	Path   string          `json:"path"`
	Out    string          `json:"out"`
	Size   int64           `json:"size"`
	MTime  int64           `json:"mtime"`
	Params json.RawMessage `json:"params,omitempty"`
}

// Added — судьба одного добавленного файла.
type Added struct {
	ID   string `json:"id,omitempty"`
	Skip string `json:"skip,omitempty"` // почему не добавлен
}

// Progress — живые числа. В журнал не пишутся.
type Progress struct {
	Stage   string  `json:"stage,omitempty"`
	Percent float64 `json:"pct"`
	FPS     float64 `json:"fps,omitempty"` // средний
	Now     float64 `json:"now,omitempty"` // сейчас
	Speed   float64 `json:"speed,omitempty"`
	ETA     float64 `json:"eta,omitempty"` // секунд
	Bytes   int64   `json:"bytes,omitempty"`
}

// Held — задача, которую агент держит прямо сейчас.
type Held struct {
	ID       string   `json:"id"`
	Token    uint64   `json:"token"`
	Progress Progress `json:"progress"`
}

// Orders — что hub просит сделать ПК.
type Orders struct {
	Cancel  []string `json:"cancel,omitempty"`  // бросить: задачу отменили или отдали другому
	Upload  []Job    `json:"upload,omitempty"`  // отправить оригинал на hub
	Deliver []Job    `json:"deliver,omitempty"` // забрать готовый результат
	Freeze  []string `json:"freeze,omitempty"`  // замереть, не бросая
}

// View — задача вместе с живыми данными, для панели.
type View struct {
	Job
	Progress *Progress `json:"progress,omitempty"`
	Want     bool      `json:"want,omitempty"` // оригинал едет на hub
}

var (
	ErrStale  = errors.New("задача уже не твоя: отменена или передана другому ПК")
	ErrAbsent = errors.New("задача не найдена")
	ErrBad    = errors.New("неверный запрос")
)

const (
	LeaseTime  = 60 * time.Second // столько ПК может молчать
	retryAfter = 2 * time.Minute  // не брать тот же файл сразу после неудачи
	maxLost    = 5                // файл, на котором ПК пропадают раз за разом
	maxFails   = 3
)
