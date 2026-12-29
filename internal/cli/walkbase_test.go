package cli

import (
	"strings"
	"testing"

	"github.com/akira-toriyama/glyph/v8/internal/core"
	"github.com/akira-toriyama/glyph/v8/internal/testutil"
)

// This file pins the walk base (DESIGN §4, "The walk base is a release HEAD
// contains"; internal/walk/base.go, and per line internal/walk/lines.go)
// through the CLI: the candidate set every resolved form reads from — the
// highest tag on the line among the tags HEAD's history holds — how each
// --since-tag form resolves its base: auto, a named tag, a tag that names
// no version, below:, the whole-history arm and its cap, and the empty
// range — and, under [[packages]], which lines a tag or a bound selects and
// where each walks from, a line with no tag walking its whole history. The
// first fixtures are two shapes
// where the candidate set differs from the repository's tags — a maintenance
// branch's tag, and a tag cut later on a descendant, on the bare line and
// per line — and the release run at an older commit that the published
// floor refuses; the side branch's tag and the shallow checkout are
// internal/walk/base_test.go's.

// TestSinceTagMaintenanceBranchStepsItsOwnLine: release/v1 forked at v1.9.0,
// and v1.9.1 was cut there after main cut v2.0.0. On the maintenance branch
// the base is v1.9.1, and only the one unreleased backport is asked about —
// the server holds no route for the released one, so asking about it fails
// the test (measured at adfc5e1: v2.0.0 -> v2.0.1 over both backports).
func TestSinceTagMaintenanceBranchStepsItsOwnLine(t *testing.T) {
	dir, _ := testutil.NewTaggedRepo(t) // tags v0.1.0
	testutil.Commit(t, dir, "akira-toriyama", ":sparkles:^ two")
	testutil.Git(t, dir, "akira-toriyama", "tag", "v1.9.0")
	testutil.Git(t, dir, "akira-toriyama", "branch", "release/v1")
	testutil.Commit(t, dir, "akira-toriyama", ":boom:! break the api")
	testutil.Git(t, dir, "akira-toriyama", "tag", "v2.0.0")
	testutil.Git(t, dir, "akira-toriyama", "checkout", "-q", "release/v1")
	testutil.Commit(t, dir, "akira-toriyama", ":bug:~ backport one")
	testutil.Git(t, dir, "akira-toriyama", "tag", "v1.9.1")
	testutil.Commit(t, dir, "akira-toriyama", ":bug:~ backport two")
	two := testutil.Git(t, dir, "akira-toriyama", "rev-parse", "HEAD")
	srv := walkServer(t, map[string]string{commitPullsPath(two): `[]`})
	usePR(t, srv)
	t.Chdir(dir)

	code, stdout, stderr := runGlyph(t, "bump", "--since-tag", "--json")
	if code != 0 {
		t.Fatalf("bump --since-tag on release/v1 exited %d, want 0\nstderr: %s", code, stderr)
	}
	type bumpVerdict struct{ Current, Next string }
	res := decodeJSON[bumpVerdict](t, stdout)
	if res.Current != "v1.9.1" || res.Next != "v1.9.2" {
		t.Errorf("current/next = %s/%s, want v1.9.1/v1.9.2 — the maintenance line steps from its own release, never from the next major's tag", res.Current, res.Next)
	}
}

// TestSinceTagFrozenCoordinateSeesItsOwnTags: a checkout at an older commit
// sees a tag cut later on a descendant. Read as the base, every commit HEAD
// holds is inside that tag, so the walk folds none — glyph-monorepo-livefire's
// frozen-coordinate tier collapsed to exactly that at v3.3.0 (#15 there),
// and at adfc5e1 this exits 1.
func TestSinceTagFrozenCoordinateSeesItsOwnTags(t *testing.T) {
	dir, _ := testutil.NewTaggedRepo(t) // tags v0.1.0
	testutil.Commit(t, dir, "akira-toriyama", ":sparkles:^ second")
	frozen := testutil.Git(t, dir, "akira-toriyama", "rev-parse", "HEAD")
	testutil.Commit(t, dir, "akira-toriyama", ":bug:~ third")
	testutil.Git(t, dir, "akira-toriyama", "tag", "v0.2.0")
	testutil.Git(t, dir, "akira-toriyama", "checkout", "-q", "--detach", frozen)
	srv := walkServer(t, map[string]string{commitPullsPath(frozen): `[]`})
	usePR(t, srv)
	t.Chdir(dir)

	code, stdout, stderr := runGlyph(t, "bump", "--since-tag")
	if code != 0 || stdout != "v0.2.0\n" {
		t.Fatalf("bump --since-tag at the frozen coordinate = exit %d %q, want 0 \"v0.2.0\\n\" (v0.1.0 + ^)\nstderr: %s", code, stdout, stderr)
	}
}

// TestReleaseAtAnOlderCommitRefusesAtTheFloor: a release run at an older
// commit — a GitHub re-run keeps the original event's sha — with v0.2.0
// published on a descendant and the v0.3.0 rolling draft standing. Scoped to
// a range that folds ABOVE none: baselined on v0.2.0, the tag HEAD does not
// contain, the walk folded none and DELETED the draft, hand region and all
// (measured at adfc5e1); over the release HEAD holds it steps to the version
// v0.2.0 already published, and the floor refuses before any write. The floor
// needs no $GITHUB_REF, which this run has none of; under one, a draft at a
// later commit stops the run whatever its range folds to
// (TestReleaseBehindADraftWritesNothing).
func TestReleaseAtAnOlderCommitRefusesAtTheFloor(t *testing.T) {
	dir, _ := testutil.NewTaggedRepo(t) // tags v0.1.0
	testutil.Commit(t, dir, "akira-toriyama", ":sparkles:^ second")
	older := testutil.Git(t, dir, "akira-toriyama", "rev-parse", "HEAD")
	testutil.Commit(t, dir, "akira-toriyama", ":bug:~ third")
	testutil.Git(t, dir, "akira-toriyama", "tag", "v0.2.0")
	testutil.Git(t, dir, "akira-toriyama", "checkout", "-q", "--detach", older)
	var writes []apiWrite
	srv := releaseServer(t, map[string]string{commitPullsPath(older): `[]`},
		`[`+publishedJSON(1, "v0.1.0")+`,`+publishedJSON(2, "v0.2.0")+`,`+draftJSON(3, "v0.3.0")+`]`, &writes)
	usePR(t, srv)
	t.Chdir(dir)

	code, _, stderr := runGlyph(t, "release")
	if len(writes) != 0 {
		t.Fatalf("a release at an older commit wrote %v — it must write nothing", writes)
	}
	if code != 4 || !strings.Contains(stderr, "v0.2.0 is not greater than the highest published release v0.2.0") {
		t.Fatalf("exit %d, want 4 at the published floor\nstderr: %s", code, stderr)
	}
}

// TestPackagesFrozenCoordinateSeesItsOwnTags is the frozen coordinate per
// line: the line tags cut on a descendant are not this coordinate's bases, so
// haiku steps from its own v0.1.0 over the poem and curry stays at v0.1.0
// (measured at adfc5e1: both lines folded none, exit 1).
func TestPackagesFrozenCoordinateSeesItsOwnTags(t *testing.T) {
	dir, _ := packagesRepo(t) // haiku/v0.1.0, curry/v0.1.0
	poem := testutil.Touch(t, dir, "akira-toriyama", ":sparkles:(haiku)^ a poem", "haiku/poem.go")
	testutil.Touch(t, dir, "akira-toriyama", ":bug:(curry)~ a spice", "curry/curry.go")
	testutil.Git(t, dir, "akira-toriyama", "tag", "haiku/v0.2.0")
	testutil.Git(t, dir, "akira-toriyama", "tag", "curry/v0.1.1")
	testutil.Git(t, dir, "akira-toriyama", "checkout", "-q", "--detach", poem)
	srv := walkServer(t, map[string]string{commitPullsPath(poem): `[]`})
	usePR(t, srv)
	t.Chdir(dir)

	code, stdout, stderr := runGlyph(t, "bump", "--since-tag", "--json")
	if code != 0 {
		t.Fatalf("bump --since-tag at the frozen coordinate exited %d, want 0\nstderr: %s", code, stderr)
	}
	got := map[string]string{}
	for _, p := range decodeJSON[packagesVerdict](t, stdout).Packages {
		got[p.Path] = p.Current + ":" + p.Level
	}
	if got["haiku"] != "v0.1.0:minor" || got["curry"] != "v0.1.0:none" {
		t.Errorf("lines = %v, want haiku v0.1.0:minor and curry v0.1.0:none", got)
	}
}

// TestBumpSinceTagAutoDetectsTheTag: a bare --since-tag resolves the walk base
// itself — the highest parseable v* tag — so the release job never has to
// duplicate glyph's version-tag policy in shell. Only the one commit after
// v0.1.0 may be walked: the tagged base commit reaching the API would show up
// as an unexpected request.
func TestBumpSinceTagAutoDetectsTheTag(t *testing.T) {
	dir, _ := testutil.NewTaggedRepo(t)
	sha1 := squashCommit(t, dir, "Fix a crash", 3)
	srv := walkServer(t, map[string]string{
		commitPullsPath(sha1): `[` + apiPullRef(3, "2026-07-13T00:00:00Z", sha1) + `]`,
		pullCommitsPath(3):    `[` + apiCommit("c1", "akira-toriyama", ":bug:~ fix a crash") + `]`,
	})
	usePR(t, srv)
	t.Chdir(dir)

	code, stdout, stderr := runGlyph(t, "bump", "--since-tag")
	if code != 0 {
		t.Fatalf("bare bump --since-tag exited %d, want 0\nstderr: %s", code, stderr)
	}
	if stdout != "v0.1.1\n" {
		t.Fatalf("bare bump --since-tag stdout = %q, want %q", stdout, "v0.1.1\n")
	}
}

// TestBumpSinceTagExplicitTagIsTheStepBase: naming a tag names the release
// being redone — the walk base and the step base must be the SAME tag, or the
// verdict is computed from one range and versioned from another. --current
// still wins when given.
func TestBumpSinceTagExplicitTagIsTheStepBase(t *testing.T) {
	dir, _ := testutil.NewTaggedRepo(t)
	testutil.Git(t, dir, "akira-toriyama", "tag", "v0.2.0") // base also carries a HIGHER tag
	sha := squashCommit(t, dir, "Fix a crash", 3)
	srv := walkServer(t, map[string]string{
		commitPullsPath(sha): `[` + apiPullRef(3, "2026-07-15T00:00:00Z", sha) + `]`,
		pullCommitsPath(3):   `[` + apiCommit("c1", "akira-toriyama", ":bug:~ fix a crash") + `]`,
	})
	usePR(t, srv)
	t.Chdir(dir)

	code, stdout, stderr := runGlyph(t, "bump", "--since-tag=v0.1.0")
	if code != 0 {
		t.Fatalf("bump --since-tag=v0.1.0 exited %d, want 0\nstderr: %s", code, stderr)
	}
	if stdout != "v0.1.1\n" {
		t.Fatalf("stdout = %q, want v0.1.1 — the named tag is the step base, not the higher v0.2.0", stdout)
	}

	code, stdout, _ = runGlyph(t, "bump", "--since-tag=v0.1.0", "--current", "v3.0.0")
	if code != 0 || stdout != "v3.0.1\n" {
		t.Fatalf("--current must still win: exit %d stdout %q, want 0 / v3.0.1", code, stdout)
	}
}

// TestSinceTagAutoWithoutTagsWalksTheWholeHistory: a repository before its
// first release has no walk base — auto walks everything from the root, and
// the bump steps from v0.0.0.
func TestSinceTagAutoWithoutTagsWalksTheWholeHistory(t *testing.T) {
	dir, base := testutil.NewTaggedRepo(t)
	testutil.Git(t, dir, "akira-toriyama", "tag", "-d", "v0.1.0")
	sha1 := squashCommit(t, dir, "Add a menu", 2)
	srv := walkServer(t, map[string]string{
		commitPullsPath(base): `[]`, // the root :tada:= commit: fallback, none
		commitPullsPath(sha1): `[` + apiPullRef(2, "2026-07-13T00:00:00Z", sha1) + `]`,
		pullCommitsPath(2):    `[` + apiCommit("a1", "akira-toriyama", ":sparkles:^ add a menu") + `]`,
	})
	usePR(t, srv)
	t.Chdir(dir)

	code, stdout, stderr := runGlyph(t, "bump", "--since-tag")
	if code != 0 {
		t.Fatalf("bump --since-tag before the first release exited %d, want 0\nstderr: %s", code, stderr)
	}
	if stdout != "v0.1.0\n" {
		t.Fatalf("stdout = %q, want v0.1.0 (minor step from v0.0.0)", stdout)
	}
	if !strings.Contains(stderr, "whole history") {
		t.Fatalf("walking everything is a cost the caller should see named (one API round-trip per commit):\n%s", stderr)
	}
}

// TestSinceTagEmptyWalkIsNoRelease: nothing on main since the tag is the quiet
// week — a soft no-release (1) naming the range it read, not an error.
func TestSinceTagEmptyWalkIsNoRelease(t *testing.T) {
	dir, _ := testutil.NewTaggedRepo(t)
	srv := walkServer(t, map[string]string{})
	usePR(t, srv)
	t.Chdir(dir)

	code, stdout, stderr := runGlyph(t, "bump", "--since-tag")
	if code != 1 {
		t.Fatalf("an empty walk exited %d, want 1 (no release)", code)
	}
	if stdout != "" {
		t.Fatalf("a no-release must print nothing to stdout, got %q", stdout)
	}
	if !strings.Contains(stderr, "v0.1.0..HEAD") {
		t.Fatalf("the no-release reason should name the walked range:\n%s", stderr)
	}
}

// TestBumpSinceTagNonVersionTag: an explicit --since-tag that is not a semver
// version still anchors the WALK at that tag, but names no version base — the
// bump falls back to the highest parseable v* tag. This is the third arm of
// the base resolution (auto / version tag / other tag), and the one a caller
// hits when releasing past a non-release tag (a marker like rc-1).
func TestBumpSinceTagNonVersionTag(t *testing.T) {
	dir, _ := testutil.NewTaggedRepo(t)
	testutil.Git(t, dir, "akira-toriyama", "tag", "rc-1") // same commit as v0.1.0
	sha := squashCommit(t, dir, "Fix a crash", 8)
	srv := walkServer(t, map[string]string{
		commitPullsPath(sha): `[` + apiPullRef(8, "2026-07-13T00:00:00Z", sha) + `]`,
		pullCommitsPath(8):   `[` + apiCommit("b1", "akira-toriyama", ":bug:~ fix a crash") + `]`,
	})
	usePR(t, srv)
	t.Chdir(dir)

	code, stdout, stderr := runGlyph(t, "bump", "--since-tag=rc-1")
	if code != 0 {
		t.Fatalf("bump --since-tag=rc-1 exited %d, want 0\nstderr: %s", code, stderr)
	}
	if stdout != "v0.1.1\n" {
		t.Fatalf("stdout = %q, want v0.1.1 (walk from rc-1, step from the highest v* tag)", stdout)
	}
}

// TestSinceTagBelowResolvesThePredecessorAsAVersion: --since-tag=below:TAG is
// the tag-push question — the new tag is already the highest v* tag, so the
// walk base is the highest version STRICTLY below it. A derivation in shell
// over `git tag --sort=v:refname` — a refname sort, not a version order —
// hands back a prerelease as the predecessor (v1.0.0-rc1 for v1.0.1), and the
// release notes re-fold commits v1.0.0 already shipped. glyph's own resolver
// rejects the unparseable prerelease and answers v1.0.0 — only the one commit
// after it may reach the API, and the answer must equal the tag being cut.
func TestSinceTagBelowResolvesThePredecessorAsAVersion(t *testing.T) {
	dir, _ := testutil.NewTaggedRepo(t) // tags v0.1.0
	testutil.Commit(t, dir, "akira-toriyama", ":bug:~ an rc-era fix")
	testutil.Git(t, dir, "akira-toriyama", "tag", "v1.0.0-rc1")
	testutil.Commit(t, dir, "akira-toriyama", ":bug:~ the 1.0 fix")
	testutil.Git(t, dir, "akira-toriyama", "tag", "v1.0.0")
	sha := squashCommit(t, dir, "Fix a crash", 7)
	testutil.Git(t, dir, "akira-toriyama", "tag", "v1.0.1")

	// The premise: git's version sort really does slot the prerelease between
	// the two releases, so a shell derivation (awk over this exact listing)
	// picks v1.0.0-rc1 as v1.0.1's predecessor. Without this, the assertions
	// below could pass on a git whose sort changed, proving nothing.
	if listing := testutil.Git(t, dir, "akira-toriyama", "tag", "--list", "v*", "--sort=v:refname"); !strings.Contains(listing, "v1.0.0\nv1.0.0-rc1\nv1.0.1") {
		t.Fatalf("premise gone: git --sort=v:refname no longer orders the prerelease above its release:\n%s", listing)
	}

	srv := walkServer(t, map[string]string{
		commitPullsPath(sha): `[` + apiPullRef(7, "2026-07-13T00:00:00Z", sha) + `]`,
		pullCommitsPath(7):   `[` + apiCommit("a1", "akira-toriyama", ":bug:~ fix a crash") + `]`,
	})
	usePR(t, srv)
	t.Chdir(dir)

	code, stdout, stderr := runGlyph(t, "bump", "--since-tag=below:v1.0.1")
	if code != 0 {
		t.Fatalf("bump --since-tag=below:v1.0.1 exited %d, want 0\nstderr: %s", code, stderr)
	}
	if stdout != "v1.0.1\n" {
		t.Fatalf("stdout = %q, want v1.0.1 (a patch step from v1.0.0 — the predecessor by VERSION, not by git's sort)", stdout)
	}

	code, stdout, stderr = runGlyph(t, "notes", "--since-tag=below:v1.0.1")
	if code != 0 {
		t.Fatalf("notes --since-tag=below:v1.0.1 exited %d, want 0\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, "fix a crash") || strings.Contains(stdout, "the 1.0 fix") {
		t.Fatalf("notes must carry exactly the walk above v1.0.0 — nothing v1.0.0 already shipped:\n%s", stdout)
	}
}

// TestSinceTagBelowAcceptsAReleaseCandidate is the release job glyph cut on
// itself and lost. goreleaser.yml triggers on `tags: ['v*']` and hands
// $GITHUB_REF_NAME to --since-tag=below:, and .goreleaser.yaml asks GitHub to
// mark a hyphenated tag as a pre-release — so the two files together promise
// candidates work. They did not: pushing v3.0.0-rc.1 died here at exit 2
// ("needs a version-shaped tag"), before GoReleaser ran, leaving no notes, no
// binaries, no cask and no attestation behind a tag that already existed —
// the exact failure below: was introduced to end (t-s5n4), through the one
// input nobody had handed it.
//
// The candidate resolves to the predecessor of the RELEASE it is a candidate
// for, and this fixture pins both halves at once: v1.0.0-rc1 is tagged in the
// history too, so an implementation that merely loosened ParseVersion would
// answer v1.0.0-rc1 here and re-fold nothing, while the correct answer walks
// from v1.0.0 and carries exactly the commit above it.
func TestSinceTagBelowAcceptsAReleaseCandidate(t *testing.T) {
	dir, _ := testutil.NewTaggedRepo(t) // tags v0.1.0
	testutil.Commit(t, dir, "akira-toriyama", ":bug:~ an rc-era fix")
	testutil.Git(t, dir, "akira-toriyama", "tag", "v1.0.0-rc1")
	testutil.Commit(t, dir, "akira-toriyama", ":bug:~ the 1.0 fix")
	testutil.Git(t, dir, "akira-toriyama", "tag", "v1.0.0")
	sha := squashCommit(t, dir, "Add the candidate feature", 11)
	// The tag being cut IS the candidate — the tag-push shape, where auto
	// would resolve the tag being cut and walk an empty range.
	testutil.Git(t, dir, "akira-toriyama", "tag", "v1.1.0-rc.1")

	srv := walkServer(t, map[string]string{
		commitPullsPath(sha): `[` + apiPullRef(11, "2026-07-13T00:00:00Z", sha) + `]`,
		pullCommitsPath(11):  `[` + apiCommit("c1", "akira-toriyama", ":sparkles:^ add the candidate feature") + `]`,
	})
	usePR(t, srv)
	t.Chdir(dir)

	code, stdout, stderr := runGlyph(t, "bump", "--since-tag=below:v1.1.0-rc.1")
	if code != 0 {
		t.Fatalf("bump --since-tag=below:v1.1.0-rc.1 exited %d, want 0 — a candidate is a tag being cut, "+
			"which is the whole situation below: exists for\nstderr: %s", code, stderr)
	}
	if stdout != "v1.1.0\n" {
		t.Fatalf("stdout = %q, want v1.1.0 (a minor step from v1.0.0). v1.0.0-rc1 answering here would mean "+
			"candidates had been let into the ANSWER set, not just the question", stdout)
	}

	code, stdout, stderr = runGlyph(t, "notes", "--since-tag=below:v1.1.0-rc.1")
	if code != 0 {
		t.Fatalf("notes --since-tag=below:v1.1.0-rc.1 exited %d, want 0\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, "add the candidate feature") || strings.Contains(stdout, "the 1.0 fix") {
		t.Fatalf("a candidate's notes cover everything since the last real RELEASE, and nothing v1.0.0 "+
			"already shipped:\n%s", stdout)
	}
}

// TestSinceTagBelowIsStrictlyBelowNotHighestOther: cutting a v0.8.3 hotfix
// while v0.9.0 exists must resolve v0.8.2 and walk forward from it — never
// backwards from v0.9.0. The wrong reading is detectable because it walks an
// EMPTY range (v0.9.0 is HEAD here) and answers "no release" where the hotfix
// verdict is due.
func TestSinceTagBelowIsStrictlyBelowNotHighestOther(t *testing.T) {
	dir, _ := testutil.NewTaggedRepo(t) // tags v0.1.0
	testutil.Commit(t, dir, "akira-toriyama", ":bug:~ the 0.8.2 fix")
	testutil.Git(t, dir, "akira-toriyama", "tag", "v0.8.2")
	sha := squashCommit(t, dir, "Fix the hotfix crash", 9)
	testutil.Git(t, dir, "akira-toriyama", "tag", "v0.9.0")
	srv := walkServer(t, map[string]string{
		commitPullsPath(sha): `[` + apiPullRef(9, "2026-07-13T00:00:00Z", sha) + `]`,
		pullCommitsPath(9):   `[` + apiCommit("h1", "akira-toriyama", ":bug:~ fix the hotfix crash") + `]`,
	})
	usePR(t, srv)
	t.Chdir(dir)

	code, stdout, stderr := runGlyph(t, "bump", "--since-tag=below:v0.8.3")
	if code != 0 {
		t.Fatalf("bump --since-tag=below:v0.8.3 exited %d, want 0\nstderr: %s", code, stderr)
	}
	if stdout != "v0.8.3\n" {
		t.Fatalf("stdout = %q, want v0.8.3 (stepping from v0.8.2, the highest version strictly below the bound)", stdout)
	}
}

// TestSinceTagBelowFirstVersionWalksTheWholeHistory: nothing sits below the
// repository's first version tag, and the answer is the same walk auto makes
// before the first release — the whole history, with the cost named. The shell
// derivation this replaces answered an EMPTY predecessor here and exited 1:
// no binaries, no cask, no attestation, behind a tag that already existed.
func TestSinceTagBelowFirstVersionWalksTheWholeHistory(t *testing.T) {
	dir, base := testutil.NewTaggedRepo(t)
	testutil.Git(t, dir, "akira-toriyama", "tag", "-d", "v0.1.0")
	sha := squashCommit(t, dir, "Add a menu", 2)
	testutil.Git(t, dir, "akira-toriyama", "tag", "v1.0.0")
	srv := walkServer(t, map[string]string{
		commitPullsPath(base): `[]`, // the root :tada:= commit: fallback, none
		commitPullsPath(sha):  `[` + apiPullRef(2, "2026-07-13T00:00:00Z", sha) + `]`,
		pullCommitsPath(2):    `[` + apiCommit("a1", "akira-toriyama", ":sparkles:^ add a menu") + `]`,
	})
	usePR(t, srv)
	t.Chdir(dir)

	code, _, stderr := runGlyph(t, "notes", "--since-tag=below:v1.0.0")
	if code != 0 {
		t.Fatalf("notes --since-tag=below: on the first version tag exited %d, want 0 — a first release has notes, not a dead job\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "whole history") {
		t.Fatalf("walking everything is a cost the caller should see named:\n%s", stderr)
	}
}

// TestSinceTagBelowOnAnUndeclaredLineIsUsage: below:<prefix>vX.Y.Z names a
// line, and a repository that declares no [[packages]] has one — the bare
// vX.Y.Z tags — so the bound is the caller's input and dies as usage (2),
// naming the line and the missing declaration, before anything is walked:
// read on the bare line it would resolve to a predecessor the caller never
// meant (mutation row below-on-an-undeclared-line-walks-the-bare-line).
func TestSinceTagBelowOnAnUndeclaredLineIsUsage(t *testing.T) {
	dir, _ := testutil.NewTaggedRepo(t) // v0.1.0 — what a bare-line read under 1.0.0 would find
	testutil.Commit(t, dir, "akira-toriyama", ":sparkles:^ add it")
	usePR(t, walkServer(t, map[string]string{})) // any request fails the test
	t.Chdir(dir)

	code, stdout, stderr := runGlyph(t, "bump", "--since-tag=below:haiku/v1.0.0")
	if code != int(core.CodeUsage) {
		t.Fatalf("bump --since-tag=below:haiku/v1.0.0 without [[packages]] exited %d, want exactly %d (usage)\nstdout: %s\nstderr: %s", code, core.CodeUsage, stdout, stderr)
	}
	if stdout != "" {
		t.Errorf("a refused bound still answered on stdout: %q", stdout)
	}
	env := decodeAnnotatedEnvelope(t, stderr)
	if env.Code != int(core.CodeUsage) || !strings.Contains(env.Message, "names the haiku/ line") || !strings.Contains(env.Message, "declares no [[packages]]") {
		t.Errorf("envelope = %+v, want code %d naming the line and the missing declaration", env, core.CodeUsage)
	}
}

// TestSinceTagUnboundedWalkRefused: the release-floor guard on the untagged
// arm (t-354v). A resolved --since-tag with no tag to bound it walks the WHOLE
// history at one API round-trip per visited commit, and release.yml runs that
// on every push of a repository that has not released yet. Past walk.walkCap
// glyph refuses BEFORE the first API call (fail-loud 4, the
// draftplan.CheckPublishedFloor family: nothing broken, no retry clears it,
// the escape is in the message). Under the cap the walk runs unchanged — a
// skip would fold zero commits and verdict the first
// release out of existence — and the count holds every commit, a bot's
// included: the walk asks about each.
func TestSinceTagUnboundedWalkRefused(t *testing.T) {
	// 189 human commits, the fixture's root and 10 bot commits: 200, exactly
	// AT the cap. The bot commits prove the guard counts what the walk ASKS
	// about, an excluded author's commit too.
	dir := testutil.NewUntaggedHistory(t, 189, 10)
	t.Chdir(dir)

	// One more commit crosses the cap: both resolved forms must refuse
	// before anything reaches the API — the server holds no routes, so any
	// request fails the test.
	testutil.Commit(t, dir, "akira-toriyama", ":memo:= the 201st commit")
	srv := walkServer(t, map[string]string{})
	usePR(t, srv)

	for _, flag := range []string{"--since-tag", "--since-tag=below:v9.9.9"} {
		code, _, stderr := runGlyph(t, "bump", flag)
		if code != 4 {
			t.Fatalf("bump %s over 201 untagged commits exited %d, want 4 (refuse "+
				"the unbounded walk)\nstderr: %s", flag, code, stderr)
		}
		for _, want := range []string{"201", "200", "--since-tag=TAG"} {
			if !strings.Contains(stderr, want) {
				t.Errorf("the refusal for %s must name the real cost and the escape (missing %q):\n%s", flag, want, stderr)
			}
		}
	}
}

// TestSinceTagPackagesATagNamesALine: --since-tag=<prefix>vX.Y.Z and
// below:<prefix>vX.Y.Z select that line alone — the verdict is that line's,
// the other is not converged — and --current is accepted exactly then. A
// bare --since-tag walks every line, so --current has two verdicts to
// describe and is refused; a tag on a line no [[packages]] entry declares is
// usage, never a walk of some other line.
func TestSinceTagPackagesATagNamesALine(t *testing.T) {
	dir, _ := packagesRepo(t)
	_, routes := squashAcrossLines(t, dir)
	usePR(t, walkServer(t, routes))
	t.Chdir(dir)

	for name, tc := range map[string]struct {
		args []string
		code int
		want string // stdout on 0, a stderr fragment otherwise
	}{
		"explicit tag selects haiku":    {[]string{"bump", "--since-tag=haiku/v0.1.0"}, 0, "haiku/v0.2.0\n"},
		"below selects curry":           {[]string{"bump", "--since-tag=below:curry/v0.2.0"}, 0, "curry/v0.1.1\n"},
		"current on one selected line":  {[]string{"bump", "--since-tag=curry/v0.1.0", "--current", "v1.0.0"}, 0, "curry/v1.0.1\n"},
		"current over every line":       {[]string{"bump", "--since-tag", "--current", "v1.0.0"}, 2, "answers for 2 lines"},
		"the refusal spells a line tag": {[]string{"bump", "--since-tag", "--current", "v1.0.0"}, 2, "--since-tag=<prefix>vX.Y.Z or --since-tag=below:<prefix>vX.Y.Z, or drop --current"},
		"an undeclared line is usage":   {[]string{"bump", "--since-tag=fish/v0.1.0"}, 2, "no [[packages]] entry declares"},
		"below an undeclared line":      {[]string{"bump", "--since-tag=below:fish/v0.2.0"}, 2, "no [[packages]] entry declares"},
		"a bare tag with no root line":  {[]string{"bump", "--since-tag=v0.1.0"}, 2, "bare v* line"},
	} {
		t.Run(name, func(t *testing.T) {
			code, stdout, stderr := runGlyph(t, tc.args...)
			if code != tc.code {
				t.Fatalf("%v exited %d, want %d\nstderr: %s", tc.args, code, tc.code, stderr)
			}
			if code == 0 && stdout != tc.want {
				t.Fatalf("%v stdout = %q, want %q", tc.args, stdout, tc.want)
			}
			if code != 0 && !strings.Contains(stderr, tc.want) {
				t.Fatalf("%v stderr is missing %q:\n%s", tc.args, tc.want, stderr)
			}
		})
	}

	code, stdout, stderr := runGlyph(t, "bump", "--since-tag=haiku/v0.1.0", "--json")
	if code != 0 {
		t.Fatalf("bump --since-tag=haiku/v0.1.0 --json exited %d\nstderr: %s", code, stderr)
	}
	if res := decodeJSON[packagesVerdict](t, stdout); len(res.Packages) != 1 || res.Packages[0].Path != "haiku" {
		t.Fatalf("a selected line must be the ONLY verdict, got %s", stdout)
	}
}

// TestSinceTagPackagesACandidateTagNamesALine: a tag names a line whenever
// it is version-SHAPED on that line, not only when it is a plain version —
// haiku/v0.2.0-rc.1 and curry/v0.1.1+build.1 select their line exactly as
// below: reads its bound (DESIGN §4.1; mutation row
// packages-candidate-tag-walks-every-line). The candidate is never an
// answer: the selected line steps from its highest PLAIN tag, as the single
// line does with a tag that names no base. The undeclared-line guard is
// reached for the shape too — exit 2, never git's "bad revision" at 4 — and
// a tag that is not version-shaped on any line (haiku/nightly) still names
// no line: every line walks from it.
//
// A plain arm parsing only vX.Y.Z lets a candidate on a declared line fall
// through to "not a version on any line", and every declared line walks
// haiku/v3.0.0-rc.1..HEAD — each sibling re-folding commits it has released
// and stepping past its own highest tag, exit 0, nothing on stderr (t-gt9n).
func TestSinceTagPackagesACandidateTagNamesALine(t *testing.T) {
	dir, _ := packagesRepo(t)
	for _, tag := range []string{"haiku/v0.2.0-rc.1", "curry/v0.1.1+build.1", "haiku/nightly"} {
		testutil.Git(t, dir, "akira-toriyama", "tag", tag)
	}
	_, routes := squashAcrossLines(t, dir)
	usePR(t, walkServer(t, routes))
	t.Chdir(dir)

	for name, tc := range map[string]struct {
		args []string
		code int
		want string // stdout on 0, a stderr fragment otherwise
	}{
		"a candidate selects haiku":          {[]string{"bump", "--since-tag=haiku/v0.2.0-rc.1"}, 0, "haiku/v0.2.0\n"},
		"build metadata selects curry":       {[]string{"bump", "--since-tag=curry/v0.1.1+build.1"}, 0, "curry/v0.1.1\n"},
		"current on the candidate's line":    {[]string{"bump", "--since-tag=haiku/v0.2.0-rc.1", "--current", "v1.0.0"}, 0, "haiku/v1.1.0\n"},
		"a candidate on an undeclared line":  {[]string{"bump", "--since-tag=fish/v0.1.0-rc.1"}, 2, "no [[packages]] entry declares"},
		"a bare candidate with no root line": {[]string{"bump", "--since-tag=v0.1.0-rc.1"}, 2, "bare v* line"},
	} {
		t.Run(name, func(t *testing.T) {
			code, stdout, stderr := runGlyph(t, tc.args...)
			if code != tc.code {
				t.Fatalf("%v exited %d, want %d\nstderr: %s", tc.args, code, tc.code, stderr)
			}
			if code == 0 && stdout != tc.want {
				t.Fatalf("%v stdout = %q, want %q", tc.args, stdout, tc.want)
			}
			if code != 0 && !strings.Contains(stderr, tc.want) {
				t.Fatalf("%v stderr is missing %q:\n%s", tc.args, tc.want, stderr)
			}
		})
	}

	code, stdout, stderr := runGlyph(t, "bump", "--since-tag=haiku/v0.2.0-rc.1", "--json")
	if code != 0 {
		t.Fatalf("bump --since-tag=haiku/v0.2.0-rc.1 --json exited %d\nstderr: %s", code, stderr)
	}
	res := decodeJSON[packagesVerdict](t, stdout)
	if len(res.Packages) != 1 || res.Packages[0].Path != "haiku" {
		t.Fatalf("a candidate names its line, and that line is the ONLY verdict — a sibling walking from haiku's candidate re-folds what it released; got %s", stdout)
	}
	if res.Packages[0].Current != "v0.1.0" {
		t.Fatalf("the selected line steps from its highest PLAIN tag (a candidate is a question, never an answer), got current=%q", res.Packages[0].Current)
	}

	code, stdout, stderr = runGlyph(t, "bump", "--since-tag=haiku/nightly", "--json")
	if code != 0 {
		t.Fatalf("bump --since-tag=haiku/nightly --json exited %d\nstderr: %s", code, stderr)
	}
	if res := decodeJSON[packagesVerdict](t, stdout); len(res.Packages) != 2 {
		t.Fatalf("a tag that is not version-shaped on any line names no line — every line walks from it; got %s", stdout)
	}
}

// TestSinceTagPackagesBelowNothingUnderTheBoundNamesTheBound: below: on a
// line whose tags all sit at or above the bound walks the whole history —
// that line's first release, as the single line does — and the warning says
// WHY: no version tag BELOW THE BOUND on that line. The remedy is the same
// tag as for a line with no tag at all (cut <prefix>v0.0.0 before the line's
// first change), the diagnosis is not: "no version tag on the haiku/ line" is
// a sentence `git tag -l 'haiku/v*'` refutes, and past the walk cap it would
// be the exit-4 refusal body the operator is stopped by (t-gt9n).
func TestSinceTagPackagesBelowNothingUnderTheBoundNamesTheBound(t *testing.T) {
	dir, base := packagesRepo(t)
	root := testutil.Git(t, dir, "akira-toriyama", "rev-list", "--max-parents=0", "HEAD")
	_, routes := squashAcrossLines(t, dir)
	routes[commitPullsPath(root)] = `[]`
	routes[commitPullsPath(base)] = `[]`
	usePR(t, walkServer(t, routes))
	t.Chdir(dir)

	code, stdout, stderr := runGlyph(t, "bump", "--since-tag=below:haiku/v0.1.0", "--json")
	if code != 0 {
		t.Fatalf("bump --since-tag=below:haiku/v0.1.0 exited %d, want 0 (a first release walks the whole history)\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "no version tag below haiku/v0.1.0 on the haiku/ line in HEAD's history") || !strings.Contains(stderr, "cut haiku/v0.0.0") {
		t.Fatalf("the warning must name the bound the line has nothing under, and the remedy:\n%s", stderr)
	}
	if strings.Contains(stderr, "no version tag on the") {
		t.Fatalf("the line HAS a tag — the diagnosis must not claim otherwise:\n%s", stderr)
	}
	res := decodeJSON[packagesVerdict](t, stdout)
	if len(res.Packages) != 1 || res.Packages[0].Path != "haiku" || res.Packages[0].Current != "v0.0.0" {
		t.Fatalf("below: selects haiku alone, stepping from v0.0.0 before its first release, got %s", stdout)
	}
}

// TestSinceTagPackagesUntaggedLineWalksTheWholeHistory: a package with no tag
// of its own baselines at nothing — the whole history is walked, under the
// single line's cap, and the warning says so FIRST, then names the remedy
// §4.1 gives (cut <prefix>v0.0.0 at the commit before the line's first
// change) with its price: a baseline takes that number and the first release
// steps from it (t-ngac; mutation row packages-baseline-remedy-hides-its-cost).
// The remedy is named because curry's first change, the declaring commit,
// has a parent to cut the tag at — the control for
// TestSinceTagPackagesRootFirstChangeNamesNoBaseline.
func TestSinceTagPackagesUntaggedLineWalksTheWholeHistory(t *testing.T) {
	dir := testutil.NewRepo(t)
	appendTo(t, dir, "glyph.toml", testutil.PackagesSnippet)
	testutil.WriteFile(t, dir, "haiku/haiku.go", "package haiku\n")
	testutil.WriteFile(t, dir, "curry/curry.go", "package curry\n")
	root := testutil.Git(t, dir, "akira-toriyama", "rev-parse", "HEAD")
	testutil.Git(t, dir, "akira-toriyama", "add", ".")
	testutil.Git(t, dir, "akira-toriyama", "commit", "-q", "-m", ":tada:= declare two lines")
	declared := testutil.Git(t, dir, "akira-toriyama", "rev-parse", "HEAD")
	testutil.Git(t, dir, "akira-toriyama", "tag", "haiku/v0.1.0")
	sha := testutil.Touch(t, dir, "akira-toriyama", ":bug:~ swap an ingredient", "curry/curry.go")
	usePR(t, walkServer(t, map[string]string{
		commitPullsPath(root):     `[]`,
		commitPullsPath(declared): `[]`,
		commitPullsPath(sha):      `[]`,
	}))
	t.Chdir(dir)

	code, stdout, stderr := runGlyph(t, "bump", "--since-tag", "--json")
	if code != 0 {
		t.Fatalf("bump --since-tag exited %d, want 0\nstderr: %s", code, stderr)
	}
	walking, remedy := strings.Index(stderr, "no version tag on the curry/ line(s) in HEAD's history — walking the repository's whole history ("), strings.Index(stderr, "; to start from a tag instead, cut curry/v0.0.0 at the commit before that line's first change — a baseline says nothing of the line was released before there, and it takes its number: the line's first release then steps from it")
	if walking < 0 || remedy < 0 || remedy < walking {
		t.Fatalf("the whole-history warning must say the walk proceeds, then name the untagged line's remedy and its price:\n%s", stderr)
	}
	if strings.Contains(stderr, "haiku/v0.0.0") {
		t.Fatalf("the tagged line gets no baseline remedy:\n%s", stderr)
	}
	res := decodeJSON[packagesVerdict](t, stdout)
	h, c := res.Packages[0], res.Packages[1]
	if h.Level != "none" {
		t.Fatalf("haiku = %+v, want none (its only change is under haiku/v0.1.0)", h)
	}
	if c.Current != "v0.0.0" || c.Next != "v0.0.1" || len(c.Commits) != 2 {
		t.Fatalf("curry = %+v, want v0.0.0 → v0.0.1 over the declaring commit and the swap", c)
	}
}
