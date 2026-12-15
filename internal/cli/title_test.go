package cli

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/akira-toriyama/glyph/v8/internal/github"
	"github.com/akira-toriyama/glyph/v8/internal/testutil"
)

// This file pins the pull title's sigil (DESIGN §6, "A pull title's sigil is
// computed from the pull's commits"): what `preview --pr --json` hands a
// caller to write, and how `lint --pr` judges a title that carries the title
// mark. The two are computed over the same commits, so the title one writes
// is the title the other judged.

// titled is the slice of preview's machine verdict these tests read.
type titled struct {
	Body  string `json:"body"`
	Title struct {
		Text    string  `json:"text"`
		Sigil   string  `json:"sigil"`
		Rewrite *string `json:"rewrite"`
	} `json:"title"`
}

// titleSentence is the body's one sentence about a title to be rewritten.
func titleSentence(from, to string) string {
	return fmt.Sprintf("\nThe title's sigil: `%s` → `%s`, the highest among this PR's commits. The merge-preview job writes it into the title.\n", from, to)
}

// listingOf renders a pull's listing: one commit per message, by the fleet's
// author unless the message is prefixed "bot:", dependabot's then.
func listingOf(messages ...string) string {
	entries := make([]string, len(messages))
	for i, m := range messages {
		author := "akira-toriyama"
		if rest, ok := strings.CutPrefix(m, "bot:"); ok {
			author, m = "dependabot[bot]", rest
		}
		entries[i] = apiCommit(fmt.Sprintf("c%d", i+1), author, m)
	}
	return "[" + strings.Join(entries, ",") + "]"
}

// TestPreviewComputesTheTitleToWrite is the rewrite, row by row: the title
// mark and a sigil that differs from the highest among the pull's commits are
// both rewritten, at any count of commits; a title that already says it, a
// bot's, and one that quotes another commit (Revert ", Reapply ") are left
// alone; and nothing is written where the sigil is not computed. rewrite is
// absent — not empty — when there is nothing to write, and the body carries
// its one sentence exactly when rewrite is set.
func TestPreviewComputesTheTitleToWrite(t *testing.T) {
	t.Chdir(testutil.NewRepo(t))
	for _, row := range []struct {
		name          string
		title, author string
		listing       string
		sigil         string
		// rewrite is the title to write, "" for none; from is what stands in
		// the title where the sigil goes.
		rewrite, from string
	}{
		{"the mark takes the highest sigil", ":sparkles:(cli)? add the thing", "akira-toriyama",
			listingOf(":memo:= note it", ":sparkles:(cli)^ add the thing", ":bug:~ fix it"), "^", ":sparkles:(cli)^ add the thing", "?"},
		{"a sigil below the commits' is raised", ":sparkles:(cli)= add the thing", "akira-toriyama",
			listingOf(":memo:= note it", ":sparkles:(cli)^ add the thing"), "^", ":sparkles:(cli)^ add the thing", "="},
		{"a sigil above the commits' is lowered", ":sparkles:(cli)! add the thing", "akira-toriyama",
			listingOf(":memo:= note it", ":bug:~ fix it"), "~", ":sparkles:(cli)~ add the thing", "!"},
		{"a title that already says it is left alone", ":sparkles:(cli)^ add the thing", "akira-toriyama",
			listingOf(":memo:= note it", ":sparkles:(cli)^ add the thing"), "^", "", ""},
		{"one commit: the mark is rewritten all the same", ":sparkles:? add the thing", "akira-toriyama",
			listingOf(":bug:~ fix it"), "~", ":sparkles:~ add the thing", "?"},
		{"a ! stays ! on 0.x: the sigil is written, not the level it steps", ":boom:? drop the old flag", "akira-toriyama",
			listingOf(":boom:! drop the old flag", ":memo:= note it"), "!", ":boom:! drop the old flag", "?"},
		{"promote stands above major", ":tada:! go stable", "akira-toriyama",
			listingOf(":boom:! drop the old flag", ":tada:% go stable"), "%", ":tada:% go stable", "!"},
		{"a ? in the subject is prose", ":sparkles:(cli)? why not? add it", "akira-toriyama",
			listingOf(":sparkles:^ add it", ":memo:= note it"), "^", ":sparkles:(cli)^ why not? add it", "?"},
		{"a bot's title is not glyph's to rewrite", "build(deps): bump the actions group", "dependabot[bot]",
			listingOf("bot:build(deps): bump the actions group"), "", "", ""},
		{"a bot's title in the grammar is left alone too", ":arrow_up:= bump a dep", "dependabot[bot]",
			listingOf(":sparkles:^ add the thing", ":memo:= note it"), "^", "", ""},
		{"a Revert title is left alone", `Revert ":bug:(cli)~ fix a crash"`, "akira-toriyama",
			listingOf(`Revert ":bug:(cli)~ fix a crash"`, ":boom:! drop the flag the fix needed"), "!", "", ""},
		{"a Reapply title is left alone", `Reapply ":bug:(cli)~ fix a crash"`, "akira-toriyama",
			listingOf(`Reapply ":bug:(cli)~ fix a crash"`, ":boom:! drop the flag the fix needed"), "!", "", ""},
		{"a title outside the grammar has no byte to write", "add the thing", "akira-toriyama",
			listingOf(":sparkles:^ add the thing", ":memo:= note it"), "^", "", ""},
		{"the full-width mark is no mark", ":sparkles:(cli)？ add the thing", "akira-toriyama",
			listingOf(":sparkles:^ add the thing", ":memo:= note it"), "^", "", ""},
		{"no commit participates: nothing is computed", ":sparkles:? add the thing", "akira-toriyama",
			listingOf("bot:build(deps): bump a", "bot:build(deps): bump b"), "", "", ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			usePR(t, walkServer(t, map[string]string{
				pullPath(7):        apiOnePullBody(row.title, row.author),
				pullCommitsPath(7): row.listing,
			}))
			code, stdout, stderr := runGlyph(t, "preview", "--pr", "7", "--json")
			if code != 0 {
				t.Fatalf("preview exited %d, want 0\nstderr: %s", code, stderr)
			}
			got := decodeJSON[titled](t, stdout)
			if got.Title.Text != row.title || got.Title.Sigil != row.sigil {
				t.Errorf("title = {text %q, sigil %q}, want {text %q, sigil %q}", got.Title.Text, got.Title.Sigil, row.title, row.sigil)
			}
			said := strings.Contains(got.Body, "The title's sigil")
			if row.rewrite == "" {
				if got.Title.Rewrite != nil || said {
					t.Errorf("rewrite = %v, body says so = %v; want no rewrite key and no sentence\nstdout: %s", got.Title.Rewrite, said, stdout)
				}
				return
			}
			if got.Title.Rewrite == nil || *got.Title.Rewrite != row.rewrite {
				t.Fatalf("rewrite = %v, want %q\nstdout: %s", got.Title.Rewrite, row.rewrite, stdout)
			}
			if want := titleSentence(row.from, row.sigil); !strings.Contains(got.Body, want) {
				t.Errorf("the body must say the title changes, or the rewrite is silent:\n want: %q\n body: %s", want, got.Body)
			}
			code, body, stderr := runGlyph(t, "preview", "--pr", "7")
			if code != 0 || body != got.Body {
				t.Errorf("the Markdown body and --json's body must be one body: exit %d\n got: %q\nwant: %q\nstderr: %s", code, body, got.Body, stderr)
			}
		})
	}
}

// TestPreviewWritesNoTitleOverATruncatedListing: a listing at GitHub's cap may
// be missing the commit that carries the highest sigil, so no sigil is
// computed over it and no title is written. Computed from the 250 `=` commits
// that arrived, this pull's `^` title is rewritten to `=` (mutation row
// title-sigil-computed-over-a-truncated-listing).
func TestPreviewWritesNoTitleOverATruncatedListing(t *testing.T) {
	t.Chdir(testutil.NewRepo(t))
	messages := make([]string, github.PullCommitsCap)
	for i := range messages {
		messages[i] = ":memo:= note it"
	}
	usePR(t, walkServer(t, map[string]string{
		pullPath(7):        apiOnePullBody(":sparkles:^ add the thing", "akira-toriyama"),
		pullCommitsPath(7): listingOf(messages...),
	}))
	code, stdout, stderr := runGlyph(t, "preview", "--pr", "7", "--json")
	if code != 0 {
		t.Fatalf("preview exited %d, want 0\nstderr: %s", code, stderr)
	}
	got := decodeJSON[titled](t, stdout)
	if got.Title.Sigil != "" || got.Title.Rewrite != nil || strings.Contains(got.Body, "The title's sigil") {
		t.Errorf("title = {sigil %q, rewrite %v}, want neither: the listing sits at the cap, and a commit past it may carry a higher sigil\nbody: %s",
			got.Title.Sigil, got.Title.Rewrite, got.Body)
	}
}

// TestPreviewRefusedPullReadsNoTitle: a pull holding a commit no pattern
// claims is refused at 3 before the title is read, so nothing is handed to a
// caller to write — the title of a pull whose commits cannot be read stays as
// its author wrote it — and the refusal costs no request for the pull.
func TestPreviewRefusedPullReadsNoTitle(t *testing.T) {
	t.Chdir(testutil.NewRepo(t))
	srv, seen := recordingWalkServer(t, map[string]string{
		pullPath(7):        apiOnePullBody(":sparkles:? add the thing", "akira-toriyama"),
		pullCommitsPath(7): listingOf(":sparkles:^ add the thing", "no gitmoji in this one"),
	})
	usePR(t, srv)
	code, stdout, stderr := runGlyph(t, "preview", "--pr", "7", "--json")
	if code != 3 || stdout != "" {
		t.Fatalf("preview = exit %d stdout %q, want 3 and no verdict\nstderr: %s", code, stdout, stderr)
	}
	if slices.Contains(*seen, pullPath(7)) {
		t.Errorf("a refused pull's title must not be read: requests %q", *seen)
	}
}

// TestPreviewPackagesTitleTakesTheHighestSigilOfTheWholePull: with
// [[packages]] declared the title's sigil is still the highest among every
// commit of the pull, whichever line each sits on — here a ^ under haiku, a ~
// under curry and a shared-only = — and the title's scope is not touched: the
// title is attributed to no line (DESIGN §4.1, "Lint attributes only where
// files exist"), so glyph writes its one byte and nothing else.
func TestPreviewPackagesTitleTakesTheHighestSigilOfTheWholePull(t *testing.T) {
	dir, _ := packagesRepo(t)
	t.Chdir(dir)
	for _, row := range []struct{ title, rewrite, from string }{
		{":bug:(curry)? swap an ingredient and add a season", ":bug:(curry)^ swap an ingredient and add a season", "?"},
		{":bug:(curry)~ swap an ingredient and add a season", ":bug:(curry)^ swap an ingredient and add a season", "~"},
		{":sparkles:? add a season and swap an ingredient", ":sparkles:^ add a season and swap an ingredient", "?"},
	} {
		t.Run(row.title, func(t *testing.T) {
			routes := crossLinePull()
			routes[pullPath(9)] = apiOnePullBody(row.title, "akira-toriyama")
			usePR(t, walkServer(t, routes))
			code, stdout, stderr := runGlyph(t, "preview", "--pr", "9", "--json")
			if code != 0 {
				t.Fatalf("preview exited %d, want 0\nstderr: %s", code, stderr)
			}
			got := decodeJSON[titled](t, stdout)
			if got.Title.Sigil != "^" || got.Title.Rewrite == nil || *got.Title.Rewrite != row.rewrite {
				t.Fatalf("title = {sigil %q, rewrite %v}, want ^ and %q — the highest sigil of the whole pull, the scope as written", got.Title.Sigil, got.Title.Rewrite, row.rewrite)
			}
			if want := titleSentence(row.from, "^"); !strings.Contains(got.Body, want) {
				t.Errorf("the packages body must carry the sentence too:\n want: %q\n body: %s", want, got.Body)
			}
		})
	}
	t.Run("a pull that touches no line", func(t *testing.T) {
		usePR(t, walkServer(t, map[string]string{
			pullPath(9):           apiOnePullBody(":memo:? document the lines", "akira-toriyama"),
			pullCommitsPath(9):    `[` + apiCommit("s1", "akira-toriyama", ":memo:= document the lines") + `]`,
			commitFilesPath("s1"): apiFiles("README.md"),
		}))
		code, stdout, stderr := runGlyph(t, "preview", "--pr", "9", "--json")
		if code != 0 {
			t.Fatalf("preview exited %d, want 0\nstderr: %s", code, stderr)
		}
		got := decodeJSON[titled](t, stdout)
		if got.Title.Rewrite == nil || *got.Title.Rewrite != ":memo:= document the lines" || !strings.Contains(got.Body, titleSentence("?", "=")) {
			t.Errorf("rewrite = %v, want the = of the one participating commit, said in the no-line body too\nbody: %s", got.Title.Rewrite, got.Body)
		}
	})
}

// markedPull routes pull #7 with a marked title over listing.
func markedPull(listing string) map[string]string {
	return map[string]string{
		pullPath(7):        apiOnePullBody(":sparkles:(cli)? add the thing", "akira-toriyama"),
		pullCommitsPath(7): listing,
	}
}

// TestLintPRJudgesAMarkedTitleByItsComputedSigil: a title carrying the title
// mark is judged with the sigil computed for it in the mark's place, so it is
// green before the rewrite as after it — the job that rewrites the title
// writes with the workflow's token, which starts no run, and a verdict taken
// on the mark as written stayed red on a title already rewritten (measured
// 2026-12-15 on glyph-livefire#210: the title step read the title 6 s after
// the rewrite, and in the other order nothing re-ran it). What passes says
// which sigil was read, because the title as written is not what was judged.
func TestLintPRJudgesAMarkedTitleByItsComputedSigil(t *testing.T) {
	t.Chdir(testutil.NewRepo(t))
	usePR(t, walkServer(t, markedPull(listingOf(":memo:= note it", ":sparkles:(cli)^ add the thing"))))
	code, stdout, stderr := runGlyph(t, "lint", "--pr", "7")
	if code != 0 || stdout != "" {
		t.Fatalf("lint --pr on a marked title whose sigil computes = exit %d stdout %q, want 0 and none\nstderr: %s", code, stdout, stderr)
	}
	want := "::notice::glyph: akira-toriyama/glyph#7 title judged with its ? read as ^, the highest sigil among the pull's commits"
	if !strings.Contains(stderr, want) || strings.Contains(stderr, "::error::") {
		t.Errorf("want one notice naming the sigil read and no finding:\n want: %s\n got: %s", want, stderr)
	}
}

// TestLintPRRefusesAMarkedTitleItCannotCompute: the mark is a violation (3)
// exactly when no sigil can be computed for it — a commit the fold refuses,
// no commit that participates, a listing at GitHub's cap — and each refusal
// names the cause and the one way out that needs nothing computed: write the
// sigil. Passed with a warning instead, a mark no job rewrites lands as the
// squash subject, which no pattern claims.
func TestLintPRRefusesAMarkedTitleItCannotCompute(t *testing.T) {
	t.Chdir(testutil.NewRepo(t))
	capped := make([]string, github.PullCommitsCap)
	for i := range capped {
		capped[i] = ":memo:= note it"
	}
	for _, row := range []struct {
		name, listing string
		why           []string
	}{
		{"a commit the fold refuses", listingOf(":sparkles:(cli)^ add the thing", "no gitmoji in this one"),
			[]string{"cannot be computed while a commit is refused: commit c2: matches none of the", "fix the commit, or write the title's sigil yourself, in the ?'s place"}},
		{"no commit participates", listingOf("bot:build(deps): bump a", "bot:build(deps): bump b"),
			[]string{"cannot be computed: no commit in the pull yields a sigil", "write the title's sigil yourself, in the ?'s place"}},
		{"a truncated listing", listingOf(capped...),
			[]string{fmt.Sprintf("cannot be computed: the pull's commit listing returned the maximum %d commits", github.PullCommitsCap), "write the title's sigil yourself, in the ?'s place"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			usePR(t, walkServer(t, markedPull(row.listing)))
			code, stdout, stderr := runGlyph(t, "lint", "--pr", "7")
			if code != 3 || stdout != "" || strings.Contains(stderr, "::notice::") {
				t.Fatalf("lint --pr = exit %d stdout %q, want 3 with a finding and no notice\nstderr: %s", code, stdout, stderr)
			}
			if !strings.Contains(stderr, "::error::glyph: akira-toriyama/glyph#7 title: the ? in the title stands for the highest sigil among the pull's commits, ") {
				t.Errorf("the finding must be the binary's own annotation and say what the ? asks:\n%s", stderr)
			}
			env := decodeErrorEnvelope(t, stderr[strings.Index(stderr, "{"):])
			var rows []struct{ SHA, Subject, Detail string }
			if err := json.Unmarshal(env.Details, &rows); err != nil || len(rows) != 1 {
				t.Fatalf("details = %s (%v), want one row, the title's", env.Details, err)
			}
			for _, want := range row.why {
				if !strings.Contains(rows[0].Detail, want) {
					t.Errorf("the finding must say %q, got %q", want, rows[0].Detail)
				}
			}
			if env.Code != 3 || rows[0].Subject != ":sparkles:(cli)? add the thing" || rows[0].SHA != "" {
				t.Errorf("envelope = code %d row %+v, want 3 and the title as written for its subject, under no sha", env.Code, rows[0])
			}
		})
	}
}

// TestLintPRLeavesTheMarkToTheRulesAroundIt: the mark changes nothing about
// which titles are judged at all. One commit besides merge commits still gets
// the notice and no verdict (the title does not land), a bot's title is still
// excluded in silence, and a title glyph will not rewrite — a Revert, whose
// quotes it leaves alone, and the full-width mark — is judged as written,
// never by a computed sigil: passed, it would be green and never rewritten.
func TestLintPRLeavesTheMarkToTheRulesAroundIt(t *testing.T) {
	t.Chdir(testutil.NewRepo(t))
	two := listingOf(":memo:= note it", ":sparkles:(cli)^ add the thing")
	t.Run("one commit: the title is not judged", func(t *testing.T) {
		usePR(t, walkServer(t, markedPull(listingOf(":sparkles:(cli)^ add the thing"))))
		code, _, stderr := runGlyph(t, "lint", "--pr", "7")
		if code != 0 || !strings.Contains(stderr, "title not judged: the pull holds one commit besides merge commits") || strings.Contains(stderr, "read as") {
			t.Fatalf("lint --pr = exit %d, want 0 with the one-commit notice alone\nstderr: %s", code, stderr)
		}
	})
	t.Run("a bot's marked title is excluded", func(t *testing.T) {
		usePR(t, walkServer(t, map[string]string{pullPath(7): apiOnePullBody(":arrow_up:? bump a dep", "dependabot[bot]")}))
		code, stdout, stderr := runGlyph(t, "lint", "--pr", "7")
		if code != 0 || stdout != "" || stderr != "" {
			t.Fatalf("lint --pr on a bot's pull = exit %d stdout %q stderr %q, want 0 and silence", code, stdout, stderr)
		}
	})
	for name, title := range map[string]string{
		"a Revert title":      `Revert ":bug:(cli)? fix a crash"`,
		"the full-width mark": ":sparkles:(cli)？ add the thing",
	} {
		t.Run(name+" is judged as written", func(t *testing.T) {
			usePR(t, walkServer(t, map[string]string{
				pullPath(7):        apiOnePullBody(title, "akira-toriyama"),
				pullCommitsPath(7): two,
			}))
			code, _, stderr := runGlyph(t, "lint", "--pr", "7")
			if code != 3 || strings.Contains(stderr, "::notice::") || strings.Contains(stderr, "stands for the highest sigil") {
				t.Fatalf("lint --pr = exit %d, want 3 with the title's own finding and no computed sigil\nstderr: %s", code, stderr)
			}
		})
	}
}

// TestLintAndPreviewComputeATitleOverTheSameCommits: on a pull stacked on one
// that already merged, GitHub still lists the base pull's commits. preview
// drops them (walk.Walker.OpenPull) and writes the title from the pull's own
// commit alone; lint judges the mark over those same commits. Read off the
// whole listing, lint judges the title as the base pull's `!` while preview
// writes `~` (mutation row lint-pr-marked-title-read-off-the-whole-listing).
func TestLintAndPreviewComputeATitleOverTheSameCommits(t *testing.T) {
	const d9 = "d9d9d9d9d9d9d9d9d9d9d9d9d9d9d9d9d9d9d9d9"
	const e9 = "e9e9e9e9e9e9e9e9e9e9e9e9e9e9e9e9e9e9e9e9"
	dir, root := testutil.NewTaggedRepo(t)
	s1 := squashCommit(t, dir, "Reshape the api", 1)
	usePR(t, walkServer(t, map[string]string{
		commitPullsPath(s1): apiMerged(1, s1),
		pullCommitsPath(1):  apiListing(apiCommitOn(stackedA1, ":boom:! break the api", root)),
		pullPath(9):         apiOnePullBody(":bug:? fix two things", "akira-toriyama"),
		pullCommitsPath(9): apiListing(
			apiCommitOn(stackedA1, ":boom:! break the api", root),
			apiCommitOn(d9, ":bug:~ fix a thing", stackedA1),
			apiCommitOn(e9, ":memo:= note the fix", d9)),
	}))
	t.Chdir(dir)

	code, stdout, stderr := runGlyph(t, "preview", "--pr", "9", "--json")
	if code != 0 {
		t.Fatalf("preview exited %d, want 0\nstderr: %s", code, stderr)
	}
	got := decodeJSON[titled](t, stdout)
	if got.Title.Rewrite == nil || *got.Title.Rewrite != ":bug:~ fix two things" {
		t.Fatalf("preview's rewrite = %v, want the ~ of the pull's own commits — the ! is the merged base pull's", got.Title.Rewrite)
	}
	code, _, stderr = runGlyph(t, "lint", "--pr", "9")
	if code != 0 || !strings.Contains(stderr, "title judged with its ? read as ~,") {
		t.Fatalf("lint --pr = exit %d, want 0 with the title read as ~, the sigil preview writes\nstderr: %s", code, stderr)
	}
}
