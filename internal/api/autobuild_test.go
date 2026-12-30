package api

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/autobuild"
	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

const buildPath = ".kadran/0123456789abcdef/Dockerfile"

func buildServer(t *testing.T, fe *fakeExec, build *kadranv1.AppBuild) (*Server, *store.Store, *fakeGit) {
	t.Helper()
	srv, db := newDeployServer(t, fe)
	git := &fakeGit{plan: autobuild.Staged{Kind: autobuild.KindNode, Start: "npm start", Path: buildPath}}
	if build.GetStart() != "" {
		git.plan.Start = build.GetStart() // kadran-git verilen komutu geri döner
	}
	srv.git, srv.rollout = git, &fakeRollout{activations: db}
	spec := testSpec()
	spec.DockerfilePath, spec.Build = "", build
	spec.BuildArgs = map[string]string{"VITE_B": "gizli-deger", "VITE_A": "1"}
	mustCreateApp(t, srv, spec)
	return srv, db, git
}

func TestDeployBuildsWithTheStagedDockerfile(t *testing.T) {
	fe := okBuild()
	fe.build = func(_ context.Context, _ *kadranv1.ImageBuildRequest, sink execclient.BuildSink) (string, error) {
		return "sha256:" + strings.Repeat("a", 64), errors.Join(
			sink([]byte("Step 1/2 : FROM node\n"), false),
			sink([]byte("Step 2/2 : CMD [\"bash\",\"-c\",\"node GIZ"), false),
			sink([]byte("LI.js\"]\n ---> son satır"), false))
	}
	srv, db, git := buildServer(t, fe, &kadranv1.AppBuild{Auto: true, Kind: "node", Start: "node GIZLI.js"})
	st, err := deployBlog(srv)
	if err != nil || st.succeeded() == nil {
		t.Fatal(err)
	}
	// Argümanların yalnız adları gider; değerleri yürütücü derlemeye verir.
	if want := []string{"erkanrzgc/kadran@0123 {Kind:node Start:node GIZLI.js Port:8080 BuildArgs:[VITE_A VITE_B]}"}; !slices.Equal(git.builds, want) {
		t.Errorf("hazırlık %q", git.builds)
	}
	if req := fe.lastReq; req.GetDockerfilePath() != buildPath || req.GetSource().GetOwner() != "erkanrzgc" || req.GetBuildArgs()["VITE_B"] != "gizli-deger" {
		t.Errorf("derleme isteği %v", req)
	}
	if !strings.HasPrefix(st.outputs(), "No Dockerfile: building as Node.js · start: your own command\n") || strings.Contains(st.outputs(), "GIZ") ||
		!strings.Contains(st.outputs(), "Step 1/2 : FROM node\nStep 2/2 : CMD (your own command)\n ---> son satır") {
		t.Errorf("çıktı %q", st.outputs())
	}
	all := ""
	for _, r := range auditActions(t, db) {
		all += r.ParamsJSON
	}
	if strings.Contains(all, "GIZLI") || !strings.Contains(all, `"build_start":"set"`) || !strings.Contains(all, `"build":"node"`) {
		t.Errorf("denetim: %s", all)
	}
}

// Satır sonu hiç gelmezse çıktı bellekte birikmez; hata çıktısı beklemez.
func TestHideStartPassesTheRest(t *testing.T) {
	var got strings.Builder
	sink, flush := hideStart(func(data []byte, isStderr bool) error {
		if isStderr {
			got.WriteString("!")
		}
		got.Write(data)
		return nil
	})
	long := strings.Repeat("x", maxHeldOutput+1)
	if err := errors.Join(sink([]byte("yarım"), false), sink([]byte("hata\n"), true), sink([]byte("\nCMD a\n"+long), false)); err != nil {
		t.Fatal(err)
	}
	if want := "!hata\nyarım\nCMD a\n" + long; got.String() != want {
		t.Errorf("çıktı %.60q", got.String())
	}
	if err := errors.Join(sink([]byte("Step 9/9 : CMD GIZLI"), false), flush()); err != nil || !strings.HasSuffix(got.String(), "Step 9/9 : CMD (your own command)") {
		t.Errorf("%v, son %.60q", err, got.String()[len(got.String())-40:])
	}
}

func TestDeployNamesTheDetectedStart(t *testing.T) {
	srv, _, _ := buildServer(t, okBuild(), &kadranv1.AppBuild{Auto: true})
	if st, err := deployBlog(srv); err != nil || !strings.HasPrefix(st.outputs(), "No Dockerfile: building as Node.js · start: npm start\n") {
		t.Errorf("%v, %q", err, st.outputs())
	}
}

func TestDeployWithoutAutoBuildAsksNothing(t *testing.T) {
	fe := okBuild()
	srv, _, git := buildServer(t, fe, nil)
	if _, err := deployBlog(srv); err != nil {
		t.Fatal(err)
	}
	if len(git.builds) != 0 || fe.lastReq.GetDockerfilePath() != "" {
		t.Errorf("hazırlık %q, yol %q", git.builds, fe.lastReq.GetDockerfilePath())
	}
}

func TestDeployUsesTheRepositorysOwnDockerfile(t *testing.T) {
	fe := okBuild()
	srv, _, git := buildServer(t, fe, &kadranv1.AppBuild{Auto: true})
	git.plan = autobuild.Staged{Kind: autobuild.KindDockerfile}
	st, err := deployBlog(srv)
	if err != nil || fe.lastReq.GetDockerfilePath() != "" || !strings.Contains(st.outputs(), "own Dockerfile") {
		t.Errorf("%v, %q", err, st.outputs())
	}
}

// Hazırlanamayan dağıtım başarısız sürüm bırakır, derleme hiç başlamaz.
func TestDeployStopsWhenTheBuildCannotBePrepared(t *testing.T) {
	good := autobuild.Staged{Kind: autobuild.KindNode, Path: buildPath}
	for name, c := range map[string]struct {
		plan autobuild.Staged
		err  error
		code codes.Code
		want string
	}{
		"tanınmadı":       {autobuild.Staged{}, autobuild.ErrUnknown, codes.FailedPrecondition, "could not tell what this project is"},
		"git yok":         {good, status.Error(codes.NotFound, "repository or branch not found"), codes.NotFound, "not found"},
		"yol başka yerde": {autobuild.Staged{Kind: autobuild.KindNode, Path: "Dockerfile"}, nil, codes.Internal, ""},
		"yol boş":         {autobuild.Staged{Kind: autobuild.KindNode}, nil, codes.Internal, ""},
		"tür bilinmiyor":  {autobuild.Staged{Kind: "x", Path: buildPath}, nil, codes.Internal, ""},
		"kirli komut":     {autobuild.Staged{Kind: autobuild.KindNode, Path: buildPath, Start: "a\x1b[2J"}, nil, codes.Internal, ""},
	} {
		t.Run(name, func(t *testing.T) {
			fe := okBuild()
			srv, db, git := buildServer(t, fe, &kadranv1.AppBuild{Auto: true})
			git.plan, git.buildErr = c.plan, c.err
			_, err := deployBlog(srv)
			if status.Code(err) != c.code || !strings.Contains(err.Error(), c.want) || fe.buildCalls != 0 {
				t.Fatalf("%v, %d derleme", err, fe.buildCalls)
			}
			rel, err := db.GetRelease(t.Context(), "blog", "r1")
			if err != nil || rel.Status != store.ReleaseFailed || !strings.Contains(rel.Detail, c.want) {
				t.Errorf("sürüm %+v, %v", rel, err)
			}
		})
	}
}

func TestBuildSettingsAreValidated(t *testing.T) {
	auto := func(kind, start string) *kadranv1.AppBuild {
		return &kadranv1.AppBuild{Auto: true, Kind: kind, Start: start}
	}
	for name, c := range map[string]struct {
		build  *kadranv1.AppBuild
		change func(*kadranv1.AppSpec)
		ok     bool
	}{
		"kapalı":              {nil, nil, true},
		"açık":                {auto("", ""), nil, true},
		"varsayılan yol":      {auto("", ""), func(s *kadranv1.AppSpec) { s.DockerfilePath = "Dockerfile" }, true},
		"başka Dockerfile":    {auto("", ""), func(s *kadranv1.AppSpec) { s.DockerfilePath = "a/Dockerfile" }, false},
		"GitLab":              {auto("", ""), func(s *kadranv1.AppSpec) { s.GitHost = "gitlab.com" }, true},
		"başka sunucu":        {auto("", ""), func(s *kadranv1.AppSpec) { s.GitHost = "git.example.com" }, false},
		"tür yok":             {auto("php", ""), nil, false},
		"satır sonu":          {auto("node", "a\nb"), nil, false},
		"düz sitede komut":    {auto("static", "a"), nil, false},
		"kapalıyken komut":    {&kadranv1.AppBuild{Start: "a"}, nil, false},
		"hazır imaj":          {auto("", ""), func(s *kadranv1.AppSpec) { s.Image = "nginx"; s.DockerfilePath = "" }, false},
		"ayrılmış arg adları": {auto("", ""), func(s *kadranv1.AppSpec) { s.BuildArgs = map[string]string{"A": "1"} }, true},
	} {
		t.Run(name, func(t *testing.T) {
			spec := testSpec()
			spec.DockerfilePath, spec.Build = "", c.build
			if c.change != nil {
				c.change(spec)
			}
			if err := validateAppSpec(spec); (err == nil) != c.ok {
				t.Errorf("%v", err)
			}
		})
	}
}

func TestBuildSettingsAreStoredAndReplaced(t *testing.T) {
	srv, _, _ := buildServer(t, okBuild(), nil)
	ctx := t.Context()
	show := func() *kadranv1.AppBuild {
		resp, err := srv.GetApp(ctx, &kadranv1.GetAppRequest{AppId: "blog"})
		if err != nil {
			t.Fatal(err)
		}
		return resp.GetApp().GetSpec().GetBuild()
	}
	if b := show(); b == nil || b.GetAuto() {
		t.Fatalf("sunucu alanı her zaman döndürmeli: %v", b)
	}
	if _, err := srv.UpdateApp(ctx, &kadranv1.UpdateAppRequest{AppId: "blog", Build: &kadranv1.AppBuild{Auto: true, Kind: "go", Start: "app serve"}}); err != nil {
		t.Fatal(err)
	}
	health := "/x"
	if _, err := srv.UpdateApp(ctx, &kadranv1.UpdateAppRequest{AppId: "blog", HealthPath: &health}); err != nil {
		t.Fatal(err)
	}
	if b := show(); !b.GetAuto() || b.GetKind() != "go" || b.GetStart() != "app serve" {
		t.Errorf("başka alan güncellenince değişti: %v", b)
	}
	if _, err := srv.UpdateApp(ctx, &kadranv1.UpdateAppRequest{AppId: "blog", Build: &kadranv1.AppBuild{}}); err != nil {
		t.Fatal(err)
	}
	if b := show(); b.GetAuto() || b.GetKind() != "" || b.GetStart() != "" {
		t.Errorf("kapanmadı: %v", b)
	}
	if _, err := srv.UpdateApp(ctx, &kadranv1.UpdateAppRequest{AppId: "blog", Build: &kadranv1.AppBuild{Auto: true, Kind: "php"}}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("geçersiz tür: %v", err)
	}
}

// Önizleme ayarı asıl uygulamadan alır; ayar değişince yeniden kurulur.
func TestPreviewBuildsLikeItsParent(t *testing.T) {
	fe := okBuild()
	s, g := previewServer(t, fe, "a")
	g.plan = autobuild.Staged{Kind: autobuild.KindGo, Start: "app", Path: buildPath}
	if _, err := s.UpdateApp(t.Context(), &kadranv1.UpdateAppRequest{AppId: "blog", Build: &kadranv1.AppBuild{Auto: true, Start: "app"}}); err != nil {
		t.Fatal(err)
	}
	s.PreviewLoop(s.AutoDeployLoop()).Pass(t.Context())
	if a := children(t, s, 1)["a"]; a.Build != (store.AppBuild{Auto: true, Start: "app"}) || fe.lastReq.GetDockerfilePath() != buildPath {
		t.Errorf("önizleme %+v, yol %q", a.Build, fe.lastReq.GetDockerfilePath())
	}
	if _, err := s.UpdateApp(t.Context(), &kadranv1.UpdateAppRequest{AppId: "blog", Build: &kadranv1.AppBuild{Auto: true, Start: "app -v"}}); err != nil {
		t.Fatal(err)
	}
	s.PreviewLoop(s.AutoDeployLoop()).Pass(t.Context())
	if a := children(t, s, 1)["a"]; a.Build.Start != "app -v" {
		t.Errorf("önizleme eski ayarda kaldı: %+v", a.Build)
	}
}

func TestDeployNeedsTheGitService(t *testing.T) {
	srv, _, _ := buildServer(t, okBuild(), &kadranv1.AppBuild{Auto: true})
	srv.git = nil
	if _, err := deployBlog(srv); status.Code(err) != codes.FailedPrecondition || errors.Is(err, autobuild.ErrUnknown) {
		t.Errorf("%v", err)
	}
}

func TestInspectBuild(t *testing.T) {
	ctx := t.Context()
	git := &fakeGit{sha: apiSHA, plan: autobuild.Staged{Kind: autobuild.KindGo, Start: "app", Path: buildPath}}
	srv, actions := gitServer(t, git)
	before := len(actions())
	for _, req := range []*kadranv1.InspectBuildRequest{
		{GitOwner: "ben", GitRepo: "app", GitBranch: "main"}, {GitOwner: "ben", GitRepo: "app", CommitSha: apiSHA},
	} {
		resp, err := srv.InspectBuild(ctx, req)
		if err != nil || resp.GetKind() != "go" || resp.GetStart() != "app" {
			t.Fatalf("%v, %v", resp, err)
		}
	}
	if git.host != "github.com" {
		t.Errorf("site yazılmayınca %q soruldu", git.host)
	}
	if git.resolveN != 1 || len(git.builds) != 2 || !strings.HasPrefix(git.builds[0], "ben/app@0123 ") || len(actions()) != before {
		t.Errorf("%d dal çözümü, hazırlıklar %q", git.resolveN, git.builds)
	}
	for name, req := range map[string]*kadranv1.InspectBuildRequest{
		"ikisi de": {GitOwner: "ben", GitRepo: "app", GitBranch: "main", CommitSha: apiSHA}, "hiçbiri": {GitOwner: "ben", GitRepo: "app"},
		"kısa commit": {GitOwner: "ben", GitRepo: "app", CommitSha: "0123"}, "depo adı": {GitOwner: "../x", GitRepo: "app", GitBranch: "main"},
		"dal":  {GitOwner: "ben", GitRepo: "app", GitBranch: "a b"},
		"site": {GitHost: "git.example.com", GitOwner: "ben", GitRepo: "app", GitBranch: "main"},
	} {
		if _, err := srv.InspectBuild(ctx, req); status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(git.builds) != 2 {
		t.Error("geçersiz istek kadran-git'e gitti")
	}
	git.buildErr = autobuild.ErrUnknown
	if _, err := srv.InspectBuild(ctx, &kadranv1.InspectBuildRequest{GitOwner: "ben", GitRepo: "app", CommitSha: apiSHA}); status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "add a Dockerfile") {
		t.Errorf("tanınmayan depo: %v", err)
	}
}
