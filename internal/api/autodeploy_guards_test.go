package api

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/autodeploy"
	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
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

func TestAutoDeployIndependentGuards(t *testing.T) {
	// Her denetimi tek başına sına. Normalde dal değişimi kuşağı da artırır.
	for name, change := range map[string]string{
		"instance": "UPDATE auto_deploy SET instance=instance+1",
		"paused":   "UPDATE apps SET git_branch='next'; UPDATE auto_deploy SET generation=generation-1",
		"branch":   "UPDATE apps SET git_branch='next'; UPDATE auto_deploy SET branch='next',generation=generation-1",
	} {
		t.Run(name, func(t *testing.T) {
			s, g := autoServer(t, okBuild(), "blog")
			g.sha = strings.Repeat("c", 40)
			l := s.AutoDeployLoop()
			l.Acquire = func(ctx context.Context, id string) (func(), error) {
				unlock, err := s.acquireApp(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := s.store.DB().ExecContext(ctx, change); err != nil {
					unlock()
					t.Fatal(err)
				}
				return unlock, nil
			}
			l.Pass(t.Context())
			if autoState(t, s).GetSeenSha() == g.sha {
				t.Fatal("stale tip recorded")
			}
		})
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
