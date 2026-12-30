package api

import (
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/erkanrzgc/kadran/internal/autobuild"
	"github.com/erkanrzgc/kadran/internal/githost"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func gitlabSpec(id string) *kadranv1.AppSpec {
	spec := testSpec()
	spec.AppId, spec.GitHost = id, githost.GitLab
	return spec
}

func TestGitLabConnectionIsAuditedOnce(t *testing.T) {
	at := time.Unix(1_800_000_000, 0)
	f := &fakeGit{lab: &kadranv1.GitLabConnection{}}
	srv, actions := gitServer(t, f)
	seen := func(want int) {
		t.Helper()
		if _, err := srv.GetGitLabStatus(t.Context(), &kadranv1.GetGitLabStatusRequest{}); err != nil {
			t.Fatal(err)
		}
		if n := countAction(actions(), "gitlab.connected"); n != want {
			t.Fatalf("gitlab.connected = %d, want %d", n, want)
		}
	}
	seen(0)
	f.lab = &kadranv1.GitLabConnection{Connected: true, ConnectedAt: timestamppb.New(at)}
	seen(1)
	seen(1)
	f.lab = &kadranv1.GitLabConnection{Connected: true, ConnectedAt: timestamppb.New(at.Add(time.Hour))}
	seen(2)
	for _, bad := range []*kadranv1.GitLabConnection{nil, {Connected: true}} {
		f.lab = bad
		if _, err := srv.GetGitLabStatus(t.Context(), &kadranv1.GetGitLabStatusRequest{}); status.Code(err) != codes.Internal {
			t.Errorf("%v: %v", bad, err)
		}
	}
}

// Her kadran-git çağrısı uygulamanın sitesini söyler: aynı adlı GitHub deposu
// asla sorulmaz.
func TestGitLabAppIsReadFromGitLab(t *testing.T) {
	ctx := t.Context()
	fe := okBuild()
	s, g := autoServer(t, fe)
	spec := gitlabSpec("blog")
	spec.DockerfilePath, spec.Build = "", &kadranv1.AppBuild{Auto: true}
	mustCreateApp(t, s, spec)
	g.plan = autobuild.Staged{Kind: autobuild.KindGo, Start: "app", Path: buildPath}
	asked := func(step string) {
		t.Helper()
		if g.host != githost.GitLab {
			t.Fatalf("%s: asked %q", step, g.host)
		}
		g.host = ""
	}

	if _, err := s.ResolveGitHubBranch(ctx, &kadranv1.ResolveGitHubBranchRequest{AppId: "blog", Branch: "main"}); err != nil {
		t.Fatal(err)
	}
	asked("branch")
	// GitHub bağlı değilken de açılır.
	g.conn = &kadranv1.GitHubConnection{}
	if _, err := s.SetAutoDeploy(ctx, &kadranv1.SetAutoDeployRequest{AppId: "blog", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	asked("auto-deploy")
	g.sha = strings.Repeat("c", 40)
	s.AutoDeployLoop().Pass(ctx)
	if fe.lastReq.GetSource().GetHost() != githost.GitLab {
		t.Fatalf("built from %v", fe.lastReq.GetSource())
	}
	asked("build")
	enablePreviews(t, s, g, "a")
	asked("previews")
	s.PreviewLoop(s.AutoDeployLoop()).Pass(ctx)
	if a := children(t, s, 1)["a"]; a.GitHost != githost.GitLab {
		t.Fatalf("preview of %q", a.GitHost)
	}
	asked("preview pass")

	resp, err := s.InspectBuild(ctx, &kadranv1.InspectBuildRequest{GitHost: githost.GitLab, GitOwner: "o", GitRepo: "r", CommitSha: apiSHA})
	if err != nil || resp.GetGitHost() != githost.GitLab {
		t.Fatalf("%v, %v", resp, err)
	}
	asked("inspect")
}

// Bir sitenin istek sınırı yalnız o siteyi bekletir.
func TestRateLimitStopsOnlyItsOwnHost(t *testing.T) {
	ctx := t.Context()
	s, g := autoServer(t, okBuild(), "blog")
	mustCreateApp(t, s, gitlabSpec("lab"))
	if _, err := s.SetAutoDeploy(ctx, &kadranv1.SetAutoDeployRequest{AppId: "lab", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	g.resolveN, g.err, g.errHost = 0, status.Error(codes.ResourceExhausted, "quota"), githost.GitLab
	l := s.AutoDeployLoop()
	l.Pass(ctx)
	if g.resolveN != 2 {
		t.Fatalf("first pass asked %d times", g.resolveN)
	}
	g.resolveN = 0
	l.Pass(ctx)
	if g.resolveN != 1 || g.host != githost.GitHub {
		t.Fatalf("second pass asked %d times, last %q", g.resolveN, g.host)
	}
	g.err = nil
	rows, err := s.store.AutoDeploys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.AppID == "lab" && !strings.Contains(r.CheckError, "GitLab rate limit") {
			t.Errorf("lab says %q", r.CheckError)
		}
	}
}

// Kimlikler sitelere özeldir: aynı sayı iki sitede ayrı iki depodur.
func TestPreviewsOfTwoHostsDoNotShareBranches(t *testing.T) {
	ctx := t.Context()
	s, g := previewServer(t, okBuild(), "a")
	mustCreateApp(t, s, gitlabSpec("lab"))
	if _, err := s.UpdateApp(ctx, &kadranv1.UpdateAppRequest{AppId: "lab", Previews: &kadranv1.AppPreviews{Branches: "*", Domain: "lab.example.com"}}); err != nil {
		t.Fatal(err)
	}
	g.listed = nil
	s.PreviewLoop(s.AutoDeployLoop()).Pass(ctx)
	if len(g.listed) != 2 {
		t.Fatalf("branches read from %q", g.listed)
	}
}
