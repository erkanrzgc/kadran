package cli

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// redisOnly, yalnız Redis çağrılarını bilen istemci: `redis` komutu bir
// *Database çağrısı yapsaydı uygulamanın Postgres'ine dokunurdu ve gömülü boş
// arayüz test sürecini düşürürdü.
type redisOnly struct {
	kadranv1.KadranServiceClient
	created *kadranv1.CreateRedisRequest
	deleted *kadranv1.DeleteRedisRequest
}

type redisStream struct {
	grpc.ClientStream
	sent bool
}

func (s *redisStream) Recv() (*kadranv1.CreateRedisResponse, error) {
	if s.sent {
		return nil, io.EOF
	}
	s.sent = true
	return &kadranv1.CreateRedisResponse{Event: &kadranv1.CreateRedisResponse_Created{
		Created: &kadranv1.Database{AppId: "blog", MemoryBytes: 128 << 20, CpuMillis: 500},
	}}, nil
}

func (r *redisOnly) CreateRedis(
	_ context.Context, req *kadranv1.CreateRedisRequest, _ ...grpc.CallOption,
) (grpc.ServerStreamingClient[kadranv1.CreateRedisResponse], error) {
	r.created = req
	return &redisStream{}, nil
}

func (r *redisOnly) GetRedis(context.Context, *kadranv1.GetRedisRequest, ...grpc.CallOption) (*kadranv1.GetRedisResponse, error) {
	return &kadranv1.GetRedisResponse{Redis: &kadranv1.Database{AppId: "blog", DataVolume: "redisdata-x"}}, nil
}

func (r *redisOnly) DeleteRedis(_ context.Context, req *kadranv1.DeleteRedisRequest, _ ...grpc.CallOption) (*kadranv1.DeleteRedisResponse, error) {
	r.deleted = req
	return &kadranv1.DeleteRedisResponse{AppId: "blog", DataVolume: "redisdata-x", UrlRemoved: true}, nil
}

var testRedisBackup = &kadranv1.DatabaseBackup{Name: "20261225T223000Z", SizeBytes: 77}

func (r *redisOnly) BackupRedis(context.Context, *kadranv1.BackupRedisRequest, ...grpc.CallOption) (*kadranv1.BackupRedisResponse, error) {
	return &kadranv1.BackupRedisResponse{Backup: testRedisBackup}, nil
}

func (r *redisOnly) ListRedisBackups(
	context.Context, *kadranv1.ListRedisBackupsRequest, ...grpc.CallOption,
) (*kadranv1.ListRedisBackupsResponse, error) {
	return &kadranv1.ListRedisBackupsResponse{Backups: []*kadranv1.DatabaseBackup{testRedisBackup}}, nil
}

func TestRedisCommandsCallOnlyRedis(t *testing.T) {
	rpc := &redisOnly{}
	recv, err := redisService.create(t.Context(), rpc, "blog", 256<<20, 700)
	if err != nil || rpc.created.GetAppId() != "blog" || rpc.created.GetMemoryBytes() != 256<<20 || rpc.created.GetCpuMillis() != 700 {
		t.Fatalf("istek %v, hata %v", rpc.created, err)
	}
	c, out, _ := dbCLI()
	if code := c.consumeDBCreate(redisService, recv); code != ExitOK {
		t.Errorf("çıkış %d", code)
	}
	for _, want := range []string{"The Redis server of blog is ready", "REDIS_URL was added", "backed up every night"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("kurulum çıktısında %q yok:\n%s", want, out)
		}
	}

	_, redis, err := redisService.status(t.Context(), rpc, "blog")
	if err != nil {
		t.Fatal(err)
	}
	c, out, _ = dbCLI()
	c.printDatabase(redisService, redis)
	deleted, err := redisService.remove(t.Context(), rpc, "blog", true)
	if err != nil || rpc.deleted.GetAppId() != "blog" || !rpc.deleted.GetSkipBackup() {
		t.Fatalf("silme isteği %v, hata %v", rpc.deleted, err)
	}
	c.printDatabaseDeleted(redisService, deleted)
	for _, want := range []string{"Redis server of blog", "redisdata-x", "with: kadran redis backup\n", "REDIS_URL was removed"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("çıktıda %q yok:\n%s", want, out)
		}
	}
	if strings.Contains(strings.ToLower(out.String()), "database") {
		t.Errorf("Redis çıktısı veritabanından söz ediyor:\n%s", out)
	}
}

func TestRedisBackupCommands(t *testing.T) {
	rpc := &redisOnly{}
	_, b, err := redisService.backup(t.Context(), rpc, "blog")
	if err != nil || b.GetName() != "20261225T223000Z" {
		t.Fatalf("yedek %v, hata %v", b, err)
	}
	_, backups, err := redisService.backups(t.Context(), rpc, "blog")
	if err != nil || len(backups) != 1 {
		t.Fatalf("liste %v, hata %v", backups, err)
	}
	c, out, _ := dbCLI()
	c.printDBBackups(redisService, "blog", backups)
	c.printDBBackups(redisService, "shop", nil)
	for _, want := range []string{"20261225T223000Z", "NO BACKUPS of the Redis server of shop", "kadran redis backup shop", "kadran redis restore blog <name>"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("çıktıda %q yok:\n%s", want, out)
		}
	}
}

func TestRedisErrorsNameTheCommand(t *testing.T) {
	if got := redisService.fail("create", status.Error(codes.Unimplemented, "x")).Error(); got != "this server does not support app Redis servers: upgrade the server" {
		t.Error(got)
	}
	if got := redisService.fail("create", errors.New("x")).Error(); got != "redis create: x" {
		t.Error(got)
	}
	c, _, errOut := dbCLI()
	if code := c.consumeDBCreate(redisService, func() (dbCreateEvent, error) { return nil, io.EOF }); code != ExitError ||
		!strings.Contains(errOut.String(), "kadran redis status") {
		t.Errorf("boş akış: çıkış %d, %q", code, errOut)
	}
}

type redisEvents[T any] struct {
	grpc.ClientStream
	*fakeStream[T]
}

func (s redisEvents[T]) Recv() (*T, error) { return s.fakeStream.Recv() }

func (r *redisOnly) RestoreRedis(
	_ context.Context, req *kadranv1.RestoreRedisRequest, _ ...grpc.CallOption,
) (grpc.ServerStreamingClient[kadranv1.RestoreRedisResponse], error) {
	return redisEvents[kadranv1.RestoreRedisResponse]{fakeStream: &fakeStream[kadranv1.RestoreRedisResponse]{
		msgs: []*kadranv1.RestoreRedisResponse{
			{Event: &kadranv1.RestoreRedisResponse_Step{Step: "Loading " + req.GetBackupName()}},
			{Event: &kadranv1.RestoreRedisResponse_Restored{Restored: &kadranv1.DatabaseRestored{
				Previous: testRedisBackup, OldDataVolume: "redisdata-0123456789abcdef",
			}}},
		},
	}}, nil
}

func (r *redisOnly) UpgradeRedis(
	_ context.Context, req *kadranv1.UpgradeRedisRequest, _ ...grpc.CallOption,
) (grpc.ServerStreamingClient[kadranv1.UpgradeRedisResponse], error) {
	return redisEvents[kadranv1.UpgradeRedisResponse]{fakeStream: &fakeStream[kadranv1.UpgradeRedisResponse]{
		msgs: []*kadranv1.UpgradeRedisResponse{{Event: &kadranv1.UpgradeRedisResponse_Upgraded{
			Upgraded: &kadranv1.Database{AppId: req.GetAppId(), SourceCommit: strings.Repeat("e", 40)},
		}}},
	}}, nil
}

func TestRedisRestoreAndUpgrade(t *testing.T) {
	recv, err := redisService.restore(t.Context(), &redisOnly{}, "blog", "20260101T000000Z")
	if err != nil {
		t.Fatal(err)
	}
	c, out, errOut := dbCLI()
	if code := c.consumeDBRestore(redisService, "blog", "20260101T000000Z", recv); code != ExitOK || !strings.Contains(errOut.String(), "Loading 20260101T000000Z") {
		t.Errorf("çıkış %d, %q", code, errOut)
	}
	for _, want := range []string{
		"The Redis server of blog now has the data of 20260101T000000Z", "kadran redis restore blog 20261225T223000Z",
		"in the volume redisdata-0123456789abcdef", "did not come back",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("çıktıda %q yok:\n%s", want, out)
		}
	}
	up, err := redisService.upgrade(t.Context(), &redisOnly{}, "blog")
	if err != nil {
		t.Fatal(err)
	}
	c, out, _ = dbCLI()
	if code := c.consumeDBUpgrade(redisService, up); code != ExitOK || !strings.Contains(out.String(), "The Redis server of blog runs the Redis image of Kadran commit eeeeeee") {
		t.Errorf("çıkış %d, %q", code, out)
	}
}
