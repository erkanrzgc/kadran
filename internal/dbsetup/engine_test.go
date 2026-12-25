package dbsetup

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/execclient"
	"github.com/erkanrzgc/kadran/internal/store"
)

// other, yalnız testte olan ikinci servis: Postgres'ten her değeri farklı.
var other = engine{
	name: "second database", product: "Other", command: "kadran other",
	releaseID: "other", jobReleaseID: "otherjob",
	dumpVolume: "otherdump", volumePrefix: "otherdata-", dataMount: "/other",
	dockerfile: "deploy/other/Dockerfile", port: 7000, urlKey: "OTHER_URL",
	minimum: Limits{MemoryBytes: 128 << 20, CPUMillis: 250}, backupAlarm: "other_backup",
	secrets: func() map[string]string {
		s := newSecrets()
		s["OTHER_URL"] = s[store.DatabaseURLKey]
		return s
	},
	probe: func(context.Context, string) (State, string) { return Starting, "other" },
}

// sharedHost, iki servisi aynı uygulamada gösterir: listede komşunun
// konteynerleri de var. fakeHost yalnız Postgres'in sürüm adlarını bildiği
// için ötekininkiler ona çevrilir.
type sharedHost struct {
	*fakeHost
	neighbour *fakeHost
	created   []execclient.CreateReplicaOptions
}

var translated = map[string]string{"other": appdb.ReleaseID, "otherjob": appdb.JobReleaseID}

func (h *sharedHost) ListDatabase(ctx context.Context, appID string) ([]execclient.Replica, error) {
	own, err := h.fakeHost.ListDatabase(ctx, appID)
	if err != nil {
		return nil, err
	}
	for i := range own {
		own[i].ReleaseID = map[string]string{appdb.ReleaseID: "other", appdb.JobReleaseID: "otherjob"}[own[i].ReleaseID]
	}
	for name := range h.neighbour.containers {
		own = append(own, execclient.Replica{AppID: appID, ReleaseID: name})
	}
	return own, nil
}

func (h *sharedHost) CreateReplica(ctx context.Context, o execclient.CreateReplicaOptions) error {
	h.created = append(h.created, o)
	o.ReleaseID = translated[o.ReleaseID]
	return h.fakeHost.CreateReplica(ctx, o)
}

func (h *sharedHost) StartReplica(ctx context.Context, appID, releaseID string, index uint32) error {
	return h.fakeHost.StartReplica(ctx, appID, translated[releaseID], index)
}

func (h *sharedHost) StopRelease(ctx context.Context, appID, releaseID string, grace time.Duration) (uint32, error) {
	return h.fakeHost.StopRelease(ctx, appID, translated[releaseID], grace)
}

func (h *sharedHost) RemoveRelease(ctx context.Context, appID, releaseID string) (uint32, error) {
	return h.fakeHost.RemoveRelease(ctx, appID, translated[releaseID])
}

func (h *sharedHost) ContainerLogs(ctx context.Context, o execclient.LogOptions, sink execclient.LogSink) error {
	o.ReleaseID = translated[o.ReleaseID]
	return h.fakeHost.ContainerLogs(ctx, o, sink)
}

// İki servis aynı uygulamada: kurulum, iş kilidi, yedek ve silme birbirini
// görmez.
func TestTwoServicesInOneApp(t *testing.T) {
	first, second := newFixture(t), newFixture(t)
	first.mustCreate(t)
	host := &sharedHost{fakeHost: second.host, neighbour: first.host}
	second.m.exec, second.m.engine, second.m.probe = host, other, other.probe

	db, err := second.create(t.Context(), Limits{})
	if err != nil {
		t.Fatalf("komşusu varken kurulamadı: %v", err)
	}
	if !strings.HasPrefix(db.DataVolume, "otherdata-") || db.MemoryBytes != 128<<20 || db.CPUMillis != 250 {
		t.Errorf("kayıt Postgres'in değerlerini taşıyor: %+v", db)
	}
	if got := second.host.buildReq; got.GetDockerfilePath() != other.dockerfile || got.GetRelease().GetReleaseId() != "other" {
		t.Errorf("derlenen %v", got)
	}
	if second.steps[0] != "Building the Other image" {
		t.Errorf("adımlar %v", second.steps)
	}
	for i, want := range []struct{ release, volume string }{{"other", db.DataVolume}, {"otherjob", "otherdump"}} {
		o := host.created[i]
		if o.ReleaseID != want.release || o.ContainerPort != 7000 ||
			o.Volumes[0].VolumeName != want.volume || o.Volumes[0].MountPath != "/other" {
			t.Errorf("konteyner %d: %+v", i, o)
		}
	}
	if second.host.graces["db"] != stopGrace || second.host.graces["dbjob"] != jobStopGrace {
		t.Errorf("durdurma süreleri %v", second.host.graces)
	}
	if state, _, err := second.m.Check(t.Context(), db); err != nil || state != Starting {
		t.Errorf("yoklama ötekinin değil: %v %v", state, err)
	}

	// Birinin işi sürerken öteki yedeklenir.
	unlock, err := first.m.jobs.take("blog")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.m.Backup(t.Context(), "blog"); err != nil {
		t.Errorf("komşunun işi yedeği engelledi: %v", err)
	}
	unlock()
	if len(first.host.dumps) != 0 {
		t.Errorf("yedek komşudan alındı: %v", first.host.dumps)
	}

	second.m.now = func() time.Time { return time.Now().Add(time.Hour) }
	if _, err := second.m.Delete(t.Context(), "blog", false); err != nil {
		t.Fatal(err)
	}
	if len(second.host.containers) != 0 || !first.host.containers["db"].running {
		t.Error("silme ötekinin konteynerini bıraktı ya da komşuya dokundu")
	}
	// Kayıt da konteyner de yok; komşunun konteyneri "kayıtsız" sayılmaz.
	if _, err := second.m.Delete(t.Context(), "blog", true); err == nil || !first.host.containers["db"].running {
		t.Errorf("olmayanın silinmesi: %v", err)
	}
}

// Ortak bir ad, iki servisin birbirinin konteynerini ya da diskini kullanması demek.
func TestEnginesShareNoNames(t *testing.T) {
	names := func(e engine) []string {
		return []string{e.name, e.product, e.command, e.releaseID, e.jobReleaseID, e.dumpVolume,
			e.volumePrefix, e.dockerfile, e.urlKey, e.backupAlarm}
	}
	seen := map[string]bool{}
	for _, n := range append(names(postgres), names(other)...) {
		if n == "" || seen[n] {
			t.Errorf("ad boş ya da ortak: %q", n)
		}
		seen[n] = true
	}
	if len(seen) != 20 {
		t.Error(slices.Sorted(maps.Keys(seen)))
	}
}
