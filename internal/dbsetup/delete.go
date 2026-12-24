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
func (m *Manager) Delete(ctx context.Context, appID string, skipBackup bool) (Deleted, error) {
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
	if !skipBackup {
		return Deleted{}, refuse("database backups are not available yet — " +
			"to delete the database without a final backup, add -skip-backup")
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
