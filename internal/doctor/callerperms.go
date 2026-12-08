package doctor

import (
	"fmt"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// This check exists for a failure class NO runtime diagnosis can see —
// glyph's included (checkCallerInputs guards the other member: a missing
// required input). A caller workflow granting less than the reusable it calls
// declares never starts: the run dies as startup_failure before any job
// (DESIGN §7, measured in akira-toriyama/.github#186). It judges a caller at
// the release it pins, and only where this binary can speak for that release
// (callerpin.go).

// reusableNeeds is what each glyph reusable DECLARES — workflow level plus any
// job-level elevation — and therefore the minimum a caller must grant, with
// the newest release whose reusable declared otherwise (After; callerpin.go).
// Needs mirror the permissions blocks in this repo's own workflow files;
// TestReusableNeedsMatchTheShippedWorkflows holds the two in lockstep, so a grant added to a reusable without a row here
// fails a test instead of shipping a check that blesses broken callers, and
// TestCallerDeclarationBoundsMatchReleasedTags holds After to glyph's tags.
var reusableNeeds = map[string]permRow{
	"lint.yml":       {After: "v1.0.0", Needs: []permNeed{{"contents", "read"}, {"pull-requests", "read"}}},
	"release.yml":    {After: "v7.0.0", Needs: []permNeed{{"contents", "write"}, {"pull-requests", "read"}}},
	"pr-verdict.yml": {After: "v0.3.0", Needs: []permNeed{{"contents", "read"}, {"pull-requests", "write"}}},
}

// permRow is one reusable's declaration and the bound below which this
// binary cannot speak for it.
type permRow struct {
	After string
	Needs []permNeed
}

// permNeed is one scope a reusable declares, at the level it declares it.
type permNeed struct {
	Scope string
	Level string // "read" or "write"
}

// permsFloor is the release workflow-caller-permissions first shipped in —
// the oldest glyph whose own doctor can judge its own reusables' grants.
const permsFloor = "v2.1.0"

// checkCallerPermissions scans the local checkout's workflow files for callers
// of glyph's reusable workflows and verifies that each caller's explicit
// `permissions:` grants cover what the reusable declares at the release the
// caller pins. glyph is the running binary's version (judgeAt).
//
// Two deliberate boundaries, both on the side of never crying wolf (DESIGN §7):
//
//   - A caller with NO permissions block anywhere is not judged: the
//     repository's default token then decides, and this file cannot see it.
//     This runs BEFORE the pin rule, so a block-less caller at an old pin is
//     the exemption's pass, never unknown.
//   - Grants are unioned across every permissions block in the file, workflow
//     level and job level alike. GitHub only counts a grant on the calling
//     job or above, so a grant on a sibling job could in principle satisfy
//     this check while the run still dies — accepted, because the opposite
//     reading (workflow level only) reds every caller that grants on the job,
//     which is legal and real.
func checkCallerPermissions(root string, rootVerified bool, workflows []workflowFile, workflowsErr error, glyph string) Check {
	return judgeCallers(root, rootVerified, workflows, workflowsErr, callerSpec[permRow]{
		id:       idCallerPerms,
		expected: permsExpected(glyph),
		consequence: "A caller granting less than its reusable declares dies as startup_failure before any job — " +
			"unverified here, not verified",
		glyph: glyph,
		floor: permsFloor,
		rows:  reusableNeeds,
		file: func(f workflowFile) func(reusableCall, permRow) ([]string, string) {
			grants, declared, merge := callerGrants(f.Docs)
			if !declared {
				// No explicit block: the repository's default token decides, and
				// this file cannot see that setting. Not judged — see the header.
				return nil
			}
			return func(call reusableCall, row permRow) ([]string, string) {
				if merge != 0 {
					// The grants are unioned over the file, so one block read
					// through a merge key leaves every call's grants unread.
					return nil, mergeKeyLine(f.Name, call, merge)
				}
				var missing []string
				for _, n := range row.Needs {
					if !satisfies(grants, n.Scope, n.Level) {
						missing = append(missing, fmt.Sprintf(
							".github/workflows/%s calls %s@%s but its permissions never grant %s: %s",
							f.Name, call.Reusable, call.Ref, n.Scope, n.Level))
					}
				}
				return missing, ""
			}
		},
		failObserved: "%d missing grant(s) across the %d workflow file(s) that call a glyph reusable",
		failMessage: "a reusable can only downgrade the caller's token, never raise it, so a caller granting less than " +
			"the reusable declares never starts: the run dies as startup_failure before any job (measured in " +
			"akira-toriyama/.github#186) — no step runs, nothing prints, and no runtime diagnosis can see it. " +
			"This static read is the only check that can",
		failFix:      "add the missing grant to the caller's permissions block — " + readmeCallers,
		death:        "whether every caller gets past GitHub's startup permission gate",
		noCaller:     "no workflow in this checkout calls a glyph reusable (binary-only consumers have no caller to misgrant)",
		passObserved: "%d workflow file(s) call glyph reusables; every judged caller covers what its pinned release declares",
		passMessage:  "these runs get past GitHub's startup permission gate",
	})
}

// permsExpected renders the check's Expected from the table itself, so the
// text cannot drift from the rows it describes.
func permsExpected(glyph string) string {
	names := make([]string, 0, len(reusableNeeds))
	for name := range reusableNeeds {
		names = append(names, name)
	}
	sort.Strings(names)
	rows := make([]string, 0, len(names))
	for _, name := range names {
		row := reusableNeeds[name]
		grants := make([]string, 0, len(row.Needs))
		for _, n := range row.Needs {
			grants = append(grants, n.Scope+": "+n.Level)
		}
		rows = append(rows, fmt.Sprintf("%s after %s: %s", strings.TrimSuffix(name, ".yml"), row.After, strings.Join(grants, ", ")))
	}
	return "every workflow calling a glyph reusable grants at least what that reusable declares at the release it pins, " +
		"judged for " + judgedRange(glyph) + " (" + strings.Join(rows, "; ") + ") — any other pin is could-not-run"
}

// reusableCall is one call a workflow file makes into glyph's
// .github/workflows, with the ref it pins.
type reusableCall struct {
	Reusable string // the file name as the caller spelled it
	Ref      string
	Line     int        // the uses key's line
	Job      *yaml.Node // the mapping holding that key: the job whose with: jobWith reads
}

// reusablesCalled returns every glyph reusable the documents of one workflow
// file call, with its pin. It rides on scanUses, so it is the ONE answer to
// "which uses: calls a glyph reusable" every caller check reads, and keeps only
// references into .github/workflows/: an action reference (the install)
// declares nothing the caller must match. The pin is kept: GitHub starts the
// caller against the reusable at that ref, and judgeAt decides whether this
// binary can speak for it.
//
// A mapping whose merge key `<<` names a mapping holding such a uses is that
// call too, with itself as the Job: merged, it runs the reusable under keys of
// its own. Its Job holds the merge key, so every caller check answers
// could-not-run for it (mergeKeyWhy). Read at the anchor alone — where the pin
// scan reads the reference, and rightly: the ref is the same wherever it runs —
// a job handed its uses by `<<: *call` was no call, and the with: it spells
// beside the merge key passed all three checks unread (t-dz9n).
func reusablesCalled(docs []*yaml.Node) []reusableCall {
	var calls []reusableCall
	held := map[*yaml.Node][]reusableCall{}
	for _, ref := range scanUses("", docs) {
		spec, _, _ := strings.Cut(ref.Uses, "@")
		if !strings.Contains(strings.ToLower(spec), "/.github/workflows/") {
			continue
		}
		call := reusableCall{Reusable: spec[strings.LastIndex(spec, "/")+1:], Ref: ref.Ref, Line: ref.Line, Job: ref.Job}
		calls = append(calls, call)
		held[ref.Job] = append(held[ref.Job], call)
	}
	if len(calls) == 0 {
		return nil
	}
	for m := range mappings(docs) {
		// A uses m spells itself is the one a merge keeps, and it is read above.
		own := 0
		for range keyed(m, "uses") {
			own++
		}
		if own > 0 {
			continue
		}
		for _, call := range handedCalls(m, held, map[*yaml.Node]bool{m: true}) {
			call.Job = m
			calls = append(calls, call)
		}
	}
	return calls
}

// handedCalls returns the calls the merge keys of m would hand it: the calls
// held by each mapping a merge key names — its value, or each entry of a value
// that is a sequence — and the calls handed to that mapping in turn, since a
// merge reads through the merge keys of what it merges. asked holds the
// mappings already read, m among them: an anchored mapping may merge one it
// sits in.
func handedCalls(m *yaml.Node, held map[*yaml.Node][]reusableCall, asked map[*yaml.Node]bool) []reusableCall {
	var calls []reusableCall
	for key, value := range entries(m) {
		if !isMergeKey(key) {
			continue
		}
		sources := []*yaml.Node{value}
		if v := resolved(value); v.Kind == yaml.SequenceNode {
			sources = v.Content
		}
		for _, source := range sources {
			source = resolved(source)
			if source.Kind != yaml.MappingNode || asked[source] {
				continue
			}
			asked[source] = true
			calls = append(calls, held[source]...)
			calls = append(calls, handedCalls(source, held, asked)...)
		}
	}
	return calls
}

// What every caller check says of a call it reads through a merge key `<<` —
// in the calling job's mapping, in its with: or in a permissions: mapping:
// could-not-run. GitHub Actions refused the merge key at job and at step
// level, in block and in flow form (glyph-test-2 PR #35), the one spelling
// measured on which it and the parser part; the parser merges nothing into the
// node tree, and doctor does not either (DESIGN §7, "A call read through a
// merge key is could-not-run").
const (
	mergeKeyWhy = "GitHub Actions refused the merge key `<<` in a job's and in a step's mapping, the places it was " +
		"measured, and doctor merges none, so the keys such a mapping holds when the run starts are not the ones doctor read"
	mergeKeyFix = "write out the keys each named `<<` stands for"
)

// mergeKeyLine is the Details line of a call read through a merge key on line at.
func mergeKeyLine(file string, call reusableCall, at int) string {
	return fmt.Sprintf(".github/workflows/%s calls %s@%s through a mapping that holds a merge key `<<` (line %d), which doctor does not merge",
		file, call.Reusable, call.Ref, at)
}

// callerGrants returns the union of every `scope: level` pair granted by any
// permissions key in the file's documents — a mapping in any form, and the
// `read-all` / `write-all` scalars, which come back under the pseudo scope "*".
// declared reports whether any permissions key was seen at all, because "no
// block" and "a block granting nothing" are different verdicts: the first hands
// the decision to the repository's default token, the second is an explicit
// downgrade the startup gate will enforce. merge is the line of the first merge
// key a permissions mapping holds, 0 for none (mergeKeyWhy).
//
// The union covers every mapping of the file, so a heredoc that WRITES a
// caller stub grants nothing: its permissions block is the text of a scalar.
func callerGrants(docs []*yaml.Node) (grants map[string]string, declared bool, merge int) {
	grants = map[string]string{}
	for m := range mappings(docs) {
		for _, value := range keyed(m, "permissions") {
			declared = true
			if value.Kind == yaml.ScalarNode {
				switch strings.TrimSpace(value.Value) {
				case "read-all":
					record(grants, "*", "read")
				case "write-all":
					record(grants, "*", "write")
				}
			}
			if merge == 0 {
				merge = mergeLine(value)
			}
			for scope, level := range scalarEntries(value) {
				if level.Kind == yaml.ScalarNode {
					record(grants, scope, level.Value)
				}
			}
		}
	}
	return grants, declared, merge
}

// record keeps the strongest level seen for a scope — two blocks in one file
// (workflow level and a job's) union in the caller's favour.
func record(grants map[string]string, scope, level string) {
	if level != "read" && level != "write" {
		return // `none` and typos grant nothing
	}
	if grants[scope] == "write" {
		return
	}
	grants[scope] = level
}

// satisfies reports whether the collected grants cover one need. write covers
// read (GitHub's levels nest), and the read-all/write-all scalars cover every
// scope at their level.
func satisfies(grants map[string]string, scope, need string) bool {
	for _, got := range []string{grants[scope], grants["*"]} {
		if got == "write" || got == need {
			return true
		}
	}
	return false
}
