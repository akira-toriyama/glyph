package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/akira-toriyama/glyph/v8/internal/testutil"
)

// aheadWalkServer is walkServer for a client that holds a credential: the
// same routes, answered over GraphQL too, the way internal/github's
// read-ahead asks — each aliased object(oid:) from the route of that sha's
// commits/{sha}/pulls or from the listing that holds the commit, each
// pullRequest(number:) from the route of that pull's listing. A field whose
// route is missing fails the test, as an unrouted path does. It returns the
// requests it answered, POSTs as "POST /graphql".
func aheadWalkServer(t *testing.T, routes map[string]string) (*httptest.Server, *[]string) {
	t.Helper()
	var seen []string
	rest := walkHandler(t, routes)
	object := regexp.MustCompile(`(c\d+):object\(oid:"([0-9a-f]+)"\)\{\.\.\.on Commit\{(associatedPullRequests|parents)`)
	pull := regexp.MustCompile(`(p\d+):pullRequest\(number:(\d+)\)`)
	type listed struct {
		SHA    string `json:"sha"`
		Commit struct {
			Message string `json:"message"`
			Author  struct {
				Name string `json:"name"`
			} `json:"author"`
		} `json:"commit"`
		Author *struct {
			Login string `json:"login"`
		} `json:"author"`
		Parents []struct {
			SHA string `json:"sha"`
		} `json:"parents"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" {
			seen = append(seen, r.Method+" "+r.URL.Path)
			rest(w, r)
			return
		}
		seen = append(seen, "POST /graphql")
		var in struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Errorf("a GraphQL request that is no JSON: %v", err)
		}
		parents := map[string][]map[string]string{}
		listings := map[string][]listed{}
		for path, body := range routes {
			if !strings.HasSuffix(path, "/commits") {
				continue
			}
			var list []listed
			if err := json.Unmarshal([]byte(body), &list); err != nil {
				t.Fatalf("route %s is no listing: %v", path, err)
			}
			listings[path] = list
			for _, c := range list {
				ps := []map[string]string{}
				for _, p := range c.Parents {
					ps = append(ps, map[string]string{"oid": p.SHA})
				}
				parents[c.SHA] = ps
			}
		}
		repo := map[string]any{}
		for _, m := range object.FindAllStringSubmatch(in.Query, -1) {
			alias, sha, field := m[1], m[2], m[3]
			if field == "parents" {
				repo[alias] = map[string]any{"parents": map[string]any{"totalCount": len(parents[sha]), "nodes": parents[sha]}}
				continue
			}
			body, ok := routes[commitPullsPath(sha)]
			if !ok {
				t.Errorf("unexpected GraphQL question about commit %s", sha)
			}
			if !ok || body == apiUnknownSHA {
				repo[alias] = nil
				continue
			}
			var pulls []struct {
				Number   int    `json:"number"`
				MergedAt string `json:"merged_at"`
				Merge    string `json:"merge_commit_sha"`
			}
			if err := json.Unmarshal([]byte(body), &pulls); err != nil {
				t.Fatalf("route %s is no pull list: %v", commitPullsPath(sha), err)
			}
			nodes := []map[string]any{}
			for _, p := range pulls[:min(len(pulls), 2)] {
				node := map[string]any{"number": p.Number, "mergedAt": nil, "mergeCommit": nil}
				if p.MergedAt != "" {
					node["mergedAt"], node["mergeCommit"] = p.MergedAt, map[string]string{"oid": p.Merge}
				}
				nodes = append(nodes, node)
			}
			repo[alias] = map[string]any{"associatedPullRequests": map[string]any{"nodes": nodes}}
		}
		for _, m := range pull.FindAllStringSubmatch(in.Query, -1) {
			var number int
			_, _ = fmt.Sscan(m[2], &number)
			list, ok := listings[pullCommitsPath(number)]
			if !ok {
				t.Errorf("unexpected GraphQL question about pull #%d", number)
			}
			nodes := []map[string]any{}
			for _, c := range list {
				author := map[string]any{"name": c.Commit.Author.Name, "user": nil}
				if c.Author != nil {
					author["user"] = map[string]string{"login": c.Author.Login}
				}
				nodes = append(nodes, map[string]any{"commit": map[string]any{"oid": c.SHA, "message": c.Commit.Message, "author": author}})
			}
			repo[m[1]] = map[string]any{"commits": map[string]any{"pageInfo": map[string]bool{"hasNextPage": false}, "nodes": nodes}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"repository": repo}})
	}))
	t.Cleanup(srv.Close)
	return srv, &seen
}

// aheadRuns runs glyph over routes twice, without a credential and with one,
// and returns what each printed and asked.
type aheadRun struct {
	code           int
	stdout, stderr string
	seen           []string
}

func aheadRuns(t *testing.T, routes map[string]string, args ...string) (plain, ahead aheadRun) {
	t.Helper()
	each := func(token string) aheadRun {
		srv, seen := aheadWalkServer(t, routes)
		usePR(t, srv)
		t.Setenv("GITHUB_TOKEN", token)
		code, stdout, stderr := runGlyph(t, args...)
		return aheadRun{code, stdout, stderr, *seen}
	}
	plain, ahead = each(""), each("a-token")
	if plain.code != 0 || ahead.code != plain.code || ahead.stdout != plain.stdout || ahead.stderr != plain.stderr {
		t.Errorf("%v read ahead = exit %d\n%s%s\nwant what one request per question answers, exit %d\n%s%s",
			args, ahead.code, ahead.stdout, ahead.stderr, plain.code, plain.stdout, plain.stderr)
	}
	if strings.Contains(strings.Join(plain.seen, " "), "POST") {
		t.Errorf("%v without a credential asked %q, want no GraphQL request", args, plain.seen)
	}
	return plain, ahead
}

// TestSinceTagReadsAheadWithACredential is the read-ahead wired into the
// release walk (DESIGN §4, "The walk reads ahead"; mutation row
// walk-asks-about-its-range-a-commit-at-a-time): over one range — a direct
// push and two squash-merged pulls — a client with a credential asks GitHub
// in four requests where one without asks five, and the verdict, the notes
// and every warning are the same bytes. The four are the first question, which
// is REST's own, and one batch for the rest. Unwired, the credentialed run
// asks the five REST requests and nothing here but the count would say so.
func TestSinceTagReadsAheadWithACredential(t *testing.T) {
	dir, _ := testutil.NewTaggedRepo(t)
	testutil.Commit(t, dir, "akira-toriyama", ":memo:= say what the menu is for")
	push := testutil.Git(t, dir, "akira-toriyama", "rev-parse", "HEAD")
	first := squashCommit(t, dir, "Add a menu", 7)
	second := squashCommit(t, dir, "Fix the menu", 8)
	elsewhere := strings.Repeat("f", 40) // a fork point no checkout holds: nothing to read back
	routes := map[string]string{
		commitPullsPath(first):  apiMerged(7, first),
		commitPullsPath(second): apiMerged(8, second),
		commitPullsPath(push):   `[]`,
		pullCommitsPath(7): apiListing(apiCommitOn(stackedA1, ":sparkles:^ add a menu", elsewhere),
			apiCommitOn(stackedA2, ":memo:= describe the menu", stackedA1)),
		pullCommitsPath(8): apiListing(apiCommitOn(stackedB1, ":bug:~ fix the menu", elsewhere)),
	}
	t.Chdir(dir)

	for _, args := range [][]string{{"bump", "--since-tag=v0.1.0", "--json"}, {"notes", "--since-tag=v0.1.0"}} {
		plain, ahead := aheadRuns(t, routes, args...)
		if len(plain.seen) != 5 {
			t.Errorf("%v without a credential asked %q, want the five REST requests", args, plain.seen)
		}
		if want := []string{"GET " + commitPullsPath(push), "POST /graphql", "POST /graphql", "POST /graphql"}; !slices.Equal(ahead.seen, want) {
			t.Errorf("%v with a credential asked %q, want the first question and one batch: associations, listings, parents", args, ahead.seen)
		}
	}
}

// TestSinceTagReadBackReadsAheadWithACredential: the commits a pull forked
// over behind the base are announced too, so the read-back's questions about
// them share a batch (mutation row
// read-back-asks-about-its-window-a-commit-at-a-time). The
// range is TestSinceTagReadBackAsksOnlyAboutWhatTheForkMissed's — #2 forked
// two commits behind v1.0.0, one of them #1's squash — behind a direct push,
// the first question, which is REST's own. The one request left in the
// read-back is #1's listing, a single question.
func TestSinceTagReadBackReadsAheadWithACredential(t *testing.T) {
	dir, _ := testutil.NewTaggedRepo(t)
	testutil.Commit(t, dir, "akira-toriyama", ":memo:= land something under the fork")
	fork := testutil.Git(t, dir, "akira-toriyama", "rev-parse", "HEAD")
	s1 := squashCommit(t, dir, "Reshape the api", 1)
	testutil.Commit(t, dir, "dependabot[bot]", ":robot:= sync a file")
	testutil.Git(t, dir, "akira-toriyama", "tag", "v1.0.0")
	bot := testutil.Git(t, dir, "akira-toriyama", "rev-parse", "HEAD")
	testutil.Commit(t, dir, "akira-toriyama", ":memo:= say what the api is for")
	doc := testutil.Git(t, dir, "akira-toriyama", "rev-parse", "HEAD")
	s2 := squashCommit(t, dir, "Follow up on the api", 2)
	s3 := squashCommit(t, dir, "Follow up again", 3)
	routes := map[string]string{
		commitPullsPath(s1):  apiMerged(1, s1),
		pullCommitsPath(1):   apiListing(apiCommitOn(stackedA1, ":sparkles:^ add a thing", fork)),
		commitPullsPath(bot): `[]`,
		commitPullsPath(doc): `[]`,
		commitPullsPath(s2):  apiMerged(2, s2),
		pullCommitsPath(2):   apiListing(apiCommitOn(stackedA1, ":sparkles:^ add a thing", fork), apiCommitOn(stackedB1, ":bug:~ fix a thing", stackedA1)),
		commitPullsPath(s3):  apiMerged(3, s3),
		pullCommitsPath(3):   apiListing(apiCommitOn(stackedX1, ":bug:~ fix another thing", fork)),
	}
	t.Chdir(dir)

	plain, ahead := aheadRuns(t, routes, "bump", "--since-tag=v1.0.0", "--json")
	if len(plain.seen) != 8 {
		t.Errorf("without a credential the walk asked %q, want eight REST requests: the range's five and the read-back's three", plain.seen)
	}
	want := []string{
		"GET " + commitPullsPath(doc),                     // the first question
		"POST /graphql", "POST /graphql", "POST /graphql", // the rest of the range: associations, listings, parents
		"POST /graphql",             // the read-back: the associations of #1's squash and the bot's commit
		"GET " + pullCommitsPath(1), // one pull to list is one request either way
	}
	if !slices.Equal(ahead.seen, want) {
		t.Errorf("with a credential the walk asked\n  %s\nwant\n  %s", strings.Join(ahead.seen, "\n  "), strings.Join(want, "\n  "))
	}
}
