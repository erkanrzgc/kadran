// Package limit, bir ziyaretçinin uygulamaya dakikada kaç istek
// gönderebileceğini sınırlar (K-210). Sayılar bellektedir; diske, günlüğe ve
// ağa hiçbir şey yazılmaz.
package limit

import (
	"fmt"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

func init() { caddy.RegisterModule(&Handler{}) }

// counters, uygulama anahtarı → *counter. Dağıtımda yeni yapılandırma
// eskisinden önce kurulur; sayılar bu yüzden sıfırlanmaz.
var counters = caddy.NewUsagePool()

var validKey = regexp.MustCompile(`^[0-9a-f]{32}$`)

// maxVisitors, uygulama başına bir dakikada sayılan adres. Dolunca yeni adresler
// sayılmadan geçer: bu kadar çok adresten gelen yükü adres başına sınır durduramaz.
const maxVisitors = 10_000

// Handler, sınırı aşan ziyaretçinin isteğini uygulamaya ulaştırmaz.
type Handler struct {
	Key       string `json:"key"`
	PerMinute uint32 `json:"per_minute"`

	counter *counter
}

// CaddyModule, modülün kaydı.
func (*Handler) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{ID: "http.handlers.kadran_limit", New: func() caddy.Module { return new(Handler) }}
}

// Provision, uygulamanın sayacını bulur ya da açar.
func (h *Handler) Provision(caddy.Context) error {
	if !validKey.MatchString(h.Key) || h.PerMinute == 0 {
		return fmt.Errorf("invalid request limit")
	}
	c, _ := counters.LoadOrStore(h.Key, new(counter))
	var ok bool
	if h.counter, ok = c.(*counter); !ok {
		return fmt.Errorf("request limit pool holds %T", c)
	}
	return nil
}

// Cleanup, son kullanan yapılandırma da bırakınca sayacı siler.
func (h *Handler) Cleanup() error {
	if h.counter == nil {
		return nil // Provision düştü; havuzda payı yok
	}
	_, err := counters.Delete(h.Key)
	return err
}

// ServeHTTP, ziyaretçinin son bir dakikadaki isteklerine bakar.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	ip, known := visitor(r)
	if !known {
		return next.ServeHTTP(w, r)
	}
	ok, wait := h.counter.allow(ip, h.PerMinute, time.Now())
	if ok {
		return next.ServeHTTP(w, r)
	}
	seconds := strconv.Itoa(int((wait + time.Second - 1) / time.Second))
	w.Header().Set("Retry-After", seconds)
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "Too many requests. Try again in "+seconds+" seconds.", http.StatusTooManyRequests)
	return nil
}

// cloudflare, Cloudflare'in ziyaretçileri getirdiği adresler:
// https://www.cloudflare.com/ips/ (30 Aralık 2026). Listede olmayan yeni bir
// aralıktan gelenler Cloudflare'in adresiyle, yani birlikte sayılır.
var cloudflare = prefixes(
	"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22", "141.101.64.0/18", "108.162.192.0/18",
	"190.93.240.0/20", "188.114.96.0/20", "197.234.240.0/22", "198.41.128.0/17", "162.158.0.0/15", "104.16.0.0/13",
	"104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
	"2400:cb00::/32", "2606:4700::/32", "2803:f800::/32", "2405:b500::/32", "2405:8100::/32", "2a06:98c0::/29", "2c0f:f248::/32",
)

func prefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(list))
	for i, p := range list {
		out[i] = netip.MustParsePrefix(p)
	}
	return out
}

// visitor, isteği kimin gönderdiği. CF-Connecting-IP yalnız bağlantı
// Cloudflare'den geliyorsa okunur: öbürlerinde onu ziyaretçi yazabilir. IPv6'da
// /64 tek ziyaretçidir, çünkü bir ev bağlantısı o ağın tamamını kullanabilir.
func visitor(r *http.Request) (netip.Prefix, bool) {
	at, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Prefix{}, false
	}
	ip := at.Addr().Unmap().WithZone("")
	if sent := r.Header.Values("CF-Connecting-IP"); len(sent) == 1 &&
		slices.ContainsFunc(cloudflare, func(p netip.Prefix) bool { return p.Contains(ip) }) {
		if real, err := netip.ParseAddr(sent[0]); err == nil {
			ip = real.Unmap().WithZone("")
		}
	}
	bits := 32
	if ip.Is6() {
		bits = 64
	}
	p, err := ip.Prefix(bits)
	return p, err == nil
}

// counter, bir uygulamanın ziyaretçi başına sayıları. Kayan pencere: önceki
// dakikanın sayısı, son 60 saniyeye düşen payı kadar hesaba girer.
type counter struct {
	mu        sync.Mutex
	minute    int64
	now, past map[netip.Prefix]uint32
}

// Destruct, havuzun son kullanıcıdan sonra çağırdığı uç.
func (*counter) Destruct() error { return nil }

// allow, isteği sayar ya da ne kadar beklemesi gerektiğini söyler. Durdurulan
// istek sayılmaz: beklemeden yeniden deneyen de dakikada sınırı kadar geçer.
func (c *counter) allow(ip netip.Prefix, limit uint32, at time.Time) (bool, time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if minute := at.Unix() / 60; minute != c.minute || c.now == nil {
		if minute == c.minute+1 {
			c.past = c.now
		} else {
			c.past = nil
		}
		c.minute, c.now = minute, map[netip.Prefix]uint32{}
	}
	into := at.Sub(time.Unix(c.minute*60, 0))
	now, past := c.now[ip], c.past[ip]
	if weigh(now, past, into) < float64(limit) {
		if _, seen := c.now[ip]; seen || len(c.now) < maxVisitors {
			c.now[ip] = now + 1
		}
		return true, 0
	}
	return false, untilFree(now, past, limit, into)
}

func weigh(now, past uint32, into time.Duration) float64 {
	return float64(now) + float64(past)*(1-into.Minutes())
}

// untilFree, toplamın sınırın altına ineceği an: bu dakika içinde önceki
// dakikanın payı eriyince ya da sonraki dakikada bu dakikanınki eriyince.
func untilFree(now, past, limit uint32, into time.Duration) time.Duration {
	left := time.Minute - into
	if now < limit {
		share := 1 - float64(limit-now)/float64(past)
		return time.Duration(share*float64(time.Minute)) - into + time.Second
	}
	share := 1 - float64(limit)/float64(now)
	return left + time.Duration(share*float64(time.Minute)) + time.Second
}

var (
	_ caddy.Provisioner           = (*Handler)(nil)
	_ caddy.CleanerUpper          = (*Handler)(nil)
	_ caddyhttp.MiddlewareHandler = (*Handler)(nil)
	_ caddy.Destructor            = (*counter)(nil)
)
