//go:build windows && !smoke

package main

import (
	"context"

	"github.com/erkanrzgc/kadran/desktop/internal/bridge"
	"github.com/erkanrzgc/kadran/desktop/internal/vercel"
)

type siteReader struct{}

func newVercel() bridge.VercelReader { return siteReader{} }

func (siteReader) Installed() bool { _, e := vercel.Find(); return e == nil }
func (siteReader) Projects(ctx context.Context) (vercel.ProjectList, error) {
	return vercel.Projects(ctx)
}
func (siteReader) Deployments(ctx context.Context, name string) ([]vercel.Deployment, error) {
	return vercel.ProductionHistory(ctx, name)
}

func (siteReader) Redeploy(ctx context.Context, id string) error { return vercel.Redeploy(ctx, id) }
func (siteReader) Rollback(ctx context.Context, id string) error { return vercel.Rollback(ctx, id) }

func (siteReader) Promote(ctx context.Context, id string) error { return vercel.Promote(ctx, id) }
