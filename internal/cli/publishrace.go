package cli

// What a release run says and returns when a human publishes one of its drafts
// while it is under way. internal/github reports the fact; the policy for each
// write is here (DESIGN §4, "Every write to a draft reads the draft first" and
// the decisions after it).

import (
	"context"
	"errors"
	"fmt"

	"github.com/akira-toriyama/glyph/v8/internal/core"
	"github.com/akira-toriyama/glyph/v8/internal/draftplan"
	"github.com/akira-toriyama/glyph/v8/internal/github"
	"github.com/akira-toriyama/glyph/v8/internal/gitsource"
)

// publishedUpsert words an update that met a publish (github.PublishedError)
// and passes every other failure through. All of them are exit 4, as the
// published floor answers a publish the listing already showed: the line has no
// draft for what this run read, and a green run would let the caller's next
// step act as if it had. newTag is the tag the update carried.
func publishedUpsert(ctx context.Context, gh *github.Client, owner, repo, newTag string, err error) error {
	pe, ok := errors.AsType[*github.PublishedError](err)
	if !ok {
		return err
	}
	const again = "Run release again from a checkout that has the new tag (re-running the workflow checks it out): it counts from there"
	published := fmt.Sprintf("the rolling draft was published as %s (release id %d)", pe.Tag, pe.ID)
	patch := fmt.Sprintf("gh api -X PATCH repos/%s/%s/releases/%d -f tag_name=%s", owner, repo, pe.ID, pe.Tag)
	const notes = "Its notes can be this run's and name changes the tag does not hold: read them, and edit them if they do."

	msg := ""
	switch pe.Outcome {
	case github.LeftAlone:
		return core.APIf("%s after this run read the releases, so the run did not write to it, and no draft holds what has landed since. %s", published, again)
	case github.Rewritten:
		msg = fmt.Sprintf("%s while this run was writing it, and stays published. %s", published, notes)
	case github.Unpublished:
		msg = fmt.Sprintf("%s while this run was writing it, and the write made it a draft again: its page answers 404, and the tag stands. Publish it again before the next release run, which would turn it into the next draft: `%s -F draft=false`. %s", published, patch, notes)
	case github.Untagged:
		msg = fmt.Sprintf("%s while this run was writing it, and the release lost its tag name: it is published, and GitHub finds no release for the tag, which stands. Give the name back: `%s`. %s", published, patch, notes)
	}
	// GitHub, working on a publish and on a write that moves the tag at once, can
	// cut both tags (measured, DESIGN §4). A lookup that fails is no answer.
	if newTag != pe.Tag {
		if cut, _ := gh.TagExists(ctx, owner, repo, newTag); cut {
			msg += fmt.Sprintf(" The tag %s was cut with it, and nobody published that version: delete it before the next release run counts from it (`gh api -X DELETE repos/%s/%s/git/refs/tags/%s`).", newTag, owner, repo, newTag)
		}
	}
	return core.APIf("%s %s", msg, again)
}

// sparedPublished reports whether err is a delete that met a published release
// (github.PublishedError), and warns that the release stands. It is no failure
// on either delete path: the draft the run meant to clear away is not there any
// more, so nothing is left for a later run to converge.
func sparedPublished(err error) bool {
	pe, ok := errors.AsType[*github.PublishedError](err)
	if ok {
		warnf("the draft this run was about to delete was published as %s (release id %d) after the run read the releases — left as it is", pe.Tag, pe.ID)
	}
	return ok
}

// deletedPublished answers for the publish github.DeleteRelease cannot see: one
// that lands between its read and its DELETE goes with the release, and GitHub
// answers 204 as for any draft. A draft has no tag, so a tag of its name that
// GitHub holds and this checkout does not was cut while the run was under way,
// and that is exit 4. One the checkout holds says nothing — a tag cut by hand
// leaves the draft behind for this very delete — and a lookup that fails is no
// answer. An interrupt goes out.
func deletedPublished(ctx context.Context, gh *github.Client, owner, repo string, d draftplan.Draft) error {
	held, err := gitsource.Checkout{Dir: "."}.IsTag(ctx, d.TagName)
	cut := false
	if err == nil && !held {
		cut, err = gh.TagExists(ctx, owner, repo, d.TagName)
	}
	if core.IsInterrupted(err) {
		return err
	}
	if !cut {
		return nil
	}
	return core.APIf("the draft %s (release id %d) was deleted while its tag was being cut. If a human published it in that moment, the published release went with it and only the tag stands: create the release again from the tagged commit, with `git fetch --tags && git checkout %s`, then `glyph notes --since-tag=below:%s | gh release create %s --repo %s/%s --verify-tag --notes-file -`. If the tag was cut by hand, nothing is missing",
		d.TagName, d.ID, d.TagName, d.TagName, d.TagName, owner, repo)
}
