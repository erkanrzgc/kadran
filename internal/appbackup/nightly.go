package appbackup

import (
	"context"
	"hash/fnv"
	"log/slog"
	"time"

	"github.com/erkanrzgc/kadran/internal/alarm"
	"github.com/erkanrzgc/kadran/internal/store"
)

func scheduled(id string, now time.Time) time.Time {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	y, m, d := now.UTC().Date()
	return time.Date(y, m, d, 3, int(h.Sum32()%120), 0, 0, time.UTC)
}

func (m *Manager) Nightly(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	attempts := map[string]time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			apps, err := m.Store.ListApps(ctx)
			if err != nil {
				slog.Warn("cannot list apps for daily backups", "error", err)
				continue
			}
			for _, a := range apps {
				if !a.DailyBackup {
					delete(attempts, a.ID)
					m.Alarms.Clear(ctx, alarm.KindAppBackup+":"+a.ID)
					continue
				}
				if err := m.visit(ctx, a.ID, attempts); err != nil {
					slog.Warn("daily app backup", "app", a.ID, "error", err)
				}
			}
		}
	}
}

func (m *Manager) visit(ctx context.Context, id string, attempts map[string]time.Time) error {
	unlock, err := m.Coordinator.Acquire(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	a, err := m.Store.GetApp(ctx, id)
	if err != nil || !a.DailyBackup {
		return err
	}
	list, err := m.Store.ListAppBackups(ctx, id)
	if err != nil {
		return err
	}
	// Yedek adı saniyeye kadar taşır: deneme anı da öyle karşılaştırılır.
	now := time.Now().UTC().Truncate(time.Second)
	due, last := dailyState(id, now, list)
	if due && now.Sub(attempts[id]) >= 15*time.Minute {
		attempts[id] = now
		if _, err = m.run(ctx, id, "daily", "", nil); err == nil {
			return nil
		}
	}
	key := alarm.KindAppBackup + ":" + id
	if overdue(now, last, a.UpdatedAt, attempts[id]) {
		m.Alarms.Raise(ctx, store.Alarm{ID: key, Kind: alarm.KindAppBackup, Target: id,
			Severity: store.SeverityCritical, Since: now, Detail: "Missing or overdue app backup. Check with kadran app backups " + id})
	} else {
		m.Alarms.Clear(ctx, key)
	}
	return err
}

// Kesinti ürettiği için kaçırılan yedek gündüz alınmaz.
func dailyState(id string, now time.Time, list []store.AppBackup) (due bool, last time.Time) {
	at := scheduled(id, now)
	due = !now.Before(at) && now.UTC().Hour() < 5
	for _, b := range list {
		taken, err := (store.DatabaseBackup{Name: b.Name}).TakenAt()
		if err != nil || taken.After(now) {
			continue
		}
		if taken.After(last) {
			last = taken
		}
		if b.Kind == "daily" && !taken.Before(at) {
			due = false
		}
	}
	return due, last
}

// overdue: son deneme yedek bırakmadı ya da son yedek 26 saati geçti. Süre,
// gece yedeği yeni açılmışsa ayarın değiştiği andan sayılır.
func overdue(now, last, changed, attempt time.Time) bool {
	if attempt.After(last) {
		return true
	}
	if changed.After(last) {
		last = changed
	}
	return now.Sub(last) > 26*time.Hour
}
