package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"sort"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/catalog/address"
	"github.com/erkanrzgc/kadran/internal/imageapp"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// appUpdateFlags, `app update`'in kabul ettiği seçeneklerin değerleridir.
type appUpdateFlags struct {
	sleep    *uint32
	limit    *uint32
	domain   string
	branch   string
	health   string
	replicas uint
	image    string
	user     string

	// env BİRLEŞTİRİLİR, envRemove siler. Yukarıdaki dört alandan farklı
	// olarak bunların "açıkça boş verildi" hâli yok: proto3 harita
	// alanlarının presence'ı olmadığı için semantik zaten birleştirme
	// (bkz. api.proto UpdateAppRequest.env).
	env       map[string]string
	envRemove []string

	// Hacimler de birlestirilir, ADA gore. Gerekce env ile ayni:
	// proto3'te repeated alanlarin presence'i yok.
	volumes      []*kadranv1.AppVolume
	volumeRemove []string

	// www/noWWW: ikisi birden verilemez; redirectAdd/redirectRemove ADA göre birleştirilir.
	www            bool
	noWWW          bool
	redirectAdd    []string
	redirectRemove []string
}

// runAppUpdate, var olan bir uygulamanın alanlarını değiştirir.
func (c *cli) runAppUpdate(ctx context.Context, args []string) int {
	fs, o := c.appUpdateFlagSet()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran app update [options] <name> [target] — " +
			"options go BEFORE the name")
	}

	// ⚠ VERİLEN seçenekler, DEĞERLERİ değil.
	//
	// Go'nun flag paketi "verilmedi" ile "sıfır değeriyle verildi"yi aynı
	// şeye indirger: `-domain=""` ile `-domain` hiç yazılmamış olması
	// ikisi de boş dize üretir. O ayrımı kaybetmek, alan adına dokunmak
	// istemeyen her komutun onu SESSİZCE silmesi demekti.
	//
	// fs.Visit YALNIZCA gerçekten ayarlanmış seçenekleri gezer. Bu,
	// şemadaki `optional` kararının komut satırı tarafındaki karşılığı:
	// ayrım baştan sona korunuyor.
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	// Bayrak yardımcıları kendi depolarını tutuyor; struct'a burada
	// aktarılıyorlar ki buildUpdateRequest bir FlagSet'e bağlı kalmasın
	// ve testten doğrudan çağrılabilsin.
	// Bayraklar Parse ile o.v'ye yazıldı; değeri şimdi kopyala.
	v := o.v
	env, err := c.resolveEnv(*o.env)
	if err != nil {
		return c.usageError("%v", err)
	}
	v.env = env
	v.envRemove = *o.envRemove
	v.volumes = *o.volumes
	v.volumeRemove = *o.volumeRemove
	v.www = *o.www
	v.noWWW = *o.noWWW
	v.redirectAdd = *o.redirectAdd
	v.redirectRemove = *o.redirectRemove

	if set["www"] && set["no-www"] {
		return c.usageError("-www and -no-www cannot be used together")
	}

	if *o.protect && *o.noProtect {
		return c.usageError("-protect and -no-protect cannot be used together")
	}
	if *o.protect && *o.asJSON {
		return c.usageError("-protect prints a password once and cannot be used with -json")
	}

	if *o.protect && set["domain"] && v.domain == "" {
		return c.usageError(gateNeedsDomain)
	}

	req := buildUpdateRequest(fs.Arg(0), v, set)
	if set["daily-backup"] {
		req.DailyBackup = o.daily
	}
	if set["pre-deploy"] {
		req.PreDeploy = o.pre
	}
	if set["post-deploy"] {
		req.PostDeploy = o.post
	}
	req.StartSeconds, req.StopFirst = o.start.seconds, o.start.stop
	password := ""
	switch {
	case *o.protect:
		password, req.Gate = newGate()
	case *o.noProtect:
		req.Gate = proto.String("")
	}
	if set["image"] {
		req.Image = &v.image
	}
	if set["user"] {
		req.ImageUser = &v.user
	}
	if err := c.previewRequest(req, o.previews, set); err != nil {
		return c.usageError("%v", err)
	}
	if err := o.build.check(); err != nil {
		return c.usageError("%v", err)
	}
	if isEmptyUpdate(req) && !o.build.given() && !o.pages.given() {
		return c.usageError("nothing to change — " +
			"use -daily-backup, -pre-deploy, -post-deploy, -sleep-after, -rate-limit, -start-seconds, -stop-first, -no-stop-first, -domain, -branch, -image, -user, -health-path, -replicas, -env, " +
			"-env-rm, -auto-build, -no-auto-build, -build-type, -start, -volume, -volume-rm, -www, -no-www, -redirect, -redirect-rm, " +
			"-previews, -preview-domain, -preview-env, -preview-env-rm, -maintenance, -maintenance-title, -maintenance-text, " +
			"-error-title, -error-text, -protect or -no-protect")
	}

	ctx, cancel := context.WithTimeout(ctx, *o.timeout)
	defer cancel()

	if err := c.checkPreviewDomain(ctx, req, fs.Arg(1), *o.skipDNS); err != nil {
		return c.failUpdate(err)
	}
	finish := noFinish
	// Yalnızca yeni bir alan adı verildiğinde; `-domain=""` vekilden
	// çıkarır, denetlenecek ad yok (K-128).
	if req.Domain != nil {
		domain, err := c.readyDomain(ctx, req.GetDomain(), req.GetAppId(), fs.Arg(1))
		if err != nil {
			return c.fail(err)
		}
		req.Domain = &domain
		if finish, err = c.checkDomain(ctx, req.GetDomain(), fs.Arg(1), *o.skipDNS); err != nil {
			return c.fail(err)
		}
	}

	conn, _, err := c.connect(ctx, fs.Arg(1))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	if req.DailyBackup != nil {
		current, err := conn.RPC().GetApp(ctx, &kadranv1.GetAppRequest{AppId: req.AppId})
		if err != nil {
			return c.failUpdate(backupError(err))
		}
		if spec := current.GetApp().GetSpec(); spec == nil || spec.DailyBackup == nil {
			return c.failUpdate(errBackupUnsupported)
		}
	}
	if *o.protect {
		current, err := conn.RPC().GetApp(ctx, &kadranv1.GetAppRequest{AppId: req.GetAppId()})
		if err != nil {
			return c.fail(err)
		}
		spec := current.GetApp().GetSpec()
		if !serverKnowsGate(spec) {
			return c.failUpdate(errors.New(gateUnsupported))
		}
		if req.Domain == nil && spec.GetDomain() == "" {
			return c.failUpdate(errors.New(gateNeedsDomain))
		}
	}

	if req.Build, err = o.build.update(ctx, conn.RPC(), req.GetAppId()); err != nil {
		return c.failUpdate(err)
	}
	if req.Pages, err = o.pages.update(ctx, conn.RPC(), req.GetAppId()); err != nil {
		return c.failUpdate(err)
	}
	if err := c.completePreviews(ctx, conn.RPC(), req, fs.Arg(1)); err != nil {
		return c.failUpdate(err)
	}
	if err := imageapp.PrepareUpdate(ctx, c.images(), conn.RPC(), req); err != nil {
		return c.failUpdate(err)
	}

	if err := finish(); err != nil {
		return c.fail(err)
	}

	moved, err := address.Move(ctx, conn.RPC(), req)
	if err != nil {
		return c.failUpdate(err)
	}

	resp, err := conn.RPC().UpdateApp(ctx, req)
	if err != nil {
		if oldServerRejected(req, err) {
			if req.Gate != nil {
				return c.failUpdate(errors.New(gateUnsupported))
			}
			return c.failUpdate(errors.New(redirectsUnsupported))
		}
		return c.failUpdate(err)
	}

	s := resp.GetApp().GetSpec()
	if req.Gate != nil && (!serverKnowsGate(s) || s.GetGate() != req.GetGate()) {
		return c.failUpdate(errors.New(gateUnsupported))
	}
	// Eski sunucu başka bir ayarı atmış olsa da parola kaydedildi.
	if password != "" {
		c.printGate(s.GetAppId(), s.GetDomain(), password)
		fmt.Fprintln(c.stdout, "  If a CDN such as Cloudflare caches this site, clear its cache: old copies open without the password.")
	}
	if err := sleepApplied(req, s); err != nil {
		return c.failUpdate(err)
	}
	if err := limitApplied(req, s); err != nil {
		return c.failUpdate(err)
	}
	if req.GetSleepAfterMinutes() > 0 {
		fmt.Fprintln(c.stderr, "Warning: avoid sleep for apps with scheduled jobs or clients on the internal network.")
	}
	if (req.Previews.GetBranches() != "" || len(req.PreviewEnv)+len(req.UnsetPreviewEnv) > 0) && s.GetPreviews() == nil {
		return c.failUpdate(errors.New("the server did not confirm previews; upgrade the server and check any other changes"))
	}
	if err := imageapp.Applied(req, s); err != nil {
		return c.failUpdate(err)
	}
	if err := buildApplied(req.Build, s); err != nil {
		return c.failUpdate(err)
	}
	if err := pagesApplied(req.Pages, s); err != nil {
		return c.failUpdate(err)
	}
	if s.GetPreDeploy() != wanted(req.PreDeploy, s.GetPreDeploy()) || s.GetPostDeploy() != wanted(req.PostDeploy, s.GetPostDeploy()) {
		return c.failUpdate(errors.New("the server does not support deploy commands and they were NOT saved — upgrade the server"))
	}
	touchesNames := req.Domain != nil || req.Www != nil || len(req.GetRedirectAdd()) > 0
	known := c.afterRedirectReply(ctx, s, req.GetWww() || len(req.GetRedirectAdd()) > 0,
		touchesNames, fs.Arg(1), *o.skipDNS)

	if *o.asJSON {
		resp = proto.CloneOf(resp)
		redactApp(resp.GetApp().GetSpec())
		body, err := protoToJSON(resp)
		if err != nil {
			return c.fail(err)
		}
		return c.writeJSON(json.RawMessage(body))
	}

	fmt.Fprintf(c.stdout, "App updated: %s\n", s.GetAppId())
	if req.DailyBackup != nil {
		fmt.Fprintf(c.stdout, "Daily backup: %t\n", s.GetDailyBackup())
	}
	c.printDeployCommands(s, req.PreDeploy != nil, req.PostDeploy != nil)
	if (req.GetPreDeploy() != "" || req.GetPostDeploy() != "") && len(s.GetVolumes()) > 0 {
		fmt.Fprintln(c.stdout, "  note: deploy commands cannot see the app's disks — an app with SQLite must migrate when it starts")
	}
	if n := req.GetSleepAfterMinutes(); n > 0 {
		fmt.Fprintf(c.stdout, "  Sleep   : after %dm of inactivity\n", n)
	}
	if req.RequestLimit != nil {
		fmt.Fprintf(c.stdout, "  Limit   : %s\n", limitLine(s.GetRequestLimit()))
	}
	if req.Domain != nil {
		fmt.Fprintf(c.stdout, "  Domain  : %s\n", orNone(s.GetDomain()))
	}
	if req.Previews != nil || len(req.PreviewEnv)+len(req.UnsetPreviewEnv) > 0 {
		c.printPreviewSettings(s)
		if req.Previews != nil && req.Previews.Branches == "" {
			fmt.Fprintln(c.stdout, "  Previews: off")
		}
	}
	if known {
		fmt.Fprint(c.stdout, redirectsLine(s))
	}
	if req.Image != nil || req.ImageUser != nil {
		fmt.Fprintf(c.stdout, "  Source  : %s (used by the next deploy)\n", sourceLine(s))
	}
	if req.Build != nil {
		fmt.Fprintf(c.stdout, "  Build   : %s (used by the next deploy)\n", buildLine(s.GetBuild()))
	}
	if req.GitBranch != nil {
		fmt.Fprintf(c.stdout, "  Branch  : %s (used by the next deploy)\n", s.GetGitBranch())
	}
	if req.HealthPath != nil {
		fmt.Fprintf(c.stdout, "  Health  : %s (takes effect on the next deploy)\n", orNone(s.GetHealthPath()))
	}
	if req.Replicas != nil {
		// ⚠ Replika değişikliği İKİ AŞAMALI ve mesaj bunu ayırmak
		// zorunda. Rota HEMEN daralıyor/genişliyor (sunucu tarafında
		// uzlaştırma koşuyor); konteynerlerin fiilen kurulması ya da
		// durdurulması bir sonraki dağıtımda/iyileştirmede oluyor.
		//
		// Tek cümleyle "sonraki dağıtımda etkili" demek, ölçek
		// küçültmede trafiğin ZATEN daraldığını gizlerdi.
		fmt.Fprintf(c.stdout,
			"  Replicas: %d (traffic now, containers on the next deploy)\n",
			s.GetReplicas())
	}

	if len(req.GetEnv()) > 0 || len(req.GetEnvRemove()) > 0 {
		// ⚠ DEĞERLER BASILMIYOR, yalnızca adlar.
		//
		// Terminal çıktısı ekran görüntüsüne, kayıt dosyasına ve hata
		// bildirimine gider. Kullanıcı kendi kutusundaki değeri `docker
		// inspect` ile zaten okuyabilir; onu istemediği bir yere taşıyan
		// taraf biz olmayalım.
		for _, k := range sortedKeys(req.GetEnv()) {
			fmt.Fprintf(c.stdout, "  Env     : %s set\n", k)
		}
		for _, k := range req.GetEnvRemove() {
			fmt.Fprintf(c.stdout, "  Env     : %s DELETED\n", k)
		}
	}

	for _, vol := range req.GetVolumes() {
		mode := "read-write"
		if vol.GetReadOnly() {
			mode = "read-only"
		}
		fmt.Fprintf(c.stdout, "  Disk    : %s -> %s (%s)\n",
			vol.GetName(), vol.GetMountPath(), mode)
	}
	for _, name := range req.GetVolumeRemove() {
		// ⚠ "AYRILDI" deniyor, "silindi" DEGIL. Diskteki veri duruyor ve
		// kullanicinin bunu bilmesi sart: "silindi" okuyan biri veriyi
		// kaybettigini sanar ve yedekten donmeye kalkar.
		fmt.Fprintf(c.stdout, "  Disk    : %s DETACHED (the data stays on disk)\n", name)
	}

	// Ters vekilin durumu SUSULAMAZ. Alan adı değişip trafiğin
	// taşınmaması mümkün ve o durumda "güncellendi" tek başına yanıltıcı.
	if d := resp.GetProxyDetail(); d != "" {
		fmt.Fprintf(c.stdout, "\n%s\n", d)
	}

	if d := resp.GetRedirectDetail(); d != "" {
		fmt.Fprintf(c.stdout, "\n%s\n", d)
	}

	if d := resp.GetGateDetail(); d != "" {
		fmt.Fprintf(c.stdout, "\n%s\n", d)
	}
	if d := resp.GetPagesDetail(); d != "" {
		fmt.Fprintf(c.stdout, "\n%s\n", d)
	}
	// Env uyarısı da SUSULAMAZ ve ayrı basılıyor: env değişikliği
	// çalışan konteynerlere ULAŞMAZ. Bunu yutmak, kullanıcının
	// DATABASE_URL'in devreye girdiğini sanması demek — ve uygulama
	// çalışmayınca hatayı veritabanı tarafında araması.
	if d := resp.GetEnvDetail(); d != "" {
		fmt.Fprintf(c.stdout, "\n%s\n", d)
	}
	if moved {
		fmt.Fprintf(c.stdout, "\nThe variables that hold the app's own address were set to the new one. Finish the move with: %s\n", strings.TrimSpace("kadran deploy "+s.GetAppId()+" "+fs.Arg(1)))
	}
	// Hacim uyarisi da SUSULAMAZ ve AYRI: env ile hacim ayni anda
	// degismis olabilir ve ikisi farkli sey soylemek zorunda.
	if d := resp.GetVolumeDetail(); d != "" {
		fmt.Fprintf(c.stdout, "\n%s\n", d)
	}
	return ExitOK
}

// appUpdateOpts, `app update` komutunun bayrak değerleri: v doğrudan bağlananlar, öbürleri yardımcıların işaretçileri.
type appUpdateOpts struct {
	pre, post      *string
	daily          *bool
	previews       previewFlags
	start          *startFlags
	build          *buildFlags
	pages          *pageFlags
	v              appUpdateFlags
	env            *[]string
	envRemove      *[]string
	volumes        *[]*kadranv1.AppVolume
	volumeRemove   *[]string
	www            *bool
	noWWW          *bool
	redirectAdd    *[]string
	redirectRemove *[]string
	protect        *bool
	noProtect      *bool
	skipDNS        *bool
	asJSON         *bool
	timeout        *time.Duration
}

// appUpdateFlagSet, `app update` için bayrak kümesini kurar; çalıştırma ve Inspect aynı kurucuyu kullanır.
func (c *cli) appUpdateFlagSet() (*flag.FlagSet, *appUpdateOpts) {
	fs := c.newFlagSet("app update")
	o := &appUpdateOpts{start: bindStart(fs), build: bindBuild(fs), pages: bindPages(fs)}
	fs.BoolVar(&o.build.off, "no-auto-build", false, "build with the repository's own Dockerfile again")
	o.pre = fs.String("pre-deploy", "", "command to run with the new image before it takes over, e.g. 'npm run migrate'; an empty value removes it")
	o.post = fs.String("post-deploy", "", "command to run once the new release is live; an empty value removes it")
	o.daily = fs.Bool("daily-backup", false, "stop the app for a daily backup between 03:00 and 05:00 UTC (-daily-backup=false to disable)")
	c.bindPreviews(fs, &o.previews)
	v := &o.v
	fs.Func("sleep-after", "sleep after inactivity (5m to 168h, 0 disables sleep and wakes the app)", func(raw string) error {
		n, err := sleepMinutes(raw)
		if err == nil {
			v.sleep = &n
		}
		return err
	})
	fs.Func("rate-limit", "most requests one visitor may send in a minute (30 to 100000, 0 removes the limit)", func(raw string) error {
		n, err := rateLimit(raw)
		if err == nil {
			v.limit = &n
		}
		return err
	})
	fs.StringVar(&v.domain, "domain", "",
		"domain to serve the app on; an empty value (-domain=\"\") REMOVES the app from the proxy")
	fs.StringVar(&v.branch, "branch", "", "default branch")
	fs.StringVar(&v.image, "image", "", "for apps that run a ready-made image: the new image (used by the next deploy)")
	fs.StringVar(&v.user, "user", "", "for apps that run a ready-made image: the user number to run as; an empty value uses the image's own user")
	fs.StringVar(&v.health, "health-path", "",
		"health check path; an empty value DISABLES the check")
	fs.UintVar(&v.replicas, "replicas", 0, "number of replicas")
	env := envFlag(fs, " Variables not named are LEFT ALONE.")
	envRemove := c.stringSliceFlag(fs, "env-rm",
		"name of an environment variable to delete (repeatable)")
	volumes := c.volumeFlag(fs, "volume",
		"persistent volume NAME:/mount/point[:ro]; volumes not named are LEFT ALONE")
	volumeRemove := c.stringSliceFlag(fs, "volume-rm",
		"name of a volume to detach (does NOT DELETE the data, only removes the mount)")
	www := fs.Bool("www", false, "also serve and redirect the www partner of the domain")
	noWWW := fs.Bool("no-www", false, "stop serving the www partner of the domain")
	redirectAdd := c.stringSliceFlag(fs, "redirect", "extra name that redirects (308) to the domain (repeatable)")
	redirectRemove := c.stringSliceFlag(fs, "redirect-rm", "extra redirect name to remove (repeatable)")
	o.protect = fs.Bool("protect", false, "ask visitors for a NEW password that Kadran generates")
	o.noProtect = fs.Bool("no-protect", false, "remove the Kadran password: anyone who knows the address can open the app")
	skipDNS := fs.Bool(skipDNSCheckFlag, false, "continue even if the domain's DNS does not point at the server (e.g. Cloudflare proxy)")
	asJSON := fs.Bool("json", false, "machine-readable JSON output")
	timeout := fs.Duration("timeout", defaultTimeout, "overall time limit")
	o.env = env
	o.envRemove = envRemove
	o.volumes = volumes
	o.volumeRemove = volumeRemove
	o.www = www
	o.noWWW = noWWW
	o.redirectAdd = redirectAdd
	o.redirectRemove = redirectRemove
	o.skipDNS = skipDNS
	o.asJSON = asJSON
	o.timeout = timeout
	return fs, o
}

// sortedKeys, haritanın anahtarlarını SABİT sırayla verir.
//
// Go'da harita gezinme sırası kasten rastgele. Sırasız basmak, aynı
// komutun her çalıştırmada farklı çıktı vermesi demekti — ve bu, çıktıyı
// karşılaştıran her betiği (ve her testi) kırılgan yapardı.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// failUpdate, sunucu hatasını kullanıcıya basar.
//
// ── Neden "uygulama güncellenemedi" ÖN EKİ YOK? ─────────────────────
//
// Diğer komutlar hatalarını böyle sarmalıyor ve burada da öyle yazılmıştı.
// Ama bu RPC'nin bir hata yolunda mesaj tam tersini söylüyor: alan adı
// yazıldıktan SONRA ters vekil güncellenemezse sunucu değişikliğin
// KAYDEDİLDİĞİNİ bildiriyor. Ön ekle birlikte terminalde şu çıkıyordu:
//
//	kadran: uygulama güncellenemedi: alan adı ... KAYDEDİLDİ, ama ...
//
// Operatör ilk üç kelimeyi okuyup tam ters sonuca varır — üstelik
// sunucudaki mesajın var olma sebebi tam olarak bunu engellemekti.
//
// Ön ek artık bir SONUÇ İDDİA ETMİYOR, yalnızca hangi komutun konuştuğunu
// söylüyor. Sunucunun mesajları zaten kendi kendini açıklıyor.
//
// ⚠ Bu kusur, sunucu tarafındaki test YEŞİLKEN vardı: test hatanın
// "KAYDEDİLDİ" içerdiğini doğruluyordu ama kullanıcının GÖRDÜĞÜ satırı
// hiç kurmuyordu. Aşağıdaki test o satırı kuruyor.
func (c *cli) failUpdate(err error) int {
	return c.fail(fmt.Errorf("app update: %w", err))
}

// buildUpdateRequest, YALNIZCA komut satırında verilmiş alanları isteğe
// koyar.
//
// Ayrı bir fonksiyon olması testin gereği değil, testin MÜMKÜN olmasının
// şartı: `set` haritasını doğrudan vermek, alan adının BOŞ VERİLMESİ ile
// HİÇ VERİLMEMESİ durumlarını bir FlagSet kurmadan yan yana sınamayı
// sağlıyor.
func buildUpdateRequest(appID string, v appUpdateFlags, set map[string]bool) *kadranv1.UpdateAppRequest {
	req := &kadranv1.UpdateAppRequest{AppId: appID, SleepAfterMinutes: v.sleep, RequestLimit: v.limit}
	if set["domain"] {
		req.Domain = &v.domain
	}
	if set["branch"] {
		req.GitBranch = &v.branch
	}
	if set["health-path"] {
		req.HealthPath = &v.health
	}
	if set["replicas"] {
		r := uint32(v.replicas) //nolint:gosec // sunucu 1-64 doğruluyor
		req.Replicas = &r
	}
	// ⚠ `set` kontrolü burada da ŞART, "harita boş değilse" yetmez.
	//
	// Boş bir harita göndermek zararsız görünür — sunucu birleştiriyor,
	// boş harita hiçbir şeyi değiştirmez. Ama sunucu "env belirtildi mi"
	// diye bakıp UYARI üretiyor: `-env` hiç yazmayan bir kullanıcı,
	// dokunmadığı bir şey için "yeniden dağıtın" uyarısı alırdı.
	if set["env"] {
		req.Env = v.env
	}
	if set["env-rm"] {
		req.EnvRemove = v.envRemove
	}
	if set["volume"] {
		req.Volumes = v.volumes
	}
	if set["volume-rm"] {
		req.VolumeRemove = v.volumeRemove
	}
	if set["www"] {
		req.Www = proto.Bool(v.www)
	}
	if set["no-www"] {
		req.Www = proto.Bool(!v.noWWW)
	}
	if set["redirect"] {
		req.RedirectAdd = v.redirectAdd
	}
	if set["redirect-rm"] {
		req.RedirectRemove = v.redirectRemove
	}
	return req
}

func isEmptyUpdate(req *kadranv1.UpdateAppRequest) bool {
	return req.Domain == nil && req.GitBranch == nil &&
		req.HealthPath == nil && req.Replicas == nil &&
		len(req.GetEnv()) == 0 && len(req.GetEnvRemove()) == 0 &&
		len(req.GetVolumes()) == 0 && len(req.GetVolumeRemove()) == 0 &&
		req.Www == nil && len(req.GetRedirectAdd()) == 0 && len(req.GetRedirectRemove()) == 0 &&
		req.DailyBackup == nil && req.Gate == nil && req.StartSeconds == nil && req.StopFirst == nil &&
		req.Image == nil && req.ImageUser == nil &&
		req.PreDeploy == nil && req.PostDeploy == nil && req.SleepAfterMinutes == nil && req.RequestLimit == nil && req.Build == nil &&
		req.Previews == nil && len(req.PreviewEnv)+len(req.UnsetPreviewEnv) == 0
}

// orNone, boş değeri görünür kılar.
//
// Boş bir satır ("Alan adı: ") kullanıcıya değerin ne olduğunu değil,
// çıktının bozuk olduğunu düşündürür.
func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}
