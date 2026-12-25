package cli

import (
	"context"

	"google.golang.org/protobuf/proto"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// dbService, `db` ile `redis` komutlarının ayrıldığı her şeydir (K-172).
type dbService struct {
	command string
	// title cümle başındaki, noun cümle içindeki ad.
	title, noun string
	urlKey      string
	minMemory   string
	// product, imajın adı.
	product string
	// replaced, geri yüklemenin yerinden ettiği verinin nerede durduğu.
	replaced func(r *kadranv1.DatabaseRestored) string

	create func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string, memory uint64, cpu uint32) (func() (dbCreateEvent, error), error)
	// status, -json için yanıtın kendisini de döndürür.
	status func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string) (proto.Message, *kadranv1.Database, error)
	remove func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string, skipBackup bool) (dbDeleted, error)
	// backup ve backups da yanıtın kendisini döndürür.
	backup  func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string) (proto.Message, *kadranv1.DatabaseBackup, error)
	backups func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string) (proto.Message, []*kadranv1.DatabaseBackup, error)

	restore func(ctx context.Context, rpc kadranv1.KadranServiceClient, app, backup string) (func() (dbRestoreEvent, error), error)
	upgrade func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string) (func() (dbUpgradeEvent, error), error)
}

// dbRestoreEvent ve dbUpgradeEvent, o akışların bir olayıdır.
type dbRestoreEvent interface {
	dbEvent
	GetRestored() *kadranv1.DatabaseRestored
}

type dbUpgradeEvent interface {
	dbEvent
	GetUpgraded() *kadranv1.Database
}

// dbCreateEvent, kurulum akışının bir olayıdır.
type dbCreateEvent interface {
	dbEvent
	GetCreated() *kadranv1.Database
}

type dbDeleted interface {
	proto.Message
	GetAppId() string
	GetDataVolume() string
	GetUrlRemoved() bool
}

var postgresService = dbService{
	command: "db", title: "Database", noun: "database", urlKey: "DATABASE_URL", minMemory: "256Mi",
	product: "Postgres",
	replaced: func(*kadranv1.DatabaseRestored) string {
		return "the replaced database. It stays on the server as app_old until you run a restore again."
	},
	create: func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string, memory uint64, cpu uint32) (func() (dbCreateEvent, error), error) {
		stream, err := rpc.CreateDatabase(ctx, &kadranv1.CreateDatabaseRequest{AppId: app, MemoryBytes: memory, CpuMillis: cpu})
		if err != nil {
			return nil, err
		}
		return func() (dbCreateEvent, error) { return stream.Recv() }, nil
	},
	status: func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string) (proto.Message, *kadranv1.Database, error) {
		resp, err := rpc.GetDatabase(ctx, &kadranv1.GetDatabaseRequest{AppId: app})
		return resp, resp.GetDatabase(), err
	},
	remove: func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string, skipBackup bool) (dbDeleted, error) {
		return rpc.DeleteDatabase(ctx, &kadranv1.DeleteDatabaseRequest{AppId: app, SkipBackup: skipBackup})
	},
	backup: func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string) (proto.Message, *kadranv1.DatabaseBackup, error) {
		resp, err := rpc.BackupDatabase(ctx, &kadranv1.BackupDatabaseRequest{AppId: app})
		return resp, resp.GetBackup(), err
	},
	backups: func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string) (proto.Message, []*kadranv1.DatabaseBackup, error) {
		resp, err := rpc.ListDatabaseBackups(ctx, &kadranv1.ListDatabaseBackupsRequest{AppId: app})
		return resp, resp.GetBackups(), err
	},
	restore: func(ctx context.Context, rpc kadranv1.KadranServiceClient, app, backup string) (func() (dbRestoreEvent, error), error) {
		stream, err := rpc.RestoreDatabase(ctx, &kadranv1.RestoreDatabaseRequest{AppId: app, BackupName: backup})
		if err != nil {
			return nil, err
		}
		return func() (dbRestoreEvent, error) { return stream.Recv() }, nil
	},
	upgrade: func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string) (func() (dbUpgradeEvent, error), error) {
		stream, err := rpc.UpgradeDatabase(ctx, &kadranv1.UpgradeDatabaseRequest{AppId: app})
		if err != nil {
			return nil, err
		}
		return func() (dbUpgradeEvent, error) { return stream.Recv() }, nil
	},
}

var redisService = dbService{
	command: "redis", title: "Redis server", noun: "Redis server", urlKey: "REDIS_URL", minMemory: "128Mi",
	product: "Redis",
	replaced: func(r *kadranv1.DatabaseRestored) string {
		return "the replaced data. It stays on the server in the volume " + r.GetOldDataVolume() + " until you run a restore again.\n" +
			"Keys that have expired since the backup did not come back; jobs that were queued then are queued again."
	},
	create: func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string, memory uint64, cpu uint32) (func() (dbCreateEvent, error), error) {
		stream, err := rpc.CreateRedis(ctx, &kadranv1.CreateRedisRequest{AppId: app, MemoryBytes: memory, CpuMillis: cpu})
		if err != nil {
			return nil, err
		}
		return func() (dbCreateEvent, error) { return stream.Recv() }, nil
	},
	status: func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string) (proto.Message, *kadranv1.Database, error) {
		resp, err := rpc.GetRedis(ctx, &kadranv1.GetRedisRequest{AppId: app})
		return resp, resp.GetRedis(), err
	},
	remove: func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string, skipBackup bool) (dbDeleted, error) {
		return rpc.DeleteRedis(ctx, &kadranv1.DeleteRedisRequest{AppId: app, SkipBackup: skipBackup})
	},
	backup: func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string) (proto.Message, *kadranv1.DatabaseBackup, error) {
		resp, err := rpc.BackupRedis(ctx, &kadranv1.BackupRedisRequest{AppId: app})
		return resp, resp.GetBackup(), err
	},
	backups: func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string) (proto.Message, []*kadranv1.DatabaseBackup, error) {
		resp, err := rpc.ListRedisBackups(ctx, &kadranv1.ListRedisBackupsRequest{AppId: app})
		return resp, resp.GetBackups(), err
	},
	restore: func(ctx context.Context, rpc kadranv1.KadranServiceClient, app, backup string) (func() (dbRestoreEvent, error), error) {
		stream, err := rpc.RestoreRedis(ctx, &kadranv1.RestoreRedisRequest{AppId: app, BackupName: backup})
		if err != nil {
			return nil, err
		}
		return func() (dbRestoreEvent, error) { return stream.Recv() }, nil
	},
	upgrade: func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string) (func() (dbUpgradeEvent, error), error) {
		stream, err := rpc.UpgradeRedis(ctx, &kadranv1.UpgradeRedisRequest{AppId: app})
		if err != nil {
			return nil, err
		}
		return func() (dbUpgradeEvent, error) { return stream.Recv() }, nil
	},
}

// runRedis, `redis` alt komutlarını dağıtır (K-172).
func (c *cli) runRedis(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return c.usageError("`redis` needs a subcommand: create, status, backup, backups, restore, upgrade or delete")
	}
	switch args[0] {
	case "create":
		return c.dbCreate(ctx, redisService, args[1:])
	case "status":
		return c.dbStatus(ctx, redisService, args[1:])
	case "backup":
		return c.dbBackup(ctx, redisService, args[1:])
	case "backups":
		return c.dbBackups(ctx, redisService, args[1:])
	case "restore":
		return c.dbRestore(ctx, redisService, args[1:])
	case "upgrade":
		return c.dbUpgrade(ctx, redisService, args[1:])
	case "delete":
		return c.dbDelete(ctx, redisService, args[1:])
	default:
		return c.usageError("unknown redis subcommand %q — create, status, backup, backups, restore, upgrade or delete", args[0])
	}
}
