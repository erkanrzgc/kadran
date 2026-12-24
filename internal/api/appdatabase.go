package api

import (
	"context"
	"strconv"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/erkanrzgc/kadran/internal/alarm"
	"github.com/erkanrzgc/kadran/internal/dbsetup"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

// Databases, uygulama veritabanlarını yönetir; *dbsetup.Manager karşılıyor.
// Uygulama kilidi bu pakette alınır.
type Databases interface {
	Create(ctx context.Context, appID string, limits dbsetup.Limits, p dbsetup.Progress) (store.AppDatabase, error)
	Status(ctx context.Context, appID string) (dbsetup.Status, error)
	Delete(ctx context.Context, appID string, skipBackup bool) (dbsetup.Deleted, error)
	// Backup uygulama kilidini istemez; işlerin kendi kilidi var.
	Backup(ctx context.Context, appID string) (store.DatabaseBackup, error)
	Backups(ctx context.Context, appID string) ([]store.DatabaseBackup, error)
	Restore(ctx context.Context, appID, backup string, p dbsetup.Progress) (before store.DatabaseBackup, err error)
	Upgrade(ctx context.Context, appID string, p dbsetup.Progress) (store.AppDatabase, error)
}

// CreateDatabase, uygulamaya bir Postgres kurar ve ilerleyişini akıtır.
func (s *Server) CreateDatabase(
	req *kadranv1.CreateDatabaseRequest,
	stream grpc.ServerStreamingServer[kadranv1.CreateDatabaseResponse],
) error {
	const action = "db.create"
	ctx, appID := stream.Context(), req.GetAppId()
	tgt, params := appTarget(appID), map[string]string{}

	release, err := s.acquireApp(ctx, appID)
	if err != nil {
		return s.completed(ctx, action, tgt, params, err)
	}
	defer release()

	db, err := s.databases.Create(ctx, appID, dbsetup.Limits{
		MemoryBytes: req.GetMemoryBytes(), CPUMillis: req.GetCpuMillis(),
	}, dbsetup.Progress{
		Step: func(text string) error {
			return stream.Send(&kadranv1.CreateDatabaseResponse{
				Event: &kadranv1.CreateDatabaseResponse_Step{Step: text},
			})
		},
		Output: func(data []byte, isStderr bool) error {
			return stream.Send(&kadranv1.CreateDatabaseResponse{
				Event: &kadranv1.CreateDatabaseResponse_Output{Output: &kadranv1.BuildOutput{
					Data: data, IsStderr: isStderr,
				}},
			})
		},
	})
	if err != nil {
		return s.completed(ctx, action, tgt, params, appError(err))
	}
	params["source_commit"] = db.SourceCommit
	params["data_volume"] = db.DataVolume
	params["memory_bytes"] = strconv.FormatUint(db.MemoryBytes, 10)
	params["cpu_millis"] = strconv.FormatUint(uint64(db.CPUMillis), 10)

	// Kayıt gönderimden ÖNCE: istemci kopmuş olsa da veritabanı kuruldu.
	if err := s.completed(ctx, action, tgt, params, nil); err != nil {
		return err
	}
	return stream.Send(&kadranv1.CreateDatabaseResponse{
		Event: &kadranv1.CreateDatabaseResponse_Created{Created: databaseToProto(db, true)},
	})
}

// RestoreDatabase, veritabanını bir yedeğe döndürür ve ilerleyişini akıtır.
func (s *Server) RestoreDatabase(
	req *kadranv1.RestoreDatabaseRequest,
	stream grpc.ServerStreamingServer[kadranv1.RestoreDatabaseResponse],
) error {
	const action = "db.restore"
	ctx, appID := stream.Context(), req.GetAppId()
	tgt, params := appTarget(appID), map[string]string{"backup": req.GetBackupName()}

	release, err := s.acquireApp(ctx, appID)
	if err != nil {
		return s.completed(ctx, action, tgt, params, err)
	}
	defer release()

	before, err := s.databases.Restore(ctx, appID, req.GetBackupName(), dbsetup.Progress{
		Step: func(text string) error {
			return stream.Send(&kadranv1.RestoreDatabaseResponse{
				Event: &kadranv1.RestoreDatabaseResponse_Step{Step: text},
			})
		},
		Output: func(data []byte, isStderr bool) error {
			return stream.Send(&kadranv1.RestoreDatabaseResponse{
				Event: &kadranv1.RestoreDatabaseResponse_Output{Output: &kadranv1.BuildOutput{
					Data: data, IsStderr: isStderr,
				}},
			})
		},
	})
	if err != nil {
		return s.completed(ctx, action, tgt, params, appError(err))
	}
	params["previous_backup"] = before.Name
	if err := s.completed(ctx, action, tgt, params, nil); err != nil {
		return err
	}
	previous, err := databaseBackupToProto(before)
	if err != nil {
		return appError(err)
	}
	return stream.Send(&kadranv1.RestoreDatabaseResponse{
		Event: &kadranv1.RestoreDatabaseResponse_Restored{Restored: &kadranv1.DatabaseRestored{Previous: previous}},
	})
}

// UpgradeDatabase, veritabanını bu sunucunun imajına geçirir ve ilerleyişini
// akıtır.
func (s *Server) UpgradeDatabase(
	req *kadranv1.UpgradeDatabaseRequest,
	stream grpc.ServerStreamingServer[kadranv1.UpgradeDatabaseResponse],
) error {
	const action = "db.upgrade"
	ctx, appID := stream.Context(), req.GetAppId()
	tgt, params := appTarget(appID), map[string]string{}

	release, err := s.acquireApp(ctx, appID)
	if err != nil {
		return s.completed(ctx, action, tgt, params, err)
	}
	defer release()

	db, err := s.databases.Upgrade(ctx, appID, dbsetup.Progress{
		Step: func(text string) error {
			return stream.Send(&kadranv1.UpgradeDatabaseResponse{
				Event: &kadranv1.UpgradeDatabaseResponse_Step{Step: text},
			})
		},
		Output: func(data []byte, isStderr bool) error {
			return stream.Send(&kadranv1.UpgradeDatabaseResponse{
				Event: &kadranv1.UpgradeDatabaseResponse_Output{Output: &kadranv1.BuildOutput{
					Data: data, IsStderr: isStderr,
				}},
			})
		},
	})
	if err != nil {
		return s.completed(ctx, action, tgt, params, appError(err))
	}
	params["source_commit"] = db.SourceCommit
	if err := s.completed(ctx, action, tgt, params, nil); err != nil {
		return err
	}
	return stream.Send(&kadranv1.UpgradeDatabaseResponse{
		Event: &kadranv1.UpgradeDatabaseResponse_Upgraded{Upgraded: databaseToProto(db, true)},
	})
}

// GetDatabase, veritabanının durumunu okur. Kilit almaz: süren bir kurulumun
// durumu da okunabilmeli.
func (s *Server) GetDatabase(
	ctx context.Context, req *kadranv1.GetDatabaseRequest,
) (*kadranv1.GetDatabaseResponse, error) {
	st, err := s.databases.Status(ctx, req.GetAppId())
	if err != nil {
		return nil, appError(err)
	}
	db := databaseToProto(st.Database, st.Running)
	if len(st.Backups) > 0 {
		if db.LastBackup, err = databaseBackupToProto(st.Backups[0]); err != nil {
			return nil, appError(err)
		}
	}
	return &kadranv1.GetDatabaseResponse{Database: db}, nil
}

// BackupDatabase, veritabanını hemen yedekler.
func (s *Server) BackupDatabase(
	ctx context.Context, req *kadranv1.BackupDatabaseRequest,
) (*kadranv1.BackupDatabaseResponse, error) {
	const action = "db.backup"
	appID := req.GetAppId()
	tgt, params := appTarget(appID), map[string]string{}

	taken, err := s.databases.Backup(ctx, appID)
	if err != nil {
		return nil, s.completed(ctx, action, tgt, params, appError(err))
	}
	if s.alarms != nil {
		s.alarms.Clear(ctx, dbsetup.BackupAlarmID(appID))
	}
	params["name"] = taken.Name
	params["size_bytes"] = strconv.FormatUint(taken.SizeBytes, 10)
	params["sha256"] = taken.SHA256
	if err := s.completed(ctx, action, tgt, params, nil); err != nil {
		return nil, err
	}
	backup, err := databaseBackupToProto(taken)
	if err != nil {
		return nil, appError(err)
	}
	return &kadranv1.BackupDatabaseResponse{Backup: backup}, nil
}

// ListDatabaseBackups, yedekleri listeler.
func (s *Server) ListDatabaseBackups(
	ctx context.Context, req *kadranv1.ListDatabaseBackupsRequest,
) (*kadranv1.ListDatabaseBackupsResponse, error) {
	list, err := s.databases.Backups(ctx, req.GetAppId())
	if err != nil {
		return nil, appError(err)
	}
	resp := &kadranv1.ListDatabaseBackupsResponse{}
	for _, b := range list {
		backup, err := databaseBackupToProto(b)
		if err != nil {
			return nil, appError(err)
		}
		resp.Backups = append(resp.Backups, backup)
	}
	return resp, nil
}

// DeleteDatabase, veritabanını kaldırır; veri diskte kalır.
func (s *Server) DeleteDatabase(
	ctx context.Context, req *kadranv1.DeleteDatabaseRequest,
) (*kadranv1.DeleteDatabaseResponse, error) {
	const action = "db.delete"
	appID := req.GetAppId()
	tgt := appTarget(appID)
	params := map[string]string{"skip_backup": strconv.FormatBool(req.GetSkipBackup())}

	release, err := s.acquireApp(ctx, appID)
	if err != nil {
		return nil, s.completed(ctx, action, tgt, params, err)
	}
	defer release()

	deleted, err := s.databases.Delete(ctx, appID, req.GetSkipBackup())
	if err != nil {
		return nil, s.completed(ctx, action, tgt, params, appError(err))
	}
	// Gözetmen artık bu veritabanına bakmıyor; açık alarmlarını başka kapatan yok.
	if s.alarms != nil {
		s.alarms.Clear(ctx, alarm.KindDatabaseDown+":"+appID)
		s.alarms.Clear(ctx, dbsetup.BackupAlarmID(appID))
	}
	params["data_volume_kept"] = deleted.DataVolume
	params["url_removed"] = strconv.FormatBool(deleted.URLRemoved)
	if err := s.completed(ctx, action, tgt, params, nil); err != nil {
		return nil, err
	}
	return &kadranv1.DeleteDatabaseResponse{
		AppId: appID, DataVolume: deleted.DataVolume, UrlRemoved: deleted.URLRemoved,
	}, nil
}

// databaseToProto, kaydı istemciye gösterilecek hâle çevirir. Secrets, mühürlü
// de olsa, bilerek dışarıda.
func databaseToProto(db store.AppDatabase, running bool) *kadranv1.Database {
	return &kadranv1.Database{
		AppId:        db.AppID,
		Status:       databaseStatuses[db.Status],
		Running:      running,
		MemoryBytes:  db.MemoryBytes,
		CpuMillis:    db.CPUMillis,
		SourceCommit: db.SourceCommit,
		DataVolume:   db.DataVolume,
		CreatedAt:    timestamppb.New(db.CreatedAt),
	}
}

func databaseBackupToProto(b store.DatabaseBackup) (*kadranv1.DatabaseBackup, error) {
	at, err := b.TakenAt()
	if err != nil {
		return nil, err
	}
	return &kadranv1.DatabaseBackup{
		Name: b.Name, SizeBytes: b.SizeBytes, Sha256: b.SHA256, TakenAt: timestamppb.New(at),
	}, nil
}

var databaseStatuses = map[store.DatabaseStatus]kadranv1.DatabaseStatus{
	store.DatabaseCreating: kadranv1.DatabaseStatus_DATABASE_STATUS_CREATING,
	store.DatabaseReady:    kadranv1.DatabaseStatus_DATABASE_STATUS_READY,
	store.DatabaseDeleting: kadranv1.DatabaseStatus_DATABASE_STATUS_DELETING,
}
