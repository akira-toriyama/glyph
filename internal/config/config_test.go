package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

// loadGemoji loads the embedded `glyph init --gemoji` preset — the exact
// artifact init writes — so every test here runs against what users will
// actually hold.
func loadGemoji(t *testing.T) *Config {
	t.Helper()
	data, ok := Preset("gemoji")
	if !ok {
		t.Fatalf("Preset(gemoji) missing")
	}
	cfg, err := Load(data)
	if err != nil {
		t.Fatalf("Load(gemoji preset): %v", err)
	}
	return cfg
}

// TestEveryPresetLoads pins the ship gate: a preset this binary offers to
// write must load under this binary's own loader, whole and strict.
func TestEveryPresetLoads(t *testing.T) {
	names := PresetNames()
	want := []string{"conventional", "gemoji"}
	if len(names) != len(want) {
		t.Fatalf("PresetNames() = %v, want %v", names, want)
	}
	for i, w := range want {
		if names[i] != w {
			t.Fatalf("PresetNames() = %v, want %v", names, want)
		}
	}
	for _, name := range names {
		data, ok := Preset(name)
		if !ok {
			t.Fatalf("Preset(%s) missing", name)
		}
		if _, err := Load(data); err != nil {
			t.Errorf("preset %s does not load: %v", name, err)
		}
	}
}

// TestConventionalPresetGrammar pins the conventional preset's shape: the
// sigil sits before the colon, so conventional's own `feat!:` reads as the
// major sigil unchanged, and a sigil-less `feat:` is a violation (the
// write-it-down half of the sigil's job).
func TestConventionalPresetGrammar(t *testing.T) {
	data, _ := Preset("conventional")
	cfg, err := Load(data)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	cases := []struct {
		message string
		sigil   Sigil
	}{
		{"feat^: add a thing", SigilMinor},
		{"fix~: repair a thing", SigilPatch},
		{"chore=: touch nothing", SigilNone},
		{"feat(api)!: drop a flag", SigilMajor},
	}
	for _, c := range cases {
		m, err := cfg.Match(c.message)
		if err != nil || !m.Matched || m.Skip {
			t.Fatalf("Match(%q) = %+v, %v — want a sigil match", c.message, m, err)
		}
		if m.Sigil != c.sigil {
			t.Errorf("Match(%q).Sigil = %v, want %v", c.message, m.Sigil, c.sigil)
		}
	}
	if v := cfg.Lint("feat: no sigil written", "akira"); v.OK || v.Excluded {
		t.Errorf("a sigil-less conventional subject must be a violation, got %+v", v)
	}
}

// TestGemojiPresetRefusesTheSigillessSubject pins the gemoji half of the same
// rule: the v1-acceptance window (DESIGN §2, t-j4c5) is retired, the shipped
// grammar carries no pattern accepting a sigil-less gitmoji subject as a
// warned none, so the subject violates — no pattern claims it, and nothing
// warns in its place.
func TestGemojiPresetRefusesTheSigillessSubject(t *testing.T) {
	cfg := loadGemoji(t)
	for _, message := range []string{
		":sparkles: add a feature with no sigil",
		":bug:(config) fix without a sigil",
	} {
		if v := cfg.Lint(message, "akira"); v.OK || v.Excluded || v.Warn != "" {
			t.Errorf("Lint(%q) = %+v, want a violation — the migration window is retired", message, v)
		}
		m, err := cfg.Match(message)
		if err != nil {
			t.Fatalf("Match(%q): %v", message, err)
		}
		if m.Matched {
			t.Errorf("Match(%q) = %+v, want no pattern to claim it", message, m)
		}
	}
}

func TestLoadGemojiConfig(t *testing.T) {
	cfg := loadGemoji(t)

	if cfg.Schema != 1 {
		t.Errorf("Schema = %d, want 1", cfg.Schema)
	}
	wantAuthors := []string{"dependabot[bot]", "renovate[bot]"}
	if len(cfg.ExcludeAuthors) != len(wantAuthors) {
		t.Fatalf("ExcludeAuthors = %q, want %q", cfg.ExcludeAuthors, wantAuthors)
	}
	for i, w := range wantAuthors {
		if cfg.ExcludeAuthors[i] != w {
			t.Errorf("ExcludeAuthors[%d] = %q, want %q", i, cfg.ExcludeAuthors[i], w)
		}
	}
	if !strings.Contains(cfg.commit.template, "<semver_sigil>") {
		t.Errorf("Commit.template lost the literal placeholder: %q", cfg.commit.template)
	}

	if len(cfg.Patterns) != 10 {
		t.Fatalf("len(Patterns) = %d, want 10", len(cfg.Patterns))
	}
	// The grammar and the two revert patterns that read the sigil inside the
	// quotes rely on their capture group alone.
	for _, i := range []int{0, 1, 3} {
		if p := cfg.Patterns[i]; p.fixed != nil || p.skip || p.unlandable != "" {
			t.Errorf("Patterns[%d] should rely on its capture group alone: %+v", i, p)
		}
	}
	if p := cfg.Patterns[4]; p.fixed == nil || *p.fixed != SigilPatch {
		t.Errorf("Patterns[4].fixed = %v, want ~ (patch): a revert of a = commit counts as ~", p.fixed)
	}
	// The revert of a feature, a revert whose quotes do not open with a subject
	// the grammar reads, git's --reference placeholder, the autosquash artifacts
	// and amend!.
	for _, i := range []int{2, 5, 6, 8, 9} {
		if p := cfg.Patterns[i]; p.unlandable == "" || p.skip || p.fixed != nil {
			t.Errorf("Patterns[%d] should claim its message as unlandable and nothing else: %+v", i, p)
		}
	}
	if !cfg.Patterns[7].skip {
		t.Errorf("Patterns[7].skip = false, want true (merge commits leave processing)")
	}

	if want, err := parseLine("- $subject$[ ($pr)] @$author$[ with $coauthors]"); err != nil || !reflect.DeepEqual(cfg.Note.Spans, want) {
		t.Errorf("Note.Spans = %+v, want the preset's line template compiled (%+v, %v)", cfg.Note.Spans, want, err)
	}
	if cfg.Note.DraftOnNone {
		t.Errorf("Note.DraftOnNone = true, want false (the default)")
	}
	wantSections := []Section{
		{Axis: AxisSemver, Value: "major", Title: "Breaking Changes"},
		{Axis: AxisSemver, Value: "minor", Title: "Features"},
		{Axis: AxisSemver, Value: "patch", Title: "Fixes"},
		{Axis: AxisAuthor, Value: "dependabot[bot]", Title: "Dependencies"},
	}
	if len(cfg.Note.Sections) != len(wantSections) {
		t.Fatalf("len(Sections) = %d, want %d", len(cfg.Note.Sections), len(wantSections))
	}
	for i, w := range wantSections {
		if cfg.Note.Sections[i] != w {
			t.Errorf("Sections[%d] = %+v, want %+v", i, cfg.Note.Sections[i], w)
		}
	}
}

// minimal returns a syntactically complete config with the given fragment
// spliced in, so each error case states only what it is about.
const minimalPatterns = "[[patterns]]\npattern = '(?P<semver_sigil>[=~^!]) (?P<subject>.+)'\n"

func TestLoadErrors(t *testing.T) {
	cases := []struct {
		name string
		toml string
		want string // substring of the error
	}{
		{"malformed toml", "schema = ", "parse glyph.toml"},
		{"missing schema", minimalPatterns, "schema is required"},
		{"unsupported schema", "schema = 2\n" + minimalPatterns, "unsupported schema = 2"},
		{"schema zero is declared not missing", "schema = 0\n" + minimalPatterns, "unsupported schema = 0"},
		{"a newer schema names both fixes", "schema = 2\n" + minimalPatterns, "this glyph reads schema = 1 — a glyph.toml written for a newer schema needs a glyph that reads it; otherwise write schema = 1"},
		{"an older schema names its one fix", "schema = 0\n" + minimalPatterns, "this glyph reads schema = 1 — write schema = 1"},
		{"unknown top-level key", "schema = 1\nexclude_author = ['x']\n" + minimalPatterns, "unknown key"},
		{"unknown pattern key", "schema = 1\n[[patterns]]\npattern = 'x'\nsigil = '='\n", "unknown key"},
		{"no patterns", "schema = 1\n", "at least one [[patterns]]"},
		{"empty pattern", "schema = 1\n[[patterns]]\npattern = ''\n", "must not be empty"},
		{"invalid regex", `schema = 1` + "\n[[patterns]]\npattern = '(?=lookahead)'\n", "RE2"},
		{"pattern with no sigil source", "schema = 1\n[[patterns]]\npattern = '^x'\n", "could never yield a verdict"},
		{"skip contradicts fixed sigil", "schema = 1\n[[patterns]]\npattern = '^x'\nskip = true\nsemver_sigil = '~'\n", "contradict"},
		// A skipped commit is outside every verdict, so a warning on a skip
		// pattern would fire for nobody — refusing the combination keeps
		// "warned wherever it wins a verdict" a statement with no exceptions.
		{"skip contradicts warn", "schema = 1\n[[patterns]]\npattern = '^Merge '\nskip = true\nwarn = 'x'\n", "contradict"},
		{"empty warn", "schema = 1\n[[patterns]]\npattern = '^x'\nsemver_sigil = '='\nwarn = ''\n", "warn is empty"},
		// unlandable is the third per-pattern verdict key beside skip and
		// warn, and each pairing names two answers for one match: a skipped
		// commit lands unjudged, a fixed sigil folds, a warned one is legal
		// at every gate — all three are what unlandable refuses.
		{"skip contradicts unlandable", "schema = 1\n[[patterns]]\npattern = '^amend! '\nskip = true\nunlandable = 'x'\n", "skip = true and unlandable contradict"},
		{"fixed sigil contradicts unlandable", "schema = 1\n[[patterns]]\npattern = '^amend! '\nsemver_sigil = '~'\nunlandable = 'x'\n", "unlandable and semver_sigil"},
		{"warn contradicts unlandable", "schema = 1\n[[patterns]]\npattern = '^amend! '\nwarn = 'x'\nunlandable = 'y'\n", "unlandable and warn contradict"},
		{"empty unlandable", "schema = 1\n[[patterns]]\npattern = '^amend! '\nunlandable = ''\n", "unlandable is empty"},
		{"fixed sigil invalid", "schema = 1\n[[patterns]]\npattern = '^x'\nsemver_sigil = '+'\n", "invalid semver_sigil"},
		{"section with both axes", "schema = 1\n" + minimalPatterns + "[[note.sections]]\nsemver = 'major'\nauthor = 'x'\ntitle = 'T'\n", "exactly one"},
		{"section with no axis", "schema = 1\n" + minimalPatterns + "[[note.sections]]\ntitle = 'T'\n", "state its axis"},
		{"section bad semver value", "schema = 1\n" + minimalPatterns + "[[note.sections]]\nsemver = 'huge'\ntitle = 'T'\n", "invalid semver filter"},
		{"section missing title", "schema = 1\n" + minimalPatterns + "[[note.sections]]\nsemver = 'major'\n", "title is required"},
		// An empty exclude_authors entry is the config typo that turns the
		// authoring gate into a no-op: --message and --stdin judge under the
		// empty author (no commit exists yet), so the entry excludes every
		// message the commit-msg hook sees and a violating subject exits 0.
		{"empty exclude_authors entry", "schema = 1\nexclude_authors = ['']\n" + minimalPatterns, "exclude_authors[0] is empty"},
		{"empty exclude_authors entry beside a real one", "schema = 1\nexclude_authors = ['dependabot[bot]', '']\n" + minimalPatterns, "exclude_authors[1] is empty"},
		{"unterminated optional span", "schema = 1\n" + minimalPatterns + "[note]\nline = '- $subject$[ ($pr)'\n", "note.line: unterminated optional span"},
		{"nested optional span", "schema = 1\n" + minimalPatterns + "[note]\nline = '- $subject$[ ($pr$[ $hash]) ]'\n", "note.line: nested optional span"},
		{"optional span with nothing to resolve", "schema = 1\n" + minimalPatterns + "[note]\nline = '- $subject$[ (pull)]'\n", "note.line: optional span"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Load([]byte(c.toml))
			if err == nil {
				t.Fatalf("Load succeeded, want error containing %q", c.want)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("error = %q, want substring %q", err, c.want)
			}
		})
	}
}

// TestLoadRefusesTheRemovedCommitStyle: [commit] carries only template
// (DESIGN §2, t-85y9). The strict decoder refuses style, in either label a
// preset wrote, as it refuses any key the schema does not declare, naming its
// dotted path; the control is the same file without the line, which loads.
func TestLoadRefusesTheRemovedCommitStyle(t *testing.T) {
	const without = "schema = 1\n[commit]\ntemplate = '<:code:>[(scope)]<semver_sigil> <subject>'\n" + minimalPatterns
	if _, err := Load([]byte(without)); err != nil {
		t.Fatalf("the control does not load: %v", err)
	}
	for _, label := range []string{"gemoji", "conventional"} {
		with := strings.Replace(without, "[commit]\n", "[commit]\nstyle = \""+label+"\"\n", 1)
		_, err := Load([]byte(with))
		if err == nil {
			t.Errorf("Load accepted [commit] style = %q, want the unknown-key refusal naming commit.style", label)
			continue
		}
		if !strings.Contains(err.Error(), "unknown key commit.style (a typo, or written for another glyph version)") {
			t.Errorf("style = %q: error = %q, want it to name commit.style under the hint that names no direction", label, err)
		}
		if strings.Contains(err.Error(), "newer") {
			t.Errorf("style = %q: error = %q guesses a newer glyph, but an older one wrote this key", label, err)
		}
	}
}

// TestLoadRefusesAMiscasedKey: a key is the schema's spelling byte for byte.
// go-toml binds a key to a field without case once no tag matches it exactly
// and DisallowUnknownFields reports only a key no field claims, so at 2f9428a
// (go-toml v2.4.3, measured 2026-11-04) `Skip = true` skipped the commit,
// `[[Patterns]] PATTERN` was the grammar, `[Note] Line` rendered the body and
// `[[Packages]] PATH` declared a line — and `skip = false` followed by
// `Skip = true` read as skip (the reverse as not), the silently-misread key
// DESIGN §2 refuses. Every table the schema has, the refusal naming the key as
// written and the spelling to write, a miscased table's keys named with it,
// and the lower-case file as the control.
func TestLoadRefusesAMiscasedKey(t *testing.T) {
	const grammar = "[[patterns]]\npattern = '^(?P<subject>:[a-z]+:(\\((?P<scope>[a-z]+)\\))?(?P<semver_sigil>[=~^!%]) .+)'\n"
	for name, c := range map[string]struct{ toml, want string }{
		"schema":             {"Schema = 1\n" + grammar, "miscased key Schema (write schema)"},
		"exclude_authors":    {"schema = 1\nExclude_Authors = ['x']\n" + grammar, "miscased key Exclude_Authors (write exclude_authors)"},
		"commit table":       {"schema = 1\n[Commit]\ntemplate = 'T'\n" + grammar, "miscased key Commit (write commit)"},
		"commit.template":    {"schema = 1\n[commit]\nTemplate = 'T'\n" + grammar, "miscased key commit.Template (write template)"},
		"patterns table":     {"schema = 1\n[[Patterns]]\npattern = '^x'\nsemver_sigil = '='\n", "miscased key Patterns (write patterns)"},
		"patterns.pattern":   {"schema = 1\n[[patterns]]\nPATTERN = '^x'\nsemver_sigil = '='\n", "miscased key patterns[0].PATTERN (write pattern)"},
		"patterns.skip":      {"schema = 1\n" + grammar + "[[patterns]]\npattern = '^WIP'\nSkip = true\n", "miscased key patterns[1].Skip (write skip)"},
		"both spellings":     {"schema = 1\n" + grammar + "[[patterns]]\npattern = '^WIP'\nskip = false\nSkip = true\n", "miscased key patterns[1].Skip (write skip)"},
		"note table":         {"schema = 1\n" + grammar + "[Note]\nline = '- $subject'\n", "miscased key Note (write note)"},
		"note.line":          {"schema = 1\n" + grammar + "[note]\nLine = '- $subject'\n", "miscased key note.Line (write line)"},
		"note.draft_on_none": {"schema = 1\n" + grammar + "[note]\nDraft_On_None = true\n", "miscased key note.Draft_On_None (write draft_on_none)"},
		"note.sections":      {"schema = 1\n" + grammar + "[[note.Sections]]\nsemver = 'patch'\ntitle = 'Fixes'\n", "miscased key note.Sections (write sections)"},
		"section keys":       {"schema = 1\n" + grammar + "[[note.sections]]\nSEMVER = 'patch'\nTITLE = 'Fixes'\n", "miscased keys note.sections[0].SEMVER (write semver), note.sections[0].TITLE (write title)"},
		"note.trailers":      {"schema = 1\n" + grammar + "[[note.trailers]]\nToken = 'Why'\nname = 'why'\n", "miscased key note.trailers[0].Token (write token)"},
		"packages table":     {"schema = 1\n" + grammar + "[[Packages]]\npath = 'lib'\n", "miscased key Packages (write packages)"},
		"packages.path":      {"schema = 1\n" + grammar + "[[packages]]\nPATH = 'lib'\n", "miscased key packages[0].PATH (write path)"},
		"a miscased table's keys are named with it": {"schema = 1\n" + grammar + "[Note]\nLine = '- $subject'\n[[Note.Sections]]\nTITLE = 'Fixes'\nsemver = 'patch'\n", "miscased keys Note (write note), Note.Line (write line), Note.Sections (write sections), Note.Sections[0].TITLE (write title)"},
		// go-toml folds a non-ASCII key with strings.ToLower, which maps
		// U+0130 to `i` where strings.EqualFold does not match the two; a walker
		// that found fields through EqualFold let the dotted-I key bind and
		// walked on (measured 2026-11-08; mutation row
		// config-key-walker-skips-a-key-its-own-fold-cannot-bind). U+212A KELVIN
		// SIGN both folds reach; it is the control that a non-ASCII fold is
		// refused at all.
		"U+0130 at the top level":    {"schema = 1\n[\"commİt\"]\ntemplate = 'T'\n" + grammar, "miscased key commİt (write commit)"},
		"U+0130 in a table":          {"schema = 1\n" + grammar + "[[patterns]]\npattern = '^WIP'\n\"skİp\" = true\n", "miscased key patterns[1].skİp (write skip)"},
		"U+0130 beside the spelling": {"schema = 1\n" + grammar + "[[patterns]]\npattern = '^WIP'\nskip = false\n\"skİp\" = true\n", "miscased key patterns[1].skİp (write skip)"},
		"U+0130 as a fixed sigil":    {"schema = 1\n[[patterns]]\npattern = '^x .+'\n\"semver_sİgil\" = '!'\n", "miscased key patterns[0].semver_sİgil (write semver_sigil)"},
		"U+212A at the top level":    {"schema = 1\n" + grammar + "[[\"pacKages\"]]\npath = 'lib'\n", "miscased key pacKages (write packages)"},
		"U+212A in a table":          {"schema = 1\n" + grammar + "[[patterns]]\npattern = '^WIP'\n\"sKip\" = true\n", "miscased key patterns[1].sKip (write skip)"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte(c.toml))
			if err == nil {
				t.Fatalf("Load accepted a miscased key:\n%s", c.toml)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("error = %q, want substring %q", err, c.want)
			}
		})
	}
	control := "schema = 1\nexclude_authors = ['x']\n[commit]\ntemplate = 'T'\n" + grammar +
		"[[patterns]]\npattern = '^WIP'\nskip = true\n[note]\nline = '- $subject'\ndraft_on_none = true\n" +
		"[[note.sections]]\nsemver = 'patch'\ntitle = 'Fixes'\n[[note.trailers]]\ntoken = 'Why'\nname = 'why'\n[[packages]]\npath = 'lib'\n"
	if _, err := Load([]byte(control)); err != nil {
		t.Fatalf("the file in the schema's own spelling does not load: %v", err)
	}
}

func TestLoadFileMissing(t *testing.T) {
	_, err := LoadFile(filepath.Join(t.TempDir(), "glyph.toml"))
	if err == nil {
		t.Fatalf("LoadFile on a missing path succeeded")
	}
	if !os.IsNotExist(unwrapAll(err)) {
		t.Errorf("error should preserve os.IsNotExist: %v", err)
	}
}

// TestLoadFileRefusesWhatIsNotARegularFile: a path that holds something other
// than a regular file is answered from StatFile alone — typed, the path named
// once, and never opened. Before the stat a directory came back as
// os.ReadFile's EISDIR under a second copy of the path ("read <p>: read <p>:
// is a directory"), and a named pipe blocked LoadFile for good, because
// open(2) on a FIFO waits for a writer (t-zvax, measured at ec53ed3). A link
// os.Stat cannot follow is the link observed by os.Lstat. Read through os.Stat
// alone (mutation row config-stat-reads-a-broken-link-as-missing-or-unreadable
// restores it), one to nothing comes back as a missing file, and one to
// itself, through a file or to an over-long name as a stat the filesystem
// refused. The call runs under a deadline so that regression fails here
// instead of hanging the package until go test's -timeout; on the deadline the
// blocked goroutine is left on a FIFO inside t.TempDir that nothing will ever
// open for writing. The rows are testutil.NotAFileShapes' plus each one's
// mode, copied: config's internal tests cannot import testutil, which imports
// config.
func TestLoadFileRefusesWhatIsNotARegularFile(t *testing.T) {
	for _, c := range []struct {
		shape, kind string
		mode        fs.FileMode
		stage       func(path string) error
	}{
		{"a directory", "a directory", fs.ModeDir, func(p string) error { return os.Mkdir(p, 0o700) }},
		{"a named pipe", "a named pipe", fs.ModeNamedPipe, func(p string) error { return syscall.Mkfifo(p, 0o600) }},
		{"a link to nothing", "a broken symbolic link", fs.ModeSymlink, func(p string) error {
			return os.Symlink("nowhere.toml", p)
		}},
		{"a link to itself", "a broken symbolic link", fs.ModeSymlink, func(p string) error {
			return os.Symlink(filepath.Base(p), p)
		}},
		{"a link through a file", "a broken symbolic link", fs.ModeSymlink, func(p string) error {
			if err := os.WriteFile(filepath.Join(filepath.Dir(p), "shared.toml"), nil, 0o600); err != nil {
				return err
			}
			return os.Symlink("shared.toml/glyph.toml", p)
		}},
		// One component past NAME_MAX (255): os.Lstat sees the link, and
		// os.Stat through it fails ENAMETOOLONG.
		{"a link to an over-long name", "a broken symbolic link", fs.ModeSymlink, func(p string) error {
			return os.Symlink(strings.Repeat("a", 300), p)
		}},
	} {
		t.Run(c.shape, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "glyph.toml")
			if err := c.stage(path); err != nil {
				t.Fatalf("staging %s at %s: %v", c.kind, path, err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := LoadFile(path)
				done <- err
			}()
			var err error
			select {
			case err = <-done:
			case <-time.After(10 * time.Second):
				t.Fatalf("LoadFile on %s has not returned after 10s: it opened the path, and open(2) on a named pipe blocks until a writer appears", c.kind)
			}
			nf, ok := errors.AsType[*NotAFileError](err)
			if !ok {
				t.Fatalf("LoadFile on %s = %v (%T), want a *NotAFileError — the callers branch on the type", c.kind, err, err)
			}
			if nf.path != path || nf.mode != c.mode {
				t.Errorf("NotAFileError = {%q, %v}, want {%q, %v}", nf.path, nf.mode, path, c.mode)
			}
			if want := path + " is " + c.kind + ", not a regular file"; err.Error() != want {
				t.Errorf("error = %q, want %q — the path named once, then what is there", err, want)
			}
		})
	}
}

// TestNotAFileErrorNamesEachKind holds the phrase every caller embeds to the
// type bits StatFile reports, the two kinds the loader test above does not
// stage (a socket, a device) included.
func TestNotAFileErrorNamesEachKind(t *testing.T) {
	for mode, want := range map[fs.FileMode]string{
		fs.ModeDir:                        "a directory",
		fs.ModeNamedPipe:                  "a named pipe",
		fs.ModeSocket:                     "a socket",
		fs.ModeDevice:                     "a device",
		fs.ModeDevice | fs.ModeCharDevice: "a device",
		fs.ModeSymlink:                    "a broken symbolic link",
		fs.ModeIrregular:                  "a file of unknown type",
	} {
		if got := (&NotAFileError{mode: mode}).Kind(); got != want {
			t.Errorf("Kind() for %v = %q, want %q", mode, got, want)
		}
	}
}

// TestLoadFileNamesAnUnreadablePathOnce: a read the filesystem refuses comes
// back as os.ReadFile's own *fs.PathError, which already names the operation
// and the path. Re-wrapped, every verdict command's refusal and doctor's
// observation printed the path twice ("read <p>: open <p>: permission denied",
// measured at ec53ed3) behind an unchanged exit code and status, so nothing
// but this test sees it come back.
func TestLoadFileNamesAnUnreadablePathOnce(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root, where an unreadable file does not exist")
	}
	path := filepath.Join(t.TempDir(), "glyph.toml")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatalf("staging the refused read: %v", err)
	}
	_, err := LoadFile(path)
	if _, ok := errors.AsType[*fs.PathError](err); !ok || !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("LoadFile on a mode-000 glyph.toml = %v (%T), want the *fs.PathError of a refused read", err, err)
	}
	if n := strings.Count(err.Error(), path); n != 1 {
		t.Errorf("error = %q names the path %d times, want once", err, n)
	}
}

// TestLoadFileKeepsALinkItMayNotFollowUnreadable: a link os.Stat cannot follow
// for a permission is no broken link — where it leads was never observed — so
// it stays the *fs.PathError of a stat the filesystem refused (the verdict
// commands' 4, doctor's unknown and its permissions fix), never the
// NotAFileError a dangling or looping link gets with its remove-it remedy.
// That error is os.Stat's own and already names the path, so StatFile hands
// it over as it is. Wrapped again, lint, bump, doctor and init print the path
// twice behind exit codes and a status no other test reads differently
// (mutation row config-stat-names-the-path-twice wraps it as "stat <p>: %w"),
// as ec53ed3's loader did through os.ReadFile's re-wrap.
func TestLoadFileKeepsALinkItMayNotFollowUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root, where a mode-000 directory does not stop the stat")
	}
	dir := t.TempDir()
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "glyph.toml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatalf("staging the refused stat: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	path := filepath.Join(dir, "glyph.toml")
	if err := os.Symlink(filepath.Join("locked", "glyph.toml"), path); err != nil {
		t.Fatal(err)
	}
	_, err := LoadFile(path)
	if _, ok := errors.AsType[*fs.PathError](err); !ok || !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("LoadFile through a link into a mode-000 directory = %v (%T), want the *fs.PathError of a "+
			"refused stat — where the link leads was never observed", err, err)
	}
	if n := strings.Count(err.Error(), path); n != 1 {
		t.Errorf("error = %q names the path %d times, want once", err, n)
	}
}

// TestLoadFileFollowsASymlinkToAFile: the type check is os.Stat's, which
// follows symlinks, so a glyph.toml linking to a regular file keeps loading
// — an Lstat there would refuse every such checkout.
//
// bite-exempt: a positive control by definition. It holds the refusal above to
// what is AT the path once links are followed, which the tree already loads.
func TestLoadFileFollowsASymlinkToAFile(t *testing.T) {
	dir := t.TempDir()
	data, ok := Preset("gemoji")
	if !ok {
		t.Fatalf("Preset(gemoji) missing")
	}
	if err := os.WriteFile(filepath.Join(dir, "shared.toml"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "glyph.toml")
	if err := os.Symlink("shared.toml", path); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile through a symlink to a regular file: %v", err)
	}
	if len(cfg.Patterns) == 0 {
		t.Errorf("the linked preset loaded with no patterns")
	}
}

func unwrapAll(err error) error {
	for {
		type unwrapper interface{ Unwrap() error }
		u, ok := err.(unwrapper)
		if !ok {
			return err
		}
		err = u.Unwrap()
	}
}

func TestParseSigil(t *testing.T) {
	cases := []struct {
		in   string
		want Sigil
	}{
		{"=", SigilNone},
		{"~", SigilPatch},
		{"^", SigilMinor},
		{"!", SigilMajor},
		{"%", SigilPromote},
	}
	for _, c := range cases {
		got, err := parseSigil(c.in)
		if err != nil {
			t.Fatalf("parseSigil(%q): %v", c.in, err)
		}
		if got != c.want {
			t.Errorf("parseSigil(%q) = %v, want %v", c.in, got, c.want)
		}
	}
	const alphabet = "= none / ~ patch / ^ minor / ! major / % promote to 1.0.0"
	for _, bad := range []string{"", "+", "==", "≈", "major"} {
		if _, err := parseSigil(bad); err == nil {
			t.Errorf("parseSigil(%q) succeeded, want error", bad)
		} else if !strings.Contains(err.Error(), alphabet) {
			t.Errorf("parseSigil(%q) = %v, want the error to give each sigil its level (%q)", bad, err, alphabet)
		}
	}
}
