#!/usr/bin/env bash
# Hazır servislerin kaynağı, parolası ve kalıcı verisi (K-196).
# kapsam: internal/catalog internal/catalog/address internal/deploy internal/health internal/api internal/cli internal/store
set -euo pipefail
cd "$(dirname "$0")/.."

testler='Service|SavedPart|Move|Migration0020'

# deneme <paket> — kapı ayrı bir Go modülünde durur.
deneme() {
    if [[ "$1" == ./build/caddy/* ]]; then (cd build/caddy && go test -count=1 "${@:2}" "./${1#./build/caddy/}"); else go test -count=1 "${@:2}" "$1"; fi
}

for p in ./internal/catalog/ ./internal/catalog/address/ ./internal/deploy/ ./internal/health/ ./internal/api/ ./internal/cli/ ./internal/store/; do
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

echo "== Hazır servisler (K-196) =="
mutate internal/deploy/parts.go 'image = p.Source.CommitSHA' 'image += p.Source.CommitSHA' 'aynı servis her derlemede yeniden başlıyor'
mutate internal/deploy/parts.go 'state.CommitSHA = p.Source.CommitSHA' 'state.CommitSHA = sha' 'servis uygulamanın imaj etiketini alıyor'
mutate internal/api/deploy.go 'Owner: src.GitOwner, Repo: src.GitRepo' 'Owner: app.GitOwner, Repo: app.GitRepo' 'izin denetimine yanlış depo gidiyor'
mutate internal/api/deploy.go 'parts.RemoveRetired(ctx, app)' 'ctx.Err()' 'kaldırılan servis başarılı dağıtımdan sonra da çalışıyor'
mutate internal/api/deploy.go 's.store.RememberVolumes(ctx, app)' 'ctx.Err()' 'yarım kurulumun verisi unutuluyor'
mutate internal/api/parts.go 'validateCommitSHA(src.CommitSha)' 'validateCommitSHA("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")' 'kısa commit kabul ediliyor'
mutate internal/api/parts.go 'if _, ok := app.Env[key]; ok {' 'if _, ok := app.Env[key]; ok && false {' 'bağlantı değişkeni eşzamanlı yazmayı eziyor'
mutate internal/api/parts.go 'if used {' 'if used && false {' 'eski disk yeni parolayla açılıyor'
mutate internal/api/appupdate.go 'upd.EnvRemove = append(upd.EnvRemove, req.GetUnsetEnv()...)' '' 'kaldırılan servisin değişkeni kalıyor'
mutate internal/catalog/address/address.go ' || slices.Contains(req.GetUnsetEnv(), key)' '' 'adres değişince silinen ayar geri geliyor'
mutate internal/health/parts.go 'if _, ok := app.PartStates[p.Name]; !ok {' 'if _, ok := app.PartStates[p.Name]; !ok && false {' 'kaydedilen servis dağıtımdan önce başlıyor'
mutate internal/cli/service.go '!slices.Contains(header.Get("kadran-services"), "1")' 'false' 'eski sunucuya bağlantı bilgisi yazılıyor'
mutate internal/cli/service.go 'c.checkFits(ctx, rpc, s.Recipe(), limit)' 'ctx.Err()' 'sığmayan servis ekleniyor'
mutate internal/cli/service.go 'c.consumeDeploy(serviceStream{stream})' 'c.consumeDeploy(stream)' 'son satırlardaki parola ekrana yazılıyor'
