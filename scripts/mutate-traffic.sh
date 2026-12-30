#!/usr/bin/env bash
# Canlı trafik sayaçlarının (K-180) testleri GERÇEKTEN bir şey koruyor mu?
#
# En pahalı bozulma ziyaretçi adresinin kalması ya da sızması: izin bitince
# silinmeyen tablo, sorulmadan dönen adres, günlüğe ya da sayfa listesine düşen
# kimlik. Sonra yanlış sayı gelir: 60 saniyelik pencere, saatin geri alınması.
#
# İki modül: sayaçlar Caddy'nin içinde (build/caddy/traffic, kendi go.mod'u
# var), okuyan taraf kök modülde (internal/proxydrv/traffic.go,
# internal/api/traffic.go). Sayfanın kendisi mutate-desktop.sh'ta.
#
# Düzenek mutate-proxyguard.sh'tan: tek eşleşme şartı (K-127), yeşil taban
# şartı, derleme kapısı (K-096).
set -uo pipefail

cd "$(dirname "$0")/.."
SAYAC=build/caddy/traffic
GUNLUK=build/caddy/privatelog
VEKIL=internal/proxydrv/traffic.go
ISTEMCI=internal/proxydrv/client.go
API=internal/api/traffic.go
FILES="$SAYAC/admin.go $SAYAC/handler.go $SAYAC/path.go $SAYAC/report.go $SAYAC/store.go $GUNLUK/encoder.go $VEKIL $ISTEMCI $API"

YEDEK=$(mktemp -d)
for f in $FILES; do mkdir -p "$YEDEK/$(dirname "$f")"; cp "$f" "$YEDEK/$f"; done
restore() { for f in $FILES; do cp "$YEDEK/$f" "$f"; done; }
trap 'restore; rm -rf "$YEDEK"' EXIT

fail=0

# Dosyanın modülündeki testler; ek değişkenler go test'e gider.
kos() {
    case "$1" in
        build/*) (cd "${SAYAC%/*}" && go test -count=1 "${@:2}" ./traffic ./privatelog) ;;
        *) go test -count=1 "${@:2}" ./internal/proxydrv/ ./internal/api/ ;;
    esac
}
# Kök modülün iki paketinde yalnız trafik testleri: hepsi dakikalar sürer.
SECIM='Traffic|RequestDetails'
testler() { case "$1" in build/*) kos "$1" ;; *) kos "$1" -run "$SECIM" ;; esac; }

# Taban YEŞİL olmalı: kırmızı bir taban her mutantı "yakalandı" gösterirdi.
for f in "$SAYAC/store.go" "$VEKIL"; do
    if ! testler "$f" >/dev/null 2>&1; then
        echo "!! TABAN KIRMIZI: mutasyonsuz kodda $f testleri düşüyor — ölçüm YAPILMADI"
        exit 1
    fi
done

# mutate <ad> <dosya> <python-ifadesi>
mutate() {
    local name="$1" file="$2" expr="$3"
    restore
    if ! python -c "
import io,sys
class _S(str):
    def replace(self,a,b,*r):
        # TEK eşleşme şart (K-127).
        n=self.count(a)
        if n!=1:
            sys.stderr.write('REPLACE '+str(n)+' KEZ ESLESTI (1 olmali): '+repr(a[:70])+chr(10))
            sys.exit(8)
        return _S(str.replace(self,a,b,*r))
p='$file'
s=_S(io.open(p,encoding='utf-8').read())
o=s
$expr
if s==o:
    sys.exit(9)
io.open(p,'w',encoding='utf-8',newline='\n').write(s)
"; then
        echo "  !! MUTASYON UYGULANAMADI: $name — betik bozuk, ölçüm YAPILMADI"
        fail=1
        return
    fi

    # MUTANT DERLENMELİ (K-096): derlenmeyen mutant sahte "yakalandı" üretir.
    local build_out
    if ! build_out=$(kos "$file" -run '^$' 2>&1); then
        echo "  !! MUTANT DERLENMİYOR: $name — ölçüm YAPILMADI. Derleyici:"
        echo "$build_out" | grep -vE '^(#|FAIL|ok)' | head -3 | sed 's/^/       /'
        fail=1
        return
    fi

    if testler "$file" >/dev/null 2>&1; then
        echo "  KIRMIZI OLMADI: $name"
        fail=1
    else
        echo "  yakalandı: $name"
    fi
}

echo "== Adresler: yalnız izinliyken, en çok bir dakika =="
mutate "izin yokken de adres toplanıyor" "$SAYAC/store.go" \
    "s=s.replace('if r.IP.IsValid() && r.At.Before(s.until) {','if r.IP.IsValid() {',1)"
mutate "izin bitince adresler silinmiyor" "$SAYAC/store.go" \
    "s=s.replace('\tif !time.Now().Before(s.until) {','\tif false {',1)"
mutate "bitmiş izin yenilenince eski adresler geri geliyor" "$SAYAC/store.go" \
    "s=s.replace('\tif !now.Before(s.until) {','\tif false {',1)"
mutate "uygulama kalkınca adresler bellekte kalıyor" "$SAYAC/store.go" \
    "s=s.replace('\t\ts.timer.Stop()\n\t}\n\ts.wipe()\n','\t\ts.timer.Stop()\n\t}\n',1)"
mutate "dolu tabloda en yeni ziyaretçi siliniyor" "$SAYAC/store.go" \
    "s=s.replace('if v.seen.Before(s.visitors[oldest].seen) {','if v.seen.After(s.visitors[oldest].seen) {',1)"
mutate "bir dakikadan eski adres gösteriliyor" "$SAYAC/report.go" \
    "s=s.replace('if now.Sub(v.seen) > ipTTL {','if now.Sub(v.seen) > 100*ipTTL {',1)"
mutate "sorulmadan adres dönüyor" "$SAYAC/report.go" \
    "s=s.replace('\t\tif withIPs {','\t\tif true {',1)"
mutate "adres ziyaretçinin yazabildiği başlıktan okunuyor" "$SAYAC/handler.go" \
    "s=s.replace('peer(r.RemoteAddr)','peer(r.Header.Get(\"X-Forwarded-For\")+\":1\")',1)"

echo "== Sayfa listesinde kimlik yok =="
mutate "e-posta yolda kalıyor" "$SAYAC/path.go" \
    "s=s.replace('strings.Contains(segment, \"@\") || ','',1)"
mutate "IPv4 yolda kalıyor" "$SAYAC/path.go" \
    "s=s.replace(' || ipv4.MatchString(segment) {',' || false && ipv4.MatchString(segment) {',1)"
mutate "IPv6 yolda kalıyor" "$SAYAC/path.go" \
    "s=s.replace('strings.Count(segment, \":\") > 1 || ','',1)"
mutate "UUID yolda kalıyor" "$SAYAC/path.go" \
    "s=s.replace('uuid.MatchString(segment) || ','false && uuid.MatchString(segment) || ',1)"
mutate "sipariş ve telefon numarası yolda kalıyor" "$SAYAC/path.go" \
    "s=s.replace('longNumber = 6','longNumber = 60',1)"
mutate "harf-rakam karışık belirteç yolda kalıyor" "$SAYAC/path.go" \
    "s=s.replace('mixedTurns = 3','mixedTurns = 30',1)"
mutate "uzun belirteç yolda kalıyor" "$SAYAC/path.go" \
    "s=s.replace('longRun = 20','longRun = 200',1)"
mutate "görünmez karakterli yol yazılıyor" "$SAYAC/path.go" \
    "s=s.replace('!unicode.IsPrint(c) })','false && !unicode.IsPrint(c) })',1)"
mutate "sayfa olmayan yanıt sayfa sayılıyor" "$SAYAC/path.go" \
    "s=s.replace('if !strings.HasPrefix(contentType, \"text/html\") {','if false {',1)"
mutate "form gönderimi sayfa açılışı sayılıyor" "$SAYAC/path.go" \
    "s=s.replace('if r.Method != http.MethodGet {','if false {',1)"

echo "== Sayılar =="
mutate "61. saniye 1. saniyenin üstüne yazılıyor" "$SAYAC/store.go" \
    "s=s.replace('slots = seconds + 1','slots = seconds',1)"
mutate "saat geri alınınca gelecekteki dilimler sayılıyor" "$SAYAC/store.go" \
    "s=s.replace('return at <= step && step-at < parts','return step-at < parts',1)"
mutate "4xx sunucu hatası sayılıyor" "$SAYAC/store.go" \
    "s=s.replace('case r.Status >= 500 && ','case r.Status >= 400 && ',1)"
mutate "4xx yanıtlar ayrıca sayılmıyor" "$SAYAC/store.go" \
    "s=s.replace('case r.Status >= 400 && ','case r.Status >= 600 && ',1)"
mutate "reddedilen CONNECT uzun bağlantı sayılıyor" "$SAYAC/handler.go" \
    "s=s.replace('tunnel && status < http.StatusMultipleChoices','tunnel',1)"
mutate "ziyaretçi gelecekte görülmüş yazılıyor" "$SAYAC/report.go" \
    "s=s.replace('min(v.seen.Unix(), unix)','v.seen.Unix()',1)"
mutate "bir dakikadan uzun yanıt tam bir dakika görünüyor" "$SAYAC/report.go" \
    "s=s.replace('return low + time.Microsecond','return low',1)"
mutate "4xx sayısı istemciye gitmiyor" "$API" \
    "s=s.replace('t.Client','0*t.Client',1)"
mutate "süresi ölçülen yanıt sayısı istemciye gitmiyor" "$API" \
    "s=s.replace('t.Timed','0*t.Timed',1)"
mutate "WebSocket süresi yanıt süresine katılıyor" "$SAYAC/store.go" \
    "s=s.replace('\tif r.Stream {','\tif false {',1)"
mutate "sayaç taşınca sıfırdan başlıyor" "$SAYAC/store.go" \
    "s=s.replace('if sum := a + b; sum >= a {','if sum := a + b; true || sum >= a {',1)"
mutate "bitmemiş saniye gösteriliyor" "$SAYAC/report.go" \
    "s=s.replace('at := unix - seconds + int64(i)','at := unix - seconds + 1 + int64(i)',1)"
mutate "sayfa listesi sınırsız" "$SAYAC/report.go" \
    "s=s.replace('head(r.Pages, maxReportPages)','head(r.Pages, len(r.Pages))',1)"
mutate "103 gibi ara yanıt sonuç sayılıyor" "$SAYAC/handler.go" \
    "s=s.replace('if code >= http.StatusOK || code == http.StatusSwitchingProtocols {','if code > 0 {',1)"
mutate "HTTP/2 WebSocket'i uzun bağlantı sayılmıyor" "$SAYAC/handler.go" \
    "s=s.replace('Stream: tunnel &&','Stream: false && tunnel &&',1)"
mutate "uygulamaya ulaşılamayınca yanlış kod sayılıyor" "$SAYAC/handler.go" \
    "s=s.replace('return failed.StatusCode','return http.StatusInternalServerError',1)"
mutate "kaldırılan uygulamanın sayaçları silinmiyor" "$SAYAC/handler.go" \
    "s=s.replace('_, err := scopes.Delete(h.Key)\n\treturn err','return nil',1)"
mutate "biçimsiz anahtar sayaç açıyor" "$SAYAC/handler.go" \
    "s=s.replace('if !validKey.MatchString(h.Key) {','if false {',1)"
mutate "tanınmayan sorgu alanı kabul ediliyor" "$SAYAC/admin.go" \
    "s=s.replace('\t\tdefault:\n\t\t\treturn \"\", false, invalid','\t\tdefault:\n\t\t\tcontinue',1)"

echo "== Günlükte adres yok =="
mutate "IPv6 günlükte kalıyor" "$GUNLUK/encoder.go" \
    "s=s.replace('s == \"::\" || ','true || s == \"::\" || ',1)"
mutate "IPv4 günlükte kalıyor" "$GUNLUK/encoder.go" \
    "s=s.replace('containers.Contains(ip)) {','containers.Contains(ip) || true) {',1)"
mutate "With ile türeyen günlük süzülmüyor" "$GUNLUK/encoder.go" \
    "s=s.replace('return &Encoder{logging.JSONEncoder{Encoder: e.Encoder.Clone(), LogEncoderConfig: e.LogEncoderConfig}}','return e.Encoder.Clone()',1)"

echo "== Okuyan taraf: ele geçmiş Caddy'nin yanıtı =="
mutate "silinip kurulan uygulama eskisinin sayılarını görüyor" "$VEKIL" \
    "s=s.replace('appID, created.UnixNano())','appID, created.UnixNano()*0)',1)"
mutate "tanınmayan alan kabul ediliyor" "$VEKIL" \
    "s=s.replace('\tdec.DisallowUnknownFields()\n\tif err','\tif err',1)"
mutate "yanıt boyu sınırsız" "$VEKIL" \
    "s=s.replace('if len(raw) > maxTrafficReport {','if false {',1)"
mutate "istenmeyen adres kabul ediliyor" "$VEKIL" \
    "s=s.replace('if !withIPs && len(t.Visitors) > 0 {','if false {',1)"
mutate "adres diye herhangi bir metin kabul ediliyor" "$VEKIL" \
    "s=s.replace('err != nil || ip.Zone() != \"\" || ','err != nil && false || ip.Zone() != \"\" || ',1)"
mutate "başka uygulamanın sayfaları kabul ediliyor" "$VEKIL" \
    "s=s.replace('validTrafficKey(k) && (key == \"\" || k == key)','validTrafficKey(k)',1)"
mutate "istekten çok hata kabul ediliyor" "$VEKIL" \
    "s=s.replace('if n > t.Requests[i] {','if n > t.Requests[i] && false {',1)"
mutate "biçimsiz yol kabul ediliyor" "$VEKIL" \
    "s=s.replace('!validTrafficPath(p.Path)','false',1)"
mutate "vekilin hata gövdesi günlüğe düşüyor" "$ISTEMCI" \
    "s=s.replace('isTraffic(path)','false && isTraffic(path)',1)"
mutate "kaydı silinmiş uygulamanın adresleri dönüyor" "$API" \
    "s=s.replace('if app, ok := names[v.Key]; ok {','if app, ok := names[v.Key]; ok || true {',1)"
mutate "olmayan uygulama bütün sunucuyu gösteriyor" "$API" \
    "s=s.replace('if req.GetAppId() != \"\" && asked == \"\" {','if false {',1)"
mutate "okuma hatasının ayrıntısı istemciye gidiyor" "$API" \
    "s=s.replace('return nil, status.Error(codes.Internal, msgNoTraffic)\n\t}\n\treturn trafficToProto','return nil, status.Error(codes.Internal, err.Error())\n\t}\n\treturn trafficToProto',1)"

restore
echo
[ "$fail" -ne 0 ] && { echo 'SONUÇ: en az bir mutasyon yakalanmadı.'; exit 1; }
echo "SONUÇ: tüm mutasyonlar yakalandı."
