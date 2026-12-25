package dbsetup

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/store"
)

const (
	// NightlyPoll, zamanlayıcının vakit gelmiş mi diye bakma aralığıdır.
	NightlyPoll = 5 * time.Minute

	// Gece yedeği 22:30 UTC'de. Şifreli disk arşivi (kadran-volume-backup.timer)
	// sunucunun saatiyle 23:30'da koşuyor; saati UTC olan sunucuda dökümlere
	// bir saat kalır.
	nightlyHour   = 22
	nightlyMinute = 30
	// nightlyRetry, düşen bir yedeğin yeniden denenmesi için beklenen süre.
	nightlyRetry = time.Hour
	// backupStale: en yeni yedek bundan eskiyse alarm verilir.
	backupStale = 26 * time.Hour
)

// Alarms, zamanlayıcının kullandığı alarm çağrılarıdır.
type Alarms interface {
	Raise(ctx context.Context, a store.Alarm)
	Clear(ctx context.Context, id string)
}

// BackupAlarmID, uygulamanın Postgres yedeği alarmının kimliğidir.
func BackupAlarmID(appID string) string { return postgres.backupAlarmID(appID) }

// Nightly, bir servisin veritabanlarını her gece yedekler.
type Nightly struct {
	m      *Manager
	alarms Alarms
	// tries, son denemenin bittiği an; başarılı yedek kayıttan okunuyor.
	tries map[string]time.Time
}

// NewNightly, zamanlayıcıyı kurar.
func NewNightly(m *Manager, alarms Alarms) *Nightly {
	return &Nightly{m: m, alarms: alarms, tries: map[string]time.Time{}}
}

// RunNightly, bağlam iptal edilene kadar çalışır. Açılışta hemen bakmaz:
// veritabanları o sırada kalkıyor olabilir.
//
// Bütün servisler tek çağrıda verilir: ayrı döngüler dökümlerini aynı anda
// koştururdu.
func RunNightly(ctx context.Context, progress func(), services ...*Nightly) {
	runEvery(ctx, NightlyPoll, progress, func(ctx context.Context) { tickAll(ctx, services) })
}

// tickAll, servisleri sırayla gezer; sebebi tick'teki ile aynı.
func tickAll(ctx context.Context, services []*Nightly) {
	for _, n := range services {
		n.tick(ctx)
	}
}

// runEvery, tick'i aralıklarla koşturur. Uzun süren bir tick beklenmez, üstüne
// yenisi de başlatılmaz: progress durursa watchdog kadrand'ı öldürürdü.
func runEvery(ctx context.Context, every time.Duration, progress func(), tick func(context.Context)) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	idle := make(chan struct{}, 1)
	idle <- struct{}{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			progress()
		}
		select {
		case <-idle:
			go func() {
				defer func() { idle <- struct{}{} }()
				tick(ctx)
			}()
		default:
		}
	}
}

// tick, vakti gelenleri sırayla yedekler: aynı anda koşan dökümler küçük bir
// sunucunun diskini ve belleğini doldururdu.
func (n *Nightly) tick(ctx context.Context) {
	dbs, err := n.m.store.ReadyDatabases(ctx)
	if err != nil {
		slog.Warn("nightly backup: databases could not be read", "error", err)
		return
	}
	live := make(map[string]struct{}, len(dbs))
	for _, db := range dbs {
		live[db.AppID] = struct{}{}
		if ctx.Err() != nil {
			return
		}
		n.visit(ctx, db)
	}
	for id := range n.tries {
		if _, ok := live[id]; !ok {
			delete(n.tries, id)
		}
	}
}

func (n *Nightly) visit(ctx context.Context, db store.AppDatabase) {
	now := n.m.now()
	covered, err := n.coveredUntil(ctx, db, now)
	if err != nil {
		slog.Warn("nightly backup: the backup list could not be read", "app", db.AppID, "error", err)
		return
	}
	if backupDue(now, covered, n.tries[db.AppID]) {
		if n.backup(ctx, db.AppID) {
			n.tries[db.AppID] = n.m.now()
		}
		return
	}
	if now.Sub(covered) > backupStale {
		n.raise(ctx, db.AppID)
	}
}

// coveredUntil, verinin en son ne zamana kadar güvende olduğunu söyler: son
// yedek ya da, daha yeniyse, kurulum. Yeniden kurulan veritabanı eskisinin
// yedeğiyle korunmuş sayılmaz ama ilk geceye kadar gecikmiş de değildir.
//
// Gelecekte görünen anlar sayılmaz: saati bir süre ileri gitmiş sunucuda
// yoksa o güne kadar ne yedek alınır ne alarm verilirdi.
func (n *Nightly) coveredUntil(ctx context.Context, db store.AppDatabase, now time.Time) (time.Time, error) {
	list, err := n.m.store.ListDatabaseBackups(ctx, db.AppID)
	if err != nil {
		return time.Time{}, err
	}
	var covered time.Time
	if !db.CreatedAt.After(now) {
		covered = db.CreatedAt
	}
	for _, b := range list {
		at, err := b.TakenAt()
		if err != nil {
			return time.Time{}, err
		}
		if at.After(covered) && !at.After(now) {
			covered = at
		}
	}
	return covered, nil
}

// backupDue, son 22:30'dan beri yedek alınıp alınmadığına bakar. "Saat 22:30
// mu" diye sorulsaydı o an kapalı olan sunucu geceyi atlardı.
func backupDue(now, covered, lastTry time.Time) bool {
	now = now.UTC()
	night := time.Date(now.Year(), now.Month(), now.Day(), nightlyHour, nightlyMinute, 0, 0, time.UTC)
	if night.After(now) {
		night = night.AddDate(0, 0, -1)
	}
	return covered.Before(night) && now.Sub(lastTry) >= nightlyRetry
}

// backup, yedeği dener; bu bir deneme sayılmıyorsa false döner.
func (n *Nightly) backup(ctx context.Context, appID string) (tried bool) {
	taken, err := n.m.Backup(ctx, appID)
	var busy busyError
	switch {
	case err == nil:
		slog.Info(n.m.engine.name+" backup taken", "app", appID, "name", taken.Name, "bytes", taken.SizeBytes)
		n.alarms.Clear(ctx, n.m.engine.backupAlarmID(appID))
	case ctx.Err() != nil:
	case errors.As(err, &busy):
		// Elle alınan bir yedek ya da silme sürüyor; sonraki bakışta yeniden denenir.
		return false
	default:
		slog.Error(strings.ToUpper(n.m.engine.name)+" BACKUP FAILED", "app", appID, "error", err)
		n.raise(ctx, appID)
	}
	return true
}

// raise: hatanın metni alarma yazılmaz; alarm ayrıntısı, silinemeyen denetim
// zincirine de düşüyor.
func (n *Nightly) raise(ctx context.Context, appID string) {
	// Bu sırada silinmiş olabilir; alarmını kapatacak kimse kalmazdı.
	if db, err := n.m.store.GetDatabase(ctx, appID); err != nil || db.Status != store.DatabaseReady {
		return
	}
	n.alarms.Raise(ctx, store.Alarm{
		ID: n.m.engine.backupAlarmID(appID), Kind: n.m.engine.backupAlarm, Target: appID,
		Severity: store.SeverityCritical, Since: n.m.now(),
		Detail: "the nightly backup of this app's " + n.m.engine.name + " is failing or overdue — " +
			"see the backups there are with: " + n.m.engine.command + " backups " + appID,
	})
}
