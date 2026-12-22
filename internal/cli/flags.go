package cli

import (
	"slices"
	"strings"

	"github.com/akira-toriyama/glyph/v8/internal/core"
	"github.com/akira-toriyama/glyph/v8/internal/walk"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// This file holds the flag-grammar guards every command runs before it acts —
// what it means for a flag to have been GIVEN.
//
// pflag answers two different questions ("was it set?" via Changed, "what is
// its value?" via the bound variable), and a command asking one and acting on
// the other misreads its invocation in silence.
//
// The rule these guards enforce: a flag GIVEN with an empty value is usage (2).
// Every string flag glyph takes NAMES something — a revision range, a tag, a
// version, a repository, a sha, a path — and none has a meaningful empty form,
// so an empty one is the caller having named nothing. Falling back to the
// default the flag was passed to OVERRIDE is the silent ignore this house rule
// forbids, and for --current it prints a version, for --target it picks the
// commit a published tag will point at.

// checkGivenEmpty rejects a flag the caller GAVE with an empty value — what a
// workflow templating an unset variable emits (`--current=`, `--repo=`). noun
// names what the flag was supposed to name and hint is its escape, so the
// diagnostic says what to do rather than only what went wrong; the phrasing
// matches the guard that has always done this for --since-tag.
//
// A name with no such flag is a programmer error and panics rather than
// silently disabling the guard — a typo'd guard is this very bug wearing the
// costume of its own fix, and nothing else would ever report it.
func checkGivenEmpty(cmd *cobra.Command, name, noun, hint string) error {
	f := cmd.Flags().Lookup(name)
	if f == nil {
		panic("checkGivenEmpty: " + cmd.Name() + " has no --" + name + " flag")
	}
	if !f.Changed || strings.TrimSpace(f.Value.String()) != "" {
		return nil
	}
	return core.Usagef("--%s= names an empty %s — %s", name, noun, hint)
}

// The hints for the flags more than one command takes, so the same input is
// diagnosed the same way whichever command received it.
const (
	repoHint    = "omit --repo to use $GITHUB_REPOSITORY (else the origin remote), or name one with --repo=owner/name"
	currentHint = "omit --current to step from the default (the tag the walk named, else the highest parseable version tag HEAD contains), or name one with --current=vX.Y.Z"
)

// currentFlagUsage is the --help line for --current, shared by bump and release
// because they share currentVersion and therefore share the default.
const currentFlagUsage = "the version to step from (default: the tag the walk named, else the highest parseable version tag HEAD contains, else v0.0.0)"

// checkNamingFlags rejects the empty form of each named flag, before any git or
// API work. Flags that select the INPUT SOURCE (--range, --pr, --since-tag)
// keep their own guards: their complaint has to name the source, not just the
// flag.
func checkNamingFlags(cmd *cobra.Command, flags [][3]string) error {
	for _, f := range flags {
		if err := checkGivenEmpty(cmd, f[0], f[1], f[2]); err != nil {
			return err
		}
	}
	return nil
}

// The same Changed-versus-VALUE split, one flag kind over: a group with a
// BOOLEAN member.
//
// cobra's MarkFlagsMutuallyExclusive groups on Changed, so it reads
// `hook install --print=false --force` as both flags being set and refuses the
// invocation, saying they "were all set" — a false statement, in the
// machine-readable envelope other repositories parse, about an invocation that
// asks to install rather than print and to force the install. `lint
// --stdin=false --message=…` was refused the same way (t-0b93).
//
// Both guards therefore ask what the flags ARE, not whether they were mentioned.

// selecting returns the members of a group that actually select something:
// a boolean member the caller set to true, and a valued member the caller
// gave at all (a value names what it selects; its emptiness is
// checkGivenEmpty's question). A boolean given =false is not selecting
// anything and is not a conflict.
func selecting(cmd *cobra.Command, names ...string) []string {
	var on []string
	for _, n := range names {
		f := cmd.Flags().Lookup(n)
		if f == nil {
			panic("selecting: " + cmd.Name() + " has no --" + n + " flag")
		}
		if f.Value.Type() == "bool" {
			if f.Value.String() == "true" {
				on = append(on, "--"+n)
			}
			continue
		}
		if f.Changed {
			on = append(on, "--"+n)
		}
	}
	return on
}

// checkExclusive rejects a group with more than one member selecting, and
// names the ones that do rather than the ones that were mentioned.
func checkExclusive(cmd *cobra.Command, names ...string) error {
	if on := selecting(cmd, names...); len(on) > 1 {
		return core.Usagef("%s cannot be combined — they select different behaviour", strings.Join(on, " and "))
	}
	return nil
}

// typedBool wraps pflag's own bool Value and keeps the text the caller typed
// after =, so a refusal can quote it: pflag keeps only the parsed value, and
// `lint --stdin=0` was refused as --stdin=false. Parse errors, the bare-flag
// form and --help stay pflag's.
type typedBool struct {
	pflag.Value
	typed string
}

func (b *typedBool) wrap(f *pflag.Flag) { b.Value, f.Value = f.Value, b }

func (b *typedBool) Set(s string) error {
	if err := b.Value.Set(s); err != nil {
		return err
	}
	b.typed = s
	return nil
}

// IsBoolFlag is pflag's marker for a flag that takes no value; the embedded
// Value interface does not carry it.
func (b *typedBool) IsBoolFlag() bool { return true }

// addSinceTagFlag wires --since-tag onto a command. The value is optional
// (pflag's NoOptDefVal grammar): a bare --since-tag resolves the tag itself; a
// named tag must be attached with = (--since-tag=v1.2.3).
func addSinceTagFlag(cmd *cobra.Command, target *string, verb string) {
	cmd.Flags().StringVar(target, "since-tag", "",
		verb+" every merged PR's individual (pre-squash) commits on main since a tag (bare --since-tag, which is --since-tag=auto: the highest parseable version tag HEAD contains, its v optional; --since-tag=TAG names one, a tag literally named auto as refs/tags/auto; --since-tag=below:TAG resolves the highest parseable version tag HEAD contains strictly below TAG)")
	cmd.Flags().Lookup("since-tag").NoOptDefVal = walk.Auto
}

// markInputSourceFlags is the source-selection grammar bump and notes share:
// exactly one of --range / --pr / --since-tag, and --repo only with the
// API-backed sources — combined with the purely local --range it would be
// silently ignored, and glyph does not ignore input silently.
func markInputSourceFlags(cmd *cobra.Command) {
	cmd.MarkFlagsOneRequired("range", "pr", "since-tag")
	cmd.MarkFlagsMutuallyExclusive("range", "pr", "since-tag")
	cmd.MarkFlagsMutuallyExclusive("range", "repo")
}

// sinceTagArgs is the Args guard for the commands carrying --since-tag: they
// take no positionals, and the one stray positional users actually produce is
// the space form of the flag's optional value (`--since-tag v1.2.3`), which
// pflag parses as a bare --since-tag plus a leftover. Walking the WRONG range
// silently is the worst outcome, so that shape gets a usage error spelling out
// the = form instead of cobra's generic unknown-command complaint.
func sinceTagArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 0 && cmd.Flags().Changed("since-tag") {
		if tag, _ := cmd.Flags().GetString("since-tag"); tag == walk.Auto {
			return core.Usagef("--since-tag takes its tag attached with '=': --since-tag=%s", args[0])
		}
	}
	return noArgs(cmd, args)
}

// noArgs is the Args guard for every command that takes no positionals — the
// root and cobra's `completion` included — replacing cobra.NoArgs for the
// reason sinceTagArgs does: the refusal names the remedy at the command, and
// finish appends nothing. A command with subcommands reads a stray word as a
// mistyped subcommand and points at its own command list. On a leaf the stray
// positional users actually produce is a flag value holding spaces, left
// unquoted (`--message :bug:~ fix it` leaves "fix" and "it" behind), so the
// refusal names that cause — but only when a flag that takes a value was
// given: with none, or only bool flags, nothing could have been left unquoted.
//
// A command carrying --range gets one more stray: the range typed bare, as git
// itself takes it (`lint origin/main..HEAD`). It is refused, not read — a
// second way in for the same input would need its own exclusions with --pr,
// --message and --stdin — so the refusal hands back the form to retype. Past a
// flag that already names the input, that form would only be refused again.
func noArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	if cmd.HasSubCommands() {
		return core.Usagef("unknown command %q for %q — run '%s --help' for the command list", args[0], cmd.CommandPath(), cmd.CommandPath())
	}
	sourced := slices.ContainsFunc([]string{"range", "pr", "since-tag", "message", "stdin"}, cmd.Flags().Changed)
	if cmd.Flags().Lookup("range") != nil && !sourced && strings.Contains(args[0], "..") {
		return core.Usagef("%s takes no arguments (got %q) — a revision range goes to its flag: --range=%s", cmd.CommandPath(), args[0], args[0])
	}
	valued := false
	cmd.Flags().Visit(func(f *pflag.Flag) {
		if f.Value.Type() != "bool" {
			valued = true
		}
	})
	hint := ""
	if valued {
		hint = " — quote a flag value that holds spaces"
	}
	return core.Usagef("%s takes no arguments (got %q)%s%s", cmd.CommandPath(), args[0], hint, detachedBoolHint(args[0]))
}

// detachedBoolHint is the clause a refusal of a stray `true` or `false`
// carries: `--json false` sets --json to true and leaves the word behind, so
// dropping the word alone inverts what the reader meant. pflag does not report
// flag order, so the clause cannot name the flag the word followed.
func detachedBoolHint(arg string) string {
	if arg != "true" && arg != "false" {
		return ""
	}
	return " — a bool flag takes its value attached: --<flag>=" + arg
}

// checkLineSelection refuses --current unless exactly one line is selected:
// --current names one version, and a walk over two lines has two verdicts
// for it to describe (DESIGN §4.1).
func checkLineSelection(current string, lines []walk.LineWalk) error {
	if current == "" || len(lines) == 1 {
		return nil
	}
	names := make([]string, 0, len(lines))
	for _, l := range lines {
		names = append(names, l.TagLine.Label())
	}
	return core.Usagef("--current names one version, and this walk answers for %d lines (%s) — select one line with --since-tag=<prefix>vX.Y.Z or --since-tag=below:<prefix>vX.Y.Z, or drop --current", len(lines), strings.Join(names, ", "))
}
