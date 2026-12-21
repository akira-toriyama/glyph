// Package github reads the pull-request graph glyph needs for squash-safe
// releases out of the GitHub REST API. It is an I/O adapter, the remote twin of
// internal/gitsource: it moves bytes and classifies failures (every API failure
// is core.CodeAPI by contract, a canceled context is core.CodeInterrupted), and
// holds no commit semantics — a message's meaning belongs to internal/config's
// pattern match, participation and folding to internal/bump. The base URL and HTTP client are injectable so
// an httptest.Server can stand in for api.github.com under test.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/akira-toriyama/glyph/v8/internal/core"
)

// defaultBaseURL is the public GitHub REST host. A GitHub Enterprise host or an
// httptest.Server overrides it with WithBaseURL.
const defaultBaseURL = "https://api.github.com"

const (
	// apiVersion pins the REST schema so a future default bump on GitHub's side
	// cannot silently reshape a response glyph parses.
	apiVersion = "2022-11-28"
	acceptJSON = "application/vnd.github+json"
	// userAgent is mandatory — GitHub rejects a request without one.
	userAgent = "glyph"
	// perPage asks for the largest page so pagination is the exception. Two of
	// the three endpoints that send it (commits/{sha}/pulls, pulls/{n}/commits)
	// return single-digit pages in practice; the releases listing is the one that
	// can genuinely run long on an old repository, and it is walked in full
	// because the rolling-draft reconciliation has to see every draft.
	perPage = "100"
	// maxPages guards a pathological server that keeps advertising a next link.
	// It sits far above any real response (pulls/{n}/commits caps at 250 total)
	// so it never fires in practice, only stops a runaway loop.
	maxPages = 1000
)

// PullCommitsCap is where GitHub truncates the pulls/{n}/commits listing, no
// matter how far the pagination follows — an API contract, so the adapter owns
// the number. A response of exactly this many commits may be missing some;
// the caller that renders warnings names the boundary through this constant.
const PullCommitsCap = 250

// defaultTimeout bounds each request when no client is injected —
// http.DefaultClient would hang on an unresponsive GitHub until the CI runner
// kills the whole job. Per-request (not per-walk): the release walk makes one
// round-trip per squash commit, and each deserves the full allowance. When it
// fires, the deadline classifies as an ordinary API failure (see failed).
const defaultTimeout = 30 * time.Second

// defaultRetryDelays is the backoff schedule for transient failures — one more
// attempt after each delay, so the default is 4 attempts over ~21s. The shape
// this absorbs is a real one: a GitHub minor outage answering 503 for tens of
// seconds took a fleet-wide verdict sweep down and cost several waves of
// `gh run rerun` (t-bjrv). 1s→4s→16s rides out that window without stretching
// a healthy run — a request that succeeds never waits at all.
var defaultRetryDelays = []time.Duration{1 * time.Second, 4 * time.Second, 16 * time.Second}

// maxRetryAfter caps how long a server-sent Retry-After header may hold one
// retry. GitHub's secondary-rate-limit answers carry the header and are worth
// honoring precisely; an outage-mode gateway could name minutes, and sleeping
// that long per attempt would hang a CI job past any useful patience.
const maxRetryAfter = 30 * time.Second

// PullRef is the slice of a pull request the release walk needs to resolve a
// squash commit to the PR it came from: its number, whether/when it merged, and
// merge_commit_sha — a commit can be associated with more than one PR, so the
// caller (internal/walk's mergedPullFor) matches MergeCommitSHA == sha to pick
// the exact one.
type PullRef struct {
	Number         int
	MergedAt       string // RFC3339, empty when the PR is not merged
	MergeCommitSHA string
}

// Commit mirrors gitsource.RawCommit field-for-field — SHA, the author *name*
// (what *[bot] matching runs on: the Contents API author override the fleet-sync
// bot uses carries a name, not a login), parent shas, and the verbatim message
// — so a PR's pre-squash commits feed the very same participation walk as local
// commits.
type Commit struct {
	SHA     string
	Author  string
	Login   string // author.login: the GitHub account GitHub itself mapped the commit to; "" when it mapped none
	Parents []string
	Message string
	// Recorded mirrors gitsource.RawCommit.Recorded and holds the same text as
	// Message here: GitHub's commit.message never carries the closing newline
	// git recorded (measured, DESIGN §2.1), and the API offers no field that
	// says whether the object has one. So a commit git recorded with a final
	// `Conflicts:\n` line reads as the ignored list from git and as the empty
	// trailer `Conflicts` from the API — the one shape where the arm decides
	// (DESIGN §3 states it with its reach).
	Recorded string
}

// Option configures a Client.
type Option func(*Client)

// WithBaseURL points the client at a different API host (Enterprise, or an
// httptest.Server). A trailing slash is trimmed so path joins stay clean.
func WithBaseURL(u string) Option { return func(c *Client) { c.baseURL = strings.TrimRight(u, "/") } }

// Client talks to one GitHub REST host with one credential.
type Client struct {
	baseURL string
	http    *http.Client
	token   string
	// retryDelays is the backoff schedule between attempts on a transient
	// failure; nil or empty means a single attempt. Tests shorten it to keep
	// retry paths fast; production always runs the default.
	retryDelays []time.Duration
}

// New builds a client. token is sent as a Bearer credential when non-empty; an
// empty token still reads public repos, at the anonymous rate limit.
//
// The redirect half of the origin gate (nextPage states the invariant) is
// installed LAST, after every option has run, so it covers a client an option
// injected exactly as it covers the default one. See guardRedirects for why an
// injected client's own policy loses.
func New(token string, opts ...Option) *Client {
	c := &Client{baseURL: defaultBaseURL, http: &http.Client{Timeout: defaultTimeout},
		token: token, retryDelays: defaultRetryDelays}
	for _, o := range opts {
		o(c)
	}
	c.http = c.guardRedirects(c.http)
	return c
}

// guardRedirects returns h with checkRedirect installed as its redirect policy.
//
// It works on a shallow COPY and never mutates h. An injected client belongs
// to the caller and is routinely shared — nearly every test in this package
// hands in httptest.Server.Client(), one object per server — so reaching into
// it to rewrite how it follows redirects is a side effect a constructor has no
// business having. The copy carries Transport, Timeout, Jar and the rest over
// untouched: those are what injecting a client chooses.
//
// An injected CheckRedirect is deliberately REPLACED, not chained to and not
// respected. The credential belongs to the Client, not to the transport: where
// it may travel is this package's invariant (nextPage), not a knob a caller
// widens by handing in a client. A caller that wants different redirect
// handling is asking for a different security contract, and would be silently
// granted one if this deferred to whatever it injected.
func (c *Client) guardRedirects(h *http.Client) *http.Client {
	guarded := *h
	guarded.CheckRedirect = c.checkRedirect
	return &guarded
}

// maxRedirects is how many hops one request may take. It restates net/http's
// own default of 10 because installing ANY CheckRedirect replaces the standard
// policy wholesale — the 10-hop stop included — so a hook that forgets to count
// turns a server-side redirect loop into an infinite one inside a CI job.
const maxRedirects = 10

// checkRedirect is the redirect half of the origin gate whose invariant
// nextPage states: every hop must land on the origin baseURL names, and one
// that leaves it fails the request instead of being followed.
//
// It exists because net/http's own protection is WEAKER than the Link-header
// gate. shouldCopyHeaderOnRedirect compares the HOSTNAME only — scheme and port
// are discarded, and a subdomain of the original host counts as the same host —
// so the standard client happily carries "Authorization: Bearer <token>" from
// https://ghe.corp to http://ghe.corp:8080, i.e. to another service, in
// plaintext. Verified empirically between two httptest servers on 127.0.0.1:
// the second port logged the bearer token — the shape nextPage refuses in a
// Link header.
//
// The verdict is REFUSAL, not "follow it with the header stripped". Stripping
// keeps the credential home but still lets a foreign host ANSWER, and its JSON
// becomes the pull list or the commit list a release verdict is computed from:
// that trades a leaked token for a silently corrupted release, which is the
// worse of the two. Refusing is also the same answer nextPage gives the same
// shape, so the package has one origin rule with one outcome. glyph talks to an
// API it was pointed at; a redirect off that origin is an anomaly, and the
// house rule is that anomalies are named rather than absorbed.
func (c *Client) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return &redirectRefused{err: core.APIf(
			"github: refusing to follow more than %d redirects — %s is redirecting in a loop",
			maxRedirects, originOf(req.URL))}
	}
	base, err := url.Parse(c.baseURL)
	if err != nil {
		return &redirectRefused{err: core.APIf("github: malformed base url %q: %v", c.baseURL, err)}
	}
	if !sameOrigin(base, req.URL) {
		return &redirectRefused{err: core.APIf(
			"github: refusing to follow a redirect to %s — this client is configured for %s, and its credential goes nowhere else",
			originOf(req.URL), originOf(base))}
	}
	return nil
}

// redirectRefused carries a checkRedirect verdict back out through net/http,
// which wraps whatever CheckRedirect returns in a *url.Error. It marks the
// failure as glyph's own policy rather than a wire hiccup, so send's retry loop
// does not spend the backoff schedule (defaultRetryDelays, ~21s) replaying a
// decision that cannot change.
// Unwrap keeps the wrapped *core.Error reachable, so to everything outside this
// package (core.AsError, core.ExitCode) it is an ordinary CodeAPI failure.
type redirectRefused struct{ err *core.Error }

func (e *redirectRefused) Error() string { return e.err.Error() }
func (e *redirectRefused) Unwrap() error { return e.err }

// apiPull is the pull-request shape as GitHub reports it; only the fields the
// release walk reads are decoded.
type apiPull struct {
	Number         int    `json:"number"`
	MergedAt       string `json:"merged_at"`
	MergeCommitSHA string `json:"merge_commit_sha"`
}

// apiCommit is the nested commit shape from pulls/{n}/commits; it is flattened
// into the package's own Commit so callers never touch the API's structure.
type apiCommit struct {
	SHA    string `json:"sha"`
	Commit struct {
		Message string `json:"message"`
		Author  struct {
			Name string `json:"name"`
		} `json:"author"`
	} `json:"commit"`
	// Author is the GitHub user the commit's email resolved to — null when
	// GitHub knows no account for it. A name is not a login and cannot be
	// told from one by shape (DESIGN §3, "no shape tells them apart").
	Author *struct {
		Login string `json:"login"`
	} `json:"author"`
	Parents []struct {
		SHA string `json:"sha"`
	} `json:"parents"`
}

// CommitPulls returns the pull requests associated with a commit
// (GET /repos/{owner}/{repo}/commits/{sha}/pulls), following pagination. The
// squash-safe walk picks the PR whose MergeCommitSHA equals sha; returning all
// of them keeps that policy with the caller.
func (c *Client) CommitPulls(ctx context.Context, owner, repo, sha string) ([]PullRef, error) {
	first := fmt.Sprintf("%s/repos/%s/%s/commits/%s/pulls?per_page=%s",
		c.baseURL, url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(sha), perPage)
	raw, err := getAll[apiPull](ctx, c, first)
	if err != nil {
		return nil, err
	}
	// apiPull carries the wire json tags; PullRef is the tagless domain mirror.
	// The two are structurally identical, so a direct conversion maps them (and
	// a future PullRef-only field turns this into a compile error, not a silent
	// drop). apiCommit→Commit below cannot convert — it flattens a nested shape.
	pulls := make([]PullRef, len(raw))
	for i, p := range raw {
		pulls[i] = PullRef(p)
	}
	return pulls, nil
}

// PullCommits returns a pull request's individual commits oldest first
// (GET /repos/{owner}/{repo}/pulls/{number}/commits), following pagination —
// the pre-squash commits whose sigils drive the bump and whose messages drive
// the notes.
func (c *Client) PullCommits(ctx context.Context, owner, repo string, number int) ([]Commit, error) {
	first := fmt.Sprintf("%s/repos/%s/%s/pulls/%d/commits?per_page=%s",
		c.baseURL, url.PathEscape(owner), url.PathEscape(repo), number, perPage)
	raw, err := getAll[apiCommit](ctx, c, first)
	if err != nil {
		return nil, flatten(err)
	}
	commits := make([]Commit, len(raw))
	for i, ac := range raw {
		commits[i] = Commit{
			SHA:      ac.SHA,
			Author:   ac.Commit.Author.Name,
			Message:  ac.Commit.Message,
			Recorded: ac.Commit.Message,
		}
		for _, p := range ac.Parents {
			commits[i].Parents = append(commits[i].Parents, p.SHA)
		}
		if ac.Author != nil {
			commits[i].Login = ac.Author.Login
		}
	}
	return commits, nil
}

// getAll fetches every page of a paginated collection starting at u, following
// the Link rel="next" header, and concatenates the decoded pages in order.
func getAll[T any](ctx context.Context, c *Client, u string) ([]T, error) {
	var all []T
	for pages := 0; u != ""; pages++ {
		if pages >= maxPages {
			return nil, core.APIf("github: pagination exceeded %d pages", maxPages)
		}
		var page []T
		next, err := c.get(ctx, u, &page)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		u = next
	}
	return all, nil
}

// get performs one GET via send, decodes the 2xx body into into, and returns
// the next-page URL from the Link header ("" when there is none) — admitted
// only when it addresses the client's own origin, see nextPage.
//
// Every Link line is read, joined the way RFC 9110 §5.3 combines a
// list-valued field. Header.Get returns the first line only, so a server that
// puts rel="next" on a second line would end the walk at page 1 with no error
// (t-esm5, TestPullCommitsFollowsALinkHeaderSplitAcrossLines). api.github.com
// sends one line (measured 2026-09-29); the join costs nothing when it does.
func (c *Client) get(ctx context.Context, u string, into any) (string, error) {
	header, err := c.fetch(ctx, u, into)
	if err != nil {
		return "", err
	}
	return c.nextPage(strings.Join(header.Values("Link"), ", "))
}

// getOne is the read of ONE object (Repository, PullRequest): get without the
// Link header. A single object has no next page, so a Link on its answer —
// relative, foreign or unparseable, each of which nextPage refuses — is not
// read, and cannot fail a read whose answer already decoded. GitHub sends none
// there; a listing must use get, which is where the origin gate sits.
func (c *Client) getOne(ctx context.Context, u string, into any) error {
	_, err := c.fetch(ctx, u, into)
	return err
}

// fetch performs one GET via send and decodes the 2xx body into into,
// returning the response header for get to read pagination from.
func (c *Client) fetch(ctx context.Context, u string, into any) (http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, core.APIf("github: malformed request url %q: %v", u, err)
	}
	body, header, err := c.send(req)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(body, into); err != nil {
		return nil, core.APIf("github: decoding %s: %v", req.URL.Path, err)
	}
	return header, nil
}

// nextPage reads the next-page URL out of a response's Link header and admits
// it only when it addresses the client's OWN origin — the scheme, host and
// port baseURL names. "" (no next page) passes through as the walk's stop.
//
// Why the gate exists: the package's one origin invariant is that the client
// speaks its credential only to the origin baseURL names. send attaches
// "Authorization: Bearer <token>" to whatever URL it is handed, and in a
// release job that credential carries contents: write. net/http drops the
// header when a *redirect* crosses hosts, but this hop is hand-written and
// sits outside that protection, so without the check a response that merely
// *says* "your next page is over there" would hand the token to an arbitrary
// host. Redirects get the same rule from checkRedirect, because net/http's own
// check compares hostnames only (measured there). Reaching that requires
// already controlling the API host's answers (an Enterprise install, a proxy)
// — an actor who by then holds the token anyway — so this is defense in
// depth, not a live exploit.
//
// It sits HERE, in get, rather than in getAll: get is what turns a Link header
// into a return value a caller will follow, so validating on the way out means
// no unvalidated next link ever escapes the funnel that owns the token. A
// check in getAll would guard today's three listings and leave the next caller
// of get to reopen the hole. nextLink stays what it is — a pure header parser
// with no client, no network and no notion of origin, whose fuzz property (it
// only ever returns a substring of the header it was given) is what keeps it
// honest.
//
// The refusal is a hard CodeAPI error, never a quiet stop: silently truncating
// a page walk would hand internal/bump a short commit list and turn a wrong
// release verdict loose, which is far worse than failing the job. The message
// names both origins, because the realistic cause is a misconfigured
// Enterprise host and a CI log is all the operator gets. A header nextLink
// cannot parse is refused for the same reason: it does not say whether a next
// page exists, and reading it as "none" is the quiet truncation.
func (c *Client) nextPage(header string) (string, error) {
	next, err := nextLink(header)
	if err != nil {
		return "", core.APIf("github: unparseable Link header %q: %v — the page walk cannot tell whether a next page exists", clamp(header), err)
	}
	if next == "" {
		return "", nil
	}
	base, err := url.Parse(c.baseURL)
	if err != nil {
		return "", core.APIf("github: malformed base url %q: %v", c.baseURL, err)
	}
	u, err := url.Parse(next)
	if err != nil {
		return "", core.APIf("github: malformed next-page link %q: %v", next, err)
	}
	// A relative reference is refused, not resolved. Resolving it would be safe
	// for the credential (a relative reference cannot change origin), so this is
	// a correctness call: it would mean CHOOSING a base — the configured baseURL
	// or the URL of the page that carried the header, which stop agreeing as
	// soon as the path is more than a root — i.e. guessing which page the server
	// meant. A wrong guess walks the wrong page and quietly changes a release
	// verdict. GitHub always sends absolute next links, so this shape is an
	// anomaly, and naming an anomaly beats guessing at it.
	if !u.IsAbs() {
		return "", core.APIf(
			"github: refusing to follow the relative next-page link %q — a Link header from %s must carry an absolute url",
			next, c.baseURL)
	}
	if !sameOrigin(base, u) {
		return "", core.APIf(
			"github: refusing to follow a next-page link to %s — this client is configured for %s, and its credential goes nowhere else",
			originOf(u), originOf(base))
	}
	return next, nil
}

// sameOrigin reports whether two absolute URLs address the same origin — the
// one comparison both halves of the origin gate apply (nextPage to a Link
// header, checkRedirect to a Location), so they cannot drift apart. The
// comparison is on PARSED components, never a string prefix: the whole point is
// to reject api.github.com.evil.test, which has https://api.github.com as a
// prefix. Scheme and host compare case-insensitively (RFC 3986 §3.1 and
// §3.2.2 — url.Parse already lowercases the scheme, the host it leaves
// verbatim). PATH is deliberately not compared: GitHub's own Link headers
// rewrite a /repos/{owner}/{repo}/… request into the /repositories/{id}/… form
// on later pages, so anything stricter than origin would break real pagination.
func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Hostname(), b.Hostname()) &&
		effectivePort(a) == effectivePort(b)
}

// effectivePort is a URL's port with the scheme's default filled in.
// https://h and https://h:443 are one origin (RFC 3986 §6.2.3), and treating
// them as two would hard-fail a legitimate walk against a host that happens to
// spell its default port out. A scheme with no known default keeps "", which
// only ever compares equal to another URL of that same scheme.
func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch u.Scheme {
	case "https":
		return "443"
	case "http":
		return "80"
	}
	return ""
}

// originOf renders scheme://host[:port] verbatim for a refusal message, so the
// log names both sides of the mismatch instead of a bare "rejected".
func originOf(u *url.URL) string { return u.Scheme + "://" + u.Host }

// statusError carries a non-2xx response's status alongside the flattened
// *core.Error, so a public method can classify by status (the 422 below)
// before the failure leaves the package, and the retry loop can classify a
// rate-limit answer by its Retry-After header. Unwrap keeps it an ordinary
// CodeAPI failure to everything else — core.AsError and core.ExitCode see the
// wrapped *core.Error through the chain.
type statusError struct {
	status      int
	retryAfter  string // the Retry-After header, "" when absent
	rateLimited bool   // the answer spells a rate limit: see rateLimited
	// retried marks an answer to an attempt that was NOT the first: an earlier
	// copy of this exact request (for a draftGuard read, of the write it guards)
	// already went out, so it may have been applied
	// even though its answer never came back. Only the retry loop can know that
	// (see attempt), and only a method that knows what it was ASKING for can say
	// what it means — see goneOnRetry. Read it precisely: it says an earlier
	// attempt was MADE, not that an earlier copy provably landed. A first attempt
	// that died at the socket (connection refused, DNS, TLS) never reached
	// GitHub and still sets it.
	retried bool
	err     *core.Error
}

func (e *statusError) Error() string { return e.err.Error() }
func (e *statusError) Unwrap() error { return e.err }

// flatten strips the status carrier off a failure. Every method except
// CommitPulls, CommitFiles and Repository flattens on the way out, so a status
// can only ever be observed on a call whose contract documents it — a 422 from
// another endpoint (a pulls/{n}/commits validation failure) must never read as
// "commit unknown" and silently become a release fallback. CommitPulls and
// CommitFiles share IsCommitUnknown — both endpoints answer an unknown sha with
// the same 422 — and Repository exports IsRepoRefused; nothing else OUTSIDE
// this package may read a status. DeleteRelease consults its own 404 through
// goneOnRetry before flattening — inside the package, on the one call whose
// contract gives that status a meaning — so no status escapes.
// TestOnlyDocumentedMethodsCarryAStatusOut probes every exported method and
// fails on one it has no row for.
func flatten(err error) error {
	if se, ok := errors.AsType[*statusError](err); ok {
		return se.err
	}
	return err
}

// goneOnRetry reports whether err is a 404 answering an attempt this client had
// already sent at least once — "it is not there" about a resource an earlier
// copy of the very same request may itself have removed. It is meaningful only
// to an idempotent verb whose goal IS the resource's absence (DELETE); for every
// other verb the resource was wanted, so its absence stays a failure. Kept
// unexported and opt-in for that reason: a future endpoint that deletes
// something whose absence is NOT the goal does not ask.
func goneOnRetry(err error) bool {
	se, ok := errors.AsType[*statusError](err)
	return ok && se.retried && se.status == http.StatusNotFound
}

// IsCommitUnknown reports whether err is one of the two commit endpoints —
// commits/{sha}/pulls (CommitPulls) or commits/{sha} (CommitFiles) —
// answering 422, how GitHub says it does not (yet) know the SHA. Both answer
// with the same status and message, "No commit found for SHA: <sha>", the
// bodies differing only in documentation_url (measured 2026-09-29). What the
// answer means is the caller's: on the pulls sub-resource it is the release
// walk's API-lag case (the walk runs moments after a push), so the walk falls
// back to the commit's own message instead of hard-failing the release; on
// the files listing there is no weaker source to fall back on, so the caller
// records the listing as unread (internal/walk's Facts.filesUnknown) —
// an incomplete walk, never a lag fallback. Deliberately NOT true for a 404:
// that is how a bad credential against a private repository answers for
// every commit, and degrading a whole walk to fallbacks on an auth failure
// would be silent corruption.
func IsCommitUnknown(err error) bool {
	se, ok := errors.AsType[*statusError](err)
	return ok && se.status == http.StatusUnprocessableEntity
}

// IsRepoRefused reports whether err is Repository answering about this
// credential: 401 rejects it, a 403 that is no rate limit refuses it the
// repository, and 404 is GitHub's "no such repository FOR THIS CREDENTIAL" (it
// answers 404 rather than 403 for a private repository a credential cannot see,
// so the existence of the repository is never disclosed). Those are the failures
// of that read which are an ANSWER rather than a failure to obtain one — the line
// `glyph doctor` draws between exit 3 and exit 4 (DESIGN §7, with the outage
// that once exited 3). It names the answering statuses, so anything
// unclassifiable stays on the "we learned nothing" side.
func IsRepoRefused(err error) bool {
	se, ok := errors.AsType[*statusError](err)
	if !ok {
		return false
	}
	switch se.status {
	case http.StatusUnauthorized, http.StatusNotFound:
		return true
	case http.StatusForbidden:
		return !se.rateLimited
	}
	return false
}

// rateLimited reports whether a response spells one of GitHub's rate limits,
// which answer 403 or 429 and say nothing about the credential. Three signals,
// because GitHub's documented shapes leave none of them alone sufficient: a
// primary limit carries X-RateLimit-Remaining: 0 and no Retry-After, while a
// permission 403 carries a nonzero count and none either (both measured against
// api.github.com, 2026-11-04); a secondary limit carries Retry-After, or the
// count at 0, or neither header and only its message
// (docs.github.com/rest/using-the-rest-api/rate-limits-for-the-rest-api).
// The count alone cannot tell a permission 403 that spent the window's last
// request from a primary limit, so that 403 reads as a rate limit and
// token-repo-read is could-not-run (4, re-run) rather than failed (3): the
// lesser wrong, since the window refills and the next run answers.
func rateLimited(h http.Header, message string) bool {
	return h.Get("Retry-After") != "" || h.Get("X-RateLimit-Remaining") == "0" ||
		strings.Contains(strings.ToLower(message), "rate limit")
}

// failed classifies a request that never produced a usable response. Only a
// *canceled* context is the user's own abort (CodeInterrupted, silent, per the
// core contract: SIGINT/SIGTERM). A deadline — which only a caller-imposed
// timeout produces — is a hung or unreachable GitHub, i.e. an ordinary API
// failure: classifying it as an interrupt would exit 130 silently and a release
// job would read that as "the operator stopped me" instead of "the API died".
func failed(ctx context.Context, what string, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return core.Interrupted()
	}
	// A redirect verdict comes back through this same door (http.Client.Do wraps
	// CheckRedirect's error in a *url.Error), and it is already a finished,
	// classified message naming both origins. Carry it out whole: re-wrapping
	// would bury the operator's answer inside `github: GET /x: Get "…": github:
	// refusing…` and, worse, flatten the carrier that tells send not to retry it.
	if rr, ok := errors.AsType[*redirectRefused](err); ok {
		return rr
	}
	return core.APIf("github: %s: %v", what, err)
}

// retryable reports whether one attempt's failure is worth another try: a 5xx
// (an outage or a gateway hiccup), a 429, or ANY 403. A 403 that spells a rate
// limit (statusError.rateLimited) is transient. Any other is EITHER a true
// permission failure OR a measured collision: several repos' release
// runs PATCH their rolling drafts in the same second (fleet-sync's fan-out
// window) and GitHub answers a bare 403 `Resource not accessible by
// integration` that the very same request survives moments later. The two
// share one status and one message — they cannot be told apart here — so both
// are retried: the collision heals inside the schedule, and a true permission
// failure still fails with the same verdict, ~21s later (bounded by the
// schedule; hand-rerunning the job is the same retry with far worse
// latency). A transport failure with a live context also qualifies (an
// outage resets connections as often as it answers 503). An interrupt never
// does — the user asked to stop — and every other 4xx is the caller's input,
// which a retry cannot repair.
func retryable(err error) bool {
	// A refused redirect is this package's own verdict, not the wire's: the same
	// Location would be refused three more times. Checked first, because the
	// fallback below says yes to every CodeAPI failure and this one is one.
	if _, ok := errors.AsType[*redirectRefused](err); ok {
		return false
	}
	// A publish is a fact about the release, not a failure to reach it.
	if _, ok := errors.AsType[*PublishedError](err); ok {
		return false
	}
	if se, ok := errors.AsType[*statusError](err); ok {
		return se.status >= 500 || se.status == http.StatusTooManyRequests ||
			se.status == http.StatusForbidden
	}
	ce := core.AsError(err)
	return ce != nil && ce.Code == core.CodeAPI
}

// retryWait picks the pause before the next attempt: the server's own
// Retry-After (whole seconds — the shape GitHub sends), capped at
// maxRetryAfter, else the schedule's delay.
//
// The cap is applied to the seconds, before they become a Duration. A
// server-sent value past 9223372036 overflows int64 in the multiplication,
// and a cap on the product would let it through wrapped (9223372037 would come
// back negative, so waitRetry would skip the sleep; 18446744074 would come back
// as 290ms) — either way the backoff schedule would collapse (t-esm5,
// TestRetryWaitHonorsRetryAfter).
func retryWait(err error, fallback time.Duration) time.Duration {
	if se, ok := errors.AsType[*statusError](err); ok && se.retryAfter != "" {
		if n, perr := strconv.Atoi(se.retryAfter); perr == nil && n >= 0 {
			if n > int(maxRetryAfter/time.Second) {
				return maxRetryAfter
			}
			return time.Duration(n) * time.Second
		}
	}
	return fallback
}

// waitRetry sleeps d unless the request's context ends first, in which case it
// returns the context's classification (a canceled context is the user's own
// abort, a deadline an API failure — same split as failed).
func waitRetry(ctx context.Context, d time.Duration) error {
	if d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
		case <-t.C:
			return nil
		}
	}
	if ctx.Err() != nil {
		return failed(ctx, "waiting to retry", ctx.Err())
	}
	return nil
}

// noteAttempts stamps a failure that survived the whole retry schedule, so a
// CI log reads "this was retried and still failed" instead of leaving open
// whether the backoff ever ran. A first-attempt failure passes untouched.
func noteAttempts(err error, attempts int) error {
	if attempts <= 1 {
		return err
	}
	if ce := core.AsError(err); ce != nil && ce.Code == core.CodeAPI {
		ce.Msg = fmt.Sprintf("%s (gave up after %d attempts)", ce.Msg, attempts)
	}
	return err
}

// maxSnippet bounds the error-body excerpt carried into a message.
const maxSnippet = 200

// maxErrorBody bounds how much of an error response each attempt reads. It is
// there for a body that is no error envelope at all (a 10 MB answer read in full
// on every attempt); every envelope GitHub sends, a validation error listing all
// its fields included, parses whole under it, so distill's JSON arm and
// rateLimited see GitHub's own message. A body past it reaches distill cut,
// fails to parse, and takes the snippet arm.
const maxErrorBody = 1 << 20

// clamp cuts s to maxSnippet on a RUNE boundary. A bare byte slice could split a
// multi-byte character, and the invalid tail surfaces as U+FFFD garbage once the
// error envelope is marshaled.
func clamp(s string) string {
	if len(s) <= maxSnippet {
		return s
	}
	cut := maxSnippet
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// distill pulls the most useful line out of a GitHub error body: its "message"
// field when the body is the standard JSON error, else a trimmed snippet.
//
// BOTH arms are clamped: the body is remote text glyph does not author, so a
// JSON "message" arrives at arbitrary length too — a validation error listing
// every offending field, or a proxy's page wrapped in a JSON envelope behind an
// enterprise GITHUB_API_URL (TestDistillClampsTheJSONMessageToo).
//
// Nothing downstream clamps either — internal/cli's oneLine folds newlines and
// renderError passes the text through — so the whole of it lands on one physical
// line of a CI log, or inside one ::error:: annotation.
func distill(body []byte) string {
	var e struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &e) == nil && e.Message != "" {
		return clamp(e.Message)
	}
	return clamp(strings.TrimSpace(string(body)))
}

// nextLink returns the target of the first link-value whose rel names "next"
// in a Link header, "" when none does, and an error when the header does not
// follow RFC 8288 §3's grammar:
//
//	link-value = "<" URI-Reference ">" *( OWS ";" OWS link-param )
//	link-param = token BWS [ "=" BWS ( token / quoted-string ) ]
//
// The parameter name and each relation type compare case-insensitively, the
// value may be a token or a quoted string, one rel may carry several
// space-separated types, and a rel after a link-value's first is ignored (§3.3).
// The header is tokenized rather than split on commas, because a target and a
// quoted value may both carry one. Empty list elements are skipped (RFC 9110
// §5.6.1). The whole header is parsed before it answers: a malformed link-value
// after the next one still fails, since a header that is wrong in one place is
// not trusted in another.
func nextLink(header string) (string, error) {
	next := ""
	s := header
	for {
		s = trimOWS(s)
		if s == "" {
			return next, nil
		}
		if s[0] == ',' {
			s = s[1:]
			continue
		}
		if s[0] != '<' {
			return "", fmt.Errorf("a link-value must open with <, found %q", clamp(s))
		}
		end := strings.IndexByte(s, '>')
		if end < 0 {
			return "", fmt.Errorf("the link target %q never closes with >", clamp(s))
		}
		target := s[1:end]
		s = s[end+1:]
		rel, relSeen := "", false
		for {
			s = trimOWS(s)
			if s == "" || s[0] == ',' {
				break
			}
			if s[0] != ';' {
				return "", fmt.Errorf("want ; or , after the link target %q, found %q", target, clamp(s))
			}
			name, rest := cutToken(trimOWS(s[1:]))
			if name == "" {
				return "", fmt.Errorf("a link-param of %q has no name", target)
			}
			s = trimOWS(rest)
			value := ""
			if s != "" && s[0] == '=' {
				s = trimOWS(s[1:])
				if s != "" && s[0] == '"' {
					v, rest, ok := cutQuoted(s)
					if !ok {
						return "", fmt.Errorf("the %s value of %q never closes its quote", name, target)
					}
					value, s = v, rest
				} else if value, s = cutToken(s); value == "" {
					return "", fmt.Errorf("the %s parameter of %q has = and no value", name, target)
				}
			}
			if strings.EqualFold(name, "rel") && !relSeen {
				rel, relSeen = value, true
			}
		}
		if next == "" {
			for typ := range strings.FieldsSeq(rel) {
				if strings.EqualFold(typ, "next") {
					next = target
					break
				}
			}
		}
	}
}

// trimOWS drops leading optional whitespace (RFC 9110 §5.6.3: space and tab).
func trimOWS(s string) string { return strings.TrimLeft(s, " \t") }

// cutToken splits s after its leading RFC 9110 §5.6.2 token ("" when s does not
// open with a token character).
func cutToken(s string) (token, rest string) {
	i := 0
	for i < len(s) && isTokenChar(s[i]) {
		i++
	}
	return s[:i], s[i:]
}

func isTokenChar(b byte) bool {
	switch {
	case 'a' <= b && b <= 'z', 'A' <= b && b <= 'Z', '0' <= b && b <= '9':
		return true
	}
	return strings.IndexByte("!#$%&'*+-.^_`|~", b) >= 0
}

// cutQuoted reads the RFC 9110 §5.6.4 quoted-string s opens with, returning its
// unescaped content and what follows the closing quote; ok is false when the
// quote never closes.
func cutQuoted(s string) (value, rest string, ok bool) {
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '"':
			return b.String(), s[i+1:], true
		case '\\':
			i++
			if i == len(s) {
				return "", "", false
			}
		}
		b.WriteByte(s[i])
	}
	return "", "", false
}
