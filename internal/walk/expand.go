package walk

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/akira-toriyama/glyph/v8/internal/bump"
	"github.com/akira-toriyama/glyph/v8/internal/config"
	"github.com/akira-toriyama/glyph/v8/internal/github"
	"github.com/akira-toriyama/glyph/v8/internal/gitsource"
)

// walk is one walk over a range in progress. Its contract is an order: newWalk
// opens it over the range's log, visit is called once per commit of that log,
// oldest first, and reconcile closes it once after the last visit; the verdict
// — the walked list with its facts, or the refusal of every wedge — is read
// only then. The field docs say what each ledger keeps and why the order
// matters.
type walk struct {
	Walker
	cfg                   *config.Config
	owner, repo, revRange string
	// ranges is the lines the walk answers for, with each line's own range
	// under [[packages]]: what a refused commit's escape is named per line
	// from, and what tells a commit released on every line, which the walk
	// does not judge (judges).
	ranges lineRanges

	// commits is the walked list, oldest first, every commit represented once.
	commits []Commit
	// facts is normalized up front so the JSON surface never emits null:
	// .pulls is indexable on every verdict, the none verdict included, with
	// no null-check at each consumer.
	facts Facts
	// seen holds every SHA already REPRESENTED in the fold — a commit two
	// merged pulls list (a stacked branch carries its base pull's), a
	// merge-merged pull's commits met on main and again inside its listing —
	// and the CANONICAL commit of every resolved pull, which comes back around
	// too (a pull squash-merged into a topic branch leaves its squash commit
	// inside the listing of the pull that landed the branch). The walk runs
	// oldest first, so a shared commit is attributed to whatever first landed
	// it, and a merge point is always walked AFTER the commits it merges
	// (DESIGN §4).
	seen map[string]bool
	// wedges is every commit the walk refused, from either arm. The refusal
	// goes out after the WHOLE range is walked, as the fold's does
	// (bump.Refusal): stopping at the first answered a cleanup of several
	// commits with one red run per commit.
	wedges []wedge
	// wedged is each refused sha's index in wedges, for a pull that lists a
	// commit another pull already had refused.
	wedged map[string]int
	// unjudged is every listed commit represented without a judgment of its
	// message: its first sighting sat at an identity every line had released
	// (judges). seen alone cannot tell it from a commit judged and accepted,
	// or from a resolved pull's canonical commit, whose squash subject must
	// never be judged (t-7zt7) — and a later pull pending on some line judges
	// exactly these (t-wjbs).
	unjudged map[string]bool
	// landings is where each listed sha landed, as far as this walk has read:
	// the commit it landed as and the pull that landed it, the first to do so
	// (land) — a footprint's answer for a pull this walk expanded, and for a
	// pull it does not fold, one behind the base or an excluded author's own,
	// the footprint's answer against that pull's merge point, else the merge
	// point itself (landListing). seen cannot answer for these: a pre-rebase
	// sha is folded under its landing site, and a pull the walk does not fold
	// is represented by no listed sha (placeStacked). The pull is kept
	// because a pull is never "another pull" to itself: --pr of a merged pull
	// reads its own merge point back (landedElsewhere).
	landings map[string]landing
	// readBackDone is every commit readBack has asked GitHub about: pulls that
	// forked behind the base read overlapping windows, and each costs a request.
	readBackDone map[string]bool
	// readBackTop is where the read-back's window ends: the base of a tagged
	// range (what the range holds, the walk expands itself), HEAD for an open
	// pull's listing (OpenPull), "" for the whole-history arm, which has no
	// released branch to read behind.
	readBackTop string
	// readBackCap bounds the commits one readBack may ask GitHub about, 0 for
	// no bound: the release walk's window ends at the base, which moves only by
	// releasing, so it is priced and never capped (DESIGN §4.1, "Only the
	// untagged arm is capped"); an open pull's window ends at HEAD and grows
	// with the pull's staleness, so OpenPull caps it at walkCap and says so.
	readBackCap int
	// inRange is every SHA this walk will visit — what makes "covered"
	// checkable: a commit stands aside only for a pull whose canonical commit
	// is IN HERE, never for one merged into another base branch (DESIGN §4,
	// "Covered is deliberately gated").
	inRange map[string]bool
	// The covered ledger, in walk order, and the pulls actually expanded;
	// reconcile compares the two, because a covered pull nothing expanded is
	// a merged pull every commit of which stood aside (t-7zt7).
	coveredPulls map[int]bool
	coveredOrder []int
	expanded     map[int]bool
	// truncatedAt is, per line under [[packages]], what a tag on that line
	// must sit at or past to take the truncated pulls out of its walk: a
	// truncated pull's merge point where the line's range holds it, and for a
	// pull whose merge point every line has released, each commit that stood
	// aside for it unrepresented where the line's range holds that commit
	// (closeCapped) — what facts.truncatedTags names; nil on the single line.
	truncatedAt lineBases
	// aside is, per merged pull, the commits that stood aside for its merge
	// point (visit's covered arm), in walk order. A capped listing may never
	// return one of them, and whether another expansion represented it is
	// known only once every listing is folded (closeCapped).
	aside map[int][]string
	// cappedReleased is the pulls whose listing sat at GitHub's cap at a
	// merge point every line had released, in walk order: whether such a
	// listing left anything unreleased unread is answered at the close
	// (closeCapped).
	cappedReleased []cappedPull
	// visited counts the commits the walk asked GitHub about, unknown the ones
	// GitHub did not know; reconcile reads the all-unknown shape off them.
	visited, unknown int
}

// ShallowWarning is the one sentence a shallow checkout gets from the walk,
// and from preview's floor guard, which skips the walk on an untagged base
// and must say the same thing about the same checkout (t-txed): a second
// phrasing would read as a second condition.
const ShallowWarning = "this is a SHALLOW checkout: the walk cannot tell a commit that never landed on the released branch from one git does not have, so a merged pull request's commits can be counted again even though an earlier tag shipped them. Check out with full history (actions/checkout with fetch-depth: 0) before releasing"

// walkSince is the walk over revRange: the log, the shallow question asked
// once, one visit per commit, and reconcile — the walked list with its facts,
// and the walk itself, whose wedges are the grammar's refusals for Since to
// word beside attribution's (walkRefusal), so one red run names both. An
// error out of a visit is the API's or git's as received; Outranks decides
// whether the wedges already found are the verdict over it, and then the
// error is their refusal: the walk never finished, so nothing is attributed.
func (w Walker) walkSince(ctx context.Context, cfg *config.Config, owner, repo, revRange string, ranges lineRanges) ([]Commit, Facts, *walk, error) {
	raws, err := w.Git.Log(ctx, revRange)
	if err != nil {
		return nil, Facts{}, nil, err
	}
	// Asked once per WALK, before any expansion, never lazily on the first
	// pull that expands: a walk where no pull resolves is still a walk over a
	// truncated history, and it was the one that never asked (DESIGN §4).
	shallow, serr := w.Git.IsShallow(ctx)
	if serr != nil {
		return nil, Facts{}, nil, serr
	}
	if shallow {
		w.Report.Warnf("%s", ShallowWarning)
	}
	// Every commit of the range is asked about, in this order (visit).
	shas := make([]string, len(raws))
	for i, raw := range raws {
		shas[i] = raw.SHA
	}
	w.Pulls.Expect(owner, repo, shas)
	wk := newWalk(w, cfg, owner, repo, revRange, raws, shallow, ranges)
	for _, raw := range raws {
		if err := wk.visit(ctx, raw); err != nil {
			if w.Outranks("the rest of the range", len(wk.wedges) > 0, err) {
				return nil, Facts{}, nil, wk.walkRefusal(nil)
			}
			return nil, Facts{}, nil, err
		}
	}
	wk.reconcile()
	return wk.commits, wk.facts, wk, nil
}

// newWalk opens a walk over raws, the range's log oldest first: every ledger
// empty, every sha of the range indexed, and the checkout's shallowness
// recorded as a fact.
func newWalk(w Walker, cfg *config.Config, owner, repo, revRange string, raws []gitsource.RawCommit, shallow bool, ranges lineRanges) *walk {
	inRange := make(map[string]bool, len(raws))
	for _, raw := range raws {
		if raw.SHA != "" {
			inRange[raw.SHA] = true
		}
	}
	top, tagged := strings.CutSuffix(revRange, "..HEAD")
	if !tagged {
		top = ""
	}
	return &walk{
		Walker:       w,
		cfg:          cfg,
		owner:        owner,
		repo:         repo,
		revRange:     revRange,
		ranges:       ranges,
		facts:        Facts{Pulls: []PullExpansion{}, shallow: shallow},
		seen:         map[string]bool{},
		wedged:       map[string]int{},
		unjudged:     map[string]bool{},
		landings:     map[string]landing{},
		readBackDone: map[string]bool{},
		readBackTop:  top,
		inRange:      inRange,
		coveredPulls: map[int]bool{},
		expanded:     map[int]bool{},
		aside:        map[int][]string{},
	}
}

// OpenPull is a pull's listing as --pr reads it: what GitHub lists, less every
// commit another pull already landed on the released branch, which is not
// this pull's own work. GitHub goes on listing a base pull's commits in the
// pull stacked on it after the base merges (DESIGN §4, "A stacked pull lists
// what its base landed"), and read whole the listing promised a level the
// release walk then refused to give (t-vc8c). The question is the walk's
// third, asked with the walk's read-back over the one window a pull read by
// number has: from its fork to HEAD, which holds what the base tag released
// and what merged since — this pull itself, once merged, whose own landings
// are its own work (landedElsewhere). The window grows with the pull's
// staleness, so it is capped (readBackCap): past the cap the listing is read
// whole and the warning says what that risks. Nothing is judged here; a
// dropped commit is said with a notice, as the walk says its own drops.
//
// capped says the listing sits at GitHub's cap (github.PullCommitsCap), of the
// listing as GitHub returned it, before any commit is dropped. PullRawCommits
// has said the warning; a reader that must not answer from a truncated
// listing — the pull title's sigil (DESIGN §6) — asks this.
func (w Walker) OpenPull(ctx context.Context, cfg *config.Config, owner, repo string, number int) (own []gitsource.RawCommit, capped bool, err error) {
	listing, err := w.PullRawCommits(ctx, owner, repo, number)
	if err != nil {
		return nil, false, err
	}
	capped = len(listing) >= github.PullCommitsCap
	wk := newWalk(w, cfg, owner, repo, "", nil, false, lineRanges{})
	wk.readBackTop = "HEAD"
	wk.readBackCap = walkCap
	if err := wk.readBack(ctx, number, listing); err != nil {
		return nil, false, err
	}
	own = make([]gitsource.RawCommit, 0, len(listing))
	for _, r := range listing {
		if on := wk.landedElsewhere(r.SHA, number); on != "" {
			w.Report.Noticef("commit %.7s in pull request #%d already landed on the released branch as %.7s through another pull request — it is not this pull's own work and is not counted", r.SHA, number, on)
			continue
		}
		own = append(own, r)
	}
	return own, capped, nil
}

// visit folds one commit of the range in by what resolves it: a merge point
// expands the pull it resolves to, a covered commit stands aside for its
// pull's merge point, and everything else falls back to its own message — an
// excluded author's commit to no message at all, its own pull's listing
// landed and not folded. The error is the API's or
// git's as received; walkSince decides what it means for the verdict.
func (w *walk) visit(ctx context.Context, raw gitsource.RawCommit) error {
	// A merge point is a POINTER to a pull request, not a message being
	// judged, so nothing about the commit excludes it before resolution:
	// neither its subject nor its parent count — judging the shape dropped a
	// whole pull out of a release in silence (t-7zt7; DESIGN §4) — nor its
	// author, which GitHub writes from the pull's opener on a squash and from
	// whoever pressed the button on a merge commit, and which says nothing of
	// who wrote the commits inside (resolve; t-saky).
	w.visited++
	m, covering, lag, err := w.resolve(ctx, raw, w.inRange)
	if err != nil {
		return err
	}
	excluded := w.excludes(raw)
	// Ledger first, whatever this commit resolves to: a commit can name the
	// pull that merged it AND a pull that merely carries it (a sub-PR's
	// squash commit is inside the branch of the pull that landed it), and
	// reconcile needs both sightings. An excluded author's commit never
	// stands aside — it joins the walk under its own sha — so it reports
	// itself covered by nothing.
	if !excluded {
		for _, n := range covering {
			if !w.coveredPulls[n] {
				w.coveredPulls[n] = true
				w.coveredOrder = append(w.coveredOrder, n)
			}
		}
	}
	switch {
	case lag:
		// GitHub does not know the SHA yet (422) — the walk outran the API
		// right after a push. DESIGN §4's API lag: fall back, never fail.
		w.unknown++
	case m != nil && m.expands:
		if err := w.expand(ctx, m, raw.SHA); err != nil {
			return err
		}
		// The canonical commit is now represented BY that expansion, so it
		// joins the same set — recorded after the expansion, never before,
		// because a rebase-merge's merge_commit_sha is the last rebased
		// commit and appears in the listing it must still be folded from.
		if raw.SHA != "" {
			w.seen[raw.SHA] = true
		}
		return nil
	case !excluded && len(covering) > 0:
		// Covered: part of a merged pull whose canonical commit is in this
		// range and expands it — a rebase-merge's earlier commits, a
		// merge-merged pull's branch commits (the log runs without
		// --first-parent). Counting this one too would double it; if the
		// canonical commit never resolves, reconcile names the pull, and if
		// it resolves to a capped listing that does not return this commit,
		// closeCapped answers for it.
		for _, n := range covering {
			w.aside[n] = append(w.aside[n], raw.SHA)
		}
		return nil
	case m != nil:
		// The pull is the excluded author's own: nothing of it folds, and its
		// listing still says what this merge point landed, which a pull
		// stacked on it lists again (landListing).
		if err := w.landListing(ctx, m, raw.SHA); err != nil {
			return err
		}
	}
	w.fallback(raw, lag)
	return nil
}

// excludes reports a commit an exclude_authors author wrote: its message is
// never judged and it never moves the version, wherever the walk meets it.
func (w *walk) excludes(raw gitsource.RawCommit) bool {
	return slices.Contains(w.cfg.ExcludeAuthors, raw.Author)
}

// merged is a merge point resolved: the pull it merged and that pull's
// listing as GitHub returns it, capped when the listing sits at GitHub's cap.
// expands is whether the walk folds the pull in at this merge point; a pull
// that does not expand still landed what it lists (landListing).
type merged struct {
	number  int
	listing []gitsource.RawCommit
	capped  bool
	expands bool
}

// resolve reads raw as a merge point: the pull that merged it and that pull's
// listing, nil when it merged none. It is the one reader behind the walk's
// expansion (visit) and the read-back (readBackPull), so a commit one of them
// takes for a merge point the other does too — a read-back with a gate of its
// own read a merged pull as another pull to its own commits
// (TestPullSideReadsAnExcludedAuthorsMergePointAsItsOwn).
//
// An excluded author's commit is asked about like any other, and its pull
// expands only when the listing holds a commit by someone else: a human's fix
// pushed onto a bot's branch lands under the bot's name, as does any pull an
// automation merges with the button, and unresolved it left the version in
// silence or stood the pull's commits aside for good (t-saky). A listing of
// excluded authors alone does not expand, so the routine bot pull stays one
// commit placed by what it landed. A listing at GitHub's cap cannot say that
// nobody else committed past the cap, so it expands and takes the truncation
// every capped listing takes: unexpanded, a bot-pressed merge commit over such
// a pull lost it on every run under a remedy naming the API's lag
// (TestSinceTagExcludedAuthorsCappedListingIsTruncatedNotLost).
//
// The pull is returned whether or not it expands, because both callers land
// its listing: a pull read as no pull at all left its commits to be recorded
// under the pull stacked on it, and read by number it lost them as another
// pull's work (TestPullSideReadsAnExcludedAuthorsOwnPullAsItsOwn).
//
// lag is GitHub's 422 for the sha, which each caller answers its own way.
// covering is mergedPullFor's, whatever raw resolved to.
func (w *walk) resolve(ctx context.Context, raw gitsource.RawCommit, inRange map[string]bool) (m *merged, covering []int, lag bool, err error) {
	number, found, covering, err := w.mergedPullFor(ctx, w.owner, w.repo, raw.SHA, inRange)
	switch {
	case github.IsCommitUnknown(err):
		return nil, nil, true, nil
	case err != nil || !found:
		return nil, covering, false, err
	}
	listing, capped, err := w.pullListing(ctx, w.owner, w.repo, number)
	if err != nil {
		return nil, nil, false, err
	}
	expands := !w.excludes(raw) || capped || slices.ContainsFunc(listing, func(r gitsource.RawCommit) bool { return !w.excludes(r) })
	return &merged{number: number, listing: listing, capped: capped, expands: expands}, covering, false, nil
}

// expand folds one RESOLVED merged pull into the walk, canonical being the
// merge point that resolved to it; reconcile never calls it, because a
// listing fetched without a canonical commit in range says nothing about
// which of its commits belong to this walk (DESIGN §4, "warns and does not
// expand"). The listing is filtered BEFORE anything judges it — by where
// each commit landed (mainFootprint: the range governs whatever git can
// place; placeStacked: and whatever another pull landed) and by seen (an
// already-represented commit must never fail the release; its message may be
// a squash subject) — and what remains is pre-flighted against the pattern
// file HERE, where the pull association still exists to word the refusal
// (wedge).
func (w *walk) expand(ctx context.Context, m *merged, canonical string) error {
	number, listing := m.number, m.listing
	// Recorded HERE, not in PullRawCommits, which --pr shares and which
	// carries no facts: only a walk acts on its verdict irreversibly. A
	// commit past the cap that the released branch holds under no sha of its
	// own is governed by the merge point, so it is unreleased on the lines
	// whose range holds the merge point, and the truncation is recorded for
	// them. When no line's range does — every line has released it, which
	// only [[packages]] can reach — the one commit past the cap that nothing
	// else counts and that can
	// still be unreleased is one the branch holds under its own sha, which
	// stood aside for this pull; whether anything represented it is known
	// only at the close (closeCapped).
	if m.capped && w.ranges.releasedEverywhere(canonical) {
		w.cappedReleased = append(w.cappedReleased, cappedPull{number: number, listed: len(listing)})
	} else if m.capped {
		w.warnCapped(number, len(listing))
		w.facts.truncated = append(w.facts.truncated, number)
		if w.ranges.holds != nil {
			if w.truncatedAt == nil {
				w.truncatedAt = make(lineBases, len(w.ranges.lines))
			}
			w.truncatedAt.add(canonical, w.ranges.reach(canonical))
			w.facts.truncatedTags = lineTags(w.ranges.lines, w.truncatedAt)
		}
	}
	// Where did each listed commit LAND on the released branch? That is the
	// only question that lets the walk RANGE — a git fact — govern a listing
	// that knows nothing about it. A commit with no landing site is governed
	// by the pull alone and folds exactly as it always did; one that landed
	// is folded only if its landing site is in range.
	landed, err := w.mainFootprint(ctx, canonical, listing, "HEAD")
	if err != nil {
		return err
	}
	if err := w.placeStacked(ctx, number, canonical, listing, landed); err != nil {
		return err
	}
	contributed := 0
	for i, r := range listing {
		if on := landed[i]; on != "" {
			w.land(r.SHA, on, number)
			if !w.inRange[on] {
				w.Report.Noticef("commit %.7s in pull request #%d landed on the released branch as %.7s, which is outside %s — it shipped under an earlier tag and is not counted again", r.SHA, number, on, w.revRange)
				continue
			}
			// The landing site is the identity that matters downstream: the
			// notes must cite a commit the repository actually has, and a
			// rebase-merge's listing reports pre-rebase shas that exist on
			// no branch. Substituting here also makes the walk-wide dedup
			// below compare like with like.
			r.SHA = on
		}
		c := Commit{Raw: r, Pull: number, Landed: landed[i] != "", mergePoint: canonical}
		judged := w.judges(c.governing())
		if i, refused := w.wedged[r.SHA]; refused {
			// A refused commit a second pull lists (a stacked pull carries
			// its base pull's commits) is one row, and one more escape only
			// when the escapes named so far do not clear this sighting: a
			// base at an escape the read-back reaches from this listing's
			// fork drops the commit here before anything judges it, and
			// naming this pull's merge point too would send the operator
			// past this pull's own work (DESIGN §4, "Neither the order of
			// the merges nor a refused commit changes the third question's
			// answer").
			if judged {
				clears, err := w.readsBackTo(ctx, listing, w.wedges[i])
				if err != nil {
					return err
				}
				if !clears {
					w.wedges[i].escapes = append(w.wedges[i].escapes, placeEscape(w.owner, w.repo, number, canonical, onMain(r.SHA, w.inRange)))
				}
			}
			continue
		}
		judgeMessage := judged && !w.excludes(r)
		if r.SHA != "" && w.seen[r.SHA] {
			// An earlier pull listed it at an identity every line had
			// released, so it went in unjudged; this sighting's identity is
			// pending on some line, so its message is judged now, and the
			// refusal names this sighting's escape — never the other's,
			// which every line already passed.
			if judgeMessage && w.unjudged[r.SHA] {
				if row, ok := unclaimed(w.cfg, r); ok {
					w.refuse(row, number, canonical, r.SHA)
					continue
				}
			}
			w.Report.Noticef("commit %.7s in pull request #%d is already represented in this walk (a stacked branch carries its base PR's pre-squash commits; a merge-merged PR's commits sit on main under these same SHAs; a sub-PR's squash commit rides inside the PR that landed its branch) — counted once", r.SHA, number)
			continue
		}
		if judgeMessage {
			if row, ok := unclaimed(w.cfg, r); ok {
				w.refuse(row, number, canonical, r.SHA)
				continue
			}
		}
		if r.SHA != "" {
			w.seen[r.SHA] = true
			if !judged {
				w.unjudged[r.SHA] = true
			}
		}
		w.commits = append(w.commits, c)
		contributed++
	}
	w.facts.Pulls = append(w.facts.Pulls, PullExpansion{Number: number, Commits: contributed})
	w.expanded[number] = true
	return nil
}

// refuse records a refused commit from either arm: represented like any other
// commit, and remembered as refused, so one refused commit is one row however
// many pulls list it and however often the released branch meets it. number
// and mergePoint are the pull the walk resolved it from (0, "" on the
// fallback arm); sha is the commit's own identity, and onMain places the
// escape at it exactly when the range holds it — always for the fallback
// arm's commit, which is the log's own (newWalk indexes every sha visit is
// handed), and only where it landed in range for a listed one.
func (w *walk) refuse(row bump.Refusal, number int, mergePoint, sha string) {
	if sha != "" {
		w.seen[sha] = true
		w.wedged[sha] = len(w.wedges)
	}
	w.wedges = append(w.wedges, newWedge(row, w.owner, w.repo, number, mergePoint, onMain(sha, w.inRange)))
}

// judges reports whether the walk judges one sighting of a commit by its
// message — refuses it, or names one more escape for it — given gov, THIS
// sighting's governing identity: always on the single line, and under
// [[packages]] unless every line has already released that identity. A
// sighting at such an identity is walked only because the union had to
// contain it, and refused there it would name an escape every line has
// already taken; this refusal runs ahead of the partition's drop, so the
// drop is decided here (t-wjbs; DESIGN §4.1). A commit two pulls list is
// judged under each sighting's governing identity — a squash-merged pull's
// inner commit under that pull's merge point, a landed commit under its
// landing site whichever pull lists it — and one sighting judged is enough to
// refuse it: the refusal names the escape of every judged sighting, never one
// at an identity every line released (expand's seen arm: a stacked pull's
// later sighting skipped answers 0 where the line's own walk answers 3).
func (w *walk) judges(gov string) bool {
	return !w.ranges.releasedEverywhere(gov)
}

// fallback reads a commit no merged pull explains — a direct push, a bot's own
// pull, or the API lagging — from its own message, the evidence that is left,
// and an excluded author's from none. A merge commit
// GitHub has not indexed yet is a merge POINT the walk could not resolve, and
// its message never says what it merged — a fact a release decision needs
// (Facts.dropped), not only a warning.
func (w *walk) fallback(raw gitsource.RawCommit, lag bool) {
	if lag && len(raw.Parents) >= 2 {
		w.Report.Warnf("merge commit %.7s is not known to GitHub yet (API lag), so the pull request it may have merged could not be resolved — nothing was counted from it; if the release looks short, re-run it once GitHub has indexed the commit (a commit never pushed is indexed only once it is pushed)", raw.SHA)
		w.facts.Unknown = append(w.facts.Unknown, UnknownCommit{SHA: raw.SHA, Arm: ArmMerge})
		w.facts.dropped = append(w.facts.dropped, fmt.Sprintf("%.7s", raw.SHA))
		return
	}
	if w.excludes(raw) {
		// No message to read: the commit joins the walk under its own sha,
		// and whether the notes show it is their decision. Under the lag it
		// may be the squash of a pull someone else committed to, which no
		// message of its own would say.
		if lag {
			w.Report.Warnf("commit %.7s, an exclude_authors author's, is not known to GitHub yet (API lag), so a pull request it may have merged could not be resolved — nothing was counted from it; if the release looks short, re-run it once GitHub has indexed the commit (a commit never pushed is indexed only once it is pushed)", raw.SHA)
			w.facts.Unknown = append(w.facts.Unknown, UnknownCommit{SHA: raw.SHA, Arm: ArmExcluded})
		}
		if raw.SHA == "" || !w.seen[raw.SHA] {
			if raw.SHA != "" {
				w.seen[raw.SHA] = true
			}
			w.commits = append(w.commits, Commit{Raw: raw, Landed: true})
		}
		return
	}
	if i, refused := w.wedged[raw.SHA]; refused {
		// Refused inside a pull the walk expanded earlier, and now met on
		// the released branch itself: one row, one more escape — the
		// commit is its own base here — and no "counted once" for a
		// commit that was not. No judges gate: a refusal inside a pull is
		// recorded under this sha only as the listed commit's landing site
		// in range (mainFootprint), its governing identity there, so it was
		// judged under this very identity and the gate could never be false.
		w.wedges[i].escapes = append(w.wedges[i].escapes, placeEscape(w.owner, w.repo, 0, "", raw.SHA))
		return
	}
	if raw.SHA != "" && w.seen[raw.SHA] {
		w.Report.Noticef("commit %.7s was already folded in by a merged pull request — counted once", raw.SHA)
		return
	}
	if lag {
		// The lag arm stays SOFT on an unmatched message, unlike the fold:
		// this commit's true content is a pull the API has not indexed, so
		// it is dropped from the fold, warned about and carried in
		// Facts.dropped — release refuses to ACT on it, bump and notes
		// report it, on stderr and in Facts.Unknown (DESIGN §4).
		if row, ok := unclaimed(w.cfg, raw); ok {
			w.Report.Warnf("commit %.7s is not known to GitHub yet (API lag) and its own message cannot be folded (%s) — nothing was counted from it; re-run once GitHub has indexed the commit (a commit never pushed is indexed only once it is pushed)", raw.SHA, row.Detail)
			w.facts.Unknown = append(w.facts.Unknown, UnknownCommit{SHA: raw.SHA, Arm: ArmUnclaimed})
			w.facts.dropped = append(w.facts.dropped, fmt.Sprintf("%.7s", raw.SHA))
			return
		}
		w.Report.Warnf("commit %.7s is not known to GitHub yet (API lag) — reading its own message", raw.SHA)
		w.facts.Unknown = append(w.facts.Unknown, UnknownCommit{SHA: raw.SHA, Arm: ArmMessage})
	} else {
		// A direct push GitHub knows is judged HERE, like a pull's inner
		// commit: the fold's remedy (fix the message, add a pattern) is
		// authoring's, and this commit is on the released branch, where
		// the only way out is a base at or past it — the wedge's refusal,
		// with the escape at the commit itself (DESIGN §4).
		m, u := bump.Judge(w.cfg, raw.SHA, raw.Message)
		if u != nil && w.judges(raw.SHA) {
			w.refuse(u.Row, 0, "", raw.SHA)
			return
		}
		if u != nil || !m.Skip {
			// A skip-pattern commit (a local git merge under the presets)
			// is passed over in silence; every other fallback announces
			// that a message, not a pull request, is the evidence.
			w.Report.Warnf("commit %.7s has no merged pull request (a direct push, or the API lagging) — reading its own message", raw.SHA)
		}
	}
	if raw.SHA != "" {
		w.seen[raw.SHA] = true
	}
	// Landed by construction: the fallback reads the walked commit
	// itself, an identity the released branch holds.
	w.commits = append(w.commits, Commit{Raw: raw, Landed: true})
}

// cappedPull is a pull whose listing came back at GitHub's cap, and how many
// commits it listed.
type cappedPull struct{ number, listed int }

// closeCapped answers, once every listing is folded, for each pull whose
// listing sat at GitHub's cap at a merge point every line had released
// (cappedReleased; DESIGN §4.1, "A capped listing at a released merge point
// truncates only over an unrepresented, unreleased commit"). Such a listing
// is a truncation exactly when a commit that stood aside for the pull is
// left both unrepresented and unreleased on some line: the capped listing
// did not return it, the pull did expand, so reconcile names no lost pull,
// and read as whole the release goes out short by that commit in silence.
// The tag that clears it sits at or past that commit on each line whose
// range holds it, never at the merge point, which every line has passed
// (Facts.truncatedAside). A commit that stood aside and every line has
// released — a merge-merged pull's own branch commits under a released merge
// commit, a rebase's copies — is behind every line's tag and is not one of
// these. With none, nothing unreleased is unread: the walk stays complete,
// and a notice replaces the cap warning, whose "may be missing from the
// verdict" would be false.
func (w *walk) closeCapped() {
	for _, c := range w.cappedReleased {
		var unread []string
		for _, sha := range w.aside[c.number] {
			if !w.seen[sha] && len(w.ranges.reach(sha)) > 0 {
				unread = append(unread, sha)
			}
		}
		if len(unread) == 0 {
			w.Report.Noticef("pull request #%d returned %d commits — GitHub truncates this listing at %d, but every line has already released the pull's merge point, so no commit past the cap is unreleased and uncounted: nothing is missing from the verdict", c.number, c.listed, github.PullCommitsCap)
			continue
		}
		w.warnCapped(c.number, c.listed)
		w.facts.truncated = append(w.facts.truncated, c.number)
		w.facts.truncatedAside = append(w.facts.truncatedAside, c.number)
		if w.truncatedAt == nil {
			w.truncatedAt = make(lineBases, len(w.ranges.lines))
		}
		for _, sha := range unread {
			w.truncatedAt.add(sha, w.ranges.reach(sha))
		}
		w.facts.truncatedTags = lineTags(w.ranges.lines, w.truncatedAt)
	}
}

// reconcile closes the walk: the capped listings whose answer waits for the
// close (closeCapped), the covered ledger against the pulls expanded,
// and the resolution counts against each other. A pull the walk saw only from
// the INSIDE — its commits standing aside for a canonical commit that never
// resolved (GitHub not associating the merge point with the pull yet) — is
// WARNED about and deliberately NOT expanded: a listing carries
// nothing about this range, and expanding it was unsound both ways — a
// rebase-merge's pre-rebase SHAs double-count, released work comes back
// (DESIGN §4, "The walk warns and does not expand"). Naming the loss is what
// turns t-7zt7's silence into a visible one.
func (w *walk) reconcile() {
	w.closeCapped()
	for _, number := range w.coveredOrder {
		if w.expanded[number] {
			continue
		}
		w.facts.lostPulls = append(w.facts.lostPulls, number)
		w.Report.Warnf("pull request #%d has commits in %s but nothing in the range resolved to it — GitHub does not associate its merge point with the pull yet; those commits stood aside for that merge point and are NOT counted, so this release is short by whatever #%d changed. The pull's own commit listing is its whole history and cannot say which commits belong to %s, so the walk will not guess — re-run the release once GitHub has caught up with the merge point", number, w.revRange, number, w.revRange)
	}
	if w.visited > 0 && w.unknown == w.visited {
		w.facts.allUnknown = true
		// One unknown SHA is lag; EVERY SHA unknown is what a wrong --repo (or
		// an inherited GITHUB_REPOSITORY in a fork / reusable-workflow
		// context) looks like. Still a soft fallback — but named, so the
		// misconfiguration is findable in the log.
		w.Report.Warnf("all %d commit(s) in %s were unknown to %s/%s — unless they were pushed moments ago, check that --repo/$GITHUB_REPOSITORY names the repository this checkout belongs to", w.visited, w.revRange, w.owner, w.repo)
	}
}

// mainFootprint answers, for each commit in a merged pull's API listing,
// which commit on the RELEASED branch it landed as — "" when it landed under
// no identity of its own. It is what lets the walk's range govern a listing
// that knows nothing about it (DESIGN §4, "A pull's listing is governed by the
// walk's range, not by the pull"; t-8xsb). Two questions, of local git alone,
// in this order because the first is a fact and the second an inference the
// first narrows:
//
//  1. Did the listed commit land under its OWN sha — held by this repository
//     and an ancestor of tip? The walk asks of HEAD, not of the merge commit:
//     a commit that reached the branch by another route is just as released,
//     and a change that landed twice keeps the landing git states (t-nsww).
//     The read-back asks of the released pull's own merge point: what that
//     pull landed is what sits at or under it, and a sha the range holds
//     through a later merge is not its landing (readBackPull).
//  2. Does whatever is LEFT align against the first-parent run ending at the
//     merge point, the run a rebase would have written? Verified message by
//     message and abandoned WHOLE unless every entry matches — half a mapping
//     is worse than none — and reaching past the run to the commit a dropped
//     replay was redundant with.
//
// Step 2 runs over what step 1 did not place, not only when it placed
// nothing (a listing can be MIXED), and a merge commit leaves the window on
// its parent count (a rebase never replays it) — both measured against the
// real API (DESIGN §4, "The order of those two questions matters"; t-7h15). A
// squash fails to align and the pull alone governs it, quietly: without the
// merge method a squash and an unaligned rebase are one shape, and squash is
// the fleet's norm — unless another pull landed the commit (placeStacked).
func (w Walker) mainFootprint(ctx context.Context, canonical string, listing []gitsource.RawCommit, tip string) ([]string, error) {
	landed := make([]string, len(listing))
	shas := make([]string, 0, len(listing))
	for _, r := range listing {
		if r.SHA != "" {
			shas = append(shas, r.SHA)
		}
	}
	// One call to drop everything this repository does not hold — which is most
	// of the listing for the squash and rebase shapes, so the per-sha ancestry
	// test below runs only where it can answer yes.
	have, err := w.Git.Have(ctx, shas)
	if err != nil {
		return nil, err
	}
	for i, r := range listing {
		if r.SHA != "" && have[r.SHA] {
			on, aerr := w.Git.IsAncestor(ctx, r.SHA, tip)
			if aerr != nil {
				return nil, aerr
			}
			if on {
				landed[i] = r.SHA
			}
		}
	}
	if err := w.alignRewritten(ctx, canonical, listing, landed); err != nil {
		return nil, err
	}
	return landed, nil
}

// replayable reports whether a listing entry placed at on is a position a
// rebase could still account for: not placed, and not a merge commit, which a
// rebase never replays (measured — alignRewritten). The alignment's window is
// exactly these, and so is what the read-back can be asked for on a squash's
// behalf (placeStacked); one predicate, so the two cannot drift apart.
func replayable(r gitsource.RawCommit, on string) bool {
	return on == "" && len(r.Parents) < 2
}

// alignRewritten is mainFootprint's second question, asked of whatever landed
// does not place yet, and it fills landed in only when every entry aligns.
func (w Walker) alignRewritten(ctx context.Context, canonical string, listing []gitsource.RawCommit, landed []string) error {
	// window is the listing positions a rebase could still account for, in listing
	// order: everything not placed, minus the entries a rebase never replays. Its
	// LENGTH is what makes the alignment checkable, so an entry that cannot have a
	// landing site has to leave — one that stays shifts every position after it and
	// the whole mapping is thrown away. A merge commit is never replayed by a rebase
	// (measured — see above), so it has no landing site to find and no position to
	// hold.
	window := make([]int, 0, len(listing))
	for i, r := range listing {
		if replayable(r, landed[i]) {
			window = append(window, i)
		}
	}
	// Nothing left to place — the whole merge-button shape, or an empty listing
	// — is one question, so one guard. The walk's canonical comes from its own
	// log, where falling through would only spend a `git log -n 0`;
	// TestMainFootprintEmptyListingAsksGitNothing hands in a canonical the
	// checkout lacks, where it is an exit-4 git error.
	if len(window) == 0 {
		return nil
	}
	mains, err := w.Git.FirstParentLog(ctx, canonical, len(window))
	if err != nil {
		return err
	}
	if len(mains) != len(window) {
		return nil
	}
	for k, i := range window {
		if strings.TrimSpace(mains[k].Message) != strings.TrimSpace(listing[i].Message) {
			return nil
		}
	}
	for k, i := range window {
		landed[i] = mains[k].SHA
	}
	return nil
}

// placeStacked places what another pull landed: a stacked pull lists its base
// pull's commits, and GitHub goes on listing them after the base merges and
// the stacked pull is retargeted, so without this a commit the base released
// folds again as the pull's own (t-ypxb; DESIGN §4, "A stacked pull lists
// what its base landed"). The read-back is asked when the listing has an
// entry another pull's landing can still account for (open): what the
// footprint left that a rebase could have replayed — a squash put it on no
// branch — and what sits in the range under its own sha, which a merge
// commit's second parent brings in whatever an earlier squash or rebase of
// the same commit released. A commit a rebase replayed is the stacked pull's
// own, a rebase drops what its base put upstream, and a listing whose only
// leftover is a merge commit asks nothing: a rebase never replays one, so
// the footprint leaving it is no sign of another pull's landing, and asking
// would price every pull that merged its base in. A read-back could place
// such a merge commit when the base pull listed it too, so unasked it folds
// as this pull's own — a skip under the presets' `^Merge `, a re-count under
// a message a pattern claims, a refusal under one none does. Once asked, the
// answer is taken for every entry the footprint did not place, a merge
// commit included (yields): the squash landed the merge commit's content as
// it landed the rest, and it is the alignment, not the landing, that a merge
// commit has no position in.
//
// The identity is the listed sha, the one seen already judges a stacked
// duplicate by. A message would be a second rule, and it cannot hold: the
// subject of a squash of two or more commits besides merge commits is the
// pull's title, its body the text GitHub drops unless
// squash_merge_commit_message says otherwise (DESIGN §1), and a new commit
// repeating a released message would be dropped with it. What is left aligns
// once what another pull landed is out of the way: a stacked rebase replays
// only its own commits, so they are the run ending at the merge point even when
// another pull landed under them.
func (w *walk) placeStacked(ctx context.Context, number int, canonical string, listing []gitsource.RawCommit, landed []string) error {
	open := false
	for i, r := range listing {
		open = open || w.open(r, landed[i])
	}
	if !open {
		return nil
	}
	if err := w.readBack(ctx, number, listing); err != nil {
		return err
	}
	placed := false
	for i, r := range listing {
		if on := w.landedElsewhere(r.SHA, number); w.yields(r, landed[i]) && on != "" && on != landed[i] {
			landed[i], placed = on, true
		}
	}
	if !placed {
		return nil
	}
	return w.alignRewritten(ctx, canonical, listing, landed)
}

// open reports whether a listing entry the footprint placed at on is a
// question for the read-back: the entry is replayable, or it sits in the
// range under its own sha. A rebase's replay and a landing outside the range
// are the footprint's whole answer, and a merge commit alone is no question
// (TestSinceTagLeftoverMergeCommitReadsNothingBack).
func (w *walk) open(r gitsource.RawCommit, on string) bool {
	return replayable(r, on) || w.ownInRange(r, on)
}

// yields reports whether the footprint's placement of a listing entry at on
// gives way to a landing another pull made: every entry the footprint left,
// merge commit or not, and one it placed in the range under its own sha. It
// is open without the alignment's merge-commit exclusion, which is a fact
// about what a rebase replays, not about what a squash landed
// (TestSinceTagReadBackDropsAMergeCommitTheBaseListed).
func (w *walk) yields(r gitsource.RawCommit, on string) bool {
	return on == "" || w.ownInRange(r, on)
}

// ownInRange reports whether the footprint placed a listing entry in the
// range under its own sha — a merge-merged stack's second parent — the one
// placement the first question makes that another pull's landing overrides.
// Placed under its own sha outside the range, the entry is released work the
// range drops on its own, and asking about it would price every merge-merged
// pull's listing by the history behind the base
// (TestSinceTagLandingOutsideTheRangeAsksNothing).
func (w *walk) ownInRange(r gitsource.RawCommit, on string) bool {
	return on == r.SHA && w.inRange[on]
}

// landing is one entry of landings: the commit a listed sha landed as, and the
// pull that landed it.
type landing struct {
	on   string
	pull int
}

// land records where a listed sha landed, under the first pull that landed it:
// the walk runs oldest first and the read-back reads its window oldest first,
// so the first answer is the pull that put the content on the released branch,
// and a later pull listing the same sha changes nothing.
func (w *walk) land(sha, on string, pull int) {
	if _, landed := w.landings[sha]; !landed && sha != "" {
		w.landings[sha] = landing{on: on, pull: pull}
	}
}

// landedElsewhere is the third question for one sha pull number lists: the
// commit ANOTHER pull landed it as, "" when no pull has or this pull itself
// did. A pull is never another pull to itself — read by number once merged,
// its own merge point sits in its window and the read-back resolves it back
// to the pull being read, whoever authored that merge point and whether or
// not a walk would expand the pull; and a pull stacked on it and merged after
// it lists the same shas, which the oldest-first read-back has already
// recorded under this pull (TestPullSideReadsAMergedPullAsItsOwn,
// TestPullSideReadsAnExcludedAuthorsOwnPullAsItsOwn).
func (w *walk) landedElsewhere(sha string, number int) string {
	if l, ok := w.landings[sha]; ok && l.pull != number {
		return l.on
	}
	return ""
}

// readBack records in landings what the pulls between this listing's fork and
// readBackTop list, on behalf of pull number: for the walk the base, because
// the pulls the range holds are expanded by the walk itself and a commit
// descending the base cannot be in the listing, so a fork in range costs
// nothing, a fork at the base two git calls and no request, and the
// whole-history arm has no base to read behind; for a pull read by number
// HEAD, the one window it has. The listing's own shas are never asked about:
// a checkout standing on the pull's branch holds them in the window, and an
// open pull's commit names no merged pull. Every other commit of the window
// is asked about, an excluded author's included (resolve), and counts
// against the cap, which bounds what GitHub would be asked: past readBackCap
// nothing is read back and one warning says what the listing read whole
// risks. A commit two fork windows hold is one commit, asked about and
// counted once (TestPullSideCapCountsTheUnionOfItsForkWindows).
//
// Asked of the two questions every walk rests on, a merge point's merged pull
// and that pull's listing. Never of GET commits/{listed sha}/pulls, the one
// request that names the pull directly: for a sha no default branch holds it
// answers an open pull that carries the sha INSTEAD of the merged one that
// landed it (measured 2026-11-04 on a since-deleted harness: the pull that
// landed it merged, a pull stacked on it open).
func (w *walk) readBack(ctx context.Context, number int, listing []gitsource.RawCommit) error {
	if w.readBackTop == "" {
		return nil
	}
	forks := forkPoints(listing, w.inRange)
	have, err := w.Git.Have(ctx, forks)
	if err != nil {
		return err
	}
	skip := make(map[string]bool, len(listing))
	for _, r := range listing {
		skip[r.SHA] = true
	}
	var missed []gitsource.RawCommit
	for _, fork := range forks {
		if !have[fork] {
			continue
		}
		window, err := w.Git.Log(ctx, fork+".."+w.readBackTop)
		if err != nil {
			return err
		}
		for _, raw := range window {
			if skip[raw.SHA] {
				continue
			}
			skip[raw.SHA] = true
			missed = append(missed, raw)
		}
	}
	if w.readBackCap > 0 && len(missed) > w.readBackCap {
		w.Report.Warnf("pull request #%d forked %d commits behind %s — reading back which of them another pull request landed would ask GitHub about each (the cap is %d), so the listing is read whole: a commit another pull request already landed on the released branch may be counted as this pull's own. A pull still open narrows the window by rebasing its branch onto the released branch; a merged pull's window only grows", number, len(missed), w.readBackTop, w.readBackCap)
		return nil
	}
	ask := make([]string, 0, len(missed))
	for _, raw := range missed {
		if !w.readBackDone[raw.SHA] {
			ask = append(ask, raw.SHA)
		}
	}
	w.Pulls.Expect(w.owner, w.repo, ask)
	for _, raw := range missed {
		if err := w.readBackPull(ctx, raw); err != nil {
			return err
		}
	}
	return nil
}

// readBackPull records what the pull raw is the merge point of landed
// (landListing), whether or not a walk over raw would expand it. A sha
// GitHub does not know names no pull, and is no shortfall: what it could have
// released is at worst counted again, the answer a listing with no landing
// site always gets. A listing GitHub capped is read as far as the cap, and
// the warning names what the cap risks here: a sha past it is matched by
// nothing and may count again, where the walk's own cap warning speaks of a
// verdict this pull is not in.
func (w *walk) readBackPull(ctx context.Context, raw gitsource.RawCommit) error {
	if w.readBackDone[raw.SHA] {
		return nil
	}
	w.readBackDone[raw.SHA] = true
	m, _, _, err := w.resolve(ctx, raw, nil)
	if err != nil || m == nil {
		return err
	}
	if m.capped {
		w.Report.Warnf("pull request #%d, read back for what it landed on the released branch, returned %d commits — GitHub truncates this listing at %d, so a commit past the cap cannot be matched and a later pull listing it may count it again", m.number, len(m.listing), github.PullCommitsCap)
	}
	return w.landListing(ctx, m, raw.SHA)
}

// landListing records what a pull the walk does not fold landed at
// mergePoint — one behind the base, or an excluded author's own in the range:
// each listed sha as the commit the footprint places it at against that merge
// point, and the merge point itself for what the footprint leaves, a squash's
// one commit on the branch.
func (w *walk) landListing(ctx context.Context, m *merged, mergePoint string) error {
	landed, err := w.mainFootprint(ctx, mergePoint, m.listing, mergePoint)
	if err != nil {
		return err
	}
	for i, r := range m.listing {
		if landed[i] == "" {
			landed[i] = mergePoint
		}
		w.land(r.SHA, landed[i], m.number)
	}
	return nil
}

// readsBackTo reports whether a base at one of wd's escapes clears this
// listing's sighting of the refused commit on its own: the read-back of the
// walk that starts there reaches that escape from one of the listing's forks,
// so the pull behind the base lands the commit and nothing judges it here.
// Every parent no listed commit accounts for is a fork, in range or not: a
// tag at the escape puts it behind the base.
func (w *walk) readsBackTo(ctx context.Context, listing []gitsource.RawCommit, wd wedge) (bool, error) {
	forks := forkPoints(listing, nil)
	have, err := w.Git.Have(ctx, forks)
	if err != nil {
		return false, err
	}
	for _, fork := range forks {
		if !have[fork] {
			continue
		}
		for _, e := range wd.escapes {
			if e.base == fork {
				continue
			}
			below, err := w.Git.IsAncestor(ctx, fork, e.base)
			if err != nil {
				return false, err
			}
			if below {
				return true, nil
			}
		}
	}
	return false, nil
}

// forkPoints is where a listing left the branch it forked from: the parents no
// listed commit accounts for, less those in range (every one, over nil).
func forkPoints(listing []gitsource.RawCommit, inRange map[string]bool) []string {
	listed := make(map[string]bool, len(listing))
	for _, r := range listing {
		listed[r.SHA] = true
	}
	var forks []string
	for _, r := range listing {
		for _, p := range r.Parents {
			if !listed[p] && !inRange[p] && !slices.Contains(forks, p) {
				forks = append(forks, p)
			}
		}
	}
	return forks
}

// mergedPullFor resolves a merge point to the pull that merged it: a commit
// can be ASSOCIATED with many pulls (a revert, a mention), so the match is
// MergeCommitSHA == sha and actually merged — never list order — and one
// equality serves every merge style (DESIGN §4). covering is the other side
// of that equality, by NUMBER: every merged pull that carries this commit
// while some OTHER sha in range represents it, so the walk can tell at the
// end whether that sha ever resolved (a bare bool lost whole pulls, t-7zt7).
// Both can be non-empty at once. inRange gates covering: a pull merged into
// another base branch is no claim about this release (DESIGN §4, "Covered is
// deliberately gated").
func (w Walker) mergedPullFor(ctx context.Context, owner, repo, sha string, inRange map[string]bool) (number int, found bool, covering []int, err error) {
	pulls, err := w.Pulls.CommitPulls(ctx, owner, repo, sha)
	if err != nil {
		return 0, false, nil, err
	}
	for _, p := range pulls {
		if p.MergedAt == "" {
			continue
		}
		if p.MergeCommitSHA == sha {
			if !found {
				// First match wins: list order is GitHub's, and the loop running
				// on for covering pulls must not change which pull claims sha.
				number, found = p.Number, true
			}
			continue
		}
		if inRange[p.MergeCommitSHA] {
			covering = append(covering, p.Number)
		}
	}
	return number, found, covering, nil
}

// PullRawCommits is a pull's listing as GitHub returns it, converted to the
// raw shape and with the truncation warning said, NOT yet parsed: bump, notes
// and preview read a pull by number through it (OpenPull). The walk reads its
// own listings through resolve and filters them against its walk-wide SHA set
// before anything parses them (a pull squash-merged into a topic branch
// leaves its own squash subject inside the listing of the pull that landed
// the branch, and parsing it there wedged the release — t-7zt7).
func (w Walker) PullRawCommits(ctx context.Context, owner, repo string, number int) ([]gitsource.RawCommit, error) {
	local, capped, err := w.pullListing(ctx, owner, repo, number)
	if err != nil {
		return nil, err
	}
	if capped {
		w.warnCapped(number, len(local))
	}
	return local, nil
}

// warnCapped says a listing a verdict is computed from sits at GitHub's cap.
// No silent caps: a missing commit could carry the deciding sigil.
func (w Walker) warnCapped(number, listed int) {
	w.Report.Warnf("pull request #%d returned %d commits — GitHub truncates this listing at %d, so some commits (and their sigils) may be missing from the verdict", number, listed, github.PullCommitsCap)
}

// pullListing is PullRawCommits without the warning, and whether the listing
// sits at GitHub's cap: each reader words the cap's risk itself — a verdict's
// own listing (warnCapped), or a pull read back that is in no verdict
// (readBackPull).
func (w Walker) pullListing(ctx context.Context, owner, repo string, number int) ([]gitsource.RawCommit, bool, error) {
	raws, err := w.Pulls.PullCommits(ctx, owner, repo, number)
	if err != nil {
		return nil, false, err
	}
	local := make([]gitsource.RawCommit, len(raws))
	for i, r := range raws {
		local[i] = gitsource.RawCommit(r)
	}
	return local, len(raws) >= github.PullCommitsCap, nil
}
