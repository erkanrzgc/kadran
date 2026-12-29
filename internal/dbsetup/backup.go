package dbsetup

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/store"
)

// backupTimeout, tek bir yedeğin sınırıdır; asılı kalan bir iş sonraki
// yedekleri sonsuza kadar engellemesin.
const backupTimeout = 2 * time.Hour

// Backup, veritabanının bir yedeğini alır ve diskte kalan yedekleri kaydeder.
// Uygulamanın kilidini istemez.
func (m *Manager) Backup(ctx context.Context, appID string) (store.DatabaseBackup, error) {
	unlock, err := m.jobs.take(appID)
	if err != nil {
		return store.DatabaseBackup{}, err
	}
	defer unlock()

	// Kayıt kilidin altında okunuyor: az önce silinmiş olabilir.
	db, err := m.dbs.GetDatabase(ctx, appID)
	if err != nil {
		return store.DatabaseBackup{}, err
	}
	if db.Status != store.DatabaseReady {
		return store.DatabaseBackup{}, refuse("the %s of %s is not ready", m.engine.name, appID)
	}
	return m.backup(ctx, db, "")
}

// Backups, uygulamanın yedeklerini yeniden eskiye döndürür; veritabanı
// silinmiş olsa da.
func (m *Manager) Backups(ctx context.Context, appID string) ([]store.DatabaseBackup, error) {
	if _, err := m.store.GetApp(ctx, appID); err != nil {
		return nil, err
	}
	return m.dbs.ListDatabaseBackups(ctx, appID)
}

// backup, işin kilidi alınmışken çağrılır. Başarısız işin son satırları yalnız
// günlüğe yazılır: içinde tablo adları olabilir, sebebin başka izi de kalmıyor.
//
// keep, budanmayacak yedeğin adıdır; boş olabilir.
func (m *Manager) backup(ctx context.Context, db store.AppDatabase, keep string) (store.DatabaseBackup, error) {
	ctx, release := m.untilShutdown(ctx)
	defer release()

	name, err := m.freeBackupName(ctx, db.AppID)
	if err != nil {
		return store.DatabaseBackup{}, err
	}
	env := map[string]string{envBackupName: name, envKeepBackup: keep}
	if pinned, err := m.dbs.AppBackupDumps(ctx, db.AppID); err != nil {
		return store.DatabaseBackup{}, err
	} else if len(pinned) > 0 {
		env["KADRAN_DB_APP_BACKUPS"] = strings.Join(pinned, " ")
	}
	out, err := m.runJob(ctx, db, job{
		mode: modeBackup, secrets: []string{envAdminPassword}, timeout: backupTimeout,
		env: env,
	}, Progress{Output: func(data []byte, _ bool) error {
		slog.Warn(m.engine.name+" backup output", "app", db.AppID, "output", string(data))
		return nil
	}})
	if err != nil {
		return store.DatabaseBackup{}, fmt.Errorf("could not back up the %s: %w", m.engine.name, err)
	}
	if !out.done {
		return store.DatabaseBackup{}, refuse("the backup of %s did not finish — the server log has the reason", db.AppID)
	}
	return m.recordBackup(ctx, db.AppID, name, out.lines)
}

func (m *Manager) recordBackup(ctx context.Context, appID, name string, lines []string) (store.DatabaseBackup, error) {
	var taken store.DatabaseBackup
	list := make([]store.DatabaseBackup, 0, len(lines))
	for _, line := range lines {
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
	if err := m.dbs.ReplaceDatabaseBackups(ctx, appID, list); err != nil {
		return store.DatabaseBackup{}, err
	}
	return taken, nil
}

// freeBackupName, yeni yedeğin adını verir. Ad saniyeye kadar iniyor: aynı
// saniyede ikinci yedek (geri yükleme, hemen ardından silme) ilk boş saniyeyi alır.
func (m *Manager) freeBackupName(ctx context.Context, appID string) (string, error) {
	taken, err := m.dbs.ListDatabaseBackups(ctx, appID)
	if err != nil {
		return "", err
	}
	at := m.now()
	for slices.ContainsFunc(taken, func(b store.DatabaseBackup) bool { return b.Name == store.DatabaseBackupName(at) }) {
		at = at.Add(time.Second)
	}
	return store.DatabaseBackupName(at), nil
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

// busyError, veritabanında başka bir işin sürdüğünü bildirir.
type busyError struct{ name, appID string }

func (e busyError) Error() string {
	return "another job is running on the " + e.name + " of " + e.appID + ", probably a backup — try again when it ends"
}

// GRPCStatus, hatayı refuse'un döndürdükleriyle aynı koda çevirir.
func (e busyError) GRPCStatus() *status.Status {
	return status.New(codes.FailedPrecondition, e.Error())
}

// jobLocks, veritabanı başına en çok bir işe izin verir: hepsi aynı adlı
// konteyneri kullanıyor. Bekletmez, reddeder.
type jobLocks struct {
	// name, servisin iletilerdeki adı.
	name string

	mu   sync.Mutex
	busy map[string]struct{}
}

func (l *jobLocks) take(appID string) (release func(), _ error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.busy[appID]; ok {
		return nil, busyError{l.name, appID}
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
