package appdb

import (
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/store"
)

func TestReservedVolume(t *testing.T) {
	cases := map[string]bool{
		"pgdump":                              true,
		"pgdata-0123456789abcdef":             true,
		"redisdump":                           true,
		"redisdata-0123456789abcdef":          true,
		"redisdata":                           false,
		"redisdata-0123456789abcde":           false,
		"redis-data":                          false,
		"db-data":                             false,
		"pgdata":                              false,
		"pgdata-yedek":                        false,
		"pgdata-0123456789abcde":              false, // 15 hane
		"pgdata-0123456789abcdef0":            false, // 17 hane
		"pgdata-0123456789ABCDEF":             false,
		"my-pgdump":                           false,
		"pgdump-2":                            false,
		"x-pgdata-" + strings.Repeat("a", 16): false,
		"pgdata-" + strings.Repeat("a", 16) + "\n": false,
	}
	for name, want := range cases {
		if got := ReservedVolume(name); got != want {
			t.Errorf("ReservedVolume(%q) = %v, %v bekleniyordu", name, got, want)
		}
	}
}

func TestReservedRelease(t *testing.T) {
	for _, id := range []string{"part-my-sql", ReleaseID, JobReleaseID, RedisReleaseID, RedisJobReleaseID} {
		if !ReservedRelease(id) {
			t.Errorf("%q ayrılmış değil", id)
		}
	}
	for _, id := range []string{"", "r1", "d", "db1", "dbjob2", "DB", "redis1", "r"} {
		if ReservedRelease(id) {
			t.Errorf("%q ayrılmış sayıldı", id)
		}
	}
}

// Uygulama sürümü ile veritabanı aynı adı alabilseydi süzgeç canlı sürümü
// gizlerdi. Deponun ürettiği adlar bu yüzden burada sınanıyor.
func TestStoreReleaseIDsAreNeverReserved(t *testing.T) {
	for _, seq := range []uint32{0, 1, 9, 10, 4294967295} {
		if id := store.ReleaseID(seq); ReservedRelease(id) {
			t.Errorf("deponun ürettiği %q ayrılmış", id)
		}
	}
}
