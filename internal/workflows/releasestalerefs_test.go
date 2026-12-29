package workflows

// release.yml restores .build from a cache, and a dependency checkout in it can
// hold a remote ref whose commit is gone. The step that deletes those refs is
// executed here, over checkouts laid out as SwiftPM lays them out.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/akira-toriyama/glyph/v8/internal/testutil"
)

const dropRefsStep = "Drop the remote refs of the restored checkouts"

// staleCheckout is a dependency at its first version, whose origin/bot names a
// commit that the repository it borrows from no longer holds. next is the
// version to move to.
type staleCheckout struct{ dir, next string }

// newStaleCheckout lays out <work>/.build/{repositories,checkouts}/<name>.
func newStaleCheckout(t *testing.T, work, name string) staleCheckout {
	t.Helper()
	testutil.RequireGit(t)
	git := func(dir string, args ...string) string { return testutil.Git(t, dir, "fixture", args...) }
	up := t.TempDir()
	write := func(content string) {
		if err := os.WriteFile(filepath.Join(up, "source.swift"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git(up, "init", "-q", "-b", "main")
	write("1")
	git(up, "add", "source.swift")
	git(up, "commit", "-q", "-m", "one")
	git(up, "tag", "v1")
	git(up, "switch", "-q", "-c", "bot")
	git(up, "commit", "-q", "--allow-empty", "-m", "bot")
	git(up, "switch", "-q", "main")

	repo := filepath.Join(work, ".build", "repositories", name+"-0")
	dir := filepath.Join(work, ".build", "checkouts", name)
	git(work, "clone", "-q", "--mirror", up, repo)
	git(work, "clone", "-q", "--shared", "--no-checkout", repo, dir)
	git(dir, "checkout", "-q", "-f", "v1^{commit}")

	// The branch goes away upstream, and git's maintenance deletes its commit.
	git(up, "branch", "-q", "-D", "bot")
	write("2")
	git(up, "commit", "-q", "-a", "-m", "two")
	git(repo, "fetch", "-q", "--prune")
	git(repo, "reflog", "expire", "--expire=now", "--all")
	git(repo, "gc", "-q", "--prune=now")
	return staleCheckout{dir: dir, next: git(repo, "rev-parse", "main")}
}

// move runs what SwiftPM 6.3 runs when the version of the dependency changes.
func (c staleCheckout) move(t *testing.T) stepRun {
	t.Helper()
	return execute(t, []string{requireTool(t, "git"), "checkout", "-f", c.next}, c.dir, testutil.GitEnv("fixture"))
}

// TestReleaseDropsTheRemoteRefsOfTheRestoredCheckouts: with such a ref, the
// first release run after a dependency bump died in the build, and a rerun
// restored the same cache (facet, 2026-12-29).
func TestReleaseDropsTheRemoteRefsOfTheRestoredCheckouts(t *testing.T) {
	raw := repoFile(t, filepath.Join(".github", "workflows", "release.yml"))
	script := extractRun(t, raw, dropRefsStep)
	drop := func(t *testing.T, work string) {
		t.Helper()
		run := runStep(t, script, unspecifiedShell, work, testutil.GitEnv("fixture"))
		if run.exit != 0 || run.stdout+run.stderr != "" {
			t.Fatalf("the step exited %d, want 0 and no output\n%s", run.exit, run)
		}
	}

	t.Run("without the step the build dies", func(t *testing.T) {
		run := newStaleCheckout(t, t.TempDir(), "dep").move(t)
		if want := "fatal: bad object refs/remotes/origin/bot"; run.exit == 0 || !strings.Contains(run.stderr, want) {
			t.Fatalf("the checkout exited %d and printed no %q — the fixture no longer has the defect, or git "+
				"no longer dies on it and the step has nothing left to do\n%s", run.exit, want, run)
		}
	})

	t.Run("with the step every checkout moves", func(t *testing.T) {
		work := t.TempDir()
		checkouts := []staleCheckout{newStaleCheckout(t, work, "dep"), newStaleCheckout(t, work, "other dep")}
		old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
		for _, c := range checkouts {
			if err := os.Chtimes(filepath.Join(c.dir, "source.swift"), old, old); err != nil {
				t.Fatal(err)
			}
		}
		drop(t, work)
		for _, c := range checkouts {
			source := filepath.Join(c.dir, "source.swift")
			info, err := os.Stat(source)
			if err != nil {
				t.Fatalf("the step deleted a source, and SwiftPM compiles the dependency again: %v", err)
			}
			if !info.ModTime().Equal(old) {
				t.Errorf("%s has a new modification time (%s), and SwiftPM compiles the dependency again",
					source, info.ModTime())
			}
			if left := testutil.Git(t, c.dir, "fixture", "for-each-ref", "--format=%(refname)"); strings.Contains(left, "refs/remotes/") ||
				!strings.Contains(left, "refs/tags/v1") {
				t.Errorf("%s holds the refs %q, want its tag and no remote ref", c.dir, left)
			}
			if run := c.move(t); run.exit != 0 {
				t.Errorf("%s did not move to the next version: exit %d\n%s", c.dir, run.exit, run)
			}
			if got := readIfAny(t, source); got != "2" {
				t.Errorf("%s holds %q after the move, want the next version's source", source, got)
			}
		}
		// The next run restores what this one saved: nothing is left to delete.
		drop(t, work)
	})

	t.Run("no dependency", func(t *testing.T) { drop(t, t.TempDir()) })
}

// TestReleaseDropsTheRemoteRefsBetweenTheCacheAndTheBuild: above the cache step
// there is no checkout yet, and below a build step the build has died already.
func TestReleaseDropsTheRemoteRefsBetweenTheCacheAndTheBuild(t *testing.T) {
	raw := repoFile(t, filepath.Join(".github", "workflows", "release.yml"))
	body := code(raw)
	at := func(needle string) int {
		t.Helper()
		if n := strings.Count(body, needle); n != 1 {
			t.Fatalf("release.yml holds %q %d times, want once — this guard cannot place the step", needle, n)
		}
		return strings.Index(body, needle)
	}
	drop := at("name: " + dropRefsStep + "\n")
	if cache := at("uses: actions/cache@"); drop < cache {
		t.Errorf("the refs are dropped (%d) before the cache is restored (%d): there is no checkout yet", drop, cache)
	}
	for _, name := range buildSteps {
		if build := at("name: " + name + "\n"); drop > build {
			t.Errorf("the refs are dropped (%d) after %q (%d), which dies on them", drop, name, build)
		}
	}
	if got := readStepShape(t, raw, dropRefsStep).keys["if"]; got != artifactMode {
		t.Errorf("the step's condition is %q, want the cache step's own, %q: both artefact shapes restore the "+
			"cache", got, artifactMode)
	}
}
