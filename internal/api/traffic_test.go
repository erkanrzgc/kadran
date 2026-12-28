package api

import (
	"context"
	"errors"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/proxydrv"
)

type fakeTraffic struct {
	report *proxydrv.Traffic
	err    error
	key    string
	ips    bool
	asked  int
	// deadline, okumanın süresinin sınırlı olduğu.
	deadline bool
}

func (f *fakeTraffic) Traffic(ctx context.Context, key string, withIPs bool) (*proxydrv.Traffic, error) {
	f.asked++
	f.key, f.ips = key, withIPs
	_, f.deadline = ctx.Deadline()
	return f.report, f.err
}

func trafficServer(t *testing.T, f *fakeTraffic) (*Server, string) {
	t.Helper()
	srv, db := newDeployServer(t, &fakeExec{})
	srv.traffic = f
	if _, err := srv.CreateApp(context.Background(), &kadranv1.CreateAppRequest{Spec: testSpec()}); err != nil {
		t.Fatal(err)
	}
	app, err := db.GetApp(context.Background(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	return srv, proxydrv.TrafficKey("blog", app.CreatedAt)
}

func TestTrafficNamesOnlyExistingApps(t *testing.T) {
	f := &fakeTraffic{}
	srv, key := trafficServer(t, f)
	const gone = "ffffffffffffffffffffffffffffffff"
	f.report = &proxydrv.Traffic{
		At: 7, Requests: []uint32{1, 2}, Errors: []uint32{0, 1}, Other: 4, Streams: 5, Client: 14, Timed: 15, AvgMicro: 6, P95Micro: 8,
		Codes:    []proxydrv.TrafficCode{{Code: 502, Count: 9}},
		Pages:    []proxydrv.TrafficPage{{Key: gone, Path: "/old", Count: 1}, {Key: key, Path: "/new", Count: 2}},
		Visitors: []proxydrv.TrafficVisitor{{Key: gone, IP: "203.0.113.8", Count: 1, Seen: 1}, {Key: key, IP: "203.0.113.7", Count: 3, Seen: 11}},
		Apps:     []proxydrv.TrafficApp{{Key: gone, Count: 1}, {Key: key, Count: 12, Errors: 13}},
	}
	resp, err := srv.GetTraffic(context.Background(), &kadranv1.GetTrafficRequest{IncludeVisitors: true})
	if err != nil {
		t.Fatal(err)
	}
	if f.key != "" || !f.ips || !f.deadline {
		t.Errorf("sorgu: anahtar %q, adres %v, süre sınırı %v", f.key, f.ips, f.deadline)
	}
	if resp.GetAtUnixMs() != 7 || len(resp.GetRequests()) != 2 || resp.GetErrors()[1] != 1 || resp.GetOtherCodes() != 4 || resp.GetStreams() != 5 ||
		resp.GetClientErrors() != 14 || resp.GetTimed() != 15 || resp.GetAverageUs() != 6 || resp.GetP95Us() != 8 || resp.GetCodes()[0].GetCode() != 502 || resp.GetCodes()[0].GetCount() != 9 {
		t.Errorf("sayılar: %v", resp)
	}
	if len(resp.GetPages()) != 1 || len(resp.GetVisitors()) != 1 || len(resp.GetApps()) != 1 {
		t.Fatalf("silinen uygulamanın satırları: %v", resp)
	}
	page, visitor, app := resp.GetPages()[0], resp.GetVisitors()[0], resp.GetApps()[0]
	if page.GetAppId() != "blog" || page.GetPath() != "/new" || page.GetCount() != 2 ||
		visitor.GetAppId() != "blog" || visitor.GetIp() != "203.0.113.7" || visitor.GetCount() != 3 || visitor.GetSeenUnix() != 11 ||
		app.GetAppId() != "blog" || app.GetCount() != 12 || app.GetErrors() != 13 {
		t.Errorf("satırlar: %v", resp)
	}
}

func TestTrafficOfOneApp(t *testing.T) {
	f := &fakeTraffic{report: &proxydrv.Traffic{}}
	srv, key := trafficServer(t, f)
	if _, err := srv.GetTraffic(context.Background(), &kadranv1.GetTrafficRequest{AppId: "blog"}); err != nil {
		t.Fatal(err)
	}
	if f.key != key || f.ips {
		t.Errorf("anahtar %q, adres %v", f.key, f.ips)
	}
	// Bilinmeyen ad boş anahtara dönüşseydi bütün uygulamaların trafiği dönerdi.
	_, err := srv.GetTraffic(context.Background(), &kadranv1.GetTrafficRequest{AppId: "nope"})
	if status.Code(err) != codes.NotFound || f.asked != 1 {
		t.Errorf("bilinmeyen uygulama: %v, %d sorgu", err, f.asked)
	}
}

func TestTrafficFailureIsPlain(t *testing.T) {
	f := &fakeTraffic{err: errors.New("dial unix /run/kadran-proxy/proxy.sock: refused")}
	srv, _ := trafficServer(t, f)
	_, err := srv.GetTraffic(context.Background(), &kadranv1.GetTrafficRequest{})
	if status.Code(err) != codes.Internal || strings.Contains(err.Error(), "/run/") {
		t.Errorf("hata: %v", err)
	}
	srv.traffic = nil
	if _, err := srv.GetTraffic(context.Background(), &kadranv1.GetTrafficRequest{}); status.Code(err) != codes.Internal {
		t.Errorf("sayaçsız sunucu: %v", err)
	}
}
