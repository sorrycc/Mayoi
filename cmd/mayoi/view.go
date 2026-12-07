package main

import (
	"bytes"
	"cmp"
	_ "embed"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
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
	"mayoi/internal/remote"
	"mayoi/locales"
)

const (
	titleBarH  = 38
	tabStripH  = 35
	crumbsH    = 24
	statusBarH = 24
	panelHeadH = 34
	// panelTitleW is the least width of a panel at a side that still
	// shows its title, past the room its terminals and tools need.
	panelTitleW = 300
)

// view builds the window: a title bar, the explorer beside the editor
// and the terminal panel below it, and a status bar. It is made once, as
// the project shows; what changes follows the frame (frames.go), before
// which beforeFrame runs the project's work.
func (a *app) view() {
	c := ui.Current()
	a.setServices(c)
	a.review.ctx = c
	onFrame(a, a.beforeFrame, a.afterFrame)
	ui.OnCleanup(func() { offFrame(a) })
	a.beforeFrame()
	w := a.window
	root := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill),
		style.Background(follow(func() style.Color { return a.pal.chrome })))
	root.Children(func() {
		a.titleBar()
		// The panes keep their places in the tree as the sidebar and the
		// panel come and go, so that the editors keep their state. The
		// panel is at the window's edge, past the sidebar, so that with
		// both on a side the panel is the outer one.
		ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
			ui.Show(follow(func() bool { return a.rail != nil }), func() { a.rail() })
			ui.Show(follow(func() bool { return a.panelAt() == "left" }), func() { a.sidePanel(false) })
			ui.Show(follow(func() bool { return !w.SidebarClosed && !a.settings.SidebarRight }), func() { a.sidebarPane(false) })
			main := ui.Column().Key("main").Style(style.MinWidth(0), style.Dynamic(func() style.Attr {
				tick()
				side := a.panelAt()
				if (side == "left" || side == "right") && a.panelMax {
					// A panel maximized at a side takes the row, so the
					// editors give it theirs rather than sharing it. One at
					// the bottom is in the editors' column, and takes theirs.
					return style.Of(style.Grow(0), style.Width(0))
				}
				// Inset from the window's edges where it meets them.
				s := a.settings
				left := a.rail == nil && side != "left" && (w.SidebarClosed || s.SidebarRight)
				right := side != "right" && (w.SidebarClosed || !s.SidebarRight)
				return style.Of(style.Grow(1), a.cardStyle(left, right))
			}))
			main.Children(func() { a.main() })
			ui.Show(follow(func() bool { return !w.SidebarClosed && a.settings.SidebarRight }), func() { a.sidebarPane(true) })
			ui.Show(follow(func() bool { return a.panelAt() == "right" }), func() { a.sidePanel(true) })
		})
		a.statusBar()
	})
	a.quickOpenView()
	a.branchPickerView()
	a.stashPickerView()
	a.prPickerView()
	a.prChecksView()
	a.worktreePickerView()
	a.repositoryPickerView()
	a.recentPickerView()
	a.pluginPickerView()
	a.hoverView()
	a.themePickerView()
	a.remotePickerView()
	a.conflictsView()
	a.diagramOverlayView()
	a.promptView()
	a.confirmView()
	a.signinView()
	a.windowKeys()
	live(a.shortcuts)
}

// panelAt is the side the panel shows at, "" while it is closed.
func (a *app) panelAt() string {
	if !a.window.PanelOpen {
		return ""
	}
	return a.panelSide()
}

// sidebarPane is the sidebar, at the right of the window or its left,
// its splitter along the edge facing the editors.
func (a *app) sidebarPane(right bool) {
	c := ui.Current()
	w := a.window
	at, dir := edgeRight, float32(1)
	border := style.BorderWidth(0, 1, 0, 0)
	if right {
		at, dir = edgeLeft, -1
		border = style.BorderWidth(0, 0, 0, 1)
	}
	box := ui.Column().Key("sidebar").Style(style.NoShrink(true), border,
		style.Width(follow(func() float32 { return w.SidebarWidth })),
		style.BorderColor(follow(func() style.Color { return a.pal.seam() })))
	a.grained(box)
	box.Children(func() {
		a.sidebar()
		a.splitter(at, func(d float32) {
			width := c.Size().Peek().Width
			w.SidebarWidth = clamp(w.SidebarWidth+dir*d, 160, max(width-320, 160))
		})
	})
}

// beforeFrame runs the project's work before each frame: what was posted
// to it, its chain of commands, its theme, and which pane has the keys.
func (a *app) beforeFrame() {
	c := a.services.ctx()
	// Restoring a preview uses font metrics to recover its scroll position.
	if p := a.settings.Prefs; !a.font.is(p) {
		a.font = newCodeFont(p)
	}
	if !a.started {
		// Before what was posted meanwhile, as opening the file the app was
		// started with: it opens in the columns of the last session.
		a.started = true
		a.start()
	}
	a.drain()
	for _, d := range a.docs {
		if d.pastedLanguage && d.buf.Snapshot().Len() == 0 {
			a.clearDocumentLanguage(d)
		}
	}
	a.pumpChain()
	// Which place takes the keys: that of the element with the focus.
	a.keyFocus = a.focusedPlace()
	// The key the keymap took is let go of where its release does not
	// come: in a place with no text, or another window.
	if a.held != nil && (a.blurred || a.keyFocus != placeEditor && a.keyFocus != placeInput && a.keyFocus != placeDiff) {
		a.held = nil
	}
	a.pal = a.applyTheme()
	updateLinuxControlsTheme(a.fade.to)
	a.themeTerminals()
	a.fontTerminals()
	a.copyTerminals()
	a.builds++
	if now := c.Now(); now != a.frameAt {
		a.frameAt = now
		a.frame++
		for el := range a.dragEls {
			if el.Valid() {
				a.dragNow = true
			} else {
				delete(a.dragEls, el)
			}
		}
		a.dragging, a.dragNow = a.dragNow, false
	}
	// Cancel a diff's pending mark before another view advances its shared history.
	for _, col := range a.cols {
		for _, t := range col.tabs {
			v := t.diff
			if v == nil || v.editing == nil || !v.editing.ed.composing {
				continue
			}
			if t != col.tab() || !v.pane.FocusWithin() {
				v.editing.endCompose()
			}
		}
	}
	a.copyDrop = c.Modifiers()&ui.Alt != 0
	c.SetZoom(float32(math.Pow(1.2, float64(a.settings.ZoomLevel))))
	// Which pane has the keyboard focus, as the frame before left it, and
	// which column: its editor is the one typing is of.
	keys := -1
	for i, col := range a.cols {
		if col.body.FocusWithin() {
			keys = i
		}
		if len(col.tabs) > 0 {
			col.holds = holdNone // a tab came: the column holds the keys no more
		}
		switch t := col.tab(); {
		case t == nil:
			// A button of its welcome page focused makes it the column too.
			if col.body.FocusWithin() {
				a.focus, a.col = paneEditor, i
			}
			switch held := col.body.Focused(); {
			case held && col.holds == holdAsked:
				col.holds = holdHeld
			case !held && col.holds == holdHeld:
				// Let go: no longer a stop of Tab.
				col.holds = holdNone
			}
		case t.ed != nil && t.ed.area.FocusWithin():
			a.focus, a.col = paneEditor, i
			t.ed.typist = t.ed
		case t.ed != nil && t.ed.unread() && col.body.FocusWithin():
			// Try Again of a file not read focused makes it the column too.
			a.focus, a.col = paneEditor, i
		case t.term != nil && (t.term.view.FocusWithin() || t.term.findInput.Focused()):
			a.focus, a.col = paneEditor, i
		case t.view != nil && t.view.pane.FocusWithin():
			a.focus, a.col = paneEditor, i
		case t.diff != nil && t.diff.pane.FocusWithin():
			a.focus, a.col = paneEditor, i
		case t.tool != nil && t.tool.pane.FocusWithin():
			a.focus, a.col = paneEditor, i
		case t.issue != nil && t.issue.pane.FocusWithin():
			a.focus, a.col = paneEditor, i
		case t.ed != nil && t.ed.preview != nil && t.ed.preview.pane.FocusWithin():
			a.focus, a.col = paneEditor, i
		}
	}
	if keys >= 0 && keys != a.keysCol {
		a.keyboardTo(a.cols[keys])
	}
	a.keysCol = keys
	a.autoSaveTick()
	switch {
	case a.panelTerm != nil && (a.panelTerm.view.FocusWithin() || a.panelTerm.findInput.Focused()):
		a.focus = paneTerminal
	case a.files.List.FocusWithin():
		a.focus = paneFiles
	}
	if s := &a.completion; s.ed != nil && (a.activeEditor() != s.ed || !s.ed.area.Focused() || a.blurred) {
		a.closeCompletion()
	}
	inEditor := a.keyFocus == placeEditor
	d := a.activeEditor()
	copyAll := inEditor && d != nil && len(d.cursors) > 0
	if inEditor != a.cutInEditor || copyAll != a.copyAll {
		a.cutInEditor, a.copyAll = inEditor, copyAll
		a.host.menuChanged()
	}
	for _, msg := range a.errors {
		c.Toast(msg)
	}
	a.errors = a.errors[:0]
	if len(a.notes) > 0 {
		// The character holds up its megaphone for a while.
		a.toldAt = c.Now()
	}
	for _, n := range a.notes {
		if n.action != nil {
			c.ToastAction(n.message, n.label, n.action)
		} else {
			c.Toast(n.message)
		}
	}
	a.notes = a.notes[:0]
	a.pluginTick()
	a.tick()
}

// afterFrame runs the project's work once the frame's parts were made.
func (a *app) afterFrame() {}

// main is the columns of editors and, below them, the panel when it is
// at the bottom.
func (a *app) main() {
	c := ui.Current()
	w := a.window
	a.remoteBanner()
	editor := ui.Column().Key("editor").Style(style.Grow(1), style.MinHeight(0), style.Overflow(style.Clip),
		style.Background(follow(func() style.Color { return a.pal.editor })),
		style.When(follow(func() bool { return w.PanelOpen && a.panelMax }),
			// Out of sight, but built, so that the editors keep their state.
			style.Of(style.Grow(0), style.Height(0), style.Invisible(true))))
	editor.Children(func() { a.columns() })
	ui.Show(follow(func() bool { return a.panelAt() == "bottom" }), func() {
		room := func() float32 { return c.Size().Get().Height - titleBarH - statusBarH }
		height := func() float32 { return clamp(w.PanelHeight, 80, max(room()-80, 80)) }
		box := ui.Column().Key("panel").Style(style.NoShrink(true), style.BorderWidth(1, 0, 0, 0),
			style.BorderColor(follow(func() style.Color { return a.pal.border })),
			style.Dynamic(func() style.Attr {
				tick()
				if a.panelMax {
					return style.Grow(1)
				}
				return style.Height(height())
			}))
		box.Children(func() {
			a.panel()
			ui.Show(follow(func() bool { return !a.panelMax }), func() {
				a.splitter(edgeTop, func(d float32) {
					r := c.Size().Peek().Height - titleBarH - statusBarH
					w.PanelHeight = clamp(clamp(w.PanelHeight, 80, max(r-80, 80))-d, 80, max(r-80, 80))
				})
			})
		})
	})
}

// panelSide is the side the terminal panel is on: "bottom", "left" or
// "right".
func (a *app) panelSide() string {
	switch a.settings.PanelPosition {
	case "left", "right":
		return a.settings.PanelPosition
	}
	return "bottom"
}

// sidePanel is the terminal panel at a side of the window, past the
// sidebar, its splitter along the edge facing the editors.
func (a *app) sidePanel(right bool) {
	c := ui.Current()
	w := a.window
	at, dir := edgeRight, float32(1)
	border := style.BorderWidth(0, 1, 0, 0)
	if right {
		at, dir = edgeLeft, -1
		border = style.BorderWidth(0, 0, 0, 1)
	}
	// It leaves the editors 320 points beside the sidebar and the rail,
	// as the sidebar leaves them, however narrow the window.
	room := func(width float32) float32 {
		r := width - 320
		if !w.SidebarClosed {
			r -= w.SidebarWidth
		}
		if a.rail != nil {
			r -= railW
		}
		return max(r, minPanelW)
	}
	box := ui.Column().Key("panel").Style(style.NoShrink(true), border,
		style.BorderColor(follow(func() style.Color { return a.pal.border })),
		style.Dynamic(func() style.Attr {
			tick()
			if a.panelMax {
				return style.Grow(1)
			}
			return style.Width(clamp(w.PanelWidth, minPanelW, room(c.Size().Get().Width)))
		}))
	box.Children(func() {
		a.panel()
		ui.Show(follow(func() bool { return !a.panelMax }), func() {
			a.splitter(at, func(d float32) {
				r := room(c.Size().Peek().Width)
				w.PanelWidth = clamp(clamp(w.PanelWidth, minPanelW, r)+dir*d, minPanelW, r)
			})
		})
	})
}

// edge is an edge of a pane, which its splitter is along.
type edge int

const (
	edgeRight edge = iota // the sidebar's, on the left
	edgeTop               // the panel's
	edgeLeft              // a column's, after the first, or the sidebar's on the right
)

// splitter is the handle along an edge of a pane that resizes it. drag
// gets how far the pointer moved, across the edge.
func (a *app) splitter(at edge, drag func(d float32)) ui.Element {
	h := ui.Box().Style(style.Position(style.Absolute))
	switch at {
	case edgeTop:
		h.Style(style.Top(0), style.Left(0), style.Right(0), style.Height(5), style.Cursor(style.CursorResizeNS))
	case edgeLeft:
		h.Style(style.Top(0), style.Bottom(0), style.Left(0), style.Width(5), style.Cursor(style.CursorResizeEW))
	default:
		h.Style(style.Top(0), style.Bottom(0), style.Right(0), style.Width(5), style.Cursor(style.CursorResizeEW))
	}
	// The line shows once the pointer rests on the edge, as one crossing
	// it on its way elsewhere does not light it, and fades in and out.
	// Held, it shows at once.
	hover, held := ui.NewSignal(false), ui.NewSignal(false)
	var px, py float32
	var last ui.Point
	h.OnHover(hover.Set)
	h.OnPointerMove(func(x, y float32) { px, py = x, y })
	h.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button == 0 {
				held.Set(true)
				last = ev.Window
			}
		case ui.PointerMove:
			if !held.Peek() {
				return
			}
			dx, dy := ev.Window.X-last.X, ev.Window.Y-last.Y
			last = ev.Window
			if dx == 0 && dy == 0 {
				return
			}
			if at == edgeTop {
				drag(dy)
			} else {
				drag(dx)
			}
			a.settings.Changed()
		case ui.PointerRelease, ui.PointerCancel:
			held.Set(false)
		}
	})
	lit := ui.NewAnimated(0, ui.Animation{Duration: motionShow})
	ui.Watch(func() int {
		switch {
		case held.Get():
			return 2
		case hover.Get():
			return 1
		}
		return 0
	}, func(v, _ int) {
		switch v {
		case 2:
			lit.Jump(1)
		case 1:
			lit.Animate(1, ui.Animation{Duration: motionShow, Delay: 250 * time.Millisecond})
		default:
			lit.Animate(0, ui.Animation{Duration: motionShow})
		}
	})
	h.Children(func() {
		line := ui.Box().Style(style.Position(style.Absolute)).PassThrough(true)
		switch at {
		case edgeTop:
			line.Style(style.Top(0), style.Left(0), style.Right(0), style.Height(2))
		case edgeLeft:
			line.Style(style.Top(0), style.Bottom(0), style.Left(0), style.Width(2))
		default:
			line.Style(style.Top(0), style.Bottom(0), style.Right(0), style.Width(2))
		}
		line.Draw(func(pt *ui.Painter, r ui.Rect) {
			k := lit.Get()
			if k < 0.01 {
				return
			}
			if a.pal.card > 0 {
				// Around a card, it lights around the pointer, as Qoder's do.
				col := a.pal.accent.Alpha(k)
				if at == edgeTop {
					drawSeamLight(pt, r, true, r.X+px, col)
				} else {
					drawSeamLight(pt, r, false, r.Y+py, col)
				}
				return
			}
			pt.Fill(r, a.pal.accentDim.Alpha(k), 0)
		})
		ui.Effect(func() {
			lit.Get()
			hover.Get()
			line.Repaint()
		})
	})
	return h
}

// titleBar is the bar at the top of the window: the buttons of the
// sidebar and the terminal, at their sides, and the command center.
func (a *app) titleBar() {
	c := ui.Current()
	bar := c.TitleBar()
	row := ui.Row().Style(style.Align(style.Center), style.BorderWidth(0, 0, 1, 0),
		style.BorderColor(follow(func() style.Color { return a.pal.hairline() })),
		style.Dynamic(func() style.Attr {
			b := bar.Get()
			rightPad := b.Right + 8
			if runtime.GOOS == "linux" && b.Right > 0 {
				rightPad = b.Right - 2
			}
			return style.Of(style.Height(max(b.Height, titleBarH)), style.Padding(0, rightPad, 0, b.Left+10))
		})).DragWindow()
	a.grained(row)
	row.Children(func() {
		// The sidebar's button is on its side. The terminal's is on the
		// panel's: at the left of the bar when the panel is at the
		// window's left, past the sidebar's button when the sidebar is
		// there too, as the panel lies past the sidebar; at the right
		// otherwise.
		sidebarButton := func() {
			a.iconButtonFace(a.withKey(locales.CmdViewSidebar(), "view.sidebar"), func() bool { return !a.window.SidebarClosed }, func() *ui.SVG {
				if a.settings.SidebarRight {
					return iconSidebarRight
				}
				return iconSidebar
			}).OnClick(a.toggleSidebar)
		}
		terminalButton := func() {
			btn := a.iconButtonFace(a.withKey(locales.CmdViewTerminal(), "view.terminal"), func() bool { return a.window.PanelOpen }, func() *ui.SVG { return iconTerminal })
			if runtime.GOOS == "linux" {
				btn.Style(style.Padding(1, 0, 0, 0))
			}
			btn.OnClick(a.togglePanel)
		}
		ui.Row().Style(style.Basis(0), style.Grow(1), style.MinWidth(56), style.Gap(2)).Children(func() {
			if hostOS != "darwin" {
				a.iconButton(iconMenu, locales.Menu(), false).Menu(a.appUIMenu)
			}
			ui.Show(follow(func() bool { return a.panelSide() == "left" }), terminalButton)
			ui.Show(follow(func() bool { return !a.settings.SidebarRight }), sidebarButton)
		})
		ui.Row().Style(style.Width(420), style.MaxWidth(style.Percent(68)), style.Shrink(1), style.MinWidth(140), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
			a.commandCenter()
		})
		ui.Row().Style(style.Basis(0), style.Grow(1), style.MinWidth(56), style.Justify(style.End), style.Gap(2)).Children(func() {
			ui.Show(follow(func() bool { return a.panelSide() != "left" }), terminalButton)
			ui.Show(follow(func() bool { return a.settings.SidebarRight }), sidebarButton)
		})
	})
}

// commandCenter is the box in the middle of the title bar: it names the
// document and the folder, and opens quick open.
func (a *app) commandCenter() {
	p := func() *palette { tick(); return a.pal }
	b := ui.ButtonBase().Key("command-center").Style(style.Height(24), style.Width(style.Fill), style.Padding(0, 10), style.Gap(8), style.Radius(6),
		style.Justify(style.Center), style.Align(style.Center), style.BorderWidth(1),
		style.Dynamic(func() style.Attr {
			p := p()
			return style.Of(style.Background(p.surface), style.BorderColor(p.border),
				style.Hover(style.Background(p.surfaceHover), style.BorderColor(mix(p.border, p.muted, 0.3))),
				style.Pressed(style.Background(p.surfacePressed)))
		}), hoverFade).
		Label(locales.QuickOpenLabel()).Tooltip(a.withKey(locales.QuickOpenLabel(), "go.quickOpen")).Group()
	b.Children(func() {
		ui.Icon(iconSearch).Style(style.FontSize(12), style.Dynamic(func() style.Attr {
			p := p()
			return style.Of(style.TextColor(p.faint), style.GroupHover(style.TextColor(p.muted)))
		}))
		live(func() {
			p := a.pal
			// Its padding, the icon and the gaps.
			room := b.Bounds().W - 2*10 - 12 - 2*8
			name, folder := "", ""
			if t := a.activeTab(); t != nil {
				name = t.name()
				if t.ed != nil && t.ed.dirty() {
					name = "● " + name
				}
			}
			if a.root != "" {
				folder = filepath.Base(a.root)
				if label, ok := folderTargetLabel(a.root); ok {
					folder = filepath.Base(hostPath(a.root)) + " [" + label + "]"
				}
			}
			var nameW float32
			if name != "" {
				nameW, _ = measureText(name, style.Of(style.FontSize(12), style.FontWeight(550)), 0)
			}
			if name != "" && folder != "" && room > 0 {
				// The folder goes before the name is cut short.
				folderW, _ := measureText(folder, style.FontSize(12), 0)
				if nameW+8+folderW > room {
					folder = ""
				}
			}
			switch {
			case name != "" && a.root != "":
				// A short name, as a terminal's "zsh", keeps its own width
				// rather than a gap after it.
				ui.Text(name).Style(style.FontSize(12), style.FontWeight(550), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1), style.MinWidth(min(32, nameW)))
				if folder != "" {
					ui.Text(folder).Style(style.FontSize(12), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1), style.MinWidth(24))
				}
			case name != "" || folder != "":
				ui.Text(name+folder).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1))
			default:
				ui.Text("Mayoi").Style(style.FontSize(12), style.FontWeight(500), style.TextColor(p.muted), style.SingleLine(true))
			}
		})
	})
	b.OnClick(func() {
		a.openQuick("")
	})
}

// iconButton is a small square button showing an icon, its tooltip the
// label.
func (a *app) iconButton(icon *ui.SVG, label string, on bool) ui.Element {
	return a.iconButtonOf(label, on, func(look style.Attr, _ func() style.Color) {
		ui.Icon(icon).Style(style.FontSize(15), look)
	})
}

// iconButtonFace is iconButton whose icon, and whether it is on, follow
// the frame.
func (a *app) iconButtonFace(label string, on func() bool, icon func() *ui.SVG) ui.Element {
	b := a.iconButtonOf(label, false, nil)
	b.Children(func() {
		liveOn(icon, func(svg *ui.SVG) {
			ui.Icon(svg).Style(style.FontSize(15), style.Dynamic(func() style.Attr {
				tick()
				p := a.pal
				col := p.muted
				if on() {
					col = p.text
				}
				return style.Of(style.TextColor(col), style.GroupHover(style.TextColor(p.text)))
			}))
		})
	})
	return b
}

// iconButtonOf is iconButton with what face makes in place of its icon,
// as a ring that turns while what it started runs: look colors an icon,
// muted until the pointer is over the button or it is on, and col is that
// color for what face draws. With face nil, the caller gives the button
// its children.
func (a *app) iconButtonOf(label string, on bool, face func(look style.Attr, col func() style.Color)) ui.Element {
	b := ui.ButtonBase().Style(style.Width(26), style.Height(24), style.Radius(5), style.Justify(style.Center), style.Align(style.Center),
		frameStyle(func() style.Attr {
			return style.Of(style.Hover(style.Background(a.pal.hover)), style.Pressed(style.Background(a.pal.hover)))
		}),
		revealFade).Label(label).Tooltip(label).Group()
	pressPose(b)
	if face != nil {
		over := ui.NewSignal(false)
		b.OnHover(over.Set)
		b.Children(func() {
			look := style.Dynamic(func() style.Attr {
				tick()
				p := a.pal
				col := p.muted
				if on {
					col = p.text
				}
				return style.Of(style.TextColor(col), style.GroupHover(style.TextColor(p.text)))
			})
			face(look, func() style.Color {
				p := a.pal
				if on || over.Peek() {
					return p.text
				}
				return p.muted
			})
		})
	}
	return b
}

// minColumnW is the least width a column is dragged to.
const minColumnW = 160

// minPanelW is the least width the panel is dragged to at a side.
const minPanelW = 160

// minColumnH is the least height of a column split below another: its tab
// strip and a few lines.
const minColumnH = 120

// columns is the editor area: its columns side by side, and some split
// one above another. It is made anew as the layout's shape changes, a
// column split or closed; the shares of the panes follow the frame.
func (a *app) columns() {
	liveOn(func() string {
		a.findCol = a.column()
		return a.layout.shape(a.cols)
	}, func(string) {
		a.tileView(a.layout)
	})
}

// shape returns the shape of the layout, of the columns cols, as a key: its
// groups and their columns, by their ids, and their directions.
func (g *tile) shape(cols []*column) string {
	var b strings.Builder
	var walk func(g *tile)
	walk = func(g *tile) {
		if g.col != nil {
			if slices.Contains(cols, g.col) {
				fmt.Fprintf(&b, "c%d", g.col.id)
			}
			return
		}
		if g.down {
			b.WriteString("D(")
		} else {
			b.WriteString("R(")
		}
		for _, k := range g.kids {
			walk(k)
			b.WriteByte(',')
		}
		b.WriteByte(')')
	}
	walk(g)
	return b.String()
}

// tileView is a group of the layout, its panes side by side or one above
// the other, which share its room by their weights, with a handle between
// two that moves the room from one to the other.
func (a *app) tileView(g *tile) {
	box := ui.Row()
	least := float32(minColumnW)
	if g.down {
		box, least = ui.Column(), minColumnH
	}
	size := func() float32 {
		if b := g.view.Bounds(); g.down {
			return b.H
		} else {
			return b.W
		}
	}
	box.Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Align(style.Stretch)).Ref(&g.view)
	kids := slices.Clone(g.kids)
	box.Children(func() {
		shown := 0
		for i, k := range kids {
			if k.col != nil && !slices.Contains(a.cols, k.col) {
				continue
			}
			key := fmt.Sprint("tile-", k.id)
			if k.col != nil {
				// A column keeps its key wherever it moves in the layout.
				key = fmt.Sprint("col-", k.col.id)
			}
			kb := ui.Column().Key(key).Style(style.Basis(0), style.MinWidth(0), style.MinHeight(0),
				style.Grow(follow(k.share)))
			if shown > 0 {
				border := style.BorderWidth(0, 0, 0, 1)
				if g.down {
					border = style.BorderWidth(1, 0, 0, 0)
				}
				kb.Style(border, style.BorderColor(follow(func() style.Color { return a.pal.border })))
			}
			shown++
			kb.Children(func() {
				if k.col != nil {
					a.columnView(k.col)
				} else {
					a.tileView(k)
				}
				if i == 0 {
					return
				}
				prev := kids[i-1]
				at := edgeLeft
				if g.down {
					at = edgeTop
				}
				a.splitter(at, func(d float32) {
					size := size()
					if size <= 0 {
						return
					}
					var total float32
					for _, k := range kids {
						total += k.share()
					}
					least := least / size * total
					by := d / size * total
					if lo, hi := least-prev.share(), k.share()-least; lo <= hi {
						by = clamp(by, lo, hi)
						prev.setShare(prev.share() + by)
						k.setShare(k.share() - by)
						a.rememberTabs()
					}
				})
			})
		}
	})
}

// tabMode is what a column's tab shows: its page is made anew as it
// changes.
type tabMode struct {
	t    *colTab
	mode int
}

// Modes of a tab of a file.
const (
	modeEditor = iota
	modeUnread
	modePreview
	modeLongLine
	modeReview
)

// pageMode returns what the tab t of a column shows, and does what the
// frame does for the tabs before they show: the editors of the others go
// out of sight, and that of t notes it shows.
func (a *app) pageMode(col *column, t *colTab) tabMode {
	for _, o := range col.tabs {
		if o != t && o.ed != nil {
			a.hideEditor(o.ed)
		}
	}
	if t == nil || t.ed == nil {
		return tabMode{t: t}
	}
	d := t.ed
	switch {
	case d.unread():
		a.hideEditor(d)
		return tabMode{t, modeUnread}
	case d.preview != nil:
		a.hideEditor(d)
		return tabMode{t, modePreview}
	case d.longLine > 0:
		a.hideEditor(d)
		return tabMode{t, modeLongLine}
	case a.settings.EditorAgentContext && a.review.draft != nil && a.review.ed == d:
		return tabMode{t, modeReview}
	}
	d.areaKept = d.areaShown(a, col)
	if !d.areaKept && d.areaCol != nil && d.areaCol != col {
		// Moved to another column, it gets a new text area: it comes back
		// to its place as a tab shown again does.
		a.hideEditor(d)
	}
	d.areaCol, d.areaBuild, d.seenBuild = col, a.builds, a.builds
	if col == a.findCol {
		// A match stepped to in the pass before, as by a find arrow, is
		// where the editor goes in this one.
		a.findReveal(d)
	}
	return tabMode{t, modeEditor}
}

// columnView is a column: its tab strip, the breadcrumbs, and the editor
// or the terminal of the tab shown, or the welcome page.
func (a *app) columnView(col *column) {
	liveOn(func() [3]bool { return [3]bool{len(col.tabs) == 0, col.locked, col.holds != holdNone} }, func(k [3]bool) {
		if empty, locked, holds := k[0], k[1], k[2]; empty {
			a.emptyColumn(col, locked, holds)
			return
		}
		a.tabStrip(col)
		// A pull request's tab names it in its header.
		ui.Show(follow(func() bool {
			t := col.tab()
			return t != nil && t.term == nil && t.tool == nil && t.issue == nil && !t.isPR()
		}), func() {
			live(func() {
				if t := col.tab(); t != nil {
					a.breadcrumbs(col, t)
				}
			})
		})
		body := ui.Box().Key("body").Ref(&col.body).Style(style.Grow(1))
		over := a.takeFiles(body, col)
		body.Children(func() {
			liveOn(func() tabMode { return a.pageMode(col, col.tab()) }, func(m tabMode) {
				if m.t != nil {
					a.tabPage(col, m)
				}
			})
			live(func() { a.dropZones(col, over()) })
			live(func() { a.keepEditors(col, col.tab()) })
		})
	})
}

// emptyColumn is a column without tabs: the welcome page, or a locked
// column's way to a terminal.
func (a *app) emptyColumn(col *column, locked, holds bool) {
	if locked {
		a.tabStrip(col)
	}
	// It takes the keyboard, as a new empty column does, for what opens
	// next to go there.
	body := ui.Column().Ref(&col.body).Style(style.Grow(1), style.MinHeight(0)).Label(locales.EmptyColumn())
	if holds {
		body.Focusable().FocusRing(false)
	}
	over := a.takeFiles(body, col)
	body.Children(func() {
		if locked {
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(12),
				style.Background(follow(func() style.Color { return a.pal.editor }))).Children(func() {
				ui.Text(locales.LockedColumn()).Style(style.FontSize(14), style.TextColor(follow(func() style.Color { return a.pal.muted })))
				ui.Column().Style(style.Width(180), style.MaxWidth(style.Percent(100))).Children(func() {
					a.welcomeAction(iconPlus, locales.CmdViewNewTerminal(), "", func() {
						a.newTerminalTab(col, a.workDir(), true)
					})
				})
			})
		} else {
			a.welcome(&col.welcome)
		}
		live(func() { a.dropZones(col, over()) })
	})
}

// tabPage is the page of the tab shown in a column, made anew as the tab
// or what it shows changes.
func (a *app) tabPage(col *column, m tabMode) {
	shown := m.t
	page := ui.Column().Key(shown.id).Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0))
	if ed := shown.ed; ed != nil {
		a.modeFade(page, ed)
	}
	page.Children(func() {
		switch {
		case shown.term != nil:
			a.terminalView(shown.term)
		case shown.view != nil:
			a.viewerView(shown.view, shown.name())
		case shown.diff != nil:
			a.diffViewUI(shown.diff)
			// A pull request's other pages have no diff to find in.
			ui.Show(follow(func() bool {
				on := col == a.findCol && (!shown.isPR() || shown.diff.commit.pr.page == prChanges)
				if !on {
					shown.diff.find.on = false
				}
				return on
			}), func() { a.diffFindView(shown.diff) })
		case shown.merge != nil:
			a.mergeViewUI(shown.merge)
		case shown.tool != nil:
			a.toolViewUI(shown.tool)
		case shown.issue != nil:
			a.issueViewUI(shown.issue)
		case m.mode == modeUnread:
			a.loadingView(col, shown.ed)
		case m.mode == modePreview:
			v := shown.ed.preview
			if v.markdown != nil {
				ui.Effect(func() {
					tick()
					if col == a.findCol && a.find.open {
						a.findPreview = v.markdown
						a.searchPreview(v.markdown)
					}
				})
			}
			a.viewerView(v, shown.name())
			if v.markdown != nil {
				ui.Show(follow(func() bool { return col == a.findCol }), func() { a.previewFindView(v) })
			}
		case m.mode == modeLongLine:
			a.longLineView(shown.ed)
		case m.mode == modeReview:
			a.editorReviewView(shown.ed)
		default:
			d := shown.ed
			a.editorView(d)
			a.hunkPeekView(d)
			a.reviewBoxView(d)
			a.agentContextView(d)
			ui.Show(follow(func() bool { return col == a.findCol }), func() { a.findView(d) })
			a.vimLineView(d)
			a.wikiSuggestView(d)
			a.completionView(d)
		}
	})
}

// keepTabs is how many of a column's tabs out of sight keep their text
// areas: those shown last. The others come back with a new one.
const keepTabs = 8

// keepEditors builds the text areas of a column's tabs that showed and are
// out of sight now, hidden, where they show: they stay as they were, the
// heights of their rows and their place among them, for when the tab comes
// back, rather than start anew from estimates and scroll to their caret.
// Only the keepTabs shown last do, as an area keeps the layout of its text.
func (a *app) keepEditors(col *column, shown *colTab) {
	kept := a.keptTabs[:0]
	for _, t := range col.tabs {
		if d := t.ed; t != shown && d != nil && d.areaShown(a, col) {
			kept = append(kept, t)
		}
	}
	if len(kept) > keepTabs {
		slices.SortStableFunc(kept, func(x, y *colTab) int { return y.ed.seenBuild - x.ed.seenBuild })
		kept = kept[:keepTabs]
	}
	for _, t := range kept {
		d := t.ed
		d.areaCol, d.areaBuild = col, a.builds
		ui.Column().Key(t.id).Hidden(true).Children(func() {
			ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX)).Children(func() {
				ui.TextAreaBufferBase(d.buf)
			})
		})
	}
	clear(kept)
	a.keptTabs = kept[:0]
}

func (a *app) hideEditor(d *editor) {
	if !d.hidden {
		d.hidden, d.hiddenY = true, d.vscroll.Y
		if d.areaCol == nil {
			return // never shown: no area laid its lines out
		}
		snap := d.buf.Snapshot()
		g := a.geometry(d, snap.LineCount())
		top := g.at(d.vscroll.Y - editorPadY)
		d.hiddenAt, _ = snap.LineRange(top)
		d.hiddenOff, d.hiddenPlaced = editorPadY+g.top(top)-d.vscroll.Y, true
	}
}

// dragItem is what is dragged to a column: one of its tabs, or of
// another's, a terminal of the panel, a file of the sidebar, or issues and
// pull requests of the GitHub view. tree is set for a file of the
// explorer, which moves to the folder of a row it is dropped on.
type dragItem struct {
	tab  *colTab
	term *session
	file *fileDrag
	link *linkDrag
	tree *treeDrag
}

// owns reports whether what was dragged is this window's to take: a tab or
// a terminal dragged from another window stays there, as its view binds
// controls of that window, as do issues and pull requests, of its
// repository, or a file, which opens in any.
func (a *app) owns(it dragItem) bool {
	switch {
	case it.file != nil:
		return true
	case it.link != nil:
		return it.link.from == a
	case it.term != nil:
		return slices.Contains(a.terms, it.term)
	case it.tab != nil:
		col, _ := a.locate(it.tab)
		return col != nil
	}
	return false
}

// dropInColumn puts what was dragged at place at of a column. A tab of
// another project opens its file there.
func (a *app) dropInColumn(it dragItem, col *column, at int) {
	if slices.Index(a.cols, col) < 0 {
		return
	}
	if from := a.carrier(it); from != nil {
		a.takeTab(from, it.tab, col, at, a.copyDrop)
		return
	}
	if !a.owns(it) {
		return
	}
	switch {
	case it.file != nil:
		a.dropFile(it.file, col, at)
	case it.link != nil:
		a.dropLinks(it.link, col, at)
	case it.term != nil:
		a.terminalToColumn(it.term, col, at)
	case it.tab != nil:
		a.moveTab(it.tab, col, at)
	}
}

// dropBeside puts what was dragged in a column of its own, before a
// column or after it.
func (a *app) dropBeside(it dragItem, col *column, after bool) {
	if slices.Index(a.cols, col) < 0 {
		return
	}
	if from := a.carrier(it); from != nil {
		nc := a.splitColumn(col, after)
		a.takeTab(from, it.tab, nc, 0, a.copyDrop)
		if len(nc.tabs) == 0 {
			// It could not be opened.
			a.removeColumn(nc)
		}
		return
	}
	if !a.owns(it) {
		return
	}
	if it.file != nil {
		a.dropFileBeside(it.file, col, after)
		return
	}
	if it.link != nil {
		a.dropLinksBeside(it.link, col, after)
		return
	}
	if from, _ := a.locate(it.tab); from == col && len(col.tabs) == 1 {
		return // it is the column
	}
	a.dropInColumn(it, a.splitColumn(col, after), 0)
}

// takeFiles makes a column's body take files dragged from another app,
// which open in it, and reports whether they are over it.
func (a *app) takeFiles(body ui.Element, col *column) func() bool {
	body.OnFileDrop(func(paths []string) {
		paths = slices.Clone(paths)
		a.post(func() { a.dropOnColumn(paths, col) })
	})
	over := false
	body.OnFileDragOver(func(in bool) {
		if over != in {
			over = in
			requestFrame()
		}
	})
	return func() bool { return over }
}

// dropZones are where a tab or files dragged over a column are dropped:
// on a side, for a column of their own there, or between them, in this
// one. They are there only while something is dragged over the editor,
// a tab of another project too; over says files are over the column's
// body.
func (a *app) dropZones(col *column, over bool) {
	files := over || col.filesOver
	if !a.dragging && a.carried == nil && !files {
		return
	}
	w := col.body.Bounds().W
	side := min(w/4, 140)
	zone := func(key string, left, width, markLeft, markW float32, drop func(it dragItem), dropFiles func([]string)) {
		z := ui.Box().Key(key).Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Left(left), style.Width(width))
		at := fmt.Sprintf("%s-%d", key, col.id)
		_, ok := a.dragOver(z, at)
		if files && filesOver(z, at+"-files") {
			ok, over = true, true
		}
		if ok {
			ui.Box().Key(key+"-mark").Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Left(markLeft), style.Width(markW), style.Background(a.pal.accent.Alpha(0.14)), style.BorderWidth(1), style.BorderColor(a.pal.accentDim)).PassThrough(true)
		}
		z.OnDrop(func(it dragItem, _ ui.Point) {
			a.post(func() { drop(it) })
		})
		if files {
			z.OnFileDrop(func(paths []string) {
				paths = slices.Clone(paths)
				a.post(func() { dropFiles(paths) })
			})
		}
	}
	zone("drop-before", 0, side, 0, w/2, func(it dragItem) { a.dropBeside(it, col, false) },
		func(paths []string) { a.dropFilesBeside(paths, col, false) })
	zone("drop-in", side, w-2*side, 0, w, func(it dragItem) {
		if it.file != nil {
			// As files from another app: after the tab shown.
			a.dropFileOnColumn(it.file, col)
			return
		}
		if it.link != nil && a.owns(it) {
			// Into the terminal shown, or after the tab shown.
			a.dropLinksOnColumn(it.link, col)
			return
		}
		a.dropInColumn(it, col, len(col.tabs))
	},
		func(paths []string) { a.dropOnColumn(paths, col) })
	zone("drop-after", w-side, side, w/2, w/2, func(it dragItem) { a.dropBeside(it, col, true) },
		func(paths []string) { a.dropFilesBeside(paths, col, true) })
	if col.filesOver != over {
		col.filesOver = over
		if !over {
			// One more frame, without the zones.
			a.invalidate()
		}
	}
}

// dropMark tints a pane that takes what is dragged over it.
func (a *app) dropMark() {
	ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Left(0), style.Right(0), style.Background(a.pal.accent.Alpha(0.14)), style.BorderWidth(1), style.BorderColor(a.pal.accentDim)).PassThrough(true)

}

// breadcrumbs name the file a tab of column col shows and, in an editor,
// the blocks its caret is in. A folder of the file's path shows its files
// in a box, as clicked. An SVG has a button there to show it as a picture
// or as text.
func (a *app) breadcrumbs(col *column, t *colTab) {
	p := a.pal
	d := t.ed
	var parts []crumb
	if path := t.path(); path != "" {
		parts = crumbsOf(path, a.root, homeDir())
	} else if t.diff != nil && t.diff.commit != nil && t.diff.commit.pr != nil {
		parts = []crumb{{locales.PullRequest(), ""}, {t.name(), ""}}
	} else if t.diff != nil && t.diff.commit != nil && t.diff.commit.from != "" {
		parts = []crumb{{locales.Comparison(), ""}, {t.name(), ""}}
	} else if t.diff != nil && t.diff.commit != nil && t.diff.commit.rng != nil {
		parts = []crumb{{locales.Range(), ""}, {t.name(), ""}}
	} else if t.diff != nil && t.diff.commit != nil {
		parts = []crumb{{locales.DiffCommitName(git.ShortHash(t.diff.commit.hash)), ""}, {t.name(), ""}}
	} else {
		parts = []crumb{{t.name(), ""}}
	}
	if k := &a.crumbs; k.open && k.col == col && !a.crumbsValid() {
		a.closeCrumbs()
	}
	// The blocks the caret is in, after the file: the innermost two.
	var snap ui.TextSnapshot
	var scope []int
	if d != nil && d.preview == nil && isCode(d.document) {
		snap = d.buf.Snapshot()
		scope = d.scopesOf(snap, snap.LineAt(min(d.sel[1], snap.Len())))
		scope = scope[max(0, len(scope)-2):]
	}
	// In Markdown, the headings the reader is in.
	var heads *headingOutline
	var chain []int
	if t.diff == nil {
		heads, chain = a.headingCrumbs(d)
	}
	if k := &a.crumbs; k.open && k.heads && k.tab == t && k.at >= len(chain) {
		a.closeCrumbs()
	}
	// The symbols of a file go as its name does: with the name, in the tab
	// of another file, or with the text. Another column's box stays.
	if k := &a.crumbs; k.open && k.self && k.col == col && (k.tab != t || d == nil) {
		a.closeCrumbs()
	}
	ui.Row().Style(style.Height(crumbsH), style.Padding(0, 14), style.Gap(4), style.Align(style.Center), style.Background(p.editor), style.Overflow(style.Clip)).Children(func() {
		for i, part := range parts {
			last := i == len(parts)-1
			if last {
				icon, col := fileIcon(p, cmp.Or(t.path(), part.name))
				switch {
				case t.diff != nil && t.diff.commit != nil && t.diff.commit.pr != nil:
					icon, col = iconPullRequest, p.accent
				case t.diff != nil && t.diff.commit != nil:
					icon, col = iconCommit, p.accent
				case t.diff != nil:
					icon, col = iconDiff, p.changed
				}
				iconElement(icon, 13, col)
			}
			if part.dir != "" && t.diff == nil {
				// A folder: its files in a box below it.
				k := &a.crumbs
				on := k.open && k.tab == t && k.dir == part.dir
				b := ui.ButtonBase().Key("crumb:"+part.dir).Style(style.Height(crumbsH-6), style.Padding(0, 4), style.Margin(0, -4), style.Radius(4), style.Align(style.Center), style.NoShrink(true)).Label(locales.CrumbsFolderTip(part.name)).Group()
				b.Style(style.When(on, style.Of(style.Background(p.hover))), style.Hover(style.Background(p.hover)))
				b.Style(hoverFade)
				b.Children(func() {
					col := p.muted
					if on {
						col = p.text
					}
					ui.Text(part.name).Style(style.FontSize(12), style.SingleLine(true), style.TextColor(col), style.GroupHover(style.TextColor(p.text)))
				})
				b.OnClick(func() {
					a.openCrumbs(col, t, part.dir)
				})
				if on {
					a.crumbsBox(b)
				}
			} else if last && d != nil {
				// The file itself: its symbols below it, as go to symbol
				// lists them.
				k := &a.crumbs
				on := k.open && k.self && k.tab == t
				label := locales.CrumbsCurrentFileTip(part.name)
				b := ui.ButtonBase().Key("crumb-file").Style(style.Height(crumbsH-6), style.Padding(0, 5), style.Margin(0, -5, 0, 0), style.Radius(4), style.Align(style.Center), style.Shrink(1), style.MinWidth(24)).Label(label)
				b.Style(style.When(on, style.Of(style.Background(p.hover))), style.Hover(style.Background(p.hover)))
				b.Style(hoverFade)
				b.Children(func() {
					// A long name, as a commit's subject, ends in an ellipsis.
					ui.Text(part.name).Style(style.FontSize(12), style.SingleLine(true), style.TextColor(p.text), style.Shrink(1), style.MinWidth(24))
				})
				b.OnClick(func() {
					a.openFileSymbols(col, t)
				})
				if on {
					a.crumbsBox(b)
				}
			} else {
				t := ui.Text(part.name).Style(style.FontSize(12), style.SingleLine(true), style.TextColor(p.muted), style.NoShrink(true))
				if last {
					// A long name, as a commit's subject, ends in an ellipsis.
					t.Style(style.TextColor(p.text)).Style(style.Shrink(1)).Style(style.MinWidth(24))
				}
			}
			if !last || len(scope) > 0 {
				ui.Icon(iconChevronRight).Style(style.FontSize(11), style.TextColor(p.faint))
			}
		}
		a.headingCrumbsView(col, t, heads, chain)
		for i, line := range scope {
			label := scopeLabel(snap, line)
			b := ui.ButtonBase().Key(fmt.Sprintf("scope:%d", i)).Style(style.Height(crumbsH-6), style.Padding(0, 5), style.Radius(4), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Label(locales.GoToScope(label))
			b.Style(style.Hover(style.Background(p.hover)))
			b.Style(hoverFade)
			b.Children(func() {
				ui.Text(label).Style(style.FontSize(12), style.Font(a.font.family), style.SingleLine(true), style.TextColor(p.muted))
			})
			b.OnClick(func() {
				a.queueEdit(d, func(d *editor) { a.jumpToScope(d, line) })
			})
			if i < len(scope)-1 {
				ui.Icon(iconChevronRight).Style(style.FontSize(11), style.TextColor(p.faint))
			}
		}
		if d != nil && (canPreview(d.document) || a.settings.EditorAgentContext) {
			ui.Spacer()
			if a.settings.EditorAgentContext {
				a.reviewSendButton()
				if len(a.review.notes) > 0 {
					b := ui.ButtonBase().Key("agent-context-list").Style(style.Width(26), style.Height(crumbsH-6)).Style(style.Radius(4), style.Align(style.Center), style.Justify(style.Center)).Label(locales.AgentContextList()).Tooltip(locales.AgentContextList())
					b.Children(func() {
						ui.Icon(iconMore).Style(style.FontSize(14), style.TextColor(p.muted))
					})
					b.Menu(a.reviewMenu)
				}
			}
			switch {
			case isMarkdown(d.document):
				a.markdownModeButtons(t, d)
			case isJSONL(d.document):
				a.jsonlModeButtons(t, d)
			case canPreview(d.document):
				a.previewButton(t, d)
			}
		}
		if t.diff != nil {
			ui.Spacer()
			a.diffButtons(t)
		}
	})
}

// previewButton switches between a document's preview and source.
func (a *app) previewButton(t *colTab, d *editor) {
	p := a.pal
	label, icon := a.withKey(locales.ShowPreview(), "view.togglePreview"), iconImage
	if d.preview != nil {
		label, icon = a.withKey(locales.ShowSource(), "view.togglePreview"), iconFileCode
	}
	b := ui.ButtonBase().Key("preview").Style(style.Height(crumbsH-4), style.Padding(0, 6), style.Radius(4), style.NoShrink(true), style.Align(style.Center)).Label(label).Tooltip(label)
	b.Style(style.Hover(style.Background(p.hover)))
	b.Style(hoverFade)
	pressPose(b)
	// The icon turns into the other's, the preview's or the source's.
	b.Children(func() {
		ui.Icon(icon).Style(style.FontSize(13), style.TextColor(p.muted))
	})
	b.OnClick(func() {
		a.post(func() {
			a.setPreview(d, d.preview == nil)
			if col, i := a.locate(t); col != nil {
				a.activate(col, i, true)
			}
		})
	})
}

// markdownModeButtons choose how a Markdown document shows: its source,
// Live Preview or the Reading view, the one it shows marked.
func (a *app) markdownModeButtons(t *colTab, d *editor) {
	p := a.pal
	mode := markdownMode(d)
	modes := []struct {
		mode, label, cmd string
		icon             *ui.SVG
	}{
		{"", locales.MarkdownModeSource(), "view.toggleLivePreview", iconFileCode},
		{"live", locales.MarkdownModeLive(), "view.toggleLivePreview", iconPencil},
		{"reading", locales.MarkdownModeReading(), "view.togglePreview", iconFileText},
	}
	ui.Row().Key("markdown-modes").Style(style.Height(crumbsH-4), style.Padding(1), style.Gap(1), style.Radius(5), style.Background(p.hover.Alpha(0.5)), style.Align(style.Center), style.NoShrink(true)).Label(locales.MarkdownModes()).Children(func() {
		for _, m := range modes {
			label := a.withKey(m.label, m.cmd)
			on := m.mode == mode
			b := ui.ButtonBase().Key("mode:"+m.mode).Style(style.Height(crumbsH-6), style.Padding(0, 6), style.Radius(4), style.Align(style.Center)).Label(label).Tooltip(label).Selected(on)
			col := p.muted
			if on {
				// The mode shown is marked by color, not by weight, so the
				// buttons hold still.
				b.Style(style.Background(p.editor))
				col = p.text
			} else {
				b.Style(style.Hover(style.Background(p.hover)))
			}
			b.Style(hoverFade)
			pressPose(b)
			b.Children(func() {
				ui.Icon(m.icon).Style(style.FontSize(13), style.TextColor(col))
			})
			if !on {
				mode := m.mode
				b.OnClick(func() {
					a.post(func() {
						if col, i := a.locate(t); col != nil {
							a.activate(col, i, true)
						}
						a.setMarkdownMode(mode)
					})
				})
			}
		}
	})
}

// statusVisibility is which of the parts of the status bar that can go
// show.
type statusVisibility struct {
	branchLabel   bool
	gitSyncCounts bool
	prDetail      bool // the checks and the review after the number
	folder        bool
	terminal      bool
	lines         bool
	indent        bool
	encoding      bool
	eol           bool
	language      bool
}

// statusFit returns which parts of the status bar show in width: as the
// window narrows, the least needed go first, each only once the bar
// would not hold it. The position is measured at its widest, so that the
// parts stay as the caret moves.
func (a *app) statusFit(width float32) statusVisibility {
	measure := func(s string, icon bool) float32 {
		w, _ := measureText(s, style.Of(style.FontSize(11.5), style.FontFeatures("tnum")), 0)
		w += 2*6 + 2 // the item's padding, and the gap after it
		if icon {
			w += 12 + 5
		}
		return w
	}
	var v statusVisibility
	used := float32(2 * 6)
	type part struct {
		on *bool
		w  float32
	}
	// In the order they go.
	var parts []part
	add := func(on *bool, w float32) { parts = append(parts, part{on, w}) }
	if m := a.themeMascot(); m != nil {
		w, _ := m.size(1)
		used += w + 12 + 2
	}
	if busy := a.repository().git.label(); busy != "" {
		used += measure(busy, true)
	}
	if a.conn != nil {
		used += measure(remoteTargetLabel(a.conn), true) + 2
		if l := portsLabel(a.conn.Forwards()); l != "" {
			used += measure(l, true)
		}
	}
	if x := a.transferText(); x != "" {
		used += measure(x, true)
	}
	if k := len(a.review.notes); k > 0 {
		used += measure(fmt.Sprint(k), true)
	}
	if len(a.chord) > 0 {
		used += measure(locales.ChordWaiting(strings.Join(chordCaps(a.chord), " ")), true)
	}
	folder := func() {
		if a.root != "" {
			label := filepath.Base(a.root)
			if len(a.repositories.contexts) > 1 {
				label = a.repositoryLabel()
			}
			add(&v.folder, measure(label, true))
		}
	}
	t := a.activeTab()
	switch d := a.activeEditor(); {
	case a.activeViewer() != nil, t != nil && t.diff != nil, d == nil:
		folder()
	case t != nil && t.term != nil:
		folder()
		dir, size := t.term.term.Dir(), ""
		if cols, rows := t.term.term.Size(); cols > 0 {
			size = fmt.Sprintf("%d × %d", cols, rows)
		}
		if dir != "" || size != "" {
			add(&v.terminal, measure(shortenHome(dir), true)+measure(size, false))
		}
	default:
		snap := d.buf.Snapshot()
		n := snap.LineCount()
		used += measure(locales.StatusPos(n, 999), false)
		if a.prefs().Vim {
			// The mode's badge, and the keys typed after it.
			used += measure(d.vim.mode.String(), false) + 2*6
			if k := d.vim.pending(); k != "" {
				used += measure(k, false)
			}
			if a.vimRec != 0 {
				used += measure(locales.VimRecording(string(a.vimRec)), false) + 6 + 5
			}
			if m := a.vimMsg; m.text != "" && time.Since(m.at) < vimMessageFor {
				used += min(measure(m.text, false), 420) + 6
			}
		}
		if d.diskGone {
			used += measure(locales.DeletedOnDisk(), true)
		}
		eol := "LF"
		if d.crlf {
			eol = "CRLF"
		}
		add(&v.encoding, measure(d.encoding.label(), false))
		folder()
		add(&v.lines, measure(locales.LinesCount(n), false))
		add(&v.eol, measure(eol, false))
		add(&v.indent, measure(d.indent.String(), false))
		add(&v.language, measure(documentLanguageName(d.document), false))
	}
	if a.host.account() != "" {
		used += syncStatusW
	}
	if version := a.host.update(); version != "" {
		used += measure(version, true)
	}
	if pr := a.repository().currentPR(); pr != nil {
		// The number stays, as the branch's icon does.
		number := measure("#"+strconv.Itoa(pr.Number), false)
		used += number
		add(&v.prDetail, measure(prBadgeLabel(pr), false)-number+4*4)
	} else if _, ok := a.repository().headChecks(); ok {
		used += 2*6 + 11 // the icon of HEAD's checks
	}
	if repo := a.repository(); repo.gitSyncVisible() {
		used += 2*6 + 12 + 2 // the sync icon stays beside the branch
		if label := repo.gitSyncLabel(); label != "" {
			add(&v.gitSyncCounts, measure(label, false)-2*6-2+5)
		}
	}
	if a.branch() != "" {
		used += 2*6 + 12 + 2 // its icon, which stays
		add(&v.branchLabel, measure(a.branch(), false)-2*6-2+5)
	}
	for _, p := range parts {
		*p.on = true
		used += p.w
	}
	for _, p := range parts {
		if used <= width {
			break
		}
		*p.on = false
		used -= p.w
	}
	return v
}

// gitSyncStatus is separate from the branch menu so syncing needs one
// click. The icon remains when the bar is too narrow for the counts.
func (a *gitContext) gitSyncStatus(showCounts bool) {
	if !a.gitSyncVisible() {
		return
	}
	p, g := a.app.pal, a.git
	label, tip, icon := locales.GitSync(), locales.GitSyncTip(g.status.Upstream), iconRefresh
	if g.status.Upstream == "" {
		label, tip, icon = locales.ScmPublishBranch(), locales.ScmPublishBranch(), iconPush
	}
	if busy := g.label(); busy != "" {
		tip = busy
	}
	b := ui.ButtonBase().Key("status:git-sync").Style(style.Height(statusBarH-6), style.Padding(0, 6), style.Gap(5), style.Radius(4), style.Align(style.Center)).Label(label).Tooltip(tip).Disabled(!g.canMutate())
	b.Style(style.Hover(style.Background(p.hover)))
	b.Style(hoverFade)
	b.Children(func() {
		ui.Icon(icon).Style(style.FontSize(12), style.TextColor(p.statusFg))
		if counts := a.gitSyncLabel(); showCounts && counts != "" {
			ui.Text(counts).Style(style.FontSize(11.5), style.TextColor(p.statusFg), style.SingleLine(true))
		}
	})
	b.OnClick(func() {
		a.gitSync()
	})
}

// vimBadge shows vim mode's mode in the status bar, as a badge colored
// by it: plain in normal mode, the accent in insert mode, and the color
// of a change in visual mode; then the keys of a command typed so far.
func (a *app) vimBadge(v *vimState, text func(string) ui.Element) {
	p := a.pal
	bg, fg := p.text.Alpha(0.09), p.statusFg
	switch {
	case v.mode == vimInsert:
		bg, fg = p.fill, p.fillText
	case v.mode.visual():
		bg, fg = p.modified.Alpha(0.22), p.modifiedFg
	}
	row := ui.Row().Key("status:vim").Style(style.Height(statusBarH), style.Padding(0, 6), style.Gap(6), style.Align(style.Center))
	row.Children(func() {
		ui.Text(v.mode.String()).Style(style.FontSize(10.5), style.FontWeight(650), style.LetterSpacing(0.6), style.TextColor(fg), style.SingleLine(true), style.Padding(1, 6), style.Radius(4), style.Background(bg))
		if a.vimRec != 0 {
			// A register recording, as vim says: a red dot, and its name.
			ui.Row().Key("status:vim-rec").Style(style.Gap(5), style.Align(style.Center)).
				Children(func() {
					ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(p.dangerFg))
					ui.Text(locales.VimRecording(string(a.vimRec))).Style(style.FontSize(11.5), style.TextColor(p.dangerFg), style.SingleLine(true))
				})
		}
		if k := v.pending(); k != "" {
			text(k)
		}
		// What the last command said, as a search that went round, for a
		// moment; an error in the color of one.
		if m := a.vimMsg; m.text != "" && time.Since(m.at) < vimMessageFor {
			col := p.statusFg
			if m.err {
				col = p.dangerFg
			}
			ui.Text(m.text).Key("status:vim-msg").Style(style.FontSize(11.5), style.TextColor(col), style.SingleLine(true), style.MaxWidth(420))
		}
	})
}

func (a *app) statusBar() {
	c := ui.Current()
	bar := ui.Row().Style(style.Height(statusBarH), style.Padding(0, 6), style.Gap(2), style.Align(style.Center), style.BorderWidth(1, 0, 0, 0),
		style.Dynamic(func() style.Attr {
			tick()
			return style.Of(style.Background(a.pal.status), style.BorderColor(a.pal.hairline()))
		}))
	a.grained(bar)
	bar.Children(func() { live(func() { a.statusItems(c.Size().Get().Width) }) })
}

// statusItems are the parts of the status bar that show in width, made
// anew each frame.
func (a *app) statusItems(width float32) {
	p := a.pal
	repo := a.repository()
	visible := a.statusFit(width)
	func() {
		// Its digits are of one width, so that the caret's line and column,
		// changing with each key, do not shift the items after them.
		text := func(s string) ui.Element {
			return ui.Text(s).Style(style.FontSize(11.5), style.FontFeatures("tnum"), style.TextColor(p.statusFg), style.SingleLine(true))
		}
		// item is a part of the bar, a button when it does something.
		item := func(key, label, tip string, icon *ui.SVG, fn func()) {
			if fn == nil {
				// It does nothing, but tells what it is under the pointer, as
				// the plugins' items do.
				r := ui.Row().Key("status:"+key).Style(style.Height(statusBarH), style.Padding(0, 6), style.Gap(5), style.Align(style.Center))
				if tip != "" {
					r.Label(tip).Tooltip(tip)
				}
				r.Children(func() {
					if icon != nil {
						ui.Icon(icon).Style(style.FontSize(12), style.TextColor(p.statusFg))
					}
					text(label)
				})
				return
			}
			b := ui.ButtonBase().Key("status:"+key).Style(style.Height(statusBarH-6), style.Padding(0, 6), style.Gap(5), style.Radius(4), style.Align(style.Center)).Label(tip).Tooltip(tip)
			b.Style(style.Hover(style.Background(p.hover)))
			b.Style(hoverFade)
			b.Children(func() {
				if icon != nil {
					ui.Icon(icon).Style(style.FontSize(12), style.TextColor(p.statusFg))
				}
				text(label)
			})
			b.OnClick(func() {
				fn()
			})
		}
		// menuItem is a part of the bar that opens a menu.
		menuItem := func(show bool, key, label, tip string, build func(m *ui.Menu)) {
			if !show {
				return
			}
			b := ui.ButtonBase().Key("status:"+key).Style(style.Height(statusBarH-6), style.Padding(0, 6), style.Radius(4), style.Align(style.Center)).Label(tip).Tooltip(tip)
			b.Style(style.Hover(style.Background(p.hover)))
			b.Style(hoverFade)
			b.Children(func() { text(label) })
			b.Menu(build)
		}
		if m := a.themeMascot(); m != nil {
			a.statusMascot(m)
		} else {
			// None shows: a repaint of the frame before, which had one,
			// may have set it moving as the theme changed.
			a.mascot = mascotState{}
		}
		a.remoteStatus(text)
		a.portsStatus(text)
		if b := repo.branch(); b != "" {
			bb := ui.ButtonBase().Key("status:branch").Style(style.Height(statusBarH-6), style.Padding(0, 6), style.Gap(5), style.Radius(4), style.Align(style.Center)).Label(locales.BranchLabel(b)).Tooltip(locales.BranchStatusTip(b)).Disabled(!repo.git.canMutate())
			bb.Style(style.Hover(style.Background(p.hover)))
			bb.Style(hoverFade)
			bb.Children(func() {
				ui.Icon(iconBranch).Style(style.FontSize(12), style.TextColor(p.statusFg))
				if visible.branchLabel {
					// Switched to another, the name rolls to it.
					text(b)
				}
			})
			bb.OnClick(func() {
				repo.openBranchPicker()
			})
			repo.prBadge(true, !visible.prDetail)
			repo.headChecksBadge()
		}
		repo.gitSyncStatus(visible.gitSyncCounts)
		a.transferStatus(text)
		if busy := hcBusy(); busy != "" {
			ui.Row().Key("status:hc").Style(style.Height(statusBarH), style.Padding(0, 6), style.Gap(5), style.Align(style.Center)).Style(revealFade).Children(func() {
				ui.Spinner().Style(style.Width(11), style.Height(11))
				text(busy)
			})
		}
		if busy := repo.git.label(); busy != "" && a.settings.Theme == themeClaude {
			a.claudeSpinner(busy)
		} else if busy != "" {
			ui.Row().Key("status:busy").Style(style.Height(statusBarH), style.Padding(0, 6), style.Gap(5), style.Align(style.Center)).Children(func() {
				// In a theme with a character, it hops for it instead.
				if a.themeMascot() == nil {
					ui.Spinner().Style(style.Width(11), style.Height(11))
				}
				text(busy)
			})
		}
		if len(a.chord) > 0 {
			item("chord", locales.ChordWaiting(strings.Join(chordCaps(a.chord), " ")), "", iconKeyboard, nil)
		}
		if a.root != "" && visible.folder {
			if len(a.repositories.contexts) > 1 {
				a.repositoryButton(true)
			} else if a.conn != nil {
				item("folder", filepath.Base(hostPath(a.root)), "", iconFolder, nil)
			} else {
				item("folder", filepath.Base(a.root), revealFolderLabel(shortenHome(a.root)), iconFolder, func() { a.host.reveal(a.root) })
			}
		}
		a.reviewStatus(text)
		a.pluginStatusItems(false, item, text)
		ui.Spacer()
		a.pluginStatusItems(true, item, text)
		// Settings sync is last, at the right, whatever shows before it,
		// and a new version of Mayoi before it.
		defer a.syncStatus()
		if v := a.host.update(); v != "" {
			defer item("update", v, locales.UpdateAvailable(v), iconUpdate, a.host.installUpdate)
		}
		if v := a.activeViewer(); v != nil {
			a.viewerStatus(v, item, text)
			return
		}
		if t := a.activeTab(); t != nil && t.diff != nil {
			if s := t.diff.diffStatus(); s != "" {
				item("diff", s, "", iconDiff, nil)
			}
			return
		}
		if t := a.activeTab(); t != nil && t.term != nil {
			// A terminal: where its shell is, and its size in cells.
			term := t.term.term
			if dir := term.Dir(); dir != "" && visible.terminal {
				item("cwd", shortenHome(dir), "", iconTerminal, nil)
			}
			if cols, rows := term.Size(); cols > 0 && visible.terminal {
				item("size", fmt.Sprintf("%d × %d", cols, rows), "", nil, nil)
			}
			return
		}
		d := a.activeEditor()
		if d == nil {
			return
		}
		if d.diskGone {
			ui.Row().Style(style.Padding(0, 6), style.Gap(5), style.Align(style.Center)).Children(func() {
				ui.Icon(iconTrash).Style(style.FontSize(12), style.TextColor(p.danger))
				text(locales.DeletedOnDisk()).Style(style.TextColor(p.dangerFg))
			})
		}
		snap := d.buf.Snapshot()
		caret := min(d.caret, snap.Len())
		if a.prefs().Vim && d.vim.mode.visual() {
			caret = vimCursor(d, snap)
		}
		line := snap.LineAt(caret)
		s, _ := snap.LineRange(line)
		pos := locales.StatusPos(line+1, columns(snap.Slice(s, caret))+1)
		if len(d.cursors) > 0 {
			pos += locales.StatusSelections(len(d.cursors) + 1)
		} else if n := abs(d.sel[1] - d.sel[0]); n > 0 {
			pos += locales.StatusSelected(n)
		}
		if a.prefs().Vim {
			a.vimBadge(&d.vim, text)
		}
		item("pos", pos, a.withKey(locales.GoToLineLabel(), "go.line"), nil, func() { a.openQuick(":") })
		if visible.lines {
			item("lines", locales.LinesCount(snap.LineCount()), "", nil, nil)
		}
		menuItem(visible.indent, "indent", d.indent.String(), locales.Indentation(), func(m *ui.Menu) {
			m.Item(locales.CmdSelIndentTabs()).Checked(d.indent.tabs).OnClick(func() {
				d.indent.tabs = true
			})
			for _, n := range []int{2, 4, 8} {
				m.Item(locales.CmdSelIndentSpaces(n)).Checked(!d.indent.tabs && d.indent.size == n).OnClick(func() {
					d.indent = indentStyle{size: n}
				})
			}
			m.Separator()
			m.Item(locales.ConvertToTabs()).OnClick(func() {
				a.editActive(func(d *editor) { reindent(d, indentStyle{tabs: true, size: tabWidth()}) })()
			})
			m.Item(locales.ConvertToSpaces()).OnClick(func() {
				size := d.indent.size
				if d.indent.tabs {
					size = tabWidth()
				}
				a.editActive(func(d *editor) { reindent(d, indentStyle{size: size}) })()
			})
		})
		if visible.encoding {
			item("enc", d.encoding.label(), "", nil, nil)
		}
		eol := "LF"
		if d.crlf {
			eol = "CRLF"
		}
		menuItem(visible.eol, "eol", eol, locales.LineEndings(), func(m *ui.Menu) {
			for _, crlf := range []bool{false, true} {
				label := "LF"
				if crlf {
					label = "CRLF"
				}
				m.Item(label).Checked(d.crlf == crlf).OnClick(func() {
					d.crlf = crlf
				})
			}
		})
		if visible.language {
			item("lang", documentLanguageName(d.document), locales.CmdEditorChangeLanguage(), nil, a.openLanguagePicker)
		}
	}()
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// iconArt is the app icon's art, which tools/icongen places on the
// macOS icon grid.
//
//go:embed icon-art.png
var iconArt []byte

// iconFrame is the width of the art's own pixel tile border, which the
// icon crops, in pixels of the 1254 px art; as in tools/icongen.
const iconFrame = 52

// logo is Mayoi's mark: the app icon itself, its border cropped as on
// the Dock, decoded the first time the welcome page shows.
var logo = sync.OnceValue(func() *ui.Bitmap {
	art, err := png.Decode(bytes.NewReader(iconArt))
	if err != nil {
		panic(err)
	}
	return ui.NewBitmap(art.(interface {
		SubImage(image.Rectangle) image.Image
	}).SubImage(art.Bounds().Inset(iconFrame)))
})

// welcome shows while no file is open: what to start with, and the
// folders opened last. scroll is where it scrolls, the empty column's own.
func (a *app) welcome(scroll *ui.Element) {
	c := ui.Current()
	page := ui.ScrollView().Key("welcome").Ref(scroll).Style(style.Width(style.Fill), style.Height(style.Fill),
		style.Background(follow(func() style.Color { return a.pal.editor })))
	page.Draw(func(pt *ui.Painter, r ui.Rect) {
		if a.settings.Theme == themeMatrix {
			a.drawRain(pt, r, a.blurred || c.Preferences().ReduceMotion)
		}
	})
	redrawEachFrame(page)
	page.Children(func() {
		// Centered in the view, and scrolled when the window is too short.
		ui.Column().Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(40, 24, 64),
			style.MinHeight(follow(func() float32 { return page.Bounds().H }))).Children(func() { live(a.welcomeContent) })
	})
}

// welcomeContent is what the welcome page shows, made anew each frame.
func (a *app) welcomeContent() {
	p := a.pal
	func() {
		{
			content := ui.Column().Style(style.Width(380), style.MaxWidth(style.Percent(100)), style.Gap(32))
			if a.settings.Theme == themeMatrix {
				// Over the rain, which would run through the words.
				content.Style(style.Width(380+2*24)).Style(style.Padding(24)).Style(style.Radius(12)).Style(style.Background(p.editor.Alpha(0.88))).Style(style.BorderWidth(1), style.BorderColor(p.border))
			}
			content.Children(func() {
				// Inset as the rows below, so the logo lines up with their icons.
				riseIn(ui.Row().Key("welcome:head").Style(style.Padding(0, 10), style.Gap(16), style.Align(style.Center)), 0).Children(func() {
					if m := a.themeMascot(); m != nil {
						a.welcomeMascot(m)
					} else {
						// Clipped to the icon's squircle: 185 of its 824 DIPs.
						ui.Column().Style(style.Width(52), style.Height(52)).Style(style.Radius(52.0*185/824), style.Overflow(style.Clip)).Children(func() {
							ui.Image(logo()).Style(style.Width(52), style.Height(52))
						})
					}
					ui.Column().Style(style.Gap(3)).Children(func() {
						ui.Text("Mayoi").Style(style.FontSize(26), style.FontWeight(600), style.LetterSpacing(-0.3), style.TextColor(p.text))
						ui.Text(locales.WelcomeTagline()).Style(style.FontSize(13), style.TextColor(p.muted))
					})
				})
				if v := a.host.update(); v != "" {
					a.welcomeSection(locales.WelcomeUpdate(), 30*time.Millisecond, func() {
						a.welcomeAction(iconUpdate, locales.UpdateAvailable(v), "", a.host.installUpdate)
					})
				}
				a.welcomeSection(locales.WelcomeStart(), 60*time.Millisecond, func() {
					if a.root == "" {
						a.welcomeAction(iconFolderOpen, locales.CmdFileOpenFolder(), a.keyHint("file.openFolder"), a.chooseFolder)
						if remoteSupported {
							a.welcomeAction(iconServer, locales.CmdRemoteConnect(), a.keyHint("remote.connect"), a.openRemotePicker)
						}
						if wslAvailable() {
							a.welcomeAction(iconTerminal, locales.CmdWSLOpenFolder(), "", a.openWSLPicker)
						}
					} else {
						a.welcomeAction(iconFileSearch, locales.CmdGoQuickOpen(), a.keyHint("go.quickOpen"), func() { a.openQuick("") })
						a.welcomeAction(iconSearch, locales.CmdEditFindInFiles(), a.keyHint("edit.findInFiles"), func() { a.showSearch(false) })
					}
					a.welcomeAction(iconCommand, locales.CmdGoCommands(), a.keyHint("go.commands"), func() { a.openQuick(">") })
					a.welcomeAction(iconFilePlus, locales.CmdFileNew(), a.keyHint("file.new"), a.newFile)
					a.welcomeAction(iconTerminal, locales.CmdViewTerminal(), a.keyHint("view.terminal"), a.togglePanel)
					a.welcomeAction(iconSidebar, locales.CmdViewSidebar(), a.keyHint("view.sidebar"), a.toggleSidebar)
					a.welcomeAction(iconSparkles, locales.CmdViewSelectTheme(), a.keyHint("view.selectTheme"), a.openThemePicker)
					if a.host.account() == "" && a.settings.Path() != "" {
						a.welcomeAction(iconCloud, locales.CmdAccountSignIn(), "", func() { a.host.signIn() })
					}
				})
				var recent []string
				if a.root == "" {
					recent = a.settings.RecentExcept("")
				}
				if len(recent) > 0 {
					a.welcomeSection(locales.WelcomeRecent(), 120*time.Millisecond, func() {
						for _, dir := range recent[:min(6, len(recent))] {
							r := ui.ButtonBase().Key("recent:"+dir).Style(style.Width(style.Fill), style.Height(welcomeRowH), style.Padding(0, 10), style.Radius(6), style.Gap(10), style.Justify(style.Start), style.Align(style.Center)).Label(locales.RecentOpenLabel(dir)).Tooltip(shortenHome(dir))
							r.Style(style.Hover(style.Background(p.hover)))
							r.Style(hoverFade)
							r.Children(func() {
								icon := iconFolder
								if remote.Is(dir) {
									icon = iconServer
								}
								ui.Icon(icon).Style(style.FontSize(15), style.TextColor(p.accent))
								ui.Text(filepath.Base(dir)).Style(style.FontSize(13), style.TextColor(p.text), style.SingleLine(true), style.NoShrink(true))
								ui.Text(shortenHome(filepath.Dir(dir))).Style(style.FontSize(12), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1))
							})
							// With Cmd, in a window of its own.
							r.OnShortcut(ui.Cmd, ui.KeyEnter, func() { a.host.newWindow(dir) })
							r.OnClick(func() {
								if ui.Current().Modifiers()&ui.Cmd != 0 {
									a.host.newWindow(dir)
								} else {
									a.switchFolder(dir)
								}
							})
						}
						// The rest, in Open Recent's picker.
						if len(recent) > 6 {
							a.welcomeAction(iconMore, locales.MenuOpenRecentMore(), a.keyHint("file.openRecent"), a.openRecentPicker)
						}
					})
				}
				a.welcomeStar()
			})
		}
	}()
}

// repoURL is Mayoi's repository on GitHub.
const repoURL = "https://github.com/sorrycc/Mayoi"

// welcomeStar is the link at the foot of the welcome page that opens
// Mayoi's repository, to star it: quieter than the rows above it.
func (a *app) welcomeStar() {
	p := a.pal
	r := ui.ButtonBase().Key("welcome:star").Style(style.AlignSelf(style.Start), style.Height(24), style.Padding(0, 10), style.Radius(6), style.Gap(6), style.Align(style.Center)).Label(locales.WelcomeStar()).Tooltip(repoURL).Group()
	look := style.Of(style.TextColor(p.faint), style.GroupHover(style.TextColor(p.accent)), hoverFade)
	riseIn(r, 150*time.Millisecond).Children(func() {
		ui.Icon(iconStar).Style(style.FontSize(13), look)
		ui.Text(locales.WelcomeStar()).Style(style.FontSize(12), look, style.SingleLine(true))
	})
	r.OnClick(func() {
		a.services.OpenURL(repoURL)
	})
}

// welcomeRowH is the height of every row of the welcome page, with keys
// or without, so that they keep one rhythm.
const welcomeRowH = 30

// welcomeSection is a titled group of the welcome page.
// It rises in after delay as the page shows.
func (a *app) welcomeSection(title string, delay time.Duration, rows func()) {
	p := a.pal
	riseIn(ui.Column().Key("welcome:"+title).Style(style.Gap(2)), delay).Children(func() {
		// As the sidebar titles its views.
		ui.Text(strings.ToUpper(title)).Style(style.FontSize(11), style.FontWeight(600), style.LetterSpacing(0.7), style.TextColor(p.muted), style.Padding(0, 10, 6))
		rows()
	})
}

// welcomeAction is a row of the welcome page that runs a command: its
// icon, its name and its keys.
func (a *app) welcomeAction(icon *ui.SVG, label, keys string, fn func()) {
	p := a.pal
	r := ui.ButtonBase().Key("action:"+label).Style(style.Width(style.Fill), style.Height(welcomeRowH), style.Padding(0, 10), style.Radius(6), style.Gap(10), style.Justify(style.Start), style.Align(style.Center)).Label(label).Group()
	r.Style(style.Hover(style.Background(p.hover)), hoverFade)
	r.Children(func() {
		ui.Icon(icon).Style(style.FontSize(15), style.TextColor(p.muted), style.GroupHover(style.TextColor(p.accent)), hoverFade)
		ui.Text(label).Style(style.FontSize(13), style.TextColor(p.text), style.Grow(1), style.SingleLine(true))
		a.keycaps(keys)
	})
	r.OnClick(func() {
		fn()
	})
}

// keycaps shows keys as the caps of a keyboard.
func (a *app) keycaps(keys string) { a.caps(splitCaps(keys)) }

// splitCaps splits keys as keyText writes them into their caps: those of
// "Ctrl+Shift+P" at the pluses, those of "⇧⌘P" a symbol each, with a
// named key, as "esc" or "F3", one cap, and the strokes of a chord apart
// by spaces one after the other.
func splitCaps(keys string) []string {
	var caps []string
	for _, stroke := range strings.Fields(keys) {
		if len(stroke) > 1 && strings.Contains(stroke, "+") {
			// The key may be "+" itself, after the modifiers.
			plus := strings.HasSuffix(stroke, "++")
			for _, k := range strings.Split(strings.TrimSuffix(stroke, "++"), "+") {
				if k != "" {
					caps = append(caps, k)
				}
			}
			if plus {
				caps = append(caps, "+")
			}
			continue
		}
		word := ""
		for _, r := range stroke {
			if r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
				word += string(r)
				continue
			}
			if word != "" {
				caps, word = append(caps, word), ""
			}
			caps = append(caps, string(r))
		}
		if word != "" {
			caps = append(caps, word)
		}
	}
	return caps
}

// caps shows keys as the caps of a keyboard.
func (a *app) caps(caps []string) {
	p := a.pal
	ui.Row().Style(style.Gap(3), style.NoShrink(true)).Children(func() {
		for _, k := range caps {
			ui.Text(k).Style(style.FontSize(11), style.TextColor(p.muted), style.TextAlign(style.Center), style.MinWidth(18), style.Height(18), style.Radius(4), style.Background(p.hover), style.BorderWidth(1), style.BorderColor(p.border), style.Padding(1, 4, 0))
		}
	})
}

func (a *app) toggleSidebar() {
	a.window.SidebarClosed = !a.window.SidebarClosed
	a.settings.Changed()
}

// toggleSidebarRight moves the sidebar to the other side of the editors.
func (a *app) toggleSidebarRight() {
	a.settings.SidebarRight = !a.settings.SidebarRight
	a.settings.Changed()
}

// togglePanel shows or hides the terminal panel, starting a terminal the
// first time it shows.
func (a *app) togglePanel() {
	w := a.window
	if w.PanelOpen && a.focus != paneTerminal && a.panelTerm != nil {
		// Shown but not focused: focus it, as VS Code does.
		a.focusTerminal()
		return
	}
	w.PanelOpen = !w.PanelOpen
	if w.PanelOpen {
		if a.panelTerm == nil {
			a.newTerminal()
		}
		a.focusTerminal()
	} else {
		a.focusColumn()
	}
	a.settings.Changed()
}

// toggleTerminalLocation has new terminals open in the panel, or in the
// editor area again.
func (a *app) toggleTerminalLocation() {
	if a.settings.TerminalLocation == "" {
		a.settings.TerminalLocation = "editor"
	} else {
		a.settings.TerminalLocation = ""
	}
	a.settings.Changed()
}

// setPanelPosition moves the terminal panel to a side of the window, or
// back below the editors for "", and shows it when it was hidden.
func (a *app) setPanelPosition(pos string) {
	a.settings.PanelPosition = pos
	a.settings.Changed()
	if !a.window.PanelOpen {
		a.togglePanel()
	}
}

func shortenHome(p string) string {
	if remote.Is(p) {
		return remote.Display(p)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return shortenIn(p, home)
	}
	return p
}

// shortenIn is p with ~ for the home folder home when p is in it, or is
// it: of a folder, not of a name home only begins, and on Windows
// whatever the case of its letters, as C: and c: are one disk.
func shortenIn(p, home string) string {
	same := func(a, b string) bool { return a == b || hostOS == "windows" && strings.EqualFold(a, b) }
	home = strings.TrimSuffix(home, string(filepath.Separator))
	if home == "" || len(p) < len(home) || !same(p[:len(home)], home) {
		return p
	}
	if rest := p[len(home):]; rest == "" || strings.HasPrefix(rest, string(filepath.Separator)) {
		return "~" + rest
	}
	return p
}

func clamp(v, lo, hi float32) float32 { return max(lo, min(v, hi)) }
