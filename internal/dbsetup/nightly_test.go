package dbsetup

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/erkanrzgc/kadran/internal/store"
)

type fakeAlarms struct{ raised, cleared []string }

func (f *fakeAlarms) Raise(_ context.Context, a store.Alarm) { f.raised = append(f.raised, a.ID) }
func (f *fakeAlarms) Clear(_ context.Context, id string)     { f.cleared = append(f.cleared, id) }

func TestBackupDue(t *testing.T) {
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, time.UTC) }
	for name, tc := range map[string]struct {
		now, covered, lastTry time.Time
		want                  bool
	}{
		"vakti gelmedi":                {at(25, 22, 29), at(24, 22, 30), time.Time{}, false},
		"vakti geldi":                  {at(25, 22, 30), at(24, 22, 30), time.Time{}, true},
		"bu gece alındı":               {at(25, 22, 35), at(25, 22, 30), time.Time{}, false},
		"gece kapalıydı, sabah açıldı": {at(26, 9, 0), at(24, 22, 30), time.Time{}, true},
		"gündüz kuruldu":               {at(25, 18, 0), at(25, 12, 0), time.Time{}, false},
		"akşamüstü elle alındı":        {at(25, 22, 30), at(25, 18, 0), time.Time{}, true},
		"az önce denendi":              {at(25, 23, 0), at(24, 22, 30), at(25, 22, 30), false},
		"bir saat önce denendi":        {at(25, 23, 30), at(24, 22, 30), at(25, 22, 30), true},
		"yerel saat UTC değil":         {at(25, 22, 30).In(time.FixedZone("TRT", 3*3600)), at(24, 22, 30), time.Time{}, true},
	} {
		if got := backupDue(tc.now, tc.covered, tc.lastTry); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// nightlyFixture: blog kurulu, saat ertesi günün 22:30'u.
func nightlyFixture(t *testing.T) (*fixture, *Nightly, *fakeAlarms, *time.Time) {
	t.Helper()
	f := newFixture(t)
	f.mustCreate(t)
	tomorrow := time.Now().UTC().AddDate(0, 0, 1)
	now := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 22, 30, 0, 0, time.UTC)
	f.m.now = func() time.Time { return now }
	alarms := &fakeAlarms{}
	return f, NewNightly(f.m, alarms), alarms, &now
}

func TestNightlyBackupRunsOncePerNight(t *testing.T) {
	f, n, alarms, now := nightlyFixture(t)
	for range 24 {
		n.tick(t.Context())
		*now = now.Add(time.Hour - time.Minute)
	}
	if len(f.host.dumps) != 1 || len(alarms.raised) != 0 || !slices.Equal(alarms.cleared, []string{"database_backup:blog"}) {
		t.Errorf("yedekler %v, alarmlar %+v", f.host.dumps, alarms)
	}
	*now = now.Add(time.Hour)
	n.tick(t.Context())
	if len(f.host.dumps) != 2 {
		t.Errorf("ertesi gece yedekler %v", f.host.dumps)
	}
	// Yeniden başlayan kadrand aynı gecenin yedeğini ikinci kez almaz.
	NewNightly(f.m, alarms).tick(t.Context())
	if len(f.host.dumps) != 2 {
		t.Error("yeniden başlayınca ikinci yedek alındı")
	}
}

func TestFailingNightlyBackupAlarmsAndRetries(t *testing.T) {
	f, n, alarms, now := nightlyFixture(t)
	calls := 0
	f.host.onJobLogs = func() { calls++ }
	f.host.jobOutput = func(string) []logFrame { return nil }
	for range 24 {
		n.tick(t.Context())
		*now = now.Add(5 * time.Minute)
	}
	if calls != 2 {
		t.Errorf("iki saatte %d deneme, 2 bekleniyordu", calls)
	}
	if len(alarms.raised) == 0 || alarms.raised[0] != "database_backup:blog" || len(alarms.cleared) != 0 {
		t.Errorf("alarmlar %+v", alarms)
	}
	f.host.jobOutput = nil
	n.tick(t.Context())
	if len(alarms.cleared) != 1 {
		t.Error("başarılı yedek alarmı kapatmadı")
	}
}

// Bir veritabanının düşen yedeği öbürününkini engellemez.
func TestOneFailedBackupDoesNotStopTheOthers(t *testing.T) {
	f, n, alarms, _ := nightlyFixture(t)
	f.addApp(t, "web", "someone", "web")
	// Sahte sunucu tek uygulamanın konteynerlerini tutuyor; kayıt yeter.
	if _, err := f.store.Postgres().CreateDatabase(t.Context(), store.AppDatabase{
		AppID: "web", SourceCommit: testCommit, DataVolume: "pgdata-fedcba9876543210",
		MemoryBytes: DefaultMemoryBytes, CPUMillis: DefaultCPUMillis, Secrets: newSecrets(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Postgres().FinishDatabaseCreate(t.Context(), "web"); err != nil {
		t.Fatal(err)
	}
	f.host.jobOutput = func(string) []logFrame { f.host.jobOutput = nil; return nil }
	n.tick(t.Context())
	if !slices.Equal(alarms.raised, []string{"database_backup:blog"}) || !slices.Equal(alarms.cleared, []string{"database_backup:web"}) {
		t.Errorf("alarmlar %+v", alarms)
	}
}

func TestBusyDatabaseIsNotAFailedBackup(t *testing.T) {
	f, n, alarms, _ := nightlyFixture(t)
	unlock, err := f.m.jobs.take("blog")
	if err != nil {
		t.Fatal(err)
	}
	n.tick(t.Context())
	unlock()
	n.tick(t.Context())
	if len(alarms.raised) != 0 || len(f.host.dumps) != 1 {
		t.Errorf("alarmlar %+v, yedekler %v", alarms, f.host.dumps)
	}
}

// Deneme aralığı dolmadan da eskiyen yedek alarm verir: kadrand yeniden
// başlamış ve ilk alarm hiç açılmamış olabilir.
func TestStaleBackupAlarmsBetweenRetries(t *testing.T) {
	_, n, alarms, now := nightlyFixture(t)
	*now = now.AddDate(0, 0, 2)
	n.tries["blog"] = *now
	n.tick(t.Context())
	if !slices.Equal(alarms.raised, []string{"database_backup:blog"}) {
		t.Errorf("alarmlar %+v", alarms)
	}
}

// Saati bir süre ileri giden sunucuda alınmış yedek, gelecekteki adıyla
// bugünkü yedeği ve alarmı susturmamalı.
func TestFutureBackupDoesNotSilenceTheSchedule(t *testing.T) {
	f, n, alarms, now := nightlyFixture(t)
	real := *now
	*now = real.AddDate(1, 0, 0)
	if _, err := f.m.Backup(t.Context(), "blog"); err != nil {
		t.Fatal(err)
	}
	*now = real
	f.host.jobOutput = func(string) []logFrame { return nil }
	n.tick(t.Context())
	if len(alarms.raised) != 1 {
		t.Errorf("düşen yedek alarm vermedi: %+v", alarms)
	}
	f.host.jobOutput = nil
	*now = now.Add(time.Hour)
	n.tick(t.Context())
	if len(f.host.dumps) != 2 {
		t.Errorf("yedekler %v", f.host.dumps)
	}
}

// Tur başladıktan sonra silinen veritabanı için açılan alarmı kimse kapatmazdı.
func TestDeletedDatabaseRaisesNoAlarm(t *testing.T) {
	f, n, alarms, _ := nightlyFixture(t)
	if err := f.store.Postgres().BeginDatabaseDelete(t.Context(), "blog"); err != nil {
		t.Fatal(err)
	}
	n.raise(t.Context(), "blog")
	if len(alarms.raised) != 0 {
		t.Errorf("alarmlar %+v", alarms)
	}
}

func TestLongBackupDoesNotStopTheHeartbeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		var beats, ticks atomic.Int32
		go runEvery(ctx, time.Minute, func() { beats.Add(1) }, func(context.Context) {
			ticks.Add(1)
			time.Sleep(10*time.Minute + time.Second)
		})
		time.Sleep(10*time.Minute + time.Second/2)
		synctest.Wait()
		if beats.Load() != 10 || ticks.Load() != 1 {
			t.Errorf("%d nabız, %d iş; 10 ve 1 bekleniyordu", beats.Load(), ticks.Load())
		}
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		if ticks.Load() != 2 {
			t.Errorf("iş bitince yenisi başlamadı: %d", ticks.Load())
		}
		cancel()
		time.Sleep(time.Hour)
	})
}

// İki servisin yedekleri üst üste binmez: ikincisi, birincisi bitince başlar.
func TestNightlyServicesTakeTurns(t *testing.T) {
	first, a, alarms, _ := nightlyFixture(t)
	second, b, _, _ := nightlyFixture(t)
	var running, most, jobs atomic.Int32
	for _, h := range []*fakeHost{first.host, second.host} {
		h.onJobLogs = func() {
			jobs.Add(1)
			most.Store(max(most.Load(), running.Add(1)))
			time.Sleep(50 * time.Millisecond)
			running.Add(-1)
		}
	}
	// Birinin düşen yedeği ötekinin sırasını ve denemesini etkilemez.
	first.host.jobOutput = func(string) []logFrame { return nil }
	tickAll(t.Context(), []*Nightly{a, b})
	if most.Load() != 1 || jobs.Load() != 2 || len(second.host.dumps) != 1 {
		t.Errorf("aynı anda %d, toplam %d iş, ikincinin yedekleri %v", most.Load(), jobs.Load(), second.host.dumps)
	}
	if !slices.Equal(alarms.raised, []string{"database_backup:blog"}) {
		t.Errorf("alarmlar %+v", alarms)
	}
}
