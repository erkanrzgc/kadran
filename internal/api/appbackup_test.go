package api

import (
	"slices"
	"testing"

	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
	"google.golang.org/protobuf/proto"
)

func TestDailyBackupMountLimit(t *testing.T) {
	spec := &v1.AppSpec{DailyBackup: proto.Bool(true), Volumes: make([]*v1.AppVolume, 16)}
	if validateParts(spec) == nil {
		t.Fatal("16 disk")
	}
	spec.Volumes = spec.Volumes[:15]
	if err := validateParts(spec); err != nil {
		t.Fatal(err)
	}
}

func TestAppBackupRoundTrip(t *testing.T) {
	srv, _ := newDeployServer(t, &fakeExec{})
	spec := testSpec()
	mustCreateApp(t, srv, spec)
	ctx := t.Context()
	for _, value := range []bool{true, false} {
		r, err := srv.UpdateApp(ctx, &v1.UpdateAppRequest{AppId: spec.AppId, DailyBackup: proto.Bool(value)})
		if err != nil || r.GetApp().GetSpec().DailyBackup == nil || r.GetApp().GetSpec().GetDailyBackup() != value {
			t.Fatal(r, err)
		}
	}
	list, err := srv.ListAppBackups(ctx, &v1.ListAppBackupsRequest{AppId: spec.AppId})
	if err != nil || len(list.Backups) != 0 {
		t.Fatal(list, err)
	}
}

func TestBackupReservedNames(t *testing.T) {
	for _, name := range []string{"appbackup", "mysql-appbackup"} {
		if validateNewVolumeNames([]*v1.AppVolume{{Name: name}}) == nil {
			t.Fatal(name)
		}
	}
	for _, name := range []string{"kadran-backup", "kadran-backup-1", "kadran-run", "kadran-files"} {
		spec := &v1.AppSpec{Parts: &v1.AppParts{Items: []*v1.AppPart{{Name: name, Port: 80, Limits: &v1.ResourceLimits{MemoryBytes: 128 << 20, CpuMillis: 500, BlkioWeight: 500}}}}}
		if validateParts(spec) == nil {
			t.Fatal("ayrılmış parça", name)
		}
	}
}

// Silinen uygulamanın yedekleri diskte kalır, kullanıcı bunu bilmelidir.
func TestDeleteNamesTheBackupDisks(t *testing.T) {
	srv, db := newDeployServer(t, &fakeExec{})
	spec := testSpec()
	mustCreateApp(t, srv, spec)
	for _, name := range []string{"20261228T101010Z", "20261229T101010Z"} {
		if _, err := db.SaveAppBackup(t.Context(), spec.AppId, store.AppBackup{Name: name, Kind: "manual", Digests: map[string]string{"appbackup": "x"}}, ""); err != nil {
			t.Fatal(err)
		}
	}
	resp, err := srv.DeleteApp(t.Context(), &v1.DeleteAppRequest{AppId: spec.AppId})
	if err != nil || !slices.Equal(resp.GetVolumesKept(), []string{"appbackup"}) {
		t.Fatal(resp, err)
	}
}
