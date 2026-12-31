package autodeploy

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/githost"
	"github.com/erkanrzgc/kadran/internal/github"
	"github.com/erkanrzgc/kadran/internal/store"
)

const (
	lockWait          = 5 * time.Second
	maxDeploy         = 45 * time.Minute
	repositoryChanged = "This name now points to another repository. Turn auto-deploy off and on again to trust it."
)

var errRepositoryChanged = errors.New("the repository behind this name changed")

func (l *Loop) apply(ctx context.Context, id string, b *backoff) error {
	wait, cancel := context.WithTimeout(ctx, lockWait)
	unlock, err := l.Acquire(wait, id)
	expired := wait.Err() == context.DeadlineExceeded
	cancel()
	if err != nil {
		if expired && ctx.Err() == nil {
			return nil
		}
		return err
	}
	defer unlock()
	stop := l.heartbeat(ctx)
	defer stop()
	a, err := l.DB.AutoDeploy(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !a.Enabled || a.Paused() || !githost.Supported(a.Host) {
		return nil
	}
	b.bind(a)
	sha, err := l.Git.ResolveBranch(ctx, repoOf(a), "heads/"+a.Branch)
	if err == nil && !github.ValidSHA(sha) {
		err = errors.New("invalid commit")
	}
	if err != nil {
		return l.checkFailed(ctx, a, err, "Cannot read the branch. Check the "+githost.Label(a.Host)+" connection and branch.")
	}
	attempt := a.SeenSHA != "" && a.SeenSHA != sha
	if attempt {
		exists, err := l.DB.HasReleaseForCommit(ctx, id, sha)
		if err != nil {
			return err
		}
		attempt = !exists
	}
	if attempt {
		if err := l.checkRepository(ctx, a); err != nil {
			return err
		}
	}
	if err := l.DB.ObserveTip(ctx, id, sha, attempt); err != nil || !attempt {
		return err
	}
	return l.deploy(ctx, id, sha)
}

func repoOf(a store.AutoDeploy) githost.Repo {
	return githost.Repo{Host: a.Host, Owner: a.Owner, Name: a.Repo}
}

func (l *Loop) checkFailed(ctx context.Context, a store.AutoDeploy, err error, detail string) error {
	if status.Code(err) == codes.ResourceExhausted {
		detail = githost.Label(a.Host) + " rate limit reached."
	}
	return errors.Join(err, l.DB.AutoCheckFailed(ctx, a.AppID, detail))
}

func (l *Loop) checkRepository(ctx context.Context, a store.AutoDeploy) error {
	repoID, err := l.Git.RepositoryID(ctx, repoOf(a))
	if err != nil {
		return l.checkFailed(ctx, a, err, "Cannot read the repository. Check the "+githost.Label(a.Host)+" connection and repository.")
	}
	if a.RepoID <= 0 || repoID != a.RepoID {
		l.raise(ctx, a.AppID, repositoryChanged)
		return l.checkFailed(ctx, a, errRepositoryChanged, repositoryChanged)
	}
	return nil
}

func (l *Loop) deploy(ctx context.Context, id, sha string) error {
	run, stop := context.WithTimeout(ctx, maxDeploy)
	outcome, err := l.Deploy(run, id, sha)
	expired := run.Err() == context.DeadlineExceeded
	stop()
	if outcome != Success && outcome != DrainFailed && outcome != ProxyPending && outcome != PostDeployFailed {
		if ctx.Err() != nil {
			outcome = Interrupted
		} else if expired {
			outcome = TimedOut
		}
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err != nil {
		slog.Warn("automatic deploy ended with an error", "app", id, "outcome", outcome)
	}
	return l.finish(finish, id, outcome)
}
