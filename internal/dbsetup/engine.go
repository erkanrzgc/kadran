package dbsetup

import (
	"context"

	"github.com/erkanrzgc/kadran/internal/alarm"
	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/store"
)

// engine, bir servisi ötekilerden ayıran değerlerdir (K-172). Bir uygulamada
// yan yana çalışan iki servisin adları, diskleri ve sürümleri ayrı olmalı.
//
// Giriş betiğinin değişkenleri ve türleri burada değil: bütün imajlar aynı
// sözleşmeyi konuşuyor (manager.go).
type engine struct {
	// name, iletilerdeki ad: "a <name>", "the <name> of blog", "<name>s".
	name string
	// product, imajın ilerleme adımlarındaki adı.
	product string
	// command, iletilerde önerilen komutun başı.
	command string

	releaseID    string
	jobReleaseID string

	// dumpVolume yedeklerin diski; veri diski volumePrefix ile başlar.
	dumpVolume   string
	volumePrefix string
	// dataMount, taban imajın VOLUME yoludur. Bağsız bir konteyner orada
	// adsız bir disk bırakır: yürütücü konteyneri kaldırırken onu silmiyor.
	dataMount string

	dockerfile string
	// port konteynerin iç portudur; sunucuda port açılmaz.
	port uint32
	// urlKey, uygulamanın servisin adresini aldığı değişken.
	urlKey string
	// minimum, hem en az hem varsayılan kota.
	minimum     Limits
	backupAlarm string

	// records, servisin kontrol düzlemindeki kayıtlarını seçer.
	records func(*store.Store) *store.Databases
	// secrets, bir kurulumun parolalarını üretir.
	secrets func() map[string]string
	probe   func(ctx context.Context, addr string) (State, string)
}

// postgres değerleri v0.17.0 ile kurulan veritabanlarının sözleşmesidir; onlar
// kendi commit'lerinin imajıyla çalışmayı sürdürüyor.
var postgres = engine{
	name: "database", product: "Postgres", command: "kadran db",
	releaseID: appdb.ReleaseID, jobReleaseID: appdb.JobReleaseID,
	dumpVolume: appdb.DumpVolume, volumePrefix: "pgdata-", dataMount: dataMount,
	dockerfile: dockerfile, port: postgresPort, urlKey: store.DatabaseURLKey,
	minimum:     Limits{MemoryBytes: DefaultMemoryBytes, CPUMillis: DefaultCPUMillis},
	backupAlarm: alarm.KindDatabaseBackup,
	records:     (*store.Store).Postgres,
	secrets:     newSecrets, probe: probe,
}

func (e engine) backupAlarmID(appID string) string { return e.backupAlarm + ":" + appID }
