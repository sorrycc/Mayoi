package main

import (
	"strconv"
	"testing"

	"mayoi/internal/git"
	"mayoi/locales"
)

// While gh lists the pull requests, the box shows shapes of four rows, as
// tall together as four pull requests' rows, which then take their place.
func TestPRPickerShapesHoldTheirPlace(t *testing.T) {
	hs := newHarness(t, true)
	hs.gitRepo()
	a := hs.a
	a.prs = prPicker{open: true, repoRoot: a.repository().git.repo.Root, loading: true}
	step(hs.tt)
	hs.tt.Advance(readingShows)
	step(hs.tt)
	shapes, ok := hs.tt.Find(locales.PrPickerLoading())
	if !ok {
		t.Fatal("the shapes do not say the pull requests are read")
	}
	if !hs.tt.FramePending() {
		t.Error("the shapes do not pulse once shown")
	}
	a.prs.loading = false
	for n := 1; n <= 4; n++ {
		a.prs.prs = append(a.prs.prs, git.PRListed{Number: n, Title: "Change " + strconv.Itoa(n), Author: "ann", HeadRef: "topic"})
	}
	hs.settle()
	first, ok := hs.tt.Find("#1 Change 1")
	if !ok {
		t.Fatal("no row of the first pull request")
	}
	if last, _ := hs.tt.Find("#4 Change 4"); first.Y != shapes.Y || last.Y+last.H != shapes.Y+shapes.H {
		t.Errorf("rows span %v to %v, the shapes %v to %v", first.Y, last.Y+last.H, shapes.Y, shapes.Y+shapes.H)
	}
	if !quiet(hs) {
		t.Error("frames are drawn once the pull requests came")
	}
	// Failed or empty, the box still says so.
	a.prs.prs, a.prs.err = nil, "gh: HTTP 401"
	hs.settle()
	if !hs.tt.HasText("gh: HTTP 401") {
		t.Error("the failure is not shown")
	}
	a.prs.err = ""
	hs.settle()
	if !hs.tt.HasText(locales.PrPickerNone()) {
		t.Error("no pull requests is not shown")
	}
}

// While gh reads the checks, the box shows shapes as tall together as the
// rows of four checks, which then take their place.
func TestChecksShapesHoldTheirPlace(t *testing.T) {
	hs := newHarness(t, true)
	hs.gitRepo()
	a := hs.a
	g := a.repository()
	a.checks = checksPicker{open: true, repoRoot: g.git.repo.Root, hash: g.git.status.Head}
	a.checks.poll.Start(a.checks.asked(), 0)
	step(hs.tt)
	hs.tt.Advance(readingShows)
	step(hs.tt)
	shapes, ok := hs.tt.Find(locales.ChecksLoading())
	if !ok {
		t.Fatal("the shapes do not say the checks are read")
	}
	if !hs.tt.FramePending() {
		t.Error("the shapes do not pulse once shown")
	}
	a.checks.poll.Done(a.checks.asked())
	for n := 1; n <= 4; n++ {
		a.checks.checks = append(a.checks.checks, git.Check{Name: "job " + strconv.Itoa(n), Bucket: "pass", Description: "Successful in 4m"})
	}
	hs.settle()
	first, ok := hs.tt.Find(a.checks.checks[0].Title())
	if !ok {
		t.Fatal("no row of the first check")
	}
	if last, _ := hs.tt.Find(a.checks.checks[3].Title()); first.Y != shapes.Y || last.Y+last.H != shapes.Y+shapes.H {
		t.Errorf("rows span %v to %v, the shapes %v to %v", first.Y, last.Y+last.H, shapes.Y, shapes.Y+shapes.H)
	}
	if !quiet(hs) {
		t.Error("frames are drawn once the checks came")
	}
	a.checks.checks, a.checks.err = nil, "gh: no runs"
	hs.settle()
	if !hs.tt.HasText("gh: no runs") {
		t.Error("the failure is not shown")
	}
}
