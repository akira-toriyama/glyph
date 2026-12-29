package github

// This file is the release CRUD the rolling-draft upsert drives — the write
// half of the adapter. Same contract as the reads: bytes move, failures
// classify at the source (CodeAPI, or CodeInterrupted on the user's own
// cancel), and no draft policy lives here — which draft to keep, retag, or
// delete is internal/draftplan's decision, executed by internal/cli.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/akira-toriyama/glyph/v8/internal/core"
)

// Release is one GitHub release as the rolling-draft upsert reads it: the id
// (the ONLY safe update/delete key — tag-name resolution can hit a published
// release sharing a draft's intended tag, cli/cli#9367), the intended tag,
// whether it is still an unpublished draft, the html_url a human reviews and
// publishes at, the body — which the upsert must READ before it writes,
// because a draft body can carry a human's hand-written notes above the hand
// marker (DESIGN §4, "The hand region above the hand marker survives every
// upsert") — and the target: what the draft's tag would be cut on, a sha where
// glyph wrote it and any ref a human typed otherwise.
type Release struct {
	ID          int64
	TagName     string
	Target      string
	Draft       bool
	PublishedAt string // RFC3339, empty for a release never published; it survives a write that turns the release back into a draft
	URL         string
	Body        string
}

// ReleaseParams is the writable slice of a release. Draft is deliberately a
// required field, and a create always encodes it: a create without it would
// PUBLISH, which tags the repository and (under immutable releases) freezes the
// tag forever. An update leaves it out while the tag stays the same: see
// UpdateRelease.
type ReleaseParams struct {
	TagName string
	Target  string // target_commitish — the sha the eventual tag will point at
	Name    string
	Body    string
	Draft   bool
}

// apiRelease is the wire shape; only the fields the upsert branches on are
// decoded.
type apiRelease struct {
	ID          int64  `json:"id"`
	TagName     string `json:"tag_name"`
	Target      string `json:"target_commitish"`
	Draft       bool   `json:"draft"`
	PublishedAt string `json:"published_at"`
	URL         string `json:"html_url"`
	Body        string `json:"body"`
}

// wireParams carries ReleaseParams onto the wire; kept separate so the domain
// struct stays tagless like Release and PullRef. A nil Draft is left out of the
// request, which GitHub reads as "as it is" on an update and as false on a
// create.
type wireParams struct {
	TagName string `json:"tag_name"`
	Target  string `json:"target_commitish"`
	Name    string `json:"name"`
	Body    string `json:"body"`
	Draft   *bool  `json:"draft,omitempty"`
}

func (p ReleaseParams) wire() wireParams {
	return wireParams{TagName: p.TagName, Target: p.Target, Name: p.Name, Body: p.Body, Draft: &p.Draft}
}

// Releases lists the repository's releases, drafts included, following
// pagination (GET /repos/{owner}/{repo}/releases) — what the upsert scans for
// glyph-managed drafts and for the published floor.
//
// Each release is listed once, by id, the first sighting kept. The listing
// pages by position, so a release created between two page reads shifts the
// next page and repeats an entry already read (reasoned in #280, not
// measured on GitHub). A release is its id to every consumer: planned twice,
// a none verdict would delete one draft twice, and the second DELETE's 404
// would fail the run at 4 with the draft gone while the dry run counts two
// residuals (t-wjbs).
func (c *Client) Releases(ctx context.Context, owner, repo string) ([]Release, error) {
	first := fmt.Sprintf("%s/repos/%s/%s/releases?per_page=%s",
		c.baseURL, url.PathEscape(owner), url.PathEscape(repo), perPage)
	raw, err := getAll[apiRelease](ctx, c, first)
	if err != nil {
		return nil, flatten(err)
	}
	rels := make([]Release, 0, len(raw))
	listed := make(map[int64]bool, len(raw))
	for _, r := range raw {
		if listed[r.ID] {
			continue
		}
		listed[r.ID] = true
		rels = append(rels, Release(r))
	}
	return rels, nil
}

// CreateRelease creates a release (POST /repos/{owner}/{repo}/releases) —
// with Draft true, the rolling draft: no tag exists until a human publishes.
//
// The create is the one write here whose blind replay is not idempotent: a
// draft has no tag for GitHub to collide on, so every re-sent copy of a POST
// whose answer was lost mints another identical draft (t-ph6p; DESIGN §4 has
// the measured count). So before each re-send, createLanded asks whether the
// earlier copy already reached its goal, and a found release is adopted as
// this create's answer instead of a sibling being minted. On a probe that
// finds nothing — or cannot look — the loop falls back to what it always did:
// re-send, and let the upsert's convergence delete a duplicate on the next
// run. The probe narrows that backstop to the runs where glyph could not
// observe its own work; it does not replace it.
func (c *Client) CreateRelease(ctx context.Context, owner, repo string, p ReleaseParams) (Release, error) {
	u := fmt.Sprintf("%s/repos/%s/%s/releases",
		c.baseURL, url.PathEscape(owner), url.PathEscape(repo))
	req, err := writeRequest(ctx, http.MethodPost, u, p.wire())
	if err != nil {
		return Release{}, err
	}
	return c.writeRelease(req, resend{recovered: func() ([]byte, bool) {
		return c.createLanded(ctx, owner, repo, p)
	}})
}

// PublishedError is a write to a draft that met a published release: somebody
// pressed Publish after the caller read its listing. It reports what became of
// the release and no more; whether the run fails or goes on is the caller's
// (internal/cli's carryOut).
type PublishedError struct {
	ID      int64
	Tag     string // the tag the release was published under
	Outcome PublishOutcome
}

// PublishOutcome is what a write to a draft left of a release published
// meanwhile.
type PublishOutcome int

const (
	// LeftAlone: the read ahead of the write saw the publish, and nothing was
	// sent.
	LeftAlone PublishOutcome = iota
	// Rewritten: the release is published, and can hold what the write carried.
	Rewritten
	// Unpublished: the write made the release a draft again, under its own tag.
	Unpublished
	// Untagged: the release is published and has lost its tag name. The tag
	// stands, and GitHub finds no release by it.
	Untagged
)

// untaggedPrefix opens the name GitHub gives a release that has no tag:
// untagged-<hash>.
const untaggedPrefix = "untagged-"

func (e *PublishedError) Error() string {
	became := "left alone"
	switch e.Outcome {
	case LeftAlone:
	case Rewritten:
		became = "rewritten"
	case Unpublished:
		became = "made a draft again"
	case Untagged:
		became = "left without its tag name"
	}
	return fmt.Sprintf("github: release %d was published as %s before the write to its draft was done, and was %s", e.ID, e.Tag, became)
}

// Unwrap makes it an ordinary CodeAPI failure to a caller that does not ask.
func (e *PublishedError) Unwrap() error { return core.APIf("%s", e.Error()) }

// RefusedError is a release write GitHub answered 403 with no rate limit in the
// answer. GitHub sends the same status, message and headers for two causes:
// the token may not write releases, and the token, which holds no workflows
// permission, may not point a draft at this target. The second is a target
// whose .github/workflows is not what some branch's tip holds, and a workflow's
// GITHUB_TOKEN never holds that permission (measured, DESIGN §4, "A run whose
// commit is no longer its branch's tip, and whose draft GitHub refuses, ends
// at 1"). Which one it is, the caller finds out (internal/cli's supersededBy).
type RefusedError struct{ err *core.Error }

func (e *RefusedError) Error() string { return e.err.Error() }

// Unwrap makes it an ordinary CodeAPI failure to a caller that does not ask.
func (e *RefusedError) Unwrap() error { return e.err }

// draftGuard reads a release by id ahead of every copy of a write to it, and
// refuses the copy once the release is no longer the draft the first read saw.
//
// The caller chose the id off a listing, and the listing goes stale: a publish
// can land before the write is due, and between a failed copy and its re-send, a
// whole backoff schedule later. The read does not close the gap between itself
// and the copy. GitHub takes no precondition on the write that would, so each
// write carries its own answer to a publish in that gap (DESIGN §4, "Every
// write to a draft reads the draft first").
type draftGuard struct {
	c     *Client
	url   string
	first *Release // the first read; nil until one answered
}

// check is the read ahead of one copy; copies is how many went out before it.
func (g *draftGuard) check(ctx context.Context, copies int) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.url, nil)
	if err != nil {
		return core.APIf("github: malformed request url %q: %v", g.url, err)
	}
	body, _, err := g.c.attempt(req, http.MethodGet+" "+req.URL.Path, copies)
	if err != nil {
		return err
	}
	var raw apiRelease
	if err := json.Unmarshal(body, &raw); err != nil {
		return core.APIf("github: decoding GET %s: %v", req.URL.Path, err)
	}
	now := Release(raw)
	if g.first == nil {
		g.first = &now
	}
	return g.judge(now, copies > 0)
}

// judge compares the release as GitHub now describes it, in a read or in the
// write's own answer, with the first read; written says whether a copy of the
// write went out before that description. published_at outlives a write that
// makes the release a draft again (measured, DESIGN §4), so a value the first
// read did not have is a publish this write undid. The comparison is with the
// first read and not with empty, which admits a draft that was published once
// before this run.
func (g *draftGuard) judge(now Release, written bool) error {
	switch {
	case !now.Draft && strings.HasPrefix(now.TagName, untaggedPrefix):
		return &PublishedError{ID: now.ID, Tag: g.first.TagName, Outcome: Untagged}
	case !now.Draft && written:
		return &PublishedError{ID: now.ID, Tag: now.TagName, Outcome: Rewritten}
	case !now.Draft:
		return &PublishedError{ID: now.ID, Tag: now.TagName, Outcome: LeftAlone}
	case now.PublishedAt != g.first.PublishedAt:
		return &PublishedError{ID: now.ID, Tag: g.first.TagName, Outcome: Unpublished}
	}
	return nil
}

// UpdateRelease rewrites a draft by id (PATCH /repos/{owner}/{repo}/releases/{id})
// — how the rolling draft grows, and how its intended tag moves when the next
// version changes (never by creating a second draft). A release published by
// the time the write is due, or while it is under way, answers a
// *PublishedError.
//
// `draft` goes out only on a write that moves the tag. Without it GitHub leaves
// the release in the state it finds, so a publish that lands ahead of a write
// keeping the tag stands. A write that moves the tag cannot leave it out: over a
// published release GitHub would cut the new tag, which nobody pressed Publish
// for (both measured, DESIGN §4).
func (c *Client) UpdateRelease(ctx context.Context, owner, repo string, id int64, p ReleaseParams) (Release, error) {
	guard := &draftGuard{c: c, url: c.releaseURL(owner, repo, id)}
	req, err := writeRequest(ctx, http.MethodPatch, guard.url, p.wire())
	if err != nil {
		return Release{}, err
	}
	rel, err := c.writeRelease(req, resend{before: func(copies int) (*http.Request, error) {
		if err := guard.check(ctx, copies); err != nil {
			return nil, err
		}
		w := p.wire()
		if guard.first.TagName == p.TagName {
			w.Draft = nil
		}
		return writeRequest(ctx, http.MethodPatch, guard.url, w)
	}})
	if err != nil {
		return Release{}, err
	}
	if err := guard.judge(rel, true); err != nil {
		return Release{}, err
	}
	// The answer describes the release as this write found it. A publish GitHub
	// was still working on shows only in a read after it, and that is where a
	// release loses its tag name (Untagged). A read that fails is no answer, and
	// the write landed: only the publish and an interrupt go out.
	err = guard.check(ctx, 1)
	if _, published := errors.AsType[*PublishedError](err); published || core.IsInterrupted(err) {
		return Release{}, err
	}
	return rel, nil
}

// DeleteRelease removes a draft by id (DELETE /repos/{owner}/{repo}/releases/{id}).
// Deleting a draft burns nothing — it has no tag yet; the caller's policy
// guarantees only glyph-managed drafts ever reach here, and a release published
// by the time the delete is due answers a *PublishedError. A publish that lands
// after that read is deleted, and the 204 does not say so: TagExists asks.
//
// alreadyGone is true when the release turned out to be absent after a delete
// had been sent: the delete reached its goal, but glyph never saw its own
// request succeed. The caller owns what to say about that — the two are not the
// same claim, and one of them is reported to a human.
func (c *Client) DeleteRelease(ctx context.Context, owner, repo string, id int64) (alreadyGone bool, err error) {
	guard := &draftGuard{c: c, url: c.releaseURL(owner, repo, id)}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, guard.url, nil)
	if err != nil {
		return false, core.APIf("github: malformed request url %q: %v", guard.url, err)
	}
	// A 204 carries no body, and none is wanted — only the status matters.
	_, _, err = c.sendRecovering(req, resend{before: func(copies int) (*http.Request, error) {
		return req, guard.check(ctx, copies)
	}})
	// A 404 after a delete was sent, whether the re-sent delete or the read
	// ahead of it met it, is this delete's own goal, reported late; a 404 before
	// any was sent stays a failure — nothing of glyph's removed that id. The
	// incident, and the 404 ambiguity alreadyGone carries to the caller:
	// DESIGN §4 (t-yq7m).
	if goneOnRetry(err) {
		return true, nil
	}
	return false, flatten(err)
}

// TagExists reports whether the repository holds the tag
// (GET /repos/{owner}/{repo}/git/ref/tags/{tag}, which matches the whole name).
func (c *Client) TagExists(ctx context.Context, owner, repo, tag string) (bool, error) {
	u := fmt.Sprintf("%s/repos/%s/%s/git/ref/%s",
		c.baseURL, url.PathEscape(owner), url.PathEscape(repo), (&url.URL{Path: "tags/" + tag}).EscapedPath())
	var ref struct{}
	err := c.getOne(ctx, u, &ref)
	if se, ok := errors.AsType[*statusError](err); ok && se.status == http.StatusNotFound {
		return false, nil
	}
	return err == nil, flatten(err)
}

// BranchTip returns the sha the branch points at
// (GET /repos/{owner}/{repo}/git/ref/heads/{branch}).
func (c *Client) BranchTip(ctx context.Context, owner, repo, branch string) (string, error) {
	u := fmt.Sprintf("%s/repos/%s/%s/git/ref/%s",
		c.baseURL, url.PathEscape(owner), url.PathEscape(repo), (&url.URL{Path: "heads/" + branch}).EscapedPath())
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err := c.getOne(ctx, u, &ref); err != nil {
		return "", flatten(err)
	}
	return ref.Object.SHA, nil
}

// Descends reports whether sha is a later commit on from's line of history:
// from is its ancestor, and not sha itself
// (GET /repos/{owner}/{repo}/compare/{from}...{sha}). A commit the repository
// does not hold descends from nothing.
//
// It asks for the second page of one commit each because GitHub sends the
// changed files, up to 300 with their patches, on the first page only: over 46
// commits of glyph's own history that is 12 kB where the first page is 867 kB
// (measured 2026-12-29).
func (c *Client) Descends(ctx context.Context, owner, repo, sha, from string) (bool, error) {
	u := fmt.Sprintf("%s/repos/%s/%s/compare/%s...%s?per_page=1&page=2",
		c.baseURL, url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(from), url.PathEscape(sha))
	var cmp struct {
		Status string `json:"status"`
	}
	err := c.getOne(ctx, u, &cmp)
	if se, ok := errors.AsType[*statusError](err); ok && se.status == http.StatusNotFound {
		return false, nil
	}
	return cmp.Status == "ahead", flatten(err)
}

func (c *Client) releaseURL(owner, repo string, id int64) string {
	return fmt.Sprintf("%s/repos/%s/%s/releases/%d", c.baseURL, url.PathEscape(owner), url.PathEscape(repo), id)
}

// writeRequest builds one JSON-bodied release write.
func writeRequest(ctx context.Context, method, u string, w wireParams) (*http.Request, error) {
	payload, err := json.Marshal(w)
	if err != nil {
		return nil, core.APIf("github: encoding release params: %v", err)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(payload))
	if err != nil {
		return nil, core.APIf("github: malformed request url %q: %v", u, err)
	}
	req.Header.Set("Content-Type", "application/json")
	return req, nil
}

// writeRelease performs one release write and decodes the release GitHub
// answers with. rs is what the write does around its own re-sends. A refusal
// goes out as a *RefusedError.
func (c *Client) writeRelease(req *http.Request, rs resend) (Release, error) {
	body, _, err := c.sendRecovering(req, rs)
	if se, ok := errors.AsType[*statusError](err); ok && se.status == http.StatusForbidden && !se.rateLimited {
		return Release{}, &RefusedError{err: se.err}
	}
	if err != nil {
		return Release{}, flatten(err)
	}
	var raw apiRelease
	if err := json.Unmarshal(body, &raw); err != nil {
		return Release{}, core.APIf("github: decoding %s %s: %v", req.Method, req.URL.Path, err)
	}
	return Release(raw), nil
}

// createLanded is CreateRelease's recovery probe: has a release matching what
// the create asked for — the intended tag, in the requested draft state —
// appeared? Listing is the only way to see a draft (it has no tag to GET by),
// and the client's retries are stripped so the probe is ONE read of the
// listing — a round trip per 100 releases, priced in DESIGN §4 — with no
// backoff of its own: the calling loop already owns the pacing, and a probe
// walking its own backoff schedule would multiply an outage's wall clock by
// the schedule's length.
// Any failure to look is a miss — the caller re-sends, as it would with no
// probe.
//
// The match is deliberately just (tag, draft) and not the body: the upsert
// only creates when no such release existed, and a replay is byte-identical
// to the copy that landed (see send: GetBody rewinds the same payload), so a
// match is the earlier copy's own work — or a concurrent run's identical
// draft, which is the state the upsert converges on anyway.
func (c *Client) createLanded(ctx context.Context, owner, repo string, p ReleaseParams) ([]byte, bool) {
	single := *c
	single.retryDelays = nil
	rels, err := single.Releases(ctx, owner, repo)
	if err != nil {
		return nil, false
	}
	for _, r := range rels {
		if r.Draft == p.Draft && r.TagName == p.TagName {
			body, merr := json.Marshal(apiRelease(r))
			if merr != nil {
				return nil, false
			}
			return body, true
		}
	}
	return nil, false
}

// send performs one logical request with the standard headers and returns the
// 2xx body and response headers — the one funnel every read and write goes
// through. Transient failures (a 5xx, a rate-limit answer, a transport error)
// are retried on the client's backoff schedule (defaultRetryDelays says why)
// before the failure escapes. Retrying a write is safe here because every write
// names its key: a replayed PATCH rewrites the same release, and a replayed
// DELETE whose first copy already landed is read through goneOnRetry. The one
// verb that has no key to name — the create, whose key GitHub mints in the
// answer — recovers a lost answer through sendRecovering's probe instead of
// replaying blind. Every failure is classified at this source: a canceled
// context is the user's own abort (CodeInterrupted), everything else — a
// transport error, a non-2xx status, or a truncated body — is CodeAPI (behind
// a statusError carrier the public methods flatten on the way out).
func (c *Client) send(req *http.Request) ([]byte, http.Header, error) {
	return c.sendRecovering(req, resend{})
}

// resend is what a write does around its copies in sendRecovering's loop. The
// zero value sends and re-sends blind, which is right for a read.
type resend struct {
	// before runs ahead of every copy, the first included, is told how many went
	// out already, and returns the copy to send. Its failure stands in for the
	// copy's answer: nothing is sent, and the loop retries or gives up as it
	// would on that answer, so a read made here and the write share one schedule.
	before func(copies int) (*http.Request, error)
	// recovered runs after a copy failed and before any backoff: see
	// sendRecovering.
	recovered func() ([]byte, bool)
}

// sendRecovering is send for a write that must look before it repeats itself,
// or before it goes at all (resend). After an attempt fails and is judged worth
// another — and before any backoff is spent on it — recovered is asked whether
// the earlier copy, whose answer was lost, had in fact reached its goal; a body
// answered true IS the request's answer, no further copy is sent, and no
// response headers are carried (a recovered answer has none). The split mirrors
// statusError.retried / goneOnRetry: only this loop knows an earlier copy went
// out, and only a caller that knows what it was asking for can recognise the
// goal — here for the verb whose goal is the resource's presence, as
// goneOnRetry is for the verb whose goal is its absence (t-ph6p).
func (c *Client) sendRecovering(req *http.Request, rs resend) ([]byte, http.Header, error) {
	what := req.Method + " " + req.URL.Path
	copies := 0 // how many copies went out; behind attempt when before failed
	for attempt := 0; ; attempt++ {
		var body []byte
		var header http.Header
		var err error
		next := req
		if rs.before != nil {
			next, err = rs.before(copies)
		}
		if err == nil {
			body, header, err = c.attempt(next, what, copies)
			copies++
		}
		if err == nil {
			return body, header, nil
		}
		if attempt >= len(c.retryDelays) || !retryable(err) {
			return nil, nil, noteAttempts(err, attempt+1)
		}
		if rs.recovered != nil {
			if landed, ok := rs.recovered(); ok {
				return landed, nil, nil
			}
		}
		if werr := waitRetry(req.Context(), retryWait(err, c.retryDelays[attempt])); werr != nil {
			// The context ended mid-backoff. A cancel is the user's abort and
			// carries out as such; a deadline means the caller's patience ran
			// out first, and the LAST real failure is the informative one.
			if core.IsInterrupted(werr) {
				return nil, nil, werr
			}
			return nil, nil, noteAttempts(err, attempt+1)
		}
	}
}

// attempt performs one wire round-trip under the standard headers; n is how many
// copies of the request (for a draftGuard read, of the write it guards) went out
// before it. On a retry the consumed body is rewound via GetBody onto a fresh
// clone, and the headers ride along. Every request with a body is built on a
// bytes.Reader, which is what gives it a GetBody: one built on any other reader
// would go out empty on a retry.
func (c *Client) attempt(req *http.Request, what string, n int) ([]byte, http.Header, error) {
	req.Header.Set("Accept", acceptJSON)
	req.Header.Set("X-GitHub-Api-Version", apiVersion)
	req.Header.Set("User-Agent", userAgent)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	r := req
	if n > 0 && req.GetBody != nil {
		fresh, err := req.GetBody()
		if err != nil {
			return nil, nil, core.APIf("github: %s: rewinding the request body for a retry: %v", what, err)
		}
		r = req.Clone(req.Context())
		r.Body = fresh
	}
	resp, err := c.http.Do(r)
	if err != nil {
		return nil, nil, failed(req.Context(), what, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var src io.Reader = resp.Body
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		src = io.LimitReader(resp.Body, maxErrorBody)
	}
	body, err := io.ReadAll(src)
	if err != nil {
		return nil, nil, failed(req.Context(), "reading "+what, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := distill(body)
		return nil, nil, &statusError{
			status:      resp.StatusCode,
			retryAfter:  resp.Header.Get("Retry-After"),
			rateLimited: rateLimited(resp.Header, message),
			retried:     n > 0,
			err:         core.APIf("github: %s: %d %s", what, resp.StatusCode, message),
		}
	}
	return body, resp.Header, nil
}
