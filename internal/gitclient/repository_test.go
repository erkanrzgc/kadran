package gitclient

import (
	"context"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/githost"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var testRepo = githost.Repo{Host: githost.GitLab, Owner: "o", Name: "r"}

type repoRPC struct {
	kadranv1.GitAdminServiceClient
	t   *testing.T
	id  int64
	err error
}

func (r repoRPC) GetRepositoryID(ctx context.Context, req *kadranv1.GetRepositoryIDRequest, _ ...grpc.CallOption) (*kadranv1.GetRepositoryIDResponse, error) {
	if d, ok := ctx.Deadline(); !ok || time.Until(d) > resolveTimeout || req.GetHost() != githost.GitLab || req.GetOwner() != "o" || req.GetRepo() != "r" {
		r.t.Fatal(d, req)
	}
	return &kadranv1.GetRepositoryIDResponse{RepositoryId: r.id}, r.err
}

func TestRepositoryID(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   int64
		err  error
		want codes.Code
	}{
		{"ok", 42, nil, codes.OK},
		{"zero", 0, nil, codes.Internal},
		{"negative", -1, nil, codes.Internal},
		{"old", 0, status.Error(codes.Unimplemented, "old"), codes.FailedPrecondition},
		{"quota", 0, status.Error(codes.ResourceExhausted, "limit"), codes.ResourceExhausted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Client{rpc: repoRPC{t: t, id: tc.id, err: tc.err}}
			id, err := c.RepositoryID(t.Context(), testRepo)
			if status.Code(err) != tc.want || err == nil && id != tc.id || err != nil && id != 0 {
				t.Fatal(id, err)
			}
		})
	}
}

func (r repoRPC) ListBranches(ctx context.Context, req *kadranv1.ListBranchesRequest, _ ...grpc.CallOption) (*kadranv1.ListBranchesResponse, error) {
	if _, ok := ctx.Deadline(); !ok || req.Host != githost.GitLab || req.Owner != "o" || req.Repo != "r" {
		r.t.Fatal(req)
	}
	return nil, r.err
}
func TestListBranchesMapsErrors(t *testing.T) {
	c := &Client{rpc: repoRPC{t: t, err: status.Error(codes.ResourceExhausted, "secret")}}
	if _, err := c.ListBranches(t.Context(), testRepo); status.Code(err) != codes.ResourceExhausted || status.Convert(err).Message() == "secret" {
		t.Fatal(err)
	}
}
