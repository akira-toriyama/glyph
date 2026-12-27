package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/akira-toriyama/glyph/v8/internal/core"
)

// aheadFake is one repository answered over both APIs from one model: REST
// the way commits/{sha}/pulls and pulls/{n}/commits answer, GraphQL the way
// the read-ahead's three queries were measured to (DESIGN §4, "The walk reads
// ahead"). A test asks the Client and the ReadAhead the same questions and
// compares what the port hands back, so the read-ahead is held to the reader
// it stands in front of, never to a second description of the answer.
type aheadFake struct {
	// pulls is commits/{sha}/pulls by sha. A sha absent here is one GitHub
	// does not hold: 422 over REST, a null object over GraphQL.
	pulls    map[string][]PullRef
	listings map[int][]Commit
	// bare is the shas whose merged pull GraphQL names no merge commit for.
	bare map[string]bool
	// lost is the listed commits object(oid:) does not hold.
	lost map[string]bool
	// refused is a private repository held by a token that may not read its
	// pulls: REST answers 403 (measured, DESIGN §6). GraphQL goes on answering
	// from the model, which is the answer nobody measured and the worst one
	// it could give: every commit, no pull, no error.
	refused bool
	// graphql, when set, is offered every POST with its ordinal, from 1, and
	// says whether it answered; the model answers the rest.
	graphql func(w http.ResponseWriter, n int) bool

	posts []string // each GraphQL query received, in order
	gets  []string // each REST path received, in order
}

var (
	aheadObjectField = regexp.MustCompile(`(c\d+):object\(oid:"([0-9a-f]+)"\)\{\.\.\.on Commit\{(associatedPullRequests|parents)`)
	aheadPullField   = regexp.MustCompile(`(p\d+):pullRequest\(number:(\d+)\)`)
)

func (f *aheadFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && r.URL.Path == "/graphql" {
		var in struct {
			Query     string            `json:"query"`
			Variables map[string]string `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Variables["owner"] != "o" || in.Variables["name"] != "r" {
			http.Error(w, `{"message":"bad query"}`, http.StatusBadRequest)
			return
		}
		f.posts = append(f.posts, in.Query)
		if f.graphql != nil && f.graphql(w, len(f.posts)) {
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"repository": f.answer(in.Query)}})
		return
	}
	f.gets = append(f.gets, r.URL.Path)
	if f.refused {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"message":"Resource not accessible by integration"}`)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/repos/o/r/")
	switch {
	case strings.HasPrefix(rest, "commits/") && strings.HasSuffix(rest, "/pulls"):
		pulls, known := f.pulls[strings.TrimSuffix(strings.TrimPrefix(rest, "commits/"), "/pulls")]
		if !known {
			w.WriteHeader(http.StatusUnprocessableEntity)
			fmt.Fprint(w, `{"message":"No commit found for SHA"}`)
			return
		}
		out := []map[string]any{}
		for _, p := range pulls {
			row := map[string]any{"number": p.Number, "merged_at": nil, "merge_commit_sha": p.MergeCommitSHA}
			if p.MergedAt != "" {
				row["merged_at"] = p.MergedAt
			}
			out = append(out, row)
		}
		_ = json.NewEncoder(w).Encode(out)
	case strings.HasPrefix(rest, "pulls/") && strings.HasSuffix(rest, "/commits"):
		n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "pulls/"), "/commits"))
		out := []map[string]any{}
		for _, c := range f.listings[n] {
			row := map[string]any{"sha": c.SHA, "author": nil, "parents": []map[string]string{},
				"commit": map[string]any{"message": c.Message, "author": map[string]string{"name": c.Author}}}
			if c.Login != "" {
				row["author"] = map[string]string{"login": c.Login}
			}
			for _, p := range c.Parents {
				row["parents"] = append(row["parents"].([]map[string]string), map[string]string{"sha": p})
			}
			out = append(out, row)
		}
		_ = json.NewEncoder(w).Encode(out)
	default:
		http.NotFound(w, r)
	}
}

// answer renders data.repository for one read-ahead query.
func (f *aheadFake) answer(query string) map[string]any {
	parents := map[string][]string{}
	for _, list := range f.listings {
		for _, c := range list {
			parents[c.SHA] = c.Parents
		}
	}
	repo := map[string]any{}
	for _, m := range aheadObjectField.FindAllStringSubmatch(query, -1) {
		alias, sha, field := m[1], m[2], m[3]
		if field == "parents" {
			ps, held := parents[sha]
			if !held || f.lost[sha] {
				repo[alias] = nil
				continue
			}
			nodes := []map[string]string{}
			for _, p := range ps[:min(len(ps), aheadParents)] {
				nodes = append(nodes, map[string]string{"oid": p})
			}
			repo[alias] = map[string]any{"parents": map[string]any{"totalCount": len(ps), "nodes": nodes}}
			continue
		}
		pulls, known := f.pulls[sha]
		if !known {
			repo[alias] = nil
			continue
		}
		nodes := []map[string]any{}
		for _, p := range pulls[:min(len(pulls), 2)] {
			node := map[string]any{"number": p.Number, "mergedAt": nil, "mergeCommit": nil}
			if p.MergedAt != "" {
				node["mergedAt"] = p.MergedAt
				if !f.bare[sha] {
					node["mergeCommit"] = map[string]string{"oid": p.MergeCommitSHA}
				}
			}
			nodes = append(nodes, node)
		}
		repo[alias] = map[string]any{"associatedPullRequests": map[string]any{"nodes": nodes}}
	}
	for _, m := range aheadPullField.FindAllStringSubmatch(query, -1) {
		n, _ := strconv.Atoi(m[2])
		list := f.listings[n]
		nodes := []map[string]any{}
		for _, c := range list[:min(len(list), aheadListing)] {
			author := map[string]any{"name": c.Author, "user": nil}
			if c.Login != "" {
				author["user"] = map[string]string{"login": c.Login}
			}
			nodes = append(nodes, map[string]any{"commit": map[string]any{"oid": c.SHA, "message": c.Message, "author": author}})
		}
		repo[m[1]] = map[string]any{"commits": map[string]any{
			"pageInfo": map[string]bool{"hasNextPage": len(list) > aheadListing}, "nodes": nodes}}
	}
	return repo
}

// oid is a full object id, the only spelling a batch names.
func oid(n int) string { return fmt.Sprintf("%040x", n) }

// aheadClients is the fake behind a Client holding token, and a ReadAhead over
// a second Client of the same fake, with every warning it gives recorded.
func aheadClients(t *testing.T, f *aheadFake, token string) (*Client, *ReadAhead, *[]string) {
	t.Helper()
	c := newClient(t, token, f.ServeHTTP)
	var warned []string
	ahead := NewReadAhead(c, func(format string, a ...any) { warned = append(warned, fmt.Sprintf(format, a...)) })
	return c, ahead, &warned
}

// merged is one merged pull as commits/{sha}/pulls lists it.
func merged(number int, mergeSHA string) PullRef {
	return PullRef{Number: number, MergedAt: "2026-12-27T10:01:09Z", MergeCommitSHA: mergeSHA}
}

// TestReadAheadAnswersWhatTheClientAnswers asks the read-ahead and the plain
// client every question of one range and requires the same answers, value for
// value and failure for failure — and requires each shape the batches must
// not answer to have gone out as the REST request it always was. The shapes
// are the walk's: a squash's merge point, a direct push, a rebase's covered
// commit, a merge commit's listing with a two-parent commit and a root
// commit, a bot's login and a commit GitHub maps to no account. The range
// opens on a direct push, the question REST answers itself
// (TestReadAheadLeavesTheFirstQuestionToREST).
func TestReadAheadAnswersWhatTheClientAnswers(t *testing.T) {
	long := make([]Commit, aheadListing+1)
	for i := range long {
		long[i] = Commit{SHA: oid(0x5000 + i), Author: "a", Message: "m", Recorded: "m", Parents: []string{oid(0x4fff + i)}}
	}
	octopus := make([]string, aheadParents+1)
	for i := range octopus {
		octopus[i] = oid(0x6000 + i)
	}
	f := &aheadFake{
		pulls: map[string][]PullRef{
			oid(1): {merged(11, oid(1))},                      // a squash's merge point
			oid(2): {},                                        // a direct push
			oid(3): {merged(12, oid(4))},                      // covered: a rebase's earlier commit
			oid(4): {merged(12, oid(4))},                      // that rebase's merge point
			oid(5): {merged(13, oid(5))},                      // a merge point whose listing is over a page
			oid(6): {merged(14, oid(6))},                      // a merge point whose listing holds an octopus merge
			oid(7): {merged(15, oid(7)), merged(16, oid(7))},  // two pulls: their order is GitHub's
			oid(8): {{Number: 17, MergeCommitSHA: oid(0x99)}}, // an open pull
			oid(9): {merged(18, oid(9))},                      // merged, and GraphQL names no merge commit
			// oid(10) is unknown to GitHub.
			oid(11): {merged(19, oid(11))}, // a merge point whose listing holds a commit GraphQL lacks
			oid(12): {},                    // the range's first commit, a direct push
		},
		listings: map[int][]Commit{
			11: {
				{SHA: oid(0x101), Author: "akira-toriyama", Login: "akira-toriyama", Parents: []string{oid(0x100)}, Message: ":bug:~ fix\n\nbody", Recorded: ":bug:~ fix\n\nbody"},
				{SHA: oid(0x102), Author: "dependabot[bot]", Login: "dependabot[bot]", Parents: []string{oid(0x101)}, Message: "bump", Recorded: "bump"},
			},
			12: {
				{SHA: oid(0x201), Author: "No Account", Message: "root", Recorded: "root"},
				{SHA: oid(0x202), Author: "a", Login: "a", Parents: []string{oid(0x201), oid(0x100)}, Message: "Merge", Recorded: "Merge"},
			},
			13: long,
			14: {{SHA: oid(0x301), Author: "a", Parents: octopus, Message: "octopus", Recorded: "octopus"}},
			18: {{SHA: oid(0x401), Author: "a", Parents: []string{oid(0x100)}, Message: "m", Recorded: "m"}},
			19: {{SHA: oid(0x501), Author: "a", Parents: []string{oid(0x100)}, Message: "m", Recorded: "m"}},
		},
		bare: map[string]bool{oid(9): true},
		lost: map[string]bool{oid(0x501): true},
	}
	plain, ahead, warned := aheadClients(t, f, "token")
	ctx := context.Background()
	shas := []string{oid(12)}
	for i := 1; i <= 11; i++ {
		shas = append(shas, oid(i))
	}

	type answer struct {
		Pulls   []PullRef
		Unknown bool
		Failed  bool
	}
	ask := func(p interface {
		CommitPulls(context.Context, string, string, string) ([]PullRef, error)
	}, sha string) answer {
		pulls, err := p.CommitPulls(ctx, "o", "r", sha)
		return answer{pulls, IsCommitUnknown(err), err != nil}
	}
	want := map[string]answer{}
	wantList := map[int][]Commit{}
	for _, sha := range shas {
		want[sha] = ask(plain, sha)
	}
	for n := range f.listings {
		list, err := plain.PullCommits(ctx, "o", "r", n)
		if err != nil {
			t.Fatalf("the plain client's listing of #%d: %v", n, err)
		}
		wantList[n] = list
	}
	f.gets, f.posts = nil, nil

	ahead.Expect("o", "r", shas)
	if len(f.posts)+len(f.gets) != 0 {
		t.Fatalf("Expect sent %d requests, want none: a batch goes out with the first question it covers", len(f.posts)+len(f.gets))
	}
	for _, sha := range shas {
		if got := ask(ahead, sha); !reflect.DeepEqual(got, want[sha]) {
			t.Errorf("CommitPulls(%s) read ahead = %+v, want the client's own %+v", sha[36:], got, want[sha])
		}
	}
	for n, wantCommits := range wantList {
		got, err := ahead.PullCommits(ctx, "o", "r", n)
		if err != nil || !reflect.DeepEqual(got, wantCommits) {
			t.Errorf("PullCommits(#%d) read ahead = %+v, %v; want the client's own %+v", n, got, err, wantCommits)
		}
	}
	if len(*warned) != 0 {
		t.Errorf("a batch that answered warned: %q", *warned)
	}
	// One batch: its associations, its listings, and the parents of the
	// commits the whole listings hold.
	if len(f.posts) != 3 {
		t.Errorf("the batch took %d GraphQL requests, want 3 (associations, listings, parents):\n%s", len(f.posts), strings.Join(f.posts, "\n"))
	}
	wantGets := []string{
		"/repos/o/r/commits/" + oid(12) + "/pulls", // the repository's first question
		"/repos/o/r/commits/" + oid(7) + "/pulls",  // two pulls
		"/repos/o/r/commits/" + oid(8) + "/pulls",  // an open pull
		"/repos/o/r/commits/" + oid(9) + "/pulls",  // no merge commit named
		"/repos/o/r/commits/" + oid(10) + "/pulls", // unknown: the 422 is REST's to give
		"/repos/o/r/pulls/13/commits",              // over a page
		"/repos/o/r/pulls/14/commits",              // more parents than a page
		"/repos/o/r/pulls/18/commits",              // its merge point went to REST, so nothing listed it ahead
		"/repos/o/r/pulls/19/commits",              // a listed commit GraphQL did not hold
	}
	gotGets := slices.Sorted(slices.Values(f.gets))
	slices.Sort(wantGets)
	if !reflect.DeepEqual(gotGets, wantGets) {
		t.Errorf("the read-ahead left these to REST:\n  %s\nwant exactly the shapes a batch must not answer:\n  %s", strings.Join(gotGets, "\n  "), strings.Join(wantGets, "\n  "))
	}
}

// aheadRange is a fake of n direct pushes and their shas, oldest first.
func aheadRange(n int) (*aheadFake, []string) {
	f := &aheadFake{pulls: map[string][]PullRef{}}
	shas := make([]string, n)
	for i := range shas {
		shas[i] = oid(i + 1)
		f.pulls[shas[i]] = []PullRef{}
	}
	return f, shas
}

// TestReadAheadReadsABatchAtATime: a batch goes out with the first question
// it covers and holds aheadBatch commits, so a range costs a request per
// batch and a walk that stops early never paid for the rest. The first
// question is REST's and is in no batch.
func TestReadAheadReadsABatchAtATime(t *testing.T) {
	f, shas := aheadRange(aheadBatch*2 + 50)
	_, ahead, _ := aheadClients(t, f, "token")
	ctx := context.Background()
	ahead.Expect("o", "r", shas)
	for i, sha := range shas[:aheadBatch+2] {
		if _, err := ahead.CommitPulls(ctx, "o", "r", sha); err != nil {
			t.Fatal(err)
		}
		if want := (i + aheadBatch - 1) / aheadBatch; len(f.posts) != want {
			t.Fatalf("after question %d the read-ahead had sent %d batches, want %d", i+1, len(f.posts), want)
		}
	}
	if len(f.gets) != 1 {
		t.Fatalf("%d questions went out as requests, want the first alone: %v", len(f.gets), f.gets)
	}
}

// TestReadAheadHandsAnAnswerOutOnce: a question asked again is a request, as
// it was before there was a batch — the read-ahead holds answers for the
// questions announced, not a cache the walk's own ledgers would have to know
// about.
func TestReadAheadHandsAnAnswerOutOnce(t *testing.T) {
	f, shas := aheadRange(4)
	_, ahead, _ := aheadClients(t, f, "token")
	ctx := context.Background()
	ahead.Expect("o", "r", shas)
	for _, sha := range []string{shas[0], shas[1], shas[1]} {
		if _, err := ahead.CommitPulls(ctx, "o", "r", sha); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"/repos/o/r/commits/" + shas[0] + "/pulls", "/repos/o/r/commits/" + shas[1] + "/pulls"}
	if len(f.posts) != 1 || !slices.Equal(f.gets, want) {
		t.Fatalf("a commit asked about twice after the first: %d batches and the requests %v, want 1 and %v", len(f.posts), f.gets, want)
	}
}

// TestReadAheadAsksOneQuestionAsOneRequest: a batch never costs less than
// the one request a single question is, so the one commit left after the
// first is a request too.
func TestReadAheadAsksOneQuestionAsOneRequest(t *testing.T) {
	f, shas := aheadRange(2)
	_, ahead, _ := aheadClients(t, f, "token")
	ahead.Expect("o", "r", shas)
	for _, sha := range shas {
		if _, err := ahead.CommitPulls(context.Background(), "o", "r", sha); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.posts) != 0 || len(f.gets) != 2 {
		t.Fatalf("two announced commits took %d batches and %d requests, want 0 and 2", len(f.posts), len(f.gets))
	}
}

// TestReadAheadLeavesTheFirstQuestionToREST: no batch goes out before REST
// has answered one question of the repository. A private repository answers
// 403 to a token that may not read its pulls, and the walk exits 4 on that
// at its first commit (DESIGN §6). What GraphQL answers that token is not
// measured, so the fake gives the answer that would cost the most: no pull
// for any commit, and no error. Read ahead, that is a release computed from
// squash subjects under a run that used to fail.
func TestReadAheadLeavesTheFirstQuestionToREST(t *testing.T) {
	f, shas := aheadRange(5)
	f.refused = true
	_, ahead, warned := aheadClients(t, f, "token")
	ctx := context.Background()
	ahead.Expect("o", "r", shas)
	// The walk stops at the first failure. Every commit is asked about here, so
	// that a second question is shown to be REST's as well.
	for _, sha := range shas {
		pulls, err := ahead.CommitPulls(ctx, "o", "r", sha)
		if pulls != nil {
			t.Fatalf("CommitPulls(%s) for a token REST refuses = %v, want no answer", sha[36:], pulls)
		}
		wantAPIError(t, err, "403 Resource not accessible by integration")
	}
	if len(f.posts) != 0 || len(*warned) != 0 {
		t.Fatalf("a token REST refuses: %d batches and the warnings %q, want none of either", len(f.posts), *warned)
	}

	// The same range once REST answers: the first question proves the token,
	// and the rest share a batch.
	f.refused, f.gets = false, nil
	for _, sha := range shas {
		if _, err := ahead.CommitPulls(ctx, "o", "r", sha); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.posts) != 1 || len(f.gets) != 1 {
		t.Fatalf("once REST answered: %d batches and %d requests, want 1 and 1", len(f.posts), len(f.gets))
	}
}

// TestReadAheadNeedsACredential: GraphQL answers no anonymous request, where
// REST reads a public repository without a token — so a client without one
// reads nothing ahead, and never spends a request finding that out.
func TestReadAheadNeedsACredential(t *testing.T) {
	f, shas := aheadRange(5)
	_, ahead, warned := aheadClients(t, f, "")
	ahead.Expect("o", "r", shas)
	for _, sha := range shas {
		if _, err := ahead.CommitPulls(context.Background(), "o", "r", sha); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.posts) != 0 || len(f.gets) != 5 || len(*warned) != 0 {
		t.Fatalf("without a token: %d batches, %d requests, warnings %q; want 0, 5 and none", len(f.posts), len(f.gets), *warned)
	}
}

// TestReadAheadFailedBatchCostsRequestsNotAnswers: a batch GitHub fails —
// here the 200 it documents for a request past the rate limit, an errors
// entry beside data — is said once, turns the read-ahead off for the rest of
// the run, and leaves every question to the request it always was. Nothing of
// the failed answer is used, the fields that did come back included.
func TestReadAheadFailedBatchCostsRequestsNotAnswers(t *testing.T) {
	f, shas := aheadRange(aheadBatch + 5)
	// The batch's first commit, c0 in the answer below: the range's own first
	// is REST's.
	f.pulls[shas[1]] = []PullRef{merged(7, shas[1])}
	f.graphql = func(w http.ResponseWriter, _ int) bool {
		fmt.Fprint(w, `{"data":{"repository":{"c0":{"associatedPullRequests":{"nodes":[]}}}},"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded for installation ID 1."}]}`)
		return true
	}
	_, ahead, warned := aheadClients(t, f, "token")
	ctx := context.Background()
	ahead.Expect("o", "r", shas)
	for _, sha := range shas {
		pulls, err := ahead.CommitPulls(ctx, "o", "r", sha)
		if err != nil {
			t.Fatal(err)
		}
		if want := len(f.pulls[sha]); len(pulls) != want {
			t.Fatalf("CommitPulls(%s) after a failed batch = %v, want REST's %d pull(s)", sha[36:], pulls, want)
		}
	}
	if len(f.posts) != 1 {
		t.Errorf("after one failed batch the read-ahead sent %d, want no second", len(f.posts))
	}
	if len(f.gets) != len(shas) {
		t.Errorf("%d of %d questions went out as requests, want all of them", len(f.gets), len(shas))
	}
	if len(*warned) != 1 || !strings.Contains((*warned)[0], "API rate limit exceeded") || !strings.Contains((*warned)[0], "changes no answer") {
		t.Errorf("a failed batch must be said once, with GitHub's reason and what it costs; got %q", *warned)
	}
}

// TestReadAheadFailedListingsKeepTheAssociations: the associations a batch
// read are the answers to its first request, whole; the listings failing
// after them takes nothing back.
func TestReadAheadFailedListingsKeepTheAssociations(t *testing.T) {
	f, shas := aheadRange(3)
	f.pulls[shas[1]] = []PullRef{merged(7, shas[1])}
	f.pulls[shas[2]] = []PullRef{merged(8, shas[2])}
	f.listings = map[int][]Commit{7: {{SHA: oid(0x71), Author: "a"}}, 8: {{SHA: oid(0x81), Author: "a"}}}
	_, ahead, warned := aheadClients(t, f, "token")
	ctx := context.Background()
	ahead.Expect("o", "r", shas)
	if _, err := ahead.CommitPulls(ctx, "o", "r", shas[0]); err != nil {
		t.Fatal(err)
	}
	f.gets = nil
	// The second request of the batch — the listings — is the one that fails.
	f.graphql = func(w http.ResponseWriter, n int) bool {
		if n == 2 {
			w.WriteHeader(http.StatusBadGateway)
		}
		return n == 2
	}
	for i, sha := range shas[1:] {
		pulls, err := ahead.CommitPulls(ctx, "o", "r", sha)
		if err != nil || len(pulls) != 1 || pulls[0].Number != 7+i {
			t.Fatalf("CommitPulls(%s) = %v, %v; want #%d", sha[36:], pulls, err, 7+i)
		}
	}
	if len(f.gets) != 0 {
		t.Errorf("the associations went out again as %v, want them kept from the batch", f.gets)
	}
	if list, err := ahead.PullCommits(ctx, "o", "r", 7); err != nil || len(list) != 1 {
		t.Fatalf("PullCommits(#7) after the listings failed = %v, %v; want REST's listing", list, err)
	}
	if len(*warned) != 1 || !strings.Contains((*warned)[0], "502") {
		t.Errorf("the failed listings must be said once, with the status; got %q", *warned)
	}
}

// TestReadAheadInterruptIsNotAWarning: the user's own abort is carried out by
// the request that follows the batch, as itself — a warning about cost
// beside it would describe a run that is not going on.
func TestReadAheadInterruptIsNotAWarning(t *testing.T) {
	f, shas := aheadRange(4)
	_, ahead, warned := aheadClients(t, f, "token")
	ctx, cancel := context.WithCancel(context.Background())
	ahead.Expect("o", "r", shas)
	if _, err := ahead.CommitPulls(ctx, "o", "r", shas[0]); err != nil {
		t.Fatal(err)
	}
	cancel()
	_, err := ahead.CommitPulls(ctx, "o", "r", shas[1])
	if !core.IsInterrupted(err) {
		t.Fatalf("CommitPulls under a canceled context = %v, want the interrupt", err)
	}
	if len(*warned) != 0 {
		t.Fatalf("an interrupt was warned about: %q", *warned)
	}
}

// TestReadAheadServesOneRepository: an announcement for another repository
// starts over, and a question about a repository that was not announced is
// the client's own.
func TestReadAheadServesOneRepository(t *testing.T) {
	f, shas := aheadRange(4)
	_, ahead, _ := aheadClients(t, f, "token")
	ctx := context.Background()
	ahead.Expect("o", "r", shas)
	for _, sha := range shas[:2] {
		if _, err := ahead.CommitPulls(ctx, "o", "r", sha); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.posts) != 1 {
		t.Fatalf("the second question sent %d batches, want the one that holds the answer asked for below", len(f.posts))
	}
	ahead.Expect("o", "other", shas)
	f.gets = nil
	if _, err := ahead.CommitPulls(ctx, "o", "r", shas[2]); err != nil {
		t.Fatal(err)
	}
	if len(f.gets) != 1 {
		t.Fatalf("an answer read ahead for o/r was handed out after the reader moved to o/other; requests: %v", f.gets)
	}
}

// TestGraphQLURLSitsBesideTheRESTBase: api.github.com serves GraphQL at
// /graphql; GitHub Enterprise Server serves REST at /api/v3 and GraphQL at
// /api/graphql (docs.github.com, "Forming calls with GraphQL").
func TestGraphQLURLSitsBesideTheRESTBase(t *testing.T) {
	for base, want := range map[string]string{
		"https://api.github.com":      "https://api.github.com/graphql",
		"https://ghe.example/api/v3":  "https://ghe.example/api/graphql",
		"https://ghe.example/api/v3/": "https://ghe.example/api/graphql",
		"http://127.0.0.1:8080":       "http://127.0.0.1:8080/graphql",
	} {
		if got := New("", WithBaseURL(base)).graphqlURL(); got != want {
			t.Errorf("graphqlURL over %s = %s, want %s", base, got, want)
		}
	}
}

// TestLiveFireReadAheadAnswersWhatRESTAnswers is the live oracle for the
// read-ahead: every fake above renders GraphQL the way it was measured to
// answer once, and this asks the real API both ways about the sandbox's last
// commits and requires one answer. The day it goes red, a batch's shape no
// longer has the REST twin the read-ahead takes it for.
func TestLiveFireReadAheadAnswersWhatRESTAnswers(t *testing.T) {
	c, owner, name := liveClient(t)
	ctx := context.Background()
	var page []struct {
		SHA string `json:"sha"`
	}
	if _, err := c.get(ctx, fmt.Sprintf("%s/repos/%s/%s/commits?per_page=60", c.baseURL, owner, name), &page); err != nil {
		t.Fatalf("listing the sandbox's commits: %v", err)
	}
	var shas []string
	for _, c := range slices.Backward(page) {
		shas = append(shas, c.SHA)
	}
	ahead := NewReadAhead(c, func(format string, a ...any) { t.Errorf("the read-ahead warned: "+format, a...) })
	ahead.Expect(owner, name, shas)
	listed := 0
	for _, sha := range shas {
		want, werr := c.CommitPulls(ctx, owner, name, sha)
		got, gerr := ahead.CommitPulls(ctx, owner, name, sha)
		if (werr != nil) != (gerr != nil) || !reflect.DeepEqual(got, want) {
			t.Errorf("CommitPulls(%.7s): read ahead %+v, %v; REST %+v, %v", sha, got, gerr, want, werr)
		}
		for _, p := range want {
			if p.MergedAt == "" || p.MergeCommitSHA != sha {
				continue
			}
			wantList, werr := c.PullCommits(ctx, owner, name, p.Number)
			gotList, gerr := ahead.PullCommits(ctx, owner, name, p.Number)
			if werr != nil || gerr != nil || !reflect.DeepEqual(gotList, wantList) {
				t.Errorf("PullCommits(#%d): read ahead %+v, %v; REST %+v, %v", p.Number, gotList, gerr, wantList, werr)
			}
			listed++
		}
	}
	if listed == 0 {
		t.Fatalf("no merge point among the last %d commits of %s/%s — the listings were compared vacuously", len(shas), owner, name)
	}
	if len(ahead.pulls) != 0 {
		t.Logf("%d answers read ahead were never asked for", len(ahead.pulls))
	}
}
