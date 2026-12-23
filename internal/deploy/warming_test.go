package deploy

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/execclient"
	"github.com/erkanrzgc/kadran/internal/proxydrv"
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
// iyileştirilirken komşunun yüklemesi o replikanın canlı rotasını SİLMEMELİ.
func TestHealKeepsRunningReplicaRouted(t *testing.T) {
	w := &healWorld{replicas: []execclient.Replica{
		running(testApp, relNew, 0, healIP), stoppedReplica(relNew, 1),
	}}
	h := newHealHarness(t, w)
	if _, err := h.rollout.rec.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.proxy.live, h.proxy.loaded = h.proxy.loaded, nil
	done := h.rollout.rec.markStarting(testApp)
	defer done()

	if _, err := h.rollout.rec.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ups := hosts(t, h.proxy.loaded)["example.test"]; len(ups) != 1 || !strings.Contains(ups[0], healIP) {
		t.Errorf("çalışan replikanın rotası düştü: %v", ups)
	}
}

// failingStart, ilk replikayı başlatıp ikincisinde hata veren hosttur.
type failingStart struct{ *healWorld }

func (w failingStart) StartReplica(ctx context.Context, app, rel string, idx uint32) error {
	if idx > 0 {
		return errors.New("port in use")
	}
	return w.healWorld.StartReplica(ctx, app, rel, idx)
}

// TestPartialStartStopsHidingTheApp: ikinci replika başlatılamazsa kapı hiç
// koşmaz. İşaret yine kalkar; kalsaydı başlayan replika hazır olunca da
// uygulama rotaya giremezdi.
func TestPartialStartStopsHidingTheApp(t *testing.T) {
	w := &healWorld{replicas: []execclient.Replica{stoppedReplica(relNew, 0), stoppedReplica(relNew, 1)}}
	h := newHealHarness(t, w)
	h.app.Replicas = 2
	h.rollout.lifecycle = failingStart{w}

	if _, err := h.rollout.Heal(context.Background(), h.app, h.rel); err == nil {
		t.Fatal("ikinci replika başlamadı ama iyileştirme başarılı döndü")
	}
	if h.proxy.calls != 0 {
		t.Error("yarım başlayan uygulama için iyileştirme rota yükledi")
	}
	if h.rollout.rec.isStarting(testApp) {
		t.Error("başarısız başlatmadan sonra işaret kaldı")
	}
}

// TestRepairSkipsStartingApp: vekil izleyicisinin onarımı da başlayan
// uygulamayı atlar; izleyici atlanan varken alarmı kapatmıyor.
func TestRepairSkipsStartingApp(t *testing.T) {
	deps, reps := ikiUygulama()
	rec := mustReconciler(t, deps, reps, &fakeProxy{live: canliShop(t, "172.19.0.4:3000")})
	done := rec.markStarting("shop")
	defer done()

	res, err := rec.Repair(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Skipped["shop"] == "" {
		t.Errorf("başlayan uygulama onarımda atlanmadı: %+v", res)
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

// crashingWorld, ilk listelemeden hemen sonra çöken replikayı taklit eder.
type crashingWorld struct {
	*healWorld
	listed bool
}

func (w *crashingWorld) ListReplicas(ctx context.Context, app string) ([]execclient.Replica, error) {
	out, err := w.healWorld.ListReplicas(ctx, app)
	if !w.listed {
		w.listed = true
		w.replicas[0] = stoppedReplica(relNew, 0)
	}
	return out, err
}

// TestReplicaCrashingDuringHealIsNotRoutedEarly: replika listelenirken
// çalışıyordu, sonra çöktü ve yeniden başlatıldı. "Çalışıyordu" bilgisi
// eskimiş olduğu için yeni konteyner de kapıyı beklemeli.
func TestReplicaCrashingDuringHealIsNotRoutedEarly(t *testing.T) {
	w := &healWorld{replicas: []execclient.Replica{running(testApp, relNew, 0, healIP)}}
	h := newHealHarness(t, w)
	h.rollout.lifecycle = &crashingWorld{healWorld: w}
	p := withNeighbour(h, 1)

	if _, err := h.rollout.Heal(context.Background(), h.app, h.rel); err != nil {
		t.Fatalf("iyileştirme başarısız: %v", err)
	}
	if len(w.started) != 1 {
		t.Fatalf("düzenek bozuk: %d başlatma, 1 bekleniyordu", len(w.started))
	}
	if slices.Contains(p.routed, true) {
		t.Errorf("yeniden başlayan replika hazır olmadan rotaya girdi: %v", p.routed)
	}
}

// TestDeadReplicaLeavesTheRouteDuringHeal: iki replikadan biri ölünce
// iyileştirme sürerken taşınan rotada yalnız ÇALIŞAN kalmalı; ölü adres
// kalsaydı isteklerin bir kısmı iyileştirme bitene kadar boşa giderdi.
func TestDeadReplicaLeavesTheRouteDuringHeal(t *testing.T) {
	const deadIP = "172.18.0.7"
	w := &healWorld{replicas: []execclient.Replica{
		running(testApp, relNew, 0, healIP), running(testApp, relNew, 1, deadIP),
	}}
	proxy := &fakeProxy{}
	rec := mustReconciler(t, fakeDeployments{{
		AppID: testApp, ReleaseID: relNew, Domain: "example.test", ContainerPort: 8080, Replicas: 2,
	}}, w, proxy)
	if _, err := rec.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	proxy.live = proxy.loaded
	if ups := hosts(t, proxy.live)["example.test"]; len(ups) != 2 {
		t.Fatalf("düzenek bozuk: canlı rota %v", ups)
	}

	w.replicas[1] = stoppedReplica(relNew, 1)
	done := rec.markStarting(testApp)
	defer done()
	if _, err := rec.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ups := hosts(t, proxy.loaded)["example.test"]; len(ups) != 1 || !strings.Contains(ups[0], healIP) {
		t.Errorf("iyileştirme sürerken rota %v, yalnız %s bekleniyordu", ups, healIP)
	}
}

// TestStillRunning: eleme yalnız canlı adresleri azaltır; hazır olduğu
// görülmemiş replikayı eklemez ve rotayı boşaltmaz.
func TestStillRunning(t *testing.T) {
	up := func(dials ...string) []proxydrv.Upstream {
		var out []proxydrv.Upstream
		for _, d := range dials {
			out = append(out, proxydrv.Upstream{Dial: d})
		}
		return out
	}
	for _, tc := range []struct {
		name                string
		live, running, want []proxydrv.Upstream
	}{
		{"ölü olan çıkar", up("a", "b"), up("a"), up("a")},
		{"canlıda olmayan eklenmez", up("a", "b"), up("a", "c"), up("a")},
		{"eşleşme yoksa rota kalır", up("a"), up("c"), up("a")},
		{"çalışan bilinmiyorsa rota kalır", up("a", "b"), nil, up("a", "b")},
		{"canlı rota yoksa üretilmez", nil, up("a"), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := stillRunning(tc.live, tc.running); !slices.Equal(got, tc.want) {
				t.Errorf("%v, %v bekleniyordu", got, tc.want)
			}
		})
	}
}
