package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"google.golang.org/grpc"
)

func TestSleepFlag(t *testing.T) {
	for raw, want := range map[string]int{"0": 0, "5m": 5, "30m": 30, "168h": 10080, "-5m": -1, "4m": -1, "5m1s": -1, "169h": -1} {
		n, err := sleepMinutes(raw)
		if (err != nil) != (want < 0) || err == nil && int(n) != want {
			t.Error(raw, n, err)
		}
	}
	n := uint32(30)
	req := &kadranv1.UpdateAppRequest{SleepAfterMinutes: &n}
	if isEmptyUpdate(req) || sleepApplied(req, &kadranv1.AppSpec{}) == nil {
		t.Fatal("eski sunucu")
	}
}

func TestSleepFlagAndShow(t *testing.T) {
	out := new(bytes.Buffer)
	c := &cli{stdout: out, stderr: out}
	fs, opts := c.appUpdateFlagSet()
	if err := fs.Parse([]string{"-sleep-after", "30m", "web"}); err != nil || opts.v.sleep == nil || *opts.v.sleep != 30 {
		t.Fatal(out)
	}
	c.printApp(&kadranv1.GetAppResponse{App: &kadranv1.App{Spec: &kadranv1.AppSpec{AppId: "web", SleepAfterMinutes: 30}, AsleepSinceUnix: 123}})
	if !strings.Contains(out.String(), "Sleeping") || !strings.Contains(out.String(), "30m") {
		t.Fatal(out)
	}
}

func TestSleepOldServerCannotConfirm(t *testing.T) {
	rpc := &fakeRedirectRPC{old: true}
	c, out, stderr := redirectCLI(rightDNS, rpc)
	if code := c.runAppUpdate(t.Context(), []string{"-sleep-after", "30m", "web", "kimse@203.0.113.10"}); code == ExitOK || strings.Contains(out.String(), "App updated") || rpc.updated.GetSleepAfterMinutes() != 30 || !strings.Contains(stderr.String(), "sleep") {
		t.Fatal(code, out, stderr)
	}
}

type sleepRPC struct{ mcpRPC }

func (s *sleepRPC) ListApps(context.Context, *kadranv1.ListAppsRequest, ...grpc.CallOption) (*kadranv1.ListAppsResponse, error) {
	return &kadranv1.ListAppsResponse{Apps: []*kadranv1.App{{Spec: &kadranv1.AppSpec{AppId: "web"}, AsleepSinceUnix: 99}}}, nil
}
func (s *sleepRPC) UpdateApp(_ context.Context, r *kadranv1.UpdateAppRequest, _ ...grpc.CallOption) (*kadranv1.UpdateAppResponse, error) {
	spec := &kadranv1.AppSpec{AppId: r.GetAppId(), SleepAfterMinutes: r.GetSleepAfterMinutes()}
	return &kadranv1.UpdateAppResponse{App: &kadranv1.App{Spec: spec}}, nil
}
func TestSleepStatusListAndWarning(t *testing.T) {
	c, out, stderr := newTestCLI("")
	c.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
		return client.NewWithRPC(&sleepRPC{}), nil, nil
	}
	if c.runStatus(t.Context(), nil) != ExitOK || !strings.Contains(out.String(), "Sleeping   web") {
		t.Fatal(out, stderr)
	}
	out.Reset()
	if c.runAppList(t.Context(), nil) != ExitOK || !strings.Contains(out.String(), "Sleeping") {
		t.Fatal(out, stderr)
	}
	if c.runAppUpdate(t.Context(), []string{"-sleep-after", "30m", "web"}) != ExitOK || !strings.Contains(stderr.String(), "scheduled jobs") || !strings.Contains(stderr.String(), "internal network") {
		t.Fatal(out, stderr)
	}
}
