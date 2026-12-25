package dbsetup

import (
	"context"
	"fmt"
	"time"

	"github.com/erkanrzgc/kadran/internal/store"
)

// replaceTimeout, yeni imajla başlatma ve gerekirse eskisine dönme sınırıdır;
// iki giriş denemesinin toplamından uzun.
const replaceTimeout = 2*checkTimeout + 5*time.Minute

// Upgrade, veritabanını bu kadrand'ın commit'indeki imaja geçirir. Yeni imajla
// giriş yapılamazsa eskisine döner.
//
// Commit zaten aynıysa imajı yeniden derler, veritabanı çalışmaya devam eder.
// İki durumda da kaybolmuş konteyneri önce kayıttaki commit'ten kurar: elle
// silinen imaj için gözetmenin yapabileceği bir şey yok.
func (m *Manager) Upgrade(ctx context.Context, appID string, p Progress) (store.AppDatabase, error) {
	unlock, err := m.jobs.take(appID)
	if err != nil {
		return store.AppDatabase{}, err
	}
	defer unlock()

	db, err := m.store.GetDatabase(ctx, appID)
	if err != nil {
		return store.AppDatabase{}, err
	}
	if db.Status != store.DatabaseReady {
		return store.AppDatabase{}, refuse("the %s of %s is not ready", m.engine.name, appID)
	}
	if db.SourceCommit != m.commit {
		if err := m.checkSource(ctx, appID); err != nil {
			return store.AppDatabase{}, err
		}
	}
	if err := m.repair(ctx, db, p); err != nil {
		return store.AppDatabase{}, err
	}
	if db.SourceCommit == m.commit {
		return db, nil
	}

	next := db
	next.SourceCommit = m.commit
	if err := p.step("Building the new " + m.engine.product + " image"); err != nil {
		return store.AppDatabase{}, err
	}
	if err := m.buildImage(ctx, next, p); err != nil {
		return store.AppDatabase{}, err
	}
	if err := p.step("Backing up the current data"); err != nil {
		return store.AppDatabase{}, err
	}
	if _, err := m.backup(ctx, db, ""); err != nil {
		return store.AppDatabase{}, refuse("the backup before the upgrade failed, nothing was changed (%v)", err)
	}
	if err := p.step("Restarting the " + m.engine.name); err != nil {
		return store.AppDatabase{}, err
	}
	if err := m.replace(ctx, db, next, p); err != nil {
		return store.AppDatabase{}, err
	}
	return next, nil
}

// repair, veritabanını kayıttaki commit'in imajıyla çalışır hale getirir ve
// giriş dener: yükseltme başarısız olursa dönülecek yer burası.
//
// Giriş denemesi de o imajdan bir konteynerdir. Başka sürüme geçilirken imaj
// yalnız bu deneme başlatılamazsa derlenir: eski bir imaj artık derlenemiyor
// olabilir ve bu, yeni sürüme geçmeyi engellememeli.
func (m *Manager) repair(ctx context.Context, db store.AppDatabase, p Progress) error {
	_, found, err := m.server(ctx, db.AppID)
	if err != nil {
		return err
	}
	if found && db.SourceCommit != m.commit {
		if works, err := m.checkLogin(ctx, db, p); err == nil {
			return m.loginResult(works)
		}
	}
	if err := p.step("Rebuilding the current " + m.engine.product + " image"); err != nil {
		return err
	}
	if err := m.buildImage(ctx, db, p); err != nil {
		return err
	}
	check := m.checkLogin
	if !found {
		if err := p.step("Starting the missing " + m.engine.name + " container"); err != nil {
			return err
		}
		check = m.restartWith
	}
	works, err := check(ctx, db, p)
	if err != nil {
		return err
	}
	return m.loginResult(works)
}

func (m *Manager) loginResult(works bool) error {
	if works {
		return nil
	}
	return refuse("the %s did not accept a login, nothing was upgraded — it may be stopped, or its password "+
		"was changed; its last log lines are above", m.engine.name)
}

// replace, konteyneri yeni imajla değiştirir. İstemci koparsa da sürer: yarıda
// bırakmak veritabanını durmuş bırakırdı.
//
// Kayıt ancak giriş kanıtlanınca değişir. Tam arada ölen kadrand geride yeni
// imajla çalışan, eski commit'i yazılı bir veritabanı bırakır; yeniden
// çalıştırılan yükseltme onu düzeltir.
func (m *Manager) replace(ctx context.Context, old, next store.AppDatabase, p Progress) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), replaceTimeout)
	defer cancel()

	works, err := m.restartWith(ctx, next, p)
	if works {
		return m.store.SetDatabaseCommit(ctx, next.AppID, next.SourceCommit)
	}
	reason := "it did not accept a login"
	if err != nil {
		reason = err.Error()
	}
	back, err := m.restartWith(ctx, old, p)
	if err != nil {
		return fmt.Errorf("the new version failed (%s) and going back failed too: %w", reason, err)
	}
	if !back {
		return refuse("the new version failed (%s) and the old one no longer accepts a login — "+
			"the data is still on disk, see: %s status %s", reason, m.engine.command, old.AppID)
	}
	return refuse("the new version failed (%s), the %s is back on the old one", reason, m.engine.name)
}

// restartWith, konteyneri db'nin commit'indeki imajla yeniden kurar ve giriş
// dener.
func (m *Manager) restartWith(ctx context.Context, db store.AppDatabase, p Progress) (works bool, _ error) {
	if err := m.recreate(ctx, db); err != nil {
		return false, err
	}
	return m.checkLogin(ctx, db, p)
}
