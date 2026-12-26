package dbsetup

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/store"
)

const (
	// loadTimeout, bir yedeğin yüklenmesinin sınırıdır.
	loadTimeout = 4 * time.Hour
	// swapTimeout, giriş betiğinin deneme süresinden (SWAP_SECONDS) uzundur.
	// kadrand kapanırken de bu kadar beklenebilir.
	swapTimeout = time.Minute
)

// jobUnchanged, değiştirme işinin "veri kesinlikle değişmedi" satırıdır.
const jobUnchanged = "unchanged"

// Restored, geri yüklemeden geriye ne kaldığını söyler.
type Restored struct {
	// Previous, bugünkü halin değiştirmeden hemen önce alınan yedeği.
	Previous store.DatabaseBackup
	// OldVolume, değiştirilen verinin durduğu disk; veri aynı diskte
	// kaldıysa (Postgres, app_old) boş.
	OldVolume string
}

// Restore, veritabanını seçilen yedekteki haline döndürür.
//
// Üç ayrı iştir: yedek çalışan verinin YANINA yüklenir, bugünkü veri
// yedeklenir, adlar değiştirilir. Uzun sürebilen ilk ikisi çalışan veriye
// yazmaz: istemci koptuktan sonra yaşamayı sürdüren bir iş bile onu
// değiştiremez. Yedek, yükleme başardıktan sonra alınır; yüklenemeyen bir
// yedeği yeniden denemek eskileri tüketmez. Eski veri sunucuda app_old adıyla kalır.
// Redis aynı sırayı ikinci bir diskle izler (restoreToVolume).
func (m *Manager) Restore(ctx context.Context, appID, name string, p Progress) (Restored, error) {
	unlock, err := m.jobs.take(appID)
	if err != nil {
		return Restored{}, err
	}
	defer unlock()
	ctx, release := m.untilShutdown(ctx)
	defer release()

	db, chosen, err := m.findBackup(ctx, appID, name)
	if err != nil {
		return Restored{}, err
	}
	if m.engine.restoresToVolume {
		return m.restoreToVolume(ctx, db, chosen, p)
	}
	if err := m.load(ctx, db, chosen, p); err != nil {
		m.discard(ctx, db)
		return Restored{}, err
	}
	before, err := m.backupBeforeSwap(ctx, db, name, p)
	if err != nil {
		m.discard(ctx, db)
		return Restored{}, err
	}
	if err := m.swap(ctx, db, p); err != nil {
		return Restored{}, err
	}
	return Restored{Previous: before}, nil
}

func (m *Manager) findBackup(ctx context.Context, appID, name string) (store.AppDatabase, store.DatabaseBackup, error) {
	db, err := m.dbs.GetDatabase(ctx, appID)
	if err != nil {
		return store.AppDatabase{}, store.DatabaseBackup{}, err
	}
	if db.Status != store.DatabaseReady {
		return store.AppDatabase{}, store.DatabaseBackup{}, refuse("the %s of %s is not ready", m.engine.name, appID)
	}
	list, err := m.dbs.ListDatabaseBackups(ctx, appID)
	if err != nil {
		return store.AppDatabase{}, store.DatabaseBackup{}, err
	}
	i := slices.IndexFunc(list, func(b store.DatabaseBackup) bool { return b.Name == name })
	if i < 0 {
		return store.AppDatabase{}, store.DatabaseBackup{}, refuse(
			"there is no backup named %q — list them with: %s backups %s", name, m.engine.command, appID)
	}
	return db, list[i], nil
}

// load, yedeği çalışan verinin yanına yükler.
func (m *Manager) load(ctx context.Context, db store.AppDatabase, b store.DatabaseBackup, p Progress) error {
	if err := p.step("Loading " + b.Name + " next to the current data"); err != nil {
		return err
	}
	out, err := m.runJob(ctx, db, job{
		mode: modeLoad, secrets: []string{envAdminPassword, envAppPassword}, readOnly: true, timeout: loadTimeout,
		env: map[string]string{envBackupName: b.Name, envBackupSHA256: b.SHA256},
	}, p)
	if err != nil {
		return fmt.Errorf("the backup was not loaded, the data was not changed: %w", err)
	}
	if !out.done {
		return refuse("the backup could not be loaded, the data was not changed — the reason is above")
	}
	return nil
}

// backupBeforeSwap, bugünkü verinin yedeğini alır. Seçilen yedek budanmaz:
// değiştirme başarısız olursa yeniden gerekecek.
func (m *Manager) backupBeforeSwap(ctx context.Context, db store.AppDatabase, name string, p Progress) (store.DatabaseBackup, error) {
	if err := p.step("Backing up the current data"); err != nil {
		return store.DatabaseBackup{}, err
	}
	before, err := m.backup(ctx, db, name)
	if err != nil {
		short := strings.TrimPrefix(m.engine.command, "kadran ")
		return store.DatabaseBackup{}, refuse("the current data could not be backed up, nothing was changed (%v) — if the "+
			"%s is broken: %s delete -skip-backup %s, then %s create, then %s restore",
			err, m.engine.name, m.engine.command, db.AppID, short, short)
	}
	return before, nil
}

// swap, yüklenen veriyi yerine koyar. Başladıktan sonra istemcinin kopması ya
// da kadrand'ın kapanması onu kesmez: sonucu bilmemek beklemekten kötü.
func (m *Manager) swap(ctx context.Context, db store.AppDatabase, p Progress) error {
	err := p.step("Switching to the restored data")
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		m.discard(ctx, db)
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), swapTimeout)
	defer cancel()
	out, err := m.runJob(ctx, db, job{
		mode: modeSwap, secrets: []string{envAdminPassword}, readOnly: true, timeout: swapTimeout,
	}, p)
	if out.done {
		return nil
	}
	if slices.Contains(out.lines, jobUnchanged) {
		m.discard(ctx, db)
		return refuse("the restored data could not be put in place, the data was not changed — the reason is above")
	}
	slog.Error("database restore ended without a known result", "app", db.AppID, "error", err)
	return refuse("the last step of the restore ended without an answer: the database of %s has either the old data or "+
		"the restored data, never a mix — check it before running restore again", db.AppID)
}

// discard, yerine konmayan yüklemeyi siler. Yapamazsa diskte yer tutar;
// sonraki geri yükleme onu baştan siler.
func (m *Manager) discard(ctx context.Context, db store.AppDatabase) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	out, err := m.runJob(ctx, db, job{
		mode: modeDiscard, secrets: []string{envAdminPassword}, readOnly: true, timeout: finishTimeout,
	}, Progress{})
	if err != nil || !out.done {
		slog.Warn("could not remove the loaded but unused database", "app", db.AppID, "error", err)
	}
}
