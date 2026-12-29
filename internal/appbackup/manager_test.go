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
	return ctx.Err()
}

func (h *backupHost) ListReplicas(context.Context, string) ([]execclient.Replica, error) {
	return []execclient.Replica{{ReleaseID: "r1"}}, nil
}

func (h *backupHost) StopRelease(_ context.Context, _, id string, _ time.Duration) (uint32, error) {
	if id == "r1" {
		h.stopped++
	}
	return 1, nil
}

func (h *backupHost) RemoveRelease(context.Context, string, string) (uint32, error) { return 1, nil }

func (h *backupHost) StartReplica(context.Context, string, string, uint32) error { return nil }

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
}
