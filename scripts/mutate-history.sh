#!/usr/bin/env bash
# v0.32.1'in (K-218…K-225) testleri GERÇEKTEN bir şey koruyor mu, onu ölçer.
#
# ── Neyin bozulması EN PAHALI ───────────────────────────────────────
#
#   - Ziyaretçiye giden sayfanın Caddy yer tutucusu ya da HTML taşıması.
#   - İzni verilmemiş sunucuyu ajana açmak; ajanın kayıtsız adrese bağlanması.
#   - Yedek alınamadan ya da kod sorulmadan uygulamayı kaldırmak.
#   - Ölçülmeyen zamanı sıfır göstermek, aynı saniyeyi iki kez saymak.
#   - Verisini kaybeden mağaza güncellemesini "geçti" saymak.
#
# İki modül ölçülür: kök ve desktop/. Düzenek diğerleriyle aynı:
# tek eşleşme (K-127), yeşil taban, derleme kapısı (K-096).
#
# kapsam: internal/history/ internal/catalog/refresh/ internal/proxydrv/pages.go internal/store/history.go internal/cli/mcpfleet.go
set -uo pipefail

cd "$(dirname "$0")/.."

FILES=(
    internal/history/count.go
    internal/history/loop.go
    internal/store/history.go
    internal/proxydrv/pages.go
    internal/api/pages.go
    internal/api/appdelete.go
    internal/cli/mcpfleet.go
    desktop/internal/notify/quiet.go
    internal/catalog/refresh/trial.go
    internal/catalog/refresh/apply.go
    internal/catalog/refresh/main.go
    internal/catalog/refresh/recipe.go
)
BAKDIR=$(mktemp -d)
bak() { printf '%s/%s' "$BAKDIR" "${1//\//__}"; }
for f in "${FILES[@]}"; do cp "$f" "$(bak "$f")"; done
restore() { for f in "${FILES[@]}"; do cp "$(bak "$f")" "$f"; done; }
trap 'restore; rm -rf "$BAKDIR"' EXIT

fail=0

# Paket yolu desktop/ ile başlıyorsa o modülde koşar.
go_test() {
    local pkg="$1"
    shift
    case "$pkg" in
        ./desktop/*) (cd desktop && go test "./${pkg#./desktop/}" -count=1 -timeout 120s "$@") ;;
        *) go test "$pkg" -count=1 -timeout 120s "$@" ;;
    esac
}

declare -A TABAN=()
taban_yesil() {
    local key="$1 $2"
    [[ -n "${TABAN[$key]:-}" ]] && return 0
    restore
    # -v: desen hiçbir testi seçmezse go test yine 0 döner.
    local out
    if ! out=$(go_test "$1" -run "$2" -v 2>&1) || [[ "$out" != *"--- PASS"* ]]; then
        echo "!! TABAN KIRMIZI: mutasyonsuz kodda '$1 $2' düşüyor ya da hiç test seçmiyor — ölçüm YAPILMADI"
        exit 1
    fi
    TABAN[$key]=1
}

# mutate <ad> <dosya> <paket> <test-deseni>   (python ifadesi stdin'den)
mutate() {
    local name="$1" file="$2" pkg="$3" want="$4" expr
    expr="$(cat)"
    taban_yesil "$pkg" "$want"
    restore
    if ! MUT_FILE="$file" MUT_EXPR="$expr" python - <<'PY'
import io, os, sys
class _S(str):
    def replace(self, a, b, *r):
        n = self.count(a)
        if n != 1:
            sys.stderr.write('REPLACE ' + str(n) + ' KEZ ESLESTI (1 olmali): ' + repr(a[:70]) + chr(10))
            sys.exit(8)
        return _S(str.replace(self, a, b, *r))
p = os.environ['MUT_FILE']
s = _S(io.open(p, encoding='utf-8').read())
o = s
exec(os.environ['MUT_EXPR'])
if s == o:
    sys.exit(9)
io.open(p, 'w', encoding='utf-8', newline='\n').write(s)
PY
    then
        echo "  !! MUTASYON UYGULANAMADI: $name — betik bozuk, ölçüm YAPILMADI"
        fail=1
        return
    fi
    local build_out
    if ! build_out=$(go_test "$pkg" -run '^$' 2>&1); then
        echo "  !! MUTANT DERLENMİYOR: $name — ölçüm YAPILMADI. Çıktı:"
        echo "$build_out" | grep -vE '^(#|FAIL|ok)' | head -3 | sed 's/^/       /'
        fail=1
        return
    fi
    if go_test "$pkg" -run "$want" >/dev/null 2>&1; then
        echo "  KIRMIZI OLMADI: $name"
        fail=1
    else
        echo "  yakalandı: $name"
    fi
}

echo "== Geçmiş =="
mutate "son dakika iki kez sayılıyor" internal/history/count.go ./internal/history/ 'TestCount' <<'EOF'
s = s.replace('if at <= mark {', 'if at < mark {', 1)
EOF
mutate "bakım ölçülmüş sıfır oluyor" internal/history/loop.go ./internal/history/ 'TestEveryRoutedAppIsAskedByItsOwnKey' <<'EOF'
s = s.replace('d.Domain == "" || d.Pages.Maintenance', 'd.Domain == ""', 1)
EOF
mutate "sayaç küçülünce sıfır yazılıyor" internal/history/loop.go ./internal/history/ 'TestHostRatesNeedTwoCloseReadings' <<'EOF'
s = s.replace('before == nil || after == nil || *after < *before', 'before == nil || after == nil', 1)
EOF
mutate "uzun aradan hız çıkıyor" internal/history/loop.go ./internal/history/ 'TestHostRatesNeedTwoCloseReadings' <<'EOF'
s = s.replace('elapsed <= 2*SampleInterval', 'elapsed <= 2000*SampleInterval', 1)
EOF
mutate "işaret ilerlemiyor" internal/store/history.go ./internal/store/ 'TestTrafficHoursAddUpAndMoveTheMark' <<'EOF'
s = s.replace('counted_unix = excluded.counted_unix`', 'counted_unix = counted_unix`', 1)
EOF
mutate "kaynak ölçümü silinmiyor" internal/store/history.go ./internal/store/ 'TestPruneHistoryKeepsTheRest' <<'EOF'
s = s.replace('DELETE FROM host_samples WHERE at_unix < ?', 'DELETE FROM host_samples WHERE at_unix < ? - 999999999', 1)
EOF

echo "== Yavaş uygulama =="
mutate "tam 10 sn alarm veriyor" internal/history/count.go ./internal/history/ 'TestSlowStreaks' <<'EOF'
s = s.replace('t.P95Micro > slowLimit', 't.P95Micro >= slowLimit', 1)
EOF
mutate "tek yavaş dakika yetiyor" internal/history/count.go ./internal/history/ 'TestSlowStreaks' <<'EOF'
s = s.replace('slowMinutes  = 3', 'slowMinutes  = 1', 1)
EOF
mutate "kalkan uygulamanın alarmı açık kalıyor" internal/history/loop.go ./internal/history/ 'TestSlowAppRaisesAndClearsItsOwnAlarm' <<'EOF'
s = s.replace('l.alarms.Clear(ctx, alarm.KindAppSlow+":"+id)', '_ = alarm.KindAppSlow', 1)
EOF

echo "== Sayfalar =="
mutate "yer tutucu sayfaya geçiyor" internal/proxydrv/pages.go ./internal/proxydrv/ 'TestSitePagesRoundTrip' <<'EOF'
s = s.replace('return braces.Replace(html.EscapeString(s))', 'return html.EscapeString(s)', 1)
EOF
mutate "HTML sayfaya geçiyor" internal/proxydrv/pages.go ./internal/proxydrv/ 'TestPageTextIsNeverMarkup' <<'EOF'
s = s.replace('return braces.Replace(html.EscapeString(s))', 'return braces.Replace(s)', 1)
EOF
mutate "satır sonu kabul ediliyor" internal/proxydrv/pages.go ./internal/proxydrv/ 'TestSitePagesAreRefused' <<'EOF'
s = s.replace('return !unicode.IsPrint(c)', 'return c == 0 && !unicode.IsPrint(c)', 1)
EOF
mutate "alan adı olmayan uygulama bakıma alınıyor" internal/api/pages.go ./internal/api/ 'TestMaintenanceNeedsADomain' <<'EOF'
s = s.replace('p.GetMaintenance() && spec.GetDomain() == ""', 'p.GetMaintenance() && spec.GetDomain() == "x"', 1)
EOF

echo "== Kaldırma =="
mutate "servisler yedeklenmeden gidiyor" internal/api/appdelete.go ./internal/api/ 'TestUninstall' <<'EOF'
s = s.replace('if !req.GetSkipBackup() {', 'if req.GetSkipBackup() {', 1)
EOF
mutate "kod sorulmuyor" internal/api/appdelete.go ./internal/api/ 'TestDeleteLiveApp' <<'EOF'
s = s.replace('s.proveDelete(ctx, live != "")', 's.proveDelete(ctx, false)', 1)
EOF

echo "== Ajanlar =="
mutate "izni verilmemiş sunucu okunuyor" internal/cli/mcpfleet.go ./internal/cli/ 'TestFleetStartsClosed' <<'EOF'
s = s.replace('s.explicit = true', 's.explicit = false', 1)
EOF
mutate "yazma için sunucu adı istenmiyor" internal/cli/mcpfleet.go ./internal/cli/ 'TestFleet' <<'EOF'
s = s.replace('if changes && name == "" {', 'if changes && name == "x" {', 1)
EOF

echo "== Bildirimler =="
mutate "kritik alarm sessiz saatte bekliyor" desktop/internal/notify/quiet.go ./desktop/internal/notify/ 'TestQuiet' <<'EOF'
s = s.replace('!r.Quiet || a.Severity == critical', '!r.Quiet', 1)
EOF
mutate "gece yarısını aşan aralık boş" desktop/internal/notify/quiet.go ./desktop/internal/notify/ 'TestQuietRange' <<'EOF'
s = s.replace('at >= r.QuietFrom || at < r.QuietTo', 'at >= r.QuietFrom && at < r.QuietTo', 1)
EOF

echo "== Mağaza =="
mutate "silinen veri geçti sayılıyor" internal/catalog/refresh/trial.go ./internal/catalog/refresh/ 'TestCompareSeesLostData' <<'EOF'
s = s.replace('(was > 0 && now <= 1)', '(was > 0 && now < 0)', 1)
EOF
mutate "hata yanıtı sağlıklı sayılıyor" internal/catalog/refresh/trial.go ./internal/catalog/refresh/ 'TestProbeWantsAGoodAnswer' <<'EOF'
s = s.replace('resp.StatusCode >= http.StatusBadRequest', 'resp.StatusCode >= 600', 1)
EOF
mutate "düşen deneme tarife yazılıyor" internal/catalog/refresh/apply.go ./internal/catalog/refresh/ 'TestApplyWritesOnlyWhatPassed' <<'EOF'
s = s.replace('\t\tif !r.OK {\n\t\t\tcontinue\n\t\t}\n\t\tpath :=', '\t\tpath :=', 1)
EOF
mutate "silinmiş imaj söylenmiyor" internal/catalog/refresh/main.go ./internal/catalog/refresh/ 'TestCheckImagesNamesTheMissingOne' <<'EOF'
s = s.replace('\t\tif err != nil {\n\t\t\treturn fmt.Errorf("%s: %s@%s: %w"', '\t\tif err != nil && !errors.Is(err, errGone) {\n\t\t\treturn fmt.Errorf("%s: %s@%s: %w"', 1)
EOF
mutate "büyük atlama işaretlenmiyor" internal/catalog/refresh/recipe.go ./internal/catalog/refresh/ 'TestJump' <<'EOF'
s = s.replace('return was != now,', 'return was == now,', 1)
EOF
mutate "sonuç dosyası imajı seçiyor" internal/catalog/refresh/apply.go ./internal/catalog/refresh/ 'TestResultsCannotChooseTheImage' <<'EOF'
s = s.replace('u, ok := byID[r.ID]', 'u, ok := byID[r.ID]\n\t\tu.Changes = r.Changes', 1)
EOF
mutate "root olan deneme bağlantıyı izliyor" internal/catalog/refresh/trial.go ./internal/catalog/refresh/ 'TestMarkDoesNotFollowLinks' <<'EOF'
s = s.replace('!info.Mode().IsRegular() || info.Size() != int64(len(markerText))', 'info.Size() < 0', 1).replace('disk.Lstat(', 'os.Lstat(dir + "/" + ', 1).replace('disk.ReadFile(', 'os.ReadFile(dir + "/" + ', 1)
EOF

restore
if [ "$fail" -ne 0 ]; then
    echo "SONUÇ: en az bir mutant yakalanmadı ya da ölçülemedi."
    exit 1
fi
echo "Bütün mutasyonlar yakalandı."
