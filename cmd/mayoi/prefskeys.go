package main

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/keymap"
	"mayoi/internal/settings"
	"mayoi/locales"
)

// keysPane is the keyboard shortcuts of the settings window: every
// command with its keys, which a person changes by pressing new ones.
type keysPane struct {
	w     *prefsWindow
	query string
	// byKeys has the search find the commands of the keys pressed in it,
	// found, rather than those of the text typed.
	byKeys bool
	found  []keymap.Stroke
	// recording is the command whose keys are being pressed, nil for none,
	// and strokes what was pressed of them: two for a chord.
	recording *command
	strokes   []keymap.Stroke
	// filter is which commands show, and lists the place of the list of
	// each; chosen is the command chosen in them, by its ID, which sel is
	// the line of in the list shown.
	filter keyFilter
	chosen string
	// searchH, keysH and listH are the search by text, the search by keys
	// and the list, which the keyboard moves between.
	searchH      *ui.TextInputElement
	keysH, listH ui.Element
	// cached is what the shortcuts show in the frame that last asked.
	cached *keysState
}

// keyFilter is which commands the shortcuts show: all of them, those
// whose keys the person changed, or those whose keys another command has
// too.
type keyFilter int

const (
	keysAll keyFilter = iota
	keysChanged
	keysConflicting
	keyFilters
)

// shows reports whether the filter shows the row.
func (f keyFilter) shows(r keyRow) bool {
	switch f {
	case keysChanged:
		return r.changed()
	case keysConflicting:
		return len(r.others) > 0
	}
	return true
}

// keyGroups are the menus whose commands the shortcuts group, in the
// order of the menu bar, by the prefixes of their commands' IDs.
var keyGroups = []struct {
	label    func() string
	prefixes []string
}{
	{locales.MenuFile, []string{"file.", "remote."}},
	{locales.MenuEdit, []string{"edit.", "markdown."}},
	{locales.MenuSelection, []string{"sel."}},
	{locales.MenuView, []string{"view.", "editor.", "image.", "mermaid."}},
	{locales.MenuGo, []string{"go."}},
	{locales.MenuGit, []string{"git.", "review."}},
	{locales.MenuPlugins, []string{"plugins.", "script."}},
	{locales.MenuAccount, []string{"account."}},
	{locales.MenuHelp, []string{"help."}},
}

// pluginsKeyGroup is the group of the commands of plugins, in keyGroups.
const pluginsKeyGroup = 6

// keyGroup is the group of the command of id, of keyGroups: the last for
// one of no menu.
func keyGroup(id string) int {
	for i, g := range keyGroups {
		if slices.ContainsFunc(g.prefixes, func(p string) bool { return strings.HasPrefix(id, p) }) {
			return i
		}
	}
	if plugins != nil && plugins.reg.CommandPlugin(id) != nil {
		return pluginsKeyGroup
	}
	return len(keyGroups) - 1
}

// keyItem is a line of the list of the shortcuts: the head of a group,
// with how many of its commands show, or a command.
type keyItem struct {
	head  string
	count int
	row   keyRow
}

// key is the identity of the line in the list.
func (it keyItem) key() string {
	if it.head != "" {
		return "head:" + it.head
	}
	return it.row.cmd.id
}

// keyItems are the rows under the heads of their groups, in the order of
// the menus.
func keyItems(rows []keyRow) []keyItem {
	byGroup := make([][]keyRow, len(keyGroups))
	for _, r := range rows {
		g := keyGroup(r.cmd.id)
		byGroup[g] = append(byGroup[g], r)
	}
	var out []keyItem
	for g, rs := range byGroup {
		if len(rs) == 0 {
			continue
		}
		out = append(out, keyItem{head: keyGroups[g].label(), count: len(rs)})
		for _, r := range rs {
			out = append(out, keyItem{row: r})
		}
	}
	return out
}

// keySource is where the keys of a command come from.
type keySource int

const (
	keyNone keySource = iota
	keyDefault
	keyUser
	keyRemoved
)

// keyRow is a command as the shortcuts show it: its keys, where they come
// from, and how many bindings of the file it has with a condition or
// arguments besides.
type keyRow struct {
	cmd    command
	keys   []keymap.Stroke
	source keySource
	more   int
	// others are the labels of the other commands with the same keys.
	others []string
}

// changed reports whether the person changed the row's keys.
func (r keyRow) changed() bool { return r.source == keyUser || r.source == keyRemoved }

// defaultAccel is a command's own shortcut, of its menu or of the view.
func defaultAccel(cmd command) string {
	if cmd.accel != "" {
		return cmd.accel
	}
	return platformAccel(cmd.id, viewKeys[cmd.id])
}

// rows are the commands of a's window with their keys.
func (k *keysPane) rows(a *app) []keyRow {
	km := k.w.m.keys
	var rows []keyRow
	for _, cmd := range a.commands() {
		names := commandNames(cmd.id)
		r := keyRow{cmd: cmd}
		if keys := km.Last(names...); keys != nil {
			r.keys, r.source = keys, keyUser
		} else if st, ok := parseAccel(defaultAccel(cmd)); ok {
			r.keys, r.source = []keymap.Stroke{st}, keyDefault
			if km.Removes(names...) {
				r.keys, r.source = nil, keyRemoved
			}
		} else if keys := chordKeys(cmd.id); keys != nil {
			r.keys, r.source = keys, keyDefault
			if km.Removes(names...) {
				r.keys, r.source = nil, keyRemoved
			}
		}
		if km != nil {
			for _, b := range km.Bindings {
				if !b.Removal() && (b.When != nil || len(b.Args) > 0) && slices.Contains(names, b.Command) {
					r.more++
				}
			}
		}
		rows = append(rows, r)
	}
	// The commands that share their keys.
	byKeys := map[string][]int{}
	for i, r := range rows {
		if len(r.keys) > 0 {
			ks := keymap.KeysString(r.keys)
			byKeys[ks] = append(byKeys[ks], i)
		}
	}
	for _, same := range byKeys {
		if len(same) < 2 {
			continue
		}
		for _, i := range same {
			for _, j := range same {
				if i != j {
					rows[i].others = append(rows[i].others, rows[j].cmd.label)
				}
			}
		}
	}
	return rows
}

// match reports whether the search finds the row.
func (k *keysPane) match(r keyRow) bool {
	if k.byKeys {
		return len(k.found) == 0 || len(r.keys) >= len(k.found) && slices.Equal(r.keys[:len(k.found)], k.found)
	}
	text := strings.ToLower(r.cmd.label + " " + r.cmd.id + " " + keymap.KeysString(r.keys))
	for _, word := range strings.Fields(strings.ToLower(k.query)) {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

func (k *keysPane) view() {
	w := k.w
	if len(w.m.wins) == 0 {
		return
	}
	w.head("keys-head", iconKeyboard, prefSection(prefsShortcuts), func() { k.searchBar() })
	k.filterChips()
	// A page of its own for each filter, which fades in as it is chosen
	// and keeps its place.
	liveOn(func() keyFilter { return k.filter }, func(f keyFilter) {
		fadePage(ui.Column().Key(fmt.Sprintf("keys-page-%d", f)).Style(style.Grow(1), style.MinHeight(0))).Children(func() {
			ui.Show(follow(func() bool { return len(k.state().items) == 0 }), func() {
				live(func() {
					text := locales.KeysNoneFound()
					if k.filter == keysConflicting && k.query == "" && !k.byKeys {
						text = locales.KeysNoConflicts()
					}
					var clear func()
					if k.query != "" || len(k.found) > 0 {
						clear = func() {
							k.query, k.found = "", nil
							w.find()
						}
					}
					w.noneFound(text, clear)
				})
			}, k.list)
		})
	})
}

// keysState is what the shortcuts show in a frame: the lines of the list,
// and how many commands each filter shows.
type keysState struct {
	frame  uint64
	items  []keyItem
	counts [keyFilters]int
}

// state is what the shortcuts show in this frame, found once in it.
func (k *keysPane) state() *keysState {
	now := frameTick().Peek()
	if k.cached != nil && k.cached.frame == now {
		return k.cached
	}
	st := &keysState{frame: now}
	k.cached = st
	if len(k.w.m.wins) == 0 {
		return st
	}
	all := slices.DeleteFunc(k.rows(k.w.m.wins[0].a), func(r keyRow) bool { return !k.match(r) })
	var rows []keyRow
	for _, r := range all {
		for f := range keyFilters {
			if f.shows(r) {
				st.counts[f]++
			}
		}
		if k.filter.shows(r) {
			rows = append(rows, r)
		}
	}
	st.items = keyItems(rows)
	return st
}

// rowOf is the command of id as the shortcuts show it now.
func (k *keysPane) rowOf(id string) (keyRow, bool) {
	for _, it := range k.state().items {
		if it.head == "" && it.row.cmd.id == id {
			return it.row, true
		}
	}
	return keyRow{}, false
}

// searchBar is the search of the shortcuts, by text or by the keys
// pressed, and the button that switches between them.
func (k *keysPane) searchBar() {
	liveOn(func() bool { return k.byKeys }, func(byKeys bool) {
		if byKeys {
			k.keysSearch()
			return
		}
		k.searchH = ui.SearchField(bound(&k.query)).Placeholder(locales.KeysSearch())
		k.searchH.Key("keys-search").Label(locales.KeysSearch()).Style(style.Width(260))
		// Down goes from the search to the commands it found.
		k.searchH.OnShortcut(0, ui.KeyDown, func() { k.listH.Focus() })
	})
	by := ui.ButtonBase().Key("keys-by-keys").Style(style.Width(28), style.Height(28), style.Radius(6), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), hoverFade,
		frameStyle(func() style.Attr {
			if k.byKeys {
				return style.Background(k.w.pal.accent.Alpha(0.16))
			}
			return style.Hover(style.Background(k.w.pal.hover))
		})).
		Label(locales.KeysSearchByKeys()).Tooltip(locales.KeysSearchByKeys()).Selected(follow(func() bool { return k.byKeys }))
	pressPose(by)
	by.Children(func() {
		ui.Icon(iconKeyboard).Style(style.FontSize(14), style.TextColor(follow(func() style.Color {
			if k.byKeys {
				return k.w.pal.accent
			}
			return k.w.pal.muted
		})))
	})
	by.OnClick(func() {
		k.byKeys, k.found = !k.byKeys, nil
		requestFrame()
		// The search of its kind shows once the frame made it.
		ui.Current().Post(func() {
			if k.byKeys {
				k.keysH.Focus()
			} else if k.searchH != nil {
				k.searchH.Focus()
			}
		})
	})
}

// filterChip is the identity of the face under the filter chosen, which
// slides to the one clicked.
type filterChip struct{}

// filterChips choose which commands show, each with how many it shows:
// the face under the one chosen slides to the one clicked, and the
// arrows move the choice while one has the keyboard.
func (k *keysPane) filterChips() {
	labels := [keyFilters]string{locales.KeysFilterAll(), locales.KeysFilterChanged(), locales.KeysFilterConflicts()}
	sel := prefSignal(func() int { return int(k.filter) }, func(i int) {
		k.filter = keyFilter(i)
		requestFrame()
	})
	ui.Row().Key("keys-filters").Style(style.Padding(10, 24), style.Gap(8), style.Align(style.Center), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0),
		style.BorderColor(k.w.pc(func(p *palette) style.Color { return p.border }))).Children(func() {
		chips := ui.SegmentedBase(sel)
		chips.Group.Key("chips").Style(style.Gap(6)).Label(locales.KeysFilter()).Children(func() {
			for f := range keyFilters {
				on := func() bool { return sel.Get() == int(f) }
				chip := chips.Segment().Style(style.Direction(style.Horizontal), style.Height(26), style.Padding(0, 6, 0, 11), style.Gap(7), style.Radius(13), style.Align(style.Center), hoverFade,
					frameStyle(func() style.Attr {
						if on() {
							return style.Attr{}
						}
						return style.Hover(style.Background(k.w.pal.hover))
					})).
					Label(labels[f]).FocusRing(false).Group()
				pressPose(chip)
				chip.Children(func() {
					ui.Show(on, func() {
						ui.Box().Key("face").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Radius(13), style.BorderWidth(1),
							frameStyle(func() style.Attr {
								p := k.w.pal
								a := style.Of(style.Background(p.accent.Alpha(0.10)), style.BorderColor(p.accent.Alpha(0.45)))
								if chip.FocusVisible() {
									a = style.Of(a, style.Shadow(style.BoxShadow{Spread: 3, Color: p.accent.Alpha(0.25)}))
								}
								return a
							}),
							ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionMove, Ease: ui.EaseInOut}, Position: true, Size: true, Colors: true, Shadow: true, Match: filterChip{}}))
					})
					col := frameStyle(func() style.Attr {
						if on() {
							return style.TextColor(k.w.pal.text)
						}
						return style.Of(style.TextColor(k.w.pal.muted), style.GroupHover(style.TextColor(k.w.pal.text)))
					})
					if f == keysConflicting {
						ui.Icon(iconTriangleAlert).Style(style.FontSize(11.5), col, style.NoShrink(true))
					}
					ui.Text(labels[f]).Style(style.FontSize(12), style.FontWeight(500), col, style.SingleLine(true))
					count := func() int { return k.state().counts[f] }
					ui.Text(func() string { tick(); return fmt.Sprint(count()) }).Key("count").Style(style.FontSize(10.5), style.FontWeight(600), style.FontFeatures("tnum"), style.Padding(0, 6), style.Radius(8), style.MinWidth(18), style.TextAlign(style.Center), hoverFade,
						frameStyle(func() style.Attr {
							p := k.w.pal
							col, bg := p.faint, p.text.Alpha(0.07)
							if on() {
								col, bg = p.accent, p.accent.Alpha(0.16)
							}
							if f == keysConflicting && count() > 0 {
								col, bg = p.modifiedFg, p.modified.Alpha(0.16)
							}
							return style.Of(style.TextColor(col), style.Background(bg))
						})).
						ContentTransition(ui.ContentTransition{Numeric: true})
				})
			}
		})
	})
}

// list is the commands under the heads of their menus, whose head stays
// at the top while its commands scroll under it. The keys move the
// choice, Enter changes the keys of the command chosen, Delete takes
// them away, and Left goes back to the sections.
func (k *keysPane) list() {
	w := k.w
	sel := ui.NewSignal(k.chosen)
	ui.Effect(func() {
		tick()
		if k.chosen != sel.Peek() {
			sel.Set(k.chosen)
		}
	})
	ui.Watch(sel.Get, func(v, _ string) {
		if !strings.HasPrefix(v, "head:") && v != k.chosen {
			k.chosen = v
			requestFrame()
		}
	})
	items := follow(func() []keyItem { return k.state().items })
	list := ui.List(items, keyItem.key, func(it keyItem, r ui.ListRow) {
		if it.head != "" {
			k.groupHead(it)
		} else {
			k.row(it.row.cmd.id, r.Element())
		}
	}).Header(func(it keyItem) bool { return it.head != "" }).
		RowLabel(func(it keyItem) string {
			if it.head != "" {
				return ""
			}
			return it.row.cmd.label
		}).
		Select(sel).
		OnActivate(func(it keyItem) {
			if it.head == "" {
				k.record(it.row.cmd)
			}
		}).
		// The list's own marks of the row chosen give way to the pane's,
		// which fade and slide.
		SelectionColor(style.Transparent).
		Style(style.Grow(1), style.Padding(0, 12, 16, 12))
	list.Key("keys-list").Label(prefSection(prefsShortcuts)).FocusRing(false).Ref(&k.listH)
	chosen := func() (keyRow, bool) { return k.rowOf(k.chosen) }
	for _, key := range []ui.Key{ui.KeyBackspace, ui.KeyDelete} {
		k.listH.OnShortcut(0, key, func() {
			if r, ok := chosen(); ok && len(r.keys) > 0 {
				k.removeKeys(r.cmd)
			}
		})
	}
	k.listH.OnShortcut(0, ui.KeyLeft, func() { w.sectionsH.Focus() })
	k.listH.OnShortcut(0, ui.KeyEscape, func() {
		if k.query != "" || len(k.found) > 0 || k.filter != keysAll {
			k.query, k.found, k.filter = "", nil, keysAll
			requestFrame()
		}
	})
}

// groupHead is the head of a menu's commands in the list, with how many
// show: opaque, as the commands scroll under it.
func (k *keysPane) groupHead(it keyItem) {
	faint := style.TextColor(k.w.pc(func(p *palette) style.Color { return p.faint }))
	ui.Row().Key("head").Style(style.Height(34), style.Padding(10, 12, 0, 12), style.Gap(8), style.Align(style.Center),
		style.Background(k.w.pc(func(p *palette) style.Color { return p.editor }))).Children(func() {
		ui.Text(strings.ToUpper(it.head)).Style(style.FontSize(10.5), style.FontWeight(600), style.LetterSpacing(0.7), faint, style.SingleLine(true))
		ui.Text(func() string {
			for _, x := range k.state().items {
				if x.head == it.head {
					return fmt.Sprint(x.count)
				}
			}
			return fmt.Sprint(it.count)
		}).Key("count").Style(style.FontSize(10.5), style.FontFeatures("tnum"), style.SingleLine(true),
			style.TextColor(k.w.pc(func(p *palette) style.Color { return p.faint.Alpha(0.7) }))).
			ContentTransition(ui.ContentTransition{Numeric: true})
		ui.Box().Style(style.Height(1), style.Grow(1), style.Background(k.w.pc(func(p *palette) style.Color { return p.border })))
	})
}

// The widths of the columns of the shortcuts after the command's.
const (
	keysWidth    = 168
	sourceWidth  = 84
	actionsWidth = 84
)

// keysSearch is the search by keys: what is pressed in it finds the
// commands whose keys start so.
func (k *keysPane) keysSearch() {
	box := ui.ButtonBase().Key("keys-search-keys").Style(style.Width(260), style.Height(28), style.Padding(0, 10), style.Gap(6), style.Radius(6), style.Align(style.Center),
		style.Background(style.Palette.Surface), style.BorderWidth(1, 1, 1, 1), popIn,
		style.BorderColor(k.w.pc(func(p *palette) style.Color { return p.accent }))).
		Label(locales.KeysPressToSearch()).Ref(&k.keysH).AutoFocus()
	box.OnInput(func(ev ui.InputEvent) bool {
		switch {
		case ev.Kind == ui.InputText:
			return true
		case ev.Kind != ui.InputKeyDown:
			return false
		case ev.Key == ui.KeyTab && ev.Mods&^ui.Shift == 0:
			// Tab leaves it, as it does any field.
			return false
		case ev.Key == ui.KeyEscape && ev.Mods == 0:
			k.byKeys, k.found = false, nil
			ui.Current().Post(func() {
				if k.searchH != nil {
					k.searchH.Focus()
				}
			})
		case ev.Key == ui.KeyBackspace && ev.Mods == 0:
			k.found = nil
		case keymap.KnownKey(ev.Key):
			k.found = []keymap.Stroke{{Mods: ev.Mods, Key: ev.Key}}
		}
		k.w.invalidate()
		return true
	})
	box.Children(func() {
		ui.Icon(iconKeyboard).Style(style.FontSize(13), style.TextColor(k.w.pc(func(p *palette) style.Color { return p.accent })), style.NoShrink(true))
		live(func() {
			if len(k.found) == 0 {
				ui.Text(locales.KeysPressToSearch()).Style(style.FontSize(12), style.TextColor(k.w.pal.faint), style.SingleLine(true))
				return
			}
			k.caps(k.found, false, false)
		})
	})
}

// caps shows keys as caps, a cap for each key, the strokes of a chord
// apart: large ones for the dialog that takes them, which pop in as they
// are pressed.
func (k *keysPane) caps(keys []keymap.Stroke, large, conflict bool) {
	p := k.w.pal
	edge := p.border
	if conflict {
		edge = p.modifiedFg.Alpha(0.6)
	}
	size, h, minW, gap := float32(11), float32(20), float32(20), float32(3)
	if large {
		size, h, minW, gap = 15, 32, 32, 5
	}
	ui.Row().Style(style.Gap(gap*3), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		for i, st := range keys {
			ui.Row().Key(i).Style(style.Gap(gap), style.Align(style.Center)).Children(func() {
				for j, cap := range accelCaps(st.Accel(), macKeys()) {
					b := ui.Row().Key(j).Style(style.MinWidth(minW), style.Height(h), style.Padding(0, size/2.5), style.Radius(h/5), style.Align(style.Center), style.Justify(style.Center), style.Background(p.surface), style.BorderColor(edge), style.BorderWidth(1, 1, 2, 1))
					if large {
						b.Style(dotPop)
					}
					b.Children(func() {
						ui.Text(cap).Style(style.FontSize(size), style.FontWeight(500), style.TextColor(p.text), style.SingleLine(true))
					})
				}
			})
		}
	})
}

// row is the command of id with its keys, in the list's row el, and the
// buttons that change them: they show as the pointer is over it or it is
// chosen. The command chosen sits on a mark, which rings it while the
// list has the keyboard.
func (k *keysPane) row(id string, el ui.Element) {
	key := fmt.Sprintf("keys-row-%p-%s", k, id)
	var row ui.Element
	row = ui.Row().Key("keys-row-"+id).Style(style.Padding(7, 12), style.Gap(12), style.Radius(7), style.Align(style.Center), hoverFade,
		frameStyle(func() style.Attr {
			if hovered(row, key) && k.chosen != id {
				return style.Background(k.w.pal.hover)
			}
			return style.Background(style.Transparent)
		}))
	row.Children(func() {
		live(func() {
			r, ok := k.rowOf(id)
			if !ok {
				return
			}
			p := k.w.pal
			chosen := k.chosen == id
			hovered := hovered(row, key)
			if chosen {
				mark := ui.Box().Key("mark").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Radius(7))
				if k.listH.FocusWithin() {
					mark.Style(style.Background(p.accent.Alpha(0.12)), style.BorderWidth(1), style.BorderColor(p.accent.Alpha(0.55)))
				} else {
					mark.Style(style.Background(p.active), style.BorderWidth(1), style.BorderColor(style.Transparent))
				}
			}
			ui.Column().Style(style.Gap(2), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
				ui.Text(r.cmd.label).Style(style.FontSize(12.5), style.TextColor(p.text), style.SingleLine(true))
				ui.Text(r.cmd.id).Style(style.Font(k.w.monoFont()), style.FontSize(10.5), style.TextColor(p.faint), style.SingleLine(true))
			})
			ui.Row().Style(style.Width(keysWidth), style.NoShrink(true), style.Gap(6), style.Align(style.Center)).Children(func() {
				if len(r.keys) > 0 {
					k.caps(r.keys, false, len(r.others) > 0)
				} else {
					ui.Text("—").Style(style.FontSize(12), style.TextColor(p.faint))
				}
				if len(r.others) > 0 {
					tip := locales.KeysConflict(strings.Join(r.others, ", "))
					ui.Icon(iconTriangleAlert).Key("conflict").Style(style.FontSize(12), style.TextColor(p.modifiedFg), style.NoShrink(true)).
						Label(tip).Tooltip(tip)
				}
				if r.more > 0 {
					ui.Text(locales.KeysMore(r.more)).Style(style.FontSize(10.5), style.TextColor(p.faint), style.SingleLine(true)).
						Tooltip(locales.KeysMoreTip())
				}
			})
			ui.Row().Style(style.Width(sourceWidth), style.NoShrink(true)).Children(func() {
				switch r.source {
				case keyDefault:
					ui.Text(locales.KeysDefault()).Style(style.FontSize(11.5), style.TextColor(p.faint), style.SingleLine(true))
				case keyUser:
					k.pill(locales.KeysUser(), p.accent)
				case keyRemoved:
					k.pill(locales.KeysRemoved(), p.modifiedFg)
				}
			})
			ui.Row().Style(style.Width(actionsWidth), style.NoShrink(true), style.Gap(2), style.Justify(style.End)).Children(func() {
				if !hovered && !chosen {
					return
				}
				k.action("change:"+r.cmd.id, iconPencil, locales.KeysChange(), true, func() { k.record(r.cmd) })
				k.action("remove:"+r.cmd.id, iconMinus, locales.KeysRemove(), len(r.keys) > 0, func() { k.removeKeys(r.cmd) })
				k.action("reset:"+r.cmd.id, iconUndo, locales.KeysReset(), r.changed(), func() { k.resetKeys(r.cmd) })
			})
		})
	})
}

// pill is where the keys of a row come from, when they are the person's,
// in col.
func (k *keysPane) pill(text string, col style.Color) {
	ui.Text(text).Key("pill").Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(col), style.Padding(1, 7), style.Radius(9), style.Background(col.Alpha(0.14)), style.SingleLine(true))
}

// action is a button of a row of the shortcuts.
func (k *keysPane) action(key string, icon *ui.SVG, label string, on bool, fn func()) {
	p := k.w.pal
	b := ui.ButtonBase().Key("keys-"+key).Style(style.Width(24), style.Height(24), style.Radius(5), style.Align(style.Center), style.Justify(style.Center)).
		Label(label).Tooltip(label).Disabled(!on)
	if on {
		b.Style(style.Hover(style.Background(p.surfaceHover)))
	}
	pressPose(b)
	b.Children(func() {
		col := p.muted
		if !on {
			col = p.faint.Alpha(0.5)
		}
		ui.Icon(icon).Style(style.FontSize(12.5), style.TextColor(col))
	})
	b.OnClick(func() {
		if on {
			fn()
		}
	})
}

// record starts taking the keys pressed as the new keys of cmd.
func (k *keysPane) record(cmd command) {
	k.recording, k.strokes = &cmd, nil
	k.w.invalidate()
}

// stroke takes a key pressed for the command recording: a third starts
// the keys again.
func (k *keysPane) stroke(s keymap.Stroke) {
	if len(k.strokes) >= 2 {
		k.strokes = nil
	}
	k.strokes = append(k.strokes, s)
	k.w.invalidate()
}

// recordAccel takes the shortcut of command id of the menus as a key
// pressed while the keys are recorded, as the menus of macOS take their
// shortcuts before the window: it reports whether it took it.
func (k *keysPane) recordAccel(id string) bool {
	if k.recording == nil || len(k.w.m.wins) == 0 {
		return false
	}
	for _, cmd := range k.w.m.wins[0].a.commands() {
		if cmd.id == id {
			if st, ok := parseAccel(k.w.m.wins[0].a.menuAccel(cmd)); ok {
				k.stroke(st)
				return true
			}
		}
	}
	return false
}

// conflicts are the other commands whose keys are those pressed.
func (k *keysPane) conflicts() []string {
	if k.recording == nil || len(k.strokes) == 0 || len(k.w.m.wins) == 0 {
		return nil
	}
	var out []string
	for _, r := range k.rows(k.w.m.wins[0].a) {
		if r.cmd.id != k.recording.id && slices.Equal(r.keys, k.strokes) {
			out = append(out, r.cmd.label)
		}
	}
	return out
}

// recordView is the dialog that takes the keys pressed for a command,
// while one is recorded. It fades in, growing a little to its size, as it
// shows.
func (k *keysPane) recordView() {
	ui.Show(follow(func() bool { return k.recording != nil }), func() {
		cmd := *k.recording
		done := func(save bool) {
			if save && len(k.strokes) > 0 {
				k.setKeys(cmd, k.strokes)
			}
			k.recording, k.strokes = nil, nil
			// Back to the command, in the list.
			k.chosen = cmd.id
			k.listH.Focus()
			requestFrame()
		}
		in := ui.NewAnimated(0, ui.Animation{Duration: motionShow, Ease: ui.EaseOut})
		in.Set(1)
		ui.Overlay(func() {
			back := ui.Column().Key("keys-record-back").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Bottom(0), style.Align(style.Center), style.Justify(style.Center),
				style.Background(func() style.Color { return dialogDim(in.Get()) })).Modal()
			back.Children(func() {
				box := ui.Column().Key("keys-record").Style(style.Width(440), style.MaxWidth(style.Percent(92)), style.Padding(22), style.Gap(16), style.Radius(12), style.Background(style.Palette.Surface), style.BorderWidth(1),
					style.BorderColor(follow(func() style.Color { return k.w.pal.floatBorder(true, k.w.m.s.Theme) })),
					style.Dynamic(func() style.Attr {
						v := in.Get()
						return style.Of(style.Opacity(v), style.Scale(0.96+0.04*v))
					})).Role(ui.RoleDialog).Label(locales.KeysRecordTitle(cmd.label)).Focusable().AutoFocus().FocusRing(false)
				k.w.pal.floatShadow(box, true)
				box.OnInput(func(ev ui.InputEvent) bool {
					switch {
					case ev.Kind == ui.InputText:
						return true
					case ev.Kind != ui.InputKeyDown:
						return false
					case ev.Key == ui.KeyEscape && ev.Mods == 0:
						done(false)
					case ev.Key == ui.KeyEnter && ev.Mods == 0:
						done(true)
					case ev.Key == ui.KeyBackspace && ev.Mods == 0:
						k.strokes = nil
					case keymap.KnownKey(ev.Key):
						k.stroke(keymap.Stroke{Mods: ev.Mods, Key: ev.Key})
					}
					k.w.invalidate()
					return true
				})
				box.Children(func() {
					live(func() { k.recordContent(cmd, done) })
				})
			})
		})
	})
}

// recordContent is what the dialog that takes the keys of cmd shows, as
// the frame has them: the keys pressed, the commands that have them too,
// and its buttons, which done closes it with.
func (k *keysPane) recordContent(cmd command, done func(save bool)) {
	p := k.w.pal
	others := k.conflicts()
	ui.Column().Style(style.Gap(4)).Children(func() {
		ui.Text(locales.KeysRecordTitle(cmd.label)).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.text))
		ui.Text(cmd.id).Style(style.Font(k.w.monoFont()), style.FontSize(11), style.TextColor(p.faint), style.SingleLine(true))
	})
	// The keys pressed, in a well whose edge turns as they are another
	// command's.
	edge := p.accent
	if len(others) > 0 {
		edge = p.modifiedFg
	}
	ui.Row().Key("keys-record-keys").Style(style.Height(68), style.Radius(10), style.Align(style.Center), style.Justify(style.Center), style.Background(p.text.Alpha(0.04)), style.BorderWidth(1), style.BorderColor(edge.Alpha(0.7))).Children(func() {
		if len(k.strokes) == 0 {
			ui.Text(locales.KeysPress()).Key("press").Style(style.FontSize(13), style.TextColor(p.faint))
			return
		}
		k.caps(k.strokes, true, len(others) > 0)
	})
	if len(others) > 0 {
		ui.Row().Key("keys-record-conflict").Style(style.Gap(8), style.Padding(8, 10), style.Radius(7), style.Background(p.modified.Alpha(0.12)), style.Align(style.Center)).Children(func() {
			ui.Icon(iconTriangleAlert).Style(style.FontSize(13), style.TextColor(p.modifiedFg), style.NoShrink(true))
			ui.Text(locales.KeysConflict(strings.Join(others, ", "))).Style(style.FontSize(11.5), style.TextColor(p.text), style.Grow(1), style.Shrink(1))
		})
	}
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Text(locales.KeysRecordHint()).Style(style.FontSize(11), style.LineHeight(1.4), style.TextColor(p.muted), style.Grow(1), style.Shrink(1))
		ui.Button(locales.ButtonCancel()).Key("keys-record-cancel").Style(style.NoShrink(true)).OnClick(func() {
			done(false)
		})
		ui.PrimaryButton(locales.KeysSave()).Key("keys-record-save").Style(style.NoShrink(true)).Disabled(len(k.strokes) == 0).OnClick(func() {
			done(true)
		})
	})
}

// unconditional reports whether an entry of the file binds, or takes
// away, the keys of one of names without a condition or arguments.
func unconditional(e keymap.Entry, names []string) bool {
	return e.When == "" && len(e.Args) == 0 && slices.Contains(names, strings.TrimPrefix(e.Command, "-"))
}

// defaultRemoval is the entry that takes cmd's own shortcut away, false
// when it has none.
func defaultRemoval(cmd command) (keymap.Entry, bool) {
	st, ok := parseAccel(defaultAccel(cmd))
	if !ok {
		return keymap.Entry{}, false
	}
	return keymap.Entry{Key: st.String(), Command: "-" + cmd.id}, true
}

// setKeys gives cmd the keys in keybindings.json, in place of those it
// had, its own shortcut taken away.
func (k *keysPane) setKeys(cmd command, keys []keymap.Stroke) {
	names := commandNames(cmd.id)
	var add []keymap.Entry
	if rm, ok := defaultRemoval(cmd); ok && rm.Key != keymap.KeysString(keys) {
		add = append(add, rm)
	}
	add = append(add, keymap.Entry{Key: keymap.KeysString(keys), Command: cmd.id})
	k.edit(func(e keymap.Entry) bool { return unconditional(e, names) }, add)
}

// removeKeys takes cmd's keys away, with a toast that undoes it.
func (k *keysPane) removeKeys(cmd command) {
	var add []keymap.Entry
	if rm, ok := defaultRemoval(cmd); ok {
		add = append(add, rm)
	}
	k.replaceKeys(cmd, add, locales.KeysWereRemoved(cmd.label))
}

// resetKeys gives cmd its own shortcut back, with a toast that undoes it.
func (k *keysPane) resetKeys(cmd command) {
	k.replaceKeys(cmd, nil, locales.KeysWereReset(cmd.label))
}

// replaceKeys puts add in place of the entries that bind, or take away,
// cmd's keys without a condition, and shows message with Undo, which puts
// those entries back.
func (k *keysPane) replaceKeys(cmd command, add []keymap.Entry, message string) {
	names := commandNames(cmd.id)
	var had []keymap.Entry
	if !k.edit(func(e keymap.Entry) bool {
		if unconditional(e, names) {
			had = append(had, e)
			return true
		}
		return false
	}, add) {
		return
	}
	k.w.undoable("keys:"+cmd.id, message, func() {
		k.edit(func(e keymap.Entry) bool { return unconditional(e, names) }, had)
	})
}

// edit changes keybindings.json, as keymap.Edit does, and applies it at
// once. It reports whether it did.
func (k *keysPane) edit(drop func(keymap.Entry) bool, add []keymap.Entry) bool {
	m := k.w.m
	path := keymap.Path(m.s.Path())
	if path == "" {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		k.w.errors = append(k.w.errors, err.Error())
		return false
	}
	out, err := keymap.Edit(data, drop, add)
	if err != nil {
		k.w.errors = append(k.w.errors, locales.KeysCouldNotEdit(err.Error()))
		return false
	}
	if err := settings.WriteFile(path, out); err != nil {
		k.w.errors = append(k.w.errors, locales.FailSave(path, err.Error()))
		return false
	}
	km, err := keymap.Parse(out)
	if len(m.wins) == 0 {
		if err == nil {
			m.keys = km
		}
	} else {
		m.reloadKeys(km, err)
	}
	k.w.invalidate()
	return true
}
