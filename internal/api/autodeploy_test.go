package api

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/alarm"
	"github.com/erkanrzgc/kadran/internal/connproto"
	"github.com/erkanrzgc/kadran/internal/deploy"
	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestAutoDeployAuthorization(t *testing.T) {
	m := kadranv1.KadranService_SetAutoDeploy_FullMethodName
	id := connproto.Identity{Origin: "ssh", Role: connproto.RoleDeploy, Apps: []string{"blog"}}
	ran, err := birimCagri(id, m, &kadranv1.SetAutoDeployRequest{AppId: "blog", Enabled: true})
	if ran || status.Code(err) != codes.PermissionDenied || !freshCode[m] {
		t.Fatalf("ran=%v err=%v fresh=%v", ran, err, freshCode[m])
	}
}

func autoServer(t *testing.T, fe *fakeExec, names ...string) (*Server, *fakeGit) {
	t.Helper()
	ro := &fakeRollout{}
	s, db := newDeployServerWith(t, fe, ro)
	ro.activations = db
	g := &fakeGit{conn: connectedAt(time.Now()), sha: apiSHA}
	s.git = g
	s.alarms = alarm.New(db, alarm.LogSink{})
	for _, name := range names {
		spec := testSpec()
		spec.AppId = name
		mustCreateApp(t, s, spec)
		r, err := s.SetAutoDeploy(t.Context(), &kadranv1.SetAutoDeployRequest{AppId: name, Enabled: true})
		if err != nil || !r.GetAutoDeploy().GetEnabled() || g.resolved[2] != "heads/main" {
			t.Fatalf("enable: %v %v %v", r, err, g.resolved)
		}
	}
	return s, g
}

func autoState(t *testing.T, s *Server) *kadranv1.AutoDeploy {
	t.Helper()
	r, err := s.GetApp(t.Context(), &kadranv1.GetAppRequest{AppId: "blog"})
	if err != nil || r.GetApp().GetAutoDeploy() == nil {
		t.Fatalf("state: %v %v", r, err)
	}
	return r.GetApp().GetAutoDeploy()
}

func checkAutoAlarm(t *testing.T, s *Server, want bool) {
	t.Helper()
	alarms, err := s.store.ListAlarms(t.Context())
	if err != nil || want != (len(alarms) == 1 && alarms[0].ID == "auto_deploy_failed:blog") {
		t.Fatalf("alarms %v %v", alarms, err)
	}
}

func TestAutoDeployOnceAndActor(t *testing.T) {
	ctx := t.Context()
	for _, broken := range []bool{false, true} {
		fe := okBuild()
		want := "success"
		if broken {
			fe = failBuild()
			want = "build_failed"
		}
		s, g := autoServer(t, fe, "blog")
		l := s.AutoDeployLoop()
		l.Pass(ctx)
		if fe.buildCalls != 0 || autoState(t, s).GetSeenSha() != apiSHA {
			t.Fatal("baseline")
		}
		g.sha = strings.Repeat("a", 40)
		l.Pass(ctx)
		s.AutoDeployLoop().Pass(ctx)
		a := autoState(t, s)
		if fe.buildCalls != 1 || a.GetOutcome() != want || a.GetReleaseId() != "r1" || a.GetAttemptSha() != g.sha || a.GetCheckedAt() == nil || a.GetAttemptedAt() == nil {
			t.Fatalf("calls %d state %v", fe.buildCalls, a)
		}
		records := auditActions(t, s.store)
		if r := records[len(records)-1]; r.Action != "app.deploy" || r.Actor.Origin != "auto-deploy" {
			t.Fatal(r)
		}
		checkAutoAlarm(t, s, broken)
		if broken {
			fe.build = okBuild().build
			deployN(t, s, 1)
			checkAutoAlarm(t, s, false)
		}
	}
}

func TestAutoDeployPushAfterRollback(t *testing.T) {
	ctx := t.Context()
	fe := okBuild()
	s, g := autoServer(t, fe, "blog")
	deployN(t, s, 1)
	l := s.AutoDeployLoop()
	g.sha = strings.Repeat("b", 40)
	if err := s.Deploy(&kadranv1.DeployRequest{AppId: "blog", CommitSha: g.sha}, newDeployStream(ctx)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Rollback(ctx, &kadranv1.RollbackRequest{AppId: "blog"}); err != nil {
		t.Fatal(err)
	}
	g.sha = strings.Repeat("c", 40)
	l.Pass(ctx)
	l.Pass(ctx)
	if a := autoState(t, s); fe.buildCalls != 3 || a.GetAttemptSha() != g.sha || a.GetOutcome() != "success" {
		t.Fatalf("calls=%d state=%v", fe.buildCalls, a)
	}
}

func TestAutoDeployPushDuringManualBuild(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	fe := okBuild()
	s, g := autoServer(t, fe, "blog")
	resolved, done := make(chan struct{}), make(chan struct{})
	s.git = signaledGit{g, resolved}
	build := fe.build
	fe.build = func(ctx context.Context, req *kadranv1.ImageBuildRequest, sink execclient.BuildSink) (string, error) {
		if fe.buildCalls == 1 {
			g.sha = strings.Repeat("b", 40)
			go func() { defer close(done); s.AutoDeployLoop().Pass(ctx) }()
			select {
			case <-resolved:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		return build(ctx, req, sink)
	}
	if err := s.Deploy(&kadranv1.DeployRequest{AppId: "blog", CommitSha: apiSHA}, newDeployStream(ctx)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if a := autoState(t, s); fe.buildCalls != 2 || a.GetAttemptSha() != g.sha || a.GetOutcome() != "success" {
		t.Fatalf("calls=%d state=%v", fe.buildCalls, a)
	}
}

func TestAutoDeploySkipsReleasedTip(t *testing.T) {
	for _, scenario := range []string{"rollback", "failed", "pinned", "force-back", "building", "live"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			fe := okBuild()
			s, g := autoServer(t, fe, "blog")
			l := s.AutoDeployLoop()
			b := strings.Repeat("b", 40)
			g.sha = b
			switch scenario {
			case "force-back":
				l.Pass(ctx)
				g.sha = strings.Repeat("c", 40)
				l.Pass(ctx)
				g.sha = b
			case "building":
				if _, err := s.store.StartRelease(ctx, "blog", b); err != nil {
					t.Fatal(err)
				}
			default:
				if scenario == "rollback" {
					deployN(t, s, 1)
				}
				if scenario == "failed" {
					fe.build = failBuild().build
				}
				err := s.Deploy(&kadranv1.DeployRequest{AppId: "blog", CommitSha: b}, newDeployStream(ctx))
				if (err != nil) != (scenario == "failed") {
					t.Fatalf("manual deploy: %v", err)
				}
				if scenario == "rollback" {
					if _, err := s.Rollback(ctx, &kadranv1.RollbackRequest{AppId: "blog"}); err != nil {
						t.Fatal(err)
					}
				}
				if scenario == "pinned" {
					deployN(t, s, 1)
				}
			}
			before := autoState(t, s)
			if before.GetSeenSha() == "" || before.GetSeenSha() == b {
				t.Errorf("unexpected baseline before poll: %v", before)
			}
			calls := fe.buildCalls
			l.Pass(ctx)
			if a := autoState(t, s); fe.buildCalls != calls || a.GetSeenSha() != b || a.GetAttemptSha() != before.GetAttemptSha() {
				t.Fatalf("calls=%d want=%d state=%v", fe.buildCalls, calls, a)
			}
		})
	}
}

func TestAutoDeployInterrupted(t *testing.T) {
	ctx := t.Context()
	fe := okBuild()
	s, g := autoServer(t, fe, "blog")
	g.sha = strings.Repeat("c", 40)
	if err := s.store.ObserveTip(ctx, "blog", g.sha, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.store.StartRelease(ctx, "blog", g.sha); err != nil {
		t.Fatal(err)
	}
	var seq int
	var name, path string
	if err := s.store.DB().QueryRowContext(ctx, "PRAGMA database_list").Scan(&seq, &name, &path); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	s.store = db
	s.alarms = alarm.New(db, alarm.LogSink{})
	l := s.AutoDeployLoop()
	if err := l.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	l.Pass(ctx)
	if fe.buildCalls != 0 || autoState(t, s).GetReleaseId() != "r1" || autoState(t, s).GetOutcome() != "interrupted" {
		t.Fatal("restart")
	}
	checkAutoAlarm(t, s, true)
	if _, err := s.SetAutoDeploy(ctx, &kadranv1.SetAutoDeployRequest{AppId: "blog"}); err != nil {
		t.Fatal(err)
	}
	checkAutoAlarm(t, s, false)
}

type signaledGit struct {
	*fakeGit
	resolvedTip chan struct{}
}

func (g signaledGit) ResolveBranch(ctx context.Context, o, r, b string) (string, error) {
	sha, err := g.fakeGit.ResolveBranch(ctx, o, r, b)
	close(g.resolvedTip)
	return sha, err
}

func TestAutoDeployRechecksAfterQueue(t *testing.T) {
	for _, op := range []string{"delete", "branch", "generation"} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		fe := okBuild()
		s, g := autoServer(t, fe, "blog")
		g.sha = strings.Repeat("c", 40)
		signal := make(chan struct{})
		s.git = signaledGit{g, signal}
		unlock, err := s.acquireApp(ctx, "blog")
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { defer close(done); s.AutoDeployLoop().Pass(ctx) }()
		select {
		case <-signal:
		case <-ctx.Done():
			cancel()
			t.Fatal("resolve timeout")
		}
		switch op {
		case "delete":
			_, err = s.store.DeleteApp(ctx, "blog")
		case "branch":
			_, err = s.store.UpdateApp(ctx, "blog", store.AppUpdate{GitBranch: strp("other")})
		case "generation":
			err = s.store.EnableAutoDeploy(ctx, "blog", "main", strings.Repeat("a", 40))
		}
		unlock()
		<-done
		cancel()
		if err != nil || fe.buildCalls != 0 {
			t.Fatalf("%s: %v calls=%d", op, err, fe.buildCalls)
		}
		if op == "branch" && !autoState(t, s).GetPaused() {
			t.Fatal("not paused")
		}
	}
}

func TestAutoDeploySerialAndRateLimit(t *testing.T) {
	ctx := t.Context()
	fe := okBuild()
	s, g := autoServer(t, fe, "blog", "web")
	l := s.AutoDeployLoop()
	g.err = status.Error(codes.ResourceExhausted, "quota")
	l.Pass(ctx)
	g.err = nil
	l.Pass(ctx)
	if g.resolveN != 3 {
		t.Fatalf("quota: %d", g.resolveN)
	}
	l = s.AutoDeployLoop()
	g.sha = strings.Repeat("c", 40)
	var n, active atomic.Int32
	fe.build = func(context.Context, *kadranv1.ImageBuildRequest, execclient.BuildSink) (string, error) {
		if active.Add(1) != 1 {
			t.Error("concurrent builds")
		}
		n.Add(1)
		time.Sleep(10 * time.Millisecond)
		active.Add(-1)
		return "sha256:test", nil
	}
	l.Pass(ctx)
	if n.Load() != 2 {
		t.Fatal(n.Load())
	}
}

func TestAutoDeployPartialOutcomes(t *testing.T) {
	for outcome, err := range map[string]error{"proxy_pending": deploy.ProxyError{Err: errors.New("proxy")}, "drain_failed": deploy.DrainError{AppID: "blog", Err: errors.New("drain")}} {
		s, g := autoServer(t, okBuild(), "blog")
		s.rollout = &fakeRollout{err: err}
		g.sha = strings.Repeat("f", 40)
		s.AutoDeployLoop().Pass(t.Context())
		if a := autoState(t, s); a.GetOutcome() != outcome {
			t.Fatal(a)
		}
	}
}
