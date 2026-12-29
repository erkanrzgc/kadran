package cli

import (
	"context"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/catalog"
	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/proxydrv"
)

// installRPC, kurulumun çağrılarını sırayla kaydeder.
type installRPC struct {
	kadranv1.KadranServiceClient
	calls    []string
	host     *kadranv1.HostInfo
	disk     *uint64
	noHost   bool
	app      *kadranv1.GetAppResponse
	ready    bool
	spec     *kadranv1.AppSpec
	commit   string
	deployed bool
	// oldGate, parolayı bilmeyen eski sunucu: cevabında alan yoktur.
	oldGate    bool
	oldStart   bool
	lastUpdate *kadranv1.UpdateAppRequest
}

func (r *installRPC) GetSystemInfo(context.Context, *kadranv1.GetSystemInfoRequest, ...grpc.CallOption) (*kadranv1.GetSystemInfoResponse, error) {
	return &kadranv1.GetSystemInfoResponse{Host: r.host}, nil
}

func (r *installRPC) GetResourceUsage(context.Context, *kadranv1.GetResourceUsageRequest, ...grpc.CallOption) (*kadranv1.GetResourceUsageResponse, error) {
	if r.noHost {
		return &kadranv1.GetResourceUsageResponse{}, nil
	}
	return &kadranv1.GetResourceUsageResponse{Host: &kadranv1.HostUsage{DiskAvailableBytes: r.disk}}, nil
}

func (r *installRPC) GetApp(context.Context, *kadranv1.GetAppRequest, ...grpc.CallOption) (*kadranv1.GetAppResponse, error) {
	if r.app == nil {
		return nil, status.Error(codes.NotFound, "no app")
	}
	return r.app, nil
}

func (r *installRPC) CreateApp(_ context.Context, req *kadranv1.CreateAppRequest, _ ...grpc.CallOption) (*kadranv1.CreateAppResponse, error) {
	r.calls, r.spec = append(r.calls, "app"), req.GetSpec()
	saved, _ := proto.Clone(req.GetSpec()).(*kadranv1.AppSpec)
	if r.oldStart {
		saved.StartSeconds = nil
		saved.StopFirst = nil
	}
	if saved.Gate == nil {
		saved.Gate = proto.String("")
	}
	if r.oldGate {
		saved.Gate = nil
	}
	return &kadranv1.CreateAppResponse{App: &kadranv1.App{Spec: saved}}, nil
}

func (r *installRPC) UpdateApp(_ context.Context, req *kadranv1.UpdateAppRequest, _ ...grpc.CallOption) (*kadranv1.UpdateAppResponse, error) {
	r.lastUpdate = req
	r.calls = append(r.calls, "update")
	if r.oldGate {
		return nil, oldServerEmptyUpdate
	}
	spec, _ := proto.Clone(r.app.GetApp().GetSpec()).(*kadranv1.AppSpec)
	spec.Gate = req.Gate
	r.spec = spec
	return &kadranv1.UpdateAppResponse{App: &kadranv1.App{Spec: spec}}, nil
}

func (r *installRPC) GetDatabase(context.Context, *kadranv1.GetDatabaseRequest, ...grpc.CallOption) (*kadranv1.GetDatabaseResponse, error) {
	if !r.ready {
		return nil, status.Error(codes.NotFound, "no database")
	}
	return &kadranv1.GetDatabaseResponse{Database: &kadranv1.Database{Status: kadranv1.DatabaseStatus_DATABASE_STATUS_READY}}, nil
}

func (r *installRPC) CreateDatabase(context.Context, *kadranv1.CreateDatabaseRequest, ...grpc.CallOption) (grpc.ServerStreamingClient[kadranv1.CreateDatabaseResponse], error) {
	r.calls = append(r.calls, "db")
	return &fakeDBStream{msgs: []*kadranv1.CreateDatabaseResponse{{Event: &kadranv1.CreateDatabaseResponse_Created{Created: &kadranv1.Database{AppId: "notes"}}}}}, nil
}

type installStream struct {
	grpc.ClientStream
	msgs []*kadranv1.DeployResponse
}

func (s *installStream) Recv() (*kadranv1.DeployResponse, error) {
	if len(s.msgs) == 0 {
		return nil, io.EOF
	}
	m := s.msgs[0]
	s.msgs = s.msgs[1:]
	return m, nil
}

func (r *installRPC) Deploy(_ context.Context, req *kadranv1.DeployRequest, _ ...grpc.CallOption) (grpc.ServerStreamingClient[kadranv1.DeployResponse], error) {
	r.calls, r.commit = append(r.calls, "deploy"), req.GetCommitSha()
	msgs := []*kadranv1.DeployResponse{{Event: &kadranv1.DeployResponse_Accepted{Accepted: &kadranv1.DeployAccepted{ReleaseId: "r1", CommitSha: req.GetCommitSha()}}}}
	if r.deployed {
		msgs = append(msgs, &kadranv1.DeployResponse{Event: &kadranv1.DeployResponse_Succeeded{Succeeded: &kadranv1.DeploySucceeded{ReleaseId: "r1", ImageId: "sha256:abc"}}})
	}
	return &installStream{msgs: msgs}, nil
}

var notesRecipe = catalog.App{
	ID: "notes", Name: "Notes", Port: 3000, Health: "/ok", Memory: 256, Download: 50, Commit: strings.Repeat("a", 40),
	Pin: catalog.Pin{Arch: []string{"amd64"}}, Volumes: []catalog.Volume{{Name: "data", Path: "/data"}},
	Env: map[string]string{"BASE": "{{url}}"}, Secrets: map[string]int{"ADMIN_PASSWORD": 16},
	Needs: []string{catalog.Postgres}, Login: catalog.Login{Kind: catalog.LoginSecret, User: "admin", Secret: "ADMIN_PASSWORD"},
}

func roomyServer() *installRPC {
	return &installRPC{
		host: &kadranv1.HostInfo{Architecture: "x86_64", MemoryAvailableBytes: 4 << 30},
		disk: proto.Uint64(50 << 30), deployed: true,
	}
}

func notesSpec(t *testing.T, args ...string) *kadranv1.AppSpec {
	t.Helper()
	c, _, _ := dbCLI()
	fs, o := c.appInstallFlags()
	if err := fs.Parse(append([]string{"-domain", "notes.example.org"}, args...)); err != nil {
		t.Fatal(err)
	}
	spec, err := c.recipeSpec(notesRecipe, o)
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func TestAppInstallRunsEveryStepInOrder(t *testing.T) {
	rpc, spec := roomyServer(), notesSpec(t, "-env", "EXTRA=1")
	c, out, _ := dbCLI()
	if code := c.tryInstall(t.Context(), rpc, notesRecipe, spec, ""); code != ExitOK {
		t.Fatalf("çıkış %d", code)
	}
	if want := []string{"app", "db", "deploy"}; !slices.Equal(rpc.calls, want) || rpc.commit != notesRecipe.Commit {
		t.Errorf("çağrılar %v, commit %s", rpc.calls, rpc.commit)
	}
	s := rpc.spec
	if s.GetAppId() != "notes" || s.GetGitBranch() != "catalog" || s.GetDockerfilePath() != "notes/Dockerfile" ||
		s.GetContainerPort() != 3000 || s.GetHealthPath() != "/ok" || s.GetReplicas() != 1 || s.GetWww() ||
		s.GetLimits().GetMemoryBytes() != 256<<20 || len(s.GetVolumes()) != 1 || s.GetVolumes()[0].GetMountPath() != "/data" {
		t.Errorf("tanım: %v", s)
	}
	password := s.GetEnv()["ADMIN_PASSWORD"]
	if s.GetEnv()["BASE"] != "https://notes.example.org" || s.GetEnv()["EXTRA"] != "1" || !regexp.MustCompile(`^[0-9a-f]{32}-Kd1$`).MatchString(password) {
		t.Errorf("ortam: %v", s.GetEnv())
	}
	for _, want := range []string{"https://notes.example.org", "User     : admin", "Password : " + password, "cannot show it again"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("çıktıda %q yok:\n%s", want, out)
		}
	}
}

// Kurulamayacak uygulama sunucuda yarım bir kayıt bırakmamalı.
func TestAppInstallStopsBeforeCreatingWhenItDoesNotFit(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(r *installRPC)
		want   string
	}{
		"bellek":  {func(r *installRPC) { r.host.MemoryAvailableBytes = 200 << 20 }, "256 MB of memory but the server has only 200 MB free"},
		"disk":    {func(r *installRPC) { r.disk = proto.Uint64(150 << 20) }, "about 200 MB of disk but the server has only 150 MB free"},
		"işlemci": {func(r *installRPC) { r.host.Architecture = "arm64" }, "no image for this server's processor (arm64, only amd64)"},
		"ad alınmış": {func(r *installRPC) {
			r.app = &kadranv1.GetAppResponse{App: &kadranv1.App{Spec: &kadranv1.AppSpec{AppId: "notes"}}}
		}, "choose another name with -name"},
	} {
		t.Run(name, func(t *testing.T) {
			rpc := roomyServer()
			tc.change(rpc)
			c, _, errOut := dbCLI()
			if code := c.tryInstall(t.Context(), rpc, notesRecipe, notesSpec(t), ""); code != ExitError || len(rpc.calls) != 0 {
				t.Errorf("çıkış %d, çağrılar %v", code, rpc.calls)
			}
			if !strings.Contains(errOut.String(), tc.want) {
				t.Errorf("%q yok:\n%s", tc.want, errOut)
			}
		})
	}
}

func TestAppInstallUnknownDiskIsOnlyAWarning(t *testing.T) {
	rpc := roomyServer()
	rpc.disk = nil
	c, _, errOut := dbCLI()
	if code := c.tryInstall(t.Context(), rpc, notesRecipe, notesSpec(t), ""); code != ExitOK || !strings.Contains(errOut.String(), "could not read the server's free disk") {
		t.Errorf("çıkış %d:\n%s", code, errOut)
	}
}

// Yarım kalan kurulum aynı komutla sürer; canlıya çıkmış uygulama ezilmez.
func TestAppInstallContinuesAnUnfinishedInstall(t *testing.T) {
	recipe, ok := catalog.Find(catalog.All()[0].ID)
	if !ok {
		t.Fatal("tarif yok")
	}
	recipe.Needs = []string{catalog.Postgres}
	source := &kadranv1.AppSpec{
		AppId: "notes", GitHost: catalog.GitHost, GitOwner: catalog.GitOwner, GitRepo: catalog.GitRepo,
		GitBranch: catalog.GitBranch, DockerfilePath: recipe.DockerfilePath(), Gate: proto.String(proxydrv.GateHash("ilk")),
		StartSeconds: proto.Uint32(0), StopFirst: proto.Bool(false),
	}
	rpc := roomyServer()
	rpc.app, rpc.ready = &kadranv1.GetAppResponse{App: &kadranv1.App{Spec: source}}, true
	c, out, _ := dbCLI()
	if code := c.tryInstall(t.Context(), rpc, recipe, &kadranv1.AppSpec{AppId: "notes"}, ""); code != ExitOK || !slices.Equal(rpc.calls, []string{"deploy"}) {
		t.Errorf("çıkış %d, çağrılar %v", code, rpc.calls)
	}
	// Parola ilk denemede yazıldı; bu koşudaki değer sunucudaki değil.
	if strings.Contains(out.String(), "Password ") || !strings.Contains(out.String(), "when it first ran") {
		t.Errorf("sunucudakiyle ilgisiz bir parola yazıldı:\n%s", out)
	}
	rpc.app.ActiveReleaseId, rpc.calls = proto.String("r1"), nil
	if code := c.tryInstall(t.Context(), rpc, recipe, &kadranv1.AppSpec{AppId: "notes"}, ""); code != ExitError || len(rpc.calls) != 0 {
		t.Errorf("canlı uygulama: çıkış %d, çağrılar %v", code, rpc.calls)
	}
}

// Girişi olmayan uygulama yalnız Kadran parolasının arkasında açılır.
func TestAppInstallProtectsAnAppWithoutALogin(t *testing.T) {
	recipe := notesRecipe
	recipe.Login, recipe.Needs = catalog.Login{Kind: catalog.LoginNone}, nil
	rpc := roomyServer()
	c, out, _ := dbCLI()
	if code := c.tryInstall(t.Context(), rpc, recipe, notesSpec(t), ""); code != ExitOK {
		t.Fatalf("çıkış %d", code)
	}
	m := regexp.MustCompile(`Password : ([a-z0-9]{26,})\n`).FindStringSubmatch(out.String())
	if m == nil || proxydrv.GateHash(m[1]) != rpc.spec.GetGate() {
		t.Errorf("yazılan parola kapınınki değil (%q):\n%s", rpc.spec.GetGate(), out)
	}

	rpc = roomyServer()
	rpc.oldGate = true
	c, out, errOut := dbCLI()
	if code := c.tryInstall(t.Context(), rpc, recipe, notesSpec(t), ""); code != ExitError || !slices.Equal(rpc.calls, []string{"app"}) ||
		!strings.Contains(errOut.String(), "NO password was set") || strings.Contains(out.String(), "Password") {
		t.Errorf("eski sunucu: çıkış %d, çağrılar %v\n%s%s", code, rpc.calls, out, errOut)
	}
	first := catalog.All()[0]
	recipe.ID = first.ID
	rpc.calls, rpc.app = nil, &kadranv1.GetAppResponse{App: &kadranv1.App{Spec: &kadranv1.AppSpec{
		AppId: "notes", GitHost: catalog.GitHost, GitOwner: catalog.GitOwner, GitRepo: catalog.GitRepo,
		GitBranch: catalog.GitBranch, DockerfilePath: first.DockerfilePath(), Domain: "notes.example.org",
		StartSeconds: proto.Uint32(0), StopFirst: proto.Bool(true),
	}}}
	if code := c.tryInstall(t.Context(), rpc, recipe, notesSpec(t), ""); code != ExitError || slices.Contains(rpc.calls, "deploy") {
		t.Errorf("eski sunucuda ikinci deneme uygulamayı açık kurdu: çıkış %d, çağrılar %v", code, rpc.calls)
	}

	// Sunucu arada yükseltildi: alan artık var ama boş.
	rpc.oldGate, rpc.calls = false, nil
	rpc.app.App.Spec.Gate = proto.String("")
	c, out, _ = dbCLI()
	if code := c.tryInstall(t.Context(), rpc, recipe, notesSpec(t), ""); code != ExitOK || !slices.Equal(rpc.calls, []string{"update", "deploy"}) {
		t.Errorf("yükseltilmiş sunucu: çıkış %d, çağrılar %v", code, rpc.calls)
	}
	if m := regexp.MustCompile(`Password : ([a-z0-9]{26,})\n`).FindStringSubmatch(out.String()); m == nil || proxydrv.GateHash(m[1]) != rpc.spec.GetGate() {
		t.Errorf("yarım kalan kurulum parolasını yazmadı:\n%s", out)
	}

	// Parolası olan yarım kurulum olduğu gibi sürer.
	rpc.calls, rpc.app.App.Spec.Gate = nil, proto.String(proxydrv.GateHash("ilk"))
	if code := c.tryInstall(t.Context(), rpc, recipe, notesSpec(t), ""); code != ExitOK || !slices.Equal(rpc.calls, []string{"deploy"}) {
		t.Errorf("parolalı yarım kurulum: çıkış %d, çağrılar %v", code, rpc.calls)
	}
}

func TestAppInstallExplainsTheFirstSignIn(t *testing.T) {
	for _, tc := range []struct {
		login catalog.Login
		want  string
	}{
		{catalog.Login{Kind: catalog.LoginSignup}, "create your account"},
		{catalog.Login{Kind: catalog.LoginDefault, User: "root@{{host}}", Password: "umami"}, "User     : root@notes.example.org\n  Password : umami\n  Everyone knows"},
		{catalog.Login{Kind: catalog.LoginLogs, User: "admin"}, "kadran logs notes"},
		{catalog.Login{Kind: catalog.LoginPublic}, "kadran app update -protect notes"},
	} {
		recipe := notesRecipe
		recipe.Login = tc.login
		c, out, _ := dbCLI()
		if code := c.tryInstall(t.Context(), roomyServer(), recipe, notesSpec(t), ""); code != ExitOK || !strings.Contains(out.String(), tc.want) {
			t.Errorf("%s: çıkış %d, %q yok:\n%s", tc.login.Kind, code, tc.want, out)
		}
	}
}

func TestAppInstallFailureSaysHowToContinue(t *testing.T) {
	rpc := roomyServer()
	rpc.deployed = false
	c, out, errOut := dbCLI()
	if code := c.tryInstall(t.Context(), rpc, notesRecipe, notesSpec(t), ""); code != ExitError || !strings.Contains(errOut.String(), "Run the same command again") {
		t.Errorf("çıkış %d:\n%s", code, errOut)
	}
	if !strings.Contains(out.String(), "Password :") {
		t.Error("yarıda kalan kurulumda parola hiç yazılmadı")
	}
}

func TestAppInstallNeedsADomainAndAKnownApp(t *testing.T) {
	for want, args := range map[string][]string{
		"-domain is required": {catalog.All()[0].ID},
		"not in the catalog":  {"-domain", "a.example.org", "no-such-app"},
		"usage: kadran app":   {},
	} {
		c, _, errOut := dbCLI()
		if code := c.runAppInstall(t.Context(), args); code != ExitUsage || !strings.Contains(errOut.String(), want) {
			t.Errorf("%v: çıkış %d:\n%s", args, code, errOut)
		}
	}
}

func TestCatalogSearch(t *testing.T) {
	first := catalog.All()[0]
	c, out, _ := dbCLI()
	if code := c.runCatalog(t.Context(), []string{"-json", strings.ToUpper(first.Name)}); code != ExitOK {
		t.Fatalf("çıkış %d", code)
	}
	var found []catalogEntry
	if err := json.Unmarshal(out.Bytes(), &found); err != nil || !slices.ContainsFunc(found, func(e catalogEntry) bool { return e.ID == first.ID }) {
		t.Errorf("%v: %s", err, out)
	}
	if code := c.runCatalog(t.Context(), []string{"no-such-app-here"}); code != ExitError {
		t.Errorf("boş arama: çıkış %d", code)
	}
}

func TestAppInstallGateUntilSetup(t *testing.T) {
	for _, tc := range []struct{ id, action, target string }{
		{"uptime-kuma", "create your account", ""},
		{"umami", "change the default password", "kimse@203.0.113.10"},
	} {
		rpc := roomyServer()
		rpc.host.Architecture = "amd64"
		c, out, errs := redirectCLI(rightDNS, &fakeRedirectRPC{})
		c.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
			return client.NewWithRPC(rpc), nil, nil
		}
		args := []string{"-domain", "example.com", "-" + skipDNSCheckFlag, "-name", "custom", tc.id}
		if tc.target != "" {
			args = append(args, tc.target)
		}
		code := c.runAppInstall(t.Context(), args)
		_, after, ok := strings.Cut(out.String(), "is installed:")
		m := printedGate.FindStringSubmatch(after)
		want := strings.TrimSpace("kadran app update -no-protect custom "+tc.target) + "\n"
		if code != ExitOK || !ok || m == nil || proxydrv.GateHash(m[1]) != rpc.spec.GetGate() || !strings.Contains(after, "Kadran password") || !strings.Contains(after, tc.action) || !strings.Contains(after, want) {
			t.Errorf("%s: %d, %s%s", tc.id, code, out, errs)
		}
	}
}

func TestResumeDomainMismatch(t *testing.T) {
	recipe := catalog.All()[0]
	spec := notesSpec(t)
	spec.DockerfilePath = recipe.DockerfilePath()
	stored := proto.CloneOf(spec)
	stored.Domain = "old.example.org"
	rpc := roomyServer()
	rpc.app = &kadranv1.GetAppResponse{App: &kadranv1.App{Spec: stored}}
	c, out, errs := dbCLI()
	if code := c.tryInstall(t.Context(), rpc, recipe, spec, "me@host"); code != ExitError || len(rpc.calls) > 0 || !strings.Contains(errs.String(), stored.Domain) || !strings.Contains(errs.String(), "kadran app update -domain "+spec.Domain+" notes me@host") || strings.Contains(out.String(), spec.Domain) {
		t.Errorf("%d %v: %s%s", code, rpc.calls, out, errs)
	}
}

func TestAppInstallWithoutHost(t *testing.T) {
	rpc := roomyServer()
	rpc.host = nil
	rpc.noHost = true
	c, _, errs := dbCLI()
	if code := c.tryInstall(t.Context(), rpc, notesRecipe, notesSpec(t), ""); code != ExitOK || !strings.Contains(errs.String(), "free disk") {
		t.Errorf("%d %s", code, errs)
	}
}

// Kaydı eski sunucuda açılmış kurulum, sunucu yükselince açılış ayarlarıyla sürer.
func TestResumeSavesTheStartSettings(t *testing.T) {
	recipe := catalog.All()[0]
	recipe.Login, recipe.Needs, recipe.Parts = catalog.Login{Kind: catalog.LoginLogs}, nil, nil
	spec := notesSpec(t)
	spec.DockerfilePath = recipe.DockerfilePath()
	stored := proto.CloneOf(spec)
	stored.StopFirst = proto.Bool(false)
	rpc := roomyServer()
	rpc.app = &kadranv1.GetAppResponse{App: &kadranv1.App{Spec: stored}}
	c, _, errs := dbCLI()
	if code := c.tryInstall(t.Context(), rpc, recipe, spec, ""); code != ExitOK || !slices.Equal(rpc.calls, []string{"update", "deploy"}) {
		t.Errorf("çıkış %d, çağrılar %v: %s", code, rpc.calls, errs)
	}
	stored.StopFirst, rpc.calls = nil, nil
	if code := c.tryInstall(t.Context(), rpc, recipe, spec, ""); code != ExitError || len(rpc.calls) != 0 || !strings.Contains(errs.String(), "older Kadran") {
		t.Errorf("eski sunucu: çıkış %d, çağrılar %v", code, rpc.calls)
	}
}

// Kök adresi sayfa vermeyen uygulamada (PocketBase, YOURLS) kullanıcı hata
// sayfasına gönderilmez.
func TestAppInstallShowsThePageThatOpens(t *testing.T) {
	recipe := notesRecipe
	recipe.Open, recipe.Login = "/admin/", catalog.Login{Kind: catalog.LoginSignup}
	c, out, _ := dbCLI()
	if code := c.tryInstall(t.Context(), roomyServer(), recipe, notesSpec(t), ""); code != ExitOK {
		t.Fatalf("çıkış %d", code)
	}
	for _, want := range []string{"is installed: https://notes.example.org/admin/\n", "HTTPS certificate", "first page: https://notes.example.org/admin/\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("%q yok:\n%s", want, out)
		}
	}
}

func TestResumeKeepsTheUsersStartSettings(t *testing.T) {
	for name, tc := range map[string]struct {
		seconds uint32
		stop    bool
		filled  bool
	}{
		"eski sunucuda düşmüş":   {0, false, true},
		"kullanıcı süre vermiş":  {600, false, false},
		"kullanıcı durdur demiş": {0, true, false},
	} {
		rpc := &installRPC{}
		wanted := &kadranv1.AppSpec{AppId: "notes", StartSeconds: proto.Uint32(300), StopFirst: proto.Bool(true)}
		stored := &kadranv1.AppSpec{AppId: "notes", StartSeconds: &tc.seconds, StopFirst: &tc.stop}
		rpc.app = &kadranv1.GetAppResponse{App: &kadranv1.App{Spec: stored}}
		if err := ensureStart(t.Context(), rpc, wanted, stored); err != nil || (rpc.lastUpdate != nil) != tc.filled {
			t.Errorf("%s: %v %v", name, rpc.lastUpdate, err)
		}
	}
}

func TestGeneratedPasswordIsShownBeforeAnOldServerStops(t *testing.T) {
	recipe := notesRecipe
	recipe.ID = catalog.All()[0].ID
	spec := notesSpec(t)
	spec.DockerfilePath = recipe.DockerfilePath()
	rpc := roomyServer()
	rpc.oldStart = true
	c, out, errs := dbCLI()
	if code := c.tryInstall(t.Context(), rpc, recipe, spec, ""); code == ExitOK || !strings.Contains(out.String(), spec.Env["ADMIN_PASSWORD"]) {
		t.Errorf("%d %s %s", code, out, errs)
	}
}

func TestCloudflareAfterRefusalChecks(t *testing.T) {
	const target = "kimse@203.0.113.10"
	for _, kind := range []string{"gate", "fit", "resume"} {
		f := &fakeCloudflare{}
		c, _, stderr, _ := cloudflareCLI(t, f, "")
		connected(t, c)
		rpc := roomyServer()
		c.dial = newRPCCLI(rpc).dial
		args := []string{"-domain", "app.example.com", "n8n", target}
		spec := notesSpec(t)
		spec.AppId, spec.DockerfilePath = "n8n", "n8n/Dockerfile"
		rpc.app = &kadranv1.GetAppResponse{App: &kadranv1.App{Spec: spec}}
		run := c.runAppInstall
		switch kind {
		case "gate":
			run = c.runAppUpdate
			args = append([]string{"-protect"}, args...)
		case "fit":
			rpc.app = nil
			rpc.host.MemoryAvailableBytes = 1
		}
		if code := run(t.Context(), args); code == ExitOK || len(f.added) != 0 {
			t.Errorf("%s: %d %v %s", kind, code, f.added, stderr)
		}
	}
}

// tryInstall, komutun bağlandıktan sonraki iki adımı: denetim ve kurulum.
func (c *cli) tryInstall(ctx context.Context, rpc kadranv1.KadranServiceClient, recipe catalog.App, spec *kadranv1.AppSpec, target string) int {
	stored, err := c.checkInstall(ctx, rpc, recipe, spec, target)
	if err != nil {
		return c.fail(err)
	}
	return c.install(ctx, rpc, recipe, spec, stored, target)
}
