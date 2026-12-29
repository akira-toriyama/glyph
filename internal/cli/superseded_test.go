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

// laterDraft is a commit past every fixture's HEAD. No fixture's clone holds
// it, as a checkout holds no commit pushed after it was made.
const laterDraft = "9af4650a0a4d3aa3bbdd5ed3a7ee8f7e8e4b9a01"

// draftAtJSON is draftJSON with the commit the draft points at.
func draftAtJSON(id int, tag, target string) string {
	return fmt.Sprintf(`{"id":%d,"tag_name":%q,"target_commitish":%q,"draft":true,"html_url":"https://github.example/releases/%d"}`, id, tag, target, id)
}

// movedMain is what GitHub says about main in a test: its tip ("" is a 404),
// and how each draft's commit compares with the run's (a commit it does not
// name is a 404, "refused" a 403). tips and compares count the reads.
type movedMain struct {
	tip             string
	status          map[string]string
	tips, compares  int
	comparedAgainst string
}

// serve is releaseServer with main's ref and the compare endpoint in front.
func (m *movedMain) serve(t *testing.T, walk map[string]string, releases string, writes *[]apiWrite) {
	t.Helper()
	const comparePath = "/repos/akira-toriyama/glyph/compare/"
	rest := releaseHandler(t, walk, releases, writes)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == mainRefPath {
			m.tips++
			if m.tip == "" {
				http.NotFound(w, r)
				return
			}
			fmt.Fprintf(w, `{"ref":"refs/heads/main","object":{"sha":%q,"type":"commit"}}`, m.tip)
			return
		}
		if span, ok := strings.CutPrefix(r.URL.Path, comparePath); ok {
			m.compares++
			var sha string
			m.comparedAgainst, sha, _ = strings.Cut(span, "...")
			switch status := m.status[sha]; status {
			case "":
				http.NotFound(w, r)
			case "refused":
				w.Header().Set("X-RateLimit-Remaining", "4000")
				w.WriteHeader(http.StatusForbidden)
			default:
				fmt.Fprintf(w, `{"status":%q}`, status)
			}
			return
		}
		rest(w, r)
	}))
	t.Cleanup(srv.Close)
	usePR(t, srv)
}

// TestReleaseBehindADraftWritesNothing is t-z5vb: "Re-run all jobs" on an old
// push's run took the draft back to that push's commit and version (measured
// 2026-12-28, DESIGN §4), and so does a push's run that a newer push's run
// outran. The draft stands at the later commit, whatever this run would do to
// it, and the verdict names no tag to attach files to.
func TestReleaseBehindADraftWritesNothing(t *testing.T) {
	later := draftAtJSON(11, "v0.2.0", laterDraft)
	for name, tc := range map[string]struct {
		walk     func(*testing.T) map[string]string
		releases string
		args     []string
		level    string
	}{
		"an update":                       {oneFixWalk, `[` + later + `]`, nil, "patch"},
		"a residual delete":               {noneWalk, `[` + later + `]`, nil, "none"},
		"a stale delete beside an update": {oneFixWalk, `[` + draftJSON(12, "v0.1.1") + `,` + later + `]`, nil, "patch"},
		"a dry run":                       {oneFixWalk, `[` + later + `]`, []string{"--dry-run"}, "patch"},
	} {
		t.Run(name, func(t *testing.T) {
			var writes []apiWrite
			m := &movedMain{tip: newerTip, status: map[string]string{laterDraft: "ahead"}}
			m.serve(t, tc.walk(t), tc.releases, &writes)
			useActionsRun(t, "refs/heads/main", "main")
			head := testutil.Git(t, ".", "akira-toriyama", "rev-parse", "HEAD")

			code, stdout, stderr := runGlyph(t, append([]string{"release", "--json"}, tc.args...)...)
			if len(writes) != 0 {
				t.Fatalf("a run behind the draft wrote %+v", writes)
			}
			if code != 1 {
				t.Fatalf("exit %d, want 1\nstderr: %s", code, stderr)
			}
			v := decodeJSON[releaseVerdict](t, stdout)
			if v.Action != "none" || v.Tag != "" || v.Target != "" || v.Body != "" || v.URL != "" {
				t.Errorf("no draft was written, so the verdict carries none: action %q tag %q target %q body %q url %q", v.Action, v.Tag, v.Target, v.Body, v.URL)
			}
			if v.Level != tc.level {
				t.Errorf("level = %q, want what the walk folded to (%s)", v.Level, tc.level)
			}
			for _, want := range []string{"main has moved on", head, newerTip, "v0.2.0", laterDraft} {
				if !strings.Contains(v.Reason, want) {
					t.Errorf("the reason does not carry %q: %s", want, v.Reason)
				}
			}
			if strings.Contains(stderr, "::error::") {
				t.Errorf("a run behind the draft is no error:\n%s", stderr)
			}
			if m.comparedAgainst != head {
				t.Errorf("the draft's commit was compared with %s, want this run's %s", m.comparedAgainst, head)
			}
		})
	}
}

// TestReleasePackagesBehindOneDraftWritesNoLine: a draft at a later commit says
// that the whole run is behind, so a line with no draft gets none from it.
func TestReleasePackagesBehindOneDraftWritesNoLine(t *testing.T) {
	dir, _ := packagesRepo(t)
	_, routes := squashAcrossLines(t, dir)
	t.Chdir(dir)
	var writes []apiWrite
	m := &movedMain{tip: newerTip, status: map[string]string{laterDraft: "ahead"}}
	m.serve(t, routes, `[`+draftAtJSON(11, "curry/v0.1.1", laterDraft)+`]`, &writes)
	useActionsRun(t, "refs/heads/main", "main")

	code, stdout, stderr := runGlyph(t, "release", "--json")
	if code != 1 || len(writes) != 0 {
		t.Fatalf("exit %d, writes %+v, want 1 and none\nstderr: %s", code, writes, stderr)
	}
	v := decodeJSON[releaseVerdictLines](t, stdout)
	if len(v.Packages) != 2 || v.Target != "" {
		t.Fatalf("target %q, packages %+v, want no target and both lines", v.Target, v.Packages)
	}
	for _, p := range v.Packages {
		if p.Action != "none" || p.Tag != "" || p.Body != "" || p.Next == "" {
			t.Errorf("%s = %+v, want its next version and no draft", p.Path, p)
		}
	}
}

// TestReleaseWritesADraftItIsNotBehind: everything but a draft at a later
// commit of a branch that has moved on is this run's to write. A push's own run
// finds the draft in its history and asks GitHub nothing.
func TestReleaseWritesADraftItIsNotBehind(t *testing.T) {
	const atHead, atParent = "HEAD", "HEAD~1"
	for name, tc := range map[string]struct {
		draft          string
		tip            string
		status         string
		ref            string
		tips, compares int
	}{
		"the draft is at an earlier commit":                {draft: atParent, tip: newerTip, ref: "refs/heads/main"},
		"the newest run again: the draft is at its commit": {draft: atHead, tip: newerTip, ref: "refs/heads/main"},
		"main was reset to this run's commit":              {draft: laterDraft, tip: atHead, status: "ahead", ref: "refs/heads/main", tips: 1},
		"the draft is on a history main left":              {draft: laterDraft, tip: newerTip, status: "diverged", ref: "refs/heads/main", tips: 1, compares: 1},
		"the draft is at a commit GitHub does not hold":    {draft: laterDraft, tip: newerTip, ref: "refs/heads/main", tips: 1, compares: 1},
		"a human pointed the draft at the branch":          {draft: "main", tip: newerTip, ref: "refs/heads/main"},
		"no ref says a run follows a push":                 {draft: laterDraft, tip: newerTip, status: "ahead"},
	} {
		t.Run(name, func(t *testing.T) {
			walk := oneFixWalk(t)
			at := func(rev string) string {
				if rev != atHead && rev != atParent {
					return rev
				}
				return testutil.Git(t, ".", "akira-toriyama", "rev-parse", rev)
			}
			var writes []apiWrite
			m := &movedMain{tip: at(tc.tip), status: map[string]string{laterDraft: tc.status}}
			m.serve(t, walk, `[`+draftAtJSON(11, "v0.1.1", at(tc.draft))+`]`, &writes)
			if tc.ref != "" {
				useActionsRun(t, tc.ref, "main")
			}
			code, _, stderr := runGlyph(t, "release", "--json")
			if code != 0 {
				t.Fatalf("exit %d, want 0\nstderr: %s", code, stderr)
			}
			if len(writes) != 1 || writes[0].method != "PATCH" || writes[0].body["target_commitish"] != at(atHead) {
				t.Errorf("writes = %+v, want the draft updated to this run's commit", writes)
			}
			if m.tips != tc.tips || m.compares != tc.compares {
				t.Errorf("main's tip was read %d times and %d comparisons were asked, want %d and %d", m.tips, m.compares, tc.tips, tc.compares)
			}
		})
	}
}

// TestReleaseFailsWhereItCannotTellWhoIsBehind: a draft git does not place in
// this run's history may be a later one, and a read that fails says neither.
func TestReleaseFailsWhereItCannotTellWhoIsBehind(t *testing.T) {
	for name, m := range map[string]*movedMain{
		"main's tip cannot be read":      {status: map[string]string{laterDraft: "ahead"}},
		"the comparison is not answered": {tip: newerTip, status: map[string]string{laterDraft: "refused"}},
	} {
		t.Run(name, func(t *testing.T) {
			var writes []apiWrite
			m.serve(t, oneFixWalk(t), `[`+draftAtJSON(11, "v0.1.1", laterDraft)+`]`, &writes)
			useActionsRun(t, "refs/heads/main", "main")
			code, stdout, stderr := runGlyph(t, "release", "--json")
			if code != 4 || stdout != "" || len(writes) != 0 {
				t.Fatalf("exit %d, stdout %q, writes %+v, want 4, no verdict and none\nstderr: %s", code, stdout, writes, stderr)
			}
		})
	}
}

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
