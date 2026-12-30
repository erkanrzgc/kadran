package cli

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/client"
	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

type timedRollback struct {
	*fakeRedirectRPC
	remaining time.Duration
}

func (r *timedRollback) Rollback(ctx context.Context, _ *v1.RollbackRequest, _ ...grpc.CallOption) (*v1.RollbackResponse, error) {
	end, _ := ctx.Deadline()
	r.remaining = time.Until(end)
	return &v1.RollbackResponse{}, nil
}

func TestLongRollback(t *testing.T) {
	rpc := &timedRollback{fakeRedirectRPC: &fakeRedirectRPC{show: &v1.AppSpec{StartSeconds: proto.Uint32(900), StopFirst: proto.Bool(true)}}}
	c, _, errs := redirectCLI(rightDNS, rpc.fakeRedirectRPC)
	c.dial = func(context.Context, string) (*client.Client, *v1.PingResponse, error) {
		return client.NewWithRPC(rpc), nil, nil
	}
	if c.runRollback(t.Context(), []string{"web", "a@203.0.113.10"}) != ExitOK || rpc.remaining < 30*time.Minute {
		t.Fatalf("%v %s", rpc.remaining, errs)
	}
}
