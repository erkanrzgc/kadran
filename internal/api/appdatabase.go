package api

import (
	"context"
	"errors"
	"strconv"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"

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
	Restore(ctx context.Context, appID, backup string, p dbsetup.Progress) (dbsetup.Restored, error)
	Upgrade(ctx context.Context, appID string, p dbsetup.Progress) (store.AppDatabase, error)
}

// databaseService, bir uygulama servisinin yöneticisi ve API'de ona özgü adlar.
type databaseService struct {
	Databases
	// action, denetim kayıtlarının başı: "<action>.create".
	action string
	// Silinince iki alarm da, yedek alınınca yalnız backupAlarm kapanır.
	downAlarm, backupAlarm string
}

// createDatabase, kurulumu yürütür ve sonucunu denetim zincirine yazar. Kayıt
// çağıranın göndereceği yanıttan ÖNCE: istemci kopmuş olsa da servis kuruldu.
func (s *Server) createDatabase(
	ctx context.Context, svc databaseService, appID string, limits dbsetup.Limits, p dbsetup.Progress,
) (*kadranv1.Database, error) {
	action, tgt, params := svc.action+".create", appTarget(appID), map[string]string{}
	release, err := s.acquireApp(ctx, appID)
	if err != nil {
		return nil, s.completed(ctx, action, tgt, params, err)
	}
	defer release()

	if reservedPreview.MatchString(appID) {
		app, err := s.store.GetApp(ctx, appID)
		if err != nil {
			return nil, appError(err)
		}
		if app.PreviewOf != "" {
			return nil, s.denied(ctx, action, tgt, params, errors.New("cannot attach a database to a preview"))
		}
	}
	db, err := svc.Create(ctx, appID, limits, p)
	if err != nil {
		return nil, s.completed(ctx, action, tgt, params, appError(err))
	}
	params["source_commit"] = db.SourceCommit
	params["data_volume"] = db.DataVolume
	params["memory_bytes"] = strconv.FormatUint(db.MemoryBytes, 10)
	params["cpu_millis"] = strconv.FormatUint(uint64(db.CPUMillis), 10)
	if err := s.completed(ctx, action, tgt, params, nil); err != nil {
		return nil, err
	}
	return databaseToProto(db, true), nil
}

// CreateDatabase, uygulamaya bir Postgres kurar ve ilerleyişini akıtır.
func (s *Server) CreateDatabase(
	req *kadranv1.CreateDatabaseRequest,
	stream grpc.ServerStreamingServer[kadranv1.CreateDatabaseResponse],
) error {
	created, err := s.createDatabase(stream.Context(), s.databases, req.GetAppId(), dbsetup.Limits{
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
		return err
	}
	return stream.Send(&kadranv1.CreateDatabaseResponse{
		Event: &kadranv1.CreateDatabaseResponse_Created{Created: created},
	})
}

// restoreDatabase, servisi bir yedeğe döndürür ve sonucunu denetim zincirine
// yazar.
func (s *Server) restoreDatabase(
	ctx context.Context, svc databaseService, appID, backup string, p dbsetup.Progress,
) (*kadranv1.DatabaseRestored, error) {
	action, tgt, params := svc.action+".restore", appTarget(appID), map[string]string{"backup": backup}
	release, err := s.acquireApp(ctx, appID)
	if err != nil {
		return nil, s.completed(ctx, action, tgt, params, err)
	}
	defer release()

	restored, err := svc.Restore(ctx, appID, backup, p)
	if err != nil {
		return nil, s.completed(ctx, action, tgt, params, appError(err))
	}
	params["previous_backup"] = restored.Previous.Name
	if restored.OldVolume != "" {
		params["old_data_volume"] = restored.OldVolume
	}
	if err := s.completed(ctx, action, tgt, params, nil); err != nil {
		return nil, err
	}
	previous, err := databaseBackupToProto(restored.Previous)
	if err != nil {
		return nil, appError(err)
	}
	return &kadranv1.DatabaseRestored{Previous: previous, OldDataVolume: restored.OldVolume}, nil
}

// RestoreDatabase, veritabanını bir yedeğe döndürür ve ilerleyişini akıtır.
func (s *Server) RestoreDatabase(
	req *kadranv1.RestoreDatabaseRequest,
	stream grpc.ServerStreamingServer[kadranv1.RestoreDatabaseResponse],
) error {
	restored, err := s.restoreDatabase(stream.Context(), s.databases, req.GetAppId(), req.GetBackupName(), dbsetup.Progress{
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
		return err
	}
	return stream.Send(&kadranv1.RestoreDatabaseResponse{
		Event: &kadranv1.RestoreDatabaseResponse_Restored{Restored: restored},
	})
}

// upgradeDatabase, servisi bu sunucunun imajına geçirir.
func (s *Server) upgradeDatabase(
	ctx context.Context, svc databaseService, appID string, p dbsetup.Progress,
) (*kadranv1.Database, error) {
	action, tgt, params := svc.action+".upgrade", appTarget(appID), map[string]string{}
	release, err := s.acquireApp(ctx, appID)
	if err != nil {
		return nil, s.completed(ctx, action, tgt, params, err)
	}
	defer release()

	db, err := svc.Upgrade(ctx, appID, p)
	if err != nil {
		return nil, s.completed(ctx, action, tgt, params, appError(err))
	}
	params["source_commit"] = db.SourceCommit
	if err := s.completed(ctx, action, tgt, params, nil); err != nil {
		return nil, err
	}
	return databaseToProto(db, true), nil
}

// UpgradeDatabase, veritabanını bu sunucunun imajına geçirir ve ilerleyişini
// akıtır.
func (s *Server) UpgradeDatabase(
	req *kadranv1.UpgradeDatabaseRequest,
	stream grpc.ServerStreamingServer[kadranv1.UpgradeDatabaseResponse],
) error {
	upgraded, err := s.upgradeDatabase(stream.Context(), s.databases, req.GetAppId(), dbsetup.Progress{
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
		return err
	}
	return stream.Send(&kadranv1.UpgradeDatabaseResponse{
		Event: &kadranv1.UpgradeDatabaseResponse_Upgraded{Upgraded: upgraded},
	})
}

// databaseStatus, servisin durumunu okur. Kilit almaz: süren bir kurulumun
// durumu da okunabilmeli.
func (s *Server) databaseStatus(ctx context.Context, svc databaseService, appID string) (*kadranv1.Database, error) {
	st, err := svc.Status(ctx, appID)
	if err != nil {
		return nil, appError(err)
	}
	db := databaseToProto(st.Database, st.Running)
	if len(st.Backups) > 0 {
		if db.LastBackup, err = databaseBackupToProto(st.Backups[0]); err != nil {
			return nil, appError(err)
		}
	}
	return db, nil
}

// GetDatabase, uygulamanın Postgres'inin durumunu okur.
func (s *Server) GetDatabase(
	ctx context.Context, req *kadranv1.GetDatabaseRequest,
) (*kadranv1.GetDatabaseResponse, error) {
	db, err := s.databaseStatus(ctx, s.databases, req.GetAppId())
	if err != nil {
		return nil, err
	}
	return &kadranv1.GetDatabaseResponse{Database: db}, nil
}

// backupDatabase, servisi hemen yedekler.
func (s *Server) backupDatabase(
	ctx context.Context, svc databaseService, appID string,
) (*kadranv1.DatabaseBackup, error) {
	action, tgt, params := svc.action+".backup", appTarget(appID), map[string]string{}
	taken, err := svc.Backup(ctx, appID)
	if err != nil {
		return nil, s.completed(ctx, action, tgt, params, appError(err))
	}
	if s.alarms != nil {
		s.alarms.Clear(ctx, svc.backupAlarm+":"+appID)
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
	return backup, nil
}

// BackupDatabase, uygulamanın Postgres'ini hemen yedekler.
func (s *Server) BackupDatabase(
	ctx context.Context, req *kadranv1.BackupDatabaseRequest,
) (*kadranv1.BackupDatabaseResponse, error) {
	backup, err := s.backupDatabase(ctx, s.databases, req.GetAppId())
	if err != nil {
		return nil, err
	}
	return &kadranv1.BackupDatabaseResponse{Backup: backup}, nil
}

// databaseBackups, servisin yedeklerini listeler.
func databaseBackups(ctx context.Context, svc databaseService, appID string) ([]*kadranv1.DatabaseBackup, error) {
	list, err := svc.Backups(ctx, appID)
	if err != nil {
		return nil, appError(err)
	}
	backups := make([]*kadranv1.DatabaseBackup, 0, len(list))
	for _, b := range list {
		backup, err := databaseBackupToProto(b)
		if err != nil {
			return nil, appError(err)
		}
		backups = append(backups, backup)
	}
	return backups, nil
}

// ListDatabaseBackups, Postgres yedeklerini listeler.
func (s *Server) ListDatabaseBackups(
	ctx context.Context, req *kadranv1.ListDatabaseBackupsRequest,
) (*kadranv1.ListDatabaseBackupsResponse, error) {
	backups, err := databaseBackups(ctx, s.databases, req.GetAppId())
	if err != nil {
		return nil, err
	}
	return &kadranv1.ListDatabaseBackupsResponse{Backups: backups}, nil
}

// deleteDatabase, uygulamanın sırasını alıp servisi kaldırır.
func (s *Server) deleteDatabase(
	ctx context.Context, svc databaseService, appID string, skipBackup bool,
) (dbsetup.Deleted, error) {
	release, err := s.acquireApp(ctx, appID)
	if err != nil {
		return dbsetup.Deleted{}, s.completed(ctx, svc.action+".delete", appTarget(appID),
			map[string]string{"skip_backup": strconv.FormatBool(skipBackup)}, err)
	}
	defer release()
	return s.removeDatabase(ctx, svc, appID, skipBackup)
}

// removeDatabase, servisi kaldırır; veri diskte kalır. Çağıran uygulamanın
// sırasını tutmalı.
func (s *Server) removeDatabase(
	ctx context.Context, svc databaseService, appID string, skipBackup bool,
) (dbsetup.Deleted, error) {
	action, tgt := svc.action+".delete", appTarget(appID)
	params := map[string]string{"skip_backup": strconv.FormatBool(skipBackup)}

	deleted, err := svc.Delete(ctx, appID, skipBackup)
	if err != nil {
		return dbsetup.Deleted{}, s.completed(ctx, action, tgt, params, appError(err))
	}
	// Gözetmen artık bu servise bakmıyor; açık alarmlarını başka kapatan yok.
	if s.alarms != nil {
		for _, kind := range []string{svc.downAlarm, svc.backupAlarm} {
			s.alarms.Clear(ctx, kind+":"+appID)
		}
	}
	params["data_volume_kept"] = deleted.DataVolume
	params["url_removed"] = strconv.FormatBool(deleted.URLRemoved)
	return deleted, s.completed(ctx, action, tgt, params, nil)
}

// DeleteDatabase, uygulamanın Postgres'ini kaldırır.
func (s *Server) DeleteDatabase(
	ctx context.Context, req *kadranv1.DeleteDatabaseRequest,
) (*kadranv1.DeleteDatabaseResponse, error) {
	deleted, err := s.deleteDatabase(ctx, s.databases, req.GetAppId(), req.GetSkipBackup())
	if err != nil {
		return nil, err
	}
	return &kadranv1.DeleteDatabaseResponse{
		AppId: req.GetAppId(), DataVolume: deleted.DataVolume, UrlRemoved: deleted.URLRemoved,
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
