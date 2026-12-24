package health

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/erkanrzgc/kadran/internal/alarm"
	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/audit"
	"github.com/erkanrzgc/kadran/internal/dbsetup"
	"github.com/erkanrzgc/kadran/internal/store"
)

const (
	// databaseSilentLimit, çalışan ama yanıt vermeyen veritabanının alarm
	// verene kadar beklendiği süre.
	databaseSilentLimit = time.Minute
	// databaseStartingLimit, "açılıyorum" diyen veritabanının alarm verene
	// kadar beklendiği süre. Daha uzun: çökme sonrası toparlanma sürebilir.
	databaseStartingLimit = 15 * time.Minute
	// databaseStable, başlatılan veritabanının düzelmiş sayılması için
	// geçmesi gereken süre. Olmasaydı kalkıp hemen çöken bir veritabanı her
	// turda beklemeden yeniden başlatılır, alarm da hiç açılmazdı.
	databaseStable = time.Minute
	// databaseStartupWait, açılışta uygulamaların veritabanlarını beklediği
	// en uzun süre; hepsi için ortak.
	databaseStartupWait = 20 * time.Second
	databaseStartupPoll = 500 * time.Millisecond
)

// Databases, uygulama veritabanlarının gözetmene görünen yüzüdür;
// *dbsetup.Manager karşılıyor.
type Databases interface {
	Ready(ctx context.Context) ([]store.AppDatabase, error)
	Check(ctx context.Context, db store.AppDatabase) (dbsetup.State, string, error)
	// Revive, uygulamanın kilidi altında çağrılır.
	Revive(ctx context.Context, db store.AppDatabase) (recreated bool, err error)
}

// databaseState, bir veritabanının turlar arasında taşınan durumudur.
type databaseState struct {
	volume string
	// starts, son kararlı çalışmadan beri yapılan başlatmalar.
	starts        int
	lastStart     time.Time
	nextStartAt   time.Time
	silentSince   time.Time
	startingSince time.Time
	unreadable    bool
	alarmed       bool
}

// databaseCycle, veritabanlarının hepsine aynı anda bakar. Ayrıca sınır yok:
// her biri en az 256 MB ayırıyor, sayıları az.
func (s *Supervisor) databaseCycle(ctx context.Context, visit func(context.Context, store.AppDatabase)) {
	dbs, err := s.databases.Ready(ctx)
	if err != nil {
		slog.Warn("supervision: databases could not be read", "error", err)
		return
	}
	live := make(map[string]struct{}, len(dbs))
	var visits sync.WaitGroup
	for _, db := range dbs {
		live[db.AppID] = struct{}{}
		visits.Go(func() {
			visit(ctx, db)
			s.progress()
		})
	}
	visits.Wait()
	if ctx.Err() == nil {
		s.forgetDatabases(ctx, live)
	}
}

// forgetDatabases, artık gözetilmeyenlerin durumunu ve alarmını kaldırır.
// `db delete` alarmı kendisi de kapatıyor; bu, o sırada süren bir turun
// sonradan açtığı alarm için.
func (s *Supervisor) forgetDatabases(ctx context.Context, live map[string]struct{}) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	for id, st := range s.databaseStates {
		if _, ok := live[id]; ok {
			continue
		}
		if st.alarmed {
			s.alarms.Clear(ctx, alarm.KindDatabaseDown+":"+id)
		}
		delete(s.databaseStates, id)
	}
}

// startDatabases, açılışta durmuş veritabanlarını başlatır ve bağlantı kabul
// etmelerini bekler; süre dolarsa uygulamalar yine başlar.
func (s *Supervisor) startDatabases(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, databaseStartupWait)
	defer cancel()
	s.databaseCycle(ctx, func(ctx context.Context, db store.AppDatabase) {
		for s.visitDatabase(ctx, db) {
			if s.clock.Sleep(ctx, databaseStartupPoll) != nil {
				return
			}
		}
	})
}

// visitDatabase, tek bir veritabanına bakar ve durmuşsa başlatır. Dönen değer,
// veritabanının kalkmakta olduğunu, yani beklemeye değdiğini söyler.
func (s *Supervisor) visitDatabase(ctx context.Context, db store.AppDatabase) (comingUp bool) {
	st := s.databaseStateFor(db)
	state, why, err := s.databases.Check(ctx, db)
	if ctx.Err() != nil {
		return false
	}
	if err != nil {
		if !st.unreadable {
			slog.Warn("supervision: database state could not be read", "app", db.AppID, "error", err)
		}
		st.unreadable = true
		return false
	}
	st.unreadable = false
	if state != dbsetup.Silent {
		st.silentSince = time.Time{}
	}
	if state != dbsetup.Starting {
		st.startingSince = time.Time{}
	}

	switch state {
	case dbsetup.Accepting:
		s.databaseAccepting(ctx, db, st)
		return false
	case dbsetup.Starting:
		// Sayaçlar sıfırlanmıyor: her açılışta kısa süre böyle görünüp çöken
		// bir veritabanı da var.
		s.databaseStarting(ctx, db, st)
		return true
	case dbsetup.Silent:
		s.databaseSilent(ctx, db, st, why)
		return true
	case dbsetup.Stopped, dbsetup.Missing:
		return s.startDatabase(ctx, db, st, why)
	default:
		slog.Error("supervision: unknown database state", "app", db.AppID, "state", state)
		return false
	}
}

func (s *Supervisor) databaseStateFor(db store.AppDatabase) *databaseState {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	st, ok := s.databaseStates[db.AppID]
	if !ok || st.volume != db.DataVolume {
		st = &databaseState{volume: db.DataVolume}
		s.databaseStates[db.AppID] = st
	}
	return st
}

func (s *Supervisor) databaseAccepting(ctx context.Context, db store.AppDatabase, st *databaseState) {
	if s.clock.Now().Sub(st.lastStart) < databaseStable {
		return
	}
	if st.starts > 0 {
		slog.Info("database recovered", "app", db.AppID, "starts", st.starts)
	}
	st.starts = 0
	st.nextStartAt = time.Time{}
	st.alarmed = false
	s.alarms.Clear(ctx, alarm.KindDatabaseDown+":"+db.AppID)
}

// databaseStarting, açılışı bitmeyen veritabanını yalnız bildirir.
func (s *Supervisor) databaseStarting(ctx context.Context, db store.AppDatabase, st *databaseState) {
	now := s.clock.Now()
	if st.startingSince.IsZero() {
		st.startingSince = now
	}
	if now.Sub(st.startingSince) < databaseStartingLimit {
		return
	}
	s.raiseDatabaseDown(ctx, db, st, fmt.Sprintf(
		"the database has been starting up for over %s and accepts no connections — Kadran does not restart it, "+
			"it may still be recovering", databaseStartingLimit))
}

// databaseSilent, yanıt vermeyen veritabanını yeniden BAŞLATMAZ: çökme sonrası
// toparlanma uzun sürebilir ve kesilirse baştan başlar.
func (s *Supervisor) databaseSilent(ctx context.Context, db store.AppDatabase, st *databaseState, why string) {
	now := s.clock.Now()
	if st.silentSince.IsZero() {
		st.silentSince = now
	}
	if now.Sub(st.silentSince) < databaseSilentLimit {
		return
	}
	s.raiseDatabaseDown(ctx, db, st, fmt.Sprintf(
		"the database container is running but has not answered for over %s (%s) — Kadran does not restart it, "+
			"it may still be recovering", databaseSilentLimit, why))
}

// startDatabase, duran veritabanını uygulamanın kilidi altında başlatır.
// Başlatmanın hata vermemesi düzelme sayılmaz: konteyner hemen sonra çıkabilir.
func (s *Supervisor) startDatabase(
	ctx context.Context, db store.AppDatabase, st *databaseState, why string,
) (started bool) {
	if st.starts >= s.opts.HealsBeforeAlarm {
		s.raiseDatabaseDown(ctx, db, st, fmt.Sprintf(
			"the database is down again after %d starts (%s) — its data was not touched, it is in volume %s",
			st.starts, why, db.DataVolume))
	}
	if s.clock.Now().Before(st.nextStartAt) {
		return false
	}

	waitCtx, cancel := context.WithTimeout(ctx, s.opts.Interval)
	release, err := s.coordinator.Acquire(waitCtx, db.AppID)
	cancel()
	if err != nil {
		slog.Debug("supervision: app lifecycle busy, database start postponed", "app", db.AppID, "error", err)
		return false
	}
	defer release()

	recreated, err := s.databases.Revive(ctx, db)
	if errors.Is(err, dbsetup.ErrChanged) {
		return false
	}
	st.starts++
	st.lastStart = s.clock.Now()
	st.nextStartAt = st.lastStart.Add(s.backoff(st.starts))
	if ctx.Err() != nil {
		return false
	}

	target := store.Deployment{AppID: db.AppID, ReleaseID: appdb.ReleaseID}
	if err != nil {
		slog.Warn("database could not be started", "app", db.AppID,
			"attempt", st.starts, "next", st.nextStartAt, "error", err)
		s.record(ctx, "db.start", target, audit.OutcomeFailure,
			fmt.Sprintf(`{"attempt":%d,"error":%q}`, st.starts, err.Error()))
		return false
	}
	slog.Info("database started", "app", db.AppID,
		"attempt", st.starts, "recreated", recreated, "reason", why)
	s.record(ctx, "db.start", target, audit.OutcomeSuccess,
		fmt.Sprintf(`{"attempt":%d,"recreated":%t}`, st.starts, recreated))
	return true
}

func (s *Supervisor) raiseDatabaseDown(
	ctx context.Context, db store.AppDatabase, st *databaseState, detail string,
) {
	st.alarmed = true
	s.alarms.Raise(ctx, store.Alarm{
		ID:       alarm.KindDatabaseDown + ":" + db.AppID,
		Kind:     alarm.KindDatabaseDown,
		Target:   db.AppID,
		Severity: store.SeverityCritical,
		Since:    s.clock.Now(),
		Detail:   detail,
	})
}
