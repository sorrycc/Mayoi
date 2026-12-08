package main

import (
	"fmt"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"mayoi/internal/git"
	"mayoi/internal/remote"
	"mayoi/locales"
)

// holdReads has fetch wait until the release it returns, which the test
// calls too as it ends.
func holdReads(t *testing.T) (wait func(), release func()) {
	ch := make(chan struct{})
	var once sync.Once
	release = func() { once.Do(func() { close(ch) }) }
	t.Cleanup(release)
	return func() { <-ch }, release
}

// While an issue is read the first time, its tab is blank but for its
// number for readingShows, then shows pulsing shapes, still under Reduce
// Motion, that say what is read; the issue lands where its shapes were,
// and nothing is drawn for them once it came.
func TestIssueWaitsInShapes(t *testing.T) {
	hs := githubHarness(t, ghOverviewFixture(), nil)
	wait, release := holdReads(t)
	loaded := fetchIssue
	fetchIssue = func(r *git.Repo, n int) (*git.GHIssue, error) { wait(); return loaded(r, n) }
	hs.a.openIssue(hs.a.repository(), 3, true)
	step(hs.tt)
	label := locales.GhReadingIssue("#3")
	shapes, ok := hs.tt.Find(label)
	if !ok {
		t.Fatalf("the shapes do not say what is read: %q", hs.tt.Texts())
	}
	step(hs.tt)
	hs.tt.Advance(readingShows)
	step(hs.tt)
	if !hs.tt.FramePending() {
		t.Error("the shapes do not pulse once shown")
	}
	hs.tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if !quiet(hs) {
		t.Error("the shapes move under Reduce Motion")
	}
	hs.tt.SetPreferences(ui.Preferences{})
	release()
	hs.settle()
	if hs.tt.HasText(label) || !hs.tt.HasText("Crash on open") {
		t.Fatalf("the issue did not replace its shapes: %q", hs.tt.Texts())
	}
	if chip, ok := hs.tt.Find(locales.PrOpen()); !ok || chip.Y != shapes.Y {
		t.Errorf("the issue's state at %v, not where its shapes began, %v", chip, shapes)
	}
	if !rests(hs) {
		t.Error("frames are drawn once the issue came")
	}
}

// An issue that could not be read says why with what to do next: to sign
// gh in when that is why, and to try again; while the folder's host is
// away, that it is.
func TestIssueFailureSaysWhatToDo(t *testing.T) {
	hs := githubHarness(t, ghOverviewFixture(), nil)
	fetchIssue = func(*git.Repo, int) (*git.GHIssue, error) {
		return nil, fmt.Errorf("%w: To get started with GitHub CLI, please run:  gh auth login", git.ErrNoGH)
	}
	hs.a.openIssue(hs.a.repository(), 3, true)
	hs.settle()
	if !hs.tt.HasText(locales.GhSignedOut()) || !hs.tt.HasText(locales.GhSignIn()) || !hs.tt.HasText(locales.GhRetry()) {
		t.Fatalf("signed out, the tab does not offer to sign in: %q", hs.tt.Texts())
	}

	fetchIssue = func(*git.Repo, int) (*git.GHIssue, error) {
		return nil, fmt.Errorf("%w: HTTP 502: Bad Gateway", git.ErrNoGH)
	}
	if err := hs.tt.Click(locales.GhRetry()); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if !hs.tt.HasText(locales.GhIssueFailed("#3")) || !hs.tt.HasText("HTTP 502: Bad Gateway") || !hs.tt.HasText(locales.GhRetry()) {
		t.Fatalf("the failure does not say why: %q", hs.tt.Texts())
	}

	a := hs.a
	a.conn = remote.For("box.invalid")
	a.link = link{kind: linkStopped}
	t.Cleanup(func() { a.link.stopTimer(); a.conn, a.link = nil, link{} })
	v := a.column().tab().issue
	v.err = ""
	// As long as the banner of the host and the card take to come in.
	for range 40 {
		step(hs.tt)
	}
	if !hs.tt.HasText(locales.NotConnectedTo("box.invalid")) {
		t.Fatalf("away from its host, the tab does not say so: %q", hs.tt.Texts())
	}
	if !quiet(hs) {
		t.Error("frames are drawn while the host is away")
	}
}

// While a pull request is read, its tab shows the shapes of its header
// and conversation once readingShows passed, and stops drawing for them
// once it came.
func TestPRWaitsInShapes(t *testing.T) {
	hs := githubHarness(t, ghOverviewFixture(), nil)
	fakePR(t)
	wait, release := holdReads(t)
	view := fetchPRView
	fetchPRView = func(r *git.Repo, n int) (*git.PRView, error) { wait(); return view(r, n) }
	v := prTabOf(hs, 5, prConversation)
	step(hs.tt)
	label := locales.GhReadingIssue(v.name())
	if !hs.tt.HasText(label) {
		t.Fatalf("the shapes do not say what is read: %q", hs.tt.Texts())
	}
	hs.tt.Advance(readingShows)
	step(hs.tt)
	if !hs.tt.FramePending() {
		t.Error("the shapes do not pulse once shown")
	}
	release()
	hs.settle()
	if hs.tt.HasText(label) || v.commit.pr.view == nil || !hs.tt.HasText("Does it cover the empty folder?") {
		t.Fatalf("the pull request did not replace its shapes: %q", hs.tt.Texts())
	}
	if !quiet(hs) {
		t.Error("frames are drawn once the pull request came")
	}
}
