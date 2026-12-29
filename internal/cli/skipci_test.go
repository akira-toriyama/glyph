package cli

import (
	"strings"
	"testing"

	"github.com/akira-toriyama/glyph/v8/internal/testutil"
)

// skipWarned reports whether stderr carries lint's warning about instruction,
// and fails the test where it is said more than once.
func skipWarned(t *testing.T, stderr, instruction string) bool {
	t.Helper()
	n := 0
	for line := range strings.SplitSeq(stderr, "\n") {
		if strings.HasPrefix(line, "::warning::glyph: ") && strings.Contains(line, "carries "+instruction+", which GitHub obeys") {
			n++
		}
	}
	if n > 1 {
		t.Fatalf("the warning about %s must be said once, got %d:\n%s", instruction, n, stderr)
	}
	return n == 1
}

// TestLintWarnsOnASkipInstructionAndKeepsItsVerdict: a message that carries a
// skip instruction is warned about in every mode that judges a commit message,
// and the exit code is the one the message has without it. A commit whose body
// only quoted the string started no workflow on its pull request, and nothing
// said so (2026-12-29, glyph f102e73). Refusing it instead would stop the
// commits that mean the skip.
func TestLintWarnsOnASkipInstructionAndKeepsItsVerdict(t *testing.T) {
	const quote = "\n\nThe body quotes `[skip ci]`."
	modes := []struct {
		name string
		run  func(t *testing.T, message string) (code int, stderr string)
		// refused is the exit of a message no pattern claims: 0 from the
		// pre-push hook off the default branch, which only warns.
		refused int
	}{
		{"--message", func(t *testing.T, message string) (int, string) {
			t.Chdir(testutil.NewRepo(t))
			code, _, stderr := runGlyph(t, "lint", "--message", message)
			return code, stderr
		}, 3},
		{"--stdin", func(t *testing.T, message string) (int, string) {
			t.Chdir(testutil.NewRepo(t))
			setStdin(t, message+"\n")
			code, _, stderr := runGlyph(t, "lint", "--stdin")
			return code, stderr
		}, 3},
		{"--range", func(t *testing.T, message string) (int, string) {
			dir, base := testutil.NewTaggedRepo(t)
			testutil.Commit(t, dir, "akira-toriyama", message)
			testutil.Commit(t, dir, "akira-toriyama", ":bug:~ a later fix")
			t.Chdir(dir)
			code, _, stderr := runGlyph(t, "lint", "--range", base+"..HEAD")
			return code, stderr
		}, 3},
		{"hook pre-push", func(t *testing.T, message string) (int, string) {
			work, _ := testClone(t)
			testutil.Git(t, work, "akira-toriyama", "checkout", "-q", "-b", "topic")
			testutil.Commit(t, work, "akira-toriyama", message)
			t.Chdir(work)
			setStdin(t, "refs/heads/topic "+rev(t, work, "HEAD")+" refs/heads/topic "+zeros+"\n")
			code, _, stderr := runGlyph(t, "hook", "pre-push", "origin", "ignored")
			return code, stderr
		}, 0},
	}
	for _, m := range modes {
		for _, row := range []struct {
			name, subject string
			want          int
		}{
			{"clean", ":bug:(x)~ a fix", 0},
			{"refused", "a fix without a sigil", m.refused},
		} {
			t.Run(m.name+"/"+row.name, func(t *testing.T) {
				if code, stderr := m.run(t, row.subject); code != row.want || skipWarned(t, stderr, "[skip ci]") {
					t.Fatalf("without the instruction: exit %d, want %d and no warning about it\nstderr: %s", code, row.want, stderr)
				}
				code, stderr := m.run(t, row.subject+quote)
				if code != row.want {
					t.Fatalf("exited %d, want %d: a skip instruction changes no verdict\nstderr: %s", code, row.want, stderr)
				}
				if !skipWarned(t, stderr, "[skip ci]") {
					t.Fatalf("the skip instruction must be warned about:\n%s", stderr)
				}
			})
		}
	}
}

// TestLintReadsASkipInstructionAsGitHubDoes: the five strings of GitHub's docs
// are warned about, and what GitHub was measured to start a run for is not
// (2026-12-29, one pushed branch per message; DESIGN §2).
func TestLintReadsASkipInstructionAsGitHubDoes(t *testing.T) {
	t.Chdir(testutil.NewRepo(t))
	lint := func(t *testing.T, body string) string {
		t.Helper()
		code, _, stderr := runGlyph(t, "lint", "--message", ":bug:(x)~ a fix\n\n"+body)
		if code != 0 {
			t.Fatalf("lint --message exited %d, want 0\nstderr: %s", code, stderr)
		}
		return stderr
	}
	for _, s := range []string{"[skip ci]", "[ci skip]", "[no ci]", "[skip actions]", "[actions skip]"} {
		t.Run(s, func(t *testing.T) {
			if stderr := lint(t, "see "+s+" here"); !skipWarned(t, stderr, s) {
				t.Fatalf("%s must be warned about:\n%s", s, stderr)
			}
		})
	}
	for _, s := range []string{"[SKIP CI]", "[Skip CI]", "[skip-ci]", "[skip  ci]", "[skip\nci]", "skip ci", "skip-checks: true"} {
		t.Run(s, func(t *testing.T) {
			if stderr := lint(t, "see "+s+" here"); stderr != "" {
				t.Fatalf("GitHub starts a run for %q, so lint must stay silent:\n%s", s, stderr)
			}
		})
	}
}

// TestLintPRWarnsOnATitleThatCarriesASkipInstruction: the title is warned about
// where a squash lands it, on a passing and on a refused title alike, and not
// on a pull whose one commit lands its own subject.
func TestLintPRWarnsOnATitleThatCarriesASkipInstruction(t *testing.T) {
	t.Chdir(testutil.NewRepo(t))
	for _, row := range []struct {
		name, title, listing string
		code                 int
		warned               bool
	}{
		{"clean title", ":bug:(x)~ a fix [skip ci]", twoCommitListing(), 0, true},
		{"refused title", "a fix [skip ci]", twoCommitListing(), 3, true},
		{"title that never lands", ":bug:(x)~ a fix [skip ci]", "[" + apiCommit("a1", "akira-toriyama", ":bug:~ fix a") + "]", 0, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			usePR(t, walkServer(t, map[string]string{
				pullPath(7):        apiOnePullBody(row.title, "akira-toriyama"),
				pullCommitsPath(7): row.listing,
			}))
			code, _, stderr := runGlyph(t, "lint", "--pr", "7")
			if code != row.code || skipWarned(t, stderr, "[skip ci]") != row.warned {
				t.Fatalf("lint --pr = %d, want %d with the warning said: %v\nstderr: %s", code, row.code, row.warned, stderr)
			}
		})
	}
}
