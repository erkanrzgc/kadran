package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/client"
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
	return &kadranv1.App{Spec: &kadranv1.AppSpec{AppId: "blog", Env: map[string]string{"API_KEY": "cok-gizli"},
		Parts:     &kadranv1.AppParts{Items: []*kadranv1.AppPart{{Name: "mysql", Env: map[string]string{"PASS": "cok-gizli"}}}},
		BuildArgs: map[string]string{"ARG": "cok-gizli"}, Gate: proto.String("cok-gizli")}}
}

func (r *mcpRPC) ListApps(context.Context, *kadranv1.ListAppsRequest, ...grpc.CallOption) (*kadranv1.ListAppsResponse, error) {
	return &kadranv1.ListAppsResponse{Apps: []*kadranv1.App{secretApp()}}, nil
}

func (r *mcpRPC) GetApp(context.Context, *kadranv1.GetAppRequest, ...grpc.CallOption) (*kadranv1.GetAppResponse, error) {
	return &kadranv1.GetAppResponse{App: secretApp()}, nil
}

func (r *mcpRPC) GetTraffic(_ context.Context, req *kadranv1.GetTrafficRequest, _ ...grpc.CallOption) (*kadranv1.GetTrafficResponse, error) {
	r.visitors = req.GetIncludeVisitors()
	return &kadranv1.GetTrafficResponse{AtUnixMs: 1}, nil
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
	return &kadranv1.ListBackupsResponse{}, nil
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
	for _, call := range calls {
		in.WriteString(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":` + call + "}\n")
	}
	c := &cli{stdin: &in, stdout: &out, stderr: &errOut}
	c.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
		dials++
		return client.NewWithRPC(rpc), &kadranv1.PingResponse{}, nil
	}
	if code := c.runMCP(t.Context(), []string{"kimse@203.0.113.10"}); code != ExitOK {
		t.Fatalf("çıkış %d: %s", code, errOut.String())
	}
	for line := range strings.Lines(out.String()) {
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
	if !failed[0] || failed[1] || dials != 2 || !strings.Contains(answers[0], "connection lost") {
		t.Errorf("%v %v, %d bağlantı", answers, failed, dials)
	}
}
