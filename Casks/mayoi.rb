cask "mayoi" do
  arch arm: "arm64", intel: "amd64"

  version "0.23.12"
  sha256 arm:   "15582cb3ef9f7f5e12d3e432d1fba301ae9c9bacdca5510972ca9aa41c70ff94",
         intel: "54168ea8f779cddd6c6403b0c6107963fb6843891aa0fac86ce5b0dec49ac409"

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
