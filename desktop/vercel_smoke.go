//go:build windows && smoke

package main

import (
	"context"

	"github.com/erkanrzgc/kadran/desktop/internal/bridge"
	"github.com/erkanrzgc/kadran/desktop/internal/vercel"
)

type siteReader struct{}

func newVercel() bridge.VercelReader { return siteReader{} }

func (siteReader) Installed() bool { return true }
func (siteReader) Projects(context.Context) (vercel.ProjectList, error) {
	return vercel.ProjectList{Incomplete: true, Projects: []vercel.Project{
		{ID: "prj_demo", Name: "demo.site", Address: "demo.example.org", Production: &sampleSite},
		{ID: "prj_empty", Name: "empty"},
	}}, nil
}

var sampleSite = vercel.Deployment{ID: "dpl_demo", State: "READY", CreatedAt: 1780000000000, CommitMessage: "Update landing page"}

func (siteReader) Deployments(context.Context, string) ([]vercel.Deployment, error) {
	return []vercel.Deployment{sampleSite, {ID: "dpl_old", State: "ERROR", CreatedAt: 1770000000000, CommitMessage: "First draft"}}, nil
}
