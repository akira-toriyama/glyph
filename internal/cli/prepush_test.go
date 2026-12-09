package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akira-toriyama/glyph/v8/internal/hook"
	"github.com/akira-toriyama/glyph/v8/internal/testutil"
)

// testClone builds a bare remote and a clone of it, and returns the clone's
// path plus the remote's. A real clone is what makes these tests measure the
// thing: refs/remotes/origin/* and refs/remotes/origin/HEAD are written by git
// itself, and hand-forging them would test glyph against glyph.
func testClone(t *testing.T) (work, remote string) {
	t.Helper()
	testutil.RequireGit(t)
	root := t.TempDir()
	remote = filepath.Join(root, "remote.git")
	work = filepath.Join(root, "work")
	testutil.Git(t, root, "akira-toriyama", "init", "-q", "--bare", "-b", "main", remote)

	seed := testutil.NewRepo(t)
	testutil.Git(t, seed, "akira-toriyama", "remote", "add", "origin", remote)
	testutil.Git(t, seed, "akira-toriyama", "push", "-q", "origin", "main")

	testutil.Git(t, root, "akira-toriyama", "clone", "-q", remote, work)
	return work, remote
}

// rev resolves a revision in dir to its full object name.
func rev(t *testing.T, dir, r string) string {
	t.Helper()
	return testutil.Git(t, dir, "akira-toriyama", "rev-parse", r)
}

// zeros is git's null object name at this repository's object width.
const zeros = "0000000000000000000000000000000000000000"

// TestPrePushSkipsDeletesTagsAndEmptyStdin: the lines a commit convention has
// no opinion about must cost nothing and say nothing.
//
// A deletion is recognised by the all-zero LOCAL oid, not by the literal
// `(delete)` git writes in the ref field; a tag is recognised by the remote
// ref's prefix, because an annotated tag's local oid is a tag object and
// nothing about the oid itself says so. Empty stdin is git running the hook on
// a push with nothing to do — an ordinary event, never an error. Silence
// rather than a warning is the point: an annotation on every tag push is the
// noise that teaches people to stop reading annotations.
func TestPrePushSkipsDeletesTagsAndEmptyStdin(t *testing.T) {
	work, _ := testClone(t)
	t.Chdir(work)
	head := rev(t, work, "HEAD")

	for name, stdin := range map[string]string{
		"empty stdin":     "",
		"delete by colon": "(delete) " + zeros + " refs/heads/gone " + head + "\n",
		"lightweight tag": "refs/tags/v1 " + head + " refs/tags/v1 " + zeros + "\n",
		"sha256 delete":   "(delete) " + strings.Repeat("0", 64) + " refs/heads/gone " + head + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			setStdin(t, stdin)
			code, stdout, stderr := runGlyph(t, "hook", "pre-push", "origin", "ignored")
			if code != 0 {
				t.Fatalf("exited %d, want 0\nstderr: %s", code, stderr)
			}
			if stdout != "" || stderr != "" {
				t.Fatalf("must be silent; stdout=%q stderr=%q", stdout, stderr)
			}
		})
	}
}

// TestPrePushRangeExcludesWhatTheRemoteAlreadyHas: the range is what the push
// ADDS, and the two obvious spellings both get it wrong.
//
// The branch here merges the remote's main in, which is the everyday fleet
// shape. `<remote sha>..<local sha>` counts the merged-in commits again, so a
// commit the remote has had for weeks is re-judged on every push. This asserts
// the finding set instead of a count, because the failure it guards is naming
// the WRONG commits, not naming too many.
func TestPrePushRangeExcludesWhatTheRemoteAlreadyHas(t *testing.T) {
	work, _ := testClone(t)
	t.Chdir(work)

	// A commit that lands on the remote's main, and is therefore already theirs.
	testutil.Commit(t, work, "akira-toriyama", "Already on main and malformed")
	testutil.Git(t, work, "akira-toriyama", "push", "-q", "origin", "main")
	testutil.Git(t, work, "akira-toriyama", "checkout", "-q", "-b", "topic")
	testutil.Commit(t, work, "akira-toriyama", "the outgoing one is malformed too")

	setStdin(t, "refs/heads/topic "+rev(t, work, "HEAD")+" refs/heads/topic "+zeros+"\n")
	code, _, stderr := runGlyph(t, "hook", "pre-push", "origin", "ignored")
	if code != 0 {
		t.Fatalf("a topic branch must not block; exited %d\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "matches none") {
		t.Fatalf("the outgoing commit must be judged:\n%s", stderr)
	}
	if strings.Contains(stderr, "1 commit-convention violation(s)") == false {
		t.Fatalf("exactly the outgoing commit must be judged — a commit already on the remote was re-judged:\n%s", stderr)
	}
}

// TestPrePushWarnsOffTheDefaultBranchAndBlocksOnIt: the ratified severity fold.
//
// an unmatched message is a finding everywhere, but mid-branch it only warns, so the rule
// fires either way and only the CONSEQUENCE moves. Blocking it on a topic
// branch would make the branch unpushable, and the only escape is --no-verify,
// which turns the whole gate off (DESIGN §2.1) — a strictly worse trade than a
// late lint.
func TestPrePushWarnsOffTheDefaultBranchAndBlocksOnIt(t *testing.T) {
	work, _ := testClone(t)
	t.Chdir(work)
	testutil.Git(t, work, "akira-toriyama", "checkout", "-q", "-b", "topic")
	testutil.Commit(t, work, "akira-toriyama", "wip try an idea with no pattern shape")
	head := rev(t, work, "HEAD")

	t.Run("topic branch warns", func(t *testing.T) {
		setStdin(t, "refs/heads/topic "+head+" refs/heads/topic "+zeros+"\n")
		code, _, stderr := runGlyph(t, "hook", "pre-push", "origin", "ignored")
		if code != 0 {
			t.Fatalf("an unmatched commit on a topic branch exited %d, want 0 (mid-branch is warn-only)\nstderr: %s", code, stderr)
		}
		if !strings.Contains(stderr, "::warning::") || !strings.Contains(stderr, "commit-lint job will reject") {
			t.Fatalf("the finding must still be reported, and say CI will act on it:\n%s", stderr)
		}
		if !strings.Contains(stderr, "not blocking off the default branch") {
			t.Fatalf("with the default branch recorded, the warning must say why it does not block:\n%s", stderr)
		}
		if strings.Contains(stderr, "release walk") {
			t.Fatalf("a push known to be off the default branch must not name the default branch's consequence:\n%s", stderr)
		}
	})

	t.Run("default branch blocks", func(t *testing.T) {
		setStdin(t, "refs/heads/topic "+head+" refs/heads/main "+rev(t, work, "origin/main")+"\n")
		code, _, stderr := runGlyph(t, "hook", "pre-push", "origin", "ignored")
		if code != 3 {
			t.Fatalf("an unmatched commit reaching the default branch exited %d, want 3\nstderr: %s", code, stderr)
		}
		if !strings.Contains(stderr, "matches none") {
			t.Fatalf("the blocking envelope must carry the finding:\n%s", stderr)
		}
	})
}

// TestPrePushDefaultBranchUnresolvedWarnsOnly: with no refs/remotes/<r>/HEAD
// there is no default branch to compare against, and glyph must not invent one.
//
// A clone made before `git remote set-head` has none. Guessing `main` blocks a
// legal commit on a master/develop repository, and the only escape there is
// --no-verify. Warning is the honest degradation, and the message has to name
// the command that restores the ref or the warning is unactionable.
func TestPrePushDefaultBranchUnresolvedWarnsOnly(t *testing.T) {
	work, _ := testClone(t)
	t.Chdir(work)
	testutil.Git(t, work, "akira-toriyama", "remote", "set-head", "origin", "--delete")
	testutil.Git(t, work, "akira-toriyama", "checkout", "-q", "-b", "topic")
	testutil.Commit(t, work, "akira-toriyama", "wip try an idea with no pattern shape")

	setStdin(t, "refs/heads/topic "+rev(t, work, "HEAD")+" refs/heads/main "+rev(t, work, "origin/main")+"\n")
	code, _, stderr := runGlyph(t, "hook", "pre-push", "origin", "ignored")
	if code != 0 {
		t.Fatalf("an unresolved default branch must not block; exited %d\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "git remote set-head 'origin' -a") {
		t.Fatalf("the warning must name the command that restores the ref:\n%s", stderr)
	}
	// The push is to the remote's real default branch, so "off the default branch"
	// would be false, and the next warning gives the real cause.
	if strings.Contains(stderr, "off the default branch") || !strings.Contains(stderr, "commit-lint job will reject") {
		t.Fatalf("with no default branch recorded, the finding must be reported with no claim that the push is off it:\n%s", stderr)
	}
	// This push is the one the commit-lint job does not reject: on the default
	// branch the lint caller's push arm annotates and exits 0, and the release
	// walk is what refuses the commit (t-fxw8).
	if !strings.Contains(stderr, "on the default branch the release walk refuses them on every release until a release tag is cut at or past them") {
		t.Fatalf("with no default branch recorded, the warning must name what refuses the commits on the default branch:\n%s", stderr)
	}
}

// TestPrePushReadsADanglingDefaultBranchAsUnrecorded is the whole chain on a real
// rename: git itself runs the installed hook on a real `git push`. A default
// branch renamed on the remote leaves origin/HEAD naming a ref `fetch --prune`
// deleted. Believed, that name makes the new default branch read as off the default
// branch, so the warning names no remedy for a violating push that lands. It is the
// unrecorded case: the push still lands, and the hook names the command that
// restores the block. set-head is the positive control, the same violation refused
// once it has run.
func TestPrePushReadsADanglingDefaultBranchAsUnrecorded(t *testing.T) {
	glyphBin := buildGlyph(t)
	work, remote := testClone(t)
	testutil.DangleOriginHead(t, remote, work)
	testutil.Git(t, work, "akira-toriyama", "checkout", "-q", "-b", "trunk", "origin/trunk")
	t.Chdir(work)
	if code, _, stderr := runGlyph(t, "hook", "install"); code != 0 {
		t.Fatalf("hook install exited %d\nstderr: %s", code, stderr)
	}
	path := filepath.Dir(glyphBin) + string(os.PathListSeparator) + os.Getenv("PATH")

	testutil.Commit(t, work, "akira-toriyama", "wip broken message")
	out, err := runGit(work, path, "push", "origin", "trunk")
	if err != nil {
		t.Fatalf("a dangling origin/HEAD records no default branch, so nothing may block; the push failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "does not record origin's default branch") || !strings.Contains(out, "git remote set-head 'origin' -a") {
		t.Fatalf("the hook must name the command that restores the block:\n%s", out)
	}
	landed := rev(t, work, "HEAD")
	if got := rev(t, remote, "trunk"); got != landed {
		t.Fatalf("the remote's trunk = %s, want the pushed %s", got, landed)
	}

	testutil.Git(t, work, "akira-toriyama", "remote", "set-head", "origin", "-a")
	testutil.Commit(t, work, "akira-toriyama", "wip broken again")
	out, err = runGit(work, path, "push", "origin", "trunk")
	ee, ok := errors.AsType[*exec.ExitError](err)
	if !ok || ee.ExitCode() != 1 {
		t.Fatalf("after set-head the hook must refuse the push, which git reports as exit 1; got %v\n%s", err, out)
	}
	if !strings.Contains(out, "matches none") {
		t.Fatalf("the refusal must carry the finding:\n%s", out)
	}
	if got := rev(t, remote, "trunk"); got != landed {
		t.Fatalf("the remote's trunk moved to %s under a refused push", got)
	}
}

// TestPrePushCountsACommitOnTwoRefLinesOnce: one push can carry one commit on
// two lines, and reporting one violation twice is a report nobody trusts.
func TestPrePushCountsACommitOnTwoRefLinesOnce(t *testing.T) {
	work, _ := testClone(t)
	t.Chdir(work)
	testutil.Git(t, work, "akira-toriyama", "checkout", "-q", "-b", "topic")
	testutil.Commit(t, work, "akira-toriyama", "no gitmoji here")
	head := rev(t, work, "HEAD")

	setStdin(t,
		"refs/heads/topic "+head+" refs/heads/topic "+zeros+"\n"+
			"refs/heads/topic "+head+" refs/heads/topic-copy "+zeros+"\n")
	code, _, stderr := runGlyph(t, "hook", "pre-push", "origin", "ignored")
	if code != 0 {
		t.Fatalf("exited %d, want 0\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "1 commit-convention violation(s)") {
		t.Fatalf("the commit rides two ref lines and must be judged once:\n%s", stderr)
	}
}

// TestPrePushResolvesTheRemoteFromItsURL: `git push <url> HEAD` passes the URL
// as BOTH arguments, so reading argv[0] as a remote name finds nothing, the
// tracking refs are never consulted, and the whole history reads as outgoing.
func TestPrePushResolvesTheRemoteFromItsURL(t *testing.T) {
	work, remote := testClone(t)
	t.Chdir(work)
	// A malformed commit the remote ALREADY has: it is what makes this test
	// bite. With the remote unresolved there are no tracking tips to exclude,
	// the whole history reads as outgoing, and this commit is judged a second
	// time — so the finding count, not the exit code, is the assertion.
	testutil.Commit(t, work, "akira-toriyama", "already on the remote and malformed")
	testutil.Git(t, work, "akira-toriyama", "push", "-q", "origin", "main")
	testutil.Git(t, work, "akira-toriyama", "checkout", "-q", "-b", "topic")
	testutil.Commit(t, work, "akira-toriyama", "no gitmoji here")

	setStdin(t, "refs/heads/topic "+rev(t, work, "HEAD")+" refs/heads/topic "+zeros+"\n")
	code, _, stderr := runGlyph(t, "hook", "pre-push", remote, remote)
	if code != 0 {
		t.Fatalf("exited %d, want 0\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "1 commit-convention violation(s)") {
		t.Fatalf("a URL-only push must still exclude what the remote holds — the seed commit "+
			"leaked into the judged set:\n%s", stderr)
	}
}

// TestPrePushResolvesASpacedRemoteNameFromItsURL: the URL-to-name recovery
// reads the same remote map doctor does, so a remote named `my fork` (a
// hand-edited `[remote "my fork"]`) must come back whole. Cut at the first
// space the map holds `my` → `fork.url <url>`, no URL matches, and the warning
// falls back to `<remote>`. Such a name can carry no ref, so the
// default branch is unrecorded, and the warning that says so — printed beside
// a finding — is the observable.
func TestPrePushResolvesASpacedRemoteNameFromItsURL(t *testing.T) {
	work, remote := testClone(t)
	t.Chdir(work)
	testutil.Git(t, work, "akira-toriyama", "config", "remote.my fork.url", remote)
	testutil.Git(t, work, "akira-toriyama", "remote", "remove", "origin")
	testutil.Git(t, work, "akira-toriyama", "checkout", "-q", "-b", "topic")
	testutil.Commit(t, work, "akira-toriyama", "no gitmoji here")

	setStdin(t, "refs/heads/topic "+rev(t, work, "HEAD")+" refs/heads/main "+zeros+"\n")
	code, _, stderr := runGlyph(t, "hook", "pre-push", remote, remote)
	if code != 0 {
		t.Fatalf("exited %d, want 0\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "does not record my fork's default branch") {
		t.Fatalf("the URL must resolve to the remote `my fork`:\n%s", stderr)
	}
	// git cannot place `my fork` in a ref, so set-head is no remedy (it exits
	// 129 unquoted, 1 quoted); renaming its section is (DESIGN §7).
	if !strings.Contains(stderr, "`"+hook.SetHeadRemedy("my fork", false)+"` restores it") || strings.Contains(stderr, "set-head 'my fork'") {
		t.Fatalf("the remedy for `my fork` must rename its section, never set-head it:\n%s", stderr)
	}
}

// TestPrePushMalformedProtocolIsNotALintFailure: a line glyph cannot read means
// glyph has misunderstood git's own wire format, not that a commit violates the
// convention. It must never be the gate code — the installed hook forwards 3
// and only 3, so classifying this as 3 would refuse a push over glyph's bug.
func TestPrePushMalformedProtocolIsNotALintFailure(t *testing.T) {
	work, _ := testClone(t)
	t.Chdir(work)
	setStdin(t, "refs/heads/topic deadbeef\n")
	code, _, stderr := runGlyph(t, "hook", "pre-push", "origin", "ignored")
	if code != 4 {
		t.Fatalf("a malformed protocol line exited %d, want 4\nstderr: %s", code, stderr)
	}
}

// TestPrePushJudgesACommitTheRemoteHasElsewhereWhenItReachesTheDefaultBranch
// pins the shape that lets an unmatched commit onto main in silence.
//
// The commit was pushed to a topic branch first, so the remote holds it, and
// a tips exclusion consulted on the default branch — the exclusion exists to
// stop a branch re-judging everything it merged in from main — would remove it
// from the range: the gate that exists to block it would answer "nothing to
// lint". On the default branch the ref's own remote oid IS main's tip, so
// excluding that alone is both exact and enough, and the tips must not be
// consulted there.
func TestPrePushJudgesACommitTheRemoteHasElsewhereWhenItReachesTheDefaultBranch(t *testing.T) {
	work, _ := testClone(t)
	t.Chdir(work)
	testutil.Git(t, work, "akira-toriyama", "checkout", "-q", "-b", "topic")
	testutil.Commit(t, work, "akira-toriyama", "wip try an idea with no pattern shape")
	// The remote now holds the commit — on another ref.
	testutil.Git(t, work, "akira-toriyama", "push", "-q", "origin", "topic")
	testutil.Git(t, work, "akira-toriyama", "fetch", "-q", "origin")

	setStdin(t, "refs/heads/topic "+rev(t, work, "HEAD")+" refs/heads/main "+rev(t, work, "origin/main")+"\n")
	code, _, stderr := runGlyph(t, "hook", "pre-push", "origin", "ignored")
	if code != 3 {
		t.Fatalf("a commit the remote holds on another ref still ARRIVES on the default branch; "+
			"exited %d, want 3\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "matches none") {
		t.Fatalf("the blocking envelope must name the rule:\n%s", stderr)
	}
}

// TestPrePushPackagesInheritsAttribution: the pre-push hook goes through the
// same lintRaws, so a shared-only ^ is blocked before it reaches the default
// branch — the one gate that can still refuse it while the commit is
// rewritable.
func TestPrePushPackagesInheritsAttribution(t *testing.T) {
	work, _ := testClone(t)
	appendTo(t, work, "glyph.toml", testutil.PackagesSnippet)
	testutil.WriteFile(t, work, "haiku/haiku.go", "package haiku\n")
	testutil.WriteFile(t, work, "curry/curry.go", "package curry\n")
	testutil.Git(t, work, "akira-toriyama", "add", ".")
	testutil.Git(t, work, "akira-toriyama", "commit", "-q", "-m", ":tada:= declare two lines")
	testutil.Git(t, work, "akira-toriyama", "push", "-q", "origin", "main")
	head := testutil.Touch(t, work, "akira-toriyama", ":sparkles:^ add a workspace file", "go.work")
	t.Chdir(work)

	setStdin(t, "refs/heads/main "+head+" refs/heads/main "+rev(t, work, "origin/main")+"\n")
	code, _, stderr := runGlyph(t, "hook", "pre-push", "origin", "ignored")
	if code != 3 {
		t.Fatalf("a shared-only ^ reaching the default branch exited %d, want 3\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "its files (go.work) belong to no declared package") {
		t.Fatalf("the blocking envelope must carry the attribution finding:\n%s", stderr)
	}
}
