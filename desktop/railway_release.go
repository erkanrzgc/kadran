//go:build windows && !smoke

package main

import (
	"context"

	"github.com/erkanrzgc/kadran/desktop/internal/bridge"
	"github.com/erkanrzgc/kadran/desktop/internal/railway"
)

type railwayClient struct{}

func newRailway() bridge.RailwayClient { return railwayClient{} }

func (railwayClient) Installed() bool { _, e := railway.Find(); return e == nil }
func (railwayClient) Services(ctx context.Context) (railway.ServiceList, error) {
	return railway.Services(ctx)
}
func (railwayClient) Current(ctx context.Context, s railway.Service) (railway.Service, error) {
	return railway.Current(ctx, s)
}
func (railwayClient) Deployments(ctx context.Context, ref railway.Ref) ([]railway.Deployment, error) {
	return railway.Deployments(ctx, ref)
}
func (railwayClient) Logs(ctx context.Context, ref railway.Ref) ([]railway.LogLine, error) {
	return railway.Logs(ctx, ref)
}
func (railwayClient) DeployLatest(ctx context.Context, ref railway.Ref) error {
	return railway.DeployLatest(ctx, ref)
}
func (railwayClient) Restart(ctx context.Context, ref railway.Ref) error {
	return railway.Restart(ctx, ref)
}
