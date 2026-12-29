package dbsetup

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/store"
)

// backupFixture, saati elle ilerleyen ve veritabanı kurulu bir düzenektir.
func backupFixture(t *testing.T) (*fixture, *time.Time) {
	t.Helper()
	f := newFixture(t)
	f.mustCreate(t)
	now := time.Date(2026, 12, 25, 22, 30, 0, 0, time.UTC)
	f.m.now = func() time.Time { return now }
	return f, &now
}

func (f *fixture) backupNames(t *testing.T) string {
	t.Helper()
	list, err := f.m.Backups(t.Context(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(list))
	for _, b := range list {
		names = append(names, b.Name)
	}
	return strings.Join(names, " ")
}

// Aynı saniyedeki ikinci yedek reddedilmez: geri yüklemenin hemen ardından
// silme böyle duruyordu.
func TestBackupsInTheSameSecondGetTheirOwnNames(t *testing.T) {
	f, _ := backupFixture(t)
	for range 3 {
		if _, err := f.m.Backup(t.Context(), "blog"); err != nil {
			t.Fatal(err)
		}
	}
	if names := f.backupNames(t); names != "20261225T223002Z 20261225T223001Z 20261225T223000Z" {
		t.Errorf("yedekler: %s", names)
	}
}

func TestAppBackupPinsDatabaseDumps(t *testing.T) {
	f, now := backupFixture(t)
	for i := 0; i < 2; i++ {
		b, err := f.m.Backup(t.Context(), "blog")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.m.store.SaveAppBackup(t.Context(), "blog", store.AppBackup{Name: b.Name, Kind: "manual", Database: b.Name, Redis: "other"}, ""); err != nil {
			t.Fatal(err)
		}
		*now = now.Add(time.Minute)
	}
	var c *fakeContainer
	f.host.onJobLogs = func() { c = f.host.containers[appdb.JobReleaseID] }
	if _, err := f.m.Backup(t.Context(), "blog"); err != nil {
		t.Fatal(err)
	}
	key := "KADRAN_DB_APP_BACKUPS"
	if c.opts.Env[key] == "" || f.host.open(c, key) != "20261225T223100Z 20261225T223000Z" {
		t.Fatal("uygulama yedekleri budanabilir")
	}
}

func TestBackupIsRecorded(t *testing.T) {
	f, now := backupFixture(t)
	var c *fakeContainer
	f.host.onJobLogs = func() { c = f.host.containers[appdb.JobReleaseID] }
	got, err := f.m.Backup(t.Context(), "blog")
	if err != nil || got.Name != "20261225T223000Z" || got.SizeBytes != 1234 {
		t.Fatalf("yedek %+v (hata: %v)", got, err)
	}
	// Uygulamanın parolası bu işe verilmez; disk yazılabilir bağlanır.
	if len(c.opts.Env) != 5 || c.opts.Env[envAppPassword] != "" || c.opts.Volumes[0].VolumeName != appdb.DumpVolume {
		t.Errorf("değişkenler %v, diskler %+v", len(c.opts.Env), c.opts.Volumes)
	}
	if f.host.containers[appdb.JobReleaseID] != nil {
		t.Error("iş konteyneri kaldı")
	}

	for range 7 {
		*now = now.Add(24 * time.Hour)
		if _, err := f.m.Backup(t.Context(), "blog"); err != nil {
			t.Fatal(err)
		}
	}
	// Budanan yedek listede de kalmamalı.
	if names := f.backupNames(t); strings.Contains(names, "20261225") || strings.Count(names, " ") != 6 {
		t.Errorf("liste %q", names)
	}
}

func TestUnprovenBackupIsAFailure(t *testing.T) {
	const name = "20261226T223000Z"
	sum := strings.Repeat("b", 64)
	for reason, frames := range map[string]func(k string) []logFrame{
		"çıktı yok":        func(string) []logFrame { return nil },
		"bitti satırı yok": func(k string) []logFrame { return []logFrame{{data: k + " " + name + " 9 " + sum + "\n"}} },
		"yeni yedek yok": func(k string) []logFrame {
			return []logFrame{{data: k + " 20250101T000000Z 9 " + sum + "\n" + k + "\n"}}
		},
		"boş dosya":         func(k string) []logFrame { return []logFrame{{data: k + " " + name + " 0 " + sum + "\n" + k + "\n"}} },
		"özet bozuk":        func(k string) []logFrame { return []logFrame{{data: k + " " + name + " 9 xyz\n" + k + "\n"}} },
		"ad bozuk":          func(k string) []logFrame { return []logFrame{{data: k + " ../x 9 " + sum + "\n" + k + "\n"}} },
		"değersiz satırlar": func(k string) []logFrame { return []logFrame{{data: name + " 9 " + sum + "\n" + k + "\n"}} },
		"stderr'de bildirilen": func(k string) []logFrame {
			return []logFrame{{data: k + " " + name + " 9 " + sum + "\n" + k + "\n", isStderr: true}}
		},
	} {
		t.Run(reason, func(t *testing.T) {
			f, now := backupFixture(t)
			if _, err := f.m.Backup(t.Context(), "blog"); err != nil {
				t.Fatal(err)
			}
			*now = now.Add(24 * time.Hour)
			f.host.jobOutput = frames
			if got, err := f.m.Backup(t.Context(), "blog"); err == nil {
				t.Fatalf("başarılı sayıldı: %+v", got)
			}
			if names := f.backupNames(t); names != "20261225T223000Z" {
				t.Errorf("başarısız yedekten sonra liste %q", names)
			}
			if f.host.containers[appdb.JobReleaseID] != nil {
				t.Error("iş konteyneri kaldı")
			}
		})
	}
}

// Yedek sürerken silme ve ikinci yedek beklemez, reddedilir; öteki uygulama
// etkilenmez.
func TestOneJobAtATime(t *testing.T) {
	f, _ := backupFixture(t)
	f.host.onJobLogs = func() {
		f.host.onJobLogs = nil
		_, err := f.m.Delete(t.Context(), "blog", true)
		wantRefusal(t, err, "another job")
		_, err = f.m.Backup(t.Context(), "blog")
		wantRefusal(t, err, "another job")
		if _, err := f.m.Backup(t.Context(), "web"); !errors.Is(err, store.ErrNoDatabase) {
			t.Errorf("öteki uygulama: %v", err)
		}
	}
	if _, err := f.m.Backup(t.Context(), "blog"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.m.Delete(t.Context(), "blog", true); err != nil {
		t.Errorf("iş bitince kilit açılmadı: %v", err)
	}
}

func TestBackupNeedsAReadyDatabase(t *testing.T) {
	f := newFixture(t)
	if _, err := f.m.Backup(t.Context(), "blog"); !errors.Is(err, store.ErrNoDatabase) {
		t.Errorf("hata %v", err)
	}
	f.host.brokenLogin = true
	_, _ = f.create(t.Context(), Limits{})
	_, err := f.m.Backup(t.Context(), "blog")
	wantRefusal(t, err, "not ready")
	// Uygulamanın hiç kullanmadığı veritabanı için yedek istenmez.
	if _, err := f.m.Delete(t.Context(), "blog", false); err != nil {
		t.Errorf("bitmemiş kurulum silinemedi: %v", err)
	}
}

func TestDeleteTakesAFinalBackup(t *testing.T) {
	f, _ := backupFixture(t)
	if _, err := f.m.Delete(t.Context(), "blog", false); err != nil {
		t.Fatal(err)
	}
	if names := f.backupNames(t); names != "20261225T223000Z" {
		t.Errorf("silmeden sonra liste %q", names)
	}
}

// Son yedek alındıktan sonra kesilen silme, artık duran veritabanından
// yeniden yedek istememeli.
func TestInterruptedDeleteDoesNotAskForAnotherBackup(t *testing.T) {
	f, _ := backupFixture(t)
	if err := f.store.Postgres().BeginDatabaseDelete(t.Context(), "blog"); err != nil {
		t.Fatal(err)
	}
	f.host.containers[appdb.ReleaseID].running = false
	if _, err := f.m.Delete(t.Context(), "blog", false); err != nil {
		t.Error(err)
	}
}

func TestShutdownCancelsABackup(t *testing.T) {
	f, _ := backupFixture(t)
	stopping, stop := context.WithCancel(t.Context())
	f.m.CancelJobsOn(stopping)
	f.host.longJob, f.host.onJobLogs = true, stop
	if _, err := f.m.Backup(t.Context(), "blog"); !errors.Is(err, context.Canceled) {
		t.Errorf("hata %v; kapanış yedeği kesmeliydi", err)
	}
	if f.host.containers[appdb.JobReleaseID] != nil {
		t.Error("iş konteyneri kaldı")
	}
}

// İstemci tam kayıttan önce koparsa diskteki yedek listede görünmeli.
func TestFinishedBackupSurvivesADisconnect(t *testing.T) {
	f, _ := backupFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f.host.jobOutput = func(k string) []logFrame {
		defer cancel()
		return []logFrame{{data: k + " 20261225T223000Z 9 " + strings.Repeat("a", 64) + "\n" + k + "\n"}}
	}
	if _, err := f.m.Backup(ctx, "blog"); err != nil {
		t.Fatal(err)
	}
	if f.backupNames(t) == "" {
		t.Error("alınan yedek kayda geçmedi")
	}
}
