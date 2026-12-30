package cli

import (
	"context"
	"flag"

	"github.com/erkanrzgc/kadran/internal/bootstrap"
)

const securityUsage = "usage:\n" +
	"  kadran security ports [-sudo] root@server\n" +
	"  kadran security close [-sudo] <port/proto> root@server\n" +
	"  kadran security open [-sudo] <port/proto> root@server\n" +
	"  kadran security bans [-sudo] root@server\n" +
	"  kadran security unban [-sudo] <address> root@server\n" +
	"  kadran security fail2ban [-sudo] root@server\n" +
	"  kadran security updates [-sudo] [-install] root@server"

func (c *cli) securityFlags(verb string) (fs *flag.FlagSet, sudo, install *bool) {
	fs = c.newFlagSet("security " + verb)
	sudo = sudoFlag(fs)
	if verb == "updates" {
		install = fs.Bool("install", false, "install the updates without rebooting")
	}
	return
}

func securityLeaf(verb string) func(*cli) *flag.FlagSet {
	return func(c *cli) *flag.FlagSet {
		fs, _, _ := c.securityFlags(verb)
		return fs
	}
}

func (c *cli) runSecurity(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return c.usageError("%s", securityUsage)
	}
	verb := args[0]
	n := 1
	switch verb {
	case "bans", "fail2ban", "updates", "ports":
	case "unban", "close", "open":
		n = 2
	default:
		return c.usageError("unknown security subcommand — ports, close, open, bans, unban, fail2ban or updates")
	}
	fs, sudo, install := c.securityFlags(verb)
	if err := fs.Parse(args[1:]); err != nil {
		return ExitUsage
	}
	if fs.NArg() != n {
		return c.argCountError("%s", securityUsage)
	}
	target := fs.Arg(n - 1)
	if err := c.checkServerTarget(target); err != nil {
		return c.fail(err)
	}
	opts, err := rootTarget("security", target, *sudo, c.command != nil)
	if err != nil {
		return c.fail(err)
	}
	opts.Command = c.command
	var value string
	if n == 2 {
		value = fs.Arg(0)
	} else if install != nil && *install {
		value = "install"
	}
	if err := bootstrap.Security(ctx, opts, verb, value, c.stdout); err != nil {
		return c.fail(err)
	}
	return ExitOK
}
