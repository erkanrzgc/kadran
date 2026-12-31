// Package notify, yeni alarmları Windows bildirimine çevirir (K-179).
//
// Alarmı sunucu bulur; burası yalnız sorar ve farkı söyler. Kadran kapalıyken
// ya da sunucuya giriş süresi dolmuşken alarm okunamaz, bildirim de gelmez.
package notify

import (
	"context"
	"sync"
	"time"
)

// Every, iki yoklama arası.
const Every = 60 * time.Second

// Server, yoklanacak kayıtlı sunucu.
type Server struct{ Name, Target string }

// Alarm, sunucunun bildirdiği açık alarmın kullanılan alanları.
type Alarm struct {
	ID, Kind, Target string
	// Since, açıldığı an. Düzelip yeniden açılan alarm aynı ID'yi taşır, Since'i değişir.
	Since    string `json:"since_unix"`
	Severity string `json:"severity"`
}

type opening struct{ id, since string }

// Deps, izleyicinin dışarıdan aldıkları.
type Deps struct {
	Rules    func() Rules
	Language func() string
	Servers  func() ([]Server, error)
	Alarms   func(ctx context.Context, target string) ([]Alarm, error)
	Show     func(title, body string) error
	Warn     func(string)
	// Now, saat kaynağı; nil ise time.Now.
	Now func() time.Time
}

// Watcher, sunucu başına en son okunan açık alarmları tutar.
type Watcher struct {
	deps Deps
	seen map[string]map[opening]bool
}

// New, izleyiciyi kurar.
func New(deps Deps) *Watcher {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &Watcher{deps: deps, seen: map[string]map[opening]bool{}}
}

// Run, ctx bitene dek dakikada bir yoklar.
func (w *Watcher) Run(ctx context.Context) {
	tick := time.NewTicker(Every)
	defer tick.Stop()
	for {
		w.Round(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

type reading struct {
	server Server
	alarms []Alarm
	err    error
}

// Round, bir tur. Bir sunucunun ilk iyi okuması yalnız başlangıç noktasıdır:
// Kadran açılırken zaten açık olan alarm bildirilmez. Düşen okuma başlangıç
// noktasını silmez. Turda ne bulunursa bulunsun tek bildirim çıkar.
//
// Kapatılan türün alarmı görülmüş sayılır. Sessiz saatte bekletilen alarm
// sayılmaz: saat bitince hâlâ açıksa o zaman bildirilir.
func (w *Watcher) Round(ctx context.Context) {
	if !w.deps.Rules().Enabled {
		// Yeniden açılınca o ana dek birikenler bildirim yağdırmasın.
		clear(w.seen)
		return
	}
	servers, err := w.deps.Servers()
	if err != nil {
		return
	}
	listed := make(map[string]bool, len(servers))
	fresh := []found{}
	readings := w.read(ctx, servers)
	// Seçimler okumadan sonra alınır: okuma sürerken kapatıldıysa bildirim çıkmaz.
	rules, at := w.deps.Rules(), w.deps.Now()
	for _, r := range readings {
		listed[r.server.Target] = true
		if r.err != nil {
			continue
		}
		before, known := w.seen[r.server.Target]
		now := make(map[opening]bool, len(r.alarms))
		for _, a := range r.alarms {
			key := opening{a.ID, a.Since}
			isNew := known && !before[key]
			if isNew && !rules.muted(a) && rules.waits(a, at) {
				continue
			}
			now[key] = true
			if isNew && !rules.muted(a) {
				fresh = append(fresh, found{server: r.server.Name, alarm: a})
			}
		}
		w.seen[r.server.Target] = now
	}
	for target := range w.seen {
		if !listed[target] {
			delete(w.seen, target)
		}
	}
	if len(fresh) == 0 || ctx.Err() != nil || !rules.Enabled {
		return
	}
	title, body := message(w.deps.Language(), fresh)
	if err := w.deps.Show(title, body); err != nil {
		w.deps.Warn(err.Error())
	}
}

// read, sunucuları aynı anda okur: yanıt vermeyen biri ötekileri bekletmesin.
func (w *Watcher) read(ctx context.Context, servers []Server) []reading {
	out := make([]reading, len(servers))
	var wg sync.WaitGroup
	for i, s := range servers {
		wg.Go(func() {
			alarms, err := w.deps.Alarms(ctx, s.Target)
			out[i] = reading{server: s, alarms: alarms, err: err}
		})
	}
	wg.Wait()
	return out
}
