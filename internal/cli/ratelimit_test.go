package cli

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc"

	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func TestRateLimitFlag(t *testing.T) {
	for raw, want := range map[string]int{"0": 0, "30": 30, "100000": 100000, "29": -1, "100001": -1, "-1": -1, "60/m": -1, "": -1, "4294967356": -1} {
		n, err := rateLimit(raw)
		if (err != nil) != (want < 0) || err == nil && int(n) != want {
			t.Error(raw, n, err)
		}
	}
}

type limitRPC struct {
	mcpRPC
	old bool
	got *kadranv1.UpdateAppRequest
}

func (l *limitRPC) UpdateApp(_ context.Context, r *kadranv1.UpdateAppRequest, _ ...grpc.CallOption) (*kadranv1.UpdateAppResponse, error) {
	l.got = r
	spec := &kadranv1.AppSpec{AppId: r.GetAppId()}
	if !l.old {
		spec.RequestLimit = r.GetRequestLimit()
	}
	return &kadranv1.UpdateAppResponse{App: &kadranv1.App{Spec: spec}}, nil
}

func TestRateLimitUpdate(t *testing.T) {
	for _, c := range []struct {
		value string
		old   bool
		code  int
		want  string
	}{
		{"60", false, ExitOK, "Limit   : 60 requests a minute from one visitor"},
		{"0", false, ExitOK, "Limit   : off"},
		{"60", true, ExitError, "did not save the request limit"},
		{"5", false, ExitUsage, "from 30 to 100000"},
	} {
		cl, out, stderr := newTestCLI("")
		rpc := &limitRPC{old: c.old}
		cl.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
			return client.NewWithRPC(rpc), nil, nil
		}
		code := cl.runAppUpdate(t.Context(), []string{"-rate-limit", c.value, "web"})
		if text := out.String() + stderr.String(); code != c.code || !strings.Contains(text, c.want) || c.old && strings.Contains(text, "App updated") {
			t.Errorf("%s: çıkış %d, %s", c.value, code, text)
		}
		if (rpc.got != nil) != (c.code != ExitUsage) || rpc.got != nil && rpc.got.RequestLimit == nil {
			t.Errorf("%s: istek %v", c.value, rpc.got)
		}
	}
}

func TestRateLimitShow(t *testing.T) {
	c, out, _ := newTestCLI("")
	c.printApp(&kadranv1.GetAppResponse{App: &kadranv1.App{Spec: &kadranv1.AppSpec{AppId: "web", RequestLimit: 120}}})
	if !strings.Contains(out.String(), "120 requests a minute") {
		t.Error(out)
	}
}
