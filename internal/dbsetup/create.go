package dbsetup

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

// İmajın kaynağı: Kadran'ın kendi deposu.
const (
	sourceHost  = "github.com"
	sourceOwner = "erkanrzgc"
	sourceRepo  = "kadran"
	dockerfile  = "deploy/postgres/Dockerfile"
)

// Varsayılan kotalar en küçük kabul edilen değerlerdir: imaj daha azıyla
// sınanmadı.
const (
	DefaultMemoryBytes uint64 = 256 << 20
	DefaultCPUMillis   uint32 = 500
)

// finishTimeout, iptal edilmiş bir istekten sonra tamamlanması gereken kısa
// işlerin sınırıdır.
const finishTimeout = 2 * time.Minute

var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Limits, veritabanının kotalarıdır. Sıfır, "belirtilmedi" demektir.
type Limits struct {
	MemoryBytes uint64
	CPUMillis   uint32
}

// Progress, kurulumun ilerleyişini alır; alanlar boş olabilir. Bir hata
// dönerse kurulum orada durur.
type Progress struct {
	Step   func(text string) error
	Output func(data []byte, isStderr bool) error
}

func (p Progress) step(text string) error {
	if p.Step == nil {
		return nil
	}
	return p.Step(text)
}

func (p Progress) output(data []byte, isStderr bool) error {
	if p.Output == nil {
		return nil
	}
	return p.Output(data, isStderr)
}

// Create, uygulamaya bir Postgres kurar ve DATABASE_URL'i ekler.
//
// Yarıda kalırsa yeniden çağrılabilir: kayıttaki disk, parolalar, kotalar ve
// imaj commit'i kullanılır. Kayıt imajdan SONRA açılır; derlenemeyen imaj
// geride bir şey bırakmaz.
//
// Hazır bir veritabanının DATABASE_URL'i silinmişse yalnız onu geri ekler.
func (m *Manager) Create(ctx context.Context, appID string, limits Limits, p Progress) (store.AppDatabase, error) {
	unlock, err := m.jobs.take(appID)
	if err != nil {
		return store.AppDatabase{}, err
	}
	defer unlock()
	if limits == (Limits{}) {
		if db, restored, err := m.restoreURL(ctx, appID); restored || err != nil {
			return db, err
		}
	}
	db, resuming, err := m.plan(ctx, appID, limits)
	if err != nil {
		return store.AppDatabase{}, err
	}
	if err := p.step("Building the Postgres image"); err != nil {
		return store.AppDatabase{}, err
	}
	if err := m.buildImage(ctx, db, p); err != nil {
		return store.AppDatabase{}, err
	}
	if !resuming {
		if db, err = m.store.CreateDatabase(ctx, db); err != nil {
			return store.AppDatabase{}, err
		}
	}
	if err := p.step("Starting the database"); err != nil {
		return store.AppDatabase{}, err
	}
	if err := m.startServer(ctx, db); err != nil {
		return store.AppDatabase{}, err
	}
	if err := p.step("Checking the login"); err != nil {
		return store.AppDatabase{}, err
	}
	works, err := m.checkLogin(ctx, db, p)
	if err != nil {
		return store.AppDatabase{}, err
	}
	if !works {
		return store.AppDatabase{}, refuse("the database started but did not accept a login — its last log lines are above. "+
			"Run create again to continue, or start over after: kadran db delete %s", appID)
	}

	// Giriş kanıtlandı; bağlantı tam şu anda koparsa da kurulum bitsin.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	if err := m.store.FinishDatabaseCreate(ctx, appID); err != nil {
		return store.AppDatabase{}, err
	}
	return m.store.GetDatabase(ctx, appID)
}

func (m *Manager) restoreURL(ctx context.Context, appID string) (_ store.AppDatabase, restored bool, _ error) {
	db, err := m.store.GetDatabase(ctx, appID)
	if errors.Is(err, store.ErrNoDatabase) || (err == nil && db.Status != store.DatabaseReady) {
		return store.AppDatabase{}, false, nil
	}
	if err != nil {
		return store.AppDatabase{}, false, err
	}
	restored, err = m.store.RestoreDatabaseURL(ctx, appID)
	return db, restored, err
}

// plan, bütün ön denetimleri yapar; hiçbir şeyi değiştirmez. Yarım kalmış bir
// kurulum varsa onun kaydını döndürür.
func (m *Manager) plan(ctx context.Context, appID string, limits Limits) (_ store.AppDatabase, resuming bool, _ error) {
	app, err := m.store.GetApp(ctx, appID)
	if err != nil {
		return store.AppDatabase{}, false, err
	}
	db, err := m.store.GetDatabase(ctx, appID)
	if err != nil && !errors.Is(err, store.ErrNoDatabase) {
		return store.AppDatabase{}, false, err
	}
	resuming = err == nil

	switch db.Status {
	case store.DatabaseReady:
		return store.AppDatabase{}, false, refuse("app %s already has a database", appID)
	case store.DatabaseDeleting:
		return store.AppDatabase{}, false, refuse(
			"the database of %s is being deleted — finish with: kadran db delete %s", appID, appID)
	}
	if _, taken := app.Env[store.DatabaseURLKey]; taken {
		return store.AppDatabase{}, false, refuse(
			"app %s already has a %s — remove it first with: kadran app update -env-rm %s %s",
			appID, store.DatabaseURLKey, store.DatabaseURLKey, appID)
	}
	if resuming {
		if (limits.MemoryBytes != 0 && limits.MemoryBytes != db.MemoryBytes) ||
			(limits.CPUMillis != 0 && limits.CPUMillis != db.CPUMillis) {
			return store.AppDatabase{}, false, refuse(
				"an unfinished setup uses %s of memory and %d millicpu — run create without limits to finish it, "+
					"or start over after: kadran db delete %s", megabytes(db.MemoryBytes), db.CPUMillis, appID)
		}
		return db, true, nil
	}
	db, err = m.planNew(ctx, app, limits)
	return db, false, err
}

// planNew, sıfırdan kurulumun denetimlerini yapar ve kaydını hazırlar.
func (m *Manager) planNew(ctx context.Context, app store.App, limits Limits) (store.AppDatabase, error) {
	if err := m.checkSource(ctx, app.ID); err != nil {
		return store.AppDatabase{}, err
	}
	for _, v := range app.Volumes {
		if appdb.ReservedVolume(v.Name) {
			return store.AppDatabase{}, refuse(
				"app %s has a volume named %q — that name is reserved for its database", app.ID, v.Name)
		}
	}
	containers, err := m.exec.ListDatabase(ctx, app.ID)
	if err != nil {
		return store.AppDatabase{}, err
	}
	if len(containers) > 0 {
		return store.AppDatabase{}, refuse(
			"app %s has a database container Kadran has no record of — remove it first with: kadran db delete %s",
			app.ID, app.ID)
	}
	if limits, err = m.checkLimits(ctx, limits); err != nil {
		return store.AppDatabase{}, err
	}
	return store.AppDatabase{
		AppID: app.ID, SourceCommit: m.commit, DataVolume: "pgdata-" + randomHex(volumeBytes),
		MemoryBytes: limits.MemoryBytes, CPUMillis: limits.CPUMillis, Secrets: newSecrets(),
	}, nil
}

// checkSource, bu kadrand'ın commit'inden veritabanı imajı derlenip
// derlenemeyeceğine bakar.
func (m *Manager) checkSource(ctx context.Context, appID string) error {
	if !fullCommit.MatchString(m.commit) {
		return refuse(
			"this server does not know which commit it was built from — databases need a release build")
	}
	// İmaj etiketi kadran/<app_id>:<commit>. Kadran'ın kendisi ya da bir
	// çatalı dağıtılmışsa iki imaj aynı etiketi alırdı. Sonraki dağıtımları
	// api.Deploy denetliyor.
	taken, err := m.store.HasReleaseOfCommit(ctx, appID, m.commit)
	if err != nil {
		return err
	}
	if taken {
		return refuse(
			"app %s has a release of commit %s, the commit this server was built from — "+
				"its image and the database image would get the same name", appID, m.commit)
	}
	return nil
}

// checkLimits, varsayılanları doldurur ve sunucunun kaldıramayacağını reddeder.
func (m *Manager) checkLimits(ctx context.Context, l Limits) (Limits, error) {
	if l.MemoryBytes == 0 {
		l.MemoryBytes = DefaultMemoryBytes
	}
	if l.CPUMillis == 0 {
		l.CPUMillis = DefaultCPUMillis
	}
	if l.MemoryBytes < DefaultMemoryBytes {
		return Limits{}, refuse("a database needs at least %s of memory", megabytes(DefaultMemoryBytes))
	}
	if l.CPUMillis < DefaultCPUMillis {
		return Limits{}, refuse("a database needs at least %d millicpu", DefaultCPUMillis)
	}
	_, free, ok := m.memory()
	if !ok {
		return Limits{}, refuse("could not read the server's free memory")
	}
	if l.MemoryBytes > free {
		return Limits{}, refuse("the database would get %s of memory but the server has only %s free",
			megabytes(l.MemoryBytes), megabytes(free))
	}
	host, err := m.exec.HostInfo(ctx)
	if err != nil {
		return Limits{}, err
	}
	// Docker, çekirdek sayısını aşan kotayı konteyner kurulurken reddeder; o
	// an kayıt çoktan açılmış olurdu.
	if most := host.GetCpuCount() * 1000; most > 0 && l.CPUMillis > most {
		return Limits{}, refuse("the server has %d millicpu, %d requested", most, l.CPUMillis)
	}
	return l, nil
}

func (m *Manager) buildImage(ctx context.Context, db store.AppDatabase, p Progress) error {
	imageID, err := m.exec.ImageBuild(ctx, &kadranv1.ImageBuildRequest{
		Release: &kadranv1.ReleaseRef{AppId: db.AppID, ReleaseId: appdb.ReleaseID},
		Source: &kadranv1.GitSource{
			Host: sourceHost, Owner: sourceOwner, Repo: sourceRepo, CommitSha: db.SourceCommit,
		},
		DockerfilePath: dockerfile,
	}, p.output)
	// İsteğin bütün alanları sabit ya da doğrulanmış; geçersiz sayılmasının
	// kalan sebebi yürütücünün izin listeleridir.
	if status.Code(err) == codes.InvalidArgument {
		return refuse("the server may not build the database image (%s) — add %s/%s to the executor's "+
			"--allow-repo list and try again", status.Convert(err).Message(), sourceOwner, sourceRepo)
	}
	if err != nil {
		return fmt.Errorf("could not build the database image: %w", err)
	}
	if imageID == "" {
		return errors.New("the executor did not confirm the database image")
	}
	return nil
}

func (m *Manager) startServer(ctx context.Context, db store.AppDatabase) error {
	mode, err := m.sealer.Seal(db.AppID, envMode, modeServer)
	if err != nil {
		return err
	}
	if _, err := m.exec.EnsureNetwork(ctx, db.AppID); err != nil {
		return err
	}
	return m.start(ctx, db, appdb.ReleaseID, map[string]string{
		envMode:          mode,
		envAdminPassword: db.Secrets[envAdminPassword],
		envAppPassword:   db.Secrets[envAppPassword],
	}, execclient.VolumeMount{VolumeName: db.DataVolume, MountPath: dataMount})
}

func megabytes(n uint64) string { return fmt.Sprintf("%d MB", n>>20) }
