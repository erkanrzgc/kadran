package store

import (
	"context"
	"testing"
	"time"
)

const testHour = int64(1_800_000_000) / 3600 * 3600

func historyStore(t *testing.T, apps ...string) *Store {
	t.Helper()
	s := newAppStore(t)
	for _, id := range apps {
		mustCreate(t, s, sampleApp(id))
	}
	return s
}

func TestTrafficHoursAddUpAndMoveTheMark(t *testing.T) {
	ctx := context.Background()
	s := historyStore(t, "blog", "shop")
	if at, err := s.TrafficMark(ctx, "blog"); err != nil || at != 0 {
		t.Fatalf("ilk işaret %d, %v", at, err)
	}
	add := func(app string, mark int64, hours ...TrafficHour) {
		t.Helper()
		if err := s.AddTraffic(ctx, app, mark, hours); err != nil {
			t.Fatal(err)
		}
	}
	add("blog", testHour+30, TrafficHour{Hour: testHour, Requests: 5, Errors: 1, Covered: 30})
	add("blog", testHour+3630, TrafficHour{Hour: testHour, Requests: 2, Covered: 30}, TrafficHour{Hour: testHour + 3600, Requests: 9, Covered: 31})
	add("shop", testHour+60, TrafficHour{Hour: testHour, Requests: 10, Errors: 4, Covered: 60})

	if at, _ := s.TrafficMark(ctx, "blog"); at != testHour+3630 {
		t.Errorf("işaret %d", at)
	}
	got, err := s.TrafficHours(ctx, "blog", testHour)
	want := []TrafficHour{{Hour: testHour, Requests: 7, Errors: 1, Covered: 60}, {Hour: testHour + 3600, Requests: 9, Covered: 31}}
	if err != nil || len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("blog: %+v, %v", got, err)
	}
	// Bütün uygulamalarda istekler toplanır, ölçülen süre toplanmaz.
	got, _ = s.TrafficHours(ctx, "", testHour)
	if len(got) != 2 || got[0] != (TrafficHour{Hour: testHour, Requests: 17, Errors: 5, Covered: 60}) {
		t.Errorf("toplam: %+v", got)
	}
	if got, _ = s.TrafficHours(ctx, "blog", testHour+1); len(got) != 1 {
		t.Errorf("süzülmedi: %+v", got)
	}
}

// Saatte 3600 saniye var; saat geri alınınca sayı onu aşmaz ve yazma düşmez.
func TestCoveredSecondsStopAtAnHour(t *testing.T) {
	s := historyStore(t, "blog")
	for range 2 {
		if err := s.AddTraffic(t.Context(), "blog", testHour+3600, []TrafficHour{{Hour: testHour, Requests: 1, Covered: 3000}}); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := s.TrafficHours(t.Context(), "blog", testHour); len(got) != 1 || got[0].Covered != 3600 || got[0].Requests != 2 {
		t.Errorf("%+v", got)
	}
}

// Silinip aynı adla kurulan uygulama eskisinin sayılarını görmez.
func TestDeletedAppTakesItsTrafficAlong(t *testing.T) {
	s := historyStore(t, "blog")
	if err := s.AddTraffic(t.Context(), "blog", testHour+1, []TrafficHour{{Hour: testHour, Requests: 1, Covered: 1}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteApp(t.Context(), "blog"); err != nil {
		t.Fatal(err)
	}
	mustCreate(t, s, sampleApp("blog"))
	got, _ := s.TrafficHours(t.Context(), "", 0)
	if at, _ := s.TrafficMark(t.Context(), "blog"); at != 0 || len(got) != 0 {
		t.Errorf("işaret %d, saatler %+v", at, got)
	}
}

func ptr[T any](v T) *T { return &v }

func TestHostSamplesKeepUnknownApartFromZero(t *testing.T) {
	s := historyStore(t)
	ctx := t.Context()
	for _, h := range []HostSample{
		{At: testHour, CPUPermille: ptr(uint64(0)), MemoryUsed: ptr(uint64(100)), MemoryTotal: ptr(uint64(400))},
		{At: testHour + 300, CPUPermille: ptr(uint64(500)), MemoryUsed: ptr(uint64(300)), MemoryTotal: ptr(uint64(400))},
		{At: testHour + 7200, RxRate: ptr(uint64(7))},
	} {
		if err := s.AddHostSample(ctx, h); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.HostSamples(ctx, testHour, 300)
	if err != nil || len(got) != 3 || got[0].CPUPermille == nil || *got[0].CPUPermille != 0 || got[0].RxRate != nil || got[2].CPUPermille != nil || *got[2].RxRate != 7 {
		t.Fatalf("%+v, %v", got, err)
	}
	// Birleştirilen aralıkta ortalama; ölçüm olmayan aralık hiç dönmez.
	got, _ = s.HostSamples(ctx, testHour, 1800)
	if len(got) != 2 || got[0].At != testHour || *got[0].CPUPermille != 250 || *got[0].MemoryUsed != 200 || got[1].At != testHour+7200 {
		t.Errorf("birleştirilmiş: %+v", got)
	}
}

func TestPruneHistoryKeepsTheRest(t *testing.T) {
	s := historyStore(t, "blog")
	ctx := t.Context()
	for _, at := range []int64{testHour, testHour + 3600} {
		if err := s.AddTraffic(ctx, "blog", at+1, []TrafficHour{{Hour: at, Requests: 1, Covered: 1}}); err != nil {
			t.Fatal(err)
		}
		if err := s.AddHostSample(ctx, HostSample{At: at}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.PruneHistory(ctx, time.Unix(testHour+3600, 0)); err != nil {
		t.Fatal(err)
	}
	hours, _ := s.TrafficHours(ctx, "", 0)
	samples, _ := s.HostSamples(ctx, 0, 300)
	if len(hours) != 1 || hours[0].Hour != testHour+3600 || len(samples) != 1 || samples[0].At != testHour+3600 {
		t.Errorf("%+v %+v", hours, samples)
	}
}
