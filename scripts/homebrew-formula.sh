#!/usr/bin/env bash
# Homebrew formülünü bir yayının SHA256SUMS dosyasından yazar (K-187):
#
#   scripts/homebrew-formula.sh v0.27.0 SHA256SUMS > Formula/kadran.rb
#
# Yayından SONRA koşar: özetler yayınlanan dosyalarındır.
set -euo pipefail

die() { printf 'homebrew-formula: %s\n' "$*" >&2; exit 1; }

V="${1:?kullanım: homebrew-formula.sh <sürüm> <SHA256SUMS>}"
SUMS="${2:?SHA256SUMS dosyası}"
[[ $V =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "sürüm vX.Y.Z olmalı: $V"

# kaynak <os> <arch>: url ve sha256 satırları. Özet TAM bir kez geçmeli.
kaynak() {
    local ad="kadran-$V-$1-$2" ozet
    ozet="$(awk -v ad="$ad" '$2 == ad || $2 == "*" ad { print $1 }' "$SUMS")"
    [[ $ozet =~ ^[0-9a-f]{64}$ ]] || die "SHA256SUMS içinde $ad için tek bir özet yok"
    printf '      url "https://github.com/erkanrzgc/kadran/releases/download/%s/%s"\n' "$V" "$ad"
    printf '      sha256 "%s"' "$ozet"
}

mac_arm="$(kaynak darwin arm64)"
mac_intel="$(kaynak darwin amd64)"
linux_arm="$(kaynak linux arm64)"
linux_intel="$(kaynak linux amd64)"

cat <<RUBY
# Written by scripts/homebrew-formula.sh from the release's SHA256SUMS. Do not edit by hand.
class Kadran < Formula
  desc "Deploy and run applications on your own servers over SSH"
  homepage "https://github.com/erkanrzgc/kadran"
  version "${V#v}"
  license "Apache-2.0"

  on_macos do
    on_arm do
$mac_arm
    end
    on_intel do
$mac_intel
    end
  end

  on_linux do
    on_arm do
$linux_arm
    end
    on_intel do
$linux_intel
    end
  end

  def install
    bin.install Dir["kadran-v*"].first => "kadran"
  end

  test do
    assert_match "v#{version}", shell_output("#{bin}/kadran version")
  end
end
RUBY
