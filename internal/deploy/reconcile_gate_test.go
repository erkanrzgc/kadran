package deploy

import (
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/execclient"
	"github.com/erkanrzgc/kadran/internal/proxydrv"
)

// Aynı domain, sayaç ve adres: onarımı tetikleyen tek fark eksik parola.
func TestRepairRestoresMissingGate(t *testing.T) {
	born := time.Unix(1800000000, 0)
	want := proxydrv.GateHash("yeni")
	deps := fakeDeployments{{
		AppID: "site", AppCreatedAt: born, ReleaseID: "r2", Domain: "example.com",
		ContainerPort: 8080, Replicas: 1, Gate: want,
	}}
	reps := fakeReplicas{byApp: map[string][]execclient.Replica{
		"site": {running("site", "r1", 0, "172.18.0.5")},
	}}
	proxy := &fakeProxy{live: canli(t, proxydrv.AppRoute{
		AppID: "site", Domain: "example.com", Traffic: proxydrv.TrafficKey("site", born),
		Upstreams: []proxydrv.Upstream{{Dial: "172.18.0.5:8080"}},
	})}
	rc := mustReconciler(t, deps, reps, proxy)
	res, err := rc.Repair(t.Context())
	if err != nil || res.Skipped["site"] == "" || !res.Exact || proxy.calls != 1 {
		t.Fatalf("onarım %v, yükleme %d, hata %v", res, proxy.calls, err)
	}
	set, err := proxydrv.SafeRoutes(proxy.loaded)
	if err != nil || len(set.Routes) != 1 || set.Routes[0].Gate != want {
		t.Fatalf("parola uygulanmadı: %v, %v", set, err)
	}
	proxy.live = proxy.loaded
	if res, err := rc.Repair(t.Context()); err != nil || !res.Exact || proxy.calls != 1 {
		t.Fatalf("ikinci turda gereksiz yükleme veya hata: %v, %v", res, err)
	}
}

func TestReconcileUsesDesiredGate(t *testing.T) {
	old, next := proxydrv.GateHash("eski"), proxydrv.GateHash("yeni")
	blog := proxydrv.GateHash("blog")
	for _, tc := range []struct{ name, live, want string }{
		{"ekle", "", next},
		{"değiştir", old, next},
		{"kaldır", old, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// site için yalnız eski sürüm çalışıyor. blog'un rotası yeniden üretilir.
			deps := fakeDeployments{
				{AppID: "site", ReleaseID: "r2", Domain: "example.com", ContainerPort: 8080, Replicas: 1, Gate: tc.want},
				{AppID: "blog", ReleaseID: "r1", Domain: "blog.example.com", ContainerPort: 8080, Replicas: 1, Gate: blog},
			}
			reps := fakeReplicas{byApp: map[string][]execclient.Replica{
				"site": {running("site", "r1", 0, "172.18.0.5")},
				"blog": {running("blog", "r1", 0, "172.18.0.6")},
			}}
			proxy := &fakeProxy{live: canli(t, proxydrv.AppRoute{
				AppID: "site", Domain: "example.com", Gate: tc.live,
				Upstreams: []proxydrv.Upstream{{Dial: "172.18.0.5:8080"}},
			})}
			res, err := mustReconciler(t, deps, reps, proxy).Reconcile(t.Context())
			if err != nil || len(res.Skipped) != 1 || res.Skipped["site"] == "" {
				t.Fatalf("atlananlar %v, hata %v", res.Skipped, err)
			}
			set, err := proxydrv.SafeRoutes(proxy.loaded)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"example.com": tc.want, "blog.example.com": blog}
			for _, route := range set.Routes {
				if gate, ok := want[route.Domain]; !ok || gate != route.Gate {
					t.Errorf("%s için gate %q, beklenen %q", route.Domain, route.Gate, gate)
				}
				delete(want, route.Domain)
			}
			if len(want) > 0 {
				t.Errorf("eksik rotalar %v", want)
			}
		})
	}
}

// İstek sınırı da rotayla gider: çalışan uygulamada da, yeni sürümü rotalanamayıp
// canlı rotası taşınan uygulamada da.
func TestReconcileUsesDesiredLimit(t *testing.T) {
	born := time.Unix(1800000000, 0)
	for _, release := range []string{"r1", "r2"} {
		deps := fakeDeployments{{
			AppID: "site", AppCreatedAt: born, ReleaseID: release, Domain: "example.com",
			ContainerPort: 8080, Replicas: 1, RequestLimit: 60,
		}}
		reps := fakeReplicas{byApp: map[string][]execclient.Replica{"site": {running("site", "r1", 0, "172.18.0.5")}}}
		proxy := &fakeProxy{live: canli(t, proxydrv.AppRoute{
			AppID: "site", Domain: "example.com", Traffic: proxydrv.TrafficKey("site", born),
			Upstreams: []proxydrv.Upstream{{Dial: "172.18.0.5:8080"}}, Limit: 600,
		})}
		if _, err := mustReconciler(t, deps, reps, proxy).Repair(t.Context()); err != nil {
			t.Fatal(err)
		}
		set, err := proxydrv.SafeRoutes(proxy.loaded)
		if err != nil || len(set.Routes) != 1 || set.Routes[0].Limit != 60 {
			t.Errorf("%s: %+v, %v", release, set, err)
		}
	}
}
