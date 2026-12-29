package bridge

import (
	"encoding/json"
	"slices"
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
		recipe, _ := catalog.Find(app.ID)
		for host, arch := range map[string]string{"x86_64": "amd64", "aarch64": "arm64"} {
			// Parçalardan biri o işlemcide yoksa uygulama da kurulamaz.
			want := slices.Contains(recipe.Pin.Arch, arch)
			for _, part := range recipe.Parts {
				want = want && slices.Contains(part.Pin.Arch, arch)
			}
			if slices.Contains(app.Arch, host) != want {
				t.Errorf("%s: %s istenen %v, giden %v, tarif %v", app.ID, host, want, app.Arch, recipe.Pin.Arch)
				break
			}
		}
		if app.ID == "" || app.Name == "" || app.MemoryMB == 0 || app.DiskMB < app.DownloadMB || len(app.Arch) == 0 || app.Login == "" {
			t.Errorf("eksik: %+v", app)
		}
	}
	// Arayüz listeleri boş dizi bekler, null değil; kaynak ve parola adı gitmez.
	raw, err := json.Marshal(apps)
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Login     string
		Protected *bool
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		want := row.Login == "none" || row.Login == "signup" || row.Login == "default"
		if row.Protected == nil || *row.Protected != want {
			t.Fatalf("%s: koruma bilgisi yanlış", row.Login)
		}
	}
	for _, bad := range []string{"null", "sha256:", "PASSWORD", "dockerfile"} {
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
