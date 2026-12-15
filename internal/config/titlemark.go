package config

// This file answers what the pull-title rewrite asks of the pattern file
// (DESIGN §6, "A pull title's sigil is computed from the pull's commits"):
// where in a title its sigil is written, and whether the title reads as the
// file's own once another sigil stands there. Where a sigil sits is the
// pattern file's to decide (DESIGN §2, "The alphabet is fixed in the
// binary"), so nothing here knows a position: every answer is Match's, asked
// of the title as written and of the title with one byte replaced.

// TitleMark is what a pull request's title carries where its sigil goes, to
// say the sigil is to be computed from the pull's commits. It is fixed in the
// binary beside the alphabet and is no part of it: no pattern reads it, so a
// commit message that carries it is claimed by no pattern, like any other
// message with no sigil. Only a pull request's title is read for it, by
// `lint --pr` and `preview --pr`.
const TitleMark = '?'

// alphabet is the five sigils in fold order, lowest first: the order
// SigilSite tries them in.
var alphabet = [...]Sigil{SigilNone, SigilPatch, SigilMinor, SigilMajor, SigilPromote}

// SigilSite is where a title's sigil is written: the byte At, holding either
// the sigil the claiming pattern captured (Sigil) or the title mark (Marked,
// and Sigil means nothing).
type SigilSite struct {
	At     int
	Marked bool
	Sigil  Sigil
}

// SigilSite finds the one byte of title a computed sigil can be written to.
// ok is false when the title has none:
//
//   - A pattern claims the title for the fold and captured its sigil: that
//     capture is the site.
//   - A pattern claims the title some other way: with its fixed semver_sigil
//     (the presets' revert of a `=` commit), as a skip, or as unlandable.
//     The title says what it means without a byte to rewrite, and a `?`
//     elsewhere in it is prose.
//   - No pattern claims the title: a TitleMark is the site when the title,
//     with a sigil in that mark's place, is claimed for the fold by a pattern
//     that captures its sigil at that very byte. The leftmost such mark wins;
//     a `?` that is prose never qualifies, since no pattern captures a sigil
//     there.
//
// A title Match answers with an error — claimed, with a capture outside the
// alphabet or none at all — is read as unclaimed: a pattern loose enough to
// capture the mark itself is how its title comes to be here.
func (c *Config) SigilSite(title string) (site SigilSite, ok bool) {
	if at, s, ok := c.capturedAt(title); ok {
		return SigilSite{At: at, Sigil: s}, true
	}
	if m, err := c.Match(title); err == nil && (m.Matched || m.Unlandable != "") {
		return SigilSite{}, false
	}
	for i := 0; i < len(title); i++ {
		if title[i] != TitleMark {
			continue
		}
		for _, s := range alphabet {
			if at, _, ok := c.capturedAt(title[:i] + s.String() + title[i+1:]); ok && at == i {
				return SigilSite{At: i, Marked: true}, true
			}
		}
	}
	return SigilSite{}, false
}

// WithSigil is title with s written at site. ok is false when the title so
// written is not the pattern file's: no pattern claims it for the fold with s
// captured at that byte — the sigil class there does not admit s, or the
// title with s is another pattern's to refuse (the presets' revert of a `^`
// commit is unlandable). The caller then leaves the title as it is.
func (c *Config) WithSigil(title string, site SigilSite, s Sigil) (string, bool) {
	if site.At < 0 || site.At >= len(title) {
		return "", false
	}
	written := title[:site.At] + s.String() + title[site.At+1:]
	at, got, ok := c.capturedAt(written)
	return written, ok && at == site.At && got == s
}

// capturedAt is the byte at which the pattern that claims message for the
// fold captured its sigil, and the sigil. ok is false when no pattern claims
// it, a skip or an unlandable pattern does, or the sigil is the pattern's
// fixed one. Every sigil is one byte, so the capture's span is one byte wide.
func (c *Config) capturedAt(message string) (at int, s Sigil, ok bool) {
	m, err := c.Match(message)
	if err != nil || !m.Matched || m.Skip {
		return -1, 0, false
	}
	re := c.Patterns[m.PatternIndex].re
	loc := re.FindStringSubmatchIndex(message)
	if loc == nil {
		return -1, 0, false
	}
	at = span(re, loc, sigilGroup)[0]
	if at < 0 || string(message[at]) != m.Sigil.String() {
		return -1, 0, false
	}
	return at, m.Sigil, true
}
