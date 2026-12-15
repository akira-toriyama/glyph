package bump

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/akira-toriyama/glyph/v8/internal/config"
	"github.com/akira-toriyama/glyph/v8/internal/core"
)

// testCfg is a file of the fold's own, reduced to what the fold reads: a
// gemoji grammar, a revert pattern with a fixed sigil, the merge skip, and the
// bot exclusions.
func testCfg(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Load([]byte(`schema = 1
exclude_authors = ['dependabot[bot]']

[[patterns]]
pattern = '^:[a-z0-9_]+:(\((?P<scope>[a-z0-9-]+)\))?(?P<semver_sigil>[=~^!%]) (?P<subject>.+)'

[[patterns]]
pattern = '^Revert "(?P<subject>.+)"'
semver_sigil = '~'

[[patterns]]
pattern = '^Merge '
skip = true
`))
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	return cfg
}

func TestLevelOf(t *testing.T) {
	cases := []struct {
		sigil config.Sigil
		want  Level
	}{
		{config.SigilNone, LevelNone},
		{config.SigilPatch, LevelPatch},
		{config.SigilMinor, LevelMinor},
		{config.SigilMajor, LevelMajor},
		// '%' is a breaking change like any other to every reader of Level;
		// what makes it more lives in Decision.promote, not on the lattice.
		{config.SigilPromote, LevelMajor},
	}
	for _, c := range cases {
		if got := LevelOf(c.sigil); got != c.want {
			t.Errorf("LevelOf(%v) = %v, want %v", c.sigil, got, c.want)
		}
	}
}

// TestDecisionSigilIsTheHighestSigilFolded: Decision.Sigil is the highest
// sigil among the commits a decision was folded from, in the order = ~ ^ ! %,
// for every non-empty set of the five — promote above major, since a `!`
// beside a `%` folds to a major that also promotes. It is also the one sigil
// a single commit carries to fold to the same decision, which is what lets a
// pull request's title say of the pull what its commits say (DESIGN §6, "A
// pull title's sigil is computed from the pull's commits").
func TestDecisionSigilIsTheHighestSigilFolded(t *testing.T) {
	cfg := testCfg(t)
	order := []config.Sigil{config.SigilNone, config.SigilPatch, config.SigilMinor, config.SigilMajor, config.SigilPromote}
	for set := 1; set < 1<<len(order); set++ {
		var commits []Commit
		top := order[0]
		for i, s := range order {
			if set&(1<<i) != 0 {
				commits = append(commits, Commit{SHA: "c", Author: "akira-toriyama", Message: ":wrench:" + s.String() + " change a thing"})
				top = s
			}
		}
		_, dec, err := Fold(commits, cfg)
		if err != nil {
			t.Fatalf("Fold: %v", err)
		}
		if got := dec.Sigil(); got != top {
			t.Errorf("set %05b: Decision.Sigil() = %s, want %s, the highest folded", set, got, top)
		}
		_, alone, err := Fold([]Commit{{SHA: "t", Author: "akira-toriyama", Message: ":wrench:" + dec.Sigil().String() + " the title"}}, cfg)
		if err != nil {
			t.Fatalf("Fold: %v", err)
		}
		if alone != dec {
			t.Errorf("set %05b: one commit carrying %s folds to %+v, want the set's own %+v", set, dec.Sigil(), alone, dec)
		}
	}
	if got := (Decision{}).Sigil(); got != config.SigilNone {
		t.Errorf("a decision folded from nothing answers %s, want =", got)
	}
}

func TestFold(t *testing.T) {
	cfg := testCfg(t)
	cases := []struct {
		name    string
		commits []Commit
		want    Level
	}{
		{"empty range is none", nil, LevelNone},
		{"max wins over the lattice", []Commit{
			{SHA: "a", Author: "akira", Message: ":memo:= reword"},
			{SHA: "b", Author: "akira", Message: ":sparkles:^ add"},
			{SHA: "c", Author: "akira", Message: ":bug:~ fix"},
		}, LevelMinor},
		{"order cannot move the version", []Commit{
			{SHA: "c", Author: "akira", Message: ":bug:~ fix"},
			{SHA: "b", Author: "akira", Message: ":sparkles:^ add"},
			{SHA: "a", Author: "akira", Message: ":memo:= reword"},
		}, LevelMinor},
		{"major short-circuits nothing but still tops", []Commit{
			{SHA: "a", Author: "akira", Message: ":boom:! drop the flag"},
			{SHA: "b", Author: "akira", Message: ":memo:= reword"},
		}, LevelMajor},
		{"fixed sigil folds like a captured one", []Commit{
			{SHA: "a", Author: "akira", Message: `Revert ":sparkles:^ add"`},
		}, LevelPatch},
		{"skip pattern leaves the fold", []Commit{
			{SHA: "a", Author: "akira", Message: "Merge pull request #1"},
			{SHA: "b", Author: "akira", Message: ":bug:~ fix"},
		}, LevelPatch},
		{"all-none folds to none", []Commit{
			{SHA: "a", Author: "akira", Message: ":memo:= reword"},
		}, LevelNone},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, got, err := Fold(c.commits, cfg)
			if err != nil {
				t.Fatalf("Fold: %v", err)
			}
			if got.Level != c.want {
				t.Errorf("Fold = %v, want %v", got.Level, c.want)
			}
			if got.promote {
				t.Errorf("Fold promoted a range holding no '%%' commit")
			}
		})
	}
}

// TestFoldRefusesUnmatched asserts the ratified Q2 decision: a
// non-excluded commit no pattern claims refuses the whole range with the lint
// verdict, never folds as a silent none.
func TestFoldRefusesUnmatched(t *testing.T) {
	cfg := testCfg(t)
	_, _, err := Fold([]Commit{
		{SHA: "aaa1", Author: "akira", Message: ":bug:~ fine"},
		{SHA: "bbb2", Author: "akira", Message: "fix: wrong grammar entirely"},
	}, cfg)
	if err == nil {
		t.Fatalf("Fold accepted a range holding an unmatched commit")
	}
	if ce, ok := errors.AsType[*core.Error](err); !ok || ce.Code != core.CodeLint {
		t.Fatalf("err = %v, want *core.Error with CodeLint (exit 3)", err)
	}
	if !strings.Contains(err.Error(), "bbb2") {
		t.Errorf("refusal must name the offending commit: %v", err)
	}
}

// TestFoldNamesEveryRefusal: the fold reads the whole range before it
// refuses (Refusal), so every refused commit is a details row, in range
// order, and the message counts the rest. Stopping at the first answered a
// three-commit cleanup with three separate red runs.
func TestFoldNamesEveryRefusal(t *testing.T) {
	cfg := testCfg(t)
	_, _, err := Fold([]Commit{
		{SHA: "aaa1", Author: "akira", Message: "fix: the first wrong grammar"},
		{SHA: "bbb2", Author: "akira", Message: "fix: the second wrong grammar"},
		{SHA: "ccc3", Author: "akira", Message: "fix: the third wrong grammar"},
	}, cfg)
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Code != core.CodeLint {
		t.Fatalf("err = %v, want *core.Error with CodeLint (exit 3)", err)
	}
	rows, ok := ce.Details.([]Refusal)
	if !ok {
		t.Fatalf("details = %#v, want []Refusal", ce.Details)
	}
	var shas []string
	for _, r := range rows {
		shas = append(shas, r.SHA)
	}
	if want := []string{"aaa1", "bbb2", "ccc3"}; !slices.Equal(shas, want) {
		t.Errorf("details name %q, want every refused commit in range order %q", shas, want)
	}
	if want := "(+2 more violation(s), all in details)"; !strings.Contains(ce.Msg, want) {
		t.Errorf("refusal %q does not count the rest as %q", ce.Msg, want)
	}
}

// TestFoldSeveralUnmatchedRowsCarryTheUnmatchedRemedy: two commits no pattern
// claims close on the remedy one of them alone gets. Closed on the count
// alone, the usual red run (several bad commits) named no next step (mutation
// row fold-several-refused-commits-name-no-remedy).
func TestFoldSeveralUnmatchedRowsCarryTheUnmatchedRemedy(t *testing.T) {
	cfg := testCfg(t)
	_, _, err := Fold([]Commit{
		{SHA: "aaa1", Author: "akira", Message: "fix: the first wrong grammar"},
		{SHA: "bbb2", Author: "akira", Message: "fix: the second wrong grammar"},
	}, cfg)
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Code != core.CodeLint {
		t.Fatalf("err = %v, want *core.Error with CodeLint (exit 3)", err)
	}
	if want := " (+1 more violation(s), all in details); refusing to version the range" + unmatchedRemedy; !strings.HasSuffix(ce.Msg, want) {
		t.Errorf("refusal %q must close on the remedy one row alone gets (%q)", ce.Msg, want)
	}
}

// TestFoldMixedRangeCarriesEachRemedyOnce: unmatched rows beside an
// unlandable one close on both remedies, in row order, each once — the
// unmatched remedy alone tells the unlandable commit to add a pattern or
// exclude its author, which is how its refusal is defeated.
func TestFoldMixedRangeCarriesEachRemedyOnce(t *testing.T) {
	cfg, err := config.Load([]byte(`schema = 1

[[patterns]]
pattern = '^:[a-z0-9_]+:(\((?P<scope>[a-z0-9-]+)\))?(?P<semver_sigil>[=~^!%]) (?P<subject>.+)'

[[patterns]]
pattern = '^amend! '
unlandable = 'rebase with --autosquash before it lands'
`))
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	_, _, err = Fold([]Commit{
		{SHA: "aaa1", Author: "akira", Message: "no gitmoji leads this subject"},
		{SHA: "bbb2", Author: "akira", Message: "amend! :bug:~ fix b\n\n:boom:! fix b\n"},
		{SHA: "ccc3", Author: "akira", Message: "nor this one"},
	}, cfg)
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Code != core.CodeLint {
		t.Fatalf("err = %v, want *core.Error with CodeLint (exit 3)", err)
	}
	if want := " (+2 more violation(s), all in details); refusing to version the range" + unmatchedRemedy + unlandableRemedy; !strings.HasSuffix(ce.Msg, want) {
		t.Errorf("refusal %q must close on each distinct remedy once, in row order (%q)", ce.Msg, want)
	}
}

// TestFoldExcludesAuthorBeforeMatching asserts the exclusion ORDER:
// exclude_authors exists for bots, whose messages are exactly the ones the
// patterns do not describe, so the author check must run before the message
// is matched — a bot's unmatched message is not a range refusal.
func TestFoldExcludesAuthorBeforeMatching(t *testing.T) {
	cfg := testCfg(t)
	_, got, err := Fold([]Commit{
		{SHA: "a", Author: "dependabot[bot]", Message: "Bump golang.org/x/text from 0.1 to 0.2"},
		{SHA: "b", Author: "akira", Message: ":bug:~ fix"},
	}, cfg)
	if err != nil {
		t.Fatalf("Fold refused a range over an excluded author's message: %v", err)
	}
	if got.Level != LevelPatch {
		t.Errorf("Fold = %v, want patch (bot commit contributes nothing)", got.Level)
	}
	// The exclusion also silences a would-be level, not only a would-be error.
	_, got, err = Fold([]Commit{
		{SHA: "a", Author: "dependabot[bot]", Message: ":boom:! bot claims a major"},
		{SHA: "b", Author: "akira", Message: ":memo:= reword"},
	}, cfg)
	if err != nil {
		t.Fatalf("Fold: %v", err)
	}
	if got.Level != LevelNone {
		t.Errorf("Fold = %v, want none (excluded author cannot move the version)", got.Level)
	}
}

// TestFoldPromoteIsOrderIndependent asserts that the promote half of
// the fold is OR — a '%' anywhere in the range promotes it, and where it sits
// among the other commits cannot change the answer. Order-independence is the
// property that lets a squash merge reorder a pull request's commits without
// moving the version, and promote had to earn it separately from the lattice.
func TestFoldPromoteIsOrderIndependent(t *testing.T) {
	cfg := testCfg(t)
	promote := Commit{SHA: "p", Author: "akira", Message: ":rocket:% call it 1.0"}
	fix := Commit{SHA: "f", Author: "akira", Message: ":bug:~ fix"}
	feature := Commit{SHA: "s", Author: "akira", Message: ":sparkles:^ add"}
	orders := map[string][]Commit{
		"first":  {promote, fix, feature},
		"middle": {fix, promote, feature},
		"last":   {fix, feature, promote},
	}
	for name, commits := range orders {
		t.Run(name, func(t *testing.T) {
			_, got, err := Fold(commits, cfg)
			if err != nil {
				t.Fatalf("Fold: %v", err)
			}
			if !got.promote {
				t.Fatalf("Fold dropped the promote with '%%' %s: %+v", name, got)
			}
			if got.Level != LevelMajor {
				t.Fatalf("Fold = %v, want major (a promotion is breaking)", got.Level)
			}
		})
	}
}

// TestFoldPromoteClassifiesAsMajor pins the verdict ROW a '%' commit
// produces, which is what the release notes and pr-verdict read: the sigil
// column keeps the '%' the author wrote, and the level column says major so
// the commit lands in Breaking Changes instead of vanishing from every
// surface that filters on a closed four-word vocabulary.
func TestFoldPromoteClassifiesAsMajor(t *testing.T) {
	cfg := testCfg(t)
	rows, got, err := Fold([]Commit{
		{SHA: "p", Author: "akira", Message: ":rocket:% call it 1.0"},
	}, cfg)
	if err != nil {
		t.Fatalf("Fold: %v", err)
	}
	if !got.promote || got.Level != LevelMajor {
		t.Fatalf("fold = %+v, want {major true}", got)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if rows[0].Sigil != "%" || rows[0].Level != "major" {
		t.Fatalf("row = %+v, want sigil %%%% and level major", rows[0])
	}
}

func TestFoldPropagatesConfigBug(t *testing.T) {
	cfg, err := config.Load([]byte("schema = 1\n[[patterns]]\npattern = '^(?P<semver_sigil>.) '\n"))
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	_, _, err = Fold([]Commit{{SHA: "abc3", Author: "akira", Message: "z captured outside the alphabet"}}, cfg)
	if err == nil {
		t.Fatalf("Fold accepted an unparseable sigil capture")
	}
	if ce, ok := errors.AsType[*core.Error](err); !ok || ce.Code != core.CodeLint {
		t.Fatalf("err = %v, want *core.Error with CodeLint", err)
	}
	if !strings.Contains(err.Error(), "abc3") {
		t.Errorf("error must name the commit that surfaced the config bug: %v", err)
	}
}

// TestFoldCarriesTheWinningPatternsWarn pins the fold half of the warn
// mechanism: a commit claimed by a warned pattern folds normally — the
// verdict is unchanged — and its row carries the pattern's message, which is
// how the machine surface (bump --json) names the warned commits and the CLI
// surfaces each one. Silent here would mean a warned pattern's commits fold
// as none with nothing said — the exact hole the warn key exists to keep
// visible (measured under the fleet's retired v1-acceptance window as a
// release that stopped).
func TestFoldCarriesTheWinningPatternsWarn(t *testing.T) {
	cfg, err := config.Load([]byte(`schema = 1

[[patterns]]
pattern = '^:[a-z0-9_]+:(\((?P<scope>[a-z0-9-]+)\))?(?P<semver_sigil>[=~^!%]) (?P<subject>.+)'

[[patterns]]
pattern = '^:[a-z0-9_]+:(\((?P<scope>[a-z0-9-]+)\))? (?P<subject>.+)'
semver_sigil = '='
warn = 'no sigil: folds as none'
`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	rows, dec, ferr := Fold([]Commit{
		{SHA: "aaaa", Author: "akira", Message: ":sparkles: v1 subject with no sigil"},
		{SHA: "bbbb", Author: "akira", Message: ":bug:~ a strict fix"},
	}, cfg)
	if ferr != nil {
		t.Fatalf("Fold: %v", ferr)
	}
	if dec.Level != LevelPatch {
		t.Fatalf("level = %v, want patch — a warned match must not change the verdict", dec.Level)
	}
	if rows[0].Warn != "no sigil: folds as none" {
		t.Errorf("warned commit's row = %+v, want the pattern's warn message on it", rows[0])
	}
	if rows[1].Warn != "" {
		t.Errorf("strict commit's row = %+v, want no warning", rows[1])
	}
}

// TestFoldRefusesUnlandable is Q2 applied to the unlandable key: a
// range holding a message an unlandable pattern claims is refused whole, with
// that pattern's reason, and never folds as the level of whatever else the
// range holds. The measured hole this closes (t-t84a): with git's amend!
// skipped, ':bug:~ fix b' plus its `--fixup=reword:` carrying ':boom:! fix b'
// folded to patch, while the history autosquash writes folds to major.
//
// The remedy tail is part of the decision: the unmatched one says "add a
// pattern, or exclude the author", which for an unlandable message is how the
// refusal gets defeated rather than satisfied.
func TestFoldRefusesUnlandable(t *testing.T) {
	cfg, err := config.Load([]byte(`schema = 1
exclude_authors = ['dependabot[bot]']

[[patterns]]
pattern = '^:[a-z0-9_]+:(\((?P<scope>[a-z0-9-]+)\))?(?P<semver_sigil>[=~^!%]) (?P<subject>.+)'

[[patterns]]
pattern = '^amend! '
unlandable = 'rebase with --autosquash before it lands'
`))
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	_, _, err = Fold([]Commit{
		{SHA: "aaa1", Author: "akira", Message: ":bug:~ fix b"},
		{SHA: "bbb2", Author: "akira", Message: "amend! :bug:~ fix b\n\n:boom:! fix b\n"},
	}, cfg)
	if err == nil {
		t.Fatalf("Fold folded a range holding an unlandable amend! — the verdict it returns is the pre-autosquash one")
	}
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Code != core.CodeLint {
		t.Fatalf("err = %v, want *core.Error with CodeLint (exit 3)", err)
	}
	for _, want := range []string{"bbb2", "unlandable: rebase with --autosquash before it lands", "refusing to version the range", "must start past it"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q is missing %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "add a pattern") {
		t.Errorf("refusal %q advises adding a pattern, which is how an unlandable refusal is defeated", err)
	}
	refusals, ok := ce.Details.([]Refusal)
	if !ok || len(refusals) != 1 || !strings.Contains(refusals[0].Detail, "unlandable") {
		t.Errorf("details = %#v, want one refusal carrying the unlandable reason", ce.Details)
	}

	// Exclusion still precedes the message: a bot's amend! is not refused.
	if _, got, err := Fold([]Commit{
		{SHA: "a", Author: "dependabot[bot]", Message: "amend! Bump x"},
		{SHA: "b", Author: "akira", Message: ":bug:~ fix"},
	}, cfg); err != nil || got.Level != LevelPatch {
		t.Errorf("an excluded author's unlandable message: level %v err %v, want patch and no refusal", got.Level, err)
	}
}

// TestFirstLine pins FirstLine's contract (fold.go): the one subject
// definition fold refusals, lint findings and the notes fallback share is the
// first line with its CR trimmed, so a CRLF message — the GitHub API hands one
// back verbatim — never presents `subject\r`.
func TestFirstLine(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"LF subject and body":   {":bug:~ fix a crash\n\nBody.", ":bug:~ fix a crash"},
		"CRLF subject and body": {"fixup! :bug:~ fix a crash\r\nBody.", "fixup! :bug:~ fix a crash"},
		"lone trailing CR":      {":bug:~ fix a crash\r", ":bug:~ fix a crash"},
		"single line":           {":bug:~ fix a crash", ":bug:~ fix a crash"},
		"empty message":         {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := FirstLine(tc.in); got != tc.want {
				t.Errorf("FirstLine(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// TestDecidingReasonNamesTheCommitThatDecided: the reason is the oldest row
// at the folded level, and on a promoted range the oldest '%' row even when a
// '!' before it reaches the same level — the '%' is what chose the version.
func TestDecidingReasonNamesTheCommitThatDecided(t *testing.T) {
	rows := []Row{
		{SHA: "1111111aaaa", Subject: "fix a crash", Sigil: "~", Level: "patch"},
		{SHA: "2222222bbbb", Subject: "drop the old API", Sigil: "!", Level: "major"},
		{SHA: "3333333cccc", Subject: "call it 1.0", Sigil: "%", Level: "major"},
		{SHA: "4444444dddd", Subject: "call it 1.0 again", Sigil: "%", Level: "major"},
	}
	cases := []struct {
		name string
		dec  Decision
		want string
	}{
		{"oldest row at the level", Decision{Level: LevelMajor}, `2222222 ! "drop the old API" → major`},
		{"promoted range", Decision{Level: LevelMajor, promote: true}, `3333333 % "call it 1.0" → promote`},
		{"no row at the level", Decision{Level: LevelMinor}, "level minor"},
	}
	for _, c := range cases {
		if got := DecidingReason(rows, c.dec); got != c.want {
			t.Errorf("%s: DecidingReason = %q, want %q", c.name, got, c.want)
		}
	}
}
