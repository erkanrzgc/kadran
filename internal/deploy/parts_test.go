package deploy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

// partHost, yan servis konteynerlerini bellekte tutan sahte yürütücü.
// `fail`, "create part-sql/1" gibi bir adımı düşürür.
type partHost struct {
	commit   string // son kurulan konteynerin imaj etiketi
	replicas []execclient.Replica
	steps    []string
	volumes  []string
	fail     map[string]error

	stopsAtOnce bool
	lostNetwork bool // konteyner silinene kadar hiç başlamaz
}

func (h *partHost) step(name, id string, i uint32) error {
	s := fmt.Sprintf("%s %s/%d", name, id, i)
	h.steps = append(h.steps, s)
	return h.fail[s]
}

func (h *partHost) set(id string, i uint32, state kadranv1.ContainerState, ip string) {
	for n, r := range h.replicas {
		if r.ReleaseID == id && r.Index == i {
			h.replicas[n].State, h.replicas[n].IPAddress = state, ip
		}
	}
}

func (h *partHost) EnsureNetwork(context.Context, string) (string, error) {
	return "kadran-blog", h.fail["network"]
}

func (h *partHost) ListParts(context.Context, string) ([]execclient.Replica, error) {
	return slices.Clone(h.replicas), h.fail["list"]
}

func (h *partHost) CreateReplica(_ context.Context, o execclient.CreateReplicaOptions) error {
	if err := h.step("create", o.ReleaseID, o.Index); err != nil {
		return err
	}
	for _, v := range o.Volumes {
		h.volumes = append(h.volumes, v.VolumeName)
	}
	h.commit = o.CommitSHA
	h.replicas = append(h.replicas, execclient.Replica{AppID: o.AppID, ReleaseID: o.ReleaseID, Index: o.Index})
	return nil
}

func (h *partHost) StartReplica(_ context.Context, _, id string, i uint32) error {
	if err := h.step("start", id, i); err != nil {
		return err
	}
	if h.lostNetwork {
		return errNetworkGone
	}
	if h.stopsAtOnce {
		h.set(id, i, kadranv1.ContainerState_CONTAINER_STATE_EXITED, "")
		return nil
	}
	h.set(id, i, kadranv1.ContainerState_CONTAINER_STATE_RUNNING, "127.0.0.1")
	return nil
}

func (h *partHost) StopReplica(_ context.Context, _, id string, i uint32, _ time.Duration) (uint32, error) {
	h.set(id, i, kadranv1.ContainerState_CONTAINER_STATE_EXITED, "")
	return 0, h.step("stop", id, i)
}

func (h *partHost) RemoveReplica(_ context.Context, _, id string, i uint32) error {
	h.lostNetwork = false
	h.replicas = slices.DeleteFunc(h.replicas, func(r execclient.Replica) bool { return r.ReleaseID == id && r.Index == i })
	return h.step("remove", id, i)
}

func newParts(t *testing.T) (Parts, *partHost) {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "kadran.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	addr, err := netip.ParseAddrPort(l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateApp(t.Context(), store.App{
		ID: "blog", GitHost: "github.com", GitOwner: "ben", GitRepo: "blog", GitBranch: "main", ContainerPort: 80, Replicas: 1, MemoryBytes: 64 << 20, CPUMillis: 100, BlkioWeight: 500,
		Parts: []store.AppPart{{Name: "sql", DockerfilePath: "sql.Dockerfile", Port: uint32(addr.Port()),
			Volumes: []store.VolumeMount{{Name: "data", MountPath: "/data"}}}},
	}); err != nil {
		t.Fatal(err)
	}
	host := &partHost{fail: map[string]error{}}
	return Parts{Exec: host, Store: db}, host
}

// apply, uygulamayı kayıttan okuyup yan servisi verilen imajla kurar.
func apply(t *testing.T, m Parts, h *partHost, image string) (store.PartState, error) {
	t.Helper()
	h.steps = nil
	app, err := m.Store.GetApp(t.Context(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	failed := m.Apply(t.Context(), app, strings.Repeat("a", 40), map[string]string{"sql": image})
	if app, err = m.Store.GetApp(t.Context(), "blog"); err != nil {
		t.Fatal(err)
	}
	return app.PartStates["sql"], failed
}

func TestPartIsReplacedAndThenLeftAlone(t *testing.T) {
	m, h := newParts(t)
	for _, c := range []struct {
		image, steps string
		index        uint32
	}{
		{"one", "create part-sql/0,start part-sql/0", 0},
		{"one", "", 0},
		{"two", "stop part-sql/0,create part-sql/1,start part-sql/1,remove part-sql/0", 1},
		{"three", "stop part-sql/1,create part-sql/0,start part-sql/0,remove part-sql/1", 0},
	} {
		state, err := apply(t, m, h, c.image)
		if got := strings.Join(h.steps, ","); err != nil || got != c.steps || state.Index != c.index || state.Hash == "" {
			t.Errorf("%s: %q %+v %v", c.image, got, state, err)
		}
	}
}

// Yan servisin "data" diski uygulamanın "data" diskiyle aynı olmamalı.
func TestPartVolumesCarryThePartName(t *testing.T) {
	m, h := newParts(t)
	if _, err := apply(t, m, h, "one"); err != nil || !slices.Equal(h.volumes, []string{"sql-data"}) {
		t.Errorf("%v %v", h.volumes, err)
	}
}

// Yeni kopya açılamazsa eskisi yeniden çalışır ve kayıt değişmez.
func TestFailedPartUpdateBringsTheOldOneBack(t *testing.T) {
	for _, step := range []string{"create part-sql/1", "start part-sql/1"} {
		m, h := newParts(t)
		before, err := apply(t, m, h, "one")
		if err != nil {
			t.Fatal(err)
		}
		h.fail[step] = errors.New("port in use")
		after, err := apply(t, m, h, "two")
		if err == nil || !reflect.DeepEqual(after, before) {
			t.Errorf("%s: %+v %v", step, after, err)
		}
		if len(h.replicas) != 1 || h.replicas[0].Index != 0 || !h.replicas[0].Running() {
			t.Errorf("%s: %+v", step, h.replicas)
		}
	}
}

func TestPartThatStopsIsNotReady(t *testing.T) {
	m, h := newParts(t)
	h.replicas = []execclient.Replica{{ReleaseID: "part-sql", Index: 0}}
	err := m.await(t.Context(), store.App{ID: "blog"}, store.AppPart{Name: "sql", Port: 1}, 0)
	if err == nil || !strings.Contains(err.Error(), "stopped before becoming ready") {
		t.Error(err)
	}
}

// Kullanıcı neyin düştüğünü görebilmeli: "cannot create part" bir şey söylemiyordu.
func TestPartErrorsKeepTheReason(t *testing.T) {
	for _, step := range []string{"network", "list", "create part-sql/0", "start part-sql/0"} {
		m, h := newParts(t)
		h.fail[step] = errors.New("no space left on device")
		if _, err := apply(t, m, h, "one"); err == nil || !strings.Contains(err.Error(), "no space left on device") {
			t.Errorf("%s: %v", step, err)
		}
		app, err := m.Store.GetApp(t.Context(), "blog")
		if err != nil {
			t.Fatal(err)
		}
		app.PartStates = map[string]store.PartState{"sql": {Hash: "h"}}
		if err := m.StartPart(t.Context(), app, app.Parts[0]); err == nil || !strings.Contains(err.Error(), "no space left on device") {
			t.Errorf("start, %s: %v", step, err)
		}
	}
}

func (h *partHost) ContainerLogs(_ context.Context, o execclient.LogOptions, sink execclient.LogSink) error {
	return sink([]byte(fmt.Sprintf("%s/%d last %d", o.ReleaseID, o.Replica, o.TailLines)), true)
}

// Açılamayan yan servis kaldırılıyor; neden durduğu yalnız burada görülebilir.
func TestFailedPartCarriesItsLastOutput(t *testing.T) {
	m, h := newParts(t)
	h.stopsAtOnce = true
	_, err := apply(t, m, h, "one")
	var gate GateError
	if !errors.As(err, &gate) || string(gate.Output) != "part-sql/0 last 40" {
		t.Errorf("%q %v", gate.Output, err)
	}
	if strings.Contains(err.Error(), "last 40") {
		t.Error("container output leaked into the error text")
	}
}

// loggedLife, son satırlarını veren sahte yaşam döngüsü.
type loggedLife struct{ *fakeLifecycle }

func (loggedLife) ContainerLogs(_ context.Context, o execclient.LogOptions, sink execclient.LogSink) error {
	_ = sink([]byte(strings.Repeat("x", lastOutputBytes)), false)
	_ = sink([]byte(o.ReleaseID+": missing APP_KEY"), true)
	return errors.New("stream broken")
}

func TestLastOutputIsBoundedAndSurvivesABrokenStream(t *testing.T) {
	out := lastOutput(t.Context(), loggedLife{}, "blog", "r2", 0)
	if len(out) != lastOutputBytes || !strings.HasSuffix(string(out), "r2: missing APP_KEY") {
		t.Errorf("%d bytes, ends with %q", len(out), out[max(0, len(out)-30):])
	}
	if lastOutput(t.Context(), struct{}{}, "blog", "r2", 0) != nil {
		t.Error("output without a log source")
	}
}

func TestFailedGateCarriesTheLastOutput(t *testing.T) {
	life := &fakeLifecycle{}
	h := newHarness(t, life, true)
	h.rollout.lifecycle = loggedLife{life}
	err := h.rollout.Run(t.Context(), testApplication(), store.Release{ID: relNew, CommitSHA: strings.Repeat("a", 40)})
	var gate GateError
	if !errors.As(err, &gate) || !strings.HasSuffix(string(gate.Output), "missing APP_KEY") || strings.Contains(err.Error(), "APP_KEY") {
		t.Errorf("%v", err)
	}
}

func TestServiceRemovalRetriesWithCause(t *testing.T) {
	m, h := newParts(t)
	if _, err := apply(t, m, h, "one"); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	app, err := m.Store.UpdateApp(ctx, "blog", store.AppUpdate{RemovePart: "sql"})
	if err != nil {
		t.Fatal(err)
	}
	cause := errors.New("socket closed")
	h.fail["list"] = cause
	if err := m.RemoveRetired(ctx, app); !errors.Is(err, cause) {
		t.Fatalf("neden kayıp: %v", err)
	}
	delete(h.fail, "list")
	app, err = m.Store.GetApp(ctx, "blog")
	if err != nil || len(app.PartStates) != 1 {
		t.Fatalf("yeniden deneme: %v", err)
	}
	if err := m.RemoveRetired(ctx, app); err != nil || len(h.replicas) != 0 {
		t.Fatalf("kaldırma: %v", err)
	}
	app, err = m.Store.GetApp(ctx, "blog")
	if err != nil || len(app.PartStates) != 0 {
		t.Fatalf("durum: %v", err)
	}
}

func TestServiceHashUsesPinnedCommit(t *testing.T) {
	p := store.AppPart{Name: "sql", Source: &store.PartSource{CommitSHA: strings.Repeat("a", 40)}}
	hash := func(image string) string {
		h, err := partHash(p, image)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	first := hash("one")
	if first != hash("two") {
		t.Fatal("aynı commit yeniden başlatılıyor")
	}
	p.Source.CommitSHA = strings.Repeat("b", 40)
	if first == hash("one") {
		t.Fatal("servisin değişimi görülmedi")
	}
}

// Servis kendi commit'inin etiketini taşır. Uygulamanınkini alsaydı her
// dağıtım ve yedek var olmayan bir imajı arardı.
func TestServiceRunsItsOwnImage(t *testing.T) {
	m, h := newParts(t)
	app, err := m.Store.GetApp(t.Context(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	own := strings.Repeat("c", 40)
	app.Parts[0].Source = &store.PartSource{GitOwner: "ben", GitRepo: "servis", CommitSHA: own}
	if err := m.Apply(t.Context(), app, strings.Repeat("a", 40), map[string]string{"sql": "one"}); err != nil {
		t.Fatal(err)
	}
	if app, err = m.Store.GetApp(t.Context(), "blog"); err != nil || h.commit != own || app.PartStates["sql"].CommitSHA != own {
		t.Fatalf("konteyner %q, kayıt %q, hata %v", h.commit, app.PartStates["sql"].CommitSHA, err)
	}
}

func TestPartWithoutItsNetworkIsRebuilt(t *testing.T) {
	m, h := newParts(t)
	state, err := apply(t, m, h, "one")
	if err != nil {
		t.Fatal(err)
	}
	app, err := m.Store.GetApp(t.Context(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	h.set("part-sql", state.Index, kadranv1.ContainerState_CONTAINER_STATE_EXITED, "")
	h.steps, h.volumes, h.lostNetwork = nil, nil, true
	if err := m.StartPart(t.Context(), app, app.Parts[0]); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(h.steps, ","); got != "start part-sql/0,stop part-sql/0,remove part-sql/0,create part-sql/0,start part-sql/0" {
		t.Errorf("adımlar %q", got)
	}
	// Veri diski aynı diskle yeniden bağlanır.
	if !slices.Equal(h.volumes, []string{"sql-data"}) {
		t.Errorf("diskler %v", h.volumes)
	}
}
