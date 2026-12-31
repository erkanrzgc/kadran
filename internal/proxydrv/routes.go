package proxydrv

import (
	"fmt"
	"net/netip"
	"reflect"
	"strings"
)

// RouteSet is the complete capability exposed to the control plane. It has
// no handler, raw response body, file path, admin address or listener fields:
// a SitePage carries two plain texts and the broker builds the page itself.
type RouteSet struct {
	Routes []ProxyRoute `json:"routes"`
	// Redirects, Routes içindeki bir domaine 308 ile yönlenen adlardır.
	// omitempty ZORUNLU: yönlendirmesiz küme bugünkü JSON'u bayt bayt
	// üretmeli (eski aracı DisallowUnknownFields kullanıyor).
	//
	// Kanonik sıra: Routes sırasına göre gruplu, grup içinde girdi sırası.
	Redirects []ProxyRedirect `json:"redirects,omitempty"`
}

// ProxyRedirect, From adından To domainine giden 308 yönlendirmesidir.
type ProxyRedirect struct {
	From string `json:"from"`
	To   string `json:"to"`
}
type ProxyRoute struct {
	Asleep    bool            `json:"asleep,omitempty"`
	Domain    string          `json:"domain"`
	Upstreams []ProxyUpstream `json:"upstreams,omitempty"`
	// Traffic, trafik sayaçlarının anahtarı. Redirects gibi omitempty: anahtarsız
	// küme eski aracının okuduğu JSON'dur.
	Traffic string `json:"traffic,omitempty"`
	// Gate, parolanın özeti. Onu tanımayan eski aracı bütün kümeyi reddeder:
	// uygulama parolasız açılmaz.
	Gate string `json:"gate,omitempty"`
	// Limit, bir ziyaretçinin dakikadaki istek sınırı; 0 yok. Traffic ister.
	Limit uint32 `json:"limit,omitempty"`
	// Maintenance ve Error, bkz. AppRoute.
	Maintenance *SitePage `json:"maintenance,omitempty"`
	Error       *SitePage `json:"error,omitempty"`
}
type ProxyUpstream struct {
	IP   string `json:"ip"`
	Port uint32 `json:"port"`
}

// MaxRouteRequest: trafik anahtarları (rota başına 45 bayt) eklenmeden önce 1 MiB
// idi; o sınıra dayanan bir küme anahtarlarla da sığmalı.
//
// Parola özeti (rota başına 74 bayt) ve istek sınırı (15 bayt) için de aynı pay.
// Bakım ya da hata sayfası (rotada yalnız biri olur): 480 karakter, UTF-8'de en
// çok 4 bayt; JSON'da kaçırılan ASCII karakter 6 bayttır.
const MaxRouteRequest = 1<<20 + MaxRoutes*(64+80+16+6*(MaxPageTitle+MaxPageText)+48)
const MaxRoutes = 1024
const MaxRouteUpstreams = 64
const MaxRedirects = 1024

// FixedConfig constructs the only configuration the broker can load. Docker
// must use the same 172.16/12 pool permitted by kadrand's network sandbox.
func FixedConfig(set RouteSet) (*Config, error) {
	if set.Routes == nil {
		return nil, fmt.Errorf("proxy routes array is required")
	}
	if len(set.Routes) > MaxRoutes {
		return nil, fmt.Errorf("too many proxy routes")
	}
	if len(set.Redirects) > MaxRedirects {
		return nil, fmt.Errorf("too many proxy redirects")
	}
	routes := make([]AppRoute, 0, len(set.Routes))
	routeIndex := make(map[string]int, len(set.Routes))
	for i, r := range set.Routes {
		if !ValidDomain(r.Domain) {
			return nil, fmt.Errorf("invalid proxy domain %q", r.Domain)
		}
		if (!r.Asleep && r.Maintenance == nil && len(r.Upstreams) == 0) || len(r.Upstreams) > MaxRouteUpstreams {
			return nil, fmt.Errorf("invalid upstream count for %q", r.Domain)
		}
		upstreams := make([]Upstream, 0, len(r.Upstreams))
		seen := map[string]bool{}
		for _, u := range r.Upstreams {
			addr, err := netip.ParseAddr(u.IP)
			if err != nil || addr.Zone() != "" || !netip.MustParsePrefix("172.16.0.0/12").Contains(addr) {
				return nil, fmt.Errorf("upstream must be a Docker IPv4 address in 172.16.0.0/12")
			}
			if isDockerNetworkInfrastructure(addr) {
				return nil, fmt.Errorf("upstream must be a container address, not a Docker network, gateway or broadcast address")
			}
			dial, err := NewUpstream(u.IP, u.Port)
			if err != nil {
				return nil, err
			}
			if seen[dial.Dial] {
				return nil, fmt.Errorf("duplicate upstream for %q", r.Domain)
			}
			seen[dial.Dial] = true
			upstreams = append(upstreams, dial)
		}
		routes = append(routes, AppRoute{AppID: fmt.Sprintf("%04d", i), Domain: r.Domain, Upstreams: upstreams, Traffic: r.Traffic, Gate: r.Gate, Limit: r.Limit, Asleep: r.Asleep, Maintenance: r.Maintenance, Error: r.Error})
		routeIndex[r.Domain] = i
	}
	// kadrand güvenilmez: hedef kümedeki bir domain olmalı, kaynak hiçbir
	// domaine eşit olmamalı, kaynak tekrar etmemeli. Girdi sırası grup
	// içinde korunur (kanonik sıra, bkz. RouteSet.Redirects).
	seenFrom := make(map[string]bool, len(set.Redirects))
	for _, rd := range set.Redirects {
		if !ValidDomain(rd.From) || !ValidDomain(rd.To) {
			return nil, fmt.Errorf("invalid proxy redirect %q -> %q", rd.From, rd.To)
		}
		idx, ok := routeIndex[rd.To]
		if !ok {
			return nil, fmt.Errorf("redirect target %q is not a routed domain", rd.To)
		}
		if _, routed := routeIndex[rd.From]; routed {
			return nil, fmt.Errorf("redirect source %q is a routed domain", rd.From)
		}
		if seenFrom[rd.From] {
			return nil, fmt.Errorf("duplicate redirect source %q", rd.From)
		}
		seenFrom[rd.From] = true
		routes[idx].Redirects = append(routes[idx].Redirects, rd.From)
	}
	return BuildConfig(BuildOptions{Admin: Admin{Listen: "fd/3", Origins: []string{"localhost"}}, Routes: routes})
}

// isDockerNetworkInfrastructure, Docker köprü ağının ağ adresini, ağ geçidini
// (HOST'un kendisi) ve yayın adresini tanır: son sayısı 0, 1 ya da 255 olan
// adres. Upstream olmaları yalnızca ele geçmiş bir kadrand'ın Caddy'yi host'a
// yönlendirmesine yarar (B2/I6).
//
// Kural hem Kadran'ın yazdığı /24 havuzunu hem eski /16 ağlarını kapsar
// (K-205). /16'da x.y.0.255 ve x.y.1.0 gibi adresler konteynere verilebilir,
// ama Docker en küçük boş adresi seçer: ağda 250'den çok konteyner gerekir.
func isDockerNetworkInfrastructure(addr netip.Addr) bool {
	if !addr.Is4() {
		return false
	}
	last := addr.As4()[3]
	return last == 0 || last == 1 || last == 255
}

// ValidDomain, vekilin kabul ettiği alan adı kuralının TEK tanımıdır.
// API (create/update) ve proxydrv (FixedConfig) aynı işlevi kullanır: iki
// ayrı doğrulayıcı, API'nin kabul ettiği ama vekilin tüm rota kümesini
// reddettiği uygulamalar üretiyordu. Küçük harf, en az bir nokta, etiket
// başına en fazla 63 karakter ve IP sabiti DEĞİL.
func ValidDomain(domain string) bool {
	if len(domain) > 253 || !strings.Contains(domain, ".") || domain != strings.ToLower(domain) {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return false
			}
		}
	}
	_, err := netip.ParseAddr(domain)
	return err != nil
}

// redirectOf, rotanın TAM yönlendirme şekline uyup uymadığını söyler: tek
// eşleşme, tek Host, tek static_response işleyicisi, tek "Location" başlığı,
// tek değer, "https://" öneki ve "{http.request.uri}" soneki. Şekle uyup
// fazladan alan taşıyan rotayı (durum kodu, gövde) SafeRoutes sonundaki
// FixedConfig + DeepEqual yakalar; şekle hiç uymayan rota eski kontrole düşüp
// reddedilir.
func redirectOf(r Route) (from, to string, ok bool) {
	if len(r.Match) != 1 || len(r.Match[0].Host) != 1 || len(r.Handle) != 1 || r.Handle[0].Handler != "static_response" {
		return "", "", false
	}
	h := r.Handle[0]
	loc, found := h.Headers["Location"]
	if len(h.Headers) != 1 || !found || len(loc) != 1 {
		return "", "", false
	}
	const prefix, suffix = "https://", "{http.request.uri}"
	if len(loc[0]) < len(prefix)+len(suffix) || !strings.HasPrefix(loc[0], prefix) || !strings.HasSuffix(loc[0], suffix) {
		return "", "", false
	}
	return r.Match[0].Host[0], loc[0][len(prefix) : len(loc[0])-len(suffix)], true
}

// SafeRoutes validates every representable field, then exports only the typed
// route capability. It also rejects drift into unsupported handlers/settings.
func SafeRoutes(cfg *Config) (RouteSet, error) {
	set := RouteSet{Routes: []ProxyRoute{}}
	if cfg == nil {
		return set, fmt.Errorf("nil proxy config")
	}
	if cfg.Apps != nil {
		if cfg.Apps.HTTP == nil || len(cfg.Apps.HTTP.Servers) != 1 {
			return set, fmt.Errorf("unsupported proxy server configuration")
		}
		srv := cfg.Apps.HTTP.Servers[serverName]
		if srv == nil {
			return set, fmt.Errorf("unsupported proxy server")
		}
		for _, r := range srv.Routes {
			if from, to, ok := redirectOf(r); ok {
				set.Redirects = append(set.Redirects, ProxyRedirect{From: from, To: to})
				continue
			}
			if closed, ok := maintenanceRoute(r); ok {
				set.Routes = append(set.Routes, closed)
				continue
			}
			if asleep, ok := sleepRoute(r); ok {
				set.Routes = append(set.Routes, asleep)
				continue
			}
			handle, traffic := r.Handle, ""
			if len(handle) > 0 && handle[0].Handler == trafficHandler {
				// Boş anahtar "sayılmıyor" demek; öyle bir işleyici üretilmez.
				if traffic = handle[0].Key; traffic == "" {
					return set, fmt.Errorf("unsupported proxy route/handler")
				}
				handle = handle[1:]
			}
			limit, handle := takeLimit(handle)
			gate := ""
			if len(handle) > 0 && handle[0].Handler == gateHandler {
				if gate = handle[0].SHA256; gate == "" {
					return set, fmt.Errorf("unsupported proxy route/handler")
				}
				handle = handle[1:]
			}
			if len(r.Match) != 1 || len(r.Match[0].Host) != 1 || len(handle) != 2 || handle[0].Handler != "encode" || handle[1].Handler != "reverse_proxy" {
				return set, fmt.Errorf("unsupported proxy route/handler")
			}
			route := ProxyRoute{Domain: r.Match[0].Host[0], Traffic: traffic, Gate: gate, Limit: limit}
			for _, u := range handle[1].Upstreams {
				addr, err := netip.ParseAddrPort(u.Dial)
				if err != nil {
					return set, fmt.Errorf("invalid proxy dial address")
				}
				route.Upstreams = append(route.Upstreams, ProxyUpstream{IP: addr.Addr().String(), Port: uint32(addr.Port())})
			}
			set.Routes = append(set.Routes, route)
		}
		if !takeErrors(srv, set.Routes) {
			return set, fmt.Errorf("unsupported proxy error route")
		}
	}
	fixed, err := FixedConfig(set)
	if err != nil {
		return set, err
	}
	if !reflect.DeepEqual(cfg, fixed) {
		return set, fmt.Errorf("proxy config contains unsupported admin, ports, logging or handler options")
	}
	return set, nil
}

// SafeRoutes kalan bütün alanları yeniden üretilmiş yapılandırmayla karşılaştırır.
func sleepRoute(r Route) (ProxyRoute, bool) {
	limit, h := takeLimit(r.Handle)
	gate := ""
	if len(h) == 3 && h[0].Handler == gateHandler {
		gate = h[0].SHA256
		h = h[1:]
	}
	if len(r.Match) != 1 || len(r.Match[0].Host) != 1 || len(h) != 2 || !h[0].Wake || h[1].Handler != "static_response" {
		return ProxyRoute{}, false
	}
	return ProxyRoute{Domain: r.Match[0].Host[0], Asleep: true, Traffic: h[0].Key, Gate: gate, Limit: limit}, true
}

// takeLimit, baştaki istek sınırını ayırır. Sayacın anahtarını ve aralığı
// SafeRoutes sonundaki karşılaştırma denetler.
func takeLimit(handle []Handler) (uint32, []Handler) {
	if len(handle) == 0 || handle[0].Handler != limitHandler {
		return 0, handle
	}
	return handle[0].PerMinute, handle[1:]
}
