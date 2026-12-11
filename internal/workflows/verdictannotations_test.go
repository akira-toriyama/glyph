package workflows

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestVerdictReusablesAnnotateEachErrorOnce runs the steps of pr-verdict.yml
// and release.yml that call a verdict command over a stub glyph that writes a
// failed run's stream, and reads the step's log. The stream is glyph's own:
// the message as an `::error::`, one more per refused commit past the first
// on a refusal, then the envelope (DESIGN §5, "A verdict command's error is
// annotated by the binary"). The log must carry exactly those `::error::`
// lines, as glyph wrote them, and the step must exit glyph's code. A step
// that drops the replay leaves the run's page with "Process completed with
// exit code N" alone (glyph-livefire run 48313197428); one that frames
// .error.message beside it annotates the message twice.
func TestVerdictReusablesAnnotateEachErrorOnce(t *testing.T) {
	requireTool(t, "jq")
	const (
		message = "commit 89c1b0e in pull request o/r#7: matches none of the 5 configured patterns (+1 more refused commit(s), all in details) — the release walk will refuse this commit the same way once it is merged, and a merged commit cannot be rewritten; fix it on the branch"
		first   = "::error::glyph: " + message
		second  = "::error::glyph: commit 72bb395: matches none of the 5 configured patterns"
	)
	refusal := first + "\n" + second + "\n" + `{
  "error": {
    "code": 3,
    "message": "` + message + `",
    "details": [
      {"sha": "89c1b0e15ec06228f6ab56e168c5b59d0fc5e269", "subject": "no sigil one", "detail": "matches none of the 5 configured patterns"},
      {"sha": "72bb395a61c74fb929e92745a902a23bc36a3d6b", "subject": "no sigil two", "detail": "matches none of the 5 configured patterns"}
    ]
  }
}
`
	const apiError = "::error::glyph: GET repos/o/r/pulls/7/commits: 502 Bad Gateway"
	outsideTheGate := "::warning::glyph: a warning before the failure\n" + apiError + "\n" +
		`{"error":{"code":4,"message":"GET repos/o/r/pulls/7/commits: 502 Bad Gateway"}}` + "\n"

	steps := []struct{ file, step string }{
		{"pr-verdict.yml", "Compose the verdict comment"},
		{"release.yml", "Refuse an artifact input on a packages repository"},
		{"release.yml", "Compose the verdict and upsert the rolling DRAFT"},
	}
	cases := []struct {
		name, stream string
		exit         int
		want         []string // the step's `::error::` lines, in order
	}{
		{"a refusal", refusal, 3, []string{first, second}},
		{"an error outside the gate", outsideTheGate, 4, []string{apiError}},
	}
	for _, s := range steps {
		script := extractRun(t, repoFile(t, filepath.Join(".github", "workflows", s.file)), s.step)
		for _, c := range cases {
			t.Run(s.file+"/"+s.step+"/"+c.name, func(t *testing.T) {
				dir := t.TempDir()
				stream := filepath.Join(dir, "stream")
				if err := os.WriteFile(stream, []byte(c.stream), 0o600); err != nil {
					t.Fatal(err)
				}
				bin := filepath.Join(dir, "bin")
				if err := os.Mkdir(bin, 0o755); err != nil {
					t.Fatal(err)
				}
				writeStub(t, bin, "glyph", "cat \"$STUB_STREAM\" >&2\nexit \"$STUB_EXIT\"\n")
				output := filepath.Join(dir, "github_output")
				if err := os.WriteFile(output, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				run := runStep(t, script, unspecifiedShell, dir, []string{
					"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
					"STUB_STREAM=" + stream,
					"STUB_EXIT=" + strconv.Itoa(c.exit),
					"PR_NUMBER=7",
					"DRY_RUN=false",
					"INSTALL_NOTES=",
					"APP=App",
					"BINARY=",
					"RUNNER_TEMP=" + dir,
					"GITHUB_OUTPUT=" + output,
				})
				if run.exit != c.exit {
					t.Fatalf("the step exited %d, want glyph's %d preserved:\n%s", run.exit, c.exit, run)
				}
				var got []string
				for line := range strings.SplitSeq(run.stdout+run.stderr, "\n") {
					if strings.HasPrefix(line, "::error::") {
						got = append(got, line)
					}
				}
				if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
					t.Errorf("the step's log carries these ::error:: lines:\n  %s\nwant exactly:\n  %s\n"+
						"each error annotated once, by glyph's own lines as glyph wrote them, and nothing framed\n%s",
						strings.Join(got, "\n  "), strings.Join(c.want, "\n  "), run)
				}
			})
		}
	}
}
