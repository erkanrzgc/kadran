# Written by scripts/homebrew-formula.sh from the release's SHA256SUMS. Do not edit by hand.
class Kadran < Formula
  desc "Deploy and run applications on your own servers over SSH"
  homepage "https://github.com/erkanrzgc/kadran"
  version "0.27.0"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.27.0/kadran-v0.27.0-darwin-arm64"
      sha256 "b8f1fac1259dbfd03340c6805f15016a1734de7605074c2a64db6e2f6b93c819"
    end
    on_intel do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.27.0/kadran-v0.27.0-darwin-amd64"
      sha256 "d82db5708756b447b2ed9e3f9c200f48c395961a7721cb9fa197d8f624a8276e"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.27.0/kadran-v0.27.0-linux-arm64"
      sha256 "6c046604db904d59145041ba96652cdc62e48f53c3762c6ed8ffec03b276d5ea"
    end
    on_intel do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.27.0/kadran-v0.27.0-linux-amd64"
      sha256 "e450f66f47cae799ce9d1243b5f99c066bbcf20700f42eef0a090e9e67ba4805"
    end
  end

  def install
    bin.install Dir["kadran-v*"].first => "kadran"
  end

  test do
    assert_match "v#{version}", shell_output("#{bin}/kadran version")
  end
end
