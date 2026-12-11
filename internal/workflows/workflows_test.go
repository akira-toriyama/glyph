package workflows

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The three reusable workflows that install glyph to run it against a caller's
// repo. Each MUST reach the binary through the shared composite action, never
// through its own inline copy of the download.
var reusables = []string{"lint.yml", "pr-verdict.yml", "release.yml"}

// fetchDepthFull is actions/checkout's full-history setting as a workflow
// writes it. Matched as its own YAML key so a `fetch-depth: 0` inside a quoted
// string or a heredoc cannot satisfy it.
var fetchDepthFull = regexp.MustCompile(`(?m)^\s*fetch-depth:\s*0\s*$`)

// Tokens that belong ONLY in the composite action .github/actions/install now.
// If any reappears in a reusable's executable body, the security-critical
// install logic has been re-inlined — the exact duplication (and the
// linux/darwin drift) this extraction removed. Checked against comment-stripped
// text so the header prose ("provenance-verified with `gh attestation verify`")
// does not trip it.
var installOnlyTokens = []string{
	"gh attestation verify",
	"releases/download",
	"sha256sum",
	"shasum",
	"curl",
}

// A hand-bumped version default — `default: v0.4.0` — is a lockstep-drift
// source: a reusable sitting at v0.4.0 through the v0.5.0 tag installs one
// binary while its callers pin @v0.5.0. The reusables derive the version from
// job.workflow_ref, so no reusable may carry a concrete version default.
var hardcodedVersionDefault = regexp.MustCompile(`(?m)default:\s*["']?v[0-9]`)

// selfCheckout matches the two lines of a runtime self-checkout —
// `actions/checkout` of job.workflow_repository at job.workflow_sha into
// `.glyph-action`, the only way a workspace-relative `uses: ./.glyph-action/…`
// can find the install action; `$/` resolves to glyph's own tree at that commit
// without it (measured on glyph-livefire #135).
var selfCheckout = regexp.MustCompile(`(?m)^\s*(repository|ref):\s*\$\{\{\s*job\.workflow_(repository|sha)\s*\}\}`)

// workspaceRelativeUses matches an executable `uses: ./…` step — the form that
// resolves against the CALLER's checkout inside a reusable workflow, and the
// line zizmor 1.30+ reports as `self-repository` everywhere.
var workspaceRelativeUses = regexp.MustCompile(`(?m)^\s*-?\s*uses:\s*["']?\./`)

// fullLineComment matches a YAML line that is only a comment (optional indent,
// then '#'). Trailing inline comments are left in place; none of the sentinels
// below appear in one, and stripping them would risk cutting `#` inside a
// quoted string.
var fullLineComment = regexp.MustCompile(`(?m)^[ \t]*#.*$`)

func repoFile(t *testing.T, rel string) string {
	t.Helper()
	// The test runs in internal/workflows; the repo root is two levels up
	// (the same shape as the repo's golden-file tests).
	b, err := os.ReadFile(filepath.Join("..", "..", rel))
	if err != nil {
		t.Fatalf("reading %s: %v", rel, err)
	}
	return string(b)
}

// code returns the workflow text with whole-line comments removed, so an
// assertion about the executable body is not fooled by documentation prose.
func code(raw string) string {
	return fullLineComment.ReplaceAllString(raw, "")
}

func TestReusablesInstallThroughComposite(t *testing.T) {
	// Positive control: the default lint.yml carried from fc97b56 until 14bf397
	// derived the version.
	const canary = "        default: v0.4.0"
	if !hardcodedVersionDefault.MatchString(canary) {
		t.Fatalf("hardcodedVersionDefault no longer matches the default it was written to ban (%q) — "+
			"the absence asserted below is vacuous", canary)
	}

	for _, name := range reusables {
		t.Run(name, func(t *testing.T) {
			raw := repoFile(t, filepath.Join(".github", "workflows", name))
			body := code(raw)

			// The install logic must be gone from the executable body...
			for _, tok := range installOnlyTokens {
				if strings.Contains(body, tok) {
					t.Errorf("%s still contains inline install token %q; it belongs only in "+
						".github/actions/install/action.yml (re-inlining reintroduces the "+
						"duplicated, drift-prone download)", name, tok)
				}
			}

			// ...and replaced by the self-repository reference to the shared
			// composite action (`$/` names this file's own repository at the
			// pinned commit; `./` would name the caller's checkout). Presence is
			// demanded of the executable BODY, not the raw text: a commented
			// caller stub quoting the same string would otherwise satisfy the
			// requirement while the real step is gone.
			if !strings.Contains(body, "uses: $/.github/actions/install") {
				t.Errorf("%s does not use the shared install action "+
					"(expected `uses: $/.github/actions/install`)", name)
			}

			// No runtime self-checkout may return: it exists only so that a
			// workspace-relative `./.glyph-action/…` has something to resolve
			// against; beside `$/` it is a fetch nothing reads, and actionlint
			// 1.7.12 reports its job.workflow_repository / job.workflow_sha as
			// undefined, because .github/actionlint.yaml waives workflow_ref
			// alone. Positive control: the two lines of that checkout.
			const checkoutCanary = "          repository: ${{ job.workflow_repository }}\n          ref: ${{ job.workflow_sha }}\n"
			if !selfCheckout.MatchString(checkoutCanary) {
				t.Fatalf("selfCheckout no longer matches the self-checkout it was written to ban (%q) — "+
					"the absence asserted below is vacuous", checkoutCanary)
			}
			if loc := selfCheckout.FindString(body); loc != "" {
				t.Errorf("%s checks glyph's own tree out at runtime again (%q); `$/` reaches the install action "+
					"without it, and actionlint reports job.workflow_repository / job.workflow_sha as undefined", name, strings.TrimSpace(loc))
			}
			if strings.Contains(body, ".glyph-action") {
				t.Errorf("%s still names the `.glyph-action` checkout path; nothing checks glyph out at runtime any more", name)
			}

			// The version derivation stays: job.workflow_ref is the tag the
			// caller pinned, and the binary it installs.
			if !strings.Contains(body, "job.workflow_ref") {
				t.Errorf("%s is missing job.workflow_ref; the version cannot be derived", name)
			}

			// No hand-bumped version default may return.
			if loc := hardcodedVersionDefault.FindString(raw); loc != "" {
				t.Errorf("%s carries a hardcoded version default (%q); the version must be "+
					"derived from job.workflow_ref so it cannot drift out of lockstep", name, strings.TrimSpace(loc))
			}
		})
	}
}

// The verdict fields pr-verdict.yml exposes to a caller. Each has to survive
// THREE hops — step -> job -> workflow_call — and a break in any one of them is
// silent: GitHub resolves a dangling ${{ }} to the empty string, so the caller
// sees "" and a gate reading empty-as-none would pass every PR. Nothing in the
// YAML expresses that chain, which is why it is asserted here.
var verdictOutputs = []string{"level", "next", "current", "breaking"}

// TestPRVerdictExposesTheVerdictToCallers guards the wiring sill's api-guard
// gate depends on: without these outputs the level is computed, posted
// as prose, and discarded, leaving a caller to install glyph itself, re-grep the
// convention, or parse the comment — each of which forks the rules.
func TestPRVerdictExposesTheVerdictToCallers(t *testing.T) {
	raw := repoFile(t, filepath.Join(".github", "workflows", "pr-verdict.yml"))
	body := code(raw)

	for _, name := range verdictOutputs {
		// hop 3: workflow_call.outputs.<name>.value <- the job
		wantCall := "value: ${{ jobs.verdict.outputs." + name + " }}"
		if !strings.Contains(body, wantCall) {
			t.Errorf("pr-verdict.yml does not expose %q to callers (expected %q); "+
				"a caller cannot gate on a verdict it cannot read", name, wantCall)
		}
		// hop 2: jobs.verdict.outputs.<name> <- the step
		wantJob := name + ": ${{ steps.verdict.outputs." + name + " }}"
		if !strings.Contains(body, wantJob) {
			t.Errorf("pr-verdict.yml job does not publish %q (expected %q); the "+
				"workflow_call output would silently resolve to the empty string", name, wantJob)
		}
		// hop 1: the step actually writes it
		if !strings.Contains(body, "echo \""+name+"=$") {
			t.Errorf("the compose step never writes %q to $GITHUB_OUTPUT", name)
		}
	}

	// The step the job reads its outputs from must exist under that id.
	if !strings.Contains(body, "id: verdict") {
		t.Error("the compose step lost `id: verdict`; every job output would resolve to the empty string")
	}

	// The verdict and the comment must come from ONE computation. Dropping
	// --json would mean either losing the outputs or adding a second API walk
	// that could disagree with the comment.
	if !strings.Contains(body, "--json") {
		t.Error("pr-verdict.yml no longer calls glyph preview with --json; the body and the " +
			"machine verdict must come from one payload, not two walks that can disagree")
	}

	// `[ x = y ] && flag=true` leaves the flag unset whenever the test is false,
	// and the step's `set -u` then aborts at the echo that writes it: every
	// non-major PR would fail the job, so the shape is banned here.
	breakingByAnd := regexp.MustCompile(`\[\s*"\$level"\s*=\s*"major"\s*\]\s*&&`)
	const canary = `[ "$level" = "major" ] && breaking=true`
	if !breakingByAnd.MatchString(canary) {
		t.Fatalf("the pattern no longer matches the shape it bans (%q) — the absence asserted below is vacuous", canary)
	}
	if breakingByAnd.MatchString(body) {
		t.Error("breaking is derived with `[ ... ] && flag=true`, which leaves breaking unset on " +
			"every non-major PR, so the step's set -u fails the job; derive it with the case " +
			"whose empty arm keeps an empty level empty (t-xbk0), not an if/else")
	}

	// The fork-skip contract has to stay documented: it is the one way a caller
	// gets "" and the one way a naive gate silently passes an uninspected PR.
	// Deliberately RAW where every other presence check reads code(): this one
	// demands documentation, and documentation living in a comment is the
	// requirement being met, not the loophole.
	if !strings.Contains(raw, "NOT COMPUTED") {
		t.Error("pr-verdict.yml no longer documents that a skipped (fork) job yields empty " +
			"outputs meaning NOT COMPUTED; a caller reading empty as `none` fails open")
	}
}

// changelogDisable matches a `disable:` set truthy anywhere in .goreleaser.yaml.
// The only block that carries one today is `changelog:`; a future pipe that
// legitimately needs `disable: true` should narrow this, not delete it.
var changelogDisable = regexp.MustCompile(`(?m)^\s*disable:\s*["']?true`)

// TestReleaseNotesReachGoReleaser guards the pairing that shipped v0.8.2 with an
// empty release body.
//
// GoReleaser loads --release-notes INSIDE the changelog pipe: changelog.Run
// reads ctx.ReleaseNotesFile and returns early before generating anything, while
// changelog.Skip short-circuits the whole pipe on `changelog.disable`. So
// `disable: true` does not merely turn off generation — it discards the notes
// file too, and the release ships empty. The two halves (workflow passes the
// flag, config keeps the pipe alive) are only correct together, and nothing in
// either file can express that on its own.
func TestReleaseNotesReachGoReleaser(t *testing.T) {
	workflow := repoFile(t, filepath.Join(".github", "workflows", "goreleaser.yml"))
	config := repoFile(t, ".goreleaser.yaml")

	// Half one: the workflow renders the notes with glyph — through the
	// release-notes action since t-4fpn — and hands them over.
	body := code(workflow)
	for _, want := range []string{"uses: $/.github/actions/release-notes", "--release-notes"} {
		if !strings.Contains(body, want) {
			t.Errorf("goreleaser.yml no longer contains %q; glyph's own releases must be "+
				"described by `glyph notes`, not GoReleaser's raw commit subjects (t-8hqn)", want)
		}
	}
	if !strings.Contains(code(repoFile(t, filepath.FromSlash(releaseNotesAction))), "notes --since-tag") {
		t.Error("the release-notes action no longer runs `glyph notes`; goreleaser.yml hands GoReleaser " +
			"a file nothing wrote")
	}

	// Half two: the changelog pipe stays enabled so that flag is actually read.
	// Positive control: the line v0.8.2 shipped with (135cb8d).
	const canary = "  disable: true"
	if !changelogDisable.MatchString(canary) {
		t.Fatalf("changelogDisable no longer matches the line that emptied v0.8.2's body (%q) — "+
			"the absence asserted below is vacuous", canary)
	}
	if loc := changelogDisable.FindString(code(config)); loc != "" {
		t.Errorf(".goreleaser.yaml sets %q; that skips the changelog pipe, which is the "+
			"pipe that loads --release-notes — the release body ships EMPTY (v0.8.2 did). "+
			"Neuter the built-in generator with a filter instead of disabling the pipe.",
			strings.TrimSpace(loc))
	}

	// ...and the built-in generator stays neutered, so a run WITHOUT the flag
	// yields an empty body rather than falling back to raw subjects.
	if !strings.Contains(code(config), `- ".*"`) {
		t.Error(".goreleaser.yaml no longer excludes every commit from the built-in changelog; " +
			"without that filter a goreleaser run that misses --release-notes silently falls back " +
			"to raw commit subjects (the unescaped-@mention surface t-8hqn removed)")
	}
}

// gitVersionSort matches git's version sort in either direction — the heart of
// any shell re-derivation of a version order (`git tag --sort=v:refname`).
var gitVersionSort = regexp.MustCompile(`--sort=-?v:refname`)

// gitDescribe matches the other shell predecessor resolver: the one a
// consumer's own notes step reaches for, which the release-notes action is
// built to replace (t-4fpn).
var gitDescribe = regexp.MustCompile(`\bgit describe\b`)

// TestReleaseNotesWalkBaseIsResolvedByGlyph guards where the notes step's walk
// base comes from: the binary, never shell (t-s5n4).
//
// At tag-push time the new tag is already the highest v*, so the base is the
// highest version tag STRICTLY below it — a version comparison. A
// goreleaser.yml step re-deriving that answer with awk over
// `git tag --sort=v:refname` — a refname sort, not a version order — hand-copies
// back into shell the exact defect 012bfba removed from the binary's own
// resolver, where the Go regression tests cannot see it. On tags
// {v1.0.0-rc1, v1.0.0, v1.0.1} such a shell derivation answers v1.0.0-rc1 as
// v1.0.1's predecessor (released commits re-folded into the notes), and an
// EMPTY predecessor for the lowest-sorted tag (exit 1 — no binaries, no cask,
// no attestation, behind a tag that already exists). `--since-tag=below:` is
// the binary answering the same question with every tag parsed and compared
// as a version. A consumer's own copy of the step resolving it with
// `git describe --tags --abbrev=0 HEAD^` — an ancestry walk to the nearest
// tag — takes a release candidate as the base (v3.3.0-rc.2 for v3.3.0, where
// below: walks from v3.2.0), so the action built to replace those copies
// (t-4fpn) is held to the same rule.
func TestReleaseNotesWalkBaseIsResolvedByGlyph(t *testing.T) {
	workflow := code(repoFile(t, filepath.Join(".github", "workflows", "goreleaser.yml")))
	action := code(repoFile(t, filepath.FromSlash(releaseNotesAction)))

	// The affirmative half: the action hands the predecessor question to the
	// binary, bound to the tag being cut, and goreleaser.yml hands the action
	// the tag it is cutting.
	if !strings.Contains(action, `--since-tag="below:$tag"`) {
		t.Error(`the release-notes action no longer walks --since-tag="below:$tag"; the walk base ` +
			"must be resolved by glyph itself — a shell derivation re-inherits the tag-order defect " +
			"012bfba removed from the binary (t-s5n4)")
	}
	if !strings.Contains(action, `tag="${TAG:-${GITHUB_REF_NAME:-}}"`) {
		t.Error("the release-notes action no longer takes the tag from its input, else from the ref the " +
			"job runs on — a tag-push job's GITHUB_REF_NAME is the tag being cut")
	}
	if !strings.Contains(workflow, "tag: ${{ github.ref_name }}") {
		t.Error("goreleaser.yml no longer hands the action the tag it is cutting")
	}

	// Positive controls for the absences below: each pattern must recognise
	// the derivation it exists to keep out.
	retired := `prev="$(git tag --list 'v*' --sort=v:refname | awk -v cur="$GITHUB_REF_NAME" '...')"`
	if !gitVersionSort.MatchString(retired) {
		t.Fatal("canary: gitVersionSort no longer matches the retired shell derivation it exists to keep out")
	}
	consumers := `base="$(git describe --tags --abbrev=0 --match 'v[0-9]*' HEAD^ 2>/dev/null)"`
	if !gitDescribe.MatchString(consumers) {
		t.Fatal("canary: gitDescribe no longer matches the consumers' retired derivation it exists to keep out")
	}
	for name, body := range map[string]string{"goreleaser.yml": workflow, "the release-notes action": action} {
		for _, re := range []*regexp.Regexp{gitVersionSort, gitDescribe} {
			if loc := re.FindString(body); loc != "" {
				t.Errorf("%s's executable body resolves the walk base in shell (%q): a refname sort or an "+
					"ancestry walk, not a version order — with a prerelease tag present it hands back a wrong or "+
					"empty walk base; resolve the base inside glyph (--since-tag=below:) instead", name, loc)
			}
		}
	}
}

func TestCompositeActionIsSingleSource(t *testing.T) {
	raw := repoFile(t, filepath.Join(".github", "actions", "install", "action.yml"))
	// Every presence check below reads the comment-stripped body: the header's
	// usage example is a comment quoting much of the same text, so a raw match
	// would keep passing after the executable half was deleted.
	body := code(raw)

	if !strings.Contains(body, "using: composite") {
		t.Error("install action is not `using: composite`")
	}

	// The install internals live here and only here. Vocabulary, deliberately:
	// the description: scalar alone satisfies the first entry, so that each
	// check RUNS is TestInstallActionInstallsOnlyWhatItVerified's, which
	// executes the step.
	for _, want := range []string{
		"gh attestation verify",
		"--signer-workflow akira-toriyama/glyph/.github/workflows/goreleaser.yml",
		"releases/download",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("install action is missing %q — it is meant to be the single source of the install logic", want)
		}
	}

	// The github context is NOT available when a composite action's manifest is
	// loaded — a `${{ github.* }}` expression in a live scalar (even an input
	// description string, which GitHub still template-evaluates) fails the load
	// with "Unrecognized named-value: 'github'" the first time the action is used.
	// That shipped once in v0.6.0 and only a canary caught it, because nothing
	// loads the manifest until a workflow actually calls the action. Checked
	// against comment-stripped text: GitHub's YAML parser drops comments before
	// the template evaluator runs, so a github expression in the header's usage
	// example (a comment) is fine — only a live one breaks the load. Every
	// composite action, not the install action alone: the second one shipped
	// with the same manifest shape and the same way to break it.
	actions, err := filepath.Glob(filepath.Join("..", "..", ".github", "actions", "*", "action.yml"))
	if err != nil || len(actions) < 2 {
		t.Fatalf("listing the composite actions: %v (%d found, want the install and release-notes actions at least)", err, len(actions))
	}
	for _, path := range actions {
		rel := filepath.Join(".github", "actions", filepath.Base(filepath.Dir(path)), "action.yml")
		manifest := code(repoFile(t, rel))
		if strings.Contains(manifest, "${{ github.") || strings.Contains(manifest, "${{github.") {
			t.Errorf("%s references the github context in a `${{ github.* }}` "+
				"expression outside a comment; that context is unavailable at manifest-load time "+
				"and fails the action load. Pass what you need as an input from the calling workflow step instead.", rel)
		}
	}

	// It must serve BOTH runner families: the whole point of extracting it was
	// that the inline copies had diverged (linux_amd64 + sha256sum vs
	// darwin_arm64 + shasum). Collapsing it back to one platform would re-break
	// whichever job runs on the other.
	for _, want := range []string{"linux", "darwin", "sha256sum", "shasum", "RUNNER_OS", "RUNNER_ARCH"} {
		if !strings.Contains(body, want) {
			t.Errorf("install action is missing %q — it must auto-detect OS/arch to serve the Linux and macOS jobs alike", want)
		}
	}
}

// TestPresenceChecksCannotBeSatisfiedByAComment is the non-vacuity canary for
// every presence assertion above that reads code(...). Measured in the
// 2026-07-22 audit: five presence checks in this file read the RAW text, so a
// whole-line comment quoting the required string satisfied them — the guarded
// step could be deleted and the requirement stayed green off its own
// documentation. This pins the mechanism that closed that: code() drops a
// whole-line comment entirely, and keeps the same bytes when they are
// executable. Trailing INLINE comments survive code() by design (see
// fullLineComment) — that residual acceptance is documented there, not here.
func TestPresenceChecksCannotBeSatisfiedByAComment(t *testing.T) {
	const doc = "# using: composite\n  #   uses: $/.github/actions/install\nname: x\n"
	for _, tok := range []string{"using: composite", "uses: $/.github/actions/install"} {
		if strings.Contains(code(doc), tok) {
			t.Errorf("code() kept %q from a whole-line comment; every presence check reading "+
				"code() can be satisfied by documentation again", tok)
		}
	}
	// Positive control: the same token outside a comment must survive, or
	// code() has started eating the executable body and every presence check
	// above would fail closed instead.
	if !strings.Contains(code("runs:\n  using: composite\n"), "using: composite") {
		t.Error("code() dropped an executable line; the presence checks above are now asserting against mutilated text")
	}
}

// glyphRef matches ANY reference to one of glyph's own reusable workflows or to
// its install action, capturing the ref it is pinned to. Anchored on the "@",
// never on a trailing "# pin a release tag": a commented reference may carry
// no trailing comment at all (pr-verdict.yml's gating example), and a matcher
// that needed one would silently skip it.
var glyphRef = regexp.MustCompile(`akira-toriyama/glyph/\.github/[^@\s]+@(\S+)`)

// versionPlaceholder is the literal the caller stubs must use instead of a
// concrete tag. Precedent: docs/DESIGN.md has used it since v0.6.0 (14bf397)
// and has needed zero maintenance across the eleven releases since.
const versionPlaceholder = "vX.Y.Z"

// concreteTag is what an EXECUTABLE `uses:` must carry — a real release tag.
var concreteTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

// workflowFiles lists every .yml under .github/workflows, so a new caller or a
// new reusable is covered without editing this test.
func workflowFiles(t *testing.T) []string {
	t.Helper()
	dir := filepath.Join("..", "..", ".github", "workflows")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading %s: %v", dir, err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".yml") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		t.Fatalf("no workflow files found under %s", dir)
	}
	return names
}

// TestCallerStubsCarryNoConcreteVersion pins the split that makes the
// reusables' headers maintainable: a COMMENTED reference to a glyph reusable
// — the one `uses:` line each reusable's header names as the caller README
// holds, pr-verdict.yml's gating example — shows @vX.Y.Z, an EXECUTABLE
// `uses:` shows a real tag.
//
// A concrete version in a comment cannot be kept current by any schedule of
// edits. A release tag is cut on a tree that was frozen BEFORE it (35–62s
// earlier on v0.10.0/v0.10.1/v0.10.2), so a version written into a reusable
// names the PREVIOUS release the moment it ships — the stubs read @v0.10.0
// while the tag was v0.10.2. The placeholder is not laziness; it is the only
// honest value.
func TestCallerStubsCarryNoConcreteVersion(t *testing.T) {
	stubs := map[string]int{}

	for _, name := range workflowFiles(t) {
		raw := repoFile(t, filepath.Join(".github", "workflows", name))
		for i, line := range strings.Split(raw, "\n") {
			m := glyphRef.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			ref, lineno := m[1], i+1
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				stubs[name]++
				if ref != versionPlaceholder {
					t.Errorf("%s:%d — commented caller stub pins the concrete ref %q; use @%s. "+
						"A tag is cut on a commit that already exists, so any version written in a "+
						"comment names the previous release the moment it ships (these read @v0.10.0 "+
						"under the v0.10.2 tag). Substituting the tag is the reader's job.",
						name, lineno, ref, versionPlaceholder)
				}
				continue
			}
			// Executable: this one really is resolved by Actions.
			if ref == versionPlaceholder {
				t.Errorf("%s:%d — executable `uses:` is pinned to the placeholder @%s, which is "+
					"not a ref and cannot resolve; pin a concrete release tag", name, lineno, versionPlaceholder)
			} else if !concreteTag.MatchString(ref) {
				t.Errorf("%s:%d — executable `uses:` is pinned to %q, which is not a vX.Y.Z release "+
					"tag; the binary version is derived from the tag, so a moving ref breaks lockstep",
					name, lineno, ref)
			}
		}
	}

	// Non-vacuity: every reusable names its caller in its header — the `uses:`
	// line README's caller is written around, at the placeholder — so a header
	// that quietly lost it (taking the invariant with it) fails here rather
	// than passing.
	for _, name := range reusables {
		if stubs[name] == 0 {
			t.Errorf("%s carries no commented reference to itself any more; its header names the caller "+
				"README holds, at @%s — this test has nothing left to guard", name, versionPlaceholder)
		}
	}
}

// fleetPinScrape is a version-shaped grep for a glyph reference (`@v` and
// digits): the matcher TestNaiveGrepSeesNoPinInTheReusables closes the trap
// for. It is NOT the fleet pin-audit's matcher — akira-toriyama/.github's
// audit step (.github/workflows/glyph-pin-audit.yml:243) runs
// scripts/glyph-pin-scan.sh, which strips comments and quotes, matches ANY
// `@ref` (scripts/glyph-pin-scan.sh:99) and classifies it, so there the
// comment filter is load-bearing: the literal `@vX.Y.Z` placeholder on an
// uncommented line reads as drift (scripts/glyph-pin-scan.sh:30-33).
var fleetPinScrape = regexp.MustCompile(`uses:[[:space:]]*akira-toriyama/glyph/[^@[:space:]]*@v[0-9][0-9.]*`)

// TestNaiveGrepSeesNoPinInTheReusables encodes WHY the concrete version is
// absent, so a well-meant "refresh the stubs to the current tag" cannot undo it
// by accident: applied to the RAW text, comments included, a version grep
// finds no glyph version in the reusables, because the placeholder is not
// version-shaped. That closes the grep trap at the source (wrong in BOTH
// directions: false drift from a stale stub, a real pin masked by one) for any
// consumer that greps for a version; the audit's own scan
// (akira-toriyama/.github .github/workflows/glyph-pin-audit.yml:243 running
// scripts/glyph-pin-scan.sh, whose matcher is :99) is a different matcher and
// relies on its comment filter (fleetPinScrape's doc).
func TestNaiveGrepSeesNoPinInTheReusables(t *testing.T) {
	// Positive control: a matcher that matches nothing would pass this test
	// vacuously for ever. Prove it still bites on the shape it is meant to find.
	const canary = "    uses: akira-toriyama/glyph/.github/workflows/lint.yml@v0.10.2"
	if !fleetPinScrape.MatchString(canary) {
		t.Fatalf("the version-shaped pattern no longer matches a real pin (%q); the rest of this "+
			"test would pass vacuously — fix the version-shaped pattern", canary)
	}

	for _, name := range reusables {
		raw := repoFile(t, filepath.Join(".github", "workflows", name))
		if found := fleetPinScrape.FindAllString(raw, -1); len(found) > 0 {
			t.Errorf("%s exposes %d version-shaped glyph reference(s) (%q) to a naive grep. "+
				"A reusable DEFINES the pin; it must never CARRY one, not even in a comment: a "+
				"version here is either false drift (the stub is stale by construction) or masks "+
				"a real pin for any consumer that greps for one. Use @%s.",
				name, len(found), strings.Join(found, ", "), versionPlaceholder)
		}
	}
}

// walkingWorkflows are the workflows whose checkout feeds a glyph command that
// WALKS: the three reusables, and goreleaser.yml, whose notes step walks
// below: the tag being cut.
var walkingWorkflows = []string{"lint.yml", "pr-verdict.yml", "release.yml", "goreleaser.yml"}

// TestWalkingReusablesCheckOutFullHistory pins `fetch-depth: 0` on EVERY
// checkout step of every walking workflow.
//
// actions/checkout defaults to fetch-depth: 1 — a shallow clone. glyph now
// reports that as an incomplete walk and refuses the irreversible half of a
// release on it, so losing this line no longer produces a silently wrong
// version. What it produces instead is a repository that can never publish:
// every release run declines to touch the draft and says why, for ever, because
// nothing about a workflow heals itself the way API lag does. At tag time
// (goreleaser.yml) the walk ships a placeholder body on the tag's own release.
//
// The line is one token in a YAML file that no test compiles and no reviewer
// misses the absence of, and it is only ever noticed by its consequence. It
// is held per checkout step, not per file: the same token under another
// step's `with:` (setup-xcode's, say) is an input that step ignores, and a
// whole-file match read it as the checkout's (t-j0es, measured at 2f9428a).
// A checkout is any step whose `uses:` is actions/checkout, whatever key the
// step opens with — most steps in goreleaser.yml open with `name:`, and a
// reader keyed on the first line turned off for a checkout named like its
// neighbours (dist3 review, measured at df0c1b4) — and only a `fetch-depth:
// 0` under that step's own `with:` counts: under its `env:` it is a variable
// actions/checkout never reads.
func TestWalkingReusablesCheckOutFullHistory(t *testing.T) {
	// Positive control: prove the matcher still finds the real thing, so a
	// pattern that has stopped matching cannot pass as four clean files.
	const canary = "          fetch-depth: 0"
	if !fetchDepthFull.MatchString(canary) {
		t.Fatalf("fetchDepthFull no longer matches a real setting (%q) — every case below would pass vacuously", canary)
	}
	// And that the per-step reading tells the shapes apart: each shallow
	// shape below must be found, each full one must not.
	const steps = "jobs:\n  j:\n    steps:\n"
	for name, c := range map[string]struct {
		yaml    string
		shallow int
	}{
		"a fetch-depth under the NEXT step does not satisfy the checkout": {steps +
			"      - uses: actions/checkout@sha\n        with:\n          persist-credentials: false\n" +
			"      - uses: maxim-lobanov/setup-xcode@sha\n        with:\n          fetch-depth: 0\n", 1},
		"a checkout that opens with name: is a checkout": {steps +
			"      - name: check out the tagged tree\n        uses: actions/checkout@sha\n        with:\n          persist-credentials: false\n", 1},
		"a fetch-depth under the checkout's env: is not under its with:": {steps +
			"      - uses: actions/checkout@sha\n        with:\n          persist-credentials: false\n        env:\n          fetch-depth: 0\n", 1},
		"a checkout opening with uses: and a full with: is full": {steps +
			"      - uses: actions/checkout@sha\n        with:\n          fetch-depth: 0\n          persist-credentials: false\n", 0},
		"a checkout opening with name: and a full with: is full": {steps +
			"      - name: check out the tagged tree\n        uses: actions/checkout@sha\n        with:\n          fetch-depth: 0\n", 0},
	} {
		if blocks := checkoutsWithoutFullHistory(c.yaml); len(blocks) != c.shallow {
			t.Fatalf("%s: %d shallow checkout(s) found, want %d — the per-step reading is broken and every case "+
				"below is vacuous\n%s", name, len(blocks), c.shallow, c.yaml)
		}
	}

	// Asserted against the comment-stripped body: the reusables carry commented
	// caller stubs, and a `fetch-depth: 0` sitting in one of those is
	// documentation, not a checkout option any runner obeys.
	for _, name := range walkingWorkflows {
		t.Run(name, func(t *testing.T) {
			body := code(repoFile(t, filepath.Join(".github", "workflows", name)))
			if !strings.Contains(body, "uses: actions/checkout@") {
				t.Fatalf("%s has no checkout step; a walking workflow with nothing checked out walks nothing", name)
			}
			for _, block := range checkoutsWithoutFullHistory(body) {
				t.Errorf("%s has a checkout without `fetch-depth: 0` under its own `with:`, so the runner gets "+
					"actions/checkout's default depth of 1 — a shallow clone. glyph cannot tell a commit that never "+
					"landed on the released branch from one git does not have, so it reports the walk as incomplete "+
					"and declines to delete or lower the rolling draft. Unlike API lag that state never clears on its "+
					"own: the repository simply stops being able to release.\n      - %s", name, block)
			}
		})
	}
}

// checkoutsWithoutFullHistory returns every step block in body whose `uses:`
// is actions/checkout and whose own `with:` carries no `fetch-depth: 0`.
func checkoutsWithoutFullHistory(body string) []string {
	var shallow []string
	for _, block := range stepBlocks(body) {
		keys, nested := stepKeys(block)
		if !strings.HasPrefix(keys["uses"], "actions/checkout@") {
			continue
		}
		if !slices.ContainsFunc(nested["with"], fetchDepthFull.MatchString) {
			shallow = append(shallow, block)
		}
	}
	return shallow
}

// stepKeyIndent is where a step's own keys sit in the reusables and
// goreleaser.yml: two deeper than the six-space dash stepBlocks splits on.
const stepKeyIndent = 8

// stepKeys reads one stepBlocks item as the runner does: the step's own keys
// with their inline values (the first line is the first key, its dash
// consumed by the split), and under each key the trimmed lines nested below
// it — a `with:` mapping's entries, an `env:` block's, a `run: |` script.
// Lines shallower than the step's keys (the next job's, when the body was
// not cut to one job) belong to no step and are skipped.
func stepKeys(block string) (keys map[string]string, nested map[string][]string) {
	keys, nested = map[string]string{}, map[string][]string{}
	current := ""
	for i, line := range strings.Split(block, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		switch {
		case i == 0 || indent == stepKeyIndent:
			k, v, _ := strings.Cut(strings.TrimSpace(line), ":")
			keys[k] = strings.TrimSpace(v)
			current = k
		case indent > stepKeyIndent && current != "":
			nested[current] = append(nested[current], strings.TrimSpace(line))
		}
	}
	return keys, nested
}

// TestCaskPushUsesDeployKey guards the tap credential: the cask reaches the
// tap over SSH with homebrew-tap's write deploy key, never an account-scoped
// token. Since the push left GoReleaser (t-p15y) both halves are
// goreleaser.yml's cask job: its push step is handed the secret and the tap's
// SSH URL through env, and spends them on a git push whose ssh carries the
// key file. .goreleaser.yaml keeps no push of its own — a `git:` block there
// would push again, inside GoReleaser's run, before the attest step. That the
// step pushes what it is handed is TestCaskGoesOutOnlyAfterThePublish's, which
// runs it.
func TestCaskPushUsesDeployKey(t *testing.T) {
	raw := goreleaserWorkflow(t)
	config := code(repoFile(t, ".goreleaser.yaml"))

	push := stepBlockOf(t, raw, caskPushStep)
	for _, want := range []string{
		"HOMEBREW_TAP_DEPLOY_KEY: ${{ secrets.HOMEBREW_TAP_DEPLOY_KEY }}",
		"TAP_URL: git@github.com:akira-toriyama/homebrew-tap.git",
		`export GIT_SSH_COMMAND="ssh -i $key -o IdentitiesOnly=yes`,
		`git clone --quiet --depth 1 "$TAP_URL"`,
	} {
		if !strings.Contains(push, want) {
			t.Errorf("goreleaser.yml's cask push step lost %q; the cask must be pushed over SSH with the tap's "+
				"write deploy key, not a token (t-6bhz)", want)
		}
	}
	if p := readStepShape(t, raw, caskPushStep).parents; len(p) < 2 || p[1] != "cask" {
		t.Errorf("the push step sits under %v, want the cask job", p)
	}

	// GoReleaser writes the cask and pushes nothing.
	if !regexp.MustCompile(`(?m)^    skip_upload:\s*true\s*$`).MatchString(config) {
		t.Error(".goreleaser.yaml's cask no longer sets `skip_upload: true`, so GoReleaser pushes the tap inside " +
			"its own run — before the attest step, and before the release is public")
	}
	for _, banned := range []string{"private_key:", "\n      git:\n", "commit_msg_template:"} {
		if strings.Contains(config, banned) {
			t.Errorf(".goreleaser.yaml carries %q; the push is goreleaser.yml's cask job alone", strings.TrimSpace(banned))
		}
	}

	// And HOMEBREW_TAP_TOKEN, the tap's PAT, may not appear in either
	// executable body — an account-scoped token's blast radius is what the
	// deploy key avoids.
	for name, body := range map[string]string{"goreleaser.yml": code(raw), ".goreleaser.yaml": config} {
		if strings.Contains(body, "HOMEBREW_TAP_TOKEN") {
			t.Errorf("%s references the retired HOMEBREW_TAP_TOKEN; the tap credential is "+
				"the deploy key now (t-6bhz)", name)
		}
	}
}

// The job id inside each reusable, and what a rename costs. These are not
// internal names: GitHub composes a called job's check name as
// "<caller job> / <called job>", so the id here is the SECOND half of the
// status-check context every consumer configures, and glyph owns it.
//
// Measured 2026-08-10 over the non-archived fleet (`gh api
// repos/akira-toriyama/<r>/branches/main/protection`): 21 repositories require
// a context whose second half is `lint` — 20 spell it "lint / lint" and
// .github spells it "commit-lint / lint". The CALLER half varies across the
// fleet and the reusable half does not, which is exactly why the pin belongs
// in glyph's tree rather than in any one consumer's.
//
// None of the three jobs carries a `name:`, so the id IS the name; adding one
// would move the contract without touching a line this test reads, which is
// why the guard below rejects it too.
var reusableJobIDs = map[string]string{
	"lint.yml":       "lint",
	"release.yml":    "release",
	"pr-verdict.yml": "verdict",
}

// topLevelJobKey matches a job id: a two-space-indented key directly under
// `jobs:`. Anchored to the line so a `lint:` appearing at any other depth — a
// step's `with:` entry, a nested map — cannot be mistaken for a job.
var topLevelJobKey = regexp.MustCompile(`(?m)^  ([A-Za-z0-9_-]+):[ \t]*$`)

// nextRootKey ends the jobs mapping: the first line that starts a new
// unindented YAML key.
var nextRootKey = regexp.MustCompile(`(?m)^[A-Za-z0-9_-]+:`)

// jobDisplayName matches a job's own `name:` — four-space indented, i.e. a key
// of the job map rather than of a step.
var jobDisplayName = regexp.MustCompile(`(?m)^    name:[ \t]`)

// jobIDsIn returns the job ids declared under `jobs:` in a workflow body,
// which must already be comment-stripped.
func jobIDsIn(body string) []string {
	_, rest, ok := strings.Cut(body, "\njobs:\n")
	if !ok {
		return nil
	}
	if end := nextRootKey.FindStringIndex(rest); end != nil {
		rest = rest[:end[0]]
	}
	var ids []string
	for _, m := range topLevelJobKey.FindAllStringSubmatch(rest, -1) {
		ids = append(ids, m[1])
	}
	return ids
}

// TestReusableJobIDsAreTheContextsConsumersRequire pins each reusable's job id,
// and pins that each declares exactly ONE job.
//
// A rename never goes red where it is written. The renamed job reports under a
// context nothing requires, the required context never reports at all, and the
// pull request sits at "Expected — waiting for status to be reported" forever:
// 21 repositories unable to merge until a human edits branch protection in each
// one. Adding a SECOND job to a reusable has the mirror-image cost — every
// consumer gains a check name it never configured — so the count is pinned with
// the names.
//
// This is the same class as `lint --stdin=false` exiting 3: a gate that answers
// something other than what its consumers read, while nothing in the tree
// records what they read. The three ids were load-bearing before this test and
// asserted nowhere; `verdict` was reachable only as a substring of
// TestPRVerdictExposesTheVerdictToCallers's expression strings, which pins the
// outputs wiring and says nothing about the id being a published name.
//
// bite-exempt: a guard over an invariant the tree already holds — the ids are
// correct today and the point is that nothing said so, so it cannot fail
// against the pre-change source. What it must do instead is fail under a
// rename, and that is measured by the mutation ledger row
// reusable-job-id-renamed-out-from-under-the-fleet.patch.
func TestReusableJobIDsAreTheContextsConsumersRequire(t *testing.T) {
	// Positive control: jobNameOverride must see a job that names itself.
	const named = "jobs:\n  lint:\n    name: Commit lint\n    runs-on: ubuntu-latest\n"
	if !jobNameOverride(named, "lint") {
		t.Fatalf("jobNameOverride does not see the display name in %q — the check below is vacuous", named)
	}

	for _, name := range reusables {
		t.Run(name, func(t *testing.T) {
			raw := repoFile(t, filepath.Join(".github", "workflows", name))
			body := code(raw)
			want := reusableJobIDs[name]

			got := jobIDsIn(body)
			if len(got) != 1 || got[0] != want {
				t.Fatalf("%s declares jobs %v, want exactly [%s] — the job id is the second "+
					"half of the check-run context every caller configures "+
					"(measured 2026-08-10: 21 fleet repositories require one ending in `/ lint`, "+
					"under two different caller halves). A rename does not fail here; it makes the "+
					"required context stop reporting, and every one of those repositories blocks on "+
					"a check that will never arrive",
					name, got, want)
			}

			// A `name:` on the job would override the id in the context without
			// changing the id itself, moving the fleet's contract past this guard.
			if jobNameOverride(body, want) {
				t.Errorf("%s gives job %q an explicit `name:`; the check-run context is composed "+
					"from the display name when one exists, so this silently renames the context "+
					"21 repositories require while leaving the job id above untouched", name, want)
			}
		})
	}
}

// jobNameOverride reports whether the named job declares its own `name:` key —
// a four-space-indented `name:` inside that job's block, before the next job.
func jobNameOverride(body, job string) bool {
	_, rest, ok := strings.Cut(body, "\n  "+job+":\n")
	if !ok {
		return false
	}
	// Stop at the next job so a sibling's display name cannot answer for this one.
	if end := topLevelJobKey.FindStringIndex(rest); end != nil {
		rest = rest[:end[0]]
	}
	return jobDisplayName.MatchString(rest)
}

// TestJobIDsInFindsARealJobsBlock is the positive control for jobIDsIn: a
// scanner that silently returned nothing would make the guard above vacuous on
// every file at once. It asserts the parser both FINDS a known job and REFUSES
// the shapes that look like one — a deeper key, and a workflow with no `jobs:`.
//
// bite-exempt: a positive control by definition. It exists so the guard above
// cannot pass over an empty match set, which means it must hold both before and
// after the change.
func TestJobIDsInFindsARealJobsBlock(t *testing.T) {
	body := code(repoFile(t, filepath.Join(".github", "workflows", "lint.yml")))
	if got := jobIDsIn(body); len(got) != 1 || got[0] != "lint" {
		t.Fatalf("jobIDsIn on the real lint.yml returned %v, want [lint] — the scanner "+
			"must actually match, or every assertion built on it passes over nothing", got)
	}

	const nested = "on:\n  workflow_call:\n    inputs:\n      lint:\n        type: string\n"
	if got := jobIDsIn(nested); got != nil {
		t.Fatalf("jobIDsIn found %v in a workflow with no jobs: block, want none", got)
	}

	const decoy = "jobs:\n  real:\n    steps:\n      - run: true\n        name: not-a-job\n"
	if got := jobIDsIn("\n" + decoy); len(got) != 1 || got[0] != "real" {
		t.Fatalf("jobIDsIn returned %v for a jobs block with one job and a nested key, want [real]", got)
	}
}

// TestNoWorkspaceRelativeUses holds every workflow in the tree to GitHub's
// self-repository reference for an in-repo action: `$/…`, never
// `./…`. Inside a reusable workflow `./…` resolves against the CALLER's checkout,
// so a reusable that wants its own tree has to check it out at runtime, and
// zizmor 1.30+ reports every `./…` as `self-repository` — the hub's zizmor gate
// reddens at its next pin bump for each one left (t-fzhx). The companion half pins
// the actionlint waiver the `$/` form needs: actionlint 1.7.12, the hub's pin,
// knows only `{owner}/{repo}[/{path}]@{ref}` and `./{path}`, so
// .github/actionlint.yaml ignores exactly its message — a pattern that no
// longer matches the message is a red actionlint gate on every pull request.
func TestNoWorkspaceRelativeUses(t *testing.T) {
	// Positive control: the workspace-relative step.
	const canary = "        uses: ./.glyph-action/.github/actions/install\n"
	if !workspaceRelativeUses.MatchString(canary) {
		t.Fatalf("workspaceRelativeUses no longer matches the step it was written to ban (%q) — "+
			"the absence asserted below is vacuous", canary)
	}
	// Workflows only: the two composite actions carry no `uses:` today, and
	// what `$/` names inside a composite that a CONSUMER's workflow runs
	// cross-repo is unmeasured — the measurement covers reusable workflows.
	var files []string
	for _, pattern := range []string{
		filepath.Join(".github", "workflows", "*.yml"),
		filepath.Join(".github", "workflows", "*.yaml"),
	} {
		matches, err := filepath.Glob(filepath.Join("..", "..", pattern))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, matches...)
	}
	if len(files) < 4 {
		t.Fatalf("found only %d workflow files under .github/workflows; the glob is not looking at the tree", len(files))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if loc := workspaceRelativeUses.FindString(code(string(b))); loc != "" {
			t.Errorf("%s carries a workspace-relative `uses:` (%q); write it as `$/<path>` — inside a reusable "+
				"workflow `./` resolves against the caller's checkout, and zizmor 1.30+ reports either as self-repository",
				filepath.Base(f), strings.TrimSpace(loc))
		}
	}

	// The waiver half. actionlint.yaml's executable text must be exactly this
	// list under exactly this path — read as bytes, so no quoting style, flow
	// sequence or extra key carries a third waiver past it: an actionlint message
	// nobody will see again belongs here first, with its canary.
	const want = "paths:\n" +
		"  .github/workflows/**/*.yml:\n" +
		"    ignore:\n" +
		"      - 'property \"workflow_ref\" is not defined in object type'\n" +
		"      - 'specifying action \"\\$/[^\"]*\" in invalid format because ref is missing'\n"
	cfg := code(repoFile(t, filepath.Join(".github", "actionlint.yaml")))
	if rest := strings.TrimSuffix(cfg, want); rest == cfg || strings.TrimSpace(rest) != "" {
		t.Fatalf(".github/actionlint.yaml's executable text is not exactly the two waivers this test pins:\n%s", cfg)
	}
	// The `$/` entry, compiled as actionlint compiles it (Go regexp; YAML single
	// quotes keep the backslash), matches the message actionlint 1.7.12 prints —
	// verbatim from a run over lint.yml, 2026-10-27 — and not the same message
	// about an action that really has no ref.
	patterns := regexp.MustCompile(`- '([^']+)'`).FindAllStringSubmatch(want, -1)
	if len(patterns) != 2 {
		t.Fatalf("the pinned list holds %d entries, want 2", len(patterns))
	}
	selfRepo := regexp.MustCompile(patterns[1][1])
	const message = `specifying action "$/.github/actions/install" in invalid format because ref is missing. ` +
		`available formats are "{owner}/{repo}@{ref}" or "{owner}/{repo}/{path}@{ref}" [action]`
	const unrelated = `specifying action "actions/checkout" in invalid format because ref is missing. ` +
		`available formats are "{owner}/{repo}@{ref}" or "{owner}/{repo}/{path}@{ref}" [action]`
	if !selfRepo.MatchString(message) {
		t.Errorf("the `$/` waiver %q no longer matches actionlint 1.7.12's message:\n  %s", patterns[1][1], message)
	}
	if selfRepo.MatchString(unrelated) {
		t.Errorf("the `$/` waiver %q also hides a ref-less third-party action; it must cover `$/` alone", patterns[1][1])
	}
}
