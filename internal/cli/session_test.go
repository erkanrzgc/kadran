package cli

import (
	"context"
	"io"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/totp"
)

// ── Oturum seçeneği ve taze kod (K-177) ───────────────────────────────

const (
	secSekiz = kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS
	secYedi  = kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS
)

// SetSessionPolicy: kanıtsız çağrı gerçek sunucuda da reddedilir ve yazmaz.
func (f *fakeTotpRPC) SetSessionPolicy(_ context.Context, in *kadranv1.SetSessionPolicyRequest, _ ...grpc.CallOption) (*kadranv1.SetSessionPolicyResponse, error) {
	if f.policyErr != nil {
		return nil, f.policyErr
	}
	if in.GetCode() == "" && in.GetRecoveryCode() == "" {
		return nil, status.Error(codes.FailedPrecondition, "TOTP is not on")
	}
	f.policy = in
	return &kadranv1.SetSessionPolicyResponse{SessionToken: totpYeniJton, ExpiresAt: bitis()}, nil
}

func acikDurum(p kadranv1.SessionPolicy) *kadranv1.GetTotpStatusResponse {
	return &kadranv1.GetTotpStatusResponse{Enabled: true, ConfirmedAt: bitis(), RecoveryRemaining: 8, SessionPolicy: p}
}

func TestSessionPolicyChangesAndSavesToken(t *testing.T) {
	for _, tt := range []struct {
		secim  string
		simdi  kadranv1.SessionPolicy
		istek  kadranv1.SessionPolicy
		yazili string
	}{
		{"7d", secSekiz, secYedi, "7 days"},
		{"8h", secYedi, secSekiz, "8 hours"},
	} {
		d := totpCLI(t, "123456\n", true)
		d.rpc.status = acikDurum(tt.simdi)
		if code := d.calistir(t, "session", "policy", tt.secim, totpHedef); code != ExitOK {
			t.Fatalf("%s: çıkış %d: %s", tt.secim, code, d.errOut)
		}
		if d.rpc.policy.GetPolicy() != tt.istek || d.rpc.policy.GetCode() != "123456" {
			t.Fatalf("%s: istek %v", tt.secim, d.rpc.policy)
		}
		if d.kayitli(t) != totpYeniJton || !strings.Contains(d.out.String(), tt.yazili) {
			t.Fatalf("%s: jeton %q, çıktı %q", tt.secim, d.kayitli(t), d.out)
		}
	}
}

func TestSessionPolicyTakesRecoveryCode(t *testing.T) {
	d := totpCLI(t, "AAAAA-BBBBB\n", true)
	d.rpc.status = acikDurum(secSekiz)
	if code := d.calistir(t, "session", "policy", "7d", totpHedef); code != ExitOK {
		t.Fatalf("çıkış %d: %s", code, d.errOut)
	}
	if d.rpc.policy.GetRecoveryCode() != "AAAAA-BBBBB" || d.rpc.policy.GetCode() != "" {
		t.Fatalf("istek %v", d.rpc.policy)
	}
	if !strings.Contains(d.errOut.String(), "used up even if") {
		t.Fatalf("kurtarma kodunun yandığı söylenmedi: %s", d.errOut)
	}
}

func TestSessionPolicyAlreadySetAsksNothing(t *testing.T) {
	d := totpCLI(t, "", true)
	d.rpc.status = acikDurum(secYedi)
	if code := d.calistir(t, "session", "policy", "7d", totpHedef); code != ExitOK || d.rpc.policy != nil {
		t.Fatalf("çıkış %d, istek %v: %s", code, d.rpc.policy, d.errOut)
	}
	d = totpCLI(t, "", false)
	if code := d.calistir(t, "session", "policy", "ssh", totpHedef); code != ExitOK || d.rpc.disable != nil {
		t.Fatalf("ssh: çıkış %d, istek %v: %s", code, d.rpc.disable, d.errOut)
	}
}

func TestSessionPolicySSHTurnsTotpOff(t *testing.T) {
	d := totpCLI(t, "123456\n", true)
	d.oturumYaz(t)
	if code := d.calistir(t, "session", "policy", "ssh", totpHedef); code != ExitOK {
		t.Fatalf("çıkış %d: %s", code, d.errOut)
	}
	if d.rpc.disable.GetCode() != "123456" || d.kayitli(t) != "" {
		t.Fatalf("istek %v, jeton %q", d.rpc.disable, d.kayitli(t))
	}
}

// TOTP kapalıyken 7d: önce kurulum, sonra AYRI bir kodla seçenek.
func TestSevenDaysSetsUpTotpFirst(t *testing.T) {
	d := totpCLI(t, "111111\n222222\n", false)
	d.rpc.status = acikDurum(secSekiz)
	if code := d.calistir(t, "session", "policy", "7d", totpHedef); code != ExitOK {
		t.Fatalf("çıkış %d: %s", code, d.errOut)
	}
	if d.rpc.confirm.GetCode() != "111111" || d.rpc.policy.GetCode() != "222222" {
		t.Fatalf("kurulum %v, seçenek %v", d.rpc.confirm, d.rpc.policy)
	}
	if !strings.Contains(d.errOut.String(), "next code") {
		t.Fatalf("aynı kodun geçmeyeceği söylenmedi: %s", d.errOut)
	}
}

func TestEightHoursAfterSetupNeedsOneCode(t *testing.T) {
	d := totpCLI(t, "111111\n", false)
	d.rpc.status = acikDurum(secSekiz)
	if code := d.calistir(t, "session", "policy", "8h", totpHedef); code != ExitOK || d.rpc.confirm == nil || d.rpc.policy != nil {
		t.Fatalf("çıkış %d, kurulum %v, seçenek %v: %s", code, d.rpc.confirm, d.rpc.policy, d.errOut)
	}
}

// Seçeneği bilmeyen sunucuda TOTP yarı yolda AÇILMAMALI ve kod sorulmamalı.
func TestOldServerIsToldBeforeAnythingChanges(t *testing.T) {
	for _, acik := range []bool{false, true} {
		d := totpCLI(t, "111111\n222222\n", acik)
		d.rpc.policyErr = status.Error(codes.Unimplemented, "unknown method")
		d.rpc.status = acikDurum(kadranv1.SessionPolicy_SESSION_POLICY_UNSPECIFIED)
		code := d.calistir(t, "session", "policy", "7d", totpHedef)
		if code != ExitError || d.rpc.begin != nil || d.rpc.policy != nil {
			t.Fatalf("açık=%v: çıkış %d, kurulum %v", acik, code, d.rpc.begin)
		}
		if !strings.Contains(d.errOut.String(), msgPolicyUnsupported) || strings.Contains(d.errOut.String(), codeLabel) {
			t.Fatalf("açık=%v: %s", acik, d.errOut)
		}
	}
}

// Destek öğrenilemediyse (ağ, süre) kurulum başlamaz.
func TestUnknownSupportStopsBeforeSetup(t *testing.T) {
	d := totpCLI(t, "111111\n222222\n", false)
	d.rpc.policyErr = status.Error(codes.DeadlineExceeded, "timeout")
	if code := d.calistir(t, "session", "policy", "7d", totpHedef); code != ExitError || d.rpc.begin != nil {
		t.Fatalf("çıkış %d, kurulum %v", code, d.rpc.begin)
	}
	if !strings.Contains(d.errOut.String(), "nothing was changed") {
		t.Fatal(d.errOut)
	}
}

// Ping ile durum arasında TOTP kapatıldıysa başarı denmez.
func TestPolicyIsNotReportedWhenTotpWentOff(t *testing.T) {
	for _, secim := range []string{"7d", "8h"} {
		d := totpCLI(t, "111111\n", true)
		d.rpc.status = &kadranv1.GetTotpStatusResponse{}
		if code := d.calistir(t, "session", "policy", secim, totpHedef); code != ExitError || d.rpc.policy != nil || d.out.Len() != 0 {
			t.Fatalf("%s: çıkış %d, çıktı %q", secim, code, d.out)
		}
	}
}

// Ctrl+C, kod beklerken de komutu bitirir.
func TestCtrlCEndsThePrompt(t *testing.T) {
	d := totpCLI(t, "", true)
	r, w := io.Pipe()
	t.Cleanup(func() { _ = w.Close() })
	d.c.stdin = r
	ctx, iptal := context.WithCancel(context.Background())
	bitti := make(chan int, 1)
	go func() { bitti <- d.c.run(ctx, []string{"session", "policy", "ssh", totpHedef}) }()
	time.Sleep(50 * time.Millisecond)
	iptal()
	select {
	case code := <-bitti:
		if code != ExitError || d.rpc.disable != nil {
			t.Fatalf("çıkış %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("istem Ctrl+C ile bitmedi")
	}
}

func TestSessionPolicyUsage(t *testing.T) {
	for _, args := range [][]string{
		{"session"}, {"session", "x"}, {"session", "policy"}, {"session", "policy", "30d"},
		{"session", "policy", "7d", "a", "b"},
	} {
		d := totpCLI(t, "", true)
		if code := d.calistir(t, args...); code != ExitUsage || len(d.conns) != 0 {
			t.Errorf("%v: çıkış %d, bağlantı %d", args, code, len(d.conns))
		}
	}
}

func TestTotpStatusShowsPolicy(t *testing.T) {
	d := totpCLI(t, "", true)
	d.rpc.status = acikDurum(secYedi)
	if d.calistir(t, "totp", "status", totpHedef); !strings.Contains(d.out.String(), "7 days") {
		t.Fatalf("seçenek yazılmadı: %s", d.out)
	}
	d.rpc.status = acikDurum(kadranv1.SessionPolicy_SESSION_POLICY_UNSPECIFIED)
	d.out.Reset()
	if d.calistir(t, "totp", "status", totpHedef); strings.Contains(d.out.String(), "sign-in lasts") {
		t.Fatalf("eski sunucunun bilmediği seçenek yazıldı: %s", d.out)
	}
}

// ── Komutlar taze kodu gerçek bağlantıda soruyor ──────────────────────

type tazeKadrand struct {
	kadranv1.UnimplementedKadranServiceServer
	islem []string // kodla gelen işlemler
	canli []bool   // DeleteApp isteklerindeki live
}

func (s *tazeKadrand) kapi(ctx context.Context, ad string) error {
	md, _ := metadata.FromIncomingContext(ctx)
	kod := append(md.Get(totp.CodeMetadataKey), md.Get(totp.RecoveryMetadataKey)...)
	if len(kod) == 0 {
		return status.Error(codes.Unauthenticated, "fresh code needed: x")
	}
	s.islem = append(s.islem, ad+" "+strings.Join(kod, ","))
	return nil
}

func (s *tazeKadrand) DeleteApp(ctx context.Context, req *kadranv1.DeleteAppRequest) (*kadranv1.DeleteAppResponse, error) {
	s.canli = append(s.canli, req.GetLive())
	return &kadranv1.DeleteAppResponse{AppId: "web"}, s.kapi(ctx, "delete")
}

func (s *tazeKadrand) CreateBackup(ctx context.Context, _ *kadranv1.CreateBackupRequest) (*kadranv1.CreateBackupResponse, error) {
	return &kadranv1.CreateBackupResponse{}, s.kapi(ctx, "backup")
}

func (s *tazeKadrand) DisconnectGitHub(ctx context.Context, _ *kadranv1.DisconnectGitHubRequest) (*kadranv1.DisconnectGitHubResponse, error) {
	return &kadranv1.DisconnectGitHubResponse{}, s.kapi(ctx, "github")
}

func (s *tazeKadrand) RestoreRedis(_ *kadranv1.RestoreRedisRequest, st grpc.ServerStreamingServer[kadranv1.RestoreRedisResponse]) error {
	return s.kapi(st.Context(), "restore")
}

func tazeCLI(t *testing.T, stdin string) (*totpDuzen, *tazeKadrand) {
	t.Helper()
	d, s := totpCLI(t, stdin, true), &tazeKadrand{}
	gs := grpc.NewServer()
	kadranv1.RegisterKadranServiceServer(gs, s)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(gs.Stop)
	d.c.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
		conn, err := client.DialWithDialer(client.Target{}, func(ctx context.Context, _ string) (net.Conn, error) {
			var nd net.Dialer
			return nd.DialContext(ctx, "tcp", lis.Addr().String())
		})
		return conn, &kadranv1.PingResponse{TotpRequired: proto.Bool(true)}, err
	}
	return d, s
}

func TestCommandsAskForFreshCode(t *testing.T) {
	for want, args := range map[string][]string{
		"delete":  {"app", "delete", "web", totpHedef},
		"backup":  {"backup", "create", totpHedef},
		"github":  {"github", "disconnect", totpHedef},
		"restore": {"redis", "restore", "web", "b1", totpHedef},
	} {
		for kod, giden := range map[string]string{"123 456": "123456", "aaaaa-bbbbb": "aaaaa-bbbbb"} {
			d, s := tazeCLI(t, kod+"\n")
			d.calistir(t, args...)
			if len(s.islem) != 1 || s.islem[0] != want+" "+giden {
				t.Errorf("%v (%s): %v\n%s", args, kod, s.islem, d.errOut)
			}
			if strings.Contains(d.out.String(), "code") {
				t.Errorf("%v: istem stdout'a yazıldı: %s", args, d.out)
			}
		}
	}
}

// Yayındaki uygulama yalnız -live yazılınca silinmek istenir; kod sorulunca
// ikinci istek de aynı isteği taşır.
func TestDeletingALiveAppIsAskedFor(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"app", "delete", "web", totpHedef}, false},
		{[]string{"app", "delete", "-live", "web", totpHedef}, true},
	} {
		d, s := tazeCLI(t, "123456\n")
		if code := d.calistir(t, tc.args...); code != ExitOK || !slices.Equal(s.canli, []bool{tc.want, tc.want}) {
			t.Errorf("%v: çıkış %d, live %v\n%s", tc.args, code, s.canli, d.errOut)
		}
	}
}

func TestNoCodeEnteredDoesNothing(t *testing.T) {
	d, s := tazeCLI(t, "")
	if code := d.calistir(t, "app", "delete", "web", totpHedef); code != ExitError || len(s.islem) != 0 {
		t.Fatalf("çıkış %d, işlem %v", code, s.islem)
	}
}

// Kurulum anahtarı kod sanılıp sunucuya gitmemeli.
func TestFreshCodeShapeIsChecked(t *testing.T) {
	d, s := tazeCLI(t, "JBSWY3DPEHPK3PXP\n123456\n")
	if d.calistir(t, "app", "delete", "web", totpHedef); len(s.islem) != 1 || s.islem[0] != "delete 123456" {
		t.Fatalf("%v: %s", s.islem, d.errOut)
	}
}
