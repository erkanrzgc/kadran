package deploy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/execclient"
	"github.com/erkanrzgc/kadran/internal/store"
)

func startTimeout(app store.App) time.Duration {
	if app.StartSeconds == 0 {
		return DefaultGate.Timeout
	}
	return time.Duration(app.StartSeconds) * time.Second
}

func partOptions(appID string, p store.AppPart, state store.PartState) execclient.CreateReplicaOptions {
	vols := replicaVolumes(p.Volumes)
	for i, v := range vols {
		vols[i].VolumeName = p.Name + "-" + v.VolumeName
	}
	return execclient.CreateReplicaOptions{
		AppID: appID, ReleaseID: appdb.PartPrefix + p.Name, Index: state.Index, CommitSHA: state.CommitSHA,
		ContainerPort: p.Port, Env: copyEnv(p.Env), Volumes: vols,
		Limits: execclient.Limits{MemoryBytes: p.MemoryBytes, CPUMillis: p.CPUMillis, BlkioWeight: p.BlkioWeight},
	}
}

func (m Parts) discard(ctx context.Context, appID, id string, i uint32) error {
	if _, err := m.Exec.StopReplica(ctx, appID, id, i, DefaultDrain.Grace); err != nil {
		return fmt.Errorf("could not stop %s: %w", id, err)
	}
	if err := m.Exec.RemoveReplica(ctx, appID, id, i); err != nil {
		return fmt.Errorf("could not remove %s: %w", id, err)
	}
	return nil
}

// Değişimde eski kopya korunur. Kurtarmada yarım aday kaldırılır.
func (m Parts) ensure(ctx context.Context, appID string, p store.AppPart, state store.PartState, replace bool) error {
	reps, err := m.Exec.ListParts(ctx, appID)
	if err != nil {
		return fmt.Errorf("could not list the parts: %w", err)
	}
	id := appdb.PartPrefix + p.Name
	found, running := false, false
	for _, r := range reps {
		if r.ReleaseID != id {
			continue
		}
		switch {
		case !replace && r.Index == state.Index:
			found, running = true, r.Running()
		case replace && r.Index != state.Index:
			if r.Running() {
				if _, err := m.Exec.StopReplica(ctx, appID, id, r.Index, DefaultDrain.Grace); err != nil {
					return fmt.Errorf("could not stop the previous %s: %w", id, err)
				}
			}
		default:
			if err := m.discard(ctx, appID, id, r.Index); err != nil {
				return err
			}
		}
	}
	if running {
		return nil
	}
	if !found {
		if err := m.Exec.CreateReplica(ctx, partOptions(appID, p, state)); err != nil {
			return fmt.Errorf("could not create %s: %w", id, err)
		}
	}
	err = m.Exec.StartReplica(ctx, appID, id, state.Index)
	if execclient.NetworkGone(err) {
		if err := m.discard(ctx, appID, id, state.Index); err != nil {
			return err
		}
		if err := m.Exec.CreateReplica(ctx, partOptions(appID, p, state)); err != nil {
			return fmt.Errorf("could not create %s: %w", id, err)
		}
		err = m.Exec.StartReplica(ctx, appID, id, state.Index)
	}
	if err != nil {
		return fmt.Errorf("could not start %s: %w", id, err)
	}
	return nil
}

func (m Parts) await(parent context.Context, app store.App, p store.AppPart, index uint32) error {
	ctx, cancel := context.WithTimeout(parent, startTimeout(app))
	defer cancel()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		reps, err := m.Exec.ListParts(ctx, app.ID)
		if err != nil {
			return fmt.Errorf("could not inspect part %s: %w", p.Name, err)
		}
		for _, r := range reps {
			if r.ReleaseID != appdb.PartPrefix+p.Name || r.Index != index {
				continue
			}
			if !r.Running() {
				return errors.New("part stopped before becoming ready")
			}
			if tcpReady(ctx, r, p.Port) {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return errors.New("part did not accept TCP connections")
		case <-tick.C:
		}
	}
}

func tcpReady(ctx context.Context, r execclient.Replica, port uint32) bool {
	if !r.Routable() || net.ParseIP(r.IPAddress) == nil {
		return false
	}
	d := net.Dialer{Timeout: time.Second}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(r.IPAddress, strconv.FormatUint(uint64(port), 10)))
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// Yanıt vermeyen çalışan veritabanı kurtarma yapıyor olabilir.
func (m Parts) CheckPart(ctx context.Context, app store.App, p store.AppPart) (bool, bool, error) {
	state, ok := app.PartStates[p.Name]
	if !ok {
		return false, false, errors.New("missing part state")
	}
	reps, err := m.Exec.ListParts(ctx, app.ID)
	if err != nil {
		return false, false, fmt.Errorf("could not inspect part %s: %w", p.Name, err)
	}
	var active execclient.Replica
	for _, r := range reps {
		if r.ReleaseID != appdb.PartPrefix+p.Name {
			continue
		}
		if r.Index != state.Index {
			return false, true, nil
		}
		active = r
	}
	return tcpReady(ctx, active, p.Port), !active.Running(), nil
}

func (m Parts) Resume(ctx context.Context, app store.App, p store.AppPart) error {
	if err := m.StartPart(ctx, app, p); err != nil {
		return err
	}
	return m.await(ctx, app, p, app.PartStates[p.Name].Index)
}

func (m Parts) StartPart(ctx context.Context, app store.App, p store.AppPart) error {
	state, ok := app.PartStates[p.Name]
	if !ok {
		return errors.New("missing part state")
	}
	if _, err := m.Exec.EnsureNetwork(ctx, app.ID); err != nil {
		return err
	}
	return m.ensure(ctx, app.ID, p, state, false)
}
