package cli

import (
	"context"
	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"google.golang.org/grpc"
	"strings"
	"testing"
)

func TestPreviewFlags(t *testing.T) {
	rpc := &fakeRedirectRPC{}
	c, out, stderr := redirectCLI(cliResolver{"ip4 " + freeSslip: {"203.0.113.10"}}, rpc)
	c.lookupEnv = func(k string) (string, bool) { return "sensitive", k == "KEY" }
	code := c.runAppUpdate(t.Context(), []string{"-previews", "feature/*", "-preview-domain", "auto", "-preview-env", "KEY", "-preview-env-rm", "OLD", "web", "u@203.0.113.10"})
	r := rpc.updated
	if code != ExitOK || r.GetPreviews().GetDomain() != "203-0-113-10.sslip.io" || r.GetPreviews().GetBranches() != "feature/*" || r.PreviewEnv["KEY"] != "sensitive" || len(r.Env) != 0 || len(r.UnsetPreviewEnv) != 1 || strings.Contains(out.String()+stderr.String(), "sensitive") {
		t.Fatal(code, stderr, out)
	}
	if c.runAppUpdate(t.Context(), []string{"-previews", "off", "web", "u@203.0.113.10"}) != ExitOK || rpc.updated.Previews == nil || rpc.updated.Previews.Branches != "" {
		t.Fatal(stderr)
	}
}
func TestPreviewMissingEnv(t *testing.T) {
	c, out, _ := newTestCLI("")
	c.printApp(&pb.GetAppResponse{App: &pb.App{Spec: &pb.AppSpec{Env: map[string]string{"A": "", "B": ""}, Previews: &pb.AppPreviews{Branches: "*", EnvKeys: []string{"B"}}}}})
	if !strings.Contains(out.String(), "Missing in previews: A\n") {
		t.Fatal(out)
	}
}

func TestPreviewWildcardDNS(t *testing.T) {
	rpc := &fakeRedirectRPC{}
	c, _, stderr := redirectCLI(cliResolver{}, rpc)
	args := []string{"-previews", "feature/*", "-preview-domain", "pre.example.com", "web", "u@203.0.113.10"}
	if c.runAppUpdate(t.Context(), args) == ExitOK || rpc.updated != nil || !strings.Contains(stderr.String(), "*.pre.example.com") {
		t.Fatal(stderr)
	}
}

type previewRPC struct{ pb.KadranServiceClient }

func (previewRPC) ListApps(context.Context, *pb.ListAppsRequest, ...grpc.CallOption) (*pb.ListAppsResponse, error) {
	return &pb.ListAppsResponse{Apps: []*pb.App{{Spec: &pb.AppSpec{AppId: "blog-pre1", PreviewOf: "blog", PreviewBranch: "feat/a", Domain: "blog-feat-a.example.com"}}}}, nil
}
func (previewRPC) GetApp(context.Context, *pb.GetAppRequest, ...grpc.CallOption) (*pb.GetAppResponse, error) {
	return &pb.GetAppResponse{Releases: []*pb.Release{{Status: pb.ReleaseStatus_RELEASE_STATUS_FAILED}}}, nil
}
func TestPreviewFailureShownOnParent(t *testing.T) {
	c, out, _ := newTestCLI("")
	if err := c.printPreviewReleases(t.Context(), previewRPC{}, "blog"); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"feat/a", "blog-pre1", "blog-feat-a.example.com", "failed"} {
		if !strings.Contains(out.String(), s) {
			t.Fatal(out)
		}
	}
}

func TestPreviewIgnoredByOldServer(t *testing.T) {
	rpc := &fakeRedirectRPC{old: true}
	c, _, stderr := redirectCLI(cliResolver{"ip4 " + freeSslip: {"203.0.113.10"}}, rpc)
	if c.runAppUpdate(t.Context(), []string{"-previews", "*", "-preview-domain", "auto", "-replicas", "2", "web", "u@203.0.113.10"}) == ExitOK {
		t.Fatal(stderr)
	}
}
