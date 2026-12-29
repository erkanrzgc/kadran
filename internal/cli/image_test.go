package cli

import (
	"context"
	"io"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/registry/registrytest"
)

// imageRPC, imajdan kurulan uygulamanın gördüğü sunucu.
type imageRPC struct {
	kadranv1.KadranServiceClient
	spec     *kadranv1.AppSpec // GetApp ne diyor
	created  *kadranv1.AppSpec
	updated  *kadranv1.UpdateAppRequest
	deployed *kadranv1.DeployRequest
	arch     string
	old      bool // imaj alanını tanımayan sunucu
}

func (f *imageRPC) GetSystemInfo(context.Context, *kadranv1.GetSystemInfoRequest, ...grpc.CallOption) (*kadranv1.GetSystemInfoResponse, error) {
	return &kadranv1.GetSystemInfoResponse{Host: &kadranv1.HostInfo{Architecture: f.arch}}, nil
}

func (f *imageRPC) CreateApp(_ context.Context, in *kadranv1.CreateAppRequest, _ ...grpc.CallOption) (*kadranv1.CreateAppResponse, error) {
	f.created = in.GetSpec()
	return &kadranv1.CreateAppResponse{App: &kadranv1.App{Spec: in.GetSpec()}}, nil
}

func (f *imageRPC) GetApp(context.Context, *kadranv1.GetAppRequest, ...grpc.CallOption) (*kadranv1.GetAppResponse, error) {
	return &kadranv1.GetAppResponse{App: &kadranv1.App{Spec: f.spec}}, nil
}

func (f *imageRPC) UpdateApp(_ context.Context, in *kadranv1.UpdateAppRequest, _ ...grpc.CallOption) (*kadranv1.UpdateAppResponse, error) {
	f.updated = in
	out := proto.CloneOf(f.spec)
	if !f.old {
		out.Image, out.ImageUser = in.GetImage(), in.GetImageUser()
	}
	return &kadranv1.UpdateAppResponse{App: &kadranv1.App{Spec: out}}, nil
}

func (f *imageRPC) Deploy(_ context.Context, in *kadranv1.DeployRequest, _ ...grpc.CallOption) (grpc.ServerStreamingClient[kadranv1.DeployResponse], error) {
	f.deployed = in
	return &fakeDeployStream{msgs: []*kadranv1.DeployResponse{
		{Event: &kadranv1.DeployResponse_Accepted{Accepted: &kadranv1.DeployAccepted{ReleaseId: "r1", CommitSha: strings.Repeat("a", 40)}}},
		{Event: &kadranv1.DeployResponse_Succeeded{Succeeded: &kadranv1.DeploySucceeded{ReleaseId: "r1", ImageId: "sha256:abc"}}},
	}, err: io.EOF}, nil
}

func newRPCCLI(rpc kadranv1.KadranServiceClient) *cli {
	c, _, _ := newTestCLI("")
	c.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
		return client.NewWithRPC(rpc), nil, nil
	}
	return c
}

// imageCLI, tek imaj veren bir kayıt defterine bağlı istemci; dönen değer
// imajın özeti.
func imageCLI(t *testing.T, rpc *imageRPC, config string) (*cli, *strings.Builder, string) {
	t.Helper()
	c := newRPCCLI(rpc)
	out := &strings.Builder{}
	c.stdout, c.stderr = out, out
	digest := ""
	c.registry, digest = registrytest.New(t, config)
	return c, out, digest
}

const plainImage = `{"User":"1000","ExposedPorts":{"3000/tcp":{}},"Volumes":{"/data":{}}}`

func TestCreateFromAnImageReadsItFirst(t *testing.T) {
	rpc := &imageRPC{arch: "x86_64"}
	c, out, _ := imageCLI(t, rpc, plainImage)
	if code := c.runAppCreate(t.Context(), []string{"-image", "ghcr.io/ben/web:1", "web"}); code != ExitOK {
		t.Fatalf("çıkış %d\n%s", code, out)
	}
	s := rpc.created
	if s.GetImage() != "ghcr.io/ben/web:1" || s.GetContainerPort() != 3000 || s.GetGitHost() != "" || s.GetGitBranch() != "" {
		t.Errorf("tanım: %v", s)
	}
	for _, want := range []string{"ghcr.io/ben/web:1 (ready-made image)", "-volume data:/data"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("%q söylenmedi:\n%s", want, out)
		}
	}
}

func TestCreateFromAnImageStopsBeforeTheServer(t *testing.T) {
	root := `{"ExposedPorts":{"80/tcp":{}}}`
	for name, tc := range map[string]struct {
		config string
		args   []string
		want   string
	}{
		"root":              {root, []string{"-image", "ghcr.io/ben/web:1"}, "runs as root"},
		"root istenmiş":     {root, []string{"-image", "ghcr.io/ben/web:1", "-user", "0"}, "not 0"},
		"iki port":          {`{"User":"1","ExposedPorts":{"80/tcp":{},"443/tcp":{}}}`, []string{"-image", "ghcr.io/ben/web:1"}, "80 443"},
		"portsuz":           {`{"User":"1"}`, []string{"-image", "ghcr.io/ben/web:1"}, "-port"},
		"olmayan imaj":      {plainImage, []string{"-image", "ghcr.io/ben/web:2"}, "no such public image"},
		"adlı kullanıcı":    {`{"User":"node","ExposedPorts":{"80/tcp":{}}}`, []string{"-image", "ghcr.io/ben/web:1", "-volume", "data:/data"}, "user's number"},
		"depo ile birlikte": {plainImage, []string{"-image", "ghcr.io/ben/web:1", "-repo", "github.com/u/r"}, "cannot be used together"},
		"imajsız kullanıcı": {plainImage, []string{"-repo", "github.com/u/r", "-user", "1000"}, "use it with -image"},
	} {
		rpc := &imageRPC{arch: "amd64"}
		c, out, _ := imageCLI(t, rpc, tc.config)
		if code := c.runAppCreate(t.Context(), append(tc.args, "web")); code == ExitOK || rpc.created != nil || !strings.Contains(out.String(), tc.want) {
			t.Errorf("%s: çıkış %d, uygulama açıldı mı %v\n%s", name, code, rpc.created != nil, out)
		}
	}
	rpc := &imageRPC{arch: "aarch64"}
	c, out, _ := imageCLI(t, rpc, plainImage)
	if code := c.runAppCreate(t.Context(), []string{"-image", "ghcr.io/ben/web:1", "web"}); code == ExitOK || rpc.created != nil || !strings.Contains(out.String(), "processor (aarch64, only amd64)") {
		t.Errorf("işlemci uyuşmadı ama kuruldu: %d\n%s", code, out)
	}
	rpc = &imageRPC{arch: "amd64"}
	c, out, _ = imageCLI(t, rpc, root)
	if code := c.runAppCreate(t.Context(), []string{"-image", "ghcr.io/ben/web:1", "-user", "1000", "-port", "8081", "web"}); code != ExitOK || rpc.created.GetImageUser() != "1000" || rpc.created.GetContainerPort() != 8081 {
		t.Errorf("-user ve -port ile kurulmalıydı: %d %v\n%s", code, rpc.created, out)
	}
}

func imageAppSpec() *kadranv1.AppSpec {
	return &kadranv1.AppSpec{AppId: "web", GitHost: "github.com", GitOwner: "kadran.image", GitRepo: "web", GitBranch: "image", Image: "ghcr.io/ben/web:1"}
}

func TestDeployResolvesTheTagAgain(t *testing.T) {
	rpc := &imageRPC{arch: "amd64", spec: imageAppSpec()}
	c, out, digest := imageCLI(t, rpc, plainImage)
	if code := c.runDeploy(t.Context(), []string{"web"}); code != ExitOK {
		t.Fatalf("çıkış %d\n%s", code, out)
	}
	if rpc.deployed.GetImageDigest() != digest || rpc.deployed.GetCommitSha() != "" {
		t.Errorf("istek: %v", rpc.deployed)
	}
	if !strings.Contains(out.String(), "ghcr.io/ben/web:1") || strings.Contains(out.String(), "commit") {
		t.Errorf("çıktı imajı söylemeli, commit dememeli:\n%s", out)
	}
	if code := c.runDeploy(t.Context(), []string{"-branch", "main", "web"}); code == ExitOK {
		t.Error("-branch kabul edildi")
	}
	// İmaj sonradan root'a dönmüş olabilir: dağıtım da denetler.
	rpc = &imageRPC{arch: "amd64", spec: imageAppSpec()}
	c, out, _ = imageCLI(t, rpc, `{"User":"0"}`)
	if code := c.runDeploy(t.Context(), []string{"web"}); code == ExitOK || rpc.deployed != nil || !strings.Contains(out.String(), "runs as root") {
		t.Errorf("root imaj dağıtıldı: %d\n%s", code, out)
	}
}

// CI'ın anahtarı uygulama tanımını okuyamaz: özet verilince hiçbir şey okunmaz.
func TestDeployWithADigestReadsNothing(t *testing.T) {
	rpc := &imageRPC{} // GetApp'in dönecek tanımı yok
	c := newRPCCLI(rpc)
	want := registrytest.Digest("x")
	if code := c.runDeploy(t.Context(), []string{"-digest", want, "web"}); code != ExitOK || rpc.deployed.GetImageDigest() != want {
		t.Errorf("çıkış %d, istek %v", code, rpc.deployed)
	}
	for _, args := range [][]string{{"-digest", "latest", "web"}, {"-digest", want, "-commit", strings.Repeat("a", 40), "web"}, {"-digest", want, "-branch", "main", "web"}} {
		rpc.deployed = nil
		if code := c.runDeploy(t.Context(), args); code == ExitOK || rpc.deployed != nil {
			t.Errorf("%v kabul edildi", args)
		}
	}
}

func TestUpdateChangesTheImage(t *testing.T) {
	rpc := &imageRPC{spec: imageAppSpec()}
	c, out, _ := imageCLI(t, rpc, plainImage)
	if code := c.runAppUpdate(t.Context(), []string{"-image", "ghcr.io/ben/web:1", "-user", "1000", "web"}); code != ExitOK || rpc.updated.GetImage() != "ghcr.io/ben/web:1" || rpc.updated.GetImageUser() != "1000" {
		t.Errorf("çıkış %d, istek %v\n%s", code, rpc.updated, out)
	}
	if !strings.Contains(out.String(), "used by the next deploy") {
		t.Errorf("dağıtım gerektiği söylenmedi:\n%s", out)
	}
	rpc.updated = nil
	if code := c.runAppUpdate(t.Context(), []string{"-image", "ghcr.io/ben/web:9", "web"}); code == ExitOK || rpc.updated != nil {
		t.Error("olmayan imaj kaydedildi")
	}
	rpc.old = true
	if code := c.runAppUpdate(t.Context(), []string{"-user", "1000", "web"}); code == ExitOK || !strings.Contains(out.String(), "upgrade the server") {
		t.Errorf("eski sunucu fark edilmedi:\n%s", out)
	}
}

func TestServerPlatformChoosesImageConfig(t *testing.T) {
	rpc := &imageRPC{arch: "aarch64", spec: imageAppSpec()}
	c, out, _ := imageCLI(t, rpc, plainImage)
	c.registry, _ = registrytest.Multi(t, plainImage, `{"User":"1001","ExposedPorts":{"8081/tcp":{}},"Volumes":{"/arm":{}}}`)
	if code := c.runAppCreate(t.Context(), []string{"-image", "ghcr.io/ben/web:1", "web"}); code != ExitOK || rpc.created.GetContainerPort() != 8081 || !strings.Contains(out.String(), "/arm") {
		t.Errorf("arm64: %v %s", rpc.created, out)
	}
	c.registry, _ = registrytest.Multi(t, plainImage, `{"User":"root"}`)
	if code := c.runDeploy(t.Context(), []string{"web"}); code == ExitOK || rpc.deployed != nil || !strings.Contains(out.String(), "runs as root") {
		t.Errorf("arm64: %s", out)
	}
}

func TestImageUpdateChecksSourceFirst(t *testing.T) {
	for _, args := range [][]string{{"-user", "1000"}, {"-image", "ghcr.io/ben/web:1"}} {
		rpc := &imageRPC{spec: &kadranv1.AppSpec{AppId: "web"}, old: true}
		c, out, _ := imageCLI(t, rpc, plainImage)
		if code := c.runAppUpdate(t.Context(), append(args, "-domain", "a.example.org", "-skip-dns-check", "web")); code == ExitOK || rpc.updated != nil {
			t.Errorf("%v: %v %s", args, rpc.updated, out)
		}
	}
}
