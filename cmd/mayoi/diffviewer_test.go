package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"slices"
	"testing"

	"mayoi/internal/linediff"
)

func TestCompareWithClipboardAndSwap(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	p := hs.path("a.txt")
	os.WriteFile(p, []byte("one\ntwo\nthree\n"), 0o644)
	a.openFile(p, true)
	hs.settle()
	d := a.activeEditor()
	a.services.WriteClipboard("one\nTWO\nthree\n")
	a.compareWithClipboard()
	v := a.activeTab().diff
	if v == nil || v.files[0].buffers == nil {
		t.Fatalf("no comparison: %+v", a.activeTab())
	}
	b := v.files[0].buffers
	if !b.fixed(0) || b.ids[1] != d.id {
		t.Fatalf("sides %v", b.ids)
	}
	hs.settleDiff(v)
	if got := len(v.files[0].hunks); got != 1 {
		t.Fatalf("%d hunks", got)
	}
	// The clipboard reads only; the file's side is written to.
	if v.files[0].writableSide(0) || !v.files[0].writableSide(1) {
		t.Errorf("writable sides wrong")
	}
	if !v.swappable() {
		t.Fatal("a comparison of buffers swaps")
	}
	a.swapSides(v)
	w := a.activeTab().diff
	if w == v || !w.files[0].buffers.fixed(1) || w.files[0].buffers.ids[0] != d.id {
		t.Fatalf("swapped sides %v", w.files[0].buffers.ids)
	}
	// Two comparisons of the clipboard are two tabs, not one.
	a.openFile(p, true)
	hs.settle()
	a.compareWithClipboard()
	if a.activeTab().diff == w {
		t.Errorf("the second comparison went to the first's tab")
	}
}

func TestSwapLocalFiles(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	left, right := hs.path("l.txt"), hs.path("r.txt")
	os.WriteFile(left, []byte("a\n"), 0o644)
	os.WriteFile(right, []byte("b\n"), 0o644)
	a.compareFiles(left, right)
	v := a.activeTab().diff
	a.swapSides(v)
	w := a.activeTab().diff
	if w.files[0].path != right || w.files[0].peerPath != left {
		t.Errorf("swapped %q ↔ %q", w.files[0].path, w.files[0].peerPath)
	}
	if !v.stopped {
		t.Errorf("the view swapped from goes on")
	}
}

func TestOverlappingTakesTheSplitChangeAlone(t *testing.T) {
	index := []string{"a := 1", "b := 2"}
	work := []string{"a := 10", "b := 20"}
	hs := splitHunks(index, work)
	if len(hs) != 2 {
		t.Fatalf("hunks %v", hs)
	}
	if got := overlapping(hs, hs[1:]); !slices.Equal(got, hs[1:]) {
		t.Errorf("picked %v", got)
	}
	// A deletion that touches the change chosen stays out.
	del := []linediff.Hunk{{A: 0, ALen: 1, B: 0, BLen: 1}, {A: 1, ALen: 1, B: 1, BLen: 0}}
	if got := overlapping(del, del[:1]); len(got) != 1 {
		t.Errorf("picked %v", got)
	}
}

func TestSimpleMerge(t *testing.T) {
	got, ok := simpleMerge([]string{"x := f(a, b)"}, []string{"y := f(a, b)"}, []string{"x := f(a, c)"})
	if !ok || !slices.Equal(got, []string{"y := f(a, c)"}) {
		t.Errorf("merged %q %v", got, ok)
	}
	if _, ok := simpleMerge([]string{"a"}, []string{"b"}, []string{"c"}); ok {
		t.Errorf("a word changed two ways merged")
	}
	// Both sides took the lines out.
	if got, ok := simpleMerge([]string{"a"}, nil, nil); !ok || len(got) != 0 {
		t.Errorf("removed: %q %v", got, ok)
	}
}

func TestMergeFilesOfATool(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	local, remote, base, merged := hs.path("l.go"), hs.path("r.go"), hs.path("b.go"), hs.path("m.go")
	os.WriteFile(base, []byte("x := f(a, b)\n"), 0o644)
	os.WriteFile(local, []byte("y := f(a, b)\n"), 0o644)
	os.WriteFile(remote, []byte("x := f(a, c)\n"), 0o644)
	os.WriteFile(merged, []byte("<<<<<<< l\ny := f(a, b)\n=======\nx := f(a, c)\n>>>>>>> r\n"), 0o644)
	tab := a.openMergeFiles(local, remote, base, merged)
	closed := false
	a.waitTabClosed(func() { closed = true })
	v := tab.merge
	for range 200 {
		hs.settle()
		if v.loaded {
			break
		}
	}
	if !v.loaded || v.err != "" || len(v.regions) != 1 {
		t.Fatalf("loaded %v err %q regions %d", v.loaded, v.err, len(v.regions))
	}
	if v.oursLabel() == "" || a.mergeResolved(v) {
		t.Errorf("labels or resolved state")
	}
	a.resolveSimpleConflicts(v)
	if v.unresolved() != 0 {
		t.Fatalf("unresolved %d: %q", v.unresolved(), v.doc.buf.String())
	}
	a.completeMerge(v)
	for range 200 {
		hs.settle()
		if closed {
			break
		}
	}
	if !closed {
		t.Fatal("the wait was not answered")
	}
	if data, _ := os.ReadFile(merged); string(data) != "y := f(a, c)\n" {
		t.Errorf("merged %q", data)
	}
}

func TestReadPictures(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var buf bytes.Buffer
	png.Encode(&buf, img)
	dir := t.TempDir()
	p := dir + "/a.png"
	os.WriteFile(p, buf.Bytes(), 0o644)
	// The old side from Git's text, the new from the disk.
	pics := readPictures(diffSide{text: buf.String(), ok: true}, diffSide{text: "mangled", ok: true}, "", p)
	for i, pic := range pics {
		if pic == nil || pic.bm == nil || pic.w != 3 || pic.h != 2 {
			t.Errorf("side %d: %+v", i, pic)
		}
	}
	// A side without the file has no picture.
	if pics := readPictures(diffSide{}, diffSide{text: buf.String(), ok: true}, "", ""); pics[0] != nil || pics[1] == nil {
		t.Errorf("one side: %+v", pics)
	}
}
