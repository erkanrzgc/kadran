package traffic

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"
)

const (
	keyA = "0123456789abcdef0123456789abcdef"
	keyB = "fedcba9876543210fedcba9876543210"
)

var (
	base = time.Unix(1_800_000_000, 0) // 10 saniyelik dilimin başı
	ip1  = netip.MustParseAddr("203.0.113.7")
	ip2  = netip.MustParseAddr("2001:db8::1")
)

func one(s *Scope, now time.Time, withIPs bool) *Report {
	r := &Report{At: now.UnixMilli()}
	r.add(keyA, s, now, withIPs)
	r.finish()
	return r
}

func (r *Report) total() (requests, errors uint32) {
	for i := range r.Requests {
		requests += r.Requests[i]
		errors += r.Errors[i]
	}
	return requests, errors
}

func TestSecondsAreCountedApartAndForgotten(t *testing.T) {
	var s Scope
	for range 3 {
		s.Record(Request{At: base, Status: 200})
	}
	s.Record(Request{At: base.Add(2 * time.Second), Status: 503})

	r := one(&s, base.Add(3*time.Second), false)
	if r.Requests[56] != 0 || r.Requests[57] != 3 || r.Requests[58] != 0 || r.Requests[59] != 1 || r.Errors[59] != 1 || r.Errors[57] != 0 {
		t.Fatalf("saniyeler yanlış: %v / %v", r.Requests[55:], r.Errors[55:])
	}
	// İçinde bulunulan saniye bitmeden gösterilmez.
	if n, _ := one(&s, base.Add(2*time.Second), false).total(); n != 3 {
		t.Fatalf("bitmemiş saniye sayıldı: %d", n)
	}
	// 60 saniye önceki istek hâlâ görünür, 61 saniye önceki görünmez.
	if n, _ := one(&s, base.Add(60*time.Second), false).total(); n != 4 {
		t.Fatalf("60. saniyede %d", n)
	}
	if n, bad := one(&s, base.Add(61*time.Second), false).total(); n != 1 || bad != 1 {
		t.Fatalf("61. saniyede %d/%d", n, bad)
	}
	if n, _ := one(&s, base.Add(24*time.Hour), false).total(); n != 0 {
		t.Fatalf("bir gün sonra %d", n)
	}
	// Aynı göze düşen yeni saniye eskisinin üstüne eklenmez.
	s.Record(Request{At: base.Add(60 * time.Second), Status: 200})
	if r := one(&s, base.Add(61*time.Second), false); r.Requests[59] != 1 {
		t.Fatalf("eski saniye yeniye karıştı: %d", r.Requests[59])
	}
}

func TestCodesAndTimes(t *testing.T) {
	var s Scope
	for range 95 {
		s.Record(Request{At: base, Status: 200, Took: 4 * time.Millisecond})
	}
	for range 5 {
		s.Record(Request{At: base, Status: 502, Took: 400 * time.Millisecond})
	}
	// Dakikalarca süren bağlantı yanıt süresini bozmaz ama sayılır.
	s.Record(Request{At: base, Status: 101, Took: time.Hour, Stream: true})
	r := one(&s, base.Add(time.Second), false)
	if fmt.Sprint(r.Codes) != "[{200 95} {502 5} {101 1}]" || r.Streams != 1 || r.Other != 0 {
		t.Fatalf("kodlar %v, akış %d, öteki %d", r.Codes, r.Streams, r.Other)
	}
	if r.AvgMicro != 23_800 {
		t.Fatalf("ortalama %d µs", r.AvgMicro)
	}
	// 95. istek 2–5 ms diliminin sonuncusu.
	if r.P95Micro != 5000 {
		t.Fatalf("p95 %d µs", r.P95Micro)
	}
	if r := one(&s, base.Add(time.Minute), false); len(r.Codes) != 0 || r.AvgMicro != 0 || r.P95Micro != 0 {
		t.Fatalf("eski dilim duruyor: %+v", r)
	}
}

func TestPercentileOfTheSlowestBucket(t *testing.T) {
	var s Scope
	s.Record(Request{At: base, Status: 200, Took: 5 * time.Minute})
	if r := one(&s, base.Add(time.Second), false); r.P95Micro != time.Minute.Microseconds()+1 || r.AvgMicro != (5*time.Minute).Microseconds() {
		t.Fatalf("p95 %d, ortalama %d", r.P95Micro, r.AvgMicro)
	}
}

func TestStrangeCodesDoNotGrowTheTable(t *testing.T) {
	var s Scope
	for code := range 1200 {
		s.Record(Request{At: base, Status: code})
	}
	r := one(&s, base.Add(time.Second), false)
	if len(r.Codes) != maxCodes || int(r.Other) != 1200-maxCodes {
		t.Fatalf("%d kod, %d öteki", len(r.Codes), r.Other)
	}
	// 600 ve üstü HTTP kodu değil: arayüz de sunucu hatası saymaz.
	if _, errs := r.total(); errs != 100 || r.Client != 100 {
		t.Fatalf("%d sunucu, %d istemci hatası", errs, r.Client)
	}
}

// Bir milyon farklı sayfa ve adres aynı yeri kullanır, sürekli açılan sayfa
// listeden düşmez.
func TestFloodKeepsTheSizeAndTheTopPage(t *testing.T) {
	if size := unsafe.Sizeof(Scope{}); size > 8<<10 {
		t.Fatalf("uygulama başına %d bayt", size)
	}
	var s Scope
	s.mu.Lock()
	s.until = base.Add(time.Hour)
	s.mu.Unlock()
	for i := range 1_000_000 {
		r := Request{At: base, Status: 200, Page: fmt.Sprintf("/p-%d", i), IP: netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)})}
		if i%3 == 0 {
			r.Page = "/"
		}
		s.Record(r)
	}
	r := &Report{}
	r.add(keyA, &s, base.Add(time.Second), false)
	r.finish()
	if len(r.Pages) != maxReportPages || r.Pages[0].Path != "/" || r.Pages[0].Count < 300_000 {
		t.Fatalf("sayfalar %v", r.Pages)
	}
	if allocs := testing.AllocsPerRun(100, func() { s.Record(Request{At: base, Status: 200, Page: "/x", IP: ip1}) }); allocs != 0 {
		t.Fatalf("istek başına %v ayırma", allocs)
	}
}

// Kesintisiz trafikte yeni saniye en eskisinin yerini alır: grafik 59 değil 60
// bitmiş saniye göstermeli.
func TestSteadyTrafficFillsTheWholeMinute(t *testing.T) {
	var s Scope
	for i := range 200 {
		s.Record(Request{At: base.Add(time.Duration(i) * time.Second), Status: 200})
	}
	if n, _ := one(&s, base.Add(199*time.Second), false).total(); n != 60 {
		t.Fatalf("saniyede bir istek, dakikada %d", n)
	}
}

// Saat geri alınırsa (NTP) gelecekte kalan dilimler sayılmaz.
func TestClockGoingBackDropsTheFuture(t *testing.T) {
	var s Scope
	s.Record(Request{At: base.Add(time.Hour), Status: 500, Page: "/late", Took: time.Second})
	r := one(&s, base, false)
	if n, _ := r.total(); n != 0 || len(r.Codes) != 0 || len(r.Pages) != 0 || r.P95Micro != 0 {
		t.Fatalf("gelecekten sayılar: %+v", r)
	}
	s.Record(Request{At: base, Status: 200, Page: "/now"})
	if r := one(&s, base.Add(time.Second), false); fmt.Sprint(r.Codes) != "[{200 1}]" || len(r.Pages) != 1 || r.Pages[0].Path != "/now" {
		t.Fatalf("saat geri gidince: %v %v", r.Codes, r.Pages)
	}
	// Saati hiç kurulmamış makine.
	s.Record(Request{At: time.Unix(-5, 0), Status: 200})
	one(&s, time.Unix(-5, 0), false)
}

// İzin bitti ama zamanlayıcı henüz koşmadıysa yeni sorgu eski adresleri
// diriltmez.
func TestExpiredLeaseIsWipedBeforeRenewal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := new(Scope)
		one(s, time.Now(), true)
		s.Record(Request{At: time.Now(), Status: 200, IP: ip1})
		s.timer.Stop() // geciken zamanlayıcı
		time.Sleep(lease)
		if r := one(s, time.Now(), true); len(r.Visitors) != 0 {
			t.Fatalf("izni biten adres döndü: %v", r.Visitors)
		}
	})
}

func TestAddressesAreKeptOnlyWhileWatched(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := new(Scope)
		hit := func(ip netip.Addr) { s.Record(Request{At: time.Now(), Status: 200, IP: ip}) }
		stored := func() (n int) {
			synctest.Wait()
			s.mu.Lock()
			defer s.mu.Unlock()
			for _, v := range s.visitors {
				if v.ip.IsValid() {
					n++
				}
			}
			return n
		}

		hit(ip1)
		if r := one(s, time.Now(), false); len(r.Visitors) != 0 || stored() != 0 {
			t.Fatal("kimse bakmazken adres tutuldu")
		}
		one(s, time.Now(), true)
		hit(ip1)
		hit(ip1)
		hit(netip.MustParseAddr("::ffff:203.0.113.7")) // aynı IPv4
		time.Sleep(time.Second)
		hit(ip2)
		r := one(s, time.Now(), true)
		if len(r.Visitors) != 2 || r.Visitors[0].IP != "2001:db8::1" || r.Visitors[1].IP != "203.0.113.7" || r.Visitors[1].Count != 3 {
			t.Fatalf("adresler %v", r.Visitors)
		}
		// Adres istemeyen sorgu ne gösterir ne de izni uzatır.
		time.Sleep(20 * time.Second)
		if r := one(s, time.Now(), false); len(r.Visitors) != 0 || stored() != 2 {
			t.Fatalf("adressiz sorgu: %v, tabloda %d", r.Visitors, stored())
		}
		time.Sleep(lease - 20*time.Second - time.Nanosecond)
		if stored() != 2 {
			t.Fatal("izin sürerken silindi")
		}
		time.Sleep(time.Nanosecond)
		if stored() != 0 {
			t.Fatal("izin bitti, adresler duruyor")
		}
		hit(ip1)
		if stored() != 0 {
			t.Fatal("izin bitince adres yine toplandı")
		}
	})
}

func TestLeaseIsRenewedAndQuietAddressesLeave(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := new(Scope)
		one(s, time.Now(), true)
		s.Record(Request{At: time.Now(), Status: 200, IP: ip1})
		var last *Report
		for range 30 { // 60 saniye boyunca 2 saniyede bir bakılıyor
			time.Sleep(2 * time.Second)
			last = one(s, time.Now(), true)
		}
		if len(last.Visitors) != 1 {
			t.Fatalf("bakılırken adres kayboldu: %v", last.Visitors)
		}
		time.Sleep(2 * time.Second)
		if r := one(s, time.Now(), true); len(r.Visitors) != 0 {
			t.Fatalf("62 saniyedir gelmeyen adres duruyor: %v", r.Visitors)
		}
		s.Record(Request{At: time.Now(), Status: 200, IP: ip2})
		if err := s.Destruct(); err != nil || s.visitors != [maxIPs]visitor{} {
			t.Fatal("silinen uygulamanın adresleri duruyor")
		}
	})
}

func TestReportAddsAppsAndBoundsTheAnswer(t *testing.T) {
	long := strings.Repeat("s", maxPath-6)
	total := &Report{}
	now := base.Add(time.Second)
	for app := range 1024 {
		s := new(Scope)
		s.until = base.Add(time.Hour)
		for i := range maxPages {
			s.Record(Request{At: base, Status: 500 + i, Page: fmt.Sprintf("/%s%03d", long, i), IP: netip.AddrFrom16([16]byte{0x20, 1, 15: byte(i + 1), 14: byte(app), 13: byte(app >> 8)})})
		}
		total.add(fmt.Sprintf("%032x", app), s, now, app == 0)
	}
	total.finish()
	if n, bad := total.total(); n != 1024*maxPages || bad != n {
		t.Fatalf("%d istek, %d hata", n, bad)
	}
	if len(total.Apps) != maxReportApps || len(total.Pages) != maxReportPages || len(total.Codes) != maxCodes || len(total.Visitors) != maxIPs {
		t.Fatalf("%d uygulama, %d sayfa, %d kod, %d adres", len(total.Apps), len(total.Pages), len(total.Codes), len(total.Visitors))
	}
	raw, err := json.Marshal(total)
	if err != nil || len(raw) > 32<<10 {
		t.Fatalf("yanıt %d bayt, hata %v", len(raw), err)
	}
	empty := &Report{}
	empty.finish()
	if raw, _ := json.Marshal(empty); strings.Contains(string(raw), "null") {
		t.Fatalf("boş liste null: %s", raw)
	}
}

func TestCountersStopAtTheTop(t *testing.T) {
	if top := ^uint32(0); bump(top) != top || plus(top, top) != top || plus(1, 2) != 3 {
		t.Fatal("sayaç taştı")
	}
}

func TestReadersAndWritersTogether(t *testing.T) {
	var s Scope
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for i := range 2000 {
				s.Record(Request{At: time.Now(), Status: 200, Page: fmt.Sprintf("/%d", i%40), IP: ip1})
			}
		})
	}
	wg.Go(func() {
		for range 200 {
			one(&s, time.Now(), true)
		}
	})
	wg.Wait()
	if n, _ := one(&s, time.Now().Add(time.Second), false).total(); n != 8000 {
		t.Fatalf("%d istek sayıldı", n)
	}
	_ = s.Destruct()
}

func BenchmarkRecord(b *testing.B) {
	var s Scope
	s.until = base.Add(time.Hour)
	b.ReportAllocs()
	for i := range b.N {
		s.Record(Request{At: base, Status: 200, Took: time.Millisecond, Page: "/orders/{id}", IP: netip.AddrFrom4([4]byte{10, 0, byte(i >> 8), byte(i)})})
	}
}

// Kadran bu özeti kendi yapısıyla okur (internal/proxydrv Traffic). İki modül
// kod paylaşmadığı için şekli bu dosya sabitler.
func TestReportMatchesTheSharedFile(t *testing.T) {
	s := new(Scope)
	s.until = base.Add(time.Hour)
	for _, r := range []Request{
		{Status: 200, Took: 20 * time.Millisecond, Page: cleanPath("/orders/1042")},
		{Status: 502, Took: 20 * time.Millisecond},
		{Status: 200, Stream: true},
	} {
		r.At, r.IP = base, ip1
		s.Record(r)
	}
	raw, err := json.MarshalIndent(one(s, base.Add(4*time.Second), true), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	const shared = "../../../internal/proxydrv/testdata/traffic-report.json"
	want, err := os.ReadFile(shared)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(want)) != string(raw) {
		t.Fatalf("%s güncel değil:\n%s", shared, raw)
	}
}

// 4xx ziyaretçinin hatasıdır: sunucu hatasına katılmaz ve kod tablosu taşsa da
// eksik sayılmaz.
func TestClientErrorsAreCountedApart(t *testing.T) {
	var s Scope
	for i := range 40 {
		s.Record(Request{At: base, Status: 400 + i})
	}
	s.Record(Request{At: base, Status: 500})
	r := one(&s, base.Add(time.Second), false)
	if _, bad := r.total(); bad != 1 || r.Client != 40 || r.Other == 0 {
		t.Fatalf("%d sunucu, %d ziyaretçi hatası, %d sığmayan kod", bad, r.Client, r.Other)
	}
	if r = one(&s, base.Add(62*time.Second), false); r.Client != 0 {
		t.Errorf("eski 4xx duruyor: %d", r.Client)
	}
}

// Grafik 60 saniyeyi, süreler 50–60 saniyeyi kapsar: süresi düşen istek "0 ms"
// değil, ölçülmemiş görünür.
func TestExpiredTimesAreNotZero(t *testing.T) {
	var s Scope
	s.Record(Request{At: base, Status: 200, Took: time.Second})
	if r := one(&s, base.Add(time.Second), false); r.Timed != 1 {
		t.Fatalf("%d ölçülen", r.Timed)
	}
	r := one(&s, base.Add(60*time.Second), false)
	if n, _ := r.total(); n != 1 || r.Timed != 0 {
		t.Errorf("%d istek, %d ölçülen", n, r.Timed)
	}
}

func TestVisitorIsNeverSeenInTheFuture(t *testing.T) {
	var s Scope
	one(&s, base, true)
	s.Record(Request{At: base.Add(5 * time.Second), Status: 200, IP: ip1})
	if r := one(&s, base.Add(2*time.Second), true); len(r.Visitors) != 1 || r.Visitors[0].Seen != base.Unix()+2 {
		t.Errorf("%+v", r.Visitors)
	}
}
