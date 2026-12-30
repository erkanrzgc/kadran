package appbackup

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/dbsetup"
	"github.com/erkanrzgc/kadran/internal/deploy"
	"github.com/erkanrzgc/kadran/internal/store"
)

func (op *operation) stop(ctx context.Context) error {
	id := op.app.ID
	reps, err := op.Exec.ListReplicas(ctx, id)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, r := range reps {
		if !seen[r.ReleaseID] {
			if _, err := op.Exec.StopRelease(ctx, id, r.ReleaseID, 50*time.Second); err != nil {
				return err
			}
			seen[r.ReleaseID] = true
		}
	}
	for i := len(op.app.Parts) - 1; i >= 0; i-- {
		if _, err := op.Exec.StopRelease(ctx, id, appdb.PartPrefix+op.app.Parts[i].Name, 50*time.Second); err != nil {
			return err
		}
	}
	op.stopped = true
	return nil
}

func (op *operation) start(ctx context.Context, verify bool) error {
	// Uyuyan uygulama yalnız yeni verinin sağlık denetimi için açılır.
	// Yedekleme veya geri alma sonrasında yarım kalan durdurmayı tamamla.
	if op.app.AsleepSince != 0 && !verify {
		if !op.stopped {
			return op.stop(ctx)
		}
		return nil
	}
	op.stopped = false
	parts := deploy.Parts{Exec: op.Exec, Store: op.Store}
	var errs []error
	for _, p := range op.app.Parts {
		if err := parts.Resume(ctx, op.app, p); err != nil {
			errs = append(errs, fmt.Errorf("restart %s: %w", p.Name, err))
		}
	}
	if err := op.Rollout.Resume(ctx, op.app, op.live); err != nil {
		errs = append(errs, fmt.Errorf("restart app: %w", err))
	}
	// Hata varsa offline geri almadan önce zaten durdurur.
	if op.app.AsleepSince != 0 && len(errs) == 0 {
		return op.stop(ctx)
	}
	return errors.Join(errs...)
}

type Database interface {
	Backup(context.Context, string) (store.DatabaseBackup, error)
	Restore(context.Context, string, string, dbsetup.Progress) (dbsetup.Restored, error)
}

type service struct {
	db      Database
	records *store.Databases
	chosen  string
	saved   *string
	changed bool
}

func (op *operation) findDatabases(ctx context.Context) error {
	for _, s := range []service{
		{db: op.Postgres, records: op.Store.Postgres(), saved: &op.saved.Database, chosen: op.chosen.Database},
		{db: op.Redis, records: op.Store.Redis(), saved: &op.saved.Redis, chosen: op.chosen.Redis},
	} {
		db, err := s.records.GetDatabase(ctx, op.app.ID)
		if errors.Is(err, store.ErrNoDatabase) && s.chosen == "" {
			continue
		}
		if err != nil {
			return err
		}
		if db.Status != store.DatabaseReady || s.db == nil {
			return errors.New("app database is not ready")
		}
		if op.chosen.Name != "" && s.chosen == "" {
			return errors.New("app databases have changed since the backup")
		}
		if s.chosen != "" {
			list, err := s.records.ListDatabaseBackups(ctx, op.app.ID)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(list, func(b store.DatabaseBackup) bool { return b.Name == s.chosen }) {
				return fmt.Errorf("required database backup %s is missing", s.chosen)
			}
		}
		op.services = append(op.services, s)
	}
	return nil
}

func (op *operation) saveDatabases(ctx context.Context) error {
	for _, s := range op.services {
		b, err := s.db.Backup(ctx, op.app.ID)
		if err != nil {
			return err
		}
		*s.saved = b.Name
	}
	return nil
}

func (op *operation) switchDatabases(ctx context.Context, undo bool) error {
	var errs []error
	for i := range op.services {
		s := &op.services[i]
		name := s.chosen
		if undo {
			if !s.changed {
				continue
			}
			name = *s.saved
		}
		if _, err := s.db.Restore(ctx, op.app.ID, name, dbsetup.Progress{}); err != nil {
			if !undo {
				return err
			}
			errs = append(errs, err)
		} else {
			s.changed = true
		}
	}
	return errors.Join(errs...)
}
