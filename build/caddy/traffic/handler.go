package traffic

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

func init() {
	caddy.RegisterModule(&Handler{})
	caddy.RegisterModule(admin{})
}

// scopes, uygulama anahtarı → *Scope. Caddy yeni yapılandırmayı eskisini
// bırakmadan önce kurar; sayaçlar bu yüzden her dağıtımda sıfırlanmaz.
var scopes = caddy.NewUsagePool()

var validKey = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Handler, istek ve yanıtı değiştirmeden açık bağlantıları izler,
// yanıt bitince sayar.
type Handler struct {
	Wake  bool `json:"wake,omitempty"`
	Gated bool `json:"gated,omitempty"`
	// Key, sayaçların anahtarı. Yapılandırmadan gelir: istekteki Host yeni
	// sayaç açamaz.
	Key string `json:"key"`

	scope *Scope
}

// CaddyModule, modülün kaydı.
func (*Handler) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{ID: "http.handlers.kadran_traffic", New: func() caddy.Module { return new(Handler) }}
}

// Provision, uygulamanın sayaçlarını bulur ya da açar.
func (h *Handler) Provision(caddy.Context) error {
	if !validKey.MatchString(h.Key) {
		return fmt.Errorf("invalid traffic key %q", h.Key)
	}
	scope, _ := scopes.LoadOrStore(h.Key, new(Scope))
	var ok bool
	if h.scope, ok = scope.(*Scope); !ok {
		return fmt.Errorf("traffic pool holds %T", scope)
	}
	return nil
}

// Cleanup, son kullanan yapılandırma da bırakınca sayaçları siler.
func (h *Handler) Cleanup() error {
	if h.scope == nil {
		return nil // Provision düştü; havuzda payı yok
	}
	_, err := scopes.Delete(h.Key)
	return err
}

// ServeHTTP, isteği sıradaki işleyiciye verir ve sonucunu sayar.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) (err error) {
	start := time.Now()
	// Sonraki işleyiciler yolu ve yöntemi değiştirebilir. CONNECT, HTTP/2 ve
	// HTTP/3 üzerindeki WebSocket'tir.
	path, tunnel := r.URL.Path, r.Method == http.MethodConnect
	rec := &recorder{ResponseWriterWrapper: &caddyhttp.ResponseWriterWrapper{ResponseWriter: w}, handler: h}
	if !h.Gated {
		rec.BeginActivity()
	}
	defer func() {
		if rec.active {
			h.scope.mu.Lock()
			h.scope.active--
			h.scope.mu.Unlock()
		}
	}()
	// defer: ters vekil yarıda kopan yanıtta panic ile çıkar, o istek de sayılır.
	defer func() {
		status := outcome(rec.status, err)
		contentType := rec.Header().Get("Content-Type")
		h.scope.Record(Request{
			At:     time.Now(),
			Status: status,
			Took:   time.Since(start),
			Stream: tunnel && status < http.StatusMultipleChoices || status == http.StatusSwitchingProtocols || strings.HasPrefix(contentType, "text/event-stream"),
			Page:   pageOf(r, path, status, contentType),
			IP:     peer(r.RemoteAddr),
		})
	}()
	return next.ServeHTTP(rec, r)
}

// recorder, yazılan ilk sonuç kodunu tutar. Caddy'nin kendi kaydedicisi
// kullanılmaz: 103 gibi ara yanıtı sonuç sayar, gerekmeyen bayt sayacını da
// taşır.
type recorder struct {
	*caddyhttp.ResponseWriterWrapper
	status  int
	handler *Handler
	active  bool
}

// BeginActivity, parolalı rotada yalnız kapı izin verdiğinde çağrılır.
func (w *recorder) BeginActivity() {
	if w.active {
		return
	}
	w.active = true
	h := w.handler
	h.scope.mu.Lock()
	h.scope.active++
	if h.Wake {
		h.scope.last = max(h.scope.last, time.Now().Unix())
	}
	h.scope.mu.Unlock()
}

func (w *recorder) WriteHeader(code int) {
	if code >= http.StatusOK || code == http.StatusSwitchingProtocols {
		w.wrote(code)
	}
	w.ResponseWriterWrapper.WriteHeader(code)
}

func (w *recorder) Write(p []byte) (int, error) {
	w.wrote(http.StatusOK)
	return w.ResponseWriterWrapper.Write(p)
}

func (w *recorder) ReadFrom(r io.Reader) (int64, error) {
	w.wrote(http.StatusOK)
	return w.ResponseWriterWrapper.ReadFrom(r)
}

func (w *recorder) wrote(code int) {
	if w.status == 0 {
		w.status = code
	}
}

// outcome, ziyaretçinin gördüğü durum kodu. Uygulamaya ulaşılamayınca yanıtı
// Caddy bu işleyiciden sonra yazar; o ana kadar kod yalnız hatadadır.
func outcome(written int, err error) int {
	if written != 0 {
		return written
	}
	if err == nil {
		return http.StatusOK
	}
	var failed caddyhttp.HandlerError
	if errors.As(err, &failed) && failed.StatusCode != 0 {
		return failed.StatusCode
	}
	return http.StatusInternalServerError
}

// peer, bağlantının adresi. X-Forwarded-For gibi başlıklar okunmaz: onları
// ziyaretçi yazabilir.
func peer(remote string) netip.Addr {
	at, err := netip.ParseAddrPort(remote)
	if err != nil {
		return netip.Addr{}
	}
	return at.Addr().WithZone("")
}

var (
	_ caddy.Provisioner           = (*Handler)(nil)
	_ caddy.CleanerUpper          = (*Handler)(nil)
	_ caddyhttp.MiddlewareHandler = (*Handler)(nil)
	_ caddy.Destructor            = (*Scope)(nil)
)
