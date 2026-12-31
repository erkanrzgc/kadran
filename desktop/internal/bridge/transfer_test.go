package bridge

import (
	"encoding/json"
	"strings"
	"testing"
)

func savedServers(hs *harness, imported any) {
	hs.d.mu.Lock()
	defer hs.d.mu.Unlock()
	hs.d.results = map[string]any{
		"servers.list":   map[string]any{"servers": []any{map[string]any{"name": "hetzner", "target": "kadran-client@a", "provider": "hetzner", "admin": "root@a"}}},
		"servers.import": imported,
	}
}

func TestExportHoldsNoAdminTarget(t *testing.T) {
	hs := newHarness(t, true)
	savedServers(hs, nil)
	if saved, err := hs.b.ExportSettings(); err != nil || saved {
		t.Fatalf("vazgeçilen kayıt: %v %v", saved, err)
	}
	hs.h.saveFile = true
	if saved, err := hs.b.ExportSettings(); err != nil || !saved {
		t.Fatalf("%v %v", saved, err)
	}
	body := string(hs.h.file)
	if strings.Contains(body, "root@a") || strings.Contains(body, "admin") {
		t.Errorf("yönetici hedefi dosyada: %s", body)
	}
	file, err := parseTransfer(hs.h.file)
	if err != nil || len(file.Servers) != 1 || file.Servers[0] != (transferServer{"hetzner", "kadran-client@a", "hetzner"}) || file.Appearance == nil {
		t.Fatalf("%+v %v", file, err)
	}
}

func TestImportShowsThenApplies(t *testing.T) {
	hs := newHarness(t, true)
	server := func(name, target string) any { return map[string]any{"name": name, "target": target} }
	savedServers(hs, map[string]any{
		"servers":  []any{server("hetzner", "kadran-client@a"), server("hetzner (2)", "kadran-client@b")},
		"imported": 1, "skipped": []any{map[string]any{"target": "-oProxyCommand=x", "reason": "invalid target"}},
	})
	if _, err := hs.b.ImportSettings(true); err == nil {
		t.Fatal("gösterilmeden uygulandı")
	}
	if p, err := hs.b.ReadSettingsFile(); err != nil || !p.Cancelled {
		t.Fatalf("vazgeçilen seçim: %+v %v", p, err)
	}
	hs.h.file = []byte(`{"kind":"kadran-settings","version":1,"servers":[{"name":"hetzner","target":"kadran-client@b"},{"name":"x","target":"kadran-client@a"},{"name":"y","target":"-oProxyCommand=x"}],"appearance":{"version":2,"theme":"dark"}}`)
	p, err := hs.b.ReadSettingsFile()
	if err != nil || len(p.Added) != 1 || p.Added[0].Name != "hetzner (2)" || p.Known != 1 || len(p.Skipped) != 1 || !p.Appearance {
		t.Fatalf("%+v %v", p, err)
	}
	last := func() any { return hs.d.calls[len(hs.d.calls)-1].params["preview"] }
	if last() != true || hs.b.LoadAppearance().Appearance.Theme != "light" {
		t.Fatal("önizleme bir şeyi değiştirdi")
	}
	// Dosya seçildikten sonra değişse de gösterilen uygulanır.
	hs.h.file = []byte(`{}`)
	r, err := hs.b.ImportSettings(true)
	if err != nil || len(r.Servers) != 2 || r.Appearance == nil || r.Appearance.Theme != "dark" || last() != false {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := hs.b.ImportSettings(true); err == nil {
		t.Fatal("aynı dosya ikinci kez uygulandı")
	}
}

func TestImportCanLeaveAppearance(t *testing.T) {
	hs := newHarness(t, true)
	savedServers(hs, map[string]any{"servers": []any{}})
	hs.h.file = []byte(`{"kind":"kadran-settings","version":1,"servers":[],"appearance":{"version":2,"theme":"dark"}}`)
	hs.d.results["servers.list"] = map[string]any{"servers": []any{}}
	if _, err := hs.b.ReadSettingsFile(); err != nil {
		t.Fatal(err)
	}
	if r, err := hs.b.ImportSettings(false); err != nil || r.Appearance != nil || hs.b.LoadAppearance().Appearance.Theme != "light" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestForeignFileIsRefused(t *testing.T) {
	hs := newHarness(t, true)
	for raw, want := range map[string]string{
		`{"servers":[]}`: "not a Kadran settings file", `[]`: "not a Kadran settings file", `x`: "not a Kadran settings file",
		`{"kind":"kadran-settings","version":2}`: "newer Kadran",
	} {
		hs.h.file = json.RawMessage(raw)
		if _, err := hs.b.ReadSettingsFile(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", raw, err)
		}
	}
	if hs.d.count() != 0 {
		t.Error("yabancı dosya listeye ulaştı")
	}
}
