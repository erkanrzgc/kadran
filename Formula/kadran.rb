# Written by scripts/homebrew-formula.sh from the release's SHA256SUMS. Do not edit by hand.
class Kadran < Formula
  desc "Deploy and run applications on your own servers over SSH"
  homepage "https://github.com/erkanrzgc/kadran"
  version "0.28.0"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.28.0/kadran-v0.28.0-darwin-arm64"
      sha256 "336936b313405a5749ae10da1023d4e565533a078557fbc880b33b81b90af21d"
    end
    on_intel do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.28.0/kadran-v0.28.0-darwin-amd64"
      sha256 "616782873f9017c980cce624ff65d2a2b7ce35610636851efd3280afb8f07cb5"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.28.0/kadran-v0.28.0-linux-arm64"
      sha256 "e16dca72500fe4f5c6046ab3d58bfe1183424001ef5e70c10c5774f9f0d4b2bb"
    end
    on_intel do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.28.0/kadran-v0.28.0-linux-amd64"
      sha256 "7ac81b2c221efe555c46fa5b72cebc0f8799236c4364d9bc4c1d4873328ddc71"
    end
  end

  def install
    bin.install Dir["kadran-v*"].first => "kadran"
  end

  test do
    assert_match "v#{version}", shell_output("#{bin}/kadran version")
  end
end
