package store

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/vault/vaulttest"
)

const testDatabaseURL = "postgres://app:cok-gizli@db:5432/app"

func sampleDatabase(appID string) AppDatabase {
	return AppDatabase{
		AppID: appID, SourceCommit: shaA, DataVolume: "pgdata-0123456789abcdef",
		MemoryBytes: 256 << 20, CPUMillis: 500,
		Secrets: map[string]string{"KADRAN_DB_APP_PASSWORD": "cok-gizli", DatabaseURLKey: testDatabaseURL},
	}
}

func mustCreateDatabase(t *testing.T, s *Store, appID string) AppDatabase {
	t.Helper()
	db, err := s.Postgres().CreateDatabase(t.Context(), sampleDatabase(appID))
	if err != nil {
		t.Fatalf("veritabanı kaydı açılamadı: %v", err)
	}
	return db
}

func appEnv(t *testing.T, s *Store, appID string) map[string]string {
	t.Helper()
	app, err := s.GetApp(t.Context(), appID)
	if err != nil {
		t.Fatal(err)
	}
	return app.Env
}

func setEnv(t *testing.T, s *Store, appID, key, value string) {
	t.Helper()
	if _, err := s.UpdateApp(t.Context(), appID, AppUpdate{Env: map[string]string{key: value}}); err != nil {
		t.Fatal(err)
	}
}

func TestDatabaseRecordRoundTrip(t *testing.T) {
	s := newAppStore(t)
	seedApp(t, s, "blog")
	if _, err := s.Postgres().GetDatabase(t.Context(), "blog"); !errors.Is(err, ErrNoDatabase) {
		t.Fatalf("kayıt yokken hata %v, ErrNoDatabase bekleniyordu", err)
	}
	mustCreateDatabase(t, s, "blog")

	got, err := s.Postgres().GetDatabase(t.Context(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	want := sampleDatabase("blog")
	if got.Status != DatabaseCreating || got.AppID != "blog" || got.SourceCommit != want.SourceCommit ||
		got.DataVolume != want.DataVolume || got.MemoryBytes != want.MemoryBytes ||
		got.CPUMillis != want.CPUMillis || got.CreatedAt.IsZero() {
		t.Errorf("okunan kayıt farklı: %+v", got)
	}
	// Kayıttaki değer mühürlü; açılınca uygulamaya ve ada bağlı düz metin çıkar.
	for key, plain := range want.Secrets {
		app, name, value := vaulttest.Open(t, storeTestIdentity, got.Secrets[key])
		if app != "blog" || name != key || value != plain {
			t.Errorf("%s yanlış mühürlenmiş: %s/%s", key, app, name)
		}
	}
	// Yarım kurulumda uygulama henüz bağlantı adresini almaz.
	if _, ok := appEnv(t, s, "blog")[DatabaseURLKey]; ok {
		t.Error("kurulum bitmeden DATABASE_URL yazıldı")
	}
}

func TestCreateDatabaseRefusals(t *testing.T) {
	t.Run("ikinci veritabanı", func(t *testing.T) {
		s := newAppStore(t)
		seedApp(t, s, "blog")
		first := mustCreateDatabase(t, s, "blog")
		if _, err := s.Postgres().CreateDatabase(t.Context(), sampleDatabase("blog")); !errors.Is(err, ErrDatabaseExists) {
			t.Errorf("hata %v, ErrDatabaseExists bekleniyordu", err)
		}
		got, err := s.Postgres().GetDatabase(t.Context(), "blog")
		if err != nil || got.Secrets[DatabaseURLKey] != first.Secrets[DatabaseURLKey] {
			t.Errorf("reddedilen kurulum var olan kaydı değiştirdi (hata: %v)", err)
		}
	})
	t.Run("DATABASE_URL zaten var", func(t *testing.T) {
		s := newAppStore(t)
		seedApp(t, s, "blog")
		setEnv(t, s, "blog", DatabaseURLKey, "postgres://baska")
		if _, err := s.Postgres().CreateDatabase(t.Context(), sampleDatabase("blog")); !errors.Is(err, ErrDatabaseURLTaken) {
			t.Errorf("hata %v, ErrDatabaseURLTaken bekleniyordu", err)
		}
		assertNoRows(t, s, "app_databases", "blog")
	})
	t.Run("uygulama yok", func(t *testing.T) {
		s := newAppStore(t)
		if _, err := s.Postgres().CreateDatabase(t.Context(), sampleDatabase("yok")); !errors.Is(err, ErrAppNotFound) {
			t.Errorf("hata %v, ErrAppNotFound bekleniyordu", err)
		}
	})
	t.Run("kasa kapalı", func(t *testing.T) {
		s := newAppStore(t)
		seedApp(t, s, "blog")
		s.sealer = nil
		if _, err := s.Postgres().CreateDatabase(t.Context(), sampleDatabase("blog")); err == nil ||
			strings.Contains(err.Error(), "cok-gizli") {
			t.Errorf("hata %v — parola içermeyen bir ret bekleniyordu", err)
		}
		assertNoRows(t, s, "app_databases", "blog")
	})
}

func TestFinishDatabaseCreatePublishesTheURL(t *testing.T) {
	s := newAppStore(t)
	seedApp(t, s, "blog")
	seedApp(t, s, "shop")
	setEnv(t, s, "blog", "MODE", "prod")
	mode := appEnv(t, s, "blog")["MODE"]
	db := mustCreateDatabase(t, s, "blog")
	mustCreateDatabase(t, s, "shop")

	if err := s.Postgres().FinishDatabaseCreate(t.Context(), "blog"); err != nil {
		t.Fatal(err)
	}
	env := appEnv(t, s, "blog")
	if env[DatabaseURLKey] != db.Secrets[DatabaseURLKey] {
		t.Error("uygulamanın DATABASE_URL'i kayıttaki mühürlü değer değil")
	}
	if env["MODE"] != mode {
		t.Error("var olan değişken değişti")
	}
	if _, ok := appEnv(t, s, "shop")[DatabaseURLKey]; ok {
		t.Error("başka uygulamaya DATABASE_URL yazıldı")
	}

	// Yalnız biten kurulumlar gözetilir.
	ready, err := s.Postgres().ReadyDatabases(t.Context())
	if err != nil || len(ready) != 1 || ready[0].AppID != "blog" || ready[0].Status != DatabaseReady {
		t.Errorf("hazır veritabanları %+v (hata: %v), yalnız blog bekleniyordu", ready, err)
	}
}

// Silme başladıktan sonra biten bir kurulum, kaydı yeniden "hazır" yapıp
// silinmekte olan veritabanını gözetime geri sokmamalı.
func TestFinishDatabaseCreateDoesNotReviveADelete(t *testing.T) {
	s := newAppStore(t)
	seedApp(t, s, "blog")
	mustCreateDatabase(t, s, "blog")
	if err := s.Postgres().BeginDatabaseDelete(t.Context(), "blog"); err != nil {
		t.Fatal(err)
	}
	if err := s.Postgres().FinishDatabaseCreate(t.Context(), "blog"); err == nil {
		t.Error("silinmekte olan veritabanının kurulumu bitirildi")
	}
	if got, err := s.Postgres().GetDatabase(t.Context(), "blog"); err != nil || got.Status != DatabaseDeleting {
		t.Errorf("durum %q (hata: %v), deleting bekleniyordu", got.Status, err)
	}
	if _, ok := appEnv(t, s, "blog")[DatabaseURLKey]; ok {
		t.Error("silinmekte olan veritabanının adresi uygulamaya yazıldı")
	}
}

// Kurulum sürerken kullanıcı kendi adresini yazdıysa üstüne yazılmaz ve kayıt
// "hazır" olmaz: iki değişiklik tek işlemde.
func TestFinishDatabaseCreateNeverOverwritesTheUsersURL(t *testing.T) {
	s := newAppStore(t)
	seedApp(t, s, "blog")
	mustCreateDatabase(t, s, "blog")
	setEnv(t, s, "blog", DatabaseURLKey, "postgres://benim")
	mine := appEnv(t, s, "blog")[DatabaseURLKey]

	if err := s.Postgres().FinishDatabaseCreate(t.Context(), "blog"); !errors.Is(err, ErrDatabaseURLTaken) {
		t.Errorf("hata %v, ErrDatabaseURLTaken bekleniyordu", err)
	}
	if appEnv(t, s, "blog")[DatabaseURLKey] != mine {
		t.Error("kullanıcının DATABASE_URL'i değişti")
	}
	if got, err := s.Postgres().GetDatabase(t.Context(), "blog"); err != nil || got.Status != DatabaseCreating {
		t.Errorf("durum %q (hata: %v), creating bekleniyordu", got.Status, err)
	}
}

func TestDeleteDatabaseRemovesOnlyItsOwnURL(t *testing.T) {
	for _, tc := range []struct {
		name    string
		userURL string
		removed bool
	}{
		{name: "Kadran'ın yazdığı adres kalkar", removed: true},
		{name: "kullanıcının değiştirdiği adres kalır", userURL: "postgres://benim"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newAppStore(t)
			seedApp(t, s, "blog")
			setEnv(t, s, "blog", "MODE", "prod")
			mustCreateDatabase(t, s, "blog")
			if err := s.Postgres().FinishDatabaseCreate(t.Context(), "blog"); err != nil {
				t.Fatal(err)
			}
			if tc.userURL != "" {
				setEnv(t, s, "blog", DatabaseURLKey, tc.userURL)
			}

			if _, err := s.Postgres().FinishDatabaseDelete(t.Context(), "blog"); err == nil {
				t.Fatal("silme başlamadan kayıt silindi")
			}
			if err := s.Postgres().BeginDatabaseDelete(t.Context(), "blog"); err != nil {
				t.Fatal(err)
			}
			if ready, err := s.Postgres().ReadyDatabases(t.Context()); err != nil || len(ready) != 0 {
				t.Errorf("silinen veritabanı hâlâ gözetiliyor: %v (hata: %v)", ready, err)
			}
			// Yarıda kalan silme yeniden başlatılabilir.
			if err := s.Postgres().BeginDatabaseDelete(t.Context(), "blog"); err != nil {
				t.Errorf("silme yeniden başlatılamadı: %v", err)
			}

			removed, err := s.Postgres().FinishDatabaseDelete(t.Context(), "blog")
			if err != nil || removed != tc.removed {
				t.Errorf("adres kalktı mı: %v (hata: %v), %v bekleniyordu", removed, err, tc.removed)
			}
			env := appEnv(t, s, "blog")
			if _, ok := env[DatabaseURLKey]; ok == tc.removed {
				t.Errorf("silmeden sonra DATABASE_URL var mı: %v", ok)
			}
			if _, ok := env["MODE"]; !ok {
				t.Error("başka bir değişken silindi")
			}
			assertNoRows(t, s, "app_databases", "blog")
		})
	}
}

func TestDatabaseOperationsNeedARecord(t *testing.T) {
	s := newAppStore(t)
	seedApp(t, s, "blog")
	_, deleteErr := s.Postgres().FinishDatabaseDelete(t.Context(), "blog")
	for name, err := range map[string]error{
		"FinishDatabaseCreate": s.Postgres().FinishDatabaseCreate(t.Context(), "blog"),
		"BeginDatabaseDelete":  s.Postgres().BeginDatabaseDelete(t.Context(), "blog"),
		"FinishDatabaseDelete": deleteErr,
	} {
		if !errors.Is(err, ErrNoDatabase) {
			t.Errorf("%s: hata %v, ErrNoDatabase bekleniyordu", name, err)
		}
	}
}

func TestDeleteAppRefusesWhileDatabaseRecordExists(t *testing.T) {
	s := newAppStore(t)
	seedApp(t, s, "blog")
	seedApp(t, s, "shop")
	mustCreateDatabase(t, s, "blog")

	if _, err := s.DeleteApp(t.Context(), "blog"); !errors.Is(err, ErrAppHasDatabase) {
		t.Errorf("hata %v, ErrAppHasDatabase bekleniyordu", err)
	}
	if _, err := s.GetApp(t.Context(), "blog"); err != nil {
		t.Errorf("reddedilen silme uygulamayı bozdu: %v", err)
	}
	if _, err := s.DeleteApp(t.Context(), "shop"); err != nil {
		t.Errorf("veritabanı olmayan uygulama silinemedi: %v", err)
	}
}

// Kontrol veritabanının yedeği, parolaların tek mühürlü kopyasını da taşır.
func TestDatabaseRecordSurvivesSnapshotAndRestore(t *testing.T) {
	s := newAppStore(t)
	seedApp(t, s, "blog")
	want := mustCreateDatabase(t, s, "blog")

	snapshot, err := s.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "kadran.db")
	if _, err := Restore(t.Context(), target, snapshot.Path); err != nil {
		t.Fatal(err)
	}
	restored, err := Open(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = restored.Close() }()
	got, err := restored.Postgres().GetDatabase(t.Context(), "blog")
	if err != nil || got.Secrets[DatabaseURLKey] != want.Secrets[DatabaseURLKey] || got.DataVolume != want.DataVolume {
		t.Errorf("yedekten dönen kayıt farklı (hata: %v): %+v", err, got)
	}
}

func TestRestoreDatabaseURLNeverOverwrites(t *testing.T) {
	s := newAppStore(t)
	seedApp(t, s, "blog")
	db := mustCreateDatabase(t, s, "blog")
	if _, err := s.Postgres().RestoreDatabaseURL(t.Context(), "blog"); err == nil {
		t.Error("kurulumu bitmemiş veritabanının adresi eklendi")
	}
	if err := s.Postgres().FinishDatabaseCreate(t.Context(), "blog"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateApp(t.Context(), "blog", AppUpdate{EnvRemove: []string{DatabaseURLKey}}); err != nil {
		t.Fatal(err)
	}
	if restored, err := s.Postgres().RestoreDatabaseURL(t.Context(), "blog"); err != nil || !restored {
		t.Errorf("eklendi=%v, hata %v", restored, err)
	}
	if got := appEnv(t, s, "blog")[DatabaseURLKey]; got != db.Secrets[DatabaseURLKey] {
		t.Error("adres kayıttaki değil")
	}
	setEnv(t, s, "blog", DatabaseURLKey, "postgres://benim")
	mine := appEnv(t, s, "blog")[DatabaseURLKey]
	if restored, err := s.Postgres().RestoreDatabaseURL(t.Context(), "blog"); err != nil || restored || appEnv(t, s, "blog")[DatabaseURLKey] != mine {
		t.Errorf("kullanıcının adresi ezildi (eklendi=%v, hata %v)", restored, err)
	}
}

func TestSetDatabaseCommit(t *testing.T) {
	s := newAppStore(t)
	seedApp(t, s, "blog")
	if err := s.Postgres().SetDatabaseCommit(t.Context(), "blog", "x"); !errors.Is(err, ErrNoDatabase) {
		t.Errorf("hata %v", err)
	}
	mustCreateDatabase(t, s, "blog")
	if err := s.Postgres().SetDatabaseCommit(t.Context(), "blog", strings.Repeat("e", 40)); err != nil {
		t.Fatal(err)
	}
	if db, err := s.Postgres().GetDatabase(t.Context(), "blog"); err != nil || db.SourceCommit != strings.Repeat("e", 40) {
		t.Errorf("commit %q (hata: %v)", db.SourceCommit, err)
	}
}

func TestSetDatabaseVolume(t *testing.T) {
	s := newAppStore(t)
	seedApp(t, s, "blog")
	mustCreateDatabase(t, s, "blog")
	db, err := s.Postgres().GetDatabase(t.Context(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	old := db.DataVolume
	if err := s.Postgres().SetDatabaseVolume(t.Context(), "blog", old, "yeni"); err == nil {
		t.Error("kurulumu bitmemiş kaydın diski değişti")
	}
	if err := s.Postgres().FinishDatabaseCreate(t.Context(), "blog"); err != nil {
		t.Fatal(err)
	}
	if err := s.Postgres().SetDatabaseVolume(t.Context(), "blog", "baska", "yeni"); err == nil {
		t.Error("kayıt başka bir diski gösterirken değişti")
	}
	if err := s.Postgres().SetDatabaseVolume(t.Context(), "blog", old, "yeni"); err != nil {
		t.Fatal(err)
	}
	if db, err := s.Postgres().GetDatabase(t.Context(), "blog"); err != nil || db.DataVolume != "yeni" {
		t.Errorf("disk %q (hata: %v)", db.DataVolume, err)
	}
}
