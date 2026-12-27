package cli

import (
	"context"

	"github.com/akira-toriyama/glyph/v8/internal/config"
	"github.com/akira-toriyama/glyph/v8/internal/github"
	"github.com/akira-toriyama/glyph/v8/internal/gitsource"
	"github.com/akira-toriyama/glyph/v8/internal/walk"
)

// This file is cli's side of internal/walk's ports: the checkout the walk
// reads (gitsource.Checkout at the working directory), the API client it
// resolves pulls through, and the diagnostic stream its warnings and notices
// land on — so DESIGN §5's stream order holds for the walk's lines exactly as
// for cli's own. The repository is resolved here too (resolveRepo), once, as
// for every API-side command.

// Both adapters are checked where they are composed, not where they are
// used: a method the walk adds to a port fails this file, never a caller.
var (
	_ walk.Git   = gitsource.Checkout{}
	_ walk.Pulls = (*github.ReadAhead)(nil)
)

// reporter is walk.Reporter over the diagnostic stream.
type reporter struct{}

func (reporter) Warnf(format string, a ...any)   { warnf(format, a...) }
func (reporter) Noticef(format string, a ...any) { noticef(format, a...) }

// checkout is the working directory as the Git port: what localWalker walks,
// and the one way cli makes the five reads the port has a method for (Log,
// IsShallow, Tags, Have, DiffTreeFiles), whose package functions gitsource
// keeps to itself. cli's other reads of the checkout pass "." to gitsource.
func checkout() gitsource.Checkout { return gitsource.Checkout{Dir: "."} }

// localWalker is the walk over the checkout alone — the sources that resolve
// nothing over the API (a --range fold, a pull's listing on the bare line)
// and the step base a command reads out of the tags.
func localWalker() walk.Walker {
	return walk.Walker{Git: checkout(), Report: reporter{}}
}

// apiWalker is the walk with GitHub behind it: the release walk and the
// files preview reads of a pull's commits. The client is wrapped in its
// read-ahead, one per walker, so the commits a walk announces are fetched many
// per request and a batch that fails is warned about on the diagnostic
// stream.
func apiWalker(gh *github.Client) walk.Walker {
	w := localWalker()
	w.Pulls = github.NewReadAhead(gh, warnf)
	return w
}

// sinceTagInput is the release walk as every command reaches it: the
// repository resolved, then one walk over every declared line. The
// --since-tag value arrives accepted — each command asks walk.CheckTag at
// its entrance, before glyph.toml is loaded (source.check, releaseRun), and
// preview walks from Auto. bump, notes, release and preview share it; the
// result's Facts say whether the walk read its range (release refuses on
// them, preview reports the shortfall) and which commits GitHub had not
// indexed (each of the four --json verdicts carries them as unknown).
func sinceTagInput(ctx context.Context, cfg *config.Config, tagFlag, repoFlag string) (walk.Result, error) {
	return sinceTagInputScoped(ctx, cfg, tagFlag, repoFlag, nil)
}

// sinceTagInputScoped is sinceTagInput with the range narrowed to scope
// (walk.Scope; preview is its one user).
func sinceTagInputScoped(ctx context.Context, cfg *config.Config, tagFlag, repoFlag string, scope *walk.Scope) (walk.Result, error) {
	owner, repo, err := resolveRepo(ctx, repoFlag)
	if err != nil {
		return walk.Result{}, err
	}
	return apiWalker(newGitHub()).Since(ctx, cfg, tagFlag, owner, repo, scope)
}
