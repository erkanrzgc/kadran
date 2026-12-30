# Written by scripts/homebrew-formula.sh from the release's SHA256SUMS. Do not edit by hand.
class Kadran < Formula
  desc "Deploy and run applications on your own servers over SSH"
  homepage "https://github.com/erkanrzgc/kadran"
  version "0.31.0"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.31.0/kadran-v0.31.0-darwin-arm64"
      sha256 "8ccb7772171858834b4d62c2650b402880cc3a641c18e19b4a1a5f1e83aaf4cb"
    end
    on_intel do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.31.0/kadran-v0.31.0-darwin-amd64"
      sha256 "7391643a48835ff9ed74de235f2099d0993e44b0b93a8e2dc14b1029a1ca35eb"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.31.0/kadran-v0.31.0-linux-arm64"
      sha256 "55846beb6e8b893964d04644da89f435d2b1c30088bdc4b9b496e9421f1f046a"
    end
    on_intel do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.31.0/kadran-v0.31.0-linux-amd64"
      sha256 "b8a1b72ff8957b0066bdcff2069515c6d0c2204efa235cb4a7e61d7a8811b42b"
    end
  end

  def install
    bin.install Dir["kadran-v*"].first => "kadran"
  end

  test do
    assert_match "v#{version}", shell_output("#{bin}/kadran version")
  end
end
