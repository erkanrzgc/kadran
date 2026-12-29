package deploy

import (
	"errors"
	"testing"

	"github.com/erkanrzgc/kadran/internal/proxydrv"
	"github.com/erkanrzgc/kadran/internal/store"
)

func TestSleepingWithoutContainers(t *testing.T) {
	p := &fakeProxy{}
	r, err := New(fakeDeployments{{AppID: "a", Domain: "a.example", AsleepSince: 100}}, fakeReplicas{}, p, testAdmin())
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Reconcile(t.Context())
	if err != nil || len(res.Routed) != 1 {
		t.Fatal(err, res)
	}
	set, err := proxydrv.SafeRoutes(p.loaded)
	if err != nil || !set.Routes[0].Asleep {
		t.Fatal(set, err)
	}
}

func TestTryAcquireSkipsBusy(t *testing.T) {
	c := NewCoordinator()
	release, _ := c.Acquire(t.Context(), "a")
	if _, ok := c.TryAcquire("a"); ok {
		t.Fatal("kilit dolu")
	}
	release()
	unlock, ok := c.TryAcquire("a")
	if !ok {
		t.Fatal("kilit boş")
	}
	unlock()
}

func TestSleepPartsOrderAndGate(t *testing.T) {
	m, host := newParts(t)
	if _, err := apply(t, m, host, "one"); err != nil {
		t.Fatal(err)
	}
	app, err := m.Store.GetApp(t.Context(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &fakeLifecycle{replicas: bothReleasesUp()}, true)
	power := Power{Rollout: h.rollout, Parts: m}
	fail := errors.New("denied")
	h.life.stopErr = fail
	if err := power.Stop(t.Context(), app, relNew); !errors.Is(err, fail) || !host.replicas[0].Running() {
		t.Fatal(err, host.steps)
	}
	h.life.stopErr = nil
	if err := power.Stop(t.Context(), app, relNew); err != nil || host.replicas[0].Running() {
		t.Fatal(err, host.steps)
	}
	host.fail["start part-sql/0"] = fail
	rel := store.Release{ID: relNew}
	if err := power.Start(t.Context(), app, rel); !errors.Is(err, fail) || len(h.life.started) != 0 {
		t.Fatal(err, h.life.started)
	}
	delete(host.fail, "start part-sql/0")
	app.HealthPath = "/"
	if err := power.Start(t.Context(), app, rel); err != nil || len(h.prober.seen) < DefaultGate.Successes || !host.replicas[0].Running() {
		t.Fatal(err, h.prober.seen, host.steps)
	}
}
