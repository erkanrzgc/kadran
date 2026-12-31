package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/catalog"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// installCPUMillis ve installBlkioWeight, `app create` varsayılanlarıdır.
const (
	installCPUMillis   = 1000
	installBlkioWeight = 500
)

type appInstallOpts struct {
	name    *string
	domain  *string
	memory  *string
	env     *[]string
	skipDNS *bool
	timeout *time.Duration
}

func (c *cli) appInstallFlags() (*flag.FlagSet, *appInstallOpts) {
	fs := c.newFlagSet("app install")
	return fs, &appInstallOpts{
		name:    fs.String("name", "", "name of the new app (default: the catalog name)"),
		domain:  fs.String("domain", "", "domain to serve the app on (required); \"auto\" gives it a free test address"),
		memory:  fs.String("memory", "", "memory limit, e.g. 512Mi (default: what the app was tested with)"),
		env:     envFlag(fs, " Overrides a value of the recipe."),
		skipDNS: fs.Bool(skipDNSCheckFlag, false, "continue even if the domain's DNS does not point at the server (e.g. Cloudflare proxy)"),
		timeout: fs.Duration("timeout", 0, "overall time limit (0 = none; the first build can take long)"),
	}
}

// runAppInstall, katalogdaki bir uygulamayı kurar (K-192): kayıt, gereken
// servisler, ilk dağıtım. Yarıda kalırsa aynı komut kaldığı yerden sürer.
func (c *cli) runAppInstall(ctx context.Context, args []string) int {
	fs, o := c.appInstallFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran app install -domain app.example.com [options] <app> [target] — " +
			"options go BEFORE the app; see them with: kadran catalog")
	}
	recipe, ok := catalog.Find(fs.Arg(0))
	if !ok {
		return c.usageError("%q is not in the catalog — search it with: kadran catalog <word>", fs.Arg(0))
	}
	if *o.domain == "" {
		return c.usageError("-domain is required: the address %s will open at, e.g. -domain %s.example.com; without a domain use -domain auto", recipe.Name, recipe.ID)
	}
	if *o.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *o.timeout)
		defer cancel()
	}
	if *o.name == "" {
		*o.name = recipe.ID
	}
	var err error
	if *o.domain, err = c.readyDomain(ctx, *o.domain, *o.name, fs.Arg(1)); err != nil {
		return c.fail(err)
	}
	spec, err := c.recipeSpec(recipe, o)
	if err != nil {
		return c.usageError("%v", err)
	}
	finish, err := c.checkDomain(ctx, *o.domain, fs.Arg(1), *o.skipDNS)
	if err != nil {
		return c.fail(err)
	}
	conn, _, err := c.connect(ctx, fs.Arg(1))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()
	stored, err := c.checkInstall(ctx, conn.RPC(), recipe, spec, fs.Arg(1))
	if err != nil {
		return c.fail(err)
	}
	// Reddedilecek kurulum Cloudflare'e kayıt ekletmesin diye denetimlerden SONRA.
	if err := finish(); err != nil {
		return c.fail(err)
	}
	return c.install(ctx, conn.RPC(), recipe, spec, stored, fs.Arg(1))
}

// recipeSpec, tariften uygulama tanımını kurar.
func (c *cli) recipeSpec(recipe catalog.App, o *appInstallOpts) (*kadranv1.AppSpec, error) {
	memory := recipe.Memory << 20
	if *o.memory != "" {
		n, err := parseSize(*o.memory)
		if err != nil {
			return nil, fmt.Errorf("-memory: %w", err)
		}
		memory = n
	}
	overrides, err := c.resolveEnv(*o.env)
	if err != nil {
		return nil, err
	}
	settings := recipe.Settings(*o.domain, overrides)
	name := *o.name
	if name == "" {
		name = recipe.ID
	}
	spec := &kadranv1.AppSpec{
		AppId:   name,
		GitHost: catalog.GitHost, GitOwner: catalog.GitOwner, GitRepo: catalog.GitRepo, GitBranch: catalog.GitBranch,
		DockerfilePath: recipe.DockerfilePath(),
		Env:            settings.App,
		ContainerPort:  recipe.Port,
		Replicas:       1,
		HealthPath:     recipe.Health,
		Domain:         *o.domain,
		// Uygulama kendini tek adresle tanıtıyor; www eşi oturumu bölerdi.
		Www:          proto.Bool(false),
		StartSeconds: proto.Uint32(recipe.StartSeconds),
		StopFirst:    proto.Bool(recipe.StopFirst()),
		Limits: &kadranv1.ResourceLimits{
			MemoryBytes: memory, CpuMillis: installCPUMillis, BlkioWeight: installBlkioWeight,
		},
	}
	spec.Volumes = recipeVolumes(recipe.Volumes)
	if len(recipe.Parts) > 0 {
		spec.Parts = &kadranv1.AppParts{}
	}
	for i, p := range recipe.Parts {
		spec.Parts.Items = append(spec.Parts.Items, &kadranv1.AppPart{
			Name: p.Name, DockerfilePath: recipe.PartDockerfile(p), Port: p.Port,
			Env: settings.Parts[i], Volumes: recipeVolumes(p.Volumes),
			Limits: &kadranv1.ResourceLimits{MemoryBytes: p.Memory << 20, CpuMillis: installCPUMillis, BlkioWeight: installBlkioWeight},
		})
	}
	return spec, nil
}

func recipeVolumes(volumes []catalog.Volume) []*kadranv1.AppVolume {
	out := make([]*kadranv1.AppVolume, 0, len(volumes))
	for _, v := range volumes {
		out = append(out, &kadranv1.AppVolume{Name: v.Name, MountPath: v.Path})
	}
	return out
}

// checkInstall, kurulumun başlayabileceğini hiçbir şey değiştirmeden denetler.
// Yarım kalmış kurulum varsa onun kaydını döndürür.
func (c *cli) checkInstall(ctx context.Context, rpc kadranv1.KadranServiceClient, recipe catalog.App, spec *kadranv1.AppSpec, target string) (*kadranv1.AppSpec, error) {
	stored, err := c.unfinishedInstall(ctx, rpc, recipe, spec, target)
	if err != nil || stored != nil {
		return stored, err
	}
	return nil, c.checkFits(ctx, rpc, recipe, totalMemory(spec))
}

func (c *cli) install(ctx context.Context, rpc kadranv1.KadranServiceClient, recipe catalog.App, spec, stored *kadranv1.AppSpec, target string) int {
	spec = proto.CloneOf(spec)
	var signIn func()
	if stored != nil {
		fmt.Fprintf(c.stderr, "Continuing the unfinished install of %s. Any password was shown by the first run.\n", spec.GetAppId())
		if recipe.Protected() {
			if err := c.ensureGate(ctx, rpc, spec); err != nil {
				return c.fail(fmt.Errorf("%s needs a password in front of it and was NOT opened: %w", recipe.Name, err))
			}
		}
		if err := ensureStart(ctx, rpc, spec, stored); err != nil {
			return c.fail(err)
		}
		signIn = func() {
			c.printEarlierSignIn(recipe, spec, target)
			c.printSetup(recipe, spec, target)
		}
	} else {
		gatePassword := ""
		if recipe.Protected() {
			gatePassword, spec.Gate = newGate()
		}
		created, err := rpc.CreateApp(ctx, &kadranv1.CreateAppRequest{Spec: spec})
		if err != nil {
			return c.fail(fmt.Errorf("could not create the app: %w", err))
		}
		gated := serverKnowsGate(created.GetApp().GetSpec())
		if !gated {
			gatePassword = ""
		}
		// Hemen, denetimlerden ÖNCE yazılır: kurulum aşağıda ya da sonra yarıda
		// kalsa da kayıttaki parola okunmuş olur.
		c.printSignIn(recipe, spec, gatePassword, target)
		c.printSetup(recipe, spec, target)
		if err := checkParts(spec, created.GetApp().GetSpec()); err != nil {
			return c.fail(err)
		}
		if recipe.Protected() && !gated {
			return c.fail(fmt.Errorf("%s needs a password in front of it and was saved but NOT opened: %s", recipe.Name, gateUnsupported))
		}
		if !serverKnowsStart(created.GetApp().GetSpec()) {
			return c.fail(errors.New(startUnsupported))
		}
		signIn = func() {
			c.printSignIn(recipe, spec, gatePassword, target)
			c.printSetup(recipe, spec, target)
		}
	}
	for _, need := range recipe.Needs {
		if code := c.installService(ctx, rpc, need, spec.GetAppId()); code != ExitOK {
			return c.installStopped(recipe, code)
		}
	}
	fmt.Fprintf(c.stderr, "\nInstalling %s…\n", recipe.Name)
	stream, err := rpc.Deploy(ctx, &kadranv1.DeployRequest{AppId: spec.GetAppId(), CommitSha: recipe.Commit})
	if err != nil {
		return c.fail(fmt.Errorf("could not start the install: %w", err))
	}
	if code := c.consumeDeploy(stream); code != ExitOK {
		return c.installStopped(recipe, code)
	}
	fmt.Fprintf(c.stdout, "%s is installed: %s\n", recipe.Name, recipe.StartPage(spec.GetDomain()))
	fmt.Fprintln(c.stdout, "  The first visit may fail for a minute while the server gets the HTTPS certificate.")
	signIn()
	return ExitOK
}

func (c *cli) installStopped(recipe catalog.App, code int) int {
	fmt.Fprintf(c.stderr, "\n%s is not installed yet. Run the same command again to continue.\n", recipe.Name)
	return code
}

// unfinishedInstall, aynı tariften kaydedilmiş ama hiç yayına girmemiş bir
// uygulamanın tanımını döndürür; yoksa nil. Başka bir uygulamanın adı alınmaz.
func (c *cli) unfinishedInstall(ctx context.Context, rpc kadranv1.KadranServiceClient, recipe catalog.App, wanted *kadranv1.AppSpec, target string) (*kadranv1.AppSpec, error) {
	name := wanted.GetAppId()
	resp, err := rpc.GetApp(ctx, &kadranv1.GetAppRequest{AppId: name})
	if status.Code(err) == codes.NotFound {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not check for an app named %s: %w", name, err)
	}
	spec := resp.GetApp().GetSpec()
	from, ok := catalog.FromSource(spec.GetGitHost(), spec.GetGitOwner(), spec.GetGitRepo(), spec.GetGitBranch(), spec.GetDockerfilePath())
	if ok && from.ID == recipe.ID && resp.GetActiveReleaseId() == "" {
		if err := checkParts(wanted, spec); err != nil {
			return nil, err
		}
		if spec.GetDomain() != wanted.GetDomain() {
			return nil, fmt.Errorf("the unfinished install of %s uses the address %s — run the command again with -domain %s, or change it first: %s",
				name, spec.GetDomain(), spec.GetDomain(), strings.TrimSpace("kadran app update -domain "+wanted.GetDomain()+" "+name+" "+target))
		}
		return spec, nil
	}
	return nil, fmt.Errorf("there is already an app named %s — choose another name with -name", name)
}

// checkFits, sunucunun uygulamayı kaldıracağını kurmadan ÖNCE denetler.
// Okunamayan değer engel değildir: bilinmeyen, "yer yok" demek değil.
func (c *cli) checkFits(ctx context.Context, rpc kadranv1.KadranServiceClient, recipe catalog.App, memory uint64) error {
	info, err := rpc.GetSystemInfo(ctx, &kadranv1.GetSystemInfoRequest{})
	if err != nil {
		return fmt.Errorf("could not read the server: %w", err)
	}
	if arch := info.GetHost().GetArchitecture(); arch != "" && !recipe.Supports(arch) {
		return fmt.Errorf("%s has no image for this server's processor (%s, only %s)",
			recipe.Name, arch, strings.Join(recipe.Pin.Arch, ", "))
	}
	if free := info.GetHost().GetMemoryAvailableBytes(); free > 0 && memory > free {
		return fmt.Errorf("%s would get %s of memory but the server has only %s free — choose less with -memory",
			recipe.Name, formatMegabytes(memory), formatMegabytes(free))
	}
	usage, err := rpc.GetResourceUsage(ctx, &kadranv1.GetResourceUsageRequest{})
	const diskWarning = progName + ": warning: could not read the server's free disk space"
	if err != nil {
		fmt.Fprintln(c.stderr, fmt.Errorf("%s: %w", diskWarning, err))
		return nil
	}
	if usage.GetHost() == nil || usage.GetHost().DiskAvailableBytes == nil {
		fmt.Fprintln(c.stderr, diskWarning)
		return nil
	}
	if free, need := usage.GetHost().GetDiskAvailableBytes(), recipe.UnpackedMB()<<20; need > free {
		return fmt.Errorf("%s needs about %s of disk but the server has only %s free",
			recipe.Name, formatMegabytes(need), formatMegabytes(free))
	}
	return nil
}

func totalMemory(spec *kadranv1.AppSpec) uint64 {
	total := spec.GetLimits().GetMemoryBytes()
	for _, p := range spec.GetParts().GetItems() {
		total += p.GetLimits().GetMemoryBytes()
	}
	return total
}

func formatMegabytes(n uint64) string { return fmt.Sprintf("%d MB", n>>20) }

// installService, gereken servisi kurar; kuruluysa bir şey yapmaz.
func (c *cli) installService(ctx context.Context, rpc kadranv1.KadranServiceClient, need, app string) int {
	svc := postgresService
	if need == catalog.Redis {
		svc = redisService
	}
	_, db, err := svc.status(ctx, rpc, app)
	switch {
	case err == nil && db.GetStatus() == kadranv1.DatabaseStatus_DATABASE_STATUS_READY:
		return ExitOK
	case err != nil && status.Code(err) != codes.NotFound:
		return c.fail(svc.fail("status", err))
	}
	fmt.Fprintf(c.stderr, "\nSetting up %s…\n", svc.product)
	recv, err := svc.create(ctx, rpc, app, 0, 0)
	if err != nil {
		return c.fail(svc.fail("create", err))
	}
	last, err := followDB(c, recv)
	if err != nil {
		return c.fail(svc.fail("create", err))
	}
	if last == nil || last.GetCreated() == nil {
		return c.fail(svc.unproven())
	}
	return ExitOK
}

// printSignIn, ilk girişi anlatır. Üretilen parola sunucuda mühürlüdür,
// sonradan okunamaz.
func (c *cli) printSignIn(recipe catalog.App, spec *kadranv1.AppSpec, gatePassword, target string) {
	login, app := recipe.Login, spec.GetAppId()
	if user := recipe.LoginUser(spec.GetDomain()); user != "" {
		fmt.Fprintf(c.stdout, "  User     : %s\n", user)
	}
	switch login.Kind {
	case catalog.LoginSecret:
		password := spec.GetEnv()[login.Secret]
		c.reveal(fmt.Sprintf("  Password : %s\n  Save it now: Kadran cannot show it again.\n", password),
			signInRecord(recipe.Name, app, recipe.StartPage(spec.GetDomain()), recipe.LoginUser(spec.GetDomain()), password))
	case catalog.LoginDefault:
		fmt.Fprintf(c.stdout, "  Password : %s\n  Everyone knows this password: change it right after you sign in.\n", login.Password)
	case catalog.LoginLogs:
		fmt.Fprintf(c.stdout, "  %s writes its first password to its log: %s\n", recipe.Name, strings.TrimSpace("kadran logs "+app+" "+target))
	case catalog.LoginPublic:
		fmt.Fprintf(c.stdout, "  It has no login: anyone who knows the address can use it. To ask for a password: %s\n", strings.TrimSpace("kadran app update -protect "+app+" "+target))
	case catalog.LoginSignup:
		fmt.Fprintf(c.stdout, "  Create your account on its first page: %s\n", recipe.StartPage(spec.GetDomain()))
	}
	if gatePassword != "" {
		c.printGate(app, spec.GetDomain(), gatePassword)
	}
}

// printEarlierSignIn, sürdürülen kurulumda ilk koşuda yazılan parolaları
// hatırlatır: sunucu onları mühürlü tutar, bu koşu yeniden yazamaz.
func (c *cli) printEarlierSignIn(recipe catalog.App, spec *kadranv1.AppSpec, target string) {
	if recipe.Login.Kind == catalog.LoginSecret {
		if user := recipe.LoginUser(spec.GetDomain()); user != "" {
			fmt.Fprintf(c.stdout, "  User     : %s\n", user)
		}
		fmt.Fprintln(c.stdout, "  Sign in with the password this command showed when it first ran.")
	}
	if recipe.Protected() {
		fmt.Fprintf(c.stdout, "  Visitors need the Kadran password this command showed when it first ran. Lost it? Make a new one: %s\n", strings.TrimSpace("kadran app update -protect "+spec.GetAppId()+" "+target))
	}
}

// printSetup, ilk ayarı bitene kadar kapalı duran uygulamanın nasıl açılacağını söyler.
func (c *cli) printSetup(recipe catalog.App, spec *kadranv1.AppSpec, target string) {
	first := map[string]string{
		catalog.LoginSignup:  "create your account",
		catalog.LoginDefault: "change the default password",
	}[recipe.Login.Kind]
	if first == "" {
		return
	}
	command := strings.TrimSpace("kadran app update -no-protect " + spec.GetAppId() + " " + target)
	fmt.Fprintf(c.stdout, "  It stays behind the Kadran password so nobody gets there before you: %s, then open it to everyone with\n    %s\n", first, command)
}

type catalogOpts struct{ asJSON *bool }

func (c *cli) catalogFlags() (*flag.FlagSet, *catalogOpts) {
	fs := c.newFlagSet("catalog")
	return fs, &catalogOpts{asJSON: fs.Bool("json", false, "machine-readable JSON output")}
}

// runCatalog, hazır uygulamaları listeler; sunucuya bağlanmaz.
func (c *cli) runCatalog(_ context.Context, args []string) int {
	fs, o := c.catalogFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 1 {
		return c.argCountError("usage: kadran catalog [-json] [word]")
	}
	found := searchCatalog(fs.Arg(0))
	if *o.asJSON {
		return c.writeJSON(found)
	}
	if len(found) == 0 {
		return c.fail(errors.New("no app in the catalog matches " + fs.Arg(0)))
	}
	for _, app := range found {
		fmt.Fprintf(c.stdout, "%-22s %-14s %s\n", app.ID, app.Category, app.About)
	}
	fmt.Fprintf(c.stdout, "\n%d apps. To install one: kadran app install -domain app.example.com <app> [target]\n", len(found))
	return ExitOK
}

// catalogEntry, listenin bir satırıdır.
type catalogEntry struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Category  string   `json:"category"`
	About     string   `json:"about"`
	Site      string   `json:"site"`
	Version   string   `json:"version"`
	MemoryMB  uint64   `json:"memory_mb"`
	Download  uint64   `json:"download_mb"`
	Processor []string `json:"processors"`
	Needs     []string `json:"needs"`
}

func searchCatalog(word string) []catalogEntry {
	word = strings.ToLower(word)
	found := []catalogEntry{}
	for _, a := range catalog.All() {
		if !strings.Contains(strings.ToLower(strings.Join([]string{a.ID, a.Name, a.Category, a.About.EN}, "\n")), word) {
			continue
		}
		needs := a.Needs
		if needs == nil {
			needs = []string{}
		}
		found = append(found, catalogEntry{
			ID: a.ID, Name: a.Name, Category: a.Category, About: a.About.EN, Site: a.Site, Version: a.Pin.Version,
			MemoryMB: a.Memory, Download: a.Download, Processor: a.Pin.Arch, Needs: needs,
		})
	}
	return found
}
