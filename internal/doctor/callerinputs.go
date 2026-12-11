package doctor

import (
	"fmt"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// The second member of the failure class checkCallerPermissions exists for: a
// caller omitting an input its reusable marks `required: true` also dies as
// startup_failure before any job, and GitHub surfaces NO error anywhere for it
// (DESIGN §7, measured 2026-08-26 on a since-deleted harness). This check
// reads the caller's `with:` block against what the reusable requires at the
// caller's pin (callerpin.go).

// reusableRequiredInputs is every input a glyph reusable marks required — the
// minimum a caller's `with:` must name — with the newest release whose
// reusable required otherwise (After; callerpin.go). Required mirrors the
// workflow_call.inputs blocks in this repo's own workflow files;
// TestReusableRequiredInputsMatchTheShippedWorkflows holds the two in
// lockstep, so a reusable growing a required input without a row here fails a
// test instead of shipping a check that blesses callers GitHub will kill, and
// TestCallerDeclarationBoundsMatchReleasedTags holds After to glyph's tags.
// No reusable requires an input today — release.yml required install-notes
// through v6.1.0 — so the judging below is exercised by a fixture table in
// its tests, never by a live row.
var reusableRequiredInputs = map[string]inputRow{
	"lint.yml":       {After: "v0.1.0"},
	"release.yml":    {After: "v6.1.0"},
	"pr-verdict.yml": {After: "v0.3.0"},
}

// inputRow is one reusable's required inputs and the bound below which this
// binary cannot speak for them.
type inputRow struct {
	After    string
	Required []string
}

// inputsFloor is the release workflow-caller-inputs first shipped in — the
// oldest glyph whose own doctor can judge its own reusables' inputs.
const inputsFloor = "v3.1.0"

// checkCallerInputs scans the local checkout's workflow files for callers of
// glyph's reusable workflows and verifies that each caller's `with:` names
// every input the reusable requires at the release the caller pins. glyph is
// the running binary's version (judgeAt).
func checkCallerInputs(root string, rootVerified bool, workflows []workflowFile, workflowsErr error, glyph string) Check {
	return judgeCallers(root, rootVerified, workflows, workflowsErr, callerSpec[inputRow]{
		id:          idCallerInputs,
		expected:    inputsExpected(glyph),
		consequence: "A caller omitting a required input dies as startup_failure before any job — unverified here, not verified",
		glyph:       glyph,
		floor:       inputsFloor,
		rows:        reusableRequiredInputs,
		file: func(f workflowFile) func(reusableCall, inputRow) ([]string, string) {
			return func(call reusableCall, row inputRow) ([]string, string) {
				if len(row.Required) == 0 {
					// Nothing to ask of with:, so nothing it holds is unread: a
					// caller at a pin that requires no input is never
					// could-not-run over its with: (exit 4 where 0 is right).
					return nil, ""
				}
				var missing []string
				with, merge := jobWith(call.Job)
				if merge != 0 {
					return nil, mergeKeyLine(f.Name, call, merge)
				}
				for _, want := range row.Required {
					if _, named := with[inputName(want)]; !named {
						missing = append(missing, fmt.Sprintf(
							".github/workflows/%s calls %s@%s but its with: never names %s", f.Name, call.Reusable, call.Ref, want))
					}
				}
				return missing, ""
			}
		},
		failObserved: "%d missing required input(s) across the %d workflow file(s) that call a glyph reusable",
		failMessage: "GitHub kills a reusable call that omits a required input as startup_failure before any job — and " +
			"it surfaces no error anywhere: not in the run, not in the check suite, not in the API (measured, " +
			"glyph-test3 2026-08-26). This static read is the only check that can see it coming",
		failFix:      "add the missing input to the caller's with: block — " + readmeCallers,
		death:        "whether every caller gets past GitHub's silent startup input gate",
		noCaller:     "no workflow in this checkout calls a glyph reusable (binary-only consumers have no caller to starve)",
		passObserved: "%d workflow file(s) call glyph reusables; every judged caller passes what its pinned release requires",
		passMessage:  "these runs get past GitHub's startup input gate",
	})
}

// inputsExpected renders the check's Expected from the table itself, so the
// text cannot drift from the rows it describes.
func inputsExpected(glyph string) string {
	names := make([]string, 0, len(reusableRequiredInputs))
	for name := range reusableRequiredInputs {
		names = append(names, name)
	}
	sort.Strings(names)
	rows := make([]string, 0, len(names))
	for _, name := range names {
		row := reusableRequiredInputs[name]
		required := "none"
		if len(row.Required) > 0 {
			required = strings.Join(row.Required, ", ")
		}
		rows = append(rows, fmt.Sprintf("%s after %s: %s", strings.TrimSuffix(name, ".yml"), row.After, required))
	}
	return "every workflow calling a glyph reusable passes each input that reusable marks required at the release it pins, " +
		"judged for " + judgedRange(glyph) + " (" + strings.Join(rows, "; ") + ") — any other pin is could-not-run"
}

// withEntry is one entry of a call's with: mapping.
type withEntry struct {
	Key   string     // as the caller spelled it, for a Details line
	Value *yaml.Node // alias resolved
}

// inputName is the name GitHub matches a with: key to an input by, which is
// the key without regard to case: `Binary: probe` reached release.yml as
// binary and `Install-Notes: x` satisfied a required install-notes (DESIGN §7,
// "An input's name in `with:` is matched without regard to case"). Only an
// input's name folds. GitHub refused `With`, `Uses`, `Permissions` and a scope
// `Contents` as unexpected values, so keyed and callerGrants match as written.
func inputName(key string) string {
	return strings.ToLower(key)
}

// jobWith returns the entries of the `with:` mapping of job, the mapping that
// holds a call's uses key, under each input's name (inputName): a key is the
// one YAML reads (a quoted `"binary"` is the key binary), and every entry that
// names an input is kept, alias resolved — an input written twice, in one
// spelling or in two, keeps both, since which one a workflow parser takes is
// not doctor's to guess. A job with no with:, an empty one or one that is no
// mapping names no input. merge is the line of a merge key the job's mapping
// or its with: holds, 0 for none: the keys are then not read (mergeKeyWhy),
// and the map is nil.
func jobWith(job *yaml.Node) (with map[string][]withEntry, merge int) {
	if at := mergeLine(job); at != 0 {
		return nil, at
	}
	with = map[string][]withEntry{}
	for _, value := range keyed(job, "with") {
		if at := mergeLine(value); at != 0 {
			return nil, at
		}
		for key, v := range scalarEntries(value) {
			name := inputName(key)
			with[name] = append(with[name], withEntry{Key: key, Value: v})
		}
	}
	return with, 0
}
