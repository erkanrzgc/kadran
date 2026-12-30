#!/usr/bin/env bash
# Uyku ve ilk istekte uyanma (K-204). Her mutant kendi alt kabuğunda geri alınır.
# kapsam: build/caddy/traffic internal/sleep internal/health internal/deploy internal/proxydrv internal/proxyguard internal/api internal/cli internal/store
set -euo pipefail
cd "$(dirname "$0")/.."

testler='Sleep|Wake|Activity'

# deneme <paket> — sayaç ayrı bir Go modülünde durur.
deneme() {
    if [[ "$1" == ./build/caddy/* ]]; then (cd build/caddy && go test -count=1 "${@:2}" "./${1#./build/caddy/}"); else go test -count=1 "${@:2}" "$1"; fi
}

for p in ./build/caddy/traffic/ ./internal/sleep/ ./internal/health/ ./internal/deploy/ ./internal/proxydrv/ ./internal/proxyguard/ ./internal/api/ ./internal/cli/ ./internal/store/; do
    if ! deneme "$p" -run "$testler"; then
        echo "!! TABAN KIRMIZI: ölçüm yapılmadı"
        exit 1
    fi
done

# mutate <dosya> <aranan> <yerine> <ad>
mutate() (
    hedef="$1"
    paket="./$(dirname "$hedef")/"
    yedek=$(mktemp)
    cp "$hedef" "$yedek"
    restore() { cp "$yedek" "$hedef" && rm -f "$yedek"; }
    trap restore EXIT

    python - "$hedef" "$2" "$3" <<'PY'
import sys
from pathlib import Path
p = Path(sys.argv[1])
a, b = sys.argv[2:]
s = p.read_text(encoding="utf-8")
n = s.count(a)
if n != 1 or a == b:
    sys.exit(f"REPLACE {n} KEZ ESLESTI (1 olmali): {a!r}")
p.write_text(s.replace(a, b), encoding="utf-8")
PY
    if ! deneme "$paket" -run '^$'; then
        echo "!! MUTANT DERLENMİYOR: $4"
        exit 1
    fi
    if sonuc=$(deneme "$paket" -run "$testler" 2>&1); then
        echo "  KIRMIZI OLMADI: $4"
        exit 1
    fi
    if ! grep -q '^--- FAIL: Test' <<<"$sonuc"; then
        echo "!! Test hatası doğrulanamadı: $4"
        echo "$sonuc"
        exit 1
    fi
    echo "  yakalandı: $4"
)


echo "== Uyuyan uygulama (K-204) =="
mutate build/caddy/traffic/store.go 'r.Status < 400 || r.Status >= 500' 'true' '4xx yanıtları uygulamayı uyanık tutuyor'
mutate build/caddy/traffic/handler.go 'h.scope.active++' 'h.scope.active += 0' 'açık bağlantı sayılmıyor'
mutate build/caddy/traffic/handler.go 'if h.Wake {' 'if false {' 'uyandıran istek hemen görünmüyor'
mutate internal/sleep/loop.go 'a.Active == 0 && ' '' 'açık bağlantı varken uyutuluyor'
mutate internal/sleep/loop.go 'if !ok || a.Last == 0 && zero == 0 || !idle(cur, a, zero, now)' 'if false && (!ok || a.Last == 0 && zero == 0 || !idle(cur, a, zero, now))' 'kilit içindeki okuma boşa düşüyor'
mutate internal/sleep/loop.go 'a.Last >= d.AsleepSince' 'a.Last > d.AsleepSince' 'aynı saniyedeki istek kayboluyor'
mutate internal/sleep/loop.go 'return errors.Join(startErr, l.clear(ctx, id))' 'return startErr' 'kapı düşünce gözetmen devralamıyor'
mutate internal/health/supervisor.go 'if d.AsleepSince != 0 {' 'if false {' 'uyuyan uygulama gözetiliyor'
mutate internal/health/parts.go 'current.AsleepSince != 0 || ' '' 'sıra beklerken uyuyan yan servis başlatılıyor'
mutate internal/deploy/reconcile.go 'Asleep:    d.AsleepSince != 0,' 'Asleep:    false,' 'uyuyan uygulama rotasız kalıyor'
mutate internal/proxydrv/config.go 'Wake: true' 'Wake: false' 'uyuyan rota isteği kaçırıyor'
mutate internal/proxyguard/guard.go 'dec.DisallowUnknownFields()' '_ = dec' 'uyandırma sayfasına serbest metin kabul ediliyor'
mutate internal/api/appvalidate.go 'n < 5 || n > 10080' 'n < 4 || n > 10080' 'dört dakikalık uyku kabul ediliyor'
mutate internal/cli/sleep.go 'req.GetSleepAfterMinutes() != s.GetSleepAfterMinutes()' 'false' 'eski sunucu ayarı kaydetmiş görünüyor'
