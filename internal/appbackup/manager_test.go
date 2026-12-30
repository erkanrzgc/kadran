package appbackup

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/deploy"
	"github.com/erkanrzgc/kadran/internal/execclient"
	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/vault/vaulttest"
)

type backupHost struct {
	Executor
	log              string
	open             func(string) string
	stopped, started int
	partStops        int
	partStarts       int
	running          bool
	firstStopErr     error
	alarm            store.Alarm
}

func (h *backupHost) Raise(_ context.Context, a store.Alarm) { h.alarm = a }

func (h *backupHost) Clear(_ context.Context, id string) {
	if h.alarm.ID == id {
		h.alarm = store.Alarm{}
	}
}

func (h *backupHost) Resume(ctx context.Context, _ store.App, _ store.Release) error {
	h.started++
	h.running = true
	return ctx.Err()
}

func (h *backupHost) ListReplicas(context.Context, string) ([]execclient.Replica, error) {
	return []execclient.Replica{{ReleaseID: "r1"}}, nil
}

func (h *backupHost) StopRelease(_ context.Context, _, id string, _ time.Duration) (uint32, error) {
	switch id {
	case "r1":
		h.stopped++
		h.running = false
	case "part-mysql":
		h.partStops++
		if h.partStops == 1 && h.firstStopErr != nil {
			return 0, h.firstStopErr
		}
	}
	return 1, nil
}

func (h *backupHost) RemoveRelease(context.Context, string, string) (uint32, error) { return 1, nil }

func (h *backupHost) StartReplica(_ context.Context, _, id string, _ uint32) error {
	if id == "part-mysql" {
		h.partStarts++
	}
	return nil
}

func (h *backupHost) EnsureNetwork(context.Context, string) (string, error) { return "blog", nil }

func (h *backupHost) ListParts(context.Context, string) ([]execclient.Replica, error) {
	// Başlatılsa da hazır olmadan duran servis.
	return []execclient.Replica{{ReleaseID: "part-mysql"}}, nil
}

func (h *backupHost) ImageBuild(_ context.Context, r *v1.ImageBuildRequest, _ execclient.BuildSink) (string, error) {
	if r.Release.ReleaseId != "part-kadran-backup" || r.BuildArgs["BASE"] != "kadran/blog:"+strings.Repeat("a", 40) || r.Source.CommitSha != strings.Repeat("b", 40) {
		return "", errors.New("wrong build")
	}
	return "image", nil
}

func (h *backupHost) CreateReplica(_ context.Context, o execclient.CreateReplicaOptions) error {
	token := h.open(o.Env["KADRAN_TOKEN"])
	mode := h.open(o.Env["KADRAN_MODE"])
	if len(o.Volumes) != 2 || !o.Volumes[1].ReadOnly || o.Volumes[0].ReadOnly != (mode == "measure") {
		return errors.New("wrong mounts")
	}
	h.log = token + " 1 999999999\n"
	if mode == "save" {
		h.log = token + " error: no space left on device\n"
	}
	return nil
}

func (h *backupHost) ContainerLogs(_ context.Context, _ execclient.LogOptions, sink execclient.LogSink) error {
	return sink([]byte(h.log), false)
}

func TestSleepingBackupLeavesAppAndPartsStopped(t *testing.T) {
	for _, tc := range []struct {
		stop, save error
		stops      int
	}{
		{nil, nil, 1},
		{nil, errors.New("disk full"), 1},
		{context.Canceled, nil, 2},
	} {
		h := &backupHost{firstStopErr: tc.stop}
		op := operation{Manager: &Manager{Exec: h, Rollout: h}, app: store.App{
			ID: "blog", AsleepSince: 99, Parts: []store.AppPart{{Name: "mysql"}},
		}}
		err := offline(t.Context(), false, func(ctx context.Context, mode string) error {
			if mode == "save" {
				if tc.stop != nil {
					t.Fatal("durdurma başarısızken yedek başladı")
				}
				return tc.save
			}
			return op.step(ctx, mode)
		})
		want := tc.save
		if tc.stop != nil {
			want = tc.stop
		}
		if !errors.Is(err, want) || h.started != 0 || h.stopped != tc.stops || h.partStops != tc.stops {
			t.Errorf("hata %v, başlatma %d, durdurma %d/%d", err, h.started, h.stopped, h.partStops)
		}
	}
}

func TestSleepingRestoreReturnsToSleep(t *testing.T) {
	for _, scenario := range []string{"success", "save", "part"} {
		t.Run(scenario, func(t *testing.T) {
			h := &backupHost{}
			op := operation{Manager: &Manager{Exec: h, Rollout: h},
				app: store.App{ID: "blog", AsleepSince: 99}, chosen: store.AppBackup{Name: "backup"}}
			if scenario == "part" {
				op.app.Parts = []store.AppPart{{Name: "mysql"}}
				op.app.PartStates = map[string]store.PartState{"mysql": {}}
			}
			undone := false
			full := errors.New("disk full")
			err := offline(t.Context(), true, func(ctx context.Context, mode string) error {
				switch mode {
				case "save":
					if scenario == "save" {
						return full
					}
					return nil
				case "undo":
					undone = true
				}
				return op.step(ctx, mode)
			})
			if h.running || op.app.AsleepSince != 99 {
				t.Errorf("çalışıyor %t, uyku %d", h.running, op.app.AsleepSince)
			}
			switch scenario {
			case "success":
				if err != nil || undone || h.started != 1 || h.stopped != 2 {
					t.Fatal(err, undone, h.started, h.stopped)
				}
			case "save":
				if !errors.Is(err, full) || undone || h.started != 0 {
					t.Fatal(err, undone, h.started)
				}
			case "part":
				if err == nil || !strings.Contains(err.Error(), "before becoming ready") || !undone || h.partStarts != 1 || h.partStops != 2 {
					t.Fatal(err, undone, h.partStarts, h.partStops)
				}
			}
		})
	}
}

func TestBackupManagerRestartsAndAlarms(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := store.App{ID: "blog", GitHost: "github.com", GitOwner: "test", GitRepo: "test", GitBranch: "main", ContainerPort: 80, Replicas: 1,
		DailyBackup: true, HealthPath: "/", MemoryBytes: 256 << 20, CPUMillis: 500, BlkioWeight: 500, Volumes: []store.VolumeMount{{Name: "data", MountPath: "/data"}}}
	if _, err = db.CreateApp(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, err = db.StartRelease(ctx, a.ID, strings.Repeat("a", 40)); err != nil {
		t.Fatal(err)
	}
	if err = db.FinishRelease(ctx, a.ID, "r1", "image"); err != nil {
		t.Fatal(err)
	}
	if err = db.SetActiveRelease(ctx, a.ID, "r1"); err != nil {
		t.Fatal(err)
	}
	id := vaulttest.NewIdentity(t)
	h := &backupHost{open: func(s string) string { _, _, v := vaulttest.Open(t, id, s); return v }}
	m := Manager{Store: db, Exec: h, Sealer: vaulttest.Sealer(t, id), SourceCommit: strings.Repeat("b", 40), Coordinator: deploy.NewCoordinator(), Alarms: h, Rollout: h}
	attempts := map[string]time.Time{a.ID: time.Now().Add(-time.Minute)}
	if err = m.visit(ctx, a.ID, attempts); err != nil || h.alarm.ID != "app_backup:blog" || h.alarm.Target != a.ID {
		t.Fatal(err, h.alarm)
	}
	if _, err = m.Run(ctx, a.ID, "", nil); err == nil || !strings.Contains(err.Error(), "no space left") || h.started != 1 || h.stopped != 1 {
		t.Fatal(err, h.started, h.stopped)
	}
	list, err := db.ListAppBackups(ctx, a.ID)
	if err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
	if _, err = db.SaveAppBackup(ctx, a.ID, store.AppBackup{Name: store.DatabaseBackupName(time.Now()), Kind: "manual"}, ""); err != nil {
		t.Fatal(err)
	}
	if err = m.visit(ctx, a.ID, attempts); err != nil || h.alarm.ID != "" {
		t.Fatal(err, h.alarm)
	}
	if err := db.SetAsleep(ctx, a.ID, 99); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Run(ctx, a.ID, "", nil); err == nil || !strings.Contains(err.Error(), "no space left") {
		t.Fatal(err)
	}
	dep, err := db.ActiveDeployment(ctx, a.ID)
	if err != nil || dep.AsleepSince != 99 || h.started != 1 || h.stopped != 2 {
		t.Fatal(err, dep.AsleepSince, h.started, h.stopped)
	}
}
