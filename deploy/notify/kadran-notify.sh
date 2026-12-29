#!/usr/bin/env bash
#
# Kadran alarm GÖNDERİCİSİ — alarmları Telegram, Gmail, Discord ve Slack'e iletir.
#
# ── Neden AYRI bir süreç (K-108) ─────────────────────────────────────
#
# kadrand `IPAddressDeny=any` taşıyor ve dışarı çıkamıyor (K-092'de
# kontrol gruplu ölçüldü). Bu kasıtlı: ele geçirilen bir kontrol
# düzlemi dışarı veri sızdıramasın. Uzak yedekte kurulan desen burada
# da geçerli: ağ yetkisi, işi tek şey olan ayrı bir birimde.
#
# ── Ne OKUYOR ────────────────────────────────────────────────────────
#
# kadrand'nin journal'ındaki `msg=ALARM` satırlarını. Kenar tetikleme
# (tekilleştirme, kalıcı durum) kadrand'de ve veritabanında yapılıyor;
# journal'a yalnızca GEÇİŞLER düşüyor. Bu betik o alarmlar için yeni bir
# karar vermiyor, yalnızca taşıyor.
#
# Bir de kadrand'nin kendisi, kadran-exec ve kadran-caddy çöktü mü,
# çalışıyor mu — kadrand kendi ölümünü bildiremez (K-110, `servisler`).
# Bunun kararı burada, kalıcı durumu bu birimin durum dizininde.
#
# ── Anahtarlar kadrand'den SAKLI ─────────────────────────────────────
#
# Birim `DynamicUser=yes` ve `LoadCredential=` ile koşuyor. Anahtar
# dosyası `/etc/kadran/notify.conf` 0600 root:root olabilir; systemd onu
# root olarak okuyup YALNIZCA bu birime veriyor. `kadran` kullanıcısı
# dosyayı okuyamıyor (ölçüldü). Ele geçirilen bir kadrand sahte alarm
# yazabilir (zaten yazabiliyordu) ama sizin adınıza mesaj ATAMAZ.
#
# ── Kanallar birbirini durdurmaz (K-185) ─────────────────────────────
#
# Her kanal kendi alt kabuğunda, kendi imleçleri ve servis durumuyla
# koşar. Gmail'in parolası iptal edilince Telegram aynı alarmı yeniden
# almaz, Gmail de düzelince kaçırdığını alır.
#
# Kipler:
#   izle          yeni ALARM satırlarını ve çekirdek servis durumunu
#                 gönder (zamanlayıcı bunu koşar)
#   hata <birim>  bir birimin başarısız olduğunu bildir (OnFailure=)
#   dene [kanal]  deneme mesajı gönder
#   kanallar      bu göndericinin tanıdığı kanalları yaz
#   sohbet-bul    bota yazan sohbetlerin kimliklerini listele (root)
set -uo pipefail

# ── Günlük seviyeleri ────────────────────────────────────────────────
#
# Birim `LogLevelMax=notice` taşıyor (dakikalık koşu journal'ı
# doldurmasın diye). Bu sınır betiğin DÜZ çıktısını da susturuyor —
# systemd onu info sayıyor. Ölçüldü: düz satır kayboldu, `<5>` (notice)
# ve `<3>` (err) önekli satırlar kaldı. Önek olmasa bir gönderim
# başarısız olduğunda SEBEBİ görünmezdi; yalnızca systemd'nin
# "Failed with result" satırı kalırdı.
#
# Önek yalnızca journal'a yazarken ekleniyor ($JOURNAL_STREAM systemd
# tarafından konuyor); elle koşarken terminalde "<5>" görünmesin.
if [[ -n "${JOURNAL_STREAM:-}" ]]; then
    ONEK_NOTICE="<5>"; ONEK_HATA="<3>"
else
    ONEK_NOTICE=""; ONEK_HATA=""
fi
# Günlük stderr'e: birimin stdout'u durum dosyasıdır (`durum_yaz`).
log() { echo "${ONEK_NOTICE}kadran-notify: $*" >&2; }
die() { echo "${ONEK_HATA}kadran-notify: ERROR: $*" >&2; exit 1; }

TANINAN_KANALLAR=(telegram gmail discord slack)
KANALLAR=()         # yapılandırılmış olanlar
declare -A SONUC=() # her_kanala bittiğinde kanal başına sonuç
declare -A BOZUK=() # yapılandırması bozuk olanlar
KANAL=telegram      # şu an koşan

TOKEN=""
CHAT_ID=""
GMAIL_KIM=""
GMAIL_PAROLA=""
GMAIL_ALICI=""
DISCORD_ADRES=""
SLACK_ADRES=""
NABIZ_URL=""
NABIZ_ANAHTAR=""

# kirp <metin> — baştaki ve sondaki boşlukları (CR dahil) atar.
kirp() {
    local s="$1"
    s="${s#"${s%%[![:space:]]*}"}"
    s="${s%"${s##*[![:space:]]}"}"
    printf '%s' "$s"
}

# ── Yapılandırma ─────────────────────────────────────────────────────
#
# systemd altında kimlik bilgisi $CREDENTIALS_DIRECTORY'den gelir. Elle
# (root olarak) koşarken doğrudan dosyadan okunur.
#
# Dosya SOURCE EDİLMİYOR, satır satır ayrıştırılıyor: yapılandırma
# dosyasını kabukta çalıştırmak, onu yazabilen birine komut çalıştırma
# yetkisi vermek olurdu.
yapilandirma_oku() {
    local conf
    if [[ -n "${CREDENTIALS_DIRECTORY:-}" ]]; then
        conf="$CREDENTIALS_DIRECTORY/notify"
    else
        conf="${KADRAN_NOTIFY_CONF:-/etc/kadran/notify.conf}"
    fi
    [[ -r "$conf" ]] || die "cannot read configuration: $conf (setup: deploy/notify/README.md)"

    local anahtar deger satir LC_ALL=C
    # IFS='=' sondaki tek '=' işaretini yutabilir. Adresin tamamını denetle.
    while IFS= read -r satir || [[ -n "$satir" ]]; do
        [[ "$satir" == *=* ]] || continue
        anahtar="${satir%%=*}"
        deger="${satir#*=}"
        # Baştaki/sondaki boşluk ve CR atılıyor. Yapıştırılan anahtarın
        # sonunda boşluk kalması canlıda İKİ kez oldu (rclone.conf ve bu
        # dosya); biçim denetimi haklı olarak reddediyordu ama kullanıcı
        # sebebini göremiyordu.
        anahtar="$(kirp "$anahtar")"
        deger="$(kirp "$deger")"
        case "$anahtar" in
            TELEGRAM_TOKEN) TOKEN="$deger" ;;
            TELEGRAM_CHAT_ID) CHAT_ID="$deger" ;;
            GMAIL_USER) GMAIL_KIM="$deger" ;;
            # Google parolayı dörtlü gruplar hâlinde gösteriyor.
            GMAIL_APP_PASSWORD) GMAIL_PAROLA="${deger// /}" ;;
            GMAIL_TO) GMAIL_ALICI="$deger" ;;
            DISCORD_WEBHOOK_URL) DISCORD_ADRES="$deger" ;;
            SLACK_WEBHOOK_URL) SLACK_ADRES="$deger" ;;
            HEARTBEAT_URL) NABIZ_URL="$deger" ;;
            HEARTBEAT_TOKEN) NABIZ_ANAHTAR="$deger" ;;
        esac
    done < "$conf"

    # Biçim denetimi. Değer ASLA yazdırılmıyor — hata iletisinde bile.
    # Bozuk bir kanal yalnızca kendini durdurur. Gmail'in değerleri curl'ün
    # yapılandırmasına tırnak içinde giriyor: tırnak ya da satır sonu yeni
    # bir curl seçeneği eklerdi, bu yüzden biçim dar.
    local eposta='^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$'
    if [[ -n "$TOKEN" ]]; then
        KANALLAR+=(telegram)
        [[ "$TOKEN" =~ ^[0-9]+:[A-Za-z0-9_-]+$ ]] ||
            bozuk telegram "TELEGRAM_TOKEN is malformed (expected the 123456:ABC… form BotFather gives)"
    fi
    if [[ -n "$GMAIL_KIM$GMAIL_PAROLA$GMAIL_ALICI" ]]; then
        KANALLAR+=(gmail)
        if ! [[ "$GMAIL_KIM" =~ $eposta && "$GMAIL_ALICI" =~ $eposta ]]; then
            bozuk gmail "GMAIL_USER and GMAIL_TO must be e-mail addresses"
        elif ! [[ "$GMAIL_PAROLA" =~ ^[a-z]{16}$ ]]; then
            bozuk gmail "GMAIL_APP_PASSWORD must be the 16-letter app password from Google, not the account password"
        fi
    fi
    if [[ -n "$DISCORD_ADRES" ]]; then
        KANALLAR+=(discord)
        [[ "$DISCORD_ADRES" =~ ^https://discord(app)?\.com/api/webhooks/[0-9]+/[A-Za-z0-9_-]+$ ]] ||
            bozuk discord "invalid DISCORD_WEBHOOK_URL"
    fi
    if [[ -n "$SLACK_ADRES" ]]; then
        KANALLAR+=(slack)
        [[ "$SLACK_ADRES" =~ ^https://hooks\.slack\.com/services/T[A-Z0-9]+/B[A-Z0-9]+/[A-Za-z0-9_-]+$ ]] ||
            bozuk slack "invalid SLACK_WEBHOOK_URL"
    fi
    (( ${#KANALLAR[@]} )) || die "no channel is set up"

    # Nabız isteğe bağlı, ama YARIM kurulmuşsa sessiz kalınmıyor: yalnızca
    # biri tanımlıysa dış kontrol hiç nabız almaz ve kullanıcı bunun
    # neden olduğunu göremezdi. Kanallar yine koşar: alarm nabızdan önemli.
    if [[ -n "$NABIZ_URL" || -n "$NABIZ_ANAHTAR" ]]; then
        if ! [[ "$NABIZ_URL" =~ ^https://[A-Za-z0-9.-]+/ping$ ]]; then
            bozuk nabiz "HEARTBEAT_URL must look like https://…/ping"
        elif ! [[ "$NABIZ_ANAHTAR" =~ ^[A-Za-z0-9]{32,}$ ]]; then
            bozuk nabiz "HEARTBEAT_TOKEN must be at least 32 letters/digits (openssl rand -hex 32)"
        fi
    fi
}

bozuk() {
    BOZUK[$1]=1
    echo "${ONEK_HATA}kadran-notify: ERROR: $2" >&2
}

# kanal_dizini — koşan kanalın kalıcı durumu. Telegram'ınki K-108'den beri
# kökte: yerinde kalınca yükseltme de geri dönüş de imleci sıfırlamıyor.
kanal_dizini() {
    local kok="${STATE_DIRECTORY:-/var/lib/kadran-notify}"
    if [[ "$KANAL" == telegram ]]; then printf '%s' "$kok"; else printf '%s/%s' "$kok" "$KANAL"; fi
}

# telegram <yöntem> [curl --data-urlencode argümanları…]
#
# Anahtar URL'nin içinde. URL argv'ye YAZILMIYOR: `curl -K -` onu
# standart girdiden okur. argv, aynı makinedeki diğer süreçlere
# /proc üzerinden görünebilir; standart girdi görünmez.
telegram() {
    local yontem="$1"; shift
    printf 'url = "https://api.telegram.org/bot%s/%s"\n' "$TOKEN" "$yontem" |
        curl -sS --max-time 20 -K - -o "$TMP/yanit" -w '%{http_code}' "$@" \
            2>"$TMP/curl.err"
}

# gonder <metin-dosyası> — koşan kanala. Başarısızlığın türü (auth, network,
# config, other) "$TMP/tur"da kalır: sayfada görünen yalnızca o.
gonder() {
    "gonder_$KANAL" "$1" || return 1
    # Mesaj gitti: zamanı yazılamasa da gönderim başarılı, yoksa alarm yinelenirdi.
    [[ -z "${STATE_DIRECTORY:-}" ]] || date +%s > "$(kanal_dizini)/son-gonderim" ||
        log "$KANAL: could not record the delivery time"
}

# gonderilemedi <tür> <kod> [yanıt] — curl'ün hatası URL'yi ve parolayı basmaz (-sS).
gonderilemedi() {
    echo "$1" > "$TMP/tur"
    echo "${ONEK_HATA}kadran-notify: $KANAL: send failed ($2): ${3:-} $(head -1 "$TMP/curl.err" 2>/dev/null)" >&2
    return 1
}

gonder_telegram() {
    [[ "$CHAT_ID" =~ ^-?[0-9]+$ ]] || {
        echo config > "$TMP/tur"
        die "TELEGRAM_CHAT_ID missing or not a number (to find it: $0 sohbet-bul)"
    }
    local kod tur
    kod="$(telegram sendMessage --data-urlencode "chat_id=$CHAT_ID" \
            --data-urlencode "text@$1")"
    case "$kod" in
        200) return 0 ;;
        401 | 404) tur=auth ;;
        "" | 000) tur=network ;;
        *) tur=other ;;
    esac
    # Telegram'ın hata gövdesi anahtarı İÇERMEZ.
    gonderilemedi "$tur" "http=${kod:-none}" "$(head -c 200 "$TMP/yanit" 2>/dev/null)"
}

# 587 ve zorunlu STARTTLS: 465 Hetzner'de kapalı (ölçüldü, K-185). Başlıklar
# ASCII, gövde base64: mesajlar emoji taşıyor.
gonder_gmail() {
    local kod tur
    {
        printf 'From: Kadran <%s>\nTo: <%s>\nSubject: Kadran: %s\nDate: %s\n' \
            "$GMAIL_KIM" "$GMAIL_ALICI" "${SUNUCU//[^A-Za-z0-9._-]/}" "$(LC_ALL=C date -R)"
        printf 'MIME-Version: 1.0\nContent-Type: text/plain; charset=utf-8\n'
        printf 'Content-Transfer-Encoding: base64\n\n'
        base64 < "$1"
    } > "$TMP/eposta"
    printf 'url = "smtp://smtp.gmail.com:587"\nssl-reqd\nuser = "%s:%s"\nmail-from = "<%s>"\nmail-rcpt = "<%s>"\n' \
        "$GMAIL_KIM" "$GMAIL_PAROLA" "$GMAIL_KIM" "$GMAIL_ALICI" |
        curl -sS --max-time 20 --crlf -K - -T "$TMP/eposta" 2>"$TMP/curl.err"
    kod=$?
    case "$kod" in
        0) return 0 ;;
        67) tur=auth ;;
        5 | 6 | 7 | 28 | 35 | 52 | 56) tur=network ;;
        *) tur=other ;;
    esac
    gonderilemedi "$tur" "curl=$kod"
}

gonder_discord() { webhook "$DISCORD_ADRES" "$1"; }
gonder_slack()   { webhook "$SLACK_ADRES" "$1"; }

# Adres yalnız curl'ün standart girdisine gider. Yanıt ve hata çıktısı
# adresi içerebilir; yalnız sayısal HTTP kodunu alıyoruz (K-190).
webhook() {
    local adres="$1" kod tur
    # Günlükten gelen metni veri olarak oku. Discord'da emoji iki UTF-16
    # birimi tutabilir. Slack'te kaçıştan sonraki uzunluğu sınırla.
    python3 -I -S -c '
import json, sys
text = sys.stdin.buffer.read().decode("utf-8", "replace")
if sys.argv[1] == "discord":
    text = text.encode("utf-16-le")[:4000].decode("utf-16-le", "ignore")
    payload = {"content": text, "allowed_mentions": {"parse": []}}
else:
    text = text.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")
    payload = {"text": text[:3000], "link_names": False, "mrkdwn": False}
print(json.dumps(payload))
' "$KANAL" < "$2" > "$TMP/mesaj.json" || die "cannot encode $KANAL message (requires Python 3)"

    kod="$(printf 'url = "%s"\n' "$adres" |
        curl -q -s --no-location --max-time 20 -K - -H 'Content-Type: application/json' \
            --data-binary "@$TMP/mesaj.json" -o /dev/null -w '%{http_code}' 2>/dev/null)" || kod=000
    case "$kod" in
        2[0-9][0-9]) return 0 ;;
        401 | 403 | 404) tur=auth ;;
        000) tur=network ;;
        *) tur=other; [[ "$kod" =~ ^[0-9]{3}$ ]] || kod=unknown ;;
    esac
    gonderilemedi "$tur" "http=$kod"
}

# alan <satır> <anahtar> — slog metin biçiminden bir alanı çıkarır.
# Değer tırnaklıysa tırnak içi, değilse ilk boşluğa kadar.
alan() {
    local satir="$1" k="$2" re_tirnak re_duz
    re_tirnak="(^| )$k=\"(([^\"\\\\]|\\\\.)*)\""
    re_duz="(^| )$k=([^ ]*)"
    if [[ "$satir" =~ $re_tirnak ]]; then
        printf '%s' "${BASH_REMATCH[2]//\\\"/\"}"
    elif [[ "$satir" =~ $re_duz ]]; then
        printf '%s' "${BASH_REMATCH[2]}"
    fi
}

# bicimle <ALARM satırı> — insan okuyacak tek satır üretir.
bicimle() {
    local s="$1" id durum ciddiyet hedef ayrinti simge etiket
    id="$(alan "$s" alarm)"
    # K-150: anahtarlar İngilizce. Yükseltmeden önce yazılmış ve henüz
    # gönderilmemiş satırlar eski (Türkçe) anahtarları taşıyabilir.
    durum="$(alan "$s" state)"
    [[ -n "$durum" ]] || durum="$(alan "$s" durum)"
    ciddiyet="$(alan "$s" severity)"
    [[ -n "$ciddiyet" ]] || ciddiyet="$(alan "$s" ciddiyet)"
    hedef="$(alan "$s" target)"
    [[ -n "$hedef" ]] || hedef="$(alan "$s" hedef)"
    ayrinti="$(alan "$s" detail)"
    [[ -n "$ayrinti" ]] || ayrinti="$(alan "$s" ayrinti)"
    case "$durum" in
        opened|acildi)
            if [[ "$ciddiyet" == critical || "$ciddiyet" == kritik ]]; then simge="🔴"; etiket="CRITICAL"
            else simge="🟡"; etiket="WARNING"; fi ;;
        escalated|tirmandi) simge="🔴"; etiket="WORSE" ;;
        closed|kapandi)     simge="✅"; etiket="RESOLVED" ;;
        *)                  simge="❔"; etiket="${durum:-unknown}" ;;
    esac
    printf '%s %s — %s' "$simge" "$etiket" "${id:-?}"
    [[ -n "$hedef" && "$id" != *":$hedef" ]] && printf ' (%s)' "$hedef"
    [[ -n "$ayrinti" ]] && printf '\n   %s' "$ayrinti"
    printf '\n'
}

# imlec_koy <kaynak> <hedef> — imleci ATOMİK olarak değiştirir.
#
# Geçici dosya PrivateTmp'te (/tmp), imleç durum dizininde; ikisi ayrı
# dosya sistemleri olabilir ve aralarındaki `mv` kopyala+sil olur.
# Yarıda kesilen bir kopya bozuk bir imleç bırakırdı. Önce hedefin
# yanına kopyalanıyor, sonra aynı dizin içinde yeniden adlandırılıyor.
imlec_koy() {
    cp "$1" "$2.yeni" && mv "$2.yeni" "$2"
}

# ── izle ─────────────────────────────────────────────────────────────
#
# EN AZ BİR KEZ teslim. journalctl'nin --cursor-file'ı imleci satırları
# BASTIĞI ANDA ilerletiyor (ölçüldü). Doğrudan kalıcı imleçle okunsaydı,
# gönderim başarısız olduğunda o alarmlar sessizce kaybolurdu. Bu
# yüzden imlecin GEÇİCİ bir kopyası ilerletiliyor ve ancak gönderim
# başarılıysa kalıcı imlecin yerine konuyor. Başarısız bir gönderim bir
# sonraki koşuda tekrarlanır.
izle() {
    local durum_dizini; durum_dizini="$(kanal_dizini)"
    local imlec="$durum_dizini/imlec"
    local gecici="$TMP/imlec"

    # İlk koşu: GEÇMİŞİ gönderme. Kurulumdan önceki alarmları
    # topluca yollamak, kurulumun ilk dakikasında anlamsız bir mesaj
    # yağmuru olurdu. İmleç "şimdi"ye konur.
    if [[ ! -s "$imlec" ]]; then
        journalctl -u kadrand.service --no-pager -o cat -n 0 \
            --cursor-file="$imlec" >/dev/null ||
            die "cannot read the journal (systemd-journal group?)"
        log "first run — cursor set to now, history not sent"
        return 0
    fi

    cp "$imlec" "$gecici"
    journalctl -u kadrand.service --no-pager -o cat \
        --cursor-file="$gecici" > "$TMP/yeni" ||
        die "cannot read the journal (systemd-journal group?)"

    grep -F 'msg=ALARM ' "$TMP/yeni" > "$TMP/alarmlar" || true
    local n
    n="$(wc -l < "$TMP/alarmlar")"
    if (( n == 0 )); then
        imlec_koy "$gecici" "$imlec"
        return 0
    fi

    {
        printf '🖥 %s — %d alarm event(s)\n\n' "$SUNUCU" "$n"
        local sayac=0
        while IFS= read -r satir; do
            sayac=$((sayac + 1))
            # Telegram mesajı 4096 karakterle sınırlı.
            if (( sayac > 20 )); then
                printf '… and %d more (journalctl -u kadrand)\n' $((n - 20))
                break
            fi
            bicimle "$satir"
        done < "$TMP/alarmlar"
    } > "$TMP/mesaj"

    if gonder "$TMP/mesaj"; then
        imlec_koy "$gecici" "$imlec"
        log "$n alarm event(s) sent"
    else
        # İmleç İLERLEMEDİ: bir sonraki koşu aynı olayları yeniden dener.
        die "$n alarm event(s) could not be sent — will retry on the next run"
    fi
}

# ── nabız ────────────────────────────────────────────────────────────
#
# Dış kontrol (deploy/nabiz, Cloudflare Worker, K-109) bu nabzı
# bekliyor; 15 dakika gelmezse Telegram'a yazıyor. Nabız EN AZ BİR kanal
# başarıyla bittikten sonra atılıyor: böylece yalnızca "sunucu açık"
# değil, "alarm göndericisi çalışıyor" da kanıtlanıyor. Bütün kanallar
# şart olsaydı, iptal edilen bir Gmail parolası "sunucu öldü" derdi.
#
# Seyreltme: gönderici dakikada bir koşuyor, ama Worker'ın KV'si günde
# 1000 yazmaya izin veriyor. 4 dakikadan taze bir nabız varsa
# atlanıyor — günde ~300 yazma.
#
# Nabız atılamazsa koşu BAŞARISIZ SAYILMIYOR: alarmlar gitti, imleç
# ilerledi. Hata journal'a yazılıyor; kalıcıysa dış kontrol zaten
# alarm verecek — o kontrol tam olarak bunun için var.
nabiz_at() {
    [[ -n "$NABIZ_URL" && -z "${BOZUK[nabiz]:-}" ]] || return 0
    local isaret="${STATE_DIRECTORY:-/var/lib/kadran-notify}/son-nabiz"
    if [[ -n "$(find "$isaret" -mmin -4 2>/dev/null)" ]]; then
        return 0
    fi
    local kod
    # URL ve anahtar argv'ye yazılmıyor; ikisi de standart girdiden.
    kod="$(printf 'url = "%s"\nheader = "Authorization: Bearer %s"\n' \
                "$NABIZ_URL" "$NABIZ_ANAHTAR" |
           curl -sS --max-time 15 -X POST -K - -o /dev/null -w '%{http_code}' \
                2>"$TMP/nabiz.err")"
    if [[ "$kod" == 204 ]]; then
        : > "$isaret"
    else
        echo "${ONEK_HATA}kadran-notify: heartbeat failed (http=${kod:-none}) $(head -1 "$TMP/nabiz.err")" >&2
    fi
}

# ── servisler: çekirdek birimler çöktü mü, çalışıyor mu (K-110) ──────
#
# Neden OnFailure= DEĞİL (ölçüldü, 26 Eyl, systemd 255):
#   - Çöküş döngüsünde OnFailure her çöküşte tetikleniyor: 40 sn'de 18.
#     RestartSec=2s ile başlatma sınırı (10 sn'de 5) HİÇ dolmuyor; döngü
#     sonsuz, 2 sn'de bir mesaj giderdi. 4 Ağustos'ta kadrand gerçekten
#     6,5 dakikada 155 kez çöktü.
#   - `exit 0` ile ölen servis OnFailure'ı tetiklemiyor ve yeniden de
#     başlamıyor: sessiz ölüm.
# Neden `systemctl show` DEĞİL: DynamicUser ile sistem veri yoluna
# bağlanılamıyor ("Transport endpoint is not connected"); User=nobody
# ile bağlanılıyor (ölçüldü). Sebep kesinleşmedi.
#
# Bu yüzden iki kaynak, ikisi de yeni yetki istemiyor:
#   - ÇÖKÜŞ: systemd'nin kendi "Failed with result" olayı journal'da.
#     Ölçüldü: her çöküşte BİR kez; restart, stop ve exit 0'da HİÇ.
#   - ÇALIŞIYOR MU: birimin cgroup'unda süreç var mı. Sandbox'tan
#     okunuyor, root'un gördüğüyle aynı (ölçüldü).
#
# Kapsam: çöküş ve ölüm. ASKIDA KALMA değil — birimlerde WatchdogSec yok,
# kilitlenen bir kadrand'nin süreci durur ve cgroup'u dolu kalır.
CEKIRDEK_BIRIMLER=(kadrand.service kadran-exec.service kadran-caddy.service)
OLAY_BASARISIZ=d9b373ed55a64feb8242e02dbe79a49c
CGROUP_KOK=/sys/fs/cgroup/system.slice

# servis_karar <eski_durum> <eski_asagi> <cokus> <calisiyor 0|1>
#   → "<eylem> <yeni_durum> <yeni_asagi>"
#
# Kenar tetikleme: mesaj yalnızca durum DEĞİŞİNCE. Bir kez kapalı
# görülmek yetmiyor (yükseltmedeki kısa yeniden başlatma); iki tur şart.
# Çöküşte beklenmiyor: çöküş olayı bakım işleminde hiç üretilmiyor.
servis_karar() {
    local durum="$1" asagi="$2" cokus="$3" calisiyor="$4"
    [[ "$durum" =~ ^(saglam|coktu|dongu|calismiyor)$ ]] || durum=saglam
    [[ "$asagi" =~ ^[0-9]+$ ]] || asagi=0
    [[ "$cokus" =~ ^[0-9]+$ ]] || cokus=0

    if (( cokus > 0 )); then
        local yeni_asagi=$(( calisiyor ? 0 : 1 ))
        case "$durum" in
            coktu) echo "dongu dongu $yeni_asagi" ;;
            dongu) echo "yok dongu $yeni_asagi" ;;
            *)     echo "coktu coktu $yeni_asagi" ;;
        esac
    elif (( calisiyor )); then
        case "$durum" in
            coktu|dongu) echo "duzeldi saglam 0" ;;
            calismiyor)  echo "geri_geldi saglam 0" ;;
            *)           echo "yok saglam 0" ;;
        esac
    else
        asagi=$(( asagi >= 2 ? 2 : asagi + 1 ))
        if (( asagi >= 2 )) && [[ "$durum" != calismiyor ]]; then
            echo "calismiyor calismiyor 2"
        else
            echo "yok $durum $asagi"
        fi
    fi
}

# servis_olay_ayikla — journalctl -o json satırlarından "<birim> <sonuç>".
#
# Yalnızca _PID=1: sıradan bir süreç UNIT= ve MESSAGE_ID= alanlarını
# kendisi yazabiliyor (ölçüldü); _PID'i journald koyuyor. Aksi hâlde
# ele geçirilen kadrand, caddy adına sahte çöküş yollayabilirdi.
servis_olay_ayikla() {
    local satir birim sonuc
    while IFS= read -r satir; do
        [[ "$satir" == *"\"MESSAGE_ID\":\"$OLAY_BASARISIZ\""* ]] || continue
        [[ "$satir" == *'"_PID":"1"'* ]] || continue
        [[ "$satir" =~ \"UNIT\":\"([A-Za-z0-9@._:-]+)\" ]] || continue
        birim="${BASH_REMATCH[1]}"
        sonuc="?"
        [[ "$satir" =~ \"UNIT_RESULT\":\"([a-z-]+)\" ]] && sonuc="${BASH_REMATCH[1]}"
        printf '%s %s\n' "$birim" "$sonuc"
    done
}

# servis_satiri <eylem> <birim> <cokus> <sonuç> <calisiyor>
#
# Yalnızca systemd'nin alanları: servisin kendi çıktısı (bir panik
# mesajı, içinde veri olabilir) Telegram'a GİTMİYOR.
servis_satiri() {
    local eylem="$1" birim="$2" cokus="$3" sonuc="$4" calisiyor="$5" hal
    case "$eylem" in
        coktu)
            if (( calisiyor )); then hal="systemd restarted it"; else hal="NOT RUNNING now"; fi
            printf '🟠 CRASHED — %s: %d time(s) (%s), %s\n' "$birim" "$cokus" "$sonuc" "$hal" ;;
        dongu)
            printf '🔴 CRASH LOOP — %s: %d more time(s) since the last check (%s)\n' "$birim" "$cokus" "$sonuc" ;;
        calismiyor) printf '🔴 NOT RUNNING — %s\n' "$birim" ;;
        duzeldi)    printf '✅ RECOVERED — %s: no crash since the last check\n' "$birim" ;;
        geri_geldi) printf '✅ RUNNING AGAIN — %s\n' "$birim" ;;
    esac
}

calisiyor_mu() {
    local pid
    { read -r pid < "$CGROUP_KOK/$1/cgroup.procs"; } 2>/dev/null && [[ -n "$pid" ]]
}

# servis_olaylari_oku <kalıcı imleç> <geçici imleç> — olayları "$TMP/servis-olaylar"a.
#
# İmleç birimlerin BÜTÜN akışında tutuluyor, olay sonra süzülüyor.
# Ölçüldü: MESSAGE_ID ile süzülen sorgu hiç eşleşme bulamazsa imleci
# YAZMIYOR. Çöküş geçmişi olmayan bir sunucuda her koşu "ilk koşu"
# olurdu ve ilk çöküş, imleç "şimdi"ye konurken yutulurdu.
servis_olaylari_oku() {
    local imlec="$1" gecici="$2" b birimler=()
    for b in "${CEKIRDEK_BIRIMLER[@]}"; do birimler+=(-u "$b"); done
    if [[ -s "$imlec" ]]; then
        cp "$imlec" "$gecici"
        journalctl "${birimler[@]}" --no-pager -o json \
            --output-fields=MESSAGE_ID,UNIT,UNIT_RESULT,_PID \
            --cursor-file="$gecici" > "$TMP/servis-json" ||
            die "cannot read the journal (service events)"
    else
        # İlk koşu: GEÇMİŞİ gönderme. Test sunucusunun journal'ında
        # kurulum gününden kalma 155 çöküş var; hepsi bir mesajda giderdi.
        journalctl "${birimler[@]}" --no-pager -o json -n 0 \
            --cursor-file="$gecici" > /dev/null ||
            die "cannot read the journal (service events)"
        : > "$TMP/servis-json"
    fi
    servis_olay_ayikla < "$TMP/servis-json" > "$TMP/servis-olaylar"
}

# EN AZ BİR KEZ teslim, `izle` ile aynı desen: imleç de durum da ancak
# gönderim başarılıysa ilerliyor.
servisler() {
    local durum_dizini; durum_dizini="$(kanal_dizini)"
    local imlec="$durum_dizini/servis-imlec" durum_dosyasi="$durum_dizini/servisler"
    [[ -d "$CGROUP_KOK" ]] || die "cgroup v2 bekleniyordu, $CGROUP_KOK yok"
    servis_olaylari_oku "$imlec" "$TMP/servis-imlec"

    local b eski cokus sonuc calisiyor eylem yeni_durum yeni_asagi
    : > "$TMP/servis-mesaj"; : > "$TMP/servis-durum"
    for b in "${CEKIRDEK_BIRIMLER[@]}"; do
        eski="$(awk -v b="$b" '$1 == b { print $2, $3 }' "$durum_dosyasi" 2>/dev/null)"
        cokus="$(awk -v b="$b" '$1 == b { n++ } END { print n + 0 }' "$TMP/servis-olaylar")"
        sonuc="$(awk -v b="$b" '$1 == b { s = $2 } END { print s }' "$TMP/servis-olaylar")"
        calisiyor=0; calisiyor_mu "$b" && calisiyor=1
        # shellcheck disable=SC2086
        read -r eylem yeni_durum yeni_asagi < <(servis_karar ${eski:-saglam 0} "$cokus" "$calisiyor")
        printf '%s %s %s\n' "$b" "$yeni_durum" "$yeni_asagi" >> "$TMP/servis-durum"
        [[ "$eylem" == yok ]] ||
            servis_satiri "$eylem" "$b" "$cokus" "$sonuc" "$calisiyor" >> "$TMP/servis-mesaj"
    done

    if [[ -s "$TMP/servis-mesaj" ]]; then
        { printf '🖥 %s\n' "$SUNUCU"; cat "$TMP/servis-mesaj"; } > "$TMP/servis-gonder"
        gonder "$TMP/servis-gonder" ||
            die "service status could not be sent — will retry on the next run"
        log "service status sent ($(wc -l < "$TMP/servis-mesaj") line(s))"
    fi
    imlec_koy "$TMP/servis-imlec" "$imlec"
    imlec_koy "$TMP/servis-durum" "$durum_dosyasi"
}

# ── hata <birim> ─────────────────────────────────────────────────────
#
# Bazı arızalar kadrand'de ALARM üretmiyor. En önemlisi uzak yedeğin
# başarısız olması: o ayrı bir birim ve kadrand onu göremiyor. systemd
# `OnFailure=` ile bu kipi çağırıyor.
hata() {
    local birim="${1:-}"
    [[ "$birim" =~ ^[A-Za-z0-9@._:-]+$ ]] || die "invalid unit name: $birim"
    {
        printf '🖥 %s\n🔴 UNIT FAILED — %s\n\n' "$SUNUCU" "$birim"
        journalctl -u "$birim" --no-pager -o cat -n 4 2>/dev/null |
            cut -c1-300 | sed 's/^/   /'
    } > "$TMP/mesaj"
    gonder "$TMP/mesaj" || die "unit failure could not be reported: $birim"
    log "unit failure reported: $birim"
}

dene() {
    printf '🖥 %s\n✅ Kadran test message — alarm delivery works.\n' "$SUNUCU" > "$TMP/mesaj"
    gonder "$TMP/mesaj" || die "test message could not be sent"
    log "test message sent"
}

# ── sohbet-bul ───────────────────────────────────────────────────────
#
# Kullanıcı bota bir mesaj yazdıktan sonra, o sohbetin kimliğini
# bulmak için. Yalnızca kimlik ve ad basılır; anahtar basılmaz.
sohbet_bul() {
    local kod sohbetler
    [[ -n "$TOKEN" && -z "${BOZUK[telegram]:-}" ]] || die "TELEGRAM_TOKEN is not set up"
    kod="$(telegram getUpdates)"
    [[ "$kod" == 200 ]] || die "getUpdates failed (http=${kod:-none}) — is the token right?"
    sohbetler="$(grep -o '"chat":{"id":-\?[0-9]*[^}]*' "$TMP/yanit" | sort -u |
        sed -E 's/"chat":\{"id":(-?[0-9]+).*"(first_name|title)":"([^"]*)".*/chat id: \1   (\3)/')"
    [[ -n "$sohbetler" ]] ||
        die "no messages — send the bot a message in Telegram first, then try again"
    printf '%s\n' "$sohbetler"
}

# ── Kanalları koşturma (K-185) ───────────────────────────────────────

# her_kanala <komut…> — sağlam kanalların her birinde koşar; biri düşerse 1.
her_kanala() {
    local kanal hal dustu=0
    local -A pid=()
    # Önce hepsini başlat. Yavaş kanalın zaman aşımı öbürlerini bekletmez.
    for kanal in "${KANALLAR[@]}"; do
        [[ -z "${BOZUK[$kanal]:-}" ]] || continue
        (
            KANAL="$kanal"
            TMP="$TMP/$kanal"
            mkdir "$TMP" || die "cannot create temporary directory for $KANAL"
            "$@"
        ) &
        pid[$kanal]=$!
    done
    for kanal in "${KANALLAR[@]}"; do
        if [[ -n "${BOZUK[$kanal]:-}" ]]; then
            hal=config
        elif wait "${pid[$kanal]}"; then
            hal=ok
        else
            hal="$(cat "$TMP/$kanal/tur" 2>/dev/null)"; hal="${hal:-other}"
        fi
        SONUC[$kanal]="$hal"
        [[ "$hal" == ok ]] || dustu=1
    done
    return "$dustu"
}

# tur — bir kanalın dakikalık işi. `die` yalnızca kanalın alt kabuğunu bitirir.
tur() {
    mkdir -p "$(kanal_dizini)" || die "cannot create the state directory of $KANAL"
    izle
    servisler
}

# kosu — bütün kanallar, sonra durum satırı ve nabız.
#
# Durum satırı birimin stdout'una gider; systemd onu root olarak açtığı
# /run/kadran-notify.status'a yazar. Dosya koşular arasında kesilmiyor,
# baştan yazılıyor: satır bu yüzden hep 512 bayt. İçinde yalnızca kanal,
# sonuç ve zaman var — adres, sohbet kimliği ve anahtar yok.
kosu() {
    local kanal hal son dustu=0 calisti=0 satir
    satir="v1 $(date +%s)"
    her_kanala tur || dustu=1
    for kanal in "${KANALLAR[@]}"; do
        hal="${SONUC[$kanal]}"
        [[ "$hal" != ok ]] || calisti=1
        son="$(KANAL="$kanal"; cat "$(kanal_dizini)/son-gonderim" 2>/dev/null)"
        satir+=" $kanal:$hal:${son:-0}"
    done
    printf '%-511s\n' "$satir" >&3
    if (( calisti )); then nabiz_at; fi
    [[ -z "${BOZUK[nabiz]:-}" ]] || dustu=1
    return "$dustu"
}

main() {
    local kip="${1:-izle}"
    # Yapılandırma istemiyor: CLI, sunucudaki göndericinin Gmail'i tanıyıp
    # tanımadığını buradan öğrenir.
    if [[ "$kip" == kanallar ]]; then echo "${TANINAN_KANALLAR[*]}"; return 0; fi

    yapilandirma_oku
    TMP="$(mktemp -d)"
    trap 'rm -rf "$TMP"' EXIT
    SUNUCU="$(hostname)"

    case "$kip" in
        # Beklenmedik bir çıktı durum dosyasına düşmesin diye ayrı tanımlayıcı.
        izle)       exec 3>&1 1>&2; kosu ;;
        hata)       her_kanala hata "${2:-}" ;;
        dene)
            if [[ -n "${2:-}" ]]; then
                [[ " ${KANALLAR[*]} " == *" $2 "* ]] || die "channel is not set up: $2"
                KANALLAR=("$2")
            fi
            her_kanala dene ;;
        sohbet-bul) sohbet_bul ;;
        *)          die "unknown mode: $kip (izle | hata <unit> | dene [channel] | kanallar | sohbet-bul)" ;;
    esac
}

# Kaynak olarak yüklenirse (testler) yalnızca fonksiyonlar tanımlanır;
# hiçbir şey okunmaz ve gönderilmez.
[[ "${BASH_SOURCE[0]}" == "$0" ]] || return 0
main "$@"
