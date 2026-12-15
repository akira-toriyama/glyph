package workflows

// pr-verdict.yml's title step, executed (DESIGN §6, "`pr-verdict.yml` writes
// the title preview hands it"). The step runs under the unspecified-shell
// invocation with real jq, over a verdict payload shaped as `glyph preview --pr
// --json` prints it, and a gh stub that answers the step's read of the pull and
// records its write and the title that write carries.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const titleStep = "Write the title's sigil"

// previewPayload is the machine verdict as far as the title step reads it: the
// `title` object of `glyph preview --pr --json` (internal/cli's titleVerdict),
// beside one of the fields the compose step reads. title nil is the payload of
// a binary older than the field.
func previewPayload(t *testing.T, title map[string]string) string {
	t.Helper()
	payload := map[string]any{"level": "patch", "body": "<!-- glyph-pr-verdict -->\n"}
	if title != nil {
		payload["title"] = title
	}
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// writeTitleGH stubs gh as the title step's double for pull `pull` of `slug`.
// It answers the step's one read, GET pulls/{n}, with a pull whose title is
// current, exiting readExit; it takes the step's one write, PATCH pulls/{n},
// exiting writeExit, and leaves in sent the request body that write makes; and
// it refuses every other call, naming the call it was handed.
//
// A write is taken in each of gh's three spellings, so that a step which
// changes spelling still reaches the wire and is read by what it sent:
// `--input file` sends the file's bytes as the body; `-f title=v` sends v;
// `-F title=v` sends v too, except that a v opening with `@` names a file whose
// contents are sent in v's place, and gh stops when it cannot open one (gh's
// manual, `gh api`: "-F, --field … if the value starts with @, the rest of the
// value is interpreted as a filename to read the value from").
func writeTitleGH(t *testing.T, stubs, log, sent, slug, pull, current string, readExit, writeExit int) {
	t.Helper()
	answer, err := json.Marshal(map[string]any{"number": 7, "state": "open", "title": current})
	if err != nil {
		t.Fatal(err)
	}
	pullJSON := filepath.Join(filepath.Dir(stubs), "pull-answer.json")
	if err := os.WriteFile(pullJSON, answer, 0o600); err != nil {
		t.Fatal(err)
	}
	endpoint := "repos/" + slug + "/pulls/" + pull
	writeStub(t, stubs, "gh", recordArgv(log)+`[ "$1" = api ] || { echo "gh stub: only gh api is stubbed: $*" >&2; exit 1; }
shift
method=GET endpoint= input= field= raw=
while [ $# -gt 0 ]; do
  case $1 in
    --method) method=$2; shift ;;
    --input) input=$2; shift ;;
    --silent) ;;
    -f) raw=$2; shift ;;
    -F) field=$2; shift ;;
    -*) echo "unknown flag: $1" >&2; exit 1 ;;
    *) endpoint=$1 ;;
  esac
  shift
done
case "$method $endpoint" in
  "GET `+endpoint+`")
    cat `+shq(pullJSON)+`
    exit `+strconv.Itoa(readExit)+` ;;
  "PATCH `+endpoint+`")
    if [ `+strconv.Itoa(writeExit)+` -ne 0 ]; then
      echo '{"message":"Validation Failed","status":"422"}'
      exit `+strconv.Itoa(writeExit)+`
    fi
    if [ -n "$input" ]; then
      cat "$input" > `+shq(sent)+` || exit 1
    elif [ -n "$raw" ]; then
      jq -n --arg t "${raw#title=}" '{title: $t}' > `+shq(sent)+` || exit 1
    elif [ -n "$field" ]; then
      value=${field#title=}
      case $value in
        @*) [ -r "${value#@}" ] || { echo "open ${value#@}: no such file or directory" >&2; exit 1; }
            jq -n --rawfile t "${value#@}" '{title: $t}' > `+shq(sent)+` || exit 1 ;;
        *) jq -n --arg t "$value" '{title: $t}' > `+shq(sent)+` || exit 1 ;;
      esac
    else
      echo "gh stub: a PATCH with no body" >&2; exit 1
    fi
    exit 0 ;;
  *)
    echo "gh stub: not a call the title step makes — its read is GET `+endpoint+` and its write PATCH there: $method $endpoint" >&2
    exit 1 ;;
esac
`)
}

// TestPRVerdictWritesTheTitleGlyphComputed runs the title step over each
// payload preview can hand it and reads what reaches the pull.
//
// The step writes `.title.rewrite` and nothing else decides: the field is in
// the payload only when the title should change, so a title that already says
// what its commits say, one that is not glyph's to rewrite and the payload of
// a binary older than the field all make no call at all. A step that wrote
// whatever it found there sends `{"title": null}` on every such pull, which
// GitHub refuses, and the job is red on a pull with nothing wrong.
//
// What is written is the title byte for byte. It is the author's text, so it
// travels from glyph's JSON to the request's JSON: as a `-F` field, a title
// opening with `@` names a file gh sends in its place; through `jq -r` into a
// file, it gains a newline GitHub keeps (measured 2026-12-15, glyph-livefire
// #211: a title sent as `-F title=@file` read back ending in "\n"); and
// through `$(…)` it loses the newlines it ended with. And none of it reaches
// the log, where a `::workflow-command::` typed into a title would run.
//
// The write replaces the whole title, so a title retitled since glyph read it
// is left alone: this run's `rewrite` is the old wording with a new sigil, and
// written over the retitle it puts the old wording back, with nothing saying
// so. The caller's concurrency group cancels this run when the retitle starts
// another, but a cancel does not recall a request already sent.
func TestPRVerdictWritesTheTitleGlyphComputed(t *testing.T) {
	requireTool(t, "jq")
	raw := repoFile(t, filepath.FromSlash(prVerdictWorkflow))
	script := extractRun(t, raw, titleStep)

	// Positive controls for what the harness supplies by name: the compose step
	// leaves the payload where this step reads it, and the binary spells the
	// three fields as this step does.
	const payloadFile = `"$RUNNER_TEMP/verdict.json"`
	if !strings.Contains(extractRun(t, raw, composeStep), "> "+payloadFile) || !strings.Contains(script, payloadFile) {
		t.Fatalf("the compose step no longer writes %s, or the title step no longer reads it — the payload the "+
			"harness hands over by that name is not the one the job passes between the two steps", payloadFile)
	}
	verdictType := repoFile(t, filepath.Join("internal", "cli", "title.go"))
	for field, tag := range map[string]string{".title.text": `json:"text"`, ".title.sigil": `json:"sigil"`, ".title.rewrite": `json:"rewrite,omitempty"`} {
		if !strings.Contains(script, field) || !strings.Contains(verdictType, tag) {
			t.Fatalf("the title step reads %s and internal/cli/title.go's titleVerdict is to carry %s — one of the "+
				"two moved, and the payloads below no longer stand for what the binary prints", field, tag)
		}
	}

	const (
		slug = "akira-toriyama/glyph-livefire"
		pull = "7"
		read = "api repos/" + slug + "/pulls/" + pull
	)
	write := "api --method PATCH repos/" + slug + "/pulls/" + pull

	cases := []struct {
		name      string
		title     map[string]string // the payload's title; nil leaves the field out
		current   string            // the pull's title when the step reads it again
		readExit  int
		writeExit int
		calls     []string // the gh calls, by prefix
		sent      string   // the title the write carries; "" when nothing is written
		red       bool     // the step fails
		why       string
	}{
		{
			name:    "a title mark is written as the computed sigil",
			title:   map[string]string{"text": ":sparkles:(cli)? add the thing", "sigil": "~", "rewrite": ":sparkles:(cli)~ add the thing"},
			current: ":sparkles:(cli)? add the thing",
			calls:   []string{read, write}, sent: ":sparkles:(cli)~ add the thing",
			why: "the positive control: the stub's read and write are the step's, so a call missing below is the step's choice",
		},
		{
			name:    "a sigil below the commits' is written up",
			title:   map[string]string{"text": ":bug:(walk)= fix it", "sigil": "^", "rewrite": ":bug:(walk)^ fix it"},
			current: ":bug:(walk)= fix it",
			calls:   []string{read, write}, sent: ":bug:(walk)^ fix it",
			why: "a sigil written by hand is rewritten like the mark: the step asks only whether rewrite is there",
		},
		{
			name: "a title that opens with @ is sent as itself",
			title: map[string]string{
				"text": "@release-notes? say `$(id)` \"twice\" \\ 100%", "sigil": "~",
				"rewrite": "@release-notes~ say `$(id)` \"twice\" \\ 100%",
			},
			current: "@release-notes? say `$(id)` \"twice\" \\ 100%",
			calls:   []string{read, write}, sent: "@release-notes~ say `$(id)` \"twice\" \\ 100%",
			why: "the grammar is the repository's file, so a title may open with anything; gh reads a -F value " +
				"opening with @ as a file to send",
		},
		{
			name:    "a title ending in a newline keeps it",
			title:   map[string]string{"text": ":sparkles:(cli)? add the thing\n", "sigil": "~", "rewrite": ":sparkles:(cli)~ add the thing\n"},
			current: ":sparkles:(cli)? add the thing\n",
			calls:   []string{read, write}, sent: ":sparkles:(cli)~ add the thing\n",
			why: "GitHub keeps a newline a title was sent with, and the rewrite changes one character of the title, " +
				"not its end",
		},
		{
			name:    "a title that types a workflow command is written and not echoed",
			title:   map[string]string{"text": ":memo:(docs)? ::error::boom", "sigil": "=", "rewrite": ":memo:(docs)= ::error::boom"},
			current: ":memo:(docs)? ::error::boom",
			calls:   []string{read, write}, sent: ":memo:(docs)= ::error::boom",
			why: "the runner reads the step's output for workflow commands, and the title is the author's",
		},
		{
			name:    "a title that already says what its commits say is left alone",
			title:   map[string]string{"text": ":sparkles:(cli)~ add the thing", "sigil": "~"},
			current: ":sparkles:(cli)~ add the thing",
			why:     "preview leaves rewrite out when the title should not change",
		},
		{
			name:    "a title that is not glyph's to rewrite is left alone",
			title:   map[string]string{"text": `Revert ":sparkles:(cli)~ add the thing"`, "sigil": "^"},
			current: `Revert ":sparkles:(cli)~ add the thing"`,
			why:     "a revert's title, a bot's and one no pattern reads with the sigil written all carry a sigil and no rewrite",
		},
		{
			name:    "a pull with no computed sigil is left alone",
			title:   map[string]string{"text": ":sparkles:(cli)? add the thing", "sigil": ""},
			current: ":sparkles:(cli)? add the thing",
			why:     "no commit yields a sigil, or the listing sits at GitHub's cap",
		},
		{
			name:    "a payload with no title is left alone",
			current: ":sparkles:(cli)? add the thing",
			why: "a caller pinning this workflow by branch or SHA passes glyph-version, and a release older than the " +
				"field prints no title",
		},
		{
			name:    "a title retitled since glyph read it is left alone",
			title:   map[string]string{"text": ":sparkles:(cli)? add the thing", "sigil": "~", "rewrite": ":sparkles:(cli)~ add the thing"},
			current: ":sparkles:(cli)? add the flag and its help",
			calls:   []string{read},
			why: "the write replaces the whole title, so over a retitle it puts the old wording back; the run the " +
				"retitle starts, or the next push, computes the new title's sigil",
		},
		{
			name:    "a pull that cannot be read again is not written",
			title:   map[string]string{"text": ":sparkles:(cli)? add the thing", "sigil": "~", "rewrite": ":sparkles:(cli)~ add the thing"},
			current: ":sparkles:(cli)? add the thing", readExit: 1,
			calls: []string{read}, red: true,
			why: "a failed read says nothing about the title, and gh prints what it got before it exits 1",
		},
		{
			name:    "a write GitHub refuses fails the step",
			title:   map[string]string{"text": ":sparkles:(cli)? add the thing", "sigil": "~", "rewrite": ":sparkles:(cli)~ add the thing"},
			current: ":sparkles:(cli)? add the thing", writeExit: 1,
			calls: []string{read, write}, red: true,
			why: "the comment says the job writes the title, so a write that did not happen is a red job, not a " +
				"green one beside a title left as it was",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			stubs := filepath.Join(dir, "stubs")
			if err := os.Mkdir(stubs, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "verdict.json"), []byte(previewPayload(t, c.title)+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			ghLog := filepath.Join(dir, "gh-calls")
			sent := filepath.Join(dir, "sent-title.json")
			writeTitleGH(t, stubs, ghLog, sent, slug, pull, c.current, c.readExit, c.writeExit)

			run := runStep(t, script, unspecifiedShell, dir, []string{
				"PATH=" + stubs + string(os.PathListSeparator) + os.Getenv("PATH"),
				"HOME=" + dir,
				"RUNNER_TEMP=" + dir,
				"GH_TOKEN=stub-token",
				"GH_REPO_SLUG=" + slug,
				"PR_NUMBER=" + pull,
			})
			if (run.exit != 0) != c.red {
				t.Fatalf("the title step exited %d, want red=%v — %s\n%s", run.exit, c.red, c.why, run)
			}

			var calls []string
			for _, argv := range recordedCalls(t, ghLog) {
				calls = append(calls, strings.Join(argv, " "))
			}
			if !slices.EqualFunc(calls, c.calls, func(got, want string) bool { return got == want || strings.HasPrefix(got, want+" ") }) {
				t.Errorf("the title step ran gh as %q, want %q — %s\n%s", calls, c.calls, c.why, run)
			}

			body := readIfAny(t, sent)
			if c.sent == "" {
				if body != "" {
					t.Errorf("the title step wrote %s, want no write — %s\n%s", body, c.why, run)
				}
				return
			}
			var request map[string]any
			if err := json.Unmarshal([]byte(body), &request); err != nil {
				t.Fatalf("the write's body is not JSON (%v): %q — %s\n%s", err, body, c.why, run)
			}
			if got, ok := request["title"].(string); !ok || got != c.sent || len(request) != 1 {
				t.Errorf("the write carried %s, want {\"title\": %q} and nothing else — %s\n%s", body, c.sent, c.why, run)
			}
			// The sigil is glyph's alphabet and may be said; the title's own words may not.
			words := c.sent[strings.IndexAny(c.sent, "?=~^!%")+1:]
			if log := run.stdout + run.stderr; strings.Contains(log, strings.TrimSpace(words)) {
				t.Errorf("the title step's log carries the title's text (%q) — %s\n%s", strings.TrimSpace(words), c.why, run)
			}
		})
	}
}

// TestREADMEPreviewCallerRefiresOnARetitle holds README's version-preview
// caller to the trigger list a retitle needs. GitHub leaves `edited` out of
// pull_request's default types, and pr-verdict.yml rewrites a title only when
// it runs: without `edited` a title retitled after the last push — to the
// mark, or to a sigil below the commits' — keeps what was typed until the next
// push, and lands so when the pull is merged first (the user's ruling,
// 2026-12-15, t-gbw1). The job's own write starts no run, `edited` included:
// it is made with the workflow's GITHUB_TOKEN (measured 2026-12-15 on
// glyph-livefire#210), so the rewrite does not call itself back.
//
// README's caller is what a caller is written from. This repository's own
// version-preview.yml is fleet-sync's copy of the hub's canonical file and is
// not read here: it takes `edited` when the hub's does, and until then
// pr-verdict.yml serves it as it serves any caller without the type.
func TestREADMEPreviewCallerRefiresOnARetitle(t *testing.T) {
	// Positive control: the list the reader is to find, in the shape README writes it.
	const canary = "on:\n  pull_request:\n    types: [opened, synchronize, reopened]  # every push\n"
	if m := pullRequestTypes.FindStringSubmatch(canary); m == nil || !regexp.MustCompile(`\breopened\b`).MatchString(m[1]) {
		t.Fatalf("pullRequestTypes no longer reads a types list (%q) — the comparison below is over nothing", canary)
	}

	caller, ok := readmeCallers(t)["pr-verdict.yml"]
	if !ok {
		t.Fatal("README.md holds no yaml fence calling pr-verdict.yml — the preview caller moved, and the comparison below has lost it")
	}
	m := pullRequestTypes.FindStringSubmatch(caller.text)
	if m == nil {
		t.Fatalf("README's version-preview caller declares no types under pull_request: — GitHub's default list leaves "+
			"out `edited`, so a retitle is not recomputed until the next push:\n%s", caller.text)
	}
	var got []string
	for item := range strings.SplitSeq(m[1], ",") {
		got = append(got, strings.TrimSpace(item))
	}
	if want := []string{"opened", "synchronize", "reopened", "edited"}; !slices.Equal(got, want) {
		t.Errorf("README's version-preview caller triggers on %v, want %v — the job rewrites the title's sigil when it "+
			"runs, and a retitle is an event it must run on", got, want)
	}
}
