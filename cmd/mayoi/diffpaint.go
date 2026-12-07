package main

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/git"
	"mayoi/internal/highlight"
	"mayoi/internal/linediff"
	"mayoi/locales"
)

// diffGeometry is where a diff's columns are, for its width.
type diffGeometry struct {
	numW  float32 // the width of a column of line numbers
	textX float32 // where the text starts, from the side's left
	half  float32 // the width of the left side, side by side
	// mid is the width of the gutter between the sides, side by side,
	// where the changes of one side join the other's and their arrows
	// stand: the right side starts past it.
	mid   float32
	viewW float32
	// cols are how many columns of text each side has room for, as the
	// lines wrap: of the one column only, in the unified layout.
	cols [2]int
}

// diffRailW is the width of the bar along the left of a diff's rows,
// colored as their lines changed.
const diffRailW = 3

// diffMidW is the width of the gutter between the sides of a split diff.
const diffMidW = 40

// right is where the right side of a split diff starts.
func (l diffGeometry) right() float32 { return l.half + l.mid }

// onRight reports whether x, from the diff's left, is on its right side:
// past the middle of the gutter between them.
func (l diffGeometry) onRight(x float32) bool { return x >= l.half+l.mid/2 }

// diffGutter is the room of the line numbers of n lines in a diff.
func (a *app) diffGutter(n int) float32 {
	return float32(max(len(strconv.Itoa(n)), 3))*a.font.charW + 16
}

func (a *app) diffGeometry(v *diffView, split bool, viewW float32) diffGeometry {
	n := 0
	for _, f := range v.files {
		n = max(n, len(f.old.lines), len(f.new.lines))
	}
	numW := a.diffGutter(n)
	l := diffGeometry{numW: numW, viewW: viewW}
	room := func(w float32) int { return max(int((w-l.textX-14)/a.font.charW), 8) }
	if split {
		l.mid = diffMidW
		l.textX = diffRailW + numW + 22
		width := max(viewW-l.mid, 0)
		least := min(l.textX+14+8*a.font.charW, width/2)
		ratio := v.splitRatio
		if ratio == 0 {
			ratio = 0.5
		}
		l.half = float32(math.Round(float64(clamp(width*ratio, least, width-least))))
		l.cols = [2]int{room(l.half), room(viewW - l.right())}
	} else {
		l.textX = diffRailW + 2*numW + 22
		l.cols = [2]int{room(viewW), 0}
	}
	return l
}

// rowUnder returns the row of a diff at a pointer's place in its
// content, x and y: on the right half of a split diff whose sides do not
// scroll together, the row the right side shows there.
func (a *app) rowUnder(v *diffView, x, y float32, l diffGeometry) int {
	right := v.split && l.onRight(x-v.scroll.X)
	if right {
		y -= a.rightShift(v)
	}
	if a.streams(v) {
		// The sides stand in streams of their own: the half the pointer
		// is on finds the row in its stream.
		return v.rowAtStream(v.sideTops[btoi(right)], y, a.font.lineH)
	}
	return v.rowAt(y, a.font.lineH)
}

// diffPaneUI shows a diff: its rows painted in a pane that scrolls both
// ways, keeping the line numbers in place, or down only as its lines wrap.
// While its writable side is edited, the edits run first, as a frame is
// built.
func (a *app) diffPaneUI(v *diffView) {
	onFrame(v, func() {
		a.refreshDiff(v)
		a.runDiffEdits(v, v.pane.FocusWithin())
	}, nil)
	ui.OnCleanup(func() { offFrame(v) })
	a.refreshDiff(v)
	liveOn(func() bool { return len(v.files) > 0 }, func(has bool) {
		if !has {
			live(func() { a.diffEmpty(v) })
			return
		}
		a.diffPane(v)
	})
}

// diffEmpty is what a diff without files shows: that its commit is read,
// its error, or that the work tree matches.
func (a *app) diffEmpty(v *diffView) {
	p := a.pal
	message := func(msg string) {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(p.editor), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Text(msg).Style(style.FontSize(13), style.TextColor(p.muted))
		})
	}
	// clean says the work tree has nothing to show, as source control does.
	clean := func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(p.editor), style.Align(style.Center), style.Justify(style.Center), style.Gap(6)).Children(func() {
			ui.Box().Style(style.Width(52), style.Height(52)).Style(style.Radius(26), style.Background(p.added.Alpha(0.13)), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
				ui.Icon(iconCheck).Style(style.FontSize(24), style.TextColor(p.added))
			})
			ui.Text(locales.DiffNoChanges()).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.text), style.Margin(8, 0, 0, 0))
			ui.Text(locales.DiffTreeMatches()).Style(style.FontSize(12.5), style.TextColor(p.muted))
		})
	}
	if cm := v.commit; cm != nil && len(v.files) == 0 {
		switch {
		case !cm.loaded:
			ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(p.editor))
		case cm.err != "":
			message(cm.err)
		case cm.rng != nil:
			message(locales.NoDifferencesBetween(git.ShortHash(cm.rng.first), git.ShortHash(cm.hash)))
		case cm.from != "":
			message(locales.NoDifferencesBetween(git.ShortHash(cm.from), git.ShortHash(cm.hash)))
		default:
			message(locales.DiffCommitNoFiles())
		}
		return
	}
	switch {
	case a.diffContext(v).git.looked && a.diffContext(v).git.repo == nil:
		message(locales.DiffNotRepo())
	case a.diffContext(v).git.status != nil:
		clean()
	default:
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(p.editor))
	}
}

// diffPane is a diff's pane, made once: it keeps the keyboard and where it
// scrolls, and its rows, painted, are made anew each frame.
func (a *app) diffPane(v *diffView) {
	pane := ui.ScrollView().Style(style.Overflow(style.ScrollBoth), style.Width(style.Fill), style.Height(style.Fill),
		style.Background(follow(func() style.Color { return a.pal.editor }))).Key("diff").TrackScroll(v.scroll.bound()).Ref(&v.pane).Ref(&v.scroll.el).
		Focusable().FocusRing(false).Label(locales.DiffPaneLabel())
	a.takeKeys(pane, placeDiff, func(ev ui.InputEvent) bool {
		l := v.geo
		if ev.Kind == ui.InputScroll && v.split && !a.settings.DiffSyncScroll && l.onRight(ev.X) {
			// The right side scrolls on its own.
			v.sideY = clamp(v.sideY+ev.DY, 0, max(0, v.contentH-v.viewH))
			return true
		}
		return a.diffInput(v, ev)
	}).Children(func() {
		live(func() { a.diffRows(v) })
		// The handle stays on the seam as the diff scrolls in either
		// direction.
		ui.Show(follow(func() bool { return v.split }), func() {
			a.splitter(edgeLeft, func(d float32) {
				l := v.geo
				width := max(l.viewW-l.mid, 1)
				least := min(l.textX+14+8*a.font.charW, width/2)
				ratio := v.splitRatio
				if ratio == 0 {
					ratio = 0.5
				}
				// Preserve subpixel movement instead of feeding back the
				// rounded painted width.
				v.splitRatio = clamp(width*ratio+d, least, width-least) / width
			}).Style(style.Left(follow(func() float32 { return v.scroll.X + v.geo.half - 2 }))).
				Label(locales.DiffResizeSides()).OnInput(func(ui.InputEvent) bool {
				// Leave the gesture to the splitter, bypassing the pane's
				// text selection.
				return false
			})
		})
	})
}

// diffRows is the rows of a diff's pane as the frame shows them.
func (a *app) diffRows(v *diffView) {
	p, f := a.pal, a.font
	lineH, charW := f.lineH, f.charW
	view := v.pane.Bounds()
	if view.W > 0 {
		v.viewW, v.viewH = view.W, view.H
	}
	v.split = a.splits(v, v.viewW)
	l := a.diffGeometry(v, v.split, v.viewW)
	var card *commitCard
	if v.commit != nil && v.commit.pr == nil {
		card = a.layOutCommitCard(v, cardWidth(v.viewW))
		v.commit.lines = card.lines
	}
	a.layoutRows(v, l)
	a.endHiddenDiffEdit(v)
	rows := v.rows
	wrap := v.built.wrap
	widest := 0
	for _, file := range v.files {
		widest = max(widest, file.widest)
	}
	textW := float32(widest)*charW + textPadR
	contentW := max(view.W, l.textX+textW)
	if v.split {
		contentW = view.W + max(0, textW-(min(l.half, view.W-l.right())-l.textX))
	}
	if wrap {
		contentW, v.scroll.X = view.W, 0
	}
	contentH := 2*editorPadY + float32(v.tops[len(rows)])*lineH
	v.geo, v.contentH = l, contentH
	switch {
	case a.streams(v) && a.settings.DiffSyncScroll:
		v.followStreams(lineH, v.viewH)
	case v.split && !a.settings.DiffSyncScroll:
		v.sideY = clamp(v.sideY, 0, max(0, contentH-v.viewH))
	}
	if j := v.jump; j >= 0 && view.H > 0 {
		v.jump = -1
		if j < len(rows) {
			y := editorPadY + float32(v.tops[j])*lineH
			h := float32(rows[j].h) * lineH
			top := v.scroll.Y
			switch v.jumpTo {
			case jumpTop:
				top = y
			case jumpReveal:
				if y < top {
					top = y
				} else if y+h > top+view.H {
					top = y + h - view.H
				}
			default:
				if y < top || y+h > top+view.H {
					top = y - view.H/3
				}
			}
			top = clamp(top, 0, max(0, contentH-view.H))
			// Going to a change, a file or a note glides there when it
			// is near, as an editor's going to a line does; revealing a
			// row as the keys move along does not, nor does a long way.
			if d := top - v.scroll.Y; v.glide && d != 0 && max(d, -d) < 3*view.H {
				v.scroll.ScrollTo(v.scroll.X, top, ui.Animation{Duration: motionMove, Ease: ui.EaseOut})
				v.glideY = top
			} else {
				v.scroll.Y = top
			}
		}
	}
	// While the view glides, the rows painted are those of the way it
	// goes, as it is drawn on the way.
	lo, hi := v.scroll.Y, v.scroll.Y
	if ui.Untrack(v.scroll.bound().Scrolling) {
		lo, hi = min(lo, v.glideY), max(hi, v.glideY)
	}
	first, last := 0, -1
	if len(rows) > 0 {
		first, last = v.rowAt(lo, lineH), v.rowAt(hi+view.H, lineH)
	}
	// The rows painted are those each side shows, where the sides do not
	// scroll together or stand in streams of their own.
	paintFirst, paintLast := first, last
	if streams := a.streams(v); v.split && (streams || !a.settings.DiffSyncScroll) && len(rows) > 0 {
		for side, top := range [2]float32{v.scroll.Y, v.sideY} {
			lo, hi := v.rowAt(top, lineH), v.rowAt(top+view.H, lineH)
			if streams {
				lo, hi = v.rowAtStream(v.sideTops[side], top, lineH), v.rowAtStream(v.sideTops[side], top+view.H, lineH)
			}
			paintFirst, paintLast = min(paintFirst, lo), max(paintLast, hi)
		}
	}
	// The files read are those within a view's height of it, and the
	// source control view chooses the file chosen, or at its top.
	if len(rows) > 0 {
		pad := int(view.H/lineH) + 1
		v.near = [2]int{rows[max(0, first-pad)].file, rows[min(len(rows)-1, last+pad)].file + 1}
		at := v.focusRowAt(v.topRow(lineH))
		if v.cursor >= first && v.cursor <= last {
			at = v.cursor
		}
		if at >= 0 && v.commit != nil {
			v.tree.top = v.files[rows[at].file]
		}
		if at >= 0 {
			if fl := v.files[rows[at].file]; fl != v.synced && v.commit == nil {
				v.synced = fl
				a.post(func() { a.chooseScmFile(fl) })
			}
		}
	}
	// The lines of each side of each file in view, to highlight.
	for k := first; k <= last; {
		file := rows[k].file
		lo, hi := [2]int{-1, -1}, [2]int{-1, -1}
		for ; k <= last && rows[k].file == file; k++ {
			if rows[k].kind != rowLine {
				continue
			}
			for side, n := range [2]int{rows[k].old, rows[k].new} {
				if n >= 0 {
					if lo[side] < 0 {
						lo[side] = n
					}
					hi[side] = n
				}
			}
		}
		fl := v.files[file]
		for side := range 2 {
			if s := fl.side(side == 1); lo[side] >= 0 && s.src != nil {
				a.highlighter(fl, s).Request(s.src, lo[side], hi[side])
			}
		}
	}
	sticky, stickyY := v.stickyHeader(lineH)
	focused := v.pane.FocusWithin()
	{
		box := ui.Box().Style(style.Width(contentW), style.Height(contentH))
		key := fmt.Sprintf("diff-%p", v)
		// The buttons of the file's header under the pointer, or chosen.
		onSticky := func(y float32) bool { return sticky >= 0 && y >= stickyY && y < stickyY+lineH }
		hovered, hoverRight := -1, false
		var pointerX, pointerY float32
		pointerOK := false
		if x, y, ok := pointerAt(box, key); ok {
			{
				pointerX, pointerY, pointerOK = x, y, true
				hovered = a.rowUnder(v, x, y, l)
				hoverRight = v.split && l.onRight(x-v.scroll.X)
				if onSticky(y) {
					hovered = sticky
				}
			}
		}
		var buttons, hunkButtons, cardRect, commentButton ui.Rect
		buttonRow := -1
		buttonSpace := func(row int) float32 {
			if row == buttonRow {
				return buttons.W + 10
			}
			return 0
		}
		var arrowRects, viewedRects []ui.Rect
		glow := map[int]float32{}
		box.Children(func() {
			if card != nil && first == 0 && rows[0].kind == rowCommit {
				cardRect = ui.Rect{X: v.scroll.X, Y: editorPadY + float32(v.tops[0])*lineH, W: view.W, H: float32(rows[0].h) * lineH}
				a.commitCardUI(v, card, cardRect.X, cardRect.Y, cardRect.W, cardRect.H)
			}
			for _, i := range []int{hovered, v.cursor} {
				if i != sticky && (i < first || i > last) || i < 0 || rows[i].kind != rowFile || buttons.W > 0 {
					continue
				}
				y := editorPadY + float32(v.tops[i])*lineH
				if i == sticky {
					y = stickyY
				}
				buttons = a.fileButtons(v, v.files[rows[i].file], v.scroll.X+view.W, y)
				buttonRow = i
			}
			viewedRects = a.viewedMarks(v, first, last, sticky, stickyY, v.scroll.X+view.W)
			// The cards of the notes in view.
			for i := first; i <= last; i++ {
				if rows[i].kind != rowComment {
					continue
				}
				if n := a.review.noteAt(rows[i].n); n != nil {
					y := editorPadY + float32(v.tops[i])*lineH
					noteX, noteW := noteGeometry(l, v.split, n.oldSide)
					card := a.noteCardBox(fmt.Sprintf("note:%p", n), v.scroll.X+noteX, y+noteInset, noteW, float32(rows[i].h)*lineH-2*noteInset)
					card.Children(func() { a.noteCard(n, nil, noteTextW(noteW)) })
				} else if th := v.threadAt(rows[i].n); th != nil {
					y := editorPadY + float32(v.tops[i])*lineH
					noteX, noteW := noteGeometry(l, v.split, th.OldSide)
					card := a.noteCardBox("thread:"+th.ID, v.scroll.X+noteX, y+noteInset, noteW, float32(rows[i].h)*lineH-2*noteInset)
					card.Children(func() { a.threadCard(v, th, noteTextW(noteW)) })
				}
			}
			// A button by the line under the pointer comments on it, unless
			// the pointer chooses rows.
			if hovered >= first && hovered <= last && hovered != sticky && rows[hovered].kind == rowLine && !v.dragged {
				row := rows[hovered]
				x := diffRailW + 2*l.numW + 3
				y := editorPadY + float32(v.tops[hovered])*lineH
				if v.split {
					x = diffRailW + l.numW + 3
					side := btoi(row.new >= 0 && (row.old < 0 || hoverRight))
					if side == 1 {
						x += l.right()
					}
					y, _ = a.sideRowY(v, side, hovered)
				}
				y += (lineH - lineCommentSize) / 2
				commentButton = a.lineCommentButton(v, hovered, v.scroll.X+x, y)
			}
			// The buttons of the run of changes under the pointer, or chosen.
			for _, i := range []int{hovered, v.cursor} {
				h := v.hunkHead(i)
				if h < first || h > last || hunkButtons.W > 0 {
					continue
				}
				// Not under the header that sticks at the top.
				if y := editorPadY + float32(v.tops[h])*lineH; sticky >= 0 && y < stickyY+lineH {
					continue
				}
				hunkButtons = a.hunkButtons(v, h, v.scroll.X+view.W, contentW, editorPadY+float32(v.tops[h])*lineH)
			}
			// The arrow of every change in view that can be applied: the
			// lines of one of its sides put in place of its lines of the
			// other.
			hot := -1
			inLo, inHi := v.startsIn(paintFirst, paintLast)
			for k := inLo; k < inHi; k++ {
				if r, on := a.hunkArrowUI(v, k, paintFirst, paintLast, l); r.W > 0 {
					arrowRects = append(arrowRects, r)
					if on {
						hot = k
					}
				}
			}
			// The change whose arrow the pointer is on glows, to show what
			// the arrow takes, and fades as it leaves.
			for k := inLo; k < inHi; k++ {
				if _, to := v.hunkRows(k); v.starts[k] <= paintLast && to > paintFirst {
					if g := animate(fmt.Sprintf("%s-glow-%d", key, k), unit(k == hot), 140*time.Millisecond); g > 0 {
						glow[k] = g
					}
				}
			}
		})
		v.controls = append(v.controls[:0], buttons, hunkButtons, cardRect, commentButton)
		v.controls = append(append(v.controls, arrowRects...), viewedRects...)
		// Dragging from a row chooses the rows to the one under the pointer.
		if pressed(box, key) {
			if _, y, ok := pointerAt(box, key); ok && len(rows) > 0 && !onSticky(y) {
				i := v.rowAt(y, lineH)
				switch {
				case v.press < 0:
					v.press, v.dragged = i, false
				case i != v.press || v.dragged:
					if v.press < len(rows) && rows[v.press].kind == rowLine && i != v.cursor {
						v.dragged = true
						v.anchor = v.press
						v.setCursor(i)
						v.jumpRow(i, jumpReveal)
					}
				}
			}
		} else {
			v.press = -1
		}
		// A click chooses a row, and opens a gap or folds a file; a double
		// click opens the file at a line, unless its first click did that.
		// Shift chooses the rows from the one chosen to it.
		arrowed := func(x, y float32) bool {
			in := func(r ui.Rect) bool { return r.Contains(ui.Point{X: x, Y: y}) }
			return slices.ContainsFunc(arrowRects, in) || slices.ContainsFunc(viewedRects, in)
		}
		box.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind != ui.PointerRelease || ev.Button != 0 || ev.Clicks < 1 {
				return
			}
			double := ev.Clicks == 2
			pt := ui.Point{X: ev.X, Y: ev.Y}
			if x, y := ev.X, ev.Y; len(rows) > 0 && !buttons.Contains(pt) && !hunkButtons.Contains(pt) && !cardRect.Contains(pt) &&
				!commentButton.Contains(pt) && !arrowed(x, y) {
				i := a.rowUnder(v, x, y, l)
				stuck := onSticky(y)
				if stuck {
					i = sticky
				}
				shift := ev.Mods&ui.Shift != 0
				dragged := v.dragged
				v.dragged = false
				a.post(func() {
					if i >= len(v.rows) || !stuck && v.rows[i].kind == rowComment {
						return
					}
					v.pane.Focus()
					if !shift {
						v.clearTextSel()
					}
					if dragged {
						return
					}
					if shift && !stuck && !double {
						at := v.anchor
						if at < 0 {
							at = max(v.cursor, 0)
						}
						v.setCursor(i)
						v.anchor = at
						return
					}
					v.anchor = -1
					if stuck {
						// The file folds under its header, which shows at the top.
						v.setCursor(i)
						v.acted = true
						a.activateRow(v, i, false)
						v.jumpRow(i, jumpTop)
						return
					}
					if double {
						if !v.acted {
							a.activateRow(v, i, true)
						}
						return
					}
					v.setCursor(i)
					v.acted = v.rows[i].kind != rowLine && v.rows[i].kind != rowHunk
					a.activateRow(v, i, false)
				})
			}
		})
		box.Draw(func(pt *ui.Painter, r ui.Rect) {
			vx, vy := r.X+v.scroll.X, r.Y+v.scroll.Y // the view's corner
			_, numH := spanSize(f.span("0", style.Color{}))
			mid := (lineH - numH) / 2
			txt := func(x, y float32, s string, col style.Color) float32 {
				span := f.span(s, col)
				w, _ := spanSize(span)
				pt.RichText(x, y+mid, 0, span)
				return w
			}
			number := func(n int, right, y float32, col style.Color) {
				label := strconv.Itoa(n + 1)
				txt(right-float32(len(label))*charW, y, label, col)
			}
			rail := func(x, y, h float32, col style.Color) {
				pt.Fill(ui.Rect{X: x, Y: y, W: diffRailW, H: h}, col, 0)
			}
			dim := func(col style.Color) style.Color { return col.Mix(p.editor, 0.55) }
			neutral := p.gutter.Alpha(0.45)
			// Highlight None leaves the lines changed untinted: their
			// rails, marks and numbers still say so.
			tinted := a.diffHighlightOf() != highlightNone
			// A bar by the rail along the lines of each note.
			notes := a.diffNotes(v)
			noted := func(x, y, h float32, row diffRow, old bool) {
				if notedLine(v, notes, row, old) {
					pt.Fill(ui.Rect{X: x + diffRailW + 1, Y: y, W: 2, H: h}, p.accent, 0)
				}
			}
			for i := paintFirst; i <= paintLast; i++ {
				row := &rows[i]
				file := v.files[row.file]
				y := r.Y + editorPadY + float32(v.tops[i])*lineH
				h := float32(row.h) * lineH
				full := ui.Rect{X: vx, Y: y, W: view.W, H: h}
				switch row.kind {
				case rowSpace:
					continue
				case rowComment:
					rail(vx, y, h, neutral)
					if i == v.cursor {
						pt.Fill(ui.Rect{X: vx, Y: y, W: diffRailW, H: h}, p.accent, 0)
					}
					if v.split {
						// The sides go on past the card, under one of them.
						rail(vx+l.right(), y, h, neutral)
						a.paintDiffMid(pt, vx, y, h, l)
					}
				case rowCommit:
					a.paintCommitCard(pt, full)
				case rowFile:
					a.paintFileHeader(pt, file, full, i == hovered, buttonSpace(i), txt)
				case rowSection:
					a.paintSection(pt, file.base, v.sections[btoi(file.base == diffStaged)], full)
				case rowNote:
					// Said of the file, not a line of it: in the window's font.
					uiText(pt, vx+l.textX, y, lineH, row.label, 12.5, 400, p.faint)
				case rowImage:
					a.paintDiffPictures(pt, v, file, ui.Rect{X: vx, Y: y, W: view.W, H: h}, r.X+pointerX, r.Y+pointerY, pointerOK)
				case rowHunk:
					pt.Fill(full, p.text.Alpha(0.035), 0)
					rail(vx, y, h, neutral)
					at := vx + diffRailW + 10
					head, scope := row.label, ""
					if k := strings.Index(row.label[min(3, len(row.label)):], " @@"); k >= 0 {
						head, scope = row.label[:k+6], row.label[k+6:]
					}
					at += txt(at, y, head, p.faint)
					txt(at, y, scope, p.muted)
				case rowGap:
					bg := p.text.Alpha(0.025)
					if i == hovered {
						bg = p.accent.Alpha(0.08)
					}
					pt.Fill(full, bg, 0)
					rail(vx, y, h, neutral)
					col := p.muted
					if i == hovered {
						col = p.text
					}
					at := vx + diffRailW + 10
					pt.Icon(iconUnfold, ui.Rect{X: at, Y: y + h/2 - 6, W: 12, H: 12}, col)
					uiText(pt, at+18, y, h, locales.DiffShowUnchanged(row.n), headerFontSize, 400, col)
				case rowLine:
					if v.split {
						for side := range 2 {
							x0 := vx + float32(side)*l.right()
							w := l.half
							if side == 1 {
								w = view.W - l.right()
							}
							n, tint := row.old, p.removed
							if side == 1 {
								n, tint = row.new, p.added
							}
							ys, hs := a.sideRowY(v, side, i)
							ys += r.Y
							if n < 0 && a.streams(v) {
								// Where the rows do not align, the side has
								// none of this row's lines: it closes up,
								// rather than show filler.
								continue
							}
							clip := a.runClip(v, i, ui.Rect{X: x0, Y: vy - r.Y, W: w, H: view.H})
							clip.Y += r.Y
							pt.Clip(clip, 0, func() {
								if n < 0 {
									a.paintFiller(pt, ui.Rect{X: x0, Y: ys, W: w, H: hs})
									return
								}
								changed := row.hunk >= 0
								if changed && tinted {
									pt.Fill(ui.Rect{X: x0, Y: ys, W: w, H: hs}, tint.Alpha(0.16), 0)
								}
								peer := -1
								if changed && row.old >= 0 && row.new >= 0 {
									peer = row.new
									if side == 1 {
										peer = row.old
									}
								}
								pt.Clip(ui.Rect{X: x0 + l.textX - 4, Y: vy, W: w - l.textX + 4, H: view.H}, 0, func() {
									tx := r.X + float32(side)*l.right() + l.textX
									a.paintDiffSel(pt, v, i, side, tx, ys, l.cols[side], focused)
									a.paintDiffHits(pt, v, file, row, side, tx, ys, l.cols[side])
									a.paintDiffLine(pt, file, side == 1, n, peer, tx, ys, tint, l.cols[side], wrap)
								})
								numCol := p.gutter
								switch {
								case changed && v.inCurrent(row):
									rail(x0, ys, hs, tint)
									numCol = tint
								case changed:
									rail(x0, ys, hs, dim(tint))
									numCol = tint
								default:
									rail(x0, ys, hs, neutral)
								}
								number(n, x0+diffRailW+l.numW, ys, numCol)
								noted(x0, ys, hs, *row, side == 0)
								if changed {
									mark := "-"
									if side == 1 {
										mark = "+"
									}
									txt(x0+diffRailW+l.numW+8, ys, mark, tint)
								}
							})
						}
						a.paintDiffMid(pt, vx, y, h, l)
						break
					}
					changed := row.hunk >= 0
					tint := p.added
					if row.new < 0 {
						tint = p.removed
					}
					if changed && tinted {
						pt.Fill(ui.Rect{X: r.X, Y: y, W: max(r.W, view.W), H: h}, tint.Alpha(0.16), 0)
					}
					n, newSide := row.line()
					pt.Clip(ui.Rect{X: vx + l.textX - 4, Y: vy, W: view.W - l.textX + 4, H: view.H}, 0, func() {
						a.paintDiffSel(pt, v, i, -1, r.X+l.textX, y, l.cols[0], focused)
						a.paintDiffHits(pt, v, file, row, -1, r.X+l.textX, y, l.cols[0])
						a.paintDiffLine(pt, file, newSide, n, row.peer, r.X+l.textX, y, tint, l.cols[0], wrap)
					})
					// The gutter, which stays as the text scrolls sideways.
					gut := ui.Rect{X: vx, Y: y, W: l.textX - 4, H: h}
					pt.Fill(gut, p.editor, 0)
					numCol := p.gutter
					switch {
					case changed:
						pt.Fill(gut, tint.Alpha(0.16), 0)
						numCol = tint
						if v.inCurrent(row) {
							rail(vx, y, h, tint)
						} else {
							rail(vx, y, h, dim(tint))
						}
					default:
						rail(vx, y, h, neutral)
					}
					noted(vx, y, h, *row, row.new < 0)
					if row.old >= 0 {
						number(row.old, vx+diffRailW+l.numW, y, numCol)
					}
					if row.new >= 0 {
						number(row.new, vx+diffRailW+2*l.numW, y, numCol)
					}
					if changed {
						mark := "+"
						if row.new < 0 {
							mark = "-"
						}
						txt(vx+diffRailW+2*l.numW+8, y, mark, tint)
					}
				}
				if v.selected(i) && row.kind != rowComment {
					pt.Fill(full, p.accent.Alpha(0.12), 0)
					pt.Fill(ui.Rect{X: vx, Y: y, W: diffRailW, H: h}, p.accent.Alpha(0.6), 0)
				}
				if i == v.cursor && row.kind != rowComment {
					col := p.text.Alpha(0.05)
					if focused {
						col = p.text.Alpha(0.09)
					}
					left, right := full, ui.Rect{}
					if v.split && (a.rightShift(v) != 0 || a.streams(v)) && row.kind == rowLine {
						// The row shows where each side has it.
						ly, lh := a.sideRowY(v, 0, i)
						ry, rh := a.sideRowY(v, 1, i)
						left = ui.Rect{X: vx, Y: r.Y + ly, W: l.half, H: lh}
						right = ui.Rect{X: vx + l.right(), Y: r.Y + ry, W: view.W - l.right(), H: rh}
					}
					pt.Fill(left, col, 0)
					if right.W > 0 {
						pt.Fill(right, col, 0)
					}
					pt.Fill(ui.Rect{X: vx, Y: left.Y, W: diffRailW, H: left.H}, p.accent, 0)
				}
			}
			if v.split {
				a.paintDiffBands(pt, v, l, r, view, paintFirst, paintLast, glow)
			}
			a.paintDiffGlow(pt, v, l, r, view, paintFirst, paintLast, glow)
			a.paintDiffFlash(pt, v, l, r, view, paintFirst, paintLast)
			// The selection and the caret of the side being edited.
			if e := v.editing; e != nil {
				a.paintDiffEdit(pt, v, e, l, first, last, r, focused)
			}
			// The header of the file at the top, over its lines.
			if sticky >= 0 {
				head := ui.Rect{X: vx, Y: r.Y + stickyY, W: view.W, H: lineH}
				pt.Shadow(head, 0, 0, 2, 6, 0, p.shadow)
				a.paintFileHeader(pt, v.files[rows[sticky].file], head, hovered == sticky, buttonSpace(sticky), txt)
				if v.cursor == sticky {
					col := p.text.Alpha(0.05)
					if focused {
						col = p.text.Alpha(0.09)
					}
					pt.Fill(head, col, 0)
					pt.Fill(ui.Rect{X: vx, Y: head.Y, W: diffRailW, H: lineH}, p.accent, 0)
				}
			}
			// Along the right edge, the hunks of every file.
			if total := v.tops[len(rows)]; total > 1 {
				right := vx + view.W - 10
				for _, at := range v.starts {
					s := rows[at]
					end := at
					for end < len(rows) && rows[end].changed() && rows[end].hunk == s.hunk && rows[end].file == s.file {
						end++
					}
					hk := v.files[s.file].hunks[s.hunk]
					y0 := vy + float32(v.tops[at])/float32(total)*view.H
					hh := max(float32(v.tops[end]-v.tops[at])/float32(total)*view.H, 2)
					col := p.changed
					switch {
					case hk.ALen == 0:
						col = p.added
					case hk.BLen == 0:
						col = p.removed
					}
					pt.Fill(ui.Rect{X: right, Y: y0, W: 3, H: hh}, col, 0)
				}
				// And the cards of the notes.
				for _, at := range v.cards {
					y0 := vy + float32(v.tops[at])/float32(total)*view.H
					pt.Fill(ui.Rect{X: right + 4, Y: y0 - 1, W: 5, H: 3}, p.accent, 1)
				}
			}
		})
	}
}

// statusWord names a letter of Git's, as a file's header says it.
func statusWord(letter byte) string {
	switch letter {
	case 'M':
		return locales.StatusModified()
	case 'A':
		return locales.StatusAdded()
	case 'D':
		return locales.StatusDeleted()
	case 'R':
		return locales.StatusRenamed()
	case 'C':
		return locales.StatusConflict()
	case 'T':
		return locales.StatusTypeChanged()
	case 'U':
		return locales.StatusUntracked()
	}
	return ""
}

// diffStatBlocks is how many blocks the bar of a file's header has, which
// shows how its changes add and remove lines, as GitHub's does.
const diffStatBlocks = 5

// headerFontSize is the size of the text of the headers of a diff.
const headerFontSize = 12

// uiText paints s in the window's font at x, centered in a row y and h
// tall, and returns its width.
func uiText(pt *ui.Painter, x, y, h float32, s string, size float32, weight int, col style.Color) float32 {
	span := ui.Span{Text: s, Style: style.Of(style.FontSize(size), style.FontWeight(style.Weight(weight)), style.TextColor(col))}
	w, th := spanSize(span)
	pt.RichText(x, y+(h-th)/2, 0, span)
	return w
}

// fileHeaderRight is how far from the right of a file's header its
// counts start, as it paints them: the lines added and removed and the
// bar of blocks after them.
func (a *app) fileHeaderRight(f *diffFile) float32 {
	right := float32(18)
	if f.prPath != "" {
		right += a.viewedW
	}
	if !f.loaded || f.binary {
		return right
	}
	add, del := f.counts()
	return right + float32(len([]rune(fmt.Sprintf("+%d −%d", add, del))))*a.font.charW + 10 + diffStatBlocks*8
}

// viewedMarks are the boxes of the headers in view of the files of a pull
// request's diff, rows first to last and the header that sticks at the
// top, which mark a file viewed on GitHub; their right is at right. It
// returns where they are.
func (a *app) viewedMarks(v *diffView, first, last, sticky int, stickyY, right float32) []ui.Rect {
	pr := v.commit
	if pr == nil || pr.pr == nil {
		return nil
	}
	p, lineH := a.pal, a.font.lineH
	label := locales.PrViewed()
	tw, _ := spanSize(ui.Span{Text: label, Style: style.FontSize(11.5)})
	// The box, its label and its padding, and the gap before the counts.
	a.viewedW = 12 + 5 + tw + 2*6 + 8
	var rects []ui.Rect
	rows := v.rows
	mark := func(i int, y float32) {
		f := v.files[rows[i].file]
		if f.prPath == "" {
			return
		}
		on, ok := v.fileViewed(f), pr.pr.viewedOK && !pr.pr.marking[f.prPath]
		w := a.viewedW - 8
		r := ui.Rect{X: right - 18 - w, Y: y, W: w, H: lineH}
		rects = append(rects, r)
		b := ui.ButtonBase().Key("viewed:"+f.path).Style(style.Position(style.Absolute), style.Left(r.X), style.Top(y+(lineH-20)/2), style.Width(w), style.Height(20), style.Padding(0, 6), style.Gap(5), style.Radius(4), style.Align(style.Center)).Role(ui.RoleCheckBox).Label(label).Checked(on).Disabled(!ok)
		if ok {
			b.Style(style.Hover(style.Background(p.hover)))
		}
		b.Style(hoverFade)
		b.Children(func() {
			box := ui.Box().Style(style.Width(12), style.Height(12)).Style(style.Radius(3), style.BorderColor(p.muted), style.Justify(style.Center), style.Align(style.Center), style.NoShrink(true), style.BorderWidth(1, 1, 1, 1))
			if on {
				box.Style(style.Background(p.fill), style.BorderColor(p.fill))
			}
			box.Children(func() {
				if on {
					ui.Icon(iconCheck).Style(style.FontSize(10), style.TextColor(p.fillText))
				}
			})
			col := p.muted
			if on {
				col = p.text
			}
			ui.Text(label).Style(style.FontSize(11.5), style.TextColor(col), style.SingleLine(true))
		})
		if ok {
			b.OnClick(func() { a.post(func() { a.toggleViewed(v, f) }) })
		}
	}
	for i := max(first, 0); i <= last && i < len(rows); i++ {
		y := editorPadY + float32(v.tops[i])*lineH
		if rows[i].kind != rowFile || i == sticky || sticky >= 0 && y < stickyY+lineH {
			continue
		}
		mark(i, y)
	}
	if sticky >= 0 && sticky < len(rows) && rows[sticky].kind == rowFile {
		mark(sticky, stickyY)
	}
	return rects
}

// paintFileHeader paints the header of a file in the diff of every file:
// whether its lines show, its icon, path and state, and the lines its
// changes add and remove, in numbers and in a bar.
func (a *app) paintFileHeader(pt *ui.Painter, f *diffFile, r ui.Rect, hovered bool, buttonSpace float32, txt func(x, y float32, s string, col style.Color) float32) {
	p := a.pal
	bg := p.chrome
	if hovered {
		bg = p.text.Alpha(0.035).Over(p.chrome)
	}
	pt.Fill(r, bg, 0)
	pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, p.border, 0)
	pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, p.border, 0)
	mid := r.Y + r.H/2
	x := r.X + diffRailW + 8
	chevron := iconChevronDown
	if f.folded {
		chevron = iconChevronRight
	}
	pt.Icon(chevron, ui.Rect{X: x, Y: mid - 6, W: 12, H: 12}, p.muted)
	x += 18
	name := filepath.Base(f.path)
	icon, iconCol := entryIcon(p, f.entry, name)
	paintIcon(pt, icon, ui.Rect{X: x, Y: mid - 7, W: 14, H: 14}, iconCol)
	x += 20
	rel := a.relOrPath(f.path)
	if f.buffers != nil {
		rel = f.buffers.label(0) + " ↔ " + f.buffers.label(1)
	}
	dir := ""
	if k := strings.LastIndexAny(rel, `/\`); k >= 0 && f.buffers == nil {
		dir, rel = rel[:k+1], rel[k+1:]
	}
	if (f.base == diffStaged || f.base == diffCommit) && f.entry.Orig != "" {
		dir = a.relOrPath(f.entry.Orig) + " → " + dir
	}
	nameCol := p.text
	if f.letter == 'D' {
		nameCol = p.muted
	}
	// The path shares the row with the counts and, while hovered or
	// selected, the file actions. The filename keeps its extension and
	// comes first, then the status pill, then the directory, which loses
	// its beginning; none of them may cross that edge.
	right := r.X + r.W - a.fileHeaderRight(f) - buttonSpace - 10
	room := max(float32(0), right-x)
	nameSpan := fitHeaderSpan(pt, ui.Span{Text: rel, Style: style.Of(style.FontSize(headerFontSize), style.FontWeight(600), style.TextColor(nameCol))}, room, false)
	nameW, _ := spanSize(nameSpan)
	var pill ui.Span
	pillW := float32(0)
	if word := statusWord(f.letter); word != "" {
		pill = ui.Span{Text: word, Style: style.Of(style.FontSize(10.5), style.FontWeight(600), style.TextColor(gitColor(p, f.letter)))}
		if w, _ := spanSize(pill); nameSpan.Text == rel && nameW+w+20 <= room {
			pillW = w + 20
		}
	}
	dirSpan := fitHeaderSpan(pt, ui.Span{Text: dir, Style: style.Of(style.FontSize(headerFontSize), style.FontWeight(400), style.TextColor(p.muted))}, max(float32(0), room-nameW-pillW), true)
	spans := []ui.Span{dirSpan, nameSpan}
	// A rename's arrow stays faint, wherever the directory was cut.
	if k := strings.LastIndex(dirSpan.Text, " → "); k >= 0 && f.entry.Orig != "" {
		from, arrow, to := dirSpan, dirSpan, dirSpan
		from.Text, arrow.Text, to.Text = dirSpan.Text[:k], " → ", dirSpan.Text[k+len(" → "):]
		arrow.Style = style.Of(arrow.Style, style.TextColor(p.faint))
		spans = []ui.Span{from, arrow, to, nameSpan}
	}
	if room > 0 {
		pt.Clip(ui.Rect{X: x, Y: r.Y, W: room, H: r.H}, 0, func() {
			textW, h := spanSize(spans...)
			pt.RichText(x, r.Y+(r.H-h)/2, 0, spans...)
			x += textW
		})
	}
	if pillW > 0 {
		w, th := spanSize(pill)
		box := ui.Rect{X: x + 8, Y: mid - 8, W: w + 12, H: 16}
		pt.Fill(box, gitColor(p, f.letter).Alpha(0.14), 8)
		pt.RichText(box.X+6, mid-th/2, 0, pill)
	}
	if !f.loaded || f.binary {
		return
	}
	add, del := f.counts()
	plus, minus := fmt.Sprintf("+%d", add), fmt.Sprintf(" −%d", del)
	at := r.X + r.W - a.fileHeaderRight(f)
	addCol, delCol := p.added, p.removed
	if add == 0 {
		addCol = p.faint
	}
	if del == 0 {
		delCol = p.faint
	}
	at += txt(at, r.Y, plus, addCol)
	at += txt(at, r.Y, minus, delCol)
	// The bar: blocks green for the lines added, red for those removed,
	// in proportion, and gray for none.
	at += 10
	green, red := 0, 0
	if total := add + del; total > 0 {
		green = int(float32(add)/float32(total)*diffStatBlocks + 0.5)
		red = diffStatBlocks - green
		if add > 0 && green == 0 {
			green, red = 1, red-1
		}
		if del > 0 && red == 0 {
			green, red = green-1, 1
		}
	}
	for i := range diffStatBlocks {
		col := p.text.Alpha(0.12)
		switch {
		case i < green:
			col = p.added
		case i < green+red:
			col = p.removed
		}
		pt.Fill(ui.Rect{X: at + float32(i)*8, Y: mid - 3.5, W: 7, H: 7}, col, 1.5)
	}
}

// fitHeaderSpan fits one line using the same font measurements as its
// painter. A directory loses its beginning; a filename loses the end of
// its stem, keeping its extension while that fits.
func fitHeaderSpan(pt *ui.Painter, span ui.Span, width float32, tail bool) ui.Span {
	if w, _ := spanSize(span); w <= width {
		return span
	}
	text, ext := span.Text, ""
	if e := filepath.Ext(text); !tail && e != text && len([]rune(e)) <= 8 {
		text, ext = strings.TrimSuffix(text, e), e
	}
	runes := []rune(text)
	cut := func(n int) string {
		if tail {
			return "…" + string(runes[len(runes)-n:])
		}
		return string(runes[:n]) + "…" + ext
	}
	fits := func(n int) bool {
		span.Text = cut(n)
		w, _ := spanSize(span)
		return w <= width
	}
	if !fits(0) && ext != "" {
		// Too narrow for the extension too: cut the whole name.
		runes, ext = []rune(string(runes)+ext), ""
	}
	if !fits(0) {
		span.Text = ""
		return span
	}
	lo, hi := 0, len(runes)
	for lo < hi {
		if mid := (lo + hi + 1) / 2; fits(mid) {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	span.Text = cut(lo)
	return span
}

// maxCardSubject is how many lines a commit's subject wraps to in the
// card at the top of its diff before it is cut, and maxCardBody how many
// the rest of its message shows until asked for all of it.
const (
	maxCardSubject = 3
	maxCardBody    = 12
)

// The room around and between the parts of a commit's card.
const (
	cardPadX    = 12
	cardPadY    = 8
	cardGap     = 4  // under the subject
	cardBodyGap = 10 // over the body
	cardMetaH   = 20 // a line of who made it, when, its hash and refs
	cardMoreH   = 20 // the button that shows the rest of the body
)

// cardPiece is a piece of the line of a commit's card under its subject,
// which wraps between pieces: how wide it is, whether a dot sets it off
// from the piece before it on its line, and what shows it.
type cardPiece struct {
	w    float32
	dot  bool
	show func()
}

// commitCard is the card of a commit laid out at a width: its subject
// wrapped, the pieces of each line under it, and the rest of its message.
type commitCard struct {
	w        float32 // the width of its text
	subject  ui.Span
	subjectH float32
	cut      bool // the subject is longer than it shows
	meta     [][]cardPiece
	body     ui.Span
	bodyH    float32
	folds    bool // the body is longer than it shows folded
	lines    int  // how many lines of the diff tall it is
}

// cardWidth is the width of the text of a commit's card in a view w wide.
func cardWidth(w float32) float32 {
	return max(w-diffRailW-2*cardPadX, 120)
}

// layOutCommitCard lays out the card at the top of a commit's diff, its
// text w wide.
func (a *app) layOutCommitCard(v *diffView, w float32) *commitCard {
	p := a.pal
	cm := v.commit
	info := cm.info
	k := &commitCard{w: w}
	lineOf := func(s ui.Span) float32 {
		s.Text = "M"
		_, h := spanSize(s)
		return h
	}
	subject := info.Subject
	switch {
	case cm.rng != nil:
		subject = locales.ChangesInCommits(cm.rng.count)
	case cm.from != "":
		subject = locales.ChangesFromTo(a.diffContext(v).revisionLabel(cm.from), a.diffContext(v).revisionLabel(cm.hash))
	}
	k.subject = ui.Span{Text: subject, Style: style.Of(style.FontSize(15), style.FontWeight(600), style.TextColor(p.text))}
	_, k.subjectH = spanSizeIn(w, k.subject)
	if one := lineOf(k.subject); k.subjectH > maxCardSubject*one+0.5 {
		k.subjectH, k.cut = maxCardSubject*one, true
	}
	// Who, when, which: in pieces that wrap to the next line.
	measure := func(s ui.Span) float32 {
		w, _ := spanSize(s)
		return w
	}
	label := func(s string, weight int, col style.Color) ui.Span {
		return ui.Span{Text: s, Style: style.Of(style.FontSize(headerFontSize), style.FontWeight(style.Weight(weight)), style.TextColor(col))}
	}
	text := func(s ui.Span, dot bool) cardPiece {
		return cardPiece{w: measure(s), dot: dot, show: func() {
			ui.Spans([]ui.Span{s}).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		}}
	}
	hashChip := func(h string, dot bool) cardPiece {
		hash := ui.Span{Text: git.ShortHash(h), Style: style.Of(style.Font(a.font.family), style.FontSize(a.font.size-1), style.TextColor(p.accent))}
		return cardPiece{w: measure(hash) + 12, dot: dot, show: func() {
			b := ui.ButtonBase().Key("card-hash:"+h).Style(style.Height(18), style.Padding(0, 6), style.Radius(5), style.Align(style.Center), style.Background(p.accent.Alpha(0.1))).Label(locales.CopyCommitHash()).Tooltip(locales.CopyCommitHash())
			b.Style(style.Hover(style.Background(p.accent.Alpha(0.2))))
			b.OnClick(func() {
				a.post(func() { a.copyCommitHash(h) })
			})
			b.Style(hoverFade)
			b.Children(func() { ui.Spans([]ui.Span{hash}).Style(style.SingleLine(true)) })
		}}
	}
	var pieces []cardPiece
	if cm.rng != nil {
		// A range: the commits at its ends, and what changed in it.
		pieces = append(pieces, hashChip(cm.rng.first, false), text(label("→", 400, p.muted), false), hashChip(cm.hash, false),
			text(label(locales.CardFilesChanged(len(v.files)), 400, p.muted), true))
		return a.finishCommitCard(v, k, w, pieces)
	}
	if cm.from != "" {
		// A comparison: its two commits, and what changed between them.
		pieces = append(pieces, hashChip(cm.from, false), text(label("→", 400, p.muted), false), hashChip(cm.hash, false),
			text(label(locales.CardFilesChanged(len(v.files)), 400, p.muted), true))
		return a.finishCommitCard(v, k, w, pieces)
	}
	author := label(info.Author, 600, p.text)
	aw := 18 + 6 + measure(author)
	var with ui.Span
	// The mark of an agent that helped stands out of the avatar: the
	// name keeps clear of it.
	var past float32
	if len(info.CoAuthors) > 0 {
		with = label(locales.CardCoAuthors(coAuthorNames(info.CoAuthors)), 400, p.muted)
		aw += 6 + measure(with)
		if _, ok := coAuthorAgent(info.CoAuthors); ok {
			past = 6
		}
	}
	aw += past
	pieces = append(pieces, cardPiece{w: aw, show: func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Children(func() {
			a.commitAvatar(info.Author, info.Email, info.CoAuthors, 18, p.editor)
			if past > 0 {
				ui.Box().Style(style.Width(0), style.NoShrink(true)) // a gap more, past the mark
			}
			ui.Spans([]ui.Span{author}).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			if with.Text != "" {
				ui.Spans([]ui.Span{with}).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			}
		})
	}})
	if !info.Time.IsZero() {
		// The date and time, after how long ago for a commit of this week.
		when := locales.CardCommitted(dateTime(info.Time))
		if now := time.Now(); now.Sub(info.Time) < agoFor {
			when = locales.CardCommitted(ago(info.Time, now)) + " · " + dateTime(info.Time)
		}
		pieces = append(pieces, text(label(when, 400, p.muted), false))
	}
	pieces = append(pieces, hashChip(cm.hash, true))
	if ctx := a.diffContext(v); ctx.git.repo != nil && !ctx.git.unpushed[cm.hash] {
		ctx.wantChecks(cm.hash)
		if st, ok := ctx.checksOf(cm.hash); ok {
			pieces = append(pieces, a.checksPiece(ctx, cm.hash, st, label, measure))
		}
	}
	for i, b := range refBadges(info.Refs) {
		fg, bg := p.accent, p.accent.Alpha(0.14)
		switch b.Kind {
		case git.RefRemote:
			fg, bg = mix(p.accent, p.muted, 0.4), p.accent.Alpha(0.07)
		case git.RefTag:
			fg, bg = p.text, p.hover
		}
		weight := 500
		if b.Head || b.Kind == git.RefHead {
			weight = 700
		}
		s := label(b.label(), weight, fg)
		s.Style = style.Of(s.Style, style.FontSize(headerFontSize-0.5))
		if b.Kind == git.RefTag {
			s.Text = "◆ " + s.Text
		}
		pieces = append(pieces, cardPiece{w: measure(s) + 12, dot: i == 0, show: func() {
			ui.Row().Style(style.Height(18), style.Padding(0, 6), style.Radius(5), style.Align(style.Center), style.Background(bg), style.Shrink(1), style.MinWidth(0)).Children(func() {
				ui.Spans([]ui.Span{s}).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			})
		}})
	}
	if len(info.Parents) > 1 {
		pieces = append(pieces, text(label(locales.CardMergeOf(len(info.Parents)), 400, p.muted), true))
	}
	pieces = append(pieces, text(label(locales.CardFilesChanged(len(v.files)), 400, p.muted), true))
	return a.finishCommitCard(v, k, w, pieces)
}

// checksPiece is the piece of a commit's card that says how its checks
// went, which a click lists.
func (a *app) checksPiece(ctx *gitContext, hash string, st git.CommitStatus, label func(string, int, style.Color) ui.Span, measure func(ui.Span) float32) cardPiece {
	p := a.pal
	icon, col := prChecksIcon(p, st.Checks)
	span := label(checksSummary(st), 500, p.muted)
	return cardPiece{w: measure(span) + 11 + 5 + 12, dot: true, show: func() {
		b := ui.ButtonBase().Key("card-checks:"+hash).Style(style.Height(18), style.Padding(0, 6), style.Gap(5), style.Radius(5), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).
			Label(locales.PrShowChecks()).Tooltip(locales.PrShowChecks())
		b.Style(style.Hover(style.Background(p.hover)))
		b.OnClick(func() {
			a.post(func() { ctx.openCommitChecks(hash) })
		})
		b.Style(hoverFade)
		b.Children(func() {
			ui.Icon(icon).Style(style.FontSize(11), style.TextColor(col), style.NoShrink(true))
			ui.Spans([]ui.Span{span}).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		})
	}}
}

// finishCommitCard wraps the pieces of a card's lines to its width w,
// lays out the rest of its message, and works out how tall it is.
func (a *app) finishCommitCard(v *diffView, k *commitCard, w float32, pieces []cardPiece) *commitCard {
	p := a.pal
	cm := v.commit
	info := cm.info
	lineOf := func(s ui.Span) float32 {
		s.Text = "M"
		_, h := spanSize(s)
		return h
	}
	dot, _ := spanSize(ui.Span{Text: "·", Style: style.Of(style.FontSize(headerFontSize), style.TextColor(p.faint))})
	dotW := dot
	var line []cardPiece
	lineW := float32(0)
	for _, pc := range pieces {
		add := pc.w
		if len(line) > 0 {
			add += 6
			if pc.dot {
				add += dotW + 6
			}
		}
		if len(line) > 0 && lineW+add > w {
			k.meta = append(k.meta, line)
			line, lineW, add = nil, 0, pc.w
		}
		line, lineW = append(line, pc), lineW+add
	}
	k.meta = append(k.meta, line)
	h := 2*cardPadY + k.subjectH + cardGap + float32(len(k.meta))*cardMetaH
	// The rest of the message, folded past its first lines.
	body := info.Body
	if len(info.CoAuthors) > 0 {
		// Who helped shows by the author: their lines would say it again.
		body = withoutCoAuthorLines(body)
	}
	if body = strings.TrimRight(body, "\n"); body != "" {
		k.body = ui.Span{Text: body, Style: style.Of(style.Font(a.font.family), style.FontSize(a.font.size-1), style.TextColor(p.muted))}
		_, k.bodyH = spanSizeIn(w, k.body)
		if one := lineOf(k.body); k.bodyH > maxCardBody*one+0.5 {
			k.folds = true
			if !cm.unfolded {
				k.bodyH = maxCardBody * one
			}
			h += cardMoreH
		}
		h += cardBodyGap + k.bodyH
	}
	k.lines = max(int(math.Ceil(float64(h/a.font.lineH))), 3)
	return k
}

// revisionLabel is how a comparison's card names a commit: HEAD while it
// is the one checked out, else its short hash.
func (a *gitContext) revisionLabel(hash string) string {
	if st := a.git.status; st != nil && st.Head == hash {
		return "HEAD"
	}
	return git.ShortHash(hash)
}

// copyCommitHash puts the hash of a commit on the clipboard.
func (a *app) copyCommitHash(hash string) {
	a.services.WriteClipboard(hash)
	a.tell(note{message: locales.CopiedText(git.ShortHash(hash))})
}

// commitCardUI shows the card at the top of a commit's diff at (x, y), w
// wide and h tall, its text selectable: its subject, who made it and
// when, its hash, which copies, and the rest of its message, which unfolds.
func (a *app) commitCardUI(v *diffView, k *commitCard, x, y, w, h float32) {
	p := a.pal
	cm := v.commit
	ui.Column().Key("commit-card").Style(style.Position(style.Absolute), style.Left(x), style.Top(y), style.Width(w), style.Height(h), style.Overflow(style.Clip), style.Padding(cardPadY, cardPadX, cardPadY, diffRailW+cardPadX), style.Justify(style.Center), style.Align(style.Start)).Selectable().Children(func() {
		subject := ui.Spans([]ui.Span{k.subject}).Style(style.Width(k.w), style.MaxLines(maxCardSubject), style.NoShrink(true))
		if k.cut {
			subject.Tooltip(k.subject.Text)
		}
		ui.Box().Style(style.Height(cardGap), style.NoShrink(true))
		dot := ui.Span{Text: "·", Style: style.Of(style.FontSize(headerFontSize), style.TextColor(p.faint))}
		for _, line := range k.meta {
			ui.Row().Style(style.Width(k.w), style.Height(cardMetaH), style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				for i, pc := range line {
					if i > 0 && pc.dot {
						ui.Spans([]ui.Span{dot}).Style(style.SingleLine(true), style.NoShrink(true))
					}
					pc.show()
				}
			})
		}
		if k.body.Text == "" {
			return
		}
		ui.Box().Style(style.Height(cardBodyGap), style.NoShrink(true))
		body := ui.Spans([]ui.Span{k.body}).Style(style.Width(k.w), style.NoShrink(true))
		if k.folds && !cm.unfolded {
			body.Style(style.MaxLines(maxCardBody))
		}
		if !k.folds {
			return
		}
		label := locales.ShowMore()
		if cm.unfolded {
			label = locales.ShowLess()
		}
		b := ui.ButtonBase().Key("card-more").Style(style.Height(cardMoreH), style.Align(style.Center), style.NoShrink(true)).Label(label).Group()
		b.OnClick(func() {
			a.post(func() {
				cm.unfolded = !cm.unfolded
				v.changed()
			})
		})
		b.Children(func() {
			ui.Text(label).Style(style.FontSize(headerFontSize), style.TextColor(p.accent), style.GroupHover(style.TextColor(mix(p.accent, p.text, 0.3))), style.SingleLine(true))
		})
	})
}

// avatarColor is the color of the circle of an author's initials, the
// same for each author.
func avatarColor(p *palette, who string) style.Color {
	h := uint32(2166136261)
	for i := 0; i < len(who); i++ {
		h = (h ^ uint32(who[i])) * 16777619
	}
	cols := []style.Color{p.accent, p.added, p.changed, p.modified, p.removed, p.syntax[highlight.Type]}
	return cols[h%uint32(len(cols))]
}

// paintInitials paints the initials of who in the middle of b, in a
// bold font of size. It shapes them in their own font: RichText lays a
// small span on a line of the theme's font, whose baseline sits too low.
func paintInitials(pt *ui.Painter, b ui.Rect, who string, size float32, col style.Color) {
	paintLabel(pt, b, initials(who), size, col)
}

// paintLabel paints s in the middle of b, as paintInitials paints
// initials.
func paintLabel(pt *ui.Painter, b ui.Rect, s string, size float32, col style.Color) {
	l := labelShape(s, size)
	pt.Glyphs(l.glyphs, b.X+(b.W-l.w)/2, b.Y+b.H/2+l.mid, col)
}

// shapeLabel shapes the text of paintLabel; tests count its calls.
var shapeLabel = ui.Shape

type labelKey struct {
	s    string
	size float32
}

// shapedLabel is a label paintLabel shaped: its glyphs, their width, and
// how far below the middle of its box its baseline sits.
type shapedLabel struct {
	glyphs []ui.Glyph
	w, mid float32
}

// labels keeps the labels paintLabel shaped, which every frame paints
// again, until the text system lets go of their fonts (labelsGen).
// Windows may paint at once, so labelsMu guards them.
var (
	labelsMu  sync.Mutex
	labels    = map[labelKey]shapedLabel{}
	labelsGen uint64
)

// maxLabels bounds labels: past it, they are shaped anew.
const maxLabels = 256

// labelShape returns s shaped in a bold font of size, from labels.
func labelShape(s string, size float32) shapedLabel {
	labelsMu.Lock()
	defer labelsMu.Unlock()
	if gen := ui.TextGeneration(); gen != labelsGen || len(labels) >= maxLabels {
		clear(labels)
		labelsGen = gen
	}
	k := labelKey{s, size}
	if l, ok := labels[k]; ok {
		return l
	}
	f := ui.Font{Size: size, Weight: 700}
	l := shapedLabel{glyphs: shapeLabel(s, f)}
	for _, g := range l.glyphs {
		l.w += g.Advance
	}
	m := f.Metrics()
	l.mid = (m.Ascent - m.Descent) / 2
	labels[k] = l
	return l
}

// initials returns the first letters of the first two words of a name.
func initials(name string) string {
	var out []rune
	for _, w := range strings.Fields(name) {
		r, _ := utf8.DecodeRuneInString(w)
		out = append(out, unicode.ToUpper(r))
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

// paintCommitCard paints the ground of the card at the top of a commit's
// diff, which commitCardUI fills.
func (a *app) paintCommitCard(pt *ui.Painter, r ui.Rect) {
	p := a.pal
	pt.Fill(r, p.chrome, 0)
	pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, p.border, 0)
}

// paintSection paints the header of the changes staged, or of those not:
// its name, how many files it has, and what it compares.
func (a *app) paintSection(pt *ui.Painter, base diffBase, files int, r ui.Rect) {
	p := a.pal
	pt.Fill(r, p.editor, 0)
	label := "CHANGES"
	if base == diffStaged {
		label = "STAGED CHANGES"
	}
	old, new := base.sides()
	x := r.X + diffRailW + 8
	span := ui.Span{Text: label, Style: style.Of(style.FontSize(11), style.FontWeight(600), style.TextColor(p.muted), style.LetterSpacing(0.5))}
	w, th := spanSize(span)
	pt.RichText(x, r.Y+(r.H-th)/2, 0, span)
	x += w + 8
	count := ui.Span{Text: fmt.Sprint(files), Style: style.Of(style.FontSize(10.5), style.FontWeight(600), style.TextColor(p.muted))}
	cw, ch := spanSize(count)
	pill := ui.Rect{X: x, Y: r.Y + r.H/2 - 8, W: max(cw+10, 18), H: 16}
	pt.Fill(pill, p.text.Alpha(0.07), 8)
	pt.RichText(pill.X+(pill.W-cw)/2, r.Y+(r.H-ch)/2, 0, count)
	x += pill.W + 10
	uiText(pt, x, r.Y, r.H, old+" → "+new, 11.5, 400, p.faint)
}

// paintFiller paints the room across from lines the other side has.
func (a *app) paintFiller(pt *ui.Painter, r ui.Rect) {
	p := a.pal
	pt.Fill(r, p.text.Alpha(0.025), 0)
	var stripes ui.Path
	for x := r.X - r.H; x < r.X+r.W; x += 8 {
		stripes.MoveTo(x, r.Y+r.H).LineTo(x+r.H, r.Y)
	}
	pt.StrokePath(&stripes, 1, p.text.Alpha(0.04))
}

// paintDiffMid paints the gutter between the sides of a split diff along
// a row at y, h tall: a shade off the editor, past a hairline that ends
// the left side, up to the rail of the right.
func (a *app) paintDiffMid(pt *ui.Painter, vx, y, h float32, l diffGeometry) {
	p := a.pal
	x := vx + l.half
	pt.Fill(ui.Rect{X: x, Y: y, W: l.mid, H: h}, p.text.Alpha(0.02), 0)
	pt.Fill(ui.Rect{X: x, Y: y, W: 1, H: h}, p.border, 0)
}

// hunkSides returns where the kth change of a split diff stands on each
// side, in its content: the top and the bottom of its lines on the left,
// then on the right. A side that has none of its lines, where the rows do
// not align, has it stand between the lines around it.
func (a *app) hunkSides(v *diffView, k int) (lt, lb, rt, rb float32) {
	from, to := v.hunkRows(k)
	lt, _ = a.sideRowY(v, 0, from)
	y, h := a.sideRowY(v, 0, to-1)
	lb = max(lt, y+h)
	rt, _ = a.sideRowY(v, 1, from)
	y, h = a.sideRowY(v, 1, to-1)
	rb = max(rt, y+h)
	return lt, lb, rt, rb
}

// paintDiffBands joins each change of a split diff in view, rows first
// to last, from its lines on the left to its lines on the right across
// the gutter between them, as JetBrains' diff does: a band that curves
// where the sides stand apart, tinted as each side is, the deeper for the
// change gone to last and as glow says for the one whose arrow the
// pointer is on.
func (a *app) paintDiffBands(pt *ui.Painter, v *diffView, l diffGeometry, r ui.Rect, view ui.Rect, first, last int, glow map[int]float32) {
	p := a.pal
	vx, vy := r.X+v.scroll.X, r.Y+v.scroll.Y
	xL, xR := vx+l.half+1, vx+l.right()-1
	cx := (xL + xR) / 2
	pt.Clip(ui.Rect{X: xL, Y: vy, W: xR - xL, H: view.H}, 0, func() {
		lo, hi := v.startsIn(first, last)
		for k := lo; k < hi; k++ {
			at := v.starts[k]
			from, to := v.hunkRows(k)
			if to <= first || from > last {
				continue
			}
			row := v.rows[at]
			f := v.files[row.file]
			if row.hunk >= len(f.hunks) {
				continue
			}
			hk := f.hunks[row.hunk]
			lc, rc := p.removed, p.added
			if hk.ALen == 0 {
				lc = p.added
			}
			if hk.BLen == 0 {
				rc = p.removed
			}
			lt, lb, rt, rb := a.hunkSides(v, k)
			lt, lb, rt, rb = lt+r.Y, lb+r.Y, rt+r.Y, rb+r.Y
			alpha := float32(0.16)
			if v.inCurrent(&row) {
				alpha = 0.22
			}
			alpha += 0.22 * glow[k]
			clip := a.runClip(v, from, ui.Rect{X: xL, Y: vy - r.Y, W: xR - xL, H: view.H})
			clip.Y += r.Y
			var band ui.Path
			band.MoveTo(xL, lt).CubeTo(cx, lt, cx, rt, xR, rt).LineTo(xR, rb).CubeTo(cx, rb, cx, lb, xL, lb).Close()
			pt.Clip(clip, 0, func() {
				pt.FillPathGradient(&band, ui.LinearGradient{From: lc.Alpha(alpha), To: rc.Alpha(alpha), Angle: 90})
				var edges ui.Path
				edges.MoveTo(xL, lt).CubeTo(cx, lt, cx, rt, xR, rt)
				edges.MoveTo(xL, lb).CubeTo(cx, lb, cx, rb, xR, rb)
				edge := 0.4 + 0.4*glow[k]
				pt.StrokePathGradient(&edges, 1, ui.LinearGradient{From: lc.Alpha(edge), To: rc.Alpha(edge), Angle: 90})
			})
		}
	})
}

// paintDiffGlow lights the rows of the changes in view as glow says, as
// the pointer is on an arrow of theirs: what the arrow takes.
func (a *app) paintDiffGlow(pt *ui.Painter, v *diffView, l diffGeometry, r ui.Rect, view ui.Rect, first, last int, glow map[int]float32) {
	p := a.pal
	vx := r.X + v.scroll.X
	for k, g := range glow {
		from, to := v.hunkRows(k)
		for i := max(from, first); i < to && i <= last; i++ {
			row := v.rows[i]
			if !v.split {
				tint := p.added
				if row.new < 0 {
					tint = p.removed
				}
				y := r.Y + editorPadY + float32(v.tops[i])*a.font.lineH
				pt.Fill(ui.Rect{X: vx, Y: y, W: view.W, H: float32(row.h) * a.font.lineH}, tint.Alpha(0.15*g), 0)
				continue
			}
			for side, n := range [2]int{row.old, row.new} {
				if n < 0 {
					continue
				}
				tint, x, w := p.removed, vx, l.half
				if side == 1 {
					tint, x, w = p.added, vx+l.right(), view.W-l.right()
				}
				y, h := a.sideRowY(v, side, i)
				pt.Fill(ui.Rect{X: x, Y: r.Y + y, W: w, H: h}, tint.Alpha(0.15*g), 0)
			}
		}
	}
}

// paintDiffFlash paints the glow of the lines a diff just wrote over its
// rows first to last that show them, fading as it goes.
func (a *app) paintDiffFlash(pt *ui.Painter, v *diffView, l diffGeometry, r ui.Rect, view ui.Rect, first, last int) {
	fl := &v.flash
	if fl.path == "" {
		return
	}
	now := pt.Now()
	if fl.gen == v.gen {
		// The rows are not laid out with the lines yet.
		if fl.waiting.IsZero() {
			fl.waiting = now
		}
		if now.Sub(fl.waiting) > 3*time.Second {
			v.flash = diffFlash{}
		}
		return
	}
	if fl.at.IsZero() {
		fl.at = now
	}
	t := float32(now.Sub(fl.at)) / float32(flashFor)
	if t >= 1 {
		v.flash = diffFlash{}
		return
	}
	k := (1 - t) * (1 - t)
	col := a.pal.accent.Alpha(0.30 * k)
	vx := r.X + v.scroll.X
	for i := first; i <= last && i < len(v.rows); i++ {
		row := v.rows[i]
		if row.kind != rowLine || v.files[row.file].path != fl.path {
			continue
		}
		n := row.old
		if fl.side == 1 {
			n = row.new
		}
		if n < fl.lo || n >= fl.hi {
			continue
		}
		if !v.split {
			y := r.Y + editorPadY + float32(v.tops[i])*a.font.lineH
			pt.Fill(ui.Rect{X: vx, Y: y, W: view.W, H: float32(row.h) * a.font.lineH}, col, 0)
			continue
		}
		y, h := a.sideRowY(v, fl.side, i)
		x, w := vx, l.half
		if fl.side == 1 {
			x, w = vx+l.right(), view.W-l.right()
		}
		pt.Fill(ui.Rect{X: x, Y: r.Y + y, W: w, H: h}, col, 0)
	}
	pt.AnimationFrame()
}

// diffSpanKey is a pair of lines a diff compares, and whether it keeps
// the characters that changed rather than the words.
type diffSpanKey struct {
	old, new int
	char     bool
}

// diffSpans returns the runs of line n of a side of a file of a diff
// that its highlight shows as changed from the line peer of the other
// side: none for the whole lines, the words, or the characters that
// changed. The file keeps the spans, as it compared the pair last.
func diffSpans(file *diffFile, newSide bool, n, peer int, h diffHighlight) []linediff.Span {
	if peer < 0 || h == highlightLine || h == highlightNone {
		return nil
	}
	old, new := n, peer
	if newSide {
		old, new = peer, n
	}
	if old >= len(file.old.lines) || new >= len(file.new.lines) {
		return nil
	}
	k := diffSpanKey{old, new, h == highlightChar}
	ws, ok := file.spans[k]
	if !ok {
		o, w := linediff.Words(file.old.lines[old], file.new.lines[new])
		if h == highlightChar {
			o, w = linediff.Chars(file.old.lines[old], file.new.lines[new])
		}
		ws = [2][]linediff.Span{o, w}
		if file.spans == nil {
			file.spans = map[diffSpanKey][2][]linediff.Span{}
		}
		file.spans[k] = ws
	}
	if newSide {
		return ws[1]
	}
	return ws[0]
}

// paintDiffLine paints line n of a side of a file of a diff at x, y: its
// words that changed from the line peer of the other side, then its text
// in the colors of its tokens, on rows cols wide as it wraps.
func (a *app) paintDiffLine(pt *ui.Painter, file *diffFile, newSide bool, n, peer int, x, y float32, tint style.Color, cols int, wrap bool) {
	f, p := a.font, a.pal
	s := file.side(newSide)
	if n < 0 || n >= len(s.lines) {
		return
	}
	text := clipLine(s.lines[n])
	shown, at := expandTabs(text)
	// The lines in view are painted every frame: their slices are the
	// app's, kept from line to line.
	sc := &a.diffScratch
	// Where each row starts in shown, and ends.
	breaks := append(sc.breaks[:0], 0)
	if wrap {
		breaks = append(breaks, wrapAt(shown, cols)...)
	}
	breaks = append(breaks, len(shown))
	// piece calls fn with each part of the run from b0 up to b1 of shown,
	// on its row: the row, and where the part starts and ends on it.
	piece := func(b0, b1 int, fn func(k int, x0, x1 float32, s0, s1 int)) {
		for k := 0; k+1 < len(breaks); k++ {
			lo, hi := breaks[k], breaks[k+1]
			s0, s1 := max(b0, lo), min(b1, hi)
			if s0 >= s1 && !(b0 == b1 && b0 == lo) {
				continue
			}
			fn(k, f.width(shown[lo:s0]), f.width(shown[lo:s1]), s0, s1)
		}
	}
	for _, sp := range diffSpans(file, newSide, n, peer, a.diffHighlightOf()) {
		if sp.Start >= len(text) {
			continue
		}
		piece(at(sp.Start), at(min(sp.End, len(text))), func(k int, x0, x1 float32, _, _ int) {
			pt.Fill(ui.Rect{X: x + x0, Y: y + float32(k)*f.lineH, W: max(x1-x0, 2), H: f.lineH}, tint.Alpha(0.30), 0)
		})
	}
	// The runs of shown in the colors of their tokens.
	runs := sc.runs[:0]
	plain := func(from, to int) {
		if to > from {
			runs = append(runs, diffRun{from, to, p.text})
		}
	}
	var toks []highlight.Token
	if s.hl != nil && len(s.lines[n]) <= highlight.MaxLineRunes {
		toks = s.hl.Line(n, s.lines[n])
	}
	if len(toks) == 0 {
		plain(0, len(shown))
	} else {
		// Tokens are in runes from the line's start.
		runeAt := sc.runeAt[:0]
		for i := range text {
			runeAt = append(runeAt, i)
		}
		runeAt = append(runeAt, len(text))
		sc.runeAt = runeAt
		byteOf := func(r int) int { return runeAt[min(r, len(runeAt)-1)] }
		done := 0
		for _, t := range toks {
			b0, b1 := at(byteOf(t.Start)), at(byteOf(t.End))
			if b0 < done || b1 <= b0 {
				continue
			}
			plain(done, b0)
			runs = append(runs, diffRun{b0, b1, p.syntax[t.Kind]})
			done = b1
		}
		plain(done, len(shown))
	}
	// Each row's spans, painted as they are gathered.
	spans := sc.spans
	for k := 0; k+1 < len(breaks); k++ {
		lo, hi := breaks[k], breaks[k+1]
		spans = spans[:0]
		for _, rn := range runs {
			if s0, s1 := max(rn.from, lo), min(rn.to, hi); s1 > s0 {
				spans = append(spans, f.span(shown[s0:s1], rn.col))
			}
		}
		if len(spans) > 0 {
			_, h := spanSize(spans[0])
			pt.RichText(x, y+float32(k)*f.lineH+(f.lineH-h)/2, 0, spans...)
		}
	}
	sc.breaks, sc.runs, sc.spans = breaks, runs, spans
}

// diffRun is a run of a line of a diff in the color of its token.
type diffRun struct {
	from, to int
	col      style.Color
}

// diffLineScratch holds the slices paintDiffLine fills for each line it
// paints, kept for the next.
type diffLineScratch struct {
	breaks, runeAt []int
	runs           []diffRun
	spans          []ui.Span
}

// lineWords returns the runs of line n of a side of a file that changed
// from its peer, the line of the other side it was modified from or to.
func (file *diffFile) lineWords(newSide bool, n, peer int) []linediff.Span {
	// The key is the old line, then the new.
	key := [2]int{n, peer}
	if newSide {
		key = [2]int{peer, n}
	}
	ws, ok := file.words[key]
	if !ok && key[0] < len(file.old.lines) && key[1] < len(file.new.lines) {
		o, w := linediff.Words(file.old.lines[key[0]], file.new.lines[key[1]])
		ws = [2][]linediff.Span{o, w}
		if file.words == nil {
			file.words = map[[2]int][2][]linediff.Span{}
		}
		file.words[key] = ws
	}
	if newSide {
		return ws[1]
	}
	return ws[0]
}

// fileButtons are the buttons of a file's header, whose right is at right
// and top at y in the diff's content: opening the file, staging or
// unstaging it, and discarding its changes. It returns where they are.
func (a *app) fileButtons(v *diffView, f *diffFile, right, y float32) ui.Rect {
	ctx := a.diffContext(v)
	e := f.entry
	type button struct {
		icon  *ui.SVG
		label string
		fn    func()
	}
	var bs []button
	if f.buffers != nil {
		for side, id := range f.buffers.ids {
			if f.buffers.closed[side] || f.buffers.fixed(side) {
				continue
			}
			label := locales.DiffOpenLeft()
			if side == 1 {
				label = locales.DiffOpenRight()
			}
			bs = append(bs, button{iconOpenFile, label, func() { a.openBufferSource(id, 0) }})
		}
	} else if f.base == diffLocal {
		bs = append(bs,
			button{iconOpenFile, locales.DiffOpenLeft(), func() { a.openFileAt(f.path, 0, true) }},
			button{iconOpenFile, locales.DiffOpenRight(), func() { a.openFileAt(f.peerPath, 0, true) }},
		)
	} else if f.letter != 'D' || f.base == diffStaged {
		bs = append(bs, button{iconOpenFile, openLabel(e), func() { a.openFileAt(f.path, 0, true) }})
	}
	switch {
	case f.base == diffLocal || f.base == diffBuffers:
	case f.base == diffCommit:
	case f.base == diffStaged:
		bs = append(bs, button{iconMinus, locales.UnstageChanges(), func() { ctx.unstage(entryPaths(e, true)...) }})
	default:
		if !e.Submodule() {
			if f.letter == 'D' && !e.Untracked() {
				bs = append(bs, button{iconUndo, locales.DiffRestoreFile(), func() { a.restoreDeletedFile(e) }})
			} else if e.Untracked() {
				bs = append(bs, button{iconUndo, locales.DiffRemoveFile(), func() { ctx.discard(e) }})
			} else {
				bs = append(bs, button{iconUndo, locales.DiscardChangesEllipsis(), func() { ctx.discard(e) }})
			}
		}
		bs = append(bs, button{iconPlus, locales.StageChanges(), func() { ctx.stage(e.Path) }})
	}
	if len(bs) == 0 {
		return ui.Rect{}
	}
	w := float32(len(bs)) * 22
	r := ui.Rect{X: right - a.fileHeaderRight(f) - 10 - w, Y: y, W: w, H: a.font.lineH}
	ui.Row().Key("file-buttons").Style(style.Position(style.Absolute), style.Left(r.X), style.Top(y+(a.font.lineH-20)/2), style.Gap(2)).Children(func() {
		for _, b := range bs {
			a.smallButton(b.icon, b.label, func() {
				a.post(b.fn)
			})
		}
	})
	return r
}
