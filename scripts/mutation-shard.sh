#!/usr/bin/env bash
# Seçilen mutasyon betiklerini (stdin; boşluk ya da satırla ayrılmış) N
# parçaya böler. Her parça bir satır, betikler boşlukla ayrılmış (K-164).
#
# Tam koşu tek işte 71 dk sürüyordu. Betikler 5 sn ile 10 dk arasında;
# ad sırasıyla eşit sayıda bölmek ağır betikleri aynı parçaya koyabilir.
# Bu yüzden en uzun süren önce, o an en hafif parçaya (LPT). Eşitlikte ad
# sırası: aynı seçim her koşuda aynı parçaları verir.
#
# Süreler CI'da ölçüldü. Tabloda olmayan betik VARSAYILAN süreyle yine bir
# parçaya girer: tablonun eskimesi yalnız dengeyi bozar, betik düşürmez.
# Betik sayısı N'den azsa parça sayısı betik sayısıdır; boş parça olmaz.
#
# Kullanım: scripts/mutation-select.sh < degisen | scripts/mutation-shard.sh 8
#           scripts/mutation-shard.sh --agirlik scripts/mutate-env.sh
set -euo pipefail
export LC_ALL=C

VARSAYILAN=60

# Saniye. ubuntu-latest, run 52191953360 (v0.24.0 tam koşusu, 28 Aralık), bütün
# betikler beş parçada; süre, günlükte betiğin `▶` satırından bir sonrakine.
# Tahmin: mutate-desktop.sh ile mutate-desktop-go.sh. O koşuda tek betikti ve
# 1556 sn sürdü (arayüz 751, Go 805); ikiye bölününce her biri kendi tabanını
# koşuyor (45 sn eklendi). Sonraki tam koşu yerini alır.
# mutate-autodeploy.sh ile mutate-notifychannels.sh süreleri ilk CI ölçümüne kadar tahmin.
SURELER='
scripts/mutate-alarm.sh 76
scripts/mutate-anchor.sh 45
scripts/mutate-appdelete.sh 22
scripts/mutate-appshow.sh 48
scripts/mutate-authz.sh 99
scripts/mutate-autodeploy.sh 150
scripts/mutate-backup.sh 12
scripts/mutate-bootstrapssh.sh 641
scripts/mutate-caps.sh 10
scripts/mutate-client.sh 93
scripts/mutate-console.sh 104
scripts/mutate-database.sh 261
scripts/mutate-desktop.sh 796
scripts/mutate-desktop-go.sh 850
scripts/mutate-domaincheck.sh 418
scripts/mutate-env.sh 56
scripts/mutate-get-kadran.sh 6
scripts/mutate-github.sh 158
scripts/mutate-goc.sh 62
scripts/mutate-heal.sh 19
scripts/mutate-install.sh 60
scripts/mutate-kasa.sh 57
scripts/mutate-keys.sh 64
scripts/mutate-logrot.sh 14
scripts/mutate-mutation-select.sh 101
scripts/mutate-mutation-shard.sh 8
scripts/mutate-netpool.sh 8
scripts/mutate-notifychannels.sh 60
scripts/mutate-notifycontract.sh 5
scripts/mutate-proxyadmin.sh 7
scripts/mutate-proxyguard.sh 18
scripts/mutate-proxywatch.sh 370
scripts/mutate-prune.sh 35
scripts/mutate-redirects.sh 90
scripts/mutate-redis.sh 84
scripts/mutate-release.sh 90
scripts/mutate-resources.sh 49
scripts/mutate-restore.sh 27
scripts/mutate-scaledown.sh 24
scripts/mutate-servers.sh 147
scripts/mutate-supervisor.sh 37
scripts/mutate-totp.sh 630
scripts/mutate-traffic.sh 390
scripts/mutate-units.sh 36
scripts/mutate-volumes.sh 68
scripts/mutate-watchdog.sh 236
'

# Her betik için "süre ad" satırı.
sureli() {
    awk -v v="$VARSAYILAN" 'NR == FNR { if (NF == 2) w[$1] = $2; next }
        { print (($0 in w) ? w[$0] : v), $0 }' <(printf '%s\n' "$SURELER") -
}

if [ "${1:-}" = "--agirlik" ]; then
    printf '%s\n' "$2" | sureli | cut -d' ' -f1
    exit 0
fi

n="${1:-}"
if ! [[ "$n" =~ ^[1-9][0-9]*$ ]]; then
    echo "kullanım: $0 <parça sayısı> < betikler" >&2
    exit 2
fi

betikler="$(tr -s ' \t' '\n' | grep -v '^$' | sort -u || true)"
if [ -z "$betikler" ]; then
    exit 0
fi
k="$(wc -l <<<"$betikler")"
if [ "$n" -gt "$k" ]; then
    n="$k"
fi

# int(n): yukarıdaki denetim atlanırsa (mutasyon) `x` dize olarak kıyaslanır,
# `p <= n` hiç yanlış olmaz ve döngü belleği bitirir. CI'da runner böyle
# kapandı (K-164); sayıya zorlanınca döngü hiç dönmez.
sureli <<<"$betikler" | sort -k1,1nr -k2,2 |
    awk -v n="$n" 'BEGIN { n = int(n) }
        {
            en = 1
            for (p = 2; p <= n; p++) if (yuk[p] < yuk[en]) en = p
            yuk[en] += $1
            parca[en] = parca[en] " " $2
        }
        END { for (p = 1; p <= n; p++) print substr(parca[p], 2) }'
