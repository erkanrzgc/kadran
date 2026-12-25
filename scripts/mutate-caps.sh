#!/usr/bin/env bash
# Konteyner yetenek/PID sınırı testlerinin GERÇEKTEN bir şey koruduğunu sınar.
#
# Her mutasyon korunan bir özelliği KASTEN bozar; test kırmızıya
# dönmezse o özellik korunmuyor demektir.
#
# ── Neden bu koruma pozitif olmak zorunda ───────────────────────────
#
# Sürücüdeki diğer sertleştirmeler ALANI HİÇ TANIMLAMAYARAK çalışıyor
# (`Privileged`, `CapAdd`, `Devices`…). Yetenek düşürme öyle çalışamaz:
# Docker'ın varsayılanı boş değil ~14 yetenektir, dolayısıyla "yazmamak"
# onları kaldırmaz. Bu yüzden `CapDrop: ALL` ve `PidsLimit` POZİTİF
# ifadelerdir ve pozitif ifadeler sessizce silinebilir — mutasyon tam da
# bunu yakalamak için var.
#
# ── K-071'in dersi ──────────────────────────────────────────────────
#
# Yeşil kalan bir mutasyon İKİ zıt sonuç doğurabilir: test zayıftır ya da
# MUTASYON zayıftır. Bu yüzden betik, mutasyonun dosyaya uygulanıp
# uygulanmadığını da ayrıca doğruluyor.
set -uo pipefail

cd "$(dirname "$0")/.."
SRC=internal/dockerdrv/container.go
BAK=$(mktemp)
cp "$SRC" "$BAK"
restore() { cp "$BAK" "$SRC"; }
trap restore EXIT

fail=0
WANT='TestCreateDropsAllCapabilities|TestPidsLimitIsBounded|TestCreatePinsSecurityOpt|TestOnlyServersGetANetworkAlias'

# ── Taban YEŞİL olmalı ───────────────────────────────────────────────
#
# Mutasyonsuz kodda düşen bir test her mutantı "yakalandı" gösterirdi:
# SESSİZ sahte geçiş. Her farklı test komutu, ilk mutantından önce bir kez
# mutasyonsuz kodda koşturuluyor.
declare -A TABAN=()
taban_yesil() {
    local key="$*"
    [[ -n "${TABAN[$key]:-}" ]] && return 0
    restore
    if ! go test "$@" >/dev/null 2>&1; then
        echo "!! TABAN KIRMIZI: mutasyonsuz kodda 'go test $*' düşüyor — ölçüm YAPILMADI"
        exit 1
    fi
    TABAN[$key]=1
}

# mutate <ad> <python-ifadesi>
mutate() {
    local name="$1" expr="$2"
    restore
    taban_yesil ./internal/dockerdrv/ -run "$WANT" -count=1
    if ! python -c "
import io,sys
class _S(str):
    def replace(self,a,b,*r):
        # TEK eşleşme şart: aranan metin bir yorumda da geçiyorsa
        # replace(…,1) İLKİNİ, yani yorumu değiştirir ve kod hiç mutasyona
        # uğramadan ölçülür (K-127).
        n=self.count(a)
        if n!=1:
            sys.stderr.write('REPLACE '+str(n)+' KEZ ESLESTI (1 olmali): '+repr(a[:70])+chr(10))
            sys.exit(8)
        return _S(str.replace(self,a,b,*r))
p='$SRC'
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

    # ── MUTANT DERLENMELİ ───────────────────────────────
    #
    # Derlenmeyen bir mutant `go test`'i düşürür ve betik bunu
    # "yakalandı" diye okur — yani testin iddiası hiç sınanmadan YEŞİL
    # rapor üretilir. K-092'de `mutate-alarm.sh`'ın EN ÖNEMLİ dört
    # mutasyonu tam olarak böyle sahte çıktı; K-096 kapıyı bütün
    # betiklere yaydı.
    #
    # `-run '^$'` seçildi çünkü paketi VE test dosyalarını derler ama
    # hiçbir test koşmaz. `go build` yalnızca üretim kodunu derlerdi;
    # test kodunun derlenmesini bozan bir mutasyon yine sahte
    # "yakalandı" verirdi.
    local build_out
    if ! build_out=$(go test ./internal/dockerdrv/ -run '^$' -count=1 2>&1); then
        echo "  !! MUTANT DERLENMİYOR: $name — ölçüm YAPILMADI,"
        echo "     mutasyon derlenebilir olacak şekilde yazılmalı. Derleyici:"
        echo "$build_out" | grep -vE '^(#|FAIL|ok)' | head -3 | sed 's/^/       /'
        fail=1
        return
    fi

    if go test ./internal/dockerdrv/ -run "$WANT" -count=1 >/dev/null 2>&1; then
        echo "  KIRMIZI OLMADI: $name"
        fail=1
    else
        echo "  yakalandı: $name"
    fi
}

echo "== Yetenek ve PID sınırı mutasyonları =="

mutate "CapDrop tamamen kaldırıldı" \
    "s=s.replace('\t\t\tCapDrop:     []string{\"ALL\"},\n','',1)"

mutate "CapDrop boş listeye çevrildi" \
    "s=s.replace('CapDrop:     []string{\"ALL\"},','CapDrop:     []string{},',1)"

mutate "CapDrop yalnızca NET_RAW düşürüyor" \
    "s=s.replace('CapDrop:     []string{\"ALL\"},','CapDrop:     []string{\"NET_RAW\"},',1)"

mutate "PidsLimit gönderilmiyor" \
    "s=s.replace('\t\t\tPidsLimit:   defaultPidsLimit,\n','',1)"

mutate "PidsLimit 0 (Docker'da SINIRSIZ)" \
    "s=s.replace('const defaultPidsLimit = 512','const defaultPidsLimit = 0',1)"

mutate "PidsLimit fork bombasını durduramayacak kadar yüksek" \
    "s=s.replace('const defaultPidsLimit = 512','const defaultPidsLimit = 1000000',1)"

mutate "CapAdd geri açıldı" \
    "s=s.replace('\tCapDrop []string \`json:\"CapDrop\"\`','\tCapDrop []string \`json:\"CapDrop\"\`\n\tCapAdd  []string \`json:\"CapAdd\"\`',1); s=s.replace('CapDrop:     []string{\"ALL\"},','CapDrop:     []string{\"ALL\"},\n\t\t\tCapAdd:      []string{\"NET_RAW\"},',1)"

# Veritabanının ve Redis'in ağdaki adı (K-171, K-172)
mutate "her sürüm db takma adını alıyor" \
    "s=s.replace('if spec.ReleaseID == databaseReleaseID || spec.ReleaseID == redisReleaseID {','if spec.ReleaseID != \"\" {',1)"

mutate "veritabanı takma adsız kalıyor" \
    "s=s.replace('if spec.ReleaseID == databaseReleaseID || spec.ReleaseID == redisReleaseID {','if spec.ReleaseID == \"\" {',1)"

mutate "redis takma adsız kalıyor" \
    "s=s.replace(' || spec.ReleaseID == redisReleaseID {',' {',1)"

mutate "redis işi de takma ad alıyor" \
    "s=s.replace('spec.ReleaseID == redisReleaseID {','spec.ReleaseID == redisReleaseID || spec.ReleaseID == redisJobReleaseID {',1)"

restore
echo
if [ "$fail" -ne 0 ]; then
    echo "BAŞARISIZ: en az bir mutasyon yakalanmadı ya da uygulanamadı."
    exit 1
fi
echo "Bütün mutasyonlar yakalandı."
