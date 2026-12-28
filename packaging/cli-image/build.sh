#!/usr/bin/env bash
# CLI imajını derler (fetch.sh'ın kurduğu dizinden).
#
#   packaging/cli-image/build.sh v0.27.0 <dizin> test   # yerelde derler ve çalıştırır
#   packaging/cli-image/build.sh v0.27.0 <dizin> push   # iki mimariyi ghcr.io'ya yollar
set -euo pipefail

die() { printf 'build: %s\n' "$*" >&2; exit 1; }

V="${1:?kullanım: build.sh <sürüm> <dizin> test|push}"
DIZIN="${2:?derleme dizini}"
KIP="${3:?test ya da push}"
IMAGE="${IMAGE:-ghcr.io/erkanrzgc/kadran}"
DOCKERFILE="$(dirname "${BASH_SOURCE[0]}")/Dockerfile"
[[ $V =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "sürüm vX.Y.Z olmalı: $V"

# İlk etiket paketi depoya bağlar; sürüm ve açıklama paket sayfasında görünür.
derle() {
    docker buildx build --file "$DOCKERFILE" \
        --label org.opencontainers.image.source=https://github.com/erkanrzgc/kadran \
        --label org.opencontainers.image.version="${V#v}" \
        --label org.opencontainers.image.licenses=Apache-2.0 \
        --label org.opencontainers.image.description="Kadran CLI: deploy and run applications on your own servers over SSH" \
        "$@" "$DIZIN"
}

case "$KIP" in
test)
    for arch in amd64 arm64; do
        ad="kadran-cli-dene:$arch"
        derle --platform "linux/$arch" --load --tag "$ad"
        calistir() { docker run --rm --platform "linux/$arch" --network none --cap-drop ALL --read-only "$@"; }
        surum="$(calistir "$ad" version)"
        [[ $surum == "kadran $V "* ]] || die "$arch: beklenmeyen sürüm: $surum"
        [ "$(calistir --entrypoint id "$ad" -u)" = 1000 ] || die "$arch: 1000 dışında bir kullanıcıyla koşuyor"
        calistir --entrypoint ssh "$ad" -V
        printf '%s: %s\n' "$arch" "${surum%%$'\n'*}"
    done
    ;;
push)
    # `latest` yalnız en yeni sürümde: eski bir etiket elle koşulunca geri gitmesin.
    etiketler=(--tag "$IMAGE:${V#v}")
    # Ayrı atama: koşulun içinde gh'nin hatası yutulur, `latest` sessizce geride kalırdı.
    en_yeni="$(gh release view --repo erkanrzgc/kadran --json tagName --jq .tagName)"
    [ -n "$en_yeni" ] || die "en yeni sürüm okunamadı"
    if [ "$V" = "$en_yeni" ]; then
        etiketler+=(--tag "$IMAGE:latest")
    fi
    derle --platform linux/amd64,linux/arm64 "${etiketler[@]}" --push
    ;;
*) die "test ya da push olabilir: $KIP" ;;
esac
