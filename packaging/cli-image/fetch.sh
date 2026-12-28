#!/usr/bin/env bash
# CLI imajının derleme dizinini bir yayından kurar: iki Linux ikilisi ve lisanslar.
# Hepsi yayının SHA256SUMS'ına karşı doğrulanır; eksik ya da bozuk dosyada durur.
#
#   packaging/cli-image/fetch.sh v0.27.0 <boş dizin>
#
# KADRAN_RELEASE_DIR verilirse indirmez, dosyaları oradan alır (testler için).
set -euo pipefail

die() { printf 'fetch: %s\n' "$*" >&2; exit 1; }

V="${1:?kullanım: fetch.sh <sürüm> <boş dizin>}"
OUT="${2:?boş dizin}"
[[ $V =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "sürüm vX.Y.Z olmalı: $V"
if [ -e "$OUT" ] && [ -n "$(ls -A "$OUT")" ]; then die "$OUT boş değil"; fi
mkdir -p "$OUT"

dosyalar=("kadran-$V-linux-amd64" "kadran-$V-linux-arm64" LICENSE THIRD_PARTY_LICENSES.txt)
if [ -n "${KADRAN_RELEASE_DIR:-}" ]; then
    for f in SHA256SUMS "${dosyalar[@]}"; do cp "$KADRAN_RELEASE_DIR/$f" "$OUT/"; done
else
    desenler=()
    for f in SHA256SUMS "${dosyalar[@]}"; do desenler+=(--pattern "$f"); done
    gh release download "$V" --repo erkanrzgc/kadran --dir "$OUT" "${desenler[@]}"
fi

cd "$OUT"
for f in "${dosyalar[@]}"; do
    beklenen="$(awk -v ad="$f" '$2 == ad || $2 == "*" ad { print $1 }' SHA256SUMS)"
    [[ $beklenen =~ ^[0-9a-f]{64}$ ]] || die "SHA256SUMS içinde $f için tek bir özet yok"
    [ "$(sha256sum "$f" | cut -d' ' -f1)" = "$beklenen" ] || die "$f özeti tutmuyor"
done
for arch in amd64 arm64; do mv "kadran-$V-linux-$arch" "kadran-linux-$arch"; done
rm SHA256SUMS
