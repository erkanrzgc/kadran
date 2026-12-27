package bridge

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/desktop/internal/railway"
)

type fakeRailway struct {
	service railway.Service
	fresh   railway.Service
	later   *railway.Service // onaydan sonraki okuma
	reads   int
	calls   []string
}

func (f *fakeRailway) Installed() bool { return true }
func (f *fakeRailway) Services(context.Context) (railway.ServiceList, error) {
	return railway.ServiceList{Services: []railway.Service{f.service, {Key: "bare", Name: "bare"}}}, nil
}
func (f *fakeRailway) Current(context.Context, railway.Service) (railway.Service, error) {
	f.reads++
	if f.later != nil && f.reads > 1 {
		return *f.later, nil
	}
	return f.fresh, nil
}
func (f *fakeRailway) Deployments(ctx context.Context, _ railway.Ref) ([]railway.Deployment, error) {
	return []railway.Deployment{}, ctx.Err()
}
func (f *fakeRailway) Logs(ctx context.Context, _ railway.Ref) ([]railway.LogLine, error) {
	return []railway.LogLine{}, ctx.Err()
}
func (f *fakeRailway) DeployLatest(_ context.Context, ref railway.Ref) error {
	f.calls = append(f.calls, "deploy "+ref.Service)
	return nil
}
func (f *fakeRailway) Restart(_ context.Context, ref railway.Ref) error {
	f.calls = append(f.calls, "restart "+ref.Service)
	return nil
}

func railwayHarness(t *testing.T, accept bool) (*harness, *fakeRailway) {
	t.Helper()
	hs := newHarness(t, accept)
	web := railway.Service{Key: "k", Name: "web", Project: "shop", Environment: "production", Address: "web.example.org",
		DeploymentID: "d1", Ref: railway.Ref{Project: "p", Environment: "e", Service: "s"}}
	f := &fakeRailway{service: web, fresh: web}
	hs.b.deps.Railway = f
	if _, e := hs.b.RailwayServices(1); e != nil {
		t.Fatal(e)
	}
	return hs, f
}

func TestRailwayOperationsAskFirst(t *testing.T) {
	hs, f := railwayHarness(t, true)
	for _, run := range []func(string) (bool, error){hs.b.RailwayDeploy, hs.b.RailwayRestart} {
		if ok, e := run("k"); !ok || e != nil {
			t.Fatal(ok, e)
		}
	}
	if strings.Join(f.calls, ",") != "deploy s,restart s" || len(hs.h.boxes) != 2 {
		t.Fatal(f.calls, hs.h.boxes)
	}
	for _, box := range hs.h.boxes {
		if !strings.Contains(box.Message, "web") || !strings.Contains(box.Detail, "shop · production") {
			t.Fatal(box)
		}
	}
	hs, f = railwayHarness(t, false)
	if ok, e := hs.b.RailwayDeploy("k"); ok || e != nil || len(f.calls) != 0 {
		t.Fatal("ran without approval", ok, e, f.calls)
	}
}

func TestRailwayRefusesWhatWasNotShown(t *testing.T) {
	hs, f := railwayHarness(t, true)
	if _, e := hs.b.RailwayDeploy("other"); !errors.Is(e, railway.ErrInvalid) {
		t.Fatal(e)
	}
	if _, e := hs.b.RailwayRestart("bare"); !errors.Is(e, railway.ErrStale) {
		t.Fatal(e)
	}
	f.fresh.DeploymentID = "d2"
	if _, e := hs.b.RailwayDeploy("k"); !errors.Is(e, railway.ErrStale) {
		t.Fatal(e)
	}
	if len(f.calls) != 0 || len(hs.h.boxes) != 0 {
		t.Fatal(f.calls, hs.h.boxes)
	}
}

func TestRailwayRefusesChangesAroundTheQuestion(t *testing.T) {
	hs, f := railwayHarness(t, true)
	f.fresh.Environment = "renamed"
	if _, e := hs.b.RailwayRestart("k"); !errors.Is(e, railway.ErrStale) || len(hs.h.boxes) != 0 {
		t.Fatal("renamed environment", e, hs.h.boxes)
	}
	hs, f = railwayHarness(t, true)
	next := f.fresh
	next.DeploymentID = "d2"
	f.later = &next
	if _, e := hs.b.RailwayRestart("k"); !errors.Is(e, railway.ErrStale) || len(hs.h.boxes) != 1 || len(f.calls) != 0 {
		t.Fatal("deployed while the question was open", e, hs.h.boxes, f.calls)
	}
}

func TestRailwayPage(t *testing.T) {
	hs, _ := railwayHarness(t, true)
	if e := hs.b.OpenRailway("k"); e != nil || len(hs.h.opened) != 1 || hs.h.opened[0] != "https://web.example.org" {
		t.Fatal(e, hs.h.opened)
	}
	if e := hs.b.OpenRailway("bare"); e == nil {
		t.Fatal("opened an empty address")
	}
	if _, e := hs.b.RailwayLogs("k"); e != nil {
		t.Fatal(e)
	}
	if _, e := hs.b.RailwayServices(1); !errors.Is(e, railway.ErrCancelled) {
		t.Fatal("old request replaced the page", e)
	}
	hs.b.CancelRailway(1)
	if _, e := hs.b.RailwayDeployments("k"); !errors.Is(e, railway.ErrInvalid) {
		t.Fatal(e)
	}
}
