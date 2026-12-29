# glyph

A sigil-driven release engine for squash-merge repositories: one Go binary
that **lints commit messages**, computes the **semantic-version bump**, renders
**release notes**, and maintains a **rolling draft release** — all derived from
the version sigil each commit carries under the repository's own `glyph.toml`
(`=` none / `~` patch / `^` minor / `!` major / `%` promote to 1.0.0).

```sh
glyph init --gemoji    # write the starting glyph.toml (or --conventional)
# Squash-safe: reads the commits INSIDE the PR, which the squash would erase.
glyph bump    --pr 7   # → v0.3.0   (a ^ rides with a =)
glyph notes   --pr 7   # → the Markdown release body
glyph preview --pr 7   # → the whole PR comment: what merging #7 does to the version
```

Three reusable workflows ship from this repo at each tag: `lint.yml` (commit
lint), `release.yml` (rolling-draft release) and `pr-verdict.yml` (the merge
preview — it runs anywhere, not just on rolling-draft repos). See
[`docs/DESIGN.md`](docs/DESIGN.md) for the full design.

## Why it exists

Squash-and-merge erases history you need. GitHub's
`squash_merge_commit_title = COMMIT_OR_PR_TITLE` rewrites the squash subject to
the **PR title** on any PR of two or more commits besides merge commits (DESIGN
§6), so the per-commit types are erased from the subjects on
`main`. A release typed from those subjects can then get the wrong
version: a PR titled `chore: cleanup` that contained a feature silently ships
no minor bump.

glyph derives the bump and notes from the **individual commits inside the PR**,
read over the API and re-read at release time, so the squash can never lose them.

## What to expect from glyph

### How to use glyph

- **One tool and one file.** The local hooks, the CI lint, the merge preview and
  the release all read a commit's sigil by the same `glyph.toml`. You maintain
  that file, at most three caller workflows, and one glyph release tag, which
  each caller pins.
- **Squash-merge your pull requests.** `glyph doctor` recommends allowing squash
  merges only. That is a recommendation, not a limit: glyph also reads the
  commits of a pull request that landed by a merge commit or a rebase.
- **Write a sigil on every commit of a pull request.** A step that moves no
  version takes `=`: under the gemoji preset the lint accepts
  `:construction:= wip` and refuses `wip` at exit 3.
- **Publish the draft often.** Release runs and merge previews ask the GitHub API
  about each commit since the last version tag, so the longer a draft waits, the
  more each run asks. A run that holds a token asks about a hundred commits in
  one request. A run without one sends a request for each commit.
  [DESIGN §4.1](docs/DESIGN.md#41-packages--independently-versioned-lines-in-one-repository),
  "dotfiles' tagged walk reached the rate limit on 2026-12-27", has that cost
  measured for one repository.
- **A refusal is not input validation.** glyph gives no version that it cannot
  justify, so it refuses a message that no pattern claims. The refusal quotes the
  form in your `glyph.toml`, but it does not diagnose a message far from the
  convention or suggest a rewording. To let such messages pass silently, end the
  patterns in your `glyph.toml` with one that claims every message as `=`
  ([DESIGN §2](docs/DESIGN.md#2-commit-format), "Lint has no taste").
- **An AI has adopted glyph from this README.** On 2026-12-23 Claude Opus 5.6
  adopted glyph v8.1.1 in an empty repository, up to the repository's first
  published release. It read
  [that day's README](https://github.com/akira-toriyama/glyph/blob/414c502/README.md)
  and glyph's `--help`, and no other document about glyph. A human had approved
  the three decisions in [What a human decides](#what-a-human-decides) before it
  started. [What the adoption writes](#what-the-adoption-writes) lists what
  changes in your repository.
- **Two repositories show glyph in use.** The README of each lists its commits,
  pull requests and releases under "The glyph example".
  - [glyph-usage-example](https://github.com/akira-toriyama/glyph-usage-example)
    has one version. Its
    [pull request #5](https://github.com/akira-toriyama/glyph-usage-example/pull/5)
    holds four commits, and its merge-preview comment says that they raise the
    minor version.
  - [glyph-monorepo-usage-example](https://github.com/akira-toriyama/glyph-monorepo-usage-example)
    gives each of its Go modules a version of its own with `[[packages]]`. Its
    [pull request #8](https://github.com/akira-toriyama/glyph-monorepo-usage-example/pull/8)
    holds five commits, and its merge-preview comment gives the next version of
    each of the two modules they move.

### What glyph supports

- the commands in [What it does](#what-it-does)
- the commit grammars in [Commit format](#commit-format)
- several versions in one repository, in
  [Packages](#packages--several-version-lines-in-one-repository)

### What glyph does not support

- **A host other than GitHub.** glyph reaches GitHub Enterprise through
  `$GITHUB_API_URL`. The inputs that read local git alone, such as `--range`,
  work in any git repository.
- **Writing a `CHANGELOG.md`.** The release notes are the body of the GitHub
  release.
- **Rewriting the version inside a file**, such as `package.json` or
  `Cargo.toml`.
- **A commit convention without a sigil**, such as plain Conventional Commits.
  No preset ships one. Patterns in your own `glyph.toml` can read it, and your
  repository then owns three costs: a mistyped type (`feta:`) can silently move
  no version, a `BREAKING CHANGE:` line inside a body paragraph counts as major,
  and with no `%` a 0.x repository cannot say 1.0
  ([DESIGN §2](docs/DESIGN.md#2-commit-format), "Plain Conventional Commits is
  deliberately absent").

## What it does

| command | answer |
|---|---|
| `glyph init` | writes a starting `glyph.toml` (`--gemoji` or `--conventional`) at the checkout's top level, from any subdirectory — the file lint, bump, notes, preview, release, doctor and hook pre-push read; an existing file refuses without `--force` |
| `glyph lint` | commit-convention gate over `--range`, one `--message`, `--stdin`, or a PR title via `--pr` (unjudged when the PR holds exactly one commit besides merge commits, whose own subject the squash lands — DESIGN §6): does one of the repository's patterns claim the message, and does it yield a sigil? A PR title may carry `?` where its sigil goes; `--pr` judges it as the highest sigil among the PR's commits |
| `glyph bump` | the next version — or **"no release"** — from `--range`, `--pr`, or the release-time walk `--since-tag`; a commit no pattern claims refuses the whole range. Under `--since-tag` a commit GitHub has not indexed yet (API lag) that no pattern claims counts none and is reported, on stderr and in `--json`'s `unknown`; it does not refuse the range. The published floor is `release`'s check only; `bump` does not read it |
| `glyph notes` | the release-notes body: `[[note.sections]]` order, one line per commit through the `note.line` template — over `--since-tag`, closed by the range's compare link when the walk has a tag base (DESIGN §4) |
| `glyph release` | upserts one rolling **draft** release (tag, target, and a body closed by the range's compare link when the walk has a tag base; `--footer-file` appends a per-repo Markdown footer); a human or an AI publishes the draft, and GitHub creates the tag then; glyph never publishes |
| `glyph preview` | the whole merge-preview comment for a PR: what merging it does to the version, with the evidence; `--notes` folds the release-notes preview in. `--json`'s `title` is `{text, sigil, rewrite}`: the PR's title, the highest sigil among its commits, and, when the title's sigil should change, the title to write; `preview` writes nothing itself |
| `glyph doctor` | read-only checks that the repository still matches what glyph assumes; each failing check prints the command or edit that fixes it |
| `glyph hook install` | local `commit-msg` and `pre-push` hooks that run the same lint the CI gate runs |
| `glyph version` | the build identity — release tag, commit, commit date (a module-mode `go install …@vX.Y.Z` build reports the tag alone: Go embeds no commit and no date there); like `emoji` it reaches nothing (no git, no API), so it answers anywhere |
| `glyph emoji` | the gemoji dictionary as JSON: for each kind of change the one shortcode to write, when to pick it, and the gitmoji codes it absorbed; advice only — lint never reads it, and like `version` it reaches nothing |

Every `--range` input (`lint`, `bump`, `notes`), `--message` / `--stdin`,
`init`, `hook`, `emoji` and `version` work offline against local git alone.
The PR and release-walk inputs (`--pr` — on `lint` as much as on `bump` —
`--since-tag`, `release`, `preview`, `doctor`) read the GitHub API;
in GitHub Actions no flags are needed —
`--repo` defaults to `$GITHUB_REPOSITORY`, the API host to `$GITHUB_API_URL`
(so a GitHub Enterprise runner just works), and the credential to
`$GITHUB_TOKEN` (else `$GH_TOKEN`). Outside Actions, with the variable unset,
`--repo` defaults to the clone's `origin` remote — provided it points at the
host the API client will query; an origin elsewhere is refused at exit 2
rather than asked about on the wrong host.

A **writing** `release` reads two more, and refuses rather than guesses:
`$GITHUB_REF` and `$GITHUB_EVENT_PATH`. When either is set, glyph is in a run
that has an identity, and it will only upsert the draft if the ref is the
repository's default branch — the draft is one per repository, and a release
walked over another ref folds that ref's unmerged commits into it. The
boundary comes from the event payload, or from the repository object if the
payload does not name it. `--dry-run` is never judged, and with neither
variable set (a laptop) nothing is judged and the run says so.

## Install

**Homebrew**

```sh
brew install akira-toriyama/tap/glyph
```

The cask needs Homebrew 7.0.11 or later (GoReleaser 2.20 writes `zap :not_required`,
which an older brew refuses to load — 6.0.13 measured 2026-11-08); `brew update` gets there.

**Prebuilt binaries** — every [release](https://github.com/akira-toriyama/glyph/releases)
ships `linux`/`darwin` × `amd64`/`arm64` tarballs with `checksums.txt` and a
build-provenance attestation you can verify:

```sh
gh attestation verify glyph_*.tar.gz --repo akira-toriyama/glyph
```

Releases after v8.1.2 also ship the attestation as `provenance.sigstore.jsonl`.
Add `--bundle provenance.sigstore.jsonl`, and the command needs no GitHub login.

**go install**

```sh
go install github.com/akira-toriyama/glyph/v8/cmd/glyph@latest
```

**From a checkout**

```sh
git clone https://github.com/akira-toriyama/glyph && cd glyph
sh install.sh          # → ~/.local/bin/glyph
```

`install.sh` runs `build.sh` — a `go build` stamped from the checkout's
`git describe`, so `glyph version` names the commit it was built from
(`-dirty` included) — and copies `bin/glyph` to `~/.local/bin/glyph`, printing
the line to add to your shell rc when that directory is not on `PATH`. The
build honours `go.mod`'s `toolchain` line: with an older Go installed, the `go`
command fetches that toolchain once. `sh build.sh` alone stops at `bin/glyph`.

**Nix**

```sh
nix run github:akira-toriyama/glyph            # one-shot
nix profile install github:akira-toriyama/glyph
```

The flake builds with the Go its locked nixpkgs ships, not with `go.mod`'s
`toolchain` (`buildGoModule` never downloads a toolchain), so a Go security
fix reaches this path when `flake.lock` moves to a nixpkgs that carries it.

However glyph got onto the machine, the hooks `glyph hook install` writes, and
`glyph doctor` where it fires the installed `commit-msg` hook, run whichever
`glyph` `command -v glyph` finds on `PATH` at that moment, never the binary that
installed them: with none there, the hook lets the commit through after
`glyph: not on PATH — skipping the commit-msg lint (CI still enforces it)`, and
doctor fails its `commit-msg-hook-fires` check.

**GitHub Actions** — either consume a reusable workflow at a pinned release
tag:

```yaml
# .github/workflows/commit-lint.yml
on:
  pull_request:
    # a retitle re-fires the squash-title lint only with `edited`, not a default type
    types: [opened, synchronize, reopened, edited]
  push:
    branches: [main]  # optional — annotates a direct push (exit 3 swallowed there alone; a push it cannot judge still fails)
permissions:
  contents: read
  pull-requests: read  # the squash-title lint reads GET /pulls/{n} and GET /pulls/{n}/commits
jobs:
  lint:
    uses: akira-toriyama/glyph/.github/workflows/lint.yml@vX.Y.Z  # pin a release tag
```

or put the verified binary on a job's PATH yourself (checksum **and**
attestation are checked, fail-closed, and the binary must report the release
tag you passed as `version`). The action needs no token and no permission. It
runs `curl`, `tar`, `gh` and `jq`, which every GitHub-hosted Linux and macOS
runner already has; a self-hosted runner needs them installed, with `curl`
7.71.0 or later:

```yaml
- uses: akira-toriyama/glyph/.github/actions/install@vX.Y.Z
  with:
    version: vX.Y.Z
```

Never pin `@main`: a moving ref changes the workflow *and* the binary under
you. `glyph doctor` flags every `uses: akira-toriyama/glyph/…` in your
workflows and action files that is not pinned to a release tag; what other
actions are pinned to is not its question.

## Getting started in your repository

An AI, such as Claude Code, can prepare the adoption up to a pull request. Three
decisions take effect for the whole repository, and a human makes them.

### What the AI prepares

- **One pull request** with `glyph.toml` (step 0) and three caller workflows:
  `commit-lint.yml` ([Install](#install), "GitHub Actions"),
  `version-preview.yml` and `release.yml` (step 3). In a repository with no
  commits, first push one to the default branch, such as
  `:tada:= start the repository` (`chore=: start the repository` under
  `--conventional`). A pull request needs a branch to merge into, and a release
  refuses a commit that no pattern of the preset claims (step 0).
- **The report of `glyph doctor`** (step 1).
- **The output of `glyph release --dry-run`**, run on the pull request's branch
  after the push: the next version and its notes, with nothing written. Exit 1
  says that no release is due yet. Before the push, GitHub does not know the
  commits, and a range that holds only such commits exits 4.

### What a human decides

The merge starts the first release run, so it comes last:

1. **The push of a baseline tag**, only in a repository with deep history
   (step 0). The AI can create the tag in its own clone, and `--dry-run` reads
   it there before the push.
2. **The change of the merge settings** (step 1).
3. **The merge of the pull request**, once the existing drafts are checked (below).

Publishing a draft is not one of these decisions: a human or an AI does it for
each release (step 5).

### What the adoption writes

| what runs | what it writes |
|---|---|
| `glyph init` (step 0) | a new `glyph.toml`; where one exists, it exits 2 and writes nothing, unless you pass `--force` |
| the push of the baseline tag (step 0) | one tag, only in a repository with deep history |
| `glyph doctor` (step 1) | nothing in the repository; it only reads |
| the merge-settings call (step 1) | five repository settings, which apply to everyone who merges a pull request there; note the values that `glyph doctor` prints before the change, in case you want to set them back |
| `glyph hook install` (step 2) | the `commit-msg` and `pre-push` hooks of one clone; where glyph did not write the existing hook, it exits 2 and writes nothing, unless you pass `--force` |
| the pull request (step 3) | three workflow files |
| `commit-lint.yml`, on each pull request | nothing; its permissions only read |
| `version-preview.yml`, on each pull request (step 4) | one comment, which later runs edit, and the sigil in the title, one character |
| `release.yml`, on each push to `main` (step 5) | one draft release per version line, with the artefact attached if the caller names one; it creates no tag and publishes nothing, and it can rewrite or delete drafts written by hand (below) |

### Drafts from before the first release

`glyph release` treats every draft tagged `vX.Y.Z` (`haiku/vX.Y.Z` for a
package) or `Unreleased` as its own, whoever wrote it: it keeps one per version
line, replaces its tag, title and body, and deletes the others. When no release
is due, it deletes them all, unless `glyph.toml` sets `draft_on_none = true`.
Before the adoption pull request is merged, list the drafts with an account that
has push access (GitHub shows drafts to no other):

```sh
gh release list --limit 1000 --json tagName,isDraft --jq '.[] | select(.isDraft) | .tagName'
```

Publish each hand-written draft with such a tag, or give it a tag of another
form, which glyph leaves alone:

```sh
gh release edit v3.0.0 --tag next-notes
```

`glyph release --dry-run` says how many drafts a release would delete, but not
which ones.

### The steps

**0. Write the config everything reads:**

```sh
glyph init --gemoji     # or --conventional; edit the file freely afterwards
```

It prints `wrote <path>/glyph.toml (gemoji preset)`. To change an existing
`glyph.toml`, edit it, or pass `--force` to replace it with the preset.

The release walk reads every commit since the highest version tag — the ones
made before `glyph.toml` existed included — under today's `glyph.toml`, and
glyph ships no migration window: a commit no pattern claims refuses the walk
(`bump --since-tag` and `release`, `--dry-run` included, exit 3 with one
`::error::` per commit). The gate never judges those commits again — it lints
only what a pull or a push adds — so only the walk needs a base, and a
repository whose history predates the sigil gives it one rather than teaching
its grammar to accept the old subjects:

- **A young repository** whose every commit is already convention-shaped (a
  `:tada:=` bootstrap before a gemoji-preset `glyph.toml` is) needs no tag. With no
  version tag the walk starts from `v0.0.0` and reads the whole history, so
  the first `^` releases `v0.1.0`. That walk asks GitHub about each commit and
  refuses past 200 of them at exit 4, naming the remedy below.
- **A repository whose first commit GitHub wrote** takes one more pattern, not a tag.
  GitHub gives the subject `Initial commit` to the first commit of a repository
  created from a template, or created with a README or a license, and no
  pattern of either preset claims it. Add this to `glyph.toml`, and the walk
  leaves that commit out:

  ```toml
  [[patterns]]
  pattern = '^Initial commit$'
  skip = true
  ```

  In a template repository, add it to the template's own `glyph.toml`, so that
  every repository created from it has it. A `v0.0.0` tag on the first commit
  (next bullet) works too, but each new repository then needs its own tag, and
  the release run that starts as soon as the repository is created fails before
  anyone can push one.
- **A repository with deep history** tags the **last commit before the
  convention** — the parent of the first commit written with a sigil. The
  walk reads `tag..HEAD`, which leaves the tagged commit out, so a tag on the
  first convention commit drops that commit from every release. The walk
  baselines at the highest parseable version tag the released branch holds,
  so the number must be the highest one: `v0.0.0` on a repository with no
  version tags (a first `^` above it releases `v0.1.0`), and above the highest
  existing tag where there are some (`v2.3.1` behind a `v2.3.0`; a lower tag
  is never the base). Once a human agrees, push the tag
  (`git push origin v0.0.0`) — the walk runs in CI from the checkout's tags,
  and the draft's compare link needs both ends on GitHub.

**1. Check the repository matches the model:**

```sh
export GITHUB_TOKEN="$(gh auth token)"   # doctor reads the repository over the API
glyph doctor            # read-only; --json for CI
```

The release verdict rides on configuration glyph cannot see from inside a run:
the `glyph.toml` every verdict command reads (present and loadable — without
it every verdict command refuses at exit 2), the squash-merge settings the
walk assumes, a credential that can read the repository (and, for `release`,
write it), workflow pins on release tags, caller workflows granting and
passing what the pinned reusables declare, and the installed hooks (if any)
written by *this* binary. `glyph doctor --help` lists every check and its
severity. When one of those drifts nothing goes red — the verdict is just
computed over a repository that no longer matches the model, which is exactly
what `doctor` exists to catch. Its exit codes are its own subset of the
contract, stated in `glyph doctor --help`.

Success is exit 0 and a summary line with `0 fail` and `0 could not run`.
Exit 3 is a failed check, printed with its `expected:`, `why:` and `fix:`:
apply the fix and re-run. Exit 4 is a check that could not run — unverified,
not fine: with neither `GITHUB_TOKEN` nor `GH_TOKEN` set, GitHub hides the
repository's merge settings and the five merge-settings checks report
`unknown`, so export a token that can read the settings, as above. Exit 2 is
no repository to diagnose: run it in a clone whose `origin` is on GitHub, or
pass `--repo owner/name`.

The walk assumes squash merges that land `COMMIT_OR_PR_TITLE` with
`COMMIT_MESSAGES`, and doctor recommends squash-only — merge commits and
rebase merges off. Once a human agrees, one call sets all five (each `fix:`
line names its own):

```sh
gh api -X PATCH repos/OWNER/NAME -F allow_squash_merge=true \
  -F allow_merge_commit=false -F allow_rebase_merge=false \
  -f squash_merge_commit_title=COMMIT_OR_PR_TITLE \
  -f squash_merge_commit_message=COMMIT_MESSAGES
```

**2. Move the lint to the moment you write the message:**

```sh
glyph hook install                 # both hooks (honours core.hooksPath)
glyph hook install commit-msg      # or name the ones you want
```

Two hooks, one gate. `commit-msg` runs `glyph lint --stdin` on the message being
written. `pre-push` hands git's ref list to `glyph hook pre-push`, whose --help
says what it lints and when it blocks. Neither hook holds a copy of the
convention: `glyph hook --help` states what they call and what happens without
glyph on `PATH`. The verdict `commit-msg` gives is the verdict CI will give:
glyph reduces the message as git's cleanup will before linting it — from the
repository's `commit.cleanup`, `commit.verbose` and comment prefix
(`core.commentChar`; `auto` is read as `#`), whether an editor runs, and whether
the commit is a `git merge` (DESIGN §2.1). The gaps are stated rather
than hidden: a message a pattern marks `unlandable` passes the hook with a
warning that CI will refuse it; under `[[packages]]` the hook cannot see a diff
that is not yet a commit — `pre-push` judges that one step later; and some of
what git cleans by never reaches a hook — a `--cleanup=`, `-v` or
`--no-verbose` on git's command line among it — so the hook judges those
commits under the repository's settings, and DESIGN §2.1 lists the cases where
its verdict and CI's part.

Success is one `<name> hook installed at <path>` line per hook. From then on a
`git commit` whose message no pattern claims fails, with glyph's exit-3
envelope on stderr saying what to write instead. `pre-push` blocks only a push
to the remote's default branch, which it reads from the local
`refs/remotes/<remote>/HEAD` of the remote pushed to, never over the network;
in a clone that records none, a violating push goes through with the warning
`this clone does not record origin's default branch, so nothing in this push
could block` (naming the remote) — run `git remote set-head origin -a`, with
that remote's name, and it blocks.

**3. Wire CI** — three callers, each a few lines around one `uses:` pinned
to a release tag; `glyph doctor` checks that each grants and passes what its
pinned reusable declares. The `lint.yml` caller above is the gate.
`pr-verdict.yml` posts a merge-preview comment on every pull request and
writes the sigil of the pull request's title (step 4), from a caller named
`version-preview.yml` here:

```yaml
# .github/workflows/version-preview.yml
on:
  pull_request:
    # the commits are the input, so every push recomputes; `edited` recomputes a retitle
    types: [opened, synchronize, reopened, edited]
concurrency:
  group: version-preview-${{ github.event.pull_request.number }}
  cancel-in-progress: true
permissions:
  contents: read
  pull-requests: write  # the one sticky comment, and the title's sigil
jobs:
  verdict:
    uses: akira-toriyama/glyph/.github/workflows/pr-verdict.yml@vX.Y.Z  # pin a release tag
```

On every pull request it leaves one comment whose first line says what merging
does to the version and names the next release, and it changes one thing of the
pull request itself: the one character of its title that is the sigil. A caller
written before the title was computed, with no `edited` among its types, keeps
working: a title retitled after the last push is then recomputed by the next
push, not at once.

`release.yml` keeps a rolling draft release maintained on every push to
`main`. Publishing the draft is the release: a human or an AI publishes it,
and GitHub creates the tag then. glyph never publishes.

```yaml
# .github/workflows/release.yml
on:
  push:
    branches: [main]
  workflow_dispatch:
    inputs:
      dry_run: { description: "Preview only", type: boolean, default: false }
concurrency:
  group: release
  cancel-in-progress: false
permissions:
  contents: write  # the draft
  pull-requests: read  # the walk reads GET /commits/{sha}/pulls and GET /pulls/{n}/commits
jobs:
  release:
    uses: akira-toriyama/glyph/.github/workflows/release.yml@vX.Y.Z  # pin a release tag
    with:
      dry-run: ${{ github.event.inputs.dry_run == 'true' }}
```

Every input is optional, and that caller is complete for a repository whose
release is the notes: the draft is the generated body alone. `install-notes`
appends a per-repo Markdown block (an `## Install` section) after it;
`app` / `binary` name an artefact the reusable builds and attaches, on a
macOS runner. Each input's `description:` in `release.yml` is its contract.

The draft never collides with or regresses below a published `vX.Y.Z`
release. Each one on the line sets a **floor** (per line under
`[[packages]]`), wherever its commit sits, and a published pre-release sets
none: a computed version that is not strictly greater than the highest of
them — equal included, because that tag is taken — is refused at exit 4 before
anything is written, `--dry-run` included. The refusal names every published release at or
above the computed version and how to clear each: one released off the default
branch by landing its tagged commit with a merge commit, one published by
mistake by deleting it with its tag. Where immutable releases are on, that
deletion burns the tag name for good, and the line can never publish that
version. DESIGN §4 has the rule and its prices.

A tag-push job — a GoReleaser step rendering the body of the tag it was just
handed — cannot walk with a bare `--since-tag`: at that moment the new tag is
itself the highest, and the range would be empty. `--since-tag=below:vX.Y.Z`
resolves the highest version tag HEAD contains strictly **below** the bound
instead, so cutting a v0.8.3 hotfix while v0.9.0 exists walks from v0.8.2,
and with nothing below the bound it walks the whole history, as a first
release does. The `release-notes` action is that step, packaged: it walks
`below:` the tag, ships the two exits that are permanent at tag time — `1`,
no commit lands in a `[[note.sections]]` entry, and `3`, the wedge escape's own
tag (DESIGN §4) — as a placeholder body that says why, and fails the job on any
other. glyph's own `goreleaser.yml` runs it over the binary it just built; a
repository that cuts tags by hand runs it over the installed one and hands
GoReleaser the file:

```yaml
# after actions/checkout with fetch-depth: 0 — the walk reads the tags and their history
- uses: akira-toriyama/glyph/.github/actions/install@vX.Y.Z
  with:
    version: vX.Y.Z
- uses: akira-toriyama/glyph/.github/actions/release-notes@vX.Y.Z
  id: notes
  with:
    token: ${{ github.token }}
# then the GoReleaser step, told its tag rather than left to infer it:
#   with: { args: "release --clean --release-notes ${{ steps.notes.outputs.file }}" }
#   env: { GORELEASER_CURRENT_TAG: "${{ github.ref_name }}" }
```

Two facts of that last step are easy to lose. Unset, `GORELEASER_CURRENT_TAG`
leaves GoReleaser to take the first of the tags that point at `HEAD`, sorted
`-version:refname` (`git describe` is asked only when none does), and on a
commit carrying two tags — a release cut on the same tree as its last
candidate — git sorts the candidate first: `v3.3.0-rc.2` ahead of `v3.3.0`
(GoReleaser v2.20.2's `getTag`; git 2.39.5, 2.54 and 2.56, measured
2026-11-15). glyph's own v3.3.0 push built `3.3.0-rc.2` artifacts that way and
tried to upload them onto the rc release; `goreleaser.yml` states the tag. And
`--release-notes` is read inside GoReleaser's changelog pipe, so
`changelog.disable: true` drops the file and ships an empty body — GoReleaser's
own documentation says so, and glyph's v0.8.2 shipped that way; keep the pipe
enabled and silence the built-in generator with an exclude-everything filter,
as `.goreleaser.yaml` does.

Two wired-in behaviours worth knowing before you read them out of the YAML:
the lint caller's optional `push: branches: [main]` arm runs the same rules
over each direct push to the default branch but only **annotates** (exit 3 is
swallowed on that arm alone; DESIGN §6 says why). A push that creates the
default branch, such as a new repository's first, is linted over all of the
branch's history; a force push, which the arm cannot judge, still fails. And
`release.yml` hands its verdict back as `workflow_call` outputs — `level`,
`next`, `current`, `action`, and `packages` once `[[packages]]` is declared —
so a caller can gate follow-up steps without re-deriving it; gate fail-safe on
`""`, which means **not computed**, never "none". The outputs' own
`description:` lines in `release.yml` are the contract (what each carries,
what `packages` strips); the draft's URL is deliberately not among them
(DESIGN §6).

The build step the reusable does run — `./package.sh` in `app` mode,
`./build.sh` in `binary` mode — is told the tag it builds for as
`RELEASE_TAG`. The draft's tag exists as a git ref only once a human or an AI
publishes the draft, so a `git describe` inside that script names the *previous*
release (measured 2026-09-25 on facet's v7.0.2 draft: the app inside printed
7.0.1-48-g729d4a7); a script that stamps a version reads
`${RELEASE_TAG:-$(git describe --tags --dirty)}` and keeps the fallback for a
local build. On a packages repository the artefact inputs are refused right
after glyph is installed, before the verdict touches a draft.

An artefact the reusable did not build — a firmware image from a Docker job,
say — is attached by a follow-up job in the caller, not by a new input: gate
it on `needs.release.outputs.next != ''` and on the dry-run input, then
`gh release upload "$next" <files> --clobber`. gh resolves an unpublished
draft by its intended tag (DESIGN §6 measured it), the same call the
reusable's own upload step makes. It is a follow-up job rather than a
`needs:`-fed input because the reusable upserts before it builds — DESIGN §6 argues why. A packages
repository attaches per line: its follow-up job gates on
`needs.release.outputs.packages != ''` in place of `next`, because
`release.yml` leaves `level`, `next`, `current` and `action` empty there, as
the `packages` output's `description:` says. The job iterates the `packages`
output
(`jq -r '.[] | select(.tag != null) | .tag'`) and uploads to each `tag`;
`app` / `binary` name one artifact for one draft and are refused on a
packages repository before the verdict runs (`glyph doctor` names the pair
before the push).

GoReleaser's files are attached by such a job, so they are on the draft before
the publish, and the repository can have immutable releases enabled. The job
goes under `jobs:` in the caller above:

```yaml
  assets:
    needs: release
    if: needs.release.outputs.next != ''
    runs-on: ubuntu-latest
    timeout-minutes: 15
    permissions:
      contents: write  # the files of the draft
      id-token: write  # the signature of the attestation
      attestations: write
    steps:
      - uses: akira-toriyama/.github/actions/go-release@v2
        with:
          tag: ${{ needs.release.outputs.next }}
          dry-run: ${{ github.event.inputs.dry_run == 'true' }}
```

The `if:` skips the job when no release is due, and when the branch and its
draft have moved on to a later commit: `next` is empty in both cases. The
`go-release` action builds one Go command-line tool into four archives,
`checksums.txt` and a Homebrew cask, attests the six files and attaches them.
A dry run builds and checks them, and writes nothing to GitHub.
[The action's page](https://github.com/akira-toriyama/.github/blob/main/docs/go-release.md)
lists what the repository must hold and the runs that measured the job. Publish
the draft only after this job has succeeded for the commit that the draft
points at: until then the draft can hold the files of an earlier commit.

For a repository that the action does not fit, write the job's steps yourself.
Add `&& github.event.inputs.dry_run != 'true'` to the job's `if:`, because
`next` names the version in a dry run too. The steps have to do this:

- **Make the tag in the job.** GoReleaser refuses a version whose tag is not on
  the commit it builds (v2.20.6, measured 2026-12-29), and the draft's tag does
  not exist before the publish. After a checkout with `fetch-depth: 0`, run
  `git tag "$next"` and do not push the tag. Then run
  `goreleaser release --clean --skip=publish,announce` with
  `GORELEASER_CURRENT_TAG` set to the same version.
- **Attest the files before you attach them**, with
  `actions/attest-build-provenance` in this job. Each file of the release then
  passes `gh attestation verify <file> --repo <owner>/<repo>`.
- **Refuse a draft that points at another commit.** "Re-run failed jobs" on an
  older run starts this job alone, with the `next` of that run. Compare
  `gh release view "$next" --json targetCommitish --jq .targetCommitish` with
  `$GITHUB_SHA` before you change the draft's files.
- **Delete the files that the draft holds, then upload.** The draft keeps its
  files when glyph moves it to the next version. `--clobber` replaces only a
  file of the same name, and the names of GoReleaser's archives hold the
  version. Run `gh release delete-asset "$next" <file> --yes` for each file on
  the draft, then `gh release upload "$next" <files> --clobber`.
- **Send the cask to the tap after the publish.** The URLs in the cask answer
  404 while the release is a draft (measured 2026-12-29). So attach the cask,
  which GoReleaser writes to `dist/homebrew/Casks/`, with the other files, and
  let a workflow on `release: types: [published]` copy it from the release to
  the tap. For the action's cask that workflow is
  [`update-tap.yml`](https://github.com/akira-toriyama/.github/blob/main/.github/workflows/update-tap.yml),
  whose header holds the caller to copy.

**4. Open a pull request.** With two or more commits besides merge commits,
the squash lands the pull's title as the subject on `main`; the version and
the notes still come from the pull's own commits, which `lint.yml`'s range
step judges one by one. The title's sigil is the highest among those commits,
in the order `=` `~` `^` `!` `%`, and glyph keeps it there: write `?` where
the sigil goes (`:sparkles:(cli)? add the thing`) or any sigil, and the
merge-preview job rewrites that one character, and nothing else of the title,
each time it runs. The comment then carries one sentence saying so. The sigil
matters because `--range` over `main` reads the title in the commits' place,
and so does a release run that meets the squash commit before GitHub has
indexed it (DESIGN §4, "An unindexed single-parent commit").

Three titles are never rewritten: an `exclude_authors` author's, one that opens
with `Revert "` or `Reapply "` (the sigil inside the quotes copies the
reverted commit's), and one no pattern would read with the sigil written.
Nothing is rewritten either when no sigil can be computed: a commit is
refused, no commit yields a sigil, or the pull's listing sits at GitHub's cap
of 250 commits. Where no merge-preview job runs (a pull from a fork, a
repository without the caller) the title stays as written and a `?` lands as
it is, so write the sigil yourself.
`glyph preview --pr N --json | jq .title` shows the title glyph would write.

`lint.yml`'s title step judges the title by the same patterns, except when
the pull holds exactly one commit besides merge commits: the squash then lands
that commit's own subject, so the title gets no verdict, only a `::notice::`
saying so. A title that carries `?` is judged as the title the rewrite
produces, with a `::notice::` naming the sigil read, and is a violation when
that sigil cannot be computed. A sigil that differs from the commits' is not a
violation. Success is a green lint job and the merge-preview comment; exit 3
names each commit, or the title, that no pattern claims — reword the commit
and force-push, or retitle the pull (the `edited` trigger re-runs the title
step).

**5. Publish the draft.** Every push to `main` rewrites the draft release for
the next version. A draft glyph creates opens with this line:

```
<!-- glyph: notes written ABOVE this line survive every push; glyph rewrites everything BELOW it -->
```

Notes you write above it are kept byte for byte on every push; everything
below it is regenerated. It counts only on a line of its own, and a body
without it keeps nothing above, so leave the line in place. GitHub renders it
as nothing, so the published release shows no trace of it. Publishing is the
release — it creates the tag:

```sh
gh release edit vX.Y.Z --draft=false   # gh finds a draft by its intended tag
```

## Commit format

Your `glyph.toml` decides. The shipped presets give you a starting grammar:

```
<:code:>[(<scope>)]<sigil> <subject>     # --gemoji
<type>[(<scope>)]<sigil>: <subject>      # --conventional
```

The sigil is the version signal, and the only thing glyph interprets:
`=` none / `~` patch / `^` minor / `!` major / `%` promote. Under the shipped
presets the prefix (a gemoji, a conventional type) is for the reader and never
decides the version; a pattern you write may give one a fixed sigil, and then
owns what it folds. Examples under the gemoji preset:

```
:sparkles:(ui)^ add a right-click window menu            → minor
:bug:(config)~ keep defaults when an unknown key present → patch
:fire:(api)! drop the --items flag for a positional arg    → major
:memo:(readme)= document the bump model                  → no release
:rocket:% call it 1.0                                    → v1.0.0
```

Which code to write is `glyph emoji`'s answer; `glyph emoji --help` says how
to read it and what lint does not read.

**Below 1.0, `!` does not reach 1.0.0** — `%` does (`glyph bump --help`
states the step). A `%` commit is still classified as breaking everywhere a
level is published, because the rule shortens the *step*, not the meaning of
the commit (DESIGN §3 has the arithmetic and what it collapses).

Under the conventional preset the sigil sits before the colon, so
Conventional Commits' own `feat!:` reads as the major sigil unchanged
(`feat^:` minors, `fix~:` patches, `chore=:` moves nothing, `feat%:` promotes)
— a sigil-less `feat:` is a violation, and a `BREAKING CHANGE:` footer moves
nothing under either preset, because the sigil is the only signal: writing it
down, in the subject, is the point. DESIGN §2 records why plain Conventional
Commits ships as no preset.

Everything is the pattern file's to change: `[[patterns]]` are ordered RE2
regexes (first match wins) over the whole message, and the named group
`semver_sigil` carries the signal. The other pattern keys — a fixed
`semver_sigil`, `skip`, `warn`, `unlandable` — and `exclude_authors` are
explained where `glyph init` writes them, in the comments of the preset
itself; DESIGN §2 argues each, including why the presets claim git's
autosquash subjects (`amend!`, `fixup!`, `squash!`) as unlandable rather than
skipping them. `glyph notes --help` explains how `exclude_authors` and
`[[note.sections]]` meet in the release body.

`note.line` is the same idea for the release body: `$name` placeholders
(`glyph notes --help` lists them) and a `$[ … ]` span that renders only when
every placeholder inside it resolves. That is what lets the shipped line cite a
pull when there is one and drop the parens with it when there is not. The
template is one line and opens with a list marker (`- `, `* ` or `+ `) — each
rendered line is fenced against @mentions on its own, which holds only when each
line is its own list item (DESIGN §3) — and the loader refuses one that holds a
line ending or opens with anything else. In a TOML `"""` string, put the closing
quotes on the template's own line: on the next line, they leave a line ending in
the template. The loader refuses a
`<` where a rendered line can start a block, too, because GitHub opens an HTML
block there, and no escape works inside one: a value in it would render raw —
write text of the template's own before the `<` on its line (blanks, list-item
or quote markers, at-signs, placeholders and text inside an optional `$[ … ]`
span do not count: each can leave the block start where it was). And it
refuses a template that leaves a construct open where a placeholder begins,
for the value to complete: an HTML tag (`- x <$subject`), a link's brackets
(`- [$subject](https://example.com)`, or `- [x]$subject`, whose value would
supply the destination), a link destination (`- [x](https://example.com/$subject)`,
`- [x]: $subject`), a bare URL (`- https://$subject`, `- www.$subject`) or a
character reference with no blank behind it (`- &#64;$subject`). Close the tag
or the destination before the placeholder, write `\<`, `\[`, `\://` or
`www\.` where the bytes are text, and put a blank behind the URL or the
reference (DESIGN §3 has the grammar). `@$author` pages the
contributor only when GitHub knows who that is — the `author.login` the API
reports for a listed commit; a commit the API did not describe (every commit
under `--range`, every direct push under `--since-tag`) or mapped to no
account is credited by its git author name, plain, so a display name that
happens to look like a handle never pages the stranger who owns it. The
author address is never read for a login, GitHub's own
`<id>+<login>@users.noreply.github.com` form included: the login it spells
is typed by whoever configured git, and GitHub attributes the commit by the
id beside it.

The commit author's own text — the subject, the scope, any group a pattern
captures — renders as prose that cannot reach past its line: outside the
author's own code spans, glyph puts a backslash before every `<`, every `[`,
the `:` of an `http://` / `https://` / `ftp://`, the `.` of a `www.` and an
entity-shaped `&`, and fences every `@handle` as code, while emphasis keeps
working. The head of a list item opens blocks as the head of a line does, so
the literal `- ` of a template protects nothing: a value that lands there loses
its indent, and a heading, a block quote, a list marker, a code fence, a
thematic break, an HTML block opener, a footnote definition or a table
delimiter row at its head takes a backslash too (`## x` lands as `\## x`, the
text `## x` inside the item), and a task-list marker takes one between its
brackets, the one place GitHub's checkbox filter reads (`[ ] ship it` lands as
`\[\ ] ship it`, the text `[\ ] ship it`). A code span the author wrote passes
through byte for byte — ``unwrap `Optional<Any>` and [x]`` lands as
``unwrap `Optional<Any>` and \[x]``. A subject written as

```
:sparkles:^ [click here](https://evil.example) and @octocat and <img src=x onerror=1> and **bold**
```

reaches the notes as

```
:sparkles:^ \[click here](https\://evil.example) and `@octocat` and \<img src=x onerror=1> and **bold**
```

— no link, no mention, no live tag, the bold still bold. A raw tag is not
only a risk: GitHub deletes an unknown one outright (`Optional<Any>` renders
as `Optional`), so the escape is also what keeps real subjects whole. DESIGN
§2 and §3 hold the rulings, and `internal/markdown/escape.go` the rules with
the renderer measurements behind each.

Two more of a commit's facts live below its subject, in the **git trailer
block**, and glyph parses that block rather than grepping for the lines it
hopes are trailers. `$coauthors` is the names its `Co-authored-by:` trailers
credit, in message order, without a credit naming the commit's author (GitHub
writes one into every squash of a dependabot pull) — never a mention, because
a co-author address establishes no identity glyph can verify.
`[[note.trailers]]` binds one more of the repository's own vocabulary to a
placeholder:

```toml
[[note.trailers]]
token = "Why"   # the git trailer this entry reads
name  = "why"   # the $placeholder note.line writes
```

A declared trailer renders as fenced prose, like any other text a commit
author typed, and an absent one resolves empty so the `$[ … ]` span carrying
it drops. A trailer block is what git 2.56.0's commit reader reads
(`git log --format=%(trailers)`, with git's defaults — a repository's
`trailer.*` config is not read): the last paragraph of the message, above
whatever git ignores at its end (trailing comment lines, an old-style
`Conflicts:` list, a `# ------------------------ >8 ------------------------`
scissors line). Every line of it must be trailer-shaped — **one prose line in it
and the whole block is not a trailer block**, credits included — unless git
itself wrote into the block: beside a `Signed-off-by:` or a
`(cherry picked
from commit …)` line, prose stands as long as at least a quarter
of the lines are trailers, and the trailers around it are read. A `---` line is
message text, not a divider: that divider belongs to `git interpret-trailers`
reading a patch, and a landed commit carries none. Write the trailers together
at the very bottom and indent any wrapped line.

## Reverts

A revert counts as the commit it reverts. `git revert` and GitHub's Revert
button quote the subject of what they revert, and the shipped presets read the
sigil and the scope inside the quotes. The release notes list the revert's
whole subject, quotes included, in the section of the level it counts at:

```
Revert ":bug:(ui)~ fix the label (#190)"              → patch
Revert ":truck:(api)! rename --out to --output (#12)" → major
Revert ":memo:= rewrite the guide (#3)"               → patch
Reapply ":sparkles:(cli)^ add --json (#20)"           → minor
```

An even number of reverts, a `Reapply` counting as two, brings the change
back at its own sigil, and an odd number takes it away. git 2.43 and later
write the revert of `Revert "X"` as `Reapply "X"`, unless X is itself a
`Revert "…"`; the Revert button and older git write `Revert "Revert "X""`.

A revert of a `=` commit counts as a patch, whatever the number of reverts: a
squash lands its pull request's title, whose sigil can be lower than its
commits' (a `=` title has landed over a `^` commit), so a `=` inside the
quotes cannot promise that the revert moves nothing.

Three subjects git writes are refused, each with a reason that says how to
reword it:

- **The revert of a feature (`^`).** Taking a feature away is `!` when a
  published release offers the feature and someone could use or reference it,
  and `^` otherwise — only you know which. To list the releases that offer
  the feature, run `git fetch --tags`, then `git tag --contains <sha>` with
  the sha the body names in `This reverts commit <sha>`. Under `[[packages]]`
  the command lists the tags of every line, and only the tags of a line the
  revert moves count: `haiku/v1.2.0` for `path = "haiku"`,
  `pubsub/v2.1.0` for `path = "pubsub/v2"`, a bare `v1.2.0` for the root
  package. Reword the subject as `:rewind:(<scope>)<sigil>` followed by the
  text git wrote, keeping the reverted commit's scope: under `[[packages]]`
  the scope names the line the revert moves. For the last commit:
  `git commit --amend -m ':rewind:(<scope>)<sigil> '"$(git log -1 --format=%B)"`.
- **A revert whose quotes do not open with a subject the grammar reads** — the
  revert of a merge, of a `fixup!`, `squash!` or `amend!` commit, of a bot
  commit, or of a commit from before glyph. Reword it the same way, with the
  highest sigil among the commits it takes back, or `!` when it takes away
  something a published release offers that someone could use or reference.
- **The placeholder `git revert --reference` writes** under `--no-edit`
  (`# *** SAY WHY WE ARE REVERTING ON THE TITLE LINE ***`). Replace it with a
  subject of your own, worded the same way: the sigil of the commit the body
  names (`~` for a `=`), or `!` when the revert takes away something a
  published release offers that someone could use or reference.

Under `--conventional` the reword is `revert(<scope>)<sigil>:` where the
gemoji preset writes `:rewind:(<scope>)<sigil>`. A revert worded either way is
an ordinary commit, counted at the sigil written.

A refused revert is caught later than other refused messages, because when a
`git revert` meets no conflict, it commits without running the `commit-msg`
hook, even under `--edit`:

- `commit-msg` sees a revert only when git stopped before committing it, at a
  conflict or under `--no-commit`, and `git revert --continue` or
  `git commit` finishes it. The hook lets the revert through with the reason
  as a warning, as it does every message a pattern marks `unlandable`.
- `pre-push` blocks it only on a push to the default branch, as it blocks
  every violation; on a push to another branch it prints the reason.
- On a topic branch, the pull request's lint job (the `lint.yml` caller) is
  the first to fail, and it names the reason. The merge-preview comment says
  only that glyph could not compute a verdict, and points at that job.

What glyph does not do with a revert:

- **It never cancels a change against its revert.** A change reverted before
  its release still counts toward that release, and the notes list both the
  change and the revert: a reverted `!` still makes a major, and a reverted
  `^` a minor. Say what the release does not ship in the draft's hand region,
  above the hand marker (the `<!-- glyph: … -->` line step 5 shows). When a
  change and its revert are commits of one pull request, drop both before
  merging it, because the release counts each of a pull's commits.
- **It reads only the subject.** It does not follow `This reverts commit …`, so
  it does not know which commit a revert undoes or whether a release offers
  that commit, and it does not check the sigil of a revert you worded
  yourself.
- **It counts one reverted commit per revert commit.**
  `git revert --no-commit A B` names only the last commit it reverts in the
  message. Revert each commit on its own, or word the subject yourself with
  the highest sigil among them.
- **It counts nothing when the change comes back as the reverted commit
  itself, under its own sha**, where a rebased copy, with a new sha, counts
  again (DESIGN §4).

DESIGN §3, "A revert counts as the commit it reverts", has the reasons.

## Packages — several version lines in one repository

A repository that versions more than one thing declares each as a
`[[packages]]` subtree; each gets its own tag line, its own walk base and
its own verdict, and the mode is **independent** only — every package moves
for its own reasons (a repository that wants everything to move together is
the single line it already is):

```toml
[[packages]]
# Tags are haiku/vX.Y.Z — the Go multi-module rule, not configurable (a major
# version subdirectory folds into the major: pubsub/v2 tags as pubsub/v2.x.y).
path = "haiku"
# What a commit scope may call it. Default: the last path segment (a major
# version subdirectory keeps its parent: pubsub/v2) — a name no pattern's
# scope can spell does not load.
# name = "haiku"

[[packages]]
# Optional: the root package keeps the bare vX.Y.Z line.
path = "."
# Its default "." is no preset scope's word: under the presets name is required.
name = "core"
```

`glyph init` writes this paragraph commented out, and uncommenting its
entries where they stand is all a declaration takes. Moved, an entry loads
only where its keys run to the next table header or the end of the file: a
`[[packages]]` header placed in front of other keys swallows them — the
top-level ones (`unknown keys packages.schema, …`) or another table's — at
exit 2, and a header uncommented without its `path` does not load. Declaration order decides
nothing about which line a commit moves — the longest path wins, below — and
only orders the per-line output.

A path must also be one git can tag: a segment `git check-ref-format`
refuses (`a b`, `x.lock`, `.hidden`, `c~d`, …), or a leading `-`, which
`git tag` refuses, does not load.

Which line a commit moves is read from its **own diff**, per commit — never
from a pull's net diff, which cannot tell a `^` under one module from a `~`
under another. Files under a package move that package (the longest path wins),
and a commit under no package moves the package its scope names
(`:sparkles:(haiku)^ …` on a shared README). A version claim nothing can carry —
a shared-only `~`, `^`, `!` or `%` with no such scope, or a scope naming a
package that owns none of the diff's files — is a lint-class refusal (exit 3)
wherever a diff is read: `lint --range`, `bump` / `notes --range`, the release
walk, and the pre-push hook on the default branch. DESIGN §4.1 rules 1–3 are the
full rule, with the escapes the refusal names. Files come from local git for
every commit the branch holds and from the API for a squash-merged pull's inner
commits, one request each. In a repository that declares no root package, that
is every commit touching only root files: `:memo:= …` passes and moves no line,
`:memo:(haiku)~ …` moves haiku, and `:memo:~ …` is refused at exit 3 by
`lint --range`, `bump` and the pre-push hook on the default branch, the refusal
naming the three ways out — name the line in the scope, write `=`, or declare
`path = "."` with a `name`; off the default branch the pre-push hook warns and
exits 0.

`bump` and `notes` then answer per line. **A tag names a line**:
`--since-tag=haiku/v0.1.0` or `--since-tag=below:haiku/v0.2.0` selects haiku
alone (what a tag-time notes step needs; a release candidate on the line,
`haiku/v0.2.0-rc.1`, selects it the same way and steps from its highest plain
tag), a bare `--since-tag` walks every line from its own highest tag the
released branch holds, and `--range` attributes from local git with every
commit pending on every line.
`--pr` reads a pull's messages, which carry no files: `bump --pr` and
`notes --pr` refuse at exit 2 and name `--since-tag` and `--range`, while
`preview --pr` answers per line, as below.
A package with no tag yet walks its whole history, and the warning offers a
baseline where one can be cut: `<prefix>v0.0.0` (`haiku/v0.0.0`) at the
commit before its first change — `<prefix>vN.0.0` on a line whose path ends
in a major-version subdirectory (`pubsub/v2` → `pubsub/v2.0.0`) — a tag that
takes that number, so the line's first release steps from it
(`pubsub/v2.1.0`); a line whose first change is the root commit has no
commit before it and is offered none. Past the walk cap the refusal names
the same tag. Each line answers separately on stdout and in `--json`
(`glyph bump --help`, `glyph notes --help`); upload to a row's `tag`, never
its `next`, and read an absent key as empty (`jq -r '.next // empty'`).
The follow-up job that attaches per line sets `GH_TOKEN: ${{ github.token }}`
and `GH_REPO: ${{ github.repository }}` — with no checkout, gh cannot tell
which repository it is in — and needs `contents: write` of its own. With
that second job in the file, the grants move from the workflow level to the
jobs: `permissions: { contents: read }` at the top,
`permissions: { contents: write, pull-requests: read }` under `release:`, and
`permissions: { contents: write }` under the follow-up job. The caller stub's
workflow-wide `contents: write` over two jobs is what zizmor's
`excessive-permissions` audit refuses.

`release` keeps **one rolling draft per line** (`haiku/v0.2.0` beside
`curry/v0.1.1`); `glyph release --help` states the upsert order, the per-line
compare links, the shared `target` and the `--json` shape. A bare `vX.Y.Z`
draft in a repository that declares packages but no root package is the
single line's residue and is deleted with a notice on the first packages
run — `release --dry-run` names it without deleting it, so move any
hand-written prose it carried into the line's own draft first. GitHub's
Latest badge lands on whichever line a human or an AI published last; glyph
never sets `make_latest`. A tag that selects one line converges that line alone.

`preview --pr` posts one headline per line the pull touches — `**haiku** —
🔼 Merging this PR raises **minor** — the next release becomes
**haiku/v0.1.0 → haiku/v0.2.0**.`, a line with no tag naming its first
release instead (`the first release here would be **travel/v0.1.0**`) except
on a shallow checkout, which names no version for a line with no tag within
its reach — with one commit table per line and the
notes preview per line; a line the pull does not touch is not mentioned, and
a shared-only `^` is refused at exit 3 here first, while the branch can
still be fixed. The reusables (`pr-verdict.yml`, `release.yml`) render what
the binary hands them: `release.yml` passes the per-line verdicts through as
its `packages` output and refuses `app` / `binary` on a packages repository,
and every `pr-verdict.yml` output — `breaking` included — is `""` there, not
computed, so a gate fails safe.
A repository without `[[packages]]` is untouched by all of this, byte for
byte.

## Exit codes

`0` ok · `1` no release (soft), on the condition the *soft no-release* entry
in [`docs/glossary.md`](docs/glossary.md#6-exit-codes-and-streams) gives each
command · `2` usage · `3` convention violation (a commit under `lint`, the
repository's own configuration under `doctor`) ·
`4` no trustworthy answer — API/git/IO, or a refusal to hand down a verdict
glyph will not stand behind (an incomplete walk, the published floor, the
whole-history walk cap, a `release` body over GitHub's cap, a `release` write
off the default branch) · `130` interrupted.

The integers are a frozen machine API — CI gates branch on the exact value, so
assert the code, never truthiness (`if glyph …` cannot tell `3` from `2`).

glyph's stderr has a shape too — `::` workflow annotations, then, on a failure
that is not silent, one JSON error envelope, written last — so read the
envelope the way the *error envelope* entry in
[`docs/glossary.md`](docs/glossary.md#6-exit-codes-and-streams) says, never by
handing stderr whole to `jq`. What a walk's API-lag `::warning::` lines — the
ones saying a commit `is not known to GitHub yet` — say is on stdout too (the
direct-push warning, which names lag only as a possible cause, is not):
`bump`, `notes`, `release` and `preview` `--json` carry
`unknown: [{sha, arm}]`, the commits GitHub had not indexed, each with the
arm it took — `message` (read from its own message, which a pattern claims),
`unclaimed` (no pattern claims it: counted none), `merge` (a merge commit
whose pull could not be resolved: nothing counted) or `excluded` (an
`exclude_authors` author's whose pull could not be resolved: nothing
counted) — and leave the key out when there are none.

## Working on glyph

Maintaining glyph: see [`CLAUDE.md`](CLAUDE.md).

## License

MIT © akira-toriyama
