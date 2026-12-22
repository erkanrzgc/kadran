package health

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/audit"
	"github.com/erkanrzgc/kadran/internal/store"
)

// barrierWait, düzenek takılırsa testin asılı kalmaması için üst sınır.
const barrierWait = 5 * time.Second

// parallelHealer, aynı anda kaç iyileştirme koştuğunu ölçer. Her
// iyileştirme girişini bildirir ve gate'ten izin gelene kadar bekler.
type parallelHealer struct {
	entered chan string
	gate    chan struct{}
	// stuck, izin gelse de release kapanana kadar bitmeyen uygulama.
	stuck   string
	release chan struct{}

	running, peak, heals atomic.Int32
}

func newParallelHealer(apps int) *parallelHealer {
	return &parallelHealer{
		entered: make(chan string, apps),
		gate:    make(chan struct{}, apps),
		release: make(chan struct{}),
	}
}

func (h *parallelHealer) Check(context.Context, store.App, string) (uint32, string) {
	return 0, "stopped"
}

func (h *parallelHealer) Heal(_ context.Context, app store.App, _ store.Release) (bool, error) {
	n := h.running.Add(1)
	defer h.running.Add(-1)
	for p := h.peak.Load(); n > p && !h.peak.CompareAndSwap(p, n); p = h.peak.Load() {
	}
	h.entered <- app.ID
	if app.ID == h.stuck {
		<-h.release
	} else {
		<-h.gate
	}
	h.heals.Add(1)
	return false, nil
}

// waitEntered, n iyileştirmenin başladığını görene kadar bekler.
func (h *parallelHealer) waitEntered(t *testing.T, n int) {
	t.Helper()
	for i := range n {
		select {
		case <-h.entered:
		case <-time.After(barrierWait):
			t.Fatalf("%d. iyileştirme başlamadı, %d bekleniyordu", i+1, n)
		}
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
	sup, err := New(h, st, &lockedAuditor{}, NopAlarms{}, SystemClock(), opts)
	if err != nil {
		t.Fatal(err)
	}
	return sup
}

func waitDone(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(barrierWait):
		t.Fatal("tur bitmedi")
	}
}

func inBackground(f func()) <-chan struct{} {
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	return done
}

// TestStartupHealsAppsInParallelUpToTheLimit: sınır kadar iyileştirme aynı
// anda başlar, fazlası yer açılana kadar bekler (K-169).
func TestStartupHealsAppsInParallelUpToTheLimit(t *testing.T) {
	const apps = startupParallel + 2
	h := newParallelHealer(apps)
	sup := parallelSupervisor(t, h, manyApps(apps), DefaultOptions)
	done := inBackground(func() { sup.StartupCycle(context.Background()) })

	h.waitEntered(t, startupParallel)
	select {
	case id := <-h.entered:
		t.Errorf("sınır doluyken %s de başladı", id)
	case <-time.After(50 * time.Millisecond):
	}
	for range apps {
		h.gate <- struct{}{}
	}
	waitDone(t, done)
	if got := h.heals.Load(); got != apps {
		t.Errorf("%d iyileştirme bitti, %d bekleniyordu", got, apps)
	}
	if got := h.peak.Load(); got != startupParallel {
		t.Errorf("aynı anda en çok %d iyileştirme koştu, %d bekleniyordu", got, startupParallel)
	}
}

// TestNormalCycleStaysSequential: paralellik yalnız açılış turunda.
func TestNormalCycleStaysSequential(t *testing.T) {
	const apps = 3
	h := newParallelHealer(apps)
	sup := parallelSupervisor(t, h, manyApps(apps), DefaultOptions)
	done := inBackground(func() { sup.Cycle(context.Background()) })

	h.waitEntered(t, 1)
	select {
	case id := <-h.entered:
		t.Errorf("normal turda %s ötekini beklemeden başladı", id)
	case <-time.After(50 * time.Millisecond):
	}
	for range apps {
		h.gate <- struct{}{}
	}
	waitDone(t, done)
	if got := h.peak.Load(); got != 1 {
		t.Errorf("normal turda aynı anda %d iyileştirme koştu, 1 bekleniyordu", got)
	}
}

// TestStuckAppDoesNotHoldBackTheOthers: açılışta takılan bir uygulama
// ötekilerin iyileşmesini bekletmez, ama tur onu bekler.
func TestStuckAppDoesNotHoldBackTheOthers(t *testing.T) {
	const apps = startupParallel + 2
	h := newParallelHealer(apps)
	h.stuck = "app0"
	for range apps {
		h.gate <- struct{}{}
	}
	sup := parallelSupervisor(t, h, manyApps(apps), DefaultOptions)
	done := inBackground(func() { sup.StartupCycle(context.Background()) })

	h.waitEntered(t, apps)
	select {
	case <-done:
		t.Error("tur, süren iyileştirmeyi beklemeden bitti")
	case <-time.After(50 * time.Millisecond):
	}
	close(h.release)
	waitDone(t, done)
	if got := h.heals.Load(); got != apps {
		t.Errorf("%d iyileştirme bitti, %d bekleniyordu", got, apps)
	}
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
	const apps = startupParallel + 2
	var n atomic.Int32
	opts := DefaultOptions
	opts.Progress = func() { n.Add(1) }
	h := newParallelHealer(apps)
	for range apps {
		h.gate <- struct{}{}
	}
	parallelSupervisor(t, h, manyApps(apps), opts).StartupCycle(context.Background())
	if got := n.Load(); got != apps+1 {
		t.Errorf("ilerleme %d kez bildirildi, %d bekleniyordu", got, apps+1)
	}
}
