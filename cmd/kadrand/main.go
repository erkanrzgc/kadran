// kadrand, Kadran'ın kontrol düzlemi daemon'ıdır.
//
// YETKİSİZ çalışır. Docker grubunda değildir, hiçbir yeteneği (capability)
// yoktur ve ayrıcalık gerektiren her şeyi executor'a tipli bir RPC olarak
// gönderir. `sudo -u kadran docker ps` BAŞARISIZ OLMAK ZORUNDADIR — ürünün
// tamamı bu iddiaya dayanır.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"os/user"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/erkanrzgc/kadran/internal/alarm"
	"github.com/erkanrzgc/kadran/internal/api"
	"github.com/erkanrzgc/kadran/internal/appbackup"
	"github.com/erkanrzgc/kadran/internal/apprun"
	"github.com/erkanrzgc/kadran/internal/audit"
	"github.com/erkanrzgc/kadran/internal/autodeploy"
	"github.com/erkanrzgc/kadran/internal/dbsetup"
	"github.com/erkanrzgc/kadran/internal/deploy"
	"github.com/erkanrzgc/kadran/internal/execclient"
	"github.com/erkanrzgc/kadran/internal/gitclient"
	"github.com/erkanrzgc/kadran/internal/grpcserve"
	"github.com/erkanrzgc/kadran/internal/health"
	"github.com/erkanrzgc/kadran/internal/history"
	"github.com/erkanrzgc/kadran/internal/hostmetrics"
	"github.com/erkanrzgc/kadran/internal/liveness"
	"github.com/erkanrzgc/kadran/internal/logutil"
	"github.com/erkanrzgc/kadran/internal/proxydrv"
	"github.com/erkanrzgc/kadran/internal/sdnotify"
	"github.com/erkanrzgc/kadran/internal/sleep"
	"github.com/erkanrzgc/kadran/internal/sockets"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/vault"
	"github.com/erkanrzgc/kadran/internal/version"
)

// sourceCommit, derlemenin 40 haneli commit'i; veritabanı imajı ondan
// derlenir (K-171). Derleme betikleri `-X main.sourceCommit=…` ile doldurur,
// geliştirme derlemesinde boştur. internal/version'da DEĞİL: orası ayrıcalıklı
// kodun satır sınırına giriyor.
var sourceCommit string

const (
	defaultSocket      = "/run/kadran/api.sock"
	defaultExecSocket  = "/run/kadran-exec/exec.sock"
	defaultCaddySocket = "/run/kadran-proxy/proxy.sock"
	notifyStatusPath   = "/run/kadran-notify.status"
	securityStatusPath = "/run/kadran-guard.status"
	closedPortsPath    = "/run/kadran-ports-status/kadran-ports.status"
	// defaultGitAdminSocket, kadran-git yönetim soketi (K-167). Bayrak yok:
	// birim dosyasına yazılmaz. Soket yoksa kadrand yine başlar.
	defaultGitAdminSocket = "/run/kadran-git/admin.sock"
	defaultDB             = "/var/lib/kadran/kadran.db"
	defaultClientGroup    = "kadran-client"
	// defaultVaultRecipient, kasanın AÇIK anahtarı (K-123). root 0644:
	// daemon okur, yazamaz. Yol bayrak varsayılanı, birim dosyasında yazılı
	// değil: ExecStart'ı yeniden yazan bir drop-in yeni bayrağı düşürürdü.
	defaultVaultRecipient = "/etc/kadran/vault.pub"
)

func main() {
	if err := run(); err != nil {
		slog.Error("daemon could not start", "error", err)
		os.Exit(1)
	}
}

// newProxyWake, izleyicinin kanalını ve gözetmeni bekletmeyen bildirim
// işlevini döndürür. Kanalda bildirim bekliyorsa yenisi eklenmez.
func newProxyWake() (<-chan struct{}, func()) {
	wake := make(chan struct{}, 1)
	return wake, func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

func run() error {
	var (
		socketPath  = flag.String("socket", defaultSocket, "unix socket served to clients")
		execSocket  = flag.String("exec-socket", defaultExecSocket, "executor socket")
		caddySocket = flag.String("caddy-socket", defaultCaddySocket, "typed reverse proxy broker socket")
		dbPath      = flag.String("db", defaultDB, "SQLite database path")
		clientGroup = flag.String("client-group", defaultClientGroup, "group that may access api.sock")
		vaultPub    = flag.String("vault-recipient", defaultVaultRecipient, "vault public key file (K-123)")
		showVersion = flag.Bool("version", false, "print the version and exit")
		debug       = flag.Bool("debug", false, "verbose logging (also enabled by KADRAN_DEBUG=1)")

		backupEvery = flag.Duration("backup-interval", defaultBackupInterval,
			"scheduled backup interval (0 = off)")
		restoreFrom = flag.String("restore", "",
			"restore the given backup and exit (the daemon must be STOPPED)")
		totpReset = flag.Bool("totp-reset", false,
			"disable TOTP and invalidate every session, then exit (root's way back in, K-155)")

		listApps = flag.Bool("list-apps", false,
			"print the names of the apps in the database, one per line, and exit")

		diskEvery = flag.Duration("disk-check-interval", defaultDiskInterval,
			"disk usage check interval (0 = off)")
	)
	flag.Parse()

	if *showVersion {
		fmt.Printf("kadrand %s (%s) protocol %d\n", version.Version, version.Commit, version.Protocol)
		return nil
	}

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: logutil.Level(*debug, os.Getenv),
	})))

	// ── Ürünün merkezî iddiası ───────────────────────────────────────
	// kadrand root çalışıyorsa executor ayrımı dekoratiftir: ele geçirilen
	// daemon zaten her şeyi yapabilir. Bu yüzden root ile başlamayı
	// reddediyoruz. Executor'daki kontrolün tam aynası (o root OLMALI).
	if os.Geteuid() == 0 {
		return errors.New(
			"kadrand must not run as root — the executor split would be pointless. " +
				"check that the systemd unit file has User=kadran")
	}

	// ── Geri yükleme: veritabanı AÇILMADAN önce ─────────────────────
	//
	// store.Open göçleri uygular ve dosyayı yaratır. Geri yükleme tam da
	// o dosyayı değiştireceği için önce koşmak ZORUNDA; sonra koşsaydı
	// açtığımız tutamağın altından dosyayı çekerdik.
	//
	// Root kontrolünden SONRA: geri yükleme root çalışırsa dosyanın
	// sahibi root olur ve kadrand bir daha yazamaz — sessiz ve
	// açıklanması zor bir arıza.
	if *restoreFrom != "" {
		return runRestore(*dbPath, *socketPath, *restoreFrom)
	}
	// Root kontrolünden SONRA, aynı sebeple: veritabanı kadran'ın.
	if *totpReset {
		return runTOTPReset(context.Background(), *dbPath, os.Stdout)
	}

	if *listApps {
		ids, err := store.AppIDs(context.Background(), *dbPath)
		for _, id := range ids {
			fmt.Println(id)
		}
		return err
	}

	clientGID, err := lookupGID(*clientGroup)
	if err != nil {
		return err
	}

	db, err := store.Open(context.Background(), *dbPath)
	if err != nil {
		return fmt.Errorf("could not open the database: %w", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			slog.Error("database could not be closed", "error", err)
		}
	}()

	// Kasa zorunlu (K-123): açılamazsa daemon da açılmıyor. Eski sürümden
	// gelen düz değerler burada, API dinlemeye başlamadan mühürleniyor.
	sealer, err := vault.LoadSealer(*vaultPub)
	if err != nil {
		return err
	}
	sealed, err := db.EnableVault(context.Background(), sealer)
	if err != nil {
		return fmt.Errorf("could not open the vault: %w — restore the lost key from its backup to "+
			"/var/lib/kadran-exec/vault.key and run the installer again", err)
	}
	slog.Info("vault enabled", "recipient", sealer.Recipient(), "sealed_values", sealed)

	exec, err := execclient.Dial(*execSocket)
	if err != nil {
		return err
	}
	defer func() {
		if err := exec.Close(); err != nil {
			slog.Error("executor connection could not be closed", "error", err)
		}
	}()

	// kadran-git bağlantısı tembeldir: hizmet yoksa kadrand yine başlar ve
	// GitHub çağrıları "not running" döner.
	git, err := gitclient.Dial(defaultGitAdminSocket)
	if err != nil {
		return err
	}
	defer func() { _ = git.Close() }()

	// Executor'a ulaşılamaması başlangıçta ÖLÜMCÜL DEĞİLDİR.
	//
	// Reddedip çıkmak systemd ile bir yeniden başlatma döngüsü yaratır ve
	// operatör hiçbir teşhis aracına erişemez. Uyarıp devam etmek, durum
	// ekranının "executor erişilemiyor" demesini sağlar — sorunu gizlemek
	// değil, görünür kılmak.
	probeExecutor(exec)

	// ── Ters vekil ───────────────────────────────────────────────────
	//
	// Yapılandırma SQLite'tan ÜRETİLİYOR ve bütün olarak yükleniyor;
	// Caddy'de kısmi güncelleme yok. Admin bloğu her yüklemede gitmek
	// zorunda: onsuz bir yükleme Caddy'yi varsayılan TCP :2019'a döndürür
	// ve kadrand unix soketinden bir daha ULAŞAMAZ.
	proxy := proxydrv.New(*caddySocket)
	reconciler, err := deploy.New(db, exec, proxy, proxydrv.Admin{
		// `fd/3`: soketi systemd yaratıyor, Caddy onu devralıyor.
		// Gerekçe deploy/systemd/kadran-caddy-admin.socket dosyasında.
		Listen: "fd/3",
		// Boş bırakılırsa Caddy HER isteği 403 "host not allowed" ile
		// reddeder (gerçek sunucuda ölçüldü).
		Origins: []string{"localhost"},
	})
	if err != nil {
		return err
	}

	// Yoklama süresi kapı aralığından KISA: aksi hâlde her tur uzar ve
	// toplam süre sınırı içine sığan ölçüm sayısı düşerdi.
	rollout, err := deploy.NewRollout(exec, db, reconciler,
		deploy.NewHTTPProber(deploy.DefaultProbeTimeout),
		deploy.DefaultGate, deploy.DefaultDrain)
	if err != nil {
		return err
	}

	// ── K-055'in yükümlülüğü ─────────────────────────────────────────
	//
	// Ters vekil `--resume` KULLANMIYOR: her başlayışında rotasız bir
	// yapılandırmaya dönüyor (ölçüldü — reboot sonrası :80/:443 hiç
	// dinlenmiyor). Gerçeğin kaynağı SQLite olduğu için doğru davranış bu,
	// ama kadrand açılışta uzlaştırmak ZORUNDA: aksi hâlde bir reboot
	// bütün siteleri sessizce yayından kaldırırdı.
	//
	// Başarısızlık ÖLÜMCÜL DEĞİL: executor yoklamasındaki gerekçenin
	// aynısı — reddedip çıkmak systemd ile bir yeniden başlatma döngüsü
	// yaratır ve operatör hiçbir teşhis aracına erişemez.
	proxyProblem := reconcileAtStartup(reconciler)

	// Uzlaştırıcı hem rollout'a hem API'ye veriliyor: `app update` alan
	// adı değiştiğinde trafiği DAĞITIM BEKLEMEDEN taşıyabilmeli.
	// ── Alarm ────────────────────────────────────────────────────────
	//
	// Hedef şimdilik journal. Teslimat (Telegram/webhook) AYRI bir karar:
	// kadrand'nin systemd birimi `IPAddressDeny=any` taşıyor ve dışarı
	// çıkamıyor — ölçüldü, kısıtlı ortamda curl DNS bile çözemedi.
	// Tespit o kararı beklemek zorunda değil.
	alarms := alarm.New(db, alarm.LogSink{})

	dbOptions := dbsetup.Options{
		Store: db, Executor: exec, Sealer: sealer, SourceCommit: sourceCommit,
		Memory: hostmetrics.Default().Memory,
	}
	databases, err := dbsetup.New(dbOptions)
	if err != nil {
		return err
	}
	redis, err := dbsetup.NewRedis(dbOptions)
	if err != nil {
		return err
	}

	coordinator := deploy.NewCoordinator()
	appBackups := &appbackup.Manager{Store: db, Exec: exec, Sealer: sealer, SourceCommit: sourceCommit,
		Coordinator: coordinator, Rollout: rollout, Postgres: databases, Redis: redis, Alarms: alarms}
	parts := deploy.Parts{Exec: exec, Store: db}
	sleeper := sleep.New(db, proxy, reconciler, deploy.Power{Rollout: rollout, Parts: parts}, coordinator)
	// Alarm yöneticisi API'ye de veriliyor: TOTP kilidi ve kurtarma kodu
	// kullanımı alarm üretir (K-155).
	service, err := api.NewServer(api.ServerOptions{
		AppBackups: appBackups,
		AppJobs:    apprun.Runner{Exec: exec, Sealer: sealer, SourceCommit: sourceCommit, Images: new(sync.Map)},
		Store:      db, Executor: exec, Rollout: rollout, Reconciler: reconciler,
		Coordinator: coordinator, Wake: sleeper.Wake, Alarms: alarms, Git: git, Databases: databases, Redis: redis,
		Traffic: proxy, NotifyStatusPath: notifyStatusPath, SecurityStatusPath: securityStatusPath, ClosedPortsPath: closedPortsPath,
	})
	if err != nil {
		return err
	}

	// İki aşamalı çağıran doğrulaması:
	//
	//  1. SO_PEERCRED — api.sock'a yalnızca kadran-client grubundaki
	//     süreçler bağlanabilir. O grubun tek üyesi, zorlanmış komuta
	//     bağlanmış istemci SSH kullanıcısıdır.
	//  2. Kimlik önsözü — kadran-connect, sshd'nin ortam değişkenlerinden
	//     türettiği SSH kimliğini bağlantı başında yazar.
	//
	// UYARI: SO_PEERCRED yalnızca BİRİNCİL grubu bildirir, bu yüzden
	// bootstrap istemci kullanıcısını `useradd -g kadran-client` ile
	// oluşturmalıdır — `-G` ile değil.
	creds, err := api.TransportCredentials(uint32(clientGID)) //nolint:gosec // gid daima 32 bite sığar
	if err != nil {
		return fmt.Errorf("could not set up caller verification: %w", err)
	}

	if err := sockets.EnsureParentDir(*socketPath); err != nil {
		return err
	}
	listener, err := sockets.Listen(sockets.ListenOptions{
		Path: *socketPath,
		Mode: 0o660,
		GID:  clientGID,
	})
	if err != nil {
		return err
	}

	// Önleyiciler (günlük + yetki, tekli VE akış) kurucunun içinde:
	// testler aynı kurucuyu kullanıyor (K-131).
	server := api.NewGRPCServer(service, creds)

	recordStartup(db)

	// ── Sağlık gözetmeni ────────────────────────────────────────────
	//
	// Kapanış bağlamı BURADA kuruluyor ve hem gözetmene hem gRPC
	// sunucusuna veriliyor: tek bir iptal kaynağı, tanımlı bir kapanış.
	//
	// Uzlaştırmadan SONRA başlıyor: çalışan uygulamaların rotaları önce
	// yazılsın, açılış iyileştirmesi onları beklemesin. Gözetmenin ilk
	// turu eşik beklemeden koşuyor (StartupCycle): konteynerlerin
	// yeniden başlatma politikası "no", reboot sonrası onları başka
	// kaldıran yok (K-169).
	shutdown, stopSignals := signal.NotifyContext(
		context.Background(), syscall.SIGINT, syscall.SIGTERM)
	service.CancelPostDeployOn(shutdown)

	// Her döngü BAŞLAMADAN kaydediliyor: damga kayıt anında taze başlıyor
	// ve watchdog ilk turundan itibaren hepsini görüyor (K-115).
	beats := liveness.NewRegistry(time.Now)
	auto := service.AutoDeployLoop()
	if err := auto.Recover(shutdown); err != nil {
		stopSignals()
		return fmt.Errorf("could not recover interrupted auto-deploys: %w", err)
	}
	autoBeat := registerLoop(beats, "auto-deploy", autodeploy.Interval)
	previewBeat := registerLoop(beats, "previews", autodeploy.Interval)
	previewDone := make(chan struct{})
	go func() {
		defer close(previewDone)
		service.PreviewLoop(auto).Run(shutdown, previewBeat.Mark)
	}()
	autoDone := make(chan struct{})
	go func() {
		defer close(autoDone)
		auto.Run(shutdown, autoBeat.Mark)
	}()
	// Git ve veritabanı bağlantıları kapanmadan önce derlemeyi bitir.
	defer func() {
		stopSignals()
		<-autoDone
		<-previewDone
	}()

	// Tampon erken bildirimi saklar. İzleyici recordProxyAlarm'dan
	// sonra başladığı için bildirimi alarm açılmadan tüketemez.
	proxyWake, onHealed := newProxyWake()
	supOpts := health.DefaultOptions
	supOpts.OnHealed = onHealed
	supOpts.Parts = parts
	supOpts.Coordinator = coordinator
	supOpts.Progress = registerLoop(beats, "supervisor", supOpts.Interval).Mark
	supervisor, err := health.New(
		rollout, databases, redis, db, db, alarms, health.SystemClock(), supOpts)
	if err != nil {
		return err
	}
	go sleeper.Run(shutdown, registerLoop(beats, "sleep", sleep.Interval).Mark)
	go func() { _ = supervisor.Run(shutdown) }()

	// Ters vekil açılışta uzlaştırılamadıysa TRAFİK AKMIYOR demektir.
	// Bu, koddaki en yüksek ciddiyetli koşul ve şimdiye kadar tek izi
	// bir slog.Error satırıydı.
	recordProxyAlarm(shutdown, alarms, proxyProblem)

	// K-055'in ikinci yarısı: ters vekil yeniden başlayınca rotasız açılıyor.
	// İzleyici kaybolan rotaları geri yüklüyor (bkz. proxywatch.go, K-112).
	watcher := &proxyWatcher{
		rp:             reconciler,
		am:             alarms,
		wake:           proxyWake,
		startupPending: proxyProblem != "",
	}
	go watchProxy(shutdown, watcher, proxyWatchInterval,
		registerLoop(beats, "proxy-watch", proxyWatchInterval))

	go watchDisk(shutdown, exec, alarms, *diskEvery, registerLoop(beats, "disk", *diskEvery))
	go history.New(db, proxy, alarms, hostmetrics.Default().Read).
		Run(shutdown, registerLoop(beats, "history", history.Interval).Mark)

	// Zamanlı yedekleme. Gözetmenle aynı kapanış bağlamını paylaşıyor:
	// tek iptal kaynağı, tanımlı kapanış.
	go runBackupScheduler(shutdown, db, alarms, *backupEvery,
		registerLoop(beats, "backup", *backupEvery))

	databases.CancelJobsOn(shutdown)
	redis.CancelJobsOn(shutdown)
	// Durdurulan uygulama yeniden başlamadan yürütücü bağlantısını kapatma.
	backupDone := make(chan struct{})
	go func() {
		defer close(backupDone)
		appBackups.Nightly(shutdown)
	}()
	defer func() {
		stopSignals()
		<-backupDone
	}()
	go dbsetup.RunNightly(shutdown,
		registerLoop(beats, "database-backup", dbsetup.NightlyPoll).Mark,
		dbsetup.NewNightly(databases, alarms), dbsetup.NewNightly(redis, alarms))

	startWatchdog(shutdown, beats, db.DB())

	slog.Info("daemon ready",
		"version", version.Version,
		"socket", *socketPath,
		"client_group", *clientGroup,
		"database", *dbPath,
	)

	// ⚠ READY, "trafik akıyor" DEMEK DEĞİL — ve systemd'ye bunu
	// söylemek zorundayız.
	//
	// Ters vekil yapılandırması kadrand tarafından kuruluyor ve Caddy
	// yeniden başladığında rotasız açılıyor. Açılış uzlaştırması
	// başarısız olursa: systemd `active (running)` gösterir, `kadran
	// status` sağlıklı der, BÜTÜN SİTELER KAPALIDIR ve tek iz bir
	// slog.Error satırıdır.
	//
	// READY yine de gönderiliyor — göndermemek systemd'de yeniden
	// başlatma döngüsü yaratır ve operatör hiçbir teşhis aracına
	// erişemez. Bunun yerine STATUS metni gerçeği taşıyor: artık
	// `systemctl status kadrand` sorunu ilk satırda gösteriyor.
	if proxyProblem != "" {
		_ = sdnotify.Status("BROKEN: " + proxyProblem)
	} else {
		_ = sdnotify.Status("ready — reverse proxy reconciled")
	}
	if err := sdnotify.Ready(); err != nil && !errors.Is(err, sdnotify.ErrNoSocket) {
		slog.Warn("could not notify systemd", "error", err)
	}

	return grpcserve.RunContext(shutdown, server, listener)
}

// probeExecutor, executor'a ulaşılıp ulaşılamadığını günlüğe yazar.
func probeExecutor(exec *execclient.Client) {
	ctx, cancel := context.WithTimeout(context.Background(), execclient.DefaultTimeout)
	defer cancel()

	ping, err := exec.Ping(ctx)
	if err != nil {
		slog.Warn("executor unreachable — privileged operations will not work", "error", err)
		return
	}
	slog.Info("executor connected", "version", ping.Version, "protocol", ping.ProtocolVersion)
}

// recordStartup, daemon başlangıcını denetim zincirine yazar.
//
// Bu, zincire yazılan ilk gerçek olaydır ve iki işe yarar: yeniden
// başlatmalar denetim izinde görünür (beklenmedik bir yeniden başlatma
// araştırılması gereken bir olaydır), ve zincirin gerçekten çalıştığı
// kurulumdan hemen sonra doğrulanabilir olur.
func recordStartup(db *store.Store) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	rec := audit.Record{
		Actor:      audit.SystemActor("daemon"),
		Action:     "daemon.start",
		Target:     "kadrand",
		ParamsJSON: fmt.Sprintf(`{"version":%q,"protocol":%d}`, version.Version, version.Protocol),
		Outcome:    audit.OutcomeSuccess,
		Source:     audit.SourceDaemon,
	}

	// Denetim kaydı yazılamıyorsa bu ciddi bir sorundur ama daemon'ı
	// durdurmaz: kaydı olmayan bir servis, hiç olmayan bir servisten
	// iyidir ve sorun günlükte görünür.
	if _, err := db.AppendAudit(ctx, rec); err != nil {
		slog.Error("startup audit record could not be written", "error", err)
	}
}

func lookupGID(name string) (int, error) {
	g, err := user.LookupGroup(name)
	if err != nil {
		return 0, fmt.Errorf(
			"group %q not found — has `kadran bootstrap` been run?: %w", name, err)
	}
	id, err := strconv.Atoi(g.Gid)
	if err != nil {
		return 0, fmt.Errorf("could not parse the gid of group %q: %w", name, err)
	}
	return id, nil
}

// startupReconcileTimeout, açılıştaki uzlaştırmanın süre sınırı.
//
// Sınırsız bırakmak, cevap vermeyen bir admin soketinde kadrand'nin hiç
// dinlemeye başlamamasına yol açardı: teşhis aracının kendisi kaybolurdu.
const startupReconcileTimeout = 30 * time.Second

// reconcileAtStartup, ters vekili SQLite'taki duruma getirir.
//
// Sonucu YUTMUYOR: rotalanamayan uygulamalar adlarıyla günlüğe yazılıyor.
// Sessiz bir başarı, bütün sitelerin düştüğü bir kurulumla aynı
// görünürdü.
// startupReconcileTries, açılış uzlaştırmasının deneme sayısıdır.
//
// Tek deneme yetmiyordu: en olası başarısızlık sebebi Caddy'nin henüz
// admin soketini açmamış olması ve bu SANİYELER içinde kendiliğinden
// geçiyor. Tek denemede vazgeçmek, geçici bir yarışı kalıcı bir
// kesintiye çeviriyordu.
const startupReconcileTries = 3

// reconcileAtStartup, ters vekili SQLite'taki duruma getirir ve
// başarısızlığı ÇAĞIRANA BİLDİRİR.
//
// Eskiden hiçbir şey döndürmüyordu; sonuç yalnızca günlüğe yazılıyor ve
// hemen ardından koşulsuz READY gönderiliyordu. Yani systemd'ye "hazırım"
// denirken bütün siteler kapalı olabiliyordu.
// startupReconciler, açılış uzlaştırmasının ihtiyaç duyduğu TEK metot.
//
// Somut *deploy.Reconciler yerine arayüz alınıyor ki BAŞARISIZLIK YOLU
// birim testinden geçebilsin. Öncesinde imza somuttu ve o yolu sınamanın
// tek yolu canlıda Caddy'yi durdurmaktı — yani bütün siteleri
// düşürmekti. Sınanamayan bir hata yolu, olmayan bir hata yolu gibi
// davranır.
type startupReconciler interface {
	Reconcile(ctx context.Context) (deploy.Result, error)
}

func reconcileAtStartup(rc startupReconciler) string {
	var last string
	for attempt := 1; attempt <= startupReconcileTries; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), startupReconcileTimeout)
		res, err := rc.Reconcile(ctx)
		cancel()

		if err == nil {
			// Atlanan yönlendirme adı açılışı kirletmez (domain rotaları
			// yerinde) ama sessiz de kalmaz.
			deploy.WarnSkippedRedirects(res.SkippedRedirects)
			if len(res.Skipped) > 0 {
				slog.Warn("some apps could not be routed", "detail", res.Error())
				return skippedAtStartup + res.Error()
			}
			slog.Info("reverse proxy reconciled", "routed", res.Routed)
			return ""
		}

		last = err.Error()
		slog.Warn("reverse proxy could not be reconciled, will retry",
			"attempt", attempt, "error", err)
		if attempt < startupReconcileTries {
			time.Sleep(time.Duration(attempt) * time.Second)
		}
	}

	slog.Error("reverse proxy could not be reconciled at startup — NO TRAFFIC IS FLOWING",
		"attempt", startupReconcileTries, "error", last)
	return "reverse proxy could not be reconciled: " + last
}
