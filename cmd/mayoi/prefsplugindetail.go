package main

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/plugin"
	"mayoi/internal/settings"
	"mayoi/locales"
)

// The details of a plugin, which open in place of the Plugins page's list
// as its row is clicked: its head, how it is doing, what it adds to
// Mayoi, its settings, and what it logged last.

// pluginInfo is what the details of a plugin show of it: what it adds,
// worked out as they open or the plugins change, and how it is doing,
// read again every pluginHealthEvery while they show, not as each frame
// draws.
type pluginInfo struct {
	name     string
	gen      uint64
	groups   []contribGroup
	settings []string

	// at is when the health and the log were read last.
	at                         time.Time
	mem, cpu, started, crashes string
	// log is the plugin's last lines as they show, of logN lines in all,
	// the last at logLast, in the colors of logPal; follow scrolls to the
	// end as new lines come while the end shows.
	log        []ui.Span
	logN       int
	logLast    time.Time
	logPal     *palette
	logScroll  scrollState
	follow     bool
	logReadFor string
}

// contribGroup is a kind of what a plugin adds, as its commands, and
// each it adds of it.
type contribGroup struct {
	key, title string
	icon       *ui.SVG
	rows       []contribRow
}

// contribRow is a thing a plugin adds: its name, what tells it apart, in
// the code's font when mono, and its keys, as caps, or a word of it.
type contribRow struct {
	title, detail string
	mono          bool
	caps          []string
	tag           string
}

// pluginHealthEvery is how often the details read how the plugin is
// doing, while they show: often enough to watch it, seldom enough to
// cost nothing.
const pluginHealthEvery = time.Second

// pluginLogLines is how many of its last lines the details of a plugin
// show of its log.
const pluginLogLines = 40

// pageSlide is how far a page of the Plugins page slides in from as it
// shows: the details from the end, the list back from the start.
const pageSlide = 20

// slideIn brings a page in from dx along the line as it fades in, the
// other way right to left.
func slideIn(e ui.Element, dx float32) ui.Element {
	c := ui.Current()
	if c.Direction() == ui.RightToLeft {
		dx = -dx
	}
	return e.Style(style.Enter(style.Opacity(0), style.X(dx)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionMove, Ease: ui.EaseOut}, Opacity: true, Pose: true}))
}

// openDetail shows the details of the plugin of name in place of the
// list.
func (w *prefsWindow) openDetail(name string) {
	pg := &w.plugins
	pg.detail, pg.back, pg.confirm = name, false, ""
	pg.info = pluginInfo{}
	w.invalidate()
}

// closeDetail goes back from the details to the list, where it was.
func (w *prefsWindow) closeDetail() {
	pg := &w.plugins
	pg.detail, pg.back, pg.confirm = "", true, ""
	pg.info = pluginInfo{}
	w.invalidate()
}

// detailInfo is what the details of it show, worked out anew as they
// open and as the plugins change.
func (w *prefsWindow) detailInfo(it *pluginItem) *pluginInfo {
	pg := &w.plugins
	d := &pg.info
	if d.name == it.Name && d.gen == pg.gen {
		return d
	}
	keys := make([]string, 0, len(it.Contributes.Settings))
	for k := range it.Contributes.Settings {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	*d = pluginInfo{name: it.Name, gen: pg.gen, groups: contribGroups(it.Plugin, i18n.Locale()), settings: keys, follow: true}
	return d
}

// contribGroups are what a plugin adds, by kind, in the language of tag:
// the kinds it adds none of left out.
func contribGroups(pl *plugin.Plugin, tag string) []contribGroup {
	ct := &pl.Contributes
	var out []contribGroup
	add := func(key, title string, icon *ui.SVG, rows []contribRow) {
		if len(rows) > 0 {
			out = append(out, contribGroup{key, title, icon, rows})
		}
	}
	titles := map[string]string{}
	var rows []contribRow
	for _, cmd := range ct.Commands {
		title := cmd.TitleIn(tag)
		titles[cmd.ID] = title
		r := contribRow{title: title, detail: cmd.ID, mono: false}
		for _, k := range ct.Keybindings {
			if st, ok := pluginStroke(k); ok && k.Command == cmd.ID {
				r.caps = accelCaps(st.Accel(), macKeys())
				break
			}
		}
		rows = append(rows, r)
	}
	add("commands", locales.PluginsCommands(), iconCommand, rows)

	rows = nil
	for _, where := range slices.Sorted(func(yield func(string) bool) {
		for k := range ct.Menus {
			if !yield(k) {
				return
			}
		}
	}) {
		for _, mc := range ct.Menus[where] {
			title := titles[mc.Command]
			if title == "" {
				title = mc.Command
			}
			rows = append(rows, contribRow{title: title, detail: where})
		}
	}
	add("menus", locales.PluginsMenus(), iconMenu, rows)

	rows = nil
	for _, si := range ct.StatusItems {
		align := si.Align
		if align == "" {
			align = "right"
		}
		rows = append(rows, contribRow{title: si.ID, mono: true, tag: align})
	}
	add("status", locales.PluginsStatusItems(), iconRows, rows)

	rows = nil
	for _, v := range ct.Views {
		where := v.Location
		if where == "" {
			where = "sidebar"
		}
		rows = append(rows, contribRow{title: v.Title, detail: v.ID, tag: where})
	}
	add("views", locales.PluginsViews(), iconSidebar, rows)

	rows = nil
	for _, th := range ct.Themes {
		r := contribRow{title: th.Label, detail: th.ID}
		if th.Dark {
			r.tag = prefOption("appearance", "dark")
		}
		rows = append(rows, r)
	}
	add("themes", locales.PluginsThemes(), iconPalette, rows)

	rows = nil
	for _, th := range ct.IconThemes {
		rows = append(rows, contribRow{title: th.Label, detail: th.ID})
	}
	add("iconThemes", locales.PluginsIconThemes(), iconImage, rows)

	rows = nil
	for _, l := range ct.Languages {
		rows = append(rows, contribRow{title: l.ID, mono: true, detail: strings.Join(append(slices.Clone(l.Extensions), l.Filenames...), "  ")})
	}
	add("languages", locales.PluginsLanguages(), iconBraces, rows)

	rows = nil
	for _, sn := range ct.Snippets {
		lang := sn.Language
		if lang == "*" {
			lang = locales.PluginsEveryLanguage()
		}
		rows = append(rows, contribRow{title: lang, detail: sn.Path})
	}
	add("snippets", locales.PluginsSnippets(), iconFileCode, rows)

	rows = nil
	for _, f := range ct.Formatters {
		title := f.Title
		if title == "" {
			title = f.ID
		}
		rows = append(rows, contribRow{title: title, detail: strings.Join(f.Languages, ", ")})
	}
	add("formatters", locales.PluginsFormatters(), iconWrap, rows)

	rows = nil
	for _, s := range ct.LanguageServers {
		rows = append(rows, contribRow{title: s.ID, mono: true, detail: strings.Join(append([]string{s.Command}, s.Args...), " "),
			tag: strings.Join(s.Languages, ", ")})
	}
	add("servers", locales.PluginsLanguageServers(), iconServer, rows)
	return out
}

// refresh reads how the plugin is doing, and its last lines.
func (w *prefsWindow) refresh(d *pluginInfo, pl *plugin.Plugin) {
	st := pl.Stats()
	d.mem, d.cpu, d.started, d.crashes = "—", "—", "—", strconv.Itoa(st.Crashes)
	if st.Memory > 0 {
		d.mem = fmt.Sprintf("%.1f MiB", float64(st.Memory)/(1<<20))
	}
	if st.CPU > 0 {
		d.cpu = shortDuration(st.CPU)
	}
	if st.ActivatedIn > 0 {
		d.started = shortDuration(st.ActivatedIn)
	}
	logs := pl.Logs()
	n := len(logs)
	var last time.Time
	if n > 0 {
		last = logs[n-1].Time
	}
	if n == d.logN && last.Equal(d.logLast) && d.logPal == w.pal && d.logReadFor == pl.Name {
		return
	}
	d.logN, d.logLast, d.logPal, d.logReadFor = n, last, w.pal, pl.Name
	p := w.pal
	font := w.monoFont()
	d.log = d.log[:0]
	for i, l := range logs[max(0, n-pluginLogLines):] {
		lvl := p.faint
		switch l.Level {
		case "error":
			lvl = p.dangerFg
		case "warn":
			lvl = p.modifiedFg
		case "info":
			lvl = p.muted
		}
		end := "\n"
		if i == min(n, pluginLogLines)-1 {
			end = ""
		}
		d.log = append(d.log,
			ui.Span{Text: l.Time.Format("15:04:05") + "  ", Style: style.Of(style.Font(font), style.FontSize(11.5), style.TextColor(p.faint))},
			ui.Span{Text: fmt.Sprintf("%-5s ", l.Level), Style: style.Of(style.Font(font), style.FontSize(11.5), style.TextColor(lvl))},
			ui.Span{Text: l.Message + end, Style: style.Of(style.Font(font), style.FontSize(11.5), style.TextColor(p.text))})
	}
	// New lines show as they come, while the end of the log shows.
	if d.follow || d.logScroll.Y >= d.logScroll.MaxY-2 {
		d.logScroll.Y = math.MaxFloat32
	}
	d.follow = false
}

// shortDuration is a while as the details of a plugin show it: in
// milliseconds below a second.
func shortDuration(d time.Duration) string {
	switch {
	case d < time.Second:
		return fmt.Sprintf("%d ms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.2f s", d.Seconds())
	}
	return d.Round(time.Second).String()
}

// pluginDetail is the details of the plugin of name, in place of the
// Plugins page's list: Esc or the back button goes back to it.
func (w *prefsWindow) pluginDetail(name string) {
	pg := &w.plugins
	item := func() (*pluginItem, bool) {
		items := w.pluginItems()
		for i := range items {
			if items[i].Name == name {
				return &items[i], true
			}
		}
		return nil, false
	}
	it, ok := item()
	if !ok {
		return
	}
	pl := it.Plugin
	// Esc takes back the removal it asks for first, then goes back.
	ui.Shortcut(0, ui.KeyEscape, func() {
		if pg.confirm == pl.Name {
			pg.confirm = ""
			requestFrame()
		} else {
			w.closeDetail()
		}
	})
	w.detailHead(pl)
	info := func() *pluginInfo {
		it, ok := item()
		if !ok {
			return &pg.info
		}
		return w.detailInfo(it)
	}
	// How it is doing is read every pluginHealthEvery while the details
	// show, and not once they don't.
	live(func() {
		c := ui.Current()
		d := info()
		if now := c.Now(); now.Sub(d.at) >= pluginHealthEvery {
			w.refresh(d, pl)
			d.at = now
			frameAfter(pluginHealthEvery)
		} else {
			frameAfter(pluginHealthEvery - now.Sub(d.at))
		}
	})
	ui.ScrollView().Key("prefs-rows-plugin-"+pl.Name).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		slideIn(ui.Column().Key("prefs-page-plugin-"+pl.Name).Style(style.Padding(20, 28, 32, 28), style.Gap(10), style.AlignSelf(style.Center), style.Width(style.Percent(
			100)), style.MaxWidth(prefsPageWidth)), pageSlide).Children(func() {
			w.detailCard(it)
			if pl.HasCode() || pl.Script {
				live(func() {
					w.sectionLabel("plugin-health-head", locales.PluginsHealth(), 0)
					w.healthCard(info())
				})
			}
			live(func() {
				d := info()
				n := 0
				for _, g := range d.groups {
					n += len(g.rows)
				}
				w.sectionLabel("plugin-adds-head", locales.PluginsContributes(), n)
				w.card("plugin-adds", func() {
					if len(d.groups) == 0 {
						w.emptyState("adds-none", iconBox, locales.PluginsContributesNone())
					}
					for i := range d.groups {
						w.contribGroup(&d.groups[i], i > 0)
					}
				})
			})
			if keys := info().settings; len(keys) > 0 || len(pl.Contributes.LanguageServers) > 0 {
				live(func() { w.sectionLabel("plugin-settings-head", locales.PluginsSettings(), 0) })
				w.card("plugin-settings", func() { w.detailSettings(pl, keys) })
			}
			w.logCard(pl, info)
		})
	})
}

// detailHead is the head of the details: the way back to the list, and
// the plugin's name after it.
func (w *prefsWindow) detailHead(pl *plugin.Plugin) {
	ui.Row().Key("prefs-head").Style(style.Height(56), style.Padding(0, 20, 0, 16), style.Gap(6), style.Align(style.Center), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0),
		style.BorderColor(w.pc(func(p *palette) style.Color { return p.border }))).Children(func() {
		back := ui.ButtonBase().Key("plugin-back").Style(style.Padding(4, 10, 4, 6), style.Gap(6), style.Radius(7), style.Align(style.Center), style.NoShrink(true), hoverFade,
			frameStyle(func() style.Attr { return style.Hover(style.Background(w.pal.hover)) })).
			Label(locales.PluginsBack()).Tooltip(locales.PluginsBack()).Group()
		pressPose(back)
		back.Children(func() {
			ui.Box().Key("icon").Style(style.Width(22), style.Height(22), style.Radius(6), style.NoShrink(true), style.Justify(style.Center), style.Align(style.Center),
				style.Background(w.pc(func(p *palette) style.Color { return p.accent.Alpha(0.14) }))).Children(func() {
				ui.Icon(iconChevronLeft).Style(style.FontSize(13), style.TextColor(w.pc(func(p *palette) style.Color { return p.accent })))
			})
			ui.Text(prefSection(settings.CatPlugins)).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true), hoverFade, frameStyle(func() style.Attr {
				return style.Of(style.TextColor(w.pal.muted), style.GroupHover(style.TextColor(w.pal.text)))
			}))
		})
		back.OnClick(func() {
			w.closeDetail()
		})
		ui.Icon(iconChevronRight).Style(style.FontSize(12), style.TextColor(w.pc(func(p *palette) style.Color { return p.faint })), style.NoShrink(true))
		fadeIn(ui.Text(pl.Title()).Key("title-"+pl.Name).Style(style.FontSize(16), style.FontWeight(600), style.TextColor(w.pc(func(p *palette) style.Color { return p.text })),
			style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Margin(0, 0, 0, 4)))
	})
}

// detailCard is the head of the details of a plugin: its tile, name,
// version and where it came from, how it is doing, Update and Remove,
// and its switch.
func (w *prefsWindow) detailCard(it *pluginItem) {
	pg := &w.plugins
	pl := it.Plugin
	w.card("plugin-detail", func() {
		ui.Column().Style(style.Padding(18, 20), style.Gap(12)).Children(func() {
			ui.Row().Style(style.Gap(16), style.Align(style.Start)).Children(func() {
				live(func() {
					p := w.pal
					st := pl.Stats()
					var glyph *ui.SVG
					if pl.Script {
						glyph = iconFileCode
					}
					w.tileOf(it.initial, glyph, !st.Disabled, 52)
					ui.Column().Style(style.Gap(4), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
						ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(2, 0, 0, 0)).Children(func() {
							ui.Text(pl.Title()).Key("title").Style(style.FontSize(17), style.FontWeight(600), style.TextColor(p.text), style.Shrink(1), style.SingleLine(true))
							if pl.Version != "" {
								w.pill("version", pl.Version, p.muted, true)
							}
							if it.fromGit && plugins.updateWaits(pl.Name) {
								w.pill("update-waits", locales.PluginsUpdateWaits(), p.accent, false)
							}
						})
						if pl.Description != "" {
							ui.Text(pl.Description).Style(style.FontSize(12.5), style.LineHeight(1.45), style.TextColor(p.muted)).Selectable()
						}
						state, dot := w.pluginState(st)
						ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Padding(2, 0, 0, 0), style.Wrap(true)).Children(func() {
							ui.Box().Key("dot").Style(style.Width(6), style.Height(6), style.Radius(3), style.NoShrink(true), style.Background(dot))
							ui.Text(state).Style(style.FontSize(11.5), style.TextColor(p.muted), style.SingleLine(true), style.NoShrink(true))
							ui.Text("·").Style(style.FontSize(11.5), style.TextColor(p.faint))
							ui.Text(pl.Name).Style(style.Font(w.monoFont()), style.FontSize(11), style.TextColor(p.faint), style.SingleLine(true), style.NoShrink(true)).Selectable()
							ui.Text("·").Style(style.FontSize(11.5), style.TextColor(p.faint))
							ui.Text(it.source).Style(style.FontSize(11.5), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
							if pl.Author != "" {
								ui.Text("·").Style(style.FontSize(11.5), style.TextColor(p.faint))
								ui.Text(locales.PluginsBy(pl.Author)).Style(style.FontSize(11.5), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
							}
						})
					})
				})
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true), style.MinHeight(30)).Children(func() {
					live(func() {
						busy := pg.busy != ""
						if it.fromGit && !pl.Bundled {
							b := ui.Button(locales.PluginsUpdate()).Key("update").Style(style.FontSize(12), style.Padding(3, 10)).Disabled(busy)
							pressPose(b)
							b.OnClick(func() {
								w.updatePlugin(pl.Name)
								requestFrame()
							})
						}
						if !pl.Bundled && !pl.Script {
							b := ui.Button(locales.PluginsRemove()).Key("remove").Style(style.FontSize(12), style.Padding(3, 10)).Disabled(busy)
							if !busy {
								b.Style(style.TextColor(w.pal.dangerFg))
							}
							pressPose(b)
							b.OnClick(func() {
								if !busy {
									pg.confirm = pl.Name
									requestFrame()
								}
							})
						}
					})
					w.pluginSwitch(pl).Style(style.Margin(0, 0, 0, 4))
				})
			})
			live(func() {
				if st := pl.Stats(); st.Err != "" {
					w.note("plugin-err", iconOctagonAlert, w.pal.dangerFg, st.Err, nil)
				}
				w.busyLine(pl.Name, 0)
				w.errNote(pl.Name, 0)
				if pg.confirm == pl.Name {
					w.confirmRemove(pl, 0)
				}
			})
		})
	})
}

// healthCard is how the plugin is doing: what it holds, how long it ran
// and took to start, and how often it stopped.
func (w *prefsWindow) healthCard(d *pluginInfo) {
	p := w.pal
	w.card("plugin-health", func() {
		ui.Row().Style(style.Align(style.Stretch)).Children(func() {
			for i, cell := range [...]struct{ key, label, value string }{
				{"memory", locales.PluginsMemory(), d.mem},
				{"cpu", locales.PluginsCPU(), d.cpu},
				{"started", locales.PluginsStartedIn(), d.started},
				{"crashes", locales.PluginsCrashes(), d.crashes},
			} {
				box := ui.Column().Key(cell.key).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Padding(12, 16, 14, 16), style.Gap(5))
				if i > 0 {
					border := p.border
					box.Draw(func(pt *ui.Painter, r ui.Rect) { pt.Fill(ui.Rect{X: r.X, Y: r.Y + 12, W: 1, H: r.H - 24}, border, 0) })
				}
				box.Children(func() {
					ui.Text(cell.label).Style(style.FontSize(11), style.TextColor(p.faint), style.SingleLine(true))
					col := p.text
					if cell.key == "crashes" && cell.value != "0" {
						col = p.dangerFg
					}
					ui.Text(cell.value).Key("value").Style(style.FontSize(16), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(col), style.SingleLine(true)).
						ContentTransition(ui.ContentTransition{Numeric: true})
				})
			}
		})
	})
}

// contribGroup is a kind of what the plugin adds, under its name, with
// the rule above it unless it is the first.
func (w *prefsWindow) contribGroup(g *contribGroup, rule bool) {
	p := w.pal
	col := ui.Column().Key("adds-" + g.key).Style(style.Padding(12, 0, 8, 0))
	if rule {
		border := p.border
		col.Draw(func(pt *ui.Painter, r ui.Rect) { pt.Fill(ui.Rect{X: r.X + 16, Y: r.Y, W: r.W - 32, H: 1}, border, 0) })
	}
	col.Children(func() {
		ui.Row().Style(style.Padding(0, 16, 4, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Icon(g.icon).Style(style.FontSize(13), style.TextColor(p.muted), style.NoShrink(true))
			ui.Text(g.title).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(p.text), style.SingleLine(true))
			ui.Text(strconv.Itoa(len(g.rows))).Style(style.FontSize(11), style.FontFeatures("tnum"), style.TextColor(p.faint))
		})
		for i := range g.rows {
			w.contribRow(i, &g.rows[i])
		}
	})
}

// contribIndent is how far the things a plugin adds start in, under the
// name of their kind.
const contribIndent = 16 + 13 + 8

// contribRow is a thing the plugin adds: its name, what tells it apart,
// and its keys or a word of it at the end.
func (w *prefsWindow) contribRow(i int, r *contribRow) {
	p := w.pal
	ui.Row().Key(i).Style(style.Padding(5, 16, 5, contribIndent), style.Gap(10), style.Align(style.Center)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Baseline), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
			t := ui.Text(r.title).Style(style.FontSize(12.5), style.TextColor(p.text), style.SingleLine(true), style.NoShrink(true), style.MaxWidth(320))
			if r.mono {
				t.Style(style.Font(w.monoFont())).Style(style.FontSize(12))
			}
			if r.detail != "" {
				ui.Text(r.detail).Style(style.Font(w.monoFont()), style.FontSize(11), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			}
		})
		if len(r.caps) > 0 {
			w.caps(r.caps)
		}
		if r.tag != "" {
			w.pill("tag", r.tag, p.muted, false)
		}
	})
}

// caps shows a shortcut as caps, a cap for each key, as the Keyboard
// Shortcuts page does.
func (w *prefsWindow) caps(caps []string) {
	p := w.pal
	ui.Row().Key("caps").Style(style.Gap(3), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		for j, cap := range caps {
			ui.Row().Key(j).Style(style.MinWidth(20), style.Height(20), style.Padding(0, 4.5), style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Background(p.surface), style.BorderColor(p.border), style.BorderWidth(1, 1, 2, 1)).Children(func() {
				ui.Text(cap).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(p.text), style.SingleLine(true))
			})
		}
	})
}

// detailSettings are the plugin's settings, a row each, as the
// preferences show theirs.
func (w *prefsWindow) detailSettings(pl *plugin.Plugin, keys []string) {
	text := style.TextColor(w.pc(func(p *palette) style.Color { return p.text }))
	muted := style.TextColor(w.pc(func(p *palette) style.Color { return p.muted }))
	mono := style.Font(follow(w.monoFont))
	for i, k := range keys {
		def := pl.Contributes.Settings[k]
		row := ui.Row().Key("set-"+k).Style(style.Padding(12, 16), style.Gap(12), style.Align(style.Center))
		w.rowHover(row, i > 0)
		row.Children(func() {
			ui.Column().Style(style.Gap(3), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
				ui.Text(k).Style(mono, style.FontSize(12), text)
				if def.Description != "" {
					ui.Text(def.Description).Style(style.FontSize(12), style.LineHeight(1.4), muted)
				}
			})
			ui.Row().Style(style.NoShrink(true)).Children(func() {
				w.pluginSettingControl(pl.Name, k, def, func() json.RawMessage { return plugins.reg.Settings(pl)[k] })
			})
		})
	}
	// Each server's initializationOptions, which settings.json sets by
	// the server's id.
	for i, sc := range pl.Contributes.LanguageServers {
		row := ui.Row().Key("init-"+sc.ID).Style(style.Padding(12, 16), style.Gap(12), style.Align(style.Center))
		w.rowHover(row, len(keys)+i > 0)
		row.Children(func() {
			ui.Column().Style(style.Gap(3), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
				ui.Text("initializationOptions").Style(mono, style.FontSize(12), text)
				ui.Text(locales.PluginsInitOptions(sc.ID)).Style(style.FontSize(12), style.LineHeight(1.4), muted)
			})
			ui.Button(locales.PrefsEditInJSON()).Key("init-edit").Style(style.FontSize(12), style.Padding(3, 10), style.NoShrink(true)).OnClick(func() {
				w.inFront(func(a *app) { a.openSettings() })
			})
		})
	}
}

// logCard is what the plugin logged last, as info reads it, to read and
// copy, and the button that opens all of it.
func (w *prefsWindow) logCard(pl *plugin.Plugin, info func() *pluginInfo) {
	ui.Row().Key("plugin-log-head").Style(style.Padding(10, 4, 0, 4), style.Gap(6), style.Align(style.Center)).Children(func() {
		ui.Text(strings.ToUpper(locales.PluginsLog())).Style(style.FontSize(10.5), style.FontWeight(600), style.LetterSpacing(0.7), style.SingleLine(true),
			style.TextColor(w.pc(func(p *palette) style.Color { return p.faint })))
		ui.Spacer()
		b := ui.ButtonBase().Key("plugin-log-open").Style(style.Padding(2, 6), style.Gap(5), style.Radius(5), style.Align(style.Center), hoverFade,
			frameStyle(func() style.Attr { return style.Hover(style.Background(w.pal.hover)) })).
			Label(locales.PluginsLogOpen()).Tooltip(locales.PluginsLogOpen()).Group()
		pressPose(b)
		b.Children(func() {
			ui.Text(locales.PluginsLogOpen()).Style(style.FontSize(11.5), style.SingleLine(true), frameStyle(func() style.Attr {
				return style.Of(style.TextColor(w.pal.muted), style.GroupHover(style.TextColor(w.pal.text)))
			}))
			ui.Icon(iconExternal).Style(style.FontSize(11), style.TextColor(w.pc(func(p *palette) style.Color { return p.faint })))
		})
		b.OnClick(func() {
			w.inFront(func(a *app) { a.showPluginLogOf(pl) })
		})
	})
	w.card("plugin-log", func() {
		ui.Show(follow(func() bool { return len(info().log) == 0 }), func() {
			ui.Text(locales.PluginsLogNone()).Key("log-none").Style(style.FontSize(12), style.Padding(14, 16),
				style.TextColor(w.pc(func(p *palette) style.Color { return p.faint })))
		}, func() {
			d := info()
			ui.ScrollView().Key("log").Style(style.MaxHeight(220), style.Background(w.pc(func(p *palette) style.Color { return p.editor.Alpha(0.5) }))).
				TrackScroll(d.logScroll.bound()).Children(func() {
				ui.Spans(follow(func() []ui.Span { return info().log })).Key("lines").Style(style.LineHeight(1.55), style.Padding(10, 14)).Selectable()
			})
		})
	})
}
