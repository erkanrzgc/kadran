package proxydrv

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func bakimKumesi() RouteSet {
	return RouteSet{Routes: []ProxyRoute{
		{Domain: "a.example.com", Gate: GateHash("parola"), Maintenance: &SitePage{Title: "Bakım <1>", Text: `{env.PATH} "ve" \{file./etc/passwd\}`}},
		{Domain: "b.example.com", Upstreams: []ProxyUpstream{{IP: "172.17.0.2", Port: 80}}, Traffic: anahtarB, Error: &SitePage{Title: "Kapalı", Text: "Birazdan & sonra"}},
		{Domain: "c.example.com", Upstreams: []ProxyUpstream{{IP: "172.17.0.3", Port: 80}}, Traffic: anahtarA},
	}}
}

func TestSitePagesRoundTrip(t *testing.T) {
	set := bakimKumesi()
	cfg, err := FixedConfig(set)
	if err != nil {
		t.Fatal(err)
	}
	srv := cfg.Apps.HTTP.Servers[serverName]
	h := srv.Routes[0].Handle
	if len(h) != 2 || h[0].Handler != gateHandler || h[1].StatusCode != 503 || h[1].Headers["Retry-After"][0] != "120" {
		t.Fatalf("bakım rotası %+v", h)
	}
	// Yer tutucu yalnız süslü ayraçla yazılır: gövdede hiç yok.
	for _, body := range []string{h[1].Body, srv.Errors.Routes[0].Handle[0].Body} {
		if strings.ContainsAny(body, "{}") {
			t.Errorf("gövdede süslü ayraç: %s", body)
		}
	}
	if len(srv.Errors.Routes) != 1 || srv.Errors.Routes[0].Match[0].Host[0] != "b.example.com" {
		t.Fatalf("hata rotaları %+v", srv.Errors)
	}
	if got, err := SafeRoutes(cfg); err != nil || !reflect.DeepEqual(got, set) {
		t.Fatalf("%+v, %v", got, err)
	}
}

// Metin sayfada metin kalır: etiket de yer tutucu da çalışmaz.
func TestPageTextIsNeverMarkup(t *testing.T) {
	const evil = `<script>x</script>"&{env.HOME}`
	page := SitePage{Title: evil, Text: evil}
	h := page.handler("30")
	if strings.Contains(h.Body, "<script") || strings.ContainsAny(h.Body, "{}") {
		t.Errorf("metin sayfada çalışıyor: %s", h.Body)
	}
	if got, ok := pageOf(h); !ok || *got != page {
		t.Errorf("metin geri okunmadı: %+v", got)
	}
}

// Sayfası olmayan küme bugünkü yapılandırmayı bayt bayt üretir: yükseltme
// çalışan siteleri yeniden yükletmez.
func TestNoPagesChangeNothing(t *testing.T) {
	cfg, err := FixedConfig(sayilanKume())
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(cfg)
	wire, _ := json.Marshal(sayilanKume())
	if strings.Contains(string(raw), `"errors"`) || strings.Contains(string(wire), "maintenance") || strings.Contains(string(wire), `"error"`) {
		t.Errorf("%s\n%s", raw, wire)
	}
}

func TestSitePagesAreRefused(t *testing.T) {
	page := func(title, text string) *SitePage { return &SitePage{Title: title, Text: text} }
	up := []ProxyUpstream{{IP: "172.17.0.2", Port: 80}}
	for name, r := range map[string]ProxyRoute{
		"başlıksız":            {Maintenance: page("", "x")},
		"uzun başlık":          {Maintenance: page(strings.Repeat("ş", MaxPageTitle+1), "")},
		"uzun metin":           {Upstreams: up, Error: page("x", strings.Repeat("a", MaxPageText+1))},
		"satır sonu":           {Maintenance: page("a\nb", "")},
		"yön değiştiren harf":  {Maintenance: page("a\u202eb", "")},
		"bozuk metin":          {Maintenance: page("a\xff", "")},
		"bakımda hedef":        {Upstreams: up, Maintenance: page("x", "")},
		"bakımda sayaç":        {Traffic: anahtarA, Maintenance: page("x", "")},
		"bakımda uyku":         {Traffic: anahtarA, Asleep: true, Maintenance: page("x", "")},
		"bakımda hata sayfası": {Maintenance: page("x", ""), Error: page("x", "")},
		"uykuda hata sayfası":  {Traffic: anahtarA, Asleep: true, Error: page("x", "")},
	} {
		r.Domain = "a.example.com"
		if _, err := FixedConfig(RouteSet{Routes: []ProxyRoute{r}}); err == nil {
			t.Errorf("%s kabul edildi", name)
		}
	}
	if _, err := FixedConfig(RouteSet{Routes: []ProxyRoute{{Domain: "a.example.com", Maintenance: page(strings.Repeat("ş", MaxPageTitle), "")}}}); err != nil {
		t.Errorf("sınırdaki başlık: %v", err)
	}
}

func TestForgedPagesAreUnsafe(t *testing.T) {
	for name, forge := range map[string]func(*HTTPServer){
		"serbest bakım gövdesi": func(s *HTTPServer) { s.Routes[0].Handle[1].Body = "{file./etc/passwd}" },
		"gövdeye eklenen":       func(s *HTTPServer) { s.Routes[0].Handle[1].Body += "{env.PATH}" },
		"başka durum kodu":      func(s *HTTPServer) { s.Errors.Routes[0].Handle[0].StatusCode = 200 },
		"yabancı hata rotası":   func(s *HTTPServer) { s.Errors.Routes[0].Match[0].Host[0] = "x.example.com" },
		"hatada vekil":          func(s *HTTPServer) { s.Errors.Routes[0].Handle[0] = s.Routes[1].Handle[2] },
		"boş hata listesi":      func(s *HTTPServer) { s.Errors.Routes = nil },
	} {
		cfg, err := FixedConfig(bakimKumesi())
		if err != nil {
			t.Fatal(err)
		}
		forge(cfg.Apps.HTTP.Servers[serverName])
		if _, err := SafeRoutes(cfg); err == nil {
			t.Errorf("%s kabul edildi", name)
		}
	}
}

// Metnin değişmesi de canlıda aranır: yüklenmeyen sayfa "tamam" sayılmaz.
func TestPageChangesAreSeen(t *testing.T) {
	want, _ := FixedConfig(bakimKumesi())
	for name, change := range map[string]func(*RouteSet){
		"bakım metni": func(s *RouteSet) { s.Routes[0].Maintenance.Text = "başka" },
		"hata metni":  func(s *RouteSet) { s.Routes[1].Error.Title = "başka" },
		"hata yok":    func(s *RouteSet) { s.Routes[1].Error = nil },
	} {
		set := bakimKumesi()
		change(&set)
		live, err := FixedConfig(set)
		if err != nil {
			t.Fatal(err)
		}
		if Matches(want, live) == nil {
			t.Errorf("%s fark edilmedi", name)
		}
	}
	if up := LiveUpstreams(want, "a.example.com"); len(up) != 0 {
		t.Errorf("bakımdaki rotadan hedef çıktı: %v", up)
	}
}

func TestPagesMatchTheSharedFile(t *testing.T) {
	cfg, err := FixedConfig(bakimKumesi())
	if err != nil {
		t.Fatal(err)
	}
	srv := cfg.Apps.HTTP.Servers[serverName]
	raw, err := json.MarshalIndent(map[string]any{"routes": srv.Routes[:2], "errors": srv.Errors}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/pages-server.json")
	if err != nil || strings.TrimSpace(string(want)) != string(raw) {
		t.Fatalf("testdata/pages-server.json güncel değil (%v):\n%s", err, raw)
	}
}
