#!/usr/bin/env bash
# İstek sınırının (K-210) testleri GERÇEKTEN bir şey koruyor mu, onu ölçer.
#
# ── Neyin bozulması EN PAHALI ───────────────────────────────────────
#
#   - Uydurma başlıkla sınırı atlamak; Cloudflare arkasında herkesi birden kesmek.
#   - Sınırın hiç kesmemesi ya da ziyaretçiyi kilitli bırakması.
#   - Belleğin sınırsız büyümesi.
#   - Vekilin rotayı sınırsız kabul etmesi; eski sunucuda "kaydedildi" denmesi.
#
# Üç modül ölçülür: kök, build/caddy/ ve desktop/. Düzenek diğerleriyle aynı:
# tek eşleşme (K-127), yeşil taban, derleme kapısı (K-096).
#
# kapsam: build/caddy/limit/ internal/proxydrv/limit.go internal/cli/ratelimit.go
set -uo pipefail

cd "$(dirname "$0")/.."

FILES=(
    build/caddy/limit/handler.go internal/proxydrv/config.go internal/proxydrv/routes.go internal/proxydrv/client.go
    internal/store/deployments.go internal/deploy/reconcile.go internal/api/appupdate.go
    internal/cli/ratelimit.go desktop/internal/console/redact.go
)
BAKDIR=$(mktemp -d)
bak() { printf '%s/%s' "$BAKDIR" "${1//\//__}"; }
for f in "${FILES[@]}"; do cp "$f" "$(bak "$f")"; done
restore() { for f in "${FILES[@]}"; do cp "$(bak "$f")" "$f"; done; }
trap 'restore; rm -rf "$BAKDIR"' EXIT

fail=0

# Paket yolu desktop/ ya da build/caddy/ ile başlıyorsa o modülde koşar.
go_test() {
    local pkg="$1"
    shift
    case "$pkg" in
        ./desktop/*) (cd desktop && go test "./${pkg#./desktop/}" -count=1 -timeout 120s "$@") ;;
        ./build/caddy/*) (cd build/caddy && go test "./${pkg#./build/caddy/}" -count=1 -timeout 120s "$@") ;;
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



echo "== Sayaç =="
mutate "uydurma başlık sayacı atlatıyor" build/caddy/limit/handler.go ./build/caddy/limit/ 'TestVisitorAddress' <<'EOF'
s = s.replace('p.Contains(ip) })', 'p.Contains(ip) || len(sent) > 0 })', 1)
EOF
mutate "Cloudflare arkasında herkes tek ziyaretçi" build/caddy/limit/handler.go ./build/caddy/limit/ 'TestVisitorAddress' <<'EOF'
s = s.replace('len(sent) == 1 &&', 'len(sent) == 99 &&', 1)
EOF
mutate "IPv6'da her adres ayrı ziyaretçi" build/caddy/limit/handler.go ./build/caddy/limit/ 'TestVisitorAddress' <<'EOF'
s = s.replace('bits = 64', 'bits = 128', 1)
EOF
mutate "dakika dönünce sayaç sıfırlanıyor" build/caddy/limit/handler.go ./build/caddy/limit/ 'TestWindowSlides' <<'EOF'
s = s.replace('c.past = c.now', 'c.past = nil', 1)
EOF
mutate "sınır bir fazla geçiriyor" build/caddy/limit/handler.go ./build/caddy/limit/ 'TestLimitStops|TestWindowSlides' <<'EOF'
s = s.replace('< float64(limit) {', '<= float64(limit) {', 1)
EOF
mutate "bekleme süresi yetmiyor" build/caddy/limit/handler.go ./build/caddy/limit/ 'TestRetryAfterIsEnough' <<'EOF'
s = s.replace('return left + time.Duration(share*float64(time.Minute)) + time.Second', 'return left + 0*time.Duration(share)', 1)
EOF
mutate "adres tablosu sınırsız" build/caddy/limit/handler.go ./build/caddy/limit/ 'TestCounterIsBounded' <<'EOF'
s = s.replace('seen || len(c.now) < maxVisitors', 'seen || len(c.now) < 9*maxVisitors', 1)
EOF
mutate "dolu tablo yeni ziyaretçiyi kesiyor" build/caddy/limit/handler.go ./build/caddy/limit/ 'TestCounterIsBounded' <<'EOF'
s = s.replace('\t\t\tc.now[ip] = now + 1\n\t\t}\n', '\t\t\tc.now[ip] = now + 1\n\t\t} else {\n\t\t\treturn false, time.Second\n\t\t}\n', 1)
EOF
mutate "uygulamalar sayacı paylaşıyor" build/caddy/limit/handler.go ./build/caddy/limit/ 'TestReloadKeepsTheCounts' <<'EOF'
s = s.replace('counters.LoadOrStore(h.Key,', 'counters.LoadOrStore("x",', 1).replace('counters.Delete(h.Key)', 'counters.Delete("x")', 1)
EOF

echo "== Rota =="
mutate "sınır rotaya yazılmıyor" internal/proxydrv/config.go ./internal/proxydrv/ 'TestLimit' <<'EOF'
s = s.replace('if r.Limit != 0 {', 'if r.Limit == 1 {', 1)
EOF
mutate "aralık dışı sınır kabul ediliyor" internal/proxydrv/config.go ./internal/proxydrv/ 'TestFixedConfigRejectsABadLimit' <<'EOF'
s = s.replace('!ValidRequestLimit(r.Limit) || r.Traffic', 'r.Traffic', 1)
EOF
mutate "aracı sınırı düşürüyor" internal/proxydrv/routes.go ./internal/proxydrv/ 'TestLimitHandlerRoundTrips' <<'EOF'
s = s.replace('Limit: r.Limit, Asleep', 'Asleep', 1)
EOF
mutate "canlı rotada düşen sınır görülmüyor" internal/proxydrv/client.go ./internal/proxydrv/ 'TestMatchesSeesLimitDrift' <<'EOF'
s = s.replace('if h.Handler == limitHandler {', 'if h.Handler == limitHandler+"x" {', 1)
EOF
mutate "önizleme sınırsız açılıyor" internal/store/deployments.go ./internal/store/ 'TestPreviewGateFollowsParent' <<'EOF'
s = s.replace('COALESCE((SELECT p.request_limit FROM apps p WHERE p.id = a.preview_of), a.request_limit)', 'a.request_limit', 1)
EOF
mutate "taşınan canlı rota eski sınırla kalıyor" internal/deploy/reconcile.go ./internal/deploy/ 'TestReconcileUsesDesiredLimit' <<'EOF'
s = s.replace('Limit: p.limits[appID], ', '', 1)
EOF
mutate "sınır vekile gitmiyor" internal/api/appupdate.go ./internal/api/ 'TestRequestLimit' <<'EOF'
s = s.replace('if upd.RequestLimit != nil {\n\t\tother', 'if upd.RequestLimit != nil && *upd.RequestLimit == 1 {\n\t\tother', 1)
EOF

echo "== İstemciler =="
mutate "eski sunucuda kaydedildi deniyor" internal/cli/ratelimit.go ./internal/cli/ 'TestRateLimitUpdate' <<'EOF'
s = s.replace('req.GetRequestLimit() != s.GetRequestLimit()', 'req.GetRequestLimit() < s.GetRequestLimit()', 1)
EOF
mutate "başlatma komutu konsol geçmişinde" desktop/internal/console/redact.go ./desktop/internal/console/ 'TestRedactSharedCases' <<'EOF'
s = s.replace('"pre-deploy", "post-deploy", "start"}\n\n// wholeFlags', '"pre-deploy", "post-deploy"}\n\n// wholeFlags', 1)
EOF

restore
if [ "$fail" -ne 0 ]; then
    echo "SONUÇ: en az bir mutant yakalanmadı ya da ölçülemedi."
    exit 1
fi
echo "Bütün mutasyonlar yakalandı."
