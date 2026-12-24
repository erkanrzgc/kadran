package dbsetup

import (
	"context"
	"errors"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/store"
)

// Deleted, silmeden geriye ne kaldığını söyler.
type Deleted struct {
	// DataVolume, diskte bırakılan verinin adı; kayıt yoksa boş.
	DataVolume string
	// URLRemoved, DATABASE_URL'in uygulamadan kaldırıldığını söyler;
	// kullanıcı değiştirdiyse kaldırılmaz.
	URLRemoved bool
}

// Delete, veritabanının konteynerlerini ve kaydını kaldırır; veri diskte
// kalır. Yarıda kalırsa yeniden çağrılabilir. Kaydı olmayan bir konteyneri de
// kaldırır: `app delete` o durumda bu işlemi gösteriyor.
//
// skipBackup yoksa önce son bir yedek alınır; alınamazsa hiçbir şey silinmez.
// Yarıda kalmış bir silmede o karar çoktan verilmiştir, yeniden sorulmaz.
func (m *Manager) Delete(ctx context.Context, appID string, skipBackup bool) (Deleted, error) {
	unlock, err := m.jobs.take(appID)
	if err != nil {
		return Deleted{}, err
	}
	defer unlock()
	db, err := m.store.GetDatabase(ctx, appID)
	recorded := err == nil
	if err != nil && !errors.Is(err, store.ErrNoDatabase) {
		return Deleted{}, err
	}
	if !recorded {
		containers, listErr := m.exec.ListDatabase(ctx, appID)
		if listErr != nil {
			return Deleted{}, listErr
		}
		if len(containers) == 0 {
			return Deleted{}, err
		}
	}
	if !skipBackup && db.Status != store.DatabaseDeleting {
		if db.Status != store.DatabaseReady {
			return Deleted{}, refuse("the database was never finished, so there is nothing to back up — " +
				"delete it with -skip-backup")
		}
		if _, err := m.backup(ctx, db, Progress{}); err != nil {
			return Deleted{}, refuse("the final backup failed, nothing was deleted (%v) — "+
				"to delete the database without it, add -skip-backup", err)
		}
	}

	if recorded {
		if err := m.store.BeginDatabaseDelete(ctx, appID); err != nil {
			return Deleted{}, err
		}
	}
	for _, releaseID := range []string{appdb.JobReleaseID, appdb.ReleaseID} {
		if err := m.remove(ctx, appID, releaseID); err != nil {
			return Deleted{}, err
		}
	}
	if !recorded {
		return Deleted{}, nil
	}
	urlRemoved, err := m.store.FinishDatabaseDelete(ctx, appID)
	if err != nil {
		return Deleted{}, err
	}
	return Deleted{DataVolume: db.DataVolume, URLRemoved: urlRemoved}, nil
}
