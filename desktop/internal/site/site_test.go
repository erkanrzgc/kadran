package site

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"testing"
	"time"
)

func TestDial(t *testing.T) {
	if !public(netip.MustParseAddr("::ffff:8.8.8.8")) {
		t.Fatal("genel IPv4")
	}
	for _, s := range []string{"127.0.0.1", "10.1.1.1", "169.254.1.1", "100.64.1.2", "224.0.0.1", "0.0.0.0", "192.0.2.1", "::1", "fc00::1", "fe80::1", "::ffff:10.1.1.1", "64:ff9b::7f00:1", "64:ff9b:1::1", "2002:7f00:1::", "2001:db8::1", "3fff::1"} {
		if public(netip.MustParseAddr(s)) {
			t.Fatal(s)
		}
	}
	n := 0
	calls := 0
	d := safeDial(func(context.Context, string, string) ([]netip.Addr, error) {
		n++
		ip := "8.8.8.8"
		if n > 1 {
			ip = "10.0.0.1"
		}
		return []netip.Addr{netip.MustParseAddr(ip)}, nil
	}, func(_ context.Context, _, addr string) (net.Conn, error) {
		calls++
		if addr != "8.8.8.8:443" {
			t.Fatal(addr)
		}
		return nil, errors.New("stop")
	})
	for range 2 {
		_, _ = d(context.Background(), "tcp", "example.org:443")
	}
	if calls != 1 || n != 2 {
		t.Fatal(n, calls)
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type unreadBody struct{ t *testing.T }

func (b unreadBody) Read([]byte) (int, error) { b.t.Fatal("gövde okundu"); return 0, nil }

func (unreadBody) Close() error { return nil }

func TestConcurrency(t *testing.T) {
	entered := make(chan struct{}, 10)
	release := make(chan struct{})
	done := make(chan struct{}, 10)
	for range 10 {
		go func() {
			check("example.org", "", nil, transport(func(*http.Request) (*http.Response, error) {
				entered <- struct{}{}
				<-release
				return nil, errors.New("offline")
			}))
			done <- struct{}{}
		}()
	}
	for range 8 {
		select {
		case <-entered:
		case <-time.After(time.Second):
			close(release)
			t.Fatal("sekiz istek başlamadı")
		}
	}
	select {
	case <-entered:
		t.Error("sınır aşıldı")
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	for range 10 {
		<-done
	}
}

// Sırada geçen süre sitenin yanıt süresine katılmaz ve yanıtsız sayılmasına yol açmaz.
func TestQueueTimeIsNotMeasured(t *testing.T) {
	for range cap(slots) {
		slots <- struct{}{}
	}
	done := make(chan Result)
	go func() {
		done <- check("example.org", "", nil, transport(func(q *http.Request) (*http.Response, error) {
			if deadline, _ := q.Context().Deadline(); time.Until(deadline) < 4900*time.Millisecond {
				t.Error("sıra, isteğin süresinden yedi")
			}
			return &http.Response{StatusCode: 200, Body: unreadBody{t}}, nil
		}))
	}()
	time.Sleep(300 * time.Millisecond)
	for range cap(slots) {
		<-slots
	}
	if r := <-done; r.State != "open" || r.DurationMS >= 250 {
		t.Fatal(r)
	}
}

func TestCheck(t *testing.T) {
	for _, d := range []string{"localhost", "127.0.0.1", "x.test/a", "x.test:443", "a@x.org", "x.test?y", "x.test."} {
		if Valid(d) {
			t.Fatal(d)
		}
	}
	for code, state := range map[int]string{200: "open", 302: "open", 404: "responds", 503: "error", 0: "no_answer", -1: "certificate_problem"} {
		n := 0
		r := check("example.org", "", nil, transport(func(q *http.Request) (*http.Response, error) {
			n++
			deadline, ok := q.Context().Deadline()
			if !ok || time.Until(deadline) > 5*time.Second || q.URL.String() != "https://example.org/" || q.Method != "GET" || q.Header.Get("Cookie")+q.Header.Get("Authorization") != "" {
				t.Fatal(q)
			}
			if code == -1 {
				return nil, &tls.CertificateVerificationError{Err: errors.New("cert")}
			}
			if code == 0 {
				return nil, errors.New("offline")
			}
			return &http.Response{StatusCode: code, Header: http.Header{"Location": {"https://other.org"}}, Body: unreadBody{t}}, nil
		}))
		if n != 1 || r.State != state || code >= 400 && r.Code != code {
			t.Fatal(n, r)
		}
	}
}

func TestCertificateExpiry(t *testing.T) {
	end := time.Date(2027, 3, 1, 12, 0, 0, 0, time.FixedZone("x", 3600))
	chain := []*x509.Certificate{{NotAfter: end}, {NotAfter: end.AddDate(5, 0, 0)}}
	good := check("example.org", "", nil, transport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: unreadBody{t}, TLS: &tls.ConnectionState{PeerCertificates: chain}}, nil
	}))
	if good.CertificateExpires != "2027-03-01T11:00:00Z" {
		t.Fatal(good)
	}
	// Süresi geçmiş sertifikada da tarih yazılır: "Certificate problem" nedenini gösterir.
	bad := check("example.org", "", nil, transport(func(*http.Request) (*http.Response, error) {
		return nil, &tls.CertificateVerificationError{Err: errors.New("expired"), UnverifiedCertificates: chain}
	}))
	if bad.State != "certificate_problem" || bad.CertificateExpires != "2027-03-01T11:00:00Z" {
		t.Fatal(bad)
	}
}

func TestPointsTo(t *testing.T) {
	addr := func(list ...string) []netip.Addr {
		out := []netip.Addr{}
		for _, s := range list {
			out = append(out, netip.MustParseAddr(s))
		}
		return out
	}
	gone := &net.DNSError{IsNotFound: true}
	names := map[string][]netip.Addr{
		"app.example.org.": addr("::ffff:8.8.8.8", "2001:4860::1"), "proxied.example.org.": addr("1.1.1.1"),
		"server.example.org.": addr("8.8.8.8"), "lan.example.org.": addr("10.0.0.5"),
	}
	resolve := func(_ context.Context, network, name string) ([]netip.Addr, error) {
		if network != "ip" {
			t.Fatal(network)
		}
		if name == "slow.example.org." {
			return nil, &net.DNSError{IsTimeout: true}
		}
		if ips := names[name]; ips != nil {
			return ips, nil
		}
		return nil, gone
	}
	for _, c := range []struct{ domain, server, want string }{
		{"app.example.org", "8.8.8.8", "server"},
		{"app.example.org", "server.example.org", "server"},
		{"proxied.example.org", "8.8.8.8", "elsewhere"},
		{"none.example.org", "8.8.8.8", "missing"},
		// Sorulamayan ya da karşılaştırılamayan durumda iddia yok.
		{"slow.example.org", "8.8.8.8", ""},
		{"app.example.org", "", ""},
		{"app.example.org", "my-alias", ""},
		{"app.example.org", "10.0.0.5", ""},
		{"app.example.org", "lan.example.org", ""},
	} {
		if got := pointsTo(context.Background(), resolve, c.domain, c.server); got != c.want {
			t.Errorf("%s -> %s: %q, beklenen %q", c.domain, c.server, got, c.want)
		}
	}
	r := check("app.example.org", "8.8.8.8", resolve, transport(func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") }))
	if r.State != "no_answer" || r.Points != "server" {
		t.Fatal("yanıtsız sitede de DNS bilgisi olmalı", r)
	}
}

// TCP'yi kabul edip TLS'e hiç yanıt vermeyen site: ölçüm bitince bağlantı da kapanır.
func TestStalledHandshakeIsClosed(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	closed := make(chan error, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			closed <- err
			return
		}
		defer c.Close()
		_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
		for buf := make([]byte, 4096); err == nil; {
			_, err = c.Read(buf)
		}
		closed <- err
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	var r Result
	r.State = "no_answer"
	r.measure(ctx, "example.org", newTransport(ctx, func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, l.Addr().String())
	}))
	var timeout net.Error
	select {
	case err := <-closed:
		if errors.As(err, &timeout) && timeout.Timeout() || r.State != "no_answer" {
			t.Fatal("bağlantı açık kaldı:", err, r)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("hiç bağlanılmadı")
	}
}

func TestDialRules(t *testing.T) {
	dialed := 0
	d := safeDial(func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	}, func(context.Context, string, string) (net.Conn, error) { dialed++; return nil, errors.New("stop") })
	for _, address := range []string{"example.org:80", "example.org:22", "localhost:443", "8.8.8.8:443"} {
		_, _ = d(context.Background(), "tcp", address)
	}
	if dialed != 0 {
		t.Fatal(dialed)
	}
	// Yanıt vermeyen ilk adresten sonra ikincisine süre kalır.
	if 2*dialTimeout >= checkTimeout {
		t.Fatal(dialTimeout)
	}
}
