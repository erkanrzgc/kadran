package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/agents"
	"github.com/erkanrzgc/kadran/internal/client"
	"github.com/erkanrzgc/kadran/internal/mcp"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// mcpRPC yalnız okuma çağrılarını bilir: araç başka bir çağrı yaparsa gömülü
// nil arayüz paniğe düşer ve test kırmızı olur.
type mcpRPC struct {
	kadranv1.KadranServiceClient
	logs     []string
	logsErr  error
	asked    *kadranv1.StreamLogsRequest
	visitors bool
}

func secretApp() *kadranv1.App {
	return &kadranv1.App{Spec: &kadranv1.AppSpec{AppId: "blog", HealthPath: "/health?token=private-health", Env: map[string]string{"API_KEY": "cok-gizli"},
		Parts:     &kadranv1.AppParts{Items: []*kadranv1.AppPart{{Name: "mysql", Env: map[string]string{"PASS": "cok-gizli"}}}},
		PreDeploy: "curl cok-gizli", PostDeploy: "curl cok-gizli",
		Build:     &kadranv1.AppBuild{Auto: true, Start: "serve --key cok-gizli"},
		BuildArgs: map[string]string{"ARG": "cok-gizli"}, Gate: proto.String("cok-gizli")}}
}

func (r *mcpRPC) ListApps(context.Context, *kadranv1.ListAppsRequest, ...grpc.CallOption) (*kadranv1.ListAppsResponse, error) {
	return &kadranv1.ListAppsResponse{Apps: []*kadranv1.App{secretApp()}}, nil
}

func (r *mcpRPC) GetApp(context.Context, *kadranv1.GetAppRequest, ...grpc.CallOption) (*kadranv1.GetAppResponse, error) {
	return &kadranv1.GetAppResponse{App: secretApp(), Releases: []*kadranv1.Release{{ReleaseId: "r1", Detail: "private-build"}, {ReleaseId: "r2", Detail: "private-detail"}}}, nil
}

func (r *mcpRPC) GetTraffic(_ context.Context, req *kadranv1.GetTrafficRequest, _ ...grpc.CallOption) (*kadranv1.GetTrafficResponse, error) {
	r.visitors = req.GetIncludeVisitors()
	return &kadranv1.GetTrafficResponse{AtUnixMs: 1, Visitors: []*kadranv1.TrafficVisitor{{Ip: "203.0.113.99"}}}, nil
}

func (r *mcpRPC) GetSystemInfo(context.Context, *kadranv1.GetSystemInfoRequest, ...grpc.CallOption) (*kadranv1.GetSystemInfoResponse, error) {
	return &kadranv1.GetSystemInfoResponse{Host: &kadranv1.HostInfo{Os: "Debian"}}, nil
}

func (r *mcpRPC) GetResourceUsage(context.Context, *kadranv1.GetResourceUsageRequest, ...grpc.CallOption) (*kadranv1.GetResourceUsageResponse, error) {
	return &kadranv1.GetResourceUsageResponse{}, nil
}

func (r *mcpRPC) ListAlarms(context.Context, *kadranv1.ListAlarmsRequest, ...grpc.CallOption) (*kadranv1.ListAlarmsResponse, error) {
	return &kadranv1.ListAlarmsResponse{}, nil
}

func (r *mcpRPC) ListBackups(context.Context, *kadranv1.ListBackupsRequest, ...grpc.CallOption) (*kadranv1.ListBackupsResponse, error) {
	return &kadranv1.ListBackupsResponse{Backups: []*kadranv1.BackupInfo{{Path: "/home/private-dir/archive.db"}}}, nil
}

type logStream struct {
	grpc.ClientStream
	chunks []string
}

func (s *logStream) Recv() (*kadranv1.StreamLogsResponse, error) {
	if len(s.chunks) == 0 {
		return nil, io.EOF
	}
	chunk := s.chunks[0]
	s.chunks = s.chunks[1:]
	return &kadranv1.StreamLogsResponse{Data: []byte(chunk)}, nil
}

func (r *mcpRPC) StreamLogs(_ context.Context, req *kadranv1.StreamLogsRequest, _ ...grpc.CallOption) (grpc.ServerStreamingClient[kadranv1.StreamLogsResponse], error) {
	r.asked = req
	if r.logsErr != nil {
		return nil, r.logsErr
	}
	return &logStream{chunks: append([]string(nil), r.logs...)}, nil
}

// askMCP, araçları gerçek protokol üzerinden çağırır; bağlantı sayısını da döner.
func askMCP(t *testing.T, rpc *mcpRPC, calls ...string) (answers []string, failed []bool, dials int) {
	t.Helper()
	var in, out, errOut bytes.Buffer
	in.WriteString(`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25","clientInfo":{"name":"test","version":"1"},"capabilities":{}}}` + "\n")
	in.WriteString(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n")
	for i, call := range calls {
		fmt.Fprintf(&in, `{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":%s}`+"\n", i+1, call)
	}
	c := &cli{stdin: &in, stdout: &out, stderr: &errOut, agents: agents.Store{Dir: t.TempDir()}}
	c.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
		dials++
		return client.NewWithRPC(rpc), &kadranv1.PingResponse{}, nil
	}
	if code := c.runMCP(t.Context(), []string{"kimse@203.0.113.10"}); code != ExitOK {
		t.Fatalf("çıkış %d: %s", code, errOut.String())
	}
	hello, rest, _ := strings.Cut(out.String(), "\n")
	if !strings.Contains(hello, "2025-11-25") {
		t.Fatalf("başlatma: %s", hello)
	}
	for line := range strings.Lines(rest) {
		var reply struct {
			Result struct {
				Content []struct{ Text string }
				IsError bool
			}
		}
		if err := json.Unmarshal([]byte(line), &reply); err != nil || len(reply.Result.Content) != 1 {
			t.Fatalf("yanıt %q: %v", line, err)
		}
		answers, failed = append(answers, reply.Result.Content[0].Text), append(failed, reply.Result.IsError)
	}
	return answers, failed, dials
}

func TestMCPNeverShowsSecretsOrVisitors(t *testing.T) {
	rpc := &mcpRPC{visitors: true}
	answers, failed, dials := askMCP(t, rpc,
		`{"name":"list_apps"}`, `{"name":"app_details","arguments":{"app":"blog"}}`, `{"name":"traffic"}`,
		`{"name":"server_status"}`, `{"name":"alarms"}`, `{"name":"backups"}`, `{"name":"app_store","arguments":{"search":"grafana"}}`)
	all := strings.Join(answers, "\n")
	if strings.Contains(all, "cok-gizli") || !strings.Contains(all, "API_KEY") {
		t.Errorf("değer sızdı ya da ad kayboldu:\n%s", all)
	}
	for _, leak := range []string{"private-health", "private-build", "private-detail", "203.0.113.99", "private-dir"} {
		if strings.Contains(all, leak) {
			t.Errorf("%q sızdı", leak)
		}
	}
	if !strings.Contains(answers[0], "/health") || !strings.Contains(answers[1], "/health") || !strings.Contains(answers[1], "r2") || !strings.Contains(answers[5], "archive.db") {
		t.Errorf("gerekli alanlar kayboldu: %s", all)
	}
	if rpc.visitors {
		t.Error("ziyaretçi adresleri istendi")
	}
	for i, bad := range failed {
		if bad {
			t.Errorf("%d. araç hata verdi: %s", i, answers[i])
		}
	}
	if !strings.Contains(answers[3], "Debian") || !strings.Contains(answers[6], `"id":"grafana"`) {
		t.Errorf("durum %s\nmağaza %s", answers[3], answers[6])
	}
	if dials != 1 {
		t.Errorf("%d kez bağlanıldı", dials)
	}
}

func TestMCPLogWarning(t *testing.T) {
	for _, tool := range (&mcpSession{}).tools() {
		if tool.Name == "app_logs" && (!strings.Contains(tool.Description, "secrets") || !strings.Contains(tool.Description, "addresses")) {
			t.Error(tool.Description)
		}
	}
	const line = "password=initial address=203.0.113.99"
	answers, _, _ := askMCP(t, &mcpRPC{logs: []string{line}}, `{"name":"app_logs","arguments":{"app":"blog"}}`)
	if answers[0] != line {
		t.Errorf("günlük değişti: %s", answers[0])
	}
}

func TestMCPLogsAreBoundedAndPlain(t *testing.T) {
	rpc := &mcpRPC{logs: []string{"\x1b[31mkır", "mızı\x1b[0m\u202e satır\r\n"}}
	answers, _, _ := askMCP(t, rpc, `{"name":"app_logs","arguments":{"app":"blog","lines":5}}`)
	if answers[0] != "kırmızı satır\n" || rpc.asked.GetTailLines() != 5 || rpc.asked.GetFollow() {
		t.Errorf("%q, istek %v", answers[0], rpc.asked)
	}
	rpc = &mcpRPC{logs: append(make([]string, 0, 41), strings.Split(strings.Repeat(strings.Repeat("x", 9999)+"\n|", 40), "|")...)}
	rpc.logs = append(rpc.logs, "son satır")
	answers, _, _ = askMCP(t, rpc, `{"name":"app_logs","arguments":{"app":"blog"}}`)
	if len(answers[0]) > mcpMaxLogBytes || !strings.HasSuffix(answers[0], "son satır") {
		t.Errorf("%d bayt, sonu %q", len(answers[0]), answers[0][len(answers[0])-20:])
	}
	for _, lines := range []string{"0", "-1", "501"} {
		if answers, failed, _ := askMCP(t, &mcpRPC{}, `{"name":"app_logs","arguments":{"app":"blog","lines":`+lines+`}}`); !failed[0] {
			t.Errorf("%s satır kabul edildi: %s", lines, answers[0])
		}
	}
}

func TestMCPReconnectsAfterAFailure(t *testing.T) {
	rpc := &mcpRPC{logsErr: errors.New("connection lost")}
	answers, failed, dials := askMCP(t, rpc, `{"name":"app_logs","arguments":{"app":"blog"}}`, `{"name":"alarms"}`)
	if !failed[0] || failed[1] || dials != 2 || strings.Contains(answers[0], "connection lost") {
		t.Errorf("%v %v, %d bağlantı", answers, failed, dials)
	}
}

func TestMCPPrivateConnectionDetails(t *testing.T) {
	const detail = "ssh 203.0.113.10 /tmp/private.sock"
	for _, dial := range []bool{true, false} {
		c, _, stderr := newTestCLI("")
		c.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
			if dial {
				return nil, nil, errors.New(detail)
			}
			return client.NewWithRPC(&mcpRPC{}), nil, nil
		}
		s := mcpSession{cli: c, target: "kimse@203.0.113.10", timeout: defaultTimeout}
		_, err := s.on(func(context.Context, kadranv1.KadranServiceClient, mcp.Args) (string, error) {
			return "", errors.New(detail)
		})(t.Context(), mcp.Args{})
		if err == nil || strings.ContainsAny(err.Error(), "/0123456789") || strings.Contains(err.Error(), "ssh") || !strings.Contains(stderr.String(), detail) {
			t.Errorf("%v: %v %s", dial, err, stderr)
		}
	}
}

// Bağlantı hatası sunucunun adresini ve yerel dosya yollarını taşıyabilir.
func TestHelperSeesOnlyTheServersOwnReasons(t *testing.T) {
	for code, shown := range map[codes.Code]bool{
		codes.NotFound: true, codes.InvalidArgument: true, codes.FailedPrecondition: true, codes.Unauthenticated: true,
		codes.Unavailable: false, codes.Internal: false, codes.Unknown: false,
	} {
		if got := publicReason(status.Error(code, "dial 192.0.2.7")); (got == "dial 192.0.2.7") != shown {
			t.Errorf("%s: %q", code, got)
		}
	}
	if got := publicReason(errors.New("ssh: key C:/keys/id")); strings.Contains(got, "ssh") {
		t.Error(got)
	}
}
