package proxydrv

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	anahtarA = "0123456789abcdef0123456789abcdef"
	anahtarB = "fedcba9876543210fedcba9876543210"
)

func sayilanKume() RouteSet {
	return RouteSet{Routes: []ProxyRoute{
		{Domain: "a.example.com", Upstreams: []ProxyUpstream{{IP: "172.18.0.2", Port: 80}}, Traffic: anahtarA},
		{Domain: "b.example.com", Upstreams: []ProxyUpstream{{IP: "172.18.0.3", Port: 80}}},
	}}
}

func TestTrafficKeyBelongsToOneAppRecord(t *testing.T) {
	at := time.Unix(1_800_000_000, 0)
	key := TrafficKey("blog", at)
	if !validTrafficKey(key) || key != TrafficKey("blog", at) {
		t.Fatalf("anahtar %q", key)
	}
	if key == TrafficKey("blog", at.Add(time.Millisecond)) || key == TrafficKey("shop", at) {
		t.Fatal("başka uygulama aynı sayaçları okur")
	}
}

// Sayaç en önde durur ve yalnız anahtarı olan uygulamada bulunur; küme geri
// okununca aynı çıkar.
func TestTrafficHandlerRoundTrips(t *testing.T) {
	cfg, err := FixedConfig(sayilanKume())
	if err != nil {
		t.Fatal(err)
	}
	routes := cfg.Apps.HTTP.Servers[serverName].Routes
	if h := routes[0].Handle; len(h) != 3 || !reflect.DeepEqual(h[0], Handler{Handler: "kadran_traffic", Key: anahtarA}) || h[1].Handler != "encode" || h[2].Handler != "reverse_proxy" {
		t.Fatalf("işleyiciler %+v", h)
	}
	if h := routes[1].Handle; len(h) != 2 {
		t.Fatalf("anahtarsız uygulama sayılıyor: %+v", h)
	}
	raw, _ := json.Marshal(cfg)
	live, err := decodeLive(raw)
	if err != nil {
		t.Fatal(err)
	}
	set, err := SafeRoutes(live)
	if err != nil || !reflect.DeepEqual(set, sayilanKume()) {
		t.Fatalf("%+v, %v", set, err)
	}
	raw, _ = json.Marshal(set.Routes[1])
	if strings.Contains(string(raw), "traffic") {
		t.Fatalf("eski aracının tanımadığı alan: %s", raw)
	}
}

func TestFixedConfigRejectsBadTrafficKeys(t *testing.T) {
	for _, key := range []string{"x", strings.ToUpper(anahtarB), anahtarA + "00", "{env.HOME}aaaaaaaaaaaaaaaaaaaaaa"} {
		set := sayilanKume()
		set.Routes[1].Traffic = key
		if _, err := FixedConfig(set); err == nil {
			t.Errorf("%q kabul edildi", key)
		}
	}
	set := sayilanKume()
	set.Routes[1].Traffic = anahtarA
	if _, err := FixedConfig(set); err == nil {
		t.Error("iki uygulama aynı sayaca yazıyor")
	}
}

func TestSafeRoutesRejectsTamperedTraffic(t *testing.T) {
	for name, change := range map[string]func(*Route){
		"boş anahtar":   func(r *Route) { r.Handle[0].Key = "" },
		"sona taşınmış": func(r *Route) { r.Handle = []Handler{r.Handle[1], r.Handle[2], r.Handle[0]} },
		"iki kez":       func(r *Route) { r.Handle = append([]Handler{r.Handle[0]}, r.Handle...) },
		"fazladan alan": func(r *Route) { r.Handle[0].Body = "{file./etc/passwd}" },
		"encode'da":     func(r *Route) { r.Handle[1].Key = anahtarB },
		"vekil olmadan": func(r *Route) { r.Handle = r.Handle[:2] },
	} {
		cfg, err := FixedConfig(sayilanKume())
		if err != nil {
			t.Fatal(err)
		}
		change(&cfg.Apps.HTTP.Servers[serverName].Routes[0])
		if _, err := SafeRoutes(cfg); err == nil {
			t.Errorf("%s: kabul edildi", name)
		}
	}
}

// Anahtarı farklı ya da eksik canlı rota "aynı" sayılmaz; onarım yeniden yükler.
func TestMatchesSeesTrafficDrift(t *testing.T) {
	want, _ := FixedConfig(sayilanKume())
	for _, key := range []string{"", anahtarB} {
		set := sayilanKume()
		set.Routes[0].Traffic = key
		live, err := FixedConfig(set)
		if err != nil {
			t.Fatal(err)
		}
		if Matches(want, live) == nil {
			t.Errorf("%q farkı görülmedi", key)
		}
		if ups := LiveUpstreams(live, "a.example.com"); len(ups) != 1 || ups[0].Dial != "172.18.0.2:80" {
			t.Errorf("canlı adresler %v", ups)
		}
	}
}

// Ziyaretçinin adresi ve sorgu metni Caddy'nin günlüğüne girmez; süzgeci
// olmayan canlı yapılandırma güvenli sayılmaz.
func TestRequestDetailsStayOutOfTheLog(t *testing.T) {
	cfg, _ := FixedConfig(sayilanKume())
	raw, _ := json.Marshal(cfg.Logging)
	const want = `{"logs":{"default":{"level":"INFO","encoder":{"format":"filter","wrap":{"format":"kadran"},"fields":{"request":{"filter":"delete"},"uri":{"filter":"delete"},"user_agent":{"filter":"delete"}}}}}}`
	if string(raw) != want {
		t.Fatalf("günlük ayarı %s", raw)
	}
	cfg.Logging.Logs["default"] = LogConfig{Level: "INFO"}
	if _, err := SafeRoutes(cfg); err == nil {
		t.Fatal("süzgeçsiz günlük kabul edildi")
	}
}

// build/caddy bu dosyayı gerçek Caddy'ye yükler.
func TestTrafficRouteMatchesTheSharedFile(t *testing.T) {
	cfg, err := FixedConfig(sayilanKume())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.MarshalIndent(cfg.Apps.HTTP.Servers[serverName].Routes[0], "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/traffic-route.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(want)) != string(raw) {
		t.Fatalf("testdata/traffic-route.json güncel değil:\n%s", raw)
	}
}

func sharedReport(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/traffic-report.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// Dosyayı Caddy modülünün testi üretir ve denetler: şekil ayrışırsa biri düşer.
func TestTrafficReportFromTheModuleIsRead(t *testing.T) {
	got, err := decodeTraffic([]byte(sharedReport(t)), "", true)
	if err != nil {
		t.Fatal(err)
	}
	if got.At != 1_800_000_004_000 || got.Requests[56] != 3 || got.Errors[56] != 1 || got.Requests[59] != 0 || got.Streams != 1 || got.Timed != 2 || got.AvgMicro != 20000 || got.P95Micro <= 0 {
		t.Fatalf("%+v", got)
	}
	if !reflect.DeepEqual(got.Codes, []TrafficCode{{200, 2}, {502, 1}}) || !reflect.DeepEqual(got.Pages, []TrafficPage{{anahtarA, "/orders/{id}", 1}}) ||
		!reflect.DeepEqual(got.Visitors, []TrafficVisitor{{anahtarA, "203.0.113.7", 3, 1_800_000_000}}) || !reflect.DeepEqual(got.Apps, []TrafficApp{{anahtarA, 3, 1}}) {
		t.Fatalf("%+v", got)
	}
}

func TestTrafficReportIsBounded(t *testing.T) {
	good := sharedReport(t)
	change := func(old, new string) string {
		if !strings.Contains(good, old) {
			t.Fatalf("dosyada %q yok", old)
		}
		return strings.Replace(good, old, new, 1)
	}
	for name, raw := range map[string]string{
		"tanınmayan alan":              change(`"streams"`, `"user_agent": "x", "streams"`),
		"ikinci belge":                 good + "{}",
		"kısa dizi":                    change("\"requests\": [\n    0,", `"requests": [`),
		"kısa hata dizisi":             change("\"errors\": [\n    0,", `"errors": [`),
		"istekten çok hata":            change("\"errors\": [\n    0,", `"errors": [1,`),
		"uygulamada istekten çok hata": change(`"errors": 1`, `"errors": 4`),
		"adres değil":                  change("203.0.113.7", "evil.example"),
		"bölgeli adres":                change("203.0.113.7", "fe80::1%eth0"),
		"kötü yol":                     change("/orders/{id}", "/a\\u202eb"),
		"kök olmayan yol":              change("/orders/{id}", "orders"),
		"uzun yol":                     change("/orders/{id}", "/"+strings.Repeat("a", 64)),
		"kötü anahtar":                 change(anahtarA, "x"),
		"kötü kod":                     change(`"code": 502`, `"code": 70000`),
		"eksi süre":                    change(`"avg_us": 20000`, `"avg_us": -1`),
		"boy":                          good + strings.Repeat(" ", 64<<10),
		"boş":                          "",
	} {
		_, err := decodeTraffic([]byte(raw), "", true)
		if err == nil {
			t.Errorf("%s: kabul edildi", name)
		} else if strings.Contains(err.Error(), "203.0.113.7") || strings.Contains(err.Error(), "evil") {
			t.Errorf("%s: hata içerik taşıyor: %v", name, err)
		}
	}
	for name, list := range map[string]struct {
		row  string
		have int // dosyada kaç satır var
		most int
	}{
		"codes":    {`{"code": 200, "count": 1}`, 2, 20},
		"pages":    {`{"key": "` + anahtarA + `", "path": "/", "count": 1}`, 1, 10},
		"visitors": {`{"key": "` + anahtarA + `", "ip": "203.0.113.8", "count": 1, "seen": 1}`, 1, 50},
		"apps":     {`{"key": "` + anahtarA + `", "count": 1, "errors": 0}`, 1, 50},
	} {
		rows := func(n int) []byte {
			return []byte(change(`"`+name+`": [`, `"`+name+`": [`+strings.Repeat(list.row+",", n-list.have)))
		}
		if _, err := decodeTraffic(rows(list.most), "", true); err != nil {
			t.Errorf("%s: sınırdaki liste reddedildi: %v", name, err)
		}
		if _, err := decodeTraffic(rows(list.most+1), "", true); err == nil {
			t.Errorf("%s: sınırsız liste kabul edildi", name)
		}
	}
	if _, err := decodeTraffic([]byte(good), "", false); err == nil {
		t.Error("istenmeyen ziyaretçi adresleri kabul edildi")
	}
	if _, err := decodeTraffic([]byte(good), anahtarB, true); err == nil {
		t.Error("başka uygulamanın satırları kabul edildi")
	}
	if _, err := decodeTraffic([]byte(good), anahtarA, true); err != nil {
		t.Error(err)
	}
}

func TestTrafficAsksOnlyTheFixedAddress(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		_, _ = io.WriteString(w, sharedReport(t))
	}))
	defer srv.Close()
	for _, admin := range []bool{true, false} {
		c := &Client{http: srv.Client(), admin: admin}
		c.http.Transport = &rewriteTransport{base: http.DefaultTransport, url: srv.URL}
		if _, err := c.Traffic(context.Background(), anahtarA, true); err != nil {
			t.Fatal(err)
		}
		// Adres istenmediyse gelen adresli özet geçmez.
		if _, err := c.Traffic(context.Background(), "", false); err == nil {
			t.Fatal("istenmeyen adresler geçti")
		}
	}
	// Ele geçirilmiş Caddy hata yanıtına adres koysa da metin çağırana ulaşmaz.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"203.0.113.7 token"}`)
	}))
	defer bad.Close()
	for _, admin := range []bool{true, false} {
		c := &Client{http: &http.Client{Transport: &rewriteTransport{base: http.DefaultTransport, url: bad.URL}}, admin: admin}
		if _, err := c.Traffic(context.Background(), "", true); err == nil || strings.Contains(err.Error(), "203.0.113.7") || !strings.Contains(err.Error(), "500") {
			t.Fatalf("hata metni: %v", err)
		}
	}
	want := []string{"GET /kadran/traffic?ips=1&key=" + anahtarA, "GET /kadran/traffic", "GET /v1/traffic?ips=1&key=" + anahtarA, "GET /v1/traffic"}
	if !reflect.DeepEqual(asked, want) {
		t.Fatalf("sorgular %q", asked)
	}
}
