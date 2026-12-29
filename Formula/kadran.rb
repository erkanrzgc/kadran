# Written by scripts/homebrew-formula.sh from the release's SHA256SUMS. Do not edit by hand.
class Kadran < Formula
  desc "Deploy and run applications on your own servers over SSH"
  homepage "https://github.com/erkanrzgc/kadran"
  version "0.29.0"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.29.0/kadran-v0.29.0-darwin-arm64"
      sha256 "63fa28e36fd72a82c012c7785bc0b0e6f9618f3858f008150e0cd46a2b137271"
    end
    on_intel do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.29.0/kadran-v0.29.0-darwin-amd64"
      sha256 "9202438d8d50419a48310542c7b054b244cc9c1cf6ceaf1f8d7a959d7fefe5ea"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.29.0/kadran-v0.29.0-linux-arm64"
      sha256 "95449875db4f0c25316ae45ce92b455724b65a28b89abce34160cc33910ab8a8"
    end
    on_intel do
      url "https://github.com/erkanrzgc/kadran/releases/download/v0.29.0/kadran-v0.29.0-linux-amd64"
      sha256 "95ea354e66290ed8f11b3d09523202e3ce8f6bf1caf4b59452e2b6d4fd3c711b"
    end
  end

  def install
    bin.install Dir["kadran-v*"].first => "kadran"
  end

  test do
    assert_match "v#{version}", shell_output("#{bin}/kadran version")
  end
end
