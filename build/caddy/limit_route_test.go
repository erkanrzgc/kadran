package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/erkanrzgc/kadran/build/caddy/traffic"
)

// Kadran'ın ürettiği sınırlı rota GERÇEK Caddy'de: 30 istek geçer, sonrası 429
// alır ve uygulamaya ulaşmaz. Yeni yapılandırma yüklemek sayacı sıfırlamaz.
func TestLimitRouteFromKadranInRealCaddy(t *testing.T) {
	reached := 0
	app := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached++ }))
	defer app.Close()
	raw, err := os.ReadFile("../../internal/proxydrv/testdata/limit-route.json")
	if err != nil {
		t.Fatal(err)
	}
	route := strings.Replace(string(raw), "172.18.0.2:80", strings.TrimPrefix(app.URL, "http://"), 1)
	addr := freeAddr(t)
	load := func(extra string) {
		t.Helper()
		cfg := fmt.Sprintf(`{"admin":{"disabled":true,"config":{"persist":false}},"apps":{"http":{"servers":{"kadran":{"listen":[%q],"automatic_https":{"disable":true},"routes":[%s%s]}}}}}`, addr, route, extra)
		if err := caddy.Load([]byte(cfg), true); err != nil {
			t.Fatal(err)
		}
	}
	load("")
	t.Cleanup(func() { _ = caddy.Stop() })
	get := func(password string) (int, string, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, "http://"+addr+"/x", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "a.example.com"
		req.SetBasicAuth("admin", password)
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode, resp.Header.Get("Retry-After"), string(body)
	}
	// Yanlış parolalar da sayılır.
	for range 10 {
		if code, _, _ := get("yanlış"); code != http.StatusUnauthorized {
			t.Fatal(code)
		}
	}
	for i := range 20 {
		if code, _, _ := get("parola"); code != http.StatusOK {
			t.Fatalf("%d. istek: %d", i+1, code)
		}
	}
	load(`,{"match":[{"host":["b.example.com"]}],"handle":[{"handler":"static_response"}]}`)
	code, retry, body := get("parola")
	// Dakika tam bu sırada döndüyse bir iki istek daha sığar.
	for range 2 {
		if code == http.StatusOK {
			code, retry, body = get("parola")
		}
	}
	if code != http.StatusTooManyRequests || retry == "" || !strings.HasPrefix(body, "Too many requests") || reached > 22 {
		t.Fatalf("%d, Retry-After %q, %q, uygulamaya ulaşan %d", code, retry, body, reached)
	}
	report := traffic.Read("0123456789abcdef0123456789abcdef", false, time.Now().Add(2*time.Second))
	if report.Client != 11 {
		t.Errorf("trafik raporu durdurulanı saymadı: %+v", report)
	}
}
