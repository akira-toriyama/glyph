package workflows

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// release.yml's caller-facing outputs. pr-verdict.yml has outputs so callers
// do not re-derive a verdict the job already computed; release.yml is the
// other reusable with a verdict, and the same argument lands the same four
// names — level, next, current, action. The guards here hold the three layers
// of workflow_call plumbing together (declaration → job → step), because each
// layer defaults to "" in silence: a renamed step id or a dropped job mapping
// does not fail the run, it just hands every caller empty strings that the
// contract says mean NOT COMPUTED — a wiring bug wearing the contract's own
// escape hatch as a disguise.
//
// The one output deliberately ABSENT is the draft's URL: with the API handle
// in hand, auto-publishing the draft is a two-line caller step, and the human
// act of publishing (and therefore cutting the tag) is the safety net §4/§6
// rest on.

// releaseOutputs are the names, in declaration order: the four scalars and,
// since packages (t-dc9e, DESIGN §4.1 "The reusables"), the per-line array.
var releaseOutputs = []string{"level", "next", "current", "action", "packages"}

// TestReleaseOutputsAreWiredThroughAllThreeLayers: for each name, the
// workflow_call declaration maps to the release job, the job maps to the
// verdict step, and the step body WRITES the name on both answer arms — the
// none verdict included, because a caller gating "did nothing ship" needs the
// none answer as much as the release one, and an arm that forgets to write
// leaves "" claiming the verdict was never computed when it was. The
// declaration is held by its KEY, not its `value:` line alone: a caller reads
// `needs.<job>.outputs.level`, so a key renamed over an unchanged value hands
// every caller "" for ever (t-j0es: `bump-level:` passed a value-only reading).
func TestReleaseOutputsAreWiredThroughAllThreeLayers(t *testing.T) {
	body := repoFile(t, filepath.Join(".github", "workflows", "release.yml"))
	for _, name := range releaseOutputs {
		if want := fmt.Sprintf("value: ${{ jobs.release.outputs.%s }}", name); !strings.Contains(body, want) {
			t.Errorf("release.yml's workflow_call outputs do not declare %q (want %q) — callers cannot "+
				"see a verdict the run computes", name, want)
		}
		// The declaration key, six spaces deep under workflow_call.outputs; the
		// job's mapping of the same name carries a value on its line.
		if !regexp.MustCompile(`(?m)^      ` + name + `:\s*$`).MatchString(body) {
			t.Errorf("release.yml's workflow_call outputs carry no key %q — a caller reading outputs.%s gets \"\" "+
				"whatever the value line under another key says", name, name)
		}
		if want := fmt.Sprintf("%s: ${{ steps.verdict.outputs.%s }}", name, name); !strings.Contains(body, want) {
			t.Errorf("release.yml's job does not map output %q from the verdict step (want %q) — the "+
				"declaration above it reads an unset job output as \"\", silently", name, want)
		}
	}

	// The step writes each output on BOTH arms. The none arm and the release
	// arm each carry one write per name: `emit <name>` for the envelope-read
	// values, a literal `next=` for the tag (empty on none, the tag on
	// release). Counting writes rather than parsing arms keeps the guard
	// robust to reshuffling inside the step while still failing when one arm
	// loses a write.
	for _, name := range []string{"level", "current", "action"} {
		if got := strings.Count(body, "emit "+name); got != 2 {
			t.Errorf("the verdict step writes %q %d time(s), want 2 (the none arm and the release arm) — "+
				"the arm that lost its write answers \"\" and the contract reads that as NOT COMPUTED", name, got)
		}
	}
	if got := strings.Count(body, `echo "next=`); got != 2 {
		t.Errorf("the verdict step writes next= %d time(s), want 2 (empty on the none arm, the tag on "+
			"the release arm)", got)
	}
	// packages is written by its own helper (the array needs a jq of its own),
	// on both arms for the same reason: every line's none verdict is a legible
	// answer, and exit 1 is the whole repository folding to none.
	if got := strings.Count(body, "emit_packages\n"); got != 2 {
		t.Errorf("the verdict step calls emit_packages %d time(s), want 2 (the none arm and the release arm) — "+
			"the arm that lost its write answers \"\" and a packages caller reads that as NOT COMPUTED", got)
	}
}

// TestReleaseSupersededRunIsAGreenNoOp: a run that main has moved on from exits
// 1 with a level and a next version in its envelope when the draft is a newer
// commit's, the one shape of exit 1 that carries them (DESIGN §4, "A run whose
// commit a draft has already passed writes nothing, and ends at 1" and the
// decision after it). The step stays green, `release` is false, so nothing is
// built or attached, and a caller's own upload job finds nothing to attach to:
// it gates on `next`, which is empty, or takes each `tag` out of `packages`,
// where no line carries one.
func TestReleaseSupersededRunIsAGreenNoOp(t *testing.T) {
	requireTool(t, "jq")
	script := extractRun(t, repoFile(t, filepath.Join(".github", "workflows", "release.yml")), "Compose the verdict and upsert the rolling DRAFT")
	const line = `{"path":"haiku","current":"v0.1.0","level":"minor","next":"v0.2.0","action":"none","commits":[],"reason":"a poem"}`
	for name, tc := range map[string]struct{ envelope, want string }{
		"one line": {
			`{"current":"v2.0.1","level":"patch","next":"v2.0.2","action":"none","commits":[],"pulls":[],"reason":"main has moved on"}`,
			"release=false\nlevel=patch\ncurrent=v2.0.1\naction=none\npackages=\nnext=\n",
		},
		"packages": {
			`{"current":"","level":"","action":"","packages":[` + line + `],"commits":[],"pulls":[],"reason":"main has moved on"}`,
			"release=false\nlevel=\ncurrent=\naction=\npackages=[" + line + "]\nnext=\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			bin, temp := t.TempDir(), t.TempDir()
			output := filepath.Join(temp, "output")
			writeStub(t, bin, "glyph", "printf '%s' "+shq(tc.envelope)+"\nexit 1\n")

			run := runStep(t, script, unspecifiedShell, t.TempDir(), []string{
				"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
				"RUNNER_TEMP=" + temp,
				"GITHUB_OUTPUT=" + output,
				"GH_TOKEN=stub",
				"INSTALL_NOTES=",
				"DRY_RUN=false",
			})
			if run.exit != 0 || !strings.Contains(run.stdout, "::notice::main has moved on") {
				t.Errorf("want a green step whose notice is the reason:\n%s", run)
			}
			if got := readIfAny(t, output); got != tc.want {
				t.Errorf("GITHUB_OUTPUT holds %q, want %q", got, tc.want)
			}
		})
	}
}

// releaseOutputDecl matches an output NAME declared under release.yml's
// workflow_call outputs block — the two-space-deeper key line above a
// `description:`/`value:` pair. Used to assert an ABSENCE, so it carries a
// positive control in the test below.
var releaseOutputDecl = regexp.MustCompile(`(?m)^      (url|html_url):\s*$`)

// TestReleaseOutputsNeverExposeTheDraftURL: the absence that is the decision.
// The run demonstrably HAS the URL — the notice step reads `.url` from the
// same envelope — so not exposing it is a choice, and this guard is what makes
// the choice survivable: an output added later under either obvious name goes
// red here with the reason, instead of quietly arming every caller with the
// two-line auto-publish §4/§6 exist to prevent.
func TestReleaseOutputsNeverExposeTheDraftURL(t *testing.T) {
	body := repoFile(t, filepath.Join(".github", "workflows", "release.yml"))

	// Positive control 1: the regex still recognises a declaration line of the
	// forbidden shape, on a synthetic instance.
	if releaseOutputDecl.FindString("      url:\n") == "" {
		t.Fatal("releaseOutputDecl no longer matches an output declaration line; the absence check " +
			"below would pass vacuously — re-derive it from the outputs block's indentation")
	}
	// Positive control 2: the value being withheld is really there to withhold
	// — the workflow reads the draft's url out of the very same envelope.
	if !strings.Contains(body, `jq -r '.url // empty'`) {
		t.Fatal("release.yml no longer reads the draft url from the verdict envelope; this guard's " +
			"premise (the url exists and is deliberately not an output) needs re-deriving")
	}

	if m := releaseOutputDecl.FindString(body); m != "" {
		t.Errorf("release.yml declares %q as an output — the draft's API handle makes auto-publish a "+
			"two-line caller step, and publishing (cutting the tag) must stay a human act (§4/§6)",
			strings.TrimSpace(m))
	}
}
