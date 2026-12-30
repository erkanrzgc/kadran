package api

import (
	"context"

	"github.com/erkanrzgc/kadran/internal/appbackup"
	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func appBackupProto(b store.AppBackup) (*v1.AppBackup, error) {
	at, err := (store.DatabaseBackup{Name: b.Name}).TakenAt()
	if err != nil {
		return nil, err
	}
	return &v1.AppBackup{Name: b.Name, TakenAt: timestamppb.New(at), CommitSha: b.Commit, Kind: b.Kind, SizeBytes: b.SizeBytes, Volumes: b.Volumes, DatabaseBackup: b.Database, RedisBackup: b.Redis}, nil
}

func (s *Server) ListAppBackups(ctx context.Context, req *v1.ListAppBackupsRequest) (*v1.ListAppBackupsResponse, error) {
	id := req.GetAppId()
	if _, err := s.store.GetApp(ctx, id); err != nil {
		return nil, appError(err)
	}
	list, err := s.store.ListAppBackups(ctx, id)
	if err != nil {
		return nil, appError(err)
	}
	resp := &v1.ListAppBackupsResponse{}
	for _, b := range list {
		item, err := appBackupProto(b)
		if err != nil {
			return nil, appError(err)
		}
		resp.Backups = append(resp.Backups, item)
	}
	return resp, nil
}

func (s *Server) appDisks(ctx context.Context, id, name string, p appbackup.Progress) (*v1.AppBackup, error) {
	if s.appBackups == nil {
		return nil, status.Error(codes.Unimplemented, "app backups are unavailable")
	}
	action := "app.backup"
	params := map[string]string{}
	if name != "" {
		action = "app.restore"
		params["backup"] = name
	}
	b, err := s.appBackups.Run(ctx, id, name, p)
	if err == nil {
		params["backup"] = b.Name
	}
	if err = s.completed(ctx, action, appTarget(id), params, err); err != nil {
		return nil, appError(err)
	}
	return appBackupProto(b)
}

func (s *Server) BackupApp(req *v1.BackupAppRequest, stream grpc.ServerStreamingServer[v1.BackupAppResponse]) error {
	b, err := s.appDisks(stream.Context(), req.GetAppId(), "", func(text string) error {
		return stream.Send(&v1.BackupAppResponse{Event: &v1.BackupAppResponse_Step{Step: text}})
	})
	if err != nil {
		return err
	}
	return stream.Send(&v1.BackupAppResponse{Event: &v1.BackupAppResponse_Backup{Backup: b}})
}

func (s *Server) RestoreApp(req *v1.RestoreAppRequest, stream grpc.ServerStreamingServer[v1.RestoreAppResponse]) error {
	if _, err := (store.DatabaseBackup{Name: req.GetBackupName()}).TakenAt(); err != nil {
		return status.Errorf(codes.InvalidArgument, "invalid app backup name: %v", err)
	}
	b, err := s.appDisks(stream.Context(), req.GetAppId(), req.GetBackupName(), func(text string) error {
		return stream.Send(&v1.RestoreAppResponse{Event: &v1.RestoreAppResponse_Step{Step: text}})
	})
	if err != nil {
		return err
	}
	return stream.Send(&v1.RestoreAppResponse{Event: &v1.RestoreAppResponse_Restored{Restored: b}})
}
