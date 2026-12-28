// Package site, uygulama alan adını masaüstünden ölçer.
package site

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/desktop/internal/toolrun"
)

type Result struct {
	State      string `json:"state"`
	Code       int    `json:"code,omitempty"`
	DurationMS int64  `json:"durationMs"`
}

func Valid(host string) bool {
	if !toolrun.ValidHost(host) {
		return false
	}
	tld := host[strings.LastIndexByte(host, '.')+1:]
	return strings.ContainsAny(tld, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ") && !strings.HasPrefix(strings.ToLower(tld), "0x")
}

// IPv6 için yalnız genel tekil adres alanı. NAT64 önekleri bu alanın dışında.
var global6 = netip.MustParsePrefix("2000::/3")
var excluded = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.31.196.0/24"), netip.MustParsePrefix("192.52.193.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("192.175.48.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("2620:4f:8000::/48"), netip.MustParsePrefix("3fff::/20"),
}

func public(ip netip.Addr) bool {
	if ip.Zone() != "" {
		return false
	}
	// Çözümleyici IPv4 kaydını da eşlenmiş biçimde döndürebilir.
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Is6() && !global6.Contains(ip) {
		return false
	}
	for _, p := range excluded {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

type dialFunc func(context.Context, string, string) (net.Conn, error)

func safeDial(resolve func(context.Context, string, string) ([]netip.Addr, error), dial dialFunc) dialFunc {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		h, p, err := net.SplitHostPort(address)
		if err != nil || p != "443" || !Valid(h) {
			return nil, errors.New("invalid site")
		}
		ips, err := resolve(ctx, "ip", h+".")
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			if !public(ip) {
				continue
			}
			c, e := dial(ctx, network, net.JoinHostPort(ip.Unmap().String(), p))
			if e == nil {
				return c, nil
			}
		}
		return nil, errors.New("site unavailable")
	}
}

// Yanıtsız bir adres (ör. çalışmayan IPv6) sonrakine de süre bıraksın.
const dialTimeout = 2 * time.Second

var slots = make(chan struct{}, 8)

func Check(domain string) Result {
	return check(domain, nil)
}

func check(domain string, tr http.RoundTripper) (r Result) {
	r.State = "no_answer"
	if !Valid(domain) {
		return
	}
	// Sıra beklenirken süre işlemez: yer tutan her istek en çok 5 saniye sürer.
	slots <- struct{}{}
	defer func() { <-slots }()
	start := time.Now()
	defer func() { r.DurationMS = time.Since(start).Milliseconds() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+domain+"/", nil)
	if err != nil {
		return
	}
	if tr == nil {
		// Transport bağlantıyı istekten bağımsız başlatabilir. DNS ve TCP aynı süreyi paylaşır.
		dial := safeDial(net.DefaultResolver.LookupNetIP, (&net.Dialer{Timeout: dialTimeout}).DialContext)
		tr = &http.Transport{
			DialContext:       func(_ context.Context, network, address string) (net.Conn, error) { return dial(ctx, network, address) },
			DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 65536,
		}
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		var cert *tls.CertificateVerificationError
		if errors.As(err, &cert) {
			r.State = "certificate_problem"
		}
		return
	}
	resp.Body.Close()
	switch resp.StatusCode / 100 {
	case 2, 3:
		r.State = "open"
	case 4:
		r.State = "responds"
		r.Code = resp.StatusCode
	case 5:
		r.State = "error"
		r.Code = resp.StatusCode
	}
	return
}
