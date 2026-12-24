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

// GetDatabase, veritabanının durumunu okur. Kilit almaz: süren bir kurulumun
// durumu da okunabilmeli.
func (s *Server) GetDatabase(
	ctx context.Context, req *kadranv1.GetDatabaseRequest,
) (*kadranv1.GetDatabaseResponse, error) {
	st, err := s.databases.Status(ctx, req.GetAppId())
	if err != nil {
		return nil, appError(err)
	}
	return &kadranv1.GetDatabaseResponse{Database: databaseToProto(st.Database, st.Running)}, nil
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
	// Gözetmen artık bu veritabanına bakmıyor; açık alarmı başka kapatan yok.
	if s.alarms != nil {
		s.alarms.Clear(ctx, alarm.KindDatabaseDown+":"+appID)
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

var databaseStatuses = map[store.DatabaseStatus]kadranv1.DatabaseStatus{
	store.DatabaseCreating: kadranv1.DatabaseStatus_DATABASE_STATUS_CREATING,
	store.DatabaseReady:    kadranv1.DatabaseStatus_DATABASE_STATUS_READY,
	store.DatabaseDeleting: kadranv1.DatabaseStatus_DATABASE_STATUS_DELETING,
}
