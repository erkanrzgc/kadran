// Package history, trafiğin ve sunucu kaynaklarının geçmişini tutar (K-218) ve
// ziyaretçiyi bekleten uygulamayı bildirir (K-219).
package history

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/erkanrzgc/kadran/internal/alarm"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/proxydrv"
	"github.com/erkanrzgc/kadran/internal/store"
)

const (
	// Interval, vekilin tuttuğu 60 saniyenin yarısı: geciken bir tur saniye
	// kaybettirmez.
	Interval = 30 * time.Second
	// SampleInterval, iki kaynak ölçümü arası.
	SampleInterval = 5 * time.Minute
	// Keep, geçmişin saklandığı süre.
	Keep = 30 * 24 * time.Hour

	readTimeout = 5 * time.Second
	pruneEvery  = 24 * time.Hour
)

type Database interface {
	ActiveDeployments(context.Context) ([]store.Deployment, error)
	TrafficMark(context.Context, string) (int64, error)
	AddTraffic(context.Context, string, int64, []store.TrafficHour) error
	AddHostSample(context.Context, store.HostSample) error
	PruneHistory(context.Context, time.Time) error
}

type Proxy interface {
	Traffic(ctx context.Context, key string, withIPs bool) (*proxydrv.Traffic, error)
}

type Alarms interface {
	Raise(context.Context, store.Alarm)
	Clear(context.Context, string)
}

// Loop'un alanlarına yalnız kendi döngüsü dokunur.
type Loop struct {
	db     Database
	proxy  Proxy
	alarms Alarms
	usage  func() *kadranv1.HostUsage
	now    func() time.Time

	slow                    map[string]*streak
	last                    *kadranv1.HostUsage
	lastAt                  time.Time
	judged, sampled, pruned time.Time
}

func New(db Database, proxy Proxy, alarms Alarms, usage func() *kadranv1.HostUsage) *Loop {
	return &Loop{db: db, proxy: proxy, alarms: alarms, usage: usage, now: time.Now, slow: map[string]*streak{}}
}

// Run, her turdan sonra beat ile yaşadığını bildirir.
func (l *Loop) Run(ctx context.Context, beat func()) {
	ticker := time.NewTicker(Interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		l.tick(ctx)
		beat()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// due, every kadar zaman geçtiyse (ya da saat geri alındıysa) damgayı yeniler.
func due(stamp *time.Time, now time.Time, every time.Duration) bool {
	if since := now.Sub(*stamp); !stamp.IsZero() && since >= 0 && since < every {
		return false
	}
	*stamp = now
	return true
}

func (l *Loop) tick(ctx context.Context) {
	now := l.now()
	l.traffic(ctx, due(&l.judged, now, time.Minute))
	if due(&l.sampled, now, SampleInterval) {
		l.host(ctx)
	}
	if due(&l.pruned, now, pruneEvery) {
		if err := l.db.PruneHistory(ctx, now.Add(-Keep)); err != nil {
			slog.Warn("could not prune history", "error", err)
		}
	}
}

// traffic, yayındaki her uygulamayı ayrı sorar: saniyelik sayılar yalnız
// sorulan anahtar için var. judge, bu turun yavaşlığa da bakacağını söyler.
func (l *Loop) traffic(ctx context.Context, judge bool) {
	deps, err := l.db.ActiveDeployments(ctx)
	if err != nil {
		slog.Warn("could not list apps for the traffic history", "error", err)
		return
	}
	seen := make(map[string]bool, len(deps))
	for _, d := range deps {
		if d.Domain == "" || d.Pages.Maintenance {
			continue // bakımda istek sayılmaz; ölçülmüş gibi yazılmaz
		}
		seen[d.AppID] = true
		if err := l.app(ctx, d, judge); err != nil {
			slog.Warn("could not record traffic", "app", d.AppID, "error", err)
		}
	}
	for id := range l.slow {
		if !seen[id] {
			delete(l.slow, id)
			l.alarms.Clear(ctx, alarm.KindAppSlow+":"+id)
		}
	}
}

func (l *Loop) app(ctx context.Context, d store.Deployment, judge bool) error {
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	t, err := l.proxy.Traffic(read, proxydrv.TrafficKey(d.AppID, d.AppCreatedAt), false)
	if err != nil {
		return err
	}
	if judge {
		l.judge(ctx, d.AppID, t)
	}
	mark, err := l.db.TrafficMark(ctx, d.AppID)
	if err != nil {
		return err
	}
	hours, next := count(t, mark)
	if len(hours) == 0 {
		return nil
	}
	return l.db.AddTraffic(ctx, d.AppID, next, hours)
}

func (l *Loop) judge(ctx context.Context, appID string, t *proxydrv.Traffic) {
	s := l.slow[appID]
	if s == nil {
		s = &streak{}
		l.slow[appID] = s
	}
	id := alarm.KindAppSlow + ":" + appID
	switch s.next(t) {
	case raise:
		wait := (time.Duration(t.P95Micro) * time.Microsecond).Round(time.Second)
		l.alarms.Raise(ctx, store.Alarm{
			ID: id, Kind: alarm.KindAppSlow, Target: appID, Severity: store.SeverityWarning, Since: l.now(),
			Detail: fmt.Sprintf("the slowest 5%% of requests wait about %d s or longer", int64(wait/time.Second)),
		})
	case clear:
		l.alarms.Clear(ctx, id)
	case hold:
	}
}

// host, sunucunun kaynaklarını yazar. Hızlar iki yakın ölçümün farkıdır; sayaç
// küçüldüyse (yeniden başlatma) ya da ara uzunsa boş kalır, sıfır yazılmaz.
func (l *Loop) host(ctx context.Context) {
	now, u := l.now(), l.usage()
	sample := store.HostSample{
		At:          now.Unix(),
		MemoryTotal: u.MemoryTotalBytes, MemoryUsed: used(u.MemoryTotalBytes, u.MemoryAvailableBytes),
		DiskTotal: u.DiskTotalBytes, DiskUsed: used(u.DiskTotalBytes, u.DiskAvailableBytes),
	}
	elapsed := now.Sub(l.lastAt)
	if l.last != nil && elapsed >= time.Second && elapsed <= 2*SampleInterval {
		total, idle := grown(l.last.CpuTotalTicks, u.CpuTotalTicks), grown(l.last.CpuIdleTicks, u.CpuIdleTicks)
		if total != nil && idle != nil && *total > 0 && *idle <= *total {
			busy := (*total - *idle) * 1000 / *total
			sample.CPUPermille = &busy
		}
		sample.RxRate = perSecond(grown(l.last.NetRxBytes, u.NetRxBytes), elapsed)
		sample.TxRate = perSecond(grown(l.last.NetTxBytes, u.NetTxBytes), elapsed)
	}
	l.last, l.lastAt = u, now
	if err := l.db.AddHostSample(ctx, sample); err != nil {
		slog.Warn("could not record host resources", "error", err)
	}
}

func used(total, available *uint64) *uint64 {
	if total == nil || available == nil || *available > *total {
		return nil
	}
	n := *total - *available
	return &n
}

func grown(before, after *uint64) *uint64 {
	if before == nil || after == nil || *after < *before {
		return nil
	}
	n := *after - *before
	return &n
}

func perSecond(n *uint64, elapsed time.Duration) *uint64 {
	if n == nil {
		return nil
	}
	rate := *n / uint64(elapsed/time.Second) //nolint:gosec // çağıran elapsed >= 1 sn sınadı
	return &rate
}
