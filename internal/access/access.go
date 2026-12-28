// Пакет access: участники, устройства, группы ПК, приглашения и правила доступа.
package access

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"mediacluster/internal/journal"
)

// Member — человек или отдельный ПК.
type Member struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Owner   bool     `json:"owner,omitempty"`
	Off     bool     `json:"off,omitempty"`
	ToAll   bool     `json:"to_all,omitempty"`
	Groups  []string `json:"groups,omitempty"`  // куда может отправлять: группы
	Devices []string `json:"devices,omitempty"` // куда может отправлять: отдельные ПК
	SeeAll  bool     `json:"see_all,omitempty"` // видит чужие файлы
	Control bool     `json:"control,omitempty"` // управляет чужими ПК и задачами
}

// Device — устройство с собственным ключом.
type Device struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Member string            `json:"member"`
	Key    ed25519.PublicKey `json:"key"`
	OS     string            `json:"os"`
	Off    bool              `json:"off,omitempty"`
	Added  time.Time         `json:"added"`
	Web    string            `json:"web,omitempty"` // хеш ключа браузера: такое устройство только смотрит и управляет
}

// Group — именованный набор ПК.
type Group struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Devices []string `json:"devices"`
}

// Invite — приглашение. Сам код не хранится, только его хеш.
type Invite struct {
	Hash    string    `json:"hash"`
	Member  string    `json:"member"`
	Expires time.Time `json:"expires"`
	Left    int       `json:"left"`
}

// Понятные причины отказа.
var (
	ErrInvite  = errors.New("приглашение не подходит: истекло, использовано или отозвано")
	ErrUnknown = errors.New("устройство не подключено к кластеру")
	ErrOff     = errors.New("доступ отключён владельцем")
	ErrDenied  = errors.New("недостаточно прав")
	ErrAbsent  = errors.New("не найдено")
)

// Book — книга доступа. Безопасна для одновременного использования.
type Book struct {
	mu      sync.RWMutex
	j       *journal.Journal
	members map[string]Member
	devices map[string]Device
	groups  map[string]Group
	invites map[string]Invite
}

// New создаёт пустую книгу. Журнал подключается после чтения состояния.
func New() *Book {
	return &Book{members: map[string]Member{}, devices: map[string]Device{}, groups: map[string]Group{}, invites: map[string]Invite{}}
}

// Attach подключает журнал для новых записей.
func (b *Book) Attach(j *journal.Journal) { b.j = j }

// Apply восстанавливает запись. false — запись не относится к доступу.
func (b *Book) Apply(c journal.Change) (bool, error) {
	switch c.Kind {
	case "member":
		return true, applyTo(b.members, c)
	case "device":
		return true, applyTo(b.devices, c)
	case "group":
		return true, applyTo(b.groups, c)
	case "invite":
		return true, applyTo(b.invites, c)
	}
	return false, nil
}

func applyTo[T any](m map[string]T, c journal.Change) error {
	if c.Data == nil {
		delete(m, c.ID)
		return nil
	}
	var v T
	if err := json.Unmarshal(c.Data, &v); err != nil {
		return err
	}
	m[c.ID] = v
	return nil
}

// Freeze держит книгу неизменной, пока идёт снимок.
func (b *Book) Freeze(f func(dump func(func(journal.Change) error) error) error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return f(b.dump)
}

func (b *Book) dump(y func(journal.Change) error) error {
	return errors.Join(dump("member", b.members, y), dump("device", b.devices, y), dump("group", b.groups, y), dump("invite", b.invites, y))
}

func dump[T any](kind string, m map[string]T, y func(journal.Change) error) error {
	for id, v := range m {
		c, err := journal.Put(kind, id, v)
		if err == nil {
			err = y(c)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// commit сначала пишет на диск и только потом меняет память.
func (b *Book) commit(cs ...journal.Change) error {
	if err := b.j.Commit(cs...); err != nil {
		return err
	}
	for _, c := range cs {
		if _, err := b.Apply(c); err != nil {
			return err
		}
	}
	return nil
}

func (b *Book) put(kind, id string, v any) error {
	c, err := journal.Put(kind, id, v)
	if err != nil {
		return err
	}
	return b.commit(c)
}

// NewID возвращает случайный короткий номер.
func NewID() string {
	var r [8]byte
	rand.Read(r[:])
	return hex.EncodeToString(r[:])
}

func hashCode(code string) string {
	code = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))
	h := sha256.Sum256([]byte(code))
	return hex.EncodeToString(h[:])
}

// HasOwner сообщает, есть ли владелец хотя бы с одним устройством.
func (b *Book) HasOwner() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, d := range b.devices {
		if b.members[d.Member].Owner {
			return true
		}
	}
	return false
}

// EnsureOwner создаёт участника-владельца при первом запуске.
func (b *Book) EnsureOwner() (Member, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, m := range b.members {
		if m.Owner {
			return m, nil
		}
	}
	m := Member{ID: NewID(), Name: "Владелец", Owner: true}
	return m, b.put("member", m.ID, m)
}

// Forever — ссылка без срока: действует, пока её не отзовут.
const Forever = 100 * 365 * 24 * time.Hour

// Invite выдаёт одноразовый код участнику.
func (b *Book) Invite(member string, ttl time.Duration, uses int, now time.Time) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.members[member]; !ok {
		return "", ErrAbsent
	}
	if ttl <= 0 || ttl > 30*24*time.Hour && ttl != Forever || uses < 1 || uses > 100 {
		return "", errors.New("срок до 30 дней или навсегда, от 1 до 100 ПК")
	}
	var r [10]byte
	rand.Read(r[:])
	code := base32.StdEncoding.EncodeToString(r[:]) // 80 случайных бит
	iv := Invite{Hash: hashCode(code), Member: member, Expires: now.Add(ttl), Left: uses}
	var cs []journal.Change
	for h, old := range b.invites { // заодно убираем истёкшие
		if now.After(old.Expires) {
			cs = append(cs, journal.Del("invite", h))
		}
	}
	c, err := journal.Put("invite", iv.Hash, iv)
	if err != nil {
		return "", err
	}
	if err := b.commit(append(cs, c)...); err != nil {
		return "", err
	}
	return code[:4] + "-" + code[4:8] + "-" + code[8:12] + "-" + code[12:], nil
}

// ValidInvite: код действует. Использование при этом не тратится.
func (b *Book) ValidInvite(code string, now time.Time) bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	iv, ok := b.invites[hashCode(code)]
	return ok && iv.Left > 0 && !now.After(iv.Expires) && b.members[iv.Member].ID != "" && !b.members[iv.Member].Off
}

// RevokeInvites отзывает все приглашения участника.
func (b *Book) RevokeInvites(member string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	var cs []journal.Change
	for h, iv := range b.invites {
		if iv.Member == member {
			cs = append(cs, journal.Del("invite", h))
		}
	}
	if len(cs) == 0 {
		return nil
	}
	return b.commit(cs...)
}

// Join подключает устройство по коду. Повтор с тем же ключом безопасен:
// ответ мог потеряться по дороге, второе приглашение не тратится.
func (b *Book) Join(code, name, osName string, key ed25519.PublicKey, now time.Time) (Device, error) {
	if len(key) != ed25519.PublicKeySize {
		return Device{}, errors.New("неверный ключ устройства")
	}
	return b.join(code, name, osName, key, "", now)
}

// JoinWeb подключает браузер и возвращает его ключ. Ключ не хранится, только хеш.
func (b *Book) JoinWeb(code, name string, now time.Time) (string, error) {
	var r [32]byte
	rand.Read(r[:])
	token := hex.EncodeToString(r[:])
	_, err := b.join(code, name, "browser", nil, hashWeb(token), now)
	return token, err
}

func hashWeb(token string) string { h := sha256.Sum256([]byte(token)); return hex.EncodeToString(h[:]) }

// Web находит устройство по ключу браузера.
func (b *Book) Web(token string) (Who, error) {
	if len(token) != 64 {
		return Who{}, ErrUnknown
	}
	h := hashWeb(token)
	b.mu.RLock()
	id := ""
	for _, d := range b.devices {
		if d.Web != "" && subtle.ConstantTimeCompare([]byte(d.Web), []byte(h)) == 1 {
			id = d.ID
		}
	}
	b.mu.RUnlock()
	return b.Identify(id)
}

func (b *Book) join(code, name, osName string, key ed25519.PublicKey, web string, now time.Time) (Device, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return Device{}, errors.New("неверное имя устройства")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, d := range b.devices {
		if web == "" && d.Key.Equal(key) {
			if d.Off || b.members[d.Member].Off {
				return Device{}, ErrOff
			}
			return d, nil
		}
	}
	h := hashCode(code)
	iv, ok := b.invites[h]
	if !ok || iv.Left < 1 || now.After(iv.Expires) || b.members[iv.Member].Off || b.members[iv.Member].ID == "" {
		return Device{}, ErrInvite
	}
	base := name
	for i := 2; b.nameTaken(name); i++ {
		name = fmt.Sprintf("%s (%d)", base, i)
	}
	d := Device{ID: NewID(), Name: name, Member: iv.Member, Key: key, OS: osName, Added: now, Web: web}
	dc, err := journal.Put("device", d.ID, d)
	if err != nil {
		return d, err
	}
	iv.Left--
	ic := journal.Del("invite", h)
	if iv.Left > 0 {
		if ic, err = journal.Put("invite", h, iv); err != nil {
			return d, err
		}
	}
	return d, b.commit(dc, ic)
}

func (b *Book) nameTaken(n string) bool {
	for _, d := range b.devices {
		if strings.EqualFold(d.Name, n) {
			return true
		}
	}
	return false
}

// Who — кто обращается: устройство и его участник.
type Who struct {
	Device Device
	Member Member
}

// Identify находит действующее устройство.
func (b *Book) Identify(device string) (Who, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	d, ok := b.devices[device]
	if !ok {
		return Who{}, ErrUnknown
	}
	m := b.members[d.Member]
	if d.Off || m.Off || m.ID == "" {
		return Who{}, ErrOff
	}
	return Who{d, m}, nil
}

// CanSend: можно ли считать задачи участника на этом ПК. Единственное место,
// где решается этот вопрос.
func (b *Book) CanSend(member, device string) bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.canSend(member, device)
}

func (b *Book) canSend(member, device string) bool {
	m, ok := b.members[member]
	d, ok2 := b.devices[device]
	if !ok || !ok2 || d.Web != "" || m.Off || d.Off || b.members[d.Member].Off {
		return false
	}
	if m.Owner || m.ToAll || slices.Contains(m.Devices, device) {
		return true
	}
	for _, g := range m.Groups {
		if slices.Contains(b.groups[g].Devices, device) {
			return true
		}
	}
	return false
}

// CanSubmit: есть ли хоть один ПК, куда участник может отправлять.
func (b *Book) CanSubmit(member string) bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for id := range b.devices {
		if b.canSend(member, id) {
			return true
		}
	}
	return false
}

// SaveMember создаёт или меняет участника. Владельца так не создать и не снять.
func (b *Book) SaveMember(m Member) (Member, error) {
	m.Name = strings.TrimSpace(m.Name)
	if m.Name == "" || len(m.Name) > 100 {
		return m, errors.New("укажи имя")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if m.ID == "" {
		m.ID, m.Owner = NewID(), false
	} else {
		old, ok := b.members[m.ID]
		if !ok {
			return m, ErrAbsent
		}
		m.Owner = old.Owner
		if m.Owner && m.Off {
			return m, errors.New("владельца нельзя отключить")
		}
	}
	for _, d := range m.Devices {
		if _, ok := b.devices[d]; !ok {
			return m, fmt.Errorf("ПК %s: %w", d, ErrAbsent)
		}
	}
	for _, g := range m.Groups {
		if _, ok := b.groups[g]; !ok {
			return m, fmt.Errorf("группа %s: %w", g, ErrAbsent)
		}
	}
	return m, b.put("member", m.ID, m)
}

// SaveGroup создаёт или меняет группу ПК.
func (b *Book) SaveGroup(g Group) (Group, error) {
	g.Name = strings.TrimSpace(g.Name)
	if g.Name == "" {
		return g, errors.New("укажи имя группы")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if g.ID == "" {
		g.ID = NewID()
	} else if _, ok := b.groups[g.ID]; !ok {
		return g, ErrAbsent
	}
	for _, d := range g.Devices {
		if _, ok := b.devices[d]; !ok {
			return g, fmt.Errorf("ПК %s: %w", d, ErrAbsent)
		}
	}
	return g, b.put("group", g.ID, g)
}

// SetDevice меняет имя и состояние устройства.
func (b *Book) SetDevice(id, name string, off bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	d, ok := b.devices[id]
	if !ok {
		return ErrAbsent
	}
	if off && b.members[d.Member].Owner {
		n := 0
		for _, o := range b.devices {
			if !o.Off && b.members[o.Member].Owner {
				n++
			}
		}
		if n < 2 {
			return errors.New("это последнее устройство владельца: управлять кластером станет некому")
		}
	}
	if name = strings.TrimSpace(name); name != "" {
		d.Name = name
	}
	d.Off = off
	return b.put("device", id, d)
}

// List отдаёт копии для панели в постоянном порядке.
func (b *Book) List() (ms []Member, ds []Device, gs []Group) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, m := range b.members {
		ms = append(ms, m)
	}
	for _, d := range b.devices {
		ds = append(ds, d)
	}
	for _, g := range b.groups {
		gs = append(gs, g)
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].Name+ms[i].ID < ms[j].Name+ms[j].ID })
	sort.Slice(ds, func(i, j int) bool {
		if !ds[i].Added.Equal(ds[j].Added) {
			return ds[i].Added.Before(ds[j].Added)
		}
		return ds[i].ID < ds[j].ID
	})
	sort.Slice(gs, func(i, j int) bool { return gs[i].Name+gs[i].ID < gs[j].Name+gs[j].ID })
	return
}
