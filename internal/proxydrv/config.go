// Package proxydrv, Kadran'ın ters vekilini (kadran-caddy) yönetir.
//
// Yapılandırma SQLite'taki durumdan ÜRETİLİR ve Caddy'nin admin API'sine
// bütün olarak yüklenir. Caddy tarafında kısmi güncelleme yapılmıyor:
// gerçeğin kaynağı kontrol düzlemi, Caddy ise onun bir yansıması. Geri
// alma da bu yüzden basit — önceki durumdan üretilen JSON tekrar
// yüklenir.
package proxydrv

import (
	"errors"
	"fmt"
	"net/netip"
	"sort"
	"strconv"
)

// ── Caddy yapılandırmasının KULLANILAN alt kümesi ────────────────────
//
// Caddy'nin tam şeması alınmıyor; yalnızca ürettiğimiz alanlar tiplendi.
// Gerekçe dockerdrv'deki `listEntry` ile aynı: dar bir yapı, tanımadığımız
// bir alanın ileride sessizce anlam kazanmasını engelliyor.
//
// ⚠ `Handler` serbest bir map DEĞİL. Serbest olsaydı, çağıran istediği
// Caddy modülünü ve seçeneğini yazabilirdi — oysa bu paketin var olma
// sebeplerinden biri, üretilebilecek yapılandırmayı KAPALI bir kümeye
// hapsetmek. The separate proxyguard broker enforces this outside kadrand;
// Caddy's core still supports file placeholders, so module exclusions alone
// must never be treated as an authorization boundary.

// Config, Caddy'ye yüklenen kök nesnedir.
type Config struct {
	Admin   Admin    `json:"admin"`
	Logging *Logging `json:"logging,omitempty"`
	Apps    *Apps    `json:"apps,omitempty"`
}

// Admin, yönetim ucunun ayarlarıdır.
//
// ⚠ HER yapılandırmada BULUNMALIDIR. Caddy `POST /load` ile kök nesnenin
// TAMAMINI değiştiriyor; admin bloğu olmayan bir yapılandırma yüklenirse
// Caddy varsayılana (localhost:2019 TCP) döner ve kadrand unix soketi
// üzerinden bir daha ULAŞAMAZ — yani sistem kendini kilitler.
// buildConfig bunu zorunlu kılıyor.
type Admin struct {
	Listen string `json:"listen"`
	// Origins, admin API'nin kabul ettiği Host başlıklarıdır. Boş
	// bırakılırsa Caddy her isteği 403 "host not allowed" ile reddeder
	// (ölçüldü) — yani bu alan da taşıyıcıdır.
	Origins []string `json:"origins,omitempty"`
}

type Logging struct {
	Logs map[string]LogConfig `json:"logs,omitempty"`
}

type LogConfig struct {
	Level   string      `json:"level,omitempty"`
	Encoder *LogEncoder `json:"encoder,omitempty"`
}

// LogEncoder, günlük satırının biçimi. Kullanılan tek değer defaultLogging'dir.
type LogEncoder struct {
	Format string               `json:"format"`
	Wrap   *LogEncoder          `json:"wrap,omitempty"`
	Fields map[string]LogFilter `json:"fields,omitempty"`
}

type LogFilter struct {
	Filter string `json:"filter"`
}

// defaultLogging, Caddy'nin tek günlük ayarı.
//
// Uygulamaya ulaşılamayınca Caddy hata satırına isteğin TAMAMINI ekler:
// ziyaretçinin adresi, sorgu metniyle birlikte yol ve başlıklar. O alan ve
// sertifika doğrulama isteğinin yolu ile tarayıcısı silinir. Adresler iletinin
// içinde de geçebildiği için "kadran" biçimi (build/caddy/privatelog) satırın
// bütününden siler. Hatanın kendisi (hangi arka uç, neden) kalır. Gerçek Caddy
// ile sınanır: build/caddy/privacy_test.go.
//
// Açılış dosyası (deploy/caddy/config.json) aynı değeri taşır; taşımasaydı
// SafeRoutes ilk okumayı reddederdi.
func defaultLogging() *Logging {
	return &Logging{Logs: map[string]LogConfig{"default": {
		Level: "INFO",
		Encoder: &LogEncoder{
			Format: "filter",
			Wrap:   &LogEncoder{Format: "kadran"},
			Fields: map[string]LogFilter{"request": {Filter: "delete"}, "uri": {Filter: "delete"}, "user_agent": {Filter: "delete"}},
		},
	}}}
}

type Apps struct {
	HTTP *HTTPApp `json:"http,omitempty"`
}

type HTTPApp struct {
	Servers map[string]*HTTPServer `json:"servers"`

	// HTTPPort ve HTTPSPort, Caddy'ye "hangi port düz HTTP, hangisi
	// HTTPS" der. Otomatik HTTPS bu bilgiyle hem ACME HTTP-01
	// dinleyicisini hem HTTP→HTTPS yönlendirmesini kurar.
	//
	// Varsayılan portlarda (80/443) yazılmıyor: Caddy zaten bunları
	// varsayıyor ve gereksiz alan, "yüklediğim şey canlıda mı"
	// karşılaştırmasına gürültü katar.
	HTTPPort  uint32 `json:"http_port,omitempty"`
	HTTPSPort uint32 `json:"https_port,omitempty"`
}

type HTTPServer struct {
	Listen []string `json:"listen"`
	Routes []Route  `json:"routes,omitempty"`
	// Errors, vekilin kendi hatasında (uygulamaya ulaşılamadı) gösterilen
	// sayfalar. Uygulamanın yazdığı yanıtlar buraya düşmez.
	Errors *HTTPErrors `json:"errors,omitempty"`
}

type HTTPErrors struct {
	Routes []Route `json:"routes"`
}

type Route struct {
	Match  []Match   `json:"match,omitempty"`
	Handle []Handler `json:"handle"`
	// Terminal, eşleşen isteğin sonraki rotalara düşmesini engeller.
	Terminal bool `json:"terminal,omitempty"`
}

type Match struct {
	Host []string `json:"host,omitempty"`
}

// Handler, üretilebilen işleyicilerin KAPALI kümesidir.
//
// Tek bir yapıda birleşiyorlar çünkü Caddy onları `handler` alanına göre
// ayırt ediyor. `omitempty` sayesinde kullanılmayan alanlar JSON'a hiç
// girmiyor.
type Handler struct {
	Handler string `json:"handler"`

	// reverse_proxy
	Upstreams []Upstream `json:"upstreams,omitempty"`

	// static_response
	StatusCode int    `json:"status_code,omitempty"`
	Body       string `json:"body,omitempty"`
	// Başlıklar yönlendirme ve uyanma sayfası için sabittir.
	Headers map[string][]string `json:"headers,omitempty"`

	// encode
	//
	// Encodings, Caddy'nin "hangi kodlayıcıları kullanabilirsin"
	// listesidir; değerler kodlayıcı yapılandırmasıdır ve varsayılanlar
	// bizim için doğru olduğundan boş nesne geçiliyor.
	//
	// ⚠ Yalnızca özel derlememizde BULUNAN kodlayıcılar yazılabilir.
	// Olmayan bir kodlayıcı istenirse Caddy yapılandırmanın TAMAMINI
	// reddeder ve o an canlı olan bütün rotalar düşer.
	Encodings map[string]struct{} `json:"encodings,omitempty"`
	Prefer    []string            `json:"prefer,omitempty"`

	// kadran_traffic
	Key   string `json:"key,omitempty"`
	Wake  bool   `json:"wake,omitempty"`
	Gated bool   `json:"gated,omitempty"`

	// kadran_gate
	SHA256 string `json:"sha256,omitempty"`

	// kadran_limit; sayacı Key ile bulunur.
	PerMinute uint32 `json:"per_minute,omitempty"`
}

// Upstream, vekilin bağlanacağı arka uçtur.
//
// ⚠ `Dial` ÇAĞIRANDAN ALINMAZ; NewUpstream tarafından KURULUR.
// Serbest bir dize olsaydı, ele geçirilmiş bir kadrand oraya
// `unix//run/kadran-exec/exec.sock` yazıp ayrıcalıklı executor'ı
// internete açabilirdi. (Bugün ayrıca dosya izinleri de engelliyor —
// Caddy `kadran` grubunda değil — ama iki savunma bir savunmadan iyi ve
// bu, K-050'nin yazılı yükümlülüğü.)
type Upstream struct {
	Dial string `json:"dial"`
}

// NewUpstream, doğrulanmış bir IP ve porttan arka uç adresi KURAR.
//
// IP `netip.ParseAddr` ile ayrıştırılıyor: sonuç gerçekten bir adres
// değilse hata döner. Böylece `unix//…`, `localhost`, bir DNS adı veya
// şema taşıyan bir dize buradan GEÇEMEZ — temsil edilemez.
func NewUpstream(ip string, port uint32) (Upstream, error) {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return Upstream{}, fmt.Errorf(
			"upstream address must be an IP (%q) — names, schemes or socket paths are not accepted", ip)
	}
	if addr.Is4In6() {
		addr = addr.Unmap()
	}
	if !addr.IsGlobalUnicast() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.Zone() != "" {
		return Upstream{}, fmt.Errorf("upstream address must be a non-loopback unicast IP (%q)", ip)
	}
	if port == 0 || port > 65535 {
		return Upstream{}, fmt.Errorf("upstream port must be between 1 and 65535 (%d)", port)
	}
	// netip.AddrPort, IPv6'yı köşeli parantezle doğru biçimlendirir.
	return Upstream{Dial: netip.AddrPortFrom(addr, uint16(port)).String()}, nil
}

// AppRoute, tek bir uygulamanın trafik tanımıdır.
type AppRoute struct {
	Asleep    bool
	AppID     string
	Domain    string
	Upstreams []Upstream
	// Traffic, uygulamanın trafik sayaçlarının anahtarı (TrafficKey). Boşsa
	// sayılmaz.
	Traffic string
	// Gate, uygulamanın önündeki parolanın SHA-256'sı (64 hex); boşsa herkese
	// açık.
	Gate string
	// Limit, bir ziyaretçinin dakikadaki istek sınırı (K-210); 0 yok.
	Limit uint32
	// Maintenance doluysa istek uygulamaya gitmez, bu sayfa gösterilir (K-220).
	// Hedef, sayaç ve sınır o zaman boştur: bakım yanıtı trafik sayılmaz.
	Maintenance *SitePage
	// Error, uygulamaya ulaşılamayınca gösterilen sayfa; nil ise Caddy'nin boş 502'si.
	Error *SitePage
	// Redirects, bu rotanın Domain alanına 308 ile yönlenen adlardır (verilen
	// sırayla). Her ad geçerli bir alan adı olmalı ve hiçbir domaine ya da
	// başka bir yönlendirmeye eşit olmamalı; aksi hâlde BuildConfig hata verir.
	Redirects []string
}

// redirectStatus, yönlendirme rotasının TEK durum kodu: yöntemi ve gövdeyi
// koruyan kalıcı yönlendirme.
const redirectStatus = 308

// redirectLocation, yönlendirmenin TEK Location şablonudur. Değişken kısım
// yalnız {http.request.uri}; build/caddy/redirect_test.go bunun istek
// yolundaki yer tutucuları yeniden açmadığını ölçer. to doğrulanmış bir
// alan adıdır.
func redirectLocation(to string) string {
	return "https://" + to + "{http.request.uri}"
}

// redirectRoute, from adından to domainine giden TEK yönlendirme rotasıdır;
// from ve to doğrulanmış olmalı.
func redirectRoute(from, to string) Route {
	return Route{
		Match: []Match{{Host: []string{from}}},
		Handle: []Handler{{
			Handler:    "static_response",
			StatusCode: redirectStatus,
			Headers:    map[string][]string{"Location": {redirectLocation(to)}},
		}},
		Terminal: true,
	}
}

// BuildOptions, üretilecek yapılandırmanın girdileridir.
type BuildOptions struct {
	Admin  Admin
	Routes []AppRoute
	// HTTPPort ve HTTPSPort sıfır bırakılırsa Caddy'nin varsayılanları
	// (80/443) geçerli olur.
	//
	// Sunucu YALNIZCA HTTPS portunu dinler; HTTPPort, Caddy'nin kendi
	// kurduğu yönlendirme/ACME dinleyicisi içindir. Gerekçe BuildConfig
	// içindeki nottadır.
	HTTPPort  uint32
	HTTPSPort uint32
}

var errNoAdmin = errors.New(
	"the admin block is required — a config loaded without it locks kadrand out of Caddy for good")

// BuildConfig, uygulama tanımlarından tam Caddy yapılandırmasını üretir.
//
// Sıralama BELİRLENİMLİ: rotalar app_id'ye göre sıralanıyor. Aksi hâlde
// aynı durumdan iki farklı JSON çıkar ve "yüklediğim şey canlıda mı"
// karşılaştırması gürültüye boğulurdu.
func BuildConfig(opts BuildOptions) (*Config, error) {
	if opts.Admin.Listen == "" {
		return nil, errNoAdmin
	}

	cfg := &Config{
		Admin:   opts.Admin,
		Logging: defaultLogging(),
	}
	if len(opts.Routes) == 0 {
		return cfg, nil
	}

	routes := append([]AppRoute(nil), opts.Routes...)
	sort.Slice(routes, func(i, j int) bool { return routes[i].AppID < routes[j].AppID })

	out := make([]Route, 0, len(routes))
	var failed []Route // hata sayfaları
	seen := make(map[string]string, len(routes))
	counted := make(map[string]string, len(routes))
	for _, r := range routes {
		if r.Domain == "" {
			// Alan adı olmayan uygulama geçerli — yalnızca iç ağdan
			// erişilir ve vekilde hiç görünmez.
			continue
		}
		if prev, dup := seen[r.Domain]; dup {
			return nil, fmt.Errorf(
				"domain %q is assigned to two apps (%s and %s) — "+
					"which one wins would depend on order", r.Domain, prev, r.AppID)
		}
		seen[r.Domain] = r.AppID

		if r.Maintenance != nil && (!r.Maintenance.Valid() || r.Asleep || len(r.Upstreams) != 0 || r.Traffic != "" || r.Limit != 0 || r.Error != nil) {
			return nil, fmt.Errorf("invalid maintenance page for %q", r.Domain)
		}
		if r.Error != nil && (!r.Error.Valid() || r.Asleep) {
			return nil, fmt.Errorf("invalid error page for %q", r.Domain)
		}
		if r.Asleep && (len(r.Upstreams) != 0 || r.Traffic == "") {
			return nil, fmt.Errorf("invalid sleeping route for %q", r.Domain)
		}
		if !r.Asleep && r.Maintenance == nil && len(r.Upstreams) == 0 {
			return nil, fmt.Errorf(
				"no upstream for %s — a route that sends traffic nowhere "+
					"would silently turn the app into a 502", r.AppID)
		}
		var handle []Handler
		if r.Traffic != "" {
			if !validTrafficKey(r.Traffic) {
				return nil, fmt.Errorf("invalid traffic key for %q", r.Domain)
			}
			if prev, dup := counted[r.Traffic]; dup {
				return nil, fmt.Errorf("traffic key of %q is already used by %q", r.Domain, prev)
			}
			counted[r.Traffic] = r.Domain
			// Uyanıkken trafik raporu retleri de içerir. Etkinliği kapı başlatır.
			if !r.Asleep {
				handle = append(handle, Handler{Handler: trafficHandler, Key: r.Traffic, Gated: r.Gate != ""})
			}
		}
		if r.Limit != 0 {
			if !ValidRequestLimit(r.Limit) || r.Traffic == "" {
				return nil, fmt.Errorf("invalid request limit for %q", r.Domain)
			}
			handle = append(handle, Handler{Handler: limitHandler, Key: r.Traffic, PerMinute: r.Limit})
		}
		if r.Gate != "" {
			if !ValidGate(r.Gate) {
				return nil, fmt.Errorf("invalid gate for %q", r.Domain)
			}
			// Vekilden önce: parolasız istek uygulamaya ulaşmaz.
			handle = append(handle, Handler{Handler: gateHandler, SHA256: r.Gate})
		}
		if r.Error != nil {
			failed = append(failed, Route{Match: []Match{{Host: []string{r.Domain}}}, Handle: []Handler{r.Error.handler(errorRetry)}, Terminal: true})
		}
		switch {
		case r.Maintenance != nil:
			handle = append(handle, r.Maintenance.handler(maintenanceRetry))
		case r.Asleep:
			handle = append(handle, Handler{Handler: trafficHandler, Key: r.Traffic, Wake: true}, wakingPage())
		default:
			// Sıkıştırma vekilden önce gelmeli, yoksa yanıt çoktan yazılmış olur.
			handle = append(handle, encodeHandler(), Handler{Handler: "reverse_proxy", Upstreams: r.Upstreams})
		}
		out = append(out, Route{Match: []Match{{Host: []string{r.Domain}}}, Handle: handle, Terminal: true})
	}

	if len(out) == 0 {
		return cfg, nil
	}

	// Yönlendirmeler domain rotalarından SONRA: önce bütün domainler
	// bilinmeli ki bir ad herhangi bir domaine eşitse HATA verilebilsin.
	for _, r := range routes {
		if r.Domain == "" {
			continue
		}
		for _, from := range r.Redirects {
			if !ValidDomain(from) || !ValidDomain(r.Domain) {
				return nil, fmt.Errorf("invalid redirect %q -> %q", from, r.Domain)
			}
			if prev, dup := seen[from]; dup {
				return nil, fmt.Errorf(
					"redirect name %q is already used by %s — "+
						"which one wins would depend on order", from, prev)
			}
			seen[from] = r.AppID
			out = append(out, redirectRoute(from, r.Domain))
		}
	}

	app := &HTTPApp{Servers: map[string]*HTTPServer{
		serverName: {
			// ⚠ YALNIZCA HTTPS portu — düz HTTP portu KASTEN yok.
			//
			// Tek sunucu iki portu da dinlediğinde Caddy o sunucu için
			// otomatik HTTP→HTTPS yönlendirmesi eklemez ve rotalar düz
			// HTTP üzerinde de yanıt verir. Gerçek sunucuda ölçüldü:
			// site geçerli sertifikayla HTTPS 200 dönerken aynı içeriği
			// http:// üzerinden de ŞİFRESİZ 200 ile veriyordu.
			//
			// Portu bırakmak yetenek kaybı değil: Caddy kendi :80
			// sunucusunu kuruyor ve o sunucu hem ACME HTTP-01
			// doğrulamasını karşılıyor hem yönlendirmeyi yapıyor.
			Listen: []string{
				":" + strconv.FormatUint(uint64(portOr(opts.HTTPSPort, 443)), 10),
			},
			Routes: out,
		},
	}}

	if len(failed) > 0 {
		app.Servers[serverName].Errors = &HTTPErrors{Routes: failed}
	}

	// Varsayılan dışı portlar Caddy'ye AYRICA söylenmeli: yönlendirmenin
	// hedefini bu alanlardan hesaplıyor. Boş bırakılsaydı 443'ü varsayar
	// ve yanlış porta yönlendirirdi — üstelik sessizce, çünkü HTTPS
	// tarafı yine çalışırdı.
	app.HTTPPort = opts.HTTPPort
	app.HTTPSPort = opts.HTTPSPort

	cfg.Apps = &Apps{HTTP: app}
	return cfg, nil
}

// encodeHandler, yanıtları istemciye giderken sıkıştırır.
//
// ⚠ Neden ZORUNLU: Caddy'nin vekil taşıyıcısı upstream'den gzip isteyip
// yanıtı ŞEFFAF biçimde açıyor. Bu işleyici olmasaydı, upstream düzgün
// sıkıştırma yapsa bile Caddy açtığı gövdeyi DÜZ METİN gönderirdi.
// Gerçek sunucuda ölçüldü: aynı JS paketi doğrudan nginx'ten gzip'li
// gelirken Caddy üzerinden 311929 bayt sıkıştırmasız geliyordu.
//
// brotli YOK: stok Caddy'de bulunmuyor, eklenti gerektiriyor. zstd
// muadili sıkıştırma oranı veriyor ve derlememizde MEVCUT (ölçüldü:
// `kadran-caddy list-modules` → http.encoders.gzip, http.encoders.zstd).
//
// `prefer` sırası belirlenimli: aksi hâlde aynı istemciye iki farklı
// kodlama dönebilir ve ara önbellekler Vary hesabını şaşırırdı.
func encodeHandler() Handler {
	return Handler{
		Handler:   "encode",
		Encodings: map[string]struct{}{"zstd": {}, "gzip": {}},
		Prefer:    []string{"zstd", "gzip"},
	}
}

// serverName, ürettiğimiz tek HTTP sunucusunun adı.
//
// Sabit: ad üretilebilir olsaydı, iki yükleme arasında sunucu adı değişip
// eski sunucu ortada kalabilirdi.
const serverName = "kadran"

func portOr(v, fallback uint32) uint32 {
	if v == 0 {
		return fallback
	}
	return v
}

func wakingPage() Handler {
	return Handler{Handler: "static_response", StatusCode: 503,
		Headers: map[string][]string{"Retry-After": {"5"}, "Cache-Control": {"no-store"}, "Content-Type": {"text/html; charset=utf-8"}},
		Body:    `<!doctype html><meta charset="utf-8"><meta http-equiv="refresh" content="3"><title>Waking up</title><p>This app is waking up. Retrying in 3 seconds.</p>`}
}
