package bridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Yardım sayfası yalnız sabit adresleri açar; arayüz adres değil konu yollar.
func TestHelpOpensOnlyKnownPages(t *testing.T) {
	hs := newHarness(t, true)
	now := time.Unix(1_700_000_000, 0)
	hs.b.deps.Now = func() time.Time { return now }
	for _, topic := range []string{"", "Domains", "https://example.org", "../domains", "domains "} {
		if err := hs.b.OpenHelp(topic); err == nil {
			t.Errorf("%q kabul edildi", topic)
		}
	}
	if len(hs.h.opened) != 0 {
		t.Fatalf("tanınmayan konu açıldı: %v", hs.h.opened)
	}
	for topic, page := range helpPages {
		now = now.Add(time.Minute)
		if err := hs.b.OpenHelp(topic); err != nil {
			t.Fatal(err)
		}
		if got := hs.h.opened[len(hs.h.opened)-1]; got != page || !strings.HasPrefix(got, "https://github.com/erkanrzgc/kadran/") {
			t.Errorf("%s → %s", topic, got)
		}
	}
	// Çift tıklama tek sekme açar.
	before := len(hs.h.opened)
	now = now.Add(time.Minute)
	for range 2 {
		if err := hs.b.OpenHelp("domains"); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(hs.h.opened) - before; got != 1 {
		t.Errorf("çift tıklama %d sekme açtı", got)
	}
}

// Rehber ve form bu depoda duruyor: adı değişen dosya kırık bağlantı bırakır.
func TestHelpPagesExist(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	for topic, page := range helpPages {
		var file string
		if _, rest, ok := strings.Cut(page, "/blob/main/"); ok {
			file = rest
		} else if _, form, ok := strings.Cut(page, "?template="); ok {
			file = ".github/ISSUE_TEMPLATE/" + form
		} else {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(file))); err != nil {
			t.Errorf("%s: %v", topic, err)
		}
	}
}
