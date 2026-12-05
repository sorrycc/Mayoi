#!/bin/sh
# Checks the ## Unreleased section of CHANGELOG.md: it comes before every
# version, and each of its lines is a bullet of one sentence, of 120
# characters or fewer, that ends with a period, writes a menu path in bold
# or code, and names no file of the source or test.
# Usage: sh scripts/changelog-lint.sh [file]
# Run by scripts/lint.sh.
set -eu

root="$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)"
file="${1:-$root/CHANGELOG.md}"

awk '
function fail(why) {
    printf "%s:%d: %s\n  %s\n", FILENAME, NR, why, $0
    bad = 1
}
/^## / {
    if ($0 == "## Unreleased") {
        if (seen) fail("## Unreleased comes after a version; move it above the latest")
        in_unreleased = 1
    } else {
        in_unreleased = 0
    }
    seen = 1
    next
}
!in_unreleased || /^$/ { next }
!/^- / { fail("not a bullet: write each change as one line that starts with \"- \""); next }
{
    if (length($0) > 122) fail("longer than 120 characters: say less, or split it into bullets")
    if ($0 !~ /[.)`]$/) fail("does not end with a period")
    # What is in code or bold can hold any characters.
    s = $0
    gsub(/`[^`]*`/, "", s)
    gsub(/\*\*[^*]*\*\*/, "", s)
    if (s ~ /[[:lower:][:digit:])]\. +[[:upper:]]/) fail("two sentences: one bullet says one thing")
    if (s ~ /→/) fail("a menu path out of bold: write it as **Menu → Item**")
    if ($0 ~ /\.go([^a-z]|$)|cmd\/mayoi|internal\/|Test[A-Z][A-Za-z]+/) fail("names the source or a test: say what the user sees")
}
END { exit bad }
' "$file"
