package deploy

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/execclient"
	"github.com/erkanrzgc/kadran/internal/store"
)

type orderedLife struct {
	*fakeLifecycle
	events []string
}

func (l *orderedLife) StartReplica(ctx context.Context, a, id string, i uint32) error {
	l.events = append(l.events, "start "+id)
	return l.fakeLifecycle.StartReplica(ctx, a, id, i)
}

func (l *orderedLife) StopRelease(ctx context.Context, a, id string, d time.Duration) (uint32, error) {
	l.events = append(l.events, "stop "+id)
	return l.fakeLifecycle.StopRelease(ctx, a, id, d)
}

func (l *orderedLife) RemoveRelease(_ context.Context, _, id string) (uint32, error) {
	l.events = append(l.events, "remove "+id)
	return 1, nil
}

func TestStopFirstRecovery(t *testing.T) {
	for _, rollback := range []bool{false, true} {
		l := &orderedLife{fakeLifecycle: &fakeLifecycle{replicas: []execclient.Replica{running(testApp, relOld, 0, "172.20.0.2")}}}
		h := newHarness(t, l.fakeLifecycle, true)
		r := h.rollout
		r.lifecycle = l
		r.rec.deployments = fakeDeployments{{AppID: testApp, ReleaseID: relOld, Replicas: 1, Domain: "example.test", ContainerPort: 8080}}
		r.rec.replicas = fakeReplicas{byApp: map[string][]execclient.Replica{testApp: l.replicas}}
		app := testApplication()
		app.StopFirst = true
		app.StartSeconds = 120
		start := r.clock.Now()
		var err error
		if rollback {
			_, err = r.Rollback(t.Context(), app, store.Release{ID: relNew})
		} else {
			err = r.Run(t.Context(), app, store.Release{ID: relNew})
		}
		want := []string{"stop r1", "start r2", "stop r2", "start r1"}
		if !rollback {
			want = append(want, "remove r2")
		}
		if err == nil || !slices.Equal(l.events, want) || h.proxy.calls != 1 || r.clock.Now().Sub(start) != 124*time.Second || r.gate.Timeout != 90*time.Second {
			t.Errorf("rollback=%v %v %v loads=%d time=%v", rollback, l.events, err, h.proxy.calls, r.clock.Now().Sub(start))
		}
	}
}

func TestYoungReplica(t *testing.T) {
	l := &fakeLifecycle{replicas: bothReleasesUp()}
	h := newHarness(t, l, true)
	app := testApplication()
	app.StartSeconds = 300
	h.prober.err = errors.New("warming")
	l.replicas[1].CreatedAt = h.clock.Now()
	if _, why := h.rollout.Check(t.Context(), app, relNew); why != "starting" {
		t.Error(why)
	}
	h.clock.now = h.clock.now.Add(300 * time.Second)
	if _, why := h.rollout.Check(t.Context(), app, relNew); why == "starting" {
		t.Error(why)
	}
}

func TestRestartGrace(t *testing.T) {
	w := &healWorld{replicas: []execclient.Replica{stoppedReplica(relNew, 0)}}
	h := newHealHarness(t, w)
	h.app.StartSeconds = 300
	h.prober.err = errors.New("not ready")
	if _, err := h.rollout.Heal(t.Context(), h.app, h.rel); err == nil {
		t.Fatal("heal gate should fail")
	}
	if _, why := h.rollout.Check(t.Context(), h.app, relNew); why != Starting {
		t.Fatal(why)
	}
	h.clock.now = h.clock.now.Add(300 * time.Second)
	if _, why := h.rollout.Check(t.Context(), h.app, relNew); why == Starting {
		t.Fatal(why)
	}
}

func TestStopFirstActivationErrorRestartsOld(t *testing.T) {
	life := &fakeLifecycle{replicas: bothReleasesUp()}
	h := newHarness(t, life, true)
	h.rollout.rec.deployments = fakeDeployments{{AppID: testApp, ReleaseID: relOld, Replicas: 1}}
	h.acts.err = errors.New("activation unavailable")
	app := testApplication()
	app.StopFirst = true
	err := h.rollout.Run(t.Context(), app, store.Release{ID: relNew})
	if err == nil || !slices.Contains(life.started, testApp+"/"+relOld) {
		t.Errorf("old release was not restarted: %v", life.started)
	}
}
