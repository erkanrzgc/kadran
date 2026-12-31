#!/usr/bin/env bash
# K-200: hazır imaj kendi sürüm kimliğini almalı, root ve yanlış işlemci sunucuya
# varmadan durmalı, kayıt defterinden gelen içerik özetiyle doğrulanmalı.
# Her mutant kendi alt kabuğunda geri alınır.
set -euo pipefail
cd "$(dirname "$0")/.."

testler='Image|Digest|Source|Dockerfile|Staged|Registry|Inspect|Fits|Supports|Unkept|Token|Parse|User'
paketler=(./internal/imageref/ ./internal/registry/ ./internal/api/ ./internal/sidecar/ ./internal/cli/ ./cmd/kadran-git/)
if ! go test -count=1 -run "$testler" "${paketler[@]}"; then
    echo "!! TABAN KIRMIZI: ölçüm yapılmadı"
    exit 1
fi

# mutate <dosya> <aranan> <yerine> <ad>
mutate() (
    hedef="$1"
    paket="./$(dirname "$hedef")/"
    if [[ "$hedef" == internal/imageapp/* ]]; then paket=./internal/sidecar/; fi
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
    if ! go test -count=1 -run '^$' "$paket"; then
        echo "!! MUTANT DERLENMİYOR: $4"
        exit 1
    fi
    if sonuc=$(go test -count=1 -run "$testler" "$paket" 2>&1); then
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

ref=internal/imageref/imageref.go
kayit=internal/registry/registry.go
uygun=internal/registry/fit.go
api=internal/api/image.go
ortak=internal/imageapp/imageapp.go
git=cmd/kadran-git/images.go
mutate "$ref" '"FROM " + s.Name + "@" + s.Digest' '"FROM " + s.Name + "@" + s.Digest[:7]' 'özet Dockerfile a eksik yazılıyor'
mutate "$ref" 'out += "USER " + s.User' 'out += "# " + s.User' 'istenen kullanıcı düşüyor'
mutate "$ref" '^[1-9][0-9]{0,9}(' '^[0-9]{1,10}(' 'root numarası kabul ediliyor'
mutate "$ref" 'if ref.Name() != s.Name {' 'if false {' 'eksik ad kabul ediliyor'
mutate "$kayit" '!= digest {' '== "" {' 'içerik özetiyle doğrulanmıyor'
mutate "$kayit" 'realm.Scheme != "https"' 'realm.Scheme == ""' 'jeton http adresinden alınıyor'
mutate "$kayit" 'p.Platform.OS != "linux" ||' '' 'derleme kanıtı işlemci sayılıyor'
mutate "$kayit" 'p.Platform.Arch == dockerArch(arch)' 'p.Platform.Arch == "amd64"' 'başka işlemcinin ayarı okunuyor'
mutate "$uygun" 'name == "root" || ' '' 'root adı geçiyor'
mutate "$uygun" 'number == 0' 'number == 1' 'sıfır numara geçiyor'
mutate "$uygun" 'err != nil && hasVolumes' 'false' 'diskin sahibi bilinmeden kuruluyor'
mutate "$uygun" 'strings.TrimSuffix(m, "/")+"/"' 'strings.TrimSuffix(m, "/")' 'komşu dizin saklanıyor sanılıyor'
mutate "$api" 'ref.Digest = digest' '' 'sürüm hangi imaj olduğunu söylemiyor'
mutate "$api" 'err != nil || sha != want' 'err != nil || want == ""' 'yanlış kimlikle sürüm açılıyor'
mutate "$api" 'if spec.GetGitOwner() == imageref.Owner {' 'if false {' 'ayrılmış sahip depo olarak açılıyor'
mutate "$api" 'if spec.GetGitBranch() != imageBranch {' 'if false {' 'imaj uygulamasına dal yazılıyor'
mutate "$api" 'if len(spec.GetParts().GetItems()) > 0 {' 'if false {' 'imaj uygulamasına yan servis ekleniyor'
mutate internal/api/deploy.go 'src.image == "" && app.Image != ""' 'false' 'imaj uygulaması commit ile dağıtılıyor'
mutate internal/api/autodeploy.go ' || app.Image != ""' '' 'imaj uygulamasında otomatik dağıtım açılıyor'
mutate "$ortak" '!img.Supports(arch)' 'false' 'yanlış işlemciye kuruluyor'
mutate "$ortak" 'req.ImageUser != nil && req.GetImageUser() != spec.GetImageUser()' 'false' 'eski sunucunun attığı kullanıcı fark edilmiyor'
mutate "$ortak" 'current.GetApp().GetSpec().GetImage() == ""' 'current == nil' 'imajsız uygulamada öbür ayarlar uygulanıyor'
mutate "$git" 'len(s.order) > maxStagedImages' 'false' 'bellekteki kaynak sınırsız büyüyor'
mutate "$git" 'slices.DeleteFunc(s.order, func(o string) bool { return o == id })' 'slices.Clone(s.order)' 'yeniden hazırlanan kaynak erken siliniyor'
mutate cmd/kadran-git/handlers.go 'if req.GetOwner() == imageref.Owner && hostName' 'if req.GetOwner() == "" && hostName' 'imaj kaynağı GitHub da aranıyor'
mutate internal/cli/image.go 'if d := *o.digest; d != ""' 'if d := *o.digest; d == "-"' 'verilen özet yok sayılıyor'
mutate internal/sidecar/image.go 'if ref != "" {' 'if false {' 'masaüstü imajda dal kabul ediyor'
