package sleep

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/deploy"
	"github.com/erkanrzgc/kadran/internal/proxydrv"
	"github.com/erkanrzgc/kadran/internal/store"
)

type fixture struct {
	d                      store.Deployment
	clock                  int64
	reads                  []int64
	active                 int64
	log                    []string
	gate, route, stopErr   error
	cancelStart            context.CancelFunc
	broken, stale, stopped bool
}

func (f *fixture) ActiveDeployments(context.Context) ([]store.Deployment, error) {
	return []store.Deployment{f.d}, nil
}

func (f *fixture) ActiveDeployment(context.Context, string) (store.Deployment, error) {
	return f.d, nil
}

func (f *fixture) GetApp(context.Context, string) (store.App, error) {
	return store.App{ID: f.d.AppID, Replicas: 1, AsleepSince: f.d.AsleepSince}, nil
}

func (f *fixture) GetRelease(context.Context, string, string) (store.Release, error) {
	return store.Release{ID: "r1"}, nil
}

func (f *fixture) SetAsleep(_ context.Context, _ string, n int64) error {
	f.d.AsleepSince = n
	if n == 0 {
		f.log = append(f.log, "clear")
	} else {
		f.log = append(f.log, "save")
	}
	return nil
}

func (f *fixture) Activity(context.Context) (*proxydrv.Activity, error) {
	a := &proxydrv.Activity{At: f.clock * 1000, Apps: map[string]proxydrv.AppActivity{}}
	if f.stale {
		a.At = 1000
	}
	n := f.reads[0]
	if len(f.reads) > 1 {
		f.reads = f.reads[1:]
	}
	if n == -1 {
		return nil, errors.New("read")
	}
	if n != -2 {
		a.Apps[proxydrv.TrafficKey("web", f.d.AppCreatedAt)] = proxydrv.AppActivity{Last: n, Active: f.active}
	}
	return a, nil
}

func (f *fixture) Reconcile(context.Context) (deploy.Result, error) {
	f.log = append(f.log, "route")
	return deploy.Result{}, f.route
}

func (f *fixture) Ready(context.Context, store.App, string) bool { return !f.broken }

func (f *fixture) Stop(ctx context.Context, _ store.App, _ string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.log = append(f.log, "stop")
	return f.stopErr
}

func (f *fixture) Start(context.Context, store.App, store.Release) error {
	f.log = append(f.log, "start")
	if f.cancelStart != nil {
		f.cancelStart()
	}
	return f.gate
}

func setup(reads ...int64) (*fixture, *Loop) {
	f := &fixture{clock: 1000, d: store.Deployment{AppID: "web", Domain: "a.example", ReleaseID: "r1", SleepAfterMinutes: 5}, reads: reads}
	l := New(f, f, f, f, deploy.NewCoordinator())
	l.now = func() time.Time { return time.Unix(f.clock, 0) }
	return f, l
}

func (f *fixture) want(t *testing.T, want string) {
	t.Helper()
	if got := strings.Join(f.log, " "); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSleepFailedOrEmptyRead(t *testing.T) {
	for _, seq := range [][]int64{{-1}, {-2}, {1, -1}, {1, -2}, {1, 999}, {1, 0}} {
		f, l := setup(seq...)
		l.cycle(t.Context(), false)
		f.want(t, "")
	}
}

func TestSleepOpenConnectionAndBusyLock(t *testing.T) {
	f, l := setup(1)
	f.active = 1
	l.cycle(t.Context(), false)
	f.active = 0
	unlock, _ := l.locks.TryAcquire("web")
	l.cycle(t.Context(), false)
	unlock()
	f.want(t, "")
}

func TestSleepRestartAndWake(t *testing.T) {
	f, l := setup(0)
	if l.cycle(t.Context(), false) != 30*time.Second {
		t.Fatal("sıklık")
	}
	f.clock += 299
	l.cycle(t.Context(), false)
	f.want(t, "")
	f.clock++
	if l.cycle(t.Context(), false) != time.Second {
		t.Fatal("uyuyanın sıklığı")
	}
	f.want(t, "save route stop")
	f.reads = []int64{f.clock}
	l.cycle(t.Context(), false)
	f.want(t, "save route stop start clear route")
}

func TestSleepRouteFailureKeepsRunning(t *testing.T) {
	f, l := setup(1)
	f.route = errors.New("proxy")
	l.cycle(t.Context(), false)
	if f.d.AsleepSince != 0 || strings.Contains(strings.Join(f.log, " "), "stop") {
		t.Fatal(f)
	}
}

func TestWakeFailureKeepsSleepingAndRetries(t *testing.T) {
	f, l := setup(999)
	f.d.AsleepSince = 500
	f.gate = errors.New("gate")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f.cancelStart = cancel
	if err := l.Wake(ctx, "web"); !errors.Is(err, f.gate) {
		t.Fatal(err)
	}
	f.want(t, "start stop")
	if f.d.AsleepSince != 500 {
		t.Fatal("hazır olmayan uygulama uyanık işaretlendi")
	}
	f.gate = nil
	f.cancelStart = nil
	l.cycle(t.Context(), false)
	f.want(t, "start stop start clear route")
}

func TestWakeCleanupFailureKeepsStopPending(t *testing.T) {
	f, l := setup(0)
	f.d.AsleepSince = 500
	f.gate, f.stopErr = errors.New("gate"), errors.New("stop")
	err := l.Wake(t.Context(), "web")
	if !errors.Is(err, f.gate) || !errors.Is(err, f.stopErr) {
		t.Fatal(err)
	}
	f.stopErr = nil
	l.cycle(t.Context(), false)
	f.want(t, "start stop route stop")
}

type busyOnSwitch struct{ *fixture }

func (r busyOnSwitch) Reconcile(ctx context.Context) (deploy.Result, error) {
	r.active = 1
	return r.fixture.Reconcile(ctx)
}

func TestSleepChecksActivityAfterSwitch(t *testing.T) {
	for _, last := range []int64{1, 1000, -1, -2, 0} {
		f, l := setup(1, 1, last)
		if last == 1 {
			l.routes = busyOnSwitch{f}
		}
		l.cycle(t.Context(), false)
		f.want(t, "save route clear route")
		if f.d.AsleepSince != 0 {
			t.Fatal("uyku iptal edilmedi")
		}
	}
}

func TestSleepingAfterRestart(t *testing.T) {
	f, l := setup(-1)
	f.d.AsleepSince = 500
	l.cycle(t.Context(), false)
	f.want(t, "route stop")
	f.d.SleepAfterMinutes = 0
	l.cycle(t.Context(), false)
	f.want(t, "route stop start clear route")
}

func TestSleepingStoppedNeedsNoReload(t *testing.T) {
	f, l := setup(0)
	f.d.AsleepSince = 500
	f.stopped = true
	l.cycle(t.Context(), false)
	f.want(t, "")
}

func TestSleepIdleAfterReadOutage(t *testing.T) {
	f, l := setup(0)
	l.cycle(t.Context(), false)
	f.clock += 300
	f.reads = []int64{-1}
	l.cycle(t.Context(), false)
	f.reads = []int64{0}
	l.cycle(t.Context(), false)
	f.want(t, "")
}

func TestSleepStaleReport(t *testing.T) {
	f, l := setup(1)
	f.stale = true
	l.cycle(t.Context(), false)
	f.want(t, "")
}

// Bekçi, takılan döngüyü ancak turlar bildirilirse görür.
func TestRunBeats(t *testing.T) {
	_, l := setup(-1)
	ctx, cancel := context.WithCancel(t.Context())
	beats := 0
	l.Run(ctx, func() { beats++; cancel() })
	if beats != 1 {
		t.Fatal(beats)
	}
}

func (f *fixture) Running(context.Context, store.App, string) (bool, error) { return !f.stopped, nil }
