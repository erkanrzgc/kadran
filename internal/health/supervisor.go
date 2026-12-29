// Package health, çöken uygulamaları kimse istemeden ayağa kaldıran
// gözetmen döngüsünü içerir.
//
// ── Daemon'ın var olma sebebi ───────────────────────────────────────
//
// Kadran'ın geri kalanı istek-cevap: bir komut gelir, bir şey olur,
// cevap döner. Bu paket farklı — istemci bağlı olmasa da, kimse
// bakmıyorken de çalışır. Faz 1 ölçütü #3 tam olarak bunu ölçüyor:
// `docker kill` sonrası uygulama 30 saniye içinde geri gelmeli.
package health

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/erkanrzgc/kadran/internal/alarm"
	"github.com/erkanrzgc/kadran/internal/audit"
	"github.com/erkanrzgc/kadran/internal/deploy"
	"github.com/erkanrzgc/kadran/internal/store"
)

// Healer, sağlık ölçümünü ve iyileştirmeyi yapan orkestratördür.
//
// İkisi de `*deploy.Rollout` üzerinde: "sağlıklı" tanımı dağıtım
// kapısının kullandığı tanımın AYNISI olsun diye. İki kopya olsaydı biri
// düzeltilirken diğeri kayardı ve Faz 1'in iki ölçütü birbirinden
// habersiz farklı şeyler ölçmeye başlardı.
type Healer interface {
	Check(ctx context.Context, app store.App, releaseID string) (uint32, string)
	Heal(ctx context.Context, app store.App, rel store.Release) (bool, error)
}

// Deployments, gözetmenin neyi izleyeceğini söyleyen kontrol düzlemidir.
type Deployments interface {
	ActiveDeployments(ctx context.Context) ([]store.Deployment, error)
	ActiveDeployment(ctx context.Context, appID string) (store.Deployment, error)
	GetApp(ctx context.Context, id string) (store.App, error)
	GetRelease(ctx context.Context, appID, releaseID string) (store.Release, error)
}

// Auditor, gözetmenin kararlarını hash-zincirine yazar.
type Auditor interface {
	AppendAudit(ctx context.Context, rec audit.Record) (audit.Record, error)
}

// Alarms, gözetmenin "artık kurtaramıyorum" noktasını dışarı bildirir.
//
// ── Neden gözetmen bunu kendisi karar vermiyor ──────────────────────
//
// Gözetmen iyileştirmeyi SONSUZA KADAR deniyor ve bu doğru: geçici bir
// arıza (dolu disk, düşen bağımlılık) sonradan düzelebilir ve o an
// uygulama kendiliğinden ayağa kalkmalı. Ama denemeyi sürdürmek ile
// "her şey yolunda" demek aynı şey değil — art arda başarısız
// iyileştirme, operatörün bilmesi gereken bir durumdur.
//
// Alarm mantığı burada DEĞİL çünkü kenar tetikleme durumu kadrand'nin
// ömründen uzun yaşamak zorunda; gözetmenin kendi durumu ise bilerek
// bellekte ve süreçle birlikte ölüyor.
type Alarms interface {
	Raise(ctx context.Context, a store.Alarm)
	Clear(ctx context.Context, id string)
}

// NopAlarms, hiçbir şey bildirmeyen alarm hedefidir.
//
// Yalnızca alarm davranışını sınamayan testler için. Üretimde
// kullanılması, sessiz arızaya karşı yazılmış mekanizmanın sessizce
// kapatılması olurdu.
type NopAlarms struct{}

// Raise, hiçbir şey yapmaz.
func (NopAlarms) Raise(context.Context, store.Alarm) {}

// Clear, hiçbir şey yapmaz.
func (NopAlarms) Clear(context.Context, string) {}

// Clock, bekleme davranışını sınanabilir kılar.
//
// ZORUNLU, isteğe bağlı değil: gerçek saatle yazılmış bir gözetmen testi
// 30 saniyelik uykular demektir ve tam da kararlılığın en kritik olduğu
// yerde titrek testler üretir.
type Clock interface {
	Now() time.Time
	Sleep(ctx context.Context, d time.Duration) error
}

// SystemClock, gerçek zamanı kullanan saattir.
//
// `deploy` paketindekinin kopyası değil ikizi: on satırlık bir sarmalayıcı
// için paketler arası bağımlılık kurmak, "sağlıklı" tanımını paylaşmak
// gibi anlamlı bir paylaşım değil. Bu tip bir gün değişirse ikisinin
// birlikte değişmesi de gerekmiyor.
func SystemClock() Clock { return systemClock{} }

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

func (systemClock) Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Options, gözetmenin davranışını belirler.
type Options struct {
	Parts PartService
	// Coordinator is shared with API lifecycle mutations in the daemon.
	Coordinator *deploy.Coordinator
	// Interval, ölçümler arası bekleme.
	Interval time.Duration
	// FailuresBeforeHeal, iyileştirmeden önce kaç ARDIŞIK başarısız
	// ölçüm gerektiği.
	FailuresBeforeHeal int
	// BackoffBase, ilk iyileştirmeden sonraki bekleme.
	BackoffBase time.Duration
	// BackoffMax, geri çekilmenin üst sınırı.
	BackoffMax time.Duration
	// HealsBeforeAlarm, alarm açılmadan önce kaç iyileştirmenin ARDIŞIK
	// başarısız olması gerektiği.
	HealsBeforeAlarm int
	// CrashesBeforeAlarm, CrashWindow içinde kaç BAŞARILI iyileştirmenin
	// "sürekli çöküyor" sayıldığı. Her seferinde ayağa kalkan uygulama
	// HealsBeforeAlarm'a hiç ulaşmaz.
	CrashesBeforeAlarm int
	CrashWindow        time.Duration
	// Progress, gözetmen ilerledikçe çağrılır: her turun başında ve her
	// uygulama ziyaretinden sonra (nil olabilir). kadrand'nin watchdog'u
	// buna bakıyor (K-115).
	//
	// Tur sonunda DEĞİL ziyaret başına: iyileştirme turun içinde, uygulama
	// uygulama koşuyor. Birkaç sağlıksız uygulamalı bir tur, uygulama
	// sayısıyla büyüyen bir süre alır; tur sonu damgası meşru bir yükü
	// "takılma" sanırdı.
	//
	// Açılış turunda birden çok goroutine'den aynı anda çağrılır.
	Progress func()
	// OnHealed, her başarılı Heal çağrısından hemen sonra, o ziyaretin
	// goroutine'inde çalışır; açılış turunda aynı anda birden çok kez
	// çağrılabilir. Nil olabilir, gözetmeni bekletmemelidir.
	OnHealed func()
}

// DefaultOptions, Faz 1 ölçütü #3'ün bütçesine göre seçildi.
//
//	tespit     : 3 × 2sn                    ≈  6 sn
//	iyileştirme: deploy.DefaultHealGate     ≈  4 sn
//	                                  toplam ≈ 10 sn   (bütçe: 30 sn)
//
// `FailuresBeforeHeal: 1` OLMAZ: tek bir başarısız yoklama, ağır yük
// altındaki sağlıklı bir uygulamada da olur ve gözetmen onu yeniden
// başlatarak GERÇEK bir kesinti üretirdi. Üç ardışık ölçüm, geçici
// dalgalanmayı çökmeden ayırıyor.
//
// Bu değerleri büyütmeden önce yukarıdaki toplamı yeniden hesapla —
// testler sahte saatle koştuğu için ölçüt kaçırıldığında YEŞİL kalırlar.
var DefaultOptions = Options{
	Interval:           2 * time.Second,
	FailuresBeforeHeal: 3,
	BackoffBase:        15 * time.Second,
	BackoffMax:         10 * time.Minute,
	// Üç ardışık başarısız iyileştirme ≈ 15+30+60 = 105 saniye.
	//
	// `1` OLMAZ: tek bir başarısız iyileştirme, imaj çekilirken ya da
	// host anlık yük altındayken de olur ve alarm hemen çalarsa
	// kendiliğinden düzelen durumlar için gürültü üretir — yani alarmın
	// güvenilirliğini ilk günden yakar.
	HealsBeforeAlarm:   3,
	CrashesBeforeAlarm: 3,
	CrashWindow:        time.Hour,
}

// appState, tek bir uygulamanın gözetim durumudur.
//
// ⚠ BELLEKTE tutuluyor, diske yazılmıyor: kadrand yeniden başlayınca
// sayaçlar sıfırlanır ve sürekli çöken bir uygulama geri çekilmesini
// kaybeder. Kabul edilen bir ödünç — kalıcılaştırmak her yoklamada yazma
// demekti ve gözetmenin kendisi bir sorun kaynağına dönüşürdü.
type appState struct {
	parts      map[string]*partState
	releaseID  string
	failures   int
	unhealthy  bool
	heals      int
	nextHealAt time.Time

	// repairs, son CrashWindow içindeki başarılı iyileştirmeler.
	repairs []time.Time
}

// startupParallel, açılış turunda aynı anda ziyaret edilen uygulama sayısı.
//
// Sıralı turda her uygulama öncekilerin hazır olmasını bekliyordu (Hetzner'de
// uygulama başına ~2,5 sn, K-169). Sınır, küçük bir sunucuda bütün
// konteynerlerin birden açılmasını önlemek için; 4 değeri ölçülmedi.
const startupParallel = 4

// Supervisor, aktif dağıtımları yoklar ve çökenleri ayağa kaldırır.
type Supervisor struct {
	coordinator *deploy.Coordinator
	healer      Healer
	store       Deployments
	audit       Auditor
	alarms      Alarms
	clock       Clock
	opts        Options

	// state, uygulama kimliğinden duruma. stateMu yalnız HARİTAYI korur ve
	// ölçüm, iyileştirme ya da denetim yazılırken tutulmaz. Bir *appState'e
	// aynı anda tek ziyaret dokunur: turda uygulama başına bir dağıtım var
	// ve tur, ziyaretleri bitmeden bitmiyor.
	stateMu sync.Mutex
	state   map[string]*appState
	// services, veritabanı izleyicileri; kurulduktan sonra değişmez.
	services []*databaseWatch
}

// New, gözetmeni kurar.
func New(
	h Healer, dbs, redis Databases, d Deployments, a Auditor, al Alarms, c Clock, o Options,
) (*Supervisor, error) {
	if h == nil || dbs == nil || redis == nil || d == nil || a == nil || al == nil || c == nil {
		return nil, errors.New(
			"health: healer, databases, Redis servers, store, auditor, alarm and clock are required")
	}
	if o.Interval <= 0 || o.FailuresBeforeHeal <= 0 {
		return nil, errors.New("health: interval and failure threshold must not be zero")
	}
	if o.BackoffBase <= 0 || o.BackoffMax < o.BackoffBase {
		return nil, errors.New("health: backoff base must not be zero or exceed the cap")
	}
	if o.HealsBeforeAlarm <= 0 {
		return nil, errors.New("health: alarm threshold must not be zero")
	}
	if o.CrashesBeforeAlarm <= 0 || o.CrashWindow <= 0 {
		return nil, errors.New("health: crash threshold and window must not be zero")
	}
	if o.Coordinator == nil {
		o.Coordinator = deploy.NewCoordinator()
	}
	s := &Supervisor{
		coordinator: o.Coordinator,
		healer:      h, store: d, audit: a, alarms: al, clock: c, opts: o,
		state: map[string]*appState{},
	}
	s.services = []*databaseWatch{newPostgresWatch(s, dbs), newRedisWatch(s, redis)}
	return s, nil
}

// Run, önce bir açılış turu koşar, sonra bağlam iptal edilene kadar
// döngüyü sürdürür.
//
// Eskiden önce bekliyordu: "konteynerler açılışta zaten ayağa kalkıyor,
// geçiş anını çökmüş sanmayalım" diye. Öyle değil: konteynerlerin
// yeniden başlatma politikası bilerek "no" (dockerdrv), host yeniden
// başlayınca onları gözetmenden başka kimse kaldırmıyor. Eşiği beklemek
// her reboot'ta kesintiye ~8 sn ekliyordu (K-169, 28 Kasım GCP).
func (s *Supervisor) Run(ctx context.Context) error {
	slog.Info("health supervisor started",
		"interval", s.opts.Interval,
		"threshold", s.opts.FailuresBeforeHeal)

	s.StartupCycle(ctx)
	for {
		if err := s.clock.Sleep(ctx, s.opts.Interval); err != nil {
			slog.Info("health supervisor stopped")
			return ctx.Err()
		}
		s.Cycle(ctx)
	}
}

// Cycle, tek bir gözetim turudur.
//
// Dışa açık: testler döngüyü gerçek zamanla koşturmak zorunda kalmasın.
// Hiçbir hata döndürmüyor — tek bir uygulamanın sorunu diğerlerinin
// gözetimini durdurmamalı; hatalar günlüğe ve denetim zincirine gidiyor.
//
// Veritabanları her turda uygulamalardan önce (K-171).
func (s *Supervisor) Cycle(ctx context.Context) {
	s.eachService(func(w *databaseWatch) {
		w.databaseCycle(ctx, func(ctx context.Context, db store.AppDatabase) { w.visitDatabase(ctx, db) })
	})
	s.cycle(ctx, s.opts.FailuresBeforeHeal, 1)
}

// StartupCycle, açılıştaki TEK turdur: hazır olmayan uygulamayı eşik
// beklemeden iyileştirir.
//
// Eşik geçici dalgalanmayı çökmeden ayırmak için var; açılışta ayırt
// edilecek bir dalgalanma yok. Konteyner çalışıyor ama henüz hazır
// değilse (kadrand bir dağıtımın ortasında yeniden başladıysa)
// iyileştirme onu yeniden kurmuyor: `StartReplica` çalışana dokunmuyor,
// kısa kapı hazır olmasını bekliyor. Bedeli bir denetim kaydı.
//
// Başarısızlık geri çekilmeyi normal tur gibi ilerletiyor: bozuk imajlı
// bir uygulama her kadrand yeniden başlangıcında ekstra deneme almıyor
// (yalnız açılışta bir tane).
//
// Uygulamalar burada paralel ziyaret ediliyor: host yeniden başlayınca hepsi
// birden kapalı ve sırayla iyileştirmek sondakini öncekiler kadar bekletirdi.
// Normal tur sıralı kalıyor.
//
// Önce veritabanları: uygulamalar en çok databaseStartupWait bekler (K-171).
func (s *Supervisor) StartupCycle(ctx context.Context) {
	s.startDatabases(ctx)
	s.cycle(ctx, 1, startupParallel)
}

// cycle, bir gözetim turudur; threshold iyileştirmeden önce gereken
// ardışık başarısız ölçüm, limit aynı anda ziyaret edilen uygulama sayısıdır.
func (s *Supervisor) cycle(ctx context.Context, threshold, limit int) {
	// Uygulamasız bir sunucuda da damga tazelenmeli: boş gözetmen
	// takılmış değildir.
	s.progress()

	deps, err := s.store.ActiveDeployments(ctx)
	if err != nil {
		slog.Warn("supervision: active deployments could not be read", "error", err)
		return
	}

	live := make(map[string]struct{}, len(deps))
	slots := make(chan struct{}, limit)
	var visits sync.WaitGroup
	for _, d := range deps {
		if d.AsleepSince != 0 {
			continue
		}
		live[d.AppID] = struct{}{}
		// Yer, goroutine başlamadan ÖNCE alınıyor: limit 1 iken ziyaretler
		// dağıtım sırasıyla ve üst üste binmeden koşar.
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
		}
		// Kapanışta sıradaki uygulamalara başlanmıyor.
		if ctx.Err() != nil {
			break
		}
		visits.Go(func() {
			defer func() { <-slots }()
			s.visit(ctx, d, threshold)
			s.progress()
		})
	}
	visits.Wait()
	if ctx.Err() != nil {
		return // live eksik olabilir, budama yapılmaz
	}

	// Artık aktif olmayan uygulamaların durumu bırakılıyor: silinen ya da
	// dağıtımı kaldırılan uygulamalar için sayaç tutmak, haritayı
	// sınırsız büyütürdü.
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	for id := range s.state {
		if _, ok := live[id]; !ok {
			delete(s.state, id)
		}
	}
}

func (s *Supervisor) progress() {
	if s.opts.Progress != nil {
		s.opts.Progress()
	}
}

// visit, tek bir dağıtımı ölçer ve gerekiyorsa iyileştirir.
func (s *Supervisor) visit(ctx context.Context, d store.Deployment, threshold int) {
	st := s.stateFor(d)

	app, err := s.store.GetApp(ctx, d.AppID)
	if err != nil {
		slog.Warn("supervision: app could not be read", "app", d.AppID, "error", err)
		return
	}

	if app.AsleepSince != 0 {
		return
	}
	if len(app.Parts) > 0 && !s.partsReady(ctx, d, st) {
		return
	}
	ready, why := s.healer.Check(ctx, app, d.ReleaseID)
	// İptal edilmiş bağlamda düşen ölçüm sağlık bilgisi taşımaz: kadrand
	// duruyor. Sayılsaydı açılış turu (eşik 1) kapanışı "app unhealthy"
	// diye yazardı (Hetzner v0.15.0 yükseltmesi, K-169).
	if ctx.Err() != nil {
		return
	}
	if why == deploy.Starting {
		st.failures = 0
		return
	}
	if ready >= app.Replicas {
		s.healthyAfterCheck(ctx, d, st)
		return
	}

	st.failures++
	if st.failures < threshold {
		return
	}
	if !st.unhealthy {
		st.unhealthy = true
		slog.Warn("app unhealthy", "app", d.AppID, "reason", why)
		s.record(ctx, "app.unhealthy", d, audit.OutcomeFailure,
			fmt.Sprintf(`{"ready":%d,"replicas":%d,"why":%q}`, ready, app.Replicas, why))
	}
	if s.clock.Now().Before(st.nextHealAt) {
		return
	}
	s.heal(ctx, app, d, st)
}

func (s *Supervisor) healthyAfterCheck(ctx context.Context, d store.Deployment, st *appState) {
	// Sağlıklı ölçüm de geçmiş çökmeler için alarm açabilir.
	// Uyutma ölçüm sırasında başlamışsa o kararı artık verme.
	if len(st.repairs) >= s.opts.CrashesBeforeAlarm {
		release, ok := s.coordinator.TryAcquire(d.AppID)
		if !ok {
			return
		}
		defer release()
		cur, err := s.store.ActiveDeployment(ctx, d.AppID)
		if err != nil || cur.AsleepSince != 0 || cur.ReleaseID != d.ReleaseID {
			return
		}
	}
	s.markHealthy(ctx, d.AppID, st)
}

// stateFor, uygulamanın durumunu döndürür; sürüm değiştiyse SIFIRLAR.
//
// Yeni bir dağıtım ya da geri alma, eski sürümün sayaçlarını geçersiz
// kılar: taze sürüm, öncekinin geri çekilme cezasını miras almamalı.
func (s *Supervisor) stateFor(d store.Deployment) *appState {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	st, ok := s.state[d.AppID]
	if !ok || st.releaseID != d.ReleaseID {
		st = &appState{releaseID: d.ReleaseID}
		s.state[d.AppID] = st
	}
	return st
}

func (s *Supervisor) dropState(appID string) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	delete(s.state, appID)
}

// markHealthy, sağlıklı ölçümü işler ve GEÇİŞ anında denetim kaydı yazar.
//
// Her sağlıklı turda değil yalnızca geçişte: iki saniyede bir kayıt,
// hash zincirini gürültüyle doldurup `audit verify` çıktısını
// okunamaz hâle getirirdi.
func (s *Supervisor) markHealthy(ctx context.Context, appID string, st *appState) {
	if st.unhealthy {
		slog.Info("app recovered", "app", appID, "attempt", st.heals)
		s.record(ctx, "app.healed",
			store.Deployment{AppID: appID, ReleaseID: st.releaseID},
			audit.OutcomeSuccess, fmt.Sprintf(`{"attempts":%d}`, st.heals))
	}
	st.failures = 0
	st.unhealthy = false
	st.heals = 0
	st.nextHealAt = time.Time{}

	// Alarm KOŞULSUZ kapatılıyor — `st.unhealthy` kontrolünün dışında.
	//
	// Gerekçe yeniden başlatma: kadrand çöküp kalktığında bellekteki
	// `st` sıfırlanır ama alarm satırı diskte DURUR. Kapatmayı
	// `st.unhealthy`'ye bağlasaydık, yeniden başlatmadan sonra sağlıklı
	// dönen bir uygulamanın alarmı sonsuza kadar açık kalırdı — ve
	// kapanmayan bir alarm, bakılmayan bir alarma dönüşür.
	//
	// Kapatma da kenar tetiklemeli: etkin alarm yoksa sessiz.
	s.alarms.Clear(ctx, alarm.KindHealExhausted+":"+appID)

	// Çökme alarmı uygulama sağlıklı görünürken de açık kalır; pencere boyunca
	// hiç çökmeyince kapanır. Sayaç bellekte: kadrand yeniden başlarsa ya da
	// yeni sürüm yayına çıkarsa ilk sağlıklı ölçüm kapatır.
	// Açma da kapatma da her turda yinelenir: yazılamayan alarm kaybolmaz.
	st.repairs = s.recentRepairs(st)
	if len(st.repairs) == 0 {
		s.alarms.Clear(ctx, alarm.KindAppCrashing+":"+appID)
	}
	s.raiseCrash(ctx, appID, st)
}

// recentRepairs, pencerenin dışında kalan iyileştirmeleri atar.
func (s *Supervisor) recentRepairs(st *appState) []time.Time {
	oldest := s.clock.Now().Add(-s.opts.CrashWindow)
	return slices.DeleteFunc(slices.Clone(st.repairs), func(t time.Time) bool { return !t.After(oldest) })
}

// noteCrash, başarılı bir iyileştirmeyi sayar.
func (s *Supervisor) noteCrash(ctx context.Context, appID string, st *appState) {
	st.repairs = append(s.recentRepairs(st), s.clock.Now())
	s.raiseCrash(ctx, appID, st)
}

// raiseCrash, penceredeki çökmeler eşiğe ulaştıysa alarmı açar.
func (s *Supervisor) raiseCrash(ctx context.Context, appID string, st *appState) {
	if len(st.repairs) < s.opts.CrashesBeforeAlarm {
		return
	}
	s.alarms.Raise(ctx, store.Alarm{
		ID: alarm.KindAppCrashing + ":" + appID, Kind: alarm.KindAppCrashing, Target: appID,
		Severity: store.SeverityWarning, Since: st.repairs[0],
		Detail: fmt.Sprintf("it stopped working %d times within %d minutes and was started again each time; see kadran logs %s",
			len(st.repairs), int(s.opts.CrashWindow.Minutes()), appID),
	})
}

// heal, iyileştirmeyi dener ve geri çekilmeyi ilerletir.
func (s *Supervisor) heal(ctx context.Context, app store.App, d store.Deployment, st *appState) {
	// A build can hold the app for minutes. Limit this cycle's queue wait so
	// unrelated apps and the supervisor watchdog keep making progress.
	waitCtx, cancel := context.WithTimeout(ctx, s.opts.Interval)
	release, err := s.coordinator.Acquire(waitCtx, d.AppID)
	cancel()
	if err != nil {
		slog.Debug("supervision: app lifecycle busy, repair postponed", "app", d.AppID, "error", err)
		return
	}
	defer release()

	// ── YARIŞ KORUMASI ──────────────────────────────────────────────
	//
	// Aktif sürüm, tur başında okunduktan sonra değişmiş olabilir: aynı
	// anda bir dağıtım ya da geri alma trafiği taşımış olabilir. Bunu
	// kontrol etmeseydik, TAM O SIRADA eskiyen bir sürümün konteynerlerini
	// ayağa kaldırır ve boşaltmayla yarışırdık.
	cur, err := s.store.ActiveDeployment(ctx, d.AppID)
	if err != nil || cur.AsleepSince != 0 || cur.ReleaseID != d.ReleaseID {
		slog.Info("supervision: active release changed, repair skipped",
			"app", d.AppID, "expected", d.ReleaseID, "current", cur.ReleaseID)
		s.dropState(d.AppID)
		return
	}

	// App updates can have changed scale, environment or health path while
	// we waited. Read the definition and readiness again under ownership.
	app, err = s.store.GetApp(ctx, d.AppID)
	if err != nil {
		slog.Warn("supervision: current app could not be read", "app", d.AppID, "error", err)
		return
	}
	if ready, why := s.healer.Check(ctx, app, d.ReleaseID); why == deploy.Starting {
		return
	} else if ready >= app.Replicas {
		s.markHealthy(ctx, d.AppID, st)
		return
	}

	rel, err := s.store.GetRelease(ctx, d.AppID, d.ReleaseID)
	if err != nil {
		slog.Warn("supervision: release could not be read", "app", d.AppID, "error", err)
		return
	}

	st.heals++
	st.nextHealAt = s.clock.Now().Add(s.backoff(st.heals))
	// Sayaç sıfırlanıyor: iyileştirmeden sonra konteynerin açılması için
	// zaman tanınmalı. Sıfırlamasaydık bir sonraki tur eşiği ANINDA
	// aşar ve geri çekilme hiç devreye girmeden art arda denerdik.
	st.failures = 0

	recreated, healErr := s.healer.Heal(ctx, app, rel)
	if healErr != nil {
		slog.Warn("repair failed", "app", d.AppID,
			"attempt", st.heals, "next", st.nextHealAt, "error", healErr)
		s.record(ctx, "app.heal", d, audit.OutcomeFailure,
			fmt.Sprintf(`{"attempt":%d,"error":%q}`, st.heals, healErr.Error()))

		// ── "Kurtaramazsa haberin olmaz" ────────────────────────────
		//
		// Gözetmen denemeyi sürdürüyor ve sürdürmeli; ama eşiği aşan
		// ardışık başarısızlık artık geçici bir dalgalanma değil.
		//
		// Her başarısızlıkta değil, EŞİKTEN SONRA her turda çağrılıyor:
		// alarmın kendisi kenar tetiklemeli olduğu için tekrarlar
		// sessizce yutuluyor ve burada ayrıca sayaç tutmaya gerek yok.
		if st.heals >= s.opts.HealsBeforeAlarm {
			s.alarms.Raise(ctx, store.Alarm{
				ID:       alarm.KindHealExhausted + ":" + d.AppID,
				Kind:     alarm.KindHealExhausted,
				Target:   d.AppID,
				Severity: store.SeverityCritical,
				Since:    s.clock.Now(),
				// ⚠ healErr'in METNİ yazılmıyor: alarm ayrıntısı
				// denetim zincirine de düşüyor ve zincir ekle-sadece.
				// Derleme/çalıştırma hatası kullanıcının deposundan
				// gelen metin taşıyabilir (K-053'ün aynı gerekçesi).
				Detail: fmt.Sprintf(
					"%d consecutive repairs failed — the supervisor "+
						"cannot bring the app back up", st.heals),
			})
		}
		return
	}
	if s.opts.OnHealed != nil {
		s.opts.OnHealed()
	}
	slog.Info("repair applied", "app", d.AppID,
		"attempt", st.heals, "recreated", recreated)
	s.record(ctx, "app.heal", d, audit.OutcomeSuccess,
		fmt.Sprintf(`{"attempt":%d,"recreated":%t}`, st.heals, recreated))
	s.noteCrash(ctx, d.AppID, st)
}

// backoff, n'inci denemeden sonraki beklemeyi verir.
//
// Üstel ve TAVANLI: sürekli çöken bir uygulama (bozuk imaj, eksik ortam
// değişkeni) sonsuza kadar saniyede bir yeniden başlatılırsa hem
// günlükleri hem CPU'yu yer. Tavan olmasaydı kayma sonunda taşardı.
func (s *Supervisor) backoff(n int) time.Duration {
	d := s.opts.BackoffBase
	for i := 1; i < n; i++ {
		d *= 2
		if d >= s.opts.BackoffMax {
			return s.opts.BackoffMax
		}
	}
	return d
}

// record, denetim zincirine yazar. Yazamamak gözetimi durdurmaz.
func (s *Supervisor) record(
	ctx context.Context, action string, d store.Deployment,
	outcome audit.Outcome, params string,
) {
	rec := audit.Record{
		Actor:      audit.SystemActor("supervisor"),
		Action:     action,
		Target:     "app/" + d.AppID + "/release/" + d.ReleaseID,
		ParamsJSON: params,
		Outcome:    outcome,
		Source:     audit.SourceDaemon,
	}
	if _, err := s.audit.AppendAudit(ctx, rec); err != nil {
		slog.Error("supervision audit record could not be written", "action", action, "error", err)
	}
}
