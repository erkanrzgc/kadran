package cli

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/proxydrv"
)

// Eski sunucu www alanını bilse bile gate alanını düşürebilir.
type gateRPC struct {
	fakeRedirectRPC
	omitGate  bool
	omitParts bool
	updates   int
}

func (f *gateRPC) CreateApp(ctx context.Context, req *kadranv1.CreateAppRequest, opts ...grpc.CallOption) (*kadranv1.CreateAppResponse, error) {
	resp, err := f.fakeRedirectRPC.CreateApp(ctx, req, opts...)
	if err == nil && f.omitParts {
		resp.App.Spec.Parts = nil
	}
	if err == nil && f.omitGate {
		resp.App.Spec.Gate = nil
	}
	return resp, err
}

func (f *gateRPC) UpdateApp(ctx context.Context, req *kadranv1.UpdateAppRequest, opts ...grpc.CallOption) (*kadranv1.UpdateAppResponse, error) {
	f.updates++
	resp, err := f.fakeRedirectRPC.UpdateApp(ctx, req, opts...)
	if err != nil {
		return nil, err
	}
	if req.Domain == nil {
		resp.App.Spec.Domain = f.show.GetDomain()
	}
	if !f.omitGate {
		resp.App.Spec.Gate = req.Gate
		resp.GateDetail = "password setting applied"
	}
	return resp, nil
}

func (f *gateRPC) run(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	c, out, errOut := redirectCLI(rightDNS, &f.fakeRedirectRPC)
	c.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
		return client.NewWithRPC(f), nil, nil
	}
	code := c.runApp(t.Context(), append(args, "web", "kimse@203.0.113.10"))
	return code, out.String(), errOut.String()
}

var printedGate = regexp.MustCompile(`(?m)^\s*Password\s*:\s*([a-z0-9]{26,})$`)

func TestAppProtectOnce(t *testing.T) {
	for _, args := range [][]string{
		{"create", "-repo", "github.com/u/r", "-domain", "example.com", "-protect"},
		{"update", "-protect"},
	} {
		t.Run(args[0], func(t *testing.T) {
			rpc := &gateRPC{}
			rpc.show = &kadranv1.AppSpec{AppId: "web", Domain: "example.com", Gate: proto.String("")}
			code, out, stderr := rpc.run(t, args...)
			m := printedGate.FindStringSubmatch(out)
			if code != ExitOK || m == nil || strings.Count(out+stderr, m[1]) != 1 {
				t.Fatalf("çıkış %d, parola tam bir kez yazılmalı", code)
			}
			var request proto.Message = rpc.created
			hash := rpc.created.GetGate()
			if args[0] == "update" {
				request, hash = rpc.updated, rpc.updated.GetGate()
				if !strings.Contains(out, "password setting applied") {
					t.Error("sunucunun parola açıklaması eksik")
				}
			}
			wire, err := proto.Marshal(request)
			if err != nil || strings.Contains(string(wire), m[1]) || hash != proxydrv.GateHash(m[1]) || strings.Contains(out+stderr, hash) {
				t.Error("istek yalnızca yazılan parolanın özetini taşımalı, özet ekrana çıkmamalı")
			}
		})
	}
}

func TestProtectWithIgnoredSetting(t *testing.T) {
	file := filepath.Join(t.TempDir(), "parts.json")
	if err := os.WriteFile(file, []byte(`{"items":[{"name":"mysql","port":3306}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		setting string
		args    []string
	}{
		{"sleep", []string{"update", "-protect", "-sleep-after", "5m"}},
		{"parts", []string{"create", "-repo", "github.com/u/r", "-domain", "example.com", "-protect", "-parts", file}},
	} {
		rpc := &gateRPC{omitParts: true}
		rpc.show = &kadranv1.AppSpec{AppId: "web", Domain: "example.com", Gate: proto.String("")}
		code, out, stderr := rpc.run(t, tc.args...)
		m := printedGate.FindStringSubmatch(out)
		hash := rpc.created.GetGate() + rpc.updated.GetGate()
		if code != ExitError || !strings.Contains(stderr, tc.setting) || m == nil || strings.Count(out+stderr, m[1]) != 1 || proxydrv.GateHash(m[1]) != hash || strings.Contains(out+stderr, hash) {
			t.Errorf("%s: çıkış %d, parola yazıldı mı %t, hata %s", tc.setting, code, m != nil, stderr)
		}
	}
}

func TestAppNoProtect(t *testing.T) {
	rpc := &gateRPC{}
	rpc.show = &kadranv1.AppSpec{AppId: "web", Domain: "example.com", Gate: proto.String(proxydrv.GateHash("eski"))}
	code, out, stderr := rpc.run(t, "update", "-no-protect")
	if code != ExitOK || rpc.updated == nil || rpc.updated.Gate == nil || rpc.updated.GetGate() != "" ||
		printedGate.MatchString(out+stderr) || !strings.Contains(out, "password setting applied") {
		t.Fatalf("çıkış %d, parola açıkça kaldırılmalı ve yeni parola yazılmamalı", code)
	}
}

func TestAppProtectUsage(t *testing.T) {
	for _, args := range [][]string{
		{"create", "-repo", "github.com/u/r", "-domain", "example.com", "-protect", "-json"},
		{"create", "-repo", "github.com/u/r", "-protect"},
		{"update", "-protect", "-json"},
		{"update", "-protect", "-no-protect"},
	} {
		rpc := &gateRPC{}
		code, out, stderr := rpc.run(t, args...)
		if code != ExitUsage || rpc.created != nil || rpc.updated != nil || out != "" ||
			!strings.Contains(stderr, "-protect") || printedGate.MatchString(stderr) {
			t.Errorf("%v: sunucuya gitmeden reddedilmeliydi, çıkış %d", args, code)
		}
	}
}

func TestAppProtectUpdateNeedsDomain(t *testing.T) {
	for _, args := range [][]string{{"update", "-protect"}, {"update", "-protect", "-domain="}} {
		rpc := &gateRPC{}
		rpc.show = &kadranv1.AppSpec{AppId: "web", Gate: proto.String("")}
		code, out, stderr := rpc.run(t, args...)
		if code == ExitOK || printedGate.MatchString(out+stderr) || !strings.Contains(stderr, "domain") {
			t.Errorf("%v: alan adsız uygulama için çıkış %d, parola yazıldı mı %t", args, code, printedGate.MatchString(out+stderr))
		}
	}
}

func TestAppProtectOldServer(t *testing.T) {
	for _, tc := range []struct {
		args []string
		err  error
	}{
		{[]string{"create", "-repo", "github.com/u/r", "-domain", "example.com", "-protect"}, nil},
		{[]string{"update", "-protect", "-domain", "example.com"}, nil},
		{[]string{"update", "-protect", "-branch", "dev"}, nil},
		{[]string{"update", "-no-protect"}, nil},
		{[]string{"update", "-protect"}, oldServerEmptyUpdate},
		{[]string{"update", "-no-protect"}, oldServerEmptyUpdate},
	} {
		rpc := &gateRPC{omitGate: true}
		rpc.updateErr = tc.err
		rpc.show = &kadranv1.AppSpec{AppId: "web", Domain: "example.com"}
		code, out, stderr := rpc.run(t, tc.args...)
		if tc.args[0] == "update" && tc.args[1] == "-protect" && rpc.updates != 0 {
			t.Errorf("%v: eski sunucuya %d güncelleme gitti", tc.args, rpc.updates)
		}
		if code != ExitError || !strings.Contains(stderr, "NO password was set") ||
			!strings.Contains(stderr, "upgrade kadrand") || strings.Contains(stderr, "no field given") ||
			out != "" || printedGate.MatchString(stderr) {
			t.Errorf("%v: yükseltme hatası ve boş çıktı bekleniyordu, çıkış %d", tc.args, code)
		}
	}
}

func TestAppShowGate(t *testing.T) {
	hash := proxydrv.GateHash("örnek")
	for _, tc := range []struct {
		domain string
		gate   *string
		want   string
	}{
		{"example.com", &hash, "visitors need the Kadran password"},
		{"example.com", proto.String(""), "open to everyone who knows the address"},
		{"example.com", nil, ""},
		{"", &hash, ""},
	} {
		rpc := &gateRPC{}
		rpc.show = &kadranv1.AppSpec{AppId: "web", Domain: tc.domain, Gate: tc.gate}
		code, out, stderr := rpc.run(t, "show")
		line := regexp.MustCompile(`(?m)^ +Access +: (.*)$`).FindStringSubmatch(out)
		if code != ExitOK || strings.Contains(out+stderr, hash) || (tc.want == "") != (line == nil) || line != nil && line[1] != tc.want {
			t.Errorf("çıkış %d, erişim satırı %q, beklenen %q", code, line, tc.want)
		}
	}
}
