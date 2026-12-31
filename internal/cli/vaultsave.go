package cli

import (
	"context"
	"flag"
	"fmt"
	"time"

	"filippo.io/age"

	"github.com/erkanrzgc/kadran/internal/bootstrap"
	"github.com/erkanrzgc/kadran/internal/vaultcopy"
	"github.com/erkanrzgc/kadran/internal/vynk"
)

// ── `kadran vault save`: kasa anahtarının kopyası Vynk'e (K-207) ─────
//
// Anahtar ekrana, günlüğe ve diske yazılmaz: sunucudan belleğe okunur, oradan
// Vynk'in standart girdisine gider. Sunucudaki dosya olduğu gibi kalır.

const vaultUsage = "usage: kadran vault save [-sudo] [-again] root@server"

// vaultKeeper, sunucudan okuma ve Vynk; testler sahtesini koyuyor.
type vaultKeeper interface {
	Installed() bool
	Read(ctx context.Context, opts bootstrap.KeyOptions) (*age.X25519Identity, error)
	Create(ctx context.Context, r vynk.Record) error
}

type realVault struct{}

func (realVault) Installed() bool { return vynk.Installed() }

func (realVault) Read(ctx context.Context, o bootstrap.KeyOptions) (*age.X25519Identity, error) {
	return bootstrap.ReadVaultKey(ctx, o)
}

func (realVault) Create(ctx context.Context, r vynk.Record) error { return vynk.Create(ctx, r) }

type vaultSaveOpts struct {
	sudo, again *bool
}

func (c *cli) vaultSaveFlags() (*flag.FlagSet, *vaultSaveOpts) {
	fs := c.newFlagSet("vault save")
	return fs, &vaultSaveOpts{
		sudo:  fs.Bool("sudo", false, "through the target user's PASSWORDLESS sudo (never asks for a password)"),
		again: fs.Bool("again", false, "save it once more; Vynk then has two records of the same key"),
	}
}

func (c *cli) runVault(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return c.usageError("%s", vaultUsage)
	}
	if args[0] != "save" {
		return c.usageError("unknown vault subcommand %q — save", args[0])
	}
	fs, o := c.vaultSaveFlags()
	if err := fs.Parse(args[1:]); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 1 {
		return c.argCountError("%s", vaultUsage)
	}
	if err := c.checkServerTarget(fs.Arg(0)); err != nil {
		return c.fail(err)
	}
	opts, err := rootTarget("vault save", fs.Arg(0), *o.sudo, c.vault != nil || c.command != nil)
	if err != nil {
		return c.fail(err)
	}
	opts.Command = c.command
	return c.saveVaultKey(ctx, opts, *o.again)
}

func (c *cli) saveVaultKey(ctx context.Context, opts bootstrap.KeyOptions, again bool) int {
	keeper := c.vault
	if keeper == nil {
		keeper = realVault{}
	}
	// Kaydedecek yer yoksa anahtar sunucudan hiç okunmaz.
	if !keeper.Installed() {
		return c.fail(vynk.ErrNotInstalled)
	}
	store, err := c.localSecrets()
	if err != nil {
		return c.fail(err)
	}
	last, saved, err := vaultcopy.Load(store, opts.Host, opts.Port)
	if err != nil {
		if !again {
			return c.fail(fmt.Errorf("%w — add -again to save the key anyway", err))
		}
		saved = false
	}

	readCtx, cancel := context.WithTimeout(ctx, keyTimeout)
	defer cancel()
	id, err := keeper.Read(readCtx, opts)
	if err != nil {
		return c.fail(err)
	}
	public := id.Recipient().String()
	if saved && last.PublicKey == public && !again {
		return c.fail(fmt.Errorf("this server's vault key was already saved to Vynk on %s — add -again to save it once more", localTime(last.Saved)))
	}

	name := c.serverName
	if name == "" {
		name = opts.Host
	}
	fmt.Fprintln(c.stdout, "Approve the request in Vynk…")
	err = keeper.Create(ctx, vynk.Record{
		Type: "ssh", Title: "Kadran vault key: " + name, Server: name,
		Fields: map[string]string{
			"sshHost": opts.Host, "agePublicKey": public, "ageSecretKey": id.String(),
			"notes": "Opens the environment values sealed on this Kadran server (/var/lib/kadran-exec/vault.key).",
		},
	})
	if err != nil {
		return c.fail(err)
	}
	fmt.Fprintln(c.stdout, "The vault key is saved in Vynk. The server still has its own copy and works as before.")
	fmt.Fprintln(c.stdout, "Keep the private key of your offsite backups somewhere else: with both, one leak opens everything.")
	if err := vaultcopy.Save(store, opts.Host, opts.Port, vaultcopy.Copy{Saved: c.clock().UTC().Truncate(time.Second), PublicKey: public}); err != nil {
		fmt.Fprintf(c.stderr, "warning: the date could not be noted on this computer: %v\n", err)
	}
	return ExitOK
}
