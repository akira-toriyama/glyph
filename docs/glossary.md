# glyph — glossary

The vocabulary glyph's code, its doc comments and its task bodies use as terms of
art. It exists to stop the user and Claude Code from meaning two different things
by one word: most of the entries below are pairs that are easy to collapse and
expensive to collapse (*merge point* vs *merge commit*, *residual* vs *stale*
draft, *fail* vs *unknown*, *neutralize* vs *fence*), and the
**distinction is the content** — an entry that only restated the name would be
worth nothing.

**Ordering: grouped by area, not alphabetical.** Almost every term here is only
meaningful in relation to its neighbours — *merge point → canonical commit →
footprint → landed → covered → lost* is one chain, and alphabetical order would
shred it into six unrelated stubs. Each term appears in **bold** exactly once, so
Ctrl-F on the word is as good as an index.

Each entry ends with where it lives: a file and a *symbol*, never a line number
(line numbers rot; this file was written at `d0ec9a7`). Cited paths are from the
repository root; the two documents it links, [`DESIGN.md`](DESIGN.md) and
[`commit-convention.md`](commit-convention.md), are its neighbours in `docs/`.
Where an entry quotes a figure or an observed render
("14 of them are deleted", "GitHub links that"), it is the measurement **recorded
in the tree** at that symbol, as the doc comment marks it — not one re-run
while writing this glossary. The renderer probes carry the measurement that
made them — a date, a task id or a commit — beside the code they pin, and are
worth re-running before changing a rule.

Maintaining it: a term is added or renamed in the **same PR** as the code change
that introduces or renames it, and when a cited symbol disappears its entry goes
with it. A glossary that documents a name the tree no longer has is worse than a
missing entry, because it is the one place a reader trusts not to be stale.

**Contents**

1. [The release walk](#1-the-release-walk) — walk, walk base, step base, auto, below:, range, fold, participate, merge point, merge commit, canonical commit, footprint, landed, stand aside, covered pull, lost pull, expansion, provenance, fallback path, API lag, shallow checkout, truncated listing, read-ahead, batch, incomplete walk, Facts, dropped, shortfall, wedge, wedge escape, package, root package, line, bare line, locked line, free line, attribution, carrier, shared-only, withheld refusal, governing commit
2. [Verdicts and the rolling draft](#2-verdicts-and-the-rolling-draft) — verdict, level, source, reason, target, action, rolling draft, glyph-managed draft, hand region, compare link, residual draft, stale draft, residue, published floor, pending, incomplete banner
3. [Convention and lint](#3-convention-and-lint) — pattern, title mark, unlandable, dictionary, sigil, promote, 0.x clamp, bump lattice, section, excluded author, cleanup, cleanup mode, edited, cut line
4. [The render boundary](#4-the-render-boundary) — inline context, phantom span, neutralize, fence, flatten, line builder, pipe escape, over-escaping is the safe direction
5. [Repository preconditions (`doctor`)](#5-repository-preconditions-doctor) — check, check id, pass/fail/advice/unknown, release-tag pin
6. [Exit codes and streams](#6-exit-codes-and-streams) — gate code, soft no-release, annotation, error envelope, stream contract
7. [Fleet distribution](#7-fleet-distribution) — fleet, reusable workflow, composite action, distribution layer, dist-gate, merge preview, sticky comment

---

## 1. The release walk

The `--since-tag` machinery: the third input source, and the only one that
combines local git with the API.
[DESIGN §4](DESIGN.md#4-squash-safe-mechanism--release-time-re-read-stateless)
is its long form.

**walk** — the release-time re-read: read `BASE..HEAD` from *local* git, resolve
each commit to the merged pull request it is the merge point of, and expand that
pull into its individual (pre-squash) commits. Nothing is persisted, so a release
is idempotent and self-healing. Distinguish from the other two input sources,
which are not walks in this sense: `--range` classifies commit *messages* out of
git and never calls the API, and `--pr` reads one pull request's commits over the
API, then reads back out of local git the pulls merged between the listing's
fork and `HEAD` to drop what another pull landed (DESIGN §4, "`--pr` reads a
pull's listing through the walk's read-back") — it has no range of its own. "Exactly one of the three" is `bump` and
`notes` only — they are the two commands that carry all three flags and mark them
mutually exclusive. `release` has just the walk (bare `release` walks from the
highest parseable version tag HEAD contains, so no flag is required at all), and `preview` takes
`--pr`, which it marks required. `internal/walk/expand.go: walkSince`,
`internal/cli/range.go: logRange`, `internal/cli/pr.go:
pullInput`, `internal/cli/flags.go: markInputSourceFlags` (used by
`internal/cli/cmd_bump.go` and `internal/cli/cmd_notes.go` alone)

**walk base** — the tag the walked range starts at. Distinguish from the **step
base** (also *version base*): the version the bump steps *from*. They are
deliberately returned by one resolution of one tag, because naming a tag names
the release being redone — stepping from a different, higher tag would version a
verdict computed over another range. An explicit tag that is not a version still
walks but names no step base, and the bump then falls back to the highest parseable
version tag HEAD contains. The published floor is the opposite set — every published release
on the line, from the releases listing (DESIGN §4).
`internal/walk/base.go: sinceTagRange`, `internal/cli/cmd_bump.go:
currentVersion`

**auto** — what a bare `--since-tag` (no value) resolves to: the highest
*parseable* version tag HEAD's history holds (`git tag --merged HEAD`; a shallow
checkout, which cannot say, reads every tag). Distinguish from the highest tag
the clone carries: a tag cut later on a descendant, or on a maintenance or side
branch, is another history's release, and on an unmerged topic branch it is the
base branch's release, which the branch has yet to follow — so a topic branch
answers as of its fork point (t-n5tw). Distinguish also from "git's first tag":
every tag is parsed and compared **as a version**, because `--sort=-v:refname` is
a refname sort that orders on the leading byte first — measured on `{v0.0.1,
v0.0.2, 9.9.9, 100.0.0}` git reports `v0.0.2` first. Taking git's order moved the
walk base and the version base together to a tag two releases behind, silently.
A tag must be attached with `=` (`--since-tag=v1.2.3`); the space form is caught
as a usage error rather than walking the wrong range.
`internal/walk/base.go: Auto, LatestVersionTag, releasesHEADHolds`,
`internal/cli/flags.go: sinceTagArgs`, `internal/gitsource/checkout.go: Checkout.Tags`,
`internal/gitsource/gitsource.go: mergedTags`

**below:** — the other *resolved* `--since-tag` form
(`--since-tag=below:TAG`): the highest parseable version tag HEAD contains
**strictly below** TAG's version — the predecessor of a tag already cut, not
"the highest other tag". README "Getting started" has its use (the tag-push
job, where the new tag is itself the highest) and the first-release fallback;
both forms are bounded by the release-floor cap: past `walk.walkCap`
commits the walk is refused (fail-loud 4) with the escape in the
message, because it pays one API round-trip per visited commit and nothing
else bounds it. The bound must itself be version-shaped (usage error
otherwise), and the sentinel cannot collide with a real tag: git forbids `:`
in refnames. This resolution used to be re-derived in shell inside
`goreleaser.yml` and inherited the refname-sort defect above (t-s5n4).
`internal/walk/base.go: below, sinceTagRange`

**range** — the `TAG..HEAD` revision range string (the code calls it `revRange`,
and reports it as `source`). `--since-tag` names the **tag alone**; the walk
appends `..HEAD` itself, so a value containing `..` is rejected as usage.
`internal/walk/base.go: CheckTag`

**fold** — the max-reduce of commit levels over the bump lattice. It is
order-independent and idempotent (fuzz-pinned), so squash order can never change
a version. The word is used for both the operation and its input set — "an empty
fold" means the commit set came out empty, which is the ambiguity *Facts*
exists to resolve. `internal/bump/level.go: reduce`

**participate** — a commit participates when the fold reads it: not an
`exclude_authors` author, matched, not claimed by a skip pattern — exactly the
rows `bump.Fold` returns
([DESIGN §4.1](DESIGN.md#41-packages--independently-versioned-lines-in-one-repository),
"The fold, the step, the exit"). An excluded commit is *skipped, never a
violation*; a message no pattern claims is no participant either — it refuses
the fold wherever one runs. Under `[[packages]]` a commit **joins** a line
when it is placed on it and unreleased on it, and **participates in** a line
when it does both: a shared-only `=` participates, in no line, and an
`exclude_authors` commit never participates, though its files place it in
their lines' notes. Every count of participating commits — the no-release
reasons of `bump`, `release` and `notes`, and the preview's footer — counts
this one set, each sha once; the walk's `pulls[].commits` is not one
(*provenance*). Two
exclusion questions are kept rigorously apart, and conflating them is the t-7zt7
defect: the classification side asks "is this commit's own **message**
judged?" — `exclude_authors` drops it before matching, a matching `skip = true`
pattern drops it after — and governs lint, the fold and the fallback path; the
resolution side asks "can this commit on main **point at** a merged pull
request?" and takes the **author alone** — a merge point's subject and parent
count are how GitHub *shapes a pointer*, not evidence about it.
`internal/bump/fold.go: Fold`, `internal/walk/expand.go: walk.visit`
(the resolution gate)

**merge point** — whatever commit GitHub named `merge_commit_sha` for a pull
request: the squash commit, a rebase-merge's **last** replayed commit, or (the
merge-commit button) the merge commit itself, whose `merge_commit_sha` is its own
sha. One equality resolves all three styles. Distinguish sharply from **merge
commit**, which is a *shape* (2+ parents) — a merge point need not be a merge
commit, and judging the shape before resolving is what dropped whole pull
requests out of releases silently (t-7zt7). `internal/walk/expand.go:
mergedPullFor`

**canonical commit** — the same object seen from the walk's side: the *walked*
commit that resolved to a pull request, and the anchor the footprint mapping
needs. Only a resolved canonical commit may expand a pull.
`internal/walk/expand.go: walk.expand, mainFootprint`

**footprint** — the answer, per commit in a pull's API listing, to "which commit
on the released branch did this land as" — decided from **local git alone**,
because GitHub reports no merge method. Three shapes: the merge button leaves
commits on the branch verbatim (a listed sha the repository holds *and* that is
an ancestor of HEAD landed as itself). A rebase rewrote them all but preserved
their messages and order and named the last as `merge_commit_sha`, so the N
first-parent commits ending there align positionally — an alignment **verified
message by message and abandoned whole** if any differs. A squash left no
footprint at all, and the pull alone governs, unless the listed sha is one
another pull landed. The walk asks that next over the API — for what the
footprint left, and for a sha in the range under its own sha, which a merge
commit's second parent brings in whatever an earlier squash or rebase of it
released (`walk.placeStacked`, DESIGN §4, "The walk's two questions are followed
by a third: did another pull land this sha?"). This is what lets the walk's
*range* (a git fact) govern a listing that knows nothing about it; without it a
tag cut inside a landed pull's footprint folds already-shipped commits into the
next release (DESIGN §4 has the incident).
`internal/walk/expand.go:
mainFootprint`,
`internal/gitsource/gitsource.go: Have, isAncestor,
firstParentLog`

**landed** — a listed commit's on-branch identity, or empty when it landed under
no identity of its own. A landed commit is folded only if its landing site is in
range, and it is folded **under the on-branch sha** — which is also why a
rebase-merged pull no longer puts pre-rebase shas, which exist on no branch, into
the notes. What the fold hands the notes is a *binding*, not a citation format:
the landed sha reaches `note.line`'s `$hash` and the pull reaches `$pr`, and a
commit that landed under no identity of its own binds the pull alone, because
its listed sha is exactly such a pre-squash sha and the pull is the one address
that outlives the squash (t-xxhj). Which of them a release body prints is the
template's decision — the shipped presets place `$pr` alone inside an
optional span, and DESIGN §4 (t-xxhj) says why the v1 `(#123, abc1234)` shape
is not what ships.
`internal/walk/expand.go: mainFootprint, walk.expand`, `internal/walk/walk.go: NoteCommits`

**stand aside** — what a walked commit does when it reports itself carried by a
pull whose merge point is some *other* sha in this range: it is not counted,
because that merge point is supposed to expand the whole pull. Safe only if
something stands in — hence the covered/lost reconciliation below.
`internal/walk/expand.go: mergedPullFor` (its `covering` return)

**covered pull** — a merged pull a walked commit stands aside for. `covering` is
reported by **number**, not as a bool, so the end of the walk can reconcile
"pulls something deferred to" against "pulls actually expanded"; a bare bool let
a merged pull disappear whenever its merge point failed to resolve (t-7zt7).
*Covered* is gated on the pull's canonical commit being **in this range**:
without that gate it is not a claim about this release at all, since a pull
merged into another base branch is associated with commits that reached main
another way. `internal/walk/expand.go: mergedPullFor` (`covering`, `inRange`)

**lost pull** — a covered pull that was never expanded, because its canonical
commit never resolved (GitHub had not indexed the merge commit yet). The walk
**warns and deliberately does not expand it**: a listing carries nothing about
the range, so recovering it would be guessing, and the guess was measured wrong
(DESIGN §4 has both ways). The walk is then *incomplete*: `bump` and `notes`
warn, `release` refuses at exit 4 before it reads the releases listing (DESIGN
§4, the incomplete-walk refusal). API lag clears itself on a re-run, and it is
the one cause: a merge commit an automation pressed resolves like any other
(DESIGN §4, "The author excludes a message, never a merge point").
`internal/walk/expand.go: walk.reconcile` (the `coveredOrder` ledger),
`Facts.lostPulls`

**expansion** — turning one resolved pull request into its individual commits and
folding them in, after two filters applied *before anything is parsed*: the
footprint filter and the walk-wide seen-sha filter. `internal/walk/expand.go:
walk.expand`

**provenance** (*expansion provenance*) — the walk reporting on itself: per
resolved pull, its number and how many of its listed commits the walk took in
(after the footprint and seen-sha filters; an excluded author's and a skipped
merge commit among them, so it is not a count of commits that *participate*),
published as `.pulls` on `release --json` so a human or a CI step can audit
how a verdict was assembled without re-deriving the exclusion rules in shell. It
records what the walk **did** and never why a number is what it is: a count of
**0** has only innocent causes (a stacked pull whose commits rode in with its
base pull; a merge-merged pull whose commits the fallback already folded; a pull
whose every commit landed under an earlier tag), so 0 never means "this pull
changed nothing". `internal/walk/facts.go: PullExpansion,
Facts.Pulls`

**fallback path** — where a walked commit that resolved to *no* merged pull
request is classified from its **own message** (a direct push, a local `git
merge`, or the API not knowing the sha yet). Leniency is confined to the
**lag** arm — a sha GitHub has not indexed — and nowhere else: there a message
no pattern claims emits a `::warning::`, counts **none** and is carried as a
shortfall — never a silent patch, never exit 3 (t-kbqx, so `internal/bump`
stays pure). A **direct push** GitHub knows is on the released branch for good,
so an unclaimed message there is the walk's own refusal — exit 3 with the wedge
escape at the commit itself, for every consumer of the walk, `notes` included
(`internal/walk/refusal.go: unclaimed, walkRefusal`). Nothing is normalized
on this path: it matches the commit's whole message through the pattern file
like any other, so a breaking marker survives it exactly when a pattern yields
a major sigil (`!` or `%`) for it — under the presets, the subject's sigil
alone (a `BREAKING CHANGE:` footer is prose; DESIGN §4).
`internal/walk/expand.go: walk.fallback`

**API lag** — GitHub answering **422** for a sha it does not know yet, which is
what a walk running seconds after a push meets. It is the **only** status that
reaches the fallback path (DESIGN §4 has the rule and why a 404 is not it).
The same 422 on a commit's file listing
(`GET /commits/{sha}`, asked only under `[[packages]]`) is **not** lag:
attribution has no weaker source for a commit's files, so the listing is
recorded as unread (`Facts.filesUnknown`), never the fallback.
`internal/github/github.go: IsCommitUnknown`, `internal/walk/partition.go: listFiles`

**shallow checkout** — a `--depth` clone, in which git cannot answer the
footprint question at all: a commit it does not *have* is indistinguishable from
one that never landed. The only member of `Facts` that is a property of the
**checkout** rather than of an API answer, and the likeliest to appear
(`actions/checkout` defaults to `fetch-depth: 1`). Probed once per walk, before
any expansion, because a walk where nothing resolves is still a walk over a
truncated history, once per `--range` read (`lint`, `bump`, `notes`), which
warns, and by `preview`'s floor guard before it concludes that no tag exists,
since a shallow clone holds only the tags its depth reached. Two sentences,
two facts: the walk and `preview`'s floor guard say `walk.ShallowWarning` — the
footprint question, a merged pull's commits counted again — and the `--range`
reads say their own, that git lists the range only as far as the clone goes
(`cli.logRange`); a reader prints the one about what it does. Its **boundary**
commit — the one whose parents were cut off — has no diff the clone can
compute: git reads it as a root, and its whole tree is not its diff (DESIGN
§4.1), so neither a file listing nor a line's first change is read off it
(`FirstChange` answers it as `DiffTreeFiles` does, and the walk names no
baseline behind it). `internal/gitsource/checkout.go: Checkout.IsShallow`,
`internal/gitsource/gitsource.go: IsShallowBoundary`,
`Facts.shallow`, `internal/cli/range.go: logRange`, `internal/cli/cmd_preview.go: previewPending`

**truncated listing** — a pull whose commit listing came back at GitHub's hard
cap of **250**, however far pagination follows. A listing of exactly the cap is
one glyph cannot claim to have read whole: the commits past it are *unreachable,
not absent*, and any of them could carry the deciding sigil.
Under `[[packages]]` a listing at the cap whose merge point every line has
released is one only when a commit that stood aside for the pull is left
uncounted on a line that has not released it: every other commit past the cap
is released on every line or counted under its own sha (DESIGN §4.1, "A capped
listing at a released merge point truncates only over an unrepresented,
unreleased commit").
`internal/github/github.go: PullCommitsCap`, `Facts.truncated`

**read-ahead** — how a walk that holds a token gets its answers from GitHub. The
walk announces the commits it is about to ask about, and the reader fetches the
answers for a **batch** of up to a hundred of them in a few GraphQL requests. A
walk without a token sends one REST request per question. It is not the
read-back: the read-back is a question the walk asks, about the commits a pull
forked over behind the base, and the read-ahead is only how answers reach the
walk. No verdict depends on it. A batch answers the shapes measured equal over
both APIs. Every other question goes out as its own REST request, and so do the
repository's first question and every question after a batch that failed
(DESIGN §4, "The walk reads ahead").
`internal/github/ahead.go: ReadAhead`, `internal/walk/walk.go: Pulls.Expect`

**incomplete walk** — a walk that came back knowing it had **not** read the whole
range. The distinction it exists to make: downstream, a range that genuinely
holds nothing and a range the walk could not read arrive as the *same* empty
fold, and glyph once acted on both alike (DESIGN §4 has the incident). So
`release` **fails loud (4)** on one, before the releases listing is even
fetched: no delete, no retag, no draft, no verdict — the same refusal to judge an unread
range as the wedge and the covered pull (ratified t-pysg, replacing #66's
warn-and-refuse-to-destroy). The commands that only *report* — `bump`, `notes`
— warn per cause instead, and `preview` carries the shortfall in its comment
body. `internal/walk/facts.go: Facts.Complete`,
`internal/cli/cmd_release.go: releaseRun`

**Facts** — the struct carrying the above (`internal/walk/facts.go`): `Pulls` (provenance) plus the
**seven** ways a walk can come back short — `allUnknown` (every commit unknown to
the queried repository, which is what a wrong `--repo` or an inherited
`$GITHUB_REPOSITORY` looks like from inside), `shallow`, `lostPulls`, `dropped`,
`truncated`, and the two only a packages walk meets: `filesCapped` (a commit's
file listing at GitHub's 3000 cap) and `filesUnknown` (a file listing GitHub
answered 422 for). `Complete()` is exactly "none of the seven".
`internal/walk/facts.go: Facts`

**dropped** — of the seven, the one whose name over-promises.
Nothing is recorded unless the commit reached the fallback path through *API lag*
— the 422 arm, where GitHub did not know the sha. Under that condition two
outcomes record: a merge commit excluded on its parent count (a merge point that
may have carried a whole pull), and a message no pattern claims. Every other
fallback
records nothing, including the same shapes reached because the commit simply
has no pull request — a direct push or a local `git merge` is a message glyph
**read** and judged, not evidence it could not obtain. So `dropped` is not "the
fold used second-best evidence"; it is "something is missing from the fold, and
only GitHub can supply it". `internal/walk/facts.go: Facts.dropped` (both
arms sit in `walk.fallback`'s lag arm)

**shortfall** — the one-clause sentence naming what the walk could not read,
spliced into `release`'s exit-4 refusal and into the preview comment's
INCOMPLETE caveat (no draft is composed from a short walk). `internal/walk/facts.go:
Facts.Shortfall`

**wedge** — the state a repository is in when a commit that bypassed the lint
gate sits inside a *resolved* pull request, or was pushed straight to the
released branch: the lint failure stays hard (exit 3, ratified Q1/t-2nzf — never
a silent patch), and published history is immutable, so the **same** failure
recurs on every future release until the walk starts past it.
`internal/walk/refusal.go: unclaimed, wedge, walkRefusal`

**wedge escape** — the base that clears a wedge: for a merge- or rebase-merged
pull a base **at or past the offending commit**, for a **squash-merged** pull a
base at or past its merge point, for a commit pushed straight to the released
branch a base at or past the commit itself (DESIGN §4, "Which base clears it",
has why each is the nearest). Under `[[packages]]`
the base is a tag on each line whose range holds the commit — one line's tag,
or a bare one, leaves the others wedged. The error message names
where the commit sits, the base and why that base is the one; with several
refused commits it names the first, counts the rest, lists every one in
`details` and names every wedge's escape (a pull's merge point is in no
details row). A commit two pulls list has an escape per pull the walk cannot
read back from: a stacked pull whose listing forks at a held commit below an
escape named already clears with that one, and the sentence names it alone
(DESIGN §4, "Neither the order of the merges nor a refused commit changes the
third question's answer" and "A listing no checkout can read back from keeps
its own merge point as a second escape"). `release` alone ends the message with
four facts about the *rolling draft* (DESIGN §4, "The release run's refusal
ends with four facts about the rolling draft"). One of them concerns the
escape: a draft published as it is cuts its tag at its own target, so the draft
clears the wedge only once that target is at or past every escape.
`internal/walk/refusal.go: wedge, walkRefusal, onMain`; `internal/walk/expand.go:
readsBackTo`; `internal/cli/cmd_release.go: wedgedDraft`

**package** — a declared subtree of the repository with a version line of its
own: its own tags (`<prefix>vX.Y.Z`), its own walk base, its own rolling draft.
Declared as `[[packages]]` in `glyph.toml`; a repository that declares none is
one *line* with no name, and every verdict it gets is unchanged. The **root
package** is `path = "."`: the bare `vX.Y.Z` line, and the holder of every file
no other package claims.
[DESIGN §4.1](DESIGN.md#41-packages--independently-versioned-lines-in-one-repository)
carries the decisions. `internal/config/config.go: Package`

**line** — one independently versioned subtree of the repository, declared as a
`[[packages]]` entry: its own tag prefix (`<path>/`, bare for the root package
`path = "."`, and a major version subdirectory `/vN` folded into the major —
`pubsub/v2` is the v2 line on the `pubsub/` prefix, beside a `pubsub` line
holding every other major, Go's own rule), its own walk base (the highest tag
on that prefix, of a major it holds, that HEAD contains), its own fold, verdict
and rolling draft (`<prefix>vX.Y.Z`; placeholder `<path>/Unreleased`, bare
`Unreleased` for the root package), converged by `draftplan` on that line alone
so one line's release never touches another's draft. A repository with no
`[[packages]]` is one line with no name, and nothing
synthesises a root package for it. A tag **names** a line:
`--since-tag=haiku/v0.1.0` selects haiku alone, `--since-tag=pubsub/v2.7.0`
the v2 line alone. "Which line does this commit move?" is the only question
packages add to the walk; the answer is *attribution*.
`internal/config/tagline.go: Line, Package.tagPrefix, Config.LineOf`,
`internal/walk/lines.go: Line`

**bare line** — the line whose tags carry no prefix (`vX.Y.Z`), labelled
`bare v*` in messages. It exists whether or not anything declares it, which is
what separates it from the *root package*: without `[[packages]]` it is the
single line, every `vX.Y.Z` tag its (`config.Line`'s zero value); with a root
package declared it is that package's; with packages but no root package it is
no package's — no line's walk or floor reads its tags, and its drafts are
*residue*. A root-level `vN` package takes major N off it as the locked
`bare vN.*` line. `internal/config/tagline.go: Line, Line.Label, Config.LineOf`

**locked line** vs **free line** — the two kinds of line DESIGN §4.1's
major-subdirectory rule makes. A package whose path ends in a Go major version
subdirectory `vN` (N ≥ 2) is on a **locked** line: its prefix drops the `/vN`,
it holds major N alone, and its first release is `vN.0.0` whatever the level —
unless `vN.0.0` was cut as its baseline, which takes that number: the first
release then steps from it (DESIGN §4.1, the priced remedy).
Every other line is **free**: it holds every major no locked line on its prefix
claims. Lines that share a prefix are told apart by the major alone, and a step
off the majors a line holds — a `!` past a locked line's N, or a free line's
onto a locked sibling's — is refused at 3, the wedge's class; a free line with
no locked sibling steps as the single line does.
`internal/config/tagline.go: Line.Locked, Line.Holds, Config.LineOf`,
`internal/bump/linestep.go: NextOn`

**attribution** — which lines a commit moves, read from the
commit's **own** diff and never a pull's net diff: files place it (longest path
prefix wins), a scope places a commit no file places, and a version claim
nothing can carry is refused. DESIGN §4.1 rules 1–3 are the home the code
cites.
Asked of every walked commit — of a merge commit over no file, since
its diff is never read and only its scope can carry it: with scope and
sigil for a commit the fold reads, by files alone for one it does not — an
`exclude_authors` commit moves no version and appears in the notes of the lines
its files touch (nowhere under no package), a skip is placed nowhere, and a
message no pattern claims (an *unlandable* one included) is refused before it
is attributed, no file of it read (DESIGN §4.1, rule 3). The files
come from local git for a landed identity and from `GET /commits/{sha}` for a
squash-merged pull's inner commit. `internal/attribution/attribution.go:
Attribute`, `internal/walk/partition.go: PlaceOf, Attribute, partitionLines`

**carrier** — the package a commit's sigil lands on. A **shared-only** commit
(its diff lies under no package) or a commit with no files at all has a
carrier only if its scope names a package; with none, a `=` commit
participates in no line and any other sigil is a lint-class refusal (DESIGN
§4.1 rule 3, with the escapes the refusal names).

**withheld refusal** — an attribution refusal over a commit's diff the walk did
not read whole: a file listing GitHub capped or cut short with a 422, or a
shallow clone's boundary commit. It is not a verdict and never wedges — "no
carrier" would be a claim about files nobody read — so the commit is carried on
no line and the walk's shortfall answers, never the gate code. Distinguish from
a refusal over a diff read whole, which the walk and the preview hand down at
exit 3. A non-refusal answer stands over the same partial diff: a scope still
carries the commit, and so do the files the listing did hold.
`internal/walk/partition.go: PlaceByFiles, FilePlacement`

**governing commit** — the on-branch identity a line's range judges a walked
commit by: the commit's own sha when it landed on the released branch, else the
merge point of the pull it was expanded from. A squash-merged pull's inner
commits exist on no branch, so without this a line could never hold them; a
claimed one two pulls list is counted under its first sighting's (DESIGN §4.1,
"The walk is one walk" and "A claimed commit two pulls list counts once, at its
first sighting in walk order").
`internal/walk/walk.go: Commit.governing`

## 2. Verdicts and the rolling draft

**verdict** — the composed answer of a verdict command: the classified commits,
the folded level and the reason (plus tag, target, body and action for `release`).
`release` computes it **once** and derives both the version and the notes from
that single commit set — calling `bump` and `notes` separately walks twice, and a
merge landing between the walks could version one range and describe another.
`internal/bump/fold.go: Fold`, `internal/cli/cmd_release.go:
releaseResult`

**level** — a rung of the bump lattice for one commit or one fold (`none`,
`patch`, `minor`, `major`). Distinguish from *promote*, the OR-folded boolean
a `%` commit sets beside the lattice (1.0.0 is named, not stepped). There is
no separate breaking flag — breaking IS the major rung, and pr-verdict's
`breaking` output derives from it. `internal/bump/level.go: Level, Decision`

**source** — the human name of what the verdict was computed over: a revision
range, `owner/name#N`, or the walked range. Where it surfaces is narrower than the
name suggests. It is spliced into the reason line of a *none* verdict ("N
commit(s) participate in *source* and every level is none"), and into the
sentences a run writes when the walk could not read the range; an ordinary release
verdict's reason names the deciding commit instead, and the string does not appear
at all. It is also not a key on any `--json` verdict, so a consumer that wants
to know what was walked reads the flags it passed. `internal/walk/walk.go: Result.Source`
(the range walked, or the range or pull read in its place — what notes' reason,
release's refusal of an unread walk and release's bare-line none reason name),
`Line.Source` (each line's own range, or on the bare line the walk's, the range's
or the pull's name — what bump's and release's per-line reasons name),
`internal/cli/pr.go: pullInput`

**reason** — the one-line answer to "why this bump": the **oldest** commit that
reaches the folded level, except on a promoted range, where it is the oldest
`%` commit. `internal/bump/fold.go: DecidingReason`

**target** — `target_commitish`: the sha the draft's eventual tag will point at,
defaulting to the checkout's HEAD. No tag exists until a human publishes. The
verdict carries it as `target` whenever the run upserts a draft (single line and
packages alike; a none verdict without the placeholder has none) — resolved on
the dry run too, so a `--target` typo is visible in the preview rather than first
surfacing on the real write. `internal/cli/cmd_release.go: releaseRun,
newReleaseResult`, `internal/gitsource/gitsource.go: Head`

**action** — which draft convergence the run performs: `create`, `update`
(grow/retag), `delete`, or `none`. `--dry-run` computes the action too and writes
nothing. `internal/draftplan/draftplan.go: ActionCreate…ActionNone`

**rolling draft** — the **one** glyph-managed unpublished draft release a
repository keeps — one per *line* under `[[packages]]` — created or updated
**by release id** and retagged in place when the next version moves. Never a
second draft on a line. By id and not tag name because
tag-name resolution can hit a *published* release sharing the draft's intended
tag (cli/cli#9367). `internal/draftplan/draftplan.go: PlanDraft`,
`internal/github/release.go: UpdateRelease`

**glyph-managed draft** — an unpublished draft whose tag name is the house shape
`vX.Y.Z` (with the `v`; `<prefix>vX.Y.Z` on a declared line), or the
`Unreleased` placeholder (`<path>/Unreleased` on a declared line, still bare on
the root package's; draft_on_none's artifact — claimed even with the flag off,
so flipping it off converges the placeholder away). Each line manages only its
own: published
releases, a human's hand-named drafts and another line's drafts are never its
to touch. `internal/draftplan/draftplan.go: PlanDraft`; the house shape itself,
and why it is stricter than the walk base's reading, is
`internal/bump/semver.go: HouseTagOn`

**hand region** — the part of a rolling draft's body above the hand marker, an
HTML comment a published release renders as nothing: everything there survives
every upsert byte for byte (CRLF from a web edit included), and everything
below it — the machine region — is glyph's and rewritten every time. A body
with no marker has no hand region, because glyph cannot tell its hand-written
lines from its own stale output. Distinguish from the `--footer-file` block,
which is the caller's and sits inside the machine region.
`internal/draftplan/body.go: ComposeBody, handMarker`

**compare link** — the line that closes a non-empty notes body rendered from a
walk with a tag base,
`**Full Changelog**: https://<host>/<owner>/<repo>/compare/<base>...<end>`:
the range's one address, where shas and `#N` give each bullet one. `<base>` is
the tag the walk resolved, in its own spelling; `<end>` is a full sha — the
draft's target, or HEAD for `notes` — never a tag, because a draft's tag does
not exist until a human publishes. With no tag base, an empty body or an end
that is no full sha, no link is rendered rather than one that lies. Under
`[[packages]]` each line's body carries its own. `release` and `notes
--since-tag` render it through one helper, so a draft's machine region is
`notes`' output for the same walk (at the default target) followed by the
caller's footer.
`internal/cli/compare.go: compareLink, fullSha`

**residual draft** vs **stale draft** — both are glyph-managed drafts glyph
removes, in two different situations, and the words are not interchangeable in
this codebase. A **residual** draft is one that survives a **none** verdict —
nothing should exist, so it is deleted and the draft state converges on "no
release is due". A **stale** draft is one of the *others* when the verdict **is**
a release: one draft is kept and retagged, every other one is stale — the
*strays*, as DESIGN calls them. An
incomplete walk deletes neither — it exits 4 before the listing is read. The
asymmetry runs one step further, and it is the same distinction: a stale draft
is removed **after** the rolling draft is written, and one the API will not
delete is a warning on a green run, because the verdict has already landed and
the next run converges it. A residual draft's delete *is* the whole action of a
none verdict, so it still fails loud (4). Either one that a human published
before its delete is left with a warning. Under `[[packages]]` both words are
per line: a line that folds to none has residual drafts, and their delete fails
loud even when a sibling line's draft landed in the same run — the bare
line is one line of the same loop.
`internal/draftplan/run.go: PlanRun, Kind` (which delete is which, in the
run's order: every upsert, the residual deletes, then the stale ones),
`internal/cli/cmd_release.go: carryOut` (the policy for each kind's
failure), `convergeStray` (one stale draft's lenient delete),
`internal/cli/publishrace.go` (a draft published meanwhile),
[DESIGN §4](DESIGN.md#4-squash-safe-mechanism--release-time-re-read-stateless)

**residue** — the bare line's drafts in a repository that declares `[[packages]]`
but no root package: the `vX.Y.Z` or `Unreleased` drafts the single line left
behind, which no line would converge again, so the first packages run claims and
deletes them. They are no line's — a tag that selects one line clears them too —
and their delete takes the run's kind: stale beside a draft any line writes, the
whole action when none does. With a root package declared they are that
package's drafts, and a declared root-level `vN` keeps its own major's bare
drafts (the residue line is the bare *free* line). `internal/draftplan/run.go:
Residue`,
[DESIGN §4.1](DESIGN.md#41-packages--independently-versioned-lines-in-one-repository)

**published floor** — the highest **published** (non-draft) house-shaped version
on the line.
The next version must be *strictly* greater: an equal version's tag is taken,
and a lower one would regress below a published release. Fails loud (4) before
anything is written, and the refusal names every published release at or above
the computed version and how to clear each. A deleted published release is
invisible to the floor, and where immutable releases are on its tag name is
burned for good.
`internal/draftplan/floor.go: CheckPublishedFloor, highestPublished, publishedAtOrAbove`
(`internal/bump/semver.go: HouseTagOn` decides the shape)

**pending** — what is already merged on the base branch but **not yet released**:
the walk's own verdict since the latest tag, and one of the two sides the merge
preview folds. Distinguish from a draft that is "pending publication", which this
codebase does not call pending. A base branch whose history holds no version
tag has an *uncomputed* rather than empty pending side, and the comment says so.
`internal/preview/preview.go: Input.Pending,
Input.Untagged`, `internal/cli/cmd_preview.go: previewPending`

**incomplete banner** — retired with t-pysg: the `> [!WARNING]` block an
incompletely-walked draft used to carry at the top of its body, from the era
when `release` still wrote drafts on an incomplete walk (#66). `release` now
fails loud (4) before writing anything, so no draft composed from an unread
range exists to mark. The need it served survives where the reader still gets a
positive claim from a short walk: `preview`'s PR comment, via
`internal/preview/preview.go: Input.PendingShort`

---

## 3. Convention and lint

*The convention itself is not documented here.* It is shared by every repository
under this account and lives in exactly one place, which is the whole point of
[`commit-convention.md`](commit-convention.md) — a pointer to the canonical copy in
`akira-toriyama/.github`. The account-wide conventions that sit above any
pattern file — the language rule, the PR-title rule, removals declaring their
sigil, migration state — are normative
*there*, and restating them here would be the second source of truth that pointer
exists to prevent. What remains below is only glyph's implementation vocabulary:
the words for the machinery that reads the convention and enforces it.

**pattern** — one `[[patterns]]` entry in the repository's `glyph.toml`: an
RE2 regex applied to the whole message, in file order, first match wins. A
pattern may capture the named group `semver_sigil`, supply a fixed
`semver_sigil` value for messages that carry none, or declare `skip = true`
(the commit leaves lint, bump and notes entirely); `warn = '…'` keeps its
match legal and says so at every gate, and `unlandable = '…'` makes it an
*unlandable* message. Retired v1 vocabulary this
replaces: *profile*, *rules table*, *rule id*, *legacy token*, *generated
subject* — all were properties of glyph's own grammars, and glyph no longer
owns one. `internal/config/config.go: Pattern`,
`internal/config/match.go: Match`

**merge candidate** — the subject a squash merge would land on the released
branch. Under `COMMIT_OR_PR_TITLE` it is the pull's title when the pull holds
two or more commits besides merge commits; with exactly one the commit's own
subject lands, `--range` judges it, and `lint --pr` (and so `lint.yml`'s title
step) gives the title a notice and no verdict — at every other count, none
included, it judges the title. The count is never the pull's own commit count, which includes merge
commits (DESIGN §6, the title step). `internal/cli/cmd_lint.go: lintPRRun`

**title mark** — the `?` a pull request's title carries where its sigil goes,
to say the sigil is to be computed: the highest among the pull's commits, which
`preview --pr --json` hands over in `title.rewrite` and `pr-verdict.yml` writes
into the title. Distinguish from a *sigil*: it is fixed in the binary beside
the alphabet and is no part of it — no pattern reads it, a commit message that
carries it is claimed by no pattern, and only a title is read for it. A `?` is
the mark only where a pattern would capture a sigil, never in the subject; the
byte a title's sigil is written at, mark or sigil, is its *sigil site*. `lint
--pr` judges a marked title by the computed sigil and refuses it when none can
be computed; a written sigil that differs from the commits' is rewritten, and
is no violation (DESIGN §6, "A pull title's sigil is computed from the pull's
commits"). `internal/config/titlemark.go: TitleMark`, `Config.SigilSite`,
`internal/cli/title.go: previewTitle`, `lintMarkedTitle`

**unlandable** — a message an `unlandable = '<reason>'` pattern claims: legal
to write, never to land. The commit-msg hook's modes pass it at 0 with the
reason as a warning (`Config.LintAuthoring`); every gate that judges an
existing commit reads it as a message no pattern claims, with the reason as
the finding: `Config.Lint`, the range's refusal (`bump.RangeRefusal`, bump and
notes alike), the walk's wedge; the raw-line fallback renders only an excluded
author's.
Distinguish from *skip*, under which the commit lands and is never judged.
Made for git's `amend!` subject, which the presets claim when its body — what
lands — opens the way their first pattern's subject does; the presets claim
git's `fixup!` and `squash!` subjects too, which carry no sigil of their own
until autosquash folds them into their target (DESIGN §2).
`internal/config/match.go: Match, UnclaimedDetail`, `internal/config/lint.go: LintAuthoring`

**dictionary** — the ordered gemoji table `glyph emoji` prints: one code per
kind of change, the first description that fits wins, and each entry names the
gitmoji codes it absorbed. Advice for the writer of a subject, read by nothing
in the engine — lint accepts whatever the pattern accepts, and the sigil alone
decides the version. `internal/emoji/table.json`, `internal/emoji/emoji_test.go: Entry`

**sigil** — the version signal a commit carries: `=` none / `~` patch /
`^` minor / `!` major / `%` promote, read from the `semver_sigil` capture (or
a pattern's fixed value). The alphabet and its meaning are fixed in the
binary; where the sigil sits is the pattern's decision.
`internal/config/config.go: Sigil`, `internal/bump/fold.go: LevelOf`

**promote** — what `%` asks for: the version `v1.0.0` rather than a distance
from the current one. It is not a rung — a `%` commit classifies as *major*
like any other breaking change, and the promotion is carried beside the
lattice in `bump.Decision`, OR-folded so it stays order-independent. From 1.x
it degrades to a plain major step. `internal/bump/level.go: Decision`

**0.x clamp** — while the current major is 0, a major decision steps the
MINOR (`v0.5.3` + `!` ⇒ `v0.6.0`). The one piece of arithmetic in glyph that
depends on the version it starts from; classification never does, so the
commit still reads *major* in every verdict, section and output.
`internal/bump/semver.go: Version.next`

**bump lattice** — `none(0) < patch(1) < minor(2) < major(3)`, the fold's
order. `internal/bump/level.go: Level, reduce`

**section** — one `[[note.sections]]` entry: a title plus a filter on exactly
one axis (`semver` or `author`). Config order is render order; a commit lands
in every section whose filter matches it; empty sections are omitted; whether
a commit appears in the notes at all is the sections' decision alone.
`internal/config/config.go: Section`, `internal/notes/notes.go: Group`

**excluded author** — an `exclude_authors` entry: its commits leave lint and
the fold before matching (the key exists for bots, whose messages the
patterns do not describe), but still reach the notes machinery — the sections
decide. The exclusion is of the message: on the release walk an excluded
author's commit is still asked about, and expands the pull it merged when
someone else committed to that pull (DESIGN §4, "The author excludes a
message, never a merge point"). Distinguish from *skip*, which
is total. `internal/bump/fold.go: Fold`

**cleanup** — the reduction of a raw commit-message **file** (what git hands a
commit-msg hook, still holding the editor template, the status block and, under
`commit.verbose`, a scissors line with the whole diff) to the message git will
actually record. Only the authoring path (`--stdin`, and doctor's replay of
it) calls it: a `--range` walk reads messages git has already cleaned (all but
the closing newline git records them with, which `gitsource` strips from
`Message` and keeps in `Recorded` for the trailer parser alone — DESIGN §2.1
and §3), and running it there would swallow a genuinely empty message and any
body line starting with `#`.
`internal/cleanup/cleanup.go: Apply`

**cleanup mode** — *which* cleanup, of git's five: `verbatim` (none),
`whitespace`, `strip` (whitespace + comment lines), `scissors`, and `default`,
which is not a cleanup but a choice between `strip` and `whitespace` by whether a
message is *edited*. glyph resolves it per commit from `commit.cleanup`,
`commit.verbose`, `GIT_EDITOR` and whether the message is `git merge`'s own
`MERGE_MSG` (a merge cleans with verbose 0); a mode assumed instead of resolved
is how the hook and CI came to disagree about the same message. The comment
prefix those comment lines open with is resolved beside it, from the last of
`core.commentChar` / `core.commentString` (`auto` reads as `#`). DESIGN §2.1.
`internal/cleanup/cleanup.go: Mode, ResolveMode, Verbose, CommentPrefix`,
`internal/cli/cmd_lint.go: hookCleanupMode`

**edited** — whether git will open an editor for this commit, which decides the
`default` mode and — with `commit.verbose`, which cuts on its own, and `git
merge`, which cuts only in scissors mode — the scissors cut. The hook's only
evidence is `GIT_EDITOR=:`, git's marker for "no editor will run" (`-m`, `-F`,
`--amend --no-edit`); **unset** is not evidence of the opposite — `core.editor`
and `$EDITOR` both leave it unset — so unset counts as edited.
`internal/cli/cmd_lint.go: hookCleanupMode`

**cut line / scissors line** — the one literal git writes above the diff under
`commit -v`: the comment prefix (the last of `core.commentChar` /
`core.commentString`, `#` when neither is set or the value is `auto`) and a space, followed by 24 dashes, ` >8 `, 24 dashes. Matched exactly and at
the start of a line, because git matches it that way; an indented lookalike is
neither a cut nor even a comment to git, so cutting there hides text git records.
`internal/cleanup/cleanup.go: cutTail, truncateAtCutLine`

---

## 4. The render boundary

*"Render boundary" is this file's umbrella name for `internal/markdown`'s
vocabulary, not a phrase the code uses.* Everything in the package is a **model
of a renderer no unit test can call**; every rule was measured against GitHub's
own renderer (`gh api -X POST /markdown`, mode=gfm), each probe carrying the
measurement that made it — a date, a task id or a commit — and its observed
output beside the code it pins: the mention table at the top of
`markdown_test.go`, the escaped-form and raw-HTML tables at the top of
`escape_test.go`. The one time a rule was changed from reasoning alone, the
reasoning was wrong. Most of this vocabulary is the #61
hardening (t-j0c6), which is the whole of `escape.go` — flatten and
neutralize. The fence half is older: the mention fence (today `escapeMentionsSkipping`) and
`mention` arrived in #38,
which wrapped a would-be mention in a single backtick pair, and #54 made the fence
as long as the input demands (`longestBacktickRun`).

**inline context** — the rendered stretch a construct is parsed in: one
paragraph, or one table cell (measured: a stray backtick in one cell forms no
span with a backtick in the next). Mention-safety is a property of **the whole
assembled inline context** and of no single field in it — which is why the fence
runs last, over the assembled line: escaping fields separately sized the
subject's fence against the subject alone, and a backtick carried by the *scope*
stole it, producing a live mention out of a commit that lints clean today.
`internal/notes/notes.go: renderLine`, `internal/preview/preview.go: escapeCell`

**phantom span** — a code span glyph's backtick-only scanner believes in that
GitHub does **not** form, because some construct parsed earlier ate a backtick: a
URI autolink, a bare URL (GFM needs no angle brackets), a raw HTML tag with a
backtick in a quoted attribute, or a link destination. All four measured live
(t-dwra). The direction of harm is what matters: a mention *inside* a phantom
span reads as already-inert, is left raw, and renders as a live mention. The fix
is not a smarter scanner — teaching it those grammars would be a renderer inside
an escaper, and would still have been wrong — but removing the competing
constructs beforehand, which makes the backtick-only model exact **by
construction**. The one phantom that is block structure rather than an inline
competitor — a span the bare bytes suggest across a template line that opens a
block, which GitHub never forms because blocks are decided first — is ended by
the scan itself, at the same openers rule 5 reads (t-z7ah).
`internal/markdown/markdown.go: codeSpans, paragraphBreak, paragraphSpans`,
`internal/markdown/escape.go` (file header)

The next two are **two different operations**, applied at different times to
different things. Do not use them interchangeably.

**neutralize** (`escapeProseLine`, reached through `Line.Prose` and run by
`Line.String` over the assembled line) — over **prose**, which is every
author-supplied value a line carries, a commit scope included: add backslashes
to disarm the constructs that can inject structure, point somewhere the
author never wrote, or *delete the author's own words*. Five rules, each blunter
than the grammar it disarms — `<`, the extended-autolink triggers (`://` after
http/https/ftp, and the `.` of `www.`), `[`, an entity-shaped `&` of any width, and
a **block opener at a block start**: the head of a line or of a list item, which
is where a template's `- ` puts a value, so the bullet protects nothing (a
task-list marker there takes its backslash *between* the brackets, the one place
GitHub's checkbox filter, which reads rendered text, cannot read past). Emphasis,
strikethrough and the author's own code spans are left working, at a block start
too: a subject is prose the author meant to be read. It only **adds** bytes, so the
author's text survives as a subsequence and the pass is a fixed point; the one
opener no backslash reaches, an indent, is dropped where flatten sits, in
`Line.Prose`. Not theoretical: of the
16 fleet subjects carrying a `<`, 14 were being **deleted** by GitHub's
sanitizer (`<Chip>`, `Optional<Any>`, `[overlay.theme.<name>]`), and escaping
repairs those and regresses none. There is no second policy: the plain-text
**escape** the scope used to get (`escapeText`, reached through `Line.Text`)
was deleted in t-0j9r, and DESIGN §2 holds the ruling — the `<i title="x">`
incident, why `-` and `@` stay unescaped, and why the route was not revived.
`internal/markdown/escape.go: escapeProseLine`

**fence** (`escapeMentionsSkipping`, reached through `Line.String`) — wrap a would-be
`@mention` in a backtick run so
GitHub renders it as a code token and links nobody. Wrapping is the **only**
neutralization GitHub honors: an entity (`&#64;`) or a backslash does nothing at
all, because mentions are attached by a **post-processor over the rendered
document**, where every one of those has already decoded back to an at-sign. The
fence is as long as the input demands — `longest authored backtick run + 1` —
because a single inserted backtick is *syntax* that pairs with the author's, which
fused a run of the author's words into a code span and pushed the mention back
out into prose (t-fbg3). A separating space is written where the fence would
otherwise touch a byte that consumes it. The fence reads the line twice, because on
a template's line that opens a code fence its own backtick changes how the
paragraph pairs. Left raw, such a token silently lists a
stranger under a release's Contributors and, in a PR comment, **notifies** them
(t-hykw). `internal/markdown/markdown.go: escapeMentionsSkipping, mention,
longestBacktickRun`

**flatten** (`flatten`, the first thing `Line.Prose` does) — neither of the
two: it *replaces* bytes (every CommonMark line terminator,
including a bare CR, becomes one space) and therefore lives outside
`escapeMentionsSkipping`, whose no-rewriting invariant a fuzz oracle enforces. It must run
**first**, because it is what *decides* the inline context — to an escaper a blank
line ends the paragraph and backticks on either side cannot pair, while in the
flattened line they can. A bare CR is a line terminator at GitHub, so a subject
carrying one ended the notes list item and the rest was parsed as a fresh block: a
commit could fabricate a release-notes section (t-bz0r).
`internal/markdown/escape.go: flatten`

**line builder** (`markdown.Line`) — the package's **only exported surface**:
`Raw` appends glyph's own markup, `Prose` an author-supplied field (every one,
a scope too), `Mention` the author credit, and `String` runs the prose escape
and the fence over the assembled line. The escape order is not a contract a
caller can break — it is applied by construction inside the type, and the
surface golden (`internal/markdown/testdata/exported-surface.golden.txt`, five
declarations, all `Line`) is what keeps the passes unreachable from outside.
Why that order is the only safe one is argued once, at the type's doc comment.
`internal/markdown/compose.go: Line`

**pipe escape** — the fourth pass a preview cell goes through, after flatten,
neutralize and fence, and the only one that does not live in `internal/markdown`:
every `|` gets a backslash, so a subject cannot break the table the headline's
evidence rests on. Its order against `Line`, which runs the other three, is
immaterial to the rendering, measured: the backslash lands directly in front of a
`|`, never in front of an at-sign or a fence, and a pipe escaped inside a code
span still renders as a pipe. The two orders write different bytes only on a cell
shaped like a table delimiter row (`|---`, which rule 5 escapes too), and GitHub
renders both the same. `internal/preview/preview.go: escapeCell`

**"over-escaping is the safe direction"** — the package's one design rule, which
a later "let me make this more precise" pass must not violate: **every
inexactness falls on the over-escaping side**. A backslash in front of a byte
that was inert anyway is invisible (measured across paragraphs, table cells and
`<details>` blocks); a construct glyph failed to recognize is live, and live means
a stranger gets notified. The same logic decides the modelling calls elsewhere in
the package: an unrecognized entity name is escaped, `cmark`'s memoized closer
search is modelled (its only cost is a span glyph no longer trusts), and the
preview's level ranking treats anything unrecognized as `none` because a preview
that over-claims a bump is worse than one that under-claims.
`internal/markdown/escape.go` (file header), `internal/markdown/markdown.go:
backtickSearch`, `internal/preview/preview.go: rank`

---

## 5. Repository preconditions (`doctor`)

`doctor` checks the configuration glyph depends on but cannot see from inside a
release run. When one of those settings drifts nothing turns red — the workflows
stay green and the verdict is simply computed over a repository that no longer
matches the model.

**check** — one independent finding: id, status, what was **observed**, what was
**expected**, why it matters, and `Fix` — the concrete command **or edit** that
resolves it, which is a `gh api -X PATCH` only for the repository-settings checks.
`workflow-glyph-pins` hands back a workflow-file edit (pin each reference to a
release tag), `token-repo-read` a credential to configure, and any check that
could not run hands back "re-run", with the condition that must change first.
Two load-bearing properties: **read-only, always** (a diagnostic that mutates
cannot be run casually, and this one is meant to be), and **independent** — one
unreadable input degrades *that* check and no other. One check per line of
`Run`'s literal, in that stable order — the count lives there, not here: this
entry shipped "7" while `Run` built 8 (`commit-msg-hook` arrived in #81 and no
gate read this file). `internal/doctor/doctor.go: Check, Run`

**check id** — the stable kebab-case machine key (`squash-merge-enabled`,
`workflow-glyph-pins`, …). Branch on the id, **never** on the message, which is
prose and will be reworded. Treat the id block as the versioned surface it is.
`internal/doctor/doctor.go: idConfigLoads…idPrePushHook`

**pass / fail / advice / unknown** — four statuses, and the line between fail
and unknown is the point.
- **fail** — the assumption is violated and something concrete breaks. Drives
  exit 3.
- **unknown** — the check could not **run**: nothing was observed, so nothing may
  be concluded. Drives exit 4. "We could not check" is not "it is fine", so
  `OK` is false for unknown as well as fail.
- **advice** — worth seeing, never worth failing a job over; DESIGN §7 argues
  each advising check's case (§4.1 root-line-tags'). Never affects the exit: a
  report that fails a job over what is only worth seeing teaches the fleet to
  ignore the report, which is the one failure mode a voluntary check cannot
  survive.

The fail/unknown line is drawn on **what the API said**, not on whether the call
returned an error: a 401, a 403 that is no rate limit and a 404 from the repository
read *are* answers about the credential and fail at 3, while a rate limit, a 5xx
that outlived the retry schedule, a dead socket or an unparseable body is no answer
at all —
[DESIGN §7](DESIGN.md#7-repository-preconditions-glyph-doctor) has the incident
that drew the line there.
`internal/doctor/doctor.go: Status, checkTokenAccess`, `internal/github/github.go:
IsRepoRefused`

Two severities are argued rather than obvious, and both are **coupled to the
walk**: `allow_squash_merge=false` is a *fail*, and `allow_merge_commit` /
`allow_rebase_merge` are *advice* only while the walk expands merge commits
correctly and the lost-pull warning stays loud — DESIGN §7 argues both.
`internal/doctor/doctor.go: checkSquashEnabled, checkMergeCommit, checkRebaseMerge`

**release-tag pin** — a `uses: akira-toriyama/glyph/…@vX.Y.Z` reference naming a
concrete release tag, scanned in the **local** checkout (a pin is a fact about the
tree in front of you, so `--repo` does not move this check). A moving ref, a
missing ref and a **commit-sha** pin all fail; whether the pin is the
**latest** release is deliberately not this check's question. DESIGN §7 has
the scan's scope, its trap (a `uses:`-shaped line need not be an executing
step) and why latest belongs to the hub's `glyph-pin-audit.yml`.

There are **two** pin surfaces per glyph release and this check sees one of them.
A consumer that uses the install action pins the action with `uses: …@vX.Y.Z` and
*also* hands it the release to download, as `with: version: vX.Y.Z` on the same
step — the action's `version` input is required and has no default, precisely so
no hand-bumped default can drift. `scanUses` reads a pin only from the value of
a `uses` key, as the YAML parser reads the file (DESIGN §7, "A pin-scan
reference is a scalar under a `uses` key") — so
the `version:` two lines below is invisible to it: a repository
whose every `uses:` names the new tag while its `version:` still names an older one
passes this check while installing a different glyph release than its workflows
name. The two ship lockstep from one glyph release; bump them in the same edit.
`internal/doctor/workflows.go:
checkWorkflowPins, scanUses, pinProblem, isGlyphRef`,
`internal/doctor/yamltree.go: parseYAML`,
`internal/gitsource/gitsource.go: ActionFiles`,
`.github/actions/install/action.yml` (`inputs.version`)

---

## 6. Exit codes and streams

| code | meaning |
|---|---|
| 0 | ok |
| 1 | no release (soft) |
| 2 | usage — bad invocation or input; fix the args, do not retry |
| 3 | the gate code — what glyph was asked to judge does not conform |
| 4 | no trustworthy answer — a failure to reach git, the API or the filesystem, or a refusal to hand down a verdict glyph will not stand behind (`CodeAPI`'s doc lists the refusals) |
| 130 | interrupted (SIGINT/SIGTERM), emitted silently |

`internal/core/errors.go: Code, ExitCode`

**gate code** — exit **3**: the *subject glyph was asked to judge* violates the
convention. Same class, two subjects: a commit message under `lint`, and a
repository's own configuration under `doctor`. No new integer for the second. It
is emphatically **not** 2 (the invocation itself was fine) and not 4 (glyph has
no answer it will stand behind). `internal/core/errors.go: CodeLint`,
`internal/cli/cmd_doctor.go: doctorVerdict`

**soft no-release** — exit **1**, a normal answer and not an error, on each
command's own condition. `bump` and `release`: every participating commit folds
to `none`, so no version moves. `notes`: no commit lands in a
`[[note.sections]]` entry, so there is nothing to write — the sections decide
what the notes hold, so the two part ways: a fix no section takes is a version
with no notes, and a `dependabot[bot]` commit an author section holds is notes
with no version (`TestNotesNoReleaseIsTheSectionsCondition`). `preview`
deliberately exits **0** on a `none` fold ("this PR moves nothing" is exactly
what a reviewer asked). `release` has one more condition: the branch has moved on
from the run's commit, and either a draft already points at a later commit or
GitHub refused the run its draft. The newer commit's run writes the draft. The
verdict then keeps its level and next version, and its action is `none`, with no
tag
([DESIGN §4](DESIGN.md#4-squash-safe-mechanism--release-time-re-read-stateless)).
`internal/core/errors.go: CodeNoRelease`, `internal/cli/superseded.go`

**annotation** — a `::warning::`, `::error::` or `::notice::` workflow command
on **stderr**. Folded onto one physical line, because a workflow command *is*
one line: the runner parses up to the first newline and drops the rest, so a
multi-line interpolation loses exactly the part the annotation existed to
deliver. `internal/cli/output.go: warnf, errorf, noticef, oneLine`

**error envelope** — the single `{"error":{"code","message"[,"details"]}}` object
written to stderr **last**, after the command returned. This is the other half of
the **stream contract**: stdout carries the payload, and stderr has a *shape* —
every line is either a `::`-prefixed workflow command or part of that one
envelope. A consumer therefore sieves the envelope out (`sed -n '/^[{]/,$p'`)
before handing it to `jq`, because `jq` over the two shapes together is a parse
error — [DESIGN §5](DESIGN.md#5-architecture-go-house-pattern)'s stream
contract has the incident.
`internal/cli/output.go: renderError`

---

## 7. Fleet distribution

**fleet** — the repositories under this account that consume glyph's reusable
workflows and the shared commit convention. A figure for the fleet's *size* is
a measurement on the date stated beside it, and the fleet grew between them —
read the date with the number. On 2026-07-21 **31 of 34** non-archived
repositories allowed merge commits and rebase merges ([DESIGN
§7](DESIGN.md#7-repository-preconditions-glyph-doctor)), and the fleet's history
held 9,548 commit subjects — the denominator the escaping rules' rendering cost
is sized against, and stated where that sizing is argued rather than here
(`internal/markdown/escape.go: escapeProseLine`, rules 3 and 4); on 2026-10-04,
38 non-archived repositories carried a `glyph.toml` (DESIGN §2).

**reusable workflow** — a workflow with a `workflow_call` trigger, invoked from
another repository's workflow by `uses:` at a pinned tag. DESIGN §6 inventories
glyph's (commit lint, the rolling-draft release, the merge preview). The binary
and the workflow ship from one
repo at one tag, and the reusable derives the binary version from
`job.workflow_ref` — the tag the caller pinned — so it cannot drift from the
workflow revision, as a hand-bumped default once did (DESIGN §6 has the
incident). `.github/workflows/{lint,release,pr-verdict}.yml`,
`internal/workflows` (the tests that guard this)

**composite action** — DESIGN §6 inventories glyph's. `.github/actions/install`: the **single** source of glyph's
security-critical install logic (download the pinned tarball, verify it against
`checksums.txt` **and** its build provenance with `gh attestation verify`,
fail-closed with bounded retry, confirm it reports the requested release tag,
add it to `PATH`), auto-detecting the runner's
OS/arch. The distinction that bites: a **workspace-relative** `uses: ./…` inside a
*reusable workflow* resolves against the **caller's** workspace, never the
reusable's own repo — so glyph's reusables use GitHub's **self-repository**
reference, `uses: $/.github/actions/install`, which names the workflow file's
own repository at the pinned commit with no checkout (t-fzhx),
while a **consumer** references the action the ordinary way, by full
`owner/repo/path@vX.Y.Z`. `.github/actions/release-notes`: the one home of the
tag-time notes rule (DESIGN §4), which glyph's own `goreleaser.yml` runs over
the binary it built and a hand-tagged repository runs over the installed one —
built to replace the six copies the 2026-10-26 census found, every one of which
died on `3` (DESIGN §6, t-4fpn). `.github/actions/install/action.yml`,
`.github/actions/release-notes/action.yml`, `internal/workflows/doc.go`

**distribution layer** — the files by which glyph reaches the fleet *without
going through the Go compiler*: the reusable workflows plus `goreleaser.yml`,
the composite actions, and `.goreleaser.yaml` (DESIGN §6 inventories them). The term
earns its entry by its boundary, which is easy to draw one file too wide in both
directions: `build.yml` is **not** distribution layer (this repo's own CI, shipped
to nobody), and neither are the fleet-synced consumers (`commit-lint.yml`,
`task-lane.yml`, …) — their canonical copies are owned by
`akira-toriyama/.github` and arrive here by sync, not by pull request.
`scripts/dist-gate.sh: DIST_PATTERN`

**dist-gate** — the pull-request gate that makes evidence for a distribution-layer
change *mandatory*: such a file in the diff with no `internal/workflows`
`*_test.go` added or modified fails the PR. It closes a measured gap — `bite` acts on Go
diffs only and the extras smoke reads no YAML, so a `:bug:` fix touching only
`.goreleaser.yaml` or only the install action used to ship with zero tests.
Stands down on its own when every changed line of the distribution-layer
files is a SHA-pinned `uses:` step put back as the same line at another SHA —
dependabot's bump, which no text assertion can express and no bot can waive
(six bot pulls went red before the gate learned the shape). Waived by a
`Dist-gate-exempt: <reason>` git trailer on every non-merge commit, stating a
real reason (an empty one or the `<reason>` placeholder is refused) — go-bite's
`Bite-exempt:` shape, but not its reader. dist-gate takes the trailer block
git's commit reader reports, the one closing the message (`%(trailers)`, DESIGN
§3); go-bite reads `git interpret-trailers --parse`, which stops at the first
`---` line and takes the block closing the text above it. So a body holding a
`---` line can waive one gate and not the other: a trailer below the line
waives dist-gate and not bite, one just above it bite and not dist-gate
(measured 2026-11-09 with go-bite's line at the hub's v2, the tag
`build.yml` pins, under git 2.54.0 and 2.56.0). `scripts/dist-gate.sh`
(`pin_swaps` is the stand-down),
`.github/workflows/build.yml` (the `dist-gate` job),
`internal/workflows/distgate_test.go`

**merge preview** — the answer to "what does merging this PR do to the version",
rendered as a whole Markdown comment body: the PR's own individual commits folded
with what is already *pending* on the base branch, both stepping from the same
tag. It says "the next release", never "the rolling draft" — distributed
fleet-wide it lands mostly on repos that tag straight from main, where naming a
draft would not be noise but *false*. `internal/preview/preview.go: Render,
headline`, `internal/cli/cmd_preview.go`

**sticky comment** — one PR comment edited in place on every push rather than a
new comment each time. The caller finds its previous comment by the leading
marker `<!-- glyph-pr-verdict -->` on a comment a bot wrote, so the marker is part
of the contract, not decoration. `internal/preview/preview.go: Marker`

---

## Not in this vocabulary

**canonical pin** — a real term, but not glyph's: the phrase appears **nowhere
else** in this tree (`rg -i "canonical pin"` matches only this entry). It belongs to
`akira-toriyama/.github`, which uses it in `docs/fleet-change-policy.md` and lays
out the mechanism in `docs/glyph-rollout-runbook.md` ("What is pinned, and by
whom"). There it means the glyph release the whole fleet is supposed to be on — the
tag written into the `fleet/` caller workflows that fleet-sync distributes, against
which `glyph-pin-audit.yml` fails while any repo's real `uses:` ref, *or the
`version:` its glyph install step passes*, disagrees. So it is the fleet-wide
counterpart of the *release-tag pin* above, which is the same fact seen from inside
one checkout — and glyph deliberately does not judge it, because that would be a
second answer to a question the fleet already answers. Look it up there, not here.

Also not glyph's, and easy to mistake for it: the *canonical copy* of a
fleet-distributed file. `commit-convention.md` in this repository is a pointer
whose canonical copy lives in `akira-toriyama/.github`, and the fleet-sync workflow
overwrites the pointer on its next run — a canonical **copy**, nothing to do with a
pin.
