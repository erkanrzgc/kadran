package sidecar

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestDatabaseScan(t *testing.T) {
	var active, peak, redis, postgres atomic.Int32
	rows := scanDatabases(context.Background(), []string{"shop", "blog", "test", "demo", "more", "last"}, func(ctx context.Context, id, engine string) (*pb.Database, error) {
		if engine == "redis" {
			redis.Add(1)
			return nil, status.Error(codes.Unimplemented, "not found")
		}
		postgres.Add(1)
		n := active.Add(1)
		defer active.Add(-1)
		time.Sleep(time.Millisecond * 10)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		switch id {
		case "shop":
			return &pb.Database{AppId: id, Status: pb.DatabaseStatus_DATABASE_STATUS_READY, Running: true, DataVolume: "private", LastBackup: &pb.DatabaseBackup{Name: "20261226T223000Z", Sha256: "private"}}, nil
		case "blog":
			return nil, status.Error(codes.NotFound, "denied")
		case "test":
			return nil, status.Error(codes.PermissionDenied, "not found")
		default:
			return nil, nil
		}
	})
	raw, _ := json.Marshal(rows)
	if postgres.Load() != 6 || peak.Load() > 4 || redis.Load() != 1 || len(rows) != 6 || rows[0].DB.State != "running" || rows[1].DB.State != "absent" || rows[2].DB.State != "failed" || rows[3].DB.State != "failed" || rows[5].Redis.State != "unsupported" || strings.Contains(string(raw), "private") {
		t.Fatal(string(raw), peak.Load(), redis.Load())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	scanDatabases(ctx, []string{"shop"}, func(context.Context, string, string) (*pb.Database, error) { t.Error("iptal"); return nil, nil })
}
func TestDatabaseStates(t *testing.T) {
	for state, want := range map[pb.DatabaseStatus]string{
		pb.DatabaseStatus_DATABASE_STATUS_CREATING:    "creating",
		pb.DatabaseStatus_DATABASE_STATUS_DELETING:    "deleting",
		pb.DatabaseStatus_DATABASE_STATUS_READY:       "stopped",
		pb.DatabaseStatus_DATABASE_STATUS_UNSPECIFIED: "failed",
	} {
		d := &pb.Database{AppId: "blog", Status: state}
		if databaseResult("blog", d, nil).State != want || databaseResult("shop", d, nil).State != "failed" {
			t.Fatal(state)
		}
	}
}

func TestDatabaseParams(t *testing.T) {
	for _, s := range []string{`{"target":"test","app_id":"shop","engine":"other"}`, `{"target":"test","app_id":"-x","engine":"redis"}`} {
		if _, err := decodeManagement("databases.backups", json.RawMessage(s)); err == nil {
			t.Fatal(s)
		}
	}
}

type redisBackupReader struct{ pb.KadranServiceClient }

func (redisBackupReader) ListRedisBackups(_ context.Context, req *pb.ListRedisBackupsRequest, _ ...grpc.CallOption) (*pb.ListRedisBackupsResponse, error) {
	if req.AppId != "shop" {
		return nil, status.Error(codes.NotFound, "unknown")
	}
	return &pb.ListRedisBackupsResponse{Backups: []*pb.DatabaseBackup{{Name: "20261226T223000Z", SizeBytes: 99, Sha256: "private"}}}, nil
}

func TestBackupFields(t *testing.T) {
	v, err := listDatabaseBackups(context.Background(), redisBackupReader{}, managementParams{Engine: "redis", AppID: "shop"})
	raw, _ := json.Marshal(v)
	if err != nil || string(raw) != `{"backups":[{"name":"20261226T223000Z","size":"99"}]}` {
		t.Fatal(string(raw), err)
	}
}

type previewLister struct{ pb.KadranServiceClient }

func (previewLister) ListApps(context.Context, *pb.ListAppsRequest, ...grpc.CallOption) (*pb.ListAppsResponse, error) {
	return &pb.ListAppsResponse{Apps: []*pb.App{{Spec: &pb.AppSpec{AppId: "blog"}}, {Spec: &pb.AppSpec{AppId: "blog-pre1", PreviewOf: "blog"}}}}, nil
}
func (previewLister) GetDatabase(context.Context, *pb.GetDatabaseRequest, ...grpc.CallOption) (*pb.GetDatabaseResponse, error) {
	return nil, status.Error(codes.NotFound, "")
}
func (previewLister) GetRedis(context.Context, *pb.GetRedisRequest, ...grpc.CallOption) (*pb.GetRedisResponse, error) {
	return nil, status.Error(codes.NotFound, "")
}

// Önizlemeye veritabanı eklenemez; sayfa onu seçenek olarak göstermemeli.
func TestDatabasesLeavePreviewsOut(t *testing.T) {
	v, err := listDatabases(t.Context(), previewLister{})
	if err != nil {
		t.Fatal(err)
	}
	out, _ := v.(map[string]any)
	if rows, ok := out["apps"].([]databaseRow); !ok || len(rows) != 1 || rows[0].ID != "blog" {
		t.Fatalf("listelenen: %+v", v)
	}
}
