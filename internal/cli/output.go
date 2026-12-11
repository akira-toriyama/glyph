package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/akira-toriyama/glyph/v8/internal/bump"
	"github.com/akira-toriyama/glyph/v8/internal/core"
	"github.com/spf13/cobra"
)

// stdout carries the payload; stderr carries diagnostics. glyph's own writes
// go through these two writers (no bare fmt.Print*, no logging lib) so a caller
// piping stdout to jq/grep is never polluted, and so does cobra's stdout (help,
// the version template, completion scripts): root's SetOut is stdoutFunnel.
// cobra's stderr is not routed here, since root sets no SetErr; with errors and
// usage silenced, what still reaches os.Stderr directly is the hidden
// __complete command's diagnostics ("Completion ended with directive: ...",
// measured), which a completion script ignores. in is the one input stream
// (`glyph lint --stdin`). All three are overridable in tests.
//
// stderr has a SHAPE, and it is part of the contract: every line is either a
// `::`-prefixed workflow command or part of the one error envelope, which
// renderError writes LAST (from finish, once the command has returned — cobra
// is silenced in root.go and every git subprocess writes into a buffer, so
// nothing can print after it). A consumer therefore sieves the envelope out of
// the stream with `sed -n '/^[{]/,$p'` before handing it to jq; jq over the two
// shapes together is a parse error (DESIGN §5, "Stream contract").
var (
	out    io.Writer = os.Stdout
	errOut io.Writer = os.Stderr
	in     io.Reader = os.Stdin
)

// payload is the one place a stdout write error is seen. run installs it as
// out for the length of a command, and cobra's own stdout bytes (help, the
// version template, completion scripts) reach it through stdoutFunnel, so no
// call site checks a write. It keeps the first error and reports success to
// every caller — cobra's help and version paths otherwise print the error as
// a raw stderr line, outside the stream contract — and drops every byte after
// it: a payload with a hole is worse than a short one. run turns the kept
// error into CodeAPI.
type payload struct {
	w   io.Writer
	err error
}

func (p *payload) Write(b []byte) (int, error) {
	if p.err == nil {
		if _, err := p.w.Write(b); err != nil {
			p.err = err
		}
	}
	return len(b), nil
}

// stdoutFunnel is the root command's output writer (newRootCmd's SetOut): it
// writes to whatever out is at write time, because cobra's completion shells
// capture their writer when the tree is built, before run installs payload.
type stdoutFunnel struct{}

func (stdoutFunnel) Write(b []byte) (int, error) { return out.Write(b) }

func printCompact(v any) {
	fmt.Fprintln(out, string(marshal(v, false)))
}

// marshal renders v deterministically: HTML escaping off, 2-space indent when
// pretty, trailing newline trimmed so on-disk and on-wire bytes match.
func marshal(v any, indent bool) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if indent {
		e.SetIndent("", "  ")
	}
	_ = e.Encode(v)
	return bytes.TrimRight(b.Bytes(), "\n")
}

// warnf emits one GitHub Actions warning annotation (::warning::) to the
// diagnostic stream. It goes to stderr so a piped stdout payload stays pure —
// the Actions runner scans stderr for workflow commands just as it does stdout,
// and outside Actions the line is an ordinary human-readable warning.
func warnf(format string, a ...any) {
	fmt.Fprintln(errOut, "::warning::glyph: "+oneLine(fmt.Sprintf(format, a...)))
}

// errorf: glyph writes its ::error:: annotations itself rather than leaving a
// caller to rebuild them out of the JSON envelope: a finding glyph computed is
// a finding glyph renders (DESIGN §5, "The binary that computed a finding
// renders it; a consumer replays the stream").
//
// Ordering is safe by construction: renderError writes the envelope from the
// exit funnel after the command has returned, so every annotation precedes it
// and the `sed -n '/^[{]/,$p'` sieve still recovers the envelope whole.
func errorf(format string, a ...any) {
	fmt.Fprintln(errOut, "::error::glyph: "+oneLine(fmt.Sprintf(format, a...)))
}

// annotateFindings writes one error annotation per row: lint --range's
// findings, and every row past the first in a verdict command's refusal
// (annotateError). No caller may rebuild a row from the envelope's details
// (TestNoWorkflowRebuildsPerFindingAnnotations), so a row this skips reaches no
// workflow log.
func annotateFindings(rows []bump.Refusal) {
	for _, f := range rows {
		errorf("commit %.7s: %s", f.SHA, f.Detail)
	}
}

// annotated wraps the RunE of a verdict command — bump, notes, preview,
// release — so every error it returns goes through annotateError.
func annotated(runE func(*cobra.Command, []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		return annotateError(runE(cmd, args))
	}
}

// annotateError renders the error a verdict command returned as annotations
// and returns err unchanged: the envelope's message as an ::error::, then, for
// a gate refusal (3), one line per commit row past the first. An annotation is
// all a run's page and `gh run view` show, and pr-verdict.yml and release.yml
// replay the stream and frame nothing. With the message in the envelope alone,
// a release run the published floor refused showed "Process completed with
// exit code 4" and nothing of glyph's (glyph-livefire run 48313197428,
// t-yg81), and a wedged one named its commit and no way out (measured
// 2026-12-09 on a since-deleted harness, t-fxw8).
//
// A refusal's message opens on its first row's commit and closes on the way
// out — the walk's escape, the fold's remedy, release's sentence on the
// rolling draft — which no row carries. The message stands in for the first
// row, so each refused commit is annotated once. A refusal with no rows
// (bump.NextOn's) is its message alone.
//
// Not annotated:
//   - the soft no-release (1): an answer, and release.yml's green no-op;
//   - the interrupt (130): the operator's own stop;
//   - what cobra refuses before RunE runs (an unknown flag, a stray
//     argument): the reusables pass fixed flags, so no run of theirs meets
//     one, and a job that spells its own reads the envelope in its log;
//   - a failed stdout write, which run raises after RunE returned
//     (TestStdoutWriteFailureIsAPI).
//
// lint and hook pre-push are outside on purpose. lint's findings are its
// annotations and lint.yml frames lint's message on every failing exit; the
// installed hooks run those two commands and hand their stderr to the
// developer's terminal, where the envelope already says the message once.
func annotateError(err error) error {
	if err == nil {
		return nil
	}
	ce := classify(err)
	if ce.Code == core.CodeNoRelease || ce.Code == core.CodeInterrupted {
		return err
	}
	errorf("%s", ce.Msg)
	if rows, ok := ce.Details.([]bump.Refusal); ok && len(rows) > 1 {
		annotateFindings(rows[1:])
	}
	return err
}

// noticef emits one GitHub Actions notice annotation (::notice::) to the
// diagnostic stream — the informational sibling of warnf, for outcomes worth
// surfacing in a release job's log that are not warnings (a draft created, a
// stale draft discarded).
func noticef(format string, a ...any) {
	fmt.Fprintln(errOut, "::notice::glyph: "+oneLine(fmt.Sprintf(format, a...)))
}

// oneLine folds an annotation's text onto a single physical line. A carriage
// return breaks the line as a newline does (a terminal overprints the start
// with the text after it), so both fold.
//
// A workflow command IS one line: the runner parses `::warning::` up to the
// first newline and drops the rest, so a multi-line interpolation loses exactly
// the part the annotation existed to deliver. The text is not always glyph's own
// — doctor and the release path interpolate a remote error body, and a
// proxy/gateway HTML page (common behind an enterprise GITHUB_API_URL) arrives
// as a dozen lines. Folding here rather than at each call site means no future
// caller has to remember; everywhere else glyph routes arbitrary API text
// through renderError, which JSON-encodes it and has the same property.
//
// The escape GitHub understands for a genuinely multi-line annotation (%0A) is
// deliberately not used: glyph's annotations are read as plain warnings outside
// Actions just as often as inside it, and %0A there is line noise.
//
// renderError folds through this same helper, for the same reason one step
// later: a consumer interpolates .error.message straight into `::error::`. So
// does doctor's human report, whose layout is one line per check
// (TestDoctorHumanReportIsOneLinePerCheck).
func oneLine(s string) string {
	var parts []string
	for line := range strings.SplitSeq(strings.ReplaceAll(s, "\r", "\n"), "\n") {
		if t := strings.TrimSpace(line); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " ")
}

// renderError prints a structured error to stderr as {"error":{...}} so a caller
// piping stdout to jq is unaffected, and both agents and humans can read it. It
// is the LAST thing written to the stream (see the stream contract above), so a
// consumer recovers it with `sed -n '/^[{]/,$p'` even after annotations.
//
// The message folds through oneLine (oneLine's doc says why; DESIGN §5,
// "Stream contract"). JSON-encoding the newlines (which marshal does anyway)
// is not enough, and is what hides the loss of a multi-line message: the bytes
// on the wire stay valid, while the DECODED message a consumer interpolates
// into `::error::` loses everything past its first line.
func renderError(ce *core.Error) {
	type errBody struct {
		Code    int    `json:"code"`
		Msg     string `json:"message"`
		Details any    `json:"details,omitempty"`
	}
	env := struct {
		Error errBody `json:"error"`
	}{Error: errBody{Code: int(ce.Code), Msg: oneLine(ce.Msg), Details: ce.Details}}
	fmt.Fprintln(errOut, string(marshal(env, true)))
}
