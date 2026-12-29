package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/akira-toriyama/glyph/v8/internal/bump"
	"github.com/akira-toriyama/glyph/v8/internal/config"
	"github.com/akira-toriyama/glyph/v8/internal/core"
	"github.com/akira-toriyama/glyph/v8/internal/draftplan"
	"github.com/akira-toriyama/glyph/v8/internal/github"
	"github.com/akira-toriyama/glyph/v8/internal/gitsource"
	"github.com/akira-toriyama/glyph/v8/internal/notes"
	"github.com/akira-toriyama/glyph/v8/internal/walk"
	"github.com/spf13/cobra"
)

// releaseResult is the machine verdict: {current, level, next, tag, target,
// body, action, url, commits, pulls, reason} — plus packages when the
// repository declares [[packages]]. next is present exactly on a release
// verdict, as bump's is. tag, target and body are present exactly when the
// run upserts a draft (a dry run: would upsert one) — a release verdict, or
// the Unreleased placeholder draft_on_none maintains — and omitted otherwise:
// there is no release to act on. url is present only when a write actually
// happened (never on a dry run). pulls is the walk's expansion provenance —
// which merged pulls it resolved and how many of each one's listed commits
// the walk took in — which is what a human or a CI step reads to audit how a
// verdict was assembled. unknown is bump's (walk.Facts.Unknown).
//
// With packages declared, current / level / action are EMPTY, next / tag /
// body / url are absent, and packages carries one verdict and one draft per line
// (DESIGN §4.1): a caller written for the single line — release.yml's scalar
// outputs, a tag step — then fails safe on "" or an absent key, which its
// contract already tells it to. target is shared — one checkout, one HEAD, every line's draft
// points at it — under the same rule: omitted when no line upserts a draft
// (every selected line none, draft_on_none off). commits then lists every
// participating commit (bumpResult). newReleaseResult is the one producer of
// both shapes.
type releaseResult struct {
	Current  string               `json:"current"`
	Level    string               `json:"level"`
	Next     string               `json:"next,omitempty"`
	Tag      string               `json:"tag,omitempty"`
	Target   string               `json:"target,omitempty"`
	Body     string               `json:"body,omitempty"`
	Action   string               `json:"action"`
	URL      string               `json:"url,omitempty"`
	Commits  []bump.Row           `json:"commits"`
	Packages []packageRelease     `json:"packages,omitempty"`
	Pulls    []walk.PullExpansion `json:"pulls"`
	Unknown  []walk.UnknownCommit `json:"unknown,omitempty"`
	Reason   string               `json:"reason"`
}

// packageRelease is one line's verdict: what bump's packageVerdict carries,
// plus the draft this line converges to — its tag, its body, the convergence
// performed and, after a real write, its URL. Under [[packages]] it is one
// entry of releaseResult.packages; on the bare line it fills the scalars.
type packageRelease struct {
	Path    string     `json:"path"`
	Current string     `json:"current"`
	Level   string     `json:"level"`
	Next    string     `json:"next,omitempty"`
	Tag     string     `json:"tag,omitempty"`
	Body    string     `json:"body,omitempty"`
	Action  string     `json:"action"`
	URL     string     `json:"url,omitempty"`
	Commits []bump.Row `json:"commits"`
	Reason  string     `json:"reason"`
}

// releaseOptions is what one release run was asked, snapshotted at RunE.
// Nothing below RunE reads a flag — releaseRun is a function of these alone,
// so the run drives with no command built
// (TestReleaseRunsFromOptionsWithoutCobra). tag is walk.Auto when
// --since-tag was not given: release has exactly one input source, so a bare
// flag is not required.
type releaseOptions struct {
	tag        string
	repo       string
	current    string
	target     string
	footerFile string
	dryRun     bool
	json       bool
}

func newReleaseCmd() *cobra.Command {
	var o releaseOptions
	cmd := &cobra.Command{
		Use:   "release",
		Short: "Upsert the rolling DRAFT release from one composed verdict",
		Long: "release runs the squash-safe walk ONCE and derives both the next version\n" +
			"and the release-notes body from that single commit set. The walk defaults\n" +
			"to the highest parseable version tag HEAD contains (release has exactly one\n" +
			"input source, so no bare --since-tag is required). Bare release upserts the\n" +
			"rolling DRAFT release: the one glyph-managed draft is created or updated\n" +
			"(tag, notes body, target sha) FIRST, and stale drafts are then removed by\n" +
			"release id; one that will not go leaves a warning rather than failing the\n" +
			"release, because the notes have already landed and the next run converges\n" +
			"it — no tag is created; GitHub tags the target commit when a human\n" +
			"publishes.\n" +
			"On a none verdict the run exits 1 (soft no-release): with draft_on_none\n" +
			"off any residual glyph-managed draft is deleted (the draft state converges\n" +
			"to the verdict); with it on, the draft converges to the Unreleased\n" +
			"placeholder (<path>/Unreleased per line under [[packages]]). It exits 1\n" +
			"too, with action none and no tag, when the branch in $GITHUB_REF has moved\n" +
			"on from this checkout's HEAD and the draft is a newer commit's: a draft\n" +
			"already points at a later commit (an old workflow run started again), or\n" +
			"GitHub refuses this run's. A walk that\n" +
			"could NOT read its range (a wrong --repo, a merged pull whose merge point\n" +
			"nothing resolved, a merge commit or a message no pattern claims that\n" +
			"GitHub has not indexed, a truncated pull listing, a shallow checkout, or\n" +
			"under [[packages]] a commit file listing GitHub capped (3000) or would\n" +
			"not give) exits 4 before touching anything — an empty fold from a walk\n" +
			"that could not look is not evidence that nothing shipped, so no verdict\n" +
			"is handed down on it at all. A single-parent commit GitHub has not\n" +
			"indexed whose own message a pattern claims is read from that message\n" +
			"and the walk stays complete: the version can come out lower for one\n" +
			"run, and the next push corrects it. Exit 4 too, with nothing written: a\n" +
			"real run (not --dry-run) whose $GITHUB_REF is not the default branch while\n" +
			"$GITHUB_REF or $GITHUB_EVENT_PATH is set (with neither set the ref is not\n" +
			"judged and a ::notice:: says so), a body (footer included) over GitHub's\n" +
			"125000 characters, and a next version not greater than the highest\n" +
			"published release.\n" +
			"A draft a human publishes while the run is under way is left as it is\n" +
			"when the run finds it published before its write: exit 4 for the rolling\n" +
			"draft, a warning for a draft the run was to delete. When the publish\n" +
			"lands during the write or the delete, the run exits 4 if it sees that,\n" +
			"and the error says what became of the release and how to repair it.\n" +
			"The body's notes close with the range's compare link\n" +
			"(compare/<base tag>...<target>; none when the walk has no tag base, the\n" +
			"notes are empty, or --target is not a full sha), before the\n" +
			"--footer-file block.\n" +
			"A real run prints the draft's URL; --dry-run computes everything\n" +
			"including that action and writes nothing, printing the tag line, a\n" +
			"blank line, then the Markdown body. --json emits\n" +
			"{current,level,next,tag,target,body,action,url,commits,pulls,reason,unknown}\n" +
			"— pulls is the walk's expansion provenance (each resolved pull and how many\n" +
			"of its listed commits the walk took in), which is how a verdict can be\n" +
			"audited after the fact; unknown is bump's (see bump --help).\n\n" +
			"On a repository declaring [[packages]] release converges ONE rolling draft\n" +
			"per line (haiku/v0.2.0 beside curry/v0.1.1), every line's upsert written\n" +
			"before any stray is deleted (a write that fails on the second line leaves\n" +
			"the first standing and exits 4), each draft's compare link from its own\n" +
			"line's base tag, and --footer-file appended to each; exit 1 means every\n" +
			"line folded to none, or the branch moved on as above, and a line written\n" +
			"before that keeps its tag and url. --dry-run prints one block per line (tag line, blank\n" +
			"line, body); --json carries packages:\n" +
			"[{path,current,level,next,tag,body,action,url,commits,reason}] with the\n" +
			"scalar current/level/action EMPTY, next/tag/body/url absent, and target shared\n" +
			"(omitted, as on the single line, when no line has a draft to write). In a\n" +
			"row current and next are bare versions and tag is the draft's tag — the\n" +
			"path as its prefix, nested path and all (travel/onsen/v0.0.1), the major\n" +
			"folded on a /vN path (pubsub/v2 → pubsub/v2.1.0), bare for the root\n" +
			"package. Every line's draft points at the one target — this\n" +
			"checkout's HEAD unless --target names another commit: a line the push did\n" +
			"not touch is retargeted too, so the tag GitHub cuts when a human publishes\n" +
			"it lands on that target, not on the line's last change.\n" +
			"A --since-tag tag names a line: <prefix>vX.Y.Z (an rc tag too) or\n" +
			"below:<prefix>vX.Y.Z walks that one line, <prefix> being its tag prefix\n" +
			"(haiku/, or nothing for the root package), and a line no [[packages]]\n" +
			"entry declares is refused (exit 2). --current is refused (exit 2) unless\n" +
			"the walk selects one line.",
		Args: sinceTagArgs,
		RunE: annotated(func(cmd *cobra.Command, _ []string) error {
			// release is where a silently-ignored empty flag costs most:
			// --current decides the tag, --target decides the commit that tag
			// will point at, and both defaults look plausible enough to publish.
			if err := checkNamingFlags(cmd, [][3]string{
				{"current", "version", currentHint},
				{"repo", "repository", repoHint},
				{"target", "commit", "omit --target to point the draft at this checkout's HEAD, or name a commit with --target=SHA"},
				{"footer-file", "path", "omit --footer-file to publish the notes alone, or name the file with --footer-file=PATH"},
			}); err != nil {
				return err
			}
			if !cmd.Flags().Changed("since-tag") {
				o.tag = walk.Auto
			}
			return releaseRun(cmd.Context(), o)
		}),
	}
	addSinceTagFlag(cmd, &o.tag, "compose the release from")
	cmd.Flags().StringVar(&o.repo, "repo", "", "owner/name to query (default: $GITHUB_REPOSITORY, else the origin remote)")
	cmd.Flags().StringVar(&o.current, "current", "", currentFlagUsage)
	cmd.Flags().StringVar(&o.target, "target", "", "the commit sha the draft's eventual tag points at (default: the checkout's HEAD)")
	cmd.Flags().StringVar(&o.footerFile, "footer-file", "", "a Markdown file — or a pipe such as <(…) — appended verbatim after the notes, separated by one --- line (the per-repo install block)")
	cmd.Flags().BoolVar(&o.dryRun, "dry-run", false, "compute the full verdict and the draft action but write nothing to GitHub")
	cmd.Flags().BoolVar(&o.json, "json", false, "emit the machine verdict {current,level,next,tag,target,body,action,url,commits,pulls,reason,unknown}; with [[packages]] declared current/level/action are empty, next/tag/body/url absent (target too when no line has a draft to write), and packages[] carries one verdict per line")
	return cmd
}

// wedgedDraft is what release alone adds to the walk's refusal: the rolling
// draft. The refusal's own sentence is shared with bump, notes, preview and
// the tag-time notes, which have no draft, so it says "cut a release tag" and
// stops. A repository that releases by publishing the draft reads that with a
// draft pending, and neither act it suggests ends well unsaid: the draft
// published as it is cuts its tag below the wedge, and a tag cut by hand
// leaves the draft to be rewritten (DESIGN §4, "The release run's refusal
// ends with four facts about the rolling draft"). No release listing is read
// to say it — the walk refused before the listing — so the sentence is
// conditional on a draft being there.
const wedgedDraft = "release wrote nothing, so a pending rolling draft is as the last green run left it: its tag and notes cover what that run walked, and its target is that run's HEAD. " +
	"A draft written before the refused commit landed therefore publishes its tag below the wedge, which clears nothing. " +
	"To clear the wedge with the draft, first move its target to a commit at or past every escape named above: publishing then cuts the tag there with the draft's notes, and whatever landed between that run and the new target is released without being listed or counted in the version. " +
	"A tag cut by hand does not publish the draft: the next green run converges it to the range above that tag, and the notes it holds now are gone."

// closeOnTheDraft appends wedgedDraft to the walk's refusal (3) and passes
// every other error through. Every lint-class error the since-tag walk
// returns is a refusal of commits on a published branch (walk.Since:
// walkRefusal, attributionWedge).
func closeOnTheDraft(err error) error {
	var ce *core.Error
	if !errors.As(err, &ce) || ce.Code != core.CodeLint {
		return err
	}
	closed := *ce
	closed.Msg += " " + wedgedDraft
	return &closed
}

// releaseRun is release below its flags: the gates and the walk, the releases
// listing and the target, one plan per line (planLine), the run's writes in
// order (draftplan.PlanRun), then the dry run's render (renderDryRun) or the
// writes carried out (carryOut) and the real run's render. Every line's
// verdict, body and plan exist before any write, so a line that refuses — the
// published floor, an oversized body — stops the run with nothing written. A
// repository without [[packages]] walks as one bare line (sinceTagInput), so
// the per-line loop is the only loop, and newReleaseResult tells the shapes
// apart at the render.
func releaseRun(ctx context.Context, o releaseOptions) error {
	// Caller-input problems surface before any network or git work — and
	// before the environment is judged: --since-tag's shape is checked, the
	// footer file read and --current parsed up front (t-s9ap: parsed after
	// the walk, a malformed --current answered the walk's or the ref guard's
	// 4), and the repository must resolve for the
	// releases listing (sinceTagInput re-resolves it for the walk — same
	// answer, one source of truth in resolveRepo). Checked only inside
	// sinceTagInput, below the ref guard, a malformed tag off the default
	// branch would answer the guard's 4 (t-wjbs).
	if err := walk.CheckTag(o.tag); err != nil {
		return err
	}
	footer, ferr := readFooter(o.footerFile)
	if ferr != nil {
		return ferr
	}
	if _, err := parseCurrent(o.current); err != nil {
		return err
	}
	owner, repoName, oerr := resolveRepo(ctx, o.repo)
	if oerr != nil {
		return oerr
	}
	cfg, err := loadConfig(ctx)
	if err != nil {
		return err
	}
	// Before the walk, not merely before the write: everything above this line
	// is local and free, and sinceTagInput is where the money goes (at least
	// one API round-trip per commit it visits). A run on the wrong ref is not
	// going to be allowed to write, so paying for its verdict is waste — and
	// the walk is also the half that produces the wrong ANSWER, not only the
	// wrong write, which is why this sits above it rather than beside the
	// upsert.
	if rerr := checkReleaseRef(ctx, owner, repoName, o.dryRun); rerr != nil {
		return rerr
	}
	w, perr := sinceTagInput(ctx, cfg, o.tag, o.repo)
	if perr != nil {
		return closeOnTheDraft(perr)
	}
	// A verdict is a claim about the range only when the walk READ it, and
	// release acts on its verdict irreversibly: a walk that came back short
	// stops here, before the releases listing is fetched — fail loud (4), like
	// every other refusal to judge an unread range (DESIGN §4, "fails loud
	// (4)"; the escape is the wedge's, or fetch-depth: 0 when the shortfall
	// names the checkout).
	if !w.Facts.Complete() {
		return core.APIf("this walk did not read %s (%s) — refusing to hand down a verdict computed from a range it could not read; %s",
			w.Source, w.Facts.Shortfall(owner, repoName), w.Facts.Remedy())
	}
	if err := checkLineSelection(o.current, w.Lines); err != nil {
		return err
	}
	// The union rows are what the verdict reports as the commits it read. On
	// the bare line the union is the line. A message no pattern claims never
	// reaches the fold: the walk refused it at its sighting, and a walk that
	// refused one hands down no commits.
	rows, _, cerr := bump.Fold(walk.BumpCommits(w.All), cfg)
	if cerr != nil {
		return cerr
	}
	warnBumpRows(rows)

	// The releases listing feeds both halves of the convergence decision: the
	// glyph-managed drafts to upsert or clear, and the published floor the
	// next version must clear. The dry run performs this read too: only the
	// writes are skipped.
	gh := newGitHub()
	releases, lerr := gh.Releases(ctx, owner, repoName)
	if lerr != nil {
		return lerr
	}
	drafted := planInput(releases)

	// Resolved BEFORE the dry-run fork and above the loop: every line's
	// compare link ends at it, checkReleaseBody sizes the final body, and a
	// dry run previews the real run's --target.
	target := o.target
	if target == "" {
		var herr error
		if target, herr = gitsource.Head(ctx, "."); herr != nil {
			return herr
		}
	}

	// verdicts and lines are appended together, one entry per line, so a
	// Write.Line indexes both.
	var verdicts []packageRelease
	lines := make([]draftplan.LinePlan, 0, len(w.Lines))
	moving := 0
	for _, lw := range w.Lines {
		pv, lp, moves, err := planLine(ctx, cfg, o.current, lw, owner, repoName, target, footer, drafted)
		if err != nil {
			return err
		}
		if moves {
			moving++
		}
		verdicts = append(verdicts, pv)
		lines = append(lines, lp)
	}
	run := draftplan.PlanRun(lines, draftplan.Residue(cfg, drafted))
	var upserts []draftplan.Write
	for _, wr := range run {
		if wr.Kind == draftplan.Upsert {
			upserts = append(upserts, wr)
		}
	}

	// superseded ends a run that leaves the drafts to a newer commit's run: the
	// verdict with no draft but those of the urls this run did write.
	superseded := func(reason string, urls []string) error {
		result := newReleaseResult(cfg, w, rows, unwritten(verdicts), target, len(urls) > 0, moving)
		result.Reason = reason
		if o.json {
			printCompact(result)
			return releaseExit(0, reason, true)
		}
		for _, u := range urls {
			fmt.Fprintln(out, u)
		}
		return releaseExit(0, reason, false)
	}
	// Above the dry-run fork: a dry run previews the real run, action included.
	reason, berr := behindDraft(ctx, gh, owner, repoName, run, target)
	if berr != nil {
		return berr
	}
	if reason != "" {
		return superseded(reason, nil)
	}

	result := newReleaseResult(cfg, w, rows, verdicts, target, len(upserts) > 0, moving)
	if o.dryRun {
		return renderDryRun(run, upserts, target, result, moving, o.json)
	}

	urls, err := carryOut(ctx, gh, owner, repoName, run, target, verdicts)
	if refused, ok := errors.AsType[*github.RefusedError](err); ok {
		reason, serr := supersededBy(ctx, gh, owner, repoName, refused)
		if serr != nil {
			return serr
		}
		return superseded(reason, urls)
	}
	if err != nil {
		return err
	}
	result = newReleaseResult(cfg, w, rows, verdicts, target, len(upserts) > 0, moving)
	if o.json {
		printCompact(result)
		return releaseExit(moving, result.Reason, true)
	}
	for _, u := range urls {
		fmt.Fprintln(out, u)
	}
	return releaseExit(moving, result.Reason, len(upserts) > 0)
}

// planLine decides one line with nothing written and returns its verdict, its
// plan for draftplan.PlanRun, and whether the line moves — a release verdict;
// the placeholder draft_on_none maintains does not move. A line folding to
// none with draft_on_none off writes no draft, so its plan is the deletion of
// its managed drafts alone. Every other line gets its draft's tag — the next
// version, cleared against the published floor, or the placeholder — and its
// body: the notes closed by the compare link, the footer, composed over the
// kept draft's hand region and sized. drafted is the releases listing.
func planLine(ctx context.Context, cfg *config.Config, currentFlag string, lw walk.LineWalk, owner, repoName, target, footer string, drafted []draftplan.Draft) (packageRelease, draftplan.LinePlan, bool, error) {
	fl, ferr := foldLine(ctx, cfg, currentFlag, lw)
	if ferr != nil {
		return packageRelease{}, draftplan.LinePlan{}, false, ferr
	}
	pv := packageRelease{Path: lw.Package.Path, Current: fl.current.String(), Level: string(fl.dec.Level), Commits: fl.rows, Reason: fl.reason}
	if fl.dec.Level == bump.LevelNone && !cfg.Note.DraftOnNone {
		plan := draftplan.PlanDraft(lw.TagLine, fl.dec.Level, "", false, drafted)
		pv.Action = string(plan.Action)
		return pv, draftplan.LinePlan{Plan: plan}, false, nil
	}
	// tagName is what the kept (or created) draft converges to: the next
	// version on a release verdict, the Unreleased placeholder on a
	// maintained none (draft_on_none — the flag's whole point is that a
	// quiet merge keeps the door open instead of deleting the draft).
	tagName := draftplan.PlaceholderTagOn(lw.TagLine)
	moves := false
	if fl.next != nil {
		if gerr := draftplan.CheckPublishedFloor(lw.TagLine, *fl.next, drafted); gerr != nil {
			return packageRelease{}, draftplan.LinePlan{}, false, gerr
		}
		tagName = fl.next.TagOn(lw.TagLine.Prefix)
		pv.Next = fl.next.String()
		moves = true
	}
	sections, gerr := notes.Group(walk.NoteCommits(lw.Commits), cfg)
	if gerr != nil {
		return packageRelease{}, draftplan.LinePlan{}, false, gerr
	}
	// The link closes the notes, BEFORE the footer: the machine region is
	// then notes' output for the same walk followed by the caller's block.
	// Each line's link starts at that line's own base tag — never the
	// union's merge base, never a sibling's tag (§4.1).
	body := compareLink(notes.Render(sections), owner, repoName, lw.BaseTag, target)
	if footer != "" {
		// One --- line between the notes and the caller's install block
		// (Q11) — composed here so a dry run previews the EXACT published
		// body and no caller ever concatenates markdown in shell.
		body = body + "\n---\n\n" + footer
	}
	// The plan is computed BEFORE the body is final, because the body
	// depends on it: an update must re-read the kept draft's current body
	// and carry the hand region across (see draftplan.ComposeBody) — the
	// rolling draft is the one place a human can write release prose, and
	// rewriting it blind is how that prose was silently destroyed on the
	// next push (t-qgps).
	plan := draftplan.PlanDraft(lw.TagLine, fl.dec.Level, tagName, cfg.Note.DraftOnNone, drafted)
	body = draftplan.ComposeBody(plan.Keep, body)
	// Sized BEFORE the dry-run fork: a dry run previews the real run, and
	// a body the real run refuses must fail the preview identically. Sized
	// over the FINAL body, hand region and compare link included — a human
	// can write the draft over the limit, and the refusal must name it
	// before the API does.
	if serr := checkReleaseBody(body); serr != nil {
		return packageRelease{}, draftplan.LinePlan{}, false, serr
	}
	pv.Tag, pv.Body, pv.Action = tagName, body, string(plan.Action)
	return pv, draftplan.LinePlan{Plan: plan, Body: body}, moves, nil
}

// renderDryRun is the dry run's output once the run is planned: a notice per
// upsert the real run would make, one count each for its residual and its
// stale deletes, a notice per residue write, then stdout — the JSON verdict,
// or one block per upserted draft (its tag line, a blank line, its body) — and
// the exit. It writes nothing to GitHub. The residue's notice says it would be
// deleted, where a real run speaks only once its DELETE went (DESIGN §4.1,
// "`release --dry-run` names the residue; a real run's notice waits for the
// `DELETE`").
func renderDryRun(run, upserts []draftplan.Write, target string, result releaseResult, moving int, asJSON bool) error {
	for _, u := range upserts {
		noticef("dry run: the upsert would %s the rolling draft %s at %s", u.Action, u.Tag, target)
	}
	residuals, stale := 0, 0
	for _, wr := range run {
		switch wr.Kind {
		case draftplan.Upsert:
		case draftplan.Residual:
			residuals++
		case draftplan.Stale:
			stale++
		}
	}
	if residuals > 0 {
		noticef("dry run: %d residual draft(s) to delete (a delete that will not go fails the run)", residuals)
	}
	if stale > 0 {
		noticef("dry run: %d stale draft(s) to delete after the upserts", stale)
	}
	for _, wr := range run {
		if wr.IsResidue() {
			noticef("dry run: the bare draft %s (release id %d) is the single line's residue — this repository declares packages and no root package, so no line will converge it again; it would be deleted, and a hand region it carried would go with it (move that prose into the line's own draft, above the marker, before a real run)", wr.Draft.TagName, wr.Draft.ID)
		}
	}
	if asJSON {
		printCompact(result)
		return releaseExit(moving, result.Reason, true)
	}
	if len(upserts) == 0 {
		// Nothing to print, and no zero-byte write: on macOS an empty
		// write to a pipe whose reader has gone is still a SIGPIPE.
		return releaseExit(moving, result.Reason, false)
	}
	blocks := make([]string, 0, len(upserts))
	for _, u := range upserts {
		blocks = append(blocks, u.Tag+"\n\n"+u.Body)
	}
	fmt.Fprint(out, strings.Join(blocks, "\n"))
	return releaseExit(moving, result.Reason, true)
}

// carryOut is the run's one writer: it makes the plan's writes in order and
// returns the URL of every draft it wrote, in write order, each also set on
// the verdict of the line its write names (verdicts[wr.Line]). What a
// failure means is the write's kind, and the policy for each is here (DESIGN
// §4, "the order is the general fix"; §4.1, "Every line's upsert lands before
// any draft is deleted", "A none line's failed residual delete fails the run;
// a stray's warns" and "A failed residual is answered only once every other
// delete has been tried"). An upsert's failure returns, the lines already
// written standing and their URLs beside the error. A residual's is answered only after every other delete
// was tried — one line's failed action is no reason to leave another's undone
// or a stale draft standing unwarned — and an interrupt is never absorbed. A
// stale draft's is convergeStray's warning. What a publish that met a write
// says is publishrace.go's.
func carryOut(ctx context.Context, gh *github.Client, owner, repoName string, run []draftplan.Write, target string, verdicts []packageRelease) ([]string, error) {
	// Spoken once the residue's DELETE went, never at plan time (DESIGN §4.1,
	// "`release --dry-run` names the residue; a real run's notice waits for
	// the `DELETE`"; t-xz1z).
	residueGone := func(wr draftplan.Write) {
		if wr.IsResidue() {
			noticef("the bare draft %s (release id %d) is the single line's residue — this repository declares packages and no root package, so no line would converge it again; a hand region it carried is gone with it", wr.Draft.TagName, wr.Draft.ID)
		}
	}
	var urls []string
	var deleteErr error
	// deleted runs after a DELETE went; only an interrupt stops the run there.
	deleted := func(wr draftplan.Write) error {
		residueGone(wr)
		err := deletedPublished(ctx, gh, owner, repoName, *wr.Draft)
		if core.IsInterrupted(err) {
			return err
		}
		if deleteErr == nil {
			deleteErr = err
		} else if err != nil {
			warnf("%v", err) // the run returns one failure, and no later run finds a release that is gone
		}
		return nil
	}
	for _, wr := range run {
		switch wr.Kind {
		case draftplan.Upsert:
			params := github.ReleaseParams{TagName: wr.Tag, Target: target, Name: wr.Tag, Body: wr.Body, Draft: true}
			var rel github.Release
			var werr error
			if wr.Action == draftplan.ActionUpdate {
				rel, werr = gh.UpdateRelease(ctx, owner, repoName, wr.Draft.ID, params)
			} else {
				rel, werr = gh.CreateRelease(ctx, owner, repoName, params)
			}
			if werr != nil {
				if len(urls) > 0 {
					warnf("%d line(s) were written before this failure and stand; the remaining lines converge on the next run", len(urls))
				}
				return urls, publishedUpsert(ctx, gh, owner, repoName, wr.Tag, werr)
			}
			noticef("draft release %s %sd at %s (unpublished — the tag is created at that commit when a human publishes): %s", wr.Tag, wr.Action, target, rel.URL)
			urls = append(urls, rel.URL)
			verdicts[wr.Line].URL = rel.URL
		case draftplan.Residual:
			gone, derr := gh.DeleteRelease(ctx, owner, repoName, wr.Draft.ID)
			switch {
			case sparedPublished(derr):
			case derr == nil:
				noticef("no release is due — %s the residual draft %s (release id %d)", discardedOrGone(gone), wr.Draft.TagName, wr.Draft.ID)
				if ierr := deleted(wr); ierr != nil {
					return nil, ierr
				}
			case core.IsInterrupted(derr):
				return nil, derr
			case deleteErr == nil:
				deleteErr = derr
			default:
				warnf("the residual draft %s (release id %d) would not go either: %v — the run fails on the first that would not, and the next run tries every one again", wr.Draft.TagName, wr.Draft.ID, derr)
			}
		case draftplan.Stale:
			went, cerr := convergeStray(ctx, gh, owner, repoName, *wr.Draft)
			if cerr != nil {
				return nil, cerr
			}
			if went {
				if ierr := deleted(wr); ierr != nil {
					return nil, ierr
				}
			}
		}
	}
	if deleteErr != nil {
		return nil, deleteErr
	}
	return urls, nil
}

// newReleaseResult is the one producer of the machine verdict, and where the
// render tells the bare line from the lines. Without [[packages]] the bare
// line's verdict fills the scalars — its reason unprefixed, its tag bare; a
// maintained none's reason is the none reason, as bump's and every packages
// line's is. With packages declared the scalars stay empty, packages[]
// carries one verdict per line, and the reason is packagesReason's.
// target is reported exactly when a draft is
// upserted (drafted), single line and packages alike: the gate is the draft
// count, never moving, because a draft_on_none placeholder is a draft that
// points at target too.
func newReleaseResult(cfg *config.Config, w walk.Result, rows []bump.Row, verdicts []packageRelease, target string, drafted bool, moving int) releaseResult {
	res := releaseResult{Commits: rows, Pulls: w.Facts.Pulls, Unknown: w.Facts.Unknown}
	if drafted {
		res.Target = target
	}
	if len(cfg.Packages) == 0 {
		one := verdicts[0]
		res.Current, res.Level, res.Next, res.Tag, res.Body, res.Action, res.URL, res.Reason = one.Current, one.Level, one.Next, one.Tag, one.Body, one.Action, one.URL, one.Reason
		return res
	}
	res.Packages = verdicts
	res.Reason = packagesReason(verdicts, moving)
	return res
}

// releaseExit is the exit once stdout is written: nil when a line moves, and
// otherwise the uniform soft no-release (1) — a maintained placeholder
// (draft_on_none) keeps a door open, it does not release, and a run whose
// drafts are a newer commit's to write (behindDraft, supersededBy) passes no
// moving line — quiet when stdout carries the verdict (the JSON, or at least
// one draft's block or URL) and the envelope otherwise.
func releaseExit(moving int, reason string, verdictOnStdout bool) error {
	if moving > 0 {
		return nil
	}
	return core.NoReleasef("%s", reason).Quiet(verdictOnStdout)
}

// planInput adapts the releases listing for draftplan, which reads all of it:
// the drafts for what is glyph-managed (house-shaped drafts and the
// Unreleased placeholder) and the kept draft's body, the published releases
// for the floor.
func planInput(releases []github.Release) []draftplan.Draft {
	out := make([]draftplan.Draft, 0, len(releases))
	for _, r := range releases {
		out = append(out, draftplan.Draft{ID: r.ID, TagName: r.TagName, Target: r.Target, Draft: r.Draft, Body: r.Body})
	}
	return out
}

// convergeStray deletes one stale draft AFTER the upserts landed and treats
// one that will not go as a WARNING, never a failure: the exit code answers
// whether the verdict landed, and after the write it did (DESIGN §4, "the
// order is the general fix"; t-yq7m). went reports that the DELETE went and
// its notice was printed. An interrupt is never absorbed (internal/github
// classifies a canceled context as CodeInterrupted).
func convergeStray(ctx context.Context, gh *github.Client, owner, repo string, s draftplan.Draft) (went bool, err error) {
	gone, derr := gh.DeleteRelease(ctx, owner, repo, s.ID)
	if sparedPublished(derr) {
		return false, nil
	}
	if derr != nil {
		if core.IsInterrupted(derr) {
			return false, derr
		}
		warnf("the notes landed, but the stale draft %s (release id %d) would not go: %v — "+
			"it converges on the next release; do NOT publish it, a stale tag at a stale "+
			"target wedges the next release at the published floor", s.TagName, s.ID, derr)
		return false, nil
	}
	noticef("%s the stale draft %s (release id %d)", discardedOrGone(gone), s.TagName, s.ID)
	return true, nil
}

// discardedOrGone words a delete's notice for what actually happened. A delete
// whose retry found the release already absent reached its goal without glyph
// ever seeing its own request succeed, and 404 is also how GitHub answers for a
// repository the credential can no longer see — so on that path the notice says
// what was OBSERVED (it is not there) instead of claiming a deletion. It matters
// most on the none verdict, where no later write exists to contradict it.
func discardedOrGone(alreadyGone bool) string {
	if alreadyGone {
		return "found already gone (the retried delete was answered 404, so this is unconfirmed):"
	}
	return "discarded"
}

// readFooter reads the --footer-file when one is named, before any request
// goes out, and classifies a failure as loadConfig classifies glyph.toml's
// (DESIGN §5, "The `2`/`4` line is drawn on what was observed" and
// "`config.StatReadable` classifies `--footer-file`: read, caller's input
// at 2, or refused at 4"), through config.StatReadable — the path is one
// the caller typed to be read, so a pipe (`<(…)`, a piped /dev/stdin) or a
// character device is read as a file is. What was observed at the path —
// nothing there, a path through a file or too long to exist, a directory —
// is the caller's input (2); a stat or a read the filesystem refused
// (permission denied, an I/O fault) observed nothing, so it is the
// no-answer code (4), as the same event is for glyph.toml, a hook and
// init's write. Every *fs.PathError goes out as it is: it names the
// operation and the path once.
func readFooter(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	if err := config.StatReadable(path); err != nil {
		if _, notAFile := errors.AsType[*config.NotAFileError](err); notAFile || config.PathsOwnFault(err) {
			return "", core.Usagef("--footer-file: %v — name a Markdown file to append after the notes, or omit the flag", err)
		}
		return "", core.APIf("--footer-file: %v — glyph could not read the footer, so no draft was computed", err)
	}
	content, err := os.ReadFile(path) // #nosec G304 -- the caller names their own footer file
	if err != nil {
		return "", core.APIf("--footer-file: %v — glyph could not read the footer, so no draft was computed", err)
	}
	return string(content), nil
}
