package api

import (
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"time"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

func TestHistoryReturnsHoursAndHostPoints(t *testing.T) {
	srv, db := newUpdateServer(t, &fakeReconciler{})
	mustCreateApp(t, srv, testSpec())
	ctx := t.Context()
	hour := time.Now().Truncate(time.Hour).Unix()
	if err := db.AddTraffic(ctx, testSpec().AppId, hour+10, []store.TrafficHour{
		{Hour: hour - 26*3600, Requests: 99, Covered: 9}, {Hour: hour - 3600, Requests: 7, Errors: 2, Covered: 3600},
	}); err != nil {
		t.Fatal(err)
	}
	cpu := uint64(120)
	for _, at := range []int64{hour - 600, hour - 300} {
		if err := db.AddHostSample(ctx, store.HostSample{At: at, CPUPermille: &cpu}); err != nil {
			t.Fatal(err)
		}
	}
	resp, err := srv.GetHistory(ctx, &kadranv1.GetHistoryRequest{AppId: testSpec().AppId, Hours: 24})
	if err != nil || len(resp.GetTraffic()) != 1 || resp.GetStepSeconds() != 300 || resp.GetAtUnix() < hour {
		t.Fatalf("%v, %v", resp, err)
	}
	if h := resp.GetTraffic()[0]; h.GetHourUnix() != hour-3600 || h.GetRequests() != 7 || h.GetErrors() != 2 || h.GetCoveredSeconds() != 3600 {
		t.Errorf("%v", h)
	}
	// Ölçülemeyen alan tel üzerinde de yok; sıfır değil.
	if p := resp.GetHost(); len(p) != 2 || p[0].GetCpuPermille() != 120 || p[0].MemoryUsedBytes != nil || p[0].NetRxPerSecond != nil {
		t.Errorf("%v", p)
	}
	for hours, step := range map[uint32]int64{0: 300, 168: 1800, 720: 7200} {
		if resp, err := srv.GetHistory(ctx, &kadranv1.GetHistoryRequest{Hours: hours}); err != nil || resp.GetStepSeconds() != step {
			t.Errorf("%d saat: adım %d, %v", hours, resp.GetStepSeconds(), err)
		}
	}
}

func TestHistoryRefusesUnknownAppsAndLongRanges(t *testing.T) {
	srv, _ := newUpdateServer(t, &fakeReconciler{})
	if _, err := srv.GetHistory(t.Context(), &kadranv1.GetHistoryRequest{AppId: "nope"}); status.Code(err) != codes.NotFound {
		t.Error(err)
	}
	if _, err := srv.GetHistory(t.Context(), &kadranv1.GetHistoryRequest{Hours: 721}); status.Code(err) != codes.InvalidArgument {
		t.Error(err)
	}
}
