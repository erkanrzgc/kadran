package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/grpc"

	"github.com/erkanrzgc/kadran/internal/catalog"
	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

type oldPartsServer struct{ *installRPC }

func (s oldPartsServer) CreateApp(ctx context.Context, r *v1.CreateAppRequest, opts ...grpc.CallOption) (*v1.CreateAppResponse, error) {
	resp, err := s.installRPC.CreateApp(ctx, r, opts...)
	resp.App.Spec.Parts = nil
	s.app = &v1.GetAppResponse{App: resp.App}
	return resp, err
}

func TestOldServerStopsBeforeDeploy(t *testing.T) {
	s := oldPartsServer{roomyServer()}
	spec := notesSpec(t)
	spec.Parts = &v1.AppParts{Items: []*v1.AppPart{{Name: "mysql"}}}
	c, _, errs := dbCLI()
	if c.tryInstall(t.Context(), s, notesRecipe, spec, "") == ExitOK || len(s.calls) != 1 || !strings.Contains(errs.String(), "parts") {
		t.Fatalf("calls %v, %s", s.calls, errs)
	}
}

func TestShowParts(t *testing.T) {
	c, out, _ := dbCLI()
	spec := notesSpec(t)
	spec.Parts = &v1.AppParts{Items: []*v1.AppPart{{Name: "mysql", Port: 3306, Env: map[string]string{"PASS": "never-print"}}, {Name: "search", Port: 9200}}}
	c.printApp(&v1.GetAppResponse{App: &v1.App{Spec: spec}, Parts: []*v1.AppPartStatus{{Name: "mysql", Running: true}, {Name: "search", Detail: "not running"}}})
	got := out.String()
	for _, want := range []string{"mysql:3306", "running", "search:9200", "not running"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(got, "never-print") {
		t.Fatal("secret")
	}
}

func TestCreatePartsFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "parts.json")
	if err := os.WriteFile(file, []byte(`{"items":[{"name":"mysql","port":3306,"env":{"DB_PASS":"never-print"}}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	rpc := &fakeRedirectRPC{}
	c, out, errs := redirectCLI(rightDNS, rpc)
	code := c.runAppCreate(t.Context(), []string{"-repo", "github.com/u/r", "-parts", file, "-json", "web", "a@203.0.113.10"})
	if code != ExitOK || len(rpc.created.GetParts().GetItems()) != 1 || strings.Contains(out.String(), "never-print") {
		t.Errorf("code %d %s", code, errs)
	}
}

func TestOldServerResume(t *testing.T) {
	recipe := catalog.All()[0]
	spec := notesSpec(t)
	spec.DockerfilePath = recipe.DockerfilePath()
	rpc := roomyServer()
	rpc.app = &v1.GetAppResponse{App: &v1.App{Spec: spec}}
	wanted := notesSpec(t)
	wanted.Parts = &v1.AppParts{Items: []*v1.AppPart{{Name: "mysql"}}}
	c, _, errs := dbCLI()
	if c.tryInstall(t.Context(), rpc, recipe, wanted, "") == ExitOK || len(rpc.calls) != 0 || !strings.Contains(errs.String(), "parts") {
		t.Errorf("calls %v", rpc.calls)
	}
}

func TestShowJSONHidesPartValues(t *testing.T) {
	spec := notesSpec(t)
	spec.Parts = &v1.AppParts{Items: []*v1.AppPart{{Name: "mysql", Env: map[string]string{"PASS": "never-print"}}}}
	c, out, errs := redirectCLI(rightDNS, &fakeRedirectRPC{show: spec})
	if c.runAppShow(t.Context(), []string{"-json", "web", "a@203.0.113.10"}) != ExitOK || strings.Contains(out.String(), "never-print") || spec.Parts.Items[0].Env["PASS"] != "never-print" {
		t.Errorf("unsafe show: %s", errs)
	}
}
