package proxyguard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/proxydrv"
)

type recordingAdmin struct {
	cfg   *proxydrv.Config
	live  *proxydrv.Config
	calls int
	err   error
	// traffic, gelen sorgular: "anahtar/adresler".
	traffic []string
}

func TestBrokerSupportsAll64AllowedReplicas(t *testing.T) {
	upstreams := make([]proxydrv.ProxyUpstream, 64)
	for i := range upstreams {
		upstreams[i] = proxydrv.ProxyUpstream{IP: fmt.Sprintf("172.18.0.%d", i+2), Port: 8080}
	}
	body, err := json.Marshal(proxydrv.RouteSet{Routes: []proxydrv.ProxyRoute{{Domain: "app.example.com", Upstreams: upstreams}}})
	if err != nil {
		t.Fatal(err)
	}
	a := &recordingAdmin{}
	w := httptest.NewRecorder()
	Handler(a).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/routes", strings.NewReader(string(body))))
	if w.Code != http.StatusOK {
		t.Fatalf("valid 64 replica route rejected: %d %s", w.Code, w.Body.String())
	}
}

type blockedAdmin struct {
	recordingAdmin
	started chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func (a *blockedAdmin) Load(ctx context.Context, cfg *proxydrv.Config) error {
	if a.calls.Add(1) == 1 {
		close(a.started)
		<-a.release
	}
	return a.recordingAdmin.Load(ctx, cfg)
}

func TestCanceledQueuedProxyRequestCannotMutate(t *testing.T) {
	a := &blockedAdmin{started: make(chan struct{}), release: make(chan struct{})}
	handler := Handler(a)
	done := make(chan struct{})
	go func() {
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/routes", strings.NewReader(goodRoutes)))
		close(done)
	}()
	<-a.started
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	second := make(chan struct{})
	go func() {
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/routes", strings.NewReader(goodRoutes)).WithContext(ctx))
		close(second)
	}()
	// İptal edilen sıradaki istek kapıyı BEKLEMEDEN dönmeli: ilk istek
	// hâlâ kapıyı tutarken (release kapalı değil) ikincisi bitmiş olmalı.
	// Yalnızca "Load çağrılmadı" demek, bekleyip sonra iptal fark eden
	// bir gerçeklemeyi de geçirirdi (B2).
	select {
	case <-second:
	case <-time.After(2 * time.Second):
		t.Error("canceled queued request kept waiting for the gate")
	}
	close(a.release)
	<-done
	<-second
	if a.calls.Load() != 1 {
		t.Fatal("canceled queued request mutated Caddy")
	}
}

func (a *recordingAdmin) Load(_ context.Context, cfg *proxydrv.Config) error {
	a.calls++
	if a.err == nil {
		a.cfg = cfg
	}
	return a.err
}
func (a *recordingAdmin) Traffic(_ context.Context, key string, withIPs bool) (*proxydrv.Traffic, error) {
	a.traffic = append(a.traffic, fmt.Sprintf("%s/%v", key, withIPs))
	if a.err != nil {
		return nil, a.err
	}
	return &proxydrv.Traffic{At: 1, Streams: 3}, nil
}
func (a *recordingAdmin) Current(context.Context) (*proxydrv.Config, error) {
	if a.live != nil {
		return a.live, a.err
	}
	return a.cfg, a.err
}

const goodRoutes = `{"routes":[{"domain":"app.example.com","upstreams":[{"ip":"172.18.0.3","port":8080}]}]}`

func TestBrokerChecksFixedSettingsInLiveReadback(t *testing.T) {
	cfg, err := proxydrv.FixedConfig(proxydrv.RouteSet{Routes: []proxydrv.ProxyRoute{{Domain: "app.example.com", Upstreams: []proxydrv.ProxyUpstream{{IP: "172.18.0.3", Port: 8080}}}}})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Admin.Listen = ":2019"
	a := &recordingAdmin{live: cfg}
	w := httptest.NewRecorder()
	Handler(a).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/routes", strings.NewReader(goodRoutes)))
	if w.Code != http.StatusBadGateway {
		t.Fatalf("unsafe live settings returned success: %d %s", w.Code, w.Body.String())
	}
}

func TestBrokerAllowsOnlyTypedProxyRoute(t *testing.T) {
	a := &recordingAdmin{}
	w := httptest.NewRecorder()
	Handler(a).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/routes", strings.NewReader(goodRoutes)))
	if w.Code != http.StatusOK {
		t.Fatalf("good route: %d %s", w.Code, w.Body.String())
	}
	if a.calls != 1 || a.cfg.Admin.Listen != "fd/3" || a.cfg.Apps.HTTP.Servers["kadran"].Listen[0] != ":443" {
		t.Fatalf("fixed config not loaded: %+v", a)
	}
	b, _ := json.Marshal(a.cfg)
	if strings.Contains(string(b), "static_response") || strings.Contains(string(b), "{file.") {
		t.Fatalf("unsafe handler in %s", b)
	}
	w = httptest.NewRecorder()
	Handler(a).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/routes", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ip":"172.18.0.3"`) || strings.Contains(w.Body.String(), `"admin"`) {
		t.Fatalf("typed readback: %d %s", w.Code, w.Body.String())
	}
}

func TestBrokerRejectsDangerousRequestsBeforeCaddy(t *testing.T) {
	cases := []string{
		`{"admin":{"listen":":2019"},"routes":[]}`,
		`{"routes":[],"apps":{"http":{"servers":{"leak":{"routes":[{"handle":[{"handler":"static_response","body":"{file./synthetic/key}"}]}]}}}}}`,
		`{"routes":[{"domain":"app.example.com","body":"{file./synthetic/key}","upstreams":[{"ip":"172.18.0.3","port":8080}]}]}`,
		strings.Replace(goodRoutes, "172.18.0.3", "unix//run/kadran-exec/exec.sock", 1),
		strings.Replace(goodRoutes, "172.18.0.3", "127.0.0.1", 1),
		strings.Replace(goodRoutes, "172.18.0.3", "::ffff:127.0.0.1", 1),
		strings.Replace(goodRoutes, "172.18.0.3", "169.254.169.254", 1),
		strings.Replace(goodRoutes, "172.18.0.3", "10.0.0.3", 1),
		strings.Replace(goodRoutes, "app.example.com", "{file./synthetic/key}", 1),
		strings.Replace(goodRoutes, "app.example.com", "*.example.com", 1),
		strings.Replace(goodRoutes, "app.example.com", "UPPER.example.com", 1),
		strings.Replace(goodRoutes, "8080", "0", 1),
		strings.Replace(goodRoutes, "8080", "65536", 1),
		`{"routes":[],"routes":[]}`,
		`{"routes":[]} {"routes":[]}`,
		`{}`, `null`, `{"routes":null}`,
	}
	for _, body := range cases {
		t.Run(body, func(t *testing.T) {
			a := &recordingAdmin{}
			w := httptest.NewRecorder()
			Handler(a).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/routes", strings.NewReader(body)))
			if w.Code != http.StatusBadRequest {
				t.Errorf("status %d: %s", w.Code, w.Body.String())
			}
			if a.calls != 0 {
				t.Error("rejected request reached raw Caddy admin")
			}
		})
	}
}

func TestBrokerRejectsRawAdminPaths(t *testing.T) {
	a := &recordingAdmin{}
	for _, path := range []string{"/load", "/config/", "/stop", "/v1/routes?admin=1"} {
		w := httptest.NewRecorder()
		Handler(a).ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(goodRoutes)))
		if w.Code != http.StatusNotFound {
			t.Errorf("raw path %s accepted: %d", path, w.Code)
		}
	}
	if a.calls != 0 {
		t.Error("raw request reached Caddy")
	}
}

func TestBrokerBoundsBodyBeforeCaddy(t *testing.T) {
	a := &recordingAdmin{}
	w := httptest.NewRecorder()
	Handler(a).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/routes", strings.NewReader(strings.Repeat(" ", proxydrv.MaxRouteRequest+1))))
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized body: %d", w.Code)
	}
	if a.calls != 0 {
		t.Error("oversized request reached Caddy")
	}
}

const redirectRoutes = `{"routes":[{"domain":"app.example.com","upstreams":[{"ip":"172.18.0.3","port":8080}]}],"redirects":[{"from":"www.app.example.com","to":"app.example.com"}]}`

func TestBrokerLoadsTypedRedirectRoute(t *testing.T) {
	a := &recordingAdmin{}
	w := httptest.NewRecorder()
	Handler(a).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/routes", strings.NewReader(redirectRoutes)))
	if w.Code != http.StatusOK {
		t.Fatalf("geçerli yönlendirme reddedildi: %d %s", w.Code, w.Body.String())
	}
	if a.calls != 1 {
		t.Fatalf("yükleme sayısı %d", a.calls)
	}
	var got proxydrv.RouteSet
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Redirects) != 1 || got.Redirects[0] != (proxydrv.ProxyRedirect{From: "www.app.example.com", To: "app.example.com"}) {
		t.Fatalf("yönlendirme cevapta geri dönmedi: %s", w.Body.String())
	}
	// Yüklenen yapılandırma dosya yer tutucusu ya da gövde taşıyamaz.
	b, _ := json.Marshal(a.cfg)
	if strings.Contains(string(b), "{file.") || strings.Contains(string(b), `"body"`) {
		t.Fatalf("yönlendirmeli yapılandırmada güvensiz alan: %s", b)
	}
	if !strings.Contains(string(b), `"status_code":308`) || !strings.Contains(string(b), `https://app.example.com{http.request.uri}`) {
		t.Fatalf("yönlendirme rotası beklenen biçimde değil: %s", b)
	}
}

func TestBrokerRejectsUntypedRedirects(t *testing.T) {
	cases := map[string]string{
		"hedef kümede yok":   strings.Replace(redirectRoutes, `"to":"app.example.com"`, `"to":"evil.example"`, 1),
		"kaynak domain":      strings.Replace(redirectRoutes, `"from":"www.app.example.com"`, `"from":"app.example.com"`, 1),
		"yer tutuculu hedef": strings.Replace(redirectRoutes, `"to":"app.example.com"`, `"to":"app.example.com/{file./synthetic/key}"`, 1),
		"gövde alanı":        strings.Replace(redirectRoutes, `"to":"app.example.com"`, `"to":"app.example.com","body":"{file./synthetic/key}"`, 1),
		"durum kodu alanı":   strings.Replace(redirectRoutes, `"to":"app.example.com"`, `"to":"app.example.com","status":302`, 1),
		"yinelenen kaynak":   strings.Replace(redirectRoutes, `"to":"app.example.com"}]}`, `"to":"app.example.com"},{"from":"www.app.example.com","to":"app.example.com"}]}`, 1),
		"yinelenen anahtar":  strings.Replace(redirectRoutes, `"redirects":[`, `"redirects":[],"redirects":[`, 1),
		"yanlış tür":         strings.Replace(redirectRoutes, `"redirects":[{"from":"www.app.example.com","to":"app.example.com"}]`, `"redirects":"x"`, 1),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			a := &recordingAdmin{}
			w := httptest.NewRecorder()
			Handler(a).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/routes", strings.NewReader(body)))
			if w.Code != http.StatusBadRequest {
				t.Errorf("durum %d: %s", w.Code, w.Body.String())
			}
			if a.calls != 0 {
				t.Error("reddedilen istek ham Caddy yöneticisine ulaştı")
			}
		})
	}
}

func TestBrokerRejectsTamperedLiveRedirect(t *testing.T) {
	cfg, err := proxydrv.FixedConfig(proxydrv.RouteSet{
		Routes:    []proxydrv.ProxyRoute{{Domain: "app.example.com", Upstreams: []proxydrv.ProxyUpstream{{IP: "172.18.0.3", Port: 8080}}}},
		Redirects: []proxydrv.ProxyRedirect{{From: "www.app.example.com", To: "app.example.com"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	routes := cfg.Apps.HTTP.Servers["kadran"].Routes
	routes[len(routes)-1].Handle[0].Body = "{file./synthetic/key}"
	a := &recordingAdmin{live: cfg}
	w := httptest.NewRecorder()
	Handler(a).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/routes", nil))
	if w.Code != http.StatusBadGateway {
		t.Fatalf("kurcalanmış canlı yönlendirme dışarı verildi: %d %s", w.Code, w.Body.String())
	}
}

// Aracı yalnız bilinen iki alanı geçirir; başka hiçbir sorgu Caddy'ye ulaşmaz.
func TestTrafficQueryIsClosed(t *testing.T) {
	const key = "0123456789abcdef0123456789abcdef"
	a := &recordingAdmin{}
	ask := func(method, target string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		Handler(a).ServeHTTP(w, httptest.NewRequest(method, target, nil))
		return w
	}
	for _, target := range []string{"/v1/traffic", "/v1/traffic?key=" + key, "/v1/traffic?ips=1&key=" + key} {
		w := ask(http.MethodGet, target)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"streams":3`) || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %s", target, w.Code, w.Body)
		}
	}
	if got := strings.Join(a.traffic, " "); got != "/false "+key+"/false "+key+"/true" {
		t.Errorf("Caddy'ye giden sorgular: %s", got)
	}
	a.traffic = nil
	for _, target := range []string{"?key=x", "?key=", "?key=" + strings.ToUpper(key), "?ips=0", "?ips=1&ips=1", "?path=/config/", "?%zz"} {
		if w := ask(http.MethodGet, "/v1/traffic"+target); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", target, w.Code)
		}
	}
	if w := ask(http.MethodPost, "/v1/traffic"); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", w.Code)
	}
	if w := ask(http.MethodGet, "/v1/traffic/x"); w.Code != http.StatusNotFound {
		t.Errorf("alt yol: %d", w.Code)
	}
	if len(a.traffic) != 0 || a.calls != 0 {
		t.Errorf("reddedilen istek Caddy'ye ulaştı: %v, %d yükleme", a.traffic, a.calls)
	}
	a.err = errors.New("caddy is down")
	if w := ask(http.MethodGet, "/v1/traffic"); w.Code != http.StatusBadGateway {
		t.Errorf("düşen okuma: %d", w.Code)
	}
}

// Süren bir rota yüklemesi canlı ekranı bekletmez.
func TestTrafficDoesNotWaitForALoad(t *testing.T) {
	a := &blockedAdmin{started: make(chan struct{}), release: make(chan struct{})}
	handler := Handler(a)
	done := make(chan struct{})
	go func() {
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/routes", strings.NewReader(goodRoutes)))
		close(done)
	}()
	<-a.started
	read := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/traffic", nil))
		read <- w.Code
	}()
	select {
	case code := <-read:
		if code != http.StatusOK {
			t.Errorf("trafik okuması %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Error("trafik okuması rota yüklemesini bekledi")
	}
	close(a.release)
	<-done
}

func (a *recordingAdmin) Activity(context.Context) (*proxydrv.Activity, error) {
	return &proxydrv.Activity{At: 1000}, nil
}

func TestOnlyPlainActivityGet(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		ok           bool
	}{{"GET", "/v1/activity", true}, {"GET", "/v1/activity?", false}, {"GET", "/v1/activity?ips=1", false}, {"POST", "/v1/activity", false}} {
		w := httptest.NewRecorder()
		Handler(&recordingAdmin{}).ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if (w.Code == 200) != tc.ok {
			t.Error(tc, w.Code)
		}
	}
}

func TestSleepCannotSupplyPage(t *testing.T) {
	a := &recordingAdmin{}
	w := httptest.NewRecorder()
	Handler(a).ServeHTTP(w, httptest.NewRequest("POST", "/v1/routes", strings.NewReader(`{"routes":[{"domain":"a.example","traffic":"0123456789abcdef0123456789abcdef","asleep":true,"body":"{env.PATH}"}]}`)))
	if w.Code != 400 || a.calls != 0 {
		t.Fatal(w.Code)
	}
}
