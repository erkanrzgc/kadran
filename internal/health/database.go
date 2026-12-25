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

// databaseWatch, bir servisin veritabanlarını gözetir (K-172). Her servisin
// kendi izleyicisi var: aynı uygulamanın Postgres'i ile öteki servisi sayaç,
// durum ve alarm paylaşmaz.
type databaseWatch struct {
	*Supervisor
	databases Databases

	// name, alarm metnindeki ve günlükteki ad.
	name        string
	releaseID   string
	alarmKind   string
	auditAction string

	// databaseStates, uygulama kimliğinden duruma. Supervisor.state ile aynı
	// kural: harita stateMu altında, değer tek ziyarette.
	databaseStates map[string]*databaseState
}

func newPostgresWatch(s *Supervisor, dbs Databases) *databaseWatch {
	return &databaseWatch{
		Supervisor: s, databases: dbs,
		name: "database", releaseID: appdb.ReleaseID,
		alarmKind: alarm.KindDatabaseDown, auditAction: "db.start",
		databaseStates: map[string]*databaseState{},
	}
}

func newRedisWatch(s *Supervisor, dbs Databases) *databaseWatch {
	return &databaseWatch{
		Supervisor: s, databases: dbs,
		name: "Redis server", releaseID: appdb.RedisReleaseID,
		alarmKind: alarm.KindRedisDown, auditAction: "redis.start",
		databaseStates: map[string]*databaseState{},
	}
}

func (s *databaseWatch) alarmID(appID string) string { return s.alarmKind + ":" + appID }

// eachService, servisleri aynı anda gezer: yanıt vermeyen biri ötekini
// bekletmesin.
func (s *Supervisor) eachService(run func(*databaseWatch)) {
	var services sync.WaitGroup
	for _, w := range s.services {
		services.Go(func() { run(w) })
	}
	services.Wait()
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

// databaseCycle, servisin veritabanlarının hepsine aynı anda bakar. Ayrıca sınır
// yok: her biri kendine bellek ayırıyor, sayıları az.
func (s *databaseWatch) databaseCycle(ctx context.Context, visit func(context.Context, store.AppDatabase)) {
	dbs, err := s.databases.Ready(ctx)
	if err != nil {
		slog.Warn("supervision: "+s.name+" list could not be read", "error", err)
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
// Silme komutu alarmı kendisi de kapatıyor; bu, o sırada süren bir turun
// sonradan açtığı alarm için.
func (s *databaseWatch) forgetDatabases(ctx context.Context, live map[string]struct{}) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	for id, st := range s.databaseStates {
		if _, ok := live[id]; ok {
			continue
		}
		if st.alarmed {
			s.alarms.Clear(ctx, s.alarmID(id))
		}
		delete(s.databaseStates, id)
	}
}

// startDatabases, açılışta durmuş veritabanlarını başlatır ve bağlantı kabul
// etmelerini bekler; süre dolarsa uygulamalar yine başlar.
func (s *Supervisor) startDatabases(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, databaseStartupWait)
	defer cancel()
	s.eachService(func(w *databaseWatch) {
		w.databaseCycle(ctx, func(ctx context.Context, db store.AppDatabase) {
			for w.visitDatabase(ctx, db) {
				if w.clock.Sleep(ctx, databaseStartupPoll) != nil {
					return
				}
			}
		})
	})
}

// visitDatabase, tek bir veritabanına bakar ve durmuşsa başlatır. Dönen değer,
// veritabanının kalkmakta olduğunu, yani beklemeye değdiğini söyler.
func (s *databaseWatch) visitDatabase(ctx context.Context, db store.AppDatabase) (comingUp bool) {
	st := s.databaseStateFor(db)
	state, why, err := s.databases.Check(ctx, db)
	if ctx.Err() != nil {
		return false
	}
	if err != nil {
		if !st.unreadable {
			slog.Warn("supervision: "+s.name+" state could not be read", "app", db.AppID, "error", err)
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
		slog.Error("supervision: unknown "+s.name+" state", "app", db.AppID, "state", state)
		return false
	}
}

func (s *databaseWatch) databaseStateFor(db store.AppDatabase) *databaseState {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	st, ok := s.databaseStates[db.AppID]
	if !ok || st.volume != db.DataVolume {
		st = &databaseState{volume: db.DataVolume}
		s.databaseStates[db.AppID] = st
	}
	return st
}

func (s *databaseWatch) databaseAccepting(ctx context.Context, db store.AppDatabase, st *databaseState) {
	if s.clock.Now().Sub(st.lastStart) < databaseStable {
		return
	}
	if st.starts > 0 {
		slog.Info(s.name+" recovered", "app", db.AppID, "starts", st.starts)
	}
	st.starts = 0
	st.nextStartAt = time.Time{}
	st.alarmed = false
	s.alarms.Clear(ctx, s.alarmID(db.AppID))
}

// databaseStarting, açılışı bitmeyen veritabanını yalnız bildirir.
func (s *databaseWatch) databaseStarting(ctx context.Context, db store.AppDatabase, st *databaseState) {
	now := s.clock.Now()
	if st.startingSince.IsZero() {
		st.startingSince = now
	}
	if now.Sub(st.startingSince) < databaseStartingLimit {
		return
	}
	s.raiseDatabaseDown(ctx, db, st, fmt.Sprintf(
		"the %s has been starting up for over %s and accepts no connections — Kadran does not restart it, "+
			"it may still be recovering", s.name, databaseStartingLimit))
}

// databaseSilent, yanıt vermeyen veritabanını yeniden BAŞLATMAZ: çökme sonrası
// toparlanma uzun sürebilir ve kesilirse baştan başlar.
func (s *databaseWatch) databaseSilent(ctx context.Context, db store.AppDatabase, st *databaseState, why string) {
	now := s.clock.Now()
	if st.silentSince.IsZero() {
		st.silentSince = now
	}
	if now.Sub(st.silentSince) < databaseSilentLimit {
		return
	}
	s.raiseDatabaseDown(ctx, db, st, fmt.Sprintf(
		"the %s container is running but has not answered for over %s (%s) — Kadran does not restart it, "+
			"it may still be recovering", s.name, databaseSilentLimit, why))
}

// startDatabase, duran veritabanını uygulamanın kilidi altında başlatır. Kilit
// doluysa da "beklemeye değer" der: aynı uygulamanın öteki servisi kalkıyor
// olabilir ve açılışta vazgeçmek uygulamayı bu servis olmadan başlatırdı.
// Başlatmanın hata vermemesi düzelme sayılmaz: konteyner hemen sonra çıkabilir.
func (s *databaseWatch) startDatabase(
	ctx context.Context, db store.AppDatabase, st *databaseState, why string,
) (comingUp bool) {
	if st.starts >= s.opts.HealsBeforeAlarm {
		s.raiseDatabaseDown(ctx, db, st, fmt.Sprintf(
			"the %s is down again after %d starts (%s) — its data was not touched, it is in volume %s",
			s.name, st.starts, why, db.DataVolume))
	}
	if s.clock.Now().Before(st.nextStartAt) {
		return false
	}

	waitCtx, cancel := context.WithTimeout(ctx, s.opts.Interval)
	release, err := s.coordinator.Acquire(waitCtx, db.AppID)
	cancel()
	if err != nil {
		slog.Debug("supervision: app lifecycle busy, start postponed", "service", s.name, "app", db.AppID, "error", err)
		return true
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

	target := store.Deployment{AppID: db.AppID, ReleaseID: s.releaseID}
	if err != nil {
		slog.Warn(s.name+" could not be started", "app", db.AppID,
			"attempt", st.starts, "next", st.nextStartAt, "error", err)
		s.record(ctx, s.auditAction, target, audit.OutcomeFailure,
			fmt.Sprintf(`{"attempt":%d,"error":%q}`, st.starts, err.Error()))
		return false
	}
	slog.Info(s.name+" started", "app", db.AppID,
		"attempt", st.starts, "recreated", recreated, "reason", why)
	s.record(ctx, s.auditAction, target, audit.OutcomeSuccess,
		fmt.Sprintf(`{"attempt":%d,"recreated":%t}`, st.starts, recreated))
	return true
}

func (s *databaseWatch) raiseDatabaseDown(
	ctx context.Context, db store.AppDatabase, st *databaseState, detail string,
) {
	st.alarmed = true
	s.alarms.Raise(ctx, store.Alarm{
		ID:       s.alarmID(db.AppID),
		Kind:     s.alarmKind,
		Target:   db.AppID,
		Severity: store.SeverityCritical,
		Since:    s.clock.Now(),
		Detail:   detail,
	})
}
