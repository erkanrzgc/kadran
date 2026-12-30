package gitref

import (
	"context"
	"errors"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/githost"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

type inspectRPC struct {
	kadranv1.KadranServiceClient
	got  *kadranv1.InspectBuildRequest
	err  error
	host string
}

func (f *inspectRPC) InspectBuild(_ context.Context, in *kadranv1.InspectBuildRequest, _ ...grpc.CallOption) (*kadranv1.InspectBuildResponse, error) {
	f.got = in
	if f.err != nil {
		return nil, f.err
	}
	return &kadranv1.InspectBuildResponse{Kind: "go", GitHost: f.host}, nil
}

func TestInspectBuildSendsTheCommitOrTheBranch(t *testing.T) {
	rpc := &inspectRPC{}
	repo := githost.Repo{Host: "github.com", Owner: "o", Name: "r"}
	stubAnonymous(t, nil)
	resolveBranch = func(_ context.Context, host, owner, repo, branch string) (string, error) {
		return fallbackSHA, errors.Join(expect(host, "github.com"), expect(owner+"/"+repo, "o/r"), expect(branch, "dev"))
	}
	if resp, err := InspectBuild(t.Context(), rpc, repo, "dev"); err != nil || resp.GetKind() != "go" || rpc.got.GetCommitSha() != fallbackSHA || rpc.got.GetGitBranch() != "" {
		t.Fatalf("%v, %v", rpc.got, err)
	}
	stubAnonymous(t, errors.New("404 Not Found"))
	if _, err := InspectBuild(t.Context(), rpc, repo, "dev"); err != nil || rpc.got.GetCommitSha() != "" || rpc.got.GetGitBranch() != "dev" {
		t.Fatalf("%v, %v", rpc.got, err)
	}
	rpc.err = status.Error(codes.FailedPrecondition, "not connected")
	if _, err := InspectBuild(t.Context(), rpc, repo, "dev"); status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "not connected") || !strings.Contains(err.Error(), "404") {
		t.Fatal(err)
	}
	rpc.err = status.Error(codes.Unimplemented, "old")
	if _, err := InspectBuild(t.Context(), rpc, repo, "dev"); status.Code(err) != codes.Unimplemented {
		t.Fatal(err)
	}
}

// Eski sunucu siteyi bilmez: aynı adlı GitHub deposunun yanıtı kabul edilmez.
func TestInspectBuildRefusesAnAnswerAboutAnotherHost(t *testing.T) {
	stubAnonymous(t, nil)
	resolveBranch = func(context.Context, string, string, string, string) (string, error) { return fallbackSHA, nil }
	repo := githost.Repo{Host: githost.GitLab, Owner: "o", Name: "r"}
	for host, want := range map[string]codes.Code{"": codes.Unimplemented, githost.GitLab: codes.OK} {
		rpc := &inspectRPC{host: host}
		if _, err := InspectBuild(t.Context(), rpc, repo, "dev"); status.Code(err) != want || rpc.got.GetGitHost() != githost.GitLab {
			t.Errorf("answer about %q: %v", host, err)
		}
	}
}

func expect(got, want string) error {
	if got != want {
		return errors.New("beklenmeyen " + got)
	}
	return nil
}
