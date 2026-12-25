package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

type fakeDBStream struct {
	grpc.ClientStream
	msgs []*kadranv1.CreateDatabaseResponse
	err  error
}

func (f *fakeDBStream) Recv() (*kadranv1.CreateDatabaseResponse, error) {
	if len(f.msgs) > 0 {
		m := f.msgs[0]
		f.msgs = f.msgs[1:]
		return m, nil
	}
	if f.err != nil {
		return nil, f.err
	}
	return nil, io.EOF
}

func dbCLI() (*cli, *bytes.Buffer, *bytes.Buffer) {
	var out, errOut bytes.Buffer
	return &cli{stdout: &out, stderr: &errOut}, &out, &errOut
}

func TestDBCreateNeedsTheCreatedEvent(t *testing.T) {
	step := &kadranv1.CreateDatabaseResponse{Event: &kadranv1.CreateDatabaseResponse_Step{Step: "Building"}}
	output := &kadranv1.CreateDatabaseResponse{Event: &kadranv1.CreateDatabaseResponse_Output{
		Output: &kadranv1.BuildOutput{Data: []byte("katman\n")},
	}}
	created := &kadranv1.CreateDatabaseResponse{Event: &kadranv1.CreateDatabaseResponse_Created{
		Created: &kadranv1.Database{AppId: "blog", MemoryBytes: 256 << 20, CpuMillis: 500},
	}}
	for _, tc := range []struct {
		name          string
		msgs          []*kadranv1.CreateDatabaseResponse
		err           error
		want          int
		stdout, stder string
	}{
		{"başarı", []*kadranv1.CreateDatabaseResponse{step, output, created}, nil, ExitOK, "kadran deploy blog", "katman"},
		{"kanıtsız bitiş", []*kadranv1.CreateDatabaseResponse{step, output}, nil, ExitError, "", "without reporting success"},
		{"eski sunucu", nil, status.Error(codes.Unimplemented, "unknown method"), ExitError, "", "upgrade the server"},
		{"sunucu reddi", nil, status.Error(codes.FailedPrecondition, "only 300 MB free"), ExitError, "", "only 300 MB free"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, out, errOut := dbCLI()
			stream := &fakeDBStream{msgs: tc.msgs, err: tc.err}
			if got := c.consumeDBCreate(postgresService, func() (dbCreateEvent, error) { return stream.Recv() }); got != tc.want {
				t.Errorf("çıkış %d, %d bekleniyordu", got, tc.want)
			}
			if !strings.Contains(out.String(), tc.stdout) || !strings.Contains(errOut.String(), tc.stder) {
				t.Errorf("stdout %q, stderr %q", out, errOut)
			}
			if tc.want != ExitOK && out.Len() != 0 {
				t.Errorf("başarısızlık stdout'a yazdı: %q", out)
			}
		})
	}
}

type fakeStream[T any] struct {
	grpc.ClientStream
	msgs []*T
}

func (f *fakeStream[T]) Recv() (*T, error) {
	if len(f.msgs) == 0 {
		return nil, io.EOF
	}
	m := f.msgs[0]
	f.msgs = f.msgs[1:]
	return m, nil
}

func restoreEvents[E dbRestoreEvent](s interface{ Recv() (E, error) }) func() (dbRestoreEvent, error) {
	return func() (dbRestoreEvent, error) { return s.Recv() }
}

func upgradeEvents[E dbUpgradeEvent](s interface{ Recv() (E, error) }) func() (dbUpgradeEvent, error) {
	return func() (dbUpgradeEvent, error) { return s.Recv() }
}

func TestDBRestoreAndUpgradeNeedTheLastEvent(t *testing.T) {
	restored := &kadranv1.RestoreDatabaseResponse{Event: &kadranv1.RestoreDatabaseResponse_Restored{
		Restored: &kadranv1.DatabaseRestored{Previous: &kadranv1.DatabaseBackup{Name: "20261225T223000Z"}},
	}}
	step := &kadranv1.RestoreDatabaseResponse{Event: &kadranv1.RestoreDatabaseResponse_Step{Step: "Restoring"}}
	c, out, errOut := dbCLI()
	if code := c.consumeDBRestore(postgresService, "blog", "x", restoreEvents(&fakeStream[kadranv1.RestoreDatabaseResponse]{msgs: []*kadranv1.RestoreDatabaseResponse{step, restored}})); code != ExitOK ||
		!strings.Contains(out.String(), "kadran db restore blog 20261225T223000Z") || !strings.Contains(errOut.String(), "Restoring") {
		t.Errorf("çıkış %d, %q, %q", code, out, errOut)
	}
	c, out, _ = dbCLI()
	if code := c.consumeDBRestore(postgresService, "blog", "x", restoreEvents(&fakeStream[kadranv1.RestoreDatabaseResponse]{msgs: []*kadranv1.RestoreDatabaseResponse{step}})); code != ExitError || out.Len() != 0 {
		t.Errorf("kanıtsız geri yükleme: çıkış %d, %q", code, out)
	}

	upgraded := &kadranv1.UpgradeDatabaseResponse{Event: &kadranv1.UpgradeDatabaseResponse_Upgraded{
		Upgraded: &kadranv1.Database{AppId: "blog", SourceCommit: strings.Repeat("e", 40)},
	}}
	c, out, _ = dbCLI()
	if code := c.consumeDBUpgrade(postgresService, upgradeEvents(&fakeStream[kadranv1.UpgradeDatabaseResponse]{msgs: []*kadranv1.UpgradeDatabaseResponse{upgraded}})); code != ExitOK || !strings.Contains(out.String(), "eeeeeee") {
		t.Errorf("çıkış %d, %q", code, out)
	}
	c, out, _ = dbCLI()
	if code := c.consumeDBUpgrade(postgresService, upgradeEvents(&fakeStream[kadranv1.UpgradeDatabaseResponse]{})); code != ExitError || out.Len() != 0 {
		t.Errorf("kanıtsız yükseltme: çıkış %d, %q", code, out)
	}
}

func TestDBStatusSaysWhatToDoNext(t *testing.T) {
	for st, want := range map[kadranv1.DatabaseStatus]string{
		kadranv1.DatabaseStatus_DATABASE_STATUS_READY:    "Status    : ready",
		kadranv1.DatabaseStatus_DATABASE_STATUS_CREATING: "kadran db create blog",
		kadranv1.DatabaseStatus_DATABASE_STATUS_DELETING: "kadran db delete blog",
	} {
		c, out, _ := dbCLI()
		c.printDatabase(postgresService, &kadranv1.Database{AppId: "blog", Status: st, MemoryBytes: 256 << 20, DataVolume: "pgdata-x"})
		for _, w := range []string{want, "stopped", "256Mi", "pgdata-x", "NONE yet"} {
			if !strings.Contains(out.String(), w) {
				t.Errorf("%v: çıktıda %q yok:\n%s", st, w, out)
			}
		}
	}
}

func TestDBDeleteTellsWhatIsLeft(t *testing.T) {
	c, out, _ := dbCLI()
	c.printDatabaseDeleted(postgresService, &kadranv1.DeleteDatabaseResponse{AppId: "blog", DataVolume: "pgdata-x", UrlRemoved: true})
	if s := out.String(); !strings.Contains(s, "STILL ON DISK, in volume pgdata-x") || !strings.Contains(s, "DATABASE_URL was removed") {
		t.Errorf("çıktı %q", s)
	}
	c, out, _ = dbCLI()
	c.printDatabaseDeleted(postgresService, &kadranv1.DeleteDatabaseResponse{AppId: "blog"})
	if s := out.String(); strings.Contains(s, "ON DISK") || !strings.Contains(s, "left alone") {
		t.Errorf("çıktı %q", s)
	}
}

func TestDBBackupsList(t *testing.T) {
	c, out, _ := dbCLI()
	if code := c.printDBBackups(postgresService, "blog", nil); code != ExitOK || !strings.Contains(out.String(), "NO BACKUPS") {
		t.Errorf("boş liste: çıkış %d, %q", code, out)
	}
	b := &kadranv1.DatabaseBackup{
		Name: "20261225T223000Z", SizeBytes: 2 << 20,
		TakenAt: timestamppb.New(time.Date(2026, 12, 25, 22, 30, 0, 0, time.UTC)),
	}
	c, out, _ = dbCLI()
	c.printDBBackups(postgresService, "blog", []*kadranv1.DatabaseBackup{b})
	for _, w := range []string{"20261225T223000Z", humanBytes(2 << 20), "server's own disk", "kadran db restore blog"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("listede %q yok:\n%s", w, out)
		}
	}
	c, out, _ = dbCLI()
	c.printDatabase(postgresService, &kadranv1.Database{AppId: "blog", LastBackup: b})
	if s := out.String(); strings.Contains(s, "NONE") || !strings.Contains(s, humanBytes(2<<20)) || !strings.Contains(s, "own disk") {
		t.Errorf("durum çıktısı %q", s)
	}
}

func TestDBUsageErrorsNeverDial(t *testing.T) {
	for _, args := range [][]string{
		{"db"}, {"db", "drop", "blog"}, {"db", "create"}, {"db", "status"}, {"db", "delete"}, {"db", "backup"}, {"db", "backups"},
		{"db", "restore", "blog"}, {"db", "restore", "a", "b", "c", "d"}, {"db", "upgrade"},
		{"redis"}, {"redis", "restore", "blog"}, {"redis", "upgrade"}, {"redis", "backup"}, {"redis", "backups"}, {"redis", "create"}, {"redis", "status"}, {"redis", "delete"},
		{"redis", "create", "-memory", "çok", "blog"}, {"redis", "delete", "blog", "sunucu", "-skip-backup"},
		{"db", "create", "-memory", "çok", "blog"}, {"db", "create", "-cpu-millis", "4294967796", "blog"},
	} {
		c, dialed, _ := flagCLI(t)
		if code := c.run(t.Context(), args); code != ExitUsage || len(*dialed) != 0 {
			t.Errorf("%v: çıkış %d, bağlantı %d", args, code, len(*dialed))
		}
	}
}
