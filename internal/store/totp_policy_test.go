package store

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/erkanrzgc/kadran/internal/totp"
)

var jetonC = bytes.Repeat([]byte{9}, 32)

func politika(t *testing.T, s *Store) TOTPState {
	t.Helper()
	st, err := s.TOTP(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestSessionPolicyStartsAtEightHours(t *testing.T) {
	s := newTestStore(t)
	etkinlestir(t, s, sir1, 1)
	if p := politika(t, s).Policy; p != totp.PolicyEightHours {
		t.Fatalf("yeni kurulumun politikası %q", p)
	}
}

// TestSetSessionPolicyDropsOldTokens: kuşak artmazsa 7 günlük jeton, seçenek
// 8 saate indikten sonra da geçerdi.
func TestSetSessionPolicyDropsOldTokens(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	once := etkinlestir(t, s, sir1, 1)
	gen, err := s.SetSessionPolicy(ctx, politika(t, s), totp.PolicySevenDays)
	if err != nil {
		t.Fatal(err)
	}
	st := politika(t, s)
	if gen <= once || st.Generation != gen || st.Policy != totp.PolicySevenDays {
		t.Fatalf("kuşak %d -> %d, durum %d %q", once, gen, st.Generation, st.Policy)
	}
	if !bytes.Equal(st.Secret, sir1) || !bytes.Equal(st.TokenKey, jetonA) {
		t.Fatal("sır ya da imza anahtarı değişti")
	}
}

func TestSessionPolicySurvivesReenrollNotDisable(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	etkinlestir(t, s, sir1, 1)
	if _, err := s.SetSessionPolicy(ctx, politika(t, s), totp.PolicySevenDays); err != nil {
		t.Fatal(err)
	}
	etkinlestir(t, s, sir2, 2)
	if p := politika(t, s).Policy; p != totp.PolicySevenDays {
		t.Fatalf("yeniden kurulum politikayı değiştirdi: %q", p)
	}
	if err := s.DisableTOTP(ctx); err != nil {
		t.Fatal(err)
	}
	etkinlestir(t, s, sir1, 3)
	if p := politika(t, s).Policy; p != totp.PolicyEightHours {
		t.Fatalf("kapatılıp açılan TOTP'nin politikası %q", p)
	}
}

func TestSetSessionPolicyRefuses(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	if _, err := s.SetSessionPolicy(ctx, politika(t, s), totp.PolicySevenDays); !errors.Is(err, ErrTOTPChanged) {
		t.Fatalf("TOTP kapalıyken: %v", err)
	}
	// Yalnız onay bekleyen kurulum TOTP'yi açmaz.
	if err := s.BeginTOTPEnrollment(ctx, sir1, simdi); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetSessionPolicy(ctx, politika(t, s), totp.PolicySevenDays); !errors.Is(err, ErrTOTPChanged) {
		t.Fatalf("kurulum beklerken: %v", err)
	}
	once := etkinlestir(t, s, sir1, 1)
	if _, err := s.SetSessionPolicy(ctx, politika(t, s), "forever"); err == nil {
		t.Fatal("bilinmeyen politika kabul edildi")
	}
	if st := politika(t, s); st.Generation != once || st.Policy != totp.PolicyEightHours {
		t.Fatalf("reddedilen istek durumu değiştirdi: %+v", st)
	}
}

// TestSetSessionPolicyNeedsTheSeenEnrollment: kod eski kurulumla doğrulandıysa
// seçenek yenisine yazılmaz. Kapatıp yeniden kurmak kuşağı başa aldığı için
// kuşak tek başına yetmez.
func TestSetSessionPolicyNeedsTheSeenEnrollment(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	etkinlestir(t, s, sir1, 1)
	eski := politika(t, s)
	if _, err := s.SetSessionPolicy(ctx, eski, totp.PolicyEightHours); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetSessionPolicy(ctx, eski, totp.PolicySevenDays); !errors.Is(err, ErrTOTPChanged) {
		t.Fatalf("eski kuşak: %v", err)
	}
	baska := politika(t, s)
	baska.TokenKey = jetonC
	if _, err := s.SetSessionPolicy(ctx, baska, totp.PolicySevenDays); !errors.Is(err, ErrTOTPChanged) {
		t.Fatalf("başka anahtar: %v", err)
	}
	if p := politika(t, s).Policy; p != totp.PolicyEightHours {
		t.Fatalf("seçenek değişti: %q", p)
	}
}

// TestConfirmTakesOnlyTheVerifiedSecret: A doğrulanırken B başlatılırsa B
// etkin olmaz; sahibinin telefonunda A var.
func TestConfirmTakesOnlyTheVerifiedSecret(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	if err := s.BeginTOTPEnrollment(ctx, sir2, simdi); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ConfirmTOTP(ctx, sir1, 1, jetonA, kurtarmaOzetleri(1), simdi); !errors.Is(err, ErrNoPendingEnrollment) {
		t.Fatalf("doğrulanmamış sır etkin oldu: %v", err)
	}
	if politika(t, s).Enabled() {
		t.Fatal("TOTP açıldı")
	}
}

func TestConfirmReturnsTheCurrentPolicy(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	etkinlestir(t, s, sir1, 1)
	if _, err := s.SetSessionPolicy(ctx, politika(t, s), totp.PolicySevenDays); err != nil {
		t.Fatal(err)
	}
	if err := s.BeginTOTPEnrollment(ctx, sir2, simdi); err != nil {
		t.Fatal(err)
	}
	if _, p, err := s.ConfirmTOTP(ctx, sir2, 2, jetonC, kurtarmaOzetleri(2), simdi); err != nil || p != totp.PolicySevenDays {
		t.Fatalf("%q %v", p, err)
	}
}
