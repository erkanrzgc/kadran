package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

// Uygulamaya ulaşılamayınca ya da yanıt yarıda kopunca Caddy hata yazar. O
// satırda ziyaretçinin adresi, sorgu metni ve başlıkları olmamalı; hatanın
// sebebi olmalı. Günlük ayarı üründeki dosyadan okunur ve Caddy, sunucudaki
// gibi ayrı bir süreçte stderr'e yazar.
func TestVisitorDetailsStayOutOfTheErrorLog(t *testing.T) {
	if cfg := os.Getenv("KADRAN_TEST_CADDY"); cfg != "" {
		serveUntilStdinCloses(t, cfg)
		return
	}
	raw, err := os.ReadFile("../../deploy/caddy/config.json")
	if err != nil {
		t.Fatal(err)
	}
	var shipped struct {
		Logging json.RawMessage `json:"logging"`
	}
	if err := json.Unmarshal(raw, &shipped); err != nil {
		t.Fatal(err)
	}

	// Kontrol grubu: süzgeç olmadan bu satırlar gerçekten kişisel veri taşıyor.
	plain := failingRequests(t, `{"logs":{"default":{"level":"INFO"}}}`)
	if !strings.Contains(plain, "gizli-sorgu") || !strings.Contains(plain, "remote_ip") || !strings.Contains(plain, "panic serving 127.0.0.1") {
		t.Fatalf("süzgeçsiz günlükte aranan veri yok, sınama bir şey ölçmüyor:\n%s", plain)
	}
	log := failingRequests(t, string(shipped.Logging))
	for _, word := range []string{"gizli-sorgu", "gizli-yol", "gizli-cerez", "gizli-ajan", "198.51.100.99", "remote_ip", "client_ip", "127.0.0.1"} {
		if strings.Contains(log, word) {
			t.Errorf("günlükte %q var:\n%s", word, log)
		}
	}
	if !strings.Contains(log, "http.log.error") || !strings.Contains(log, `"status":502`) || !strings.Contains(log, "dial tcp") || !strings.Contains(log, "cokme") {
		t.Errorf("hatanın sebebi de silindi:\n%s", log)
	}
}

func serveUntilStdinCloses(t *testing.T, cfg string) {
	if err := caddy.Load([]byte(cfg), true); err != nil {
		t.Fatal(err)
	}
	fmt.Println("hazır")
	_, _ = io.Copy(io.Discard, os.Stdin)
	_ = caddy.Stop()
}

// panics, çöken bir işleyici: Go'nun HTTP sunucusu bunu ziyaretçinin adresiyle
// günlüğe yazar.
type panics struct{}

func (panics) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{ID: "http.handlers.test_panics", New: func() caddy.Module { return panics{} }}
}

func (panics) ServeHTTP(http.ResponseWriter, *http.Request, caddyhttp.Handler) error { panic("cokme") }

func init() { caddy.RegisterModule(panics{}) }

// failingRequests, biri kapalı kapıya giden, biri yarıda kopan, biri de çöken
// üç istek yapar ve Caddy'nin yazdığını döndürür.
func failingRequests(t *testing.T, logging string) string {
	t.Helper()
	broken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = broken.Close() }()
	go func() {
		for {
			conn, err := broken.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Read(make([]byte, 4096))
			_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 1000\r\n\r\nyarım"))
			_ = conn.Close()
		}
	}()
	front, closed := freeAddr(t), freeAddr(t)
	route := `{"match":[{"host":[%q]}],"terminal":true,"handle":[{"handler":"kadran_traffic","key":%q},{"handler":"encode","encodings":{"zstd":{},"gzip":{}},"prefer":["zstd","gzip"]},{"handler":"reverse_proxy","upstreams":[{"dial":%q}]}]}`
	cfg := fmt.Sprintf(`{"admin":{"disabled":true,"config":{"persist":false}},"logging":%s,"apps":{"http":{"servers":{"kadran":{"listen":[%q],"automatic_https":{"disable":true},"routes":[%s,%s,{"match":[{"host":["panik.example"]}],"handle":[{"handler":"test_panics"}]}]}}}}}`,
		logging, front, fmt.Sprintf(route, "kapali.example", strings.Repeat("a", 32), closed), fmt.Sprintf(route, "yarim.example", strings.Repeat("b", 32), broken.Addr()))

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestVisitorDetailsStayOutOfTheErrorLog$")
	cmd.Env = append(os.Environ(), "KADRAN_TEST_CADDY="+cfg)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	out := bufio.NewReader(stdout)
	if line, err := out.ReadString('\n'); err != nil || strings.TrimSpace(line) != "hazır" {
		cancel()
		_ = cmd.Wait()
		t.Fatalf("caddy açılmadı: %q, %v\n%s", line, err, stderr.String())
	}
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	for _, host := range []string{"kapali.example", "yarim.example", "panik.example"} {
		req, err := http.NewRequest(http.MethodGet, "http://"+front+"/gizli-yol?token=gizli-sorgu", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		req.Header.Set("X-Forwarded-For", "198.51.100.99")
		req.Header.Set("Cookie", "s=gizli-cerez")
		req.Header.Set("User-Agent", "gizli-ajan")
		if resp, err := client.Do(req); err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}
	}
	_ = stdin.Close()
	_, _ = io.Copy(io.Discard, out)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("%v\n%s", err, stderr.String())
	}
	return stderr.String()
}

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().String()
}
