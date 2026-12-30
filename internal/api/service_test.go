package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	"github.com/erkanrzgc/kadran/internal/execclient"
	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

func servicePart() *v1.AppPart {
	p := partSpec().Parts.Items[0]
	p.Source = &v1.AppPartSource{GitOwner: "vendor", GitRepo: "services", CommitSha: strings.Repeat("d", 40)}
	return p
}

func TestServiceKeepsOwnCommitAcrossDeploys(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	addr, err := netip.ParseAddrPort(l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	p := servicePart()
	p.Port = uint32(addr.Port())
	f := &partHost{fakeExec: okBuild()}
	ro := &fakeRollout{}
	srv, db := newDeployServerWith(t, f.fakeExec, ro)
	ro.activations = db
	srv.exec = f
	spec := partSpec()
	spec.Parts.Items[0] = p
	mustCreateApp(t, srv, spec)
	f.build = func(_ context.Context, r *v1.ImageBuildRequest, _ execclient.BuildSink) (string, error) {
		if r.Release.ReleaseId == "part-mysql" && (r.Source.Host != "github.com" || r.Source.Owner != "vendor" || r.Source.Repo != "services" || r.Source.CommitSha != p.Source.CommitSha || len(r.BuildArgs) != 0) {
			t.Error("yanlış kaynak")
		}
		return fmt.Sprintf("image-%d", f.buildCalls), nil
	}
	run := func(sha string) error {
		return srv.Deploy(&v1.DeployRequest{AppId: "blog", CommitSha: sha}, newDeployStream(t.Context()))
	}
	for _, sha := range []string{apiSHA, strings.Repeat("b", 40)} {
		if err := run(sha); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.creates) != 1 || f.creates[0].CommitSHA != p.Source.CommitSha || len(f.starts) != 1 || len(f.stopCalls) != 0 {
		t.Fatal("servis yeniden başladı veya etiketi yanlış")
	}
	update(t, srv, &v1.UpdateAppRequest{AppId: "blog", RemovePart: "mysql"})
	if _, err := srv.Rollback(t.Context(), &v1.RollbackRequest{AppId: "blog"}); err != nil || len(f.stopCalls) > 0 || len(f.starts) != 1 {
		t.Fatalf("geri alma servise dokundu: %v", err)
	}
	ro.err = errors.New("gate")
	if run(apiSHA) == nil || len(f.stopCalls) != 0 || len(f.replicas) != 1 {
		t.Fatal("başarısız dağıtım servisi durdurdu")
	}
	ro.err = nil
	if err := run(apiSHA); err != nil || len(f.replicas) != 0 || len(f.stopCalls) != 1 {
		t.Fatalf("servis kaldırılmadı: %v", err)
	}
}

func TestServiceAtomicUpdate(t *testing.T) {
	srv, db := newDeployServer(t, okBuild())
	spec := testSpec()
	spec.Env = map[string]string{"OLD": "old"}
	mustCreateApp(t, srv, spec)
	req := &v1.UpdateAppRequest{AppId: "blog", Env: map[string]string{"URL": partSecret}, UnsetEnv: []string{"OLD"}, AddPart: servicePart()}
	got, err := srv.UpdateApp(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	parts := got.App.Spec.GetParts().GetItems()
	if strings.Contains(fmt.Sprint(auditActions(t, db)), partSecret) {
		t.Fatal("parola denetime yazıldı")
	}
	if len(parts) != 1 || parts[0].GetSource().GetGitOwner() != "vendor" || strings.Contains(got.String(), partSecret) {
		t.Fatal("kaynak eksik veya parola açık")
	}
	a, err := db.GetApp(t.Context(), "blog")
	if err != nil || len(a.Env) != 1 || a.Env["URL"] == "" || a.Env["URL"] == partSecret || a.Parts[0].Env["PASS"] == partSecret {
		t.Fatal("mühürleme veya ortam")
	}
	p := servicePart()
	p.Name = "second"
	update(t, srv, &v1.UpdateAppRequest{AppId: "blog", AddPart: p})
	for _, bad := range []*v1.UpdateAppRequest{
		{AddPart: servicePart()}, {RemovePart: "missing"}, {RemovePart: "mysql", UnsetEnv: []string{"bad-key"}},
		{RemovePart: "mysql", Env: map[string]string{"URL": "x"}},
	} {
		bad.AppId = "blog"
		bad.UnsetEnv = append(bad.UnsetEnv, "URL")
		if _, err := srv.UpdateApp(t.Context(), bad); err == nil {
			t.Error("geçersiz güncelleme")
		}
	}
	b, err := db.GetApp(t.Context(), "blog")
	if err != nil || len(b.Parts) != 2 || b.Parts[0].Env["PASS"] != a.Parts[0].Env["PASS"] || b.Env["URL"] != a.Env["URL"] {
		t.Fatal("kısmi yazma")
	}
}

func TestServiceRejectsBadSourceAndImage(t *testing.T) {
	srv, _ := newDeployServer(t, okBuild())
	mustCreateApp(t, srv, testSpec())
	for _, change := range []func(*v1.AppPart){
		func(p *v1.AppPart) { p.Source.CommitSha = "123" },
		func(p *v1.AppPart) { p.Source.CommitSha = strings.Repeat("A", 40) },
		func(p *v1.AppPart) { p.Source.GitOwner = "../x" },
		func(p *v1.AppPart) { p.Source.GitRepo = "" },
		func(p *v1.AppPart) { p.Env["PASS"] = strings.Repeat("x", 33000) },
	} {
		p := servicePart()
		change(p)
		if _, err := srv.UpdateApp(t.Context(), &v1.UpdateAppRequest{AppId: "blog", AddPart: p}); err == nil {
			t.Error("geçersiz parça")
		}
	}
	srv, _ = newDeployServer(t, okBuild())
	mustCreateApp(t, srv, imageSpec())
	if _, err := srv.UpdateApp(t.Context(), &v1.UpdateAppRequest{AppId: "blog", AddPart: servicePart()}); err == nil {
		t.Error("imaja servis eklendi")
	}
}

func TestServiceAllowRepo(t *testing.T) {
	fe := okBuild()
	fe.build = func(_ context.Context, r *v1.ImageBuildRequest, _ execclient.BuildSink) (string, error) {
		if r.Source.Owner == "vendor" {
			return "", errors.New("repository denied by --allow-repo")
		}
		return "app", nil
	}
	srv, _ := newDeployServer(t, fe)
	s := partSpec()
	s.Parts.Items[0] = servicePart()
	mustCreateApp(t, srv, s)
	err := srv.Deploy(&v1.DeployRequest{AppId: "blog", CommitSha: apiSHA}, newDeployStream(t.Context()))
	if err == nil || !strings.Contains(err.Error(), "--allow-repo") {
		t.Fatalf("izin: %v", err)
	}
}

func TestServiceReuseData(t *testing.T) {
	srv, db := newDeployServer(t, okBuild())
	spec := partSpec()
	spec.Parts.Items[0] = servicePart()
	mustCreateApp(t, srv, spec)
	ctx := t.Context()
	app, err := db.GetApp(ctx, "blog")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.RememberVolumes(ctx, app); err != nil {
		t.Fatal(err)
	}
	update(t, srv, &v1.UpdateAppRequest{AppId: "blog", RemovePart: "mysql"})
	req := &v1.UpdateAppRequest{AppId: "blog", AddPart: servicePart()}
	if _, err := srv.UpdateApp(ctx, req); err == nil || !strings.Contains(err.Error(), "-reuse-data") {
		t.Fatalf("eski disk: %v", err)
	}
	ctx = metadata.NewIncomingContext(ctx, metadata.Pairs("kadran-reuse-data", "mysql"))
	if _, err := srv.UpdateApp(ctx, req); err != nil {
		t.Fatal(err)
	}
}

func TestServicePendingRemovalKeepsVolumeExclusive(t *testing.T) {
	srv, db := newDeployServer(t, okBuild())
	s := partSpec()
	s.Parts.Items[0] = servicePart()
	mustCreateApp(t, srv, s)
	ctx := t.Context()
	if err := db.SetPartStates(ctx, "blog", map[string]store.PartState{"mysql": {CommitSHA: apiSHA, Hash: "old"}}); err != nil {
		t.Fatal(err)
	}
	req := &v1.UpdateAppRequest{AppId: "blog", RemovePart: "mysql", Volumes: []*v1.AppVolume{{Name: "mysql-data", MountPath: "/data"}}}
	if _, err := srv.UpdateApp(ctx, req); err == nil {
		t.Fatal("çalışan parçanın diski uygulamaya verildi")
	}
	update(t, srv, &v1.UpdateAppRequest{AppId: "blog", RemovePart: "mysql"})
	req.RemovePart = ""
	if _, err := srv.UpdateApp(ctx, req); err == nil {
		t.Fatal("dağıtımdan önce diske ikinci yazıcı geldi")
	}
}

func TestServiceCollisionWhileSaving(t *testing.T) {
	srv, db := newDeployServer(t, okBuild())
	spec := testSpec()
	spec.Env = map[string]string{"MYSQL_URL": "old"}
	mustCreateApp(t, srv, spec)
	req := &v1.UpdateAppRequest{AppId: "blog", AddPart: servicePart(), Env: map[string]string{"MYSQL_URL": "new"}}
	if _, err := srv.UpdateApp(t.Context(), req); err == nil || !strings.Contains(err.Error(), "MYSQL_URL") {
		t.Fatal("eşzamanlı yazma ezildi")
	}
	if app, err := db.GetApp(t.Context(), "blog"); err != nil || len(app.Parts) != 0 {
		t.Fatalf("kısmi yazma: %v", err)
	}
}

type serviceHeaders struct {
	grpc.ServerTransportStream
	md metadata.MD
}

func (h *serviceHeaders) SetHeader(md metadata.MD) error { h.md = md; return nil }

func TestServiceCapability(t *testing.T) {
	srv, _ := newDeployServer(t, okBuild())
	mustCreateApp(t, srv, testSpec())
	h := new(serviceHeaders)
	_, err := srv.GetApp(grpc.NewContextWithServerTransportStream(t.Context(), h), &v1.GetAppRequest{AppId: "blog"})
	if err != nil || strings.Join(h.md.Get("kadran-services"), "") != "1" {
		t.Fatalf("destek başlığı: %v", err)
	}
}

func TestServiceFailedStartLeavesData(t *testing.T) {
	f := &partHost{fakeExec: okBuild(), silent: true}
	srv, _ := newDeployServer(t, f.fakeExec)
	srv.exec = f
	mustCreateApp(t, srv, testSpec())
	req := &v1.UpdateAppRequest{AppId: "blog", AddPart: servicePart()}
	update(t, srv, req)
	if err := srv.Deploy(&v1.DeployRequest{AppId: "blog", CommitSha: apiSHA}, newDeployStream(t.Context())); err == nil {
		t.Fatal("açılmayan servis")
	}
	update(t, srv, &v1.UpdateAppRequest{AppId: "blog", RemovePart: "mysql"})
	if _, err := srv.UpdateApp(t.Context(), req); err == nil || !strings.Contains(err.Error(), "-reuse-data") {
		t.Fatalf("yarım kurulumun diski unutuldu: %v", err)
	}
}
