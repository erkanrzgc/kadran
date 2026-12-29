package sidecar

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type databaseBackup struct {
	Name string `json:"name"`
	Size uint64 `json:"size,string"`
}
type databaseView struct {
	State  string          `json:"state"`
	Memory uint64          `json:"memory,string"`
	Last   *databaseBackup `json:"last,omitempty"`
}
type databaseRow struct {
	ID    string       `json:"id"`
	DB    databaseView `json:"db"`
	Redis databaseView `json:"redis"`
}
type lookup func(context.Context, string, string) (*pb.Database, error)

func listDatabases(ctx context.Context, rpc pb.KadranServiceClient) (any, error) {
	apps, err := rpc.ListApps(ctx, &pb.ListAppsRequest{})
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, app := range apps.GetApps() {
		id := app.GetSpec().GetAppId()
		if !desktopAppID.MatchString(id) {
			return nil, errors.New("invalid app id")
		}
		if app.GetSpec().GetPreviewOf() == "" {
			ids = append(ids, id)
		}
	}
	rows := scanDatabases(ctx, ids, func(ctx context.Context, id, engine string) (*pb.Database, error) {
		if engine == "db" {
			resp, err := rpc.GetDatabase(ctx, &pb.GetDatabaseRequest{AppId: id})
			return resp.GetDatabase(), err
		}
		resp, err := rpc.GetRedis(ctx, &pb.GetRedisRequest{AppId: id})
		return resp.GetRedis(), err
	})
	return map[string]any{"apps": rows}, ctx.Err()
}

// Her türün ilk yanıtını bekle; eski sunucuya o tür için tek istek yeter.
func scanDatabases(ctx context.Context, ids []string, get lookup) []databaseRow {
	rows := make([]databaseRow, len(ids))
	for i, id := range ids {
		rows[i].ID = id
	}
	slots := make(chan struct{}, 4)
	var engines sync.WaitGroup
	for _, engine := range []string{"db", "redis"} {
		engines.Add(1)
		go func() {
			defer engines.Done()
			var unsupported atomic.Bool
			var pending sync.WaitGroup
			read := func(i int) {
				defer func() { <-slots; pending.Done() }()
				v := databaseView{State: "unsupported"}
				if !unsupported.Load() && ctx.Err() == nil {
					db, err := get(ctx, ids[i], engine)
					v = databaseResult(ids[i], db, err)
					if v.State == "unsupported" {
						unsupported.Store(true)
					}
				}
				if engine == "db" {
					rows[i].DB = v
				} else {
					rows[i].Redis = v
				}
			}
			for i := range ids {
				if ctx.Err() != nil {
					break
				}
				slots <- struct{}{}
				pending.Add(1)
				if i == 0 {
					read(i)
				} else {
					go read(i)
				}
			}
			pending.Wait()
		}()
	}
	engines.Wait()
	return rows
}

func projectBackup(b *pb.DatabaseBackup) *databaseBackup {
	if _, err := time.Parse("20060102T150405Z", b.GetName()); err != nil || len(b.GetName()) != 16 {
		return nil
	}
	return &databaseBackup{b.Name, b.SizeBytes}
}

func databaseResult(id string, d *pb.Database, err error) databaseView {
	failed := databaseView{State: "failed"}
	switch status.Code(err) {
	case codes.NotFound:
		return databaseView{State: "absent"}
	case codes.Unimplemented:
		return databaseView{State: "unsupported"}
	case codes.OK:
	default:
		return failed
	}
	if d.GetAppId() != id {
		return failed
	}
	v := databaseView{Memory: d.MemoryBytes}
	switch d.Status {
	case pb.DatabaseStatus_DATABASE_STATUS_READY:
		v.State = "stopped"
		if d.Running {
			v.State = "running"
		}
	case pb.DatabaseStatus_DATABASE_STATUS_CREATING:
		v.State = "creating"
	case pb.DatabaseStatus_DATABASE_STATUS_DELETING:
		v.State = "deleting"
	default:
		return failed
	}
	if d.LastBackup != nil {
		v.Last = projectBackup(d.LastBackup)
		if v.Last == nil {
			return failed
		}
	}
	return v
}

func listDatabaseBackups(ctx context.Context, rpc pb.KadranServiceClient, p managementParams) (any, error) {
	var backups []*pb.DatabaseBackup
	if p.Engine == "db" {
		resp, err := rpc.ListDatabaseBackups(ctx, &pb.ListDatabaseBackupsRequest{AppId: p.AppID})
		if err != nil {
			return nil, err
		}
		backups = resp.GetBackups()
	} else {
		resp, err := rpc.ListRedisBackups(ctx, &pb.ListRedisBackupsRequest{AppId: p.AppID})
		if err != nil {
			return nil, err
		}
		backups = resp.GetBackups()
	}
	out := make([]*databaseBackup, len(backups))
	for i, b := range backups {
		out[i] = projectBackup(b)
		if out[i] == nil {
			return nil, errors.New("invalid backup name")
		}
	}
	return map[string]any{"backups": out}, nil
}
