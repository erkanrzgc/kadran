package cli

import (
	"context"
	"flag"
	"fmt"
	"time"
)

func (c *cli) dbRestoreFlags(svc dbService) (*flag.FlagSet, *time.Duration) {
	fs := c.newFlagSet(svc.command + " restore")
	return fs, fs.Duration("timeout", 0, "overall time limit (0 = none; a large database can take long)")
}

// dbRestore, servisi bir yedeğe döndürür.
func (c *cli) dbRestore(ctx context.Context, svc dbService, args []string) int {
	fs, timeout := c.dbRestoreFlags(svc)
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 2 || fs.NArg() > 3 {
		return c.argCountError("usage: kadran %s restore <app> <backup> [target] — list the backups with: kadran %s backups <app>",
			svc.command, svc.command)
	}
	ctx, cancel := withOptionalTimeout(ctx, *timeout)
	defer cancel()
	conn, _, err := c.connect(ctx, fs.Arg(2))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	recv, err := svc.restore(ctx, conn.RPC(), fs.Arg(0), fs.Arg(1))
	if err != nil {
		return c.fail(svc.fail("restore", err))
	}
	return c.consumeDBRestore(svc, fs.Arg(0), fs.Arg(1), recv)
}

// consumeDBRestore: başarı yalnız `restored` olayıdır.
func (c *cli) consumeDBRestore(svc dbService, app, name string, recv func() (dbRestoreEvent, error)) int {
	last, err := followDB(c, recv)
	if err != nil {
		return c.fail(svc.fail("restore", err))
	}
	// last, hiç olay gelmediyse nil.
	if last == nil || last.GetRestored() == nil {
		return c.fail(svc.unproven())
	}
	restored := last.GetRestored()
	previous := restored.GetPrevious().GetName()
	fmt.Fprintf(c.stdout, "\nThe %s of %s now has the data of %s.\n"+
		"The data from just before is backup %s; to go back: kadran %s restore %s %s\n"+
		"⚠ Anything the app wrote after that backup started is only in %s\n",
		svc.noun, app, name, previous, svc.command, app, previous, svc.replaced(restored))
	return ExitOK
}

func (c *cli) dbUpgradeFlags(svc dbService) (*flag.FlagSet, *time.Duration) {
	fs := c.newFlagSet(svc.command + " upgrade")
	return fs, fs.Duration("timeout", 0, "overall time limit (0 = none; the image build can take long)")
}

// dbUpgrade, servisi sunucunun sürümündeki imaja geçirir.
func (c *cli) dbUpgrade(ctx context.Context, svc dbService, args []string) int {
	fs, timeout := c.dbUpgradeFlags(svc)
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran %s upgrade <app> [target] — options go BEFORE the app name", svc.command)
	}
	ctx, cancel := withOptionalTimeout(ctx, *timeout)
	defer cancel()
	conn, _, err := c.connect(ctx, fs.Arg(1))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	recv, err := svc.upgrade(ctx, conn.RPC(), fs.Arg(0))
	if err != nil {
		return c.fail(svc.fail("upgrade", err))
	}
	return c.consumeDBUpgrade(svc, recv)
}

// consumeDBUpgrade: başarı yalnız `upgraded` olayıdır.
func (c *cli) consumeDBUpgrade(svc dbService, recv func() (dbUpgradeEvent, error)) int {
	last, err := followDB(c, recv)
	if err != nil {
		return c.fail(svc.fail("upgrade", err))
	}
	if last == nil || last.GetUpgraded() == nil {
		return c.fail(svc.unproven())
	}
	db := last.GetUpgraded()
	fmt.Fprintf(c.stdout, "\nThe %s of %s runs the %s image of Kadran commit %s.\n",
		svc.noun, db.GetAppId(), svc.product, shortSHA(db.GetSourceCommit()))
	return ExitOK
}

func withOptionalTimeout(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	if limit <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, limit)
}
