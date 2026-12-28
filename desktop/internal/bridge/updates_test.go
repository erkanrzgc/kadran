package bridge

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestReleasePageOpensOnlyWhatWasRead(t *testing.T) {
	hs := newHarness(t, true)
	if _, err := hs.b.LatestRelease(); err == nil {
		t.Error("okuyucu yokken sürüm döndü")
	}
	tag, fail := "v0.25.0", error(nil)
	hs.b.deps.Release = func(context.Context) (string, error) { return tag, fail }
	if err := hs.b.OpenRelease(); err == nil || len(hs.h.opened) != 0 {
		t.Fatalf("okunmadan sayfa açıldı: %v, %v", err, hs.h.opened)
	}
	if got, err := hs.b.LatestRelease(); err != nil || got != tag {
		t.Fatalf("LatestRelease = %q, %v", got, err)
	}
	// Sonraki okuma düşerse bilinen sayfa yerinde kalır.
	tag, fail = "", errors.New("offline")
	if _, err := hs.b.LatestRelease(); !errors.Is(err, fail) {
		t.Errorf("hata kayboldu: %v", err)
	}
	for range 2 {
		if err := hs.b.OpenRelease(); err != nil {
			t.Fatal(err)
		}
	}
	// Çift tıklama tek sekme açar.
	want := []string{"https://github.com/erkanrzgc/kadran/releases/tag/v0.25.0"}
	if !slices.Equal(hs.h.opened, want) {
		t.Errorf("açılan %v, beklenen %v", hs.h.opened, want)
	}
}
