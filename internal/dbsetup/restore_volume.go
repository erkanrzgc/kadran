package dbsetup

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/erkanrzgc/kadran/internal/execclient"
	"github.com/erkanrzgc/kadran/internal/store"
)

// backupMount, yükleme işinde yedek diskinin bağlandığı yerdir.
const backupMount = "/backups"

// jobEmptied, yükleme işinin "diski boşaltmaya başlıyorum" satırıdır.
const jobEmptied = "emptied"

// restoreToVolume, yedeği ikinci bir diske yükler ve sunucuyu ona geçirir.
// Çalışan verinin diskine hiçbir aşamada yazılmaz.
func (m *Manager) restoreToVolume(
	ctx context.Context, db store.AppDatabase, chosen store.DatabaseBackup, p Progress,
) (Restored, error) {
	// Yükleme bellekte verinin ikinci bir kopyasını açar.
	_, free, ok := m.memory()
	if !ok {
		return Restored{}, refuse("could not read the server's free memory")
	}
	if db.MemoryBytes > free {
		return Restored{}, refuse("loading the backup can take %s of memory but the server has only %s free, nothing was changed",
			megabytes(db.MemoryBytes), megabytes(free))
	}
	next := db
	var err error
	if next.DataVolume, err = siblingVolume(db.DataVolume); err != nil {
		return Restored{}, err
	}

	// Yükleme eş diski boşaltır. Yarıda kalmış bir geçişten sonra sağlam veri
	// orada olabilir: önce bugünkü sunucunun çalıştığı görülür.
	works, err := m.checkLogin(ctx, db, p)
	if err != nil {
		return Restored{}, err
	}
	if !works {
		short := strings.TrimPrefix(m.engine.command, "kadran ")
		return Restored{}, refuse("the %s did not accept a login, nothing was changed — if it is broken: "+
			"%s delete -skip-backup %s, then %s create, then %s restore",
			m.engine.name, m.engine.command, db.AppID, short, short)
	}
	if err := m.loadVolume(ctx, next, chosen, p); err != nil {
		return Restored{}, err
	}
	before, err := m.backupBeforeSwap(ctx, db, chosen.Name, p)
	if err != nil {
		m.discardVolume(ctx, next)
		return Restored{}, err
	}
	if err := m.switchVolume(ctx, db, next, before.Name, p); err != nil {
		return Restored{}, err
	}
	return Restored{Previous: before, OldVolume: db.DataVolume}, nil
}

// siblingVolume, bir veri diskinin eşinin adıdır: son hanenin son biti
// değişir, eşin eşi diskin kendisidir. Böylece yarıda kalan her deneme aynı
// diski yeniden kullanır ve değiştirilen veri bir sonraki geri yüklemeye kadar durur.
func siblingVolume(name string) (string, error) {
	last := len(name) - 1
	if last < 0 {
		return "", fmt.Errorf("the data volume has no name")
	}
	digit, err := strconv.ParseUint(name[last:], 16, 4)
	if err != nil {
		return "", fmt.Errorf("unexpected data volume name %q: %w", name, err)
	}
	return name[:last] + strconv.FormatUint(digit^1, 16), nil
}

// loadVolume, yedeği next'in diskine yükler. Başarısız yükleme diski yalnız
// kendisi boşaltmaya başladıysa temizler: reddedilen bir yedek, orada duran
// önceki veriyi silmemeli. Satırı kaybolursa yarım yükleme diskte kalır.
func (m *Manager) loadVolume(ctx context.Context, next store.AppDatabase, b store.DatabaseBackup, p Progress) error {
	if err := p.step("Loading " + b.Name + " next to the current data"); err != nil {
		return err
	}
	out, err := m.runJob(ctx, next, job{
		mode: modeLoad, timeout: loadTimeout,
		env: map[string]string{envBackupName: b.Name, envBackupSHA256: b.SHA256},
		volumes: []execclient.VolumeMount{
			{VolumeName: next.DataVolume, MountPath: m.engine.dataMount},
			{VolumeName: m.engine.dumpVolume, MountPath: backupMount, ReadOnly: true},
		},
	}, p)
	if !out.done && slices.Contains(out.lines, jobEmptied) {
		m.discardVolume(ctx, next)
	}
	if err != nil {
		return fmt.Errorf("the backup was not loaded, the data was not changed: %w", err)
	}
	if !out.done {
		return refuse("the backup could not be loaded, the data was not changed — the reason is above")
	}
	return nil
}

// switchVolume, sunucuyu yüklenen diske geçirir; giriş yapılamazsa eskisine
// döner. Başladıktan sonra istemcinin kopması onu kesmez. backup, eski verinin
// az önce alınan yedeğidir.
func (m *Manager) switchVolume(ctx context.Context, old, next store.AppDatabase, backup string, p Progress) error {
	err := p.step("Switching to the restored data")
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		m.discardVolume(ctx, next)
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), replaceTimeout)
	defer cancel()

	works, err := m.moveToVolume(ctx, next, p)
	if works {
		return nil
	}
	reason := "it did not accept a login"
	if err != nil {
		reason = err.Error()
	}
	back, err := m.moveToVolume(ctx, old, p)
	if err != nil {
		return fmt.Errorf("the restored data could not be used (%s) and going back failed too — the data from before is "+
			"in the volume %s and in the backup %s, see: %s status %s: %w",
			reason, old.DataVolume, backup, m.engine.command, old.AppID, err)
	}
	if !back {
		return refuse("the restored data could not be used (%s) and the %s no longer accepts a login with the old data — "+
			"it is in the volume %s and in the backup %s, see: %s status %s",
			reason, m.engine.name, old.DataVolume, backup, m.engine.command, old.AppID)
	}
	m.discardVolume(ctx, next)
	return refuse("the restored data could not be used (%s), the %s is back on the data from before", reason, m.engine.name)
}

// moveToVolume, konteyneri db'nin diskiyle yeniden kurar ve giriş dener.
//
// Kayıt, eski konteyner kaldırıldıktan SONRA ve yenisi kurulmadan ÖNCE değişir:
// kaydın göstermediği bir diskte hiçbir an konteyner yoktur. Arada ölen
// kadrand'dan sonra gözetmen sunucuyu kayıttaki diskle kurar.
func (m *Manager) moveToVolume(ctx context.Context, db store.AppDatabase, p Progress) (works bool, _ error) {
	if err := m.remove(ctx, db.AppID, m.engine.releaseID); err != nil {
		return false, err
	}
	cur, err := m.dbs.GetDatabase(ctx, db.AppID)
	if err != nil {
		return false, err
	}
	if cur.DataVolume != db.DataVolume {
		if err := m.dbs.SetDatabaseVolume(ctx, db.AppID, cur.DataVolume, db.DataVolume); err != nil {
			return false, err
		}
	}
	return m.restartWith(ctx, db, p)
}

// discardVolume, sunucunun kullanmadığı bir veri diskini boşaltır. Yapamazsa
// diskte yer tutar; sonraki geri yükleme onu baştan siler.
func (m *Manager) discardVolume(ctx context.Context, unused store.AppDatabase) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	out, err := m.runJob(ctx, unused, job{
		mode: modeDiscard, timeout: finishTimeout,
		volumes: []execclient.VolumeMount{{VolumeName: unused.DataVolume, MountPath: m.engine.dataMount}},
	}, Progress{})
	if err != nil || !out.done {
		slog.Warn("could not empty the loaded but unused volume",
			"service", m.engine.name, "app", unused.AppID, "volume", unused.DataVolume, "error", err)
	}
}
