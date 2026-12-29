package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/erkanrzgc/kadran/build/caddy/traffic"
)

func TestSleepRouteInRealCaddy(t *testing.T) {
	raw, err := os.ReadFile("../../internal/proxydrv/testdata/sleep-route.json")
	if err != nil {
		t.Fatal(err)
	}
	addr := freeAddr(t)
	cfg := fmt.Sprintf(`{"admin":{"disabled":true,"config":{"persist":false}},"apps":{"http":{"servers":{"kadran":{"listen":[%q],"automatic_https":{"disable":true},"routes":[%s]}}}}}`, addr, raw)
	if err := caddy.Load([]byte(cfg), true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = caddy.Stop() })
	for _, auth := range []bool{false, true} {
		req, err := http.NewRequest("GET", "http://"+addr+"/x", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "a.example.com"
		if auth {
			req.SetBasicAuth("admin", "parola")
		}
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		report := traffic.Read("0123456789abcdef0123456789abcdef", false, time.Now().Add(2*time.Second))
		if !auth {
			if resp.StatusCode != 401 || report.Timed != 0 {
				t.Fatal(resp.StatusCode, report)
			}
			continue
		}
		if resp.StatusCode != 503 || report.Timed != 1 || resp.Header.Get("Retry-After") != "5" ||
			!strings.Contains(resp.Header.Get("Cache-Control"), "no-store") || !strings.Contains(string(body), `http-equiv="refresh" content="3"`) {
			t.Fatal(resp.StatusCode, resp.Header, string(body), report)
		}
	}
}
