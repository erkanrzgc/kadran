// Package api, iş istasyonu istemcisine (CLI / Electron sidecar) açılan
// KadranService'i uygular.
//
// Bu paket YETKİSİZ süreçte çalışır. Docker'a, ayrıcalıklı dosya sistemine
// veya rastgele komutlara erişimi yoktur; ayrıcalık gerektiren her şey
// executor'a tipli bir RPC olarak gider.
package api

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"reflect"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/erkanrzgc/kadran/internal/alarm"
	"github.com/erkanrzgc/kadran/internal/appbackup"
	"github.com/erkanrzgc/kadran/internal/audit"
	"github.com/erkanrzgc/kadran/internal/deploy"
	"github.com/erkanrzgc/kadran/internal/execclient"
	"github.com/erkanrzgc/kadran/internal/guardstatus"
	"github.com/erkanrzgc/kadran/internal/hostmetrics"
	"github.com/erkanrzgc/kadran/internal/notifystatus"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/pbconv"
	"github.com/erkanrzgc/kadran/internal/proxydrv"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/version"
)

// Server, KadranService'i uygular.
//
// UnimplementedKadranServiceServer kasıtlı olarak GÖMÜLMEZ; gerekçe için
// docs/decisions.md K-011'e bakın.
type Server struct {
	appBackups *appbackup.Manager
	jobs       AppJobs
	// stopping, kadrand'ın kapanışı; nil olabilir.
	stopping    context.Context
	store       *store.Store
	exec        Executor
	wake        func(context.Context, string) error
	rollout     Rollout
	reconciler  Reconciler
	coordinator *deploy.Coordinator
	alarms      Alarms
	host        HostMetrics
	traffic     Traffic
	databases   databaseService
	redis       databaseService
	// git, kadran-git yonetim istemcisi; nil olabilir (hizmet yok).
	git GitAdmin
	// githubMu, github.connected karsilastir-denetle-sakla adimini siralar.
	githubMu   sync.Mutex
	autoSerial sync.Mutex
	// now, TOTP adımları, jeton süreleri ve bildirim durumunun yaşı için saat.
	now                func() time.Time
	startedAt          time.Time
	runAsUser          string
	notifyStatusPath   string
	securityStatusPath string
	closedPortsPath    string
}

// Alarms, TOTP kilidinin ve kurtarma kodu kullanımının bildirildiği
// alarm yöneticisidir (*alarm.Manager). Nil olabilir: o zaman alarm
// üretilmez, denetim kaydı yine yazılır.
type Alarms interface {
	Raise(ctx context.Context, a store.Alarm)
	Clear(ctx context.Context, id string)
}

// HostMetrics, hostun kaynak sayaçları (K-166); hostmetrics.Reader
// karşılıyor. Arayüz testler için: gerçek /proc her makinede başka.
type HostMetrics interface {
	Read() *kadranv1.HostUsage
	Memory() (total, available uint64, ok bool)
}

// Traffic, ters vekilin istek sayaçları (K-180); *proxydrv.Client karşılıyor.
type Traffic interface {
	Traffic(ctx context.Context, key string, withIPs bool) (*proxydrv.Traffic, error)
}

// Executor, kadrand'nin ayrıcalıklı executor'dan ihtiyaç duyduğu yüzeydir.
//
// Arayüz KULLANILDIĞI yerde tanımlanıyor, uygulandığı yerde değil:
// *execclient.Client onu kendiliğinden karşılıyor.
//
// Gerekçe testten geliyor ve gerçek: dağıtım akışının davranışları
// (derleme yarıda ölürse sürüm mühürleniyor mu, istemci koparsa ne
// oluyor) yalnızca executor'ın cevabı KONTROL EDİLEBİLİRSE sınanabilir.
// Somut tipe bağlı kalsaydık, bu yolları sınamanın tek yolu gerçek bir
// Docker daemon'ı olurdu — yani birim testinde HİÇ sınanmazdı.
type Executor interface {
	Ping(ctx context.Context) (execclient.PingResult, error)
	HostInfo(ctx context.Context) (*kadranv1.HostInfo, error)
	ReadJournal(ctx context.Context, afterSeq uint64, limit uint32) (execclient.JournalPage, error)
	ImageBuild(ctx context.Context, req *kadranv1.ImageBuildRequest, sink execclient.BuildSink) (string, error)
	ContainerLogs(ctx context.Context, opts execclient.LogOptions, sink execclient.LogSink) error
	// ContainerStats, çalışan Kadran konteynerlerinin sayaçları (K-166).
	ContainerStats(ctx context.Context) ([]*kadranv1.ContainerUsage, error)

	// Aşağıdakiler silme ve budama yollarında kullanılıyor.
	//
	// ⚠ Sürümler `ListReleases` ile DEĞİL, konteynerler `ListReplicas`
	// ile bulunuyor. Sebep: `ListReleases` üst sınırla kısıtlı
	// (maxReleaseLimit) ve sürüm sayısı sınırı aşan bir uygulamada bazı
	// konteynerler atlanırdı. Kayıtlar silindikten sonra o konteynerlere
	// ulaşacak hiçbir şey kalmazdı — adları app_id/release_id'den
	// türüyor ve o kayıtlar artık yok.
	//
	// ListReplicas veritabanını göstermez; ListDatabase yalnız onu gösterir (K-171).
	ListReplicas(ctx context.Context, appID string) ([]execclient.Replica, error)
	deploy.PartExecutor
	ListDatabase(ctx context.Context, appID string) ([]execclient.Replica, error)
	StopRelease(ctx context.Context, appID, releaseID string, grace time.Duration) (uint32, error)
	RemoveRelease(ctx context.Context, appID, releaseID string) (uint32, error)
}

// ServerOptions, API sunucusunu yapılandırır.
type ServerOptions struct {
	AppBackups *appbackup.Manager
	// AppJobs, dağıtım komutları ve dosya okuma (K-201, K-203). Nil ise ikisi de
	// "kullanılamıyor" der.
	AppJobs AppJobs
	// Coordinator must be shared with health supervision in the daemon.
	// Nil creates an isolated coordinator for standalone API instances.
	Coordinator *deploy.Coordinator
	// Store, kontrol düzlemi veritabanı. Zorunlu.
	Store *store.Store

	// Executor, ayrıcalıklı executor istemcisi. Zorunlu.
	Executor Executor

	// Rollout, derlenmiş sürümü canlıya alan orkestratör. Zorunlu.
	//
	// ⚠ İsteğe bağlı DEĞİL. Nil bırakılabilseydi, Deploy sessizce
	// "derledim ama trafiği taşımadım" davranışına düşerdi ve bu, akışın
	// en kritik yarısının fark edilmeden kaybolması demekti.
	Rollout Rollout

	// Wake, uygulama kilidi tutulurken uyku kapatıldığında çağrılır.
	Wake func(context.Context, string) error

	// Databases, uygulama veritabanlarını yönetir (K-171). Zorunlu: nil
	// kalsaydı eksik bağlama ancak ilk `db create`'te görünürdü.
	Databases Databases
	// Redis, uygulama Redis'lerini yönetir (K-172). O da zorunlu.
	Redis Databases

	// Reconciler, kontrol düzlemindeki gerçeği ters vekile yansıtır.
	// Zorunlu — Rollout ile TAM OLARAK aynı gerekçeyle.
	//
	// ⚠ Nil bırakılabilseydi `app update -domain` sessizce yarım
	// çalışırdı: alan adı veritabanında değişir, canlıda hiçbir şey
	// olmaz, komut "başarılı" der. Kullanıcı trafiğin taşındığını sanır
	// ve bunu ancak yeni alan adı cevap vermeyince fark eder.
	Reconciler Reconciler

	// İsteğe bağlı: TOTP kilidini ve kurtarma kodu kullanımını bildirir
	// (K-155). kadrand gerçek yöneticiyi veriyor.
	Alarms Alarms

	// İsteğe bağlı: hostun sayaçları. Nil ise hostmetrics.Default().
	Host HostMetrics

	// NotifyStatusPath, göndericinin anahtarsız durum dosyası (K-185).
	NotifyStatusPath string
	// SecurityStatusPath, güvenlik okuyucusunun adres taşımayan durum dosyası (K-188).
	SecurityStatusPath string
	// ClosedPortsPath, kapatılan portların durum dosyası (K-189).
	ClosedPortsPath string

	// İsteğe bağlı: istek sayaçları. Nil ise GetTraffic Unavailable döner.
	Traffic Traffic

	// İsteğe bağlı: kadran-git yönetim istemcisi (K-167). Nil ise GitHub
	// çağrıları FailedPrecondition döner; kadrand yine başlar.
	Git GitAdmin
}

// Rollout, derlenmiş bir sürümü ayağa kaldırıp trafiği ona çevirir.
//
// Arayüz BURADA tanımlı, uygulayan pakette değil: api'nin ihtiyacı bu
// tek yöntem ve dar tutmak, testlerde sahtelemeyi ucuzlatıyor.
type Rollout interface {
	Run(ctx context.Context, app store.App, rel store.Release) error

	// Rollback, ÖNCEDEN dağıtılmış bir sürümü tekrar canlıya alır.
	//
	// Run'dan ayrı bir yöntem çünkü hedefin konteynerleri hostta zaten
	// var (boşaltma durdurur, silmez) ve `CreateReplica` aynı adla ikinci
	// kez çağrılamaz. Kapı, aktivasyon ve boşaltma sırası ikisinde de
	// AYNI koddan geçiyor — bkz. deploy.switchTraffic.
	Rollback(ctx context.Context, app store.App, rel store.Release) (recreated bool, err error)
}

// Reconciler, tüm uygulamaların durumunu ters vekile yansıtır.
//
// Sonuç tipi `deploy.Result` — bir `error` değil. Fark yük taşıyor:
// uzlaştırma BAŞARILI olup yine de bizim uygulamamızı atlamış olabilir
// (ayakta replikası yoksa rota üretilemez). İkisini tek bir hataya
// indirgemek, "trafik taşındı" ile "taşınmadı ama sistem sağlıklı"
// durumlarını ayırt edilemez yapardı.
type Reconciler interface {
	Reconcile(ctx context.Context) (deploy.Result, error)
	TakeOffline(ctx context.Context, appID string, closeRelease func(context.Context) error) error
}

// NewServer, API servisini oluşturur.
func NewServer(opts ServerOptions) (*Server, error) {
	if opts.Store == nil {
		return nil, errors.New("api: a database is required")
	}
	if err := checkExecutor(opts.Executor); err != nil {
		return nil, err
	}
	if err := checkNotTypedNil(opts.Rollout, "rollout orchestrator"); err != nil {
		return nil, err
	}
	if err := checkNotTypedNil(opts.Reconciler, "proxy reconciler"); err != nil {
		return nil, err
	}
	if err := checkNotTypedNil(opts.Databases, "database manager"); err != nil {
		return nil, err
	}
	if err := checkNotTypedNil(opts.Redis, "Redis manager"); err != nil {
		return nil, err
	}
	if opts.Coordinator == nil {
		opts.Coordinator = deploy.NewCoordinator()
	}

	// Hangi kullanıcı olarak çalıştığımız durum ekranında gösterilir:
	// "root" görünüyorsa kurulum bozuk demektir ve bu hemen fark edilmeli.
	runAs := "unknown"
	if u, err := user.Current(); err == nil {
		runAs = u.Username
	}

	if opts.Host == nil {
		opts.Host = hostmetrics.Default()
	}

	return &Server{
		host:        opts.Host,
		traffic:     opts.Traffic,
		store:       opts.Store,
		exec:        opts.Executor,
		appBackups:  opts.AppBackups,
		jobs:        opts.AppJobs,
		wake:        opts.Wake,
		rollout:     opts.Rollout,
		reconciler:  opts.Reconciler,
		coordinator: opts.Coordinator,
		databases: databaseService{
			Databases: opts.Databases, action: "db",
			downAlarm: alarm.KindDatabaseDown, backupAlarm: alarm.KindDatabaseBackup,
		},
		redis: databaseService{
			Databases: opts.Redis, action: "redis",
			downAlarm: alarm.KindRedisDown, backupAlarm: alarm.KindRedisBackup,
		},
		alarms:             opts.Alarms,
		git:                opts.Git,
		now:                time.Now,
		startedAt:          time.Now(),
		runAsUser:          runAs,
		notifyStatusPath:   opts.NotifyStatusPath,
		securityStatusPath: opts.SecurityStatusPath,
		closedPortsPath:    opts.ClosedPortsPath,
	}, nil
}

// checkExecutor, executor bağımlılığının gerçekten kullanılabilir
// olduğunu doğrular.
//
// ── Neden düz bir `== nil` yetmiyor? ────────────────────────────────
//
// Alan somut bir tipken (*execclient.Client) bu kontrol yeterliydi.
// Arayüze çevrilince YENİ bir hatalı durum TEMSİL EDİLEBİLİR hale geldi:
// arayüz içine konmuş TİPLİ bir nil.
//
//	var c *execclient.Client          // nil
//	NewServer(ServerOptions{Executor: c})
//
// Burada `opts.Executor == nil` FALSE'tur — arayüzün tip sözcüğü dolu,
// yalnızca değer sözcüğü nil. Kurucu geçer, hata ilk RPC'de nil
// başvurusu olarak patlar; yani hata kurulum yerinden UZAKTA görünür.
//
// Arayüze geçmek testleri mümkün kıldı (bkz. Executor); bu kontrol, o
// değişikliğin yan etkisini kapatıyor. Kurucuda yakalamak, kadrand'yi
// hatalı kablolamayla ayağa kaldırıp ilk isteği bekletmekten iyidir.
func checkExecutor(e Executor) error {
	return checkNotTypedNil(e, "executor client")
}

// checkNotTypedNil, bir arayüz bağımlılığının GERÇEKTEN kullanılabilir
// olduğunu doğrular.
//
// Düz bir `== nil` yetmiyor: arayüz içine konmuş TİPLİ bir nil, `!= nil`
// döndürür ama ilk çağrıda panikler. Somut tiplerde temsil edilemeyen bu
// durum, alanlar arayüze çevrildiğinde ortaya çıktı.
func checkNotTypedNil(v any, what string) error {
	if v == nil {
		return fmt.Errorf("api: %s is required", what)
	}
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Pointer && rv.IsNil() {
		return fmt.Errorf("api: typed nil %s — a nil pointer was put into an interface", what)
	}
	return nil
}

// Ping, bağlantı canlılığını ve sürüm uyumunu doğrular.
func (s *Server) Ping(ctx context.Context, req *kadranv1.PingRequest) (*kadranv1.PingResponse, error) {
	resp := &kadranv1.PingResponse{
		DaemonVersion:   version.Version,
		ProtocolVersion: version.Protocol,
		ServerTime:      timestamppb.Now(),
	}
	// Okunamazsa alan boş kalır ("bilinmiyor"): Ping bunun yüzden düşmez,
	// zorlama zaten her çağrıda durumu kendisi okuyor.
	if st, err := s.store.TOTP(ctx); err == nil {
		resp.TotpRequired = proto.Bool(st.Enabled())
	}

	// İstemci sürümü farklıysa engellemeyiz ama uyarırız: protokol sürümü
	// aynı olduğu sürece iletişim geçerlidir. Asıl uyumsuzluk denetimini
	// istemci, ProtocolVersion'a bakarak yapar.
	if cv := req.GetClientVersion(); cv != "" && cv != version.Version {
		resp.CompatibilityWarning = "client version " + cv +
			", daemon version " + version.Version + " — upgrading both together is recommended"
	}
	return resp, nil
}

func (s *Server) securityStatus() *kadranv1.SecurityStatus {
	now := s.now()
	return guardstatus.AddClosed(guardstatus.Read(s.securityStatusPath, now).Proto(), guardstatus.ReadClosed(s.closedPortsPath, now))
}

// GetSystemInfo, daemon ve host durumunu döner.
func (s *Server) GetSystemInfo(ctx context.Context, _ *kadranv1.GetSystemInfoRequest) (*kadranv1.GetSystemInfoResponse, error) {
	resp := &kadranv1.GetSystemInfoResponse{
		DaemonVersion:       version.Version,
		DaemonUptimeSeconds: int64(time.Since(s.startedAt).Seconds()),
		RunningAsUser:       s.runAsUser,
		Notify:              notifystatus.Read(s.notifyStatusPath, s.now()),
		Security:            s.securityStatus(),
	}
	if h, err := os.Hostname(); err == nil {
		resp.Hostname = h
	}

	// Executor'a ulaşılamaması ölümcül değildir: durum ekranı bunu
	// göstermeli ki kullanıcı sorunu görebilsin. Hata döndürüp ekranı
	// tamamen boş bırakmak, teşhisi zorlaştırırdı.
	ctx, cancel := context.WithTimeout(ctx, execclient.DefaultTimeout)
	defer cancel()

	ping, err := s.exec.Ping(ctx)
	if err != nil {
		return resp, nil
	}
	resp.ExecutorReachable = true
	resp.ExecutorVersion = ping.Version

	if host, err := s.exec.HostInfo(ctx); err == nil {
		// Bellek executor'dan gelmiyor: o birimde ProcSubset=pid var ve
		// /proc/meminfo görünmüyor (K-166). Okunamazsa alan 0 kalır ve
		// istemci satırı göstermez; değer uydurulmaz.
		if total, available, ok := s.host.Memory(); ok {
			host.MemoryTotalBytes, host.MemoryAvailableBytes = total, available
		}
		resp.Host = host
	}
	return resp, nil
}

// ListAuditRecords, denetim zincirini sayfalı olarak döner.
func (s *Server) ListAuditRecords(ctx context.Context, req *kadranv1.ListAuditRecordsRequest) (*kadranv1.ListAuditRecordsResponse, error) {
	records, err := s.store.ListAudit(ctx, req.GetAfterSeq(), int(req.GetLimit()))
	if err != nil {
		return nil, status.Errorf(codes.Internal, "could not read audit records: %v", err)
	}

	latestSeq, _, err := s.store.AuditHead(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "could not read the chain head: %v", err)
	}

	return &kadranv1.ListAuditRecordsResponse{
		Records:   pbconv.AuditRecordsToProto(records),
		LatestSeq: latestSeq,
	}, nil
}

// VerifyAuditChain, iki bağımsız zinciri de doğrular.
//
// # Neden iki zincir?
//
// Daemon'ın SQLite zinciri ile executor'ın dosya zinciri ayrı tutulur.
// kadrand'nin ele geçirilmesi tehdit modelinin merkezinde: kayıtlar
// yalnızca kadrand'de olsaydı, ele geçirilmiş bir kadrand kendi yaptığı
// ayrıcalıklı çağrıları hiç kaydetmeyebilirdi. Executor kendi günlüğüne
// yazar ve kadrand o dosyaya DOKUNAMAZ (root'un 0700 dizininde, K-102).
//
// ⚠ ÇAPRAZ DOĞRULAMA HENÜZ YOK — ve bu, yukarıdaki gerekçenin bugün
// TAM OLARAK karşılanmadığı anlamına geliyor.
//
// İki zincir bağımsız olarak doğrulanıyor ama birbirlerine ÇAPRAZ
// REFERANSLI DEĞİL. Somut sonucu şudur: kendi kayıtlarını hiç yazmayan,
// ele geçirilmiş bir kadrand için bu RPC `daemon=VALID, executor=VALID`
// döner. Her iki zincir de kendi içinde tutarlıdır; eksik olan, executor
// kaydının daemon tarafında bir karşılığı olup olmadığının SORULMASIDIR.
// Böyle bir karşılaştırma kodu bu dosyada da başka yerde de yoktur.
//
// ⚠ Bu not bir kez BAYATLADI ve yanlış bir şey iddia eder hâle geldi.
// Önceki hâli "Faz 0'da durum değiştiren executor çağrısı olmadığı için
// executor zinciri boş" diyordu; Faz 1 inince `ContainerCreate` ve
// `ImageBuild` yazmaya başladı ama not güncellenmedi. Yani kod, sahip
// olmadığı bir özelliği anlatan bir yorum taşıdı. Ders K-068'in aynısı:
// dokümanın vaadi test altında değilse sessizce yalana dönüşür.
//
// Eksiğin kapanması executor'ın yanıtında yazdığı kaydın hash'ini
// döndürmesini gerektiriyor — yani `exec.proto` değişikliği ve
// ayrıcalıklı yüzey bütçesinden yer. O iş bu nota değil, kendi dilimine
// aittir; buraya kadar YAPILMAMIŞ olarak yazılıdır.
// Doğrulama sonucu neden bool DEĞİL?
//
// Üç ayrı durum var ve ikisini karıştırmak pahalıya patlar:
//
//   - VALID       — zincir doğrulandı.
//   - INVALID     — zincir kırık. Kurcalama şüphesi, araştırılmalı.
//   - UNREACHABLE — doğrulanamadı (executor kapalı, veritabanı okunamadı).
//     Zincir hakkında HİÇBİR ŞEY söylemez.
//
// "Doğrulanamadı"yı "geçersiz" diye raporlamak, executor'ın kapalı olduğu
// her an operatörü olmayan bir saldırının peşine düşürürdü.
func (s *Server) VerifyAuditChain(ctx context.Context, _ *kadranv1.VerifyAuditChainRequest) (*kadranv1.VerifyAuditChainResponse, error) {
	resp := &kadranv1.VerifyAuditChainResponse{}

	checked, err := s.store.VerifyAuditChain(ctx)
	resp.RecordsChecked = checked

	switch {
	case err == nil:
		resp.DaemonStatus = kadranv1.ChainStatus_CHAIN_STATUS_VALID
		resp.Detail = "daemon chain valid"

	case errors.Is(err, audit.ErrChainBroken):
		// Zincirin kendisi kırık: bu gerçek bir bulgu.
		resp.DaemonStatus = kadranv1.ChainStatus_CHAIN_STATUS_INVALID
		// Kopma noktası: doğrulanan son kayıttan sonraki kayıt.
		resp.FirstInvalidSeq = checked + 1
		resp.Detail = err.Error()

	default:
		// Veritabanı okunamadı. Zincir hakkında bir iddiada BULUNMUYORUZ.
		resp.DaemonStatus = kadranv1.ChainStatus_CHAIN_STATUS_UNREACHABLE
		resp.Detail = "could not verify the daemon chain: " + err.Error()
	}

	execStatus, execChecked, execDetail := s.verifyExecutorChain(ctx)
	resp.ExecutorStatus = execStatus
	resp.ExecutorRecordsChecked = execChecked
	resp.ExecutorDetail = execDetail
	return resp, nil
}

// verifyExecutorChain, executor'ın kendi günlüğünü baştan sona doğrular.
func (s *Server) verifyExecutorChain(ctx context.Context) (kadranv1.ChainStatus, uint64, string) {
	ctx, cancel := context.WithTimeout(ctx, execclient.DefaultTimeout)
	defer cancel()

	const pageSize = 500

	v := audit.NewVerifier()
	var after uint64

	for {
		page, err := s.exec.ReadJournal(ctx, after, pageSize)
		if err != nil {
			// Executor'a ulaşılamıyor: günlüğü hakkında bir şey bilmiyoruz.
			// Hata zaten "executor denetim günlüğü okunamadı" diye
			// başlıyor; başına bir kez daha eklemek mesajı okunmaz yapar.
			return kadranv1.ChainStatus_CHAIN_STATUS_UNREACHABLE, v.Count(), err.Error()
		}
		if len(page.Records) == 0 {
			if v.Count() == 0 {
				return kadranv1.ChainStatus_CHAIN_STATUS_VALID, 0,
					"executor chain empty (no privileged operation yet)"
			}
			return kadranv1.ChainStatus_CHAIN_STATUS_VALID, v.Count(),
				"executor chain valid"
		}
		for _, rec := range page.Records {
			if err := v.Next(rec); err != nil {
				return kadranv1.ChainStatus_CHAIN_STATUS_INVALID, v.Count(), err.Error()
			}
		}
		after = page.Records[len(page.Records)-1].Seq
	}
}
