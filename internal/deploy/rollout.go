package deploy

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/erkanrzgc/kadran/internal/execclient"
	"github.com/erkanrzgc/kadran/internal/store"
)

// Lifecycle, konteyner yaşam döngüsünü yürütür.
type Lifecycle interface {
	EnsureNetwork(ctx context.Context, appID string) (string, error)
	CreateReplica(ctx context.Context, opts execclient.CreateReplicaOptions) error
	StartReplica(ctx context.Context, appID, releaseID string, index uint32) error
	ListReplicas(ctx context.Context, appID string) ([]execclient.Replica, error)
	StopRelease(ctx context.Context, appID, releaseID string, grace time.Duration) (uint32, error)
	StopReplica(ctx context.Context, appID, releaseID string, index uint32, grace time.Duration) (uint32, error)
	RemoveReplica(ctx context.Context, appID, releaseID string, index uint32) error
}

// Activations, trafiğin hangi sürüme gittiğini yazar.
type Activations interface {
	SetActiveRelease(ctx context.Context, appID, releaseID string) error
}

// Clock, bekleme davranışını sınanabilir kılar.
type Clock interface {
	Sleep(ctx context.Context, d time.Duration) error
	Now() time.Time
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Rollout, derlenmiş bir sürümü canlıya alır.
// Callers own the app's Coordinator turn before reading its definition and
// keep it through the full operation. Rollout does not reacquire that turn.
type Rollout struct {
	lifecycle Lifecycle
	store     Activations
	rec       *Reconciler
	prober    Prober
	clock     Clock
	restarts  sync.Map

	gate     GateOptions
	healGate GateOptions
	drain    DrainOptions
}

// GateOptions, trafiğin devredilmesinden ÖNCEKİ bekleme ölçütüdür.
type GateOptions struct {
	// Successes, arka arkaya kaç ölçümde replikaların HAZIR görülmesi
	// gerektiği.
	Successes int
	// Interval, ölçümler arası bekleme.
	Interval time.Duration
	// Timeout, kapının toplam süre sınırı.
	Timeout time.Duration
}

// DefaultGate, makul varsayılanlar.
var DefaultGate = GateOptions{Successes: 3, Interval: 2 * time.Second, Timeout: 90 * time.Second}

// DefaultHealGate, İYİLEŞTİRME sırasındaki kısa hazırlık beklemesidir.
//
// ── Aritmetik ölçüte bağlı, keyfi değil ─────────────────────────────
//
// Faz 1 ölçütü #3: `docker kill` sonrası uygulama 30 SANİYE içinde geri
// gelmeli. Bütçe şöyle harcanıyor:
//
//	tespit      : health.DefaultOptions → 3 × 2sn  ≈  6 sn
//	başlatma    : EnsureNetwork + StartReplica     ≈  1 sn
//	bu kapı     : 2 × 1sn                          ≈  2 sn
//	uzlaştırma  : Caddy yükle + geri oku           ≈  1 sn
//	                                          toplam ≈ 10 sn
//
// Kalan pay, konteynerin açılış süresine gidiyor. Bu değerleri
// büyütmeden önce yukarıdaki toplamı yeniden hesapla: `Successes: 5` ya
// da `Interval: 5s` ölçütü SESSİZCE kaçırır — testler yeşil kalır çünkü
// sahte saat gerçek süreyi ölçmez.
//
// `Successes: 2`, `1` DEĞİL: tek bir şanslı yoklama, açılıp hemen ölen
// bir konteyneri sağlıklı gösterip ters vekile yazdırırdı. İkincisi de
// dağıtım kapısındaki 3'ten az, çünkü burada uygulama zaten çökmüş
// durumda ve gözetmen izlemeye devam ediyor — yanılırsak bir sonraki tur
// yakalar.
var DefaultHealGate = GateOptions{Successes: 2, Interval: time.Second, Timeout: 15 * time.Second}

// DrainOptions, trafiğin devredilmesinden SONRAKİ kapanış ölçütüdür.
type DrainOptions struct {
	// Window, ters vekil yeni sürüme çevrildikten sonra eski
	// konteynerleri durdurmadan önce beklenen süre.
	//
	// Sıfır olamaz: Caddy yeni upstream'lere çevrilse bile eski
	// konteynerlere UÇAN istekler olabilir ve onları anında öldürmek,
	// dağıtım anında bir avuç kullanıcıya kopmuş bağlantı göstermek
	// demektir.
	Window time.Duration
	// Grace, konteynere SIGTERM ile SIGKILL arasında verilen süre.
	Grace time.Duration
}

// DefaultDrain, makul varsayılanlar.
var DefaultDrain = DrainOptions{Window: 10 * time.Second, Grace: 10 * time.Second}

// NewRollout, dağıtım orkestratörünü kurar.
// Yoklayıcı ZORUNLU. nil'i "HTTP yoklaması yok" diye kabul etmek, kapının
// sessizce konteyner-durumu seviyesine düşmesi demekti — yani tam olarak
// gizlenmesini istemediğimiz kusur. HTTP konuşmayan iş yükleri yoklamayı
// uygulama tanımındaki BOŞ sağlık yoluyla kapatır; orada görünür.
func NewRollout(
	l Lifecycle, a Activations, rec *Reconciler, p Prober,
	gate GateOptions, drain DrainOptions,
) (*Rollout, error) {
	if l == nil || a == nil || rec == nil {
		return nil, errors.New("deploy: lifecycle, activation and reconciler are required")
	}
	if p == nil {
		return nil, errors.New(
			"deploy: a health prober is required — without it the gate silently weakens")
	}
	if gate.Successes <= 0 || gate.Interval <= 0 || gate.Timeout <= 0 {
		return nil, errors.New("deploy: health gate criteria must not be zero")
	}
	if drain.Window <= 0 || drain.Grace <= 0 {
		return nil, errors.New("deploy: drain window and shutdown grace must not be zero")
	}
	return &Rollout{
		lifecycle: l, store: a, rec: rec, prober: p, clock: realClock{},
		gate: gate, healGate: DefaultHealGate, drain: drain,
	}, nil
}

// Run, sürümü ayağa kaldırır, kapıdan geçirir ve trafiği devreder.
//
// ── Sıra taşıyıcıdır ────────────────────────────────────────────────
//
//	ağ → konteynerler → başlat → KAPI → SetActiveRelease → uzlaştır
//
// `SetActiveRelease` kapıdan SONRA: kontrol düzlemine "bu sürüm canlı"
// yazmak, ters vekile yüklemekten önce gelmeli (aksi hâlde arada düşen
// bir kadrand, canlıda kayıtsız bir rota bırakır ve bir sonraki
// uzlaştırma onu sessizce siler) — ama ikisi de kapıdan sonra gelmeli.
//
// Uzlaştırmadan sonra boşaltma penceresi beklenir ve ESKİ sürümlerin
// konteynerleri durdurulur. Durdurma yalnızca trafiğin GERÇEKTEN taşındığı
// doğrulandıktan sonra yapılır — ayrıntı `drainStale`'de.
//
// ⚠ Durduruluyor ama SİLİNMİYOR: geri alma, duran konteyneri yeniden
// başlatarak saniyeler içinde çalışsın diye. Silme politikası (son N
// sürümü tut) dağıtım geçmişiyle birlikte gelecek.
func (r *Rollout) Run(ctx context.Context, app store.App, rel store.Release) error {
	if _, err := r.lifecycle.EnsureNetwork(ctx, app.ID); err != nil {
		return err
	}

	return r.launch(ctx, app, rel, true, func() error {
		for i := uint32(0); i < app.Replicas; i++ {
			if err := r.createReplica(ctx, app, rel, i); err != nil {
				return err
			}
			if err := r.lifecycle.StartReplica(ctx, app.ID, rel.ID, i); err != nil {
				return err
			}
		}

		return nil
	})
}

// Rollback, trafiği ÖNCEDEN dağıtılmış bir sürüme geri çevirir.
//
// ── Neden Run çağrılmıyor? ──────────────────────────────────────────
//
// Hedef sürümün konteynerleri hostta ZATEN VAR: boşaltma onları
// durduruyor ama silmiyor (K-061). `Run` doğrudan `CreateReplica`
// çağırdığı için aynı adla ikinci bir konteyner oluşturmaya kalkar ve
// Docker 409 döner. Geri alma bu yüzden yalnızca BAŞ kısmında ayrışıyor;
// kuyruk (kapı → aktif sürüm → uzlaştır → boşalt) aynı `switchTraffic`.
//
// ── Neden yine de KAPI var? ─────────────────────────────────────────
//
// "Bu sürüm daha önce çalışıyordu" bir sağlık kanıtı DEĞİL. Konteyner
// silinmiş, imaj bozulmuş, bağımlı bir servis düşmüş olabilir. Kapıyı
// atlamak, geri almayı "siteyi kurtaran" değil "ikinci kez düşüren"
// işleme çevirirdi.
//
// recreated, konteynerlerin imajdan YENİDEN KURULDUĞUNU bildirir —
// operatörün "neden saniyeler değil de yarım dakika sürdü" sorusunun
// cevabı.
func (r *Rollout) Rollback(
	ctx context.Context, app store.App, rel store.Release,
) (recreated bool, err error) {
	if _, err := r.lifecycle.EnsureNetwork(ctx, app.ID); err != nil {
		return false, err
	}

	err = r.launch(ctx, app, rel, false, func() error {
		var startErr error
		recreated, startErr = r.ensureReplicas(ctx, app, rel)
		return startErr
	})
	return recreated, err
}

// Check, sürümün trafiğe hazır replika sayısını ölçer.
//
// Gözetmen (internal/health) bunu kullanıyor. `readyCount`'un dışa açık
// yüzü olmasının sebebi kopyalamayı ENGELLEMEK: "sağlıklı" tanımı Faz 1
// ölçütlerinin ikisinin birden dayandığı tanım ve iki ayrı kopyası
// olsaydı biri düzeltilirken diğeri kaymaya başlardı.
func (r *Rollout) Check(
	ctx context.Context, app store.App, releaseID string,
) (ready uint32, why string) {
	return r.readyCount(ctx, app, releaseID)
}

// Heal, çökmüş replikaları ayağa kaldırır ve ters vekili günceller.
//
// ── Dağıtımın BAŞINI paylaşır, KUYRUĞUNU paylaşmaz ──────────────────
//
//	dağıtım    : ağ → konteynerler → KAPI → aktif yaz → uzlaştır → boşalt
//	geri alma  : ağ → konteynerler → KAPI → aktif yaz → uzlaştır → boşalt
//	iyileştirme: ağ → konteynerler → kısa kapı →         uzlaştır
//
// Neden `switchTraffic` çağrılmıyor: `SetActiveRelease` burada anlamsız
// (sürüm zaten aktif, çağrı no-op olurdu) ve `drainStale` DOĞRUDAN
// TEHLİKELİ — iyileştirme sırasında eski sürümleri durdurmaya kalkmanın
// hiçbir gerekçesi yok, çökmüş bir uygulamayı kurtarırken yan etki
// üretirdi. K-072 kuyruğun paylaşılmasıyla ilgiliydi; burada kasten
// ÜÇÜNCÜ BİR BAŞ ekleniyor, kuyruk genişletilmiyor.
//
// ── `Reconcile` ZORUNLU ve ölçüldü ──────────────────────────────────
//
// Caddy'nin upstream'leri konteyner IP'sinden türüyor. Öldürülen bir
// konteyner `docker start` ile geri geldiğinde adres ÇOĞU ZAMAN aynı
// kalıyor (1 Eyl'de gerçek sunucuda üç turda da 172.18.0.2 döndü) — ve
// tam bu yüzden tehlikeli: `Reconcile`'ı atlayan bir gözetmen şansa
// geçer, konteyner SİLİNİP yeniden kurulduğunda ise adres değişir ve
// ters vekil ölü bir upstream'e bakmaya devam eder.
//
// ── Kapı uzlaştırmadan ÖNCE, ve bu şart ─────────────────────────────
//
// `Reconcile` yapılandırmayı sıfırdan kuruyor ve rotalanabilir replikası
// olmayan uygulamayı ATLIYOR. Konteyner cevap vermeden uzlaştırsaydık
// uygulama yapılandırmadan düşerdi; bir sonraki turda `Check` onu
// sağlıklı görüp gözetmen "iyileşti" derdi ve bir daha uzlaştırmazdı.
// Sonuç: sağlıklı GÖRÜNEN ama dışarıdan erişilemeyen bir uygulama.
func (r *Rollout) Heal(
	ctx context.Context, app store.App, rel store.Release,
) (recreated bool, err error) {
	return r.resume(ctx, app, rel, false)
}

func (r *Rollout) resume(ctx context.Context, app store.App, rel store.Release, planned bool) (recreated bool, err error) {
	if _, err := r.lifecycle.EnsureNetwork(ctx, app.ID); err != nil {
		return false, err
	}
	recreated, err = r.startAndAwait(ctx, app, rel, planned)
	if err != nil {
		return recreated, err
	}

	res, err := r.rec.Reconcile(ctx)
	if err != nil {
		return recreated, err
	}
	WarnSkippedRedirects(res.SkippedRedirects)
	// POZİTİF ÖLÇÜT (K-042): "uzlaştırma hata vermedi" yetmez. Bizim
	// uygulamamız atlandıysa ters vekilde rotası YOK ve dışarıdan hâlâ
	// erişilemez — bunu başarı saymak, iyileşmemiş bir uygulamayı
	// iyileşti diye kaydettirirdi.
	if why, skipped := res.Skipped[app.ID]; skipped {
		return recreated, fmt.Errorf("could not write to the reverse proxy: %s", why)
	}
	return recreated, nil
}

// startAndAwait, replikaları başlatır ve iyileştirme kapısını bekler.
//
// Uygulama bu süre boyunca ATLANAN sayılıyor (Reconciler.markStarting);
// yoksa araya giren bir komşunun yüklemesi, yeni başlayan konteyneri cevap
// vermeden rotaya yazardı. Önce "çalışan replikası var mı" diye bakılmıyor:
// replika bakıştan hemen sonra çöküp yeniden başlatılabilir. Çalışan
// replikanın canlı rotası silinmiyor: atlanan uygulamanınki taşınıyor.
//
// İşaret her dönüşte kalkıyor, başarısızlıkta da: sonradan kendi kendine
// açılan uygulamayı rotaya vekil izleyicisi alıyor, kalıcı işaret onu
// gizlerdi. Heal'ın kendi uzlaştırması işaret kalktıktan SONRA koşmalı.
func (r *Rollout) startAndAwait(
	ctx context.Context, app store.App, rel store.Release, planned bool,
) (recreated bool, err error) {
	defer r.rec.markStarting(app.ID)()
	if app.StopFirst {
		if err := r.stopOthers(ctx, app.ID, rel.ID); err != nil {
			return false, err
		}
	}

	recreated, err = r.ensureReplicas(ctx, app, rel)
	if err != nil {
		return recreated, err
	}
	if planned {
		return recreated, r.awaitReady(ctx, app, rel.ID, r.startGate(app))
	}
	if err := r.awaitReady(ctx, app, rel.ID, r.healGate); err != nil {
		return recreated, fmt.Errorf("stopped at the heal gate: %w", err)
	}
	return recreated, nil
}

// ensureReplicas, hedef sürümün replikalarını ÇALIŞIR hâle getirir.
//
// Var olanı başlatır, eksik olanı imajdan kurar. Hangi indekslerin var
// olduğu HOSTTAN okunuyor, kontrol düzleminden değil: SQLite ne
// istediğimizi biliyor, yalnızca Docker neyin gerçekten durduğunu bilir.
// `staleReleases` ile aynı gerekçe.
func (r *Rollout) ensureReplicas(
	ctx context.Context, app store.App, rel store.Release,
) (bool, error) {
	reps, err := r.lifecycle.ListReplicas(ctx, app.ID)
	if err != nil {
		return false, fmt.Errorf("could not list containers: %w", err)
	}

	present := map[uint32]bool{}
	for _, rep := range reps {
		if rep.ReleaseID == rel.ID {
			present[rep.Index] = rep.Running()
		}
	}

	var recreated bool
	for i := uint32(0); i < app.Replicas; i++ {
		if _, ok := present[i]; !ok {
			// Konteyner kaybolmuş: host yeniden başlamış, elle silinmiş ya
			// da hiç var olmamış (replika sayısı artırılmış). İmajdan
			// kurmak dakikalar sürebilir ama alternatifi eksik replikayla
			// canlıya çıkmaktır.
			if err := r.createReplica(ctx, app, rel, i); err != nil {
				return recreated, fmt.Errorf(
					"could not create missing replica #%d: %w", i, err)
			}
			recreated = true
		}
		err := r.lifecycle.StartReplica(ctx, app.ID, rel.ID, i)
		if execclient.NetworkGone(err) {
			recreated = true
			err = r.rebuildReplica(ctx, app, rel, i)
		}
		if err != nil {
			return recreated, fmt.Errorf("could not start replica #%d: %w", i, err)
		}
		if !present[i] {
			r.noteStart(app, rel.ID, i)
		}
	}

	// ── Ölçek küçültmesinin fazlalıkları ────────────────────────────
	//
	// Döngü yalnızca [0, Replicas) aralığını kuruyor. Replika sayısı
	// azaltıldığında indeksi bu aralığın DIŞINDA kalan konteynerler
	// hostta çalışmaya devam eder — ve eskiden hiçbir şey onları
	// durdurmuyordu, hatta `upstreamsFor` hepsini rotalıyordu. Sonuç:
	// `app update -replicas 1` "başarılı" der, üç konteyner de trafik
	// almaya devam ederdi.
	//
	// ⚠ SIRA: rota ÖNCE daralıyor. Bu fonksiyon dağıtım ve iyileştirme
	// yollarından çağrılıyor ve ikisi de sonunda uzlaştırıyor; ayrıca
	// `upstreamsFor` indeks filtresi sayesinde fazlalıklar zaten trafik
	// almıyor. Yani burada durdurulan konteyner, istek bekleyen bir
	// konteyner DEĞİL.
	//
	// Silinmiyor, yalnızca durduruluyor — K-061'in aynı gerekçesi:
	// tekrar büyütmek gerekirse imajdan kurmaya gerek kalmaz.
	for _, rep := range reps {
		if rep.ReleaseID != rel.ID || rep.Index < app.Replicas {
			continue
		}
		// ⚠ rep.ReleaseID geçiliyor, rel.ID DEĞİL.
		//
		// Yukarıdaki filtre ikisinin eşit olmasını zaten garantiliyor,
		// yani rel.ID yazmak bugün DOĞRU sonuç üretirdi. Ama gezilen
		// öğeyle çağrılan öğe farklı kaynaklardan gelirse aradaki bağ
		// yalnızca filtreye dayanır: filtre bir gün gevşerse çağrı
		// sessizce YANLIŞ sürümü adlandırır ve hiçbir test bunu
		// göremez. Ölçüldü — filtreyi kaldıran mutasyon tam da bu
		// yüzden yeşil geçmişti.
		if _, err := r.lifecycle.StopReplica(
			ctx, app.ID, rep.ReleaseID, rep.Index, r.drain.Grace); err != nil {
			return recreated, fmt.Errorf(
				"could not stop replica #%d over the scale: %w", rep.Index, err)
		}
	}
	return recreated, nil
}

// rebuildReplica, ağı silinmiş kopyayı imajdan yeniden kurup başlatır.
// Diskler ada bağlıdır, konteynerle silinmez.
func (r *Rollout) rebuildReplica(ctx context.Context, app store.App, rel store.Release, i uint32) error {
	if err := r.lifecycle.RemoveReplica(ctx, app.ID, rel.ID, i); err != nil {
		return err
	}
	if err := r.createReplica(ctx, app, rel, i); err != nil {
		return err
	}
	return r.lifecycle.StartReplica(ctx, app.ID, rel.ID, i)
}

// copyEnv, ortam haritasının KOPYASINI verir.
//
// Go'da harita atamak referansı paylaşır. Uygulama tanımındaki haritayı
// doğrudan sürücüye geçirmek, alt katmanlardan birinin onu değiştirmesi
// hâlinde kontrol düzlemindeki kaydın da bozulması demekti — ve bu tür
// bir bozulmanın kaynağını bulmak neredeyse imkânsızdır, çünkü değişiklik
// hiçbir yazma yolundan geçmez.
//
// nil girdi nil döner: "ortam yok" ile "boş ortam" arasında sürücü
// açısından fark yok ve boş harita ayırmanın gereği yok.
func copyEnv(env map[string]string) map[string]string {
	if env == nil {
		return nil
	}
	out := make(map[string]string, len(env))
	for k, v := range env {
		out[k] = v
	}
	return out
}

// replicaVolumes, hacim listesini sürücünün tipine ÇEVİRİR ve kopyalar.
//
// ── Neden kopya? ─────────────────────────────────────────────────────
//
// Go'da dilim ataması alttaki diziyi paylaşır. Uygulama tanımındaki
// dilimi doğrudan geçirmek, alt katmanlardan birinin onu değiştirmesi
// hâlinde kontrol düzlemindeki kaydın da bozulması demekti — ve o
// değişiklik hiçbir yazma yolundan geçmediği için kaynağı bulunamazdı.
//
// Çevrim ayrıca AÇIK bir sınır: depo tipi ile sürücü tipi ayrı kalıyor,
// yani birinde yapılan bir değişiklik diğerine sessizce sızmıyor.
//
// nil girdi nil döner: "hacim yok" için boş dilim ayırmanın gereği yok.
func replicaVolumes(vols []store.VolumeMount) []execclient.VolumeMount {
	if len(vols) == 0 {
		return nil
	}
	out := make([]execclient.VolumeMount, 0, len(vols))
	for _, v := range vols {
		out = append(out, execclient.VolumeMount{
			VolumeName: v.Name,
			MountPath:  v.MountPath,
			// ⚠ ReadOnly TAŞINMALI. Düşerse salt-okunur olması istenen
			// bir hacim YAZILABİLİR bağlanır — sessiz bir yetki
			// genişlemesi ve hiçbir hata üretmez.
			ReadOnly: v.ReadOnly,
		})
	}
	return out
}

// createReplica, tek bir replikayı uygulama tanımından kurar.
//
// ⚠ Alan listesi ELLE yazılmış ve derleyici eksik alanı YAKALAMAZ: atlanan
// alan Go'nun sıfır değerine düşer. `Env` bir dönem tam da böyle eksikti —
// şema, doğrulama ve CLI hazır olsaydı bile konteyner ortamsız doğardı ve
// her katman yeşil görünürdü (K-082).
//
// Buraya alan eklerken, o alanın GERÇEKTEN buradan geçtiğini sınayan bir
// test yazın: internal/deploy/env_test.go ve volumes_test.go bunun iki
// örneği. Her ikisi de dağıtım YOLUNU ve İYİLEŞTİRME yolunu ayrı ayrı
// sınıyor, çünkü ikisi farklı çağrı yolları.
func (r *Rollout) createReplica(
	ctx context.Context, app store.App, rel store.Release, index uint32,
) error {
	return r.lifecycle.CreateReplica(ctx, execclient.CreateReplicaOptions{
		AppID:         app.ID,
		ReleaseID:     rel.ID,
		Index:         index,
		CommitSHA:     rel.CommitSHA,
		Env:           copyEnv(app.Env),
		Volumes:       replicaVolumes(app.Volumes),
		ContainerPort: app.ContainerPort,
		Limits: execclient.Limits{
			MemoryBytes: app.MemoryBytes,
			CPUMillis:   app.CPUMillis,
			BlkioWeight: app.BlkioWeight,
		},
	})
}

// switchTraffic, kapıdan geçirip trafiği devreder ve eskiyi boşaltır.
//
// ── Sıra taşıyıcıdır, dağıtımda da geri almada da AYNI ──────────────
//
//	KAPI → SetActiveRelease → uzlaştır → boşaltma penceresi → eskiyi durdur
//
// Dağıtım ve geri alma bu kuyruğu PAYLAŞIYOR. Kopyalansaydı, sıranın
// taşıdığı garantiler iki yerde ayrı ayrı korunmak zorunda kalırdı ve
// biri düzeltilirken diğeri unutulurdu — sonuç, geri alma sırasında
// siteyi düşüren bir sıra hatası olurdu.
func (r *Rollout) switchTraffic(ctx context.Context, app store.App, releaseID string) error {
	if err := r.awaitReady(ctx, app, releaseID, r.startGate(app)); err != nil {
		// Aday henüz etkinleşmedi.
		return GateError{
			Err:    fmt.Errorf("stopped at the health gate, TRAFFIC NOT MOVED: %w", err),
			Output: lastOutput(ctx, r.lifecycle, app.ID, releaseID, 0),
		}
	}

	if err := r.store.SetActiveRelease(ctx, app.ID, releaseID); err != nil {
		return err
	}

	res, err := r.rec.Reconcile(ctx)
	if err != nil {
		return ProxyError{Err: err}
	}
	// Atlanan ad bir hata değil (domain rotaları yerinde) ama sessiz kalmamalı.
	WarnSkippedRedirects(res.SkippedRedirects)

	// ⚠ BİZİM uygulamamız atlandıysa trafik TAŞINMADI: ters vekilde hâlâ
	// eski sürümün rotası duruyor (ya da hiç rota yok). Eski konteynerleri
	// burada durdurmak, siteyi DÜŞÜRÜRDÜ. Boşaltmaya hiç girilmiyor.
	if _, ourAppSkipped := res.Skipped[app.ID]; ourAppSkipped {
		return ProxyError{Err: SkippedError{Result: res}}
	}

	var drainErr error
	if !app.StopFirst {
		drainErr = r.drainStale(ctx, app.ID, releaseID)
	}

	// Atlanan uygulamalar bir hata DEĞİL ama sessiz de olmamalı: çağıran
	// bunu günlüğe yazıyor. İki durum aynı anda olabileceği için
	// birleştiriliyor — biri diğerini örtmemeli.
	var skippedErr error
	if len(res.Skipped) > 0 {
		skippedErr = SkippedError{Result: res}
	}
	return errors.Join(skippedErr, drainErr)
}

// ProxyError, etkin sürüm yazıldıktan sonra vekilin doğrulanamadığını bildirir.
type ProxyError struct{ Err error }

func (e ProxyError) Error() string { return e.Err.Error() }
func (e ProxyError) Unwrap() error { return e.Err }

// DrainError, dağıtımın BAŞARILI olduğunu ama eski sürümün
// durdurulamadığını bildirir.
//
// ── Neden dağıtım başarısızlığı değil? ──────────────────────────────
//
// Trafik bu noktada çoktan yeni sürüme taşındı ve site sağlıklı. Durdurma
// hatası bir KAYNAK SIZINTISIDIR, bir kesinti değil. `Run`'dan düz bir
// hata döndürmek, CLI'ın çalışan bir dağıtıma "başarısız" demesine yol
// açardı — kullanıcı da muhtemelen geri alırdı. Ayrı tip, çağıranın farkı
// görmesini sağlıyor.
type DrainError struct {
	AppID string
	Err   error
}

func (e DrainError) Error() string {
	return fmt.Sprintf(
		"deploy succeeded (traffic moved) but the old release could not be stopped — %s: %v",
		e.AppID, e.Err)
}

func (e DrainError) Unwrap() error { return e.Err }

// drainStale, trafik taşındıktan sonra eski sürümleri kapatır.
//
// ── Sıra taşıyıcıdır ────────────────────────────────────────────────
//
//	Caddy yüklendi → BOŞALTMA PENCERESİ → durdur
//
// Pencere olmadan: ters vekil yeni upstream'lere çevrilmiş olsa bile eski
// konteynerlere UÇAN istekler var. Onları anında öldürmek, her dağıtımda
// bir avuç kullanıcıya yarım kalmış yanıt göstermek demek.
//
// Pencereden önce durdurmak daha da kötü olurdu: o an trafiği ALAN
// konteyner ölürdü.
func (r *Rollout) drainStale(ctx context.Context, appID, activeID string) error {
	stale, err := r.staleReleases(ctx, appID, activeID)
	if err != nil {
		return DrainError{AppID: appID, Err: err}
	}
	if len(stale) == 0 {
		return nil
	}

	if err := r.clock.Sleep(ctx, r.drain.Window); err != nil {
		return DrainError{AppID: appID, Err: fmt.Errorf("drain interrupted: %w", err)}
	}

	// Tek bir sürümün durdurulamaması diğerlerini engellemiyor: amaç
	// mümkün olduğunca çok kaynağı geri almak, ilk hatada kaçmak değil.
	var errs []error
	for _, id := range stale {
		if _, err := r.lifecycle.StopRelease(ctx, appID, id, r.drain.Grace); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", id, err))
		}
	}
	if len(errs) > 0 {
		return DrainError{AppID: appID, Err: errors.Join(errs...)}
	}
	return nil
}

// staleReleases, hostta duran ama artık AKTİF OLMAYAN sürümleri döndürür.
//
// Kaynak, kontrol düzlemi değil HOST: SQLite ne istediğimizi biliyor, ama
// yalnızca Docker hangi konteynerlerin gerçekten var olduğunu biliyor.
// Önceki bir kadrand çökmesinden kalan sürümler de böylece toplanıyor.
//
// Sıra BELİRLENİMLİ: aksi hâlde aynı arıza her koşuda başka bir sırayla
// günlüğe düşer ve karşılaştırılamaz.
func (r *Rollout) staleReleases(ctx context.Context, appID, activeID string) ([]string, error) {
	reps, err := r.lifecycle.ListReplicas(ctx, appID)
	if err != nil {
		return nil, fmt.Errorf("could not list containers: %w", err)
	}

	seen := map[string]struct{}{}
	var out []string
	for _, rep := range reps {
		if rep.ReleaseID == activeID || rep.ReleaseID == "" {
			continue
		}
		if _, dup := seen[rep.ReleaseID]; dup {
			continue
		}
		seen[rep.ReleaseID] = struct{}{}
		out = append(out, rep.ReleaseID)
	}
	sort.Strings(out)
	return out, nil
}

// SkippedError, yükleme başarılı olduğu hâlde bazı uygulamaların
// rotalanamadığını bildirir.
//
// ── Neden ayrı bir tip? ─────────────────────────────────────────────
//
// Sonucu `(Result, error)` çiftiyle döndürmek, `if err != nil` yazan her
// çağıranın "sitelerin yarısı düştü"yü BAŞARI sayması demekti. Hata
// arayüzünü uygulayan ayrı bir tip, durumu görmezden gelmeyi zorlaştırır:
// yutmak için açıkça `errors.As` ile ayıklamak gerekir.
type SkippedError struct{ Result Result }

func (e SkippedError) Error() string {
	return "some apps could not be routed — " + e.Result.Error()
}

// awaitReady, replikaların trafiğe HAZIR olmasını bekler.
//
// ── İki ayrı soru, iki ayrı ölçüm ───────────────────────────────────
//
//	konteyner ÇALIŞIYOR mu?   → Lifecycle (RUNNING + ağ adresi var)
//	uygulama CEVAP VERİYOR mu? → Prober (sağlık yoluna HTTP isteği)
//
// İkincisi olmadan kapı, açılan ama 500 dönen bir uygulamayı canlıya
// alırdı — bozuk bir commit'in en yaygın hâli tam olarak budur. Faz 1'in
// 4. kabul ölçütü ("bozuk commit kapıda durmalı") ikisinin birlikte
// olmasını gerektiriyor.
//
// HTTP yoklaması kadrand'nin ağa çıkmasını gerektiriyor; birim artık
// `AF_INET`/`AF_INET6` ile çalışıyor ve `IPAddressAllow` ile yalnızca
// Docker'ın özel ağ aralığına sınırlanıyor (bkz. kadrand.service).
//
// ── Ölçüt POZİTİF ──────────────────────────────────────────────────
//
// "Hata görmedim" değil, "arka arkaya N ölçümde HAZIR gördüm". Fark
// önemli: açılışta bir süre RUNNING görünüp sonra ölen bir konteyner tek
// bir ölçümü geçerdi. Ardışık sayaç, ilk başarısız ölçümde SIFIRLANIYOR —
// yoklama başarısızlığı da dahil.
// ── Kapı PARAMETRE, alan değil ──────────────────────────────────────
//
// Dağıtım ve iyileştirme aynı ölçümü yapar ama farklı bütçelerle:
// dağıtımın 90 saniyesi var, iyileştirmenin toplam 30 saniyesi (Faz 1
// ölçütü #3) ve bunun bir kısmı zaten tespite gitti. Kapıyı alandan
// okusaydı, iyileştirme dağıtımın sınırını miras alır ve ölçütü tek bir
// yavaş konteynerle kaçırırdı.
func (r *Rollout) awaitReady(
	ctx context.Context, app store.App, releaseID string, gate GateOptions,
) error {
	deadline := r.clock.Now().Add(gate.Timeout)
	streak := 0
	var last string

	for {
		ready, why := r.readyCount(ctx, app, releaseID)
		if ready >= app.Replicas {
			streak++
			if streak >= gate.Successes {
				return nil
			}
		} else {
			// SIFIRLANIYOR: aralıklı bir başarı, sağlıklı sayılmaz.
			streak = 0
			last = fmt.Sprintf("%d/%d replicas ready (%s)", ready, app.Replicas, why)
		}

		if !r.clock.Now().Before(deadline) {
			if last == "" {
				last = fmt.Sprintf("only %d consecutive successful probes (%d required)",
					streak, gate.Successes)
			}
			return fmt.Errorf("timed out: %s", last)
		}
		if err := r.clock.Sleep(ctx, gate.Interval); err != nil {
			return fmt.Errorf("wait interrupted: %w", err)
		}
	}
}

// readyCount, sürümün trafiğe hazır replika sayısını döndürür.
//
// Bir replika ancak İKİ ölçümü de geçerse sayılıyor: konteyner rotalanabilir
// durumda (RUNNING + adres var) VE sağlık yolu 400'ün altında cevap veriyor.
//
// Sağlık yolu boşsa HTTP ölçümü atlanır. Bu, HTTP konuşmayan iş yükleri
// için açık bir tercihtir ve uygulama tanımında görünür — kablolamada
// gizlenmiş bir istisna değil.
func (r *Rollout) readyCount(ctx context.Context, app store.App, releaseID string) (uint32, string) {
	reps, err := r.lifecycle.ListReplicas(ctx, app.ID)
	if err != nil {
		return 0, fmt.Sprintf("could not list: %v", err)
	}

	var (
		ready   uint32
		states  = map[string]int{}
		unwell  []string
		warming uint32
	)
	for _, rep := range reps {
		if rep.ReleaseID != releaseID {
			continue
		}
		if rep.Index >= app.Replicas {
			// ⚠ SAĞLIK ÖLÇÜSÜ ROTALAMAYLA AYNI KÜMEYE BAKMALI.
			//
			// Uzlaştırıcı indeksi istenen sayının üstünde kalan
			// replikaları rotalamıyor. Burada onları saymak, iki
			// katmanın SAĞLIK konusunda anlaşmaması demekti ve sessiz
			// bir kesinti üretirdi:
			//
			//   3'ten 1'e inildi, #1 hâlâ ayakta, sonra #0 öldü.
			//   Sayan taraf #1'i görüp ready=1 der → "sağlıklı",
			//   iyileştirme koşmaz. Rota ise yalnızca ÖLÜ #0'ı
			//   gösteriyor. Site kapalı, gözetmen sessiz.
			//
			// Fazlalıklar trafik almadığına göre sağlığa da katkı
			// vermezler.
			continue
		}
		young := rep.Running() && r.opening(app, releaseID, rep.Index, rep.CreatedAt)
		if !rep.Routable() {
			if young {
				warming++
			}
			states[rep.State.String()]++
			continue
		}
		if app.HealthPath != "" {
			if err := r.prober.Probe(ctx, rep.IPAddress, app.ContainerPort, app.HealthPath); err != nil {
				if young {
					warming++
				}
				unwell = append(unwell, fmt.Sprintf("#%d: %v", rep.Index, err))
				continue
			}
		}
		ready++
	}

	switch {
	case warming > 0 && ready+warming >= app.Replicas:
		return ready, Starting
	case len(unwell) > 0:
		return ready, "unresponsive replica — " + strings.Join(unwell, "; ")
	case len(states) > 0:
		return ready, fmt.Sprintf("states: %v", states)
	default:
		return ready, "no container of this release is visible"
	}
}
