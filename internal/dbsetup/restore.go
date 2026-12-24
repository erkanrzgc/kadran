package dbsetup

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/erkanrzgc/kadran/internal/store"
)

// restoreTimeout, tek bir geri yüklemenin sınırıdır.
const restoreTimeout = 4 * time.Hour

// jobSwapping, geri yükleme işinin iki veritabanının adını değiştirmeden hemen
// önce yazdığı sonuç satırıdır.
const jobSwapping = "swapping"

// Restore, veritabanını seçilen yedekteki haline döndürür ve bugünkü halin
// geri yüklemeden önce alınan yedeğini verir.
//
// Yedek yeni bir veritabanına yüklenir; hata olursa çalışan veriye
// dokunulmamıştır. Eski veri sunucuda app_old adıyla sonraki geri yüklemeye
// kadar durur.
func (m *Manager) Restore(ctx context.Context, appID, name string, p Progress) (before store.DatabaseBackup, _ error) {
	unlock, err := m.jobs.take(appID)
	if err != nil {
		return store.DatabaseBackup{}, err
	}
	defer unlock()
	ctx, release := m.untilShutdown(ctx)
	defer release()

	db, err := m.store.GetDatabase(ctx, appID)
	if err != nil {
		return store.DatabaseBackup{}, err
	}
	if db.Status != store.DatabaseReady {
		return store.DatabaseBackup{}, refuse("the database of %s is not ready", appID)
	}
	list, err := m.store.ListDatabaseBackups(ctx, appID)
	if err != nil {
		return store.DatabaseBackup{}, err
	}
	i := slices.IndexFunc(list, func(b store.DatabaseBackup) bool { return b.Name == name })
	if i < 0 {
		return store.DatabaseBackup{}, refuse("there is no backup named %q — list them with: kadran db backups %s", name, appID)
	}

	if err := p.step("Backing up the current data"); err != nil {
		return store.DatabaseBackup{}, err
	}
	before, err = m.backup(ctx, db, name)
	if err != nil {
		return store.DatabaseBackup{}, refuse("the current data could not be backed up, nothing was changed (%v) — if the "+
			"database is broken: kadran db delete -skip-backup %s, then db create, then db restore", err, appID)
	}
	if err := p.step("Restoring " + name); err != nil {
		return store.DatabaseBackup{}, err
	}
	out, err := m.runJob(ctx, db, job{
		mode: modeRestore, secrets: []string{envAdminPassword, envAppPassword}, readOnly: true, timeout: restoreTimeout,
		env: map[string]string{envBackupName: name, envBackupSHA256: list[i].SHA256},
	}, p)
	if out.done {
		return before, nil
	}
	if slices.Contains(out.lines, jobSwapping) {
		return store.DatabaseBackup{}, refuse("the restore of %s was interrupted at its last step: the database has either the "+
			"old data or the restored data, never a mix — check it before running restore again", appID)
	}
	if err != nil {
		return store.DatabaseBackup{}, fmt.Errorf("the restore did not finish, the data was not changed: %w", err)
	}
	return store.DatabaseBackup{}, refuse("the restore failed, the data was not changed — the reason is above")
}
