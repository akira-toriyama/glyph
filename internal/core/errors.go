// Package core holds glyph's cross-cutting types: the process exit-code
// contract and the structured error the CLI renders to stderr. It has no
// dependencies on the other internal packages so everything can import it, and
// it holds no I/O and no logic beyond error classification.
package core

import (
	"errors"
	"fmt"
)

// Code is glyph's process exit-code contract. The CLI maps a returned error to
// one of these on the way out. Keep the meanings stable — scripts, CI gates,
// and Claude Code branch on them.
type Code int

const (
	CodeOK Code = 0 // success
	// CodeNoRelease is the soft miss — a normal answer, not an error — on each
	// command's own condition: `bump` and `release` return it when every
	// participating commit folds to none (no version moves), `notes` when no
	// commit lands in a [[note.sections]] entry (nothing to write). The two
	// part ways on purpose (glossary, "soft no-release"). `release` returns it
	// also when its commit is no longer the branch's tip and the draft is a newer
	// commit's run's: one points at a later commit already (superseded.go:
	// behindDraft), or GitHub refuses this run's (supersededBy).
	CodeNoRelease Code = 1
	CodeUsage     Code = 2 // bad usage or invalid input — fix the args, do not retry
	// CodeLint is the gate code: what glyph was asked to judge violates the
	// convention. That is a commit message under `lint` (the CI commit-lint
	// gate), and a repository's own configuration under `doctor` — the subject
	// differs, the verdict is the same class. Deliberately distinct from usage
	// (2: the invocation itself was fine) and from API (4: glyph has no answer
	// it will stand behind).
	CodeLint Code = 3

	// CodeAPI is the no-trustworthy-answer code. It covers the failures its
	// name suggests — GitHub API, git, network, IO — and equally a deliberate
	// REFUSAL to hand down a verdict with nothing broken underneath; this doc
	// is the one list of those refusals. An incomplete walk (`cmd_release.go`,
	// ratified t-pysg) and the unbounded first-release walk (`internal/walk:
	// wholeHistory`, past its cap) return it because a verdict computed over a
	// range glyph could not read — or could only read at a cost nobody named —
	// is worse than no verdict at all. `draftplan.CheckPublishedFloor` returns
	// it for a draft whose tag would collide with or regress below a published
	// release (its version is not above the highest published one), and
	// `bodylimit.go: checkReleaseBody` for
	// a release body over GitHub's cap, refused before anything is written
	// rather than shipped truncated. A release run started from a ref that is
	// not the repository's default branch (`releaseref.go: checkReleaseRef`)
	// joins them from the other side: glyph read everything it asked for, and
	// refuses on AUTHORITY rather than on evidence — the same class, since
	// none of them clears by retrying. Read as "glyph has no answer it will
	// stand behind", not as "retry later" — these refusals never clear on a
	// retry, they clear when a human moves the tag, fixes the checkout, names
	// the walk base, shrinks the body, or re-runs the release from the default
	// branch.
	CodeAPI Code = 4

	// CodeInterrupted is returned when the user interrupts a run with SIGINT
	// (Ctrl-C) or SIGTERM: the first signal cancels in-flight work and exits with
	// the conventional 128+signal code; a second Ctrl-C hard-kills. It is emitted
	// silently (no stderr envelope) since the abort is the user's own doing.
	CodeInterrupted Code = 130
)

// Error is glyph's structured error. On a non-zero exit the CLI prints it to
// stderr as {"error":{"code","message"[,"details"]}}, unless it is Silent, so
// callers get a machine-readable failure. ExitCode says what a plain
// (non-*Error) error resolves to.
type Error struct {
	Code Code
	Msg  string
	// Details is optional machine-actionable payload for errors where the
	// message alone isn't enough to act on (e.g. the offending commit SHAs for a
	// lint failure). Rendered as "details" in the envelope when non-nil.
	Details any
	// Silent suppresses the stderr error envelope in the CLI's finish — used
	// when a command already wrote its verdict to stdout and needs only a
	// nonzero exit code.
	Silent bool
}

func (e *Error) Error() string { return e.Msg }

// WithDetails attaches the machine-actionable payload and returns e, so a
// refusal is one expression — Lintf(…).WithDetails(findings) — rather than a
// literal re-spelling what the builder already decided. Every Error outside
// this package is built by a builder below.
func (e *Error) WithDetails(details any) *Error {
	e.Details = details
	return e
}

// Quiet sets Silent to verdictOnStdout and returns e: the envelope is
// suppressed when stdout already carries, in machine form, every field the
// envelope would (the --json object; release's tag line and body, or its
// draft URL). The writer knows that as a boolean it already holds, so it
// passes the boolean: one error, no branch, instead of two literals per
// site that must agree on everything but Silent. Interrupted is the other
// Silent exit, for its own reason, and builds itself.
func (e *Error) Quiet(verdictOnStdout bool) *Error {
	e.Silent = verdictOnStdout
	return e
}

// Usagef builds a CodeUsage error (bad input — do not retry).
func Usagef(format string, a ...any) *Error {
	return &Error{Code: CodeUsage, Msg: fmt.Sprintf(format, a...)}
}

// Lintf builds a CodeLint error (a commit-convention violation).
func Lintf(format string, a ...any) *Error {
	return &Error{Code: CodeLint, Msg: fmt.Sprintf(format, a...)}
}

// APIf builds a CodeAPI error: no trustworthy answer — a failure to reach git,
// the API or the filesystem, or a refusal to hand down a verdict glyph will not
// stand behind (CodeAPI's doc lists the refusals).
func APIf(format string, a ...any) *Error {
	return &Error{Code: CodeAPI, Msg: fmt.Sprintf(format, a...)}
}

// NoReleasef builds a CodeNoRelease error — the soft miss, on the calling
// command's own condition (CodeNoRelease's doc).
func NoReleasef(format string, a ...any) *Error {
	return &Error{Code: CodeNoRelease, Msg: fmt.Sprintf(format, a...)}
}

// Interrupted builds THE CodeInterrupted error: constant message, always
// Silent — the operator caused the stop, so the exit code (130) is the whole
// verdict and the stderr envelope stays quiet. Deliberately not a format
// builder like the others: the writing sides (internal/gitsource,
// internal/github, internal/cli's doctor probe) must emit one message, as
// IsInterrupted keeps the readers one question.
func Interrupted() *Error {
	return &Error{Code: CodeInterrupted, Msg: "interrupted", Silent: true}
}

// ExitCode resolves any error to a process exit code. nil -> 0; a *core.Error
// anywhere in the chain -> its Code; anything else -> CodeAPI.
//
// The CodeAPI fallback is a BACKSTOP, not a policy the CLI relies on: an error
// that reaches a process boundary unclassified is glyph having failed to say
// what went wrong, which is an internal failure, and answering `usage` there
// would tell a caller to fix its arguments over a fault that has nothing to do
// with them. The one shape that legitimately arrives unclassified — cobra's own
// parse error, which IS a usage problem — is classified by the CLI's own funnel
// before it gets here (internal/cli.finish), so in a shipped binary this arm is
// unreachable. That is deliberate: the sole source of truth for the mapping is
// this function, and the CLI decides only what an unclassified error MEANS in
// its context, never what code it carries.
func ExitCode(err error) int {
	if err == nil {
		return int(CodeOK)
	}
	if ce, ok := errors.AsType[*Error](err); ok {
		return int(ce.Code)
	}
	return int(CodeAPI)
}

// AsError returns the *Error in err's chain, or nil, when the CLI needs the
// structured fields rather than just the exit code.
func AsError(err error) *Error {
	if ce, ok := errors.AsType[*Error](err); ok {
		return ce
	}
	return nil
}

// IsInterrupted reports whether err carries CodeInterrupted — the user's own
// SIGINT/SIGTERM, classified at the source (internal/gitsource,
// internal/github, internal/cli's doctor probe). One predicate keeps every call
// site the same question. An interrupt must carry out as the abort it is —
// laundering it into a check result or an API failure tells a CI wrapper to
// retry a run its operator stopped.
func IsInterrupted(err error) bool {
	ce := AsError(err)
	return ce != nil && ce.Code == CodeInterrupted
}
