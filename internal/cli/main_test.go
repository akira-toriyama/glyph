package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestMain keeps every test off the real API. GITHUB_REPOSITORY and
// GITHUB_API_URL are ambient on an Actions runner, GITHUB_TOKEN and GH_TOKEN
// wherever a workflow or a shell exports them: the repository and both tokens
// are blanked, and GITHUB_API_URL points at a closed loopback port rather than
// going blank — blank means api.github.com, and a blank GITHUB_REPOSITORY
// falls back to the clone's origin, which in glyph's own checkout is on
// github.com. So a test that forgot usePR is refused at usage before any
// request (the origin is on github.com, the API host 127.0.0.1 — originRepo's
// host gate), and one that names the repository but forgets the server fails
// at a refused connection, after the client's retries (about 21s) — never at
// api.github.com (both measured). That host gate, and "--repo owner/name is
// required" in a fixture with no origin, answer 2 as well, so a usage test
// whose run would go on to resolve a repository were its refusal to regress
// asserts the refusal's text, never the code alone. Tests that need the
// variables set them per-test with t.Setenv, `""` included for the
// public-host default.
// GIT_EDITOR joins them for the same reason from the other side: `lint --stdin`
// reads it to tell an edited message from a `-m` one, and a developer whose
// shell exports GIT_EDITOR would otherwise run a different code path than CI.
// The personal git config is held out for the same reason: `lint --stdin` runs
// `git config` IN this process for commit.cleanup and commit.verbose, and a
// ~/.gitconfig commit.cleanup=strip failed TestHookVerdictMatchesWhatGitRecords
// (measured) — its commits pinned the config, its in-process hook side did not.
// The run-context pair (actionsEnv: GITHUB_REF, GITHUB_EVENT_PATH) is the
// sharpest case of all, and it is ranged over rather than re-typed here: glyph
// runs its own `go test` on an Actions runner, where GITHUB_REF is
// refs/pull/N/merge and GITHUB_EVENT_PATH points at a real payload, so an
// unblanked one arms checkReleaseRef and every writing release test judges
// differently in CI than on a laptop. Sharing the slice means a third
// run-context variable joins this list by construction.
func TestMain(m *testing.M) {
	for _, k := range append([]string{"GITHUB_REPOSITORY", "GITHUB_TOKEN", "GH_TOKEN", "GIT_EDITOR"}, actionsEnv...) {
		os.Unsetenv(k)
	}
	os.Setenv("GITHUB_API_URL", "http://127.0.0.1:1")
	for _, k := range []string{"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM"} {
		os.Setenv(k, os.DevNull)
	}
	code := m.Run()
	removeGlyphBinary()
	os.Exit(code)
}

// errEnvelope is the decoded machine error envelope glyph prints to stderr on
// a non-zero exit: {"error":{"code","message"[,"details"]}}. Details stays raw
// so each caller decodes its own detail shape.
type errEnvelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Details json.RawMessage `json:"details"`
}

// decodeErrorEnvelope decodes the stderr envelope — the machine API scripts
// and agents branch on — so tests pin its keys and numeric code instead of
// grepping substrings (a renamed key would pass every substring assertion).
// It expects stderr to be exactly the envelope: no ::warning:: or ::error::
// line before it. That is every error of a command outside the verdict four,
// and an error a verdict command raises outside RunE; an error a verdict
// command's RunE returns is read with decodeAnnotatedEnvelope.
func decodeErrorEnvelope(t *testing.T, stderr string) errEnvelope {
	t.Helper()
	var env struct {
		Error *errEnvelope `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &env); err != nil || env.Error == nil {
		t.Fatalf("stderr is not the {\"error\":{...}} envelope (decode: %v):\n%s", err, stderr)
	}
	return *env.Error
}

// decodeAnnotatedEnvelope decodes the envelope of an error a verdict
// command's RunE returned at exit 2 or 4. It expects stderr to be exactly the
// one ::error:: line annotateError writes, carrying the envelope's message,
// and then the envelope: a missing line fails it, and so does a second one.
func decodeAnnotatedEnvelope(t *testing.T, stderr string) errEnvelope {
	t.Helper()
	const annotation = "::error::glyph: "
	line, document, ok := strings.Cut(stderr, "\n")
	if !ok || !strings.HasPrefix(line, annotation) {
		t.Fatalf("stderr must open with the %q line of a verdict command's error:\n%s", annotation, stderr)
	}
	env := decodeErrorEnvelope(t, document)
	if line != annotation+env.Message {
		t.Fatalf("the ::error:: line ahead of the envelope must carry the envelope's message:\n%s", stderr)
	}
	return env
}

// decodeEnvelopeOf decodes the envelope of an error the RunE of args[0]
// returned, for a table that runs one refusal through several commands:
// behind its ::error:: line when the command is one of the verdict four,
// alone when it is any other.
func decodeEnvelopeOf(t *testing.T, args []string, stderr string) errEnvelope {
	t.Helper()
	switch args[0] {
	case "bump", "notes", "preview", "release":
		return decodeAnnotatedEnvelope(t, stderr)
	}
	return decodeErrorEnvelope(t, stderr)
}

// decodeJSON decodes a command's JSON stdout into T, failing the test when it
// is not JSON.
func decodeJSON[T any](t *testing.T, stdout string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(stdout), &v); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
	}
	return v
}

// setStdin points the lint --stdin input stream at s for one test.
func setStdin(t *testing.T, s string) {
	t.Helper()
	old := in
	in = strings.NewReader(s)
	t.Cleanup(func() { in = old })
}

// runGlyph executes the root command with args, returning the exit code and
// what was written to the payload and diagnostic streams.
func runGlyph(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return runGlyphCtx(t, context.Background(), args...)
}

// runGlyphCtx is runGlyph with a caller-owned context, for the tests that
// cancel mid-run — the wiring a live SIGINT/SIGTERM uses. cobra's Execute is
// ExecuteContext over context.Background, so runGlyph is this with no
// context of its own.
func runGlyphCtx(t *testing.T, ctx context.Context, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	outBuf, errBuf, restore := captureOut()
	defer restore()

	root := newRootCmd()
	root.SetArgs(args)
	root.SetOut(errBuf) // cobra's own usage/help output is diagnostics here
	root.SetErr(errBuf)
	code = finish(run(ctx, root))
	return code, outBuf.String(), errBuf.String()
}

// captureOut swaps the payload and diagnostic streams for the buffers it
// returns, until restore is called — around a command (runGlyph) or a direct
// call below RunE.
func captureOut() (stdout, stderr *bytes.Buffer, restore func()) {
	stdout, stderr = &bytes.Buffer{}, &bytes.Buffer{}
	oldOut, oldErr := out, errOut
	out, errOut = stdout, stderr
	return stdout, stderr, func() { out, errOut = oldOut, oldErr }
}
