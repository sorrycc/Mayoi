package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"golang.org/x/text/width"
)

func TestDisplayColumnsAndWidthCounterWideChars(t *testing.T) {
	prevTab := tabCols.Swap(4)
	defer tabCols.Store(prevTab)

	cases := []struct {
		name string
		line string
		want int
	}{
		{"ascii", "hello world", 11},
		{"cjk", "中文测试", 8},
		{"cjk-punctuation", "中文，测试（全角）。", 20},
		{"mixed", "Go 异步编排与实时通信 (WebRTC)", 30},
		{"tab-after-one-cjk", "中\ta", 5},
		{"tab-after-two-cjk", "中文\ta", 9},
		{"emoji", "hi 🙂", 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := displayColumns(tc.line); got != tc.want {
				t.Fatalf("displayColumns(%q) = %d, want %d", tc.line, got, tc.want)
			}
			// Verify whole write as well as 1-byte and 2-byte chunked writes
			// so split UTF-8 sequences across chunk boundaries stay accurate.
			for _, step := range []int{len(tc.line), 1, 2} {
				var w widthCounter
				data := []byte(tc.line)
				for i := 0; i < len(data); i += max(step, 1) {
					end := min(i+max(step, 1), len(data))
					if _, err := w.Write(data[i:end]); err != nil {
						t.Fatalf("Write failed: %v", err)
					}
				}
				if got := w.finish(); got != tc.want {
					t.Fatalf("widthCounter(step=%d, %q) = %d, want %d", step, tc.line, got, tc.want)
				}
			}
		})
	}
}

func TestColumnsPreservesCursorAndVimRoundTrip(t *testing.T) {
	prevTab := tabCols.Swap(4)
	defer tabCols.Store(prevTab)

	if got := columns("中文"); got != 2 {
		t.Fatalf("columns(\"中文\") = %d, want 2", got)
	}
	buf := ui.NewTextBuffer("中文中文\nabcdefgh\n")
	snap := buf.Snapshot()
	col := vimCol(snap, 2)
	back := vimAtCol(snap, 0, vimCol(snap, vimAtCol(snap, 1, col)))
	if col != 2 || back != 2 {
		t.Fatalf("vim j/k round trip on CJK line: col=%d back=%d, want col=2 back=2", col, back)
	}
}

func TestHorizontalScrollShowsEndOfWideLines(t *testing.T) {
	longCJK := strings.Repeat("全链路工程化落地与系统调优，覆盖多条核心业务链路与实时通信。", 4)
	hs, d := editHarness(t, "resume.md", "short\n"+longCJK+"\nend\n")
	hs.a.window.SidebarClosed = true
	hs.tt.SetSize(800, 500)
	hs.settle()

	if d.hscroll.MaxX <= 0 {
		t.Fatalf("expected horizontal overflow for long CJK line, got MaxX=%v", d.hscroll.MaxX)
	}

	// Scroll all the way to the right edge and verify the end of the line is not clipped.
	d.hscroll.X = d.hscroll.MaxX
	hs.settle()

	lineEnd := d.textX + hs.a.font.width(longCJK)
	visibleRight := d.hscroll.MaxX + d.lastView.W - textPadR
	if lineEnd > visibleRight+1 {
		t.Fatalf("long CJK line clipped at right edge: lineEnd=%.1f > visibleRight=%.1f (widest=%d, charW=%.2f, maxX=%.1f, viewW=%.1f)",
			lineEnd, visibleRight, d.widest, hs.a.font.charW, d.hscroll.MaxX, d.lastView.W)
	}

	// Deleting the long CJK line should narrow the horizontal scroll range again.
	snap := d.buf.Snapshot()
	d.buf.Replace(0, snap.Len(), "short\n")
	hs.settle()
	if d.hscroll.MaxX != 0 {
		t.Fatalf("expected horizontal scroll to reset after deleting long line, got MaxX=%v", d.hscroll.MaxX)
	}
}

func TestVisibleWideLineExpandsWidestWhenShorterInRunes(t *testing.T) {
	// 80 ASCII runes = 80 columns; 60 CJK runes = 120 display columns (fewer runes, wider visually).
	asciiLine := strings.Repeat("a", 80)
	cjkLine := strings.Repeat("中", 60)
	hs, d := editHarness(t, "wide.txt", asciiLine+"\n"+cjkLine+"\n")
	hs.a.window.SidebarClosed = true
	hs.tt.SetSize(600, 400)
	// Simulate a large-file state where widest started from the ASCII line only.
	d.widest = len(asciiLine)
	d.measured.font = codeFont{}
	hs.settle()

	if d.widest < 120 {
		t.Fatalf("expected visible CJK line to widen d.widest to at least 120, got %d", d.widest)
	}
	lineEnd := d.textX + hs.a.font.width(cjkLine)
	visibleRight := d.hscroll.MaxX + d.lastView.W - textPadR
	if lineEnd > visibleRight+1 {
		t.Fatalf("visible CJK line clipped: lineEnd=%.1f > visibleRight=%.1f", lineEnd, visibleRight)
	}
}

func TestMeasuredRangeMergesAcrossVerticalScroll(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 120; i++ {
		b.WriteString("中文长行测试内容，用于验证垂直滚动时已测行区间合并。\n")
	}
	hs, d := editHarness(t, "scroll.md", b.String())
	hs.a.window.SidebarClosed = true
	hs.tt.SetSize(700, 320)
	hs.settle()

	initLo, initHi := d.measured.lo, d.measured.hi
	if initLo != 0 || initHi <= 0 {
		t.Fatalf("unexpected initial measured range [%d, %d]", initLo, initHi)
	}

	// Scroll down so the new viewport overlaps [initLo, initHi] and extends past initHi.
	d.vscroll.Y = float32(max(1, initHi-2)) * hs.a.font.lineH
	hs.settle()
	if d.measured.lo != initLo || d.measured.hi <= initHi {
		t.Fatalf("expected merged range [%d, >%d] after scrolling down, got [%d, %d]",
			initLo, initHi, d.measured.lo, d.measured.hi)
	}
	afterDownHi := d.measured.hi

	// Scrolling back up stays inside the already-covered range.
	d.vscroll.Y = 0
	hs.settle()
	if d.measured.lo != initLo || d.measured.hi != afterDownHi {
		t.Fatalf("expected covered range [%d, %d] preserved when scrolling back up, got [%d, %d]",
			initLo, afterDownHi, d.measured.lo, d.measured.hi)
	}
}

func TestRuneColumnsMatchesWidthTable(t *testing.T) {
	check := func(r rune) {
		want := 1
		switch width.LookupRune(r).Kind() {
		case width.EastAsianWide, width.EastAsianFullwidth:
			want = 2
		}
		if got := runeColumns(r); got != want {
			t.Fatalf("runeColumns(%U) = %d, want %d", r, got, want)
		}
	}
	for r := rune(0); r <= 0xFFFF; r++ {
		check(r)
	}
	for _, r := range []rune{'🙂', '🚀', '𠀀', '丽'} {
		check(r)
	}
}

func TestHorizontalScrollStepsAvoidPerKeystrokeRelayout(t *testing.T) {
	longLine := strings.Repeat("a", 150)
	hs, d := editHarness(t, "step.txt", longLine+"\n")
	hs.a.window.SidebarClosed = true
	hs.tt.SetSize(700, 400)
	hs.settle()

	changes := 0
	prev := d.hscroll.MaxX
	for range 32 {
		snap := d.buf.Snapshot()
		d.buf.Replace(snap.Len()-1, snap.Len()-1, "a")
		hs.settle()
		if d.hscroll.MaxX != prev {
			changes++
			prev = d.hscroll.MaxX
		}
	}
	if changes > 3 {
		t.Fatalf("expected stepped content width to change at most 3 times over 32 keystrokes, changed %d times", changes)
	}
}
