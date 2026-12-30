// Package traffic, uygulamalara gelen istekleri Caddy'nin içinde sayar (K-180).
//
// Her şey bellekte ve sabit boyutludur: ne kadar farklı yol, adres ya da
// istek gelirse gelsin uygulama başına aynı yer kullanılır. Diske, günlüğe ve
// ağa hiçbir şey yazılmaz; Caddy yeniden başlayınca sayaçlar sıfırdan başlar.
package traffic

import (
	"net/netip"
	"sync"
	"time"
)

const (
	seconds = 60 // istek/sn grafiğinin uzunluğu
	// slots: biten 60 saniye ile içinde bulunulan saniye yan yana durur.
	slots = seconds + 1

	// Kodlar, süreler, sayfalar ve adresler altı adet 10 saniyelik dilimde
	// tutulur: toplamları son 50–60 saniyedir ve dakika başında sıfırlanmaz.
	parts    = 6
	partSecs = seconds / parts

	maxCodes = 12
	maxPages = 16
	maxIPs   = 16
	maxPath  = 64
)

// lease, ziyaretçi adreslerinin bir sorgudan sonra ne kadar toplanacağı.
// Yenilenmezse toplama durur ve tablo silinir: açık unutulacak bir ayar yok.
const lease = 30 * time.Second

// ipTTL, bir adresin son görülmesinden sonra gösterildiği en uzun süre.
const ipTTL = 60 * time.Second

// bounds, süre dilimlerinin üst sınırı; sonuncunun üstü ayrı sayılır.
var bounds = [...]time.Duration{
	time.Millisecond, 2 * time.Millisecond, 5 * time.Millisecond, 10 * time.Millisecond, 20 * time.Millisecond,
	50 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond, 500 * time.Millisecond, time.Second,
	2 * time.Second, 5 * time.Second, 10 * time.Second, 30 * time.Second, 60 * time.Second,
}

// Request, biten bir isteğin sayılan bilgileri.
type Request struct {
	At     time.Time
	Status int
	Took   time.Duration
	// Stream: WebSocket ya da SSE. Dakikalarca sürer; yanıt süresine katılmaz.
	Stream bool
	// Page, arıtılmış yol (pageOf); sayfa sayılmayan istekte boş.
	Page string
	// IP, bağlantının adresi. İzin yokken geçersiz sayılır.
	IP netip.Addr
}

type second struct {
	at                       int64 // Unix saniyesi; başka saniyeye aitse sayılar geçersiz
	requests, errors, client uint32
}

type part struct {
	at      int64 // Unix saniyesi / partSecs
	codes   [maxCodes]codeCount
	other   uint32 // tabloya sığmayan kodlar
	took    [len(bounds) + 1]uint32
	sum     time.Duration
	streams uint32
}

type codeCount struct {
	code  uint16
	count uint32
}

// counts, dilim başına sayı; eski dilimler okunurken ve yazılırken düşer.
type counts struct {
	at [parts]int64
	n  [parts]uint32
}

func (c *counts) add(step int64) {
	i := step % parts
	if c.at[i] != step {
		c.at[i], c.n[i] = step, 0
	}
	c.n[i] = bump(c.n[i])
}

// recent, dilimin son dakikada olduğunu söyler. Saat geri alınırsa gelecekte
// kalan dilimler sayılmaz.
func recent(at, step int64) bool { return at <= step && step-at < parts }

func (c *counts) total(step int64) uint32 {
	var sum uint32
	for i, at := range c.at {
		if recent(at, step) {
			sum = plus(sum, c.n[i])
		}
	}
	return sum
}

type page struct {
	path [maxPath]byte
	size uint8
	hits counts
}

type visitor struct {
	ip   netip.Addr
	seen time.Time
	hits counts
}

// Scope, bir uygulamanın sayaçları.
type Scope struct {
	last, active int64
	mu           sync.Mutex
	seconds      [slots]second
	parts        [parts]part
	pages        [maxPages]page
	visitors     [maxIPs]visitor
	// until, adres toplama izninin sonu; sıfırsa toplanmaz.
	until time.Time
	timer *time.Timer
}

// bump ve plus taşmaz: tavanda kalır.
func bump(n uint32) uint32 { return plus(n, 1) }

func plus(a, b uint32) uint32 {
	if sum := a + b; sum >= a {
		return sum
	}
	return ^uint32(0)
}

func bucket(took time.Duration) int {
	for i, limit := range bounds {
		if took <= limit {
			return i
		}
	}
	return len(bounds)
}

// Record, biten isteği sayar. Kilit altında yalnız sabit boyutlu iş var:
// bellek ayrılmaz, dosyaya ya da ağa gidilmez.
func (s *Scope) Record(r Request) {
	now := r.At.Unix()
	if now < seconds {
		return // saati kurulmamış makine
	}
	step := now / partSecs
	s.mu.Lock()
	defer s.mu.Unlock()

	if r.Status < 400 || r.Status >= 500 {
		s.last = max(s.last, now)
	}
	sec := &s.seconds[now%slots]
	if sec.at != now {
		*sec = second{at: now}
	}
	sec.requests = bump(sec.requests)
	switch {
	case r.Status >= 500 && r.Status < 600:
		sec.errors = bump(sec.errors)
	case r.Status >= 400 && r.Status < 500:
		sec.client = bump(sec.client)
	}

	p := &s.parts[step%parts]
	if p.at != step {
		*p = part{at: step}
	}
	p.code(r.Status)
	if r.Stream {
		p.streams = bump(p.streams)
	} else {
		i := bucket(r.Took)
		p.took[i] = bump(p.took[i])
		p.sum += r.Took
	}
	if r.Page != "" && len(r.Page) <= maxPath {
		s.page(r.Page, step)
	}
	if r.IP.IsValid() && r.At.Before(s.until) {
		s.visitor(r.IP.Unmap(), r.At, step)
	}
}

func (p *part) code(status int) {
	if status < 100 || status > 999 {
		p.other = bump(p.other)
		return
	}
	code := uint16(status) //nolint:gosec // 100–999 arası
	for i := range p.codes {
		c := &p.codes[i]
		if c.count == 0 {
			c.code = code
		}
		if c.code == code {
			c.count = bump(c.count)
			return
		}
	}
	p.other = bump(p.other)
}

// page, yolu sayar. Tablo doluysa en az açılan yolun yerini alır; bu yüzden
// sıralama yaklaşıktır.
func (s *Scope) page(path string, step int64) {
	least, fewest := 0, ^uint32(0)
	for i := range s.pages {
		p := &s.pages[i]
		if string(p.path[:p.size]) == path {
			p.hits.add(step)
			return
		}
		if n := p.hits.total(step); n < fewest {
			least, fewest = i, n
		}
	}
	p := &s.pages[least]
	*p = page{size: uint8(len(path))} //nolint:gosec // en çok maxPath
	copy(p.path[:], path)
	p.hits.add(step)
}

// visitor, adresi sayar. Tablo doluysa en uzun süredir görülmeyenin yerini alır.
func (s *Scope) visitor(ip netip.Addr, at time.Time, step int64) {
	oldest := 0
	for i := range s.visitors {
		v := &s.visitors[i]
		if v.ip == ip {
			v.seen = at
			v.hits.add(step)
			return
		}
		if v.seen.Before(s.visitors[oldest].seen) {
			oldest = i
		}
	}
	v := &s.visitors[oldest]
	*v = visitor{ip: ip, seen: at}
	v.hits.add(step)
}

// watch, adres toplama iznini yeniler. Çağıran s.mu'yu tutar. Bitmiş iznin
// zamanlayıcısı gecikmiş olabilir: eski adresler yenilenmeden önce silinir.
func (s *Scope) watch(now time.Time) {
	if !now.Before(s.until) {
		s.wipe()
	}
	s.until = now.Add(lease)
	if s.timer == nil {
		s.timer = time.AfterFunc(lease, s.expire)
		return
	}
	s.timer.Reset(lease)
}

// expire, izin bittiyse adresleri siler. Zamanlayıcı kurulduktan sonra
// yenilenmiş izne dokunmaz; o iznin kendi süresi var.
func (s *Scope) expire() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !time.Now().Before(s.until) {
		s.wipe()
	}
}

// Destruct, uygulama yapılandırmadan çıkınca Caddy'nin çağırdığı temizlik.
func (s *Scope) Destruct() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer != nil {
		s.timer.Stop()
	}
	s.wipe()
	return nil
}

func (s *Scope) wipe() {
	s.until = time.Time{}
	clear(s.visitors[:])
}
