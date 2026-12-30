package appbackup

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/execclient"
	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/vault/vaulttest"
)

func TestFreeBackupName(t *testing.T) {
	now := time.Date(2026, 12, 29, 23, 59, 59, 0, time.UTC)
	list := []store.AppBackup{{Name: "20261230T000002Z"}, {Name: "20261230T000000Z"}, {Name: "20261229T235959Z"}}
	if got := freeBackupName(now, list); got != "20261230T000001Z" {
		t.Fatal(got)
	}
	if got := freeBackupName(now, nil); got != list[2].Name {
		t.Fatal(got)
	}
}

func TestDailyState(t *testing.T) {
	at := scheduled("web", time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC))
	for _, tc := range []struct {
		now        time.Time
		kind       string
		age        time.Duration
		due, stale bool
	}{
		{at.Add(-time.Second), "", 0, false, true},
		{at, "manual", 26 * time.Hour, true, false},
		{at, "daily", 26*time.Hour + time.Second, true, true},
		{at, "daily", 0, false, false},
		{at.Add(2 * time.Hour), "", 0, false, true},
	} {
		var list []store.AppBackup
		if tc.kind != "" {
			list = append(list, store.AppBackup{Name: store.DatabaseBackupName(tc.now.Add(-tc.age)), Kind: tc.kind})
		}
		due, last := dailyState("web", tc.now, list)
		if stale := overdue(tc.now, last, time.Time{}, time.Time{}); due != tc.due || stale != tc.stale {
			t.Fatal(tc, due, stale)
		}
	}
}

func TestDailyAlarmWaitsForTheFirstNight(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	old, opened := now.Add(-90*24*time.Hour), now.Add(-time.Minute)
	for name, tc := range map[string]struct {
		last, attempt time.Time
		want          bool
	}{
		"yeni açıldı":               {},
		"eski yedeği var":           {last: old},
		"denendi, yedek çıkmadı":    {last: old, attempt: now, want: true},
		"denemeden sonra yedek var": {last: now, attempt: now},
	} {
		if got := overdue(now, tc.last, opened, tc.attempt); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if !overdue(now.Add(27*time.Hour), time.Time{}, opened, time.Time{}) {
		t.Error("ilk gece atlandı, alarm yok")
	}
}

type measureHost struct {
	backupHost
	free string
}

func (h *measureHost) CreateReplica(_ context.Context, o execclient.CreateReplicaOptions) error {
	h.log = h.open(o.Env["KADRAN_TOKEN"]) + " 1073741824 " + h.free + "\n"
	return nil
}

// 1 GiB'lık diskte yedek 1,5 GiB, geri yükleme 2,5 GiB boş yer ister.
func TestRestoreNeedsRoomForBothCopies(t *testing.T) {
	id := vaulttest.NewIdentity(t)
	h := &measureHost{free: "2147483648"}
	h.open = func(s string) string { _, _, v := vaulttest.Open(t, id, s); return v }
	op := operation{Manager: &Manager{Exec: h, Sealer: vaulttest.Sealer(t, id), SourceCommit: strings.Repeat("b", 40)},
		app: store.App{ID: "blog"}, disks: []owner{{base: "kadran/blog:" + strings.Repeat("a", 40), backup: "appbackup", job: "part-kadran-backup", volumes: []string{"data"}}}}
	if err := op.space(t.Context()); err != nil {
		t.Fatal(err)
	}
	op.chosen.Name = "20261229T101010Z"
	if err := op.space(t.Context()); err == nil {
		t.Fatal("iki kopya sığmadan uygulama durduruluyor")
	}
}

func TestAlwaysRestart(t *testing.T) {
	for _, fail := range []string{"stop", "save", "load", "swap", "verify"} {
		t.Run(fail, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var events []string
			err := offline(ctx, true, func(c context.Context, step string) error {
				events = append(events, step)
				if (step == "start" || step == "verify") && c.Err() != nil {
					t.Fatal("iptal edilen bağlam")
				}
				if step == fail {
					cancel()
					return errors.New("failed")
				}
				return nil
			})
			if err == nil || !slices.Contains(events, "start") {
				t.Fatal(err, events)
			}
		})
	}
}

func TestBackupRestartAfterRollbackFailure(t *testing.T) {
	swap := errors.New("swap")
	undo := errors.New("undo")
	var events []string
	err := offline(t.Context(), true, func(_ context.Context, step string) error {
		events = append(events, step)
		switch step {
		case "swap":
			return swap
		case "undo":
			return undo
		}
		return nil
	})
	if !errors.Is(err, swap) || !errors.Is(err, undo) || !slices.Equal(events, []string{"stop", "save", "load", "swap", "undo", "start"}) {
		t.Fatal(err, events)
	}
}

func TestUnhealthyRestorePutsOldDataBack(t *testing.T) {
	data := "old"
	starts := 0
	err := offline(t.Context(), true, func(_ context.Context, step string) error {
		switch step {
		case "swap":
			data = "new"
		case "verify", "start":
			starts++
			if data == "new" {
				return errors.New("unhealthy")
			}
		case "undo":
			data = "old"
		}
		return nil
	})
	if err == nil || starts != 2 || data != "old" {
		t.Fatal(err, starts, data)
	}
}

func TestCapacityAndSchedule(t *testing.T) {
	if enough(1024, 1024) || !enough(1, 1+512<<20) {
		t.Fatal("boş alan")
	}
	now := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	at := scheduled("app", now)
	if at.Hour() < 3 || at.Hour() >= 5 || scheduled("app", now.Add(time.Hour)) != at {
		t.Fatal(at)
	}
}

type logHost struct {
	Executor
	line string
}

func (h logHost) ContainerLogs(_ context.Context, _ execclient.LogOptions, sink execclient.LogSink) error {
	return sink([]byte(h.line), false)
}

func TestBackupProof(t *testing.T) {
	d := strings.Repeat("a", 64)
	for _, line := range []string{"other 9 " + d + "\n", "token 9 " + d, "token 0 " + d + "\n", "token 9 wrong\n", "token 9 " + d + "\n"} {
		op := operation{Manager: &Manager{Exec: logHost{line: line}}}
		r, err := op.proof(t.Context(), "part-kadran-backup", "token", "save")
		if (err == nil) != (line == "token 9 "+d+"\n") || err == nil && (r.size != 9 || r.value != d) {
			t.Fatal(line, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	op := operation{Manager: &Manager{Exec: logHost{}}}
	if _, err := op.proof(ctx, "part-kadran-backup", "token", "save"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestOwners(t *testing.T) {
	app := store.App{ID: "web", Image: "nginx", Volumes: []store.VolumeMount{{Name: "data"}}}
	sha := "0123456789012345678901234567890123456789"
	o, err := owners(app, sha)
	if err != nil || len(o) != 1 || o[0].base != "kadran/web:"+sha {
		t.Fatal(o, err)
	}
	app.Image = ""
	app.Parts = []store.AppPart{{Name: "sql", Volumes: app.Volumes}}
	app.PartStates = map[string]store.PartState{"sql": {CommitSHA: sha}}
	o, err = owners(app, sha)
	if err != nil || len(o) != 2 || o[1].base != "kadran/web:part-sql-"+sha || o[1].volumes[0] != "sql-data" || o[1].backup != "sql-appbackup" {
		t.Fatal(o, err)
	}
	app.Volumes = make([]store.VolumeMount, 16)
	if _, err := owners(app, sha); err == nil {
		t.Fatal("16 disk")
	}
}

type buildHost struct {
	measureHost
	tags, runs []string
}

func (h *buildHost) ImageBuild(_ context.Context, r *v1.ImageBuildRequest, _ execclient.BuildSink) (string, error) {
	h.tags = append(h.tags, r.Release.ReleaseId)
	return "image", nil
}

func (h *buildHost) StartReplica(_ context.Context, _, release string, _ uint32) error {
	h.runs = append(h.runs, release)
	return nil
}

// Yer ölçümü uygulama çalışırken yapılır; imajların hepsi orada hazırlanmalı.
// Ortak etikette her sahip değişimi, uygulama kapalıyken yeni bir derleme isterdi.
func TestBackupBuildsEveryImageBeforeStopping(t *testing.T) {
	id := vaulttest.NewIdentity(t)
	h := &buildHost{measureHost: measureHost{free: "9999999999999"}}
	h.open = func(s string) string { _, _, v := vaulttest.Open(t, id, s); return v }
	sha := strings.Repeat("a", 40)
	app := store.App{ID: "blog", Volumes: []store.VolumeMount{{Name: "data"}}, Parts: []store.AppPart{{Name: "sql", Volumes: []store.VolumeMount{{Name: "data"}}}},
		PartStates: map[string]store.PartState{"sql": {CommitSHA: sha}}}
	disks, err := owners(app, sha)
	if err != nil {
		t.Fatal(err)
	}
	op := operation{Manager: &Manager{Exec: h, Sealer: vaulttest.Sealer(t, id), SourceCommit: strings.Repeat("b", 40)}, app: app, disks: disks}
	if err := op.space(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := []string{"part-kadran-backup", "part-kadran-backup-1"}
	if !slices.Equal(h.tags, want) {
		t.Fatal(h.tags)
	}
	for _, mode := range []string{"load", "swap", "clean"} {
		if err := op.each(t.Context(), mode); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(h.tags, want) || !slices.Equal(h.runs, slices.Concat(want, want, want, want)) {
		t.Fatal("uygulama kapalıyken derlendi ya da iş yanlış imajla koştu", h.tags, h.runs)
	}
}
