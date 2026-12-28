#!/usr/bin/env bash
# Bir yayının winget tanımlarını yazar (K-187): masaüstü ve CLI ayrı paket.
#
#   scripts/winget-manifests.sh v0.27.0 SHA256SUMS <boş dizin>
#
# Çıktı, microsoft/winget-pkgs deposunun düzeninde. Göndermek ayrı ve elle: PR
# kullanıcının hesabından açılır ve Microsoft'un katkı sözleşmesini o imzalar.
set -euo pipefail

die() { printf 'winget-manifests: %s\n' "$*" >&2; exit 1; }

V="${1:?kullanım: winget-manifests.sh <sürüm> <SHA256SUMS> <boş dizin>}"
SUMS="${2:?SHA256SUMS dosyası}"
OUT="${3:?boş çıktı dizini}"
[[ $V =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "sürüm vX.Y.Z olmalı: $V"
if [ -e "$OUT" ] && [ -n "$(ls -A "$OUT")" ]; then die "$OUT boş değil"; fi

SEMA=1.10.0
SURUM="${V#v}"
ADRES="https://github.com/erkanrzgc/kadran/releases/download/$V"

ozet() {
    local o
    o="$(awk -v ad="$1" '$2 == ad || $2 == "*" ad { print $1 }' "$SUMS")"
    [[ $o =~ ^[0-9a-f]{64}$ ]] || die "SHA256SUMS içinde $1 için tek bir özet yok"
    printf '%s' "${o^^}"
}

# paket <kimlik> <ad> <kısa açıklama> <kurucu alanları>
paket() {
    local id="$1" ad="$2" aciklama="$3" kurucu="$4" dizin
    dizin="$OUT/manifests/e/${id/.//}/$SURUM"
    mkdir -p "$dizin"
    cat > "$dizin/$id.yaml" <<YAML
# yaml-language-server: \$schema=https://aka.ms/winget-manifest.version.$SEMA.schema.json
PackageIdentifier: $id
PackageVersion: $SURUM
DefaultLocale: en-US
ManifestType: version
ManifestVersion: $SEMA
YAML
    cat > "$dizin/$id.installer.yaml" <<YAML
# yaml-language-server: \$schema=https://aka.ms/winget-manifest.installer.$SEMA.schema.json
PackageIdentifier: $id
PackageVersion: $SURUM
$kurucu
ManifestType: installer
ManifestVersion: $SEMA
YAML
    cat > "$dizin/$id.locale.en-US.yaml" <<YAML
# yaml-language-server: \$schema=https://aka.ms/winget-manifest.defaultLocale.$SEMA.schema.json
PackageIdentifier: $id
PackageVersion: $SURUM
PackageLocale: en-US
Publisher: Kadran
PublisherUrl: https://github.com/erkanrzgc
PublisherSupportUrl: https://github.com/erkanrzgc/kadran/issues
PackageName: $ad
PackageUrl: https://github.com/erkanrzgc/kadran
License: Apache-2.0
LicenseUrl: https://github.com/erkanrzgc/kadran/blob/main/LICENSE
ShortDescription: $aciklama
Tags:
- deploy
- docker
- paas
- self-hosted
- ssh
ReleaseNotesUrl: https://github.com/erkanrzgc/kadran/releases/tag/$V
ManifestType: defaultLocale
ManifestVersion: $SEMA
YAML
}

masaustu="$(ozet Kadran-Setup.exe)"
cli="$(ozet "kadran-$V-windows-amd64.exe")"

# Kayıt adı ve kapsam desktop/installer/kadran.nsi'den: yönetici istemez, HKCU'ya yazar.
paket erkanrzgc.Kadran Kadran "Desktop app to deploy and run applications on your own servers over SSH" \
"MinimumOSVersion: 10.0.0.0
InstallerType: nullsoft
Scope: user
UpgradeBehavior: install
ProductCode: KadranDesktop
Installers:
- Architecture: x64
  InstallerUrl: $ADRES/Kadran-Setup.exe
  InstallerSha256: $masaustu"

paket erkanrzgc.KadranCLI "Kadran CLI" "Command line client to deploy and run applications on your own servers over SSH" \
"InstallerType: portable
Commands:
- kadran
Installers:
- Architecture: x64
  InstallerUrl: $ADRES/kadran-$V-windows-amd64.exe
  InstallerSha256: $cli"
