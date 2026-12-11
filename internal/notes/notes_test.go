package notes

import (
	"errors"
	"strings"
	"testing"

	"github.com/akira-toriyama/glyph/v8/internal/config"
	"github.com/akira-toriyama/glyph/v8/internal/core"
	"github.com/akira-toriyama/glyph/v8/internal/testutil"
)

func TestGroupAxes(t *testing.T) {
	cfg := testutil.Config(t)
	sections, err := Group([]Commit{
		{SHA: "aaaaaaaaaaaa", Pull: 10, Author: "akira", Message: ":boom:! drop the flag"},
		{SHA: "bbbbbbbbbbbb", Pull: 11, Author: "akira", Message: ":sparkles:(cli)^ add a thing"},
		{SHA: "cccccccccccc", Pull: 12, Author: "akira", Message: ":bug:~ fix a thing"},
		{SHA: "dddddddddddd", Pull: 0, Author: "akira", Message: ":memo:= reword docs"},
		{SHA: "eeeeeeeeeeee", Pull: 13, Author: "dependabot[bot]", Message: "Bump x from 1 to 2"},
	}, cfg)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	titles := make([]string, 0, len(sections))
	for _, s := range sections {
		titles = append(titles, s.Title)
	}
	want := []string{"Breaking Changes", "Features", "Fixes", "Dependencies"}
	if strings.Join(titles, "|") != strings.Join(want, "|") {
		t.Fatalf("titles = %v, want %v (config order, empty sections omitted — no none-section is configured so the := commit appears nowhere)", titles, want)
	}
	if len(sections[0].Lines) != 1 || !strings.Contains(sections[0].Lines[0], "drop the flag") {
		t.Errorf("Breaking Changes = %q", sections[0].Lines)
	}
	if !strings.Contains(sections[1].Lines[0], "#11") {
		t.Errorf("Features line should cite the pull: %q", sections[1].Lines[0])
	}
	deps := sections[3].Lines
	if len(deps) != 1 || !strings.Contains(deps[0], "Bump x from 1 to 2") {
		t.Errorf("the unmatched bot commit should render its raw first line in the author section: %q", deps)
	}
}

// TestGroupDuplicates asserts the ratified stance that a commit lands
// in EVERY section whose filter matches it: deduplicating would make section
// order silently decide which section wins.
func TestGroupDuplicates(t *testing.T) {
	cfg := testutil.Config(t)
	sections, err := Group([]Commit{
		{SHA: "aaaaaaaaaaaa", Pull: 7, Author: "dependabot[bot]", Message: ":boom:! bot ships a breaking bump"},
	}, cfg)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	if len(sections) != 2 || sections[0].Title != "Breaking Changes" || sections[1].Title != "Dependencies" {
		t.Fatalf("a breaking dependabot commit must land in both its semver and its author section, got %+v", sections)
	}
	if sections[0].Lines[0] != sections[1].Lines[0] {
		t.Errorf("both sections should carry the same rendered line")
	}
}

// TestGroupSkipIsTotal asserts what separates skip from
// exclude_authors: a skip-pattern commit is in NO section, even one whose
// author filter would catch it.
func TestGroupSkipIsTotal(t *testing.T) {
	cfg := testutil.Config(t)
	sections, err := Group([]Commit{
		{SHA: "aaaaaaaaaaaa", Author: "dependabot[bot]", Message: "Merge pull request #9 from x"},
	}, cfg)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	if len(sections) != 0 {
		t.Fatalf("a skip-pattern commit must appear in no section, got %+v", sections)
	}
}

func TestGroupPropagatesConfigBug(t *testing.T) {
	cfg, err := config.Load([]byte("schema = 1\n[[patterns]]\npattern = '^(?P<semver_sigil>.) (?P<subject>.+)'\n[note]\nline = '- $subject'\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	_, err = Group([]Commit{{SHA: "abc9", Author: "akira", Message: "z boom"}}, cfg)
	if err == nil {
		t.Fatalf("Group accepted an unparseable sigil capture")
	}
	if ce, ok := errors.AsType[*core.Error](err); !ok || ce.Code != core.CodeLint {
		t.Fatalf("err = %v, want *core.Error with CodeLint", err)
	}
}

func TestRenderLineTemplate(t *testing.T) {
	cfg, err := config.Load([]byte(`schema = 1
[[patterns]]
pattern = '^(\((?P<scope>[a-z]+)\) )?(?P<semver_sigil>[=~^!]) (?P<subject>.+)'
[note]
line = '- $scope $subject $pr @$author $hash'
[[note.sections]]
semver = "patch"
title = "Fixes"
`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	sections, err := Group([]Commit{
		{SHA: "0123456789abcdef", Pull: 42, Author: "akira", Message: "(cli) ~ fix the thing"},
		{SHA: "fedcba9876543210", Pull: 0, Author: "akira", Message: "~ fix without scope or pull"},
	}, cfg)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	if len(sections) != 1 || len(sections[0].Lines) != 2 {
		t.Fatalf("sections = %+v", sections)
	}
	first := sections[0].Lines[0]
	for _, want := range []string{"cli", "fix the thing", "#42", "akira", "0123456"} {
		if !strings.Contains(first, want) {
			t.Errorf("line %q should contain %q", first, want)
		}
	}
	if strings.Contains(first, "$") {
		t.Errorf("unresolved placeholders must render empty, got %q", first)
	}
	second := sections[0].Lines[1]
	if strings.Contains(second, "#") {
		t.Errorf("a pull-less commit should substitute $pr as empty, got %q", second)
	}
}

// TestRenderLineOptionalSpan asserts BOTH arms of one template, because
// either alone is vacuous: with only the empty arm the test passes when the
// span feature is deleted outright, and with only the populated arm it passes
// when Optional is ignored and every span always renders. Together they pin
// the defect that shipped: the line "- add the demo feature () @akira-toriyama"
// with the parens around an empty $pr, for every commit that reached main
// without a merged pull — which is every commit the --range walk sees.
func TestRenderLineOptionalSpan(t *testing.T) {
	cfg := testutil.Config(t)
	sections, err := Group([]Commit{
		{SHA: "aaaaaaaaaaaa", Pull: 61, Author: "akira-toriyama", Login: "akira-toriyama", Message: ":bug:~ fix the demo crash"},
		{SHA: "bbbbbbbbbbbb", Pull: 0, Author: "akira-toriyama", Login: "akira-toriyama", Message: ":bug:~ fix it again by direct push"},
	}, cfg)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	if len(sections) != 1 || len(sections[0].Lines) != 2 {
		t.Fatalf("sections = %+v", sections)
	}
	if got, want := sections[0].Lines[0], "- :bug:~ fix the demo crash (#61) @akira-toriyama"; got != want {
		t.Errorf("a commit WITH a pull must cite it:\n got %q\nwant %q", got, want)
	}
	if got, want := sections[0].Lines[1], "- :bug:~ fix it again by direct push @akira-toriyama"; got != want {
		t.Errorf("a commit with NO pull must lose the parens and the space with them:\n got %q\nwant %q", got, want)
	}
}

// TestGroupMultiCommitPullRepeatsTheCitation pins what a multi-commit pull
// looks like in the notes: one line PER COMMIT, each citing the SAME (#N).
// This is the mechanical consequence of renderLine binding $pr per commit,
// and no other Group test asserts it — the shape could change to
// dedup-by-pull (or drop the citation) without one noticing. Whether the
// repetition is the *right* rendering is a separate, unratified question; this
// test freezes the current answer so a change to it has to be a decision.
func TestGroupMultiCommitPullRepeatsTheCitation(t *testing.T) {
	cfg := testutil.Config(t)
	sections, err := Group([]Commit{
		{SHA: "aaaaaaaaaaaa", Pull: 61, Author: "akira", Login: "akira", Message: ":bug:~ fix the first thing"},
		{SHA: "bbbbbbbbbbbb", Pull: 61, Author: "akira", Login: "akira", Message: ":bug:~ fix the second thing"},
		{SHA: "cccccccccccc", Pull: 61, Author: "akira", Login: "akira", Message: ":bug:~ fix the third thing"},
	}, cfg)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	if len(sections) != 1 || len(sections[0].Lines) != 3 {
		t.Fatalf("sections = %+v, want one Fixes section with three lines", sections)
	}
	want := []string{
		"- :bug:~ fix the first thing (#61) @akira",
		"- :bug:~ fix the second thing (#61) @akira",
		"- :bug:~ fix the third thing (#61) @akira",
	}
	for i, w := range want {
		if sections[0].Lines[i] != w {
			t.Errorf("line %d = %q, want %q", i, sections[0].Lines[i], w)
		}
	}
}

// TestRenderLineBuiltinsOutrankGroups: a pattern free to name its groups can
// name one $pr, and the built-in still wins — so a subject-supplied group can
// never dress itself as the pull the walk resolved. The span reads the same
// resolution, so the built-in also decides whether the span renders.
func TestRenderLineBuiltinsOutrankGroups(t *testing.T) {
	cfg, err := config.Load([]byte(`schema = 1
[[patterns]]
pattern = '^(?P<semver_sigil>[=~^!]) (?P<pr>\S+) (?P<subject>.+)'
[note]
line = '- $subject$[ ($pr)]'
[[note.sections]]
semver = "patch"
title = "Fixes"
`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	sections, err := Group([]Commit{
		{SHA: "aaaaaaaaaaaa", Pull: 61, Author: "akira", Message: "~ #999 fix the thing"},
		{SHA: "bbbbbbbbbbbb", Pull: 0, Author: "akira", Message: "~ #999 fix the other thing"},
	}, cfg)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	if got, want := sections[0].Lines[0], "- fix the thing (#61)"; got != want {
		t.Errorf("the built-in $pr must outrank the pattern group of the same name: got %q, want %q", got, want)
	}
	if got, want := sections[0].Lines[1], "- fix the other thing"; got != want {
		t.Errorf("the span must read the BUILT-IN, so a group named pr cannot keep it alive: got %q, want %q", got, want)
	}
}

// TestRenderLineNeutralizesMentions pins the line's mention safety AND its one
// ratified exemption (2026-08-17): a subject cannot page someone from a
// release body — the mention fence runs over the assembled line —
// while the built-in $author, rendered through the template's own "@", goes
// out as a live mention. Crediting the contributor is the point; the subject's
// strangers are not.
func TestRenderLineNeutralizesMentions(t *testing.T) {
	cfg := testutil.Config(t)
	sections, err := Group([]Commit{
		{SHA: "aaaaaaaaaaaa", Pull: 1, Author: "akira", Login: "akira", Message: ":bug:~ thank @someone for the report"},
	}, cfg)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	line := sections[0].Lines[0]
	if strings.Contains(line, "@someone") && !strings.Contains(line, "`@someone`") {
		t.Errorf("a bare @mention survived into the rendered line: %q", line)
	}
	if !strings.HasSuffix(line, " @akira") {
		t.Errorf("the author credit must be a live mention, not fenced: %q", line)
	}
}

// TestRenderLineEscapesTheScopeAsProse pins DESIGN §2's ruling on a captured
// scope: it is the author's text and renders as prose, like every value
// note.line substitutes — never raw, and never through a plain-text policy of
// its own. The shipped presets cannot capture any of these scopes (their
// group is [a-z0-9-]+), so the pattern here is a repository's own, taking
// anything but a parenthesis: the shape of v1's scope slot, where
// fix(<i title="x">) linted clean and put a live tag into a release body
// (#61). Every want line was rendered through GitHub (POST /markdown,
// 2026-09-29): the tag and the link are text, and no handle is a mention.
//
// bite-exempt: ratifies the behaviour the tree already has, so it cannot fail
// against pre-PR source; the mutation-ledger row
// notes-placeholder-values-render-raw.patch is its defender instead.
func TestRenderLineEscapesTheScopeAsProse(t *testing.T) {
	cfg, err := config.Load([]byte(`schema = 1
[[patterns]]
pattern = '^:[a-z0-9_]+:(\((?P<scope>[^)]+)\))?(?P<semver_sigil>[=~^!%]) (?P<subject>.+)'
[note]
line = '- $[**$scope:** ]$subject'
[[note.sections]]
semver = "patch"
title = "Fixes"
`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	cases := []struct{ message, want string }{
		// The incident: the '<' is escaped, so the tag renders as its text.
		{`:bug:(<i title="x">)~ fix it`, `- **\<i title="x">:** fix it`},
		// The other prose rules fire in a scope exactly as in a subject.
		{`:bug:(see [x] at http://evil)~ fix it`, `- **see \[x] at http\://evil:** fix it`},
		// An at-sign is the fence's, in its one pass over the assembled line.
		{`:bug:(@x)~ fix it`, "- **`@x`:** fix it"},
		// The scope's backtick reaches the line live and counts when that
		// pass sizes the fence, so it cannot steal the subject's.
		{":bug:(readme`)~ credit @alice and @bob for the fix", "- **readme`:** credit ``@alice`` and ``@bob`` for the fix"},
		// No plain-text policy: ordinary punctuation takes no backslash, and
		// emphasis keeps working — the price DESIGN §2 accepts.
		{`:bug:(ThemeKit,prism.a)~ fix it`, `- **ThemeKit,prism.a:** fix it`},
		{`:bug:(_x_)~ fix it`, `- **_x_:** fix it`},
		// '-' behind the line's head is never escaped, so a kebab scope is
		// byte-identical.
		{`:bug:(grid-1f-4)~ fix it`, `- **grid-1f-4:** fix it`},
	}
	commits := make([]Commit, 0, len(cases))
	for _, c := range cases {
		commits = append(commits, Commit{SHA: "aaaaaaaaaaaa", Author: "akira", Message: c.message})
	}
	sections, err := Group(commits, cfg)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	if len(sections) != 1 || len(sections[0].Lines) != len(cases) {
		t.Fatalf("sections = %+v, want one Fixes section with %d lines", sections, len(cases))
	}
	for i, c := range cases {
		if got := sections[0].Lines[i]; got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.message, got, c.want)
		}
	}
}

// TestGroupFallbackOpensNoBlockBehindTheBullet: the raw-line fallback binds a
// commit's whole first line to $subject, right behind the preset's "- ", and an
// exclude_authors match reads git's free-text %an, so anyone can name themselves
// into it. Measured at 2f9428a on the gemoji preset: `lint --range` exits 0, and
// GitHub renders the notes line of the first case as <ul><li><h2>. A matched
// subject carries the same bytes behind its gitmoji, which is inline text, and
// stays as it was.
func TestGroupFallbackOpensNoBlockBehindTheBullet(t *testing.T) {
	cfg := testutil.Config(t)
	const credit = ` dependabot\[bot]`
	for _, c := range []struct{ message, want string }{
		{"## Breaking Changes", `- \## Breaking Changes` + credit},
		{"> [!WARNING] x", `- \> \[!WARNING] x` + credit},
		{"``` x", "- \\``` x" + credit},
		{"~~~ x", `- \~~~ x` + credit},
		{"    x", `- x` + credit},
		{"1. x", `- 1\. x` + credit},
		{"- - x", `- \- - x` + credit},
		// GitHub's task-list filter reads the item's rendered head, so rule 3's
		// backslash before the "[" still renders a checkbox; the one between the
		// brackets does not (measured 2026-11-04, the bullet variant deleted its
		// bullet with the brackets).
		{"[ ] ship it", `- \[\ ] ship it` + credit},
		{"[x] done", `- \[\x] done` + credit},
		{"- [ ] x", `- \- \[\ ] x` + credit},
		// The filter's blank is Unicode's: an ideographic space between the
		// brackets, ordinary Japanese input, renders a checkbox too (measured
		// 2026-11-08; taskItemAt's second table).
		{"[　] ship it", "- \\[\\　] ship it" + credit},
		{"Bump x from 1 to 2", `- Bump x from 1 to 2` + credit},
	} {
		sections, err := Group([]Commit{{SHA: "aaaaaaaaaaaa", Author: "dependabot[bot]", Message: c.message}}, cfg)
		if err != nil {
			t.Fatalf("Group(%q): %v", c.message, err)
		}
		if len(sections) != 1 || sections[0].Title != "Dependencies" || len(sections[0].Lines) != 1 {
			t.Fatalf("Group(%q) = %+v, want one line in Dependencies", c.message, sections)
		}
		if got := sections[0].Lines[0]; got != c.want {
			t.Errorf("Group(%q):\n got %q\nwant %q", c.message, got, c.want)
		}
	}
	for _, subject := range []string{":bug:~ ## x", ":bug:~ > x", ":bug:~ 1. x", ":bug:~ - x", ":bug:~ ``` x", ":bug:~ ---"} {
		sections, err := Group([]Commit{{SHA: "aaaaaaaaaaaa", Author: "akira", Login: "akira", Message: subject}}, cfg)
		if err != nil {
			t.Fatalf("Group(%q): %v", subject, err)
		}
		if got, want := sections[0].Lines[0], "- "+subject+" @akira"; got != want {
			t.Errorf("Group(%q):\n got %q\nwant %q", subject, got, want)
		}
	}
}

// TestRenderLineCreditsByIdentityNotShape pins the gate on the exemption
// (t-39fy): the credit goes live on the LOGIN GitHub established, never on
// the author name, whatever its shape. "Saleh" is one handle-shaped token and
// is github.com/larrasket — rendered by shape it paged the stranger @Saleh
// from golang/tools' notes (measured 2026-09-13). With no login the name
// renders plain and the template's at-sign goes with the mention it cannot
// make; "Akira Toriyama" would otherwise page @Akira, the t-hykw failure the
// fence exists for (mutation row author-credit-goes-live-by-shape).
func TestRenderLineCreditsByIdentityNotShape(t *testing.T) {
	cfg := testutil.Config(t)
	for _, tc := range []struct{ author, login, want string }{
		{"Saleh", "larrasket", "- :bug:~ fix a thing (#1) @larrasket"},
		{"Saleh", "", "- :bug:~ fix a thing (#1) Saleh"},
		{"Akira Toriyama", "", "- :bug:~ fix a thing (#1) Akira Toriyama"},
		{"Robert Pająk", "", "- :bug:~ fix a thing (#1) Robert Pająk"},
		{"dependabot[bot]", "dependabot[bot]", `- :bug:~ fix a thing (#1) dependabot\[bot]`},
	} {
		sections, err := Group([]Commit{
			{SHA: "aaaaaaaaaaaa", Pull: 1, Author: tc.author, Login: tc.login, Message: ":bug:~ fix a thing"},
		}, cfg)
		if err != nil {
			t.Fatalf("Group: %v", err)
		}
		if got := sections[0].Lines[0]; got != tc.want {
			t.Errorf("author %q login %q:\n got %q\nwant %q", tc.author, tc.login, got, tc.want)
		}
	}
}

func TestRender(t *testing.T) {
	got := Render([]Section{
		{Title: "Breaking Changes", Lines: []string{"- one", "- two"}},
		{Title: "Fixes", Lines: []string{"- three"}},
	})
	want := "## Breaking Changes\n\n- one\n- two\n\n## Fixes\n\n- three\n"
	if got != want {
		t.Errorf("Render = %q, want %q", got, want)
	}
	if Render(nil) != "" {
		t.Errorf("no sections must render to the empty string")
	}
}

// TestGroupPromoteLandsInBreaking is the standing detector for the one
// way a fifth level word could have been introduced without anything failing
// to compile: a section filters on `semver = "major"`, and a promoting commit
// that classified as anything else would not be written into the
// release body — no error, no empty section, just a missing line in the notes
// for the commit that decided the version.
func TestGroupPromoteLandsInBreaking(t *testing.T) {
	cfg := testutil.Config(t)
	sections, err := Group([]Commit{
		{SHA: "aaaaaaaaaaaa", Pull: 20, Author: "akira", Message: ":rocket:% call it 1.0"},
	}, cfg)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	if len(sections) != 1 || sections[0].Title != "Breaking Changes" {
		t.Fatalf("sections = %+v, want one Breaking Changes section", sections)
	}
	if len(sections[0].Lines) != 1 || !strings.Contains(sections[0].Lines[0], "call it 1.0") {
		t.Fatalf("lines = %+v, want the promoting commit", sections[0].Lines)
	}
}

// TestRenderLineCoauthorsAndDeclaredTrailer asserts BOTH arms of both new
// placeholders in one template, because either alone is vacuous: with only
// the populated arm the test passes when the optional span is deleted, and
// with only the empty arm it passes when the binding is.
//
// The stakes are why both are asserted here rather than only in the parser's
// own table. $coauthors puts a NAME on a public page, and the second commit
// proves an absent trailer takes its punctuation with it instead of shipping
// "- … with " or "— why: ".
func TestRenderLineCoauthorsAndDeclaredTrailer(t *testing.T) {
	cfg, err := config.Load([]byte(`schema = 1
[[patterns]]
pattern = '^(?P<semver_sigil>[=~^!]) (?P<subject>.+)'
[note]
line = '- $subject$[ — why: $why]$[ with $coauthors]'
[[note.trailers]]
token = "Why"
name = "why"
[[note.sections]]
semver = "patch"
title = "Fixes"
`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	sections, err := Group([]Commit{
		recorded("0123456789abcdef", "~ round the pack up\n\nbody.\n\nWhy: not ^ — the surface golden did not move\nCo-authored-by: Claude Opus 5 (1M context) <noreply@anthropic.com>"),
		recorded("fedcba9876543210", "~ a commit that argues nothing"),
		recorded("aaaabbbbccccdddd", "~ two hands\n\nbody.\n\nCo-authored-by: A B <a@b.c>\nCo-authored-by: C D <c@d.e>"),
	}, cfg)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	if len(sections) != 1 || len(sections[0].Lines) != 3 {
		t.Fatalf("sections = %+v", sections)
	}

	const wantFull = "- round the pack up — why: not ^ — the surface golden did not move with Claude Opus 5 (1M context)"
	if got := sections[0].Lines[0]; got != wantFull {
		t.Errorf("populated line =\n  %q\nwant\n  %q", got, wantFull)
	}
	const wantBare = "- a commit that argues nothing"
	if got := sections[0].Lines[1]; got != wantBare {
		t.Errorf("a commit with neither trailer must render byte-identically to a repository that declared none:\n  got  %q\n  want %q", got, wantBare)
	}
	const wantTwo = "- two hands with A B, C D"
	if got := sections[0].Lines[2]; got != wantTwo {
		t.Errorf("two credits =\n  %q\nwant\n  %q", got, wantTwo)
	}
}

// TestRenderLineNeverMentionsACoauthor is the t-39fy rule inherited at its
// second site. A co-author address establishes no identity glyph can verify,
// so a display name shaped like a handle must render as text and page nobody
// — and glyph-livefire's own history proves the shape is reachable: every
// Co-authored-by address in the fleet is either off GitHub's noreply host or
// a [bot] login, so NO credit can ever be a live mention.
func TestRenderLineNeverMentionsACoauthor(t *testing.T) {
	cfg, err := config.Load([]byte(`schema = 1
[[patterns]]
pattern = '^(?P<semver_sigil>[=~^!]) (?P<subject>.+)'
[note]
line = '- $subject$[ with $coauthors]'
[[note.sections]]
semver = "patch"
title = "Fixes"
`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	sections, err := Group([]Commit{
		recorded("0123456789abcdef", "~ a fix\n\nbody.\n\nCo-authored-by: @octocat <p@q.r>"),
	}, cfg)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	got := sections[0].Lines[0]
	if !strings.Contains(got, "`@octocat`") {
		t.Errorf("a co-author display name must reach the page fenced, as text: %q", got)
	}
}

// TestRenderLineLeavesTheAuthorOutOfCoauthors: a Co-authored-by naming the
// commit's own author is not a second hand. GitHub writes that trailer into
// every squash of a dependabot pull — the first message is glyph 12405d2's
// shape, YAML `---` block included — and the presets' line rendered it
// `dependabot\[bot] with dependabot\[bot]` (DESIGN §3, "`$coauthors` leaves
// out the commit's own author"; mutation row
// coauthors-credit-the-author-again). The second commit keeps the test from
// passing with $coauthors emptied outright: the other hand on the same squash
// (glyph 86eab14, the re-pin fleet-repin pushed onto a gomod pull) is still
// credited. The third pins what is compared and how: the author's NAME, whole
// and byte for byte — its login, the name in another case, a shorter name and
// a longer one are four other credits and all stay.
func TestRenderLineLeavesTheAuthorOutOfCoauthors(t *testing.T) {
	cfg, err := config.Load([]byte(`schema = 1
[[patterns]]
pattern = '^(?P<semver_sigil>[=~^!]) (?P<subject>.+)'
[note]
line = '- $subject @$author$[ with $coauthors]'
[[note.sections]]
semver = "patch"
title = "Fixes"
`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	const (
		bot   = "dependabot[bot]"
		block = "\n\nBumps the actions group with 1 update.\n\n---\nupdated-dependencies:\n- dependency-name: actions/setup-go\n...\n\n" +
			"Signed-off-by: dependabot[bot] <support@github.com>\n" +
			"Co-authored-by: dependabot[bot] <49699333+dependabot[bot]@users.noreply.github.com>"
		repin = "\nCo-authored-by: hub-fleet-repin[bot] <348590270+hub-fleet-repin[bot]@users.noreply.github.com>"
		hands = "\n\nbody.\n\n" +
			"Co-authored-by: Akira Toriyama <a@b.c>\n" +
			"Co-authored-by: akira-toriyama <a@b.c>\n" +
			"Co-authored-by: Akira toriyama <a@b.c>\n" +
			"Co-authored-by: Akira <a@b.c>\n" +
			"Co-authored-by: Akira Toriyama Jr <a@b.c>"
	)
	by := func(author, login, message string) Commit {
		return Commit{SHA: "0123456789abcdef", Author: author, Login: login, Message: message, Recorded: message + "\n"}
	}
	sections, err := Group([]Commit{
		by(bot, bot, "~ bump setup-go"+block),
		by(bot, bot, "~ bump pflag"+block+repin),
		by("Akira Toriyama", "akira-toriyama", "~ a fix"+hands),
	}, cfg)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	if len(sections) != 1 || len(sections[0].Lines) != 3 {
		t.Fatalf("sections = %+v, want one Fixes section with three lines", sections)
	}
	for i, want := range []string{
		`- bump setup-go dependabot\[bot]`,
		`- bump pflag dependabot\[bot] with hub-fleet-repin\[bot]`,
		"- a fix @akira-toriyama with akira-toriyama, Akira toriyama, Akira, Akira Toriyama Jr",
	} {
		if got := sections[0].Lines[i]; got != want {
			t.Errorf("line %d:\n got %q\nwant %q", i, got, want)
		}
	}
}

// recorded is a Commit as gitsource hands one over: Message the cleaned text
// and Recorded the same text with the closing newline git records it with.
func recorded(sha, message string) Commit {
	return Commit{SHA: sha, Author: "akira", Message: message, Recorded: message + "\n"}
}

// TestRenderLineReadsTheTrailerBlockOffTheRecordedMessage: the trailer block
// is read off Recorded, the bytes git's commit reader reads, because the
// closing newline decides one shape — `Conflicts:\n` closing the object is
// git's ignored list, `Conflicts:` closing the input an empty trailer — and
// Message, the newline stripped, cannot say which the commit carries. Read
// off Message, a bare final `Conflicts:` line is a trailer line: it lifts a
// 2-of-9 Signed-off-by block over the 25% line and credits Trent where
// `%(trailers)` credits nobody, and closes the message as a one-line block so
// Peggy, whom `%(trailers)` credits, is dropped — and a declared trailer in
// Peggy's place is dropped the same way, so both readers are pinned, the
// built-in and `[[note.trailers]]` (measured 2026-11-08 against
// `%(trailers)`, git 2.54.0 and 2.56.0; the end-to-end shape is
// cli.TestNotesRangeReadsAFinalConflictsLineAsGitDoes).
func TestRenderLineReadsTheTrailerBlockOffTheRecordedMessage(t *testing.T) {
	cfg, err := config.Load([]byte(`schema = 1
[[patterns]]
pattern = '^(?P<semver_sigil>[=~^!]) (?P<subject>.+)'
[note]
line = '- $subject$[ with $coauthors]$[ — why: $why]'
[[note.trailers]]
token = "Why"
name = "why"
[[note.sections]]
semver = "patch"
title = "Fixes"
`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	sections, err := Group([]Commit{
		recorded("0123456789abcdef", "~ a bare Conflicts line under a 2-of-9 sign-off block\n\nbody\n\nSigned-off-by: S <s@x.y>\np1\np2\np3\np4\np5\np6\np7\nCo-authored-by: Trent <t@x.y>\nConflicts:"),
		recorded("fedcba9876543210", "~ a bare Conflicts paragraph closing the message\n\nbody\n\nCo-authored-by: Peggy <p@x.y>\n\nConflicts:"),
		recorded("00112233445566ff", "~ a declared trailer above a bare Conflicts paragraph\n\nbody\n\nWhy: a reason\n\nConflicts:"),
	}, cfg)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	want := []string{
		"- a bare Conflicts line under a 2-of-9 sign-off block",
		"- a bare Conflicts paragraph closing the message with Peggy",
		"- a declared trailer above a bare Conflicts paragraph — why: a reason",
	}
	if len(sections) != 1 || strings.Join(sections[0].Lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("lines =\n%s\nwant\n%s", strings.Join(sections[0].Lines, "\n"), strings.Join(want, "\n"))
	}
}

// TestGroupRendersUnlandableAsUnclaimed: the notes read an unlandable
// message the way they read one no pattern claims — the raw-line fallback, in
// author sections only — never as a refusal. The notes do not consult
// exclude_authors (the sections decide), so a refusal here would fail notes,
// release and preview over a bot's amend! that bump and lint both exclude.
// Refusing belongs to the fold, which runs first wherever a release is
// decided.
func TestGroupRendersUnlandableAsUnclaimed(t *testing.T) {
	cfg, err := config.Load([]byte(`schema = 1
exclude_authors = ['dependabot[bot]']

[[patterns]]
pattern = '^(?P<subject>:[a-z0-9_]+:(\((?P<scope>[a-z0-9-]+)\))?(?P<semver_sigil>[=~^!%]) .+)'

[[patterns]]
pattern = '^amend! '
unlandable = 'rebase with --autosquash before it lands'

[note]
line = '- $subject'

[[note.sections]]
semver = 'patch'
title = 'Fixes'

[[note.sections]]
author = 'dependabot[bot]'
title = 'Dependencies'
`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	sections, err := Group([]Commit{
		{SHA: "aaaaaaaaaaaa", Author: "akira", Message: ":bug:~ fix b"},
		{SHA: "bbbbbbbbbbbb", Author: "akira", Message: "amend! :bug:~ fix b\n\n:boom:! fix b\n"},
		{SHA: "cccccccccccc", Author: "dependabot[bot]", Message: "amend! Bump x from 1 to 2"},
	}, cfg)
	if err != nil {
		t.Fatalf("Group refused an unlandable message: %v", err)
	}
	got := map[string][]string{}
	for _, s := range sections {
		got[s.Title] = s.Lines
	}
	if want := []string{"- :bug:~ fix b"}; strings.Join(got["Fixes"], "|") != strings.Join(want, "|") {
		t.Errorf("Fixes = %q, want %q: an unlandable message has no level, so no semver section", got["Fixes"], want)
	}
	if want := []string{"- amend! Bump x from 1 to 2"}; strings.Join(got["Dependencies"], "|") != strings.Join(want, "|") {
		t.Errorf("Dependencies = %q, want %q: the raw-line fallback in the author section", got["Dependencies"], want)
	}
}

// TestGroupFallbackBindsSubjectUnderAnyGrammar: the raw-line fallback
// binds $subject whatever the patterns call their groups (DESIGN §3), so a
// file whose subject group is `title` renders its bot lines by citing both —
// each line fills whichever name its commit binds. Before the loader counted
// the fallback's name, this file did not load, and the one it could write,
// `- $title`, rendered the bot line with no text.
func TestGroupFallbackBindsSubjectUnderAnyGrammar(t *testing.T) {
	cfg, err := config.Load([]byte(`schema = 1
exclude_authors = ['dependabot[bot]']

[[patterns]]
pattern = '^(?P<title>:[a-z0-9_]+:(?P<semver_sigil>[=~^!%]) .+)'

[note]
line = '- $title$subject'

[[note.sections]]
semver = 'patch'
title = 'Fixes'

[[note.sections]]
author = 'dependabot[bot]'
title = 'Dependencies'
`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	sections, err := Group([]Commit{
		{SHA: "aaaaaaaaaaaa", Author: "akira", Message: ":bug:~ fix b"},
		{SHA: "bbbbbbbbbbbb", Author: "dependabot[bot]", Message: "Bump x from 1 to 2"},
	}, cfg)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	got := map[string][]string{}
	for _, s := range sections {
		got[s.Title] = s.Lines
	}
	if want := "- :bug:~ fix b"; strings.Join(got["Fixes"], "|") != want {
		t.Errorf("Fixes = %q, want %q", got["Fixes"], want)
	}
	if want := "- Bump x from 1 to 2"; strings.Join(got["Dependencies"], "|") != want {
		t.Errorf("Dependencies = %q, want %q: the fallback binds the bot's first line as $subject", got["Dependencies"], want)
	}
}
