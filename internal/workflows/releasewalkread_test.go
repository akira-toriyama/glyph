package workflows

import (
	"path/filepath"
	"testing"
)

// TestReleaseDeclaresThePullReadItsWalkMakes holds release.yml's declaration to
// the walk it runs. `glyph release` resolves each commit to its pull and reads
// the pull's commits, and a private repository answers both requests 403 to a
// token without pull-requests: read. The grant cannot come from the caller
// alone: a reusable can only downgrade the caller's token, so under a
// release.yml that declared contents: write and nothing else, a private caller
// that granted it on its own ran with Contents: write and Metadata: read, and
// glyph exited 4 on the first commit (a private firmware repository's run
// 34456351039 at v3.2.0, 2026-09-10; a private scratch repository at v7.0.0,
// 2026-12-01).
//
// No run in this repository or in a harness goes red without the line: a
// public repository answers the two requests to any token, and every harness
// is public. The caller's side — a caller granting less than this declares
// never starts — is README's, held by
// TestReadmeCallersGrantWhatTheReusablesDeclare.
func TestReleaseDeclaresThePullReadItsWalkMakes(t *testing.T) {
	grants := yamlGrants(repoFile(t, filepath.Join(".github", "workflows", "release.yml")))
	if grants["contents"] != "write" {
		t.Fatalf("canary: the reader found %v in release.yml, which declares contents: write — the check below "+
			"would hold over a reader that sees nothing", grants)
	}
	if got := grants["pull-requests"]; got != "read" {
		t.Errorf("release.yml declares pull-requests: %q, want read — on a private repository the walk's "+
			"GET /commits/{sha}/pulls answers 403 and every release run exits 4, whatever the caller grants; "+
			"a public repository hides it", got)
	}
}
