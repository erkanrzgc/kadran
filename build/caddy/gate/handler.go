// Package gate, bir uygulamanın önünde Kadran'ın ürettiği parolayı sorar
// (K-193). Kendi girişi olmayan uygulamalar içindir.
package gate

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

func init() { caddy.RegisterModule(&Handler{}) }

// cookieName: `__Host-` öneki tarayıcıya çerezi yalnız HTTPS'ten, yalnız bu
// alan adına bağlı kabul ettirir; komşu bir alt ad yerine yenisini koyamaz.
const cookieName = "__Host-kadran-gate"

const cookieMaxAge = 30 * 24 * 60 * 60

// Handler, parolayı bilmeyen isteği uygulamaya ulaştırmaz.
type Handler struct {
	// SHA256, parolanın özeti. Parolanın kendisi sunucuda durmaz.
	SHA256 string `json:"sha256"`

	want []byte
}

// CaddyModule, modülün kaydı.
func (*Handler) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{ID: "http.handlers.kadran_gate", New: func() caddy.Module { return new(Handler) }}
}

// Provision, bozuk özeti reddeder: kapı sessizce açık kalmaz.
func (h *Handler) Provision(caddy.Context) error {
	want, err := hex.DecodeString(h.SHA256)
	if err != nil || len(want) != sha256.Size {
		return fmt.Errorf("invalid gate hash")
	}
	h.want = want
	return nil
}

// ServeHTTP, parolayı Basic başlığında ya da önceki girişin çerezinde arar.
//
// Çerez gerekli: uygulamanın kendi Authorization başlığı ve başlık
// gönderemeyen WebSocket bağlantıları da geçebilsin. İkisi de uygulamaya
// iletilmez.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	// Birden çok başlıkta yalnız ilki denetlenirdi; öbürü uygulamaya sızardı.
	if len(r.Header.Values("Authorization")) > 1 {
		http.Error(w, "More than one Authorization header.", http.StatusBadRequest)
		return nil
	}
	known := false
	for _, c := range r.CookiesNamed(cookieName) {
		known = known || h.matches(c.Value)
	}
	_, password, basic := r.BasicAuth()
	basic = basic && h.matches(password)
	if !known && !basic {
		w.Header().Set("WWW-Authenticate", `Basic realm="Kadran", charset="UTF-8"`)
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "This app is protected by a password.", http.StatusUnauthorized)
		return nil
	}
	if basic {
		r.Header.Del("Authorization")
	}
	dropCookie(r)
	if !known {
		http.SetCookie(w, &http.Cookie{
			Name: cookieName, Value: password, Path: "/", MaxAge: cookieMaxAge,
			Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		})
	}
	// Trafik sayacı kapının önündeyse reddedilen istekler yalnız rapora girer.
	if counter, ok := w.(interface{ BeginActivity() }); ok {
		counter.BeginActivity()
	}
	return next.ServeHTTP(&privateWriter{ResponseWriterWrapper: &caddyhttp.ResponseWriterWrapper{ResponseWriter: w}}, r)
}

func (h *Handler) matches(password string) bool {
	sum := sha256.Sum256([]byte(password))
	return subtle.ConstantTimeCompare(sum[:], h.want) == 1
}

// dropCookie, kapının çerezini istekten çıkarır; öbürleri olduğu gibi kalır.
func dropCookie(r *http.Request) {
	var kept []string
	for _, line := range r.Header.Values("Cookie") {
		parts := slices.DeleteFunc(strings.Split(line, ";"), func(part string) bool {
			name, _, _ := strings.Cut(part, "=")
			return strings.TrimSpace(name) == cookieName
		})
		if rest := strings.TrimSpace(strings.Join(parts, ";")); rest != "" {
			kept = append(kept, rest)
		}
	}
	r.Header.Del("Cookie")
	for _, line := range kept {
		r.Header.Add("Cookie", line)
	}
}

// privateWriter, yanıtı ortak önbelleklere kapatır: Cloudflare gibi bir ara
// sunucu bir kez aldığı dosyayı parolasız ziyaretçiye verebilirdi.
type privateWriter struct {
	*caddyhttp.ResponseWriterWrapper
	wrote bool
}

func (w *privateWriter) WriteHeader(code int) {
	if !w.wrote && (code >= http.StatusOK || code == http.StatusSwitchingProtocols) {
		w.wrote = true
		header := w.Header()
		header.Set("Cache-Control", privateCache(header.Values("Cache-Control")))
		header.Set("CDN-Cache-Control", "no-store")
		header.Del("Cloudflare-CDN-Cache-Control")
	}
	w.ResponseWriterWrapper.WriteHeader(code)
}

func (w *privateWriter) Write(p []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriterWrapper.Write(p)
}

func (w *privateWriter) ReadFrom(r io.Reader) (int64, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriterWrapper.ReadFrom(r)
}

// FlushError, başlık yazılmadan boşaltılan yanıtın da kurala uymasını sağlar.
func (w *privateWriter) FlushError() error {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	err := http.NewResponseController(w.ResponseWriterWrapper).Flush()
	if errors.Is(err, http.ErrNotSupported) {
		return nil
	}
	return err
}

func privateCache(lines []string) string {
	out := []string{"private"}
	for _, part := range strings.Split(strings.Join(lines, ","), ",") {
		part = strings.TrimSpace(part)
		name, _, _ := strings.Cut(strings.ToLower(part), "=")
		if part != "" && name != "public" && name != "private" && name != "s-maxage" {
			out = append(out, part)
		}
	}
	return strings.Join(out, ", ")
}

var (
	_ caddy.Provisioner           = (*Handler)(nil)
	_ caddyhttp.MiddlewareHandler = (*Handler)(nil)
)
