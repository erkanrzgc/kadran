package sidecar

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/erkanrzgc/kadran/internal/client"
	"io"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/erkanrzgc/kadran/internal/imageapp"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/registry/registrytest"
)

type imageRPC struct {
	kadranv1.KadranServiceClient
	created  *kadranv1.AppSpec
	deployed *kadranv1.DeployRequest
	arch     string
	err      error
}

func (f *imageRPC) GetSystemInfo(context.Context, *kadranv1.GetSystemInfoRequest, ...grpc.CallOption) (*kadranv1.GetSystemInfoResponse, error) {
	return &kadranv1.GetSystemInfoResponse{Host: &kadranv1.HostInfo{Architecture: f.arch}}, nil
}

func (f *imageRPC) CreateApp(_ context.Context, in *kadranv1.CreateAppRequest, _ ...grpc.CallOption) (*kadranv1.CreateAppResponse, error) {
	f.created = in.GetSpec()
	return &kadranv1.CreateAppResponse{App: &kadranv1.App{Spec: in.GetSpec()}}, f.err
}

func (f *imageRPC) Deploy(_ context.Context, in *kadranv1.DeployRequest, _ ...grpc.CallOption) (grpc.ServerStreamingClient[kadranv1.DeployResponse], error) {
	f.deployed = in
	return &deployEvents{events: []*kadranv1.DeployResponse{
		{Event: &kadranv1.DeployResponse_Accepted{Accepted: &kadranv1.DeployAccepted{ReleaseId: "r1"}}},
		{Event: &kadranv1.DeployResponse_Succeeded{Succeeded: &kadranv1.DeploySucceeded{ReleaseId: "r1", ImageId: "sha256:abc"}}},
	}}, nil
}

type deployEvents struct {
	grpc.ClientStream
	events []*kadranv1.DeployResponse
}

func (s *deployEvents) Recv() (*kadranv1.DeployResponse, error) {
	if len(s.events) == 0 {
		return nil, io.EOF
	}
	next := s.events[0]
	s.events = s.events[1:]
	return next, nil
}

const declaresData = `{"User":"1000","ExposedPorts":{"3000/tcp":{}},"Volumes":{"/data":{}}}`

func TestDesktopCreatesFromAnImage(t *testing.T) {
	reg, _ := registrytest.New(t, declaresData)
	d := New(Deps{Registry: reg})
	defer d.Close()
	rpc := &imageRPC{arch: "x86_64"}
	out, err := d.createFromImage(t.Context(), rpc, &kadranv1.AppSpec{AppId: "web", Image: "ghcr.io/ben/web:1"})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(out)
	var got struct {
		App struct {
			Spec struct {
				Image string `json:"image"`
				Port  uint32 `json:"container_port"`
			} `json:"spec"`
		} `json:"app"`
		Volumes string `json:"volume_detail"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.App.Spec.Image != "ghcr.io/ben/web:1" || got.App.Spec.Port != 3000 || !strings.Contains(got.Volumes, "/data") {
		t.Errorf("yanıt: %s", body)
	}
	// Disk bağlıysa uyarı yok.
	out, err = d.createFromImage(t.Context(), rpc, &kadranv1.AppSpec{AppId: "web", Image: "ghcr.io/ben/web:1", ContainerPort: 81,
		Volumes: []*kadranv1.AppVolume{{Name: "data", MountPath: "/data"}}})
	if body, _ = json.Marshal(out); err != nil || strings.Contains(string(body), "volume_detail") || rpc.created.GetContainerPort() != 81 {
		t.Errorf("%v: %s", err, body)
	}
}

func TestDesktopImageStopsBeforeTheServer(t *testing.T) {
	for name, tc := range map[string]struct {
		config, image, arch, want string
	}{
		"root":     {`{"ExposedPorts":{"80/tcp":{}}}`, "ghcr.io/ben/web:1", "amd64", "runs as root"},
		"yok":      {declaresData, "ghcr.io/ben/web:2", "amd64", "no such public image"},
		"işlemci":  {declaresData, "ghcr.io/ben/web:1", "aarch64", "processor"},
		"bozuk ad": {declaresData, "ghcr.io/ben web", "amd64", "image"},
	} {
		reg, _ := registrytest.New(t, tc.config)
		d := New(Deps{Registry: reg})
		rpc := &imageRPC{arch: tc.arch}
		_, err := d.createFromImage(t.Context(), rpc, &kadranv1.AppSpec{AppId: "web", Image: tc.image})
		if err == nil || rpc.created != nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v (sunucuya gitti mi: %v)", name, err, rpc.created != nil)
		}
		d.Close()
	}
}

func TestDesktopDeploysTheCurrentDigest(t *testing.T) {
	reg, digest := registrytest.New(t, declaresData)
	d := New(Deps{Registry: reg})
	defer d.Close()
	app := &kadranv1.AppSpec{AppId: "web", GitBranch: "image", Image: "ghcr.io/ben/web:1"}
	rpc := &imageRPC{arch: "amd64"}
	if _, err := d.deployImage(t.Context(), rpc, app, ""); err != nil || rpc.deployed.GetImageDigest() != digest || rpc.deployed.GetCommitSha() != "" {
		t.Errorf("%v, istek %v", err, rpc.deployed)
	}
	rpc = &imageRPC{arch: "amd64"}
	if _, err := d.deployImage(t.Context(), rpc, app, "main"); err == nil || rpc.deployed != nil {
		t.Error("dal kabul edildi")
	}
}

func TestImageUpdateThatAnOldServerDroppedIsAnError(t *testing.T) {
	image, user := "ghcr.io/ben/web:2", "1000"
	req := &kadranv1.UpdateAppRequest{Image: &image, ImageUser: &user}
	if err := imageapp.Applied(req, &kadranv1.AppSpec{Image: image, ImageUser: user}); err != nil {
		t.Error(err)
	}
	for _, spec := range []*kadranv1.AppSpec{{}, {Image: image}, {ImageUser: user}} {
		if err := imageapp.Applied(req, spec); !errors.Is(err, imageapp.ErrOldServer) {
			t.Errorf("%v: %v", spec, err)
		}
	}
}

func TestOverviewShowsTheImage(t *testing.T) {
	digest := registrytest.Digest("x")
	row := projectOverview("web", &kadranv1.GetAppResponse{
		ActiveReleaseId: new(string),
		App:             &kadranv1.App{ReleaseCount: 1, Spec: &kadranv1.AppSpec{AppId: "web", GitRepo: "web", GitBranch: "image", Image: "ghcr.io/ben/web:1"}},
		Releases: []*kadranv1.Release{{AppId: "web", ReleaseId: "r1", CommitSha: strings.Repeat("a", 40), Status: kadranv1.ReleaseStatus_RELEASE_STATUS_BUILT,
			StartedAt: timestamppb.Now(), Image: "ghcr.io/ben/web:1@" + digest}},
	})
	if row.Repository != "ghcr.io/ben/web:1" || row.Last.Commit != digest[7:14] {
		t.Errorf("satır: %+v, son sürüm %+v", row, row.Last)
	}
}

type sourceRPC struct {
	imageRPC
	spec    *kadranv1.AppSpec
	updated bool
}

func (s *sourceRPC) GetApp(context.Context, *kadranv1.GetAppRequest, ...grpc.CallOption) (*kadranv1.GetAppResponse, error) {
	return &kadranv1.GetAppResponse{App: &kadranv1.App{Spec: s.spec}}, nil
}
func (s *sourceRPC) UpdateApp(context.Context, *kadranv1.UpdateAppRequest, ...grpc.CallOption) (*kadranv1.UpdateAppResponse, error) {
	s.updated = true
	return &kadranv1.UpdateAppResponse{App: &kadranv1.App{Spec: s.spec}}, nil
}
func TestDesktopStoreSource(t *testing.T) {
	rpc := &sourceRPC{spec: &kadranv1.AppSpec{AppId: "web", GitHost: "github.com", GitOwner: "erkanrzgc", GitRepo: "kadran", GitBranch: "catalog", DockerfilePath: "n8n/Dockerfile"}}
	got := "?"
	d := New(Deps{CallTimeout: time.Second, ResolveCommit: func(_ context.Context, _ kadranv1.KadranServiceClient, _, _, branch string) (string, error) {
		got = branch
		return strings.Repeat("a", 40), nil
	}})
	target, err := client.ParseTarget("unix:///tmp/kadran.sock")
	if err != nil {
		t.Fatal(err)
	}
	d.conns[target.String()] = client.NewWithRPC(rpc)
	_, e := d.Dispatch(t.Context(), "apps.update", json.RawMessage(`{"target":"unix:///tmp/kadran.sock","app_id":"web","update":{"image_user":"1000","domain":"web.example.org"}}`))
	if e == nil || rpc.updated {
		t.Errorf("imajsız güncelleme: %v %v", rpc.updated, e)
	}
	_, e = d.Dispatch(t.Context(), "apps.deploy", json.RawMessage(`{"target":"unix:///tmp/kadran.sock","app_id":"web","ref":"catalog"}`))
	if e != nil || got != "" {
		t.Errorf("dal %q: %v", got, e)
	}

}
