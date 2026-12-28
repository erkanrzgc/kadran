package totp

import (
	"testing"
	"time"
)

func TestPolicyLifetime(t *testing.T) {
	for p, want := range map[Policy]time.Duration{
		PolicyEightHours: 8 * time.Hour,
		PolicySevenDays:  7 * 24 * time.Hour,
		// Okunamayan değer en dar süreye düşer, en genişe değil.
		"":        8 * time.Hour,
		"forever": 8 * time.Hour,
	} {
		if got := p.Lifetime(); got != want {
			t.Errorf("%q: %v, beklenen %v", p, got, want)
		}
	}
}

func TestPolicyValid(t *testing.T) {
	if !PolicyEightHours.Valid() || !PolicySevenDays.Valid() || Policy("").Valid() || Policy("forever").Valid() {
		t.Fatal("geçerli politika kümesi değişti")
	}
}
