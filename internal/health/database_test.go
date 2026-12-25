package health

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/erkanrzgc/kadran/internal/audit"
	"github.com/erkanrzgc/kadran/internal/dbsetup"
	"github.com/erkanrzgc/kadran/internal/deploy"
	"github.com/erkanrzgc/kadran/internal/store"
)

// noDatabases, veritabanı olmayan sunucu.
type noDatabases struct{}

func (noDatabases) Ready(context.Context) ([]store.AppDatabase, error) { return nil, nil }

func (noDatabases) Check(context.Context, store.AppDatabase) (dbsetup.State, string, error) {
	return 0, "", errors.New("beklenmeyen çağrı")
}

func (noDatabases) Revive(context.Context, store.AppDatabase) (bool, error) {
	return false, errors.New("beklenmeyen çağrı")
}

// fakeDatabases, tek veritabanlı sunucu. next, her bakışta durumu verir.
type fakeDatabases struct {
	mu       sync.Mutex
	gone     bool
	volume   string
	next     func(revives int) dbsetup.State
	checkErr error
	revive   func() error
	revives  int
	log      []string
}

func (f *fakeDatabases) note(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log = append(f.log, s)
}

func (f *fakeDatabases) Ready(context.Context) ([]store.AppDatabase, error) {
	if f.gone {
		return nil, nil
	}
	return []store.AppDatabase{{AppID: testApp, DataVolume: "pgdata-x" + f.volume}}, nil
}

func (f *fakeDatabases) Check(context.Context, store.AppDatabase) (dbsetup.State, string, error) {
	if f.checkErr != nil {
		return 0, "", f.checkErr
	}
	return f.next(f.revives), "sebep", nil
}

func (f *fakeDatabases) Revive(context.Context, store.AppDatabase) (bool, error) {
	f.revives++
	f.note("db")
	if f.revive != nil {
		return false, f.revive()
	}
	return false, nil
}

func always(st dbsetup.State) func(int) dbsetup.State {
	return func(int) dbsetup.State { return st }
}

// databaseHarness, hiç dağıtılmamış bir uygulamanın veritabanıyla kurulur.
func databaseHarness(t *testing.T, dbs *fakeDatabases) *harness {
	t.Helper()
	h := newHarness(t, &fakeHealer{healthy: true})
	h.store.deps = nil
	h.sup.services[0].databases = dbs
	return h
}

// run, turları gerçek aralıkla koşturur.
func (h *harness) run(t *testing.T, d time.Duration) {
	t.Helper()
	for end := h.clock.now.Add(d); h.clock.now.Before(end); {
		h.sup.Cycle(t.Context())
		h.clock.now = h.clock.now.Add(DefaultOptions.Interval)
	}
}

func TestStoppedDatabaseStartsOnFirstSight(t *testing.T) {
	for _, state := range []dbsetup.State{dbsetup.Stopped, dbsetup.Missing} {
		dbs := &fakeDatabases{next: func(n int) dbsetup.State {
			if n == 0 {
				return state
			}
			return dbsetup.Accepting
		}}
		h := databaseHarness(t, dbs)
		h.cycles(1)
		if dbs.revives != 1 {
			t.Fatalf("durum %d: ilk turda %d başlatma, 1 bekleniyordu", state, dbs.revives)
		}
		h.run(t, 5*time.Minute)
		if dbs.revives != 1 || len(h.alarms.raised) != 0 {
			t.Errorf("durum %d: %d başlatma, %d alarm", state, dbs.revives, len(h.alarms.raised))
		}
		if r := h.audit.records; len(r) != 1 || r[0].Action != "db.start" || r[0].Outcome != audit.OutcomeSuccess {
			t.Errorf("denetim %+v", r)
		}
	}
}

// Başlatma hep "başarılı", konteyner hep çıkıyor. Arada yanıt vermesi sayacı
// sıfırlamamalı: yoksa alarm hiç açılmaz ve başlatma beklemeden yinelenir.
func TestCrashLoopingDatabaseRaisesAnAlarm(t *testing.T) {
	for name, between := range map[string]dbsetup.State{
		"hemen çıkıyor":          dbsetup.Stopped,
		"açılıyor deyip çıkıyor": dbsetup.Starting,
		"yanıtsız kalıp çıkıyor": dbsetup.Silent,
		"parola sorup çıkıyor":   dbsetup.Accepting,
	} {
		t.Run(name, func(t *testing.T) {
			// Her başlatmadan sonraki ilk bakışta between, sonra durmuş.
			seen := 0
			dbs := &fakeDatabases{next: func(revives int) dbsetup.State {
				if revives > seen {
					seen = revives
					return between
				}
				return dbsetup.Stopped
			}}
			h := databaseHarness(t, dbs)
			h.run(t, 3*time.Minute)
			if len(h.alarms.raised) == 0 {
				t.Fatal("alarm açılmadı")
			}
			a := h.alarms.raised[0]
			if a.ID != "database_down:"+testApp || !strings.Contains(a.Detail, "pgdata-x") {
				t.Errorf("alarm %+v", a)
			}
			// Beklemeler 15, 30, 60, 120 sn: üç dakikada dört başlatma.
			if dbs.revives != 4 {
				t.Errorf("%d başlatma, 4 bekleniyordu", dbs.revives)
			}
			if len(h.alarms.cleared) != 0 {
				t.Error("çökmeye devam eden veritabanının alarmı kapandı")
			}
		})
	}
}

func TestSilentDatabaseIsNeverRestarted(t *testing.T) {
	state := dbsetup.Silent
	dbs := &fakeDatabases{next: func(int) dbsetup.State { return state }}
	h := databaseHarness(t, dbs)
	h.run(t, 58*time.Second)
	if len(h.alarms.raised) != 0 {
		t.Error("bir dakika dolmadan alarm açıldı")
	}
	h.run(t, 10*time.Second)
	if dbs.revives != 0 || len(h.alarms.raised) == 0 {
		t.Fatalf("%d başlatma, %d alarm", dbs.revives, len(h.alarms.raised))
	}
	state = dbsetup.Accepting
	h.cycles(1)
	if len(h.alarms.cleared) != 1 {
		t.Error("yanıt verince alarm kapanmadı")
	}
}

// Çökme sonrası toparlanma dakikalar sürebilir; Postgres bunu söylüyor.
func TestRecoveringDatabaseIsLeftAlone(t *testing.T) {
	dbs := &fakeDatabases{next: always(dbsetup.Starting)}
	h := databaseHarness(t, dbs)
	h.run(t, 14*time.Minute)
	if dbs.revives != 0 || len(h.alarms.raised) != 0 {
		t.Errorf("%d başlatma, %d alarm", dbs.revives, len(h.alarms.raised))
	}
	// Hiç bitmeyen açılış sessiz kalmamalı; yine de yeniden başlatılmaz.
	h.run(t, 2*time.Minute)
	if dbs.revives != 0 || len(h.alarms.raised) == 0 {
		t.Errorf("15 dakikadan sonra %d başlatma, %d alarm", dbs.revives, len(h.alarms.raised))
	}
}

// Araya giren tek bir yanıt süreyi baştan başlatır.
func TestStartingTimeIsNotAddedUp(t *testing.T) {
	state := dbsetup.Starting
	h := databaseHarness(t, &fakeDatabases{next: func(int) dbsetup.State { return state }})
	h.run(t, 14*time.Minute)
	state = dbsetup.Accepting
	h.cycles(1)
	state = dbsetup.Starting
	h.run(t, 14*time.Minute)
	if len(h.alarms.raised) != 0 {
		t.Error("iki ayrı açılışın süresi toplandı")
	}
}

func TestUnreadableDatabaseStateIsNotStopped(t *testing.T) {
	dbs := &fakeDatabases{next: always(dbsetup.Stopped), checkErr: errors.New("yürütücü yok")}
	h := databaseHarness(t, dbs)
	h.run(t, time.Minute)
	if dbs.revives != 0 || len(h.alarms.raised) != 0 {
		t.Errorf("%d başlatma, %d alarm", dbs.revives, len(h.alarms.raised))
	}
}

func TestChangedDatabaseIsNotCountedAsAStart(t *testing.T) {
	dbs := &fakeDatabases{next: always(dbsetup.Stopped), revive: func() error { return dbsetup.ErrChanged }}
	h := databaseHarness(t, dbs)
	h.run(t, 5*time.Minute)
	if len(h.alarms.raised) != 0 || len(h.audit.records) != 0 {
		t.Errorf("%d alarm, %d denetim kaydı", len(h.alarms.raised), len(h.audit.records))
	}
}

func TestFailedDatabaseStartIsRecordedAndAlarms(t *testing.T) {
	dbs := &fakeDatabases{next: always(dbsetup.Stopped), revive: func() error { return errors.New("disk dolu") }}
	h := databaseHarness(t, dbs)
	h.run(t, 3*time.Minute)
	if len(h.alarms.raised) == 0 || len(h.audit.records) == 0 || h.audit.records[0].Outcome != audit.OutcomeFailure {
		t.Errorf("%d alarm, denetim %+v", len(h.alarms.raised), h.audit.records)
	}
}

func TestBusyAppPostponesTheDatabaseStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dbs := &fakeDatabases{next: always(dbsetup.Stopped)}
		h := databaseHarness(t, dbs)
		coord := deploy.NewCoordinator()
		h.sup.coordinator = coord
		release, err := coord.Acquire(t.Context(), testApp)
		if err != nil {
			t.Fatal(err)
		}
		h.cycles(3)
		if dbs.revives != 0 {
			t.Fatal("kilit doluyken başlatıldı")
		}
		release()
		h.cycles(1)
		if dbs.revives != 1 {
			t.Error("kilit boşalınca başlatılmadı: ertelenen deneme sayılmış")
		}
	})
}

// Tur sürerken silinen veritabanının alarmı açık kalmamalı.
func TestDeletedDatabaseLeavesNoAlarm(t *testing.T) {
	dbs := &fakeDatabases{next: always(dbsetup.Silent)}
	h := databaseHarness(t, dbs)
	h.run(t, 70*time.Second)
	dbs.gone = true
	h.cycles(2)
	if len(h.alarms.raised) == 0 || len(h.alarms.cleared) != 1 {
		t.Errorf("%d alarm açıldı, %d kapandı", len(h.alarms.raised), len(h.alarms.cleared))
	}
}

// Yeniden kurulan veritabanı eskisinin sayaçlarını devralmamalı.
func TestNewDatabaseStartsWithACleanState(t *testing.T) {
	dbs := &fakeDatabases{next: always(dbsetup.Stopped)}
	h := databaseHarness(t, dbs)
	h.cycles(2)
	dbs.volume = "2"
	h.cycles(1)
	if dbs.revives != 2 {
		t.Errorf("%d başlatma, 2 bekleniyordu", dbs.revives)
	}
}

// orderHealer, uygulama iyileştirmesinin ne zaman koştuğunu yazar.
type orderHealer struct{ dbs *fakeDatabases }

func (orderHealer) Check(context.Context, store.App, string) (uint32, string) { return 0, "durmuş" }

func (h orderHealer) Heal(context.Context, store.App, store.Release) (bool, error) {
	h.dbs.note("app")
	return false, nil
}

func startupOrder(t *testing.T, dbs *fakeDatabases) (order string, took time.Duration) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		st := &fakeStore{deps: []store.Deployment{{AppID: testApp, ReleaseID: testRel}}}
		sup, err := New(orderHealer{dbs}, dbs, noDatabases{}, st, &lockedAuditor{}, NopAlarms{}, SystemClock(), DefaultOptions)
		if err != nil {
			t.Fatal(err)
		}
		began := time.Now()
		sup.StartupCycle(t.Context())
		took = time.Since(began)
	})
	return strings.Join(dbs.log, " "), took
}

// Uygulama, veritabanı bağlantı KABUL EDİNCE başlar; konteyner başlayınca ya
// da "açılıyorum" deyince değil.
func TestStartupWaitsUntilTheDatabaseAccepts(t *testing.T) {
	looks := 0
	dbs := &fakeDatabases{}
	dbs.next = func(revives int) dbsetup.State {
		if revives == 0 {
			return dbsetup.Stopped
		}
		looks++
		switch {
		case looks <= 2:
			return dbsetup.Silent
		case looks <= 4:
			return dbsetup.Starting
		}
		dbs.note("hazır")
		return dbsetup.Accepting
	}
	if order, took := startupOrder(t, dbs); order != "db hazır app" || took > 3*time.Second {
		t.Errorf("sıra %q, süre %s", order, took)
	}
}

func TestBrokenDatabaseDoesNotHoldTheAppsBack(t *testing.T) {
	for name, tc := range map[string]struct {
		next func(int) dbsetup.State
		most time.Duration
	}{
		"yanıt vermiyor": {always(dbsetup.Silent), 20 * time.Second},
		"açılamıyor":     {always(dbsetup.Starting), 20 * time.Second},
		"hemen çıkıyor":  {always(dbsetup.Stopped), time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			dbs := &fakeDatabases{next: tc.next}
			order, took := startupOrder(t, dbs)
			if !strings.HasSuffix(order, "app") || took > tc.most {
				t.Errorf("sıra %q, süre %s (en çok %s)", order, took, tc.most)
			}
		})
	}
}

func TestStartupWithoutDatabasesDoesNotWait(t *testing.T) {
	if order, took := startupOrder(t, &fakeDatabases{gone: true}); order != "app" || took != 0 {
		t.Errorf("sıra %q, süre %s", order, took)
	}
}

// lockedAlarms: iki servis aynı anda alarm açabilir.
type lockedAlarms struct {
	mu sync.Mutex
	fakeAlarms
}

func (f *lockedAlarms) Raise(ctx context.Context, a store.Alarm) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fakeAlarms.Raise(ctx, a)
}

func (f *lockedAlarms) Clear(ctx context.Context, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fakeAlarms.Clear(ctx, id)
}

// Aynı uygulamada iki servis: biri silinince ötekinin alarmı ve sayaçları
// durur, ikisinin alarmı ayrı kimlik taşır.
func TestServicesOfOneAppAreWatchedSeparately(t *testing.T) {
	first := &fakeDatabases{next: always(dbsetup.Silent)}
	h := databaseHarness(t, first)
	alarms := &lockedAlarms{}
	h.sup.alarms = alarms
	second := &fakeDatabases{next: always(dbsetup.Silent), volume: "ikinci"}
	h.sup.services[1].databases = second
	h.run(t, 2*time.Minute)
	kinds := map[string]string{}
	for _, a := range alarms.raised {
		kinds[a.ID] = a.Kind + " " + a.Detail
	}
	if len(kinds) != 2 || !strings.HasPrefix(kinds["database_down:"+testApp], "database_down the database container") ||
		!strings.HasPrefix(kinds["redis_down:"+testApp], "redis_down the Redis server container") {
		t.Fatalf("alarmlar %v", kinds)
	}

	first.gone = true
	since := h.sup.services[1].databaseStates[testApp].silentSince
	h.run(t, 2*time.Minute)
	if strings.Join(alarms.cleared, " ") != "database_down:"+testApp {
		t.Errorf("kapanan alarmlar %v; yalnız silinenin alarmı kapanmalıydı", alarms.cleared)
	}
	if st := h.sup.services[1].databaseStates[testApp]; st == nil || since.IsZero() || !st.silentSince.Equal(since) {
		t.Error("öteki servisin sayaçları sıfırlandı")
	}

	second.next = always(dbsetup.Stopped)
	h.cycles(1)
	if r := h.audit.records; len(r) != 1 || r[0].Action != "redis.start" || !strings.HasSuffix(r[0].Target, "/release/redis") {
		t.Errorf("denetim %+v", r)
	}
}

// Açılışta takılan bir servis, ötekinin başlamasını bekletmez.
func TestStartupDoesNotQueueServices(t *testing.T) {
	stuck := &fakeDatabases{next: always(dbsetup.Silent)}
	h := databaseHarness(t, stuck)
	h.sup.clock = SystemClock()
	second := &fakeDatabases{next: always(dbsetup.Stopped), volume: "ikinci"}
	h.sup.services[1].databases = second
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		done := make(chan struct{})
		go func() { h.sup.startDatabases(t.Context()); close(done) }()
		time.Sleep(time.Second)
		synctest.Wait()
		if second.revives != 1 {
			t.Errorf("öteki servis %d kez başlatıldı, 1 bekleniyordu", second.revives)
		}
		<-done
		if d := time.Since(start); d != databaseStartupWait {
			t.Errorf("açılış %s bekledi, %s bekleniyordu", d, databaseStartupWait)
		}
	})
}

// Aynı uygulamanın iki servisi aynı kilidi bekliyor: biri uzun sürse de öteki
// açılışta başlatılır, uygulama onsuz kalkmaz.
func TestStartupStartsBothServicesOfAnApp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		slow := func() *fakeDatabases {
			return &fakeDatabases{
				revive: func() error { time.Sleep(3 * DefaultOptions.Interval); return nil },
				next: func(revives int) dbsetup.State {
					if revives == 0 {
						return dbsetup.Stopped
					}
					return dbsetup.Accepting
				},
			}
		}
		first, second := slow(), slow()
		h := databaseHarness(t, first)
		h.sup.clock = SystemClock()
		h.sup.services[1].databases = second
		h.sup.startDatabases(t.Context())
		if first.revives != 1 || second.revives != 1 {
			t.Errorf("başlatmalar %d ve %d, 1 ve 1 bekleniyordu", first.revives, second.revives)
		}
	})
}

// Yöneticiler yer değiştirseydi Redis arızası Postgres alarmı açardı.
func TestNewWatchesEachServiceWithItsOwnManager(t *testing.T) {
	postgres, redis := &fakeDatabases{}, &fakeDatabases{}
	sup, err := New(&fakeHealer{}, postgres, redis, &fakeStore{}, &fakeAuditor{}, &fakeAlarms{}, &fakeClock{}, DefaultOptions)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Databases{"db": postgres, "redis": redis}
	if len(sup.services) != len(want) {
		t.Fatalf("%d izleyici", len(sup.services))
	}
	for _, w := range sup.services {
		if w.databases != want[w.releaseID] {
			t.Errorf("%s izleyicisi başka yöneticiye bağlı", w.releaseID)
		}
	}
}
