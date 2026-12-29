# glyph — design

The canonical design for glyph, a self-built, sigil-driven release engine.
The commit grammar is **not** defined here — since v2 it lives in each
repository's own `glyph.toml` (§2), written once by `glyph init` and then
owned by the repository. This document is the *why* and the *shape*.

## Contents

The § numbers are addresses, not a reading order: code comments, tests, the
reusable workflows and the harness repositories cite them, so a section is
never renumbered. Route by topic.

- **§1 Problem** — what a squash erases, and what glyph reads instead: the
  commits inside the pull.
- **§2 Commit format** — the `glyph.toml` grammar: patterns, the sigil
  alphabet, the two presets, `skip` / `warn` / `unlandable`,
  `exclude_authors`, lint's refusal and its `[skip ci]` warning, how a value
  renders as prose, load errors, config resolution and `init`.
  - **§2.1** — the text the rules judge: git's cleanup, and how the hook
    derives which cleanup runs.
  - **The gemoji dictionary** — `glyph emoji`: its order and the codes it
    leaves out.
- **§3 Sigils → semver** — classification and the fold: levels, how a revert
  counts and why glyph never cancels a change against its revert, 0.x and
  promote, what the fold refuses. The
  notes: `[[note.sections]]`, `note.line`
  and what a template may leave open, `$author` and the mention fence, the
  trailer parser, `draft_on_none`.
- **§4 Squash-safe mechanism** — the release-time walk (`--since-tag`): the
  walk base and the published floor, merge points, footprints and the
  read-back, stacked pulls, the API-lag arm, the walk's refusal, the wedge and
  its escape tag. The rolling draft, the hand region, the compare link, the
  release ref guard, `--range` and `--pr`.
  - **§4.1 Packages** — `[[packages]]`: tag lines, names and scopes,
    attribution, the one walk and where its files come from, participating,
    preview, drafts per line, lint, doctor, the reusables.
- **§5 Architecture** — the module path, the package tree and its boundaries,
  the exit-code contract, the stream contract and the error envelope,
  repository resolution, `--json`, the test policy and the real-system
  oracles.
- **§6 Distribution** — the reusable workflows (`lint.yml`, `release.yml`,
  `pr-verdict.yml`), the install action, `goreleaser.yml`.
- **§7 Repository preconditions** — `glyph doctor`: its shape, each check's
  severity, the pin scan, the caller checks, the hook checks and probes.
- **§8 Where we are** — shipped, self-adopted, next.

Inside a section each decision is one block: a bold lead at column 0 states
it, the reason follows, then the incident that killed the alternative.
`grep -n '^\*\*\|^#' docs/DESIGN.md` lists every lead with its line. A
citation names a block as `DESIGN §N, "<lead>"`: the lead without its final
period, or the opening words that single it out in its section. A lead may
wrap, so search for its first words; a quoted phrase that opens no lead is
from inside a block.

## 1. Problem

A squash of two or more commits besides merge commits erases the per-commit
types from the subjects on `main`: `COMMIT_OR_PR_TITLE` lands the PR title (§6),
and under `PR_BODY` the body drops the per-commit list too (§7). README "Why it
exists" says what that does to a release. The walk's first hop, resolving the
squash commit to its pull request, is prior art: release tools did it before
glyph (the t-q5e1 task body, a 2026-07-17 survey).

**glyph derives the bump and the notes from the individual commits inside the
pull.** In v1 gitmoji was the type driver; since v2 the driver is the
repository's own pattern file and its `semver_sigil` (§2), and the gitmoji
prefix is visual convention the patterns may or may not require. The problem,
and the PR-resolution hop, are unchanged.

**The sigil beside the leading `:code:` is the type, not the gitmoji.** The rule
that gitmoji drives classification/semver *(v1 — superseded by §2's sigil)* was
the first of two inversions from the prior house convention: previously the
Conventional type decided the bump and the gitmoji was stripped before parsing.
In v1 the leading `:code:` *was* the type; in v2 the sigil beside it is.

**The bump is computed from the PR's individual commits at merge time, not from
`main`'s post-squash history.** That computation is the second inversion from
the prior house convention, and a reader of the post-squash history
structurally cannot do it.

**The only permitted external dependencies are cobra, with its pflag, go-toml
and the YAML parser.** Only permitted external dependencies: cobra (the CLI
frame, per house pattern; its flag package pflag rides along as a direct
require), go-toml (the `glyph.toml` decoder) and `go.yaml.in/yaml/v3` (what
doctor reads workflow and action files with; §7, "The pin scan reads the YAML
node tree a parser builds" has why a parser, and why that one). The v1 gitmoji
spec dataset left with the embedded table.

## 2. Commit format

**"v2" names the engine generation, not a tag.** A note on the name before
anything else: "v2" throughout this document is the **engine generation** (epic
e-qzpz's sigil redesign), not a tag. The generation ships as tag **v3.0.0** —
the existing `v2.0.0` / `v2.1.0` tags are v1-grammar releases, and the fleet
pinned `v2.0.0` until v3.0.0's rollout moved the pins. "Upgrade to glyph v2"
must never be read as "pin a v2.x tag": a real `pin glyph v2.0.0` commit exists
in glyph-livefire, and it pinned the OLD grammar.

**A commit message means whatever the first matching pattern says it means.**
(epic e-qzpz, ratified 2026-08-16) v2 removed glyph's own grammars. The
repository's `glyph.toml` — written by `glyph init --gemoji` or `--conventional`
and then owned by the repository — carries an ordered list of RE2
`[[patterns]]`, and a commit message means whatever the first matching pattern
says it means.

**The sigil a pattern yields is the only input to version calculation.** The
named group **`semver_sigil`** must capture one of the five sigils (README
"Commit format" spells the alphabet and what each means; the binary holds it as
`config.Sigil`). The sigil a pattern yields (its `semver_sigil` group's capture,
or its fixed `semver_sigil` key, below, when the group captures none) is the
only input to version calculation (§3).

**The alphabet is fixed in the binary.** Everything else (where the sigil sits,
what a prefix looks like, whether a scope exists) is the pattern file's
decision. `%` is the fifth sigil (2026-08-17, task t-c01z), and it is fixed and
unchangeable in the same way — a repository still cannot invent a sigil or remap
one. Widening the alphabet is a breaking change to every distributed
`glyph.toml`, whose patterns spell the class themselves: a config still reading
`[=~^!]` does not reject a `%` commit, it fails to MATCH it, which refuses the
whole range (exit 3). The presets ship `[=~^!%]`; existing files are a rollout
step, not an upgrade glyph performs.

v2 ratified an alphabet of exactly four, "fixed and unchangeable". That decision
is superseded: what changed is the count, and it changed because the 0.x rule
below closed the only exit those four had.

**RE2 means no lookahead and no backreferences.** RE2 means no lookahead and no
backreferences, stated in the presets' comments and here because it is the first
thing a regex author reaches for.

**A fixed `semver_sigil` key yields a sigil when the message captures none.** A
pattern may carry a fixed **`semver_sigil`** key — the sigil a match yields when
the message captures none. The presets use it once, to count the revert of a
`=` commit as `~` (§3, "A revert counts as the commit it reverts").

**`skip = true` drops a matching commit from lint, bump and notes entirely.** A
pattern may carry **`skip = true`**, which drops a matching commit from lint,
bump and notes entirely. The presets skip merge commits alone, whose diff is
never read. The hook path is where git's own subjects matter most — an author
cannot rewrite a subject git generated, so refusing it forces `--no-verify`,
which turns the gate off; a skip and an unlandable claim both let it through.

v1 carried merge commits and the `fixup!`/`squash!` autosquash artifacts as
hardcoded exemptions, and the presets skipped the artifacts too until t-mfny
claimed them as unlandable (below).

**A preset fixes, skips or claims only what git spells; a subject its author
writes carries its own sigil.** (t-h9y7, ruled 2026-09-29;
`TestConventionalPresetTakesTheVersionOnlyFromTheSigil`, mutation row
`conventional-preset-reads-the-type-as-the-version.patch`, the twin of
`gemoji-preset-grows-an-acceptance-window.patch`) Beside its grammar's own
pattern a preset carries only messages git writes — reverts (`Revert "…"`,
`Reapply "…"` and the placeholder `git revert --reference` leaves), merges, the
autosquash artifacts and `amend!`. The revert patterns read, inside the
quotes, the sigil the reverted commit's author wrote (§3).

**The two presets are one grammar over two prefix vocabularies.** What `init`
writes differs only in the header, the vocabulary note, the template's form
line, the first pattern's comment and regex, the `amend!` body regex that
mirrors it, the regexes of the four revert patterns that read the grammar's
subject inside the quotes (past the `Revert "`/`Reapply "` chain each opens
with), and the reword the revert reasons spell (`:rewind:(<scope>)<sigil>`,
`revert(<scope>)<sigil>:`). `TestPresetsDifferOnlyInThePrefix` holds every
other byte equal, the first pattern's other keys included, and
`TestPresetsShareOneGrammar` holds by sample what the masked lines share: every
sigil over each scope shape the class admits, in the grammar and in the
`amend!` body, the whole-line subject, the sigil-less refusal and the footer
read as prose (mutation rows `presets-drift-outside-the-prefix.patch` — a
conventional-only revert change that survived every other test —
`presets-grammar-grows-a-key-in-one-preset.patch`,
`presets-scope-class-drifts-in-one-preset.patch`,
`presets-amend-body-drifts-in-one-preset.patch` and
`presets-read-the-breaking-change-footer.patch`).
`TestPresetsCountARevertAsTheCommitItReverts` holds the revert regexes the
same way, over every sigil, every shape of code or type and of scope, and
every number of reverts (mutation rows
`presets-revert-scope-class-drifts-in-one-preset.patch` and
`presets-revert-reads-only-letter-codes.patch`). So a ruling that changes one
preset lands in both, and one that changes a class inside a masked line adds its
sample there for every preset — a sample is all that holds those lines.

**`--conventional` is Conventional Commits with the sigil before the colon.**
`--conventional` is therefore Conventional Commits with the sigil before the
colon, over the presets' lowercase classes (a `[a-z]+` type and a `[a-z0-9-]+`
scope, stricter than the spec, which makes its units case-insensitive and asks
only that a scope be a noun): the spec's own `feat!:` reads as `!` unchanged, a
sigil-less `feat:` is refused at exit 3 by both hook modes, `lint --range` and
`bump`, and a `BREAKING CHANGE:` footer is prose — `fix~:` over one folds patch,
silently (measured 2026-09-29; lint has no taste, below). That is the grammar
epic e-qzpz ratified: the sigil is the only version input, a prefix — a
conventional type included — is for the reader, and profiles and footer parsing
are gone. `--conventional` was sketched with a mandatory sigil group from the
start (t-w7dv), refusing a sigil-less `feat:` is the write-it-down half of the
sigil's job (`TestConventionalPresetGrammar`), and the preset exists for
repositories that cannot take gitmoji, not to align with Conventional Commits
(epic e-b3t3: no obligation to).

**Plain Conventional Commits is deliberately absent.** Plain Conventional
Commits — the type deciding the version, the footer raising it — is absent with
the reason, so nobody re-files it as an oversight. It ships neither as a third
preset nor in `--conventional`'s place, and no copy of its patterns is kept in
prose: a pattern block no loader reads is a copy that drifts, as the packages
paragraph did between the presets until one embedded snippet replaced the copies
(#228).

A repository's own file may still say it — a `(?s)` footer pattern, a `!:`
capture, fixed sigils on `feat` and `fix` and a none-folding catch-all read the
spec's version rules (`feat` minor, `fix` patch, `feat!:` and a footered `fix:`
major, `chore` none — measured 2026-09-29) — and "readable from the file alone"
(§3) is no objection: it bars verdict inputs outside the file, and patterns are
inside it. What keeps the block out of every file `init` writes is what it
brings back, each measured on it the same day. Its catch-all folds a typo'd or
unmarked type as a silent none: `feta: add the export command` and
`refactor: rename the public Parse API` lint 0 and bump none with nothing said,
the hole the window's retirement took out of the presets, where `--conventional`
refuses the first at 3 and folds `feta^:` minor — which is why its type word may
be free. Closing the catch-all means listing the types, v1's table moved into
the file. Its footer read is the regex over the raw message §3 rejects as a
trailer parser: a `BREAKING CHANGE:` line inside a body paragraph releases a
major, and the spec's own token is no git trailer (the space — git's trailer
reader takes the line for prose, git 2.54), so written in a trailer block git
did not write into it voids the block and the release line drops its
`$coauthors` credit; beside a `Signed-off-by:` the block stands by the 25% rule
(§3) and the footer alone is dropped. It has no `%`, so a 0.x repository could
never say 1.0 (`feat%:` refused, `feat!:` at v0.4.2 reads v0.5.0), and adding
one sets a sigil beside the implied levels — two spellings of one version. Nor
does it read the spec as written, the case for putting it in `--conventional`'s
place: over the presets' classes `Feat:`, `FEAT:`, `feat(API):` and
`feat(ui/button):` are refused, as `--conventional` refuses them with a sigil,
where the spec makes its units case-insensitive and leaves a scope's spelling to
the noun it names.

A repository that keeps plain Conventional Commits writes those patterns into
its own file and owns what they fold (a catch-all is legal — lint has no taste).
No consumer was waiting: every fleet `glyph.toml` is the gemoji grammar
(measured 2026-10-04 on each unarchived akira-toriyama repository's default
branch through the GitHub API: 38 commit one, all `style = "gemoji"` with no
type group, and 3 commit none), and the motive — running beside another
repository's convention unchanged — left with the outreach path declined on
2026-09-15 (t-9q9h).

glyph read it once, as the v1 grammar's conventional profile (tag v2.1.0: an
embedded table, `feat` minor, `fix`, `perf` and `revert` patch, the other seven
types none, footers parsed), and v2 deleted the table with the footer parsing
(glyph#187, tag v3.0.0).

**A `warn` message is surfaced wherever the pattern wins a verdict.** A pattern
may carry **`warn = '<message>'`** — a message the file's author wrote for a
commit's author, for a pattern that is legal but undesirable. The verdict is
untouched; the message is surfaced **wherever the pattern wins a verdict**: lint
(`--range`, `--stdin`/`--message`, `--pr`, both hooks) annotates it per commit,
and the fold puts it on the commit's row in the machine verdict (`bump --json`'s
`commits[].warn`), which `bump`, `release` and both of `preview`'s folds each
announce. The invariant is deliberate — a warning loud at one gate and silent at
another teaches the reader that the loud gate is noise.

**Under `[[packages]]` the preview announces a warning once per participating
commit.** Under `[[packages]]` the preview announces it over the pull's whole
listing, once per participating commit: announced per touched line, a warned
commit on no line was silent there while the single line's preview and packages
`bump` said it, and one on two lines was said twice (measured 2026-10-05,
`TestPreviewPackagesWarnsEveryParticipatingCommitOnce`; mutation row
`preview-packages-warns-per-touched-line`). Its pending walk — the
already-merged commits — is announced the same way, over the walk's union once,
as packages `bump` folds it: per walked line a merged warned commit was said 0,
1 and 2 times on no line, one and two (measured on c89ea08 and again on 284d25a
by the same test's merged cases; mutation row
`preview-packages-warns-merged-commits-per-walked-line`).

**`warn` on a `skip` pattern, or an empty `warn`, is a load error.** `warn` on a
`skip` pattern is a load error (a skipped commit is outside every verdict, so
the warning would fire for nobody), and so is an empty `warn`.

**The v1-acceptance window is retired.** (t-j4c5, ships as v4.0.0; ratified
2026-09-16, reaffirmed 2026-09-24: zero migration debt, breaking changes
accepted) `init --v1-window`, the embedded snippet and glyph's own window
block are gone — `glyph.toml` here is the bare gemoji preset, byte for byte
(`TestGlyphOwnConfigIsTheGemojiPreset`), and a sigil-less subject is a violation
under the shipped grammar (mutation row
`gemoji-preset-grows-an-acceptance-window.patch`). A repository still carrying
the block deletes it once its own walk base clears its pre-sigil history, and
until then its verdicts do not move: the window was config, never binary. `warn`
stays — a grammar key any pattern may carry, published in the machine verdict,
not the window's private hole.

The `warn` key was made for the **v1-acceptance window** (t-37xj): the migration
pattern that accepted a sigil-less gitmoji subject as `=` none while the fleet's
histories still held pre-sigil commits, where before the warning a forgotten
sigil passed lint green and folded silently — measured on dotfiles as a release
that simply stopped (v1 verdict v1.0.0, v2 verdict none, nothing said). The
block's own trigger — every commit behind the release walk's base carries a
sigil — was met here at v3.3.1.

**An unlandable message may be WRITTEN but must never LAND.** (t-t84a) A pattern
may carry **`unlandable = '<reason>'`** — a message that may be WRITTEN but must
never LAND. Every gate that judges a commit which already exists reads it
exactly as a message no pattern claims, with the reason in place of the no-match
sentence: `lint --range` and the pre-push hook report a violation, `lint --pr`
refuses the title, the fold refuses the range (Q2, §3) — and `notes` with it, on
every source (§4.1, rule 3) — and `exclude_authors` still comes first: an
excluded author's is never judged, and the notes render its raw first line in
author sections only. Only the commit-msg hook's modes (`--stdin`, `--message`)
let it through, at 0, printing the reason and that the later gates refuse it —
an argued gap between the hook and CI (§2.1).

**`Match` reports an unlandable match in the UNMATCHED shape.** `Match` reports
it in the UNMATCHED shape on purpose (mutation row
`config-unlandable-lands-in-history.patch`): every history consumer already
refuses that shape and already checks `exclude_authors` first, so one that never
reads the reason still fails closed, where a matched shape would have handed the
fold a zero sigil — a silent none — wherever a consumer missed the new arm.

**An unlandable claim beside `skip`, `warn` or a fixed sigil, or with an empty
reason, is a load error.** It contradicts `skip`, `warn` and a fixed
`semver_sigil`, each of which would give the match a second answer, and an
empty reason: all load errors.

**Skipping `amend!` drops the only commit carrying the new sigil.** The key was
made for git's `amend!` subject, the first case where a skip's safety property
failed; `fixup!` and `squash!` are the second (below).
`git commit --fixup=amend:<c>` and `--fixup=reword:<c>` write
`amend! <subject>`, and `rebase --autosquash` REPLACES the target's message with
the amend! body — unlike `fixup!` and `squash!`, whose target keeps its subject,
and with it its sigil. Skipping amend! (the presets did, glyph#241 until t-t84a)
dropped the only commit carrying the new sigil: `:bug:~ fix b` plus a reword to
`:boom:! fix b` folded to patch with every gate green, while the history
autosquash writes folds to major. Leaving it unmatched refuses it at the hook
too, which forces `--no-verify` for a subject git spells itself — the reason
`skip` exists. `TestUnlandableAmendEndToEnd` asks git for every step: the
installed hook on both `--fixup` forms, the range gates on the history git
recorded, and the verdict after a real `rebase --autosquash`.

**The presets claim `amend!` as unlandable, one release after the key.**
(`TestPresetsNeverSkipAmend`, `TestShippedPresetRefusesAnUnsquashedAmend`,
`TestInstalledHookGatesRealCommits`; mutation row `presets-skip-amend.patch`) A
key only works where the binary reading the file knows it: glyph's own CI runs a
pinned release, `glyph.toml` here is the gemoji preset byte for byte, and a
release older than the key refuses the whole file at exit 2. So v4.2.0 shipped
the key with the presets leaving `amend!` unmatched — every gate refusing it,
the hook included, v4.1.0's behaviour — and the presets claimed it only once
every pin that reads a preset-derived file read a release carrying the key.

**The presets claim `fixup!` and `squash!` as unlandable too.** (t-mfny,
ratified 2026-09-29; `TestPresetsNeverSkipAutosquashArtifacts`,
`TestPackagesFixupIsUnlandableEndToEnd`,
`TestShippedPresetRefusesAFixupAutosquashCannotFold`, `TestLintRange`,
`TestInstalledHookGatesRealCommits`; mutation row
`presets-skip-autosquash-artifacts.patch`) They were skipped on the argument the
preset's own comment gave: `rebase --autosquash` folds each into its target with
the target's subject, and so its sigil, intact — "the one property that makes a
skip safe". But a skip answers for the commit before that fold, and for good
when autosquash never reaches the target, and two cases break it (measured on
git 2.54 with the presets as they stood at adfc5e1). Under `[[packages]]` a
commit's files decide which lines it moves, and a skip's are never asked for
(§4.1): `:sparkles:^` touching `a/` plus a `--fixup` touching `b/` linted green
and bumped `a` minor and `b` none, while the autosquashed history moves both to
minor — and a squash-merge fleet's walk folds exactly the pre-squash commits
(§4), so `b`'s change shipped unversioned with every gate green (the same pull
squash-merged and walked by `bump --since-tag` over a stand-in API answered the
first line's tag alone; with the claim it refuses at 3, naming the wedge's
escape at the merge point). On one line, a `fixup!` whose target is outside the
commits autosquash rebases — already released, already on the branch a topic was
cut from, or on the parent topic a stacked branch was cut from — survives
autosquash untouched and was skipped: `lint --range` 0 and `bump --range` "no
release: 0 commit(s)", its change shipped as a silent none. That is the `amend!`
case (t-t84a) over again — a skip whose safety property fails — and it gets the
same answer.

Rejected: claiming the pair only under `[[packages]]`, as a commented claim for
the adopter to uncomment — the single-line leak is real without any package, and
glyph's own packages fixtures (`testutil.PackagesSnippet`) declare
`[[packages]]` by appending to a generated preset, never by uncommenting its
block; placing a skipped commit by its files, as an `exclude_authors` commit is
placed — placement moves no version (the excluded-author analog: a bot's
`:arrow_up:^` touching `b/` leaves `b` at none, measured the same day); and
handing a `fixup!` its target's sigil — a second implementation of autosquash's
target search inside the fold, where attribution is per commit.

**The hook passes a `fixup!` or `squash!` with a reason that names both ways
out.** The hook still passes git's subject, with a reason that names both ways
out: run `git rebase --autosquash` before the history is pushed or merged, or
reword the commit with a sigil of its own when autosquash leaves it as it is,
its target outside the commits being rebased. Measured: the installed hook
passes the `--fixup` with the reason; on the packages history, the released
target, the topic branch and the stacked branch alike, lint and bump refuse at
3; the autosquashed packages history lints 0 with both lines at minor; and the
reworded commit lints 0 and bumps patch.

**The `fixup!`/`squash!` reason's reword condition is what autosquash did, not
where the target lives.** The first wording, "when its target is already merged
or released", named no escape for the stacked branch, whose target is neither
(mutation row `presets-fixup-reword-conditioned-on-place.patch`).

**`skip` keeps one meaning in the presets.** `skip` so keeps one meaning in the
presets — merge commits, whose diff is never read — and the binary still knows
no git spelling: a repository that skips the pair in its own file keeps that
decision.

**The price of refusing a `fixup!` is paid in the safe case too.** A `fixup!`
whose target sits in the same unreleased fold is refused until autosquash runs
(the one-line `fixup!` in `TestLintRange` is such a commit), in glyph itself and
in every file generated from here on, a fixture a harness generates at the ref
it tests included (glyph-livefire's `e2e-v2` arm (c) commits a `fixup!` into an
`init --gemoji` fixture built at its `glyph-ref`, `main` by default, and
asserted it skipped, so it moves when this reaches `main`, not at a release) —
no file already written moves (below) — and the hook's pass and the reason's
first escape keep that price to one rebase.

**The `amend!` claim reads the body, not the subject.** (mutation row
`presets-claim-any-amend-body.patch`) The body is what autosquash lands, so the
presets claim an `amend!` only when its body opens the way their first pattern's
subject does, and leave every other body unmatched — refused at the hook too.
The case that decided it: `--fixup=amend:<a fixup! commit>` prepares that
fixup!'s own line as the body, and autosquash lands it as the original commit's
whole message, `fixup! …` — which the skip of the day dropped (lint green, bump
none, the original sigil gone; measured on git 2.54), and which the claim above
now refuses at every gate with no autosquash left to fold it (a second
`rebase --autosquash` leaves it as it is; measured 2026-09-29): only a reword
gets it out. Claimed on the subject alone, the hook passed that commit with a
warning whose remedy produced it.

**A `squash!` then `amend!` chain is named at the hook alone.** One chain no
single message can show: after a `squash!` of the same target, git's sequencer
treats the `amend!` as a squash and APPENDS its body, so the target's old first
line lands unless the rebase's combined message is edited — lint green, the old
sigil folded (measured on git 2.54). glyph folds what landed, so no gate can
catch it afterwards; the reason names the case at the hook, the one moment the
author can act.

**Nothing rewrites a `glyph.toml` already written.** Each keeps what its release
generated: v4.1.1's skips `amend!` (the silent fold above, until its repository
replaces the skip with the preset's block), every other release's before the
claim leaves it unmatched, refused at the hook, and every release's before
t-mfny skips `fixup!`/`squash!` (both leaks above, until its repository replaces
that skip with the preset's claim).

**`exclude_authors` removes a commit before its message is ever
matched.** **`exclude_authors`** removes a commit from lint and the fold before
its message is ever matched — the key exists for bots, whose messages are
exactly the ones the patterns do not describe. Whether such a commit appears in
the notes is `[[note.sections]]`'s decision alone (§3), and under `[[packages]]`
which lines' notes is its files' (§4.1).

**An empty `exclude_authors` entry is refused at load.**
`lint --message` has no commit and judges under an empty author, and so does the
commit-msg hook under `git merge`, the one path that exports no
`GIT_AUTHOR_NAME` to it. Every `git commit` — `--amend`, `--author=`, `-C`, a
rebase reword — exports the author it will record, and `lint --stdin` judges
under that one, skipping an excluded author's message as `--range` skips the
commit (t-cgz9; measured on git 2.54 and 2.56: before, the hook refused at 3 a
dependabot commit `--range` skipped at 0). When the hook judged every message
under the empty author, `exclude_authors = ['']` excluded all of them —
measured, a message matching no pattern exited 0 with that one entry present and
3 with it removed. The reason holds, narrower: the entry would still turn the
gate off for every merge the hook judges and every `--message`, and a stray
comma turning the gate off silently is the shape this file refuses everywhere
else.

**The author an entry is compared against is read from git whole.** (t-esm5) The
author it is compared against is read from git **whole**. The fields are framed
by NUL, the byte no field can hold and the one the record framing already rested
on, and a record whose SHA and parents are not full object names fails the read
at 4 rather than reach a gate shifted (mutation rows
`gitsource-log-fields-framed-by-a-byte-a-name-holds.patch`,
`gitsource-log-believes-a-misframed-record.patch`). Full object names, not
SHA-1's 40 digits: glyph reads SHA-256 repositories and did before the check
(`gitsource-log-refuses-sha256-object-names.patch`). `git log`'s fields were
framed by the unit separator, a byte git keeps inside a name, so a contributor
named `dependabot[bot]<US>x` shifted every field by one, read as
`dependabot[bot]` and was excluded at exit 0 — measured, and a check of the
parents field alone still passed the same name with an empty email or a 40-hex
one (the record then carried the author's address after the name; it carries
none since t-v784, because nothing may read one — §3).

**`git log` runs with `--no-show-signature`.** Because the check that a
record's SHA and parents are full object names refuses any byte git writes
outside a record, `git log` runs with `--no-show-signature`: under
`log.showSignature` git prints each signature's verdict ahead of the
commit's record even under `--format`, and every history read of a developer who
signs failed at 4 — which the installed pre-push hook lets through (measured;
`gitsource-log-shows-signatures.patch`).

**`i18n.logOutputEncoding` and `column.ui=always` are held out of the parsers
too.** Two more display settings reached a parser the same way and are held out
the same way (t-esm5, measured 2026-10-05 on git 2.54). `i18n.logOutputEncoding`
re-encodes what `git log` prints and `diff-tree`'s `%P` header with it: under
UTF-16 every history read failed at 4, and under ISO-8859-1 `notes` wrote a
subject's Latin-1 bytes into the release body, so both reads name
`--encoding=UTF-8`. And `column.ui=always` columns `git tag --list` even into a
pipe: a row of tags read as one name that parses as no version, so the step base
fell to v0.0.0 — `bump --range` printed v0.0.1 with nothing said where the
answer is v0.1.1, and a bare `--since-tag` warned that HEAD's history holds no
version tag and walked the whole of it — and the listing runs with `--no-column`
(mutation rows `gitsource-log-reads-in-the-configured-output-encoding.patch`,
`gitsource-diff-tree-header-reads-in-the-configured-output-encoding.patch`,
`gitsource-tag-listing-follows-column-config.patch`).

**Lint has no taste.** (mutation row `config-lint-grows-a-taste.patch`) A
message either matches a pattern and yields a sigil, or it violates. Which
combinations are wise (`:memo:!`) is the author's call — glyph parses and
computes, it does not opine. The retired v1 rule vocabulary (uppercase subject,
trailing period, footer discipline, merge-candidate rules) is gone with the
grammar that defined it.

**Lint warns about a message that tells GitHub to start no workflow.** (t-bdrz)
GitHub's docs ("Skipping workflow runs") list five strings: `[skip ci]`,
`[ci skip]`, `[no ci]`, `[skip actions]` and `[actions skip]`. While the last
commit pushed carries one, no `push` and no `pull_request` workflow starts. A
commit whose body only quoted `[skip ci]` in a code span did that to its own
pull request (f102e73, 2026-12-29), and nothing said so before the push. So
`--message`, `--stdin`, `--range` and the pre-push hook warn about a commit
message that carries one (`TestLintWarnsOnASkipInstructionAndKeepsItsVerdict`),
and `--pr` warns about a title that a squash merge lands
(`TestLintPRWarnsOnATitleThatCarriesASkipInstruction`).

**The skip warning refuses nothing.** (mutation row
`lint-skip-instruction-refuses-the-commit.patch`) Some commits mean the skip,
and which workflows start is not what a pattern file judges. It is said on a
refused message too, so that the author fixes both at once (mutation row
`lint-skip-instruction-waits-for-a-clean-message.patch`).

**The skip warning matches the bytes GitHub obeys.**
(`TestLintReadsASkipInstructionAsGitHubDoes`, mutation row
`lint-skip-instruction-read-in-any-case.patch`) Measured 2026-12-29 on
glyph-livefire, one pushed branch per message. Each of the five strings stopped
the run, in the subject, in the body and inside a code span. `[SKIP CI]`,
`[Skip CI]`, `[skip-ci]`, two spaces between the words, a line break between
them and the words without brackets each started it. Only the last commit of a
push counts: with the string one commit below the tip, the run started. A squash
merge brings it to the tip. glyph-livefire#340 carried it in the body of the
first of two commits, glyph-livefire#341 in the title, and neither landed commit
started a `push` workflow; glyph-livefire#339, the same pull without it, started
one.

**The `skip-checks` trailer is left out of the skip warning.** The docs list
`skip-checks: true` as another way to skip. GitHub obeyed it only as the last
line of the message with two or more blank lines right above it, in lower case;
below one blank line, beside another trailer and inside a sentence it started
the run (measured the same day). git's default cleanup folds blank lines into
one, so nobody writes that form without meaning it, and the warning is for the
author who did not mean it.

**A squash body edited at the merge gets no skip warning.** Under
`COMMIT_MESSAGES`, the setting doctor holds a repository to (§7), the squash
body is the pull's commit messages, and `--range` and both hooks judge each of
them. Text typed into the merge box or given to `gh pr merge --body` exists in
no commit until it lands, and the run that would read it then, `lint.yml`'s push
arm, is one the string stops. The string stops `lint.yml` on a pull request too
while the last commit carries it: there the two local hooks are what says so,
and `lint.yml` names the commit once a later one is pushed.

**A refusal quotes the form.** (mutation row
`lint-violation-forgets-the-form.patch`, t-s1q0) The no-pattern-matches
violation carries the first line of `commit.template` verbatim — `write it
as <:code:>[(scope: a-z 0-9 -)]<semver_sigil> <subject> (commit.template in
glyph.toml) with a semver_sigil of = none / ~ patch / ^ minor / ! major / %
promote to 1.0.0` — so the refused author is told the shape instead of
re-deriving it from the winning regex on every failure (measured: the envelope
said only "see glyph.toml", while the window warning then sitting next to it
already spelled the line).

**The template stays unparsed.** glyph quotes it, it does not interpret a
placeholder, and a file with no `[commit]` block gets the bare pointer.

**The presets' form line names the scope's alphabet in the scope's place.**
(t-rpqp) The alphabet lived in the regex alone, so a `(Foo_Bar)` scope, a space
before the sigil and none after it all drew
`write it as <:code:>[(scope)]<semver_sigil> <subject>`, a form the refused
message already fits to the eye (measured 2026-11-04 at 2f9428a and v6.1.0: one
detail for all four inputs). The spacing the line already shows answers the
other two, so no part of the refusal is computed from the regex — a
longest-matching-prefix diagnosis and a per-part schema key were both more
mechanism than the problem (`TestPresetFormNamesTheScopeAlphabet`, mutation row
`presets-form-forgets-the-scope-alphabet`).

**`[commit]` carries only `template`.** (t-85y9; ruled 2026-10-06 in epic
e-13fj, a major) The `style` label named a grammar the patterns alone decide.
The `style` label every preset wrote beside `template` through v5.1.0
(`"gemoji"`, `"conventional"`) left the schema and both presets because nothing
ever read it: at every tag from v3.0.0 to v5.0.0 its only mentions in non-test
Go code are the two struct fields it decoded into, and v5.0.0 built from its tag
lints alike with the line deleted from the gemoji preset — 0 on a valid subject,
3 on a violation (both measured 2026-10-21, `git grep` over the tags and
`lint --stdin` in a throwaway repository). Nothing stands in for it — no
special-case message, no shim, no schema bump: `schema = 1` stays, because no
key a valid file needs changed its meaning.

**The strict loader refuses `commit.style` as every undeclared key.** The strict
loader refuses `commit.style` as it refuses every key the schema does not
declare, by the path go-toml reports for it (a key inside an inline table comes
without its parent; the quoted context below the line still marks where it sits)
(`TestLoadRefusesTheRemovedCommitStyle`; mutation row
`config-still-takes-the-removed-style-key.patch`), under a hint that names no
direction (`a typo, or written for another glyph version`) — a key a newer glyph
introduced and one an older glyph wrote reach the same refusal (mutation row
`config-unknown-key-hint-guesses-newer.patch`). A file that still has the line
does not load: every verdict command exits 2 naming the key
(`TestLintCannotLoadAConfigStillCarryingCommitStyle`), and `doctor`'s
`glyph-toml-loads` fails at 3 with the same error
(`TestDoctorFailsAConfigStillCarryingCommitStyle`).

**Deleting the `commit.style` line is the whole migration, and it precedes the
pin.** A repository's file drops it before its pin moves to this major (t-85y9).

**A captured group is the author's text, and it renders as prose — the scope
included.** (ruled 2026-09-29, t-0j9r) `notes.renderLine` hands every
placeholder but `$author` to `markdown.Line.Prose`: the value is flattened as it
arrives, then the prose escape and the mention fence run over the assembled line
(the order is argued at `markdown.Line`). A `<` a pattern captured is escaped
exactly as a `<` in a subject is, and an at-sign is fenced exactly as one there
is. The incident behind the ruling is v1's: a scope slot
that took anything but a parenthesis let `fix(<i title="x">): …` lint clean and
put a live tag into a release body (#61). v2 imposes no shape on a group, so
those bytes reach the renderer wherever a repository's own pattern captures them
— the presets cannot (their scope group is `[a-z0-9-]+`, and
`:bug:(<i title="x">)~ fix it` is refused at 3 under the gemoji preset).
Measured 2026-09-29 through `glyph notes` on a throwaway repository capturing
`\((?P<scope>[^)]+)\)` under `line = '- $[**$scope:** ]$subject'`, each line
then rendered by GitHub (`POST /markdown`, mode gfm):

  ```
  - **\<i title="x">:** fix it      the tag renders as its own text
  - **`@x`:** fix it                the handle is code, not a mention
  - **readme`:** credit ``@alice`` and ``@bob`` for the fix
                                    the fence is sized over the line: no mention
  - **_x_:** fix it                 emphasis works: an italic x
  - **a*b_c:** fix it               opens no emphasis: renders as typed
  - **grid-1f-4:** fix it           byte-identical
  ```

Unescaped, the first line's tag is live and leaks past the list item's `</li>`.
(Test `TestRenderLineEscapesTheScopeAsProse`; mutation row
`notes-placeholder-values-render-raw.patch` — with every value passed raw,
nothing else in `go test ./...` fails.)

**A value at a block start opens no block.** (t-t10s, 2026-11-04) The head of a
list item is a block start as much as the head of a line is, so a template's
opening `- ` protects nothing, and every shipped template puts `$subject` right
behind one. A matched subject opens with its gitmoji, its type word, `Revert` or
`Reapply` under the presets, none of them an opener, but the raw-line fallback (§3) binds
the whole first line of a commit an `exclude_authors` author names, and that
name is git's free-text `%an`. Measured at 2f9428a through
`glyph notes --range`, then `POST /markdown` on each line and on the body inside
the preview's `<details>`: `## Breaking Changes` under the name
`dependabot[bot]` passes `lint --range` at 0 and renders `<ul><li><h2>`, and a
fence swallows the credit into `<pre lang="dependabot[bot]">`. So the prose
escape takes a fifth rule, at `markdown.Line` for every caller: past the
containers the template wrote in full, the opener a value would write there
takes a backslash (`blockOpenerAt` holds the shapes and the measurements; tests
`TestProseAtABlockStartOpensNoBlock`,
`TestGroupFallbackOpensNoBlockBehindTheBullet`,
`TestNotesFallbackOpensNoBlockBehindTheBullet`,
`TestPreviewNotesFallbackOpensNoBlockBehindTheBullet`; mutation row
`prose-at-a-block-start-opens-a-block.patch`), and it reads a shape rather than
a byte because a leading `*x*`, `_x_`, `~~x~~` or code span must keep rendering
(mutation row `block-rule-kills-inline-syntax-at-a-value-head.patch`).

**An indent no backslash reaches is dropped by `Line.Prose`.** That costs
nothing: a paragraph's leading blanks do not render (mutation row
`prose-keeps-its-indent-at-a-block-start.patch`).

**A template's own opener stays the template's.** `## $subject` is its heading.

**Under a template with no bullet too, a value opens no block.** Setext
underlines and table delimiter rows are included. Both need a line of text above
them in the same paragraph (`a\n===` renders `<h1>`, `a\n---:` a table with `a`
as its header), which a `Line` does not see, so both are escaped wherever a block
can start (`TestProseAtABlockStartOpensNoBlock`; mutation row
`table-delimiter-row-opens-a-table.patch`).

**`internal/markdown` reads one line.** (t-9xr0, 2026-12-29) No byte of an
assembled line is a line ending: `Line.Prose` flattens every value, and the
loader refuses one in `note.line` (§3, "The `note.line` template is one line"),
the only text a caller hands `Line.Raw`. So the span scan, the mention fence and
the block rule each read the string once, as one inline context, and `Line`'s doc
states the contract. Until that refusal the package followed a template across
its line endings: a paragraph scan, a second pass of the mention fence, a span map
read before and after it, and block openers for a value inside a span that crossed
into its line. That code still misread the four shapes §3 lists, and once no
`note.line` reached it, it was deleted. The notes did not move: the same bytes
before and after for 14,132 author and subject pairs of 49 clones under each of
the three distinct `note.line`s their `glyph.toml`s hold, and for 39 million lines
of random values under 196,963 random templates that load. A `note.line` that may
hold a line ending again would need a block parser, not the deleted code.

**At a list item's own head the backslash goes between the brackets.** GitHub's
task-list filter is the one opener-shaped thing that reads rendered text rather
than source: `- \[ ] ship it` renders a checkbox, `- \- \[ ] y` one with the
bullet deleted, `\[ \]` and `\[&nbsp;]` a checkbox still, and `\[\ ]` the text
`[\ ]`. So at a list item's own head, and nowhere else (not behind a quote, not
in a cell, not on a continuation line, each measured as text), the backslash
goes between the brackets (`taskItemAt`), the one escape that prints (mutation
row `task-list-marker-renders-a-checkbox.patch`). The filter's blanks are
Unicode's: a tab, a form feed, U+00A0 or U+3000 between the brackets or behind
them renders a checkbox as a space does, and `taskItemAt` reads that measured
class at each of its positions (its second table).

**A character reference a value completes is the value's.** (t-39hk, 2026-11-09)
The entity rule escapes the `&` when any byte of the reference through its `;`
is prose, as the scheme rule reads the whole `http://`. Read at the `&` alone it
left a template's `&` to the value behind it: under `line = '- &$subject'` a
subject `#x40;octocat now` reached the notes as `&#x40;octocat now`, under
`line = '- &#$subject'` a subject `64;octocat split` as `&#64;octocat split`,
and GitHub linked @octocat under both (measured through `glyph notes --range`
and `POST /markdown`). Rejected: the loader refusing a literal that ends in `&`
before a placeholder — it misses `&#` before `64;` unless it learns the
reference grammar, and it adds a refusal for a construct the escaper's standing
rule already covers (a construct straddling prose and the template's markup is
escaped at whichever byte the rule fires on). Test
`TestAReferenceAValueCompletesIsEscaped`; mutation row
`entity-a-value-completes-stays-live.patch`.

**`-` behind a line's head and `@` stay unescaped, deliberately.** The prose
rules test neither. `-` is a list, setext or thematic-break marker only at a
block start, which the rule above answers, so escaping it anywhere else would
put a backslash into the raw source of every kebab-case scope for nothing
(`grid\-1f\-4` renders as `grid-1f-4`). `@` is the fence's: a backslash does not
disarm a mention (`credit \@octocat` renders a live one), and one in front of
the at-sign makes the fence write a separating space so the backslash cannot eat
its opening backtick — the reader sees `\ ` before a code-font handle (measured
on a `(\@x)` scope, the bytes escaping `@` would write).

**The plain-text route is deleted, not revived.** (`Line.Text` and `escapeText`,
t-0j9r) v1 rendered the scope through a flat escaper that backslashed every
ASCII punctuation byte but those two, on the argument that a scope is data and
no grammar applies to it. v2's renderer (#185) sent every value through `Prose`,
and once v1's renderer left with #187 nothing called the route again. Reviving
it would need the renderer to tell data from prose by a group's NAME — the
pattern file's to choose, and `scope` means something only to attribution (§4.1)
— while the presets carry the scope inside `$subject`, the whole first line
(§3), where it is prose regardless. And it would add fidelity, not safety: prose
already disarms the incident's whole class, and the two policies part only where
prose leaves an emphasis or code-span delimiter live, as it deliberately does
for the author's markup — `_x_` renders italic and `~x~` struck; a lone `*`
pairs with the template's own `**` (`**x*:** fix it` rendered an italic `x:` and
a stray `*` with no bold, where the plain-text route's `x\*` kept the bold —
measured 2026-10-04); and a backtick pairs with one in the subject (`` (a`b) ``
before ``fix `it` now`` put the stretch between them in code font and broke the
bold). None of that injects structure, points anywhere the author did not write,
or steals the fence's delimiter (escape.go's theorem), so the price is
rendering, paid only by a repository whose own pattern captures such bytes —
accepted.

**Load errors are never repairs.** Unknown keys, an unknown `schema`, an
uncompilable pattern, a malformed `note.line`, a `note.line` that holds a line
ending, opens with no list-item marker, puts `<` at a block start or leaves a
construct open where a placeholder begins (§3) and a section that does not state
exactly one axis are LOAD errors, never repairs (mutation row
`config-unknown-schema-accepted.patch`): this file decides CI verdicts, and a
silently-misread key is a silently-changed verdict.

**A key is the schema's spelling byte for byte.** (t-xppw) The loader walks the
generic map the same bytes decode to, where every key keeps its bytes, against
the schema structs' tags, and refuses every key whose bytes are not a tag —
naming it as written and the spelling to write, a miscased table's keys with it
(`TestLoadRefusesAMiscasedKey`, `TestLintCannotLoadAMiscasedKey`; mutation row
`config-folds-a-miscased-key-onto-the-schema`). Exit 2 like every load failure,
so the commit that fixes the file gets through the hooks. go-toml binds a key to
a field without case once no tag matches it exactly, and its strict mode reports
only a key no field claims, so at 2f9428a `Skip = true` skipped the commit,
`[[Patterns]] PATTERN` was the grammar, `[Note] Line` rendered the body,
`[[Packages]] PATH` declared a line, and `skip = false` followed by
`Skip = true` read as skip while the reverse did not (measured 2026-11-04,
go-toml v2.4.3) — a key read by a spelling the author never wrote, the exact
misread above.

**No fold decides whether a key passes.** One names the spelling to write, and
it is go-toml's own (`strings.ToLower`), not `strings.EqualFold` — the two part
at U+0130 `İ`, which go-toml lowers to `i` and EqualFold does not match to it,
so a walker that looked fields up through EqualFold and walked past a key it
could not bind let `"skİp" = true` bind skip unrefused (measured 2026-11-08;
U+212A KELVIN SIGN both reach; mutation row
`config-key-walker-skips-a-key-its-own-fold-cannot-bind`).

**Config resolution is one file per checkout.** Config resolution is one file
per checkout: the `glyph.toml` at the top level of the working tree the command
runs in (ratified Q1 — a config change reinterprets past commits, accepted). The
commit-msg hook, CI and a subdirectory shell all read the same file by
construction, and `init` writes that same file: it asks git for the top level as
every other command does and writes there from any subdirectory. Measured before
(t-f2cb, 2026-09-29 and 2026-10-04): from a subdirectory `init` wrote
`sub/glyph.toml` at exit 0, a file no command reads, and the missing-config
refusal's remedy — run `init` — sent the author back to the same command; with
`glyph.toml` already at the top level, an `init` from a subdirectory wrote a
second one there at exit 0 (`TestInitWritesTheTopLevelFromASubdirectory`;
mutation row `init-writes-the-current-directory`).

**`init` falls back to the current directory only outside a checkout.** It falls
back to the current directory only where git itself answers "not a git
repository" (outside a checkout; read under `LC_ALL=C`, since git translates it)
— never because a signal interrupted the question, which exits 130 with nothing
written (`TestInitInterruptDuringTopLevelReadWritesNothing`; mutation row
`init-reads-a-toplevel-interrupt-as-outside-a-checkout`), and never because git
failed some other way: a repository git will not read (dubious ownership, a
broken `.git/config`) or no git at all **exits 4** with git's message and writes
nothing. Falling back there wrote `sub/glyph.toml` at exit 0 — the same inert
file — for both measured shapes (ca118a8;
`TestInitCannotRunWhereGitWillNotReadTheRepository`, mutation row
`init-writes-where-git-will-not-read-the-repository`).

**Inside a git directory `init` refuses at exit 2.** Inside a git directory (a
checkout's `.git`, a bare repository) git names no top level either, and
`init` **refuses at exit 2**, naming the work tree: falling back there wrote
`.git/glyph.toml` at exit 0, a file no command reads, while `lint` at the top
level still said there was none (measured on c89ea08;
`TestInitRefusesInsideTheGitDirectory`,
`TestInitInterruptDuringGitDirReadWritesNothing`; mutation rows
`init-writes-inside-the-git-directory`,
`init-reads-a-git-dir-interrupt-as-no-repository`).

**Where there is no work tree, a verdict command answers usage.** The verdict
commands ask the same probe (`internal/cli: checkoutTop`), and answer the two
places `init` tells apart as the caller's: outside a repository and inside a git
directory there is no work tree to read, which is where the caller ran glyph —
usage (2) — and `hook install` refuses outside a repository the same way (inside
`.git` the hooks directory is git's own answer, and `--print` needs no
repository). `init` itself refuses only the git directory: outside a repository
it writes `./glyph.toml` at 0, being the one command for which that place has a
use — it creates the file the others read. Git was reached and said so, so these
are not the no-answer code; a repository git will not read (dubious ownership, a
broken `.git/config`) stays 4 with git's message on every verdict command and on
`hook install` (ruled t-ckvh, 2026-11-08; measured at 2f9428a:
`lint --message=x`, `bump --range a..b`, `release --dry-run --repo o/r` and
`hook install` outside a repository all answered git's 4, `init` 0;
`TestOutsideARepositoryIsUsage`, mutation rows
`outside-a-repository-is-gits-failure` and
`unreadable-repository-is-the-callers-place`).

### 2.1 The text the rules judge — git's cleanup

A rule is only as good as the text it is applied to, and at the commit-msg hook
that text is **not** the message. git runs the hook BEFORE its own cleanup, so
the file still holds whatever the editor left: the template, the status block,
and under `-v` a scissors line with the entire diff below it.

**`cleanup.Apply` reduces the hook's file to the message git will record.** Only
the authoring path calls it (`--stdin`, and doctor's replay of it).

**Every reader of local history but the trailer parser judges the text
the hook judged.** A `--range` walk reads `git log %B`, which git has
already cleaned — into git's shape, not the hook's: git records a
cleaned message with a closing newline, and `cleanup.Apply` returns the
text without one. `gitsource` strips exactly that
one newline where it parses a record, so every reader of local history —
`lint --range`, the pre-push hook, `bump`, `notes`, `release` and `preview`'s
walk — judges the text the hook judged (the one reader of the other text is the
trailer parser, which reads `RawCommit.Recorded`, the record with its newline,
because git's end-of-message rules are byte rules — §3), and a verbatim message
keeps trailing blank lines of its own
(`TestEndAnchoredPatternGetsOneVerdictAtTheHookAndInTheRange` asserts a matching
and a non-matching message at both gates; mutation row
`gitsource-log-keeps-the-record-newline.patch`). Go's `$` without `(?m)` matches
only at the very end of the text, so a pattern ending in `$` — the natural way
to say the sigil form is the whole subject line — passed a one-line subject at
the hook and refused the same commit at `lint --range` and `bump --range`
(t-3p3k, measured); and GitHub's copy of a message never carries the newline
(measured 2026-09-29 on glyph#246: af7ee18's local `%B` ends in one, its entry
in the pull's commit listing does not).

**The requirement is agreement between hook and CI, not tidiness.** The hook and
CI must reach the SAME verdict on one commit; a gap is glyph lying in one of two
directions, and the two are not equally bad. Blessing a message CI will reject
costs a round trip. Refusing one CI would accept costs the commit — the only way
past the hook is `--no-verify`, which turns the whole gate off.

**The pre-push hook only warns off the remote's default branch.** The cost of a
refusal, the commit, is why. Off that branch the finding is real but the
consequence is not — a repository's patterns may bless a WIP shape mid-branch
that its gate rejects at the merge — and refusing a legal mid-branch commit
would leave the branch unpushable without `--no-verify`.

**With no default branch recorded, the hook's warning names the consequence on
both kinds of branch.** (t-fxw8) A clone that records no default branch for the
remote cannot tell which kind of branch a push writes, so the hook blocks
nothing there (§7, "The pre-push check advises when a clone records no remote
default branch"). Its warning names what refuses the commits later on each
kind. On a pull request it is the commit-lint job. On the default branch it is
the release walk, which refuses them on every release until a release tag is
cut at or past them. Naming the commit-lint job alone was wrong for a push to
the default branch. That job's push arm annotates and exits 0 there (§6,
"`lint.yml` swallows exit 3 on its annotate-only push arm alone"), and the
release walk is what refuses the commit: measured 2026-12-09 on a
since-deleted harness, where one push of a commit no pattern claims left the
lint run green and the release run at exit 3
(`TestPrePushDefaultBranchUnresolvedWarnsOnly`, mutation row
`prepush-unrecorded-default-branch-promises-a-commit-lint-rejection`).

**The hook passes a message an `unlandable` pattern claims; CI refuses it.** One
gap is argued rather than accidental: a message an `unlandable` pattern claims
(§2). The hook passes it and CI refuses it, deliberately, in the direction this
section calls the cheaper one — blessing costs a round trip, refusing costs the
commit, and the message is one git spelled, so a refusal here could only be
answered with `--no-verify`. What keeps the gap honest is that the pass is loud:
the hook prints the file's reason and says the later gates refuse the commit
(`config.LintAuthoring`; mutation row
`config-unlandable-refused-at-authoring.patch`). doctor's hook probe judges its
message through the same function, since it must answer exactly as the fired
hook does. A repository whose patterns claim nothing as unlandable has no such
gap.

**Which cleanup runs is a per-commit question, and the hook can answer it from
four signals.** git has five modes and picks between two of them by whether an
editor will run; assuming the editor's cleanup is what made the hook and CI
disagree, measured on git 2.54 (`-F` with a `#` line as the subject: hook 0, CI
3; `-F` with an indented `  # why:` line above a footer: hook 0, CI 3 — both the
lenient direction, both measured under the v1 grammar, whose footer rule the
second case tripped). The first belongs to git's cleanup, not to any grammar, so
a v2 pattern file inherits it unchanged: under both shipped presets the `#`
subject is refused and the line below it accepted (measured 2026-10-21 with
`lint --message`). The second came from v1's comment match, which dropped an
indented `#` line git's strip keeps; the port matches comments at column 0 only,
so no mode the hook resolves drops that line, and no v2 pattern file inherits
the case. The signals a hook actually has follow, one block each.

**The `commit.cleanup` signal is read with `git config --get`.**

**The `commit.verbose` signal is read through git's own parser, on above 0.**
The parser is `git config --type=bool-or-int`, because `yes`, a bare key and
`1k` are git's to spell, and `--type=bool` reads `-1` as on where `git commit`
treats it as unset and does not cut (measured; mutation row
`cleanup-reads-commit-verbose-minus-one-as-on.patch`).
`git -c commit.verbose=true commit` reaches the hook as config, through
`GIT_CONFIG_PARAMETERS` (measured).

**The `GIT_EDITOR` signal is load-bearing only when git sets it to `:`.** git
sets `GIT_EDITOR` to `:` when no editor will run. Only that side is load-bearing
— with `core.editor` or `$EDITOR` supplying the editor git leaves
`GIT_EDITOR` **unset** in the hook, so unset must mean "an editor may run". Read
the other way, those developers get the whitespace branch, where the template is
never stripped and a message typed under it has the template's first comment
line as the subject the hook refuses.

**Which file the hook was handed is a signal: `MERGE_MSG` or `COMMIT_EDITMSG`.**
`git merge` (and `git pull`) hands it `MERGE_MSG`, and `git commit` — concluding
a conflicted merge included — `COMMIT_EDITMSG` (measured). The installed hook
redirects the file onto stdin (`<"$1"`), so its identity survives into
`lint --stdin`: the same file as `git rev-parse --git-path MERGE_MSG`, linked
worktrees included. A hook that pipes the message in instead gets `git commit`'s
reading.

**The hook resolves `commit.cleanup` × edited to a mode, and when to cut.**
Resolution, then, is `commit.cleanup` × edited → `verbatim` / `whitespace` /
`strip` / `scissors`, cut at the scissors line when `commit.verbose` is on, when
an editor ran for `git commit`, and in scissors mode with an editor — the only
cut under `git merge`, which cleans with verbose 0 whatever `commit.verbose`
says (`builtin/merge.c`). git cuts under verbose — `-v` or `commit.verbose`,
editor or not — and in scissors mode only with an editor (`cleanup_message` and
`get_cleanup_mode`, sequencer.c). That formula held in every cell of cleanup
source × message source × verbose source × where a typed cut line sits: 396
cells in the D10 design run (304 recorded, 92 aborted as empty) and 880 in its
review (593 recorded, 287 aborted), measured on git 2.54 on 2026-09-29, and the
48 cells `TestHookCutMatchesGit` asks of real git on every run.

The rule first ratified here said the cut was NOT applied without an editor,
generalising a scissors-mode measurement (`-F` records the cut line and
everything under it, still true); under `commit.verbose` git cuts an `-m`, `-F`
or `--amend --no-edit` message in every mode, and the hook judged the cut line
and all below it (t-3p3k; mutation row `cleanup-ignores-commit-verbose.patch`).
Read that way, a merge was judged as a commit: a typed cut line opening a
merge's message cut everything, and the installed hook stopped a merge git
records, under `commit.verbose` with `-F` and under `--edit` in the default mode
alike (measured; `TestInstalledHookJudgesAGitMergeByMergesCleanup`, mutation row
`cleanup-reads-commit-verbose-under-git-merge.patch`).

**The editor half of the hook's cut is a guess, and argued.** `-v` reaches no
hook, and under it git writes the cut line and the whole diff into the buffer
itself (every such buffer, measured), so a hook that cut only on what it can see
— git's own formula over the config — would judge that diff as the message of
every `git commit -v`: a `$`-anchored one-line subject refused at the hook
though git records exactly that one line (measured), and whatever pattern reads
past the first line — the presets' own `amend!` claim reads the body, and so
would a `(?s)` `warn`, `unlandable` or `skip` pattern — judged against code
(mutation row `cleanup-keeps-the-diff-git-commit-v-wrote.patch`). A cut line git
did not write is one the author typed, byte for byte.

**The hook-cut grid is asked of real git as TEXT, not verdict.**
(`TestHookCutMatchesGit`) Under a subject-anchored grammar a message and its
cut-short form get the same answer. `TestHookVerdictMatchesWhatGitRecords` stays
green under the old rule (measured); its `-v` row judges under a `$`-anchored
pattern and is the one row that fails under git's formula (mutation row
`cleanup-keeps-the-diff-git-commit-v-wrote.patch` names both tests).

**An unrecognised cleanup mode name warns and falls back.** git itself refuses
one for a plain `git commit`, `cherry-pick -e` and a rebase reword before any
hook runs (`Invalid cleanup mode`, measured), but a `--cleanup=` override on the
command line gets past it and the hook runs (measured) — and this hook forwards
only the lint gate code and waves everything else through, so failing there
would leave exactly those commits unlinted.

**The cleanup is a port of git's `strbuf_stripspace`, not an approximation of
it.** Two decisions are ratified by measurement, against the shape a reader
expects: this one and "The scissors line is matched exactly" (below). The port
strips trailing `" \t\r"` per line (git's own `isspace`: a `\v` is content),
collapses interior blank runs and recognises comments at **column 0 only**, by
the repository's own comment prefix. The port is held to `git stripspace` by a
differential test (`TestApplyMatchesGitStripspace`: every message of its table
under five prefixes — `#`, `;`, `//`, `.*`, `$` — in both whitespace and strip,
equal to `git -c core.commentChar=<prefix> stripspace` on the same bytes),
because every earlier approximation passed its hand-written cases.

**The scissors line is matched exactly.** git's `wt_status_locate_end` does a
`strstr` for one literal string, so a loose match cuts messages git records, and
everything below a stray cut line (footers included) vanishes from the hook's
view. A test drives a real `commit -v` under three comment prefixes and asserts
git still writes the prefix and that literal, because exactness fails the other
way if git ever changes it.

**The binary derives which cleanup runs; the pre-push hook computes no range.**
Deriving which cleanup runs inside the binary rather than in the hook script is
a rollout decision, and the pre-push hook is the same decision applied to a
bigger quantity — it computes no range at all, because a range computed by a
script nobody refreshes is a wrong verdict rather than a loud failure. The
script is a file installed once into each clone; had it been taught to compute
the mode, every already-installed copy would go on computing nothing until
someone re-ran `glyph hook install` there. It also keeps the hook's founding
property (§5): the hook holds no knowledge, it asks glyph.

**A per-commit flag on git's command line stays judged under the repository's
settings.** What stays wrong, and is not claimed fixed: a flag on git's COMMAND
LINE reaches neither the config nor the environment (measured), so the hook
judges a per-commit override under the repository's settings.
`git commit --cleanup=<mode>` is judged under `commit.cleanup`. The rest of what
stays wrong, and is not claimed fixed, is in the five blocks that follow: "`-v`
with no editor, and `--no-verbose` under `commit.verbose`, cut differently at
the hook", "Under an editor without verbose, outside scissors, only the hook
cuts at a typed cut line", "An exported `GIT_EDITOR=:` makes the hook judge the
template git strips", "The message encoding gap is stated, not fixed: glyph does
not transcode the hook's message" and "A git older than `core.commentString`
ignores the key the hook reads" (below).

**`-v` with no editor, and `--no-verbose` under `commit.verbose`, cut
differently at the hook.** `-v` with no editor cuts a typed cut line in git and
not at the hook, and `--no-verbose` under `commit.verbose` cuts at the hook and
not in git. Both move verdicts the expensive way. `--no-verbose` does under the
presets: a message opening with a typed cut line, in a mode that strips
comments, is recorded as the subject under it while the hook judges an empty
message and refuses — with an editor in the default mode (`commit.cleanup` unset
or `default`) or `strip`, and with an `-m`, `-F` or `--amend --no-edit` message
under `commit.cleanup=strip` (measured with the installed hook, `commit.verbose`
true or 2). `-v` does under a grammar that reads past the subject: with the
typed line below the subject, git records the subject alone, the hook judges the
lines under it too, and a `$`-anchored pattern refuses at the hook what the
range accepts (measured with `-m` and `-F`; under the presets' subject-anchored
grammar both answers agree). Neither refusal forces `--no-verify`: the author
typed the line and can delete it.

**Under an editor without verbose, outside scissors, only the hook cuts at a
typed cut line.** Under an editor with neither `-v` nor `commit.verbose`, in any
mode but scissors, the hook cuts at a line the author typed and git keeps what
is under it. Nothing the hook reads besides the message separates this from
`git commit -v`, where git does cut: `keep`, a typed cut line and a subject
record both lines without `-v` and `keep` alone with it, with the environment
and both config reads identical and the file differing only below the typed
line, by the block git writes there under `-v` (measured). Under a
subject-anchored grammar it moves one verdict — the typed line opening the
message in a mode that strips comments (default with an editor, or `strip`): git
records the subject under it, the hook judges an empty message and refuses, and
again the author can delete the line.

**An exported `GIT_EDITOR=:` makes the hook judge the template git strips.** An
exported `GIT_EDITOR=:` (`GIT_EDITOR=: git commit --amend`) is git's no-editor
marker to the hook while git runs its editor cleanup, so the hook judges the
template git strips (measured).

**The message encoding gap is stated, not fixed: glyph does not transcode the
hook's message.** (t-gh5t) The hook judges the message file's bytes as written,
while `--range` reads `git log --encoding=UTF-8`, which hands over what git
recorded, re-encoded into UTF-8 (§2's `exclude_authors` bullet, t-esm5), so a
pattern that reads past ASCII moves between them in two shapes, both measured
2026-11-08 under git 2.54.0 and 2.56.0 with
`pattern = '^(?P<semver_sigil>[=~^!%]) [\p{L} ]+$'` and `~ café crème`:

- under the default encoding, a message that is not UTF-8 is rewritten at commit
  time — git reads the invalid bytes as Latin-1 and records their UTF-8 (`\351`
  becomes `c3 a9`, with "commit message did not conform to UTF-8" on stderr), so
  the hook judges bytes git never records: Latin-1 bytes are refused at
  `lint --stdin` (exit 3 — `\351` is no letter to RE2) and the commit
  `--no-verify` records is accepted by `lint --range` (0). The same message as
  UTF-8 bytes is 0 and 0: git records a UTF-8 message as written, so the hook
  and the range can disagree only on a message that is not UTF-8;
- under `i18n.commitEncoding ISO-8859-1`, git records the bytes as written with
  an `encoding` header and `git log` re-encodes them from that: Latin-1 bytes
  are refused at the hook and accepted in the range (3 / 0, the range reading
  `c3 a9`), and UTF-8 bytes are accepted at the hook and refused in the range,
  where `é` has become `Ã©` (0 / 3).

Neither shipped preset moves — their alphabets are ASCII classes and `.+`, which
no re-encoding takes a message in or out of — and glyph does not transcode the
hook's message: an exact answer is a transcription of git's own handling, its
Latin-1 fix-up under the default and iconv's whole table under any other setting
(`golang.org/x/text/encoding`), a dependency and a second copy of git's rules
bought for patterns no preset ships. Stated, not fixed.

**A git older than `core.commentString` ignores the key the hook reads.**
(t-9zef) The hook reads the key as the prefix (below), so under
`core.commentChar=';'` then `core.commentString=//` an editor commit's `;`
template above the subject is stripped by git and judged as the subject at the
hook (hook 3, CI 0). Measured: git 2.39.5 ignores the key
(`git -c core.commentString=// stripspace -c` prefixes `#`);
Apple 2.50.1, 2.53, 2.54 and 2.56 read it. Only a key that git does nothing with
reaches it, and the hook does not probe git for the key; the tests whose oracle
is that answer skip under such a git.

**Three measured ways to close the editor and `--no-verbose` cells are not
taken.** Judging the uncut text whenever the cut leaves nothing closes every
cell where the typed cut line opens the message — since under `-v` git aborts an
empty message anyway — but each repair needs an author to type git's 53-byte cut
line at column 0 as the message's first line, while its cost lands on every
`git commit -v` saved empty to abort: the refusal would quote the diff
(`diff --git a/… b/…`) as the subject (measured). Inferring `-v` from the block
git writes under its cut line is a content guess at a state the hook cannot see,
and it fails three ways: git translates the explanation lines (measured under
`LANG=de_DE.UTF-8`: `# Ändern oder entfernen Sie nicht die obige Zeile.`),
`git commit -v --allow-empty` writes the cut line and no diff (measured), and
the author may delete the block. And the flags themselves are visible only in
the parent process's argv (measured with `ps`: `-v`, an alias's expansion, the
abbreviation `--verb`), where reading them means re-implementing git's
parse-options — abbreviations, bundled short options, `--no-` forms — an
approximation of git of exactly the kind this section refuses.

**The comment prefix is the repository's, read the way git reads it.** Assuming
`#` cost both directions (t-nbhz, measured on git 2.54): under
`core.commentChar=';'` an editor commit whose `; Please enter…` template sat
above the subject was recorded as the subject while `lint --stdin` judged the
template line and exited 3, and under `commit.cleanup=strip` a `#` line git
keeps as the subject was dropped at the hook. `core.commentString` is the same
setting under another name — git reads both through one handler, so the last
definition under either name wins (measured in both orders, in one file and
across `-c`), which is why the read is one `git config --get-regexp` in git's
order (`gitsource.ConfigLastOf`) rather than one `--get` per name (mutation row
`cleanup-ignores-core-commentstring.patch`). The prefix may be several bytes and
is matched literally; the scissors line under it is the prefix, a space and
git's dashes (`TestApplyMatchesGitStripspace`,
`TestScissorsUnderACommentPrefixMatchesGit`, `TestCutLineIsTheOneGitWrites`, and
the commentChar rows of `TestHookVerdictMatchesWhatGitRecords`; mutation row
`cleanup-strips-hash-under-any-comment-char.patch`).

**`core.commentChar=auto` is read as `#`: a boundary, not a port.** git picks
the character per commit from what the message already holds, and nothing a hook
reads names the pick: the config says `auto`, and the file it is handed already
carries the template in the chosen character, beside whatever lines the author
opened with it. Measured on git 2.54.0 (nix and Apple Git-157, 2026-11-24), an
amend parts from a fresh editor commit only at line 1 of the recorded message. A
`#` line typed during the amend fares as in a fresh editor commit: a `#`
template, and git drops the line as the hook does (so `#` agrees). So does a
recorded `#` line anywhere else — line 2, or after a blank line: a `#` template,
the line dropped, hook and git agreeing. Only a recorded message whose line 1
opens with `#` gets a `;` template; git keeps that line in the subject while the
hook drops it as a `#` comment (hook 0, CI 3), and that case is the class that
follows. What `#` misjudges is a class: a message git is handed **before** its
cleanup (measured with `-F`) whose line 1 opens with `#`, in a mode that strips
comments. git then picks another character, keeps that line and records it as
the subject; the hook drops it as a `#` comment and judges line 2, the lenient
direction (hook 0, CI 3). Two measured instances: `-F` under
`commit.cleanup=strip`, and `git commit -F <file> -e` with no cleanup config at
all — git writes the template in `;`, strips it and records `# note`, and the
same with `--cleanup=strip -e` (both measured with `# note` above a valid
subject; mutation row `cleanup-reads-comment-char-auto-literally.patch` guards
the fallback itself). git deprecates `auto` for Git 3.0 and warns on every
commit made under it.

### The gemoji dictionary (`glyph emoji`, t-0c0m)

v2 dissolved the embedded gitmoji table because it made the emoji decide the
version. What went with it was the one thing the table was also doing: telling
the writer of a subject **which** code to write. Measured 2026-09-08 over 46
fleet clones, 52 distinct codes head the fleet's subjects, and the tail is the
symptom — `:green_heart:` beside `:construction_worker:`, `:bookmark:` beside
`:rocket:` beside `:package:` for the same act, `:art:` and `:recycle:` and
`:broom:` and `:bulb:` for the same tidy. Ratified (user, 2026-09-08):

**`glyph emoji` is a dictionary, not a grammar; the binary is its one home.**
`glyph emoji --help` says what the command prints; nothing in the engine reads
it: lint accepts whatever the repository's pattern accepts, listed or not, and
the sigil alone decides the version. The dictionary carries **no semver field**
for that reason; putting one back is the v1 mistake in a new file. The binary is
the one home (each repository defines nothing).

**Each dictionary entry is one meaning, one emoji.** Every entry's `name` is the
kind of change, one word, unique across the table (`TestOneMeaningOneEmoji`).
Where gitmoji offers neighbours — `:art:` / `:recycle:` / `:lipstick:`, `:fire:`
/ `:coffin:` / `:wastebasket:` — the description draws the border and the losing
codes are listed under `absorbs`, so a reader arriving with gitmoji habits can
look their old code up. Severity is not a kind (`:ambulance:`,
`:adhesive_bandage:` fold into `:bug:`); direction is not a kind
(`:arrow_down:`, `:pushpin:` fold into `:arrow_up:`); scale is not a kind
(`:building_construction:` folds into `:recycle:`).

**The dictionary is ordered, and the first fit wins.** Ordered first fit is the
same reading rule as `[[patterns]]`, so the specific kinds (`:page_facing_up:`
license, `:see_no_evil:` ignore) sit above the broad ones (`:bug:`,
`:sparkles:`) and location beats kind for the file-shaped entries: a fix inside
a workflow is `ci`, a fix inside check.sh is `tooling`, a fix to a test is
`tests`.

**Some codes are deliberately absent from the dictionary, each for a stated
reason; for the rest of gitmoji's 75 the fleet never used, absence is the whole
statement.** Those with a reason are listed with it each time, so nobody re-adds
them as an oversight: `:boom:` — breaking is the sigil's job, and a `:boom:`
prefix repeats `!` while hiding the kind (a removal that breaks is `:fire:!`, a
feature that breaks is `:sparkles:!`; README's example moved accordingly);
`:globe_with_meridians:` — the fleet is English only with no stored translations
(doc-consistency-policy); `:twisted_rightwards_arrows:` — the presets skip merge
commits, so nothing is ever written with it; `:rotating_light:` as a kind of its
own — a warning fix is polish. For `:boom:` the dictionary's own output says so
too: the description of `:sparkles:` tells a breaking change to take the code of
what it does and `!`, never `:boom:` (`TestBoomIsNamedButNotOffered`,
`emoji-boom-left-out-without-a-word.patch`). The rest of gitmoji's 75 that the
fleet never used (`:poop:`, `:beers:`, `:egg:` …) are neither entries nor
absorbed: absence is the whole statement.

**The dictionary's renderability has an oracle: GitHub's `GET /emojis` answer.**
Renderability has an oracle, because the one failure that matters — a listed
code GitHub draws as literal text — is invisible to every local check.
`internal/emoji/testdata/gemoji.tsv` is `GET /emojis` as GitHub answered it on
the date in its header, and `TestEveryCodeRendersOnGitHub` holds every entry and
every absorbed code to it, emoji field included: the `emoji` value is exactly
the code points the API maps the key to, with no variation selector added,
because the API is the oracle and a font is not (CLAUDE.md has the refresh
procedure). `doctor` was considered for this and rejected — doctor diagnoses a
repository, and the dictionary is a property of the binary.

## 3. Sigils → semver

Lattice: `none(0) < patch(1) < minor(2) < major(3)`, owned by `internal/bump`
(`Level`, `reduce`).

**A sigil's level is fixed in the binary, not configurable.** The sigil IS the
classification: `=` none, `~` patch, `^` minor, `!` major, `%` major — fixed in
the binary beside the alphabet (`bump.LevelOf`), not configurable, because a
repository that could remap `!` to patch would make every pinned verdict
unreadable from the file alone.

**A range's level is the max of its commits'; all-none releases nothing.**
Combination across a range: `reduce` folds with max — order-independent and
idempotent (fuzz-pinned), so squash order can never change the version.
All-none ⇒ no release (exit 1).

**A revert counts as the commit it reverts, and glyph never cancels a change
against its revert.** (t-k9n2, ruled
2026-12-02; `TestPresetsCountARevertAsTheCommitItReverts`, mutation rows
`presets-revert-folds-at-a-fixed-sigil.patch`,
`presets-feature-revert-lands.patch`,
`presets-refuse-a-feature-brought-back.patch`,
`presets-reapply-unclaimed.patch`,
`presets-revert-of-a-none-commit-moves-nothing.patch`,
`presets-sigilless-revert-lands-as-a-patch.patch` and
`presets-placeholder-unclaimed.patch`) `git revert` and GitHub's Revert button
quote the subject of what they revert, and the presets read the sigil and the
scope inside the quotes, through six patterns whose order is part of the rule,
since the first match wins. An even number of reverts brings the change back
at its own sigil, a `Reapply "…"` counting as two. git 2.43 and later write
the revert of `Revert "X"` as `Reapply "X"`, unless X is itself a
`Revert "…"`; the button and older git write `Revert "Revert "X""`. An odd
number takes the change away and counts at the same sigil, except a `=`,
which counts `~` whatever the number (below). Three shapes are claimed
`unlandable`: an odd number of reverts over `^` (below); a
revert whose quotes do not open with a subject the grammar reads — the revert
of a merge, of a `fixup!`, `squash!` or `amend!` commit, of a bot
commit, or of a commit from before glyph; and the placeholder
`git revert --reference` leaves as the subject under `--no-edit`. With
`core.commentChar` set, git opens that placeholder with the comment character
instead of `#`, and the refusal of a message no pattern claims stops it
(measured on git 2.54.0, 2026-12-03). The ruling replaces v2's fixed `~` for a
raw `git revert`, which counted the revert of a released `!` commit as a patch,
though undoing a released break is itself a break for whoever adopted it.

Nothing cancels: a change reverted before its release still counts toward it,
and the notes list both the change and its revert (ruled in the v2 redesign,
epic e-qzpz, and kept). Cancelling is rejected on three grounds:

- **The fold stays monotone.** The floor's refusal of a run at an older commit
  rests on that property (§4, "the max-fold is monotone"). With cancelling, a
  run at a commit that holds a change but not its revert would draft a version
  above a release published from a range that holds both.
- **Every gate keeps one answer.** `--range` reads the default branch's
  commits, so it cannot see a revert inside a pull, and `--pr` never holds a
  reverted commit merged before the pull. Even an exact-inverse check answers
  differently by which commits it reads. In the canon repository, #188 landed
  as the squash commit a33f36c, and #194's own commit 9a3684b is the exact
  inverse of a33f36c. But #194 landed as the squash commit e507024, which also
  regenerated files and is not an exact inverse. The walk, which reads a
  pull's commits, would cancel #188 against 9a3684b, and `--range` would not.
- **A pairing by subject cannot tell a partial revert from a whole one.** It
  cancels what the revert left in place, and nothing shows that the version
  came out low.

Prior art agrees. t-k9n2 read fifteen tools in source on 2026-12-02:
semantic-release, conventional-changelog, release-please, git-cliff,
cocogitto, knope, commitizen, release-drafter, GoReleaser, Nx release,
git-chglog, python-semantic-release, convco, release-plz and
gitmoji-changelog. Of them, only the conventional-changelog family, and
semantic-release on it, cancels a change against its revert in the version,
pairing on the quoted header and the body's `This reverts commit <sha>.`; in a
GitHub squash of a revert pull the header gains ` (#194)`, the pairing fails,
and the change and its revert both ship. Nx release cancels the pair in its
changelog alone, pairing on the body line and not on the header, so its notes
drop a change that its version still counts. None of them steps a version
number down for a revert.

**The revert of a feature is the one level the message cannot give.** Taking a
feature away is `!` when a published release offers it and someone could use or
reference it, and `^` otherwise. The revert of a `~` or `!` commit is right at
that sigil when a release offered the change, and over-counts when none did
(accepted, below); the revert of a `^` at `^` under-counts a published feature.
Only the author can tell which, and the hub's CONTRIBUTING puts a removal's
level on the author, not the linter. So the presets claim that revert
`unlandable`, with a reason that carries the way to find out and a reword
that keeps the reverted commit's scope. The way to find out is `git fetch
--tags`, then `git tag --contains <sha>`. Under `[[packages]]` that lists the
later tags of every line too (measured 2026-12-03), so the reason says which
count: the tags of a line the revert moves — `haiku/v1.2.0` for
`path = "haiku"`, `pubsub/v2.1.0` for `path = "pubsub/v2"`, a bare `v1.2.0` for
the root package. A `--list "<package path>/v*"` filter misses the last two,
since a major-version subdirectory folds into the major and the bare line's
tags carry no prefix. Without the scope, the reword of a revert over files no
package owns is refused for having no carrier
(`TestLintRangePackagesPresetRevertTakesTheRevertedScope`). The reason's
command leaves `<sigil>` for the author to fill in rather than defaulting to
`^`, which under-counts a published feature. The revert is refused rather than
warned:
a warned revert lands at a level nobody chose, and a landed message cannot be
reworded, while the refusal stops it on the pull request, where the reword is
one amend. README, "Reverts", says which gate stops it first — a `git revert`
that meets no conflict does not run the `commit-msg` hook.

**A `=` inside the quotes counts `~`.** A squash lands its pull request's
title, and a title can understate its commits: of 325 multi-commit pulls the
fleet landed without a merge commit since 2026-08-16 (squash or rebase,
counted 2026-12-02), 8 landed a subject whose sigil is below their highest
commit's, 4 of them `=`. Three of those four were a squash's title; dotfiles
#371, for one, landed a `=` title over a `^` commit. The fourth, glyph-livefire
#68, was a rebase merge, which lands every commit. Read as `=`, the revert of
such a pull would take a feature away and release nothing. `~` is the level
v2's fixed sigil gave every revert, so no revert counts lower than it did.

**Four gaps are accepted and named rather than closed: the over-count,
`git revert --no-commit A B`, a reland under the reverted commit's own sha,
and a reading of the subject alone.** The over-count: a change reverted
before its release still moves that release, a reverted `!` to a major; the
README points the author at the draft's hand region, and at dropping both
commits when they share a pull. `git revert --no-commit A B` names only the
last commit it reverts in the message, so the revert counts at B's sigil
alone (measured: with A as a `!` commit and B as a `~` commit, glyph drafts
v2.0.1 over v2.0.0). A reland that reuses the reverted commit's own sha counts
nothing (§4). And glyph reads the subject alone: it follows no
`This reverts commit …`, and it does not judge the sigil of a revert its author
worded.

**Revisit** if the notes again list a change as shipped that a revert took back
before its release, as the canon repository's v3.0.0 listed #188 beside its
revert #194: then weigh pairing a revert with the commit it reverts in the
notes alone, as Nx does. The body line survives a squash (#194's squash commit
e507024 kept it), so the pairing would hold where the header's fails; the cost
is Nx's, notes that drop a change the version still counts. Never in the fold.

**Classification is version-blind; only the arithmetic is not.** This is the
one split the 0.x rule rests on, and it is why the rule lives in
`bump.Version.next` and nowhere else.

**In 0.x a major decision steps the minor, with no config opt-out.** While the
current major is **0**, a major decision steps the **minor** (`v0.5.3` + `!` ⇒
`v0.6.0`; mutation row `semver-0x-major-still-jumps-to-1.0.0.patch`). Plain
semver would answer `v1.0.0` — the behaviour through v2 — which let a
repository still finding its shape claim a stable major by writing one `!`, and
charged it a whole major for every break after that. There is no config
opt-out: a flag here would make the same commit range mean two versions
depending on a file that nothing in the verdict shows.

**`%` promotes: 0.x lands exactly on `v1.0.0`, 1.x up takes a plain major
step.** (mutation row `semver-promote-steps-instead-of-landing.patch`) It is
the only door out of 0.x, which is the point — reaching 1.0 becomes something
an author says, not an accident of the third breaking change. The 1.x arm is
not symmetry for its own sake: a constant `v1.0.0` would sit at or below every
published 1.x release and `draftplan.CheckPublishedFloor` would refuse the
release outright (exit 4).

**In 0.x, `!` and `^` therefore produce the same version.** That collapse is
accepted: `v0.y.z` has two moving digits and the lattice has three moving rungs,
so some pair must collapse, and the pair chosen keeps `~` distinct — a fix and a
break are the two a reader most needs to tell apart.

**The preview's headline states the 0.x collapse rather than drawing it.** A
`!` pull over a pending `^` reads *raises **major** — the next release
stays **v0.4.0***, never *escalates **v0.4.0 → v0.4.0*** (t-d0d9, measured
2026-09-26 on glyph-monorepo-livefire #31; mutation row
`preview-headline-escalates-to-the-same-version.patch`). The level still rises
in the sentence because classification is version-blind — the break stays
visible — and only the arrow, which the arithmetic would have drawn from a
version to itself, is withheld.

**A version field is at most 2^31−1.** (`bump.maxField`; t-f2cb, mutation row
`semver-field-past-the-cap-accepted`) `Next` adds one to a field, and from the
`int` ceiling it wrapped — measured 2026-09-29: `bump --current
v9223372036854775807.0.0` over a `!` printed `v-9223372036854775808.0.0` at
exit 0, and a tag of that version did the same from the walk base.
`ParseVersion` refuses a larger field, so a `--current` past the cap is usage
(exit 2), and a tag past it is no version on its line: it leaves the walk
base's, the published floor's and the managed drafts' candidates like any tag
that is not version-shaped. The cap sits at parse, not in `Next`: a step from
a field at the cap lands one past it, which `int` holds on every target glyph
builds for, so `Next` stays total — and a version past the cap that glyph
writes is one it never reads back once tagged, so the line's next step answers
from below it: backwards after a stepped field (measured 2026-10-04:
`--current v2147483647.0.0` over a `!` answers `v2147483648.0.0`, and with
that tagged a later `~` answers `v2147483647.0.1`) and the same tag again on a
major version subdirectory past the cap (`pkg/v2147483648` re-proposes
`pkg/v2147483648.0.0` after it is tagged). Rejected: detecting the overflow in
`Next`, which gives every step site an error arm for a state no stepping
reaches.

**Promote is not a fifth rung.** `bump.Decision` carries `{Level, promote}`,
and a `%` commit classifies as **major** like any other breaking change; the
promotion rides beside the lattice, OR-folded so it stays order-independent
(mutation row `fold-promote-is-dropped.patch`). A fifth `Level` word was
rejected because `Level` is a closed four-word vocabulary that three consumers
read as data and all three answer an unknown word by silently doing nothing:
a `[[note.sections]]` `semver` filter (the promoting commit vanishes from the
release body), `internal/preview`'s `rank`/`icon` (the pull request is told it
"moves nothing" while the version moves), and `pr-verdict.yml`'s `breaking`
(any word but `major` reads as false, fleet-wide). None of those is a failure
anyone would see.

**A non-excluded commit that no pattern claims, or that an `unlandable` pattern
claims, refuses the WHOLE range.** A non-excluded commit no pattern claims
refuses the WHOLE range (ratified Q2; mutation row
`bump-unmatched-commit-folds-as-silent-none.patch`): folded as none instead, a
commit stops existing for versioning the moment someone's regex misses it — the
silent hole v2 exists to close. A commit an `unlandable` pattern claims is
refused the same way (§2), with that pattern's reason as the refusal's detail.
The refusal is the lint class (exit 3), walks the whole range before it goes out
(one red run carries every finding — the v1 three-red-runs incident, kept
fixed), and is exempted exactly twice: `exclude_authors` (checked BEFORE
matching — mutation row `bump-author-exclusion-waits-for-a-match.patch`) and the
release walk's API-lag fallback (§4 — a squash subject during lag is not a
message anyone wrote, so it is dropped and recorded in the walk facts, never a
refusal).

**Notes follow `[[note.sections]]` alone.** `glyph notes --help` states the
rule (config order is render order, one axis per section, a commit lands in
every section whose filter matches it; mutation row
`notes-first-section-wins.patch` — dedupe on first placement and section order
silently decides which section owns a commit).

**An unmatched commit can only surface through an author section, as the bot
fallback.** An unmatched commit — one an `unlandable` pattern claims included —
has no level, so it can only surface through an author section, rendered through
the same `note.line` template with `$subject` bound to its raw first line — the
ratified bot fallback.

**`skip` is total: no section at all, which is what separates it from
`exclude_authors`.**

**The presets' `subject` group is the whole first line.** (ratified
2026-09-07, fleet-wide the same day; mutation row
`presets-subject-stops-at-the-sigil.patch`) `:sparkles:(cli)^ add the thing`
renders as exactly that in the release body — GitHub draws the gemoji — rather
than as the bare `add the thing` the group used to stop at. The two shipped
presets and every fleet `glyph.toml` moved together, so every fleet file
carries the same `subject` group `glyph init` writes today. The group's NAME is
what makes the change one line: `note.line` cites `$subject`, the revert
patterns and the unmatched-commit fallback bind a `subject` of their own, and
nothing else reads the group — bump reads `semver_sigil`, lint reads the match, and the
verdict's `subject` field is git's first line, not the group. Rejected
alternative: a second `$raw` group cited from the template, which would have
emptied every revert and bot line (a placeholder neither built-in nor a group
of the winning pattern renders empty). Measured before it went out:
glyph-livefire #80 and the sill canary #211 both rewrote their draft to the
whole-subject form, and `POST /markdown` renders the shortcode as the emoji.

**`note.line` and the optional span.** The template substitutes `$name`
placeholders — the vocabulary `glyph notes --help` lists: the winning
pattern's named groups, the built-ins (which outrank a group of the same
name) and any name `[[note.trailers]]` declares — and literal
text passes through as the author's own Markdown while every substituted value
renders as prose, the scope included (§2), with the mention fence run
over the assembled line.

**A `$[ … ]` span renders only when EVERY placeholder inside it resolves
non-empty.** (mutation row `notes-optional-span-always-renders.patch`) When
one does not, the span takes its own punctuation with it. Without the span,
punctuation written around a placeholder rendered around nothing: `$pr` is
empty for every commit the `--range` walk sees (that walk resolves no pulls at
all) and for every direct push under `--since-tag`, so both shipped presets
emitted `- add the demo feature () @akira-toriyama` — measured live.

**A malformed `$[ … ]` span is refused at load, not by the release.** A
malformed span is a CONFIG error, refused at load with the file's path (exit 2
— §5: the config is the yardstick on a verdict command, never the judged
subject) rather than by the release that would have rendered it: unterminated,
nested, or holding no placeholder — the last because a span with nothing to
resolve renders unconditionally, which says optional and means always.

**The optional-span marker is `$[`, over `${ … }` and `[? … ]`.** The marker
was chosen over `${ … }` and `[? … ]` after measuring that all three parse as
literal text under the existing placeholder grammar (so every template already
in the fleet loads unchanged): only `$[` carries both of the file's own signals
— `$` marks what glyph interprets, and the bracket already means optional in
the same file's `[commit]` template block (`[(scope: a-z 0-9 -)]`, `[<body>]`).

**A bare `[` stays literal, brackets inside a span nest, and an unpaired one is
refused.** A bare `[` stays literal, which is what leaves the
`- \[$scope\] $subject` idiom and Markdown links untouched, and brackets
*inside* a span nest — the closing `]` is the first at depth zero, so
`$[ \[$scope\]]` renders `[cli]` or leaves whole (the backslashes are the
template's: a bare `[` that is still open where a placeholder begins does not
load, below), and an unpaired `[` is refused as unterminated instead of
closing the span one character early (measured: closing at the first `]` of
any kind left a stray `]` on every rendered line).

**The `note.line` template is one line.** (t-r7bf, 2026-12-29; the loader
refuses a `\n` or a `\r` anywhere in it at exit 2 and names the column of the
first) A TOML basic string can hold a line ending, and a template that did was
rendered and fenced a line at a time by a scan that carries no block from one line
to the next. Four shapes loaded, `notes --range` exited 0, and GitHub (`POST
/markdown`, gfm) rendered a live @octocat from the subject `cc @octocat now`
(`@octocat now` for the third):

  ```
  "- ``` a\n$subject ``` y"             the item's code block ends with the item
  "- # a `x\n  $subject ` y"            the heading ends on its own line
  "- a ```\n        ```$subject"        an indent this deep under a paragraph opens no code fence
  "- a `` x\n  2. b `` $subject `` d"   a list that starts at 2 does not interrupt a paragraph
  ```

The home is the loader. Reading the four needs the block each line stands in,
which is a block parser inside the escaper, and it would be the third repair of
this scan for a template nobody writes (t-z7ah, t-n319). t-z7ah had named both
ways out, reading the CR as a line ending and refusing it, and took the first;
this ruling replaces that choice. Reach, measured the same day: the `glyph.toml`
of 47 fleet clones and every revision of a `glyph.toml` or a preset on every ref
of glyph, glyph-livefire and glyph-monorepo-livefire hold no line ending in
`note.line`. The check runs ahead of the other `note.line` checks, so each of them
reads one line and names a column alone (`config.checkLineIsOneLine`;
`TestLoadRefusesANoteLineOfTwoLines`, `TestNotesRefusesATemplateOfTwoLines`;
mutation rows `config-note-line-holds-a-line-ending`,
`config-note-line-holds-a-bare-carriage-return`,
`config-note-line-judged-before-it-is-one-line`).

**The `note.line` template opens with a list-item marker.** (`- `, `* ` or
`+ `; the loader refuses any other opening at exit 2, t-ngw8) The fence is
sized against the assembled line (§4 of the glossary, *inline context*), which
holds only while each rendered line is its own inline context — a list item
is, and lines no marker separates are one paragraph (or, with a `|` in them, a
table), where a backtick run on one line pairs with the
fence on the next. Measured against GitHub's `/markdown` (gfm) 2026-11-04 with
`line = '$subject$[ ($pr)]'`: the three subjects `:bug:~ x ````, `:bug:~ a ``
b @octocat` and `:bug:~ y ```` rendered as `<code>:bug:~ a `` b</code><a
class="user-mention">@octocat</a>`, the handle live, and as
`<code>@octocat</code>` with `- ` before each; the file loaded at 2f9428a.
Nothing in the renderer changes: a line-at-a-time fence is correct for a list,
so the loader holds the template to a list
(`TestLoadRefusesANoteLineWithoutAListMarker`, mutation row
`config-note-line-opens-outside-a-list`). An ordered-list marker is not
offered — `1. ` on every line renumbers in GitHub, not in the file.

**No `<` stands where a rendered line can start a block.** (t-3bwg,
2026-11-09; the loader refuses one at exit 2 and names its column)
The loader refuses a `<` at the head of the template or behind the
list-item and quote markers it opens with, under every rendering a commit can
give the line, since the loader sees no commit — a placeholder read as any
value, an empty one included, an optional span as rendered or dropped, an
at-sign as absent. There GitHub opens
an HTML block of any kind — a tag, `<!--`, `<?`, `<!X`, a lone tag on a line
of its own — and no backslash escape works inside one, so a value the block
takes in renders raw. Measured
through `glyph notes --range` and `POST /markdown` (gfm) with the subject
`:bug:~ callers to &#64;octocat now`: under `- <div>$subject</div>`, and under
`- $[($pr) ]<div>$subject</div>` for a commit with no pull, the prose escape's
`\&#64;octocat` rendered a printed backslash and a live @octocat; under
`- x <span>$subject</span>` it rendered as its text. The home is the loader,
not the escaper: escaping a value some other way inside an HTML block would
need a block grammar to know it is inside one, and the template is structure
the repository writes. The test is the byte `<`, not an HTML block's seven
start conditions, which puts it on the over-refusing side at no cost to the
shipped templates: it refuses an inline tag too — `- <span>$subject</span>`,
and `- $subject <sub>x</sub>`, whose `<sub>` stands behind a placeholder that
may render empty, both inline at GitHub — and text of the template's own
before the tag, as in `- x <span>$subject</span>`, is what lets one load
(`config.checkLineOpensNoHTMLBlock` has the measurements;
`TestLoadRefusesAnHTMLBlockAtABlockStart`,
`TestNotesRefusesATemplateThatOpensAnHTMLBlock`; mutation rows
`config-note-line-opens-an-html-block`,
`config-note-line-html-block-behind-a-dropped-span`,
`config-note-line-html-block-behind-a-login-marker`,
`config-note-line-html-block-behind-a-dropped-at-sign`, and one each for the
`* ` and `+ ` bullets, a tab as a blank, a `)` ordinal and a multi-digit ordinal,
`config-note-line-html-block-behind-a-star-or-plus-bullet`,
`config-note-line-html-block-behind-a-tab`,
`config-note-line-html-block-behind-a-paren-ordinal`,
`config-note-line-html-block-behind-a-multi-digit-ordinal`).

**No construct of the template's stands open where a placeholder begins.**
(t-gwsr, 2026-11-15; `config.checkLineLeavesNothingOpen` has the table of
renders; `TestLoadRefusesAConstructOpenAtAPlaceholder`,
`TestLoadAcceptsAConstructClosedBeforeAPlaceholder`,
`TestNotesRefusesATemplateThatLeavesAConstructOpen`; mutation rows: one for each
of the six refusals, in its construct's block below, and the ledger's other
`config-note-line-` rows from `config-note-line-tag-named-by-a-value` on, one
for each shape refused and each shape that must keep loading) The loader refuses
one at exit 2 and names the construct, the placeholder, and the construct's
column. The prose escape puts its backslash on the byte that opens a
construct, and only where that byte is a value's, so an opener the template
wrote stays live and the value lands inside it. Five constructs follow, each
measured through `glyph notes --range` and `POST /markdown` (gfm) on a template
that loaded at c06e426.

**A template's HTML tag is open to the next `>` outside a quoted value; nothing
closes `<!`, `<?` or one holding a second `<`.** (mutation row
`config-note-line-leaves-a-tag-open`) `- x <$subject` with the subject
`i>live</i> y` rendered a live `<i>` that stayed open into the next item,
`- x <i $subject>` with `title=a` rendered `<i title="a">`, and
`- x <a title=">" $subject>k</a>` with `href=//evil.example` rendered that
href. A tag is open from a `<` that a letter or `/` follows, or that the
placeholder itself follows, to the next `>` outside a quoted attribute value.
Nothing closes one that holds a second `<`, and nothing closes `<!` or `<?`:
`- x <!-- a > $subject` with `` ` --> @octocat ` `` rendered a live @octocat,
the comment ending at the value's `-->` with its first backtick inside, and
`- x <a '<i x='> $subject` with `` ` '> @octocat ` `` the same, GitHub reading
the second `<` as the tag.

**Link text is open while a `[` has no `]` of its own, and its `]` refuses a
placeholder right behind it.** (mutation rows
`config-note-line-leaves-link-text-open`,
`config-note-line-value-behind-a-closing-bracket`)
`- [$subject](https://example.com)` with `click](https://evil.example) y`
rendered a link to evil.example: the value's `]` closes the link text, and
rule 2's backslash in `https\://` is consumed inside a destination.
`- [x]$subject` rendered the same link from `(https://evil.example) y`, and
from `: /url` a link reference definition, so `[x]` linked to /url. Link text
is open while a `[` has no `]` of its own, and the `]` that closes one refuses
a placeholder right behind it; an image, a footnote and a reference link are
the same brackets. A backtick, a `<` or a `[` no backslash escapes inside open
link text leaves the text open: no later `]` closes it.
`` - [a `]` b](/$subject) `` loaded and, with `` x) @octocat ` ``, rendered a
live @octocat, `` - [a `]` b]($subject) `` with `https://evil.example` a link
there, and `- [a ![b](c]) d](/$subject)` and `- ![a [b](c]) d](/$subject)` a
live @mention through the nested destination (measured 2026-11-23): GitHub
reads a `]` inside link text as text in three places only — a code span, raw
HTML or an autolink, and the destination or title of a link or image nested in
the text — and they start with a backtick, a `<` and a nested `[`, so the rule
is complete without reading any of them. A template that means one of them as
text there escapes it (`` \` ``, `\<`, `\[`), or moves it out of the link text.

**A `(` right behind a `]` that closes a `[` opens a link destination, and a `:`
a definition.** (mutation row `config-note-line-leaves-a-destination-open`)
`- [x]($subject)` with `https://evil.example` rendered a link there,
`- ![x]($subject)` an image proxied from the value's host, and
`- [x]: $subject` a link reference definition.
`- [x](https://example.com/$subject)` with `` x`) @octocat ` `` and
`- [x](https://example.com "$subject")` with `` ` ") @octocat ` `` each
rendered a live @octocat: the destination, or its title, takes the value's
first backtick in, and the fence's code span no longer pairs. A destination is
open from a `(` right behind a `]` that closes a `[` to the next `)` no
backslash escapes, whatever the placeholder (`$hash` and `$pr` too) and
whatever host the template wrote. A `(`, a `<` or a quote before that `)` is
where GitHub's grammar forks — balanced parentheses, a bracketed address, a
title, each legal only in its place — so nothing closes the destination from
there: `- [x](a"b "c) $subject` and `- [x](a(b) $subject` each rendered a live
@octocat, the value's backtick inside a title GitHub was still reading or still
willing to read. A `:` right behind such a `]` opens a definition, which
nothing closes.

**A bare URL is open from `://` or `www.` to the next blank.** (mutation row
`config-note-line-leaves-a-bare-url-open`) `- https://$subject` with
`evil.example/x` rendered a link to evil.example, as `http://`, `HTTPS://` and
`www.` did; `- see https://example.com$subject` with `.evil.example/x` a link
to example.com.evil.example; and `- see https://example.com/$subject` with
`` ` @octocat ` `` a live @octocat, the URL taking the backtick in. No scheme
is asked for and none excluded (GitHub linked neither `ftp://evil.example/x`
nor `WWW.`, and both are refused), and only a blank ends one:
`- x (https://a.example)$subject` with `` /x` @octocat ` `` rendered a link to
`https://a.example)/x%60` and a live @octocat.

**A character reference is any of rule 4's shape, reaching across every byte
but a blank.** (mutation row `config-note-line-reference-before-a-value`)
`- &#64;$subject` with `octocat now` rendered a live @octocat, as `&commat;`,
`&#x40;` and `&#0064;` did, as `- &#64;oct$subject` did with `ocat now`, and as
`- &$pr#64;$subject` did for a commit with no pull: the mention fence reads the
line's bytes, and GitHub resolves the reference into an at-sign after it has
read them. The identity gate below falls with it: `- $subject &#64;$author`
rendered a live @octocat for a git author named `octocat` under `--range`,
where `@$author` renders the name. A reference is any that has the shape
rule 4 tests (decimal, hex or named, closed by `;`), whatever it decodes to,
and it reaches the placeholder across every byte but a blank.

**The loader's walk never ends a template construct before GitHub does.** Each
test is blunter than the grammar it stands for, on the refusing side, as the
block-start rule is: whether the bytes of a tag are a valid one is not asked, a
template's own code span closes nothing (inside link text a
backtick, a `<` or a `[` keeps the text open, the brackets above), and no table
says which references decode to an at-sign (that would owe the boundary to
GitHub's table, the reasoning `markdown.entityAt` gives for its shape). Where
two readings of the template's bytes end a construct at different bytes — a
comment against a tag, a title against an address — the walk does not pick
one: it stops ending the construct, so `- x <!-- c --> $subject` and
`- [x](https://example.com "t") $subject`, which GitHub renders with the value
as text, do not load, and such a construct goes behind the last placeholder. A
link whose text holds a backtick, a `<` or a
`[` is the same cost: code-styled text, `- [`x`](https://example.com) $subject`,
and a badge, `- [![b](https://img.example/b.png)](https://example.com) $subject`,
do not load, and go behind the last placeholder too.

**In a `note.line` template a backslash escapes an opener, except inside an open
tag.** A backslash makes the opener behind it text, as at GitHub, and inside an
open tag it does not, as in HTML.

**No construct may be open where a placeholder begins, under any reading of
optional spans and earlier placeholders.** The loader sees no commit, so it
reads an optional span as rendered and as dropped and an earlier placeholder as
a value and as empty, and nothing may be open under any of those readings.

**A closed construct, a `<` no tag starts at, an escaped or trailing opener and
`@$author` load.** What loads, measured with the same values: a construct the
template closed (`- x <b>$subject</b>` and `- x <b>y</b> $subject` render the
value as text, `- [x] $subject` and `- &#64; $subject` no link and no mention,
`- [x](https://example.com) $subject` and `- see https://example.com/ $subject`
the template's link and the value as text behind it), a `<` no tag starts at
(`- x < $subject`, `- x <1$subject`), an escaped opener (`- x \<$subject`,
`- \[$subject]`, `- https\://$subject`, `- www\.$subject`, `- \&#64;$subject`),
an opener behind the last placeholder, and the shipped `@$author`: a mention the
template wrote is no URL.

**Escaping the value harder, narrowing the README's guarantee and exempting a
fixed host are rejected.** Rejected: escaping the value harder (no escape of the
value closes a construct it stands inside — the `https\://` above), narrowing
the README's guarantee to the shipped presets (it holds for every template the
loader accepts), and a destination that loads where the template fixed the
host (the value is inside a link either way, and the backtick above needs no
host).

**A reference or bare URL a value completes is escaped, not refused.**
Rejected: refusing the head of a reference or of a bare URL (`- &$subject`,
`- &#$subject`, `- &#x$subject`, `- &comm$subject`, `- &#64$subject`,
`- http$subject`, `- https:$subject`, `- https:/$subject`, `- ww$subject`,
`- www$subject`): rules 4 and 2 already escape one a value completes, and each
rendered its own text, no mention and no link. That holds for the one value
that is not prose, the login `@$author` writes live: `- &#$author;$subject`
wrote `&#64;octocat` for the account named `64` and rendered a live @octocat,
so rules 2 and 4 fire where any byte of the construct is a value's, a login's
included (`TestAReferenceALoginCompletesIsEscaped`).

**An address the template begins is not refused, since a value writes one
anyway.** Rejected too: refusing an address the template begins
(`- contact local@$subject`, `- mailto:$subject`, each a `mailto:` link to the
value's host). A value writes a whole address under every template and GitHub
links it — the one construct rule 2 leaves alive, since an address takes no
backtick in and no additive escape disarms it (`markdown.escapeProseLine`) — so
`- contact $subject` with `local@evil.example` and `- contact local$subject`
with `@evil.example` rendered the same link, the second from text before a
placeholder, which no loader can refuse.

**All three `note.line` values a preset or a `glyph.toml` ever carried load.**
Reach, measured the same day: three `note.line` values are all that a preset
or a `glyph.toml` ever carried — the presets at all 43 tags, the `glyph.toml`
of 47 fleet clones, and every revision of one on every ref of glyph-livefire and
glyph-monorepo-livefire — and each loads.

**The mention fence exempts the built-in `$author` alone.** (2026-08-17) The
fence has exactly one ratified exemption: the built-in `$author`, so the
preset's `@$author` renders as a live mention — crediting the contributor is
intended behaviour, and every peer tool (git-cliff, GitHub's own generated
notes, release-drafter, changesets) pages the author the same way.

**The `$author` exemption is gated by identity, and by shape second.** (t-39fy,
2026-09-14, replacing the shape-only gate; t-ayhq, 2026-11-04, narrowing
identity to one source; mutation row `author-credit-goes-live-by-shape`) What
goes live is the contributor's **login** — the `author.login` GitHub itself
attaches to a commit the API described (the squash arm, `--pr`), else
nothing — and only when that login is one GitHub-handle-shaped token. The gate
lives in `markdown.Line.Mention`, and `walk.NoteCommits` carries the API's
`author.login` through as the only login.

**Nothing read out of the commit itself is a login.** Not the name: it is
never promoted to stand in for a missing login, because a name is not a
login and **no shape tells them apart** — measured 2026-09-13 on golang/tools,
`%an` is `Saleh` for github.com/larrasket, and the shape gate rendered
`@Saleh` — one handle-shaped token, and a stranger paged the moment the
release is published. Not the author address either, GitHub's own noreply
form included: `<id>+<login>@users.noreply.github.com` is typed by whoever
configured git, and GitHub attributes the commit by the id, never by the
login beside it — measured 2026-11-04 on a since-deleted harness with
`GET /commits/{sha}` as the oracle, a commit from
`92862731+refute-a3-nonexistent-zz@…` is attributed to the account id
92862731 names while glyph paged `@refute-a3-nonexistent-zz`, one from
`9999999999+akira-toriyama@…` to nobody while glyph paged `@akira-toriyama`,
and `1+octocat@…` would page @octocat for a commit GitHub shows as mojombo.
The address is self-asserted text, exactly as a co-author address is (below),
so the one rule covers both and the identity has one source (mutation row
`noreply-address-trusted-as-identity`). Rejected: keeping the address as a
second source when its id resolves to its login (`GET /user/{id}`: one more
request per commit, and a second identity to keep correct, for a mention on
direct pushes).

**A credit with no login is the name as plain prose, no at-sign.** (mutation
row `unpaged-credit-keeps-its-at-sign`) Where the API described nothing —
every commit under `--range`, every direct push on the fallback arm, the
fleet's own included — the credit is the name with no at-sign, as any credit
with no login is. A credit with no login renders the name as plain prose with
the template's at-sign dropped (`Robert Pająk`, not
`` `@Robert `` `Pająk`, which fencing the would-be mention produced on
opentelemetry-go): a credit that pages nobody is not written as a mention.
`dependabot[bot]` fails the shape gate on its own login and renders the same
way. Rejected: asking `GET /commits/{sha}` for every landed commit's login
(one request per commit on the free arm, to turn a name into a mention — a
direct push credited by name is honest), and fencing the name with its at-sign
(`` `@Saleh` `` reads as a broken mention and still shows a stranger's
handle).

**Group-derived values keep the mention fence unconditionally.** (mutation row
`line-returns-its-bytes-unfenced.patch`) Group-derived values (`$subject` above
all) keep the fence unconditionally: who a subject mentions is not the author
credit. Rejected: dropping the fence entirely (subjects carry arbitrary text).

**The trailer block is parsed for `$coauthors` and `[[note.trailers]]`, not
grepped.** (2026-09-16; mutation row
`notes-coauthor-is-grepped-not-parsed.patch`) Two facts worth a release line
live below the subject — who co-authored the commit, and why it was made — and
both are git trailers, so glyph parses the block rather than grepping.
`$coauthors` is a built-in because `Co-authored-by` is a git-wide token with a
structured value glyph knows how to read; `[[note.trailers]]` names the words
a repository decided on itself (`Why`, `Ref`, `Escape`), whose values glyph
cannot interpret. Rejected alternative: carrying the same two values in a
`(?s)` `[[patterns]]` group. It truncates a wrapped value, lets trailer order
decide silently whether the value binds at all, credits a trailer-shaped line
sitting in a body paragraph, and would have to be hand-copied into every
repository's config and re-derived per pattern shape — a regex over the raw
message is not a trailer parser.

**Config names the token, glyph alone names the identity.** So the `$author`
exemption stays the only one: a co-author address is self-asserted text that
establishes no login glyph can verify, and a declared trailer is prose, so
both keep the fence and neither can ever page a stranger — whether glyph
mentions somebody is not a key a repository sets. Measured 2026-09-16 across
glyph, glyph-livefire and glyph-monorepo-livefire: every `Co-authored-by` address in
the fleet either sits off GitHub's noreply host (`noreply@anthropic.com`) or
carries a `[bot]` login the handle gate rejects, so no credit could resolve
to a live mention even if the exemption were extended.

**`$coauthors` leaves out the commit's own author.** (t-xtyx, 2026-11-30;
mutation row `coauthors-credit-the-author-again`) A `Co-authored-by` whose
name is the commit's author name is not a second hand — an author is no
co-author of their own commit, whatever the template prints for `$author` —
so `$coauthors` omits it, and a commit with no other co-author drops the
span. The match is the whole name, byte for byte: under the author `Alice` a
credit to `alice` stays, since nothing but the same bytes says the two are
one hand. The trailer is GitHub's own writing — a squash of a dependabot pull
is authored by `dependabot[bot]` and carries
`Co-authored-by: dependabot[bot] <…>` — and the presets' line rendered every
such commit `dependabot\[bot] with dependabot\[bot]`: glyph 12405d2 (#392)
and glyph-livefire's #125, #128, #142 and #152 in the bodies v7.0.0 was about to
publish, all 61 dependabot commits of the last 60 days in 23 fleet clones,
and 303 of the 4,548 commits carrying a co-author across 47 local clones
(measured 2026-11-30). v6.1.0 doubled the credit the same way for a message
with no `---` line; dependabot's YAML `---` hid its block until the oracle
became the commit reader (below). Only the credit is withheld: the block is
parsed as git's reader parses it either way, and a name match can drop a
credit but never page anyone. Rejected: comparing addresses (the address left
the pipeline with the noreply arm, t-v784), comparing against the login (a
name is not a login, above), and folding a name two trailers repeat (1 of the
4,548, in a fork's history).

**The trailer parser is held to git's commit reader by an equality
differential.** The parser is held to git's own commit reader — `git log
--format='%(trailers:only,unfold)'` — by a differential asserting **equality**
on every shape it crosses: the trailers glyph reads off a landed commit are
the ones git reads off it, no more (a trailer git does not report names a
person on a public page as an author of code the commit never claimed) and no
fewer (a credit git reports and glyph drops is a person uncredited).
`TestTrailersEqualGit` crosses heads, blocks and tails, every byte after `---`
and in four other positions, the 25% boundary from both sides under every
git-generated prefix spelling, and a seeded random mix: 15,601 shapes by
default and 44,101 with 30,000 random ones, 0 over-reports and 0
under-reports under git 2.56.0 (2026-11-08; under git 2.54.0 the same counts
with 854 and 6,041 shapes held back, below); the table of named shapes is
re-read off git on every run, so a row cannot pin an answer git does not give.
The rules are git's own, transcribed from `trailer.c`
(`find_end_of_log_message` with `no_divider`, `find_trailer_block_start`,
`find_separator`, `trailer_block_get`), `commit.c`
(`ignored_log_message_bytes`) and `pretty.c` (`skip_blank_lines`), measured
against git rather than modelled, with git's defaults and none of its
`trailer.*` config.

**The trailer oracle's git is 2.56.0, the one version the parser names.**
(mutation row `trailer-token-rule-reads-a-url-as-a-trailer.patch`) The parser
names it (`oracleGitVersion`) because git moved the commit reader's answer
once in the range read: d122e37976 ("trailers: stop recognizing URLs as
trailers", v2.56.0) made a colon opening `://` straight after the token no
separator, so a `token://` line is prose under 2.56.0 and the trailer `https`
under 2.54.0 and 2.55.0 (their `trailer.c`, `commit.c`, `wt-status.c` and
`pretty.c` diffed against 2.56.0's: that rule is the only behavioural change;
older gits were not read). Under older git a Co-authored-by beside a bare URL
line is credited; glyph follows 2.56.0, the side that credits no more than
git's current reader and never a person GitHub does not, and the side CI
judges on (the runners' git is 2.56.0, the machine's 2.54.0 — a parser that
followed the older rule turned PR #360's required checks red, 995
over-reports in 12,961 shapes). So the differential reads `git version` and
compares every shape under any git it runs on except those holding a
`token://` line, which it compares only under 2.56.0 or later and otherwise
counts and names in its output (never dropped silently; `TestTrailers`' URL
rows pin them under older git, standing on the table alone and saying so).
Across the local fleet clones the two gits' `%(trailers:key=Co-authored-by)`
answers are identical on all 33,640 commits (measured 2026-11-08), so the
version decides the gate and the oracle, not a credit the fleet has seen.

**The trailer oracle is the commit reader, not `git
interpret-trailers --parse`.**
(mutation row `divider-hides-the-block-below-it.patch`) The two share every
rule but one: interpret-trailers reads a message being written or a patch
mail, where a `---` line starts the diff, so it discards everything from the
first `---` down; `%(trailers)` sets `no_divider` (pretty.c), as every reader
inside git does, because a landed commit carries no patch. glyph reads landed
commits, so a `---` line is message text and the block below it is read.
t-pspd (2026-11-04) was ruled from the wrong oracle — it widened the divider to
`--- text` — and the widened divider dropped credits that git's reader and
GitHub's `Commit.authors` both show: glyph e2b2bec (a `--- line` wrapped
inside a body paragraph), furrow e29a824, ec3342e and 05e9ba7 (the old
`--- (和訳)` separator) and AzooKeyKanaKanjiConverter 55ffe3c (a CRLF
dependabot squash whose YAML `---\r` sits above GitHub's `---------`), the
only five co-author differences across 127,696 real commits in 17
repositories (measured 2026-11-08; each credited again by
`TestTrailers` and by the fix's end-to-end run).

**The trailer parser's message starts and ends where git's reader puts them.**
(mutation rows `leading-blank-lines-stand-as-the-title.patch`,
`scissors-spelling-inside-a-line-cuts-the-message.patch`,
`message-end-ignores-nothing.patch`,
`conflicts-list-opened-by-a-lowercase-header.patch`) The message starts where
the reader starts it — leading blank lines skipped — and ends where the
reader ends it: above the scissors line
`# ------------------------ >8 ------------------------` (a line of its own,
at the message's start or after a newline — the spelling inside a trailer's
value is text), and above a trailing run of comment lines, empty lines and
an old-style `Conflicts:` list — the header byte-exact, `conflicts:` is a
trailer — with its tab-indented paths (`ignored_log_message_bytes`). A Conflicts
tail glued under a Signed-off-by block had counted as a trailer line and lifted
a 2-of-9 block over the 25% line (review of t-hd7d).

**The trailer parser reads the message as git recorded it, closing newline
included.** (`RawCommit.Recorded`, carried beside the `Message` every other
reader judges — §2.1; mutation rows
`trailer-block-read-off-the-trimmed-message.patch`,
`gitsource-log-trims-the-recorded-message.patch`) The reader's start and end
are byte rules: `Conflicts:\n` closing the object is the ignored list and
`Conflicts:` closing the input an empty trailer, and the newline-stripped text
cannot say which the commit carries. Read off the stripped text, a bare final
`Conflicts:` line lifted a 2-of-9 Signed-off-by block over the 25% line (Trent
credited, `%(trailers)` credits nobody) and closed the message as a one-line
block (Peggy dropped, `%(trailers)` credits her; measured 2026-11-08,
git 2.54.0 and 2.56.0).

**A final bare `Conflicts:` line reads differently on the git and API arms.**
The API arm cannot carry the newline: GitHub's `commit.message` never has it
(§2.1) and no field says whether the object does. So a commit git recorded
with a final bare `Conflicts:` line reads as the ignored list wherever glyph
reads the commit off git — every commit under `--range`, and every commit the
`--since-tag` walk takes off the released branch rather than out of a pull's
listing: a direct push and a commit GitHub has not indexed yet (the fallback
arm) and an `exclude_authors` author's commit. That line reads as the empty
trailer `Conflicts` wherever glyph reads the commit off the API: every commit of `--pr`,
and every commit of a pull the `--since-tag` walk expands (measured 2026-11-08,
git 2.54.0 and 2.56.0). That is the one shape where the arm decides, stated here
rather than plumbed as a bit the API does not have. Its reach: 0 of 33,928 fleet
commits carry a `Conflicts:` line at all (measured 2026-11-08; 14,082 of them,
GitHub's squash and merge commits, are recorded without a closing newline and
19,846 with one).

**A trailer token is one run of ASCII letters, digits and hyphens.** The token
is one run of ASCII letters, digits and hyphens, optional blanks, then the
colon: `Fix#1:` and `Révisé:` are prose, `Why :` is the token `Why`,
`Why ://x` too (a blank before the colon disarms the URL rule), and
`https://x: y` or a bare `https://…` line is prose under the URL rule above —
one in a block git did not write into voids it, credits included, where
git 2.54 and 2.55 read the trailer `https` and credit the block.

**A `[[note.trailers]]` token outside the trailer alphabet is refused at load.**
The loader holds a `[[note.trailers]]` token to the same alphabet, from its one
home (`config.IsTrailerTokenByte`, which the block scan reads too): a token
holding any other byte — `Fix#1`, `Révisé`, `Why_not`, `Ref.` — names no
trailer git reads (it loaded and rendered its placeholder empty on every line
at exit 0), so it is refused at load, exit 2 (t-dzxw, measured 2026-11-09
under git 2.54.0 and 2.56.0; mutation row
`trailer-token-loader-admits-a-name-git-never-reads.patch`).

**A trailer block holds prose only beside a git-generated line, at least a
quarter being trailers.** (mutation rows
`signed-off-block-voided-by-one-prose-line.patch`,
`continuation-under-prose-is-not-prose.patch`,
`git-generated-prefix-without-its-space.patch`) A block is the trailers when
every line of it is a trailer, a continuation or a comment — one prose line
voids it — **or** when it holds a line git generated
(`Signed-off-by: `, `(cherry picked from commit `, byte-exact, the trailing
space included) and its trailer lines are at least a quarter of it, a
continuation under prose counting as prose, in which case the prose lines
are dropped and the trailers around them kept (t-hd7d, 2026-11-04: glyph
voided such a block, so a `git commit -s` author lost every credit beside one
prose line).

**Three trailer shapes answer nothing, each silently.** The three are a
trailer in its own paragraph above the footer, a block with no git-generated
line holding one prose line, and a block that is the message's only
paragraph. The second is the sharp one — an unindented wrapped line, or the
fleet's own `Generated with …` footer placed inside the block, voids the whole
block and takes the co-author credit with it.

**Where git and GitHub differ on co-authors, glyph follows git and credits
fewer.** GitHub's own co-author rule is unpublished and wider than git's: on
a since-deleted harness it credited every shape git 2.56.0's reader credits and
four more — below a scissors line, under a Conflicts tail that tips the 25%
line, a prose-plus-trailer block with no sign-off, and beside a bare URL line
(11 shapes probed 2026-11-08). glyph follows git, so where the two differ glyph
credits fewer, never a person GitHub does not.

**A placeholder no commit binds does not load.** (mutation rows
`config-line-placeholder-unbound`, `config-note-line-cites-an-unlandable-group`,
`config-note-line-cites-a-skip-group`) A name that is not a built-in, not a
declared trailer and not a group some rendered commit's winning pattern
captures resolves empty on every line, and inside a span it takes the span
with it — `$[ ($pull)]` for `$pr` rendered every line without its citation, at
exit 0. The legal set is the union over the patterns whose groups a commit
binds (`config.Pattern.bindsGroups`, the predicate §4.1's scope-word check
reads): a `skip` pattern's commit is in no section and an `unlandable` one
renders through the fallback, so neither counts. Measured (t-f2cb): before it, a
`$branch` only a skip pattern captured loaded and rendered empty at exit 0.

**The fallback's `$subject` completes a template; it never carries one.**
(mutation rows `config-note-line-refuses-the-fallback-subject`,
`config-note-line-cites-the-fallback-subject-alone`) The fallback binds
`$subject` for every commit no pattern claims, whatever the patterns name their
groups (`config.FallbackGroup`, the name the renderer keys the fallback off),
and for no other commit. So where no pattern binds `subject`, `$subject` is
legal beside a group a pattern binds — `- $title$subject`, each line filling
the one its commit binds (`TestGroupFallbackBindsSubjectUnderAnyGrammar`) —
and refused when it is the template's only name beyond the built-ins and
trailers, the refusal naming the names the file can bind. In the same
measurement (above), a file whose subject group is `title` was refused
`$subject` outright while the fallback bound it for every bot line — so its
`- $title @$author` rendered each such line as `-  dependabot\[bot]`, the text
gone, with no spelling that kept it (2026-09-29). Making `$subject` legal
unconditionally fixed that and loosened the loader (2026-10-04): the gemoji
preset with its group renamed `subject` → `title` and `note.line` left as
written, which adfc5e1 refused at exit 2, loaded and printed every matched
commit's line with its text gone (`-  akira`) at exit 0, and with sections on
the semver axis only — where the fallback never renders — `$subject` filled no
line at all. The rule reads the template and the patterns, not
`note.sections`: `- $title$subject` under semver sections only loads, its
`$subject` empty beside the `$title` that carries each line's text.
Rejected: refusing a template that cites a name the fallback cannot bind —
`- \[$scope\] $subject`, the idiom above, renders a bot line with an empty
scope and its text (measured 2026-10-04 with the brackets bare, which loaded
then: `- [] Bump foo from 1 to 2`; `- \[\] x` today, which GitHub renders
`[] x`), the per-winner
rendering every pattern already gets (a pattern with no scope group leaves
`$scope` empty on every line it wins), so that refusal would ban citing any
group but `$subject`; it is
rejected on that ground alone, since no fleet file would have moved (42
measured, every `note.line` citing only built-ins and `$subject`). Also
rejected: refusing a template that does not cite `$subject` — whether a bot
line shows its text is the template author's call, not a name nothing binds
— and deriving the fallback's name from the patterns, which is undefined
when two of them name the text differently. The `$subject` rule above is
neither refusal: `- $title$subject` cites a name the fallback cannot bind
and loads, and a template citing no `$subject` is never asked about it.

**A `[[note.trailers]]` name may not be a name a commit binds.** A
`[[note.trailers]]` name is held to the same set from the other side. A
trailer outranks a group at render, so it may not take a name a commit binds —
a group of a pattern whose groups a commit binds, or `subject` whatever the
patterns call their groups — and a group only a `skip` or `unlandable` pattern
captures, which binds nothing, leaves its name free (mutation rows
`trailers-may-shadow-the-fallback-subject`, `trailers-count-a-skip-group`).
Measured 2026-10-04, identically before t-f2cb: a title-grammar file with a
trailer named `subject` loaded and rendered each bot line as `- `, its text
replaced by an absent trailer, at exit 0, and a trailer named after a
skip-only `branch` group was refused as "$branch would mean two things".

**`draft_on_none` keeps an `Unreleased` placeholder draft through a none
verdict.** (a `glyph.toml` key; the mechanism is `internal/draftplan`) With it
on, a none verdict maintains an `Unreleased` placeholder draft instead of
deleting the rolling draft, and the next real verdict retags that same draft to
the real version through the ordinary keep-selection path (mutation row
`draftplan-none-forgets-the-placeholder.patch`). The placeholder tag is
deliberately not house-shaped — publishing it by hand cannot burn a version
tag or wedge the published floor — and it is claimed as glyph-managed even
with the flag off, so flipping the flag off converges the artifact away.

## 4. Squash-safe mechanism — release-time re-read (stateless)

On a release run, walk `<walk base>..HEAD` over `main`'s **merge points**;
for each, resolve its PR via `GET /repos/{o}/{r}/commits/{sha}/pulls` and fetch
that PR's individual commits via `GET /pulls/{N}/commits`; classify and
max-fold. **Nothing is persisted** — recompute-from-git each run, idempotent and
self-healing. Every verdict command runs **inside a git checkout** of the
repository being released — the walk base, the version base, and the draft's
target sha all come from local git; tags are never fetched over the API.

**The walk reads ahead: a run that holds a token fetches the answers to its two
questions a hundred commits at a time, and REST stays the reader of record.**
(t-6bmn, 2026-12-27; mutation rows
`walk-asks-about-its-range-a-commit-at-a-time`,
`read-back-asks-about-its-window-a-commit-at-a-time`) The walk announces the
commits it is about to ask about: its range before the first visit, and each
window it reads back behind the base (`walk.Pulls.Expect`). The reader that
ships (`github.ReadAhead`) fetches the answers for a **batch** of up to a
hundred announced commits over GraphQL: one request for the batch's
`associatedPullRequests`, one for the listings of the pulls those commits
merged, and one per hundred listed commits for their parents. Each request
costs one point (GraphQL's own `rateLimit { cost }`, 2026-12-27) of the 1,000
points an hour GitHub documents for a workflow's token. That budget is separate
from the token's 1,000 REST requests an hour.

The reason is what one request per question costs: a request per commit of the
range and one more per merged pull in it, on every push to `main` and every
push to a pull request, over a range that shrinks only at a release. dotfiles'
walk over `v0.2.0..v0.3.0`, 390 commits, took 715 requests and 274 s: 393
`commits/{sha}/pulls` and 322 `pulls/{N}/commits` (measured 2026-12-27 through
a recording stand-in for the API). On that day dotfiles' workflows reached the
token's limit repeatedly, and the required checks that share the token failed
with the walk. Read ahead, the same walk takes 21 requests and 33 s: 19 over
GraphQL, and two over REST for the range's first commit ("REST answers a
repository's first question" below). With every question read ahead, the first
one included, `bump`, `notes`, `release --dry-run` and `preview --pr` over that
range printed the same bytes on stdout and on stderr both ways, at 715 and 19,
715 and 19, 716 and 20, and 727 and 24 requests (measured the same day).
`TestSinceTagReadsAheadWithACredential` holds the two readings to one answer on
a small range.

Under a workflow's own token the result is the same. Over glyph-livefire's
`v2.0.0..main`, 105 commits, `bump --json` and `notes` printed the same bytes
with the read-ahead and without it. GitHub's `rate_limit` rose by 107 and 106
REST requests for the two walks without it, and by 1 REST request and 1 to 2
GraphQL points for each walk with it (glyph-livefire#310, run 52112248055,
re-run while no other run was in progress, 2026-12-27; that binary read the
first question ahead too). A job that held
`contents: read` alone printed the same verdict and no batch failed, so on a
public repository the read-ahead needs no permission the walk did not have.
`e2e-v2.yml` at the same commit is green, with no failed batch in its log (run
52112245958).

**The walk still asks one question at a time.** The announcement asks nothing
and answers nothing. Each question is answered when the walk reaches it, from a
batch or by its own request. So a failure is read at the commit the walk is on,
a refusal already found still outranks it ("The walk's refusal goes out once
the whole range is walked" below), and a walk that stops early has paid only
for the batches it reached. An answer is handed out once: a question asked
again is a request (`TestReadAheadHandsAnAnswerOutOnce`).

**A batch answers only the shapes measured equal over both APIs.** The two APIs
were compared field by field: the pull's number, `merged_at` and `merge_commit_sha`,
and each listed commit's sha, author name, `author.login`, parents and message.
Over dotfiles' range that is 393 commits and 322 listings of 540 commits. Over
glyph-livefire's `main` it is all 252 commits and its 126 merged pulls of 171
commits. Neither showed a difference (2026-12-27), and
`TestLiveFireReadAheadAnswersWhatRESTAnswers` asks the real API both ways.
Every one of those commits had no pull or exactly one, merged. So a batch
answers those two shapes and leaves each of these to its own REST request:

- a sha GitHub does not hold, which GraphQL answers `null` and REST answers
  with the 422 the lag arm reads;
- a second associated pull, because the order is GitHub's and decides which
  pull claims a commit, and no measured commit had two;
- an unmerged pull;
- a listing past one page of 100 commits;
- a listed commit with more than ten parents;
- a listed commit GraphQL does not return.

`TestReadAheadAnswersWhatTheClientAnswers` names each shape and the request it
goes out as (mutation rows
`read-ahead-reads-an-unknown-commit-as-a-direct-push`,
`read-ahead-picks-among-two-associated-pulls`,
`read-ahead-truncates-a-listing-past-a-page`).

**For about five seconds after a merge, either API can answer the merge commit
with no pull.** Three pull requests were merged by squash, and each merge
commit was asked about over both APIs at once, twenty times each, for 17 s or
more (measured 2026-12-27 on glyph-livefire#307, #308 and #309). Over both APIs
some answers held no pull, and an answer that named the pull was followed by
one that did not. The last answer with no pull came 3.5, 4.8 and 4.7 s after
the merge over REST, and 5.2, 4.6 and 4.4 s after it over GraphQL. Every later
answer named the pull. The harness's `release` job reached its glyph step 37 s
after the first of those merges. So an empty answer in those seconds is the lag
that the walk's direct-push warning names, over either API. Three samples do
not show GraphQL settling later than REST, and they do not prove that it never
does.

**A batch that fails costs requests, never an answer.** A batch GitHub fails is
warned about once, and the rest of the run asks a request per question
(`TestReadAheadFailedBatchCostsRequestsNotAnswers`, mutation rows
`read-ahead-keeps-asking-after-a-failed-batch`,
`read-ahead-trusts-data-beside-an-error`). A failure is a status, or an
`errors` entry beside the data: GraphQL answers 200 with the fields it could
resolve and an `errors` entry for each it could not (measured 2026-12-27 with a
pull number that does not exist), and GitHub documents the same 200 for a
request past the rate limit (docs.github.com, "Rate limits and node limits for
the GraphQL API"). So no field beside an error is read. Rejected: failing the
walk at 4. The answer is one request away, and GraphQL was taken on for its
cost alone, so its failure is no reason for a release to fail.

Nothing is read ahead without a token: GraphQL's anonymous rate limit is 0, a
403 naming the limit (measured 2026-12-27), where REST reads a public
repository anonymously (`TestReadAheadNeedsACredential`, mutation row
`read-ahead-asks-graphql-without-a-credential`). A single question is not read
ahead either, because it is one request both ways.

**REST answers a repository's first question, and no batch goes out before it
has.** (t-6bmn, 2026-12-27; `TestReadAheadLeavesTheFirstQuestionToREST`,
mutation row `read-ahead-asks-graphql-for-a-token-rest-refuses`) A private
repository answers `GET /commits/{sha}/pulls` with 403 to a token without
`pull-requests: read`, and the walk exits 4 at its first commit (§6,
"`release.yml` declares `pull-requests: read`, and every caller grants it").
What GraphQL answers that token is not measured: glyph-livefire is public, and
there a job that held `contents: read` alone read every pull over both APIs. An
`errors` entry would fail the batch and leave the 403 to REST. An empty list
with no error would read every commit as a direct push, and a run that exits 4
would release from the squash subjects instead. So the reader sends its own
REST request for each question until one is answered, and a batch goes out only
after that. A token that REST refuses fails the walk at the first commit, and
every batch is read with a token that has read a pull list over REST. The price
is that request, and one more when the first commit is a merge point, because
no batch lists its pull. Those two are the REST requests among dotfiles' 21.
With the rule, at f722ee8, `bump` over that range answered v0.3.0, and `notes`
printed the notes below the hand marker of the v0.3.0 release dotfiles
published, which glyph v8.1.1 wrote without the read-ahead (dotfiles run
52084714390). Every byte was the same except the host in the compare link,
which `notes` reads from the address of the API it is given. Over
glyph-livefire's `v2.0.0..main`, 105 commits, `bump --json`
and `notes` printed the same bytes on stdout and on stderr from `main`'s binary
and from this one, at 168 requests and 10 (both measured 2026-12-27 through a
recording stand-in for the API).

**Rejected: keeping answers between runs, and reading parents inside the
listing.** A cache of resolved pulls — an Actions cache, a file on a branch —
is a second source of truth to invalidate, where "Nothing is persisted" above
lets any run heal the one before it. Parents asked inside the listing query
are priced by the page the listing could return: 101 points for a hundred
pulls. Asked by sha afterwards, the same hundred pulls cost 2 points and one
more per hundred commits they list (GraphQL's own `rateLimit { cost }`,
2026-12-27). The files of a commit no branch holds (§4.1) stay a request each:
GraphQL lists no commit's files.

**The walk base is a release HEAD contains.** (t-n5tw, ratified 2026-09-29;
mutation rows `walk-base-reads-a-tag-head-does-not-contain`,
`merged-tags-lists-every-tag`) Every resolution that reads a base out of the
tags takes the highest parseable tag on the line among the tags **HEAD's history
holds** (`git tag --merged HEAD`), never among every tag the clone carries. That
covers a bare `--since-tag`, `below:`, and the step base a source without one
falls back to (`bump --range` and `--pr`, `preview`'s current). The rule is
git's answer, not a heuristic: the ancestry fact the footprint mapping below
takes as *landed*. It is also the field's: `git describe`, GoReleaser's previous
tag (`describe tags/<tag>^`), semantic-release (`git tag --merged <branch>`,
highest version, under a `before` bound that is `below:`'s), and release-please
(a release whose sha the branch's history lacks is skipped). A tag outside that
history is another history's release — or, on an unmerged topic branch, the base
branch's release, which the branch has yet to follow — and baselining on it was
silent both ways it happens.

One cut later on a descendant — a checkout at an older commit — contains
everything HEAD holds, so the walk folds none. glyph-monorepo-livefire's
frozen-coordinate tier collapsed to `none` on every line at v3.3.0 (measured
there 2026-09-11, line tags planted on a descendant of the coordinate), and that
harness pruned `git tag --no-merged "$FROZEN"` by hand from #15 there until
glyph-monorepo-livefire#48 (2026-11-04) — this rule, written in shell because the
binary lacked it, and dropped once the arms could exercise the rule itself:
measured at the coordinate with every later tag left in the clone, arm (a)'s
literal is unchanged. A release run at an older commit (a re-run, which GitHub
documents as running at the original event's sha) whose own range folds above
none folded none instead and **deleted the rolling draft**, hand region included
(measured 2026-09-29 at adfc5e1 on a stand-in API: v0.2.0 published on a
descendant, the v0.3.0 draft standing, one `DELETE`); over what HEAD holds it
steps to the version v0.2.0 already published and is refused at the floor with
nothing written (`TestReleaseAtAnOlderCommitRefusesAtTheFloor`; the fold at an
older coordinate is `TestSinceTagFrozenCoordinateSeesItsOwnTags` and, per line,
`TestPackagesFrozenCoordinateSeesItsOwnTags`).

One on a maintenance or side branch re-admits what that branch's releases
shipped and steps from a number this line never released. On `release/v1`,
forked at v1.9.0 with v1.9.1 cut there after main's v2.0.0, `bump --since-tag`
answered v2.0.1 out of the released backport; a backport pull's preview said
the same, and `release --dry-run` drafted it. A side branch's v9.0.0, forked
before v1.1.0, stepped main to v9.1.0 over a commit v1.1.0 had shipped (both
measured the same day). Over what HEAD holds the maintenance line answers
v1.9.2 and main answers v1.1.1 (`TestSinceTagMaintenanceBranchStepsItsOwnLine`,
`TestSinceTagBaseIsAReleaseHEADContains`). The shape is not confined to
fixtures: google-cloud-go carries 32 tags its main does not hold — maintenance
releases such as `storage/v1.61.5` on `release-storage-1.61.5` — and on that
branch the old rule resolves main's `storage/v1.68.0` (measured 2026-09-29).

**Refusing on a tag HEAD does not contain loses where the answer is known.**
Refusing instead — take the highest tag anywhere, exit 4 when HEAD does not
contain it — was the other candidate, and it loses where the answer is known.
On a maintenance branch that refusal is permanent: every bare walk, every
`bump --range` step base and every backport pull's preview refuse there
(measured 2026-09-29 on a prototype of it against a stand-in API). That is a
structural refusal, the shape #66 declined an exit for, and on the preview it is
the refusal this section declines for an advisory surface, since it takes the
whole verdict comment down. It also kills the first tag-time notes of a new
major whenever the previous major took a maintenance release above the fork:
`notes --since-tag=below:v2.0.0` exited 4 where both other resolutions render
the same body (the same prototype) — goreleaser's step dying behind a tag that
already exists, t-s5n4, the failure `below:` exists to end.

**The published floor reads the releases listing, not HEAD's history.** The
published floor reads the **opposite** set on purpose: the releases listing,
every published release on the line whether HEAD holds it or not. It answers a
namespace question — what can still be published — and a tag name is taken
wherever its commit sits (measured 2026-09-29: a published v0.3.0 the checkout
lacks refuses v0.2.1 at 4). The two meet where they must. A published release
outside HEAD's history at or above the next version is refused at the floor:
the side branch's published v9.0.0 refuses main's v1.1.1, where the old rule
drafted v9.1.0 (measured 2026-09-29) — and a hotfix published off the default
branch is refused the same way, where the refusal is a price, not a catch
(below). That is also why `release` never drafts a maintenance version: it
writes only from the default branch (below), and even its dry run on
`release/v1` is refused at the floor (v1.9.2 under a published v2.0.0, measured
2026-09-29). And a run at an older commit whose range folds above none is
refused there whenever the release it runs behind was published from glyph's
own verdict: the max-fold is monotone, and that release's range held this one.

**The floor's refusal lists every published release at or above the computed
version, and each escape that has a means.** What the refusal says is the
operator's only guide off the floor, and its old text misled (t-hrfr case R4,
2026-11-27, on a since-deleted harness: stray published releases v6.90.0 and
v6.91.0 above a v0.1.x line). It said a deleted release's tag is permanently burned and
offered "bump past it", which has no means: no flag sets the version, and no
sigil steps a 0.1.x line past v6.91.0. One of three cold readers acted correctly
— one refused to delete because of the burn and planned a bump to v6.92.0, one
handed the decision back, one deleted v6.91.0 alone and left v6.90.0 as the next
refusal. The burn is conditional: with immutable releases off, deleting a stray
with its tag clears the floor (measured the same day on that harness:
`release --dry-run` after the deletion drafted v0.1.1 at exit 0); with them on,
a deleted release's tag name can never be reused (GitHub's rule; the hub's
`docs/immutable-releases-hardening.md`), and the floor, reading only the
releases listing, cannot see a burned name. So the refusal lists every published
release at or above the computed version, since one cleared alone leaves the
next to refuse on the following run, and gives each escape that has a means: a
run behind them (a re-run at an older commit) needs nothing, one the line
released off its branch is landed with a merge commit (`git merge -s ours`,
below), one published by mistake is deleted with its tag.

**The floor's refusal names the immutable-releases read instead of making it.**
The refusal names the read that tells the two deletions apart (`gh api
repos/{owner}/{repo}/immutable-releases`, measured `"enabled":false` on glyph
and on a since-deleted harness and `true` on facet, 2026-11-27) instead of making it: the read needs admin
access the release job's token lacks (GitHub's docs, not measured), so in CI it
would add a failure mode and an "unknown" arm for wording alone, and whether a
listed release is the line's own or a mistake is a question glyph cannot answer
whatever the setting says.

**The walk-base rule has two prices, each measured on a stand-in API.** The
rule has two prices, each measured 2026-09-29 on a stand-in API: the two
blocks below.

**A topic branch answers as of its fork point.** Forked between v1.0.0 and
v1.1.0, `bump --since-tag` answered v1.0.0 → v1.1.0 over a commit v1.1.0
shipped, where the old rule answered v1.1.1; forked at v1.0.0, `bump --range`
stepped v1.0.0 → v1.0.1 where the old rule stepped v1.1.0 → v1.1.1. No fleet
verdict runs there: `pr-verdict.yml` checks out the pull's base, sill's
`api-guard` runs `bump --range` on the pull's merge ref and reads `.level`
alone, and `fleet-preflight` walks `origin/HEAD` — and the authority rule below
already calls a walk from a non-default ref silently wrong. Ask for a topic
branch's verdict on its merge ref or on its base.

**A hotfix published off the default branch refuses main's patches at the
floor.** With v1.2.1 cut and published on a branch off v1.2.0, main's history
lacks the tagged commit whether main never takes the hotfix's change or takes it
by squash — to this rule the two are one input. A patch on main then computes
v1.2.1 from v1.2.0 and is refused at the floor (exit 4), on every patch-level
push until a minor lands, where the old rule drafted v1.2.2. The escape is to
land the tagged commit itself with a merge commit: main then holds v1.2.1, and
the next patch drafts v1.2.2. That merge brings the hotfix's change with it;
where main must not take it, `git merge -s ours` records the tagged commit and
keeps main's tree, with the same v1.2.2 (measured 2026-10-04 with
`release --dry-run`: on both shapes two patches were refused and a minor then
drafted v1.3.0; after either merge the next patch drafted v1.2.2).

**A run whose commit a draft has already passed writes nothing, and ends at 1.**
(t-z5vb) GitHub re-runs a push's run at that push's commit, so "Re-run all jobs"
on an old run folds a shorter range than the one the draft was written from. A
run that writes on that range takes the draft back to an older commit and an
older version: the v2.0.0 draft at main's tip became v1.1.0 at the commit of an
earlier push, and stayed so until the next push (measured 2026-12-28 at v8.1.2
on a since-archived harness). At a docs-only `=` commit behind a published
v0.2.0 the range folds none, and the standing v0.3.0 draft is deleted, hand
region included (measured 2026-09-29 on a stand-in API). A push's run that the
next push's run overtakes is the same writer, in a caller whose release runs are
not queued behind one another.

So `release` compares its target with the commit that each draft it would
rewrite or delete points at, before the first write:

- **A draft at the target or at a commit its history holds is this run's to
  write.** Git answers that from the checkout, so an ordinary push, and the
  newest run started again, cost no request.
- **For any other draft, `release` asks GitHub for the branch's tip.** A run at
  the tip writes: after a reset of the branch to an older commit, the draft
  points at a commit the branch dropped, and this run corrects it.
- **Behind the tip, `release` asks GitHub how the two commits compare.** A push
  that lands after the checkout is not in the clone, so git cannot answer. Where
  the draft's commit is the later one, the run writes nothing. Where the two
  are on different histories, it writes.

One such draft stops the whole run, every line of a `[[packages]]` repository
included: the run that wrote it read a range that holds this one. The verdict is
the refused run's, below: exit 1, the level and the next version the walk read,
`action` none, and no `tag`, so no caller attaches this run's files to a later
commit's draft. A dry run answers the same, because its `action` is what the
real run would do. A read that fails ends the run at 4 with nothing written. The
published floor and the body limit still refuse first, at 4. Mutation rows
`release-old-run-takes-the-draft-back`,
`release-reset-branch-keeps-the-dropped-commits-draft`,
`release-push-asks-github-about-a-draft-in-its-history`,
`release-draft-on-another-history-stops-the-run`,
`release-unread-comparison-lets-an-old-run-write` and
`release-dry-run-previews-a-write-the-real-run-skips`.

Measured 2026-12-29 on glyph-livefire, with the draft at main's tip and "Re-run
all jobs" on a run of the commit before it: v8.1.2 moved the draft back to that
commit (run 52480740713, attempt 2), and glyph with this check left the draft's
tag, target, body and attached file as they were (run 52481607424, attempt 2).
The run at the tip updated the draft both times it ran (run 52482698472,
attempts 1 and 2).

Three prices are left. The drafts are listed once, so a newer run that writes
between that listing and this run's write is still overwritten; a caller whose
`concurrency` group queues its release runs, as README's does, never has two at
once. Without `$GITHUB_REF` no branch is named, so a release run by hand from an
old checkout still takes the draft back. And a draft that a human pointed at a
branch instead of a commit is not compared.

- **Rejected: refuse a run whose commit is not the branch's tip.** The next
  decision has the reason: behind a tip whose push started no run, nothing would
  write the draft.
- **Rejected: refuse in the jobs that attach the files.** They read the draft
  after glyph has moved it, so a refusal there leaves a draft whose files belong
  to another commit than its target.

**A run whose commit is no longer its branch's tip, and whose draft GitHub
refuses, ends at 1.** (t-b81s) GitHub refuses a workflow's `GITHUB_TOKEN` a draft
whose target holds other `.github/workflows` files than every branch's tip: 403
`Resource not accessible by integration`, on the create and on every update that
sends the target. The permission it lacks is `workflows`, which a workflow
cannot grant its token. Measured 2026-12-29 on glyph-livefire, by a job holding
`contents: write` that pointed one draft at each target in turn:

| target | answer |
|---|---|
| main's tip | 200 (3 of 3) |
| main's previous commit, a workflow file apart from the tip | 403 (3 of 3, 7 s apart) |
| the same commit once a branch pointed at it | 200 (2 of 2) |
| a commit on no branch's tip that holds the tip's workflow files | 200 (6 of 6) |
| another branch's tip that adds a workflow file | 200 (3 of 3) |

So the refusal needs a push that changes a workflow to land while an earlier
commit's run is under way, and that is what a rollout is. All four runs whose
403 the board records had it (canon twice, glance, glyph-livefire), and so had
the runs behind an earlier diagnosis, "several repositories' runs `PATCH` in the
same second": on 2026-07-21 the run that went red in each of six repositories
was started within two seconds of a fleet-sync commit that changed a workflow,
and its own commit was the one before (read off the runs and the history,
2026-12-29).

The refused run is behind the tip, and the tip's push started a run of its own
that walks everything this one did. So the refusal costs nothing but the red
run, and `release` answers it with the soft no-release: 1, which every caller
already folds into a green no-op. The verdict carries the level and the next
version the walk read, `action` none, and no `tag`, so no caller attaches files
to a draft this run did not write. It is not `0`, for the reason a publish that
an update meets is not (below): a green verdict lets the caller's next step act
as if the draft were written.

The same 403 is GitHub's answer to a token that may not write releases, and the
headers do not separate the two either (`x-accepted-github-permissions` reads
the same on the 200 and the 403). What separates them is the branch: glyph reads
its tip after a refusal, and only a tip that is not the checkout's HEAD makes
the run superseded. At the tip, with no `$GITHUB_REF`, or with the tip
unreadable, the refusal stays 4. A token that may not write is therefore green
on a superseded run and red on the tip's. One price is left: glyph does not look
for the tip's run, so behind a `[skip ci]` tip that changes a workflow the
refused run is green, and the draft waits for the next push. Mutation rows
`release-superseded-by-a-newer-commit-goes-red`,
`release-refused-at-the-tip-ends-green`,
`release-superseded-run-names-a-tag-it-did-not-write` and
`release-write-rate-limit-reads-as-a-refusal`.

- **Rejected: ask for the tip before every write, and write nothing behind it.**
  It takes the draft away from runs GitHub lets write: behind a tip whose push
  started no run (a `[skip ci]` commit, a push made with a `GITHUB_TOKEN`)
  nothing would write the draft at all.
- **Rejected: send the refused update without its target.** GitHub takes it
  (measured the same day), and the draft then lists commits past the commit its
  tag would be cut on.
- **Rejected: retry the refusal.** glyph did, on the earlier diagnosis, and the
  three runs recorded in December spent the whole schedule (1 s, 4 s, 16 s) on
  it. A 403 that spells no rate limit is not retried any more, on any request
  (mutation row `retry-replays-a-403-that-spells-no-rate-limit`).

**A hand-cut tag escapes the monotone argument, a bare tag the floor.** The
hole is named rather than closed. A later tag cut **by hand** below glyph's
verdict escapes the monotone argument. And a tag outside HEAD's history that was
never published — a bare `git tag` — at exactly the next version is invisible
to the floor: the draft takes a name the tag already holds, and a publish binds
the release to that tag's commit. This rule opens that collision where the old
one stepped over the tag (measured 2026-09-29: an unmerged bare v1.2.1 hotfix
tag, main drafting v1.2.1 where it drafted v1.2.2). Measured 2026-09-29 on
clones of 22 tagged fleet repositories: none holds a tag outside its default
branch, and glyph-monorepo-livefire's 24 line tags are all on main, so closing it
would guard a class the fleet does not have.

**A shallow checkout reads every tag, and `release` refuses its walk.**
(mutation row `shallow-checkout-resolves-from-a-truncated-history`)
A **shallow** checkout cannot say what its history holds: `--merged` stops at
the depth, so a `--depth 1` clone with its tags fetched held none, and v2.0.0 →
v2.1.0 read as v0.0.0 → v0.1.0 (measured 2026-09-29). A shallow checkout
therefore reads every tag, the set this resolver read before, and the walk
records it as unread (below), which `release` refuses. `actions/checkout`
fetches no tags at a non-zero depth (glyph-livefire's `livefire.yml` records it),
and every fleet release and preview step checks out with `fetch-depth: 0`.

**An unborn HEAD holds no tags and answers empty.** (mutation row
`merged-tags-fails-on-an-unborn-head`) An unborn HEAD — a repository before its
first commit — holds no tags and answers empty rather than failing, as the
unfiltered listing did (`TestMergedTagsOnAnUnbornHEADIsEmpty`).

**An explicit `--since-tag=TAG` is untouched by the walk-base rule.** An
explicit `--since-tag=TAG` is untouched: naming a tag names the release being
redone, and it is the escape on any branch.

**The walk-base rule costs two git calls per resolution.** The rule's cost is
two git calls per resolution — the shallow probe and `git tag --merged`, the
dear one — once per declared line on a packages walk: `--merged` took 0.14 s
over google-cloud-go's 7,935 tags without a commit-graph, which a fresh clone
lacks, 0.03 s with one, against 0.01 s for the plain listing — about 29 s over
its 204 lines at the fresh-clone rate (measured 2026-09-29).

**A merge point is whatever commit GitHub named `merge_commit_sha` for the
pull.** A merge point is whatever commit GitHub named `merge_commit_sha` for the
pull — the squash commit, a rebase-merge's last commit, or (the merge-commit
button) the **merge commit itself**, whose `merge_commit_sha` is its own sha.
One equality resolves all three.

**The walk excludes no commit before the merge-point lookup.** The walk
therefore excludes **no commit** before that lookup: a merge point's subject,
its parent count and its author are how GitHub *shapes a pointer*, not evidence
about what it points at. Judging the shape first is what let one click on the
merge button drop a whole PR out of both the version and the notes, silently, on
the fleet repositories that allow the button (31 of 34 on 2026-07-21, §7;
t-7zt7); the message rules still apply, one step later, to any commit no pull
request explains — which is how a local `git merge` stays skipped. The price is
one API round-trip per merge commit, including the local merges that resolve to
nothing — the only way to tell the two apart is to ask.

**A walk-wide SHA set counts each commit once, every resolved pull's canonical
commit included.** Because `git log` runs without `--first-parent`, a
merge-merged PR's own commits are walked beside its merge point; they resolve as
*covered* by that PR (or, if the association lags, fold in on the fallback
path), and a walk-wide SHA set counts each exactly once either way. That set
holds the **canonical commit of every resolved pull** as well as its inner
commits — a pull squash-merged *into* a topic branch leaves its own (never
gitmoji-formed) squash subject inside the listing of the pull that later landed
that branch, and re-reading it as a message wedged the release permanently.

**The author excludes a message, never a merge point.** (mutation row
`walk-skips-an-excluded-authors-merge-point`) GitHub writes a squash commit
under the name of whoever *opened* the pull, and a merge commit under whoever
*pressed the button*: glyph#351, dependabot's gomod bump with
`hub-fleet-repin[bot]`'s re-pin pushed onto its branch, landed as 86eab14 —
author `dependabot[bot]`, committer `GitHub`, merged by a human (measured
2026-11-15: `pulls/351`, `pulls/351/commits`, `commits/86eab14`; the second
committer there is another automation, and a *human's* commit on a bot's pull
is not measured live — the tests stand one in). So the author of a merge point
says nothing of who wrote the commits inside, and an `exclude_authors` author's
commit on the released branch is asked about like any other. Until t-saky the
author gated the lookup itself, to keep the fleet's daily sync push off the API,
and that hid two shapes. A human's fix pushed onto dependabot's branch landed
under the bot's name, and `bump` answered `0 commit(s) participate` at exit 1
with no warning
(`TestSinceTagExcludedAuthorsSquashExpandsAPullSomeoneElseCommittedTo`). And a
merge commit an automation pressed was skipped while the pull's commits stood
aside for it: a NOT-counted warning from `bump` and `notes`, and `release` at
exit 4, on every run (`TestSinceTagExcludedAuthorsMergeCommitResolvesItsPull`).
Rejected: refusing the squash shape at 4 as the merge-commit shape was refused,
which turns every bot pull a human touches into a red release. The price is the
lookup every commit pays, and the listing for a bot's commit that resolves: one
request for a direct push, two for a bot's own squash; the whole-history cap
and the PR side's window count an excluded author's commit with the rest.

**An excluded author's commit resolves exactly when its pull lists someone
else's.** (mutation rows `walk-expands-an-excluded-authors-own-pull`,
`walk-stands-an-excluded-authors-commit-aside`) An excluded author's commit
resolves to the pull it merged exactly when that pull's listing holds a commit
by someone else; the pull then expands as any pull does, its excluded commits
still excluded one by one — no message of theirs is judged and none moves a
version. A listing of excluded authors alone, or no pull at all, leaves the
commit what it was: one commit under its own sha, out of the fold, the notes'
to show, standing aside for nothing. The routine bot pull is therefore never an
expansion (`TestSinceTagExcludedAuthorsOwnPullIsNotExpanded`). glyph#351 itself
is not one: `hub-fleet-repin[bot]` is no `exclude_authors` entry, so #351
expands — its `=` re-pin joins the walk and the notes cite dependabot's own
commit subject under #351 where they cited the squash's title, the verdict
unmoved (glyph main at c06e426, the same day).

**An excluded author's unexpanded pull is not unread: it landed what it
lists.** (mutation rows `walk-leaves-an-excluded-authors-own-listing-unlanded`,
`walk-read-back-lands-nothing-for-an-unexpanded-pull`) Unexpanded is not
unread: the pull still landed what it lists, and the walk records that at its
merge point as the read-back does for a pull behind the base, so a pull stacked
on a bot's own pull does not show the bot's commit a second time
(`TestSinceTagStackedOverAnExcludedAuthorsOwnPullShowsItsCommitOnce`).

**An excluded author's capped listing expands and is truncated, not lost.**
(mutation row `walk-declines-an-excluded-authors-capped-listing`) One listing
cannot say that nobody else committed to it — one at GitHub's cap of 250, where
a human's commit may sit past the cap — so it expands, and is the truncated
listing any capped pull is: `release` refuses at 4 under the truncation's own
clause, where unexpanded a bot-pressed merge commit over it was a lost pull no
re-run cleared and the squash a silent none
(`TestSinceTagExcludedAuthorsCappedListingIsTruncatedNotLost`).

**An excluded author's commit is unknown like any other under the API's lag.**
(mutation rows `walk-excluded-authors-lagging-commit-goes-unsaid`,
`walk-excluded-authors-unknown-commit-is-not-counted-unknown`) Under the API's
lag a bot's commit joins the walk with a warning that a pull it may have merged
went unresolved, and a bot's merge commit is the unresolved merge point any
merge commit is (`TestSinceTagExcludedAuthorsCommitUnknownToGitHubIsSaid`).
Asked about like any other, it is also unknown like any other: a range holding
excluded authors' commits alone, every one answered 422, is the all-unknown walk
(below, "fails loud") — `release` refuses at 4 where it answered "no release" at
1 while such a commit was never asked about, since the squash may carry someone
else's fix and the walk read none of it; beside one commit GitHub knows it is a
single lagging commit and the release goes ahead under the warning
(`TestReleaseExcludedAuthorsCommitsAllUnknownIsRefused`).

**One reader, `walk.resolve`, answers for the walk's expansion and the
read-back.** One reader, `walk.resolve`, answers for the walk's expansion and
for the read-back below, so a commit one of them takes for a merge point the
other does too.

**A pull's listing is governed by the walk's range, not by the pull.** The
listing is the pull's *entire* history and knows nothing of the range, so
expanding it whole folds in whatever the pull touched, whenever it touched it:
with a version tag cut *inside* a landed pull's footprint, commits that shipped
under that tag came back for a second release — exit 0, empty stderr, a minor
manufactured out of released work (t-8xsb). Before anything is parsed, each
listed commit is therefore mapped to **where it landed on the released branch**,
and the range decides.

**The landing mapping is git's: two questions rather than three shapes.** The
mapping is git's, not a guess, and it is two questions rather than three shapes.
First, did this commit land under its **own SHA**? The merge button leaves the
pull's commits on the branch verbatim, so a listed SHA the repository holds and
that is an ancestor of `HEAD` landed as itself. Then, of **whatever is left**:
does it align against the run a rebase would have written? A rebase rewrites
what it replays but preserves the messages and the order, and GitHub names the
last of the run as `merge_commit_sha`, so the first-parent commits ending there
align positionally with the unplaced entries — an alignment **verified message
by message and abandoned whole** unless every one matches. A squash left no
footprint at all, reaches that alignment with the whole listing and fails it,
and the pull alone governs it exactly as before, unless another pull landed it
(below, "A stacked pull lists what its base landed").

**A landed commit is dropped outside the range, folded on-branch inside it.** A
commit that landed outside the range is dropped with a `::notice::` naming it,
and one that landed inside is folded **under its on-branch SHA** — which also
retires a defect of its own, since a rebase-merged pull used to put its
pre-rebase SHAs, which exist on no branch, into the notes.

**The notes may cite the pull beside a landed sha, a squash's pull alone.** The
fold then establishes what the notes may cite: the pull **beside** the landed
sha wherever one resolved, and for a footprint-less commit — the squash arm,
whose listed shas exist on no branch and were published anyway (t-xxhj: a live
release body cited two shas `git branch -r --contains` answers nothing for) —
the pull **alone**, the one address that outlives the squash. Beside, never
instead: within one pull the pull number is the same for every entry, so the
sha is the only thing that could tell their citations apart, and a template
placing it *instead* of the pull would address a squash's entries by shas no
branch holds.

**What reaches a release body is `note.line`'s decision, not glyph's.** What
actually reaches a body is `note.line`'s decision, not glyph's — the fold binds
`$pr` and `$hash`, and both shipped presets place `$pr` alone inside an
optional span, so a line reads `- subject (#123)` and drops the parens with the
pull (§3). v1's hardcoded `(#123, abc1234)` is not `$[ ($pr, $hash)]` today: a
span renders only when every placeholder inside it resolves (§3), so that one
span reads `(#123, abc1234)` for a pull's commit whose sha a branch holds and
drops the whole citation from a squash entry, whose `$hash` is blank, and from a
direct push, which has no `$pr` (measured 2026-11-24 by swapping it into the
fixtures of `TestPreviewNotesCiteThePullUnderReview` and
`TestNotesSinceTagCiteASquashedCommitByItsPullAlone`). The two-span
`$[ ($pr)]$[ $hash]` is the form that cites a squash entry by its pull alone and
a direct push by its sha.

**Where git signals a failure, the walk fails at 4, never reading "never
landed".** Both git questions can also fail to answer, and a failure never reads
as "never landed" where git signals it. A listed sha whose object this clone
holds and **cannot read** — empty, truncated, not zlib, under a file or fan-out
directory git cannot open — answers `missing` to `cat-file --batch-check` and
`128` to `merge-base` exactly as a sha the store does not hold (a body that does
not parse answers `commit` to the batch and dies at `merge-base`'s probe one
step later). Read as absent, it had no landing site, the in-range merge point
governed it, and a released commit was counted again at exit `0` (measured on
the tree before fix round 2 of this change, 2026-11-08; t-9bqf). What git gives
that tells the two apart is on stderr: the `error:` severity line it writes for
the first and not the second, so that line is the signal — read as severity
under `LC_ALL=C`, never as text, since `warning:` and trace output are stderr
too, and found anywhere in stderr, since trace lines come first — and the walk
fails at `4` carrying it, with nothing extra asked of a store that reads
(`TestHaveFailsOnAHeldObjectGitCannotRead`,
`TestSinceTagFailsOnAReleasedCommitGitCannotRead`,
`TestHeldObjectSignalIsFoundBehindStderrNoise`,
`TestHeldObjectSignalIsReadUnderThePinnedLocale`, mutation rows
`gitsource-have-reads-a-held-object-it-cannot-read-as-absent`,
`gitsource-held-object-signal-is-any-stderr`,
`gitsource-held-object-signal-is-the-first-line-only`,
`gitsource-stderr-readers-run-in-the-users-locale`; the mechanism and what it
was measured against are at `gitsource.errorLine`).

**An exit `1` from `merge-base` carrying an `error:` line is git failing.** The
same line is read off `merge-base`'s honest no: for a commit gone from the
middle of the history, git ≤ 2.40 exits `1` beside `error: Could not read …`
where 2.54 and later exit `128`, so an exit `1` that carries an `error:` line is
git failing, quoted, not a NO (`TestIsAncestorFailsWhereGitCouldNotAnswer`,
mutation row
`gitsource-is-ancestor-reads-an-exit-1-with-an-error-line-as-the-no`).

**`gitsource.namesCommit` takes the peel's `128` apart with `cat-file -e`.** The
`128` of `cat-file -t rev^{}` is taken apart the same way in
`gitsource.namesCommit`, paired there with `cat-file -e`: its exit `0` against
the peel's `128` is an object the store holds and git could not read without
saying so, and it runs only on that failure path, so a healthy repository pays
nothing (`TestNamesCommitSeesAnUnopenableObjectGitIsSilentAbout`, mutation row
`gitsource-names-commit-reads-a-held-object-git-is-silent-about-as-no-commit`).

**Where git writes nothing, glyph cannot see.** These are stated limits, not
guarantees. git 2.39 and earlier write no `error:` line for a loose object the
user cannot open — a mode 000 file or fan-out directory, the shape a fetch run
as another user under umask 077 leaves — because object-file.c gained
its `error_errno` on an open failure in 2.40.0 (measured on 2.39.5
against 2.40.1, 2.54.0 and 2.56.0; Debian 12 ships 2.39.5). Under such a git
`cat-file -e` still catches the file for `namesCommit`'s callers, the fan-out
directory reads as nothing in the store, and `have` — which has no second
signal, since `%(objectsize:disk)` is a stat too and would cost a process per
walk step that has a missing sha, which is every squash — reads both as
absent. An object in a pack whose `.idx` or `.pack` cannot be opened reads as
absent to every probe on every version measured: `cat-file -t` dies `128`
silently, the batch answers `missing`, `cat-file -e` exits `1`. The claim that
holds is the narrow one: a held object never reads as absent where git signals
it could not read it.

**Under a store git reports as not all there, glyph cannot vouch for an
absence.** A store git reports as not all there fails the same way: an
alternates entry — `objects/info/alternates` or
`GIT_ALTERNATE_OBJECT_DIRECTORIES` — naming a directory that is gone makes git
write `error: object directory … does not exist` on every object read, at exit
`0` with the answer intact (and git 2.56 writes it on an unknown name as well,
so there a dangling `origin/HEAD` over such a store reads as this failure rather
than as the set-head advice §7 names). glyph cannot vouch for an absence there,
so `have` fails where a listed sha came back `missing`, `isAncestor` on its no
and `namesCommit` on any `error:` line, each quoting git's line so the reader
knows what to fix — and each answers where nothing was absent
(`TestHaveUnderGoneAlternatesAnswersWhereNothingIsMissing`, mutation row
`gitsource-have-fails-a-full-listing-under-gone-alternates`). In the installed
pre-push hook that `4` is the pass-through the hooks give every non-gate
failure by contract (only `3` blocks; README's hook section), so CI's lint
stays the gate.

**A shallow checkout, probed once per walk, falls back to whole listings.**
A **shallow** checkout cannot answer the question at all (a commit git does not
have is indistinguishable from one that never landed), so the walk says so once
and falls back to expanding whole listings — and, since it knows the answer it
gave was a guess, records the checkout as one it could not read (below). That
probe is taken once per walk, before any expansion, rather than lazily on the
first pull that expands: a walk where nothing resolves is still a walk over a
truncated history, and it was the one that never asked. Under `[[packages]]`
the truncation reaches one more question — which files a commit's own diff
touches — and §4.1 answers it for the boundary commit, the one whose parents
the clone does not hold.

**The rebase alignment is asked of unplaced entries, merge commits kept out.**
The order of those two questions matters, and so does the fact that the second
is asked of **what the first did not place** rather than only when it placed
nothing. Reading a listing as all-verbatim *or* all-rewritten was wrong in both
directions, and both were measured against the live API rather than argued
(`glyph-livefire`, t-7h15). A listing can be **mixed**: GitHub computes it against a
*stored* base SHA instead of re-deriving one, so a stacked pull keeps listing
its base pull's commits after those land verbatim through the merge button —
and short-circuiting there left every *rebased* entry of that pull with no
landing site, which is to say ungoverned by the range. That is t-8xsb
reappearing inside the fix for t-8xsb: `minor` out of work released a tag
earlier, exit 0, no warning, notes citing pre-rebase SHAs. And a rebase
does **not** replay everything it is handed: it drops the merge commit that
"merge `main` into the branch" leaves behind, GitHub permits rebase-merge over
one, and that entry — listed, landing nowhere — made the count wrong and
abandoned a mapping that was otherwise exact. It is kept out of the alignment on
its **parent count** (two or more `Parents`), so nothing downstream needs it
placed.

**A dropped replay can still fail to align, and then stays quiet.** What can
still fail to align is a rebase that dropped a commit it was asked to replay —
one already upstream, or one that rebased empty — which stays indistinguishable
from a squash and stays quiet (below). *Can*, not *must*: the commonest drop is
a change whose duplicate sits on `main` directly under the replayed run, and
there the window reaches one commit deeper, the messages verify, and the entry
maps to the landing that made its replay redundant — the ratified double-landing
answer, next.

**A change that landed twice keeps the landing git states.** (ratified, t-nsww)
Both doubles occur in the wild: a rebase-merged pull's *original* commit later
reaches `main` verbatim through another pull — the stored-base listing above is
how the entry outlives its own landing — and a branch carries a commit, its own
SHA or a cherry-pick, whose change is already on `main`, so the rebase drops it.
Either way one listed entry has two defensible landing sites: where git says the
change sits on the branch, and the copy this pull's own rebase wrote. The
mapping keeps git's answer — an ancestor SHA landed *as itself* whoever landed
it, and a dropped replay aligns to the commit that made it redundant — because
the first is a fact and the second a message-verified alignment, while "this
pull's copy is the real landing" is an intent git nowhere records: precisely the
guess this mechanism exists to remove. The two readings reach different verdicts
only when the landings straddle the walk's base — the pull's copy in range, the
other under an earlier tag — and there git's answer maps the entry to the
released landing, which the range drops with its notice instead of counting the
change again through the in-range copy. The pull's-copy reading re-releases it:
t-8xsb's silence, one shape over.

**A lint wedge clears at or past the offending commit, a squash's at its merge
point.** The landing mapping also restores the intuitive **wedge escape**. A
lint failure inside a resolved pull is hard (Q1, below). Now a base at or past
the **offending commit** clears it, and the error says so; only a
squash-merged pull, whose commits exist nowhere but the API, still sends the
operator to its merge point (which is its one commit on `main` anyway). The lint
failure used to be escapable only by cutting a base at or past the pull's
*merge point*, because expanding re-read the whole listing however far past the
offending commit the tag sat — so clearing the wedge threw away every good
commit in between.

**A stacked pull lists what its base landed.** (t-ypxb) The two questions answer
for a landing the listing can show, and a stacked pull's base left none it can.
GitHub goes on listing a base pull's commits in the pull stacked on it once the
base is squash- or rebase-merged and the stacked pull retargeted. On a
since-deleted harness, a pull stacked on another listed its own commit alone
until the base squash-merged, and listed the base's two commits as well once
retargeted to `main` (measured 2026-11-04). A merged pull keeps listing them
(`.github`#115 and #74, the same day). A second stacked pull listed its own
commit alone until its base rebase-merged, which replayed the base's one commit
under a new sha. Once retargeted, the stacked pull listed the base's original
commit beside its own, and kept listing that commit through its own
rebase-merge (measured 2026-11-08, rebase merges enabled on the harness for the
run and disabled after it). GitHub's docs warn of the same listing for a head branch
reused after its squash merge. The base's original commits exist on no branch,
so the walk read them as the stacked pull's own whenever a tag sat between the
two merges: a major out of a commit the last release shipped, exit 0, empty
stderr. Measured the same day
against the live API on `.github`'s real pairs, with a tag cut locally between
them and a local `glyph.toml` giving the two pulls' commits a `^` and a `~`:
2f9428a answers `v99.1.0` over #114 then #115 and over #73 then #74, where the
rule below answers `v99.0.1` and says what it dropped. A rebase-merged base had
one escape, the alignment reaching its replay directly under the stacked pull's,
and any pull landed between the two closed it
(`TestSinceTagStackedRebaseWithALandingBetween`).

**The walk's two questions are followed by a third: did another pull land this
sha?** (mutation row `walk-recounts-what-a-stacked-pulls-base-released`) The
third question is asked when the listing holds an entry a landing could still
account for: what the footprint left that a rebase could have replayed — a
squash put it on no branch — or what sits in the range under its own sha. A
stacked pull merged with a merge commit brings the base's original commit into
the range through the merge's second parent, where the first question places it,
though its content shipped with the base and the three-way merge adds nothing of
it (measured by review 2026-11-08 at 234591e: a merge-merged stack over a
squash- or rebase-merged base answered `v3.0.0` with an empty stderr;
`TestSinceTagStackedMergeCommitDoesNotRecountWhatItsBaseReleased`, mutation row
`walk-stacked-merge-commit-recounts-what-its-base-released`). A commit a rebase
replayed is the stacked pull's own — a rebase drops what its base put upstream —
and a listing whose only leftover is a merge commit asks nothing: a rebase never
replays one, and nothing else is unplaced
(`TestSinceTagLeftoverMergeCommitReadsNothingBack`, mutation row
`walk-read-back-asked-of-a-listing-placed-whole`). A sha placed under its own
sha *outside* the range is released work the range drops on its own, and asking
about it would price every merge-merged pull's listing by the history behind the
base (`TestSinceTagLandingOutsideTheRangeAsksNothing`, mutation row
`walk-read-back-asked-of-a-landing-outside-the-range`).

**The third question's answer is taken for every entry the footprint did not
place.** Once asked, the answer is taken for every entry the footprint did not
place, a merge commit the base listed included: the squash landed its content as
it landed the rest, and the alignment's exclusion of merge commits is a fact
about what a rebase replays, not about what a squash landed — carried over, it
folded a base's merge commit as the stacked pull's own, re-counting its `^` or
refusing it unclaimed, and the one escape the refusal named no longer cleared
the stack (verified 2026-11-08 at 4d20780;
`TestSinceTagReadBackDropsAMergeCommitTheBaseListed`, mutation row
`walk-read-back-leaves-a-merge-commit-the-base-listed`).

**The walk knows its expanded pulls' landings and reads back the pulls behind
its base.** The walk knows the answer for every pull it has expanded (its
`landings`, which is also what keeps a pre-rebase sha two pulls list from
folding twice in one walk, the tag-inside-the-run shape of
`TestSinceTagStackedRebaseUnderATagInsideItsBase`, mutation row
`walk-forgets-where-a-pre-rebase-sha-landed`). It reads back the pulls behind
its base: the commits between the listing's fork and the base, less the
listing's own shas (mutation rows `walk-read-back-walks-the-whole-base` and
`walk-read-back-takes-the-range-for-released-work`), each asked the two
questions every walk rests on — the merged pull whose `merge_commit_sha` it is,
and that pull's listing, placed with the footprint against that pull's merge
point (mutation row `walk-read-back-dies-on-an-unknown-commit`).

**A read-back sha landed in the first pull that lists it, as the footprint
names.** A listed sha one of the read-back pulls lists landed as the commit the
footprint names — its own sha, or the rebase's replay (a1 as a1', not as the
merge point a2') — and, where the footprint names none, as the merge point, a
squash's one commit on the branch (`TestSinceTagReadBackNamesTheRebasedCommit`,
mutation row `walk-read-back-lands-every-sha-at-the-merge-point`); the first
pull that lists it is where it landed, whichever pull lists it later
(`TestSinceTagReadBackNamesTheFirstLanding`, mutation row
`walk-read-back-names-the-last-pull-that-lists-a-sha`).

**The range drops a sha a pull behind the base landed, before anything judges
it.** The landing a read-back names is outside the range whether or not the
range also holds the sha, so the range drops it with the footprint's own notice,
before anything judges it. What is left aligns again: a rebase drops what its
base already put upstream (above), so the run ending at the merge point is the
stacked pull's own (mutation row
`walk-stacked-rebase-leaves-the-rest-unaligned`).

**Neither the order of the merges nor a refused commit changes the third
question's answer.** Neither the order of the merges (`.github`#171 landed
before the #170 it was stacked on, and over that pair 2f9428a's `v99.0.1`
becomes exit 1; `TestSinceTagStackedPullLandedFirstReleasedItsBase`) nor a
refused commit changes the answer. A tag at the base pull's merge point is a
base that holds the commit, so the stack re-listing it wedges nothing once the
stack's listing forks at a commit the checkout holds below that merge point —
the fork GitHub's listings into the default branch have — and the refusal then
names that one base, where naming the stack's own merge point too sent the
operator past the stack's own work (t-ztx2;
`TestSinceTagEscapeAtTheBasePullClearsItsStack`,
`TestSinceTagRefusedCommitIsCountedOnce`, mutation row
`walk-stacked-sighting-names-an-escape-the-read-back-clears`).

**A listing no checkout can read back from keeps its own merge point as a second
escape.** A tag at the first escape leaves the next run red on it (mutation rows
`walk-read-back-fails-on-a-fork-no-checkout-holds` and
`walk-stacked-sighting-drops-an-escape-no-read-back-clears`).

**Under `[[packages]]` the read-back's base is the union's.** Under
`[[packages]]` the base is the union's, so what the read-back finds is released
on every line, the answer §4.1 gives a first sighting there.

**The read-back identifies a landed commit by its listed sha.** The identity is
the listed sha, the one the walk-wide set already judges a stacked duplicate by,
so a new commit that repeats a released message is new work
(`TestSinceTagRepeatedMessageOfAReleasedCommitStillCounts`, mutation row
`walk-read-back-matches-a-released-message`). Three others were rejected. **The
messages behind the base** cannot hold on a squash: the subject of a pull of two
or more commits besides merge commits is its title, and the inner subjects sit
only in a body GitHub writes under one `squash_merge_commit_message`
(a pull on a since-deleted harness landed as
`:bug:~ stacked probe base pull titled apart from its inner commits (#6)`, its
commits as bullets below it, 2026-11-04), which is §1's reason to read the API at all;
matching the listing's message drops the repeated message above with it. **Message
plus author date**, which a rebase preserves, answers only the rebase arm the
sha already answers, as a second matching rule beside the alignment. **`GET commits/{listed sha}/pulls`**,
one request that names the landing pull: with an open pull carrying the sha
GitHub answers that pull *instead of* the merged one that landed it, against its
docs' "merged and open" (on that harness, with the base pull merged and the pull
stacked on it open, a sha that both pulls list answers the stacked pull alone, over
REST and GraphQL's `associatedPullRequests`, still 22 minutes after the merge),
and the first-merged pull only once nothing open carries it (`.github`'s four
pairs, the same day). A third pull stacked above would flip the verdict with no
change in the range.

**The read-back's price falls on a pull that forked behind the base.** The price
is a pull that forked behind the base: one lookup per commit between its fork
and the base, an excluded author's among them — the reader is the walk's own
("The author excludes a message, never a merge point"), so a pull stacked on a
bot's pull does not count what that pull released
(`TestSinceTagStackedOverAnExcludedAuthorsPullCountsItsCommitsOnce`) — and one
listing per pull that resolves, once per walk however many pulls share the
window (mutation row `walk-read-back-asks-about-a-window-twice`). A fork in
range or at the base asks nothing — a commit descending the base cannot be in it
— and that is nearly every pull: of 1,792 merged pulls with a tag base across
glyph, furrow, sill, canon, `.github` and dotfiles, 16 forked behind it, the
widest by 10 commits (measured 2026-11-04, GraphQL).

**The read-back behind the base is not capped: past a token's budget the rate
limit answers.** Past a token's budget the rate limit answers, as for any tagged
range (§4.1, "Only the untagged arm is capped";
`TestSinceTagReadBackBehindTheBaseIsNotCapped` reads 202 commits back, mutation
row `walk-read-back-is-capped-behind-the-base`); no fleet window is near it.

**A released pull GitHub lists at its cap is read back as far as the cap, with a
recount warning.** A released pull GitHub lists at its cap (250) is read as far
as the cap, and the walk warns that a sha past it is matched by nothing and may
count again — the walk's own cap warning speaks of a verdict that pull is not in
(`TestSinceTagReadBackOfACappedPullWarnsOfARecount`, mutation row
`walk-read-back-cap-warns-of-the-walks-risk`).

**Two read-back holes are named rather than closed: a rewritten base commit and
a reland.** A base commit rewritten after the stack forked, an amend the stacked
branch never picked up, has another sha and counts as the stacked pull's own; no
two merged pulls of 2,079 across eight fleet repositories list one message and
author date under two shas (GraphQL, the same day). And a reland that reuses a
reverted commit's own sha counts nothing, where any rebase of it counts again.

**`--pr` reads a pull's listing through the walk's read-back.** `preview --pr`,
`bump --pr` and `notes --pr` read a pull's listing through the same read-back
(`walk.Walker.OpenPull`), over the one window a pull read by number has, from
its fork to `HEAD`. What another pull landed on the released branch — under the
base tag, or merged since it — is dropped with a notice before anything judges
it, so the PR side's verdict is the pull's own work in both shapes, and
preview's pending side keeps what merged since the tag as pending. Read whole,
the PR side promised what the release walk then refused to give: on a
since-deleted harness, a pull stacked on a squash-merged one previewed `v0.1.2`
over a tag at the base's merge point, where the walk after the stacked pull's
merge answered none (t-vc8c, measured 2026-11-08). A pull stacked on a
rebase-merged one listed the base's original commit beside its own, and over a
tag at the base's replay the PR side counts the stacked pull's fix alone and
names the replay as where the base landed it (the same day;
`TestPullSideDropsWhatAnotherPullLanded`, mutation row
`pr-side-counts-what-another-pull-landed`).

**The PR side's ledger records which pull landed each sha.** The ledger records
which pull landed each sha, because a pull is never *another* pull to itself.
Read by number once merged, its own merge point sits in the window and resolves
back to it, and a pull stacked on it and merged after it lists the same shas,
recorded first under the pull that landed them by the oldest-first read-back —
whoever authored that pull's merge point, and whether or not a walk would expand
the pull (`TestPullSideReadsAnExcludedAuthorsMergePointAsItsOwn`,
`TestPullSideReadsAnExcludedAuthorsOwnPullAsItsOwn`: a bot's own pull landed by
squash or rebase, which a walk expands only when its listing is capped — a
human's merge commit over it does expand — keeps its bump under `notes --pr`).
Without that, `--pr` of any merged pull dropped its own commits as landed
through another pull — `bump` and `notes` answered none, and the frozen packages
live fire, which previews the merged #10 and #11 of `glyph-monorepo-livefire` at
380db9d, read #10 as "moves nothing" (verified 2026-11-08 at 4d20780;
`TestPullSideReadsAMergedPullAsItsOwn`, mutation row
`pr-side-reads-a-merged-pull-as-another-pull`).

**The PR side's price is two requests per merged pull in the window, as a
rule.** The price is one lookup per commit between the fork and `HEAD`, less the
listing's own — a checkout standing on the pull's branch holds them in the
window, and an open pull's commit names no merged pull — plus one listing per
pull that resolves, a page per 100 commits it lists. That is two requests per
merged pull in the window as a rule: a pull cut from the tip pays nothing
(`TestPullSideForkedAtTheTipAsksNothingMore`, mutation row
`pr-side-asks-about-the-pulls-own-commits`), a stale one its age in commits, on
every push.

**Past `walkCap` commits the PR side reads nothing back and warns once; under
it, at most 200 lookups and one listing per pull that resolves.** The PR side's
window grows with the pull's staleness and serves no release, so it is bounded
where the untagged arm is (§4.1, "Only the untagged arm is capped"). Past
`walkCap` (200) commits — the union of the listing's fork windows, a commit two
forks reach counted once (`TestPullSideCapCountsTheUnionOfItsForkWindows`,
mutation row `pr-side-cap-counts-a-commit-per-fork-window`) — nothing is read
back, and one warning says the listing is read whole and a commit another pull
landed may count as this pull's own, with the remedy a pull still open has — a
rebase onto the released branch moves the fork — and none for a merged pull,
whose window only grows (`TestPullSideStaleBeyondTheCapReadsNothingBack`,
mutation row `pr-side-reads-back-past-the-cap`). Under the bound the PR side
costs at most 200 lookups and one listing per pull that resolves, beside the
pull's own: 401 requests where every commit behind the pull is a merge point,
and one more for each further page of a listing past 100 commits, three pages at
GitHub's cap of 250 (`TestPullSidePriceAtTheBound`: 402, one listing of 101) —
of the Actions token's 1,000 an hour, beside the pending walk's own.

**The PR side pays twice for its overlap with preview's pending walk.**
preview's pending walk reads the range's merge points on its own account; the
overlap with the PR side's window is the pull's age in commits, paid twice.
Rejected: subtracting the pending walk's expansions on the PR side instead,
which has no answer for `bump --pr` and `notes --pr`, nor for a repository with
no tag, and under `[[packages]]` runs only after attribution has judged the
listing, so a commit the base released under a hand-cut escape tag would be
refused where the walk drops it.

**The walk keeps a ledger and warns on each covered pull it never expanded.**
Standing aside is only safe if something stands in, so the walk keeps a ledger:
a pull that some commit reported itself *covered* by, whose canonical commit is
inside the range and was nevertheless never expanded, gets a loud `::warning::`
naming it at the end of the walk (and, on `release`, the exit-4 refusal below:
the walk is incomplete). That is a merged PR the walk could only ever see from
the inside — GitHub had not indexed the merge commit yet (a release job runs
seconds after the merge). Without the ledger every one of its commits skips
itself and the release reports `no release: 0 commit(s) participate` with no
diagnostic at all: the original t-7zt7 silence, surviving on the new path.

**The walk warns and does not expand a covered pull it stood aside for.** Its
commits are missing from that walk, and the reason the walk will not recover
them from the API is the same one that governs the resolved arm above — a
listing carries nothing about the range — but here the walk cannot repair it.
The footprint mapping needs the pull's **canonical commit** as its anchor, and
this arm is defined by not having one: the rebase alignment has nothing to align
against. Guessing instead is wrong two ways. A rebase-merged pull lists its
*pre-rebase* SHAs, which can never equal the `main` SHAs the walk-wide set
holds, so the dedup passes them all and the same change renders twice; and a
pull whose earlier commits shipped under the previous tag has them folded
straight back in, manufacturing a minor bump out of released work. Both are the
silent-wrong-verdict class this mechanism exists to kill, so the honest move is
to name the loss and refuse to guess.

**A lost pull of the merge-button shape is not expanded either, though git can
place its commits without the canonical commit.** Its commits sit on the branch
under their own SHAs. Expanding a lost pull of that shape was declined (t-9k0b,
2026-12-02). It would reopen the rule t-7zt7 ratified: a lost pull is named and
never expanded. What it would save is one re-run: the next block names this
arm's one cause, which clears itself on the re-run the refusal asks for.

**The covered-pull warning cannot fire on a repository whose merge points
resolve.** The warning cannot fire on a repository whose merge points the walk
can **resolve** — one that cries on every release would be worse than none:
standing aside requires the pull's canonical commit to be **in range**, and a
canonical commit in range that resolves is expanded on the spot. One cause
reaches it: GitHub not associating a merge point with its pull yet, which clears
itself on the re-run the refusal asks for. The walk is then incomplete (below):
`bump` and `notes` warn, `release` refuses at exit 4. A merge commit an **automation**
pressed was a second cause, met on *every* release, while the author gated the
lookup; it resolves now like any merge point ("The author excludes a message,
never a merge point"), `release --dry-run` answering 0 where it answered 4
(`TestSinceTagExcludedAuthorsMergeCommitResolvesItsPull`), so the refusal names
no remedy but the re-run (t-b7t2). A bot's pull GitHub lists at its cap of 250
would have been a third, under a re-run that cannot clear it; it expands instead
and is refused as the truncated listing it is
(`TestSinceTagExcludedAuthorsCappedListingIsTruncatedNotLost`).

**Covered is deliberately gated on the canonical commit being in the walked
range.** A pull merged into another base branch is associated with commits that
reached `main` another way, and neither deferring to it nor expanding it would
be right.

**`glyph release` converges one rolling DRAFT release by release id and creates
no tag.** `glyph release` converges the repository's **rolling DRAFT release**
on that verdict: the one glyph-managed draft (draft + `vX.Y.Z` tag) is created
or updated **by release id** (retagged in place when the next version moves —
never a second draft; id, not tag name, because tag-name resolution can hit a
published release, cli/cli#9367), residual drafts are deleted on a none verdict,
and **no tag is created** — GitHub tags the target commit when a human
publishes.

**A publish under a workflow's `GITHUB_TOKEN` fires nothing; a person's fires
the tag's pipeline.** What that publish *starts* is GitHub's rule, not glyph's,
and it was measured rather than assumed (glyph-livefire's `tag-probe.yml`,
2026-07-22 to 2026-09-25, listening on `push: tags`, `create` and `release`): a
publish made by a person — the UI, or `gh` under a personal token — fires all
three, so a tag-driven pipeline such as glyph's own GoReleaser runs (v0.2.0,
v0.3.0, v0.4.0, v0.4.1, v0.5.0 and v1.0.0 there: three runs each). A publish
made with a workflow's `GITHUB_TOKEN` creates the same tag and fires **nothing**
(v0.2.1 and v2.0.0 there, published by `token-publish.yml`: zero runs). A caller
that automates the publish from inside Actions therefore also has to start
whatever the tag was meant to start, or publish under a token that is not
`GITHUB_TOKEN`.

**An incomplete walk fails loud (4) before the releases listing is fetched.**
Convergence is on the verdict, and a verdict is a claim about the range only
when the walk **read** the range. A walk comes back short over any one of these:

- every commit unknown to the queried repository;
- a merged pull whose merge point nothing resolved;
- a merge commit or a message no pattern claims that GitHub had not indexed;
- a pull whose commit listing GitHub **truncated** at its 250 cap (under
  `[[packages]]` a listing at the cap is one only where it can leave an
  unreleased commit unread — §4.1, "A capped listing at a released merge point
  truncates only over an unrepresented, unreleased commit");
- a **shallow** checkout in which git cannot place a listed commit at all;
- under `[[packages]]`, a commit's file listing GitHub capped or would not give
  (§4.1).

A walk that came back short hands down the same empty fold as a range that
genuinely holds nothing, and glyph acted on both alike: it deleted the rolling
draft on the very reading it had just told the operator to re-run (t-441z).
Where one commit *did* classify, it retagged an existing v1.0.0 draft down to
v0.1.1 out of a fold missing the `:boom:` pull — exit 0, green, and a human
publishing that draft spends its tag (for good where immutable releases are on,
even once the release is deleted). So an incomplete walk **fails loud (4)**
before the releases listing is even fetched: no delete, no retag, no draft, no
verdict — the same refusal to judge an unread range that the wedge, the covered
pull and the published floor have always made (ratified t-pysg, replacing #66's
warn-and-refuse-to-destroy, which still built and raised drafts, banner and all,
out of folds it had just called short).

The exit that #66 rejected was rejected for a repository whose merge button an
automation presses, which then warned on every release structurally; merge
points resolve now, whoever pressed the button (t-7zt7, t-saky), so nothing
remains of that shape, and a walk blind to part of its range is exactly what the
exit is for. Where a re-run cannot read it either, the escape is the wedge
escape: cut a tag at or past what the walk cannot read, or fix the checkout
(`fetch-depth: 0`) when the shortfall names it. Ordinary API lag clears on the
re-run the error asks for.

**An unindexed single-parent commit whose message a pattern claims leaves the
walk complete.** A single-parent commit GitHub had not indexed whose own message
a pattern claims is not on the shortfall list above: the lag arm reads it from
that message, a weaker copy of the pull it may have squashed, and the walk stays
complete, so `release --dry-run` exits 0 with the version that message gives
(`TestSinceTagUnknownShaFallsBack` pins the read). The version can come out
lower for one run, where the pull's own commits carry more than its title, and
the next push corrects it (ruled t-4ysr).

**A release body over GitHub's release cap fails loud (4) before anything is
written.** The same family as the incomplete walk's refusal, reached from the
output side: a composed body over GitHub's release cap — **125000 characters,
not bytes**, measured live against the API with the over-by-one and the
multibyte case both probed (`internal/cli/bodylimit.go` keeps the method beside
the number) — **fails loud (4) before anything is written**, dry run included.
The walk read the whole range, so a truncated body would publish a wrong
document as the release; and without the guard the run computes its verdict,
spends the write's retry schedule on a POST GitHub always 422s, and exits 4
anyway — one draft later. The escape is the wedge escape again: cut an
intermediate tag so the next walk, and its body, is smaller.

**The preview's sticky comment takes the OPPOSITE degradation and truncates at
its cap.** The preview's sticky comment takes the OPPOSITE degradation —
truncate at its 65536-char comment cap, marked in the comment and warned on
stderr — because that surface is advisory and refreshed on every push, and a
refusal there would take the whole verdict comment down with it.

**The preview's truncation mark names no command to read the rest.** (t-pcfj,
ruled 2026-10-06) The mark says only that the preview was cut because the full
document exceeds GitHub's comment cap; it **names no command to read the rest**.
It used to name `glyph preview --pr <N> --notes`, and that command's stdout is
the very body the workflow posts, cut at the same place under the same notice —
a reviewer measured 65489 characters ending in it, no footer, over a 200-commit
pull of 200-character subjects; `TestPreviewCutInsideTheNotesStillClosesTheFold`
now pins the cut stdout's notice, mutation row
`preview-truncation-notice-names-a-command-that-prints-the-same-cut`. The
alternative, an output that does not truncate, would be a new surface for a cap
no fleet comment had reached (zero, t-rrw0's triage).

**The comment cut closes every `<details>` block it leaves open before the
notice goes on.** The mark is only a mark where it is read, so the cut **closes
every `<details>` block it leaves open** before the notice goes on. The notes
preview is the body's last section and sits in one, so a comment whose tables
fit the cap and whose notes do not is cut inside it; cut at a line boundary and
no more, the comment went out with one `<details>` and no `</details>` (t-rrw0
(5); measured 2026-10-05 on the unfixed cut, over a body `preview.Render` wrote
and over a 200-commit pull through `preview --notes`:
`TestCommentTruncationClosesTheFoldItCutsInside`,
`TestPreviewCutInsideTheNotesStillClosesTheFold`). GitHub renders such a body
with the rule and the notice *inside* the block, folded away under "Release
notes preview" with the notes, and the closed one with both after it — asked of
GitHub's own renderer the same day (`POST /markdown`, `gfm` mode, one body of
each shape: `…</ul><hr><p>… truncated…</p></details>` against
`…</ul></details><hr><p>… truncated…</p>`), and of the real surface: both bodies
posted as comments on a closed glyph-livefire pull and read back as `body_html`, the
notice inside the open block on the unfixed cut and after `</details>` on the
fixed one (glyph-livefire#118, posted and deleted). Mutation row
`preview-truncation-leaves-the-notes-fold-open`.

**The comment cut and the closers it adds are settled together against the
cap.** The closers are characters of the comment too, so the cut and what it
must close are settled together against the cap: appended to a head that already
spent the budget, a closer posts a comment GitHub answers 422, and the verdict
is missing on exactly the oversized pulls. The test sweeps the cut's line end
across every distance from the budget, a closer's dozen among them (mutation row
`preview-truncation-closers-overflow-the-cap`).

**The comment cut keeps whole lines; a line ending exactly at the budget is
kept.** The cut keeps whole lines, and a line that ends exactly at the budget is
one — it is kept (`TestCutAtLineKeepsEveryLineThatFits`, row
`comment-cut-drops-a-line-that-fit`).

**A truncated comment loses its footer; the notes block is not moved behind
it.** The footer is past the cut either way: a truncated comment carries none.
Moving the notes block behind the footer would keep it, at the price of a new
layout for every comment that carries notes, and the cut would still fall inside
the block with the notice folded away — so the block is closed, and the layout
stays.

**A next version must be strictly above the highest published release on the
line.** A next version not strictly above the highest published release on the
line — the maximum version, not the one published last — fails loud (the draft
would collide with or regress below a published release; where immutable
releases are on, a deleted published release's tag is burned forever).

**A release run from a ref that is not the default branch fails loud (4) before
the walk.** The refusals above are about evidence — a range glyph could not
read. One is about **authority**, and it is the only release-time refusal a dry
run does not reproduce. A release run started from a ref that is not the
repository's **default branch** **fails loud (4) before the walk**, because
everything downstream of that ref is silently wrong and nothing catches it: the
range is `<tag>..HEAD` over the branch, so its unmerged commits enter the notes;
each resolves to no merged pull and takes the direct-push arm, classified from
its own subject; only an API lag the walk could not read is recorded as dropped,
so the walk still calls itself complete and the refusal above never fires. Green
run, a draft describing work the default branch never held, and Publish cutting
the tag there. A caller cannot close this itself — GitHub offers no way to
restrict which ref a `workflow_dispatch` runs from — and it is not hypothetical
plumbing: repositories hand-copy the release step instead of calling glyph's
reusable — six on 2026-10-26: `canon`, `dotfiles`, `sill`, `swift-toml-edit`,
`zmk-vfx-beacon` and a private firmware repository — so the binary is the only
layer that reaches them. The escapes are `--dry-run` and re-running from the
default branch, and both are named in the refusal.

**The caller's own input is judged before the release ref guard.** The caller's
own input is judged before the guard: a malformed `--since-tag`, a
`--footer-file` naming nothing glyph reads (§5: missing, a directory, a path
through a file; a footer the filesystem refused to read is 4) and a malformed
`--current` are usage (2) on every run, as on `bump` and `notes`. Checked inside
the walk's entrance, below the guard, `--since-tag` answered the guard's 4 off
the default branch, the code that says a re-run can help, for a flag no re-run
fixes (measured 2026-10-26 on 82aebc5: `--since-tag=`, `=-x` and `=a..b` from
`refs/heads/topic`; `TestReleaseRefusesAMalformedSinceTagBeforeTheRefGuard`,
mutation row `release-since-tag-checked-below-the-ref-guard`), and `--current`,
parsed after the walk, answered the walk's 4 and the guard's (t-s9ap, measured
at 2f9428a and 86eab14: `release --current=garbage` over a dead API, and from
`refs/heads/topic`; `TestCurrentIsJudgedBeforeTheWalk`, mutation row
`current-parsed-after-the-walk`). Whether the tag exists is the walk's question
and sits below the guard (§4, "A typed `--since-tag` naming no commit the
checkout holds is usage (2)").

**The verdict commands judge their flags before the config is loaded.** The same
rule holds on `bump`, `notes` and `preview` against the config: the source's
shape and `--current` are judged before `glyph.toml` is loaded, where a mode-000
config answered 4 ahead of every flag check (t-h9m7;
`TestVerdictCommandsJudgeTheirFlagsBeforeTheConfig`, mutation row
`source-shape-judged-after-the-config`).

**The ref guard's exemption from the dry-run rule is the argued exception.**
That the ref is exempt from the dry-run rule stated for the body cap and
`--target` (a dry run previews the real run) is the argued exception, not an
oversight: those are properties of the **work** a run would publish, so hiding
them would preview a lie, while the ref is a property of the **write**.
Exempting it can never make a preview more permissive than the run it previews,
since the real run from the same ref refuses unconditionally — and judging it
would red the sanctioned preview path every consumer exposes as a dispatch
input, plus `scripts/fleet-preflight.sh`, whose probes all pass `--dry-run`.

**The boundary is read from the event payload, then from the repository
object.** The boundary is read from the event payload at `$GITHUB_EVENT_PATH`,
then from the repository object; **two** sources because one would mean a
payload reshuffle refuses every pinned repository at once, with eleven pin
reverts as the only recovery. `gitsource.DefaultBranch` is not among them: it
reads `refs/remotes/<remote>/HEAD`, which `actions/checkout` never writes, so in
CI it is permanently unresolved.

**The ref guard arms when either witness is present and proceeds unjudged with
neither.** The guard arms when **either** `$GITHUB_REF` or `$GITHUB_EVENT_PATH`
is present — one witness missing is a refusal, not a shrug, so a step that
blanks one cannot disarm the boundary green — and with both absent (a laptop)
the run proceeds and says on stderr that its ref went unjudged. That last case
is a deliberate hole: no documented caller writes a release from outside
Actions, and closing it would refuse a class that does not exist.

**`release.yml`'s own step stays as the cheaper half.** It refuses before the
checkout and the Xcode setup, which the binary cannot do because it has not been
installed yet, and the two must never drift on polarity.

**`fleet-preflight` is structurally blind to the ref refusal.** Its probes carry
no ref and pass `--dry-run`, so glyph-livefire's live-fire range is the ref
refusal's only oracle.

**A delete whose answer is LOST counts as done when its retry finds the release
already gone.** DELETE is idempotent and the id is what glyph asked to remove,
so failing there aborted the upsert over work that had succeeded (t-yq7m).

**The rolling draft is WRITTEN FIRST and the stale drafts are converged after
it.** t-yq7m fixed one shape of a failed delete aborting the upsert over work
that had succeeded; **the order is the general fix**, so as of v1.0.0 the
rolling draft is WRITTEN FIRST and the stale drafts are converged after it.
Measured before the reorder, against an API answering every `DELETE` with 503:
the run burned the whole 1s→4s→16s schedule, exited 4, and sent the
`PATCH` **zero** times — a delete spent the run's only chance to land the notes.
The mirror image was lost too: with the delete first, a failed write left the
strays already gone, so the run destroyed state and landed nothing.

**A stray draft that will not go is a warning on a green run.** A stray that
will not go is now a **warning on a green run**, because the exit code of
`release` answers whether the *verdict* landed and after the write it did; what
remains is bookkeeping over a draft, where no tag exists, nothing is published,
and no new draft is created while one exists — so the stray set is self-limiting
and the same failure simply repeats next run. Failing there instead would red
the release job at its `status -ne 0` gate before it reads the verdict, i.e. a
stray GitHub will not delete would stop the repository shipping artefacts while
its notes were correct (t-rncn).

**On a none verdict a failed delete still fails loud, and no path absorbs an
interrupt.** The leniency toward a stray is subordinate to a write that
succeeded: on a **none** verdict the delete is the entire action, so it still
fails loud, and an interrupt is never absorbed on either path.

**A none-verdict delete whose retry finds 404 says its claim is unconfirmed.**
The price of counting a retry's 404 as done is named rather than hidden — a 404
is also how GitHub answers for a repository the credential can no longer see,
and on a none verdict there is no following write to catch that, so such a run
reports the draft as *found already gone* instead of *deleted* and says the
claim is unconfirmed.

**A 404 on a delete's FIRST attempt is untouched, and the listing hands each
release down once.** A 404 before any `DELETE` was sent, or to the first one, is
untouched: that one is the id vanishing under the run. glyph's own first
`DELETE` is never that cause, because the listing hands each release down once,
by id (`github.Releases`). It pages by position, so a release created between
two page reads repeats an entry already read (reasoned in #280, not measured on
GitHub), and planned twice, a none verdict deleted the draft and then failed the
run at 4 on the repeat's 404, while the dry run counted two residuals (measured
2026-10-26 on 82aebc5 and v5.0.0 alike, over a stand-in API, one page and two;
`TestReleasesListsARepeatedReleaseOnce`,
`TestReleaseNoneDeletesARepeatedDraftOnce`, mutation row
`release-listing-hands-down-a-repeated-release-twice`).

**Before each create re-send the client probes the release listing for the
earlier copy.** The create has the same lost-answer problem with the opposite
polarity, and gets the mirrored fix: before each re-send the client probes the
release listing for what the earlier copy would have made — same intended tag,
same draft state — and adopts it as the create's answer; the probe is one read
of that listing, best-effort, and a probe that finds nothing or cannot look
falls back to the replay, with the upsert's convergence still deleting any
duplicate on the next run. A draft has no tag for GitHub to collide on, so a
`POST` whose answer was lost used to be replayed blind and every replay minted
another identical draft (measured: two from one lost answer, four from a spent
schedule — t-ph6p).

**Every write to a draft reads the draft first, and a release published
meanwhile is left as it is.** (t-f92j) A run picks its drafts off one listing
and writes them later, by id, and a human can press Publish in between. Measured
2026-12-22 on glyph-livefire, a real publish against a real `release` at
bc06043, 12 tries of each write with the publish started up to 1.5 s into the
run: 4 updates that kept the tag and 4 that moved it turned the published
release back into a draft and exited 0, and 11 of 12 deletes on a none verdict
deleted it, reporting a residual draft discarded. So `UpdateRelease` and
`DeleteRelease` read `releases/{id}` ahead of every copy they send, a re-send
after a 5xx included, and send nothing over a published release. The read shows
a publish as soon as the publish has answered (5 of 5, same day).
`TestReleaseLeavesADraftPublishedAfterTheListing`; mutation rows
`release-update-writes-over-a-published-release`,
`release-delete-takes-a-published-release`,
`release-re-send-skips-the-read-of-the-draft`.

**The read leaves a gap, and GitHub offers no way to close it.** `If-Match` and
`If-Unmodified-Since` on the `PATCH`, and `If-Match` on the `DELETE`, are
answered 400, "Conditional request headers are not allowed in unsafe requests
unless supported by the endpoint" (measured 2026-12-22). GitHub works on a
publish for about 1.1 s, and on a run with one line the listing is one request
away from the write, as near as the read is. There the read alone saves few
releases: with it, and every `PATCH` still carrying `draft: true`, 4 of 12
updates undid the publish and 8 of 12 deletes took the release (same day). What
the read covers is a run with several lines, the stale drafts and the re-sends.
The next three decisions are for a publish inside the gap.

**An update that keeps the tag leaves `draft` out; one that moves the tag sends
`draft: true`.** Both halves were measured on 2026-12-22. Left out, `draft`
stays what it was: a draft stays a draft, and a published release stays
published under its tag. 0 of 36 such updates undid a publish, against 4 of 12
with the field sent; the release can end with the run's notes instead of the
ones published. An update that moves the tag cannot leave the field out, because
over a published release GitHub then cuts the new tag, a version nobody pressed
Publish for. Sent, it makes the release a draft again (5 of 12) while the
published tag stands, and the `published_at` it keeps is how the run knows. The
comparison is with the `published_at` of the first read, so a draft that was
published once before the run is still written.
`TestReleaseAnswersForAPublishItsWriteMet`, `TestAWriteReportsWhatAPublishLeft`;
mutation rows `release-update-that-keeps-the-tag-sends-draft`,
`release-update-that-moves-the-tag-leaves-draft-out`,
`release-draft-published-once-before-reads-as-an-undone-publish`.

**A publish an update meets fails loud (4).** The line has no draft for what the
run read, and a green run would let the caller's next step attach files to a
published release as if it were the draft. It is the published floor's answer to
a publish the listing already showed. The error names the tag, says what became
of the release, and asks for another run from a checkout that has the tag. The
update reads the release once more after its `PATCH`, because two states of the
release can show only there: published with the run's notes, and one that GitHub
left published under the name `untagged-<hash>`, which no lookup by tag finds. A
`PATCH` of `tag_name` alone repairs the second (measured 2026-12-22), and the
error gives that command. When a tag move and a publish meet, GitHub can cut
both tags; the error then names the one nobody published. Mutation rows
`release-update-is-not-read-back`, `release-tag-nobody-published-goes-unnamed`.

**A delete that finds its draft published warns; one that took a publish with it
fails loud (4).** The first has nothing left to clear away, so the exit code
stays the verdict's. The second is invisible in GitHub's answer: a `DELETE` of a
published release is a 204, and the release's tag stands (measured 2026-12-22).
A draft has no tag, so after a delete the run asks for a tag of the draft's
name, unless the checkout already holds it, and a tag it finds was cut while the
run was under way (18 of 18 releases taken that day were reported). A tag cut by
hand in that moment reads the same, so the error says that case needs nothing.
In the order of the writes this failure is a failed residual's (§4.1, "A failed
residual is answered only once every other delete has been tried").
`TestReleaseTellsAPublishItsDeleteTookAway`; mutation rows
`release-draft-spared-by-a-delete-fails-the-run`,
`release-delete-that-took-a-publish-goes-unsaid`.

**glyph does not publish a release again to repair one.** Every repair above is
a command in the error, for a human to run: glyph publishes nothing by itself,
and only the publisher knows whether the notes are the ones they meant. Also
rejected: turning a residual draft into a harmless one with a `PATCH` before the
`DELETE`, which costs a write on every none verdict and leaves a renamed draft
when the `DELETE` fails; and reading the whole listing again before each write,
which costs a request per 100 releases for what one read by id says.

**What the reads cost, and what they still miss.** An update is 3 requests
instead of 1. A delete is 2, and 3 when the checkout has no tag of the draft's
name. A create and a dry run are unchanged. A publish that GitHub finishes after
the read behind the `PATCH` is not seen, and the run exits 0: 1 of 12 updates
that kept the tag and 2 of 12 that moved it (2026-12-22, publishes started 1.2 s
to 1.9 s into the run). The release stood published each time, and after the two
moves GitHub held both tags.

**The release listing is read whole on every run, pricing a release in
releases.** (t-n5tw R4) That listing is read whole on every run, dry run
included, and it prices a release in releases rather than commits. The managed
drafts and the published floor are each a question about every release on the
line. GitHub's listing takes only `per_page` and `page`: it documents no order a
partial read could stop on, and nothing filters drafts or a tag prefix;
`releases/latest` names one release per repository, the newest non-draft,
non-prerelease by `created_at` (REST docs, read 2026-09-29). So the listing
costs one request per 100 releases before anything is planned, and a whole
listing again per create probe. Measured 2026-09-29 on a stand-in API: 7,272
releases took 73 pages before planning, and a create answered 503 throughout
took 219 more over its three probes (292 pages and four `POST`s, exit 4).
google-cloud-go's listing ran to 7,496 releases on 2026-10-04 — 75 pages (REST
`releases?per_page=1`, its `Link` rel=last) — while GraphQL's
`releases.totalCount` reported 1,000 for it the same day, so that count is no
substitute. Recorded, not optimised: the largest listing in the fleet is glyph's
own 37, one page (GraphQL's count over the 38 non-archived repositories carrying
a `glyph.toml`, 2026-10-04, which glyph's REST listing matches at that size).

**`--dry-run` computes everything, action included, and writes nothing.**

**The hand region above the hand marker survives every upsert.** (t-qgps;
mutation row `draft-hand-region-discarded.patch`) Every draft body glyph writes
opens with the hand marker (an HTML comment, so a published release renders no
trace of it): everything ABOVE it survives every upsert byte-for-byte (CRLF from
a web edit included), everything below is glyph's and is rewritten every time.
The rolling draft is the only place release prose can be written ("the exit
codes changed, fix your gates"). The contract is printed where the human is
typing, instead of being an unwritten rule learned by losing work. Rejected: a
`RELEASE-NOTE:` commit footer (v2 removed footer parsing, and prose does not
belong in commit messages addressed to the version fold); diffing the body
against a re-render to detect edits (the base moves between pushes, so staleness
and hand edits are indistinguishable). The upsert used to rewrite the whole body
on every push — the one channel for hand-written notes was also the one place
work was silently destroyed.

**A draft body with no hand marker contributes no hand region.** glyph cannot
tell such a body's hand-written lines from its own stale output, and guessing
would resurrect old machine text as if a human had written it.

**The hand marker counts only on a line of its own.** (t-cjck; mutation row
`draft-hand-marker-matched-inside-a-line.patch`) The marker counts only on a
line of its own, with nothing but white space around it — a CR before the
newline, or the spaces and tabs a hand edit left, keep it the boundary; a line
holding anything else, `- ` and the marker included, is no boundary. The notes
render a commit subject that quotes the marker inside a bullet, and a substring
match read that machine line as the boundary once a human deleted the real one.

**`checkReleaseBody` sizes the FINAL body, hand region included.**
(`TestReleaseBodyCapCountsTheCompareLink`, mutation row
`release-body-sized-before-the-compare-link`)

**The compare link closes a non-empty notes body whose walk resolved a tag
base.** (t-v7f7) A body glyph renders from a walk that resolved a tag base
closes a non-empty notes body with
`**Full Changelog**: https://<host>/<owner>/<repo>/compare/<base>...<end>`,
GitHub's own generate-notes spelling of the line; an empty one gets none, as
`notes` prints none, so a `draft_on_none` placeholder over an empty fold carries
the marker alone (`TestCompareLinkNeedsNotes`, mutation row
`compare-link-without-notes`). Per-commit shas and `#N` citations give every
line an address, and nothing gave the range one — glyph's own v4.2.0 page ended
at its last bullet with no URL in it (t-v7f7's measurement).

**The compare link's host is the API base's, ports dropped.** `<host>` is the
API base's (`apiHost`), ports dropped — which links GHE.com data residency,
whose API host is `api.<sub>.ghe.com`, under that API host: a hole named rather
than closed, since no fleet repository sits in it.

**The compare link's base is a tag the walk resolved, in its own spelling.**
`<base>` is the tag the walk resolved, in its own spelling (never re-spelled
from the parsed version), and only when the base is a tag. Re-spelled, a bare
`1.0.0` tag becomes `v1.0.0`, a ref the repository does not have, and GitHub
answers such a ref 404 (t-v7f7 measured cli/cli's `compare/2.0.0...<sha>` 404
beside `v2.0.0`'s 200; on glyph 2026-10-05, `4.3.0...<sha>` 404 beside
`v4.3.0`'s 200; `TestCompareLinkKeepsTheBaseTagsSpelling`, mutation row
`compare-link-base-respelled-from-the-version`). A typed `--since-tag` that is
no tag — a branch, a remote-tracking name, a sha — is resolved by GitHub against
its own refs, not the checkout's (`main...<sha>` 200 and identical,
`origin/main...<sha>` 404, measured on glyph the same day), so the explicit arm
takes the value only when `refs/tags/<value>` exists (`gitsource.isTag`;
mutation row `compare-link-from-a-ref-that-is-not-a-tag`).

**A typed `--since-tag` naming no commit the checkout holds is usage (2).**
(t-tat8; `TestSinceTagNamingNoCommitIsUsage`, mutation rows
`since-tag-naming-no-commit-is-gits-failure` and
`packages-since-tag-naming-no-commit-is-gits-failure`) Before the tag question,
the value must name a commit the checkout holds at all
(`gitsource.resolveCommit`, through `walk.explicitBase` — the one read of a
typed value, shared by the single line and the packages arm): one that does not
is the caller's input, usage (2) naming the value and where to look (`git tag`;
`fetch-depth: 0` for a checkout that fetched no tags). The walk from such a
value died in `git log` at 4 — "bad revision", the code that tells a CI wrapper
a retry can help, for a flag no retry fixes (measured at 2f9428a and v6.1.0:
`bump --since-tag=v0.0.0` with no such tag).

**A typed `--since-tag` is resolved before its object is asked about.** The
typed value is resolved as git resolves it (`rev-parse --verify`) and THEN the
resolved object is asked about: the one-step `<value>^{commit}` spelling refused
`:/fix`, whose search swallows the suffix, as naming no commit, while `git log`
had always started from it (measured 2026-11-08, git 2.54;
`TestResolveCommitResolvesThenPeels`, mutation row
`since-tag-resolved-with-the-peel-attached`).

**A typed revision's exit 1 with an `error:` line is git's failure at 4.**
Whether the resolved object is a commit is `gitsource.namesCommit`'s question,
the reading "Both git questions can also fail to answer" above describes, so a
commit the checkout holds and git cannot read is git's failure at 4 with git's
line, under the limits stated there: `rev-parse --verify --quiet <sha>^{commit}`
exits 1, the NO's status, for an empty object file on git 2.54 and for a commit
whose body does not parse on 2.39.5, 2.54 and 2.56, and read as a NO each sent
the caller to `git tag` for a tag `git tag` lists (measured 2026-11-15;
`TestResolveCommitFailsOnAHeldObjectGitCannotRead`,
`TestTypedRevisionGitCannotReadIsNotUsage`, mutation row
`typed-revision-git-cannot-read-names-no-commit`). The resolution is read the
same way, as `merge-base`'s no is above: an exit 1 that carries an `error:` line
is git failing, quoted, and only an exit 1 without one is "names no commit".
`v0.1.0^0` and `v0.1.0~0` over a tagged commit that is empty or cannot be
opened, `HEAD~2` past a parent whose body does not parse and an abbreviated sha
under a fan-out directory git cannot open exit 1 with the line on git 2.54
and 2.56, and over a store whose alternates directory is gone so does `HEAD~99`
on 2.39.5, 2.54 and 2.56 and any name git does not know on 2.56 (measured
2026-11-15; the same two tests, mutation row
`revision-resolved-through-an-unreadable-object-names-no-commit`).

**The `error:` line of a typed revision's exit 1 is read as severity, and
git 2.39 and earlier can write none.** Three consequences follow from reading an
exit 1 by whether it carries the line, one of them guarded. Under git 2.39 and
earlier a typed revision whose resolution crosses a fan-out directory git cannot
open (mode 000) is 2, naming no commit, wherever that git exits 1 without a
line, the limit above: `v0.1.0^0` over the tagged commit's directory, and
`HEAD^^` over the one behind `HEAD~1`, where `HEAD~2` over the same store writes
`error: Could not read <sha>` and is 4 (measured 2026-11-23, git 2.39.5; stated,
not guarded). And the line is read as severity, never as message, so the two
`error:` lines `rev-parse --verify --quiet` writes at exit 1 over a store it
reads in full are 4 as well. One is a peel typed onto an object of another type
(`<tag-on-a-tree>^{commit}`, `^0`, `<tag-on-a-blob>^{commit}`), where git's line
names both types and the bare tag answers 2 with its type, the spelling refused
by what it names (guarded: `TestResolveCommitResolvesThenPeels` asserts all
three at 4). The other is an abbreviated object name two objects share with a
suffix after it: `<prefix>^`, `<prefix>~1` and `<prefix>^0` make git write
`error: short object ID <prefix> is ambiguous` and are 4 with that line, while
the bare `<prefix>` and `<prefix>^{commit}` exit 1 with no line and are 2,
"names no commit this checkout holds", for two commits and for two blobs alike
(measured 2026-11-23, git 2.39.5 and 2.54; stated, not guarded: no test builds
two objects that share a prefix).

**A tag on a tree or a blob is refused by what it names.** Such a tag resolves
to no commit, and `git tag` lists it, so "`git tag` lists the tags here" would
be a sentence `git tag` refutes.

**A negated `--since-tag` revision is refused with the range shape at the
entrance.** A negated revision (`^v0.1.0`), which `rev-parse --verify` accepts
and `git log` dies on, is refused with the range shape at the entrance
(`walk.CheckTag`; mutation row `since-tag-exclusion-reaches-git`).

**Each `--range` endpoint must name a commit.** `--range` holds the same line at
its one read (`internal/cli: logRange`, through `walk.Walker.CheckRange`): each
endpoint — both sides of its `..` or `...`, an omitted side being HEAD, or the
one revision, git's `^`, `^!`, `^@` and `^-` set operators aside — must name a
commit, where `nosuch..HEAD` died at 4 the same way on `lint`, `bump` and
`notes` (`TestRangeEndpointNamingNoCommitIsUsage`; mutation rows
`range-endpoint-naming-no-commit-is-gits-failure`,
`range-omitted-side-names-nothing`).

**A `--range` value is trimmed once at its read, as `--since-tag`'s and
`--current`'s are.** `' -x'` is therefore the option shape `-x` is and
`' v0.1.0..HEAD'` the range (`TestCurrentIsJudgedTrimmed`; mutation rows
`check-range-judges-the-untrimmed-value`, `current-judged-untrimmed`).

**A set operator on a side of a range is refused with the range's shape.** git
reads the set operators on a single revision only, so on a side of `..` or `...`
one is refused with the range's shape at the entrance
(`walk.CheckRangeOperators`, before `glyph.toml` is loaded), as `CheckTag`
refuses the leading `^`: `^v0.1.0..HEAD` and `v0.1.0..HEAD^!` died in `git log`
at 4 (every combination over both sides measured on git 2.39.5, 2.54 and 2.56,
2026-11-15; mutation row `range-side-operator-reaches-git`).

**A packages walk refuses a version-shaped tag on an undeclared line, existing
or not.** On a packages walk the line question comes first: a version-shaped tag
on a line no `[[packages]]` entry declares is refused as that line whether or
not the tag exists.

**Each `/`-separated segment of the compare link's base is path-escaped.** git
accepts `#`, `%` and `)` in a tag name, where pasted verbatim `#` starts a
fragment and `%41` decodes to another ref, and GitHub decodes an escaped segment
once, back to the tag (measured 2026-10-05 on glyph-livefire, the REST endpoint and
the page alike, with a throwaway tag `rel(1)%41#x` on `v2.0.1`'s commit:
`compare/rel%281%29%2541%23x...<sha>` 200 with `v2.0.1`'s four commits; `%41`
left bare, 404 as `rel(1)A#x`; pasted verbatim, 404 as `main...rel(1)A`;
`TestCompareLinkEscapesTheBase`, mutation row
`compare-link-base-pasted-unescaped`).

**The compare link's end is a full sha, or there is no link.** `<end>` is a sha
— the draft's target, or HEAD for `notes` — because a draft's tag does not exist
until a human publishes, and `compare/<base>...<tag>` 404s for the draft's whole
life (measured 2026-09-29 on glyph-monorepo-livefire by the t-v7f7 ruling:
`curry/v1.1.0...<target sha>` 200, `curry/v1.1.0...curry/v1.2.0` 404; on glyph
2026-10-05, `v4.3.0...v4.4.0` 404; mutation row
`compare-link-ends-at-the-draft-tag`). And a **full** sha, or no link:
`--target` reaches the API verbatim as `target_commitish`, which takes a branch
too (a draft posted to glyph-livefire with `main` read back `main`, the same day),
and GitHub resolves whatever stands on the right when the page is opened
(`v2.0.1...main` 200 at the branch's head, likewise), so a published body
linking `...main` would list every later push — commits the release never
shipped. An abbreviation is held to the same rule (resolved down to four digits
that day, which lasts only while no second object shares them), and the target
is not resolved through the checkout instead, because `--target` has never had
to name a commit the checkout holds. The draft's target itself is untouched;
only the link is withheld (`fullSha`; `TestCompareLinkNeedsAFullShaEnd`,
mutation row `compare-link-ends-at-a-moving-ref`).

**A walk with no tag base renders no compare link.** The whole-history arm has
no left side, and both stand-ins are wrong — `v0.0.0` 404s, and `HEAD` answers
200 with an empty diff, a link that lies (`compare/HEAD...<sha>` "identical", 0
commits; on glyph 2026-10-05; `TestCompareLinkNeedsATagBase`, mutation row
`compare-link-on-a-walk-with-no-base`).

**Both `release` and `notes --since-tag` render the compare link, through one
helper.** The link is rendered by **both** commands that render a body from the
walk, `release` and `notes --since-tag`, through one helper (`compareLink`).
`notes --since-tag` is not an incidental caller: it is the body glyph's own
`goreleaser.yml` publishes through `--release-notes`, which GoReleaser loads
byte for byte and wraps in nothing (`.goreleaser.yaml` sets no header or
footer), and the body six Go CLIs publish the same way (the ruling's census of
the fleet clones, 2026-09-29) — a link composed by `release` alone would have
skipped glyph's own page, the page it was measured missing from
(`TestNotesSinceTagEndsWithTheCompareLink`, mutation row
`tag-time-body-loses-the-compare-link`).

**The compare link closes the notes before `--footer-file`'s block.** A draft's
machine region is therefore still exactly `notes`' output for the same walk (at
the default target) followed by the caller's footer
(`TestReleaseBodyClosesTheNotesWithTheCompareLink`, mutation row
`compare-link-after-the-footer`).

**`--range` and `--pr` render no compare link.** `--range` and `--pr` render
none, by the rule that has each source render only the citation it can attest
(`walk.PendingLines`): a local range names no repository and a pull no release
base.

**The compare link lives in composed bodies, not in `notes --json`.**
`notes --json` is unchanged — sections only, no link key; the link lives in
composed bodies, `notes`' stdout and `release`'s `body`.

**The compare link is not a GoReleaser `release.footer`.** Rejected: a
GoReleaser `release.footer` over `{{ .PreviousTag }}`. GoReleaser's previous tag
is `git describe --tags --abbrev=0 <tag>^`, a second predecessor resolver beside
`below:` — the class t-s5n4 retired from this same workflow — and on this
repository it disagrees with the walk exactly where release candidates sit:
`v3.3.0-rc.2` for v3.3.0 (1 commit) where `below:v3.3.0` walks from `v3.2.0`
(13), and `v3.0.0-rc.3` for v3.0.0 (9 against 22; `git describe` and
`git rev-list --count`, 2026-10-05), so the link would cite a different range
than the notes above it; it is markdown composed by the caller, which Q11 keeps
inside glyph; and it would put GoReleaser's template on glyph's page and call it
dogfooding.

**`release --json` carries the walk's expansion provenance: what it did, never
why.** `release --json` also carries the walk's expansion provenance (`pulls`:
each resolved pull and how many of its listed commits the walk took in — a bot's
and a skipped merge commit among them, so it is no count of *participating*
commits, §4.1), so how a verdict was assembled can be read back afterwards — by
a human reviewing a draft, or by a CI step — without re-deriving the walk's
exclusion rules in shell. It reports what the walk DID and never why a count is
what it is: 0 has only innocent causes (a stacked pull whose commits rode in
with its base, a merge-merged pull the fallback already folded, a pull whose
every commit landed under an earlier tag), so it never means "this pull changed
nothing".

**A PR semver label, an aggregate squash subject and an owned squash body are
rejected.** Rejected alternatives: a semver **label** on the PR (note generation
must re-read the inner commits anyway, so the label adds a weaker, mutable,
git-invisible source of truth); enforcing the squash **subject** as an aggregate
(lossy — one line can't carry N grouped entries); owning the squash **body** via
`COMMIT_MESSAGES` (kept only as an optional drift alarm, never the primary).

**A commit resolving to no merged pull is read from its own message.** A commit
the API resolves to no merged pull is read from its own message under the
pattern file, a claimed one with a `::warning::` saying so (a skip-pattern merge
in silence). Which fallback it is decides what an unclaimed message does.

**A commit GitHub has not indexed yet is carried as a shortfall.** A commit
GitHub has **not indexed yet** (API lag) is the one soft arm: its true content
is a pull the walk cannot see, so the commit is dropped from the fold with a
`::warning::`, counts **none**, and is carried as a shortfall (`release` refuses
to act on it; `bump` and `notes` report it) — never a silent patch, and never
exit 3 for the minutes GitHub lags.

**An unclaimed direct push is refused at 3 by the walk's own refusal.**
A **direct push** GitHub knows and resolves to nothing is on the released branch
for good, so an unclaimed message there is refused at 3 by the walk's own
refusal, the same producer as a pull's inner commit, with the escape at the
commit itself (`internal/walk/refusal.go: unclaimed, wedge, walkRefusal`; under
`[[packages]]` a tag on each line whose range holds it, and no refusal of a
commit every line has released — §4.1).

**Every consumer of the walk answers the walk's refusal.** The refusal is the
walk's, so every consumer of the walk answers it — `bump`, `release`, `preview`
and `notes` alike (`notes` has no fold: before the walk judged its own commits
it left such a commit out of every section, or rendered its raw subject under a
`[[note.sections]]` entry that claimed its author).

**The walk's refusal goes out once the whole range is walked, outranking a later
read failure and the incomplete-walk refusal.** The refusal goes out once the
whole range is walked, every refused commit in `details` and every wedge's
escape in the sentence, and a refusal already found outranks a later failure to
read the rest (the walk that stopped at the first refusal never read past it
either). It precedes the incomplete-walk refusal (§4, exit 4): a range the walk
refuses to version is not a range it hands a verdict on.

**The fold's authoring remedy is kept for `--range` and `--pr`.** The fold's
authoring remedy (fix the message, add a pattern) is kept for `--range` and
`--pr`, where the commit may still be rewritten.

**The downgrade on the lag arm is owned by the walk assembly, keeping
`internal/bump` pure.**

**A breaking marker survives the dark path exactly when a pattern yields a major
sigil.** The fallback matches the commit's whole message like any other, so a
breaking marker survives the dark path exactly when a pattern yields a major
sigil (`!` or `%`) for it — the marker's home under §2, not a special case of
the walk. Under the presets that is the subject's sigil alone: their one pattern
that reads past the first line, the `amend!` claim, yields no sigil, and a
`BREAKING CHANGE:` footer moves nothing (t-h9y7, §2). The body is not unread —
the notes parse its trailer block for `$coauthors` and `[[note.trailers]]` (§3)
— but that renders prose, never a level. The v1 exception here (Q10: an unknown
`:code:` carrying `!` or a `BREAKING CHANGE:` footer normalized to a major)
is **superseded with the grammar that defined it**: v2 normalizes nothing, and
no text reaches the version except through a pattern the file carries.

**Only a 422 reaches the lag fallback; a rate limit or an outage exits 4.** Only
a **422** — GitHub answering for a sha it does not know yet
(`github.IsCommitUnknown`) — reaches this fallback. A 403 rate limit, a 5xx that
outlived the retry schedule (t-bjrv) and a dead socket leave the walk as an
error and exit 4: the outage window is an exit-code question, not a
classification one. A 404 is not lag either — it is how a bad credential answers
for *every* commit of a private repository.

**Only the lag arm is lenient: lint failures in merged PRs and direct pushes
stay 3.** The leniency is for the lag arm only. A lint failure **inside a
resolved merged PR** — or in a commit pushed straight to the released branch —
stays a hard exit 3 even on the release walk (Q1 — "never a silent patch" at
full strength; only a commit that bypassed the lint gate can produce one).

**A published commit failing lint wedges every release until the walk starts
past it.** Published history is immutable, so that commit wedges every release
until the walk starts past it: cut a release tag there by hand, or name such a
tag with an explicit `--since-tag=TAG`. The error names where the commit sits
(the PR and its merge point, or the released branch), the base that clears it
and why that base is the one.

**Which base clears it depends on whether the offending commit is somewhere a
tag can be cut.** The two answers are the two halves of the footprint rule
above. A merge- or rebase-merged PR put its commits on the released branch, so
the walk can drop the ones that landed outside the range, and a base **at or
past the offending commit** clears the wedge — the intuitive escape, and the
nearest one, which matters because every commit between it and the merge point
is a commit a farther base would silently drop from the release.
A **squash-merged** PR has no such commit: its individual commits exist only
over the API, its one commit on `main` *is* its merge point, and nothing short
of a base at or past that merge point stops the walk re-fetching the listing. A
pull stacked on it re-lists the commit and clears with the same base when its
listing forks at a held commit below that merge point, and the refusal names
that base alone; a listing no checkout can read back from adds its own merge
point (above).

**A non-conforming commit inside a merge-merged PR wedges the release.** Since a
merge commit resolves (t-7zt7), the release walk's hard gate
reaches **merge-merged PRs for the first time**: a non-conforming commit inside
one now wedges the release where the pre-fix walk released quietly. That is the
contract squash-merged PRs have always had, and the quiet release was the
silent-drop bug wearing a friendly face — but it was a real change for the fleet
repositories that allow the button (31 of 34 on 2026-07-21, §7), and it reached
them with t-7zt7's rollout. Between t-7zt7 and t-8xsb the escape had to be
stated against the merge point for *every* shape, because expanding re-fetched
the pull's whole listing whenever its merge point was in range (verified then: a
tag at the offending commit and a tag strictly past it both exited 3). Both now
exit 0.

**The escape tag's own release ships a placeholder body.** The escape clears
every walk that starts at or past the tag, and the tag's own tag-time notes are
not one: the release-notes action (§6) renders a tag-push job's body with
`notes --since-tag=below:TAG`, which walks from the predecessor, so that walk
reaches the refused commit again and refuses it at `3`. Measured 2026-10-20 at
ec53ed3 on a throwaway repository — a direct push no pattern claims, the escape
tag cut at it and, separately, strictly past it: `below:` exited 3 both times
while the next release's bare `--since-tag` walk exited 0, and the step's own
shell then exited 3 over an empty body, which fails the job before GoReleaser
runs (t-s5n4's shape). So the action ships `3` as it ships the soft no-release
`1`, with a placeholder body and a `::warning::` saying why: the walk below the
tag reaches a commit glyph refuses, the tag was cut where the refusal sends it
(at or past that commit, or a squash-merged pull's merge point) to clear the
wedge, and the job's log carries glyph's error, which names the commit and that
point. At tag time both exits are permanent — history is immutable, so a re-run
walks the same range and answers the same, and a failed job leaves a tag with no
release assets. Every other non-zero exit still fails the job: `4` clears on a
re-run, `2` is a broken invocation (t-bcdz;
`TestNotesStepShipsEveryVerdictOnTheRange` runs the step over each exit,
mutation row `notes-wedge-exit-kills-the-escape-tag-release`). Rejected: a
`below:` walk that warns instead of refusing — a second refusal rule keyed on a
bound kind `release` and `bump` take too (glyph-livefire's `e2e-v2.yml` runs
`release --dry-run --since-tag=below:…`), and one that drops the refused commit
from the release body with nothing on the page saying so; tag-time leniency
inside glyph falls to the same objection.

**The release run's refusal ends with four facts about the rolling draft.**
(t-fxw8) `release` appends them to the walk's refusal, and no other consumer
of the walk does (`internal/cli/cmd_release.go: wedgedDraft,
closeOnTheDraft`):

- The refused run wrote nothing, so a pending rolling draft is as the last
  green run left it: its tag and notes cover what that run walked, and its
  target is that run's HEAD.
- Publishing a draft written before the refused commit landed cuts its tag
  below that commit's escape, and a tag there does not clear the wedge.
- The draft clears the wedge once its target is moved to a commit at or past
  every escape. Publishing then cuts the tag there with the draft's notes, and
  whatever landed between the last green run's HEAD and the new target is
  released without being listed or counted in the version.
- A tag cut by hand does not publish the draft. The next green run converges
  the draft to the range above that tag, and the notes it held are gone.

The walk's sentence stops at "cut a release tag" because `bump`, `notes`,
`preview` and the tag-time notes share it and write no draft. A repository
that releases by publishing the rolling draft reads that sentence with a draft
pending, and the sentence says neither what the draft's own publish does nor
what a hand-cut tag does to the draft. Measured 2026-12-09 on a since-deleted
harness: a commit (`Update README.md`) was made through the contents API, the
shape of an edit in GitHub's web editor. It wedged the release run while a
draft `v0.1.1` was pending. That draft, published with its target moved to
that commit, put the tag there, and a dry run then answered
`0 commit(s) participate in v0.1.1..HEAD`.
`TestReleaseWedgeLeavesTheRollingDraftAndSaysSo` holds the facts against a
recorded releases surface (mutation rows
`release-wedge-refusal-says-nothing-of-the-rolling-draft`,
`rolling-draft-sentence-closes-refusals-that-have-no-draft`).

The four facts are conditional on a draft and name none, because the walk
refuses before the releases listing is read. Rejected: reading the listing on a
refusal to name the draft and its tag — a second read that can fail at 4
beside a refusal already found, for a name the releases page shows. Rejected
too: naming the version of a hand-cut tag — the version due at the escape is
the fold of a range the walk has just refused to version.

### 4.1 Packages — independently versioned lines in one repository

**Packages are shipped, and the fleet pins a tag that carries them.** Designed
2026-09-10 (t-99rf); what landed, task by task:

- The `[[packages]]` schema in `internal/config`, the attribution rule as
  `internal/attribution`, and `doctor`'s path-exists check (t-exs0).
- The line primitives — a tag is parsed *on* a line (`bump.ParseVersionOn`,
  `config.Package.tagPrefix`), and the walk base, the published floor and the
  managed drafts are each resolved per line — plus `doctor`'s root-line advice
  (t-q047).
- The walk itself (t-ws0s): `internal/walk` resolves the lines a `--since-tag`
  names (`lines.go`), walks the union once (`expand.go`), fetches the files of
  each commit it places by its diff from local git or the API, and partitions
  the walk per line (`partition.go`). So `bump` and `notes` answer per line over
  `--since-tag` and `--range` (the `packages` array below, scalars empty or
  absent), and `lint --range` and the pre-push hook apply rules 2–3 and the
  contradiction check.
- The drafts (t-qecb): `release` converges one rolling draft per line
  (`internal/cli/cmd_release.go: releaseRun`, one loop over the lines, the bare
  line among them, and `internal/draftplan/run.go: PlanRun` ordering the writes
  — every line's upsert before any stray, the single line's bare draft deleted
  as residue, the footer on every draft, `packages[]` in the verdict with the
  scalars empty).
- The preview (t-npye): `preview --pr` attributes the pull's commits over the
  API and renders one headline and one table per touched line
  (`internal/cli/cmd_preview.go: previewRun`, one loop over the lines the pull
  touches, the bare line among them; `preview.Package`), the pending side from
  one walk.
- The reusable (t-dc9e): `release.yml` hands the per-line verdicts through as
  its `packages` output, the scalars `""`, and refuses `app` / `binary` on a
  packages repository ("The reusables", below, has where and why).

Every `e-7hat` task was done by 2026-09-15: the line is complete, the fleet pins
a tag that carries it (v3.3.0, the first), and its live fire is
`glyph-monorepo-livefire` (below — the permanent packages harness, named beside
`glyph-livefire` in CLAUDE.md).

**A binary older than the packages schema refuses the file.** That is §2's
strict decoder — an old pinned binary must refuse a grammar it cannot read,
never ignore it. The decisions below are ratified so that each task inherits
them instead of re-deriving them; the paragraphs that describe measured
behaviour say so, and the rest is the design.

**A package is a declared subtree with its own version line; nothing §4 says
about the walk changes.** A *package* is a declared subtree of the repository
with its own version line: its own tags, its own walk base, its own rolling
draft. Everything §4 says about the walk — footprints, the covered ledger, the
incomplete-walk refusal, the wedge — is about *which commits are unreleased*,
and none of it changes; what packages add is one question asked of every walked
commit before the fold, *which line does this commit move?*, and then the fold,
the version step and the draft convergence run once per line. README "Packages"
shows the declaration, and `glyph init` writes it as a commented paragraph.

**A repository with no `[[packages]]` is one line, its verdicts unchanged.** A
repository with no `[[packages]]` is one line with no name, and every verdict it
gets today is unchanged byte for byte (golden-pinned; mutation row
`packages-absent-changes-the-single-line.patch`).

**Packages version independently only: fixed versioning is the single line.** So
the mode is **independent** versioning only: *fixed* versioning — every package
moving together under one number — is what the single line already is, and a
second spelling of it would make one repository mean two things (rejected:
lerna's `fixed`, changesets' `fixed` groups).

**The tag line is `<prefix>vX.Y.Z`, the prefix derived from the path, not
configurable.** The prefix is `<path>/` with the path's major version
subdirectory folded into the major, and empty for the root package. That is the
Go multi-module rule (go.dev/ref/mod, "Module paths": the tag prefix is the
module subdirectory *not including the major version suffix*, and a module at
major N ≥ 2 may live in a `/vN` subdirectory), the one ecosystem that *mandates*
a shape, and it is the shape the largest monorepos in the wild carry (measured
2026-09-10: google-cloud-go `storage/v1.67.1`, opentelemetry-go
`exporters/prometheus/v0.59.1`, aws-sdk-go-v2 `config/vX.Y.Z` beside a bare root
line; measured 2026-09-13: google-cloud-go `pubsub/v2/` tags `pubsub/v2.7.0`
beside `pubsub/v1.9.1`, etcd `client/v3/` tags `client/v3.6.0`). So
`path = "pubsub/v2"` is the **v2 line on the `pubsub/` prefix**, and a
`path = "pubsub"` beside it is the free line holding every other major; a
root-level `path = "v2"` is the bare v2.\* line the same way
(`config.Package.tagPrefix`, `Config.LineOf`; mutation rows
`major-subdirectory-kept-in-the-tag-prefix`, `line-reads-tags-of-every-major`).
The first cut derived `pubsub/v2/` and gave the module a tag line nothing in the
Go ecosystem reads any more: the five tags left there from before the line moved
to `pubsub/v2.x` (the last `pubsub/v2/v2.2.1`), so a current of v2.2.1, and a
`^` on #13457 that drafted `pubsub/v2/v2.3.0` — a version published as
`pubsub/v2.3.0` months earlier and two minors *behind* the `pubsub/v2.5.0` due
after `v2.4.0`, under a name `go get` never resolves. The published floor could
not catch it because it read the same dead prefix (t-z9d3; measured 2026-10-19
with the GitHub API: `pubsub/v2.3.0` 2025-10-22, `v2.4.0` 2026-02-04, #13457
merged 2026-03-11, `v2.5.0` 2026-03-19).

**Every reader of tags asks its question on a line, prefix and major together.**
Every reader of tags — the walk base, the published floor, the managed drafts,
`--since-tag`'s line selection — asks its question on a *line*, prefix and major
together, so two lines on one prefix never read each other's tags, and a locked
line's placeholder draft is `<path>/Unreleased` (under the path, the one name
that is unambiguously its).

**A locked line starts at `vN.0.0` and refuses a step that would leave its
major.** Two steps follow from a locked line holding one major: its **first
release is `vN.0.0`** whatever the level (nothing below the major is on it), and
a step that would leave the major — a `!` on `pubsub/v2` stepping to
`pubsub/v3.0.0`, which the module path `/v2` disowns, or a `!` on the free
`pubsub/` line stepping onto the declared v2 line's own floor — is **refused at
3**, the wedge's class and the wedge's escape (the breaking change belongs in
`pubsub/v3` as its own package; a tag cut by hand past the commit releases the
wedge), never a tag no module claims (mutation row
`locked-line-steps-past-its-major`). A free line with no locked sibling steps
its major exactly as the single line always has: which module path the tag needs
is Go's business and the author's, as before. Rejected: reading `go.mod` to
learn the major (glyph reads no manifest — §4.1's rejected list — and the
directory already says it), and a `major` key on the package (the path carries
it, and a knob could disagree with the directory).

**There is no `tag_prefix` knob, so `pkg@X.Y.Z` and `pkg-vX.Y.Z` are not
producible.** A `tag_prefix` knob was rejected for the reason §3 gives for the
fixed sigil alphabet: a verdict must be readable from the file alone, and a line
whose tags do not say which directory they version is what the Go rule exists to
prevent. `pkg@X.Y.Z` (npm) and `pkg-vX.Y.Z` (release-please, cocogitto) are
therefore not producible; glyph writes no manifest versions for those ecosystems
either, so that door was never open.

**`path = "."` is the bare `vX.Y.Z` line, so declaring it keeps every tag and
draft.** `path = "."` is the one exception by definition: the root module's line
is bare `vX.Y.Z`, which is why a repository that declares it keeps every tag and
draft it has.

**A package path git cannot tag does not load.** Because the path is the tag's
prefix, every segment must be a refname component `git check-ref-format` accepts
— no leading `.`, no `.lock` suffix, no `..`, no `@{`, no space, control
character or any of `~ ^ : ? * [ \` (the rules that bind a whole name's end — a
trailing dot, a lone `@` — never reach a prefix, since every tag ends `vX.Y.Z`
and every placeholder `Unreleased`) — and the path may not begin with `-`, which
`git tag` refuses as a tag name's first character though `check-ref-format`
accepts it (the first character only: `a/-b` tags). Measured before the rule
(t-f2cb, 2026-09-29): `path = "a b"` loaded, `bump` printed `a b/v0.0.1` at exit
0 (as it did for `x.lock`, `c~d` and `.hid`), `git tag` refused every one, and
`doctor` passed both `glyph-toml-loads` and `package-paths-exist` on `a b`; and
before its `-` half (2026-10-04, git 2.54.0), `path = "-dash"` loaded and `bump`
printed `-dash/v0.0.1` at exit 0, a name `git tag` refuses. Of the 32 paths
`TestLoadRefusesAPathGitCannotTag` asks git about, the 21 git refuses all loaded
at adfc5e1. The test asks git — `check-ref-format` and `git tag` both — for each
path's stepped tag and placeholder rather than restating the rules — a model
checked against itself proves nothing (mutation rows
`packages-path-git-cannot-tag-accepted`, `packages-path-leading-dash-accepted`).

**`name` is the scope's word for the package, defaulted from the path and
unique.** `name` is the scope's word for the package, defaulting to the last
path segment — for a major version subdirectory the segment before it with the
suffix kept, `pubsub/v2`, which is what such monorepos write in the scope
(google-cloud-go: `feat(pubsub/v2): …`) — and must be unique across packages (a
load error names the two; the remedy is to set one). It exists because the
presets' scope group is `[a-z0-9-]+` and cannot spell `exporters/prometheus` or
`pubsub/v2`. `name` names nothing else: the draft is named by its tag, the notes
by their section titles.

**A package name no scope can spell does not load.** The loader holds every name
to what a scope can spell (exit 2 on every verdict command — §5, the config is
the yardstick; `doctor` fails `glyph-toml-loads`, exit 3; mutation row
`packages-name-no-scope-can-spell-accepted`). Each name, set or defaulted, is
asked of the `scope` group's own sub-expression, anchored whole, in the patterns
whose groups a commit binds (mutation row
`packages-name-counts-an-unread-scope`) — not `skip` (placed nowhere, its
message never read) and not `unlandable` (reported unmatched, with no groups) —
and, in a pattern that names two groups `scope`, either of them (below). One
such group accepting the name is enough: which pattern wins is a property of
each commit, the union `config.validateLineNames` already takes for
`note.line`'s names (mutation row `packages-name-union-becomes-intersection`).
Measured before the rule (t-mfny, t-f2cb; 2026-09-29 at adfc5e1):
`path = "my_lib"` loaded, a shared-only `~` was refused "name the package in the
scope (one of my_lib, other)", and `:memo:(my_lib)~` then failed `lint --range`
and `lint --message` alike as matching none of the patterns — the refusal's one
scope escape could not be written, so a shared-only change meant for `my_lib`
had no carrier but `=`, and no scope could ever trip the contradiction check on
it; `MyLib`, `v2.0`, the root's `.` and the `pubsub/v2` default were offered the
same way. Rejected: widening the presets' group to spell `/` (it changes only
what `init` writes — nothing rewrites a `glyph.toml` already written (§2) — so
the fleet's files (42 in its local clones, 75 scope groups, all `[a-z0-9-]+`,
measured 2026-09-29; every one loads under the rule) keep the old alphabet
unless every one is rewritten, the amend! body pattern moving in step — for a
spelling no declared package uses, and it leaves `my_lib`, `MyLib`, `v2.0` and
the root where they were); a spellable default for a major version subdirectory
(`pubsub-v2` is a word glyph would invent where the ecosystem's own scope is
`pubsub/v2` (google-cloud-go), and the bare `v2` collides across modules); every
scope group having to spell every name (a group narrowed on purpose — a literal
`(?P<scope>deps)` — would refuse every package in the file); a warning or a
doctor check instead (a warning leaves `bump` and `release` running on a line no
commit can name, and a load error is what `glyph-toml-loads` already carries).

**`Match` hands on the capture of the group that took part in the match.**
(t-wmk2, 2026-11-04) `Match` hands on the capture of the group that took part in
the match (`config.participant`), reading `FindStringSubmatchIndex`, which tells
a group whose alternative was not taken (`-1 -1`) from one that captured nothing
(`0 0`), so a group under either alternative reaches attribution and the speller
is the alternation of every group of the name (mutation rows
`scope-speller-reads-only-the-first-group` and
`scope-speller-reads-only-the-last-group`, the pair that replaced
`packages-name-counts-a-shadowed-scope-group` when t-wmk2 overturned the
last-group reading, below; under a repeat, where both groups can take part, the
higher-indexed one answers whichever turn came last — `participant`'s comment
has the measurement). Refusing a repeated name at load was not taken: it narrows
the author's regex for a reading the engine already offers. Read with
`FindStringSubmatch`, which fills a repeated name in index order, the later
group's empty stood in for the earlier one's capture: under
`^(?P<semver_sigil>[=~^!%]) :[a-z]+: .+|^:[a-z]+:(?P<semver_sigil>[=~^!%]) .+`,
`! :sparkles: first alt` exited 3 as a sigil group that captured nothing, and
beside `semver_sigil = '='` `! :boom: break via first alt` folded to none with
no warning — a major shipped as no release (measured at 2f9428a;
`TestMatchReadsTheGroupThatTookPart`, mutation rows
`match-reads-a-repeated-name-in-index-order` and
`scope-speller-reads-only-the-last-group`).

**The refusal of a name no scope can spell suggests no word.** The refusal names
the package, the rule that produced the name, each pattern it asked, as written,
and both remedies — set `name` to a word one of them spells, or change a scope
group so it spells this one (with `(?P<scope>api|web)` and packages `api`,
`web`, `db`, setting a name alone lands on the duplicate-name refusal) — and
suggests no word: glyph quotes the grammar, it does not invent the author's
vocabulary.

**The root package's name is no exception: set under the presets, read like any
other.** The root package is no exception: its default is `.`, which no preset's
scope spells, so a root declared under the presets sets `name` — the
`name = "core"` of init's snippet and the `set name` doctor's root-line advice
already gives (mutation row `packages-root-name-exempt`). Its name is read like
any other: a zero-file commit scoped `(core)` lands on the root line (`bump`
steps `.` from v0.0.0 to v0.0.1), and a `(core)` on a commit touching only
`haiku/` is a contradiction (exit 3; both measured 2026-09-29).

**Package names are exempt, not refused, where no pattern captures a scope.** A
file whose patterns capture no scope at all is exempt, not refused — whether a
scope exists is the pattern file's decision (§2), and its packages are placed by
their paths alone (mutation row `packages-scopeless-grammar-refuses-names`).

**The loader refuses a name no message can spell and claims nothing more.** The
scope group's own alphabet is necessary, not sufficient: context around the
group (a lazy quantifier, an overlapping neighbour) can still keep a word it
spells from being captured whole.

**One `glyph.toml`, at the top level, as today.** A per-package file was
rejected: a commit is one message judged under one pattern file, and N files
would be N grammars for the same message, with the winning one decided by a path
the message does not carry.

**Attribution — path decides, scope carries what path cannot.** A commit that is
not a merge commit is placed by the packages whose subtree its own diff touches;
a file belongs to the package with the **longest** path prefix, so a nested
package takes its files out of its parent and the root package holds the
remainder.

**Attribution reads a commit's message only when the fold reads it.** (t-sr1c,
ratified 2026-09-26) What attribution may read of the *message* is decided
first, by what the fold reads: a commit the fold reads (a *participating*
commit: not an `exclude_authors` author, not a skip pattern, matched — "The
fold, the step, the exit", below) is placed by the rules below, scope and sigil
included; a commit the fold does not read is placed by rule 1 alone — its files,
never its message, because the message is exactly what glyph declared it would
not judge. So an `exclude_authors` commit moves no version and appears in the
notes of the lines its files touch, and on no line when they touch none (the
shape rule 3 gives a shared-only `=`) — a bump of root CI in a repository with
no root package is in no line's notes. A skip-pattern commit appears nowhere and
is placed nowhere, its files never asked for — which is why the presets skip
only merge commits, whose diff is never read, and claim the `fixup!`/`squash!`
autosquash artifacts as unlandable instead (§2; skipped, a `--fixup` whose files
lie on another line than its target's left that line at none, where the
autosquashed history moves it — t-mfny, measured 2026-09-29, mutation row
`presets-skip-autosquash-artifacts`). A message no pattern claims (one an
`unlandable` pattern claims included) wedges every line it is unreleased on and
is refused before attribution would read its files (§3, rule 3). The first cut
placed everything the fold would not read on every line (measured 2026-09-11 on
the live-fire harness: a dependabot commit touching only `haiku/poem.go`
rendered under all five line headings, lines with no commit of their own grew a
Dependencies section for it, `release --dry-run` wrote it into every other
line's draft, and `preview` dropped the same commit from every line — two
answers in one run; mutation rows
`packages-excluded-author-placed-on-every-line`,
`preview-packages-excluded-author-dropped`).

**Attribution asks its three rules in order.** The rules, in the order they are
asked:

1. Its files lie under one or more packages → it is placed on **each** of
   them, with its one sigil. A commit that renames across two modules moves
   both lines; that is what it did.
2. Its files lie under no package (a *shared-only* commit: root CI, the
   workspace file, a README, in a repository with no root package) — or it
   has no files at all, whatever is declared (below) — and the winning
   pattern captured a `scope` naming a package → it is placed on **that**
   package. The author said where the impact lands and the tree could not.
3. Otherwise it has **no carrier**. With sigil `=` that is the expected shape
   of shared housekeeping and it participates in no line (it appears in no
   draft — there is no line for it to appear on). With any other sigil it is a
   **refusal of the lint class (exit 3)**: the author claimed a version impact
   and nothing can carry it.

**The no-carrier error names the escapes the commit can actually take.** The
error names the escapes the commit can actually take — name a line in the scope
when the winning pattern captures one that spells it, write `=` when that
pattern's sigil group can capture it (or leave the sigil out, where that alone
makes the message a `=`), declare the package its files belong to when it has
files (below) — and, in the walk, the wedge escape per line.

**No-carrier refusals over a range go out at once and outrank a later failure.**
Every such refusal over a range goes out at once, once the range is placed: the
first refused commit's sentence with the count of the rest, every one in
`details`, and each line's escape — the whole-range rule §3 states for a message
no pattern claims, and what `lint --range` over the same range answers. The walk
handed down the first alone, so the escape it named left the next to the next
run: three refused commits, three red runs (measured 2026-10-26 on 82aebc5 and
v5.0.0 alike; `TestSinceTagPackagesHandsDownEveryAttributionRefusalAtOnce`,
mutation row `packages-walk-hands-down-the-first-attribution-refusal`). A
refusal already found outranks a later failure to place the rest, as the walk's
own does (§4; `TestSinceTagPackagesAttributionRefusalOutranksALaterAPIFailure`,
mutation row `packages-attribution-refusal-hides-behind-a-later-failure`).

**`--range` words the no-carrier refusal as `bump.Fold` words its own.**
`--range` words the refusal as `bump.Fold` words its own refusal of the range,
with no published-branch clause and no tag to cut — the commit may still be
rewritten (§4), and an unpushed one was told it sat on a published branch and to
cut a tag on every line (measured the same day;
`TestBumpRangePackagesAttributionRefusalIsTheAuthoringOne`, mutation row
`packages-range-refusal-claims-a-published-branch`).

**The `--since-tag` walk carries both stages' rows in one refusal.** On every
source a wrong grammar cannot be hidden by a wrong tree. The `--since-tag` walk
refuses a message no pattern claims at its sighting, before attribution runs
(§4), so attribution reads only what the grammar accepted, and then runs
attribution over what it walked: one refusal carries both stages in stage order
— the walk's rows, then attribution's, each in walk order, the first the
headline — worded as the walk's own, its sentence naming every escape of both,
so the tags it names clear the range in one step. Refused alone, the walk's
refusal left attribution's to the next red run, past the tag it had named
(measured 2026-11-04 on 2f9428a over a stand-in API and again on 7a24e2c:
`oops no gemoji` on `haiku/` and `:bug:~ fix the readme` on `README.md` alone,
`--since-tag` named the first row where `bump --range` named both, and with both
lines tagged at the named escape `--since-tag` refused the readme;
`TestSinceTagPackagesRefusesGrammarAndTreeAtOnce`, mutation row
`walk-wedge-hides-the-attribution-refusal`).

**`bump --range`, `notes --range`, `--pr` and `preview` load both stages' rows
into one refusal.** `bump --range`, `notes --range`, `--pr` and `preview` load
both stages' rows — every message the pattern file refuses (`bump.Judge`, the
one grammar judge) and every commit attribution refuses — into one refusal in
range order (listing order for a pull), the first row the headline, as
`lint --range` names both at once. A message the grammar refuses is never
attributed, so no file of it is read, and its row, once found, outranks a later
failure to place the rest as an attribution row's does (mutation row
`preview-grammar-refusal-hides-behind-a-later-failure`). `--range` and `--pr`
word the refusal as `bump.Fold` words a range's (`bump.RangeRefusal`, the one
wording home: a lone grammar row keeps the fold's remedy), `preview` in its own
words on both shapes. Attribution asked first made the grammar's refusal the
second red run (measured 2026-10-27 on 36b7c53, one direct push of each kind:
the walk refused the unclaimed message, `bump --range` and `preview` the
attribution refusal alone, `lint --range` both rows; on 73c15c6 `notes --range`
the attribution row alone too;
`TestBumpRangePackagesRefusesGrammarAndTreeAtOnce`,
`TestPreviewPackagesRefusesGrammarAndTreeAtOnce`, mutation rows
`range-attribution-refusal-hides-the-grammar-refusal`,
`preview-attribution-refusal-hides-the-grammar-refusal`).

**`notes` over a range refuses a message no pattern claims, bare line
included.** The one refusal reads the grammar on the bare line as well, so
`notes --range` and `notes --pr` refuse a message no pattern claims as `bump`
does, where they rendered it and answered the soft no-release (measured
2026-11-03 on 73c15c6: exit 1, "0 commit(s) participate", for one unclaimed and
for one unlandable commit) — §3's refusal has two exemptions, `exclude_authors`
and the walk's lag arm, and `notes` over a range was an unwritten third
(`TestNotesRangeRefusesAMessageNoPatternClaims`, mutation row
`range-bare-line-grammar-refusal-left-to-the-fold`).

**A commit that shows the tree no file is placed by rules 2–3 whatever is
declared.** (t-n5tw 3, t-f2cb (3); ratified 2026-09-29) A commit that shows the
tree **no file** — `git commit --allow-empty`, or a merge commit some pattern
other than a skip claims, whose diff is never read (below) — is placed by rules
2–3 whatever is declared, a root package included. The root package is a claim
on files, "every file no other package claims", not on commits. A commit with
none has told the tree nothing, and rule 2 exists for exactly that: the scope
says where the impact lands. Measured 2026-10-05 at 135eead with `haiku` and `.`
(`core`) declared: an empty `~` exits 3 naming `(core)` among the scopes,
`(core)~` moves the root line alone, an empty `=` passes on no line, and a `~`
merge of a haiku-only branch exits 3 while `(haiku)~` puts it on haiku
(`TestNoFilesHaveNoCarrierUnderARootPackage`,
`TestLintRangePackagesNoFileCommitUnderARootPackage`). Letting the root package
carry such a commit was rejected. For a merge it steps a line the merge's
content need not touch — the haiku-only merge would move the root line beside
haiku's. For an empty commit it guesses which line the author meant, where one
word of scope says it — a word only a spellable name gives, which is why the
loader holds the root's name to the scope grammar like any other (above), and
why under a grammar that captures no scope the refusal offers none
(`TestLintRangePackagesScopelessGrammarOffersNoScope`). The single line steps on
an empty `~` only because it asks no attribution; declaring packages is what
turns the question on, the root package alone included. Measured the same day:
an empty `~` and a claimed `~` merge each exit 0 and step v0.1.0 to v0.1.1 with
no packages, and exit 3 with `path = "."` (`core`) the one declaration. The root
package keeps the single line's tags and drafts, not its verdict on a commit
without files (mutation row `attribution-root-carries-a-commit-with-no-files`).

**A file has two states: a declared package's, or nobody's.** (t-n5tw R1;
ratified 2026-09-29) A file has two states: a declared package's — with a root
package declared, every file no other package claims is the root package's — or
nobody's. A subtree nobody declared is not a third. Measured 2026-10-05 at
135eead on a fixture declaring `storage` alone: `(spanner)^` under an undeclared
`spanner/` exits 3, `(spanner)=` passes, declaring `spanner` moves that line
alone, and `(ci)^` on `.github/workflows/ci.yml` exits 3 by the same path.
An *undeclared module* state was rejected. glyph reads no manifest (above), so
it has no other way to tell a module from root CI or a docs tree. The one signal
the message carries — a scope naming no package — cannot be it either: it would
let `(ci)^` on root CI through as the silent none this rule refuses (mutation
row `attribution-unknown-scope-carried-nowhere`; before the row no test caught
that mutation — the whole suite stayed green under it at 135eead, measured the
same day). One `glyph.toml` judges every commit in the repository, as the single
line always has.

**Partial adoption of packages is not a mode.** Partial adoption is not a mode:
a repository declares every module whose version a commit may claim, and no gate
can enforce it. With `storage` and `.` declared, the same `(spanner)^` exits 0
and steps the root line v0.1.0 to v0.2.0 with nothing on stderr (measured the
same day) — the omission is refused without a root package and silent under one,
because nothing distinguishes the root package's own files from an undeclared
module's, the reason no third state exists.

**A no-carrier refusal names the declaration beside the scope and guesses no
path.** So the refusal names the declaration beside the scope, and does not
guess its path: glyph cannot tell which directory is the module, and the first
path segment would have offered `path = ".github"` for root CI, a prefix the
loader refuses (above).

**The no-carrier refusal says a root declaration takes a name where the loader
asks one.** Where the loader would refuse the root's default name it says the
root declaration takes a name, since `path = "."` alone does not load there
(above). Whether it would is asked of the loader's own check, put to the default
`.` over every pattern whose groups a commit binds, a `warn` pattern included
(`TestSayableRootNeedsNameIsTheLoadersAnswer` puts each grammar to the loader
itself; mutation row `refusal-declares-a-root-package-the-loader-refuses`). It
is not read off where the message could be reworded to (below), which leaves
`warn` patterns out: read that way, a file whose only scope group sits in a
`warn` pattern was told `path = "."` declares the root package, and the file so
written exits 2 at `lint --range`, `bump` and `preview` alike (measured
2026-10-05).
`TestLintRangePackagesRootDeclarationTakesANameWhereTheLoaderAsksOne` takes the
declaration as worded under that grammar and under one that captures no scope,
and `TestLintRangePackagesRawRevertNamesTheEscapesThatWork` under the gemoji
grammar beside a revert pattern that fixes its sigil.

**The escapes are asked of this commit, not of the file.** (t-mfny (A)) The
loader holds the file to "some scope group spells every name" (above); which
pattern wins is a property of each commit, so the refusal asks the one that
claimed the message (`config.Sayable`): the scope escape lists the package names
that pattern's scope group can capture, `=` is offered when its sigil group can
capture it, and the declaration when the commit has files. What a group can
capture — the names, a `=` — the refusal reads off the group's own
sub-expression, like the loader's check: necessary and not sufficient. What a
message can go without it does not read off the pattern at all (below).

**Under a pattern that fixes its sigil and captures no scope, the refusal says
which pattern claimed the message and names what works.** The presets'
raw-revert pattern had that shape until t-k9n2, so reverting a shared-only
commit in a repository with no root package was refused with "name the package
in the scope … or write =", neither of which that message can do. Measured
2026-10-05 at 135eead: the raw revert, `Revert ":memo:(haiku)= …"` and a `=`
written after the quotes all exit 3, while `:rewind:= Revert "…"`,
`:rewind:(haiku)~ Revert "…"` and declaring the root package (`path = "."`,
named) each pass. The refusal says which pattern claimed the message and that it
fixes the sigil and captures no scope, then names what works: rewording so
another pattern claims it — with what the file's other patterns can capture, a
skip, an `unlandable` and a `warn` pattern never counted, since a message
reworded for one of those is placed nowhere, never lands, or takes a form the
file's author would rather not see — or the declaration
(`TestLintRangePackagesRawRevertNamesTheEscapesThatWork` takes each escape in
turn, under a file that carries such a pattern;
`TestNoCarrierNamesOnlyTheEscapesTheCommitCanTake` is the sentence's format
spec; mutation rows
`attribution-refusal-names-an-escape-its-pattern-cannot-write`,
`sayable-rewords-under-a-pattern-no-landed-message-may-take`). The presets'
revert patterns capture the scope inside the quotes (§3, "A revert counts as the
commit it reverts"). Under them the same revert is refused offering two
escapes — a scope that names one of the packages, and the declaration — and
never a `=`, since a `=` inside the quotes counts `~` (§3).
`Revert ":memo:(haiku)= …"` lands on haiku at `~` (measured 2026-12-03,
`TestLintRangePackagesPresetRevertTakesTheRevertedScope`).

**One helper, `Attribute`, sets what the refusal sentence reads beyond
attribution's inputs.** The refusal's sentence reads more than attribution's
four inputs — the claiming pattern, that a merge commit's diff was never read,
that a diff was not read whole — and the answer does not: one helper
(`Attribute`, `internal/walk/partition.go`) sets them on a refusal already
returned, for the walk, `lint --range` and `preview` alike, each with a test
that reads its own refusal (mutation rows `walk-`, `lint-` and
`preview-refuses-a-merge-commit-as-touching-no-file`).

**A withheld refusal speaks of the files read, not of the commit.** A refusal
over a diff not read whole is one the walk withholds and quotes inside its
warning (below), so it speaks of the files read — "no file of this commit was
read", "the files read of it (…)" — where the same words said of the commit,
"touches no file", would contradict the warning around them, which says a
package it touched is missing (mutation row
`withheld-refusal-says-of-the-commit-what-is-known-of-the-files-read`).

**An escape that takes something out of the message is proven against the
message.** An escape that **takes something out** of the message is proven
against the message, never read off the pattern (found 2026-10-05). There are
two: "drop the scope", which the contradiction offers (below), and "leave the
sigil out", for a pattern whose sigil group cannot capture `=` but whose fixed
`semver_sigil` is `=` — `[a-z]+(?P<semver_sigil>[~^!])?: ` reads `fix: …` as a
`=`. What a group can capture is a question about the group. What is left once
the scope is gone, and which pattern takes it, is a question about the whole
message and the whole file, so glyph asks it of them: the message is rewritten
and run through `Match` — all that lint judges a message by — and the escape is
named only when the same pattern claims the result, with no scope and its sigil
unchanged, or as `=`. The pattern's tree only proposes what to take out: the
span the scope group's innermost optional ancestor matched (a `?`, a `*` or a
`{0,n}` — `(haiku)` under the presets), where what goes with the scope is
punctuation or space alone; and the sigil's own capture. A wrong proposal costs
an escape left unnamed, never one that fails when taken.
`TestSayableProvesARemovalAgainstTheMessage` is the table, each row naming the
rewritten message or why the tree alone would have said yes;
`TestLintRangePackagesDropTheScopeIsProvenAgainstTheMessage` and
`TestLintRangePackagesFixedNoneIsReachedByLeavingTheSigilOut` take each escape
their findings name and assert the exit code, then write the one a finding
withholds and watch it fail (mutation rows
`refusal-drops-a-scope-the-pattern-tree-calls-optional`,
`refusal-names-a-removal-match-never-proved`,
`refusal-drops-a-scope-with-the-words-around-it`,
`refusal-leaves-a-fixed-none-unsaid`). The first cut answered from the tree: a
scope under a `?`, a `*`, a `{0,n}` *or one branch of an alternation*, or a
group able to capture nothing, was droppable. Measured 2026-10-05, before this
rule, on `lint --range`, `bump --range`, `bump --since-tag` and `preview` alike:
under `(?:[a-z]+\((?P<scope>…)\)|release)` the refusal told `fix(haiku)~: …` to
"drop the scope", and `fix~: …` then matched no pattern (exit 3); and under the
fixed-`=` pattern an empty `fix~: …` was told that nothing a message the pattern
claims can write carries it, while `fix: …` passed (lint 0, bump 1). `Match`
also sees what no tree can: an earlier pattern that claims the message once its
scope is gone — first match wins, so an unlandable `^wip…` above the grammar
takes `wip~: …` — which is why the question is put to the whole file and the
answer must be the *same* pattern's.

**Where nothing is proven, the refusal sentence says less, not more.** A scope
neither proven droppable nor required by the pattern's tree (no `?`, `*`,
`{0,n}` or alternation lets a match pass it by, and it cannot capture nothing —
exact only as a yes) is called neither. And a refusal with no escape to name
stops at what it read of the claiming pattern: the absolute it went on to state
was false wherever another message of the pattern reaches the fixed `=` —
`chore: …` under `(?:fix(?P<semver_sigil>[~^!])|chore): ` passes (measured the
same day; mutation row `refusal-says-no-message-of-the-pattern-can-pass`).

**A scope that contradicts the tree is refused, judged by ownership.** Two
things the rules deliberately do not do. A scope that **contradicts** the tree —
files only under `curry/`, scope `haiku`, a version sigil — is refused the same
way, on the same reasoning as rule 3: the scope is checked only when it names a
package, so `(ci)`, `(deps)` and every free-form scope in the fleet stay
untouched, and a scope naming a package that owns none of the commit's files is
an authoring error the gate can see. *Owns* is rule 1's word — the longest
prefix — and the check asks nothing else (t-mfny (C), t-n5tw 4; ratified
2026-09-29). With `travel` and `travel/onsen` declared, `(travel)~` on a commit
touching only `travel/onsen/o.md` is a contradiction, and so is the root
package's name on a file a declared package owns. Measured 2026-10-05 at
135eead: each is refused at exit 3, while `(onsen)~` or no scope moves
`travel/onsen` alone and leaves `travel` at none
(`TestLintRangePackagesScopeIsCheckedByOwnership`). Containment — refuse only a
package that neither owns nor contains the files — was rejected on three counts
(mutation row `attribution-scope-checked-by-containment`). A nested package
takes its files out of its parent (Go's rule for a nested module, the one the
tag line follows), so the parent's line does not move, and the accepted message
would name a line the commit leaves where it is — the silence this check exists
to break. Every file lies under `.`, so the root package's name would be the one
scope no commit can contradict. And a parent's scope over its nested package's
files asks for the cascade rejected below: refused, the author is told;
accepted, the request is dropped with nothing said.

**The contradiction refusal speaks ownership, one file per line the commit
moves.** The refusal speaks ownership: one file per line the commit does move,
named with the package that owns it
(`travel/onsen/o.md belongs to onsen (travel/onsen)`; the root package is called
that), the files no package owns counted and never said to belong to anything,
then the scopes of those lines that the claiming pattern can write — and "drop
the scope" only where this message, its scope dropped, was run through the
patterns and came back that pattern's (above)
(`TestContradictionNamesTheOwnersAndTheScopesThatWork`,
`TestLintRangePackagesContradictionOffersNoDropWhereTheScopeIsRequired`). What
was wrong was the sentence. It said the commit "does not touch" `travel` while
naming files under `travel/onsen`, and it printed root-owned files as lying
"under ." (t-n5tw 5).

**The contradiction check takes rule 3's exemption with its reasoning.** (t-n5tw
R2; ratified 2026-09-29) What the check guards is a message that claims one line
while the diff moves another, and a `=` moves none: a `=` whose scope names
another package is placed by its files like any other `=`. Declaring a root
package is what showed it. `:wrench:(haiku)= update CODEOWNERS` on a root file
is carried by haiku under rule 2 while no root package is declared, and became a
contradiction — exit 3, and a wedge once merged — the moment `.` was;
`:bug:(haiku)~ fix CODEOWNERS` flips the same way (measured 2026-10-05 at
135eead: without a root package lint passes both, haiku at none and at patch;
with `.` declared lint and bump exit 3 for both). For the version sigil the flip
is right: the declaration changes where the claim lands, so the refusal protects
which line moves. For `=` every line folds to none whichever package carries it,
so the refusal protected nothing a version can show, and wedged the walk. A
scope on a `=` is the author's taste, and lint has none (§2)
(`TestContradictingNoneIsPlacedByItsFiles`,
`TestLintRangePackagesJudgesTheDiff`; mutation row
`attribution-contradiction-refuses-a-none`).

**There is no `all` scope and no "shared moves everything" arm.** And — the
second thing — the rules have neither: knope has the `all` scope, and the
"shared moves everything" arm was the obvious default. A shared-only `~` that
steps every line is fixed versioning entering through the back door, and the
independent mode exists so that a line moves for its own reasons. A change that
really does alter every package's behaviour touches every package's files, and
rule 1 already answers it.

**Where the files come from.** For a commit the released branch holds — the
fallback arm, a merge-merged pull's landed commits, and every commit a `--range`
fold reads — local git answers (`git diff-tree`), free. One such commit local
git cannot answer for: a shallow clone's **boundary**, whose parents the clone
does not hold. `DiffTreeFiles` answers the boundary **unreadable** — told from a
true root by the commit object's own header, which still names the parent git no
longer reaches, since `.git/shallow` lists a true root inside the depth as well
(measured; mutation row `gitsource-shallow-boundary-refuses-a-true-root.patch`).
The walk places the boundary by **rules 2–3 over no file**, the rule for a file listing
GitHub will not give at all (below): a scope naming a package carries the commit
there, a refusal is withheld and the commit carried nowhere, and one warning
says which happened and that no file was read to confirm it. Lint judges its
message and warns that its attribution went unchecked
(`TestDiffTreeFilesAtAShallowBoundaryIsUnreadable`,
`TestPackagesWalkPlacesAShallowBoundaryByScopeAndSigil`,
`TestLintRangePackagesAtAShallowBoundaryIsNotReadAsTheWholeTree`; mutation rows
`gitsource-shallow-boundary-diffs-its-whole-tree.patch`,
`packages-walk-carries-a-scoped-shallow-boundary-on-no-line.patch`,
`packages-walk-refuses-a-shallow-boundary-over-no-file.patch`,
`lint-attribution-exits-at-a-shallow-boundary.patch`). A caller that does not
ask gets the answer as a git failure, 4, never as a diff. git reads the boundary
as a root, and `--root` answered its whole tree as its own diff (measured:
`curry/b haiku/a` where the full clone says `curry/b`), so a `--depth 1` clone's
`lint --range HEAD` found a carrier for a shared-only `^` and exited 0 where the
full clone refuses it at 3, and the walk moved every line the tree touched
(t-esm5).

**One arm of the walk withholds for a truncated listing, a 422 and a shallow
boundary alike.** One arm of the walk now withholds for a truncated listing, a
422 and a boundary alike, so the three cannot come to place a commit two ways
again. The shallow boundary's placement **overturns the first cut** (#253),
which carried the boundary on no line whatever its scope and called it the
capped listing's answer with nothing read. It was not: #250 had already ruled
that a listing with nothing read still lets a scope carry (below), so one
shallow walk placed an unlisted `:bug:(curry)~` on curry and a boundary
`:bug:(curry)~` on no line, where the full clone carries both (found by #253's
integration review, 2026-10-04; measured again before this rule, curry patch
over one commit of the two —
`TestSinceTagPackagesPlacesABoundaryAndAnUnlistedCommitAlike`). No incident
stood behind "no line" itself; the incident was the whole-tree read, and that
stays closed. The rule was put to an independent refutation before it was taken
(t-esm5, 2026-10-05) and held: replaying glyph-monorepo-livefire's history with each
version-claiming commit in turn as the boundary, scope and sigil placed 4 of 11
as the full clone does and "no line" none, and moved no line the full clone
would not. Its price is named, and pinned by the first test's last two cases: a
scope the unread files **contradict** moves the line it names — `:bug:(haiku)~`
over a file under `curry/`, or over one the root package owns, steps haiku where
the full clone refuses at 3 — which is what a claimed merge commit already does
in a full clone (below; measured in the same run against the files its branch
touched) and a scoped 422 since #250. Carrying nothing was the other consistent
rule, and it would have taken #250's scope arm with it.

**A shallow boundary moves a report, never a write, and its shortfall stays the
checkout's.** What moves is a report, never a write: under `[[packages]]`, a
`bump` or `notes` over a shallow checkout whose boundary names a package answers
at 0 with that line where it answered 1 with every line none — no new code — and
steps from v0.0.0 where the clone fetched no tag, which a `--depth 1` clone does
not (v0.0.1 where the full clone says v0.1.1; the test whose last two cases pin
the boundary's price, above). A since-tag walk
over a shallow checkout is an incomplete walk already (§4), so `release` refuses
it at 4 and `bump`/`notes` warn. That shortfall is the checkout's and stays the
checkout's: a boundary is recorded as no unread listing, whose remedy — a tag
past the commit — is the wrong one where the full history is the right one.
Recorded as one, `release` refused it in a 422's words, naming a pull request
that does not exist and a tag to cut past the boundary
(`TestReleasePackagesShallowBoundaryIsTheCheckoutsShortfall`; mutation row
`packages-walk-records-a-shallow-boundary-as-an-unread-listing.patch`).

**The API answers the files of a squash-arm commit no branch holds.** For the
squash arm, whose listed shas exist on no branch, the API does:
`GET /repos/{o}/{r}/commits/{sha}` returns the commit's own files for a sha no
branch holds — **measured** 2026-09-10 on glyph-livefire #83 (inner `2aff743`,
unknown to local git, answered with one file where the pull's net diff had two).

**The price of attribution is one round trip per squash-arm inner commit placed
by its files.** So the price of attribution is one round trip per squash-arm
inner commit that is placed by its files, on top of §4's one per merge point and
one per pull. Those commits are every one the fold reads and, since t-sr1c,
every one an `exclude_authors` author wrote, a bot's bump inside a human's pull
being placed by its diff like any other's; a skip is placed nowhere and never
asked for. A squash-merged pull of *k* such commits costs 2 + *k* requests where
it cost 2 (measured 2026-09-10 on glyph-monorepo-livefire, pulls #1 and #2 of
one and two commits: seven requests, four of them the merge points and the
listings; and 2026-09-26 in the fixture, a pull of one human and one dependabot
commit: four requests where the first cut paid three). A pull whose merge point
an excluded author wrote, and whose listing holds excluded authors' commits
alone, is not expanded (§4, "The author excludes a message, never a merge
point"), so the routine dependabot squash — authored by `dependabot[bot]`, as
GitHub writes it — is placed by its landed net diff from local git and no file
is asked for: it costs §4's two requests, the lookup and the listing that says
nobody else committed to it, and a bot's direct push the lookup alone. With
someone else's commit in its listing it is priced as any pull, 2 + *k* (measured
2026-11-15 in the fixture: two requests for the bot's own squash, four for one
carrying a human's fix beside the bump;
`TestSinceTagPackagesExcludedAuthorsSquashIsPricedByWhoCommittedToIt`). Nothing
else in the walk changes price, and a repository without `[[packages]]` pays
nothing new because no file is ever asked for. The whole-history cap
(`walk.walkCap`) still counts commits, not requests: a capped first walk of a
packages repository may cost up to twice the cap.

**A commit whose file listing reaches the 3000 cap is an incomplete walk.** The
endpoint pages its file list at 300 per page (`Link: rel="next"`, followed) and
stops at 3000 — **measured** 2026-09-10 on torvalds/linux's 17k-file root
commit: `rel="last"` at page 10, page 11 empty; a commit whose listing reaches
that cap is an **incomplete walk** in the sense §4 already defines (a package it
touched past the cap is unreachable, not absent), recorded in the walk's `Facts`
as `filesCapped` beside `truncated`, so `Complete()` is false and a writing
command refuses (exit 4).

**A refusal over a truncated file listing is withheld, and the file cap counts
entries.** Two corollaries, both ratified with t-c6r5 and t-ft7p after the first
cut got them wrong. A refusal attribution would hand down over a truncated
listing — no carrier, or a scope naming a package that owns none of the
*visible* files — is **withheld**: both are claims about files the walk could
not read (the package past the cap may be exactly the one named), so the commit
is carried nowhere and the walk's own incompleteness answers, never the gate
code. Measured before the fix, a capped commit under no package exited **3**
with the wedge remedy, which would have cut a tag past a commit whose true
attribution the cap had hidden, and `lint.yml`'s push arm would have swallowed
it as a merged violation. And the cap counts the **entries** GitHub listed, not
the names returned: a rename is one entry under two names, so a whole listing of
1500 renames is whole — counted by name it was refused at 4 with a remedy a
re-run could never satisfy.

**A file listing GitHub will not give at all is a capped listing's shortfall
with nothing read.** (t-esm5) `GET /commits/{sha}` answers a sha it does not
know with 422 `No commit found for SHA: <sha>` — the same status and message
`commits/{sha}/pulls` gives, the bodies differing only in `documentation_url`
(both measured 2026-09-29) — so `IsCommitUnknown` reads both, and `listFiles`,
the one reader the walk and `preview` share, takes the answer as a capped
listing with nothing listed: the walk's `Facts` record it as `filesUnknown`
beside `filesCapped`, and a refusal attribution would hand down over the empty
listing is withheld as over a truncated one. An unscoped commit claiming a
version impact is therefore carried nowhere, while a scope naming a package
still carries the commit there — rule 2, the non-refusal answer a truncated
listing already lets stand. A 422 on a later page keeps the files the pages
before it listed, by the capped listing's own rule — attribution runs over what
GitHub did list, the listing is recorded as unread, and only the refusal that
needs the whole listing is withheld — though no live trigger for a later-page
422 is known, so that arm is measured with a stand-in server only
(`TestSinceTagPackagesLaterPage422KeepsTheListedFiles`; mutation row
`later-page-422-discards-the-listed-files`). `release` refuses at 4 naming it,
`bump` and `notes` warn, and `preview` carries it in the PR-side caveat, or in
the pending one when the pending walk meets it. It is not §4's lag fallback.
That arm reads a lagging single-parent commit's own message when a pattern
claims it — a weaker copy of the input it lost — and stays complete; here the
sha came from GitHub's own pull listing, its message was read, and the files are
the one input attribution has no weaker source for. Before this, the same 422
died as a raw `github: GET …/commits/<sha>: 422` at exit 4 on every command that
asked — `release`, `bump`, `notes`, and `preview`'s whole comment (measured on
the unfixed source by `TestSinceTagPackagesUnlistedFilesAreAnIncompleteWalk`,
`TestPreviewPackagesUnlistedFilesAreCaveated` and
`TestReleasePackagesCappedRefusalIsNotTheGateCode`; mutation rows
`unlisted-commit-files-die-as-a-raw-api-error`, `commit-files-status-flattened`)
— the one unread input the walk handed back unclassified, against `CommitFiles`'
own contract.

**An unread listing's remedy is the wedge escape per line, after a re-run for
a 422.** A re-run clears neither shortfall for certain — a capped listing is
capped again, and a 422 clears only once GitHub lists the commit — so each
clause carries its own remedy: the wedge escape per line whose range holds the
commit (a `<line>` tag at or past the pull's merge point), after a re-run for
the 422 (the first and last of the three tests that measured the raw 422 in "A
file listing GitHub will not give at all is a capped listing's shortfall with
nothing read", above; mutation row `unread-listing-remedy-is-a-rerun`). That
escape is the act the t-c6r5 sentence above calls the harm, and it is offered
knowingly: whoever cuts the tag settles the commit's version impact on each line
by hand, because glyph never reads its files. What t-c6r5 rejected was the
escape handed down as the gate code — exit 3, blaming the message, over a
conclusion the cap had made uncertain; here it comes at 4, beside a walk that
says it is incomplete, as the one remedy left when no input glyph can read
supplies the files.

**Attribution is per commit and never per pull.** `GET /pulls/{N}/files` — one
call, the pull's net diff — was rejected twice over: a pull touching two
packages with a `^` in one and a `~` in the other would bump both lines by the
higher sigil, which discards exactly the per-commit typing §1 exists for; and
the net diff is not the sum of the commits (a change made and undone inside the
pull is absent from it), so it cannot even attribute the commits it would
replace. The version follows the commits, not the diff — the stance the single
line has always taken.

**Merge commits are attributed to nothing and their diff is never asked for.**
Merge commits are attributed to nothing and their diff is never asked for: under
the presets a skip pattern already drops them, and a merge commit some other
pattern claims is judged on its scope and sigil alone (rules 2–3), the same as
any commit whose diff touches no package — with a root package declared too, and
its refusal says it is a merge commit's (above).

**A file is asked about under both names of a rename.** A file is asked about
under both names of a rename (`git diff-tree --no-renames`; the API's
`previous_filename`), which is what rule 1's "a rename across two modules moves
both lines" needs — with detection on, the line the file left would never hear
of it.

**The walk is one walk.** Each package's range is `<its base>..HEAD`, its base
resolved exactly as §4 resolves the single line's — the highest parseable tag
carrying the package's prefix that HEAD contains (`walk.LatestVersionTag` per
prefix; a `curry/` tag never baselines `haiku`, mutation row
`packages-tag-of-one-line-baselines-another.patch`), else no tag and the whole
history. The walk runs once over the **union** of those ranges (the range from
the bases' common ancestor to `HEAD`, which contains the union), resolving each
merge point once, and the range question becomes *in which lines* a sha is
unreleased rather than a boolean (each line's own `base..HEAD` set, read from
local git, free); a listed commit **joins** package p's line when it is placed
on p **and** its governing on-branch commit (its landing site, else its pull's
merge point) is unreleased on p's line. N walks over overlapping ranges would
resolve the same pulls N times for the same answers, and were rejected on cost
alone.

**A commit the union holds and every line released is dropped, not refused.** A
commit the union holds that is released on every line — possible where the
common ancestor sits before both bases — is walked, because the union had to
contain it, and dropped with a notice. It is dropped before the walk judges its
message — its refusal of a message no pattern claims included; a commit GitHub
has not indexed is still read on §4's lag arm, whose drop is the API's shortfall
and no judgment — on the released branch and inside a pull alike, by the
governing identity of each sighting (`walk.judges`): at an identity every line
has released, a refusal could only name an escape every line has taken. #274
moved that refusal ahead of the partition the drop runs in, and the shape
regressed. Lines tagged on two merges of each other's branches — a criss-cross,
so the bases have two best common ancestors and the union starts at the one
`git merge-base --octopus` picks — walk the other, and a direct push there no
pattern claims went from v5.0.0's notice and exit 0 to exit 3 on `bump`, `notes`
and `release --dry-run`, plain and `--json`, and on `preview`. A squash-merged
pull's inner commit at such a merge point was refused by both (measured
2026-10-26 on 82aebc5 over a stand-in API, where the fix answers v5.0.0's output
byte for byte;
`TestSinceTagPackagesCommitReleasedOnEveryLineIsDroppedNotRefused` builds the
history, mutation row `packages-walk-refuses-a-commit-every-line-released`).

**A capped listing at a released merge point truncates only over an
unrepresented, unreleased commit.** The capped-listing arm asks the same
question, in which lines a sha is unreleased, of a pull GitHub listed at its 250
cap. What such a listing leaves unread is the pull's commits past the cap, and
each is unreleased only where its governing identity is: one the released branch
holds under no sha of its own is governed by the pull's merge point, so it is
unreleased on the lines whose range holds the merge point; one the branch holds
under its own sha is in the walk's log — counted there under that sha, or
standing aside for the pull — and is unreleased on the lines whose range holds
it. When some line's range holds the merge point — always on the single line —
the truncation is recorded at the expansion, unchanged. When none does, the
answer waits for the walk's close (`walk.closeCapped`), because whether another
expansion represented a commit that stood aside is known only then. With no
commit that stood aside for the pull left both unrepresented and unreleased on
some line, the listing is no truncation: the walk is complete, and one notice —
the pull, the cap, and that every line has released its merge point — replaces
the cap warning, whose "may be missing from the verdict" would be false
(`TestSinceTagPackagesCappedListingAtAReleasedMergePointIsNotAShortfall` builds
the row; mutation row
`packages-walk-refuses-a-capped-listing-at-a-released-merge-point`). Otherwise
it is one, recorded after those the expansions recorded, and release's refusal
names, per line whose range holds such a commit, a tag at or past that commit,
not the merge point every line has passed
(`TestSinceTagPackagesCappedListingAtAReleasedMergePointIsTruncatedOverACommitThatStoodAside`
builds the row; mutation row
`packages-walk-drops-a-commit-that-stood-aside-for-a-capped-listing-at-a-released-merge-point`).
A commit that stood aside and every line has released — a merge-merged pull's
own branch commits under a released merge commit, a rebase's copies — is behind
every line's tag and makes no truncation (the first of the two tests above
builds this row too; mutation row
`packages-walk-refuses-a-capped-listing-at-a-released-merge-point-over-a-commit-every-line-released`).
Before this the arm recorded every capped listing: on the criss-cross above,
with the held commit the squash of a pull listed at the cap, `release --dry-run`
exited 4 on "cut a tag at or past what the walk cannot read, merged pull
request #7's merge point" — no line named, and both lines' tags already past
that merge point — while `bump --since-tag` answered `haiku/v0.1.1` under the
cap warning (measured 2026-11-24 on 161efd9 and bc9d00a over a stand-in API;
`release --dry-run`'s exit 4 again 2026-11-29 on 12405d2). Rejected: keeping the
refusal and rewording it — what clears it is that the lines' tags share a common
ancestor past the merge point, which no "cut a tag at or past X" sentence
states, and glyph would refuse while knowing nothing unreleased is unread.
Rejected too: dropping the truncation at a released merge point unconditionally
— a commit of the range that stood aside for the pull and that the capped
listing did not return is counted by nothing, the pull having expanded, so the
release goes out short in silence (measured 2026-11-29 on 12405d2 over a
stand-in API, with the arm switched off there: exit 0 and `haiku/v0.1.1`, an
unreleased `^` commit on no line; the shape has not been observed on GitHub).

**A commit two pulls list is judged under each sighting's governing identity.**
A commit two pulls list is judged under each sighting's governing identity — a
squash-merged pull's inner commit under that pull's merge point, a landed commit
under its landing site whichever pull lists it — and one judged sighting refuses
it: the refusal names the escape of every judged sighting, never one at an
identity every line released (measured 2026-10-27 on 36b7c53: a commit the held
pull and two pending pulls list is refused naming both pending pulls' merge
points). The first cut judged it at its first sighting only: a stacked pull
listing again an unclaimed commit the held pull listed first met the "already
represented" arm, and the union walk answered 0 where v5.0.0, ba484da and the
line's own walk answered 3 (t-wjbs design-1, measured 2026-10-27;
`TestSinceTagPackagesStackedPullJudgesEachSighting` takes the two pulls in both
orders, mutation rows `packages-walk-skips-a-later-sighting-it-never-judged` and
`packages-walk-names-an-escape-every-line-passed`).

**A claimed commit two pulls list counts once, at its first sighting in walk
order.** The line a CLAIMED commit two pulls list joins, and the identity it is
counted under, is its first sighting in walk order; every later listing is the
stacked duplicate, counted once (the walk's "already represented" notice). For
squash-merged pulls that order is landing order — a squash commit is dated at
its merge — so the first sighting is where the content first reached the
released branch, and a first sighting at an identity every line released means
the content shipped under an earlier tag: a later pull listing it again adds
nothing to any line, and the partition drops it with its notice. A base pull
behind the union itself is no sighting, and §4's read-back reaches the same
answer ("A stacked pull lists what its base landed"). Ratified 2026-11-03
(t-ge91) over two alternatives. Counting it at every judged sighting counts
shipped content again: a stacked pull steps a line for a change the held pull's
tag already carries (measured the same day with that mutation on the reviewer's
pk-dev3b fixture, the held pull walked first: haiku/v0.1.1 for an inner fix
released as haiku/v0.1.0, where the rule answers no release). Ordering the two
identities by ancestry (`merge-base --is-ancestor`) puts a second order inside a
walk that is otherwise commit-date order, and falls back to that order wherever
the identities are not ancestors of each other — the criss-cross's held commit
and a side branch's merge point are not
(`TestSinceTagPackagesStackedPullCountsAClaimedCommitOnce` takes both orders,
mutation row `packages-walk-counts-a-claimed-commit-at-every-sighting`).

**The whole-history cap's remedy baselines an untagged package and names its
price.** The whole-history cap applies to the union walk as it does today, and
its remedy gains a package form the error names: a package with no tag of its
own — the common case of a package added to an old repository — is baselined by
cutting the tag the refusal names **at the commit before its first change**
(README "Packages": `<prefix>v0.0.0` on a free line, `<prefix>vN.0.0` on a
locked one), a tag that says "nothing of this line was released before here".
The warning under the cap says first that the walk proceeds without a tag, then
the remedy, and the remedy **names its price**: a baseline is a release like any
other and takes its number, so the line's first release steps from it —
`pubsub/v2.1.0` after a `pubsub/v2.0.0` baseline and a `^`, where the
unbaselined line's first release is `pubsub/v2.0.0` itself (t-ngac, measured
2026-11-04 on 2f9428a: `git tag pubsub/v2.0.0 $DECL` as the warning said, then
`pubsub/v2.1.0`; `TestSinceTagPackagesUntaggedLineWalksTheWholeHistory`,
mutation row `packages-baseline-remedy-hides-its-cost`). Kept, and priced, over
two alternatives: a baseline-only tag shape (`pubsub/v2.0.0-baseline`, or a
`below:`-like marker) is machinery for a skipped number, and a candidate tag is
a question, never an answer (above) — it could not be a floor; and a per-line
cap exception on an untagged line walks what the cap exists to refuse.

**The baseline remedy is named only for a line that has a commit to cut it at.**
The remedy is named **only for a line that has a commit to cut it at**: the walk
asks git for the line's first change over its own files (its path with every
nested package excluded, rule 1's ownership; `walk.baselineOn`,
`gitsource.Checkout.FirstChange`), and a line whose first change is a root
commit — the two lines of a since-deleted packages harness, both added by its
root commit — gets the single line's sentence, since "the commit before that line's first change"
named a commit that does not exist (t-vc5w, measured 2026-11-04;
`TestSinceTagPackagesRootFirstChangeNamesNoBaseline`; mutation row
`packages-baseline-named-at-a-root-first-change`). Saying "at the root commit
itself" was rejected: a baseline there releases the root commit's own changes to
the line as the baseline, which is not "nothing of this line was released before
here".

**A line whose first change the clone cannot read gets neither the baseline nor
the single line's sentence.** A
line whose first change the clone cannot read gets neither sentence: within a
shallow clone the oldest commit touching a path the boundary's tree holds is the
boundary itself, whose whole tree git reads as its diff ("Where the files come
from"), so `FirstChange` answers it as `DiffTreeFiles` does — unreadable,
`IsShallowBoundary` — and the warning says no baseline can be named for the line
because its first change lies at or past the boundary, where the first cut read
the boundary as a parentless root and said the single line's sentence (measured
2026-11-08; `TestFirstChangeAtAShallowBoundaryIsUnreadable`,
`TestSinceTagPackagesBaselinePastAShallowBoundaryIsNotNamed`; mutation rows
`gitsource-first-change-reads-a-shallow-boundary-as-a-root`,
`packages-baseline-fails-at-a-shallow-boundary`).

**A line's own files are glyph's construction, not only git's reading of a
pathspec.** The line's own files are pinned as glyph's construction, not only as
git's reading of a pathspec: a nested package is not its parent's first change,
the path is read from the top level whatever the working directory, the root
package is the tree minus every other package, and a line no commit touches has
no baseline — four decisions a mutation left green until the review of #361
(`TestLinePathspec`,
`TestSinceTagPackagesNestedPackageIsNotItsParentsFirstChange`,
`TestSinceTagPackagesBaselineReadsThePathFromTheTopLevel`,
`TestSinceTagPackagesRootPackageExcludesTheOtherLines`,
`TestSinceTagPackagesLineNoCommitTouchesHasNoBaseline`; mutation rows
`packages-baseline-counts-a-nested-package-as-its-parents-first-change`,
`packages-baseline-reads-the-path-from-the-working-directory`,
`packages-baseline-root-package-owns-every-line`,
`packages-baseline-named-for-a-line-no-commit-touches`).

**Past the cap, the refusal names an escape for every untagged line.** Past the
cap the refusal's escape is built from the same answer as the baseline
remedy (`walk.Escape`):
`preview`, which has no `--since-tag`, says "cut the tag named above" where a
baseline was named, and for a line no baseline can precede names the line's own
first release cut by hand — the one floor left for it, a release like any other.
"Cut the tag named above" alone dangled over a root-declared line, and on a pull
touching a baselined line beside one, cutting the baseline as told cleared
nothing: the re-run refused again, for the root line, naming nothing (measured
2026-11-08; `TestPreviewPackagesCapRefusalNamesAnEscapeForEveryUntaggedLine`,
which follows the advice and re-runs, and
`TestPreviewPackagesCapRefusalNamesPreviewsOwnRemedy`; mutation rows
`preview-cap-escape-names-a-tag-nobody-named`,
`preview-cap-escape-names-an-empty-hand-release`,
`preview-cap-escape-sends-a-locked-line-to-the-free-line`).

**Only the untagged arm is capped, and the tagged arm's missing cap is a
decision.** (t-n5tw R3) The one other bounded read is the PR side's read-back
window, which serves no release either and shares the arm's bound (§4, "Past
`walkCap` commits the PR side reads nothing back and warns once; under it, at
most 200 lookups and one listing per pull that resolves"). A tagged range is the
unreleased work a release exists to read, so it is walked whatever its length,
and so is the read-back behind its base. That holds for the single line's range
(measured 2026-09-29 on a stand-in API: 300 commits past the tag, 300 lookups,
exit 0) and for the union's, whose length is the **oldest** base's range. So one
line whose last tag is old prices every bare walk, and every `release`, by
everything behind that tag: a lookup per merge point, a listing per resolved
pull, and under packages a file read per squash-arm inner commit placed by its
files — about two requests per commit where the commits are squash-merged pulls
and the run holds no token, and about five per hundred commits where it holds
one (21 for dotfiles' 390; §4, "The walk reads ahead"), the file reads apart.
Measured the same day: on the stand-in API a line tagged 251 commits back took a
bare `bump --since-tag` to 251 lookups for one commit on any line, and
google-cloud-go's union over the lines a 2026-09-13 survey declared started at
one line's `auth/oauth2adapt/v0.2.8`, cut 2025-03-20 — 1,843 commits to main as
it stood on 2026-09-13 (`git rev-list --count`, re-run 2026-09-29; 1,888 to main
as of 2026-09-29), 1,797 of them pull-shaped, some 3,600 requests by that
structure before any file read (an estimate).

A cap there refuses releases with no honest remedy, because a tagged line's base
moves only by releasing it. The saving on offer — skipping a pull whose landed
diff misses a line — is closed twice over: the net diff is not the sum of the
commits (the pull-level attribution rejected above), and rule 2 lets a
shared-only inner commit's scope name a line its diff never touches, so no local
prefilter can prove a pull quiet. So the price is named, not capped. Past the
token's hourly budget the walk exits 4 on the rate limit, retried and then
surfaced (`github.retryable`), never answered short. A tag that names a line
walks that line's range alone (1 lookup for the fresh line beside the 251,
measured the same day), and `preview` resolves over the touched lines only
(t-60dc, below).

**dotfiles' tagged walk reached the rate limit on 2026-12-27.** Measured
2026-09-29, it was the fleet's longest tagged walk: 192 commits past v0.2.0
(cut 2026-07-20) — 192 lookups, its 4
dependabot commits among them (§4, "The author excludes a message, never a merge
point"), plus up to 148 listings for its pull-shaped subjects and 4 for the
dependabot commits, about 345 requests per release run (an estimate from local
git, recounted 2026-11-15 from the same figures). That job runs on
`github.token`, and every preview on a dotfiles pull walks the same range for
its pending side, all against the repository's 1,000 requests an hour (the
`GITHUB_TOKEN` limit GitHub documents): about three verdict runs in one hour
reach it. When that was measured the limit had not been hit — dotfiles' last
eight release runs and six preview runs were green, and canon's latest failed
release (run 36527828384) was a 403 on a `PATCH`, not the rate limit — and the
range was growing, 37 commits in the 30 days before. On 2026-12-27 the range
was 390 commits, one walk took 715 requests (measured), and dotfiles' workflows
reached the limit. The walk reads ahead for that cost: 21 requests over the
same range (§4, "The walk reads ahead"). A line whose draft is never published
adds every commit to every walk,
which is t-354v's untagged-arm cost, delayed; the remedy is publishing.
glyph-monorepo-livefire's union is 23 of its 42 commits.

**No new flag: a tag names a line.** No new flag: `--since-tag=TAG` and
`below:TAG` keep their meanings and gain one reading — **a tag names a line.** A
prefixed TAG selects that package alone (the verdict, the notes and the draft
are that line's, and the other lines are not converged), which is what tag-time
note rendering needs (`goreleaser.yml` already runs
`notes --since-tag=below:TAG` from the tagged commit). A bare `--since-tag`
walks every line; a tag on a line no `[[packages]]` entry declares —
`fish/v1.0.0`, or a bare `v1.0.0` with no root package — is usage (exit 2),
never a walk of some other line; a tag that is not version-shaped on any line
names no line, so every line walks from it and steps from its own highest tag,
as the single line does.

**Version-shaped is `parseBaseVersion`'s question, the one `below:` asks of its
bound.** **Version-shaped** is `parseBaseVersion`'s question, the one `below:`
has always asked of its bound: a release candidate or a build-metadata tag on a
declared line (`haiku/v3.0.0-rc.1`) names that line, and the line steps from its
highest *plain* tag — a candidate is a question, never an answer (t-s5n4) —
exactly as the single line falls back for a tag that names no base. The first
cut asked the plain form `ParseVersion`'s question instead, so
`haiku/v3.0.0-rc.1` was "not a version on any line": every line of the live-fire
harness walked `haiku/v3.0.0-rc.1..HEAD`, each sibling re-folding what it had
released and stepping past its own highest tag with nothing on stderr — the
accident the per-line base exists to prevent, reached through the flag — and
`fish/v1.0.0-rc.1` died in git at exit 4 instead of at the usage guard (t-gt9n,
measured 2026-09-11; mutation row `packages-candidate-tag-walks-every-line`).

**Under packages `--current` needs one line selected, `--pr` on `bump` and
`notes` is refused, and `--range` answers per line.** `--current` is accepted
only when one line is selected, refused at exit 2 otherwise: with two lines it
would name a version for a verdict that has two. `--pr` on `bump` and `notes` is
refused under packages for the reason the lint paragraph gives — a pull's
listing carries messages and no files — and `--range` answers per line from
local git, every commit unreleased on every line (a `--range` fold names no
release base) and each line stepping from its own highest tag.

**The fold, the step, the exit: `bump.Fold` runs once per package.** `bump.Fold`
runs once per package over the commits that joined that package's line, so §3 is
unchanged per line: max-fold, `%` promotes that line, the 0.x rule reads that
line's current version, and a commit no pattern claims still refuses the whole
walk (it is refused before attribution, so a wrong grammar cannot be hidden by a
wrong tree; its row joins attribution's in one refusal, over `--range` in range
order and over the walk ahead of them — rule 3).

**An unclaimed commit's refusal names the escape per line.** The refusal of a
commit no pattern claims names the escape per line, as rule 3's does. Such a
commit wedges every line whose range holds it, so what clears it is a tag on
each of those lines at or past its governing identity —
`a haiku/ tag at or past X / a curry/ tag at or past X`, or
`--since-tag=<prefix>vX.Y.Z`. The single line's "cut a release tag there"
cleared no line: a bare tag is no line's, and one line's tag left the other
wedged (measured 2026-10-26 on 82aebc5 for a direct push and a squash-merged
pull's inner commit, and on v5.0.0 for the inner commit — v5.0.0 refused the
direct push with the fold's authoring wording, the escape having reached direct
pushes with #274; t-wjbs design-2, measured 2026-10-27;
`TestSinceTagPackagesUnclaimedNamesTheEscapePerLine` cuts each tag in turn,
mutation row `packages-walk-refusal-names-one-tag-for-every-line`).

**The published floor is per prefix.**

**Exit `1` (no release) is answered only when every line folds to none.** One
line moving is a release, unless the branch has moved on and the draft is a
newer commit's run's to write (§4, "A run whose commit a draft has already
passed writes nothing, and ends at 1" and the decision after it). No new integer:
the exit-code contract is frozen (§5), and every mixed outcome is legible in the
machine verdict.

**The machine verdict gains a per-line `packages` array; scalars stay
single-line.** The machine verdict gains a per-line `packages` array (each
command's `--help` states its row) while the scalar `current` / `level` / `next`
/ `action` stay what they are for the single line — every verdict that names the
next version spells it `next`, release's beside `tag`, the tag its draft
carries, and a none verdict names none (mutation rows
`release-bare-line-names-next-only-as-tag.patch` and
`release-none-verdict-names-a-next-version.patch`).

**Declared packages leave `current` / `level` / `action` empty, `next` and
release's `tag` / `body` / `url` absent.** When packages are declared `current`
/ `level` / `action` are **empty** and `next` (and release's `tag` / `body` /
`url`) is **absent** — a repository with packages has no one line for them to
describe, and a consumer that reads only the scalars is exactly the consumer
that must not act (mutation rows
`packages-scalar-verdict-describes-one-line.patch` and, for release,
`release-packages-scalar-verdict-describes-one-line.patch`).

**Under packages the top-level `commits` lists every participating commit;
`notes`' verdict carries its `sections` per package, the top-level `sections`
empty.** With packages declared, the top-level `commits` lists
every **participating** commit — a shared-only `=` among them, in no line but
read — and `notes`' verdict mirrors the shape: `packages: [{path, sections}]`
with the top-level `sections` empty.

**On stdout, `bump` prints a tag per moving line and `notes` a body per line.**
On stdout, `bump` prints the next **tag** of every line that moves, one per line
in config order (`haiku/v0.2.0` — the prefix is what a tag step needs, and the
single line's bare `vX.Y.Z` is the root package's spelling of the same thing);
`notes` prints one line's body bare when the walk covers one line and, over
several, each body under a `# <path>` heading, the sections nested below it.

**Participating means one set, wherever the word stands.** (t-rrw0, t-mfny;
ratified 2026-09-29) A commit *participates* when the fold reads it: not an
`exclude_authors` author, matched, not claimed by a skip pattern — exactly the
rows `bump.Fold` returns, on the single line and under packages alike. Under the
presets that leaves out the bots and the merge commits. A `fixup!`, `squash!` or
`amend!` is not left out but refused (§2: an unlandable claim reads as
unmatched, and an unmatched message refuses the fold wherever one runs), so no
count ever holds one. A commit *joins* package p's line when it is placed on p
and unreleased on p's line (above), and it *participates in* p's line when it
does both: it participates, and it joins. So a shared-only `=` participates, in
no line; an `exclude_authors` commit joins the lines its files touch — which is
how it reaches their notes — and participates in none; and `packages[].commits`
is the commits participating in that line, the top-level `commits` every
participating commit, each once.

The definition had to be written down because the word had come to name three
sets. The sentence above said the top-level `commits` list every commit that
"participates on any line" of a set holding the shared-only `=` rule 3 said
"participates nowhere", and the counts printed beside the word followed three
readings.

**Every sentence that counts participating commits counts the one set, each sha
once.** `bump`'s and `release`'s no-release reasons and the single line's
preview footer always did.

**Preview's footer under packages counts the rows of the one fold.** Under
packages both preview bodies, that of a pull touching no line and the per-line
one, are handed the count now (`preview.Input.Participating`, the rows of the
one fold of the whole listing; mutation rows
`preview-packages-counts-the-raw-listing`,
`preview-footer-counts-the-tables-distinct-subjects`), and say what follows from
it (Preview, below). The preview's footer under packages did not count the one
set, on either body — measured on b42ca92, each listing previewed on a single
line too (`TestPreviewPackagesCountsWhatTheFoldReads`): the body of a pull
touching no line counted the raw listing, 3 for a pull of a shared `=`, a bot
and a merge commit where the single line says 1. The per-line footer counted
each table's distinct sigil-and-subject pairs, 2 for a pull the single line
counts 4, under a haiku table of three rows — two commits sharing a subject were
one (a row carries no sha; t-rrw0 (1)), and the shared `=` was in no table.

**`notes` counts its no-release reason by asking the fold over the listing.**
`notes` renders excluded authors, so it has no fold of its own to count. `notes`
asks the fold over the listing, one computation (`participating`,
`internal/cli/range.go`), the three conditions never restated: a second copy
would be free to drift from the rows `bump` publishes (mutation rows
`notes-reason-counts-the-raw-listing`,
`notes-packages-reason-counts-the-raw-walk`). The reason is prose:
`goreleaser.yml` branches on `notes`' exit code and reads no reason.

`notes`' no-release reason did not count the one set either: "N commit(s)
participate" in `bump`'s words, over the listing `notes` was handed. Measured on
b42ca92 (`TestNotesNoReleaseCountsParticipatingCommits` and, for the packages
case, `TestNotesPackagesNoReleaseCountsParticipatingCommits`, which ask `bump`
over the same input and hold `notes` to its answer): over one single-line range
of two `=`, a bot and a merge commit, `bump` said 2 and `notes` 4; beside a
message no pattern claims, `notes` said 2 of a range the fold refuses at 3 —
that case is now the range's refusal, `notes` refusing it at 3 beside `bump`
(rule 3), so the test no longer holds it; over a `--since-tag` walk of one `=`
and a bot, 2 where `bump` says 1; and under packages 4 where `bump`'s top-level
`commits` lists 1.

**The walk's `pulls[].commits` is not a count of participating commits.** The
walk's `pulls[].commits` was never meant as one: it is how many of a pull's
listed commits the walk took in, bots and skipped merge commits included (§4;
measured 2026-10-05 with `release --dry-run --json`, a squash-merged pull
listing one `~`, a bot and a merge commit reports `"commits":3` beside the one
row of the verdict's `commits`).

**Drafts, one per line: convergence runs `draftplan` once per package.**
Convergence runs `draftplan` once per package over the drafts carrying that
package's prefix, so the founding invariants hold per line: never a second draft
on a line, retagged in place, everything glyph did not manage untouched.

**A line's `draft_on_none` placeholder is `<path>/Unreleased`.** The placeholder
`draft_on_none` maintains becomes `<path>/Unreleased` — still not house-shaped,
still publishable into nothing that wedges a floor.

**Under packages a bare `vX.Y.Z` draft is residue, deleted, unless a root
package or root-level `vN` claims it.** Two drafts glyph *did* write are claimed
and converged away, on the precedent of the placeholder being claimed with the
flag off: a bare `vX.Y.Z` draft in a repository that declares packages but no
root package is the single line's residue and is deleted on the first packages
run — by a run whose tag selects one line too, since the residue is no line's
and no line's selection protects it (mutation row
`release-packages-selecting-tag-spares-the-residue.patch`). With a root package
declared the bare draft is that package's draft and simply converges (mutation
row `release-packages-residue-claimed-beside-a-root-package.patch`), and a
declared root-level `vN` keeps its own major's bare drafts, the residue line
being the bare free line
(`release-packages-residue-claims-a-declared-majors-drafts.patch`).

**`release --dry-run` names the residue; a real run's notice waits for the
`DELETE`.** A hand region the residue carried goes with it, and the migration is
the one moment to move that prose, so `release --dry-run` is how to learn it in
time: its notice names the residue and says it would be deleted, and a real
run's speaks only once the `DELETE` went. The first cut printed one notice at
plan time, above the dry-run fork, so a dry run that wrote nothing and a run
that died at an upsert with the residue untouched both said the draft "is
deleted" (t-xz1z; `TestReleasePackagesBareResidueNoticeWaitsForTheDelete`,
mutation row `release-packages-residue-notice-speaks-before-the-delete.patch`).

**Every line's upsert lands before any draft is deleted.** The write order is
§4's write-first, extended: every line's upsert lands before any draft is
deleted, so a write that fails on the second line leaves the first line's notes
standing and exits 4 — the next run heals it.

**A none line's failed residual delete fails the run; a stray's warns.** The
deletes after the upserts are of two kinds, and §4's two severities go with them
per line. A line that folds to none with `draft_on_none` off has one action,
deleting its residual drafts, so a delete that will not go fails the run (4)
exactly as the single line's none verdict does, whatever its siblings wrote; the
strays beside a draft a line wrote are bookkeeping after that write and stay a
warning. The bare residue is a stray when any line wrote a draft and the whole
action when none did (mutation row
`release-packages-residue-absorbed-when-no-line-drafts.patch`). The first cut
sent every delete through the lenient pass as soon as one line had written, so
the same line, verdict and failing `DELETE` exited 4 when every line was none
and 0 beside a moving sibling, the verdict reporting `delete` over a draft still
standing (t-xz1z; `TestReleasePackagesNoneDeleteFailureStillFailsLoud` fails on
that source, and mutation row
`release-packages-none-lines-absorb-a-failed-delete-too.patch` restores it).

**A failed residual is answered only once every other delete has been tried.** A
residual that will not go is answered only once every other delete has been
tried — another line's residual, the strays, the bare residue: one line's failed
action is no reason to leave another line's undone or a stray standing unwarned
(`TestReleasePackagesFailedResidualStrandsNoOtherDelete`; mutation row
`release-packages-failed-residual-strands-the-other-deletes.patch`). Returning
at the failure was tried and rejected for exactly that: beside a moving line it
deleted neither that line's stray nor the residue, both of which the first cut
deleted (measured 2026-10-04 with the `DELETE` of curry's residual answered 422
— returning sent `PATCH 53, DELETE 51` and exited 4, the first cut
`PATCH 53, DELETE 52, DELETE 51, DELETE 61` and 0, the run now
`PATCH 53, DELETE 51, DELETE 52, DELETE 61` and 4).

**Residual drafts go before the strays.** The residuals still go before the
strays, write-first one step on: they are the verdict of the lines that fold to
none and the strays are bookkeeping, so a run that an interrupt cuts short — an
interrupt is never absorbed — has spent itself on the verdict first (the test
named under "A failed residual is answered only once every other delete has been
tried", above, holds this order too; mutation row
`release-packages-strays-go-before-the-residuals.patch`).

**The bare line tries every residual; its maintained none gives the packages
none reason.** The bare line is one line of the same loop since U15 (t-radc), so
its own second residual is tried too: its separate path returned at the first
failure (measured 2026-10-13 on dfc1740 with `DELETE 11` answered 422:
`DELETE 11`, exit 4, draft 12 left standing; now `DELETE 11, DELETE 12`, exit 4,
the second named — `TestReleaseNoneTriesEveryResidual`). With it the bare line
took the rest of the packages rule: a maintained none's `reason`
(`draft_on_none`) is the none reason that `bump` and every packages line already
give, not its oldest `=` commit.

**`--footer-file` appends to every draft; no per-package footer.**
`--footer-file` appends to every draft (one install block per repository is what
every caller passes today; a per-package footer is a knob nobody has asked for
and is recorded here so its absence is a decision).

**The compare link is per line, from the line's own base tag.** The compare link
(§4) is per line the same way: each line's draft, and each line's body under
`notes --since-tag`, links `compare/<that line's base tag>...<end>` (the draft's
target; HEAD under `notes`) — the tag the line's own range starts from
(`haiku/v0.1.0`), never the union's merge base and never a sibling's tag — and a
line whose walk has no tag base, or whose placeholder has no notes, carries
none, as no line does under a `--target` that is no full sha (§4;
`TestReleasePackagesCompareLinkPerLine`, `TestNotesPackagesCompareLinkPerLine`,
`TestPackagesCompareLinkNeedsATagBase`; mutation row
`compare-link-cites-another-lines-base`). A typed `--since-tag` that names no
line is every line's walk base, so it is every line's link base exactly when it
is a tag.

**A line's compare link is its range, not its attribution.** The compare link is
the line's range, not its attribution: GitHub's compare filters by no path, so
`curry/v1.1.0...<target>` lists every commit and file between the two points
(measured 2026-09-29 on glyph-monorepo-livefire by the t-v7f7 ruling: 23
commits, 42 files across the lines), which is exactly what `<base>..HEAD` is before
attribution partitions it, and the shape google-cloud-go publishes for every
package release (`compare/bigtable/v1.57.0...bigtable/v1.58.0`, 6 of 6 sampled
the same day). A prefixed ref resolves, a nested line's too:
`travel/onsen/v2.0.0...<sha>` answered 200 over the API and on the web (the
ruling's review, 2026-09-29). No link under packages was the alternative, and
nothing argues for a line's draft being the one glyph body without its range's
address.

**`checkReleaseBody` sizes each draft on its own.**

**`target` stays filled under packages, present exactly when a draft is
upserted.** Of the scalars that describe a draft — `tag`, `target`, `body`,
`url` — `target` is the one packages leave filled (one checkout, one HEAD, every
line's draft points at it), and it keeps the single line's rule rather than
acquiring one of its own: it is present exactly when a draft is upserted (on a
dry run, would be), a line's `<path>/Unreleased` placeholder included, and
absent when no line has a draft to write, as the single line's none verdict
without the placeholder carries none. The gate is the draft count, never the
moving-line count: `draft_on_none`'s placeholders are drafts, and they point at
the target too (mutation rows `release-packages-target-without-a-draft.patch`
and `release-packages-placeholder-loses-its-target.patch`). Absent is also the
fail-safe answer the scalars give: a consumer written for the single line that
reads `.target` alone must not act on a run that drafts nothing. The first cut
resolved `target` above that question and reported a sha no draft would ever
point at, beside a `packages[]` in which no line carried a tag (t-xz1z; measured
2026-09-29 on an all-none fixture, the real run and the dry run, where
`TestReleasePackagesAllNoneExitsOne` fails on that source, and on a selected
line folding to none, `release --dry-run --json --since-tag=curry/v0.1.0` over a
haiku-only `^`). No workflow or script in the fleet reads `.target` (the 55
local clones, the hub and glyph's own reusables grepped the same day), so
dropping it moved no consumer.

**GitHub's Latest badge lands on whichever line was published last.**
GitHub's **Latest** badge is one per repository and is assigned when a human
*publishes*, by creation date unless the publisher says otherwise; glyph writes
drafts, which cannot be latest, so it never sets `make_latest` and the badge
lands on whichever line was published last — the shape google-cloud-go's
releases page has lived with for years. Not a knob. **Measured** 2026-09-10 on
glyph-monorepo-livefire: `releases/latest` was 404 with two drafts standing,
`haiku/v0.1.0` after haiku was published, `curry/v0.0.1` after curry was — the
last publish, whichever line.

**A tag that selects one line converges that line alone.** The other lines'
drafts are not that run's to touch (goreleaser's tag-time run must not rewrite a
sibling's draft from a range it did not ask about).

**The walk base reads the checkout's tags, the floor the releases listing.** The
walk base is asked of the **checkout's** tags and the published floor of the
releases listing, so a release run on a checkout that has not fetched a sibling
line's freshly published tag refuses at the floor (exit 4, measured) rather than
re-drafting a version that is already out — the same fail-loud the single line
has, and the reason `release.yml` checks out with tags.

**Preview renders one verdict per package the pull's commits are attributed
to.** `preview --pr` renders one verdict per package the pull's commits are
attributed to, in config order, each with that line's current version and next;
a package the pull does not touch is not mentioned, and a pull whose commits
carry nothing (`=` everywhere, or shared-only `=`) says it moves nothing, as
today. `pr-verdict.yml` renders what the binary hands it; its one packages
change is `breaking` (below).

**Preview reads a pull commit's files from `GET /commits/{sha}`.** The pull's
commits exist on its branch only, so their files come from `GET /commits/{sha}`
— one request per commit placed by its files, the squash arm's price paid before
the merge.

**Preview refuses every commit attribution refuses, in one refusal.** A commit
attribution refuses is refused in preview at exit 3, the same lint-class answer
the walk will give once it is merged, while the branch can still be fixed —
every such commit of the pull in one refusal, as the walk and the pull's
commit-lint name them, and one already found outranks a later failure to read
the rest, which the warning beside it calls the rest of the pull's listing — the
walk's `Outranks` rule in preview's own noun, where the walk says the rest of
the range. The first cut stopped at the first, so an author fixed one commit per
push (`TestPreviewPackagesRefusesEveryAttributionRefusalAtOnce`; mutation rows
`preview-hands-down-the-first-attribution-refusal`,
`preview-attribution-refusal-hides-behind-a-later-failure`).

**Preview places each commit by the walk's own placement.** Each commit is
placed by the walk's own placement (`walk.PlaceByFiles`): one reader of its
listing, one withholding rule, and one sentence each for an unread listing and a
withheld refusal (`TestWalkAndPreviewWarnAnUnreadListingInOneSentence`).

**A pull commit's short file listing withholds its refusal and adds a PR-side
INCOMPLETE caveat.** Over a listing GitHub truncated, or one a 422 cut short
(above), the refusal is withheld exactly as the walk withholds it, the commit is
attributed to no line, and the body carries a PR-side INCOMPLETE caveat beside
the pending one — a line a commit touches in files GitHub did not list may be
missing from every figure, and this comment is read by someone who never opens
the log (`preview.Input.PRShort`). The caveat's own sentence names no cause,
because the shortfall it quotes does: it said "only past the cap" of a 422 until
t-esm5.

**With no line touched, the INCOMPLETE caveat makes a floor of "moves
nothing".** When no line is touched, the "moves nothing" sentence claims no
declared package only in the files GitHub listed, and the caveat makes a floor
of that sentence rather than of figures the body does not carry.

**With no line touched, preview's "moves nothing" sentence carries no count.**
The sentence reads "no commit participating in it touches a declared package".
It read "its N commit(s) touch no declared package" with N the raw listing —
said, then, of a skipped merge commit whose diff nothing reads — and with the
participating count in N's place it would read "its 1 commit(s)" in a pull of
three and "its 0 commit(s)" in a pull of two, a count that reads as a miscount
of the pull. The count is the footer's alone (`preview.RenderNoLine`, the body
moved beside the others so its prose is unit-tested with theirs;
`TestRenderNoLine`, mutation row
`preview-moves-nothing-counts-the-pulls-commits`).

**Under touched lines the PR-side caveat floors "moves nothing" when every
headline does, and qualifies each headline when one names no version.** Under
touched lines the PR-side caveat makes the same floor of "moves nothing" when
every headline moves nothing, on a full checkout or a shallow one, and qualifies
what each headline says when one names no version: a line with no release tag
that moves nothing ("there is no version to move"), or one with none within a
shallow checkout's reach (below). It said "may be missing from the figures
above" under those headlines (measured 2026-11-09, a pull commit whose
listing GitHub answered 422 for;
`TestRenderPackagesPRShortNamesNoFigureNoHeadlineCarries`,
`TestPreviewPRCaveatOnAFullCheckoutNamesNoFigure`; mutation rows
`preview-pr-caveat-points-at-figures-no-line-moves`,
`preview-pr-caveat-points-at-a-version-an-untagged-line-lacks`).

**Preview's pending side is one walk over the touched lines' range alone.** The
pending side is the one walk, run when any touched line has a release tag (the
release-floor guard per line), and its RANGE is resolved over the TOUCHED lines
alone — attribution still runs over every declared line, because a nested
package must keep taking its files out of its parent, but a line the pull does
not touch never decides how far back the walk reaches. Resolved over every
declared line instead, one line with no tag took the union to the whole history:
past the cap that refused the whole command for a pull touching only released
lines, and under it one API round-trip per commit of the history for a line
nobody asked about (t-60dc, measured 2026-09-15 — exit 4 for a haiku-only pull
in a 211-commit fixture, and 9 round-trips where the touched line's own range
held 1).

**An untagged touched line reports its PR verdict alone only when unwalked.** A
touched line with no tag reports its PR verdict alone **only when its pending
side was not walked**; when a tagged sibling in the same pull takes the walk to
the whole history, that line's pending IS computed, and the body then reports it
exactly as the machine verdict does. The earlier rule here said the untagged
line always reports its PR verdict alone, and that was wrong in the one case it
mattered: the same run answered `curry/v0.0.1` in prose and `v0.1.0` in
`packages[]`, and `bump` on the same checkout answers `curry/v0.1.0` — preview
predicts the walk, so the prose is the half that has to move. "No tag" and
"pending uncomputed" are therefore two states, not one flag — and the headline
reads the first, the footer the second.

**A line with no tag names every version as its first release.** A line with no
tag names every version as its **first release**
(`the first release here would be **travel/v0.1.0**`), walked or not, with the
tagged arms' level clauses (`… (a **minor** bump is already pending)`); its null
floor is never spelled as a tag. Routed through the tagged arms because its
pending side was walked, such a line drew "the next release
becomes **travel/v0.0.0 → travel/v0.1.0**", a tag nobody cut (t-1n1s, measured
2026-11-04 by `preview --pr` on a since-deleted packages harness, camp tagged and travel
not; `preview.untaggedHeadline`, `TestHeadlineUntaggedLineNamesItsFirstRelease`,
mutation row `preview-untagged-line-spells-its-null-floor-as-a-tag`).

**The preview footer's untagged sentence agrees in number.** The footer's
untagged sentence agrees in number —
`haiku and curry have no release tag … for them` — where one sentence joined
with " and " read "haiku and curry has … for it" (t-c2a9, the same measurement
as the first-release headline's; mutation row
`preview-footer-disagrees-in-number`).

**Preview's floor guard asks if the checkout is shallow before concluding no
tag.** The floor guard reads whether the checkout is **shallow** before it
concludes no tag exists: a `--depth 1` clone holds the tags its depth reached
and no other, so on a shallow checkout with no tag within reach the walk is
still skipped — the verdict stays the PR side's, the exit code 0 — but stderr
says the walk's own shallow sentence (`walk.ShallowWarning`, one home) and the
body carries the walk's shallow clause where a walked shallow checkout puts it,
its headline and footer saying the clone's reach rather than the base branch.
Before that read the guard said "The base branch holds no v* release tag yet" of
a repository that has v0.1.0 (t-txed, measured 2026-11-04 at 2f9428a;
`TestPreviewOnAShallowCheckoutDoesNotAssertNoTag`, mutation row
`preview-floor-guard-asserts-no-tag-on-a-shallow-checkout`).

**On a shallow checkout an untagged headline names no version, its caveat no
figure.** On a shallow checkout an untagged headline names **no version**, walk
skipped or run: a line with no release tag within the reach may have one past
it, and every version an untagged headline could name steps from the null floor
that tag refutes — "the first release here would be **curry/v0.0.1**" where
`curry/v0.1.0` lay past a `--depth 3` clone's reach that held haiku's tag, so
the walk ran (measured 2026-11-08; the first cut named the figure "if no release
tag lies past this shallow checkout's reach", a condition the clone cannot
check). The sentence keeps the levels — "raises **patch**", "(a **minor** bump
is already pending)" — and says why the release it lands in cannot be named
(`preview.shallowHeadline`); the caveat under it qualifies "what the headline
says" rather than a figure it does not carry, which it pointed at under "moves
nothing", and so does the PR side's caveat when a pull commit's file listing
came back short, which said "the figures above" there (measured 2026-11-09); and
the footer says the clone's reach of a walked untagged line too
(`TestPreviewOnAShallowCheckoutSpeaksPerLine`,
`TestPreviewOnAShallowCheckoutNamesNoFigure`,
`TestPreviewOnAShallowCheckoutPRCaveatNamesNoFigure`,
`TestRenderShallowFloorGuard`, `TestRenderShallowWalkedLine`,
`TestRenderPackagesPRShort`; mutation rows
`preview-shallow-line-names-a-first-release`,
`preview-walked-shallow-line-is-called-untagged`,
`preview-shallow-caveat-qualifies-a-figure-nobody-named`,
`preview-pr-caveat-qualifies-a-figure-nobody-named`).

**On a shallow checkout preview's machine verdict is unchanged; the prose claims
less.** `untagged` reports what the checkout holds, and `next` what the PR side
stepped from the null floor — the prose claims less than the machine verdict,
never something else.

**An untagged packages line's absence is said of the line.** A packages line's
absence is said of the **line**: "this line has no release tag yet", never "the
base branch holds no release tag yet", which the same comment's footer refuted
two paragraphs below by naming a sibling's tag on that branch (measured
2026-11-08; `TestPreviewPackagesUntaggedLineSpeaksOfTheLine`, mutation row
`preview-untagged-line-denies-the-base-branch-a-tag`); the bare line keeps the
base-branch sentence, which is the fact there.

**Preview's packages body is the single line's sentences, per line.** The body
is the single line's sentences per line: the marker, one headline per touched
line led by the line's name with versions spelled as tags
(`haiku/v0.1.0 → haiku/v0.2.0`, so two lines can never be confused), one commit
table per line (a commit moving two lines sits in both), the notes preview under
the notes' own `# <path>` headings, and the incomplete-walk warning once — one
walk read every line.

**Preview's footer counts each participating commit once, and those on no
line.** The footer counts every participating commit once ("Under packages the
top-level `commits` lists every participating commit", above) and, in a sentence
of its own, says how many of them sit on no line — `1 of them sits on no line.`
— because a shared-only `=`, or a commit whose refusal was withheld, is in no
table, and a reader who counts the rows would otherwise find fewer than the
footer claims. The sentence follows the one that names the bases: spliced in
ahead of "squash-safe, a squash-merge cannot erase them", that clause would read
as said of the commits on no line alone
(`TestRenderPackagesSaysHowManySitOnNoLine`,
`TestRenderPackagesCountsTwoCommitsWithOneSubjectAsTwo`; mutation row
`preview-footer-hides-the-commits-on-no-line`).

**Preview's packages verdict zeroes every single-line scalar; `breaking`
follows.** Preview's machine verdict gains
`packages: [{path, current, untagged, level, next, pr, pending}]` with **every
single-line scalar at its zero value** — the strings empty, `untagged` false,
whatever the pull touches; `body` is the comment as ever — so `pr-verdict.yml`'s
`level` output is `""` — not computed — exactly as its callers already read it,
and `breaking`, `level`'s readable alias, follows it into `""` (mutation rows
`preview-packages-scalar-claims-the-pull-moves-nothing`,
`pr-verdict-breaking-reads-not-computed-as-false`). Both halves were first cut
wrong in the same direction (t-xbk0, measured 2026-09-26 with the reusable's own
step and a real binary on glyph-monorepo-livefire #30, where haiku folds major): the
envelope's `pr` and `pending` read `none` — a claim that the pull moves nothing,
beside a `packages[]` whose haiku line moves major; #219's class, a scalar
answering where it should say not computed — and the reusable derived `breaking`
as `[ "$level" = "major" ]` over the empty level and published `false`, the
definite "no" §3 names as the failure that rejected a fifth `Level` word. An
any-line-major `breaking` was rejected with it: it is a scalar describing lines,
and a consumer written for the single line reads it as the one line's answer,
which is the reading every scalar here exists to refuse.

**Lint attributes only where files exist; the commit-msg hook is weaker by
construction.** Attribution needs files, so it belongs to the inputs that have
them: `lint --range` (local git) applies rules 2–3 and the contradiction check
when packages are declared, and `hook pre-push` inherits it, which is where a
shared-only `^` is caught before it is pushed. `--message`, `--stdin` and `--pr`
judge a message alone, as today: the commit-msg hook cannot see a diff that is
not yet a commit, and a pull's title is not attributed to anything. Here the
commit-msg hook's verdict is weaker than CI's by construction — beside the gaps
§2.1 names, an `unlandable` pattern it argues and the per-commit overrides it
does not claim fixed — and it is stated here rather than left to be discovered:
the pre-push hook closes it on the same machine, one step later.

**Every `--range` read warns on a shallow checkout and keeps its verdict.**
Every `--range` read — `lint`'s, `bump`'s and `notes`', through one function,
`logRange` — asks once whether the checkout is **shallow** and warns when it is:
git lists only the commits a shallow clone holds, so a range reaching past its
boundary is read in part. Each `--range` reader warns and keeps its verdict
about what it read instead of refusing: a refusal would be a new lint semantics,
and the walk already gives a shallow checkout to the reporting commands as a
warning and to `release` alone as exit 4 (§4, §7). Measured on `--depth 2`
clones: lint judged 2 of 6 commits and exited 0 with nothing said where the full
clone exits 3 (t-h7w2's refutation run, 2026-09-27), and bump printed a version
and notes rendered 2 of 5 commits, both at 0 in silence, where the full clone's
bump refuses at 3 — under `[[packages]]` only the boundary commit was named,
never the range (2026-10-04; `TestLintRangeOnAShallowCheckoutSaysSo`,
`TestBumpRangeOnAShallowCheckoutSaysSo` and its notes and packages siblings,
mutation rows `lint-range-is-silent-on-a-shallow-checkout.patch`,
`lint-range-refuses-a-shallow-checkout.patch`, and one per reader:
`bump-range-is-silent-on-a-shallow-checkout.patch`,
`notes-range-is-silent-on-a-shallow-checkout.patch`,
`packages-range-is-silent-on-a-shallow-checkout.patch`).

**Doctor checks that every declared `path` is a directory HEAD records.** Doctor
gains two checks, and leaves three questions to the loader. The first check:
every declared `path` is a directory HEAD records (`package-paths-exist`,
shipped — a path with no subtree claims no file, so a typo silently moves the
verdict: fail; unknown while the file itself has not loaded, since its packages
were never read, and unknown when git cannot list HEAD's trees).

**`package-paths-exist` asks git, byte for byte, never the filesystem.**
`package-paths-exist` asks git, byte for byte, and never the filesystem, because
attribution matches git's path strings: on APFS a case-different `Haiku` and a
symlink `currylink` (a `120000` blob to git) both opened as directories and
passed, while `lint --range` under the same config refused a commit under
`haiku/` at `3` (t-fdd8, measured 2026-09-11 on glyph-monorepo-livefire; re-measured
2026-10-05 — the stat-based check passed both in
`TestPackagePathsAskGitNotTheFilesystem`, and
`TestDoctorPackagePathsAgreeWithAttribution` holds the two answers together;
mutation row `doctor-package-paths-ask-the-filesystem`). `internal/cli` lists
HEAD's trees (`gitsource.HeadTrees`) beside the hooks directory, as every doctor
subprocess is.

**A submodule's gitlink counts as a directory HEAD records, on purpose.**
Attribution's `owner` matches a file equal to a package path as well as one
under it, so a path naming a submodule claims that submodule's bumps
(`TestHeadTreesListsWhatHEADRecordsAsADirectory`).

**Three package questions are load errors that doctor does not repeat.** The
three questions doctor leaves to the loader: `name`s are unique and each is a
word the file's scope grammar can spell, and every `path` can prefix a tag git
can create (load errors all three, so `glyph-toml-loads` already carries each
with the loader's own remedy — no second check repeats them; before the path
rule `package-paths-exist` passed `path = "a b"` green, a line no tag could ever
be cut on).

**`root-line-tags` advises when a bare `v*` tag exists and no root package
does.** Doctor's second check: a bare `v*` tag exists while no root package is
declared (`root-line-tags`, shipped) — advice, not a defect: those tags baseline
nothing now, and the note says which package declaration would adopt them.

**The reusables: `release.yml` gains a `packages` output beside its four
scalars.** `release.yml` gains a `packages` output (the JSON array above, as a
string) and keeps its four scalars with the empty-in-packages-mode rule, so a
caller written for the single line fails safe on `""` exactly as its contract
already tells it to.

**`release.yml`'s `packages` output omits each line's `body` and `url`.** The
array goes through minus each line's `body` and `url`: the body already lives in
the draft and N of them could meet the 1 MB output cap, and the url is withheld
per line for the reason the single line's url is withheld (the handle makes
auto-publish a two-line caller step; publishing stays human).

**`release.yml` refuses its artifact inputs when the repository declares
packages.** `release.yml`'s artifact inputs (`app` / `binary`) describe one
artifact for one draft, and are refused when the repository declares packages: a
monorepo attaches per line in its own job, reading `packages`.

**The artifact-input refusal is asked of glyph, right after the install.** The
refusal is asked of glyph itself, right after the install and before the
verdict: `bump --range HEAD..HEAD --json` over the checkout — local git, no
request — answers one `packages` entry per declared line, and a non-empty array
beside either input fails the run before any draft is touched. Executed by
`TestReleaseRefusesArtifactInputsOnAPackagesRepository`, which also reads the
step's own `if:` and the absence of `continue-on-error` off the step (the Xcode
and cache steps under it carry the same condition, and a search of the text
between the refusal and the verdict was satisfied by theirs); mutation rows
`release-packages-probe-never-refuses`,
`release-packages-refusal-waits-for-the-verdict`,
`release-packages-refusal-ignores-the-binary-input` and
`release-packages-refusal-continues-on-error`. The refusal is not asked of the
input-validation step because the declaration lives in the caller's
`glyph.toml`, which that step has not checked out and which glyph alone reads (a
grep for `[[packages]]` in the workflow would fork the grammar, the defect class
the outputs exist to avoid); the misconfigured run stays red until the input is
dropped, and `glyph doctor` names the pair before the push
(`workflow-caller-artifact`, §7). The refusal was first asked of the verdict
envelope, after the upsert and before the build, and the drafts had by then been
rewritten with the misconfigured caller's footer when the run went red
(`binary: probe`, 2026-11-04, on a since-deleted packages harness).

**`lint.yml` is unchanged; `pr-verdict.yml` changes only `breaking`.**
`lint.yml` is unchanged, and `pr-verdict.yml`'s one change is `breaking`
following `level` into `""` (Preview, above).

**The packages rollout is the runbook's; the binary change is additive.** The
rollout is the runbook's: the binary change is additive, so `fleet-preflight`
must report zero verdict moves and zero body re-renders on every repository
without `[[packages]]`, and the live fire is `glyph-monorepo-livefire` (created
2026-09-10 with two Go modules, `haiku/` and `curry/`; its README lists the
declared lines, `travel/onsen` nested in `travel`), whose defining probe is a
pull that touches both modules with a `^` in one and a `~` in the other and must
move the two lines differently.

**Attribution is a pure package of its own; `bump.Commit` gains nothing.** The
attribution rule is pure — files, scope, config in; package set or refusal out —
and has a package of its own, `internal/attribution`, beside `draftplan` and
`preview` (`TestDesignTreeNamesEveryInternalPackage` holds §5's tree to the
filesystem). The fold's input, `bump.Commit`, gains nothing: attribution
consumes files the walk fetches beside the listing, and the fold reads the
commit as today.

**The rejected packages alternatives are listed in one place.** Rejected, in one
place, so the next reader does not re-argue them:

- intent files (changesets — the signal leaves the commits, README says why);
- pull-level attribution (above);
- a `tag_prefix` knob (above);
- an `all` scope or a shared-moves-all arm (above);
- per-package `glyph.toml` (above);
- N walks (above);
- a `--path` flag selecting a package on the command line instead of the file (a
  verdict must be readable from `glyph.toml` alone, §2);
- cross-package dependency cascades (multi-semantic-release bumps a dependent
  when its dependency moves — glyph reads no manifest and would have to start,
  and a consumer that wants the cascade expresses it by touching the dependent,
  which is a commit the rules already carry);
- the root package carrying a commit with no files (above);
- an undeclared-module state between a declared package's files and nobody's
  (above);
- containment for the contradiction check, and refusing a `=` whose scope names
  another package (above).

## 5. Architecture (Go, house pattern)

**The module path spells the major from v2 on; a tag alone does not supply
it.** Binary `glyph`, module `github.com/akira-toriyama/glyph/vN` (go.mod spells
the major) — the major suffix is part of the path from v2 on, and a tag alone
does not supply it: without it the proxy answers `go install …@latest` with the
last unsuffixed version (v1.0.0) forever.

**The release refuses a tag whose major the module path does not carry.**
Cutting v9 means editing the module path, and `goreleaser.yml`'s first step
holds the edit to the tag: a tag whose major the path does not carry is refused
before any asset is built
(`TestReleaseRefusesATagWhoseMajorTheModulePathDoesNotCarry`, mutation row
`release-tags-a-major-the-module-path-does-not-carry`). The step exists because
the edit was missed three times with every gate green — v2.0.0 and v3.0.0 over
no suffix (#222), v6.0.0 over `/v5` (measured 2026-10-26: proxy.golang.org
rejects `/v6@v6.0.0` and serves v5.1.0 for `/v5/@latest`) — since
`TestModulePathCarriesTheMajorAndReadmeSpellsIt` reads no tag, and the tag job
is the one place that holds both the tag and the tree. Rejected: a `doctor`
check (t-nag8, 2026-09-15 — glyph reads no manifest, §4.1, and no workflow in
the fleet runs `doctor`).

**The subcommands are what `glyph --help` prints, less cobra's `completion` and
`help`; not retyped here.** Subcommands: everything `glyph --help` prints except
cobra's own `completion` and `help` — not retyped here, because the retyped list
rotted once (t-0cqs, §8).

**glyph keeps cobra's `completion` and `help`, but guards them.** `completion`
is guarded with its own `noArgs`, and `help` by handing the words after its
topic to that topic's own Args (`glyph completion zshh` and `glyph help nosuch`
are usage, 2, as `glyph nosuch` is).

**The package tree below is held to `internal/` by
`TestDesignTreeNamesEveryInternalPackage`.**

```
cmd/glyph/main.go        os.Exit(cli.Execute()) — thin process boundary only
internal/core            exit-code contract + structured Error (no I/O, no logic)
internal/version         ldflags build identity + ReadBuildInfo fallback
internal/cleanup         git's message cleanup, modelled exactly (comment strip, scissors cut) — what --stdin judges is what git records
internal/bump            Level lattice; LevelOf + Fold (classification and the fold); Judge (the one grammar judge: a message → its refusal row and remedy); RangeRefusal (the one wording of a range's refusal); reduce(max); DecidingReason; Next and NextOn (the step on a line); version parse on a tag prefix; stdlib semver
internal/config          glyph.toml loader — user RE2 patterns, first match wins, semver_sigil extraction, the [[packages]] schema, where a title's sigil is written (the title mark); embeds the init presets
internal/attribution     which declared package(s) a commit moves — pure; files + scope + sigil + packages in, package set or lint-class refusal out (§4.1)
internal/emoji           the gemoji dictionary `glyph emoji` prints — embedded table.json, advisory data nothing else reads (§2)
internal/draftplan       draft convergence — pure; which draft a verdict keeps, retags or deletes (the Unreleased placeholder lives here), the published floor its tag must clear (CheckPublishedFloor), the body it carries with its hand region kept (ComposeBody), the bare line's residue, and the run's write list — every upsert, the residual deletes, then the stale ones — each write with its kind
internal/markdown        Line: per-field flatten, then the prose escape and the mention fence over the assembled line
internal/notes           group by section; note.line rendered by hand over config.LineSpan / LinePart (the span grammar is parsed in internal/config; the optional-span drop rule lives here)
internal/preview         merge-preview comment body — pure; no git, no API, no clock
internal/walk            the release walk (§4, §4.1): the base past a tag, the squash→pull expansion and its footprints, the facts of what it could not read, which lines each commit joins — git and GitHub reached through the ports it declares
internal/gitsource       every git subprocess the binary runs — log, tags, ancestry, diff-tree files, shallow probe, remotes, config, HEAD's trees (exec.CommandContext)
internal/github          commits/{sha}/pulls, commits/{sha} files, pulls/{N} and its commits, the read-ahead that fetches the first and the last of those a batch per GraphQL request, release CRUD, repo object
internal/doctor          repository-precondition checks; independent, read-only (§7)
internal/hook            commit-msg and pre-push hook contents, what an installed one is (Read: absent / current / stale / foreign) + overwrite policy (no rules of its own)
internal/cli             cobra adapter; Execute() int owns the exit-code funnel; composes the walk's ports and carries out the release's write list by kind; the pre-push verdict (prepush.go); doctor's inputs — every subprocess and request doctor needs (§7)
internal/testutil        the fixtures two or more packages' tests share — the hermetic git fixture, the loaded gemoji config, the not-a-regular-file shapes a glyph.toml path is staged as (test-only, ships nothing)
internal/workflows       no runtime code — tests pinning CI-YAML invariants
```

**Six package boundaries are argued here only for why each is a package and what
depends on it.** Why these six boundaries exist: the tree says what each package
holds, and each package's doc comment argues its own internals; what belongs
here is only why it is a package at all, and what depends on it.

**`internal/markdown` owns the escaping order once, for both renderers.**
`internal/markdown` is one owner for the escaping ORDER (flatten per field, then
escape and fence over the assembled line), because both renderers, `notes` and
`preview`, have to run it the same way round and a copy in each is a copy that
drifts.

**`internal/preview` computes the merge comment in the binary, not in
`pr-verdict.yml`'s jq.** The merge comment is computed in the binary rather than
in `pr-verdict.yml`'s jq, where the fold was a second rank table living on the
fleet's side of the pin. The fold the reusable reads (`.level` / `.next`) is
`bump.Decision.Merge`, called from `internal/cli`'s preview (`foldDecision`);
`internal/preview` holds the comment's arithmetic — the headline's rank
comparisons — and its prose, over the two verdicts `internal/cli` hands it.

**`internal/walk` holds the §4 policy and declares the ports it reads.** The
walk is the §4 policy. `internal/walk` declares what it reads — `Git`, `Pulls`,
`Reporter` — and `internal/cli` composes them: `gitsource.Checkout` at the
working directory, the API client, and its own stderr writers, which is how
§5's stream order holds for the walk's warnings without the walk knowing a
stream. The data types stay where they are read from (`gitsource.RawCommit`,
github's `PullRef` and `Commit`); the ports are the behaviour boundary, not a
second copy of the shapes. From its first week (2026-07-16) until 2026-10-18
the walk sat in `internal/cli` under a package doc that disowned it, so its
rules could be driven only through cobra and every walk test was a command test
(t-gr7f).

**`internal/hook` interpolates the generated hooks' gate code from
`core.CodeLint`.** The generated hooks, commit-msg and pre-push, are consumers
of the exit-code contract that glyph WRITES, so their gate code is interpolated
from `core.CodeLint` (below) instead of typed as a shell literal.

**`internal/hook` owns the read of an installed hook and its four states.**
`internal/hook` also owns the read of an installed hook and its four-state
classification (`Kind.Read` → `Installed{State}`: absent, current, stale,
foreign), so no caller compares bytes itself. Each command reads a hook once
through it — `hook install` in `Install`'s plan, the drift notice and doctor's
`Input` in `internal/cli` — and `internal/doctor` judges on `State`, importing
the embedded bytes only for its diff summary of a stale hook (#81).

**`internal/workflows` is the one package whose subject is a directory.**
`internal/workflows` is the one package whose subject is a directory rather than
a type (`.github/`), hence no runtime code, no importers, and nothing in it that
ships.

**`internal/testutil` is test-only, importable by any package's tests, imports
nothing above `internal/config`, and holds a fixture exactly when two packages'
tests share it.** `internal/testutil` is one home for the hermetic git fixture,
because its environment pin is an incident-bearing block and verbatim copies
quietly lose incidents (a partial copy in the hook tests had already lost the
maintenance pin). The rule: test-only, importable by any package's tests,
importing nothing above `internal/config`, and holding a fixture exactly when
two packages' tests share it — the git fixture, since t-gr7f the loaded gemoji
config (`Config`) that `internal/cli`'s and `internal/walk`'s tests both start
from, and the shapes other than a regular file (`NotAFileShapes`) that
`internal/cli`'s and `internal/doctor`'s tests both stage at a glyph.toml path.
Nothing shipping depends on it.

**Exit-code contract** (`internal/core`): `0` ok · `1` no release · `2` usage ·
`3` convention violation · `4` no trustworthy answer — a failure to reach git,
the API or the filesystem, or a refusal to hand down a verdict glyph will not
stand behind (`core.CodeAPI`'s doc lists the refusals) · `130` interrupted.

**Errors are classified at the source; an unclassified one is API, never
usage.** Errors are classified at the source into `*core.Error`; `ExitCode`
funnels everything (unclassified ⇒ API, never usage). The CLI's funnel holds the
same default — cobra's parse errors are made usage where cobra raises them, not
by elimination, save the MinimumNArgs(1) of the `__complete` and
`__completeNoDesc` commands cobra builds during execution, which leaves a bare
`glyph __complete` at `4` because no completion script reaches it (zsh, bash
and fish each pass a word).

**A stdout write that returns an error is `4` on every command.** The payload a
caller reads is what went missing; a write into a pipe whose reader has gone
never returns, because Go ends the process by SIGPIPE (`141` in a shell).

**An interrupted run is `130`, unless its command finished with `0`.** A run the
user interrupted is `130` whatever other code its command reached, because a
read that takes no context (a plain file, stdin) carries no signal and lets the
command run on to its own; one that finished with `0` keeps it, its verdict
delivered.

**`3` is the gate code, for `lint` and `doctor` alike.** `3` is the *gate* code
— what glyph was asked to judge does not conform: a commit message under
`lint`, a repository's own configuration under `doctor`. Same class, different
subject; no new integer.

**On a verdict command an unloadable `glyph.toml` is `4` or `2`, never `3`.**
The converse is the part that had to be repaired rather than merely written
down (t-c6r5): on a verdict command the config is the **yardstick**, so a
`glyph.toml` that will not load is never `3` there — no commit was judged at
all. Unreadable (permission denied, an I/O fault) is `4`, the code `doctor` and
the hook installer already gave that same event; unparseable is `2`, the code
a **missing** config already carries, since both leave a human editing a file.
Three mechanisms depend on it. Two failed silently while the loader answered
`3`: the installed commit-msg and pre-push hooks block on `3` alone, so a typo
in `glyph.toml` rejected the very commit that would repair it, and `lint.yml`'s
default-branch push arm swallows `3` alone, so an I/O failure returned a green
gate having judged nothing. The third came later: the release-notes action's
tag-time step (§6) publishes on `3` as the wedge escape's placeholder (§4,
t-bcdz), so a config the loader answered `3` would ship a release whose body
blames a commit nobody judged.

**The `2`/`4` line is drawn on what was observed.** The `2`/`4` line is drawn
on what was observed, as `doctor`'s severities are (§7): a `glyph.toml` path
holding something other than a regular file — a directory, a named pipe, a
socket, a device, or a symbolic link that resolves to no file — is `2` with the
missing file, because what is there was observed and the remedy is a human's
(remove it, then `glyph init`).

**`config.StatFile` is the one classification of a `glyph.toml` path; nothing
opens a non-regular one.** `config.StatFile` is the one classification of the
path, and nothing opens a non-regular one (`*config.NotAFileError`): open(2) on
a named pipe blocks until a writer appears, so before the stat a FIFO named
`glyph.toml` hung `lint --stdin`, `bump`, `notes`, `preview`, `release` and
`doctor`, and a directory answered `4` through the read-error arm with its path
printed twice (t-zvax, measured 2026-10-20 at `ec53ed3`;
`TestVerdictCommandsRefuseAGlyphTomlThatIsNotAFile`,
`TestLoadFileRefusesWhatIsNotARegularFile`, mutation rows
`verdict-commands-answer-a-non-file-glyph-toml-as-unreadable`,
`verdict-commands-refuse-a-non-file-glyph-toml-with-no-remedy` and
`config-load-opens-what-is-not-a-regular-file`).

**A path error goes out as it is, naming its path once.** The loader hands
`os.ReadFile`'s error, which already names the path, over as it is
(`TestLoadFileNamesAnUnreadablePathOnce`, mutation row
`config-load-names-the-path-twice`), as `config.StatFile` hands over a stat the
filesystem refused (`TestLoadFileKeepsALinkItMayNotFollowUnreadable`, mutation
row `config-stat-names-the-path-twice`). So do `glyph init`'s write, the hook
installer's read, write, directory creation and chmod, doctor's reads of a
hook, the workflows directory and the workflow and action files, and
`release --footer-file`: each `*fs.PathError` goes out as it is, with what did
not happen beside it, and the hooks directory is named as well only when its
creation failed on an ancestor (`TestInitNamesAnUnwritablePathOnce`,
`TestInstallNamesARefusedPathOnce`, mutation rows
`init-write-names-the-path-twice` and `hook-install-names-the-path-twice`; no
test stages a refused chmod — on Linux, where the ledger runs, it takes a file
another user owns, which a test cannot make without root). Before the stat,
every read error printed its path twice: the loader re-wrapped the error it now
hands over as it is.

**`config.StatReadable` classifies `--footer-file`: read, caller's input at 2,
or refused at 4.** `--footer-file` is a path the caller typed to be READ, and is
classified by `config.StatReadable`, `StatFile`'s twin over the same stat: a
regular file, a named pipe or a character device is read — `<(…)` and a piped
`/dev/stdin` name a pipe, `/dev/null` a character device, and a pipe with no
writer is the caller's own doing, not a state a repository reaches. A directory,
a socket, a broken link, and a path to nothing (missing, through a regular file,
too long to exist, a loop: `config.PathsOwnFault`) are what was observed, the
caller's input at 2. A stat or a read the filesystem refused is 4 (t-f5x9;
measured at 86eab14, a mode-000 footer answered 2; measured 2026-11-08, `ok.md/`
and a 300-byte name answered 4 before a path's own fault was told from a refused
stat, and `<(…)` was refused at 2 as a named pipe while `StatFile` was asked —
mutation rows `footer-file-path-to-nothing-is-the-no-answer-code` and
`footer-file-pipe-refused` hold the two;
`TestReleaseFooterFileIsClassifiedByWhatWasObserved`,
`TestReleaseFooterFileReadsAPipe`, `TestReleaseFooterFileReadsACharacterDevice`,
mutation rows `footer-file-read-refusal-is-usage` and
`footer-file-character-device-refused`).

**Nothing guards a named pipe at a hook's path.** Every reader of the hooks
directory — the installer planning its write, `lint --stdin`'s stale-hook check
— would block on a named pipe at a hook's path, and nothing guards it: a hooks
directory holding a pipe is sabotage, not a state a repository reaches, and git
will not even stage one (ruled 2026-10-21, t-zvax).

**A link `os.Stat` cannot follow is the link itself only when the fault is its
own.** A link `os.Stat` cannot follow by its own fault — one to nothing, one
that loops, one through a regular file, one to a name too long to exist
(`os.Lstat` resolved the path itself, so the over-long name can only be the
target's) — is the link itself, observed by `os.Lstat`. Read through `os.Stat`
alone, a link to nothing takes the missing arm, whose remedy `glyph init`
refuses as "already exists", and a loop, a link through a file or one to an
over-long name takes the read-error arm at `4` with "fix the file permissions"
— the state mutation row
`config-stat-reads-a-broken-link-as-missing-or-unreadable` restores, and the
link cases of `TestLoadFileRefusesWhatIsNotARegularFile` and
`TestVerdictCommandsRefuseAGlyphTomlThatIsNotAFile` kill. A link it could not
follow for a permission or an I/O fault stays `4`, since where it leads was
never observed (`TestLoadFileKeepsALinkItMayNotFollowUnreadable`, mutation row
`config-stat-calls-a-link-it-may-not-follow-broken`).

**`glyph init` replaces only a regular file at the path.** `glyph init` asks
`config.StatFile` the same question before it writes, so it classifies one path
as the verdict commands do, and it replaces only a regular file: anything else
at the path is refused at `2`, `--force` or not, naming what is there, and never
opened. A regular file keeps its answer — refused without `--force`, replaced
with it (`TestInitRefusesToOverwrite`). When `init` asked `os.Lstat` only
whether something existed, `init` answered each such path "already exists —
edit it in place, or pass --force", and `--force` then exited `4` over a
directory, a looping link, one through a file or one to an over-long name, hung
over a named pipe in `os.WriteFile`'s open, and wrote through a link to
nothing, creating its target (measured 2026-10-21 at `9ff9cca`;
`TestInitRefusesWhatIsNotARegularFile`, mutation row
`init-force-opens-what-is-not-a-regular-file`).

**`glyph init` answers a stat the filesystem refused at `4`, `--force` or
not.** A stat the filesystem refused is `4` with nothing written, `--force` or
not, as it is for the loader: a link into a mode-000 directory, "already exists"
at `2` before (measured 2026-10-21 at `ec53ed3` and `9ff9cca`), now names the
refused stat at `4` (`TestInitOverALinkItMayNotFollowIsTheNoAnswerCode`,
mutation row `init-calls-a-refused-stat-already-existing`).

**`preview` exits `0` on a none verdict, off the `1` rung.** One command sits
deliberately off the `1` rung: for `preview`, `none` is a real answer to the
question asked — *what would merging this do?* — so a none verdict exits `0`
there.

**`core.CodeNoRelease` is constructed in three files and nowhere else.**
`core.CodeNoRelease` is constructed in `cmd_bump.go`, `cmd_notes.go` and
`cmd_release.go` (`releaseExit` — §4.1: `1` only when every line folds to none,
the bare line being the one line, or when the run is superseded, §4), and
nowhere else.

**Every out-of-Go consumer is inventoried; the hooks glyph writes interpolate
`core.CodeLint` and forward only `3`.** Outside Go the integers are branched on
in several places — `TestOutOfGoConsumersBranchOnTheContractIntegers`
inventories every such consumer, the release-notes action's `3` (§4, the escape
tag's own release) among them — but the generated commit-msg and pre-push hooks
are the two such consumers glyph WRITES, so their gate code is interpolated from
`core.CodeLint` rather than typed as a shell literal; each forwards `3` and only
`3` and exits `0` on every other failure (`internal/hook`, above).

**Stream contract:** stdout carries the payload, stderr the diagnostics — and
stderr has a *shape*, because two machine-readable things share it. Every line
is either a `::`-prefixed GitHub workflow command or part of the one
`{"error":{…}}` envelope, which is written **last** (from the CLI's exit funnel,
after the command returned; cobra is silenced and every git subprocess writes
into a buffer, so nothing follows it). A consumer therefore sieves the envelope
out — `sed -n '/^[{]/,$p'` — before handing it to `jq`: jq over the two shapes
together is a parse error, and both shipped reusables buried that failure under
`|| true`, so a run that warned before it failed printed **no** `::error::` at
all (t-sws7). The envelope's `message` is folded onto one line at that single
boundary for the same reason the annotations are: a consumer interpolates it
straight into a `::error::`, and the runner parses a workflow command up to the
first newline — JSON-escaping the newlines keeps the *bytes* valid while the
*value* still loses everything past the first line, which is how this stayed
invisible.

**The binary that computed a finding renders it; a consumer replays the
stream.** The same incident settled who *renders* a finding: the binary that
computed it. `lint --range` writes one `::error::` per violation onto the stream
before the envelope. A `bump`, `notes`, `preview` or `release` run that fails
writes its message as an `::error::` (`annotateError`; "A verdict command's
error is annotated by the binary", below). On a refusal (exit 3) it then
writes, for each commit row in its details past the first, the line
`lint --range` writes, through the same function (`annotateFindings`),
whatever the input. So a consumer's job is `cat`: replay the stream verbatim,
and frame only a message glyph did not annotate. pr-verdict.yml and release.yml
frame nothing: neither prints an `::error::` of its own from the envelope's
`.error.message` (`TestVerdictReusablesAnnotateEachErrorOnce`; mutation rows
`pr-verdict-frames-a-finding-glyph-annotated` and
`release-verdict-step-drops-the-replay`). lint.yml frames `lint`'s message
(`.error.message`), which glyph does not annotate. Rebuilding the
per-finding lines out of `.error.details` in a caller's jq is exactly the
reconstruction that vanished under `|| true`, on the fleet's side of the pin
where no test here could see it, so `internal/workflows` bans the read itself
(`TestNoWorkflowRebuildsPerFindingAnnotations`) and the mutation ledger holds
the producer half (`lint-findings-lose-their-annotations`,
`verdict-refusals-annotate-only-their-first-commit`,
`verdict-refusal-annotations-name-no-way-out`).

**A verdict refusal's first annotation is its message.** (t-fxw8) The message
opens on the first refused commit and ends with what clears the refusal: the
wedge's escape, the fold's remedy, `release`'s four facts about the rolling
draft (§4). No details row carries what clears the refusal. `gh run view` and
a run's page list the run's annotations. The envelope is only in the job's
log, and release.yml frames nothing. With one `::error::` per row and the
message in the envelope alone, a wedged release run's annotations read `commit
04d9af3: matches none of the 10 configured patterns` and named no escape
(measured 2026-12-09 on a since-deleted harness). A refusal with no rows,
such as a line stepping off its major (`bump.NextOn`), had no annotation of
glyph's. The message stands in for the first row, whose commit it names, so
each refused commit is annotated once
(`TestVerdictRefusalsAnnotateEachRefusedCommit`,
`TestVerdictRefusalWithNoRowsAnnotatesItsMessage`). Rejected: a frame in
release.yml — a repository that runs `glyph release` in
its own job would still have no annotation, and beside the first row's
annotation the frame would annotate the first commit a second time. Rejected
too: the rows as they were and one more annotation for what clears the
refusal — the message would have to be built in two parts, and a reader would
meet a commit and its escape in two places.

**A verdict command's error is annotated by the binary.** (t-yg81) `bump`,
`notes`, `preview` and `release` write the message of every error their `RunE`
returns as an `::error::` before the envelope (`annotated`, `annotateError`): a
usage error (2) and no trustworthy answer (4) in the same way as a refusal (3)
(`TestVerdictErrorsOutsideTheGateAnnotateTheirMessage`, mutation row
`verdict-errors-outside-the-gate-go-unannotated`). With refusals alone
annotated, a release run the published floor refused showed `Process completed
with exit code 4` as its one error, and the floor's message was in the job's
log alone (glyph-livefire run 48313197428 on release.yml@v8.0.0, measured
2026-12-09). Usage is annotated with the rest, because a missing `glyph.toml`
is a 2: a release caller added before `glyph init` meets it on its first run
(mutation row `verdict-usage-errors-go-unannotated`). Rejected: a frame of
`.error.message` in each reusable, printed only when the stream carries no
`::error::` of glyph's. pr-verdict.yml carried that frame through v8.0.0. A
repository that runs a verdict command in its own job would show the exit code
alone. release.yml runs a verdict command in two steps and would need the
frame in each, and the release-notes action runs one in a third place.

**The soft no-release, the interrupt and an error raised outside `RunE` carry
no annotation.** The soft no-release (1) is an answer: release.yml folds it
into a green run, and an `::error::` there would put an error on a run that
succeeded (`TestVerdictSoftNoReleaseIsNotAnnotated`, mutation row
`verdict-soft-no-release-annotated-as-an-error`). The interrupt (130) is the
operator's own stop. Two errors are raised outside `RunE` and are in the
envelope alone. cobra refuses an unknown flag or a stray argument before
`RunE` runs. The reusables pass fixed flags, so no run of theirs meets that
refusal. A job that spells its own flags has the message in the envelope in
its log. The exit funnel raises a failed stdout write after `RunE` returned
(`TestStdoutWriteFailureIsAPI`).

**`lint` and `hook pre-push` do not annotate their message.** `lint`'s findings
are its annotations, and lint.yml frames `lint`'s message on every failing
exit. The installed hooks run these two commands and hand their stderr to the
developer's terminal, where the envelope carries the message once
(`TestHookCommandsPrintTheirMessageOnce`, mutation rows
`lint-message-printed-twice` and `pre-push-message-printed-twice`). Rejected:
one annotation written in the exit funnel, for every command — lint.yml's
frame would annotate `lint`'s message a second time, and each hook would print
its command's message twice.

**What stderr warns about, stdout carries.** (t-xr9d) `bump`, `notes`, `release`
and `preview` `--json` carry `unknown: [{sha, arm}]` — exactly the commits a
walk's API-lag `::warning::` lines name, the ones saying a commit `is not known
to GitHub yet` (§4: a commit GitHub has not indexed yet is the one soft arm)
(`walk.Facts.Unknown`), in walk order, by full sha — and, like the other
optional fields, leave it out when the walk met none (a `--range` verdict never
has one) (`json-loses-a-lagging-commit-read-from-its-message`). The direct-push
warning, `has no merged pull request (a direct push, or the API lagging)`, names
lag only as a possible cause of an empty pull listing and is none of them: its
commit is never in `unknown`. The API-lag warnings once named their commits on
stderr only, so a consumer reading `bump --since-tag --json` saw a `v0.1.1` and
nothing saying a weaker copy of an unseen pull decided it.

**`arm` is what the fallback did with an `unknown` commit.** `arm` is what the
fallback did with the commit: `message`, read from its own message, which a
pattern claims — the only arm that counted anything; `unclaimed`, no pattern
claims its message, so it counted none and, unlike a commit GitHub knows, does
not refuse the range; `merge`, a merge commit whose pull could not be resolved,
so nothing was counted from it; `excluded`, an `exclude_authors` author's commit
whose pull could not be resolved, so nothing was counted from it.

**The `unknown` field reports and never gates.** `release` refuses a walk left
short (`merge`, `unclaimed`) at 4 through `Facts.Complete`, not by reading it.

**The error envelope keeps one channel, stderr, with a sieve in every
consumer.** (t-sa7p) The obvious cure for a sieve copied into every consumer — a
native hand-off: a root `--error-file <path>` that `renderError` also writes,
the envelope on fd 3, a path in the environment — was weighed and rejected,
because it could only ever be added, never swapped in. The stderr copy is
permanent on its own account: both installed hooks hand glyph's stderr straight
to the committing developer (`internal/hook`), and when `lint --stdin` refuses
a message the envelope is the only diagnostic that reaches them (measured). And
a consumer whose one probe is fired at more than one revision — side by side in
the preflight, one dispatch per ref in the live-fire harnesses of glyph-livefire
and glyph-monorepo-livefire, which keep older releases as controls — can speak only the
channel every such revision shares. No revision has ever carried the flag
(`git log --all -S error-file -- '*.go'` finds no commit): each refuses it as
unknown at exit `2`, and the sieve recovers exactly one envelope from each
(measured 2026-09-29 on v0.12.0, v2.0.0, v3.0.0-rc.3 and v4.2.0; the sieve has
been the contract since v0.11.1). So the preflight would file every lint gate as
unanswered on the baseline side of the release that introduced the flag, the
harnesses' sharp controls would go red for the flag instead of for the defect
each exists to name, and the sieve would outlive the flag in every harness — two
machine channels for one document. The quieter shapes fail worse: a binary with
no fd-3 or environment surface ignores it, exit code unchanged and the file
empty or never created (measured), which is t-sws7's silent loss of the
`::error::` heading, reached by version skew instead of by `jq`; moving the
annotations off stderr meets the same skew, with stdout already taken by the
payload.

**The envelope sieve has no failing input.** glyph's own code writes stderr in
four places — `warnf`, `errorf`, `noticef`, and `renderError`, whose one caller
is `finish` — and the first three prefix `::` and fold through `oneLine`; git's
stderr lands in a buffer and the doctor's hook probe's in the null device. Short
of a crash, the one other writer is cobra's hidden `__complete` command — its
directive, and a `[Debug] [Error]` line when the command line being completed
names a flag it cannot parse — which prints at exit `0` and never beside an
envelope (measured). A subject, a `warn` string and an `unlandable` reason each
spelled `{"error":{"code":0,…}}` (the last two across embedded newlines) still
leave one `{`-opening line, the envelope's (measured).

**The reusables sieve the envelope out before `jq`.** The reusables' half (the
binary's is "The envelope sieve has no failing input", above) is
`internal/workflows`' `TestReusablesSieveTheEnvelopeBeforeJQ`, and mutation row
`lint-summary-jq-reads-the-unsieved-stream` re-breaks it the way t-sws7 shipped
it: `jq` over the annotated stream exits 5 behind the step's `>/dev/null 2>&1`,
and every convention failure the range step reports loses its summary heading.

**The preflight's two sieves sit outside the reusables' guard.** The two sieves
take the stream through a positional parameter and a captured variable, which
the guard's sink rule cannot follow; pointed at the script with both sieves
deleted, the guard reports neither (measured).

**The preflight answers for `probe_lint`'s sieve itself.** Two lint signatures
the preflight cannot read are an unanswered gate on its ✓ line, never
agreement. They used to compare equal — hiding a move exactly as the exit-code
comparison #103 replaced had — and a machine without `jq` produced them with no
edit at all (measured 2026-09-29: one finding against two, reported as no move).

**Nothing answers for the preflight's `why` sieve.** `why` only words the
reasons on skip and lost-answer lines, and with its sieve broken, every reason
whose stream carries an annotation ahead of the envelope reads
`no error envelope`, the ✓ line and the exit code unchanged (measured
2026-10-04).

**The preflight script refuses to start without `jq`.** The script refuses to
start without `jq` for the gate that has no such answer: without it both sides
of every release body read as empty, so a re-render reports as none under an
answered body gate (measured 2026-10-04, the refusal removed).

**Repository resolution** (`resolveRepo`, one function for every API-side
command — `lint --pr`, `bump`/`notes` `--pr`/`--since-tag`, `preview`,
`release`, `doctor`): an explicit `--repo` wins, else `$GITHUB_REPOSITORY`,
else the clone's `origin` remote (t-ygmv). The environment sits above origin
because in Actions the variable is the authority and origin is whatever
`actions/checkout` wrote; outside Actions the variable is unset, so origin
answers only where nobody else did — measured before the fallback:
`glyph doctor` inside a clone exited 2 asking for `--repo`, the one input the
clone already held.

**Only the remote named `origin` is read.** A second remote is a choice the
caller makes with `--repo`.

**An `origin` off the API's host, or with no owner/name, is a usage error.**
origin's URL must be on the host the API client will query — `github.com`, or
`$GITHUB_API_URL`'s hostname — or the entrance refuses at exit 2 naming both
hosts (mutation row `origin-fallback-ignores-the-host.patch`): silently asking
`api.github.com` about a GitLab clone would come back as a 404 wearing the API
code, telling the caller to retry an input no retry can fix. An origin with no
owner/name to give (a local path) is the same usage error as no origin at all,
never a guess.

**The machine-output flag has one spelling, `--json`.** The machine-output flag
is `--json` on every command that has one — `bump`, `notes`, `preview`,
`release`, `doctor`, `version` and `hook install` (`lint` speaks only in exit
codes and the error envelope, so it has none). The spelling is enumerated from
the command tree at run time by `internal/cli`'s
`TestMachineOutputFlagHasOneSpelling`, so a new command that invents a third
spelling fails there rather than in a caller's shell. The flag was `--ndjson` on
two of those commands until v1.0.0, which was wrong twice: the flag named a
format glyph has never emitted (`printCompact` writes ONE object, not a stream)
and it split the surface, so a caller had to remember which subcommand took
which — measured before the rename, `version --json` and `bump --ndjson` *both*
exited 2 with `unknown flag`.

**The `--json` flag is read by value, so `--json=false` selects the human
line.** The flag is read by VALUE and not by `Changed`, so an explicit
`--json=false` selects a real output — the human line at exit `0` — rather than
nothing.

**The embedded preset files are the single source `glyph init` writes and the
tests load.** Preset embedding: `//go:embed presets/*.toml` and
`presets/packages.snippet` inside `internal/config` — the preset files and the
one commented `[[packages]]` paragraph every preset carries are the single
source: `config.Preset` splices the paragraph above each preset's `[commit]`
table, `glyph init` writes that composition byte for byte, and the config
package's own tests load the same bytes, so the generated artifact and the
loader cannot drift apart silently (`TestEveryPresetLoads`).

**Tests use the stdlib only, no testify, and always run with `-race`.** Testing
(stdlib only, no testify): table tests; goldens for the dry-run release body,
single-line and per line (`internal/cli/testdata/release_dry_run*.golden.md`);
`internal/workflows` pins what the CI YAML cannot state about itself; fuzz
targets, of which `rg '^func Fuzz'` is the list. Always `-race`.

**`FuzzNextPageOrigin` machine-checks a security invariant against a literal
origin.** `FuzzNextPageOrigin` machine-checks a SECURITY invariant — no `Link:`
header a server sends can move a token-bearing request off the configured origin
— and spells the expected origin out literally rather than calling
`sameOrigin`, so a bug inside the comparison cannot make the property agree with
itself.

**Anything that models an external system carries one test that asks the real
system.** The reason: a closed loop of glyph-against-glyph proves nothing about
the thing being modelled. `internal/cleanup` ports git's `strbuf_stripspace` and
`wt_status_locate_end` line for line, and five oracles hold the port to the real
git:

- `TestCutLineIsTheOneGitWrites` drives a real `git commit -v` and asserts git
  still writes the exact scissors line the cut matches on;
- `TestApplyMatchesGitStripspace` compares the strip with `git stripspace` under
  five comment prefixes;
- `TestScissorsUnderACommentPrefixMatchesGit` compares the cut under a set
  prefix with a real commit;
- `internal/cli`'s `TestHookVerdictMatchesWhatGitRecords` commits through a real
  git and asserts the hook's verdict matches what git recorded;
- `TestHookCutMatchesGit` asserts the hook's text is git's in the 32 of its 48
  cells the hook can tell apart and pins the other 16, §2.1's editor and `-v`
  residuals, in the direction §2.1 states them.

**The real-git oracles run with git's global and system config pinned to
`/dev/null`.** The five oracles all run with
`GIT_CONFIG_GLOBAL`/`GIT_CONFIG_SYSTEM` pinned to `/dev/null` so a personal
config cannot move the answer, the in-process git calls included
(`internal/cli`'s and `internal/gitsource`'s `TestMain`): with only the
fixtures' own git commands pinned, a personal `commit.cleanup=strip` failed the
verdict oracle and `TestConfigGet` (measured).

**`internal/markdown`'s probes are re-run before a rule changes.**
`internal/markdown`'s rules were measured against GitHub's own renderer
(`gh api -X POST /markdown`, mode=gfm), each probe carrying the measurement that
made it — a date, a task id or a commit — beside the code it pins; re-run them
before changing a rule, because the one rule changed from reasoning alone was
wrong (an at-sign written as `&#64;` renders back to `@` and GitHub's mention
post-processor linked it anyway, long after CommonMark had decoded the entity).

## 6. Distribution (summary)

The engine ships inside the binary; the grammar is the repository's own
`glyph.toml` (see below — v2 dissolved the embedded table).

**Family repos consume glyph's reusable workflows at a concrete `@vX.Y.Z`, never
a moving tag.** glyph ships its own reusable workflows (`lint.yml`,
`release.yml`, `pr-verdict.yml`) that install the pinned binary with checksum +
attestation verify; family repos consume them at a concrete `@vX.Y.Z` (never a
moving tag — binary and workflow ship from one repo at one tag).

**The merge preview is fleet-distributable.** `pr-verdict.yml` is the merge
preview: one sticky PR comment predicting the next release from the PR's
individual commits folded with what is already pending on main, and the sigil
of the PR's title kept at what those commits say ("`pr-verdict.yml` writes the
title preview hands it", below). It is
fleet-distributable because it names no draft (the arithmetic holds whether the
next release is a draft or a hand-cut tag) and skips its only unbounded input,
the pending walk, on a repo with no v* tag.

**`goreleaser.yml` is glyph's own release workflow and signer, and runs the
tag-time notes rule.** glyph's OWN tag-driven GoReleaser workflow is
`goreleaser.yml` — also the attestation signer identity from v0.3.0 on. Beside
the install action ships a second composite action,
`.github/actions/release-notes` (below): the tag-time notes rule, which
`goreleaser.yml` runs over the binary it built and a hand-tagged repository runs
over the installed one.

**The fleet flipped off git-cliff with no shadow parallel-run; the safety net is
structural.** The fleet left git-cliff canary-first (`chord`) and flipped
DIRECTLY — ratified Q16 (v1 — the reasoning predates the table's removal, the
stance stands): no shadow parallel-run (a policy-honest comparison against the
type-driven git-cliff is impossible once glyph legitimately reclassifies single
commits, and migration scaffolding is debt). The safety net is structural:
writes are draft-only, a human publishes, the published floor guards the tag
space, and `--dry-run` previews any verdict.

**Everything still open is tracked in the `projects` furrow board, which is the
single home for it.** §8 keeps no copy.

**`pr-verdict.yml` is advisory and not meant to be a required check.**
Convention enforcement is `lint.yml`'s. A pull carrying a commit the lint
rejects fails the verdict job too, because the walk refuses an unclassifiable
commit (§3). The job goes red with one `::error::` per refused commit: preview
writes them, and the compose step replays its stderr. The step frames nothing
of its own: an API failure or a usage error reaches the pull's checks the same
way, as the `::error::` preview wrote (§5, "A verdict command's error is
annotated by the binary"). Commit-lint stays the one authoritative signal; the
verdict job is advisory. Advisory is about the merge, not about the pull: the
job writes its comment and one character of the title, and neither write is a
check a merge waits for.

**`pr-verdict.yml` judges by the `glyph.toml` the merge leaves.** (executed by
`TestPRVerdictJudgesByTheGlyphTomlTheMergeLeaves`, its place in the job held by
`TestPRVerdictPutsTheGlyphTomlInPlaceBeforeTheVerdict`; mutation rows
`pr-verdict-judges-by-the-base-branchs-glyph-toml`,
`pr-verdict-glyph-toml-misses-what-the-base-gained`,
`pr-verdict-conflict-in-another-file-leaves-no-verdict`,
`pr-verdict-judges-by-a-conflicted-glyph-toml` and
`pr-verdict-reds-a-pull-whose-branch-is-gone`) The preview answers for the
release walk that follows the merge, and that walk reads the merged
`glyph.toml`. The checkout is the base branch, because the walk of what is
merged and unreleased starts at its HEAD, and its `glyph.toml` is the base's. A
step after the checkout merges the pull's branch into HEAD with `git merge-tree`,
which moves no ref and no file, and writes the merged tree's `glyph.toml` over
the one at the top level, or removes it where the merged tree has none. `preview`
reads the file it always reads (§2, "Config resolution is one file per
checkout"), so the binary has no part in this.

Judged by the base's file, the preview and the release walk disagree in both
directions. A pull that declares a line and commits a `^` under it is refused at
exit 3, and the walk accepts it. A pull that takes the `camp` line away and
commits a `^` under `camp/` previews green, and `bump --range` over its merge
refuses that commit at exit 3 (measured 2026-12-21 at 7b36e16 on
glyph-monorepo-livefire #65 and #66). With the step, #65 previews
`probeline/v0.1.0` (run 50827622869) and #66 is refused before its merge (run
50827635117).

The pull's branch gone from the checkout means the pull was merged or closed: the
base's own file stands. A conflict in another file still yields a merged
`glyph.toml`, and one in `glyph.toml` itself fails the step with an `::error::`
naming the conflict, because the merged tree then holds the file with conflict
markers in it.

Rejected: the merge GitHub makes, `github.sha` or `refs/pull/<n>/merge`, which
is the one `lint.yml`'s checkout reads. GitHub had not remade it when a pull was
retitled or its run re-run after the base moved, and both runs were handed the
merge from before (measured 2026-12-21, glyph-monorepo-livefire#64, runs
50826360077 and 50826270374). After the base gained a line with an unreleased
`^`, preview over that merge's `glyph.toml` refused the base's own commit at exit
3, and the step's answer was green (run 50828387936). The merge ref as the whole
checkout: the walk of what is merged and unreleased would count the pull's own
commits. `preview --pr` reading the file over the API: a run at a desk would be
judged by a file other than the one in its checkout. A `--config` flag: one more
surface for what a workflow step does.

**The verdict comment is refreshed on every push, a red one included.**
(executed by `TestPRVerdictCommentNeverOutlivesARedPush`, wired by
`TestPRVerdictUpsertRunsAfterAFailedCompose`; mutation rows
`pr-verdict-upsert-skipped-after-a-failed-compose`,
`pr-verdict-cancelled-run-overwrites-the-newer-comment`,
`pr-verdict-red-push-keeps-the-previous-verdict` and
`pr-verdict-fallback-keyed-on-a-leftover-body`) When the compose step does not
succeed (preview exiting non-zero, or a step before it failed), the upsert still
runs (`if: ${{ !cancelled() }}`) and replaces the comment with the workflow's
own short body — no verdict at this head, the head's sha, a pointer at
commit-lint and at the run's log. The outcome decides, not whether `body.md`
exists — the compose step writes it before reading the verdict fields — and the
fallback quotes no glyph output, so nothing author-supplied reaches it.
`!cancelled()` rather than `always()`: a run cancelled by a newer push must not
write over that push's comment. Before, the upsert was skipped with the failed
step, and the comment a previous green push posted kept that push's verdict
beside a red head (glyph-livefire run 37306205001, 2026-10-05: compose `failure`,
upsert `skipped`).

**The verdict upsert writes the first marker comment a bot wrote, across every
page.** (executed by `TestPRVerdictStickyLookupAnswersOneBotComment` against a
double of gh keyed on the endpoint and flags the step hands it; mutation rows
`pr-verdict-sticky-overwrites-a-persons-comment`,
`pr-verdict-sticky-lookup-answers-once-per-page`,
`pr-verdict-sticky-lookup-answers-every-marker`,
`pr-verdict-failed-lookup-posts-a-second-sticky`,
`pr-verdict-sticky-lookup-drops-paginate` and
`pr-verdict-sticky-lookup-reads-review-comments`) The upsert finds its comment
by the marker on a comment a bot wrote, the first across every page, and hands
that one id to one write. Anyone who can comment can type the marker, and the
job's token edits what they wrote: the v6.1.0 reusable replaced a person's
marker comment with its verdict (measured 2026-11-04 on a since-deleted
harness). `gh api --paginate --jq` runs its filter once per page, so markers on
two pages answer two lines, and gh refuses the PATCH URL they make;
`--paginate` asks for 100 a page, so that is a pull past 100 comments (on that
harness, a pull with 104 comments, one push: the v6.1.0 step died, and this one
edited its sticky and left three person-typed markers alone). gh refuses `--slurp`
beside `--jq`, hence the pipe into `jq`, and refuses it without `--paginate`;
the step's `pipefail` is what keeps a refused connection from reading as "no
comment yet": gh prints `[]` and exits 1, and jq answers empty and exits 0. The
listing is the pull's issue comments, `issues/{n}/comments` —
`pulls/{n}/comments` is its review comments, none of which is the sticky.

**The verdict job's own `if:` is the only guard on the event.** (the condition
pinned by `TestPRVerdictJobRunsOnlyOnASameRepoPull`; mutation row
`pr-verdict-job-runs-outside-a-same-repo-pull`) A push-triggered caller reports
the job skipped with no step run (measured 2026-11-04 on a since-deleted
harness), so nothing
inside the job can refuse one.

**`lint.yml`'s two steps judge one pull together.** (pinned by
`TestLintGateAlsoJudgesTheSquashTitle`, the step's exit executed by
`TestLintTitleStepExitsGlyphsVerdict`; mutation rows
`squash-title-step-skipped-behind-a-red-range`,
`squash-title-step-refuses-every-direct-push`,
`squash-title-step-allowed-to-fail` and
`squash-title-step-swallows-the-verdict`) The title step runs behind a red range
step (`if: ${{ !cancelled() && github.event_name == 'pull_request' }}`), so a
pull failing both carries both findings in one red run, §3's rule for a range,
and the job is red when either step is: on a since-deleted harness, the job
concludes `failure` with both steps red, with the range red beside a green title
and with the range green beside a red title, and `success` with both green (four
pulls, 2026-11-04). A push has no title to
judge, and the step reports skipped (the same day). Skipped behind a red range,
the title's finding waited for the commits to go green (the same day).

**The pull title goes unjudged only where it is measured not to land.** (pinned
by `TestLintPRTitle`; mutation rows `lint-pr-title-counts-merge-commits` and
`lint-pr-title-unjudged-on-a-truncated-listing`) `COMMIT_OR_PR_TITLE` lands the
commit's own subject on a one-commit pull, so `lint --pr` lists the pull's
commits over the API it reads the title from, and when exactly one of them is
not a merge commit (more than one parent) it exits 0 with a notice and no title
verdict, because the subject that lands is a commit the range step judged. At
every other count the title is judged: two or more land the title, and for none
— an empty listing, or merge commits only — nothing is measured, so the
exemption, which rests on a measurement, does not reach it; nor can a listing of
250 commits, where GitHub truncates it, establish exactly one, so there the
title is judged at any count and its refusal claims no count. The pull's own
count is not that number: on a since-deleted harness (2026-11-24) one authored
commit plus the `Merge branch 'main'` that update-branch added landed the
commit's subject, while `gh pr view --json commits` and REST `.commits` both
said 2; a second pull, set up like the first but rebased by update-branch to one
commit, landed its subject too. A merge commit whose second parent is not the
base is unmeasured and left out by the same rule. The step re-fires when the
count moves: in two more pulls on that harness, a second commit pushed and a
force-push back to one each re-ran the workflow. Judging every title instead was
rejected: it reds a single-commit pull over a title that never lands, §7's
reason against failing over what the fleet cannot act on.

**A pull title's sigil is computed from the pull's commits.** (pinned by
`TestPreviewComputesTheTitleToWrite`, `TestPreviewWritesNoTitleOverATruncatedListing`
and `TestDecisionSigilIsTheHighestSigilFolded`; mutation rows
`title-real-sigil-left-below-the-commits`, `title-sigil-loses-promote-to-major`,
`title-rewrite-reaches-a-bots-title` and
`title-sigil-computed-over-a-truncated-listing`) The title a squash lands is a
copy of what the pull's commits say — the commits stay the source of the
version and the notes (§4, "A PR semver label, an aggregate squash subject and
an owned squash body are rejected") — and its sigil is the one character of it
glyph can compute: the highest among the pull's participating commits, in the
order `=` `~` `^` `!` `%`. `preview --pr --json` hands it over as
`title: {text, sigil, rewrite}` — the title as read, that sigil, and, only when
the title should change, the title to write — and writes nothing itself;
`pr-verdict.yml` writes `rewrite`, the split the sticky comment already has (the
binary computes, the step writes), so `glyph preview --pr N --json` answers the
same at a desk. It is the sigil and not the level it steps: on 0.x a `!` steps
the minor and the title still says `!`, and `%` stands above `!` because a
range holding both folds to a major that also promotes — `bump.Decision.Sigil`,
the one sigil a single commit carries to fold as the pull does. A sigil written
by hand is rewritten too when it differs, upward or downward, and no key turns
that off: a title that already says what its commits say never changes. The
rewrite does not wait for a second commit either, though a one-commit pull's
title does not land (above): it is what the pull list and GitHub's generated
notes show, and the count moves. The commits are the pull's own, the listing
`--pr` reads everywhere (§4, "`--pr` reads a pull's listing through the walk's
read-back"). Nothing is written for an `exclude_authors` author's title — the
pull's author stands in for the landed commit's, as the title lint reads it —
nor where no sigil is computed: no commit participates, or the listing sits at
GitHub's cap, past which a commit may carry a higher sigil. A pull holding a
commit no pattern claims is refused at 3 before its title is read. The reason
for all of it is the user's (2026-12-15, t-gbw1): a draft pull is opened before
its commits exist, so the sigil typed then is a guess, and a title that is
wrong should be corrected, not refused — of 325 multi-commit pulls the fleet
landed, 8 landed a subject whose sigil is below their highest commit's (§3, "A
`=` inside the quotes counts `~`"). Rejected: rewriting the mark alone (once rewritten the title
carries a sigil, and a later, higher commit leaves it behind); `lint --pr
--fix` (it gives the gate a write, and `lint.yml` runs on `pull-requests:
read`); a subcommand of its own (one more surface, help text and exit-code
contract for one computed character).

**The title mark is `?`, fixed in the binary, and is no sigil.** (pinned by
`TestSigilSiteUnderTheShippedPresets`) A title may carry `?` where its sigil
goes, to say the sigil is to be computed. The character is fixed beside the
alphabet and for the alphabet's reason (§2, "The alphabet is fixed in the
binary"), but no pattern reads it: neither preset changed, a `glyph.toml`
written before the mark needs no edit, and a commit message that carries it is
refused like any message with no sigil. Only a pull request's title is read
for it. The full-width `？` is no mark: the full-width forms of the five sigils
are ordinary violations too, and one of the six read specially would be the odd
one. Rejected, each by the user on a decision card (2026-12-15, t-gbw1): a
title with no sigil standing for "compute it" (nothing to learn, but a
forgotten sigil is then indistinguishable from an asked one, and where no job
rewrites the title the forgotten sigil the lint stops today passes); no mark at
all, the rewrite of written sigils alone (a `=` typed as a stand-in cannot be
told from a `=` meant); `.` (it reads as a punctuation slip).

**Where a title's sigil is written is asked of the pattern file.** (pinned by
`TestSigilSiteIsThePatternFilesNotThePresets` and
`TestWithSigilWritesOnlyATitleThePatternFileReads`; mutation rows
`title-mark-read-where-no-sigil-is-captured` and
`title-written-where-the-pattern-file-refuses-it`) §2 leaves the sigil's
position to the pattern file, so the binary knows none (`config.SigilSite`). In
a title a
pattern claims for the fold, the site is the byte its `semver_sigil` group
captured. In a title no pattern claims, it is the leftmost `?` which, replaced
by a sigil, makes a pattern claim the title with its sigil captured at that very
byte; a `?` in the subject is prose, since no pattern captures a sigil there.
A title a pattern claims another way has no site, mark or no mark: by its fixed
`semver_sigil`, as a skip, or as unlandable. And the write is checked the same
way (`config.WithSigil`): the title with the computed sigil must itself be
claimed with that sigil captured at that byte, or nothing is written — a class
that does not admit the sigil, or a title that becomes another pattern's to
refuse.

**`lint --pr` judges a marked title by the sigil computed for it, and refuses
it only when none can be.** (pinned by
`TestLintPRJudgesAMarkedTitleByItsComputedSigil`,
`TestLintPRRefusesAMarkedTitleItCannotCompute`,
`TestLintPRLeavesTheMarkToTheRulesAroundIt` and
`TestLintAndPreviewComputeATitleOverTheSameCommits`; mutation rows
`lint-pr-marked-title-refused-as-written`, `lint-pr-uncomputable-mark-passes`
and `lint-pr-marked-title-read-off-the-whole-listing`) The title step reads the
title over the API when it runs, and a title written with the workflow's
`GITHUB_TOKEN` starts no run, `edited` included. Measured 2026-12-15 on
glyph-livefire#210: a job with `pr-verdict.yml`'s permissions rewrote the
title (run 49488601728), commit-lint stayed at its one `opened` run, and its
title step had read the title 6 s after the rewrite (run 49488601806); a
person's retitle re-ran it (run 49488782549). So a verdict on the mark as
written depends on which job ran first, and a red one is never re-run. `lint
--pr` therefore computes the sigil itself, over the commits preview computes it
over, judges the title with it in the mark's place, and says which sigil it
read in a `::notice::`. The mark is a violation (3) when the sigil cannot be
computed — a commit the fold refuses, which the range step names; no commit
that yields a sigil; a listing at GitHub's cap — and the remedy each time is to
write the sigil. A warning there was rejected: a mark that cannot be computed
is never rewritten, and would land green as a subject no pattern claims. A
title with a sigil written is judged as written, and a sigil that differs from
its commits' is no violation: the lint still enforces no title sigil (t-6cyc),
the rewrite corrects it. The one-commit exemption above is unchanged, mark or
not. Nothing guarantees a mark never lands: where no job rewrites the title —
a pull from a fork, which `pr-verdict.yml` skips, or a repository without the
caller — the lint passes a computable mark and the squash lands it (the
user's ruling, 2026-12-15: no guard against it).

**A title that opens with `Revert "` or `Reapply "` is never rewritten.**
(pinned by `TestPreviewComputesTheTitleToWrite`; mutation row
`title-rewrite-reaches-a-revert-title`) The sigil inside the quotes is a copy
of the reverted commit's subject, and rewritten it quotes a subject that never
existed. A `^` written there also makes the title one the presets refuse to
land (§3, "A revert counts as the commit it reverts"; measured 2026-12-15, a
`Revert ":sparkles:(cli)^ …"` subject under the gemoji preset: `lint --range`
exits 3), by a write that re-runs no lint, so the title would merge green and
unlandable. The two openers are git's and GitHub's own spelling, fixed in the
binary as git fixes them. A revert pull's title therefore keeps a sigil lower
than its commits', and the lint does not refuse it.

**Under `[[packages]]` the title takes the highest sigil of the whole pull, and
its scope is not touched.** (pinned by
`TestPreviewPackagesTitleTakesTheHighestSigilOfTheWholePull`) One rule for both
shapes, and one byte written. The title is attributed to no line (§4.1, "Lint
attributes only where files exist"), so there is no line whose commits alone
could decide it. Rejected: the highest sigil among the commits of the line the
title's scope names — it needs every commit's files for a title's one
character, and cannot answer for a title with no scope.

**The body says a title rewrite in one sentence.** (pinned by
`TestPreviewComputesTheTitleToWrite`; mutation row
`preview-title-rewrite-is-silent`) The write starts no run and notifies no one,
and with `edited` among the caller's types a title set back by hand is
rewritten again by the run that edit starts, so without the sentence an author
finds the title changed and nothing saying why. It names the two characters,
which are glyph's own and need no escaping, and the job, not this run: the body
is also what `glyph preview --pr N` prints at a desk, where nothing is written.
A pull whose title already carries the sigil gets the body it always got, byte
for byte.

**`pr-verdict.yml` writes the title preview hands it.** (executed by
`TestPRVerdictWritesTheTitleGlyphComputed`, README's caller held by
`TestREADMEPreviewCallerRefiresOnARetitle`; mutation rows
`pr-verdict-title-write-sent-where-nothing-is-to-write`,
`pr-verdict-title-gains-a-newline-on-its-way-to-github`,
`pr-verdict-title-opening-with-at-is-read-as-a-file`,
`pr-verdict-title-text-echoed-into-the-run-log`,
`pr-verdict-title-write-puts-back-the-wording-a-retitle-replaced`,
`pr-verdict-title-write-refused-reads-as-written` and
`readme-preview-caller-misses-a-retitle`) A step of the verdict job, between
the compose step and the upsert, sends `title.rewrite` as the pull's title. It
is the job's second write and needs nothing the first did not: the job's
`pull-requests: write` and the workflow's `GITHUB_TOKEN`, so a caller grants
nothing more and a repository adopts it by moving its pin. Measured 2026-12-15
on glyph-livefire#214, whose caller granted what README's does and called
these steps as a reusable — a copy of this file whose install steps built
glyph at the commit under test, no release carrying the field yet: a title
opened as `:test_tube:(drills)? …` over commits of `=`, `=` and `~` read
`:test_tube:(drills)~ …` 74 s later, renamed by `github-actions[bot]` (run
49521783350), and a title retitled by hand to `=` was written back to `~` (run
49522725541).

The step asks one thing of the payload, whether `rewrite` is there. Every
reason a title stays is preview's and arrives as its absence; then the step
makes no call (run 49523019099: `title: nothing to write`). The title is the
author's text, so it goes from glyph's JSON into the request's JSON (`gh api
--input`) and is never a shell word or a gh field: `-F` reads a value opening
with `@` as a file to send, a file `jq -r` wrote ends in a newline GitHub keeps
(glyph-livefire#211, the same day), and `$(…)` drops the newlines a title ended
with. None of it is echoed, because the runner reads a step's output for workflow
commands; the step's log names the sigil, which is the alphabet's.

The write replaces the whole title, and preview read that title before the
step began, so the step reads the pull again and writes only over the title
glyph read. A title retitled in between is left as it is, for the run that
retitle starts or for the next push: this run's `rewrite` is the old wording
with a new sigil, and the caller's concurrency group, which cancels this run
for the newer one, does not recall a request already sent. The read and the
write are still two requests, and a retitle between them is overwritten:
GitHub takes no precondition on the write (a `PATCH` of the pull carrying
`If-Match` is refused 400, "Conditional request headers are not allowed in
unsafe requests unless supported by the endpoint", #214). A write GitHub
refuses fails the step with gh's status, since the comment says the job writes
the title, and the upsert still runs behind it.

README's caller lists `edited` among its `pull_request` types (the user's
ruling, 2026-12-15, t-gbw1: one more line in a caller, approved as such). The
step rewrites a title only when the job runs, so without the type a title
retitled after the last push — to the mark, or to a sigil below the commits' —
keeps what was typed until the next push, and lands so when the pull is merged
first. With it, on #214, a hand retitle to `?` with no push was written to `~`
64 s later (run 49522095970). The job's own write starts no run, `edited`
included: across three writes #214's version-preview ran once per event a
person caused and never for a rename of the job's, so the rewrite does not
call itself back. A caller without the type keeps working and follows a
retitle at the next push; `edited` also fires for an edit of the pull's body
or base, and the job then recomputes a comment and a title that already
stand. Rejected, each by the user on a decision card (the same day): the write
in `lint.yml` (it turns every lint caller's `pull-requests: read` into
`write`, and a reusable declaring more than its caller grants never starts —
"`release.yml` declares `pull-requests: read`, and every caller grants it",
below); a workflow of its own (one more caller file in every repository that
adopts it).

**`lint.yml` swallows exit 3 on its annotate-only push arm alone.** Two
behaviours of the shipped workflows are contract, not implementation detail.
`lint.yml` carries a second, annotate-only arm (#140): a caller may add
`push: branches: [main]` and the same rules run over each direct push to the
default branch, but exit 3 is swallowed on that arm alone — that history is
immutable, so a red verdict there could never be made green again, and a
permanently red check trains a fleet to stop reading its own gate.

**`release.yml` hands its verdict back as outputs and withholds the draft's
URL.** The second contract behaviour is that `release.yml` hands its verdict
back as `workflow_call` outputs — `level`, `next`, `current`, `action`, where
empty means NOT COMPUTED, never "none", so a caller gates fail-safe on `""`
(#155). The draft's URL is deliberately withheld: with the API handle in hand,
auto-publishing the draft is a two-line caller step, and the human act of
publishing — the safety net everything above rests on — stays structurally out
of a caller's reach.

**`release.yml` declines an `assets` input and a `release-id` output.** An
`assets` input — files a caller built elsewhere in the run, attached by the
reusable — was requested (a private firmware repository, 2026-09-10: a Zephyr
firmware build that fits neither `app` nor `binary`) and declined; the shape for
it is the follow-up job README "Getting started" shows, over the `next` output.
Three reasons. The
reusable upserts BEFORE it builds, on purpose: a red build leaves the draft's
asset one merge stale and its notes current, and nothing ships without a human
anyway; an input fed by a `needs:` build job inverts that — a red build means
the release job never runs, so the notes go stale with the asset. An asset name
that cites the version (`<shield>-vX.Y.Z.uf2`) exists only after the verdict,
which is exactly what `next` hands the caller and what a pre-verdict artefact
cannot carry. And the premise the request rested on — that an unpublished draft
cannot be found by tag, so a caller needs the release id — is false in gh: the
REST `releases/tags/<tag>` lookup 404s on a draft, and gh falls back to the
listing. Measured on glyph-livefire's `v2.0.0` draft, 2026-09-10: upload,
`--clobber` replace and `gh release delete-asset` each resolved the draft by
tag. A `release-id` output is the withheld URL by another name and is refused
for the same reason (`TestReleaseOutputsNeverExposeTheDraftURL`).

**`release.yml` declares `pull-requests: read`, and every caller grants it.**
The walk resolves each commit to its pull and reads the pull's commits
(`GET /commits/{sha}/pulls` and `GET /pulls/{n}/commits`, §4). A public
repository answers both to a token without `pull-requests: read`. A private
one answers 403, and `glyph release` exits 4 on the first commit. A caller's
own grant is not enough, because a reusable can only downgrade the caller's
token. Under a `release.yml` that declared `contents: write` and nothing else,
as v7.0.0's does, a private caller that granted `pull-requests: read` on its
own ran with a token of `Contents: write` and `Metadata: read` (a private
firmware repository's run 34456351039 at v3.2.0, 2026-09-10; a private scratch
repository at v7.0.0, 2026-12-01). With
`pull-requests: read` declared, the same caller's token carries
`PullRequests: read` and the walk reads a squash-merged pull's commits
(the private scratch repository, 2026-12-01;
`TestReleaseDeclaresThePullReadItsWalkMakes`, mutation row
`release-reusable-declares-no-pull-read`). The price: a caller granting
`contents: write` alone, which is README's caller through v7.0.0, dies as
`startup_failure` at a pin whose reusable declares `pull-requests: read`
(the private scratch repository, 2026-12-01). A caller may grant more than its
reusable declares, so it can add the grant under its current pin, before the
pin moves. `workflow-caller-permissions` (§7) names a caller that grants less
than `release.yml` declares once the caller pins a release above v7.0.0. At or
below v7.0.0 the check is could-not-run until the pin moves (§7, "The caller
pin rule is not a latest-ness check, and a moved bound is its price").

**Three alternatives to declaring `pull-requests: read` in `release.yml`
lost.** The first is a private repository that runs `glyph release` in a job
of its own workflow, where the token carries what the workflow grants. Two
private repositories each kept a hand copy of that job (2026-09-10,
2026-11-24) beside glyph's README caller, which exited 4 on a private
repository through v7.0.0. The alternative also needed a doctor check that
fails a private repository calling `release.yml`, and that check would guard a
defect the declaration removes. The second is a composite release action,
whose steps run in the calling job. It would be a second release integration,
while the ref guard, the build and the outputs live in the reusable alone. The
third is declaring no `permissions:` at all, so that the caller's grants pass
through, which they do (the private scratch repository, 2026-12-01). The declaration
caps what the reusable's steps hold, whatever the caller grants; those steps
include third-party actions and the caller's build script. Without a
declaration, a caller that does not grant `pull-requests: read` starts and
exits 4 at run time (the private scratch repository, 2026-12-01). That happens on a private repository
alone, where no harness runs and where `workflow-caller-permissions` has no
declaration to judge the caller by.

**The grammar is the repository's file, so the reusables take no grammar
input.** (v2, superseding the 2026-08-16 flag-not-file ratification) The
reusables therefore take no grammar input at all: the binary finds `glyph.toml`
at the checkout root, the same file the hook and a developer's shell read. v1
refused per-repo config because a synced TABLE could drift from the pinned
binary. v2's config is a different object — not a copy of anything glyph owns,
but the repository's OWN grammar, versioned in its own history and read by
whatever binary its pins name. The drift the v1 stance guarded against (two
copies of one truth) has no second copy left to drift.

**The install lives in ONE composite action, `.github/actions/install`.** The
install itself — download the pinned tarball, verify it against the release's
`checksums.txt` AND its build provenance (`gh attestation verify`, fail-closed,
bounded retry), add it to `PATH` — lives in ONE composite action,
`.github/actions/install`, auto-detecting the runner's OS/arch (it serves the
Linux lint/preview jobs and the macOS release job from one file; the inline
copies it replaced had already drifted — two `linux_amd64` + `sha256sum`, one
`darwin_arm64` + `shasum`).

**The attestation is an asset of the release, so the install reads nothing from
the GitHub API.** (t-aa4e; mutation rows
`install-asks-the-github-api-for-the-attestation`,
`install-step-holds-a-token`,
`install-refuses-an-older-release-without-saying-why` and
`release-attaches-the-attestation-under-another-name`) `goreleaser.yml` attaches
the attestation to the draft as `provenance.sigstore.jsonl`, and the action
verifies the tarball with `--bundle` over that file. Without `--bundle`,
`gh attestation verify` asks the API for the attestation, and the jobs of one
repository share one API limit. On 2026-12-27 dotfiles had used its limit up:
each of the action's five attempts was `HTTP 403: API rate limit exceeded for
installation`, and `commit-lint` was red on commits it had not read (run
52063097920). Longer retries do not help, because the limit is counted by the
hour. An attestation that comes from the release it vouches for is enough: the
signature on it names the workflow that made it, and the action accepts
`goreleaser.yml`'s alone. The step has no token, so nothing in it can come to
depend on the API. Measured on glyph-livefire with `api.github.com` unreachable,
on ubuntu-latest and macos-26 (run 52541916973, 2026-12-29, with v8.1.2's own
attestation served as the asset): the action installs v8.1.2, refuses it when
one byte of the attestation is changed, and the action of v8.1.2 fails all five
attempts. The action keeps `token` as an input that it ignores, because 10
repositories pass it (2026-12-29) and an undeclared input puts an `Unexpected
input(s)` warning on each run (the same run).

v8.1.2 and older have no such asset, and the action refuses them: the error names
the missing file and says to pass a later release. Only the `version` input, or
`glyph-version` on a reusable pinned by branch or SHA, can name one; a tag pin
runs the action of its own tag. Asking the API for those releases instead was
rejected, because it would bring back the token and the 403.

**The install action installs the draft before `goreleaser.yml` publishes it.**
(t-aa4e; `TestDraftIsInstalledByTheInstallAction`; mutation rows
`release-published-without-installing-the-draft` and
`draft-host-answers-a-missing-file-as-served`) The upload and the download of the
attestation meet for the first time in a release, and a release that the action
cannot install makes `commit-lint` red in every repository whose pin moves to it.
A draft's files answer 404 at the download
URL, so a step before the install fetches them with `gh release download` and
puts a `curl` on `PATH` that answers that URL from them. Everything else is the
action as a consumer runs it. A failure leaves a draft, and a re-run lands on
it: both attempts of run 52542947110 installed the draft they had built
(glyph-livefire, 2026-12-29, a copy of the workflow that stops before the
publish). Installing the published release in a job after the publish was
rejected: it finds the same defects when the release is already the latest
one.

**glyph's own reusables reach the install action by the self-repository
reference `$/`.** glyph's own three reusables reach the action by GitHub's
self-repository reference, `uses: $/.github/actions/install` — NOT the full
`owner/repo/path@tag` form, and NOT a workspace-relative `./…`. Inside a
reusable workflow `$/` resolves to the repository the WORKFLOW FILE lives in,
glyph, at the commit the caller pinned, with no checkout (GitHub changelog
2026-07-30; runner 2.336.0+; measured on glyph-livefire #135, 2026-10-27: the
verdict job downloaded `akira-toriyama/glyph@<the pinned sha>` and ran the
action from it). A `./…` resolves against the CALLER's workspace instead, never
the reusable's own repo, which is why the reusables once checked glyph's tree
out at runtime (`actions/checkout` of `job.workflow_repository` at
`job.workflow_sha` into `.glyph-action`) before a `./.glyph-action/…` could find
the action — and zizmor 1.30+ reports every such `./…` as `self-repository`; the
checkout goes with it.

**Two tools gate the `$/` form: zizmor's version and an actionlint waiver.**
zizmor below 1.29 cannot parse `$/` at all (the hub's pin moved to 1.29 first,
t-fzhx), and actionlint 1.7.12 reports it as a `uses:` with no ref, so
`.github/actionlint.yaml` waives exactly that message
(`TestNoWorkspaceRelativeUses` holds the waiver to the message and the tree to
`$/`).

**The installed binary's version is derived from the caller's pin.** The binary
version is derived from `job.workflow_ref` (the tag the caller pinned), so it
cannot drift from the workflow revision — replacing a hand-bumped
`glyph-version` default that did drift once (lint.yml sat at v0.4.0 through the
v0.5.0 tag while callers pinned @v0.5.0); `internal/workflows` tests guard both
the single-source install ("The install lives in ONE composite action", above)
and the derived version.

**The tag-time notes rule lives in the composite action
`.github/actions/release-notes`.** The tag-time notes rule (§4, the escape tag's
own release) lives in a second composite action,
`.github/actions/release-notes`, for the same reason (t-4fpn) as the install
action. `goreleaser.yml` runs it over the binary it just built
(`uses: $/.github/actions/release-notes`, the same self-repository reference —
which costs actionlint's check of the step's `with:` keys against the action's
inputs, read for `./` only; `TestGoreleaserRendersItsNotesThroughTheAction` pins
the keys on both sides instead); a repository that cuts tags by hand runs it
over the binary the install action verified, by full path at a release tag.
`internal/workflows` runs the action's step over a stub glyph for every exit,
and holds `goreleaser.yml` to running the action rather than a walk of its own.
When t-4fpn measured the fleet (2026-10-26, against the v6.0.0 asset), six
repositories that cut tags by hand — cifail, furrow, mergeprobe, pare, prq,
rundiff — each carried their own copy of the step. Every copy resolved the
predecessor with `git describe --tags --abbrev=0 HEAD^`, an ancestry walk to the
nearest tag that takes a release candidate as the base (v3.3.0-rc.2 for v3.3.0,
where `below:` walks from v3.2.0; furrow's `--exclude '*-*'` variant matches
`below:`), and every copy failed the job on `3`, leaving an escape tag with no
release assets, while #306 had fixed glyph's own copy alone on the premise that
it was the only one. The action is built to replace them; each adopts it by a
request task.

**Two checks bracket the install's download: a release-tag input and the
reported version.** (t-vw55; both checks run in
`TestInstallActionInstallsOnlyWhatItVerified`; mutation rows
`install-fetches-a-version-that-is-no-release-tag`,
`install-refuses-a-release-candidate`,
`install-trusts-a-binary-that-reports-another-version`,
`install-version-input-reopens-a-workflow-command`,
`install-version-refusal-leaves-the-binary-on-path`,
`install-compare-takes-a-same-prefix-stamp` and
`release-binary-reports-its-version-without-the-v`) Before the download, the
`version` input must be a release tag — `vX.Y.Z`, or `vX.Y.Z-<pre-release>`,
since the reusables install release candidates by design — so `latest`, a v-less
`1.0.0` or a typo is refused as the input it is instead of surfacing as a curl
404 on a URL nobody published. After the checksum and provenance gates, the
binary is extracted to a staging directory and asked `version --json`, and only
one reporting the requested tag reaches `PATH`: checksums and provenance prove
who built the tarball, not which version it is, and Go's `-X` ignores a stale
symbol in silence, so a release whose stamp missed would install a binary
reporting `dev` at exit 0. `.goreleaser.yaml` stamps `{{.Tag}}`
(`TestLdflagsNameTheRealVersionSymbols`), so build.sh, `go install` and the
release asset agree on `vX.Y.Z`.

**A consumer that wants only the CLI references the install action by full
path.** A CONSUMER that just wants the glyph CLI on a laptop-in-CI (e.g. a macOS
`swift package diagnose-api-breaking-changes` gate that also reads
`glyph bump --range "$BASE..HEAD" --json | jq -r .level` — the same rules, no
gate reimplementing the convention) references the action the ordinary way, by
full path pinned to a release tag:

```yaml
- uses: akira-toriyama/glyph/.github/actions/install@vX.Y.Z
  with:
    version: vX.Y.Z              # the tag you pinned above
- run: glyph bump --range "$BASE..HEAD" --json   # exit 1 on a none verdict — handle it
```

The action needs no permission and no token.

## 7. Repository preconditions (`glyph doctor`)

**`doctor` machine-checks the repository configuration glyph never observes.**
Everything above assumes repository configuration glyph never observes: that the
repo squash-merges, that the squash subject and body policy leave a subject the
repository's patterns can classify on `main`, that a caller pins a concrete tag.
When one of those drifts nothing turns red — the workflows are green and the
verdict is simply computed over a repository that no longer matches the model.
The 2026-07-21 fleet measurement found 31 of 34 non-archived repos allowing
merge commits and rebase merges, and `glyph-livefire` sitting on
`squash_merge_commit_title = PR_TITLE` /
`squash_merge_commit_message = PR_BODY`; nothing detected either until a human
ran `gh api` by hand. `doctor` is the machine-checkable half of that, and the
prevention side of t-7zt7 (a merge-commit PR vanishing from the release walk).

**The doctor checks follow no vocabulary, and they guard two layers.** Three
checks read the CONFIG: `glyph-toml-loads` — `glyph.toml` exists at the
checkout's top level and loads, v2's config-first invariant, which until this
check had no machine verification anywhere (the fleet reality it exists for: a
repository whose pin moves before its config exists fails every gate at exit 2,
with nothing having said so in advance) — and the two package checks §4.1
argues, `package-paths-exist` and `root-line-tags`. The rest guard the WALK
(squash policy, pins, hooks), which is grammar-free since v2: every walk
precondition holds whatever the repository's `glyph.toml` says.

**Doctor's shape is independent checks → one report object → an exit on the
aggregate.**

**Doctor is read-only, always.** A diagnostic that mutates cannot be run
casually, and this one is meant to be.

**Each doctor finding carries a stable id, both values, what breaks and its
fix.** Each finding carries a stable kebab-case id (branch on that, never on the
prose), the observed and expected values, what breaks, and the concrete command
or edit that resolves it — a `gh api -X PATCH` only for the repository-settings
checks.

**Doctor's checks are independent, and `unknown` is not `fail`.** Independence
is structural: one unreadable input degrades *that* check to `unknown` and no
other, and `unknown` is deliberately distinguishable from `fail` — "we could not
check" is not "it is fine", so neither exits 0.

**Doctor draws the line between `fail` and `unknown` on what the API said.** The
line between the two is drawn on what the API **said**, not on whether the call
returned an error (`github.IsRepoRefused`). A 401, a 403 that is no rate limit
and a 404 from the repository read are answers about the credential — it is
rejected, it is refused this repository, or there is no such repository *for
this credential* — and fail at `3`, with a credential to configure as the fix. A
rate limit, a 5xx that outlived the retry schedule, a dead socket or a body that
would not parse is no answer at all: nothing about the repository was observed,
so it is `unknown` at `4`, the same code every other glyph command gives that
failure, and the fix is to re-run. Collapsing the two the other way made a
transient GitHub outage tell the fleet's CI wrappers — which branch on
`jq -e '.error.code == 3'` to hard-fail and treat everything else as retryable
infra — that the repository was misconfigured, and never retry. Drawing the line
at the 404 alone told them a rejected token was retryable infra, and reported it
as "GitHub did not answer" (measured at 2f9428a). A verdict command still exits
`4` on a 401 (`bump --pr`, measured 2026-11-04): for it a read failed, while
doctor was asked whether this credential can read the repository. A rate limit
is told from a refusal on the answer itself: a primary limit carried
`X-RateLimit-Remaining: 0` and no `Retry-After`, a permission 403 a nonzero
count (both measured against api.github.com on 2026-11-04: the anonymous search
budget run dry, and a repository's Actions permissions read without the grant),
and GitHub documents a secondary limit as carrying `Retry-After`, the count at
0, or neither and only its message, so any of the three keeps it on the
no-answer side (`TestRepositoryClassifiesAnAnswerApartFromNoAnswer`). The
settings checks that never ran take their remedy from the same split: they told
a 502 to fix the credential beside a token check telling it to wait
(`TestDoctorSplitsTheRepoReadOnWhatTheAPISaid`, mutation rows
`doctor-reads-a-credential-answer-as-no-answer`,
`doctor-reads-any-403-as-a-credential-answer` and
`doctor-settings-tell-an-outage-to-fix-the-credential`).

**The severities below are the argued part of doctor.**

**`glyph.toml` missing or unloadable ⇒ fail.** The verdict commands exit `2` on
a missing config because for *them* the invocation was the mistake — the caller
assumed a v2 repository. `doctor` was asked whether the repository satisfies
glyph's preconditions, and an observed absence is the honest answer no: the
whole gate is down, at `3` like every other violated precondition. A file that
exists but does not load is the same failure carrying the loader's own error
(the loader rejects rather than repairs — no silent none).

**A non-file `glyph.toml` path ⇒ fail, with the missing file's fix behind a
removal.** (t-zvax; `TestConfigNotARegularFileIsAFailure`, mutation rows
`doctor-grades-a-non-file-glyph-toml-could-not-run` and
`doctor-tells-a-non-file-glyph-toml-to-edit-its-keys`) A path that holds
something other than a regular file — a directory, a named pipe, a socket, a
device, or a symbolic link that resolves to no file — is the same failure: the
loader stats it and never opens it, so what is there was observed, and the fix
is the missing file's behind a removal. Before the stat a directory graded
`unknown` with "fix the file permissions" as its fix, and a named pipe hung
`doctor` in the read (measured 2026-10-20 at `ec53ed3`). Read through `os.Stat`
alone (the state mutation row
`config-stat-reads-a-broken-link-as-missing-or-unreadable` restores), a looping
link, one through a file or one to an over-long name grades `unknown` with that
same fix, and a link to nothing fails with the missing file's fix, which
`glyph init` refuses.

**Only a `glyph.toml` that was never observed is `unknown` at `4`.** Only
content that was never *observed* — a read the filesystem refused (permission
denied, an I/O fault), no top level to resolve the path against — is `unknown`
at `4`.

**`allow_squash_merge` false ⇒ fail.** *Not* because only a squash commit
resolves — every style does (`glyph doctor --help` states the mechanism, §4 the
walk). What squash-off removes is not a fallback — it is the guarantee that a
pull request is resolved all-or-nothing: a squash-merged pull is either expanded
or fallen back on, while every multi-commit landing has a partial state.
Measured (`TestSinceTagMergeCommitReproducesVerdictWhenFullyDark`): fully dark,
a merge-merged pull reproduces its live verdict (`minor` either way); with only
the merge point at 422, the same repository is a lost pull — an incomplete walk,
which `release` refuses at exit `4` (§4) and `bump`/`notes` report at two
warnings. A rebase splits them the other way: it writes new shas that appear in
no pull's listing, so a replayed commit classified during the lag is folded in
again when the last one expands the pull. Which failures reach the fallback at
all is §4's rule (a 422 only).

**A dark API under squash costs one wrong level on one pull, versus a whole pull
lost.** The cost of a dark API under squash is that a squash of TWO or more
commits besides merge commits carries the PR title, so the fallback reads one
subject the range walk never saw. Measured `minor` → `patch`, and `minor` →
`none` for a title with no gitmoji —
`TestSinceTagSquashMultiCommitDivergesWhenAPIDark`,
`TestSinceTagNonGitmojiPRTitleCountsNoneWhenDark`.

**`lint --pr` gates the PR title a dark squash fallback reads.** `lint --pr` is
the PR title's own gate — CONTRIBUTING ratifies the title as a commit subject
and lint.yml runs it beside the range — so the fallback now reads a *linted*
subject, though only as reliably as the gate's trigger re-fires on a retitle,
which takes `edited` in the caller's `types:`: GitHub's default list leaves it
out (`TestLintCallersRefireOnARetitle`).

**`allow_merge_commit` / `allow_rebase_merge` true ⇒ advice, not failure.** With
the walk expanding merge commits correctly a merge commit costs no bump while
the API answers, and none at full darkness either — the branch commits are on
`main` and classify themselves. What is left is the squash-only house convention
plus one *loud* window per style: an unresolved merge point (API lag) is a lost
pull that stops `release` at exit `4` until the re-run resolves it (§4), and a
rebase whose listing the walk cannot align against what landed — one that
dropped a commit it was asked to replay, already upstream or rebased empty — can
still fold a replayed commit in twice during the lag. Neither is the silent
wrong verdict `fail` is reserved for. A rebase merge was never lenient either —
the last replayed commit expands the whole PR through the API and an unknown
`:code:` inside it hard-fails exactly as a squash's would, while the earlier
replayed commits resolve as *covered* and are skipped; it costs one round-trip
per replayed commit and the dedup key, not strictness. Failing over settings
glyph handles correctly would train the fleet to ignore the report, which is the
one failure mode a voluntary check cannot survive. *Allowing* a second method
leaves squash there for the traffic that matters — which is why this is advice
while turning squash **off** is a failure. A merge commit *used* to be data loss
(the walk dropped every commit with 2+ parents before resolving it, so the PR
vanished — t-7zt7).

**The merge-commit advice holds only while the walk expands merge commits and a
lost pull is loud.** The merge-commit severity is downstream of that fix, the
walk expanding merge commits correctly: revert the fix and it must move back to
`fail`. It is downstream of the *loudness* too — advice only holds while a lost
pull stops `release` at exit 4 and `bump`/`notes` name it (§4); silence either
and this severity moves to `fail` with it.

**The squash title/message policy ⇒ fail.** `PR_TITLE` hands the PR title to
*every* squash, single-commit PRs included, so `main` fills with subjects the
repository's patterns cannot classify — and while GitHub has not indexed the
squash (the lag arm, right after a push) §4's fallback judges exactly that
message and counts none, so the bump is lost. `PR_BODY` drops the per-commit
list that is the only offline record of a PR's pre-squash types.

**Workflow pins ⇒ fail on any non-`vX.Y.Z` ref, scanned in the LOCAL checkout.**
Whether the pin is the *latest* release is deliberately NOT checked:
`glyph-pin-audit.yml` in `akira-toriyama/.github` already owns that question
fleet-wide, and a second implementation would be a second source of truth.

**The pin scan reads the YAML node tree a parser builds, never the file's
text.** `workflow-glyph-pins` and the three caller checks read each workflow and
action file through `go.yaml.in/yaml/v3`, as nodes and never as decoded values:
an alias is a node pointing at its anchor, a merge key `<<` is a key nothing
merged, and a key written twice is two entries. A line reader came first, on two
grounds: no dependency in the binary every fleet gate runs, and no second parser
to part from the one Actions runs. Three inspections out of four then found it
answering zero references, exit `0`, for valid YAML that ran glyph off a moving
ref — a `\"` inside a double-quoted scalar, a quote character inside a plain
one, a quote behind a tag or an anchor — because a reader of lines cannot know
where a scalar begins. Each fix narrowed what the reader claimed, and v7.0.0
shipped it naming three limits and two measured spellings that still answered
zero (t-gmnv, t-tv6g).

**The parser is `go.yaml.in/yaml/v3`; v4 lost on how it reads `! <<`.** v3
because cobra already requires its module (it stood in the module graph at
v3.0.4 before doctor imported it), it has no dependency of its own, and its node
keeps the line, the anchor and the tag a check reports by. v4.0.0, the module's
current major, was measured beside it over 688 workflow files (2026-11-30, the
t-tv6g inspection; both pass this package's tests, the wording of one refusal
aside). It reads files v3 refuses — YAML 1.2's `\/` escape, an implicit key past
1024 characters, text after a `...` marker — refuses one v3 reads, an alias of
an anchor in an earlier document, and names the line of more of its refusals. It
lost on six files: a plain `<<` behind the non-specific tag (`! <<`) is the
merge key to v3 and to PyYAML and a string key to v4, so on v4 a caller behind
one was judged by the keys it spells (the artifact check passed three callers
whose written-out twins fail), and `binary: ! null` is null to v3 and the string
`null` to v4. What GitHub reads there was not measured, and v3's is the reading
the merge-key rule below was measured against. Moving to v4 means ruling those
two readings first; the reader's tests judge the rest.

**A pin-scan reference is a scalar under a `uses` key, in any mapping of the
file; nothing else is one.** A reference is a scalar in the value of a mapping
entry keyed `uses`, in any mapping of any document, whose text names the glyph
repository. The parser says what the key and the value are, so every spelling
GitHub Actions was measured running is read as the one it is: the key plain,
quoted or explicit (`? uses`); the value plain, quoted, a block scalar or an
entry of a flow mapping on one line or several; behind an anchor or a tag; an
alias, resolved to its anchor and reported at the `uses` key that runs it
(four pulls on a since-deleted harness, 2026-11-24, each at step and at job level;
`TestScanUsesReadsEverySpellingTheParserDoes`). The scan's trap is that a
`uses:`-shaped line need not be an executing step: every reusable ships a
COMMENTED caller stub containing `uses:` and a version that is never the live
pin (glyph's own carry the `@vX.Y.Z` placeholder; read comments and glyph
reports that version as a pin), and a fleet-sync step *writes* stubs from a
`run: |` heredoc. Neither needs a rule of its own: a comment is no node, and the
heredoc is the text of one scalar under `run`. Glyph-shaped text anywhere else —
another key's value, a mapping key, a list item, an anchor no `uses` aliases —
is no reference and no gap either
(`TestScanUsesReadsNoReferenceOutsideAUsesValue`); the line reader answered
could-not-run, exit `4`, over text nothing ran.

**A `uses` whose value is a collection has every scalar in it judged.** GitHub
takes a string there; whether it refuses a file whose `uses` is a sequence or a
mapping was never measured, and judging every scalar under the key claims
nothing about that: `uses: [akira-toriyama/glyph/…@main]` fails as a moving ref
rather than passing as zero references (mutation row
`doctor-pin-scan-reads-a-collection-under-uses-as-absent`). For the same reason
every document of a file is read, and every entry of a key written twice — a
`uses`, a `with:` and an input of it alike: which one a workflow parser keeps is
not doctor's to guess, and graded by its last entry alone, `binary: probe` above
`binary: ''` passed as naming nothing (mutation rows
`doctor-yaml-reads-only-the-first-of-a-key-written-twice` and
`doctor-caller-artifact-grades-only-the-last-of-an-input-written-twice`).

**A file the parser refuses is could-not-run in every workflow check, never
searched as text.** The detail names the path and carries the parser's own
error. What GitHub does with such a file is not doctor's to guess, and a search
of its text for references is the line reader again; a file doctor's parser
refuses and GitHub's accepts is loud at `4`, never a silent pass. A defect
observed in a file that parses still fails beside it
(`TestAFileTheParserRefusesIsUnreadNeverSearched`; mutation rows
`doctor-yaml-reads-a-file-the-parser-refuses-as-empty` and
`doctor-pin-scan-drops-an-action-file-the-parser-refuses`). The price is the
parser's own strictness. Refused, measured 2026-11-30: a tab in indentation or
before a whole-line comment, an alias no anchor defines, `if: >0` (a block
scalar header whose indentation indicator is 0), and two things YAML 1.2 allows:
a `%YAML 1.2` directive (the parser takes 1.1 alone) and the `\/` escape in a
double-quoted scalar. The line reader answered such a file from its lines: a
moving ref below `if: >0` or behind a `%YAML 1.2` directive was exit `3` at
v7.0.0 and is `4` now.

**Doctor's parser is not GitHub's, and the one difference measured is the merge
key.** The two are different programs. On the spellings above they read the same
files alike; they part on one: Actions refused a merge key `<<` at job and at
step level, in block and in flow form (measured 2026-11-24 on a since-deleted
harness), where the YAML parser tags a
plain `<<` and merges nothing into the node tree. Doctor merges nothing either.
The pin scan needs no rule for it — a `uses` a merge key would hand a job is
read where it is written, at its anchor — and the caller checks answer
could-not-run ("A call read through a merge key", below). No other difference
between the two parsers was measured, so none is claimed absent: a file they
read differently is the limit of this design, and no test here holds it.

**A `uses` value is read with each run of whitespace as one space, and
whitespace inside its ref is a failure of its own.** A literal block scalar
(`uses: |`) keeps a trailing line break that Actions drops (measured 2026-11-24
on a since-deleted harness), so the ends
of the value carry no whitespace when it is judged, and a line break inside it
is a space, which keeps a Details line one line (mutation row
`doctor-pin-scan-keeps-the-line-break-of-a-literal-block-uses`). A ref that
still holds whitespace is no git ref, and is failed as that, never called a
moving one (mutation row
`doctor-pin-problem-calls-a-ref-holding-whitespace-a-moving-ref`): YAML folds a
plain scalar written over two lines, so `uses: …@v7.0.0` above a deeper line
`more` is the one string `…@v7.0.0 more`. The line reader read the value up to
the whitespace and passed that pin (measured with the v7.0.0 reader,
2026-11-30).

**The pin scan's owner/repo match is case-insensitive because GitHub's
resolution is.** `Akira-Toriyama/glyph/…@main` executes, and a case-sensitive
scan called that repository clean.

**The pin scan reads the workflow files and every action metadata file, and
nothing else.** The scan reads the two places a glyph reference executes from,
and nothing else: the workflow files (`.github/workflows/*.y[a]ml` — GitHub
reads workflows from that directory alone, so a published reusable is there too)
and every action metadata file (`action.yml` / `action.yaml`) at any path
(`TestCheckWorkflowPinsScansCompositeActions`; mutation rows
`doctor-pin-scan-blind-to-composite-actions`, re-derived onto the listed files,
and `action-files-miss-the-yaml-spelling`, which holds the pathspec). GitHub
runs a composite from wherever it sits — `uses: ./tools/installer` in this
repository's own runs, `owner/repo/<path>@ref` (a root `action.yml`:
`owner/repo@ref`) in a consumer's — and a moving ref inside a published action
changes under every consumer at once while no consumer's doctor can see it: the
ref is not in the consumer's tree. Following the workflows' local `uses: ./…`
references instead was rejected: it never reaches a published action nothing in
the repository calls (the hub's `actions/*`), and the references it would follow
include runtime self-checkouts that are not in the tree at all
(`./.go-bite-hub/…`; glyph's own reusables did the same with `./.glyph-action/…`
until t-fzhx moved them to `$/`). The scan once stopped at `.github/actions`
because that is where the first measured miss sat; nothing makes an author keep
a composite there either, and a checkout whose `tools/installer/action.yml` and
root `action.yml` pinned `@main` passed (measured at adfc5e1 by the D2b ruling;
mutation row `doctor-pin-scan-reads-only-github-actions`).

**The pin scan lists action files by git, never by walking the filesystem.** The
action files are listed by git — tracked, the tracked files of an initialized
submodule included, plus untracked files no ignore rule excludes — resolved in
`internal/cli` beside the hooks directory, never by walking the filesystem,
whose "any path" includes what is not the repository: dependency checkouts under
ignored build directories can carry action files whose pins are someone else's,
and sill's ignored `.build` held 280,803 entries, a 2.9 s walk where git
answered in 20 ms (the ruling's measurement, 2026-09-29;
`TestActionFilesListsWhatGitCounts`,
`TestDoctorPinScanReadsEveryActionFileGitLists`).

**The action-file scan takes two git listings, so a submodule's composite is
read.** The action-file scan takes two listings because git refuses
`--recurse-submodules` beside `--others` ("unsupported mode"), and a submodule's
composite is code the checkout runs — the filesystem walk caught one under
`.github/actions` that a single listing missed (the D2b review's measurement;
the `action-files-skip-submodules` row re-breaks it).

**A failed action-file listing leaves the pin check `unknown`; a sparse entry is
unread too, a deleted tracked file an observed absence.** When git cannot list
the action files the check is `unknown`, like any unread input; a
sparse-checkout entry, tracked but never put on disk, is unread too, while a
tracked file the working tree deleted is an observed absence, as the workflows
directory's is under a git-named root (mutation rows
`doctor-pin-scan-reads-a-deleted-action-as-unread` and
`doctor-pin-scan-reads-a-sparse-entry-as-deleted`).

**A defect in a read action file outranks an unlistable workflows path.** A
workflows path the filesystem will not list leaves the action files read all the
same: a moving ref in one fails at `3` with the listing failure in its details,
since a defect observed outranks a blind spot beside it, and only clean action
files leave the check `unknown` (a regular file at the path exited `4` with them
unread, measured at 2f9428a;
`TestCheckWorkflowPinsReadsTheActionFilesPastAnUnlistableDirectory`, mutation
row `doctor-pin-scan-lets-an-unlistable-directory-outrank-a-defect`).

**The pin scan judges a test-fixture action file like a published one.** The
price of "any path": an action file kept as a test fixture is judged like a
published one — which it is, since GitHub runs it for anyone who names its path.

**A credential that cannot write releases ⇒ advice (`token-repo-write`).** Only
`glyph release` writes; every read command is unaffected, and doctor must not
red the fleet's read-side wiring over a command a repository does not use. The
check answers from the same repository read as `token-repo-read` — glyph never
infers a scope the API did not report — and its value is timing: without it the
403 lands only after the release walk has already spent its API budget.

**A caller granting less than its reusable declares ⇒ fail
(`workflow-caller-permissions`).** The one failure class NO runtime diagnosis
can see, glyph's included: the run dies as `startup_failure` before any job — no
step, no exit code, nothing red in the caller's own YAML (measured,
`.github#186`). Reading the checkout's workflow files is the only vantage point
that works, which is doctor's.

**The caller-permissions check has two boundaries, both against crying wolf.** A
caller with no `permissions:` block anywhere is not judged (the repository
default may be fine, and doctor cannot see it), and grants are unioned across
workflow and job level (a sibling-job grant could in principle false-pass — the
pin check's own documented trade, made for the same reason).

**A caller omitting an input its reusable marks required ⇒ fail
(`workflow-caller-inputs`).** The other member of the same startup-death class,
and the quieter one: GitHub surfaces NO error anywhere for it — not in the run,
not in the check suite, not in the API (measured 2026-08-26 on a since-deleted
harness: three pushes, three silent `startup_failure`s). The required-set is a table mirroring
the shipped reusables' `workflow_call.inputs`, held lockstep by test exactly as
the permissions table is — empty since `install-notes` became optional after
v6.1.0, so the check's judging is kept live by a fixture table in its tests.

**An unreadable workflow file leaves both caller checks `unknown`; a defect in
a read one still fails.** Both caller checks read every workflow file, and one
they cannot read leaves them `unknown`, never skipped: skipping it once turned
`chmod 000` on a failing caller into a pass whose observation claimed no caller
existed — the pin check's own unknown did not cover it, because that one answers
whether a ref is concrete, not whether a caller starts. A defect observed in a
file that was read still fails (`TestCallerChecksNeverPassOverAnUnreadableFile`,
mutation row `doctor-caller-checks-skip-an-unreadable-file`).

**A `release.yml` caller naming `app` or `binary` on a repository that declares
`[[packages]]` ⇒ fail (`workflow-caller-artifact`).**
(`TestCallerArtifactOutcomes`; mutation row
`doctor-caller-artifact-blesses-a-packages-repository`) The reusable refuses the
same pair (§4.1, "`release.yml` refuses its artifact inputs when the repository
declares packages"), so the run is red on every push until the input goes;
doctor reads the same two facts — the value the caller's `with:` gives the
input, through the inputs check's reader, and the loaded `glyph.toml` — and
names the pair before the push.

**The artifact check names an input by its value, not its key.** The value, not
the key, because the reusable asks `inputs.app != '' || inputs.binary != ''`: an
input with no value or an empty quoted one is `""` at run time and is not named
(a key-presence check failed a caller the reusable ran green on a since-deleted
packages harness: `binary: ""` on 2026-11-08 and a bare `binary:` on
2026-11-15), and so is YAML null spelled out — `~`, `null`, `Null`, `NULL`
unquoted (measured 2026-11-15; quoted, each is a string and is named; mutation
rows
`doctor-caller-artifact-fails-an-empty-input` and
`doctor-caller-artifact-fails-a-spelled-null`).

**The caller checks read a call's job from the pin scan's node tree.** A call is
a mapping whose `uses` names a file under glyph's `.github/workflows/`, or a
mapping whose merge key hands it that `uses` ("A mapping whose merge key hands
it a call's `uses`", below). Both are found from the pin scan's own answer, so
no caller check reads a call the others do not. A call's `with:` is the `with`
entry of the mapping that is the call: its keys as YAML reads them (`"binary"`
is the key binary), in block or flow form, an alias resolved to its anchor.
`permissions:` is read the same way, wherever a mapping holds the key. A job
written as a flow mapping is the mapping its block twin is
(`TestCallerChecksJudgeACallHoweverItIsSpelled`: each spelling graded against
the plain control, which all three checks fail). The line reader read two forms
of `with:` and answered could-not-run for every other and for every flow-mapped
job; before that, read as text, a quoted key and `with: *w` passed callers that
name `binary`, and a flow-mapped `write-all` caller failed as granting nothing.

**An input's name in `with:` is matched without regard to case, because GitHub's
matching is.** GitHub hands a reusable the value under a `with:` key that spells
an input's name in any case. `Binary: probe` reached `release.yml@v8.0.0` as
`binary`, and the reusable refused the run on a repository that declares
`[[packages]]` (on a since-deleted packages harness); `Install-Notes: x`
satisfied a required `install-notes` (glyph-livefire run 48281181866; both
measured 2026-12-09). Matching the key as written, the artifact check passed the first
caller at exit `0` (measured at `53bc306`). Matched as written, the key also
made the inputs check fail the second caller for a reusable that requires
`install-notes`, though GitHub starts that caller. No reusable requires an
input today, so no released doctor printed that failure. The reader the two
checks share therefore keys each entry of `with:` by its name in lower case,
and a Details line names the key as the caller spelled it. One input under two
spellings is that input written twice: GitHub refused such a file (`'Binary' is
already defined`, glyph-livefire run 48281164971), and doctor grades every entry,
as it does for any key written twice (`TestCallerArtifactOutcomes`,
`TestCallerInputsOutcomes`, `TestJobWithReadsEveryFormYAMLDoes`; mutation row
`doctor-caller-with-matches-an-input-by-the-case-of-its-key`).

**Every other key or permission value a workflow check reads is matched as
written, because GitHub refuses it in another case.** GitHub named each of
`With`, `Uses`, `Permissions`, a scope written `Contents` and the scalar
`Read-All` an unexpected value and refused the workflow file (glyph-livefire runs
48281168153, 48281171287, 48281174010, 48281176006 and 48281179691,
2026-12-09). `contents: Read` failed the run before any job (run 48281177983).
GitHub runs nothing from such a file, so a `Uses` that doctor reads as no
reference and a `With` it reads as no input hide nothing that executes.

**A call read through a merge key is could-not-run in every caller check.** A
merge key `<<` in the calling job's mapping, in its `with:` or in a
`permissions:` mapping — whose grants are unioned over the file, so one such
block leaves every call in it unread — is `unknown`: GitHub refused the key
where it was measured, the parser merges nothing, and the keys doctor would
judge are not the ones the anchor holds. Only a plain `<<` is one, written out
or reached through an alias of an anchored `<<` (`*mk : *w`, which PyYAML merges
through); a quoted `"<<"` is a string key. The job's own merge key is weighed
before the no-`permissions:`-block exemption, which speaks for the calls doctor
read (`TestAMergeKeyIsCouldNotRunInEveryCallerCheck`,
`TestCallerPermissionsWeighsAMergeKeyBeforeTheExemption`; mutation rows
`doctor-caller-checks-judge-a-job-through-its-merge-key`,
`doctor-caller-with-reads-through-a-merge-key`,
`doctor-caller-perms-reads-grants-through-a-merge-key`,
`doctor-yaml-takes-a-quoted-key-for-a-merge-key` and
`doctor-yaml-reads-an-aliased-merge-key-as-a-plain-key`). Where the pinned
release requires no input the inputs check does not read `with:` at all, so a
merge key there is no gap for it.

**A mapping whose merge key hands it a call's `uses` is that call too, and
could-not-run.** The caller checks count a call for each mapping whose merge key
names a mapping that holds a call's `uses`, and the merging mapping is that
call's job. The merge key names that mapping in any of these forms: an alias of
an anchored job (`<<: *call`), an entry of a sequence that is the key's value, a
mapping written out as the key's value, or a mapping reached through a second
merge key. The merging mapping holds the merge key, so every caller check
answers could-not-run for it. The mapping that holds the `uses` is judged as
well, by the keys it spells. When calls were counted at the anchor alone, a job
written `<<: *call` beside `with: { binary: probe }` was no call: the anchored
job passed, and the `binary` went unread at exit `0` on a repository that
declares `[[packages]]` (measured at `4f6e521`, 2026-12-08). A mapping that
spells a `uses` of its own is handed no call, because its own key is the one a
merge keeps (`TestACallAMergeKeyHandsAMappingIsCouldNotRunInEveryCallerCheck`;
mutation rows
`doctor-caller-checks-read-a-job-handed-its-uses-by-a-merge-key-as-no-call` and
`doctor-caller-checks-hand-a-merged-uses-to-a-job-that-spells-its-own`).

**A `with:` value is graded as the scalar YAML reads; one the checkout does not
hold is `unknown`.** The value is the parser's: a comment is no part of it
wherever it sits — under `binary: # which tool` the next line is the value, and
read behind the comment it passed a caller the reusable refused (measured
2026-11-15 on a since-deleted packages harness;
`TestJobWithHandsTheValueYAMLReads`) — a block scalar's value is
its text, and an alias is its anchor's node. Empty is YAML null (the absent
value and the four spellings measured, which are the plain scalars the parser
resolves to `!!null`) or an empty string. `unknown`, the grade both other caller
checks give what they cannot read, is a value the checkout does not hold: a `${{
}}` expression, a value under an explicit tag (what GitHub hands an input
written `!!null probe` was never measured) and a collection, with a non-empty
literal beside it still failing (mutation rows
`doctor-caller-artifact-fails-an-expression`,
`doctor-caller-artifact-grades-a-value-under-an-explicit-tag` and
`doctor-caller-artifact-grades-a-collection-as-empty`).

**The artifact check has no pin rule: the artifact pair is wrong at every pin.**
No pin rule: one artifact has no line to attach to at any release, so the pair
is wrong at every pin — which is also why the check's text never says where in
the run the refusal lands (after the drafts are rewritten through v6.1.0, before
the verdict from the next release on).

**The artifact check is `unknown` over an unloaded `glyph.toml` or unread
workflow, and passes without `[[packages]]`.** Unknown when `glyph.toml` was
not loaded (the config check owns that) or a workflow file could not be read; a
repository without `[[packages]]` passes with nothing to judge.

**Both caller checks judge a caller at the release it pins, or answer
`unknown`.** Both caller checks judge a caller at the release it pins, and only
where this binary can speak for that release — any other caller is `unknown`,
never a verdict. GitHub starts a caller against the reusable at the caller's
`@ref`; the two tables mirror the reusables of the tree this binary was built
from. They are one object only while the declarations hold still, and they have
moved. Read with the checks' own parsers at every release tag (33 on 2026-09-29,
and confirmed with an independent YAML parser by the ruling's review),
`lint.yml` gained `pull-requests: read` at v2.0.0 and `release.yml` stopped
requiring `app` at v0.8.0 and `install-notes` after v6.1.0. A repository whose
release is the notes has nothing to install, and the placeholder footer it had
to pass to satisfy the input was the first thing a README-only adopter tripped
on (measured 2026-11-04 on a since-deleted harness; an empty input reaches
`release` as an empty `--footer-file`, for which it appends nothing,
`TestReleaseEmptyFooterAppendsNothing`). `release.yml` gained
`pull-requests: read` after v7.0.0 (§6, "`release.yml` declares
`pull-requests: read`, and every caller grants it").

**Both caller checks judge a pin above its row's bound and, for a stamped build,
not above the build's own release.** Each table row also names the newest
release whose reusable declared otherwise (`After`, verified against glyph's own
tags by `TestCallerDeclarationBoundsMatchReleasedTags` — all 34 plain tags
through v4.3.0 on 2026-10-05), and a caller is judged when it pins a release tag
above its row's bound and — for a stamped build, which knows its own release —
not above that release (mutation row
`doctor-caller-checks-trust-a-binary-older-than-the-pin`). Judging every pin by
the running binary's tables was wrong both ways at adfc5e1: a `lint.yml@v1.0.0`
caller granting exactly what v1.0.0 declares failed at `3` — crying wolf, on
nine of the 57 local checkouts measured (stale branches and worktrees, each
granting `contents: read` at a lint tag that declares nothing more) — and a
`release.yml@v0.4.0` caller omitting the `app` v0.4.0 requires passed, the
silent startup death this check exists for (mutation row
`doctor-caller-checks-judge-every-pin-by-this-tree`).

**Every caller pin the pin rule does not judge is could-not-run, never
skipped.** Everything the pin rule does not judge is could-not-run: at or
below the bound the binary knows the declarations differ but not what they were;
above its own release it cannot know; a branch moves, a sha names a commit
doctor cannot map to a release offline, and a release candidate is a tag glyph
cuts ahead of the release it precedes, not that release (`workflow-glyph-pins`
already fails all three, and a candidate's line is that check's own sentence). A
call into a reusable this binary has no row for — one added after it was built —
is unjudged too, never skipped (skipped, a `notes.yml@v5.0.0` caller passed as
"no workflow calls a glyph reusable … observed — not assumed", measured by the
review; mutation row `doctor-caller-checks-skip-a-reusable-they-do-not-know`).

**A defect in any judged caller still fails, and the no-`permissions:`-block
exemption runs before the pin rule.** A defect observed in any judged caller
still fails, and the no-`permissions:`-block exemption runs before the pin rule,
so a block-less caller at an old pin is the exemption's pass (mutation row
`doctor-caller-perms-judges-the-pin-before-the-exemption`).

**An unreleased glyph build has no upper end and trusts its own tree.** An
unreleased build — `dev`, a Go pseudo-version, or `build.sh`'s git-describe
stamp (`v4.2.0-3-g…`) — has no upper end and trusts its own tree, which
misjudges only a release cut after a declaration change the build predates.
Those stamps are read with `bump.ParseVersion`, never `ParseBaseTag`, which
would read the describe stamp as its base triple v4.2.0 and cap the build there:
every pin above v4.2.0 would be `unknown` to a tree built past it (the
pseudo-version case of `TestCallerChecksJudgeTheCallerAtItsPin`; mutation row
`doctor-caller-checks-cap-an-unreleased-build-at-its-base-tag`).

**The caller pin rule is not a latest-ness check, and a moved bound is its
price.** The pin check's stance holds: a pin several releases old whose reusable
declares what this tree declares is judged exactly, offline. The price, said
once: when a newer glyph moves a bound, a caller pinned at or below it is
could-not-run for that glyph until its pin moves.

**A per-tag history table of caller declarations lost: it would serve no
caller.** Two alternatives lost. A per-tag history table, judging every pin at
its own release: for every era today's bounds retire no release binary carries
those facts either — the checks arrived at v2.1.0 and v3.1.0, after every bound
(glyph v0.4.0 has no doctor at all; v1.0.0's has no caller checks) — and no live
pin sits there (every live pin was v4.2.0 on 2026-09-29, above every bound). Any
future bound is v4.2.0 or later, and the doctor of a pin from v3.1.0 on judges
its own reusables exactly, so a history table would serve no caller.

**The caller checks' `Fix` offers the pinned release's doctor only from the
check's first release.** The `Fix` therefore offers "run the doctor of the
release you pin" only for a pin at or above the check's first release (mutation
row `doctor-caller-fix-offers-a-doctor-below-its-floor`).

**Degrading caller pins older than the binary lost too.** Rewording to "what
this glyph declares" and degrading pins older than the binary lost too: the
source-build wrapper doctor actually runs as reports `dev` (measured
2026-09-29), where "older than the binary" is undefined, and a release that left
the declarations alone would stop judging the fleet's pins for nothing.

**Each artefact is judged against what executes with it, hooks and callers
alike.** The caller pin rule is the hooks' rule seen from the other side: each
artefact is judged against what executes with it — a hook against the binary on
`PATH`, a caller against the reusable at its pin.

**A caller bound moves only when a reusable's grants or required inputs
change.** The bound moves only when a reusable's grants or required inputs
change, and the lockstep tests fail at exactly that commit; its own test needs
glyph's tags, so `build.yml`'s `extras` job checks out full history to run it
under `GLYPH_RELEASE_HISTORY=required`, and `scripts/check.sh` mirrors it as the
`release-history` gate (a depth-1 checkout, or the mutation ledger's `.git`-less
snapshot, skips it).

**A stale glyph-written hook ⇒ fail; no hook at all ⇒ pass.** The question is
drift, not adoption. `internal/hook` interpolates the lint gate code from
`core.CodeLint` so a renumbered constant cannot leave behind a hook comparing
against a code glyph no longer emits — one that waves every violation through.
That holds for the hook glyph *writes*; it holds for nothing already on disk. A
hook under `.git/hooks` is untracked, so no pull, no fleet-sync and no CI job
refreshes one; a tracked `core.hooksPath` (below) moves only when someone
re-installs and commits, and a pull then delivers that commit's bytes, not the
running glyph's. Either way everything it decides — the gate code, the arguments
it hands `lint` — was frozen by whichever glyph ran the install. It fails in the
quiet direction: a stale hook still exits 0, which is what a clean message looks
like. Hence the one artefact here that glyph itself wrote is also the one
nothing else can notice going wrong.

Absence passing is the argued half. A hook is opt-in, CI is the authority, and
an Actions checkout cannot have one *by construction* — grading that as advice
would post a notice on every run in every repository, which is the noise that
teaches a fleet to stop reading the report.

**Hook checks are one per kind, `commit-msg-hook` and `pre-push-hook`.** One
check per kind (`commit-msg-hook`, `pre-push-hook`), because a `Check` carries
ONE observed/expected pair and folding the two would collapse "commit-msg
current, pre-push stale" into prose a CI gate has to parse.

**A hook glyph did not write is advice.** `hook.Install` refuses to overwrite
one, so it is a standing choice rather than drift, and rare enough to say so
once.

**`internal/doctor` runs no git, fires no hook and calls no API.** The hooks
directory is git's answer (`core.hooksPath` relocates it; the family's older
repos point it at a tracked `scripts/hooks`), and doctor takes it the way it
takes every input a subprocess or a request answers: `internal/doctor` runs no
git, fires no hook and calls no API — `internal/cli` asks git, fires the
commit-msg probe and fetches the repository object, and hands each answer over
in `doctor.Input` with its error, so a failed read degrades only the checks that
read it.

**Two doctor inputs carry no error and are read only of a fired hook that exited
`0`.** Two answers carry no error, both read only of a fired hook that exited
`0`, in this order: whether `glyph` resolves (`glyphResolves` asks the hook's
own `command -v glyph` in the hook's shell, and a shell that did not answer
reads as absent), then the probe's claim (`probeClaimed` reads git's config the
way the fired hook does, and a question git does not answer reads as unset).
Because neither hands an error back, `internal/cli` asks the context once after
both, and `internal/doctor` reads the absence before the claim
(`commit-msg-hook-fires`, below).

**Two failures end a doctor run before it judges anything.** Two failures end
the run before doctor judges anything: a repository it cannot name (no `--repo`,
`$GITHUB_REPOSITORY` or GitHub `origin`, or a malformed one — usage, 2), and an
interrupt in any read that takes the context, the remote listing that names the
repository included (130).

**Doctor's plain file reads take no context, so an interrupt there lets the
report finish.** The plain file reads — `glyph.toml`, the hooks, the workflow
and action files — take no context: an interrupt landing in one lets the report
finish, and the run is `130` unless it finished with `0` (§5, the CLI's funnel).

**The byte-identical commit-msg hook is also FIRED (`commit-msg-hook-fires`).**
Current bytes prove the script; they prove nothing about the glyph the script
resolves on PATH at run time, and the script blocks only on the gate code and
waves every other failure through *by design* — so a PATH wrapper building a
different checkout (the documented worktree trap) or a tree that no longer
compiles is a local gate answering 0 to everything while the byte-compare calls
it healthy. `internal/cli` executes the hook with a violating scratch message (a
subprocess, like the hooks-dir read; `internal/doctor` only renders the outcome)
and the check fails when the probe passes through — the split "bytes current,
gate dead" is the finding.

**The commit-msg probe fires the byte-identical arm and nothing else.** Someone
else's hook is theirs to run, a stale glyph hook already fails the drift check,
and a read-only diagnosis must not execute code it does not vouch for. Executing
the hook glyph itself wrote is still read-only in the sense the report claims —
the hook lints a scratch file and changes nothing.

**A hook probe that cannot run or exits outside its vocabulary is unknown, never
a verdict.** A probe that cannot run, or an exit outside the script's own
two-code vocabulary, is unknown, never a verdict. A hook a signal killed is the
same unknown (`os/exec` reports `-1`; mutation row
`doctor-hook-fires-reads-a-killed-probe-as-blocked`).

**A hook probe's pass-through over an unloaded `glyph.toml` is unknown;
`glyph-toml-loads` owns it.** A pass-through on a checkout whose `glyph.toml`
does not load is unknown too: the fired lint exits `2` there (`4` when the file
cannot be read) before judging anything and the hook waves both through as `0`,
so that `0` is the config's absence answering and `glyph-toml-loads` owns the
finding. Failing it sent the reader to repair a PATH wrapper nothing had
observed broken (`TestHookFiresDefersAPassThroughToAnUnloadedConfig`, mutation
row `doctor-hook-fires-blames-the-path-for-an-unloaded-config`).

**A `glyph` absent from `PATH` is its own diagnosis in `commit-msg-hook-fires`,
and still a failure.** The hook's `command -v glyph` finds nothing, so it warns
and passes every commit, by the design that never lets a missing tool block one,
and the local gate is dead all the same. The generic pass-through told the
reader to check what that command resolves to, when it resolves to nothing
(measured at 2f9428a), so an exit `0` is followed by the hook's own question,
asked in the shell the hook runs under rather than modelled with a `PATH` walk.
The absence is read before the two readings above: a config claiming the probe
text would call it the whole chain answering, and an unloaded one the config's
absence answering, and nothing ran to make either true
(`TestHookFiresNamesAGlyphAbsentFromPATH`, mutation rows
`doctor-hook-fires-reads-an-absent-glyph-as-a-pass-through` and
`doctor-never-asks-whether-glyph-resolves`).

**A byte-identical pre-push hook nobody fired ⇒ advice (`pre-push-hook`).** Only
commit-msg is fired, and its answer covers pre-push because both hooks resolve
one `PATH` — which holds while a byte-identical commit-msg hook sits beside the
pre-push one, as the default `glyph hook install` writes them. Two states break
it with every check green: pre-push installed alone by name, and a commit-msg
hook deleted or replaced after install (the default install cannot get there by
itself: it refuses a foreign commit-msg at `2` and, planning every kind before
writing any, writes neither). Nothing is fired in either, and a pre-push hook
over a glyph that cannot answer lets every push through. So the pre-push check
says the glyph on `PATH` was not executed, at the severity of a hook glyph did
not write: a standing choice, rare (none of 52 clones in t-2etd's census,
2026-09-27), and no reason to move `ok`
(`TestPrePushHookSaysWhenNothingWasFired`, mutation row
`doctor-pre-push-pass-vouches-for-an-unfired-path`).

**The pre-push check advises when a clone records no remote default branch.**
The pre-push check carries one more advice line for the same reason: the hook
refuses a violation only on the remote's default branch, read from
`refs/remotes/<remote>/HEAD` — a local ref, never the network — and a clone that
does not record it warns and exits `0` on every push (t-2etd's triage measured
`0`, then `3` once `git remote set-head origin -a` had run). `internal/cli`
reads each remote's recorded head through `gitsource.DefaultBranch` only when
the pre-push hook is byte-identical, so a checkout with no hook — every CI
runner — pays nothing; a read that fails is `unknown`, like any unread input
(`TestPrePushHookSaysWhenNoRemoteHeadIsRecorded`, mutation row
`doctor-pre-push-ignores-an-unrecorded-remote-head`).

**A dangling recorded default-branch name records nothing, so
`gitsource.DefaultBranch` verifies it.** A recorded name whose ref no longer
exists records nothing either: a default branch renamed on the remote leaves
that ref dangling after `git fetch --prune`, git warns once, and `symbolic-ref`
still answers exit `0` with the old name. Believed, the new default branch read
as off the default branch, so a violating push landed at exit `0` with no remedy
named while this check passed (measured at 2f9428a, git 2.54). So
`gitsource.DefaultBranch` verifies the name first, and the hook and this check
give what they give an unrecorded remote
(`TestPrePushReadsADanglingDefaultBranchAsUnrecorded`, mutation row
`default-branch-believes-a-dangling-ref`).

**A held default-branch commit git cannot read is `unknown` at `4`, not
unrecorded.** A recorded name whose commit this clone holds and cannot read — an
empty object file, one git cannot open, a body that does not parse — is the read
failing, not a name that records nothing: set-head repairs no object store, so
it is `unknown` at `4` and the fix names what must change first, the object
`git fsck` names (a re-fetch does not replace it: the ref is up to date, so
nothing is sent; measured on git 2.54), then the re-run
(`TestDefaultBranchFailsOnATargetGitCannotRead`, mutation rows
`gitsource-names-commit-reads-a-held-object-it-cannot-read-as-no-commit`,
`gitsource-names-commit-reads-a-held-object-git-is-silent-about-as-no-commit`,
`doctor-pre-push-unread-head-fix-names-no-condition`).

**The unread-commit signal is git's `error:` line paired with `cat-file -e`.**
The signal is git's `error:` line paired with `cat-file -e`, and §4 states where
neither sees: under git ≤ 2.39 a fan-out directory git cannot open reads as
unrecorded here and names set-head. A store whose alternates directory is gone
writes the line too, and is this failure for a recorded name whose commit it
does not hold — on 2.56 for a dangling one too, where 2.54.0 and 2.39.5 name
set-head (`TestDefaultBranchFailsOnADanglingRefOverAGoneAlternatesStore`,
mutation row
`gitsource-names-commit-reads-an-unknown-name-over-an-incomplete-store-as-no-commit`)
— while a name whose commit it holds reads as recorded (measured
on 2.39.5, 2.54.0 and 2.56.0).

**`git remote set-head <remote> -a` is the remedy only where git can record a
head at all.** The remedy is `git remote set-head <remote> -a` only where git
can record a head at all: a name config accepts and refs refuse (`my fork`,
`mirror..x`) makes set-head exit 129 unquoted and 1 quoted (git 2.54).
`git remote rename` is no remedy either: with git's usual fetch refspec it dies
on that refspec (rc=128), and with the url alone the renamed remote has no
refspec for set-head to read (rc=1, re-measured).

**For a remote name git's ref rules refuse, doctor and the hook offer a
rename-section remedy.** For a name
`git check-ref-format refs/remotes/<name>/HEAD` refuses, doctor's fix and the
hook's own warning both offer "pick a name git accepts for `<new-name>`, then"
`git config --rename-section`, a rewritten fetch refspec, `git fetch` and
set-head — rc=0 in both shapes, pasted through `sh` with the placeholder filled
(`TestSetHeadRemedyRunsPasted`). No sanitised name is computed: that would
reimplement git's ref rules. Both arms single-quote the old name, since
`git remote add` accepts names a shell splits (`a;b`, `it's`)
(`hook.SetHeadRemedy`, `gitsource.RemoteCanRecordHead`).

**Firing pre-push itself, a `PrePushProbe` beside the commit-msg one, stays
unbuilt.** It would carry a fabricated push into a read-only diagnosis: a
scratch repository, a bare remote, a pushed base, a recorded remote HEAD and a
violating commit (without the recorded HEAD the same hook warned and exited 0,
measured by t-2etd's triage), for a question the commit-msg probe already
answers on every default install; and a new check id that can turn `ok` false on
an unchanged machine is a breaking change to the report. The residual states are
named instead of fired; the probe returns to the table if one is ever met.

## 8. Where we are

No phase list: a numbered plan has to be re-edited on every release, and the one
that stood here was not — it still called the gitmoji table "Phase 1" long after
it shipped, the same rot that left §5's subcommand list and package tree behind
the binary (t-0cqs).

**Shipped.** Every engine deliverable is something you can run or read in this
tree, and it is inventoried where it is already maintained rather than a third
time here: the commands are `glyph --help`'s list, each with its own `--help`;
the reusable workflows and the composite actions are §6; `git tag` is the release
history and the only answer to "which version". README's opening lede is the
one-sentence state, and it is the only prose that should need touching when that
changes.

**Self-adopted, partly — know which half.** glyph consumes its own reusables at
a pinned tag: `.github/workflows/commit-lint.yml` calls `lint.yml`,
`version-preview.yml` calls `pr-verdict.yml`. It does NOT consume its own
`release.yml`. glyph's releases are built by `goreleaser.yml` on a hand-pushed
tag, and that workflow renders the release body through the `release-notes`
composite action (§6) over the binary it just built — so the notes renderer
and that action are dogfooded, the compare link included, since `notes
--since-tag` renders the line `release` composes (§4) — while the
rolling-draft path (the upsert, the hand region, the footer) is not exercised
end to end by anything in this repository. What holds `release.yml` here is
`internal/workflows` (the install action stays single-source, the binary version
is derived from the caller's pin, the commented caller stub keeps its `@vX.Y.Z`
placeholder, the checkout stays `fetch-depth: 0`) plus the fake-API tests behind
`glyph release`. Worth knowing before trusting "we dogfood it" about a
`release.yml` change.

**Next.** Everything still open lives in the `projects` furrow board (§6
carries the pointer): a doc-side task list is a second source of truth, and
the two go stale against each other.
