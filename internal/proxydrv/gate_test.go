package proxydrv

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func korunanKume() RouteSet {
	set := sayilanKume()
	set.Routes[0].Gate = GateHash("parola")
	return set
}

func TestGateHash(t *testing.T) {
	if got := GateHash("parola"); !ValidGate(got) || got == GateHash("Parola") {
		t.Errorf("özet %q", got)
	}
	for _, bad := range []string{"", "parola", strings.ToUpper(GateHash("parola")), GateHash("parola") + "00", strings.Repeat("g", 64)} {
		if ValidGate(bad) {
			t.Errorf("%q kabul edildi", bad)
		}
	}
}

// Kapı vekilden önce durur, yalnız parolası olan uygulamada bulunur ve geri
// okununca aynı çıkar.
func TestGateHandlerRoundTrips(t *testing.T) {
	cfg, err := FixedConfig(korunanKume())
	if err != nil {
		t.Fatal(err)
	}
	routes := cfg.Apps.HTTP.Servers[serverName].Routes
	if !routes[0].Handle[0].Gated {
		t.Fatal("etkinlik kapıdan önce sayılıyor")
	}
	var order []string
	for _, h := range routes[0].Handle {
		order = append(order, h.Handler)
	}
	if !reflect.DeepEqual(order, []string{"kadran_traffic", "kadran_gate", "encode", "reverse_proxy"}) {
		t.Fatalf("sıra %v", order)
	}
	if h := routes[1].Handle; len(h) != 2 {
		t.Fatalf("parolasız uygulama korunuyor: %+v", h)
	}
	raw, _ := json.Marshal(cfg)
	live, err := decodeLive(raw)
	if err != nil {
		t.Fatal(err)
	}
	set, err := SafeRoutes(live)
	if err != nil || !reflect.DeepEqual(set, korunanKume()) {
		t.Fatalf("%+v, %v", set, err)
	}
	if raw, _ = json.Marshal(set.Routes[1]); strings.Contains(string(raw), "gate") {
		t.Fatalf("eski aracının tanımadığı alan: %s", raw)
	}
}

func TestFixedConfigRejectsABadGate(t *testing.T) {
	for _, gate := range []string{"x", "{env.HOME}", strings.ToUpper(GateHash("parola"))} {
		set := korunanKume()
		set.Routes[1].Gate = gate
		if _, err := FixedConfig(set); err == nil {
			t.Errorf("%q kabul edildi", gate)
		}
	}
}

func TestSafeRoutesRejectsATamperedGate(t *testing.T) {
	for name, change := range map[string]func(*Route){
		"kapıdan önce etkinlik": func(r *Route) { r.Handle[0].Gated = false },
		"boş özet":              func(r *Route) { r.Handle[1].SHA256 = "" },
		"vekilden sonra":        func(r *Route) { r.Handle = []Handler{r.Handle[0], r.Handle[2], r.Handle[3], r.Handle[1]} },
		"sayaçtan önce":         func(r *Route) { r.Handle[0], r.Handle[1] = r.Handle[1], r.Handle[0] },
		"iki kez":               func(r *Route) { r.Handle = append([]Handler{r.Handle[0], r.Handle[1]}, r.Handle[1:]...) },
		"fazladan alan":         func(r *Route) { r.Handle[1].Body = "{file./etc/passwd}" },
	} {
		cfg, err := FixedConfig(korunanKume())
		if err != nil {
			t.Fatal(err)
		}
		change(&cfg.Apps.HTTP.Servers[serverName].Routes[0])
		if _, err := SafeRoutes(cfg); err == nil {
			t.Errorf("%s: kabul edildi", name)
		}
	}
}

// Parolası düşmüş ya da değişmiş canlı rota "aynı" sayılmaz.
func TestMatchesSeesGateDrift(t *testing.T) {
	want, _ := FixedConfig(korunanKume())
	for _, gate := range []string{"", GateHash("eski")} {
		set := korunanKume()
		set.Routes[0].Gate = gate
		live, err := FixedConfig(set)
		if err != nil {
			t.Fatal(err)
		}
		if Matches(want, live) == nil {
			t.Errorf("%q farkı görülmedi", gate)
		}
		if ups := LiveUpstreams(live, "a.example.com"); len(ups) != 1 || ups[0].Dial != "172.18.0.2:80" {
			t.Errorf("canlı adresler %v", ups)
		}
	}
}

// build/caddy bu dosyayı gerçek Caddy'ye yükler.
func TestGateRouteMatchesTheSharedFile(t *testing.T) {
	cfg, err := FixedConfig(korunanKume())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.MarshalIndent(cfg.Apps.HTTP.Servers[serverName].Routes[0], "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/gate-route.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(want)) != string(raw) {
		t.Fatalf("testdata/gate-route.json güncel değil:\n%s", raw)
	}
}

func TestGateHashStaysOutOfErrors(t *testing.T) {
	hash := GateHash("parola")
	got := strings.Join(hideGate([]string{"10.0.0.2:3000", gatePrefix + hash}), " ")
	if strings.Contains(got, hash) || !strings.Contains(got, "10.0.0.2:3000") || !strings.Contains(got, "gate (hidden)") {
		t.Errorf("hata metni: %s", got)
	}
}
