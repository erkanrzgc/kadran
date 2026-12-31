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

// Bakım ve hata sayfaları gerçek Caddy'de (K-220): kullanıcının yazdığı yer
// tutucu açılmaz, uygulamanın kendi hatası değişmez.
func TestSitePagesInRealCaddy(t *testing.T) {
	raw, err := os.ReadFile("../../internal/proxydrv/testdata/pages-server.json")
	if err != nil {
		t.Fatal(err)
	}
	own := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, "uygulamanın kendi hatası")
	}))
	defer own.Close()

	addr := freeAddr(t)
	load := func(server string) {
		t.Helper()
		cfg := fmt.Sprintf(`{"admin":{"disabled":true,"config":{"persist":false}},"apps":{"http":{"servers":{"kadran":{"listen":[%q],"automatic_https":{"disable":true},%s}}}}`,
			addr, strings.TrimSpace(server)[1:])
		if err := caddy.Load([]byte(cfg), true); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = caddy.Stop() })
	get := func(host string, auth bool) (*http.Response, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, "http://"+addr+"/x", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		if auth {
			req.SetBasicAuth("admin", "parola")
		}
		resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp, string(body)
	}

	closed := freeAddr(t) // kimse dinlemiyor
	load(strings.ReplaceAll(string(raw), "172.17.0.2:80", closed))
	if resp, _ := get("a.example.com", false); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("bakımda parola sorulmadı: %d", resp.StatusCode)
	}
	resp, body := get("a.example.com", true)
	if resp.StatusCode != 503 || resp.Header.Get("Retry-After") != "120" || !strings.Contains(body, "Bakım &lt;1&gt;") {
		t.Errorf("bakım: %d %v %s", resp.StatusCode, resp.Header, body)
	}
	if path := os.Getenv("PATH"); path == "" || strings.Contains(body, path) || !strings.Contains(body, "&#123;env.PATH&#125;") {
		t.Errorf("yer tutucu açıldı ya da metin kayboldu: %s", body)
	}
	resp, body = get("b.example.com", false)
	if resp.StatusCode != 503 || resp.Header.Get("Retry-After") != "30" || !strings.Contains(body, "Birazdan &amp; sonra") {
		t.Errorf("hata sayfası: %d %v %s", resp.StatusCode, resp.Header, body)
	}
	report := traffic.Read("fedcba9876543210fedcba9876543210", false, time.Now().Add(2*time.Second))
	if len(report.Codes) != 1 || report.Codes[0].Code != http.StatusBadGateway {
		t.Errorf("ulaşılamayan uygulama hata sayılmadı: %+v", report.Codes)
	}

	load(strings.ReplaceAll(string(raw), "172.17.0.2:80", strings.TrimPrefix(own.URL, "http://")))
	if resp, body := get("b.example.com", false); resp.StatusCode != http.StatusBadGateway || body != "uygulamanın kendi hatası" {
		t.Errorf("uygulamanın yanıtı değişti: %d %s", resp.StatusCode, body)
	}

	// Kontrol: aynı gövde ayraçla yazılsaydı Caddy açardı.
	load(strings.ReplaceAll(strings.ReplaceAll(string(raw), `\u0026#123;`, "{"), `\u0026#125;`, "}"))
	if _, body := get("a.example.com", true); !strings.Contains(body, os.Getenv("PATH")) {
		t.Errorf("kontrol grubu sızmadı, test sızıntıyı göremiyor: %s", body)
	}
}
