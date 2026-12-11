package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akira-toriyama/glyph/v8/internal/config"
	"github.com/akira-toriyama/glyph/v8/internal/core"
	"github.com/akira-toriyama/glyph/v8/internal/github"
	"github.com/akira-toriyama/glyph/v8/internal/testutil"
)

// TestHookVerdictMatchesWhatGitRecords is the whole point of the hook: the
// verdict a developer gets while writing a message must be the verdict CI gets
// on the message git actually recorded. Anything else is glyph lying in one
// direction or the other — blessing a commit CI will reject, or refusing one CI
// would accept.
//
// It is written against REAL git rather than against a model of it: every case
// makes an actual commit, the commit-msg hook captures the exact bytes git hands
// a hook and the GIT_EDITOR it sets, and the two verdicts are then taken through
// the CLI itself — `lint --stdin` on the captured file (what the hook does) and
// `lint --range` on the recorded commit (what CI does). No case can pass because
// glyph and its test agree about git.
//
// Which cleanup git runs is a per-commit question; DESIGN §2.1 has the signals
// a hook reads and the resolution these rows exercise.
func TestHookVerdictMatchesWhatGitRecords(t *testing.T) {
	testutil.RequireGit(t)

	cases := []struct {
		name string
		// config applied to the repo before committing, as key/value pairs.
		config [][2]string
		// message is what the author produces: the whole file with -F, the text
		// prepended to git's prepared buffer with an editor.
		message string
		editor  bool
		// below writes the message UNDER git's prepared buffer instead of above
		// it, which is where the template ends up as line 1.
		below   bool
		verbose bool
		// anchored judges under endAnchoredPreset, where text the hook judges
		// past what git records moves the verdict.
		anchored bool
		// commentString marks a row whose prefix is core.commentString's: it
		// skips under a git that does not read that key (requireCommentString).
		commentString bool
		// want is the exit code BOTH sides must reach.
		want int
	}{
		{
			name: "-F: a leading '#' line is the subject git records",
			// No editor ⇒ cleanup=whitespace ⇒ comments are content: a hook
			// that dropped the line and linted the one below it would pass
			// what CI refuses (hook 0, CI 3).
			message: "# reminder from my notes\n:sparkles:(x)^ add the thing\n",
			want:    3,
		},
		{
			name:    "-F under commit.cleanup=strip: comments really are dropped",
			config:  [][2]string{{"commit.cleanup", "strip"}},
			message: "# a note git will drop\n:bug:(x)~ fix the thing\n",
			want:    0,
		},
		{
			name:    "-F under commit.cleanup=verbatim: git records the bytes as written",
			config:  [][2]string{{"commit.cleanup", "verbatim"}},
			message: "# a note git records under verbatim\n:bug:(x)~ fix the thing\n",
			want:    3, // the '#' line survives, so no pattern claims the message
		},
		{
			name:    "an editor runs: the template is not the message",
			editor:  true,
			message: ":sparkles:(x)^ add the thing\n",
			want:    0,
		},
		{
			name: "an editor runs: a message typed UNDER the template is still the message",
			// git strips the comments above it, so the subject is the author's
			// line. Reading GIT_EDITOR's absence as "no editor ran" — which is
			// what core.editor and $EDITOR leave behind — lints the template's
			// first line as the subject: hook 3, CI 0, and no way past it but
			// --no-verify.
			editor:  true,
			below:   true,
			message: ":sparkles:(x)^ add the thing\n",
			want:    0,
		},
		{
			name: "an editor runs with -v: the diff below the cut line is not the message",
			// git records the subject line alone; a hook that judged the diff
			// under git's cut line as a body would refuse it here (hook 3,
			// CI 0). TestHookCutMatchesGit compares the cut text itself, cell
			// by cell.
			editor:   true,
			verbose:  true,
			anchored: true,
			message:  ":fire:(x)= drop the thing\n",
			want:     0,
		},
		{
			name: "core.commentChar=';': the ';' template above the message is not the subject",
			// t-nbhz, measured on git 2.54: git strips the '; Please enter…'
			// lines and records the author's line, while a hook that assumed
			// '#' judged the template's first line as the subject: hook 3, CI 0.
			config:  [][2]string{{"core.commentChar", ";"}},
			editor:  true,
			below:   true,
			message: ":sparkles:(x)^ add the thing\n",
			want:    0,
		},
		{
			name: "core.commentChar=';' under commit.cleanup=strip: a '#' line is content",
			// The lenient direction of the same assumption: git keeps the '#'
			// line as the subject, a '#'-assuming hook dropped it and passed.
			config:  [][2]string{{"core.commentChar", ";"}, {"commit.cleanup", "strip"}},
			message: "# not a comment under ';'\n:bug:(x)~ fix the thing\n",
			want:    3,
		},
		{
			name: "core.commentString set after core.commentChar wins",
			// One handler reads both names, so the later definition is the
			// prefix (measured on git 2.54 in both orders).
			config:        [][2]string{{"core.commentChar", ";"}, {"core.commentString", "//"}},
			editor:        true,
			below:         true,
			commentString: true,
			message:       ":sparkles:(x)^ add the thing\n",
			want:          0,
		},
		{
			name:    "core.commentChar set after core.commentString wins",
			config:  [][2]string{{"core.commentString", "//"}, {"core.commentChar", ";"}},
			editor:  true,
			below:   true,
			message: ":sparkles:(x)^ add the thing\n",
			want:    0,
		},
		{
			name: "core.commentChar=auto: a fresh editor commit's '#' template is stripped",
			// git picks the character per commit and no hook input names the
			// pick, so glyph reads auto as '#' — which is the character git
			// picks here (measured on git 2.54). DESIGN §2.1 names the -F row
			// where it is not.
			config:  [][2]string{{"core.commentChar", "auto"}},
			editor:  true,
			below:   true,
			message: ":sparkles:(x)^ add the thing\n",
			want:    0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.commentString {
				requireCommentString(t)
			}
			dir := testutil.NewRepo(t)
			if tc.anchored {
				if err := os.WriteFile(filepath.Join(dir, "glyph.toml"), endAnchoredPreset(t), 0o644); err != nil {
					t.Fatalf("write glyph.toml: %v", err)
				}
			}
			for _, kv := range tc.config {
				testutil.Git(t, dir, "akira-toriyama", "config", kv[0], kv[1])
			}

			handed := filepath.Join(dir, "handed-to-the-hook.txt")
			editorEnv := filepath.Join(dir, "git-editor-env.txt")
			writeExecutable(t, filepath.Join(dir, ".git", "hooks", "commit-msg"),
				"#!/bin/sh\ncp \"$1\" "+handed+"\nprintf '%s' \"${GIT_EDITOR-UNSET}\" > "+editorEnv+"\nexit 0\n")

			if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\n"), 0o600); err != nil {
				t.Fatalf("write file: %v", err)
			}
			testutil.Git(t, dir, "akira-toriyama", "add", "a.txt")

			args := []string{"commit", "-q"}
			if tc.verbose {
				args = append(args, "-v")
			}
			if tc.editor {
				// core.editor rather than GIT_EDITOR on purpose: git then leaves
				// GIT_EDITOR UNSET in the hook's environment (measured), which is
				// the reading that must still mean "an editor ran".
				buffer := filepath.Join(dir, "buffer.txt")
				editor := filepath.Join(dir, "editor.sh")
				if err := os.WriteFile(buffer, []byte(tc.message), 0o600); err != nil {
					t.Fatalf("write buffer: %v", err)
				}
				script := "#!/bin/sh\ncat \"$1\" >> " + buffer + "\ncp " + buffer + " \"$1\"\n"
				if tc.below {
					script = "#!/bin/sh\ncat " + buffer + " >> \"$1\"\n"
				}
				writeExecutable(t, editor, script)
				testutil.Git(t, dir, "akira-toriyama", "config", "core.editor", editor)
			} else {
				msg := filepath.Join(dir, "message.txt")
				if err := os.WriteFile(msg, []byte(tc.message), 0o600); err != nil {
					t.Fatalf("write message: %v", err)
				}
				args = append(args, "-F", msg)
			}
			testutil.Git(t, dir, "akira-toriyama", args...)

			raw, err := os.ReadFile(handed) //nolint:gosec // a path this test just wrote
			if err != nil {
				t.Fatalf("the commit-msg hook did not run: %v", err)
			}
			env, err := os.ReadFile(editorEnv) //nolint:gosec // a path this test just wrote
			if err != nil {
				t.Fatalf("read the hook's GIT_EDITOR: %v", err)
			}

			t.Chdir(dir)
			// Hand glyph the environment git handed the hook, whichever way git
			// spelled it — that signal is half of what the mode is derived from.
			// UNSET needs no arm: TestMain leaves GIT_EDITOR unset and t.Setenv
			// restores to unset.
			if string(env) != "UNSET" {
				t.Setenv("GIT_EDITOR", string(env))
			}

			setStdin(t, string(raw))
			hookCode, _, hookErr := runGlyph(t, "lint", "--stdin")
			ciCode, _, ciErr := runGlyph(t, "lint", "--range", "HEAD~1..HEAD")
			recorded := testutil.Git(t, dir, "akira-toriyama", "log", "-1", "--format=%B")

			if hookCode != ciCode {
				t.Fatalf("the hook and CI disagree about the same commit: hook %d, CI %d\n"+
					"  handed to the hook: %q\n  recorded by git:    %q\n  hook stderr: %s\n  CI stderr:   %s",
					hookCode, ciCode, raw, recorded, hookErr, ciErr)
			}
			if hookCode != tc.want {
				t.Errorf("both sides answered %d, want %d — they agree on the wrong verdict\n"+
					"  handed to the hook: %q\n  recorded by git:    %q\n  stderr: %s",
					hookCode, tc.want, raw, recorded, hookErr)
			}
		})
	}
}

// requireCommentString skips when the git on PATH does not read
// core.commentString: `git -c core.commentString=// stripspace -c` prefixes '#'
// under git 2.39.5 and '//' under 2.54.0 (measured). Such a git strips by
// core.commentChar while the hook honours the key, which is the hook 3 / CI 0
// limit DESIGN §2.1 states, so the row has no git answer to hold the hook to.
// Asked of the git itself, never of its version string.
func requireCommentString(t *testing.T) {
	t.Helper()
	cmd := exec.Command("git", "-c", "core.commentString=//", "stripspace", "-c")
	cmd.Dir = t.TempDir()
	cmd.Stdin = strings.NewReader("x\n")
	cmd.Env = testutil.GitEnv("akira-toriyama")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git -c core.commentString=// stripspace -c: %v", err)
	}
	if !strings.HasPrefix(string(out), "//") {
		t.Skipf("this git does not read core.commentString (stripspace -c prefixed %q), so there is no git answer to compare the hook with: a known limit, DESIGN §2.1", out)
	}
}

// TestEndAnchoredPatternGetsOneVerdictAtTheHookAndInTheRange: a pattern that
// ends in `$` — the natural way to say the sigil form is the whole subject line
// — must judge a commit the same way at the commit-msg hook and over the
// history git recorded. Go's `$` without (?m) matches at the END OF TEXT only,
// and `git log`'s %B closes every message with a newline cleanup.Apply never
// leaves, so a one-line subject passed the hook and failed `lint --range` and
// `bump --range` (t-3p3k (1), measured). Both directions are asserted: the
// matching subject must pass everywhere, and a message the pattern does not
// match — a body under the subject, which `.+$` cannot reach across — must
// still be refused everywhere, so a fix that trimmed more than the record's
// own newline could not pass this test.
func TestEndAnchoredPatternGetsOneVerdictAtTheHookAndInTheRange(t *testing.T) {
	for _, tc := range []struct {
		name, message string
		want          int
		bump          string // bump --range's stdout when it answers 0
	}{
		{"a one-line subject the pattern matches", ":bug:~ fix the thing", 0, "v0.1.1\n"},
		{"a subject with a body the pattern does not reach", ":bug:~ fix the thing\n\nwith a body", 3, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, base := testutil.NewTaggedRepo(t)
			if err := os.WriteFile(filepath.Join(dir, "glyph.toml"), endAnchoredPreset(t), 0o644); err != nil {
				t.Fatalf("write glyph.toml: %v", err)
			}
			testutil.Commit(t, dir, "akira-toriyama", tc.message)
			t.Chdir(dir)
			// What the hook is handed for `git commit -m`: the message plus git's
			// newline, with GIT_EDITOR=: because no editor runs.
			t.Setenv("GIT_EDITOR", ":")
			setStdin(t, tc.message+"\n")
			hook, _, hookErr := runGlyph(t, "lint", "--stdin")
			ci, _, ciErr := runGlyph(t, "lint", "--range", base+"..HEAD")
			bumpCode, bumpOut, bumpErr := runGlyph(t, "bump", "--range", base+"..HEAD")
			if hook != tc.want || ci != tc.want || bumpCode != tc.want {
				t.Fatalf("hook %d, lint --range %d, bump --range %d; want %d at all three\n  hook: %s\n  lint --range: %s\n  bump --range: %s",
					hook, ci, bumpCode, tc.want, hookErr, ciErr, bumpErr)
			}
			if bumpOut != tc.bump {
				t.Errorf("bump --range printed %q, want %q", bumpOut, tc.bump)
			}
		})
	}
}

// endAnchoredPreset is the gemoji preset with its first pattern closed by
// `$`: only a one-line message matches, so text that one side judges and the
// other does not moves the verdict.
func endAnchoredPreset(t *testing.T) []byte {
	t.Helper()
	preset, _ := config.Preset("gemoji")
	anchored := strings.Replace(string(preset), ` .+)'`, ` .+)$'`, 1)
	if anchored == string(preset) {
		t.Fatal("the gemoji preset's first pattern no longer ends in ` .+)'` — re-derive the `$` variant")
	}
	return []byte(anchored)
}

// writeExecutable writes body at path (creating its directory) with the mode a
// hook, an editor or a PATH stub needs; every executable the cli tests write
// goes through it.
func writeExecutable(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil { // #nosec G306 -- git, glyph and the hooks must be able to run it
		t.Fatalf("write %s: %v", path, err)
	}
}

// TestLintMessageClean: a convention-clean message is a silent success — no
// payload, exit 0 (Rule of Silence).
func TestLintMessageClean(t *testing.T) {
	t.Chdir(testutil.NewRepo(t))
	code, stdout, _ := runGlyph(t, "lint", "--message", ":bug:~ fix a crash")
	if code != 0 {
		t.Fatalf("clean lint --message exited %d, want 0", code)
	}
	if stdout != "" {
		t.Fatalf("clean lint --message wrote %q to stdout, want nothing", stdout)
	}
}

// TestLintMessageViolations: a violation exits 3 with a structured stderr
// envelope, keeping stdout pure. The envelope is DECODED, not grepped: its
// keys are the machine API — the lint reusable's jq branches on .error and
// .error.code and prints .error.message (reading .error.details is what
// TestNoWorkflowRebuildsPerFindingAnnotations bans), and a details row is
// {subject, detail}, plus sha only when the finding is a commit.
func TestLintMessageViolations(t *testing.T) {
	t.Chdir(testutil.NewRepo(t))
	code, stdout, stderr := runGlyph(t, "lint", "--message", "Fix a crash without any pattern shape")
	if code != 3 {
		t.Fatalf("lint --message with violations exited %d, want 3", code)
	}
	if stdout != "" {
		t.Fatalf("violations must go to stderr, stdout got %q", stdout)
	}
	env := decodeErrorEnvelope(t, stderr)
	if env.Code != 3 {
		t.Fatalf("envelope code = %d, want 3 (the exit code, restated for jq)", env.Code)
	}
	var details []struct {
		Subject string `json:"subject"`
		Detail  string `json:"detail"`
	}
	if err := json.Unmarshal(env.Details, &details); err != nil {
		t.Fatalf("envelope details are not the violations array: %v\n%s", err, env.Details)
	}
	if len(details) != 1 || !strings.Contains(details[0].Detail, "matches none") {
		t.Fatalf("details = %+v, want one pattern-mismatch finding", details)
	}
	if details[0].Subject != "Fix a crash without any pattern shape" {
		t.Fatalf("finding must carry the subject, got %+v", details[0])
	}
	// A message that is no commit yet anchors to none: the row carries no
	// sha key at all, not an empty one, so a consumer anchoring findings to
	// commits is never handed a commit that does not exist.
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal(env.Details, &rows); err != nil {
		t.Fatalf("decoding the rows: %v", err)
	}
	if _, has := rows[0]["sha"]; has {
		t.Fatalf("a --message finding carries a sha key (%s), want none — the message is no commit", rows[0]["sha"])
	}
}

// TestLintStdin: --stdin reads the message from the input stream (the
// commit-msg hook path), and a message a pattern claims exits 0. Authoring
// mode is TestLintAuthoringPassesUnlandableWithAWarning's.
func TestLintStdin(t *testing.T) {
	t.Chdir(testutil.NewRepo(t))
	setStdin(t, ":construction:= try things\n")
	code, _, stderr := runGlyph(t, "lint", "--stdin")
	if code != 0 {
		t.Fatalf("lint --stdin exited %d, want 0 (the message on the stream is claimed)\nstderr: %s", code, stderr)
	}
}

// TestLintStdinViolation: the stdin path still lints — a violation exits 3.
func TestLintStdinViolation(t *testing.T) {
	t.Chdir(testutil.NewRepo(t))
	setStdin(t, "no gitmoji here\n")
	code, _, stderr := runGlyph(t, "lint", "--stdin")
	if code != 3 {
		t.Fatalf("lint --stdin with a bad message exited %d, want 3", code)
	}
	if !strings.Contains(stderr, "matches none") {
		t.Fatalf("stderr envelope is missing the pattern-mismatch finding:\n%s", stderr)
	}
}

// TestAuthoringRefusalOffersNoAuthorExclusion: --stdin and --message judge a
// message no commit carries yet, under the empty author — an author
// exclude_authors cannot name — so their refusal must not offer to exclude it.
// --range judges the commit's real author and keeps that remedy.
func TestAuthoringRefusalOffersNoAuthorExclusion(t *testing.T) {
	dir, base := testutil.NewTaggedRepo(t)
	const unclaimed = "no gitmoji in this one"
	testutil.Commit(t, dir, "akira-toriyama", unclaimed)
	t.Chdir(dir)
	detail := func(t *testing.T, args ...string) string {
		t.Helper()
		code, _, stderr := runGlyph(t, args...)
		if code != 3 {
			t.Fatalf("glyph %v exited %d, want 3\nstderr: %s", args, code, stderr)
		}
		var details []struct {
			Detail string `json:"detail"`
		}
		// --range annotates each finding above the envelope; the sieve keeps the envelope alone.
		env := decodeErrorEnvelope(t, stderr[strings.Index(stderr, "\n{")+1:])
		if err := json.Unmarshal(env.Details, &details); err != nil || len(details) != 1 {
			t.Fatalf("glyph %v: details %+v (decode: %v), want one finding", args, details, err)
		}
		return details[0].Detail
	}

	setStdin(t, unclaimed+"\n")
	if got := detail(t, "lint", "--stdin"); strings.Contains(got, "exclude the author") {
		t.Errorf("lint --stdin detail %q offers to exclude the author, which no glyph.toml can do for a message judged under none", got)
	}
	if got := detail(t, "lint", "--message", unclaimed); strings.Contains(got, "exclude the author") {
		t.Errorf("lint --message detail %q offers to exclude the author, which no glyph.toml can do for a message judged under none", got)
	}
	if got := detail(t, "lint", "--range", base+"..HEAD"); !strings.Contains(got, ", or exclude the author") {
		t.Errorf("lint --range detail %q dropped the author exclusion, a remedy a history gate can still apply", got)
	}
}

// TestLintModeFlagsAreExclusiveAndRequired: exactly one of --range / --pr /
// --message / --stdin — none or two is a usage error (exit 2).
func TestLintModeFlagsAreExclusiveAndRequired(t *testing.T) {
	if code, _, _ := runGlyph(t, "lint"); code != 2 {
		t.Fatalf("lint with no mode exited %d, want 2", code)
	}
	if code, _, _ := runGlyph(t, "lint", "--message", ":bug:~ x", "--stdin"); code != 2 {
		t.Fatalf("lint with two modes exited %d, want 2", code)
	}
	if code, _, _ := runGlyph(t, "lint", "--pr", "7", "--range", "a..b"); code != 2 {
		t.Fatalf("lint with --pr and --range exited %d, want 2", code)
	}
	// The bad-invocation classes bump's --pr already refuses, refused here the
	// same way: a non-positive number (what a workflow yields from a null PR
	// number) is usage — the gate code 3 belongs to convention violations, and
	// no request may go out for input no retry can fix.
	if code, _, stderr := runGlyph(t, "lint", "--pr", "0"); code != 2 || !strings.Contains(stderr, "--pr 0 is not a pull-request number") {
		t.Fatalf("lint --pr 0 exited %d, want 2 refusing the number itself\nstderr: %s", code, stderr)
	}
}

// TestLintRunsFromOptionsWithoutCobra: lintRun is a function of its options —
// no command built, no flag parsed — so the range and message modes reach
// their arms as fields, not as package state a cobra run has to set first,
// and the zero mode, none given, is usage.
func TestLintRunsFromOptionsWithoutCobra(t *testing.T) {
	dir, base := testutil.NewTaggedRepo(t)
	testutil.Commit(t, dir, "akira-toriyama", ":sparkles:^ add a menu")
	t.Chdir(dir)
	stdout, stderr, restore := captureOut()
	defer restore()
	ctx := context.Background()

	if err := lintRun(ctx, lintOptions{mode: lintByRange, rng: base + "..HEAD"}); err != nil || stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("lintRun --range from options: %v, stdout %q, stderr %q — want a silent pass", err, stdout.String(), stderr.String())
	}
	if err := lintRun(ctx, lintOptions{mode: lintByMessage, message: ":bug:~ fix a crash"}); err != nil || stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("lintRun --message from options on a conforming message: %v, stdout %q, stderr %q — want a silent pass", err, stdout.String(), stderr.String())
	}
	err := lintRun(ctx, lintOptions{mode: lintByMessage, message: "no gitmoji here"})
	if got := core.ExitCode(err); got != int(core.CodeLint) {
		t.Fatalf("lintRun --message from options on a violating message: exit %d (%v), want %d", got, err, core.CodeLint)
	}
	if err := lintRun(ctx, lintOptions{}); core.ExitCode(err) != int(core.CodeUsage) {
		t.Fatalf("lintRun with no mode: exit %d (%v), want %d (usage)", core.ExitCode(err), err, core.CodeUsage)
	}
}

// pullPath names the single-pull endpoint for the akira-toriyama/glyph
// repository the tests query, the way pullCommitsPath names the listing.
func pullPath(number int) string {
	return fmt.Sprintf("/repos/akira-toriyama/glyph/pulls/%d", number)
}

// apiOnePullBody renders GET pulls/{n} with only what the title lint reads.
func apiOnePullBody(title, login string) string {
	m, _ := json.Marshal(title)
	return fmt.Sprintf(`{"number":7,"title":%s,"user":{"login":%q}}`, m, login)
}

// twoCommitListing is GET pulls/{n}/commits for a pull whose title is the merge
// candidate: two commits besides merge commits.
func twoCommitListing() string {
	return "[" + apiCommit("a1", "akira-toriyama", ":bug:~ fix a") + "," + apiCommit("a2", "akira-toriyama", ":bug:~ fix b") + "]"
}

// TestLintPRTitle is the squash-title gate working end to end, on a pull whose
// title is the merge candidate (two commits besides merge commits, which is
// when COMMIT_OR_PR_TITLE lands the title): a title in the grammar passes
// silently; a title outside it exits 3, is annotated by the binary itself (the
// producer contract of t-sws7), and still ends in one sievable envelope. Such
// a title lands as the squash subject, which the release walk's fallback reads
// as a silent none. With exactly one commit besides merge commits the title
// never lands — one commit, or one commit plus a merge from the base
// (measured 2026-11-24 on a since-deleted harness, where such a pull landed
// the commit's subject while REST .commits said 2) — so it gets a notice and
// no verdict; every other count, none included, is judged.
func TestLintPRTitle(t *testing.T) {
	t.Chdir(testutil.NewRepo(t))
	t.Run("clean title", func(t *testing.T) {
		srv := walkServer(t, map[string]string{
			pullPath(7):        apiOnePullBody(":bug:(lint)~ fix a crash", "akira-toriyama"),
			pullCommitsPath(7): twoCommitListing(),
		})
		usePR(t, srv)
		code, stdout, stderr := runGlyph(t, "lint", "--pr", "7")
		if code != 0 {
			t.Fatalf("lint --pr with a clean title exited %d, want 0\nstderr: %s", code, stderr)
		}
		if stdout != "" || stderr != "" {
			t.Fatalf("a clean title must be silent, got stdout %q stderr %q", stdout, stderr)
		}
	})

	t.Run("unmatched title", func(t *testing.T) {
		srv := walkServer(t, map[string]string{
			pullPath(7):        apiOnePullBody("add a menu without a gitmoji", "akira-toriyama"),
			pullCommitsPath(7): twoCommitListing(),
		})
		usePR(t, srv)
		code, stdout, stderr := runGlyph(t, "lint", "--pr", "7")
		if code != 3 {
			t.Fatalf("lint --pr with an unmatched title exited %d, want 3\nstderr: %s", code, stderr)
		}
		if stdout != "" {
			t.Fatalf("violations must go to stderr, stdout got %q", stdout)
		}
		if !strings.Contains(stderr, "::error::glyph: ") || !strings.Contains(stderr, "matches none") {
			t.Fatalf("the finding must arrive as the binary's own ::error:: annotation:\n%s", stderr)
		}
		env := decodeErrorEnvelope(t, stderr[strings.Index(stderr, "{"):])
		if env.Code != 3 {
			t.Errorf("envelope carries code %d, want 3", env.Code)
		}
		if !strings.Contains(env.Message, "holds 2 commits besides merge commits") {
			t.Errorf("the finding must say why the title lands, got %q", env.Message)
		}
	})

	// The count rows: only exactly one commit besides merge commits is measured
	// to land its own subject (two pulls, measured 2026-11-24 on a since-deleted
	// harness), so only that count skips the title; none is unmeasured and
	// judged like two.
	commit := apiCommit("a1", "akira-toriyama", ":bug:~ fix a")
	merge := apiMergeCommit("m1", "Merge branch 'main' into topic")
	for _, row := range []struct {
		name, listing string
		judged, zero  bool
		// why is what a judged row's refusal must say; at zero nothing measured
		// what a squash lands, so it names the reason and claims no landing.
		why string
	}{
		{"no commit (an empty listing)", "[]", true, true, "this pull holds none, so the title is judged"},
		{"merge commits only", "[" + merge + "]", true, true, "this pull holds none, so the title is judged"},
		{"one commit", "[" + commit + "]", false, false, ""},
		{"one commit and a merge from the base", "[" + commit + "," + merge + "]", false, false, ""},
		{"two commits", twoCommitListing(), true, false, "holds 2 commits besides merge commits, so a squash merge records this title as the landed commit's subject"},
	} {
		t.Run(row.name, func(t *testing.T) {
			srv := walkServer(t, map[string]string{
				pullPath(7):        apiOnePullBody("add a menu without a gitmoji", "akira-toriyama"),
				pullCommitsPath(7): row.listing,
			})
			usePR(t, srv)
			code, stdout, stderr := runGlyph(t, "lint", "--pr", "7")
			if stdout != "" {
				t.Fatalf("lint --pr wrote stdout %q, want none", stdout)
			}
			if row.judged {
				if code != 3 || !strings.Contains(stderr, "::error::glyph: ") || strings.Contains(stderr, "::notice::") {
					t.Fatalf("lint --pr = %d, want 3 with the title judged and no notice — only exactly one commit "+
						"besides merge commits is measured to land its own subject\nstderr: %s", code, stderr)
				}
				env := decodeErrorEnvelope(t, stderr[strings.Index(stderr, "{"):])
				if !strings.Contains(env.Message, row.why) {
					t.Errorf("the refusal must say %q, got %q", row.why, env.Message)
				}
				if row.zero && strings.Contains(env.Message, "records this title") {
					t.Errorf("at zero nothing measured what a squash lands, so the refusal claims no landing, got %q", env.Message)
				}
				return
			}
			if code != 0 {
				t.Fatalf("lint --pr on a pull whose title never lands = %d, want 0 — the squash lands "+
					"the commit's subject, which the range judged\nstderr: %s", code, stderr)
			}
			if !strings.Contains(stderr, "::notice::glyph: ") || !strings.Contains(stderr, "title not judged: the pull holds one commit besides merge commits") || strings.Contains(stderr, "::error::") {
				t.Fatalf("want one notice that the title is not judged and no finding, got:\n%s", stderr)
			}
		})
	}

	// A listing at github.PullCommitsCap may be truncated, so one commit besides
	// merge commits in it does not establish the exemption: the title is judged
	// whatever the listing counts, and a refusal names the cap, not a count.
	capped := make([]string, github.PullCommitsCap)
	capped[0] = commit
	for i := 1; i < len(capped); i++ {
		capped[i] = apiMergeCommit(fmt.Sprintf("m%03d", i), "Merge branch 'main' into topic")
	}
	cappedListing := "[" + strings.Join(capped, ",") + "]"
	t.Run("capped listing of one commit and merge commits, bad title", func(t *testing.T) {
		srv := walkServer(t, map[string]string{
			pullPath(7):        apiOnePullBody("add a menu without a gitmoji", "akira-toriyama"),
			pullCommitsPath(7): cappedListing,
		})
		usePR(t, srv)
		code, stdout, stderr := runGlyph(t, "lint", "--pr", "7")
		if code != 3 || stdout != "" || !strings.Contains(stderr, "::error::glyph: ") || strings.Contains(stderr, "::notice::") {
			t.Fatalf("lint --pr on a capped listing = %d, want 3 with the title judged and no notice — a truncated listing "+
				"cannot establish exactly one commit besides merge commits\nstdout: %s\nstderr: %s", code, stdout, stderr)
		}
		env := decodeErrorEnvelope(t, stderr[strings.Index(stderr, "{"):])
		if want := fmt.Sprintf("returned the maximum %d commits", github.PullCommitsCap); !strings.Contains(env.Message, want) {
			t.Errorf("the refusal must name the cap (%q), got %q", want, env.Message)
		}
		if strings.Contains(env.Message, "holds") || strings.Contains(env.Message, "records this title") {
			t.Errorf("a capped listing's count is not known, so the refusal claims no count and no landing, got %q", env.Message)
		}
	})
	t.Run("capped listing of one commit and merge commits, good title", func(t *testing.T) {
		srv := walkServer(t, map[string]string{
			pullPath(7):        apiOnePullBody(":bug:(lint)~ fix a crash", "akira-toriyama"),
			pullCommitsPath(7): cappedListing,
		})
		usePR(t, srv)
		code, stdout, stderr := runGlyph(t, "lint", "--pr", "7")
		if code != 0 || stdout != "" || stderr != "" {
			t.Fatalf("lint --pr with a good title on a capped listing = %d, stdout %q, stderr %q — want a silent 0: "+
				"the title is judged, and it passes", code, stdout, stderr)
		}
	})
}

// TestLintPRTitleExcludesBots pins the exclusion side: the squash attributes
// the landed commit to the pull's AUTHOR, so a bot's title is excluded exactly
// as a bot's commit is. Without this, every dependabot pull — a daily,
// fleet-wide event whose titles are not glyph's grammar and not the bot's to
// change — would red the gate, and lint.yml forwards the code verbatim.
func TestLintPRTitleExcludesBots(t *testing.T) {
	srv := walkServer(t, map[string]string{pullPath(9): apiOnePullBody("build(deps): bump the actions group", "dependabot[bot]")})
	usePR(t, srv)
	t.Chdir(testutil.NewRepo(t))
	code, stdout, stderr := runGlyph(t, "lint", "--pr", "9")
	if code != 0 {
		t.Fatalf("lint --pr on a bot's pull exited %d, want 0\nstderr: %s", code, stderr)
	}
	if stdout != "" || stderr != "" {
		t.Fatalf("an excluded title must be silent, got stdout %q stderr %q", stdout, stderr)
	}
}

// TestLintRange: over a PR-shaped range excluded commits (bots) pass rather
// than fail, a WIP commit carrying a sigil is the author's call, and each
// violation carries its commit SHA. git's three autosquash subjects are
// violations, not artifacts to skip: autosquash REPLACES an amend!'s target
// message with its body, so skipping it folded the sigil the rewrite discards
// (t-t84a); and a fixup! is safe to skip only once autosquash has folded it
// into its target — skipped before that, its files move no line, and one
// autosquash cannot fold ships as a silent none (t-mfny).
func TestLintRange(t *testing.T) {
	dir, base := testutil.NewTaggedRepo(t)
	testutil.Commit(t, dir, "akira-toriyama", ":bug:~ fix a crash")
	testutil.Commit(t, dir, "dependabot[bot]", "build(deps): bump a dep")    // bot: skipped
	testutil.Commit(t, dir, "akira-toriyama", "fixup! :bug:~ fix a crash")   // --fixup, unsquashed: violation
	testutil.Commit(t, dir, "akira-toriyama", "amend! :bug:~ fix a crash")   // --fixup=amend:/reword:, unsquashed: violation
	testutil.Commit(t, dir, "akira-toriyama", ":construction:= try an idea") // WIP with a sigil: the author's call, clean
	testutil.Commit(t, dir, "akira-toriyama", "no gitmoji in this one")      // unmatched: violation
	t.Chdir(dir)

	code, stdout, stderr := runGlyph(t, "lint", "--range", base+"..HEAD")
	if code != 3 {
		t.Fatalf("lint --range exited %d, want 3\nstderr: %s", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("violations must go to stderr, stdout got %q", stdout)
	}
	if !strings.Contains(stderr, "matches none") {
		t.Fatalf("stderr envelope is missing the pattern-mismatch finding:\n%s", stderr)
	}
	if strings.Contains(stderr, "construction") {
		t.Fatalf("a WIP commit carrying a sigil is the author's call, not a violation:\n%s", stderr)
	}
	if strings.Contains(stderr, "build(deps)") {
		t.Fatalf("bot commit leaked into the violations:\n%s", stderr)
	}
	if !strings.Contains(stderr, "amend!") {
		t.Fatalf("an unsquashed amend! carries a replacement message the range cannot read; the preset must refuse it, not skip it:\n%s", stderr)
	}
	if !strings.Contains(stderr, "fixup!") {
		t.Fatalf("an unsquashed fixup! has not been folded into its target yet; the preset must refuse it, not skip it:\n%s", stderr)
	}
	if !strings.Contains(stderr, `"sha"`) {
		t.Fatalf("range violations must carry commit SHAs:\n%s", stderr)
	}
}

// TestLintRangeJudgesAnAuthorNameHoldingTheUnitSeparator is the gate half of
// gitsource's record framing: an author a pull request's contributor names
// `dependabot[bot]<US>x` is NOT dependabot[bot], so the commit is judged — exit
// 3 for a message no pattern claims. The rows are gitsource's, and a framing by
// that byte leaves every one unjudged (measured 2026-11-09). Split per record,
// as t-esm5 found it, the tail after the separator is read as the parents: the
// empty field and the 40-hex tail pass the record check as dependabot[bot] and
// are excluded at exit 0, and the ordinary tail fails it at 4. Split wherever
// it falls (the mutation row's patch), every row fails the read at 4 on the
// field count. The installed pre-push hook lets 4 through. The real bot stays
// excluded: the control that the exclusion itself still works.
func TestLintRangeJudgesAnAuthorNameHoldingTheUnitSeparator(t *testing.T) {
	for label, name := range map[string]string{
		"an ordinary tail":      "dependabot[bot]\x1fx",
		"an empty field":        "dependabot[bot]\x1f\x1fx",
		"a parents-shaped tail": "dependabot[bot]\x1f0123456789abcdef0123456789abcdef01234567",
	} {
		t.Run(label, func(t *testing.T) {
			dir, base := testutil.NewTaggedRepo(t)
			testutil.CommitFrom(t, dir, name, "t@example.invalid", "garbage message")
			t.Chdir(dir)
			if code, _, stderr := runGlyph(t, "lint", "--range", base+"..HEAD"); code != 3 {
				t.Fatalf("lint --range exited %d, want 3 — the commit was not judged under the author git holds\nstderr: %s", code, stderr)
			}
		})
	}
	t.Run("the real bot is still excluded", func(t *testing.T) {
		dir, base := testutil.NewTaggedRepo(t)
		testutil.CommitFrom(t, dir, "dependabot[bot]", "t@example.invalid", "garbage message")
		t.Chdir(dir)
		if code, _, stderr := runGlyph(t, "lint", "--range", base+"..HEAD"); code != 0 {
			t.Fatalf("lint --range exited %d, want 0 for an excluded author\nstderr: %s", code, stderr)
		}
	})
}

// TestHistoryGatesJudgeSignedCommitsUnderShowSignature is the gates half of
// gitsource's read under log.showSignature: git prints each signature's verdict
// ahead of the commit's record, and read with that text in it the record check
// fails every history gate at 4 for a developer who signs (lint --range 3 → 4,
// bump --range v0.0.1 → 4, notes --range 0 → 4, the pre-push hook 3 → 4 —
// which the installed hook waves through, so the push gate stops judging).
// Each gate must answer exactly as it does for the same commits unsigned.
func TestHistoryGatesJudgeSignedCommitsUnderShowSignature(t *testing.T) {
	work, _ := testClone(t)
	testutil.SignCommits(t, work)
	testutil.Git(t, work, "akira-toriyama", "config", "log.showSignature", "true")
	testutil.Git(t, work, "akira-toriyama", "tag", "v0.1.0")
	base := rev(t, work, "HEAD")
	testutil.Commit(t, work, "akira-toriyama", ":bug:~ fix a crash")
	clean := rev(t, work, "HEAD")
	testutil.Commit(t, work, "akira-toriyama", "no gitmoji in this one")
	head := rev(t, work, "HEAD")
	if raw := testutil.Git(t, work, "akira-toriyama", "log", "-1", "--format=%H"); strings.HasPrefix(raw, head) {
		t.Fatalf("git printed no signature verdict ahead of the record under log.showSignature (%q) — the fixture no longer signs, and this test guards nothing", raw)
	}
	t.Chdir(work)

	for _, tc := range []struct {
		args   []string
		want   int
		stdout string
	}{
		{[]string{"lint", "--range", base + ".." + clean}, 0, ""},
		{[]string{"lint", "--range", base + "..HEAD"}, 3, ""},
		{[]string{"bump", "--range", base + ".." + clean}, 0, "v0.1.1\n"},
		{[]string{"notes", "--range", base + ".." + clean}, 0, ""},
	} {
		code, stdout, stderr := runGlyph(t, tc.args...)
		if code != tc.want || (tc.stdout != "" && stdout != tc.stdout) {
			t.Errorf("%v exited %d with %q, want %d with %q\nstderr: %s", tc.args, code, stdout, tc.want, tc.stdout, stderr)
		}
	}
	setStdin(t, "refs/heads/main "+head+" refs/heads/main "+rev(t, work, "origin/main")+"\n")
	if code, _, stderr := runGlyph(t, "hook", "pre-push", "origin", "ignored"); code != 3 {
		t.Errorf("pre-push of a violation to the default branch exited %d, want 3 — the installed hook lets every other code through\nstderr: %s", code, stderr)
	}
}

// TestHistoryGatesReadThroughLogOutputEncoding is the gates half of gitsource's
// read under i18n.logOutputEncoding, which re-encodes what `git log` prints.
// Read without naming its encoding, under UTF-16 every gate here answers 4 —
// the pre-push hook too, which the installed hook waves through, so the push
// gate stops judging — and under ISO-8859-1 notes writes the subject's Latin-1
// bytes into the release body. Each gate must answer as it does with the
// setting absent.
func TestHistoryGatesReadThroughLogOutputEncoding(t *testing.T) {
	const subject = ":bug:~ fix the café crash"
	for _, enc := range []string{"UTF-16", "ISO-8859-1"} {
		t.Run(enc, func(t *testing.T) {
			work, _ := testClone(t)
			testutil.Git(t, work, "akira-toriyama", "tag", "v0.1.0")
			base := rev(t, work, "HEAD")
			testutil.Commit(t, work, "akira-toriyama", subject)
			clean := rev(t, work, "HEAD")
			testutil.Commit(t, work, "akira-toriyama", "no gitmoji in this one")
			head := rev(t, work, "HEAD")
			testutil.Git(t, work, "akira-toriyama", "config", "i18n.logOutputEncoding", enc)
			if raw := testutil.Git(t, work, "akira-toriyama", "log", "-1", "--format=%s", clean); raw == subject {
				t.Fatalf("git printed the subject in UTF-8 under i18n.logOutputEncoding=%s — git no longer re-encodes there, and this test guards nothing", enc)
			}
			t.Chdir(work)

			for _, tc := range []struct {
				args   []string
				want   int
				stdout string
			}{
				{[]string{"lint", "--range", base + ".." + clean}, 0, ""},
				{[]string{"lint", "--range", base + "..HEAD"}, 3, ""},
				{[]string{"bump", "--range", base + ".." + clean}, 0, "v0.1.1\n"},
				{[]string{"notes", "--range", base + ".." + clean}, 0, "fix the café crash"},
			} {
				code, stdout, stderr := runGlyph(t, tc.args...)
				if code != tc.want || !strings.Contains(stdout, tc.stdout) {
					t.Errorf("%v exited %d with %q, want %d with %q in it\nstderr: %s", tc.args, code, stdout, tc.want, tc.stdout, stderr)
				}
			}
			setStdin(t, "refs/heads/main "+head+" refs/heads/main "+rev(t, work, "origin/main")+"\n")
			if code, _, stderr := runGlyph(t, "hook", "pre-push", "origin", "ignored"); code != 3 {
				t.Errorf("pre-push of a violation to the default branch exited %d, want 3 — the installed hook lets every other code through\nstderr: %s", code, stderr)
			}
		})
	}
}

// TestLintRangeAnnotatesEachFinding pins the producer half of the annotation
// contract lint.yml leans on: one `::error::` per finding, written by the
// binary that computed it, every one of them before the envelope so the
// fleet's sieve still recovers pure JSON. lint.yml replays the diagnostic
// stream verbatim and frames only the summary (DESIGN §5, "The binary that
// computed a finding renders it; a consumer replays the stream"), so if glyph
// stops writing these lines, nobody writes them, and the per-commit pointers
// a reviewer acts on vanish with no red anywhere (mutation row
// lint-findings-lose-their-annotations).
func TestLintRangeAnnotatesEachFinding(t *testing.T) {
	dir, base := testutil.NewTaggedRepo(t)
	testutil.Commit(t, dir, "akira-toriyama", "first without any pattern shape")
	testutil.Commit(t, dir, "akira-toriyama", "no gitmoji in this one")
	t.Chdir(dir)
	firstSHA := testutil.Git(t, dir, "akira-toriyama", "rev-parse", "HEAD~1")[:7]
	secondSHA := testutil.Git(t, dir, "akira-toriyama", "rev-parse", "HEAD")[:7]

	code, _, stderr := runGlyph(t, "lint", "--range", base+"..HEAD")
	if code != 3 {
		t.Fatalf("lint --range exited %d, want 3\nstderr: %s", code, stderr)
	}

	lines := strings.Split(strings.TrimRight(stderr, "\n"), "\n")
	cut := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "{") {
			cut = i
			break
		}
	}
	if cut < 0 {
		t.Fatalf("no line opens the envelope, so `sed -n '/^[{]/,$p'` recovers nothing:\n%s", stderr)
	}

	var annotations []string
	for _, l := range lines[:cut] {
		if strings.HasPrefix(l, "::error::glyph: ") {
			annotations = append(annotations, l)
		}
	}
	if len(annotations) != 2 {
		t.Fatalf("want one ::error:: annotation per finding (2), got %d — lint.yml no longer "+
			"rebuilds these, so what the binary does not write, no reviewer sees:\n%s",
			len(annotations), stderr)
	}
	for _, want := range []struct{ sha, detail string }{
		{firstSHA, "matches none"},
		{secondSHA, "matches none"},
	} {
		anchored := false
		for _, a := range annotations {
			if strings.Contains(a, want.sha) && strings.Contains(a, want.detail) {
				anchored = true
				break
			}
		}
		if !anchored {
			t.Errorf("no annotation anchors the %q finding to commit %s — a finding without its commit "+
				"cannot be acted on:\n%s", want.detail, want.sha, stderr)
		}
	}

	// The machine half must survive the human half: everything from the first
	// `{`-opening line is still one decodable envelope carrying the same two
	// findings, or the fleet's `jq -e '.error.code == 3'` branch breaks.
	env := decodeErrorEnvelope(t, strings.Join(lines[cut:], "\n"))
	if env.Code != 3 {
		t.Errorf("sieved envelope carries code %d, want 3", env.Code)
	}
	var details []json.RawMessage
	if err := json.Unmarshal(env.Details, &details); err != nil || len(details) != 2 {
		t.Errorf("sieved envelope's details did not survive the annotations (decode: %v, count %d, want 2):\n%s",
			err, len(details), stderr)
	}
}

// TestLintRangeClean: a range of clean and skipped commits is a silent 0.
func TestLintRangeClean(t *testing.T) {
	dir, base := testutil.NewTaggedRepo(t)
	testutil.Commit(t, dir, "akira-toriyama", ":bug:~ fix a crash")
	testutil.Commit(t, dir, "dependabot[bot]", "build(deps): bump a dep")
	testutil.Commit(t, dir, "akira-toriyama", ":sparkles:(ui)^ add a menu\n\nBody.\n\n---（和訳）\nメニュー。")
	t.Chdir(dir)

	code, stdout, stderr := runGlyph(t, "lint", "--range", base+"..HEAD")
	if code != 0 {
		t.Fatalf("clean lint --range exited %d, want 0\nstderr: %s", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("clean lint --range wrote %q to stdout, want nothing", stdout)
	}
	// The positive control for TestLintRangeJudgingNothingSaysSo: this range
	// DID judge commits, so the nothing-linted annotation must not fire. A
	// warning that cries on every clean run is one a fleet learns to ignore,
	// which costs exactly what it was added to buy.
	if stderr != "" {
		t.Fatalf("a range that judged commits must stay silent, stderr got:\n%s", stderr)
	}
}

// TestLintRangeJudgingNothingSaysSo pins the one verdict the exit-code contract
// cannot express. `0` means "every commit I checked conforms"; over a range that
// checked none, that is vacuously true and reads to the caller exactly like a
// clean pass. lint.yml guards one cause of it in YAML, on the caller's side of
// the pin; the local invocation CLAUDE.md prescribes before pushing has no guard
// at all.
//
// Both causes are asserted and each must name itself, because they call for
// different fixes: an empty range is the caller's range to correct (a stale or
// unfetched base collapses to one), while an all-excluded range is glyph working
// exactly as designed. The exit code is pinned to 0 on both — an all-bot range
// is a daily fleet event and lint.yml forwards glyph's code verbatim, so a
// non-zero here would red every repository's gate on a healthy push.
func TestLintRangeJudgingNothingSaysSo(t *testing.T) {
	dir, base := testutil.NewTaggedRepo(t)
	testutil.Commit(t, dir, "dependabot[bot]", "build(deps): bump a dep")
	t.Chdir(dir)

	t.Run("empty range", func(t *testing.T) {
		code, stdout, stderr := runGlyph(t, "lint", "--range", "HEAD..HEAD")
		if code != 0 {
			t.Fatalf("an empty range exited %d, want 0\nstderr: %s", code, stderr)
		}
		if stdout != "" {
			t.Fatalf("an empty range wrote %q to stdout, want nothing", stdout)
		}
		if !strings.Contains(stderr, "::warning::") || !strings.Contains(stderr, "nothing linted") {
			t.Fatalf("a range that judged nothing must say so:\n%s", stderr)
		}
		if !strings.Contains(stderr, "holds no commits") {
			t.Fatalf("the empty-range cause must name itself — the caller's range is what needs fixing:\n%s", stderr)
		}
	})

	t.Run("every commit excluded", func(t *testing.T) {
		code, stdout, stderr := runGlyph(t, "lint", "--range", base+"..HEAD")
		if code != 0 {
			t.Fatalf("an all-excluded range exited %d, want 0\nstderr: %s", code, stderr)
		}
		if stdout != "" {
			t.Fatalf("an all-excluded range wrote %q to stdout, want nothing", stdout)
		}
		if !strings.Contains(stderr, "nothing linted") || !strings.Contains(stderr, "excluded from the convention") {
			t.Fatalf("an all-excluded range must say so, and say which cause it was:\n%s", stderr)
		}
		if !strings.Contains(stderr, "all 1 commit(s)") {
			t.Fatalf("the annotation must carry how many commits were passed over:\n%s", stderr)
		}
	})
}

// TestLintRangeUsageGuards: an empty or option-shaped --range is caught as
// usage (exit 2) before git ever runs.
func TestLintRangeUsageGuards(t *testing.T) {
	if code, _, _ := runGlyph(t, "lint", "--range", ""); code != 2 {
		t.Fatalf("lint --range '' exited %d, want 2", code)
	}
	if code, _, _ := runGlyph(t, "lint", "--range", "--all"); code != 2 {
		t.Fatalf("lint --range --all exited %d, want 2", code)
	}
}

// warnedPattern is a pattern in the shape the warn key exists for — legal
// but undesirable: a work-in-progress commit is claimed and folds none, and
// the file's author says why that is worth a word. It sits below the strict
// pattern, so a :construction: subject carrying a sigil still reads its sigil
// and only the sigil-less one is warned.
const warnedPattern = `
[[patterns]]
pattern = '^(?P<subject>:construction:(\((?P<scope>[a-z0-9-]+)\))? .+)'
semver_sigil = '='
warn = 'work in progress: folds as none — squash or reword it before the release walk reads it'
`

// useWarnedPatternConfig swaps the fixture repo's glyph.toml for the gemoji
// preset plus warnedPattern, spliced above [note] the way a repository adds
// a pattern of its own.
func useWarnedPatternConfig(t *testing.T, dir string) {
	t.Helper()
	preset, ok := config.Preset("gemoji")
	if !ok {
		t.Fatalf("gemoji preset missing")
	}
	i := bytes.Index(preset, []byte("\n[note]\n"))
	if i < 0 {
		t.Fatalf("gemoji preset carries no [note] table to splice above")
	}
	var data bytes.Buffer
	data.Write(preset[:i])
	data.WriteString(warnedPattern)
	data.Write(preset[i:])
	if err := os.WriteFile(filepath.Join(dir, "glyph.toml"), data.Bytes(), 0o644); err != nil {
		t.Fatalf("write glyph.toml: %v", err)
	}
}

// TestLintRangeWarnsOnAWarnedPatternAndStaysGreen pins a warned pattern's
// lint verdict end to end: the commit it claims is CLEAN (exit 0 — a warn
// changes no verdict) and LOUD (one ::warning:: naming the commit and the
// message the file's author wrote). Green-and-silent is the state this exists
// to keep from coming back: a forgotten sigil passing every gate with nothing
// said (the v1-acceptance window, DESIGN §2).
func TestLintRangeWarnsOnAWarnedPatternAndStaysGreen(t *testing.T) {
	dir, base := testutil.NewTaggedRepo(t)
	useWarnedPatternConfig(t, dir)
	testutil.Commit(t, dir, "akira-toriyama", ":construction:(x) try the thing")
	testutil.Commit(t, dir, "akira-toriyama", ":bug:~ a strict fix")
	t.Chdir(dir)

	code, _, stderr := runGlyph(t, "lint", "--range", base+"..HEAD")
	if code != 0 {
		t.Fatalf("lint --range exited %d, want 0 — a warn changes no verdict\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "::warning::") || !strings.Contains(stderr, "work in progress") {
		t.Fatalf("the warned commit must annotate:\n%s", stderr)
	}
	if strings.Count(stderr, "work in progress") != 1 {
		t.Fatalf("exactly the warned commit annotates, not the strict one:\n%s", stderr)
	}
}

// TestLintStdinWarnsOnAnUnknownCommitCleanup: lint --help promises that
// --stdin says so when commit.cleanup names a mode git does not know, and
// lints the message under default. The warning is the only trace of a hook
// judging under a mode the author did not configure — git refuses the value
// for a plain commit, but a `--cleanup=` override on the command line gets
// past it and the hook runs (cmd_lint.go) — so its absence is a verdict with
// no explanation. The verdict stays 0: the hook forwards the gate code alone,
// and refusing here would leave exactly those commits unlinted.
func TestLintStdinWarnsOnAnUnknownCommitCleanup(t *testing.T) {
	dir := testutil.NewRepo(t)
	testutil.Git(t, dir, "akira-toriyama", "config", "commit.cleanup", "bogus")
	t.Chdir(dir)
	setStdin(t, ":bug:~ fix the thing\n")

	code, stdout, stderr := runGlyph(t, "lint", "--stdin")
	if code != int(core.CodeOK) || stdout != "" {
		t.Fatalf("lint --stdin exited %d with stdout %q, want 0 and nothing: an unknown mode is a warning, never a refusal\nstderr: %s", code, stdout, stderr)
	}
	const want = `::warning::glyph: commit.cleanup="bogus" is not a mode git knows; linting this message as if it were 'default'`
	if !strings.Contains(stderr, want) {
		t.Fatalf("stderr lacks the warning lint --help promises:\n want %q\n got  %q", want, stderr)
	}
}

// TestLintStdinWarnsOnAWarnedPattern is the authoring half of the same pin:
// the hook path surfaces the warning at commit time, where acting on it
// costs one edit instead of a rebase.
func TestLintStdinWarnsOnAWarnedPattern(t *testing.T) {
	dir, _ := testutil.NewTaggedRepo(t)
	useWarnedPatternConfig(t, dir)
	t.Chdir(dir)
	setStdin(t, ":construction:(x) try the thing\n")

	code, _, stderr := runGlyph(t, "lint", "--stdin")
	if code != 0 {
		t.Fatalf("lint --stdin exited %d, want 0\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "work in progress") {
		t.Fatalf("the authoring path must surface the warning:\n%s", stderr)
	}
}
