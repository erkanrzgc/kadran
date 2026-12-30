package dbsetup

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/store"
)

func TestCheckReportsTheContainerState(t *testing.T) {
	f := newFixture(t)
	db := f.mustCreate(t)
	asked := ""
	f.m.probe = func(_ context.Context, addr string) (State, string) { asked = addr; return Accepting, "" }
	c := f.host.containers[appdb.ReleaseID]

	check := func(want State) {
		t.Helper()
		if got, why, err := f.m.Check(t.Context(), db); err != nil || got != want {
			t.Errorf("durum %d (%s, %v), %d bekleniyordu", got, why, err, want)
		}
	}
	check(Accepting)
	if asked != "172.18.0.2:5432" {
		t.Errorf("yoklanan adres %q", asked)
	}
	c.noIP = true
	check(Silent)
	c.running = false
	check(Stopped)
	// Yalnız iş konteyneri varken veritabanı yok sayılmalı.
	delete(f.host.containers, appdb.ReleaseID)
	f.host.containers[appdb.JobReleaseID] = c
	check(Missing)

	f.host.failAt = f.host.calls + 1
	if got, _, err := f.m.Check(t.Context(), db); err == nil {
		t.Errorf("okunamayan durum %d diye bildirildi", got)
	}
}

func TestReviveStartsTheStoppedContainer(t *testing.T) {
	f := newFixture(t)
	db := f.mustCreate(t)
	f.host.containers[appdb.ReleaseID].running = false
	f.host.log = nil
	recreated, err := f.m.Revive(t.Context(), db)
	if err != nil || recreated || !f.host.containers[appdb.ReleaseID].running {
		t.Errorf("yeniden kuruldu=%v, hata %v", recreated, err)
	}
	// Kaldırıp kurmak çökmenin günlüğünü silerdi.
	if !slices.Equal(f.host.log, []string{"list", "start db"}) {
		t.Errorf("çağrılar %v", f.host.log)
	}
}

func TestReviveRecreatesAMissingContainer(t *testing.T) {
	f := newFixture(t)
	db := f.mustCreate(t)
	delete(f.host.containers, appdb.ReleaseID)
	recreated, err := f.m.Revive(t.Context(), db)
	c := f.host.containers[appdb.ReleaseID]
	if err != nil || !recreated || c == nil || !c.running {
		t.Fatalf("yeniden kuruldu=%v, hata %v", recreated, err)
	}
	if v := c.opts.Volumes[0]; v.VolumeName != db.DataVolume || v.ReadOnly || v.MountPath != dataMount {
		t.Errorf("disk %+v", v)
	}
	// Disk de kaybolmuşsa boş bir veritabanı kurulmamalı.
	if mode := f.host.open(c, envMode); mode != modeExisting || len(c.opts.Env) != 1 {
		t.Errorf("tür %q, %d değişken", mode, len(c.opts.Env))
	}
}

func TestReviveRebuildsAContainerWhoseNetworkIsGone(t *testing.T) {
	f := newFixture(t)
	db := f.mustCreate(t)
	f.host.containers[appdb.ReleaseID].running = false
	f.host.containers[appdb.ReleaseID].lostNetwork = true
	f.host.log = nil
	recreated, err := f.m.Revive(t.Context(), db)
	c := f.host.containers[appdb.ReleaseID]
	if err != nil || !recreated || !c.running {
		t.Fatalf("yeniden kuruldu=%v, hata %v", recreated, err)
	}
	if v := c.opts.Volumes[0]; v.VolumeName != db.DataVolume || f.host.open(c, envMode) != modeExisting {
		t.Errorf("disk %+v", v)
	}
}

func TestReviveLeavesAChangedDatabaseAlone(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, f *fixture, db *store.AppDatabase){
		"siliniyor": func(t *testing.T, f *fixture, _ *store.AppDatabase) {
			if err := f.store.Postgres().BeginDatabaseDelete(t.Context(), "blog"); err != nil {
				t.Fatal(err)
			}
		},
		"silinmiş": func(t *testing.T, f *fixture, _ *store.AppDatabase) {
			if _, err := f.m.Delete(t.Context(), "blog", true); err != nil {
				t.Fatal(err)
			}
		},
		"yeniden kurulmuş": func(_ *testing.T, _ *fixture, db *store.AppDatabase) { db.DataVolume = "pgdata-eski" },
		"çoktan çalışıyor": func(_ *testing.T, f *fixture, _ *store.AppDatabase) {
			f.host.containers[appdb.ReleaseID].running = true
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			db := f.mustCreate(t)
			f.host.containers[appdb.ReleaseID].running = false
			change(t, f, &db)
			f.host.log = nil
			if _, err := f.m.Revive(t.Context(), db); !errors.Is(err, ErrChanged) {
				t.Errorf("hata %v, ErrChanged bekleniyordu", err)
			}
			if slices.Contains(f.host.log, "start db") {
				t.Error("değişmiş veritabanı başlatıldı")
			}
		})
	}
}
