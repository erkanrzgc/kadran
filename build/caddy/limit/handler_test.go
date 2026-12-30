package limit

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

const key = "0123456789abcdef0123456789abcdef"

func handler(t *testing.T, key string, perMinute uint32) *Handler {
	t.Helper()
	h := &Handler{Key: key, PerMinute: perMinute}
	if err := h.Provision(caddy.Context{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Cleanup() })
	return h
}

// visit, isteğin uygulamaya ulaşıp ulaşmadığını ve yanıtı döner.
func visit(t *testing.T, h *Handler, remote string, cf ...string) (bool, *httptest.ResponseRecorder) {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "https://a.example.com/x", nil)
	r.RemoteAddr = remote
	r.Header["Cf-Connecting-Ip"] = cf
	r.Header.Set("X-Forwarded-For", "198.51.100."+strconv.Itoa(len(cf)))
	w, reached := httptest.NewRecorder(), false
	if err := h.ServeHTTP(w, r, caddyhttp.HandlerFunc(func(http.ResponseWriter, *http.Request) error { reached = true; return nil })); err != nil {
		t.Fatal(err)
	}
	return reached, w
}

func TestLimitStopsOnlyTheBusyVisitor(t *testing.T) {
	h := handler(t, key, 3)
	for i := range 3 {
		if ok, _ := visit(t, h, "203.0.113.7:1000"); !ok {
			t.Fatalf("%d. istek durdu", i+1)
		}
	}
	// Başka kapıdan gelen aynı adres aynı ziyaretçidir.
	ok, resp := visit(t, h, "203.0.113.7:2000")
	if ok || resp.Code != http.StatusTooManyRequests || resp.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("uygulamaya ulaştı %t, durum %d, %v", ok, resp.Code, resp.Header())
	}
	if n, err := strconv.Atoi(resp.Header().Get("Retry-After")); err != nil || n < 1 || n > 120 {
		t.Errorf("Retry-After %q", resp.Header().Get("Retry-After"))
	}
	if ok, _ := visit(t, h, "203.0.113.8:1000"); !ok {
		t.Error("başka ziyaretçi de durdu")
	}
}

// Cloudflare'in arkasında bütün ziyaretçiler onun adresiyle bağlanır; başlığa
// yalnız o adreslerden gelince güvenilir.
func TestVisitorAddress(t *testing.T) {
	for name, c := range map[string]struct {
		remote string
		cf     []string
		want   string
	}{
		"doğrudan":              {"203.0.113.7:1", nil, "203.0.113.7/32"},
		"uydurma başlık":        {"203.0.113.7:1", []string{"192.0.2.1"}, "203.0.113.7/32"},
		"cloudflare":            {"104.16.0.1:1", []string{"192.0.2.1"}, "192.0.2.1/32"},
		"cloudflare v6":         {"[2606:4700::1]:1", []string{"2001:db8:1:2:3::4"}, "2001:db8:1:2::/64"},
		"cloudflare başlıksız":  {"104.16.0.1:1", nil, "104.16.0.1/32"},
		"cloudflare bozuk":      {"104.16.0.1:1", []string{"x"}, "104.16.0.1/32"},
		"cloudflare iki başlık": {"104.16.0.1:1", []string{"192.0.2.1", "192.0.2.2"}, "104.16.0.1/32"},
		"eşlenmiş v4":           {"[::ffff:203.0.113.7]:1", nil, "203.0.113.7/32"},
		"v6 ağı":                {"[2001:db8:1:2:ffff::9%eth0]:1", nil, "2001:db8:1:2::/64"},
	} {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = c.remote
			r.Header["Cf-Connecting-Ip"] = c.cf
			if got, ok := visitor(r); !ok || got.String() != c.want {
				t.Errorf("%v %t, beklenen %s", got, ok, c.want)
			}
		})
	}
}

// Dakika başında sayaç sıfırlansaydı iki dakikanın sınırında iki katı geçerdi.
func TestWindowSlides(t *testing.T) {
	c, ip := &counter{}, mustVisitor(t, "203.0.113.7:1")
	start := time.Unix(600, 0) // dakika başı
	count := func(at time.Time, tries int) (passed int) {
		for range tries {
			if ok, _ := c.allow(ip, 60, at); ok {
				passed++
			}
		}
		return passed
	}
	if n := count(start.Add(59*time.Second), 100); n != 60 {
		t.Fatalf("ilk dakika %d", n)
	}
	if n := count(start.Add(61*time.Second), 100); n > 2 {
		t.Errorf("dakika dönünce hemen %d istek daha geçti", n)
	}
	if n := count(start.Add(90*time.Second), 100); n < 25 || n > 31 {
		t.Errorf("yarım dakika sonra %d", n)
	}
	if n := count(start.Add(5*time.Minute), 100); n != 60 {
		t.Errorf("uzun aradan sonra %d", n)
	}
	// Saat geri alınırsa ziyaretçi kilitli kalmaz.
	if n := count(start.Add(-time.Hour), 100); n != 60 {
		t.Errorf("saat geri alınınca %d", n)
	}
}

// Söylenen süre kadar bekleyen geçer.
func TestRetryAfterIsEnough(t *testing.T) {
	for _, limit := range []uint32{30, 60, 1000} {
		for _, second := range []int{0, 1, 30, 59} {
			c, ip := &counter{}, mustVisitor(t, "203.0.113.7:1")
			at := time.Unix(6000+int64(second), 0)
			for range limit {
				c.allow(ip, limit, at)
			}
			ok, wait := c.allow(ip, limit, at)
			if ok || wait < time.Second || wait > 2*time.Minute {
				t.Fatalf("sınır %d, sn %d: %t %v", limit, second, ok, wait)
			}
			if ok, again := c.allow(ip, limit, at.Add(wait)); !ok {
				t.Errorf("sınır %d, sn %d: %v beklendi, %v daha isteniyor", limit, second, wait, again)
			}
		}
	}
}

// Çok sayıda adresle gelen biri belleği dolduramaz.
func TestCounterIsBounded(t *testing.T) {
	c, at := &counter{}, time.Unix(600, 0)
	for i := range maxVisitors + 500 {
		remote := "10." + strconv.Itoa(i>>16) + "." + strconv.Itoa(i>>8&255) + "." + strconv.Itoa(i&255) + ":1"
		if ok, _ := c.allow(mustVisitor(t, remote), 1, at); !ok {
			t.Fatal("yeni adres durdu")
		}
	}
	if len(c.now) > maxVisitors {
		t.Errorf("%d adres tutuluyor", len(c.now))
	}
	if ok, _ := c.allow(mustVisitor(t, "10.0.0.1:1"), 1, at); ok {
		t.Error("sayılan adres tablo dolunca serbest kaldı")
	}
}

// Dağıtım yeni yapılandırma yükler; sayılar sıfırlanmaz.
func TestReloadKeepsTheCounts(t *testing.T) {
	first := &Handler{Key: strings.Repeat("a", 32), PerMinute: 1}
	if err := first.Provision(caddy.Context{}); err != nil {
		t.Fatal(err)
	}
	visit(t, first, "203.0.113.7:1")
	second := handler(t, first.Key, 1)
	if err := first.Cleanup(); err != nil {
		t.Fatal(err)
	}
	if ok, _ := visit(t, second, "203.0.113.7:1"); ok {
		t.Error("yeniden yükleme sayacı sıfırladı")
	}
	if ok, _ := visit(t, handler(t, strings.Repeat("b", 32), 1), "203.0.113.7:1"); !ok {
		t.Error("uygulamalar aynı sayacı paylaşıyor")
	}
}

func TestProvisionRefusesBadSettings(t *testing.T) {
	for _, h := range []*Handler{{Key: key}, {Key: "x", PerMinute: 60}, {PerMinute: 60}} {
		if err := h.Provision(caddy.Context{}); err == nil {
			t.Errorf("%+v kabul edildi", h)
		}
		if err := h.Cleanup(); err != nil {
			t.Errorf("kurulmayan işleyicinin temizliği: %v", err)
		}
	}
}

func mustVisitor(t *testing.T, remote string) netip.Prefix {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = remote
	ip, ok := visitor(r)
	if !ok {
		t.Fatal(remote)
	}
	return ip
}
