package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/akira-toriyama/glyph/v8/internal/bump"
	"github.com/akira-toriyama/glyph/v8/internal/testutil"
)

// TestVerdictRefusalsAnnotateEachRefusedCommit holds the producer half of the
// stream contract for the verdict commands: a refusal of bump, notes, preview
// or release writes its envelope's message as an ::error:: line, then one
// ::error:: line per row past the first in its details, in order, before the
// envelope. The message opens on the first row's commit, so each refused
// commit is annotated once, and the message is where the way out is: with
// rows alone a wedged release run's annotations named the commit and no
// escape (measured 2026-12-09 on a since-deleted harness). pr-verdict.yml and
// release.yml frame nothing, so a line missing here reaches no run page.
// stdout is asserted empty: a refusal's stdout, --json included, is what it
// was.
func TestVerdictRefusalsAnnotateEachRefusedCommit(t *testing.T) {
	dir, base := testutil.NewTaggedRepo(t)
	testutil.Commit(t, dir, "akira-toriyama", "first without any pattern shape")
	first := testutil.Git(t, dir, "akira-toriyama", "rev-parse", "HEAD")
	testutil.Commit(t, dir, "akira-toriyama", "no gitmoji in this one")
	second := testutil.Git(t, dir, "akira-toriyama", "rev-parse", "HEAD")
	t.Chdir(dir)
	usePR(t, dryServer(t, map[string]string{
		commitPullsPath(first):  `[]`,
		commitPullsPath(second): `[]`,
		pullCommitsPath(7): `[` + apiCommit("aaa1111", "akira-toriyama", "no sigil one") + `,` +
			apiCommit("bbb2222", "akira-toriyama", "no sigil two") + `]`,
	}))

	rng := base + "..HEAD"
	for _, args := range [][]string{
		{"bump", "--range", rng},
		{"bump", "--range", rng, "--json"},
		{"notes", "--range", rng},
		{"bump", "--pr", "7"},
		{"notes", "--pr", "7", "--json"},
		{"bump", "--since-tag"},
		{"notes", "--since-tag"},
		{"preview", "--pr", "7"},
		{"preview", "--pr", "7", "--json"},
		{"release", "--dry-run"},
		{"release", "--dry-run", "--json"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			code, stdout, stderr := runGlyph(t, args...)
			if code != 3 {
				t.Fatalf("exited %d, want 3\nstderr: %s", code, stderr)
			}
			if stdout != "" {
				t.Errorf("a refusal wrote to stdout:\n%s", stdout)
			}
			message, rows, got := errorStream(t, stderr, 3)
			if len(rows) != 2 {
				t.Fatalf("envelope with %d details, want 2:\n%s", len(rows), stderr)
			}
			if !strings.HasPrefix(message, "commit "+rows[0].SHA[:7]) {
				t.Fatalf("the message must open on its first row's commit, which it stands in for:\n%s", message)
			}
			want := []string{
				"::error::glyph: " + message,
				"::error::glyph: commit " + rows[1].SHA[:7] + ": " + rows[1].Detail,
			}
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("want the message, then one ::error:: per further row, before the envelope:\nwant:\n%s\ngot:\n%s\nstderr:\n%s",
					strings.Join(want, "\n"), strings.Join(got, "\n"), stderr)
			}
		})
	}
}

// TestVerdictRefusalWithNoRowsAnnotatesItsMessage: a refusal that carries no
// commit rows — a line stepping off its major (bump.NextOn) — still reaches a
// run page, as its message. release.yml frames nothing, so before the binary
// wrote this line the run showed "Process completed with exit code 3" alone.
func TestVerdictRefusalWithNoRowsAnnotatesItsMessage(t *testing.T) {
	dir := majorRepo(t, "")
	sha := testutil.Touch(t, dir, "akira-toriyama", ":boom:! drop the old API", "pubsub/v2/breaking.go")
	usePR(t, dryServer(t, map[string]string{commitPullsPath(sha): `[]`}))
	t.Chdir(dir)

	for _, args := range [][]string{
		{"bump", "--since-tag"},
		{"release", "--dry-run"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			code, _, stderr := runGlyph(t, args...)
			if code != 3 {
				t.Fatalf("exited %d, want 3\nstderr: %s", code, stderr)
			}
			message, rows, got := errorStream(t, stderr, 3)
			if len(rows) != 0 || !strings.Contains(message, "off its line") {
				t.Fatalf("want the line-step refusal, which has no rows:\n%s", stderr)
			}
			if len(got) != 1 || got[0] != "::error::glyph: "+message {
				t.Errorf("want the message as the one ::error::, got:\n%s", strings.Join(got, "\n"))
			}
		})
	}
}

// TestVerdictErrorsOutsideTheGateAnnotateTheirMessage: a verdict command that
// fails at 2 or 4 writes its envelope's message as the one ::error:: before
// the envelope, as a refusal (3) does. release.yml and pr-verdict.yml replay
// the stream and frame nothing, so with the message in the envelope alone a
// release run the published floor refused showed "Process completed with exit
// code 4" and no line of glyph's (glyph-livefire run 48313197428). The
// fixture is the glyph.toml every one of the four loads: missing is 2,
// unreadable 4.
func TestVerdictErrorsOutsideTheGateAnnotateTheirMessage(t *testing.T) {
	stages := []struct {
		name  string
		code  int
		stage func(t *testing.T, path string)
	}{
		{"usage (2), no glyph.toml", 2, func(t *testing.T, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}},
		{"no answer (4), an unreadable glyph.toml", 4, func(t *testing.T, path string) {
			if os.Geteuid() == 0 || runtime.GOOS == "windows" {
				t.Skip("mode 000 does not deny this user the read, so the refusal cannot be staged")
			}
			if err := os.Chmod(path, 0o000); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
		}},
	}
	for _, st := range stages {
		for _, args := range [][]string{
			{"bump", "--range", "v0.1.0..HEAD"},
			{"bump", "--range", "v0.1.0..HEAD", "--json"},
			{"notes", "--range", "v0.1.0..HEAD"},
			{"preview", "--pr", "7", "--notes", "--json"},
			{"release", "--dry-run"},
			{"release", "--dry-run", "--json"},
		} {
			t.Run(st.name+"/"+strings.Join(args, " "), func(t *testing.T) {
				dir, _ := testutil.NewTaggedRepo(t)
				st.stage(t, filepath.Join(dir, "glyph.toml"))
				t.Chdir(dir)
				usePR(t, dryServer(t, nil))

				code, stdout, stderr := runGlyph(t, args...)
				if code != st.code {
					t.Fatalf("exited %d, want %d\nstderr: %s", code, st.code, stderr)
				}
				if stdout != "" {
					t.Errorf("a failed run wrote to stdout:\n%s", stdout)
				}
				message, _, got := errorStream(t, stderr, st.code)
				if len(got) != 1 || got[0] != "::error::glyph: "+message {
					t.Errorf("want the message as the one ::error:: before the envelope, got:\n%s\nstderr:\n%s",
						strings.Join(got, "\n"), stderr)
				}
			})
		}
	}
}

// TestVerdictSoftNoReleaseIsNotAnnotated: exit 1 is an answer — nothing to
// release — and release.yml folds it into a green no-op, so an ::error:: there
// would put an error annotation on a run that succeeded. Without --json the
// soft no-release still writes its envelope (code 1); --json silences that
// too.
func TestVerdictSoftNoReleaseIsNotAnnotated(t *testing.T) {
	usePR(t, dryServer(t, noneWalk(t)))
	for _, args := range [][]string{
		{"bump", "--since-tag"},
		{"bump", "--since-tag", "--json"},
		{"notes", "--since-tag"},
		{"release", "--dry-run"},
		{"release", "--dry-run", "--json"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			code, _, stderr := runGlyph(t, args...)
			if code != 1 {
				t.Fatalf("exited %d, want 1 (the soft no-release)\nstderr: %s", code, stderr)
			}
			if got := errorLines(stderr); len(got) != 0 {
				t.Errorf("the soft no-release is an answer, not an error; it wrote:\n%s", strings.Join(got, "\n"))
			}
		})
	}
}

// TestHookCommandsPrintTheirMessageOnce: `lint --stdin` and `hook pre-push`,
// the two commands the installed hooks run, write an error as the envelope
// alone. Their stderr is a developer's terminal, and an ::error:: line ahead
// of the envelope would print the message there a second time (mutation rows
// lint-message-printed-twice and pre-push-message-printed-twice).
func TestHookCommandsPrintTheirMessageOnce(t *testing.T) {
	work, _ := testClone(t)
	t.Chdir(work)
	testutil.Git(t, work, "akira-toriyama", "checkout", "-q", "-b", "topic")
	testutil.Commit(t, work, "akira-toriyama", "wip try an idea with no pattern shape")
	toDefaultBranch := "refs/heads/topic " + rev(t, work, "HEAD") + " refs/heads/main " + rev(t, work, "origin/main") + "\n"

	prePush := []string{"hook", "pre-push", "origin", "ignored"}
	for _, tc := range []struct {
		name  string
		args  []string
		stdin string
		code  int
	}{
		{"commit-msg refuses the message", []string{"lint", "--stdin"}, "wip try an idea with no pattern shape\n", 3},
		{"pre-push blocks on the default branch", prePush, toDefaultBranch, 3},
		{"pre-push cannot read git's line", prePush, "refs/heads/topic deadbeef\n", 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setStdin(t, tc.stdin)
			code, _, stderr := runGlyph(t, tc.args...)
			if code != tc.code {
				t.Fatalf("%v exited %d, want %d\nstderr: %s", tc.args, code, tc.code, stderr)
			}
			if env := decodeErrorEnvelope(t, stderr); env.Code != tc.code {
				t.Errorf("%v: envelope code = %d, want %d", tc.args, env.Code, tc.code)
			}
		})
	}
}

// errorStream splits a failed verdict command's stderr into the envelope's
// message and rows and the ::error:: lines written before the envelope, and
// fails the test unless the envelope carries code.
func errorStream(t *testing.T, stderr string, code int) (message string, rows []bump.Refusal, annotations []string) {
	t.Helper()
	cut := strings.Index(stderr, "\n{")
	if cut < 0 {
		t.Fatalf("no line opens the envelope:\n%s", stderr)
	}
	var env struct {
		Error struct {
			Code    int            `json:"code"`
			Message string         `json:"message"`
			Details []bump.Refusal `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr[cut+1:]), &env); err != nil {
		t.Fatalf("the envelope does not parse: %v\n%s", err, stderr)
	}
	if env.Error.Code != code {
		t.Fatalf("envelope code %d, want %d:\n%s", env.Error.Code, code, stderr)
	}
	return env.Error.Message, env.Error.Details, errorLines(stderr[:cut])
}

// errorLines returns the ::error:: lines of a stream, in order.
func errorLines(stream string) (lines []string) {
	for l := range strings.SplitSeq(stream, "\n") {
		if strings.HasPrefix(l, "::error::") {
			lines = append(lines, l)
		}
	}
	return lines
}
