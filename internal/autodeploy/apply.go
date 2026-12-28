package autodeploy

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/store"
)

func (l *Loop) apply(ctx context.Context, old store.AutoDeploy, sha string, resolveErr error) error {
	stop := l.heartbeat(ctx)
	defer stop()
	unlock, err := l.Acquire(ctx, old.AppID)
	if err != nil {
		return err
	}
	defer unlock()
	a, err := l.DB.AutoDeploy(ctx, old.AppID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !a.Enabled || a.Paused() || a.Instance != old.Instance || a.Generation != old.Generation || a.Branch != old.Branch {
		return nil
	}
	if resolveErr != nil {
		detail := "Cannot read the branch. Check the GitHub connection and branch."
		if status.Code(resolveErr) == codes.ResourceExhausted {
			detail = "GitHub rate limit reached."
		}
		return errors.Join(resolveErr, l.DB.AutoCheckFailed(ctx, a.AppID, detail))
	}
	attempt := a.SeenSHA != "" && a.SeenSHA != sha
	if attempt {
		exists, err := l.DB.HasReleaseForCommit(ctx, a.AppID, sha)
		if err != nil {
			return err
		}
		attempt = !exists
	}
	if err := l.DB.ObserveTip(ctx, a.AppID, sha, attempt); err != nil || !attempt {
		return err
	}
	outcome, err := l.Deploy(ctx, a.AppID, sha)
	if ctx.Err() != nil && outcome != Success && outcome != DrainFailed && outcome != ProxyPending {
		outcome = Interrupted
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err != nil {
		slog.Warn("automatic deploy ended with an error", "app", a.AppID, "outcome", outcome)
	}
	return l.finish(finish, a.AppID, outcome)
}
