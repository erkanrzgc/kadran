package store

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

// Yedek alınırken öldürülen süreç hedef adı taşıyan boş bir dosya bırakmıştı
// (GCP, 28 Aralık 2026). Sonraki açılış onu "yedek var" sayıp göçü yedeksiz yaptı.
func TestInterruptedBackupIsTakenAgain(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "kadran.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	seedApp(t, db, "blog")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	dest := path + backupSuffix + "9999_yeni"
	for _, name := range []string{dest, dest + "-journal", partialPath(dest), partialPath(dest) + "-journal"} {
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	next := realMigrations(t)
	next["migrations/9999_yeni.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE yeni (id INTEGER);")}
	withMigrations(t, next)
	if db, err = Open(ctx, path); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	if got := backupsOf(t, path); len(got) != 1 || got[0] != dest {
		t.Fatalf("yedekler: %v", got)
	}
	withMigrations(t, realMigrations(t))
	snap, err := Open(ctx, dest)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = snap.Close() }()
	if _, err := snap.GetApp(ctx, "blog"); err != nil {
		t.Errorf("yedek boş kaldı: %v", err)
	}
}

// Yarıda kalan kopya hedef adı almaz ve listede görünmez.
func TestVacuumIntoLeavesNoHalfFile(t *testing.T) {
	db, path := newSnapshotStore(t)
	dest := filepath.Join(filepath.Dir(path), snapshotPrefix+"20261231T000000Z"+snapshotExt)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := vacuumInto(ctx, db.db, dest); err == nil {
		t.Fatal("iptal edilen kopya başarılı sayıldı")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("hedef adıyla dosya kaldı: %v", err)
	}
	if err := vacuumInto(t.Context(), db.db, dest); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dest); err != nil || fi.Size() == 0 {
		t.Fatalf("kopya: %v, %v", fi, err)
	}
	if _, err := os.Stat(partialPath(dest)); !os.IsNotExist(err) {
		t.Errorf("geçici dosya kaldı: %v", err)
	}

	// Kopya hedefe değil geçici ada yazılır: o ad kullanılamıyorsa hiç başlamaz.
	next := dest + ".next"
	if err := os.MkdirAll(filepath.Join(partialPath(next), "dolu"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := vacuumInto(t.Context(), db.db, next); err == nil {
		t.Error("kopya geçici ada yazılmadı")
	}
}

// Elle alınan yedek zamanlayıcıyla aynı saniyeye düşebilir.
func TestSnapshotsInTheSameSecond(t *testing.T) {
	db, _ := newSnapshotStore(t)
	now := time.Now()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			info, err := db.snapshotAt(t.Context(), now)
			if err != nil {
				t.Error(err)
			} else if err := validateSnapshot(t.Context(), info.Path); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

// Yarış Linux'ta çoğu koşuda görünmez; sırayı doğrudan ölç.
func TestSnapshotsWaitForEachOther(t *testing.T) {
	db, _ := newSnapshotStore(t)
	snapshotMu.Lock()
	done := make(chan error, 1)
	go func() {
		_, err := db.snapshotAt(context.Background(), time.Now())
		done <- err
	}()
	select {
	case <-done:
		t.Error("ikinci yedek ilkini beklemedi")
		snapshotMu.Unlock()
		return
	case <-time.After(time.Second):
	}
	snapshotMu.Unlock()
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestEmptySafetyCopyIsTakenAgain(t *testing.T) {
	_, path := newSnapshotStore(t)
	if err := os.MkdirAll(SnapshotDir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	for i := range 30 {
		name := restorePrefix + time.Now().UTC().Add(time.Duration(i)*time.Second).Format(snapshotStamp) + snapshotExt
		if err := os.WriteFile(filepath.Join(SnapshotDir(path), name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	safety, err := safetyCopy(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateSnapshot(t.Context(), safety); err != nil {
		t.Error(err)
	}
}
