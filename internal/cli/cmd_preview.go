package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/akira-toriyama/glyph/v8/internal/bump"
	"github.com/akira-toriyama/glyph/v8/internal/config"
	"github.com/akira-toriyama/glyph/v8/internal/core"
	"github.com/akira-toriyama/glyph/v8/internal/notes"
	"github.com/akira-toriyama/glyph/v8/internal/preview"
	"github.com/akira-toriyama/glyph/v8/internal/walk"
	"github.com/spf13/cobra"
)

// previewResult is the machine verdict:
// {current, untagged, level, next, pr, pending, body, title} — plus packages
// when the repository declares [[packages]], and unknown (bump's,
// walk.Facts.Unknown) when the pending walk met commits GitHub had not
// indexed. level/next are the FOLDED
// answer — what the version becomes if this PR merges — so a caller never
// re-derives it from the two sides; pr and pending are the two sides it folded,
// reported separately so a comment can show the working. With packages
// declared every scalar carries its zero value — the strings empty (next,
// omitempty, absent), untagged false — and packages carries one folded verdict per touched line (DESIGN
// §4.1): pr-verdict.yml's level output is then "", which its callers already
// treat as not computed, and its breaking output follows level into "". A
// pr or pending of none there would claim the pull moves nothing beside a
// packages[] whose lines move (t-xbk0).
type previewResult struct {
	Current  string           `json:"current"`
	Untagged bool             `json:"untagged"`
	Level    string           `json:"level"`
	Next     string           `json:"next,omitempty"`
	PR       string           `json:"pr"`
	Pending  string           `json:"pending"`
	Body     string           `json:"body"`
	Packages []packagePreview `json:"packages,omitempty"`

	Unknown []walk.UnknownCommit `json:"unknown,omitempty"`

	// Title is the pull's title and what it should read (titleVerdict): the
	// one part of the verdict that is about the pull request itself and not
	// the version, the same on both shapes.
	Title titleVerdict `json:"title"`
}

// packagePreview is one line's verdict — bump's vocabulary (bare versions,
// the folded level, the two sides) per line. Under [[packages]] it is one
// entry of previewResult.packages; on the bare line it fills the scalars.
type packagePreview struct {
	Path     string `json:"path"`
	Current  string `json:"current"`
	Untagged bool   `json:"untagged"`
	Level    string `json:"level"`
	Next     string `json:"next,omitempty"`
	PR       string `json:"pr"`
	Pending  string `json:"pending"`
}

// previewOptions is what one preview run was asked, snapshotted at RunE.
// Nothing below RunE reads a flag — previewRun is a function of these alone,
// so the preview runs with no command built
// (TestPreviewRunsFromOptionsWithoutCobra). preview has one input source, the
// pull request --pr names, so the options hold its number and --repo as
// fields rather than the source type bump and notes dispatch on: routing
// preview through readSource would let it preview a local range or a walk,
// which nothing asked for.
type previewOptions struct {
	pr    int
	repo  string
	notes bool
	json  bool
}

// previewWalkEscape is the remedy preview can actually offer past the walk
// cap: it has no --since-tag flag, so the way out is a release tag on each
// untagged line the pull touches — the baseline the refusal named where one
// can be cut, and where none can (the line's first change is the root
// commit, or lies at or past a shallow boundary, or no commit touches it)
// the line's own first release, cut by hand at the commit it covers: a
// release is the one floor left for such a line (DESIGN §4.1, the baseline
// "at the root commit itself" rejected). Said only of the lines in the case
// at hand: "cut the tag named above" over a refusal that named none dangled,
// and following it on a mixed pull cleared nothing — the re-run refused
// again, for the root-declared line, naming nothing (measured 2026-11-08 on
// a camp/travel/fish fixture past the cap). Each half agrees in number with
// the lines it names, as the remedy before it does ("cut a / b, each at the
// commit before its line's first change"): the singular said of two read
// "cut the tag named above" under that remedy, and "cut a / b at the commit
// that release covers", one commit for two releases (measured 2026-11-09).
func previewWalkEscape(baselines, unbaselined []string) string {
	const tail = "re-run — preview reads the pull request, and has no --since-tag flag to name a base with"
	named, covers := "the tag named above", " at the commit that release covers"
	if len(baselines) > 1 {
		named = "the tags named above"
	}
	if len(unbaselined) > 1 {
		covers = ", each at the commit its release covers"
	}
	byHand := fmt.Sprintf("release the line(s) by hand (cut %s%s — the one floor a line with no baseline can take)", strings.Join(unbaselined, " / "), covers)
	switch {
	case len(unbaselined) == 0:
		return "; cut " + named + " and " + tail
	case len(baselines) == 0:
		return "; " + byHand + " and " + tail
	default:
		return "; cut " + named + ", and " + byHand + ", then " + tail
	}
}

func newPreviewCmd() *cobra.Command {
	var o previewOptions
	cmd := &cobra.Command{
		Use:   "preview",
		Short: "Render the merge preview for a pull request as one Markdown comment",
		Long: "preview answers, BEFORE the merge, what merging a pull request does to\n" +
			"the version — and renders it as the whole sticky-comment body, marker\n" +
			"included. It folds two verdicts: the PR's own INDIVIDUAL (pre-squash)\n" +
			"commits read over the API, and what is already merged but unreleased on\n" +
			"the checked-out branch. Both step from the same tag, so the answer is the\n" +
			"`next` of whichever folds higher — no caller ever does version arithmetic.\n\n" +
			"A base branch whose history holds no version tag skips the pending walk,\n" +
			"so the PR's own verdict stands alone and the body says so.\n" +
			"On a shallow checkout that holds no tag the walk is skipped the same way,\n" +
			"and the body says the tag is out of the clone's reach rather than that the\n" +
			"base branch has none. Whether the walk is skipped or runs (a touched\n" +
			"line's tag within reach runs it), a line with no tag within a shallow\n" +
			"checkout's reach names no version, since a tag past that reach could\n" +
			"refute any version it named (check out with fetch-depth: 0 for the\n" +
			"pending side).\n\n" +
			"The body never names a rolling draft. stdout is the Markdown body (post it\n" +
			"with `gh pr comment --body-file -`); --json emits\n" +
			"{current,untagged,level,next,pr,pending,body,title,unknown} — unknown is\n" +
			"bump's, from the walk behind pending (see bump --help).\n" +
			"title is {text,sigil,rewrite}: the pull's title as read, the highest sigil\n" +
			"among the pull's commits (= ~ ^ ! %, in that order; empty when none yields\n" +
			"one or GitHub truncated the listing), and — only when the title should\n" +
			"change — the title to write: text with that sigil where its own sigil, or a\n" +
			"? standing in for one, is written. preview writes nothing; pr-verdict.yml\n" +
			"writes rewrite, and the body then carries one sentence saying so. An\n" +
			"exclude_authors author's title and one opening with Revert \" or Reapply \"\n" +
			"are never rewritten.\n" +
			"Unlike bump and notes, a none verdict is a normal answer here and exits 0.\n" +
			"A pull commit no pattern claims is refused at exit 3, while the branch can\n" +
			"still be fixed.\n\n" +
			"On a repository declaring [[packages]] the body carries one headline per\n" +
			"line the pull touches (versions spelled as tags: haiku/v0.1.0 →\n" +
			"haiku/v0.2.0; a line with no tag names its first release, never a\n" +
			"<prefix>v0.0.0 that does not exist, and on a shallow checkout no version,\n" +
			"as said above) and one commit table per line; a line the pull does not\n" +
			"touch is not mentioned. --json carries packages:\n" +
			"[{path,current,untagged,level,next,pr,pending}] with the scalars\n" +
			"current/level/pr/pending EMPTY, untagged false and next absent. A commit\n" +
			"no line can carry (a version sigil on shared files with no package scope)\n" +
			"is refused at exit 3 the same way.",
		Args: noArgs,
		RunE: annotated(func(cmd *cobra.Command, _ []string) error {
			if err := checkNamingFlags(cmd, [][3]string{{"repo", "repository", repoHint}}); err != nil {
				return err
			}
			return previewRun(cmd.Context(), o)
		}),
	}
	cmd.Flags().IntVar(&o.pr, "pr", 0, "the pull request to preview, read over the API (required)")
	cmd.Flags().StringVar(&o.repo, "repo", "", "owner/name to query (default: $GITHUB_REPOSITORY, else the origin remote)")
	cmd.Flags().BoolVar(&o.notes, "notes", false, "fold the release-notes preview for this PR into the body")
	cmd.Flags().BoolVar(&o.json, "json", false, "emit the machine verdict {current,untagged,level,next,pr,pending,body,title,unknown}; with [[packages]] declared current/level/pr/pending are empty, untagged false, next absent, and packages[] carries one verdict per line")
	_ = cmd.MarkFlagRequired("pr")
	return cmd
}

// previewRun is preview below its flags (DESIGN §4.1, "Preview renders one
// verdict per package the pull's commits are attributed to"): the pull's
// commits placed on the lines they touch (attributePull), the whole listing
// folded once, each touched line's own fold (foldTouched), the pending side
// from one walk (previewPending), one verdict per touched line
// (lineVerdict), and the render. A repository without [[packages]] answers
// for one bare line holding the whole pull, so the per-line loop is the only
// loop and the render alone tells the shapes apart. The bare line's verdict
// is the scalars and preview.Render's scalar body, the pre-packages surface
// byte for byte (TestPreviewBareLineRendersTheScalarBody). Under packages
// every scalar keeps its zero value (previewResult); packages[] carries one
// verdict per touched line, and the body one headline per line, or
// preview.RenderNoLine's sentence when the pull touches none. --pr's and
// --repo's shapes are judged before glyph.toml is loaded, as bump judges its
// flags (TestVerdictCommandsJudgeTheirFlagsBeforeTheConfig).
func previewRun(ctx context.Context, o previewOptions) error {
	if err := checkPRFlag(o.pr); err != nil {
		return err
	}
	if err := checkRepoFlag(o.repo); err != nil {
		return err
	}
	cfg, err := loadConfig(ctx)
	if err != nil {
		return err
	}
	raws, name, capped, err := pullInput(ctx, cfg, o.pr, o.repo)
	if err != nil {
		return err
	}
	owner, repo, err := resolveRepo(ctx, o.repo)
	if err != nil {
		return err
	}
	commits := pullCommits(raws, o.pr)
	touched, prShort, err := attributePull(ctx, apiWalker(newGitHub()), cfg, owner, repo, o.pr, commits, name)
	if err != nil {
		return err
	}
	// The whole listing is folded once: its rows are the pull's participating
	// commits (DESIGN §4.1, "Participating"), the one count every body
	// states, and each row's pattern warning is said here, once (DESIGN §2,
	// `warn`). A message no pattern claims never reaches the fold — attributePull
	// refused it on either shape — so its error return is the fold's contract,
	// not a path the listing takes.
	rows, whole, err := bump.Fold(walk.BumpCommits(commits), cfg)
	if err != nil {
		return err
	}
	warnBumpRows(rows)
	if err := foldTouched(ctx, cfg, touched); err != nil {
		return err
	}
	pending, pendingShort, unknown, pendingWalked, shallow, err := previewPending(ctx, cfg, o.repo, owner, repo, touched)
	if err != nil {
		return err
	}
	// The title is read last, behind every refusal: a pull whose commits are
	// refused gets no title to write, and costs no request for one. It is
	// computed over the whole listing's one fold on both shapes (previewTitle).
	pull, err := newGitHub().PullRequest(ctx, owner, repo, o.pr)
	if err != nil {
		return err
	}
	title, retitle := previewTitle(cfg, pull, rows, whole, capped)

	lines := make([]preview.Package, 0, len(touched))
	verdicts := make([]packagePreview, 0, len(touched))
	lineNotes := make([]string, 0, len(touched))
	for _, tl := range touched {
		p, pv, err := lineVerdict(tl, pending[tl.Package.Path], pendingWalked)
		if err != nil {
			return err
		}
		n := ""
		if o.notes {
			sections, err := notes.Group(walk.NoteCommits(tl.commits), cfg)
			if err != nil {
				return err
			}
			if len(sections) > 0 {
				n = notes.Render(sections)
			}
		}
		lines, verdicts, lineNotes = append(lines, p), append(verdicts, pv), append(lineNotes, n)
	}

	in := preview.Input{PendingShort: pendingShort, PRShort: prShort, Shallow: shallow, Title: retitle}
	res := previewResult{Packages: verdicts, Unknown: unknown, Title: title}
	render := preview.Render
	if len(cfg.Packages) == 0 {
		one, v := lines[0], verdicts[0]
		in.Current, in.Untagged, in.PR, in.Pending, in.Notes = one.Current, one.Untagged, one.PR, one.Pending, lineNotes[0]
		res = previewResult{Current: v.Current, Untagged: v.Untagged, Level: v.Level, Next: v.Next, PR: v.PR, Pending: v.Pending, Unknown: unknown, Title: title}
	} else {
		in.Participating, in.OffLine, in.Packages = len(rows), offLine(rows, touched), lines
		var headed []string
		for i, n := range lineNotes {
			if n != "" {
				headed = append(headed, "# "+lines[i].Path+"\n\n"+n)
			}
		}
		in.Notes = strings.Join(headed, "\n")
		if len(lines) == 0 {
			render = preview.RenderNoLine
		}
	}
	// Truncated (never refused) before EITHER output path: the workflow posts
	// the --json payload's body, so an oversized comment has to be cut in the
	// one place both surfaces share.
	res.Body = truncateComment(render(in))
	if o.json {
		printCompact(res)
		return nil
	}
	fmt.Fprint(out, res.Body)
	return nil
}

// touchedLine is one line the pull touches and what its verdict is folded
// from: the pull's commits placed on it, in listing order, their fold, and
// the line's highest tag HEAD holds — "" when it holds none — with the
// version that tag parses to, v0.0.0 without one.
type touchedLine struct {
	walk.Line
	commits []walk.Commit
	rows    []bump.Row
	pr      bump.Decision
	tag     string
	current bump.Version
}

// attributePull judges the pull's commits and places them on the lines, and
// returns the lines they touch, in config order, with the PR side's shortfall
// — the listings GitHub did not give whole, for the body's PR-side caveat
// (preview.Input.PRShort). On both shapes every message is judged first
// (walk.PlaceOf; an exclude_authors author's never is): a message the pattern
// file refuses is not placed and no file of it is read. Without [[packages]]
// the bare line holds the whole pull and no file is asked for: partitionLines'
// identity arm. With packages each commit is placed as the walk places a
// squash-merged pull's inner commit (walk.PlaceByFiles), its files read over
// the API, one request per commit — a pull's commits exist on its branch only,
// and this checkout may not hold them — by its files, with its scope and sigil
// when the fold reads the message and by files alone for an exclude_authors
// commit (DESIGN §4.1, "Attribution reads a commit's message only when the
// fold reads it"); a skip appears nowhere. A line no commit was placed on is
// not touched, and a pull whose commits carry nothing touches none.
//
// Both stages' refusals — the grammar's, and attribution's over a diff read
// whole — are the lint-class refusal the walk and lint --range hand down, and
// preview says what CI will say, worded for where the commit sits: on a
// branch that can still be fixed. They go out at once, in listing order, the
// first the headline, as lint --range names them; stopping at the first
// would leave the author one commit per push to find (t-wjbs), and
// attribution asked first would hide the grammar's refusal until the next
// run (t-ge91; DESIGN §4.1, rule 3). A refusal already found, of either
// stage, outranks a later failure to read the rest (walk.Walker.Outranks).
func attributePull(ctx context.Context, w walk.Walker, cfg *config.Config, owner, repo string, number int, commits []walk.Commit, name string) ([]touchedLine, string, error) {
	lines := walk.PendingLines(cfg, name)
	bare := len(cfg.Packages) == 0
	perLine := make([][]walk.Commit, len(lines))
	var facts walk.Facts
	var refused []bump.Refusal
	for _, c := range commits {
		r := c.Raw
		place, said, u := walk.PlaceOf(cfg, r)
		switch {
		case place == walk.Refused:
			refused = append(refused, u.Row)
			continue
		case bare, place == walk.PlacedNowhere:
			continue
		}
		placed, err := w.PlaceByFiles(ctx, cfg, owner, repo, walk.Commit{Raw: r, Pull: number}, said, &facts, nil)
		if err != nil {
			if w.Outranks("the rest of the pull's listing", len(refused) > 0, err) {
				break
			}
			return nil, "", err
		}
		if placed.Refused != nil {
			refused = append(refused, bump.Refusal{SHA: r.SHA, Subject: bump.FirstLine(r.Message), Detail: placed.Refused.Error()})
			continue
		}
		for i, l := range lines {
			if slices.ContainsFunc(placed.Moved, func(p config.Package) bool { return p.Path == l.Package.Path }) {
				perLine[i] = append(perLine[i], c)
			}
		}
	}
	if len(refused) > 0 {
		more := ""
		if n := len(refused) - 1; n > 0 {
			more = fmt.Sprintf(" (+%d more refused commit(s), all in details)", n)
		}
		return nil, "", core.Lintf("commit %.7s in pull request %s/%s#%d: %s%s — the release walk will refuse this commit the same way once it is merged, and a merged commit cannot be rewritten; fix it on the branch", refused[0].SHA, owner, repo, number, refused[0].Detail, more).
			WithDetails(refused)
	}
	if bare {
		return []touchedLine{{Line: lines[0], commits: commits}}, "", nil
	}
	var touched []touchedLine
	for i, l := range lines {
		if len(perLine[i]) == 0 {
			continue
		}
		touched = append(touched, touchedLine{Line: l, commits: perLine[i]})
	}
	short := ""
	if !facts.Complete() {
		short = facts.Shortfall(owner, repo)
	}
	return touched, short, nil
}

// foldTouched folds the pull's commits on each touched line and reads the
// line's highest tag HEAD holds, in config order. The tag NAME is kept, not
// only the version it parses to: whether a line has released is a question
// about the existence of a tag, and the version answers only what to step
// FROM — v0.0.0 for a line with no tag, which is also a perfectly ordinary
// tag to have cut.
func foldTouched(ctx context.Context, cfg *config.Config, touched []touchedLine) error {
	for i := range touched {
		tl := &touched[i]
		rows, dec, err := bump.Fold(walk.BumpCommits(tl.commits), cfg)
		if err != nil {
			return err
		}
		tag, current, err := localWalker().LatestVersionTag(ctx, tl.TagLine, nil)
		if err != nil {
			return err
		}
		tl.rows, tl.pr, tl.tag, tl.current = rows, dec, tag, current
	}
	return nil
}

// previewPending folds what is already merged but unreleased, per touched
// line, from ONE walk, says whether it walked, and names the commits that
// walk met GitHub had not indexed (walk.Facts.Unknown). The walk runs only when a
// touched line has released at all — the release-floor guard. It is the one
// unbounded input: with no tag in HEAD's history it resolves the whole
// history at one API round-trip per commit (sinceTagRange names the cost
// rather than hiding it), which distributed fleet-wide lands on repositories
// with a thousand commits and no release, and buys nothing: nothing is
// unreleased on a line that never released. The PR's own verdict is then
// the whole answer, and the body says why.
//
// The walk's RANGE comes from the touched lines alone (walk.Scope; DESIGN
// §4.1, "Preview's pending side is one walk over the touched lines' range
// alone").
//
// The pending side is the one side computed from a walk, so it is the one
// side that can come back short. release refuses to act on that; there is
// nothing to refuse here, so the shortfall is returned for the body instead
// — see preview.Input.PendingShort for why the walk's own ::warning:: is not
// enough on this path.
//
// shallow is the checkout's, read before either arm: a shallow checkout
// holds the tags its depth reached and no other (actions/checkout fetches
// none at a non-zero depth, DESIGN §4), so "no release tag" there — of HEAD's
// history, or of one touched line while a sibling's tag took the walk — is a
// claim about a history the clone does not have. The floor guard then still
// skips the walk — the verdict stays the PR side's — says the walk's own
// shallow sentence and hands the body the walk's shallow clause (t-txed,
// measured 2026-11-04: `preview --pr` on a --depth 1 clone of a tagged
// repository answered "The base branch holds no v* release tag yet"); the
// walked arm's untagged lines get the same treatment from the render, where
// the walk's own warning and shortfall already say the rest (measured
// 2026-11-08: a --depth 3 clone reaching haiku's tag and not curry's drew
// curry's first release and "no release tag on the base branch").
func previewPending(ctx context.Context, cfg *config.Config, repoFlag, owner, repo string, touched []touchedLine) (pending map[string]bump.Decision, short string, unknown []walk.UnknownCommit, walked, shallow bool, err error) {
	if len(touched) == 0 {
		return nil, "", nil, false, false, nil
	}
	shallow, err = checkout().IsShallow(ctx)
	if err != nil {
		return nil, "", nil, false, false, err
	}
	if !slices.ContainsFunc(touched, func(tl touchedLine) bool { return tl.tag != "" }) {
		if shallow {
			warnf("%s", walk.ShallowWarning)
			short = walk.ShallowShortfall
		}
		warnf("%s", skippedWalkWarning(cfg, shallow))
		return nil, short, nil, false, shallow, nil
	}
	only := make([]config.Package, 0, len(touched))
	for _, tl := range touched {
		only = append(only, tl.Package)
	}
	w, err := sinceTagInputScoped(ctx, cfg, walk.Auto, repoFlag, &walk.Scope{Only: only, Escape: previewWalkEscape})
	if err != nil {
		return nil, "", nil, false, false, err
	}
	if !w.Facts.Complete() {
		short = w.Facts.Shortfall(owner, repo)
	}
	// The union once, as bump folds it, so each merged commit's warning is said
	// once, for the pull's reason (previewRun).
	rows, _, err := bump.Fold(walk.BumpCommits(w.All), cfg)
	if err != nil {
		return nil, "", nil, false, false, err
	}
	warnBumpRows(rows)
	pending = make(map[string]bump.Decision, len(w.Lines))
	for _, lw := range w.Lines {
		_, dec, err := bump.Fold(walk.BumpCommits(lw.Commits), cfg)
		if err != nil {
			return nil, "", nil, false, false, err
		}
		pending[lw.Package.Path] = dec
	}
	return pending, short, w.Facts.Unknown, true, shallow, nil
}

// skippedWalkWarning names the pending walk the release-floor guard skipped,
// one sentence for both shapes: "on any line this PR touches" and "per line"
// are said exactly when there are lines to say them of (noNotesReason's rule;
// mutation row preview-bare-line-floor-warning-says-on-any-line). On a
// shallow checkout the absence is said of the clone's reach, not of HEAD's
// history, which the clone does not hold whole.
func skippedWalkWarning(cfg *config.Config, shallow bool) string {
	where, per := "", ""
	if len(cfg.Packages) > 0 {
		where, per = " on any line this PR touches", " per line"
	}
	none := "no release tag in HEAD's history"
	if shallow {
		none = "no release tag within this shallow checkout's reach"
	}
	return none + where + " — previewing the PR's own verdict" + per + " (the pending walk needs a release floor)"
}

// lineVerdict is one touched line's verdict in the two shapes the render
// reads: the body's, its versions spelled as the line's tags, and the
// machine verdict's, its versions bare. Each side steps from the line's own
// current version on its own line (bump.NextOn), and the answer is the
// higher of the two (foldDecision).
func lineVerdict(tl touchedLine, pending bump.Decision, pendingWalked bool) (preview.Package, packagePreview, error) {
	prefix := tl.TagLine.Prefix
	untagged := tl.tag == ""
	p := preview.Package{Path: tl.Package.Path, Current: tl.current.TagOn(prefix), Untagged: untagged,
		// No tag and pending-uncomputed are two states
		// (preview.Package.PendingWalked; DESIGN §4.1, "An untagged touched
		// line reports its PR verdict alone only when unwalked").
		PendingWalked: pendingWalked,
		PR:            preview.Verdict{Level: tl.pr.Level, Commits: previewCommits(tl.rows)}}
	pv := packagePreview{Path: tl.Package.Path, Current: tl.current.String(), Untagged: untagged, PR: string(tl.pr.Level), Pending: string(orNone(pending.Level))}
	if tl.pr.Level != bump.LevelNone {
		next, err := bump.NextOn(tl.TagLine, tl.current, tl.pr)
		if err != nil {
			return preview.Package{}, packagePreview{}, err
		}
		p.PR.Next = next.TagOn(prefix)
	}
	p.Pending.Level = orNone(pending.Level)
	if pending.Level != bump.LevelNone && pending.Level != "" {
		next, err := bump.NextOn(tl.TagLine, tl.current, pending)
		if err != nil {
			return preview.Package{}, packagePreview{}, err
		}
		p.Pending.Next = next.TagOn(prefix)
	}
	d := foldDecision(tl.pr, pending)
	pv.Level = string(d.Level)
	if d.Level != bump.LevelNone {
		next, err := bump.NextOn(tl.TagLine, tl.current, d)
		if err != nil {
			return preview.Package{}, packagePreview{}, err
		}
		pv.Next = next.String()
	}
	return p, pv, nil
}

// offLine counts the participating commits no touched line holds — a
// shared-only =, or a commit whose refusal was withheld — which no table
// shows, so the packages footer says how many there are.
func offLine(rows []bump.Row, touched []touchedLine) int {
	onLine := map[string]bool{}
	for _, tl := range touched {
		for _, c := range tl.commits {
			onLine[c.Raw.SHA] = true
		}
	}
	n := 0
	for _, row := range rows {
		if !onLine[row.SHA] {
			n++
		}
	}
	return n
}

// foldDecision is the whole point of the command: the version this PR lands on
// is the HIGHER of its own decision and what is already pending, because both
// step from the same tag. bump.Decision.Merge owns the ordering — the same
// max-fold every other verdict in glyph goes through, so preview cannot grow a
// second opinion about which level wins, and a '%' on either side promotes the
// preview exactly as it will promote the release.
func foldDecision(a, b bump.Decision) bump.Decision {
	a.Level, b.Level = orNone(a.Level), orNone(b.Level)
	return a.Merge(b)
}

// orNone normalizes an uncomputed level. bump.Level's zero value is "" rather
// than "none" (it is a string type), and a skipped pending walk leaves exactly that
// — which must read as "nothing pending", never as an unknown that leaks into
// the JSON surface.
func orNone(b bump.Level) bump.Level {
	if b == "" {
		return bump.LevelNone
	}
	return b
}

// previewCommits maps the shared verdict rows onto the render's own type. The
// two are deliberately separate: bump.Row is a JSON surface other
// commands publish, and preview must be free to show a column it does not.
func previewCommits(cs []bump.Row) []preview.Commit {
	out := make([]preview.Commit, 0, len(cs))
	for _, c := range cs {
		out = append(out, preview.Commit{
			Sigil:   c.Sigil,
			Level:   bump.Level(c.Level),
			Subject: c.Subject,
		})
	}
	return out
}
