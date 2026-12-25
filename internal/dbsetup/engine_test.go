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
	records: (*store.Store).Postgres,
	probe:   func(_ context.Context, addr string) (State, string) { return Starting, addr },
}

// sharedHost, iki servisi aynı uygulamada gösterir: listede komşunun
// konteynerleri de var. fakeHost yalnız Postgres'in sürüm adlarını bildiği
// için ötekininkiler ona çevrilir.
type sharedHost struct {
	*fakeHost
	engine    engine
	neighbour *fakeHost
	created   []execclient.CreateReplicaOptions
	// onCreate, konteyner kurulmadan hemen önce çağrılır.
	onCreate func(releaseID, volume string)
}

func (h *sharedHost) translated(releaseID string) string {
	switch releaseID {
	case h.engine.releaseID:
		return appdb.ReleaseID
	case h.engine.jobReleaseID:
		return appdb.JobReleaseID
	}
	h.t.Errorf("komşunun konteynerine dokunuldu: %s", releaseID)
	return releaseID
}

func (h *sharedHost) ListDatabase(ctx context.Context, appID string) ([]execclient.Replica, error) {
	own, err := h.fakeHost.ListDatabase(ctx, appID)
	if err != nil {
		return nil, err
	}
	for i := range own {
		own[i].ReleaseID = map[string]string{appdb.ReleaseID: h.engine.releaseID, appdb.JobReleaseID: h.engine.jobReleaseID}[own[i].ReleaseID]
	}
	for name := range h.neighbour.containers {
		own = append(own, execclient.Replica{AppID: appID, ReleaseID: name})
	}
	return own, nil
}

func (h *sharedHost) CreateReplica(ctx context.Context, o execclient.CreateReplicaOptions) error {
	h.created = append(h.created, o)
	if h.onCreate != nil {
		h.onCreate(o.ReleaseID, o.Volumes[0].VolumeName)
	}
	o.ReleaseID = h.translated(o.ReleaseID)
	return h.fakeHost.CreateReplica(ctx, o)
}

func (h *sharedHost) StartReplica(ctx context.Context, appID, releaseID string, index uint32) error {
	return h.fakeHost.StartReplica(ctx, appID, h.translated(releaseID), index)
}

func (h *sharedHost) StopRelease(ctx context.Context, appID, releaseID string, grace time.Duration) (uint32, error) {
	return h.fakeHost.StopRelease(ctx, appID, h.translated(releaseID), grace)
}

func (h *sharedHost) RemoveRelease(ctx context.Context, appID, releaseID string) (uint32, error) {
	return h.fakeHost.RemoveRelease(ctx, appID, h.translated(releaseID))
}

func (h *sharedHost) ContainerLogs(ctx context.Context, o execclient.LogOptions, sink execclient.LogSink) error {
	o.ReleaseID = h.translated(o.ReleaseID)
	return h.fakeHost.ContainerLogs(ctx, o, sink)
}

// İki servis aynı uygulamada: kurulum, iş kilidi, yedek ve silme birbirini
// görmez.
func TestTwoServicesInOneApp(t *testing.T) {
	first, second := newFixture(t), newFixture(t)
	first.mustCreate(t)
	host := &sharedHost{engine: other, fakeHost: second.host, neighbour: first.host}
	var err error
	second.m, err = newManager(Options{
		Store: second.store, Executor: host, Sealer: second.m.sealer, SourceCommit: testCommit, Memory: second.m.memory,
	}, other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.store.UpdateApp(t.Context(), "blog", store.AppUpdate{Env: map[string]string{"OTHER_URL": "x"}}); err != nil {
		t.Fatal(err)
	}
	_, err = second.create(t.Context(), Limits{})
	wantRefusal(t, err, "-env-rm OTHER_URL")
	if _, err := second.store.UpdateApp(t.Context(), "blog", store.AppUpdate{EnvRemove: []string{"OTHER_URL"}}); err != nil {
		t.Fatal(err)
	}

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
	if len(host.created) != 2 || host.created[0].ReleaseID != "other" || host.created[1].ReleaseID != "otherjob" {
		t.Errorf("konteynerler %+v", host.created)
	}
	if second.host.graces["db"] != stopGrace || second.host.graces["dbjob"] != jobStopGrace {
		t.Errorf("durdurma süreleri %v", second.host.graces)
	}
	if state, addr, err := second.m.Check(t.Context(), db); err != nil || state != Starting || addr != "172.18.0.2:7000" {
		t.Errorf("yoklama ötekinin değil: %v %v %v", state, addr, err)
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
	if unlock, err = second.m.jobs.take("blog"); err != nil {
		t.Fatal(err)
	}
	_, err = second.m.Backup(t.Context(), "blog")
	wantRefusal(t, err, "on the second database of blog")
	unlock()
	if len(first.host.dumps) != 0 {
		t.Errorf("yedek komşudan alındı: %v", first.host.dumps)
	}

	// Durmuş, kaybolmuş ve eski sürümdeki servis de kendi adlarıyla onarılır.
	second.host.containers["db"].running = false
	if recreated, err := second.m.Revive(t.Context(), db); err != nil || recreated || !second.host.containers["db"].running {
		t.Errorf("durmuş servis: %v %v", recreated, err)
	}
	delete(second.host.containers, "db")
	if recreated, err := second.m.Revive(t.Context(), db); err != nil || !recreated {
		t.Errorf("kaybolan servis: %v %v", recreated, err)
	}
	second.m.commit = newCommit
	second.m.now = func() time.Time { return time.Now().Add(time.Minute) }
	second.steps = nil
	if _, err := second.upgrade(t.Context()); err != nil {
		t.Errorf("yükseltme: %v", err)
	}
	if got := strings.Join(second.steps, "; "); strings.Contains(got, "Postgres") || !strings.Contains(got, "Restarting the second database") {
		t.Errorf("yükseltme adımları %s", got)
	}
	for i, o := range host.created {
		want := map[string]string{"other": db.DataVolume, "otherjob": "otherdump"}[o.ReleaseID]
		if want == "" || o.ContainerPort != 7000 || o.Volumes[0].VolumeName != want || o.Volumes[0].MountPath != "/other" {
			t.Errorf("konteyner %d: %+v", i, o)
		}
	}

	h := &contractHost{}
	n := NewNightly(second.m, alarmLines{h})
	n.raise(t.Context(), "blog")
	second.m.now = func() time.Time { return time.Now().Add(30 * time.Minute) }
	n.backup(t.Context(), "blog")
	if len(h.lines) != 2 || !strings.HasPrefix(h.lines[0], "  alarm other_backup:blog | other_backup | ") ||
		!strings.HasSuffix(h.lines[0], "this app's second database is failing or overdue — see the backups there are with: kadran other backups blog") ||
		h.lines[1] != "  kapandı other_backup:blog" {
		t.Errorf("alarmlar %q", h.lines)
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
	for _, n := range slices.Concat(names(postgres), names(redis), names(other)) {
		if n == "" || seen[n] {
			t.Errorf("ad boş ya da ortak: %q", n)
		}
		seen[n] = true
	}
	if len(seen) != 30 {
		t.Error(slices.Sorted(maps.Keys(seen)))
	}
}
