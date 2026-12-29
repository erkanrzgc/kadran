#!/usr/bin/env bash
# Alarm göndericisinin KANALLARINI sınar (K-185): Telegram ve Gmail.
#
# curl, journalctl ve cgroup sahte; geri kalanı gerçek kod. Asıl soru: bir
# kanal bozulunca öbürü olayını alıyor mu, bozulan da düzelince kaçırdığını
# alıyor mu. Betik ağa dokunmaz.
set -uo pipefail
cd "$(dirname "$0")/.."

# shellcheck source=/dev/null
source deploy/notify/kadran-notify.sh

fail=0
K="$(mktemp -d)"
trap 'rm -rf "$K"' EXIT
export CREDENTIALS_DIRECTORY="$K/kimlik" STATE_DIRECTORY="$K/durum"

dene_kosul() {
    if eval "$2"; then echo "  ✓ $1"; else echo "  ✗ $1 ($2)"; fail=1; fi
}

# bul: `grep -q` gibi, ama girdinin tamamını okur. `grep -q` ilk eşleşmede
# çıkıyor; yazan taraf SIGPIPE alıyor ve pipefail eşleşmeyi "yok" sayıyor.
bul() { grep "$@" > /dev/null; }

# ── Sahte ortam ──────────────────────────────────────────────────────
#
# Günlük: her akış bir dosya, imleç okunan satır sayısı.
journalctl() {
    local a akis=alarm imlec="" ilk=0 n
    while (( $# )); do
        a="$1"; shift
        case "$a" in
            --cursor-file=*) imlec="${a#--cursor-file=}" ;;
            -o) [[ "$1" == json ]] && akis=olay ;;
            -n) ilk=1 ;;
        esac
    done
    n="$(wc -l < "$K/$akis")"
    (( ilk )) || tail -n +"$(( $(cat "$imlec") + 1 ))" "$K/$akis"
    echo "$n" > "$imlec"
}

# curl: yapılandırmayı standart girdiden alır, argümanları kaydeder. Kanalın
# sonucu $K/<kanal>.sonuc dosyasında (yoksa başarılı).
curl() {
    local girdi kanal a cikti="" dosya=""
    girdi="$(cat)"
    printf '%s\n' "$*" >> "$K/argv"
    case "$girdi" in
        *api.telegram.org*) kanal=telegram ;;
        *smtp.gmail.com*) kanal=gmail ;;
        *) kanal=nabiz ;;
    esac
    printf '%s\n' "$girdi" > "$K/$kanal.girdi"
    while (( $# )); do
        a="$1"; shift
        case "$a" in
            -o) cikti="$1" ;;
            -T) dosya="$1" ;;
            text@*) dosya="${a#text@}" ;;
        esac
    done
    [[ -n "$cikti" && "$cikti" != /dev/null ]] && : > "$cikti"
    local sonuc; sonuc="$(cat "$K/$kanal.sonuc" 2>/dev/null)"
    case "$kanal" in
        telegram) printf '%s' "${sonuc:-200}"; [[ "${sonuc:-200}" == 200 ]] && cat "$dosya" >> "$K/telegram.giden" ;;
        gmail)    [[ "${sonuc:-0}" == 0 ]] || return "$sonuc"; cat "$dosya" >> "$K/gmail.giden" ;;
        nabiz)    printf 204; echo 1 >> "$K/nabiz.giden" ;;
    esac
    return 0
}

ALARM() { printf 'time=x level=ERROR msg=ALARM alarm=%s state=opened severity=critical target=%s detail="d"\n' "$1" "$1" >> "$K/alarm"; }
COKUS() { printf '{"_PID":"1","MESSAGE_ID":"d9b373ed55a64feb8242e02dbe79a49c","UNIT":"%s","UNIT_RESULT":"signal"}\n' "$1" >> "$K/olay"; }

TG=$'TELEGRAM_TOKEN=123:abc\nTELEGRAM_CHAT_ID=42'
GM=$'GMAIL_USER=biri@gmail.com\nGMAIL_APP_PASSWORD=abcd efgh ijkl mnop\nGMAIL_TO=alici@example.org'
NB=$'HEARTBEAT_URL=https://nabiz.example.org/ping\nHEARTBEAT_TOKEN=0123456789abcdef0123456789abcdef'

# sifirla <yapılandırma satırları…>
sifirla() {
    rm -rf "${K:?}"/*; mkdir -p "$K/kimlik" "$K/durum" "$K/cg"
    : > "$K/alarm"; : > "$K/olay"
    printf '%s\n' "$@" > "$K/kimlik/notify"
    local b
    for b in "${CEKIRDEK_BIRIMLER[@]}"; do mkdir -p "$K/cg/$b"; echo 1 > "$K/cg/$b/cgroup.procs"; done
}

# kos: birimin yaptığı koşu. Durum satırı $K/satir, çıkış $CIKIS, hata $K/hata.
kos() {
    rm -f "$K"/*.giden
    ( CGROUP_KOK="$K/cg"; main izle ) > "$K/satir" 2> "$K/hata"
    CIKIS=$?
}
giden() { cat "$K/$1.giden" 2>/dev/null; }
# Her e-postanın gövdesi ayrı çözülür: bir koşuda birden çok mesaj gidebilir.
gmail_govde() {
    local satir govde="" icinde=0
    while IFS= read -r satir || [[ -n "$satir" ]]; do
        if [[ "$satir" == "From: "* ]]; then
            base64 -d <<< "$govde"; govde=""; icinde=0
        elif [[ -z "$satir" ]]; then icinde=1
        elif (( icinde )); then govde+="$satir"; fi
    done < <(giden gmail)
    base64 -d <<< "$govde"
}
durumu() { tr ' ' '\n' < "$K/satir" | sed -n "s/^$1://p" | cut -d: -f1; }

echo "== Yalnız Telegram: bugünkü kurulum =="
sifirla "$TG"
ALARM eski
echo 1 > "$K/durum/imlec"; echo 0 > "$K/durum/servis-imlec"
printf '%s saglam 0\n' "${CEKIRDEK_BIRIMLER[@]}" > "$K/durum/servisler"
ALARM yeni
kos
dene_kosul "yükseltme imleci sıfırlamaz: bekleyen alarm gider" 'giden telegram | bul "CRITICAL — yeni"'
dene_kosul "gönderilmiş alarm yeniden gitmez" '! giden telegram | bul eski'
dene_kosul "Gmail kurulu değilse durumda yok" '[[ $CIKIS == 0 && $(durumu telegram) == ok && -z $(durumu gmail) ]]'

echo "== İki kanal, Gmail'in girişi reddediliyor =="
sifirla "$TG" "$GM" "$NB"
kos
dene_kosul "ilk koşu geçmişi göndermez" '[[ $CIKIS == 0 && -z $(giden telegram) && -z $(giden gmail) ]]'
ALARM disk; COKUS kadrand.service
echo 67 > "$K/gmail.sonuc"
rm -f "$K/durum/son-nabiz" # 4 dakikadan taze nabız atlanıyor
kos
dene_kosul "Telegram alarmı alır" 'giden telegram | bul "CRITICAL — disk"'
dene_kosul "Telegram çöküşü alır" 'giden telegram | bul "CRASHED — kadrand.service"'
dene_kosul "koşu başarısız sayılır" '[[ $CIKIS != 0 ]]'
dene_kosul "durum hangi kanalın neden düştüğünü söyler" '[[ $(durumu telegram) == ok && $(durumu gmail) == auth ]]'
dene_kosul "çalışan kanal varken nabız atılır" '[[ -n $(giden nabiz) ]]'
rm "$K/gmail.sonuc"
kos
dene_kosul "düzelen Gmail kaçırdığı alarmı alır" 'gmail_govde | bul "CRITICAL — disk"'
dene_kosul "düzelen Gmail kaçırdığı çöküşü alır" 'giden gmail | grep -c "^Subject:" | bul -x 2'
dene_kosul "Telegram aynı alarmı ikinci kez almaz" '! giden telegram | bul disk'
dene_kosul "ikisi de sağlam" '[[ $CIKIS == 0 && $(durumu gmail) == ok ]]'

echo "== İki kanal, Telegram düşüyor =="
sifirla "$TG" "$GM"; kos
ALARM disk; echo 000 > "$K/telegram.sonuc"
kos
dene_kosul "Gmail alarmı alır" 'gmail_govde | bul "CRITICAL — disk"'
dene_kosul "Telegram ağ hatası" '[[ $(durumu telegram) == network && $(durumu gmail) == ok ]]'

echo "== Hiçbiri çalışmıyor =="
sifirla "$TG" "$GM" "$NB"; kos
ALARM disk; echo 401 > "$K/telegram.sonuc"; echo 28 > "$K/gmail.sonuc"
rm -f "$K/durum/son-nabiz"
kos
dene_kosul "nabız ATILMAZ: dış kontrol haber versin" '[[ -z $(giden nabiz) ]]'
dene_kosul "iki hata da görünür" '[[ $(durumu telegram) == auth && $(durumu gmail) == network ]]'

echo "== Yalnız Gmail =="
sifirla "$GM"; kos
ALARM disk; kos
dene_kosul "Telegram olmadan çalışır" '[[ $CIKIS == 0 ]] && gmail_govde | bul "🔴 CRITICAL — disk"'
dene_kosul "başlıklar ASCII, gövde UTF-8" '! giden gmail | LC_ALL=C bul "[^ -~[:space:]]" && giden gmail | bul "charset=utf-8"'
dene_kosul "alıcı ve gönderen" 'giden gmail | bul "^To: <alici@example.org>" && giden gmail | bul "^From: Kadran <biri@gmail.com>"'
dene_kosul "587 ve zorunlu şifreleme" 'grep -q "smtp://smtp.gmail.com:587" "$K/gmail.girdi" && grep -qx "ssl-reqd" "$K/gmail.girdi"'
dene_kosul "parolanın boşlukları atılır" 'grep -qx "user = \"biri@gmail.com:abcdefghijklmnop\"" "$K/gmail.girdi"'

echo "== Gizli değerler =="
sifirla "$TG" "$GM"; kos; ALARM disk; kos
dene_kosul "argümanlarda parola, anahtar ve adres yok" '! grep -qE "abcd|123:abc|gmail.com|example.org" "$K/argv"'
dene_kosul "durum satırında adres ve kimlik yok" '! grep -qE "@|abc" "$K/satir" && [[ $(tr -d " \n" < "$K/satir") =~ ^v1[0-9]+telegram:ok:[0-9]+gmail:ok:[0-9]+$ ]]'
dene_kosul "durum satırı tam 512 bayt ve sürümlü" '[[ $(wc -c < "$K/satir") == 512 ]] && grep -qE "^v1 [0-9]+ telegram:ok:[0-9]+ gmail:ok:[0-9]+ *$" "$K/satir"'

echo "== Bozuk yapılandırma =="
for kotu in 'GMAIL_APP_PASSWORD=kisa' 'GMAIL_APP_PASSWORD=abcdefghijklmno"' 'GMAIL_USER=a@b.com" url = "x' 'GMAIL_TO=' 'GMAIL_TO=a b@c.org'; do
    sifirla "$TG" "$GM" "$kotu"; echo 0 > "$K/durum/imlec"; echo 0 > "$K/durum/servis-imlec"
    ALARM disk; kos
    dene_kosul "Gmail'e gidilmez, Telegram çalışır: $kotu" \
        '[[ $CIKIS != 0 && $(durumu gmail) == config && ! -e $K/gmail.girdi ]] && giden telegram | bul disk'
done
dene_kosul "hata iletisinde değer yok" '! grep -qE "a b@c|abcd" "$K/hata"'
for kotu in 'HEARTBEAT_TOKEN=kisa' 'HEARTBEAT_URL=http://n.example.org/ping'; do
    sifirla "$TG" "$GM" "$NB" "$kotu"; kos; ALARM disk; kos
    dene_kosul "bozuk nabız kanalları susturmaz, koşu yine düşer: $kotu" \
        '[[ $CIKIS != 0 && $(durumu telegram) == ok && $(durumu gmail) == ok ]] && giden telegram | bul disk && gmail_govde | bul disk && grep -q HEARTBEAT_ "$K/hata"'
done
sifirla "$TG"; kos; ALARM disk; rm -f "$K/durum/son-gonderim"; mkdir "$K/durum/son-gonderim"; kos
dene_kosul "teslim zamanı yazılamazsa alarm yine bir kez gider" '[[ $CIKIS == 0 ]] && giden telegram | bul disk'
kos
dene_kosul "sonraki koşu aynı alarmı yinelemez" '[[ -z $(giden telegram) ]]'
sifirla "$NB"; kos
dene_kosul "hiç kanal yoksa koşu düşer ve söyler" '[[ $CIKIS != 0 ]] && grep -q "no channel is set up" "$K/hata"'

echo "== Kipler =="
sifirla "$TG" "$GM"
( main kanallar ) > "$K/satir" 2>/dev/null
dene_kosul "bu gönderici Gmail'i tanıdığını söyler" 'grep -qx "telegram gmail" "$K/satir"'
rm -f "$K"/*.giden; ( main dene gmail ) > /dev/null 2>&1
dene_kosul "deneme yalnız istenen kanala gider" '[[ -n $(giden gmail) && -z $(giden telegram) ]]'
rm -f "$K"/*.giden; ( main dene olmayan ) > /dev/null 2>&1; CIKIS=$?
dene_kosul "bilinmeyen kanal reddedilir" '[[ $CIKIS != 0 && -z $(giden telegram) ]]'
rm -f "$K"/*.giden; echo 401 > "$K/telegram.sonuc"; ( main hata kadran-offsite.service ) > /dev/null 2>&1; CIKIS=$?
dene_kosul "birim arızası çalışan kanala gider, koşu yine düşer" '[[ $CIKIS != 0 ]] && gmail_govde | bul "UNIT FAILED — kadran-offsite.service"'

echo
if (( fail )); then echo "BAŞARISIZ: gönderici kanalları."; exit 1; fi
echo "Gönderici kanalları doğru."
