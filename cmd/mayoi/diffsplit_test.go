package main

import (
	"math"
	"strings"
	"testing"

	"mayoi/locales"

	"github.com/egoist/mygo/ui"
)

func TestDiffSplitDividerDrags(t *testing.T) {
	hs, v, path, at := diffSelTab(t, layoutSplit)
	a, tt := hs.a, hs.tt
	pane, ok := tt.Find(locales.DiffPaneLabel())
	if !ok {
		t.Fatal("no diff pane")
	}
	geometry := func() diffGeometry { return a.diffGeometry(v, v.split, v.viewW) }
	start := geometry()
	cursor, anchor := v.cursor, v.anchor
	x, y := pane.X+start.half+1, pane.Y+pane.H/2
	tt.Press(ui.Point{X: x, Y: y}, 0)
	for _, delta := range []float32{100, 160, -80} {
		tt.MoveTo(ui.Point{X: x + delta, Y: y})
		hs.settle()
		if got := geometry().half; math.Abs(float64(got-start.half-delta)) > 2 {
			t.Fatalf("drag by %v moved divider from %v to %v", delta, start.half, got)
		}
	}
	tt.Release(ui.Point{X: x - 80, Y: y})
	hs.settle()
	if v.cursor != cursor || v.anchor != anchor || v.textSel != nil || v.editing != nil {
		t.Fatal("resizing selected or edited diff content")
	}
	row := diffEditRow(v, path, 25)
	x, y = at(row, 1, 6)
	tt.ClickAt(ui.Point{X: x, Y: y})
	tt.ClickAt(ui.Point{X: x, Y: y})
	hs.settle()
	if got := v.selectedText(); got != "twenty" {
		t.Fatalf("right side after resizing selected %q, want twenty", got)
	}
	hs.shot("diff-resized")
}

func TestDiffSplitDividerFollowsSlowDrags(t *testing.T) {
	for _, tc := range []struct {
		name string
		step float32
	}{
		{"right", 1},
		{"fractional", 0.5},
		{"left", -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hs, v, _ := bufferEditHarness(t, "a\nleft\n", "a\nright\n")
			handle, ok := hs.tt.Find(locales.DiffResizeSides())
			if !ok {
				t.Fatal("no diff resize handle")
			}
			x, y := handle.X+handle.W/2, handle.Y+handle.H/2
			start := hs.a.diffGeometry(v, true, v.viewW).half
			hs.tt.Press(ui.Point{X: x, Y: y}, 0)
			for i := 1; i <= 60; i++ {
				hs.tt.MoveTo(ui.Point{X: x + float32(i)*tc.step, Y: y})
				hs.settle()
			}
			hs.tt.Release(ui.Point{X: x + 60*tc.step, Y: y})
			hs.settle()
			if got := hs.a.diffGeometry(v, true, v.viewW).half - start; math.Abs(float64(got-60*tc.step)) > 1 {
				t.Fatalf("step %v: pointer moved %v, divider moved %v", tc.step, 60*tc.step, got)
			}
		})
	}
}

func TestDiffSplitDividerKeepsPosition(t *testing.T) {
	hs, v, _, _ := diffSelTab(t, layoutSplit)
	a, tt := hs.a, hs.tt
	handle, ok := tt.Find(locales.DiffResizeSides())
	if !ok {
		t.Fatal("no diff resize handle")
	}
	x, y := handle.X+handle.W/2, handle.Y+handle.H/2
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x + 100, Y: y})
	tt.Release(ui.Point{X: x + 100, Y: y})
	hs.settle()
	l := a.diffGeometry(v, true, v.viewW)
	ratio := l.half / (v.viewW - l.mid)
	tt.Resize(1600, 760)
	hs.settle()
	l = a.diffGeometry(v, true, v.viewW)
	if got := l.half / (v.viewW - l.mid); math.Abs(float64(got-ratio)) > 0.002 {
		t.Fatalf("window resize changed split ratio: %v -> %v", ratio, got)
	}
	width := l.half
	a.setDiffLayout(v, layoutInline)
	hs.settle()
	if _, ok := tt.Find(locales.DiffResizeSides()); ok {
		t.Fatal("unified layout has a split resize handle")
	}
	a.setDiffLayout(v, layoutSplit)
	hs.settle()
	if got := a.diffGeometry(v, true, v.viewW).half; got != width {
		t.Fatalf("layout switch lost split width: %v -> %v", width, got)
	}
}

func TestDiffSplitDividerLimits(t *testing.T) {
	hs, v, _, _ := diffSelTab(t, layoutSplit)
	a, tt := hs.a, hs.tt
	for _, delta := range []float32{-2000, 2000} {
		handle, ok := tt.Find(locales.DiffResizeSides())
		if !ok {
			t.Fatal("no diff resize handle")
		}
		x, y := handle.X+handle.W/2, handle.Y+handle.H/2
		tt.Press(ui.Point{X: x, Y: y}, 0)
		tt.MoveTo(ui.Point{X: x + delta, Y: y})
		tt.Release(ui.Point{X: x + delta, Y: y})
		hs.settle()
		l := a.diffGeometry(v, true, v.viewW)
		least := l.textX + 14 + 8*a.font.charW
		if l.half < least-1 || v.viewW-l.right() < least-1 {
			t.Fatalf("a side disappeared after dragging by %v: %+v", delta, l)
		}
	}
	tt.Resize(600, 760)
	hs.settle()
	l := a.diffGeometry(v, true, v.viewW)
	if l.half <= l.textX || v.viewW-l.right() <= l.textX {
		t.Fatalf("a side disappeared in a narrow window: %+v", l)
	}
}

func TestDiffSplitDividerWhileEditing(t *testing.T) {
	hs, v, _ := bufferEditHarness(t, "one\nleft\nlast\n", "one\nright\nlast\n")
	a, tt := hs.a, hs.tt
	row := bufferSideRow(t, v, 0, 1)
	if !a.beginDiffEditSide(v, row, 0) {
		t.Fatal("cannot edit left buffer")
	}
	hs.settle()
	e := v.editing
	selection := e.ed.sel
	pane, ok := tt.Find(locales.DiffPaneLabel())
	if !ok {
		t.Fatal("no diff pane")
	}
	l := a.diffGeometry(v, true, v.viewW)
	y, _ := a.sideRowY(v, 0, row)
	x, y := pane.X+l.half+1, pane.Y+y+a.font.lineH/2-v.scroll.Y
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x + 100, Y: y})
	tt.Release(ui.Point{X: x + 100, Y: y})
	hs.settle()
	if got := a.diffGeometry(v, true, v.viewW).half; got < l.half+99 {
		t.Fatalf("editing captured the divider drag: %v -> %v", l.half, got)
	}
	if v.editing != e || e.ed.sel != selection || e.drag {
		t.Fatal("resizing moved the editing caret or selected text")
	}
}

func TestDiffSplitDividerReflowsLines(t *testing.T) {
	hs, v, _ := bufferEditHarness(t, strings.Repeat("left ", 80)+"\n", strings.Repeat("right ", 80)+"\n")
	a, tt := hs.a, hs.tt
	a.toggleDiffWrap(v)
	hs.settle()
	if !v.built.wrap {
		t.Fatal("lines are not wrapped")
	}
	row := bufferSideRow(t, v, 0, 0)
	l := a.diffGeometry(v, true, v.viewW)
	height := v.rows[row].h
	handle, ok := tt.Find(locales.DiffResizeSides())
	if !ok {
		t.Fatal("no diff resize handle")
	}
	x, y := handle.X+handle.W/2, handle.Y+handle.H/2
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x + 180, Y: y})
	tt.Release(ui.Point{X: x + 180, Y: y})
	hs.settle()
	next := a.diffGeometry(v, true, v.viewW)
	if next.cols[0] <= l.cols[0] || next.cols[1] >= l.cols[1] || v.rows[row].h <= height {
		t.Fatalf("wrapped row did not reflow: %v/%v -> %v/%v", l.cols, height, next.cols, v.rows[row].h)
	}
	hs.shot("diff-resized-wrapped")
}

func TestDiffSplitDividerStaysWhileScrolling(t *testing.T) {
	left := strings.Repeat(strings.Repeat("left ", 80)+"\n", 50)
	right := strings.Repeat(strings.Repeat("right ", 80)+"\n", 50)
	hs, v, _ := bufferEditHarness(t, left, right)
	a, tt := hs.a, hs.tt
	handle, ok := tt.Find(locales.DiffResizeSides())
	if !ok {
		t.Fatal("no diff resize handle")
	}
	x, y := handle.X+handle.W/2, handle.Y+handle.H/2
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x - 180, Y: y})
	tt.Release(ui.Point{X: x - 180, Y: y})
	hs.settle()
	before, _ := tt.Find(locales.DiffResizeSides())
	pane, _ := tt.Find(locales.DiffPaneLabel())
	tt.Scroll(ui.Point{X: pane.X + 50, Y: pane.Y + 50}, 100000, 100000)
	hs.settle()
	after, ok := tt.Find(locales.DiffResizeSides())
	if !ok || before != after || v.scroll.X <= 0 || v.scroll.Y <= 0 {
		t.Fatalf("scrolling moved the handle: %+v -> %+v, scroll=%+v", before, after, v.scroll)
	}
	l := a.diffGeometry(v, true, v.viewW)
	textW := float32(v.files[0].widest)*a.font.charW + textPadR
	if v.scroll.X+l.half-l.textX < textW-1 {
		t.Fatal("horizontal scrolling cannot reach the end of the narrower left side")
	}
	x, y = after.X+after.W/2, after.Y+after.H/2
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x + 80, Y: y})
	tt.Release(ui.Point{X: x + 80, Y: y})
	hs.settle()
	if got := a.diffGeometry(v, true, v.viewW).half; got < l.half+79 {
		t.Fatalf("scrolled handle did not resize the diff: %v -> %v", l.half, got)
	}
	hs.shot("diff-resized-scrolled")
}
