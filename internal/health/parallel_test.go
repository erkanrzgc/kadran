package health

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/erkanrzgc/kadran/internal/audit"
	"github.com/erkanrzgc/kadran/internal/store"
)

// wantParallel, startupParallel'den AYRI yazılı: sınırı değiştiren biri bu
// testi de bilerek değiştirsin.
const wantParallel = 4

// parallelHealer, süren iyileştirmeleri sayar. Her iyileştirme gate'ten
// izin gelene kadar bekler; stuck uygulaması release kapanana kadar.
type parallelHealer struct {
	gate    chan struct{}
	stuck   string
	release chan struct{}

	running, heals atomic.Int32
}

func newParallelHealer(apps int) *parallelHealer {
	return &parallelHealer{gate: make(chan struct{}, apps), release: make(chan struct{})}
}

func (h *parallelHealer) Check(context.Context, store.App, string) (uint32, string) {
	return 0, "stopped"
}

func (h *parallelHealer) Heal(_ context.Context, app store.App, _ store.Release) (bool, error) {
	h.running.Add(1)
	defer h.running.Add(-1)
	if app.ID == h.stuck {
		<-h.release
	} else {
		<-h.gate
	}
	h.heals.Add(1)
	return false, nil
}

func (h *parallelHealer) open(n int) {
	for range n {
		h.gate <- struct{}{}
	}
}

// expect, bütün goroutine'ler durunca süren ve biten iyileştirmeleri ölçer.
// synctest.Wait sayesinde sonuç makinenin hızına bağlı değil.
func (h *parallelHealer) expect(t *testing.T, running, healed int32) {
	t.Helper()
	synctest.Wait()
	if r, d := h.running.Load(), h.heals.Load(); r != running || d != healed {
		t.Errorf("süren %d, biten %d iyileştirme; %d ve %d bekleniyordu", r, d, running, healed)
	}
}

// lockedAuditor, eşzamanlı ziyaretlerin kullandığı denetim sahtesi.
type lockedAuditor struct {
	mu sync.Mutex
	n  int
}

func (a *lockedAuditor) AppendAudit(_ context.Context, r audit.Record) (audit.Record, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.n++
	return r, nil
}

func manyApps(n int) *fakeStore {
	st := &fakeStore{}
	for i := range n {
		st.deps = append(st.deps, store.Deployment{AppID: fmt.Sprintf("app%d", i), ReleaseID: "r1"})
	}
	return st
}

func parallelSupervisor(t *testing.T, h Healer, st Deployments, opts Options) *Supervisor {
	t.Helper()
	opts.FailuresBeforeHeal = 1
	sup, err := New(h, noDatabases{}, noDatabases{}, st, &lockedAuditor{}, NopAlarms{}, SystemClock(), opts)
	if err != nil {
		t.Fatal(err)
	}
	return sup
}

func inBackground(f func()) <-chan struct{} {
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	return done
}

// TestStartupHealsAppsInParallelUpToTheLimit: sınır kadar iyileştirme aynı
// anda başlar, fazlası yer açılana kadar bekler (K-169).
func TestStartupHealsAppsInParallelUpToTheLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const apps = wantParallel + 2
		h := newParallelHealer(apps)
		sup := parallelSupervisor(t, h, manyApps(apps), DefaultOptions)
		done := inBackground(func() { sup.StartupCycle(t.Context()) })

		h.expect(t, wantParallel, 0)
		h.open(1)
		h.expect(t, wantParallel, 1)
		h.open(apps - 1)
		<-done
		h.expect(t, 0, apps)
	})
}

// TestNormalCycleStaysSequential: paralellik yalnız açılış turunda.
func TestNormalCycleStaysSequential(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const apps = 3
		h := newParallelHealer(apps)
		sup := parallelSupervisor(t, h, manyApps(apps), DefaultOptions)
		done := inBackground(func() { sup.Cycle(t.Context()) })

		h.expect(t, 1, 0)
		h.open(1)
		h.expect(t, 1, 1)
		h.open(apps - 1)
		<-done
		h.expect(t, 0, apps)
	})
}

// TestStuckAppDoesNotHoldBackTheOthers: açılışta takılan bir uygulama
// ötekilerin iyileşmesini bekletmez, ama tur onu bekler.
func TestStuckAppDoesNotHoldBackTheOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const apps = wantParallel + 2
		h := newParallelHealer(apps)
		h.stuck = "app0"
		h.open(apps)
		sup := parallelSupervisor(t, h, manyApps(apps), DefaultOptions)
		done := inBackground(func() { sup.StartupCycle(t.Context()) })

		h.expect(t, 1, apps-1)
		select {
		case <-done:
			t.Error("tur, süren iyileştirmeyi beklemeden bitti")
		default:
		}
		close(h.release)
		<-done
		h.expect(t, 0, apps)
	})
}

// TestCanceledStartupStopsAdmittingApps: kapanışta sıradaki uygulamalara
// başlanmaz, süren ziyaretler beklenir.
func TestCanceledStartupStopsAdmittingApps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const apps = wantParallel + 2
		var visits atomic.Int32
		opts := DefaultOptions
		opts.Progress = func() { visits.Add(1) }
		h := newParallelHealer(apps)
		sup := parallelSupervisor(t, h, manyApps(apps), opts)
		ctx, cancel := context.WithCancel(t.Context())
		done := inBackground(func() { sup.StartupCycle(ctx) })

		h.expect(t, wantParallel, 0)
		cancel()
		h.expect(t, wantParallel, 0)
		h.open(apps)
		<-done
		// Tur başı damgası + başlamış ziyaretler.
		if got := visits.Load(); got != wantParallel+1 {
			t.Errorf("iptalden sonra yeni ziyaret başladı: %d damga, %d bekleniyordu", got, wantParallel+1)
		}
	})
}

// movedStore, tur başında okunan sürüm artık aktif değilmiş gibi davranır:
// her ziyaret durumu haritadan SİLER. -race bu yolu eşzamanlı sınar.
type movedStore struct{ *fakeStore }

func (movedStore) ActiveDeployment(_ context.Context, id string) (store.Deployment, error) {
	return store.Deployment{AppID: id, ReleaseID: "r2"}, nil
}

func TestParallelVisitsMayDropStateTogether(t *testing.T) {
	const apps = 32
	h := newParallelHealer(apps)
	sup := parallelSupervisor(t, h, movedStore{manyApps(apps)}, DefaultOptions)
	sup.StartupCycle(context.Background())

	if got := h.heals.Load(); got != 0 {
		t.Errorf("eskimiş sürüm için %d iyileştirme koştu", got)
	}
	if len(sup.state) != 0 {
		t.Errorf("%d uygulamanın durumu silinmedi", len(sup.state))
	}
}

// TestStartupReportsProgressPerVisit: watchdog damgası açılışta da tur başı
// ve her ziyaret için bir kez tazelenir.
func TestStartupReportsProgressPerVisit(t *testing.T) {
	const apps = wantParallel + 2
	var n atomic.Int32
	opts := DefaultOptions
	opts.Progress = func() { n.Add(1) }
	h := newParallelHealer(apps)
	h.open(apps)
	parallelSupervisor(t, h, manyApps(apps), opts).StartupCycle(context.Background())
	if got := n.Load(); got != apps+1 {
		t.Errorf("ilerleme %d kez bildirildi, %d bekleniyordu", got, apps+1)
	}
}
