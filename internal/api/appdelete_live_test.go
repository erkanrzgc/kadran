package api

import (
	"bytes"
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/alarm"
	"github.com/erkanrzgc/kadran/internal/appdb"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/totp"
)

// ── Canlı uygulamayı silme (K-181) ────────────────────────────────────

// siraliVekil, rota kaldırılırken depoda canlı görünenleri ve konteynerleri yazar.
type siraliVekil struct {
	fakeReconciler
	db    *store.Store
	exec  *fakeExec
	appID string
	canli []string
	kalan int
}

func (v *siraliVekil) TakeOffline(ctx context.Context, appID string, closeRelease func(context.Context) error) error {
	v.appID, v.kalan, v.canli = appID, len(v.exec.replicas), nil
	deps, err := v.db.ActiveDeployments(ctx)
	if err != nil {
		return err
	}
	for _, d := range deps {
		v.canli = append(v.canli, d.AppID)
	}
	return v.fakeReconciler.TakeOffline(ctx, appID, closeRelease)
}

// canliKur, "blog" ve "komsu" adlı iki canlı uygulaması olan TOTP düzeneği.
func canliKur(t *testing.T, policy kadranv1.SessionPolicy) (*totpDuzenek, *fakeExec, *siraliVekil) {
	t.Helper()
	d := totpKur(t)
	exec := &fakeExec{}
	vekil := &siraliVekil{db: d.db, exec: exec}
	d.srv.exec, d.srv.reconciler = exec, vekil
	for _, app := range []string{"blog", "komsu"} {
		rel := seedDeletableApp(t, d.db, app)
		if _, err := d.db.DB().ExecContext(t.Context(), `UPDATE apps SET domain = ? WHERE id = ?`, app+".example.com", app); err != nil {
			t.Fatal(err)
		}
		if err := d.db.SetActiveRelease(t.Context(), app, rel.ID); err != nil {
			t.Fatal(err)
		}
		exec.replicas = append(exec.replicas, replica(app, rel.ID, 0))
	}
	if policy != kadranv1.SessionPolicy_SESSION_POLICY_UNSPECIFIED {
		d.etkinlestir()
		if policy == kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS {
			d.sec(policy)
		}
	}
	return d, exec, vekil
}

func (d *totpDuzenek) canliSil(ctx context.Context) error {
	_, err := d.istemci(yonetici).DeleteApp(ctx, &kadranv1.DeleteAppRequest{AppId: "blog", Live: true})
	return err
}

func dokunulmadi(t *testing.T, d *totpDuzenek, exec *fakeExec, vekil *siraliVekil) {
	t.Helper()
	if _, err := d.db.ActiveDeployment(t.Context(), "blog"); err != nil {
		t.Errorf("uygulama artık canlı değil: %v", err)
	}
	if len(exec.stopCalls)+len(exec.rmCalls) != 0 || vekil.calls != 0 {
		t.Errorf("durdur %v, kaldır %v, vekil %d kez", exec.stopCalls, exec.rmCalls, vekil.calls)
	}
}

func TestDeleteLiveAppNeedsCodeOnEverySignInLength(t *testing.T) {
	for _, policy := range []kadranv1.SessionPolicy{
		kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS, kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS,
	} {
		t.Run(policy.String(), func(t *testing.T) {
			d, exec, vekil := canliKur(t, policy)
			durumMesaj(t, d.canliSil(oturumla(d.jeton)), codes.Unauthenticated, msgNeedsFreshCode)
			durumMesaj(t, d.canliSil(d.kodla(totp.CodeMetadataKey, "000000")), codes.PermissionDenied, "")
			dokunulmadi(t, d, exec, vekil)

			kod := d.yeniKod()
			if err := d.canliSil(d.kodla(totp.CodeMetadataKey, kod)); err != nil {
				t.Fatalf("doğru kodla silinmedi: %v", err)
			}
			// Rota kaldırılırken kayıt hâlâ canlı diyor ve konteynerler duruyor.
			if vekil.appID != "blog" || len(vekil.canli) != 2 || vekil.kalan != 2 {
				t.Errorf("rota kalkarken: uygulama %q, canlı %v, konteyner %d", vekil.appID, vekil.canli, vekil.kalan)
			}
			if len(exec.replicas) != 1 || exec.replicas[0].AppID != "komsu" {
				t.Errorf("kalan konteynerler: %v", exec.replicas)
			}
			if _, err := d.db.GetApp(t.Context(), "blog"); !errors.Is(err, store.ErrAppNotFound) {
				t.Errorf("kayıt duruyor: %v", err)
			}
			if _, err := d.db.ActiveDeployment(t.Context(), "komsu"); err != nil {
				t.Errorf("komşu artık canlı değil: %v", err)
			}
			if !slices.Contains(d.alarm.cleared, alarm.KindHealExhausted+":blog") {
				t.Errorf("silinen uygulamanın alarmı açık kaldı: %v", d.alarm.cleared)
			}
		})
	}
}

func TestDeleteLiveAppAcceptsRecoveryCodeOnce(t *testing.T) {
	d, _, _ := canliKur(t, kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS)
	kurtarma := d.kodla(totp.RecoveryMetadataKey, d.kodlar[0])
	if err := d.canliSil(kurtarma); err != nil {
		t.Fatal(err)
	}
	_, err := d.istemci(yonetici).DeleteApp(kurtarma, &kadranv1.DeleteAppRequest{AppId: "komsu", Live: true})
	durumMesaj(t, err, codes.PermissionDenied, "")
	if _, err := d.db.ActiveDeployment(t.Context(), "komsu"); err != nil {
		t.Errorf("aynı kurtarma kodu ikinci uygulamayı kapattı: %v", err)
	}
}

func TestDeleteLiveAppRefusedWithoutTOTP(t *testing.T) {
	d, exec, vekil := canliKur(t, kadranv1.SessionPolicy_SESSION_POLICY_UNSPECIFIED)
	durumMesaj(t, d.canliSil(t.Context()), codes.FailedPrecondition, msgLiveNeedsTOTP)
	dokunulmadi(t, d, exec, vekil)
}

// Kodu gerektirmeyen retler kodu ve kurtarma kodunu harcamaz.
func TestDeleteRefusalsKeepTheCode(t *testing.T) {
	d, exec, vekil := canliKur(t, kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS)
	c := d.istemci(yonetici)
	kurtarma := d.kodla(totp.RecoveryMetadataKey, d.kodlar[0])

	_, err := c.DeleteApp(kurtarma, &kadranv1.DeleteAppRequest{AppId: "yok"})
	durumMesaj(t, err, codes.NotFound, "")
	_, err = c.DeleteApp(kurtarma, &kadranv1.DeleteAppRequest{AppId: "blog"})
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "kadran app delete -live blog") {
		t.Errorf("-live yokken: %v", err)
	}
	uygulamalar := exec.replicas
	exec.replicas = append(slices.Clone(uygulamalar), replica("blog", appdb.ReleaseID, 0))
	if err := d.canliSil(kurtarma); status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "kadran db delete blog") {
		t.Errorf("veritabanı varken: %v", err)
	}
	dokunulmadi(t, d, exec, vekil)

	exec.replicas = uygulamalar
	if err := d.canliSil(kurtarma); err != nil {
		t.Fatalf("kurtarma kodu retlerde harcanmış: %v", err)
	}
}

// 7 günlük oturumda canlı OLMAYAN uygulama da kod ister (K-177), 8 saatlikte
// istemez.
func TestDeleteIdleAppKeepsTheSignInRules(t *testing.T) {
	for policy, want := range map[kadranv1.SessionPolicy]codes.Code{
		kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS: codes.OK,
		kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS:  codes.Unauthenticated,
	} {
		d, exec, _ := canliKur(t, policy)
		if err := d.db.ClearActiveRelease(t.Context(), "blog"); err != nil {
			t.Fatal(err)
		}
		_, err := d.istemci(yonetici).DeleteApp(oturumla(d.jeton), &kadranv1.DeleteAppRequest{AppId: "blog"})
		if status.Code(err) != want {
			t.Errorf("%s: %v", policy, err)
		}
		if want != codes.OK && len(exec.stopCalls) != 0 {
			t.Errorf("%s: kodsuz konteyner durduruldu", policy)
		}
	}
}

// Rota kalkmadıysa site duruyordur: hiçbir şey silinmez, uygulama canlı kalır ve
// yineleme yine kod ister.
func TestDeleteKeepsTheAppLiveUntilTheRouteIsGone(t *testing.T) {
	d, exec, vekil := canliKur(t, kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS)
	vekil.err = errors.New("caddy: connection refused")
	durumMesaj(t, d.canliSil(d.kodla(totp.CodeMetadataKey, d.yeniKod())), codes.Internal, "")
	vekil.calls, vekil.err = 0, nil
	dokunulmadi(t, d, exec, vekil)
	durumMesaj(t, d.canliSil(oturumla(d.jeton)), codes.Unauthenticated, msgNeedsFreshCode)
	if err := d.canliSil(d.kodla(totp.CodeMetadataKey, d.yeniKod())); err != nil {
		t.Fatalf("vekil düzelince silinmedi: %v", err)
	}
}

// Uygulamanın sırası beklenirken 7 gün 8 saate çevrilirse eski jeton düşer:
// yalnız yeni seçeneğe bakmak onu kodsuz geçirirdi.
func TestDeleteRechecksTheSessionAfterWaiting(t *testing.T) {
	d, _, _ := canliKur(t, kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS)
	eski := d.jeton
	d.sec(kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS)
	cagri := func(jeton string) error {
		ctx := peer.NewContext(t.Context(), &peer.Peer{AuthInfo: CallerInfo{Identity: yonetici}})
		return d.srv.proveDelete(metadata.NewIncomingContext(ctx, metadata.Pairs(totp.SessionMetadataKey, jeton)), false)
	}
	durumMesaj(t, cagri(eski), codes.Unauthenticated, msgSessionExpired)
	if err := cagri(d.jeton); err != nil {
		t.Errorf("geçerli 8 saatlik oturum reddedildi: %v", err)
	}
}

// Aynısı gerçek sırayla: silme, uygulamanın sırasını beklerken seçenek değişir.
// sirayaGirsin, bir istek oturum kapısını geçip uygulama sırasında bekleyene kadar durur.
func sirayaGirsin(t *testing.T) {
	t.Helper()
	yigin := make([]byte, 1<<20)
	for son := time.Now().Add(10 * time.Second); time.Now().Before(son); time.Sleep(5 * time.Millisecond) {
		if bytes.Contains(yigin[:runtime.Stack(yigin, true)], []byte("deploy.(*Coordinator).Acquire(")) {
			return
		}
	}
	t.Fatal("istek uygulama sırasına girmedi")
}

func TestDeleteWaitingInTheQueueLosesItsOldSession(t *testing.T) {
	d, exec, _ := canliKur(t, kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS)
	if err := d.db.ClearActiveRelease(t.Context(), "blog"); err != nil {
		t.Fatal(err)
	}
	birak, err := d.srv.acquireApp(t.Context(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	kod := d.yeniKod() // sahte saat, istek yoldayken değişmez
	c, eski, bitti := d.istemci(yonetici), oturumla(d.jeton), make(chan error, 1)
	go func() {
		_, err := c.DeleteApp(eski, &kadranv1.DeleteAppRequest{AppId: "blog"})
		bitti <- err
	}()
	sirayaGirsin(t)
	d.secKodla(kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS, kod)
	birak()
	durumMesaj(t, <-bitti, codes.Unauthenticated, msgSessionExpired)
	if len(exec.stopCalls) != 0 {
		t.Errorf("geçersiz oturum konteyner durdurdu: %v", exec.stopCalls)
	}
}

// Alan adı kayıtta boşken de vekilde eski rota durabilir: `app update -domain ""`
// kaydı önce yazar, vekile sonra gider. Rota kalkmadan hiçbir şey silinmez.
func TestDeleteWithoutDomainStillClearsTheProxy(t *testing.T) {
	d, exec, vekil := canliKur(t, kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS)
	vekil.err = errors.New("caddy: connection refused")
	if _, err := d.db.DB().ExecContext(t.Context(), `UPDATE apps SET domain = '' WHERE id = 'blog'`); err != nil {
		t.Fatal(err)
	}
	durumMesaj(t, d.canliSil(d.kodla(totp.CodeMetadataKey, d.yeniKod())), codes.Internal, "")
	vekil.calls, vekil.err = 0, nil
	dokunulmadi(t, d, exec, vekil)
	if err := d.canliSil(d.kodla(totp.CodeMetadataKey, d.yeniKod())); err != nil || vekil.appID != "blog" {
		t.Errorf("vekil düzelince: %v, kaldırılan rota %q", err, vekil.appID)
	}
}
