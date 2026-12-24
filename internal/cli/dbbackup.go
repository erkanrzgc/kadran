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

func (c *cli) dbBackupFlags() (*flag.FlagSet, *bool) {
	fs := c.newFlagSet("db backup")
	return fs, fs.Bool("json", false, "machine-readable JSON output")
}

// runDBBackup, veritabanını hemen yedekler.
func (c *cli) runDBBackup(ctx context.Context, args []string) int {
	fs, asJSON := c.dbBackupFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran db backup [-json] <app> [target] — options go BEFORE the app name")
	}
	ctx, cancel := context.WithTimeout(ctx, dbBackupTimeout)
	defer cancel()
	conn, _, err := c.connect(ctx, fs.Arg(1))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	resp, err := conn.RPC().BackupDatabase(ctx, &kadranv1.BackupDatabaseRequest{AppId: fs.Arg(0)})
	if err != nil {
		return c.fail(dbErr("db backup", err))
	}
	if *asJSON {
		body, err := protoToJSON(resp)
		if err != nil {
			return c.fail(err)
		}
		return c.writeJSON(json.RawMessage(body))
	}
	b := resp.GetBackup()
	fmt.Fprintf(c.stdout, "The database of %s was backed up: %s (%s)\n%s\n",
		fs.Arg(0), b.GetName(), humanBytes(b.GetSizeBytes()), sameDiskWarning)
	return ExitOK
}

func (c *cli) dbBackupsFlags() (*flag.FlagSet, *bool) {
	fs := c.newFlagSet("db backups")
	return fs, fs.Bool("json", false, "machine-readable JSON output")
}

// runDBBackups, veritabanının yedeklerini listeler.
func (c *cli) runDBBackups(ctx context.Context, args []string) int {
	fs, asJSON := c.dbBackupsFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran db backups [-json] <app> [target] — options go BEFORE the app name")
	}
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	conn, _, err := c.connect(ctx, fs.Arg(1))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	resp, err := conn.RPC().ListDatabaseBackups(ctx, &kadranv1.ListDatabaseBackupsRequest{AppId: fs.Arg(0)})
	if err != nil {
		return c.fail(dbErr("db backups", err))
	}
	if *asJSON {
		body, err := protoToJSON(resp)
		if err != nil {
			return c.fail(err)
		}
		return c.writeJSON(json.RawMessage(body))
	}
	return c.printDBBackups(fs.Arg(0), resp.GetBackups())
}

func (c *cli) printDBBackups(app string, backups []*kadranv1.DatabaseBackup) int {
	if len(backups) == 0 {
		fmt.Fprintf(c.stdout, "NO BACKUPS of the database of %s — take one with: kadran db backup %s\n", app, app)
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
	fmt.Fprintf(c.stdout, "\nGo back to one with: kadran db restore %s <name>\n%s\n", app, sameDiskWarning)
	return ExitOK
}

// lastBackupText, `db status`taki yedek satırıdır.
func lastBackupText(b *kadranv1.DatabaseBackup) string {
	if b == nil {
		return "NONE yet — taken every night at 22:30 UTC, or now with: kadran db backup"
	}
	return fmt.Sprintf("%s · %s · on the server's own disk", localTime(b.GetTakenAt().AsTime()), humanBytes(b.GetSizeBytes()))
}
