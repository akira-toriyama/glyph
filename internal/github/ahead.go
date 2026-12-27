package github

// This file is the read-ahead in front of the release walk's two questions —
// which merged pull a commit belongs to (CommitPulls) and what that pull lists
// (PullCommits). The walk asks them one commit at a time, a request each, and
// a range of 390 commits cost 715 requests against a budget of 1,000 an hour
// (DESIGN §4, "The walk reads ahead"). ReadAhead is told the commits the walk
// is about to ask about (Expect) and fetches a batch of their answers in a
// few GraphQL requests, then hands each answer out when its question comes.
//
// REST stays the reader of record. A question is answered from a batch only
// when GraphQL's answer has a shape whose REST twin was measured equal field
// for field; every other shape, and every question no batch covered, goes
// out as the request it always was. So the walk reads the same values through
// the port either way, and a batch that fails costs requests, never an
// answer. No batch goes out before REST has answered one question of the
// repository, so a token REST refuses fails the walk at its first commit.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/akira-toriyama/glyph/v8/internal/core"
)

const (
	// aheadBatch is how many commits one batch covers, and how many
	// objects one GraphQL request names. GitHub prices a request by the
	// connections it opens, a point per hundred, so a batch is one point for
	// its associations, one for its listings and one per hundred listed commits
	// for their parents (GraphQL's own rateLimit{cost}, 2026-12-27) — of the
	// 1,000 points an hour a workflow's token has beside its 1,000 REST
	// requests.
	aheadBatch = 100
	// aheadMin is the fewest questions worth a batch: one question is one
	// REST request, and a batch never costs less than one.
	aheadMin = 2
	// aheadListing is the page a batch reads of each pull's listing. A pull
	// listing more is left to PullCommits, which pages to GitHub's cap.
	aheadListing = 100
	// aheadParents is the page a batch reads of each listed commit's parents.
	// A commit with more — an octopus merge past ten — leaves its pull to
	// PullCommits.
	aheadParents = 10
)

// ReadAhead is the Client as the release walk reads it, with the answers to
// CommitPulls and PullCommits fetched a batch ahead of the questions. It is
// one walk's reader: not safe for concurrent use, and it serves one repository
// at a time.
type ReadAhead struct {
	c     *Client
	warnf func(format string, a ...any)

	owner, repo string
	// readable is set by the first question of this repository the client
	// answered with its own request. No batch goes out before it. A private
	// repository answers 403 over REST to a token that may not read its pulls,
	// and the walk exits 4 on that (DESIGN §6, "`release.yml` declares
	// `pull-requests: read`"). What GraphQL answers that token is not
	// measured, and an empty list beside no error would read every commit as
	// a direct push.
	readable bool
	// plan is every sha Expect announced, in the order the questions will
	// come; at is each one's first position, and read marks the positions a
	// batch has covered, answered or not.
	plan []string
	at   map[string]int
	read []bool
	// pulls and lists are the answers read ahead and not yet handed out. An
	// answer is handed out once: a question asked again goes out as a request,
	// as it did before there was a batch.
	pulls map[string][]PullRef
	lists map[int][]Commit
	// off is set by the first batch that fails: the rest of the run asks one
	// request per question.
	off bool
}

// NewReadAhead wraps c. warnf is where a failed batch is said, once: the
// failure changes what the run costs, and a cost nobody is told about is found
// only when the rate limit answers.
func NewReadAhead(c *Client, warnf func(format string, a ...any)) *ReadAhead {
	return &ReadAhead{c: c, warnf: warnf, at: map[string]int{}, pulls: map[string][]PullRef{}, lists: map[int][]Commit{}}
}

// Expect announces the commits CommitPulls is about to be asked about in
// owner/repo, in order. It sends nothing: a batch goes out when the first
// question it covers is asked, so a walk that stops early never paid for the
// rest. Announcements add up — a walk announces its range, then each window it
// reads back behind the base — and a sha announced twice keeps its first
// position. Another repository starts over.
func (a *ReadAhead) Expect(owner, repo string, shas []string) {
	if owner != a.owner || repo != a.repo {
		a.owner, a.repo = owner, repo
		a.readable = false
		a.plan, a.read = nil, nil
		clear(a.at)
		clear(a.pulls)
		clear(a.lists)
	}
	for _, sha := range shas {
		if _, announced := a.at[sha]; announced || !isObjectID(sha) {
			continue
		}
		a.at[sha] = len(a.plan)
		a.plan = append(a.plan, sha)
		a.read = append(a.read, false)
	}
}

// CommitPulls is Client.CommitPulls, answered from a batch when one covers
// sha and holds an answer for it. The batch is read here, on the first
// question it covers. Everything else is the client's own request, with the
// client's own failures — the 422 IsCommitUnknown reads among them, since a
// sha GraphQL does not know is never answered from a batch. The repository's
// first question is the client's own too, and so is each one after it until
// the client answers one (readable).
func (a *ReadAhead) CommitPulls(ctx context.Context, owner, repo, sha string) ([]PullRef, error) {
	if owner != a.owner || repo != a.repo {
		return a.c.CommitPulls(ctx, owner, repo, sha)
	}
	if !a.readable {
		pulls, err := a.c.CommitPulls(ctx, owner, repo, sha)
		a.readable = err == nil
		return pulls, err
	}
	if i, announced := a.at[sha]; announced && !a.read[i] {
		a.batch(ctx, i)
	}
	if pulls, ok := a.pulls[sha]; ok {
		delete(a.pulls, sha)
		return pulls, nil
	}
	return a.c.CommitPulls(ctx, owner, repo, sha)
}

// PullCommits is Client.PullCommits, answered from the batch that read the
// pull's merge point when that batch listed the pull whole.
func (a *ReadAhead) PullCommits(ctx context.Context, owner, repo string, number int) ([]Commit, error) {
	if owner == a.owner && repo == a.repo {
		if list, ok := a.lists[number]; ok {
			delete(a.lists, number)
			return list, nil
		}
	}
	return a.c.PullCommits(ctx, owner, repo, number)
}

// CommitFiles is Client.CommitFiles: GraphQL lists no commit's files, so there
// is nothing to read ahead.
func (a *ReadAhead) CommitFiles(ctx context.Context, owner, repo, sha string) ([]string, bool, error) {
	return a.c.CommitFiles(ctx, owner, repo, sha)
}

// batch reads ahead from plan position i: the associations of the next
// aheadBatch commits no batch has covered, then the listings of the pulls
// those commits merged — the two questions the walk asks of a merge point, in
// the order it asks them (DESIGN §4). The positions are marked covered before
// anything is sent, so a batch that fails or leaves a sha unanswered is never
// read twice.
//
// Nothing is read ahead without a credential, which GraphQL requires where
// REST reads a public repository anonymously, nor for fewer than aheadMin
// questions.
func (a *ReadAhead) batch(ctx context.Context, i int) {
	var shas []string
	for ; i < len(a.plan) && len(shas) < aheadBatch; i++ {
		if !a.read[i] {
			a.read[i] = true
			shas = append(shas, a.plan[i])
		}
	}
	if a.off || a.c.token == "" || len(shas) < aheadMin {
		return
	}
	pulls, err := a.c.commitPullsAhead(ctx, a.owner, a.repo, shas)
	if err != nil {
		a.fail(ctx, len(shas), err)
		return
	}
	maps.Copy(a.pulls, pulls)
	// The pull a commit merged is the one the walk lists next: merged, and its
	// merge commit is that commit (walk's mergedPullFor). A guess is all this
	// is — a listing nobody asks for is dropped with the reader, and one asked
	// for and not read ahead is PullCommits' own request.
	var numbers []int
	for _, sha := range shas {
		for _, p := range pulls[sha] {
			if _, listed := a.lists[p.Number]; p.MergeCommitSHA == sha && !listed && !slices.Contains(numbers, p.Number) {
				numbers = append(numbers, p.Number)
			}
		}
	}
	if len(numbers) < aheadMin {
		return
	}
	lists, err := a.c.pullCommitsAhead(ctx, a.owner, a.repo, numbers)
	if err != nil {
		a.fail(ctx, len(shas), err)
		return
	}
	maps.Copy(a.lists, lists)
}

// fail turns the read-ahead off for the rest of the run and says so, once. An
// interrupt is not said: the request that follows carries it out as itself.
func (a *ReadAhead) fail(ctx context.Context, commits int, err error) {
	a.off = true
	if core.IsInterrupted(err) || ctx.Err() != nil {
		return
	}
	a.warnf("GitHub could not be asked about %d commits in one request (%v) — the rest of this run asks about one commit per request, which changes no answer and spends more of the token's rate limit", commits, err)
}

// isObjectID reports whether s is a full git object id as git prints it, the
// one spelling a batch writes into its query unescaped.
func isObjectID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool { return (r < '0' || r > '9') && (r < 'a' || r > 'f') })
}

// aheadObject is repository.object(oid:) as a batch reads it: nil for a sha
// GitHub does not hold, and with neither connection for an object that is no
// commit.
type aheadObject struct {
	Associated *struct {
		Nodes []struct {
			Number      int    `json:"number"`
			MergedAt    string `json:"mergedAt"`
			MergeCommit *struct {
				OID string `json:"oid"`
			} `json:"mergeCommit"`
		} `json:"nodes"`
	} `json:"associatedPullRequests"`
	Parents *struct {
		TotalCount int `json:"totalCount"`
		Nodes      []struct {
			OID string `json:"oid"`
		} `json:"nodes"`
	} `json:"parents"`
}

// aheadPull is repository.pullRequest(number:) as a batch reads it.
type aheadPull struct {
	Commits struct {
		PageInfo struct {
			HasNextPage bool `json:"hasNextPage"`
		} `json:"pageInfo"`
		Nodes []struct {
			Commit struct {
				OID     string `json:"oid"`
				Message string `json:"message"`
				Author  *struct {
					Name string `json:"name"`
					User *struct {
						Login string `json:"login"`
					} `json:"user"`
				} `json:"author"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"commits"`
}

// commitPullsAhead answers CommitPulls for many commits in one request, and
// only for the commits whose answer has one of the two shapes measured equal
// to REST's (DESIGN §4): no pull at all, or exactly one pull, merged, with its
// merge commit named. A sha GitHub does not hold, an object that is no commit,
// a second associated pull (whose order is GitHub's, and decides which pull
// claims a commit) and an unmerged one are left out, for CommitPulls to ask.
func (c *Client) commitPullsAhead(ctx context.Context, owner, repo string, shas []string) (map[string][]PullRef, error) {
	var q strings.Builder
	for i, sha := range shas {
		fmt.Fprintf(&q, `c%d:object(oid:"%s"){...on Commit{associatedPullRequests(first:2){nodes{number mergedAt mergeCommit{oid}}}}}`, i, sha)
	}
	objects, err := graphqlObjects[aheadObject](ctx, c, owner, repo, q.String())
	if err != nil {
		return nil, err
	}
	answered := make(map[string][]PullRef, len(shas))
	for i, sha := range shas {
		o := objects[fmt.Sprintf("c%d", i)]
		if o == nil || o.Associated == nil {
			continue
		}
		switch nodes := o.Associated.Nodes; {
		case len(nodes) == 0:
			answered[sha] = []PullRef{}
		case len(nodes) == 1 && nodes[0].MergedAt != "" && nodes[0].MergeCommit != nil:
			answered[sha] = []PullRef{{Number: nodes[0].Number, MergedAt: nodes[0].MergedAt, MergeCommitSHA: nodes[0].MergeCommit.OID}}
		}
	}
	return answered, nil
}

// pullCommitsAhead answers PullCommits for many pulls: one request for their
// listings, then one per aheadBatch listed commits for the parents, which
// GraphQL offers only as a connection per commit — asked inside the listing it
// is priced per commit the page COULD hold, a hundred times what this costs.
// A pull is answered only when its listing came back whole: at most one page,
// every commit with an author and with all its parents. Anything else is left
// out, for PullCommits to ask.
func (c *Client) pullCommitsAhead(ctx context.Context, owner, repo string, numbers []int) (map[int][]Commit, error) {
	var q strings.Builder
	for _, n := range numbers {
		fmt.Fprintf(&q, `p%d:pullRequest(number:%d){commits(first:%d){pageInfo{hasNextPage}nodes{commit{oid message author{name user{login}}}}}}`, n, n, aheadListing)
	}
	pulls, err := graphqlObjects[aheadPull](ctx, c, owner, repo, q.String())
	if err != nil {
		return nil, err
	}
	// A listing with a next page is not the pull: PullCommits pages it.
	paged := func(p *aheadPull) bool { return p == nil || p.Commits.PageInfo.HasNextPage }
	var oids []string
	seen := map[string]bool{}
	for _, n := range numbers {
		p := pulls[fmt.Sprintf("p%d", n)]
		if paged(p) {
			continue
		}
		for _, node := range p.Commits.Nodes {
			if oid := node.Commit.OID; isObjectID(oid) && !seen[oid] {
				seen[oid] = true
				oids = append(oids, oid)
			}
		}
	}
	parents := make(map[string][]string, len(oids))
	for chunk := range slices.Chunk(oids, aheadBatch) {
		q.Reset()
		for i, oid := range chunk {
			fmt.Fprintf(&q, `c%d:object(oid:"%s"){...on Commit{parents(first:%d){totalCount nodes{oid}}}}`, i, oid, aheadParents)
		}
		objects, err := graphqlObjects[aheadObject](ctx, c, owner, repo, q.String())
		if err != nil {
			return nil, err
		}
		for i, oid := range chunk {
			o := objects[fmt.Sprintf("c%d", i)]
			if o == nil || o.Parents == nil || o.Parents.TotalCount != len(o.Parents.Nodes) {
				continue
			}
			// nil for a root commit, as PullCommits leaves it.
			var ps []string
			for _, p := range o.Parents.Nodes {
				ps = append(ps, p.OID)
			}
			parents[oid] = ps
		}
	}
	answered := make(map[int][]Commit, len(numbers))
pulls:
	for _, n := range numbers {
		p := pulls[fmt.Sprintf("p%d", n)]
		if paged(p) {
			continue
		}
		list := make([]Commit, len(p.Commits.Nodes))
		for i, node := range p.Commits.Nodes {
			ps, whole := parents[node.Commit.OID]
			if !whole || node.Commit.Author == nil {
				continue pulls
			}
			list[i] = Commit{
				SHA:      node.Commit.OID,
				Author:   node.Commit.Author.Name,
				Parents:  ps,
				Message:  node.Commit.Message,
				Recorded: node.Commit.Message,
			}
			if node.Commit.Author.User != nil {
				list[i].Login = node.Commit.Author.User.Login
			}
		}
		answered[n] = list
	}
	return answered, nil
}

// graphqlURL is the GraphQL endpoint beside the REST base: api.github.com
// serves it at /graphql, and GitHub Enterprise Server at /api/graphql beside
// its REST root /api/v3. It is on the base's origin either way, so the
// credential travels nowhere new (nextPage).
func (c *Client) graphqlURL() string {
	if root, ok := strings.CutSuffix(c.baseURL, "/v3"); ok {
		return root + "/graphql"
	}
	return c.baseURL + "/graphql"
}

// graphqlObjects sends one query of aliased fields under repository(owner:,
// name:) and returns them by alias, nil for a field GitHub answered null. Any
// entry in the answer's errors fails the whole request, the fields that did
// come back included. GitHub answers 200 with the fields it could resolve and
// an errors entry for each it could not (measured 2026-12-27, a pull number
// that does not exist), and documents the same 200 for a request past the rate
// limit (docs.github.com, "Rate limits and node limits for the GraphQL API"):
// an error beside data says the data is not all of what was asked, and a
// batch is no place to work out which part to trust. The failure never
// carries a status out: no caller reads one off this endpoint.
func graphqlObjects[T any](ctx context.Context, c *Client, owner, repo, fields string) (map[string]*T, error) {
	payload, err := json.Marshal(struct {
		Query     string            `json:"query"`
		Variables map[string]string `json:"variables"`
	}{
		Query:     "query($owner:String!,$name:String!){repository(owner:$owner,name:$name){" + fields + "}}",
		Variables: map[string]string{"owner": owner, "name": repo},
	})
	if err != nil {
		return nil, core.APIf("github: encoding a GraphQL query: %v", err)
	}
	u := c.graphqlURL()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(payload))
	if err != nil {
		return nil, core.APIf("github: malformed request url %q: %v", u, err)
	}
	req.Header.Set("Content-Type", "application/json")
	body, _, err := c.send(req)
	if err != nil {
		return nil, flatten(err)
	}
	var answer struct {
		Data struct {
			Repository map[string]*T `json:"repository"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, core.APIf("github: decoding POST %s: %v", req.URL.Path, err)
	}
	if len(answer.Errors) > 0 {
		return nil, core.APIf("github: POST %s: %s", req.URL.Path, clamp(answer.Errors[0].Message))
	}
	if answer.Data.Repository == nil {
		return nil, core.APIf("github: POST %s: the answer holds no repository", req.URL.Path)
	}
	return answer.Data.Repository, nil
}
