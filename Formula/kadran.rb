# Written by scripts/homebrew-formula.sh from the release's SHA256SUMS. Do not edit by hand.
class Kadran < Formula
  desc "Deploy and run applications on your own servers over SSH"
  homepage "https://github.com/erkanrzgc/kadran"
  version "0.30.0"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.30.0/kadran-v0.30.0-darwin-arm64"
      sha256 "b91dc178b4e60c7cda1ab5c6a2cd8f75b64eea304cb437ebe1e16b54048642b2"
    end
    on_intel do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.30.0/kadran-v0.30.0-darwin-amd64"
      sha256 "462eb9b6d7fe47995708b3bfe25b207cc06c756c12cd0e01e3e2bc6dbf27bf0e"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.30.0/kadran-v0.30.0-linux-arm64"
      sha256 "4d286fdadd52fb6319d524b342521092f12e440caeea922ba1f82a278208f6c5"
    end
    on_intel do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.30.0/kadran-v0.30.0-linux-amd64"
      sha256 "69d831167696ea5bb86b85503d13a5672eebebb2548f0276bcb99020af696e6b"
    end
  end

  def install
    bin.install Dir["kadran-v*"].first => "kadran"
  end

  test do
    assert_match "v#{version}", shell_output("#{bin}/kadran version")
  end
end
