package cli

import (
	"encoding/json"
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
// escape (glyph-test-3 run 48264253340). pr-verdict.yml frames nothing glyph
// annotated and release.yml frames nothing at all, so a line missing here
// reaches no run page. stdout is asserted empty: a refusal's stdout, --json
// included, is what it was.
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
			message, rows, got := refusalStream(t, stderr)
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
			message, rows, got := refusalStream(t, stderr)
			if len(rows) != 0 || !strings.Contains(message, "off its line") {
				t.Fatalf("want the line-step refusal, which has no rows:\n%s", stderr)
			}
			if len(got) != 1 || got[0] != "::error::glyph: "+message {
				t.Errorf("want the message as the one ::error::, got:\n%s", strings.Join(got, "\n"))
			}
		})
	}
}

// refusalStream splits a refusal's stderr into the envelope's message and
// rows and the ::error:: lines written before the envelope.
func refusalStream(t *testing.T, stderr string) (message string, rows []bump.Refusal, annotations []string) {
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
	if env.Error.Code != 3 {
		t.Fatalf("envelope code %d, want 3:\n%s", env.Error.Code, stderr)
	}
	for l := range strings.SplitSeq(stderr[:cut], "\n") {
		if strings.HasPrefix(l, "::error::") {
			annotations = append(annotations, l)
		}
	}
	return env.Error.Message, env.Error.Details, annotations
}
