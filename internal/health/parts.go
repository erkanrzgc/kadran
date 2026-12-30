package health

import (
	"context"
	"log/slog"
	"time"

	"github.com/erkanrzgc/kadran/internal/alarm"
	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/audit"
	"github.com/erkanrzgc/kadran/internal/deploy"
	"github.com/erkanrzgc/kadran/internal/store"
)

type PartService interface {
	CheckPart(context.Context, store.App, store.AppPart) (ready, needsStart bool, err error)
	StartPart(context.Context, store.App, store.AppPart) error
}

type partState struct {
	starts          int
	next, downSince time.Time
}

// partsReady, parçaları gözetir ve uygulamaya bakılıp bakılmayacağını söyler.
// Açılmakta olan parça beklenir; süresi dolan beklenmez, yoksa tek bozuk parça
// uygulamanın iyileştirilmesini de durdururdu.
//
// Sıra kilidi, dağıtım sırasında bilerek durdurulmuş bir parçanın yeniden
// başlatılmasını önler.
func (s *Supervisor) partsReady(ctx context.Context, d store.Deployment, st *appState) bool {
	if s.opts.Parts == nil {
		return false
	}
	wait, cancel := context.WithTimeout(ctx, s.opts.Interval)
	release, err := s.coordinator.Acquire(wait, d.AppID)
	cancel()
	if err != nil {
		return false
	}
	defer release()
	current, err := s.store.ActiveDeployment(ctx, d.AppID)
	if err != nil || current.AsleepSince != 0 || current.ReleaseID != d.ReleaseID {
		return false
	}
	app, err := s.store.GetApp(ctx, d.AppID)
	if err != nil {
		return false
	}
	if st.parts == nil {
		st.parts = map[string]*partState{}
	}
	ready := true
	for _, p := range app.Parts {
		// Yalnız kaydedilen parça ilk dağıtımını bekler.
		if _, ok := app.PartStates[p.Name]; !ok {
			continue
		}
		if st.parts[p.Name] == nil {
			st.parts[p.Name] = &partState{}
		}
		if !s.visitPart(ctx, app, p, st.parts[p.Name]) {
			ready = false
		}
		s.progress()
	}
	return ready
}

func (s *Supervisor) visitPart(ctx context.Context, app store.App, p store.AppPart, st *partState) bool {
	id := alarm.KindPartDown + ":" + app.ID + ":" + p.Name
	ready, restart, err := s.opts.Parts.CheckPart(ctx, app, p)
	if ctx.Err() != nil {
		return false
	}
	if err == nil && ready {
		*st = partState{}
		s.alarms.Clear(ctx, id)
		return true
	}
	now := s.clock.Now()
	if st.downSince.IsZero() {
		st.downSince = now
	}
	grace := deploy.DefaultGate.Timeout
	if app.StartSeconds != 0 {
		grace = time.Duration(app.StartSeconds) * time.Second
	}
	overdue := now.Sub(st.downSince) >= grace
	if st.starts >= s.opts.HealsBeforeAlarm || overdue {
		s.alarms.Raise(ctx, store.Alarm{ID: id, Kind: alarm.KindPartDown, Target: app.ID,
			Severity: store.SeverityCritical, Since: st.downSince, Detail: "part " + p.Name + " does not accept connections; Kadran starts it again whenever it stops"})
	}
	if err != nil || !restart || now.Before(st.next) {
		return overdue
	}
	st.starts++
	st.next = now.Add(s.backoff(st.starts))
	outcome := audit.OutcomeSuccess
	if err := s.opts.Parts.StartPart(ctx, app, p); err != nil {
		slog.Warn("part could not be started", "app", app.ID, "part", p.Name, "error", err)
		outcome = audit.OutcomeFailure
	}
	s.record(ctx, "part.start", store.Deployment{AppID: app.ID, ReleaseID: appdb.PartPrefix + p.Name}, outcome, "{}")
	return overdue
}
