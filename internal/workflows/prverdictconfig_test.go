package workflows

// pr-verdict.yml's glyph.toml step, executed (DESIGN §6, "`pr-verdict.yml`
// judges by the `glyph.toml` the merge leaves"). The step runs under the
// unspecified-shell invocation with real git, in a clone that stands where the
// job's checkout does: the base branch checked out, every branch of origin
// beside it as a remote-tracking ref.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akira-toriyama/glyph/v8/internal/testutil"
)

const configStep = "Put the merge's glyph.toml in place"

// absent marks a path a branch does not hold.
const absent = "\x00"

// commitFiles commits files (path → content, absent deletes the path) on the
// branch dir has checked out.
func commitFiles(t *testing.T, dir, message string, files map[string]string) {
	t.Helper()
	for path, content := range files {
		if content == absent {
			testutil.Git(t, dir, "akira-toriyama", "rm", "-q", "--", path)
			continue
		}
		testutil.WriteFile(t, dir, path, content)
	}
	testutil.Git(t, dir, "akira-toriyama", "add", "-A")
	testutil.Commit(t, dir, "akira-toriyama", message)
}

// TestPRVerdictJudgesByTheGlyphTomlTheMergeLeaves runs the step over pulls
// that change glyph.toml, leave it alone, bring the first one and delete it,
// and reads the glyph.toml the compose step is left with.
//
// preview reads the glyph.toml at the checkout's top level, and the checkout is
// the base branch. Judged by the base's file, a pull that declares a
// [[packages]] line and commits a `^` under it was refused at exit 3 with "the
// release walk will refuse this commit the same way once it is merged", and the
// walk accepted it once merged (measured 2026-12-21 at 7b36e16). The other way
// round, a pull that takes a line away previews green and is refused merged.
//
// The pull's own copy of the file is not the answer either: it lacks whatever
// the base gained since the fork, and neither is the merge GitHub made at the
// last push, for the same reason.
//
// HEAD and every other file stay the base's: `--since-tag` walks HEAD for what
// is merged and unreleased, and a pull's own commits there count twice.
func TestPRVerdictJudgesByTheGlyphTomlTheMergeLeaves(t *testing.T) {
	testutil.RequireGit(t)
	script := extractRun(t, repoFile(t, filepath.FromSlash(prVerdictWorkflow)), configStep)

	const (
		pull    = "wo/add-a-line"
		line    = "\n[[packages]]\npath = "
		forked  = "schema = 1\n\n[[patterns]]\npattern = 'x'\n" + line + "\"cli\"\n"
		added   = forked + line + "\"mcp\"\n"
		gained  = "# the base's note\n" + forked
		merged  = "# the base's note\n" + added
		removed = "schema = 1\n\n[[patterns]]\npattern = 'x'\n"
	)
	cases := []struct {
		name  string
		fork  map[string]string // the files both branches start from
		pull  map[string]string // what the pull's branch commits
		base  map[string]string // what the base gained since; nil when it did not move
		gone  bool              // the pull's branch is deleted
		want  string            // the top-level glyph.toml after the step
		error string            // the annotation of a step that fails; "" when it passes
	}{
		{
			name: "the pull declares a line",
			fork: map[string]string{"glyph.toml": forked},
			pull: map[string]string{"glyph.toml": added, "mcp/main.go": "package main\n"},
			want: added,
		},
		{
			name: "the pull takes a line away",
			fork: map[string]string{"glyph.toml": forked},
			pull: map[string]string{"glyph.toml": removed},
			want: removed,
		},
		{
			name: "the pull leaves the file alone",
			fork: map[string]string{"glyph.toml": forked},
			pull: map[string]string{"cli/main.go": "package main\n"},
			want: forked,
		},
		{
			name: "the pull deletes the file",
			fork: map[string]string{"glyph.toml": forked},
			pull: map[string]string{"glyph.toml": absent},
			want: absent,
		},
		{
			name: "the pull brings the first one",
			fork: map[string]string{"README.md": "x\n"},
			pull: map[string]string{"glyph.toml": forked},
			want: forked,
		},
		{
			name: "neither branch holds one",
			fork: map[string]string{"README.md": "x\n"},
			pull: map[string]string{"cli/main.go": "package main\n"},
			want: absent,
		},
		{
			name: "the base gained a line since the fork",
			fork: map[string]string{"glyph.toml": forked},
			pull: map[string]string{"cli/main.go": "package main\n"},
			base: map[string]string{"glyph.toml": added},
			want: added,
		},
		{
			name: "both branches changed the file",
			fork: map[string]string{"glyph.toml": forked},
			pull: map[string]string{"glyph.toml": added},
			base: map[string]string{"glyph.toml": gained},
			want: merged,
		},
		{
			name: "the branches conflict in another file",
			fork: map[string]string{"glyph.toml": forked, "README.md": "x\n"},
			pull: map[string]string{"glyph.toml": added, "README.md": "the pull's\n"},
			base: map[string]string{"README.md": "the base's\n"},
			want: added,
		},
		{
			name:  "the branches conflict in the file",
			fork:  map[string]string{"glyph.toml": forked},
			pull:  map[string]string{"glyph.toml": added},
			base:  map[string]string{"glyph.toml": forked + line + "\"tui\"\n"},
			error: "::error::glyph.toml conflicts with the base branch",
		},
		{
			name: "the pull is merged and its branch deleted",
			fork: map[string]string{"glyph.toml": forked},
			pull: map[string]string{"glyph.toml": added},
			base: map[string]string{"glyph.toml": added},
			gone: true,
			want: added,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			origin := t.TempDir()
			testutil.Git(t, origin, "akira-toriyama", "init", "-q", "-b", "main")
			commitFiles(t, origin, ":tada:= begin", c.fork)
			testutil.Git(t, origin, "akira-toriyama", "switch", "-q", "-c", pull)
			commitFiles(t, origin, ":sparkles:(cli)^ the pull", c.pull)
			testutil.Git(t, origin, "akira-toriyama", "switch", "-q", "main")
			if c.base != nil {
				commitFiles(t, origin, ":sparkles:(cli)^ the base moves", c.base)
			}
			if c.gone {
				testutil.Git(t, origin, "akira-toriyama", "branch", "-q", "-D", pull)
			}

			work := filepath.Join(t.TempDir(), "work")
			testutil.Git(t, origin, "akira-toriyama", "clone", "-q", origin, work)
			tip := testutil.Git(t, work, "akira-toriyama", "rev-parse", "HEAD")

			run := runStep(t, script, unspecifiedShell, work, testutil.GitEnv("akira-toriyama",
				"RUNNER_TEMP="+t.TempDir(), "HEAD_REF="+pull))
			if c.error != "" {
				if run.exit == 0 || !strings.Contains(run.stdout, c.error) {
					t.Errorf("the step exited %d, want a failure annotated %q\n%s", run.exit, c.error, run)
				}
				return
			}
			if run.exit != 0 {
				t.Fatalf("the step exited %d, want 0\n%s", run.exit, run)
			}

			got := absent
			if b, err := os.ReadFile(filepath.Join(work, "glyph.toml")); err == nil {
				got = string(b)
			} else if !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("the top-level glyph.toml is\n%q\nwant what the merge leaves:\n%q\n%s", got, c.want, run)
			}
			if head := testutil.Git(t, work, "akira-toriyama", "rev-parse", "HEAD"); head != tip {
				t.Errorf("HEAD moved from %s to %s — the walk of what is merged and unreleased starts there", tip, head)
			}
			for line := range strings.Lines(testutil.Git(t, work, "akira-toriyama", "status", "--porcelain", "-uall")) {
				if path := strings.TrimSpace(line[2:]); path != "glyph.toml" {
					t.Errorf("the step left %q in the checkout, want nothing but glyph.toml touched", strings.TrimSpace(line))
				}
			}
		})
	}
}

// TestPRVerdictPutsTheGlyphTomlInPlaceBeforeTheVerdict holds what running the
// step alone cannot see: that it runs on every pull, after the checkout and
// before the step that reads the file, and is handed the pull's branch.
func TestPRVerdictPutsTheGlyphTomlInPlaceBeforeTheVerdict(t *testing.T) {
	raw := repoFile(t, filepath.FromSlash(prVerdictWorkflow))
	step := readStepShape(t, raw, configStep)
	for _, key := range []string{"if", "continue-on-error"} {
		if got, ok := step.keys[key]; ok {
			t.Errorf("the step %q carries `%s: %s` — skipped or failed quietly, it leaves the verdict to the base "+
				"branch's glyph.toml with nothing saying so", configStep, key, got)
		}
	}

	checkout := strings.Index(raw, "- uses: actions/checkout@")
	at := strings.Index(raw, "- name: "+configStep+"\n")
	compose := strings.Index(raw, "- name: "+composeStep+"\n")
	if checkout < 0 || compose < 0 {
		t.Fatalf("the checkout is at %d and %q at %d in pr-verdict.yml — the order below is over nothing", checkout, composeStep, compose)
	}
	if at < checkout || at > compose {
		t.Errorf("the step %q does not sit between the checkout and %q: the checkout overwrites what it writes, and "+
			"the verdict reads it", configStep, composeStep)
	}
	header, _, ok := strings.Cut(raw[at:], "run: |")
	if want := "HEAD_REF: ${{ github.event.pull_request.head.ref }}"; !ok || !strings.Contains(header, want) {
		t.Errorf("the step's env lacks %q — the harness supplies it by name, so without the wiring the step finds no "+
			"branch and the base's own file judges every pull", want)
	}
}
