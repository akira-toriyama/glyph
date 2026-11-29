package doctor

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akira-toriyama/glyph/v7/internal/gitsource"
)

// commentedStub is THE trap, reproduced in shape: a caller file that kept a
// copy of an old concrete stub in its header comment, above its real caller
// pinned to a later tag (glyph's own reusables carry the @vX.Y.Z placeholder,
// DESIGN §7). A scan that ignores the comment marker reports the stub's
// version as the pin; a scan that stops at the first match reads v0.9.0 and
// reports the wrong version. Both directions are pinned below.
const commentedStub = `name: commit-lint

# Reusable caller stub — copy this into a family repo:
#
#   jobs:
#     lint:
#       uses: akira-toriyama/glyph/.github/workflows/lint.yml@v0.9.0  # pin a release tag
#
on:
  pull_request:
permissions:
  contents: read
  pull-requests: read
jobs:
  lint:
    uses: akira-toriyama/glyph/.github/workflows/lint.yml@v4.2.0  # pin a release tag
`

// TestScanUsesReadsTheRealLineNotTheCommentedStub pins both halves of the trap
// at once: the stale commented v0.9.0 must not appear as a reference at all,
// and the one reference found must be the executable line's v4.2.0.
func TestScanUsesReadsTheRealLineNotTheCommentedStub(t *testing.T) {
	refs, _ := scanUses("commit-lint.yml", commentedStub)
	if len(refs) != 1 {
		t.Fatalf("scanUses found %d reference(s), want exactly 1 (the commented stub is documentation): %+v", len(refs), refs)
	}
	if refs[0].Ref != "v4.2.0" {
		t.Errorf("read ref %q, want v4.2.0 — the commented stub's v0.9.0 must never be read as the pin", refs[0].Ref)
	}
	if refs[0].Line != 16 {
		t.Errorf("reference reported at line %d, want 16 (the executable uses:)", refs[0].Line)
	}
	if refs[0].Problem != "" {
		t.Errorf("a concrete tag must be clean, got problem %q", refs[0].Problem)
	}
}

// fleetSyncCaller is the trap one shape further out than the commented stub,
// reproduced from what akira-toriyama/.github actually ships: a step whose
// `run: |` block WRITES a caller stub into another repository. The heredoc's
// text is a `uses:` line on a moving ref, and it is data this workflow emits —
// not a workflow this repository executes. Reading it as a pin failed doctor
// (exit 3) on a repository whose every executing `uses:` was correctly pinned.
const fleetSyncCaller = `name: fleet-sync
on:
  workflow_dispatch:
jobs:
  sync:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v5
      - name: write the caller stub
        run: |
          cat > .github/workflows/commit-lint.yml <<'YAML'
          jobs:
            lint:
              uses: akira-toriyama/glyph/.github/workflows/lint.yml@main
          YAML
      - uses: akira-toriyama/glyph/.github/actions/install@v0.10.1
`

// TestScanUsesSkipsBlockScalars pins the block-scalar handling in both
// directions: nothing inside a scalar is a reference, and the scan resumes the
// moment the content dedents back to the key's column.
func TestScanUsesSkipsBlockScalars(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []string // the refs expected, in order
	}{
		{
			name: "a heredoc that writes a caller stub is data, not a pin",
			body: fleetSyncCaller,
			want: []string{"v0.10.1"},
		},
		{
			name: "a dashed block key (`- run: |`) hides its content too",
			body: "jobs:\n  s:\n    steps:\n      - run: |\n          uses: akira-toriyama/glyph/.github/workflows/lint.yml@main\n",
			want: nil,
		},
		{
			name: "a folded scalar (>) is a scalar as much as a literal one",
			body: "jobs:\n  s:\n    steps:\n      - name: note\n        with: >\n          uses: akira-toriyama/glyph/.github/workflows/lint.yml@v1\n",
			want: nil,
		},
		{
			name: "chomping and indentation indicators still open a block",
			body: "run: |-\n  uses: akira-toriyama/glyph/.github/workflows/lint.yml@main\nuses: akira-toriyama/glyph/.github/workflows/lint.yml@v0.10.1\n",
			want: []string{"v0.10.1"},
		},
		{
			name: "a plain value that merely starts with > is not a block",
			body: "jobs:\n  s:\n    if: >0\n    uses: akira-toriyama/glyph/.github/workflows/lint.yml@v0.10.1\n",
			want: []string{"v0.10.1"},
		},
		{
			name: "p1 a tag before the indicator (`- run: !!str |`) still opens a block",
			body: "jobs:\n  s:\n    steps:\n      - run: !!str |\n          uses: akira-toriyama/glyph@main\n",
			want: nil,
		},
		{
			name: "p2 a bare reference under a tagged header is the block's text",
			body: "jobs:\n  s:\n    steps:\n      - run: !!str |\n          akira-toriyama/glyph/.github/actions/install@main\n",
			want: nil,
		},
		{
			name: "p6 indentation and chomping behind a tag still open a block",
			body: "jobs:\n  s:\n    steps:\n      - run: !!str |2-\n          uses: akira-toriyama/glyph@main\n",
			want: nil,
		},
		{
			name: "p7 a tagged plain scalar opens no block, and the step after it is read",
			body: "jobs:\n  s:\n    steps:\n      - run: !!str echo hi\n      - uses: akira-toriyama/glyph/.github/actions/install@v6.1.0\n",
			want: []string{"v6.1.0"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			refs, unread := scanUses("w.yml", tt.body)
			if len(unread) != 0 {
				t.Errorf("scanUses left %+v unread, want the block's text accounted for", unread)
			}
			if len(refs) != len(tt.want) {
				t.Fatalf("scanUses found %d reference(s), want %d: %+v", len(refs), len(tt.want), refs)
			}
			for i, want := range tt.want {
				if refs[i].Ref != want {
					t.Errorf("reference %d = %q, want %q", i, refs[i].Ref, want)
				}
				if refs[i].Problem != "" {
					t.Errorf("reference %d is a release tag but reports %q", i, refs[i].Problem)
				}
			}
		})
	}
}

// TestScanUsesReadsEverySpellingActionsRuns holds the ten spellings GitHub
// Actions accepts and runs — folded and literal block scalar, flow mapping,
// double- and single-quoted key, each at step and at job level (glyph-test-2
// PR #32, 2026-11-24). Before it, each read as zero references, so a moving
// ref spelled any of these ways passed workflow-glyph-pins. The two rows after
// them are a step after a tagged run: value, plain and block (p7, p8): the
// tag opens no block of its own, and a block that ends hides nothing after
// it. The last two rows
// are a job and a step written under an anchor on the key's or the dash's own
// line, which an alias then repeats (Actions runs both, glyph-test-2 PR #35):
// ordinary block YAML, read where it is written.
func TestScanUsesReadsEverySpellingActionsRuns(t *testing.T) {
	const step = "akira-toriyama/glyph/.github/actions/install@main"
	const job = "akira-toriyama/glyph/.github/workflows/lint.yml@main"
	steps := "jobs:\n  a:\n    runs-on: x\n    steps:\n"
	jobs := "jobs:\n"
	tests := []struct {
		name, body string
		line       int
	}{
		{"step, folded block", steps + "      - uses: >-\n          " + step + "\n", 5},
		{"step, literal block", steps + "      - uses: |\n          " + step + "\n", 5},
		{"step, flow mapping", steps + "      - {uses: " + step + "}\n", 5},
		{"step, double-quoted key", steps + "      - \"uses\": " + step + "\n", 5},
		{"step, single-quoted key", steps + "      - 'uses': " + step + "\n", 5},
		{"job, folded block", jobs + "  call:\n    uses: >-\n      " + job + "\n", 3},
		{"job, literal block", jobs + "  call:\n    uses: |\n      " + job + "\n", 3},
		{"job, flow mapping", jobs + "  call: {uses: " + job + "}\n", 2},
		{"job, double-quoted key", jobs + "  call:\n    \"uses\": " + job + "\n", 3},
		{"job, single-quoted key", jobs + "  call:\n    'uses': " + job + "\n", 3},
		{"p7 step, after a tagged plain run: value", steps + "      - run: !!str echo hi\n      - uses: " + step + "\n", 6},
		{"p8 step, after a tagged block run: value that ends", steps + "      - run: !!str |\n          echo hi\n      - uses: " + step + "\n", 7},
		{"job, under an anchored job key", jobs + "  first: &j\n    uses: " + job + "\n  second: *j\n", 3},
		{"step, under an anchored list item", steps + "      - &s\n        uses: " + step + "\n      - *s\n", 6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			refs, unread := scanUses("w.yml", tt.body)
			if len(refs) != 1 || len(unread) != 0 {
				t.Fatalf("scanUses = %+v, unread %+v; want the one reference on line %d", refs, unread, tt.line)
			}
			if r := refs[0]; r.Line != tt.line || r.Ref != "main" || r.Problem == "" {
				t.Errorf("reference = %+v, want @main on line %d, judged a moving ref", r, tt.line)
			}
		})
	}
}

// TestScanUsesSaysWhatItCannotRead holds the could-not-run side: a glyph
// reference in a block or flow value the reader does not read with certainty
// is one unread line, never a silent zero references — and a flow value that
// only lists glyph paths is not a reference at all.
func TestScanUsesSaysWhatItCannotRead(t *testing.T) {
	const ref = "akira-toriyama/glyph/.github/workflows/lint.yml@v0.10.1"
	const action = "akira-toriyama/glyph/.github/actions/install@main"
	tests := []struct {
		name, body string
		unread     int
	}{
		{"a block value over two lines", "jobs:\n  c:\n    uses: >-\n      akira-toriyama/glyph/.github/workflows/\n      lint.yml@v0.10.1\n", 1},
		{"keep chomping", "jobs:\n  c:\n    uses: |+\n      " + ref + "\n\n", 1},
		{"a nested flow mapping", "jobs:\n  c: {uses: " + ref + ", with: {a: 1}}\n", 1},
		{"a flow mapping over two lines", "jobs:\n  c: {name: x,\n    uses: " + ref + "}\n", 1},
		{"a flow sequence of steps", "jobs:\n  a:\n    steps: [{uses: " + ref + "}]\n", 1},
		{"f09 a nested flow value naming the repository, its anchor aliased below", "jobs:\n  a:\n    steps:\n      - {uses: &co actions/checkout@v4, with: {repository: akira-toriyama/glyph}}\n      - uses: *co\n", 1},
		{"a flow value naming glyph paths, no uses", "on:\n  push:\n    paths: ['akira-toriyama/glyph/**']\n", 0},
		{"a block value of another repository", "jobs:\n  c:\n    uses: >-\n      actions/checkout@v4\n      x\n", 0},
		{"a plain value on the line below an empty uses:", "jobs:\n  c:\n    uses:\n      " + ref + "\n", 1},
		{"a step's plain value below its empty uses:", "jobs:\n  a:\n    steps:\n      - uses: # c\n          " + ref + "\n", 1},
		{"a plain value below an empty uses: of another repository", "jobs:\n  c:\n    uses:\n      actions/checkout@v4\n", 0},
		// A comment is cut where an arm answers for the line or where it is
		// certain; the last loop cannot vouch for a # behind a quote.
		{"a comment behind a quoted name: value (arm c)", "jobs:\n  a:\n    steps:\n      - name: \"x\" # " + ref + "\n", 0},
		{"a whole-line comment among steps", "jobs:\n  a:\n    steps:\n      # uses: " + ref + "\n      - run: echo hi\n", 0},
		{"a comment behind a run: value, no quote before it", "jobs:\n  a:\n    steps:\n      - run: echo hi # " + ref + "\n", 0},
		{"h5 a comment behind a keyless quoted item", "jobs:\n  a:\n    steps:\n      - \"x\" # " + ref + "\n", 1},
		// The scanner misjudges a quote behind a tag or after a colon; arm (c)
		// accounts for no line that spells a uses key, so each is unread.
		{"w06 a tagged quote whose brace and # the scanner takes for the close and a comment", "jobs:\n  a:\n    steps:\n      - {name: !!str 'x} #y', uses: " + action + "}\n", 1},
		{"w08 the same at job level", "jobs:\n  call: {name: !!str 'x} #y', uses: akira-toriyama/glyph/.github/workflows/lint.yml@main}\n", 1},
		{"w01 a tagged quote closed on the next line, read there as a key", "jobs:\n  a:\n    steps:\n      - {name: !!str 'a}\n          b', uses: " + action + "}\n", 1},
		{"w03 a tagged quote, then an id: key line holding the uses entry", "jobs:\n  a:\n    steps:\n      - {name: !!str 'a}',\n          id: x, uses: " + action + "}\n", 1},
		{"w11 a quote opened after a colon in a plain scalar swallows the uses entry", "jobs:\n  a:\n    steps:\n      - {name: a:'b, uses: " + action + ", id: x'y}\n", 1},
		{"x1 a uses key a double-quoted escape assembles, its reference on the line", "jobs:\n  a:\n    steps:\n      - {\"us\\x65s\": " + action + "}\n", 1},
		// A uses key ending one line, its reference opening the next before
		// that line's first key colon: (c) does not vouch for the token.
		{"L3 a tagged quote, the uses key at the end of the line, the reference before the next line's key", "jobs:\n  a:\n    steps:\n      - {name: !!str 'x}', uses:\n          " + action + ", id: y}\n", 1},
		{"L4 the same at job level", "jobs:\n  call: {name: !!str 'x}', uses:\n    akira-toriyama/glyph/.github/workflows/lint.yml@main, id: y}\n", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			refs, unread := scanUses("w.yml", tt.body)
			if len(refs) != 0 || len(unread) != tt.unread {
				t.Errorf("scanUses = %+v, unread %+v; want no reference and %d unread line(s)", refs, unread, tt.unread)
			}
		})
	}
	c := checkWorkflowPins("/r", true, []workflowFile{{Name: "w.yml", Body: tests[0].body}}, nil, nil, nil)
	if c.Status != StatusUnknown {
		t.Errorf("workflow-glyph-pins over an unread reference: status = %s, want unknown: %q", c.Status, c.Observed)
	}
}

// TestScanUsesNamesTheUsesKeyItRefused pins rule 1 of G14: a line arm (c)
// refused for spelling a uses key carries usesKeyWhy, the pin check's fix
// turns no text into a uses: value, and every other last-loop line keeps its
// reason and fix (h5).
func TestScanUsesNamesTheUsesKeyItRefused(t *testing.T) {
	const action = "akira-toriyama/glyph/.github/actions/install@main"
	g1q := "jobs:\n  a:\n    steps:\n      - run: 'echo \"uses: " + action + "\"'\n"
	h5 := "jobs:\n  a:\n    steps:\n      - \"x\" # " + action + "\n"
	for _, tt := range []struct {
		name, body, why, fix string
		keyed                bool
	}{
		{"g1q", g1q, usesKeyWhy, usesKeyUnreadFix, true},
		{"h5", h5, "neither a uses: value on its key's own line nor the text of another key that carries no anchor", usesUnreadFix, false},
	} {
		_, unread := scanUses("w.yml", tt.body)
		if len(unread) != 1 || unread[0].Keyed != tt.keyed || !strings.HasSuffix(unread[0].Detail, "`: "+tt.why) {
			t.Errorf("%s: unread = %+v, want one line, Keyed %t, ending in %q", tt.name, unread, tt.keyed, tt.why)
		}
		c := checkWorkflowPins("/r", true, []workflowFile{{Name: "w.yml", Body: tt.body}}, nil, nil, nil)
		if c.Status != StatusUnknown || c.Fix != tt.fix {
			t.Errorf("%s: workflow-glyph-pins = %s, fix %q; want unknown, fix %q", tt.name, c.Status, c.Fix, tt.fix)
		}
	}
}

// TestScanUsesFlatFlowAccountsWholeOnlyWhenAUsesWasRead defends arm (c)'s
// flat-flow condition: a glyph uses: read on the line accounts for its other
// entries (m7a; r3s-ii, and r3j-ii at job level) unless one holds a reference
// behind an anchor (r3s-i, r3j-i); with none read, a line that spells a uses
// key is unread (m7b).
func TestScanUsesFlatFlowAccountsWholeOnlyWhenAUsesWasRead(t *testing.T) {
	const wf = "akira-toriyama/glyph/.github/workflows/lint.yml"
	step := func(entry string) string {
		return "jobs:\n  a:\n    steps:\n      - {uses: akira-toriyama/glyph/.github/actions/install@v4.0.0, " + entry + "}\n"
	}
	job := func(entry string) string { return "jobs:\n  call: {uses: " + wf + "@v4.0.0, " + entry + "}\n" }
	for _, tt := range []struct {
		name, body string
		unread     int
	}{
		{"r3s-i", step("name: &a '" + wf + "@main'"), 1},
		{"r3s-ii", step("name: '" + wf + "@main'"), 0},
		{"r3j-i", job("name: &a '" + wf + "@main'"), 1},
		{"r3j-ii", job("name: '" + wf + "@main'"), 0},
	} {
		if refs, unread := scanUses("w.yml", tt.body); len(refs) != 1 || refs[0].Ref != "v4.0.0" || len(unread) != tt.unread {
			t.Errorf("%s: refs %+v, unread %+v; want the v4.0.0 reference and %d unread", tt.name, refs, unread, tt.unread)
		}
	}
	const main = "akira-toriyama/glyph/.github/actions/install@main"
	m7a := "jobs:\n  a:\n    steps:\n      - {uses: akira-toriyama/glyph/.github/actions/install@v4.0.0, name: '" + main + "'}\n"
	m7b := "jobs:\n  a:\n    steps:\n      - {uses: actions/checkout@v4, name: '" + main + "'}\n"
	if refs, unread := scanUses("w.yml", m7a); len(refs) != 1 || refs[0].Ref != "v4.0.0" || len(unread) != 0 {
		t.Errorf("m7a: refs %+v, unread %+v; want the v4.0.0 reference and nothing unread", refs, unread)
	}
	if refs, unread := scanUses("w.yml", m7b); len(refs) != 0 || len(unread) != 1 || !unread[0].Keyed {
		t.Errorf("m7b: refs %+v, unread %+v; want no reference and one Keyed unread line", refs, unread)
	}
}

// commentClosesHeredoc is a `run: |` heredoc closed by a comment at its
// step's column, followed by a reusable call and its permissions block
// indented deeper than the heredoc's key.
const commentClosesHeredoc = `on: push
jobs:
  stub:
    steps:
      - run: |
          cat
      # a comment at the step's column closes the heredoc above
            uses: akira-toriyama/glyph/.github/workflows/release.yml@v6.0.0
            permissions:
              contents: write
`

// commentClosesWith is a `with: |` scalar closed by a comment at the job's
// column, followed by a with: key indented deeper than that column.
const commentClosesWith = `jobs:
  release:
    uses: akira-toriyama/glyph/.github/workflows/release.yml@v6.0.0
    with: |
      text
    # c
      install-notes: x
`

// TestScannersAgreeACommentClosesABlockScalar is the positive control for
// contentLines' order: a comment at or left of a block scalar's key closes
// it, and what follows is structure to every scanner — the call and its
// grant after a comment-closed heredoc (scanUses, callerGrants). No YAML
// parser accepts lines that deep past the comment; the fixtures hold the
// scanners to one reading of a comment there. jobWith reads no `with: |` at
// all, so it names that line unread rather than read the text as keys or as
// none.
func TestScannersAgreeACommentClosesABlockScalar(t *testing.T) {
	refs, _ := scanUses("w.yml", commentClosesHeredoc)
	if len(refs) != 1 || refs[0].Line != 8 || refs[0].Ref != "v6.0.0" {
		t.Errorf("scanUses = %+v, want the one reference on line 8 — the comment closed the heredoc", refs)
	}
	grants, seen := callerGrants(commentClosesHeredoc)
	if !seen || grants["contents"] != "write" {
		t.Errorf("callerGrants = %v (block seen %t), want contents: write — the permissions block after the comment is structure", grants, seen)
	}
	if keys, unread := jobWithKeys(strings.Split(commentClosesWith, "\n"), 3); len(keys) != 0 || unread != "job release, line 4 `with: |`" {
		t.Errorf("jobWithKeys = %v, %q — want no keys, the with: | line unread", keys, unread)
	}
}

// TestScanUsesShapes is the grammar table: which lines are references at all,
// and which refs count as pinned.
func TestScanUsesShapes(t *testing.T) {
	tests := []struct {
		name    string
		line    string
		wantRef string // "" = not a reference at all
		wantBad bool
	}{
		{"tag pin", "    uses: akira-toriyama/glyph/.github/workflows/lint.yml@v1.2.3", "v1.2.3", false},
		{"list item", "  - uses: akira-toriyama/glyph/.github/actions/install@v0.10.1", "v0.10.1", false},
		{"quoted", `    uses: "akira-toriyama/glyph/.github/workflows/release.yml@v0.10.1"`, "v0.10.1", false},
		{"trailing comment", "    uses: akira-toriyama/glyph/.github/workflows/lint.yml@v0.10.1 # pinned", "v0.10.1", false},
		{"moving branch", "    uses: akira-toriyama/glyph/.github/workflows/lint.yml@main", "main", true},
		{"major alias", "    uses: akira-toriyama/glyph/.github/workflows/lint.yml@v1", "v1", true},
		{"minor alias", "    uses: akira-toriyama/glyph/.github/workflows/lint.yml@v0.10", "v0.10", true},
		{"sha pin", "    uses: akira-toriyama/glyph/.github/actions/install@9c091bb21b7c1c1d1991bb908d89e4e9dddfe3e0", "9c091bb21b7c1c1d1991bb908d89e4e9dddfe3e0", true},
		// A v-less tag is not a pin because it does not exist: glyph's release
		// tags are the house vX.Y.Z (bump.HouseTagOn on the bare line).
		{"v-less tag", "    uses: akira-toriyama/glyph/.github/workflows/lint.yml@0.10.1", "0.10.1", true},
		{"no ref", "    uses: akira-toriyama/glyph/.github/workflows/lint.yml", "", true},
		// GitHub resolves owner/repo case-insensitively, so this line EXECUTES
		// the glyph reusable off a moving ref. A case-sensitive scan saw no
		// glyph reference at all and reported the repository clean (exit 0).
		{"owner cased as a human writes it", "    uses: Akira-Toriyama/Glyph/.github/workflows/lint.yml@main", "main", true},
		// Everything below is NOT a glyph reference and must be invisible.
		{"whole-line comment", "#   uses: akira-toriyama/glyph/.github/workflows/lint.yml@main", "", false},
		{"indented comment", "      # uses: akira-toriyama/glyph/.github/workflows/lint.yml@main", "", false},
		{"inline mention", "    with: # uses: akira-toriyama/glyph/.github/workflows/lint.yml@main", "", false},
		// Arm (a) answers for the whole line: the comment's moving ref is prose.
		{"a comment naming a moving ref behind a quoted pin", `  - uses: "akira-toriyama/glyph/.github/actions/install@v6.1.0" # see akira-toriyama/glyph/.github/actions/install@main`, "v6.1.0", false},
		// A sibling repository whose NAME merely starts with the glyph prefix.
		// A prefix match would sweep glyph-test in and diagnose the wrong repo.
		{"sibling repo", "    uses: akira-toriyama/glyph-test/.github/workflows/lint.yml@main", "", false},
		{"other owner", "    uses: akira-toriyama/.github/.github/workflows/go-ci.yml@v2", "", false},
		{"local action", "    uses: ./.glyph-action/.github/actions/install", "", false},
		{"self-repository action", "    uses: $/.github/actions/install", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			refs, _ := scanUses("w.yml", tt.line)
			if tt.wantRef == "" && !tt.wantBad {
				if len(refs) != 0 {
					t.Fatalf("line %q produced %+v, want no reference", tt.line, refs)
				}
				return
			}
			if len(refs) != 1 {
				t.Fatalf("line %q produced %d reference(s), want 1", tt.line, len(refs))
			}
			if refs[0].Ref != tt.wantRef {
				t.Errorf("ref = %q, want %q", refs[0].Ref, tt.wantRef)
			}
			if bad := refs[0].Problem != ""; bad != tt.wantBad {
				t.Errorf("problem = %q, want bad=%t", refs[0].Problem, tt.wantBad)
			}
		})
	}
}

// FuzzScanUsesCitesOnlyRealUsesLines throws arbitrary bytes at the one
// hand-written stateful scanner in the tree whose input is EXTERNAL — scanUses
// walks other repositories' workflow YAML, and the comment/stub/block-scalar
// traps it survives have been got wrong in every direction (DESIGN §7, which
// its doc points at). The properties held here are the ones a caller relies on
// regardless of input shape: no panic, and every returned reference is
// traceable to a real, non-comment line whose value really names the glyph
// repository — a scanner confused by an adversarial block scalar must fail
// these, not merely return something.
func FuzzScanUsesCitesOnlyRealUsesLines(f *testing.F) {
	f.Add(commentedStub)
	f.Add("jobs:\n  lint:\n    uses: akira-toriyama/glyph/.github/workflows/lint.yml@v1.2.3\n")
	f.Add("steps:\n  - uses: \"akira-toriyama/glyph/.github/actions/install@v0.3.0\"  # pinned\n")
	f.Add("run: |\n  uses: akira-toriyama/glyph/.github/workflows/lint.yml@main\nnext: 1\n")
	f.Add("run: |2-\n   uses: akira-toriyama/glyph/x@main\n")
	f.Add("if: >0.5\nuses: AKIRA-TORIYAMA/GLYPH/w.yml\n")
	f.Add("- uses:\n#\n\nuses: akira-toriyama/glyph/w.yml@\n")
	f.Fuzz(func(t *testing.T, body string) {
		refs, _ := scanUses("w.yml", body)
		lines := strings.Split(body, "\n")
		for _, r := range refs {
			if r.Line < 1 || r.Line > len(lines) {
				t.Fatalf("ref %+v cites line %d of %d — outside the input", r, r.Line, len(lines))
			}
			cited := lines[r.Line-1]
			if strings.HasPrefix(strings.TrimLeft(cited, " \t"), "#") {
				t.Fatalf("ref %+v cites a whole-line comment %q — the stub trap, reopened", r, cited)
			}
			if !strings.Contains(cited, r.Uses) {
				t.Fatalf("ref %+v cites line %q, which does not carry its value", r, cited)
			}
			spec, ref, _ := strings.Cut(r.Uses, "@")
			if !isGlyphRef(spec) {
				t.Fatalf("ref %+v escaped the isGlyphRef filter (spec %q)", r, spec)
			}
			if r.Ref != ref {
				t.Fatalf("ref %+v split its own value differently: Ref %q, want %q", r, r.Ref, ref)
			}
		}
	})
}

// TestPinProblemNamesTheShape: the two failing shapes need different fixes, so
// the report must not blur them into one sentence. A SHA is immutable and only
// breaks the version derivation; a moving ref changes under the caller.
func TestPinProblemNamesTheShape(t *testing.T) {
	sha := pinProblem("9c091bb21b7c1c1d1991bb908d89e4e9dddfe3e0", true)
	if !strings.Contains(sha, "commit SHA") || !strings.Contains(sha, "job.workflow_ref") {
		t.Errorf("a SHA pin must be explained as a version-derivation failure, got %q", sha)
	}
	moving := pinProblem("main", true)
	if !strings.Contains(moving, "moving ref") {
		t.Errorf("a branch must be explained as a moving ref, got %q", moving)
	}
}

// TestPinProblemCallsAReleaseCandidateWhatItIs: glyph cuts release candidates
// (DESIGN §4 names v3.0.0-rc.3 and v3.3.0-rc.2), so a pin to one still fails,
// but the report called it a moving ref and said glyph's tag space held only
// full vX.Y.Z releases (measured at 161efd9 for @v3.0.0-rc.3), both false.
func TestPinProblemCallsAReleaseCandidateWhatItIs(t *testing.T) {
	for _, ref := range []string{"v3.0.0-rc.3", "v3.3.0-rc.2"} {
		got := pinProblem(ref, true)
		if got == "" {
			t.Errorf("@%s passed; a pin to a release candidate must still fail", ref)
		}
		if !strings.Contains(got, "release candidate") || strings.Contains(got, "moving ref") || strings.Contains(got, "holds only") {
			t.Errorf("@%s must be explained as a release candidate, not a moving ref, got %q", ref, got)
		}
	}
	for _, ref := range []string{"main", "v1"} {
		if got := pinProblem(ref, true); strings.Contains(got, "holds only") {
			t.Errorf("@%s: the report must not claim glyph's tags hold only full releases, got %q", ref, got)
		}
	}
}

// TestCheckWorkflowPinsOutcomes walks the check's outcomes over a real
// directory: clean, drifted, and nothing to check — an empty workflows
// directory among them. An absent one is TestAbsentWorkflowsDirSplitsOnRootProvenance's.
func TestCheckWorkflowPinsOutcomes(t *testing.T) {
	tests := []struct {
		name       string
		files      map[string]string
		want       Status
		wantDetail string
	}{
		{
			name:  "a real pin under a stale commented stub",
			files: map[string]string{".github/workflows/commit-lint.yml": commentedStub},
			want:  StatusPass,
		},
		{
			// The other direction of the trap: the COMMENT is well-pinned and
			// the executable line is not. A scan reading the comment would call
			// this repository healthy.
			name: "a good comment over a moving real ref",
			files: map[string]string{".github/workflows/commit-lint.yml": "# uses: akira-toriyama/glyph/.github/workflows/lint.yml@v0.10.1\n" +
				"jobs:\n  lint:\n    uses: akira-toriyama/glyph/.github/workflows/lint.yml@main\n"},
			want:       StatusFail,
			wantDetail: ".github/workflows/commit-lint.yml:4",
		},
		{
			// End to end: the check must not fail a repository over a `uses:`
			// its fleet-sync step writes into someone else's checkout.
			name:  "a fleet-sync step that writes a caller stub is not drift",
			files: map[string]string{".github/workflows/fleet-sync.yml": fleetSyncCaller},
			want:  StatusPass,
		},
		{
			name:  "the .yaml spelling is scanned too",
			files: map[string]string{".github/workflows/verdict.yaml": "jobs:\n  v:\n    uses: akira-toriyama/glyph/.github/workflows/pr-verdict.yml@v1\n"},
			want:  StatusFail,
		},
		{
			name:  "a repo that consumes nothing from glyph",
			files: map[string]string{".github/workflows/ci.yml": "jobs:\n  t:\n    uses: akira-toriyama/.github/.github/workflows/go-ci.yml@v2\n"},
			want:  StatusPass,
		},
		{
			name:  "no workflows at all",
			files: map[string]string{".github/workflows/": ""},
			want:  StatusPass,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := pinsAt(checkoutAt(t, tt.files), true, nil, nil)
			if c.Status != tt.want {
				t.Fatalf("status = %s, want %s (observed %q, details %v)", c.Status, tt.want, c.Observed, c.Details)
			}
			if tt.wantDetail != "" && !strings.Contains(strings.Join(c.Details, "\n"), tt.wantDetail) {
				t.Errorf("details %v do not name %q — a finding must point at the line to edit", c.Details, tt.wantDetail)
			}
		})
	}
}

// checkoutAt writes files at slash paths relative to a throwaway checkout's
// root and returns the root — the local tree the doctor checks read. A key
// ending in "/" makes that directory and writes nothing: an empty
// .github/workflows is a different checkout from none.
func checkoutAt(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if strings.HasSuffix(rel, "/") {
			if err := os.MkdirAll(path, 0o750); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	return root
}

// pinsAt, permsAt and inputsAt run one workflow check over root's workflows,
// read as Run reads them.
func pinsAt(root string, verified bool, actionFiles []gitsource.ActionFile, actionErr error) Check {
	workflows, err := readWorkflows(root, verified)
	return checkWorkflowPins(root, verified, workflows, err, actionFiles, actionErr)
}

func permsAt(root string, verified bool, glyph string) Check {
	workflows, err := readWorkflows(root, verified)
	return checkCallerPermissions(root, verified, workflows, err, glyph)
}

func inputsAt(root string, verified bool, glyph string) Check {
	workflows, err := readWorkflows(root, verified)
	return checkCallerInputs(root, verified, workflows, err, glyph)
}

// gitListed stands in for gitsource.ActionFiles over a fixture checkout:
// every action.yml / action.yaml under root, as the slash paths git reports.
// What git itself lists — ignored files left out, submodules and untracked
// files in, both spellings — is TestActionFilesListsWhatGitCounts's
// (internal/gitsource); the pin check reads exactly the list it is handed.
func gitListed(t *testing.T, root string) []gitsource.ActionFile {
	t.Helper()
	var files []gitsource.ActionFile
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || (d.Name() != "action.yml" && d.Name() != "action.yaml") {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return rerr
		}
		files = append(files, gitsource.ActionFile{Path: filepath.ToSlash(rel)})
		return nil
	})
	if err != nil {
		t.Fatalf("listing the fixture's action files: %v", err)
	}
	return files
}

// TestCheckWorkflowPinsScansCompositeActions pins the scan past the workflows
// directory. DESIGN §6's consumer shape wraps the install action in the
// caller's own composite action, and the first measured miss is the first case
// verbatim: a checkout whose only glyph reference was an @main inside
// .github/actions/setup/action.yml, which the scan fixed to .github/workflows
// reported clean ("no akira-toriyama/glyph reference … pass"). The second
// (D2b, measured at adfc5e1) is the walk that fixed it stopping at
// .github/actions: GitHub runs a composite from any path, and a root
// action.yml is the published action every consumer runs.
func TestCheckWorkflowPinsScansCompositeActions(t *testing.T) {
	// A workflow with no glyph reference at all, so every verdict below is
	// earned by the action files.
	const plainWorkflow = "jobs:\n  t:\n    runs-on: ubuntu-latest\n    steps:\n      - run: \"true\"\n"
	const movingComposite = "runs:\n  using: composite\n  steps:\n    - uses: akira-toriyama/glyph/.github/actions/install@main\n"
	const pinnedComposite = "runs:\n  using: composite\n  steps:\n    - uses: akira-toriyama/glyph/.github/actions/install@v1.0.0\n"

	tests := []struct {
		name       string
		files      map[string]string
		extra      []gitsource.ActionFile // listed by git beyond what is on disk
		listErr    error
		want       Status
		wantDetail string
	}{
		{
			name: "the measured miss: a moving ref hides in a composite action",
			files: map[string]string{
				".github/workflows/w.yml":          plainWorkflow,
				".github/actions/setup/action.yml": movingComposite,
			},
			want:       StatusFail,
			wantDetail: ".github/actions/setup/action.yml:4",
		},
		{
			name: "a pinned composite is clean",
			files: map[string]string{
				".github/workflows/w.yml":          plainWorkflow,
				".github/actions/setup/action.yml": pinnedComposite,
			},
			want: StatusPass,
		},
		{
			name: "the action.yaml spelling is scanned too",
			files: map[string]string{
				".github/workflows/w.yml":           plainWorkflow,
				".github/actions/setup/action.yaml": movingComposite,
			},
			want:       StatusFail,
			wantDetail: ".github/actions/setup/action.yaml:4",
		},
		{
			// GitHub reads nothing but the two action.yml spellings as action
			// metadata, so any other file under .github/actions is data — a
			// scan that swept it in would fail a repository over bytes nothing
			// executes, the same wrong verdict the block-scalar skip exists to
			// avoid.
			name: "a non-metadata file under actions/ is data, not a pin",
			files: map[string]string{
				".github/workflows/w.yml":          plainWorkflow,
				".github/actions/setup/config.yml": movingComposite,
			},
			want: StatusPass,
		},
		{
			name: "a composite nested deeper than one level is still found",
			files: map[string]string{
				".github/workflows/w.yml":             plainWorkflow,
				".github/actions/go/setup/action.yml": movingComposite,
			},
			want:       StatusFail,
			wantDetail: ".github/actions/go/setup/action.yml:4",
		},
		{
			name: "a composite outside .github/actions executes too",
			files: map[string]string{
				".github/workflows/w.yml":    plainWorkflow,
				"tools/installer/action.yml": movingComposite,
			},
			want:       StatusFail,
			wantDetail: "tools/installer/action.yml:4",
		},
		{
			name: "a root action.yml is the published action every consumer runs",
			files: map[string]string{
				".github/workflows/w.yml": plainWorkflow,
				"action.yml":              movingComposite,
			},
			want:       StatusFail,
			wantDetail: "action.yml:4",
		},
		{
			// git lists a tracked file the working tree deleted (tag H): its
			// absence is observed, exactly as a missing workflows directory is
			// under a git-named root. Unknown here exited 4 over a checkout
			// whose every executing file was read (D2b review, measured).
			name:  "a tracked composite deleted in the working tree is an observed absence",
			files: map[string]string{".github/workflows/w.yml": plainWorkflow},
			extra: []gitsource.ActionFile{{Path: "tools/installer/action.yml"}},
			want:  StatusPass,
		},
		{
			name:       "a sparse-checkout entry was never on disk to read",
			files:      map[string]string{".github/workflows/w.yml": plainWorkflow},
			extra:      []gitsource.ActionFile{{Path: "tools/sparse/action.yml", SkipWorktree: true}},
			want:       StatusUnknown,
			wantDetail: "sparse checkout",
		},
		{
			name:       "a listing git could not produce leaves the action files unread",
			files:      map[string]string{".github/workflows/w.yml": plainWorkflow},
			listErr:    errors.New("git ls-files: fatal: not a git repository"),
			want:       StatusUnknown,
			wantDetail: "could not be listed",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := checkoutAt(t, tt.files)
			c := pinsAt(root, true, append(gitListed(t, root), tt.extra...), tt.listErr)
			if c.Status != tt.want {
				t.Fatalf("status = %s, want %s (observed %q, details %v)", c.Status, tt.want, c.Observed, c.Details)
			}
			if tt.wantDetail != "" && !strings.Contains(strings.Join(c.Details, "\n"), tt.wantDetail) {
				t.Errorf("details %v do not name %q — a finding must point at the line to edit", c.Details, tt.wantDetail)
			}
			if tt.listErr != nil && (!strings.Contains(c.Observed, "could not be listed") || strings.Contains(c.Observed, "could not be read")) {
				t.Errorf("observed %q: a failed listing is not a file read, and must say which it was", c.Observed)
			}
		})
	}
}

// TestCheckWorkflowPinsReadsTheActionFilesPastAnUnlistableDirectory: a regular
// file at .github/workflows leaves the action files read, so the composite the same
// checkout fails over with no such path fails here too. A defect observed outranks
// a blind spot beside it, as it does across the report, and the blind spot still
// shows.
func TestCheckWorkflowPinsReadsTheActionFilesPastAnUnlistableDirectory(t *testing.T) {
	const notADirectory = "this is a file\n"
	root := checkoutAt(t, map[string]string{
		".github/workflows":          notADirectory,
		"tools/installer/action.yml": "runs:\n  using: composite\n  steps:\n    - uses: akira-toriyama/glyph/.github/actions/install@main\n",
	})
	c := pinsAt(root, true, gitListed(t, root), nil)
	if c.Status != StatusFail {
		t.Fatalf("a moving ref read past an unlistable directory: status = %s (observed %q), want %s", c.Status, c.Observed, StatusFail)
	}
	details := strings.Join(c.Details, "\n")
	for _, want := range []string{"tools/installer/action.yml:4", "the workflows directory could not be listed"} {
		if !strings.Contains(details, want) {
			t.Errorf("details %v do not name %q", c.Details, want)
		}
	}

	clean := checkoutAt(t, map[string]string{
		".github/workflows":          notADirectory,
		"tools/installer/action.yml": "runs:\n  using: composite\n  steps:\n    - uses: akira-toriyama/glyph/.github/actions/install@v1.0.0\n",
	})
	c = pinsAt(clean, true, gitListed(t, clean), nil)
	if c.Status != StatusUnknown {
		t.Fatalf("clean action files past an unlistable directory: status = %s (observed %q), want %s — the workflows were never read", c.Status, c.Observed, StatusUnknown)
	}
	if !strings.Contains(c.Observed, "could not be listed") || !strings.Contains(c.Fix, "a directory that can be listed") {
		t.Errorf("the unknown must keep the listing's own account and remedy: observed %q, fix %q", c.Observed, c.Fix)
	}
}

// TestCheckWorkflowPinsWithoutADirectoryIsUnknown: "no .github/workflows here"
// is ambiguous — a repository with no workflows, or doctor run from the wrong
// directory — so it must report could-not-run rather than a pass it did not
// earn.
func TestCheckWorkflowPinsWithoutADirectoryIsUnknown(t *testing.T) {
	c := pinsAt(t.TempDir(), false, nil, nil)
	if c.Status != StatusUnknown {
		t.Fatalf("status = %s, want %s", c.Status, StatusUnknown)
	}
	if !strings.Contains(c.Message, "LOCAL checkout") {
		t.Errorf("the message must say doctor reads the local checkout: %q", c.Message)
	}
}

// TestScanUsesReadsAStepBehindAnEscapedQuote holds the step the cutter hid:
// it took `\"` for the closing quote, cut at the ` #` inside the scalar and
// read this step, which runs install off a moving ref, as zero references
// (exit 0). PyYAML reads one mapping with both keys.
func TestScanUsesReadsAStepBehindAnEscapedQuote(t *testing.T) {
	scanUsesReadsTheStep(t, `- {name: "say \" #hi", uses: akira-toriyama/glyph/.github/actions/install@main}`)
}

// TestScanUsesReadsAStepBehindAPlainApostrophe is z20: while the comment cut
// opened a quote at any quote character, the apostrophe in a plain `don't`
// took the next real quote for its close, the ` #` inside 'x #y' cut the
// line, and the step read as zero references, exit 0. PyYAML reads one
// mapping with every key.
func TestScanUsesReadsAStepBehindAPlainApostrophe(t *testing.T) {
	scanUsesReadsTheStep(t, `- {name: don't, id: 'x #y', uses: akira-toriyama/glyph/.github/actions/install@main}`)
}

// scanUsesReadsTheStep holds scanUses to reading step, a job's one step, as
// exactly its install@main reference with nothing unread.
func scanUsesReadsTheStep(t *testing.T, step string) {
	t.Helper()
	body := "on: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n      " + step + "\n"
	refs, unread := scanUses("w.yml", body)
	if len(refs) != 1 || len(unread) != 0 {
		t.Fatalf("scanUses read %+v and left %+v unread, want exactly the step's reference", refs, unread)
	}
	if refs[0].Ref != "main" || refs[0].Line != 6 {
		t.Errorf("read %q at line %d, want main at line 6", refs[0].Ref, refs[0].Line)
	}
}
