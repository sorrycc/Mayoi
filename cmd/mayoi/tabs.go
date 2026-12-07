package main

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/remote"
	"mayoi/locales"
)

// crossFade is how a tab's cross comes and goes with the pointer.
var crossFade = style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionTap}, Opacity: true}))

// tabWheelGlide is how a notch of the wheel scrolls the tabs, as it scrolls
// a container elsewhere; tabWheelLand is a touchpad's move, which already
// follows the fingers, and so lands in the frame after it.
var (
	tabWheelGlide = ui.Animation{Duration: motionShow, Ease: ui.EaseOut}
	tabWheelLand  = ui.Animation{Duration: time.Millisecond, Ease: ui.EaseOut}
)

// tabStrip shows a tab for each tab of a column: a click shows it, the
// cross closes it, and a dot marks unsaved changes. A tab is dragged
// along the strip, or to another column, and dropped where it goes. The
// strip and its tabs are made once, a tab as it opens; what they show
// follows the frame.
func (a *app) tabStrip(col *column) {
	pal := func() *palette { tick(); return a.pal }
	drop := func(e ui.Element, before func() *colTab) {
		at := func() int {
			if _, i := a.locate(before()); i >= 0 {
				return i
			}
			return len(col.tabs)
		}
		e.OnDrop(func(it dragItem, _ ui.Point) {
			a.post(func() { a.dropInColumn(it, col, at()) })
		})
		// Files from another app, there too.
		e.OnFileDrop(func(paths []string) {
			paths = slices.Clone(paths)
			a.post(func() { a.dropFiles(paths, col, at()) })
		})
	}
	ui.Row().Style(style.Height(tabStripH), style.Align(style.Center), style.Background(follow(func() style.Color { return a.pal.strip }))).
		ContextMenu(func(m *ui.Menu) { a.columnLockMenu(m, col) }).Children(func() {
		// The strip's edge along the bottom, which the tab shown breaks to
		// join the text below it.
		ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(1),
			style.Background(follow(func() style.Color { return a.pal.border })))
		strip := ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.Height(tabStripH)).Key("tabs").TrackScroll(col.tabScroll.bound()).
			ScrollbarInsets(style.Pad(0, 0, 0, 0))
		// A double click past the last tab opens a new file there, as in
		// other editors; one on a tab is the tab's own, which notes it
		// took the press first.
		strip.OnInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown {
				onTab := col.tabPressed
				col.tabPressed = false
				if ev.Button == 0 && ev.Clicks == 2 && !onTab {
					a.post(func() { a.newFileIn(col) })
					return true
				}
			}
			return a.tabWheel(col, ev)
		})
		// Past the last tab: there.
		drop(strip, func() *colTab { return nil })
		key := fmt.Sprintf("tabs-%d", col.id)
		strip.Children(func() {
			ui.Row().Style(style.Height(tabStripH), style.Align(style.Stretch)).Children(func() {
				ui.For(func() []*colTab { tick(); return col.tabs }, func(t *colTab) *colTab { return t }, func(t *colTab) {
					a.tabButton(col, t, drop)
				})
				live(func() {
					_, atEnd := a.dragOver(strip, key)
					if atEnd || filesOver(strip, key+"-files") {
						ui.Box().Style(style.Width(2), style.Background(pal().accent))
					}
				})
			})
		})
		ui.Row().Style(style.Padding(0, 6, 0, 4)).Children(func() {
			ui.Show(follow(func() bool { return col.locked }), func() {
				a.iconButton(iconLock, locales.UnlockColumn(), true).OnClick(func() {
					a.post(func() { a.toggleColumnLock(col) })
				})
			})
			a.iconButton(iconColumns, a.withKey(locales.CmdViewSplitRight(), "view.splitRight"), false).OnClick(func() {
				a.post(func() {
					if at := slices.Index(a.cols, col); at >= 0 {
						a.col = at
						a.splitRight()
					}
				})
			})
		})
	})
}

// tabButton is the tab of t in the strip of col, made as the tab opens.
func (a *app) tabButton(col *column, t *colTab, drop func(e ui.Element, before func() *colTab)) {
	index := func() int { return slices.Index(col.tabs, t) }
	active := func() bool { i := index(); return i >= 0 && i == col.active }
	// The column that has the keyboard shows it on its tab.
	focused := func() bool { return col == a.column() }
	over, hover, dragged := false, false, false
	tab := ui.ButtonBase().Key(t.id).Style(style.Padding(0, 6, 0, 12), style.Gap(7), style.Align(style.Center), style.BorderWidth(0, 1, 0, 0), tabMotion).
		Label(follow(t.name)).Tooltip(follow(func() string {
		switch {
		case t.tool != nil, t.issue != nil:
			return t.name()
		case t.term == nil:
			return a.relOrPath(t.path())
		}
		return locales.TabTerminal()
	})).Drag(dragItem{tab: t})
	under := func() style.Color {
		p := a.pal
		switch {
		case active():
			return p.editor
		case hover && p.card > 0:
			// In a card, the strip is the editor's color already.
			return p.hover.Over(p.strip)
		case hover:
			return mix(p.strip, p.editor, 0.5)
		}
		return p.strip
	}
	tab.Style(style.Dynamic(func() style.Attr {
		tick()
		return style.Of(style.BorderColor(a.pal.border), style.Background(under()))
	}))
	// The middle button closes the tab, as in a browser.
	tab.OnInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputPointerDown {
			col.tabPressed = true
		}
		return a.tabMiddle(t, ev, tab.LayoutBounds()) || a.tabWheel(col, ev)
	})
	tab.OnHover(func(in bool) { hover = in; requestFrame() })
	tab.OnDragging(func(on bool) { dragged = on; requestFrame() })
	tab.OnPress(func(down bool) {
		if down && a.middle != t && (!active() || !focused()) {
			if i := index(); i >= 0 {
				a.activate(col, i, true)
			}
		}
	})
	tab.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 {
			a.keepTab(t)
		}
	})
	drop(tab, func() *colTab { return t })
	tab.ContextMenu(func(m *ui.Menu) { a.tabMenu(m, col, t) })
	key := fmt.Sprintf("tab-%d", t.id)
	ui.Effect(func() {
		tick()
		if dragged {
			a.dragNow = true
		}
		if active() && col.revealed != t.id {
			// Bring the tab shown into view, once as it is chosen.
			tab.ScrollIntoView(ui.ScrollIntoViewOptions{})
			col.revealed = t.id
		}
		_, o := a.dragOver(tab, key)
		over = o || filesOver(tab, key+"-files")
	})
	tab.Children(func() {
		live(func() { a.tabFace(col, t, active(), focused(), hover, over, under()) })
	})
}

// tabFace is what a tab shows, as the frame has it: its marks, its icon,
// its name, and the dot of unsaved changes that turns into its cross.
func (a *app) tabFace(col *column, t *colTab, active, focused, onTab, over bool, under style.Color) {
	p := a.pal
	if !active {
		ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(1), style.Background(p.border))
	}
	switch {
	case over:
		// Where the tab dragged goes: before this one.
		ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Left(0), style.Width(2), style.Background(p.accent))
	case active:
		// The line along the top of the tab shown, in the accent while its
		// column has the keyboard.
		line := p.faint
		if focused {
			line = p.accent
		}
		l := ui.Box().Key("line").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(2), style.Background(line))
		if focused && p.gilt.A != 0 {
			l.Draw(func(pt *ui.Painter, r ui.Rect) { drawGilt(pt, r, p) })
		}
	}
	icon, tint := iconTerminal, p.muted
	switch {
	case t.diff != nil && t.diff.commit != nil && t.diff.commit.pr != nil:
		icon, tint = iconPullRequest, p.accent
	case t.diff != nil && t.diff.commit != nil:
		icon, tint = iconCommit, p.accent
	case t.diff != nil:
		icon, tint = iconDiff, p.changed
	case t.tool != nil:
		icon, tint = t.tool.icon(), p.accent
	case t.issue != nil:
		icon, tint = t.issue.icon(), p.addedFg
	case t.term == nil:
		icon, tint = fileIcon(p, cmp.Or(t.path(), t.name()))
	}
	if t.term != nil {
		a.termIcon(t.term, 14, tint, under)
	} else {
		iconElement(icon, 14, tint)
	}
	name := ui.Text(t.name()).Style(style.FontSize(12.5), style.SingleLine(true), style.MaxWidth(220))
	if t.transient {
		// A preview, which the next file chosen replaces.
		name.Style(style.Italic(true))
	}
	switch {
	case t.ed != nil && t.ed.diskGone, t.view != nil && t.view.diskGone:
		name.Style(style.TextColor(p.dangerFg), style.Strikethrough(true))
	case active:
		// In color alone: a heavier weight would widen the tab and move
		// those after it.
		name.Style(style.TextColor(p.text))
	default:
		name.Style(style.TextColor(p.muted))
	}
	// The dot of unsaved changes turns into the cross under the pointer.
	x := ui.ButtonBase().Style(style.Width(18), style.Height(18), style.Radius(4), style.Justify(style.Center), style.Align(style.Center),
		style.Hover(style.Background(p.hover)), hoverFade).Label(t.closeLabel())
	onX := hovered(x, fmt.Sprintf("tabx-%d", t.id))
	x.Children(func() {
		switch {
		case t.ed != nil && t.ed.dirty() && !onX:
			ui.Box().Key("dot").Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(p.text.Alpha(0.7)), dotPop)
		case t.pinned && !onX:
			// A pinned tab shows its pin, the cross under the pointer.
			ui.Icon(iconPin).Key("pin").Style(style.FontSize(12), style.TextColor(p.muted), crossFade)
		case active || onTab || onX:
			ui.Icon(iconX).Key("x").Style(style.FontSize(13), style.TextColor(p.muted), crossFade)
		}
	})
	x.OnClick(func() {
		// After the frame, which may be drawing the columns: the column
		// may go with its last tab.
		a.post(func() { a.closeTab(t, nil, nil) })
	})
}

// middleButton is the middle mouse button, as InputEvent.Button names it:
// 0 the primary button and 1 the secondary.
const middleButton = 2

// tabMiddle takes the input of the middle button on a tab, which closes
// the tab rather than shows it, as a browser's tabs do. The press is
// taken, so that the release comes back here wherever in the tab it is,
// and the tab it is on is remembered while it is held, so that the frames
// between do not show it. Let go of off the tab, box as the last frame
// laid it out, it closes nothing, as in a browser.
func (a *app) tabMiddle(t *colTab, ev ui.InputEvent, box ui.Rect) bool {
	if ev.Button != middleButton {
		// A press of another button ends one of the middle whose release
		// never came, which would keep the tab from showing.
		if ev.Kind == ui.InputPointerDown {
			a.middle = nil
		}
		return false
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		a.middle = t
		return true
	case ui.InputPointerUp:
		on := box.W == 0 || ev.X >= 0 && ev.Y >= 0 && ev.X < box.W && ev.Y < box.H
		if a.middle == t && on {
			a.post(func() { a.closeTab(t, nil, nil) })
		}
		a.middle = nil
		return true
	}
	return false
}

// tabWheel scrolls a column's tabs with the wheel: a plain wheel, which a
// container that only scrolls sideways leaves alone, scrolls them as
// browsers scroll their tabs. A sideways wheel, or one with Shift, which
// turns it sideways, is the container's own.
func (a *app) tabWheel(col *column, ev ui.InputEvent) bool {
	// swipeSideways the other way around: the wheel goes down as the tabs go
	// sideways, and a touchpad's swipe carries a little of the other way.
	if ev.Kind != ui.InputScroll || ev.Mods&ui.Shift != 0 || max(ev.DY, -ev.DY) <= max(ev.DX, -ev.DX) {
		return false
	}
	// A notch glides there, as it scrolls the containers the wheel is left;
	// a touchpad's moves follow the fingers, and land at once. Notches on
	// their way pile up from where the last aimed, since the glide does not
	// tell where it goes.
	s := &col.tabScroll
	if !s.Scrolling() {
		col.tabWheelTo = s.X
	}
	col.tabWheelTo = clamp(col.tabWheelTo+ev.DY, 0, s.MaxX)
	slide := tabWheelGlide
	if ev.Precise {
		slide = tabWheelLand
	}
	s.ScrollTo(col.tabWheelTo, s.Y, slide)
	return true
}

// tabMenu is the menu of a tab.
func (a *app) tabMenu(m *ui.Menu, col *column, t *colTab) {
	// show makes the tab the one commands are for.
	show := func(fn func()) {
		a.post(func() {
			if col, i := a.locate(t); col != nil {
				a.activate(col, i, true)
				fn()
			}
		})
	}
	m.Item(locales.TabClose()).OnClick(func() {
		a.post(func() { a.closeTab(t, nil, nil) })
	})
	m.Item(locales.TabCloseOthers()).Disabled(len(col.tabs) < 2).OnClick(func() {
		a.post(func() { a.closeOthers(col, t) })
	})
	m.Item(locales.TabCloseAll()).OnClick(func() {
		// Pinned tabs stay.
		a.post(func() {
			a.closeTabs(slices.DeleteFunc(slices.Clone(col.tabs), func(t *colTab) bool { return t.pinned }), nil, nil)
		})
	})
	pin := locales.TabPin()
	if t.pinned {
		pin = locales.TabUnpin()
	}
	m.Item(pin).OnClick(func() {
		a.post(func() { a.pinTab(t, !t.pinned) })
	})
	m.Separator()
	var pluginDoc *document
	if t.ed != nil {
		pluginDoc = t.ed.document
	}
	a.pluginMenuItems(m, "tab/context", t.path(), a.pluginContext("tab/context", pluginDoc))
	a.columnLockMenu(m, col)
	m.Item(locales.CmdViewSplitRight()).OnClick(func() {
		show(a.splitRight)
	})
	m.Item(locales.CmdViewSplitDown()).OnClick(func() {
		show(a.splitDown)
	})
	at := slices.Index(a.cols, col)
	alone := len(col.tabs) < 2
	m.Item(locales.MoveToNextColumn()).Disabled(alone && at == len(a.cols)-1).OnClick(func() {
		show(func() { a.moveTabBy(1) })
	})
	m.Item(locales.MoveToPrevColumn()).Disabled(alone && at == 0).OnClick(func() {
		show(func() { a.moveTabBy(-1) })
	})
	a.moveToProjectMenu(m, t)
	if t.term != nil {
		m.Item(locales.TermMoveLockedRight()).OnClick(func() {
			a.post(func() { a.terminalToLockedRight(t.term) })
		})
		m.Item(locales.MoveToPanel()).OnClick(func() {
			a.post(func() { a.terminalToPanel(t.term) })
		})
		m.Item(locales.TermRename()).OnClick(func() {
			a.post(func() { a.askRenameTerminal(t.term) })
		})
		a.hcMenu(m, t.term)
		return
	}
	m.Separator()
	if d := t.ed; d != nil && canPreview(d.document) {
		label := locales.ShowPreview()
		if d.preview != nil {
			label = locales.ShowSource()
		}
		m.Item(label).OnClick(func() {
			show(func() { a.setPreview(d, d.preview == nil); a.focusColumn() })
		})
		m.Item(locales.CmdViewPreviewToSide()).OnClick(func() {
			show(a.previewToSide)
		})
	}
	path := t.path()
	if t.diff != nil {
		m.Item(locales.OpenFile()).OnClick(func() {
			show(a.openChanges)
		})
	} else if t.ed != nil && path != "" && a.repositoryForPath(path).git.repo != nil {
		m.Item(locales.CmdGitOpenChanges()).OnClick(func() {
			show(a.openChanges)
		})
	}
	m.Item(locales.ScmRevealInExplorer()).Disabled(path == "" || a.root == "").OnClick(func() {
		a.post(func() { a.showExplorer(); a.revealInTree(path) })
	})
	m.Item(revealLabel()).Disabled(path == "" || remote.Is(path)).OnClick(func() {
		a.host.reveal(path)
	})
	m.Item(locales.CopyPath()).Disabled(path == "").OnClick(func() {
		a.copyPath(path, false)
	})
	m.Item(locales.CopyRelativePath()).Disabled(path == "").OnClick(func() {
		a.copyPath(path, true)
	})
	if path != "" && a.repositoryForPath(path).git.repo != nil {
		m.Separator()
		m.Item(locales.CmdGitFileHistory()).OnClick(func() {
			a.post(func() { a.showFileHistory(path) })
		})
		m.Item(locales.CmdGitOpenFileOnRemote()).OnClick(func() {
			a.post(func() { a.fileOnRemote(path, t.ed, false) })
		})
		m.Item(locales.CmdGitCopyPermalink()).OnClick(func() {
			a.post(func() { a.fileOnRemote(path, t.ed, true) })
		})
	}
}

func (a *app) columnLockMenu(m *ui.Menu, col *column) {
	label := locales.LockColumn()
	if col.locked {
		label = locales.UnlockColumn()
	}
	m.Item(label).OnClick(func() {
		a.post(func() { a.toggleColumnLock(col) })
	})
}
