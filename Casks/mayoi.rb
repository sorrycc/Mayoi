cask "mayoi" do
  arch arm: "arm64", intel: "amd64"

  version "0.23.10"
  sha256 arm:   "2761d4e8f87e4fbfe0a5a459e037f7f3a5cf915971f5b587e07aa49171ee69d2",
         intel: "7f0b2dd65a6285666c2c29c01fb573d7624d4ad23afe422952ae053a15ab7bb7"

  url "https://github.com/sorrycc/Mayoi/releases/download/v#{version}/mayoi-#{version}-#{arch}.dmg"
  name "Mayoi"
  desc "Small, fast code editor"
  homepage "https://github.com/sorrycc/Mayoi"

  auto_updates true
  depends_on macos: :ventura

  app "Mayoi.app"
  command_wrapper "mayoi", content: <<~SH
    #!/bin/sh
    # Managed by Homebrew; use brew uninstall --cask mayoi to remove it.
    app=#{(appdir/"Mayoi.app/Contents/MacOS/Mayoi").to_s.shellescape}
    [ -x "$app" ] || { echo "mayoi: Mayoi.app is not found" >&2; exit 1; }
    MAYOI_CLI=1 exec "$app" "$@"
  SH
end
