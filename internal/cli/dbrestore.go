package cli

import (
	"context"
	"flag"
	"fmt"
	"time"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func (c *cli) dbRestoreFlags() (*flag.FlagSet, *time.Duration) {
	fs := c.newFlagSet("db restore")
	return fs, fs.Duration("timeout", 0, "overall time limit (0 = none; a large database can take long)")
}

// runDBRestore, veritabanını bir yedeğe döndürür.
func (c *cli) runDBRestore(ctx context.Context, args []string) int {
	fs, timeout := c.dbRestoreFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 2 || fs.NArg() > 3 {
		return c.argCountError("usage: kadran db restore <app> <backup> [target] — list the backups with: kadran db backups <app>")
	}
	ctx, cancel := withOptionalTimeout(ctx, *timeout)
	defer cancel()
	conn, _, err := c.connect(ctx, fs.Arg(2))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	stream, err := conn.RPC().RestoreDatabase(ctx, &kadranv1.RestoreDatabaseRequest{
		AppId: fs.Arg(0), BackupName: fs.Arg(1),
	})
	if err != nil {
		return c.fail(postgresService.fail("restore", err))
	}
	return c.consumeDBRestore(fs.Arg(0), fs.Arg(1), stream)
}

// consumeDBRestore: başarı yalnız `restored` olayıdır.
func (c *cli) consumeDBRestore(app, name string, stream kadranv1.KadranService_RestoreDatabaseClient) int {
	last, err := followDB(c, stream.Recv)
	if err != nil {
		return c.fail(postgresService.fail("restore", err))
	}
	if last.GetRestored() == nil {
		return c.fail(postgresService.unproven())
	}
	previous := last.GetRestored().GetPrevious().GetName()
	fmt.Fprintf(c.stdout, "\nThe database of %s now has the data of %s.\n"+
		"The data from just before is backup %s; to go back: kadran db restore %s %s\n"+
		"⚠ Anything the app wrote after that backup started is only in the replaced database. It stays "+
		"on the server as app_old until you run a restore again.\n",
		app, name, previous, app, previous)
	return ExitOK
}

func (c *cli) dbUpgradeFlags() (*flag.FlagSet, *time.Duration) {
	fs := c.newFlagSet("db upgrade")
	return fs, fs.Duration("timeout", 0, "overall time limit (0 = none; the image build can take long)")
}

// runDBUpgrade, veritabanını sunucunun sürümündeki imaja geçirir.
func (c *cli) runDBUpgrade(ctx context.Context, args []string) int {
	fs, timeout := c.dbUpgradeFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran db upgrade <app> [target] — options go BEFORE the app name")
	}
	ctx, cancel := withOptionalTimeout(ctx, *timeout)
	defer cancel()
	conn, _, err := c.connect(ctx, fs.Arg(1))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	stream, err := conn.RPC().UpgradeDatabase(ctx, &kadranv1.UpgradeDatabaseRequest{AppId: fs.Arg(0)})
	if err != nil {
		return c.fail(postgresService.fail("upgrade", err))
	}
	return c.consumeDBUpgrade(stream)
}

// consumeDBUpgrade: başarı yalnız `upgraded` olayıdır.
func (c *cli) consumeDBUpgrade(stream kadranv1.KadranService_UpgradeDatabaseClient) int {
	last, err := followDB(c, stream.Recv)
	if err != nil {
		return c.fail(postgresService.fail("upgrade", err))
	}
	db := last.GetUpgraded()
	if db == nil {
		return c.fail(postgresService.unproven())
	}
	fmt.Fprintf(c.stdout, "\nThe database of %s runs the Postgres image of Kadran commit %s.\n",
		db.GetAppId(), shortSHA(db.GetSourceCommit()))
	return ExitOK
}

func withOptionalTimeout(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	if limit <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, limit)
}
