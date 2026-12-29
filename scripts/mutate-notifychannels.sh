#!/usr/bin/env bash
# Göndericinin kanal ayrılığını (K-185) koruyan denetimin GERÇEKTEN bir şey
# koruduğunu sınar.
#
# ── Neyin bozulması EN PAHALI ───────────────────────────────────────
#
# Sessiz kayıp: düşen bir kanalın öbürünü susturması, düzelen kanalın
# kaçırdığını hiç almaması, yükseltmenin bekleyen alarmı yutması. Sonra
# sızıntı: parolanın argümanda ya da adresin durum satırında görünmesi.
#
# Düzenek mutate-anchor.sh'tan: tek eşleşme şartı (K-127), yeşil taban
# şartı, `bash -n` kapısı (K-096), tam yoldan yedek.
set -uo pipefail

cd "$(dirname "$0")/.."
SH=deploy/notify/kadran-notify.sh
FILES=("$SH")

BAKDIR=$(mktemp -d)
bak() { printf '%s/%s' "$BAKDIR" "${1//\//__}"; }
for f in "${FILES[@]}"; do cp "$f" "$(bak "$f")"; done
restore() { for f in "${FILES[@]}"; do cp "$(bak "$f")" "$f"; done; }
trap restore EXIT

fail=0
olc() { bash scripts/check-notify-channels.sh >/dev/null 2>&1; }

# mutate <ad> <python-ifadesi>
mutate() {
    local name="$1" expr="$2" build_out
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
p='$SH'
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
    if ! build_out=$(bash -n "$SH" 2>&1); then
        echo "  !! MUTANT DERLENMİYOR: $name — ölçüm YAPILMADI. Çıktı:"
        echo "$build_out" | head -3 | sed 's/^/       /'
        fail=1
        return
    fi
    if olc; then
        echo "  KIRMIZI OLMADI: $name"
        fail=1
    else
        echo "  yakalandı: $name"
    fi
}

if ! olc; then
    echo "!! TABAN KIRMIZI: mutasyonsuz kodda denetim düşüyor — ölçüm YAPILMADI"
    exit 1
fi

echo "== Kanallar birbirini durdurmaz =="

mutate "bütün kanallar aynı imleci kullanıyor" \
    "s=s.replace('if [[ \"\$KANAL\" == telegram ]]; then','if true; then',1)"

mutate "Telegram'ın durumu taşındı: yükseltme imleci sıfırlıyor" \
    "s=s.replace('if [[ \"\$KANAL\" == telegram ]]; then','if false; then',1)"

mutate "yavaş kanal öbürünü bekletiyor" \
    "s=s.replace('pid[\$kanal]=\$!','pid[\$kanal]=\$!; wait \"\$!\"',1)"

mutate "birim arızası yalnız ilk kanala gidiyor" \
    "s=s.replace('her_kanala hata','KANALLAR=(\"\${KANALLAR[0]}\"); her_kanala hata',1)"

mutate "bozuk kanal koşuyu durduruyor" \
    "s=s.replace('    BOZUK[\$1]=1\n','    BOZUK[\$1]=1; exit 1\n',1)"

mutate "düşen kanal koşuyu başarısız saymıyor" \
    "s=s.replace('        [[ \"\$hal\" == ok ]] || dustu=1\n','',1)"

echo "== Nabız =="

mutate "nabız hiçbir kanal çalışmazken de atılıyor" \
    "s=s.replace('if (( calisti )); then nabiz_at; fi','nabiz_at',1)"

mutate "nabız bütün kanalları bekliyor" \
    "s=s.replace('if (( calisti )); then nabiz_at; fi','if (( ! dustu )); then nabiz_at; fi',1)"

mutate "bozuk nabız bütün kanalları susturuyor" \
    "s=s.replace('            bozuk nabiz \"HEARTBEAT_TOKEN','            die \"HEARTBEAT_TOKEN',1)"

mutate "bozuk nabız sessiz geçiliyor" \
    "s=s.replace('    [[ -z \"\${BOZUK[nabiz]:-}\" ]] || dustu=1\n','',1)"

mutate "teslim zamanı yazılamayınca alarm yineleniyor" \
    "s=s.replace('        log \"\$KANAL: could not record the delivery time\"\n','        return 1\n',1)"

echo "== Durum satırı =="

mutate "satır sabit uzunlukta değil: eski satırın kuyruğu kalır" \
    "s=s.replace('%-511s','%s',1)"

mutate "günlük satırı durum dosyasına düşüyor" \
    "s=s.replace('exec 3>&1 1>&2; kosu','exec 3>&1; echo izleniyor; kosu',1)"

mutate "giriş reddi ağ hatası görünüyor" \
    "s=s.replace('67) tur=auth ;;','67) tur=network ;;',1)"

echo "== Gmail =="

mutate "şifreleme zorunlu değil" \
    "s=s.replace('ssl-reqd','ssl',1)"

mutate "Hetzner'de kapalı port" \
    "s=s.replace('smtp.gmail.com:587','smtp.gmail.com:465',1)"

mutate "parola biçimi denetlenmiyor: tırnak curl'e seçenek ekler" \
    "s=s.replace('^[a-z]{16}\$ ]]','.* ]]',1)"

mutate "adres biçimi denetlenmiyor" \
    "s=s.replace('if ! [[ \"\$GMAIL_KIM\" =~ \$eposta && \"\$GMAIL_ALICI\" =~ \$eposta ]]; then','if false; then',1)"

mutate "parolanın boşlukları kalıyor" \
    "s=s.replace('GMAIL_PAROLA=\"\${deger// /}\"','GMAIL_PAROLA=\"\$deger\"',1)"

mutate "parola argümanda" \
    "s=s.replace('--crlf -K -','--crlf --user \"\$GMAIL_KIM:\$GMAIL_PAROLA\" -K -',1)"

mutate "gövde kodlanmadan gidiyor" \
    "s=s.replace('        base64 < \"\$1\"\n','        cat \"\$1\"\n',1)"

echo "== Discord ve Slack =="

mutate "Discord adresinin kaynağı serbest" \
    "s=s.replace('^https://discord(app)?\\\\.com/api/webhooks/','^https?://[^/]+/api/webhooks/',1)"

mutate "Slack adresinde çalışma alanı denetlenmiyor" \
    "s=s.replace('/B[A-Z0-9]+/','/[A-Z0-9]+/',1)"

mutate "webhook yönlendirmesi izleniyor" \
    "s=s.replace('--no-location','--location',1)"

mutate "webhook adresi süreç listesinde" \
    "s=s.replace('--no-location','--no-location \"\$adres\"',1)"

mutate "curl hatası adresi yazıyor" \
    "s=s.replace('2>/dev/null)\" || kod=000','2>&2)\" || kod=000',1)"

mutate "yönlendirme başarılı sayılıyor" \
    "s=s.replace('2[0-9][0-9]) return 0','[23][0-9][0-9]) return 0',1)"

mutate "429 imleci ilerletiyor" \
    "s=s.replace('2[0-9][0-9]) return 0','429 | 2[0-9][0-9]) return 0',1)"

mutate "5xx imleci ilerletiyor" \
    "s=s.replace('2[0-9][0-9]) return 0','[25][0-9][0-9]) return 0',1)"

mutate "Discord anmaları açık" \
    "s=s.replace('\"parse\": []','\"parse\": [\"everyone\"]',1)"

mutate "Slack otomatik anmaları açık" \
    "s=s.replace('\"link_names\": False','\"link_names\": True',1)"

mutate "Slack anma kodu korunuyor" \
    "s=s.replace('.replace(\"<\", \"&lt;\")','',1)"

mutate "Discord sınırı yok" \
    "s=s.replace('[:4000]','[:]',1)"

mutate "Slack sınırı yok" \
    "s=s.replace('[:3000]','[:]',1)"

echo "== Kipler =="

mutate "deneme her kanala gidiyor" \
    "s=s.replace('                KANALLAR=(\"\$2\")\n','                :\n',1)"

mutate "tanınmayan kanala deneme başarılı görünüyor" \
    "s=s.replace('|| die \"channel is not set up: \$2\"','|| return 0',1)"

echo
if (( fail )); then
    echo "BAŞARISIZ: yakalanmayan ya da ölçülemeyen mutasyon var."
    exit 1
fi
echo "Bütün mutasyonlar yakalandı."
