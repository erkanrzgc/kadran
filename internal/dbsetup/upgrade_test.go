package dbsetup

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/store"
)

var newCommit = strings.Repeat("e", 40)

func (f *fixture) upgrade(ctx context.Context) (store.AppDatabase, error) {
	return f.m.Upgrade(ctx, "blog", Progress{
		Step:   func(s string) error { f.steps = append(f.steps, s); return nil },
		Output: func(data []byte, _ bool) error { f.out.Write(data); return nil },
	})
}

// runs, kayıtla çalışan konteynerin commit'ini karşılaştırır.
func (f *fixture) runs(t *testing.T, commit string) {
	t.Helper()
	db, err := f.store.Postgres().GetDatabase(t.Context(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	c := f.host.containers[appdb.ReleaseID]
	if c == nil || !c.running || c.opts.CommitSHA != commit || db.SourceCommit != commit {
		t.Errorf("kayıt %.4s, konteyner %+v; %.4s bekleniyordu", db.SourceCommit, c, commit)
	}
	// Kurulum türüyle başlasaydı kaybolan bir disk boş veritabanı olurdu.
	if c != nil && (f.host.open(c, envMode) != modeExisting || c.opts.Volumes[0].VolumeName != db.DataVolume) {
		t.Errorf("tür %s, disk %s", f.host.open(c, envMode), c.opts.Volumes[0].VolumeName)
	}
}

func TestUpgradeMovesToTheServersCommit(t *testing.T) {
	f, _ := backupFixture(t)
	f.m.commit = newCommit
	db, err := f.upgrade(t.Context())
	if err != nil || db.SourceCommit != newCommit {
		t.Fatalf("%+v (hata: %v)", db, err)
	}
	f.runs(t, newCommit)
	if len(f.host.dumps) != 1 {
		t.Errorf("yükseltmeden önce %d yedek alındı", len(f.host.dumps))
	}
	if f.host.graces[appdb.ReleaseID] != stopGrace {
		t.Error("eski konteyner düzgün kapatılmadı")
	}
}

func TestFailedUpgradeGoesBack(t *testing.T) {
	f, _ := backupFixture(t)
	f.m.commit, f.host.brokenCommit = newCommit, newCommit
	_, err := f.upgrade(t.Context())
	wantRefusal(t, err, "back on the old one")
	f.runs(t, testCommit)
}

func TestUpgradeNeedsABackup(t *testing.T) {
	f, _ := backupFixture(t)
	f.m.commit = newCommit
	f.host.brokenMode, f.host.brokenOutput = modeBackup, func(string) []logFrame { return nil }
	f.host.log = nil
	_, err := f.upgrade(t.Context())
	wantRefusal(t, err, "nothing was changed")
	if slices.Contains(f.host.log, "stop db") {
		t.Error("yedek alınamadan veritabanı durduruldu")
	}
}

// Yedekten sonra kopan istemci veritabanını durmuş bırakmamalı.
func TestDisconnectDoesNotStopAnUpgrade(t *testing.T) {
	f, _ := backupFixture(t)
	f.m.commit = newCommit
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if _, err := f.m.Upgrade(ctx, "blog", Progress{Step: func(s string) error {
		if s == "Restarting the database" {
			cancel()
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	f.runs(t, newCommit)
}

func TestUpgradeRefusesACommitTheAppUses(t *testing.T) {
	f, _ := backupFixture(t)
	f.m.commit = newCommit
	if _, err := f.store.StartRelease(t.Context(), "blog", newCommit); err != nil {
		t.Fatal(err)
	}
	f.host.log = nil
	_, err := f.upgrade(t.Context())
	wantRefusal(t, err, "same name")
	if len(f.host.log) != 0 {
		t.Errorf("çağrılar %v", f.host.log)
	}
}

// İmajı da konteyneri de elle silinmiş veritabanı.
func TestUpgradeRebuildsALostContainer(t *testing.T) {
	for name, commit := range map[string]string{"aynı sürüm": testCommit, "yeni sürüm": newCommit} {
		t.Run(name, func(t *testing.T) {
			f, _ := backupFixture(t)
			f.m.commit = commit
			delete(f.host.containers, appdb.ReleaseID)
			delete(f.host.images, testCommit)
			if _, err := f.upgrade(t.Context()); err != nil {
				t.Fatal(err)
			}
			f.runs(t, commit)
		})
	}
}

func TestSameVersionKeepsRunning(t *testing.T) {
	f, _ := backupFixture(t)
	delete(f.host.images, testCommit)
	f.host.log = nil
	if _, err := f.upgrade(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !f.host.images[testCommit] || slices.Contains(f.host.log, "stop db") {
		t.Errorf("çağrılar %v", f.host.log)
	}
}

func TestCreateRestoresALostURL(t *testing.T) {
	f := newFixture(t)
	db := f.mustCreate(t)
	remove := func() {
		t.Helper()
		if _, err := f.store.UpdateApp(t.Context(), "blog", store.AppUpdate{EnvRemove: []string{store.DatabaseURLKey}}); err != nil {
			t.Fatal(err)
		}
	}
	remove()
	f.host.log = nil
	if _, err := f.create(t.Context(), Limits{}); err != nil {
		t.Fatal(err)
	}
	if f.env(t)[store.DatabaseURLKey] != db.Secrets[store.DatabaseURLKey] || len(f.host.log) != 0 {
		t.Errorf("adres geri gelmedi ya da sunucuya dokunuldu: %v", f.host.log)
	}
	// Kullanıcının kendi değeri ve istenen kota sessizce yutulmaz.
	_, err := f.create(t.Context(), Limits{})
	wantRefusal(t, err, "already has a database")
	remove()
	_, err = f.create(t.Context(), Limits{MemoryBytes: 1 << 30})
	wantRefusal(t, err, "already has a database")
}

// Eski imajı silinmiş ama konteyneri çalışan veritabanı yeni sürüme geçebilmeli.
func TestUpgradeRebuildsAMissingOldImage(t *testing.T) {
	f, _ := backupFixture(t)
	f.m.commit = newCommit
	delete(f.host.images, testCommit)
	if _, err := f.upgrade(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.runs(t, newCommit)
	if !f.host.images[testCommit] {
		t.Error("dönülecek imaj yok")
	}
}

// Zaten giriş kabul etmeyen veritabanında yeni sürüm de "başarısız" görünürdü.
func TestUpgradeNeedsAWorkingLogin(t *testing.T) {
	f, _ := backupFixture(t)
	f.m.commit, f.host.brokenLogin = newCommit, true
	f.host.log = nil
	_, err := f.upgrade(t.Context())
	wantRefusal(t, err, "nothing was upgraded")
	if slices.Contains(f.host.log, "stop db") || slices.Contains(f.host.log, "build") {
		t.Errorf("çağrılar %v", f.host.log)
	}
}
