#!/bin/sh
# Runs the checks of CI's Lint job (gofmt, staticcheck, CHANGELOG.md's
# Unreleased section and the Homebrew update test), go vet and the tests
# that read cmd/mayoi's source and catalogs, which CI runs with the others,
# and stops at the first that fails.
# Usage: sh scripts/lint.sh [--install-hook]
#   --install-hook   install scripts/hooks, which run this before each commit
#                    and push and check each commit's message, in the hooks
#                    of every worktree
set -eu

root="$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)"
cd "$root"

if [ "${1:-}" = --install-hook ]; then
    hooks="$(git rev-parse --path-format=absolute --git-path hooks)"
    mkdir -p "$hooks"
    for name in pre-commit commit-msg pre-push; do
        hook="$hooks/$name"
        # The hook is ours if it links to scripts/hooks or names our scripts.
        if [ -e "$hook" ] || [ -L "$hook" ]; then
            if ! grep -qE 'scripts/(lint|commit-msg)\.sh' "$hook" 2>/dev/null; then
                echo "lint: $hook exists and is not ours; left as it is" >&2
                continue
            fi
        fi
        ln -sf "$root/scripts/hooks/$name" "$hook"
        echo "lint: installed $hook"
    done
    exit 0
fi
if [ $# -ne 0 ]; then
    sed -n '2,9s/^# \{0,1\}//p' "$0" >&2
    exit 1
fi

out="$(mktemp)"
trap 'rm -f "$out"' EXIT HUP INT TERM

# check <name> <command>...: runs the command, and on failure prints its
# output and stops.
check() {
    name="$1"
    shift
    if ! "$@" > "$out" 2>&1; then
        echo "lint: $name failed:" >&2
        cat "$out" >&2
        exit 1
    fi
}

files="$(gofmt -l .)"
if [ -n "$files" ]; then
    echo "lint: not formatted with gofmt (run gofmt -w on them):" >&2
    echo "$files" >&2
    exit 1
fi
check 'go vet' go vet ./...
check staticcheck go tool staticcheck ./...
check CHANGELOG.md sh scripts/changelog-lint.sh
check 'the tests that read the source' go test -run '^(TestMotionUsesTokens|TestCopyRules)$' ./cmd/mayoi
check 'the Homebrew update test' sh scripts/test-homebrew.sh
echo "lint ok"
