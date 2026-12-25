package dbsetup

import (
	"net/url"

	"github.com/erkanrzgc/kadran/internal/alarm"
	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/store"
)

const redisPort = 6379

// redis, uygulama başına Redis'in değerleridir (K-172). Bellek sınırının ne
// kadarının veriye ayrıldığını imajın giriş betiği hesaplar.
var redis = engine{
	name: "Redis server", product: "Redis", command: "kadran redis",
	releaseID: appdb.RedisReleaseID, jobReleaseID: appdb.RedisJobReleaseID,
	dumpVolume: appdb.RedisDumpVolume, volumePrefix: "redisdata-", dataMount: "/data",
	dockerfile: "deploy/redis/Dockerfile", port: redisPort, urlKey: store.RedisURLKey,
	minimum:       Limits{MemoryBytes: 128 << 20, CPUMillis: 500},
	backupAlarm:   alarm.KindRedisBackup,
	serverSecrets: []string{envAdminPassword, envAppPassword},
	noBackups:     true,
	records:       (*store.Store).Redis,
	secrets:       newRedisSecrets, probe: probeRedis,
}

// NewRedis, uygulamaların Redis'lerini yöneten Manager'ı kurar.
func NewRedis(o Options) (*Manager, error) { return newManager(o, redis) }

func newRedisSecrets() map[string]string {
	password := randomHex(secretBytes)
	// Kullanıcı adı boş: bazı eski istemciler adresteki adı desteklemiyor.
	address := url.URL{Scheme: "redis", User: url.UserPassword("", password), Host: "redis:6379", Path: "/0"}
	return map[string]string{
		envAdminPassword:  randomHex(secretBytes),
		envAppPassword:    password,
		store.RedisURLKey: address.String(),
	}
}
