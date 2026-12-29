package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/catalog"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/preview"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/vault/vaulttest"
)

func (f *fakeGit) ListBranches(context.Context, string, string) (*pb.ListBranchesResponse, error) {
	return f.page, f.err
}
func branches(names ...string) *pb.ListBranchesResponse {
	p := &pb.ListBranchesResponse{}
	for _, name := range names {
		p.Branches = append(p.Branches, &pb.GitBranch{Name: name, CommitSha: apiSHA})
	}
	return p
}
func previewServer(t *testing.T, fe *fakeExec, names ...string) (*Server, *fakeGit) {
	t.Helper()
	s, g := autoServer(t, fe, "blog")
	g.page = branches(names...)
	_, err := s.UpdateApp(t.Context(), &pb.UpdateAppRequest{AppId: "blog", Env: map[string]string{"LIVE": "production-secret"}, Previews: &pb.AppPreviews{Branches: "*", Domain: "preview.example.com"}, PreviewEnv: map[string]string{"TEST": "test-only"}})
	if err != nil {
		t.Fatal(err)
	}
	return s, g
}
func children(t *testing.T, s *Server, n int) map[string]store.App {
	t.Helper()
	rows, err := s.store.ListApps(t.Context())
	if err != nil || len(rows) != n+1 {
		t.Fatalf("apps %d, want %d: %v", len(rows), n+1, err)
	}
	got := map[string]store.App{}
	for _, a := range rows[1:] {
		if a.PreviewOf != "blog" || a.PreviewBranch != a.GitBranch {
			t.Fatal(a.ID)
		}
		got[a.GitBranch] = a
	}
	return got
}
func TestPreviewNeverCopiesParentEnvironment(t *testing.T) {
	s, _ := previewServer(t, okBuild(), "a", "b", "c")
	s.PreviewLoop(s.AutoDeployLoop()).Pass(t.Context())
	for _, a := range children(t, s, 3) {
		if len(a.Env) != 1 || a.Env["TEST"] == "" || len(a.BuildArgs)+len(a.Volumes)+len(a.Parts) != 0 {
			t.Fatal(a.ID)
		}
		id, k, v := vaulttest.Open(t, apiTestIdentity, a.Env["TEST"])
		if id != a.ID || k != "TEST" || v != "test-only" {
			t.Fatal(id, k)
		}
	}
}
func TestPreviewIncompleteListPreservesSlots(t *testing.T) {
	s, g := previewServer(t, okBuild(), "x", "y", "z")
	l := s.PreviewLoop(s.AutoDeployLoop())
	l.Pass(t.Context())
	for _, p := range []*pb.ListBranchesResponse{branches(), {Truncated: true, Branches: branches("new").Branches}, nil} {
		g.page = p
		if p == nil {
			g.err = errors.New("failed")
		}
		l.Pass(t.Context())
		if children(t, s, 3)["x"].ID == "" {
			t.Fatal("x")
		}
	}
}
func TestPreviewCollision(t *testing.T) {
	s, _ := previewServer(t, okBuild(), "feat/X", "feat-x")
	s.PreviewLoop(s.AutoDeployLoop()).Pass(t.Context())
	a := children(t, s, 2)
	if a["feat/X"].Domain == a["feat-x"].Domain || !strings.HasSuffix(a["feat/X"].Domain, ".preview.example.com") {
		t.Fatal("domain")
	}
}
func TestPreviewNeverOwnBranch(t *testing.T) {
	s, _ := previewServer(t, okBuild(), "main", "feat/a/b")
	s.PreviewLoop(s.AutoDeployLoop()).Pass(t.Context())
	if children(t, s, 1)["feat/a/b"].ID == "" {
		t.Fatal("branch")
	}
}
func TestPreviewDoesNotBlockParent(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	s, g := previewServer(t, okBuild(), "a")
	auto := s.AutoDeployLoop()
	l := s.PreviewLoop(auto)
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	deploy := l.Deploy
	l.Deploy = func(run context.Context, id, sha string) error {
		close(started)
		select {
		case <-release:
		case <-run.Done():
			t.Error("preview canceled")
		}
		return deploy(run, id, sha)
	}
	go func() { defer close(done); l.Pass(ctx) }()
	defer func() { close(release); <-done }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	g.sha = strings.Repeat("b", 40)
	parent := make(chan struct{})
	go func() { defer close(parent); auto.Pass(ctx) }()
	select {
	case <-parent:
	case <-ctx.Done():
		t.Fatal("blocked")
	}
	if autoState(t, s).GetOutcome() != "success" {
		t.Fatal("auto")
	}
	if err := s.Deploy(&pb.DeployRequest{AppId: "blog", CommitSha: apiSHA}, newDeployStream(ctx)); err != nil {
		t.Fatal(err)
	}
}
func TestPreviewRotationUpdateAndOff(t *testing.T) {
	s, g := previewServer(t, okBuild(), "a", "b", "c")
	l := s.PreviewLoop(s.AutoDeployLoop())
	ctx := t.Context()
	l.Pass(ctx)
	before := children(t, s, 3)
	g.page = branches("d", "a", "b", "c")
	g.page.Branches[1].CommitSha = strings.Repeat("f", 40)
	l.Pass(ctx)
	l.Pass(ctx)
	after := children(t, s, 3)
	if after["a"].ID != before["a"].ID || after["a"].ReleaseSeq != 2 || after["d"].ID != before["c"].ID || after["c"].ID != "" {
		t.Fatal("rotation")
	}
	if _, err := s.UpdateApp(ctx, &pb.UpdateAppRequest{AppId: after["a"].ID, Env: map[string]string{"A": "x"}}); err == nil {
		t.Fatal("update")
	}
	if _, err := s.SetAutoDeploy(ctx, &pb.SetAutoDeployRequest{AppId: after["a"].ID, Enabled: true}); err == nil {
		t.Fatal("auto")
	}
	if _, err := s.UpdateApp(ctx, &pb.UpdateAppRequest{AppId: "blog", Previews: &pb.AppPreviews{}}); err != nil {
		t.Fatal(err)
	}
	l.Pass(ctx)
	children(t, s, 0)
}
func TestPreviewDeleteParent(t *testing.T) {
	s, _ := previewServer(t, failBuild(), "feat")
	l := s.PreviewLoop(s.AutoDeployLoop())
	l.Pass(t.Context())
	l.Pass(t.Context())
	if children(t, s, 1)["feat"].ReleaseSeq != 1 {
		t.Fatal("release")
	}
	checkAutoAlarm(t, s, false)
	if _, err := s.DeleteApp(t.Context(), &pb.DeleteAppRequest{AppId: "blog"}); err != nil {
		t.Fatal(err)
	}
	if rows, err := s.store.ListApps(t.Context()); err != nil || len(rows) != 0 {
		t.Fatal(len(rows), err)
	}
}
func TestPreviewReserved(t *testing.T) {
	s, _ := autoServer(t, okBuild())
	for _, name := range []string{"x-pre1", "x-pre2", "x-pre3"} {
		spec := testSpec()
		spec.AppId = name
		if _, err := s.CreateApp(t.Context(), &pb.CreateAppRequest{Spec: spec}); err == nil {
			t.Fatal(name)
		}
	}
}

func TestPreviewRefreshEnvAndBranch(t *testing.T) {
	s, g := previewServer(t, okBuild(), "a", "b")
	ctx := t.Context()
	l := s.PreviewLoop(s.AutoDeployLoop())
	l.Pass(ctx)
	branch := "a"
	_, err := s.UpdateApp(ctx, &pb.UpdateAppRequest{AppId: "blog", GitBranch: &branch, PreviewEnv: map[string]string{"OTHER": "new"}, UnsetPreviewEnv: []string{"TEST"}})
	if err != nil {
		t.Fatal(err)
	}
	l.Pass(ctx)
	a := children(t, s, 1)["b"]
	if len(a.Env) != 1 || a.Env["OTHER"] == "" {
		t.Fatal(a.ID)
	}
	g.page = branches("a")
	l.Pass(ctx)
	children(t, s, 0)
}
func TestPreviewRejectsBadSettings(t *testing.T) {
	s, _ := autoServer(t, okBuild(), "blog")
	for _, req := range []*pb.UpdateAppRequest{
		{Previews: &pb.AppPreviews{Branches: "[", Domain: "example.com"}},
		{Previews: &pb.AppPreviews{Branches: "*", Domain: "bad domain"}},
		{PreviewEnv: map[string]string{"A": "x"}},
		{Previews: &pb.AppPreviews{Branches: "*", Domain: "example.com"}, PreviewEnv: map[string]string{"A": "x"}, UnsetPreviewEnv: []string{"A"}},
	} {
		req.AppId = "blog"
		if _, err := s.UpdateApp(t.Context(), req); err == nil {
			t.Fatal("accepted")
		}
	}
}
func TestPreviewRepositoryChanged(t *testing.T) {
	s, g := previewServer(t, okBuild(), "a")
	g.repoID++
	s.PreviewLoop(s.AutoDeployLoop()).Pass(t.Context())
	children(t, s, 0)
}

func TestPreviewRetriesInterruptedCleanup(t *testing.T) {
	fe := okBuild()
	s, _ := previewServer(t, fe, "a")
	ctx := t.Context()
	l := s.PreviewLoop(s.AutoDeployLoop())
	l.Pass(ctx)
	children(t, s, 1)
	fe.listErr = errors.New("executor unavailable")
	if _, err := s.UpdateApp(ctx, &pb.UpdateAppRequest{AppId: "blog", Previews: &pb.AppPreviews{}}); err == nil || !strings.Contains(err.Error(), fe.listErr.Error()) {
		t.Fatal(err)
	}
	fe.listErr = nil
	l.Pass(ctx)
	children(t, s, 0)
}

func TestPreviewRateLimitStopsAutoDeploy(t *testing.T) {
	s, g := previewServer(t, okBuild(), "a")
	auto := s.AutoDeployLoop()
	g.err = status.Error(codes.ResourceExhausted, "rate limit")
	s.PreviewLoop(auto).Pass(t.Context())
	g.err = nil
	n := g.resolveN
	auto.Pass(t.Context())
	if n != g.resolveN {
		t.Fatal("rate limit ignored")
	}
}

func TestPreviewUnsupportedSources(t *testing.T) {
	recipe := catalog.All()[0]
	p := store.Previews{Branches: "*", Domain: "example.com"}
	for _, a := range []store.App{
		{ID: strings.Repeat("a", 28), GitHost: "github.com"},
		{ID: "blog", GitHost: "git.example.com"},
		{ID: "blog", GitHost: "github.com", Image: "nginx:1.28"},
		{ID: "blog", GitHost: catalog.GitHost, GitOwner: catalog.GitOwner, GitRepo: catalog.GitRepo, DockerfilePath: recipe.DockerfilePath()},
	} {
		if err := validatePreview(a, p, &pb.UpdateAppRequest{}); err == nil {
			t.Fatal(a.ID)
		}
	}
}

func TestPreviewNoSettingsNoEnvironment(t *testing.T) {
	s, g := autoServer(t, okBuild(), "blog")
	g.page = branches("a")
	ctx := t.Context()
	_, err := s.UpdateApp(ctx, &pb.UpdateAppRequest{AppId: "blog", Env: map[string]string{"LIVE": "private"}, Previews: &pb.AppPreviews{Branches: "*", Domain: "p.example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	s.PreviewLoop(s.AutoDeployLoop()).Pass(ctx)
	child := children(t, s, 1)["a"]
	if len(child.Env) != 0 {
		t.Fatal("inherited environment")
	}
	if err := s.Deploy(&pb.DeployRequest{AppId: child.ID, CommitSha: apiSHA}, newDeployStream(ctx)); err != nil {
		t.Fatal(err)
	}
}

// Parolayla korunan uygulamanın denenmemiş sürümü herkese açılmaz: parola asıl
// uygulamadan okunur, süren dağıtım ve ulaşılamayan GitHub onu geciktirmez.
func TestPreviewFollowsParentPassword(t *testing.T) {
	s, g := previewServer(t, okBuild(), "a")
	ctx := t.Context()
	l := s.PreviewLoop(s.AutoDeployLoop())
	l.Pass(ctx)
	unlock, err := s.acquireApp(ctx, store.PreviewID("blog", 0))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	g.err = errors.New("GitHub is down")
	domain := "blog.example.com"
	for _, gate := range []string{strings.Repeat("a", 64), ""} {
		if _, err := s.UpdateApp(ctx, &pb.UpdateAppRequest{AppId: "blog", Domain: &domain, Gate: &gate}); err != nil {
			t.Fatal(err)
		}
		d, err := s.store.ActiveDeployment(ctx, store.PreviewID("blog", 0))
		if err != nil || d.Gate != gate || children(t, s, 1)["a"].Gate != gate {
			t.Fatalf("önizleme rotasının parolası %q, hata %v", d.Gate, err)
		}
	}
}

// Asıl uygulamanın değişen ayarı GitHub'a ulaşılamazken de önizlemede kalmaz.
func TestPreviewDropsOldSettingsWithoutGitHub(t *testing.T) {
	s, g := previewServer(t, okBuild(), "a")
	ctx := t.Context()
	l := s.PreviewLoop(s.AutoDeployLoop())
	l.Pass(ctx)
	if children(t, s, 1)["a"].SleepAfterMinutes != 30 {
		t.Fatal("önizleme uyumuyor")
	}
	health := "/ready"
	if _, err := s.store.UpdateApp(ctx, "blog", store.AppUpdate{HealthPath: &health}); err != nil {
		t.Fatal(err)
	}
	g.err = errors.New("GitHub is down")
	l.Pass(ctx)
	children(t, s, 0)
	g.err = nil
	l = s.PreviewLoop(s.AutoDeployLoop())
	l.Pass(ctx)
	if a := children(t, s, 1)["a"]; a.HealthPath != health || a.ReleaseSeq != 1 {
		t.Fatalf("eski ayar kaldı: %q, sürüm %d", a.HealthPath, a.ReleaseSeq)
	}
	// İlgisiz ayar önizlemeyi silmez.
	if _, err := s.UpdateApp(ctx, &pb.UpdateAppRequest{AppId: "blog", Env: map[string]string{"X": "y"}}); err != nil {
		t.Fatal(err)
	}
	children(t, s, 1)
}

// Dolu yer öbürlerinin temizliğini durdurmaz.
func TestPreviewBusySlotDoesNotKeepOthers(t *testing.T) {
	s, _ := previewServer(t, okBuild(), "a", "b", "c")
	ctx := t.Context()
	s.PreviewLoop(s.AutoDeployLoop()).Pass(ctx)
	unlock, err := s.acquireApp(ctx, store.PreviewID("blog", 0))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	_, err = s.UpdateApp(ctx, &pb.UpdateAppRequest{AppId: "blog", Previews: &pb.AppPreviews{}})
	if err == nil || !strings.Contains(err.Error(), "blog-pre1") {
		t.Fatal(err)
	}
	children(t, s, 1)
}

// Derlenen önizleme asıl uygulamanın kilidini uzun süre tutturmaz.
func TestPreviewBusySlotIsReported(t *testing.T) {
	s, _ := previewServer(t, okBuild(), "a")
	ctx := t.Context()
	l := s.PreviewLoop(s.AutoDeployLoop())
	l.Pass(ctx)
	unlock, err := s.acquireApp(ctx, store.PreviewID("blog", 0))
	if err != nil {
		t.Fatal(err)
	}
	wait, cancel := context.WithTimeout(ctx, 3*preview.SlotWait/2)
	_, err = s.UpdateApp(wait, &pb.UpdateAppRequest{AppId: "blog", Previews: &pb.AppPreviews{}})
	cancel()
	unlock()
	if err == nil || !strings.Contains(err.Error(), "being deployed") {
		t.Fatal(err)
	}
	l.Pass(ctx)
	children(t, s, 0)
}

// Derlenmeyen dal yoklamayı geciktirmez: düzelten commit hemen denenir.
func TestPreviewBrokenBranchIsRetriedOnNextCommit(t *testing.T) {
	s, g := previewServer(t, failBuild(), "a")
	ctx := t.Context()
	l := s.PreviewLoop(s.AutoDeployLoop())
	l.Pass(ctx)
	g.page.Branches[0].CommitSha = strings.Repeat("f", 40)
	l.Pass(ctx)
	if n := children(t, s, 1)["a"].ReleaseSeq; n != 2 {
		t.Fatalf("%d sürüm denendi, 2 beklendi", n)
	}
}
