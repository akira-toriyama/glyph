// Package walk is the release-time walk of DESIGN §4 and §4.1: the range
// past a tag, resolved out of the tags HEAD's history holds; the expansion
// of every merge point in it into the pull request's own commits, governed
// by where each listed commit landed on the released branch; the facts the
// walk records about what it could not read; and, under [[packages]], which
// lines each walked commit joins.
//
// It reaches outside itself through the three ports it declares — Git,
// Pulls, Reporter — and names no directory, flag or stream of its own: the
// --since-tag value arrives as the string CheckTag accepted, and every
// warning and notice goes to the Reporter, so DESIGN §5's stream order is
// the caller's to keep. It holds no copy of what the packages below decide:
// a message's meaning (internal/config's pattern match), the lattice and the
// fold (internal/bump), which package a diff moves (internal/attribution).
// The data it hands around is theirs too — gitsource.RawCommit for a commit
// as git or GitHub reports it, github's PullRef and Commit on the Pulls port.
package walk

import (
	"context"

	"github.com/akira-toriyama/glyph/v8/internal/bump"
	"github.com/akira-toriyama/glyph/v8/internal/config"
	"github.com/akira-toriyama/glyph/v8/internal/github"
	"github.com/akira-toriyama/glyph/v8/internal/gitsource"
	"github.com/akira-toriyama/glyph/v8/internal/notes"
)

// Git is the checkout the walk reads: the eleven questions it asks local git,
// each a gitsource.Checkout method bound to one directory. Every verdict
// command runs inside a checkout of the repository being released (DESIGN
// §4), and this is that checkout. The one error the walk classifies rather
// than hands down is the shallow boundary DiffTreeFiles and FirstChange
// answer, read through gitsource.IsShallowBoundary — an answer only
// gitsource's own error type gives, so another implementation cannot signal
// a boundary; every other error is the API class as the walk received it.
type Git interface {
	Log(ctx context.Context, revRange string) ([]gitsource.RawCommit, error)
	IsShallow(ctx context.Context) (bool, error)
	FirstChange(ctx context.Context, rev string, pathspec []string) (sha string, parents int, err error)
	Tags(ctx context.Context) ([]string, error)
	MergedTags(ctx context.Context, rev string) ([]string, error)
	IsTag(ctx context.Context, name string) (bool, error)
	Resolve(ctx context.Context, rev string) (gitsource.Named, error)
	Have(ctx context.Context, shas []string) (map[string]bool, error)
	IsAncestor(ctx context.Context, sha, rev string) (bool, error)
	FirstParentLog(ctx context.Context, rev string, n int) ([]gitsource.RawCommit, error)
	DiffTreeFiles(ctx context.Context, sha string) ([]string, error)
	MergeBase(ctx context.Context, revs []string) (string, error)
}

// Pulls is GitHub as the walk asks it: which merged pull a merge point
// belongs to, a pull's own commits, and the files of a commit no branch
// holds. *github.ReadAhead is the one implementation that ships, and the one
// that can say "GitHub does not know this sha": the walk's lag fallback and
// its unread file listing branch on github.IsCommitUnknown, which only
// github's own error type satisfies, so an implementation answered from
// memory (the tests' fakePulls) reaches neither arm. Every other error is
// handed down as received.
//
// Expect is the walk saying which commits it will ask CommitPulls about next,
// in order: its range before the first visit (walkSince), and each window it
// reads back (readBack). It asks nothing and changes no answer — the walk
// still asks every question, one at a time, and reads the error of each where
// it asks (Outranks) — so an implementation may ignore it. The one that ships
// fetches the announced answers many per request (DESIGN §4, "The walk reads
// ahead").
type Pulls interface {
	Expect(owner, repo string, shas []string)
	CommitPulls(ctx context.Context, owner, repo, sha string) ([]github.PullRef, error)
	PullCommits(ctx context.Context, owner, repo string, number int) ([]github.Commit, error)
	CommitFiles(ctx context.Context, owner, repo, sha string) (files []string, capped bool, err error)
}

// Reporter is where the walk says what it saw and could not read, in the
// order it saw it: Warnf is a ::warning::, Noticef a ::notice:: (DESIGN §5's
// stream contract, kept by the caller).
type Reporter interface {
	Warnf(format string, a ...any)
	Noticef(format string, a ...any)
}

// Walker is the walk's reader: what it reads git and GitHub through, and
// where it reports. Pulls is nil for a walk that resolves nothing over the
// API (Pending), which never reaches it.
type Walker struct {
	Git    Git
	Pulls  Pulls
	Report Reporter
}

// Result is the shape bump, notes, release and preview's pending side read
// their commits in — from Since for the walk, from Pending for the sources
// that are no walk: every walked commit unreleased on at least one line (All,
// walk order — the union fold's input, and the single line's), whatever line
// it joins or none; the walk's Facts; the revision range walked (Source); and
// the per-line partition, each line carrying its own step base — exactly one
// entry, holding All, when no packages are declared.
type Result struct {
	All    []Commit
	Facts  Facts
	Source string
	Lines  []LineWalk
}

// Scope narrows the walk to the lines a caller actually asked about, and
// names the escape hatch that caller can offer. Attribution still runs over
// EVERY declared line — a nested package must keep taking its files out of
// its parent — so the scope decides the RANGE only.
//
// preview is its one user: its pending side is asked per touched line
// (DESIGN §4.1, "Preview's pending side is one walk over the touched lines'
// range alone", holds why an untouched line must not set the range).
type Scope struct {
	Only   []config.Package // nil: every declared line
	Escape Escape           // nil: the --since-tag sentence
}

// Escape composes a caller's way out of the whole-history refusal past the
// cap, from what the refusal offered each untagged line: baselines are the
// baseline tags it told the operator to cut, unbaselined the first-release
// shapes (<prefix>vX.Y.Z, <prefix>vN.0.0 on a locked line) of the lines no
// baseline can be named for — a first change that is the root commit, or
// lies at or past a shallow boundary, or no commit at all. A caller with no
// --since-tag has one way out per line and must name it in the case it fires
// in: "cut the tag named above" over an empty baselines dangled (preview,
// measured 2026-11-08 on a root-declared line past the cap). The sentence
// is appended after the refusal's own remedy. "" is read as no escape at
// all and gets the --since-tag sentence, as a nil Escape does
// (wholeHistory), so a caller without that flag returns a way out in every
// case it is called with.
type Escape func(baselines, unbaselined []string) string

// Since is the release walk: the lines tagFlag names and the ONE range over
// them (resolveLinesScoped), each line's own range (readLineRanges), the walk
// itself (walkSince) and the partition (partitionLines), whose refusals are
// the walk's (attributionWedge). The walk's own refusals, the grammar's at
// each sighting, do not stop it before the partition: both stages go out in
// one refusal, the walk's rows then attribution's, each in walk order
// (walkRefusal), so the escapes it names clear the range in one step (DESIGN
// §4.1, rule 3). tagFlag is a value CheckTag accepted; owner and repo name
// the repository Pulls is asked about; a nil scope walks every declared line.
func (w Walker) Since(ctx context.Context, cfg *config.Config, tagFlag, owner, repo string, scope *Scope) (Result, error) {
	lines, revRange, err := w.resolveLinesScoped(ctx, cfg, tagFlag, scope)
	if err != nil {
		return Result{}, err
	}
	ranges, err := w.readLineRanges(ctx, cfg, lines)
	if err != nil {
		return Result{}, err
	}
	commits, facts, wk, err := w.walkSince(ctx, cfg, owner, repo, revRange, ranges)
	if err != nil {
		return Result{}, err
	}
	wedged := len(wk.wedges) > 0
	lws, all, refused, err := w.partitionLines(ctx, cfg, owner, repo, commits, &facts, ranges, wedged)
	if err != nil {
		return Result{}, err
	}
	if wedged {
		return Result{}, wk.walkRefusal(refused)
	}
	if len(refused) > 0 {
		return Result{}, attributionWedge(refused, owner, repo, lines)
	}
	return Result{All: all, Facts: facts, Source: revRange, Lines: lws}, nil
}

// Pending partitions commits read outside the walk — a --range fold, a
// pull's listing — over PendingLines. Facts are empty (nothing was resolved
// over the API) and Pulls is never asked, which is why the commits must be
// landed identities the checkout holds (walkedFiles), as a local range's
// are, and why a pull's listing reaches it only on the bare line, where
// partitionLines is the identity and no file is read. It is the one place
// such a source refuses, on both shapes: every message the pattern file
// refuses and, under packages, every commit attribution refuses, in the
// order the commits come, in one refusal worded for a range the caller may
// still rewrite (rangeRefusal) — where the walk refuses the grammar at each
// sighting, before attribution runs, so its one refusal holds the walk's rows
// ahead of attribution's (walkRefusal; DESIGN §4.1, rule 3).
func (w Walker) Pending(ctx context.Context, cfg *config.Config, commits []Commit, source string) (Result, error) {
	facts := Facts{Pulls: []PullExpansion{}}
	ranges, err := w.readLineRanges(ctx, cfg, PendingLines(cfg, source))
	if err != nil {
		return Result{}, err
	}
	lws, all, refused, err := w.partitionLines(ctx, cfg, "", "", commits, &facts, ranges, false)
	if err != nil {
		return Result{}, err
	}
	if len(refused) > 0 {
		return Result{}, rangeRefusal(refused)
	}
	return Result{All: all, Facts: facts, Source: source, Lines: lws}, nil
}

// Commit is one folded commit plus the provenance only the walk knows: the
// merged pull it was expanded from (0 on the fallback path) and whether its
// SHA is a *landed* identity (glossary) — a commit the released branch holds.
// The two downstream consumers read different halves: the fold reads the
// bare gitsource.RawCommit (BumpCommits), the notes read the citation
// (NoteCommits) — the pull beside the sha, and the pull ALONE for a
// footprint-less commit, whose listed sha exists on no branch (t-xxhj).
type Commit struct {
	Raw    gitsource.RawCommit
	Pull   int
	Landed bool
	// mergePoint is the on-branch commit the pull was resolved from — GitHub's
	// merge_commit_sha — "" on the fallback path. With packages declared it
	// is the identity the lines' ranges judge a footprint-less commit by
	// (governing): a squash-merged pull's inner commit is unreleased on a
	// line exactly when its merge point is.
	mergePoint string
}

// governing is the on-branch commit the walk range judges a walked commit by:
// its own sha when it landed on the released branch, else the merge point of
// the pull it was expanded from (DESIGN §4.1: a listed commit joins a line
// only when its governing commit is unreleased there).
func (c Commit) governing() string {
	if c.Landed || c.mergePoint == "" {
		return c.Raw.SHA
	}
	return c.mergePoint
}

// BumpCommits strips the provenance for the fold: bump.Fold reads commits,
// not citations.
func BumpCommits(ws []Commit) []bump.Commit {
	out := make([]bump.Commit, 0, len(ws))
	for _, w := range ws {
		out = append(out, bump.Commit{SHA: w.Raw.SHA, Author: w.Raw.Author, Message: w.Raw.Message})
	}
	return out
}

// NoteCommits hands the fold to the notes with its citation: the pull number
// beside every expanded commit, and the SHA blanked for a commit that landed
// under no identity of its own — the squash arm, the one arm whose listed
// shas no branch holds. Blanked HERE, where DESIGN §4's arms are a known
// fact, because internal/notes renders what it is given and holds no arm
// knowledge.
//
// Login is carried through as the API reported it and from nowhere else: the
// `author.login` GitHub attached to a listed commit, "" for a commit git
// alone described (the fallback arm, --range) or one GitHub mapped to no
// account. Nothing in the commit itself is read for a login — the author
// name is free text, and so is the author address, a GitHub noreply one
// included: `<id>+<login>@users.noreply.github.com` is typed by whoever
// configured git, and GitHub attributes the commit by the id, not the login
// it carries (DESIGN §3, t-39fy, t-ayhq).
func NoteCommits(ws []Commit) []notes.Commit {
	out := make([]notes.Commit, 0, len(ws))
	for _, w := range ws {
		sha := w.Raw.SHA
		if w.Pull > 0 && !w.Landed {
			sha = ""
		}
		out = append(out, notes.Commit{SHA: sha, Pull: w.Pull, Author: w.Raw.Author, Login: w.Raw.Login, Message: w.Raw.Message, Recorded: w.Raw.Recorded})
	}
	return out
}
