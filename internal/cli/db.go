package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

const (
	// dbDeleteTimeout, sunucunun Postgres'e kapanması için verdiği süreden
	// (50 sn) uzundur.
	dbDeleteTimeout = 3 * time.Minute
	// dbBackupTimeout, sunucunun bir yedeğe verdiği süreden (2 saat) uzundur.
	dbBackupTimeout = 2*time.Hour + 5*time.Minute
)

// runDB, `db` alt komutlarını dağıtır (K-171).
func (c *cli) runDB(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return c.usageError("`db` needs a subcommand: create, status, backup, backups, restore, upgrade or delete")
	}
	switch args[0] {
	case "create":
		return c.dbCreate(ctx, postgresService, args[1:])
	case "status":
		return c.dbStatus(ctx, postgresService, args[1:])
	case "backup":
		return c.dbBackup(ctx, postgresService, args[1:])
	case "backups":
		return c.dbBackups(ctx, postgresService, args[1:])
	case "restore":
		return c.dbRestore(ctx, postgresService, args[1:])
	case "upgrade":
		return c.dbUpgrade(ctx, postgresService, args[1:])
	case "delete":
		return c.dbDelete(ctx, postgresService, args[1:])
	default:
		return c.usageError("unknown db subcommand %q — create, status, backup, backups, restore, upgrade or delete", args[0])
	}
}

type dbCreateOpts struct {
	memory  *string
	cpu     *uint
	timeout *time.Duration
}

func (c *cli) dbCreateFlags(svc dbService) (*flag.FlagSet, *dbCreateOpts) {
	fs := c.newFlagSet(svc.command + " create")
	return fs, &dbCreateOpts{
		memory:  fs.String("memory", "", "memory limit, e.g. 512Mi (server default: "+svc.minMemory+", also the minimum)"),
		cpu:     fs.Uint("cpu-millis", 0, "CPU limit in millicores (server default: 500, also the minimum)"),
		timeout: fs.Duration("timeout", 0, "overall time limit (0 = none; the first build can take long)"),
	}
}

func (c *cli) dbCreate(ctx context.Context, svc dbService, args []string) int {
	fs, o := c.dbCreateFlags(svc)
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran %s create [-memory 512Mi] [-cpu-millis 500] <app> [target] — "+
			"options go BEFORE the app name", svc.command)
	}
	if *o.cpu > math.MaxUint32 {
		return c.usageError("-cpu-millis: %d is too large", *o.cpu)
	}
	var memory uint64
	if *o.memory != "" {
		n, err := parseSize(*o.memory)
		if err != nil {
			return c.usageError("-memory: %v", err)
		}
		memory = n
	}
	if *o.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *o.timeout)
		defer cancel()
	}

	conn, _, err := c.connect(ctx, fs.Arg(1))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()
	recv, err := svc.create(ctx, conn.RPC(), fs.Arg(0), memory, uint32(*o.cpu))
	if err != nil {
		return c.fail(svc.fail("create", err))
	}
	return c.consumeDBCreate(svc, recv)
}

// unproven, başarı olayı olmadan biten akışın hatasıdır.
func (svc dbService) unproven() error {
	return errors.New("the server ended without reporting success — check it with: kadran " + svc.command + " status")
}

// dbEvent, veritabanı akışlarının ortak yanıdır.
type dbEvent interface {
	GetStep() string
	GetOutput() *kadranv1.BuildOutput
}

// followDB, adımları ve çıktıyı stderr'e yazar, akışın son olayını döndürür.
func followDB[E dbEvent](c *cli, recv func() (E, error)) (last E, _ error) {
	for {
		msg, err := recv()
		if errors.Is(err, io.EOF) {
			return last, nil
		}
		if err != nil {
			return last, err
		}
		last = msg
		if step := msg.GetStep(); step != "" {
			fmt.Fprintf(c.stderr, "\n%s…\n", step)
		}
		if out := msg.GetOutput(); out != nil {
			_, _ = c.stderr.Write(out.GetData())
		}
	}
}

// consumeDBCreate, akışı gösterir. Başarı yalnız `created` olayıdır: akışın
// hatasız bitmesi kanıt değildir.
func (c *cli) consumeDBCreate(svc dbService, recv func() (dbCreateEvent, error)) int {
	last, err := followDB(c, recv)
	if err != nil {
		return c.fail(svc.fail("create", err))
	}
	// last, hiç olay gelmediyse nil.
	if last == nil || last.GetCreated() == nil {
		return c.fail(svc.unproven())
	}
	created := last.GetCreated()
	fmt.Fprintf(c.stdout, "\nThe %s of %s is ready · %s memory · %d millicpu\n"+
		"%s was added to the app and takes effect on its next deploy: kadran deploy %s\n"+
		"It is backed up every night at 22:30 UTC. Backups stay on the server's own disk: set up the volume backup "+
		"to copy them elsewhere.\n",
		svc.noun, created.GetAppId(), formatSize(created.GetMemoryBytes()), created.GetCpuMillis(),
		svc.urlKey, created.GetAppId())
	return ExitOK
}

type dbStatusOpts struct{ asJSON *bool }

func (c *cli) dbStatusFlags(svc dbService) (*flag.FlagSet, *dbStatusOpts) {
	fs := c.newFlagSet(svc.command + " status")
	return fs, &dbStatusOpts{asJSON: fs.Bool("json", false, "machine-readable JSON output")}
}

func (c *cli) dbStatus(ctx context.Context, svc dbService, args []string) int {
	fs, o := c.dbStatusFlags(svc)
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran %s status [-json] <app> [target] — options go BEFORE the app name", svc.command)
	}
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	conn, _, err := c.connect(ctx, fs.Arg(1))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	resp, db, err := svc.status(ctx, conn.RPC(), fs.Arg(0))
	if err != nil {
		return c.fail(svc.fail("status", err))
	}
	if *o.asJSON {
		body, err := protoToJSON(resp)
		if err != nil {
			return c.fail(err)
		}
		return c.writeJSON(json.RawMessage(body))
	}
	c.printDatabase(svc, db)
	return ExitOK
}

func (c *cli) printDatabase(svc dbService, db *kadranv1.Database) {
	container := "stopped"
	if db.GetRunning() {
		container = "running"
	}
	fmt.Fprintf(c.stdout, "%s of %s\n", svc.title, db.GetAppId())
	fmt.Fprintf(c.stdout, "  Status    : %s\n", svc.statusText(db))
	fmt.Fprintf(c.stdout, "  Container : %s\n", container)
	fmt.Fprintf(c.stdout, "  Limits    : %s memory · %d millicpu\n", formatSize(db.GetMemoryBytes()), db.GetCpuMillis())
	fmt.Fprintf(c.stdout, "  Volume    : %s\n", db.GetDataVolume())
	fmt.Fprintf(c.stdout, "  Image     : built from Kadran commit %s\n", shortSHA(db.GetSourceCommit()))
	fmt.Fprintf(c.stdout, "  Created   : %s\n", localTime(db.GetCreatedAt().AsTime()))
	fmt.Fprintf(c.stdout, "  Backup    : %s\n", svc.lastBackupText(db.GetLastBackup()))
}

// statusText, yarım kalmış bir işlemde ne yapılacağını da söyler.
func (svc dbService) statusText(db *kadranv1.Database) string {
	switch db.GetStatus() {
	case kadranv1.DatabaseStatus_DATABASE_STATUS_READY:
		return "ready"
	case kadranv1.DatabaseStatus_DATABASE_STATUS_CREATING:
		return "setup not finished — if it is not running now, continue with: kadran " + svc.command + " create " + db.GetAppId()
	case kadranv1.DatabaseStatus_DATABASE_STATUS_DELETING:
		return "removal not finished — if it is not running now, continue with: kadran " + svc.command + " delete " + db.GetAppId()
	default:
		return "unknown"
	}
}

type dbDeleteOpts struct{ skipBackup, asJSON *bool }

func (c *cli) dbDeleteFlags(svc dbService) (*flag.FlagSet, *dbDeleteOpts) {
	fs := c.newFlagSet(svc.command + " delete")
	return fs, &dbDeleteOpts{
		skipBackup: fs.Bool("skip-backup", false, "delete without taking a final backup first"),
		asJSON:     fs.Bool("json", false, "machine-readable JSON output"),
	}
}

func (c *cli) dbDelete(ctx context.Context, svc dbService, args []string) int {
	fs, o := c.dbDeleteFlags(svc)
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran %s delete [-skip-backup] <app> [target] — "+
			"options go BEFORE the app name", svc.command)
	}
	limit := dbDeleteTimeout
	if !*o.skipBackup {
		limit += dbBackupTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	conn, _, err := c.connect(ctx, fs.Arg(1))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	resp, err := svc.remove(ctx, conn.RPC(), fs.Arg(0), *o.skipBackup)
	if err != nil {
		return c.fail(svc.fail("delete", err))
	}
	if *o.asJSON {
		body, err := protoToJSON(resp)
		if err != nil {
			return c.fail(err)
		}
		return c.writeJSON(json.RawMessage(body))
	}
	c.printDatabaseDeleted(svc, resp)
	return ExitOK
}

func (c *cli) printDatabaseDeleted(svc dbService, resp dbDeleted) {
	fmt.Fprintf(c.stdout, "The %s of %s was removed.\n", svc.noun, resp.GetAppId())
	if v := resp.GetDataVolume(); v != "" {
		fmt.Fprintf(c.stdout, "⚠ Its data IS STILL ON DISK, in volume %s. To free the space, "+
			"remove the volume directory on the server by hand.\n", v)
	}
	if resp.GetUrlRemoved() {
		fmt.Fprintf(c.stdout, "%s was removed from the app; a running release keeps the "+
			"old value until the next deploy.\n", svc.urlKey)
	} else {
		fmt.Fprintf(c.stdout, "Any %s the app still has is not Kadran's and was left alone.\n", svc.urlKey)
	}
}

// fail, servisin çağrılarını bilmeyen eski bir sunucunun cevabını
// anlaşılır yapar.
func (svc dbService) fail(what string, err error) error {
	if status.Code(err) == codes.Unimplemented {
		return fmt.Errorf("this server does not support app %ss: upgrade the server", svc.noun)
	}
	return fmt.Errorf("%s %s: %w", svc.command, what, err)
}
