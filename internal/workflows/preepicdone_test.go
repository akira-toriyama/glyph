package workflows

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// preEpicDoneStub writes a stand-in for furrow or gh: it prints the file named
// by the subcommand's key, or fails when that file is missing. It answers only
// an `ls` with both -r and --lane: without -r, another repo's refresh would date
// glyph's last one, and with -s, which furrow v11 refuses, no epic would be held.
const preEpicDoneStub = `#!/bin/sh
dir=$(dirname "$0")/data
case "$*" in
  "epic show"*) key=epic ;;
  "ls "*"-r akira-toriyama/glyph --lane done "*"--archived"*) key=archive ;;
  "ls "*"-r akira-toriyama/glyph --lane done "*) key=done ;;
  "api "*) key=releases ;;
  *) exit 9 ;;
esac
[ -f "$dir/$key" ] || exit 1
cat "$dir/$key"
`

type preEpicDoneBoard struct {
	epic, done, archive, releases string // file contents; "" leaves the file out
}

// runPreEpicDone runs scripts/pre-epic-done.sh for e-1 against stubbed furrow
// and gh, and returns its exit code and stdout.
func runPreEpicDone(t *testing.T, b preEpicDoneBoard) (int, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"epic": b.epic, "done": b.done, "archive": b.archive, "releases": b.releases} {
		if body == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, "data", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stub := filepath.Join(dir, "stub")
	if err := os.WriteFile(stub, []byte(preEpicDoneStub), 0o755); err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "pre-epic-done.sh"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", script, "e-1")
	cmd.Env = append(os.Environ(), "FURROW="+stub, "GH="+stub)
	var out bytes.Buffer
	cmd.Stdout = &out
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, out.String()
	case errors.As(err, &exit):
		return exit.ExitCode(), out.String()
	}
	t.Fatalf("running %s: %v", script, err)
	return 0, ""
}

const (
	glyphEpic     = `{"id":"e-1","repos":["akira-toriyama/glyph"],"tasks":[{"id":"t-a","lane":"done","labels":["docs"]}]}`
	lastRefresh   = `[{"id":"t-r","lane":"done","labels":["examples-refresh"],"closed":"2026-12-15T06:00:00Z"}]`
	olderRefresh  = `[{"id":"t-o","lane":"done","labels":["examples-refresh"],"closed":"2026-11-01T00:00:00Z"}]`
	minorAfter    = `[{"tag_name":"v8.1.0","draft":false,"prerelease":false,"published_at":"2026-12-20T00:00:00Z"},{"tag_name":"v8.0.1","draft":false,"prerelease":false,"published_at":"2026-12-10T00:00:00Z"}]`
	patchAfter    = `[{"tag_name":"v8.0.2","draft":false,"prerelease":false,"published_at":"2026-12-20T00:00:00Z"},{"tag_name":"v8.0.0","draft":false,"prerelease":false,"published_at":"2026-12-01T00:00:00Z"}]`
	draftMinor    = `[{"tag_name":"v8.1.0","draft":true,"prerelease":false,"published_at":null}]`
	refreshMember = `{"id":"e-1","repos":["akira-toriyama/glyph"],"tasks":[{"id":"t-x","lane":"%s","labels":["examples-refresh"],"repos":["akira-toriyama/glyph"]}]}`
	foreignMember = `{"id":"e-1","repos":["akira-toriyama/glyph","akira-toriyama/furrow"],"tasks":[{"id":"t-f","lane":"done","labels":["examples-refresh"],"repos":["akira-toriyama/furrow-usage-example"]}]}`
)

// TestPreEpicDoneAsksForARefreshOnlyWhenGlyphMovedOn pins the decision of
// scripts/pre-epic-done.sh (projects t-58cx): an epic of glyph closes freely
// unless glyph published a minor or a major after the last examples refresh
// and the epic carries no refresh of its own — and it never asks twice.
func TestPreEpicDoneAsksForARefreshOnlyWhenGlyphMovedOn(t *testing.T) {
	for _, tc := range []struct {
		name     string
		board    preEpicDoneBoard
		wantExit int
		wantOut  string
	}{
		// Positive control: the one shape that holds the close, and the command it prints.
		{"a minor after the last refresh holds the close", preEpicDoneBoard{epic: glyphEpic, done: lastRefresh, archive: olderRefresh, releases: minorAfter}, 1,
			`furrow add "examples を glyph v8.1.0 に追いつかせる" -e e-1 -l examples-refresh --lane ready -r akira-toriyama/glyph`},
		{"the last refresh is the newest, archived or not", preEpicDoneBoard{epic: glyphEpic, done: olderRefresh, archive: lastRefresh, releases: patchAfter}, 0, ""},
		{"a patch after the last refresh passes", preEpicDoneBoard{epic: glyphEpic, done: lastRefresh, releases: patchAfter}, 0, ""},
		{"a draft is not a release", preEpicDoneBoard{epic: glyphEpic, done: olderRefresh, releases: draftMinor}, 0, ""},
		{"a refresh in done settles the epic", preEpicDoneBoard{epic: strings.Replace(refreshMember, "%s", "done", 1), done: olderRefresh, releases: minorAfter}, 0, ""},
		{"a refresh in bin settles the epic", preEpicDoneBoard{epic: strings.Replace(refreshMember, "%s", "bin", 1), done: olderRefresh, releases: minorAfter}, 0, ""},
		{"an open refresh holds the close", preEpicDoneBoard{epic: strings.Replace(refreshMember, "%s", "ready", 1), done: olderRefresh, releases: patchAfter}, 1, "t-x (ready)"},
		{"another repo's refresh does not settle the epic", preEpicDoneBoard{epic: foreignMember, done: olderRefresh, releases: minorAfter}, 1, "glyph has published v8.1.0"},
		{"another repo's epic passes", preEpicDoneBoard{epic: `{"id":"e-1","repos":["akira-toriyama/furrow"],"tasks":[]}`, done: olderRefresh, releases: minorAfter}, 0, ""},
		// Fail-open: a check that cannot run is not a verdict.
		{"no epic passes", preEpicDoneBoard{done: olderRefresh, releases: minorAfter}, 0, ""},
		{"a refresh with no lane, the v10 shape, passes", preEpicDoneBoard{epic: strings.Replace(refreshMember, `"lane":"%s"`, `"status":"ready"`, 1), done: olderRefresh, releases: minorAfter}, 0, ""},
		{"no refresh to measure from passes", preEpicDoneBoard{epic: glyphEpic, releases: minorAfter}, 0, ""},
		{"no release list passes", preEpicDoneBoard{epic: glyphEpic, done: olderRefresh}, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out := runPreEpicDone(t, tc.board)
			if code != tc.wantExit {
				t.Fatalf("exit %d, want %d; stdout:\n%s", code, tc.wantExit, out)
			}
			if !strings.Contains(out, tc.wantOut) {
				t.Errorf("stdout lacks %q:\n%s", tc.wantOut, out)
			}
			if tc.wantExit == 0 && out != "" {
				t.Errorf("a pass printed to stdout, which claude-epic-guard would show as a reason:\n%s", out)
			}
		})
	}
}
