package api

import (
	"errors"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func TestSitePagesReachTheProxyWithoutADeploy(t *testing.T) {
	rec := &fakeReconciler{}
	srv, db := newUpdateServer(t, rec)
	spec := testSpec()
	spec.Domain = "blog.example.com"
	mustCreateApp(t, srv, spec)
	calls := rec.calls
	want := &kadranv1.SitePages{Maintenance: true, MaintenanceTitle: "Bakım", ErrorTitle: "Kapalı", ErrorText: "Gizli değil"}
	resp := update(t, srv, &kadranv1.UpdateAppRequest{AppId: spec.AppId, Pages: want})
	if !proto.Equal(resp.GetApp().GetSpec().GetPages(), want) || rec.calls != calls+1 {
		t.Fatalf("%v, uzlaştırma %d", resp, rec.calls-calls)
	}
	if !strings.Contains(resp.GetPagesDetail(), "maintenance page") {
		t.Errorf("%q", resp.GetPagesDetail())
	}
	resp = update(t, srv, &kadranv1.UpdateAppRequest{AppId: spec.AppId, Pages: &kadranv1.SitePages{}})
	if resp.GetApp().GetSpec().GetPages().GetMaintenance() || !strings.Contains(resp.GetPagesDetail(), "reaches the app") {
		t.Errorf("%v", resp)
	}
	last := auditActions(t, db)
	if got := last[len(last)-1].ParamsJSON; !strings.Contains(got, `"maintenance":"false"`) {
		t.Errorf("denetim %s", got)
	}
}

func TestSitePagesAreRefusedOrReported(t *testing.T) {
	rec := &fakeReconciler{}
	srv, _ := newUpdateServer(t, rec)
	spec := testSpec()
	spec.Domain = "blog.example.com"
	mustCreateApp(t, srv, spec)
	for name, p := range map[string]*kadranv1.SitePages{
		"uzun başlık":    {MaintenanceTitle: strings.Repeat("a", 81)},
		"satır sonu":     {ErrorTitle: "a", ErrorText: "a\nb"},
		"başlıksız hata": {ErrorText: "metin"},
	} {
		if _, err := srv.UpdateApp(t.Context(), &kadranv1.UpdateAppRequest{AppId: spec.AppId, Pages: p}); status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	rec.err = errors.New("vekil yok")
	_, err := srv.UpdateApp(t.Context(), &kadranv1.UpdateAppRequest{AppId: spec.AppId, Pages: &kadranv1.SitePages{Maintenance: true}})
	if status.Code(err) != codes.Unavailable || !strings.Contains(err.Error(), "site pages SAVED") {
		t.Errorf("%v", err)
	}
}

func TestMaintenanceNeedsADomain(t *testing.T) {
	srv, _ := newUpdateServer(t, &fakeReconciler{})
	spec := testSpec()
	spec.Domain = ""
	mustCreateApp(t, srv, spec)
	_, err := srv.UpdateApp(t.Context(), &kadranv1.UpdateAppRequest{AppId: spec.AppId, Pages: &kadranv1.SitePages{Maintenance: true}})
	if status.Code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "no domain") {
		t.Error(err)
	}
}
