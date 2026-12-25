// Package appdb, bir uygulamanın kendi ağında çalışan Postgres'in (K-171) ve
// Redis'in (K-172) ayrılmış adlarını tanımlar.
package appdb

import "regexp"

// Veritabanı, uygulamanın kendi app_id'si altında çalışır; onu uygulamanın
// sürümlerinden ayıran tek şey sürüm adıdır. Deponun ürettiği sürüm adları
// "r" ile başlar (store.ReleaseID), yani çakışmaz.
const (
	// ReleaseID, veritabanı konteynerinin sürüm adıdır.
	ReleaseID = "db"
	// JobReleaseID, yedek ve geri yükleme gibi tek seferlik işlerin sürüm adıdır.
	JobReleaseID = "dbjob"
	// DumpVolume, yedeklerin durduğu diskin adıdır.
	DumpVolume = "pgdump"

	// Redis'in aynı işi gören adları.
	RedisReleaseID    = "redis"
	RedisJobReleaseID = "redisjob"
	RedisDumpVolume   = "redisdump"
)

// dataVolumePat, veri dizininin adıdır. Her kurulum yeni bir ad alır, böylece
// eski verinin üstüne kurulum olmaz.
var dataVolumePat = regexp.MustCompile(`^(pgdata|redisdata)-[0-9a-f]{16}$`)

// ReservedRelease, adın bir uygulama sürümüne değil veritabanına ya da Redis'e
// ait olduğunu söyler.
func ReservedRelease(id string) bool {
	switch id {
	case ReleaseID, JobReleaseID, RedisReleaseID, RedisJobReleaseID:
		return true
	}
	return false
}

// IsRedis, ayrılmış adın Redis'e ait olduğunu söyler.
func IsRedis(id string) bool { return id == RedisReleaseID || id == RedisJobReleaseID }

// ReservedVolume, adın veritabanının ya da Redis'in disklerine ayrıldığını söyler.
func ReservedVolume(name string) bool {
	return name == DumpVolume || name == RedisDumpVolume || dataVolumePat.MatchString(name)
}
