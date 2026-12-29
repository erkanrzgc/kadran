package bridge

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/catalog"
)

func TestCatalogListsEveryRecipe(t *testing.T) {
	hs := newHarness(t, true)
	apps := hs.b.Catalog()
	if len(apps) != len(catalog.All()) || len(apps) == 0 {
		t.Fatalf("%d uygulama, katalogda %d", len(apps), len(catalog.All()))
	}
	for _, app := range apps {
		if app.ID == "" || app.Name == "" || app.MemoryMB == 0 || app.DiskMB < app.DownloadMB || len(app.Arch) == 0 || app.Login == "" {
			t.Errorf("eksik: %+v", app)
		}
	}
	// Arayüz listeleri boş dizi bekler, null değil; kaynak ve parola adı gitmez.
	raw, err := json.Marshal(apps)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"null", "sha256:", "PASSWORD", "docker"} {
		if strings.Contains(string(raw), `"`+bad) || bad == "null" && strings.Contains(string(raw), ":null") {
			t.Errorf("%q arayüze gidiyor", bad)
		}
	}
}

func TestCatalogOpensOnlyItsOwnSites(t *testing.T) {
	hs := newHarness(t, true)
	first := catalog.All()[0]
	for _, id := range []string{"", "https://example.org", "no-such-app", first.Site} {
		if err := hs.b.OpenCatalogSite(id); err == nil {
			t.Errorf("%q kabul edildi", id)
		}
	}
	if len(hs.h.opened) != 0 {
		t.Fatalf("tanınmayan kimlik site açtı: %v", hs.h.opened)
	}
	if err := hs.b.OpenCatalogSite(first.ID); err != nil || len(hs.h.opened) != 1 || hs.h.opened[0] != first.Site {
		t.Errorf("%v, açılan %v", err, hs.h.opened)
	}
}
