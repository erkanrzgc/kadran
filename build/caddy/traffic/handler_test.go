package traffic

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp/encode"
	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp/encode/gzip"
	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp/reverseproxy"
	"github.com/erkanrzgc/kadran/build/caddy/gate"
)

func TestGateCountsTrafficButOnlyAdmittedActivity(t *testing.T) {
	raw, err := os.ReadFile("../../../internal/proxydrv/testdata/gate-route.json")
	if err != nil {
		t.Fatal(err)
	}
	var route struct{ Handle []json.RawMessage }
	if err := json.Unmarshal(raw, &route); err != nil {
		t.Fatal(err)
	}
	h := &Handler{scope: new(Scope)}
	g := new(gate.Handler)
	if err := json.Unmarshal(route.Handle[0], h); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(route.Handle[1], g); err != nil {
		t.Fatal(err)
	}
	if err := g.Provision(caddy.Context{}); err != nil {
		t.Fatal(err)
	}
	for _, code := range []int{401, 400, 200} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		if code == 200 {
			r.SetBasicAuth("admin", "parola")
		}
		if code == 400 {
			r.Header["Authorization"] = []string{"a", "b"}
		}
		err := h.ServeHTTP(w, r, caddyhttp.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			err := g.ServeHTTP(w, r, caddyhttp.HandlerFunc(func(http.ResponseWriter, *http.Request) error {
				if h.scope.active != 1 {
					t.Error("izin verilen istek görünmüyor")
				}
				return nil
			}))
			if code != 200 && h.scope.active != 0 {
				t.Errorf("%d etkin sayıldı", code)
			}
			return err
		}))
		if err != nil || w.Code != code || h.scope.active != 0 || (h.scope.last != 0) != (code == 200) {
			t.Fatalf("kod %d, etkinlik %+v, hata %v", w.Code, h.scope.last, err)
		}
	}
	var report Report
	report.add(h.Key, h.scope, time.Now().Add(time.Second), false)
	if report.Client != 2 || len(report.Codes) != 3 {
		t.Fatalf("trafik eksik: %+v", report)
	}
}

func TestOutcomeIsWhatTheVisitorSaw(t *testing.T) {
	refused := caddyhttp.Error(http.StatusBadGateway, errors.New("connection refused"))
	for _, c := range []struct {
		written int
		err     error
		want    int
	}{{204, nil, 204}, {0, nil, 200}, {0, refused, 502}, {200, refused, 200}, {0, errors.New("x"), 500}, {0, fmt.Errorf("sarılı: %w", refused), 502}} {
		if got := outcome(c.written, c.err); got != c.want {
			t.Errorf("%d/%v → %d, beklenen %d", c.written, c.err, got, c.want)
		}
	}
}

// Ara yanıt (103) sonuç değildir: ardından düşen uygulama 502 sayılır.
func TestInterimAnswerIsNotTheOutcome(t *testing.T) {
	for name, c := range map[string]struct {
		next func(http.ResponseWriter) error
		want string
	}{
		"103 sonra hata": {func(w http.ResponseWriter) error {
			w.WriteHeader(http.StatusEarlyHints)
			return caddyhttp.Error(http.StatusBadGateway, errors.New("x"))
		}, "[{502 1}]"},
		"103 sonra 204": {func(w http.ResponseWriter) error {
			w.WriteHeader(http.StatusEarlyHints)
			w.WriteHeader(http.StatusNoContent)
			return nil
		}, "[{204 1}]"},
		"gövde sonra hata": {func(w http.ResponseWriter) error {
			_, _ = io.WriteString(w, "x")
			return errors.New("x")
		}, "[{200 1}]"},
		"okuyucudan gövde": {func(w http.ResponseWriter) error {
			_, _ = io.Copy(w, strings.NewReader("x"))
			return errors.New("x")
		}, "[{200 1}]"},
		"iki kod": {func(w http.ResponseWriter) error {
			w.WriteHeader(http.StatusTeapot)
			w.WriteHeader(http.StatusOK)
			return nil
		}, "[{418 1}]"},
	} {
		h := &Handler{Key: keyA, scope: new(Scope)}
		_ = h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil), caddyhttp.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) error { return c.next(w) }))
		if got := fmt.Sprint(one(h.scope, time.Now().Add(time.Second), false).Codes); got != c.want {
			t.Errorf("%s: %s, beklenen %s", name, got, c.want)
		}
	}
}

// HTTP/2 üzerindeki WebSocket CONNECT ile gelir ve 200 döner; dakikalarca
// sürer, yanıt süresine katılmaz.
func TestTunnelIsAStream(t *testing.T) {
	// Reddedilen tünel hiç açılmadı: kısa bir yanıttır, akış değil.
	for status, streams := range map[int]uint32{http.StatusOK: 1, http.StatusForbidden: 0} {
		h := &Handler{Key: keyA, scope: new(Scope)}
		r := httptest.NewRequest(http.MethodConnect, "/", nil)
		_ = h.ServeHTTP(httptest.NewRecorder(), r, caddyhttp.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			r.Method = http.MethodGet // ters vekil isteği değiştirebilir
			w.WriteHeader(status)
			return nil
		}))
		if got := one(h.scope, time.Now().Add(time.Second), false); got.Streams != streams || got.Timed != 1-streams {
			t.Errorf("%d: %d akış, %d ölçülen", status, got.Streams, got.Timed)
		}
	}
}

func TestPeerIsTheConnection(t *testing.T) {
	for in, want := range map[string]string{"203.0.113.7:4000": "203.0.113.7", "[2001:db8::1]:1": "2001:db8::1", "[fe80::1%eth0]:1": "fe80::1", "": "invalid IP", "@": "invalid IP", "a.example:1": "invalid IP"} {
		if got := peer(in).String(); got != want {
			t.Errorf("%q → %s, beklenen %s", in, got, want)
		}
	}
}

func TestBrokenResponseIsCountedAndPanicGoesOn(t *testing.T) {
	h := &Handler{Key: keyA, scope: new(Scope)}
	defer func() {
		if recover() != http.ErrAbortHandler { //nolint:errorlint // aynı değer beklenir
			t.Error("panic yutuldu")
		}
		if r := one(h.scope, time.Now().Add(time.Second), false); fmt.Sprint(r.Codes) != "[{200 1}]" {
			t.Errorf("yarıda kopan istek sayılmadı: %v", r.Codes)
		}
	}()
	next := caddyhttp.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) error {
		_, _ = io.WriteString(w, "yarım")
		panic(http.ErrAbortHandler)
	})
	_ = h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil), next)
}

func TestQuestion(t *testing.T) {
	for _, bad := range []string{"key=x", "key=" + keyA + "&key=" + keyB, "ips=0", "ips=1&ips=1", "path=/etc", "%zz", "key="} {
		if _, _, err := question(bad); err == nil {
			t.Errorf("%q kabul edildi", bad)
		}
	}
	if key, ips, err := question(""); key != "" || ips || err != nil {
		t.Error("boş sorgu")
	}
	if key, ips, err := question("ips=1&key=" + keyA); key != keyA || !ips || err != nil {
		t.Error("tam sorgu")
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().String()
}

// site, gerçek Caddy: iki uygulama, aynı işleyici sırası (traffic → encode →
// reverse_proxy).
type site struct{ admin, addr, up, down string }

func (s site) load(t *testing.T, apps ...string) {
	t.Helper()
	routes := make([]string, 0, len(apps))
	for _, app := range apps {
		key, to := keyA, s.up
		if app == "b.example" {
			key, to = keyB, s.down
		}
		routes = append(routes, fmt.Sprintf(`{"match":[{"host":[%q]}],"terminal":true,"handle":[{"handler":"kadran_traffic","key":%q},
			{"handler":"encode","encodings":{"gzip":{}}},{"handler":"reverse_proxy","flush_interval":-1,"upstreams":[{"dial":%q}]}]}`, app, key, to))
	}
	cfg := fmt.Sprintf(`{"admin":{"listen":%q,"config":{"persist":false}},"logging":{"logs":{"default":{"level":"PANIC"}}},
		"apps":{"http":{"servers":{"kadran":{"listen":[%q],"automatic_https":{"disable":true},"routes":[%s]}}}}}`, s.admin, s.addr, strings.Join(routes, ","))
	if err := caddy.Load([]byte(cfg), true); err != nil {
		t.Fatal(err)
	}
}

func (s site) read(t *testing.T, query string) Report {
	t.Helper()
	resp, err := http.Get("http://" + s.admin + "/kadran/traffic" + query)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var r Report
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil || resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("durum %d, hata %v", resp.StatusCode, err)
	}
	return r
}

func (s site) get(t *testing.T, host, path string) string {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, "http://"+s.addr+path, nil)
	req.Host = host
	req.Header.Set("X-Forwarded-For", "198.51.100.99")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return fmt.Sprintf("%d %s", resp.StatusCode, body)
}

func TestInRealCaddy(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ws":
			conn, buf, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = conn.Close() }()
			_, _ = buf.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: echo\r\n\r\n")
			_ = buf.Flush()
			line, _ := buf.ReadString('\n')
			_, _ = buf.WriteString("yankı " + line)
			_ = buf.Flush()
		case "/events":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: 1\n\n")
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
		default:
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, strings.Repeat("merhaba ", 200))
		}
	}))
	defer app.Close()
	s := site{admin: freeAddr(t), addr: freeAddr(t), up: app.Listener.Addr().String(), down: freeAddr(t)}
	s.load(t, "a.example", "b.example")
	t.Cleanup(func() {
		_ = caddy.Load([]byte(`{"admin":{"disabled":true,"config":{"persist":false}}}`), true)
		_ = caddy.Stop()
	})

	s.read(t, "?ips=1&key="+keyA)
	if got := s.get(t, "a.example", "/orders/1042?token=gizli-sorgu"); got != "200 "+strings.Repeat("merhaba ", 200) {
		t.Fatalf("yanıt bozuldu: %.80s", got)
	}
	if got := s.get(t, "b.example", "/"); !strings.HasPrefix(got, "502") {
		t.Fatalf("ulaşılamayan uygulama: %s", got)
	}
	s.get(t, "uydurma.example", "/")

	// Yanıt akışı: ilk olay bağlantı kapanmadan gelir.
	req, _ := http.NewRequest(http.MethodGet, "http://"+s.addr+"/events", nil)
	req.Host = "a.example"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(resp.Body).ReadString('\n'); line != "data: 1\n" || err != nil {
		t.Fatalf("olay %q, %v", line, err)
	}
	_ = resp.Body.Close()

	conn, err := net.Dial("tcp", s.addr)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(conn, "GET /ws HTTP/1.1\r\nHost: a.example\r\nConnection: Upgrade\r\nUpgrade: echo\r\n\r\nselam\n")
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	answer, _ := io.ReadAll(conn)
	_ = conn.Close()
	if !strings.HasPrefix(string(answer), "HTTP/1.1 101") || !strings.HasSuffix(string(answer), "yankı selam\n") {
		t.Fatalf("WebSocket: %q", answer)
	}

	// Yeniden yükleme sayaçları sıfırlamaz.
	s.load(t, "a.example", "b.example")
	var a Report
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if a = s.read(t, "?ips=1&key="+keyA); a.Streams == 2 {
			if n, _ := a.total(); n == 3 {
				break
			}
		}
	}
	n, bad := a.total()
	if n != 3 || bad != 0 || a.Streams != 2 || fmt.Sprint(a.Codes) != "[{200 2} {101 1}]" {
		t.Fatalf("%d istek, %d hata, %d akış, %v", n, bad, a.Streams, a.Codes)
	}
	if len(a.Pages) != 1 || a.Pages[0] != (Page{Key: keyA, Path: "/orders/{id}", Count: 1}) {
		t.Fatalf("sayfalar %v", a.Pages)
	}
	if len(a.Visitors) != 1 || a.Visitors[0].IP != "127.0.0.1" {
		t.Fatalf("adresler %v", a.Visitors)
	}
	all := s.read(t, "")
	if n, bad := all.total(); n != 4 || bad != 1 || len(all.Apps) != 2 || all.Apps[1] != (App{Key: keyB, Count: 1, Errors: 1}) || len(all.Visitors) != 0 {
		t.Fatalf("toplam %d/%d, %v, %v", n, bad, all.Apps, all.Visitors)
	}
	if raw, _ := json.Marshal([]Report{a, all}); strings.Contains(string(raw), "gizli") || strings.Contains(string(raw), "198.51.100.99") || strings.Contains(string(raw), "uydurma") {
		t.Fatalf("yanıtta olmaması gereken var: %s", raw)
	}

	// Yapılandırmadan çıkan uygulamanın sayaçları gider.
	s.load(t, "b.example")
	if r := s.read(t, "?key="+keyA); len(r.Codes) != 0 || len(r.Visitors) != 0 {
		t.Fatalf("silinen uygulama duruyor: %+v", r)
	}
	for _, tc := range []struct {
		method, query string
		want          int
	}{{http.MethodGet, "?key=../x", http.StatusBadRequest}, {http.MethodPost, "", http.StatusMethodNotAllowed}} {
		req, err := http.NewRequest(tc.method, "http://"+s.admin+"/kadran/traffic"+tc.query, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Fatalf("%s %s: %d", tc.method, tc.query, resp.StatusCode)
		}
	}
}

// Açık bir WebSocket varken uygulama yapılandırmadan çıkar: bağlantı kapanır
// ve sayaçları bellekten gider.
func TestReloadWithAnOpenWebSocket(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, buf, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = buf.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
		for err == nil {
			_, _ = buf.WriteString("\x81\x01x")
			err = buf.Flush()
		}
	}))
	defer app.Close()
	s := site{admin: freeAddr(t), addr: freeAddr(t), up: app.Listener.Addr().String(), down: freeAddr(t)}
	s.load(t, "a.example")
	t.Cleanup(func() { _ = caddy.Stop() })
	conn, err := net.Dial("tcp", s.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	_, _ = io.WriteString(conn, "GET / HTTP/1.1\r\nHost: a.example\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n")
	if line, err := bufio.NewReader(conn).ReadString('\n'); err != nil || !strings.Contains(line, "101") {
		t.Fatalf("WebSocket %q, %v", line, err)
	}
	closed := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, conn); close(closed) }()
	// Bitmiş bir istek: yoksa sayaçların silindiği değil hiç dolmadığı görülürdü.
	s.get(t, "a.example", "/")
	if len(s.read(t, "?key="+keyA).Codes) == 0 {
		t.Fatal("biten istek sayılmadı")
	}
	s.load(t, "b.example")
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("çıkan uygulamanın WebSocket'i açık kaldı")
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if len(s.read(t, "?key="+keyA).Codes) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("çıkan uygulamanın sayaçları duruyor")
		}
	}
}

func TestBadKeyIsRefused(t *testing.T) {
	for _, key := range []string{"", "x", strings.ToUpper(keyB), keyA + "0"} {
		h := &Handler{Key: key}
		if err := h.Provision(caddy.Context{}); err == nil {
			t.Errorf("%q kabul edildi", key)
		}
		if err := h.Cleanup(); err != nil {
			t.Error(err)
		}
	}
}

func TestActivityDuringRequest(t *testing.T) {
	for _, wake := range []bool{false, true} {
		h := &Handler{Key: keyA, Wake: wake, scope: new(Scope)}
		for _, code := range []int{404, 101} {
			err := h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("CONNECT", "/", nil), caddyhttp.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
				w.WriteHeader(code)
				if h.scope.active != 1 {
					t.Error("açık bağlantı görünmüyor")
				}
				return nil
			}))
			if err != nil || h.scope.active != 0 || (h.scope.last > 0) != (wake || code == 101) {
				t.Fatalf("%d: %v", code, err)
			}
		}
	}
}

func TestActivityEndpoint(t *testing.T) {
	h := &Handler{Key: keyA, Wake: true}
	if err := h.Provision(caddy.Context{}); err != nil {
		t.Fatal(err)
	}
	defer h.Cleanup()
	err := h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/secret", nil), caddyhttp.HandlerFunc(func(http.ResponseWriter, *http.Request) error {
		w := httptest.NewRecorder()
		if err := serveActivity(w, httptest.NewRequest("GET", "/kadran/activity", nil)); err != nil {
			return err
		}
		var report struct {
			At   int64
			Apps map[string]activity
		}
		if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
			return err
		}
		if report.At <= 0 || report.Apps[keyA].Active != 1 || report.Apps[keyA].Last == 0 || strings.Contains(w.Body.String(), "secret") {
			t.Fatal(w.Body)
		}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
}
