package cli

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/erkanrzgc/kadran/internal/agents"
	"github.com/erkanrzgc/kadran/internal/client"
	"github.com/erkanrzgc/kadran/internal/mcp"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// Yardımcının izinleri ve değiştiren araçlar (K-208). İzin her çağrıda dosyadan
// yeniden okunur: kapatılan izin açık oturumda da hemen geçer.

const (
	// mcpPatience, istemcilerin araç süresinden kısadır (Codex'te 60 sn);
	// uzayan işin sonucu last_change ile sorulur.
	mcpPatience      = 45 * time.Second
	mcpDeployTimeout = 10 * time.Minute
	mcpBackupTimeout = 90 * time.Second
)

// lockedWriter: arkadaki iş ile araçlar hata çıktısına aynı anda yazabilir.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func (c *cli) newMCPSession(target string, timeout time.Duration) (*mcpSession, error) {
	store := c.agents
	if store.Dir == "" {
		var err error
		if store, err = agents.Default(); err != nil {
			return nil, err
		}
	}
	own := *c
	if _, locked := c.stderr.(*lockedWriter); !locked {
		own.stderr = &lockedWriter{w: c.stderr}
	}
	return &mcpSession{cli: &own, target: target, timeout: timeout, store: store, patience: mcpPatience}, nil
}

func (s *mcpSession) permissions() (agents.Permissions, error) {
	if s.explicit {
		p, _, err := s.store.LoadSaved(s.target)
		return p, err
	}
	return s.store.Load(s.target)
}

// permit, işe izin yoksa yardımcıya gösterilecek nedeni döner.
func (s *mcpSession) permit(action agents.Action, app string) error {
	p, err := s.permissions()
	switch {
	case errors.Is(err, agents.ErrDamaged), errors.Is(err, agents.ErrNewer):
	case err != nil:
		fmt.Fprintln(s.cli.stderr, err)
		err = errors.New("the agent permissions could not be read")
	default:
		err = p.Allows(action, app)
	}
	if err != nil {
		return fmt.Errorf("%w; only the user can change this, on the Agents page of Kadran", err)
	}
	return nil
}

func newEntry(tool string, args mcp.Args) agents.Entry {
	return agents.Entry{ID: rand.Text(), At: time.Now(), Agent: args.Agent, Tool: tool, App: args.Text("app")}
}

func (s *mcpSession) record(e agents.Entry, outcome agents.Outcome) error {
	e.Outcome = outcome
	err := s.store.Append(s.target, e)
	if err != nil {
		fmt.Fprintln(s.cli.stderr, "could not record what the agent did:", err)
	}
	return err
}

func outcomeOf(err error) agents.Outcome {
	if err != nil {
		return agents.Failed
	}
	return agents.Done
}

// guarded, okuyan aracı izne bağlar ve kaydeder. Kayıt yazılamazsa okuma durmaz.
func (s *mcpSession) guarded(tool mcp.Tool) mcp.Tool {
	call := tool.Call
	tool.Call = func(ctx context.Context, args mcp.Args) (string, error) {
		e := newEntry(tool.Name, args)
		if err := s.permit(agents.Read, e.App); err != nil {
			_ = s.record(e, agents.Denied)
			return "", err
		}
		text, err := call(ctx, args)
		_ = s.record(e, outcomeOf(err))
		return text, err
	}
	return tool
}

// mcpChange, sunucuyu değiştiren iş. Kendi bağlantısını kullanır: okuyan bir
// aracın düşürdüğü bağlantı süren dağıtımı kesmesin.
type mcpChange func(ctx context.Context, c *cli, rpc kadranv1.KadranServiceClient, app string) (string, error)

func (s *mcpSession) writeTools() []mcp.Tool {
	app := []mcp.Param{{Name: "app", Description: "the app's name, as list_apps gives it", Required: true}}
	return []mcp.Tool{
		{Name: "deploy_app", Title: "Deploy an app", Effect: mcp.Changes, Params: app,
			Description: "Builds the newest commit of the app's own branch (or the newest image of its tag) and puts it live; an app from the store gets its running version again. Needs the user's permission for this app. A long build is followed with last_change.",
			Call:        s.changing("deploy_app", agents.Deploy, s.deploy)},
		{Name: "rollback_app", Title: "Roll an app back", Effect: mcp.Changes, Params: app,
			Description: "Puts the app's previous release back live. Needs the user's permission for this app.",
			Call:        s.changing("rollback_app", agents.Rollback, s.rollback)},
		{Name: "create_backup", Title: "Back up Kadran", Effect: mcp.Adds,
			Description: "Backs up Kadran's own database on the server. The apps' disks are not in it. Needs the user's permission.",
			Call:        s.changing("create_backup", agents.Backup, s.backup)},
		{Name: "last_change", Title: "Last change", Description: "The result of the last deploy, rollback or backup started in this session.", Call: s.lastChange},
	}
}

// mcpJob, arkada süren tek iş. text ve err, done kapandıktan sonra okunur.
type mcpJob struct {
	what string
	done chan struct{}
	text string
	err  error
}

func (j *mcpJob) running() bool {
	select {
	case <-j.done:
		return false
	default:
		return true
	}
}

// changing, izni denetler ve işi arkada başlatır. Başladığı kaydedilemeyen iş
// yapılmaz: kullanıcı yardımcının ne değiştirdiğini görebilmelidir.
func (s *mcpSession) changing(tool string, action agents.Action, change mcpChange) func(context.Context, mcp.Args) (string, error) {
	return func(ctx context.Context, args mcp.Args) (string, error) {
		e := newEntry(tool, args)
		if err := s.permit(action, e.App); err != nil {
			_ = s.record(e, agents.Denied)
			return "", err
		}
		if s.job != nil && s.job.running() {
			_ = s.record(e, agents.Failed)
			return "", fmt.Errorf("%s is still running; ask last_change for its result first", s.job.what)
		}
		e.Change = true
		if s.record(e, agents.Started) != nil {
			return "", errors.New("nothing was changed: Kadran could not record the work on this computer")
		}
		job := &mcpJob{what: tool, done: make(chan struct{})}
		if e.App != "" {
			job.what += " (" + e.App + ")"
		}
		s.job = job
		worker := *s.cli
		go func() {
			defer close(job.done)
			job.text, job.err = s.runChange(ctx, &worker, change, e.App)
			_ = s.record(e, outcomeOf(job.err))
		}()
		return s.await(ctx, job)
	}
}

func (s *mcpSession) runChange(ctx context.Context, c *cli, change mcpChange, app string) (string, error) {
	setup, done := context.WithTimeout(ctx, s.timeout)
	defer done()
	conn, _, err := c.connect(setup, s.target)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return "", errors.New("could not connect to the server; the terminal command `kadran status` shows why")
	}
	defer func() { _ = conn.Close() }()
	text, err := change(ctx, c, conn.RPC(), app)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		if text != "" {
			return "", fmt.Errorf("%s, but a later step failed: %s", text, publicReason(err))
		}
		return "", errors.New(publicReason(err))
	}
	return text, nil
}

// await, işi patience kadar bekler; süren iş hata değildir.
func (s *mcpSession) await(ctx context.Context, job *mcpJob) (string, error) {
	timer := time.NewTimer(s.patience)
	defer timer.Stop()
	select {
	case <-job.done:
		return job.text, job.err
	case <-timer.C:
	case <-ctx.Done():
	}
	return job.what + " is still running. Call last_change to wait for its result.", nil
}

func (s *mcpSession) lastChange(ctx context.Context, _ mcp.Args) (string, error) {
	if s.job == nil {
		return "nothing was changed in this session", nil
	}
	return s.await(ctx, s.job)
}

// finish, iptal edilen işin bitmesini bekler ve bağlantıyı kapatır.
func (s *mcpSession) finish() {
	if s.job != nil {
		<-s.job.done
	}
	s.close()
}

// deploy, uygulamanın kendi dalının son commit'ini yayına alır. Yardımcı
// commit ya da dal seçemez. Derleme çıktısı ona gitmez: sır taşıyabilir.
func (s *mcpSession) deploy(ctx context.Context, c *cli, rpc kadranv1.KadranServiceClient, app string) (string, error) {
	setup, done := context.WithTimeout(ctx, s.timeout)
	defer done()
	info, err := rpc.GetApp(setup, &kadranv1.GetAppRequest{AppId: app, ReleaseLimit: 1})
	if err != nil {
		return "", err
	}
	none := ""
	req, _, err := c.deployRequest(setup, rpc, app, &deployOpts{commit: &none, branch: &none, digest: &none})
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, mcpDeployTimeout+client.StartBudget(info.GetApp().GetSpec(), true))
	defer cancel()
	stream, err := rpc.Deploy(ctx, req)
	if err != nil {
		return "", err
	}
	live := ""
	for {
		msg, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return live, err
		}
		if done := msg.GetSucceeded(); done != nil {
			live = fmt.Sprintf("release %s of %s is live", done.GetReleaseId(), app)
		}
	}
	// Akışın hatasız bitmesi başarı değildir (consumeDeploy).
	if live == "" {
		return "", errors.New("the deploy ended without reporting success")
	}
	return live, nil
}

func (s *mcpSession) rollback(ctx context.Context, _ *cli, rpc kadranv1.KadranServiceClient, app string) (string, error) {
	setup, done := context.WithTimeout(ctx, s.timeout)
	defer done()
	info, err := rpc.GetApp(setup, &kadranv1.GetAppRequest{AppId: app, ReleaseLimit: 1})
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, rollbackTimeout+client.StartBudget(info.GetApp().GetSpec(), false))
	defer cancel()
	resp, err := rpc.Rollback(ctx, &kadranv1.RollbackRequest{AppId: app})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s went back from release %s to %s", app, resp.GetFromReleaseId(), resp.GetToReleaseId()), nil
}

func (s *mcpSession) backup(ctx context.Context, _ *cli, rpc kadranv1.KadranServiceClient, _ string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, mcpBackupTimeout)
	defer cancel()
	resp, err := rpc.CreateBackup(ctx, &kadranv1.CreateBackupRequest{})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("backup taken (%s); the apps' disks are not in it", humanBytes(uint64(max(0, resp.GetBackup().GetBytes())))), nil //nolint:gosec // eksi olamaz
}
