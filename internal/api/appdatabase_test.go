package api

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/audit"
	"github.com/erkanrzgc/kadran/internal/connproto"
	"github.com/erkanrzgc/kadran/internal/dbsetup"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

const sealedSecret = "muhurlu-parola"

// fakeDatabases, veritabanı akışının sahtesi; akışın kendisi dbsetup'ta
// sınanıyor.
type fakeDatabases struct {
	// oldVolume, geri yüklemenin bildirdiği eski disk.
	oldVolume string
	err       error
	limits    dbsetup.Limits
	skip      bool
	// during, işlem sürerken çağrılır.
	during func()
}

func (f *fakeDatabases) record(appID string) store.AppDatabase {
	return store.AppDatabase{
		AppID: appID, Status: store.DatabaseReady, SourceCommit: strings.Repeat("c", 40),
		DataVolume: "pgdata-0123456789abcdef", MemoryBytes: 256 << 20, CPUMillis: 500,
		Secrets: map[string]string{store.DatabaseURLKey: sealedSecret}, CreatedAt: time.Unix(1000, 0),
	}
}

func (f *fakeDatabases) Create(_ context.Context, appID string, l dbsetup.Limits, p dbsetup.Progress) (store.AppDatabase, error) {
	f.limits = l
	if f.during != nil {
		f.during()
	}
	if f.err != nil {
		return store.AppDatabase{}, f.err
	}
	return f.record(appID), errors.Join(p.Step("Building"), p.Output([]byte("katman"), true))
}

func (f *fakeDatabases) Status(_ context.Context, appID string) (dbsetup.Status, error) {
	return dbsetup.Status{Database: f.record(appID), Running: true, Backups: []store.DatabaseBackup{testBackup}}, f.err
}

func (f *fakeDatabases) Delete(_ context.Context, _ string, skip bool) (dbsetup.Deleted, error) {
	f.skip = skip
	if f.during != nil {
		f.during()
	}
	return dbsetup.Deleted{DataVolume: "pgdata-0123456789abcdef", URLRemoved: true}, f.err
}

func (f *fakeDatabases) Backup(context.Context, string) (store.DatabaseBackup, error) {
	if f.during != nil {
		f.during()
	}
	return testBackup, f.err
}

func (f *fakeDatabases) Backups(context.Context, string) ([]store.DatabaseBackup, error) {
	return []store.DatabaseBackup{testBackup}, f.err
}

func (f *fakeDatabases) Restore(_ context.Context, _, backup string, p dbsetup.Progress) (dbsetup.Restored, error) {
	if f.during != nil {
		f.during()
	}
	_ = p.Step("Restoring " + backup)
	return dbsetup.Restored{Previous: testBackup, OldVolume: f.oldVolume}, f.err
}

func (f *fakeDatabases) Upgrade(_ context.Context, appID string, p dbsetup.Progress) (store.AppDatabase, error) {
	if f.during != nil {
		f.during()
	}
	_ = p.Step("Restarting")
	return store.AppDatabase{AppID: appID, Status: store.DatabaseReady, SourceCommit: "yeni"}, f.err
}

// fakeStream, herhangi bir sunucu akışının sahtesidir.
type fakeStream[T any] struct {
	grpc.ServerStream
	ctx  context.Context
	sent []*T
}

func (f *fakeStream[T]) Context() context.Context { return f.ctx }
func (f *fakeStream[T]) Send(m *T) error          { f.sent = append(f.sent, m); return nil }

func TestRestoreAndUpgradeDatabase(t *testing.T) {
	srv, fake, db := newDatabaseServer(t)
	restore := func() ([]*kadranv1.RestoreDatabaseResponse, error) {
		stream := &fakeStream[kadranv1.RestoreDatabaseResponse]{ctx: t.Context()}
		err := srv.RestoreDatabase(&kadranv1.RestoreDatabaseRequest{AppId: "blog", BackupName: "20260101T000000Z"}, stream)
		return stream.sent, err
	}
	upgrade := func() ([]*kadranv1.UpgradeDatabaseResponse, error) {
		stream := &fakeStream[kadranv1.UpgradeDatabaseResponse]{ctx: t.Context()}
		err := srv.UpgradeDatabase(&kadranv1.UpgradeDatabaseRequest{AppId: "blog"}, stream)
		return stream.sent, err
	}
	calls := 0
	fake.during = func() {
		calls++
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		if release, err := srv.acquireApp(ctx, "blog"); err == nil {
			release()
			t.Error("işlem sürerken uygulama kilidi boştaydı")
		}
	}

	sent, err := restore()
	if err != nil || len(sent) != 2 || sent[0].GetStep() != "Restoring 20260101T000000Z" ||
		sent[1].GetRestored().GetPrevious().GetName() != testBackup.Name {
		t.Errorf("geri yükleme %v (hata: %v)", sent, err)
	}
	if rec := lastAudit(t, db); rec.Action != "db.restore" || rec.Outcome != audit.OutcomeSuccess ||
		!strings.Contains(rec.ParamsJSON, "20260101T000000Z") || !strings.Contains(rec.ParamsJSON, testBackup.Name) {
		t.Errorf("denetim %+v", rec)
	}
	up, err := upgrade()
	if err != nil || len(up) != 2 || up[1].GetUpgraded().GetSourceCommit() != "yeni" {
		t.Errorf("yükseltme %v (hata: %v)", up, err)
	}
	if rec := lastAudit(t, db); rec.Action != "db.upgrade" || rec.Outcome != audit.OutcomeSuccess {
		t.Errorf("denetim %+v", rec)
	}

	fake.err = errors.New("yarım kaldı")
	if sent, err := restore(); err == nil || len(sent) != 1 || lastAudit(t, db).Outcome != audit.OutcomeFailure {
		t.Errorf("başarısız geri yükleme %v (hata: %v)", sent, err)
	}
	if up, err := upgrade(); err == nil || len(up) != 1 || lastAudit(t, db).Outcome != audit.OutcomeFailure {
		t.Errorf("başarısız yükseltme %v (hata: %v)", up, err)
	}
	if calls != 4 {
		t.Errorf("%d işlem görüldü", calls)
	}
}

var testBackup = store.DatabaseBackup{Name: "20261225T223000Z", SizeBytes: 77, SHA256: strings.Repeat("a", 64)}

type fakeDBStream struct {
	grpc.ServerStream
	ctx  context.Context
	sent []*kadranv1.CreateDatabaseResponse
}

func (f *fakeDBStream) Context() context.Context { return f.ctx }

func (f *fakeDBStream) Send(m *kadranv1.CreateDatabaseResponse) error {
	f.sent = append(f.sent, m)
	return nil
}

func newDatabaseServer(t *testing.T) (*Server, *fakeDatabases, *store.Store) {
	t.Helper()
	srv, db := newDeleteServer(t, &fakeExec{})
	fake := &fakeDatabases{}
	srv.databases.Databases = fake
	return srv, fake, db
}

func lastAudit(t *testing.T, db *store.Store) audit.Record {
	t.Helper()
	recs, err := db.ListAudit(t.Context(), 0, 100)
	if err != nil || len(recs) == 0 {
		t.Fatalf("denetim kaydı okunamadı: %v", err)
	}
	return recs[len(recs)-1]
}

func TestCreateDatabaseStreamsAndRecords(t *testing.T) {
	srv, fake, db := newDatabaseServer(t)
	stream := &fakeDBStream{ctx: t.Context()}
	if err := srv.CreateDatabase(&kadranv1.CreateDatabaseRequest{
		AppId: "blog", MemoryBytes: 512 << 20, CpuMillis: 700,
	}, stream); err != nil {
		t.Fatal(err)
	}
	if fake.limits != (dbsetup.Limits{MemoryBytes: 512 << 20, CPUMillis: 700}) {
		t.Errorf("kotalar %+v", fake.limits)
	}
	if len(stream.sent) != 3 || stream.sent[0].GetStep() != "Building" ||
		string(stream.sent[1].GetOutput().GetData()) != "katman" || !stream.sent[1].GetOutput().GetIsStderr() {
		t.Fatalf("akış %v", stream.sent)
	}
	got := stream.sent[2].GetCreated()
	if got.GetAppId() != "blog" || got.GetStatus() != kadranv1.DatabaseStatus_DATABASE_STATUS_READY ||
		!got.GetRunning() || got.GetDataVolume() != "pgdata-0123456789abcdef" {
		t.Errorf("son mesaj %v", got)
	}
	rec := lastAudit(t, db)
	if rec.Action != "db.create" || rec.Outcome != audit.OutcomeSuccess || rec.Target != "app/blog" {
		t.Errorf("denetim %+v", rec)
	}
	for _, m := range stream.sent {
		if strings.Contains(m.String()+rec.ParamsJSON, sealedSecret) {
			t.Error("mühürlü parola istemciye ya da denetime gitti")
		}
	}
}

func TestCreateDatabaseErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want codes.Code
	}{
		{"uygulama yok", store.ErrAppNotFound, codes.NotFound},
		{"zaten var", store.ErrDatabaseExists, codes.AlreadyExists},
		{"adres alınmış", store.ErrDatabaseURLTaken, codes.FailedPrecondition},
		{"ret", status.Error(codes.FailedPrecondition, "x"), codes.FailedPrecondition},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, fake, db := newDatabaseServer(t)
			fake.err = tc.err
			stream := &fakeDBStream{ctx: t.Context()}
			err := srv.CreateDatabase(&kadranv1.CreateDatabaseRequest{AppId: "blog"}, stream)
			if status.Code(err) != tc.want || lastAudit(t, db).Outcome != audit.OutcomeFailure {
				t.Errorf("hata %v, denetim %s", err, lastAudit(t, db).Outcome)
			}
			for _, m := range stream.sent {
				if m.GetCreated() != nil {
					t.Error("başarısız kurulum `created` gönderdi")
				}
			}
		})
	}
}

func TestGetAndDeleteDatabase(t *testing.T) {
	srv, fake, db := newDatabaseServer(t)
	got, err := srv.GetDatabase(t.Context(), &kadranv1.GetDatabaseRequest{AppId: "blog"})
	if err != nil || !got.GetDatabase().GetRunning() || got.GetDatabase().GetMemoryBytes() != 256<<20 {
		t.Errorf("durum %v (hata: %v)", got, err)
	}
	del, err := srv.DeleteDatabase(t.Context(), &kadranv1.DeleteDatabaseRequest{AppId: "blog", SkipBackup: true})
	if err != nil || !fake.skip || !del.GetUrlRemoved() || del.GetDataVolume() != "pgdata-0123456789abcdef" {
		t.Errorf("silme %v (hata: %v)", del, err)
	}
	if rec := lastAudit(t, db); rec.Action != "db.delete" || !strings.Contains(rec.ParamsJSON, "pgdata-0123456789abcdef") {
		t.Errorf("denetim %+v", rec)
	}

	fake.err = store.ErrNoDatabase
	if _, err := srv.GetDatabase(t.Context(), &kadranv1.GetDatabaseRequest{AppId: "blog"}); status.Code(err) != codes.NotFound {
		t.Errorf("durum hatası %v, NotFound bekleniyordu", err)
	}
	if _, err := srv.DeleteDatabase(t.Context(), &kadranv1.DeleteDatabaseRequest{AppId: "blog"}); status.Code(err) != codes.NotFound || fake.skip {
		t.Errorf("silme hatası %v (skip=%v)", err, fake.skip)
	}
}

// Dağıtım, budama ya da ikinci bir kurulum araya girememeli.
func TestDatabaseChangesHoldTheAppLock(t *testing.T) {
	srv, fake, _ := newDatabaseServer(t)
	calls := 0
	fake.during = func() {
		calls++
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		if release, err := srv.acquireApp(ctx, "blog"); err == nil {
			release()
			t.Error("işlem sürerken uygulama kilidi boştaydı")
		}
	}
	stream := &fakeDBStream{ctx: t.Context()}
	if err := srv.CreateDatabase(&kadranv1.CreateDatabaseRequest{AppId: "blog"}, stream); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.DeleteDatabase(t.Context(), &kadranv1.DeleteDatabaseRequest{AppId: "blog"}); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("%d işlem görüldü, 2 bekleniyordu", calls)
	}
}

// Uzun süren bir yedek dağıtımı bekletmez.
func TestBackupDatabase(t *testing.T) {
	srv, fake, db := newDatabaseServer(t)
	alarms := &clearedAlarms{}
	srv.alarms = alarms
	fake.during = func() {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		release, err := srv.acquireApp(ctx, "blog")
		if err != nil {
			t.Fatal("yedek uygulama kilidini tutuyor")
		}
		release()
	}
	got, err := srv.BackupDatabase(t.Context(), &kadranv1.BackupDatabaseRequest{AppId: "blog"})
	want := time.Date(2026, 12, 25, 22, 30, 0, 0, time.UTC)
	if b := got.GetBackup(); err != nil || b.GetName() != testBackup.Name || b.GetSizeBytes() != 77 || !b.GetTakenAt().AsTime().Equal(want) {
		t.Errorf("yedek %v (hata: %v)", got, err)
	}
	if rec := lastAudit(t, db); rec.Action != "db.backup" || rec.Outcome != audit.OutcomeSuccess || !strings.Contains(rec.ParamsJSON, testBackup.Name) {
		t.Errorf("denetim %+v", rec)
	}
	if !slices.Equal(alarms.ids, []string{"database_backup:blog"}) {
		t.Errorf("kapanan alarmlar %v", alarms.ids)
	}
	st, err := srv.GetDatabase(t.Context(), &kadranv1.GetDatabaseRequest{AppId: "blog"})
	if err != nil || st.GetDatabase().GetLastBackup().GetName() != testBackup.Name {
		t.Errorf("durumda son yedek %v (hata: %v)", st.GetDatabase().GetLastBackup(), err)
	}
	list, err := srv.ListDatabaseBackups(t.Context(), &kadranv1.ListDatabaseBackupsRequest{AppId: "blog"})
	if err != nil || len(list.GetBackups()) != 1 || list.GetBackups()[0].GetSha256() != testBackup.SHA256 {
		t.Errorf("liste %v (hata: %v)", list, err)
	}

	fake.err = errors.New("yarım kaldı")
	if _, err := srv.BackupDatabase(t.Context(), &kadranv1.BackupDatabaseRequest{AppId: "blog"}); err == nil || len(alarms.ids) != 1 {
		t.Errorf("başarısız yedek: hata %v, kapanan %v", err, alarms.ids)
	}
	if rec := lastAudit(t, db); rec.Outcome != audit.OutcomeFailure {
		t.Errorf("denetim %+v", rec)
	}
}

func TestDeployKeyCannotTouchDatabases(t *testing.T) {
	id := connproto.Identity{Origin: "ssh", Role: connproto.RoleDeploy, Apps: []string{"blog"}, Fingerprint: "SHA256:x"}
	for _, m := range []string{
		kadranv1.KadranService_CreateDatabase_FullMethodName,
		kadranv1.KadranService_GetDatabase_FullMethodName,
		kadranv1.KadranService_DeleteDatabase_FullMethodName,
		kadranv1.KadranService_BackupDatabase_FullMethodName,
		kadranv1.KadranService_ListDatabaseBackups_FullMethodName,
		kadranv1.KadranService_RestoreDatabase_FullMethodName,
		kadranv1.KadranService_UpgradeDatabase_FullMethodName,
		kadranv1.KadranService_CreateRedis_FullMethodName,
		kadranv1.KadranService_GetRedis_FullMethodName,
		kadranv1.KadranService_DeleteRedis_FullMethodName,
		kadranv1.KadranService_BackupRedis_FullMethodName,
		kadranv1.KadranService_ListRedisBackups_FullMethodName,
		kadranv1.KadranService_RestoreRedis_FullMethodName,
		kadranv1.KadranService_UpgradeRedis_FullMethodName,
	} {
		if ran, err := birimCagri(id, m, nil); ran || status.Code(err) != codes.PermissionDenied {
			t.Errorf("%s: çalıştı=%v hata=%v", m, ran, err)
		}
	}
}

// kadrand yeniden başladıysa gözetmen eski alarmı bilmiyor; silme kapatmalı.
func TestDeleteDatabaseClosesItsAlarm(t *testing.T) {
	srv, fake, _ := newDatabaseServer(t)
	alarms := &clearedAlarms{}
	srv.alarms = alarms
	req := &kadranv1.DeleteDatabaseRequest{AppId: "blog"}
	fake.err = errors.New("yürütücü yok")
	if _, err := srv.DeleteDatabase(t.Context(), req); err == nil || len(alarms.ids) != 0 {
		t.Errorf("başarısız silme: hata %v, kapanan %v", err, alarms.ids)
	}
	fake.err = nil
	if _, err := srv.DeleteDatabase(t.Context(), req); err != nil || !slices.Equal(alarms.ids, []string{"database_down:blog", "database_backup:blog"}) {
		t.Errorf("silme: hata %v, kapanan %v", err, alarms.ids)
	}
}

type clearedAlarms struct {
	Alarms
	ids []string
}

func (a *clearedAlarms) Clear(_ context.Context, id string) { a.ids = append(a.ids, id) }

// Aynı commit aynı imaj etiketi demek: uygulamanın imajı veritabanınınkinin
// yerine geçerdi.
func TestDeployRefusesTheDatabaseCommit(t *testing.T) {
	fe := &fakeExec{}
	srv, db := newDeployServer(t, fe)
	mustCreateApp(t, srv, testSpec())
	if _, err := db.Postgres().CreateDatabase(t.Context(), store.AppDatabase{
		AppID: "blog", SourceCommit: apiSHA, DataVolume: "pgdata-0123456789abcdef",
		MemoryBytes: 256 << 20, CPUMillis: 500, Secrets: map[string]string{"X": "y"},
	}); err != nil {
		t.Fatal(err)
	}
	err := srv.Deploy(&kadranv1.DeployRequest{AppId: "blog", CommitSha: apiSHA}, newDeployStream(t.Context()))
	if status.Code(err) != codes.FailedPrecondition || fe.buildCalls != 0 {
		t.Errorf("hata %v, %d derleme; ret bekleniyordu", err, fe.buildCalls)
	}
	other := strings.Repeat("e", 40)
	_ = srv.Deploy(&kadranv1.DeployRequest{AppId: "blog", CommitSha: other}, newDeployStream(t.Context()))
	if fe.buildCalls != 1 {
		t.Error("başka commit de reddedildi")
	}
}
