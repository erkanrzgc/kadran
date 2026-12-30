package cli

import (
	"context"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/bootstrap"
)

// ── `kadran leftovers` (K-213) ve `kadran uninstall` (K-214) ──────────

const (
	leftoversListUsage   = "usage: kadran leftovers list [-sudo] root@server"
	leftoversRemoveUsage = "usage: kadran leftovers remove [-sudo] <app>|-all root@server"
	uninstallUsage       = "usage: kadran uninstall [-sudo] -keep-data|-delete-data root@server"

	removalTimeout = 15 * time.Minute
)

// remover, internal/bootstrap'in root yolu; testler sahtesini koyuyor.
type remover interface {
	ListLeftovers(ctx context.Context, opts bootstrap.KeyOptions) ([]bootstrap.Leftover, error)
	RemoveLeftovers(ctx context.Context, opts bootstrap.KeyOptions, app string) ([]string, error)
	Uninstall(ctx context.Context, opts bootstrap.KeyOptions, deleteData bool) ([]string, error)
}

type sshRemover struct{}

func (sshRemover) ListLeftovers(ctx context.Context, opts bootstrap.KeyOptions) ([]bootstrap.Leftover, error) {
	return bootstrap.ListLeftovers(ctx, opts)
}

func (sshRemover) RemoveLeftovers(ctx context.Context, opts bootstrap.KeyOptions, app string) ([]string, error) {
	return bootstrap.RemoveLeftovers(ctx, opts, app)
}

func (sshRemover) Uninstall(ctx context.Context, opts bootstrap.KeyOptions, deleteData bool) ([]string, error) {
	return bootstrap.Uninstall(ctx, opts, deleteData)
}

const sudoHelp = "through the target user's PASSWORDLESS sudo (never asks for a password)"

func (c *cli) leftoversListFlags() (*flag.FlagSet, *bool) {
	fs := c.newFlagSet("leftovers list")
	return fs, fs.Bool("sudo", false, sudoHelp)
}

type leftoversRemoveOpts struct{ sudo, all *bool }

func (c *cli) leftoversRemoveFlags() (*flag.FlagSet, *leftoversRemoveOpts) {
	fs := c.newFlagSet("leftovers remove")
	return fs, &leftoversRemoveOpts{
		sudo: fs.Bool("sudo", false, sudoHelp),
		all:  fs.Bool("all", false, "what every deleted app and preview left behind"),
	}
}

type uninstallOpts struct{ sudo, keep, remove *bool }

func (c *cli) uninstallFlags() (*flag.FlagSet, *uninstallOpts) {
	fs := c.newFlagSet("uninstall")
	return fs, &uninstallOpts{
		sudo:   fs.Bool("sudo", false, sudoHelp),
		keep:   fs.Bool("keep-data", false, "leave app data, app images, Kadran's database and its vault key on the server for a later install"),
		remove: fs.Bool("delete-data", false, "delete app data, databases and backups on the server too; this cannot be undone"),
	}
}

// removalTarget, hedefi `-s` kaydıyla karşılaştırır ve root yolunu kurar.
func (c *cli) removalTarget(cmd, raw string, sudo bool) (remover, bootstrap.KeyOptions, error) {
	if err := c.checkServerTarget(raw); err != nil {
		return nil, bootstrap.KeyOptions{}, err
	}
	opts, err := rootTarget(cmd, raw, sudo, c.remover != nil || c.command != nil)
	if err != nil {
		return nil, bootstrap.KeyOptions{}, err
	}
	opts.Command = c.command
	if c.remover != nil {
		return c.remover, opts, nil
	}
	return sshRemover{}, opts, nil
}

func (c *cli) runLeftovers(ctx context.Context, args []string) int {
	ctx, cancel := context.WithTimeout(ctx, removalTimeout)
	defer cancel()
	if len(args) == 0 {
		return c.usageError("`leftovers` needs a subcommand: list or remove")
	}
	switch args[0] {
	case "list":
		return c.runLeftoversList(ctx, args[1:])
	case "remove":
		return c.runLeftoversRemove(ctx, args[1:])
	default:
		return c.usageError("unknown leftovers subcommand %q — list or remove", args[0])
	}
}

func (c *cli) runLeftoversList(ctx context.Context, args []string) int {
	fs, sudo := c.leftoversListFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 1 {
		return c.argCountError("%s", leftoversListUsage)
	}
	r, opts, err := c.removalTarget("leftovers list", fs.Arg(0), *sudo)
	if err != nil {
		return c.fail(err)
	}
	found, err := r.ListLeftovers(ctx, opts)
	if err != nil {
		return c.fail(err)
	}
	if len(found) == 0 {
		fmt.Fprintln(c.stdout, "Deleted apps left nothing on this server.")
		return ExitOK
	}
	fmt.Fprintf(c.stdout, "%-32s %10s %7s %9s\n", "DELETED APP", "DATA", "IMAGES", "ARCHIVES")
	for _, l := range found {
		fmt.Fprintf(c.stdout, "%-32s %10s %7d %9d\n", l.App, humanBytes(uint64(max(l.Bytes, 0))), l.Images, l.Archives)
	}
	fmt.Fprintln(c.stdout, "\nDelete them for good with: kadran leftovers remove <app>|-all root@server")
	return ExitOK
}

func (c *cli) runLeftoversRemove(ctx context.Context, args []string) int {
	fs, o := c.leftoversRemoveFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	want, app := 2, fs.Arg(0)
	if *o.all {
		want, app = 1, ""
	}
	if fs.NArg() != want {
		return c.argCountError("%s", leftoversRemoveUsage)
	}
	if !*o.all && !bootstrap.ValidAppID(app) {
		return c.usageError("%q is not an app name", app)
	}
	r, opts, err := c.removalTarget("leftovers remove", fs.Arg(want-1), *o.sudo)
	if err != nil {
		return c.fail(err)
	}
	removed, err := r.RemoveLeftovers(ctx, opts, app)
	if len(removed) > 0 {
		fmt.Fprintf(c.stdout, "Removed the data, backups and images of: %s\n", strings.Join(removed, ", "))
	}
	if err != nil {
		return c.fail(err)
	}
	if len(removed) == 0 {
		fmt.Fprintln(c.stdout, "Deleted apps left nothing on this server.")
		return ExitOK
	}
	fmt.Fprintln(c.stdout, "Copies you sent to other storage are not touched.")
	return ExitOK
}

func (c *cli) runUninstall(ctx context.Context, args []string) int {
	fs, o := c.uninstallFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 1 {
		return c.argCountError("%s", uninstallUsage)
	}
	if *o.keep == *o.remove {
		return c.usageError("choose one: -keep-data leaves app data on the server, -delete-data deletes it for good")
	}
	r, opts, err := c.removalTarget("uninstall", fs.Arg(0), *o.sudo)
	if err != nil {
		return c.fail(err)
	}
	ctx, cancel := context.WithTimeout(ctx, removalTimeout)
	defer cancel()
	fmt.Fprintf(c.stdout, "Removing Kadran and its apps from %s…\n", opts.Host)
	reopened, err := r.Uninstall(ctx, opts, *o.remove)
	if len(reopened) > 0 {
		fmt.Fprintf(c.stdout, "OPEN AGAIN: Kadran was blocking these ports, close them in your own firewall if you need to: %s\n", strings.Join(reopened, ", "))
	}
	if err != nil {
		return c.fail(err)
	}
	fmt.Fprintln(c.stdout, "Kadran is gone from this server. Docker stays installed, and so does fail2ban with its SSH rule if you turned it on.")
	if *o.keep {
		fmt.Fprintln(c.stdout, "App data, app images, Kadran's database and its vault key are still on the server. "+
			"`kadran bootstrap` finds them and starts your apps again.")
	}
	fmt.Fprintln(c.stdout, "DNS records, GitHub access and copies in other storage are not touched. "+
		"Take the server off this computer's list with: kadran server remove <name>")
	return ExitOK
}
