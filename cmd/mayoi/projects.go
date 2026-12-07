package main

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"

	"mayoi/internal/bg"
	"mayoi/internal/remote"
	"mayoi/internal/settings"
	"mayoi/internal/vfs"
	"mayoi/locales"
)

// railW is the width of the rail of project tabs.
const railW = 48

// frame is a native window of the app. It shows one project, or with
// project tabs several, one at a time, which the rail on its left
// chooses among.
type frame struct {
	m   *mayoi
	win *mygo.Window
	// tabs are the window's projects in the rail's order, and active the
	// one it shows.
	tabs   []*desktop
	active *desktop
	// ctx is the window's, which the projects it does not show use, once
	// it has drawn.
	ctx *ui.Context
	// life is how far the window is along closing: closing once the
	// changes of its projects are settled, or once they moved to another.
	life lifecycle
	// shown is the project the window built last, and switched tells it
	// was another the frame before; root is the element of the one it
	// shows.
	shown    *desktop
	switched bool
	root     ui.Element
	// hoverOn is the project whose square a tab of another has been
	// dragged over since hoverSince, which shows once it rests there for
	// railHoverSwitch; hoverWake is set while a frame is asked for then.
	hoverOn    *desktop
	hoverSince time.Time
	hoverWake  bool
	// railFiles tells that files from another app are over the rail
	// around its squares, which would open them in the project shown.
	railFiles bool
}

// newFrame opens a window that shows h.
func (m *mayoi) newFrame(h *desktop) *frame {
	f := &frame{m: m}
	st := h.a.window
	key := "main"
	switch {
	case m.s.ProjectTabs:
		key = "projects"
	case st.ID > 0:
		key = fmt.Sprintf("main-%d", st.ID)
	}
	opts := mygo.WindowOptions{
		Title: "Mayoi", Width: 1280, Height: 820, MinWidth: 640, MinHeight: 420,
		StateKey:             key,
		TitleBarStyle:        mygo.TitleBarHidden,
		TitleBarHeight:       titleBarH,
		TrafficLightPosition: &mygo.Point{X: 14, Y: 13},
		BackgroundColor:      "#131317",
		Content:              ui.View(f.view),
	}
	if len(m.wins) > 0 && m.wins[0].f != nil {
		// Below and right of the window in front, unless the frame of
		// st's window is remembered.
		opts.X, opts.Y = m.wins[0].f.win.Position()
		opts.X, opts.Y = opts.X+28, opts.Y+28
	}
	win := mygo.NewWindow(opts)
	f.win = win
	m.frames = append(m.frames, f)
	f.add(h)
	f.active = h

	// Closing the window saves the files that save themselves, and with
	// other unsaved changes asks about each first.
	win.OnClose(func(e *mygo.CloseEvent) {
		if !f.beforeClose() {
			e.PreventDefault()
		}
	})
	// Back from another app, which may have committed.
	win.OnFocus(func() {
		h := f.active
		if h == nil {
			return
		}
		m.front(h)
		a := h.a
		a.post(func() { a.blurred = false })
		a.post(a.gitChanged)
		a.post(a.wake)
		// The File menu's recent folders leave out this one's.
		m.refreshMenu()
	})
	win.OnBlur(func() {
		if h := f.active; h != nil {
			a := h.a
			a.post(func() { a.blurred = true })
			a.post(a.autoSaveAll)
		}
	})
	// Files dropped where nothing takes them, as on the explorer, open in
	// the file column, avoiding a locked terminal column.
	win.OnFileDrop(func(e *mygo.FileDropEvent) {
		h := f.active
		if h == nil {
			return
		}
		paths, a := e.Paths, h.a
		a.post(func() {
			col := a.fileColumn()
			a.dropFiles(paths, col, col.active+1)
		})
	})
	// The last window to close quits the app, and stays in the settings
	// to open again, as do those the quitting closes. The others keep
	// their folders' sessions.
	win.OnClosed(func() {
		m.frames = slices.DeleteFunc(m.frames, func(o *frame) bool { return o == f })
		// A window whose projects moved to another has none left here.
		for _, h := range f.tabs {
			h.a.keepSession()
			h.a.closeTerminals()
			h.a.shutdown()
			m.wins = slices.DeleteFunc(m.wins, func(w *desktop) bool { return w == h })
		}
		for _, h := range f.tabs {
			releaseServers(h.a.root)
		}
		if m.life != lifeClosing && len(m.wins) > 0 {
			for _, h := range f.tabs {
				m.s.Forget(h.a.window)
			}
		}
		if len(m.wins) == 0 {
			m.s.Flush()
			// The settings window goes with the last, which quits the app.
			m.closePrefs()
		}
	})
	return f
}

// beforeClose tells whether the window may close now. With changes of
// its projects to ask about, it asks first, then closes again. Asked
// again meanwhile, or while the app settles its changes to quit, it
// brings the question shown to the front.
func (f *frame) beforeClose() bool {
	m := f.m
	switch {
	case f.life == lifeClosing || m.life == lifeClosing:
		return true
	case m.settling():
		m.frontAsking()
		return false
	case !slices.ContainsFunc(f.tabs, func(d *desktop) bool { return d.a.anyDirty() }):
		f.life = lifeClosing
		return true
	}
	f.life = lifeSettling
	m.settle(slices.Clone(f.tabs), false, func() {
		f.life = lifeClosing
		f.win.Close()
	}, func() { f.life = lifeOpen })
	return false
}

// view builds the project the window shows, made anew as the window
// shows another. Those it does not show run what was posted to them, as a
// terminal's new title, before each frame, and are built anew as they show
// again.
func (f *frame) view() {
	c := ui.Current()
	f.ctx = c
	addFrameCtx(c)
	ui.AfterInput(requestFrame)
	onFrame(f, f.beforeFrame, f.afterFrame)
	ui.OnCleanup(func() {
		dropFrameCtx(c)
		offFrame(f)
	})
	f.beforeFrame()
	liveOn(func() *desktop { return f.active }, func(h *desktop) {
		if h == nil {
			return
		}
		// Each project's elements are its own, as its tabs are numbered as
		// another's are.
		a := h.a
		root := ui.Column().Key(fmt.Sprintf("project-%d", a.window.ID)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
		f.root = root
		root.Children(func() { a.view() })
	})
}

// beforeFrame parks the project shown before as another shows, and runs
// what was posted to those the window does not show.
func (f *frame) beforeFrame() {
	// The project shown before goes out of sight now, rather than as
	// another was chosen: the rest of its frame built it still.
	f.switched = f.shown != f.active
	if old := f.shown; f.switched {
		if old != nil && slices.Contains(f.tabs, old) {
			old.a.park()
		}
		f.shown = f.active
	}
	for _, h := range slices.Clone(f.tabs) {
		if h != f.active && h.a.started {
			h.a.setServices(f.ctx)
			h.a.drain()
		}
	}
	h := f.active
	if h == nil {
		return
	}
	a := h.a
	a.dragSeen = false
	// What another project changed of the sidebar shows here, and what
	// this one changes, there.
	f.m.shareSidebar(a)
}

// afterFrame takes back the tab carried in from another project once
// the drag has left, as nothing here sees it any more.
func (f *frame) afterFrame() {
	h := f.active
	if h == nil {
		return
	}
	a := h.a
	f.m.shareSidebar(a)
	// A tab carried in from another project shows where it would drop
	// until the drag ends: from the frame after it shows, the first to
	// have its elements under the pointer.
	_, over := a.dragOver(f.root, fmt.Sprintf("project-%p", a))
	if a.carried != nil && !over && !a.dragSeen && !f.switched {
		a.carried = nil
		a.invalidate()
	}
}

// add puts h at the end of the rail, without showing it.
func (f *frame) add(h *desktop) {
	h.f = f
	f.tabs = append(f.tabs, h)
	h.a.rail = func() { f.railView(h.a) }
	if f.ctx != nil {
		h.a.setServices(f.ctx)
	}
	f.keepRail()
}

// keepRail keeps the order of the rail in the settings.
func (f *frame) keepRail() {
	if !f.m.s.ProjectTabs {
		return
	}
	ws := make([]*settings.Window, len(f.tabs))
	for i, h := range f.tabs {
		ws[i] = h.a.window
	}
	f.m.s.SetRail(ws)
}

// activate shows h in the window, in place of the project it showed,
// which saves the files that save themselves.
func (f *frame) activate(h *desktop) {
	if f.active == h || h.f != f {
		return
	}
	if old := f.active; old != nil {
		old.a.autoSaveAll()
		old.a.blurred = true
		// Its frames stop: its tree learns it is idle from here.
		if old.a.tree != nil {
			old.a.tree.SetIdle(true)
		}
	}
	f.active = h
	a := h.a
	a.blurred = false
	// Its files may have changed meanwhile, and the keyboard goes back to
	// its column.
	a.post(a.gitChanged)
	a.post(a.focusColumn)
	f.m.front(h)
	if f.win != nil { // a tester's has none
		title := a.title
		if title == "" {
			title = "Mayoi"
		}
		f.win.SetTitle(title)
		requestFrame()
	}
	f.m.refreshMenu()
}

// show brings the window to the front.
func (f *frame) show() {
	if f.win == nil {
		// A tester's, which has no window.
		return
	}
	if f.win.IsMinimized() {
		f.win.Restore()
	}
	f.win.Focus()
}

// front makes h the project focused last.
func (m *mayoi) front(h *desktop) {
	if i := slices.Index(m.wins, h); i > 0 {
		m.wins = slices.Insert(slices.Delete(m.wins, i, i+1), 0, h)
	}
	m.s.Focused(h.a.window)
}

// stepProject shows the project by steps along the rail, around its ends.
func (h *desktop) stepProject(by int) {
	f := h.f
	if n := len(f.tabs); n > 1 {
		i := slices.Index(f.tabs, f.active)
		f.activate(f.tabs[((i+by)%n+n)%n])
	}
}

// showProject shows the project at i of the rail, the last for -1.
func (h *desktop) showProject(i int) {
	f := h.f
	if i < 0 {
		i = len(f.tabs) - 1
	}
	if i >= 0 && i < len(f.tabs) {
		f.activate(f.tabs[i])
	}
}

// closeProject closes the project, once its changes are settled, or the
// window when it is the window's only one.
func (h *desktop) closeProject() { h.closeProjectThen(nil) }

// closeProjectThen closes the project as closeProject does, then runs
// done, unless its changes were kept open.
func (h *desktop) closeProjectThen(done func()) {
	m, f, a := h.m, h.f, h.a
	if len(f.tabs) < 2 {
		f.win.Close()
		return
	}
	drop := func() {
		m.dropProject(h)
		if done != nil {
			done()
		}
	}
	if !a.started {
		drop()
		return
	}
	h.do(func() {
		if a.autoSaveAll(); !a.anyDirty() {
			drop()
			return
		}
		h.show()
		a.closeKeeping(drop, nil)
	})
}

func (h *desktop) projectTabsChanged() { h.m.projectTabsChanged() }

func (h *desktop) otherProjects() []*app {
	var out []*app
	for _, d := range h.f.tabs {
		if d != h {
			out = append(out, d.a)
		}
	}
	return out
}

func (h *desktop) railProjects() []*app {
	out := make([]*app, len(h.f.tabs))
	for i, d := range h.f.tabs {
		out[i] = d.a
	}
	return out
}

func (h *desktop) projectOf(t *colTab) *app {
	if d := h.f.owner(t); d != nil && d != h {
		return d.a
	}
	return nil
}

func (h *desktop) carryTab(t *colTab, to *app, copy bool) {
	for _, d := range h.f.tabs {
		if d.a == to {
			h.f.carryTab(t, d, copy)
		}
	}
}

func (h *desktop) everyProject() []*app {
	out := make([]*app, len(h.m.wins))
	for i, d := range h.m.wins {
		out[i] = d.a
	}
	return out
}

func (h *desktop) showApp(to *app) {
	for _, d := range h.m.wins {
		if d.a == to {
			d.show()
			return
		}
	}
}

// owner is the project of the window that has the tab t, nil for none.
func (f *frame) owner(t *colTab) *desktop {
	for _, d := range f.tabs {
		if col, _ := d.a.locate(t); col != nil {
			return d
		}
	}
	return nil
}

// carryTab shows the project to and opens the file of t there, after
// the tab it shows, moving t from its own project, or copying it.
func (f *frame) carryTab(t *colTab, to *desktop, copy bool) {
	from := f.owner(t)
	if from == nil || !carriable(t) {
		return
	}
	f.activate(to)
	if from == to {
		return
	}
	// Once it has started, which a project not shown yet does as it is
	// built.
	a := to.a
	a.post(func() {
		col := a.fileColumn()
		a.takeTab(from.a, t, col, col.active+1, copy)
	})
}

// railHoverSwitch is how long a tab dragged over the square of another
// project rests there before that project shows, to drop the tab in it.
const railHoverSwitch = 500 * time.Millisecond

// hoverTab shows the project h once a tab t of another has been dragged
// over its square for railHoverSwitch. a is the project shown.
func (f *frame) hoverTab(a *app, h *desktop, t *colTab) {
	now := time.Now()
	if f.hoverOn != h {
		f.hoverOn, f.hoverSince = h, now
	}
	if wait := railHoverSwitch - now.Sub(f.hoverSince); wait > 0 {
		if !f.hoverWake {
			f.hoverWake = true
			time.AfterFunc(wait, func() {
				a.post(func() { f.hoverWake = false })
				a.invalidate()
			})
		}
		return
	}
	f.hoverOn = nil
	h.a.carried = t
	a.post(func() { f.activate(h) })
}

// dropProject takes h off its window's rail, keeping its session for
// the next time its folder opens, and shows its neighbor.
func (m *mayoi) dropProject(h *desktop) {
	f, a := h.f, h.a
	i := slices.Index(f.tabs, h)
	if i < 0 {
		return
	}
	a.keepSession()
	a.closeTerminals()
	a.shutdown()
	a.resetSearch()
	m.wins = slices.DeleteFunc(m.wins, func(w *desktop) bool { return w == h })
	releaseServers(a.root)
	m.s.Forget(a.window)
	f.tabs = slices.Delete(f.tabs, i, i+1)
	if f.active == h {
		f.active = nil
		f.activate(f.tabs[min(i, len(f.tabs)-1)])
	}
	f.keepRail()
	requestFrame()
}

// projectTabsChanged gathers the windows into the one in front, as project
// tabs, or parts the projects of each window into a window each, as the
// settings now have it.
func (m *mayoi) projectTabsChanged() {
	if len(m.wins) == 0 || m.wins[0].f == nil {
		return
	}
	front := m.wins[0]
	if m.s.ProjectTabs {
		into := front.f
		// The others after the one in front, the one focused last first.
		for _, h := range slices.Clone(m.wins) {
			from := h.f
			if from == into {
				continue
			}
			from.tabs = slices.DeleteFunc(from.tabs, func(d *desktop) bool { return d == h })
			if from.active == h {
				from.active = nil
			}
			h.a.park()
			into.add(h)
			if len(from.tabs) == 0 {
				from.life = lifeClosing
				from.win.Close()
			}
		}
		into.keepRail()
		into.win.Invalidate()
	} else {
		for _, f := range slices.Clone(m.frames) {
			for _, h := range slices.Clone(f.tabs) {
				if h == f.active {
					continue
				}
				f.tabs = slices.DeleteFunc(f.tabs, func(d *desktop) bool { return d == h })
				h.a.park()
				m.newFrame(h)
			}
			requestFrame()
		}
		// Once the new windows have come forward.
		front.do(front.show)
	}
	m.refreshMenu()
}

// railView is the rail of project tabs, left of the sidebar: a square of
// each project's logo or initials, the one shown marked, and after them a
// button that opens another folder. It shows with Project Tabs on, a
// window of one project too. a is the project it is built in, which the
// frame goes on building as a click shows another. A square is dragged
// along the rail to reorder it, a folder dropped on the rail opens as a
// project, files dropped on a square open in its project, and on the
// rail around them in the one shown, and a picture dragged from the
// sidebar onto a square shows in it.
func (f *frame) railView(a *app) {
	live(func() { f.railNow(a) })
}

// railNow is the rail as the frame shows it.
func (f *frame) railNow(a *app) {
	if !f.m.s.ProjectTabs {
		return
	}
	p := a.pal
	rail := ui.Column().Key("rail").Style(mygostyle.Width(railW), mygostyle.NoShrink(true), mygostyle.Background(railGround(p)), mygostyle.BorderColor(p.seam()), mygostyle.BorderWidth(0, 1, 0, 0))
	// Past the last square: at the end.
	f.railDrop(rail, a, nil)
	key := fmt.Sprintf("rail-%p", f)
	_, atEnd := dragOverAt[railDrag](rail, key)
	folders := filesOver(rail, key+"-files")
	f.railFiles = folders
	tabs := slices.Clone(f.tabs)
	names := make([]string, len(tabs))
	for i, h := range tabs {
		names[i], _ = railName(h.a.folder())
	}
	labels := railLabels(names)
	rail.Children(func() {
		ui.ScrollView().Style(mygostyle.Grow(1), mygostyle.MinHeight(0)).Children(func() {
			ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(8, 0, 10, 0), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
				for i, h := range tabs {
					f.railTab(a, h, i, labels[i])
				}
				if atEnd {
					ui.Box().Style(mygostyle.Width(24), mygostyle.Height(2)).Style(mygostyle.Radius(1), mygostyle.Background(p.accent))
				}
				ui.Box().Style(mygostyle.Width(20), mygostyle.Height(1)).Style(mygostyle.Margin(4, 0, 2, 0), mygostyle.Background(p.border))
				f.railAdd(a, folders)
			})
		})
	})
}

// railGround is the rail's background: a shade off the sidebar's, as an
// activity bar is.
func railGround(p *palette) mygostyle.Color {
	if p.dark {
		return mix(p.chrome, mygostyle.RGBA(0, 0, 0, 1), 0.18)
	}
	return mix(p.chrome, p.border, 0.22)
}

// railDrag is a project's square dragged along the rail.
type railDrag struct{ h *desktop }

// railTake is what a square takes: another square, or a picture dragged
// from the sidebar. An element takes one type of value, the one it asked
// for last, so a square asks for both as one.
type railTake interface{ railTake() }

func (railDrag) railTake() {}
func (dragItem) railTake() {}

// railDrop moves the square dropped on e before the project before, at
// the end for nil, and opens what is dropped there from another app: in
// the project of before, or the one shown for nil. A picture dragged
// from the sidebar onto the square of before shows in it.
func (f *frame) railDrop(e ui.Element, a *app, before *desktop) {
	if before == nil {
		e.OnDrop(func(it railDrag, _ ui.Point) {
			a.post(func() { f.move(it.h, nil) })
		})
	} else {
		dir := before.a.folder()
		e.OnDrop(func(it railTake, _ ui.Point) {
			switch it := it.(type) {
			case railDrag:
				a.post(func() { f.move(it.h, before) })
			case dragItem:
				switch {
				case carriable(it.tab):
					h, copy := before, a.copyDrop
					a.post(func() { f.carryTab(it.tab, h, copy) })
				case it.file != nil && isIconFile(it.file.path):
					a.post(func() { f.setProjectIcon(a, dir, it.file.path) })
				}
			}
		})
	}
	e.OnFileDrop(func(paths []string) {
		a.post(func() { f.dropOnRail(a, before, paths) })
	})
}

// dropOnRail opens files dropped from another app on the rail: in the
// project of to, which shows, or in the project shown for nil, as a
// project closed since they were dropped is. Folders open as projects of
// their own, and alone switch to none. a is the project shown.
func (f *frame) dropOnRail(a *app, to *desktop, paths []string) {
	folders, files := splitPaths(paths)
	if len(folders) > 0 {
		a.host.openFolders(folders)
	}
	if len(files) == 0 {
		return
	}
	if to == nil || to.f != f || !slices.Contains(f.tabs, to) {
		to = f.active
	}
	if to == nil {
		return
	}
	f.activate(to)
	// Once it has started, which a project not shown yet does as it is
	// built.
	b := to.a
	b.post(func() {
		col := b.fileColumn()
		b.dropFiles(files, col, col.active+1)
	})
}

// canSetIcon reports whether the project of dir may show a picture of
// its own: it has a folder, and there are settings to keep it in.
func (f *frame) canSetIcon(dir string) bool {
	return dir != "" && f.m.icons != ""
}

// setProjectIcon shows the picture of path in the square of the project
// of dir in place of its logo and label, once copied beside the settings
// in the background. a is the project shown, which tells a picture that
// does not decode.
func (f *frame) setProjectIcon(a *app, dir, path string) {
	if !f.canSetIcon(dir) {
		return
	}
	icons := f.m.icons
	name, _ := railName(dir)
	bg.Go(func() {
		icon, err := importProjectIcon(icons, path)
		a.post(func() {
			if err != nil {
				a.fail("%s", locales.FailIcon(name, err.Error()))
				return
			}
			f.setTabStyle(dir, func(st *settings.TabStyle) { st.Icon, st.Label = icon, "" })
		})
	})
}

// move puts h before the project before on the rail, at its end for nil.
func (f *frame) move(h, before *desktop) {
	if h == before || !slices.Contains(f.tabs, h) {
		return
	}
	f.tabs = slices.DeleteFunc(f.tabs, func(d *desktop) bool { return d == h })
	at := len(f.tabs)
	if i := slices.Index(f.tabs, before); i >= 0 {
		at = i
	}
	f.tabs = slices.Insert(f.tabs, at, h)
	f.keepRail()
	if f.win != nil {
		requestFrame()
	}
}

// railSquare is the side of a project's square, and railRadius its corners.
const (
	railSquare = 32
	railRadius = 9
)

// railName is the name of the project of dir on the rail, and where its
// folder is.
func railName(dir string) (name, where string) {
	if dir == "" {
		return locales.RailUntitled(), locales.RailNoFolder()
	}
	return filepath.Base(dir), shortenHome(dir)
}

// railTab is a project's square on the rail, which shows it, with a pill
// along the rail's edge that grows from under the pointer to the project
// shown, a dot of unsaved changes, a badge of what its terminals do, and
// one of a remote folder's connection. The badge is a dot of a program
// that waits for the user, or of a bell, a notification or work that
// finished or failed while the project was out of sight, in the color of
// its state, and, while a program works, a ring turning around it. label is what it shows without a logo,
// unless the project has a label of its own.
func (f *frame) railTab(a *app, h *desktop, i int, label string) {
	c := ui.Current()
	p := a.pal
	dir := h.a.folder()
	name, where := railName(dir)
	var style settings.TabStyle
	if dir != "" {
		style = f.m.s.ProjectTabStyle[dir]
	}
	own := railLabel(style.Label)
	if own != "" {
		label = own
	}
	// The connection of a remote folder: its badge's color, and what the
	// tip says of it.
	var conn string
	var connCol mygostyle.Color
	if host := remote.HostOf(dir); host != "" {
		l := link{}
		if h.a.conn != nil {
			l = h.a.link
		}
		switch {
		case l.kind == linkOnline:
			conn, connCol = locales.RemoteConnectedTo(host), p.muted
		case l.dialing():
			conn, connCol = locales.RemoteConnectingTip(host), p.modifiedFg
		default:
			conn, connCol = locales.RemoteDisconnectedTip(host), p.dangerFg
		}
	}
	var keys []string
	if i < 9 {
		mods := "Ctrl+Alt+"
		if macKeys() {
			mods = "Ctrl+CmdOrCtrl+"
		}
		keys = accelCaps(platformAccel("", fmt.Sprintf("%s%d", mods, i+1)), macKeys())
	}
	on := h == f.active
	dirty := h.a.anyDirty()
	if on {
		h.a.alert = ""
	}
	alert, alertCol := h.a.alert, p.accent
	if h.a.alertState != terminal.StatusIdle {
		alertCol = a.progColor(h.a.alertState)
	}
	work := projectWork(h.a)
	// The badge's dot: a program that waits, as long as it does, before
	// what was asked attention for.
	mark, markCol := alert != "", alertCol
	if len(work.blocked) > 0 {
		mark, markCol = true, a.progColor(terminal.StatusBlocked)
	}
	// The dot calls for a while as a program begins to wait, as its
	// terminal's badge does.
	calm := c.Preferences().ReduceMotion
	var pulse time.Time
	if !calm && len(work.blocked) > 0 && time.Since(work.blockedSince) < pulseFor {
		pulse = work.blockedSince
	}
	col := avatarColor(p, dir)
	if k, ok := railColor(p, style.Color); ok {
		col = k
	}
	icon := f.m.iconPath(style.Icon)
	if dir != "" && h.needsLogoScan(dir, icon) {
		f.scanProjectLogo(a, h, dir, icon)
	}
	key := fmt.Sprintf("project-%p", h)
	b := ui.ButtonBase().Key(fmt.Sprintf("project-%d", h.a.window.ID)).Style(mygostyle.Width(railW), mygostyle.Height(railSquare+4), mygostyle.NoShrink(true)).
		Label(name).Description(railDescription(where, work)).Drag(railDrag{h})
	f.railTip(a, b, name, where, keys, dirty, work, alert, h.a.alertState, alertCol, conn, connCol)
	f.railDrop(b, a, h)
	// Another square, or a picture dragged from the sidebar: it would
	// show on this square. Files from another app would open in this
	// project, as those dropped around the squares would in the one
	// shown, which marks it half as much. A tab of another project would
	// open in this one, which shows as the drag rests here.
	over, carry := false, false
	pic := unit(filesOver(b, key+"-files"))
	if on && f.railFiles {
		pic = 0.5
	}
	switch it, _ := dragOverAt[railTake](b, key); it := it.(type) {
	case railDrag:
		over = true
	case dragItem:
		a.dragSeen = true
		if it.file != nil && isIconFile(it.file.path) && f.canSetIcon(dir) {
			pic = 1
		}
		if carry = carriable(it.tab) && f.owner(it.tab) != h; carry && !on {
			f.hoverTab(a, h, it.tab)
		}
	}
	if !carry && f.hoverOn == h {
		f.hoverOn = nil
	}
	hovered, pressed, dragged := hovered(b, key), pressed(b, key), dragging(b, key)
	pill, fill := float32(0), float32(0.14)
	switch {
	case on:
		pill, fill = 20, 0.30
	case hovered:
		pill, fill = 8, 0.22
	}
	pill = animate(key+"pill", pill, 160*time.Millisecond)
	fill = animate(key+"fill", fill, 120*time.Millisecond)
	outline := animate(key+"ring", unit(on), 160*time.Millisecond)
	if carry {
		pic = 1
	}
	drop := animate(key+"drop", pic, motionHover)
	sink := animate(key+"sink", unit(pressed && !dragged), 80*time.Millisecond)
	// The ring grows in and out as work starts and stops, following how
	// far along the work says it is; the dot pops in, fades out in the
	// color it had, and turns from one state's color to another's.
	// As it fades, it keeps what it last said, filled when the work
	// finished; a ring it comes back as starts from what it says then.
	working := len(work.working) > 0
	busy := moveTo(key+"work", unit(working), 240*time.Millisecond, ui.EaseInOut)
	done := ringDone(h.a, work, time.Now())
	if busy < 0.01 {
		jump(key+"done", max(done, 0))
	}
	if done >= 0 {
		done = animate(key+"done", done, progBar)
	}
	// The dot of work that just finished or failed sends out a ring.
	var flash time.Time
	if !calm && mark && len(work.blocked) == 0 && (h.a.alertState == terminal.StatusDone || h.a.alertState == terminal.StatusError) {
		flash = h.a.alertAt
	}
	shown := animateWith(key+"mark", unit(mark), ui.Snappy)
	if !mark {
		markCol = markCol.Alpha(0)
	}
	dotCol := animateColor(key+"markCol", markCol, ui.Animation{Duration: motionMove})
	ground := railGround(p)
	b.Draw(func(pt *ui.Painter, r ui.Rect) {
		if over {
			// Where the square dragged goes: before this one.
			pt.Fill(ui.Rect{X: r.X + (r.W-24)/2, Y: r.Y - 4, W: 24, H: 2}, p.accent, 1)
		}
		if pill > 0.5 {
			// Along the rail's edge, as the activity bar marks the view
			// shown.
			pc := p.muted
			if on {
				pc = p.accent
			}
			pt.Fill(ui.Rect{X: r.X - 2, Y: r.Y + (r.H-pill)/2, W: 5, H: pill}, pc, 2.5)
		}
		s := float32(railSquare) - 2*sink
		sq := ui.Rect{X: r.X + (r.W-s)/2, Y: r.Y + (r.H-s)/2, W: s, H: s}
		alpha := float32(1)
		if dragged {
			alpha = 0.4
		}
		pt.Fill(sq, col.Alpha(fill*alpha), railRadius)
		if outline > 0.01 {
			pt.Border(sq, col.Alpha(0.75*outline*alpha), 1.25, railRadius)
		}
		if drop > 0.01 {
			// A picture dropped here would show in it.
			pt.Fill(sq, p.accent.Alpha(0.14*drop), railRadius)
			pt.Border(ui.Rect{X: sq.X - 2, Y: sq.Y - 2, W: sq.W + 4, H: sq.H + 4}, p.accent.Alpha(drop), 1.5, railRadius+2)
		}
		ink := col
		if !on && !hovered {
			ink = col.Mix(p.muted, 0.25)
		}
		if src := h.logoSrc; src != nil && own == "" && !dragged {
			// Shrinking with the square as it is pressed.
			ls := sq.W - 8
			logo := ui.Rect{X: sq.X + (sq.W-ls)/2, Y: sq.Y + (sq.H-ls)/2, W: ls, H: ls}
			pt.Clip(logo, 6, func() { pt.Image(src, logo, ui.Contain) })
		} else {
			paintLabel(pt, sq, label, 12, ink.Alpha(alpha))
		}
		if conn != "" {
			// At the corner the dots leave, cut out as they are, the
			// glyph of a server in the rail's ground.
			d := ui.Rect{X: sq.X - 3, Y: sq.Y + sq.H - 10, W: 13, H: 13}
			pt.Fill(ui.Rect{X: d.X - 2, Y: d.Y - 2, W: d.W + 4, H: d.H + 4}, ground, 8.5)
			pt.Fill(d, connCol.Alpha(alpha), 6.5)
			pt.Icon(iconServer, ui.Rect{X: d.X + 2.5, Y: d.Y + 2.5, W: 8, H: 8}, ground)
		}
		if dot := max(shown, 0); dot > 0.01 || busy > 0.01 {
			// Below the dot of unsaved changes, cut out as it is: the
			// dot, which shrinks into the ring as the project works, both
			// growing from the corner as they come.
			cx, cy := sq.X+sq.W-2, sq.Y+sq.H-2
			r := (5 + busy) * max(dot, busy)
			badge := ui.Rect{X: cx - r, Y: cy - r, W: 2 * r, H: 2 * r}
			if mark && !beacon(pt, badge, dotCol, pulse, 0.9, 0.45) {
				if since := pt.Now().Sub(flash); !flash.IsZero() && since < hcBurst {
					ring(pt, badge, dotCol, float32(since)/float32(hcBurst), 1.3, 0.6)
					pt.AnimationFrameRate(60)
				}
			}
			pt.Fill(ui.Rect{X: badge.X - 2, Y: badge.Y - 2, W: badge.W + 4, H: badge.H + 4}, ground, r+2)
			if busy > 0.01 {
				workRing(pt, cx, cy, 3.5+1.5*busy, p.accent.Alpha(busy*alpha), done, calm)
			}
			if dot > 0.01 {
				dr := (5 - 2.5*busy) * dot
				pt.Fill(ui.Rect{X: cx - dr, Y: cy - dr, W: 2 * dr, H: 2 * dr}, dotCol, dr)
			}
		}
		if dirty {
			// Cut out of the square by a ring of the rail's ground.
			d := ui.Rect{X: sq.X + sq.W - 7, Y: sq.Y - 3, W: 10, H: 10}
			pt.Fill(ui.Rect{X: d.X - 2, Y: d.Y - 2, W: d.W + 4, H: d.H + 4}, ground, 7)
			pt.Fill(d, p.text.Alpha(0.85), 5)
		}
	})
	b.ContextMenu(func(mn *ui.Menu) {
		mn.Item(revealLabel()).Disabled(dir == "" || remote.Is(dir)).OnClick(func() {
			a.host.reveal(dir)
		})
		mn.Item(locales.CopyPath()).Disabled(dir == "").OnClick(func() {
			a.services.WriteClipboard(hostPath(dir))
		})
		mn.Separator()
		mn.Item(locales.RailRename()).Disabled(dir == "").OnClick(func() {
			a.post(func() { f.askRailLabel(a, dir, name) })
		})
		mn.Submenu(locales.RailColor(), func(mn *ui.Menu) {
			mn.Item(locales.RailColorAuto()).Checked(style.Color == "").OnClick(func() {
				f.setTabStyle(dir, func(st *settings.TabStyle) { st.Color = "" })
			})
			mn.Separator()
			for _, rc := range railColors {
				mn.Item(rc.label()).Checked(style.Color == rc.name).OnClick(func() {
					f.setTabStyle(dir, func(st *settings.TabStyle) { st.Color = rc.name })
				})
			}
		}).Disabled(dir == "")
		mn.Item(locales.RailChooseIcon()).Disabled(!f.canSetIcon(dir) || f.active == nil).OnClick(func() {
			// The project shown takes the answer, as a hidden one's posts
			// wait for it to show.
			f.active.chooseIcon(dir, func(path string) { f.setProjectIcon(f.active.a, dir, path) })
		})
		mn.Item(locales.RailResetIcon()).Disabled(style.Icon == "").OnClick(func() {
			f.setTabStyle(dir, func(st *settings.TabStyle) { st.Icon = "" })
		})
		mn.Separator()
		mn.Item(locales.CmdFileCloseProject()).OnClick(func() {
			h.closeProject()
		})
		mn.Item(locales.CloseOtherProjects()).Disabled(len(f.tabs) < 2).OnClick(func() {
			a.post(func() { f.confirmCloseOthers(a, h) })
		})
	})
	b.OnClick(func() {
		f.activate(h)
	})
}

// ringDone is how much of the ring of a's square is filled, from 0 to 1,
// or -1 for an arc that turns: what its work says while it works, and
// after what it last said, filled when the work just finished.
func ringDone(a *app, work railWork, now time.Time) float32 {
	if len(work.working) > 0 {
		a.workDone = work.progress
		return a.workDone
	}
	if a.workDone >= 0 && a.alertState == terminal.StatusDone && now.Sub(a.alertAt) < time.Second {
		return 1
	}
	return a.workDone
}

// railTip is the tip of a project's square, to its right, where the
// window's buttons above it leave it room: the project's name, its folder,
// the keys that show it, how a remote folder's host is connected, in the
// color of its badge, what its programs that wait and work say, what was
// asked attention for, and whether it has unsaved changes.
func (f *frame) railTip(a *app, b ui.Element, name, where string, keys []string, dirty bool, work railWork, alert string, alertState terminal.StatusState, alertCol mygostyle.Color, conn string, connCol mygostyle.Color) {
	p := a.pal
	ui.TooltipBase(b, name, func(tip ui.Element) {
		fadeIn(a.floating(tip, false)).Style(mygostyle.Padding(8, 10), mygostyle.Radius(8), mygostyle.Gap(3), mygostyle.MaxWidth(360))
		tip.Children(func() {
			ui.Row().Style(mygostyle.Gap(10), mygostyle.Align(mygostyle.Center)).Children(func() {
				ui.Text(name).Style(mygostyle.FontSize(12.5), mygostyle.FontWeight(600), mygostyle.TextColor(p.text), mygostyle.SingleLine(true), mygostyle.Grow(1), mygostyle.MinWidth(0))
				if keys != nil {
					a.caps(keys)
				}
			})
			ui.Text(where).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(p.muted))
			line := func(mark func(), s string, done int) {
				ui.Row().Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center), mygostyle.Margin(2, 0, 0, 0)).Children(func() {
					ui.Box().Style(mygostyle.Width(10), mygostyle.Height(10)).Style(mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(mark)
					ui.Text(s).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(p.muted), mygostyle.Grow(1), mygostyle.MinWidth(0))
					if done >= 0 {
						railTipBar(p.accent, float32(min(done, 100))/100)
					}
				})
			}
			note := func(dot mygostyle.Color, s string) {
				line(func() {
					ui.Box().Style(mygostyle.Width(6), mygostyle.Height(6)).Style(mygostyle.Radius(3), mygostyle.Background(dot), mygostyle.NoShrink(true))
				}, s, -1)
			}
			glyph := func(icon *ui.SVG, col mygostyle.Color, s string) {
				line(func() { ui.Icon(icon).Style(mygostyle.FontSize(10), mygostyle.TextColor(col)) }, s, -1)
			}
			if conn != "" {
				note(connCol, conn)
			}
			for i, r := range work.records() {
				if i == progTipMax {
					line(func() {}, fmt.Sprintf("+%d", len(work.blocked)+len(work.working)-i), -1)
					break
				}
				switch {
				case r.State == terminal.StatusWorking:
					line(func() {
						ui.Spinner().Style(mygostyle.Width(9), mygostyle.Height(9)).Style(mygostyle.TextColor(p.accent))
					}, railLine(r), r.Progress)
				case r.Kind == terminal.KindAuth:
					glyph(iconLock, a.progColor(r.State), railLine(r))
				default:
					glyph(iconMessageAlert, a.progColor(r.State), railLine(r))
				}
			}
			switch {
			case alert == "":
			case alertState == terminal.StatusDone:
				glyph(iconCheck, alertCol, alert)
			case alertState == terminal.StatusError:
				glyph(iconX, alertCol, alert)
			default:
				note(alertCol, alert)
			}
			if dirty {
				note(p.text.Alpha(0.85), locales.UnsavedChanges())
			}
		})
	})
}

// railTipBar is the bar of how far along work is, done of 1, at the end
// of its line in the tip of a project's square.
func railTipBar(col mygostyle.Color, done float32) {
	bar := ui.Box().Style(mygostyle.Width(28), mygostyle.Height(3)).Style(mygostyle.NoShrink(true))
	bar.Draw(func(pt *ui.Painter, r ui.Rect) {
		pt.Fill(r, col.Alpha(0.18), r.H/2)
		pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * done, H: r.H}, col, r.H/2)
	})
}

// records are the records of w, those that wait for the user first.
func (w railWork) records() []terminal.StatusRecord {
	return slices.Concat(w.blocked, w.working)
}

// railLine is what a record of a project's programs says in the tip of
// its square: who, what, and how far along it is.
func railLine(r terminal.StatusRecord) string {
	if r.Progress >= 0 {
		return fmt.Sprintf("%s %d%%", progLine(r), r.Progress)
	}
	return progLine(r)
}

// railDescription is what assistive technology hears of a project's
// square besides its name: its folder, and what its programs that wait
// and work say.
func railDescription(where string, w railWork) string {
	lines := []string{where}
	for _, r := range w.records() {
		lines = append(lines, railLine(r))
	}
	return strings.Join(lines, "\n")
}

// railColorName is a color a project's square may be chosen in: its name
// in a TabStyle, the terminal's color it is, and its name in the menu.
type railColorName struct {
	name  string
	ansi  int
	label func() string
}

// railColors are the colors a project's square may be chosen in, those
// of the terminal, which each theme gives its own shades.
var railColors = []railColorName{
	{"red", 1, locales.RailColorRed},
	{"green", 2, locales.RailColorGreen},
	{"yellow", 3, locales.RailColorYellow},
	{"blue", 4, locales.RailColorBlue},
	{"magenta", 5, locales.RailColorMagenta},
	{"cyan", 6, locales.RailColorCyan},
}

// railColor is the color of name in p, false for "" and names that are
// none of railColors.
func railColor(p *palette, name string) (mygostyle.Color, bool) {
	for _, rc := range railColors {
		if rc.name == name {
			return p.ansi[rc.ansi], true
		}
	}
	return mygostyle.Color{}, false
}

// setTabStyle changes the look of the project of dir on the rail, in the
// settings, as edit has it, deleting the icon it showed once none shows
// it.
func (f *frame) setTabStyle(dir string, edit func(st *settings.TabStyle)) {
	if dir == "" {
		return
	}
	st := f.m.s.ProjectTabStyle[dir]
	old := st.Icon
	edit(&st)
	f.m.s.SetTabStyle(dir, st)
	if st.Icon != old {
		f.m.forgetIcon(old)
	}
	if f.win != nil {
		requestFrame()
	}
}

// askRailLabel asks for the label of the project of dir, named name, on
// the rail: up to two characters, in place of its icon too, or nothing
// for its own.
func (f *frame) askRailLabel(a *app, dir, name string) {
	a.prompt = &prompt{title: locales.RailRename(), hint: locales.RailRenameHint(name), value: f.m.s.ProjectTabStyle[dir].Label, done: func(v string) string {
		v = strings.TrimSpace(v)
		if settings.LabelTooLong(v) {
			return locales.RailRenameTooLong()
		}
		f.setTabStyle(dir, func(st *settings.TabStyle) {
			st.Label = v
			if v != "" {
				st.Icon = ""
			}
		})
		return ""
	}}
	a.invalidate()
}

// railLabel is a project's own label as the rail shows it: its first two
// characters, "" for none.
func railLabel(s string) string { return settings.RailLabel(s) }

// railLabels are the labels of the projects named names on the rail, in
// their order: the initials of a name of words, the first two letters of
// a name of one, and where two names would have the same, their first
// letter and the first after it that tells them apart, as "Dw" and "Dc"
// for Downloads and Documents. Names the same keep the same label.
func railLabels(names []string) []string {
	labels := make([]string, len(names))
	letters := make([][]rune, len(names))
	same := map[string][]int{}
	for i, name := range names {
		labels[i], letters[i] = railInitials(name)
		same[labels[i]] = append(same[labels[i]], i)
	}
	for _, group := range same {
		if len(group) < 2 {
			continue
		}
		for _, i := range group {
			for j := 1; j < len(letters[i]); j++ {
				r := letters[i][j]
				clash := false
				for _, o := range group {
					// A name the same as this one is labeled alike.
					if slices.Equal(letters[o], letters[i]) {
						continue
					}
					if j < len(letters[o]) && letters[o][j] == r {
						clash = true
						break
					}
				}
				if !clash {
					labels[i] = string(unicode.ToUpper(letters[i][0])) + string(r)
					break
				}
			}
		}
	}
	return labels
}

// railInitials is the label of a project named name on its own, and the
// letters of the name, in lower case, which railLabels tells it apart
// from others' by.
func railInitials(name string) (string, []rune) {
	words := strings.Fields(projectWords(name))
	var letters []rune
	for _, w := range words {
		for _, r := range w {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				letters = append(letters, unicode.ToLower(r))
			}
		}
	}
	switch {
	case len(words) >= 2:
		return initials(strings.Join(words, " ")), letters
	case len(letters) >= 2:
		return string(unicode.ToUpper(letters[0])) + string(letters[1]), letters
	case len(letters) == 1:
		return string(unicode.ToUpper(letters[0])), letters
	}
	return initials(name), letters
}

// railAdd is the button after the squares that opens another folder: a
// square drawn dashed, which fills under the pointer, or as folders are
// dragged over the rail.
func (f *frame) railAdd(a *app, folders bool) {
	p := a.pal
	b := ui.ButtonBase().Key("rail-add").Style(mygostyle.Width(railW), mygostyle.Height(railSquare+4)).Style(mygostyle.NoShrink(true)).Label(locales.CmdFileOpenFolder()).
		Tooltip(a.withKey(locales.CmdFileOpenFolder(), "file.openFolder"))
	key := fmt.Sprintf("rail-add-%p", f)
	hot := hovered(b, key) || folders
	k := animate(key, unit(hot), 120*time.Millisecond)
	b.Draw(func(pt *ui.Painter, r ui.Rect) {
		sq := ui.Rect{X: r.X + (r.W-railSquare)/2, Y: r.Y + (r.H-railSquare)/2, W: railSquare, H: railSquare}
		if k > 0.01 {
			pt.Fill(sq, p.accent.Alpha(0.14*k), railRadius)
		}
		pt.StrokeDashed(sq, p.faint.Mix(p.accent, k), railRadius, 1)
	})
	b.Children(func() {
		ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Icon(iconPlus).Style(mygostyle.FontSize(16), mygostyle.TextColor(p.muted.Mix(p.accent, k)))
		})
	})
	b.OnClick(func() {
		a.chooseFolder()
	})
}

// confirmCloseOthers asks in a, the app shown, before closing the
// projects of the window but h.
func (f *frame) confirmCloseOthers(a *app, h *desktop) {
	a.present(&confirm{
		title: locales.CloseOtherProjectsQuestion(len(f.tabs) - 1), message: locales.CloseOtherProjectsDetail(),
		ok: locales.TabClose(), danger: true, run: func() { f.closeOthers(h) },
	})
}

// closeOthers closes the projects of the window but h, one after the
// other, each once its changes are settled, and shows h. Canceling one's
// changes stops there.
func (f *frame) closeOthers(h *desktop) {
	others := slices.DeleteFunc(slices.Clone(f.tabs), func(o *desktop) bool { return o == h })
	var next func()
	next = func() {
		others = slices.DeleteFunc(others, func(o *desktop) bool { return !slices.Contains(f.tabs, o) })
		if len(others) == 0 {
			f.activate(h)
			return
		}
		others[0].closeProjectThen(next)
	}
	next()
}

// projectWords spells a folder's name as words, for its initials: "my-app"
// as "my app", "mayoiEditor" as "mayoi Editor".
func projectWords(name string) string {
	var b strings.Builder
	prev := rune(0)
	for _, r := range name {
		switch {
		case r == '-' || r == '_' || r == '.':
			r = ' '
		case r >= 'A' && r <= 'Z' && prev >= 'a' && prev <= 'z':
			b.WriteRune(' ')
		}
		b.WriteRune(r)
		prev = r
	}
	return b.String()
}

// logoCandidates are a project's favicon or logo files, in order: the
// root and public/ first, then app/, src/ and the asset folders. A gif
// would animate on the rail.
var logoCandidates = []string{
	"favicon.svg", "favicon.ico", "favicon.png", "favicon.webp",
	"logo.svg", "logo.png", "logo.webp",
	"icon.svg", "icon.png", "icon.webp",
	"public/favicon.svg", "public/favicon.ico", "public/favicon.png", "public/favicon.webp",
	"public/logo.svg", "public/logo.png", "public/logo.webp",
	"public/icon.svg", "public/icon.png", "public/icon.webp",
	"public/apple-touch-icon.png",
	"app/favicon.ico", "app/favicon.png", "app/favicon.webp",
	"app/icon.svg", "app/icon.png", "app/icon.webp", "app/icon.ico",
	"app/apple-icon.png",
	"src/favicon.ico", "src/favicon.svg",
	"src/app/favicon.ico", "src/app/icon.svg", "src/app/icon.png", "src/app/icon.ico",
	"src/app/apple-icon.png",
	"src/assets/logo.svg", "src/assets/logo.png",
	"assets/icon.svg", "assets/icon.png",
	"assets/logo.svg", "assets/logo.png",
	"static/logo.svg", "static/logo.png",
}

// iconSourceFiles may declare the icon with a <link rel="icon"> or icon
// metadata, for names no candidate has.
var iconSourceFiles = []string{
	"index.html",
	"public/index.html",
	"src/index.html",
	"site/index.html",
	"docs/index.html",
	"app/layout.tsx",
	"src/app/layout.tsx",
	"app/routes/__root.tsx",
	"src/routes/__root.tsx",
	"app/root.tsx",
	"src/root.tsx",
}

var (
	linkTagRe  = regexp.MustCompile(`(?i)<link\b[^>]*>`)
	relAttrRe  = regexp.MustCompile(`(?i)\srel\s*=\s*["']([^"']+)["']`)
	hrefAttrRe = regexp.MustCompile(`(?i)\shref\s*=\s*["']([^"']+)["']`)
	iconRelRe  = regexp.MustCompile(`(?:[{,\s])rel\s*:\s*["']([^"']+)["']`)
	iconHrefRe = regexp.MustCompile(`(?:[{,\s])href\s*:\s*["']([^"'?#]+)`)
	iconURLRe  = regexp.MustCompile(`(?:[{,\s])url\s*:\s*["']([^"'?#]+)`)
	iconStrRe  = regexp.MustCompile(`(?:[{,\s])icon\s*:\s*["']([^"'?#]+)["']`)
	iconAppRe  = regexp.MustCompile(`(?:[{,\s])apple\s*:\s*["']([^"'?#]+)["']`)
)

// extractIconHref is the icon an HTML or TSX source declares, or "": its
// path, with the leading slash of one from the site's root.
func extractIconHref(source string) string {
	for _, tag := range linkTagRe.FindAllString(source, -1) {
		rel := relAttrRe.FindStringSubmatch(tag)
		if rel == nil || !hasIconRel(rel[1]) {
			continue
		}
		href := hrefAttrRe.FindStringSubmatch(tag)
		if href == nil {
			continue
		}
		if clean := declaredIconHref(href[1]); clean != "" {
			return clean
		}
	}
	// Icon metadata counts when rel and href share a brace-free run.
	// Next.js metadata also names icons with url:, or a bare icon: or apple: path.
	for _, run := range strings.Split(source, "}") {
		if rel := iconRelRe.FindStringSubmatch(run); rel != nil && hasIconRel(rel[1]) {
			if href := iconHrefRe.FindStringSubmatch(run); href != nil {
				if clean := declaredIconHref(href[1]); clean != "" {
					return clean
				}
			}
			if url := iconURLRe.FindStringSubmatch(run); url != nil {
				if clean := declaredIconHref(url[1]); clean != "" {
					return clean
				}
			}
			continue
		}
		for _, re := range []*regexp.Regexp{iconStrRe, iconAppRe} {
			if m := re.FindStringSubmatch(run); m != nil {
				if clean := declaredIconHref(m[1]); clean != "" {
					return clean
				}
			}
		}
	}
	return ""
}

// hasIconRel reports whether a rel names an icon.
func hasIconRel(rel string) bool {
	for _, f := range strings.Fields(strings.ToLower(rel)) {
		if f == "icon" || f == "apple-touch-icon" {
			return true
		}
	}
	return false
}

// cleanIconHref takes the path of an icon href, or "" for a data URI, a
// remote URL, nothing, or a path outside the project.
func cleanIconHref(href string) string {
	href = strings.TrimSpace(href)
	if i := strings.IndexAny(href, "?#"); i >= 0 {
		href = href[:i]
	}
	if href == "" || strings.HasPrefix(href, "data:") || strings.Contains(href, "://") ||
		strings.HasPrefix(href, "//") {
		return ""
	}
	href = strings.TrimPrefix(strings.TrimPrefix(href, "./"), "/")
	if href == "" || strings.HasSuffix(href, "/") {
		return ""
	}
	// Outside the project is not an icon of it.
	for _, seg := range strings.FieldsFunc(href, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return ""
		}
	}
	return href
}

// declaredIconHref is cleanIconHref of href, keeping the leading slash of
// a path from the site's root.
func declaredIconHref(href string) string {
	clean := cleanIconHref(href)
	if clean != "" && strings.HasPrefix(strings.TrimSpace(href), "/") {
		return "/" + clean
	}
	return clean
}

// resolveIconHref maps an icon href, declared by a source in base, a slash
// folder of the project or "" for its root, to the files it may be. A
// relative href is of base first. A leading slash names the static
// folder, public/, then the root, then base as the root of a site of its
// own, such as site/.
func resolveIconHref(href, base string) []string {
	clean := cleanIconHref(href)
	if clean == "" {
		return nil
	}
	inBase := clean
	if base != "" {
		inBase = base + "/" + clean
	}
	paths := []string{inBase, "public/" + clean, clean}
	if strings.HasPrefix(strings.TrimSpace(href), "/") {
		paths = []string{"public/" + clean, clean, inBase}
	}
	var out []string
	for _, p := range paths {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// inDir is the path of rel, a slash path, in dir: a folder of this
// machine or of a host.
func inDir(dir, rel string) string {
	return remote.Join(dir, rel)
}

// regularFiles are those of paths that are regular files, in order, at
// one round trip for the files of a host. A host that cannot be asked
// has none.
func regularFiles(paths []string) []string {
	infos, _ := vfs.StatMany(paths)
	var files []string
	for _, p := range paths {
		if info, ok := infos[p]; ok && info.Mode().IsRegular() {
			files = append(files, p)
		}
	}
	return files
}

// logoFiles are the favicon or logo files in dir, in order of preference.
func logoFiles(dir string) []string {
	paths := make([]string, len(logoCandidates))
	for i, rel := range logoCandidates {
		paths[i] = inDir(dir, rel)
	}
	return regularFiles(paths)
}

// findProjectLogo is the first favicon or logo file in dir, or "" when it
// has none.
func findProjectLogo(dir string) string {
	if files := logoFiles(dir); len(files) > 0 {
		return files[0]
	}
	return ""
}

// iconSourceHead is how much of a source file the icon declaration is
// read from: the head holds it, and a minified bundle must not cost
// megabytes of regex.
const iconSourceHead = 64 << 10

// readIconSource reads the head of a source file that may declare the
// icon. A file of this machine opens without blocking, as readImage does:
// a FIFO must neither stall the scan nor leak its goroutine.
func readIconSource(path string) ([]byte, error) {
	if remote.Is(path) {
		return vfs.ReadFileLimit(path, iconSourceHead)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, errors.New("the file is not a regular file")
	}
	return io.ReadAll(io.LimitReader(f, iconSourceHead))
}

// findIconFromSource is the icon the project's sources declare, or "".
func findIconFromSource(dir string) string {
	paths := make([]string, len(iconSourceFiles))
	for i, rel := range iconSourceFiles {
		paths[i] = inDir(dir, rel)
	}
	for _, path := range regularFiles(paths) {
		data, err := readIconSource(path)
		if err != nil {
			continue
		}
		href := extractIconHref(string(data))
		if href == "" {
			continue
		}
		base := pathDir(iconSourceFiles[slices.Index(paths, path)])
		var cands []string
		for _, cand := range resolveIconHref(href, base) {
			cands = append(cands, inDir(dir, cand))
		}
		if files := regularFiles(cands); len(files) > 0 {
			return files[0]
		}
	}
	return ""
}

// pathDir is the folder of rel, a slash path, or "" for the root.
func pathDir(rel string) string {
	if d := path.Dir(rel); d != "." {
		return d
	}
	return ""
}

// mygoConfigFiles are the configurations of a mygo app, which may name
// its icon.
var mygoConfigFiles = []string{"mygo.json", "mygo.config.ts"}

// mygoIconDefault is the icon of a mygo app whose configuration names none.
const mygoIconDefault = "resources/icon.png"

// findMygoIcon is the icon of the mygo app in dir, or "" when it is not
// one or its icon is missing.
func findMygoIcon(dir string) string {
	paths := make([]string, len(mygoConfigFiles))
	for i, rel := range mygoConfigFiles {
		paths[i] = inDir(dir, rel)
	}
	for _, p := range regularFiles(paths) {
		data, err := readIconSource(p)
		if err != nil {
			continue
		}
		icon := mygoConfigIcon(p, data)
		if icon == "" {
			icon = mygoIconDefault
		}
		if files := regularFiles([]string{inDir(dir, icon)}); len(files) > 0 {
			return files[0]
		}
	}
	return ""
}

// mygoConfigIcon is the icon a mygo configuration names, a slash path of
// the project, or "".
func mygoConfigIcon(path string, data []byte) string {
	if strings.HasSuffix(path, ".json") {
		var cfg struct {
			Icon string `json:"icon"`
		}
		if json.Unmarshal(data, &cfg) != nil {
			return ""
		}
		return cleanIconHref(cfg.Icon)
	}
	if m := iconStrRe.FindSubmatch(data); m != nil {
		return cleanIconHref(string(m[1]))
	}
	return ""
}

// nativeIconDirs may hold a macOS app's .icns: an app's Resources, a Tauri
// app's icons, an Electron app's build resources, or the root.
var nativeIconDirs = []string{
	"Resources", "app/Resources", "macos/Resources", "src-tauri/icons", "build", "",
}

// skipIconDirs are top-level folders not looked in for an asset catalog:
// dependencies and builds.
var skipIconDirs = map[string]bool{
	"node_modules": true, "vendor": true, "build": true, "dist": true, "out": true,
	"target": true, "Pods": true, "DerivedData": true,
}

// maxIconDirs is how many top-level folders are looked in for an asset
// catalog.
const maxIconDirs = 32

// findNativeIcons are a macOS app's icon files in dir, in order of
// preference: the .icns of its resources, then the pictures of the app
// icon sets of the asset catalogs in the root or a top-level folder,
// nearest the rail's size first. A folder of a host costs a round trip
// for each step: the folders, the top-level ones, the catalogs, and each
// icon set.
func findNativeIcons(dir string) []string {
	dirs := make([]string, len(nativeIconDirs))
	for i, rel := range nativeIconDirs {
		dirs[i] = dir
		if rel != "" {
			dirs[i] = inDir(dir, rel)
		}
	}
	lists, _, err := vfs.ReadDirs(dirs)
	if err != nil {
		return nil
	}
	var icons []string
	for _, d := range dirs {
		for _, e := range sortedEntries(lists[d]) {
			if !e.Dir && strings.EqualFold(path.Ext(e.Name), ".icns") {
				icons = append(icons, inDir(d, e.Name))
			}
		}
	}
	var catalogs, subs []string
	for _, e := range sortedEntries(lists[dir]) {
		switch {
		case !e.Dir:
		case strings.HasSuffix(e.Name, ".xcassets"):
			catalogs = append(catalogs, inDir(dir, e.Name))
		case !strings.HasPrefix(e.Name, ".") && !skipIconDirs[e.Name] && len(subs) < maxIconDirs:
			subs = append(subs, inDir(dir, e.Name))
		}
	}
	if len(subs) > 0 {
		sublists, _, err := vfs.ReadDirs(subs)
		if err != nil {
			return icons
		}
		for _, d := range subs {
			for _, e := range sortedEntries(sublists[d]) {
				if e.Dir && strings.HasSuffix(e.Name, ".xcassets") {
					catalogs = append(catalogs, inDir(d, e.Name))
				}
			}
		}
	}
	if len(catalogs) == 0 {
		return icons
	}
	catlists, _, err := vfs.ReadDirs(catalogs)
	if err != nil {
		return icons
	}
	for _, c := range catalogs {
		var sets []string
		for _, e := range sortedEntries(catlists[c]) {
			if e.Dir && strings.HasSuffix(e.Name, ".appiconset") {
				sets = append(sets, e.Name)
			}
		}
		// AppIcon is the app's, before another set such as one of a beta.
		if i := slices.Index(sets, "AppIcon.appiconset"); i > 0 {
			sets = slices.Insert(slices.Delete(sets, i, i+1), 0, "AppIcon.appiconset")
		}
		for _, set := range sets {
			setDir := inDir(c, set)
			data, err := readIconSource(inDir(setDir, "Contents.json"))
			if err != nil {
				continue
			}
			for _, name := range appIconFiles(data) {
				icons = append(icons, inDir(setDir, name))
			}
		}
	}
	return regularFiles(icons)
}

// sortedEntries are es by name: a host need not list a folder in order.
func sortedEntries(es []vfs.Entry) []vfs.Entry {
	es = slices.Clone(es)
	slices.SortFunc(es, func(a, b vfs.Entry) int { return cmp.Compare(a.Name, b.Name) })
	return es
}

// appIconFiles are the png pictures an app icon set's Contents.json lists,
// nearest the rail's size first.
func appIconFiles(contents []byte) []string {
	var set struct {
		Images []struct {
			Filename string `json:"filename"`
			Size     string `json:"size"`
			Scale    string `json:"scale"`
		} `json:"images"`
	}
	if json.Unmarshal(contents, &set) != nil {
		return nil
	}
	type pic struct {
		name string
		side int
	}
	var pics []pic
	for _, im := range set.Images {
		// A picture is beside Contents.json, never in a folder of it.
		if !strings.EqualFold(path.Ext(im.Filename), ".png") || strings.ContainsAny(im.Filename, `/\`) ||
			slices.ContainsFunc(pics, func(p pic) bool { return p.name == im.Filename }) {
			continue
		}
		w, _, _ := strings.Cut(im.Size, "x")
		side, _ := strconv.ParseFloat(w, 64)
		scale := 1.0
		if s, err := strconv.ParseFloat(strings.TrimSuffix(im.Scale, "x"), 64); err == nil && s > 0 {
			scale = s
		}
		pics = append(pics, pic{im.Filename, int(side * scale)})
	}
	slices.SortStableFunc(pics, func(a, b pic) int { return nearestSide(a.side, b.side) })
	names := make([]string, len(pics))
	for i, p := range pics {
		names[i] = p.name
	}
	return names
}

// nearestSide orders sides nearest the rail's first: the smallest no
// smaller than logoSide, the larger ones after it, then the smaller ones,
// largest first.
func nearestSide(a, b int) int {
	if big := a >= logoSide; big != (b >= logoSide) {
		if big {
			return -1
		}
		return 1
	}
	if a >= logoSide {
		return cmp.Compare(a, b)
	}
	return cmp.Compare(b, a)
}

// loadProjectLogo decodes the project's favicon or logo, or nil when it
// has none or what it has does not decode: its well-known files, a mygo
// app's icon, the icon its sources declare, then a macOS app's icon.
func loadProjectLogo(dir string) ui.ImageSource {
	for _, path := range logoFiles(dir) {
		if src := decodeProjectLogo(path); src != nil {
			return src
		}
	}
	for _, find := range []func(string) string{findMygoIcon, findIconFromSource} {
		if path := find(dir); path != "" {
			if src := decodeProjectLogo(path); src != nil {
				return src
			}
		}
	}
	for _, path := range findNativeIcons(dir) {
		if src := decodeProjectLogo(path); src != nil {
			return src
		}
	}
	return nil
}

// decodeProjectLogo decodes one icon file, or nil.
func decodeProjectLogo(path string) ui.ImageSource {
	data, err := readImage(path)
	if err != nil {
		return nil
	}
	return decodeLogoData(data, filepath.Ext(path))
}

// decodeLogoData decodes an icon of a file named with ext, or nil.
func decodeLogoData(data []byte, ext string) ui.ImageSource {
	switch strings.ToLower(ext) {
	case ".svg":
		s, err := ui.ParseSVG(data)
		if err != nil {
			return nil
		}
		if w, h := s.Size(); w <= 0 || h <= 0 {
			return nil
		}
		return s
	case ".ico":
		img, err := decodeICO(data)
		if err != nil {
			return nil
		}
		return logoBitmap(img)
	case ".icns":
		img, err := decodeICNS(data)
		if err != nil {
			return nil
		}
		return logoBitmap(img)
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err != nil ||
		cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width) > maxIconPixels/int64(cfg.Height) {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return logoBitmap(img)
}

// iconExts are the pictures a project's square may show in place of its
// logo: those decodeLogoData decodes, but a gif's first frame.
var iconExts = []string{".png", ".jpg", ".jpeg", ".webp", ".svg", ".ico", ".icns"}

// isIconFile reports whether path is a picture a project's square may
// show, by its extension.
func isIconFile(path string) bool {
	return slices.Contains(iconExts, strings.ToLower(filepath.Ext(path)))
}

// importProjectIcon copies the picture of path, of this machine or of a
// host, into the folder icons, under a name of its bytes so that the
// same picture is kept once, and returns that name. A picture that does
// not decode is not copied.
func importProjectIcon(icons, path string) (string, error) {
	data, err := readImage(path)
	if err != nil {
		return "", err
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".jpeg" {
		ext = ".jpg"
	}
	if !isIconFile(path) || decodeLogoData(data, ext) == nil {
		return "", errors.New(locales.ErrNotIcon())
	}
	sum := sha256.Sum256(data)
	name := hex.EncodeToString(sum[:8]) + ext
	dst := filepath.Join(icons, name)
	if info, err := os.Stat(dst); err == nil && info.Size() == int64(len(data)) {
		return name, nil
	}
	if err := os.MkdirAll(icons, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(icons, ".icon-*")
	if err != nil {
		return "", err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), dst)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return name, nil
}

// iconPath is where the icon of a project named name is kept, "" for
// none.
func (m *mayoi) iconPath(name string) string {
	if name == "" || m.icons == "" {
		return ""
	}
	return filepath.Join(m.icons, filepath.Base(name))
}

// forgetIcon deletes the icon named name once no project shows it.
func (m *mayoi) forgetIcon(name string) {
	path := m.iconPath(name)
	if path == "" {
		return
	}
	for _, st := range m.s.ProjectTabStyle {
		if st.Icon == name {
			return
		}
	}
	os.Remove(path)
}

// logoSide is the most pixels on a side a logo keeps once decoded: the
// rail shows it at 24 DIPs, and each project holds its own for as long as
// it is open.
const logoSide = 96

// logoBitmap is img for the rail, scaled down to logoSide when larger.
func logoBitmap(img image.Image) *ui.Bitmap {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if side := max(w, h); side > logoSide {
		s := float64(logoSide) / float64(side)
		dst := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(w)*s)), max(1, int(float64(h)*s))))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
		img = dst
	}
	return ui.NewBitmap(img)
}

// maxIconPixels is the largest an icon entry decodes at: favicons are
// small, and a lying header must not allocate without bound.
const maxIconPixels = 4096 * 4096

// decodeICO decodes a favicon.ico: its entries largest first, taking the
// first that decodes, PNG or 32-bit BMP.
func decodeICO(data []byte) (image.Image, error) {
	if len(data) < 6 || data[0] != 0 || data[1] != 0 || data[2] != 1 || data[3] != 0 {
		return nil, errors.New("not an icon file")
	}
	n := int(data[4]) | int(data[5])<<8
	type entry struct {
		at, size int
		png      bool
	}
	var entries []entry
	for i := 0; i < n; i++ {
		off := 6 + i*16
		if off+16 > len(data) {
			break
		}
		size := int(binary.LittleEndian.Uint32(data[off+8:]))
		at := int(binary.LittleEndian.Uint32(data[off+12:]))
		if size <= 0 || at < 0 || at+size > len(data) {
			continue
		}
		entries = append(entries, entry{at, size, isPNG(data[at:])})
	}
	slices.SortStableFunc(entries, func(a, b entry) int {
		if a.size != b.size {
			return b.size - a.size
		}
		if a.png != b.png {
			if a.png {
				return -1
			}
			return 1
		}
		return 0
	})
	for _, e := range entries {
		entry := data[e.at : e.at+e.size]
		if e.png {
			// The entry's own dimensions, not the directory's: a lying
			// header must not allocate without bound.
			if cfg, err := png.DecodeConfig(bytes.NewReader(entry)); err != nil ||
				int64(cfg.Width) <= 0 || int64(cfg.Height) <= 0 ||
				int64(cfg.Width) > maxIconPixels/int64(cfg.Height) {
				continue
			}
			if img, err := png.Decode(bytes.NewReader(entry)); err == nil {
				return img, nil
			}
			continue
		}
		if img, err := decodeDIB(entry); err == nil {
			return img, nil
		}
	}
	return nil, errors.New("the icon has no picture")
}

// decodeICNS decodes a macOS app's .icns: its PNG entries nearest the
// rail's size first, taking the first that decodes. The older entries,
// run-length coded or JPEG 2000, are skipped: an icns of today has PNG
// ones too.
func decodeICNS(data []byte) (image.Image, error) {
	if len(data) < 8 || string(data[:4]) != "icns" {
		return nil, errors.New("not an icns file")
	}
	type entry struct {
		data []byte
		side int
	}
	var entries []entry
	for at := 8; at+8 <= len(data); {
		n := int(binary.BigEndian.Uint32(data[at+4:]))
		if n < 8 || n > len(data)-at {
			break
		}
		body := data[at+8 : at+n]
		at += n
		if !isPNG(body) {
			continue
		}
		// The entry's own dimensions: a lying header must not allocate
		// without bound.
		cfg, err := png.DecodeConfig(bytes.NewReader(body))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 ||
			int64(cfg.Width) > maxIconPixels/int64(cfg.Height) {
			continue
		}
		entries = append(entries, entry{body, max(cfg.Width, cfg.Height)})
	}
	slices.SortStableFunc(entries, func(a, b entry) int { return nearestSide(a.side, b.side) })
	for _, e := range entries {
		if img, err := png.Decode(bytes.NewReader(e.data)); err == nil {
			return img, nil
		}
	}
	return nil, errors.New("the icon has no picture")
}

// isPNG reports whether data starts with a PNG's magic.
func isPNG(data []byte) bool {
	return len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n"
}

// decodeDIB decodes the 32-bit BMP of an icon entry.
func decodeDIB(data []byte) (image.Image, error) {
	if len(data) < 40 || binary.LittleEndian.Uint32(data) != 40 {
		return nil, errors.New("not a 32-bit icon picture")
	}
	// int64 throughout: a lying header must neither overflow nor
	// allocate without bound.
	w := int64(int32(binary.LittleEndian.Uint32(data[4:])))
	hh := int64(int32(binary.LittleEndian.Uint32(data[8:])))
	if w <= 0 || w > maxIconPixels {
		return nil, errors.New("not a 32-bit icon picture")
	}
	h, topDown := hh/2, false
	if hh < 0 {
		// Top-down: the height is negative, doubled or not, so what the
		// bytes hold decides.
		h, topDown = -hh, true
		if h%2 == 0 {
			if half := h / 2; half > 0 && int64(len(data)) < 40+w*h*4 && int64(len(data)) >= 40+w*half*4 {
				h = half
			}
		}
	}
	if h <= 0 || h > maxIconPixels/w || binary.LittleEndian.Uint16(data[12:]) != 1 ||
		binary.LittleEndian.Uint16(data[14:]) != 32 || binary.LittleEndian.Uint32(data[16:]) != 0 {
		return nil, errors.New("not a 32-bit icon picture")
	}
	if int64(len(data)) < 40+w*h*4 {
		return nil, errors.New("the icon picture is cut short")
	}
	img := image.NewNRGBA(image.Rect(0, 0, int(w), int(h)))
	for y := int64(0); y < h; y++ {
		sy := h - 1 - y
		if topDown {
			sy = y
		}
		for x := int64(0); x < w; x++ {
			at := 40 + (sy*w+x)*4
			img.SetNRGBA(int(x), int(y), color.NRGBA{R: data[at+2], G: data[at+1], B: data[at], A: data[at+3]})
		}
	}
	return img, nil
}

// needsLogoScan reports whether the logo of dir, or the icon of its own
// at path icon, is yet to be looked for: it was not, it was for another
// folder or icon, or none was found a minute ago. A folder of a host
// that is not connected waits for it, but for an icon of its own, which
// is this machine's, and for dropping the one it no longer has.
func (h *desktop) needsLogoScan(dir, icon string) bool {
	if icon == "" && remote.Is(dir) && !remote.IsConnected(dir) {
		return h.logoIcon != ""
	}
	return !h.logoDone || h.logoDir != dir || h.logoIcon != icon ||
		h.logoSrc == nil && time.Since(h.logoScannedAt) > time.Minute
}

// scanProjectLogo finds the project's favicon or logo in the background,
// the icon of its own at path icon first, showing it on the rail once
// decoded. a is the project shown, whose frame takes the result: it is
// the one building, so its services are set, which a hidden project's
// may not be.
func (f *frame) scanProjectLogo(a *app, h *desktop, dir, icon string) {
	if h.logoDir != dir {
		h.logoSrc = nil // not the logo of the folder it was for
	}
	h.logoDone = true
	h.logoDir = dir
	h.logoIcon = icon
	h.logoScannedAt = time.Now()
	h.logoGen++
	gen := h.logoGen
	bg.Go(func() {
		defer recoverCrash()
		var src ui.ImageSource
		if icon != "" {
			src = decodeProjectLogo(icon)
		}
		if src == nil && (!remote.Is(dir) || remote.IsConnected(dir)) {
			src = loadProjectLogo(dir)
		}
		a.post(func() {
			if h.logoGen != gen {
				return
			}
			h.logoSrc = src
		})
	})
}

// unit is 1 for true and 0 for false, as an animation's target.
func unit(b bool) float32 {
	if b {
		return 1
	}
	return 0
}
