package history

import (
	"reflect"
	"testing"

	"github.com/erkanrzgc/kadran/internal/proxydrv"
	"github.com/erkanrzgc/kadran/internal/store"
)

const hour = int64(1_800_000_000) / 3600 * 3600

// report, son saniyesi last olan özet: her saniyede bir istek, errAt'te hata.
func report(last int64, errAt ...int64) *proxydrv.Traffic {
	t := &proxydrv.Traffic{At: (last + 1) * 1000, Requests: make([]uint32, 60), Errors: make([]uint32, 60)}
	for i := range t.Requests {
		t.Requests[i] = 1
		for _, at := range errAt {
			if last-59+int64(i) == at {
				t.Errors[i] = 1
			}
		}
	}
	return t
}

func TestCount(t *testing.T) {
	for name, tc := range map[string]struct {
		report *proxydrv.Traffic
		mark   int64
		want   []store.TrafficHour
		next   int64
	}{
		"ilk ölçüm bütün dakikayı sayar": {report(hour + 100), 0, []store.TrafficHour{{Hour: hour, Requests: 60, Covered: 60}}, hour + 100},
		"yalnız yeni saniyeler":          {report(hour+100, hour+80, hour+95), hour + 90, []store.TrafficHour{{Hour: hour, Requests: 10, Errors: 1, Covered: 10}}, hour + 100},
		"yeni saniye yok":                {report(hour + 100), hour + 100, nil, hour + 100},
		"kaçan saniyeler sayılmış olmaz": {report(hour + 200), hour + 100, []store.TrafficHour{{Hour: hour, Requests: 60, Covered: 60}}, hour + 200},
		"saat sınırı ikiye böler": {report(hour+3600+9, hour+3600), hour + 3589,
			[]store.TrafficHour{{Hour: hour, Requests: 10, Covered: 10}, {Hour: hour + 3600, Requests: 10, Errors: 1, Covered: 10}}, hour + 3609},
		// Saat ileri gidip düzeltildiyse işaret gelecekte kalır; sayım durmasın.
		"gelecekteki işaret atılır":    {report(hour + 100), hour + 100_000, []store.TrafficHour{{Hour: hour, Requests: 60, Covered: 60}}, hour + 100},
		"biraz ilerideki işaret kalır": {report(hour + 100), hour + 110, nil, hour + 110},
	} {
		got, next := count(tc.report, tc.mark)
		if !reflect.DeepEqual(got, tc.want) || next != tc.next {
			t.Errorf("%s: %+v, %d", name, got, next)
		}
	}
}

func TestSlowStreaks(t *testing.T) {
	const over, limit = int64(10_000_001), int64(10_000_000)
	minute := func(p95 int64, timed uint32) *proxydrv.Traffic {
		return &proxydrv.Traffic{P95Micro: p95, Timed: timed}
	}
	slow, ok, quiet := minute(over, 5), minute(limit, 5), minute(over, 4)
	for name, tc := range map[string]struct {
		minutes []*proxydrv.Traffic
		want    []verdict
	}{
		"üçüncü yavaş dakikada açılır":      {[]*proxydrv.Traffic{slow, slow, slow, slow}, []verdict{hold, hold, raise, raise}},
		"tam 10 saniye yavaş değil":         {[]*proxydrv.Traffic{slow, slow, ok, slow}, []verdict{hold, hold, hold, hold}},
		"sessiz dakika diziyi bozmaz":       {[]*proxydrv.Traffic{slow, quiet, slow, slow}, []verdict{hold, hold, hold, raise}},
		"beş normal dakikada kapanır":       {[]*proxydrv.Traffic{ok, ok, ok, ok, ok}, []verdict{hold, hold, hold, hold, clear}},
		"araya giren yavaş dakika geciktir": {[]*proxydrv.Traffic{ok, ok, ok, ok, slow, ok}, []verdict{hold, hold, hold, hold, hold, hold}},
	} {
		var s streak
		for i, m := range tc.minutes {
			if got := s.next(m); got != tc.want[i] {
				t.Errorf("%s: %d. dakika %v, %v bekleniyordu", name, i+1, got, tc.want[i])
			}
		}
	}
	// Kimsenin gelmediği uygulamanın alarmı sonsuza kadar açık kalmaz.
	var s streak
	for i := range quietMinutes {
		if got := s.next(quiet); (got == clear) != (i == quietMinutes-1) {
			t.Fatalf("%d sessiz dakika: %v", i+1, got)
		}
	}
}
