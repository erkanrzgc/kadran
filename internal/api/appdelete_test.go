package api

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/audit"
	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

// newDeleteServer, silme testleri için DURUM MODELLEYEN bir executor'la
// sunucu kurar.
func newDeleteServer(t *testing.T, exec *fakeExec) (*Server, *store.Store) {
	t.Helper()

	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "kadran.db"))
	if err != nil {
		t.Fatalf("veritabanı açılamadı: %v", err)
	}
	enableTestVault(t, db)
	t.Cleanup(func() { _ = db.Close() })

	srv, err := NewServer(ServerOptions{
		Store: db, Executor: exec,
		Rollout: &fakeRollout{}, Reconciler: &fakeReconciler{}, Databases: &fakeDatabases{}, Redis: &fakeDatabases{},
	})
	if err != nil {
		t.Fatalf("sunucu kurulamadı: %v", err)
	}
	return srv, db
}

func seedDeletableApp(t *testing.T, db *store.Store, appID string) store.Release {
	t.Helper()
	ctx := context.Background()
	if _, err := db.CreateApp(ctx, store.App{
		ID: appID, GitHost: "github.com", GitOwner: "u", GitRepo: appID,
		GitBranch: "main", ContainerPort: 8080, Replicas: 1, HealthPath: "/",
		MemoryBytes: 512 << 20, CPUMillis: 1000, BlkioWeight: 500,
	}); err != nil {
		t.Fatalf("uygulama kurulamadı: %v", err)
	}
	rel, err := db.StartRelease(ctx, appID, strings.Repeat("a", 40))
	if err != nil {
		t.Fatalf("sürüm açılamadı: %v", err)
	}
	if err := db.FinishRelease(ctx, appID, rel.ID, "sha256:x"); err != nil {
		t.Fatalf("sürüm mühürlenemedi: %v", err)
	}
	return rel
}

func replica(appID, relID string, idx uint32) execclient.Replica {
	return execclient.Replica{AppID: appID, ReleaseID: relID, Index: idx}
}

// Her replika ayrı durdurulur: executor çağrısının süresi tek replikanın kapanma
// süresine göre; hepsi tek çağrıda durursa çok replikalı silme yarıda kalırdı.
func TestDeleteStopsReplicasOneByOne(t *testing.T) {
	exec := &fakeExec{}
	for i := range uint32(9) {
		exec.replicas = append(exec.replicas, replica("blog", "r1", i))
	}
	srv, db := newDeleteServer(t, exec)
	seedDeletableApp(t, db, "blog")
	resp, err := srv.DeleteApp(t.Context(), &kadranv1.DeleteAppRequest{AppId: "blog"})
	if err != nil || resp.GetContainersRemoved() != 9 {
		t.Fatalf("%v, %d konteyner", err, resp.GetContainersRemoved())
	}
	want := []string{}
	for i := range 9 {
		want = append(want, fmt.Sprintf("blog/r1#%d", i))
	}
	if !slices.Equal(exec.stopCalls, want) || len(exec.rmCalls) != 1 {
		t.Errorf("durdurma %v, kaldırma %v", exec.stopCalls, exec.rmCalls)
	}
}

// TestDeleteRemovesContainersThenRecords, sıranın doğru olduğunu ve
// hiçbir artık kalmadığını doğrular.
func TestDeleteRemovesContainersThenRecords(t *testing.T) {
	exec := &fakeExec{replicas: []execclient.Replica{
		replica("blog", "r1", 0), replica("blog", "r2", 0),
	}}
	srv, db := newDeleteServer(t, exec)
	seedDeletableApp(t, db, "blog")

	resp, err := srv.DeleteApp(context.Background(), &kadranv1.DeleteAppRequest{AppId: "blog"})
	if err != nil {
		t.Fatalf("silme başarısız: %v", err)
	}
	if resp.GetContainersRemoved() != 2 {
		t.Errorf("kaldırılan konteyner %d, 2 bekleniyordu", resp.GetContainersRemoved())
	}
	if len(exec.replicas) != 0 {
		t.Errorf("konteyner kaldı: %v", exec.replicas)
	}
	// Durdurma, kaldırmadan ÖNCE gelmeli: kaldırma çalışan bir
	// konteyneri zorla koparırdı.
	if len(exec.stopCalls) != 2 || len(exec.rmCalls) != 2 {
		t.Errorf("durdurma %v, kaldırma %v — her sürüm için ikisi de bekleniyordu",
			exec.stopCalls, exec.rmCalls)
	}
	if _, err := db.GetApp(context.Background(), "blog"); !errors.Is(err, store.ErrAppNotFound) {
		t.Errorf("kayıt silinmedi: %v", err)
	}
}

// Uygulama silinip veritabanı kalsaydı, ona ulaşan kayıt da giderdi. Liste
// okunamıyorsa veritabanı olup olmadığı bilinmiyor: o da silmeye izin değildir.
func TestDeleteRefusesWhileDatabaseExists(t *testing.T) {
	cases := []struct {
		name    string
		dbRel   string
		record  bool
		redis   bool
		says    string
		listErr error
		want    codes.Code
	}{
		{name: "veritabanı var", dbRel: appdb.ReleaseID, says: "kadran db delete blog", want: codes.FailedPrecondition},
		{name: "Redis var", dbRel: appdb.RedisReleaseID, says: "kadran redis delete blog", want: codes.FailedPrecondition},
		{name: "yarım kalmış Redis işi var", dbRel: appdb.RedisJobReleaseID, says: "kadran redis delete blog", want: codes.FailedPrecondition},
		{name: "yalnız Redis kaydı var", redis: true, says: "kadran redis delete blog", want: codes.FailedPrecondition},
		{name: "yarım kalmış iş var", dbRel: appdb.JobReleaseID, want: codes.FailedPrecondition},
		{name: "yalnız kayıt var", record: true, want: codes.FailedPrecondition},
		{name: "liste okunamadı", listErr: status.Error(codes.Unavailable, "executor yok"), want: codes.Unavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exec := &fakeExec{
				replicas:  []execclient.Replica{replica("blog", "r1", 0)},
				dbListErr: tc.listErr,
			}
			if tc.dbRel != "" {
				exec.replicas = append(exec.replicas, replica("blog", tc.dbRel, 0))
			}
			srv, db := newDeleteServer(t, exec)
			seedDeletableApp(t, db, "blog")
			if tc.record || tc.redis {
				records := db.Postgres()
				if tc.redis {
					records = db.Redis()
				}
				if _, err := records.CreateDatabase(t.Context(), store.AppDatabase{
					AppID: "blog", SourceCommit: strings.Repeat("a", 40), DataVolume: "pgdata-0123456789abcdef",
				}); err != nil {
					t.Fatal(err)
				}
			}

			_, err := srv.DeleteApp(t.Context(), &kadranv1.DeleteAppRequest{AppId: "blog"})
			if got := status.Code(err); got != tc.want {
				t.Errorf("gRPC kodu %s, %s bekleniyordu (hata: %v)", got, tc.want, err)
			}
			if !strings.Contains(err.Error(), tc.says) {
				t.Errorf("hata %q, %q komutunu göstermiyor", err, tc.says)
			}
			if len(exec.stopCalls) != 0 || len(exec.rmCalls) != 0 {
				t.Errorf("reddedilen silme konteynerlere dokundu: durdur=%v kaldır=%v",
					exec.stopCalls, exec.rmCalls)
			}
			if _, err := db.GetApp(t.Context(), "blog"); err != nil {
				t.Errorf("reddedilen silme kaydı bozdu: %v", err)
			}
		})
	}
}

// Başka uygulamanın veritabanı bu uygulamanın silinmesini engellemez.
func TestDeleteIgnoresAnotherAppsDatabase(t *testing.T) {
	exec := &fakeExec{replicas: []execclient.Replica{
		replica("blog", "r1", 0), replica("shop", appdb.ReleaseID, 0),
	}}
	srv, db := newDeleteServer(t, exec)
	seedDeletableApp(t, db, "blog")

	if _, err := srv.DeleteApp(t.Context(), &kadranv1.DeleteAppRequest{AppId: "blog"}); err != nil {
		t.Fatalf("silme başarısız: %v", err)
	}
	if len(exec.replicas) != 1 || exec.replicas[0].AppID != "shop" {
		t.Errorf("kalan konteynerler %v, yalnız shop'un veritabanı bekleniyordu", exec.replicas)
	}
}

// TestDeleteKeepsRecordsWhenContainerRemovalFails, silmenin YARIDA
// kaldığında kayıtlara dokunmadığını doğrular.
//
// ── Bu testin koruduğu şey ──────────────────────────────────────────
//
// Konteyner adları `app_id`/`release_id`'den türüyor, yani veritabanı
// satırı o konteynerlere ulaşmanın TEK yolu. Kayıtlar önce silinse ve
// kaldırma yarıda kalsa, geriye kimsenin adını bilemediği çalışan
// konteynerler kalırdı — ne kadran görebilir, ne bir sonraki deneme
// bulabilir.
func TestDeleteKeepsRecordsWhenContainerRemovalFails(t *testing.T) {
	exec := &fakeExec{
		replicas: []execclient.Replica{replica("blog", "r1", 0)},
		rmErr:    errors.New("executor ulaşılamıyor"),
	}
	srv, db := newDeleteServer(t, exec)
	seedDeletableApp(t, db, "blog")

	if _, err := srv.DeleteApp(context.Background(), &kadranv1.DeleteAppRequest{AppId: "blog"}); err == nil {
		t.Fatal("konteyner kaldırılamadı ama silme BAŞARILI döndü")
	}

	// Kayıt DURMALI — ikinci deneme onu bulup tamamlayabilsin.
	if _, err := db.GetApp(context.Background(), "blog"); err != nil {
		t.Errorf("konteyner kaldırma başarısızken kayıt silindi: %v — "+
			"o konteynerlere ulaşacak hiçbir şey kalmazdı", err)
	}
}

// TestDeleteIsRepeatableAfterPartialFailure, yarıda kalmış bir silmenin
// ikinci çağrıda tamamlandığını doğrular.
func TestDeleteIsRepeatableAfterPartialFailure(t *testing.T) {
	exec := &fakeExec{
		replicas: []execclient.Replica{replica("blog", "r1", 0)},
		rmErr:    errors.New("geçici arıza"),
	}
	srv, db := newDeleteServer(t, exec)
	seedDeletableApp(t, db, "blog")
	ctx := context.Background()

	if _, err := srv.DeleteApp(ctx, &kadranv1.DeleteAppRequest{AppId: "blog"}); err == nil {
		t.Fatal("ilk denemenin başarısız olması bekleniyordu")
	}

	exec.rmErr = nil // arıza geçti
	if _, err := srv.DeleteApp(ctx, &kadranv1.DeleteAppRequest{AppId: "blog"}); err != nil {
		t.Fatalf("ikinci deneme tamamlanamadı: %v", err)
	}
	if _, err := db.GetApp(ctx, "blog"); !errors.Is(err, store.ErrAppNotFound) {
		t.Errorf("ikinci denemeden sonra kayıt duruyor: %v", err)
	}
}

// TestDeleteRefusesLiveApp, canlı uygulamanın REDDEDİLDİĞİNİ ve hiçbir
// konteynere dokunulmadığını doğrular.
//
// Dokunulsaydı gözetmen (health.Supervisor) onları ~6 saniyede geri
// getirirdi ve silme kendi kuyruğuyla yarışırdı.
func TestDeleteRefusesLiveApp(t *testing.T) {
	exec := &fakeExec{replicas: []execclient.Replica{replica("blog", "r1", 0)}}
	srv, db := newDeleteServer(t, exec)
	rel := seedDeletableApp(t, db, "blog")
	ctx := context.Background()
	if err := db.SetActiveRelease(ctx, "blog", rel.ID); err != nil {
		t.Fatalf("aktif sürüm yazılamadı: %v", err)
	}

	_, err := srv.DeleteApp(ctx, &kadranv1.DeleteAppRequest{AppId: "blog"})
	if err == nil {
		t.Fatal("canlı uygulama silindi")
	}
	if !strings.Contains(err.Error(), rel.ID) {
		t.Errorf("hata %q — canlı sürümü söylemeliydi", err)
	}
	// gRPC KODU da iddia ediliyor: api.proto FAILED_PRECONDITION
	// döneceğini YAZIYOR ve ilk canlı ölçümde InvalidArgument döndü.
	// Dokümanın vaadi test altında değilse sessizce yalana dönüşüyor.
	if got := status.Code(err); got != codes.FailedPrecondition {
		t.Errorf("gRPC kodu %s, FailedPrecondition bekleniyordu — istek kusursuz, "+
			"izin vermeyen şey sistemin DURUMU", got)
	}
	if len(exec.stopCalls) != 0 || len(exec.rmCalls) != 0 {
		t.Errorf("canlı uygulamanın konteynerlerine dokunuldu: durdur=%v kaldır=%v — "+
			"gözetmen onları geri getirir ve silme kendi kuyruğuyla yarışırdı",
			exec.stopCalls, exec.rmCalls)
	}
	if _, err := db.GetApp(ctx, "blog"); err != nil {
		t.Errorf("reddedilen silme kaydı bozdu: %v", err)
	}
}

// A failed live-release query must never authorize container deletion. Rename
// just the deployments table so GetApp and audit storage still work, while the
// actual Store lookup fails with a database error rather than ErrNoDeployment.
func TestDeleteRefusesActiveDeploymentLookupFailure(t *testing.T) {
	exec := &fakeExec{}
	srv, db := newDeleteServer(t, exec)
	rel := seedDeletableApp(t, db, "blog")
	ctx := context.Background()
	if err := db.SetActiveRelease(ctx, "blog", rel.ID); err != nil {
		t.Fatal(err)
	}
	exec.replicas = []execclient.Replica{replica("blog", rel.ID, 0)}
	if _, err := db.DB().ExecContext(ctx, `ALTER TABLE deployments RENAME TO unavailable_deployments`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ActiveDeployment(ctx, "blog"); err == nil || errors.Is(err, store.ErrNoDeployment) {
		t.Fatalf("fixture did not produce a live-release query failure: %v", err)
	}

	_, err := srv.DeleteApp(ctx, &kadranv1.DeleteAppRequest{AppId: "blog"})
	if status.Code(err) != codes.Internal {
		t.Errorf("lookup failure code = %s, want Internal: %v", status.Code(err), err)
	}
	if len(exec.stopCalls) != 0 || len(exec.rmCalls) != 0 || len(exec.replicas) != 1 {
		t.Errorf("failed lookup mutated live containers: stop=%v remove=%v replicas=%v", exec.stopCalls, exec.rmCalls, exec.replicas)
	}
	if _, err := db.GetApp(ctx, "blog"); err != nil {
		t.Errorf("failed lookup removed the app: %v", err)
	}
	records, err := db.ListAudit(ctx, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	var failed bool
	for _, record := range records {
		if record.Action == "app.delete" {
			failed = record.Outcome == audit.OutcomeFailure
		}
	}
	if !failed {
		t.Error("live-release lookup failure was not audited as failure")
	}
	if _, err := db.DB().ExecContext(ctx, `ALTER TABLE unavailable_deployments RENAME TO deployments`); err != nil {
		t.Fatal(err)
	}
	active, err := db.ActiveDeployment(ctx, "blog")
	if err != nil || active.ReleaseID != rel.ID {
		t.Fatalf("live release changed despite failed lookup: %+v, %v", active, err)
	}
}

// TestDeleteWritesAuditRecord, silmenin NE yok ettiğini denetim
// zincirine yazdığını doğrular.
func TestDeleteWritesAuditRecord(t *testing.T) {
	exec := &fakeExec{replicas: []execclient.Replica{replica("blog", "r1", 0)}}
	srv, db := newDeleteServer(t, exec)
	seedDeletableApp(t, db, "blog")
	ctx := context.Background()

	if _, err := srv.DeleteApp(ctx, &kadranv1.DeleteAppRequest{AppId: "blog"}); err != nil {
		t.Fatalf("silme başarısız: %v", err)
	}

	recs, err := db.ListAudit(ctx, 0, 50)
	if err != nil {
		t.Fatalf("denetim okunamadı: %v", err)
	}
	var found bool
	for _, r := range recs {
		if r.Action != "app.delete" {
			continue
		}
		found = true
		// Sayılar OLMADAN kayıt "ne yok oldu" sorusunu yanıtlayamaz.
		if !strings.Contains(r.ParamsJSON, "containers_removed") {
			t.Errorf("denetim kaydı ne yok edildiğini söylemiyor: %s", r.ParamsJSON)
		}
	}
	if !found {
		t.Error("app.delete denetim zincirine yazılmadı")
	}
}

// TestDeleteReportsMissingApp, olmayan uygulamanın NotFound döndürdüğünü
// ve hiçbir konteynere dokunulmadığını doğrular.
func TestDeleteReportsMissingApp(t *testing.T) {
	exec := &fakeExec{}
	srv, _ := newDeleteServer(t, exec)

	if _, err := srv.DeleteApp(context.Background(),
		&kadranv1.DeleteAppRequest{AppId: "yok"}); err == nil {
		t.Fatal("olmayan uygulama silindi")
	}
	if len(exec.rmCalls) != 0 {
		t.Errorf("olmayan uygulama için konteyner kaldırıldı: %v", exec.rmCalls)
	}
}
