package site

import (
	"context"
	"crypto/tls"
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
			check("example.org", transport(func(*http.Request) (*http.Response, error) {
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
		done <- check("example.org", transport(func(q *http.Request) (*http.Response, error) {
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
		r := check("example.org", transport(func(q *http.Request) (*http.Response, error) {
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
