package sidecar

import (
	"context"
	"encoding/json"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

type inspectRPC struct {
	kadranv1.KadranServiceClient
	err error
}

func (f inspectRPC) InspectBuild(context.Context, *kadranv1.InspectBuildRequest, ...grpc.CallOption) (*kadranv1.InspectBuildResponse, error) {
	return &kadranv1.InspectBuildResponse{Kind: "node", Start: "npm start"}, f.err
}

func TestInspectParams(t *testing.T) {
	for raw, ok := range map[string]bool{
		`{"target":"t","git_owner":"o","git_repo":"r","git_branch":"main"}`:                           true,
		`{"target":"t","git_host":"gitlab.com","git_owner":"o.x","git_repo":"r","git_branch":"main"}`: true,
		`{"target":"t","git_host":"evil.com","git_owner":"o","git_repo":"r","git_branch":"main"}`:     false,
		`{"target":"t","git_owner":"..","git_repo":"r","git_branch":"main"}`:                          false,
		`{"target":"t","git_owner":"o","git_repo":"r","git_branch":"a b"}`:                            false,
		`{"target":"t","git_owner":"o","git_repo":"r"}`:                                               false,
		`{"target":"t","git_owner":"o","git_repo":"r","git_branch":"main","app_id":"web"}`:            false,
	} {
		if _, err := decodeManagement("apps.inspect", json.RawMessage(raw)); (err == nil) != ok {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestInspectAnswers(t *testing.T) {
	// İptal edilmiş bağlam: dal çözümü ağa çıkmadan düşer, dal adı sunucuya gider.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p := managementParams{GitOwner: "o", GitRepo: "r", GitBranch: "main"}
	for _, c := range []struct {
		code codes.Code
		want buildInfo
		fail bool
	}{
		{codes.OK, buildInfo{Supported: true, Kind: "node", Start: "npm start"}, false},
		{codes.Unimplemented, buildInfo{}, false},
		{codes.FailedPrecondition, buildInfo{Supported: true}, false},
		{codes.Unavailable, buildInfo{}, true},
	} {
		rpc := inspectRPC{}
		if c.code != codes.OK {
			rpc.err = status.Error(c.code, "neden")
		}
		v, err := inspectBuild(ctx, rpc, p)
		if (err != nil) != c.fail {
			t.Fatalf("%v: %v", c.code, err)
		}
		if err != nil {
			continue
		}
		got, ok := v.(buildInfo)
		if !ok {
			t.Fatalf("%v: %T", c.code, v)
		}
		if (got.Problem != "") != (c.code == codes.FailedPrecondition) {
			t.Errorf("%v: neden %q", c.code, got.Problem)
		}
		got.Problem = ""
		if got != c.want {
			t.Errorf("%v: %+v", c.code, got)
		}
	}
}
