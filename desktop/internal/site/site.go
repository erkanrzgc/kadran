// Package site, uygulama alan adını masaüstünden ölçer.
package site

import (
	"context"
	"crypto/tls"
	"crypto/x509"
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
	// Sunulan sertifikanın bitişi (RFC 3339, UTC); bağlantı kurulamadıysa boş.
	CertificateExpires string `json:"certificateExpires,omitempty"`
	// Alan adının baktığı yer: "server", "elsewhere", "missing"; bilinmiyorsa boş.
	Points string `json:"points,omitempty"`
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
type resolveFunc func(context.Context, string, string) ([]netip.Addr, error)

func safeDial(resolve resolveFunc, dial dialFunc) dialFunc {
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

// checkTimeout, bir ölçümün DNS'ten yanıt başlıklarına kadar bütün süresi.
const checkTimeout = 5 * time.Second

var slots = make(chan struct{}, 8)

// Check, siteyi ve alan adının server'a (SSH hedefinin adresi) bakıp bakmadığını ölçer.
func Check(domain, server string) Result {
	return check(domain, server, net.DefaultResolver.LookupNetIP, nil)
}

// pointsTo, alan adının adreslerini sunucununkilerle karşılaştırır. Araya bir
// vekil (ör. Cloudflare) giren alan adı da "elsewhere" çıkar: bu, hata demek
// değildir. Sunucunun genel adresi bilinmiyorsa (SSH takma adı, yerel ağ) ya
// da DNS sorulamadıysa boş döner.
func pointsTo(ctx context.Context, resolve resolveFunc, domain, server string) string {
	if resolve == nil || server == "" {
		return ""
	}
	own, err := netip.ParseAddr(server)
	hosts := []netip.Addr{own}
	if err != nil {
		if !Valid(server) {
			return ""
		}
		if hosts, err = resolve(ctx, "ip", server+"."); err != nil {
			return ""
		}
	}
	known := map[netip.Addr]bool{}
	for _, ip := range hosts {
		if public(ip) {
			known[ip.Unmap()] = true
		}
	}
	if len(known) == 0 {
		return ""
	}
	ips, err := resolve(ctx, "ip", domain+".")
	if err != nil {
		var dns *net.DNSError
		if errors.As(err, &dns) && dns.IsNotFound {
			return "missing"
		}
		return ""
	}
	for _, ip := range ips {
		if known[ip.Unmap()] {
			return "server"
		}
	}
	return "elsewhere"
}

func (r *Result) certificate(chain []*x509.Certificate) {
	if len(chain) > 0 {
		r.CertificateExpires = chain[0].NotAfter.UTC().Format(time.RFC3339)
	}
}

func check(domain, server string, resolve resolveFunc, tr http.RoundTripper) (r Result) {
	r.State = "no_answer"
	if !Valid(domain) {
		return
	}
	// Sıra beklenirken süre işlemez: yer tutan her istek en çok 5 saniye sürer.
	slots <- struct{}{}
	defer func() { <-slots }()
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	points := make(chan string, 1)
	go func() { points <- pointsTo(ctx, resolve, domain, server) }()
	defer func() { r.Points = <-points }()
	r.measure(ctx, domain, tr)
	return
}

// newTransport, bütün bağlantıyı ölçümün süresine bağlar. Transport bağlantıyı
// istekten bağımsız kurabilir: istek bitince TLS el sıkışmasını yarım bırakan
// bir site bağlantıyı ve goroutine'i açık tutardı. Son tarih bağlantının
// kendisinde olduğu için TCP, TLS ve yanıt aynı anda biter.
func newTransport(ctx context.Context, dial dialFunc) *http.Transport {
	return &http.Transport{
		DialContext: func(_ context.Context, network, address string) (net.Conn, error) {
			conn, err := dial(ctx, network, address)
			if err != nil {
				return nil, err
			}
			if deadline, ok := ctx.Deadline(); ok {
				if err := conn.SetDeadline(deadline); err != nil {
					conn.Close()
					return nil, err
				}
			}
			return conn, nil
		},
		TLSHandshakeTimeout: checkTimeout, DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 65536,
	}
}

func (r *Result) measure(ctx context.Context, domain string, tr http.RoundTripper) {
	start := time.Now()
	defer func() { r.DurationMS = time.Since(start).Milliseconds() }()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+domain+"/", nil)
	if err != nil {
		return
	}
	if tr == nil {
		tr = newTransport(ctx, safeDial(net.DefaultResolver.LookupNetIP, (&net.Dialer{Timeout: dialTimeout}).DialContext))
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		var cert *tls.CertificateVerificationError
		if errors.As(err, &cert) {
			r.State = "certificate_problem"
			r.certificate(cert.UnverifiedCertificates)
		}
		return
	}
	resp.Body.Close()
	if resp.TLS != nil {
		r.certificate(resp.TLS.PeerCertificates)
	}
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
}
