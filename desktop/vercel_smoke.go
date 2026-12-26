//go:build windows && smoke

package main

import (
	"context"
	"sync/atomic"

	"github.com/erkanrzgc/kadran/desktop/internal/bridge"
	"github.com/erkanrzgc/kadran/desktop/internal/vercel"
)

type siteReader struct{ paused atomic.Bool }

func newVercel() bridge.VercelReader { return &siteReader{} }

func (s *siteReader) Installed() bool { return true }
func (s *siteReader) Projects(context.Context) (vercel.ProjectList, error) {
	auto := !s.paused.Load()
	live := sampleSite
	if !auto {
		live = previousSite
	}
	return vercel.ProjectList{Incomplete: true, Projects: []vercel.Project{
		{ID: "prj_demo", Name: "demo.site", Address: "demo.example.org", Production: &live, AutoAssignCustomDomains: &auto},
		{ID: "prj_empty", Name: "empty"},
	}}, nil
}

var previousSite = vercel.Deployment{ID: "dpl_previous", State: "READY", CreatedAt: 1760000000000, CommitMessage: "Previous release"}
var sampleSite = vercel.Deployment{ID: "dpl_demo", State: "READY", CreatedAt: 1780000000000, CommitMessage: "Update landing page"}

func (s *siteReader) Deployments(_ context.Context, name string) ([]vercel.Deployment, error) {
	if name != "demo.site" {
		return []vercel.Deployment{}, nil
	}
	previous := previousSite
	previous.RollbackEligible = !s.paused.Load()
	return []vercel.Deployment{sampleSite, {ID: "dpl_old", State: "ERROR", CreatedAt: 1770000000000, CommitMessage: "First draft"}, previous}, nil
}

func (s *siteReader) Redeploy(_ context.Context, id string) error {
	if id != "dpl_demo" {
		return vercel.ErrStale
	}
	return nil
}
func (s *siteReader) Rollback(_ context.Context, id string) error {
	if id != "dpl_previous" || !s.paused.CompareAndSwap(false, true) {
		return vercel.ErrStale
	}
	return nil
}

func (s *siteReader) Promote(_ context.Context, id string) error {
	if id != "dpl_demo" || !s.paused.CompareAndSwap(true, false) {
		return vercel.ErrStale
	}
	return nil
}
