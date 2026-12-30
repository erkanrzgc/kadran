package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/deploy"
	"github.com/erkanrzgc/kadran/internal/execclient"
	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/vault"
)

type partHost struct {
	*fakeExec
	creates []execclient.CreateReplicaOptions
	starts  []uint32
	fail    bool
	silent  bool
}

func (f *partHost) EnsureNetwork(context.Context, string) (string, error) { return "ok", nil }
func (f *partHost) CreateReplica(_ context.Context, o execclient.CreateReplicaOptions) error {
	f.creates = append(f.creates, o)
	f.replicas = append(f.replicas, execclient.Replica{AppID: o.AppID, ReleaseID: o.ReleaseID, Index: o.Index, IPAddress: "127.0.0.1"})
	return nil
}

func (f *partHost) StartReplica(_ context.Context, _, _ string, i uint32) error {
	f.starts = append(f.starts, i)
	if f.fail && i == 1 {
		return errors.New("no space left on device")
	}
	for j, r := range f.replicas {
		if r.Index == i {
			f.replicas[j].State = v1.ContainerState_CONTAINER_STATE_RUNNING
			if f.silent {
				f.replicas[j].State = v1.ContainerState_CONTAINER_STATE_EXITED
			}
		}
	}
	return nil
}

func (f *partHost) RemoveReplica(_ context.Context, _, _ string, i uint32) error {
	f.replicas = slices.DeleteFunc(f.replicas, func(r execclient.Replica) bool { return r.Index == i })
	return nil
}

func TestPartDeploy(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatal("address")
	}
	spec := partSpec()
	spec.Parts.Items[0].Port = uint32(addr.Port)
	f := &partHost{fakeExec: okBuild()}
	srv, db := newDeployServer(t, f.fakeExec)
	srv.exec = f
	mustCreateApp(t, srv, spec)
	image := "image1"
	f.build = func(context.Context, *v1.ImageBuildRequest, execclient.BuildSink) (string, error) { return image, nil }
	run := func() error {
		return srv.Deploy(&v1.DeployRequest{AppId: "blog", CommitSha: apiSHA}, newDeployStream(t.Context()))
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if len(f.creates) != 1 {
		t.Fatalf("created %d", len(f.creates))
	}
	o := f.creates[0]
	if o.ReleaseID != "part-mysql" || o.CommitSHA != apiSHA || o.Volumes[0].VolumeName != "mysql-data" || o.Limits.CPUMillis != 500 || !strings.HasPrefix(o.Env["PASS"], vault.Prefix) {
		t.Fatal("part settings")
	}
	if err := run(); err != nil || len(f.creates) != 1 || len(f.starts) != 1 || len(f.stopCalls) > 0 {
		t.Fatalf("unchanged part restarted: %v", err)
	}
	f.fail = true
	image = "image2"
	if err := run(); err == nil || !strings.Contains(err.Error(), "no space left on device") || !slices.Equal(f.starts, []uint32{0, 1, 0}) || len(f.stopCalls) == 0 {
		t.Fatalf("recovery failed: %v %v", f.starts, err)
	}
	if strings.Contains(fmt.Sprint(auditActions(t, db)), partSecret) {
		t.Fatal("secret in audit")
	}
	f.fail = false
	if err := run(); err != nil || len(f.replicas) != 1 || f.replicas[0].Index != 1 {
		t.Fatalf("replace: %v", err)
	}
}

func (f *fakeExec) EnsureNetwork(context.Context, string) (string, error) { return "test", nil }
func (f *fakeExec) CreateReplica(context.Context, execclient.CreateReplicaOptions) error {
	return errors.New("unexpected part creation")
}

func (f *fakeExec) StartReplica(context.Context, string, string, uint32) error {
	return errors.New("unexpected part start")
}

func (f *fakeExec) RemoveReplica(context.Context, string, string, uint32) error {
	return errors.New("unexpected part removal")
}

func (f *partHost) StopReplica(ctx context.Context, a, id string, i uint32, d time.Duration) (uint32, error) {
	for j, r := range f.replicas {
		if r.Index == i {
			f.replicas[j].State = v1.ContainerState_CONTAINER_STATE_EXITED
		}
	}
	return f.fakeExec.StopReplica(ctx, a, id, i, d)
}

func TestPartReadinessFailsIfContainerExits(t *testing.T) {
	f := &partHost{fakeExec: okBuild(), silent: true}
	ro := &fakeRollout{}
	srv, _ := newDeployServerWith(t, f.fakeExec, ro)
	srv.exec = f
	mustCreateApp(t, srv, partSpec())
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	err := srv.Deploy(&v1.DeployRequest{AppId: "blog", CommitSha: apiSHA}, newDeployStream(ctx))
	if err == nil || ctx.Err() != nil || len(ro.calls) != 0 || len(f.replicas) != 0 {
		t.Errorf("did not reject exited part promptly: %v", err)
	}
}

// Parça derlenmezse kullanıcı hangi parçanın neden düştüğünü görür ve hiçbir şey değişmez.
func TestPartBuildFailureIsExplained(t *testing.T) {
	f := &partHost{fakeExec: okBuild()}
	ro := &fakeRollout{}
	srv, _ := newDeployServerWith(t, f.fakeExec, ro)
	srv.exec = f
	mustCreateApp(t, srv, partSpec())
	f.build = func(_ context.Context, req *v1.ImageBuildRequest, sink execclient.BuildSink) (string, error) {
		if req.GetRelease().GetReleaseId() != "part-mysql" {
			return "app", nil
		}
		if err := sink([]byte("Step 1/2 : FROM mariadb"), false); err != nil {
			return "", err
		}
		return "", errors.New("manifest unknown")
	}
	stream := newDeployStream(t.Context())
	err := srv.Deploy(&v1.DeployRequest{AppId: "blog", CommitSha: apiSHA}, stream)
	if err == nil || !strings.Contains(err.Error(), "part mysql") || !strings.Contains(err.Error(), "manifest unknown") {
		t.Errorf("hata parçayı ve nedeni söylemiyor: %v", err)
	}
	if len(ro.calls) != 0 || len(f.creates) != 0 {
		t.Error("derlenmeyen parça yüzünden bir şey değişti")
	}
	if !strings.Contains(fmt.Sprint(stream.sent), "FROM mariadb") {
		t.Error("parçanın derleme çıktısı istemciye gitmedi")
	}
}

// Açılamayan uygulamanın günlüğü `kadran logs` ile okunamaz: yayında değildir.
func TestFailedStartShowsTheLastOutput(t *testing.T) {
	const line = "FATAL: APP_KEY is missing"
	srv, db := newDeployServerWith(t, okBuild(), &fakeRollout{err: deploy.GateError{
		Err: errors.New("stopped at the health gate"), Output: []byte(line)}})
	mustCreateApp(t, srv, testSpec())
	stream := newDeployStream(t.Context())
	err := srv.Deploy(&v1.DeployRequest{AppId: testSpec().GetAppId(), CommitSha: apiSHA}, stream)
	if err == nil || strings.Contains(err.Error(), "APP_KEY") {
		t.Errorf("error text: %v", err)
	}
	var shown []byte
	for _, m := range stream.sent {
		shown = append(shown, m.GetOutput().GetData()...)
	}
	if !strings.HasSuffix(string(shown), "Last output before it was stopped:\n"+line) {
		t.Errorf("shown: %q", shown)
	}
	if strings.Contains(fmt.Sprint(auditActions(t, db)), "APP_KEY") {
		t.Error("the app's output is in the audit log")
	}
}
