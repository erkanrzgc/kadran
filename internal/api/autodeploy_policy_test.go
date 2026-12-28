package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/totp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestAutoDeployLongSession(t *testing.T) {
	d := haftalik(t)
	mustCreateApp(t, d.srv, testSpec())
	g := &fakeGit{conn: connectedAt(time.Now()), sha: apiSHA, repoID: 42}
	d.srv.git = g
	rpc := d.istemci(yonetici)
	req := &kadranv1.SetAutoDeployRequest{AppId: "blog", Enabled: true}
	_, err := rpc.SetAutoDeploy(oturumla(d.jeton), req)
	durumMesaj(t, err, codes.Unauthenticated, msgNeedsFreshCode)
	if g.resolveN != 0 {
		t.Fatal("unauthorized resolution")
	}
	_, err = rpc.SetAutoDeploy(d.kodla(totp.CodeMetadataKey, d.yeniKod()), req)
	if err != nil {
		t.Fatal(err)
	}
	upd := &kadranv1.UpdateAppRequest{AppId: "blog", GitBranch: strp("next")}
	_, err = rpc.UpdateApp(oturumla(d.jeton), upd)
	durumMesaj(t, err, codes.Unauthenticated, msgNeedsFreshCode)
	r, err := rpc.UpdateApp(d.kodla(totp.CodeMetadataKey, d.yeniKod()), upd)
	a := r.GetApp().GetAutoDeploy()
	if err != nil || !a.GetPaused() || a.GetBranch() != "main" {
		t.Fatal(a, err)
	}
	l := d.srv.AutoDeployLoop()
	l.Acquire = func(context.Context, string) (func(), error) {
		t.Fatal("queued paused app")
		return nil, nil
	}
	l.Pass(t.Context())
	if g.resolveN != 1 {
		t.Fatal("followed new branch")
	}
}

func TestAutoDeployOnlyEnableRequiresConnectionAndGitHub(t *testing.T) {
	for _, scenario := range []string{"unavailable", "disconnected", "reconnect", "other-host"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			s, g := autoServer(t, okBuild(), "blog")
			id := "blog"
			switch scenario {
			case "unavailable":
				s.git = nil
			case "disconnected":
				g.conn = nil
			case "reconnect":
				g.conn.ReconnectRequired = true
			case "other-host":
				spec := testSpec()
				spec.AppId, spec.GitHost = "other", "git.example.org"
				mustCreateApp(t, s, spec)
				id = spec.AppId
			}
			req := &kadranv1.SetAutoDeployRequest{AppId: id, Enabled: true}
			if _, err := s.SetAutoDeploy(ctx, req); status.Code(err) != codes.FailedPrecondition {
				t.Fatal("enable", err)
			}
			req.Enabled = false
			r, err := s.SetAutoDeploy(ctx, req)
			if err != nil || r.GetAutoDeploy() == nil || r.GetAutoDeploy().GetEnabled() || g.resolveN != 1 {
				t.Fatal("disable", r, err, g.resolveN)
			}
		})
	}
}

func TestAutoDeployAlarmEdges(t *testing.T) {
	ctx := t.Context()
	fe := failBuild()
	s, g := autoServer(t, fe, "blog")
	l := s.AutoDeployLoop()
	for _, c := range []string{"a", "b"} {
		g.sha = strings.Repeat(c, 40)
		l.Pass(ctx)
		checkAutoAlarm(t, s, true)
	}
	if _, err := s.DeleteApp(ctx, &kadranv1.DeleteAppRequest{AppId: "blog"}); err != nil {
		t.Fatal(err)
	}
	checkAutoAlarm(t, s, false)
}

func TestAutoDeployCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	fe := okBuild()
	fe.build = func(ctx context.Context, _ *kadranv1.ImageBuildRequest, _ execclient.BuildSink) (string, error) {
		cancel()
		return "", ctx.Err()
	}
	s, g := autoServer(t, fe, "blog")
	g.sha = strings.Repeat("b", 40)
	l := s.AutoDeployLoop()
	l.Pass(ctx)
	l.Pass(t.Context())
	if a := autoState(t, s); a.GetOutcome() != "interrupted" || a.GetReleaseId() != "r1" || fe.buildCalls != 1 {
		t.Fatal(a)
	}
	checkAutoAlarm(t, s, true)
}

func TestAutoDeployCheckBackoffIsLocal(t *testing.T) {
	s, g := autoServer(t, okBuild(), "blog", "web")
	l := s.AutoDeployLoop()
	g.err = status.Error(codes.Unavailable, "temporary")
	l.Pass(t.Context())
	if autoState(t, s).GetCheckError() == "" || g.resolveN != 4 {
		t.Fatal(g.resolveN)
	}
	g.err = nil
	l.Pass(t.Context())
	if g.resolveN != 4 {
		t.Fatal("no backoff")
	}
	if err := s.store.EnableAutoDeploy(t.Context(), "web", "main", g.sha, g.repoID); err != nil {
		t.Fatal(err)
	}
	l.Pass(t.Context())
	if g.resolveN != 5 {
		t.Fatal("new generation blocked", g.resolveN)
	}
}
