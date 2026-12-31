package sidecar

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type overviewRPC struct {
	pb.KadranServiceClient
	n, peak atomic.Int32
}

func (f *overviewRPC) ListApps(context.Context, *pb.ListAppsRequest, ...grpc.CallOption) (*pb.ListAppsResponse, error) {
	r := new(pb.ListAppsResponse)
	for _, id := range []string{"blog", "bad", "old", "fresh", "web", "other"} {
		r.Apps = append(r.Apps, &pb.App{Spec: &pb.AppSpec{AppId: id, Env: map[string]string{"SECRET": "SECRET"}}})
	}
	return r, nil
}

func (f *overviewRPC) GetApp(_ context.Context, p *pb.GetAppRequest, _ ...grpc.CallOption) (*pb.GetAppResponse, error) {
	n := f.n.Add(1)
	defer f.n.Add(-1)
	for v := f.peak.Load(); v < n; v = f.peak.Load() {
		if f.peak.CompareAndSwap(v, n) {
			break
		}
	}
	time.Sleep(10 * time.Millisecond)
	id := p.AppId
	if id == "bad" {
		return nil, errors.New("SECRET")
	}
	a := &pb.App{Spec: &pb.AppSpec{AppId: id, BuildArgs: map[string]string{"SECRET": "SECRET"}}, ReleaseCount: 2}
	if id == "other" {
		a.Spec.SleepAfterMinutes, a.AsleepSinceUnix = 30, 1
		a.Spec.PreviewOf, a.Spec.PreviewBranch, a.Spec.GitHost = "blog", "feat/a", "gitlab.com"
	}
	live := "r1"
	r := &pb.GetAppResponse{App: a, ActiveReleaseId: &live}
	if id == "fresh" {
		a.ReleaseCount = 0
		live = ""
		return r, nil
	}
	if id == "old" {
		r.ActiveReleaseId = nil
	}
	// Etkin sürüm, okunan son yayınların dışında.
	if id == "web" {
		live = "r0"
	}
	for _, key := range []string{"r2", "r1"} {
		r.Releases = append(r.Releases, &pb.Release{AppId: id, ReleaseId: key, CommitSha: strings.Repeat("a", 40), StartedAt: timestamppb.Now(), Status: pb.ReleaseStatus_RELEASE_STATUS_BUILT, Detail: "SECRET"})
	}
	r.Releases[0].Status = pb.ReleaseStatus_RELEASE_STATUS_FAILED
	r.Releases = r.Releases[:min(len(r.Releases), int(p.ReleaseLimit))]
	return r, nil
}

func TestOverview(t *testing.T) {
	if _, e := decodeManagement("apps.overview", json.RawMessage(`{"target":"fake@test"}`)); e != nil {
		t.Fatal(e)
	}
	f := new(overviewRPC)
	v, e := appsOverview(context.Background(), f)
	if e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(v)
	a := v.Apps
	if strings.Contains(string(b), "SECRET") || len(a) != 6 || f.peak.Load() > 4 || f.peak.Load() < 2 || a[0].Live.State != "built" || a[0].Last.State != "failed" || a[1].State != "failed" || a[2].State != "unknown" || a[3].State != "never" || a[4].State != "outside_history" || a[4].Live != nil {
		t.Fatal(string(b), f.peak.Load())
	}
	if a[5].SleepAfter != 30 || !a[5].Asleep || a[5].PreviewOf != "blog" || a[5].Host != "gitlab.com" || a[0].Host != "" || a[5].PreviewBranch != "feat/a" || a[0].SleepAfter != 0 || a[0].Asleep {
		t.Fatal("uyku ya da önizleme bilgisi yok:", string(b))
	}
}
