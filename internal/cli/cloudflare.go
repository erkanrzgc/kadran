package cli

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/erkanrzgc/kadran/internal/cloudflare"
	"github.com/erkanrzgc/kadran/internal/domaincheck"
	"github.com/erkanrzgc/kadran/internal/localsecret"
)

// ── `kadran cloudflare`: eksik DNS kaydını Kadran ekler (K-198) ──────
//
// Anahtar yalnız bu bilgisayardadır; sunucuya hiç gitmez. Var olan kayda
// dokunulmaz: ya ad boştur ve kayıt eklenir, ya da kullanıcıya gösterilir.

const cloudflareUsage = "usage:\n" +
	"  kadran cloudflare connect\n" +
	"  kadran cloudflare status\n" +
	"  kadran cloudflare disconnect"

const (
	cloudflareTimeout = 30 * time.Second
	// Eklenen kaydın Cloudflare'in ad sunucularında görünmesi için beklenen
	// süre ve iki denetim arası.
	cloudflareWait     = 45 * time.Second
	cloudflareInterval = 3 * time.Second
)

func (c *cli) runCloudflare(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return c.usageError(cloudflareUsage)
	}
	run := map[string]func(context.Context) int{
		"connect": c.cloudflareConnect, "status": c.cloudflareStatus, "disconnect": c.cloudflareDisconnect,
	}[args[0]]
	if run == nil {
		return c.usageError("unknown cloudflare subcommand %q — connect, status or disconnect", args[0])
	}
	fs := c.newFlagSet("cloudflare " + args[0])
	if err := fs.Parse(args[1:]); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		return c.argCountError("`cloudflare %s` takes no arguments: the token stays on this computer, not on a server", args[0])
	}
	return run(ctx)
}

// localSecrets, anahtarların deposu; testler kendi dizinini veriyor.
func (c *cli) localSecrets() (localsecret.Store, error) {
	if c.secrets.Dir != "" {
		return c.secrets, nil
	}
	return localsecret.Default()
}

// cloudflareClient, saklı anahtarla istemci; bağlı değilse nil.
func (c *cli) cloudflareClient() (*cloudflare.Client, error) {
	store, err := c.localSecrets()
	if err != nil {
		return nil, err
	}
	return cloudflare.Saved(store, c.cloudflareAPI)
}

func (c *cli) cloudflareConnect(ctx context.Context) int {
	fmt.Fprintf(c.stdout, "Create a token at %s\n", cloudflare.KeysPage)
	fmt.Fprintf(c.stdout, "  Template: %q. Zone Resources: the domains Kadran may add records to.\n", cloudflare.Template)
	token, err := c.promptSecret("Cloudflare API token")
	if err != nil {
		return c.fail(err)
	}
	cf, err := cloudflare.New(token, c.cloudflareAPI)
	if err != nil {
		return c.fail(err)
	}
	ctx, cancel := context.WithTimeout(ctx, cloudflareTimeout)
	defer cancel()
	zones, err := cf.Zones(ctx)
	if err != nil {
		return c.fail(fmt.Errorf("%w; nothing was saved", err))
	}
	if len(zones) == 0 {
		return c.fail(errors.New("the token works but sees no domain; choose your domains under Zone Resources. Nothing was saved"))
	}
	store, err := c.localSecrets()
	if err == nil {
		err = store.Save(cloudflare.SecretName, []byte(token))
	}
	if err != nil {
		return c.fail(err)
	}
	fmt.Fprintln(c.stdout, "\nCloudflare is connected.")
	c.printZones(zones)
	fmt.Fprintln(c.stdout, "  When you give an app one of these names, Kadran now adds its DNS record if there is none.")
	fmt.Fprintln(c.stdout, "  It never changes or deletes a record that is already there.")
	where := "in a file only you can read"
	if localsecret.Protected {
		where = "encrypted for your Windows account"
	}
	fmt.Fprintf(c.stdout, "  The token stays on this computer, %s. No server gets it.\n", where)
	return ExitOK
}

func (c *cli) printZones(zones []cloudflare.Zone) {
	fmt.Fprintln(c.stdout, "  Domains:")
	for _, z := range zones {
		note := ""
		if z.Status != "active" {
			note = " (not active at Cloudflare yet)"
		}
		fmt.Fprintf(c.stdout, "    %s%s\n", domaincheck.CleanName(z.Name), note)
	}
}

func (c *cli) cloudflareStatus(ctx context.Context) int {
	cf, err := c.cloudflareClient()
	if err != nil {
		return c.fail(err)
	}
	if cf == nil {
		fmt.Fprintln(c.stdout, "Cloudflare is not connected. Connect it with: kadran cloudflare connect")
		return ExitOK
	}
	ctx, cancel := context.WithTimeout(ctx, cloudflareTimeout)
	defer cancel()
	zones, err := cf.Zones(ctx)
	if err != nil {
		return c.fail(err)
	}
	fmt.Fprintln(c.stdout, "Cloudflare is connected.")
	c.printZones(zones)
	return ExitOK
}

func (c *cli) cloudflareDisconnect(context.Context) int {
	store, err := c.localSecrets()
	if err == nil {
		err = store.Delete(cloudflare.SecretName)
	}
	if err != nil {
		return c.fail(err)
	}
	fmt.Fprintln(c.stdout, "The Cloudflare token was deleted from this computer. DNS records stay as they are.")
	fmt.Fprintf(c.stdout, "  The token itself still works until you delete it at %s\n", cloudflare.KeysPage)
	return ExitOK
}

// planAtCloudflare, önkontrolün durduğu ad Cloudflare'de boşsa kaydı ekleyecek
// işi döner; henüz eklemez, sunucu komutu geri çevirebilir. İş yeni raporu
// verir. Eklenemeyecekse nedeni yazılır, eski rapor kalır: kullanıcı elle ne
// yapacağını yine görür.
func (c *cli) planAtCloudflare(ctx context.Context, rep domaincheck.Report, server string) func() domaincheck.Report {
	if rep.Verdict != domaincheck.Stop || !rep.AtCloudflare() || len(rep.Fix.Add) == 0 {
		return nil
	}
	cf, err := c.cloudflareClient()
	if cf == nil && err == nil {
		fmt.Fprintln(c.stderr, progName+": tip: `kadran cloudflare connect` lets Kadran add missing records for you")
		return nil
	}
	var zone cloudflare.Zone
	if err == nil {
		zone, err = freeZone(ctx, cf, rep.Domain)
	}
	if err != nil {
		c.cloudflareRefused(err)
		return nil
	}
	return func() domaincheck.Report {
		if err := c.addRecords(ctx, cf, zone, rep); err != nil {
			c.cloudflareRefused(err)
			return rep
		}
		return c.waitForRecord(ctx, rep, server)
	}
}

// fixAtCloudflare, işi hemen yapar.
func (c *cli) fixAtCloudflare(ctx context.Context, rep domaincheck.Report, server string) domaincheck.Report {
	if add := c.planAtCloudflare(ctx, rep, server); add != nil {
		return add()
	}
	return rep
}

func (c *cli) cloudflareRefused(err error) {
	fmt.Fprintf(c.stderr, progName+": Kadran could not add the DNS record at Cloudflare: %v\n", err)
	if errors.Is(err, cloudflare.ErrToken) {
		fmt.Fprintf(c.stderr, "  The token needs the %q template for this domain: kadran cloudflare connect\n", cloudflare.Template)
	}
}

// freeZone, adın bölgesini bulur; adda A, AAAA ya da CNAME varsa durur.
func freeZone(ctx context.Context, cf *cloudflare.Client, domain string) (cloudflare.Zone, error) {
	ctx, cancel := context.WithTimeout(ctx, cloudflareTimeout)
	defer cancel()
	zones, err := cf.Zones(ctx)
	if err != nil {
		return cloudflare.Zone{}, err
	}
	zone, ok := cloudflare.ZoneFor(zones, domain)
	if !ok {
		return zone, fmt.Errorf("the token does not cover %s", domain)
	}
	records, err := cf.Records(ctx, zone, domain)
	if err != nil {
		return zone, err
	}
	for _, r := range records {
		if r.Type == "A" || r.Type == "AAAA" || r.Type == "CNAME" {
			return zone, fmt.Errorf("there is already a record, %s → %s, and Kadran does not change it; edit or delete it at Cloudflare",
				r.Type, recordValue(r.Content))
		}
	}
	return zone, nil
}

// addRecords, eksik kayıtları ekler. Ad az önce boştu; arada eklenen kayda dokunulmaz.
func (c *cli) addRecords(ctx context.Context, cf *cloudflare.Client, zone cloudflare.Zone, rep domaincheck.Report) error {
	ctx, cancel := context.WithTimeout(ctx, cloudflareTimeout)
	defer cancel()
	for _, add := range rep.Fix.Add {
		if err := cf.Add(ctx, zone, add.Type, rep.Domain, add.Value); err != nil {
			return fmt.Errorf("%s %s: %w", add.Type, add.Value, err)
		}
		fmt.Fprintf(c.stderr, progName+": added at Cloudflare: %s  %s → %s (DNS only)\n", add.Type, rep.Domain, add.Value)
	}
	return nil
}

// recordValue, uzak kayıt değerini basılabilir yapar: adres ya da ad.
func recordValue(s string) string {
	if a, err := netip.ParseAddr(s); err == nil && a.Zone() == "" {
		return a.String()
	}
	return domaincheck.CleanName(s)
}

// waitForRecord, kaydın Cloudflare'in ad sunucularında görünmesini bekler.
func (c *cli) waitForRecord(ctx context.Context, rep domaincheck.Report, server string) domaincheck.Report {
	for waited := time.Duration(0); waited < cloudflareWait; waited += cloudflareInterval {
		if rep = c.dnsChecker().Check(ctx, rep.Domain, server); rep.Verdict != domaincheck.Stop {
			return rep
		}
		if c.sleepFor(ctx, cloudflareInterval) != nil {
			return rep
		}
	}
	rep.Reasons = append(rep.Reasons, "the record was added a moment ago and is not visible yet; run the command again in a minute")
	return rep
}
