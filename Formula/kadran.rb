# Written by scripts/homebrew-formula.sh from the release's SHA256SUMS. Do not edit by hand.
class Kadran < Formula
  desc "Deploy and run applications on your own servers over SSH"
  homepage "https://github.com/erkanrzgc/kadran"
  version "0.32.0"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.32.0/kadran-v0.32.0-darwin-arm64"
      sha256 "747dce21e052c1bbb18fe235473c83647855b413370a11c0a7fa3e628d1c0122"
    end
    on_intel do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.32.0/kadran-v0.32.0-darwin-amd64"
      sha256 "db61f1d90150734246f96d539890a4c261e1c02442e5b031709e8261da3f8dd1"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.32.0/kadran-v0.32.0-linux-arm64"
      sha256 "2b6fedbd23e8749b7041000dd48e2526795815a9633e18700db9e468aed27f07"
    end
    on_intel do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.32.0/kadran-v0.32.0-linux-amd64"
      sha256 "90294d74b4efabfb7a0ecd79d690e3fbb56d3855fad300199c90f6cec0a70cda"
    end
  end

  def install
    bin.install Dir["kadran-v*"].first => "kadran"
  end

  test do
    assert_match "v#{version}", shell_output("#{bin}/kadran version")
  end
end
