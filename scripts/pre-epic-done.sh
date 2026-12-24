#!/bin/sh
# pre-epic-done.sh <epic-id> — before an epic of glyph closes, ask whether the
# two worked examples have fallen behind glyph, and if they have, hold the close
# until the epic carries a task that brings them up to date.
#
# Why: glyph-usage-example and glyph-monorepo-usage-example are documentation.
# A reader studies their commits, pull requests and releases, and an example
# written against an older minor or major of glyph stops showing what glyph does
# now (user instruction 2026-12-11, projects t-58cx). The refresh itself is
# docs/examples-refresh.md; this script only decides whether one is due.
#
# Who runs it: claude-epic-guard (dotfiles), when a Claude Code session closes
# the epic on the board, by `furrow epic done <epic>` or by a move to a closed
# lane (`furrow epic move <epic> dropped`), and the epic's member_repos include a
# clone that holds this file. A human can run it by hand from this repository's
# root.
#
# The decision reads the epic E and glyph's refresh tasks — the tasks that carry
# BOTH the label examples-refresh and the repo akira-toriyama/glyph — so it can
# never loop, and another repo's refresh (furrow labels its own the same way)
# never answers for this one:
#   1. E has a refresh task in done or bin -> pass. bin is the human's ruling
#      that this close refreshes nothing (claude-epic-guard asks the human
#      before any move into bin).
#   2. E has a refresh task in any other lane -> hold: finish it.
#   3. Otherwise compare glyph's releases with the last refresh: the latest
#      `closed` of a done refresh task, hot or archived. A published vX.Y.0 (a
#      minor or a major; patches never count) after that time holds the close
#      and prints the `furrow add` that makes the task. Nothing newer passes.
# So an epic is asked for at most one refresh, and only when glyph shipped a
# minor or a major since the last one.
#
# An epic whose member_repos do not include akira-toriyama/glyph passes
# untouched. The script does not read `repos`: furrow computes that set from the
# unfinished tasks alone, so an epic whose tasks are all done has none.
#
# Fail-open: a missing furrow, gh or jq, an epic furrow cannot show, an epic with
# no member_repos (furrow before v12), a refresh member with no lane (furrow
# before v11 calls the key `status`), a board with no done refresh task to start
# from, or a release list gh cannot read -> exit 0 with one line on stderr. A
# broken check must not look like a verdict, for the reason glyph's own
# commit-msg hook blocks only on exit 3 (DESIGN §7, commit-msg-hook-fires).
#
# Exit: 0 pass, 1 hold (stdout says why and what to run). The FURROW and GH
# variables name the binaries, for the test (internal/workflows/preepicdone_test.go).
set -u

EPIC="${1:-}"
if [ -z "$EPIC" ]; then
  echo "usage: sh scripts/pre-epic-done.sh <epic-id>" >&2
  exit 2
fi
FURROW="${FURROW:-furrow}"
GH="${GH:-gh}"
LABEL=examples-refresh
REPO=akira-toriyama/glyph

skip() {
  echo "pre-epic-done: $1 — the examples were not checked; the close goes ahead" >&2
  exit 0
}

command -v jq >/dev/null 2>&1 || skip "jq is not installed"
command -v "$FURROW" >/dev/null 2>&1 || skip "furrow is not on PATH"

epic=$("$FURROW" epic show "$EPIC" --json --no-body 2>/dev/null) || skip "furrow epic show $EPIC failed"
printf '%s' "$epic" | jq -e . >/dev/null 2>&1 || skip "furrow epic show $EPIC printed no JSON"

printf '%s' "$epic" | jq -e '.member_repos | type == "array"' >/dev/null 2>&1 || skip "$EPIC has no member_repos, which furrow prints from v12 on"
printf '%s' "$epic" | jq -e --arg r "$REPO" '.member_repos | index($r) != null' >/dev/null 2>&1 || exit 0

# 1 and 2: a refresh task already in the epic.
member=$(printf '%s' "$epic" | jq -r --arg l "$LABEL" --arg repo "$REPO" '
  [(.tasks // [])[] | select(((.labels // []) | index($l) != null) and ((.repos // []) | index($repo) != null))] as $r
  | if ($r | any((.lane | type) != "string")) then error("a member has no lane")
    elif ($r | any(.lane == "done" or .lane == "bin")) then "settled"
    elif ($r | length) > 0 then ($r | map(.id + " (" + .lane + ")") | join(", "))
    else "" end' 2>/dev/null) || skip "the members of $EPIC could not be read"
case $member in
  settled) exit 0 ;;
  "") ;;
  *)
    echo "$EPIC holds the examples refresh $member: finish it (docs/examples-refresh.md), or move it to bin if this close refreshes nothing, then close $EPIC."
    exit 1
    ;;
esac

# 3: the last refresh, then glyph's minors and majors after it. -r names glyph,
# so the read does not depend on the repo scope of the directory this runs in.
since=$(
  {
    "$FURROW" ls -l "$LABEL" -r "$REPO" --lane done --json 2>/dev/null
    "$FURROW" ls -l "$LABEL" -r "$REPO" --lane done --json --archived 2>/dev/null
  } | jq -rs '[.[] | (if type == "array" then . else (.tasks // []) end)[] | .closed // empty] | max // empty' 2>/dev/null
)
[ -n "$since" ] || skip "no done $LABEL task of $REPO on the board to measure from"

command -v "$GH" >/dev/null 2>&1 || skip "gh is not on PATH"
releases=$("$GH" api "repos/$REPO/releases?per_page=100" 2>/dev/null) || skip "gh could not list the releases of $REPO"
behind=$(printf '%s' "$releases" | jq -r --arg since "$since" '
  [.[] | select((.draft | not) and (.prerelease | not)
                and (.tag_name | test("^v[0-9]+\\.[0-9]+\\.0$"))
                and (.published_at // "") > $since)
   | .tag_name] | join(", ")' 2>/dev/null) || skip "the release list of $REPO could not be read"
[ -n "$behind" ] || exit 0

cat <<EOF
The worked examples have not been refreshed since $since, and glyph has published $behind since then.
Add the refresh to $EPIC, carry it out (docs/examples-refresh.md), then close $EPIC:
  furrow add "examples を glyph $behind に追いつかせる" -e $EPIC -l $LABEL --lane ready -r $REPO
If this close should refresh nothing, move that task to bin instead (the human decides).
EOF
exit 1
