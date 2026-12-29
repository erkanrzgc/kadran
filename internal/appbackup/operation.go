// Package appbackup, uygulama ve yan servis disklerinin tutarlı yedeğini alır.
package appbackup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/erkanrzgc/kadran/internal/alarm"
	"github.com/erkanrzgc/kadran/internal/dbsetup"
	"github.com/erkanrzgc/kadran/internal/deploy"
	"github.com/erkanrzgc/kadran/internal/execclient"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/vault"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Executor interface {
	dbsetup.Executor
	deploy.PartExecutor
	ListReplicas(context.Context, string) ([]execclient.Replica, error)
}

type Manager struct {
	Store        *store.Store
	Exec         Executor
	Sealer       *vault.Sealer
	SourceCommit string
	Coordinator  *deploy.Coordinator
	Rollout      interface {
		Resume(context.Context, store.App, store.Release) error
	}
	Postgres, Redis Database
	Alarms          dbsetup.Alarms
}

type Progress func(string) error

type operation struct {
	*Manager
	app           store.App
	live          store.Release
	disks         []owner
	stage         string
	built         map[string]bool
	stopped       bool
	saved, chosen store.AppBackup
	removed       []string
	progress      Progress
	services      []service
}

func (m *Manager) Run(ctx context.Context, id, restore string, p Progress) (store.AppBackup, error) {
	unlock, err := m.Coordinator.Acquire(ctx, id)
	if err != nil {
		return store.AppBackup{}, err
	}
	defer unlock()
	kind := "manual"
	if restore != "" {
		kind = "before-restore"
	}
	return m.run(ctx, id, kind, restore, p)
}

func (m *Manager) run(ctx context.Context, id, kind, name string, p Progress) (store.AppBackup, error) {
	op := &operation{Manager: m, progress: p, stage: "restore-" + randomID()}
	var empty store.AppBackup
	if err := op.plan(ctx, id, kind, name); err != nil {
		return empty, err
	}
	if err := op.space(ctx); err != nil {
		return empty, err
	}
	if err := offline(ctx, name != "", op.step); err != nil {
		return empty, err
	}
	if m.Alarms != nil {
		// İş bitti: istemci tam bu anda ayrılsa da eski alarm açık kalmasın.
		m.Alarms.Clear(context.WithoutCancel(ctx), alarm.KindAppBackup+":"+id)
	}
	if name != "" {
		return op.chosen, nil
	}
	return op.saved, nil
}

func (op *operation) plan(ctx context.Context, id, kind, name string) error {
	var err error
	op.app, err = op.Store.GetApp(ctx, id)
	if err != nil {
		return err
	}
	dep, err := op.Store.ActiveDeployment(ctx, id)
	if err != nil {
		return err
	}
	op.live, err = op.Store.GetRelease(ctx, id, dep.ReleaseID)
	if err != nil {
		return err
	}
	op.disks, err = owners(op.app, op.live.CommitSHA)
	if err != nil {
		return status.Error(codes.FailedPrecondition, err.Error())
	}
	op.saved = store.AppBackup{Kind: kind, Commit: op.live.CommitSHA, Digests: map[string]string{}}
	for _, o := range op.disks {
		op.saved.Volumes = append(op.saved.Volumes, o.volumes...)
	}
	if name != "" {
		if err := op.choose(ctx, name); err != nil {
			return err
		}
	}
	return op.findDatabases(ctx)
}

func (op *operation) choose(ctx context.Context, name string) error {
	list, err := op.Store.ListAppBackups(ctx, op.app.ID)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(b store.AppBackup) bool { return b.Name == name })
	if i < 0 {
		return status.Error(codes.NotFound, "app backup not found")
	}
	op.chosen = list[i]
	if !slices.Equal(op.saved.Volumes, op.chosen.Volumes) {
		return status.Error(codes.FailedPrecondition, "the app volumes have changed")
	}
	for _, o := range op.disks {
		if !digest.MatchString(op.chosen.Digests[o.backup]) {
			return errors.New("missing archive checksum")
		}
	}
	return nil
}

func enough(used, free uint64) bool { return free >= used && free-used >= 512<<20 }

func (op *operation) space(ctx context.Context) error {
	if op.progress != nil {
		if err := op.progress("Checking free space before stopping the app"); err != nil {
			return err
		}
	}
	var total uint64
	free := ^uint64(0)
	for _, o := range op.disks {
		r, err := op.job(ctx, o, "measure")
		if err != nil {
			return err
		}
		available, err := strconv.ParseUint(r.value, 10, 64)
		if err != nil {
			return fmt.Errorf("invalid free space: %w", err)
		}
		if ^uint64(0)-total < r.size {
			return errors.New("invalid disk usage")
		}
		free = min(free, available)
		total += r.size
	}
	// Geri yükleme hem yeni yedeği hem açılan dosyaları sığdırmalı.
	if op.chosen.Name != "" {
		if total > ^uint64(0)/2 {
			return errors.New("invalid disk usage")
		}
		total *= 2
	}
	if !enough(total, free) {
		return status.Error(codes.ResourceExhausted, "not enough disk space for the backup and 512 MiB reserve")
	}
	return nil
}

// Durdurma kısmen başarılı olabilir. Her çıkışta onarım adımı çalışır;
// kesilmiş istemci bağlantısı onarımı iptal edemez.
func offline(ctx context.Context, restore bool, step func(context.Context, string) error) (err error) {
	swapped, loaded := false, false
	defer func() {
		repair := context.WithoutCancel(ctx)
		if swapped && err == nil {
			err = step(repair, "verify")
			if err == nil {
				returnCleanup(repair, step)
				return
			}
			if stop := step(repair, "stop"); stop != nil {
				err = errors.Join(err, stop, step(repair, "start"))
				return
			}
		}
		if swapped {
			if undo := step(repair, "undo"); undo != nil {
				err = errors.Join(err, fmt.Errorf("rollback failed: %w", undo), step(repair, "start"))
				return
			}
		}
		if loaded {
			returnCleanup(repair, step)
		}
		err = errors.Join(err, step(repair, "start"))
	}()
	if err = step(ctx, "stop"); err != nil {
		return err
	}
	if err = step(ctx, "save"); err != nil || !restore {
		return err
	}
	loaded = true
	if err = step(ctx, "load"); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	swapped = true
	return step(context.WithoutCancel(ctx), "swap")
}

func returnCleanup(ctx context.Context, step func(context.Context, string) error) {
	if err := step(ctx, "clean"); err != nil {
		slog.Warn("could not remove restore directories", "error", err)
	}
}

func (op *operation) step(ctx context.Context, mode string) error {
	if op.progress != nil && (mode == "save" || mode == "load") {
		if err := op.progress("App backup: " + mode); err != nil {
			return err
		}
	}
	switch mode {
	case "stop":
		return op.stop(ctx)
	case "start", "verify":
		return op.start(ctx, mode == "verify")
	case "save":
		return op.save(ctx)
	case "swap":
		if err := op.each(ctx, mode); err != nil {
			return err
		}
		return op.switchDatabases(ctx, false)
	case "undo":
		return errors.Join(op.switchDatabases(ctx, true), op.each(ctx, mode))
	default:
		return op.each(ctx, mode)
	}
}

func (op *operation) each(ctx context.Context, mode string) error {
	var errs []error
	for _, o := range op.disks {
		r, err := op.job(ctx, o, mode)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s %s: %w", mode, o.backup, err))
			if mode != "undo" && mode != "clean" && mode != "prune" {
				break
			}
		} else if mode == "save" {
			op.saved.SizeBytes += r.size
			op.saved.Digests[o.backup] = r.value
		}
	}
	return errors.Join(errs...)
}

// Aynı uygulamanın kilidi, ad seçiminden kayda kadar tutulur.
func freeBackupName(at time.Time, list []store.AppBackup) string {
	for slices.ContainsFunc(list, func(b store.AppBackup) bool { return b.Name == store.DatabaseBackupName(at) }) {
		at = at.Add(time.Second)
	}
	return store.DatabaseBackupName(at)
}

func (op *operation) save(ctx context.Context) error {
	list, err := op.Store.ListAppBackups(ctx, op.app.ID)
	if err != nil {
		return err
	}
	op.saved.Name = freeBackupName(time.Now(), list)
	if err := op.saveDatabases(ctx); err != nil {
		return err
	}
	if err := op.each(ctx, "save"); err != nil {
		op.removeIncomplete(ctx)
		return err
	}
	// Son işin kanıtından sonra istemci ayrılsa da arşivler kayda geçsin.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	op.removed, err = op.Store.SaveAppBackup(finish, op.app.ID, op.saved, op.chosen.Name)
	if err != nil {
		return err
	}
	if len(op.removed) > 0 {
		if err := op.each(ctx, "prune"); err != nil {
			op.warn("remove expired backups", err)
		}
	}
	return nil
}

// Sonraki parça yedeklenemediyse yalnız bu çağrının yazdığını kanıtladığı
// arşivleri sil. Aynı adlı eski bir dosyaya dokunma.
func (op *operation) removeIncomplete(ctx context.Context) {
	clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	op.removed = []string{op.saved.Name}
	for _, o := range op.disks {
		if op.saved.Digests[o.backup] == "" {
			continue
		}
		if _, err := op.job(clean, o, "prune"); err != nil {
			op.warn("remove incomplete app backup", err)
		}
	}
}

func (op *operation) warn(msg string, err error) {
	slog.Warn(msg, "app", op.app.ID, "error", err)
}
