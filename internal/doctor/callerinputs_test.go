package doctor

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// callerWith renders a minimal workflow calling one glyph reusable, with the
// given with: block spliced in verbatim under the job ("" omits it).
func callerWith(reusable, with string) string {
	b := "name: caller\non:\n  pull_request:\njobs:\n  j:\n    uses: akira-toriyama/glyph/.github/workflows/" + reusable + "@" + callerPin + "\n"
	if with != "" {
		b += with + "\n"
	}
	return b
}

// crlf rewrites a fixture with CRLF line endings, a workflow saved on
// Windows: every line, a blank one too, carries a trailing `\r`.
func crlf(s string) string {
	return strings.ReplaceAll(s, "\n", "\r\n")
}

// requiringInstallNotes swaps the shipped table for the one of the era the
// measured incident happened in — release.yml requiring install-notes from
// v0.8.0 through v6.1.0 — for the rest of the test. No reusable requires an
// input today, so the judging has no live row to exercise it; the fixture
// table keeps it exercised. The doctor tests run sequentially (none calls
// t.Parallel), so the swap is safe.
func requiringInstallNotes(t *testing.T) {
	t.Helper()
	shipped := reusableRequiredInputs
	reusableRequiredInputs = map[string]inputRow{
		"lint.yml":       {After: "v0.1.0"},
		"release.yml":    {After: "v0.7.0", Required: []string{"install-notes"}},
		"pr-verdict.yml": {After: "v0.3.0"},
	}
	t.Cleanup(func() { reusableRequiredInputs = shipped })
}

// TestReusableRequiredInputsMatchTheShippedWorkflows holds the requirements
// table to the reusables it describes, exactly as the permissions table is
// held: a reusable growing a `required: true` input without a row here would
// ship a check that blesses callers GitHub kills at startup, and this turns
// that into a red diff instead. The shipped file is read through the
// parser the check itself reads callers with: an input under workflow_call's
// inputs whose required is true.
func TestReusableRequiredInputsMatchTheShippedWorkflows(t *testing.T) {
	for reusable, row := range reusableRequiredInputs {
		body, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", reusable))
		if err != nil {
			t.Fatalf("reading the shipped reusable: %v", err)
		}
		got := shippedRequiredInputs(t, string(body))
		wantSet := map[string]bool{}
		for _, w := range row.Required {
			wantSet[w] = true
		}
		if len(got) != len(wantSet) {
			t.Fatalf("%s requires %v but reusableRequiredInputs says %v — update the row, and move its After to the newest "+
				"release tag: every release so far required otherwise", reusable, got, row.Required)
		}
		for name := range got {
			if !wantSet[name] {
				t.Errorf("%s marks %q required but the table does not list it — the check now blesses callers GitHub kills. "+
					"Add it, and move the row's After to the newest release tag", reusable, name)
			}
		}
	}
}

// shippedRequiredInputs extracts the required input names from a reusable's
// workflow_call inputs block.
func shippedRequiredInputs(t *testing.T, body string) map[string]bool {
	t.Helper()
	docs, err := parseYAML("the shipped reusable", body)
	if err != nil {
		t.Fatal(err)
	}
	required := map[string]bool{}
	for m := range mappings(docs) {
		for _, call := range keyed(m, "workflow_call") {
			for _, inputs := range keyed(call, "inputs") {
				for name, input := range scalarEntries(inputs) {
					for _, r := range keyed(input, "required") {
						if r.Value == "true" {
							required[name] = true
						}
					}
				}
			}
		}
	}
	return required
}

// TestCallerInputsOutcomes walks the verdicts over real files, under the
// fixture table (requiringInstallNotes): the measured silent startup_failure
// (a release caller omitting install-notes, 2026-08-26, on a since-deleted
// harness), the healthy shapes in both YAML orders and both with: forms, and
// the not-a-caller cases.
func TestCallerInputsOutcomes(t *testing.T) {
	requiringInstallNotes(t)
	blockWith := "    with:\n      install-notes: |\n        ## Install\n        nothing: to install\n"
	tests := []struct {
		name       string
		files      map[string]string
		want       Status
		wantDetail string
	}{
		{
			name:  "the measured incident: a release caller with no with: at all",
			files: map[string]string{".github/workflows/release.yml": callerWith("release.yml", "")},
			want:  StatusFail, wantDetail: "install-notes",
		},
		{
			name: "a with: block that names other keys but not the required one",
			files: map[string]string{".github/workflows/release.yml": callerWith("release.yml",
				"    with:\n      dry-run: true\n")},
			want: StatusFail, wantDetail: "install-notes",
		},
		{
			name:  "install-notes passed as a block scalar",
			files: map[string]string{".github/workflows/release.yml": callerWith("release.yml", blockWith)},
			want:  StatusPass,
		},
		{
			name: "a with: whose value is a block scalar names no input — its text is not keys",
			files: map[string]string{".github/workflows/release.yml": callerWith("release.yml",
				"    with: |\n      install-notes: x")},
			want: StatusFail, wantDetail: "never names install-notes",
		},
		{
			name: "an alias for with: names what its anchor does",
			files: map[string]string{".github/workflows/release.yml": callerWith("release.yml",
				"    env: &w { install-notes: x }\n    with: *w\n")},
			want: StatusPass,
		},
		{
			name: "an alias no anchor defines is a file the parser refuses",
			files: map[string]string{".github/workflows/release.yml": callerWith("release.yml",
				"    with: *w\n")},
			want: StatusUnknown, wantDetail: "is not YAML doctor can parse: yaml: unknown anchor 'w' referenced",
		},
		{
			name: "a with: read through a merge key is not read",
			files: map[string]string{".github/workflows/release.yml": callerWith("release.yml",
				"    env: &w { install-notes: x }\n    with:\n      <<: *w\n")},
			want: StatusUnknown, wantDetail: "calls release.yml@" + callerPin + " through a mapping that holds a merge key `<<` (line 9)",
		},
		{
			name: "a quoted key is the input it quotes",
			files: map[string]string{".github/workflows/release.yml": callerWith("release.yml",
				"    with:\n      \"install-notes\": x\n")},
			want: StatusPass,
		},
		{
			name: "a key in another case is the input GitHub reads it as (glyph-livefire run 48281181866)",
			files: map[string]string{".github/workflows/release.yml": callerWith("release.yml",
				"    with:\n      Install-Notes: x\n")},
			want: StatusPass,
		},
		{
			name: "a missing input beside a with: read through a merge key still fails",
			files: map[string]string{
				".github/workflows/release.yml": callerWith("release.yml", "    env: &w { install-notes: x }\n    with:\n      <<: *w\n"),
				".github/workflows/second.yml":  callerWith("release.yml", "    with:\n      dry-run: true\n"),
			},
			want: StatusFail, wantDetail: "never names install-notes",
		},
		{
			name: "CRLF: a blank line inside an if: scalar is the scalar's, not the end of the job",
			files: map[string]string{".github/workflows/release.yml": crlf(callerWith("release.yml",
				"    if: >-\n      true\n\n    with:\n      install-notes: x"))},
			want: StatusPass,
		},
		{
			name: "CRLF: a blank line between uses: and with: is blank, as its LF twin's is",
			files: map[string]string{".github/workflows/release.yml": crlf(callerWith("release.yml",
				"\n    with:\n      install-notes: x"))},
			want: StatusPass,
		},
		{
			name: "with: written ABOVE its uses: — YAML orders siblings freely",
			files: map[string]string{".github/workflows/release.yml": "name: caller\non:\n  push:\njobs:\n  j:\n" +
				blockWith + "    uses: akira-toriyama/glyph/.github/workflows/release.yml@" + callerPin + "\n"},
			want: StatusPass,
		},
		{
			name: "flow-form with: { install-notes: x }",
			files: map[string]string{".github/workflows/release.yml": callerWith("release.yml",
				"    with: { install-notes: nothing, dry-run: false }")},
			want: StatusPass,
		},
		{
			name:  "a lint caller needs no inputs",
			files: map[string]string{".github/workflows/commit-lint.yml": callerWith("lint.yml", "")},
			want:  StatusPass,
		},
		{
			name:  "no glyph caller at all",
			files: map[string]string{".github/workflows/ci.yml": "name: ci\non:\n  push:\njobs:\n  j:\n    runs-on: ubuntu-latest\n    steps:\n      - run: true\n"},
			want:  StatusPass,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := inputsAt(checkoutAt(t, tt.files), true, "dev")
			if c.Status != tt.want {
				t.Fatalf("status = %s, want %s (observed %q, details %v)", c.Status, tt.want, c.Observed, c.Details)
			}
			if tt.wantDetail != "" {
				joined := strings.Join(c.Details, "\n")
				if !strings.Contains(joined, tt.wantDetail) {
					t.Errorf("details %v never name %q", c.Details, tt.wantDetail)
				}
			}
		})
	}
}

// withOf parses a workflow holding one glyph reusable call and returns that
// job's with: as jobWith reads it.
func withOf(t *testing.T, body string) (map[string][]withEntry, int) {
	t.Helper()
	docs, err := parseYAML("w.yml", body)
	if err != nil {
		t.Fatalf("the fixture does not parse: %v", err)
	}
	calls := reusablesCalled(docs)
	if len(calls) != 1 {
		t.Fatalf("the fixture holds %d glyph reusable call(s), want 1", len(calls))
	}
	return jobWith(calls[0].Job)
}

// TestJobWithHandsTheValueYAMLReads holds the value jobWith hands a check that
// grades it to the parser's: a comment is no part of it, wherever it sits.
// The first row is the measured one: read as text, the value under
// `binary: # which tool` sat behind the comment and graded as no value at all
// — an artifact input GitHub refuses, passed by workflow-caller-artifact
// (measured 2026-11-15 on a since-deleted packages harness).
func TestJobWithHandsTheValueYAMLReads(t *testing.T) {
	tests := []struct {
		name, with, want string
		grade            inputValue
	}{
		{"a comment on the key line, the value under it", "    with:\n      binary: # which tool\n        probe\n", "probe", valueNamed},
		{"a comment on the value's own line", "    with:\n      binary:\n        probe  # the tool\n", "probe", valueNamed},
		{"a comment behind the value", "    with:\n      binary: probe # the tool\n", "probe", valueNamed},
		{"a comment and nothing else", "    with:\n      binary: # nothing yet\n      dry-run: true\n", "", valueEmpty},
		{"a # inside quotes is the value", "    with:\n      binary: \"a # b\"  # c\n", "a # b", valueNamed},
		{"a # with no space before it is the value", "    with:\n      binary: a#b\n", "a#b", valueNamed},
		{"a block scalar's text", "    with:\n      binary: >-  # folded\n        probe\n", "probe", valueNamed},
		{"a block scalar of no text", "    with:\n      binary: |\n      dry-run: true\n", "", valueEmpty},
		{"flow form behind a comment", "    with: { binary: probe }  # the tool", "probe", valueNamed},
		{"flow form, an empty value behind a comment", "    with: { binary: \"\" }  # none", "", valueEmpty},
		{"an alias of an empty anchor", "    env: { E: &e \"\" }\n    with:\n      binary: *e\n", "", valueEmpty},
		{"an alias of a named anchor", "    env: { E: &e probe }\n    with:\n      binary: *e\n", "probe", valueNamed},
		{"an anchored empty value", "    with:\n      binary: &b \"\"\n", "", valueEmpty},
		{"an expression", "    with:\n      binary: ${{ vars.BINARY }}\n", "${{ vars.BINARY }}", valueUnread},
		{"an explicit tag", "    with:\n      binary: !!null probe\n", "probe", valueUnread},
		{"a collection", "    with:\n      binary: [probe]\n", "", valueUnread},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			with, merge := withOf(t, callerWith("release.yml", tt.with))
			if merge != 0 || len(with["binary"]) != 1 {
				t.Fatalf("jobWith = %v, merge key on line %d — want binary named once", with, merge)
			}
			if got := with["binary"][0].Value; got.Value != tt.want || gradeInput(got) != tt.grade {
				t.Errorf("binary = %q graded %d, want %q graded %d", got.Value, gradeInput(got), tt.want, tt.grade)
			}
		})
	}
}

// TestAMergeKeyIsCouldNotRunInEveryCallerCheck holds the one spelling the
// caller checks do not read: a merge key `<<` in the calling job's mapping, in
// its with: or in a permissions: mapping. GitHub Actions refused it at job and
// at step level (measured 2026-11-24 on a since-deleted harness) and the
// parser merges nothing, so the keys doctor read are not the run's:
// could-not-run, naming the file, the call and the line, never a verdict
// either way. The last block is the alias beside it, which the parser
// resolves: `with: *w` over `&w { binary: probe }` names binary, and read as
// text it passed a caller release.yml refuses.
func TestAMergeKeyIsCouldNotRunInEveryCallerCheck(t *testing.T) {
	requiringInstallNotes(t)
	cfg := loaded(t, packagesConfig("camp"))
	checks := map[string]func(string) Check{
		idCallerPerms:    func(r string) Check { return permsAt(r, true, "dev") },
		idCallerInputs:   func(r string) Check { return inputsAt(r, true, "dev") },
		idCallerArtifact: func(r string) Check { return artifactAt(r, cfg) },
	}
	clean := map[string]string{
		idCallerPerms:    "no judged caller is short",
		idCallerInputs:   "no judged caller is short",
		idCallerArtifact: "no judged caller names an artifact input",
	}
	const anchor = "    env: &w { binary: probe, install-notes: x }\n"
	tests := []struct {
		name, body string
		line       int
		ids        []string
	}{
		{"in the with: mapping", callerWith("release.yml", anchor+"    with:\n      <<: *w\n"), 9, []string{idCallerInputs, idCallerArtifact}},
		{"in a flow with:", callerWith("release.yml", anchor+"    with: { <<: *w }\n"), 8, []string{idCallerInputs, idCallerArtifact}},
		{"in the job's mapping", callerWith("release.yml", anchor+"    <<: *w\n"), 8, []string{idCallerPerms, idCallerInputs, idCallerArtifact}},
		{"in a permissions: mapping", "x: &p { contents: write }\npermissions:\n  <<: *p\n" + callerWith("release.yml", ""), 3, []string{idCallerPerms}},
		// An alias of an anchored `<<` is that key: PyYAML merges through it,
		// and read as a key named by no input it passed a caller naming binary.
		{"spelled as an alias of an anchored merge key, in with:", callerWith("release.yml", "    env: {X: {&mk <<: {a: b}}, W: &w {binary: probe, install-notes: x}}\n    with:\n      *mk : *w\n"), 9, []string{idCallerInputs, idCallerArtifact}},
		{"spelled as an alias of an anchored merge key, in the job", callerWith("release.yml", "    env: {X: {&mk <<: {a: b}}, W: &w {with: {binary: probe, install-notes: x}}}\n    *mk : *w\n"), 8, []string{idCallerPerms, idCallerInputs, idCallerArtifact}},
	}
	for _, tt := range tests {
		for _, id := range tt.ids {
			t.Run(tt.name+", "+id, func(t *testing.T) {
				c := checks[id](checkoutAt(t, map[string]string{".github/workflows/release.yml": tt.body}))
				if c.Status != StatusUnknown {
					t.Fatalf("status = %s, want unknown (observed %q, details %v)", c.Status, c.Observed, c.Details)
				}
				if want := "1 caller(s) read through a merge key `<<`; " + clean[id]; c.Observed != want {
					t.Errorf("observed = %q, want %q", c.Observed, want)
				}
				want := mergeKeyLine("release.yml", reusableCall{Reusable: "release.yml", Ref: callerPin}, tt.line)
				if !slices.Contains(c.Details, want) {
					t.Errorf("details %v never say %q", c.Details, want)
				}
				if !strings.Contains(c.Message, mergeKeyWhy) || !strings.Contains(c.Message, "unverified here, not verified") || c.Fix != mergeKeyFix {
					t.Errorf("message %q / fix %q: want the merge key's reason, that nothing was verified, and the fix %q", c.Message, c.Fix, mergeKeyFix)
				}
			})
		}
	}

	aliased := map[string]string{".github/workflows/release.yml": callerWith("release.yml", anchor+"    with: *w\n")}
	if c := checks[idCallerInputs](checkoutAt(t, aliased)); c.Status != StatusPass {
		t.Errorf("with: *w over an anchor naming install-notes: inputs = %s %q, want pass", c.Status, c.Observed)
	}
	if c := checks[idCallerArtifact](checkoutAt(t, aliased)); c.Status != StatusFail {
		t.Errorf("with: *w over an anchor naming binary: artifact = %s %q, want fail", c.Status, c.Observed)
	}
	quoted := map[string]string{".github/workflows/release.yml": callerWith("release.yml", "    with:\n      \"<<\": x\n      install-notes: x\n")}
	if c := checks[idCallerInputs](checkoutAt(t, quoted)); c.Status != StatusPass {
		t.Errorf("a quoted \"<<\" is a string key and no merge: inputs = %s %q, want pass", c.Status, c.Observed)
	}
}

// TestACallAMergeKeyHandsAMappingIsCouldNotRunInEveryCallerCheck holds the
// other side of the merge key: a mapping that takes its uses from one —
// `<<: *call` over an anchored job — is a call no check reads, so each answers
// could-not-run for it as for a job holding the merge key beside its own uses.
// Read at the anchor alone, j below was no call: the anchored job passed, and
// the binary j spells beside the merge key went unread at exit 0 on a packages
// repository (measured at 4f6e521, t-dz9n).
func TestACallAMergeKeyHandsAMappingIsCouldNotRunInEveryCallerCheck(t *testing.T) {
	requiringInstallNotes(t)
	cfg := loaded(t, packagesConfig("camp"))
	checks := map[string]func(string) Check{
		idCallerPerms:    func(r string) Check { return permsAt(r, true, "dev") },
		idCallerInputs:   func(r string) Check { return inputsAt(r, true, "dev") },
		idCallerArtifact: func(r string) Check { return artifactAt(r, cfg) },
	}
	clean := map[string]string{
		idCallerPerms:    "no judged caller is short",
		idCallerInputs:   "no judged caller is short",
		idCallerArtifact: "no judged caller names an artifact input",
	}
	const uses = "uses: akira-toriyama/glyph/.github/workflows/release.yml@" + callerPin
	// base passes every check on its own: it names install-notes and no artifact.
	const base = "name: caller\non:\n  pull_request:\njobs:\n  base: &call\n    " + uses + "\n    with:\n      install-notes: x\n"
	const binary = "    with:\n      binary: probe\n"
	tests := []struct {
		name, body string
		lines      []int // each merge key a call is read through, in Details order
	}{
		{"a job that is the merge of an anchored call", base + "  j:\n    <<: *call\n" + binary, []int{10}},
		{"in the flow form", base + "  j: { <<: *call, with: { binary: probe } }\n", []int{9}},
		{"an entry of a sequence of merges", base + "  j:\n    <<: [{ env: { A: b } }, *call]\n" + binary, []int{10}},
		{"a mapping written out as the merge key's value", "name: caller\non:\n  pull_request:\njobs:\n  j:\n    <<: { " + uses + ", with: { install-notes: x } }\n" + binary, []int{6}},
		{"through a second merge key", base + "  k: &k\n    <<: *call\n  j:\n    <<: *k\n" + binary, []int{10, 12}},
		{"behind an alias of an anchored merge key", base + "  k: { &mk <<: { a: b } }\n  j:\n    *mk : *call\n" + binary, []int{11}},
		// env merges the job it sits in and the job merges env back: the job is
		// read through its own merge key, env through the call it is handed.
		{"a mapping merging the job that merges it", base + "    env: &e\n      <<: *call\n    <<: *e\n", []int{11, 10}},
	}
	for _, tt := range tests {
		for id, check := range checks {
			t.Run(tt.name+", "+id, func(t *testing.T) {
				c := check(checkoutAt(t, map[string]string{".github/workflows/release.yml": tt.body}))
				if c.Status != StatusUnknown {
					t.Fatalf("status = %s, want unknown (observed %q, details %v)", c.Status, c.Observed, c.Details)
				}
				if want := fmt.Sprintf("%d caller(s) read through a merge key `<<`; %s", len(tt.lines), clean[id]); c.Observed != want {
					t.Errorf("observed = %q, want %q", c.Observed, want)
				}
				var want []string
				for _, line := range tt.lines {
					want = append(want, mergeKeyLine("release.yml", reusableCall{Reusable: "release.yml", Ref: callerPin}, line))
				}
				if !slices.Equal(c.Details, want) {
					t.Errorf("details = %q, want %q", c.Details, want)
				}
			})
		}
	}

	// A uses the mapping spells itself is the one a merge keeps: j runs another
	// workflow, so it is handed no call, and the anchored one is judged alone.
	own := map[string]string{".github/workflows/release.yml": base + "  j:\n    <<: *call\n    uses: ./.github/workflows/other.yml\n" + binary}
	for id, check := range checks {
		if c := check(checkoutAt(t, own)); c.Status != StatusPass {
			t.Errorf("a job with a uses of its own beside the merge key: %s = %s %q, want pass", id, c.Status, c.Observed)
		}
	}
}

// TestCallerInputsAsksNothingOfWithWhereNothingIsRequired holds the inputs
// check to its question: at a pin that requires no input nothing can be
// missing, so a with: it does not read is no gap — read first, it made doctor
// exit 4 on a single-line repository where 0 is right. The artifact check asks
// of the same with: and stays could-not-run.
func TestCallerInputsAsksNothingOfWithWhereNothingIsRequired(t *testing.T) {
	shipped := reusableRequiredInputs
	reusableRequiredInputs = map[string]inputRow{"release.yml": {After: "v0.7.0"}}
	t.Cleanup(func() { reusableRequiredInputs = shipped })
	files := map[string]string{".github/workflows/release.yml": callerWith("release.yml",
		"    env: &w { binary: probe }\n    with:\n      <<: *w\n")}
	if c := inputsAt(checkoutAt(t, files), true, "dev"); c.Status != StatusPass {
		t.Errorf("workflow-caller-inputs: status = %s, want pass — nothing is required (observed %q, details %v)", c.Status, c.Observed, c.Details)
	}
	if c := artifactAt(checkoutAt(t, files), loaded(t, packagesConfig("camp"))); c.Status != StatusUnknown {
		t.Errorf("workflow-caller-artifact: status = %s, want unknown — it asks of with: (observed %q)", c.Status, c.Observed)
	}
}

// TestJobWithReadsEveryFormYAMLDoes holds jobWith to the parser's reading of a
// with:, whatever its form: each want is the key set YAML reads from the same
// lines. The line reader this replaced named two forms it read and answered
// could-not-run for every other; read as text, a quoted key passed a caller
// naming binary. The two rows on a key's case hold the one place jobWith
// leaves the parser's reading for GitHub's: an input is named whatever the
// case of its key (inputName).
func TestJobWithReadsEveryFormYAMLDoes(t *testing.T) {
	probe := map[string]string{"binary": "probe"}
	tests := []struct {
		name, with string
		want       map[string]string
	}{
		{"a double-quoted key", "    with:\n      \"binary\": probe\n", probe},
		{"a single-quoted key", "    with:\n      'binary': probe\n", probe},
		{"a quoted key in the flow form", "    with: { \"binary\": probe }", probe},
		{"a comma inside quotes", "    with: { install-notes: \"a, binary: b\" }", map[string]string{"install-notes": "a, binary: b"}},
		{"an apostrophe in a plain flow value", "    with: { a: don't, binary: probe }", map[string]string{"a": "don't", "binary": "probe"}},
		{"with: behind a comment, the block form under it", "    with: # c\n      binary: probe\n", probe},
		{"a job key spelled `with  :`", "    with  :\n      binary: probe\n", probe},
		{"a quoted job key \"with\"", "    \"with\":\n      binary: probe\n", probe},
		{"a quoted 'with' in the flow form", "    'with': { binary: probe }", probe},
		{"a sequence entry at the job's indent", "    needs:\n    - build\n    with:\n      binary: probe\n", probe},
		{"an alias for with:", "    env: &w { binary: probe }\n    with: *w\n", probe},
		{"a quoted job key \"with\" over an alias", "    env: &w { binary: probe }\n    \"with\": *w\n", probe},
		{"an anchored flow with:", "    with: &w { binary: probe }\n", probe},
		{"a tagged flow with:", "    with: !!map { binary: probe }\n", probe},
		{"a flow mapping closing on a later line", "    with: {\n      binary: probe }\n", probe},
		{"a nested collection in the flow form", "    with: { a: { b: c }, binary: probe }\n", map[string]string{"a": "", "binary": "probe"}},
		{"a ? key", "    with:\n      ? binary\n      : probe\n", probe},
		{"a key carrying a tag", "    with:\n      !!str binary: probe\n", probe},
		{"a key carrying an anchor", "    with:\n      &k binary: probe\n", probe},
		{"a quoted key with an escape", "    with:\n      \"bin\\x61ry\": probe\n", probe},
		{"a with: written twice", "    with:\n      a: 1\n    with:\n      binary: probe\n", map[string]string{"a": "1", "binary": "probe"}},
		{"an input written twice keeps both values", "    with:\n      binary: probe\n      binary: ''\n", map[string]string{"binary": "probe|"}},
		{"a key in another case names the same input", "    with:\n      Binary: probe\n", probe},
		{"an input written in two spellings keeps both values", "    with:\n      binary: ''\n      BINARY: probe\n", map[string]string{"binary": "|probe"}},
		{"no with: at all", "", map[string]string{}},
		{"an empty with:", "    with:\n", map[string]string{}},
		{"a with: that is a scalar", "    with: binary\n", map[string]string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			with, merge := withOf(t, callerWith("release.yml", tt.with))
			got := map[string]string{}
			for k, values := range with {
				var texts []string
				for _, v := range values {
					texts = append(texts, v.Value.Value)
				}
				got[k] = strings.Join(texts, "|")
			}
			if merge != 0 || !maps.Equal(got, tt.want) {
				t.Errorf("jobWith = %v, merge key on line %d — want %v, read", got, merge, tt.want)
			}
		})
	}
}

// TestCallerFixesNameWhereEachCallerLives holds the pointer both caller
// checks close their fix with to README itself: the lint.yml caller sits
// under Install, the other two under Getting started's step 3, and a fix
// naming step 3 for all three sent a failing lint.yml caller to a step that
// holds no lint caller.
func TestCallerFixesNameWhereEachCallerLives(t *testing.T) {
	requiringInstallNotes(t)
	lint := map[string]string{".github/workflows/commit-lint.yml": caller("lint.yml", "permissions:\n  contents: read")}
	if c := permsAt(checkoutAt(t, lint), true, "dev"); c.Status != StatusFail || !strings.HasSuffix(c.Fix, readmeCallers) {
		t.Errorf("workflow-caller-permissions: status %s, fix %q — want a fail whose fix ends with %q", c.Status, c.Fix, readmeCallers)
	}
	release := map[string]string{".github/workflows/release.yml": callerWith("release.yml", "")}
	if c := inputsAt(checkoutAt(t, release), true, "dev"); c.Status != StatusFail || !strings.HasSuffix(c.Fix, readmeCallers) {
		t.Errorf("workflow-caller-inputs: status %s, fix %q — want a fail whose fix ends with %q", c.Status, c.Fix, readmeCallers)
	}

	body, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatalf("reading README: %v", err)
	}
	readme := string(body)
	section := func(from, to string) string {
		t.Helper()
		_, rest, found := strings.Cut(readme, from)
		if !found {
			t.Fatalf("README has no %q", from)
		}
		sect, _, found := strings.Cut(rest, to)
		if !found {
			t.Fatalf("README has no %q after %q", to, from)
		}
		return sect
	}
	const uses = "uses: akira-toriyama/glyph/.github/workflows/"
	homes := []struct {
		pointer, from, to string
		holds, lacks      []string
	}{
		{`lint.yml's under Install ("GitHub Actions")`, "\n## Install\n", "\n## ", []string{"lint.yml"}, nil},
		{"pr-verdict.yml's and release.yml's under Getting started, step 3", "\n**3. ", "\n## ",
			[]string{"pr-verdict.yml", "release.yml"}, []string{"lint.yml"}},
	}
	for _, h := range homes {
		if !strings.Contains(readmeCallers, h.pointer) {
			t.Errorf("readmeCallers = %q, which never says %q", readmeCallers, h.pointer)
		}
		sect := section(h.from, h.to)
		for _, reusable := range h.holds {
			if !strings.Contains(sect, uses+reusable+"@") {
				t.Errorf("README's section from %q holds no %s caller, and the fix sends a reader there", h.from, reusable)
			}
		}
		for _, reusable := range h.lacks {
			if strings.Contains(sect, uses+reusable+"@") {
				t.Errorf("README's section from %q holds a %s caller: the fix names another home for it", h.from, reusable)
			}
		}
	}
	if install := section("\n## Install\n", "\n## "); !strings.Contains(install, "**GitHub Actions**") {
		t.Errorf("README's Install has no **GitHub Actions** paragraph, the one the fix names")
	}
}

// TestAbsentWorkflowsDirSplitsOnRootProvenance pins the t-wzsw decision for
// all three local caller-side checks at once: under a git-named root an
// absent .github/workflows is an observed absence (pass — a fresh repository
// can reach doctor exit 0 before wiring CI), while under a bare "." it stays
// unknown, because a wrong working directory reads exactly the same.
func TestAbsentWorkflowsDirSplitsOnRootProvenance(t *testing.T) {
	checks := map[string]func(string, bool) Check{
		"workflow-glyph-pins":         func(r string, v bool) Check { return pinsAt(r, v, nil, nil) },
		"workflow-caller-permissions": func(r string, v bool) Check { return permsAt(r, v, "dev") },
		"workflow-caller-inputs":      func(r string, v bool) Check { return inputsAt(r, v, "dev") },
	}
	for name, fn := range checks {
		t.Run(name, func(t *testing.T) {
			if c := fn(t.TempDir(), true); c.Status != StatusPass {
				t.Errorf("verified root, absent dir: status = %s, want %s (observed %q)", c.Status, StatusPass, c.Observed)
			}
			if c := fn(t.TempDir(), false); c.Status != StatusUnknown {
				t.Errorf("unverified root, absent dir: status = %s, want %s (observed %q)", c.Status, StatusUnknown, c.Observed)
			}
		})
	}
}

// TestUnlistableWorkflowsDirRemedyNamesTheCause holds the could-not-run arms
// of a workflows listing to the remedy of their cause. Without a git-named top
// level the remedy is a checkout — and only that: outside one doctor does not
// start without --repo, so the flag is no advice. Under one, doctor already
// reads that root from any subdirectory, so "the repository root" names a
// cause that is not there: a listing refused for permissions is the
// directory's permissions, and anything else at the path (a regular file
// here) must become a listable directory — the split checkConfig draws for
// glyph.toml. Each arm's Message is each check's own account of what the
// unread directory costs, held to the byte: the pin check continues the
// git-named arm's clause where the caller checks start a sentence.
func TestUnlistableWorkflowsDirRemedyNamesTheCause(t *testing.T) {
	const outside = "re-run from inside a git checkout of the repository being diagnosed"
	const refused = "fix the directory's permissions and re-run"
	const noRoot = "doctor reads the LOCAL checkout for this check, and git could not name one here. "
	const unread = "the checkout's workflows were never read"
	perms := "A caller granting less than its reusable declares dies as startup_failure before any job — unverified here, not verified"
	inputs := "A caller omitting a required input dies as startup_failure before any job — unverified here, not verified"
	checks := map[string]struct {
		run                     func(string, bool) Check
		outsideMsg, verifiedMsg string
	}{
		idWorkflowPinned: {func(r string, v bool) Check { return pinsAt(r, v, nil, nil) },
			noRoot + "If this repository genuinely has no workflows there is nothing pinned and nothing to drift — but that is unverified, not verified",
			unread + ", so whatever they pin is unverified, not verified"},
		idCallerPerms:  {func(r string, v bool) Check { return permsAt(r, v, "dev") }, noRoot + perms, unread + ". " + perms},
		idCallerInputs: {func(r string, v bool) Check { return inputsAt(r, v, "dev") }, noRoot + inputs, unread + ". " + inputs},
	}
	for id, tc := range checks {
		t.Run(id, func(t *testing.T) {
			check := func(arm string, c Check, fix, msg string) {
				t.Helper()
				if c.Status != StatusUnknown || c.Fix != fix {
					t.Errorf("%s: status %s, fix %q — want %s and %q", arm, c.Status, c.Fix, StatusUnknown, fix)
				}
				if c.Message != msg {
					t.Errorf("%s: message %q, want %q", arm, c.Message, msg)
				}
				if s := c.Message + " " + c.Fix; strings.Contains(s, "repository root") {
					t.Errorf("%s: %q sends the user to the repository root, which doctor finds from any subdirectory", arm, s)
				}
			}

			check("no git-named root", tc.run(t.TempDir(), false), outside, tc.outsideMsg)

			root := checkoutAt(t, map[string]string{".github/workflows": "not a directory\n"})
			check("a regular file at the workflows path", tc.run(root, true),
				"make "+filepath.Join(root, ".github", "workflows")+" a directory that can be listed, then re-run", tc.verifiedMsg)

			root = checkoutAt(t, map[string]string{".github/workflows/": ""})
			lockDir(t, filepath.Join(root, ".github", "workflows"))
			check("an unlistable directory under a git-named root", tc.run(root, true), refused, tc.verifiedMsg)
		})
	}
}

// lockDir makes dir unlistable, skipping the test where mode 000 does not stop
// a listing (root, or a filesystem that ignores modes).
func lockDir(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if _, err := os.ReadDir(dir); err == nil {
		t.Skip("this filesystem (or a root-equivalent uid) ignores mode 000, so an unlistable directory cannot be staged")
	}
}

// TestCallerChecksJudgeACallHoweverItIsSpelled holds the three caller checks
// to one verdict for one call: each row spells the control's job another way
// YAML reads as the same mapping, and each check must answer it as it answers
// the control, which all three fail. Under the line reader this replaced every
// row was could-not-run or — the two quote rows, K1 and z22 — a pass over a
// call nobody read: a flow-mapped job, an anchor, a tag, an alias, an explicit
// key, a value on the line below its key.
func TestCallerChecksJudgeACallHoweverItIsSpelled(t *testing.T) {
	requiringInstallNotes(t)
	const call = "akira-toriyama/glyph/.github/workflows/release.yml@" + callerPin
	const head = "on: push\npermissions:\n  contents: read\n"
	control := head + "jobs:\n  r:\n    uses: " + call + "\n    with:\n      binary: probe\n"
	cfg := loaded(t, packagesConfig("camp"))
	checks := map[string]func(string) Check{
		idCallerPerms:    func(r string) Check { return permsAt(r, true, "dev") },
		idCallerInputs:   func(r string) Check { return inputsAt(r, true, "dev") },
		idCallerArtifact: func(r string) Check { return artifactAt(r, cfg) },
	}
	at := func(id, body string) Check {
		return checks[id](checkoutAt(t, map[string]string{".github/workflows/w.yml": body}))
	}
	for id := range checks {
		if c := at(id, control); c.Status != StatusFail {
			t.Fatalf("%s: the control is %s (%q), so no row can tell a read call from a skipped one", id, c.Status, c.Observed)
		}
	}
	with := "    with:\n      binary: probe\n"
	tests := []struct{ name, body string }{
		{"a flow-mapped job", head + "jobs:\n  r: {uses: " + call + ", with: {binary: probe}}\n"},
		{"a flow-mapped job over several lines", head + "jobs:\n  r: {\n    uses: " + call + ",\n    with: {\n      binary: probe } }\n"},
		{"K1 a flow-mapped job behind an escaped quote", head + "jobs:\n  r: {name: \"a \\\" #b\", uses: " + call + ", with: {binary: probe}}\n"},
		{"z22 a flow-mapped job behind a plain apostrophe", head + "jobs:\n  r: {name: don't, if: 'x #y', uses: " + call + ", with: {binary: probe}}\n"},
		{"an anchored value", head + "jobs:\n  r:\n    uses: &u " + call + "\n" + with},
		{"a tagged value", head + "jobs:\n  r:\n    uses: !!str " + call + "\n" + with},
		{"an alias of an anchor under env", head + "env:\n  U: &u " + call + "\njobs:\n  r:\n    uses: *u\n" + with},
		{"an explicit key", head + "jobs:\n  r:\n    ? uses\n    : " + call + "\n" + with},
		{"a quoted key", head + "jobs:\n  r:\n    \"uses\": " + call + "\n    \"with\":\n      \"binary\": probe\n"},
		{"a block scalar value", head + "jobs:\n  r:\n    uses: >-\n      " + call + "\n" + with},
		{"a value on the line below its anchor", head + "jobs:\n  r:\n    uses: &u\n      " + call + "\n" + with},
		{"with: an alias", head + "env:\n  W: &w {binary: probe}\njobs:\n  r:\n    uses: " + call + "\n    with: *w\n"},
		{"with: above its uses:", head + "jobs:\n  r:\n" + with + "    uses: " + call + "\n"},
		{"the job an alias repeats is one call, read at its anchor", head + "jobs:\n  r: &j\n    uses: " + call + "\n" + with + "  s: *j\n"},
		{"flow-form permissions", "on: push\npermissions: {contents: read}\njobs:\n  r:\n    uses: " + call + "\n" + with},
		{"CRLF line endings", crlf(control)},
	}
	for _, tt := range tests {
		for id := range checks {
			want, got := at(id, control), at(id, tt.body)
			if got.Status != want.Status || got.Observed != want.Observed || !slices.Equal(got.Details, want.Details) {
				t.Errorf("%s, %s: %s %q %v — want the control's %s %q %v", tt.name, id, got.Status, got.Observed, got.Details, want.Status, want.Observed, want.Details)
			}
		}
	}
}
