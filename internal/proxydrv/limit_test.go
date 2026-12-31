package proxydrv

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func sinirliKume() RouteSet {
	set := korunanKume()
	set.Routes[0].Limit = 60
	return set
}

func handlers(r Route) (names []string) {
	for _, h := range r.Handle {
		names = append(names, h.Handler)
	}
	return names
}

// Sınır parola kapısından önce durur: parola denemeleri de sayılır. Uyuyan
// uygulamada da kalır.
func TestLimitHandlerRoundTrips(t *testing.T) {
	asleep := sinirliKume()
	asleep.Routes[0].Upstreams, asleep.Routes[0].Asleep = nil, true
	for name, c := range map[string]struct {
		set   RouteSet
		order []string
	}{
		"uyanık": {sinirliKume(), []string{"kadran_traffic", "kadran_limit", "kadran_gate", "encode", "reverse_proxy"}},
		"uyuyan": {asleep, []string{"kadran_limit", "kadran_gate", "kadran_traffic", "static_response"}},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := FixedConfig(c.set)
			if err != nil {
				t.Fatal(err)
			}
			routes := cfg.Apps.HTTP.Servers[serverName].Routes
			if got := handlers(routes[0]); !reflect.DeepEqual(got, c.order) {
				t.Fatalf("sıra %v", got)
			}
			if got := handlers(routes[1]); len(got) != 2 {
				t.Fatalf("sınırsız uygulama: %v", got)
			}
			raw, _ := json.Marshal(cfg)
			live, err := decodeLive(raw)
			if err != nil {
				t.Fatal(err)
			}
			set, err := SafeRoutes(live)
			if err != nil || !reflect.DeepEqual(set, c.set) {
				t.Fatalf("%+v, %v", set, err)
			}
			if raw, _ = json.Marshal(set.Routes[1]); strings.Contains(string(raw), "limit") {
				t.Fatalf("eski aracının tanımadığı alan: %s", raw)
			}
		})
	}
}

func TestFixedConfigRejectsABadLimit(t *testing.T) {
	for _, n := range []uint32{1, MinRequestLimit - 1, MaxRequestLimit + 1} {
		set := sinirliKume()
		set.Routes[0].Limit = n
		if _, err := FixedConfig(set); err == nil {
			t.Errorf("%d kabul edildi", n)
		}
	}
	// Sayaç, uygulamanın trafik anahtarıyla tutulur.
	set := sinirliKume()
	set.Routes[0].Traffic = ""
	if _, err := FixedConfig(set); err == nil {
		t.Error("anahtarsız sınır kabul edildi")
	}
}

func TestSafeRoutesRejectsATamperedLimit(t *testing.T) {
	for name, change := range map[string]func(*Route){
		"sınırsız":         func(r *Route) { r.Handle[1].PerMinute = 0 },
		"başka sayaç":      func(r *Route) { r.Handle[1].Key = strings.Repeat("b", 32) },
		"kapıdan sonra":    func(r *Route) { r.Handle[1], r.Handle[2] = r.Handle[2], r.Handle[1] },
		"fazladan alan":    func(r *Route) { r.Handle[1].Body = "{file./etc/passwd}" },
		"sayaçtan önce":    func(r *Route) { r.Handle[0], r.Handle[1] = r.Handle[1], r.Handle[0] },
		"sınır iki kez":    func(r *Route) { r.Handle = append([]Handler{r.Handle[0], r.Handle[1]}, r.Handle[1:]...) },
		"vekilde de sınır": func(r *Route) { r.Handle[4].PerMinute = 60 },
	} {
		cfg, err := FixedConfig(sinirliKume())
		if err != nil {
			t.Fatal(err)
		}
		change(&cfg.Apps.HTTP.Servers[serverName].Routes[0])
		if _, err := SafeRoutes(cfg); err == nil {
			t.Errorf("%s: kabul edildi", name)
		}
	}
}

func TestMatchesSeesLimitDrift(t *testing.T) {
	want, _ := FixedConfig(sinirliKume())
	for _, n := range []uint32{0, 61} {
		set := sinirliKume()
		set.Routes[0].Limit = n
		live, err := FixedConfig(set)
		if err != nil {
			t.Fatal(err)
		}
		if Matches(want, live) == nil {
			t.Errorf("%d farkı görülmedi", n)
		}
		if ups := LiveUpstreams(live, "a.example.com"); len(ups) != 1 || ups[0].Dial != "172.18.0.2:80" {
			t.Errorf("canlı adresler %v", ups)
		}
	}
}

// build/caddy bu dosyayı gerçek Caddy'ye yükler.
func TestLimitRouteMatchesTheSharedFile(t *testing.T) {
	set := sinirliKume()
	set.Routes[0].Limit = MinRequestLimit
	cfg, err := FixedConfig(set)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.MarshalIndent(cfg.Apps.HTTP.Servers[serverName].Routes[0], "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/limit-route.json")
	if err != nil || strings.TrimSpace(string(want)) != string(raw) {
		t.Fatalf("testdata/limit-route.json güncel değil (%v):\n%s", err, raw)
	}
}
