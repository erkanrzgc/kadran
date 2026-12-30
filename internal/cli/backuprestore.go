package cli

import (
	"context"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/bootstrap"
)

const (
	backupRestoreUsage = "usage: kadran backup restore [-sudo] <backup> root@server"

	// backupRestoreTimeout: kadrand'nin iki açılışı (her biri en çok 3 dakika) sığmalı.
	backupRestoreTimeout = 10 * time.Minute

	serverBackupDir = "/var/lib/kadran/backups/"
)

// restoreBackupFn, bootstrap.RestoreBackup ile aynı imza; testler sahtesini koyuyor.
type restoreBackupFn func(ctx context.Context, opts bootstrap.KeyOptions, name string) (string, error)

func (c *cli) backupRestoreFlags() (*flag.FlagSet, *bool) {
	fs := c.newFlagSet("backup restore")
	return fs, fs.Bool("sudo", false, "through the target user's PASSWORDLESS sudo (never asks for a password)")
}

// runBackupRestore, Kadran'ın kendi veritabanını sunucudaki bir yedeğe döndürür (K-211).
func (c *cli) runBackupRestore(ctx context.Context, args []string) int {
	fs, sudo := c.backupRestoreFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 2 {
		return c.argCountError("%s", backupRestoreUsage)
	}
	// `backup list` tam yolu yazar; o da kabul edilir.
	name := strings.TrimPrefix(fs.Arg(0), serverBackupDir)
	if !bootstrap.ValidBackupName(name) {
		return c.usageError("%q is not the name of a Kadran backup — `kadran backup list` shows them", fs.Arg(0))
	}
	if err := c.checkServerTarget(fs.Arg(1)); err != nil {
		return c.fail(err)
	}
	opts, err := rootTarget("backup restore", fs.Arg(1), *sudo, c.restoreBackup != nil || c.command != nil)
	if err != nil {
		return c.fail(err)
	}
	opts.Command = c.command
	restore := c.restoreBackup
	if restore == nil {
		restore = bootstrap.RestoreBackup
	}

	ctx, cancel := context.WithTimeout(ctx, backupRestoreTimeout)
	defer cancel()
	fmt.Fprintf(c.stdout, "Restoring %s…\n", name)
	safety, err := restore(ctx, opts, name)
	if err != nil {
		return c.fail(err)
	}
	fmt.Fprintln(c.stdout, "Kadran is running again with this backup.")
	if safety != "" {
		fmt.Fprintf(c.stdout, "The state from before is kept in %s. Restore that file to go back.\n", safety)
	}
	fmt.Fprintln(c.stdout, "Apps, their settings, release history, sign-in codes and the audit log are as they were then. App data was not touched.")
	fmt.Fprintln(c.stdout, "Deploy every app that changed after this backup, so that it matches its settings again. "+
		"An app created after it is no longer listed and its site is off: create it again with the same name and deploy it.")
	return ExitOK
}
