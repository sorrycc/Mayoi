package main

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mayoi/locales"
)

func diffMultiHarness(t *testing.T, layout diffLayout, text string) (*harness, *diffView, *diffEdit) {
	t.Helper()
	hs := newHarness(t, true)
	git := hs.gitRepo()
	path := hs.path("multi.txt")
	if err := os.WriteFile(path, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "multi.txt")
	git("commit", "-qm", "before")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	hs.a.settings.AutoSave = false
	hs.settleGit()
	hs.a.showChanges(diffTarget{path: path, base: diffIndex}, true)
	v := hs.a.activeTab().diff
	hs.settleDiff(v)
	hs.a.setDiffLayout(v, layout)
	hs.settle()
	e := diffEditOf(t, hs, v, path, 0)
	hs.settle()
	return hs, v, e
}

func expectDiffCompositionCancelled(t *testing.T, e *diffEdit) {
	t.Helper()
	if e.compose != "" || e.ed.composing || e.ed.held || e.doc.dirty() || len(e.doc.hist.undo) != 0 {
		t.Fatal("cancelled composition retained state, an edit or an undo step")
	}
}

func TestDiffMultiCopiesSelectionAndTypes(t *testing.T) {
	for _, layout := range []diffLayout{layoutInline, layoutSplit} {
		t.Run(map[diffLayout]string{layoutInline: "inline", layoutSplit: "split"}[layout], func(t *testing.T) {
			const text = "abcdef\nabcd\nx\n\nabcdef\n"
			hs, v, e := diffMultiHarness(t, layout, text)
			e.ed.selectSpans([]cursor{{2, 5, -1}}, 0, false)
			for range 4 {
				hs.key(multiKey|ui.Alt, ui.KeyDown)
			}
			expectSpans(t, e.ed, [2]int{2, 5}, [2]int{9, 11}, [2]int{13, 13}, [2]int{14, 14}, [2]int{17, 20})
			hs.tt.Type("Z")
			hs.settleDiff(v)
			expectText(t, e.ed, "abZf\nabZ\nxZ\nZ\nabZf\n")
			hs.key(ui.Cmd, ui.KeyZ)
			expectText(t, e.ed, text)
			expectSpans(t, e.ed, [2]int{2, 5}, [2]int{9, 11}, [2]int{13, 13}, [2]int{14, 14}, [2]int{17, 20})
			hs.key(0, ui.KeyEscape)
			if v.editing == nil || len(e.ed.cursors) != 0 {
				t.Fatal("Escape must remove the extra cursors before leaving edit mode")
			}
			hs.key(0, ui.KeyEscape)
			if v.editing != nil {
				t.Fatal("second Escape did not leave edit mode")
			}
		})
	}
}

func TestDiffMultiOccurrencesAndClipboard(t *testing.T) {
	hs, v, e := diffMultiHarness(t, layoutSplit, "foo\nfoo\nfoo\n")
	e.ed.selectSpans([]cursor{{0, 3, -1}}, 0, false)
	hs.a.run("sel.selectAllOccurrences")
	hs.settle()
	expectSpans(t, e.ed, [2]int{0, 3}, [2]int{4, 7}, [2]int{8, 11})
	hs.command("copy")
	if got := hs.a.services.ReadClipboard(); got != "foo\nfoo\nfoo" {
		t.Fatalf("copied %q", got)
	}
	hs.a.services.WriteClipboard("x\ny\nz")
	hs.command("paste")
	hs.settleDiff(v)
	expectText(t, e.ed, "x\ny\nz\n")
	hs.key(ui.Cmd, ui.KeyZ)
	expectText(t, e.ed, "foo\nfoo\nfoo\n")
	hs.command("cut")
	expectText(t, e.ed, "\n\n\n")
	hs.key(ui.Cmd, ui.KeyZ)
	hs.a.run("sel.removeCursors")
	hs.settle()
	expectSpans(t, e.ed, [2]int{0, 3})
}

func TestDiffMultiComposition(t *testing.T) {
	for _, commit := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancel", true: "commit"}[commit], func(t *testing.T) {
			hs, v, e := diffMultiHarness(t, layoutInline, "foo\nfoo\n")
			e.ed.selectSpans([]cursor{{0, 3, -1}, {4, 7, -1}}, 0, false)
			for _, text := range []string{"n", "ni"} {
				hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputCompose, Text: text})
				hs.settle()
			}
			expectText(t, e.ed, "ni\nfoo\n")
			if commit {
				hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputText, Text: "你"})
				hs.settleDiff(v)
				expectText(t, e.ed, "你\n你\n")
				hs.key(ui.Cmd, ui.KeyZ)
			} else {
				hs.key(0, ui.KeyEscape)
				if e.doc.dirty() || len(e.doc.hist.undo) != 0 {
					t.Fatal("cancelled composition left an edit or undo step")
				}
			}
			expectText(t, e.ed, "foo\nfoo\n")
			expectSpans(t, e.ed, [2]int{0, 3}, [2]int{4, 7})
			if e.ed.composing || e.ed.held {
				t.Fatal("composition state was retained")
			}
		})
	}
}

func TestDiffMultiSkipsHiddenLines(t *testing.T) {
	hs, v, path, _ := diffSelTab(t, layoutSplit)
	e := diffEditOf(t, hs, v, path, 5)
	hs.settle()
	hs.key(multiKey|ui.Alt, ui.KeyDown)
	if got := e.doc.buf.Snapshot().LineAt(e.ed.sel[1]); got != 22 {
		t.Fatalf("added cursor on line %d, want the next visible line 22", got)
	}
	hs.key(0, ui.KeyDown)
	all, _ := e.ed.spans()
	if len(all) != 2 || e.doc.buf.Snapshot().LineAt(all[0].caret) != 22 {
		t.Fatalf("vertical movement did not skip the gap: %v", all)
	}
}

func TestDiffMultiPointerAndPainting(t *testing.T) {
	hs, v, path, at := diffSelTab(t, layoutSplit)
	e := diffEditOf(t, hs, v, path, 2)
	hs.settle()
	row := diffEditRow(v, path, 3)
	x, y := at(row, 1, 2.3)
	hs.tt.ClickAt(ui.Point{X: x, Y: y})
	hs.settle()
	expectSpans(t, e.ed, [2]int{14, 14}, [2]int{25, 25})
	sx, sy := at(diffEditRow(v, path, 2), 1, 0.4)
	sy += 2 - hs.a.font.lineH/2
	before := hs.tt.Image().At(int(sx), int(sy))
	hs.key(ui.Shift, ui.KeyRight)
	expectSpans(t, e.ed, [2]int{14, 15}, [2]int{25, 26})
	if after := hs.tt.Image().At(int(sx), int(sy)); before == after {
		t.Fatal("the secondary selection was not painted")
	}
	hs.shot("diff-multicursor")
	hs.tt.ClickAt(ui.Point{X: x, Y: y})
	hs.settle()
	expectSpans(t, e.ed, [2]int{14, 15})
	hs.tt.ClickAt(ui.Point{X: x, Y: y})
	hs.settle()
	if len(e.ed.cursors) != 0 || snapLineOf(e) != 3 {
		t.Fatal("plain click did not return to one selection on the clicked line")
	}
}

func TestDiffMultiColumnDrag(t *testing.T) {
	hs, v, path, at := diffSelTab(t, layoutSplit)
	e := diffEditOf(t, hs, v, path, 2)
	hs.settle()
	x0, y0 := at(diffEditRow(v, path, 2), 1, 1.3)
	x1, y1 := at(diffEditRow(v, path, 3), 1, 3.3)
	x0, x1 = x0-hs.a.window.SidebarWidth, x1-hs.a.window.SidebarWidth
	y0, y1 = y0-titleBarH-tabStripH-crumbsH, y1-titleBarH-tabStripH-crumbsH
	for _, event := range []ui.InputEvent{
		{Kind: ui.InputPointerDown, Button: 0, Mods: ui.Shift | ui.Alt, X: x0, Y: y0},
		{Kind: ui.InputPointerMove, Button: 0, Mods: ui.Shift | ui.Alt, X: x1, Y: y1},
		{Kind: ui.InputPointerUp, Button: 0, X: x1, Y: y1},
	} {
		if !hs.a.diffInput(v, event) {
			t.Fatalf("did not take column gesture: %+v", event)
		}
	}
	hs.settle()
	expectSpans(t, e.ed, [2]int{15, 17}, [2]int{24, 26})
}

func TestDiffMultiKeepsQueuedInputOrder(t *testing.T) {
	hs, v, e := diffMultiHarness(t, layoutInline, "abc\nabc\n")
	hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputKeyDown, Mods: multiKey | ui.Alt, Key: ui.KeyDown})
	hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputText, Text: "X"})
	hs.settleDiff(v)
	expectText(t, e.ed, "Xabc\nXabc\n")
}

func TestDiffMultiStaysAtVisibleEdge(t *testing.T) {
	hs, _, e := diffMultiHarness(t, layoutSplit, "abcd\nabcd\n")
	e.ed.selectSpans([]cursor{{2, 2, -1}, {7, 7, -1}}, 1, false)
	hs.key(0, ui.KeyDown)
	expectSpans(t, e.ed, [2]int{7, 7})
}

func TestDiffMultiColumnDragKeepsVirtualColumn(t *testing.T) {
	hs, v, e := diffMultiHarness(t, layoutSplit, "abcdef\nx\nabcdef\n")
	g := hs.a.diffGeometry(v, v.split, v.viewW)
	point := func(line int, col float32) (float32, float32) {
		row := diffEditRow(v, e.f.path, line)
		return g.textX + g.right() + col*hs.a.font.charW,
			editorPadY + (float32(v.tops[row])+0.5)*hs.a.font.lineH - v.scroll.Y
	}
	x0, y0 := point(1, 3.3)
	x1, y1 := point(2, 5.3)
	hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, Mods: ui.Shift | ui.Alt, X: x0, Y: y0})
	hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputPointerMove, Button: 0, Mods: ui.Shift | ui.Alt, X: x1, Y: y1})
	hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputPointerUp, Button: 0, X: x1, Y: y1})
	hs.settle()
	expectSpans(t, e.ed, [2]int{12, 14})
}

func TestDiffMultiDeletesAtAllCarets(t *testing.T) {
	hs, _, e := diffMultiHarness(t, layoutInline, "ab\nab\n")
	e.ed.selectSpans([]cursor{{1, 1, -1}}, 0, false)
	hs.key(multiKey|ui.Alt, ui.KeyDown)
	hs.key(0, ui.KeyBackspace)
	expectText(t, e.ed, "b\nb\n")
	hs.key(ui.Cmd, ui.KeyZ)
	expectText(t, e.ed, "ab\nab\n")
	hs.key(0, ui.KeyDelete)
	expectText(t, e.ed, "a\na\n")
}

func TestDiffMultiEditsEitherBufferSide(t *testing.T) {
	hs, v, tabs := bufferEditHarness(t, "foo\nfoo\n", "bar\nbar\n")
	for side := range 2 {
		before := tabs[side].ed.buf.String()
		other := tabs[1-side].ed.buf.String()
		if !hs.a.beginDiffEditSide(v, bufferSideRow(t, v, side, 0), side) {
			t.Fatal("could not edit buffer side")
		}
		hs.settle()
		e := v.editing
		e.ed.selectSpans([]cursor{{0, 3, -1}}, 0, false)
		hs.key(multiKey|ui.Alt, ui.KeyDown)
		hs.tt.Type("X")
		hs.settleDiff(v)
		expectText(t, tabs[side].ed, "X\nX\n")
		if tabs[1-side].ed.buf.String() != other {
			t.Fatal("multi-cursor typing changed the other buffer")
		}
		hs.key(ui.Cmd, ui.KeyZ)
		hs.settleDiff(v)
		expectText(t, tabs[side].ed, before)
	}
}

func TestDiffMultiUndoFlushesQueuedDelete(t *testing.T) {
	hs, v, e := diffMultiHarness(t, layoutInline, "ab\nab\n")
	e.ed.selectSpans([]cursor{{1, 1, -1}, {4, 4, -1}}, 1, false)
	hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyBackspace})
	hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyZ, Mods: ui.Cmd})
	hs.settleDiff(v)
	expectText(t, e.ed, "ab\nab\n")
	expectSpans(t, e.ed, [2]int{1, 1}, [2]int{4, 4})
	hs.key(ui.Cmd|ui.Shift, ui.KeyZ)
	expectText(t, e.ed, "b\nb\n")
}

func TestDiffMultiRedoFlushesQueuedDelete(t *testing.T) {
	hs, v, e := diffMultiHarness(t, layoutSplit, "ab\nab\n")
	e.ed.selectSpans([]cursor{{1, 1, -1}, {4, 4, -1}}, 1, false)
	e.diffReplace("X")
	e.ed.undo()
	hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyBackspace})
	hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyZ, Mods: ui.Cmd | ui.Shift})
	hs.settleDiff(v)
	expectText(t, e.ed, "b\nb\n")
	hs.key(ui.Cmd, ui.KeyZ)
	expectText(t, e.ed, "ab\nab\n")
}

func TestDiffMultiCompositionEndsBeforeCommands(t *testing.T) {
	for _, action := range []string{"selectAll", "keyboardSelectAll", "removeCursors", "unhandledKey"} {
		t.Run(action, func(t *testing.T) {
			hs, v, e := diffMultiHarness(t, layoutInline, "foo\nfoo\n")
			e.ed.selectSpans([]cursor{{0, 3, -1}, {4, 7, -1}}, 0, false)
			hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputCompose, Text: "ni"})
			hs.settle()
			switch action {
			case "selectAll":
				hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputCommand, Text: "selectAll"})
			case "keyboardSelectAll":
				hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyA, Mods: ui.Cmd})
			case "removeCursors":
				hs.a.run("sel.removeCursors")
			case "unhandledKey":
				hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyF1})
			}
			hs.settle()
			expectText(t, e.ed, "foo\nfoo\n")
			expectDiffCompositionCancelled(t, e)
			if action == "selectAll" || action == "keyboardSelectAll" {
				expectSpans(t, e.ed, [2]int{0, 8})
			}
			hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputCompose})
			expectText(t, e.ed, "foo\nfoo\n")
		})
	}
}

func TestDiffMultiCompositionEndsBeforePointerChange(t *testing.T) {
	for _, tc := range []struct {
		name string
		mods ui.Modifiers
	}{
		{"click", 0},
		{"addCursor", ui.Alt},
		{"column", ui.Alt | ui.Shift},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hs, v, e := diffMultiHarness(t, layoutSplit, "foo\nfoo\n")
			e.ed.selectSpans([]cursor{{0, 3, -1}, {4, 7, -1}}, 0, false)
			hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputCompose, Text: "ni"})
			hs.settleDiff(v)
			g := hs.a.diffGeometry(v, v.split, v.viewW)
			row := diffEditRow(v, e.f.path, 1)
			x := g.textX + g.right() + 1.3*hs.a.font.charW
			y := editorPadY + (float32(v.tops[row])+0.5)*hs.a.font.lineH - v.scroll.Y
			if !hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, Clicks: 1, Mods: tc.mods, X: x, Y: y}) {
				t.Fatal("pointer change was not taken")
			}
			hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputPointerUp, Button: 0, X: x, Y: y})
			hs.settle()
			expectText(t, e.ed, "foo\nfoo\n")
			expectDiffCompositionCancelled(t, e)
		})
	}
}

func TestDiffMultiCompositionEndsBeforeNavigation(t *testing.T) {
	for _, action := range []string{"line", "vim"} {
		t.Run(action, func(t *testing.T) {
			hs, v, e := diffMultiHarness(t, layoutInline, "foo\nfoo\n")
			e.ed.selectSpans([]cursor{{0, 3, -1}, {4, 7, -1}}, 0, false)
			hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputCompose, Text: "ni"})
			hs.settle()
			if action == "line" {
				hs.a.beginDiffEdit(v, diffEditRow(v, e.f.path, 1))
			} else {
				hs.a.settings.Vim = true
			}
			hs.settle()
			expectText(t, e.ed, "foo\nfoo\n")
			expectDiffCompositionCancelled(t, e)
		})
	}
}

func TestDiffMultiCompositionEndsBeforeFocusChange(t *testing.T) {
	for _, split := range []bool{false, true} {
		t.Run(map[bool]string{false: "tab", true: "split"}[split], func(t *testing.T) {
			hs, v, e := diffMultiHarness(t, layoutSplit, "foo\nfoo\n")
			e.ed.selectSpans([]cursor{{0, 3, -1}, {4, 7, -1}}, 0, false)
			diffCol, diffTab := hs.a.column(), hs.a.column().active
			hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputCompose, Text: "ni"})
			hs.settle()
			if split {
				hs.a.splitRight()
			}
			normal := newEditor(e.doc)
			col := hs.a.column()
			index := hs.a.addTab(col, col.active+1, &colTab{ed: normal})
			hs.a.activate(col, index, true)
			hs.settle()
			expectText(t, normal, "foo\nfoo\n")
			expectDiffCompositionCancelled(t, e)
			expectSpans(t, e.ed, [2]int{0, 3}, [2]int{4, 7})
			normal.selectTyped(8, 8)
			hs.settle()
			hs.tt.Type("X")
			hs.settle()
			hs.a.activate(diffCol, diffTab, true)
			hs.settle()
			hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputCompose})
			expectText(t, normal, "foo\nfoo\nX")
			hs.key(ui.Cmd, ui.KeyZ)
			expectText(t, normal, "foo\nfoo\n")
			if normal.dirty() {
				t.Fatal("undo after the focus change did not restore the saved document")
			}
		})
	}
}

func TestDiffMultiCopyCancelsComposition(t *testing.T) {
	for _, primary := range []int{0, 1} {
		t.Run(map[int]string{0: "first", 1: "last"}[primary], func(t *testing.T) {
			hs, v, e := diffMultiHarness(t, layoutInline, "foo\nfoo\n")
			e.ed.selectSpans([]cursor{{0, 3, -1}, {4, 7, -1}}, primary, false)
			hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputCompose, Text: "ni"})
			hs.settle()
			hs.command("copy")
			if got := hs.a.services.ReadClipboard(); got != "foo\nfoo" {
				t.Fatalf("copied %q, want both original selections", got)
			}
			expectText(t, e.ed, "foo\nfoo\n")
			expectSpans(t, e.ed, [2]int{0, 3}, [2]int{4, 7})
			expectDiffCompositionCancelled(t, e)
		})
	}
}

func TestDiffMultiPassivePointerKeepsComposition(t *testing.T) {
	for _, event := range []string{"hover", "scroll"} {
		t.Run(event, func(t *testing.T) {
			hs, left, old := diffMultiHarness(t, layoutSplit, "foo\nfoo\n")
			hs.a.splitRight()
			right := hs.a.activeTab().diff
			hs.settleDiff(right)
			e := diffEditOf(t, hs, right, old.f.path, 0)
			hs.settle()
			if e.doc != old.doc {
				t.Fatal("the diff panes do not share the document")
			}
			e.ed.selectSpans([]cursor{{0, 3, -1}, {4, 7, -1}}, 0, false)
			hs.tt.Compose("ni", 2)
			hs.settle()
			g := hs.a.diffGeometry(left, left.split, left.viewW)
			origin, ok := hs.tt.Find(locales.DiffPaneLabel())
			if !ok {
				t.Fatal("no passive diff pane")
			}
			row := diffEditRow(left, old.f.path, 1)
			if row < 0 {
				t.Fatal("no passive diff text row")
			}
			y, _ := hs.a.sideRowY(left, 1, row)
			x := origin.X + g.textX + g.right() + hs.a.font.charW - left.scroll.X
			y += origin.Y - left.scroll.Y + hs.a.font.lineH/2
			if event == "hover" {
				hs.tt.MoveTo(ui.Point{X: x, Y: y})
			} else {
				hs.tt.Scroll(ui.Point{X: x, Y: y}, 0, hs.a.font.lineH)
			}
			hs.settle()
			if !e.ed.composing || len(e.doc.hist.undo) != 0 {
				t.Fatal("a passive pointer event ended or recorded the pending composition")
			}
			hs.key(0, ui.KeyEscape)
			expectText(t, e.ed, "foo\nfoo\n")
			expectSpans(t, e.ed, [2]int{0, 3}, [2]int{4, 7})
			if e.doc.dirty() || len(e.doc.hist.undo) != 0 {
				t.Fatal("a passive pointer event left an edit or an undo step after cancellation")
			}
		})
	}
}

func TestDiffMultiMovesBeforeRowsCatchUp(t *testing.T) {
	for _, stage := range []string{"paused", "running", "layout"} {
		t.Run(stage, func(t *testing.T) {
			hs, v, path, _ := diffSelTab(t, layoutSplit)
			e := diffEditOf(t, hs, v, path, 5)
			hs.settle()
			hs.key(multiKey|ui.Alt, ui.KeyDown)
			hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEnter})
			hs.a.runDiffEditCommands(v, e)
			if stage != "paused" {
				e.f.started = e.f.started.Add(-diffViewPause)
				if !hs.a.refreshDiffFile(v, e.f) {
					t.Fatal("did not start comparing the edited document")
				}
			}
			if stage == "layout" {
				deadline := time.Now().Add(5 * time.Second)
				for e.f.running && time.Now().Before(deadline) {
					hs.a.drain()
					time.Sleep(time.Millisecond)
				}
				if e.f.running {
					t.Fatal("comparison did not finish")
				}
			}
			hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyDown})
			hs.a.runDiffEditCommands(v, e)
			all, _ := e.ed.spans()
			snap := e.doc.buf.Snapshot()
			if len(all) != 2 || snap.LineAt(all[0].caret) != 7 || snap.LineAt(all[1].caret) != 25 {
				t.Fatalf("movement used old diff lines: %v", all)
			}
		})
	}
}

func TestDiffMultiAddsBeforeRowsCatchUp(t *testing.T) {
	for _, column := range []bool{false, true} {
		t.Run(map[bool]string{false: "add", true: "column"}[column], func(t *testing.T) {
			hs, v, path, _ := diffSelTab(t, layoutSplit)
			e := diffEditOf(t, hs, v, path, 5)
			hs.settle()
			hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEnter})
			mods := multiKey | ui.Alt
			if column {
				mods |= ui.Shift
			}
			hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyDown, Mods: mods})
			hs.a.runDiffEditCommands(v, e)
			all, _ := e.ed.spans()
			snap := e.doc.buf.Snapshot()
			if len(all) != 2 || snap.LineAt(all[0].caret) != 6 || snap.LineAt(all[1].caret) != 7 {
				t.Fatalf("adding selections used old diff lines: %v", all)
			}
		})
	}
}

func TestDiffMultiCancelKeepsExternalEdit(t *testing.T) {
	const original = "foo\nfoo\nbar\n"
	for _, tc := range []struct {
		name      string
		recorded  bool
		at        int
		want      string
		secondary [2]int
	}{
		{"buffer", false, 11, original + "EXTERNAL\n", [2]int{4, 7}},
		{"editor", true, 11, original + "EXTERNAL\n", [2]int{4, 7}},
		{"between", false, 2, "fooEXTERNAL\n\nfoo\nbar\n", [2]int{13, 16}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hs, v, e := diffMultiHarness(t, layoutInline, original)
			e.ed.selectSpans([]cursor{{0, 3, -1}, {4, 7, -1}}, 0, false)
			hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputCompose, Text: "ni"})
			hs.settle()
			if tc.recorded {
				e.ed.edit(e.ed.sel, textEdit{tc.at, tc.at, "EXTERNAL\n"})
			} else {
				e.doc.buf.Replace(tc.at, tc.at, "EXTERNAL\n")
			}
			hs.a.diffInput(v, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEscape})
			hs.settleDiff(v)
			expectText(t, e.ed, tc.want)
			expectSpans(t, e.ed, [2]int{0, 3}, tc.secondary)
			if !e.doc.dirty() || e.compose != "" || e.ed.composing || e.ed.held {
				t.Fatal("cancelled composition retained state or hid the external edit")
			}
			hs.key(ui.Cmd, ui.KeyZ)
			expectText(t, e.ed, original)
			expectSpans(t, e.ed, [2]int{0, 3}, [2]int{4, 7})
			if e.doc.dirty() {
				t.Fatal("undo did not restore the saved document")
			}
			hs.key(ui.Cmd|ui.Shift, ui.KeyZ)
			expectText(t, e.ed, tc.want)
			expectSpans(t, e.ed, [2]int{0, 3}, tc.secondary)
		})
	}
}

func TestDiffMultiMiddleButtonColumnDrag(t *testing.T) {
	for _, mods := range []ui.Modifiers{0, ui.Shift} {
		t.Run(map[ui.Modifiers]string{0: "middle", ui.Shift: "shiftMiddle"}[mods], func(t *testing.T) {
			hs, v, path, at := diffSelTab(t, layoutSplit)
			e := diffEditOf(t, hs, v, path, 2)
			hs.settle()
			x0, y0 := at(diffEditRow(v, path, 2), 1, 1.3)
			x1, y1 := at(diffEditRow(v, path, 3), 1, 3.3)
			x0, x1 = x0-hs.a.window.SidebarWidth, x1-hs.a.window.SidebarWidth
			y0, y1 = y0-titleBarH-tabStripH-crumbsH, y1-titleBarH-tabStripH-crumbsH
			for _, event := range []ui.InputEvent{
				{Kind: ui.InputPointerDown, Button: 2, Mods: mods, X: x0, Y: y0},
				{Kind: ui.InputPointerMove, Button: 2, Mods: mods, X: x1, Y: y1},
				{Kind: ui.InputPointerUp, Button: 2, X: x1, Y: y1},
			} {
				if !hs.a.diffInput(v, event) {
					t.Fatalf("did not take middle-button column gesture: %+v", event)
				}
			}
			hs.settle()
			expectSpans(t, e.ed, [2]int{15, 17}, [2]int{24, 26})
		})
	}
}

func TestRemoveCursorsWhileTerminalHasKeyboard(t *testing.T) {
	hs, d := editHarness(t, "multi.txt", "foo\nfoo\n")
	d.selectSpans([]cursor{{0, 3, -1}, {4, 7, -1}}, 0, false)
	hs.a.keyFocus = placeTerminal
	hs.a.run("sel.removeCursors")
	hs.settle()
	expectSpans(t, d, [2]int{0, 3})
}
