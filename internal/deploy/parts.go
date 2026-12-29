package deploy

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/execclient"
	"github.com/erkanrzgc/kadran/internal/store"
)

type PartExecutor interface {
	EnsureNetwork(context.Context, string) (string, error)
	ListParts(context.Context, string) ([]execclient.Replica, error)
	CreateReplica(context.Context, execclient.CreateReplicaOptions) error
	StartReplica(context.Context, string, string, uint32) error
	StopReplica(context.Context, string, string, uint32, time.Duration) (uint32, error)
	RemoveReplica(context.Context, string, string, uint32) error
}

type Parts struct {
	Exec  PartExecutor
	Store *store.Store
}

// İmaj etiketi değişse de içerik aynıysa çalışan kopyayı koruruz.
func partHash(p store.AppPart, image string) (string, error) {
	b, err := json.Marshal(struct {
		Image string
		Spec  store.AppPart
	}{image, p})
	if err != nil {
		return "", errors.New("could not hash part")
	}
	return fmt.Sprintf("%x", sha256.Sum256(b)), nil
}

type change struct {
	part          store.AppPart
	before, after store.PartState
}

// İki indeks sırayla kullanılır. Eski konteyner karar verilene dek durur.
func (m Parts) Apply(ctx context.Context, app store.App, sha string, images map[string]string) error {
	if len(app.Parts) == 0 {
		return nil
	}
	if _, err := m.Exec.EnsureNetwork(ctx, app.ID); err != nil {
		return err
	}
	states := make(map[string]store.PartState, len(app.Parts))
	var changes []change
	for _, p := range app.Parts {
		hash, err := partHash(p, images[p.Name])
		if err != nil {
			return errors.Join(err, m.undo(ctx, app, changes))
		}
		old := app.PartStates[p.Name]
		state := old
		if old.Hash != hash {
			state = store.PartState{CommitSHA: sha, Hash: hash}
			if old.Hash != "" {
				state.Index = 1 - old.Index
			}
			changes = append(changes, change{p, old, state})
		}
		states[p.Name] = state
		if err := m.prepare(ctx, app, p, state, old.Hash != hash); err != nil {
			return errors.Join(fmt.Errorf("part %s: %w", p.Name, err), m.undo(ctx, app, changes))
		}
	}
	if len(changes) == 0 {
		return nil
	}
	if err := m.Store.SetPartStates(ctx, app.ID, states); err != nil {
		return errors.Join(fmt.Errorf("could not save the part state: %w", err), m.undo(ctx, app, changes))
	}
	for _, c := range changes {
		if c.before.Hash != "" {
			if err := m.Exec.RemoveReplica(ctx, app.ID, appdb.PartPrefix+c.part.Name, c.before.Index); err != nil {
				return fmt.Errorf("could not remove the previous container of part %s: %w", c.part.Name, err)
			}
		}
	}
	return nil
}

func (m Parts) prepare(ctx context.Context, app store.App, p store.AppPart, state store.PartState, changed bool) error {
	if err := m.ensure(ctx, app.ID, p, state, changed); err != nil {
		return err
	}
	if err := m.await(ctx, app, p, state.Index); err != nil {
		return GateError{Err: err, Output: lastOutput(ctx, m.Exec, app.ID, appdb.PartPrefix+p.Name, state.Index)}
	}
	return nil
}

func (m Parts) undo(parent context.Context, app store.App, changes []change) error {
	var errs []error
	for i := len(changes) - 1; i >= 0; i-- {
		c := changes[i]
		ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 2*time.Minute+startTimeout(app))
		err := m.putBack(ctx, app, c)
		cancel()
		if err != nil {
			errs = append(errs, fmt.Errorf("part %s: %w", c.part.Name, err))
		}
	}
	return errors.Join(errs...)
}

func (m Parts) putBack(ctx context.Context, app store.App, c change) error {
	if c.before.Hash != "" {
		return m.prepare(ctx, app, c.part, c.before, false)
	}
	id := appdb.PartPrefix + c.part.Name
	return m.discard(ctx, app.ID, id, c.after.Index)
}
