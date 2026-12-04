#!/bin/sh
# Checks a commit message: one imperative subject line of 72 characters or
# fewer, with no period at its end, and any detail in a body after a blank
# line. Merges, reverts, fixups and version tags pass as they are.
# Usage: sh scripts/commit-msg.sh <message-file>
# Run by scripts/hooks/commit-msg.
set -eu
export LC_ALL=C

if [ $# -ne 1 ]; then
    sed -n '2,6s/^# \{0,1\}//p' "$0" >&2
    exit 1
fi

# The message as git keeps it: no comments, no trailing blank lines.
msg="$(grep -v '^#' "$1" || true)"
subject="$(printf '%s\n' "$msg" | sed -n 1p)"
second="$(printf '%s\n' "$msg" | sed -n 2p)"

case "$subject" in
Merge\ * | Revert\ * | fixup!\ * | squash!\ * | amend!\ * | v[0-9]*) exit 0 ;;
esac

fail() {
    echo "commit-msg: $1" >&2
    echo "  $subject" >&2
    exit 1
}

[ -n "$subject" ] || fail "the subject is empty"
n="$(printf '%s' "$subject" | wc -m | tr -d ' ')"
[ "$n" -le 72 ] || fail "the subject is $n characters, more than 72; put the detail in the body"
case "$subject" in
*.) fail "the subject ends with a period" ;;
[a-z]*) fail "the subject starts in lowercase: write it as a command, as \"Add mayoi run\"" ;;
esac
# The first word in the past tense or the third person, as "Added" or
# "Fixes", where the subject says what the commit does: "Add", "Fix".
first="${subject%% *}"
case "$first" in
*ed | *ing | Adds | Fixes | Makes | Removes | Updates | Changes | Moves | Keeps | Shows | Lets | Uses | Supports)
    case "$first" in
    Embed | Feed | Need | Seed | Shed | Speed | Spread | Proceed | Bring | Ring | Sing | String | Swing) ;;
    *) fail "\"$first\" is not imperative: write the subject as a command, as \"Add\" or \"Fix\"" ;;
    esac
    ;;
esac
[ -z "$second" ] || fail "the second line is not blank: put one blank line between the subject and the body"
