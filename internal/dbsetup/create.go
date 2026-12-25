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

// Postgres'in varsayılan kotaları en küçük kabul edilen değerlerdir: imaj daha
// azıyla sınanmadı.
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

// Create, uygulamaya bir veritabanı kurar ve adresini uygulamaya ekler.
//
// Yarıda kalırsa yeniden çağrılabilir: kayıttaki disk, parolalar, kotalar ve
// imaj commit'i kullanılır. Kayıt imajdan SONRA açılır; derlenemeyen imaj
// geride bir şey bırakmaz.
//
// Hazır bir veritabanının adresi uygulamadan silinmişse yalnız onu geri ekler.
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
	if err := p.step("Building the " + m.engine.product + " image"); err != nil {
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
	if err := p.step("Starting the " + m.engine.name); err != nil {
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
		return store.AppDatabase{}, refuse("the %s started but did not accept a login — its last log lines are above. "+
			"Run create again to continue, or start over after: %s delete %s", m.engine.name, m.engine.command, appID)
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
		return store.AppDatabase{}, false, refuse("app %s already has a %s", appID, m.engine.name)
	case store.DatabaseDeleting:
		return store.AppDatabase{}, false, refuse(
			"the %s of %s is being deleted — finish with: %s delete %s", m.engine.name, appID, m.engine.command, appID)
	}
	if _, taken := app.Env[m.engine.urlKey]; taken {
		return store.AppDatabase{}, false, refuse(
			"app %s already has a %s — remove it first with: kadran app update -env-rm %s %s",
			appID, m.engine.urlKey, m.engine.urlKey, appID)
	}
	if resuming {
		if (limits.MemoryBytes != 0 && limits.MemoryBytes != db.MemoryBytes) ||
			(limits.CPUMillis != 0 && limits.CPUMillis != db.CPUMillis) {
			return store.AppDatabase{}, false, refuse(
				"an unfinished setup uses %s of memory and %d millicpu — run create without limits to finish it, "+
					"or start over after: %s delete %s", megabytes(db.MemoryBytes), db.CPUMillis, m.engine.command, appID)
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
				"app %s has a volume named %q — that name is reserved for its %s", app.ID, v.Name, m.engine.name)
		}
	}
	containers, err := m.containers(ctx, app.ID)
	if err != nil {
		return store.AppDatabase{}, err
	}
	if len(containers) > 0 {
		return store.AppDatabase{}, refuse(
			"app %s has a %s container Kadran has no record of — remove it first with: %s delete %s",
			app.ID, m.engine.name, m.engine.command, app.ID)
	}
	if limits, err = m.checkLimits(ctx, limits); err != nil {
		return store.AppDatabase{}, err
	}
	return store.AppDatabase{
		AppID: app.ID, SourceCommit: m.commit, DataVolume: m.engine.volumePrefix + randomHex(volumeBytes),
		MemoryBytes: limits.MemoryBytes, CPUMillis: limits.CPUMillis, Secrets: m.engine.secrets(),
	}, nil
}

// checkSource, bu kadrand'ın commit'inden veritabanı imajı derlenip
// derlenemeyeceğine bakar.
func (m *Manager) checkSource(ctx context.Context, appID string) error {
	if !fullCommit.MatchString(m.commit) {
		return refuse(
			"this server does not know which commit it was built from — %ss need a release build", m.engine.name)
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
				"its image and the %s image would get the same name", appID, m.commit, m.engine.name)
	}
	return nil
}

// checkLimits, varsayılanları doldurur ve sunucunun kaldıramayacağını reddeder.
func (m *Manager) checkLimits(ctx context.Context, l Limits) (Limits, error) {
	if l.MemoryBytes == 0 {
		l.MemoryBytes = m.engine.minimum.MemoryBytes
	}
	if l.CPUMillis == 0 {
		l.CPUMillis = m.engine.minimum.CPUMillis
	}
	if least := m.engine.minimum.MemoryBytes; l.MemoryBytes < least {
		return Limits{}, refuse("a %s needs at least %s of memory", m.engine.name, megabytes(least))
	}
	if least := m.engine.minimum.CPUMillis; l.CPUMillis < least {
		return Limits{}, refuse("a %s needs at least %d millicpu", m.engine.name, least)
	}
	_, free, ok := m.memory()
	if !ok {
		return Limits{}, refuse("could not read the server's free memory")
	}
	if l.MemoryBytes > free {
		return Limits{}, refuse("the %s would get %s of memory but the server has only %s free",
			m.engine.name, megabytes(l.MemoryBytes), megabytes(free))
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
		Release: &kadranv1.ReleaseRef{AppId: db.AppID, ReleaseId: m.engine.releaseID},
		Source: &kadranv1.GitSource{
			Host: sourceHost, Owner: sourceOwner, Repo: sourceRepo, CommitSha: db.SourceCommit,
		},
		DockerfilePath: m.engine.dockerfile,
	}, p.output)
	// İsteğin bütün alanları sabit ya da doğrulanmış; geçersiz sayılmasının
	// kalan sebebi yürütücünün izin listeleridir.
	if status.Code(err) == codes.InvalidArgument {
		return refuse("the server may not build the %s image (%s) — add %s/%s to the executor's "+
			"--allow-repo list and try again", m.engine.name, status.Convert(err).Message(), sourceOwner, sourceRepo)
	}
	if err != nil {
		return fmt.Errorf("could not build the %s image: %w", m.engine.name, err)
	}
	if imageID == "" {
		return fmt.Errorf("the executor did not confirm the %s image", m.engine.name)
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
	return m.start(ctx, db, m.engine.releaseID, map[string]string{
		envMode:          mode,
		envAdminPassword: db.Secrets[envAdminPassword],
		envAppPassword:   db.Secrets[envAppPassword],
	}, execclient.VolumeMount{VolumeName: db.DataVolume, MountPath: m.engine.dataMount})
}

func megabytes(n uint64) string { return fmt.Sprintf("%d MB", n>>20) }
