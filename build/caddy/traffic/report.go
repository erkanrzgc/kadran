package traffic

import (
	"cmp"
	"slices"
	"time"
)

// Report, son dakikanın özeti. Birden çok uygulamanınki toplanabilir.
type Report struct {
	// At, okunduğu an (Unix milisaniye).
	At int64 `json:"at"`
	// Requests ve Errors (5xx), saniye saniye son 60 saniye; en eski önce.
	// Sonuncusu bitmiş son saniyedir.
	Requests [seconds]uint32 `json:"requests"`
	Errors   [seconds]uint32 `json:"errors"`
	// Client, aynı 60 saniyenin 4xx yanıtları: kod tablosu taşsa da eksik kalmaz.
	Client uint32 `json:"client"`
	Codes  []Code `json:"codes"`
	// Other, kod tablosuna sığmayan istekler.
	Other   uint32 `json:"other"`
	Streams uint32 `json:"streams"`
	// Timed, süresi ölçülen yanıtlar; 0 ise aşağıdaki iki sürenin anlamı yok.
	Timed    uint32    `json:"timed"`
	AvgMicro int64     `json:"avg_us"`
	P95Micro int64     `json:"p95_us"`
	Pages    []Page    `json:"pages"`
	Visitors []Visitor `json:"visitors"`
	Apps     []App     `json:"apps"`

	took [len(bounds) + 1]uint32
	sum  time.Duration
}

// Code, bir durum kodu ve sayısı.
type Code struct {
	Code  int    `json:"code"`
	Count uint32 `json:"count"`
}

// Page, bir uygulamanın çok açılan sayfası.
type Page struct {
	Key   string `json:"key"`
	Path  string `json:"path"`
	Count uint32 `json:"count"`
}

// Visitor, bir uygulamaya bağlanan adres.
type Visitor struct {
	Key   string `json:"key"`
	IP    string `json:"ip"`
	Count uint32 `json:"count"`
	Seen  int64  `json:"seen"` // Unix saniyesi
}

// App, toplam görünümünde bir uygulamanın payı.
type App struct {
	Key    string `json:"key"`
	Count  uint32 `json:"count"`
	Errors uint32 `json:"errors"`
}

// Yanıtta en çok kaç satır: sorgunun boyu uygulama sayısıyla büyümesin.
const (
	maxReportCodes    = 20
	maxReportPages    = 10
	maxReportVisitors = 50
	maxReportApps     = 50
)

// add, uygulamanın son dakikasını özete katar. withIPs adres toplama iznini
// yeniler; yoksa adresler kopyalanmaz.
func (r *Report) add(key string, s *Scope, now time.Time, withIPs bool) {
	unix := now.Unix()
	if unix < seconds {
		return
	}
	step := unix / partSecs
	s.mu.Lock()
	defer s.mu.Unlock()
	if withIPs {
		s.watch(now)
	}
	app := App{Key: key}
	for i := range r.Requests {
		// İçinde bulunulan saniye henüz bitmedi; gösterilse grafik hep düşük biterdi.
		at := unix - seconds + int64(i)
		sec := s.seconds[at%slots]
		if sec.at != at {
			continue
		}
		r.Requests[i] = plus(r.Requests[i], sec.requests)
		r.Errors[i] = plus(r.Errors[i], sec.errors)
		r.Client = plus(r.Client, sec.client)
		app.Count = plus(app.Count, sec.requests)
		app.Errors = plus(app.Errors, sec.errors)
	}
	for i := range s.parts {
		if p := &s.parts[i]; p.at != 0 && recent(p.at, step) {
			r.merge(p)
		}
	}
	for i := range s.pages {
		p := &s.pages[i]
		if n := p.hits.total(step); n > 0 {
			r.Pages = append(r.Pages, Page{Key: key, Path: string(p.path[:p.size]), Count: n})
		}
	}
	for i := range s.visitors {
		v := &s.visitors[i]
		if !v.ip.IsValid() {
			continue
		}
		if now.Sub(v.seen) > ipTTL {
			*v = visitor{}
			continue
		}
		if withIPs {
			// Saat geri alındıysa gelecekte görülmüş gibi yazılmaz.
			r.Visitors = append(r.Visitors, Visitor{Key: key, IP: v.ip.String(), Count: v.hits.total(step), Seen: min(v.seen.Unix(), unix)})
		}
	}
	if app.Count > 0 {
		r.Apps = append(r.Apps, app)
	}
}

func (r *Report) merge(p *part) {
	for _, c := range p.codes {
		if c.count == 0 {
			break
		}
		i := slices.IndexFunc(r.Codes, func(have Code) bool { return have.Code == int(c.code) })
		if i < 0 {
			r.Codes = append(r.Codes, Code{Code: int(c.code)})
			i = len(r.Codes) - 1
		}
		r.Codes[i].Count = plus(r.Codes[i].Count, c.count)
	}
	r.Other = plus(r.Other, p.other)
	r.Streams = plus(r.Streams, p.streams)
	r.sum += p.sum
	for i, n := range p.took {
		r.took[i] = plus(r.took[i], n)
	}
}

// finish, toplanan özeti sıralar, sınırlar ve süreleri hesaplar.
func (r *Report) finish() {
	slices.SortFunc(r.Codes, func(a, b Code) int { return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Code, b.Code)) })
	slices.SortFunc(r.Pages, func(a, b Page) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Path, b.Path), cmp.Compare(a.Key, b.Key))
	})
	slices.SortFunc(r.Visitors, func(a, b Visitor) int { return cmp.Or(cmp.Compare(b.Seen, a.Seen), cmp.Compare(a.IP, b.IP)) })
	slices.SortFunc(r.Apps, func(a, b App) int { return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Key, b.Key)) })
	for _, c := range r.Codes[min(len(r.Codes), maxReportCodes):] {
		r.Other = plus(r.Other, c.Count)
	}
	r.Codes = head(r.Codes, maxReportCodes)
	r.Pages = head(r.Pages, maxReportPages)
	r.Visitors = head(r.Visitors, maxReportVisitors)
	r.Apps = head(r.Apps, maxReportApps)

	var measured int64
	for _, n := range r.took {
		measured += int64(n)
		r.Timed = plus(r.Timed, n)
	}
	if measured > 0 {
		r.AvgMicro = r.sum.Microseconds() / measured
		r.P95Micro = percentile(r.took, measured, 95).Microseconds()
	}
}

func head[T any](list []T, n int) []T {
	if list == nil {
		return []T{} // JSON'da null değil boş liste
	}
	return list[:min(len(list), n)]
}

// percentile, dilimin içinde doğrusal tahmin yapar. En üst dilimin üst sınırı
// yok: orada "bir dakikadan uzun" anlamında alt sınırın bir fazlası döner.
func percentile(took [len(bounds) + 1]uint32, total, percent int64) time.Duration {
	rank := (total*percent + 99) / 100
	var before int64
	for i, n := range took {
		if n == 0 || before+int64(n) < rank {
			before += int64(n)
			continue
		}
		var low time.Duration
		if i > 0 {
			low = bounds[i-1]
		}
		if i == len(bounds) {
			return low + time.Microsecond
		}
		return low + (bounds[i]-low)*time.Duration(rank-before)/time.Duration(n)
	}
	return 0
}
