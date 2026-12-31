package store

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

var vacuumMu sync.Mutex

// partialPath, yedek yazılırken kullanılan geçici ad: hiçbir yedek listesinin
// desenine uymaz.
func partialPath(dest string) string {
	return filepath.Join(filepath.Dir(dest), ".partial-"+filepath.Base(dest))
}

// vacuumInto, veritabanının tutarlı kopyasını dest'e koyar. dest ancak kopya
// tamamlanıp diske indikten sonra oluşur: yarıda öldürülen süreç hedef adıyla
// boş dosya bırakıyordu ve sonraki açılış onu yedek sayıyordu.
//
// Geçici ad hedefe bağlı olduğundan kopyalar sırayla alınır.
func vacuumInto(ctx context.Context, db *sql.DB, dest string) (err error) {
	vacuumMu.Lock()
	defer vacuumMu.Unlock()
	tmp := partialPath(dest)
	if err := removeAll(tmp); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = removeAll(tmp)
		}
	}()
	// Yol bağlı parametre: dizgeye gömülmez.
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", filepath.ToSlash(tmp)); err != nil {
		return err
	}
	f, err := os.OpenFile(tmp, os.O_RDWR, 0) //nolint:gosec // yol, çağıranın kurduğu yedek yolu
	if err != nil {
		return err
	}
	// SQLite bu kopyayı kendisi diske indirmez.
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}

// removeAll, yarım kalan kopyayı ve onun günlüğünü siler.
func removeAll(path string) error {
	for _, p := range []string{path, path + "-journal"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
