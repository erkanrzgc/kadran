package bridge

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/desktop/internal/vercel"
)

type fakeSites struct{ started chan struct{} }

func (fakeSites) Redeploy(context.Context, string) error { return vercel.ErrFailed }
func (fakeSites) Rollback(context.Context, string) error { return vercel.ErrFailed }
func (fakeSites) Installed() bool                        { return true }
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
	if _, e := b.VercelProjects(1); e != nil {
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
	if _, e := b.VercelDeployments("unknown"); !errors.Is(e, vercel.ErrInvalidName) {
		t.Fatal(e)
	}
	done := make(chan error, 1)
	go func() { _, e := b.VercelDeployments("a.b"); done <- e }()
	select {
	case <-f.started:
	case <-time.After(2 * time.Second):
		t.Fatal("start")
	}
	b.CancelVercel(1)
	if !errors.Is(<-done, vercel.ErrCancelled) || b.OpenVercel("a.b") == nil {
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
	go func() { _, e := b.VercelProjects(1); done <- e }()
	select {
	case <-f.ready:
	case <-time.After(2 * time.Second):
		t.Fatal("start")
	}
	if _, e := b.VercelProjects(2); e != nil {
		t.Fatal(e)
	}
	b.CancelVercel(1)
	if _, e := b.VercelProjects(1); !errors.Is(e, vercel.ErrCancelled) {
		t.Fatal(e)
	}
	if b.sites.ctx.Err() != nil {
		t.Fatal("late cancel")
	}
	if e := <-done; !errors.Is(e, vercel.ErrCancelled) {
		t.Fatal(e)
	}
}

type writeSites struct {
	fakeSites
	flag    *bool
	rows    []vercel.Deployment
	old     vercel.Deployment
	current string
	ran     string
}

func (f *writeSites) Projects(context.Context) (vercel.ProjectList, error) {
	return vercel.ProjectList{Projects: []vercel.Project{{AutoAssignCustomDomains: f.flag, ID: "prj_x", Name: "demo", Address: "demo.org", Production: &vercel.Deployment{ID: f.current, CreatedAt: 2000}}}}, nil
}
func (f *writeSites) Deployments(context.Context, string) ([]vercel.Deployment, error) {
	if f.rows != nil {
		return f.rows, nil
	}
	return []vercel.Deployment{f.old}, nil
}
func (f *writeSites) Redeploy(ctx context.Context, id string) error {
	f.ran = "new " + id
	return ctx.Err()
}
func (f *writeSites) Rollback(ctx context.Context, id string) error {
	f.ran = "old " + id
	return ctx.Err()
}
func TestWriteSites(t *testing.T) {
	hs := newHarness(t, false)
	b := hs.b
	f := &writeSites{current: "dpl_now", old: vercel.Deployment{ID: "dpl_old", RollbackEligible: true, CreatedAt: 1000, CommitMessage: "line\x00\u202e\nspoof"}}
	b.deps.Vercel = f
	if _, e := b.VercelProjects(1); e != nil {
		t.Fatal(e)
	}
	reject := func(id string) {
		t.Helper()
		if _, e := b.VercelRollback("demo", id); e == nil || hs.h.boxCount() != 0 {
			t.Fatal(id, e)
		}
	}
	reject("dpl_old")
	if _, e := b.VercelDeployments("demo"); e != nil {
		t.Fatal(e)
	}
	reject("dpl_other")
	b.dialogOpen = true
	if _, e := b.VercelRedeploy("demo"); e == nil || hs.h.boxCount() != 0 {
		t.Fatal(e)
	}
	b.dialogOpen = false
	reject("")
	f.old.RollbackEligible = false
	reject("dpl_old")
	f.old.RollbackEligible = true
	f.current = "dpl_changed"
	if _, e := b.VercelRedeploy("demo"); e == nil || hs.h.boxCount() != 0 {
		t.Fatal(e)
	}
	f.current = "dpl_now"
	if ok, e := b.VercelRollback("demo", "dpl_old"); ok || e != nil || f.ran != "" {
		t.Fatal(ok, e, f.ran)
	}
	box := hs.h.boxes[0]
	if !strings.Contains(box.Message, "pushes") || !strings.Contains(box.Detail, time.UnixMilli(1000).Format("2006-01-02 15:04")) || !strings.HasSuffix(box.Detail, "dpl_old") {
		t.Fatal(box)
	}
	if strings.ContainsAny(box.Detail, "\x00\u202e") || strings.Contains(box.Detail, "\nspoof") || !strings.Contains(box.Detail, "line") || !strings.Contains(box.Detail, "demo.org") {
		t.Fatal(box)
	}
	hs.h.answer = true
	if ok, e := b.VercelRollback("demo", "dpl_old"); !ok || e != nil || f.ran != "old dpl_old" {
		t.Fatal(ok, e, f.ran)
	}
	hs.h.shown = make(chan struct{}, 1)
	hs.h.hold = make(chan struct{})
	done := make(chan error, 1)
	go func() { _, e := b.VercelRedeploy("demo"); done <- e }()
	select {
	case <-hs.h.shown:
	case <-time.After(time.Second):
		t.Fatal("confirm")
	}
	if _, e := b.VercelRollback("demo", "dpl_old"); e == nil || !strings.Contains(e.Error(), "already running") {
		t.Fatal(e)
	}
	b.CancelVercel(1)
	close(hs.h.hold)
	if e := <-done; e != nil || f.ran != "new dpl_now" {
		t.Fatal(e, f.ran)
	}
}

func (fakeSites) Promote(context.Context, string) error { return vercel.ErrFailed }
func (f *writeSites) Promote(ctx context.Context, id string) error {
	f.ran = "live " + id
	return ctx.Err()
}
func TestPromote(t *testing.T) {
	hs := newHarness(t, false)
	b := hs.b
	f := &writeSites{current: "dpl_now", flag: new(bool)}
	b.deps.Vercel = f
	if _, e := b.VercelProjects(1); e != nil {
		t.Fatal(e)
	}
	latest := vercel.Deployment{ID: "dpl_new", CreatedAt: 4000, State: "READY"}
	other := latest
	other.ID = "dpl_other"
	f.rows = []vercel.Deployment{other, latest}
	reject := func() {
		t.Helper()
		if _, e := b.VercelPromote("demo"); !errors.Is(e, vercel.ErrStale) || hs.h.boxCount() != 0 {
			t.Fatal(e)
		}
	}
	reject()
	f.rows = []vercel.Deployment{}
	reject()
	other.CreatedAt = 3000
	f.rows = []vercel.Deployment{{ID: "dpl_build", State: "BUILDING", CreatedAt: 5000}, latest, other}
	f.flag = nil
	reject()
	f.flag = new(true)
	reject()
	f.flag = new(bool)
	if ok, e := b.VercelPromote("demo"); ok || e != nil || f.ran != "" || hs.h.boxCount() != 1 {
		t.Fatal(ok, e, f.ran)
	}
	box := hs.h.boxes[0]
	if !strings.Contains(box.Message, "again") || !strings.HasSuffix(box.Detail, "dpl_new") {
		t.Fatal(box)
	}
	hs.h.answer = true
	f.rows[1].ID = "dpl_fresh"
	if ok, e := b.VercelPromote("demo"); !ok || e != nil || f.ran != "live dpl_fresh" {
		t.Fatal(ok, e, f.ran)
	}
}
