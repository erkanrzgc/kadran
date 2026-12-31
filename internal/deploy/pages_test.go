package deploy

import (
	"reflect"
	"testing"

	"github.com/erkanrzgc/kadran/internal/proxydrv"
	"github.com/erkanrzgc/kadran/internal/store"
)

func TestSitePagesInTheRoutePlan(t *testing.T) {
	texts := store.SitePages{MaintenanceTitle: "Bakım", MaintenanceText: "Birazdan", ErrorTitle: "Kapalı", ErrorText: "x"}
	closed := texts
	closed.Maintenance = true
	own := &proxydrv.SitePage{Title: "Bakım", Text: "Birazdan"}
	gate := proxydrv.GateHash("parola")
	for name, tc := range map[string]struct {
		d    store.Deployment
		want proxydrv.ProxyRoute
	}{
		// Konteyner yok: bakımdaki uygulama ayakta olmasa da sayfa görünür.
		"bakım":              {store.Deployment{Pages: closed, RequestLimit: 60, Gate: gate}, proxydrv.ProxyRoute{Gate: gate, Maintenance: own}},
		"bakım varsayılan":   {store.Deployment{Pages: store.SitePages{Maintenance: true}}, proxydrv.ProxyRoute{Maintenance: &proxydrv.SitePage{Title: defaultMaintenanceTitle, Text: defaultMaintenanceText}}},
		"bakım uykudan önce": {store.Deployment{Pages: closed, AsleepSince: 100}, proxydrv.ProxyRoute{Maintenance: own}},
	} {
		tc.d.AppID, tc.d.Domain, tc.want.Domain = "a", "a.example", "a.example"
		p := &fakeProxy{}
		rc, err := New(fakeDeployments{tc.d}, fakeReplicas{}, p, testAdmin())
		if err != nil {
			t.Fatal(err)
		}
		res, err := rc.Reconcile(t.Context())
		if err != nil || !reflect.DeepEqual(res.Routed, []string{"a"}) {
			t.Fatalf("%s: %+v, %v", name, res, err)
		}
		set, err := proxydrv.SafeRoutes(p.loaded)
		if err != nil || len(set.Routes) != 1 || !reflect.DeepEqual(set.Routes[0], tc.want) {
			t.Errorf("%s: %+v, %v", name, set.Routes, err)
		}
	}
	if errorPage(store.Deployment{Pages: texts, AsleepSince: 1}) != nil || errorPage(store.Deployment{}) != nil {
		t.Error("uyuyan ya da metinsiz uygulamada hata sayfası")
	}
	if got := errorPage(store.Deployment{Pages: texts}); got == nil || *got != (proxydrv.SitePage{Title: "Kapalı", Text: "x"}) {
		t.Errorf("%+v", got)
	}
}
