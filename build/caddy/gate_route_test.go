package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
)

// Kadran'ın ürettiği parolalı rota GERÇEK Caddy'de: parolasız istek
// uygulamaya ulaşmaz, parolalı istek parola gizlenerek geçer. Rota ortak
// dosyadan okunur; parolası internal/proxydrv/gate_test.go'da.
func TestGateRouteFromKadranInRealCaddy(t *testing.T) {
	var seen []*http.Request
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Clone(r.Context()))
		w.Header().Set("Cache-Control", "public, max-age=60")
		http.SetCookie(w, &http.Cookie{Name: "app", Value: "1"})
		_, _ = io.WriteString(w, strings.Repeat("içerik ", 400))
	}))
	defer app.Close()

	raw, err := os.ReadFile("../../internal/proxydrv/testdata/gate-route.json")
	if err != nil {
		t.Fatal(err)
	}
	var route map[string]any
	if err := json.Unmarshal(raw, &route); err != nil {
		t.Fatal(err)
	}
	handlers, ok := route["handle"].([]any)
	if !ok || len(handlers) != 4 {
		t.Fatalf("işleyiciler %v", route["handle"])
	}
	proxy, ok := handlers[3].(map[string]any)
	if !ok {
		t.Fatal("reverse_proxy yok")
	}
	proxy["upstreams"] = []map[string]string{{"dial": strings.TrimPrefix(app.URL, "http://")}}
	if raw, err = json.Marshal(route); err != nil {
		t.Fatal(err)
	}
	addr := freeAddr(t)
	cfg := fmt.Sprintf(`{"admin":{"disabled":true,"config":{"persist":false}},"apps":{"http":{"servers":{"kadran":{"listen":[%q],"automatic_https":{"disable":true},"routes":[%s]}}}}}`, addr, raw)
	if err := caddy.Load([]byte(cfg), true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = caddy.Stop() })

	get := func(edit func(r *http.Request)) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, "http://"+addr+"/x", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "a.example.com"
		if edit != nil {
			edit(req)
		}
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK && !strings.HasPrefix(string(body), "içerik") {
			t.Errorf("gövde %.40q", body)
		}
		return resp
	}

	if resp := get(nil); resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("WWW-Authenticate") == "" || len(seen) != 0 {
		t.Fatalf("parolasız: %d, uygulamanın gördüğü %d istek", resp.StatusCode, len(seen))
	}
	resp := get(func(r *http.Request) { r.SetBasicAuth("admin", "parola") })
	if resp.StatusCode != http.StatusOK || len(seen) != 1 {
		t.Fatalf("parolayla: %d, %d istek", resp.StatusCode, len(seen))
	}
	if seen[0].Header.Get("Authorization") != "" || resp.Header.Get("Cache-Control") != "private, max-age=60" {
		t.Errorf("uygulamaya giden %v, dönen %v", seen[0].Header, resp.Header)
	}
	var gate *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name != "app" {
			gate = c
		}
	}
	if gate == nil || len(resp.Cookies()) != 2 {
		t.Fatalf("çerezler %v", resp.Cookies())
	}
	if resp := get(func(r *http.Request) { r.Header.Set("Cookie", gate.Name+"="+gate.Value) }); resp.StatusCode != http.StatusOK || seen[1].Header.Get("Cookie") != "" {
		t.Errorf("çerezle: %d, uygulamaya giden %v", resp.StatusCode, seen[1].Header)
	}
}
