cask "mayoi" do
  arch arm: "arm64", intel: "amd64"

  version "0.23.7"
  sha256 arm:   "dddda492e756f75d1ad62114b1eb573f82c7b1ff3f39124a9b2822c9486037a4",
         intel: "76fd91a3d6a377407d63ebd49084133e297028df2d498aec2d04fe51d695d57b"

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
