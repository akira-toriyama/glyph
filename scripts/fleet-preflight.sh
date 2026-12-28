#!/bin/sh
# fleet-preflight.sh — what does the glyph you are about to TAG change, out there?
#
# glyph is pinned by every repo in the fleet, so a change here reaches nobody
# until a tag is cut and the pins move. That gap is the whole opportunity: the
# blast count is knowable BEFORE the tag. The rollout runbook's "verify" step
# audits pins and fires one live PR at glyph-livefire, neither of which answers
# "how many repos does this change the verdict for"; without this script the
# answer arrives at step 5, in production, one repo at a time.
#
# ─── What it measures ────────────────────────────────────────────────────────
# A DIFFERENTIAL, never an absolute. "Is repo X red?" is the wrong question: a
# repo already red for its own reasons is not this release's doing, and it is
# the noisiest possible way to hide the one repo this release breaks. So every
# probe runs TWICE over the identical range — once with the binary the fleet
# runs today, once with the candidate — and only a repo whose verdict MOVES is
# a finding. Repos that agree are counted and stay quiet.
#
# Four probes, because glyph reaches the fleet through two verdict gates, one
# rendering surface and one diagnosis:
#
#   lint --range  the commit-lint gate (lint.yml). Read its answer as a
#                 PREDICTOR, not a verdict: CI lints a pull request's own
#                 commits, so nothing already merged is ever re-judged and a
#                 flip here reddens no existing run. What it tells you is that
#                 the authoring habit which produced those commits is still
#                 live in that repo, and the next pull request written the same
#                 way is the one that goes red. That is the useful warning, and
#                 it is the reason the range walked is recent authorship rather
#                 than all history.
#
#   bump          the release verdict (release.yml). This one IS retroactive:
#   --since-tag   it re-reads history that already exists, so a flip here
#                 changes the version number the next release cuts, in a repo
#                 that did nothing. A moved `bump` line is strictly graver than
#                 a moved `lint` line, and the report says so.
#
#                 `--since-tag` and not `--range`: the release job walks merge
#                 points and expands each back into the pull it merged; a plain
#                 range walks the commits on the branch. They are not the same
#                 set and they do not give the same answer — measured on canon,
#                 where `--range v2.0.0..origin/main` refuses the whole range
#                 over one `:robot:` subject fleet-sync wrote (an unmatched
#                 commit — measured 2026-08-04, under v1, whose embedded
#                 table had no `:robot:`) while `--since-tag` returns v2.0.1
#                 without hesitating. A preflight may not describe a gate it
#                 is not running.
#
#   release       the SHIPPED body (release.yml). Everything a body is made of
#   --dry-run     — section titles and order, the entry line, the citation, the
#                 markdown escaping — lives in internal/notes and is golden-
#                 pinned against glyph's own fixtures only, so a rendering
#                 change moves every consumer's next release body while both
#                 verdict probes read 0 moved. Probed with the release job's
#                 own command (`release --dry-run --json`, the invocation at
#                 release.yml's verdict step) and never with `notes` — the
#                 same rule as `--since-tag` over `--range`: a preflight may
#                 not describe a gate it is not running. Its moves are
#                 RETROACTIVE the way bump's are — the repo's next release
#                 publishes a different body, having changed nothing itself —
#                 and they are counted BESIDE the verdict count, never inside
#                 it: a re-rendered body is not a changed verdict. Bodies are
#                 compared only when BOTH binaries reach a release verdict
#                 (exit 0): every other pair of answers is the verdict itself
#                 moving, which is the bump row's finding, not this one's. A
#                 candidate that cannot answer where the baseline did is
#                 neither: it is a LOST answer, reported as the gates' are.
#
#   doctor        the DIAGNOSIS (`glyph doctor`, run by hand in a checkout). No
#   --json        reusable or action glyph ships runs it, so a move reddens no
#                 run: it changes what the next doctor in that repo tells its
#                 reader to fix, and a wrong `fail` there is one wrong edit per
#                 repo. As with lint, the exit code is not the comparable
#                 thing; the check set is — every check that did not pass,
#                 keyed by its id, its status and the NUMBER of its detail
#                 lines, never their prose: a reworded sentence is no move, a
#                 second offending file is. A check only one binary knows
#                 moves a repo only where it does not pass. A check that
#                 could not run under EITHER binary was not compared, and is
#                 listed as such: `unknown` twice is two absent measurements —
#                 a spent budget, a token that cannot read the repo — never
#                 agreement. Counted BESIDE the verdict count, as bodies are:
#                 a diagnosis is not a gate. Blind by construction to the
#                 three hook checks: a hook lives in a clone on a disk, the
#                 probe's clone has none, so a release that re-judges
#                 installed hooks moves nothing here.
#
# The probes are classified INDEPENDENTLY. They fail for unrelated reasons — a
# repo carrying one unparseable subject makes `bump` refuse the whole range
# (exit 3) while `lint` still answers about every other commit in it — so
# discarding such a repo entirely would throw away a good lint answer because
# the bump probe beside it broke.
#
# ─── What it refuses to do ───────────────────────────────────────────────────
# Report a number it cannot stand behind. Three ways that is enforced:
#
#   * The denominator is the FLEET, not the clones on this disk. It comes from
#     `gh repo list`, and if that cannot be read the script exits non-zero
#     rather than measuring whatever happens to be checked out — "5 repos
#     change" over an unknown denominator is not a smaller claim than the truth,
#     it is a different and false one.
#   * Every repo it does not measure is PRINTED, with the reason (no clone, no
#     tag, not a glyph consumer, probe broke). A silent skip is how a preflight
#     reports "2 repos affected" for a fleet of thirty-five it looked at four of.
#   * It asserts glyph's exit CODE and never its truthiness. `lint` exits 3 for
#     a convention violation — that is a finding — and 2 or 4 when the tool or
#     the environment broke, which is NOT one. Measured while writing this: a
#     run of `glyph lint --range` with the wrong working directory exits 4 for
#     every repo, and a script reading `if ! glyph …` would have called that
#     thirty-five findings and been believed. Same rule as scripts/smoke.sh's
#     exit-code block (CLAUDE.md's section on exit codes holds the incident).
#
# ─── Usage ───────────────────────────────────────────────────────────────────
#     sh scripts/fleet-preflight.sh [--fetch] <candidate-binary> [baseline-binary]
#
# The candidate is an ARGUMENT and not `glyph` from PATH on purpose: the whole
# instrument exists to judge a binary that has no release yet, and the PATH
# wrapper builds a hardcoded clone — the primary checkout, i.e. code you did not
# write (CLAUDE.md). Build one with `sh build.sh` and pass ./bin/glyph.
#
# The baseline defaults to the highest v* tag in THIS repo, built into a
# throwaway worktree — that is the version the fleet is pinned at when the
# rollout is done correctly. A repo pinned further back sees a LARGER change
# than this script reports; the pin audit (the hub's glyph-pin-scan.sh) is what
# tells you whether any repo is in that state, and the final line here says how
# the baseline was chosen so the two can be read together.
#
# Needs network (`gh repo list`, and `--fetch` if you pass it). It is therefore
# NOT a check.sh gate and never should be: check.sh mirrors CI, this answers a
# question no CI job asks, and wiring a network call into the local pre-push
# loop is how the local pre-push loop stops being run.
#
# It also spends the authed GitHub API budget: four release-path walks per repo
# (and one repository read per doctor run, a rounding error beside them), more
# than one hourly window holds across the fleet. When a repo would overrun
# what is left, the run waits for the reset (see "API budget" below) rather than
# probing into a 403.
set -eu

cd "$(dirname "$0")/.."
REPO_ROOT="$(pwd)"
FLEET_DIR="$(dirname "$REPO_ROOT")"
OWNER=akira-toriyama

FETCH=''
CANDIDATE=''
BASELINE=''
for arg in "$@"; do
  case "$arg" in
    --fetch) FETCH=1 ;;
    -h|--help)
      # The whole header, not a hand-counted slice of it: a fixed line range
      # cuts off mid-sentence, can miss the Usage block — the one thing --help
      # exists to print — and re-truncates silently every time the header
      # grows. Stop at the first non-comment line.
      sed -n '2,${/^[^#]/q;p;}' "$0" | sed 's/^# \{0,1\}//'
      exit 0
      ;;
    -*)
      echo "✗ unknown flag: $arg" >&2
      echo "  usage: sh scripts/fleet-preflight.sh [--fetch] <candidate-binary> [baseline-binary]" >&2
      exit 2
      ;;
    *)
      if [ -z "$CANDIDATE" ]; then CANDIDATE="$arg"
      elif [ -z "$BASELINE" ]; then BASELINE="$arg"
      else
        echo "✗ too many arguments (candidate, then optionally baseline): $arg" >&2
        exit 2
      fi
      ;;
  esac
done

if [ -z "$CANDIDATE" ]; then
  echo "✗ no candidate binary. This instrument judges the binary you are ABOUT to tag," >&2
  echo "  so it cannot default to one — \`glyph\` on PATH builds the primary checkout." >&2
  echo "  usage: sh scripts/fleet-preflight.sh [--fetch] <candidate-binary> [baseline-binary]" >&2
  echo "  build one first: sh build.sh && sh scripts/fleet-preflight.sh ./bin/glyph" >&2
  exit 2
fi
if [ ! -x "$CANDIDATE" ]; then
  echo "✗ candidate is not an executable file: $CANDIDATE" >&2
  exit 2
fi
CANDIDATE="$(cd "$(dirname "$CANDIDATE")" && pwd)/$(basename "$CANDIDATE")"

# jq reads every envelope and every body the probes compare. Without it the
# lint side stays loud — the lint cell files two unreadable signatures as an
# unanswered gate, though they once compared equal (measured 2026-09-29: one
# finding against two reported as no move) — but the body gate goes silent:
# both sides of every body pair are empty files, so each re-render reads as
# none under an ANSWERED gate and no weakening reaches the ✓ line (measured
# 2026-10-04 with this check removed: 1 re-render became 0).
if ! command -v jq >/dev/null 2>&1; then
  echo "✗ jq is not installed, so no error envelope and no release body can be read." >&2
  echo "  A lint gate with findings on both sides would go unanswered, and every body pair would compare as two empty files." >&2
  exit 1
fi

WORK="$(mktemp -d "${TMPDIR:-/tmp}/fleet-preflight.XXXXXX")"
BASELINE_WT=''
# `[ -n "$X" ] && cmd` was wrong here: it is an AND-OR list whose LAST command is
# the git, so under `set -e` a worktree that will not remove aborts cleanup before
# `rm -rf` runs and replaces the script's exit status with git's. Measured: rc=128
# and a leaked temp directory. An `if` has neither property.
cleanup() {
  if [ -n "$BASELINE_WT" ]; then
    git -C "$REPO_ROOT" worktree remove --force "$BASELINE_WT" >/dev/null 2>&1 || true
  fi
  rm -rf "$WORK"
}
# An interrupted run must not be able to produce a verdict, so a signal cleans
# up and re-raises (scripts/lib/trap.sh holds this script's measurement).
# shellcheck source=scripts/lib/trap.sh
. ./scripts/lib/trap.sh
reraise_on_signals cleanup

# The baseline. Building it from a tag rather than downloading the release asset
# keeps this runnable with no release credentials and, more to the point, makes
# the comparison one between two TREES — the same thing `go build` produces from
# both sides, so a difference in the report is a difference in glyph and not in
# how the two binaries were produced.
BASELINE_LABEL=''
BASE_TAG_NAME=''
if [ -n "$BASELINE" ]; then
  if [ ! -x "$BASELINE" ]; then
    echo "✗ baseline is not an executable file: $BASELINE" >&2
    exit 2
  fi
  BASELINE="$(cd "$(dirname "$BASELINE")" && pwd)/$(basename "$BASELINE")"
  BASELINE_LABEL="$BASELINE (given)"
else
  BASE_TAG="$(git -C "$REPO_ROOT" tag --sort=-v:refname | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | head -1 || true)"
  if [ -z "$BASE_TAG" ]; then
    echo "✗ no v*.*.* tag in this repo to build a baseline from, and none was given." >&2
    echo "  Pass one explicitly: sh scripts/fleet-preflight.sh <candidate> <baseline>" >&2
    exit 2
  fi
  echo "→ building the baseline the fleet is pinned at ($BASE_TAG)"
  BASELINE_WT="$WORK/baseline-src"
  git -C "$REPO_ROOT" worktree add --detach "$BASELINE_WT" "$BASE_TAG" >/dev/null 2>&1
  BASELINE="$WORK/glyph-baseline"
  ( cd "$BASELINE_WT" && go build -o "$BASELINE" ./cmd/glyph )
  BASELINE_LABEL="$BASE_TAG (built here)"
  BASE_TAG_NAME="$BASE_TAG"
fi

# The denominator. `--source` drops forks, `--no-archived` drops the dead. This
# is the fleet the rollout runbook moves pins in, so it is the only honest set
# to divide by; measuring the clones on this disk instead would silently swap
# the question for "of the repos I happen to have, how many change".
echo "→ reading the fleet from GitHub"
if ! command -v gh >/dev/null 2>&1; then
  echo "✗ gh is not installed, so the fleet's membership cannot be read." >&2
  echo "  Measuring the clones on this disk instead would report a fraction as a total." >&2
  exit 1
fi
# The bump probe runs the release job's own `--since-tag` walk, which expands
# each merge point back into the pull it merged over the API. Without a token
# every one of those returns exit 4, and the run would spend two minutes
# producing thirty-five "no answer" rows that say nothing about the candidate.
if [ -z "${GITHUB_TOKEN:-}" ]; then
  GITHUB_TOKEN="$(gh auth token 2>/dev/null || true)"
  export GITHUB_TOKEN
fi
if [ -z "${GITHUB_TOKEN:-}" ]; then
  echo "✗ no GITHUB_TOKEN and \`gh auth token\` gave none, so the release-path walk" >&2
  echo "  (\`bump --since-tag\`) cannot expand merge points and would report no verdict" >&2
  echo "  for any repo. Run \`gh auth login\`, or export GITHUB_TOKEN." >&2
  exit 1
fi
if ! gh repo list "$OWNER" --no-archived --source --limit 200 --json name \
     --jq '.[].name' > "$WORK/fleet.txt" 2>"$WORK/gh.err"; then
  echo "✗ could not list $OWNER's repositories:" >&2
  sed 's/^/    /' "$WORK/gh.err" >&2
  echo "  Refusing to report a blast count over an unknown denominator." >&2
  exit 1
fi
sort -o "$WORK/fleet.txt" "$WORK/fleet.txt"
FLEET_TOTAL="$(wc -l < "$WORK/fleet.txt" | tr -d ' ')"
if [ "$FLEET_TOTAL" -eq 0 ]; then
  echo "✗ the fleet listing came back empty, which is not a fleet of zero — it is a" >&2
  echo "  broken query or a token without visibility. Refusing to report 0 changes." >&2
  exit 1
fi

# ─── Probes ──────────────────────────────────────────────────────────────────
# Each returns a single line "CODE<TAB>STDOUT-FIRST-LINE". The CODE is the whole
# assertion: 0/3 from lint and 0/1 from bump are ANSWERS, and anything else means
# the run did not produce one. Keeping the raw integer in the record is what lets
# the classifier below tell a finding from a broken probe instead of guessing
# from a non-zero.
#
# Every probe keeps its stderr in <errfile>, never /dev/null: a probe that did
# not answer is reported with glyph's own sentence for why (see why() below).
# Discarding it makes a spent API budget and a real GitHub refusal print the
# same "unanswered (exit 4)" row.
probe() { # probe <bin> <dir> <errfile> <subcommand-and-args...>
  _bin="$1"; _dir="$2"; _errf="$3"; shift 3
  _st=0
  _out="$( cd "$_dir" && "$_bin" "$@" 2>"$_errf" )" || _st=$?
  printf '%s\t%s\n' "$_st" "$(printf '%s' "$_out" | head -1)"
}

# why prints the error envelope's message from a probe's stderr file, cut to one
# line, or a placeholder when there is none. Sieved like probe_lint's envelope:
# annotations can precede the JSON on the same stream.
why() { # why <errfile>
  _m="$(sed -n '/^[{]/,$p' "$1" 2>/dev/null | jq -r '.error.message // empty | .[0:200]' 2>/dev/null | head -1 || true)"
  printf '%s' "${_m:-no error envelope}"
}

# whys renders both sides' reasons for a skip or lost-answer line, once when the
# two binaries said the same thing (the ordinary case: both ran out of budget).
whys() { # whys <baseline-errfile> <candidate-errfile>
  _o="$(why "$1")"; _n="$(why "$2")"
  if [ "$_o" = "$_n" ]; then printf '%s' "$_o"
  else printf 'baseline: %s | candidate: %s' "$_o" "$_n"
  fi
}

# probe_lint exists because the exit code is NOT the whole verdict. lint has
# exactly two answer codes, so a repo already at 3 can never register a move
# however much worse the candidate makes it (measured against the v1.0.0
# candidate: eight of the nine repos already at 3 gain violations, and an
# exit-code comparison counts all eight as agreeing).
#
# So the comparable thing is the FINDING SET: the commits the run reported. A
# finding is one per commit and carries no rule id — its `detail` is the config's
# own prose — so the set is keyed by sha alone. Keying it by the detail would
# report every rewording of a refusal sentence as a moved verdict. The envelope
# is sieved with `sed -n '/^[{]/,$p'` rather than fed to jq whole, because a lint
# run that warns before it fails writes annotations ahead of the JSON and jq over
# the two together is a parse error — the same incident internal/workflows pins
# for lint.yml (t-sws7).
probe_lint() { # probe_lint <bin> <dir> <range> <errfile>
  _st=0
  _err="$( cd "$2" && "$1" lint --range "$3" 2>&1 >/dev/null )" || _st=$?
  printf '%s\n' "$_err" > "$4"
  _sig=''
  if [ "$_st" -eq 3 ]; then
    _sig="$(printf '%s\n' "$_err" | sed -n '/^[{]/,$p' |
      jq -r '[(.error.details // [])[] | (.sha // "no-sha")[0:7]] | sort | join(" ")' 2>/dev/null || true)"
    # A code-3 run with no readable detail list is not "no violations"; it is a
    # signature this script cannot compare. Say so rather than emit an empty
    # string that would compare equal to a clean run's — and never compare two
    # of them: the lint cell files such a pair as an unanswered gate, not as
    # agreement.
    [ -n "$_sig" ] || _sig='?unreadable-envelope'
  fi
  printf '%s\t%s\n' "$_st" "$_sig"
}

# probe_body runs the release job's own verdict computation and keeps the BODY
# it would publish. The multi-line body cannot ride probe()'s one-line record,
# so it lands in a file and the printed record is the code alone; the file is
# meaningful ONLY when the code is 0 — a none verdict (1) has no body field and
# a refusal (3) has no body at all, and the caller never reads the file then.
# --dry-run computes the full verdict and writes nothing (the same read-only
# posture as the other probes); no --footer-file, because the footer is the
# caller's text appended verbatim and identical under both binaries — the
# question here is what GLYPH renders.
probe_body() { # probe_body <bin> <dir> <owner/name> <bodyfile> <errfile>
  _st=0
  _out="$( cd "$2" && "$1" release --dry-run --json --repo "$3" 2>"$5" )" || _st=$?
  if [ "$_st" -eq 0 ]; then
    printf '%s' "$_out" | jq -r '.body // ""' > "$4" 2>/dev/null || : > "$4"
  else
    : > "$4"
  fi
  printf '%s\n' "$_st"
}

# probe_doctor keeps one line per check — "<id>\t<status>\t<detail-lines>\t
# <observed>", every check, sorted — and prints the code alone, as probe_body
# does. The report is slurped so that an empty stdout is a jq error rather
# than no output at exit 0, which would read as a report whose every check
# passed. <observed> is doctor's own sentence, carried for the report and
# never compared.
probe_doctor() { # probe_doctor <bin> <dir> <owner/name> <checksfile> <errfile>
  _st=0
  _out="$( cd "$2" && "$1" doctor --json --repo "$3" 2>"$5" )" || _st=$?
  if ! printf '%s' "$_out" | jq -rs '
        if length == 1 and (.[0].checks | type) == "array" and (.[0].checks | length) > 0
        then [.[0].checks[] | "\(.id)\t\(.status)\t\(.details // [] | length)\t\(.observed // "" | tostring | gsub("[\t\n\r]"; " ") | .[0:160])"] | sort | .[]
        else error("no report") end' > "$4" 2>/dev/null; then
    printf '?unreadable-report\n' > "$4"
  fi
  printf '%s\n' "$_st"
}

# doctor_diff prints one line per check the two reports do not agree on, or
# could not: "move\t<id>\t<baseline>\t<candidate>\t<whose sentence>: <observed>"
# where the check's entry in the non-pass set differs, and "blind\t<id>" where
# it is `unknown` with the same detail count on both sides. `pass` and `absent`
# (a check that binary does not have) are both outside the set, so a check one
# binary gained or lost moves a repo only where it does not pass — otherwise
# every release that adds a check would report the whole fleet.
doctor_diff() { # doctor_diff <baseline-checksfile> <candidate-checksfile>
  awk '
    BEGIN { FS = "\t" }
    function word(st, n) { return (n > 0) ? st "(" n ")" : st }
    function quiet(w) { return w == "pass" || w == "absent" || w ~ /^pass\(/ }
    FILENAME == ARGV[1] { o[$1] = word($2, $3); ost[$1] = $2; osay[$1] = $4; ids[$1] = 1; next }
    { n[$1] = word($2, $3); nsay[$1] = $4; ids[$1] = 1 }
    END {
      for (id in ids) {
        was = (id in o) ? o[id] : "absent"
        now = (id in n) ? n[id] : "absent"
        if (was == now) {
          if (ost[id] == "unknown") print "blind\t" id
          continue
        }
        if (quiet(was) && quiet(now)) continue
        print "move\t" id "\t" was "\t" now "\t" ((id in n) ? "candidate: " nsay[id] : "baseline: " osay[id])
      }
    }' "$1" "$2" | sort
}

# An ANSWER is any code glyph reaches by JUDGING. That includes 3 on both gates:
# lint exits 3 for a convention violation and bump exits 3 for a subject it
# refuses to classify, and both are verdicts a consumer acts on — comparing them
# across binaries is the entire point. Only 2 (bad input from this script), 4 (no
# trustworthy answer) and 130 (interrupted) mean no verdict was produced.
# body shares bump's answer set: release exits 0 (a draft would be written),
# 1 (none — nothing release-worthy) or 3 (a refusal), all reached by judging.
# doctor alone answers at 4 too: it reaches 4 by judging (every runnable check
# passed, one could not run) with the whole report on stdout. So its answer is
# the code AND a readable report — doctor_answered below — because the same 4
# with no report is the broken probe it is everywhere else.
#
# Spelled `[ "$status" -eq N ]` rather than as a `case` on "$gate:$code". The
# shape is not cosmetic: internal/workflows' exit-code inventory walks every .sh
# under scripts/ looking for exactly this pattern, and the `case` form is
# invisible to it — so glyph's own guard against "a shell consumer branches on a
# stale integer" would not cover this consumer. Keep the form, and keep the rows
# in exitcodes_test.go beside it.
answered() { # answered <gate> <status>  → 0 when the status is an ANSWER, 1 when the probe broke
  status="$2"
  case "$1" in
    lint) [ "$status" -eq 0 ] || [ "$status" -eq 3 ] ;;
    bump) [ "$status" -eq 0 ] || [ "$status" -eq 1 ] || [ "$status" -eq 3 ] ;;
    body) [ "$status" -eq 0 ] || [ "$status" -eq 1 ] || [ "$status" -eq 3 ] ;;
    doctor) [ "$status" -eq 0 ] || [ "$status" -eq 3 ] || [ "$status" -eq 4 ] ;;
    *) return 1 ;;
  esac
}

doctor_answered() { # doctor_answered <status> <checksfile>
  answered doctor "$1" && ! grep -qx '?unreadable-report' "$2"
}

# doctor_why is why() for this probe: an answer code over a stdout that is no
# report leaves no error envelope to quote, so the missing report is the reason.
doctor_why() { # doctor_why <status> <checksfile> <errfile>
  if doctor_answered "$1" "$2"; then printf 'answered'
  elif answered doctor "$1"; then printf 'exit %s with no readable report on stdout' "$1"
  else why "$3"
  fi
}

verdict() { # verdict <gate> <code> <stdout> → the human word for a probe result
  case "$1:$2" in
    bump:0) echo "${3:-?}" ;;
    bump:1) echo "none" ;;
    bump:3) echo "refused" ;;
    *) echo "exit$2" ;;
  esac
}

# lintword renders a lint result as its finding COUNT, so a row shows how much
# worse the candidate is rather than merely that both sides were non-zero.
lintword() { # lintword <code> <signature>
  case "$1" in
    0) echo "clean" ;;
    3)
      case "$2" in
        '?unreadable-envelope') echo "3/unreadable" ;;
        *) echo "$(printf '%s' "$2" | wc -w | tr -d ' ')v" ;;
      esac
      ;;
    *) echo "exit$1" ;;
  esac
}

# All report cells are ASCII. printf's %-Ns pads by BYTES, so a multibyte arrow
# or em-dash in a cell silently narrows that row against the header — measured
# at 2 columns per row.

# ─── API budget ──────────────────────────────────────────────────────────────
# bump and body each run the release-path walk, which asks GitHub for every
# walked commit's pull and that pull's commits, once per binary: four walks per
# repo. Measured 2026-09-15: that spends the authed 5000/h core budget by about
# the 14th repo, and every bump/body probe after it exits 4 on both sides. A
# budget that runs dry BETWEEN the baseline's probe and the candidate's is worse
# than a skip: it files a lost answer, the gravest row this report has, over
# nothing but the clock. So before a repo's API probes, the budget is read and,
# when it cannot cover the repo's estimated cost, the run waits for the reset.
#
# The budget comes from a REAL request's headers, and the wait ends on a real
# request answering 200 — never on /rate_limit and never on the clock. Both
# were measured wrong: /rate_limit reported 5000 remaining while real requests
# answered 403 with X-RateLimit-Remaining: 0 (2026-09-15), and for about seven
# minutes after the hourly reset real requests kept answering 403 under the OLD
# reset time (2026-09-27, the v4.1.0 preflight).
API_URL="${GITHUB_API_URL:-https://api.github.com}"
BUDGET_MAX_WAIT=5400
WAITED_S=0
BUDGET_GAVE_UP=''

# The token reaches curl on stdin (`-H @-`), never in argv, where any local
# user's `ps` would read it.
rate_headers() { # → "<http-status> <remaining> <limit> <reset-epoch>", or nothing when unreadable
  printf 'Authorization: Bearer %s\n' "$GITHUB_TOKEN" |
    curl -sS -o /dev/null -D - --max-time 20 -H @- -H 'Accept: application/vnd.github+json' \
    "$API_URL/repos/$OWNER/glyph" 2>/dev/null |
    tr -d '\r' | awk '
      NR == 1 { code = $2 }
      tolower($1) == "x-ratelimit-remaining:" { rem = $2 }
      tolower($1) == "x-ratelimit-limit:"     { lim = $2 }
      tolower($1) == "x-ratelimit-reset:"     { rst = $2 }
      END { if (code != "" && rem != "" && lim != "" && rst != "") print code, rem, lim, rst }' || true
}

# BUDGET_MAX_WAIT caps one repo's wait, and the first give-up ends waiting for
# the rest of the run: a budget that has not come back in 90 minutes will not
# for the next repo either, and 35 capped waits would be a two-day run.
budget_for() { # budget_for <repo> <need> — returns once the budget covers <need>, or gives up
  _repo="$1"; _need="$2"; _waited=0
  [ -z "$BUDGET_GAVE_UP" ] || return 0
  while :; do
    _hdr="$(rate_headers)"
    # Unreadable headers say nothing about the budget. Probe anyway: a probe
    # that then hits the limit names it on its skip line.
    [ -n "$_hdr" ] || return 0
    read -r _code _rem _lim _rst <<HDR
$_hdr
HDR
    # A repo costing a whole window or more cannot be covered by waiting, and
    # a fresh window never reads full — the read that measures it spends one.
    # Nine tenths of it is what a reset can actually deliver.
    [ "$_need" -lt "$_lim" ] || _need=$((_lim * 9 / 10))
    if [ "$_code" = 200 ] && [ "$_rem" -ge "$_need" ]; then return 0; fi
    # Only a spent budget is worth waiting out: a 200 short of the estimate, or
    # the 403/429 GitHub answers once nothing remains. Any other status (a bad
    # token's 401, an outage's 5xx) no reset will fix — probe, and let the probe
    # name it.
    case "$_code" in
      200) ;;
      403|429) [ "$_rem" -eq 0 ] || return 0 ;;
      *) return 0 ;;
    esac
    if [ "$_waited" -ge "$BUDGET_MAX_WAIT" ]; then
      echo "  ! $_repo: API budget still $_rem (HTTP $_code) after $((_waited / 60)) min waiting for ~$_need — probing anyway, and no longer waiting for later repos"
      BUDGET_GAVE_UP=1
      return 0
    fi
    _nap=$(( _rst - $(date +%s) + 30 ))
    [ "$_nap" -ge 60 ] || _nap=60
    [ "$_nap" -le $((BUDGET_MAX_WAIT - _waited)) ] || _nap=$((BUDGET_MAX_WAIT - _waited))
    [ "$_waited" -gt 0 ] || echo "  … $_repo: API budget $_rem of $_lim (HTTP $_code), ~$_need needed — waiting for the reset"
    # In the background and waited on, so a SIGTERM reaches the trap now rather
    # than after a nap that can run an hour.
    sleep "$_nap" &
    wait $!
    _waited=$((_waited + _nap))
    WAITED_S=$((WAITED_S + _nap))
  done
}


# ─── Walk ────────────────────────────────────────────────────────────────────
# Counters are updated in THIS shell, never inside a pipeline: `cmd | while read`
# runs its body in a subshell in POSIX sh, so every increment would be discarded
# and the script would end by printing zeros over real findings. The fleet list
# is read with a redirect on the loop for exactly that reason.
CONSUMERS=0
CHANGED=0
LINT_OK=0
BUMP_OK=0
BODY_OK=0
BODY_CHANGED=0
DOCTOR_OK=0
DOCTOR_CHANGED=0
UNPROBED=0
LOCAL_HEAD=0
FETCH_FAILED=0
BEHIND_PIN=0
PIN_UNVERIFIED=0
LOST_ANSWER=0
IN_PLACE=0
: > "$WORK/rows"
: > "$WORK/body_rows"
: > "$WORK/doctor_rows"
DOCTOR_BLIND=0
: > "$WORK/skips"
: > "$WORK/lost"

# RECENT_CAP bounds the walk in a repo that has never released. Such a repo has
# no release floor, and dropping it would drop a real consumer — sixteen of
# them, measured — so the range becomes its last commits instead. The number is
# a proxy for "recent authorship" and the report PRINTS the range it used, so
# nobody has to infer which question a row answers.
RECENT_CAP=50

echo "→ probing $FLEET_TOTAL repos (baseline: $BASELINE_LABEL)"
while IFS= read -r name; do
  [ -n "$name" ] || continue
  dir="$FLEET_DIR/$name"

  if [ ! -d "$dir/.git" ]; then
    printf '%s\tno local clone at %s\n' "$name" "$dir" >> "$WORK/skips"
    UNPROBED=$((UNPROBED + 1))
    continue
  fi

  # Refresh FIRST: everything below — consumership, the pin, the walk — is read
  # from the remote ref, and an unfetched remote ref answers as of the clone's
  # last visit. A discarded fetch failure is worse than no fetch: --fetch
  # removes the "clones NOT refreshed" caveat from the ✓ line, so an uncounted
  # failure makes an offline run read as the freshest possible one.
  refreshed=''
  if [ -n "$FETCH" ]; then
    if git -C "$dir" fetch --quiet --tags origin >/dev/null 2>&1; then
      refreshed=1
    else
      FETCH_FAILED=$((FETCH_FAILED + 1))
      printf '%s\tfetch failed, so this row is as stale as the clone was\n' "$name" >> "$WORK/skips"
    fi
  fi

  # Walk the REMOTE's head, not the local one. The question is what the fleet
  # looks like, and a local branch can carry unpushed work that is in no repo
  # but this disk — or sit on a topic branch, which would make the row answer
  # about a branch nobody releases from. Falling back to HEAD is allowed but
  # noted, because then the row IS about this disk.
  local_note=''
  if wh="$(git -C "$dir" symbolic-ref --quiet --short refs/remotes/origin/HEAD 2>/dev/null)"; then
    :
  elif br="$(git -C "$dir" symbolic-ref --quiet --short HEAD 2>/dev/null)" &&
       git -C "$dir" rev-parse --verify --quiet "origin/$br" >/dev/null 2>&1; then
    wh="origin/$br"
  else
    wh=HEAD
    local_note='local-HEAD'
  fi

  # A repo that does not run glyph cannot be reddened by glyph. Excluding it is
  # right; excluding it QUIETLY is not, because "not a consumer" and "I forgot to
  # look" produce the same silence. Judged at the ref the walk uses, never the
  # working tree — a clone sits at whatever checkout its last visit left.
  if ! git -C "$dir" grep -q -e "$OWNER/glyph" "$wh" -- .github/workflows .github/actions 2>/dev/null; then
    printf '%s\tno glyph pin site at %s — not a consumer\n' "$name" "$wh" >> "$WORK/skips"
    UNPROBED=$((UNPROBED + 1))
    continue
  fi

  # What is this repo ACTUALLY pinned at? The baseline is one tag for the whole
  # fleet, which is only true when the last rollout finished; a repo genuinely
  # pinned further back sees a LARGER change than any row here — the baseline it
  # would move from is older than the one being compared against. Read from the
  # remote ref, never the working tree: `git fetch` moves origin/* and leaves
  # the tree behind, so a tree read reports repos "pinned BELOW the baseline"
  # out of checkouts the fleet has long moved past (measured: 29 such repos,
  # while every fetched origin/HEAD carried the true pin and the hub's
  # glyph-pin-audit.yml, which reads the API, agreed). `sort -V`, because
  # v0.12.0 sorts lexically below v0.8.0 and `tail -1` would report the LOWER
  # pin of such a pair. Comments are filtered because every glyph reusable ships
  # a permanently stale commented caller stub (the rollout runbook's trap).
  pin="$(git -C "$dir" grep -hoE "^[^#]*$OWNER/glyph[^@]*@v[0-9]+\.[0-9]+\.[0-9]+" \
           "$wh" -- .github/workflows .github/actions 2>/dev/null |
         grep -oE 'v[0-9]+\.[0-9]+\.[0-9]+' | sort -uV | tail -1 || true)"
  if [ -n "$pin" ] && [ -n "$BASE_TAG_NAME" ] && [ "$pin" != "$BASE_TAG_NAME" ]; then
    if [ -n "$refreshed" ] && [ "$wh" != HEAD ]; then
      BEHIND_PIN=$((BEHIND_PIN + 1))
      printf '%s\tpinned at %s, not the %s baseline — its real change is larger than its row\n' \
        "$name" "$pin" "$BASE_TAG_NAME" >> "$WORK/skips"
    else
      # This run did not refresh the ref it read (or read local HEAD), so the
      # version is an observation from the clone's last fetch — never asserted.
      PIN_UNVERIFIED=$((PIN_UNVERIFIED + 1))
      printf '%s\tpin read %s at %s as of the last fetch — unverified (--fetch to assert)\n' \
        "$name" "$pin" "$wh" >> "$WORK/skips"
    fi
  fi

  # The base glyph itself reads: a tag the walked ref's history holds (DESIGN
  # §4, "The walk base is a release HEAD contains"). A tag cut on a branch $wh
  # never took would size the lint range and the budget from another history.
  tag="$(git -C "$dir" tag --merged "$wh" --sort=-v:refname 2>/dev/null | grep -E '^v?[0-9]+\.[0-9]+\.[0-9]+$' | head -1 || true)"
  if [ -n "$tag" ]; then
    rng="$tag..$wh"
  else
    # The floor is an actual COMMIT, taken from the walk, never `<ref>~N`.
    # Arithmetic on `~` is wrong twice over: `rev-list --count` counts every
    # reachable commit while `~N` walks first parents only, so any merge in the
    # history makes N overshoot the chain, and even without merges `~<count>`
    # names the root's parent. Both produce `fatal: bad revision`, which glyph
    # correctly reports as exit 4 — "no trustworthy answer" — and this script
    # would then file as an unanswered gate, blaming glyph for this script's
    # bug.
    floor="$(git -C "$dir" rev-list --abbrev-commit --max-count=$((RECENT_CAP + 1)) "$wh" 2>/dev/null | tail -1)"
    if [ -z "$floor" ] || [ "$floor" = "$(git -C "$dir" rev-parse --short "$wh" 2>/dev/null)" ]; then
      printf '%s\tno tag and no history to walk from\n' "$name" >> "$WORK/skips"
      UNPROBED=$((UNPROBED + 1))
      continue
    fi
    rng="$floor..$wh"
  fi

  CONSUMERS=$((CONSUMERS + 1))
  [ -n "$local_note" ] && LOCAL_HEAD=$((LOCAL_HEAD + 1))

  # Every probe runs in a throwaway clone detached at $wh, never in $dir. bump
  # and body take no ref — `--since-tag` walks <tag>..HEAD of the checkout —
  # and all three read glyph.toml from the working tree, so run in $dir they
  # answer about whatever branch the clone was left on, while the row says
  # $wh. Measured 2026-09-27 on pare, parked on a topic branch 1 ahead and 8
  # behind origin/HEAD: the bump walk read 63 commits there and 81 at
  # origin/HEAD. A --shared clone borrows the objects, carries every tag, and
  # writes nothing into $dir. Refs cross into it as shas: its origin/* names
  # $dir's local branches, not the remote's.
  pdir="$dir"; prng="$rng"
  wsha="$(git -C "$dir" rev-parse --verify --quiet "$wh^{commit}" 2>/dev/null || true)"
  rm -rf "$WORK/at"
  if [ -n "$wsha" ] &&
     git clone -q --shared --no-checkout "$dir" "$WORK/at" >/dev/null 2>&1 &&
     git -c core.hooksPath=/dev/null -C "$WORK/at" checkout -q --detach "$wsha" >/dev/null 2>&1; then
    pdir="$WORK/at"; prng="${rng%..*}..$wsha"
  else
    IN_PLACE=$((IN_PLACE + 1))
    local_note="${local_note:+$local_note,}in-place"
  fi

  o_lint="$(probe_lint "$BASELINE"  "$pdir" "$prng" "$WORK/lint.old.err")"
  n_lint="$(probe_lint "$CANDIDATE" "$pdir" "$prng" "$WORK/lint.new.err")"

  # The four API walks below, estimated at two requests per walked commit (its
  # pull, that pull's commits) plus the releases listing the body probe pages
  # through and the one repository read each doctor run makes. An estimate,
  # not a meter — anything it misses still names itself on a skip line. An
  # untagged history is walked whole up to the walk cap (walk.walkCap in
  # internal/walk, 200), which glyph counts without its exclude_authors
  # commits, so a longer history is estimated at the cap: an upper bound,
  # never the zero a refusal would cost.
  if [ -n "$tag" ]; then
    walked="$(git -C "$dir" rev-list --count "$tag..$wh" 2>/dev/null || echo 0)"
  else
    walked="$(git -C "$dir" rev-list --count "$wh" 2>/dev/null || echo 0)"
    [ "$walked" -le 200 ] || walked=200
  fi
  budget_for "$name" $((8 * walked + 12))

  # Ahead of the walks, so a budget they drain cannot take the settings checks'
  # answer from one side only.
  od_code="$(probe_doctor "$BASELINE"  "$pdir" "$OWNER/$name" "$WORK/doctor.old" "$WORK/doctor.old.err")"
  nd_code="$(probe_doctor "$CANDIDATE" "$pdir" "$OWNER/$name" "$WORK/doctor.new" "$WORK/doctor.new.err")"

  # The release job's own invocation, aimed at the repo it belongs to. It reads
  # the API, which is why a token is required up front rather than discovered
  # here as thirty-five identical exit 4s.
  o_bump="$(probe "$BASELINE"  "$pdir" "$WORK/bump.old.err" bump --since-tag --repo "$OWNER/$name")"
  n_bump="$(probe "$CANDIDATE" "$pdir" "$WORK/bump.new.err" bump --since-tag --repo "$OWNER/$name")"
  # The rendering surface, via the release job's own command. Same API cost
  # class as the bump probe (it runs the same walk, plus the releases listing
  # the dry run reads too).
  ob_body="$(probe_body "$BASELINE"  "$pdir" "$OWNER/$name" "$WORK/body.old" "$WORK/body.old.err")"
  nb_body="$(probe_body "$CANDIDATE" "$pdir" "$OWNER/$name" "$WORK/body.new" "$WORK/body.new.err")"
  rm -rf "$WORK/at"

  ol_code="${o_lint%%	*}"; nl_code="${n_lint%%	*}"
  ol_sig="${o_lint#*	}";  nl_sig="${n_lint#*	}"
  ob_code="${o_bump%%	*}"; nb_code="${n_bump%%	*}"
  ob_out="${o_bump#*	}";  nb_out="${n_bump#*	}"

  # Per GATE, because the two break independently and a broken one must not
  # take its neighbour's answer down with it.
  # Three cases per gate, not two. The third — the BASELINE answered and the
  # CANDIDATE cannot — is the gravest verdict this instrument can reach: the
  # release makes glyph stop computing an answer for a repo that has one today.
  # Filed as a skip, next to "no local clone", it would be routed into the list
  # of things that were never measured while CHANGED stays where it is.
  lint_cell='-'
  if [ "$ol_sig" = '?unreadable-envelope' ] && [ "$nl_sig" = '?unreadable-envelope' ]; then
    # Ahead of the three: both sides answered 3 and neither answer can be
    # read. The two placeholders are equal as strings, so filed as agreement
    # they would report no move over a finding set that may have moved. Kept
    # out of LINT_OK, so the ✓ line says its counts are floors.
    moved_lint=''
    printf '%s\tlint findings unreadable on both sides over %s — nothing was compared: %s\n' \
      "$name" "$rng" "$(whys "$WORK/lint.old.err" "$WORK/lint.new.err")" >> "$WORK/skips"
  elif answered lint "$ol_code" && answered lint "$nl_code"; then
    LINT_OK=$((LINT_OK + 1))
    # The finding SET, not the exit code. See probe_lint.
    if [ "$ol_code" != "$nl_code" ] || [ "$ol_sig" != "$nl_sig" ]; then moved_lint=1; else moved_lint=''; fi
    lint_cell="$(lintword "$ol_code" "$ol_sig") -> $(lintword "$nl_code" "$nl_sig")"
  elif answered lint "$ol_code"; then
    moved_lint=1
    LOST_ANSWER=$((LOST_ANSWER + 1))
    lint_cell="$(lintword "$ol_code" "$ol_sig") -> NO ANSWER(exit $nl_code)"
    printf '%s\tlint\t%s\n' "$name" "$(why "$WORK/lint.new.err")" >> "$WORK/lost"
  else
    moved_lint=''
    printf '%s\tlint gate unanswered over %s (baseline exit %s, candidate exit %s): %s\n' \
      "$name" "$rng" "$ol_code" "$nl_code" "$(whys "$WORK/lint.old.err" "$WORK/lint.new.err")" >> "$WORK/skips"
  fi

  bump_cell='-'
  if answered bump "$ob_code" && answered bump "$nb_code"; then
    BUMP_OK=$((BUMP_OK + 1))
    if [ "$ob_code" != "$nb_code" ] || [ "$ob_out" != "$nb_out" ]; then moved_bump=1; else moved_bump=''; fi
    bump_cell="$(verdict bump "$ob_code" "$ob_out") -> $(verdict bump "$nb_code" "$nb_out")"
  elif answered bump "$ob_code"; then
    moved_bump=1
    LOST_ANSWER=$((LOST_ANSWER + 1))
    bump_cell="$(verdict bump "$ob_code" "$ob_out") -> NO ANSWER(exit $nb_code)"
    printf '%s\tbump\t%s\n' "$name" "$(why "$WORK/bump.new.err")" >> "$WORK/lost"
  else
    moved_bump=''
    printf '%s\tbump gate unanswered over %s (baseline exit %s, candidate exit %s): %s\n' \
      "$name" "$rng" "$ob_code" "$nb_code" "$(whys "$WORK/bump.old.err" "$WORK/bump.new.err")" >> "$WORK/skips"
  fi

  # The rendering comparison, gated the way the header says: only two release
  # verdicts (0 on both sides) have bodies to compare — every other answered
  # combination is the VERDICT moving, which the bump row reports, and counting
  # it here too would bill one change twice under two names.
  # Three cases all the same, as at a gate. `release` has a road to 4 that
  # `bump --since-tag` lacks (draftplan's published floor), so the bump
  # row does not report a candidate that cannot answer here. With two cases the
  # repo whose release job the candidate turns red was listed under NOT
  # MEASURED (t-b9eg). A lost answer is not a re-render: it counts in
  # LOST_ANSWER and never in BODY_CHANGED.
  if answered body "$ob_body" && answered body "$nb_body"; then
    BODY_OK=$((BODY_OK + 1))
    if [ "$ob_body" -eq 0 ] && [ "$nb_body" -eq 0 ] && ! cmp -s "$WORK/body.old" "$WORK/body.new"; then
      BODY_CHANGED=$((BODY_CHANGED + 1))
      delta="$(diff "$WORK/body.old" "$WORK/body.new" | grep -c '^[<>]' | tr -d ' ')"
      printf '%s\t%s\t%s line(s) differ\t%s\n' \
        "$name" "$rng" "$delta" "$local_note" >> "$WORK/body_rows"
    fi
  elif answered body "$ob_body"; then
    LOST_ANSWER=$((LOST_ANSWER + 1))
    printf '%s\tbody\texit %s where the baseline exited %s: %s\n' \
      "$name" "$nb_body" "$ob_body" "$(why "$WORK/body.new.err")" >> "$WORK/lost"
  else
    printf '%s\tbody gate unanswered over %s (baseline exit %s, candidate exit %s): %s\n' \
      "$name" "$rng" "$ob_body" "$nb_body" "$(whys "$WORK/body.old.err" "$WORK/body.new.err")" >> "$WORK/skips"
  fi

  # Same three cases as a gate, and the same gravest one: a report the baseline
  # wrote and the candidate cannot. The sentence rides ahead of the note in a
  # row because it is never empty: `read` folds an empty tab-separated field
  # into its neighbour.
  if doctor_answered "$od_code" "$WORK/doctor.old" && doctor_answered "$nd_code" "$WORK/doctor.new"; then
    DOCTOR_OK=$((DOCTOR_OK + 1))
    doctor_diff "$WORK/doctor.old" "$WORK/doctor.new" > "$WORK/doctor.diff"
    blind="$(awk -F'\t' '$1 == "blind" { printf "%s%s", sep, $2; sep = ", "; c++ } END { if (c) printf "\t%d", c }' "$WORK/doctor.diff")"
    if [ -n "$blind" ]; then
      DOCTOR_BLIND=$((DOCTOR_BLIND + ${blind##*	}))
      printf '%s\tdoctor could not run %s under either binary — not compared\n' "$name" "${blind%	*}" >> "$WORK/skips"
    fi
    moved_doctor=''
    while IFS='	' read -r kind check was now says; do
      [ "$kind" = move ] || continue
      moved_doctor=1
      printf '%s\t%s\t%s -> %s\t%s\t%s\n' "$name" "$check" "$was" "$now" "$says" "$local_note" >> "$WORK/doctor_rows"
    done < "$WORK/doctor.diff"
    [ -z "$moved_doctor" ] || DOCTOR_CHANGED=$((DOCTOR_CHANGED + 1))
  elif doctor_answered "$od_code" "$WORK/doctor.old"; then
    DOCTOR_CHANGED=$((DOCTOR_CHANGED + 1))
    LOST_ANSWER=$((LOST_ANSWER + 1))
    lost_why="$(doctor_why "$nd_code" "$WORK/doctor.new" "$WORK/doctor.new.err")"
    printf '%s\t%s\t%s -> %s\t%s\t%s\n' "$name" '(the whole report)' "exit $od_code" "NO ANSWER(exit $nd_code)" \
      "candidate: $lost_why" "$local_note" >> "$WORK/doctor_rows"
    printf '%s\tdoctor\t%s\n' "$name" "$lost_why" >> "$WORK/lost"
  else
    printf '%s\tdoctor unanswered (baseline exit %s, candidate exit %s): baseline: %s | candidate: %s\n' \
      "$name" "$od_code" "$nd_code" \
      "$(doctor_why "$od_code" "$WORK/doctor.old" "$WORK/doctor.old.err")" \
      "$(doctor_why "$nd_code" "$WORK/doctor.new" "$WORK/doctor.new.err")" >> "$WORK/skips"
  fi

  moved=''
  [ -n "$moved_lint" ] && moved="lint"
  [ -n "$moved_bump" ] && moved="${moved:+$moved+}bump"
  [ -z "$moved" ] && continue

  CHANGED=$((CHANGED + 1))
  printf '%s\t%s\t%s\t%s\t%s\t%s\n' \
    "$name" "$moved" "$rng" "$lint_cell" "$bump_cell" \
    "$local_note" >> "$WORK/rows"
done < "$WORK/fleet.txt"

# ─── Report ──────────────────────────────────────────────────────────────────
echo
if [ "$CHANGED" -gt 0 ]; then
  echo "REPOS WHOSE VERDICT MOVES"
  printf '  %-18s %-9s %-22s %-22s %-24s %s\n' REPO GATE RANGE LINT BUMP NOTE
  while IFS='	' read -r name moved rng lint bump note; do
    printf '  %-18s %-9s %-22s %-22s %-24s %s\n' "$name" "$moved" "$rng" "$lint" "$bump" "$note"
  done < "$WORK/rows"
  echo
  echo "  lint moves are a PREDICTION: CI lints a pull request's own commits, so"
  echo "  nothing already merged is re-judged and no existing run turns red. It"
  echo "  says the habit that wrote those commits is still live in that repo."
  echo "  bump moves are RETROACTIVE: that repo's next release cuts a different"
  echo "  version than it would today, having changed nothing itself."
  echo
fi

if [ "$BODY_CHANGED" -gt 0 ]; then
  echo "RENDERED BODIES THAT MOVE — same verdict, different bytes published"
  printf '  %-18s %-22s %-20s %s\n' REPO RANGE BODY NOTE
  while IFS='	' read -r name rng delta note; do
    printf '  %-18s %-22s %-20s %s\n' "$name" "$rng" "$delta" "$note"
  done < "$WORK/body_rows"
  echo
  echo "  body moves are RETROACTIVE the way bump's are: that repo's next release"
  echo "  publishes a different body, having changed nothing itself. They are NOT"
  echo "  in the changed count — a re-rendered body is not a changed verdict."
  echo
fi

if [ "$DOCTOR_CHANGED" -gt 0 ]; then
  echo "DOCTOR CHECKS THAT MOVE — what \`glyph doctor\` reports in that repo"
  printf '  %-18s %-28s %-34s %s\n' REPO CHECK 'BASELINE -> CANDIDATE' NOTE
  while IFS='	' read -r name check move says note; do
    printf '  %-18s %-28s %-34s %s\n' "$name" "$check" "$move" "$note"
    printf '  %-18s %s\n' '' "$says"
  done < "$WORK/doctor_rows"
  echo
  echo "  doctor moves redden NO run: no workflow or action glyph ships runs it."
  echo "  They change what the next \`glyph doctor\` in that repo tells its reader"
  echo "  to fix, and the line under each row is the sentence it will read. A"
  echo "  move to \`unknown\` is a check that could not run: read its sentence"
  echo "  before blaming the candidate — an API that did not answer one binary"
  echo "  is not a regression. A number in parentheses counts the check's detail"
  echo "  lines, and \`absent\` is a check that binary does not have. They are"
  echo "  NOT in the changed count."
  echo
fi

# After every table, because any of them can hold a lost answer: a doctor
# report can be lost while no verdict moves.
if [ "$LOST_ANSWER" -gt 0 ]; then
  echo "!! $LOST_ANSWER probe(s) show NO ANSWER under the candidate where the baseline had one."
  echo "   That is not a changed answer, it is a LOST one: the release makes glyph stop"
  echo "   computing a result for a repo that has one today. Read those rows first —"
  echo "   the candidate's own reason for each (a spent API budget is not a regression):"
  while IFS='	' read -r name gate reason; do
    printf '   %-18s %-6s %s\n' "$name" "$gate" "$reason"
  done < "$WORK/lost"
  echo
fi

if [ -s "$WORK/skips" ]; then
  echo "NOT MEASURED — each with its reason"
  while IFS='	' read -r name why; do
    printf '  %-18s %s\n' "$name" "$why"
  done < "$WORK/skips"
  echo
fi

# The ✓ line carries every weakening of the claim, because the ✓ line is what
# gets read — the same stance scripts/check.sh takes with ALLOW_DIRTY and the
# golangci-lint skew.
# A run that probed nothing is not a run that found nothing: without this check,
# a run with no clones on disk prints a ✓, a flat "0 would change" and exit 0
# over a fleet it measured none of — the exact vacuous green everything else
# here refuses.
if [ "$CONSUMERS" -eq 0 ]; then
  echo "✗ none of the $FLEET_TOTAL fleet repos could be probed ($UNPROBED skipped, each listed above)." >&2
  echo "  \"0 would change\" over a fleet nothing was measured of is not a result." >&2
  exit 1
fi

NOTE=''
if [ -z "$FETCH" ]; then
  NOTE="$NOTE — clones NOT refreshed, so this is the fleet as of each clone's last fetch (--fetch)"
elif [ "$FETCH_FAILED" -gt 0 ]; then
  NOTE="$NOTE — $FETCH_FAILED fetch(es) FAILED, so those rows are as stale as their clone"
fi
[ "$UNPROBED" -gt 0 ] && NOTE="$NOTE — $UNPROBED of $FLEET_TOTAL never probed"
[ "$LOCAL_HEAD" -gt 0 ] && NOTE="$NOTE — $LOCAL_HEAD repo(s) walked at local HEAD (no remote-tracking ref)"
[ "$IN_PLACE" -gt 0 ] && NOTE="$NOTE — $IN_PLACE repo(s) probed in their own checkout (no clone at the walked ref), so bump/body, doctor and the config read may describe another branch, and doctor's hook checks that checkout's hooks"
[ "$BEHIND_PIN" -gt 0 ] && NOTE="$NOTE — $BEHIND_PIN repo(s) pinned BELOW the baseline, so their real change exceeds their row"
[ "$PIN_UNVERIFIED" -gt 0 ] && NOTE="$NOTE — $PIN_UNVERIFIED repo(s) showed a non-baseline pin at last fetch (unverified; --fetch to assert)"
[ "$LOST_ANSWER" -gt 0 ] && NOTE="$NOTE — $LOST_ANSWER probe(s) LOST their answer under the candidate"
[ "$DOCTOR_BLIND" -gt 0 ] && NOTE="$NOTE — $DOCTOR_BLIND doctor check(s) could not run under either binary, so nothing was compared for them"
if [ "$LINT_OK" -lt "$CONSUMERS" ] || [ "$BUMP_OK" -lt "$CONSUMERS" ] || [ "$BODY_OK" -lt "$CONSUMERS" ] || [ "$DOCTOR_OK" -lt "$CONSUMERS" ]; then
  NOTE="$NOTE — probes unanswered (lint $LINT_OK/$CONSUMERS, bump $BUMP_OK/$CONSUMERS, body $BODY_OK/$CONSUMERS, doctor $DOCTOR_OK/$CONSUMERS)"
fi
case "$NOTE" in *?*) NOTE="$NOTE — so the counts are FLOORS" ;; esac
# "N/35 consume glyph and were probed" asserted a fact about the FLEET — that the
# other 33 do not consume glyph — when the real reduction was "I do not have 33 of
# the clones". Say what was probed and leave the reasons to the list above.
# The three counts stay three: a re-rendered body is not a changed verdict and
# neither is a moved diagnosis, so summing them would launder both into the
# number a tag is cut on.
# Waiting for the API budget is not a weakening of the claim — every probe after
# it ran with budget — so it is said here and not in the ✓ line's caveats.
[ "$WAITED_S" -eq 0 ] || echo "→ waited $(( (WAITED_S + 59) / 60 )) min in all for the GitHub API budget to reset"
echo "✓ preflight: probed $CONSUMERS of $FLEET_TOTAL fleet repos; $CHANGED verdict(s) would change, $BODY_CHANGED body(ies) would re-render, $DOCTOR_CHANGED doctor report(s) would move — baseline $BASELINE_LABEL$NOTE"
