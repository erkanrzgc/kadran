package api

import (
	"errors"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// Sınır dağıtım beklemeden vekile gider; aynı değerin yinelenmesi yarım kalan
// yüklemeyi onarır.
func TestRequestLimitReachesTheProxy(t *testing.T) {
	rec := &fakeReconciler{}
	srv, db := newUpdateServer(t, rec)
	spec := testSpec()
	spec.RequestLimit = 300
	created, err := srv.CreateApp(t.Context(), &kadranv1.CreateAppRequest{Spec: spec})
	if err != nil || created.GetApp().GetSpec().GetRequestLimit() != 300 {
		t.Fatalf("%v, %v", created, err)
	}
	calls := rec.calls
	for _, limit := range []uint32{60, 60, 0} {
		calls++
		resp := update(t, srv, &kadranv1.UpdateAppRequest{AppId: spec.AppId, RequestLimit: &limit})
		if resp.GetApp().GetSpec().GetRequestLimit() != limit || rec.calls != calls || resp.GetProxyDetail() != "" {
			t.Fatalf("%d: %v, uzlaştırma %d", limit, resp, rec.calls)
		}
	}
	branch := "dev"
	if update(t, srv, &kadranv1.UpdateAppRequest{AppId: spec.AppId, GitBranch: &branch}); rec.calls != calls {
		t.Error("ilgisiz değişiklik vekili yükledi")
	}
	all := ""
	for _, r := range auditActions(t, db) {
		all += r.ParamsJSON
	}
	for _, want := range []string{`"request_limit":"300"`, `"request_limit":"60"`, `"request_limit":"0"`} {
		if !strings.Contains(all, want) {
			t.Errorf("denetimde %s yok: %s", want, all)
		}
	}
}

func TestRequestLimitIsRefusedOrReported(t *testing.T) {
	rec := &fakeReconciler{}
	srv, _ := newUpdateServer(t, rec)
	spec := testSpec()
	mustCreateApp(t, srv, spec)
	for _, limit := range []uint32{1, 29, 100_001} {
		if _, err := srv.UpdateApp(t.Context(), &kadranv1.UpdateAppRequest{AppId: spec.AppId, RequestLimit: &limit}); err == nil {
			t.Errorf("%d kabul edildi", limit)
		}
	}
	rec.err = errors.New("vekil yok")
	limit := uint32(60)
	_, err := srv.UpdateApp(t.Context(), &kadranv1.UpdateAppRequest{AppId: spec.AppId, RequestLimit: &limit})
	if status.Code(err) != codes.Unavailable || !strings.Contains(err.Error(), "request limit SAVED") {
		t.Errorf("vekil yüklenmeyince: %v", err)
	}
}
