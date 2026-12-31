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

# Saniye. ubuntu-latest, run 52343718616 (v0.27 PR'ının tam koşusu, 28 Aralık),
# bütün betikler sekiz parçada; süre, günlükte betiğin `▶` satırından bir
# sonrakine.
# Tahmin: dört mutate-desktop* betiği. O koşuda arayüz 1256, Go 1026 sn sürdü;
# ikiye bölününce her yarı kendi tabanını koşuyor (45 sn eklendi).
# mutate-guard.sh, mutate-notifychannels.sh ve mutate-notifystatus.sh da ilk CI ölçümüne kadar tahmin.
# mutate-security.sh, mutate-ports.sh, mutate-image.sh, mutate-magaza.sh, mutate-vynk.sh, mutate-agents.sh, mutate-autobuild.sh, mutate-gitlab.sh, mutate-requestlimit.sh, mutate-backuprestore.sh, mutate-removal.sh ve mutate-history.sh için de ilk CI ölçümüne kadar tahmin.
SURELER='
scripts/mutate-agents.sh 150
scripts/mutate-alarm.sh 62
scripts/mutate-anchor.sh 34
scripts/mutate-appdelete.sh 49
scripts/mutate-appshow.sh 61
scripts/mutate-authz.sh 86
scripts/mutate-autobuild.sh 150
scripts/mutate-autodeploy.sh 167
scripts/mutate-backup.sh 12
scripts/mutate-backuprestore.sh 90
scripts/mutate-bootstrapssh.sh 643
scripts/mutate-caps.sh 8
scripts/mutate-client.sh 94
scripts/mutate-console.sh 106
scripts/mutate-database.sh 204
scripts/mutate-desktop-even.sh 650
scripts/mutate-desktop-go-even.sh 535
scripts/mutate-desktop-go.sh 535
scripts/mutate-desktop.sh 650
scripts/mutate-domaincheck.sh 423
scripts/mutate-env.sh 46
scripts/mutate-get-kadran.sh 5
scripts/mutate-github.sh 110
scripts/mutate-gitlab.sh 120
scripts/mutate-goc.sh 42
scripts/mutate-guard.sh 120
scripts/mutate-heal.sh 35
scripts/mutate-history.sh 150
scripts/mutate-image.sh 120
scripts/mutate-magaza.sh 250
scripts/mutate-removal.sh 100
scripts/mutate-requestlimit.sh 120
scripts/mutate-uygulama-yedegi.sh 120
scripts/mutate-sleep.sh 120
scripts/mutate-install.sh 69
scripts/mutate-kasa.sh 55
scripts/mutate-keys.sh 60
scripts/mutate-logrot.sh 11
scripts/mutate-mutation-select.sh 85
scripts/mutate-mutation-shard.sh 7
scripts/mutate-netpool.sh 6
scripts/mutate-notifychannels.sh 60
scripts/mutate-notifycontract.sh 5
scripts/mutate-notifystatus.sh 60
scripts/mutate-ports.sh 120
scripts/mutate-proxyadmin.sh 8
scripts/mutate-proxyguard.sh 25
scripts/mutate-proxywatch.sh 352
scripts/mutate-prune.sh 29
scripts/mutate-redirects.sh 69
scripts/mutate-redis.sh 111
scripts/mutate-servis.sh 120
scripts/mutate-apprun.sh 120
scripts/mutate-preview.sh 150
scripts/mutate-release.sh 85
scripts/mutate-resources.sh 39
scripts/mutate-restore.sh 29
scripts/mutate-scaledown.sh 19
scripts/mutate-security.sh 120
scripts/mutate-servers.sh 178
scripts/mutate-supervisor.sh 29
scripts/mutate-totp.sh 742
scripts/mutate-traffic.sh 265
scripts/mutate-units.sh 36
scripts/mutate-volumes.sh 88
scripts/mutate-vynk.sh 120
scripts/mutate-watchdog.sh 227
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
