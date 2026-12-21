package github

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/akira-toriyama/glyph/v8/internal/core"
)

// retryClient is newClient with an instant retry schedule: the loop runs its
// full length, the test never sleeps.
func retryClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := New("", WithBaseURL(srv.URL), withHTTPClient(srv.Client()))
	c.retryDelays = []time.Duration{0, 0, 0}
	return c
}

// TestNewDefaultClientRetries: without an override, New must hand out a real
// backoff schedule — a client that never retries would hard-fail a whole
// verdict job on one 503 from a passing GitHub outage, which is the incident
// this schedule exists to absorb.
func TestNewDefaultClientRetries(t *testing.T) {
	c := New("")
	if len(c.retryDelays) == 0 {
		t.Fatal("New's default client has no retry schedule — one transient 503 would hard-fail the run")
	}
	for i := 1; i < len(c.retryDelays); i++ {
		if c.retryDelays[i] <= c.retryDelays[i-1] {
			t.Fatalf("retry schedule %v is not increasing — backoff must back off", c.retryDelays)
		}
	}
}

// TestRetries5xxThenSucceeds: a 503 that clears before the schedule runs out
// must be invisible to the caller — same result, no error, just later.
func TestRetries5xxThenSucceeds(t *testing.T) {
	var hits atomic.Int32
	c := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, `{"message":"Service Unavailable"}`)
			return
		}
		fmt.Fprint(w, `[]`)
	})

	pulls, err := c.CommitPulls(context.Background(), "o", "r", "s")
	if err != nil {
		t.Fatalf("a 503 that clears within the schedule must succeed, got %v", err)
	}
	if pulls == nil || len(pulls) != 0 {
		t.Fatalf("pulls = %v, want the empty success answer", pulls)
	}
	if got := hits.Load(); got != 3 {
		t.Fatalf("server saw %d request(s), want 3 (two 503s, then success)", got)
	}
}

// TestGivesUpAfterTheSchedule: a 5xx that never clears exhausts the schedule,
// fails as an ordinary API error (the exit-code contract is unchanged), and
// the message says the retries ran — otherwise a CI log leaves open whether
// the backoff ever happened.
func TestGivesUpAfterTheSchedule(t *testing.T) {
	var hits atomic.Int32
	c := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, `{"message":"Service Unavailable"}`)
	})

	_, err := c.CommitPulls(context.Background(), "o", "r", "s")
	wantAPIError(t, err, "503")
	wantAPIError(t, err, "gave up after 4 attempts")
	if got := hits.Load(); got != 4 {
		t.Fatalf("server saw %d request(s), want 4 (the schedule's one initial + three retries)", got)
	}
}

// Test429IsRetried: a primary rate-limit answer is transient by definition.
func Test429IsRetried(t *testing.T) {
	var hits atomic.Int32
	c := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"message":"API rate limit exceeded"}`)
			return
		}
		fmt.Fprint(w, `[]`)
	})

	if _, err := c.CommitPulls(context.Background(), "o", "r", "s"); err != nil {
		t.Fatalf("a 429 that clears must succeed, got %v", err)
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("server saw %d request(s), want 2", got)
	}
}

// TestSecondaryRateLimit403IsRetried: GitHub's secondary rate limit answers
// 403 WITH a Retry-After header — that pair is transient and must retry.
func TestSecondaryRateLimit403IsRetried(t *testing.T) {
	var hits atomic.Int32
	c := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"message":"You have exceeded a secondary rate limit"}`)
			return
		}
		fmt.Fprint(w, `[]`)
	})

	if _, err := c.CommitPulls(context.Background(), "o", "r", "s"); err != nil {
		t.Fatalf("a secondary-rate-limit 403 must retry and succeed, got %v", err)
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("server saw %d request(s), want 2", got)
	}
}

// TestBare403IsRetried: a 403 WITHOUT Retry-After, returned on the first
// answer as a permission failure, fails a run that would heal. GitHub answers
// exactly that shape — bare 403, `Resource not accessible by integration`, no
// Retry-After — when several repos' release runs PATCH their rolling drafts in
// the same second, and the very same request succeeds moments later
// (measured). The collision and the true permission failure share one status
// and one message, so the loop retries both: the collision heals inside the
// schedule.
func TestBare403IsRetried(t *testing.T) {
	var hits atomic.Int32
	c := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"message":"Resource not accessible by integration"}`)
			return
		}
		fmt.Fprint(w, `[]`)
	})

	if _, err := c.CommitPulls(context.Background(), "o", "r", "s"); err != nil {
		t.Fatalf("a bare 403 that clears must retry and succeed, got %v", err)
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("server saw %d request(s), want 2", got)
	}
}

// TestBare403StillFailsWhenPermanent: the other face of the same coin — a TRUE
// permission failure answers 403 on every attempt, and after the schedule is
// spent the verdict must be the same API failure as before, not a softer one.
// The retry buys the collision its recovery; it must not buy a bad credential
// anything but latency.
func TestBare403StillFailsWhenPermanent(t *testing.T) {
	var hits atomic.Int32
	c := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"message":"Resource not accessible by integration"}`)
	})

	_, err := c.CommitPulls(context.Background(), "o", "r", "s")
	wantAPIError(t, err, "Resource not accessible")
	if got, want := hits.Load(), int32(4); got != want {
		t.Fatalf("server saw %d request(s), want %d (the full schedule, then the failure escapes)", got, want)
	}
}

// Test404IsNotRetried: every other 4xx is the caller's input — the same answer
// would come back every time.
func Test404IsNotRetried(t *testing.T) {
	var hits atomic.Int32
	c := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"message":"Not Found"}`)
	})

	_, err := c.CommitPulls(context.Background(), "o", "r", "s")
	wantAPIError(t, err, "Not Found")
	if got := hits.Load(); got != 1 {
		t.Fatalf("server saw %d request(s), want exactly 1", got)
	}
}

// TestTransportErrorIsRetried: an outage resets connections as often as it
// answers 503, so a transport failure with a live context walks the same
// schedule. Nothing listens on the target, so only the give-up message can
// witness the attempts.
func TestTransportErrorIsRetried(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	dead := srv.URL
	srv.Close()

	c := New("", WithBaseURL(dead))
	c.retryDelays = []time.Duration{0, 0, 0}
	_, err := c.PullCommits(context.Background(), "o", "r", 1)
	wantAPIError(t, err, "gave up after 4 attempts")
}

// TestWriteRetryReplaysTheBody: a retried write must carry the SAME payload —
// GetBody rewinds it onto the clone. A retry that sent an empty body would
// PATCH a release into an empty shell, which is corruption, not resilience.
//
// A create rewinds one request; an update builds each copy again, after the read
// ahead of it.
func TestWriteRetryReplaysTheBody(t *testing.T) {
	params := ReleaseParams{TagName: "v1.2.3", Draft: true}
	for name, write := range map[string]func(*Client) (Release, error){
		"create": func(c *Client) (Release, error) {
			return c.CreateRelease(context.Background(), "o", "r", params)
		},
		"update": func(c *Client) (Release, error) {
			return c.UpdateRelease(context.Background(), "o", "r", 7, params)
		},
	} {
		t.Run(name, func(t *testing.T) {
			var bodies []string
			c := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/releases"):
					fmt.Fprint(w, `[]`) // the create's probe: nothing landed
					return
				case r.Method != http.MethodGet:
					b, _ := io.ReadAll(r.Body)
					bodies = append(bodies, string(b))
					if len(bodies) == 1 {
						w.WriteHeader(http.StatusBadGateway)
						return
					}
				}
				fmt.Fprint(w, `{"id":7,"tag_name":"v1.2.3","draft":true,"html_url":"u"}`)
			})

			rel, err := write(c)
			if err != nil {
				t.Fatalf("a 502 that clears must succeed, got %v", err)
			}
			if rel.ID != 7 {
				t.Fatalf("release = %+v, want the decoded answer", rel)
			}
			if len(bodies) != 2 {
				t.Fatalf("server saw %d write(s), want 2", len(bodies))
			}
			if bodies[0] == "" || bodies[0] != bodies[1] {
				t.Fatalf("retried body diverged from the original:\nfirst:  %q\nsecond: %q", bodies[0], bodies[1])
			}
			if !strings.Contains(bodies[1], "v1.2.3") {
				t.Fatalf("retried body lost the payload: %q", bodies[1])
			}
		})
	}
}

// TestCancelDuringBackoffIsInterrupted: the user's Ctrl-C must cut a pending
// backoff short and carry out as the interrupt it is — not as an API failure,
// and not after the full wait.
func TestCancelDuringBackoffIsInterrupted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)
	c := New("", WithBaseURL(srv.URL), withHTTPClient(srv.Client()))
	c.retryDelays = []time.Duration{time.Hour} // only a cut-short can finish this test

	ctx, cancel := context.WithCancel(context.Background())
	timer := time.AfterFunc(50*time.Millisecond, cancel)
	t.Cleanup(func() { timer.Stop(); cancel() })

	_, err := c.CommitPulls(ctx, "o", "r", "s")
	ce := core.AsError(err)
	if ce == nil || ce.Code != core.CodeInterrupted {
		t.Fatalf("error = %v, want CodeInterrupted — a cancel mid-backoff is the user's own abort", err)
	}
}

// TestCreateRecoversItsOwnLostAnswer: the t-ph6p incident. A POST /releases
// that GitHub applies but answers 503, replayed blind, mints another identical
// draft on every replay, because a draft has no tag to collide on (two from
// one lost answer, four from a spent schedule). The create must instead probe
// for the release its earlier copy made — same intended tag, same draft
// state — and adopt it: one POST total, no sibling, and the caller receives
// the landed release as if the answer had never been lost.
func TestCreateRecoversItsOwnLostAnswer(t *testing.T) {
	var posts, gets atomic.Int32
	c := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			// The create lands server-side, but its answer is always lost.
			posts.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, `{"message":"Service Unavailable"}`)
		case http.MethodGet:
			gets.Add(1)
			fmt.Fprint(w, `[{"id":7,"tag_name":"v1.2.3","draft":true,"html_url":"u7"}]`)
		}
	})

	rel, err := c.CreateRelease(context.Background(), "o", "r", ReleaseParams{TagName: "v1.2.3", Draft: true})
	if err != nil {
		t.Fatalf("a create whose first copy landed must adopt it, got %v", err)
	}
	if rel.ID != 7 || rel.TagName != "v1.2.3" || !rel.Draft || rel.URL != "u7" {
		t.Fatalf("release = %+v, want the landed draft the probe found", rel)
	}
	if got := posts.Load(); got != 1 {
		t.Fatalf("server saw %d POST(s), want exactly 1 — every extra POST is a sibling draft "+
			"a human has to pick through", got)
	}
	if got := gets.Load(); got != 1 {
		t.Fatalf("server saw %d GET(s), want exactly 1 probe", got)
	}
}

// TestCreateProbeMatchesOnlyItsOwnRequest: the probe adopts a release only
// when it matches what THIS create asked for — the intended tag, in the
// requested draft state. A published release under the same tag or a draft
// under another tag is not the earlier copy's work, so the replay must still
// go out (and a probe that sees an empty repository likewise).
func TestCreateProbeMatchesOnlyItsOwnRequest(t *testing.T) {
	cases := []struct {
		name    string
		listing string
	}{
		{"an empty listing is a miss", `[]`},
		{"a published release under the same tag is not the lost draft", `[{"id":9,"tag_name":"v1.2.3","draft":false,"html_url":"u9"}]`},
		{"a draft under another tag is not the lost draft", `[{"id":8,"tag_name":"v9.9.9","draft":true,"html_url":"u8"}]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var posts, gets atomic.Int32
			c := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case http.MethodPost:
					if posts.Add(1) == 1 {
						w.WriteHeader(http.StatusServiceUnavailable)
						fmt.Fprint(w, `{"message":"Service Unavailable"}`)
						return
					}
					fmt.Fprint(w, `{"id":21,"tag_name":"v1.2.3","draft":true,"html_url":"u21"}`)
				case http.MethodGet:
					gets.Add(1)
					fmt.Fprint(w, tc.listing)
				}
			})

			rel, err := c.CreateRelease(context.Background(), "o", "r", ReleaseParams{TagName: "v1.2.3", Draft: true})
			if err != nil {
				t.Fatalf("a 503 that clears must still succeed through the replay, got %v", err)
			}
			if rel.ID != 21 {
				t.Fatalf("release = %+v, want the replayed POST's answer, not an adopted stranger", rel)
			}
			if got := posts.Load(); got != 2 {
				t.Fatalf("server saw %d POST(s), want 2 — the probe missed, so the replay must go out", got)
			}
			if got := gets.Load(); got != 1 {
				t.Fatalf("server saw %d GET(s), want exactly 1 probe", got)
			}
		})
	}
}

// TestCreateProbeSpendsOneAttempt: the probe is best-effort by design — ONE
// round trip per failed POST, no backoff schedule of its own. A probe that
// walked the client's schedule would multiply an outage's wall clock by the
// schedule's length while hammering an API that is already answering 503; a
// probe that cannot look is a miss, and the loop falls back to the
// replay it would have sent anyway (the pre-probe behaviour, duplicates and
// all, with the upsert's convergence still the backstop).
func TestCreateProbeSpendsOneAttempt(t *testing.T) {
	t.Run("a blind probe falls back to the replay", func(t *testing.T) {
		var posts, gets atomic.Int32
		c := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodPost:
				if posts.Add(1) <= 2 {
					w.WriteHeader(http.StatusServiceUnavailable)
					fmt.Fprint(w, `{"message":"Service Unavailable"}`)
					return
				}
				fmt.Fprint(w, `{"id":5,"tag_name":"v2.0.0","draft":true,"html_url":"u5"}`)
			case http.MethodGet:
				gets.Add(1)
				w.WriteHeader(http.StatusServiceUnavailable)
				fmt.Fprint(w, `{"message":"Service Unavailable"}`)
			}
		})

		rel, err := c.CreateRelease(context.Background(), "o", "r", ReleaseParams{TagName: "v2.0.0", Draft: true})
		if err != nil {
			t.Fatalf("a 503 that clears must succeed, got %v", err)
		}
		if rel.ID != 5 {
			t.Fatalf("release = %+v, want the replayed POST's answer", rel)
		}
		if got := posts.Load(); got != 3 {
			t.Fatalf("server saw %d POST(s), want 3 (two lost answers, then success)", got)
		}
		if got := gets.Load(); got != 2 {
			t.Fatalf("server saw %d GET(s), want 2 — one probe attempt per failed POST; more means "+
				"the probe is walking its own retry schedule", got)
		}
	})
	t.Run("a create that never lands still gives up on schedule", func(t *testing.T) {
		var posts, gets atomic.Int32
		c := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodPost:
				posts.Add(1)
			case http.MethodGet:
				gets.Add(1)
			}
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, `{"message":"Service Unavailable"}`)
		})

		_, err := c.CreateRelease(context.Background(), "o", "r", ReleaseParams{TagName: "v2.0.0", Draft: true})
		wantAPIError(t, err, "gave up after 4 attempts")
		if got := posts.Load(); got != 4 {
			t.Fatalf("server saw %d POST(s), want the schedule's 4", got)
		}
		if got := gets.Load(); got != 3 {
			t.Fatalf("server saw %d GET(s), want 3 — one probe attempt before each replay", got)
		}
	})
}

// TestRetryWaitHonorsRetryAfter pins the wait arithmetic: the server's own
// Retry-After wins over the schedule when parseable, is capped so an
// outage-mode gateway naming minutes cannot hang a job, and anything
// unparseable falls back to the schedule. The cap holds for a value whose
// product in nanoseconds leaves int64: capping the product instead wrapped
// 9223372037 to a negative wait, which skips the sleep, and 18446744074 to
// 290ms (t-esm5).
func TestRetryWaitHonorsRetryAfter(t *testing.T) {
	fallback := 16 * time.Second
	cases := []struct {
		name       string
		retryAfter string
		want       time.Duration
	}{
		{"absent falls back", "", fallback},
		{"seconds win", "2", 2 * time.Second},
		{"zero is honored", "0", 0},
		{"capped", "9999", maxRetryAfter},
		{"capped where the product wraps negative", "9223372037", maxRetryAfter},
		{"capped where the product wraps past 2^64", "18446744074", maxRetryAfter},
		{"garbage falls back", "soon", fallback},
		{"negative falls back", "-3", fallback},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := &statusError{status: http.StatusForbidden, retryAfter: tc.retryAfter, err: core.APIf("x")}
			if got := retryWait(err, fallback); got != tc.want {
				t.Fatalf("retryWait(Retry-After %q) = %v, want %v", tc.retryAfter, got, tc.want)
			}
		})
	}
}

// TestRetriedDeleteAcceptsTheAlreadyGone404: a DELETE carries no body, so send
// replays it whenever the first answer is lost (a 503 from a gateway that had
// already forwarded it, a reset socket) — and a GitHub that applied the first
// copy answers the replay 404. That is this delete's own goal, reported late:
// the release is gone, which is what the caller asked for. Hard-failing it
// aborted a whole draft upsert over work that had SUCCEEDED, so the rolling
// draft never got its new notes (t-yq7m).
//
// The absorb is deliberately narrow, and the table pins its edges beside it: a
// FIRST-attempt 404 still fails (nothing of glyph's removed that id — the
// upsert's convergence claim depends on hearing it), a retried 404 on a read or
// on a release write still fails (those verbs WANT the resource, so its absence
// is never their success), and a 5xx that never clears still exhausts the
// schedule and fails.
//
// Every copy of a delete or an update is a read of the release and then the
// write. A 404 to that read counts as the delete's goal only once a delete went
// out: a read that failed and was asked again has sent none.
func TestRetriedDeleteAcceptsTheAlreadyGone404(t *testing.T) {
	deleteRelease := func(c *Client) (bool, error) { return c.DeleteRelease(context.Background(), "o", "r", 11) }
	listReleases := func(c *Client) (bool, error) { _, err := c.Releases(context.Background(), "o", "r"); return false, err }
	updateRelease := func(c *Client) (bool, error) {
		_, err := c.UpdateRelease(context.Background(), "o", "r", 11, ReleaseParams{TagName: "v1.0.0", Draft: true})
		return false, err
	}
	createRelease := func(c *Client) (bool, error) {
		_, err := c.CreateRelease(context.Background(), "o", "r", ReleaseParams{TagName: "v1.0.0", Draft: true})
		return false, err
	}

	cases := []struct {
		name string
		// statuses is what the server answers, attempt by attempt; the last one
		// repeats once the slice runs out.
		statuses []int
		call     func(*Client) (bool, error)
		wantErr  string // "" when the call must succeed
		wantGone bool
		wantHits int
	}{
		{"a lost answer then already-gone is the delete's goal", []int{http.StatusOK, http.StatusServiceUnavailable, http.StatusNotFound}, deleteRelease, "", true, 3},
		{"a release still read, then gone under the re-sent delete", []int{http.StatusOK, http.StatusServiceUnavailable, http.StatusOK, http.StatusNotFound}, deleteRelease, "", true, 4},
		{"a 404 on the first attempt is still a real failure", []int{http.StatusOK, http.StatusNotFound}, deleteRelease, "Not Found", false, 2},
		{"a 404 before any delete went out is still a real failure", []int{http.StatusServiceUnavailable, http.StatusNotFound}, deleteRelease, "Not Found", false, 2},
		{"a delete that never lands still gives up", []int{http.StatusOK, http.StatusServiceUnavailable, http.StatusOK, http.StatusServiceUnavailable, http.StatusOK, http.StatusServiceUnavailable, http.StatusOK, http.StatusServiceUnavailable}, deleteRelease, "gave up after 4 attempts", false, 8},
		{"a delete whose read never answers gives up on the same schedule", []int{http.StatusServiceUnavailable}, deleteRelease, "gave up after 4 attempts", false, 4},
		{"a retried 404 on a read still fails", []int{http.StatusServiceUnavailable, http.StatusNotFound}, listReleases, "Not Found", false, 2},
		{"a retried 404 on an update still fails", []int{http.StatusOK, http.StatusServiceUnavailable, http.StatusNotFound}, updateRelease, "Not Found", false, 3},
		// The create's middle hit is its recovery probe (one GET between the
		// 503-answered POST and its replay); the probe's own 404 is a miss, so
		// the replayed POST still goes out and its 404 still fails.
		{"a retried 404 on a create still fails", []int{http.StatusServiceUnavailable, http.StatusNotFound, http.StatusNotFound}, createRelease, "Not Found", false, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			c := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
				n := int(hits.Add(1))
				status := tc.statuses[min(n, len(tc.statuses))-1]
				w.WriteHeader(status)
				fmt.Fprintf(w, `{"message":%q,"id":11,"tag_name":"v1.0.0","draft":true}`, http.StatusText(status))
			})

			gone, err := tc.call(c)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("error = %v, want success — the release is gone, which is what the delete asked for", err)
				}
			} else {
				wantAPIError(t, err, tc.wantErr)
			}
			if gone != tc.wantGone {
				t.Errorf("alreadyGone = %v, want %v — the caller words its notice off this, and must not "+
					"claim a deletion it never watched happen", gone, tc.wantGone)
			}
			if got := int(hits.Load()); got != tc.wantHits {
				t.Fatalf("server saw %d request(s), want %d", got, tc.wantHits)
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// countingBody is a response body that records how many bytes were read from it.
type countingBody struct {
	r io.Reader
	n int
}

func (b *countingBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	b.n += n
	return n, err
}

func (b *countingBody) Close() error { return nil }

// TestErrorBodyReadIsBounded: an error body is read up to maxErrorBody and no
// further, on every attempt. A 10 MB answer that is no envelope yields only a
// snippet, so reading it in full on each of four attempts buys nothing.
func TestErrorBodyReadIsBounded(t *testing.T) {
	big := strings.Repeat("x", 10<<20)
	var bodies []*countingBody
	c := New("", withHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		b := &countingBody{r: strings.NewReader(big)}
		bodies = append(bodies, b)
		return &http.Response{StatusCode: http.StatusBadGateway, Header: http.Header{}, Body: b, Request: r}, nil
	})}))
	c.retryDelays = []time.Duration{0, 0, 0}

	_, err := c.PullCommits(context.Background(), "o", "r", 1)
	wantAPIError(t, err, "502 "+strings.Repeat("x", maxSnippet))
	if len(bodies) != 4 {
		t.Fatalf("transport saw %d request(s), want 4", len(bodies))
	}
	for i, b := range bodies {
		if b.n > maxErrorBody {
			t.Fatalf("attempt %d read %d bytes of a %d-byte error body; the read must stop at %d", i+1, b.n, len(big), maxErrorBody)
		}
	}
}

// TestLongErrorEnvelopeKeepsItsMessage: a 422 listing many invalid fields is an
// envelope GitHub sends, far longer than the snippet. It must parse whole under
// maxErrorBody, wherever its "message" sits, or the message falls to raw JSON
// and rateLimited loses a "rate limit" message past the cut.
func TestLongErrorEnvelopeKeepsItsMessage(t *testing.T) {
	errorsOf := func(size int) string {
		const item = `{"resource":"Release","code":"custom","field":"tag_name","message":"tag_name is not a valid tag"}`
		return "[" + strings.TrimSuffix(strings.Repeat(item+",", size/(len(item)+1)+1), ",") + "]"
	}
	for name, body := range map[string]string{
		"message first":        `{"message":"Validation Failed","errors":` + errorsOf(10_000) + `}`,
		"message after errors": `{"errors":` + errorsOf(7_000) + `,"message":"Validation Failed"}`,
	} {
		t.Run(name, func(t *testing.T) {
			c := New("", withHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusUnprocessableEntity, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			})}))
			_, err := c.PullCommits(context.Background(), "o", "r", 1)
			wantAPIError(t, err, "422 Validation Failed")
		})
	}
}
