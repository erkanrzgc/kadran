package gate

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

const password = "correct-horse-battery"

// visit, isteği kapıdan geçirir; got uygulamanın gördüğü istek, nil ise
// uygulamaya ulaşmadı.
func visit(t *testing.T, r *http.Request, app http.HandlerFunc) (*http.Response, *http.Request) {
	t.Helper()
	sum := sha256.Sum256([]byte(password))
	h := &Handler{SHA256: hex.EncodeToString(sum[:])}
	if err := h.Provision(caddy.Context{}); err != nil {
		t.Fatal(err)
	}
	var got *http.Request
	w := httptest.NewRecorder()
	next := caddyhttp.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		got = r
		if app != nil {
			app(w, r)
		}
		return nil
	})
	if err := h.ServeHTTP(w, r, next); err != nil {
		t.Fatal(err)
	}
	return w.Result(), got
}

func request(edit func(r *http.Request)) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "https://app.example.org/x", nil)
	if edit != nil {
		edit(r)
	}
	return r
}

func TestGateStopsWithoutThePassword(t *testing.T) {
	for name, edit := range map[string]func(r *http.Request){
		"başlıksız":     nil,
		"yanlış parola": func(r *http.Request) { r.SetBasicAuth("admin", password+"x") },
		"boş parola":    func(r *http.Request) { r.SetBasicAuth("admin", "") },
		"bearer":        func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+password) },
		"yanlış çerez":  func(r *http.Request) { r.AddCookie(&http.Cookie{Name: cookieName, Value: "x"}) },
		"başka çerez":   func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "kadran-gate", Value: password}) },
	} {
		t.Run(name, func(t *testing.T) {
			resp, got := visit(t, request(edit), nil)
			if resp.StatusCode != http.StatusUnauthorized || got != nil {
				t.Errorf("durum %d, uygulamaya ulaştı: %v", resp.StatusCode, got != nil)
			}
			if !strings.HasPrefix(resp.Header.Get("WWW-Authenticate"), "Basic ") || resp.Header.Get("Cache-Control") != "no-store" || len(resp.Cookies()) != 0 {
				t.Errorf("başlıklar: %v", resp.Header)
			}
		})
	}
}

// Parola uygulamaya gitmez; tarayıcı bir kez sorar, sonra çerez taşır.
func TestGateLetsThePasswordInAndHidesIt(t *testing.T) {
	resp, got := visit(t, request(func(r *http.Request) {
		r.SetBasicAuth("kim-olursa", password)
		r.Header.Set("Cookie", "session=abc")
	}), nil)
	if resp.StatusCode != http.StatusOK || got == nil {
		t.Fatalf("durum %d", resp.StatusCode)
	}
	if got.Header.Get("Authorization") != "" || got.Header.Get("Cookie") != "session=abc" {
		t.Errorf("uygulamanın gördüğü: %v", got.Header)
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("çerezler: %v", cookies)
	}
	if c := cookies[0]; c.Name != cookieName || !c.Secure || !c.HttpOnly || c.Path != "/" || c.Domain != "" || c.SameSite != http.SameSiteLaxMode {
		t.Errorf("çerez: %+v", c)
	}

	resp, got = visit(t, request(func(r *http.Request) {
		r.Header.Set("Cookie", "a=1; "+cookieName+"="+password+"; b=2")
		r.Header.Set("Authorization", "Bearer of-the-app")
	}), nil)
	if resp.StatusCode != http.StatusOK || got == nil || len(resp.Cookies()) != 0 {
		t.Fatalf("çerezle: durum %d, çerez %v", resp.StatusCode, resp.Cookies())
	}
	if got.Header.Get("Authorization") != "Bearer of-the-app" || strings.Contains(strings.Join(got.Header.Values("Cookie"), ";"), password) {
		t.Errorf("uygulamanın gördüğü: %v", got.Header)
	}
	if a, err := got.Cookie("a"); err != nil || a.Value != "1" {
		t.Errorf("uygulamanın çerezi kayboldu: %v", got.Header)
	}
	if b, err := got.Cookie("b"); err != nil || b.Value != "2" {
		t.Errorf("uygulamanın çerezi kayboldu: %v", got.Header)
	}
}

// Bir ara sunucu korunan dosyayı saklayıp parolasız ziyaretçiye vermemeli.
func TestGateKeepsAnswersOutOfSharedCaches(t *testing.T) {
	for name, tc := range map[string]struct {
		cache []string
		app   func(w http.ResponseWriter)
		want  string
	}{
		"herkese açık": {[]string{"public, max-age=60, s-maxage=600"}, func(w http.ResponseWriter) { w.WriteHeader(http.StatusOK) }, "private, max-age=60"},
		"iki satır":    {[]string{"public", "immutable"}, func(w http.ResponseWriter) { _, _ = w.Write([]byte("x")) }, "private, immutable"},
		"başlıksız":    {nil, func(w http.ResponseWriter) { _, _ = io.Copy(w, strings.NewReader("x")) }, "private"},
		"boşaltma":     {[]string{"public"}, func(w http.ResponseWriter) { _ = http.NewResponseController(w).Flush() }, "private"},
	} {
		t.Run(name, func(t *testing.T) {
			resp, _ := visit(t, request(func(r *http.Request) { r.SetBasicAuth("", password) }), func(w http.ResponseWriter, _ *http.Request) {
				for _, line := range tc.cache {
					w.Header().Add("Cache-Control", line)
				}
				w.Header().Set("Cloudflare-CDN-Cache-Control", "max-age=600")
				tc.app(w)
			})
			if got := strings.Join(resp.Header.Values("Cache-Control"), "|"); got != tc.want {
				t.Errorf("Cache-Control %q, beklenen %q", got, tc.want)
			}
			if resp.Header.Get("CDN-Cache-Control") != "no-store" || resp.Header.Get("Cloudflare-CDN-Cache-Control") != "" {
				t.Errorf("başlıklar: %v", resp.Header)
			}
		})
	}
}

// Bozuk özet kapıyı açık bırakmamalı: yapılandırma yüklenmez.
func TestGateRefusesABrokenHash(t *testing.T) {
	for _, hash := range []string{"", "abc", strings.Repeat("g", 64), strings.Repeat("a", 62)} {
		if err := (&Handler{SHA256: hash}).Provision(caddy.Context{}); err == nil {
			t.Errorf("%q kabul edildi", hash)
		}
	}
}

// Yalnız ilki denetlenirse ikincisindeki parola uygulamaya sızardı.
func TestGateRefusesTwoAuthorizationHeaders(t *testing.T) {
	resp, got := visit(t, request(func(r *http.Request) {
		r.Header.Set("Cookie", cookieName+"="+password)
		r.Header.Add("Authorization", "Bearer of-the-app")
		r.SetBasicAuth("admin", password)
		r.Header["Authorization"] = []string{"Bearer of-the-app", r.Header.Get("Authorization")}
	}), nil)
	if resp.StatusCode != http.StatusBadRequest || got != nil {
		t.Errorf("durum %d, uygulamaya ulaştı %t", resp.StatusCode, got != nil)
	}
}

// net/http adın sonundaki boşluğu kırpar; temizlik de aynı adı tanımalı.
func TestGateHidesItsCookieHoweverItIsSpaced(t *testing.T) {
	for _, cookie := range []string{cookieName + " =" + password, "  " + cookieName + "\t=" + password + " ; a=1", cookieName + `="` + password + `"`} {
		_, got := visit(t, request(func(r *http.Request) {
			r.SetBasicAuth("admin", password)
			r.Header.Set("Cookie", cookie)
		}), nil)
		if got == nil || strings.Contains(strings.Join(got.Header.Values("Cookie"), ";"), password) {
			t.Errorf("%q: uygulama parolayı gördü", cookie)
		}
	}
}
