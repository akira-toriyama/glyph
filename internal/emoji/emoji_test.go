package emoji

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Entry is one kind of change. Code is the shortcode as it is written at the
// head of a subject (`:bug:`); Emoji is the code points GitHub renders it as,
// exactly as https://api.github.com/emojis reports them (no variation
// selector appended — the API is the oracle, not a font); Name is the kind,
// one word, unique across the table (that uniqueness IS the one-meaning-
// one-emoji rule, and a test enforces it); Description says when this code
// is the right one, borders with its neighbours included; Absorbs lists the
// gitmoji codes whose meaning this entry took over, so a reader arriving
// with gitmoji habits can look their old code up.
type Entry struct {
	Code        string   `json:"code"`
	Emoji       string   `json:"emoji"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Absorbs     []string `json:"absorbs,omitempty"`
}

// table decodes the dictionary; the binary never does (JSON hands the file
// out byte for byte), so a decode failure is a defect of the file, named here.
func table(t *testing.T) []Entry {
	t.Helper()
	var entries []Entry
	if err := json.Unmarshal(JSON(), &entries); err != nil {
		t.Fatalf("table.json is not the dictionary: %v", err)
	}
	return entries
}

// TestTableIsCanonical holds table.json to one form: the brackets on lines of
// their own, and between them each entry on one line, as the JSON encoder
// writes it with HTML escaping off (the package comment says why one line).
// The file on GitHub and `glyph emoji`'s stdout are then the same bytes
// without the command re-encoding anything. Edit the file, then run this: it
// names the first line that differs.
func TestTableIsCanonical(t *testing.T) {
	var lines []string
	for _, en := range table(t) {
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		if err := e.Encode(en); err != nil {
			t.Fatalf("encode %s: %v", en.Code, err)
		}
		lines = append(lines, strings.TrimSuffix(b.String(), "\n"))
	}
	want := "[\n" + strings.Join(lines, ",\n") + "\n]\n"
	if got := string(JSON()); got != want {
		t.Fatalf("table.json is not in canonical form — write one entry per line (no indent, no space between tokens, no HTML escaping, one trailing newline); first differing line: %q", firstDiffLine(got, want))
	}
}

// TestOneMeaningOneEmoji is the rule the dictionary exists for, made
// mechanical: a Name appears once, a Code appears once, and a code an entry
// absorbed is neither an entry itself nor absorbed twice. Two entries with
// the same name are two spellings of one meaning, which is exactly the
// hesitation the dictionary was built to remove.
func TestOneMeaningOneEmoji(t *testing.T) {
	names, codes := map[string]string{}, map[string]bool{}
	for _, en := range table(t) {
		if en.Code == "" || en.Emoji == "" || en.Name == "" || en.Description == "" {
			t.Errorf("%+v: every field but absorbs is required", en)
		}
		if prev, dup := names[en.Name]; dup {
			t.Errorf("name %q is claimed by both %s and %s — one meaning, one emoji", en.Name, prev, en.Code)
		}
		names[en.Name] = en.Code
		if codes[en.Code] {
			t.Errorf("code %s appears twice", en.Code)
		}
		codes[en.Code] = true
	}
	for _, en := range table(t) {
		for _, a := range en.Absorbs {
			if codes[a] {
				t.Errorf("%s absorbs %s, which is also an entry — a code cannot be both a kind and an alias of one", en.Code, a)
			}
			codes[a] = true
		}
	}
}

// TestBoomIsNamedButNotOffered: the dictionary leaves `:boom:` out because
// breaking is the sigil's job (DESIGN §2), and its output has to say so. When
// only DESIGN did, 86 of 985 commits in eight fleet repositories were headed
// `:boom:` (counted 2026-12-29, since 2026-12-01). It must not be an entry or
// an absorbed code, because a reader of `.[].code` or `.absorbs` would take it
// for one to write or for one with a single replacement. So a description names
// it, on a line that `grep boom` and `grep breaking` both find.
func TestBoomIsNamedButNotOffered(t *testing.T) {
	named := false
	for _, en := range table(t) {
		if en.Code == ":boom:" {
			t.Error(":boom: is an entry; breaking is the sigil's job, not a kind")
		}
		if slices.Contains(en.Absorbs, ":boom:") {
			t.Errorf("%s absorbs :boom:, which no single code replaces", en.Code)
		}
		if strings.Contains(en.Description, "never `:boom:`") &&
			strings.Contains(en.Description, "breaking") &&
			strings.Contains(en.Description, "`!`") {
			named = true
		}
	}
	if !named {
		t.Error("no description says that a breaking change takes `!` and never `:boom:`")
	}
}

// TestEveryCodeRendersOnGitHub asks the one question the dictionary cannot
// answer about itself: does GitHub draw this shortcode? The oracle is
// testdata/gemoji.tsv, GET https://api.github.com/emojis as it answered on
// the date in the file's header — every entry's code and every absorbed code
// must be a key there, and the emoji field must be exactly the code points
// the API maps the key to. Refresh the snapshot with the command in its
// header when GitHub's vocabulary moves; never edit it by hand.
func TestEveryCodeRendersOnGitHub(t *testing.T) {
	gemoji := loadGemoji(t)
	for _, en := range table(t) {
		cps, ok := gemoji[strings.Trim(en.Code, ":")]
		if !ok {
			t.Errorf("%s is not a GitHub shortcode — GitHub would render it as the literal text", en.Code)
			continue
		}
		if cps == "" {
			t.Errorf("%s is a GitHub-only image with no Unicode; the emoji field cannot carry it", en.Code)
			continue
		}
		if want := decodeCodePoints(t, cps); en.Emoji != want {
			t.Errorf("%s: emoji field is %q, GitHub maps the shortcode to %q (%s)", en.Code, en.Emoji, want, cps)
		}
		for _, a := range en.Absorbs {
			if _, ok := gemoji[strings.Trim(a, ":")]; !ok {
				t.Errorf("%s absorbs %s, which is not a GitHub shortcode", en.Code, a)
			}
		}
	}
}

// loadGemoji reads the snapshot: name<TAB>hex code points joined by "-", or
// "-" alone for a GitHub-only image (returned as the empty string).
func loadGemoji(t *testing.T) map[string]string {
	t.Helper()
	f, err := os.Open("testdata/gemoji.tsv")
	if err != nil {
		t.Fatalf("open snapshot: %v", err)
	}
	defer f.Close()
	m := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, cps, found := strings.Cut(line, "\t")
		if !found {
			t.Fatalf("snapshot line without a tab: %q", line)
		}
		if cps == "-" {
			cps = ""
		}
		m[name] = cps
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	if len(m) < 1000 {
		t.Fatalf("snapshot holds %d shortcodes; GitHub reports well over a thousand — the file is truncated", len(m))
	}
	return m
}

func decodeCodePoints(t *testing.T, cps string) string {
	t.Helper()
	var sb strings.Builder
	for h := range strings.SplitSeq(cps, "-") {
		n, err := strconv.ParseUint(h, 16, 32)
		if err != nil {
			t.Fatalf("snapshot code point %q: %v", h, err)
		}
		sb.WriteRune(rune(n))
	}
	return sb.String()
}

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
