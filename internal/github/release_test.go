package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/akira-toriyama/glyph/v8/internal/core"
)

// TestReleasesLists decodes the fields the rolling-draft upsert branches on —
// id (the only safe delete/update key), tag_name, draft, html_url — and
// follows pagination like every other listing.
func TestReleasesLists(t *testing.T) {
	var srvURL string
	c := newClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %q, want GET", r.Method)
		}
		if got := r.URL.Path; got != "/repos/akira-toriyama/glyph/releases" {
			t.Errorf("path = %q, want the releases path", got)
		}
		switch r.URL.Query().Get("page") {
		case "", "1":
			w.Header().Set("Link", fmt.Sprintf(`<%s/repos/akira-toriyama/glyph/releases?page=2>; rel="next"`, srvURL))
			fmt.Fprint(w, `[{"id":11,"tag_name":"v0.4.0","draft":true,"html_url":"https://github.com/x/releases/11"}]`)
		case "2":
			fmt.Fprint(w, `[{"id":7,"tag_name":"v0.3.0","draft":false,"html_url":"https://github.com/x/releases/7"}]`)
		default:
			t.Errorf("unexpected page %q", r.URL.Query().Get("page"))
		}
	})
	srvURL = c.baseURL

	rels, err := c.Releases(context.Background(), "akira-toriyama", "glyph")
	if err != nil {
		t.Fatalf("Releases: %v", err)
	}
	want := []Release{
		{ID: 11, TagName: "v0.4.0", Draft: true, URL: "https://github.com/x/releases/11"},
		{ID: 7, TagName: "v0.3.0", Draft: false, URL: "https://github.com/x/releases/7"},
	}
	if len(rels) != 2 || rels[0] != want[0] || rels[1] != want[1] {
		t.Fatalf("releases = %+v, want %+v", rels, want)
	}
}

// TestReleasesListsARepeatedReleaseOnce: the listing pages by position, so a
// release created between two page reads shifts the next page and repeats an
// entry the reader already has. A release is its id, and every consumer —
// the managed drafts, the published floor, the create probe — asks about
// releases, not about rows: the listing hands each id down once, the first
// sighting kept (t-wjbs: a none verdict that plans a repeated draft twice
// fails the run at 4 on its second DELETE).
func TestReleasesListsARepeatedReleaseOnce(t *testing.T) {
	var srvURL string
	c := newClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("page") {
		case "", "1":
			w.Header().Set("Link", fmt.Sprintf(`<%s/repos/akira-toriyama/glyph/releases?page=2>; rel="next"`, srvURL))
			fmt.Fprint(w, `[{"id":60,"tag_name":"v0.5.0","draft":true},{"id":52,"tag_name":"v0.4.0","draft":true}]`)
		case "2":
			fmt.Fprint(w, `[{"id":52,"tag_name":"v0.4.0","draft":true},{"id":7,"tag_name":"v0.3.0","draft":false}]`)
		default:
			t.Errorf("unexpected page %q", r.URL.Query().Get("page"))
		}
	})
	srvURL = c.baseURL

	rels, err := c.Releases(context.Background(), "akira-toriyama", "glyph")
	if err != nil {
		t.Fatalf("Releases: %v", err)
	}
	var ids []int64
	for _, r := range rels {
		ids = append(ids, r.ID)
	}
	if fmt.Sprint(ids) != "[60 52 7]" {
		t.Fatalf("release ids = %v, want [60 52 7] — each release once, in the order first listed", ids)
	}
}

// TestCreateReleasePostsTheDraft pins the write wire shape: POST to the
// releases collection carrying tag_name, target_commitish, name, body and
// draft — the draft flag must actually be encoded (a missing field would
// PUBLISH the release, tagging the repo and freezing it immutable).
func TestCreateReleasePostsTheDraft(t *testing.T) {
	var got map[string]any
	c := newClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %q, want POST", r.Method)
		}
		if r.URL.Path != "/repos/akira-toriyama/glyph/releases" {
			t.Errorf("path = %q, want the releases collection", r.URL.Path)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", ct)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("request body is not JSON: %v", err)
		}
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{"id":42,"tag_name":"v0.4.0","draft":true,"html_url":"https://github.com/x/releases/42"}`)
	})

	rel, err := c.CreateRelease(context.Background(), "akira-toriyama", "glyph", ReleaseParams{
		TagName: "v0.4.0", Target: "abc123", Name: "v0.4.0", Body: "## Fixes\n", Draft: true,
	})
	if err != nil {
		t.Fatalf("CreateRelease: %v", err)
	}
	want := Release{ID: 42, TagName: "v0.4.0", Draft: true, URL: "https://github.com/x/releases/42"}
	if rel != want {
		t.Fatalf("release = %+v, want %+v", rel, want)
	}
	for k, v := range map[string]any{
		"tag_name": "v0.4.0", "target_commitish": "abc123", "name": "v0.4.0",
		"body": "## Fixes\n", "draft": true,
	} {
		if got[k] != v {
			t.Errorf("request body %s = %v, want %v", k, got[k], v)
		}
	}
}

// TestUpdateReleasePatchesByID: the update targets the release ID, never the
// tag — a draft has no real tag yet, and tag-name resolution is exactly the
// gh bug (cli/cli#9367) that can hit a published release sharing the name.
// This one moves the tag, so it names the draft state it wants.
func TestUpdateReleasePatchesByID(t *testing.T) {
	var got map[string]any
	c := newClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/akira-toriyama/glyph/releases/42" {
			t.Errorf("path = %q, want the release-by-id path", r.URL.Path)
		}
		if r.Method == http.MethodGet {
			fmt.Fprint(w, `{"id":42,"tag_name":"v0.4.1","draft":true,"html_url":"https://github.com/x/releases/42"}`)
			return
		}
		if r.Method != http.MethodPatch {
			t.Errorf("method = %q, want PATCH", r.Method)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("request body is not JSON: %v", err)
		}
		fmt.Fprint(w, `{"id":42,"tag_name":"v0.5.0","draft":true,"html_url":"https://github.com/x/releases/42"}`)
	})

	rel, err := c.UpdateRelease(context.Background(), "akira-toriyama", "glyph", 42, ReleaseParams{
		TagName: "v0.5.0", Target: "def456", Name: "v0.5.0", Body: "## Features\n", Draft: true,
	})
	if err != nil {
		t.Fatalf("UpdateRelease: %v", err)
	}
	if rel.ID != 42 || rel.TagName != "v0.5.0" {
		t.Fatalf("release = %+v, want id 42 retagged v0.5.0", rel)
	}
	if got["tag_name"] != "v0.5.0" || got["draft"] != true {
		t.Errorf("request body = %+v, want tag_name v0.5.0 and draft true", got)
	}
}

// TestDeleteReleaseDeletesByID: the delete also goes by ID (same cli/cli#9367
// reasoning), and GitHub answers 204 with no body — that must read as success,
// not as a decode failure.
func TestDeleteReleaseDeletesByID(t *testing.T) {
	deleted := false
	c := newClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/akira-toriyama/glyph/releases/11" {
			t.Errorf("path = %q, want the release-by-id path", r.URL.Path)
		}
		if r.Method == http.MethodGet {
			fmt.Fprint(w, `{"id":11,"tag_name":"v0.4.0","draft":true}`)
			return
		}
		if r.Method != http.MethodDelete {
			t.Errorf("method = %q, want DELETE", r.Method)
		}
		deleted = true
		w.WriteHeader(http.StatusNoContent)
	})

	gone, err := c.DeleteRelease(context.Background(), "akira-toriyama", "glyph", 11)
	if err != nil {
		t.Fatalf("DeleteRelease: %v", err)
	}
	if gone {
		t.Error("a 204 is glyph watching its own delete succeed, so alreadyGone must be false")
	}
	if !deleted {
		t.Fatal("no DELETE request reached the server")
	}
}

// TestAWriteReportsWhatAPublishLeft: a release published under a write to its
// draft is told apart by what GitHub answers, read by read (DESIGN §4, "Every
// write to a draft reads the draft first"). Each answer is a JSON release, in
// the order the client asks: the read ahead, the PATCH, the read behind.
func TestAWriteReportsWhatAPublishLeft(t *testing.T) {
	const (
		draft     = `{"id":42,"tag_name":"v0.5.0","draft":true,"published_at":null}`
		published = `{"id":42,"tag_name":"v0.5.0","draft":false,"published_at":"2026-12-22T00:00:00Z"}`
		undone    = `{"id":42,"tag_name":"v0.5.0","draft":true,"published_at":"2026-12-22T00:00:00Z"}`
		untagged  = `{"id":42,"tag_name":"untagged-41b08515b556cee6ba63","draft":false,"published_at":"2026-12-22T00:00:00Z"}`
	)
	outcome := func(o PublishOutcome) *PublishOutcome { return &o }
	for name, tc := range map[string]struct {
		answers []string // "" is a 500
		want    *PublishOutcome
		reqs    int
	}{
		"no publish":                              {[]string{draft, draft, draft}, nil, 3},
		"published ahead of the write":            {[]string{published}, outcome(LeftAlone), 1},
		"published in the gap, and left so":       {[]string{draft, published}, outcome(Rewritten), 2},
		"published in the gap, and made a draft":  {[]string{draft, undone}, outcome(Unpublished), 2},
		"published while the write was worked on": {[]string{draft, draft, published}, outcome(Rewritten), 3},
		"its tag name lost":                       {[]string{draft, draft, untagged}, outcome(Untagged), 3},
		"published between a copy and the next":   {[]string{draft, "", published}, outcome(Rewritten), 3},
		"a draft that was published once before":  {[]string{undone, undone, undone}, nil, 3},
		"a read behind that fails says nothing":   {[]string{draft, draft, ""}, nil, 3},
	} {
		t.Run(name, func(t *testing.T) {
			var reqs int
			c := retryClient(t, func(w http.ResponseWriter, _ *http.Request) {
				if reqs++; reqs > len(tc.answers) || tc.answers[reqs-1] == "" {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				fmt.Fprint(w, tc.answers[reqs-1])
			})
			_, err := c.UpdateRelease(context.Background(), "o", "r", 42, ReleaseParams{TagName: "v0.5.0", Draft: true})
			if reqs != tc.reqs {
				t.Errorf("server saw %d request(s), want %d", reqs, tc.reqs)
			}
			if tc.want == nil {
				if err != nil {
					t.Fatalf("UpdateRelease: %v, want no publish reported", err)
				}
				return
			}
			pe, ok := errors.AsType[*PublishedError](err)
			if !ok {
				t.Fatalf("error = %v, want a *PublishedError", err)
			}
			if pe.Outcome != *tc.want || pe.ID != 42 || pe.Tag != "v0.5.0" {
				t.Errorf("reported %+v, want outcome %d on release 42, published as v0.5.0", *pe, *tc.want)
			}
			wantAPIError(t, err, "was published as v0.5.0")
		})
	}
}

// TestTagExistsAsksForTheWholeName: a 404 is the answer no, any other failure is
// no answer, and a [[packages]] tag keeps its slash in the path.
func TestTagExistsAsksForTheWholeName(t *testing.T) {
	c := newClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/repos/o/r/git/ref/tags/haiku/v0.1.0":
			fmt.Fprint(w, `{"ref":"refs/tags/haiku/v0.1.0"}`)
		case "/repos/o/r/git/ref/tags/v0.1.0":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusTeapot)
		}
	})
	for tag, want := range map[string]bool{"haiku/v0.1.0": true, "v0.1.0": false} {
		if got, err := c.TagExists(context.Background(), "o", "r", tag); err != nil || got != want {
			t.Errorf("TagExists(%s) = %t, %v, want %t", tag, got, err, want)
		}
	}
	if got, err := c.TagExists(context.Background(), "o", "r", "v9"); err == nil || got {
		t.Errorf("TagExists over a failure = %t, %v, want an error", got, err)
	}
}

// TestAReleaseWriteReportsARefusal: a 403 with no rate limit in it comes back
// as a *RefusedError, which is what lets the caller ask whether its commit is
// still the branch's tip. A rate limit says nothing about the target, and no
// other failure is a refusal.
func TestAReleaseWriteReportsARefusal(t *testing.T) {
	params := ReleaseParams{TagName: "v1.0.0", Target: "s", Draft: true}
	writes := map[string]func(*Client) error{
		"create": func(c *Client) error {
			_, err := c.CreateRelease(context.Background(), "o", "r", params)
			return err
		},
		"update": func(c *Client) error {
			_, err := c.UpdateRelease(context.Background(), "o", "r", 11, params)
			return err
		},
	}
	for name, tc := range map[string]struct {
		status  int
		header  string
		value   string
		refused bool
	}{
		"403":                         {http.StatusForbidden, "X-RateLimit-Remaining", "4000", true},
		"403 with no calls left":      {http.StatusForbidden, "X-RateLimit-Remaining", "0", false},
		"403 with a Retry-After":      {http.StatusForbidden, "Retry-After", "0", false},
		"422 over a bad target":       {http.StatusUnprocessableEntity, "X-RateLimit-Remaining", "4000", false},
		"503 that outlives a re-send": {http.StatusServiceUnavailable, "Retry-After", "0", false},
	} {
		for verb, write := range writes {
			t.Run(verb+" "+name, func(t *testing.T) {
				c := newClient(t, "", func(w http.ResponseWriter, r *http.Request) {
					if r.Method == http.MethodGet {
						fmt.Fprint(w, `{"id":11,"tag_name":"v1.0.0","draft":true}`)
						return
					}
					w.Header().Set(tc.header, tc.value)
					w.WriteHeader(tc.status)
					fmt.Fprint(w, `{"message":"Resource not accessible by integration"}`)
				})
				err := write(c)
				wantAPIError(t, err, fmt.Sprint(tc.status))
				if _, refused := errors.AsType[*RefusedError](err); refused != tc.refused {
					t.Errorf("a refusal = %t, want %t: %v", refused, tc.refused, err)
				}
			})
		}
	}
}

// TestBranchTipReadsTheBranch: the branch's whole name goes into the path, a
// slash in it included, and the answer is the commit's sha.
func TestBranchTipReadsTheBranch(t *testing.T) {
	c := newClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/git/ref/heads/release/next" {
			t.Errorf("path = %q", r.URL.Path)
		}
		fmt.Fprint(w, `{"ref":"refs/heads/release/next","object":{"sha":"72d7a86","type":"commit"}}`)
	})
	if tip, err := c.BranchTip(context.Background(), "o", "r", "release/next"); err != nil || tip != "72d7a86" {
		t.Fatalf("BranchTip = %q, %v, want 72d7a86", tip, err)
	}
}

// TestDescendsReadsTheComparison: only GitHub's "ahead" says that sha is past
// from, and the request asks for the page that carries no changed files.
func TestDescendsReadsTheComparison(t *testing.T) {
	statuses := map[string]string{"later": "ahead", "same": "identical", "earlier": "behind", "elsewhere": "diverged"}
	c := newClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "per_page=1&page=2" {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		sha, ok := strings.CutPrefix(r.URL.Path, "/repos/o/r/compare/run...")
		if !ok {
			t.Errorf("path = %q", r.URL.Path)
		}
		switch status := statuses[sha]; {
		case status != "":
			fmt.Fprintf(w, `{"status":%q,"commits":[]}`, status)
		case sha == "unknown":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusTeapot)
		}
	})
	for sha, want := range map[string]bool{"later": true, "same": false, "earlier": false, "elsewhere": false, "unknown": false} {
		if got, err := c.Descends(context.Background(), "o", "r", sha, "run"); err != nil || got != want {
			t.Errorf("Descends(%s) = %t, %v, want %t", sha, got, err, want)
		}
	}
	if got, err := c.Descends(context.Background(), "o", "r", "failed", "run"); err == nil || got {
		t.Errorf("Descends over a failure = %t, %v, want an error", got, err)
	}
}

// TestCreateReleaseFailureIsAPIError: a rejected write (422 — e.g. an
// already-existing tag) is an ordinary CodeAPI failure carrying GitHub's
// message, and it must NOT read as the walk's commit-unknown branch.
func TestCreateReleaseFailureIsAPIError(t *testing.T) {
	c := newClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		fmt.Fprint(w, `{"message":"Validation Failed"}`)
	})
	_, err := c.CreateRelease(context.Background(), "o", "r", ReleaseParams{TagName: "v1.0.0", Draft: true})
	wantAPIError(t, err, "Validation Failed")
	if IsCommitUnknown(err) {
		t.Fatal("a 422 from a release write must NOT report IsCommitUnknown")
	}
}

// TestDeleteReleaseFailureIsAPIError: a failed delete (404 — the id vanished
// under us) surfaces, never a silent no-op: the upsert's convergence claim
// ("exactly one draft remains") would otherwise be a lie.
func TestDeleteReleaseFailureIsAPIError(t *testing.T) {
	c := newClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"message":"Not Found"}`)
	})
	gone, err := c.DeleteRelease(context.Background(), "o", "r", 99)
	wantAPIError(t, err, "Not Found")
	if gone {
		t.Error("a FIRST-attempt 404 is the id vanishing under us, never this delete's own success")
	}
}

// TestCreateReleaseCanceledIsInterrupted: the cancel/deadline split holds on
// the write path exactly as on the reads — a canceled context is the user's
// own Ctrl-C (130, silent), never an API failure.
func TestCreateReleaseCanceledIsInterrupted(t *testing.T) {
	c := newClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{}`)
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := c.CreateRelease(ctx, "o", "r", ReleaseParams{TagName: "v1.0.0", Draft: true})
	if ce := core.AsError(err); ce == nil || ce.Code != core.CodeInterrupted {
		t.Fatalf("error = %v, want CodeInterrupted (%d)", err, core.CodeInterrupted)
	}
}
