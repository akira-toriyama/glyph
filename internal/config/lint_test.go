package config

import (
	"strings"
	"testing"
)

func TestLint(t *testing.T) {
	cfg := loadGemoji(t)
	cases := []struct {
		name    string
		message string
		author  string
		want    LintVerdict
	}{
		{"conforming message passes", ":bug:(cli)~ stop the crash", "akira", LintVerdict{OK: true}},
		{"skip pattern passes", "Merge pull request #1", "akira", LintVerdict{OK: true}},
		{"fixed-sigil pattern passes", `Revert ":memo:= x"`, "akira", LintVerdict{OK: true}},
		{"excluded author is not judged", "Bump x from 1 to 2", "dependabot[bot]", LintVerdict{Excluded: true}},
		{"excluded author with conforming message still excluded", ":bug:~ fix", "renovate[bot]", LintVerdict{Excluded: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := cfg.Lint(c.message, c.author); got != c.want {
				t.Errorf("Lint(%q, %q) = %+v, want %+v", c.message, c.author, got, c.want)
			}
		})
	}
}

// TestLintHasNoTaste asserts the ratified stance: lint checks that a pattern
// claims the message, never whether the combination is advisable. A docs
// change carrying a major sigil is the author's call.
func TestLintHasNoTaste(t *testing.T) {
	cfg := loadGemoji(t)
	for _, msg := range []string{
		":memo:! docs change that declares itself breaking",
		":boom:= a boom that moves nothing",
		":bug:(scope)! a bug fix that majors",
	} {
		if got := cfg.Lint(msg, "akira"); !got.OK {
			t.Errorf("Lint(%q) = %+v, want OK — combinations are the author's call", msg, got)
		}
	}
}

// TestLintEmptyAuthorIsAlwaysJudged pins WHY an empty exclude_authors entry is
// refused at load rather than tolerated at lint. lint --message, and lint
// --stdin under a git merge (git exports no author to the hook there), judge
// under the empty author; a config carrying an empty entry therefore excludes
// every such message, and a message matching no pattern exits 0. Measured against
// the binary before the load refusal existed: exit 0 with the entry, exit 3
// with only that entry removed.
//
// The second arm is the one with teeth. Lint still matches "" against ""
// deliberately — the comparison is one line and has no business knowing which
// callers pass an empty author — so the load refusal is the ONLY thing between
// a stray comma and a dead gate. Assert that here, or a later reader deletes
// the refusal believing Lint defends itself.
func TestLintEmptyAuthorIsAlwaysJudged(t *testing.T) {
	cfg := loadGemoji(t)
	if got := cfg.Lint("no gitmoji, no sigil, nothing", ""); got.OK || got.Excluded {
		t.Fatalf("Lint(_, \"\") = %+v, want a violation — the empty author is never excluded", got)
	}

	unreachable := *cfg
	unreachable.ExcludeAuthors = []string{""}
	if got := unreachable.Lint("no gitmoji, no sigil, nothing", ""); !got.Excluded {
		t.Fatalf("Lint under an empty entry = %+v, want Excluded — if this no longer holds, the load refusal has moved and its message is now wrong", got)
	}
}

func TestLintViolations(t *testing.T) {
	cfg := loadGemoji(t)
	t.Run("no pattern matches", func(t *testing.T) {
		got := cfg.Lint("fix: wrong grammar", "akira")
		if got.OK || got.Excluded {
			t.Fatalf("Lint = %+v, want violation", got)
		}
		if !strings.Contains(got.Reason, "matches none") {
			t.Errorf("Reason = %q", got.Reason)
		}
	})
	t.Run("capture outside the alphabet", func(t *testing.T) {
		loose := mustLoad(t, "schema = 1\n[[patterns]]\npattern = '^(?P<semver_sigil>.) '\n")
		got := loose.Lint("z broken", "akira")
		if got.OK || got.Excluded {
			t.Fatalf("Lint = %+v, want violation", got)
		}
		if !strings.Contains(got.Reason, "invalid semver_sigil") {
			t.Errorf("Reason = %q", got.Reason)
		}
	})
}

// TestLintViolationQuotesTheForm pins the no-pattern-matches violation to
// commit.template (t-s1q0). Under the preset the refusal carries the subject
// form as the file wrote it, so the reader is told the shape instead of being
// sent to re-derive it from the winning regex; a config with no [commit] block
// keeps the bare pointer, because there is no line to quote.
func TestLintViolationQuotesTheForm(t *testing.T) {
	cfg := loadGemoji(t)
	got := cfg.Lint("fix: wrong grammar", "akira")
	if got.OK || got.Excluded {
		t.Fatalf("Lint = %+v, want violation", got)
	}
	const form = "<:code:>[(scope: a-z 0-9 -)]<semver_sigil> <subject>"
	if !strings.Contains(got.Reason, form) {
		t.Errorf("Reason = %q, want it to quote the template's first line %q", got.Reason, form)
	}
	const alphabet = "= none / ~ patch / ^ minor / ! major / % promote to 1.0.0"
	if !strings.Contains(got.Reason, alphabet) {
		t.Errorf("Reason = %q, want each sigil given with its level (%q): the sigil is the part a refused subject most often lacks, and a bare alphabet does not say which one is right", got.Reason, alphabet)
	}

	bare := mustLoad(t, "schema = 1\n[[patterns]]\npattern = '^(?P<semver_sigil>[=~^!%]) '\n")
	if got := bare.Lint("no sigil", "akira"); got.OK || !strings.Contains(got.Reason, "see glyph.toml") {
		t.Errorf("no-template Reason = %q, want the bare pointer", got.Reason)
	}
}

// TestAuthoringRefusalOffersNoAuthorExclusion: LintAuthoring judges under the
// empty author, which exclude_authors cannot name, so its refusal stops at the
// form; Lint judges a real author and keeps the exclusion. Beyond that clause
// the two sentences are one, so the hook and CI still read alike.
func TestAuthoringRefusalOffersNoAuthorExclusion(t *testing.T) {
	const exclude = ", or exclude the author"
	for name, cfg := range map[string]*Config{
		"with a template": loadGemoji(t),
		"no template":     mustLoad(t, "schema = 1\n[[patterns]]\npattern = '^(?P<semver_sigil>[=~^!%]) '\n"),
	} {
		t.Run(name, func(t *testing.T) {
			authoring := cfg.LintAuthoring("fix: wrong grammar", "")
			if authoring.OK || strings.Contains(authoring.Reason, "exclude the author") {
				t.Errorf("LintAuthoring = %+v, want a refusal that does not offer to exclude the author", authoring)
			}
			history := cfg.Lint("fix: wrong grammar", "akira")
			if history.OK || !strings.HasSuffix(history.Reason, exclude) {
				t.Errorf("Lint = %+v, want a refusal ending %q", history, exclude)
			}
			if strings.TrimSuffix(history.Reason, exclude) != authoring.Reason {
				t.Errorf("the refusals differ beyond the exclusion:\n history   %q\n authoring %q", history.Reason, authoring.Reason)
			}
		})
	}
}

func TestSubjectForm(t *testing.T) {
	cases := []struct{ template, want string }{
		{"\n<:code:>[(scope)]<semver_sigil> <subject>\n\n[<body>]\n", "<:code:>[(scope)]<semver_sigil> <subject>"},
		{"  <type>: <subject>  ", "<type>: <subject>"},
		{"\n\n", ""},
		{"", ""},
	}
	for _, c := range cases {
		cfg := &Config{commit: commit{template: c.template}}
		if got := cfg.subjectForm(); got != c.want {
			t.Errorf("subjectForm(%q) = %q, want %q", c.template, got, c.want)
		}
	}
}
