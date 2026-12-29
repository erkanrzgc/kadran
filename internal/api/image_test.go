package api

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

const (
	imageV1 = "sha256:5bf055c7e002b432aea71501b03b09c53097f68e4456a87529efb48637fae579"
	imageV2 = "sha256:d08c8fa1bd2ff48a2e28bab531d5076edf66eed42730a526557206210ebe529c"
)

func imageSpec() *kadranv1.AppSpec {
	s := testSpec()
	s.GitHost, s.GitOwner, s.GitRepo, s.GitBranch, s.DockerfilePath, s.BuildArgs = "", "", "", "", "", nil
	s.Image, s.ImageUser = "ghcr.io/ben/web:1", "1000"
	return s
}

func deployDigest(t *testing.T, srv *Server, digest string) error {
	t.Helper()
	return srv.Deploy(&kadranv1.DeployRequest{AppId: "blog", ImageDigest: digest}, &deployStream{ctx: context.Background()})
}

// Asıl iddia: iki imaj sürümü iki ayrı kimlik alır ve geri alma ilkine döner.
// Kimlik aynı olsaydı ikinci derleme birincinin etiketini ezerdi.
func TestImageVersionsGetTheirOwnReleaseAndRollBack(t *testing.T) {
	ro := &fakeRollout{}
	srv, db := newDeployServerWith(t, okBuild(), ro)
	ro.activations = db
	git := &fakeGit{}
	srv.git = git
	mustCreateApp(t, srv, imageSpec())
	for _, d := range []string{imageV1, imageV2} {
		if err := deployDigest(t, srv, d); err != nil {
			t.Fatalf("%s dağıtılamadı: %v", d, err)
		}
	}
	got, err := srv.GetApp(context.Background(), &kadranv1.GetAppRequest{AppId: "blog"})
	if err != nil {
		t.Fatal(err)
	}
	rels := got.GetReleases()
	if len(rels) != 2 || rels[0].GetCommitSha() == rels[1].GetCommitSha() {
		t.Fatalf("iki imaj sürümü ayrı kimlik almalı: %v", rels)
	}
	if want := "ghcr.io/ben/web:1@" + imageV1; rels[1].GetImage() != want {
		t.Errorf("sürümün imajı %q, beklenen %q", rels[1].GetImage(), want)
	}
	if len(git.staged) != 2 || git.staged[0].Name != "ghcr.io/ben/web" || git.staged[0].Digest != imageV1 || git.staged[0].User != "1000" {
		t.Errorf("kadran-git'e giden kaynaklar: %+v", git.staged)
	}
	back, err := srv.Rollback(context.Background(), &kadranv1.RollbackRequest{AppId: "blog"})
	if err != nil || back.GetToReleaseId() != rels[1].GetReleaseId() {
		t.Errorf("geri alma %q sürümüne gitti (%v), beklenen %q", back.GetToReleaseId(), err, rels[1].GetReleaseId())
	}
}

func TestImageAppsAndRepositoryAppsDoNotMix(t *testing.T) {
	srv, _ := newDeployServerWith(t, okBuild(), &fakeRollout{})
	srv.git = &fakeGit{}
	ctx := context.Background()
	mustCreateApp(t, srv, imageSpec())
	code := func(name string, err error, want codes.Code) {
		t.Helper()
		if status.Code(err) != want {
			t.Errorf("%s: %v, beklenen %v", name, err, want)
		}
	}
	commit := func(sha, digest string) error {
		return srv.Deploy(&kadranv1.DeployRequest{AppId: "blog", CommitSha: sha, ImageDigest: digest}, &deployStream{ctx: ctx})
	}
	code("imaj uygulamasına commit", commit(apiSHA, ""), codes.FailedPrecondition)
	code("ikisi birden", commit(apiSHA, imageV1), codes.InvalidArgument)
	code("etiket", commit("", "latest"), codes.InvalidArgument)
	_, err := srv.SetAutoDeploy(ctx, &kadranv1.SetAutoDeployRequest{AppId: "blog", Enabled: true})
	code("otomatik dağıtım", err, codes.FailedPrecondition)
	if !strings.Contains(fmt.Sprint(err), "auto-deploy requires") {
		t.Errorf("otomatik dağıtım başka nedenle durdu: %v", err)
	}
	for name, req := range map[string]*kadranv1.UpdateAppRequest{
		"dal": {GitBranch: proto.String("main")}, "root": {ImageUser: proto.String("0")}, "bozuk ad": {Image: proto.String("a b")}, "boş imaj": {Image: proto.String("")},
	} {
		req.AppId = "blog"
		_, err := srv.UpdateApp(ctx, req)
		code(name, err, codes.InvalidArgument)
	}
	up, err := srv.UpdateApp(ctx, &kadranv1.UpdateAppRequest{AppId: "blog", Image: proto.String("nginxinc/nginx-unprivileged"), ImageUser: proto.String("")})
	if err != nil || up.GetApp().GetSpec().GetImage() != "docker.io/nginxinc/nginx-unprivileged:latest" || up.GetApp().GetSpec().GetImageUser() != "" {
		t.Errorf("imaj değişmedi: %v (%v)", up.GetApp().GetSpec(), err)
	}

	git := testSpec()
	git.AppId = "depo"
	mustCreateApp(t, srv, git)
	code("depo uygulamasına özet", srv.Deploy(&kadranv1.DeployRequest{AppId: "depo", ImageDigest: imageV1}, &deployStream{ctx: ctx}), codes.FailedPrecondition)
	_, err = srv.UpdateApp(ctx, &kadranv1.UpdateAppRequest{AppId: "depo", Image: proto.String("nginx")})
	code("depo uygulamasına imaj", err, codes.InvalidArgument)
}

func TestCreateRefusesTwoSources(t *testing.T) {
	srv, _ := newDeployServerWith(t, okBuild(), &fakeRollout{})
	for name, change := range map[string]func(*kadranv1.AppSpec){
		"depo ve imaj": func(s *kadranv1.AppSpec) {
			s.GitHost, s.GitOwner, s.GitRepo, s.GitBranch = "github.com", "ben", "web", "main"
		},
		"derleme argümanı":  func(s *kadranv1.AppSpec) { s.BuildArgs = map[string]string{"A": "b"} },
		"root":              func(s *kadranv1.AppSpec) { s.ImageUser = "0" },
		"imajsız kullanıcı": func(s *kadranv1.AppSpec) { *s = *proto.CloneOf(testSpec()); s.ImageUser = "1000" }, //nolint:govet // deneme kopyası
		"ayrılmış sahip": func(s *kadranv1.AppSpec) {
			s.Image, s.ImageUser = "", ""
			s.GitHost, s.GitOwner, s.GitRepo, s.GitBranch = "github.com", "kadran.image", "web", "main"
		},
	} {
		s := imageSpec()
		change(s)
		if _, err := srv.CreateApp(context.Background(), &kadranv1.CreateAppRequest{Spec: s}); status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v, InvalidArgument bekleniyordu", name, err)
		}
	}
}

func TestImageAppHasNoSideServices(t *testing.T) {
	spec, err := withImageSource(imageSpec())
	if err != nil {
		t.Fatal(err)
	}
	spec.Parts = &kadranv1.AppParts{Items: []*kadranv1.AppPart{{Name: "mysql"}}}
	if err := validateImage(spec); err == nil || !strings.Contains(err.Error(), "side services") {
		t.Errorf("yan servis kabul edildi: %v", err)
	}
}

// kadran-git başka bir kimlik dönerse sürüm açılmaz: etiket kaynağı anlatmazdı.
func TestImageDeployRefusesAnUnexpectedID(t *testing.T) {
	srv, _ := newDeployServerWith(t, okBuild(), &fakeRollout{})
	srv.git = &fakeGit{sha: strings.Repeat("a", 40)}
	mustCreateApp(t, srv, imageSpec())
	if err := deployDigest(t, srv, imageV1); status.Code(err) != codes.Internal {
		t.Errorf("yanlış kimlik kabul edildi: %v", err)
	}
	got, _ := srv.GetApp(context.Background(), &kadranv1.GetAppRequest{AppId: "blog"})
	if len(got.GetReleases()) != 0 {
		t.Error("kaynak hazırlanamadan sürüm açıldı")
	}
	if !slices.Contains([]string{"github.com"}, got.GetApp().GetSpec().GetGitHost()) || got.GetApp().GetSpec().GetGitOwner() != "kadran.image" {
		t.Errorf("yer tutucu kaynak yazılmadı: %v", got.GetApp().GetSpec())
	}
}

func TestInvalidImageNeverReachesAuditOrError(t *testing.T) {
	for _, name := range []string{"owner:secret@ghcr.io/u/app", "invalid secret/name"} {
		spec := imageSpec()
		spec.Image = name
		_, err := canonicalImage(name)
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("hata: %v", err)
		}
		for _, params := range []map[string]string{appAuditParams(spec), updateAuditParams(&kadranv1.UpdateAppRequest{Image: &name})} {
			if strings.Contains(fmt.Sprint(params), "secret") {
				t.Errorf("denetim kaydı: %v", params)
			}
		}
	}
}
