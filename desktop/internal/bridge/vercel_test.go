package bridge

import (
	"context"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/desktop/internal/vercel"
)

type fakeSites struct{ started chan struct{} }

func (fakeSites) Installed() bool { return true }
func (fakeSites) Projects(context.Context) (vercel.ProjectList, error) {
	return vercel.ProjectList{Projects: []vercel.Project{{Name: "a.b", Address: "example.org"}, {Name: "bad", Address: "evil.org/path"}}}, nil
}
func (f fakeSites) Deployments(ctx context.Context, name string) ([]vercel.Deployment, error) {
	close(f.started)
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		return nil, vercel.ErrTimeout
	}
	return []vercel.Deployment{}, nil
}
func TestVercel(t *testing.T) {
	hs := newHarness(t, true)
	b := hs.b
	f := fakeSites{make(chan struct{})}
	b.deps.Vercel = f
	if !b.VercelInstalled() {
		t.Fatal()
	}
	if _, e := b.VercelProjects(); e != nil {
		t.Fatal(e)
	}
	for _, n := range []string{"https://example.org", "other", "bad"} {
		if b.OpenVercel(n) == nil {
			t.Fatal(n)
		}
	}
	if b.OpenVercel("a.b") != nil || len(hs.h.opened) != 1 || hs.h.opened[0] != "https://example.org" {
		t.Fatal(hs.h.opened)
	}
	if _, e := b.VercelDeployments("unknown"); e != vercel.ErrInvalidName {
		t.Fatal(e)
	}
	done := make(chan error, 1)
	go func() { _, e := b.VercelDeployments("a.b"); done <- e }()
	select {
	case <-f.started:
	case <-time.After(2 * time.Second):
		t.Fatal("start")
	}
	b.CancelVercel()
	if <-done != vercel.ErrCancelled || b.OpenVercel("a.b") == nil {
		t.Fatal("late")
	}
}

type delayedSites struct {
	fakeSites
	calls int
	ready chan struct{}
}

func (f *delayedSites) Projects(ctx context.Context) (vercel.ProjectList, error) {
	f.calls++
	if f.calls == 1 {
		close(f.ready)
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
			return vercel.ProjectList{}, vercel.ErrTimeout
		}
	}
	return f.fakeSites.Projects(ctx)
}

func TestRefreshVercel(t *testing.T) {
	f := &delayedSites{ready: make(chan struct{})}
	b := New(Deps{Vercel: f})
	done := make(chan error, 1)
	go func() { _, e := b.VercelProjects(); done <- e }()
	select {
	case <-f.ready:
	case <-time.After(2 * time.Second):
		t.Fatal("start")
	}
	if _, e := b.VercelProjects(); e != nil {
		t.Fatal(e)
	}
	if e := <-done; e != vercel.ErrCancelled {
		t.Fatal(e)
	}
}
