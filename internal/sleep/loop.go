// Package sleep, etkinlik sayacından uygulamaların uyku kararını verir.
package sleep

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/erkanrzgc/kadran/internal/deploy"
	"github.com/erkanrzgc/kadran/internal/proxydrv"
	"github.com/erkanrzgc/kadran/internal/store"
)

// Interval, uyuyan uygulama yokken iki tur arası.
const Interval = 30 * time.Second

type Database interface {
	ActiveDeployments(context.Context) ([]store.Deployment, error)
	ActiveDeployment(context.Context, string) (store.Deployment, error)
	GetApp(context.Context, string) (store.App, error)
	GetRelease(context.Context, string, string) (store.Release, error)
	SetAsleep(context.Context, string, int64) error
}

type Reader interface {
	Activity(context.Context) (*proxydrv.Activity, error)
}

type Router interface {
	Reconcile(context.Context) (deploy.Result, error)
}

type Runtime interface {
	Running(context.Context, store.App, string) (bool, error)
	Ready(context.Context, store.App, string) bool
	Start(context.Context, store.App, store.Release) error
	Stop(context.Context, store.App, string) error
}

type Loop struct {
	db      Database
	proxy   Reader
	routes  Router
	runtime Runtime
	locks   *deploy.Coordinator
	now     func() time.Time
	// Bu iki tabloya yalnız tarama döngüsü dokunur.
	history
}

func New(db Database, proxy Reader, routes Router, runtime Runtime, locks *deploy.Coordinator) *Loop {
	return &Loop{db: db, proxy: proxy, routes: routes, runtime: runtime, locks: locks, now: time.Now}
}

// Run, her turdan sonra beat ile yaşadığını bildirir.
func (l *Loop) Run(ctx context.Context, beat func()) {
	for ctx.Err() == nil {
		interval := l.cycle(ctx, true)
		beat()
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

func (l *Loop) read(ctx context.Context) *proxydrv.Activity {
	report, err := l.proxy.Activity(ctx)
	if err != nil {
		slog.Warn("could not read proxy activity", "error", err)
		return nil
	}
	// Sayaç aynı makinede. Eski ya da ileri tarihli raporla karar verme.
	if report == nil || l.now().Sub(time.UnixMilli(report.At)).Abs() > Interval {
		return nil
	}
	return report
}

func activity(report *proxydrv.Activity, key string) (proxydrv.AppActivity, bool) {
	if report == nil || report.At <= 0 {
		return proxydrv.AppActivity{}, false
	}
	a, ok := report.Apps[key]
	return a, ok
}

// Uzun hazır kapısı başka bir uygulamanın ilk isteğini bekletmez.
func (l *Loop) cycle(ctx context.Context, async bool) time.Duration {
	deps, err := l.db.ActiveDeployments(ctx)
	if err != nil {
		slog.Warn("could not check sleeping apps", "error", err)
		return time.Second
	}
	var report *proxydrv.Activity
	delay := Interval
	next := history{zero: map[string]int64{}, checked: map[string]int64{}}
	for _, d := range deps {
		if d.AsleepSince != 0 || d.SleepAfterMinutes != 0 && d.Domain != "" {
			report = l.read(ctx)
			break
		}
	}
	for _, d := range deps {
		if d.AsleepSince != 0 {
			delay = time.Second
		}
		if l.schedule(ctx, d, report, next, async) {
			delay = time.Second
		}
	}
	l.history = next
	return delay
}

type history struct{ zero, checked map[string]int64 }

func (l *Loop) schedule(ctx context.Context, d store.Deployment, report *proxydrv.Activity, next history, async bool) bool {
	if d.AsleepSince == 0 && (d.SleepAfterMinutes == 0 || d.Domain == "" || d.Pages.Maintenance) {
		return false // bakımda istek sayılmaz: sessizlik boşta olmak değildir
	}
	key := proxydrv.TrafficKey(d.AppID, d.AppCreatedAt)
	a, ok := activity(report, key)
	now := l.now().Unix()
	wake := d.AsleepSince != 0 && (d.SleepAfterMinutes == 0 || ok && a.Last >= d.AsleepSince)
	if d.AsleepSince != 0 {
		if last := l.checked[key]; !wake && last >= d.AsleepSince && now-last < int64(Interval/time.Second) {
			next.checked[key] = last
			return false
		}
	} else {
		if !ok {
			return false
		}
		if a.Last == 0 {
			next.zero[key] = l.zero[key]
			if next.zero[key] == 0 {
				next.zero[key] = now
			}
		}
		if !idle(d, a, next.zero[key], now) {
			return false
		}
	}
	unlock, free := l.locks.TryAcquire(d.AppID)
	if !free {
		return false
	}
	next.checked[key] = now
	since := next.zero[key]
	work := func() {
		defer unlock()
		if err := l.visit(ctx, d, key, since, wake); err != nil {
			slog.Warn("sleep transition failed", "app", d.AppID, "error", err)
		}
	}
	if async {
		go work()
	} else {
		work()
	}
	return true
}

func idle(d store.Deployment, a proxydrv.AppActivity, zero, now int64) bool {
	since := max(a.Last, zero, d.ActivatedAt.Unix())
	return a.Active == 0 && since > 0 && now-since >= int64(d.SleepAfterMinutes)*60
}

func (l *Loop) visit(ctx context.Context, d store.Deployment, key string, zero int64, wake bool) error {
	cur, err := l.db.ActiveDeployment(ctx, d.AppID)
	if err != nil {
		return err
	}
	if cur.AsleepSince != d.AsleepSince || cur.ReleaseID != d.ReleaseID || cur.SleepAfterMinutes != d.SleepAfterMinutes || cur.Pages.Maintenance != d.Pages.Maintenance ||
		cur.Domain != d.Domain || !cur.AppCreatedAt.Equal(d.AppCreatedAt) {
		return nil
	}
	if wake {
		return l.Wake(ctx, d.AppID)
	}
	app, err := l.db.GetApp(ctx, d.AppID)
	if err != nil {
		return err
	}
	if d.AsleepSince != 0 {
		running, err := l.runtime.Running(ctx, app, d.ReleaseID)
		if err != nil || !running {
			return err
		}
		// Açılışta ve yarıda kalan durdurmada rota doğrulanmadan durdurma.
		if err := l.route(ctx, d.AppID); err != nil {
			return err
		}
		return l.runtime.Stop(ctx, app, d.ReleaseID)
	}
	if !l.runtime.Ready(ctx, app, d.ReleaseID) {
		return nil
	}
	a, ok := activity(l.read(ctx), key)
	now := l.now().Unix()
	if !ok || a.Last == 0 && zero == 0 || !idle(cur, a, zero, now) {
		return nil
	}
	if err := l.db.SetAsleep(ctx, d.AppID, now); err != nil {
		return err
	}
	if err := l.route(ctx, d.AppID); err != nil {
		return errors.Join(err, l.clear(ctx, d.AppID))
	}
	// Eski rota son ölçümden sonra istek almış olabilir. Etkinlikte
	// veya sayaç kaybında çalışan konteynerlere geri dön.
	after, ok := activity(l.read(ctx), key)
	if !ok || after.Last < a.Last || !idle(cur, after, zero, now) {
		return l.clear(ctx, d.AppID)
	}
	return l.runtime.Stop(ctx, app, d.ReleaseID)
}

func (l *Loop) route(ctx context.Context, id string) error {
	res, err := l.routes.Reconcile(ctx)
	if err != nil {
		return err
	}
	deploy.WarnSkippedRedirects(res.SkippedRedirects)
	if why, ok := res.Skipped[id]; ok {
		return fmt.Errorf("could not route %s: %s", id, why)
	}
	return nil
}

// Wake, uygulama kilidini tutan çağıranın isteğini yerine getirir.
// Kapı düşse de gözetmen devralır; istemcinin ayrılması temizliği kesmez.
func (l *Loop) Wake(ctx context.Context, id string) error {
	d, err := l.db.ActiveDeployment(ctx, id)
	if err != nil || d.AsleepSince == 0 {
		return err
	}
	startErr := l.start(ctx, d)
	return errors.Join(startErr, l.clear(ctx, id))
}

func (l *Loop) start(ctx context.Context, d store.Deployment) error {
	app, err := l.db.GetApp(ctx, d.AppID)
	if err != nil {
		return err
	}
	rel, err := l.db.GetRelease(ctx, d.AppID, d.ReleaseID)
	if err != nil {
		return err
	}
	return l.runtime.Start(ctx, app, rel)
}

func (l *Loop) clear(parent context.Context, id string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
	defer cancel()
	if err := l.db.SetAsleep(ctx, id, 0); err != nil {
		return err
	}
	return l.route(ctx, id)
}
