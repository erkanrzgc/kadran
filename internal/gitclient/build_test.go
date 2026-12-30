package gitclient

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/autobuild"
	"github.com/erkanrzgc/kadran/internal/githost"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

type buildRPC struct {
	kadranv1.GitAdminServiceClient
	got  *kadranv1.StageBuildRequest
	resp *kadranv1.StageBuildResponse
	err  error
}

func (r *buildRPC) StageBuild(ctx context.Context, req *kadranv1.StageBuildRequest, _ ...grpc.CallOption) (*kadranv1.StageBuildResponse, error) {
	if _, ok := ctx.Deadline(); !ok {
		return nil, errors.New("süre sınırı yok")
	}
	r.got = req
	return r.resp, r.err
}

func TestStageBuild(t *testing.T) {
	rpc := &buildRPC{resp: &kadranv1.StageBuildResponse{Kind: "node", Start: "npm start", DockerfilePath: "p"}}
	c := &Client{rpc: rpc}
	opts := autobuild.Options{Kind: "node", Start: "x", Port: 81, BuildArgs: []string{"A"}}
	got, err := c.StageBuild(t.Context(), testRepo, "s", opts)
	if err != nil || got != (autobuild.Staged{Kind: "node", Start: "npm start", Path: "p"}) {
		t.Fatalf("%+v, %v", got, err)
	}
	if q := rpc.got; q.GetHost() != githost.GitLab || q.GetOwner() != "o" || q.GetRepo() != "r" || q.GetCommitSha() != "s" || q.GetKind() != "node" || q.GetStart() != "x" || q.GetPort() != 81 || !slices.Equal(q.GetBuildArgs(), []string{"A"}) {
		t.Errorf("istek %v", q)
	}

	rpc.resp = &kadranv1.StageBuildResponse{Problem: "link", ProblemPaths: []string{"a/b"}}
	var p autobuild.Problem
	if _, err := c.StageBuild(t.Context(), testRepo, "s", opts); !errors.As(err, &p) || !strings.Contains(p.Error(), `"a/b"`) {
		t.Errorf("neden: %v", err)
	}
	rpc.err = status.Error(codes.Unimplemented, "GIZLI")
	if _, err := c.StageBuild(t.Context(), testRepo, "s", opts); status.Code(err) != codes.FailedPrecondition || strings.Contains(err.Error(), "GIZLI") {
		t.Errorf("eski kadran-git: %v", err)
	}
}
