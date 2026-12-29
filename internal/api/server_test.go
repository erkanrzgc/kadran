package api

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/audit"
	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/version"
	"google.golang.org/protobuf/proto"
)

func newTestServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()

	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "kadran.db"))
	if err != nil {
		t.Fatalf("veritabanı açılamadı: %v", err)
	}
	enableTestVault(t, db)
	t.Cleanup(func() { _ = db.Close() })

	// grpc.NewClient tembeldir: bağlantı ilk RPC'de kurulur, bu yüzden
	// var olmayan bir sokete "bağlanmak" hata vermez. Executor'a
	// dokunmayan testler için yeterli.
	exec, err := execclient.Dial(filepath.Join(t.TempDir(), "yok.sock"))
	if err != nil {
		t.Fatalf("executor istemcisi oluşturulamadı: %v", err)
	}
	t.Cleanup(func() { _ = exec.Close() })

	srv, err := NewServer(ServerOptions{
		Store: db, Executor: exec,
		Rollout: &fakeRollout{}, Reconciler: &fakeReconciler{}, Databases: &fakeDatabases{}, Redis: &fakeDatabases{},
	})
	if err != nil {
		t.Fatalf("sunucu oluşturulamadı: %v", err)
	}
	return srv, db
}

func TestNewServerRequiresStore(t *testing.T) {
	exec, err := execclient.Dial(filepath.Join(t.TempDir(), "yok.sock"))
	if err != nil {
		t.Fatalf("istemci oluşturulamadı: %v", err)
	}
	defer func() { _ = exec.Close() }()

	if _, err := NewServer(ServerOptions{Executor: exec, Rollout: &fakeRollout{}}); err == nil {
		t.Fatal("veritabanı olmadan sunucu oluşturuldu")
	}
}

func TestNewServerRequiresExecutor(t *testing.T) {
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "kadran.db"))
	if err != nil {
		t.Fatalf("veritabanı açılamadı: %v", err)
	}
	enableTestVault(t, db)
	defer func() { _ = db.Close() }()

	if _, err := NewServer(ServerOptions{Store: db, Rollout: &fakeRollout{}}); err == nil {
		t.Fatal("executor olmadan sunucu oluşturuldu")
	}
}

func TestNewServerRequiresDatabases(t *testing.T) {
	_, db := newTestServer(t)
	_, err := NewServer(ServerOptions{
		Store: db, Executor: &fakeExec{}, Rollout: &fakeRollout{}, Reconciler: &fakeReconciler{},
	})
	if err == nil || !strings.Contains(err.Error(), "database manager") {
		t.Fatalf("hata %v; veritabanı yöneticisi olmadan sunucu kurulmamalı", err)
	}
}

func TestPingReportsVersionAndProtocol(t *testing.T) {
	srv, _ := newTestServer(t)

	resp, err := srv.Ping(context.Background(), &kadranv1.PingRequest{})
	if err != nil {
		t.Fatalf("ping başarısız: %v", err)
	}

	if resp.GetDaemonVersion() != version.Version {
		t.Errorf("sürüm = %q, beklenen %q", resp.GetDaemonVersion(), version.Version)
	}
	if resp.GetProtocolVersion() != version.Protocol {
		t.Errorf("protokol = %d, beklenen %d", resp.GetProtocolVersion(), version.Protocol)
	}
	if resp.GetServerTime() == nil {
		t.Error("sunucu zamanı boş")
	}
	if resp.GetCompatibilityWarning() != "" {
		t.Errorf("beklenmedik uyumluluk uyarısı: %q", resp.GetCompatibilityWarning())
	}
}

func TestPingWarnsOnVersionMismatch(t *testing.T) {
	srv, _ := newTestServer(t)

	resp, err := srv.Ping(context.Background(), &kadranv1.PingRequest{
		ClientVersion: "v0.0.1-eski",
	})
	if err != nil {
		t.Fatalf("ping başarısız: %v", err)
	}

	warning := resp.GetCompatibilityWarning()
	if warning == "" {
		t.Fatal("sürüm uyumsuzluğunda uyarı verilmedi")
	}
	if !strings.Contains(warning, "v0.0.1-eski") {
		t.Errorf("uyarı istemci sürümünü içermiyor: %q", warning)
	}
}

// TestPingDoesNotRejectVersionMismatch, sürüm farkının bağlantıyı
// KESMEDİĞİNİ doğrular.
//
// Protokol sürümü aynı olduğu sürece iletişim geçerlidir. Yama sürümü
// farklı diye bağlantıyı reddetmek, operatörü tam da güncelleme yapmak
// istediği anda panelden kilitler.
func TestPingDoesNotRejectVersionMismatch(t *testing.T) {
	srv, _ := newTestServer(t)

	if _, err := srv.Ping(context.Background(), &kadranv1.PingRequest{
		ClientVersion: "v99.0.0",
	}); err != nil {
		t.Fatalf("sürüm farkı bağlantıyı kesti: %v", err)
	}
}

func TestGetSystemInfoReportsUnreachableExecutor(t *testing.T) {
	srv, _ := newTestServer(t)

	// Executor yok; yanıt hata DÖNDÜRMEMELİ, durumu bildirmeli.
	resp, err := srv.GetSystemInfo(context.Background(), &kadranv1.GetSystemInfoRequest{})
	if err != nil {
		t.Fatalf("executor erişilemezken hata döndü: %v", err)
	}
	if resp.GetExecutorReachable() {
		t.Error("var olmayan executor erişilebilir bildirildi")
	}
	if resp.GetNotify() == nil {
		t.Error("executor yokken bildirim durumu eksik")
	}
	if resp.GetSecurity() == nil {
		t.Error("executor yokken güvenlik durumu eksik")
	}
	if resp.GetDaemonVersion() != version.Version {
		t.Errorf("sürüm = %q", resp.GetDaemonVersion())
	}
	if resp.GetRunningAsUser() == "" {
		t.Error("çalışılan kullanıcı bildirilmedi")
	}
}

func TestGetSystemInfoSecurity(t *testing.T) {
	_, db := newTestServer(t)
	path := filepath.Join(t.TempDir(), "guard")
	srv, err := NewServer(ServerOptions{
		Store: db, Executor: &fakeExec{}, SecurityStatusPath: path, ClosedPortsPath: path + ".closed",
		Rollout: &fakeRollout{}, Reconciler: &fakeReconciler{}, Databases: &fakeDatabases{}, Redis: &fakeDatabases{},
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	srv.now = func() time.Time { return now }
	read := func() *kadranv1.SecurityStatus {
		t.Helper()
		resp, err := srv.GetSystemInfo(t.Context(), &kadranv1.GetSystemInfoRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return resp.GetSecurity()
	}
	if got := read(); got.GetReport() != kadranv1.SecurityReport_SECURITY_REPORT_MISSING {
		t.Fatalf("dosya yok: %v", got)
	}
	record := "v1 1700000000 ssh=1610 fail2ban=broken banned=0 bans=- updates=21 security=18 reboot=1 lists=1699990000 ports=tcp/22,udp/443 more=0"
	if err := os.WriteFile(path, fmt.Appendf(nil, "%-1023s\n", record), 0600); err != nil {
		t.Fatal(err)
	}
	want := &kadranv1.SecurityStatus{
		Report: kadranv1.SecurityReport_SECURITY_REPORT_FRESH, CheckedUnix: 1700000000,
		RejectedLogins: new(int32(1610)), Fail2Ban: kadranv1.Fail2BanState_FAIL2BAN_STATE_BROKEN, Banned: new(int32(0)),
		Updates: new(int32(21)), SecurityUpdates: new(int32(18)), RebootRequired: true, ListsUnix: new(int64(1699990000)),
		PortsKnown: true, Ports: []*kadranv1.ListeningPort{{Protocol: "tcp", Number: 22}, {Protocol: "udp", Number: 443}},
	}
	// Kapatılan portlar ayrı dosyadan gelir; o yokken alan da yok.
	if got := read(); got.ClosedCheckedUnix != nil {
		t.Errorf("kayıt yokken okundu: %v", got)
	}
	if err := os.WriteFile(path+".closed", []byte("v1 1699999990 blocked=tcp/3306\n"), 0600); err != nil {
		t.Fatal(err)
	}
	want.ClosedCheckedUnix, want.ClosedPorts = new(int64(1699999990)), []*kadranv1.ListeningPort{{Protocol: "tcp", Number: 3306}}
	// bans okunamadı: sıfır değil, yok.
	if got := read(); !proto.Equal(got, want) || got.Bans != nil {
		t.Fatalf("durum = %v\nbeklenen %v", got, want)
	}
	now = now.Add(time.Hour)
	if got := read(); !proto.Equal(got, &kadranv1.SecurityStatus{Report: kadranv1.SecurityReport_SECURITY_REPORT_STALE}) {
		t.Fatalf("eski kayıt ölçüm taşıyor: %v", got)
	}
}

func TestGetSystemInfoNotify(t *testing.T) {
	_, db := newTestServer(t)
	path := filepath.Join(t.TempDir(), "status")
	fe := &fakeExec{}
	srv, err := NewServer(ServerOptions{
		Store: db, Executor: fe, NotifyStatusPath: path,
		Rollout: &fakeRollout{}, Reconciler: &fakeReconciler{}, Databases: &fakeDatabases{}, Redis: &fakeDatabases{},
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	srv.now = func() time.Time { return now }
	read := func() *kadranv1.NotifyStatus {
		t.Helper()
		resp, err := srv.GetSystemInfo(t.Context(), &kadranv1.GetSystemInfoRequest{})
		if err != nil || resp.GetExecutorReachable() != (fe.hostInfo != nil) {
			t.Fatalf("yanıt = %v, hata = %v", resp, err)
		}
		return resp.GetNotify()
	}
	if got := read(); got.GetReport() != kadranv1.NotifyReport_NOTIFY_REPORT_MISSING {
		t.Fatalf("dosya yok: %v", got)
	}
	data := fmt.Sprintf("%-511s\n", "v1 1700000000 gmail:auth:42")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	for _, host := range []*kadranv1.HostInfo{nil, {}} {
		fe.hostInfo = host
		got := read()
		if got.GetReport() != kadranv1.NotifyReport_NOTIFY_REPORT_FRESH || got.GetCheckedUnix() != now.Unix() ||
			len(got.GetChannels()) != 1 || got.Channels[0].GetName() != "gmail" ||
			got.Channels[0].GetState() != kadranv1.NotifyState_NOTIFY_STATE_AUTH || got.Channels[0].GetLastSentUnix() != 42 {
			t.Fatalf("kanal durumu: %v", got)
		}
	}
	now = now.Add(6 * time.Minute)
	if got := read(); got.GetReport() != kadranv1.NotifyReport_NOTIFY_REPORT_STALE || len(got.GetChannels()) != 0 {
		t.Fatalf("eski durum: %v", got)
	}
}

func TestListAuditRecordsReturnsChain(t *testing.T) {
	srv, db := newTestServer(t)
	ctx := context.Background()

	for range 3 {
		if _, err := db.AppendAudit(ctx, audit.Record{
			Actor:   audit.SystemActor("test"),
			Action:  "daemon.start",
			Outcome: audit.OutcomeSuccess,
			Source:  audit.SourceDaemon,
		}); err != nil {
			t.Fatalf("kayıt eklenemedi: %v", err)
		}
	}

	resp, err := srv.ListAuditRecords(ctx, &kadranv1.ListAuditRecordsRequest{})
	if err != nil {
		t.Fatalf("kayıtlar okunamadı: %v", err)
	}
	if len(resp.GetRecords()) != 3 {
		t.Errorf("kayıt sayısı = %d, beklenen 3", len(resp.GetRecords()))
	}
	if resp.GetLatestSeq() != 3 {
		t.Errorf("son sıra = %d, beklenen 3", resp.GetLatestSeq())
	}
}

func TestListAuditRecordsRespectsAfterSeq(t *testing.T) {
	srv, db := newTestServer(t)
	ctx := context.Background()

	for range 5 {
		if _, err := db.AppendAudit(ctx, audit.Record{
			Actor:   audit.SystemActor("test"),
			Action:  "x",
			Outcome: audit.OutcomeSuccess,
			Source:  audit.SourceDaemon,
		}); err != nil {
			t.Fatalf("kayıt eklenemedi: %v", err)
		}
	}

	resp, err := srv.ListAuditRecords(ctx, &kadranv1.ListAuditRecordsRequest{AfterSeq: 3})
	if err != nil {
		t.Fatalf("kayıtlar okunamadı: %v", err)
	}
	if len(resp.GetRecords()) != 2 {
		t.Fatalf("kayıt sayısı = %d, beklenen 2", len(resp.GetRecords()))
	}
	if resp.GetRecords()[0].GetSeq() != 4 {
		t.Errorf("ilk sıra = %d, beklenen 4", resp.GetRecords()[0].GetSeq())
	}
}

// TestVerifyAuditChainSeparatesTwoChains, iki zincirin BAĞIMSIZ
// raporlandığını doğrular.
//
// Daemon zinciri geçerli, executor'a ulaşılamıyor: sonuç "daemon geçerli,
// executor okunamadı" olmalı. İkisini tek bir boolean'da birleştirmek,
// kadrand'nin kendi zincirini doğrulayıp executor'ınkini atlamasını
// gizlerdi — oysa modelin tamamı ikisinin ayrı olmasına dayanıyor.
func TestVerifyAuditChainSeparatesTwoChains(t *testing.T) {
	srv, db := newTestServer(t)
	ctx := context.Background()

	if _, err := db.AppendAudit(ctx, audit.Record{
		Actor:   audit.SystemActor("test"),
		Action:  "daemon.start",
		Outcome: audit.OutcomeSuccess,
		Source:  audit.SourceDaemon,
	}); err != nil {
		t.Fatalf("kayıt eklenemedi: %v", err)
	}

	resp, err := srv.VerifyAuditChain(ctx, &kadranv1.VerifyAuditChainRequest{})
	if err != nil {
		t.Fatalf("doğrulama başarısız: %v", err)
	}

	if got := resp.GetDaemonStatus(); got != kadranv1.ChainStatus_CHAIN_STATUS_VALID {
		t.Errorf("daemon durumu = %v, beklenen VALID: %s", got, resp.GetDetail())
	}
	if resp.GetRecordsChecked() != 1 {
		t.Errorf("doğrulanan kayıt = %d, beklenen 1", resp.GetRecordsChecked())
	}

	// Executor yok → ayrı alanda raporlanmalı, daemon sonucunu bozmamalı.
	//
	// Ve UNREACHABLE olmalı, INVALID DEĞİL: erişilemeyen bir executor
	// kurcalama kanıtı değildir. İkisini karıştırmak, executor'ın kapalı
	// olduğu her an sahte bir güvenlik alarmı üretirdi.
	if got := resp.GetExecutorStatus(); got != kadranv1.ChainStatus_CHAIN_STATUS_UNREACHABLE {
		t.Errorf("erişilemeyen executor durumu = %v, beklenen UNREACHABLE", got)
	}
	if resp.GetExecutorDetail() == "" {
		t.Error("executor durumu açıklanmadı")
	}
}

func TestVerifyAuditChainOnEmptyDatabase(t *testing.T) {
	srv, _ := newTestServer(t)

	resp, err := srv.VerifyAuditChain(context.Background(), &kadranv1.VerifyAuditChainRequest{})
	if err != nil {
		t.Fatalf("doğrulama başarısız: %v", err)
	}
	if got := resp.GetDaemonStatus(); got != kadranv1.ChainStatus_CHAIN_STATUS_VALID {
		t.Errorf("boş zincir durumu = %v, beklenen VALID", got)
	}
	if resp.GetRecordsChecked() != 0 {
		t.Errorf("doğrulanan kayıt = %d, beklenen 0", resp.GetRecordsChecked())
	}
}

// fakeRollout, dağıtımın trafik yarısını taklit eder.
//
// Sınanan şey "Run çağrıldı mı" değil, HANGİ sürümle çağrıldığı: yanlış
// sürümü canlıya alan bir dağıtım, testlerde "çağrıldı" diye yeşil
// geçerdi.
type fakeRollout struct {
	calls []string
	err   error

	// rollbackCalls, geri alma çağrılarını AYRI tutar.
	//
	// `calls` ile birleştirilseydi, dağıtım yerine geri alma çağıran (ya
	// da tersini yapan) bir sunucu hatası testlerde görünmezdi.
	rollbackCalls []string
	rollbackErr   error
	recreated     bool

	// activations, verilirse aktif sürüm GERÇEKTEN yazılır.
	//
	// ── Neden sahte bunu yapmak zorunda? ──────────────────────────────
	//
	// Gerçek Rollout, kapıdan sonra SetActiveRelease çağırıyor; dağıtım
	// geçmişi oradan doğuyor. Sahte bunu atlarsa hiçbir dağıtım geçmişe
	// girmez ve geçmişe dayanan her şey — geri almanın hedefi, ardışık
	// geri almalar — API katmanında SINANAMAZ hâle gelir. Yani bu, sahteyi
	// gerçeğe yaklaştırmak değil, sahtenin YALAN SÖYLEMESİNİ engellemek.
	activations *store.Store
}

func (f *fakeRollout) Run(_ context.Context, app store.App, rel store.Release) error {
	f.calls = append(f.calls, app.ID+"/"+rel.ID)
	if f.err != nil {
		return f.err
	}
	return f.activate(app.ID, rel.ID)
}

func (f *fakeRollout) Rollback(
	_ context.Context, app store.App, rel store.Release,
) (bool, error) {
	f.rollbackCalls = append(f.rollbackCalls, app.ID+"/"+rel.ID)
	if f.rollbackErr != nil {
		return f.recreated, f.rollbackErr
	}
	return f.recreated, f.activate(app.ID, rel.ID)
}

func (f *fakeRollout) activate(appID, releaseID string) error {
	if f.activations == nil {
		return nil
	}
	return f.activations.SetActiveRelease(context.Background(), appID, releaseID)
}
