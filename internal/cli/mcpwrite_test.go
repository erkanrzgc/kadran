package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/agents"
	"github.com/erkanrzgc/kadran/internal/catalog"
	"github.com/erkanrzgc/kadran/internal/client"
	"github.com/erkanrzgc/kadran/internal/mcp"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

const (
	agentServer = "kimse@203.0.113.10"
	liveImage   = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

// writeRPC, değiştiren çağrıları sayar. Tanımadığı çağrıda gömülü nil arayüz
// paniğe düşer: izinsiz araç sunucuya hiç ulaşmamalı.
type writeRPC struct {
	mcpRPC
	calls    []string
	events   []*kadranv1.DeployResponse
	deployed error // akışın sonu; nil: io.EOF
	hold     chan struct{}
}

func (r *writeRPC) GetApp(_ context.Context, req *kadranv1.GetAppRequest, _ ...grpc.CallOption) (*kadranv1.GetAppResponse, error) {
	// Mağaza uygulaması: commit yayındaki sürümden gelir, test ağa çıkmaz.
	live := "r1"
	return &kadranv1.GetAppResponse{
		App: &kadranv1.App{Spec: &kadranv1.AppSpec{AppId: req.GetAppId(), GitHost: catalog.GitHost, GitOwner: catalog.GitOwner,
			GitRepo: catalog.GitRepo, GitBranch: catalog.GitBranch, DockerfilePath: "n8n/Dockerfile"}},
		Releases: []*kadranv1.Release{{ReleaseId: live, CommitSha: strings.Repeat("a", 40)}}, ActiveReleaseId: &live,
	}, nil
}

type deployStream struct {
	grpc.ClientStream
	ctx context.Context
	r   *writeRPC
}

func (s *deployStream) Recv() (*kadranv1.DeployResponse, error) {
	if s.r.hold != nil {
		select {
		case <-s.r.hold:
		case <-s.ctx.Done():
			return nil, s.ctx.Err()
		}
	}
	if len(s.r.events) == 0 {
		if s.r.deployed != nil {
			return nil, s.r.deployed
		}
		return nil, io.EOF
	}
	e := s.r.events[0]
	s.r.events = s.r.events[1:]
	return e, nil
}

func (r *writeRPC) Deploy(ctx context.Context, req *kadranv1.DeployRequest, _ ...grpc.CallOption) (grpc.ServerStreamingClient[kadranv1.DeployResponse], error) {
	r.calls = append(r.calls, "deploy "+req.GetAppId())
	return &deployStream{ctx: ctx, r: r}, nil
}

func (r *writeRPC) Rollback(_ context.Context, req *kadranv1.RollbackRequest, _ ...grpc.CallOption) (*kadranv1.RollbackResponse, error) {
	r.calls = append(r.calls, "rollback "+req.GetAppId())
	return &kadranv1.RollbackResponse{FromReleaseId: "r2", ToReleaseId: "r1"}, nil
}

func (r *writeRPC) CreateBackup(context.Context, *kadranv1.CreateBackupRequest, ...grpc.CallOption) (*kadranv1.CreateBackupResponse, error) {
	r.calls = append(r.calls, "backup")
	return &kadranv1.CreateBackupResponse{Backup: &kadranv1.BackupInfo{Path: "/var/lib/private-dir/x.db", Bytes: 2048}}, nil
}

func succeeded(release string) *kadranv1.DeployResponse {
	return &kadranv1.DeployResponse{Event: &kadranv1.DeployResponse_Succeeded{Succeeded: &kadranv1.DeploySucceeded{ReleaseId: release, ImageId: liveImage}}}
}

func output(text string) *kadranv1.DeployResponse {
	return &kadranv1.DeployResponse{Event: &kadranv1.DeployResponse_Output{Output: &kadranv1.BuildOutput{Data: []byte(text)}}}
}

type agentHarness struct {
	*mcpSession
	t      *testing.T
	rpc    *writeRPC
	stderr *bytes.Buffer
	ctx    context.Context
}

func newAgent(t *testing.T, p agents.Permissions) *agentHarness {
	t.Helper()
	c, _, stderr := newTestCLI("")
	c.agents = agents.Store{Dir: filepath.Join(t.TempDir(), "agents")}
	rpc := &writeRPC{}
	c.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
		return client.NewWithRPC(rpc), &kadranv1.PingResponse{}, nil
	}
	s, err := c.newMCPSession(agentServer, defaultTimeout)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.store.Save(agentServer, p); err != nil {
		t.Fatal(err)
	}
	return &agentHarness{mcpSession: s, t: t, rpc: rpc, stderr: stderr, ctx: t.Context()}
}

// use, aracı gerçek protokolden çağırır; oturum çağrılar arasında yaşar.
func (h *agentHarness) use(tool, app string) (string, bool) {
	h.t.Helper()
	var out strings.Builder
	args := "{}"
	if app != "" {
		args = `{"app":"` + app + `"}`
	}
	in := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25","clientInfo":{"name":"claude-code"}}}
{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `","arguments":` + args + `}}` + "\n"
	server := &mcp.Server{Tools: h.tools()}
	if err := server.Serve(h.ctx, strings.NewReader(in), &out); err != nil {
		h.t.Fatal(err)
	}
	_, reply, _ := strings.Cut(out.String(), "\n")
	return reply, strings.Contains(reply, `"isError":true`)
}

func (h *agentHarness) log() string {
	h.t.Helper()
	list, err := h.store.Recent(agentServer)
	if err != nil {
		h.t.Fatal(err)
	}
	var out []string
	for _, e := range list {
		out = append(out, strings.TrimSpace(strings.Join([]string{e.Agent, e.Tool, e.App, string(e.Outcome)}, " ")))
	}
	return strings.Join(out, "\n")
}

func TestAgentCannotWriteWithoutPermission(t *testing.T) {
	h := newAgent(t, agents.Permissions{Read: true, Deploy: true, Apps: []string{"blog"}})
	for _, c := range [][2]string{{"deploy_app", "shop"}, {"rollback_app", "blog"}, {"create_backup", ""}} {
		if text, failed := h.use(c[0], c[1]); !failed || !strings.Contains(text, "Agents page") {
			t.Errorf("%v: %s", c, text)
		}
	}
	if len(h.rpc.calls) != 0 {
		t.Errorf("izinsiz çağrı: %v", h.rpc.calls)
	}
	if want := "claude-code create_backup  denied\nclaude-code rollback_app blog denied\nclaude-code deploy_app shop denied"; h.log() != want {
		t.Errorf("kayıt:\n%s", h.log())
	}
}

func TestAgentWritesWithPermission(t *testing.T) {
	h := newAgent(t, agents.Permissions{Read: true, Deploy: true, Rollback: true, Backup: true, Apps: []string{"blog"}})
	h.rpc.events = []*kadranv1.DeployResponse{output("cok-gizli"), succeeded("r2")}
	for _, c := range []struct{ tool, app, want string }{
		{"deploy_app", "blog", "release r2 of blog is live"}, {"rollback_app", "blog", "from release r2 to r1"}, {"create_backup", "", "2.0 KiB"}, {"last_change", "", "2.0 KiB"},
	} {
		text, failed := h.use(c.tool, c.app)
		if failed || !strings.Contains(text, c.want) || strings.Contains(text, "cok-gizli") || strings.Contains(text, "private-dir") {
			t.Errorf("%s: %s", c.tool, text)
		}
	}
	if got := strings.Join(h.rpc.calls, ","); got != "deploy blog,rollback blog,backup" {
		t.Error(got)
	}
	if want := "claude-code create_backup  done\nclaude-code rollback_app blog done\nclaude-code deploy_app blog done"; h.log() != want {
		t.Errorf("kayıt:\n%s", h.log())
	}
}

func TestPermissionIsReadAgainOnEveryCall(t *testing.T) {
	h := newAgent(t, agents.Permissions{Read: true, Backup: true})
	if _, failed := h.use("create_backup", ""); failed {
		t.Fatal("izinli yedek alınmadı")
	}
	if err := h.store.Save(agentServer, agents.Permissions{}); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"create_backup", "alarms"} {
		if text, failed := h.use(tool, ""); !failed {
			t.Errorf("kapatılan izin geçiyor: %s", text)
		}
	}
}

func TestDamagedPermissionsStopEveryTool(t *testing.T) {
	h := newAgent(t, agents.Permissions{Read: true, Backup: true})
	files, _ := filepath.Glob(filepath.Join(h.store.Dir, "*.json"))
	if len(files) != 1 || os.WriteFile(files[0], []byte("{"), 0o600) != nil {
		t.Fatal(files)
	}
	for _, tool := range []string{"alarms", "app_store", "create_backup"} {
		if text, failed := h.use(tool, ""); !failed || !strings.Contains(text, "damaged") {
			t.Errorf("%s: %s", tool, text)
		}
	}
}

func TestDeployFailuresAreReported(t *testing.T) {
	for name, c := range map[string]struct {
		events []*kadranv1.DeployResponse
		end    error
		want   string
	}{
		"başarı kanıtı yok":  {[]*kadranv1.DeployResponse{output("x")}, nil, "server request failed"},
		"sunucu reddi":       {nil, status.Error(codes.FailedPrecondition, "the health check failed"), "the health check failed"},
		"iç hata gizlenir":   {nil, status.Error(codes.Internal, "cok-gizli"), "server request failed"},
		"yayında, sonra düş": {[]*kadranv1.DeployResponse{succeeded("r2")}, status.Error(codes.FailedPrecondition, "the after-deploy command failed"), "release r2 of blog is live, but a later step failed: the after-deploy command failed"},
	} {
		h := newAgent(t, agents.Permissions{Deploy: true, Apps: []string{"blog"}})
		h.rpc.events, h.rpc.deployed = c.events, c.end
		text, failed := h.use("deploy_app", "blog")
		if !failed || !strings.Contains(text, c.want) || strings.Contains(text, "cok-gizli") {
			t.Errorf("%s: %s", name, text)
		}
		if h.log() != "claude-code deploy_app blog failed" {
			t.Errorf("%s: %s", name, h.log())
		}
	}
}

func TestLongDeployContinuesInTheBackground(t *testing.T) {
	h := newAgent(t, agents.Permissions{Read: true, Deploy: true, Backup: true, Apps: []string{"blog"}})
	h.patience = 20 * time.Millisecond
	h.rpc.hold, h.rpc.events = make(chan struct{}), []*kadranv1.DeployResponse{succeeded("r2")}
	if text, failed := h.use("deploy_app", "blog"); failed || !strings.Contains(text, "still running") {
		t.Fatal(text)
	}
	if h.log() != "claude-code deploy_app blog started" {
		t.Error(h.log())
	}
	// Süren işin yanında okunabilir ama ikinci bir değişiklik başlamaz.
	if text, failed := h.use("alarms", ""); failed {
		t.Error(text)
	}
	if text, failed := h.use("create_backup", ""); !failed || !strings.Contains(text, "deploy_app (blog) is still running") {
		t.Error(text)
	}
	h.patience = time.Minute
	close(h.rpc.hold)
	if text, failed := h.use("last_change", ""); failed || !strings.Contains(text, "release r2 of blog is live") {
		t.Error(text)
	}
	if got := strings.Join(h.rpc.calls, ","); got != "deploy blog" {
		t.Error(got)
	}
	if !strings.Contains(h.log(), "claude-code deploy_app blog done") {
		t.Error(h.log())
	}
}

func TestClosingTheAgentEndsItsWork(t *testing.T) {
	h := newAgent(t, agents.Permissions{Deploy: true, Apps: []string{"blog"}})
	ctx, stop := context.WithCancel(t.Context())
	h.ctx, h.patience, h.rpc.hold = ctx, time.Millisecond, make(chan struct{})
	if text, _ := h.use("deploy_app", "blog"); !strings.Contains(text, "still running") {
		t.Fatal(text)
	}
	stop()
	h.finish()
	if h.log() != "claude-code deploy_app blog failed" {
		t.Error(h.log())
	}
}

func TestUnrecordedWorkIsNotDone(t *testing.T) {
	h := newAgent(t, agents.Permissions{Read: true, Backup: true})
	// Kaydın yerine klasör: eklenemez.
	files, _ := filepath.Glob(filepath.Join(h.store.Dir, "*.json"))
	if err := os.Mkdir(strings.TrimSuffix(files[0], ".json")+".changes.log", 0o700); err != nil {
		t.Fatal(err)
	}
	if text, failed := h.use("create_backup", ""); !failed || !strings.Contains(text, "nothing was changed") || len(h.rpc.calls) != 0 {
		t.Errorf("%s, %v", text, h.rpc.calls)
	}
	if text, failed := h.use("alarms", ""); failed {
		t.Errorf("okuma kayda bağlandı: %s", text)
	}
}

func TestAgentToolsSayWhatTheyChange(t *testing.T) {
	effects := map[string]mcp.Effect{"deploy_app": mcp.Changes, "rollback_app": mcp.Changes, "create_backup": mcp.Adds}
	for _, tool := range (&mcpSession{}).tools() {
		if tool.Effect != effects[tool.Name] {
			t.Errorf("%s: %v", tool.Name, tool.Effect)
		}
		for _, p := range tool.Params {
			if p.Name == "commit" || p.Name == "branch" {
				t.Errorf("%s yardımcıya %s seçtiriyor", tool.Name, p.Name)
			}
		}
	}
}

func TestConnectionFailureHidesTheAddress(t *testing.T) {
	h := newAgent(t, agents.Permissions{Backup: true})
	h.cli.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
		return nil, nil, errors.New("ssh 203.0.113.10")
	}
	if text, failed := h.use("create_backup", ""); !failed || strings.Contains(text, "203.0.113") || !strings.Contains(h.stderr.String(), "203.0.113") {
		t.Errorf("%s / %s", text, h.stderr)
	}
}
