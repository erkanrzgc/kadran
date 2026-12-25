// Package dbsetup, bir uygulamanın kendi veritabanını kurar, durumunu okur ve
// kaldırır (K-171, K-172). Servisleri ayıran değerler engine'dedir. Redis'te
// bugün yalnız kurulum, durum, silme ve gözetmenin yeniden başlatması var.
//
// Çağıran, Create, Delete, Restore, Upgrade ve Revive boyunca uygulamanın kilidini
// (deploy.Coordinator) tutmalı: aynı uygulamada iki işlem birbirinin
// konteynerini kaldırırdı. Backup o kilidi istemez: uzun bir döküm dağıtımı ve
// çöken uygulamanın onarımını bekletmesin (Delete'in son yedeği bekletir:
// uygulama zaten veritabanını kaybediyor). İşlerin kendi kilidi jobs'tur.
package dbsetup

import (
	"context"
	"errors"
	"fmt"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/vault"
)

// İmajların giriş betiğinin okuduğu değişkenler (deploy/postgres ve
// deploy/redis altındaki entrypoint.sh).
// Tür de değişkenle veriliyor: yürütücü komut kabul etmiyor.
const (
	envMode          = "KADRAN_DB_MODE"
	envAdminPassword = "KADRAN_DB_ADMIN_PASSWORD" //nolint:gosec // değişken adı, parola değil
	envAppPassword   = "KADRAN_DB_APP_PASSWORD"   //nolint:gosec // değişken adı, parola değil
	envJobToken      = "KADRAN_DB_JOB_TOKEN"      //nolint:gosec // değişken adı, değer değil
	envBackupName    = "KADRAN_DB_BACKUP_NAME"
	envBackupSHA256  = "KADRAN_DB_BACKUP_SHA256"
	envKeepBackup    = "KADRAN_DB_KEEP_BACKUP"

	modeServer = "server"
	// modeExisting, veri dizini yoksa kurmaz, hata verir.
	modeExisting = "existing"
	modeCheck    = "check"
	modeBackup   = "backup"
	modeLoad     = "load"
	modeSwap     = "swap"
	modeDiscard  = "discard"
)

const (
	postgresPort = 5432
	// dataMount, Postgres imajının VOLUME yolu.
	dataMount   = "/var/lib/postgresql"
	blkioWeight = 500

	// stopGrace, veritabanının belleğindekini diske yazıp kapanması için.
	// Yürütücünün Docker'a verdiği 60 sn'den kısa olmalı: eşit olsaydı süreyi
	// sonuna kadar kullanan kapanış, zaman aşımı hatası gibi görünürdü.
	stopGrace    = 50 * time.Second
	jobStopGrace = 5 * time.Second
)

// Executor, bu paketin yürütücüden kullandığı çağrılardır.
type Executor interface {
	HostInfo(ctx context.Context) (*kadranv1.HostInfo, error)
	ImageBuild(ctx context.Context, req *kadranv1.ImageBuildRequest, sink execclient.BuildSink) (string, error)
	EnsureNetwork(ctx context.Context, appID string) (string, error)
	CreateReplica(ctx context.Context, opts execclient.CreateReplicaOptions) error
	StartReplica(ctx context.Context, appID, releaseID string, index uint32) error
	StopRelease(ctx context.Context, appID, releaseID string, grace time.Duration) (uint32, error)
	RemoveRelease(ctx context.Context, appID, releaseID string) (uint32, error)
	ListDatabase(ctx context.Context, appID string) ([]execclient.Replica, error)
	ContainerLogs(ctx context.Context, opts execclient.LogOptions, sink execclient.LogSink) error
}

// Options, Manager'ın bağımlılıklarıdır. SourceCommit dışında hepsi zorunlu.
type Options struct {
	Store    *store.Store
	Executor Executor
	Sealer   *vault.Sealer
	// SourceCommit, çalışan kadrand'ın 40 haneli commit'i; imaj ondan
	// derlenir. Geliştirme derlemesinde boştur, Create reddeder.
	SourceCommit string
	// Memory, sunucunun toplam ve boş belleği (hostmetrics.Reader.Memory).
	Memory func() (total, available uint64, ok bool)
}

// Manager, veritabanı işlemlerini yürütür.
type Manager struct {
	engine engine
	store  *store.Store
	// dbs, bu servisin kayıtları.
	dbs    *store.Databases
	exec   Executor
	sealer *vault.Sealer
	commit string
	memory func() (total, available uint64, ok bool)
	probe  func(ctx context.Context, addr string) (State, string)
	now    func() time.Time
	jobs   jobLocks
	// stopping bitince süren iş kesilir (CancelJobsOn).
	stopping context.Context //nolint:containedctx // sürecin ömrü, isteğin değil
}

// New, Postgres'i yöneten Manager'ı kurar.
func New(o Options) (*Manager, error) { return newManager(o, postgres) }

func newManager(o Options, e engine) (*Manager, error) {
	if o.Store == nil || o.Executor == nil || o.Sealer == nil || o.Memory == nil {
		return nil, errors.New("dbsetup: store, executor, sealer and memory are required")
	}
	return &Manager{
		engine: e, jobs: jobLocks{name: e.name},
		store: o.Store, dbs: e.records(o.Store), exec: o.Executor, sealer: o.Sealer, commit: o.SourceCommit, memory: o.Memory,
		probe: e.probe, now: time.Now,
		stopping: context.Background(),
	}, nil
}

// CancelJobsOn, ctx bitince süren yedeği ya da geri yüklemeyi keser; ilk işlemden önce çağrılır.
// kadrand kapanırken açık istekleri bekliyor, uzun bir iş onu systemd
// öldürene kadar tutardı. Geri yüklemenin kısa son
// adımı kesilmez, en çok swapTimeout sürer.
func (m *Manager) CancelJobsOn(ctx context.Context) { m.stopping = ctx }

// Status, veritabanının kaydı ve konteynerinin durumudur.
type Status struct {
	Database store.AppDatabase
	Running  bool
	// Backups, yeniden eskiye.
	Backups []store.DatabaseBackup
}

// Status, veritabanının durumunu okur; yoksa store.ErrNoDatabase.
func (m *Manager) Status(ctx context.Context, appID string) (Status, error) {
	db, err := m.dbs.GetDatabase(ctx, appID)
	if err != nil {
		return Status{}, err
	}
	c, found, err := m.server(ctx, appID)
	if err != nil {
		return Status{}, err
	}
	backups, err := m.dbs.ListDatabaseBackups(ctx, appID)
	if err != nil {
		return Status{}, err
	}
	return Status{Database: db, Running: found && c.Running(), Backups: backups}, nil
}

// start, tek kopyalı bir konteyneri kurar ve başlatır. Aynı adlı eskisi önce
// kaldırılır: iki sunucu aynı diski açamaz.
func (m *Manager) start(
	ctx context.Context, db store.AppDatabase, releaseID string,
	env map[string]string, volume execclient.VolumeMount,
) error {
	if err := m.remove(ctx, db.AppID, releaseID); err != nil {
		return err
	}
	if err := m.exec.CreateReplica(ctx, execclient.CreateReplicaOptions{
		AppID: db.AppID, ReleaseID: releaseID, CommitSHA: db.SourceCommit,
		Env: env, ContainerPort: m.engine.port, Volumes: []execclient.VolumeMount{volume},
		Limits: execclient.Limits{
			MemoryBytes: db.MemoryBytes, CPUMillis: db.CPUMillis, BlkioWeight: blkioWeight,
		},
	}); err != nil {
		return err
	}
	return m.exec.StartReplica(ctx, db.AppID, releaseID, 0)
}

// remove, konteyneri düzgün durdurup kaldırır; yoksa bir şey yapmaz. Durdurma
// atlanamaz: kaldırma çalışan konteyneri SIGKILL ile keser.
func (m *Manager) remove(ctx context.Context, appID, releaseID string) error {
	grace := stopGrace
	if releaseID == m.engine.jobReleaseID {
		grace = jobStopGrace
	}
	if _, err := m.exec.StopRelease(ctx, appID, releaseID, grace); err != nil {
		return err
	}
	_, err := m.exec.RemoveRelease(ctx, appID, releaseID)
	return err
}

// untilShutdown, kadrand kapanırken de kesilen bir bağlam verir.
func (m *Manager) untilShutdown(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	unhook := context.AfterFunc(m.stopping, cancel)
	return ctx, func() {
		unhook()
		cancel()
	}
}

// refuse, isteğin kusursuz ama durumun uygun olmadığını bildirir.
func refuse(format string, args ...any) error {
	return status.Error(codes.FailedPrecondition, fmt.Sprintf(format, args...))
}
