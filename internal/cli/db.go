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
	msgDBUpgrade = "this server does not support app databases: upgrade the server"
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
		return c.runDBCreate(ctx, args[1:])
	case "status":
		return c.runDBStatus(ctx, args[1:])
	case "backup":
		return c.runDBBackup(ctx, args[1:])
	case "backups":
		return c.runDBBackups(ctx, args[1:])
	case "restore":
		return c.runDBRestore(ctx, args[1:])
	case "upgrade":
		return c.runDBUpgrade(ctx, args[1:])
	case "delete":
		return c.runDBDelete(ctx, args[1:])
	default:
		return c.usageError("unknown db subcommand %q — create, status, backup, backups, restore, upgrade or delete", args[0])
	}
}

type dbCreateOpts struct {
	memory  *string
	cpu     *uint
	timeout *time.Duration
}

func (c *cli) dbCreateFlags() (*flag.FlagSet, *dbCreateOpts) {
	fs := c.newFlagSet("db create")
	return fs, &dbCreateOpts{
		memory:  fs.String("memory", "", "memory limit, e.g. 512Mi (server default: 256Mi, also the minimum)"),
		cpu:     fs.Uint("cpu-millis", 0, "CPU limit in millicores (server default: 500, also the minimum)"),
		timeout: fs.Duration("timeout", 0, "overall time limit (0 = none; the first build can take long)"),
	}
}

func (c *cli) runDBCreate(ctx context.Context, args []string) int {
	fs, o := c.dbCreateFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran db create [-memory 512Mi] [-cpu-millis 500] <app> [target] — " +
			"options go BEFORE the app name")
	}
	if *o.cpu > math.MaxUint32 {
		return c.usageError("-cpu-millis: %d is too large", *o.cpu)
	}
	req := &kadranv1.CreateDatabaseRequest{AppId: fs.Arg(0), CpuMillis: uint32(*o.cpu)}
	if *o.memory != "" {
		n, err := parseSize(*o.memory)
		if err != nil {
			return c.usageError("-memory: %v", err)
		}
		req.MemoryBytes = n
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
	stream, err := conn.RPC().CreateDatabase(ctx, req)
	if err != nil {
		return c.fail(dbErr("db create", err))
	}
	return c.consumeDBCreate(stream)
}

// errDBUnproven, başarı olayı olmadan biten akışın hatasıdır.
var errDBUnproven = errors.New("the server ended without reporting success — check it with: kadran db status")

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
func (c *cli) consumeDBCreate(stream kadranv1.KadranService_CreateDatabaseClient) int {
	last, err := followDB(c, stream.Recv)
	if err != nil {
		return c.fail(dbErr("db create", err))
	}
	created := last.GetCreated()
	if created == nil {
		return c.fail(errDBUnproven)
	}
	fmt.Fprintf(c.stdout, "\nThe database of %s is ready · %s memory · %d millicpu\n"+
		"DATABASE_URL was added to the app and takes effect on its next deploy: kadran deploy %s\n"+
		"It is backed up every night at 22:30 UTC. Backups stay on the server's own disk: set up the volume backup "+
		"to copy them elsewhere.\n",
		created.GetAppId(), formatSize(created.GetMemoryBytes()), created.GetCpuMillis(), created.GetAppId())
	return ExitOK
}

type dbStatusOpts struct{ asJSON *bool }

func (c *cli) dbStatusFlags() (*flag.FlagSet, *dbStatusOpts) {
	fs := c.newFlagSet("db status")
	return fs, &dbStatusOpts{asJSON: fs.Bool("json", false, "machine-readable JSON output")}
}

func (c *cli) runDBStatus(ctx context.Context, args []string) int {
	fs, o := c.dbStatusFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran db status [-json] <app> [target] — options go BEFORE the app name")
	}
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	conn, _, err := c.connect(ctx, fs.Arg(1))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	resp, err := conn.RPC().GetDatabase(ctx, &kadranv1.GetDatabaseRequest{AppId: fs.Arg(0)})
	if err != nil {
		return c.fail(dbErr("db status", err))
	}
	if *o.asJSON {
		body, err := protoToJSON(resp)
		if err != nil {
			return c.fail(err)
		}
		return c.writeJSON(json.RawMessage(body))
	}
	c.printDatabase(resp.GetDatabase())
	return ExitOK
}

func (c *cli) printDatabase(db *kadranv1.Database) {
	container := "stopped"
	if db.GetRunning() {
		container = "running"
	}
	fmt.Fprintf(c.stdout, "Database of %s\n", db.GetAppId())
	fmt.Fprintf(c.stdout, "  Status    : %s\n", databaseStatusText(db))
	fmt.Fprintf(c.stdout, "  Container : %s\n", container)
	fmt.Fprintf(c.stdout, "  Limits    : %s memory · %d millicpu\n", formatSize(db.GetMemoryBytes()), db.GetCpuMillis())
	fmt.Fprintf(c.stdout, "  Volume    : %s\n", db.GetDataVolume())
	fmt.Fprintf(c.stdout, "  Image     : built from Kadran commit %s\n", shortSHA(db.GetSourceCommit()))
	fmt.Fprintf(c.stdout, "  Created   : %s\n", localTime(db.GetCreatedAt().AsTime()))
	fmt.Fprintf(c.stdout, "  Backup    : %s\n", lastBackupText(db.GetLastBackup()))
}

// databaseStatusText, yarım kalmış bir işlemde ne yapılacağını da söyler.
func databaseStatusText(db *kadranv1.Database) string {
	switch db.GetStatus() {
	case kadranv1.DatabaseStatus_DATABASE_STATUS_READY:
		return "ready"
	case kadranv1.DatabaseStatus_DATABASE_STATUS_CREATING:
		return "setup not finished — if it is not running now, continue with: kadran db create " + db.GetAppId()
	case kadranv1.DatabaseStatus_DATABASE_STATUS_DELETING:
		return "removal not finished — if it is not running now, continue with: kadran db delete " + db.GetAppId()
	default:
		return "unknown"
	}
}

type dbDeleteOpts struct{ skipBackup, asJSON *bool }

func (c *cli) dbDeleteFlags() (*flag.FlagSet, *dbDeleteOpts) {
	fs := c.newFlagSet("db delete")
	return fs, &dbDeleteOpts{
		skipBackup: fs.Bool("skip-backup", false, "delete without taking a final backup first"),
		asJSON:     fs.Bool("json", false, "machine-readable JSON output"),
	}
}

func (c *cli) runDBDelete(ctx context.Context, args []string) int {
	fs, o := c.dbDeleteFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran db delete [-skip-backup] <app> [target] — " +
			"options go BEFORE the app name")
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

	resp, err := conn.RPC().DeleteDatabase(ctx, &kadranv1.DeleteDatabaseRequest{
		AppId: fs.Arg(0), SkipBackup: *o.skipBackup,
	})
	if err != nil {
		return c.fail(dbErr("db delete", err))
	}
	if *o.asJSON {
		body, err := protoToJSON(resp)
		if err != nil {
			return c.fail(err)
		}
		return c.writeJSON(json.RawMessage(body))
	}
	c.printDatabaseDeleted(resp)
	return ExitOK
}

func (c *cli) printDatabaseDeleted(resp *kadranv1.DeleteDatabaseResponse) {
	fmt.Fprintf(c.stdout, "The database of %s was removed.\n", resp.GetAppId())
	if v := resp.GetDataVolume(); v != "" {
		fmt.Fprintf(c.stdout, "⚠ Its data IS STILL ON DISK, in volume %s. To free the space, "+
			"remove the volume directory on the server by hand.\n", v)
	}
	if resp.GetUrlRemoved() {
		fmt.Fprintf(c.stdout, "DATABASE_URL was removed from the app; a running release keeps the "+
			"old value until the next deploy.\n")
	} else {
		fmt.Fprintln(c.stdout, "Any DATABASE_URL the app still has is not Kadran's and was left alone.")
	}
}

// dbErr, veritabanı çağrılarını bilmeyen eski bir sunucunun cevabını
// anlaşılır yapar.
func dbErr(what string, err error) error {
	if status.Code(err) == codes.Unimplemented {
		return errors.New(msgDBUpgrade)
	}
	return fmt.Errorf("%s: %w", what, err)
}
