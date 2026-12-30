package api

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func TestAppGateRejectsInvalidHash(t *testing.T) {
	rec := &fakeReconciler{}
	srv, db := newUpdateServer(t, rec)
	ctx := t.Context()
	spec := testSpec()
	spec.Domain = "example.com"
	bad := []string{strings.Repeat("f", 63), strings.Repeat("0", 65), strings.Repeat("A", 64), strings.Repeat("z", 64)}
	for _, hash := range bad {
		spec.Gate = strp(hash)
		_, err := srv.CreateApp(ctx, &kadranv1.CreateAppRequest{Spec: spec})
		if status.Code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "gate") {
			t.Errorf("CreateApp(%q): %v", hash, err)
		}
	}
	spec.Gate = nil
	mustCreateApp(t, srv, spec)
	for _, hash := range bad {
		_, err := srv.UpdateApp(ctx, &kadranv1.UpdateAppRequest{AppId: spec.AppId, Gate: strp(hash)})
		if status.Code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "gate") {
			t.Errorf("UpdateApp(%q): %v", hash, err)
		}
	}
	app, err := db.GetApp(ctx, spec.AppId)
	if err != nil || app.Gate != "" || rec.calls != 0 {
		t.Fatalf("geçersiz istekten sonra gate %q, uzlaştırma %d, hata %v", app.Gate, rec.calls, err)
	}
}

func TestAppGateResponseAndReconcile(t *testing.T) {
	rec := &fakeReconciler{}
	srv, _ := newUpdateServer(t, rec)
	ctx := t.Context()
	spec := testSpec()
	spec.Domain = "example.com"
	created, err := srv.CreateApp(ctx, &kadranv1.CreateAppRequest{Spec: spec})
	if err != nil {
		t.Fatal(err)
	}
	check := func(app *kadranv1.App, want string) {
		t.Helper()
		s := app.GetSpec()
		if s == nil || s.Gate == nil || s.GetGate() != want {
			t.Fatalf("yanıtta gate eksik veya yanlış, beklenen %q", want)
		}
	}
	check(created.GetApp(), "")
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, step := range []struct {
		gate, detail string
		calls        int
	}{
		{a, "need the password", 1},
		{a, "", 2},
		{b, "need the password", 3},
		{"", "password was removed", 4},
		{"", "", 5},
	} {
		resp := update(t, srv, &kadranv1.UpdateAppRequest{AppId: spec.AppId, Gate: strp(step.gate)})
		check(resp.GetApp(), step.gate)
		detail := resp.GetGateDetail()
		if rec.calls != step.calls || (step.detail == "" && detail != "") || !strings.Contains(detail, step.detail) {
			t.Fatalf("uzlaştırma %d, açıklama %q, beklenen %d ve %q", rec.calls, detail, step.calls, step.detail)
		}
		got, err := srv.GetApp(ctx, &kadranv1.GetAppRequest{AppId: spec.AppId})
		if err != nil {
			t.Fatal(err)
		}
		check(got.GetApp(), step.gate)
		list, err := srv.ListApps(ctx, &kadranv1.ListAppsRequest{})
		if err != nil || len(list.GetApps()) != 1 {
			t.Fatalf("liste okunamadı: %v", err)
		}
		check(list.GetApps()[0], step.gate)
	}
}

func TestAppGateAudit(t *testing.T) {
	srv, db := newUpdateServer(t, &fakeReconciler{})
	a, b := strings.Repeat("ab", 32), strings.Repeat("cd", 32)
	spec := testSpec()
	spec.Domain, spec.Gate = "example.com", strp(a)
	resp, err := srv.CreateApp(t.Context(), &kadranv1.CreateAppRequest{Spec: spec})
	if err != nil || resp.GetApp().GetSpec().GetGate() != a {
		t.Fatalf("korumalı uygulama oluşturulamadı: %v", err)
	}
	for _, gate := range []string{b, ""} {
		update(t, srv, &kadranv1.UpdateAppRequest{AppId: spec.AppId, Gate: strp(gate)})
	}

	// Kayda geçmeden önceki parametrelerle yetinme, denetim zincirini oku.
	records := auditActions(t, db)
	if len(records) != 3 {
		t.Fatalf("denetim kaydı sayısı %d", len(records))
	}
	for i, want := range []struct{ action, state string }{
		{"app.create", "on"}, {"app.update", "on"}, {"app.update", "off"},
	} {
		r := records[i]
		var params map[string]string
		if err := json.Unmarshal([]byte(r.ParamsJSON), &params); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(r.ParamsJSON+r.Detail, a) || strings.Contains(r.ParamsJSON+r.Detail, b) {
			t.Errorf("%s kaydına özet sızdı", r.Action)
		}
		if _, found := params["gate"]; found {
			t.Errorf("%s kaydında gate alanı var", r.Action)
		}
		if r.Action != want.action || params["protection"] != want.state {
			t.Errorf("%s protection=%q, beklenen %s protection=%q", r.Action, params["protection"], want.action, want.state)
		}
	}
}

func TestAppGateReconcileFailure(t *testing.T) {
	rec := &fakeReconciler{err: errors.New("proxy unavailable")}
	srv, db := newUpdateServer(t, rec)
	spec := testSpec()
	spec.Domain = "example.com"
	mustCreateApp(t, srv, spec)
	hash := strings.Repeat("f", 64)
	_, err := srv.UpdateApp(t.Context(), &kadranv1.UpdateAppRequest{AppId: spec.AppId, Gate: &hash})
	if status.Code(err) != codes.Unavailable || !strings.Contains(err.Error(), "password is saved but NOT active yet") ||
		!strings.Contains(err.Error(), "site is still open") || !strings.Contains(err.Error(), "same command") || strings.Contains(err.Error(), hash) {
		t.Fatalf("uzlaştırma hatası yanlış bildirildi: %v", err)
	}
	saved, err := db.GetApp(t.Context(), spec.AppId)
	if err != nil || saved.Gate != hash || rec.calls != 1 {
		t.Fatalf("ayar kaydedilmedi veya uzlaştırılmadı: %v", err)
	}
	// Aynı istek açık kalan rotayı onarır: "zaten böyle" deyip geçmez.
	rec.err = nil
	if _, err := srv.UpdateApp(t.Context(), &kadranv1.UpdateAppRequest{AppId: spec.AppId, Gate: &hash}); err != nil || rec.calls != 2 {
		t.Errorf("yineleme vekili uzlaştırmadı: %d çağrı, %v", rec.calls, err)
	}
}

// Alan adı olmayan uygulamaya dışarıdan ulaşılmaz; parola "kondu" denmez.
func TestAppGateNeedsADomain(t *testing.T) {
	srv, db := newUpdateServer(t, &fakeReconciler{})
	spec := testSpec()
	spec.Domain = ""
	mustCreateApp(t, srv, spec)
	hash := strings.Repeat("f", 64)
	_, err := srv.UpdateApp(t.Context(), &kadranv1.UpdateAppRequest{AppId: spec.AppId, Gate: &hash})
	if status.Code(err) != codes.InvalidArgument {
		t.Errorf("alan adsız uygulama: %v", err)
	}
	if saved, err := db.GetApp(t.Context(), spec.AppId); err != nil || saved.Gate != "" {
		t.Errorf("kayıt değişti: %q %v", saved.Gate, err)
	}
	domain := "example.com"
	if _, err := srv.UpdateApp(t.Context(), &kadranv1.UpdateAppRequest{AppId: spec.AppId, Gate: &hash, Domain: &domain}); err != nil {
		t.Errorf("alan adıyla birlikte verilince: %v", err)
	}
}
