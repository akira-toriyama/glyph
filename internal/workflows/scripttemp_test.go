package workflows

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	mktempCall     = regexp.MustCompile(`\bmktemp\b`)
	mktempInTMPDIR = regexp.MustCompile(`\bmktemp (-d )?"\$\{TMPDIR:-/tmp\}/`)
)

// TestScriptsMakeTheirTempUnderTMPDIR holds every mktemp call under scripts/ to
// a template under $TMPDIR. macOS's bare `mktemp -d` ignores TMPDIR and names
// the user's own temp directory, so a sandbox that lets a run write only under
// TMPDIR refuses it: mutations.sh measured nothing there, and the tests that run
// check.sh failed for that reason alone (measured 2026-12-28). GNU's mktemp reads
// TMPDIR, so no run on CI's Linux tells the two forms apart. Positive control:
// the pattern must refuse the bare call, and scripts/ must hold a call to judge.
func TestScriptsMakeTheirTempUnderTMPDIR(t *testing.T) {
	if canary := "TMP=$(mktemp -d)"; !mktempCall.MatchString(canary) || mktempInTMPDIR.MatchString(canary) {
		t.Fatalf("the patterns no longer refuse the bare call this test was written to ban (%q)", canary)
	}

	root := filepath.Join("..", "..")
	calls := 0
	err := filepath.WalkDir(filepath.Join(root, "scripts"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".sh" {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(code(repoFile(t, rel)), "\n") {
			n := len(mktempCall.FindAllString(line, -1))
			calls += n
			if n != len(mktempInTMPDIR.FindAllString(line, -1)) {
				t.Errorf("%s:%d: %s — name a template under \"${TMPDIR:-/tmp}/\", because macOS's mktemp "+
					"ignores TMPDIR without one", rel, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("reading scripts: %v", err)
	}
	if calls == 0 {
		t.Fatal("no script under scripts/ calls mktemp — this test reads the wrong files, or it guards nothing any more")
	}
}
