package doctor

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// caller renders a minimal workflow that calls one glyph reusable with the
// given permissions block spliced in verbatim ("" omits the block entirely —
// which is not the same as an empty one, and the check treats them
// differently on purpose).
func caller(reusable, permissions string) string {
	b := "name: caller\non:\n  pull_request:\n"
	if permissions != "" {
		b += permissions + "\n"
	}
	return b + "jobs:\n  j:\n    uses: akira-toriyama/glyph/.github/workflows/" + reusable + "@v4.2.0\n"
}

// TestReusableNeedsMatchTheShippedWorkflows holds the requirements table to
// the reusables it describes. The table says what a CALLER must grant; the
// authority on that is what each shipped workflow actually declares (workflow
// level plus job-level elevation — GitHub's startup gate enforces the union).
// A grant added to a reusable without a row here would ship a check that
// blesses callers the new grant breaks; this test turns that into a red diff
// instead. callerGrants is deliberately the reader on both sides, so the
// comparison cannot drift from the parser the check itself uses.
func TestReusableNeedsMatchTheShippedWorkflows(t *testing.T) {
	for reusable, row := range reusableNeeds {
		body, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", reusable))
		if err != nil {
			t.Fatalf("reading the shipped reusable: %v", err)
		}
		declared, seen := callerGrants(string(body))
		if !seen {
			t.Fatalf("%s declares no permissions at all — the table row is fiction", reusable)
		}
		if fmt.Sprint(declared) != fmt.Sprint(needsOf(row)) {
			t.Errorf("%s declares %v but reusableNeeds says %v — the check now blesses callers GitHub refuses (or reds ones it accepts). "+
				"Update the row, and move its After to the newest release tag: every release so far declared otherwise",
				reusable, declared, needsOf(row))
		}
	}
}

// needsOf renders a row's needs as the grant map callerGrants produces.
func needsOf(row permRow) map[string]string {
	want := map[string]string{}
	for _, n := range row.Needs {
		want[n.Scope] = n.Level
	}
	return want
}

// TestCallerPermissionsOutcomes walks the verdicts over real files: the
// measured startup_failure shape (a lint caller granting only contents:
// read, .github#186), each reusable's own requirement, the deliberate
// not-judged case, and the grant spellings GitHub accepts.
func TestCallerPermissionsOutcomes(t *testing.T) {
	tests := []struct {
		name       string
		files      map[string]string
		want       Status
		wantDetail string // substring of one Details row when failing
	}{
		{
			name:  "the measured incident: a lint caller granting only contents: read",
			files: map[string]string{".github/workflows/commit-lint.yml": caller("lint.yml", "permissions:\n  contents: read")},
			want:  StatusFail, wantDetail: "pull-requests: read",
		},
		{
			name:  "the distributed lint stub passes",
			files: map[string]string{".github/workflows/commit-lint.yml": caller("lint.yml", "permissions:\n  contents: read\n  pull-requests: read")},
			want:  StatusPass,
		},
		{
			name:  "a release caller must grant contents: write, read is the same death",
			files: map[string]string{".github/workflows/release.yml": caller("release.yml", "permissions:\n  contents: read")},
			want:  StatusFail, wantDetail: "contents: write",
		},
		{
			name:  "a pr-verdict caller granting pull-requests: read is short of the comment write",
			files: map[string]string{".github/workflows/version-preview.yml": caller("pr-verdict.yml", "permissions:\n  contents: read\n  pull-requests: read")},
			want:  StatusFail, wantDetail: "pull-requests: write",
		},
		{
			name:  "no permissions block is not judged — the repository default decides, and this file cannot see it",
			files: map[string]string{".github/workflows/commit-lint.yml": caller("lint.yml", "")},
			want:  StatusPass,
		},
		{
			name:  "write covers read, and a flow mapping is a block",
			files: map[string]string{".github/workflows/release.yml": caller("release.yml", "permissions: { contents: write, pull-requests: read }")},
			want:  StatusPass,
		},
		{
			name:  "read-all covers every read but no write",
			files: map[string]string{".github/workflows/release.yml": caller("release.yml", "permissions: read-all")},
			want:  StatusFail, wantDetail: "contents: write",
		},
		{
			name:  "a job-level grant counts — GitHub accepts it, so redding it would cry wolf",
			files: map[string]string{".github/workflows/commit-lint.yml": "name: c\non:\n  pull_request:\njobs:\n  j:\n    permissions:\n      contents: read\n      pull-requests: read\n    uses: akira-toriyama/glyph/.github/workflows/lint.yml@v4.2.0\n"},
			want:  StatusPass,
		},
		{
			name:  "a heredoc that WRITES a permissions block grants nothing — the fleet-sync trap, again",
			files: map[string]string{".github/workflows/fleet-sync.yml": "name: f\non:\n  pull_request:\npermissions:\n  contents: read\njobs:\n  j:\n    uses: akira-toriyama/glyph/.github/workflows/lint.yml@v4.2.0\n  w:\n    runs-on: ubuntu-latest\n    steps:\n      - run: |\n          cat > stub.yml <<'YAML'\n          permissions:\n            pull-requests: read\n          YAML\n"},
			want:  StatusFail, wantDetail: "pull-requests: read",
		},
		{
			name:  "a permissions scalar spelled as a block scalar is not a block granting nothing",
			files: map[string]string{".github/workflows/commit-lint.yml": caller("lint.yml", "permissions: >-\n  read-all")},
			want:  StatusPass,
		},
		{
			name:  "a checkout with no glyph reusable caller has nothing to judge",
			files: map[string]string{".github/workflows/ci.yml": "name: ci\non:\n  pull_request:\npermissions:\n  contents: read\njobs:\n  t:\n    runs-on: ubuntu-latest\n    steps:\n      - run: \"true\"\n"},
			want:  StatusPass,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := permsAt(checkoutAt(t, tt.files), true, "dev")
			if c.Status != tt.want {
				t.Fatalf("status = %s, want %s\nobserved: %s\ndetails: %v", c.Status, tt.want, c.Observed, c.Details)
			}
			if tt.wantDetail != "" {
				found := false
				for _, d := range c.Details {
					if strings.Contains(d, tt.wantDetail) {
						found = true
					}
				}
				if !found {
					t.Errorf("no detail names the missing grant %q: %v", tt.wantDetail, c.Details)
				}
			}
			if tt.want == StatusFail && !strings.Contains(c.Message, "startup_failure") {
				t.Errorf("the failure must name the startup death the caller will hit, got %q", c.Message)
			}
		})
	}
}

// TestCallerGrantsReadPastABlockScalarLevel: a scope whose level is written as
// a block scalar (`actions: >-` over `read`) leaves the permissions mapping
// open, as YAML reads it, so the grants after it count. A reader that ends
// the mapping at that key reads this lint caller as granting neither
// contents nor pull-requests and fails a caller GitHub starts. Not pinned
// here: the folded level itself is read as no grant.
func TestCallerGrantsReadPastABlockScalarLevel(t *testing.T) {
	body := caller("lint.yml", "permissions:\n  actions: >-\n    read\n  contents: read\n  pull-requests: read")
	if grants, seen := callerGrants(body); !seen || grants["contents"] != "read" || grants["pull-requests"] != "read" {
		t.Errorf("callerGrants = %v (block seen %t), want contents and pull-requests read past the block scalar", grants, seen)
	}
	if c := permsAt(checkoutAt(t, map[string]string{".github/workflows/commit-lint.yml": body}), true, "dev"); c.Status != StatusPass {
		t.Errorf("status = %s, want %s (observed %q, details %v)", c.Status, StatusPass, c.Observed, c.Details)
	}
}

// TestCallerChecksNeverPassOverAnUnreadableFile pins t-fdd8 (3) for both caller
// checks. A caller file the check could not read was skipped with `continue`,
// so chmod 000 on the one caller turned a measured fail into "no workflow in
// this checkout calls a glyph reusable … observed — not assumed": a positive
// claim about bytes nobody saw. A reader branching on the check id (the
// report's API) took that as the startup-death question answered. Unread
// bytes are unknown; a defect observed in a file that WAS read still fails.
func TestCallerChecksNeverPassOverAnUnreadableFile(t *testing.T) {
	// Fails both checks when readable: release needs contents: write and,
	// under the fixture table, the install-notes input, and this caller
	// gives neither.
	requiringInstallNotes(t)
	const starved = "name: c\non:\n  push:\npermissions:\n  contents: read\njobs:\n  r:\n" +
		"    uses: akira-toriyama/glyph/.github/workflows/release.yml@v4.2.0\n"
	checks := map[string]func(string, bool) Check{
		idCallerPerms:  func(r string, v bool) Check { return permsAt(r, v, "dev") },
		idCallerInputs: func(r string, v bool) Check { return inputsAt(r, v, "dev") },
	}
	for id, check := range checks {
		t.Run(id, func(t *testing.T) {
			// Positive control: the fixture is a finding when it can be read,
			// so the unknown below is earned by the unread bytes alone.
			if c := check(checkoutAt(t, map[string]string{".github/workflows/release.yml": starved}), true); c.Status != StatusFail {
				t.Fatalf("readable starved caller: status = %s, want %s (observed %q) — the fixture no longer exercises a finding", c.Status, StatusFail, c.Observed)
			}

			root := checkoutAt(t, map[string]string{".github/workflows/release.yml": starved})
			locked := filepath.Join(root, ".github", "workflows", "release.yml")
			lockFile(t, locked)
			c := check(root, true)
			if c.Status != StatusUnknown {
				t.Fatalf("unreadable caller alone: status = %s, want %s (observed %q)", c.Status, StatusUnknown, c.Observed)
			}
			if n := strings.Count(strings.Join(c.Details, "\n"), locked); n != 1 {
				t.Errorf("details %v name the unread file %s %d times, want once — the read error already carries it", c.Details, locked, n)
			}
			if want := "a workflow file could not be read: "; !strings.HasPrefix(strings.Join(c.Details, "\n"), want) {
				t.Errorf("details %v, want the one line every workflow check gives an unread file, %q — what failed is the read, not the file's role", c.Details, want)
			}

			root = checkoutAt(t, map[string]string{".github/workflows/release.yml": starved, ".github/workflows/other.yml": starved})
			lockFile(t, filepath.Join(root, ".github", "workflows", "other.yml"))
			if c := check(root, true); c.Status != StatusFail {
				t.Errorf("a finding beside an unreadable file: status = %s, want %s — a defect observed outranks a file unread (observed %q)", c.Status, StatusFail, c.Observed)
			}
		})
	}
}

// TestCallerChecksNeverPassOverAnUnreadGlyphCall holds the three caller checks
// to the grade a with: they cannot read gets (#363): a glyph reference
// scanUses does not read is could-not-run in each, naming the file and line.
// reusablesCalled dropped it, so where it was the file's only call every check
// passed as if nothing called glyph. A call that was read keeps its verdict.
func TestCallerChecksNeverPassOverAnUnreadGlyphCall(t *testing.T) {
	requiringInstallNotes(t)
	// A flow mapping nesting a flow value is a spelling scanUses does not read.
	const unread = "on: push\npermissions:\n  contents: read\njobs:\n" +
		"  c: {uses: akira-toriyama/glyph/.github/workflows/lint.yml@v0.10.1, with: {a: 1}}\n"
	// Fails all three when read: release needs contents: write and, under the
	// fixture table, install-notes, and binary is an artifact input.
	const read = "name: c\non:\n  push:\npermissions:\n  contents: read\njobs:\n  r:\n" +
		"    uses: akira-toriyama/glyph/.github/workflows/release.yml@v4.2.0\n    with:\n      binary: probe\n"
	checks := map[string]func(string) Check{
		idCallerPerms:    func(r string) Check { return permsAt(r, true, "dev") },
		idCallerInputs:   func(r string) Check { return inputsAt(r, true, "dev") },
		idCallerArtifact: func(r string) Check { return artifactAt(r, true, loaded(t, packagesConfig("camp"))) },
	}
	line := ".github/workflows/c.yml:5 holds a " + glyphRepo + " reference doctor does not read"
	for id, check := range checks {
		t.Run(id, func(t *testing.T) {
			c := check(checkoutAt(t, map[string]string{".github/workflows/c.yml": unread}))
			if c.Status != StatusUnknown {
				t.Fatalf("an unread glyph call alone: status = %s, want %s (observed %q, details %v)", c.Status, StatusUnknown, c.Observed, c.Details)
			}
			if !slices.ContainsFunc(c.Details, func(d string) bool { return strings.HasPrefix(d, line) }) {
				t.Errorf("details %v never name the call, %q", c.Details, line)
			}
			if want := "1 " + glyphRepo + " reference(s) whose uses: doctor does not read; "; !strings.HasPrefix(c.Observed, want) {
				t.Errorf("observed = %q, want it to open %q", c.Observed, want)
			}
			if !strings.Contains(c.Message, "unverified here, not verified") || c.Fix != callerUnreadFix {
				t.Errorf("message %q / fix %q: want it to say it verified nothing, and the fix %q", c.Message, c.Fix, callerUnreadFix)
			}
			if strings.Contains(c.Fix, "{") {
				t.Errorf("fix %q offers a flow mapping, over which this check is could-not-run itself", c.Fix)
			}

			c = check(checkoutAt(t, map[string]string{".github/workflows/c.yml": unread, ".github/workflows/release.yml": read}))
			if c.Status != StatusFail || !slices.ContainsFunc(c.Details, func(d string) bool { return strings.HasPrefix(d, line) }) {
				t.Errorf("a read finding beside an unread call: status = %s, details %v — want fail, naming the unread call too", c.Status, c.Details)
			}
		})
	}
}

// TestCallerChecksNameTheUsesKeyWayOut holds the caller checks' fix to the
// lines they name: a Keyed one, text a step runs that spells a uses: key (z5),
// gets callerKeyUnreadFix, which holds of an unkeyed line beside it too (z5m);
// an unkeyed line alone keeps callerUnreadFix. Neither offers a flow mapping.
func TestCallerChecksNameTheUsesKeyWayOut(t *testing.T) {
	const z5 = "on: push\njobs:\n  call:\n    runs-on: ubuntu-latest\n    steps:\n" +
		"      - run: 'echo \"uses: akira-toriyama/glyph/.github/workflows/lint.yml@main\"'\n"
	const anchored = "      - uses: &a akira-toriyama/glyph/.github/workflows/lint.yml@main\n"
	checks := map[string]func(string) Check{
		idCallerPerms:    func(r string) Check { return permsAt(r, true, "dev") },
		idCallerInputs:   func(r string) Check { return inputsAt(r, true, "dev") },
		idCallerArtifact: func(r string) Check { return artifactAt(r, true, loaded(t, packagesConfig("camp"))) },
	}
	for _, tt := range []struct{ name, body, fix string }{
		{"z5", z5, callerKeyUnreadFix},
		{"z5m", z5 + anchored, callerKeyUnreadFix},
		{"unkeyed", "on: push\njobs:\n  call:\n    runs-on: ubuntu-latest\n    steps:\n" + anchored, callerUnreadFix},
	} {
		for id, check := range checks {
			c := check(checkoutAt(t, map[string]string{".github/workflows/w.yml": tt.body}))
			if c.Status != StatusUnknown || c.Fix != tt.fix || strings.Contains(c.Fix, "{") {
				t.Errorf("%s %s: status %s, fix %q; want unknown, fix %q", tt.name, id, c.Status, c.Fix, tt.fix)
			}
		}
	}
}

// TestCallerChecksNeverJudgeAFlowMappedJob holds the caller checks to the
// shapes their readers read: callerGrants and jobWith find a job's keys in
// block form only, so a call scanUses read out of a flow mapping is
// could-not-run in each, whatever the mapping holds — handed to them, a
// flow-mapped write-all caller failed as granting nothing while its block
// twin passed. The pin check keeps judging the flow-mapped ref.
func TestCallerChecksNeverJudgeAFlowMappedJob(t *testing.T) {
	const head = "on: push\npermissions: {contents: read}\njobs:\n"
	const lint = "akira-toriyama/glyph/.github/workflows/lint.yml@v6.1.0"
	block := head + "  c:\n    uses: " + lint + "\n    permissions: write-all\n"
	flows := []struct {
		name, body, line string
	}{
		{"with its permissions", head + "  c: {uses: " + lint + ", permissions: write-all}\n", "c.yml:4"},
		{"alone, no permissions block in the file", "on: push\njobs:\n  c: {uses: " + lint + "}\n", "c.yml:3"},
	}
	checks := map[string]func(string) Check{
		idCallerPerms:  func(r string) Check { return permsAt(r, true, "dev") },
		idCallerInputs: func(r string) Check { return inputsAt(r, true, "dev") },
	}
	for id, check := range checks {
		t.Run(id, func(t *testing.T) {
			if c := check(checkoutAt(t, map[string]string{".github/workflows/c.yml": block})); c.Status != StatusPass {
				t.Fatalf("the block twin: status = %s, want %s (observed %q, details %v)", c.Status, StatusPass, c.Observed, c.Details)
			}
			for _, tt := range flows {
				c := check(checkoutAt(t, map[string]string{".github/workflows/c.yml": tt.body}))
				assertFlowCall(t, tt.name, c, ".github/workflows/"+tt.line+" calls lint.yml@v6.1.0 from a job written as a flow mapping")
			}
		})
	}
	t.Run(idCallerArtifact, func(t *testing.T) {
		const release = "akira-toriyama/glyph/.github/workflows/release.yml@v4.2.0"
		cfg := loaded(t, packagesConfig("camp"))
		if c := artifactAt(checkoutAt(t, map[string]string{".github/workflows/r.yml": "on: push\njobs:\n  r:\n    uses: " + release + "\n"}), true, cfg); c.Status != StatusPass {
			t.Fatalf("the block twin: status = %s, want %s (observed %q, details %v)", c.Status, StatusPass, c.Observed, c.Details)
		}
		c := artifactAt(checkoutAt(t, map[string]string{".github/workflows/r.yml": "on: push\njobs:\n  r: {uses: " + release + "}\n"}), true, cfg)
		assertFlowCall(t, "a release.yml call", c, ".github/workflows/r.yml:3 calls release.yml@v4.2.0 from a job written as a flow mapping")
	})
	moving := "on: push\njobs:\n  c: {uses: akira-toriyama/glyph/.github/workflows/lint.yml@main}\n"
	if c := checkWorkflowPins("/r", true, []workflowFile{{Name: "c.yml", Body: moving}}, nil, nil, nil); c.Status != StatusFail {
		t.Errorf("workflow-glyph-pins over a flow-mapped call at a moving ref: status = %s, want %s (observed %q)", c.Status, StatusFail, c.Observed)
	}
}

func assertFlowCall(t *testing.T, name string, c Check, line string) {
	t.Helper()
	if c.Status != StatusUnknown {
		t.Errorf("%s: status = %s, want %s (observed %q, details %v)", name, c.Status, StatusUnknown, c.Observed, c.Details)
		return
	}
	if !slices.ContainsFunc(c.Details, func(d string) bool { return strings.HasPrefix(d, line) }) {
		t.Errorf("%s: details %v never name the call, %q", name, c.Details, line)
	}
	if want := "1 glyph reusable call(s) in a job written as a flow mapping; "; !strings.HasPrefix(c.Observed, want) || c.Fix != flowCallFix {
		t.Errorf("%s: observed %q / fix %q: want it to open %q, and the fix %q", name, c.Observed, c.Fix, want, flowCallFix)
	}
}

// TestCallerPermissionsWeighsAnUnreadCallBeforeTheExemption holds the order
// inside workflow-caller-permissions: a glyph call doctor did not read is
// could-not-run before the no-permissions-block exemption is considered —
// considered first, a file whose only call was unread passed as "no workflow
// in this checkout calls a glyph reusable", also where its only permissions
// block sat inside the unread mapping. A block-less caller whose call was read
// keeps the exemption's pass.
func TestCallerPermissionsWeighsAnUnreadCallBeforeTheExemption(t *testing.T) {
	const lint = "akira-toriyama/glyph/.github/workflows/lint.yml@v0.10.1"
	for name, body := range map[string]string{
		"no permissions block":                    "on: push\njobs:\n  c: {uses: " + lint + ", with: {a: 1}}\n",
		"its only permissions inside the mapping": "on: push\njobs:\n  c: {uses: " + lint + ", permissions: {contents: read}, with: {a: 1}}\n",
	} {
		c := permsAt(checkoutAt(t, map[string]string{".github/workflows/c.yml": body}), true, "dev")
		if c.Status != StatusUnknown || !strings.HasPrefix(c.Observed, "1 "+glyphRepo+" reference(s) whose uses: doctor does not read; ") {
			t.Errorf("%s: status = %s, observed %q — want %s over the unread call", name, c.Status, c.Observed, StatusUnknown)
		}
	}
	c := permsAt(checkoutAt(t, map[string]string{".github/workflows/c.yml": "on: push\njobs:\n  c:\n    uses: " + lint + "\n"}), true, "dev")
	if c.Status != StatusPass {
		t.Errorf("a block-less caller whose call was read: status = %s, want the exemption's %s (observed %q)", c.Status, StatusPass, c.Observed)
	}
}

// TestCallerChecksLeaveAnUnreadStepActionToThePinCheck: an unread glyph line
// whose reference is whole and names no .github/workflows/ path is a step's
// action reference, which calls no reusable — the caller checks judge the
// checkout as if the line were absent, and only workflow-glyph-pins is
// could-not-run over it.
func TestCallerChecksLeaveAnUnreadStepActionToThePinCheck(t *testing.T) {
	const steps = "on: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n"
	without := steps + "      - run: true\n"
	cfg := loaded(t, packagesConfig("camp"))
	checks := map[string]func(string) Check{
		idCallerPerms:    func(r string) Check { return permsAt(r, true, "dev") },
		idCallerInputs:   func(r string) Check { return inputsAt(r, true, "dev") },
		idCallerArtifact: func(r string) Check { return artifactAt(r, true, cfg) },
	}
	for name, body := range map[string]string{
		"a value below an empty uses:": steps + "      - uses:\n          akira-toriyama/glyph@main\n",
		"a step's nested flow mapping": steps + "      - {uses: akira-toriyama/glyph@main, with: {a: 1}}\n",
	} {
		for id, check := range checks {
			want := check(checkoutAt(t, map[string]string{".github/workflows/w.yml": without}))
			got := check(checkoutAt(t, map[string]string{".github/workflows/w.yml": body}))
			if got.Status != want.Status || got.Observed != want.Observed || len(got.Details) != 0 {
				t.Errorf("%s, %s: %s %q %v — want it judged as without the line: %s %q", name, id, got.Status, got.Observed, got.Details, want.Status, want.Observed)
			}
		}
		if c := checkWorkflowPins("/r", true, []workflowFile{{Name: "w.yml", Body: body}}, nil, nil, nil); c.Status != StatusUnknown {
			t.Errorf("%s: workflow-glyph-pins status = %s, want %s (observed %q)", name, c.Status, StatusUnknown, c.Observed)
		}
	}
}

// TestUnresolvedUsesIsCouldNotRunNeverAbsent holds the glyph references
// scanUses does not read: could-not-run in workflow-glyph-pins, naming the
// file and the line, never zero references over a moving ref. The n rows but
// n07 are the spellings a uses: line's own arm reports (glyph-test-2 PR #33,
// 2026-11-24): an anchor or a tag on the value, at step and at job level, an
// explicit `? uses` key and an anchor in a flow-mapped step. Every other row
// is the rule's — a reference neither read nor accounted for is unread,
// whatever its spelling: the value on a line after its uses key's line (c1 to
// c6 and k3, each run by Actions, glyph-test-2 PR #34, and each zero
// references before) and a reference on an anchored node, which is where an
// alias is reported since none is resolved (n07, f11m, x3). A job-level one,
// or one whose line does not hold the reference whole, is could-not-run in
// the caller checks too; a step's leaves them judged as a checkout without
// it. An alias of another action's anchor reports nothing, a plain scalar's
// `&co` between the two included (f10).
func TestUnresolvedUsesIsCouldNotRunNeverAbsent(t *testing.T) {
	const steps = "on: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n"
	const lint = "akira-toriyama/glyph/.github/workflows/lint.yml@main"
	const install = "akira-toriyama/glyph/.github/actions/install@main"
	without := steps + "    steps:\n      - run: true\n"
	cfg := loaded(t, packagesConfig("camp"))
	checks := map[string]func(string) Check{
		idCallerPerms:    func(r string) Check { return permsAt(r, true, "dev") },
		idCallerInputs:   func(r string) Check { return inputsAt(r, true, "dev") },
		idCallerArtifact: func(r string) Check { return artifactAt(r, true, cfg) },
	}
	tests := []struct {
		name, body string
		line       int
		call       bool // the caller checks are could-not-run over it too
	}{
		{"n05 an anchor on a step value", steps + "    steps:\n      - uses: &g akira-toriyama/glyph@main\n", 6, false},
		{"n06 a tag on a step value", steps + "    steps:\n      - uses: !!str akira-toriyama/glyph@main\n", 6, false},
		{"n07 an alias of an env anchor, at the anchor's line", steps + "    env:\n      G: &g akira-toriyama/glyph@main\n    steps:\n      - uses: *g\n", 6, false},
		{"n08 an anchor on a job value", "on: push\njobs:\n  c:\n    uses: &g " + lint + "\n", 4, true},
		{"n26 an anchor in a flow-mapped step", steps + "    steps:\n      - {uses: &g akira-toriyama/glyph@main}\n", 6, false},
		{"n34 an explicit key", steps + "    steps:\n      - ? uses\n        : akira-toriyama/glyph@main\n", 6, false},
		{"n36 a tag on a job value", "on: push\njobs:\n  c:\n    uses: !!str " + lint + "\n", 4, true},
		{"an alias of a job's anchored call, at the anchor's line", "on: push\njobs:\n  b:\n    uses: &w " + lint + "\n  c:\n    uses: *w\n", 4, true},
		{"an alias of an anchor whose value is below it, at the value's line", "on: push\nenv:\n  W: &w\n    " + lint + "\njobs:\n  c:\n    uses: *w\n", 4, true},
		{"an explicit quoted key at job level", "on: push\njobs:\n  c:\n    ? 'uses'\n    : " + lint + "\n", 4, true},
		{"an anchor on a value naming the repository alone", steps + "    steps:\n      - uses: &g akira-toriyama/glyph\n", 6, true},
		{"c1 a step value below its anchor", steps + "    steps:\n      - uses: &co\n          " + install + "\n", 7, false},
		{"c2 a step value below its tag", steps + "    steps:\n      - uses: !!str\n          " + install + "\n", 7, false},
		{"c3 a step value below a tagged block header", steps + "    steps:\n      - uses: !!str >-\n          " + install + "\n", 7, false},
		{"c4 a step value below an anchored block header", steps + "    steps:\n      - uses: &co >-\n          " + install + "\n", 7, false},
		{"c5 a step value below an explicit key's colon", steps + "    steps:\n      - ? uses\n        :\n          " + install + "\n", 8, false},
		{"c6 a step value below an explicit key's block header", steps + "    steps:\n      - ? uses\n        : >-\n          " + install + "\n", 8, false},
		{"k3 a job value below its anchor", "on: push\njobs:\n  c:\n    uses: &w\n      " + lint + "\n", 5, true},
		{"f11m an env anchor a plain scalar's &g follows", "on: push\nenv:\n  G: &g " + install + "\n" + steps[len("on: push\n"):] + "    steps:\n      - run: echo &g done\n      - uses: *g\n", 3, false},
		{"x3 an anchor in a flow-mapped env", "on: push\nenv: {G: &g " + install + "}\n" + steps[len("on: push\n"):] + "    steps:\n      - {uses: *g}\n", 2, false},
		{"an anchored list item", steps + "    strategy:\n      matrix:\n        act:\n          - &g " + install + "\n    steps:\n      - uses: *g\n", 8, false},
		{"an anchored block header under env", "on: push\nenv:\n  G: &g >-\n    " + install + "\n" + steps[len("on: push\n"):] + "    steps:\n      - uses: *g\n", 4, false},
		{"p3 a uses: line in the text under an anchored literal header", "on: push\nenv:\n  G: &g |\n    uses: " + install + "\n" + steps[len("on: push\n"):] + "    steps:\n      - run: true\n", 4, false},
		{"p4 an anchor, then a tag, before the header", "on: push\nenv:\n  G: &g !!str >-\n    " + install + "\n" + steps[len("on: push\n"):] + "    steps:\n      - run: true\n", 4, false},
		{"t1 a quote behind a tag, a # inside it, before a flow step's uses", steps + "    steps:\n      - {name: !!str 'x #y', uses: " + install + "}\n", 6, false},
		{"t4 a quote behind a tag, a # inside it, before a flow job's uses", "on: push\njobs:\n  call: {name: !!str 'x #y', uses: " + lint + "}\n", 3, true},
		{"p5 a tag, then an anchor, before the header", "on: push\nenv:\n  G: !!str &g >-\n    " + install + "\n" + steps[len("on: push\n"):] + "    steps:\n      - run: true\n", 4, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			at := fmt.Sprintf(".github/workflows/w.yml:%d ", tt.line)
			c := checkWorkflowPins("/r", true, []workflowFile{{Name: "w.yml", Body: tt.body}}, nil, nil, nil)
			if c.Status != StatusUnknown || !slices.ContainsFunc(c.Details, func(d string) bool { return strings.HasPrefix(d, at) }) {
				t.Errorf("workflow-glyph-pins: %s %q %v — want %s naming %q", c.Status, c.Observed, c.Details, StatusUnknown, at)
			}
			for id, check := range checks {
				got := check(checkoutAt(t, map[string]string{".github/workflows/w.yml": tt.body}))
				if tt.call {
					if got.Status != StatusUnknown || !slices.ContainsFunc(got.Details, func(d string) bool { return strings.HasPrefix(d, at) }) {
						t.Errorf("%s: %s %q %v — want %s naming %q", id, got.Status, got.Observed, got.Details, StatusUnknown, at)
					}
					continue
				}
				want := check(checkoutAt(t, map[string]string{".github/workflows/w.yml": without}))
				if got.Status != want.Status || got.Observed != want.Observed || len(got.Details) != 0 {
					t.Errorf("%s: %s %q %v — want it judged as without the line: %s %q", id, got.Status, got.Observed, got.Details, want.Status, want.Observed)
				}
			}
		})
	}

	const checkout = "actions/checkout@11bd71901bbe5b1630ceea73d27597364c9af683"
	for name, body := range map[string]string{
		"an alias of an anchored checkout":                            steps + "    steps:\n      - uses: &co " + checkout + "\n      - uses: *co\n",
		"an alias of a checkout under env":                            "on: push\nenv: {CO: &co " + checkout + "}\n" + steps[len("on: push\n"):] + "    steps:\n      - uses: *co\n",
		"a tag on a checkout":                                         steps + "    steps:\n      - uses: !!str " + checkout + "\n",
		"f10 an alias of a checkout whose &co a plain scalar repeats": steps + "    steps:\n      - uses: &co " + checkout + "\n      - run: echo &co akira-toriyama/glyph is great\n      - uses: *co\n",
	} {
		refs, unread := scanUses("w.yml", body)
		if len(refs) != 0 || len(unread) != 0 {
			t.Errorf("%s: scanUses = %+v, unread %+v — want nothing, the reference is not glyph's", name, refs, unread)
		}
	}

	for name, body := range map[string]string{
		"a plain step value": steps + "    steps:\n      - uses: akira-toriyama/glyph@main\n",
		"a plain job value":  "on: push\njobs:\n  c:\n    uses: " + lint + "\n",
		"a flow-mapped step": steps + "    steps:\n      - {uses: akira-toriyama/glyph@main}\n",
	} {
		if c := checkWorkflowPins("/r", true, []workflowFile{{Name: "w.yml", Body: body}}, nil, nil, nil); c.Status != StatusFail {
			t.Errorf("%s: workflow-glyph-pins = %s %q, want %s at a moving ref", name, c.Status, c.Observed, StatusFail)
		}
	}
}

// lockFile makes path unreadable, skipping the test where mode 000 does not
// stop a read (root, or a filesystem that ignores modes).
func lockFile(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
	if _, err := os.ReadFile(path); err == nil { //nolint:gosec // the fixture this test just wrote
		t.Skip("this filesystem (or a root-equivalent uid) ignores mode 000, so unreadable cannot be staged")
	}
}

// TestCallerPermissionsWithoutADirectoryIsUnknown mirrors the pin check's
// contract: an unlistable workflows directory observed nothing, and "we could
// not check" is not "it is fine".
func TestCallerPermissionsWithoutADirectoryIsUnknown(t *testing.T) {
	c := permsAt(t.TempDir(), false, "dev")
	if c.Status != StatusUnknown {
		t.Fatalf("status = %s, want %s", c.Status, StatusUnknown)
	}
}
