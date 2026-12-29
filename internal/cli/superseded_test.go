package cli

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akira-toriyama/glyph/v8/internal/testutil"
)

// mainRefPath is where glyph asks GitHub for main's tip.
const mainRefPath = "/repos/akira-toriyama/glyph/git/ref/heads/main"

// refusingServer is releaseServer whose create or update from the nth on is
// refused as GitHub refuses a GITHUB_TOKEN a draft at a commit whose workflow
// files no branch's tip holds: a 403 with no Retry-After and calls left
// (measured 2026-12-29, DESIGN §4). main's ref is tip; an empty tip is a 404.
// asked counts the reads of that ref.
func refusingServer(t *testing.T, walk map[string]string, releases, tip string, nth int, writes *[]apiWrite) (asked *int) {
	t.Helper()
	asked = new(int)
	drafts := 0
	rest := releaseHandler(t, walk, releases, writes)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == mainRefPath:
			*asked++
			if tip == "" {
				http.NotFound(w, r)
				return
			}
			fmt.Fprintf(w, `{"ref":"refs/heads/main","object":{"sha":%q,"type":"commit"}}`, tip)
			return
		case r.Method == http.MethodPost || r.Method == http.MethodPatch:
			if drafts++; drafts >= nth {
				w.Header().Set("X-RateLimit-Remaining", "4000")
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `{"message":"Resource not accessible by integration"}`)
				return
			}
		}
		rest(w, r)
	}))
	t.Cleanup(srv.Close)
	usePR(t, srv)
	return asked
}

const newerTip = "72d7a863e14b152ef9a931e5430ccf58a100ab55"

// TestReleaseRefusedAfterTheBranchMovedOnIsNoRelease is t-b81s: a push that
// changes a workflow lands on main while an earlier commit's release run is
// under way, and GitHub refuses that run its draft. The newer commit's own run
// writes the draft, so the refused one is no failure (exit 1, which every
// caller folds into a green no-op) and hands down no tag to attach files to.
// The stale draft beside the refused one stays: deletes are the newer run's too.
func TestReleaseRefusedAfterTheBranchMovedOnIsNoRelease(t *testing.T) {
	for name, releases := range map[string]string{"update": strayDrafts, "create": `[]`} {
		t.Run(name, func(t *testing.T) {
			var writes []apiWrite
			refusingServer(t, oneFixWalk(t), releases, newerTip, 1, &writes)
			useActionsRun(t, "refs/heads/main", "main")
			head := testutil.Git(t, ".", "akira-toriyama", "rev-parse", "HEAD")

			code, stdout, stderr := runGlyph(t, "release", "--json")
			if code != 1 {
				t.Fatalf("exit %d, want 1\nstderr: %s", code, stderr)
			}
			v := decodeJSON[releaseVerdict](t, stdout)
			if v.Action != "none" || v.Tag != "" || v.Target != "" || v.Body != "" || v.URL != "" {
				t.Errorf("no draft was written, so the verdict carries none: action %q tag %q target %q body %q url %q", v.Action, v.Tag, v.Target, v.Body, v.URL)
			}
			if v.Level != "patch" || v.Next != "v0.1.1" {
				t.Errorf("level/next = %q/%q, want what the walk folded to (patch, v0.1.1)", v.Level, v.Next)
			}
			for _, want := range []string{"main has moved on", head, newerTip, "403 Resource not accessible by integration"} {
				if !strings.Contains(v.Reason, want) {
					t.Errorf("the reason does not carry %q: %s", want, v.Reason)
				}
			}
			if strings.Contains(stderr, "::error::") {
				t.Errorf("a superseded run is no error:\n%s", stderr)
			}
			if len(writes) != 0 {
				t.Errorf("writes after the refusal: %+v", writes)
			}

			code, stdout, stderr = runGlyph(t, "release")
			if code != 1 || stdout != "" || !strings.Contains(stderr, "main has moved on") {
				t.Errorf("without --json: exit %d, stdout %q, want 1, nothing, and the reason on stderr:\n%s", code, stdout, stderr)
			}
		})
	}
}

// TestReleaseRefusedWithNoNewerRunFails: the same 403 is how GitHub answers a
// token that may not write releases, and that one must stay red. Only a tip
// that is seen to have moved tells them apart.
func TestReleaseRefusedWithNoNewerRunFails(t *testing.T) {
	const atHead = "HEAD"
	for name, tc := range map[string]struct {
		tip   string
		ref   string
		args  []string
		asked int
	}{
		"HEAD is the tip":                  {tip: atHead, ref: "refs/heads/main", asked: 1},
		"a refused --target, HEAD the tip": {tip: atHead, ref: "refs/heads/main", args: []string{"--target", newerTip}, asked: 1},
		"the tip cannot be read":           {tip: "", ref: "refs/heads/main", asked: 1},
		"no ref says a run follows a push": {tip: newerTip, ref: "", asked: 0},
	} {
		t.Run(name, func(t *testing.T) {
			walk := oneFixWalk(t)
			tip := tc.tip
			if tip == atHead {
				tip = testutil.Git(t, ".", "akira-toriyama", "rev-parse", "HEAD")
			}
			var writes []apiWrite
			asked := refusingServer(t, walk, strayDrafts, tip, 1, &writes)
			if tc.ref != "" {
				useActionsRun(t, tc.ref, "main")
			}
			code, stdout, stderr := runGlyph(t, append([]string{"release", "--json"}, tc.args...)...)
			if code != 4 || stdout != "" {
				t.Fatalf("exit %d, stdout %q, want 4 and no verdict\nstderr: %s", code, stdout, stderr)
			}
			if !strings.Contains(stderr, "releases/11: 403 Resource not accessible by integration") {
				t.Errorf("the refusal is not reported as GitHub worded it:\n%s", stderr)
			}
			if *asked != tc.asked {
				t.Errorf("main's tip was read %d times, want %d", *asked, tc.asked)
			}
		})
	}
}

// TestReleasePackagesRefusedMidwayKeepsTheWrittenLine: main can move between
// two lines' writes. The line already written keeps its tag and URL, for the
// caller's per-line follow-up job, and the refused one offers no tag.
func TestReleasePackagesRefusedMidwayKeepsTheWrittenLine(t *testing.T) {
	dir, _ := packagesRepo(t)
	_, routes := squashAcrossLines(t, dir)
	t.Chdir(dir)
	var writes []apiWrite
	refusingServer(t, routes, `[]`, newerTip, 2, &writes)
	useActionsRun(t, "refs/heads/main", "main")

	code, stdout, stderr := runGlyph(t, "release", "--json")
	if code != 1 {
		t.Fatalf("exit %d, want 1\nstderr: %s", code, stderr)
	}
	v := decodeJSON[releaseVerdictLines](t, stdout)
	if len(v.Packages) != 2 {
		t.Fatalf("packages = %+v, want both lines", v.Packages)
	}
	if h := v.Packages[0]; h.Tag != "haiku/v0.2.0" || h.Action != "create" || h.URL == "" {
		t.Errorf("the written line lost its draft: %+v", h)
	}
	if c := v.Packages[1]; c.Tag != "" || c.Body != "" || c.Action != "none" || c.URL != "" || c.Next != "v0.1.1" {
		t.Errorf("the refused line = %+v, want its next version and no draft", c)
	}
	if v.Target == "" {
		t.Error("a draft was written, so its target is reported")
	}
	if !strings.Contains(v.Reason, "main has moved on") {
		t.Errorf("reason = %q", v.Reason)
	}
}
