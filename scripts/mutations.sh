#!/bin/sh
# mutations.sh — the mutation ledger gate: does this suite BITE?
#
# Coverage answers "was this line executed", which is not the question. A line
# can be executed by every test in the tree and still have nobody assert its
# result: delete the guard, and the suite stays green. That is not hypothetical
# here — `gitsource.IsShallow` returning a constant, `IsAncestor` returning a
# constant and `Have` claiming every sha were all measured surviving the whole
# suite at 52236c5, on the three paths the fleet is most likely to hit.
#
# So this gate asks the inverse question, per named decision: break the decision
# on purpose and require the tests the ledger NAMES to fail. A row that stops
# failing is a test that stopped biting, and it says so before the release does.
#
# The ledger is testdata/mutations/ledger.tsv (tab-separated, `#` comments):
#
#   patch <TAB> package <TAB> tests <TAB> why this decision is worth a row
#
# Every row is checked in BOTH directions, because half a check is what lets a
# ledger rot green:
#
#   - the named tests must PASS on the unmutated tree (a test that fails, is
#     misspelled, or does not exist would otherwise "kill" every mutation and
#     the whole ledger would be vacuous — the failure mode a hand-picked
#     non-vacuity canary only samples, done here for every row);
#   - the patch must APPLY and the mutated tree must COMPILE, the row's test
#     binary included (`go build ./...` reads no _test.go). A patch that no
#     longer applies means the code moved and the row now pins nothing; a
#     mutation that does not build "fails" the tests for the compiler's reasons,
#     not the suite's, which is the exact trap that made an earlier by-hand
#     measurement of this repo read as a kill (Go rejects an unused variable, so
#     deleting a guard's only use of one does not compile).
#
# The final line reconciles the other direction too: every *.patch on disk must
# have a row. A row that loses its patch fails on its own; a patch that loses its
# row runs nowhere, and without this nothing would say so.
#
# Nothing runs in the working tree: each row is applied to a private snapshot of
# it (tracked + untracked-not-ignored, so a test you have not committed yet is
# measured). Interrupting this script cannot leave a mutation behind.
#
# Rows are independent — each gets a private copy of the snapshot — so they run
# MUTATIONS_JOBS at a time (default: the online CPU count), and so do the
# baselines. A baseline stays ONE TEST PER RUN on purpose: a test that passes
# only after another has run would pass a batched baseline and then fail alone
# under the mutation, a kill the suite never earned. The report is replayed in
# ledger order, so it reads the same at any width.
#
# It still gets its own CI job rather than riding the unit-test one, because a
# red here means something different from a failing test: the tests passed, and
# that is the problem.
set -eu
cd "$(dirname "$0")/.."

LEDGER=testdata/mutations/ledger.tsv
ROOT=$(pwd)

if [ ! -f "$LEDGER" ]; then
  echo "mutations: no ledger at $LEDGER" >&2
  exit 1
fi

# One optional argument filters rows by substring, for the edit/measure loop:
#   scripts/mutations.sh footprint
FILTER=${1:-}

JOBS=${MUTATIONS_JOBS:-$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 4)}
case "$JOBS" in
  '' | *[!0-9]* | 0)
    echo "mutations: MUTATIONS_JOBS must be a positive integer, got '$JOBS'" >&2
    exit 2
    ;;
esac

# MUTATIONS_SHARD=<k>/<n> measures the rows at ledger positions p with
# (p - 1) mod n == k - 1, so CI can split the ledger across n runners; unset or
# empty is the whole ledger. Interleaved, never contiguous ranges: rows are
# appended at the end, so a range would grow only the last shard. The orphan
# reconciliation below stays whole-ledger in every shard.
SHARD=${MUTATIONS_SHARD:-}
SHARD_K=1
SHARD_N=1
case "$SHARD" in
  '') ;;
  *[!0-9/]* | */*/* | 0*/* | */0*) SHARD_N=0 ;;
  [0-9]*/[0-9]*)
    SHARD_K=${SHARD%/*}
    SHARD_N=${SHARD#*/}
    [ "$SHARD_K" -le "$SHARD_N" ] || SHARD_N=0
    ;;
  *) SHARD_N=0 ;;
esac
if [ "$SHARD_N" -eq 0 ]; then
  echo "mutations: MUTATIONS_SHARD must be <k>/<n> with integers 1 <= k <= n, got '$SHARD'" >&2
  exit 2
fi

# MUTATIONS_SINCE=<rev> measures only the rows this tree has touched since it left
# <rev>: the changes run from the fork point, so what <rev> gained after it is not
# among them, and they take in the commits, the index, the working tree and the
# untracked files the snapshot takes. A row is touched when they reach
#   - its line in the ledger (a row added, or edited),
#   - its patch,
#   - a file its patch mutates (the patch may not apply any more), or
#   - a file under its package's directory (its tests, or what they test), unless
#     it is a Go file whose comments and blank lines alone changed
#     (scripts/lib/commentonly).
# The exception costs no verdict: the compiler makes the same code of such a file,
# the row's patch mutates another one, and no ledger test reads the comments of its own
# package. Measured 2026-12-29: with every comment and blank line taken out of each
# row's package, save in the files its patch mutates, all 1045 rows still bit. Without
# the exception, one edited comment had check.sh measure 221 rows (2026-12-28).
# A row whose package only IMPORTS what changed is not touched: its verdict can
# still move, and a run of the whole ledger is what finds that — CI's shards, on
# every pull request. The same run finds a test that comes to read its package's
# comments. Touching no row is a green over none, and the orphan reconciliation below
# still runs. Unset or empty is every row.
SINCE=${MUTATIONS_SINCE:-}
SINCE_BASE=''
if [ -n "$SINCE" ] && ! SINCE_BASE=$(git merge-base "$SINCE" HEAD 2>/dev/null); then
  echo "mutations: MUTATIONS_SINCE must name a commit HEAD shares history with, got '$SINCE'" >&2
  exit 2
fi

TMP=$(mktemp -d "${TMPDIR:-/tmp}/mutations.XXXXXX")
PIDS=''
cleanup() {
  # shellcheck disable=SC2086 # PIDS is a space-separated list
  [ -z "$PIDS" ] || kill $PIDS 2>/dev/null || true
  rm -rf "$TMP"
}
# An interrupted run must not be able to print a verdict: a trap that deletes
# the snapshot and RETURNS fails every remaining row for the script's own
# reasons, and the last line calls a healthy branch ✗. The re-raise is
# scripts/lib/trap.sh's.
# shellcheck source=scripts/lib/trap.sh
. ./scripts/lib/trap.sh
reraise_on_signals cleanup

# snapshot copies the WORKING TREE (not HEAD) so a test being written right now
# is what gets measured. Untracked-but-not-ignored files are included for the
# same reason; ignored ones (bin/, caches) are not, so the copy stays small.
#
# Each stage writes a file for the next: this is sh, so a pipeline answers with its
# last stage alone, and a `git ls-files` failure would leave an empty snapshot whose
# every row blames the ledger for a missing test. --cached still lists a tracked
# file deleted and not staged, which is not in the working tree and which tar cannot
# stat, so the listing is cut down to what is there.
snapshot() {
  mkdir -p "$1"
  # shellcheck disable=SC2016 # the inner sh expands $f
  if ! git ls-files -z --cached --others --exclude-standard >"$TMP/tree.all" ||
    ! xargs -0 sh -c 'for f do [ ! -e "$f" ] && [ ! -L "$f" ] || printf "%s\0" "$f"; done' sh <"$TMP/tree.all" >"$TMP/tree.list" ||
    ! tar --null -T "$TMP/tree.list" -cf "$TMP/tree.tar" ||
    ! tar -xf "$TMP/tree.tar" -C "$1"; then
    echo "mutations: cannot snapshot the working tree, so no row can be measured (the errors above say why)" >&2
    exit 1
  fi
  rm -f "$TMP/tree.tar"
}

echo "→ snapshotting the working tree"
snapshot "$TMP/clean"
mkdir "$TMP/list" "$TMP/b" "$TMP/out"

# The rows this run measures, numbered by their position in the whole ledger so
# a filtered run prints the same [n] as a full one.
ROWS=$TMP/rows
: >"$ROWS"
n=0
while IFS='	' read -r patch pkg tests why || [ -n "${patch:-}" ]; do
  case "$patch" in '' | '#'*) continue ;; esac
  n=$((n + 1))
  [ $(((n - 1) % SHARD_N)) -eq $((SHARD_K - 1)) ] || continue
  if [ -n "$FILTER" ]; then
    case "$patch$pkg$tests$why" in *"$FILTER"*) ;; *) continue ;; esac
  fi
  printf '%s\t%s\t%s\t%s\t%s\n' "$n" "$patch" "$pkg" "$tests" "$why" >>"$ROWS"
done <"$LEDGER"
LEDGER_ROWS=$n

if [ ! -s "$ROWS" ]; then
  if [ -n "$SHARD" ] && [ -n "$FILTER" ]; then
    echo "mutations: the filter '$FILTER' matched no ledger row in shard $SHARD" >&2
  elif [ -n "$SHARD" ]; then
    echo "mutations: shard $SHARD matched no ledger row" >&2
  else
    echo "mutations: the filter '$FILTER' matched no ledger row" >&2
  fi
  exit 1
fi

# The rows MUTATIONS_SINCE leaves. Each patch's files are read off its headers,
# the `--- a/<path>` and `+++ b/<path>` lines between a `diff --git` line and the
# hunk after it: the paths `git apply` patches, without a git per patch.
if [ -n "$SINCE" ]; then
  mkdir "$TMP/since"
  if ! git -c core.quotePath=false diff --no-renames --name-only "$SINCE_BASE" -- >"$TMP/touched" ||
    ! git -c core.quotePath=false ls-files --others --exclude-standard >>"$TMP/touched" ||
    ! git archive -o "$TMP/since.tar" "$SINCE_BASE" ||
    ! tar -xf "$TMP/since.tar" -C "$TMP/since" ||
    ! sed -n '/\.go$/p' "$TMP/touched" >"$TMP/touched.go" ||
    ! go run ./scripts/lib/commentonly "$TMP/since" "$TMP/clean" <"$TMP/touched.go" >"$TMP/commentonly"; then
    echo "mutations: cannot read what changed since $SINCE, so no row can be chosen (the errors above say why)" >&2
    exit 1
  fi
  # No ledger at the fork point leaves every row a new one.
  git show "$SINCE_BASE:$LEDGER" >"$TMP/ledger.since" 2>/dev/null || : >"$TMP/ledger.since"
  find testdata/mutations -name '*.patch' -exec awk '
    FNR == 1 || /^diff --git / { head = 1 }
    /^@@ / { head = 0 }
    head && (/^--- / || /^\+\+\+ /) && $2 != "/dev/null" {
      path = substr($0, 5)
      sub(/\t.*$/, "", path)
      sub(/^[^\/]*\//, "", path)
      patch = FILENAME
      sub(/^.*\//, "", patch)
      print patch "\t" path
    }
  ' {} + >"$TMP/mutates"
  awk -F'\t' -v touched="$TMP/touched" -v commentonly="$TMP/commentonly" -v since="$TMP/ledger.since" -v mutates="$TMP/mutates" '
    BEGIN {
      while ((getline line < commentonly) > 0) same[line] = 1
      while ((getline line < touched) > 0) {
        paths[line] = 1
        if (line in same) continue
        dirs["."] = 1
        while (sub(/\/[^\/]*$/, "", line)) dirs[line] = 1
      }
      while ((getline line < since) > 0) known[line] = 1
      while ((getline line < mutates) > 0) {
        split(line, f, "\t")
        if (f[2] in paths) reached[f[1]] = 1
      }
    }
    {
      row = $0
      sub(/^[0-9]+\t/, "", row)
      dir = $3
      sub(/^\.\//, "", dir)
      if (!(row in known) || ("testdata/mutations/" $2) in paths || $2 in reached || dir in dirs) print
    }
  ' "$ROWS" >"$TMP/rows.touched"
  mv "$TMP/rows.touched" "$ROWS"
  echo "→ $(wc -l <"$ROWS" | tr -d ' ') of the ledger's $LEDGER_ROWS rows touched since $SINCE"
fi

# Baselines are per (package, test) and shared across rows: the same test often
# guards more than one decision, and re-running it per row is the slowest thing
# this script could do for no added assurance. KEYS numbers each pair once.
KEYS=$TMP/keys
while IFS='	' read -r n patch pkg tests why; do
  [ -f "testdata/mutations/$patch" ] || continue
  for t in $tests; do
    printf '%s\t%s\n' "$pkg" "$t"
  done
done <"$ROWS" | sort -u | awk '{ print NR "\t" $0 }' >"$KEYS"

key_of() { # key_of <pkg> <test>
  awk -F'\t' -v p="$1" -v t="$2" '$2 == p && $3 == t { print $1; exit }' "$KEYS"
}

listfile() { # listfile <pkg> — where that package's test names are kept
  printf '%s/list/%s' "$TMP" "$(printf '%s' "$1" | tr '/' '_')"
}

# reap waits for everything started since the last reap. `wait` returns as soon
# as a trapped signal arrives, which is what lets an interrupt stop the run
# between rows rather than after the one in flight.
running=0
reap() {
  wait
  PIDS=''
  running=0
}
throttle() { # throttle <pid> — call after each `&`
  PIDS="$PIDS $1"
  running=$((running + 1))
  if [ "$running" -ge "$JOBS" ]; then
    reap
  fi
}

# list_tests leaves <pkg>'s test names in its listfile, or go's refusal in a .err
# beside it: a listing that failed names no test, and reading it as an empty one
# blames the ledger for a package that does not build.
list_tests() { # list_tests <pkg>
  list=$(listfile "$1")
  (cd "$TMP/clean" && go test -list '.*' "$1" >"$list" 2>&1) || mv "$list" "$list.err"
}

cut -f2 "$KEYS" | sort -u >"$TMP/pkgs"
while IFS= read -r pkg; do
  list_tests "$pkg" </dev/null &
  throttle $!
done <"$TMP/pkgs"
reap

# baseline leaves $TMP/b/<key>.err holding the refusal a row naming this test
# prints, and no such file when the test exists and passes on the unmutated tree.
baseline() { # baseline <key> <pkg> <test>
  list=$(listfile "$2")
  if [ -f "$list.err" ]; then
    {
      echo "  ✗ go test -list cannot read $2 on the unmutated tree, so this row cannot be judged:"
      sed 's/^/    /' "$list.err"
    } >"$TMP/b/$1.err"
    return 0
  fi
  if ! grep -qxF "$3" "$list"; then
    {
      echo "  ✗ $2 has no test named $3 — the ledger names a test that does not exist"
      echo "    (a -run pattern matching nothing EXITS 0, so this row would pin nothing)"
    } >"$TMP/b/$1.err"
    return 0
  fi
  if ! (cd "$TMP/clean" && go test -count=1 -run "^$3\$" "$2" >"$TMP/b/$1.log" 2>&1); then
    {
      echo "  ✗ $3 already FAILS on the unmutated tree — fix that first; until then the row is vacuous"
      sed 's/^/    /' "$TMP/b/$1.log"
    } >"$TMP/b/$1.err"
  fi
}

echo "→ baselining $(wc -l <"$KEYS" | tr -d ' ') test(s) on the unmutated tree, $JOBS at a time"
while IFS='	' read -r key pkg t; do
  baseline "$key" "$pkg" "$t" </dev/null &
  throttle $!
done <"$KEYS"
reap

# row measures one ledger row. Its stdout and stderr are files the main loop
# replays in ledger order; its tally goes to $TMP/out/<n>.res as "<kills> <bad>".
row() { # row <n> <patch> <pkg> <tests> <why>
  res=$TMP/out/$1.res
  printf '\n→ [%s] %s\n  %s\n' "$1" "$2" "$5"

  if [ ! -f "testdata/mutations/$2" ]; then
    echo "  ✗ no such patch: testdata/mutations/$2" >&2
    echo "0 1" >"$res"
    return 0
  fi

  ok=yes
  for t in $4; do
    key=$(key_of "$3" "$t")
    if [ -z "$key" ]; then
      echo "  ✗ $3 $t was never baselined — refusing to count a kill nothing vouches for" >&2
      ok=no
    elif [ -f "$TMP/b/$key.err" ]; then
      cat "$TMP/b/$key.err" >&2
      ok=no
    fi
  done
  if [ "$ok" = no ]; then
    echo "0 1" >"$res"
    return 0
  fi

  mdir=$TMP/mut-$1
  cp -R "$TMP/clean" "$mdir"
  if ! (cd "$mdir" && git apply --whitespace=nowarn "$ROOT/testdata/mutations/$2" 2>"$mdir.log"); then
    echo "  ✗ the patch no longer applies — the code it mutates moved, so this row now pins NOTHING." >&2
    echo "    Re-derive the mutation against the current tree; do not delete the row." >&2
    sed 's/^/    /' "$mdir.log" >&2
    rm -rf "$mdir" "$mdir.log"
    echo "0 1" >"$res"
    return 0
  fi
  if ! (cd "$mdir" && go build ./... >"$mdir.log" 2>&1 && go test -run '^$' "$3" >>"$mdir.log" 2>&1); then
    echo "  ✗ the mutated tree does not COMPILE, so a failing test would prove nothing about the suite." >&2
    echo "    Rewrite the mutation so it builds (Go rejects an unused variable — a deleted" >&2
    echo "    guard often needs a \`_ = x\` to keep its inputs used)." >&2
    sed 's/^/    /' "$mdir.log" >&2
    rm -rf "$mdir" "$mdir.log"
    echo "0 1" >"$res"
    return 0
  fi

  survived=0
  for t in $4; do
    if (cd "$mdir" && go test -count=1 -run "^$t\$" "$3" >"$mdir.log" 2>&1); then
      echo "  ✗ MUTATION SURVIVED: $3 $t still passes with the decision broken." >&2
      echo "    Either the test does not assert what the row claims, or the decision moved." >&2
      survived=$((survived + 1))
    else
      echo "  ✓ killed by $3 $t"
    fi
  done
  rm -rf "$mdir" "$mdir.log"
  if [ "$survived" -eq 0 ]; then
    echo "1 0" >"$res"
  else
    echo "0 $survived" >"$res"
  fi
}

rows=0
kills=0
bad=0
batch=''

# replay prints the rows of the batch that just finished, in ledger order, and
# adds up their tallies. A row with no tally was killed mid-flight: counted as
# bad, so a run that lost a worker cannot read as green.
replay() {
  reap
  for i in $batch; do
    cat "$TMP/out/$i.out"
    cat "$TMP/out/$i.err" >&2
    if [ -f "$TMP/out/$i.res" ]; then
      read -r k b <"$TMP/out/$i.res"
      kills=$((kills + k))
      bad=$((bad + b))
    else
      echo "  ✗ row [$i] produced no result — its worker died" >&2
      bad=$((bad + 1))
    fi
  done
  batch=''
}

while IFS='	' read -r n patch pkg tests why; do
  rows=$((rows + 1))
  row "$n" "$patch" "$pkg" "$tests" "$why" >"$TMP/out/$n.out" 2>"$TMP/out/$n.err" </dev/null &
  PIDS="$PIDS $!"
  batch="$batch $n"
  running=$((running + 1))
  if [ "$running" -ge "$JOBS" ]; then
    replay
  fi
done <"$ROWS"
replay

for p in testdata/mutations/*.patch; do
  [ ! -e "$p" ] || basename "$p"
done | LC_ALL=C sort -u >"$TMP/on-disk"
awk -F'\t' '$1 != "" && $1 !~ /^#/ { print $1 }' "$LEDGER" | LC_ALL=C sort -u >"$TMP/in-ledger"
LC_ALL=C comm -23 "$TMP/on-disk" "$TMP/in-ledger" >"$TMP/orphans"
patches=$(wc -l <"$TMP/on-disk" | tr -d ' ')
orphans=$(wc -l <"$TMP/orphans" | tr -d ' ')
sed 's/^/  ✗ no ledger row names /' "$TMP/orphans" >&2

echo
# A shard's green is a claim about its rows alone, so its line says which.
scope=''
[ -z "$SHARD" ] || scope=" in shard $SHARD"
tally="$kills/$rows ledger rows bite$scope, $((patches - orphans))/$patches patches on a row"
# So is a MUTATIONS_SINCE run's; scripts/check.sh carries this clause into its own
# final line.
[ -z "$SINCE" ] || tally="$tally — $rows of the ledger's $LEDGER_ROWS rows, the ones touched since $SINCE"
if [ "$bad" -ne 0 ] || [ "$orphans" -ne 0 ]; then
  echo "✗ $tally — $bad row(s) and $orphans patch(es) above need a look" >&2
  exit 1
fi
echo "✓ $tally"
