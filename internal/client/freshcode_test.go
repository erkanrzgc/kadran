package client

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/totp"
)

// ── Taze kod (K-177) ──────────────────────────────────────────────────

// tazeSunucu, "123456" gelmeden hiçbir işlemi yapmayan sahte kadrand.
type tazeSunucu struct {
	kadranv1.UnimplementedKadranServiceServer
	kodlar  [][]string // çağrı başına gelen kodlar
	kurtar  [][]string
	yapilan int
	sureler []time.Duration // çağrının kalan süresi (0: sınırsız)
	app     string
	baska   error // doluysa her çağrı bununla döner
}

func (s *tazeSunucu) kapi(ctx context.Context) error {
	if s.baska != nil {
		return s.baska
	}
	md, _ := metadata.FromIncomingContext(ctx)
	kod, kurtar := md.Get(totp.CodeMetadataKey), md.Get(totp.RecoveryMetadataKey)
	s.kodlar, s.kurtar = append(s.kodlar, kod), append(s.kurtar, kurtar)
	kalan := time.Duration(0)
	if d, ok := ctx.Deadline(); ok {
		kalan = time.Until(d)
	}
	s.sureler = append(s.sureler, kalan)
	if len(kod)+len(kurtar) == 0 {
		return status.Error(codes.Unauthenticated, freshCodePrefix+": x")
	}
	if len(kod) == 1 && kod[0] != "123456" {
		return status.Error(codes.PermissionDenied, "code rejected")
	}
	s.yapilan++
	return nil
}

func (s *tazeSunucu) DeleteApp(ctx context.Context, in *kadranv1.DeleteAppRequest) (*kadranv1.DeleteAppResponse, error) {
	if err := s.kapi(ctx); err != nil {
		return nil, err
	}
	return &kadranv1.DeleteAppResponse{AppId: in.GetAppId()}, nil
}

func (s *tazeSunucu) RestoreDatabase(in *kadranv1.RestoreDatabaseRequest, st grpc.ServerStreamingServer[kadranv1.RestoreDatabaseResponse]) error {
	if err := s.kapi(st.Context()); err != nil {
		return err
	}
	s.app = in.GetAppId()
	for range 2 {
		if err := st.Send(&kadranv1.RestoreDatabaseResponse{}); err != nil {
			return err
		}
	}
	return nil
}

func tazeKur(t *testing.T) (*tazeSunucu, *Client) {
	t.Helper()
	s := &tazeSunucu{}
	gs := grpc.NewServer()
	kadranv1.RegisterKadranServiceServer(gs, s)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(gs.Stop)
	c, err := DialWithDialer(Target{}, func(ctx context.Context, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", lis.Addr().String())
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return s, c
}

func soran(p Proof, err error, kez *int) func(context.Context) (Proof, error) {
	return func(context.Context) (Proof, error) { *kez++; return p, err }
}

func geriYukle(ctx context.Context, c *Client) (int, error) {
	st, err := c.RPC().RestoreDatabase(ctx, &kadranv1.RestoreDatabaseRequest{AppId: "web"})
	if err != nil {
		return 0, err
	}
	for n := 0; ; n++ {
		if _, err := st.Recv(); err != nil {
			return n, err
		}
	}
}

func TestFreshCodeIsAskedOnceAndSent(t *testing.T) {
	s, c := tazeKur(t)
	kez := 0
	ctx := WithFreshCode(context.Background(), soran(Proof{Code: "123456"}, nil, &kez))
	resp, err := c.RPC().DeleteApp(ctx, &kadranv1.DeleteAppRequest{AppId: "web"})
	if err != nil || resp.GetAppId() != "web" {
		t.Fatalf("silinmedi: %v %v", resp, err)
	}
	if kez != 1 || s.yapilan != 1 || len(s.kodlar) != 2 || len(s.kodlar[1]) != 1 {
		t.Fatalf("soru %d, yapılan %d, kodlar %v", kez, s.yapilan, s.kodlar)
	}
	// Kod bağlantıda KALMAMALI: sonraki işlem yeniden sorar.
	if _, err := c.RPC().DeleteApp(context.Background(), &kadranv1.DeleteAppRequest{}); !IsFreshCodeError(err) {
		t.Fatalf("kod sonraki çağrıya da gitti: %v", err)
	}
}

func TestFreshCodeOnStream(t *testing.T) {
	s, c := tazeKur(t)
	kez := 0
	n, err := geriYukle(WithFreshCode(context.Background(), soran(Proof{Code: "123456"}, nil, &kez)), c)
	if n != 2 || err == nil || err.Error() != "EOF" {
		t.Fatalf("akış: %d olay, %v", n, err)
	}
	if kez != 1 || s.yapilan != 1 || s.app != "web" {
		t.Fatalf("soru %d, yapılan %d, uygulama %q", kez, s.yapilan, s.app)
	}
}

func TestRecoveryCodeGoesInItsOwnKey(t *testing.T) {
	s, c := tazeKur(t)
	kez := 0
	ctx := WithFreshCode(context.Background(), soran(Proof{Recovery: "AAAAA-BBBBB"}, nil, &kez))
	if _, err := c.RPC().DeleteApp(ctx, &kadranv1.DeleteAppRequest{}); err != nil {
		t.Fatal(err)
	}
	if len(s.kodlar[1]) != 0 || len(s.kurtar[1]) != 1 || s.kurtar[1][0] != "AAAAA-BBBBB" {
		t.Fatalf("kod %v, kurtarma %v", s.kodlar[1], s.kurtar[1])
	}
}

// Yanlış kod kilide sayılıyor: bir kez denenir, yeniden sorulmaz.
func TestWrongFreshCodeIsNotAskedAgain(t *testing.T) {
	s, c := tazeKur(t)
	kez := 0
	ctx := WithFreshCode(context.Background(), soran(Proof{Code: "000000"}, nil, &kez))
	_, err := c.RPC().DeleteApp(ctx, &kadranv1.DeleteAppRequest{})
	_, akis := geriYukle(ctx, c)
	if status.Code(err) != codes.PermissionDenied || status.Code(akis) != codes.PermissionDenied || kez != 2 || s.yapilan != 0 {
		t.Fatalf("%v / %v, soru %d, yapılan %d", err, akis, kez, s.yapilan)
	}
}

// Çağıran kod yazılırken vazgeçtiyse işlem YAPILMAZ.
func TestCancelledCallIsNotRetried(t *testing.T) {
	s, c := tazeKur(t)
	for _, cagir := range []func(context.Context) error{
		func(ctx context.Context) error {
			_, err := c.RPC().DeleteApp(ctx, &kadranv1.DeleteAppRequest{})
			return err
		},
		func(ctx context.Context) error { _, err := geriYukle(ctx, c); return err },
	} {
		vazgec := make(chan context.CancelFunc, 1)
		ctx, iptal := context.WithCancel(WithFreshCode(context.Background(), func(context.Context) (Proof, error) {
			(<-vazgec)()
			return Proof{Code: "123456"}, nil
		}))
		vazgec <- iptal
		err := cagir(ctx)
		iptal()
		if err == nil || s.yapilan != 0 {
			t.Fatalf("iptal edilen çağrı yapıldı: %v, yapılan %d", err, s.yapilan)
		}
	}
}

// İkinci deneme sürerken gelen iptal de ona ulaşır.
func TestCancelReachesTheRetry(t *testing.T) {
	_, c := tazeKur(t)
	ctx, iptal := context.WithCancel(WithFreshCode(context.Background(), func(context.Context) (Proof, error) {
		return Proof{Code: "123456"}, nil
	}))
	defer iptal()
	next, birak, ok, err := c.retryContext(ctx, status.Error(codes.Unauthenticated, freshCodePrefix+": x"))
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	defer birak()
	iptal()
	select {
	case <-next.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("iptal ikinci denemeye ulaşmadı")
	}
}

func TestNoProofMeansNoSecondCall(t *testing.T) {
	s, c := tazeKur(t)
	kez, vazgec := 0, errors.New("vazgeçti")
	ctx := WithFreshCode(context.Background(), soran(Proof{}, vazgec, &kez))
	_, err := c.RPC().DeleteApp(ctx, &kadranv1.DeleteAppRequest{})
	_, akis := geriYukle(ctx, c)
	if !errors.Is(err, vazgec) || !errors.Is(akis, vazgec) || len(s.kodlar) != 2 {
		t.Fatalf("%v / %v, çağrı %d", err, akis, len(s.kodlar))
	}
}

func TestWithoutAskerTheErrorPasses(t *testing.T) {
	_, c := tazeKur(t)
	for _, ctx := range []context.Context{context.Background(), WithFreshCode(context.Background(), nil)} {
		if _, err := c.RPC().DeleteApp(ctx, &kadranv1.DeleteAppRequest{}); !IsFreshCodeError(err) {
			t.Fatalf("hata değişti: %v", err)
		}
		if _, err := geriYukle(ctx, c); !IsFreshCodeError(err) {
			t.Fatalf("akış hatası değişti: %v", err)
		}
	}
}

// Başka bir hata kod sordurmaz: yazılan kod boşa harcanırdı.
func TestOtherErrorsDoNotAskForACode(t *testing.T) {
	s, c := tazeKur(t)
	for _, hata := range []error{
		status.Error(codes.NotFound, "no such app"),
		status.Error(codes.Unauthenticated, "session expired: sign in again"),
	} {
		s.baska = hata
		kez := 0
		ctx := WithFreshCode(context.Background(), soran(Proof{Code: "123456"}, nil, &kez))
		_, err := c.RPC().DeleteApp(ctx, &kadranv1.DeleteAppRequest{})
		_, akis := geriYukle(ctx, c)
		if kez != 0 || status.Code(err) != status.Code(hata) || status.Code(akis) != status.Code(hata) {
			t.Fatalf("soru %d: %v / %v", kez, err, akis)
		}
	}
}

// Kullanıcı telefonunu ararken komutun süresi işlemez; ama ikinci deneme de
// sınırsız kalmaz.
func TestTypingTheCodeDoesNotUseUpTheDeadline(t *testing.T) {
	s, c := tazeKur(t)
	const sinir = 400 * time.Millisecond
	yavas := func(context.Context) (Proof, error) {
		time.Sleep(sinir + 100*time.Millisecond)
		return Proof{Code: "123456"}, nil
	}
	taban := WithFreshCode(context.Background(), yavas)
	ctx, cancel := context.WithTimeout(taban, sinir)
	defer cancel()
	if _, err := c.RPC().DeleteApp(ctx, &kadranv1.DeleteAppRequest{}); err != nil {
		t.Fatalf("süre yazarken doldu: %v", err)
	}
	ctx2, cancel2 := context.WithTimeout(taban, sinir)
	defer cancel2()
	if n, err := geriYukle(ctx2, c); n != 2 || err.Error() != "EOF" {
		t.Fatalf("akış: süre yazarken doldu: %d %v", n, err)
	}
	for _, i := range []int{1, 3} {
		if s.sureler[i] <= 0 || s.sureler[i] > sinir {
			t.Fatalf("ikinci denemenin süresi %v", s.sureler[i])
		}
	}
}

func TestCancelStillStopsTheRetry(t *testing.T) {
	s, c := tazeKur(t)
	taban, durdur := context.WithCancel(context.Background())
	ctx := WithFreshCode(taban, func(context.Context) (Proof, error) {
		durdur()
		return Proof{Code: "123456"}, nil
	})
	if _, err := c.RPC().DeleteApp(ctx, &kadranv1.DeleteAppRequest{}); status.Code(err) != codes.Canceled || s.yapilan != 0 {
		t.Fatalf("Ctrl+C sonrası yapıldı: %v, %d", err, s.yapilan)
	}
}
