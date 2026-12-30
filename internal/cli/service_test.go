package cli

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/catalog"
	"github.com/erkanrzgc/kadran/internal/client"
	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

type serviceRPC struct {
	*installRPC
	old   bool
	saved *v1.UpdateAppRequest
	reuse string
}

func newServiceRPC() *serviceRPC {
	r := &serviceRPC{installRPC: roomyServer()}
	r.app = &v1.GetAppResponse{App: &v1.App{Spec: &v1.AppSpec{AppId: "blog", Env: map[string]string{}, Parts: &v1.AppParts{}}},
		ActiveReleaseId: proto.String("r1"), Releases: []*v1.Release{{ReleaseId: "r1", CommitSha: strings.Repeat("a", 40)}}}
	return r
}

func (r *serviceRPC) GetApp(_ context.Context, req *v1.GetAppRequest, opts ...grpc.CallOption) (*v1.GetAppResponse, error) {
	if req.ReleaseLimit != 0 {
		return nil, errors.New("live release outside the requested window")
	}
	for _, o := range opts {
		if h, ok := o.(grpc.HeaderCallOption); ok && !r.old {
			*h.HeaderAddr = metadata.Pairs("kadran-services", "1")
		}
	}
	return proto.CloneOf(r.app), nil
}

func (r *serviceRPC) UpdateApp(ctx context.Context, req *v1.UpdateAppRequest, _ ...grpc.CallOption) (*v1.UpdateAppResponse, error) {
	r.saved = req
	r.calls = append(r.calls, "update")
	if md, ok := metadata.FromOutgoingContext(ctx); ok {
		r.reuse = strings.Join(md.Get("kadran-reuse-data"), "")
	}
	s := r.app.App.Spec
	if req.AddPart != nil {
		p := proto.CloneOf(req.AddPart)
		clear(p.Env)
		s.Parts.Items = append(s.Parts.Items, p)
		for k := range req.Env {
			s.Env[k] = ""
		}
	}
	if req.RemovePart != "" {
		s.Parts.Items = nil
		for _, k := range req.UnsetEnv {
			delete(s.Env, k)
		}
	}
	return &v1.UpdateAppResponse{App: proto.CloneOf(r.app.App)}, nil
}

func TestServiceRefusesBeforeWrite(t *testing.T) {
	s, _ := catalog.FindService("mysql")
	for want, change := range map[string]func(*serviceRPC){
		"upgrade":   func(r *serviceRPC) { r.old = true },
		"MYSQL_URL": func(r *serviceRPC) { r.app.App.Spec.Env["MYSQL_URL"] = "" },
		"memory":    func(r *serviceRPC) { r.host.MemoryAvailableBytes = 128 << 20 },
		"disk":      func(r *serviceRPC) { r.disk = proto.Uint64(1) },
		"processor": func(r *serviceRPC) { r.host.Architecture = "unknown" },
		"image":     func(r *serviceRPC) { r.app.App.Spec.Image = "nginx:1" },
		"part":      func(r *serviceRPC) { r.app.App.Spec.Parts.Items = []*v1.AppPart{{Name: "mysql"}} },
	} {
		r := newServiceRPC()
		change(r)
		c, _, stderr := dbCLI()
		if c.changeService(t.Context(), r, "blog", s, serviceOpts{}) == ExitOK || len(r.calls) != 0 || !strings.Contains(strings.ToLower(stderr.String()), strings.ToLower(want)) {
			t.Errorf("%s: %v %v", want, r.calls, stderr)
		}
	}
}

func TestServiceResumeAndRemove(t *testing.T) {
	s, _ := catalog.FindService("mysql")
	r := newServiceRPC()
	r.deployed = false
	c, out, stderr := dbCLI()
	run := func(o serviceOpts) int { return c.changeService(t.Context(), r, "blog", s, o) }
	if run(serviceOpts{}) == ExitOK || r.saved == nil {
		t.Fatalf("yarım kurulum: %v", stderr)
	}
	secret := r.saved.AddPart.Env["MYSQL_PASSWORD"]
	if len(secret) != 48 || !strings.Contains(r.saved.Env["MYSQL_URL"], secret) || r.saved.AddPart.Source.CommitSha != s.Commit {
		t.Fatal("parola veya kaynak")
	}
	r.deployed = true
	if run(serviceOpts{}) != ExitOK || !slices.Equal(r.calls, []string{"update", "deploy", "deploy"}) || r.commit != strings.Repeat("a", 40) {
		t.Fatalf("devam: %v %v", r.calls, stderr)
	}
	if run(serviceOpts{remove: true}) != ExitOK || r.saved.RemovePart != "mysql" || !slices.Equal(slices.Sorted(maps.Keys(s.Connect)), r.saved.UnsetEnv) {
		t.Fatal("kaldırma")
	}
	if !strings.Contains(out.String(), "/var/lib/kadran/volumes/blog/mysql-data") || strings.Contains(out.String()+stderr.String(), secret) {
		t.Fatal("disk yolu veya gizlilik")
	}
}

func TestServiceReuseWhileOffline(t *testing.T) {
	s, _ := catalog.FindService("mysql")
	r := newServiceRPC()
	r.app.ActiveReleaseId = proto.String("")
	c, out, stderr := dbCLI()
	c.stdin = strings.NewReader("original-password\n")
	if c.changeService(t.Context(), r, "blog", s, serviceOpts{reuse: true, memory: "512Mi"}) != ExitOK || !slices.Equal(r.calls, []string{"update"}) {
		t.Fatal(stderr)
	}
	if r.reuse != "mysql" || r.saved.AddPart.Limits.MemoryBytes != 512<<20 || r.saved.AddPart.Env["MYSQL_PASSWORD"] != "original-password" || strings.Contains(out.String()+stderr.String(), "original-password") {
		t.Fatal("eski parola")
	}
}

func TestServiceListOffline(t *testing.T) {
	c, out, _ := dbCLI()
	if code := c.runService(t.Context(), []string{"list", "MONGO"}); code != ExitOK || !strings.Contains(out.String(), "mongodb") || strings.Contains(out.String(), "rabbitmq") {
		t.Fatal(out)
	}
}

func TestServiceNoDeployOnLiveApp(t *testing.T) {
	s, _ := catalog.FindService("rabbitmq")
	r := newServiceRPC()
	c, _, stderr := dbCLI()
	for _, remove := range []bool{false, true} {
		if c.changeService(t.Context(), r, "blog", s, serviceOpts{remove: remove, noDeploy: true}) != ExitOK {
			t.Fatal(stderr)
		}
	}
	if !slices.Equal(r.calls, []string{"update", "update"}) {
		t.Fatal(r.calls)
	}
}

func TestServicePartSourceRequired(t *testing.T) {
	p := &v1.AppPart{Name: "mysql", Source: &v1.AppPartSource{GitOwner: "org", GitRepo: "repo", CommitSha: strings.Repeat("b", 40)}}
	want := &v1.AppSpec{Parts: &v1.AppParts{Items: []*v1.AppPart{p}}}
	got := proto.CloneOf(want)
	got.Parts.Items[0].Source = nil
	if checkParts(want, got) == nil {
		t.Fatal("sunucu kaynağı kaydetmedi")
	}
}

type serviceLogRPC struct{ *serviceRPC }

func (r serviceLogRPC) Deploy(context.Context, *v1.DeployRequest, ...grpc.CallOption) (v1.KadranService_DeployClient, error) {
	return &fakeDeployStream{msgs: []*v1.DeployResponse{outputMsg(r.saved.Env["MYSQL_URL"])}, err: errors.New("gate failed")}, nil
}

func TestServiceDoesNotPrintContainerSecrets(t *testing.T) {
	r := serviceLogRPC{newServiceRPC()}
	s, _ := catalog.FindService("mysql")
	c, out, stderr := dbCLI()
	code := c.changeService(t.Context(), r, "blog", s, serviceOpts{})
	if code == ExitOK || r.saved == nil || !strings.Contains(stderr.String(), "gate failed") || strings.Contains(out.String()+stderr.String(), r.saved.AddPart.Env["MYSQL_PASSWORD"]) {
		t.Fatal("parola gösterildi veya hata nedeni kayboldu")
	}
}

func TestServiceWithStoreApp(t *testing.T) {
	r := newServiceRPC()
	app := r.app.App.Spec
	app.GitHost, app.GitOwner, app.GitRepo, app.GitBranch = catalog.GitHost, catalog.GitOwner, catalog.GitRepo, catalog.GitBranch
	app.DockerfilePath = "n8n/Dockerfile"
	c, _, stderr := dbCLI()
	c.dial = func(context.Context, string) (*client.Client, *v1.PingResponse, error) {
		return client.NewWithRPC(r), nil, nil
	}
	run := func(args ...string) {
		t.Helper()
		if code := c.run(t.Context(), append(args, "a@203.0.113.10")); code != ExitOK {
			t.Fatalf("%v: %s", args, stderr)
		}
	}
	run("service", "add", "-no-deploy", "blog", "mysql")
	run("deploy", "blog")
	s, _ := catalog.FindService("mysql")
	if r.commit != strings.Repeat("a", 40) || servicePart(app, "mysql").GetSource().GetCommitSha() != s.Commit {
		t.Fatal("mağaza ve servis sürümleri karıştı")
	}
	run("service", "remove", "blog", "mysql")
	if !slices.Equal(r.calls, []string{"update", "deploy", "update", "deploy"}) || len(app.Parts.Items) > 0 {
		t.Fatal(r.calls)
	}
}

func TestServiceRetryUsesSameCommit(t *testing.T) {
	r := newServiceRPC()
	r.deployed = false
	s, _ := catalog.FindService("mysql")
	c, _, stderr := dbCLI()
	if c.changeService(t.Context(), r, "blog", s, serviceOpts{}) == ExitOK || !strings.Contains(stderr.String(), "deploy -commit "+r.commit+" blog") {
		t.Fatal("yeniden deneme dalın ucunu dağıtabilir")
	}
}

func TestServiceListTakesNoServer(t *testing.T) {
	c, _, stderr := dbCLI()
	if code := c.run(t.Context(), []string{"service", "list", "-s", "dev"}); code != ExitUsage || !strings.Contains(stderr.String(), "service list") {
		t.Fatal(code, stderr)
	}
}

type serviceDiskError struct{ *serviceRPC }

func (r serviceDiskError) GetResourceUsage(context.Context, *v1.GetResourceUsageRequest, ...grpc.CallOption) (*v1.GetResourceUsageResponse, error) {
	return nil, errors.New("disk probe timed out")
}

func TestServiceErrorsKeepCause(t *testing.T) {
	if _, err := readParts(filepath.Join(t.TempDir(), "missing.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	r := serviceDiskError{newServiceRPC()}
	s, _ := catalog.FindService("mysql")
	c, _, stderr := dbCLI()
	c.changeService(t.Context(), r, "blog", s, serviceOpts{noDeploy: true})
	if !strings.Contains(stderr.String(), "disk probe timed out") {
		t.Fatal(stderr)
	}
}

func TestServiceResumeRejectsDifferentMemory(t *testing.T) {
	s, _ := catalog.FindService("mysql")
	r := newServiceRPC()
	c, _, stderr := dbCLI()
	if c.changeService(t.Context(), r, "blog", s, serviceOpts{memory: "512Mi", noDeploy: true}) != ExitOK {
		t.Fatal(stderr)
	}
	if c.changeService(t.Context(), r, "blog", s, serviceOpts{memory: "1Gi"}) == ExitOK || !slices.Equal(r.calls, []string{"update"}) {
		t.Fatal("istenmeyen ayarla dağıtıldı")
	}
}
