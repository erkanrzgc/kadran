package api

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"

	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/totp"
)

// ── Oturum seçenekleri (K-177) ────────────────────────────────────────

const gun = 24 * time.Hour

// haftalik, TOTP'yi açıp 7 günlük oturuma geçer. Saat bir adım ilerler: aynı
// kod ikinci kez geçmez.
func haftalik(t *testing.T) *totpDuzenek {
	t.Helper()
	d := totpKur(t)
	d.etkinlestir()
	d.sec(kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS)
	return d
}

func (d *totpDuzenek) sec(p kadranv1.SessionPolicy) *kadranv1.SetSessionPolicyResponse {
	d.t.Helper()
	return d.secKodla(p, d.yeniKod())
}

func (d *totpDuzenek) secKodla(p kadranv1.SessionPolicy, kod string) *kadranv1.SetSessionPolicyResponse {
	d.t.Helper()
	r, err := d.istemci(yonetici).SetSessionPolicy(oturumla(d.jeton),
		&kadranv1.SetSessionPolicyRequest{Policy: p, Code: kod})
	if err != nil {
		d.t.Fatalf("seçenek değişmedi: %v", err)
	}
	d.jeton = r.GetSessionToken()
	return r
}

func (d *totpDuzenek) yeniKod() string {
	d.now = d.now.Add(time.Minute)
	return totp.CodeAt(d.sir, d.now)
}

func (d *totpDuzenek) kodla(anahtar string, degerler ...string) context.Context {
	ctx := oturumla(d.jeton)
	for _, v := range degerler {
		ctx = metadata.AppendToOutgoingContext(ctx, anahtar, v)
	}
	return ctx
}

func (d *totpDuzenek) sil(ctx context.Context) error {
	_, err := d.istemci(yonetici).DeleteDatabase(ctx, &kadranv1.DeleteDatabaseRequest{AppId: "yok"})
	return err
}

// gectiMi: kapıdan geçen istek işleyiciye varır; sahte veritabanı işi başarılı
// der.
func gectiMi(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Errorf("kapıdan geçmedi: %v", err)
	}
}

func (d *totpDuzenek) listele(jeton string) error {
	_, err := d.istemci(yonetici).ListApps(oturumla(jeton), &kadranv1.ListAppsRequest{})
	return err
}

func TestSevenDaySessionLastsSevenDays(t *testing.T) {
	d := haftalik(t)
	bas := d.now
	d.now = bas.Add(7*gun - time.Second)
	if err := d.listele(d.jeton); err != nil {
		t.Fatalf("yedinci günde reddedildi: %v", err)
	}
	d.now = bas.Add(7 * gun)
	durumMesaj(t, d.listele(d.jeton), codes.Unauthenticated, mesajSuresiBitti)

	r, err := d.istemci(yonetici).Login(context.Background(), &kadranv1.LoginRequest{Code: d.yeniKod()})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.GetExpiresAt().AsTime().Sub(d.now); got != 7*gun {
		t.Fatalf("yeni girişin süresi %v", got)
	}
}

// TestOnlyLongSessionsGetLongTokens: 8 saatlik jetonu eski sunucu da okur,
// 7 günlüğü okumaz (totp.longTokenVersion).
func TestOnlyLongSessionsGetLongTokens(t *testing.T) {
	d := haftalik(t)
	uzun := d.jeton
	d.sec(kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS)
	if !strings.HasPrefix(uzun, "v2.") || !strings.HasPrefix(d.jeton, "v1.") {
		t.Fatalf("7 gün %q, 8 saat %q", uzun[:3], d.jeton[:3])
	}
}

func TestNarrowingThePolicyDropsLongSessions(t *testing.T) {
	d := haftalik(t)
	uzun := d.jeton
	r := d.sec(kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS)
	durumMesaj(t, d.listele(uzun), codes.Unauthenticated, mesajSuresiBitti)
	if err := d.listele(d.jeton); err != nil {
		t.Fatalf("yanıttaki jeton geçmedi: %v", err)
	}
	if got := r.GetExpiresAt().AsTime().Sub(d.now); got != 8*time.Hour {
		t.Fatalf("8 saatlik seçeneğin süresi %v", got)
	}
}

func TestPolicyChangeNeedsFreshCode(t *testing.T) {
	d := totpKur(t)
	c := d.istemci(yonetici)
	hafta := kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS
	_, err := c.SetSessionPolicy(context.Background(), &kadranv1.SetSessionPolicyRequest{Policy: hafta, Code: "123456"})
	durumMesaj(t, err, codes.FailedPrecondition, "TOTP is not enabled on this server")

	d.etkinlestir()
	kullanilmis := totp.CodeAt(d.sir, d.now)
	for ad, k := range map[string]struct {
		req  *kadranv1.SetSessionPolicyRequest
		code codes.Code
	}{
		"kodsuz":           {&kadranv1.SetSessionPolicyRequest{Policy: hafta}, codes.InvalidArgument},
		"kullanılmış kod":  {&kadranv1.SetSessionPolicyRequest{Policy: hafta, Code: kullanilmis}, codes.PermissionDenied},
		"yanlış kod":       {&kadranv1.SetSessionPolicyRequest{Policy: hafta, Code: "12345x"}, codes.PermissionDenied},
		"seçeneksiz":       {&kadranv1.SetSessionPolicyRequest{Code: "123456"}, codes.InvalidArgument},
		"bilinmeyen değer": {&kadranv1.SetSessionPolicyRequest{Policy: 99, Code: "123456"}, codes.InvalidArgument},
	} {
		_, err := c.SetSessionPolicy(oturumla(d.jeton), k.req)
		t.Log(ad)
		durumMesaj(t, err, k.code, "")
	}
	if err := d.listele(d.jeton); err != nil {
		t.Fatalf("reddedilen istek oturumu düşürdü: %v", err)
	}
	st, err := c.GetTotpStatus(oturumla(d.jeton), &kadranv1.GetTotpStatusRequest{})
	if err != nil || st.GetSessionPolicy() != kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS {
		t.Fatalf("durum %v %v", st, err)
	}
}

func TestDangerousActionNeedsFreshCodeOnLongSessions(t *testing.T) {
	d := haftalik(t)
	err := d.sil(oturumla(d.jeton))
	durumMesaj(t, err, codes.Unauthenticated, msgNeedsFreshCode)
	if !client.IsFreshCodeError(err) || client.IsSessionError(err) {
		t.Fatalf("istemci hatayı yanlış tanıdı: %v", err)
	}

	kod := d.yeniKod()
	ctx := d.kodla(totp.CodeMetadataKey, kod)
	gectiMi(t, d.sil(ctx))
	durumMesaj(t, d.sil(ctx), codes.PermissionDenied, "") // aynı kod ikinci kez

	ctx = d.kodla(totp.RecoveryMetadataKey, d.kodlar[0])
	gectiMi(t, d.sil(ctx))
	durumMesaj(t, d.sil(ctx), codes.PermissionDenied, "")
}

func TestFreshCodeMustBeSingle(t *testing.T) {
	d := haftalik(t)
	kod := d.yeniKod()
	durumMesaj(t, d.sil(d.kodla(totp.CodeMetadataKey, "000000", kod)), codes.InvalidArgument, "")
	// Yinelenen kod, yanındaki kurtarma kodunu harcatmaz.
	cift := metadata.AppendToOutgoingContext(d.kodla(totp.CodeMetadataKey, "000000", kod), totp.RecoveryMetadataKey, d.kodlar[0])
	durumMesaj(t, d.sil(cift), codes.InvalidArgument, "")
	ikisi := metadata.AppendToOutgoingContext(d.kodla(totp.CodeMetadataKey, kod), totp.RecoveryMetadataKey, d.kodlar[0])
	durumMesaj(t, d.sil(ikisi), codes.InvalidArgument, "")
	gectiMi(t, d.sil(d.kodla(totp.CodeMetadataKey, kod))) // reddedilenler kodu harcamadı
}

// TestFreshCodeNeedsAValidSession: taze kod jetonun yerine geçmez ve geçersiz
// oturumda harcanmaz.
func TestFreshCodeNeedsAValidSession(t *testing.T) {
	d := haftalik(t)
	kod := d.yeniKod()
	cip := metadata.AppendToOutgoingContext(context.Background(), totp.CodeMetadataKey, kod)
	durumMesaj(t, d.sil(cip), codes.Unauthenticated, mesajJetonYok)
	gectiMi(t, d.sil(d.kodla(totp.CodeMetadataKey, kod)))
}

func TestWrongFreshCodesLockTheKey(t *testing.T) {
	d := haftalik(t)
	kod := d.yeniKod() // kilitten önce: saat ilerlerse kilit de biter
	for range 5 {
		durumMesaj(t, d.sil(d.kodla(totp.CodeMetadataKey, "12345x")), codes.PermissionDenied, "")
	}
	durumMesaj(t, d.sil(d.kodla(totp.CodeMetadataKey, kod)), codes.ResourceExhausted, "")
}

func TestEightHourSessionNeedsNoFreshCode(t *testing.T) {
	d := totpKur(t)
	d.etkinlestir()
	gectiMi(t, d.sil(oturumla(d.jeton)))
}

// TestUnknownPolicyAsksForFreshCode: şema bilinmeyen değeri almaz; yine de
// görülürse kapı kapalı kalır.
func TestUnknownPolicyAsksForFreshCode(t *testing.T) {
	d := totpKur(t)
	err := d.srv.checkFreshCode(context.Background(), yonetici.Fingerprint,
		kadranv1.KadranService_DeleteDatabase_FullMethodName, store.TOTPState{Policy: "forever"})
	durumMesaj(t, err, codes.Unauthenticated, msgNeedsFreshCode)
}

func TestSafeActionsNeedNoFreshCode(t *testing.T) {
	d := haftalik(t)
	if err := d.listele(d.jeton); err != nil {
		t.Fatal(err)
	}
}

// TestDangerousStreamNeedsFreshCode: geri yükleme bir akış; ayrı önleyiciden
// geçiyor.
func TestDangerousStreamNeedsFreshCode(t *testing.T) {
	d := haftalik(t)
	st, err := d.istemci(yonetici).RestoreDatabase(oturumla(d.jeton), &kadranv1.RestoreDatabaseRequest{AppId: "yok"})
	if err == nil {
		_, err = st.Recv()
	}
	durumMesaj(t, err, codes.Unauthenticated, msgNeedsFreshCode)
}

// TestEveryMethodIsClassified: yeni bir yöntem, taze kod isteyip istemediği
// yazılmadan eklenemez.
func TestEveryMethodIsClassified(t *testing.T) {
	desc := kadranv1.KadranService_ServiceDesc
	var hepsi []string
	for _, m := range desc.Methods {
		hepsi = append(hepsi, "/"+desc.ServiceName+"/"+m.MethodName)
	}
	for _, s := range desc.Streams {
		hepsi = append(hepsi, "/"+desc.ServiceName+"/"+s.StreamName)
	}
	for _, m := range hepsi {
		if _, ok := freshCode[m]; !ok {
			t.Errorf("%s sınıflanmamış", m)
		}
	}
	if len(hepsi) != len(freshCode) {
		t.Errorf("%d yöntem, %d kayıt", len(hepsi), len(freshCode))
	}
	if !needsFreshCode("/kadran.v1.KadranService/Yeni") {
		t.Error("bilinmeyen yöntem taze kodsuz geçiyor")
	}
}

func TestDangerousMethods(t *testing.T) {
	want := []string{
		kadranv1.KadranService_BackupApp_FullMethodName,
		kadranv1.KadranService_RestoreApp_FullMethodName,
		kadranv1.KadranService_DeleteDatabase_FullMethodName,
		kadranv1.KadranService_RestoreDatabase_FullMethodName,
		kadranv1.KadranService_UpgradeDatabase_FullMethodName,
		kadranv1.KadranService_DeleteRedis_FullMethodName,
		kadranv1.KadranService_RestoreRedis_FullMethodName,
		kadranv1.KadranService_UpgradeRedis_FullMethodName,
		kadranv1.KadranService_DisconnectGitHub_FullMethodName,
		kadranv1.KadranService_StartGitHubConnect_FullMethodName,
		kadranv1.KadranService_CreateBackup_FullMethodName,
		kadranv1.KadranService_BackupDatabase_FullMethodName,
		kadranv1.KadranService_BackupRedis_FullMethodName,
		kadranv1.KadranService_SetAutoDeploy_FullMethodName,
	}
	n := 0
	for _, v := range freshCode {
		if v {
			n++
		}
	}
	for _, m := range want {
		if !freshCode[m] {
			t.Errorf("%s taze kod istemiyor", m)
		}
	}
	if n != len(want) {
		t.Errorf("%d yöntem taze kod istiyor, beklenen %d", n, len(want))
	}
}

func TestPolicyChangeIsAuditedWithoutSecrets(t *testing.T) {
	d := totpKur(t)
	d.etkinlestir()
	ilkJeton := d.jeton
	d.sec(kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS)
	gizli := []string{ilkJeton, d.jeton, totp.CodeAt(d.sir, d.now), totp.EncodeSecret(d.sir), d.kodlar[0]}
	recs, err := d.db.ListAudit(context.Background(), 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var bulundu bool
	for _, r := range recs {
		satir := fmt.Sprintf("%+v", r)
		for _, g := range gizli {
			if strings.Contains(satir, g) {
				t.Errorf("%s kaydında gizli değer var", r.Action)
			}
		}
		if r.Action == "session.policy" {
			bulundu = true
			if !strings.Contains(r.ParamsJSON, "seven-days") {
				t.Errorf("kayıt yeni seçeneği söylemiyor: %s", r.ParamsJSON)
			}
		}
	}
	if !bulundu {
		t.Fatal("session.policy kaydı yok")
	}
}

// TestTwoSessionTokensAreRejected: hangisinin sayılacağı tahmin edilmez.
func TestTwoSessionTokensAreRejected(t *testing.T) {
	d := haftalik(t)
	ctx := metadata.AppendToOutgoingContext(oturumla(d.jeton), totp.SessionMetadataKey, "x")
	_, err := d.istemci(yonetici).ListApps(ctx, &kadranv1.ListAppsRequest{})
	durumMesaj(t, err, codes.Unauthenticated, mesajJetonYok)
}
