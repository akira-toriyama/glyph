package cli

// What a release run answers when GitHub refuses its draft because the branch
// has moved on from the run's commit (DESIGN §4, "A run whose commit is no
// longer its branch's tip, and whose draft GitHub refuses, ends at 1").

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/akira-toriyama/glyph/v8/internal/core"
	"github.com/akira-toriyama/glyph/v8/internal/draftplan"
	"github.com/akira-toriyama/glyph/v8/internal/github"
	"github.com/akira-toriyama/glyph/v8/internal/gitsource"
)

// supersededBy separates the two causes of a refused draft
// (github.RefusedError). When the branch this run was started from points at
// another commit by now, that commit's own run writes the draft, and the reason
// to report is returned. Otherwise the refusal comes back as the error it is.
//
// The commit compared is the checkout's HEAD, not --target: a --target GitHub
// refuses while HEAD is the tip is refused on every run. Without $GITHUB_REF
// nothing says that a run follows the tip's push, so the refusal stands there
// too, and so it does when the tip cannot be read.
func supersededBy(ctx context.Context, gh *github.Client, owner, repo string, refused *github.RefusedError) (reason string, err error) {
	// checkReleaseRef has judged the ref: here it is the default branch or unset.
	branch, ok := strings.CutPrefix(strings.TrimSpace(os.Getenv(envActionsRef)), "refs/heads/")
	if !ok {
		return "", refused
	}
	head, err := gitsource.Head(ctx, ".")
	if err != nil {
		return "", err
	}
	tip, err := gh.BranchTip(ctx, owner, repo, branch)
	if core.IsInterrupted(err) {
		return "", err
	}
	if err != nil || tip == "" || tip == head {
		return "", refused
	}
	return fmt.Sprintf("%s has moved on from this run's commit %s to %s, whose own release run writes the draft. "+
		"GitHub refused this run's draft, as it refuses a workflow's token a draft at a commit whose workflow files no branch's tip holds (%v)",
		branch, head, tip, refused), nil
}

// unwritten takes the draft out of every verdict whose line was not written:
// the action is none, and there is no tag for a caller to attach files to. The
// line's level and next version stay, because the walk read them.
func unwritten(verdicts []packageRelease) []packageRelease {
	out := make([]packageRelease, len(verdicts))
	for i, v := range verdicts {
		if v.URL == "" {
			v.Tag, v.Body, v.Action = "", "", string(draftplan.ActionNone)
		}
		out[i] = v
	}
	return out
}
