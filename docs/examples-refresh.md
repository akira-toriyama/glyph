# Refreshing the worked examples

[glyph-usage-example](https://github.com/akira-toriyama/glyph-usage-example) and
[glyph-monorepo-usage-example](https://github.com/akira-toriyama/glyph-monorepo-usage-example)
show glyph at work: a reader studies their commits, pull requests and releases.
An example written against an older minor or major of glyph stops showing what
glyph does now, so the examples are refreshed when glyph moves on.

## When

[`scripts/pre-epic-done.sh`](../scripts/pre-epic-done.sh) decides, and its header
gives the rule. In short: an epic of glyph that closes after glyph published a
minor or a major since the last refresh must carry a task of
`akira-toriyama/glyph` labelled `examples-refresh`, done or moved to bin, before
it closes. A patch never asks for one. claude-epic-guard (dotfiles) runs the
script when a Claude Code session closes an epic on the board, and shows its
output when it holds the close.

The last refresh is the newest `closed` time of a done task of
`akira-toriyama/glyph` labelled `examples-refresh` on the board, archived or not.
furrow gives the same label to the refresh of its own example, and that one does
not count here.

## What a refresh checks

Do each step in both examples, and record what each step found in the task.
Each change is a pull request of the example, written by the example's own
CLAUDE.md.

1. `glyph.toml` against the output of `glyph init --gemoji` at the new
   release: a key or a pattern the preset gained or changed.
2. The three caller workflows against the README's adoption steps at the new
   release: inputs, permissions and the pinned tag. The pin itself is moved by
   automation (the hub's glyph-pin-rewrite), never by hand.
3. The example's CLAUDE.md against what `glyph lint` and `glyph doctor` now
   check: a rule that moved from "What glyph cannot check" to "What glyph
   checks", or the reverse.
4. `GITHUB_TOKEN="$(gh auth token)" glyph doctor` in a clone of each example.
5. A change a user sees in the new release: when it is something the
   examples do not show yet, add a pull request and a release that show it.
   The examples are the story of one program, kondate, so the change must
   also make sense as a change to kondate.
6. The README's guide to the history: it still links only to commits, merged
   pull requests and published releases, and states no current version, draft
   or count.

Do not rewrite or delete an example's history, a tag or a published release,
and fire no probe in an example: probes belong in the live-fire harnesses.
