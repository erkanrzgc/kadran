# Written by scripts/homebrew-formula.sh from the release's SHA256SUMS. Do not edit by hand.
class Kadran < Formula
  desc "Deploy and run applications on your own servers over SSH"
  homepage "https://github.com/erkanrzgc/kadran"
  version "0.32.1"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.32.1/kadran-v0.32.1-darwin-arm64"
      sha256 "7d94260be3d155dcdc76a56f9276b6dd614b338265e30121efd4ce6fa0bf0aae"
    end
    on_intel do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.32.1/kadran-v0.32.1-darwin-amd64"
      sha256 "fc0b2722c3742ec01b6f753bfb9a3da24622504623da8f7fa97859efbcacfc61"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.32.1/kadran-v0.32.1-linux-arm64"
      sha256 "64ef858655fe9dee268c0cad47aaba083dbc9bfb8511566dd47e358645b1556c"
    end
    on_intel do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.32.1/kadran-v0.32.1-linux-amd64"
      sha256 "d350ebc0826ccd5bd9c027b43d5fea926c5ded9d5f934356a01c0cb8ded0965d"
    end
  end

  def install
    bin.install Dir["kadran-v*"].first => "kadran"
  end

  test do
    assert_match "v#{version}", shell_output("#{bin}/kadran version")
  end
end
