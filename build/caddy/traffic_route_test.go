package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"

	"github.com/erkanrzgc/kadran/build/caddy/traffic"
)

// Kadran'ın ürettiği sayaçlı rota GERÇEK Caddy'de yüklenir ve sayar. Rota
// ortak dosyadan okunur; yalnız arka uç adresi bu makinenin adresiyle değişir.
func TestTrafficRouteFromKadranInRealCaddy(t *testing.T) {
	raw, err := os.ReadFile("../../internal/proxydrv/testdata/traffic-route.json")
	if err != nil {
		t.Fatal(err)
	}
	var route map[string]any
	if err := json.Unmarshal(raw, &route); err != nil {
		t.Fatal(err)
	}
	handlers, ok := route["handle"].([]any)
	if !ok || len(handlers) != 3 {
		t.Fatalf("işleyiciler %v", route["handle"])
	}
	first, _ := handlers[0].(map[string]any)
	key, _ := first["key"].(string)
	proxy, ok := handlers[2].(map[string]any)
	if !ok {
		t.Fatal("reverse_proxy yok")
	}
	proxy["upstreams"] = []map[string]string{{"dial": freeAddr(t)}}
	if raw, err = json.Marshal(route); err != nil {
		t.Fatal(err)
	}

	addr := freeAddr(t)
	cfg := fmt.Sprintf(`{"admin":{"disabled":true,"config":{"persist":false}},"apps":{"http":{"servers":{"kadran":{"listen":[%q],"automatic_https":{"disable":true},"routes":[%s]}}}}}`, addr, raw)
	if err := caddy.Load([]byte(cfg), true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = caddy.Stop() })
	req, err := http.NewRequest(http.MethodGet, "http://"+addr+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "a.example.com"
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	report := traffic.Read(key, false, time.Now().Add(time.Second))
	if resp.StatusCode != http.StatusBadGateway || len(report.Codes) != 1 || report.Codes[0] != (traffic.Code{Code: http.StatusBadGateway, Count: 1}) {
		t.Fatalf("yanıt %d, sayılan %+v", resp.StatusCode, report.Codes)
	}
}
