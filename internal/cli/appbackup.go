package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var errBackupUnsupported = errors.New("please upgrade the server to use app backups")

func backupError(err error) error {
	if status.Code(err) == codes.Unimplemented && !errors.Is(err, errBackupUnsupported) {
		return fmt.Errorf("%w: %w", errBackupUnsupported, err)
	}
	return err
}

func (c *cli) runAppDisks(ctx context.Context, command string, args []string) int {
	fs := c.newFlagSet("app " + command)
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	n, usage := 1, "<app>"
	if command == "restore" {
		n, usage = 2, "<app> <backup>"
	}
	if fs.NArg() < n || fs.NArg() > n+1 {
		return c.argCountError("usage: kadran app %s %s [target]", command, usage)
	}
	id := fs.Arg(0)
	if command == "restore" {
		answer, err := c.prompt("This replaces the app's data. Type " + id + " to restore")
		if err != nil {
			return c.fail(fmt.Errorf("restore confirmation: %w", err))
		}
		if answer != id {
			return c.fail(errors.New("app name did not match, restore cancelled"))
		}
	}
	conn, _, err := c.connect(ctx, fs.Arg(n))
	if err != nil {
		return c.fail(err)
	}
	defer conn.Close()
	if err := c.appDiskCommand(ctx, conn.RPC(), command, id, fs.Arg(1)); err != nil {
		return c.fail(backupError(err))
	}
	return ExitOK
}

func (c *cli) appDiskCommand(ctx context.Context, rpc v1.KadranServiceClient, command, id, name string) error {
	var err error
	switch command {
	case "backups":
		var list *v1.ListAppBackupsResponse
		list, err = rpc.ListAppBackups(ctx, &v1.ListAppBackupsRequest{AppId: id})
		if err == nil && len(list.GetBackups()) == 0 {
			fmt.Fprintln(c.stdout, "No app backups.")
		}
		for _, b := range list.GetBackups() {
			c.printAppBackup(b)
		}
	case "backup":
		_, err = c.backupApp(ctx, rpc, id)
	case "restore":
		err = c.restoreApp(ctx, rpc, id, name)
	case "upgrade":
		err = c.upgradeApp(ctx, rpc, id)
	}
	return err
}

func (c *cli) printAppBackup(b *v1.AppBackup) {
	fmt.Fprintf(c.stdout, "%s  %s  %d bytes  commit %s  volumes %s\n", b.Name, b.Kind, b.SizeBytes, b.CommitSha, strings.Join(b.Volumes, ", "))
	if b.DatabaseBackup != "" {
		fmt.Fprintln(c.stdout, "  Postgres:", b.DatabaseBackup)
	}
	if b.RedisBackup != "" {
		fmt.Fprintln(c.stdout, "  Redis:", b.RedisBackup)
	}
}

func (c *cli) backupApp(ctx context.Context, rpc v1.KadranServiceClient, id string) (*v1.AppBackup, error) {
	stream, err := rpc.BackupApp(ctx, &v1.BackupAppRequest{AppId: id})
	if err != nil {
		return nil, backupError(err)
	}
	return c.readAppBackup(stream.Recv)
}

func (c *cli) readAppBackup(recv func() (*v1.BackupAppResponse, error)) (*v1.AppBackup, error) {
	for {
		m, err := recv()
		if errors.Is(err, io.EOF) {
			return nil, errors.New("backup ended without confirmation")
		}
		if err != nil {
			return nil, backupError(err)
		}
		if b := m.GetBackup(); b.GetName() != "" {
			c.printAppBackup(b)
			return b, nil
		}
		fmt.Fprintln(c.stderr, m.GetStep())
	}
}

func (c *cli) restoreApp(ctx context.Context, rpc v1.KadranServiceClient, id, name string) error {
	stream, err := rpc.RestoreApp(ctx, &v1.RestoreAppRequest{AppId: id, BackupName: name})
	if err != nil {
		return backupError(err)
	}
	for {
		m, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return errors.New("restore ended without confirmation")
		}
		if err != nil {
			return backupError(err)
		}
		if b := m.GetRestored(); b != nil {
			if b.Name != name {
				return errors.New("unexpected restored backup")
			}
			fmt.Fprintf(c.stdout, "Restored %s from %s\n", id, name)
			return nil
		}
		fmt.Fprintln(c.stderr, m.GetStep())
	}
}
