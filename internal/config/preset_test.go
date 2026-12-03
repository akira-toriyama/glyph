package config

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestPresetsShareOnePackagesBlock: the commented [[packages]] paragraph is
// what `glyph init` writes into an adopter's file about a shipped feature, and
// it is the same paragraph under every grammar. It was once typed into each
// preset separately, and the copies drifted — the gemoji copy said packages
// is a verdict input while the conventional copy told the same binary's
// adopters the walk "is still being built". One embedded snippet is the fix;
// this pins that every preset carries it, once, and that what it says is the
// shipped state.
func TestPresetsShareOnePackagesBlock(t *testing.T) {
	const open = "\n# Independently versioned lines in one repository"
	const close = "\n[commit]\n"
	var want []byte
	for _, name := range PresetNames() {
		data, ok := Preset(name)
		if !ok {
			t.Fatalf("Preset(%s) missing", name)
		}
		i := bytes.Index(data, []byte(open))
		j := bytes.Index(data, []byte(close))
		if i < 0 || j < 0 || j < i {
			t.Fatalf("preset %s: packages block not found above [commit] (open=%d close=%d)", name, i, j)
		}
		block := data[i:j]
		if bytes.Count(data, []byte(open)) != 1 {
			t.Errorf("preset %s carries the packages block %d times, want once", name, bytes.Count(data, []byte(open)))
		}
		if strings.Contains(string(block), "Not yet a verdict input") {
			t.Errorf("preset %s still calls packages \"Not yet a verdict input\" — the walk shipped (DESIGN §4.1)", name)
		}
		if !strings.Contains(string(block), "A verdict input wherever a diff can be read") {
			t.Errorf("preset %s: packages block does not say packages is a verdict input", name)
		}
		if want == nil {
			want = block
			continue
		}
		if !bytes.Equal(block, want) {
			t.Errorf("preset %s: packages block differs from the first preset's — one snippet, one wording", name)
		}
	}
}

// TestPresetFormNamesTheScopeAlphabet: the template's first line is the one
// sentence a refused author reads (DESIGN §2, "A refusal quotes the form"),
// and the presets' scope alphabet `[a-z0-9-]` lived in the regex alone — so a
// `(Foo_Bar)` scope, a space before the sigil and none after it all drew the
// same `write it as <:code:>[(scope)]<semver_sigil> <subject>`, a form the
// refused message already fits to the eye (measured 2026-11-04 at 2f9428a and
// v6.1.0, t-rpqp: one detail for all four inputs). The form names the
// alphabet in the scope's place; the spacing it already shows answers the
// other two. The template stays unparsed: this reads the quoted line, not a
// schema key.
func TestPresetFormNamesTheScopeAlphabet(t *testing.T) {
	for preset, scoped := range map[string]string{
		"gemoji":       ":bug:(Foo_Bar)~ fix the thing",
		"conventional": "fix(Foo_Bar)~: fix the thing",
	} {
		t.Run(preset, func(t *testing.T) {
			data, ok := Preset(preset)
			if !ok {
				t.Fatalf("Preset(%s) missing", preset)
			}
			cfg, err := Load(data)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			v := cfg.Lint(scoped, "akira")
			if v.OK || v.Excluded {
				t.Fatalf("Lint(%q) = %+v, want a violation: Foo_Bar is outside the scope alphabet", scoped, v)
			}
			if !strings.Contains(v.Reason, "write it as ") || !strings.Contains(v.Reason, "[(scope: a-z 0-9 -)]") {
				t.Errorf("Reason = %q, want the quoted form to name the scope alphabet as [(scope: a-z 0-9 -)]", v.Reason)
			}
		})
	}
}

// TestPresetsCountARevertAsTheCommitItReverts: under every shipped preset a
// revert counts as the commit it reverts (DESIGN §3, "A revert counts as the
// commit it reverts"). git and GitHub keep the reverted subject inside the
// quotes, nested once per revert, so each chain is read at the sigil and the
// scope of the grammar's subject inside it. An even number of reverts — a
// Reapply counting as two — brings the change back at its own sigil; an odd
// number takes it away at that sigil; a = inside the quotes counts as ~
// whatever the number, because a squash title can carry a lower sigil than
// its pull's commits; and an odd number over a ^ is unlandable, because only
// the revert's author knows whether a published release offers the feature.
// The subject is the whole line wherever a chain lands, so the release body
// says a revert happened. A chain whose quotes do not open with a subject the
// grammar reads, and the placeholder git revert --reference writes, are
// unlandable too.
//
// Each refusal is the whole instruction at the gate, so the test holds what
// it must carry: how to find out whether a release offers the feature (the
// tag lookup, and which of the tags it lists count under [[packages]], where
// it lists the tags of every line), which answer gives which sigil (inverted,
// the reason ships the unsafe one), the reword with the reverted commit's
// scope (without it a revert of shared files is refused under [[packages]]),
// a command whose sigil the author has to fill in (a pasted default ships the
// unsafe answer), single-quoted where the sigil goes (inside double quotes an
// interactive shell reads the !: of a conventional ! as a history event), and
// that the command amends the last commit only. The reword each reason
// spells is claimed by the grammar at the sigil written. Every chain but one
// is what git 2.54.0 or GitHub's Revert button writes, measured through the
// binary under both presets on 2026-12-03 (t-k9n2); Revert "Reapply "Revert "%s"""
// is synthetic — git never writes Reapply "Revert " — and stays to put a
// Reapply between a pair of Reverts.
func TestPresetsCountARevertAsTheCommitItReverts(t *testing.T) {
	grammar := map[string]struct {
		forms     []string // the grammar's subject, once per shape of code or type its class admits: %[1]s is "(scope)" or "", %[2]s the sigil
		reword    string   // the subject a reason asks for, ahead of the text git wrote
		sigilless string   // the grammar's shape with no sigil
	}{
		"gemoji":       {[]string{":sparkles:%s%s add x", ":white_check_mark:%s%s add x", ":100:%s%s add x"}, ":rewind:(<scope>)<sigil>", ":sparkles: add x"},
		"conventional": {[]string{"feat%s%s: add x", "docs%s%s: add x"}, "revert(<scope>)<sigil>:", "feat: add x"},
	}
	odd := []string{`Revert "%s"`, `Revert "%s (#20)" (#21)`, `Revert "Reapply "%s""`, `Revert "Revert "Revert "%s"""`}
	even := []string{`Reapply "%s"`, `Revert "Revert "%s (#20)" (#21)"`, `Reapply "Reapply "%s""`, `Revert "Reapply "Revert "%s"""`}
	const body = "\n\nThis reverts commit 0123456789abcdef0123456789abcdef01234567."
	for _, name := range PresetNames() {
		t.Run(name, func(t *testing.T) {
			g, ok := grammar[name]
			if !ok {
				t.Fatalf("preset %q has no messages here: say what its grammar's subjects and reword look like", name)
			}
			data, _ := Preset(name)
			cfg := mustLoad(t, string(data))
			subject := func(form, scope string, sigil Sigil) string {
				if scope != "" {
					scope = "(" + scope + ")"
				}
				return fmt.Sprintf(form, scope, string(sigil))
			}
			reworded := func(scope string, sigil Sigil, text string) string {
				prefix := strings.Replace(g.reword, "<sigil>", string(sigil), 1)
				if scope == "" {
					prefix = strings.Replace(prefix, "(<scope>)", "", 1)
				}
				return strings.Replace(prefix, "<scope>", scope, 1) + " " + text
			}

			var feature string
			// A code or type, and a scope, of each shape the classes admit: the
			// classes sit inside the masked revert regexes, so only a sample
			// holds the presets to them.
			for _, form := range g.forms {
				for _, scope := range []string{"", "x", "a1", "api-v2"} {
					for _, sigil := range []Sigil{SigilNone, SigilPatch, SigilMinor, SigilMajor, SigilPromote} {
						for _, set := range []struct {
							chains []string
							brings bool
						}{{odd, false}, {even, true}} {
							for _, chain := range set.chains {
								msg := fmt.Sprintf(chain, subject(form, scope, sigil))
								m, err := cfg.Match(msg + body)
								if err != nil {
									t.Fatalf("Match(%q): %v", msg, err)
								}
								if sigil == SigilMinor && !set.brings {
									if m.Matched || !strings.Contains(m.Unlandable, "it reverts a feature (^)") {
										t.Errorf("%q = %+v, want the feature claim: an odd number of reverts over a ^ takes the feature away, and only the revert's author knows whether a published release offers it", msg, m)
									}
									feature = m.Unlandable
									continue
								}
								want := sigil
								if sigil == SigilNone {
									want = SigilPatch
								}
								if !m.Matched || m.Skip || m.Warn != "" || m.Sigil != want || m.Groups["scope"] != scope || m.Groups["subject"] != msg {
									t.Errorf("%q = %+v, want %c with scope %q and the whole line as its subject: a revert counts at the sigil inside its quotes, = as ~", msg, m, want, scope)
								}
							}
						}
					}
				}
			}

			for _, need := range []string{
				"git fetch --tags",
				"git tag --contains <sha>",
				"count only the tags of a line the revert moves",
				`pubsub/v2.1.0 for path = "pubsub/v2"`,
				"a bare v1.2.0 for the root package",
				"! if a tag that counts is listed and someone could use or reference the feature, ^ if not",
				g.reword + " followed by the text git wrote",
				"with the scope of the reverted commit",
				"(HEAD)",
				`git commit --amend -m '` + g.reword + ` '"$(git log -1 --format=%B)"`,
			} {
				if !strings.Contains(feature, need) {
					t.Errorf("the feature claim's reason %q does not carry %q", feature, need)
				}
			}
			for _, sigil := range []Sigil{SigilMajor, SigilMinor} {
				msg := reworded("cli", sigil, fmt.Sprintf(odd[0], subject(g.forms[0], "cli", SigilMinor))) + body
				if m, err := cfg.Match(msg); err != nil || !m.Matched || m.PatternIndex != 0 || m.Sigil != sigil || m.Groups["scope"] != "cli" {
					t.Errorf("%q = %+v (err %v), want the grammar at patterns[0] reading %c and scope cli: the reword the reason asks for has to land", msg, m, err, sigil)
				}
			}

			var sigilless string
			for _, msg := range []string{
				fmt.Sprintf(odd[0], g.sigilless),
				fmt.Sprintf(even[0], g.sigilless),
				fmt.Sprintf(odd[0], "fixup! "+subject(g.forms[0], "x", SigilPatch)),
				`Revert "Merge pull request #3 from x/y"`,
				`Reapply "Add a menu" (#9)`,
			} {
				m, err := cfg.Match(msg + body)
				if err != nil || m.Matched || !strings.Contains(m.Unlandable, "the quotes of this one do not open with a subject the grammar reads") {
					t.Errorf("%q = %+v (err %v), want the no-sigil claim: glyph counts a revert only at the sigil of the subject its quotes open with", msg, m, err)
				}
				sigilless = m.Unlandable
			}
			if !strings.Contains(sigilless, `git commit --amend -m '`+g.reword+` '"$(git log -1 --format=%B)"`) || !strings.Contains(sigilless, "(HEAD)") {
				t.Errorf("the no-sigil reason %q does not carry the reword with the sigil left to its author", sigilless)
			}
			if msg := reworded("", SigilPatch, `Revert "Merge pull request #3 from x/y"`); cfg.Lint(msg, "akira") != (LintVerdict{OK: true}) {
				t.Errorf("Lint(%q) is not OK: the reword the no-sigil reason asks for has to land", msg)
			}

			placeholder := "# *** SAY WHY WE ARE REVERTING ON THE TITLE LINE ***\n\nThis reverts commit 0123456 (" + subject(g.forms[0], "", SigilPatch) + ", 2026-12-03)."
			if m, err := cfg.Match(placeholder); err != nil || m.Matched || !strings.Contains(m.Unlandable, "the placeholder git revert --reference writes") || !strings.Contains(m.Unlandable, g.reword) || !strings.Contains(m.Unlandable, "(~ when that sigil is =)") {
				t.Errorf("git revert --reference's placeholder = %+v (err %v), want the placeholder claim naming the reword, and ~ for the revert of a = commit, which counts as ~", m, err)
			}
		})
	}
}

// TestGlyphOwnConfigIsTheGemojiPreset holds glyph's own committed glyph.toml
// byte-identical to `glyph init --gemoji` output: the file is a generated
// artifact and the preset is its only source. The discipline dates from the
// v1-acceptance window's composed artifact — the window block once lived
// only as a hand edit here, and 33 migrating repositories were asked to
// retype it — and outlives the window because the hub's config arm ships
// this file at the canonical tag AS generator output, without running a
// binary. Regenerate with `go run ./cmd/glyph init --gemoji --force`; never
// hand-edit.
func TestGlyphOwnConfigIsTheGemojiPreset(t *testing.T) {
	own, err := os.ReadFile("../../glyph.toml")
	if err != nil {
		t.Fatalf("read glyph.toml: %v", err)
	}
	want, ok := Preset("gemoji")
	if !ok {
		t.Fatalf("Preset(gemoji) missing")
	}
	if !bytes.Equal(own, want) {
		t.Fatalf("glyph.toml is not the generated artifact — regenerate it with `go run ./cmd/glyph init --gemoji --force` (never hand-edit; diff begins at %q)", firstDiffLine(string(own), string(want)))
	}
}

// firstDiffLine names the first line where two texts diverge, for a failure
// message that points instead of dumping both files.
func firstDiffLine(a, b string) string {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(al), len(bl)) {
		if al[i] != bl[i] {
			return al[i]
		}
	}
	if len(al) < len(bl) {
		return bl[len(al)]
	}
	if len(bl) < len(al) {
		return al[len(bl)]
	}
	return ""
}
