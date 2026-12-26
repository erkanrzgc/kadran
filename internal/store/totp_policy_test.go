package store

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/erkanrzgc/kadran/internal/totp"
)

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
	gen, err := s.SetSessionPolicy(ctx, totp.PolicySevenDays)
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
	if _, err := s.SetSessionPolicy(ctx, totp.PolicySevenDays); err != nil {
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
	if _, err := s.SetSessionPolicy(ctx, totp.PolicySevenDays); !errors.Is(err, ErrTOTPDisabled) {
		t.Fatalf("TOTP kapalıyken: %v", err)
	}
	// Yalnız onay bekleyen kurulum TOTP'yi açmaz.
	if err := s.BeginTOTPEnrollment(ctx, sir1, simdi); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetSessionPolicy(ctx, totp.PolicySevenDays); !errors.Is(err, ErrTOTPDisabled) {
		t.Fatalf("kurulum beklerken: %v", err)
	}
	once := etkinlestir(t, s, sir1, 1)
	if _, err := s.SetSessionPolicy(ctx, "forever"); err == nil {
		t.Fatal("bilinmeyen politika kabul edildi")
	}
	if st := politika(t, s); st.Generation != once || st.Policy != totp.PolicyEightHours {
		t.Fatalf("reddedilen istek durumu değiştirdi: %+v", st)
	}
}
