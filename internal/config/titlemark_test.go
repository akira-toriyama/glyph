package config

import "testing"

// presetConfig loads one of the two shipped presets.
func presetConfig(t *testing.T, name string) *Config {
	t.Helper()
	data, ok := Preset(name)
	if !ok {
		t.Fatalf("%s preset missing", name)
	}
	cfg, err := Load(data)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return cfg
}

// TestSigilSiteUnderTheShippedPresets pins where a title's sigil is written
// under each preset, and the titles that have no such byte (DESIGN §6, "A
// pull title's sigil is computed from the pull's commits"). The title mark
// counts only where a pattern would capture a sigil: a `?` in the subject is
// prose, the full-width `？` is no mark, and a title a pattern claims another
// way — the revert of a `=` commit by its fixed sigil, a merge as a skip, a
// fixup! as unlandable — has no byte to write, mark or no mark.
func TestSigilSiteUnderTheShippedPresets(t *testing.T) {
	type row struct {
		title string
		// at is the site's byte offset, -1 for a title that has none.
		at     int
		marked bool
		sigil  Sigil
	}
	for preset, rows := range map[string][]row{
		"gemoji": {
			{":sparkles:(cli)? add the thing", 15, true, 0},
			{":sparkles:? add the thing", 10, true, 0},
			{":sparkles:(cli)^ add the thing", 15, false, SigilMinor},
			{":sparkles:(cli)^ why? because", 15, false, SigilMinor},
			{":sparkles:(cli)? why? because", 15, true, 0},
			{`Revert ":bug:(cli)~ fix a crash"`, 18, false, SigilPatch},
			{"add a menu? maybe", -1, false, 0},
			{":sparkles:(cli)？ add the thing", -1, false, 0},
			{":sparkles:(cli) add the thing", -1, false, 0},
			{`Revert ":memo:= add a README"`, -1, false, 0},
			{`Revert ":memo:? add a README"`, -1, false, 0},
			{"Merge branch 'main' into topic?", -1, false, 0},
			{"fixup! :bug:? fix a crash", -1, false, 0},
		},
		"conventional": {
			{"feat(cli)?: add the thing", 9, true, 0},
			{"feat?: add the thing", 4, true, 0},
			{"feat(cli)^: add the thing", 9, false, SigilMinor},
			{"feat(cli)^: why? because", 9, false, SigilMinor},
			{"feat(cli): add the thing?", -1, false, 0},
			{"feat(cli)？: add the thing", -1, false, 0},
		},
	} {
		cfg := presetConfig(t, preset)
		for _, r := range rows {
			t.Run(preset+"/"+r.title, func(t *testing.T) {
				site, ok := cfg.SigilSite(r.title)
				if r.at < 0 {
					if ok {
						t.Fatalf("SigilSite = %+v, want none: this title has no byte a computed sigil can be written to", site)
					}
					return
				}
				if !ok || site.At != r.at || site.Marked != r.marked || (!r.marked && site.Sigil != r.sigil) {
					t.Fatalf("SigilSite = %+v ok=%v, want at %d marked=%v sigil %q", site, ok, r.at, r.marked, r.sigil)
				}
			})
		}
	}
}

// TestSigilSiteIsThePatternFilesNotThePresets: where a sigil sits is the
// pattern file's to decide (DESIGN §2, "The alphabet is fixed in the
// binary"), so the site is found by asking Match and never by a position the
// binary knows. An unanchored pattern that reads its sigil mid-title puts the
// site there, past a `?` that is prose; and a pattern loose enough to capture
// the mark itself — Match's error for the title as written — still has its
// title read as marked.
func TestSigilSiteIsThePatternFilesNotThePresets(t *testing.T) {
	t.Run("the mark is the ? a pattern would capture, not the first one", func(t *testing.T) {
		cfg := mustLoad(t, "schema = 1\n[[patterns]]\npattern = ':[a-z]+:(?P<semver_sigil>[=~^!%]) '\n")
		site, ok := cfg.SigilSite("why? :bug:? fix a crash")
		if !ok || !site.Marked || site.At != 10 {
			t.Fatalf("SigilSite = %+v ok=%v, want the mark at 10 — the ? at 3 is prose no pattern captures a sigil at", site, ok)
		}
	})
	t.Run("a pattern that captures the mark itself", func(t *testing.T) {
		cfg := mustLoad(t, "schema = 1\n[[patterns]]\npattern = '^(?P<semver_sigil>.) '\n")
		if _, err := cfg.Match("? fix a crash"); err == nil {
			t.Fatal("control: this pattern must capture the ? and Match must refuse it as outside the alphabet")
		}
		site, ok := cfg.SigilSite("? fix a crash")
		if !ok || !site.Marked || site.At != 0 {
			t.Fatalf("SigilSite = %+v ok=%v, want the mark at 0", site, ok)
		}
	})
	t.Run("a ? whose replacement only lets another capture match is prose", func(t *testing.T) {
		// The subject may hold no ?, so the title is unclaimed as written, and
		// claimed once the ? at 10 is any sigil — by the capture at 5, which
		// is not that byte (mutation row
		// title-mark-read-where-no-sigil-is-captured).
		cfg := mustLoad(t, "schema = 1\n[[patterns]]\npattern = '^:[a-z]+:(?P<semver_sigil>[=~^!%]) [^?]+$'\n")
		if site, ok := cfg.SigilSite(":bug:~ fix? a crash"); ok {
			t.Fatalf("SigilSite = %+v, want none: no pattern captures a sigil at the ?, so a sigil written there lands in the subject", site)
		}
	})
	t.Run("a title a fixed-sigil pattern claims has no site, ? or not", func(t *testing.T) {
		cfg := mustLoad(t, "schema = 1\n[[patterns]]\npattern = '^chore'\nsemver_sigil = '='\n\n[[patterns]]\npattern = '^(?P<semver_sigil>[=~^!%]) '\n")
		if site, ok := cfg.SigilSite("chore? tidy up"); ok {
			t.Fatalf("SigilSite = %+v, want none: patterns[0] claims the title as written, with its fixed sigil", site)
		}
	})
}

// TestWithSigilWritesOnlyATitleThePatternFileReads: the computed sigil goes
// into the site's one byte, over a mark or over the sigil written there, and
// nothing else of the title moves — the scope stays. The write is refused
// when the title so written is not the file's: under the presets a revert's
// quotes do not admit `=`, and a `^` there is the revert of a feature, which
// the presets refuse to land.
func TestWithSigilWritesOnlyATitleThePatternFileReads(t *testing.T) {
	cfg := presetConfig(t, "gemoji")
	for _, r := range []struct {
		title string
		s     Sigil
		want  string
		ok    bool
	}{
		{":sparkles:(cli)? add the thing", SigilMinor, ":sparkles:(cli)^ add the thing", true},
		{":sparkles:(cli)= add the thing", SigilMajor, ":sparkles:(cli)! add the thing", true},
		{":sparkles:(cli)! add the thing", SigilNone, ":sparkles:(cli)= add the thing", true},
		{":sparkles:? add the thing?", SigilPromote, ":sparkles:% add the thing?", true},
		{`Revert ":bug:(cli)~ fix a crash"`, SigilMajor, `Revert ":bug:(cli)! fix a crash"`, true},
		{`Revert ":bug:(cli)~ fix a crash"`, SigilMinor, "", false},
		{`Revert ":bug:(cli)~ fix a crash"`, SigilNone, "", false},
	} {
		t.Run(r.title+" "+r.s.String(), func(t *testing.T) {
			site, ok := cfg.SigilSite(r.title)
			if !ok {
				t.Fatalf("SigilSite found no site in %q", r.title)
			}
			got, ok := cfg.WithSigil(r.title, site, r.s)
			if ok != r.ok || (ok && got != r.want) {
				t.Fatalf("WithSigil(%q, %s) = %q ok=%v, want %q ok=%v", r.title, r.s, got, ok, r.want, r.ok)
			}
		})
	}
}
