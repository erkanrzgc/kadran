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
		return store.AppDatabase{}, refuse("the database of %s is not ready", appID)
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
	if err := p.step("Building the new Postgres image"); err != nil {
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
	if err := p.step("Restarting the database"); err != nil {
		return store.AppDatabase{}, err
	}
	if err := m.replace(ctx, db, next, p); err != nil {
		return store.AppDatabase{}, err
	}
	return next, nil
}

// repair, imajı aynı commit'te kalınacaksa ya da konteyner kaybolmuşsa yeniden
// derler, kaybolan konteyneri veri diskiyle kurar.
func (m *Manager) repair(ctx context.Context, db store.AppDatabase, p Progress) error {
	_, found, err := m.server(ctx, db.AppID)
	if err != nil {
		return err
	}
	if found && db.SourceCommit != m.commit {
		return nil
	}
	if err := p.step("Rebuilding the current Postgres image"); err != nil {
		return err
	}
	if err := m.buildImage(ctx, db, p); err != nil || found {
		return err
	}
	if err := p.step("Starting the missing database container"); err != nil {
		return err
	}
	works, err := m.restartWith(ctx, db, p)
	if err == nil && !works {
		err = refuse("the database container was rebuilt but did not accept a login — its last log lines are above")
	}
	return err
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
			"the data is still on disk, see: kadran db status %s", reason, old.AppID)
	}
	return refuse("the new version failed (%s), the database is back on the old one", reason)
}

// restartWith, konteyneri db'nin commit'indeki imajla yeniden kurar ve giriş
// dener.
func (m *Manager) restartWith(ctx context.Context, db store.AppDatabase, p Progress) (works bool, _ error) {
	if err := m.recreate(ctx, db); err != nil {
		return false, err
	}
	return m.checkLogin(ctx, db, p)
}
