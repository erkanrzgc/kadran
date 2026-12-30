package gitref

import (
	"context"
	"errors"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

type inspectRPC struct {
	kadranv1.KadranServiceClient
	got *kadranv1.InspectBuildRequest
	err error
}

func (f *inspectRPC) InspectBuild(_ context.Context, in *kadranv1.InspectBuildRequest, _ ...grpc.CallOption) (*kadranv1.InspectBuildResponse, error) {
	f.got = in
	if f.err != nil {
		return nil, f.err
	}
	return &kadranv1.InspectBuildResponse{Kind: "go"}, nil
}

func TestInspectBuildSendsTheCommitOrTheBranch(t *testing.T) {
	rpc := &inspectRPC{}
	stubAnonymous(t, nil)
	resolveBranch = func(_ context.Context, host, owner, repo, branch string) (string, error) {
		return fallbackSHA, errors.Join(expect(host, "github.com"), expect(owner+"/"+repo, "o/r"), expect(branch, "dev"))
	}
	if resp, err := InspectBuild(t.Context(), rpc, "o", "r", "dev"); err != nil || resp.GetKind() != "go" || rpc.got.GetCommitSha() != fallbackSHA || rpc.got.GetGitBranch() != "" {
		t.Fatalf("%v, %v", rpc.got, err)
	}
	stubAnonymous(t, errors.New("404 Not Found"))
	if _, err := InspectBuild(t.Context(), rpc, "o", "r", "dev"); err != nil || rpc.got.GetCommitSha() != "" || rpc.got.GetGitBranch() != "dev" {
		t.Fatalf("%v, %v", rpc.got, err)
	}
	rpc.err = status.Error(codes.FailedPrecondition, "not connected")
	if _, err := InspectBuild(t.Context(), rpc, "o", "r", "dev"); status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "not connected") || !strings.Contains(err.Error(), "404") {
		t.Fatal(err)
	}
	rpc.err = status.Error(codes.Unimplemented, "old")
	if _, err := InspectBuild(t.Context(), rpc, "o", "r", "dev"); status.Code(err) != codes.Unimplemented {
		t.Fatal(err)
	}
}

func expect(got, want string) error {
	if got != want {
		return errors.New("beklenmeyen " + got)
	}
	return nil
}
