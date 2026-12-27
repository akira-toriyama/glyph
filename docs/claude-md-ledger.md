# CLAUDE.md rule ledger (glyph)

Target = **glyph's repo CLAUDE.md** ([`CLAUDE.md`](../CLAUDE.md)). The global CLAUDE.md keeps its own ledger in dotfiles ([`docs/claude-md-ledger.md`](https://github.com/akira-toriyama/dotfiles/blob/main/docs/claude-md-ledger.md)), which scopes each repository's CLAUDE.md to a ledger of the same format under that repository's docs/; this is glyph's.

**Rule bodies are not transcribed here** — CLAUDE.md is their canonical source. The deletion log alone is the exception: its canonical source is gone, so this is the only record left.

## Deletion log (2026-11-28, e-b76m, old version = `0e7b638`)

Restore a row verbatim with `git show 0e7b638:CLAUDE.md`. Every home below was read at `0e7b638` before the pointer replaced the text. As in the dotfiles ledger, a deleted rule comes back without discussion if an accident of the same shape recurs; a pointed row's text comes back if its home stops saying it.

| Deleted rule/description | Kind | Why deleted | Original incident / revival condition |
|---|---|---|---|
| check.sh exits 2 on a dirty tree, `ALLOW_DIRTY=1` runs anyway and says so in the final line (Verification section) | runtime self-describing | check.sh's own refusal (`scripts/check.sh` 185-188) exits 2 and names `ALLOW_DIRTY=1` and the final line | if a green over a dirty tree gets reported as a claim about HEAD |
| A rewritten `-update` golden needs a `Golden-change: <reason>` trailer on every commit; read the golden diff as the format spec before committing (Generated and pinned data section) | runtime self-describing | golden-gate's `::error` (`scripts/golden-gate.sh` 67) names the trailer and says the diff is the spec change to read as one; check.sh mirrors the gate, so it fires before the push | if a golden rendering bug lands with the trailer on it |
| dist-gate wants an added or modified `internal/workflows` test or a `Dist-gate-exempt` trailer, a same-action SHA pin swap stands it down, glossary §7 has the term (CI gates section) | runtime self-describing | dist-gate's `::error` (`scripts/dist-gate.sh` 157) names both ways out, the stand-down announces itself (139), and check.sh mirrors the gate | if the refusal text loses either way out |
| Which mechanism moves which of the six pins, and that below a major fleet-automerge merges them (Blast radius, Why) | canon duplicate | the hub's `docs/glyph-rollout-runbook.md` pin table and the paragraph under it (24-42) | if the home stops saying it (the pointer survives) |
| README's Exit codes section, DESIGN §5 and glossary §6 as the copies held lockstep (Exit codes section) | canon duplicate | `internal/workflows/doc.go` header (17-22) | if the home stops saying it (the pointer survives) |
| The list of out-of-Go consumers: the reusables, the release-notes action, the hooks, `smoke.sh`, `fleet-preflight.sh` (Exit codes, Why) | canon duplicate | `TestOutOfGoConsumersBranchOnTheContractIntegers` is the inventory (`internal/workflows/exitcodes_test.go` 326) | if the home stops saying it (the test's name survives) |
| Any hook failure but 3, an unbuildable wrapper included, is one stderr line and an exit-0 pass-through (PATH section, Why) | canon duplicate | DESIGN §7, `commit-msg-hook-fires` (`docs/DESIGN.md` 5356-5360) | if the home stops saying it (the pointer survives) |
| check.sh declares its gates in a manifest and reconciles at the end, a gate that did not run withholds the ✓ line (Verification) | canon duplicate | `scripts/check.sh` header (1-7) | if the home stops saying it (the order to read the final line survives) |
| A missing tool fails rather than skips, `nix develop` supplies golangci-lint, govulncheck is fetched `@latest` (Verification) | canon duplicate | check.sh header (7), its refusal (475), its go-vuln comment (482) | if the home stops saying it (that the run needs the network survives) |
| Where check.sh finds the hub (the sibling clone or `GLYPH_FLEET_HUB`), the tag fetched into a private repository, the clone never written (Verification) | canon duplicate | check.sh's `hub_at` comment (126-148) | if the home stops saying it (the gates it judges, the unreachable-origin line and bite's committed-history rule survive) |
| `-count=1` is absent because go-ci.yml omits it, taplo is unmirrored for actionlint's reason (Verification) | canon duplicate | check.sh at its `go test` line (300) and its NOT-mirrored manifest (60-74) | if the home stops saying it (the order not to "fix" them survives) |
| fleet-preflight needs `gh`, `jq`, a token and sibling clones, which is why it is not a check.sh gate (Verification) | canon duplicate | `scripts/fleet-preflight.sh` header (81, 108-111), its refusals (174, 233-234, 247) and the skip it prints for a missing sibling clone (524) | if the home stops saying it (the pointer survives) |
| Where `--since-tag` and `--range` disagree: a squash subject nobody claims, measured 2026-11-04; why the lint differential compares the finding set (lint's two answer codes hid eight repos) (Verification) | canon duplicate | fleet-preflight.sh header, its bump probe (32-57), and `probe_lint`'s comment (300-308) | if the home stops saying it (the order not to re-make either correction survives) |
| glyph-monorepo-livefire's lines, the nested `travel/onsen`, rolling drafts, what release / e2e / artifact-probe do (Verification) | canon duplicate | glyph-monorepo-livefire `README.md` (5-16, 62-71) | if the home stops saying it (the order not to rewrite its frozen coordinates survives) |
| fuzz-smoke discovers targets and both CI and check.sh run it (Generated and pinned data) | canon duplicate | `scripts/fuzz-smoke.sh` header (2-4) | if the home stops saying it (that a new target needs no CI edit survives) |
| table.json: specific above broad, location above kind, a unique `name`, a `description` with its borders, `absorbs`; the test rejects a code GitHub does not draw and a non-canonical line; `glyph emoji` prints the file byte for byte (table.json section) | canon duplicate | DESIGN §2 "The gemoji dictionary" (958-971) and `internal/emoji/emoji_test.go`'s failure messages (the canonical-form failure, 55, stands in for the byte-for-byte print) | if the home stops saying it (insert by specificity and the `"?"` trick survive) |
| bite's two waivers and that a trailer must parse under `git interpret-trailers` (CI gates section) | canon duplicate | the hub's `docs/go-bite.md` (73-96) | if the home stops saying it ("at least one bites", weaker than mutations.sh, survives) |
| What `internal/workflows` tests (the install action's single source, `fetch-depth: 0`, the envelope sieve), the `@vX.Y.Z` placeholder in commented stubs, and that executable `uses:` pin a real vX.Y.Z (CI gates section) | canon duplicate | `internal/workflows/doc.go` header (1-15) for the install action's single source and the placeholder; the package's failure messages for `fetch-depth: 0` (workflows_test.go 632), the envelope sieve (docyaml_test.go 718) and the real pin (workflows_test.go 500-503) | if the home stops saying it (the positive-control order survives) |
| `actions/*` and `akira-toriyama/*` may ride tags (CI gates section, zizmor) | canon duplicate | `.github/zizmor.yml` `unpinned-uses` policy (11-22) | if the home stops saying it (the pinning order survives) |
| dependabot.yml is a base plus one `dependabot.d/<ecosystem>.yml` block per manifest, and a base-only overwrite erases ecosystems (Files section) | canon duplicate | `.github/dependabot.yml` header (1-8), the hub's `fleet/README.md` (22-28) | if the home stops saying it (that glyph's copy legitimately differs survives) |

## Deletion log (2026-11-29, e-b76m, old version = `15bf137`)

Restore the row verbatim with `git show 15bf137:CLAUDE.md`. Its home was written in the change that replaced the text with the pointer.

| Deleted rule/description | Kind | Why deleted | Original incident / revival condition |
|---|---|---|---|
| Which § holds which topic, since the numbers are not a reading order: §4 the release-time walk, §3 classification and the fold, §2 message grammar and lint rules, §5 architecture and the stream contract, §7 `doctor` (Where the facts live) | canon duplicate | DESIGN's Contents (`docs/DESIGN.md` 8-50): which section holds what is a fact about DESIGN's layout, and the Contents covers every section where the table named five | if the home stops saying it (the pointer survives) |

## Deletion log (2026-12-11, e-yz7b, old version = `86e7826`)

Restore the row verbatim with `git show 86e7826:CLAUDE.md`.

| Deleted rule/description | Kind | Why deleted | Original incident / revival condition |
|---|---|---|---|
| Never delete the two archived harnesses the rule named, and never give their names to new repositories, because DESIGN.md, tests and the mutation ledger cite their pulls and runs (Verification) | superseded | the user ruled on 2026-12-10 (e-yz7b) to delete four harnesses, these two among them; t-16dz rewrote their citations as dated facts, and the Verification rule on which repositories DESIGN.md, code, tests and the mutation ledger may cite replaced this one | 2026-12-08: a session agreed to delete both before it had counted their citations. Revival: none, since both repositories are gone |

## Deletion log (2026-12-27, e-40qy, old version = `44283ca`)

Restore the row verbatim with `git show 44283ca:CLAUDE.md`.

| Deleted rule/description | Kind | Why deleted | Original incident / revival condition |
|---|---|---|---|
| Run `sh scripts/repin-vendorhash.sh` before the push after a hand edit of `go.mod` / `go.sum`, because no CI job here catches a stale `vendorHash` (the section "one edit that nothing guards") | runtime self-describing | the reason was false: go-ci.yml's 'vendorHash stamps' step is part of the required `ci / test (ubuntu-latest)`. check.sh runs the same comparison before the push, and the refusal of `scripts/repin-vendorhash.sh --check` names the command and that it needs nix (168) | if a stale `vendorHash` reaches `main` |
