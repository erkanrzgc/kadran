package cli

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc"

	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func TestAutoDeployText(t *testing.T) {
	for a, want := range map[*kadranv1.AutoDeploy]string{
		nil:                             "unknown",
		{}:                              "off",
		{Enabled: true, Branch: "main"}: "on",
		{Enabled: true, Paused: true, Branch: "main"}: "paused",
		{Enabled: true, Outcome: "interrupted"}:       "interrupted",
	} {
		if got := autoDeployText(a); !strings.Contains(got, want) {
			t.Fatalf("got %q want %q", got, want)
		}
	}
}

type autoRPC struct {
	kadranv1.KadranServiceClient
	request *kadranv1.SetAutoDeployRequest
}

func (f *autoRPC) SetAutoDeploy(_ context.Context, r *kadranv1.SetAutoDeployRequest, _ ...grpc.CallOption) (*kadranv1.SetAutoDeployResponse, error) {
	f.request = r
	return &kadranv1.SetAutoDeployResponse{AutoDeploy: &kadranv1.AutoDeploy{Enabled: r.Enabled, Branch: "main"}}, nil
}

func TestAutoDeployCommand(t *testing.T) {
	for _, arg := range []string{"on", "off"} {
		c, out, warnings := newTestCLI("")
		rpc := &autoRPC{}
		c.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
			return client.NewWithRPC(rpc), nil, nil
		}
		code := c.runApp(t.Context(), []string{"auto-deploy", arg, "blog"})
		if code != ExitOK || rpc.request.GetAppId() != "blog" || rpc.request.GetEnabled() != (arg == "on") || !strings.Contains(out.String(), "auto-deploy: "+arg) {
			t.Fatalf("code=%d request=%v output=%s %s", code, rpc.request, out, warnings)
		}
		if strings.Contains(warnings.String(), "run code") != (arg == "on") {
			t.Fatal(warnings)
		}
	}
	c, _, help := newTestCLI("")
	c.runApp(t.Context(), []string{"auto-deploy", "-h"})
	if !strings.Contains(help.String(), "on|off <app>") {
		t.Fatal(help)
	}
}
