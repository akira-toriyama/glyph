package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/akira-toriyama/glyph/v8/internal/bump"
	"github.com/akira-toriyama/glyph/v8/internal/config"
	"github.com/akira-toriyama/glyph/v8/internal/core"
	"github.com/akira-toriyama/glyph/v8/internal/github"
	"github.com/akira-toriyama/glyph/v8/internal/preview"
	"github.com/akira-toriyama/glyph/v8/internal/walk"
)

// This file is the one reading of a pull request's title against the pull's
// own commits (DESIGN §6, "A pull title's sigil is computed from the pull's
// commits"). `preview --pr` computes the title to write and `lint --pr`
// judges a title that carries the title mark by the same computation, over
// the same commits (pullInput), so the title one writes is the title the
// other judged.

// titleVerdict is the machine verdict's `title`: the title as read (text),
// the highest sigil among the pull's participating commits (sigil, "" when
// it is not computed: none participates, or GitHub truncated the listing),
// and the title to write (rewrite, absent when the title already says it or
// is not glyph's to rewrite). glyph writes nothing: a caller that holds the
// permission writes rewrite, as pr-verdict.yml does.
type titleVerdict struct {
	Text    string `json:"text"`
	Sigil   string `json:"sigil"`
	Rewrite string `json:"rewrite,omitempty"`
}

// titleSite is where title's sigil can be rewritten, and false for a title
// that is not glyph's to rewrite:
//
//   - an exclude_authors author's (the pull's author stands in for the
//     landed commit's, as lintPRRun reads it): the bot's title is not the
//     grammar's;
//   - one that opens with `Revert "` or `Reapply "`, git's and GitHub's own
//     spelling: the sigil inside the quotes is a copy of the reverted
//     commit's, and rewritten it no longer quotes that commit — and a `^`
//     written there makes the title one the presets refuse to land;
//   - one with no byte to write (config.SigilSite).
func titleSite(cfg *config.Config, pull github.Pull) (config.SigilSite, bool) {
	if slices.Contains(cfg.ExcludeAuthors, pull.Author) ||
		strings.HasPrefix(pull.Title, `Revert "`) || strings.HasPrefix(pull.Title, `Reapply "`) {
		return config.SigilSite{}, false
	}
	return cfg.SigilSite(pull.Title)
}

// pullSigil is the sigil a pull's title carries when it says what the pull's
// commits say: the highest among the rows of the one fold over the pull's
// own commits (bump.Decision.Sigil), each package's commits included and
// none attributed (DESIGN §4.1, "Lint attributes only where files exist"). why is set, and the
// sigil means nothing, when it cannot be computed: no commit participates,
// or the listing sits at GitHub's cap, past which a commit may carry a higher
// sigil. A commit the fold refuses never reaches here: the fold's refusal is
// its caller's to word.
func pullSigil(rows []bump.Row, dec bump.Decision, capped bool) (s config.Sigil, why string) {
	switch {
	case capped:
		return 0, fmt.Sprintf("the pull's commit listing returned the maximum %d commits, and GitHub truncates it there, so a commit past the cut may carry a higher sigil", github.PullCommitsCap)
	case len(rows) == 0:
		return 0, "no commit in the pull yields a sigil (each is an exclude_authors author's, or a skip pattern claims it)"
	}
	return dec.Sigil(), ""
}

// previewTitle is preview's half: the machine verdict's title and, when the
// title is to be rewritten, the sentence's two sigils for the body. A sigil
// that cannot be computed, a title that is not glyph's to rewrite and a
// title that already carries the sigil all answer no rewrite; so does a
// title the pattern file would not read with the sigil written
// (config.WithSigil).
func previewTitle(cfg *config.Config, pull github.Pull, rows []bump.Row, dec bump.Decision, capped bool) (titleVerdict, *preview.Title) {
	v := titleVerdict{Text: pull.Title}
	s, why := pullSigil(rows, dec, capped)
	if why != "" {
		return v, nil
	}
	v.Sigil = s.String()
	site, ok := titleSite(cfg, pull)
	if !ok || (!site.Marked && site.Sigil == s) {
		return v, nil
	}
	written, ok := cfg.WithSigil(pull.Title, site, s)
	if !ok {
		return v, nil
	}
	v.Rewrite = written
	return v, &preview.Title{From: pull.Title[site.At : site.At+1], To: v.Sigil}
}

// markRemedy closes every refusal of a marked title: the one way out that
// needs nothing computed.
const markRemedy = " — write the title's sigil yourself, in the ?'s place"

// lintMarkedTitle is lint's half, asked of a title that carries the title
// mark at site: the title is judged as the pattern file reads it with the
// computed sigil in the mark's place. reason is "" when it passes, and
// otherwise the finding's whole sentence — the sigil cannot be computed (a
// commit the fold refuses, pullSigil's two cases), or the title with the
// sigil written is not the file's. The commits are preview's (pullInput), so
// a stacked pull's title is judged over the commits its rewrite is computed
// from. err is a failure to read them.
//
// A title that passes says so in a notice: what was judged is not what is
// written, and the title stays as written until a job that may write it runs.
func lintMarkedTitle(ctx context.Context, cfg *config.Config, name string, number int, repoFlag string, pull github.Pull, site config.SigilSite, capped bool) (reason string, err error) {
	const lead = "the ? in the title stands for the highest sigil among the pull's commits, "
	var raws []walk.Commit
	if !capped {
		own, _, c, err := pullInput(ctx, cfg, number, repoFlag)
		if err != nil {
			return "", err
		}
		raws, capped = pullCommits(own, number), c
	}
	rows, dec, ferr := bump.Fold(walk.BumpCommits(raws), cfg)
	if ferr != nil {
		ce := core.AsError(ferr)
		refused, ok := []bump.Refusal(nil), false
		if ce != nil && ce.Code == core.CodeLint {
			refused, ok = ce.Details.([]bump.Refusal)
		}
		if !ok || len(refused) == 0 {
			return "", ferr
		}
		more := ""
		if n := len(refused) - 1; n > 0 {
			more = fmt.Sprintf(" (+%d more refused commit(s))", n)
		}
		return fmt.Sprintf("%swhich cannot be computed while a commit is refused: commit %.7s: %s%s — fix the commit, or write the title's sigil yourself, in the ?'s place",
			lead, refused[0].SHA, refused[0].Detail, more), nil
	}
	s, why := pullSigil(rows, dec, capped)
	if why != "" {
		return lead + "which cannot be computed: " + why + markRemedy, nil
	}
	written, ok := cfg.WithSigil(pull.Title, site, s)
	v := cfg.Lint(written, pull.Author)
	switch {
	case !v.OK:
		return fmt.Sprintf("%swhich is %s, and with %s in its place the %s%s", lead, s, s, v.Reason, markRemedy), nil
	case !ok:
		return fmt.Sprintf("%swhich is %s, and no pattern reads the title with %s captured in the ?'s place%s", lead, s, s, markRemedy), nil
	}
	if v.Warn != "" {
		warnf("%s title: %s", name, v.Warn)
	}
	noticef("%s title judged with its ? read as %s, the highest sigil among the pull's commits — the title itself changes when the merge preview (pr-verdict.yml) writes it", name, s)
	return "", nil
}
