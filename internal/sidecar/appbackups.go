package sidecar

import (
	"context"

	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type appBackup struct {
	databaseBackup
	Kind     string `json:"kind"`
	Postgres bool   `json:"postgres"`
	Redis    bool   `json:"redis"`
}

type appBackupRow struct {
	ID    string `json:"id"`
	Daily bool   `json:"daily"`
	// State, "read" ya da "failed": okunamayan liste boş liste sayılmaz.
	State   string      `json:"state"`
	Backups []appBackup `json:"backups"`
}

// listAppBackups, diski olan uygulamaların yedekleri (K-197). Yöntemi
// tanımayan eski sunucuda supported=false döner.
func listAppBackups(ctx context.Context, rpc pb.KadranServiceClient) (any, error) {
	apps, err := rpc.ListApps(ctx, &pb.ListAppsRequest{})
	if err != nil {
		return nil, err
	}
	rows := []appBackupRow{}
	for _, app := range apps.GetApps() {
		spec := app.GetSpec()
		if !hasDisk(spec) || !desktopAppID.MatchString(spec.GetAppId()) {
			continue
		}
		resp, err := rpc.ListAppBackups(ctx, &pb.ListAppBackupsRequest{AppId: spec.GetAppId()})
		if status.Code(err) == codes.Unimplemented {
			return map[string]any{"supported": false, "apps": []appBackupRow{}}, nil
		}
		row := appBackupRow{ID: spec.GetAppId(), Daily: spec.GetDailyBackup(), State: "failed", Backups: []appBackup{}}
		if list, ok := projectAppBackups(resp.GetBackups()); ok && err == nil {
			row.State, row.Backups = "read", list
		}
		rows = append(rows, row)
	}
	return map[string]any{"supported": true, "apps": rows}, ctx.Err()
}

func hasDisk(spec *pb.AppSpec) bool {
	if len(spec.GetVolumes()) > 0 {
		return true
	}
	for _, part := range spec.GetParts().GetItems() {
		if len(part.GetVolumes()) > 0 {
			return true
		}
	}
	return false
}

func projectAppBackups(list []*pb.AppBackup) ([]appBackup, bool) {
	out := make([]appBackup, 0, len(list))
	for _, b := range list {
		base := projectBackup(&pb.DatabaseBackup{Name: b.GetName(), SizeBytes: b.GetSizeBytes()})
		if base == nil {
			return nil, false
		}
		out = append(out, appBackup{databaseBackup: *base, Kind: b.GetKind(), Postgres: b.GetDatabaseBackup() != "", Redis: b.GetRedisBackup() != ""})
	}
	return out, true
}
