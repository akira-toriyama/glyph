package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/akira-toriyama/glyph/v8/internal/bump"
	"github.com/akira-toriyama/glyph/v8/internal/cleanup"
	"github.com/akira-toriyama/glyph/v8/internal/config"
	"github.com/akira-toriyama/glyph/v8/internal/core"
	"github.com/akira-toriyama/glyph/v8/internal/github"
	"github.com/akira-toriyama/glyph/v8/internal/gitsource"
	"github.com/akira-toriyama/glyph/v8/internal/hook"
	"github.com/akira-toriyama/glyph/v8/internal/walk"
	"github.com/spf13/cobra"
)

// lintMode is which of lint's input modes was given. The zero value is none
// given, which lintRun refuses.
type lintMode int

const (
	lintByRange lintMode = iota + 1
	lintByPull
	lintByStdin
	lintByMessage
)

// lintOptions is what one lint run was asked, snapshotted at RunE: which of
// the four input modes was given — at least one (cobra-enforced) and at most
// one selecting (checkExclusive) — and the values the modes read; repo rides
// alongside --pr the way --repo rides alongside bump's. Nothing below RunE
// reads a flag — lintRun is a function of these alone
// (TestLintRunsFromOptionsWithoutCobra).
type lintOptions struct {
	mode    lintMode
	rng     string
	pull    int
	repo    string
	message string
}

func newLintCmd() *cobra.Command {
	var o lintOptions
	// --stdin's value is judged at RunE alone (--stdin=false selects no
	// mode, and is refused there when it is the only mode flag given); below
	// it the mode carries all there is to know.
	var stdin bool
	stdinTyped := &typedBool{}
	cmd := &cobra.Command{
		Use:   "lint",
		Short: "Lint commit messages against the repository's glyph.toml patterns",
		Long: "lint checks commit messages against the repository's own glyph.toml: a\n" +
			"message must match one of the file's patterns and yield a version sigil\n" +
			"(= none / ~ patch / ^ minor / ! major / % promote) — or be claimed by a skip\n" +
			"pattern.\n" +
			"--range lints every commit on its way into main (exclude_authors are\n" +
			"skipped, and so is anything a skip pattern claims — merge commits under the\n" +
			"shipped presets). --pr lints a pull request's TITLE over the API: with two\n" +
			"or more commits besides merge commits, a squash merge (COMMIT_OR_PR_TITLE)\n" +
			"records the title as the landed commit's subject; with exactly one it lands\n" +
			"that commit's own subject, which --range judges, so --pr gives the title no\n" +
			"verdict and says so in a notice; with none the title is judged too, and so it\n" +
			"is at any count once the listing returns 250 commits, where GitHub truncates\n" +
			"it and the count is no longer known. A title may carry ? where its sigil\n" +
			"goes: --pr then judges it with the highest sigil among the pull's commits in\n" +
			"the ?'s place (the sigil `preview --pr --json` computes for a caller to write)\n" +
			"and says which in a notice, and it is a violation when that sigil cannot be\n" +
			"computed — a commit is refused, none yields a sigil, or the listing is\n" +
			"truncated.\n" +
			"--message and --stdin lint one message at authoring\n" +
			"time — the commit-msg hook path — where a message an unlandable pattern\n" +
			"claims passes with its reason as a warning (the shipped presets claim git's\n" +
			"fixup! and squash! subjects, and an amend! whose body their grammar reads);\n" +
			"every other mode refuses it, because it may be written but must not land.\n" +
			"Violations exit 3 with a structured stderr envelope; a clean run is silent,\n" +
			"EXCEPT where it warns and still exits 0: a --range which judged\n" +
			"no commit at all says so (`0` means \"everything I checked conforms\",\n" +
			"which is vacuous when nothing was checked), a --range in a shallow clone\n" +
			"says it could judge only the commits the clone holds (and, with packages\n" +
			"declared, names the commit whose attribution it could not check), a\n" +
			"pattern carrying a warn annotates every commit it claims, an unlandable\n" +
			"message at authoring time says the later gates will refuse it, and\n" +
			"--stdin — the commit-msg hook's mode — says so when commit.cleanup names\n" +
			"a mode git does not know or the installed hook was written by glyph and no\n" +
			"longer matches this binary's, and when it skips the message because the\n" +
			"author git exports to the hook (GIT_AUTHOR_NAME; git merge exports none)\n" +
			"is in exclude_authors, as --range skips that author's commits.\n" +
			"Every mode also warns, on a clean and on a refused message alike, when it\n" +
			"carries one of\n" +
			"  " + strings.Join(skipInstructions, "  ") + "\n" +
			"because GitHub then starts no push or pull_request workflow for the commit,\n" +
			"even where the message only quotes the string.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkNamingFlags(cmd, [][3]string{
				{"repo", "repository", repoHint},
			}); err != nil {
				return err
			}
			// The group is judged on what SELECTS (checkExclusive): a valued
			// flag that was given, --stdin when true. cobra's grouping judges
			// on Changed and called `--stdin=false --message=…` a conflict in
			// which both "were all set" — a false statement in the envelope
			// other repositories parse (t-0b93); here --stdin=false selects
			// nothing, as hook install's --print=false does.
			if err := checkExclusive(cmd, "range", "pr", "message", "stdin"); err != nil {
				return err
			}
			// Every valued arm asks whether its flag was GIVEN — the question
			// MarkFlagsOneRequired answers — and --stdin, asked LAST, is the
			// one arm that reads a value: a --stdin=false that satisfied the
			// group alone selected no mode. So the group check and the dispatch
			// cannot disagree: every flag that satisfies the group reaches an
			// arm. The invocation is judged before the environment: every arm
			// validates its own input shape FIRST and loads glyph.toml after,
			// so `--stdin=false` in a directory with no config is still
			// answered as the usage error it is, never as "not initialized".
			switch {
			case cmd.Flags().Changed("range"):
				o.mode = lintByRange
			case cmd.Flags().Changed("pr"):
				o.mode = lintByPull
			case cmd.Flags().Changed("message"):
				// An empty --message is the caller naming no message, which is
				// usage — not a message that violates the convention.
				if err := checkGivenEmpty(cmd, "message", "message",
					"name the message to lint (--message='<subject>'), or read one from the commit-msg hook with --stdin"); err != nil {
					return err
				}
				o.mode = lintByMessage
			case cmd.Flags().Changed("stdin"):
				if !stdin {
					return core.Usagef("--stdin=%s selects no input mode — --stdin IS the mode, so drop it and give --range, --pr or --message instead", stdinTyped.typed)
				}
				o.mode = lintByStdin
			}
			// --repo feeds the one API-backed mode. Combined with a local mode
			// it would be silently ignored, and glyph does not ignore input
			// silently — the grammar markInputSourceFlags gives bump and notes,
			// judged here against the mode selected rather than the flags
			// mentioned, for --stdin=false's sake.
			if cmd.Flags().Changed("repo") && o.mode != lintByPull {
				return core.Usagef("--repo rides only with --pr, the one mode that reads the API — drop it, or lint a pull request's title with --pr N")
			}
			return lintRun(cmd.Context(), o)
		},
	}
	cmd.Flags().StringVar(&o.rng, "range", "", "lint every commit in a git revision range (BASE..HEAD)")
	cmd.Flags().IntVar(&o.pull, "pr", 0, "lint a pull request's title, read over the API, unless the pull holds exactly one commit besides merge commits (a squash merge then lands that commit's subject); a ? where the sigil goes is judged as the highest sigil among the pull's commits")
	cmd.Flags().StringVar(&o.repo, "repo", "", "owner/name to query for --pr (default: $GITHUB_REPOSITORY, else the origin remote)")
	cmd.Flags().StringVar(&o.message, "message", "", "lint one message given inline")
	cmd.Flags().BoolVar(&stdin, "stdin", false, "lint one message read from stdin (commit-msg hook)")
	stdinTyped.wrap(cmd.Flags().Lookup("stdin"))
	cmd.MarkFlagsOneRequired("range", "pr", "message", "stdin")
	return cmd
}

// lintRun is lint below its flags: the arm of the one input mode given.
func lintRun(ctx context.Context, o lintOptions) error {
	switch o.mode {
	case lintByRange:
		return lintRangeRun(ctx, o.rng)
	case lintByPull:
		return lintPRRun(ctx, o.pull, o.repo)
	case lintByStdin:
		return lintStdinRun(ctx)
	case lintByMessage:
		return lintMessageRun(ctx, o.message)
	default:
		// Unreachable while MarkFlagsOneRequired holds. Kept as usage
		// rather than a panic so a mode added without its arm is
		// diagnosed as a bad invocation instead of crashing a CI gate.
		return core.Usagef("lint needs one of --range, --pr, --message or --stdin")
	}
}

// lintStdinRun lints the one message on stdin at authoring time — the
// commit-msg hook's mode.
func lintStdinRun(ctx context.Context) error {
	cfg, err := loadConfig(ctx)
	if err != nil {
		return err
	}
	b, rerr := io.ReadAll(in)
	if rerr != nil {
		return core.APIf("reading stdin: %v", rerr)
	}
	// --stdin is the commit-msg hook, which git invokes BEFORE its own
	// cleanup: the file still carries the editor template, the status block
	// and (under -v or commit.verbose, with an editor) the diff. Reduce it to
	// the message git will record before judging it; `in` is the file the
	// hook redirected, whose identity tells a git merge from a git commit.
	//
	// The hook that called this is also the one artefact nothing refreshes,
	// so its own run is where a drifted copy is reported.
	warnIfHookStale(ctx, hook.Kinds()[0])
	// git exports to the commit-msg hook the author it will record — a plain
	// commit, --amend, --author=, -C and a rebase reword alike — and none
	// under git merge (measured, git 2.54 and 2.56, t-cgz9), so an
	// exclude_authors author's commit is skipped here as --range skips it, and
	// a merge is judged under the empty author.
	return lintOne(cleanup.Apply(string(b), hookCleanupMode(ctx, in)), os.Getenv("GIT_AUTHOR_NAME"), cfg)
}

func lintMessageRun(ctx context.Context, message string) error {
	cfg, err := loadConfig(ctx)
	if err != nil {
		return err
	}
	return lintOne(message, "", cfg)
}

// hookCleanupMode reads the five signals a commit-msg hook has about what git
// is about to do to the message it was handed: `commit.cleanup`,
// `commit.verbose`, the comment prefix, GIT_EDITOR, and whether the message is
// git merge's own MERGE_MSG (DESIGN §2.1). message is what the hook redirected
// onto stdin, nil when there is no such file to ask about.
//
// It asks git here rather than taking a `--cleanup` flag from the hook script
// because nothing refreshes an installed hook (DESIGN §2.1).
//
// No signal is required. Outside a repository, or with git unable to answer,
// the config reads fail and this proceeds as if unset — a developer piping a
// file into `glyph lint --stdin` by hand gets git's default-with-an-editor
// reading, which is what that file looks like.
func hookCleanupMode(ctx context.Context, message io.Reader) cleanup.Mode {
	// An error is treated as unset on purpose: this is an advisory hook, and a
	// git that cannot answer a config question is not a reason to refuse a lint.
	configured, _, _ := gitsource.ConfigGet(ctx, ".", "commit.cleanup")
	mode, known := cleanup.ResolveMode(configured, os.Getenv("GIT_EDITOR") != ":", hookVerbose(ctx, message))
	if !known {
		// Warn, never fail. git refuses an unknown mode for a plain `git commit`,
		// `cherry-pick -e` and a rebase reword before any hook runs, but a
		// `--cleanup=` override on the command line gets past it and the hook
		// runs (measured) — and the installed hook forwards ONLY the lint gate
		// code, so exiting here would leave exactly those commits unlinted.
		warnf("commit.cleanup=%q is not a mode git knows; linting this message as if it were 'default'", configured)
	}
	// An error is unset here too, and `auto` is '#' without a warning: git
	// already warns about auto on every commit, and CommentPrefix says why '#'.
	comment, set, _ := gitsource.ConfigLastOf(ctx, ".", "core.commentChar", "core.commentString")
	mode.Comment = cleanup.CommentPrefix(comment, set)
	return mode
}

// hookVerbose is what the hook can know of the verbose setting git will clean
// the message under. `git merge` hands the hook its MERGE_MSG and cleans with
// verbose 0 whatever commit.verbose says; `git commit` reads commit.verbose,
// and `git -c commit.verbose=…` reaches this read too (GIT_CONFIG_PARAMETERS,
// measured). An error is unset, as commit.cleanup's is: git commit dies on a
// value it cannot parse before any hook runs, so a failing read comes from
// outside git commit — a hand-run lint, doctor's probe, or a git merge whose
// message was piped rather than redirected.
func hookVerbose(ctx context.Context, message io.Reader) cleanup.Verbose {
	if isGitMergeMessage(ctx, message) {
		return cleanup.VerboseNever
	}
	if n, _, _ := gitsource.ConfigBoolOrInt(ctx, ".", "commit.verbose"); n > 0 {
		return cleanup.VerboseOn
	}
	return cleanup.VerboseUnseen
}

// isGitMergeMessage reports whether message is the very file git merge writes
// its message to. Only `git merge` (and `git pull`) hands the commit-msg hook
// MERGE_MSG; concluding a conflicted merge with `git commit` hands it
// COMMIT_EDITMSG (both measured). The installed hook redirects the file onto
// stdin (`<"$1"`), so its identity survives; a hook that pipes the message
// instead gets git commit's reading.
func isGitMergeMessage(ctx context.Context, message io.Reader) bool {
	f, ok := message.(*os.File)
	if !ok || f == nil {
		return false
	}
	got, err := f.Stat()
	if err != nil || !got.Mode().IsRegular() {
		return false
	}
	path, err := gitsource.GitPath(ctx, ".", "MERGE_MSG")
	if err != nil {
		return false
	}
	want, err := os.Stat(path)
	return err == nil && os.SameFile(got, want)
}

// lintOne lints a single message at authoring time, under author: the one git
// exported to the commit-msg hook, or the empty string where there is none —
// --message, and the hook under a git merge. That the empty author is always
// judged is enforced in config.Load, which refuses an empty exclude_authors
// entry (DESIGN §2, `exclude_authors`); an excluded author is skipped with
// the warning --range gives a range it judged none of. Whatever
// tolerance authoring needs is the pattern file's to grant: skip patterns
// (the presets skip a merge in progress) and unlandable ones (the presets
// claim git's fixup! and squash! subjects, and an amend! whose body their
// grammar reads), which pass here with a warning and nowhere else
// (config.LintAuthoring).
func lintOne(message, author string, cfg *config.Config) error {
	v := cfg.LintAuthoring(message, author)
	if v.Excluded {
		warnf("nothing linted: the commit's author %q is excluded from the convention (exclude_authors) — nothing to lint is not a pass on anything", author)
		return nil
	}
	if w := skipWarning(message); w != "" {
		warnf("%s", w)
	}
	if v.OK {
		if v.Warn != "" {
			warnf("%s", v.Warn)
		}
		return nil
	}
	return core.Lintf("1 commit-convention violation").
		WithDetails([]bump.Refusal{{Subject: bump.FirstLine(message), Detail: v.Reason}})
}

// lintPRRun lints a pull request's title unless the pull holds exactly one
// commit besides merge commits: under COMMIT_OR_PR_TITLE a squash then lands
// that commit's subject (measured 2026-11-24 on a since-deleted harness: one
// commit plus an update-branch merge landed the commit's subject while REST
// .commits said 2, so the count is the listing's one-parent commits, never
// the pull's own count), a commit --range already judged, so the title gets
// a notice and no verdict. The
// exemption rests on that measurement alone, so zero — an empty listing, or
// merge commits only — is judged like two or more, and so is any count in a
// listing of github.PullCommitsCap entries, where GitHub truncates it. When it
// lands, the title is the only landed subject the range can never see — it
// exists nowhere as a commit until the squash mints it.
//
// The PR's author stands in for the commit author (a squash attributes the
// landed commit to the pull's author), so an exclude_authors title —
// dependabot's — passes exactly as its commits do.
//
// A judged title that carries the title mark is judged by the sigil computed
// for it (lintMarkedTitle); every other title is judged as written, a sigil
// that differs from its commits' included — glyph rewrites that one and
// refuses nothing over it (DESIGN §6, "A pull title's sigil is computed from
// the pull's commits").
func lintPRRun(ctx context.Context, number int, repoFlag string) error {
	if err := checkPRFlag(number); err != nil {
		return err
	}
	owner, repo, err := resolveRepo(ctx, repoFlag)
	if err != nil {
		return err
	}
	cfg, err := loadConfig(ctx)
	if err != nil {
		return err
	}
	gh := newGitHub()
	pull, err := gh.PullRequest(ctx, owner, repo, number)
	if err != nil {
		return err
	}
	v := cfg.Lint(pull.Title, pull.Author)
	authored, capped := 0, false
	if !v.Excluded {
		commits, err := gh.PullCommits(ctx, owner, repo, number)
		if err != nil {
			return err
		}
		for _, c := range commits {
			if len(c.Parents) < 2 {
				authored++
			}
		}
		capped = len(commits) >= github.PullCommitsCap
		if authored == 1 && !capped {
			noticef("%s/%s#%d title not judged: the pull holds one commit besides merge commits, so a squash merge (COMMIT_OR_PR_TITLE) lands that commit's own subject, which --range judges",
				owner, repo, number)
			return nil
		}
		if s := skipInstruction(pull.Title); s != "" {
			warnf("%s/%s#%d title: it carries %s, which GitHub obeys even where the title only quotes it: a squash merge that records this title starts no push workflow, a release included — unless you mean that, write it without the brackets",
				owner, repo, number, s)
		}
	}
	if v.OK || v.Excluded {
		if v.Warn != "" {
			warnf("%s/%s#%d title: %s", owner, repo, number, v.Warn)
		}
		return nil
	}
	// A title that carries the title mark is judged by the sigil computed for
	// it, here and not in a step of its own: the job that rewrites the title
	// writes with a token that starts no run, so a verdict taken on the mark
	// as written would stay red on a title already rewritten (DESIGN §6, "A
	// pull title's sigil is computed from the pull's commits").
	reason := v.Reason
	if site, ok := titleSite(cfg, pull); ok && site.Marked {
		reason, err = lintMarkedTitle(ctx, cfg, fmt.Sprintf("%s/%s#%d", owner, repo, number), number, repoFlag, pull, site, capped)
		if err != nil {
			return err
		}
		if reason == "" {
			return nil
		}
	}
	// One annotation for the finding, written by the binary that computed it —
	// the same producer contract lintRangeRun holds (t-sws7).
	errorf("%s/%s#%d title: %s", owner, repo, number, reason)
	// Zero is judged because the exemption is measured for one alone, not because
	// any squash of zero was seen to land the title — so it claims no landing. A
	// capped listing is judged because it cannot establish the one, so it claims
	// no count.
	why := fmt.Sprintf("the pull holds %d commits besides merge commits, so a squash merge records this title as the landed commit's subject", authored)
	switch {
	case capped:
		why = fmt.Sprintf("the pull's commit listing returned the maximum %d commits, and GitHub truncates it there, so the count of commits besides merge commits is not known and the title is judged", github.PullCommitsCap)
	case authored == 0:
		why = "a title goes unjudged only on a pull with exactly one commit besides merge commits, whose own subject a squash merge lands, and this pull holds none, so the title is judged"
	}
	return core.Lintf("1 commit-convention violation in the title of %s/%s#%d — %s",
		owner, repo, number, why).
		WithDetails([]bump.Refusal{{Subject: pull.Title, Detail: reason}})
}

// lintRaws lints raw commits, returning every finding, every warning, and how
// many commits were actually judged (excluded authors are skipped, never
// failed; a skip-pattern match is judged and clean). A refused commit can carry
// a warning beside its finding (skipWarning). Both callers — the `--range` gate
// CI runs and the pre-push hook — go through here, because a hook and CI that
// reach different verdicts on one commit is glyph lying in one of two
// directions, and DESIGN §2.1 says which of the two costs the developer the
// push. warned rides beside findings for the same reason: a warned pattern must
// be loud at both gates or the quiet one teaches the developer the warning is
// noise.
//
// With [[packages]] declared, a clean message is judged once more against
// the commit's own diff (DESIGN §4.1): a commit under no package whose sigil
// claims a version impact, and — when the sigil claims one; a = is placed by
// its files — a scope naming a package that owns none of the diff's files,
// are findings here — the pre-push hook is where a shared-only ^ is
// caught before it is pushed, and the release walk would refuse it later
// with no way to rewrite it. --message and --stdin never reach this: a
// message alone has no diff. A shallow clone's boundary commit has no diff
// this checkout can read, so its attribution is not asked and the commit is
// warned about instead — at both gates, like a warned pattern. The error is
// git failing to read a diff (API).
func lintRaws(ctx context.Context, raws []gitsource.RawCommit, cfg *config.Config) (findings, warned []bump.Refusal, checked int, err error) {
	for _, raw := range raws {
		v := cfg.Lint(raw.Message, raw.Author)
		if v.Excluded {
			continue
		}
		checked++
		if w := skipWarning(raw.Message); w != "" {
			warned = append(warned, bump.Refusal{SHA: raw.SHA, Subject: bump.FirstLine(raw.Message), Detail: w})
		}
		if !v.OK {
			findings = append(findings, bump.Refusal{SHA: raw.SHA, Subject: bump.FirstLine(raw.Message), Detail: v.Reason})
			continue
		}
		if v.Warn != "" {
			warned = append(warned, bump.Refusal{SHA: raw.SHA, Subject: bump.FirstLine(raw.Message), Detail: v.Warn})
		}
		if len(cfg.Packages) == 0 {
			continue
		}
		reason, aerr := lintAttribution(ctx, raw, cfg)
		switch {
		case gitsource.IsShallowBoundary(aerr):
			warned = append(warned, bump.Refusal{SHA: raw.SHA, Subject: bump.FirstLine(raw.Message),
				Detail: "its parents are not in this shallow clone, so its own diff cannot be read and the [[packages]] attribution was not checked — fetch the full history (fetch-depth: 0) to judge it"})
		case aerr != nil:
			return nil, nil, 0, aerr
		case reason != "":
			findings = append(findings, bump.Refusal{SHA: raw.SHA, Subject: bump.FirstLine(raw.Message), Detail: reason})
		}
	}
	return findings, warned, checked, nil
}

// lintAttribution asks attribution's question of one clean, matched commit
// under local git, returning the refusal's sentence or "". A skip-pattern
// match has no sigil to carry; a merge commit's diff is never asked for
// (attributed to nothing, the same as in the walk). A shallow boundary's
// unreadable diff comes back as DiffTreeFiles' error, for the caller to warn.
func lintAttribution(ctx context.Context, raw gitsource.RawCommit, cfg *config.Config) (string, error) {
	m, merr := cfg.Match(raw.Message)
	if merr != nil || !m.Matched || m.Skip {
		return "", nil
	}
	var files []string
	if len(raw.Parents) < 2 {
		var err error
		if files, err = checkout().DiffTreeFiles(ctx, raw.SHA); err != nil {
			return "", err
		}
	}
	if _, aerr := walk.Attribute(cfg, raw, walk.ReadingOf(m), files, true); aerr != nil {
		return aerr.Error(), nil
	}
	return "", nil
}

// lintRangeRun lints every commit in revRange. Excluded authors are skipped,
// never failed — the bots exclude_authors names lint nowhere. A shallow
// checkout is warned about, never refused (logRange): the verdict is about the
// commits the clone holds.
func lintRangeRun(ctx context.Context, revRange string) error {
	if err := checkRangeFlag(revRange); err != nil {
		return err
	}
	cfg, err := loadConfig(ctx)
	if err != nil {
		return err
	}
	raws, lerr := logRange(ctx, revRange)
	if lerr != nil {
		return lerr
	}
	findings, warned, checked, aerr := lintRaws(ctx, raws, cfg)
	if aerr != nil {
		return aerr
	}
	// Warnings go out even when the run fails: the warned commits are real
	// whichever way the verdict lands, and a developer fixing the violation
	// should not discover the warning only on the green re-run.
	for _, w := range warned {
		warnf("commit %.7s: %s", w.SHA, w.Detail)
	}
	if len(findings) > 0 {
		annotateFindings(findings)
		return core.Lintf("%d commit-convention violation(s)", len(findings)).WithDetails(findings)
	}
	if checked == 0 {
		// The two causes need different sentences: an empty walk means the
		// range holds no commits (the caller's range is what needs fixing),
		// while a non-empty one means every commit was excluded.
		if len(raws) == 0 {
			warnf("nothing linted: %s holds no commits — nothing to lint is not a pass on anything", revRange)
		} else {
			warnf("nothing linted: all %d commit(s) in %s are excluded from the convention (exclude_authors) — nothing to lint is not a pass on anything", len(raws), revRange)
		}
	}
	return nil
}
