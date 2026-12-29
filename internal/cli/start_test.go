package cli

import (
	"strings"
	"testing"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func TestStartFlags(t *testing.T) {
	rpc := &fakeRedirectRPC{}
	c, out, errs := redirectCLI(rightDNS, rpc)
	if c.runAppCreate(t.Context(), []string{"-repo", "github.com/u/r", "-start-seconds", "500", "-stop-first", "web", "a@203.0.113.10"}) != ExitOK || rpc.created.GetStartSeconds() != 500 || !rpc.created.GetStopFirst() {
		t.Fatal(errs)
	}
	c.printApp(&kadranv1.GetAppResponse{App: &kadranv1.App{Spec: rpc.created}})
	if !strings.Contains(out.String(), "500") || !strings.Contains(out.String(), "stop-first") {
		t.Error(out)
	}
	if c.runAppUpdate(t.Context(), []string{"-start-seconds", "0", "-no-stop-first", "web", "a@203.0.113.10"}) != ExitOK || rpc.updated.StartSeconds == nil || rpc.updated.StopFirst == nil || rpc.updated.GetStopFirst() {
		t.Fatal(errs)
	}
}
