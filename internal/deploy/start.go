package deploy

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/erkanrzgc/kadran/internal/store"
)

// Starting, çalışan replikanın açılış süresi henüz dolmadı.
const Starting = "starting"

// Resume, planlı duruştan sonra uygulamanın tam açılış süresini tanır.
func (r *Rollout) Resume(ctx context.Context, app store.App, rel store.Release) error {
	_, err := r.resume(ctx, app, rel, true)
	return err
}

func (r *Rollout) startGate(app store.App) GateOptions {
	g := r.gate
	if app.StartSeconds != 0 {
		g.Timeout = time.Duration(app.StartSeconds) * time.Second
	}
	return g
}

// Başarısız aday durmadan diski eski sürüme vermeyiz.
func (r *Rollout) launch(ctx context.Context, app store.App, rel store.Release, fresh bool, start func() error) error {
	var old string
	if app.StopFirst {
		deps, err := r.rec.deployments.ActiveDeployments(ctx)
		if err != nil {
			return err
		}
		for _, d := range deps {
			if d.AppID == app.ID {
				old = d.ReleaseID
				break
			}
		}
		if old == rel.ID {
			return errors.New("release already active")
		}
		if err := r.stopOthers(ctx, app.ID, rel.ID); err != nil {
			return errors.Join(err, r.restore(ctx, app, old, "", false))
		}
	}
	err := start()
	if err == nil {
		err = r.switchTraffic(ctx, app, rel.ID)
	}
	if err == nil || !app.StopFirst {
		return err
	}
	var skipped SkippedError
	var proxy ProxyError
	if errors.As(err, &skipped) && !errors.As(err, &proxy) {
		return err
	}
	activated := errors.As(err, &proxy)
	if activated && old == "" {
		return err
	}
	if recoverErr := r.restore(ctx, app, old, rel.ID, activated); recoverErr != nil {
		return errors.Join(err, recoverErr)
	}
	// Geri alma hedefi ve etkinleşmiş sürümler geçmişe aittir.
	if fresh && !activated {
		if cleaner, ok := r.lifecycle.(interface {
			RemoveRelease(context.Context, string, string) (uint32, error)
		}); ok {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
			defer cancel()
			_, removeErr := cleaner.RemoveRelease(cleanup, app.ID, rel.ID)
			return errors.Join(err, removeErr)
		}
	}
	return err
}

func (r *Rollout) stopOthers(ctx context.Context, appID, keep string) error {
	reps, err := r.lifecycle.ListReplicas(ctx, appID)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, rep := range reps {
		id := rep.ReleaseID
		if id == "" || id == keep || seen[id] || !rep.Running() {
			continue
		}
		if _, err := r.lifecycle.StopRelease(ctx, appID, id, r.drain.Grace); err != nil {
			return err
		}
		seen[id] = true
	}
	return nil
}

func (r *Rollout) restore(parent context.Context, app store.App, old, candidate string, activated bool) error {
	gate := r.startGate(app)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), gate.Timeout+2*time.Minute)
	defer cancel()
	if candidate != "" {
		if _, err := r.lifecycle.StopRelease(ctx, app.ID, candidate, r.drain.Grace); err != nil {
			return fmt.Errorf("cannot stop candidate: %w", err)
		}
	}
	if old == "" {
		return nil
	}
	if activated {
		if err := r.store.SetActiveRelease(ctx, app.ID, old); err != nil {
			return err
		}
	}
	for i := uint32(0); i < app.Replicas; i++ {
		if err := r.lifecycle.StartReplica(ctx, app.ID, old, i); err != nil {
			return fmt.Errorf("cannot restart previous release: %w", err)
		}
		r.noteStart(app, old, i)
	}
	if err := r.awaitReady(ctx, app, old, gate); err != nil {
		return fmt.Errorf("previous release not ready: %w", err)
	}
	res, err := r.rec.Reconcile(ctx)
	if err != nil {
		return err
	}
	if why, ok := res.Skipped[app.ID]; ok {
		return fmt.Errorf("cannot restore traffic: %s", why)
	}
	return nil
}

type restartKey struct {
	app, release string
	index        uint32
}

// Docker listesi son başlatmayı değil oluşturma zamanını verir.
func (r *Rollout) noteStart(app store.App, id string, i uint32) {
	key := restartKey{app.ID, id, i}
	at := r.clock.Now()
	r.restarts.Store(key, at)
	time.AfterFunc(r.startGate(app).Timeout, func() { r.restarts.CompareAndDelete(key, at) })
}

func (r *Rollout) opening(app store.App, id string, i uint32, created time.Time) bool {
	if v, ok := r.restarts.Load(restartKey{app.ID, id, i}); ok {
		if at, ok := v.(time.Time); ok && at.After(created) {
			created = at
		}
	}
	return !created.IsZero() && r.clock.Now().Before(created.Add(r.startGate(app).Timeout))
}
