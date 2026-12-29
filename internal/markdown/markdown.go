// Package markdown holds the escaping rules for author-supplied text that
// glyph embeds into GitHub-rendered Markdown (release-notes lines, the
// pr-verdict table). It is pure — no I/O, no globals — and deliberately tiny:
// each function neutralizes one specific GitHub rendering behavior that turns
// honest commit text into something it never meant to be.
//
// The pipeline is three files: escape.go disarms author prose (flatten, then
// escapeProseLine), this file fences the would-be @mentions
// (escapeMentionsSkipping), and compose.go's Line — the package's only
// exported surface — runs them in the one safe order. No caller gets to choose
// another; Line's doc holds the order and the measured leaks that forced it.
//
// Everything here is a MODEL of a renderer no unit test can call. Every rule
// below was measured against GitHub's own renderer (`gh api -X POST /markdown`,
// mode=gfm), and each probe carries the measurement that made it — a date, a
// task id or a commit — beside the code it pins, in this package's .go files
// and their tests. Re-run them before changing a rule (DESIGN §5,
// "`internal/markdown`'s rules were measured", has why).
//
// One editing rule for the comments in this file: an example holding two
// backticks in a row goes in an INDENTED block, like the ones below. gofmt
// reformats doc-comment prose, and a doubled backtick there is rewritten into a
// typographic quote — which turns an example of the exact bug this package is
// about into nonsense, silently, on somebody else's commit. (This paragraph is
// itself gofmt-safe only because it spells the pair out in words.)
package markdown

import (
	"regexp"
	"strings"
)

// username is GitHub's shape for the name half of a mention: alphanumerics and
// hyphens, never ENDING on a hyphen. The tail rule is not cosmetic — the match
// consumes the character in FRONT of the at-sign, so a name that swallowed its
// trailing hyphen also swallowed the delimiter the NEXT mention needed and left
// that one unescaped. The fuzz corpus entry hyphen-tail-eats-the-next-delimiter
// ("@0-@0") holds the case.
const username = `[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?`

// mention matches a token GitHub would link as a user mention.
//
// The guard group is the character in front of the at-sign: a mention starts
// the string or follows something that is neither a word character nor a
// backtick. Both exclusions are GitHub's, measured:
//
//   - a word character means an email or a pinned ref (dev@example.com,
//     actions/checkout@v5), which GitHub does not link;
//   - a BACKTICK glued to the at-sign suppresses the mention too ("x `@octocat
//     y" renders no link). That is not a fact about code spans: the backtick is
//     plain literal text there, and the mention filter still refuses it.
//
// THE UNDERSCORE IS NOT IN THE GUARD SET, even though GitHub counts it a word
// character, because the guard is about the character in front of the at-sign
// AT RENDER TIME and an underscore does not always survive to be one: as
// emphasis syntax GFM DELETES it, and the at-sign then opens a text node with
// nothing in front of it. Measured 2026-07-21:
//
//	credit _@octocat_ for the repro                        LIVE MENTION  ← run opens
//	credit _b_@octocat for the repro                       LIVE MENTION  ← run CLOSES
//	fix _the_@octocat bug                                  LIVE MENTION  ← run CLOSES
//	- 🐛 **parser:** credit _@octocat_ for the repro (8e0)  LIVE MENTION
//	credit **_@octocat_** for the repro                    LIVE MENTION
//	credit x_@octocat_y for the repro                      safe  ← intraword
//	mail foo_@example.com now                              safe  ← intraword
//
// Exempting an underscore run with an alphanumeric glued to its left, on the
// reasoning that CommonMark cannot read such a run as an emphasis OPENER, is
// half the story, and the missing half leaks: the very same condition makes the
// run right-flanking, so it can CLOSE emphasis opened earlier in the line —
// rows two and three above, which that exemption skips and GitHub links. Worse,
// glyph's own fence would manufacture the opener: fencing the head of
// "cc @v1_x_@octocat now" yields "cc `@v1`_x_@octocat now", where the fence
// puts punctuation to the left of the first underscore and the mention goes
// live out of input that was safe.
//
// Deciding it properly means finding the opener, i.e. parsing emphasis over the
// whole inline context — a second renderer inside the escaper. So there is no
// exemption: every at-sign behind an underscore is fenced. The asymmetry
// justifies it: over-fencing costs one code span on "mail foo_@example.com"
// (the only shape that loses, and note "first_last@example.com" is untouched —
// the byte in front of its at-sign is a letter), while under-fencing costs a
// stranger a notification. The same reasoning retires "no closer, so no
// emphasis": glyph would have to find the closer to know.
//
// The backtick exclusion is load-bearing twice over. Every stretch this pattern
// is run over is PROSE (code spans are skipped whole), so every backtick it can
// see is literal text — exactly the shape GitHub refuses. And it is what makes
// escapeMentionsSkipping a fixed point: the escaper's own fence is a backtick glued to
// the at-sign, so a second pass matches nothing of what the first pass wrote.
// The one backtick that does NOT suppress is a code span's closing delimiter
// ("`code`@octocat" IS a live mention — after rendering, the at-sign starts a
// fresh text node with nothing in front of it), and that backtick lies outside
// the prose stretch, so this pattern never sees it.
//
// GitHub is stricter still on the RIGHT of the name — it refuses a mention
// followed by a literal backtick or a hyphen — and glyph deliberately does not
// model that half: over-escaping there costs a code span nobody asked for,
// under-escaping costs a notification. Only the left rule is forced.
//
// The name may be a CHAIN of at-tokens ("@user@octocat"). GitHub does not link
// the second token in the raw text (a word character precedes it), but wrapping
// only the first would END A TEXT NODE right in front of it and promote it to a
// live mention: "`@user`@octocat" links @octocat. Swallowing the chain into one
// code span is what keeps the transformation from CREATING a mention.
//
// The at-sign sits BETWEEN the two groups rather than inside one: the escaper
// rebuilds the token from group 2 and needs to know where the at-sign starts.
var mention = regexp.MustCompile("(^|[^A-Za-z0-9`])@(" + username + "(?:@" + username + ")*)")

// escapeMentionsSkipping neutralizes would-be @mentions in s by wrapping each one in a
// backtick fence: "callers to @v1" becomes "callers to `@v1`", which GitHub
// renders as the code token @v1 and links to nobody. Left raw, such a token in
// a release body silently lists a stranger under the release's Contributors,
// and in a PR comment it NOTIFIES them (incident t-hykw).
//
// Wrapping is the ONLY neutralization GitHub honors. Rewriting the at-sign as
// an entity (&#64;, &#x40;, &commat;) or backslash-escaping it does nothing at
// all: mentions are attached by a post-processor walking the RENDERED document,
// where every one of those has already decoded back to a literal at-sign. A
// code span survives that post-processor because <code> is one of the ancestors
// it refuses to touch — and, as a second and independent line, because the
// filter also refuses an at-sign with a backtick glued to it, which stays true
// of glyph's output even in the shapes where GitHub declines to form the span.
//
// THE FENCE IS AS LONG AS THE INPUT DEMANDS. A single inserted backtick is
// Markdown syntax that pairs with the author's: a subject holding a stray
// backtick — "accept a lone ` in the subject, as @octocat asked" — had the
// escaper's opening backtick swallowed by the author's, which fused a run of
// the author's words into a code span and pushed the mention back out into
// prose (t-fbg3). CommonMark pairs a run of N backticks only with a LATER run
// of EXACTLY N, so a fence of (longest run in the input + 1) cannot pair with
// anything the author wrote: every authored run is shorter, and a shorter run
// can never close a longer one nor be taken out of the middle of it. Two or
// more fenced mentions pair in order — open, close, open, close.
//
// A fence is never allowed to TOUCH a character that would consume it, and a
// single space is written between them where it would. Two of those exist: a
// backtick the author wrote, because two adjacent runs fuse into one longer run
// and the pairing collapses (this can only happen at the edge of a code span,
// since a mention with a LITERAL backtick in front of it is not a mention at
// all); and an escaping backslash, which swallows the opening fence outright.
// That space is the one character this function adds to the author's sentence,
// and it buys a clean render — the fused form below is what GitHub prints with
// its backticks showing, because a run of three has nothing to pair with:
//
//	"`code`@octocat"  ->  "`code` ``@octocat``"   and not  "`code```@octocat``"
//
// Text inside a code span the author wrote passes through byte-for-byte: it is
// already mention-inert, and a fence inserted inside it would print as visible
// backtick noise.
//
// Not every at-sign is a mention: an email (dev@example.com), a pinned ref
// (actions/checkout@v5) and a lone at-sign ("meet @ noon") stay raw, exactly as
// GitHub itself treats them.
//
// live carries Line.Mention's exemption: a would-be mention whose NAME lies
// entirely inside one of the live ranges is left raw — that is the author
// credit going live. nil means no exemption. The ranges hold no backtick
// and no at-sign (Line.Mention guarantees the handle shape), so the fence
// sizing and the code-span scan below still model the whole string exactly;
// only the final "wrap it" decision consults them.
//
// THE PASS RUNS TWICE, because its own fences can change how a line reads. A
// line opens a backtick code fence only while no backtick stands behind its run
// (blockOpenerAt), and such a line ends the paragraph above it. Fence a mention
// on it and the line is text: the two paragraphs are one, the runs in them pair
// anew, and a mention the first pass read as shielded is live. Measured
// 2026-12-28, the first line being what one pass writes for the input under it:
//
//	a ```\n```@octocat now ````@bob````          LIVE MENTION (@octocat)
//	a ```\n```@octocat now @bob                  safe; @octocat is the info string
//	a ```\n``` `````@octocat````` now ````@bob````  safe (<code>), what two passes write
//
// The second pass reads the string the first one wrote, and no third is needed.
// A line that still opens a fence there holds no mention the second pass could
// reach: its run is the first of a paragraph, so either nothing closes the run,
// and the first pass fenced every mention behind it, or the same later run closes
// it in both passes and covers them. So the second pass changes no line's reading,
// and the string it returns is one it read exactly.
func escapeMentionsSkipping(s string, live [][2]int) string {
	if !strings.Contains(s, "@") {
		return s
	}
	once, pos := fencePass(s, live)
	twice, _ := fencePass(once, moved(live, pos))
	return twice
}

// fencePass is one pass of escapeMentionsSkipping: it reads the code spans of s
// and wraps every would-be mention outside them. pos[i] is the offset in the
// result of input byte i (and pos[len(s)] the end).
func fencePass(s string, live [][2]int) (string, []int) {
	f := fencer{s: s, fence: strings.Repeat("`", longestBacktickRun(s)+1), live: live}
	for _, span := range codeSpans(s) {
		f.prose(span[0])
		f.copy(span[1])
	}
	f.prose(len(s))
	return f.b.String(), append(f.pos, f.b.Len())
}

// moved returns the ranges of a string in the coordinates of the longer string a
// pass wrote from it, pos being that pass's map. A range's end is found from its
// last byte: what the pass wrote behind that byte is not the range's.
func moved(ranges [][2]int, pos []int) [][2]int {
	var out [][2]int
	for _, r := range ranges {
		out = append(out, [2]int{pos[r[0]], pos[r[1]-1] + 1})
	}
	return out
}

// fencer writes s with its mentions fenced, front to back. len(pos) is how far
// it has read.
type fencer struct {
	s     string
	fence string
	live  [][2]int
	b     strings.Builder
	pos   []int
}

// copy writes s up to the byte at to as it stands.
func (f *fencer) copy(to int) {
	for i := len(f.pos); i < to; i++ {
		f.pos = append(f.pos, f.b.Len())
		f.b.WriteByte(f.s[i])
	}
}

// prose writes s up to the byte at to, a stretch GitHub renders as prose,
// wrapping every would-be mention in the fence, except a mention whose name sits
// wholly inside a live range (skipped: its bytes flow through raw with the
// surrounding prose). Wholly, not partly: a partial overlap means prose glued
// itself onto the exempt name — template text extending it, or a chain token
// swallowing it — and the assembled token is then something nobody vouched
// for, so it is fenced like any other.
//
// It indexes the FULL string, not the stretch, to decide whether a separating
// space is needed: the neighbor that can fuse with the fence is the code-span
// delimiter just outside the stretch, which a pattern run over the stretch
// alone would report as "start of text" and miss.
func (f *fencer) prose(to int) {
	from := len(f.pos)
	for _, m := range mention.FindAllStringSubmatchIndex(f.s[from:to], -1) {
		// Group 1 ends on the at-sign (it is empty at the start of the
		// stretch); group 2 ends on the last character of the name.
		at, end := from+m[3], from+m[5]
		if insideLive(f.live, from+m[4], end) {
			continue // the bytes up to and past it are copied by the next write
		}
		f.copy(at)
		if isBacktick(f.s, at-1) || escapesTheNextByte(f.s, at) {
			f.b.WriteByte(' ')
		}
		f.b.WriteString(f.fence)
		f.copy(end)
		f.b.WriteString(f.fence)
		if isBacktick(f.s, end) {
			f.b.WriteByte(' ')
		}
	}
	f.copy(to)
}

// insideLive reports whether [start, end) lies entirely within one live range.
// Entirely within ONE: live ranges never touch (each is a separate Mention
// call with template bytes between), so a token spanning two is glued prose
// and must be fenced.
func insideLive(live [][2]int, start, end int) bool {
	for _, r := range live {
		if start >= r[0] && end <= r[1] {
			return true
		}
	}
	return false
}

// isBacktick reports whether s[i] is a backtick, tolerating an index off either
// end (the character before the first mention, the character after the last).
func isBacktick(s string, i int) bool {
	return i >= 0 && i < len(s) && s[i] == '`'
}

// escapesTheNextByte reports whether an ODD number of backslashes ends just
// before i, which is what makes the byte at i escaped rather than syntax.
//
// A fence written straight after such a run would be eaten by it — the author's
// backslash escapes the escaper's own backtick — and the span would not form.
// GitHub still declines the mention there (the backtick survives as literal
// text glued to the at-sign), but glyph's next pass reads the wreckage as prose
// and fences it AGAIN, so the transformation stops being a fixed point. The
// fuzz corpus entry backslash-eats-the-fence ("\@0 @0") holds the case. An even
// run is a run of escaped backslashes, literal text that escapes nothing.
//
// A backslash cannot escape the at-sign out of being a mention, incidentally:
// GitHub renders "\@octocat" as a live mention, the backslash having vanished
// in rendering before the mention filter ever looks.
func escapesTheNextByte(s string, i int) bool {
	n := 0
	for i-n > 0 && s[i-n-1] == '\\' {
		n++
	}
	return n%2 == 1
}

// longestBacktickRun returns the length of the longest run of consecutive
// backticks in s, which is what the fence has to beat. Escaped backticks are
// counted like any other: an over-long fence is harmless, while a fence that
// ties an authored run can be closed by it.
//
// Deliberately NOT capped at maxBacktickRun, even though a fence wider than
// that is one cmark will not open. Capping would let the fence tie an authored
// run of the same width and be closed by it (t-fbg3), and the uncapped fence is
// safe where it fails to open: GitHub's mention filter refuses an at-sign glued
// to a literal backtick. Measured 2026-09-11 across five rendering contexts
// (list item, table cell, heading, blockquote, details), each with a bare
// @octocat positive control that DID link, and a sensitivity control — the same
// run separated from the at-sign by one space — that leaked as expected. The
// cost is cosmetic: a subject that already carries 80 backticks renders 81.
func longestBacktickRun(s string) int {
	longest, run := 0, 0
	for i := 0; i < len(s); i++ {
		if s[i] != '`' {
			run = 0
			continue
		}
		run++
		if run > longest {
			longest = run
		}
	}
	return longest
}

// codeSpans reports the byte ranges of s that GitHub renders as inline code
// spans, delimiters included. Everything else is prose, where a mention lives.
//
// Inline parsing is per BLOCK, so the scan runs per paragraph: a code span
// cannot reach across a blank line, and neither can the backtick bookkeeping
// below. No string glyph builds holds a line ending: Line flattens every
// author-supplied field, and the loader refuses one in note.line
// (config.checkLineIsOneLine). That refusal is what a mention's safety rests on,
// because the split is not GitHub's in every shape (paragraphBreak has the four
// known ones).
//
// THIS SCAN KNOWS ONLY BACKTICKS, AND THAT IS A PRECONDITION ON ITS INPUT, not
// an approximation. CommonMark has other inline constructs that are parsed
// FIRST and can swallow a backtick: a URI autolink, a BARE url (GFM's extended
// autolink needs no angle bracket at all), a raw HTML tag carrying a backtick in
// a quoted attribute, and a link destination. Each leaves the next backtick to
// pair with a later one, and this scan would then report a PHANTOM span — a
// mention inside it reads as already-inert and is left raw, which GitHub renders
// as a live mention. All four were measured live (t-dwra):
//
//	fix <http://a/`x> so @octocat can `see` it
//	fix http://a/`x so @octocat can `see` it
//	<i title="`"> so @octocat can `see` it
//	see [a](b`c) @octocat `d` end
//
// The fix is not here. Teaching this scan those grammars would be a renderer
// inside an escaper, and — as the fourth line shows — a scanner that learned
// autolinks and raw HTML would STILL have been wrong. escapeProseLine removes the
// competing constructs before this runs (see escape.go), which makes the
// backtick-only model exact by construction instead of nearly right. Line holds
// that precondition: String runs escapeProseLine before the fence ever sees the
// bytes, and nothing outside this package can reach the fence any other way.
//
// The blindness in the other direction — fencing a mention inside an autolinked
// URL — is cosmetic and stays.
func codeSpans(s string) [][2]int {
	var spans [][2]int
	for from := 0; ; {
		to := paragraphBreak(s, from)
		if to < 0 {
			return append(spans, paragraphSpans(s[from:], from)...)
		}
		spans = append(spans, paragraphSpans(s[from:to], from)...)
		from = to + lineEnding(s, to)
	}
}

// paragraphSpans finds the code spans of one paragraph, reporting them in the
// coordinates of the whole string (offset is where the paragraph starts).
//
// This is a hand-written scan because the rule cannot be written as a regexp.
// The obvious one ("`[^`]*`" — a backtick, non-backticks, a backtick) is wrong
// in both directions: it takes an UNMATCHED backtick for an opener, and it
// cannot see a multi-backtick span at all. Both directions leak live mentions —
// in the line below there is no code span at GitHub, because a run of one
// cannot be closed by a run of two, but the pattern claims one around the
// mention and a scan built on it leaves the mention raw, which is a
// notification:
//
//	a ` b @octocat c `` d
//
// CommonMark pairs backtick RUNS: a run of N consecutive backticks opens a span
// that only a later run of EXACTLY N closes, and a run with no such partner is
// literal text that opens nothing. "The nearest later run of exactly N" is a
// counting problem, not a pattern-matching one.
//
// Backslashes get the asymmetry CommonMark gives them, likewise unexpressible
// as a pattern: in prose "\`" is an escaped, literal backtick that opens no span
// ("\`not code`" renders both backticks visibly), but INSIDE a span backslashes
// carry no meaning, so a "\`" closes it ("`foo\`bar`" is the code "foo\" followed
// by prose). Hence: honor escapes while looking for an opener (here), ignore
// them while looking for the closer (in backtickSearch.closer).
func paragraphSpans(p string, offset int) [][2]int {
	var spans [][2]int
	search := backtickSearch{lastRun: map[int]int{}}
	for i := 0; i < len(p); {
		switch p[i] {
		case '\\':
			// Skip the escaped byte. Safe on UTF-8 input: a continuation byte
			// is >= 0x80, never a backtick or a backslash, so stepping into the
			// middle of a rune can neither fabricate nor hide a delimiter.
			i += 2
		case '`':
			n := backtickRun(p, i)
			if n > maxBacktickRun {
				// cmark cannot open a span with this run, so there is no span
				// here to believe in. Spend the run as literal text.
				i += n
				continue
			}
			end := search.closer(p, i+n, n)
			if end < 0 {
				// No partner: this run is literal text. Resume AFTER it — it is
				// spent, and re-reading its backticks would let a shorter suffix
				// of it open a span CommonMark never grants (a backtick string
				// is maximal by definition).
				i += n
				continue
			}
			spans = append(spans, [2]int{offset + i, offset + end})
			i = end
		default:
			i++
		}
	}
	return spans
}

// backtickSearch carries the state cmark-gfm — the parser GitHub actually runs
// — keeps while pairing backtick runs within one block, and glyph reproduces it
// because it is OBSERVABLE: it decides whether a span exists, and a span is
// where a mention stops being a mention.
//
// cmark's closer search is memoized so that a document full of stray backticks
// cannot cost O(n²): every run the search walks past is recorded as the last
// known run of ITS length, and a search that reaches the end of the block sets
// exhausted. From then on an opener of length N is refused outright unless a
// run of exactly N is known to sit AFTER it — including the case where no run
// of that length was ever recorded, whose zero position is behind everything.
//
// The consequence is not obvious and is not in the CommonMark spec: once some
// unmatched run has exhausted the search, only the FIRST of two equal-length
// spans is formed. In the first line below GitHub renders a code span "a" and
// then the LITERAL text `b`; in the second it renders the mention as prose and
// links it, while a spec-only model reads the second span as already-inert and
// leaves the mention alone:
//
//	`` `a` `b`
//	`` `a` `x @octocat y`
//
// Modelling the memo can only cost a span glyph would otherwise trust, which is
// the safe direction: a mention inside a span glyph no longer believes in gets
// fenced, and a fence inside a span GitHub does believe in is visible noise,
// not a notification.
//
// cmark's other bound IS modelled, as maxBacktickRun below: it refuses to OPEN
// or CLOSE a span with a run longer than 80 backticks, the width of the memo
// array. The case for leaving it out — the fence is a second line of defence:
// it stays glued to the at-sign as literal text and the mention filter refuses
// it there — is about MENTIONS alone. It does not carry to the other consumer
// of these spans: escapeProseLine skips a span because the bytes in it are
// inert, so a span glyph believes in and cmark does not is a stretch of author
// bytes shipped RAW. That is the under-escaping direction escape.go forbids,
// and it was measured live (t-9np1): 81 backticks, a payload, 81 backticks, in
// one commit subject on the shipped preset, yields a live link, live raw HTML
// and a live @mention in a published release body and in a pr-verdict comment.
//
// A run of 80 or more does have a cost, but it is not this function's: a subject
// carrying one makes escapeMentionsSkipping's own fence unopenable, because the
// fence is one backtick longer than the longest run. That is a fence-width
// problem, it exists whether or not this model is exact, and
// longestBacktickRun is where it is answered.
type backtickSearch struct {
	// lastRun maps a run length to the start of the most recent run of that
	// length any search has walked past.
	lastRun map[int]int
	// exhausted records that some search ran off the end of the block, which is
	// what arms the memo (cmark consults it only then).
	exhausted bool
}

// closer finds the first backtick run of exactly n backticks at or after from
// (from being the position just past the opening run), and returns the index
// just past it, or -1 when the opener has no partner. A run of another length
// is skipped WHOLE: three backticks cannot close one, and neither can any
// single backtick taken out of them. n is at most maxBacktickRun, since
// paragraphSpans spends a wider opener as literal text, so a wider run met
// here closes nothing.
func (b *backtickSearch) closer(p string, from, n int) int {
	if b.exhausted && b.lastRun[n] <= from {
		return -1
	}
	for i := from; i < len(p); i++ {
		if p[i] != '`' {
			continue
		}
		m := backtickRun(p, i)
		b.lastRun[m] = i
		if m == n {
			return i + m
		}
		i += m - 1 // the loop's i++ then lands just past this run
	}
	b.exhausted = true
	return -1
}

// maxBacktickRun is cmark-gfm's MAXBACKTICKS: the width of the memo array that
// registers backtick runs. A run longer than this is registered nowhere, so it
// can neither open nor close a code span — it is literal text, however it pairs.
// Measured against GitHub 2026-09-11: a run of 80 forms a span and renders its
// content as code; runs of 81, 100 and 1001 form nothing and render the bytes
// between them live.
const maxBacktickRun = 80

// backtickRun returns the length of the run of backticks starting at i.
func backtickRun(s string, i int) int {
	n := 0
	for i+n < len(s) && s[i+n] == '`' {
		n++
	}
	return n
}

// paragraphBreak returns the index of the line ending at which the paragraph
// holding s[from] ends, or -1 when the text runs to its end unbroken. It ends
// where GitHub ends it inside the assembled string: before a blank line (spaces
// and tabs only), and before a line that opens a block, which blockOpenerAt
// decides here as it does for rule 5, so there is one definition of such a line.
//
// A line ends at "\n", at "\r\n" and at a bare "\r", at GitHub as in flatten. Line
// flattens every field but not its Raw stretches, so a line ending reaches this
// scan through Raw alone, and no caller writes one there: the loader refuses it
// in note.line (config.checkLineIsOneLine). Measured 2026-11-04, when a note.line
// could hold one, on the bytes `glyph notes` wrote, each with "cc @octocat now" in
// the subject: for line = "- `ping\r\r$subject` x" GitHub ends the paragraph at
// the two CRs; for "- `ping\r# $subject` x" at the template's heading, and for
// "- `ping\n- $subject` x" at its second item. In each the backticks pair with
// nothing and the mention is live unless this scan ends the paragraph there too.
// One CR, one CRLF, or an indented plain line is no break: the span is real.
//
// It is not GitHub's reading in full, and where the two differ a mention can be
// left live (each measured 2026-12-28 by POST /markdown; config.checkLineIsOneLine
// has a template for each):
//
//   - the run that opens or closes a code block is read as one that opens a span;
//   - a heading is not ended at the end of its own line;
//   - a run of three indented four columns or more under a paragraph is read as
//     the start of a code fence, and it is the paragraph's text;
//   - an indented "2." or a "<i>" on the next line continues a paragraph at
//     GitHub and ends one here. That alone costs a fence inside a real span, but
//     a run the paragraph left unclosed then pairs at GitHub and not here, so
//     every run behind it pairs with another, and a mention GitHub reads as prose
//     lies in a span here.
//
// Closing them takes the block each line stands in, which is a block parser. The
// loader's refusal closes all four instead. TestCodeSpans holds the terminators
// and the openers, each measured the same way.
func paragraphBreak(s string, from int) int {
	for i := from; i < len(s); i++ {
		n := lineEnding(s, i)
		if n == 0 {
			continue
		}
		if endsParagraph(s, i+n) {
			return i
		}
		i += n - 1
	}
	return -1
}

// endsParagraph reports whether the line starting at s[i] ends the paragraph
// above it: it is blank, or its first byte past the indent opens a block.
func endsParagraph(s string, i int) bool {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i == len(s) || lineEnding(s, i) > 0 {
		return true
	}
	to := i
	for to < len(s) && lineEnding(s, to) == 0 {
		to++
	}
	_, ok := blockOpenerAt(s[:to], i)
	return ok
}

// lineEnding returns the width of the line ending at s[i], 0 for none.
func lineEnding(s string, i int) int {
	switch {
	case strings.HasPrefix(s[i:], "\r\n"):
		return 2
	case s[i] == '\n', s[i] == '\r':
		return 1
	}
	return 0
}
