package dbsetup

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/erkanrzgc/kadran/internal/store"
)

// backupTimeout, tek bir yedeğin sınırıdır; asılı kalan bir iş sonraki
// yedekleri sonsuza kadar engellemesin.
const backupTimeout = 2 * time.Hour

// Backup, veritabanının bir yedeğini alır ve diskte kalan yedekleri kaydeder.
// Uygulamanın kilidini istemez.
func (m *Manager) Backup(ctx context.Context, appID string, p Progress) (store.DatabaseBackup, error) {
	unlock, err := m.jobs.take(appID)
	if err != nil {
		return store.DatabaseBackup{}, err
	}
	defer unlock()

	// Kayıt kilidin altında okunuyor: az önce silinmiş olabilir.
	db, err := m.store.GetDatabase(ctx, appID)
	if err != nil {
		return store.DatabaseBackup{}, err
	}
	if db.Status != store.DatabaseReady {
		return store.DatabaseBackup{}, refuse("the database of %s is not ready", appID)
	}
	return m.backup(ctx, db, p)
}

// Backups, uygulamanın yedeklerini yeniden eskiye döndürür; veritabanı
// silinmiş olsa da.
func (m *Manager) Backups(ctx context.Context, appID string) ([]store.DatabaseBackup, error) {
	if _, err := m.store.GetApp(ctx, appID); err != nil {
		return nil, err
	}
	return m.store.ListDatabaseBackups(ctx, appID)
}

// backup, işin kilidi alınmışken çağrılır.
func (m *Manager) backup(ctx context.Context, db store.AppDatabase, p Progress) (store.DatabaseBackup, error) {
	name := store.DatabaseBackupName(m.now())
	out, err := m.runJob(ctx, db, job{
		mode: modeBackup, secret: envAdminPassword, timeout: backupTimeout,
		env: map[string]string{envBackupName: name},
	}, p)
	if err != nil {
		return store.DatabaseBackup{}, fmt.Errorf("could not back up the database: %w", err)
	}
	if !out.done {
		return store.DatabaseBackup{}, refuse("the backup of %s did not finish; older backups were kept", db.AppID)
	}
	var taken store.DatabaseBackup
	list := make([]store.DatabaseBackup, 0, len(out.lines))
	for _, line := range out.lines {
		b, err := parseBackup(line)
		if err != nil {
			return store.DatabaseBackup{}, err
		}
		if b.Name == name {
			taken = b
		}
		list = append(list, b)
	}
	if taken.Name == "" {
		return store.DatabaseBackup{}, fmt.Errorf("the backup job did not report the new backup %s", name)
	}

	// Yedek diskte; bağlantı tam şu anda koparsa da kayda geçsin.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	if err := m.store.ReplaceDatabaseBackups(ctx, db.AppID, list); err != nil {
		return store.DatabaseBackup{}, err
	}
	return taken, nil
}

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// parseBackup, giriş betiğinin "<ad> <bayt> <sha256>" satırını okur.
func parseBackup(line string) (store.DatabaseBackup, error) {
	fields := strings.Fields(line)
	if len(fields) != 3 || !sha256Hex.MatchString(fields[2]) {
		return store.DatabaseBackup{}, fmt.Errorf("unexpected line from the backup job: %q", line)
	}
	size, err := strconv.ParseUint(fields[1], 10, 63)
	if err != nil || size == 0 {
		return store.DatabaseBackup{}, fmt.Errorf("unexpected backup size: %q", line)
	}
	b := store.DatabaseBackup{Name: fields[0], SizeBytes: size, SHA256: fields[2]}
	if _, err := b.TakenAt(); err != nil {
		return store.DatabaseBackup{}, err
	}
	return b, nil
}

// jobLocks, veritabanı başına en çok bir işe izin verir: hepsi aynı adlı
// konteyneri kullanıyor. Bekletmez, reddeder.
type jobLocks struct {
	mu   sync.Mutex
	busy map[string]struct{}
}

func (l *jobLocks) take(appID string) (release func(), _ error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.busy[appID]; ok {
		return nil, refuse("another job is running on the database of %s, probably a backup — try again when it ends", appID)
	}
	if l.busy == nil {
		l.busy = map[string]struct{}{}
	}
	l.busy[appID] = struct{}{}
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(l.busy, appID)
	}, nil
}
