package health

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/deploy"
	"github.com/erkanrzgc/kadran/internal/store"
)

type partStore struct{ *fakeStore }

func (p partStore) GetApp(ctx context.Context, id string) (store.App, error) {
	app, err := p.fakeStore.GetApp(ctx, id)
	app.Parts = []store.AppPart{{Name: "sql", Port: 3306}}
	app.PartStates = map[string]store.PartState{"sql": {Hash: "h", CommitSHA: "abc"}}
	return app, err
}

type watchedParts struct {
	starts int
	ready  bool
}

func (p *watchedParts) CheckPart(context.Context, store.App, store.AppPart) (bool, bool, error) {
	return p.ready, !p.ready, nil
}

func (p *watchedParts) StartPart(context.Context, store.App, store.AppPart) error {
	p.starts++
	return nil
}

func TestPartsBeforeApplication(t *testing.T) {
	h := newHarness(t, &fakeHealer{})
	h.sup.store = partStore{h.store}
	p := &watchedParts{}
	h.sup.opts.Parts = p
	h.sup.StartupCycle(t.Context())
	if p.starts != 1 || h.healer.heals != 0 {
		t.Fatal("started app before part")
	}
	// Çöken parça her turda değil, giderek seyrek başlatılır.
	h.clock.now = h.clock.now.Add(time.Millisecond)
	if h.cycles(1); p.starts != 1 {
		t.Fatal("started again without waiting")
	}
	for range 4 {
		h.clock.now = h.clock.now.Add(DefaultOptions.BackoffMax)
		h.cycles(1)
	}
	if len(h.alarms.raised) == 0 || !strings.Contains(h.alarms.raised[0].ID, "sql") {
		t.Fatal("missing alarm")
	}
	p.ready = true
	h.cycles(3)
	if h.healer.heals == 0 || !strings.Contains(strings.Join(h.alarms.cleared, ","), "sql") {
		t.Fatal("not recovered")
	}
}

// Hiç açılmayan bir parça, uygulamanın iyileştirilmesini sonsuza dek durdurmaz.
func TestBrokenPartDoesNotBlockHealingForever(t *testing.T) {
	h := newHarness(t, &fakeHealer{})
	h.sup.store = partStore{h.store}
	h.sup.opts.Parts = &watchedParts{}
	h.cycles(1)
	if h.healer.heals != 0 {
		t.Fatal("parça beklenmeden uygulama iyileştirildi")
	}
	h.clock.now = h.clock.now.Add(deploy.DefaultGate.Timeout)
	h.cycles(3)
	if h.healer.heals == 0 {
		t.Fatal("süresi dolan parça uygulamanın iyileştirilmesini durdurdu")
	}
}

type pendingPartStore struct{ *fakeStore }

func (p pendingPartStore) GetApp(ctx context.Context, id string) (store.App, error) {
	app, err := p.fakeStore.GetApp(ctx, id)
	app.Parts = []store.AppPart{{Name: "mysql", Port: 3306}}
	return app, err
}

func TestSavedPartWaitsForDeploy(t *testing.T) {
	h := newHarness(t, &fakeHealer{})
	h.sup.store = pendingPartStore{h.store}
	p := &watchedParts{}
	h.sup.opts.Parts = p
	h.sup.StartupCycle(t.Context())
	if p.starts != 0 || h.healer.heals == 0 {
		t.Fatal("dağıtılmamış servis gözetimi engelledi")
	}
}
