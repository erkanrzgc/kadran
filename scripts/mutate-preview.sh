#!/usr/bin/env bash
# Dal önizlemeleri (K-202).
# kapsam: internal/preview internal/api internal/cli internal/github internal/store
set -euo pipefail
cd "$(dirname "$0")/.."

testler='Preview|MatchAndLabel|Branches'

# deneme <paket> [go test seçeneği]…
deneme() { go test -count=1 "${@:2}" "$1"; }

for p in ./internal/preview/ ./internal/api/ ./internal/cli/ ./internal/github/ ./internal/store/; do
    if ! deneme "$p" -run "$testler"; then
        echo "!! TABAN KIRMIZI: ölçüm yapılmadı"
        exit 1
    fi
done

# mutate <dosya> <aranan> <yerine> <ad>
mutate() (
    hedef="$1"
    paket="./$(dirname "$hedef")/"
    # Döngünün testleri sunucuyla birlikte duruyor.
    if [ "$paket" = ./internal/preview/ ]; then paket=./internal/api/; fi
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

echo "== Dal önizlemeleri (K-202) =="
mutate internal/preview/loop.go 'if p.GetTruncated() || len(p.GetBranches()) == 0 ||' 'if' 'boş ya da eksik dal listesi önizlemeleri siliyor'
mutate internal/preview/loop.go 'id <= 0 || id != a.Previews.RepoID' 'id <= 0' 'yerine geçen başka depo dağıtılıyor'
mutate internal/store/deployments.go 'COALESCE((SELECT p.gate FROM apps p WHERE p.id = a.preview_of), a.gate)' 'a.gate' 'korunan uygulamanın önizlemesi herkese açık'
mutate internal/preview/loop.go '|| Keeps(a, slot, i) {' '|| Keeps(a, slot, i) || true {' 'önizleme eski ayarda kalıyor'
mutate internal/preview/loop.go 'releases[0].CommitSHA == t.SHA' 'false' 'aynı commit her dakika yeniden dağıtılıyor'
mutate internal/preview/plan.go 'b.Name == parent.GitBranch || ' '' 'uygulamanın kendi dalı önizleme oluyor'
mutate internal/preview/plan.go 'for n := 0; used[domain]; n++ {' 'for n := 0; false; n++ {' 'aynı ada inen iki dal aynı adresi alıyor'
mutate internal/preview/plan.go 'maps.Equal(slot.Env, p.Env[i]) && ' '(maps.Equal(slot.Env, p.Env[i]) || true) && ' 'silinen değişken önizlemede kalıyor'
mutate internal/api/previews.go 'context.WithTimeout(ctx, preview.SlotWait)' 'context.WithTimeout(ctx, 100*preview.SlotWait)' 'derlenen önizleme asıl uygulamayı kilitliyor'
mutate internal/api/previews.go 'if err != nil && outcome == autodeploy.BuildFailed {' 'if false {' 'bozuk dal önizleme yoklamasını durduruyor'
mutate internal/api/apps.go 'if reservedPreview.MatchString(spec.GetAppId()) || ' 'if ' 'önizleme yerine uygulama açılıyor'
mutate internal/store/previews.go 's.sealEnv(PreviewID(id, i), set)' 's.sealEnv(id, set)' 'değer asıl uygulama için mühürleniyor'
mutate internal/store/previews.go '|| len(a.Env) != 0 ' '' 'önizlemeye dışarıdan ortam veriliyor'
mutate internal/github/branches.go 'len(p.Errors) > 0 || ' '' 'hatalı GitHub yanıtı dal listesi sayılıyor'
