package doctor

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/akira-toriyama/glyph/v8/internal/gitsource"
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

// scanned parses body as readWorkflows would and scans it. A fixture the
// parser refuses fails the test: a row must not pass for holding no document.
func scanned(t *testing.T, body string) []pinRef {
	t.Helper()
	docs, err := parseYAML("w.yml", body)
	if err != nil {
		t.Fatalf("the fixture does not parse: %v", err)
	}
	return scanUses("w.yml", docs)
}

// parsed is the workflowFile readWorkflows makes of body.
func parsed(name, body string) workflowFile {
	docs, err := parseYAML(name, body)
	return workflowFile{Name: name, Docs: docs, Err: err}
}

// TestScanUsesReadsTheRealLineNotTheCommentedStub pins both halves of the trap
// at once: the stale commented v0.9.0 must not appear as a reference at all,
// and the one reference found must be the executable line's v4.2.0.
func TestScanUsesReadsTheRealLineNotTheCommentedStub(t *testing.T) {
	refs := scanned(t, commentedStub)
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

// TestScanUsesReadsNoReferenceOutsideAUsesValue holds the other half of the
// rule: glyph-shaped text that is not under a uses key is no reference, and
// not a gap either. The first rows are the heredoc trap and its block-scalar
// kin; the rest are the texts the line reader this replaced answered
// could-not-run over although nothing runs there (its rows g1q, h5, m7b, z1,
// N4, p3 to p5, r3s-i): the value of another key, a comment behind a quote, a
// mapping key, an anchor no uses aliases.
func TestScanUsesReadsNoReferenceOutsideAUsesValue(t *testing.T) {
	const steps = "jobs:\n  s:\n    steps:\n"
	const wf = "akira-toriyama/glyph/.github/workflows/lint.yml@main"
	const install = "akira-toriyama/glyph/.github/actions/install@main"
	tests := []struct {
		name string
		body string
		want []string // the refs expected, in order
	}{
		{"a heredoc that writes a caller stub is data, not a pin", fleetSyncCaller, []string{"v0.10.1"}},
		{"a dashed block key (`- run: |`) holds text", steps + "      - run: |\n          uses: " + wf + "\n", nil},
		{"a folded scalar (>) is a scalar as much as a literal one", steps + "      - name: note\n        with: >\n          uses: " + wf + "\n", nil},
		{"the key after a block scalar is read", "run: |-\n  uses: " + wf + "\nuses: akira-toriyama/glyph/.github/workflows/lint.yml@v0.10.1\n", []string{"v0.10.1"}},
		{"p1 a tagged block header holds text", steps + "      - run: !!str |\n          uses: " + install + "\n", nil},
		{"p6 indentation and chomping behind a tag", steps + "      - run: !!str |2-\n          uses: " + install + "\n", nil},
		{"p7 the step after a tagged plain scalar is read", steps + "      - run: !!str echo hi\n      - uses: akira-toriyama/glyph/.github/actions/install@v6.1.0\n", []string{"v6.1.0"}},
		{"g1q a uses key spelled in a quoted run: value", steps + "      - run: 'echo \"uses: " + install + "\"'\n", nil},
		{"g2 a uses key spelled in an action's description", "description: 'add uses: " + install + " to your workflow'\n", nil},
		{"h5 a comment behind a keyless quoted item", steps + "      - \"x\" # " + install + "\n", nil},
		{"a comment behind a quoted name: value", steps + "      - name: \"x\" # uses: " + install + "\n", nil},
		{"m7b another action's flow-mapped step naming glyph in its name", steps + "      - {uses: actions/checkout@v4, name: '" + install + "'}\n", nil},
		{"r3s-i an anchored name beside a pinned uses", steps + "      - {uses: akira-toriyama/glyph/.github/actions/install@v4.0.0, name: &a '" + wf + "'}\n", []string{"v4.0.0"}},
		{"z1 a reference that is a mapping key", "env:\n  " + install + ": pinned\n", nil},
		{"N4 a reference that is a with: value", steps + "      - uses: actions/checkout@v4\n        with:\n          pin: " + install + "\n", nil},
		{"a flow value naming glyph paths", "on:\n  push:\n    paths: ['akira-toriyama/glyph/**']\n", nil},
		{"e5 a keyless list item", "jobs:\n  s:\n    strategy:\n      matrix:\n        act:\n          - " + install + "\n", nil},
		{"p3 a uses: line in the text under an anchored literal header", "env:\n  G: &g |\n    uses: " + install + "\n", nil},
		{"p4 an anchored value no uses aliases", "env:\n  G: &g !!str >-\n    " + install + "\n", nil},
		{"f10 an alias of another action's anchor, glyph named in a run: between", steps + "      - uses: &co actions/checkout@v4\n      - run: echo &co akira-toriyama/glyph is great\n      - uses: *co\n", nil},
		{"f09 a with: value naming the repository beside another action", steps + "      - {uses: &co actions/checkout@v4, with: {repository: akira-toriyama/glyph}}\n      - uses: *co\n", nil},
		{"a uses key cased as no key GitHub reads", steps + "      - Uses: " + install + "\n", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			refs := scanned(t, tt.body)
			if len(refs) != len(tt.want) {
				t.Fatalf("scanUses found %d reference(s), want %d: %+v", len(refs), len(tt.want), refs)
			}
			for i, want := range tt.want {
				if refs[i].Ref != want || refs[i].Problem != "" {
					t.Errorf("reference %d = %q (%q), want the release tag %q", i, refs[i].Ref, refs[i].Problem, want)
				}
			}
		})
	}
}

// TestScanUsesReadsEverySpellingTheParserDoes holds scanUses to the parser's
// reading: every row is one workflow whose uses keys, on the lines named, each
// run a glyph reference off @main, and each must be read as that — a moving
// ref, at its uses key's line. The first block is the ten spellings GitHub
// Actions was measured running in one pull (2026-11-24, on a since-deleted
// harness), the n and c rows the ones measured in the next two pulls (an
// anchor, a tag, an alias, an explicit key, a value on the line after its
// key), the anchored job and step the fourth pull's. Every row after the
// first block was could-not-run or zero references under the line reader
// this replaced (t-tv6g): the w, L, x, t and K rows are the quotes, escapes
// and line breaks its scanner misjudged, L1 and L2 the two that still
// answered zero references at v7.0.0.
func TestScanUsesReadsEverySpellingTheParserDoes(t *testing.T) {
	const step = "akira-toriyama/glyph/.github/actions/install@main"
	const job = "akira-toriyama/glyph/.github/workflows/lint.yml@main"
	steps := "jobs:\n  a:\n    runs-on: x\n    steps:\n"
	jobs := "jobs:\n"
	tests := []struct {
		name, body string
		lines      []int
	}{
		{"step, plain", steps + "      - uses: " + step + "\n", []int{5}},
		{"step, folded block", steps + "      - uses: >-\n          " + step + "\n", []int{5}},
		{"step, literal block", steps + "      - uses: |\n          " + step + "\n", []int{5}},
		{"step, flow mapping", steps + "      - {uses: " + step + "}\n", []int{5}},
		{"step, double-quoted key", steps + "      - \"uses\": " + step + "\n", []int{5}},
		{"step, single-quoted key", steps + "      - 'uses': " + step + "\n", []int{5}},
		{"job, folded block", jobs + "  call:\n    uses: >-\n      " + job + "\n", []int{3}},
		{"job, literal block", jobs + "  call:\n    uses: |\n      " + job + "\n", []int{3}},
		{"job, flow mapping", jobs + "  call: {uses: " + job + "}\n", []int{2}},
		{"job, double-quoted key", jobs + "  call:\n    \"uses\": " + job + "\n", []int{3}},
		{"job, single-quoted key", jobs + "  call:\n    'uses': " + job + "\n", []int{3}},
		{"p8 step, after a tagged block run: value that ends", steps + "      - run: !!str |\n          echo hi\n      - uses: " + step + "\n", []int{7}},
		{"job, under an anchored job key, its alias a second job", jobs + "  first: &j\n    uses: " + job + "\n  second: *j\n", []int{3}},
		{"step, under an anchored list item, its alias a second step", steps + "      - &s\n        uses: " + step + "\n      - *s\n", []int{6}},

		{"n05 an anchor on a step value", steps + "      - uses: &g " + step + "\n", []int{5}},
		{"n06 a tag on a step value", steps + "      - uses: !!str " + step + "\n", []int{5}},
		{"n07 an alias of an env anchor", "env:\n  G: &g " + step + "\n" + steps + "      - uses: *g\n", []int{7}},
		{"n08 an anchor on a job value", jobs + "  c:\n    uses: &g " + job + "\n", []int{3}},
		{"n26 an anchor in a flow-mapped step", steps + "      - {uses: &g " + step + "}\n", []int{5}},
		{"n34 an explicit key", steps + "      - ? uses\n        : " + step + "\n", []int{5}},
		{"n36 a tag on a job value", jobs + "  c:\n    uses: !!str " + job + "\n", []int{3}},
		{"an alias of an earlier job's anchored call, both run", jobs + "  b:\n    uses: &w " + job + "\n  c:\n    uses: *w\n", []int{3, 5}},
		{"an alias of an anchor whose value is on the line below it", "env:\n  W: &w\n    " + job + "\n" + jobs + "  c:\n    uses: *w\n", []int{6}},
		{"an explicit quoted key at job level", jobs + "  c:\n    ? 'uses'\n    : " + job + "\n", []int{3}},
		{"a uses key that is an alias of an anchored scalar", "k: &u uses\n" + jobs + "  c:\n    *u : " + job + "\n", []int{4}},
		{"c1 a step value below its anchor", steps + "      - uses: &co\n          " + step + "\n", []int{5}},
		{"c2 a step value below its tag", steps + "      - uses: !!str\n          " + step + "\n", []int{5}},
		{"c3 a step value below a tagged block header", steps + "      - uses: !!str >-\n          " + step + "\n", []int{5}},
		{"c4 a step value below an anchored block header", steps + "      - uses: &co >-\n          " + step + "\n", []int{5}},
		{"c5 a step value below an explicit key's colon", steps + "      - ? uses\n        :\n          " + step + "\n", []int{5}},
		{"c6 a step value below an explicit key's block header", steps + "      - ? uses\n        : >-\n          " + step + "\n", []int{5}},
		{"k3 a job value below its anchor", jobs + "  c:\n    uses: &w\n      " + job + "\n", []int{3}},
		{"a plain value on the line below an empty uses:", jobs + "  c:\n    uses:\n      " + job + "\n", []int{3}},
		{"f11m an env anchor a plain scalar's &g follows", "env:\n  G: &g " + step + "\n" + steps + "      - run: echo &g done\n      - uses: *g\n", []int{8}},
		{"x3 an anchor in a flow-mapped env, its alias in a flow-mapped step", "env: {G: &g " + step + "}\n" + steps + "      - {uses: *g}\n", []int{6}},
		{"an anchored matrix item", "jobs:\n  a:\n    strategy:\n      matrix:\n        act:\n          - &g " + step + "\n    steps:\n      - uses: *g\n", []int{8}},
		{"an anchored block header under env", "env:\n  G: &g >-\n    " + step + "\n" + steps + "      - uses: *g\n", []int{8}},

		{"keep chomping", jobs + "  c:\n    uses: |+\n      " + job + "\n\n", []int{3}},
		{"a nested flow mapping", jobs + "  c: {uses: " + job + ", with: {a: 1}}\n", []int{2}},
		{"a flow mapping over two lines", jobs + "  c: {name: x,\n    uses: " + job + "}\n", []int{3}},
		{"a flow sequence of steps", "jobs:\n  a:\n    steps: [{uses: " + step + "}]\n", []int{3}},
		{"K1 a step behind an escaped double quote", steps + "      - {name: \"say \\\" #hi\", uses: " + step + "}\n", []int{5}},
		{"z20 a step behind a plain apostrophe and a quoted #", steps + "      - {name: don't, id: 'x #y', uses: " + step + "}\n", []int{5}},
		{"t1 a quote behind a tag, a # inside it", steps + "      - {name: !!str 'x #y', uses: " + step + "}\n", []int{5}},
		{"w06 a tagged quote holding a brace and a #", steps + "      - {name: !!str 'x} #y', uses: " + step + "}\n", []int{5}},
		{"w08 the same at job level", jobs + "  call: {name: !!str 'x} #y', uses: " + job + "}\n", []int{2}},
		{"w01 a tagged quote closed on the next line", steps + "      - {name: !!str 'a}\n          b', uses: " + step + "}\n", []int{6}},
		{"w03 a tagged quote, the uses entry on the next line", steps + "      - {name: !!str 'a}',\n          id: x, uses: " + step + "}\n", []int{6}},
		{"w11 a quote character after a colon in a plain scalar", steps + "      - {name: a:'b, uses: " + step + ", id: x'y}\n", []int{5}},
		{"x1 a uses key a double-quoted escape assembles", steps + "      - {\"us\\x65s\": " + step + "}\n", []int{5}},
		{"lii-a a reference a double-quoted escape assembles", steps + "      - uses: \"akira-toriyama\\x2Fglyph/.github/actions/install@main\"\n", []int{5}},
		{"lii-b a reference a line continuation assembles", steps + "      - uses: \"akira-toriyama/glyph/.github/actions/\\\n          install@main\"\n", []int{5}},
		{"L3 the uses key ending one line, its value opening the next", steps + "      - {name: !!str 'x}', uses:\n          " + step + ", id: y}\n", []int{5}},
		{"L4 the same at job level", jobs + "  call: {name: !!str 'x}', uses:\n    " + job + ", id: y}\n", []int{2}},
		{"L1 a quoted scalar running onto a line where a # follows", steps + "      - {name: !!str 'a}\n          b # c', uses: " + step + "}\n", []int{6}},
		{"L2 the same at job level", jobs + "  call: {name: !!str 'a}\n    b # c', uses: " + job + "}\n", []int{3}},

		{"a key written twice is read twice", jobs + "  c:\n    uses: actions/checkout@v4\n    uses: " + job + "\n", []int{4}},
		{"a second document", "a: 1\n---\n" + jobs + "  c:\n    uses: " + job + "\n", []int{5}},
		{"a uses whose value is a sequence", jobs + "  c:\n    uses: [" + job + "]\n", []int{3}},
		{"a uses whose value is a mapping", jobs + "  c:\n    uses: {ref: " + job + "}\n", []int{3}},
		{"a uses whose value is an anchor holding an alias of itself", jobs + "  c:\n    uses: &a [*a, " + job + "]\n", []int{3}},
		{"a uses whose sequence holds an alias", "env:\n  G: &g " + job + "\n" + jobs + "  c:\n    uses: [*g]\n", []int{5}},
		{"a scalar two aliases of one uses reach is one reference", "env:\n  G: &g " + job + "\n" + jobs + "  c:\n    uses: [*g, *g]\n", []int{5}},
		// The walk under &a comes back to &a from inside &d, so what it read
		// under &d stops short there; remembered, the second key read nothing.
		{"a collection aliasing the anchor it sits in, read after that anchor", "x: &a\n  - &d [*a]\n  - " + job + "\n" + jobs + "  b:\n    uses: *a\n  c:\n    uses: *d\n", []int{6, 8}},
		{"the same two keys in the other order", "x: &a\n  - &d [*a]\n  - " + job + "\n" + jobs + "  b:\n    uses: *d\n  c:\n    uses: *a\n", []int{6, 8}},
		{"three anchors each aliasing the one above, read from the innermost first", "x: &a\n  - &b\n    - &c [*a, *b]\n    - " + job + "\n" + jobs + "  p:\n    uses: *c\n  q:\n    uses: *b\n  r:\n    uses: *a\n", []int{7, 9, 11}},
		{"a uses only a merge key hands a job is read at its anchor", "base: &b\n  uses: " + job + "\n" + jobs + "  c:\n    <<: *b\n", []int{2}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			refs := scanned(t, tt.body)
			var lines []int
			for _, r := range refs {
				lines = append(lines, r.Line)
				if r.Ref != "main" || !strings.Contains(r.Problem, "moving ref") {
					t.Errorf("reference %+v, want @main judged a moving ref", r)
				}
			}
			if !slices.Equal(lines, tt.lines) {
				t.Errorf("scanUses read references on lines %v, want %v: %+v", lines, tt.lines, refs)
			}
			if c := checkWorkflowPins("/r", true, []workflowFile{parsed("w.yml", tt.body)}, nil, nil, nil); c.Status != StatusFail {
				t.Errorf("workflow-glyph-pins = %s %q, want %s at a moving ref", c.Status, c.Observed, StatusFail)
			}
		})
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
		// A plain scalar folded over two lines: the release tag is not the
		// ref GitHub is handed.
		{"a ref holding whitespace", "    uses: akira-toriyama/glyph/.github/workflows/lint.yml@v1.2.3\n      more", "v1.2.3 more", true},
		// The line break inside a literal block is one space in the value a
		// Details line prints, so the line stays one line.
		{"a literal block of two lines", "    uses: |\n      akira-toriyama/glyph/.github/workflows/lint.yml@v1.2.3\n      extra", "v1.2.3 extra", true},
		// Everything below is NOT a glyph reference and must be invisible.
		{"whole-line comment", "#   uses: akira-toriyama/glyph/.github/workflows/lint.yml@main", "", false},
		{"indented comment", "      # uses: akira-toriyama/glyph/.github/workflows/lint.yml@main", "", false},
		{"inline mention", "    with: # uses: akira-toriyama/glyph/.github/workflows/lint.yml@main", "", false},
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
			refs := scanned(t, tt.line)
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

// TestAFileTheParserRefusesIsUnreadNeverSearched holds the one answer every
// workflow check gives a file that is not YAML the parser reads: could-not-run,
// its detail naming the file and the parser's line. Never a verdict from the
// text: the fixture's uses: line is a moving ref a line search would fail, in
// a file GitHub may refuse whole, and beside a second file's observed defect
// the check still fails.
func TestAFileTheParserRefusesIsUnreadNeverSearched(t *testing.T) {
	requiringInstallNotes(t)
	const broken = "on: push\njobs:\n  r:\n    uses: akira-toriyama/glyph/.github/workflows/release.yml@main\n    needs: [a, b\n"
	const starved = "on: push\npermissions:\n  contents: read\njobs:\n  r:\n" +
		"    uses: akira-toriyama/glyph/.github/workflows/release.yml@main\n    with:\n      binary: probe\n"
	cfg := loaded(t, packagesConfig("camp"))
	checks := map[string]func(string) Check{
		idWorkflowPinned: func(r string) Check { return pinsAt(r, true, nil, nil) },
		idCallerPerms:    func(r string) Check { return permsAt(r, true, "dev") },
		idCallerInputs:   func(r string) Check { return inputsAt(r, true, "dev") },
		idCallerArtifact: func(r string) Check { return artifactAt(r, cfg) },
	}
	for id, check := range checks {
		t.Run(id, func(t *testing.T) {
			root := checkoutAt(t, map[string]string{".github/workflows/w.yml": broken})
			c := check(root)
			want := "a workflow file could not be read: " + filepath.Join(root, ".github", "workflows", "w.yml") + " is not YAML doctor can parse: yaml: line "
			if c.Status != StatusUnknown || len(c.Details) != 1 || !strings.HasPrefix(c.Details[0], want) {
				t.Fatalf("status = %s, details %v — want %s and the one line opening %q", c.Status, c.Details, StatusUnknown, want)
			}
			if !strings.Contains(c.Fix, "its detail carries the parser's error") {
				t.Errorf("fix %q never sends the reader to the parser's error", c.Fix)
			}
		})
	}
	root := checkoutAt(t, map[string]string{".github/workflows/w.yml": broken, ".github/workflows/x.yml": starved})
	for id, want := range map[string]Status{idWorkflowPinned: StatusFail, idCallerArtifact: StatusFail} {
		if c := checks[id](root); c.Status != want {
			t.Errorf("%s beside a defect in a file that parses: status = %s, want %s (observed %q)", id, c.Status, want, c.Observed)
		}
	}

	action := checkoutAt(t, map[string]string{".github/workflows/": "", "tools/x/action.yml": "runs:\n  steps: [\n"})
	c := pinsAt(action, true, gitListed(t, action), nil)
	if want := "an action file could not be read: " + filepath.Join(action, "tools", "x", "action.yml") + " is not YAML doctor can parse: "; c.Status != StatusUnknown || len(c.Details) != 1 || !strings.HasPrefix(c.Details[0], want) {
		t.Errorf("an action file the parser refuses: status = %s, details %v — want %s and the one line opening %q", c.Status, c.Details, StatusUnknown, want)
	}
}

// TestScanUsesReadsAnAnchorOnceHoweverManyKeysAliasIt holds scanUses to one
// walk of a collection however many uses values reach it. Walked again for
// every key, a 257 KB file — 3000 steps over one anchor of 100,000 scalars —
// kept doctor past 15 s as `uses: *big` and 95 s as `uses: [*big]`, where the
// line reader answered in 0.1 s (the t-tv6g inspection). The bound is a ratio,
// not a clock: 3000 steps may cost no more than twenty readings of one, with a
// second of slack for a loaded machine; walked per key they cost about 3000.
func TestScanUsesReadsAnAnchorOnceHoweverManyKeysAliasIt(t *testing.T) {
	for _, step := range []string{"      - uses: *big\n", "      - uses: [*big]\n"} {
		file := func(steps int) string {
			var b strings.Builder
			b.WriteString("env:\n  BIG: &big\n")
			for range 30000 {
				b.WriteString("    - x\n")
			}
			b.WriteString("    - akira-toriyama/glyph/.github/actions/install@main\njobs:\n  a:\n    steps:\n")
			b.WriteString(strings.Repeat(step, steps))
			return b.String()
		}
		timed := func(steps int) (time.Duration, int) {
			docs, err := parseYAML("w.yml", file(steps))
			if err != nil {
				t.Fatalf("the fixture does not parse: %v", err)
			}
			start := time.Now()
			refs := scanUses("w.yml", docs)
			return time.Since(start), len(refs)
		}
		one, n := timed(1)
		if n != 1 {
			t.Fatalf("%q once read %d reference(s), want 1", step, n)
		}
		many, n := timed(3000)
		if n != 3000 {
			t.Fatalf("%q 3000 times read %d reference(s), want one each", step, n)
		}
		if bound := 20*one + time.Second; many > bound {
			t.Errorf("%q 3000 times took %v against %v once (bound %v): the anchor is walked again for every key", step, many, one, bound)
		}
	}
}

// TestScanUsesWalksARingOfAnchorsOnce holds scanUses to one walk of every
// collection where anchors alias the one they sit in. Each level of this file
// aliases the level above it twice and the outermost anchor once, so every
// level reaches every other: a walk that read a level again whenever its
// answer had stopped at the outer anchor doubled per level, and took 40 s on
// these 24 levels, a 677-byte file, where a set of visited nodes took 0.08 s
// (the t-tv6g inspection). Both keys must read the one reference, in well
// under the two seconds allowed.
func TestScanUsesWalksARingOfAnchorsOnce(t *testing.T) {
	var b strings.Builder
	b.WriteString("t: &a [&n0 [*a, akira-toriyama/glyph/.github/actions/install@main]")
	for k := 1; k <= 24; k++ {
		fmt.Fprintf(&b, ", &n%d [*n%d, *n%d, *a]", k, k-1, k-1)
	}
	b.WriteString("]\njobs:\n  a:\n    steps:\n      - uses: *a\n      - uses: *n24\n")
	docs, err := parseYAML("w.yml", b.String())
	if err != nil {
		t.Fatalf("the fixture does not parse: %v", err)
	}
	start := time.Now()
	refs := scanUses("w.yml", docs)
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the walk took %v: a level is read again each time an alias reaches it", took)
	}
	if len(refs) != 2 || refs[0].Line != 5 || refs[1].Line != 6 || refs[0].Ref != "main" || refs[1].Ref != "main" {
		t.Errorf("scanUses = %+v, want the one @main reference at each of the two keys, lines 5 and 6", refs)
	}
}

// FuzzScanUsesCitesOnlyRealUsesKeys throws arbitrary bytes at the one reader
// in the tree whose input is EXTERNAL: scanUses walks other repositories'
// workflow YAML through a third-party parser. The properties held are the ones
// a caller relies on whatever the input: no panic in the parser or the walk; a
// file the parser refuses yields nothing; every reference names the glyph
// repository and splits its own value at the @; its line is a line of the
// input that is no whole-line comment (the stub trap); and the same bytes with
// every line commented out hold no reference at all. A line is YAML's: the
// parser ends one at a lone carriage return too, and at NEL, LS and PS, so the
// reference in "\ruses: …" is on line 2 (the committed corpus entry
// a-lone-carriage-return-is-a-line-break, found while this target counted
// lines by "\n" alone).
func FuzzScanUsesCitesOnlyRealUsesKeys(f *testing.F) {
	f.Add(commentedStub)
	f.Add("jobs:\n  lint:\n    uses: akira-toriyama/glyph/.github/workflows/lint.yml@v1.2.3\n")
	f.Add("steps:\n  - uses: \"akira-toriyama/glyph/.github/actions/install@v0.3.0\"  # pinned\n")
	f.Add("run: |\n  uses: akira-toriyama/glyph/.github/workflows/lint.yml@main\nnext: 1\n")
	f.Add("run: |2-\n   uses: akira-toriyama/glyph/x@main\n")
	f.Add("if: >0.5\nuses: AKIRA-TORIYAMA/GLYPH/w.yml\n")
	f.Add("- uses:\n#\n\nuses: akira-toriyama/glyph/w.yml@\n")
	f.Add("env: {G: &g akira-toriyama/glyph@main}\njobs:\n  a: {<<: &b {uses: *g}}\n  c: *b\n")
	f.Add("a: &a [*a, {? uses : !!str akira-toriyama/glyph/x@v1.0.0}]\n---\nuses: [*a]\n")
	f.Fuzz(func(t *testing.T, body string) {
		docs, err := parseYAML("w.yml", body)
		if err != nil {
			if docs != nil {
				t.Fatalf("a refused file still handed back %d document(s)", len(docs))
			}
			return
		}
		lines := yamlLineBreak.Split(body, -1)
		for _, r := range scanUses("w.yml", docs) {
			if r.Line < 1 || r.Line > len(lines) {
				t.Fatalf("ref %+v cites line %d of %d — outside the input", r, r.Line, len(lines))
			}
			if cited := lines[r.Line-1]; strings.HasPrefix(strings.TrimLeft(cited, " \t"), "#") {
				t.Fatalf("ref %+v cites a whole-line comment %q — the stub trap, reopened", r, cited)
			}
			spec, ref, _ := strings.Cut(r.Uses, "@")
			if !isGlyphRef(spec) {
				t.Fatalf("ref %+v escaped the isGlyphRef filter (spec %q)", r, spec)
			}
			if r.Ref != ref {
				t.Fatalf("ref %+v split its own value differently: Ref %q, want %q", r, r.Ref, ref)
			}
		}
		commented := "#" + yamlLineBreak.ReplaceAllString(body, "\n#")
		if cdocs, cerr := parseYAML("w.yml", commented); cerr == nil {
			if refs := scanUses("w.yml", cdocs); len(refs) != 0 {
				t.Fatalf("every line commented out, and scanUses still read %+v", refs)
			}
		}
	})
}

// yamlLineBreak is where the YAML parser ends a line.
var yamlLineBreak = regexp.MustCompile("\r\n|[\r\n\u0085\u2028\u2029]")

// TestPinProblemNamesTheShape: the failing shapes need different fixes, so the
// report must not blur them into one sentence. A SHA is immutable and only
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
	// A plain scalar folded over two lines hands GitHub `v1.2.3 more`: no ref
	// at all, and calling it a branch or an alias sends the reader to look for
	// one.
	folded := pinProblem("v1.2.3 more", true)
	if !strings.Contains(folded, "whitespace") || strings.Contains(folded, "moving ref") {
		t.Errorf("a ref holding whitespace must be explained as no git ref, not as a moving one, got %q", folded)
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
