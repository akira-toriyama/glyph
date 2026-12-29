package cli

import (
	"fmt"
	"strings"
)

// skipInstructions are the strings that make GitHub start no `push` and no
// `pull_request` workflow, as its docs list them ("Skipping workflow runs").
// GitHub matches the bytes: anywhere in the message, a code span included, and
// in this case alone (measured; DESIGN §2, "Lint warns about a message that
// tells GitHub to start no workflow", which also says why the docs' other
// spelling, the skip-checks trailer, is not here).
var skipInstructions = []string{"[skip ci]", "[ci skip]", "[no ci]", "[skip actions]", "[actions skip]"}

// skipInstruction is the first of skipInstructions that text carries, or "".
func skipInstruction(text string) string {
	for _, s := range skipInstructions {
		if strings.Contains(text, s) {
			return s
		}
	}
	return ""
}

// skipWarning is lint's warning about a commit message that carries a skip
// instruction, or "" for one that carries none. It is never a finding: some
// commits mean the skip, and lint judges only what a commit means to the
// version. Every caller says it on a refused message too, so that fixing the
// refusal does not bring up a second thing to fix.
func skipWarning(message string) string {
	s := skipInstruction(message)
	if s == "" {
		return ""
	}
	return fmt.Sprintf("the message carries %s, which GitHub obeys even where the message only quotes it: no push or pull_request workflow starts while this is the last commit pushed, and a squash merge copies the message into the commit that lands, so no push workflow starts there either, a release included — unless you mean that, write it without the brackets", s)
}
