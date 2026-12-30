package deploy

import (
	"context"
	"errors"
	"fmt"

	"github.com/erkanrzgc/kadran/internal/store"
)

// Power, uyku geçişlerinde dağıtımın kapılarını ve yürütücüsünü kullanır.
type Power struct {
	Rollout *Rollout
	Parts   Parts
}

func (p Power) Ready(ctx context.Context, app store.App, id string) bool {
	for _, part := range app.Parts {
		if ready, _, err := p.Parts.CheckPart(ctx, app, part); err != nil || !ready {
			return false
		}
	}
	n, _ := p.Rollout.Check(ctx, app, id)
	return n >= app.Replicas
}

func (p Power) Stop(ctx context.Context, app store.App, id string) error {
	r := p.Rollout
	if _, err := r.lifecycle.StopRelease(ctx, app.ID, id, r.drain.Grace); err != nil {
		return fmt.Errorf("could not stop release %s: %w", id, err)
	}
	if len(app.Parts) == 0 {
		return nil
	}
	reps, err := p.Parts.Exec.ListParts(ctx, app.ID)
	if err != nil {
		return fmt.Errorf("could not list parts: %w", err)
	}
	var errs []error
	for _, rep := range reps {
		if !rep.Running() {
			continue
		}
		if _, err := p.Parts.Exec.StopReplica(ctx, app.ID, rep.ReleaseID, rep.Index, r.drain.Grace); err != nil {
			errs = append(errs, fmt.Errorf("could not stop %s: %w", rep.ReleaseID, err))
		}
	}
	return errors.Join(errs...)
}

func (m Parts) ResumeAll(ctx context.Context, app store.App) error {
	if len(app.Parts) == 0 {
		return nil
	}
	if _, err := m.Exec.EnsureNetwork(ctx, app.ID); err != nil {
		return err
	}
	for _, part := range app.Parts {
		state, ok := app.PartStates[part.Name]
		if !ok {
			return fmt.Errorf("missing state of part %s", part.Name)
		}
		if err := m.prepare(ctx, app, part, state, false); err != nil {
			return fmt.Errorf("part %s: %w", part.Name, err)
		}
	}
	return nil
}

func (p Power) Start(ctx context.Context, app store.App, rel store.Release) error {
	if err := p.Parts.ResumeAll(ctx, app); err != nil {
		return err
	}
	r := p.Rollout
	if _, err := r.lifecycle.EnsureNetwork(ctx, app.ID); err != nil {
		return err
	}
	if _, err := r.ensureReplicas(ctx, app, rel); err != nil {
		return err
	}
	if err := r.awaitReady(ctx, app, rel.ID, r.startGate(app)); err != nil {
		return GateError{Err: fmt.Errorf("wake gate failed: %w", err), Output: lastOutput(ctx, r.lifecycle, app.ID, rel.ID, 0)}
	}
	return nil
}

func (p Power) Running(ctx context.Context, app store.App, id string) (bool, error) {
	reps, err := p.Rollout.lifecycle.ListReplicas(ctx, app.ID)
	if err != nil {
		return false, fmt.Errorf("could not inspect sleeping app: %w", err)
	}
	for _, rep := range reps {
		if rep.ReleaseID == id && rep.Running() {
			return true, nil
		}
	}
	if len(app.Parts) == 0 {
		return false, nil
	}
	parts, err := p.Parts.Exec.ListParts(ctx, app.ID)
	if err != nil {
		return false, fmt.Errorf("could not inspect sleeping parts: %w", err)
	}
	for _, part := range parts {
		if part.Running() {
			return true, nil
		}
	}
	return false, nil
}
