// Package autodeploy, GitHub dallarını tek sırada yoklar.
package autodeploy

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/github"
	"github.com/erkanrzgc/kadran/internal/store"
)

const Interval = time.Minute

type Resolver interface {
	ResolveBranch(context.Context, string, string, string) (string, error)
}

type Alarms interface {
	Raise(context.Context, store.Alarm)
}

type Loop struct {
	DB      *store.Store
	Git     Resolver
	Alarms  Alarms
	Acquire func(context.Context, string) (func(), error)
	Deploy  func(context.Context, string, string) (Outcome, error)

	// Bir sunucunun otomatik dağıtımları aynı sırayı kullanır.
	Serial   *sync.Mutex
	retry    map[string]backoff
	cooldown time.Time
	beat     func()
}

type backoff struct {
	instance, generation int64
	delay                time.Duration
	until                time.Time
}

func (l *Loop) Run(ctx context.Context, beat func()) {
	if beat == nil {
		beat = func() {}
	}
	l.beat = beat
	for ctx.Err() == nil {
		wait := 48*time.Second + rand.N(24*time.Second) //nolint:gosec // Yalnızca yoklama aralığı.
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
			l.Pass(ctx)
			beat()
		}
	}
}

func (l *Loop) Pass(ctx context.Context) {
	l.Serial.Lock()
	defer l.Serial.Unlock()
	if l.Git == nil || time.Now().Before(l.cooldown) {
		return
	}
	rows, err := l.DB.AutoDeploys(ctx)
	if err != nil {
		slog.Error("cannot list auto-deploys", "error", err)
		return
	}
	next := make(map[string]backoff)
	for _, a := range rows {
		if ctx.Err() != nil {
			return
		}
		if !a.Enabled || a.Paused() || a.Host != "github.com" {
			continue
		}
		b := l.retry[a.AppID]
		if b.instance != a.Instance || b.generation != a.Generation {
			b = backoff{instance: a.Instance, generation: a.Generation}
		}
		if time.Now().Before(b.until) || time.Now().Before(l.cooldown) {
			next[a.AppID] = b
			continue
		}
		if l.beat != nil {
			l.beat()
		}
		sha, resolveErr := l.Git.ResolveBranch(ctx, a.Owner, a.Repo, "heads/"+a.Branch)
		if resolveErr == nil && !github.ValidSHA(sha) {
			resolveErr = errors.New("invalid GitHub commit")
		}
		if status.Code(resolveErr) == codes.ResourceExhausted {
			l.cooldown = time.Now().Add(retryDelay(resolveErr))
		}
		if err := l.apply(ctx, a, sha, resolveErr); err != nil && ctx.Err() == nil {
			b.delay = min(30*Interval, max(2*Interval, 2*b.delay))
			b.until = time.Now().Add(b.delay)
			next[a.AppID] = b
			slog.Warn("auto-deploy check failed", "app", a.AppID, "retry_in", b.delay, "error", err)
		}
	}
	l.retry = next
}

func retryDelay(err error) time.Duration {
	for _, d := range status.Convert(err).Details() {
		if info, ok := d.(*errdetails.RetryInfo); ok && info.GetRetryDelay().AsDuration() > 0 {
			return min(info.GetRetryDelay().AsDuration(), time.Hour)
		}
	}
	return 5 * time.Minute
}

// Sıra beklerken veya uzun derlemede gözetmene yaşam işareti ver.
func (l *Loop) heartbeat(ctx context.Context) func() {
	if l.beat == nil {
		return func() {}
	}
	stop := make(chan struct{})
	go func() {
		tick := time.NewTicker(Interval)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				l.beat()
			case <-stop:
				return
			case <-ctx.Done():
				return
			}
		}
	}()
	return func() { close(stop) }
}
