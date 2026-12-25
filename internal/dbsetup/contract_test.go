package dbsetup

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

var updateContract = flag.Bool("update-contract", false, "testdata altındaki sözleşme dökümünü yeniden yaz")

// contractHost, yürütücüye giden her çağrıyı bütün alanlarıyla yazar.
type contractHost struct {
	*fakeHost
	lines []string
}

func (h *contractHost) add(format string, args ...any) {
	h.lines = append(h.lines, fmt.Sprintf(format, args...))
}

func (h *contractHost) ImageBuild(
	ctx context.Context, req *kadranv1.ImageBuildRequest, sink execclient.BuildSink,
) (string, error) {
	s := req.GetSource()
	h.add("  build %s/%s %s/%s/%s@%s %s", req.GetRelease().GetAppId(), req.GetRelease().GetReleaseId(),
		s.GetHost(), s.GetOwner(), s.GetRepo(), s.GetCommitSha()[:4], req.GetDockerfilePath())
	return h.fakeHost.ImageBuild(ctx, req, sink)
}

func (h *contractHost) CreateReplica(ctx context.Context, o execclient.CreateReplicaOptions) error {
	c := &fakeContainer{opts: o}
	env := make([]string, 0, len(o.Env))
	for _, name := range slices.Sorted(maps.Keys(o.Env)) {
		if value := h.open(c, name); name == envMode || name == envBackupName || name == envKeepBackup {
			name += "=" + value
		}
		env = append(env, name)
	}
	v := o.Volumes[0]
	h.add("  create %s/%s@%s port %d, %+v, %d disk: %s at %s read-only %t",
		o.AppID, o.ReleaseID, o.CommitSHA[:4], o.ContainerPort, o.Limits, len(o.Volumes), v.VolumeName, v.MountPath, v.ReadOnly)
	h.add("    env %s", strings.Join(env, " "))
	return h.fakeHost.CreateReplica(ctx, o)
}

func (h *contractHost) StartReplica(ctx context.Context, appID, releaseID string, index uint32) error {
	h.add("  start %s/%s/%d", appID, releaseID, index)
	return h.fakeHost.StartReplica(ctx, appID, releaseID, index)
}

func (h *contractHost) StopRelease(ctx context.Context, appID, releaseID string, grace time.Duration) (uint32, error) {
	h.add("  stop %s/%s %s", appID, releaseID, grace)
	return h.fakeHost.StopRelease(ctx, appID, releaseID, grace)
}

func (h *contractHost) RemoveRelease(ctx context.Context, appID, releaseID string) (uint32, error) {
	h.add("  remove %s/%s", appID, releaseID)
	return h.fakeHost.RemoveRelease(ctx, appID, releaseID)
}

func (h *contractHost) ContainerLogs(ctx context.Context, o execclient.LogOptions, sink execclient.LogSink) error {
	h.add("  logs %s/%s tail %d follow %t", o.AppID, o.ReleaseID, o.TailLines, o.Follow)
	return h.fakeHost.ContainerLogs(ctx, o, sink)
}

var randomVolume = regexp.MustCompile(`pgdata-[0-9a-f]{16}`)

// alarmLines, açılan alarmı metniyle yazar.
type alarmLines struct{ h *contractHost }

func (a alarmLines) Raise(_ context.Context, al store.Alarm) {
	a.h.add("  alarm %s | %s | %s | %v | %s", al.ID, al.Kind, al.Target, al.Severity, al.Detail)
}

func (a alarmLines) Clear(_ context.Context, id string) { a.h.add("  kapandı %s", id) }

// TestPostgresContract, kurulu veritabanlarının dayandığı çağrıları ve
// kullanıcının gördüğü metinleri sabitler (K-172). Ortak kod değişirken döküm
// değişmemeli: v0.17.0 ile kurulan veritabanı eski imajının giriş betiğiyle
// çalışıyor. Döküm ancak bilerek değiştirilir: -update-contract.
func TestPostgresContract(t *testing.T) {
	var out strings.Builder
	// run, adımı koşturur ve çağrılarını, metinlerini, sonucunu yazar.
	run := func(f *fixture, h *contractHost, title string, step func(p Progress) error) {
		h.lines = nil
		err := step(Progress{Step: func(s string) error { h.add("  > %s", s); return nil }})
		fmt.Fprintf(&out, "%s\n%s\n  = %v\n", title, strings.Join(h.lines, "\n"), err)
	}
	fresh := func(t *testing.T) (*fixture, *contractHost) {
		f := newFixture(t)
		h := &contractHost{fakeHost: f.host}
		f.m.exec = h
		now := time.Date(2026, 12, 25, 22, 30, 0, 0, time.UTC)
		f.m.now = func() time.Time { now = now.Add(time.Hour); return now }
		return f, h
	}
	ctx := t.Context()
	create := func(f *fixture, l Limits) func(Progress) error {
		return func(p Progress) error { _, err := f.m.Create(ctx, "blog", l, p); return err }
	}
	remove := func(f *fixture, skip bool) func(Progress) error {
		return func(Progress) error { _, err := f.m.Delete(ctx, "blog", skip); return err }
	}
	backup := func(f *fixture) func(Progress) error {
		return func(Progress) error { _, err := f.m.Backup(ctx, "blog"); return err }
	}
	restore := func(f *fixture, name string) func(Progress) error {
		return func(p Progress) error { _, err := f.m.Restore(ctx, "blog", name, p); return err }
	}
	upgrade := func(f *fixture) func(Progress) error {
		return func(p Progress) error { _, err := f.m.Upgrade(ctx, "blog", p); return err }
	}
	silent := func(string) []logFrame { return nil }

	f, h := fresh(t)
	run(f, h, "kurulum", create(f, Limits{}))
	run(f, h, "ikinci kurulum", create(f, Limits{}))
	run(f, h, "yedek", backup(f))
	run(f, h, "geri yükleme", restore(f, f.host.dumps[0]))
	run(f, h, "olmayan yedek", restore(f, "20200101T000000Z"))
	run(f, h, "aynı sürüme yükseltme", upgrade(f))
	db, err := f.store.Postgres().GetDatabase(ctx, "blog")
	if err != nil {
		t.Fatal(err)
	}
	f.m.commit = strings.Repeat("d", 40)
	f.host.brokenCommit = f.m.commit
	run(f, h, "açılmayan sürüme yükseltme", upgrade(f))
	f.host.brokenCommit = ""
	run(f, h, "yükseltme", upgrade(f))
	f.host.containers["db"].running = false
	revive := func(Progress) error { _, err := f.m.Revive(ctx, db); return err }
	run(f, h, "durmuşu başlatma", revive)
	run(f, h, "çalışanı başlatma", revive)
	delete(f.host.containers, "db")
	run(f, h, "kaybolanı kurma", revive)
	f.host.jobOutput = silent
	run(f, h, "düşen yedek", backup(f))
	run(f, h, "yedeksiz silinemez", remove(f, false))
	run(f, h, "düşen yüklemede geri yükleme", restore(f, f.host.dumps[0]))
	run(f, h, "girişi bozuk yükseltme", upgrade(f))
	f.host.jobOutput = nil
	unlock, err := f.m.jobs.take("blog")
	if err != nil {
		t.Fatal(err)
	}
	run(f, h, "meşgul", backup(f))
	unlock()
	run(f, h, "silme", remove(f, false))
	run(f, h, "olmayanı silme", remove(f, false))
	run(f, h, "olmayanı yedekleme", backup(f))

	f, h = fresh(t)
	f.host.brokenLogin = true
	run(f, h, "girişsiz kurulum", create(f, Limits{}))
	run(f, h, "kotayla sürdürme", create(f, Limits{MemoryBytes: 1 << 30}))
	run(f, h, "hazır olmayanı yedekleme", backup(f))
	run(f, h, "hazır olmayanı yükseltme", upgrade(f))
	run(f, h, "hazır olmayanı geri yükleme", restore(f, "20261225T223000Z"))
	if err := f.store.Postgres().BeginDatabaseDelete(ctx, "blog"); err != nil {
		t.Fatal(err)
	}
	run(f, h, "silinirken kurulum", create(f, Limits{}))

	refused := func(title string, l Limits, spoil func(*fixture)) {
		f, h := fresh(t)
		spoil(f)
		run(f, h, title, create(f, l))
	}
	refused("az bellek", Limits{MemoryBytes: 1 << 20}, func(*fixture) {})
	refused("az işlemci", Limits{CPUMillis: 1}, func(*fixture) {})
	refused("çok işlemci", Limits{CPUMillis: 9000}, func(*fixture) {})
	refused("boş bellek yok", Limits{}, func(f *fixture) { f.free = 1 << 20 })
	refused("bellek okunamadı", Limits{}, func(f *fixture) { f.free = 0 })
	refused("commit bilinmiyor", Limits{}, func(f *fixture) { f.m.commit = "" })
	refused("derlenemedi", Limits{}, func(f *fixture) { f.host.buildErr = errBroken })
	refused("imaj kimliği yok", Limits{}, func(f *fixture) { f.host.imageID = "" })
	refused("kayıtsız konteyner", Limits{}, func(f *fixture) { f.host.containers["db"] = &fakeContainer{} })

	f, h = fresh(t)
	run(f, h, "gece yedeği için kurulum", create(f, Limits{}))
	run(f, h, "gece alarmı", func(Progress) error {
		n := NewNightly(f.m, alarmLines{h})
		n.raise(ctx, "blog")
		n.backup(ctx, "blog")
		return nil
	})
	f.m.commit = newCommit
	delete(f.host.containers, "db")
	run(f, h, "konteyneri kaybolanı yükseltme", upgrade(f))
	f.m.commit = strings.Repeat("9", 40)
	checks := 0
	f.host.brokenMode, f.host.brokenOutput = modeCheck, func(token string) []logFrame {
		if checks++; checks > 1 {
			return nil
		}
		return []logFrame{{data: token + "\n"}}
	}
	run(f, h, "geri de dönülemeyen yükseltme", upgrade(f))

	refused("DATABASE_URL var", Limits{}, func(f *fixture) {
		if _, err := f.store.UpdateApp(ctx, "blog", store.AppUpdate{Env: map[string]string{"DATABASE_URL": "x"}}); err != nil {
			t.Fatal(err)
		}
	})
	refused("commit uygulamanın", Limits{}, func(f *fixture) {
		if _, err := f.store.StartRelease(ctx, "blog", testCommit); err != nil {
			t.Fatal(err)
		}
	})
	refused("derleme izni yok", Limits{}, func(f *fixture) {
		f.host.buildErr = status.Error(codes.InvalidArgument, "izin yok")
	})
	f, h = fresh(t)
	f.addApp(t, "eski", "someone", "eski", store.VolumeMount{Name: "pgdump", MountPath: "/d"})
	run(f, h, "ayrılmış disk", func(p Progress) error { _, err := f.m.Create(ctx, "eski", Limits{}, p); return err })

	got := randomVolume.ReplaceAllString(out.String(), "pgdata-RASTGELE")
	const golden = "testdata/postgres.txt"
	if *updateContract {
		if err := os.WriteFile(golden, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	for i, line := range strings.Split(got, "\n") {
		if i >= len(want) || line != want[i] {
			t.Fatalf("%s:%d değişti: şimdi %q", golden, i+1, line)
		}
	}
	if n := strings.Count(got, "\n") + 1; n != len(want) {
		t.Fatalf("dökümde %d satır, %d bekleniyordu", n, len(want))
	}
}
