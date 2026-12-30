package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/erkanrzgc/kadran/internal/domaincheck"
)

// autoDomain, `-domain auto`: alan adı olmayana hazır HTTPS adresi (K-199).
const autoDomain = "auto"

// readyDomain, `auto` yerine sunucunun IP'sini taşıyan açık bir ad koyar; başka
// değeri olduğu gibi döner. İki hizmetten doğru çözüldüğü görülen ilki
// seçilir; hiçbiri doğrulanamazsa denetlenemeyen ilki, uyarıyla.
func (c *cli) readyDomain(ctx context.Context, domain, appID, rawTarget string) (string, error) {
	if domain != autoDomain {
		return domain, nil
	}
	server, ok := c.serverHostFor(ctx, rawTarget)
	if !ok {
		// connect aynı hatayı kendi iletisiyle verirdi; burada ad üretilemez.
		return "", errors.New("-domain auto needs a server to build the address from")
	}
	checker := c.dnsChecker()
	names := checker.FreeNames(ctx, appID, server)
	if len(names) == 0 {
		return "", errors.New("-domain auto needs a server with a public IPv4 address, reached over SSH; give a domain of your own instead")
	}
	best := ""
	verified := false
	for _, name := range names {
		v := checker.Check(ctx, name, server).Verdict
		if v == domaincheck.OK {
			best, verified = name, true
			break
		}
		if v == domaincheck.Warn && best == "" {
			best = name
		}
	}
	if best == "" {
		return "", fmt.Errorf("neither %s nor %s could be looked up from this computer; try again, or give a domain of your own", names[0], names[1])
	}
	fmt.Fprintf(c.stderr, progName+": using the free address %s\n", best)
	if !verified {
		fmt.Fprintln(c.stderr, "  It could not be checked from this computer, so it may not open yet.")
	}
	fmt.Fprintln(c.stderr, "  It is meant for trying things out: its certificate limit is shared with everyone who uses this service,")
	fmt.Fprintln(c.stderr, "  so a certificate can be refused at busy times. The name also shows your server's IP address.")
	fmt.Fprintf(c.stderr, "  Your own domain later: %s\n", strings.TrimSpace("kadran app update -domain app.example.com "+appID+" "+rawTarget))
	return best, nil
}
