package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/erkanrzgc/kadran/internal/githost"
	"github.com/erkanrzgc/kadran/internal/imageapp"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"google.golang.org/protobuf/proto"
)

// runApp, `app` alt komutlarını dağıtır.
func (c *cli) runApp(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return c.usageError("`app` needs a subcommand: create, install, update, auto-deploy, list, show, files, backup, backups, restore, upgrade or delete")
	}

	switch args[0] {
	case "create":
		return c.runAppCreate(ctx, args[1:])
	case "install":
		return c.runAppInstall(ctx, args[1:])
	case "backup", "backups", "restore", "upgrade":
		return c.runAppDisks(ctx, args[0], args[1:])
	case "files":
		return c.runAppFiles(ctx, args[1:])
	case "auto-deploy":
		return c.runAutoDeploy(ctx, args[1:])
	case "update":
		return c.runAppUpdate(ctx, args[1:])
	case "list":
		return c.runAppList(ctx, args[1:])
	case "show":
		return c.runAppShow(ctx, args[1:])
	case "delete":
		return c.runAppDelete(ctx, args[1:])
	default:
		return c.usageError(
			"unknown app subcommand %q — create, install, update, auto-deploy, list, show, files, backup, backups, restore, upgrade or delete", args[0])
	}
}

// runAppCreate, yeni bir uygulama tanımı kaydeder.
func (c *cli) runAppCreate(ctx context.Context, args []string) int {
	fs, o := c.appCreateFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		// Seçeneklerin addan ÖNCE gelmesi Go'nun flag paketinin kuralı:
		// ilk konumsal argümanda ayrıştırma durur. Kullanım metni bunu
		// açıkça söylüyor, çünkü tersini deneyen biri "-repo zorunlu"
		// hatası alır ve sebebini göremez.
		return c.argCountError("usage: kadran app create -repo host/owner/repo | -image name:tag " +
			"[options] <name> [target] — options go BEFORE the name")
	}

	env, err := c.resolveEnv(*o.env)
	if err != nil {
		return c.usageError("%v", err)
	}
	if err := checkImageFlags(fs, *o.image); err != nil {
		return c.usageError("%v", err)
	}
	build, err := o.build.create(*o.dockerfile)
	if err != nil {
		return c.usageError("%v", err)
	}
	var host, owner, name, branch string
	if *o.image == "" {
		if host, owner, name, err = splitRepo(*o.repo); err != nil {
			return c.usageError("%v", err)
		}
		branch = *o.branch
	}
	mem, err := parseSize(*o.memory)
	if err != nil {
		return c.usageError("%v", err)
	}

	spec := &kadranv1.AppSpec{
		AppId:          fs.Arg(0),
		StartSeconds:   o.start.seconds,
		StopFirst:      o.start.stop,
		GitHost:        host,
		GitOwner:       owner,
		GitRepo:        name,
		GitBranch:      branch,
		DockerfilePath: *o.dockerfile,
		BuildArgs:      *o.buildArgs,
		Build:          build,
		Env:            env,
		Volumes:        *o.volumes,
		ContainerPort:  uint32(*o.port),     //nolint:gosec // sunucu 1-65535 doğruluyor
		Replicas:       uint32(*o.replicas), //nolint:gosec // sunucu 1-64 doğruluyor
		HealthPath:     *o.health,
		Domain:         *o.domain,
		Redirects:      *o.redirects,
		Limits: &kadranv1.ResourceLimits{
			MemoryBytes: mem,
			CpuMillis:   uint32(*o.cpu),   //nolint:gosec // sunucu doğruluyor
			BlkioWeight: uint32(*o.blkio), //nolint:gosec // sunucu 10-1000 doğruluyor
		},
	}
	if *o.parts != "" {
		spec.Parts, err = readParts(*o.parts)
		if err != nil {
			return c.usageError("%v", err)
		}
	}
	if *o.domain != "" {
		spec.Www = proto.Bool(!*o.noWWW)
	}
	password := ""
	if *o.protect {
		if *o.asJSON {
			return c.usageError("-protect prints a password once and cannot be used with -json")
		}
		if *o.domain == "" {
			return c.usageError("-protect needs -domain: without a domain nobody can open the app from outside")
		}
		password, spec.Gate = newGate()
	}

	ctx, cancel := context.WithTimeout(ctx, *o.timeout)
	defer cancel()

	if spec.Domain, err = c.readyDomain(ctx, spec.Domain, fs.Arg(0), fs.Arg(1)); err != nil {
		return c.fail(err)
	}
	*o.domain = spec.Domain
	// Bağlanmadan ÖNCE: yanlış DNS'le kaydedilen alan adı sertifika
	// alamıyordu ve bunu söyleyen bir şey yoktu (K-128).
	finish, err := c.checkDomain(ctx, *o.domain, fs.Arg(1), *o.skipDNS)
	if err != nil {
		return c.fail(err)
	}

	conn, _, err := c.connect(ctx, fs.Arg(1))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	if *o.image != "" {
		spec.Image, spec.ImageUser = *o.image, *o.user
		portGiven := false
		fs.Visit(func(f *flag.Flag) { portGiven = portGiven || f.Name == "port" })
		if !portGiven {
			spec.ContainerPort = 0
		}
		img, err := imageapp.Complete(ctx, c.images(), conn.RPC(), spec)
		if err != nil {
			return c.fail(err)
		}
		c.warnUnkept(img, spec.GetVolumes())
	}
	if err := finish(); err != nil {
		return c.fail(err)
	}

	var resp *kadranv1.CreateAppResponse
	if *o.image != "" {
		resp, err = imageapp.Create(ctx, conn.RPC(), spec)
	} else {
		resp, err = conn.RPC().CreateApp(ctx, &kadranv1.CreateAppRequest{Spec: spec})
	}
	if err != nil {
		return c.fail(fmt.Errorf("could not create the app: %w", err))
	}

	s := resp.GetApp().GetSpec()
	if password != "" {
		if s.GetGate() != spec.GetGate() {
			return c.fail(errors.New(gateUnsupported))
		}
		c.printGate(s.GetAppId(), s.GetDomain(), password)
	}
	if err := checkParts(spec, s); err != nil {
		return c.fail(err)
	}
	if err := buildApplied(build, s); err != nil {
		return c.fail(err)
	}
	known := c.afterRedirectReply(ctx, s, spec.GetWww() || len(spec.GetRedirects()) > 0,
		true, fs.Arg(1), *o.skipDNS)

	if *o.asJSON {
		resp = proto.CloneOf(resp)
		redactApp(resp.GetApp().GetSpec())
		body, err := protoToJSON(resp)
		if err != nil {
			return c.fail(err)
		}
		return c.writeJSON(json.RawMessage(body))
	}

	fmt.Fprintf(c.stdout, "App created: %s\n", s.GetAppId())
	fmt.Fprintf(c.stdout, "  Source  : %s\n", sourceLine(s))
	if build != nil {
		fmt.Fprintf(c.stdout, "  Build   : %s\n", buildLine(s.GetBuild()))
	}
	fmt.Fprintf(c.stdout, "  Port    : %d · replicas: %d\n", s.GetContainerPort(), s.GetReplicas())
	if known {
		fmt.Fprint(c.stdout, redirectsLine(s))
	}
	fmt.Fprintf(c.stdout, "\nTo deploy: kadran deploy %s\n", s.GetAppId())
	return ExitOK
}

// appCreateOpts, `app create` komutunun bayrak değerleri.
type appCreateOpts struct {
	parts      *string
	start      *startFlags
	build      *buildFlags
	repo       *string
	image      *string
	user       *string
	branch     *string
	dockerfile *string
	domain     *string
	skipDNS    *bool
	noWWW      *bool
	protect    *bool
	redirects  *[]string
	port       *uint
	replicas   *uint
	health     *string
	memory     *string
	cpu        *uint
	blkio      *uint
	buildArgs  *map[string]string
	env        *[]string
	volumes    *[]*kadranv1.AppVolume
	asJSON     *bool
	timeout    *time.Duration
}

// appCreateFlags, `app create` için bayrak kümesini kurar; çalıştırma ve Inspect aynı kurucuyu kullanır.
func (c *cli) appCreateFlags() (*flag.FlagSet, *appCreateOpts) {
	fs := c.newFlagSet("app create")
	repo := fs.String("repo", "", "source repository: host/owner/name (e.g. github.com/user/blog)")
	image := fs.String("image", "", "run a ready-made public Docker image instead of a repository (e.g. ghcr.io/user/app:1.2)")
	user := fs.String("user", "", "with -image: the user number to run as, e.g. 1000 (needed for images that start as root)")
	branch := fs.String("branch", "main", "default branch")
	dockerfile := fs.String("dockerfile", "", "Dockerfile path relative to the repository root")
	domain := fs.String("domain", "", "domain to serve the app on, or \"auto\" for a free test address; if empty the app is reachable only from the internal network")
	skipDNS := fs.Bool(skipDNSCheckFlag, false, "continue even if the domain's DNS does not point at the server (e.g. Cloudflare proxy)")
	noWWW := fs.Bool("no-www", false, "do not also serve and redirect the www partner of the domain")
	protect := fs.Bool("protect", false, "ask visitors for a password that Kadran generates")
	redirects := c.stringSliceFlag(fs, "redirect", "extra name that redirects (308) to the domain (repeatable)")
	port := fs.Uint("port", 8080, "port the app listens on inside the container; with -image the image's own port is used if it names one")
	replicas := fs.Uint("replicas", 1, "number of replicas")
	health := fs.String("health-path", "/", "health check path")
	memory := fs.String("memory", "512Mi", "memory limit (e.g. 512Mi, 2Gi)")
	cpu := fs.Uint("cpu-millis", 1000, "CPU limit in millicores (1000 = 1 core)")
	blkio := fs.Uint("blkio-weight", 500, "block I/O weight (10-1000)")
	buildArgs := c.stringMapFlag(fs, "build-arg", "build argument KEY=VALUE (repeatable)")
	env := envFlag(fs, "")
	volumes := c.volumeFlag(fs, "volume",
		"persistent volume NAME:/mount/point[:ro] (repeatable)")
	asJSON := fs.Bool("json", false, "machine-readable JSON output")
	timeout := fs.Duration("timeout", defaultTimeout, "overall time limit")
	return fs, &appCreateOpts{
		parts: fs.String("parts", "", "path to an AppParts JSON file with an items array"),
		start: bindStart(fs), build: bindBuild(fs), repo: repo, image: image, user: user, branch: branch, dockerfile: dockerfile,
		domain: domain, skipDNS: skipDNS, noWWW: noWWW, protect: protect, redirects: redirects,
		port: port, replicas: replicas, health: health, memory: memory, cpu: cpu, blkio: blkio,
		buildArgs: buildArgs, env: env, volumes: volumes, asJSON: asJSON, timeout: timeout,
	}
}

func (c *cli) runAppList(ctx context.Context, args []string) int {
	fs, o := c.appListFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 1 {
		return c.argCountError("`app list` takes at most one target, got %d", fs.NArg())
	}

	ctx, cancel := context.WithTimeout(ctx, *o.timeout)
	defer cancel()

	conn, _, err := c.connect(ctx, fs.Arg(0))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	resp, err := conn.RPC().ListApps(ctx, &kadranv1.ListAppsRequest{})
	if err != nil {
		return c.fail(fmt.Errorf("could not get apps: %w", err))
	}

	if *o.asJSON {
		resp = proto.CloneOf(resp)
		for _, app := range resp.GetApps() {
			redactApp(app.GetSpec())
		}
		body, err := protoToJSON(resp)
		if err != nil {
			return c.fail(err)
		}
		return c.writeJSON(json.RawMessage(body))
	}

	if len(resp.GetApps()) == 0 {
		fmt.Fprintln(c.stdout, "No apps defined. Start with `kadran app create`.")
		return ExitOK
	}

	tw := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tSOURCE\tBRANCH\tPORT\tREPLICAS\tRELEASES")
	for _, a := range resp.GetApps() {
		s := a.GetSpec()
		source, branch := sourceOf(s)
		replicas := fmt.Sprint(s.GetReplicas())
		if a.GetAsleepSinceUnix() != 0 {
			replicas = "Sleeping"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%d\n",
			listAppName(s), source, branch, s.GetContainerPort(), replicas, a.GetReleaseCount())
	}
	_ = tw.Flush()
	return ExitOK
}

// appListOpts, `app list` komutunun bayrak değerleri.
type appListOpts struct {
	asJSON  *bool
	timeout *time.Duration
}

// appListFlags, `app list` için bayrak kümesini kurar; çalıştırma ve Inspect aynı kurucuyu kullanır.
func (c *cli) appListFlags() (*flag.FlagSet, *appListOpts) {
	fs := c.newFlagSet("app list")
	asJSON := fs.Bool("json", false, "machine-readable JSON output")
	timeout := fs.Duration("timeout", defaultTimeout, "overall time limit")
	return fs, &appListOpts{asJSON: asJSON, timeout: timeout}
}

func (c *cli) runAppShow(ctx context.Context, args []string) int {
	fs, o := c.appShowFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran app show [options] <name> [target]")
	}

	ctx, cancel := context.WithTimeout(ctx, *o.timeout)
	defer cancel()

	conn, _, err := c.connect(ctx, fs.Arg(1))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	resp, err := conn.RPC().GetApp(ctx, &kadranv1.GetAppRequest{
		AppId:        fs.Arg(0),
		ReleaseLimit: uint32(*o.limit), //nolint:gosec // sunucu üst sınırı uyguluyor
	})
	if err != nil {
		return c.fail(fmt.Errorf("could not get the app: %w", err))
	}

	if *o.asJSON {
		resp = proto.CloneOf(resp)
		redactApp(resp.GetApp().GetSpec())
		body, err := protoToJSON(resp)
		if err != nil {
			return c.fail(err)
		}
		return c.writeJSON(json.RawMessage(body))
	}

	c.printApp(resp)
	if spec := resp.GetApp().GetSpec(); spec.GetPreviews() != nil {
		if err := c.printPreviewReleases(ctx, conn.RPC(), spec.GetAppId()); err != nil {
			return c.fail(err)
		}
	}
	return ExitOK
}

// appShowOpts, `app show` komutunun bayrak değerleri.
type appShowOpts struct {
	limit   *uint
	asJSON  *bool
	timeout *time.Duration
}

// appShowFlags, `app show` için bayrak kümesini kurar; çalıştırma ve Inspect aynı kurucuyu kullanır.
func (c *cli) appShowFlags() (*flag.FlagSet, *appShowOpts) {
	fs := c.newFlagSet("app show")
	limit := fs.Uint("releases", 10, "number of releases to show")
	asJSON := fs.Bool("json", false, "machine-readable JSON output")
	timeout := fs.Duration("timeout", defaultTimeout, "overall time limit")
	return fs, &appShowOpts{limit: limit, asJSON: asJSON, timeout: timeout}
}

func (c *cli) printApp(resp *kadranv1.GetAppResponse) {
	s := resp.GetApp().GetSpec()
	fmt.Fprintf(c.stdout, "%s\n", s.GetAppId())
	fmt.Fprintf(c.stdout, "  Source   : %s\n", sourceLine(s))
	if s.GetBuild().GetAuto() {
		fmt.Fprintf(c.stdout, "  Build    : %s\n", buildLine(s.GetBuild()))
	}
	c.printPreviewSettings(s)
	if s.GetImage() == "" && s.GetPreviewOf() == "" {
		fmt.Fprintf(c.stdout, "  Auto-deploy: %s\n", autoDeployText(resp.GetApp().GetAutoDeploy()))
	}
	if d := s.GetDomain(); d != "" {
		fmt.Fprintf(c.stdout, "  Domain   : %s\n", d)
	}
	if serverKnowsRedirects(s) {
		fmt.Fprint(c.stdout, redirectsLine(s))
	}
	if s.GetDomain() != "" && serverKnowsGate(s) {
		fmt.Fprintf(c.stdout, "  Access   : %s\n", gateLine(s))
	}
	fmt.Fprintf(c.stdout, "  Port     : %d · replicas: %d · health: %s\n",
		s.GetContainerPort(), s.GetReplicas(), s.GetHealthPath())
	if s.DailyBackup != nil {
		fmt.Fprintf(c.stdout, "  Daily backup: %t\n", s.GetDailyBackup())
	}
	c.printDeployCommands(s, s.GetPreDeploy() != "", s.GetPostDeploy() != "")
	if resp.GetApp().GetAsleepSinceUnix() != 0 {
		fmt.Fprintln(c.stdout, "  State    : Sleeping")
	}
	if n := s.GetSleepAfterMinutes(); n != 0 {
		fmt.Fprintf(c.stdout, "  Sleep    : after %dm of inactivity\n", n)
	}
	if n := s.GetRequestLimit(); n != 0 {
		fmt.Fprintf(c.stdout, "  Limit    : %s\n", limitLine(n))
	}
	c.printPages(s.GetPages())
	if s.StartSeconds != nil && s.StopFirst != nil {
		seconds := s.GetStartSeconds()
		if seconds == 0 {
			seconds = 90
		}
		fmt.Fprintf(c.stdout, "  Startup  : %ds · stop-first: %t\n", seconds, s.GetStopFirst())
	}
	if l := s.GetLimits(); l != nil {
		fmt.Fprintf(c.stdout, "  Limits   : %s memory · %d millicpu · blkio %d\n",
			formatSize(l.GetMemoryBytes()), l.GetCpuMillis(), l.GetBlkioWeight())
	}
	// ⚠ Yalnızca ADLAR basılıyor, değerler DEĞİL.
	//
	// `app show` çıktısı ekran görüntüsüne, hata bildirimine ve destek
	// isteğine yapıştırılan şeydir. Kullanıcı kendi sunucusundaki değeri
	// `docker inspect` ile zaten okuyabiliyor; onu istemediği bir yere
	// taşıyan taraf bu araç olmasın.
	//
	// Adların basılması ise şart: "DATABASE_URL ayarlı mı" sorusunun
	// cevabı olmadan bu bölüm hiçbir işe yaramazdı.
	// Hacimler DEGERLERIYLE basiliyor: baglama noktasi sir degil ve
	// "hangi disk nereye bagli" sorusunun cevabi olmadan bu bolum ise
	// yaramaz. Host yolu yine de basilmiyor -- onu executor kuruyor ve
	// burada gostermek istekten geldigi izlenimini verirdi.
	c.printParts(resp)
	if vols := s.GetVolumes(); len(vols) > 0 {
		fmt.Fprintf(c.stdout, "  Disk     : %d volumes\n", len(vols))
		for _, v := range vols {
			mode := "read-write"
			if v.GetReadOnly() {
				mode = "read-only"
			}
			fmt.Fprintf(c.stdout, "             %s -> %s (%s)\n",
				v.GetName(), v.GetMountPath(), mode)
		}
	}
	if env := s.GetEnv(); len(env) > 0 {
		fmt.Fprintf(c.stdout, "  Env      : %s\n",
			strings.Join(sortedKeys(env), ", "))
		fmt.Fprintf(c.stdout,
			"             (%d variables · values hidden here; `docker inspect` shows them)\n",
			len(env))
	}

	// Hangi sürümün CANLI olduğu ayrı satırda: tablodaki durum derlemenin
	// durumu, trafiğin nereye gittiği değil (K-112). Geri almadan sonra
	// canlı sürüm kesilmiş listenin dışında kalabilir; o zaman bu satır
	// onu gösteren TEK yer.
	//
	// Alanın YOKLUĞU ayrı bir durum: eski bir sunucu bu bilgiyi hiç
	// göndermez (alan eklemek protokol sürümünü artırmıyor). Onu "boş"
	// okumak, trafik akarken "yönlendirilmiyor" demek olurdu.
	releases := resp.GetReleases()
	known := resp.ActiveReleaseId != nil
	active := resp.GetActiveReleaseId()
	switch {
	case !known:
		fmt.Fprintf(c.stdout, "  Live     : unknown — the server does not send this (old version; upgrade the server)\n")
	case active == "":
		fmt.Fprintf(c.stdout, "  Live     : none — no traffic is routed to this app\n")
	case !slices.ContainsFunc(releases, func(r *kadranv1.Release) bool { return r.GetReleaseId() == active }):
		fmt.Fprintf(c.stdout, "  Live     : %s (not in the list below — raise `--releases`)\n", active)
	default:
		fmt.Fprintf(c.stdout, "  Live     : %s\n", active)
	}

	if len(releases) == 0 {
		fmt.Fprintf(c.stdout, "\nNo releases yet. Build one with `kadran deploy %s`.\n", s.GetAppId())
		return
	}

	fmt.Fprintln(c.stdout, "\nReleases:")
	tw := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "  RELEASE\tCOMMIT\tBUILD\tTRAFFIC\tIMAGE\tSTARTED")
	for _, r := range releases {
		started := "-"
		if ts := r.GetStartedAt(); ts != nil {
			started = ts.AsTime().Local().Format("2006-01-02 15:04:05")
		}
		traffic := "-"
		switch {
		case !known:
			traffic = "?"
		case r.GetReleaseId() == active:
			traffic = "live"
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\t%s\n",
			r.GetReleaseId(), releaseSource(r),
			releaseStatusLabel(r.GetStatus()), traffic, shortImage(r.GetImageId()), started)
	}
	_ = tw.Flush()

	// Başarısız sürümlerin sebebi ayrı basılır: tabloya sığmaz ve asıl
	// aranan bilgi odur.
	for _, r := range releases {
		if r.GetStatus() == kadranv1.ReleaseStatus_RELEASE_STATUS_FAILED && r.GetDetail() != "" {
			fmt.Fprintf(c.stdout, "\n%s failed: %s\n", r.GetReleaseId(), r.GetDetail())
		} else if r.GetDetail() != "" {
			// Derlenen sürümde ayrıntı, dağıtım komutunun hatasıdır (K-201).
			fmt.Fprintf(c.stdout, "\n%s: %s\n", r.GetReleaseId(), r.GetDetail())
		}
	}
}

func releaseStatusLabel(s kadranv1.ReleaseStatus) string {
	switch s {
	case kadranv1.ReleaseStatus_RELEASE_STATUS_BUILDING:
		return "building"
	case kadranv1.ReleaseStatus_RELEASE_STATUS_BUILT:
		return "built"
	case kadranv1.ReleaseStatus_RELEASE_STATUS_FAILED:
		return "failed"
	default:
		return "unknown"
	}
}

func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// shortImage, "sha256:" önekini atıp ilk 12 haneyi gösterir.
func shortImage(id string) string {
	if id == "" {
		return "-"
	}
	return shortSHA(strings.TrimPrefix(id, "sha256:"))
}

// splitRepo, "host/sahip/ad" üçlüsünü ayırır.
//
// Şema KABUL EDİLMEZ. "https://github.com/user/repo" yazan biri aslında
// bir URL veriyor ve bu tasarımda hiçbir yerde URL ALINMIYOR: bağlam
// URL'ini executor kendisi kuruyor. Sessizce kırpmak, o sınırı bulanık
// gösterirdi.
func splitRepo(s string) (host, owner, name string, err error) {
	if s == "" {
		return "", "", "", fmt.Errorf("-repo is required (e.g. github.com/user/repo)")
	}
	if strings.Contains(s, "://") {
		return "", "", "", fmt.Errorf(
			"-repo is not a URL but a host/owner/name triple (%q) — "+
				"the executor builds the scheme and path", s)
	}
	parts := strings.Split(strings.TrimSuffix(s, ".git"), "/")
	if len(parts) > 3 && parts[0] == githost.GitLab {
		return "", "", "", fmt.Errorf("projects inside a GitLab subgroup are not supported (%q): "+
			"Kadran builds gitlab.com/owner/project", s)
	}
	if len(parts) != 3 {
		return "", "", "", fmt.Errorf(
			"-repo must look like host/owner/name (%q)", s)
	}
	return parts[0], parts[1], parts[2], nil
}
