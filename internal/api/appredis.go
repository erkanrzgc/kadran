package api

import (
	"context"

	"google.golang.org/grpc"

	"github.com/erkanrzgc/kadran/internal/dbsetup"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// CreateRedis, uygulamaya bir Redis kurar ve ilerleyişini akıtır (K-172).
func (s *Server) CreateRedis(
	req *kadranv1.CreateRedisRequest,
	stream grpc.ServerStreamingServer[kadranv1.CreateRedisResponse],
) error {
	created, err := s.createDatabase(stream.Context(), s.redis, req.GetAppId(), dbsetup.Limits{
		MemoryBytes: req.GetMemoryBytes(), CPUMillis: req.GetCpuMillis(),
	}, dbsetup.Progress{
		Step: func(text string) error {
			return stream.Send(&kadranv1.CreateRedisResponse{
				Event: &kadranv1.CreateRedisResponse_Step{Step: text},
			})
		},
		Output: func(data []byte, isStderr bool) error {
			return stream.Send(&kadranv1.CreateRedisResponse{
				Event: &kadranv1.CreateRedisResponse_Output{Output: &kadranv1.BuildOutput{
					Data: data, IsStderr: isStderr,
				}},
			})
		},
	})
	if err != nil {
		return err
	}
	return stream.Send(&kadranv1.CreateRedisResponse{
		Event: &kadranv1.CreateRedisResponse_Created{Created: created},
	})
}

// GetRedis, uygulamanın Redis'inin durumunu okur.
func (s *Server) GetRedis(
	ctx context.Context, req *kadranv1.GetRedisRequest,
) (*kadranv1.GetRedisResponse, error) {
	redis, err := s.databaseStatus(ctx, s.redis, req.GetAppId())
	if err != nil {
		return nil, err
	}
	return &kadranv1.GetRedisResponse{Redis: redis}, nil
}

// DeleteRedis, uygulamanın Redis'ini kaldırır.
func (s *Server) DeleteRedis(
	ctx context.Context, req *kadranv1.DeleteRedisRequest,
) (*kadranv1.DeleteRedisResponse, error) {
	deleted, err := s.deleteDatabase(ctx, s.redis, req.GetAppId(), req.GetSkipBackup())
	if err != nil {
		return nil, err
	}
	return &kadranv1.DeleteRedisResponse{
		AppId: req.GetAppId(), DataVolume: deleted.DataVolume, UrlRemoved: deleted.URLRemoved,
	}, nil
}

// BackupRedis, uygulamanın Redis'ini hemen yedekler.
func (s *Server) BackupRedis(
	ctx context.Context, req *kadranv1.BackupRedisRequest,
) (*kadranv1.BackupRedisResponse, error) {
	backup, err := s.backupDatabase(ctx, s.redis, req.GetAppId())
	if err != nil {
		return nil, err
	}
	return &kadranv1.BackupRedisResponse{Backup: backup}, nil
}

// ListRedisBackups, Redis yedeklerini listeler.
func (s *Server) ListRedisBackups(
	ctx context.Context, req *kadranv1.ListRedisBackupsRequest,
) (*kadranv1.ListRedisBackupsResponse, error) {
	backups, err := databaseBackups(ctx, s.redis, req.GetAppId())
	if err != nil {
		return nil, err
	}
	return &kadranv1.ListRedisBackupsResponse{Backups: backups}, nil
}

// RestoreRedis, Redis'i bir yedeğe döndürür ve ilerleyişini akıtır.
func (s *Server) RestoreRedis(
	req *kadranv1.RestoreRedisRequest,
	stream grpc.ServerStreamingServer[kadranv1.RestoreRedisResponse],
) error {
	restored, err := s.restoreDatabase(stream.Context(), s.redis, req.GetAppId(), req.GetBackupName(), dbsetup.Progress{
		Step: func(text string) error {
			return stream.Send(&kadranv1.RestoreRedisResponse{
				Event: &kadranv1.RestoreRedisResponse_Step{Step: text},
			})
		},
		Output: func(data []byte, isStderr bool) error {
			return stream.Send(&kadranv1.RestoreRedisResponse{
				Event: &kadranv1.RestoreRedisResponse_Output{Output: &kadranv1.BuildOutput{
					Data: data, IsStderr: isStderr,
				}},
			})
		},
	})
	if err != nil {
		return err
	}
	return stream.Send(&kadranv1.RestoreRedisResponse{
		Event: &kadranv1.RestoreRedisResponse_Restored{Restored: restored},
	})
}

// UpgradeRedis, Redis'i bu sunucunun imajına geçirir ve ilerleyişini akıtır.
func (s *Server) UpgradeRedis(
	req *kadranv1.UpgradeRedisRequest,
	stream grpc.ServerStreamingServer[kadranv1.UpgradeRedisResponse],
) error {
	upgraded, err := s.upgradeDatabase(stream.Context(), s.redis, req.GetAppId(), dbsetup.Progress{
		Step: func(text string) error {
			return stream.Send(&kadranv1.UpgradeRedisResponse{
				Event: &kadranv1.UpgradeRedisResponse_Step{Step: text},
			})
		},
		Output: func(data []byte, isStderr bool) error {
			return stream.Send(&kadranv1.UpgradeRedisResponse{
				Event: &kadranv1.UpgradeRedisResponse_Output{Output: &kadranv1.BuildOutput{
					Data: data, IsStderr: isStderr,
				}},
			})
		},
	})
	if err != nil {
		return err
	}
	return stream.Send(&kadranv1.UpgradeRedisResponse{
		Event: &kadranv1.UpgradeRedisResponse_Upgraded{Upgraded: upgraded},
	})
}
