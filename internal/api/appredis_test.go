package api

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/audit"
	"github.com/erkanrzgc/kadran/internal/dbsetup"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

// Redis çağrıları yalnız Redis'in yöneticisine gider: karışsalardı `redis
// delete` uygulamanın Postgres'ini silerdi.
func TestRedisCallsNeverReachPostgres(t *testing.T) {
	srv, postgres, db := newDatabaseServer(t)
	postgres.err = errors.New("Postgres çağrıldı")
	postgres.during = func() { t.Error("Postgres'e dokunuldu") }
	redis, alarms := &fakeDatabases{}, &clearedAlarms{}
	srv.redis.Databases, srv.alarms = redis, alarms

	stream := &fakeStream[kadranv1.CreateRedisResponse]{ctx: t.Context()}
	if err := srv.CreateRedis(&kadranv1.CreateRedisRequest{AppId: "blog", MemoryBytes: 256 << 20, CpuMillis: 700}, stream); err != nil {
		t.Fatal(err)
	}
	if redis.limits != (dbsetup.Limits{MemoryBytes: 256 << 20, CPUMillis: 700}) {
		t.Errorf("kotalar %+v", redis.limits)
	}
	if len(stream.sent) != 3 || stream.sent[0].GetStep() == "" || !stream.sent[1].GetOutput().GetIsStderr() ||
		stream.sent[2].GetCreated().GetAppId() != "blog" {
		t.Errorf("akış %v", stream.sent)
	}
	rec := lastAudit(t, db)
	if rec.Action != "redis.create" || rec.Outcome != audit.OutcomeSuccess || strings.Contains(rec.ParamsJSON, sealedSecret) {
		t.Errorf("denetim %+v", rec)
	}

	got, err := srv.GetRedis(t.Context(), &kadranv1.GetRedisRequest{AppId: "blog"})
	if err != nil || got.GetRedis().GetAppId() != "blog" || !got.GetRedis().GetRunning() {
		t.Errorf("durum %v (hata: %v)", got, err)
	}

	taken, err := srv.BackupRedis(t.Context(), &kadranv1.BackupRedisRequest{AppId: "blog"})
	if err != nil || taken.GetBackup().GetName() != testBackup.Name {
		t.Errorf("yedek %v (hata: %v)", taken, err)
	}
	if rec := lastAudit(t, db); rec.Action != "redis.backup" || rec.Outcome != audit.OutcomeSuccess {
		t.Errorf("denetim %+v", rec)
	}
	if !slices.Equal(alarms.ids, []string{"redis_backup:blog"}) {
		t.Errorf("yedek %v alarmlarını kapattı", alarms.ids)
	}
	alarms.ids = nil
	list, err := srv.ListRedisBackups(t.Context(), &kadranv1.ListRedisBackupsRequest{AppId: "blog"})
	if err != nil || len(list.GetBackups()) != 1 {
		t.Errorf("liste %v (hata: %v)", list, err)
	}

	deleted, err := srv.DeleteRedis(t.Context(), &kadranv1.DeleteRedisRequest{AppId: "blog", SkipBackup: true})
	if err != nil || deleted.GetAppId() != "blog" || deleted.GetDataVolume() == "" || !redis.skip {
		t.Errorf("silme %v (hata: %v)", deleted, err)
	}
	if rec := lastAudit(t, db); rec.Action != "redis.delete" || rec.Outcome != audit.OutcomeSuccess {
		t.Errorf("denetim %+v", rec)
	}
	if !slices.Equal(alarms.ids, []string{"redis_down:blog", "redis_backup:blog"}) {
		t.Errorf("kapanan alarmlar %v", alarms.ids)
	}
}

func TestRedisErrors(t *testing.T) {
	srv, _, db := newDatabaseServer(t)
	srv.redis.Databases = &fakeDatabases{err: store.ErrNoDatabase}
	if _, err := srv.GetRedis(t.Context(), &kadranv1.GetRedisRequest{AppId: "blog"}); status.Code(err) != codes.NotFound {
		t.Errorf("durum hatası %v", err)
	}
	stream := &fakeStream[kadranv1.CreateRedisResponse]{ctx: t.Context()}
	if err := srv.CreateRedis(&kadranv1.CreateRedisRequest{AppId: "blog"}, stream); err == nil ||
		(len(stream.sent) > 0 && stream.sent[len(stream.sent)-1].GetCreated() != nil) {
		t.Errorf("başarısız kurulum başarı gönderdi: %v", stream.sent)
	}
	if rec := lastAudit(t, db); rec.Action != "redis.create" || rec.Outcome != audit.OutcomeFailure {
		t.Errorf("denetim %+v", rec)
	}
	if _, err := srv.DeleteRedis(t.Context(), &kadranv1.DeleteRedisRequest{AppId: "blog"}); err == nil {
		t.Error("başarısız silme başarı döndürdü")
	}
	if rec := lastAudit(t, db); rec.Action != "redis.delete" || rec.Outcome != audit.OutcomeFailure {
		t.Errorf("denetim %+v", rec)
	}
}

func TestFailedRedisBackupKeepsItsAlarm(t *testing.T) {
	srv, _, db := newDatabaseServer(t)
	alarms := &clearedAlarms{}
	srv.redis.Databases, srv.alarms = &fakeDatabases{err: errors.New("yarım kaldı")}, alarms
	if _, err := srv.BackupRedis(t.Context(), &kadranv1.BackupRedisRequest{AppId: "blog"}); err == nil || len(alarms.ids) != 0 {
		t.Errorf("hata %v, kapanan %v", err, alarms.ids)
	}
	if rec := lastAudit(t, db); rec.Action != "redis.backup" || rec.Outcome != audit.OutcomeFailure {
		t.Errorf("denetim %+v", rec)
	}
	if _, err := srv.ListRedisBackups(t.Context(), &kadranv1.ListRedisBackupsRequest{AppId: "blog"}); err == nil {
		t.Error("okunamayan liste boş göründü")
	}
}

func TestNewServerKeepsTheTwoManagersApart(t *testing.T) {
	_, db := newDeleteServer(t, &fakeExec{})
	postgres, redis := &fakeDatabases{}, &fakeDatabases{}
	opts := ServerOptions{
		Store: db, Executor: &fakeExec{}, Rollout: &fakeRollout{}, Reconciler: &fakeReconciler{},
		Databases: postgres, Redis: redis,
	}
	srv, err := NewServer(opts)
	if err != nil {
		t.Fatal(err)
	}
	if srv.databases.Databases != postgres || srv.redis.Databases != redis {
		t.Error("yöneticiler karıştı")
	}
	opts.Redis = nil
	if _, err := NewServer(opts); err == nil {
		t.Error("Redis yöneticisi olmadan kuruldu")
	}
}

func TestRestoreAndUpgradeRedis(t *testing.T) {
	srv, postgres, db := newDatabaseServer(t)
	postgres.during = func() { t.Error("Redis isteği Postgres'e gitti") }
	srv.redis.Databases = &fakeDatabases{oldVolume: "redisdata-0123456789abcdef"}

	restore := &fakeStream[kadranv1.RestoreRedisResponse]{ctx: t.Context()}
	err := srv.RestoreRedis(&kadranv1.RestoreRedisRequest{AppId: "blog", BackupName: "20260101T000000Z"}, restore)
	if err != nil || len(restore.sent) != 2 || restore.sent[0].GetStep() != "Restoring 20260101T000000Z" {
		t.Fatalf("geri yükleme %v (hata: %v)", restore.sent, err)
	}
	if got := restore.sent[1].GetRestored(); got.GetPrevious().GetName() != testBackup.Name || got.GetOldDataVolume() != "redisdata-0123456789abcdef" {
		t.Errorf("sonuç %v", got)
	}
	if rec := lastAudit(t, db); rec.Action != "redis.restore" || rec.Outcome != audit.OutcomeSuccess ||
		!strings.Contains(rec.ParamsJSON, "redisdata-0123456789abcdef") {
		t.Errorf("denetim %+v", rec)
	}
	upgrade := &fakeStream[kadranv1.UpgradeRedisResponse]{ctx: t.Context()}
	err = srv.UpgradeRedis(&kadranv1.UpgradeRedisRequest{AppId: "blog"}, upgrade)
	if err != nil || len(upgrade.sent) != 2 || upgrade.sent[1].GetUpgraded().GetSourceCommit() != "yeni" {
		t.Errorf("yükseltme %v (hata: %v)", upgrade.sent, err)
	}
	if rec := lastAudit(t, db); rec.Action != "redis.upgrade" || rec.Outcome != audit.OutcomeSuccess {
		t.Errorf("denetim %+v", rec)
	}
}
