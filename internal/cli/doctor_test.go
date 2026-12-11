package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/akira-toriyama/glyph/v8/internal/config"
	"github.com/akira-toriyama/glyph/v8/internal/core"
	"github.com/akira-toriyama/glyph/v8/internal/hook"
	"github.com/akira-toriyama/glyph/v8/internal/testutil"
)

// doctorRepoPath is the one endpoint doctor reads: the repository object for
// the repository these tests name.
const doctorRepoPath = "/repos/akira-toriyama/glyph"

// healthySettings is the repository configuration a fleet repo is supposed to
// have — squash-only, with the squash subject and body policy that keeps a
// classifiable gitmoji on main.
const healthySettings = `"allow_squash_merge":true,"allow_merge_commit":false,"allow_rebase_merge":false,` +
	`"squash_merge_commit_title":"COMMIT_OR_PR_TITLE","squash_merge_commit_message":"COMMIT_MESSAGES"`

// apiRepoObject renders the repository object GET /repos/{owner}/{repo}
// returns. settings is spliced in verbatim so a test can omit fields entirely —
// which is not the same as setting them false, and is exactly the case the
// *bool decoding exists for.
func apiRepoObject(settings string) string {
	body := `{"full_name":"akira-toriyama/glyph","private":false,"visibility":"public",` +
		`"permissions":{"admin":true,"maintain":true,"push":true,"triage":true,"pull":true}`
	if settings != "" {
		body += "," + settings
	}
	return body + "}"
}

// doctorServer stands in for api.github.com. It answers the repository object
// and fails the test on anything else — including any method but GET, which is
// how "doctor never mutates anything" is enforced by the harness rather than by
// review: a future check that PATCHes a setting to fix it fails here.
func doctorServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("doctor sent %s %s — doctor is read-only and must never write", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path != doctorRepoPath {
			t.Errorf("unexpected request %q", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// pinnedCaller is a caller stub as fleet-sync distributes it: a permanently
// stale COMMENTED example in the header (frozen at v0.9.0), a commented
// counter-example on a moving ref, and then the real, correctly pinned `uses:`.
// Every doctor test runs in a checkout carrying it, so a scan that reads
// comments as pins fails most of this file rather than one case — and the
// counter-example line is what makes that failure show up here at all: a
// comment holding a stale but valid TAG would still satisfy this check, and the
// naive scan would slip through end to end.
const pinnedCaller = `name: commit-lint

# Copy this stub into a family repo:
#
#   jobs:
#     lint:
#       uses: akira-toriyama/glyph/.github/workflows/lint.yml@v0.9.0  # pin a release tag
#
# Never this — a moving ref changes the workflow AND the binary under you:
#       uses: akira-toriyama/glyph/.github/workflows/lint.yml@main
on:
  pull_request:
jobs:
  lint:
    uses: akira-toriyama/glyph/.github/workflows/lint.yml@v0.10.1
`

// driftedCaller is the same stub with the real reference on a moving ref, which
// is the drift the pin check exists to catch.
const driftedCaller = `name: commit-lint
#   uses: akira-toriyama/glyph/.github/workflows/lint.yml@v0.10.1
jobs:
  lint:
    uses: akira-toriyama/glyph/.github/workflows/lint.yml@main
`

// useDoctorCheckout builds a throwaway checkout holding one workflow file and
// makes it the working directory — doctor reads the LOCAL tree for both of its
// offline checks.
//
// It is a REAL git repository, because doctor asks git where hooks live rather
// than assuming .git/hooks (core.hooksPath relocates them). A bare directory
// would make the hook check could-not-run in every test here, which is a true
// answer to a question none of them are asking. No commit and no hook is
// installed, so these tests also hold the line that an ABSENT hook passes: a
// fresh clone has none, an Actions checkout cannot have one, and a check that
// spoke up about it would speak up on every run in every repository.
func useDoctorCheckout(t *testing.T, workflow string) {
	t.Helper()
	root := t.TempDir()
	testutil.Git(t, root, "akira-toriyama", "init", "-q", "-b", "main")
	dir := filepath.Join(root, ".github", "workflows")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if workflow != "" {
		if err := os.WriteFile(filepath.Join(dir, "commit-lint.yml"), []byte(workflow), 0o600); err != nil {
			t.Fatalf("write workflow: %v", err)
		}
	}
	// The gemoji preset, exactly as `glyph init --gemoji` writes it — the
	// config check reads the checkout's top level, and a fixture without one
	// would fail every healthy-repository assertion below.
	preset, ok := config.Preset("gemoji")
	if !ok {
		t.Fatalf("gemoji preset missing")
	}
	if err := os.WriteFile(filepath.Join(root, "glyph.toml"), preset, 0o600); err != nil {
		t.Fatalf("write glyph.toml: %v", err)
	}
	t.Chdir(root)
}

// doctorReport is the decoded --json surface. Declaring it here pins the keys:
// a renamed field breaks the decode, where a substring assertion would not.
type doctorReport struct {
	Repo   string        `json:"repo"`
	Checks []doctorCheck `json:"checks"`
	Counts struct {
		Pass    int `json:"pass"`
		Fail    int `json:"fail"`
		Advice  int `json:"advice"`
		Unknown int `json:"unknown"`
	} `json:"counts"`
	OK bool `json:"ok"`
}

type doctorCheck struct {
	ID       string   `json:"id"`
	Status   string   `json:"status"`
	Observed string   `json:"observed"`
	Expected string   `json:"expected"`
	Message  string   `json:"message"`
	Fix      string   `json:"fix"`
	Details  []string `json:"details"`
}

// runDoctorJSON runs doctor against a repository object and decodes the report.
func runDoctorJSON(t *testing.T, settings, workflow string) (int, doctorReport, string) {
	t.Helper()
	usePR(t, doctorServer(t, apiRepoObject(settings)))
	useDoctorCheckout(t, workflow)
	code, stdout, stderr := runGlyph(t, "doctor", "--json")
	return code, decodeJSON[doctorReport](t, stdout), stderr
}

// TestDoctorHealthyRepositoryPasses: the configuration the fleet is supposed to
// have, in a checkout whose caller stub is pinned — every check passes and the
// run exits 0, with no annotation on the diagnostic stream.
func TestDoctorHealthyRepositoryPasses(t *testing.T) {
	usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
	useDoctorCheckout(t, pinnedCaller)

	code, stdout, stderr := runGlyph(t, "doctor")
	if code != 0 {
		t.Fatalf("doctor on a healthy repository exited %d, want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "17 checks: 17 pass, 0 fail, 0 advice, 0 could not run") {
		t.Errorf("summary line missing or wrong:\n%s", stdout)
	}
	if !strings.Contains(stdout, "read-only") {
		t.Errorf("the human report must state that doctor changed nothing:\n%s", stdout)
	}
	if strings.Contains(stderr, "::warning::") || strings.Contains(stderr, "::notice::") {
		t.Errorf("a clean repository must produce no annotation, got:\n%s", stderr)
	}
}

// TestDoctorJSONShape pins the machine surface a CI job consumes: the stable
// ids, in a stable order, each carrying the observed/expected pair and a
// message, plus the tally and the single boolean a gate branches on.
func TestDoctorJSONShape(t *testing.T) {
	code, rep, _ := runDoctorJSON(t, healthySettings, pinnedCaller)
	if code != 0 {
		t.Fatalf("exit %d, want 0", code)
	}
	want := []string{
		"glyph-toml-loads",
		"package-paths-exist",
		"root-line-tags",
		"token-repo-read",
		"token-repo-write",
		"squash-merge-enabled",
		"merge-commit-enabled",
		"rebase-merge-enabled",
		"squash-commit-title",
		"squash-commit-message",
		"workflow-glyph-pins",
		"workflow-caller-permissions",
		"workflow-caller-inputs",
		"workflow-caller-artifact",
		"commit-msg-hook",
		"commit-msg-hook-fires",
		"pre-push-hook",
	}
	if len(rep.Checks) != len(want) {
		t.Fatalf("report carries %d checks, want %d", len(rep.Checks), len(want))
	}
	for i, id := range want {
		if rep.Checks[i].ID != id {
			t.Errorf("check %d is %q, want %q — the order is part of the contract", i, rep.Checks[i].ID, id)
		}
		for field, value := range map[string]string{
			"status":   rep.Checks[i].Status,
			"observed": rep.Checks[i].Observed,
			"expected": rep.Checks[i].Expected,
			"message":  rep.Checks[i].Message,
		} {
			if value == "" {
				t.Errorf("check %q has an empty %s; every check must report all four", id, field)
			}
		}
	}
	if rep.Repo != "akira-toriyama/glyph" {
		t.Errorf("repo = %q, want the diagnosed repository", rep.Repo)
	}
	if !rep.OK || rep.Counts.Pass != 17 {
		t.Errorf("counts = %+v ok=%t, want 17 pass and ok", rep.Counts, rep.OK)
	}
}

// TestDoctorRunsFromOptionsWithoutCobra: the run below RunE is a function of
// its options — no command built, no flag parsed — so --repo and --json
// reach it as fields, not as package state a cobra run has to set first.
// $GITHUB_REPOSITORY names another repository, so only the repo field can
// name the one the stand-in answers; and the JSON run is followed by a human
// one, because a package-state regression of --json would pass the JSON half
// alone whenever an earlier test's --json run left the state set
// (TestDoctorJSONShape, earlier in this file, is such a run).
func TestDoctorRunsFromOptionsWithoutCobra(t *testing.T) {
	usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
	useDoctorCheckout(t, pinnedCaller)
	t.Setenv("GITHUB_REPOSITORY", "akira-toriyama/elsewhere")
	stdout, stderr, restore := captureOut()
	defer restore()

	if err := doctorRun(context.Background(), doctorOptions{repo: "akira-toriyama/glyph", json: true}); err != nil {
		t.Fatalf("doctorRun from options: %v\nstdout: %s\nstderr: %s", err, stdout.String(), stderr.String())
	}
	if rep := decodeJSON[doctorReport](t, stdout.String()); !rep.OK || rep.Repo != "akira-toriyama/glyph" {
		t.Fatalf("doctorRun from options: ok=%t repo=%q, want ok on akira-toriyama/glyph\nstderr: %s", rep.OK, rep.Repo, stderr.String())
	}
	stdout.Reset()
	if err := doctorRun(context.Background(), doctorOptions{repo: "akira-toriyama/glyph"}); err != nil {
		t.Fatalf("doctorRun from options without json: %v\nstderr: %s", err, stderr.String())
	}
	if !strings.HasPrefix(stdout.String(), "glyph doctor — akira-toriyama/glyph") {
		t.Fatalf("doctorRun from options without json must print the human report, got:\n%s", stdout.String())
	}
}

// installCurrentHook writes THIS binary's script for each of kinds at
// .git/hooks/<Name>, the bytes `glyph hook install` writes (the mode is
// writeExecutable's; nothing reads it). For commit-msg that is the
// byte-identical arm, the only one doctor's probe fires.
func installCurrentHook(t *testing.T, kinds ...hook.Kind) {
	t.Helper()
	for _, k := range kinds {
		writeExecutable(t, filepath.Join(".git", "hooks", k.Name), k.Script)
	}
}

// writeInertHook writes body at path, relative to the checkout, without the
// exec bit: a hook doctor must only read. A regression that classifies it
// Current and fires it then dies at exec instead of running whatever glyph
// PATH holds.
func writeInertHook(t *testing.T, path, body string) {
	t.Helper()
	testutil.WriteFile(t, ".", path, body)
}

// stubGlyphOnPATH prepends a directory holding a fake `glyph` that exits with
// code, standing in for whatever the hook's `command -v glyph` resolves to on a
// developer machine — a healthy binary (the gate code) or a wrapper whose
// checkout is broken (anything else).
func stubGlyphOnPATH(t *testing.T, code int) {
	t.Helper()
	dir := t.TempDir()
	writeExecutable(t, filepath.Join(dir, "glyph"), fmt.Sprintf("#!/bin/sh\nexit %d\n", code))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// TestDoctorFiresTheCurrentHook is the live half of the hook diagnosis: doctor
// must EXECUTE the byte-identical commit-msg hook, not just compare its bytes.
// The bytes prove the script is current; they prove nothing about the glyph the
// script resolves on PATH at run time — and the script waves every non-gate
// failure through by design, so a wrapper building a different checkout (the
// documented worktree trap) or a tree that does not compile is a local gate
// that answers 0 to everything while its bytes compare clean. That silent
// no-op is exactly what the byte-compare check reported as healthy.
func TestDoctorFiresTheCurrentHook(t *testing.T) {
	t.Run("a working glyph blocks the probe", func(t *testing.T) {
		usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
		useDoctorCheckout(t, pinnedCaller)
		installCurrentHook(t, hook.Kinds()[0])
		stubGlyphOnPATH(t, 3)

		code, stdout, stderr := runGlyph(t, "doctor", "--json")
		rep := decodeJSON[doctorReport](t, stdout)
		if code != 0 {
			t.Fatalf("doctor exited %d, want 0\nstderr: %s", code, stderr)
		}
		c := checkByID(t, rep, "commit-msg-hook-fires")
		if c.Status != "pass" || !strings.Contains(c.Observed, "blocked") {
			t.Errorf("a hook that blocks the violating probe must pass with the block observed, got %s: %s",
				c.Status, c.Observed)
		}
	})

	t.Run("a broken glyph is a silent no-op, and that is a FAIL", func(t *testing.T) {
		usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
		useDoctorCheckout(t, pinnedCaller)
		installCurrentHook(t, hook.Kinds()[0])
		// 127: what the wrapper yields when its source clone is gone or the
		// build fails. The hook forwards only the gate code and exits 0 — the
		// quiet direction.
		stubGlyphOnPATH(t, 127)

		code, stdout, stderr := runGlyph(t, "doctor", "--json")
		rep := decodeJSON[doctorReport](t, stdout)
		if code != 3 {
			t.Fatalf("a silently dead local gate must fail doctor (exit 3), got %d\nstderr: %s", code, stderr)
		}
		c := checkByID(t, rep, "commit-msg-hook-fires")
		if c.Status != "fail" {
			t.Errorf("the probe passing through must FAIL the check, got %s: %s", c.Status, c.Observed)
		}
		if !strings.Contains(stderr, "commit-msg-hook-fires") || !strings.Contains(stderr, "::warning::") {
			t.Errorf("the silent no-op must annotate:\n%s", stderr)
		}
		// The sibling byte-compare check must still PASS here — the split is
		// the whole finding: current bytes, dead gate.
		if s := checkByID(t, rep, "commit-msg-hook"); s.Status != "pass" {
			t.Errorf("the byte-compare must still pass (the bytes ARE current), got %s", s.Status)
		}
	})

	// The claim check must judge the probe as the FIRED hook does. The hook
	// asks LintAuthoring, which lets an unlandable claim through at 0; asking
	// Lint instead called that 0 a dead gate — a false FAIL on a working chain.
	t.Run("an unlandable claim on the probe is a working chain's 0", func(t *testing.T) {
		usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
		useDoctorCheckout(t, pinnedCaller)
		cfg, err := os.ReadFile("glyph.toml")
		if err != nil {
			t.Fatalf("read glyph.toml: %v", err)
		}
		cfg = append(cfg, []byte("\n[[patterns]]\npattern = '^this doctor probe '\nunlandable = 'probe text: rewrite before it lands'\n")...)
		if err := os.WriteFile("glyph.toml", cfg, 0o600); err != nil {
			t.Fatalf("write glyph.toml: %v", err)
		}
		installCurrentHook(t, hook.Kinds()[0])
		stubGlyphOnPATH(t, 0)

		code, stdout, stderr := runGlyph(t, "doctor", "--json")
		rep := decodeJSON[doctorReport](t, stdout)
		if code != 0 {
			t.Fatalf("doctor exited %d, want 0\nstderr: %s", code, stderr)
		}
		c := checkByID(t, rep, "commit-msg-hook-fires")
		if c.Status != "pass" || !strings.Contains(c.Observed, "claims that message") {
			t.Errorf("a hook passing a message the config claims as unlandable is the verdict a working chain gives, got %s: %s\nstderr: %s",
				c.Status, c.Observed, stderr)
		}
	})

	// t-fdd8 (5): with no glyph.toml the real glyph's lint exits 2 before
	// judging anything, the hook waves 2 through as 0, and the probe's 0 says
	// nothing about the glyph on PATH — so the check defers to
	// glyph-toml-loads instead of blaming the wrapper.
	t.Run("a missing config is not a broken PATH glyph", func(t *testing.T) {
		usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
		useDoctorCheckout(t, pinnedCaller)
		if err := os.Remove("glyph.toml"); err != nil {
			t.Fatalf("remove glyph.toml: %v", err)
		}
		installCurrentHook(t, hook.Kinds()[0])
		stubGlyphOnPATH(t, 2)

		code, stdout, stderr := runGlyph(t, "doctor", "--json")
		rep := decodeJSON[doctorReport](t, stdout)
		if code != 3 {
			t.Fatalf("doctor exited %d, want 3 — glyph-toml-loads fails\nstderr: %s", code, stderr)
		}
		if got := checkByID(t, rep, "glyph-toml-loads").Status; got != "fail" {
			t.Errorf("glyph-toml-loads = %s, want fail", got)
		}
		c := checkByID(t, rep, "commit-msg-hook-fires")
		if c.Status != "unknown" || !strings.Contains(c.Observed, "glyph-toml-loads") {
			t.Errorf("a pass-through caused by the missing config must be unknown pointing at glyph-toml-loads, got %s: %s (fix %q)",
				c.Status, c.Observed, c.Fix)
		}
	})

	// t-2etd (b): pre-push installed alone by name. Nothing is fired, so a
	// broken glyph on PATH goes unasked — the pre-push check says so as
	// advice, a notice that never moves the exit.
	t.Run("a current pre-push hook with nothing fired beside it is advice", func(t *testing.T) {
		usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
		useDoctorCheckout(t, pinnedCaller)
		installCurrentHook(t, hook.Kinds()[1])
		stubGlyphOnPATH(t, 127)

		code, stdout, stderr := runGlyph(t, "doctor", "--json")
		rep := decodeJSON[doctorReport](t, stdout)
		if code != 0 {
			t.Fatalf("doctor exited %d, want 0 — advice never moves the exit\nstderr: %s", code, stderr)
		}
		c := checkByID(t, rep, "pre-push-hook")
		if c.Status != "advice" || !strings.Contains(c.Observed, "nothing was fired") {
			t.Errorf("a current pre-push hook nobody fired must be advice saying so, got %s: %s", c.Status, c.Observed)
		}
		if !strings.Contains(stderr, "::notice::glyph: doctor pre-push-hook") {
			t.Errorf("the advice must annotate as a notice:\n%s", stderr)
		}
	})

	// t-2etd (c): the pre-push hook blocks only on the default branch it reads
	// from refs/remotes/<remote>/HEAD. A remote added without that ref leaves
	// the hook warning and exiting 0 on every push; doctor names the remote
	// and the command, as advice — and stops once the ref is recorded.
	t.Run("a remote with no recorded default branch is advice on the pre-push hook", func(t *testing.T) {
		usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
		useDoctorCheckout(t, pinnedCaller)
		installCurrentHook(t, hook.Kinds()[0], hook.Kinds()[1])
		stubGlyphOnPATH(t, 3)
		testutil.Git(t, ".", "akira-toriyama", "remote", "add", "origin", "https://example.invalid/o/r.git")

		code, stdout, stderr := runGlyph(t, "doctor", "--json")
		rep := decodeJSON[doctorReport](t, stdout)
		if code != 0 {
			t.Fatalf("doctor exited %d, want 0 — advice never moves the exit\nstderr: %s", code, stderr)
		}
		c := checkByID(t, rep, "pre-push-hook")
		if c.Status != "advice" || !strings.Contains(c.Observed, "no default branch for origin") ||
			!strings.Contains(c.Fix, "git remote set-head 'origin' -a") {
			t.Errorf("an unrecorded origin/HEAD must be advice naming origin and the fix, got %s: %s (fix %q)", c.Status, c.Observed, c.Fix)
		}

		recordOriginHead(t)
		_, stdout, _ = runGlyph(t, "doctor", "--json")
		if c := checkByID(t, decodeJSON[doctorReport](t, stdout), "pre-push-hook"); c.Status != "pass" {
			t.Errorf("with origin/HEAD recorded and the commit-msg probe fired, pre-push-hook = %s (%s), want pass", c.Status, c.Observed)
		}
	})

	// A default branch renamed on the remote leaves origin/HEAD naming a ref
	// `fetch --prune` deleted: git only warns, and symbolic-ref still answers
	// with the old name. A pass there vouches for a hook that lets a violating
	// push land on the new default branch. It records nothing, so it is the
	// advice above, and stops once set-head has run.
	t.Run("a default branch the remote renamed away is the same advice", func(t *testing.T) {
		usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
		work, remote := testClone(t)
		testutil.DangleOriginHead(t, remote, work)
		t.Chdir(work)
		installCurrentHook(t, hook.Kinds()[0], hook.Kinds()[1])
		stubGlyphOnPATH(t, 3)

		code, stdout, stderr := runGlyph(t, "doctor", "--json")
		if code != 0 {
			t.Fatalf("doctor exited %d, want 0 — advice never moves the exit\nstderr: %s", code, stderr)
		}
		c := checkByID(t, decodeJSON[doctorReport](t, stdout), "pre-push-hook")
		if c.Status != "advice" || !strings.Contains(c.Observed, "no default branch for origin") ||
			!strings.Contains(c.Fix, "git remote set-head 'origin' -a") {
			t.Errorf("a dangling origin/HEAD must be advice naming origin and the fix, got %s: %s (fix %q)", c.Status, c.Observed, c.Fix)
		}

		testutil.Git(t, work, "akira-toriyama", "remote", "set-head", "origin", "-a")
		_, stdout, _ = runGlyph(t, "doctor", "--json")
		if c := checkByID(t, decodeJSON[doctorReport](t, stdout), "pre-push-hook"); c.Status != "pass" {
			t.Errorf("with origin/HEAD naming a ref that exists, pre-push-hook = %s (%s), want pass", c.Status, c.Observed)
		}
	})

	// A recorded default branch whose commit this clone holds and cannot
	// read is git failing, not a name that holds nothing: set-head repairs no
	// object store. The heads are an input like any other, so the check is
	// could-not-run at 4, and its fix names what must change first — the
	// object git could not read, which `git fsck` names — not a re-run from a
	// checkout doctor is already inside.
	t.Run("a recorded default branch whose commit git cannot read is could-not-run naming the object store", func(t *testing.T) {
		usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
		useDoctorCheckout(t, pinnedCaller)
		installCurrentHook(t, hook.Kinds()[0], hook.Kinds()[1])
		stubGlyphOnPATH(t, 3)
		testutil.Git(t, ".", "akira-toriyama", "remote", "add", "origin", "https://example.invalid/o/r.git")
		recordOriginHead(t)
		target := testutil.Git(t, ".", "akira-toriyama", "rev-parse", "refs/remotes/origin/main")
		object := filepath.Join(".git", "objects", target[:2], target[2:])
		if err := os.Chmod(object, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(object, nil, 0o600); err != nil {
			t.Fatal(err)
		}

		code, stdout, stderr := runGlyph(t, "doctor", "--json")
		if code != 4 {
			t.Fatalf("doctor exited %d, want 4 — the recorded head's commit could not be read\nstderr: %s", code, stderr)
		}
		c := checkByID(t, decodeJSON[doctorReport](t, stdout), "pre-push-hook")
		if c.Status != "unknown" || !strings.Contains(c.Observed, "is empty") {
			t.Errorf("a target git cannot read must be unknown carrying git's line, got %s: %s", c.Status, c.Observed)
		}
		if !strings.Contains(c.Fix, "git fsck") || !strings.Contains(c.Fix, "re-run") || strings.Contains(c.Fix, "set-head") {
			t.Errorf("the fix must name the object store as the condition, then the re-run, never set-head: %q", c.Fix)
		}
	})

	// A remote name git's config accepts and its refs refuse can record no
	// default branch at all. `git symbolic-ref` answers that 128, not the 1 of
	// an absent ref, and read as a failure it made pre-push-hook could-not-run
	// and an all-green machine's doctor exit 4 — over a remote the hook can
	// block nothing on either (measured on 8dacf7d). `git remote add` refuses
	// such a name; a hand-edited config does not. origin's head is recorded,
	// so the advice is this remote's alone.
	t.Run("a remote whose name can hold no ref is the same advice, not could-not-run", func(t *testing.T) {
		usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
		useDoctorCheckout(t, pinnedCaller)
		installCurrentHook(t, hook.Kinds()[0], hook.Kinds()[1])
		stubGlyphOnPATH(t, 3)
		testutil.Git(t, ".", "akira-toriyama", "remote", "add", "origin", "https://example.invalid/o/r.git")
		recordOriginHead(t)
		testutil.Git(t, ".", "akira-toriyama", "config", "remote.mirror..x.url", "https://example.invalid/o/mirror.git")

		code, stdout, stderr := runGlyph(t, "doctor", "--json")
		if code != 0 {
			t.Fatalf("doctor exited %d, want 0 — advice never moves the exit\nstderr: %s", code, stderr)
		}
		c := checkByID(t, decodeJSON[doctorReport](t, stdout), "pre-push-hook")
		if c.Status != "advice" || !strings.Contains(c.Observed, "no default branch for mirror..x") {
			t.Errorf("a remote that can record no head must be advice naming it, got %s: %s", c.Status, c.Observed)
		}
		if c.Fix != hook.SetHeadRemedy("mirror..x", false) {
			t.Errorf("set-head cannot record a head under mirror..x; the fix must rename it, got %q", c.Fix)
		}
	})

	// A remote name holding a space is read whole: cut at the first space of
	// `git config --get-regexp`'s `key value` line, this advice names a remote
	// `my` that does not exist.
	t.Run("a remote whose name holds a space is named whole", func(t *testing.T) {
		usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
		useDoctorCheckout(t, pinnedCaller)
		installCurrentHook(t, hook.Kinds()[0], hook.Kinds()[1])
		stubGlyphOnPATH(t, 3)
		testutil.Git(t, ".", "akira-toriyama", "config", "remote.my fork.url", "https://example.invalid/me/r.git")

		code, stdout, stderr := runGlyph(t, "doctor", "--json")
		if code != 0 {
			t.Fatalf("doctor exited %d, want 0 — advice never moves the exit\nstderr: %s", code, stderr)
		}
		c := checkByID(t, decodeJSON[doctorReport](t, stdout), "pre-push-hook")
		if c.Status != "advice" || !strings.Contains(c.Observed, "no default branch for my fork,") {
			t.Errorf("the advice must name the remote `my fork`, got %s: %s", c.Status, c.Observed)
		}
		// git cannot place `my fork` in a ref: set-head exits 129 unquoted and
		// 1 quoted, so the fix renames its section (DESIGN §7).
		if c.Fix != hook.SetHeadRemedy("my fork", false) {
			t.Errorf("the fix for `my fork` must rename its section, got %q", c.Fix)
		}
	})

	// The fired hook warns and passes every commit when `command -v glyph` finds
	// nothing, and the generic pass-through's fix sends the reader to check what
	// that command resolves to, which is nothing.
	t.Run("glyph absent from PATH is its own diagnosis", func(t *testing.T) {
		usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
		useDoctorCheckout(t, pinnedCaller)
		installCurrentHook(t, hook.Kinds()[0])
		pathWithOnlyGit(t)

		code, stdout, stderr := runGlyph(t, "doctor", "--json")
		rep := decodeJSON[doctorReport](t, stdout)
		if code != 3 {
			t.Fatalf("a dead local gate must fail doctor (exit 3), got %d\nstderr: %s", code, stderr)
		}
		c := checkByID(t, rep, "commit-msg-hook-fires")
		if c.Status != "fail" || !strings.Contains(c.Observed, "glyph is not on PATH") {
			t.Errorf("the check must fail naming the absence, got %s: %s", c.Status, c.Observed)
		}
		if !strings.Contains(c.Message, "passes every commit") {
			t.Errorf("the message must say what the hook does without glyph: %q", c.Message)
		}
		if strings.Contains(c.Fix, "wrapper") {
			t.Errorf("no wrapper was observed, and the fix repairs one: %q", c.Fix)
		}
		if s := checkByID(t, rep, "commit-msg-hook"); s.Status != "pass" {
			t.Errorf("the byte-compare must still pass (the bytes ARE current), got %s", s.Status)
		}
	})

	// A hook a signal killed reached no verdict: read as the block, the report
	// says the gate works.
	t.Run("a hook killed by a signal is could-not-run", func(t *testing.T) {
		usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
		useDoctorCheckout(t, pinnedCaller)
		installCurrentHook(t, hook.Kinds()[0])
		bin := t.TempDir()
		writeExecutable(t, filepath.Join(bin, "glyph"), "#!/bin/sh\nkill -9 $PPID\n")
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

		code, stdout, stderr := runGlyph(t, "doctor", "--json")
		if code != 4 {
			t.Fatalf("doctor exited %d, want 4 — the probe reached no verdict\nstderr: %s", code, stderr)
		}
		c := checkByID(t, decodeJSON[doctorReport](t, stdout), "commit-msg-hook-fires")
		if c.Status != "unknown" || !strings.Contains(c.Observed, "exited -1") {
			t.Errorf("a killed hook must be unknown, got %s: %s", c.Status, c.Observed)
		}
	})

	t.Run("a foreign hook is not fired", func(t *testing.T) {
		usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
		useDoctorCheckout(t, pinnedCaller)
		writeExecutable(t, filepath.Join(".git", "hooks", "commit-msg"), "#!/bin/sh\nexit 1\n")
		// A PATH stub that would make any firing VISIBLE as a wrong verdict:
		// were the foreign hook executed, it would exit 1 and the check could
		// not report "nothing to fire".
		stubGlyphOnPATH(t, 3)

		code, stdout, stderr := runGlyph(t, "doctor", "--json")
		rep := decodeJSON[doctorReport](t, stdout)
		if code != 0 {
			t.Fatalf("doctor exited %d, want 0\nstderr: %s", code, stderr)
		}
		c := checkByID(t, rep, "commit-msg-hook-fires")
		if c.Status != "pass" || !strings.Contains(c.Observed, "nothing to fire") {
			t.Errorf("someone else's hook is theirs to run — the probe must not fire it, got %s: %s",
				c.Status, c.Observed)
		}
	})
}

// recordOriginHead points refs/remotes/origin/HEAD at a refs/remotes/origin/main
// that exists, as a clone records it, without moving HEAD or firing a hook:
// doctor's checkouts here have no commit, and a name with no ref records nothing.
func recordOriginHead(t *testing.T) {
	t.Helper()
	tree := testutil.Git(t, ".", "akira-toriyama", "hash-object", "-t", "tree", "-w", os.DevNull)
	commit := testutil.Git(t, ".", "akira-toriyama", "commit-tree", "-m", ":tada:= the remote's tip", tree)
	testutil.Git(t, ".", "akira-toriyama", "update-ref", "refs/remotes/origin/main", commit)
	testutil.Git(t, ".", "akira-toriyama", "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
}

// pathWithOnlyGit leaves git as the one thing PATH resolves, so the fired hook's
// `command -v glyph` finds nothing — on a machine whose own PATH holds a glyph
// beside its git, a directory off the real PATH is what makes that true.
func pathWithOnlyGit(t *testing.T) {
	t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatalf("git: %v", err)
	}
	bin := t.TempDir()
	writeExecutable(t, filepath.Join(bin, "git"), "#!/bin/sh\nexec "+realGit+" \"$@\"\n")
	t.Setenv("PATH", bin)
}

// checkByID returns the one check with the given id, failing the test when
// the report does not carry it — the ids are the report's API, so a missing
// one is a contract break.
func checkByID(t *testing.T, rep doctorReport, id string) doctorCheck {
	t.Helper()
	for _, c := range rep.Checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("report carries no %q check (ids are the stable machine surface)", id)
	panic("unreachable")
}

// TestDoctorSquashPolicyDriftFails is the drift that motivated the command:
// glyph-livefire sat on PR_TITLE / PR_BODY for weeks with every workflow green.
// Both halves must fail (exit 3), name the consequence, and hand over the exact
// command that fixes them.
func TestDoctorSquashPolicyDriftFails(t *testing.T) {
	drifted := `"allow_squash_merge":true,"allow_merge_commit":false,"allow_rebase_merge":false,` +
		`"squash_merge_commit_title":"PR_TITLE","squash_merge_commit_message":"PR_BODY"`
	usePR(t, doctorServer(t, apiRepoObject(drifted)))
	useDoctorCheckout(t, pinnedCaller)

	code, stdout, stderr := runGlyph(t, "doctor")
	if code != 3 {
		t.Fatalf("a drifted squash policy exited %d, want 3 (the repository violates what glyph enforces)", code)
	}
	for _, want := range []string{
		"squash_merge_commit_title=PR_TITLE",
		"gh api -X PATCH repos/akira-toriyama/glyph -f squash_merge_commit_title=COMMIT_OR_PR_TITLE",
		"gh api -X PATCH repos/akira-toriyama/glyph -f squash_merge_commit_message=COMMIT_MESSAGES",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the report does not say what to DO — missing %q:\n%s", want, stdout)
		}
	}
	// The findings must also reach an Actions log as annotations...
	if strings.Count(stderr, "::warning::") != 2 {
		t.Errorf("want one ::warning:: annotation per failing check:\n%s", stderr)
	}
	// ...and the envelope must carry the failing ids as machine details.
	env := decodeErrorEnvelope(t, stderr[strings.Index(stderr, "{"):])
	if env.Code != 3 {
		t.Fatalf("envelope code = %d, want 3", env.Code)
	}
	var ids []string
	if err := json.Unmarshal(env.Details, &ids); err != nil {
		t.Fatalf("details are not a list of ids: %v", err)
	}
	if len(ids) != 2 || ids[0] != "squash-commit-title" || ids[1] != "squash-commit-message" {
		t.Errorf("details = %v, want both squash policy ids", ids)
	}
}

// TestDoctorMergeMethodsAreAdviceNotFailure pins the deliberate severity call.
// The walk resolves a merge commit to its pull (t-7zt7), so the setting costs
// no bump and reporting it as a failure would be crying wolf — so it is
// advice, it annotates as a ::notice::, and it must NOT move the exit code.
func TestDoctorMergeMethodsAreAdviceNotFailure(t *testing.T) {
	permissive := `"allow_squash_merge":true,"allow_merge_commit":true,"allow_rebase_merge":true,` +
		`"squash_merge_commit_title":"COMMIT_OR_PR_TITLE","squash_merge_commit_message":"COMMIT_MESSAGES"`
	usePR(t, doctorServer(t, apiRepoObject(permissive)))
	useDoctorCheckout(t, pinnedCaller)

	code, stdout, stderr := runGlyph(t, "doctor")
	if code != 0 {
		t.Fatalf("permissive merge methods exited %d, want 0 — a house convention is not a gate", code)
	}
	if !strings.Contains(stdout, "15 pass, 0 fail, 2 advice") {
		t.Errorf("merge and rebase must report as advice:\n%s", stdout)
	}
	if strings.Count(stderr, "::notice::") != 2 {
		t.Errorf("advice must annotate as a notice, never a warning:\n%s", stderr)
	}
	if strings.Contains(stderr, "::warning::") {
		t.Errorf("no warning may be raised for a setting glyph handles correctly:\n%s", stderr)
	}
}

// TestDoctorSquashDisabledFails: squash being ENABLED is the load-bearing one —
// not because it is the only style the walk resolves (every style is; GitHub
// names whichever commit represents the merge), but because it is the only one
// that survives the API being dark. DESIGN §4's fallback classifies a commit
// from its own message, and only a squash commit is both the pull request's key
// and a classifiable gitmoji subject.
func TestDoctorSquashDisabledFails(t *testing.T) {
	off := `"allow_squash_merge":false,"allow_merge_commit":true,"allow_rebase_merge":false,` +
		`"squash_merge_commit_title":"COMMIT_OR_PR_TITLE","squash_merge_commit_message":"COMMIT_MESSAGES"`
	code, rep, _ := runDoctorJSON(t, off, pinnedCaller)
	if code != 3 {
		t.Fatalf("squash merging off exited %d, want 3", code)
	}
	if got := checkByID(t, rep, "squash-merge-enabled").Status; got != "fail" {
		t.Errorf("squash-merge-enabled = %s, want fail", got)
	}
	if got := checkByID(t, rep, "merge-commit-enabled").Status; got != "advice" {
		t.Errorf("merge-commit-enabled = %s, want advice even here — the severities are independent", got)
	}
	if rep.OK {
		t.Error("ok must be false when a check failed")
	}
}

// TestDoctorMissingConfigFailsAtTheLintCode pins the exit decided for the
// config-first invariant: an absent glyph.toml is a finding about the
// repository — its whole gate is down, every verdict command refuses to run —
// so doctor fails it at 3, the convention class. Not 2: doctor's invocation
// was fine, and unlike the verdict commands it was ASKED whether the
// repository satisfies glyph's preconditions. Not 4: the absence was observed,
// nothing was unverifiable.
func TestDoctorMissingConfigFailsAtTheLintCode(t *testing.T) {
	usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
	useDoctorCheckout(t, pinnedCaller)
	if err := os.Remove("glyph.toml"); err != nil {
		t.Fatalf("remove glyph.toml: %v", err)
	}
	code, stdout, _ := runGlyph(t, "doctor", "--json")
	rep := decodeJSON[doctorReport](t, stdout)
	if code != 3 {
		t.Fatalf("doctor on an uninitialized repository exited %d, want 3", code)
	}
	if got := checkByID(t, rep, "glyph-toml-loads").Status; got != "fail" {
		t.Errorf("glyph-toml-loads = %s, want fail", got)
	}
	if got := checkByID(t, rep, "squash-merge-enabled").Status; got != "pass" {
		t.Errorf("squash-merge-enabled = %s, want pass — independence holds in this direction too", got)
	}
	// The file is loaded once, by doctorRun, and the checks that read it are
	// handed what it loaded: nothing. A stand-in config on a load failure
	// (an empty one, a stale one) would pass both over a file nobody read.
	assertDependentsUnread(t, rep)
}

// TestDoctorUnloadableConfigLeavesTheDependentsUnread is the second load
// failure: a glyph.toml that exists and does not load. glyph-toml-loads
// fails with the loader's error, and the checks that read the loaded file
// are handed nothing — a stand-in reserved for this arm (one the missing-file
// case cannot see) would pass both over a file the loader rejected, behind
// the same exit 3.
func TestDoctorUnloadableConfigLeavesTheDependentsUnread(t *testing.T) {
	usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
	useDoctorCheckout(t, pinnedCaller)
	if err := os.WriteFile("glyph.toml", []byte("schema = 999\n"), 0o600); err != nil {
		t.Fatalf("write glyph.toml: %v", err)
	}
	code, stdout, _ := runGlyph(t, "doctor", "--json")
	rep := decodeJSON[doctorReport](t, stdout)
	if code != 3 {
		t.Fatalf("doctor on a glyph.toml that does not load exited %d, want 3", code)
	}
	if c := checkByID(t, rep, "glyph-toml-loads"); c.Status != "fail" || !strings.Contains(c.Observed, "does not load") {
		t.Errorf("glyph-toml-loads = %s (%s), want fail carrying the loader's verdict", c.Status, c.Observed)
	}
	assertDependentsUnread(t, rep)
}

// TestDoctorFailsAConfigStillCarryingCommitStyle: doctor's subject is the
// repository's configuration (DESIGN §7), so a glyph.toml still carrying the
// removed [commit] style line fails glyph-toml-loads at 3, with the loader's
// error naming the key to delete; the verdict commands refuse the same file
// at 2 (TestLintCannotLoadAConfigStillCarryingCommitStyle).
func TestDoctorFailsAConfigStillCarryingCommitStyle(t *testing.T) {
	usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
	useDoctorCheckout(t, pinnedCaller)
	if err := os.WriteFile("glyph.toml", []byte(configWithCommitStyle), 0o600); err != nil {
		t.Fatalf("write glyph.toml: %v", err)
	}
	code, stdout, stderr := runGlyph(t, "doctor", "--json")
	rep := decodeJSON[doctorReport](t, stdout)
	if code != 3 {
		t.Fatalf("doctor on a glyph.toml still carrying [commit] style exited %d, want 3\nstderr: %s", code, stderr)
	}
	if c := checkByID(t, rep, "glyph-toml-loads"); c.Status != "fail" || !strings.Contains(c.Observed, "commit.style") {
		t.Errorf("glyph-toml-loads = %s (%s), want fail naming commit.style", c.Status, c.Observed)
	}
}

// TestDoctorUnreadableConfigLeavesTheDependentsUnread is the third load
// failure: a glyph.toml the filesystem refuses to read. glyph-toml-loads is
// unknown (its content was never observed), and the checks that read the
// loaded file are handed nothing — a stand-in reserved for a read failure
// (one neither the missing nor the invalid case can see) would pass both
// over bytes nobody saw, behind the same exit 4.
func TestDoctorUnreadableConfigLeavesTheDependentsUnread(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root, where an unreadable file does not exist")
	}
	usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
	useDoctorCheckout(t, pinnedCaller)
	if err := os.Chmod("glyph.toml", 0o000); err != nil {
		t.Fatalf("chmod glyph.toml: %v", err)
	}
	code, stdout, _ := runGlyph(t, "doctor", "--json")
	rep := decodeJSON[doctorReport](t, stdout)
	if code != 4 {
		t.Fatalf("doctor on a glyph.toml it cannot read exited %d, want 4 (unverified)", code)
	}
	if c := checkByID(t, rep, "glyph-toml-loads"); c.Status != "unknown" || !strings.Contains(c.Observed, "could not be read") {
		t.Errorf("glyph-toml-loads = %s (%s), want unknown — nothing about the content was observed", c.Status, c.Observed)
	}
	assertDependentsUnread(t, rep)
}

// TestDoctorConfigThatIsNotAFileFailsAtTheMissingCode is the fourth load
// failure: a glyph.toml path holding a directory, a named pipe or a link that
// resolves to no file. doctor exits what it exits for a missing file (3,
// glyph-toml-loads failed), since what is there was observed, and the checks
// that read the loaded file are handed nothing. Opened without a stat first, a
// directory is unknown at exit 4 and a named pipe hangs doctor in the read
// (t-zvax); read through os.Stat alone (the loader
// mutation row config-stat-reads-a-broken-link-as-missing-or-unreadable
// restores), a link to itself, through a file or to an over-long name is
// unknown at exit 4.
func TestDoctorConfigThatIsNotAFileFailsAtTheMissingCode(t *testing.T) {
	for _, k := range testutil.NotAFileShapes {
		t.Run(k.Shape, func(t *testing.T) {
			usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
			useDoctorCheckout(t, pinnedCaller)
			if err := os.Remove("glyph.toml"); err != nil {
				t.Fatalf("remove glyph.toml: %v", err)
			}
			if err := k.Stage("glyph.toml"); err != nil {
				t.Fatalf("staging %s as glyph.toml: %v", k.Kind, err)
			}
			code, stdout, stderr := runGlyphWithin(t, 30*time.Second, "doctor", "--json")
			if code != 3 {
				t.Fatalf("doctor on a glyph.toml that is %s exited %d, want 3 — the code a missing one answers\nstderr: %s", k.Kind, code, stderr)
			}
			rep := decodeJSON[doctorReport](t, stdout)
			if c := checkByID(t, rep, "glyph-toml-loads"); c.Status != "fail" || !strings.Contains(c.Observed, "is "+k.Kind) {
				t.Errorf("glyph-toml-loads = %s (%s), want fail naming what is at the path", c.Status, c.Observed)
			}
			assertDependentsUnread(t, rep)
		})
	}
}

// assertDependentsUnread holds the two checks that read the loaded glyph.toml
// to the one state doctorRun leaves them in when it loaded nothing: unknown,
// pointing at the check that owns the reason.
func assertDependentsUnread(t *testing.T, rep doctorReport) {
	t.Helper()
	for _, id := range []string{"package-paths-exist", "root-line-tags"} {
		c := checkByID(t, rep, id)
		if c.Status != "unknown" || !strings.Contains(c.Observed, "glyph-toml-loads") {
			t.Errorf("%s = %s (%s), want unknown pointing at glyph-toml-loads — the file was never loaded, so it read nothing", id, c.Status, c.Observed)
		}
	}
}

// TestDoctorOutsideACheckoutHandsNoConfigToTheReport: with no top level for
// git to name there is no glyph.toml to load, and doctorRun must hand the
// report nothing — not the glyph.toml in the current directory, which no
// verdict command reads. A fallback load there turns package-paths-exist and
// root-line-tags into passes over that file, while the exit (4,
// glyph-toml-loads unverified) stays the same and hides it.
func TestDoctorOutsideACheckoutHandsNoConfigToTheReport(t *testing.T) {
	testutil.RequireGit(t)
	usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
	cwd := t.TempDir()
	t.Chdir(cwd)
	preset, ok := config.Preset("gemoji")
	if !ok {
		t.Fatalf("gemoji preset missing")
	}
	if err := os.WriteFile(filepath.Join(cwd, "glyph.toml"), preset, 0o600); err != nil {
		t.Fatalf("write glyph.toml: %v", err)
	}
	code, stdout, stderr := runGlyph(t, "doctor", "--repo", "akira-toriyama/glyph", "--json")
	rep := decodeJSON[doctorReport](t, stdout)
	if code != 4 {
		t.Fatalf("doctor outside a checkout exited %d, want 4 (unverified)\nstderr: %s", code, stderr)
	}
	c := checkByID(t, rep, "glyph-toml-loads")
	if c.Status != "unknown" || !strings.Contains(c.Observed, "top level") {
		t.Errorf("glyph-toml-loads = %s (%s), want unknown carrying git's reason", c.Status, c.Observed)
	}
	assertDependentsUnread(t, rep)
}

// TestDoctorUnreportedSettingsAreUnknownNotFalse is the reason the settings
// decode into *bool. GitHub omits a repository's merge settings from the
// response given to a credential that may not see them; decoding that silence
// into false would report "squash merging is disabled" about a repository that
// has it on — a confident wrong answer from the tool whose whole job is
// telling the truth about configuration.
func TestDoctorUnreportedSettingsAreUnknownNotFalse(t *testing.T) {
	code, rep, stderr := runDoctorJSON(t, "", pinnedCaller)
	if code != 4 {
		t.Fatalf("a report with unreadable settings exited %d, want 4 (unverified, not verified-good)", code)
	}
	for _, id := range []string{"squash-merge-enabled", "merge-commit-enabled", "rebase-merge-enabled",
		"squash-commit-title", "squash-commit-message"} {
		if got := checkByID(t, rep, id).Status; got != "unknown" {
			t.Errorf("%s = %s, want unknown", id, got)
		}
	}
	// The two checks that did not need the settings still ran — independence.
	if got := checkByID(t, rep, "token-repo-read").Status; got != "pass" {
		t.Errorf("token-repo-read = %s, want pass (the read itself worked)", got)
	}
	if got := checkByID(t, rep, "workflow-glyph-pins").Status; got != "pass" {
		t.Errorf("workflow-glyph-pins = %s, want pass (it needs no API at all)", got)
	}
	if rep.OK {
		t.Error("ok must be false when a check could not run — nothing was proven")
	}
	if strings.Contains(stderr, "disabled") || strings.Contains(stderr, "=false") {
		t.Errorf("an unreported setting must never be described as off:\n%s", stderr)
	}
}

// TestDoctorTokenFailureDoesNotAbortTheReport: one failing API call must not
// take the rest of the report with it. The token check fails (that IS its
// question), the settings checks report could-not-run pointing at it, and the
// purely local pin check still answers.
func TestDoctorTokenFailureDoesNotAbortTheReport(t *testing.T) {
	failingAPI(t, http.StatusNotFound, `{"message":"Not Found"}`, nil)

	code, stdout, _ := runGlyph(t, "doctor", "--json")
	rep := decodeJSON[doctorReport](t, stdout)
	if code != 3 {
		t.Fatalf("exit %d, want 3 — a failed check outranks the ones it made unrunnable", code)
	}
	if got := checkByID(t, rep, "token-repo-read").Status; got != "fail" {
		t.Errorf("token-repo-read = %s, want fail (a failed read answers this check's question)", got)
	}
	if got := checkByID(t, rep, "squash-commit-title").Status; got != "unknown" {
		t.Errorf("squash-commit-title = %s, want unknown (it never observed anything)", got)
	}
	if got := checkByID(t, rep, "workflow-glyph-pins").Status; got != "pass" {
		t.Errorf("workflow-glyph-pins = %s, want pass — the local check needs no credential", got)
	}
	if c := checkByID(t, rep, "token-repo-read"); !strings.Contains(c.Message, "404") {
		t.Errorf("the token failure must explain GitHub's 404-for-private answer: %q", c.Message)
	}
}

// failingAPI points doctor at a server that answers every request with one
// status, body and set of headers — the shapes where the read fails.
func failingAPI(t *testing.T, status int, body string, headers map[string]string) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Retry-After: 0 on the first three of each four answers is a timing
		// knob, not a claim about GitHub's wire shape: without it a retryable
		// status here walks the 1s/4s/16s default schedule — four requests and
		// 21s of sleep per doctor run (measured 2026-10-21). The fourth answer
		// is the one a retried run classifies, so it carries exactly what the
		// row says: on it the header would read as a rate limit
		// (github.rateLimited). A status the loop does not retry is classified
		// on its first answer, and no such status reads the header. Header
		// honouring is itself pinned by internal/github/retry_test.go.
		if hits.Add(1)%4 != 0 {
			w.Header().Set("Retry-After", "0")
		}
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	usePR(t, srv)
	useDoctorCheckout(t, pinnedCaller)
}

// TestDoctorSplitsTheRepoReadOnWhatTheAPISaid is the line DESIGN §7 draws,
// through the whole report. A 401, a 403 that is no rate limit and a 404 are
// answers about the credential: token-repo-read fails at 3, and the fix is the
// credential. On the no-answer side a 401 reads "GitHub did not answer this read
// at all", and 4 tells a CI wrapper to retry it. A rate limit and a 5xx observed
// nothing: unknown at 4, and the fix is to re-run. The five settings checks read
// the same split for their remedy, or they tell a 502 to fix the credential beside
// a token check telling it to wait.
func TestDoctorSplitsTheRepoReadOnWhatTheAPISaid(t *testing.T) {
	const (
		refusedFix = "fix the credential and re-run"
		waitFix    = "re-run once the API answers again"
	)
	for _, tt := range []struct {
		name        string
		status      int
		body        string
		headers     map[string]string
		wantCode    int
		wantStatus  string
		wantTokenIn string
		wantFix     string
	}{
		{"a rejected token", http.StatusUnauthorized, `{"message":"Bad credentials"}`, nil,
			3, "fail", "GITHUB_TOKEN", refusedFix},
		{"a missing grant", http.StatusForbidden, `{"message":"Must have admin rights to Repository."}`, map[string]string{"X-RateLimit-Remaining": "4953"},
			3, "fail", "GITHUB_TOKEN", refusedFix},
		{"an SSO refusal", http.StatusForbidden, `{"message":"Resource protected by organization SAML enforcement. You must grant your OAuth token access to this organization."}`, nil,
			3, "fail", "GITHUB_TOKEN", refusedFix},
		{"no such repository for this credential", http.StatusNotFound, `{"message":"Not Found"}`, nil,
			3, "fail", "GITHUB_TOKEN", refusedFix},
		{"a primary rate limit", http.StatusForbidden, `{"message":"API rate limit exceeded for 203.0.113.7."}`, map[string]string{"X-RateLimit-Remaining": "0"},
			4, "unknown", waitFix, waitFix},
		{"a secondary rate limit", http.StatusForbidden, `{"message":"You have exceeded a secondary rate limit."}`, map[string]string{"Retry-After": "0"},
			4, "unknown", waitFix, waitFix},
		{"a rate limit at 429", http.StatusTooManyRequests, `{"message":"API rate limit exceeded for 203.0.113.7."}`, map[string]string{"X-RateLimit-Remaining": "0"},
			4, "unknown", waitFix, waitFix},
		{"a bad gateway", http.StatusBadGateway, `{"message":"Server Error"}`, nil,
			4, "unknown", waitFix, waitFix},
	} {
		t.Run(tt.name, func(t *testing.T) {
			failingAPI(t, tt.status, tt.body, tt.headers)

			code, stdout, stderr := runGlyph(t, "doctor", "--json")
			if code != tt.wantCode {
				t.Fatalf("exit %d, want %d\nstderr: %s", code, tt.wantCode, stderr)
			}
			rep := decodeJSON[doctorReport](t, stdout)
			token := checkByID(t, rep, "token-repo-read")
			if token.Status != tt.wantStatus || !strings.Contains(token.Fix, tt.wantTokenIn) {
				t.Errorf("token-repo-read = %s (fix %q), want %s with a fix naming %q", token.Status, token.Fix, tt.wantStatus, tt.wantTokenIn)
			}
			for _, id := range []string{"squash-merge-enabled", "merge-commit-enabled", "rebase-merge-enabled", "squash-commit-title", "squash-commit-message"} {
				if c := checkByID(t, rep, id); c.Status != "unknown" || c.Fix != tt.wantFix {
					t.Errorf("%s = %s (fix %q), want unknown with %q", id, c.Status, c.Fix, tt.wantFix)
				}
			}
			if rep.OK {
				t.Error("ok must be false: nothing below the read was observed")
			}
		})
	}
}

// TestDoctorUnansweredAPIIsCouldNotRunNotAViolation is the exit-code contract
// the fleet already codifies, pinned end to end. A 403 rate limit tells glyph
// NOTHING about the repository, so calling it a failed check — and exiting 3,
// "this repository does not satisfy what glyph assumes about it" — is a verdict
// on evidence that was never collected. lint.yml (shipped from this repo)
// branches on `.error.code == 3` to hard-fail and treats everything else as a
// retryable infra failure, so a transient GitHub answer classified as 3 would
// hard-fail a healthy repository, un-retryably, while every other glyph command
// classifies the same answer as 4.
func TestDoctorUnansweredAPIIsCouldNotRunNotAViolation(t *testing.T) {
	failingAPI(t, http.StatusForbidden, `{"message":"API rate limit exceeded for 203.0.113.7"}`, map[string]string{"X-RateLimit-Remaining": "0"})

	code, stdout, _ := runGlyph(t, "doctor", "--json")
	rep := decodeJSON[doctorReport](t, stdout)
	if code != 4 {
		t.Fatalf("a rate-limited read exited %d, want 4 — nothing about the repository was observed", code)
	}
	if got := checkByID(t, rep, "token-repo-read").Status; got != "unknown" {
		t.Errorf("token-repo-read = %s, want unknown: an answer glyph never got is not a finding", got)
	}
	if rep.Counts.Fail != 0 {
		t.Errorf("counts = %+v, want 0 fail — a report that says '0 fail' must not exit on a failure", rep.Counts)
	}
	if rep.Counts.Unknown != 7 {
		t.Errorf("counts = %+v, want the 7 API-backed checks unknown (the local pin check still ran)", rep.Counts)
	}
	if got := checkByID(t, rep, "workflow-glyph-pins").Status; got != "pass" {
		t.Errorf("workflow-glyph-pins = %s, want pass — it needs no API at all", got)
	}

	// The same contract on the machine envelope a CI wrapper actually parses:
	// the code a jq branch reads must be 4, never the gate code. (--json makes
	// the error silent — the payload carries every field — so the envelope only
	// exists on the human run.)
	code, _, stderr := runGlyph(t, "doctor")
	if code != 4 {
		t.Fatalf("the human run exited %d, want 4", code)
	}
	env := decodeErrorEnvelope(t, stderr[strings.Index(stderr, "{"):])
	if env.Code != 4 {
		t.Fatalf("envelope code = %d, want 4 — `.error.code == 3` means a convention violation to the fleet's wrappers", env.Code)
	}
}

// cancelOnceAsked returns a context cancelled once the fake git has touched
// asked — the read under test is in flight — and a check, called after the
// run, that fails the test unless it was. Without that check a cancel that
// lands elsewhere passes: on a loaded machine the API read can still be in
// flight when the safety net fires, the rerr half of the guard carries 130
// out, and a mutation dropping the read under test survives (measured on
// 934288b at load average 33-38 with a 4s net: three of the six doctor
// interrupt rows survived, a different three each run, and a fake API
// answering after 5s turned the top-level row's test green over the mutated
// tree with the fake git never reached). The net is 25s, under the fakes' 30s
// sleep, so it bounds only a run that never reaches the read. A red "never
// reached" on an unmutated tree is that net firing under heavy load: re-run
// the test alone — the stall itself is unexplained, and no mechanism tracks it.
func cancelOnceAsked(t *testing.T, asked string) (context.Context, func(read string)) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		defer cancel()
		deadline := time.Now().Add(25 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(asked); err == nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}()
	return ctx, func(read string) {
		t.Helper()
		if _, err := os.Stat(asked); err != nil {
			t.Fatalf("the fake git never reached %s, so the cancel landed elsewhere and the run proves nothing: %v", read, err)
		}
	}
}

// blockingGit puts a fake git on PATH that runs prelude, touches a marker to
// say the read prelude did not answer is in flight, and blocks; it returns
// the marker's path for cancelOnceAsked. `exec` hands the pipe fds to a
// /dev/null-redirected sleep so the harness's output copy sees EOF at once
// and the kill on cancel is all Wait waits for.
func blockingGit(t *testing.T, prelude string) (asked string) {
	t.Helper()
	bin := t.TempDir()
	asked = filepath.Join(bin, "asked")
	writeExecutable(t, filepath.Join(bin, "git"), "#!/bin/sh\nPATH=/usr/bin:/bin\n"+prelude+"touch "+asked+"\nexec sleep 30 </dev/null >/dev/null 2>&1\n")
	t.Setenv("PATH", bin)
	return asked
}

// TestFirstInterruptChecksEveryRead pins the predicate doctorRun guards its two
// independent reads with. The order matters only for which error carries out;
// what must never regress is that the SECOND position is consulted at all —
// see TestDoctorInterruptDuringHooksReadCarriesOut for why cancelling before
// the run cannot cover that.
func TestFirstInterruptChecksEveryRead(t *testing.T) {
	interrupt := core.Interrupted()
	plain := core.APIf("git: boom")

	if got := firstInterrupt(nil, nil); got != nil {
		t.Errorf("firstInterrupt(nil, nil) = %v, want nil", got)
	}
	if got := firstInterrupt(plain, nil); got != nil {
		t.Errorf("a plain failure is not an abort; got %v, want nil", got)
	}
	if got := firstInterrupt(nil, interrupt); got == nil {
		t.Error("an interrupt in the SECOND read was not seen — that is the laundering defect")
	}
	if got := firstInterrupt(interrupt, plain); !errors.Is(got, error(interrupt)) {
		t.Errorf("the first interrupt should carry out verbatim; got %v", got)
	}
}

// Doctor's git reads in the order doctorRun issues them, each as the case arm
// a fake git answers it with. interruptDoctor answers the arms it is given,
// so the first read past them is the one the interrupt lands in.
const (
	answersHooksPath   = "*--git-path*) echo .git/hooks; exit 0;;\n"
	answersTopLevel    = "*--show-toplevel*) pwd; exit 0;;\n"
	answersTags        = "*\" tag \"*) exit 0;;\n"
	answersHeadTrees   = "*\" ls-tree \"*) exit 0;;\n"
	answersActionFiles = "*\" ls-files \"*) exit 0;;\n"
)

// interruptDoctor runs `doctor --json` in the caller's checkout against a
// healthy API and a fake git that answers the given arms, signals that the
// next read is in flight and blocks; the context is cancelled once it has.
// The run must exit 130 with nothing on stdout: an interrupt is the user's
// own abort, never a check result. The code alone cannot tell a guarded read
// from an unguarded one — run (root.go) ends every cancelled run that did not
// succeed at 130 (TestACancelledRunIsInterruptedUnlessItSucceeded) — so the
// stdout assertion is the one that bites: an unguarded read writes the report,
// the interrupted check rendered as could-not-run.
func interruptDoctor(t *testing.T, read string, answers ...string) {
	t.Helper()
	usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
	prelude := ""
	if len(answers) > 0 {
		prelude = "case \"$*\" in\n" + strings.Join(answers, "") + "esac\n"
	}
	asked := blockingGit(t, prelude)

	ctx, reached := cancelOnceAsked(t, asked)
	code, stdout, _ := runGlyphCtx(t, ctx, "doctor", "--json")
	reached(read)
	if code != 130 {
		t.Fatalf("doctor exited %d, want 130 — an interrupt in %s is the user's own abort, not a check result", code, read)
	}
	if stdout != "" {
		t.Errorf("doctor wrote a report over an interrupted run (the abort was laundered into a finding):\n%s", stdout)
	}
}

// TestDoctorInterruptDuringHooksReadCarriesOut pins the guard over doctor's
// hooks read. Every read runs before the guard, and the signal lands in
// whichever is in flight. Carried out as a plain read failure, a SIGTERM
// landing in the hooks read writes a report with commit-msg-hook rendered as
// "could not run: … interrupted" — a check result over a run its operator
// stopped. The exit is 130 either way (run in root.go answers 130 for a
// cancelled run that did not succeed), so what the guard adds, and what this
// test bites on, is the empty stdout: nothing written, as when the same signal
// lands in the API read.
//
// The choreography exists because the trivial arrangement proves nothing:
// cancelling the context BEFORE the run makes the API read interrupted and the
// rerr half of the guard fires first, green with or without the herr half. So
// the API read completes against a healthy fake, and only when the fake git
// signals that the hooks read is in flight is the context cancelled.
func TestDoctorInterruptDuringHooksReadCarriesOut(t *testing.T) {
	useDoctorCheckout(t, pinnedCaller)
	interruptDoctor(t, "the hooks read")
}

// TestDoctorInterruptDuringTopLevelReadCarriesOut is the same guard, third
// read. Cancellation is sticky, so a signal landing in the FIRST git read
// leaves every later read interrupted too and a guard missing herr alone is
// covered by terr — which is exactly why the test above cannot defend terr:
// the one window where terr is the ONLY carrier is a signal landing after the
// hooks read already succeeded, while the top-level read (the config check's
// input) is in flight. So here the fake git answers --git-path and blocks on
// --show-toplevel, and only then is the context cancelled.
func TestDoctorInterruptDuringTopLevelReadCarriesOut(t *testing.T) {
	useDoctorCheckout(t, pinnedCaller)
	interruptDoctor(t, "the top-level read", answersHooksPath)
}

// TestDoctorInterruptDuringTagsReadCarriesOut is the same guard, fourth read:
// the tag list the root-line check reads (DESIGN §4.1) is the LAST git
// subprocess before the report, so a signal landing after the hooks read and
// the top-level read both succeeded, while `git tag --list` is in flight, is
// carried by tagsErr alone. Left out of the guard it writes the report with
// root-line-tags rendered could-not-run — a check result on a run the operator
// stopped. The exit is 130 either way (run in root.go ends a cancelled run that
// did not succeed there), so the empty stdout is what this test bites on. The
// fake git answers --git-path and --show-toplevel and blocks on tag.
func TestDoctorInterruptDuringTagsReadCarriesOut(t *testing.T) {
	useDoctorCheckout(t, pinnedCaller)
	interruptDoctor(t, "the tags read", answersHooksPath, answersTopLevel)
}

// TestDoctorInterruptDuringHeadTreesReadCarriesOut is the same guard, fifth
// read: HEAD's tree listing the package-paths check reads runs after the tag
// list, so a signal landing there — every earlier read already answered — is
// carried by treesErr alone, and left out of the guard it writes the report
// with package-paths-exist rendered could-not-run. The exit is 130 either way
// (run in root.go ends a cancelled run that did not succeed there), so the
// empty stdout is what this test bites on. The fake git answers the hooks,
// top-level and tag reads and blocks on ls-tree.
func TestDoctorInterruptDuringHeadTreesReadCarriesOut(t *testing.T) {
	useDoctorCheckout(t, pinnedCaller)
	interruptDoctor(t, "the tree listing", answersHooksPath, answersTopLevel, answersTags)
}

// TestDoctorInterruptDuringActionFilesReadCarriesOut is the same guard, sixth
// read: the action-file listing the pin scan reads runs after HEAD's tree
// listing, so a signal landing there is carried by actionErr alone, and left
// out of the guard it writes the report with workflow-glyph-pins rendered
// could-not-run. The exit is 130 either way (run in root.go ends a cancelled
// run that did not succeed there), so the empty stdout is what this test bites
// on. The fake git answers every earlier read and blocks on ls-files.
func TestDoctorInterruptDuringActionFilesReadCarriesOut(t *testing.T) {
	useDoctorCheckout(t, pinnedCaller)
	interruptDoctor(t, "the action-file listing", answersHooksPath, answersTopLevel, answersTags, answersHeadTrees)
}

// TestDoctorInterruptDuringRemoteHeadsReadCarriesOut is the same guard, last
// read: with a byte-identical pre-push hook installed, doctor asks git for each
// remote's recorded default branch after every other read, so a signal landing
// there is carried by headsErr alone — left out of the guard it writes the
// report with pre-push-hook rendered could-not-run. The exit is 130 either way
// (run in root.go ends a cancelled run that did not succeed there), so the
// empty stdout is what this test bites on. The fake git answers every earlier
// read and blocks on `config --get-regexp`.
func TestDoctorInterruptDuringRemoteHeadsReadCarriesOut(t *testing.T) {
	useDoctorCheckout(t, pinnedCaller)
	installCurrentHook(t, hook.Kinds()[1])
	interruptDoctor(t, "the remote-heads read", answersHooksPath, answersTopLevel, answersTags, answersHeadTrees, answersActionFiles)
}

// TestDoctorInterruptDuringRefNameProbeCarriesOut is the same guard one read
// deeper, inside the remote-heads read: for a remote whose name git's config
// accepts and its refs refuse (`remote.mirror..x.url`), `git symbolic-ref`
// fails 128 and DefaultBranch then asks `git check-ref-format` whether the name
// can hold a ref at all. A signal landing in that probe kills the child, and a
// probe that reads the kill as "git could not say" hands back the symbolic-ref
// failure in the interrupt's place — headsErr carries no interrupt, the guard
// sees none, and doctor writes the report with pre-push-hook rendered
// could-not-run on a run the operator stopped (found by t-8rxf's review,
// 2026-10-28). The exit is 130 either way (run in root.go ends a cancelled run
// that did not succeed there), so the empty stdout is what this test bites on.
// The fake git answers every read before it through the real git — config and
// symbolic-ref included — and blocks on check-ref-format.
func TestDoctorInterruptDuringRefNameProbeCarriesOut(t *testing.T) {
	useDoctorCheckout(t, pinnedCaller)
	installCurrentHook(t, hook.Kinds()[1])
	testutil.Git(t, ".", "akira-toriyama", "config", "remote.mirror..x.url", "https://example.invalid/o/mirror.git")
	interruptDoctor(t, "the ref-name probe", answersHooksPath, answersTopLevel, answersTags, answersHeadTrees, answersActionFiles,
		"*\" config \"*|*\" symbolic-ref \"*) exec git \"$@\";;\n")
}

// TestDoctorSIGINTDuringTheProbeClaimCarriesOut pins the guard over the one
// set of reads that hands no error back. With glyph's own commit-msg hook
// installed, doctor asks whether the repository's glyph.toml claims the probe
// message (probeClaimed), and the config reads that asks through
// (hookCleanupMode: commit.cleanup, commit.verbose, core.commentChar) read a
// git that did not answer as unset — right for the hook, whose lint must not
// refuse over it, and nothing the guard sees. With ctx left unasked after the
// claim, a SIGINT landing in the claim's commit.cleanup read lets the report
// finish — exit 3 against a 404ing API, 0 against this test's healthy one —
// while the same signal with glyph's pre-push hook beside it, whose
// remote-heads read comes next and hands its error back, exits 130; so ctx is
// asked once the claim is done (probeAbort), and both exit 130.
//
// A real SIGINT to a real process, staged to land in the claim's read: the
// probe fires the hook, whose own `glyph lint` asks commit.cleanup first, and
// the fake git blocks on the second ask — the claim's — and only then is the
// signal sent. No pre-push hook is installed, so no later read carries the
// abort for the claim.
func TestDoctorSIGINTDuringTheProbeClaimCarriesOut(t *testing.T) {
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatalf("git: %v", err)
	}
	glyphBin := buildGlyph(t)
	srv := doctorServer(t, apiRepoObject(healthySettings))
	useDoctorCheckout(t, pinnedCaller)
	installCurrentHook(t, hook.Kinds()[0])
	checkout, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	bin := t.TempDir()
	asked := filepath.Join(bin, "asked")
	count := filepath.Join(bin, "count")
	script := "#!/bin/sh\n" +
		"case \"$*\" in\n" +
		"  *\"config --get --end-of-options commit.cleanup\"*)\n" +
		"    n=$(cat " + count + " 2>/dev/null || echo 0); n=$((n+1)); echo $n > " + count + "\n" +
		"    if [ \"$n\" -eq 2 ]; then touch " + asked + "; exec sleep 30 </dev/null >/dev/null 2>&1; fi;;\n" +
		"esac\n" +
		"exec " + realGit + " \"$@\"\n"
	writeExecutable(t, filepath.Join(bin, "git"), script)

	cmd := exec.Command(glyphBin, "doctor", "--json")
	cmd.Dir = checkout
	cmd.Env = testutil.GitEnv("akira-toriyama",
		"PATH="+bin+string(os.PathListSeparator)+filepath.Dir(glyphBin)+string(os.PathListSeparator)+"/usr/bin:/bin",
		"GITHUB_API_URL="+srv.URL, "GITHUB_REPOSITORY=akira-toriyama/glyph", "GITHUB_TOKEN=", "GH_TOKEN=")
	var stdout strings.Builder
	cmd.Stdout = &stdout
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting glyph: %v", err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		if _, err := os.Stat(asked); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			n, _ := os.ReadFile(count) //nolint:gosec // the shim's own counter
			t.Fatalf("the fake git never reached the claim's commit.cleanup read (asks seen: %q)", strings.TrimSpace(string(n)))
		}
		time.Sleep(20 * time.Millisecond)
	}

	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatalf("delivering SIGINT: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		_ = cmd.Process.Kill()
		<-done
		t.Fatal("doctor did not exit within 30s of a SIGINT")
	}
	ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus)
	if !ok {
		t.Fatal("no wait status")
	}
	if ws.Signaled() {
		t.Fatalf("doctor was KILLED by %v instead of classifying the interrupt and exiting 130 itself", ws.Signal())
	}
	if code := cmd.ProcessState.ExitCode(); code != int(core.CodeInterrupted) {
		t.Fatalf("doctor exited %d, want %d — an interrupt in the probe's claim is the user's own abort, not a report", code, core.CodeInterrupted)
	}
	if stdout.Len() != 0 {
		t.Errorf("doctor wrote a report over an interrupted run:\n%s", stdout.String())
	}
}

// TestDoctorPinScanReadsEveryActionFileGitLists is D2b end to end, on a real
// checkout git lists: a composite outside .github/actions pinning @main
// (GitHub runs it as `uses: ./tools/installer`) fails the pin check, and a
// composite inside a submodule checked out under .github/actions — which the
// filesystem walk caught and a listing without --recurse-submodules missed
// (DESIGN §7; mutation row action-files-skip-submodules) — fails it too. An
// action file under an ignored directory is not the repository's, and is not
// read.
func TestDoctorPinScanReadsEveryActionFileGitLists(t *testing.T) {
	const moving = "runs:\n  using: composite\n  steps:\n    - uses: akira-toriyama/glyph/.github/actions/install@main\n"
	sub := testutil.NewRepo(t)
	testutil.WriteFile(t, sub, "inst/action.yml", moving)
	testutil.Git(t, sub, "akira-toriyama", "add", "-A")
	testutil.Git(t, sub, "akira-toriyama", "commit", "-q", "-m", ":tada:= a shared composite")

	usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
	useDoctorCheckout(t, pinnedCaller)
	testutil.WriteFile(t, ".", "tools/installer/action.yml", moving)
	testutil.WriteFile(t, ".", ".gitignore", "vendor/\n")
	testutil.WriteFile(t, ".", "vendor/dep/action.yml", moving)
	testutil.Git(t, ".", "akira-toriyama", "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", sub, ".github/actions/shared")

	code, stdout, stderr := runGlyph(t, "doctor", "--json")
	rep := decodeJSON[doctorReport](t, stdout)
	if code != 3 {
		t.Fatalf("doctor exited %d, want 3 — two composites the checkout runs pin @main\nstderr: %s", code, stderr)
	}
	c := checkByID(t, rep, "workflow-glyph-pins")
	details := strings.Join(c.Details, "\n")
	for _, want := range []string{"tools/installer/action.yml:4", ".github/actions/shared/inst/action.yml:4"} {
		if !strings.Contains(details, want) {
			t.Errorf("workflow-glyph-pins details do not name %s:\n%s", want, details)
		}
	}
	if strings.Contains(details, "vendor/") {
		t.Errorf("an action file under an ignored directory is someone else's pin, and was read:\n%s", details)
	}
}

// TestDoctorPinScanReadsTheActionFilesPastAnUnlistableDirectory: a regular file
// at .github/workflows hides nothing from the action files. A composite pinning
// @main exits 3, as the same checkout with no such path does, because a defect
// observed outranks a blind spot beside it, and the listing failure rides in the
// details. Clean composites leave only the blind spot: 4.
func TestDoctorPinScanReadsTheActionFilesPastAnUnlistableDirectory(t *testing.T) {
	for _, tt := range []struct {
		name       string
		ref        string
		wantCode   int
		wantStatus string
	}{
		{"a moving ref fails past it", "main", 3, "fail"},
		{"a pinned ref leaves it unknown", "v1.0.0", 4, "unknown"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
			useDoctorCheckout(t, "")
			if err := os.Remove(filepath.Join(".github", "workflows")); err != nil {
				t.Fatal(err)
			}
			testutil.WriteFile(t, ".", ".github/workflows", "this is a file\n")
			testutil.WriteFile(t, ".", "tools/installer/action.yml",
				"runs:\n  using: composite\n  steps:\n    - uses: akira-toriyama/glyph/.github/actions/install@"+tt.ref+"\n")

			code, stdout, stderr := runGlyph(t, "doctor", "--json")
			if code != tt.wantCode {
				t.Fatalf("doctor exited %d, want %d\nstderr: %s", code, tt.wantCode, stderr)
			}
			c := checkByID(t, decodeJSON[doctorReport](t, stdout), "workflow-glyph-pins")
			if c.Status != tt.wantStatus {
				t.Errorf("workflow-glyph-pins = %s (%s), want %s", c.Status, c.Observed, tt.wantStatus)
			}
			if !strings.Contains(c.Observed+strings.Join(c.Details, "\n"), "the workflows directory could not be listed") {
				t.Errorf("the listing failure must still show: observed %q, details %v", c.Observed, c.Details)
			}
		})
	}
}

// TestDoctorPackagePathsAgreeWithAttribution is t-fdd8 (1) end to end: one
// config, one history, and doctor must give the answer lint --range gives.
// `Haiku` (HEAD records haiku) and `currylink` (a symlink to haiku, a 120000
// blob to git) both open as directories on this machine's filesystem — the
// symlink on every OS, the case on APFS — and both pass a filesystem stat
// while lint --range refuses a commit under haiku/ at 3, its files belonging
// "to no declared package"; so the check asks HEAD's trees, as attribution
// does.
func TestDoctorPackagePathsAgreeWithAttribution(t *testing.T) {
	dir := testutil.NewRepo(t)
	appendTo(t, dir, "glyph.toml", "\n[[packages]]\npath = \"Haiku\"\nname = \"haiku\"\n\n[[packages]]\npath = \"currylink\"\n")
	testutil.WriteFile(t, dir, "haiku/haiku.go", "package haiku\n")
	if err := os.Symlink("haiku", filepath.Join(dir, "currylink")); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, dir, "akira-toriyama", "add", ".")
	testutil.Git(t, dir, "akira-toriyama", "commit", "-q", "-m", ":tada:= declare the lines")
	base := testutil.Git(t, dir, "akira-toriyama", "rev-parse", "HEAD")
	testutil.Touch(t, dir, "akira-toriyama", ":sparkles:^ add a season", "haiku/season.go")
	t.Chdir(dir)

	code, _, stderr := runGlyph(t, "lint", "--range", base+"..HEAD")
	if code != 3 || !strings.Contains(stderr, "its files (haiku/season.go) belong to no declared package") {
		t.Fatalf("lint --range exited %d, want 3 with the attribution finding — the fixture no longer reproduces the split\n%s", code, stderr)
	}

	usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
	code, stdout, stderr := runGlyph(t, "doctor", "--json")
	rep := decodeJSON[doctorReport](t, stdout)
	c := checkByID(t, rep, "package-paths-exist")
	if c.Status != "fail" {
		t.Fatalf("package-paths-exist = %s (%s) where lint --range refuses the history at 3 — doctor answered a different question than attribution\nstderr: %s",
			c.Status, c.Observed, stderr)
	}
	if code != 3 {
		t.Errorf("doctor exited %d, want 3", code)
	}
	details := strings.Join(c.Details, "\n")
	for _, want := range []string{"Haiku", "currylink"} {
		if !strings.Contains(details, want) {
			t.Errorf("details %q do not name %s", c.Details, want)
		}
	}
}

// TestDoctorAnnotationsStayOnOneLine: a workflow command is one physical line —
// the runner parses `::warning::` up to the first newline and drops the rest —
// and the text here is not glyph's own. A proxy or gateway behind an enterprise
// GITHUB_API_URL answers with an HTML page, which interpolated raw would push
// the expected/fix text the annotation exists to deliver onto lines the job
// summary never shows. A bare carriage return in the body folds the same way:
// a terminal overprints the annotation's start with the text after it.
func TestDoctorAnnotationsStayOnOneLine(t *testing.T) {
	failingAPI(t, http.StatusNotFound, "<html>\r\n<head><title>404 Not Found</title></head>\n<body>\r<center>nginx</center>\n</body>\n</html>", nil)

	code, _, stderr := runGlyph(t, "doctor", "--json")
	if code != 3 {
		t.Fatalf("exit %d, want 3 — a 404 is GitHub answering about the repository", code)
	}
	for line := range strings.SplitSeq(strings.TrimRight(stderr, "\n"), "\n") {
		if !strings.HasPrefix(line, "::") {
			t.Fatalf("a remote error body broke the annotation onto its own line %q; whole stream:\n%s", line, stderr)
		}
	}
	if strings.Contains(stderr, "\r") {
		t.Errorf("a carriage return in the remote body reached the annotation stream: %q", stderr)
	}
	if !strings.Contains(stderr, "</html>") || !strings.Contains(stderr, "fix:") && !strings.Contains(stderr, "GITHUB_TOKEN") {
		t.Errorf("the folded annotation must still carry the whole error and the fix:\n%s", stderr)
	}
}

// TestDoctorHumanReportIsOneLinePerCheck is the same fold on the human report:
// a check's line is `<status> <id> <observed>`, and the observed text here is a
// remote error body. Unfolded, the nginx page below split token-repo-read over
// six lines whose first words are not a status, so a reader (or a grep for
// `^fail`) lost the check boundaries. The JSON run is the oracle for how many
// checks there are; --json itself never had the defect.
func TestDoctorHumanReportIsOneLinePerCheck(t *testing.T) {
	failingAPI(t, http.StatusNotFound, "<html>\r\n<head><title>404 Not Found</title></head>\n<body>\n<center>nginx</center>\n</body>\n</html>", nil)

	code, stdout, _ := runGlyph(t, "doctor", "--json")
	if code != 3 {
		t.Fatalf("--json exit %d, want 3", code)
	}
	checks := len(decodeJSON[doctorReport](t, stdout).Checks)

	code, stdout, _ = runGlyph(t, "doctor")
	if code != 3 {
		t.Fatalf("human exit %d, want 3", code)
	}
	if !strings.Contains(stdout, "</html>") {
		t.Fatalf("the fold must keep the whole remote body, not drop it:\n%s", stdout)
	}
	lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
	body := lines[2 : len(lines)-1] // header and its blank line above, summary below
	statusLines := 0
	for _, line := range body {
		switch {
		case line == "", strings.HasPrefix(line, doctorIndent):
		case strings.HasPrefix(line, "pass "), strings.HasPrefix(line, "fail "),
			strings.HasPrefix(line, "advice "), strings.HasPrefix(line, "unknown "):
			statusLines++
		default:
			t.Fatalf("line %q is neither a check nor indented under one — a multi-line field broke the layout:\n%s", line, stdout)
		}
	}
	if statusLines != checks {
		t.Errorf("%d status lines, want one per check (%d):\n%s", statusLines, checks, stdout)
	}
}

// TestDoctorAdviceNoticeSaysRecommendedOnce: the merge-method checks carry
// "(recommended: squash-only)" in Expected, which is that phrase's one home. A
// notice wrapping Expected in a second "(recommended: …)" prints it twice in
// nested parentheses on every Actions run of a repository that is not
// squash-only.
func TestDoctorAdviceNoticeSaysRecommendedOnce(t *testing.T) {
	permissive := `"allow_squash_merge":true,"allow_merge_commit":true,"allow_rebase_merge":true,` +
		`"squash_merge_commit_title":"COMMIT_OR_PR_TITLE","squash_merge_commit_message":"COMMIT_MESSAGES"`
	usePR(t, doctorServer(t, apiRepoObject(permissive)))
	useDoctorCheckout(t, pinnedCaller)

	code, _, stderr := runGlyph(t, "doctor")
	if code != 0 {
		t.Fatalf("exit %d, want 0", code)
	}
	for _, id := range []string{"merge-commit-enabled", "rebase-merge-enabled"} {
		var notice string
		for line := range strings.SplitSeq(stderr, "\n") {
			if strings.HasPrefix(line, "::notice::glyph: doctor "+id+":") {
				notice = line
			}
		}
		if notice == "" {
			t.Fatalf("no notice for %s:\n%s", id, stderr)
		}
		if n := strings.Count(notice, "recommended"); n != 1 {
			t.Errorf("%s notice says \"recommended\" %d times, want once:\n%s", id, n, notice)
		}
	}
}

// TestDoctorReadsTheRealUsesNotTheCommentedStub is the trap end to end. The API
// side is perfect, so the exit code is entirely the pin check's verdict: a
// stale COMMENTED stub above a good pin must pass, and a good comment above a
// moving real ref must fail and point at the line to edit.
func TestDoctorReadsTheRealUsesNotTheCommentedStub(t *testing.T) {
	t.Run("stale comment over a real pin", func(t *testing.T) {
		code, rep, _ := runDoctorJSON(t, healthySettings, pinnedCaller)
		if code != 0 {
			t.Fatalf("exit %d, want 0 — the permanently stale caller stub in a comment is documentation, not a pin", code)
		}
		if got := checkByID(t, rep, "workflow-glyph-pins").Status; got != "pass" {
			t.Errorf("workflow-glyph-pins = %s, want pass", got)
		}
	})
	t.Run("good comment over a moving real ref", func(t *testing.T) {
		code, rep, _ := runDoctorJSON(t, healthySettings, driftedCaller)
		if code != 3 {
			t.Fatalf("exit %d, want 3 — the executable line is on @main", code)
		}
		joined := strings.Join(checkByID(t, rep, "workflow-glyph-pins").Details, "\n")
		if !strings.Contains(joined, ".github/workflows/commit-lint.yml:5") {
			t.Errorf("the finding must point at the executable line (5), got:\n%s", joined)
		}
		if !strings.Contains(joined, "@main") {
			t.Errorf("the finding must name the moving ref it read, got:\n%s", joined)
		}
	})
}

// TestDoctorSaysOneThingOfAReleaseCandidatePin: a caller pinned at an rc is
// reported by workflow-glyph-pins and by both caller checks, and the caller
// checks explained it as a branch or a sha (measured at eb84761 for
// lint.yml@v3.0.0-rc.3: "is not a release tag: a branch moves, and a sha
// names a commit doctor cannot map to a release offline"). Every check now
// gives the same sentence, and the verdicts stand: the pin fails, the caller
// checks cannot judge it.
func TestDoctorSaysOneThingOfAReleaseCandidatePin(t *testing.T) {
	usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
	useDoctorCheckout(t, "name: c\non:\n  pull_request:\npermissions:\n  contents: read\n  pull-requests: read\njobs:\n  j:\n"+
		"    uses: akira-toriyama/glyph/.github/workflows/lint.yml@v3.0.0-rc.3\n")
	code, stdout, stderr := runGlyph(t, "doctor", "--repo", "akira-toriyama/glyph", "--json")
	if code != 3 {
		t.Fatalf("exit %d, want 3 — a release candidate is not a release\nstderr: %s", code, stderr)
	}
	rep := decodeJSON[doctorReport](t, stdout)
	const rc = "@v3.0.0-rc.3 is a pre-release tag, not a release: glyph cuts release candidates (v3.0.0-rc.3 and " +
		"v3.3.0-rc.2 among them) ahead of the release they precede, and a pin must name a full vX.Y.Z release"
	for _, want := range []struct{ id, status, detail string }{
		{"workflow-glyph-pins", "fail", ".github/workflows/commit-lint.yml:9 uses akira-toriyama/glyph/.github/workflows/lint.yml@v3.0.0-rc.3 — " + rc},
		{"workflow-caller-permissions", "unknown", ".github/workflows/commit-lint.yml calls lint.yml@v3.0.0-rc.3 — not judged: " + rc},
		{"workflow-caller-inputs", "unknown", ".github/workflows/commit-lint.yml calls lint.yml@v3.0.0-rc.3 — not judged: " + rc},
	} {
		c := checkByID(t, rep, want.id)
		if c.Status != want.status || !slices.Equal(c.Details, []string{want.detail}) {
			t.Errorf("%s = %s %q\nwant %s %q", want.id, c.Status, c.Details, want.status, want.detail)
		}
	}
}

// TestDoctorReportsTheConfiguredCredential: doctor states which credential it
// used and what the API said about it — never a guess at scopes the API did not
// report.
func TestDoctorReportsTheConfiguredCredential(t *testing.T) {
	usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
	t.Setenv("GITHUB_TOKEN", "a-token")
	useDoctorCheckout(t, pinnedCaller)

	code, stdout, _ := runGlyph(t, "doctor")
	if code != 0 {
		t.Fatalf("exit %d, want 0", code)
	}
	if !strings.Contains(stdout, "a token from GITHUB_TOKEN/GH_TOKEN") {
		t.Errorf("the report must name the credential source:\n%s", stdout)
	}
	if !strings.Contains(stdout, "permissions: admin, maintain, push, triage and pull") {
		t.Errorf("the report must surface what the API said about the credential:\n%s", stdout)
	}
}

// TestDoctorWithoutARepositoryIsUsage: with neither --repo nor
// GITHUB_REPOSITORY there is nothing to diagnose, and nothing has been sent —
// so it is the caller's input (2), the same answer bump and notes give.
func TestDoctorWithoutARepositoryIsUsage(t *testing.T) {
	useDoctorCheckout(t, pinnedCaller)
	code, _, stderr := runGlyph(t, "doctor")
	if code != 2 {
		t.Fatalf("doctor with no repository exited %d, want 2 (usage)", code)
	}
	if !strings.Contains(stderr, "repo") {
		t.Fatalf("the error should name the missing repository input:\n%s", stderr)
	}
}

// TestDoctorTakesNoPositionalArgs: a stray argument is a typo'd flag more often
// than not, and silently diagnosing $GITHUB_REPOSITORY anyway would hide it.
func TestDoctorTakesNoPositionalArgs(t *testing.T) {
	useDoctorCheckout(t, pinnedCaller)
	code, _, stderr := runGlyph(t, "doctor", "akira-toriyama/glyph")
	if code != 2 {
		t.Fatalf("a positional argument exited %d, want 2 (usage)\nstderr: %s", code, stderr)
	}
	if env := decodeErrorEnvelope(t, stderr); !strings.Contains(env.Message, `takes no arguments (got "akira-toriyama/glyph")`) {
		t.Fatalf("the refusal should name the stray argument, got %q", env.Message)
	}
}

// TestDoctorFindsAStaleInstalledHook is the end-to-end half of the hook check:
// a real checkout, a real hook file on disk, and git asked where hooks live.
//
// The stale hook is the failure internal/hook's code interpolation prevents
// when glyph WRITES the script and cannot prevent afterwards — hooks are
// untracked, so nothing refreshes one and the copy on disk keeps comparing
// against whatever number it was born with. It exits 0 on a real violation,
// which is indistinguishable from a clean message, which is why doctor has to
// be the thing that notices.
func TestDoctorFindsAStaleInstalledHook(t *testing.T) {
	usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
	useDoctorCheckout(t, pinnedCaller)
	stale := strings.Replace(hook.Kinds()[0].Script, `-eq 3 `, `-eq 9 `, 1)
	if stale == hook.Kinds()[0].Script {
		t.Fatal("the stale-hook fixture no longer differs from the current commit-msg script — re-derive it")
	}
	writeInertHook(t, filepath.Join(".git", "hooks", "commit-msg"), stale)

	code, stdout, stderr := runGlyph(t, "doctor")
	if code != 3 {
		t.Fatalf("a stale glyph-written hook exited %d, want 3 (the convention-violation code)\n%s\n%s", code, stdout, stderr)
	}
	// The id ends at its delimiter — the padding space in the human line, the
	// colon in the annotation — so commit-msg-hook-fires cannot satisfy them.
	if !strings.Contains(stdout, "fail     commit-msg-hook ") {
		t.Errorf("the stale hook must be the failing check:\n%s", stdout)
	}
	if !strings.Contains(stderr, "::warning::glyph: doctor commit-msg-hook:") {
		t.Errorf("a failing check must annotate as a warning:\n%s", stderr)
	}
}

// TestDoctorHonoursCoreHooksPath is why the hooks directory is git's answer and
// not filepath.Join(root, ".git", "hooks"). The family's older repos set
// core.hooksPath to a tracked directory; a doctor that assumed .git/hooks would
// read a file git never runs and report a clean bill of health over a stale hook
// sitting in the directory git actually uses.
func TestDoctorHonoursCoreHooksPath(t *testing.T) {
	usePR(t, doctorServer(t, apiRepoObject(healthySettings)))
	useDoctorCheckout(t, pinnedCaller)
	testutil.Git(t, ".", "akira-toriyama", "config", "core.hooksPath", "scripts/hooks")
	// The decoy sits where the naive implementation would look. It is CURRENT,
	// so a doctor reading it reports a pass — the exact wrong answer.
	writeInertHook(t, filepath.Join(".git", "hooks", "commit-msg"), hook.Kinds()[0].Script)
	writeInertHook(t, filepath.Join("scripts", "hooks", "commit-msg"), strings.Replace(hook.Kinds()[0].Script, `-eq 3 `, `-eq 9 `, 1))

	code, stdout, _ := runGlyph(t, "doctor")
	if code != 3 {
		t.Fatalf("the hook in core.hooksPath is the one git runs; doctor exited %d, want 3\n%s", code, stdout)
	}
	if !strings.Contains(stdout, filepath.Join("scripts", "hooks", "commit-msg")) {
		t.Errorf("the report must name the directory git reported, not .git/hooks:\n%s", stdout)
	}
}
