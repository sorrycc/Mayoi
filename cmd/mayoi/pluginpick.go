package main

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/workspace"
	"mayoi/locales"
)

// pickItem is an item of a plugin's pick box.
type pickItem struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Detail      string `json:"detail,omitempty"`
	Icon        string `json:"icon,omitempty"`

	// icon is the icon Icon names, found as the box opens.
	icon *ui.SVG
	// current marks the item that is in effect now, checked at its end.
	current bool
}

// pluginPicker is the box a plugin's window.pick shows, found by label as
// quick open finds files.
type pluginPicker struct {
	open        bool
	query       string
	sel         int
	moved       bool
	items       []pickItem
	labels      []string
	placeholder string
	initial     int // the item chosen as the box opens
	results     []workspace.Match
	shown       string
	stale       bool
	icon        *ui.SVG
	list        listState
	// keys are what the keys of its field do.
	keys  func(ui.KeyEvent) bool
	shook time.Time
	done  func(i int) // the item's index, -1 for none
}

// openPluginPicker shows a plugin's items; done gets the index of the one
// chosen, or -1. A box already open answers -1 first.
func (a *app) openPluginPicker(items []pickItem, placeholder string, done func(int)) {
	if pk := &a.pluginPick; pk.open && pk.done != nil {
		pk.done(-1)
	}
	a.picksOpened++
	labels := make([]string, len(items))
	for i, it := range items {
		if it.Icon != "" {
			items[i].icon = namedIcon(it.Icon)
		}
		labels[i] = it.Label
		if it.Description != "" {
			labels[i] += " " + it.Description
		}
	}
	a.pluginPick = pluginPicker{open: true, stale: true, items: items, labels: labels, placeholder: placeholder, icon: iconPlug, done: done}
}

func (a *app) closePluginPicker(chosen int) {
	pk := &a.pluginPick
	if !pk.open {
		return
	}
	done := pk.done
	pk.open, pk.done = false, nil
	if a.focus != paneTerminal {
		a.focusColumn()
	}
	if done != nil {
		done(chosen)
	}
}

func (a *app) pluginPickerView() {
	pk := &a.pluginPick
	// As the command palette, whose look it has.
	ui.Show(follow(func() bool { return pk.open }), func() {
		ui.Overlay(func() {
			back := a.dialogBack()
			back.Children(func() {
				box := a.floating(ui.Column().Style(s.Width(600), s.MaxWidth(s.Percent(92)), s.Margin(titleBarH+8, 0, 0, 0), s.Radius(10)), true).Style(s.Overflow(s.Clip), shaking(&pk.shook))
				box.Role(ui.RoleDialog).Label(follow(func() string { return pk.placeholder }))
				box.Children(func() {
					ui.Row().Style(s.Padding(10, 14), s.Gap(10), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(follow(func() s.Color { return a.pal.border }))).Children(func() {
						liveOn(func() *ui.SVG { return pk.icon }, func(icon *ui.SVG) {
							ui.Icon(icon).Style(s.FontSize(15), s.TextColor(follow(func() s.Color { return a.pal.muted })))
						})
						in := a.pickerField("plugin-pick-input", &pk.query, pk.placeholder, pk.placeholder, &pk.keys, nil)
						in.Placeholder(follow(func() string { return pk.placeholder }))
					})
					live(a.pluginPickResults)
					ui.Show(follow(func() bool { return len(pk.results) > 0 }), func() {
						a.pluginPickList()
					})
					live(func() { a.quickFooter(false, locales.QuickChooseAction(), "", false, false) })
				})
				box.OnPressOutside(func() { a.closePluginPicker(-1) })
				back.OverlayShortcut(0, ui.KeyEscape, func() { a.closePluginPicker(-1) })
			})
		})
	})
}

// pluginPickResults works out the items the box lists for the query, as
// the frame shows it, and the keys of its field; it says when none are
// found.
func (a *app) pluginPickResults() {
	c := ui.Current()
	pk := &a.pluginPick
	p := a.pal
	if pk.stale || pk.shown != pk.query {
		q := strings.TrimSpace(pk.query)
		if q == "" {
			pk.results = pk.results[:0]
			for i := range pk.items {
				pk.results = append(pk.results, workspace.Match{Index: i})
			}
		} else {
			pk.results = workspace.Fuzzy(pk.labels, q, 200)
		}
		pk.shown, pk.stale, pk.sel = pk.query, false, 0
		if q == "" && pk.initial > 0 && pk.initial < len(pk.results) {
			pk.sel, pk.moved = pk.initial, true
		}
	}
	// Return on nothing found shakes the box, as the palette does.
	choose := func(i int) {
		if i < 0 || i >= len(pk.results) {
			pk.shook = c.Now()
			return
		}
		a.closePluginPicker(pk.results[i].Index)
	}
	pk.keys = func(ev ui.KeyEvent) bool {
		switch {
		case ev.Mods == 0 && ev.Key == ui.KeyDown:
			pk.sel, pk.moved = min(pk.sel+1, len(pk.results)-1), true
		case ev.Mods == 0 && ev.Key == ui.KeyUp:
			pk.sel, pk.moved = max(pk.sel-1, 0), true
		case ev.Mods == 0 && ev.Key == ui.KeyEnter:
			sel := pk.sel
			a.post(func() { choose(sel) })
		default:
			return false
		}
		if pk.moved {
			pk.list.ScrollIntoView(pk.sel)
		}
		return true
	}
	if len(pk.results) == 0 {
		ui.Text(locales.PluginPickNoMatches()).Style(s.FontSize(13), s.TextColor(p.muted), s.Padding(12, 16))
	}
}

// pluginPickList is the list of the items the box found, made once.
func (a *app) pluginPickList() {
	pk := &a.pluginPick
	list := ui.List(follow(func() []workspace.Match { return pk.results }), func(m workspace.Match) int { return m.Index }, func(m workspace.Match, r ui.ListRow) {
		live(func() {
			i := r.Index()
			if i < len(pk.results) {
				a.pluginPickRow(i, pk.results[i])
			}
			pk.moved = false
		})
	}).Style(s.MaxHeight(380), s.Padding(6))
	list.Key("plugin-pick-results")
	pk.list.bind(list, list.Element)
}

// pluginPickRow is an item of a plugin's pick box, the i-th found, as a
// command of the palette is: its icon, its label with the characters the
// query matched in the accent color, what it says beside it, and its
// detail below.
func (a *app) pluginPickRow(i int, m workspace.Match) {
	p := a.pal
	pk := &a.pluginPick
	it := &pk.items[m.Index]
	row := ui.ButtonBase().Key(m.Index).Style(s.MinHeight(30), s.Padding(5, 10), s.Gap(10), s.Radius(6), s.Justify(s.Start), s.Align(s.Center)).Label(it.Label)
	if i != pk.sel {
		row.Style(s.Hover(s.Background(p.hover)))
	}
	if i == pk.sel && pk.moved {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
	row.OnClick(func() {
		a.post(func() { a.closePluginPicker(m.Index) })
	})
	row.Style(hoverFade)
	row.Children(func() {
		a.pickMark(i == pk.sel)
		if it.icon != nil {
			ui.Icon(it.icon).Style(s.FontSize(14), s.TextColor(p.muted), s.NoShrink(true))
		}
		ui.Column().Style(s.Gap(1), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Baseline)).Children(func() {
				ui.Spans(a.matchSpans(it.Label, 0, m.Positions, p.text)).Style(s.FontSize(13), s.SingleLine(true), s.NoShrink(true))
				if it.Description != "" {
					ui.Text(it.Description).Style(s.FontSize(12), s.TextColor(p.faint), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				}
			})
			if it.Detail != "" {
				ui.Text(it.Detail).Style(s.FontSize(11.5), s.TextColor(p.muted), s.SingleLine(true))
			}
		})
		if it.current {
			ui.Icon(iconCheck).Style(s.FontSize(14), s.TextColor(p.accent), s.NoShrink(true))
		}
	})
}

// namedIcon is the icon a plugin names, of Mayoi's own: a plug for a name
// it does not know.
func namedIcon(name string) *ui.SVG {
	switch strings.ToLower(name) {
	case "check", "done":
		return iconCheck
	case "x", "close":
		return iconX
	case "plus", "add":
		return iconPlus
	case "minus":
		return iconMinus
	case "file":
		return iconFile
	case "code", "file-code":
		return iconFileCode
	case "text", "file-text":
		return iconFileText
	case "folder":
		return iconFolder
	case "search":
		return iconSearch
	case "star":
		return iconStar
	case "info":
		return iconInfo
	case "warning", "alert":
		return iconTriangleAlert
	case "error":
		return iconOctagonAlert
	case "trash", "delete":
		return iconTrash
	case "refresh", "reload":
		return iconRefresh
	case "settings", "gear":
		return iconSettings
	case "terminal":
		return iconTerminal
	case "branch", "git":
		return iconBranch
	case "commit":
		return iconCommit
	case "tag":
		return iconTag
	case "clock", "time":
		return iconClock
	case "lightbulb", "idea":
		return iconLightbulb
	case "sparkles", "ai":
		return iconSparkles
	case "comment", "message":
		return iconComment
	case "copy":
		return iconCopy
	case "external", "link":
		return iconExternal
	case "pencil", "edit":
		return iconPencil
	case "list", "tree":
		return iconListTree
	case "function":
		return iconFunction
	case "hash":
		return iconHash
	case "lock":
		return iconLock
	case "server":
		return iconServer
	case "cloud":
		return iconCloud
	case "send":
		return iconSend
	case "keyboard":
		return iconKeyboard
	case "box", "package":
		return iconBox
	case "braces", "json":
		return iconBraces
	case "download":
		return iconDownload
	case "image":
		return iconImage
	}
	return iconPlug
}
