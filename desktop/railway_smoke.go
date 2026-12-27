//go:build windows && smoke

package main

import (
	"context"
	"sync/atomic"

	"github.com/erkanrzgc/kadran/desktop/internal/bridge"
	"github.com/erkanrzgc/kadran/desktop/internal/railway"
)

// railwayClient, sahte hesap: Deploy latest yeni bir yayın üretir.
type railwayClient struct{ deployed atomic.Bool }

func newRailway() bridge.RailwayClient { return &railwayClient{} }

var demoRef = railway.Ref{Project: "shop", Environment: "production", Service: "web"}

func (*railwayClient) Installed() bool { return true }

func (c *railwayClient) service() railway.Service {
	s := railway.Service{Key: "shop/production/web", Ref: demoRef, Name: "web", Project: "shop", Environment: "production",
		Address: "web.example.org", State: "SUCCESS", DeployedAt: 1770000000000, DeploymentID: "old"}
	if c.deployed.Load() {
		s.State, s.DeployedAt, s.DeploymentID = "BUILDING", 1780000000000, "new"
	}
	return s
}

func (c *railwayClient) Services(context.Context) (railway.ServiceList, error) {
	return railway.ServiceList{Services: []railway.Service{c.service(),
		{Key: "shop/production/worker", Name: "worker", Project: "shop", Environment: "production", State: "CRASHED", DeployedAt: 1760000000000}}}, nil
}

func (c *railwayClient) Current(_ context.Context, known railway.Service) (railway.Service, error) {
	if known.Ref != demoRef {
		return railway.Service{}, railway.ErrStale
	}
	return c.service(), nil
}

func (*railwayClient) Deployments(context.Context, railway.Ref) ([]railway.Deployment, error) {
	return []railway.Deployment{
		{ID: "old", State: "SUCCESS", CreatedAt: 1770000000000, CommitMessage: "Add checkout"},
		{ID: "older", State: "FAILED", CreatedAt: 1760000000000, CommitMessage: "First draft"},
	}, nil
}

func (*railwayClient) Logs(context.Context, railway.Ref) ([]railway.LogLine, error) {
	return []railway.LogLine{{At: 1770000000000, Message: "listening on 3000"}, {At: 1770000001000, Message: "request completed"}}, nil
}

func (c *railwayClient) DeployLatest(context.Context, railway.Ref) error {
	c.deployed.Store(true)
	return nil
}

func (*railwayClient) Restart(context.Context, railway.Ref) error { return nil }
