package dbsetup

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/erkanrzgc/kadran/internal/alarm"
	"github.com/erkanrzgc/kadran/internal/store"
)

const (
	// NightlyPoll, zamanlayıcının vakit gelmiş mi diye bakma aralığıdır.
	NightlyPoll = 5 * time.Minute

	// Gece yedeği 22:30 UTC'de. Şifreli disk arşivi (kadran-volume-backup.timer)
	// sunucunun saatiyle 23:30'da koşuyor; saati UTC olan sunucuda döküm bir
	// saat önce hazır olur.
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

// BackupAlarmID, uygulamanın yedek alarmının kimliğidir.
func BackupAlarmID(appID string) string { return alarm.KindDatabaseBackup + ":" + appID }

// Nightly, veritabanlarını her gece yedekler.
type Nightly struct {
	m      *Manager
	alarms Alarms
	// tries, son denemenin anı; başarılı yedek kayıttan okunuyor.
	tries map[string]time.Time
}

// NewNightly, zamanlayıcıyı kurar.
func NewNightly(m *Manager, alarms Alarms) *Nightly {
	return &Nightly{m: m, alarms: alarms, tries: map[string]time.Time{}}
}

// Run, bağlam iptal edilene kadar çalışır. Açılışta hemen bakmaz:
// veritabanları o sırada kalkıyor olabilir.
func (n *Nightly) Run(ctx context.Context, progress func()) {
	runEvery(ctx, NightlyPoll, progress, n.tick)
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
	covered, err := n.coveredUntil(ctx, db)
	if err != nil {
		slog.Warn("nightly backup: the backup list could not be read", "app", db.AppID, "error", err)
		return
	}
	now := n.m.now()
	if backupDue(now, covered, n.tries[db.AppID]) {
		n.tries[db.AppID] = now
		n.backup(ctx, db.AppID)
		return
	}
	if now.Sub(covered) > backupStale {
		n.raise(ctx, db.AppID)
	}
}

// coveredUntil, verinin en son ne zamana kadar güvende olduğunu söyler: son
// yedek ya da, daha yeniyse, kurulum. Yeniden kurulan veritabanı eskisinin
// yedeğiyle korunmuş sayılmaz ama ilk geceye kadar gecikmiş de değildir.
func (n *Nightly) coveredUntil(ctx context.Context, db store.AppDatabase) (time.Time, error) {
	list, err := n.m.store.ListDatabaseBackups(ctx, db.AppID)
	if err != nil {
		return time.Time{}, err
	}
	covered := db.CreatedAt
	if len(list) > 0 {
		last, err := list[0].TakenAt()
		if err != nil {
			return time.Time{}, err
		}
		if last.After(covered) {
			covered = last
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

func (n *Nightly) backup(ctx context.Context, appID string) {
	taken, err := n.m.Backup(ctx, appID)
	var busy busyError
	switch {
	case err == nil:
		slog.Info("database backup taken", "app", appID, "name", taken.Name, "bytes", taken.SizeBytes)
		n.alarms.Clear(ctx, BackupAlarmID(appID))
	case ctx.Err() != nil:
	case errors.As(err, &busy):
		// Elle alınan bir yedek ya da silme sürüyor; sonraki bakışta yeniden denenir.
		delete(n.tries, appID)
	default:
		slog.Error("DATABASE BACKUP FAILED", "app", appID, "error", err)
		// Bu sırada silinmiş olabilir; alarmını kapatacak kimse kalmazdı.
		if db, getErr := n.m.store.GetDatabase(ctx, appID); getErr != nil || db.Status != store.DatabaseReady {
			return
		}
		n.raise(ctx, appID)
	}
}

// raise: hatanın metni alarma yazılmaz; alarm ayrıntısı, silinemeyen denetim
// zincirine de düşüyor.
func (n *Nightly) raise(ctx context.Context, appID string) {
	n.alarms.Raise(ctx, store.Alarm{
		ID: BackupAlarmID(appID), Kind: alarm.KindDatabaseBackup, Target: appID,
		Severity: store.SeverityCritical, Since: n.m.now(),
		Detail: "the nightly backup of this app's database is failing or overdue — older backups were kept, " +
			"see them with: kadran db backups " + appID,
	})
}
