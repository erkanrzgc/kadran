package cli

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// buildRPC, derleme ayarını saklayan sunucu; old, alanı tanımayan.
type buildRPC struct {
	kadranv1.KadranServiceClient
	spec    *kadranv1.AppSpec
	updated *kadranv1.UpdateAppRequest
	old     bool
}

func (f *buildRPC) store(in *kadranv1.AppSpec) *kadranv1.App {
	f.spec = proto.CloneOf(in)
	switch {
	case f.old:
		f.spec.Build = nil
	case f.spec.Build == nil:
		f.spec.Build = &kadranv1.AppBuild{}
	}
	return &kadranv1.App{Spec: f.spec}
}

func (f *buildRPC) CreateApp(_ context.Context, in *kadranv1.CreateAppRequest, _ ...grpc.CallOption) (*kadranv1.CreateAppResponse, error) {
	return &kadranv1.CreateAppResponse{App: f.store(in.GetSpec())}, nil
}

func (f *buildRPC) GetApp(context.Context, *kadranv1.GetAppRequest, ...grpc.CallOption) (*kadranv1.GetAppResponse, error) {
	return &kadranv1.GetAppResponse{App: &kadranv1.App{Spec: f.spec}}, nil
}

func (f *buildRPC) UpdateApp(_ context.Context, in *kadranv1.UpdateAppRequest, _ ...grpc.CallOption) (*kadranv1.UpdateAppResponse, error) {
	f.updated = in
	next := proto.CloneOf(f.spec)
	if in.Build != nil {
		next.Build = in.Build
	}
	return &kadranv1.UpdateAppResponse{App: f.store(next)}, nil
}

func buildCLI(rpc *buildRPC) (*cli, *strings.Builder) {
	c, out := newRPCCLI(rpc), &strings.Builder{}
	c.stdout, c.stderr = out, out
	return c, out
}

func TestCreateWithAutoBuild(t *testing.T) {
	rpc := &buildRPC{}
	c, out := buildCLI(rpc)
	args := []string{"-repo", "github.com/u/r", "-auto-build", "-build-type", "node", "-start", "npm run serve", "web"}
	if code := c.runAppCreate(t.Context(), args); code != ExitOK {
		t.Fatalf("çıkış %d\n%s", code, out)
	}
	if b := rpc.spec.GetBuild(); !b.GetAuto() || b.GetKind() != "node" || b.GetStart() != "npm run serve" {
		t.Errorf("tanım: %v", b)
	}
	if !strings.Contains(out.String(), "without a Dockerfile · Node.js · start: npm run serve") {
		t.Errorf("çıktı:\n%s", out)
	}
	out.Reset()
	if code := c.runAppShow(t.Context(), []string{"web"}); code != ExitOK || !strings.Contains(out.String(), "start: npm run serve") {
		t.Errorf("app show:\n%s", out)
	}
}

func TestCreateBuildFlagsAreChecked(t *testing.T) {
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"tür tek başına":   {[]string{"-repo", "github.com/u/r", "-build-type", "go", "web"}, "-auto-build"},
		"komut tek başına": {[]string{"-repo", "github.com/u/r", "-start", "x", "web"}, "-auto-build"},
		"bilinmeyen tür":   {[]string{"-repo", "github.com/u/r", "-auto-build", "-build-type", "php", "web"}, "go, python, node, spa, static"},
		"Dockerfile ile":   {[]string{"-repo", "github.com/u/r", "-auto-build", "-dockerfile", "a/Dockerfile", "web"}, "-dockerfile"},
		"imaj ile":         {[]string{"-image", "nginx", "-auto-build", "web"}, "-image and -auto-build"},
	} {
		t.Run(name, func(t *testing.T) {
			rpc := &buildRPC{}
			cl, out := buildCLI(rpc)
			if code := cl.runAppCreate(t.Context(), c.args); code != ExitUsage || rpc.spec != nil || !strings.Contains(out.String(), c.want) {
				t.Errorf("çıkış %d, kayıt %v\n%s", code, rpc.spec, out)
			}
		})
	}
}

// Eski sunucu alanı sessizce atar: kaydedilmiş gibi davranılmaz.
func TestOldServerDoesNotClaimAutoBuild(t *testing.T) {
	rpc := &buildRPC{old: true}
	c, out := buildCLI(rpc)
	if code := c.runAppCreate(t.Context(), []string{"-repo", "github.com/u/r", "-auto-build", "web"}); code == ExitOK || !strings.Contains(out.String(), "older Kadran") {
		t.Errorf("çıkış %d\n%s", code, out)
	}
	out.Reset()
	if code := c.runAppUpdate(t.Context(), []string{"-auto-build", "web"}); code == ExitOK || rpc.updated != nil || !strings.Contains(out.String(), "older Kadran") {
		t.Errorf("çıkış %d, istek %v\n%s", code, rpc.updated, out)
	}
}

// Sunucu üç alanı birlikte değiştirir: verilmeyen alan bugünkü değerini korur.
func TestUpdateKeepsTheOtherBuildSettings(t *testing.T) {
	now := &kadranv1.AppBuild{Auto: true, Kind: "node", Start: "npm start"}
	for name, c := range map[string]struct {
		now  *kadranv1.AppBuild
		args []string
		want *kadranv1.AppBuild
	}{
		"aç":            {&kadranv1.AppBuild{}, []string{"-auto-build"}, &kadranv1.AppBuild{Auto: true}},
		"açıkken aç":    {now, []string{"-auto-build"}, now},
		"yalnız komut":  {now, []string{"-start", "node x.js"}, &kadranv1.AppBuild{Auto: true, Kind: "node", Start: "node x.js"}},
		"komutu bırak":  {now, []string{"-start", ""}, &kadranv1.AppBuild{Auto: true, Kind: "node"}},
		"yalnız tür":    {now, []string{"-build-type", "python"}, &kadranv1.AppBuild{Auto: true, Kind: "python", Start: "npm start"}},
		"türü bırak":    {now, []string{"-build-type", ""}, &kadranv1.AppBuild{Auto: true, Start: "npm start"}},
		"kapat":         {now, []string{"-no-auto-build"}, &kadranv1.AppBuild{}},
		"başka bir şey": {now, []string{"-health-path", "/x"}, now},
	} {
		t.Run(name, func(t *testing.T) {
			rpc := &buildRPC{spec: &kadranv1.AppSpec{AppId: "web", GitHost: "github.com", Build: proto.CloneOf(c.now)}}
			cl, out := buildCLI(rpc)
			if code := cl.runAppUpdate(t.Context(), append(c.args, "web")); code != ExitOK || !proto.Equal(rpc.spec.GetBuild(), c.want) {
				t.Errorf("çıkış %d, kayıt %v\n%s", code, rpc.spec.GetBuild(), out)
			}
		})
	}
	for name, args := range map[string][]string{
		"kapalıyken komut": {"-start", "x"}, "ikisi birden": {"-auto-build", "-no-auto-build"}, "kapat ve komut": {"-no-auto-build", "-start", "x"},
	} {
		rpc := &buildRPC{spec: &kadranv1.AppSpec{AppId: "web", Build: &kadranv1.AppBuild{}}}
		cl, out := buildCLI(rpc)
		if code := cl.runAppUpdate(t.Context(), append(args, "web")); code == ExitOK || rpc.updated != nil {
			t.Errorf("%s: çıkış %d, istek %v\n%s", name, code, rpc.updated, out)
		}
	}
}
