package dbsetup

import (
	"errors"
	"fmt"
	"testing"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/store"
)

func TestDeleteRemovesTheDatabaseAndKeepsTheData(t *testing.T) {
	f := newFixture(t)
	db := f.mustCreate(t)

	f.host.jobOutput = func(string) []logFrame { return nil }
	_, err := f.m.Delete(t.Context(), "blog", false)
	wantRefusal(t, err, "-skip-backup")
	f.host.jobOutput = nil
	if c := f.host.containers[appdb.ReleaseID]; c == nil || !c.running {
		t.Fatal("reddedilen silme veritabanını durdurdu")
	}

	got, err := f.m.Delete(t.Context(), "blog", true)
	if err != nil || got.DataVolume != db.DataVolume || !got.URLRemoved {
		t.Errorf("sonuç %+v (hata: %v)", got, err)
	}
	if len(f.host.containers) != 0 || f.host.graces[appdb.ReleaseID] != stopGrace {
		t.Errorf("konteynerler %v, durma süresi %v", f.host.containers, f.host.graces[appdb.ReleaseID])
	}
	if _, ok := f.env(t)[store.DatabaseURLKey]; ok {
		t.Error("DATABASE_URL kaldı")
	}
	if _, err := f.m.Delete(t.Context(), "blog", true); !errors.Is(err, store.ErrNoDatabase) {
		t.Errorf("ikinci silme: %v, ErrNoDatabase bekleniyordu", err)
	}

	// Yeni kurulum eski verinin üstüne yazmaz.
	if again := f.mustCreate(t); again.DataVolume == db.DataVolume {
		t.Error("yeni kurulum eski diski aldı")
	}
}

func TestDeleteResumesAfterEveryInterruption(t *testing.T) {
	probe := newFixture(t)
	probe.mustCreate(t)
	start := probe.host.calls
	if _, err := probe.m.Delete(t.Context(), "blog", true); err != nil {
		t.Fatal(err)
	}
	total := probe.host.calls - start
	if total < 4 {
		t.Fatalf("yalnız %d çağrı görüldü", total)
	}
	for _, after := range []bool{false, true} {
		for n := 1; n <= total; n++ {
			t.Run(fmt.Sprintf("%d, etkiden sonra=%v", n, after), func(t *testing.T) {
				f := newFixture(t)
				f.mustCreate(t)
				f.host.failAt, f.host.failAfter = f.host.calls+n, after
				if _, err := f.m.Delete(t.Context(), "blog", true); err == nil {
					t.Fatal("kesilen silme başarılı sayıldı")
				}
				if _, err := f.store.Postgres().GetDatabase(t.Context(), "blog"); err != nil {
					t.Fatalf("konteynerler kalkmadan kayıt gitti: %v", err)
				}
				f.host.failAt = 0
				if _, err := f.m.Delete(t.Context(), "blog", true); err != nil {
					t.Fatalf("silme sürdürülemedi: %v", err)
				}
				if len(f.host.containers) != 0 {
					t.Error("konteyner kaldı")
				}
			})
		}
	}
}

func TestDeleteCleansUpHalfFinishedStates(t *testing.T) {
	t.Run("yarım kurulum", func(t *testing.T) {
		f := newFixture(t)
		f.host.brokenLogin = true
		if _, err := f.create(t.Context(), Limits{}); err == nil {
			t.Fatal("giriş başarısızken kurulum bitti")
		}
		if got, err := f.m.Delete(t.Context(), "blog", true); err != nil || got.URLRemoved {
			t.Errorf("sonuç %+v (hata: %v)", got, err)
		}
	})
	// `app delete` bu durumda `db delete`i gösteriyor; o da reddetseydi
	// uygulama hiç silinemezdi.
	t.Run("kayıtsız konteyner", func(t *testing.T) {
		f := newFixture(t)
		f.host.containers[appdb.ReleaseID] = &fakeContainer{running: true}
		if got, err := f.m.Delete(t.Context(), "blog", true); err != nil || got != (Deleted{}) {
			t.Errorf("sonuç %+v (hata: %v)", got, err)
		}
		if len(f.host.containers) != 0 {
			t.Error("konteyner kaldı")
		}
	})
}

func TestStatusReportsRecordAndContainer(t *testing.T) {
	f := newFixture(t)
	if _, err := f.m.Status(t.Context(), "blog"); !errors.Is(err, store.ErrNoDatabase) {
		t.Errorf("hata %v, ErrNoDatabase bekleniyordu", err)
	}
	f.mustCreate(t)
	for _, running := range []bool{true, false} {
		f.host.containers[appdb.ReleaseID].running = running
		// İş konteyneri çalışıyor diye veritabanı çalışıyor sayılmamalı.
		f.host.containers[appdb.JobReleaseID] = &fakeContainer{running: true}
		got, err := f.m.Status(t.Context(), "blog")
		if err != nil || got.Running != running || got.Database.Status != store.DatabaseReady {
			t.Errorf("durum %+v (hata: %v), çalışıyor=%v bekleniyordu", got, err, running)
		}
	}
}
