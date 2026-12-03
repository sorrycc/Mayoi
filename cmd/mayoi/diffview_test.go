package main

import (
	"testing"

	"mayoi/internal/git"
)

// A line modified below one added has a number on each side; its words
// that changed are those against its own peer, on either side.
func TestLineWordsPairsOldWithNew(t *testing.T) {
	f := &diffFile{}
	f.old.lines = []string{"a", "f(x)", "z"}
	f.new.lines = []string{"a", "added", "f(x, y)", "z"}

	if got := f.lineWords(false, 1, 2); len(got) != 0 {
		t.Errorf("old side %v, want none", got)
	}
	if got := f.lineWords(true, 2, 1); len(got) != 1 || f.new.lines[2][got[0].Start:got[0].End] != ", y" {
		t.Errorf("new side %v, want the run of \", y\"", got)
	}
}

// A diff whose files went down to fewer than those near its view, as when
// changes are committed while it is scrolled to the last of them, reads
// what is left rather than slicing past it.
func TestRefreshDiffHandlesShrunkFileList(t *testing.T) {
	a := &app{}
	v := newDiffView(layoutInline)
	v.commit = &commitDiff{loaded: true}
	v.files = []*diffFile{{}, {}, {}, {}}
	v.near = [2]int{10, 18}

	a.refreshDiff(v)
}

// A row laid out for a file no longer in the diff anchors nothing.
func TestDiffAnchorIgnoresStaleFileRow(t *testing.T) {
	v := newDiffView(layoutInline)
	v.files = []*diffFile{{}, {}, {}, {}}
	v.rows = []diffRow{{kind: rowFile, file: 4}}

	if got := v.anchorOf(0); got != (diffAnchor{}) {
		t.Errorf("stale row has anchor %+v", got)
	}
}

// A range's key names what it shows again, and is not taken for another
// kind of diff.
func TestCommitRangeKey(t *testing.T) {
	rng := commitRange{count: 3, first: "aaaa", base: "bbbb", last: "cccc"}
	key := rangeKey(rng)
	got, ok := parseRangeKey(key)
	if !ok || got != rng {
		t.Fatalf("parse %q: %+v, ok %v", key, got, ok)
	}
	v := newCommitView(layoutInline, key, git.Commit{})
	if v.commit == nil || v.commit.rng == nil || v.commit.key() != key || v.commitDetail() {
		t.Fatalf("view of %q: %+v", key, v.commit)
	}
	for _, other := range []string{"abc", "a..b", "pr:1:a..b", "range:1:a:b..c", "range:x:a:b..c", "range:2:a:..c"} {
		if _, ok := parseRangeKey(other); ok {
			t.Errorf("%q parsed as a range", other)
		}
	}
}
