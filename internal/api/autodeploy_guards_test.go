package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/autodeploy"
	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

func TestAutoDeployRecordsBeforeLaunch(t *testing.T) {
	ctx := t.Context()
	s, g := autoServer(t, okBuild(), "blog")
	g.sha = strings.Repeat("b", 40)
	l := s.AutoDeployLoop()
	calls := 0
	l.Deploy = func(context.Context, string, string) (autodeploy.Outcome, error) {
		calls++
		a := autoState(t, s)
		if a.GetSeenSha() != g.sha || a.GetAttemptSha() != g.sha || a.GetOutcome() != "running" {
			t.Fatal(a)
		}
		// Sürüm kaydı oluşmadan kesildi.
		return autodeploy.Interrupted, errors.New("interrupted")
	}
	l.Pass(ctx)
	l.Pass(ctx)
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestAutoDeployPartialDelete(t *testing.T) {
	fe := okBuild()
	fe.replicas = []execclient.Replica{replica("blog", "r1", 0)}
	fe.rmErr = errors.New("executor unavailable")
	s, _ := autoServer(t, fe, "blog")
	_, err := s.DeleteApp(t.Context(), &kadranv1.DeleteAppRequest{AppId: "blog"})
	if err == nil || autoState(t, s).GetEnabled() {
		t.Fatal("partial delete", err)
	}
}

func TestAutoDeployBusy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, g := autoServer(t, okBuild(), "blog", "web")
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		unlock, err := s.acquireApp(ctx, "blog")
		if err != nil {
			t.Fatal(err)
		}
		before, err := s.store.AutoDeploy(ctx, "blog")
		if err != nil {
			t.Fatal(err)
		}
		l := s.AutoDeployLoop()
		start := time.Now()
		l.Pass(ctx)
		unlock()
		after, err := s.store.AutoDeploy(t.Context(), "blog")
		if err != nil || before != after || g.resolveN != 3 || time.Since(start) != 5*time.Second {
			t.Fatal(time.Since(start), g.resolveN, after, err)
		}
		l.Pass(ctx)
		if g.resolveN != 5 {
			t.Fatal("busy backoff", g.resolveN)
		}
	})
}

func TestAutoDeployDeadline(t *testing.T) {
	for _, out := range []autodeploy.Outcome{autodeploy.Failed, autodeploy.Success, autodeploy.DrainFailed, autodeploy.ProxyPending} {
		t.Run(string(out), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, g := autoServer(t, okBuild(), "blog", "web")
				l := s.AutoDeployLoop()
				g.sha = strings.Repeat("c", 40)
				var next bool
				l.Deploy = func(ctx context.Context, id, sha string) (autodeploy.Outcome, error) {
					if id == "web" {
						next = ctx.Err() == nil
						return autodeploy.Success, nil
					}
					d, ok := ctx.Deadline()
					if !ok || time.Until(d) != 45*time.Minute {
						t.Fatalf("deadline %v", d)
					}
					<-ctx.Done()
					return out, ctx.Err()
				}
				l.Pass(t.Context())
				a := autoState(t, s)
				want := string(out)
				if out == autodeploy.Failed {
					want = "timed_out"
					if a.GetDetail() != "Stopped after 45 minutes. Check the release and deploy manually." {
						t.Fatal(a)
					}
					checkAutoAlarm(t, s, true)
				}
				if !next || a.GetOutcome() != want {
					t.Fatal(next, a)
				}
			})
		})
	}
}

func TestAutoDeployEnablePin(t *testing.T) {
	ctx := t.Context()
	s, g := autoServer(t, okBuild(), "blog")
	pin := func(want int64) {
		t.Helper()
		var got int64
		if err := s.store.DB().QueryRowContext(ctx, "SELECT repo_id FROM auto_deploy").Scan(&got); err != nil || got != want {
			t.Fatal(got, want, err)
		}
	}
	if g.idCalls != 1 || g.idAfter != 1 || g.idRef != [2]string{"erkanrzgc", "kadran"} {
		t.Fatal(g.idCalls, g.idAfter, g.idRef)
	}
	pin(42)
	req := &kadranv1.SetAutoDeployRequest{AppId: "blog"}
	if _, err := s.SetAutoDeploy(ctx, req); err != nil {
		t.Fatal(err)
	}
	pin(0)
	req.Enabled = true
	g.repoErr = status.Error(codes.FailedPrecondition, "upgrade")
	if _, err := s.SetAutoDeploy(ctx, req); err == nil || autoState(t, s).GetEnabled() {
		t.Fatal(err)
	}
	g.repoErr = nil
	g.repoID = 0
	if _, err := s.SetAutoDeploy(ctx, req); err == nil || autoState(t, s).GetEnabled() {
		t.Fatal(err)
	}
	g.repoID = 88
	if _, err := s.SetAutoDeploy(ctx, req); err != nil {
		t.Fatal(err)
	}
	pin(88)
	if _, err := s.store.DB().ExecContext(ctx, "UPDATE apps SET git_branch='next'"); err != nil {
		t.Fatal(err)
	}
	pin(88)
	if _, err := s.store.DB().ExecContext(ctx, "UPDATE apps SET git_repo='other'"); err != nil {
		t.Fatal(err)
	}
	pin(0)
}

func TestAutoDeployRepositoryCheck(t *testing.T) {
	const detail = "This name now points to another repository. Turn auto-deploy off and on again to trust it."
	for _, op := range []string{"changed", "open-alarm", "zero", "error", "quota"} {
		t.Run(op, func(t *testing.T) {
			ctx := t.Context()
			fe := okBuild()
			s, g := autoServer(t, fe, "blog", "web")
			l := s.AutoDeployLoop()
			g.sha = strings.Repeat("c", 40)
			if _, err := s.store.StartRelease(ctx, "web", g.sha); err != nil {
				t.Fatal(err)
			}
			switch op {
			case "zero":
				if _, err := s.store.DB().ExecContext(ctx, "UPDATE auto_deploy SET repo_id=0 WHERE app_id='blog'"); err != nil {
					t.Fatal(err)
				}
				g.repoID = 0
			case "open-alarm":
				if _, err := s.store.RaiseAlarm(ctx, store.Alarm{
					ID: "auto_deploy_failed:blog", Kind: "auto_deploy_failed", Target: "blog",
					Severity: store.SeverityWarning, Detail: "Build failed.", Since: time.Unix(100, 0),
				}); err != nil {
					t.Fatal(err)
				}
				fallthrough
			case "changed":
				g.repoID = 99
			case "error":
				g.repoErr = status.Error(codes.Unavailable, "error")
			case "quota":
				g.repoErr = status.Error(codes.ResourceExhausted, "limit")
			}
			l.Pass(ctx)
			l.Pass(ctx)
			a := autoState(t, s)
			want := 5
			if op == "quota" {
				want = 3
			}
			if fe.buildCalls != 0 || a.GetSeenSha() != apiSHA || a.GetAttemptSha() != "" || a.GetCheckError() == "" || g.idAfter != 3 || g.idCalls != 3 || g.resolveN != want {
				t.Fatal(a, fe.buildCalls, g.idAfter, g.idCalls, g.resolveN)
			}
			if g.repoErr == nil {
				alarms, err := s.store.ListAlarms(ctx)
				if err != nil || a.GetCheckError() != detail || len(alarms) != 1 || alarms[0].ID != "auto_deploy_failed:blog" || alarms[0].Detail != detail {
					t.Fatal(a, alarms, err)
				}
				if op == "open-alarm" && alarms[0].Since.Unix() != 100 {
					t.Fatal(alarms)
				}
			} else {
				checkAutoAlarm(t, s, false)
			}
		})
	}
}

func TestAutoDeployCanceledWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, g := autoServer(t, okBuild(), "blog", "web")
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		unlock, err := s.acquireApp(ctx, "blog")
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		l := s.AutoDeployLoop()
		l.Pass(ctx)
		if ctx.Err() != context.DeadlineExceeded || g.resolveN != 2 {
			t.Fatal(ctx.Err(), g.resolveN)
		}
	})
}

func TestAutoDeployFreshBackoff(t *testing.T) {
	ctx := t.Context()
	s, g := autoServer(t, okBuild(), "blog")
	l := s.AutoDeployLoop()
	l.Acquire = func(wait context.Context, id string) (func(), error) {
		if _, err := s.SetAutoDeploy(ctx, &kadranv1.SetAutoDeployRequest{AppId: id, Enabled: true}); err != nil {
			t.Fatal(err)
		}
		g.err = status.Error(codes.Unavailable, "temporary")
		return s.acquireApp(wait, id)
	}
	l.Pass(ctx)
	l.Acquire = s.acquireApp
	g.err = nil
	l.Pass(ctx)
	if g.resolveN != 3 || autoState(t, s).GetCheckError() == "" {
		t.Fatal("new generation has no backoff", g.resolveN)
	}
	if _, err := s.store.DB().ExecContext(ctx, "UPDATE auto_deploy SET instance=instance+1"); err != nil {
		t.Fatal(err)
	}
	l.Pass(ctx)
	if g.resolveN != 4 || autoState(t, s).GetCheckError() != "" {
		t.Fatal("old instance blocked new one", g.resolveN)
	}
}
