// Command kadran-caddy, Kadran'ın ters vekilidir: Caddy'nin YALNIZCA
// ihtiyaç duyulan modülleriyle derlenmiş hâli.
//
// ── NEDEN STOK CADDY DEĞİL ──────────────────────────────────────────
//
// Kadrand no longer writes to Caddy's raw admin socket. The separate
// kadran-proxy broker accepts only typed routes and owns that capability.
// The original raw-admin capability was measured:
//
//	POST /load ile şu yapılandırma yüklendi:
//	  file_server{ root: /var/lib/caddy/.local/share/caddy, browse: {} }
//	ve Caddy'nin veri dizinindeki dosya düz HTTP üzerinden SERVİS EDİLDİ.
//
// O dizinde alan adlarının TLS ÖZEL ANAHTARLARI durur. Yani stok Caddy
// ile "kadrand ters vekili yapılandırabilir" yetkisi, sessizce "kadrand
// ele geçirilirse alan adının özel anahtarı çalınabilir" demek oluyordu.
//
// Karşı önlem olarak veri dizinini kısıtlamak İŞE YARAMAZ: `file_server`
// dosyayı Caddy'nin KENDİ kimliğiyle okuyor — aynı süreç, aynı uid.
// Süreç içinde sınır yok, systemd sertleştirmesi de yardım etmez çünkü
// Caddy o dizini okuyabilmek zorunda.
//
// Module exclusions reduce surface but do not establish a file-read boundary:
// Caddy v2.11.4's core static_response expands {file.<path>} too. The regression
// in security_test.go demonstrates this with a synthetic file. A separate
// rootless broker and Unix permissions therefore enforce the boundary.
//
// ── Neden ayrı bir Go modülü? ───────────────────────────────────────
//
// Caddy'nin bağımlılık ağacı büyük. Ana modüle eklemek kadran'ın
// go.mod'unu ve `go test ./...` süresini gereksiz yere şişirirdi;
// ayrıca bu binary kadran'ın üç binary'siyle aynı sürüm döngüsünde
// DEĞİL.
//
// ⚠ Faz 2 notu: DNS-01 için `caddy-dns/cloudflare` eklentisi buraya
// eklenecek. xcaddy tek başına yetmiyordu zaten — standart modülleri
// ÇIKARMAK için özel bir main.go şart, xcaddy yalnızca ekleyebiliyor.
package main

import (
	caddycmd "github.com/caddyserver/caddy/v2/cmd"

	// ── Çekirdek ────────────────────────────────────────────────────
	//
	// caddyhttp; http uygulamasını, yönlendirme eşleştiricilerini ve
	// `static_response`ı getirir. It can read files through placeholders;
	// kadran-proxy cannot emit that handler or an arbitrary response body.
	_ "github.com/caddyserver/caddy/v2/modules/caddyevents"
	_ "github.com/caddyserver/caddy/v2/modules/caddyevents/eventsconfig"
	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp"

	// ── Ters vekil: bu binary'nin var olma sebebi ───────────────────
	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp/headers"
	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp/reverseproxy"
	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp/rewrite"

	// ── Sıkıştırma (dosya sistemine dokunmaz) ───────────────────────
	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp/encode"
	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp/encode/gzip"
	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp/encode/zstd"

	// ── TLS / ACME ──────────────────────────────────────────────────
	//
	// filestorage ZORUNLU: sertifikaların diske yazıldığı yer orası.
	// Onsuz Caddy her yeniden başlatmada yeni sertifika ister ve
	// Let's Encrypt oran sınırına çarpar.
	_ "github.com/caddyserver/caddy/v2/modules/caddypki"
	_ "github.com/caddyserver/caddy/v2/modules/caddytls"
	_ "github.com/caddyserver/caddy/v2/modules/caddytls/standardstek"
	_ "github.com/caddyserver/caddy/v2/modules/filestorage"

	// ── Trafik sayaçları (K-180): yalnız bellekte ───────────────────
	_ "github.com/erkanrzgc/kadran/build/caddy/traffic"

	// ── Ziyaretçi başına istek sınırı (K-210): yalnız bellekte ──────
	_ "github.com/erkanrzgc/kadran/build/caddy/limit"

	// ── Uygulamanın önündeki parola (K-193) ─────────────────────────
	_ "github.com/erkanrzgc/kadran/build/caddy/gate"

	// ── Günlükleme ──────────────────────────────────────────────────
	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp/logging"
	_ "github.com/caddyserver/caddy/v2/modules/logging"
	// JSON biçimi, ziyaretçi adresleri silinmiş (K-180).
	_ "github.com/erkanrzgc/kadran/build/caddy/privatelog"
)

// ── KASTEN DIŞARIDA BIRAKILANLAR ────────────────────────────────────
//
// This list reduces the Caddy binary's surface. The authorization boundary is
// the typed broker, whose accepted input must remain closed when modules change.
//
//	caddyhttp/fileserver  — file_server + browse. ÖLÇÜLDÜ: TLS özel
//	                        anahtarlarını servis edebiliyor. Bu binary'nin
//	                        var olma sebebi budur.
//	caddyhttp/templates   — `include` ve `readFile` eylemleriyle dosya
//	                        okuyabiliyor; aynı sınıf.
//	caddyfs               — dosya sistemi soyutlaması; yukarıdakileri
//	                        besliyor.
//	caddypki/acmeserver   — Kadran bir ACME SUNUCUSU değil, istemcisi.
//	                        Çalıştırmadığımız bir sunucuyu binary'de
//	                        taşımak yalnızca yüzey ekler.
//	reverseproxy/fastcgi  — PHP-FPM köprüsü; Kadran konteynere HTTP ile
//	                        konuşur.
//	caddyhttp/caddyauth   — kimlik doğrulama Kadran'da SSH katmanında.
//	caddyhttp/push        — HTTP/2 server push, tarayıcılarca terk edildi.
//	metrics, tracing      — Faz 3'ün işi; o zaman ölçülerek eklenir.
func main() {
	caddycmd.Main()
}
