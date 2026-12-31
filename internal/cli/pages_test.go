package cli

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

type pagesRPC struct {
	mcpRPC
	now  *kadranv1.SitePages
	lost bool
	got  *kadranv1.UpdateAppRequest
}

func (p *pagesRPC) GetApp(_ context.Context, r *kadranv1.GetAppRequest, _ ...grpc.CallOption) (*kadranv1.GetAppResponse, error) {
	return &kadranv1.GetAppResponse{App: &kadranv1.App{Spec: &kadranv1.AppSpec{AppId: r.GetAppId(), Pages: p.now}}}, nil
}

func (p *pagesRPC) UpdateApp(_ context.Context, r *kadranv1.UpdateAppRequest, _ ...grpc.CallOption) (*kadranv1.UpdateAppResponse, error) {
	p.got = r
	resp := &kadranv1.UpdateAppResponse{App: &kadranv1.App{Spec: &kadranv1.AppSpec{AppId: r.GetAppId()}}, PagesDetail: "sayfa durumu"}
	if !p.lost {
		resp.App.Spec.Pages = r.GetPages()
	}
	return resp, nil
}

func TestPagesUpdate(t *testing.T) {
	texts := &kadranv1.SitePages{MaintenanceTitle: "Bakım", MaintenanceText: "Az kaldı", ErrorTitle: "Kapalı", ErrorText: "Birazdan"}
	for name, tc := range map[string]struct {
		args []string
		now  *kadranv1.SitePages
		lost bool
		code int
		says string
		want *kadranv1.SitePages
	}{
		"aç, metinler kalır": {args: []string{"-maintenance"}, now: texts, says: "sayfa durumu",
			want: &kadranv1.SitePages{Maintenance: true, MaintenanceTitle: "Bakım", MaintenanceText: "Az kaldı", ErrorTitle: "Kapalı", ErrorText: "Birazdan"}},
		"kapat":             {args: []string{"-maintenance=false"}, now: &kadranv1.SitePages{Maintenance: true}, want: &kadranv1.SitePages{}},
		"metin":             {args: []string{"-error-title", "Yok", "-error-text", "x"}, now: &kadranv1.SitePages{}, want: &kadranv1.SitePages{ErrorTitle: "Yok", ErrorText: "x"}},
		"boş başlık siler":  {args: []string{"-error-title", "", "-maintenance-title="}, now: texts, want: &kadranv1.SitePages{}},
		"eski sunucu":       {args: []string{"-maintenance"}, code: ExitError, says: "upgrade the server"},
		"sunucu kaydetmedi": {args: []string{"-maintenance"}, now: &kadranv1.SitePages{}, lost: true, code: ExitError, says: "nothing was saved", want: &kadranv1.SitePages{Maintenance: true}},
		"bozuk değer":       {args: []string{"-maintenance=belki"}, code: ExitUsage, says: "-maintenance=false"},
	} {
		t.Run(name, func(t *testing.T) {
			cl, out, stderr := newTestCLI("")
			rpc := &pagesRPC{now: tc.now, lost: tc.lost}
			cl.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
				return client.NewWithRPC(rpc), nil, nil
			}
			code := cl.runAppUpdate(t.Context(), append(tc.args, "web"))
			if text := out.String() + stderr.String(); code != tc.code || !strings.Contains(text, tc.says) {
				t.Errorf("çıkış %d, %s", code, text)
			}
			if !proto.Equal(rpc.got.GetPages(), tc.want) {
				t.Errorf("istek %v", rpc.got)
			}
		})
	}
}

func TestPagesShow(t *testing.T) {
	c, out, _ := newTestCLI("")
	c.printApp(&kadranv1.GetAppResponse{App: &kadranv1.App{Spec: &kadranv1.AppSpec{AppId: "web",
		Pages: &kadranv1.SitePages{Maintenance: true, ErrorTitle: "Kapalı"}}}})
	if s := out.String(); !strings.Contains(s, "Maintenance: ON") || !strings.Contains(s, `"Kapalı"`) {
		t.Error(s)
	}
}

type deleteRPC struct {
	mcpRPC
	got *kadranv1.DeleteAppRequest
}

func (d *deleteRPC) DeleteApp(_ context.Context, r *kadranv1.DeleteAppRequest, _ ...grpc.CallOption) (*kadranv1.DeleteAppResponse, error) {
	d.got = r
	return &kadranv1.DeleteAppResponse{AppId: r.GetAppId(), VolumesKept: []string{"data"}}, nil
}

func TestAppDeleteServices(t *testing.T) {
	for args, want := range map[string]*kadranv1.DeleteAppRequest{
		"web":                              {AppId: "web"},
		"-live -services web":              {AppId: "web", Live: true, Services: true},
		"-live -services -skip-backup web": {AppId: "web", Live: true, Services: true, SkipBackup: true},
		"-live -skip-backup web":           nil,
	} {
		cl, out, _ := newTestCLI("")
		rpc := &deleteRPC{}
		cl.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
			return client.NewWithRPC(rpc), nil, nil
		}
		code := cl.runAppDelete(t.Context(), strings.Fields(args))
		if (code == ExitOK) != (want != nil) || want != nil && !proto.Equal(rpc.got, want) || want == nil && rpc.got != nil {
			t.Errorf("%s: çıkış %d, %v", args, code, rpc.got)
		}
		if want != nil && !strings.Contains(out.String(), "kadran leftovers remove web") {
			t.Errorf("%s: %s", args, out)
		}
	}
}
