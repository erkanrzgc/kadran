package store

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const testRedisURL = "redis://:cok-gizli@redis:6379/0"

func sampleRedis(appID string) AppDatabase {
	return AppDatabase{
		AppID: appID, SourceCommit: shaA, DataVolume: "redisdata-0123456789abcdef",
		MemoryBytes: 128 << 20, CPUMillis: 500,
		Secrets: map[string]string{RedisURLKey: testRedisURL},
	}
}

// Bir uygulamada ikisi yan yana durur (K-172): birinin kaydı, adresi, yedek
// listesi ve silinmesi ötekine dokunmaz.
func TestRedisAndPostgresRecordsAreIndependent(t *testing.T) {
	s := newAppStore(t)
	seedApp(t, s, "blog")
	ctx, pg, redis := t.Context(), s.Postgres(), s.Redis()

	mustCreateDatabase(t, s, "blog")
	if _, err := redis.GetDatabase(ctx, "blog"); !errors.Is(err, ErrNoDatabase) || !strings.Contains(err.Error(), "no Redis server") {
		t.Fatalf("yalnız Postgres varken hata %v", err)
	}
	if _, err := redis.CreateDatabase(ctx, sampleRedis("blog")); err != nil {
		t.Fatalf("Postgres varken Redis kaydı açılamadı: %v", err)
	}
	if _, err := redis.CreateDatabase(ctx, sampleRedis("blog")); !errors.Is(err, ErrDatabaseExists) || !strings.Contains(err.Error(), "Redis server") {
		t.Errorf("ikinci Redis için hata %v", err)
	}
	for _, d := range []*Databases{pg, redis} {
		if err := d.FinishDatabaseCreate(ctx, "blog"); err != nil {
			t.Fatal(err)
		}
	}
	env := appEnv(t, s, "blog")
	if env[DatabaseURLKey] == "" || env[RedisURLKey] == "" {
		t.Fatalf("adreslerden biri eksik: %d değişken", len(env))
	}

	backup := func(name string) []DatabaseBackup {
		return []DatabaseBackup{{Name: name, SizeBytes: 1, SHA256: strings.Repeat("a", 64)}}
	}
	pgBackup, redisBackup := backup("20261226T010000Z"), backup("20261226T020000Z")
	if err := errors.Join(pg.ReplaceDatabaseBackups(ctx, "blog", pgBackup),
		redis.ReplaceDatabaseBackups(ctx, "blog", redisBackup)); err != nil {
		t.Fatal(err)
	}

	if err := redis.BeginDatabaseDelete(ctx, "blog"); err != nil {
		t.Fatal(err)
	}
	if ready, err := pg.ReadyDatabases(ctx); err != nil || len(ready) != 1 || ready[0].DataVolume != sampleDatabase("blog").DataVolume {
		t.Errorf("Redis silinirken Postgres hazır değil: %+v %v", ready, err)
	}
	if ready, err := redis.ReadyDatabases(ctx); err != nil || len(ready) != 0 {
		t.Errorf("silinen Redis hazır görünüyor: %+v %v", ready, err)
	}
	if removed, err := redis.FinishDatabaseDelete(ctx, "blog"); err != nil || !removed {
		t.Fatalf("Redis silinemedi: %v %v", removed, err)
	}
	env = appEnv(t, s, "blog")
	if _, ok := env[RedisURLKey]; ok || env[DatabaseURLKey] == "" {
		t.Error("Redis silinince yanlış adres kaldırıldı")
	}
	for d, want := range map[*Databases][]DatabaseBackup{pg: pgBackup, redis: redisBackup} {
		if got, err := d.ListDatabaseBackups(ctx, "blog"); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s yedekleri %+v (%v), %+v bekleniyordu", d.kind.noun, got, err, want)
		}
	}
}

func TestRedisRefusesATakenURL(t *testing.T) {
	s := newAppStore(t)
	seedApp(t, s, "blog")
	setEnv(t, s, "blog", RedisURLKey, "redis://baska")
	if _, err := s.Redis().CreateDatabase(t.Context(), sampleRedis("blog")); !errors.Is(err, ErrDatabaseURLTaken) ||
		!strings.Contains(err.Error(), RedisURLKey) {
		t.Errorf("hata %v", err)
	}
}

func TestDeleteAppRefusesWhileRedisRecordExists(t *testing.T) {
	s := newAppStore(t)
	seedApp(t, s, "blog")
	redis := s.Redis()
	if _, err := redis.CreateDatabase(t.Context(), sampleRedis("blog")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteApp(t.Context(), "blog"); !errors.Is(err, ErrAppHasDatabase) || !strings.Contains(err.Error(), "Redis server") {
		t.Errorf("hata %v", err)
	}
	// Yedek listesi kaydın ardından da kalır; uygulama silinirken takılmamalı.
	if err := errors.Join(redis.BeginDatabaseDelete(t.Context(), "blog"),
		redis.ReplaceDatabaseBackups(t.Context(), "blog", []DatabaseBackup{
			{Name: "20261226T020000Z", SizeBytes: 1, SHA256: strings.Repeat("a", 64)},
		})); err != nil {
		t.Fatal(err)
	}
	if _, err := redis.FinishDatabaseDelete(t.Context(), "blog"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteApp(t.Context(), "blog"); err != nil {
		t.Errorf("Redis'i silinmiş uygulama silinemedi: %v", err)
	}
}
