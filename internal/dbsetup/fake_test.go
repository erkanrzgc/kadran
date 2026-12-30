package dbsetup

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/vault/vaulttest"
)

var (
	testIdentity, _ = age.GenerateX25519Identity()
	testCommit      = strings.Repeat("c", 40)
	errBroken       = errors.New("bağlantı koptu")
)

// fakeHost, yürütücünün DURUM tutan sahtesi: yalnız çağrı kaydetseydi,
// yeniden denemede yeni parola üreten bir kurulum da başarılı görünürdü.
type fakeHost struct {
	t *testing.T

	images     map[string]bool
	network    bool
	containers map[string]*fakeContainer
	// volumes, veri diskinin ilk açılışta bağlandığı uygulama parolası.
	volumes map[string]string

	// failAt'inci çağrı hata döner. failAfter ise iş YAPILMIŞ, yalnız yanıt
	// kaybolmuştur.
	calls, failAt int
	failAfter     bool

	log         []string
	graces      map[string]time.Duration
	buildReq    *kadranv1.ImageBuildRequest
	buildErr    error
	imageID     string
	brokenLogin bool
	// jobOutput nil değilse iş konteynerinin çıktısının yerine geçer.
	jobOutput func(token string) []logFrame
	// onJobLogs, işin günlüğü izlenmeye başlayınca çağrılır.
	onJobLogs func()
	// longJob: iş kesilene kadar sürer.
	longJob bool
	// dumps, yedek diskindeki adlar.
	dumps []string
	// loaded, "app"in yanına yüklenen yedek; restored, yerine konan.
	loaded, restored string
	// brokenMode türündeki iş, hiçbir şey yapmadan brokenOutput'u yazar.
	brokenMode   string
	brokenOutput func(token string) []logFrame
	// contents, veri diskine yüklenen yedek (Redis).
	contents map[string]string
	// brokenVolume'daki veriyle sunucu girişi reddeder.
	brokenVolume string
	// jobs, sonuna kadar izlenen işlerin türleri.
	jobs []string
	// brokenCommit'in imajı girişi reddeder.
	brokenCommit string
}

type fakeContainer struct {
	opts    execclient.CreateReplicaOptions
	running bool
	noIP    bool
	// lostNetwork: bağlandığı ağ silinmiş, bu konteyner bir daha başlamaz.
	lostNetwork bool
}

type logFrame struct {
	data     string
	isStderr bool
}

func newFakeHost(t *testing.T) *fakeHost {
	return &fakeHost{
		t: t, images: map[string]bool{}, containers: map[string]*fakeContainer{},
		volumes: map[string]string{}, contents: map[string]string{}, graces: map[string]time.Duration{}, imageID: "sha256:abc",
	}
}

func (h *fakeHost) do(name string, effect func() error) error {
	h.calls++
	h.log = append(h.log, name)
	if h.calls == h.failAt && !h.failAfter {
		return errBroken
	}
	if err := effect(); err != nil {
		return err
	}
	if h.calls == h.failAt {
		return errBroken
	}
	return nil
}

func (h *fakeHost) HostInfo(context.Context) (*kadranv1.HostInfo, error) {
	return &kadranv1.HostInfo{CpuCount: 2}, h.do("hostinfo", func() error { return nil })
}

func (h *fakeHost) ImageBuild(
	_ context.Context, req *kadranv1.ImageBuildRequest, sink execclient.BuildSink,
) (string, error) {
	err := h.do("build", func() error {
		h.buildReq = req
		if h.buildErr != nil {
			return h.buildErr
		}
		h.images[req.GetSource().GetCommitSha()] = true
		return sink([]byte("derleniyor\n"), false)
	})
	if err != nil {
		return "", err
	}
	return h.imageID, nil
}

func (h *fakeHost) EnsureNetwork(context.Context, string) (string, error) {
	return "ag", h.do("network", func() error { h.network = true; return nil })
}

func (h *fakeHost) CreateReplica(_ context.Context, o execclient.CreateReplicaOptions) error {
	return h.do("create "+o.ReleaseID, func() error {
		switch {
		case !h.network:
			return errors.New("ağ yok")
		case !h.images[o.CommitSHA]:
			return errors.New("imaj yok")
		case h.containers[o.ReleaseID] != nil:
			return errors.New("bu adda konteyner var")
		case o.ContainerPort == 0 || o.Limits.MemoryBytes == 0 || o.Limits.CPUMillis == 0 || o.Limits.BlkioWeight == 0:
			return errors.New("port ve limitler zorunlu")
		}
		h.containers[o.ReleaseID] = &fakeContainer{opts: o}
		return nil
	})
}

func (h *fakeHost) StartReplica(_ context.Context, _, releaseID string, _ uint32) error {
	return h.do("start "+releaseID, func() error {
		c := h.containers[releaseID]
		if c == nil {
			return errors.New("konteyner yok")
		}
		if c.lostNetwork {
			return errors.New("docker: HTTP 404: failed to set up container networking: network " + strings.Repeat("5e", 32) + " not found")
		}
		c.running = true
		if releaseID != appdb.ReleaseID {
			return nil
		}
		// Postgres parolayı yalnız boş diskte kurulurken okur.
		volume := c.opts.Volumes[0].VolumeName
		if _, ok := h.volumes[volume]; !ok {
			h.volumes[volume] = h.open(c, envAppPassword)
		}
		return nil
	})
}

func (h *fakeHost) StopRelease(_ context.Context, _, releaseID string, grace time.Duration) (uint32, error) {
	h.graces[releaseID] = grace
	return 0, h.do("stop "+releaseID, func() error {
		if c := h.containers[releaseID]; c != nil {
			c.running = false
		}
		return nil
	})
}

func (h *fakeHost) RemoveRelease(_ context.Context, _, releaseID string) (uint32, error) {
	return 0, h.do("remove "+releaseID, func() error {
		// Gerçek kaldırma `force`: çalışan konteyneri SIGKILL ile keser.
		if c := h.containers[releaseID]; c != nil && c.running {
			h.t.Errorf("%s durdurulmadan kaldırıldı", releaseID)
		}
		delete(h.containers, releaseID)
		return nil
	})
}

func (h *fakeHost) ListDatabase(_ context.Context, appID string) ([]execclient.Replica, error) {
	var out []execclient.Replica
	err := h.do("list", func() error {
		for rel, c := range h.containers {
			state := kadranv1.ContainerState_CONTAINER_STATE_EXITED
			if c.running {
				state = kadranv1.ContainerState_CONTAINER_STATE_RUNNING
			}
			rep := execclient.Replica{AppID: appID, ReleaseID: rel, State: state}
			if c.running && !c.noIP {
				rep.IPAddress = "172.18.0.2"
			}
			out = append(out, rep)
		}
		return nil
	})
	return out, err
}

func (h *fakeHost) ContainerLogs(
	ctx context.Context, o execclient.LogOptions, sink execclient.LogSink,
) error {
	return h.do("logs "+o.ReleaseID, func() error {
		c := h.containers[o.ReleaseID]
		if c == nil {
			return errors.New("konteyner yok")
		}
		frames := []logFrame{{data: "veritabanı günlüğü\n", isStderr: true}}
		if o.ReleaseID == appdb.JobReleaseID && o.Follow {
			if h.onJobLogs != nil {
				h.onJobLogs()
			}
			// Gerçek istemci iptalde çıktı da hata da döndürmüyor.
			frames = nil
			if h.longJob {
				select {
				case <-ctx.Done():
				case <-time.After(5 * time.Second):
				}
			}
			if ctx.Err() == nil {
				frames = h.runCheck(c)
				c.running = false
			}
		}
		for _, f := range frames {
			if err := sink([]byte(f.data), f.isStderr); err != nil {
				return err
			}
		}
		return nil
	})
}

// runCheck, imajın `check` türünün yaptığını yapar.
func (h *fakeHost) runCheck(c *fakeContainer) []logFrame {
	token := h.open(c, envJobToken)
	if h.jobOutput != nil {
		return h.jobOutput(token)
	}
	mode := h.open(c, envMode)
	h.jobs = append(h.jobs, mode)
	if mode == h.brokenMode {
		return h.brokenOutput(token)
	}
	switch mode {
	case modeBackup:
		return h.runBackup(c, token)
	case modeLoad, modeDiscard:
		if c.opts.Volumes[0].VolumeName != appdb.DumpVolume {
			return h.runVolumeJob(c, mode, token)
		}
		return h.runRestore(c, mode, token)
	case modeSwap:
		return h.runRestore(c, mode, token)
	}
	db := h.containers[appdb.ReleaseID]
	if mode != modeCheck || h.brokenLogin || db == nil || !db.running || db.opts.Volumes[0].VolumeName == h.brokenVolume ||
		(h.open(db, envMode) != modeServer && h.open(db, envMode) != modeExisting) || db.opts.CommitSHA == h.brokenCommit ||
		h.volumes[db.opts.Volumes[0].VolumeName] != h.open(c, envAppPassword) {
		return []logFrame{{data: "giriş reddedildi\n", isStderr: true}}
	}
	return []logFrame{{data: token[:10]}, {data: token[10:] + "\n"}}
}

// runBackup, imajın `backup` türünün yaptığını yapar.
func (h *fakeHost) runBackup(c *fakeContainer, token string) []logFrame {
	db := h.containers[appdb.ReleaseID]
	if db == nil || !db.running || c.opts.Volumes[0].ReadOnly || h.open(c, envAdminPassword) == "" {
		return []logFrame{{data: "bağlanamadı\n", isStderr: true}}
	}
	h.dumps = append(h.dumps, h.open(c, envBackupName))
	for i := 0; len(h.dumps) > 7 && i < len(h.dumps); {
		if h.dumps[i] == h.open(c, envKeepBackup) {
			i++
			continue
		}
		h.dumps = slices.Delete(h.dumps, i, i+1)
	}
	var out strings.Builder
	for _, name := range h.dumps {
		fmt.Fprintf(&out, "%s %s 1234 %s\n", token, name, strings.Repeat("a", 64))
	}
	return []logFrame{{data: out.String() + token + "\n"}}
}

// runRestore, imajın `load`, `swap` ve `discard` türlerinin yaptığını yapar.
func (h *fakeHost) runRestore(c *fakeContainer, mode, token string) []logFrame {
	db := h.containers[appdb.ReleaseID]
	broken := []logFrame{{data: "yapılamadı\n", isStderr: true}}
	if db == nil || !db.running || !c.opts.Volumes[0].ReadOnly || h.open(c, envAdminPassword) == "" {
		return broken
	}
	switch mode {
	case modeLoad:
		name := h.open(c, envBackupName)
		if !slices.Contains(h.dumps, name) || h.open(c, envBackupSHA256) != strings.Repeat("a", 64) ||
			h.volumes[db.opts.Volumes[0].VolumeName] != h.open(c, envAppPassword) {
			return broken
		}
		h.loaded = name
	case modeSwap:
		if h.loaded == "" {
			return broken
		}
		h.restored, h.loaded = h.loaded, ""
	case modeDiscard:
		h.loaded = ""
	}
	return []logFrame{{data: token + "\n"}}
}

// runVolumeJob, Redis imajının `load` ve `discard` türlerinin yaptığını yapar.
// İkisi de diskini boşaltır: sunucunun diski verilirse veri gider.
func (h *fakeHost) runVolumeJob(c *fakeContainer, mode, token string) []logFrame {
	disk := c.opts.Volumes[0]
	if server := h.containers[appdb.ReleaseID]; server != nil && server.opts.Volumes[0].VolumeName == disk.VolumeName {
		h.t.Errorf("%s işi sunucunun kullandığı diski (%s) boşalttı", mode, disk.VolumeName)
	}
	if mode == modeDiscard {
		delete(h.contents, disk.VolumeName)
		return []logFrame{{data: token + "\n"}}
	}
	name := h.open(c, envBackupName)
	if len(c.opts.Volumes) != 2 || !c.opts.Volumes[1].ReadOnly || disk.ReadOnly ||
		!slices.Contains(h.dumps, name) || h.open(c, envBackupSHA256) != strings.Repeat("a", 64) {
		return []logFrame{{data: "yüklenemedi\n", isStderr: true}}
	}
	h.contents[disk.VolumeName] = name
	return []logFrame{{data: token + " " + jobEmptied + "\n" + token + "\n"}}
}

// open, yürütücü gibi davranır: mühür uygulamaya ve değişken adına bağlıdır.
func (h *fakeHost) open(c *fakeContainer, key string) string {
	h.t.Helper()
	app, name, value := vaulttest.Open(h.t, testIdentity, c.opts.Env[key])
	if app != c.opts.AppID || name != key {
		h.t.Fatalf("%s başka bir ad için mühürlenmiş: %s/%s", key, app, name)
	}
	return value
}

type fixture struct {
	m     *Manager
	host  *fakeHost
	store *store.Store
	free  uint64
	out   strings.Builder
	steps []string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "kadran.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	sealer := vaulttest.Sealer(t, testIdentity)
	if _, err := db.EnableVault(t.Context(), sealer); err != nil {
		t.Fatal(err)
	}
	f := &fixture{host: newFakeHost(t), store: db, free: 2 << 30}
	f.m, err = New(Options{
		Store: db, Executor: f.host, Sealer: sealer, SourceCommit: testCommit,
		Memory: func() (uint64, uint64, bool) { return 4 << 30, f.free, f.free > 0 },
	})
	if err != nil {
		t.Fatal(err)
	}
	f.addApp(t, "blog", "someone", "blog")
	return f
}

func (f *fixture) addApp(t *testing.T, id, owner, repo string, volumes ...store.VolumeMount) {
	t.Helper()
	if _, err := f.store.CreateApp(t.Context(), store.App{
		ID: id, GitHost: "github.com", GitOwner: owner, GitRepo: repo, GitBranch: "main",
		DockerfilePath: "Dockerfile", ContainerPort: 8080, Replicas: 1, Domain: id + ".example.com",
		HealthPath: "/", MemoryBytes: 64 << 20, CPUMillis: 100, BlkioWeight: 500, Volumes: volumes,
	}); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) create(ctx context.Context, limits Limits) (store.AppDatabase, error) {
	return f.m.Create(ctx, "blog", limits, Progress{
		Step:   func(s string) error { f.steps = append(f.steps, s); return nil },
		Output: func(data []byte, _ bool) error { f.out.Write(data); return nil },
	})
}

func (f *fixture) mustCreate(t *testing.T) store.AppDatabase {
	t.Helper()
	db, err := f.create(t.Context(), Limits{})
	if err != nil {
		t.Fatalf("kurulum başarısız: %v", err)
	}
	return db
}

func (f *fixture) env(t *testing.T) map[string]string {
	t.Helper()
	app, err := f.store.GetApp(t.Context(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	return app.Env
}

func wantRefusal(t *testing.T, err error, mentions string) {
	t.Helper()
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), mentions) {
		t.Errorf("hata %v; FailedPrecondition ve %q bekleniyordu", err, mentions)
	}
}
