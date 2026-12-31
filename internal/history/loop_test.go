package history

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/proxydrv"
	"github.com/erkanrzgc/kadran/internal/store"
)

type fakeDB struct {
	deps    []store.Deployment
	marks   map[string]int64
	hours   map[string][]store.TrafficHour
	samples []store.HostSample
	pruned  []time.Time
	err     error
}

func (f *fakeDB) ActiveDeployments(context.Context) ([]store.Deployment, error) { return f.deps, f.err }
func (f *fakeDB) TrafficMark(_ context.Context, id string) (int64, error)       { return f.marks[id], nil }
func (f *fakeDB) AddTraffic(_ context.Context, id string, mark int64, hours []store.TrafficHour) error {
	f.marks[id], f.hours[id] = mark, append(f.hours[id], hours...)
	return nil
}
func (f *fakeDB) AddHostSample(_ context.Context, h store.HostSample) error {
	f.samples = append(f.samples, h)
	return nil
}
func (f *fakeDB) PruneHistory(_ context.Context, before time.Time) error {
	f.pruned = append(f.pruned, before)
	return nil
}

type fakeProxy struct {
	reports map[string]*proxydrv.Traffic
	asked   []string
}

func (f *fakeProxy) Traffic(_ context.Context, key string, ips bool) (*proxydrv.Traffic, error) {
	f.asked = append(f.asked, key)
	if ips {
		return nil, errors.New("adres istendi")
	}
	if r := f.reports[key]; r != nil {
		return r, nil
	}
	return nil, errors.New("vekil yok")
}

type fakeAlarms struct{ raised, cleared []string }

func (f *fakeAlarms) Raise(_ context.Context, a store.Alarm) {
	f.raised = append(f.raised, a.ID+"|"+a.Detail)
}
func (f *fakeAlarms) Clear(_ context.Context, id string) { f.cleared = append(f.cleared, id) }

func live(id string) store.Deployment {
	return store.Deployment{AppID: id, Domain: id + ".example.com", AppCreatedAt: time.Unix(1, 0)}
}

func newTestLoop(host func() *kadranv1.HostUsage, deps ...store.Deployment) (*Loop, *fakeDB, *fakeProxy, *fakeAlarms) {
	db := &fakeDB{deps: deps, marks: map[string]int64{}, hours: map[string][]store.TrafficHour{}}
	proxy, alarms := &fakeProxy{reports: map[string]*proxydrv.Traffic{}}, &fakeAlarms{}
	return New(db, proxy, alarms, host), db, proxy, alarms
}

func TestEveryRoutedAppIsAskedByItsOwnKey(t *testing.T) {
	blog, shop, inner := live("blog"), live("shop"), live("inner")
	inner.Domain = ""
	closed := live("closed")
	closed.Pages.Maintenance = true
	l, db, proxy, _ := newTestLoop(nil, blog, shop, inner, closed)
	key := proxydrv.TrafficKey("shop", shop.AppCreatedAt)
	proxy.reports[key] = report(hour + 100)
	db.marks["shop"] = hour + 95
	l.traffic(t.Context(), false)

	// blog okunamadı: shop yine sayılır, blog'un işareti yerinde kalır.
	if want := []string{proxydrv.TrafficKey("blog", blog.AppCreatedAt), key}; !reflect.DeepEqual(proxy.asked, want) {
		t.Errorf("sorulan %v", proxy.asked)
	}
	if want := []store.TrafficHour{{Hour: hour, Requests: 5, Covered: 5}}; !reflect.DeepEqual(db.hours["shop"], want) || db.marks["shop"] != hour+100 {
		t.Errorf("shop %+v, işaret %d", db.hours["shop"], db.marks["shop"])
	}
	if _, wrote := db.marks["blog"]; wrote {
		t.Error("okunamayan uygulama yazıldı")
	}
}

func TestSlowAppRaisesAndClearsItsOwnAlarm(t *testing.T) {
	d := live("blog")
	l, db, proxy, alarms := newTestLoop(nil, d)
	key := proxydrv.TrafficKey("blog", d.AppCreatedAt)
	run := func(p95 int64, minutes int) {
		for range minutes {
			r := report(hour + 100)
			r.P95Micro, r.Timed = p95, 20
			proxy.reports[key] = r
			l.traffic(t.Context(), true)
			l.traffic(t.Context(), false) // ara tur karar vermez
		}
	}
	run(12_400_000, 2)
	if len(alarms.raised) != 0 {
		t.Fatalf("erken: %v", alarms.raised)
	}
	run(12_400_000, 1)
	if len(alarms.raised) != 1 || !strings.HasPrefix(alarms.raised[0], "app_slow:blog|") || !strings.Contains(alarms.raised[0], "12 s") {
		t.Fatalf("%v", alarms.raised)
	}
	run(50_000, 5)
	if !reflect.DeepEqual(alarms.cleared, []string{"app_slow:blog"}) {
		t.Errorf("%v", alarms.cleared)
	}
	// Yayından kalkan uygulamanın dizisi unutulur, açık alarmı kapanır.
	run(12_400_000, 3)
	db.deps, alarms.cleared = nil, nil
	l.traffic(t.Context(), true)
	if len(l.slow) != 0 || !reflect.DeepEqual(alarms.cleared, []string{"app_slow:blog"}) {
		t.Errorf("dizi %v, kapanan %v", l.slow, alarms.cleared)
	}
}

func usage(total, idle, rx uint64) *kadranv1.HostUsage {
	mem, free := uint64(1000), uint64(400)
	return &kadranv1.HostUsage{CpuTotalTicks: &total, CpuIdleTicks: &idle, NetRxBytes: &rx, MemoryTotalBytes: &mem, MemoryAvailableBytes: &free}
}

func TestHostRatesNeedTwoCloseReadings(t *testing.T) {
	var next *kadranv1.HostUsage
	now := time.Unix(hour, 0)
	l, db, _, _ := newTestLoop(func() *kadranv1.HostUsage { return next })
	l.now = func() time.Time { return now }
	read := func(after time.Duration, u *kadranv1.HostUsage) store.HostSample {
		now, next = now.Add(after), u
		l.host(t.Context())
		return db.samples[len(db.samples)-1]
	}
	if s := read(0, usage(1000, 900, 5000)); s.CPUPermille != nil || s.RxRate != nil || *s.MemoryUsed != 600 || s.DiskUsed != nil || s.TxRate != nil {
		t.Errorf("ilk ölçüm %+v", s)
	}
	if s := read(300*time.Second, usage(2000, 1650, 35_000)); *s.CPUPermille != 250 || *s.RxRate != 100 {
		t.Errorf("ikinci ölçüm: işlemci %d, ağ %d", *s.CPUPermille, *s.RxRate)
	}
	// Yeniden başlayan sunucunun sayaçları küçülür: boşluk, sıfır değil.
	if s := read(300*time.Second, usage(100, 50, 10)); s.CPUPermille != nil || s.RxRate != nil {
		t.Errorf("yeniden başlatma %+v", s)
	}
	if s := read(time.Hour, usage(9000, 50, 99_999)); s.CPUPermille != nil || s.RxRate != nil {
		t.Errorf("uzun aradan sonra %+v", s)
	}
}

func TestRunMeasuresPrunesAndBeats(t *testing.T) {
	l, db, _, _ := newTestLoop(func() *kadranv1.HostUsage { return usage(1, 1, 1) }, live("blog"))
	now := time.Unix(hour, 0)
	l.now = func() time.Time { return now }
	for range 21 { // 0'dan 10 dakikaya
		l.tick(t.Context())
		now = now.Add(Interval)
	}
	if len(db.samples) != 3 {
		t.Errorf("%d ölçüm, 3 bekleniyordu", len(db.samples))
	}
	if len(db.pruned) != 1 || !db.pruned[0].Equal(time.Unix(hour, 0).Add(-Keep)) {
		t.Errorf("budama %v", db.pruned)
	}
	now = now.Add(24 * time.Hour)
	if l.tick(t.Context()); len(db.pruned) != 2 {
		t.Error("ertesi gün budanmadı")
	}
	ctx, cancel := context.WithCancel(t.Context())
	beats := 0
	l.Run(ctx, func() { beats++; cancel() })
	if beats != 1 {
		t.Errorf("%d vuruş", beats)
	}
}
