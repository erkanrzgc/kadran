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
	// canRestore, yedek listesinin geri yükleme komutunu gösterip göstermediği.
	canRestore bool

	create func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string, memory uint64, cpu uint32) (func() (dbCreateEvent, error), error)
	// status, -json için yanıtın kendisini de döndürür.
	status func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string) (proto.Message, *kadranv1.Database, error)
	remove func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string, skipBackup bool) (dbDeleted, error)
	// backup ve backups da yanıtın kendisini döndürür.
	backup  func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string) (proto.Message, *kadranv1.DatabaseBackup, error)
	backups func(ctx context.Context, rpc kadranv1.KadranServiceClient, app string) (proto.Message, []*kadranv1.DatabaseBackup, error)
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
	canRestore: true,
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
}

var redisService = dbService{
	command: "redis", title: "Redis server", noun: "Redis server", urlKey: "REDIS_URL", minMemory: "128Mi",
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
}

// runRedis, `redis` alt komutlarını dağıtır (K-172).
func (c *cli) runRedis(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return c.usageError("`redis` needs a subcommand: create, status, backup, backups or delete")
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
	case "delete":
		return c.dbDelete(ctx, redisService, args[1:])
	default:
		return c.usageError("unknown redis subcommand %q — create, status, backup, backups or delete", args[0])
	}
}
