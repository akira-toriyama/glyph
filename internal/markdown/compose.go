package markdown

import (
	"regexp"
	"strings"
)

// Line assembles one GitHub-rendered Markdown line from glyph's own markup and
// author-supplied fields, applying this package's escaping pipeline in the only
// order that is safe: flatten each field as it arrives, then — over the
// assembled whole, in String — the prose escape and then the mention fence. It
// is the package's ONLY exported surface, and that is the point: a
// caller handing raw author text to the mention fence would resurrect the
// phantom-span hole SILENTLY — codeSpans is a backtick-only model, exact only
// after escapeProseLine has removed the competing constructs (escape.go's
// header holds the theorem, and codeSpans' doc in markdown.go the measured live
// mentions that killed the alternatives).
// A doc comment on the call sites cannot stop that caller; an unexported
// function can — the surface golden in testdata/exported-surface.golden.txt is
// what keeps it that way.
//
// The zero value is ready to use. Append in render order:
//
//	var l markdown.Line
//	l.Raw("- ")        // glyph's own markup, trusted byte-for-byte
//	l.Prose(subject)   // author text: disarmed in String, still readable
//	body := l.String() // prose escape, then mention fence — over the whole line
//
// Why the prose escape runs over the whole line: a code span is what makes
// escapeProseLine leave author bytes alone, and CommonMark pairs backtick RUNS
// across the whole inline context — the line, not the field. Escaped a field at
// a time, a subject ending in an unclosed backtick re-paired with the first
// backtick of the author name, and `[CLICK ME](https://evil)` written across
// that seam reached a published release body LIVE on the shipped preset, with
// `glyph lint` exiting 0 on the commit (t-9np1, measured at e41051d;
// TestProseFieldsCannotPairBacktickRunsAcrossFields).
//
// Why the fence comes last and sees everything: mention-safety is a property of
// the rendered INLINE CONTEXT and of no field in it. The fence must be longer
// than every backtick run it will share a context with, and the fields share
// one — sizing the subject's fence against the subject alone let a backtick
// carried by the SCOPE steal it, and the assembled line was a live mention
// (measured against GitHub 2026-07-21; the probe is in markdown_test.go, "A
// FIELD IS NOT AN INLINE CONTEXT"). The order is forced from the other side
// too: the fence models the FINAL string, so no neutralization may follow it —
// a later pass would rewrite the string the fence was sized and placed
// against, and an added backslash in front of the fence swallows it outright.
//
// Flattening sits inside Prose, and first, for the same reason facing the
// other way: it is what DECIDES the inline context. At GitHub a blank
// line ends the paragraph and backticks on either side of it cannot pair — but
// the flattened line is ONE context, where they can. Flattened last, "##\rx"
// renders a heading (rule 5 reads no blank behind the "##"), and this cell
// was a live mention from a subject the escaper had already declared safe
// (measured against GitHub 2026-07-21, with preview escaping first):
//
//	| a ` b  c `@octocat d` | 🐛 `:bug:` | patch |
//
// THE CONTRACT: a Line is one line. No byte of the assembled string is a line
// ending, "\n" or "\r", and every pass reads the string as the one line that
// makes it. Prose and Mention hold their half here: a field is flattened, and a
// login is handle-shaped. Raw's half is its caller's: notes.renderLine hands it
// a note.line's literal text, and the loader refuses a line ending there
// (config.checkLineIsOneLine). Behind a line ending GitHub reads by blocks these
// passes do not follow, and a mention can go live.
type Line struct {
	// parts are the fragments in render order. They are held rather than
	// concatenated because the prose escape, like the fence, is a property of
	// the assembled line and cannot be decided a field at a time (the type's
	// doc says why).
	parts []part
}

// partKind says how String must treat a fragment's bytes.
type partKind int

const (
	partRaw     partKind = iota // glyph's own markup, byte-for-byte
	partProse                   // author prose, flattened but NOT yet escaped
	partMention                 // a handle, live and exempt from the fence
)

type part struct {
	kind partKind
	s    string
}

// handle is the username shape anchored to the WHOLE value: Mention trusts a
// name only when nothing but a single GitHub-linkable token is there.
var handle = regexp.MustCompile(`^(?:` + username + `)$`)

// Raw appends s byte-for-byte. It is for glyph's OWN markup — a list bullet, an
// emoji, the bold around a scope, a short SHA — and never for author-supplied
// bytes. That trust classification is the one thing this type cannot check; what
// it does guarantee is that even a misclassified byte stays out of the mention
// hole, because String's fence walks the whole assembled line, Raw stretches
// included. s holds no line ending (the type's contract).
func (l *Line) Raw(s string) {
	l.parts = append(l.parts, part{partRaw, s})
}

// Prose appends an author-supplied field — text the author meant to be read.
// Every author field is prose: the commit subject, the scope, any value a
// template substitutes (DESIGN §2 holds the ruling, and why a scope has no
// plain-text route of its own). The field is flattened to one line here and
// neutralized in String, over the assembled line (Line's doc says why). The
// author's code spans, emphasis and strikethrough keep rendering; the
// constructs that can inject structure, point somewhere the author never wrote
// or steal a code-span delimiter are disarmed.
//
// A field that lands at a block start (escape.go, rule 5) also loses its
// indent here, because four columns of it open a code block and no additive
// escape reaches one: a backslash in front of a space prints, and an entity is
// not a fixed point under rule 4. It is dropped rather than escaped, here beside
// flatten because the prose escape only adds bytes, and dropping costs nothing:
// a paragraph's leading blanks do not render ("-    x" and "- x" both render
// <li>x</li>, "-     x" a <pre>; measured 2026-11-04).
func (l *Line) Prose(s string) {
	s = flatten(s)
	assembled, prose, _ := l.assemble()
	if _, waiting := blockOpening(assembled, prose); waiting {
		s = strings.TrimLeft(s, " \t")
	}
	l.parts = append(l.parts, part{partProse, s})
}

// Mention appends the author credit the caller MEANS to page (DESIGN §3 holds
// the ruling and its measurements, t-39fy, t-ayhq): login is the GitHub
// account that authored the commit as GitHub established it — the API's
// author.login, and nothing read out of the commit itself — and name is
// git's free-text %an. The template's literal at-sign plus the LOGIN renders
// as a live @mention instead of being fenced: the one deliberate hole in the
// fence, gated twice. By identity: an empty login is the statement that
// GitHub attached none, and the name is never promoted to stand in for it,
// because a name is not a login and no shape tells them apart. And by shape,
// still: a login goes live only when it is exactly one GitHub-handle-shaped
// token (alphanumerics and interior hyphens), so "dependabot[bot]" and an
// empty resolve cannot open the hole either.
//
// A credit that cannot go live is written as prose, by NAME, and the
// at-sign the caller wrote directly before it is dropped: "@Robert Pająk"
// is not a mention of anyone, and fencing it splits the name (DESIGN §3). The
// at-sign is the caller's template's ("@$author"), so a template without one
// renders the bare name and mentions nobody — same as before.
func (l *Line) Mention(login, name string) {
	if !handle.MatchString(login) {
		if n := len(l.parts) - 1; n >= 0 && l.parts[n].kind == partRaw {
			l.parts[n].s = strings.TrimSuffix(l.parts[n].s, "@")
		}
		l.Prose(name)
		return
	}
	l.parts = append(l.parts, part{partMention, login})
}

// String assembles the line and runs the two whole-line passes, in order: the
// prose escape, then the mention fence (Line's doc says why both see the whole
// line).
//
// Mention's exemption: the ranges it wrote stay live. A token that only PARTLY
// overlaps such a range (template glue extending the name, a chain swallowing
// it) is fenced whole — the exemption never widens. Calling String again
// returns the same bytes: both passes are fixed points and the parts are not
// consumed.
func (l *Line) String() string {
	assembled, prose, value := l.assemble()
	escaped, pos := escapeProseLine(assembled, prose, value)

	// Mention's exemptions, found again in the escaped line through pos. A
	// handle carries none of the bytes escapeProseLine rewrites, so its own
	// bytes are untouched; only its OFFSET moves.
	var live [][2]int
	at := 0
	for _, p := range l.parts {
		if p.kind == partMention {
			live = append(live, [2]int{pos[at], pos[at+len(p.s)]})
		}
		at += len(p.s)
	}
	return escapeMentionsSkipping(escaped, live)
}

// assemble is the line so far and two ownership questions over it: whether any
// byte of a range is author prose, and whether any is a value's — prose, or the
// login Mention wrote live. The login is trusted to page and to nothing else:
// an account's name is not glyph's markup, and "64" and "commat" are accounts.
func (l *Line) assemble() (s string, prose, value func(lo, hi int) bool) {
	var b strings.Builder
	var owner []partKind
	for _, p := range l.parts {
		b.WriteString(p.s)
		// By BYTE, not by rune: `for range p.s` walks runes, and one multi-byte
		// glue (an em dash in a note.line) then shifts every ownership answer
		// after it, and a prose '<' read as Raw is a live '<'.
		for i := 0; i < len(p.s); i++ {
			owner = append(owner, p.kind)
		}
	}
	holds := func(is func(partKind) bool) func(lo, hi int) bool {
		return func(lo, hi int) bool {
			for i := max(lo, 0); i < min(hi, len(owner)); i++ {
				if is(owner[i]) {
					return true
				}
			}
			return false
		}
	}
	return b.String(),
		holds(func(k partKind) bool { return k == partProse }),
		holds(func(k partKind) bool { return k != partRaw })
}
