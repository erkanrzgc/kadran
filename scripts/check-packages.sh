#!/usr/bin/env bash
# Paketleri üreten betikler (K-187), sahte bir yayına karşı gerçekten koşar. Ağa dokunmaz.
# Bozulmanın en pahalı yeri: özeti tutmayan bir ikiliyi imaja ya da formüle koymak.
set -uo pipefail
cd "$(dirname "$0")/.."

fail=0
dene() {
    local ad="$1" rc
    shift
    ( set -e; "$@" ) >/dev/null 2>&1
    rc=$?
    if [ "$rc" -eq 0 ]; then echo "  ✓ $ad"; else echo "  ✗ $ad"; fail=1; fi
}

T="$(mktemp -d)"
trap 'rm -rf "$T"' EXIT
V=v9.8.7

mkdir "$T/yayin"
for f in kadran-$V-{linux,darwin}-{amd64,arm64} kadran-$V-windows-amd64.exe Kadran-Setup.exe LICENSE THIRD_PARTY_LICENSES.txt; do
    printf 'icerik %s' "$f" > "$T/yayin/$f"
done
( cd "$T/yayin" && sha256sum -b -- * > "$T/toplam" ) && mv "$T/toplam" "$T/yayin/SHA256SUMS"
ozet() { sha256sum "$T/yayin/$1" | cut -d' ' -f1; }
# degistir <hedef dizin> <sed ifadesi>: SHA256SUMS'ı bozulmuş bir yayın.
degistir() { cp -r "$T/yayin" "$1" && sed -i "$2" "$1/SHA256SUMS"; }
degistir "$T/eksik" '/linux-arm64/d'
degistir "$T/cift" "/linux-arm64/{p;s/^..../0000/}"
cp -r "$T/yayin" "$T/bozuk" && printf 'evil' > "$T/bozuk/kadran-$V-linux-arm64"

echo "== İmajın derleme dizini =="
getir() { KADRAN_RELEASE_DIR="$1" bash packaging/cli-image/fetch.sh "$2" "$3"; }
tam() {
    getir "$T/yayin" $V "$T/ctx"
    [ "$(find "$T/ctx" -type f -printf '%f\n' | LC_ALL=C sort | tr '\n' ' ')" = "LICENSE THIRD_PARTY_LICENSES.txt kadran-linux-amd64 kadran-linux-arm64 " ]
    [ "$(cat "$T/ctx/kadran-linux-arm64")" = "icerik kadran-$V-linux-arm64" ]
    [ "$(cat "$T/ctx/kadran-linux-amd64")" = "icerik kadran-$V-linux-amd64" ]
}
dene "iki mimari ve lisanslar yerinde" tam
reddeder() { ! "$@"; }
dene "özeti tutmayan ikili reddedilir" reddeder getir "$T/bozuk" $V "$T/r1"
dene "özeti olmayan ikili reddedilir" reddeder getir "$T/eksik" $V "$T/r2"
dene "iki özetli ikili reddedilir" reddeder getir "$T/cift" $V "$T/r3"
dene "sürüm biçimi: v olmadan" reddeder getir "$T/yayin" 9.8.7 "$T/r4"
dene "sürüm biçimi: kabuk karakteri" reddeder getir "$T/yayin" 'v9.8.7;id' "$T/r5"
mkdir "$T/dolu" && : > "$T/dolu/eski"
dene "dolu dizine yazmaz" reddeder getir "$T/yayin" $V "$T/dolu"

echo "== İmaj =="
D=packaging/cli-image/Dockerfile
dene "taban imaj özetle sabit" grep -qE '^FROM alpine:[0-9.]+@sha256:[0-9a-f]{64}$' $D
son_kullanici() { [ "$(grep '^USER ' $D | tail -1)" = "USER kadran" ]; }
dene "root ile koşmaz" son_kullanici

echo "== Homebrew formülü =="
formul() { bash scripts/homebrew-formula.sh "$1" "$2/SHA256SUMS"; }
dogru_formul() {
    formul $V "$T/yayin" > "$T/kadran.rb"
    grep -qx '  version "9.8.7"' "$T/kadran.rb"
    local os arch blok n
    for os in darwin linux; do for arch in arm64 amd64; do
        # Özet, kendi adresinin hemen altında ve doğru blokta durmalı.
        blok="$(grep -A1 -F "/$V/kadran-$V-$os-$arch\"" "$T/kadran.rb")"
        [ "$(printf '%s\n' "$blok" | tail -1)" = "      sha256 \"$(ozet kadran-$V-$os-$arch)\"" ]
    done; done
    n="$(grep -nE 'on_macos|on_linux|darwin-arm64|darwin-amd64|linux-arm64|linux-amd64' "$T/kadran.rb" | grep -oE 'on_macos|on_linux|(darwin|linux)-(arm|amd)64"' | tr -d '"' | tr '\n' ' ')"
    [ "$n" = "on_macos darwin-arm64 darwin-amd64 on_linux linux-arm64 linux-amd64 " ]
}
dene "dört platform, her adresin kendi özeti" dogru_formul
dene "özeti eksik yayın reddedilir" reddeder formul $V "$T/eksik"
dene "iki özetli yayın reddedilir" reddeder formul $V "$T/cift"
dene "ön sürüm reddedilir" reddeder formul v9.8.7-rc1 "$T/yayin"
depodaki() {
    # Depodaki formül betiğin çıktısı mı: özetler yer tutucuya çevrilip karşılaştırılır.
    local s
    s="v$(sed -n 's/^  version "\(.*\)"$/\1/p' Formula/kadran.rb)"
    [ "$(grep -cE '^      sha256 "[0-9a-f]{64}"$' Formula/kadran.rb)" = 4 ]
    { for f in darwin-arm64 darwin-amd64 linux-arm64 linux-amd64; do printf '%064d *kadran-%s-%s\n' 0 "$s" "$f"; done; } > "$T/sifir"
    diff <(bash scripts/homebrew-formula.sh "$s" "$T/sifir") <(sed -E "s/sha256 \"[0-9a-f]{64}\"/sha256 \"$(printf '%064d' 0)\"/" Formula/kadran.rb)
}
dene "depodaki formül elle değiştirilmemiş" depodaki

echo "== winget =="
winget_yaz() { bash scripts/winget-manifests.sh "$1" "$2/SHA256SUMS" "$3"; }
dogru_winget() {
    winget_yaz $V "$T/yayin" "$T/wg"
    [ "$(find "$T/wg" -type f | wc -l)" = 6 ]
    local d="$T/wg/manifests/e/erkanrzgc" o
    o="$(ozet Kadran-Setup.exe)"
    grep -qx "  InstallerSha256: ${o^^}" "$d/Kadran/9.8.7/erkanrzgc.Kadran.installer.yaml"
    grep -qx "  InstallerUrl: https://github.com/erkanrzgc/kadran/releases/download/$V/Kadran-Setup.exe" "$d/Kadran/9.8.7/erkanrzgc.Kadran.installer.yaml"
    # Kurucunun kendini yazdığı ad: yanlışsa winget yükseltmeyi göremez.
    grep -qF 'Uninstall\KadranDesktop"' desktop/installer/kadran.nsi
    grep -qx "ProductCode: KadranDesktop" "$d/Kadran/9.8.7/erkanrzgc.Kadran.installer.yaml"
    o="$(ozet kadran-$V-windows-amd64.exe)"
    grep -qx "  InstallerSha256: ${o^^}" "$d/KadranCLI/9.8.7/erkanrzgc.KadranCLI.installer.yaml"
}
dene "iki paket, doğru özetler" dogru_winget
dene "dolu dizine yazmaz" reddeder winget_yaz $V "$T/yayin" "$T/dolu"

echo
if [ "$fail" -ne 0 ]; then echo "BAŞARISIZ."; exit 1; fi
echo "Paket betikleri doğru."
