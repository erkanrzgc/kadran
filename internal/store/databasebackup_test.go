package store

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDatabaseBackupListMirrorsTheDisk(t *testing.T) {
	s := newAppStore(t)
	seedApp(t, s, "blog")
	seedApp(t, s, "web")
	old := DatabaseBackup{Name: "20261224T223000Z", SizeBytes: 10, SHA256: strings.Repeat("a", 64)}
	recent := DatabaseBackup{Name: "20261225T223000Z", SizeBytes: 5 << 32, SHA256: strings.Repeat("b", 64)}
	for app, list := range map[string][]DatabaseBackup{"blog": {old, recent}, "web": {old}} {
		if err := s.Postgres().ReplaceDatabaseBackups(t.Context(), app, list); err != nil {
			t.Fatal(err)
		}
	}
	list := func(app string) []DatabaseBackup {
		t.Helper()
		got, err := s.Postgres().ListDatabaseBackups(t.Context(), app)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := list("blog"); !slices.Equal(got, []DatabaseBackup{recent, old}) {
		t.Errorf("liste %+v; yeniden eskiye bekleniyordu", got)
	}

	// Yarıda kalan değiştirme eski listeyi götürmemeli.
	bad := DatabaseBackup{Name: "20261226T223000Z", SHA256: "kısa"}
	if err := s.Postgres().ReplaceDatabaseBackups(t.Context(), "blog", []DatabaseBackup{recent, bad}); err == nil {
		t.Fatal("bozuk özet kabul edildi")
	}
	if got := list("blog"); len(got) != 2 {
		t.Errorf("başarısız değiştirmeden sonra %d yedek", len(got))
	}

	if err := s.Postgres().ReplaceDatabaseBackups(t.Context(), "blog", []DatabaseBackup{recent}); err != nil {
		t.Fatal(err)
	}
	if got := list("blog"); !slices.Equal(got, []DatabaseBackup{recent}) || len(list("web")) != 1 {
		t.Errorf("blog %+v, web %+v", got, list("web"))
	}
	if _, err := s.DeleteApp(t.Context(), "blog"); err != nil {
		t.Fatalf("yedeği olan uygulama silinemedi: %v", err)
	}
	if len(list("blog")) != 0 || len(list("web")) != 1 {
		t.Error("uygulama silinince yalnız onun listesi gitmeliydi")
	}
}

func TestDatabaseBackupNameRoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 25, 1, 30, 5, 999, time.FixedZone("TRT", 3*3600))
	name := DatabaseBackupName(at)
	if name != "20261224T223005Z" {
		t.Errorf("ad %q", name)
	}
	if got, err := (DatabaseBackup{Name: name}).TakenAt(); err != nil || !got.Equal(at.Truncate(time.Second)) {
		t.Errorf("an %v (hata: %v)", got, err)
	}
	if _, err := (DatabaseBackup{Name: "../x"}).TakenAt(); err == nil {
		t.Error("bozuk ad kabul edildi")
	}
}
