package cli

// What a release run answers once the branch has moved on from its commit: when
// a draft already points at a later commit (DESIGN §4, "A run whose commit a
// draft has already passed writes nothing, and ends at 1"), and when GitHub
// refuses its draft (DESIGN §4, "A run whose commit is no longer its branch's
// tip, and whose draft GitHub refuses, ends at 1").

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

// overtaken is a run whose branch has moved on: the branch, this checkout's
// HEAD, and the commit the branch points at by now.
type overtaken struct{ branch, head, tip string }

func (o overtaken) String() string {
	return fmt.Sprintf("%s has moved on from this run's commit %s to %s", o.branch, o.head, o.tip)
}

// overtakenRun reads whether the branch this run was started from points at
// another commit by now. ok is false at the tip, and without $GITHUB_REF, where
// nothing says that a run follows the tip's push.
//
// The commit compared is the checkout's HEAD, not --target: a --target GitHub
// refuses while HEAD is the tip is refused on every run.
func overtakenRun(ctx context.Context, gh *github.Client, owner, repo string) (o overtaken, ok bool, err error) {
	// On a real run checkReleaseRef has judged the ref: here it is the default
	// branch or unset.
	branch, named := strings.CutPrefix(strings.TrimSpace(os.Getenv(envActionsRef)), "refs/heads/")
	if !named {
		return overtaken{}, false, nil
	}
	head, err := gitsource.Head(ctx, ".")
	if err != nil {
		return overtaken{}, false, err
	}
	tip, err := gh.BranchTip(ctx, owner, repo, branch)
	if err != nil {
		return overtaken{}, false, err
	}
	return overtaken{branch: branch, head: head, tip: tip}, tip != "" && tip != head, nil
}

// behindDraft reports, as the reason to give, that a draft this run would
// rewrite or delete already points at a later commit than target: the run is an
// old one started again, or a newer push's run finished first, and its writes
// would take the draft back. "" lets the run write.
//
// A push's run finds every draft at a commit its own history holds, so git
// answers it and no request goes out. Only a draft git does not place there is
// asked about: a commit pushed after this checkout was made is in GitHub's
// history and not in the clone. A run at the branch's tip writes whatever the
// draft points at, because a branch reset to an older commit leaves the draft
// on a commit the branch no longer holds.
//
// A question that gets no answer fails the run (4) with nothing written.
func behindDraft(ctx context.Context, gh *github.Client, owner, repo string, run []draftplan.Write, target string) (reason string, err error) {
	var beyond []draftplan.Draft
	judged := map[string]bool{}
	for _, wr := range run {
		if wr.Draft == nil || !fullSha(wr.Draft.Target) || judged[wr.Draft.Target] {
			continue
		}
		judged[wr.Draft.Target] = true
		reached, err := gitsource.Checkout{Dir: "."}.IsAncestor(ctx, wr.Draft.Target, target)
		if err != nil {
			return "", err
		}
		if !reached {
			beyond = append(beyond, *wr.Draft)
		}
	}
	if len(beyond) == 0 {
		return "", nil
	}
	o, ok, err := overtakenRun(ctx, gh, owner, repo)
	if err != nil || !ok {
		return "", err
	}
	for _, d := range beyond {
		later, err := gh.Descends(ctx, owner, repo, d.Target, target)
		if err != nil {
			return "", err
		}
		if later {
			return fmt.Sprintf("%s, and the draft %s (release id %d) already points at the later commit %s. "+
				"Written from here it would go back to %s, so this run leaves every draft as it is",
				o, d.TagName, d.ID, d.Target, target), nil
		}
	}
	return "", nil
}

// supersededBy separates the two causes of a refused draft
// (github.RefusedError). When the branch has moved on (overtakenRun), the newer
// commit's own run writes the draft, and the reason to report is returned.
// Otherwise the refusal comes back as the error it is, and so it does when the
// tip cannot be read.
func supersededBy(ctx context.Context, gh *github.Client, owner, repo string, refused *github.RefusedError) (reason string, err error) {
	o, ok, err := overtakenRun(ctx, gh, owner, repo)
	if core.IsInterrupted(err) {
		return "", err
	}
	if err != nil || !ok {
		return "", refused
	}
	return fmt.Sprintf("%s, whose own release run writes the draft. "+
		"GitHub refused this run's draft, as it refuses a workflow's token a draft at a commit whose workflow files no branch's tip holds (%v)",
		o, refused), nil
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
