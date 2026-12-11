package doctor

// This file is the workflow-pin check: every akira-toriyama/glyph reference in
// the checkout's own workflows and action metadata files must pin a concrete
// vX.Y.Z release tag. It reads files and the action-file list git produced
// (Input.ActionFiles) — no network — so it still answers when the API side of
// the report is entirely dark.
//
// It asks only whether the pin is CONCRETE, never whether it is the LATEST
// release: glyph-pin-audit.yml in akira-toriyama/.github owns that question
// (DESIGN §7).
//
// It also holds what the caller checks share with it: the one read of
// .github/workflows (readWorkflows, done once by Run), parsed as it is read
// (yamltree.go), so no two checks read one file two ways.

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/akira-toriyama/glyph/v8/internal/bump"
	"github.com/akira-toriyama/glyph/v8/internal/config"
	"github.com/akira-toriyama/glyph/v8/internal/gitsource"
)

// glyphRepo is the owner/name whose references must be pinned. Matched on the
// first two path segments, never as a string prefix: "akira-toriyama/glyph-test"
// starts with it and is a different repository entirely.
const glyphRepo = "akira-toriyama/glyph"

// pinRef is one akira-toriyama/glyph reference a uses key holds, with the
// verdict on its ref. Problem is empty when the ref is a concrete release tag.
type pinRef struct {
	File    string
	Line    int // the uses key's line
	Uses    string
	Ref     string
	Problem string
	Job     *yaml.Node // the mapping whose uses key holds the reference
}

// workflowFile is one .github/workflows file as readWorkflows read and parsed
// it. Err is that file's read failure or its parse failure, and Docs is then
// nil: the checks render it (unreadableLine) and never drop the file, because
// a caller check that skipped one would turn chmod 000 on a failing caller
// into "nothing to judge" (t-fdd8 (3)).
type workflowFile struct {
	Name string // the directory entry, e.g. release.yml
	Docs []*yaml.Node
	Err  error
}

// unreadableLine is the one Details line every workflow check gives a file it
// could not read or parse. The error already names the path.
func (f workflowFile) unreadableLine() string {
	return fmt.Sprintf("a workflow file could not be read: %v", f.Err)
}

// readWorkflows lists root/.github/workflows and reads and parses every
// workflow file in it, once for the four checks that scan them. listErr is non-nil exactly
// when the listing observed nothing: any failure but an absent directory, and
// an absence under an unverified bare "." too. An absent directory under a
// git-named root is an observed absence, (nil, nil) — a repository with no
// workflows has nothing pinned and nothing to call, and a fresh repository
// could otherwise never get doctor to exit 0 before wiring CI. Under a bare "."
// both readings stay live — no workflows, or doctor run from the wrong
// directory — and that stays UNKNOWN, not a vacuous pass.
func readWorkflows(root string, rootVerified bool) (files []workflowFile, listErr error) {
	dir := filepath.Join(root, ".github", "workflows")
	entries, err := os.ReadDir(dir)
	if err != nil && (!rootVerified || !errors.Is(err, fs.ErrNotExist)) {
		return nil, err
	}
	for _, e := range entries {
		name := e.Name()
		// Both extensions: GitHub honours .yaml as readily as .yml, and a
		// caller stub written with the other spelling would otherwise be
		// scanned by nobody at all.
		if e.IsDir() || (!strings.HasSuffix(name, ".yml") && !strings.HasSuffix(name, ".yaml")) {
			continue
		}
		path := filepath.Join(dir, name)
		body, err := os.ReadFile(path) // #nosec G304 -- the caller's own checkout, listed above
		f := workflowFile{Name: name, Err: err}
		if err == nil {
			f.Docs, f.Err = parseYAML(path, string(body))
		}
		files = append(files, f)
	}
	return files, nil
}

// unlistableWorkflows fills c with the UNKNOWN verdict for a workflows
// directory readWorkflows could not list (listErr). Each check gives its own
// account of what an unverified read costs, once per arm: outside follows
// "…git could not name one here. " (no git-named root), and unread follows
// "the checkout's workflows were never read" with its own leading
// punctuation (under one), since a check may continue that clause rather
// than start a sentence.
func unlistableWorkflows(c *Check, root string, rootVerified bool, listErr error, outside, unread string) {
	c.Status = StatusUnknown
	c.Observed = unlistableLine(listErr)
	if !rootVerified {
		c.Message = "doctor reads the LOCAL checkout for this check, and git could not name one here. " + outside
		c.Fix = fixOutsideCheckout
		return
	}
	c.Message = "the checkout's workflows were never read" + unread
	c.Fix = unlistableFix(filepath.Join(root, ".github", "workflows"), listErr)
}

// unlistableLine is the one sentence every workflow check gives a directory
// readWorkflows could not list.
func unlistableLine(listErr error) string {
	return fmt.Sprintf("the workflows directory could not be listed: %v", listErr)
}

// unlistableFix is the remedy for a workflows directory under a git-named root
// that the filesystem would not list. Only a permission error is a permissions
// problem; anything else (a regular file at the path, a symbolic-link loop)
// needs the path made a listable directory — the split checkConfig draws for
// glyph.toml.
func unlistableFix(dir string, err error) string {
	if errors.Is(err, fs.ErrPermission) {
		return "fix the directory's permissions and re-run"
	}
	return "make " + dir + " a directory that can be listed, then re-run"
}

// checkWorkflowPins scans the workflow files (readWorkflows, workflowsErr its
// listing's failure) and every action.yml / action.yaml git lists for the
// local checkout (gitsource.ActionFiles, paths relative to root; actionErr its
// failure). A workflows directory that is absent under a git-named root, or that
// could not be listed, leaves the action files still read: a composite is not
// blessed by the workflows directory being gone, and a moving ref in one fails
// the check whatever else was unread, the rule doctorVerdict applies to the whole
// report (a defect observed outranks a blind spot beside it; the listing failure
// rides in the details).
func checkWorkflowPins(root string, rootVerified bool, workflows []workflowFile, workflowsErr error, actionFiles []gitsource.ActionFile, actionErr error) Check {
	c := Check{
		ID: idWorkflowPinned,
		Expected: "every `uses: " + glyphRepo + "/…` in .github/workflows or in any action.yml / action.yaml in the checkout " +
			"(submodules included) pins a concrete @vX.Y.Z release tag",
	}

	var refs []pinRef
	var unreadable []string
	files := 0
	for _, f := range workflows {
		files++
		if f.Err != nil {
			unreadable = append(unreadable, f.unreadableLine())
			continue
		}
		refs = append(refs, scanUses(filepath.Join(".github", "workflows", f.Name), f.Docs)...)
	}

	// The workflows directory is not the only place a checkout EXECUTES a glyph
	// reference from: GitHub runs a composite from wherever it sits, so every
	// action metadata file git lists is read, at any path (DESIGN §7 has the
	// misses that drew this boundary). Only the two action.yml spellings:
	// GitHub takes nothing else as action metadata.
	var listErr string
	if actionErr != nil {
		listErr = fmt.Sprintf("the checkout's action files could not be listed: %v", actionErr)
	}
	for _, f := range actionFiles {
		// A file directly in the workflows directory was read above.
		if rest, ok := strings.CutPrefix(f.Path, ".github/workflows/"); ok && !strings.Contains(rest, "/") {
			continue
		}
		abs := filepath.Join(root, filepath.FromSlash(f.Path))
		if f.SkipWorktree {
			unreadable = append(unreadable, fmt.Sprintf("%s is outside the sparse checkout, so its bytes are not on disk to read", abs))
			continue
		}
		body, rerr := os.ReadFile(abs) // #nosec G304 -- a path git listed for the caller's own checkout
		switch {
		case errors.Is(rerr, fs.ErrNotExist):
			// Deleted in the working tree: an observed absence, exactly as a
			// missing workflows directory is under a git-named root. Only a
			// read the filesystem refused is unknown (DESIGN §7).
			continue
		case rerr != nil:
			unreadable = append(unreadable, fmt.Sprintf("an action file could not be read: %v", rerr))
			continue
		}
		docs, perr := parseYAML(abs, string(body))
		if perr != nil {
			unreadable = append(unreadable, fmt.Sprintf("an action file could not be read: %v", perr))
			continue
		}
		files++
		refs = append(refs, scanUses(f.Path, docs)...)
	}

	var bad []pinRef
	for _, r := range refs {
		if r.Problem != "" {
			bad = append(bad, r)
		}
	}

	for _, r := range bad {
		c.Details = append(c.Details, fmt.Sprintf("%s:%d uses %s — %s", r.File, r.Line, r.Uses, r.Problem))
	}
	c.Details = append(c.Details, unreadable...)
	if listErr != "" {
		c.Details = append(c.Details, listErr)
	}

	switch {
	case len(bad) > 0:
		c.Status = StatusFail
		c.Observed = fmt.Sprintf("%d of %d %s reference(s) in %d workflow/action file(s) in this checkout do not pin a release tag",
			len(bad), len(refs), glyphRepo, files)
		c.Message = "a glyph reusable workflow and the glyph binary it installs ship from ONE repository at ONE tag, and the " +
			"reusable derives the binary version from the tag the caller pinned (job.workflow_ref). A moving ref makes both " +
			"change under the caller between runs; a non-tag ref has no release binary to derive from at all, so the job " +
			"hard-errors unless glyph-version is passed"
		c.Fix = "pin each reference to a released tag: uses: " + glyphRepo + "/.github/workflows/<file>@vX.Y.Z"
		if workflowsErr != nil {
			c.Details = append(c.Details, unlistableLine(workflowsErr))
		}
	case workflowsErr != nil:
		unlistableWorkflows(&c, root, rootVerified, workflowsErr,
			"If this repository genuinely has no workflows there is nothing pinned and nothing to drift — but that is "+
				"unverified, not verified",
			", so whatever they pin is unverified, not verified")
	case len(unreadable) > 0 || listErr != "":
		c.Status = StatusUnknown
		var gaps []string
		if listErr != "" {
			gaps = append(gaps, "the checkout's action files could not be listed")
		}
		if len(unreadable) > 0 {
			gaps = append(gaps, fmt.Sprintf("%d workflow/action file(s) could not be read", len(unreadable)))
		}
		c.Observed = fmt.Sprintf("%s; the %d %s reference(s) that were read all pin a release tag",
			strings.Join(gaps, ", and "), len(refs), glyphRepo)
		c.Message = "the references that were read are clean, but a file doctor cannot read — or one git never listed — " +
			"could hold anything"
		c.Fix = unreadFilesFix
	case len(refs) == 0:
		c.Status = StatusPass
		c.Observed = fmt.Sprintf("no %s reference in the %d workflow/action file(s) in this checkout", glyphRepo, files)
		c.Message = "nothing here consumes a glyph reusable workflow or action, so there is no pin to drift"
	default:
		c.Status = StatusPass
		c.Observed = fmt.Sprintf("%d %s reference(s) in the %d workflow/action file(s) in this checkout, all pinned to a release tag",
			len(refs), glyphRepo, files)
		c.Message = "every glyph reference names one immutable release, so the workflow and the binary it installs cannot diverge"
	}
	return c
}

// unreadFilesFix is the pin check's fix for a file it could not read, list or
// parse: one sentence, since a run may hold all three.
const unreadFilesFix = "re-run from inside the git checkout, with read access to the named files (a sparse checkout " +
	"must include them); a file the YAML parser refused must be written as YAML it reads — its detail carries the parser's error"

// scanUses returns every akira-toriyama/glyph reference the documents of one
// workflow or action file hold under a uses key, with its verdict.
//
// A reference is a scalar under the value of a mapping entry keyed `uses`, in
// any mapping of the file, whose text names the glyph repository (isGlyphRef).
// Nothing else is one, so the two traps (DESIGN §7, "A pin-scan reference is a
// scalar under a `uses` key") need no rule of their own: a commented caller
// stub is no node at all, and the stub a fleet-sync step writes from a
// `run: |` heredoc is the text of one scalar under `run`.
//
// The parser decides what the key and the value are, so every spelling GitHub
// Actions was measured running (2026-11-24, on a since-deleted harness) is
// read as the one it is: the key plain, quoted or explicit (`? uses`), the
// value plain, quoted, a block scalar, an entry of a flow mapping on one line
// or several, behind an anchor or a tag, or an alias — resolved to its
// anchor, the reference reported at the uses key that runs it. A value that
// is a collection has every scalar in it judged: GitHub takes a string there,
// and reading them all claims nothing about what it does with anything else.
func scanUses(file string, docs []*yaml.Node) []pinRef {
	var refs []pinRef
	walk := refWalk{closed: map[*yaml.Node][]*yaml.Node{}, met: map[*yaml.Node]int{}}
	for m := range mappings(docs) {
		for key, value := range keyed(m, "uses") {
			glyph, _ := walk.under(value)
			for _, s := range glyph {
				uses := usesText(s)
				_, ref, hasRef := strings.Cut(uses, "@")
				refs = append(refs, pinRef{File: file, Line: key.Line, Uses: uses, Ref: ref, Problem: pinProblem(ref, hasRef), Job: m})
			}
		}
	}
	return refs
}

// usesText is a scalar's text as a uses value is judged and printed: each run
// of whitespace one space, none at the ends. A literal block keeps a line break
// GitHub drops (measured 2026-11-24 on a since-deleted harness), and a Details
// line stays one line.
func usesText(n *yaml.Node) string {
	return strings.Join(strings.Fields(n.Value), " ")
}

// refWalk reads the glyph references under the uses values of one file, each
// collection once however many values reach it and however the file's aliases
// tie its collections together. Three walks were measured before this one
// (the t-tv6g inspection), each right and each slow on a file anyone can
// commit: a walk per key took 15 s (`uses: *big`) to 95 s (`uses: [*big]`)
// over 3000 steps and one anchor of 100,000 scalars, where the line reader
// answered in 0.1 s; and a walk that remembered only the collections it read
// whole doubled its work with every level of anchors that alias the one they
// sit in — 40 s on a 677-byte file.
//
// An anchored collection may hold an alias of itself or of a collection it
// sits in, so collections can reach each other in a ring, and every member of
// a ring reaches exactly what the others do. The walk is Tarjan's: a
// collection stays on the stack until the first-met member of its ring is
// done, an alias of one still there is not walked again — what it holds
// already reaches that first member through the walk — and the whole ring is
// then closed with the one answer.
type refWalk struct {
	closed map[*yaml.Node][]*yaml.Node // collections of finished rings: the glyph scalars each reaches
	met    map[*yaml.Node]int          // collections of unfinished rings: the order the walk met them in
	stack  []*yaml.Node                // those collections, in that order
	order  int                         // collections met so far
}

// noOpenRing is under's low for an answer no unfinished ring can add to.
const noOpenRing = math.MaxInt

// under returns the scalars under n — n itself when it is one — whose text
// names the glyph repository, aliases followed and each scalar once, and low:
// the order of the earliest-met collection of an unfinished ring that n
// reaches, noOpenRing when it reaches none. With a low below n's own order the
// answer is the part of its ring n read, on its way to the ring's first member.
func (w *refWalk) under(n *yaml.Node) (glyph []*yaml.Node, low int) {
	n = resolved(n)
	if n.Kind == yaml.ScalarNode {
		if spec, _, _ := strings.Cut(usesText(n), "@"); isGlyphRef(spec) {
			return []*yaml.Node{n}, noOpenRing
		}
		return nil, noOpenRing
	}
	if found, ok := w.closed[n]; ok {
		return found, noOpenRing
	}
	if at, ok := w.met[n]; ok {
		return nil, at
	}
	at := w.order
	w.order++
	w.met[n] = at
	w.stack = append(w.stack, n)
	low = at
	// glyph starts as the first child's own answer, which another collection
	// may hold, and becomes a slice of this walk at the first merge.
	var seen map[*yaml.Node]bool
	for _, child := range n.Content {
		found, reached := w.under(child)
		low = min(low, reached)
		switch {
		case len(found) == 0:
		case glyph == nil:
			glyph = found
		default:
			if seen == nil {
				seen = make(map[*yaml.Node]bool, len(glyph)+len(found))
				glyph = slices.Clone(glyph)
				for _, s := range glyph {
					seen[s] = true
				}
			}
			for _, s := range found {
				if !seen[s] {
					seen[s] = true
					glyph = append(glyph, s)
				}
			}
		}
	}
	if low < at {
		return glyph, low
	}
	// n is the first-met member of its ring: everything above it on the stack
	// belongs to the ring, handed n what it read, and reaches what n does.
	for {
		last := w.stack[len(w.stack)-1]
		w.stack = w.stack[:len(w.stack)-1]
		delete(w.met, last)
		w.closed[last] = glyph
		if last == n {
			return glyph, noOpenRing
		}
	}
}

// isGlyphRef reports whether a uses: spec (the part before @) names the glyph
// repository — its first two path segments, so a sibling repo whose name merely
// starts with "glyph" is not swept in, and a local `./…` action is not either.
// The comparison is case-INSENSITIVE because GitHub's resolution is
// (DESIGN §7).
func isGlyphRef(spec string) bool {
	parts := strings.SplitN(spec, "/", 3)
	return len(parts) >= 2 && strings.EqualFold(parts[0]+"/"+parts[1], glyphRepo)
}

// pinProblem judges one ref, returning "" when it is a concrete release tag.
// The failing shapes are worth distinguishing in the report because the fix
// differs: a moving ref must be replaced, a SHA pin is already immutable and
// only breaks glyph's version derivation, a release candidate is a tag glyph
// does cut (DESIGN §4 names v3.0.0-rc.3 and v3.3.0-rc.2) that is still not a
// release, and a value holding whitespace after its @ (a scalar folded over
// two lines) is no ref at all, so it is not called a moving one.
func pinProblem(ref string, hasRef bool) string {
	if !hasRef || ref == "" {
		return "it names no ref at all, so GitHub resolves the repository's default branch — the workflow changes under you"
	}
	if isReleaseTag(ref) {
		return ""
	}
	if isCommitSHA(ref) {
		return "@" + ref + " is a commit SHA: immutable, but a glyph reusable derives the binary version from the TAG it was " +
			"pinned to (job.workflow_ref) and hard-errors on a non-tag ref unless glyph-version is passed"
	}
	if isPreRelease(ref) {
		return "@" + ref + " is a pre-release tag, not a release: glyph cuts release candidates (v3.0.0-rc.3 and v3.3.0-rc.2 " +
			"among them) ahead of the release they precede, and a pin must name a full vX.Y.Z release"
	}
	if strings.ContainsFunc(ref, unicode.IsSpace) {
		return fmt.Sprintf("its value reads %q after the @, and no git ref holds whitespace — GitHub resolves nothing from it", ref)
	}
	return "@" + ref + " is a moving ref (a branch, or a major/minor alias): it can change under the caller between two runs, " +
		"and glyph publishes no major/minor alias — no v1 or v0.10 exists to resolve"
}

// isPreRelease reports whether ref is a bare-line vX.Y.Z carrying a semver
// pre-release suffix (v3.0.0-rc.3).
func isPreRelease(ref string) bool {
	_, v, err := bump.ParseBaseTag(ref)
	return err == nil && strings.HasPrefix(ref, v.String()+"-")
}

// isReleaseTag reports whether ref is a house release tag on glyph's own bare
// line: glyph's release tags are the house vX.Y.Z (bump.HouseTagOn on the bare
// line), so a v-less tag does not exist to pin.
func isReleaseTag(ref string) bool {
	_, ok := bump.HouseTagOn(config.Line{}, ref)
	return ok
}

// isCommitSHA reports whether ref looks like a git object name: hex, and long
// enough that GitHub would resolve it as one (7 characters is git's own
// conventional floor).
func isCommitSHA(ref string) bool {
	if len(ref) < 7 || len(ref) > 40 {
		return false
	}
	for _, r := range ref {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}
