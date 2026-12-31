package preview

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/autodeploy"
	"github.com/erkanrzgc/kadran/internal/githost"
	"github.com/erkanrzgc/kadran/internal/github"
	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

type Git interface {
	ListBranches(context.Context, githost.Repo) (*pb.ListBranchesResponse, error)
	RepositoryID(context.Context, githost.Repo) (int64, error)
}

// SlotWait, dağıtımı süren bir yer için beklenen süre; sonrası bir sonraki tura kalır.
const SlotWait = 5 * time.Second

// sleepMinutes: önizleme bu kadar süre istek gelmezse uyur (K-204).
const sleepMinutes = 30

type Loop struct {
	DB      *store.Store
	Auto    *autodeploy.Loop
	Git     Git
	Acquire func(context.Context, string) (func(), error)
	Remove  func(context.Context, store.App) error
	Deploy  func(context.Context, string, string) error
	retry   map[string]backoff
}

type backoff struct {
	version time.Time
	delay   time.Duration
	until   time.Time
}

func (l *Loop) Run(ctx context.Context, beat func()) {
	ticker := time.NewTicker(autodeploy.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			done := make(chan struct{})
			go func() { defer close(done); l.Pass(ctx) }()
			running := true
			for running {
				select {
				case <-ticker.C:
					beat()
				case <-done:
					running = false
				}
			}
			beat()
		}
	}
}

func (l *Loop) Pass(ctx context.Context) {
	rows, err := l.DB.ListApps(ctx)
	if err != nil {
		slog.Error("cannot list preview apps", "error", err)
		return
	}
	hasSlots := map[string]bool{}
	for _, app := range rows {
		if app.PreviewOf != "" {
			hasSlots[app.PreviewOf] = true
		}
	}
	next := map[string]backoff{}
	pages := map[repoKey]page{}
	for _, a := range rows {
		if ctx.Err() != nil {
			return
		}
		if a.PreviewOf != "" || (a.Previews.Branches == "" && !hasSlots[a.ID]) {
			continue
		}
		b := l.retry[a.ID]
		if !b.version.Equal(a.UpdatedAt) {
			b = backoff{version: a.UpdatedAt}
		}
		if time.Now().Before(b.until) {
			next[a.ID] = b
			continue
		}
		if err := l.check(ctx, a, pages); err != nil {
			b.delay = autodeploy.NextDelay(b.delay)
			b.until = time.Now().Add(b.delay)
			next[a.ID] = b
			slog.Warn("preview check failed", "app", a.ID, "retry_in", b.delay, "error", err)
		}
	}
	l.retry = next
}

// repoKey, bir turda bir kez okunan depo. Kimlikler sitelere özeldir, iki
// sitede aynı sayı çıkabilir.
type repoKey struct {
	host string
	id   int64
}

type page struct {
	branches []*pb.GitBranch
	err      error
}

func (l *Loop) check(ctx context.Context, a store.App, pages map[repoKey]page) error {
	if a.Previews.Branches == "" {
		// Yarıda kalan kapatmayı bağlantı olmasa da tamamla.
		for i := range a.Previews.Env {
			if err := l.apply(ctx, a, i, Target{}); err != nil {
				return err
			}
		}
		return nil
	}
	// Siteden önce: eski ayarla çalışan önizleme, dallar okunamasa da kalkar.
	slots, err := l.keep(ctx, a)
	if err != nil {
		return err
	}
	if l.Git == nil || !githost.Supported(a.GitHost) {
		return nil
	}
	key := repoKey{a.GitHost, a.Previews.RepoID}
	p, ok := pages[key]
	if !ok {
		p.err = l.Auto.PollPreview(a.GitHost, func() error {
			var err error
			p.branches, err = l.read(ctx, a)
			return err
		})
		pages[key] = p
	}
	if p.err != nil || len(p.branches) == 0 {
		return p.err
	}
	plan := Plan(a, p.branches, slots)
	// Bir adres başka yere geçmeden önce eski rotasını kaldır.
	for i, s := range slots {
		if s.ID != "" && s.PreviewBranch != plan[i].Name {
			if err := l.apply(ctx, a, i, Target{}); err != nil {
				return err
			}
		}
	}
	var result error
	for i, t := range plan {
		if t.Name != "" {
			result = errors.Join(result, l.apply(ctx, a, i, t))
		}
	}
	return result
}

// keep, bugünkü ayara uymayan önizlemeleri siler ve kalan yerleri döner.
func (l *Loop) keep(ctx context.Context, a store.App) (slots [3]store.App, result error) {
	for i := range slots {
		slot, err := l.slot(ctx, a.ID, i)
		if err != nil {
			result = errors.Join(result, err)
			continue
		}
		if slot.ID == "" || Keeps(a, slot, i) {
			slots[i] = slot
			continue
		}
		result = errors.Join(result, l.apply(ctx, a, i, Target{}))
	}
	return slots, result
}

func (l *Loop) read(ctx context.Context, a store.App) ([]*pb.GitBranch, error) {
	repo := githost.Repo{Host: a.GitHost, Owner: a.GitOwner, Name: a.GitRepo}
	p, err := l.Git.ListBranches(ctx, repo)
	if err != nil {
		return nil, fmt.Errorf("cannot list branches: %w", err)
	}
	if p.GetTruncated() || len(p.GetBranches()) == 0 || len(p.Branches) > 100 {
		return nil, nil
	}
	seen := map[string]bool{}
	for _, b := range p.Branches {
		if !github.ValidBranch(b.GetName()) || len(b.Name) > 255 || seen[b.Name] || !github.ValidSHA(b.CommitSha) {
			return nil, errors.New("invalid branch list")
		}
		seen[b.Name] = true
	}
	id, err := l.Git.RepositoryID(ctx, repo)
	if err != nil {
		return nil, fmt.Errorf("cannot confirm preview repository: %w", err)
	}
	if id <= 0 || id != a.Previews.RepoID {
		return nil, errors.New("preview repository changed")
	}
	return p.Branches, nil
}

func (l *Loop) slot(ctx context.Context, parent string, i int) (store.App, error) {
	id := store.PreviewID(parent, i)
	app, err := l.DB.GetApp(ctx, id)
	if errors.Is(err, store.ErrAppNotFound) {
		return store.App{}, nil
	}
	if err == nil && app.PreviewOf != parent {
		return store.App{}, fmt.Errorf("preview slot %s already in use", id)
	}
	return app, err
}

// Yalnız yerin kilidini tut. Kilidi beklerken değişen ayarla iş başlatma.
func (l *Loop) apply(ctx context.Context, a store.App, i int, t Target) error {
	id := store.PreviewID(a.ID, i)
	wait, cancel := context.WithTimeout(ctx, SlotWait)
	unlock, err := l.Acquire(wait, id)
	cancel()
	if err != nil {
		return err
	}
	defer unlock()
	current, err := l.DB.GetApp(ctx, a.ID)
	if err != nil || !current.UpdatedAt.Equal(a.UpdatedAt) || !current.CreatedAt.Equal(a.CreatedAt) {
		return err
	}
	s, err := l.slot(ctx, a.ID, i)
	if err != nil {
		return err
	}
	if t.Name == "" {
		if s.ID != "" {
			return l.Remove(ctx, s)
		}
		return nil
	}
	if s.ID == "" {
		if _, err := l.DB.CreatePreview(ctx, child(a, i, t), i, a); err != nil {
			return err
		}
	} else if s.PreviewBranch != t.Name {
		return nil
	}
	releases, err := l.DB.ListReleases(ctx, id, 1)
	if err != nil {
		return err
	}
	if len(releases) > 0 && releases[0].CommitSHA == t.SHA {
		// Kilit bizde: yarım kalan derleme ya da yayına alma artık ilerleyemez.
		last := releases[0]
		if last.Status == store.ReleaseFailed || last.Detail != "" {
			return nil
		}
		handled, err := l.DB.PreviewAlreadyHandled(ctx, last)
		if err != nil || handled {
			return err
		}
	}
	run, stop := context.WithTimeout(ctx, 45*time.Minute)
	defer stop()
	return l.Deploy(run, id, t.SHA)
}

// child, önizlemenin asıl uygulamadan aldıkları. Parola burada
// yok: store onu asıl uygulamanın satırından okur. Ortam, derleme argümanları,
// diskler, servisler ve dağıtım komutları geçmez; başlatma komutu geçer, onsuz
// uygulama açılmaz.
func child(a store.App, i int, t Target) store.App {
	// Sağlık yolunun sorgusunda asıl uygulamanın sırrı olabilir.
	health, _, _ := strings.Cut(a.HealthPath, "?")
	return store.App{
		ID: store.PreviewID(a.ID, i), PreviewOf: a.ID, PreviewBranch: t.Name,
		GitHost: a.GitHost, GitOwner: a.GitOwner, GitRepo: a.GitRepo, GitBranch: t.Name,
		DockerfilePath: a.DockerfilePath, ContainerPort: a.ContainerPort, HealthPath: health,
		Replicas: 1, MemoryBytes: a.MemoryBytes, CPUMillis: a.CPUMillis, BlkioWeight: a.BlkioWeight,
		StartSeconds: a.StartSeconds, StopFirst: a.StopFirst, Domain: t.Domain,
		SleepAfterMinutes: sleepMinutes, Build: a.Build,
	}
}
