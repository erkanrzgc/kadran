package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"text/tabwriter"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// sameDiskWarning: aynı diskteki yedek, diskin kendisi giderse işe yaramaz.
const sameDiskWarning = "Backups are on the server's own disk. They leave it only if the volume backup is set up."

func (c *cli) dbBackupFlags(svc dbService) (*flag.FlagSet, *bool) {
	fs := c.newFlagSet(svc.command + " backup")
	return fs, fs.Bool("json", false, "machine-readable JSON output")
}

// dbBackup, servisi hemen yedekler.
func (c *cli) dbBackup(ctx context.Context, svc dbService, args []string) int {
	fs, asJSON := c.dbBackupFlags(svc)
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran %s backup [-json] <app> [target] — options go BEFORE the app name", svc.command)
	}
	ctx, cancel := context.WithTimeout(ctx, dbBackupTimeout)
	defer cancel()
	conn, _, err := c.connect(ctx, fs.Arg(1))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	resp, b, err := svc.backup(ctx, conn.RPC(), fs.Arg(0))
	if err != nil {
		return c.fail(svc.fail("backup", err))
	}
	if *asJSON {
		body, err := protoToJSON(resp)
		if err != nil {
			return c.fail(err)
		}
		return c.writeJSON(json.RawMessage(body))
	}
	fmt.Fprintf(c.stdout, "The %s of %s was backed up: %s (%s)\n%s\n",
		svc.noun, fs.Arg(0), b.GetName(), humanBytes(b.GetSizeBytes()), sameDiskWarning)
	return ExitOK
}

func (c *cli) dbBackupsFlags(svc dbService) (*flag.FlagSet, *bool) {
	fs := c.newFlagSet(svc.command + " backups")
	return fs, fs.Bool("json", false, "machine-readable JSON output")
}

// dbBackups, servisin yedeklerini listeler.
func (c *cli) dbBackups(ctx context.Context, svc dbService, args []string) int {
	fs, asJSON := c.dbBackupsFlags(svc)
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran %s backups [-json] <app> [target] — options go BEFORE the app name", svc.command)
	}
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	conn, _, err := c.connect(ctx, fs.Arg(1))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	resp, backups, err := svc.backups(ctx, conn.RPC(), fs.Arg(0))
	if err != nil {
		return c.fail(svc.fail("backups", err))
	}
	if *asJSON {
		body, err := protoToJSON(resp)
		if err != nil {
			return c.fail(err)
		}
		return c.writeJSON(json.RawMessage(body))
	}
	return c.printDBBackups(svc, fs.Arg(0), backups)
}

func (c *cli) printDBBackups(svc dbService, app string, backups []*kadranv1.DatabaseBackup) int {
	if len(backups) == 0 {
		fmt.Fprintf(c.stdout, "NO BACKUPS of the %s of %s — take one with: kadran %s backup %s\n", svc.noun, app, svc.command, app)
		return ExitOK
	}
	w := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tTAKEN\tSIZE")
	for _, b := range backups {
		fmt.Fprintf(w, "%s\t%s\t%s\n", b.GetName(), localTime(b.GetTakenAt().AsTime()), humanBytes(b.GetSizeBytes()))
	}
	if err := w.Flush(); err != nil {
		return c.fail(err)
	}
	fmt.Fprintln(c.stdout)
	if svc.canRestore {
		fmt.Fprintf(c.stdout, "Go back to one with: kadran %s restore %s <name>\n", svc.command, app)
	}
	fmt.Fprintln(c.stdout, sameDiskWarning)
	return ExitOK
}

// lastBackupText, `db status`taki yedek satırıdır.
func (svc dbService) lastBackupText(b *kadranv1.DatabaseBackup) string {
	if b == nil {
		return "NONE yet — taken every night at 22:30 UTC, or now with: kadran " + svc.command + " backup"
	}
	return fmt.Sprintf("%s · %s · on the server's own disk", localTime(b.GetTakenAt().AsTime()), humanBytes(b.GetSizeBytes()))
}
