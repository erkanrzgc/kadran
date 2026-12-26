package dbsetup

import (
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/vault/vaulttest"
)

// redisFixture, uygulamasında çalışan bir Postgres de olan Redis kurar.
func redisFixture(t *testing.T) (*fixture, *sharedHost) {
	t.Helper()
	neighbour, f := newFixture(t), newFixture(t)
	neighbour.mustCreate(t)
	host := &sharedHost{engine: redis, fakeHost: f.host, neighbour: neighbour.host}
	m, err := NewRedis(Options{
		Store: f.store, Executor: host, Sealer: f.m.sealer, SourceCommit: testCommit, Memory: f.m.memory,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.m = m
	return f, host
}

func TestRedisCreate(t *testing.T) {
	f, host := redisFixture(t)
	// Komşusunun ayrılmış diski Redis'i ilgilendirmez; uygulamanın bu commit'le
	// sürümü olması da: imajının adı ayrı.
	if _, err := f.store.StartRelease(t.Context(), "blog", testCommit); err != nil {
		t.Fatal(err)
	}
	db, err := f.create(t.Context(), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if !appdb.ReservedVolume(db.DataVolume) || !strings.HasPrefix(db.DataVolume, "redisdata-") ||
		db.MemoryBytes != 128<<20 || db.CPUMillis != 500 {
		t.Errorf("kayıt %+v", db)
	}
	if got := host.buildReq; got.GetDockerfilePath() != "deploy/redis/Dockerfile" || got.GetRelease().GetReleaseId() != "redis" {
		t.Errorf("derlenen %v", got)
	}
	if o := host.created[0]; o.ReleaseID != "redis" || o.ContainerPort != 6379 || o.Volumes[0].MountPath != "/data" {
		t.Errorf("sunucu %+v", o)
	}

	app, err := f.store.GetApp(t.Context(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	_, _, plain := vaulttest.Open(t, testIdentity, app.Env[store.RedisURLKey])
	_, _, password := vaulttest.Open(t, testIdentity, db.Secrets[envAppPassword])
	address, err := url.Parse(plain)
	if err != nil {
		t.Fatal("adres ayrıştırılamadı")
	}
	if got, _ := address.User.Password(); address.Scheme != "redis" || address.Host != "redis:6379" ||
		address.User.Username() != "" || got != password || len(password) != 2*secretBytes {
		t.Error("REDIS_URL sunucunun parolasını ya da adını taşımıyor")
	}
	if _, taken := app.Env[store.DatabaseURLKey]; taken {
		t.Error("Redis kurulumu DATABASE_URL yazdı")
	}
}

// Redis parolalarını diskinde tutmaz: kaybolan konteyner parolasız kurulsaydı
// ya açılmaz ya da korumasız açılırdı.
func TestRedisKeepsItsPasswordsWhenRecreated(t *testing.T) {
	f, host := redisFixture(t)
	db, err := f.create(t.Context(), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	delete(f.host.containers, appdb.ReleaseID)
	host.created = nil
	if recreated, err := f.m.Revive(t.Context(), db); err != nil || !recreated {
		t.Fatalf("yeniden kurulmadı: %v %v", recreated, err)
	}
	env := host.created[0].Env
	for _, key := range []string{envAdminPassword, envAppPassword} {
		if env[key] == "" || env[key] != db.Secrets[key] {
			t.Errorf("%s verilmedi", key)
		}
	}
	if _, _, mode := vaulttest.Open(t, testIdentity, env[envMode]); mode != modeExisting {
		t.Errorf("tür %q: disk kaybolduysa boş bir Redis açılırdı", mode)
	}
}

func TestRedisBackupAndDelete(t *testing.T) {
	f, host := redisFixture(t)
	db, err := f.create(t.Context(), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	var job *fakeContainer
	f.host.onJobLogs = func() { job = f.host.containers[appdb.JobReleaseID] }
	if _, err := f.m.Backup(t.Context(), "blog"); err != nil {
		t.Fatal(err)
	}
	// İş yalnız yöneticinin parolasını alır ve yalnız Redis'in yedek diskini görür.
	if v := job.opts.Volumes[0]; job.opts.Env[envAppPassword] != "" || job.opts.Env[envAdminPassword] == "" ||
		v.VolumeName != "redisdump" || v.MountPath != "/data" || v.ReadOnly {
		t.Errorf("yedek işi: disk %+v", v)
	}

	f.host.jobOutput = func(string) []logFrame { return nil }
	_, err = f.m.Delete(t.Context(), "blog", false)
	wantRefusal(t, err, "the final backup failed, nothing was deleted")
	if !f.host.containers[appdb.ReleaseID].running {
		t.Fatal("reddedilen silme sunucuyu durdurdu")
	}
	f.host.jobOutput = nil
	got, err := f.m.Delete(t.Context(), "blog", true)
	if err != nil || got.DataVolume != db.DataVolume || !got.URLRemoved {
		t.Fatalf("silme %+v %v", got, err)
	}
	if !host.neighbour.containers[appdb.ReleaseID].running {
		t.Error("Redis silinirken Postgres durdu")
	}
}

// Bir servise ayrılmış disk adı ötekinin kurulumunu engellemez.
func TestEachServiceGuardsItsOwnVolumes(t *testing.T) {
	for name, owner := range map[string]string{
		"pgdump": "postgres", "pgdata-0123456789abcdef": "postgres",
		"redisdump": "redis", "redisdata-0123456789abcdef": "redis",
		"redisdata-yedek": "", "pgdata-yedek": "", "veri": "",
	} {
		if postgres.ownsVolume(name) != (owner == "postgres") || redis.ownsVolume(name) != (owner == "redis") {
			t.Errorf("%q yanlış servise ait", name)
		}
	}
}

func TestProbeRedis(t *testing.T) {
	for name, tc := range map[string]struct {
		answer string
		want   State
	}{
		"parola soruyor":   {"-NOAUTH Authentication required.\r\n", Accepting},
		"bağlantı dolu":    {"-ERR max number of clients reached\r\n", Accepting},
		"yükleniyor":       {"-LOADING Valkey is loading the dataset in memory\r\n", Starting},
		"parola sormuyor":  {"+PONG\r\n", Silent},
		"başka hata":       {"-ERR unknown NOAUTH\r\n", Silent},
		"yanıtsız kapanış": {"", Silent},
		"yarım yanıt":      {"-NOAUTH Auth", Silent},
		"HTTP sunucusu":    {"HTTP/1.1 400 Bad Request\r\n\r\n", Silent},
		"bitmeyen satır":   {strings.Repeat("x", 2*probeMaxBody), Silent},
	} {
		t.Run(name, func(t *testing.T) {
			if got, why := probeRedis(t.Context(), answeringLine(t, tc.answer)); got != tc.want || (why == "") != (got == Accepting) {
				t.Errorf("durum %d (%s), %d bekleniyordu", got, why, tc.want)
			}
		})
	}
}

// TestProbeRealRedis'i scripts/check-redis-image.sh gerçek imajla koşar.
func TestProbeRealRedis(t *testing.T) {
	addr := os.Getenv("KADRAN_REDIS_ADDR")
	if addr == "" {
		t.Skip("KADRAN_REDIS_ADDR yok: scripts/check-redis-image.sh koşar")
	}
	for range 20 {
		if got, why := probeRedis(t.Context(), addr); got != Accepting || why != "" {
			t.Fatalf("durum %d (%s), parola sorusu bekleniyordu", got, why)
		}
	}
}

// Değişken adları, türler ve bağ noktası iki dilde yazılı.
func TestRedisImageAgreesWithTheConstants(t *testing.T) {
	script, err := os.ReadFile("../../deploy/redis/entrypoint.sh")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("../../" + redis.dockerfile); err != nil {
		t.Error(err)
	}
	for _, want := range []string{
		"${" + envMode + ":-}", "$" + envAdminPassword + "\"", "$" + envAppPassword + "\"", "$" + envJobToken + "\"", envBackupName, envKeepBackup,
		"\n" + modeServer + ") ", "\n" + modeCheck + ") ", "\n" + modeBackup + ") ", "\n" + modeExisting + ")\n", "DATA=" + redis.dataMount + "\n",
		"-h redis ping", `"port 6379"`,
	} {
		if !strings.Contains(string(script), want) {
			t.Errorf("giriş betiğinde %q yok", want)
		}
	}
}
