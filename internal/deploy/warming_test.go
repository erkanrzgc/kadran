package deploy

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/erkanrzgc/kadran/internal/execclient"
)

// neighbourProber, uygulama yoklanırken araya giren KOMŞUYU taklit eder:
// her yoklamada başka bir uygulamanın iyileştirmesi gibi rotaları yeniden
// kurar ve bizim uygulamanın rotaya girip girmediğini kaydeder.
type neighbourProber struct {
	rec *Reconciler
	// notReady, kaç yoklamanın "henüz cevap vermiyor" döneceği.
	notReady int
	routed   []bool
	skipped  []string
}

func (p *neighbourProber) Probe(ctx context.Context, _ string, _ uint32, _ string) error {
	res, err := p.rec.Reconcile(ctx)
	if err != nil {
		return err
	}
	p.routed = append(p.routed, slices.Contains(res.Routed, testApp))
	p.skipped = append(p.skipped, res.Skipped[testApp])
	if len(p.routed) <= p.notReady {
		return errors.New("connection refused")
	}
	return nil
}

func withNeighbour(h *healHarness, notReady int) *neighbourProber {
	p := &neighbourProber{rec: h.rollout.rec, notReady: notReady}
	h.rollout.prober = p
	return p
}

// TestNeighbourDoesNotRouteAppThatIsStillStarting: konteyner RUNNING ve
// adresi var ama uygulama cevap vermiyor. Komşunun uzlaştırması onu rotaya
// alsaydı trafik hazır olmayan bir adrese giderdi ve vekil alarmı erken
// kapanırdı (K-169).
func TestNeighbourDoesNotRouteAppThatIsStillStarting(t *testing.T) {
	w := &healWorld{replicas: []execclient.Replica{stoppedReplica(relNew, 0)}}
	h := newHealHarness(t, w)
	p := withNeighbour(h, 2)

	if _, err := h.rollout.Heal(context.Background(), h.app, h.rel); err != nil {
		t.Fatalf("iyileştirme başarısız: %v", err)
	}
	if len(p.routed) < 3 {
		t.Fatalf("düzenek bozuk: %d yoklama, en az 3 bekleniyordu", len(p.routed))
	}
	for i, routed := range p.routed {
		if routed || p.skipped[i] == "" {
			t.Errorf("yoklama %d: hazır olmayan uygulama komşunun yüklemesinde rotaya girdi", i)
		}
	}
	// Kapı geçilince kendi uzlaştırması onu rotaya ALMALI.
	if ups := hosts(t, h.proxy.loaded)["example.test"]; len(ups) != 1 {
		t.Errorf("kapıdan sonra upstream %v, bir adres bekleniyordu", ups)
	}
}

// TestFailedHealStopsHidingTheApp: kapıda kalan uygulama sonsuza dek
// atlanmamalı; sonraki uzlaştırma hosttaki duruma bakar.
func TestFailedHealStopsHidingTheApp(t *testing.T) {
	w := &healWorld{replicas: []execclient.Replica{stoppedReplica(relNew, 0)}}
	h := newHealHarness(t, w)
	withNeighbour(h, 1000)

	if _, err := h.rollout.Heal(context.Background(), h.app, h.rel); err == nil {
		t.Fatal("cevap vermeyen uygulama kapıdan geçti")
	}
	res, err := h.rollout.rec.Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(res.Routed, testApp) {
		t.Errorf("iyileştirme bitti ama uygulama hâlâ atlanıyor: %v", res.Skipped)
	}
}

// TestHealKeepsRunningReplicaRouted: çalışan bir replikası olan uygulama
// iyileştirme sırasında rotada KALMALI; yalnız hiçbiri çalışmıyorsa bekletilir.
func TestHealKeepsRunningReplicaRouted(t *testing.T) {
	w := &healWorld{replicas: []execclient.Replica{
		running(testApp, relNew, 0, healIP), stoppedReplica(relNew, 1),
	}}
	h := newHealHarness(t, w)
	h.app.Replicas = 2
	p := withNeighbour(h, 0)

	if _, err := h.rollout.Heal(context.Background(), h.app, h.rel); err != nil {
		t.Fatalf("iyileştirme başarısız: %v", err)
	}
	if len(p.routed) == 0 || slices.Contains(p.routed, false) {
		t.Errorf("çalışan replika iyileştirme sırasında rotadan düştü: %v", p.routed)
	}
}

// TestOtherReleaseDoesNotCountAsRunning: çalışan ESKİ sürüm rotalanmıyor,
// bu yüzden yeni sürümün ısınmasını gizlemeyi de iptal etmemeli.
func TestOtherReleaseDoesNotCountAsRunning(t *testing.T) {
	w := &healWorld{replicas: []execclient.Replica{
		running(testApp, relOld, 0, "172.18.0.9"), stoppedReplica(relNew, 0),
	}}
	h := newHealHarness(t, w)
	p := withNeighbour(h, 1)

	if _, err := h.rollout.Heal(context.Background(), h.app, h.rel); err != nil {
		t.Fatalf("iyileştirme başarısız: %v", err)
	}
	if slices.Contains(p.routed, true) {
		t.Errorf("hazır olmayan sürüm rotaya girdi: %v", p.routed)
	}
}

// TestStartingAppKeepsItsLiveRoute: atlanmak rotayı SİLMEK değil; canlıdaki
// rota taşınır (K-055).
func TestStartingAppKeepsItsLiveRoute(t *testing.T) {
	deps, reps := ikiUygulama()
	proxy := &fakeProxy{live: canliShop(t, "172.19.0.4:3000")}
	rec := mustReconciler(t, deps, reps, proxy)
	done := rec.markStarting("shop")
	defer done()

	res, err := rec.Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Skipped["shop"] == "" || !slices.Contains(res.Routed, "blog") {
		t.Fatalf("shop atlanmalı, blog rotalanmalıydı: %+v", res)
	}
	if ups := hosts(t, proxy.loaded)["shop.example.com"]; len(ups) != 1 || ups[0] != "172.19.0.4:3000" {
		t.Errorf("başlayan uygulamanın canlı rotası kayboldu: %v", ups)
	}
}

// startsWhileListing, listeleme sürerken başlatılan uygulamayı taklit eder:
// işaret, konteynerin çalışır görünmesinden hemen önce konuyor.
type startsWhileListing struct {
	rec  *Reconciler
	done func()
}

func (r *startsWhileListing) ListReplicas(context.Context, string) ([]execclient.Replica, error) {
	r.done = r.rec.markStarting(testApp)
	return []execclient.Replica{running(testApp, relNew, 0, healIP)}, nil
}

// TestAppStartedDuringListingIsNotRouted: işarete listelemeden ÖNCE bakmak
// yetmez; arada başlayan uygulama çalışır görünür ama hazır değildir.
func TestAppStartedDuringListingIsNotRouted(t *testing.T) {
	reps := &startsWhileListing{}
	reps.rec = mustReconciler(t, fakeDeployments{{
		AppID: testApp, ReleaseID: relNew, Domain: "example.test", ContainerPort: 8080, Replicas: 1,
	}}, reps, &fakeProxy{})

	res, err := reps.rec.Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	reps.done()
	if res.Skipped[testApp] == "" || slices.Contains(res.Routed, testApp) {
		t.Errorf("listeleme sırasında başlayan uygulama rotaya girdi: %+v", res)
	}
}
