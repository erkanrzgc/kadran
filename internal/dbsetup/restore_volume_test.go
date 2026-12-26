package dbsetup

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/store"
)

// redisBackupFixture, bir yedeği olan çalışan bir Redis kurar.
func redisBackupFixture(t *testing.T) (*fixture, store.AppDatabase, string) {
	t.Helper()
	f, _ := redisFixture(t)
	now := time.Date(2026, 12, 25, 22, 30, 0, 0, time.UTC)
	f.m.now = func() time.Time { now = now.Add(time.Hour); return now }
	db, err := f.create(t.Context(), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.m.Backup(t.Context(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	f.host.jobs = nil
	f.host.contents[db.DataVolume] = "önceki"
	return f, db, b.Name
}

// wantSameVolume: sunucu konteyneri varsa kaydın gösterdiği disktedir. Diskin
// adını döndürür.
func (f *fixture) wantSameVolume(t *testing.T) string {
	t.Helper()
	rec, err := f.m.dbs.GetDatabase(context.Background(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	if c := f.host.containers[appdb.ReleaseID]; c != nil && c.opts.Volumes[0].VolumeName != rec.DataVolume {
		t.Errorf("konteyner %s diskinde, kayıt %s diyor", c.opts.Volumes[0].VolumeName, rec.DataVolume)
	}
	return rec.DataVolume
}

func TestSiblingVolume(t *testing.T) {
	for name, want := range map[string]string{
		"redisdata-0123456789abcdef": "redisdata-0123456789abcdee",
		"redisdata-0123456789abcdee": "redisdata-0123456789abcdef",
		"redisdata-0000000000000009": "redisdata-0000000000000008",
	} {
		if got, err := siblingVolume(name); err != nil || got != want || !appdb.ReservedVolume(got) {
			t.Errorf("%s: %q (hata: %v)", name, got, err)
		}
	}
	for _, name := range []string{"", "redisdata-x"} {
		if got, err := siblingVolume(name); err == nil {
			t.Errorf("%q: %q", name, got)
		}
	}
}

func TestRedisRestoreMovesToASecondVolume(t *testing.T) {
	f, db, name := redisBackupFixture(t)
	got, err := f.m.Restore(t.Context(), "blog", name, Progress{})
	if err != nil {
		t.Fatal(err)
	}
	disk := f.wantSameVolume(t)
	if disk == db.DataVolume || got.OldVolume != db.DataVolume || f.host.contents[disk] != name || got.Previous.Name == name {
		t.Errorf("disk %q, sonuç %+v", disk, got)
	}
	if jobs := strings.Join(f.host.jobs, " "); jobs != "check load backup check" {
		t.Errorf("işler %q", jobs)
	}
	// Veri diski olmayan bir sunucu yerine boşunu açmamalı.
	if mode := f.host.open(f.host.containers[appdb.ReleaseID], envMode); mode != modeExisting {
		t.Errorf("sunucu %q türüyle kuruldu", mode)
	}

	// Geri dönüş ilk diski yeniden kullanır: üçüncü bir disk birikmez.
	back, err := f.m.Restore(t.Context(), "blog", got.Previous.Name, Progress{})
	if err != nil || f.wantSameVolume(t) != db.DataVolume || back.OldVolume != disk {
		t.Errorf("geri dönüş %+v (hata: %v)", back, err)
	}
}

func TestRedisRestoreRefusals(t *testing.T) {
	silent := func(string) []logFrame { return []logFrame{{data: "bozuk\n", isStderr: true}} }
	emptied := func(token string) []logFrame { return []logFrame{{data: token + " " + jobEmptied + "\n"}} }
	for reason, tc := range map[string]struct {
		mode, mentions, jobs string
		output               func(string) []logFrame
		breakRestored        bool
		keepsSibling         bool
		free                 uint64
	}{
		"yedek reddedildi":     {mode: modeLoad, mentions: "was not changed", jobs: "check load", keepsSibling: true},
		"yükleme yarıda kaldı": {mode: modeLoad, output: emptied, mentions: "was not changed", jobs: "check load discard"},
		"önceki hal alınamadı": {mode: modeBackup, mentions: "kadran redis delete -skip-backup blog, then redis create, then redis restore", jobs: "check load backup discard"},
		"yeni veri açılmadı":   {breakRestored: true, mentions: "back on the data from before", jobs: "check load backup check check discard"},
		"bellek yetmiyor":      {free: 1 << 20, mentions: "only 1 MB free", keepsSibling: true},
	} {
		t.Run(reason, func(t *testing.T) {
			f, db, name := redisBackupFixture(t)
			f.host.brokenMode, f.host.brokenOutput = tc.mode, silent
			if tc.output != nil {
				f.host.brokenOutput = tc.output
			}
			sibling, err := siblingVolume(db.DataVolume)
			if err != nil {
				t.Fatal(err)
			}
			f.host.contents[sibling] = "daha eski"
			if tc.breakRestored {
				f.host.brokenVolume = sibling
			}
			if tc.free != 0 {
				f.m.memory = func() (uint64, uint64, bool) { return 1 << 30, tc.free, true }
			}
			_, err = f.m.Restore(t.Context(), "blog", name, Progress{})
			wantRefusal(t, err, tc.mentions)
			if disk := f.wantSameVolume(t); disk != db.DataVolume || !f.host.containers[appdb.ReleaseID].running {
				t.Errorf("sunucu eski verisiyle çalışmıyor (%s)", disk)
			}
			if _, left := f.host.contents[sibling]; left != tc.keepsSibling {
				t.Errorf("eş diskteki veri duruyor: %v", left)
			}
			if jobs := strings.Join(f.host.jobs, " "); jobs != tc.jobs {
				t.Errorf("işler %q", jobs)
			}
		})
	}
}

// Yürütücünün her çağrısı ya yapılmadan ya da yapılıp yanıtı kaybolarak
// kesilir. Konteyner hiçbir zaman kaydın göstermediği bir diskte kalmamalı;
// gözetmen ve yeniden deneme her noktadan toparlamalı.
func TestRedisRestoreSurvivesEveryFailure(t *testing.T) {
	for _, after := range []bool{false, true} {
		steps := 0
		for at := 1; ; at++ {
			f, db, name := redisBackupFixture(t)
			f.host.calls, f.host.failAt, f.host.failAfter = 0, at, after
			_, err := f.m.Restore(t.Context(), "blog", name, Progress{})
			if f.host.calls < at {
				break
			}
			steps++
			f.host.failAt = 0
			disk := f.wantSameVolume(t)
			if f.host.contents[db.DataVolume] != "önceki" {
				t.Errorf("%d (yapıldı=%v): önceki veri silindi", at, after)
			}
			if err == nil && f.host.contents[disk] != name {
				t.Errorf("%d (yapıldı=%v): başarı dendi, veri eski", at, after)
			}
			rec, getErr := f.m.dbs.GetDatabase(t.Context(), "blog")
			if getErr != nil {
				t.Fatal(getErr)
			}
			if c := f.host.containers[appdb.ReleaseID]; c == nil || !c.running {
				if _, err := f.m.Revive(t.Context(), rec); err != nil {
					t.Fatalf("%d (yapıldı=%v): gözetmen kaldıramadı: %v", at, after, err)
				}
				f.wantSameVolume(t)
			}
			if _, err := f.m.Restore(t.Context(), "blog", name, Progress{}); err != nil {
				t.Errorf("%d (yapıldı=%v): yeniden deneme: %v", at, after, err)
			}
			if f.host.contents[f.wantSameVolume(t)] != name {
				t.Errorf("%d (yapıldı=%v): yeniden denemede veri gelmedi", at, after)
			}
		}
		if steps < 20 {
			t.Fatalf("yalnız %d çağrı kesildi", steps)
		}
	}
}

// kadrand'ın kendisi ölürse dönüş adımı da çalışmaz: kayıt her kurulumdan
// ÖNCE değişmiş olmalı.
func TestRedisRecordMovesBeforeTheContainer(t *testing.T) {
	f, host := redisFixture(t)
	db, err := f.create(t.Context(), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.m.Backup(t.Context(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	f.m.now = func() time.Time { return time.Now().Add(time.Hour) }
	seen := 0
	host.onCreate = func(releaseID, volume string) {
		if releaseID != appdb.RedisReleaseID {
			return
		}
		seen++
		rec, err := f.m.dbs.GetDatabase(t.Context(), "blog")
		if err != nil || rec.DataVolume != volume {
			t.Errorf("sunucu %s diskiyle kurulurken kayıt %s diyordu (hata: %v)", volume, rec.DataVolume, err)
		}
	}
	if f.host.brokenVolume, err = siblingVolume(db.DataVolume); err != nil {
		t.Fatal(err)
	}
	_, err = f.m.Restore(t.Context(), "blog", b.Name, Progress{})
	wantRefusal(t, err, "back on the data from before")
	if seen != 2 {
		t.Errorf("sunucu %d kez kuruldu, gidiş ve dönüş bekleniyordu", seen)
	}
}

// Geçiş yarıda kaldıysa sağlam veri eş diskte olabilir: girişi kabul etmeyen
// bir sunucunun geri yüklemesi o diske dokunmamalı.
func TestRedisRestoreKeepsTheOldVolumeOfABrokenServer(t *testing.T) {
	f, db, name := redisBackupFixture(t)
	if _, err := f.m.Restore(t.Context(), "blog", name, Progress{}); err != nil {
		t.Fatal(err)
	}
	f.host.jobs, f.host.brokenVolume = nil, f.wantSameVolume(t)
	_, err := f.m.Restore(t.Context(), "blog", name, Progress{})
	wantRefusal(t, err, "nothing was changed — if it is broken: kadran redis delete -skip-backup blog, then redis create, then redis restore")
	if jobs := strings.Join(f.host.jobs, " "); jobs != "check" || f.host.contents[db.DataVolume] != "önceki" {
		t.Errorf("işler %q, eski disk %q", jobs, f.host.contents[db.DataVolume])
	}
}

// Dönüş de başarısızsa kullanıcı eski verisinin yerini öğrenmeli.
func TestRedisRestoreSaysWhereTheOldDataIs(t *testing.T) {
	for reason, breakBack := range map[string]func(f *fixture){
		"dönüş kurulamadı": func(f *fixture) { f.host.failAt = f.host.calls + 1 },
		"dönüş açılmadı":   func(f *fixture) { f.host.brokenLogin = true },
	} {
		t.Run(reason, func(t *testing.T) {
			f, host := redisFixture(t)
			db, err := f.create(t.Context(), Limits{})
			if err != nil {
				t.Fatal(err)
			}
			b, err := f.m.Backup(t.Context(), "blog")
			if err != nil {
				t.Fatal(err)
			}
			f.m.now = func() time.Time { return time.Now().Add(time.Hour) }
			f.host.contents[db.DataVolume] = "önceki"
			if f.host.brokenVolume, err = siblingVolume(db.DataVolume); err != nil {
				t.Fatal(err)
			}
			host.onCreate = func(releaseID, volume string) {
				if releaseID == appdb.RedisReleaseID && volume == db.DataVolume {
					breakBack(f)
				}
			}
			_, err = f.m.Restore(t.Context(), "blog", b.Name, Progress{})
			before := f.host.dumps[len(f.host.dumps)-1]
			if err == nil || !strings.Contains(err.Error(), "in the volume "+db.DataVolume+" and in the backup "+before) {
				t.Errorf("hata: %v", err)
			}
			if f.host.contents[db.DataVolume] != "önceki" {
				t.Error("eski veri silindi")
			}
		})
	}
}

func TestRedisRestoreAndDisconnect(t *testing.T) {
	for during, wantRestored := range map[string]bool{modeLoad: false, modeCheck: true} {
		t.Run(during, func(t *testing.T) {
			f, db, name := redisBackupFixture(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f.host.onJobLogs = func() {
				if f.host.open(f.host.containers[appdb.JobReleaseID], envMode) == during && (during == modeLoad || slices.Contains(f.host.jobs, modeBackup)) {
					cancel()
				}
			}
			_, err := f.m.Restore(ctx, "blog", name, Progress{})
			if disk := f.wantSameVolume(t); (err == nil) != wantRestored || (disk != db.DataVolume) != wantRestored {
				t.Errorf("hata %v, disk %s", err, disk)
			}
			if !f.host.containers[appdb.ReleaseID].running {
				t.Error("sunucu durmuş kaldı")
			}
		})
	}
}

func TestRedisUpgrade(t *testing.T) {
	f, db, _ := redisBackupFixture(t)
	next := strings.Repeat("d", 40)
	f.m.commit = next
	got, err := f.m.Upgrade(t.Context(), "blog", Progress{})
	if err != nil || got.SourceCommit != next || f.wantSameVolume(t) != db.DataVolume {
		t.Fatalf("yükseltme %+v (hata: %v)", got, err)
	}
	// Redis parolalarını yalnız ortamından bilir.
	if c := f.host.containers[appdb.ReleaseID]; c.opts.CommitSHA != next || c.opts.Env[envAdminPassword] == "" || c.opts.Env[envAppPassword] == "" {
		t.Errorf("yeni konteyner %s, parola eksik", c.opts.CommitSHA)
	}
}
