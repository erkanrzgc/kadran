package store

import "testing"

func TestSitePagesPersistAndReachTheRoute(t *testing.T) {
	db := newAppStore(t)
	app := sampleApp("web")
	app.Domain = "web.example"
	mustCreate(t, db, app)
	if got, err := db.GetApp(t.Context(), "web"); err != nil || got.Pages != (SitePages{}) {
		t.Fatalf("yeni uygulama %+v, %v", got.Pages, err)
	}
	want := SitePages{Maintenance: true, MaintenanceTitle: "Bakım", MaintenanceText: "Birazdan", ErrorTitle: "Kapalı", ErrorText: "x"}
	if got := mustUpdate(t, db, "web", AppUpdate{Pages: &want}); got.Pages != want {
		t.Fatalf("%+v", got.Pages)
	}
	if got := mustUpdate(t, db, "web", AppUpdate{Replicas: u32ptr(2)}); got.Pages != want {
		t.Errorf("ilgisiz değişiklik sildi: %+v", got.Pages)
	}
	rel := buildRelease(t, db, "web", shaA)
	if err := db.SetActiveRelease(t.Context(), "web", rel.ID); err != nil {
		t.Fatal(err)
	}
	if d, err := db.ActiveDeployment(t.Context(), "web"); err != nil || d.Pages != want {
		t.Errorf("rota %+v, %v", d.Pages, err)
	}
	if (AppUpdate{Pages: &SitePages{}}).IsEmpty() {
		t.Error("sayfaları temizleyen değişiklik boş sayıldı")
	}
}
