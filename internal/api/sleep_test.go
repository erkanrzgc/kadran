package api

import (
	"context"
	"testing"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestSleepSetting(t *testing.T) {
	srv, _ := newUpdateServer(t, &fakeReconciler{})
	spec := testSpec()
	spec.Domain = ""
	mustCreateApp(t, srv, spec)
	req := &kadranv1.UpdateAppRequest{AppId: "blog", SleepAfterMinutes: u32p(30)}
	if _, err := srv.UpdateApp(t.Context(), req); status.Code(err) != codes.InvalidArgument {
		t.Fatal(err)
	}
	req.Domain = strp("web.example.org")
	for _, n := range []uint32{4, 10081} {
		req.SleepAfterMinutes = u32p(n)
		if _, err := srv.UpdateApp(t.Context(), req); status.Code(err) != codes.InvalidArgument {
			t.Fatal(err)
		}
	}
	for _, n := range []uint32{5, 10080, 0} {
		req.SleepAfterMinutes = u32p(n)
		update(t, srv, req)
		if got := mustGetSpec(t, srv, "blog").GetSleepAfterMinutes(); got != n {
			t.Fatal(got)
		}
	}
}

func TestDisableSleepWakes(t *testing.T) {
	srv, db := newUpdateServer(t, &fakeReconciler{})
	spec := testSpec()
	spec.Domain = "web.example.org"
	spec.SleepAfterMinutes = 5
	mustCreateApp(t, srv, spec)
	if err := db.SetAsleep(t.Context(), "blog", 99); err != nil {
		t.Fatal(err)
	}
	got, err := srv.GetApp(t.Context(), &kadranv1.GetAppRequest{AppId: "blog"})
	if err != nil || got.App.GetAsleepSinceUnix() != 99 {
		t.Fatal(got, err)
	}
	called := false
	srv.wake = func(ctx context.Context, id string) error { called = true; return db.SetAsleep(ctx, id, 0) }
	resp := update(t, srv, &kadranv1.UpdateAppRequest{AppId: "blog", SleepAfterMinutes: u32p(0)})
	if !called || resp.App.GetAsleepSinceUnix() != 0 {
		t.Fatal(resp)
	}
}

func TestSleepDeployAndRollback(t *testing.T) {
	srv := newRollbackServer(t, &fakeRollout{})
	deployN(t, srv, 1)
	for _, rollback := range []bool{false, true} {
		if err := srv.store.SetAsleep(t.Context(), "blog", 100); err != nil {
			t.Fatal(err)
		}
		if rollback {
			if _, err := srv.Rollback(t.Context(), &kadranv1.RollbackRequest{AppId: "blog"}); err != nil {
				t.Fatal(err)
			}
		} else {
			deployN(t, srv, 1)
		}
		d, err := srv.store.ActiveDeployment(t.Context(), "blog")
		if err != nil || d.AsleepSince != 0 {
			t.Fatal(d, err)
		}
	}
}

func TestSleepUpdateCopiesRequest(t *testing.T) {
	req := &kadranv1.UpdateAppRequest{SleepAfterMinutes: u32p(30)}
	u := updateFromProto(req)
	*req.SleepAfterMinutes = 0
	if *u.SleepAfterMinutes != 30 {
		t.Fatal("istekle aynı gösterici")
	}
}
