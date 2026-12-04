# Contributing

## Development

```sh
scripts/dev.sh                                              # run Mayoi Dev with live reload, with its own settings
scripts/test.sh                                             # the tests, cmd/mayoi's over every core, as CI runs them
scripts/test.sh -full                                       # and the tests that start a shell
RUN=TestMerge scripts/test.sh                               # only cmd/mayoi's tests whose names match
sh scripts/lint.sh                                          # gofmt, go vet, staticcheck, CHANGELOG.md, source tests
sh scripts/lint.sh --install-hook                           # run it on each commit and push, and check messages
go test ./...                                               # headless UI tests, one after another
go test -short ./...                                        # skip the tests that start a shell
go test -short -run XXX -bench Frame ./cmd/mayoi            # benchmark an editor frame
scripts/screenshots/shoot.sh                                # redraw the README screenshots
go run ./tools/icongen                                      # redraw resources/icon.png
```

`scripts/screenshots/shoot.sh` takes every feature, in dark and light, into `build/screenshots/raw`, frames them on
gradients in `build/screenshots/framed`, and puts the README's, 1600 pixels wide, in `docs/screenshots`. It needs
macOS, Python with Pillow and `pngquant`. To take one feature's shots, run
`FSHOTS=<dir> go test -run TestFeatColumns ./cmd/mayoi`.

## Pull requests

Describe a pull request with the headings of [the template](.github/pull_request_template.md). The PR description
check asks for words under ELI5, What Changed, Why, Testing and AI Disclosure, and leaves the other sections to you.
It fails without blocking the merge, says in its summary what to add, and runs again when you edit the description.
Drafts are not checked until they are ready for review. To run its tests:
`node --test .github/pr-description/check.test.mjs`.

## Releasing

Write the release notes under `## Unreleased` in `CHANGELOG.md`, as [AGENTS.md](AGENTS.md) describes, and commit them, then:

```sh
scripts/bump.sh patch    # or minor, major, or a version such as 0.2.0
```

It sets the version in `mygo.json`, renames `## Unreleased` to `## <version>` in `CHANGELOG.md`, commits and tags `v<version>`, and after asking pushes `main` and the tag. The
[Release workflow](.github/workflows/release.yml) then builds macOS (arm64 and Intel, signed and notarized), Windows and
Linux, uploads them with their signed updates, and publishes the release. Installed apps check for it every hour and
show it in the status bar, or from **Mayoi → Check for Updates…**; the update window shows the changelog section.

The workflow needs these repository secrets:

| Secret | What |
|---|---|
| `MYGO_UPDATER_PRIVATE_KEY` | `mygo-update.key` from `go tool mygo keygen`, whose public key is in `mygo.json` |
| `MACOS_CERTIFICATE` | the Developer ID Application certificate and its key, as a base64 `.p12` |
| `MACOS_CERTIFICATE_PASSWORD` | the password of the `.p12` |
| `APPLE_ID`, `APPLE_TEAM_ID` | the Apple ID of the developer account, and its team ID |
| `APPLE_APP_PASSWORD` | an app-specific password of the Apple ID, from account.apple.com |

Local builds stay signed ad hoc; only the workflow signs with the Developer ID. Windows builds are not signed.

The repository also serves as the Homebrew tap. After publishing a release, the workflow downloads both signed
disk images, updates `Casks/mayoi.rb` with their version and SHA-256 checksums, and commits it to `main`.
The repository must allow GitHub Actions to push to `main`. To retry an update locally, run
`sh scripts/update-homebrew.sh <version>` and commit the changed cask.

Pull `main` after a release before running `scripts/bump.sh` again; the workflow commits the updated cask.
Using the source repository as the tap avoids a second repository and publishing credential, but tapping
clones the source tree and its history, and `brew update` fetches later source commits too.
