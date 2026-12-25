package dbsetup

import (
	"context"
	"errors"

	"github.com/erkanrzgc/kadran/internal/store"
)

// Deleted, silmeden geriye ne kaldığını söyler.
type Deleted struct {
	// DataVolume, diskte bırakılan verinin adı; kayıt yoksa boş.
	DataVolume string
	// URLRemoved, adresin uygulamadan kaldırıldığını söyler;
	// kullanıcı değiştirdiyse kaldırılmaz.
	URLRemoved bool
}

// Delete, veritabanının konteynerlerini ve kaydını kaldırır; veri diskte
// kalır. Yarıda kalırsa yeniden çağrılabilir. Kaydı olmayan bir konteyneri de
// kaldırır: `app delete` o durumda bu işlemi gösteriyor.
//
// skipBackup yoksa hazır bir veritabanının önce son bir yedeği alınır;
// alınamazsa hiçbir şey silinmez. Kurulumu bitmemiş veritabanını uygulama hiç
// kullanmadı; yarıda kalmış silmede ise karar çoktan verildi.
func (m *Manager) Delete(ctx context.Context, appID string, skipBackup bool) (Deleted, error) {
	unlock, err := m.jobs.take(appID)
	if err != nil {
		return Deleted{}, err
	}
	defer unlock()
	db, err := m.dbs.GetDatabase(ctx, appID)
	recorded := err == nil
	if err != nil && !errors.Is(err, store.ErrNoDatabase) {
		return Deleted{}, err
	}
	if !recorded {
		containers, listErr := m.containers(ctx, appID)
		if listErr != nil {
			return Deleted{}, listErr
		}
		if len(containers) == 0 {
			return Deleted{}, err
		}
	}
	if !skipBackup && db.Status == store.DatabaseReady {
		if m.engine.noBackups {
			return Deleted{}, refuse("a %s cannot be backed up yet, nothing was deleted — "+
				"to delete it without a backup, add -skip-backup", m.engine.name)
		}
		if _, err := m.backup(ctx, db, ""); err != nil {
			return Deleted{}, refuse("the final backup failed, nothing was deleted (%v) — "+
				"to delete the %s without it, add -skip-backup", err, m.engine.name)
		}
	}

	if recorded {
		if err := m.dbs.BeginDatabaseDelete(ctx, appID); err != nil {
			return Deleted{}, err
		}
	}
	for _, releaseID := range []string{m.engine.jobReleaseID, m.engine.releaseID} {
		if err := m.remove(ctx, appID, releaseID); err != nil {
			return Deleted{}, err
		}
	}
	if !recorded {
		return Deleted{}, nil
	}
	urlRemoved, err := m.dbs.FinishDatabaseDelete(ctx, appID)
	if err != nil {
		return Deleted{}, err
	}
	return Deleted{DataVolume: db.DataVolume, URLRemoved: urlRemoved}, nil
}
