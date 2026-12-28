#!/usr/bin/env bash
# K-182: yoklama, kilit altındaki karar, kayıt ve yetki.
# kapsam: internal/autodeploy internal/api internal/store
set -euo pipefail
cd "$(dirname "$0")/.."

testler() {
    go test -count=1 -run "$1" ./internal/api/ ./internal/autodeploy/
}

secim='^Test(AutoDeploy|RetryAfter)'
if ! testler "$secim"; then
    echo "!! TABAN KIRMIZI: ölçüm yapılmadı"
    exit 1
fi

yedek=$(mktemp -d)
aktif=''
restore() {
    if [[ -n "$aktif" ]]; then
        cp "$yedek/original" "$aktif" || exit 1
        aktif=''
    fi
}
trap 'restore; rm -rf "$yedek"' EXIT
trap 'exit 1' INT TERM HUP
fail=0

mutate() {
    local ad="$1" dosya="$2"
    restore
    cp "$dosya" "$yedek/original"
    aktif="$dosya"
    if ! python3 - "$dosya" "$3" "$4" <<'PY'
from pathlib import Path
import sys

path = Path(sys.argv[1])
old, new = sys.argv[2:]
source = path.read_bytes()
needle = old.encode()
count = source.count(needle)
if count != 1:
    sys.exit(f"{path}: {count} KEZ ESLESTI (1 olmali): {old!r}")
if old == new:
    sys.exit("Aynı metin")
path.write_bytes(source.replace(needle, new.encode(), 1))
PY
    then
        echo "!! MUTASYON UYGULANAMADI: $ad"
        fail=1
    elif ! testler '^$' >"$yedek/log" 2>&1; then
        echo "!! MUTANT DERLENMİYOR: $ad"
        cat "$yedek/log"
        fail=1
    elif testler "$secim" >"$yedek/log" 2>&1; then
        echo "  KIRMIZI OLMADI: $ad"
        fail=1
    elif grep -qE '^--- FAIL: Test(AutoDeploy|RetryAfter)' "$yedek/log"; then
        echo "  yakalandı: $ad"
    else
        echo "!! TEST HATASI: $ad"
        cat "$yedek/log"
        fail=1
    fi
}

mutate "uç dağıtımdan önce yazılmıyor" internal/store/autodeploy.go 'sha, now, sha, now, id' '"", now, sha, now, id'
mutate "başlamış deneme kayboluyor" internal/store/autodeploy.go "outcome='running',detail=''" "outcome='success',detail=''"
mutate "taban da dağıtılıyor" internal/autodeploy/apply.go ' && a.SeenSHA != sha' ''
mutate "eski commit yeniden dağıtılıyor" internal/autodeploy/apply.go 'attempt = !exists' 'attempt = !exists || attempt'
mutate "başarısız deneme yeniden deneniyor" internal/autodeploy/apply.go 'a.SeenSHA != sha' '(a.SeenSHA != sha || a.Outcome == "interrupted")'
mutate "eski kuşak geçiyor" internal/autodeploy/apply.go ' || a.Generation != old.Generation' ''
mutate "aynı adla yeni uygulama eski ucu alıyor" internal/autodeploy/apply.go ' || a.Instance != old.Instance' ''
mutate "kilitte dal karşılaştırılmıyor" internal/autodeploy/apply.go ' || a.Branch != old.Branch' ''
mutate "kuyrukta duraklatılan dal işleniyor" internal/autodeploy/apply.go ' || a.Paused()' ''
mutate "duraklatılan dal sorgulanıyor" internal/autodeploy/loop.go ' || a.Paused()' ''
mutate "etikete düşebilen sorgu" internal/api/autodeploy.go '"heads/"+app.GitBranch' 'app.GitBranch'
mutate "kapatmak da bağlantı istiyor" internal/api/autodeploy.go 'if !enabled {' 'if !enabled && s.git != nil {'
mutate "başka sunucuda izleme açılıyor" internal/api/autodeploy.go 'app.GitHost != "github.com"' 'app.GitHost == ""'
mutate "bağlantısız açılıyor" internal/api/autodeploy.go 'conn.GetState() != kadranv1.GitHubConnection_STATE_CONNECTED || ' ''
mutate "yeniden bağlantı koşulu atlanıyor" internal/api/autodeploy.go ' || conn.GetReconnectRequired()' ''
mutate "ayar taze kod istemiyor" internal/api/freshcode.go 'KadranService_SetAutoDeploy_FullMethodName:      true' 'KadranService_SetAutoDeploy_FullMethodName:      false'
mutate "dal değişimi taze kod istemiyor" internal/api/appupdate.go 'if a.Enabled {' 'if !a.Enabled {'
mutate "derleme hatası başarı sayılıyor" internal/api/deploy.go 'result = autodeploy.BuildFailed' 'result = autodeploy.Success'
mutate "vekil beklemesi başarı sayılıyor" internal/api/deploy.go 'result = autodeploy.ProxyPending' 'result = autodeploy.Success'
mutate "kapanmayan konteyner başarı sayılıyor" internal/api/deploy.go 'result = autodeploy.DrainFailed' 'result = autodeploy.Success'
mutate "açılışta kesinti tanınmıyor" internal/autodeploy/outcome.go 'a.Outcome == "running"' 'a.Outcome == "pending"'
mutate "iptal kesinti sayılmıyor" internal/autodeploy/apply.go 'outcome = Interrupted' 'outcome = Failed'
mutate "hata alarmı açılmıyor" internal/autodeploy/outcome.go 'outcome != Success &&' 'outcome == Success &&'
mutate "başarıda alarm kalıyor" internal/api/deploy.go 's.clearAutoAlarm(ctx, appID)' 's.clearAutoAlarm(ctx, "")'
mutate "kapatınca alarm kalıyor" internal/api/autodeploy.go 's.clearAutoAlarm(ctx, app.ID)' 's.clearAutoAlarm(ctx, "")'
mutate "kota diğer uygulamaları durdurmuyor" internal/autodeploy/loop.go 'time.Now().Before(b.until) || time.Now().Before(l.cooldown)' 'time.Now().Before(b.until)'
mutate "bir saatlik sınır kalkıyor" internal/autodeploy/loop.go 'min(info.GetRetryDelay().AsDuration(), time.Hour)' 'info.GetRetryDelay().AsDuration()'
mutate "bekleme kaydı kayboluyor" internal/autodeploy/loop.go 'l.retry = next' 'l.retry = nil'
mutate "silme izlemeyi açık bırakıyor" internal/api/appdelete.go 's.store.DisableAutoDeploy(ctx, appID)' 'ctx.Err()'
mutate "denetim aktörü yanlış" internal/api/autodeploy.go 'Origin: "auto-deploy"' 'Origin: "unknown"'

restore
if ((fail)); then
    echo "SONUÇ: ölçüm eksik veya yakalanmayan mutasyon var."
    exit 1
fi
echo "SONUÇ: tüm mutasyonlar yakalandı."
