package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/akira-toriyama/glyph/v8/internal/testutil"
)

// racingRelease is one release on racingServer.
type racingRelease struct {
	id        int
	tag       string
	draft     bool
	published string // published_at
	name      string // tag_name as GitHub answers it, when it is not tag
}

func (r *racingRelease) json() string {
	name := r.tag
	if r.name != "" {
		name = r.name
	}
	return fmt.Sprintf(`{"id":%d,"tag_name":%q,"draft":%t,"published_at":%q,"html_url":"https://github.example/releases/%d"}`, r.id, name, r.draft, r.published, r.id)
}

// racingServer is a releases surface whose drafts a human publishes while the
// run is under way. It keeps the state the canned releaseHandler does not have,
// and it answers a write over a published release as GitHub was measured to on
// 2026-12-22 (DESIGN §4, "Every write to a draft reads the draft first").
type racingServer struct {
	releases []*racingRelease
	// publish names the release a human publishes at an event. Events are
	// "after LIST", and "before PATCH 50" or "before DELETE 50" for the moment
	// between glyph's read of release 50 and its write.
	publish map[string]int
	// tear publishes the release while that PATCH is being worked on: the
	// release loses its tag name, and a PATCH that moves the tag has its own cut.
	tear int
	// lose answers the first PATCH or DELETE of a release 503, unapplied.
	lose map[string]bool
	// tags is every tag GitHub holds; a publish cuts one.
	tags []string
	// writes is what glyph sent, in order.
	writes []string
}

func (s *racingServer) at(event string) {
	if id, ok := s.publish[event]; ok {
		delete(s.publish, event)
		s.press(s.find(id))
	}
}

func (s *racingServer) press(r *racingRelease) {
	r.draft, r.published = false, "2026-12-22T00:00:00Z"
	s.tags = append(s.tags, r.tag)
}

func (s *racingServer) find(id int) *racingRelease {
	for _, r := range s.releases {
		if r.id == id {
			return r
		}
	}
	return nil
}

func (s *racingServer) start(t *testing.T, walk map[string]string) {
	t.Helper()
	walkGET := walkHandler(t, walk)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tag, ok := strings.CutPrefix(r.URL.Path, tagRefPath); ok {
			if !slices.Contains(s.tags, tag) {
				http.NotFound(w, r)
				return
			}
			fmt.Fprintf(w, `{"ref":"refs/tags/%s"}`, tag)
			return
		}
		if r.URL.Path == releasesPath && r.Method == http.MethodGet {
			listed := make([]string, len(s.releases))
			for i, rel := range s.releases {
				listed[i] = rel.json()
			}
			fmt.Fprint(w, "["+strings.Join(listed, ",")+"]")
			s.at("after LIST")
			return
		}
		tail, ok := strings.CutPrefix(r.URL.Path, releasesPath)
		if !ok {
			walkGET(w, r)
			return
		}
		if r.Method == http.MethodPost {
			s.writes = append(s.writes, "POST")
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"id":900,"tag_name":"v","draft":true,"html_url":"u"}`)
			return
		}
		id, _ := strconv.Atoi(strings.TrimPrefix(tail, "/"))
		event := fmt.Sprintf("%s %d", r.Method, id)
		if r.Method != http.MethodGet {
			s.at("before " + event)
		}
		rel := s.find(id)
		if rel == nil {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet:
			fmt.Fprint(w, rel.json())
			return
		case http.MethodPatch:
			var body struct {
				Tag   string `json:"tag_name"`
				Draft *bool  `json:"draft"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("PATCH body is not JSON: %v", err)
			}
			sent := "unsent"
			if body.Draft != nil {
				sent = strconv.FormatBool(*body.Draft)
			}
			s.writes = append(s.writes, fmt.Sprintf("%s tag=%s draft=%s", event, body.Tag, sent))
			if !s.lost(w, event) {
				was := rel.tag
				if rel.tag != body.Tag && !rel.draft && body.Draft == nil {
					s.tags = append(s.tags, body.Tag)
				}
				rel.tag = body.Tag
				if body.Draft != nil {
					rel.draft = *body.Draft
				}
				fmt.Fprint(w, rel.json())
				if s.tear == id {
					if rel.tag != was {
						s.tags = append(s.tags, was)
					}
					s.press(rel)
					rel.name = "untagged-41b08515b556cee6ba63"
				}
			}
		case http.MethodDelete:
			s.writes = append(s.writes, event)
			if !s.lost(w, event) {
				s.releases = slices.DeleteFunc(s.releases, func(r *racingRelease) bool { return r.id == id })
				w.WriteHeader(http.StatusNoContent)
			}
		}
	}))
	t.Cleanup(srv.Close)
	usePR(t, srv)
}

func (s *racingServer) lost(w http.ResponseWriter, event string) bool {
	if !s.lose[event] {
		return false
	}
	delete(s.lose, event)
	w.Header().Set("Retry-After", "0")
	w.WriteHeader(http.StatusServiceUnavailable)
	return true
}

func draftOf(id int, tag string) *racingRelease { return &racingRelease{id: id, tag: tag, draft: true} }

// TestReleaseLeavesADraftPublishedAfterTheListing: the run chooses its drafts
// off one listing and writes them later, by id. A human who presses Publish in
// between has made a release, and no write of the run's may land on it: an
// update carrying `draft: true` took it off the page again, and a delete took
// it away, each on a run that called it a draft (t-f92j; both measured on
// glyph-livefire, 2026-12-22).
//
// An update that finds its draft published fails the run (4): the line has no
// draft for what the run read. A delete that finds it published has nothing
// left to clear away, so it warns, and the exit code stays the verdict's.
func TestReleaseLeavesADraftPublishedAfterTheListing(t *testing.T) {
	for name, tc := range map[string]struct {
		walk func(*testing.T) map[string]string
		srv  racingServer
		code int
		// writes is every write the run may make.
		writes []string
		says   []string
	}{
		"the rolling draft": {
			oneFixWalk, racingServer{releases: []*racingRelease{draftOf(50, "v0.1.1")}, publish: map[string]int{"after LIST": 50}},
			4, nil, []string{"::error::", "was published as v0.1.1 (release id 50)", "did not write to it", "Run release again from a checkout that has the new tag"},
		},
		"the rolling draft, whose tag was to move": {
			oneFixWalk, racingServer{releases: []*racingRelease{draftOf(50, "v0.0.9")}, publish: map[string]int{"after LIST": 50}},
			4, nil, []string{"was published as v0.0.9 (release id 50)", "did not write to it"},
		},
		"the rolling draft, between a lost write and its re-send": {
			oneFixWalk, racingServer{releases: []*racingRelease{draftOf(50, "v0.1.1")}, publish: map[string]int{"before PATCH 50": 50}, lose: map[string]bool{"PATCH 50": true}},
			4, []string{"PATCH 50 tag=v0.1.1 draft=unsent"}, []string{"was published as v0.1.1 (release id 50)", "stays published"},
		},
		"a residual draft": {
			noneWalk, racingServer{releases: []*racingRelease{draftOf(50, "v0.1.1")}, publish: map[string]int{"after LIST": 50}},
			1, nil, []string{"::warning::", "was published as v0.1.1 (release id 50)", "left as it is"},
		},
		"a residual draft, between a lost delete and its re-send": {
			noneWalk, racingServer{releases: []*racingRelease{draftOf(50, "v0.1.1")}, publish: map[string]int{"before DELETE 50": 50}, lose: map[string]bool{"DELETE 50": true}},
			1, []string{"DELETE 50"}, []string{"::warning::", "left as it is"},
		},
		"a stale draft, beside the one the run keeps": {
			oneFixWalk, racingServer{releases: []*racingRelease{draftOf(11, "v0.1.1"), draftOf(12, "v0.1.0-rc.1"), draftOf(13, "v0.0.9")}, publish: map[string]int{"before PATCH 11": 13}},
			0, []string{"PATCH 11 tag=v0.1.1 draft=unsent"}, []string{"::warning::", "was published as v0.0.9 (release id 13)", "left as it is"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			tc.srv.start(t, tc.walk(t))
			code, _, stderr := runGlyph(t, "release")
			if code != tc.code {
				t.Errorf("exit %d, want %d\n%s", code, tc.code, stderr)
			}
			if !slices.Equal(tc.srv.writes, tc.writes) {
				t.Errorf("writes = %q, want %q", tc.srv.writes, tc.writes)
			}
			for _, want := range tc.says {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr does not say %q:\n%s", want, stderr)
				}
			}
			if strings.Contains(stderr, "discarded") {
				t.Errorf("a release left standing is reported as discarded:\n%s", stderr)
			}
			for _, r := range tc.srv.releases {
				if r.published != "" && r.draft {
					t.Errorf("release %d was published and is a draft again", r.id)
				}
			}
		})
	}
}

// TestReleaseAnswersForAPublishItsWriteMet: the read ahead of a write leaves
// one round trip open, and GitHub takes no precondition that would close it
// (DESIGN §4). So the write itself has to do no harm there where it can, and
// the run has to say what happened: exit 4, the tag, and the command that
// repairs what GitHub was left with.
func TestReleaseAnswersForAPublishItsWriteMet(t *testing.T) {
	const repair = "gh api -X PATCH repos/akira-toriyama/glyph/releases/50 -f tag_name="
	for name, tc := range map[string]struct {
		srv    racingServer
		writes []string
		draft  bool // whether the release ends as a draft
		tags   []string
		says   []string
	}{
		// `draft` left out leaves the release as the human made it.
		"a write that keeps the tag leaves the release published": {
			racingServer{releases: []*racingRelease{draftOf(50, "v0.1.1")}, publish: map[string]int{"before PATCH 50": 50}},
			[]string{"PATCH 50 tag=v0.1.1 draft=unsent"}, false, []string{"v0.1.1"},
			[]string{"was published as v0.1.1 (release id 50)", "stays published", "name changes the tag does not hold"},
		},
		// Left out here, it would cut v0.1.1, which nobody pressed Publish for.
		"a write that moves the tag cuts none": {
			racingServer{releases: []*racingRelease{draftOf(50, "v0.0.9")}, publish: map[string]int{"before PATCH 50": 50}},
			[]string{"PATCH 50 tag=v0.1.1 draft=true"}, true, []string{"v0.0.9"},
			[]string{"was published as v0.0.9 (release id 50)", "made it a draft again", "before the next release run", repair + "v0.0.9 -F draft=false"},
		},
		"a release that lost its tag name is named with its repair": {
			racingServer{releases: []*racingRelease{draftOf(50, "v0.1.1")}, tear: 50},
			[]string{"PATCH 50 tag=v0.1.1 draft=unsent"}, false, []string{"v0.1.1"},
			[]string{"was published as v0.1.1 (release id 50)", "lost its tag name", repair + "v0.1.1`"},
		},
		"a tag nobody published is named too": {
			racingServer{releases: []*racingRelease{draftOf(50, "v0.0.9")}, tear: 50},
			[]string{"PATCH 50 tag=v0.1.1 draft=true"}, false, []string{"v0.0.9", "v0.1.1"},
			[]string{"was published as v0.0.9 (release id 50)", repair + "v0.0.9`", "The tag v0.1.1 was cut with it", "gh api -X DELETE repos/akira-toriyama/glyph/git/refs/tags/v0.1.1"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			tc.srv.start(t, oneFixWalk(t))
			code, stdout, stderr := runGlyph(t, "release")
			if code != 4 || stdout != "" {
				t.Errorf("exit %d with stdout %q, want 4 and nothing\n%s", code, stdout, stderr)
			}
			if !slices.Equal(tc.srv.writes, tc.writes) {
				t.Errorf("writes = %q, want %q", tc.srv.writes, tc.writes)
			}
			if got := tc.srv.find(50).draft; got != tc.draft {
				t.Errorf("the release ends with draft=%t, want %t", got, tc.draft)
			}
			if !slices.Equal(tc.srv.tags, tc.tags) {
				t.Errorf("GitHub holds the tags %q, want %q", tc.srv.tags, tc.tags)
			}
			for _, want := range append(tc.says, "Run release again from a checkout that has the new tag") {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr does not say %q:\n%s", want, stderr)
				}
			}
		})
	}
}

// TestReleaseTellsAPublishItsDeleteTookAway: a publish that lands between the
// read and the DELETE goes with the release, and GitHub's 204 is the one it
// gives for a draft. What is left of it is the tag, which a draft does not
// have. A tag the checkout already holds is no sign of it: a tag cut by hand
// leaves the draft for this very delete, and a lookup that fails is no answer.
func TestReleaseTellsAPublishItsDeleteTookAway(t *testing.T) {
	publish := func() map[string]int { return map[string]int{"before DELETE 50": 50} }
	for name, tc := range map[string]struct {
		srv   racingServer
		walk  func(*testing.T) map[string]string
		held  string // a tag the checkout holds
		code  int
		tells bool
	}{
		"a residual draft":                {racingServer{releases: []*racingRelease{draftOf(50, "v0.1.1")}, publish: publish()}, noneWalk, "", 4, true},
		"a stale draft":                   {racingServer{releases: []*racingRelease{draftOf(11, "v0.1.1"), draftOf(50, "v0.0.9")}, publish: publish()}, oneFixWalk, "", 4, true},
		"two residual drafts":             {racingServer{releases: []*racingRelease{draftOf(50, "v0.1.1"), draftOf(60, "v0.1.2")}, publish: map[string]int{"before DELETE 50": 50, "before DELETE 60": 60}}, noneWalk, "", 4, true},
		"no publish at all":               {racingServer{releases: []*racingRelease{draftOf(50, "v0.1.1")}}, noneWalk, "", 1, false},
		"a tag cut by hand and fetched":   {racingServer{releases: []*racingRelease{draftOf(50, "v0.0.9")}, tags: []string{"v0.0.9"}}, noneWalk, "v0.0.9", 1, false},
		"a stale draft beside a hand cut": {racingServer{releases: []*racingRelease{draftOf(11, "v0.1.1"), draftOf(50, "v0.0.9")}, tags: []string{"v0.0.9"}}, oneFixWalk, "v0.0.9", 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			walk := tc.walk(t)
			if tc.held != "" {
				testutil.Git(t, ".", "akira-toriyama", "tag", tc.held, "HEAD~1")
			}
			tc.srv.start(t, walk)
			code, _, stderr := runGlyph(t, "release")
			if code != tc.code {
				t.Errorf("exit %d, want %d\n%s", code, tc.code, stderr)
			}
			if told := strings.Contains(stderr, "the published release went with it"); told != tc.tells {
				t.Errorf("stderr tells of a lost release: %t, want %t\n%s", told, tc.tells, stderr)
			}
			for _, tag := range tc.srv.tags {
				if tc.tells && !strings.Contains(stderr, fmt.Sprintf("git checkout %[1]s`, then `glyph notes --since-tag=below:%[1]s | gh release create %[1]s --repo akira-toriyama/glyph --verify-tag", tag)) {
					t.Errorf("stderr does not say how to create %s again:\n%s", tag, stderr)
				}
			}
			if !slices.Contains(tc.srv.writes, "DELETE 50") || tc.srv.find(50) != nil {
				t.Errorf("writes = %q: the delete under test never ran", tc.srv.writes)
			}
		})
	}
}

// TestReleasePackagesASecondLinePublishedMeanwhile: under [[packages]] the
// lines are written one after another, so the last one's draft waits longest.
// The lines already written stand, and the run says how many.
func TestReleasePackagesASecondLinePublishedMeanwhile(t *testing.T) {
	dir, _ := packagesRepo(t)
	_, routes := squashAcrossLines(t, dir)
	t.Chdir(dir)
	srv := racingServer{releases: []*racingRelease{draftOf(51, "haiku/v0.2.0"), draftOf(52, "curry/v0.1.1")}, publish: map[string]int{"before PATCH 51": 52}}
	srv.start(t, routes)

	code, _, stderr := runGlyph(t, "release")
	if code != 4 {
		t.Errorf("exit %d, want 4\n%s", code, stderr)
	}
	if want := []string{"PATCH 51 tag=haiku/v0.2.0 draft=unsent"}; !slices.Equal(srv.writes, want) {
		t.Errorf("writes = %q, want %q", srv.writes, want)
	}
	for _, want := range []string{"1 line(s) were written before this failure and stand", "was published as curry/v0.1.1 (release id 52)"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr does not say %q:\n%s", want, stderr)
		}
	}
}
