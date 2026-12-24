#!/usr/bin/env bash
# Yerel geliştirme için linux/amd64 binary'leri derler.
#
# CI'ın derleme adımıyla AYNI bayrakları kullanır (.github/workflows/ci.yml);
# tek fark sürüm bilgisinin etikete değil çalışma ağacına bakması. Aynı
# tutulmasının sebebi K-046'nın sınıfı: "yerelde derledim" ile "CI'ın
# ürettiği binary" farklı şeylerse, sunucuda ölçülen şey gönderilecek şey
# değildir.
set -euo pipefail

cd "$(dirname "$0")/.."

out="${1:-bin/linux}"
mkdir -p "$out"

version="$(git describe --tags --always --dirty 2>/dev/null || echo dev)"
commit="$(git rev-parse HEAD | cut -c1-12)"

ldflags="-s -w"
# Modül yolu go.mod'dan: yanlış bir -X yolu HATASIZ yok sayılır (K-130).
mod="$(go list -m)"
ldflags="$ldflags -X $mod/internal/version.Version=$version"
ldflags="$ldflags -X $mod/internal/version.Commit=$commit"

for binary in kadrand kadran-exec kadran-connect kadran-proxy kadran-vault kadran-git kadran; do
    # Tam commit yalnız kadrand'da: veritabanı imajı ondan derleniyor (K-171).
    extra=""
    [[ $binary != kadrand ]] || extra=" -X main.sourceCommit=$(git rev-parse HEAD)"
    GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$ldflags$extra" \
        -o "$out/$binary" "./cmd/$binary"
done

echo "sürüm=$version commit=$commit"
ls -la "$out"
