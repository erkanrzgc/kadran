#!/usr/bin/env bash
# Dağıtım komutları ve uygulama dosyaları (K-201, K-203).
# kapsam: internal/apprun internal/api internal/cli
set -euo pipefail
cd "$(dirname "$0")/.."

testler='Command|OutputIsLive|ListFiles|ListEmpty|ReadFile|CheckPath|PreDeploy|PostDeploy|AppFiles|Download|AfterTheReleaseIsLive|NeverShowsSecrets'

# deneme <paket> [go test seçeneği]…
deneme() { go test -count=1 "${@:2}" "$1"; }

for p in ./internal/apprun/ ./internal/api/ ./internal/cli/; do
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

echo "== Dağıtım komutları ve uygulama dosyaları (K-201, K-203) =="
mutate internal/apprun/output.go 'if len(s.held) < len(prefix) {' 'if false {' 'sonuç satırı parça parça gelince kaçıyor'
mutate internal/apprun/output.go 'if s.found == nil {' 'if true {' 'komuttan sonra gelen satır sonucu değiştiriyor'
mutate internal/apprun/runner.go 'return result{}, errNoProof' 'return result{}, nil' 'kanıtsız biten komut başarılı sayılıyor'
mutate internal/apprun/runner.go 'defer r.clean(ctx, app.ID, j.name)' '_ = r.clean' 'iş konteyneri kalıyor'
mutate internal/apprun/runner.go 'context.WithTimeout(context.WithoutCancel(ctx), cleanTimeout)' 'context.WithTimeout(ctx, cleanTimeout)' 'süresi dolan iş kaldırılmıyor'
mutate internal/apprun/runner.go 'if _, ours := env[k]; !ours {' 'if true {' 'uygulamanın değişkeni komutu değiştiriyor'
mutate internal/apprun/command.go 'if res.code != 0 {' 'if false {' 'düşen komut başarılı sayılıyor'
mutate internal/apprun/files.go 'MountPath: v.MountPath, ReadOnly: true}' 'MountPath: v.MountPath}' 'dosyalara bakan iş diske yazabiliyor'
mutate internal/apprun/files.go 'strings.Split(path, "/"), "..")' 'strings.Split(path, "/"), "...")' 'yol yukarı çıkıyor'
mutate internal/apprun/files.go 'if len(names) != len(lines) {' 'if false {' 'değişen klasörde adlar kayıyor'
mutate internal/apprun/files.go 'hex.EncodeToString(got[:]) != sum' 'false && hex.EncodeToString(got[:]) != sum' 'eksik dosya sunucudan geçiyor'
mutate internal/apprun/runner.go 'ok && last == j.from' 'ok && last != nil' 'eski sürümün imajına bakılıyor'
mutate internal/apprun/runner.go 'if err != nil && reused {' 'if false && reused {' 'budanan iş imajı bir daha derlenmiyor'
mutate internal/api/deploycommand.go 'case fromStore(spec):' 'case false:' 'mağaza uygulamasına komut ekleniyor'
mutate internal/api/deploycommand.go 's.noteRelease(ctx, rel, err.Error())' '_ = s.noteRelease' 'komutun hatası sürüm satırında yok'
mutate internal/api/deploy.go 'postErr := s.deployCommand(ctx, app, rel, postDeploy, output)' 'postErr := s.deployCommand(ctx, app, rel, postDeploy, output); postErr = nil' 'düşen dağıtım sonrası komut susuluyor'
mutate internal/api/appfiles.go 'params := map[string]string{"path": path}' 'params := map[string]string{}' 'okunan dosya kayda geçmiyor'
mutate internal/cli/appfiles.go 'hex.EncodeToString(got[:]) != want' 'false && hex.EncodeToString(got[:]) != want' 'bozuk dosya diske yazılıyor'
mutate internal/cli/appfiles.go 'os.O_WRONLY|os.O_CREATE|os.O_EXCL' 'os.O_WRONLY|os.O_CREATE|os.O_TRUNC' 'yerel dosya eziliyor'
mutate internal/cli/appfiles.go 'return strconv.QuoteToGraphic(name)' 'return name' 'dosya adı terminale ham gidiyor'
mutate internal/cli/mcp.go '*command = "set"' '_ = command' 'komuttaki sır yardımcıya gidiyor'
