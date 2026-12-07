package main

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/remote"
	"mayoi/internal/workspace"
	"mayoi/locales"
)

// recentPicker is the box of the recent folders, found by path: but the
// window's, and those not on the disk. With project tabs it has the
// window's own, and after the recent ones the projects of the rail.
type recentPicker struct {
	// keys are what the keys of its field do.
	keys  func(ui.KeyEvent) bool
	open  bool
	query string
	sel   int
	moved bool
	// dirs are the folders as the box opened, names their paths shown,
	// and results those the query matches.
	dirs    []string
	names   []string
	results []workspace.Match
	shown   string // the query the results are of
	stale   bool
}

// openRecentPicker shows the box of the recent folders.
func (a *app) openRecentPicker() {
	r := &a.recents
	*r = recentPicker{open: true, stale: true}
	r.dirs = a.recentDirs()
	r.names = make([]string, len(r.dirs))
	for i, dir := range r.dirs {
		r.names[i] = shortenHome(dir)
	}
}

// recentDirs are the folders of the box of the recent folders: the recent
// ones but the window's, or with project tabs all of them, then the
// projects of the rail not among them, in its order. Those are open, so
// neither the disk nor a remote host is asked of them.
func (a *app) recentDirs() []string {
	if !a.settings.ProjectTabs {
		return a.settings.RecentExcept(a.root)
	}
	dirs := a.settings.RecentExcept("")
	seen := make(map[string]bool, len(dirs))
	for _, d := range dirs {
		seen[remote.Clean(d)] = true
	}
	for _, p := range a.host.railProjects() {
		dir := p.folder()
		if dir == "" {
			continue
		}
		if key := remote.Clean(dir); !seen[key] {
			seen[key] = true
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

func (a *app) closeRecentPicker() {
	a.recents.open = false
	if a.focus != paneTerminal {
		a.focusColumn()
	}
}

// chooseRecent opens the folder of a row in the window, or with newWin in
// a window of its own.
func (a *app) chooseRecent(i int, newWin bool) {
	r := &a.recents
	if i < 0 || i >= len(r.results) {
		return
	}
	dir := r.dirs[r.results[i].Index]
	a.closeRecentPicker()
	if !newWin && a.folder() != "" && remote.Clean(dir) == remote.Clean(a.folder()) {
		// The project shown, of the rail.
		return
	}
	if newWin {
		a.host.newWindow(dir)
	} else {
		a.switchFolder(dir)
	}
}

// recentPickerView shows the box of the recent folders while it is open.
func (a *app) recentPickerView() {
	r := &a.recents
	a.pickerBox(func() bool { return r.open }, 560, locales.RecentLabel(), a.closeRecentPicker, func(ui.Element) {
		ui.Row().Style(s.Padding(10, 14), s.Gap(10), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(follow(func() s.Color { return a.pal.border }))).Children(func() {
			ui.Icon(iconFolderOpen).Style(s.FontSize(15), s.TextColor(follow(func() s.Color { return a.pal.muted })))
			r.keys = func(ev ui.KeyEvent) bool {
				switch {
				case ev.Mods == 0 && ev.Key == ui.KeyDown:
					r.sel, r.moved = min(r.sel+1, len(r.results)-1), true
				case ev.Mods == 0 && ev.Key == ui.KeyUp:
					r.sel, r.moved = max(r.sel-1, 0), true
				case ev.Key == ui.KeyEnter && (ev.Mods == 0 || ev.Mods == ui.Cmd):
					sel, side := r.sel, ev.Mods == ui.Cmd
					a.post(func() { a.chooseRecent(sel, side) })
				default:
					return false
				}
				return true
			}
			a.pickerField("recent-input", &r.query, locales.RecentPlaceholder(), locales.RecentLabel(), &r.keys, nil)
		})
		live(a.recentResults)
	})
}

// recentResults are the folders the box lists for the query, as the frame
// shows them.
func (a *app) recentResults() {
	r := &a.recents
	p := a.pal
	if r.stale || r.shown != r.query {
		r.results = workspace.Fuzzy(r.names, strings.TrimSpace(r.query), 60)
		if strings.TrimSpace(r.query) == "" {
			// Every folder, the one opened last first.
			r.results = r.results[:0]
			for i := range r.names {
				r.results = append(r.results, workspace.Match{Index: i})
			}
		}
		r.shown, r.stale, r.sel = r.query, false, 0
	}
	if len(r.results) > 0 {
		keptScroll(fmt.Sprintf("recent-results-%p", r), s.Of(s.MaxHeight(380), s.Padding(6)), func() {
			for i := range r.results {
				a.recentRow(i)
			}
			r.moved = false
		})
	} else {
		msg := locales.RecentNoMatches()
		if len(r.dirs) == 0 {
			msg = locales.RecentNone()
		}
		ui.Text(msg).Style(s.FontSize(13), s.TextColor(p.muted), s.Padding(12, 16))
		r.moved = false
	}
	a.quickFooter(false, locales.QuickOpenAction(), locales.RecentNewWindowTip(keyText("CmdOrCtrl+Enter")), false, false)
}

// recentRow is a row of the box of the recent folders: its name and the
// folder it is in, with the characters the query matched in the accent
// color.
func (a *app) recentRow(i int) {
	r := &a.recents
	p := a.pal
	m := r.results[i]
	name := r.names[m.Index]
	row := ui.ButtonBase().Key("recent:"+name).Style(s.Padding(5, 10), s.Gap(10), s.Radius(6), s.Justify(s.Start), s.Align(s.Center)).
		Label(locales.RecentOpenLabel(r.dirs[m.Index]))
	if i != r.sel {
		row.Style(s.Hover(s.Background(p.hover)))
	}
	if i == r.sel && r.moved {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
	row.OnClick(func() {
		newWin := ui.Current().Modifiers()&ui.Cmd != 0
		a.post(func() { a.chooseRecent(i, newWin) })
	})
	row.Style(hoverFade)
	row.Children(func() {
		a.pickMark(i == r.sel)
		ui.Icon(iconFolder).Style(s.FontSize(15), s.TextColor(p.accent))
		base := strings.LastIndexByte(name, '/') + 1
		ui.Spans(a.matchSpans(name[base:], base, m.Positions, p.text)).Style(s.FontSize(13), s.SingleLine(true), s.NoShrink(true))
		if base > 1 {
			ui.Spans(a.matchSpans(name[:base-1], 0, m.Positions, p.faint)).Style(s.FontSize(12), s.SingleLine(true), s.Shrink(1))
		}
	})
}
