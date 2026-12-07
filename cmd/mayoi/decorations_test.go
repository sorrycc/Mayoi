package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"mayoi/locales"

	"github.com/egoist/mygo/ui"
)

func TestWordHighlightsAfterScrollingSelectionAway(t *testing.T) {
	src := "var drawStartsAt = time.Now()\n" + strings.Repeat("\n", 60) +
		"func checkDrawTime(now time.Time) bool {\n\treturn now.Before(drawStartsAt)\n}\n"
	hs, d := editHarness(t, "route_draw.go", src)
	a, tt := hs.a, hs.tt
	r, ok := tt.Find(locales.EditorLabel(d.name()))
	if !ok {
		t.Fatal("no editor")
	}
	x := r.X + d.textX + a.textWidth("var draw")
	y := r.Y + editorPadY + a.font.lineH/2
	tt.ClickAt(ui.Point{X: x, Y: y})
	tt.ClickAt(ui.Point{X: x, Y: y})
	hs.settle()
	snap := d.buf.Snapshot()
	if got := snap.Slice(min(d.sel[0], d.sel[1]), max(d.sel[0], d.sel[1])); got != "drawStartsAt" {
		t.Fatalf("selected %q, want drawStartsAt", got)
	}
	sel := d.sel
	hs.scrollEditor(d, a.geometry(d, snap.LineCount()).top(50))
	if d.sel != sel {
		t.Fatalf("scroll changed selection from %v to %v", sel, d.sel)
	}
	at := strings.LastIndex(src, "drawStartsAt")
	want := a.runeRectOf(snap, at, at+len("drawStartsAt"))
	if d.deco.first <= 0 || d.deco.last < want.line {
		t.Fatalf("view %d..%d does not isolate the reference on line %d", d.deco.first, d.deco.last, want.line)
	}
	if got := d.deco.words; len(got) != 1 || got[0] != want {
		t.Fatalf("visible word highlights %v, want %v", got, want)
	}
}

func TestWordHighlightsAcrossViews(t *testing.T) {
	src := "var drawStartsAt = time.Now()\n\nfunc checkDrawTime(now time.Time) bool {\n\treturn now.Before(drawStartsAt)\n}\n"
	hs, d := editHarness(t, "route_draw.go", src)
	snap := d.buf.Snapshot()
	start := strings.Index(src, "drawStartsAt")
	end := start + len("drawStartsAt")
	for _, tc := range []struct {
		name        string
		sel         [2]int
		first, last int
		want        int
	}{
		{"selection, both", [2]int{start, end}, 0, 4, 2},
		{"selection, itself", [2]int{start, end}, 0, 1, 0},
		{"selection, reference", [2]int{start, end}, 2, 4, 1},
		{"backward selection, reference", [2]int{end, start}, 2, 4, 1},
		{"caret, both", [2]int{start + 2, start + 2}, 0, 4, 2},
		{"caret, itself", [2]int{start + 2, start + 2}, 0, 1, 0},
		{"caret, reference", [2]int{start + 2, start + 2}, 2, 4, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d.sel = tc.sel
			dc := hs.a.decorate(d, snap, tc.first, tc.last)
			if len(dc.words) != tc.want {
				t.Fatalf("visible word highlights %v, want %d", dc.words, tc.want)
			}
		})
	}
}

// A file is checked for UTF-8 only in its first 8 KB, so a line past it
// can hold bytes that aren't; selecting it must still mark its spaces.
func TestSelectedWhitespaceMalformedUTF8(t *testing.T) {
	hs := newHarness(t, true)
	lines := []string{
		"é a\xff",        // a stray byte ending the line
		"é \xff b\tc",    // one inside it, before a space and a tab
		"x \uFFFD y",     // a real U+FFFD
		"漢字 字\t漢",        // CJK and a tab
		"\xe6\xbc a\xe6", // cut runes at both ends
	}
	head := bytes.Repeat([]byte("abcdefg\n"), 1100)
	data := append(head, strings.Join(lines, "\n")+"\n"...)
	os.WriteFile(hs.path("x.txt"), data, 0o644)
	hs.a.openFile(hs.path("x.txt"), true)
	hs.settle()
	d := hs.a.activeEditor()
	snap := d.buf.Snapshot()
	for n, want := range lines {
		i := 1100 + n
		s, e := snap.LineRange(i)
		if got := snap.Slice(s, e); got != want {
			t.Fatalf("line %d = %q, want %q unchanged", i, got, want)
		}
		d.sel = [2]int{s, e}
		marks := hs.a.selectedWhitespace(d, snap, i, i)
		want := strings.Count(want, " ") + strings.Count(want, "\t")
		if len(marks) != want {
			t.Errorf("line %q: %d marks, want %d", lines[n], len(marks), want)
		}
	}

	// On valid text, a space's mark spans what textWidth measures.
	i := 1103
	s, e := snap.LineRange(i)
	d.sel = [2]int{s, e}
	marks := hs.a.selectedWhitespace(d, snap, i, i)
	if len(marks) != 2 {
		t.Fatalf("%d marks on %q, want 2", len(marks), lines[3])
	}
	text := lines[3]
	sp := strings.Index(text, " ")
	x0, x1 := hs.a.textWidth(text[:sp]), hs.a.textWidth(text[:sp+1])
	if m := marks[0]; m.tab || abs32(m.x0-x0) > 0.01 || abs32(m.x1-x1) > 0.01 {
		t.Errorf("space mark = %+v, want x %v to %v", m, x0, x1)
	}
	if m := marks[1]; !m.tab || m.x1 != hs.a.font.afterTab(m.x0) {
		t.Errorf("tab mark = %+v, want to the next tab stop", m)
	}
}
