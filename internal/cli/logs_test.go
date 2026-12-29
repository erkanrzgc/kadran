package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc"

	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

type partLogsRPC struct {
	mcpRPC
	parts []string
}

func (r *partLogsRPC) GetApp(context.Context, *kadranv1.GetAppRequest, ...grpc.CallOption) (*kadranv1.GetAppResponse, error) {
	resp := &kadranv1.GetAppResponse{}
	for _, name := range r.parts {
		resp.Parts = append(resp.Parts, &kadranv1.AppPartStatus{Name: name})
	}
	return resp, nil
}

func TestLogsOfAPart(t *testing.T) {
	for _, tc := range []struct {
		name  string
		parts []string
		want  string
	}{
		{"var", []string{"mysql", "search"}, ""},
		{"yanlış ad", []string{"search", "cache"}, `blog has no side service named "mysql"; it has: search, cache`},
		// Parçaları bilmeyen sunucu alanı atlar; uygulamanın günlüğü parçanınki
		// diye gösterilmemeli.
		{"eski sunucu", nil, "blog has no side services"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rpc := &partLogsRPC{parts: tc.parts}
			rpc.logs = []string{"ready\n"}
			var out, errOut bytes.Buffer
			c := &cli{stdin: strings.NewReader(""), stdout: &out, stderr: &errOut}
			c.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
				return client.NewWithRPC(rpc), &kadranv1.PingResponse{}, nil
			}
			code := c.runLogs(t.Context(), []string{"-part", "mysql", "blog", "kimse@203.0.113.10"})
			if tc.want == "" {
				if code != ExitOK || out.String() != "ready\n" || rpc.asked.GetPart() != "mysql" {
					t.Fatalf("çıkış %d, çıktı %q, istek %v, hata %s", code, out.String(), rpc.asked, errOut.String())
				}
				return
			}
			if code == ExitOK || rpc.asked != nil || !strings.Contains(errOut.String(), tc.want) {
				t.Fatalf("çıkış %d, istek %v, hata %q", code, rpc.asked, errOut.String())
			}
		})
	}
}
