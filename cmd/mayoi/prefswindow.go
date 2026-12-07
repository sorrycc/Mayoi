package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/settings"
	"mayoi/locales"
)

var iconPalette = lucide(`<path d="M12 22a1 1 0 0 1 0-20 10 9 0 0 1 10 9 5 5 0 0 1-5 5h-2.25a1.75 1.75 0 0 0-1.4 2.8l.3.4a1.75 1.75 0 0 1-1.4 2.8z"/><circle cx="13.5" cy="6.5" r=".5" fill="currentColor"/><circle cx="17.5" cy="10.5" r=".5" fill="currentColor"/><circle cx="6.5" cy="12.5" r=".5" fill="currentColor"/><circle cx="8.5" cy="7.5" r=".5" fill="currentColor"/>`)

// prefsShortcuts is the section of the settings window of the keyboard
// shortcuts, after the categories of the preferences.
const prefsShortcuts = "shortcuts"

// prefsIcons are the icons of the sections of the settings window.
var prefsIcons = map[string]*ui.SVG{
	settings.CatAppearance: iconPalette, settings.CatFonts: iconType, settings.CatEditor: iconFileCode,
	settings.CatMarkdown: iconFileText, settings.CatTerminal: iconTerminal, settings.CatDiff: iconDiff,
	settings.CatGit: iconBranch, settings.CatVim: iconCommand, settings.CatPlugins: iconPlug, settings.CatGeneral: iconSettings,
	prefsShortcuts: iconKeyboard,
}

// prefsWindow is the settings window, of which the app has one: the
// preferences by their categories, the folders' own, and the keyboard
// shortcuts.
type prefsWindow struct {
	m    *mayoi
	win  *mygo.Window
	pal  *palette
	fade paletteFade
	// section is the category shown, or prefsShortcuts, and query what
	// the search finds the preferences of, in every category.
	section string
	query   string
	// folder is the folder whose own preferences show, "" for the
	// person's.
	folder string
	// jump is the preference to bring into view and mark, as a link to
	// it asks, from jumpAt.
	jump   string
	jumpAt time.Time
	// texts and numbers are what the fields of the preferences hold, by
	// key, and editing the keys of those that have the keyboard: they
	// follow the preferences while they don't.
	texts   map[string]*string
	numbers map[string]*float64
	editing map[string]bool
	// held is the key of the number whose slider is being dragged, which
	// applies as it is let go.
	held   string
	errors []string
	// notes are the toasts to show next, as a reset's with its Undo.
	notes []ui.Toast
	keys  keysPane
	// plugins is what the Plugins page keeps.
	plugins pluginsPage
	// searchH and sectionsH are the search and the sections of the
	// sidebar, and sectionH each section, of whose place the mark under
	// the one chosen slides.
	searchH   *ui.TextInputElement
	sectionsH ui.Element
	sectionH  map[string]*ui.Element
	// firstH is the first control of the page, which bindFirst binds as
	// the page builds.
	firstH    ui.Element
	bindFirst bool
	// finding asks for the keyboard to go to the search.
	finding bool
	// families are the names offered by the font pickers once listed.
	families            fontFamilyNames
	familiesAsked       bool
	monospacedFontsOnly bool
	// peek is the font family the picker of the fonts is on, which the
	// code of the fonts shows, "" for none.
	peek string
	// drafts apply what was typed in the text fields of the keys, not yet
	// applied, and drawn are the keys of those the frame drew.
	drafts map[string]func()
	drawn  map[string]bool
}

// newPrefsWindow is the settings window of m, at its first section, yet
// to show.
func newPrefsWindow(m *mayoi) *prefsWindow {
	w := &prefsWindow{m: m, section: settings.CatAppearance, texts: map[string]*string{}, numbers: map[string]*float64{},
		editing: map[string]bool{}, drafts: map[string]func(){}, drawn: map[string]bool{}}
	w.keys.w = w
	return w
}

// showPrefs opens the settings window, or brings it to the front, at
// section and the preference of key, "" for none: of the folder of from
// when key is a preference a folder chooses there.
func (m *mayoi) showPrefs(section, key string, from *desktop) {
	w := m.prefs
	if w == nil {
		w = newPrefsWindow(m)
		w.win = mygo.NewWindow(mygo.WindowOptions{
			Title: locales.PrefsTitle(), Width: 940, Height: 680, MinWidth: 640, MinHeight: 420,
			StateKey: "settings", BackgroundColor: "#131317", Content: ui.View(w.view),
		})
		// A field closed with the window, which no frame draws without,
		// keeps what was typed in it.
		w.win.OnClose(func(*mygo.CloseEvent) { w.closing() })
		w.win.OnClosed(func() {
			if m.prefs == w {
				m.prefs = nil
			}
		})
		m.prefs = w
	}
	if section != "" {
		w.section, w.query = section, ""
	}
	// The details of a plugin, on the Plugins page.
	if name, ok := strings.CutPrefix(key, pluginDetailKey); ok {
		w.section, w.query, key = prefsPlugins, "", ""
		w.openDetail(name)
	}
	if key != "" {
		if f, ok := settings.FieldOf(key); ok {
			w.section, w.query = f.Category, ""
			w.folder = ""
			if from != nil && f.Folder && from.a.folderPrefs != nil && from.a.folderPrefs.f.Has(key) {
				w.folder = from.a.root
			}
		}
		w.jump, w.jumpAt = key, time.Now()
	}
	if w.win.IsMinimized() {
		w.win.Restore()
	}
	w.win.Show()
	w.win.Focus()
	w.win.Invalidate()
}

// prefsChanged draws the settings window anew, as the preferences or the
// shortcuts changed.
func (m *mayoi) prefsChanged() {
	if m.prefs != nil {
		m.prefs.invalidate()
	}
	m.syncClaudeTheme()
}

// claudeThemeChanged shows what syncing Claude Code's theme found.
func (m *mayoi) claudeThemeChanged() {
	if m.prefs != nil {
		m.prefs.invalidate()
	}
}

// closePrefs closes the settings window.
func (m *mayoi) closePrefs() {
	if m.prefs != nil && m.prefs.win != nil {
		m.prefs.win.Close()
	}
}

// invalidate draws the window anew.
func (w *prefsWindow) invalidate() {
	if w.win != nil {
		w.win.Invalidate()
	}
}

// prefText is a message of the settings window by its key, as those of
// each preference are: "prefTitleFontSize" for fontSize's title.
func prefText(prefix, name string) string {
	return locales.Catalog.Format(i18n.Locale(), prefKey(prefix, name), nil)
}

// prefKey is the key of the message of prefix for name, a key of the
// preferences or a category: "prefTitle" and "fontSize" are
// "prefTitleFontSize".
func prefKey(prefix, name string) string {
	name = strings.NewReplacer("-", "", ".", "").Replace(name)
	if name == "" {
		return prefix
	}
	return prefix + strings.ToUpper(name[:1]) + name[1:]
}

func prefTitle(key string) string    { return prefText("prefTitle", key) }
func prefDesc(key string) string     { return prefText("prefDesc", key) }
func prefSection(name string) string { return prefText("prefSection", name) }

// prefOption is how an option of a preference of options reads: the
// languages in themselves.
func prefOption(key, opt string) string {
	if key == "locale" && opt != "" {
		return i18n.Autonym(opt)
	}
	if opt == "" {
		return prefText("prefDefault", key)
	}
	return prefText(prefKey("prefOpt", key), opt)
}

// prefFolder is a folder whose own preferences the window can show: an
// open window's.
type prefFolder struct {
	dir string
	h   *desktop
	f   *settings.Folder
}

// prefFolders are the folders whose own preferences the window can show.
func (w *prefsWindow) prefFolders() []prefFolder {
	var out []prefFolder
	for _, h := range w.m.wins {
		if fp := h.a.folderPrefs; fp != nil && !slices.ContainsFunc(out, func(o prefFolder) bool { return o.dir == h.a.root }) {
			out = append(out, prefFolder{h.a.root, h, fp.f})
		}
	}
	slices.SortFunc(out, func(x, y prefFolder) int { return strings.Compare(x.dir, y.dir) })
	return out
}

// scope is the folder whose own preferences show, nil for the person's.
func (w *prefsWindow) scope() *prefFolder {
	if w.folder == "" {
		return nil
	}
	for _, f := range w.prefFolders() {
		if f.dir == w.folder {
			return &f
		}
	}
	w.folder = ""
	return nil
}

// shown are the preferences the window shows: those of its category, or
// those the search finds, of a folder those it may choose.
func (w *prefsWindow) shown(folder bool) []settings.Field {
	words := strings.Fields(strings.ToLower(w.query))
	var out []settings.Field
	for _, f := range settings.Schema {
		if f.Memory || folder && !f.Folder {
			continue
		}
		if len(words) == 0 {
			if f.Category == w.section {
				out = append(out, f)
			}
			continue
		}
		text := strings.ToLower(f.Key + " " + prefTitle(f.Key) + " " + prefDesc(f.Key) + " " + prefSection(f.Category))
		if !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(text, word) }) {
			out = append(out, f)
		}
	}
	return out
}

func (w *prefsWindow) view() {
	c := ui.Current()
	if w.m.s == nil {
		return
	}
	addFrameCtx(c)
	ui.AfterInput(requestFrame)
	onFrame(w, w.beforeFrame, w.afterFrame)
	ui.OnCleanup(func() {
		dropFrameCtx(c)
		offFrame(w)
	})
	w.beforeFrame()
	// As a window of Mayoi's, Close closes it and Find finds: the menu
	// bar of macOS takes their shortcuts first.
	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		if !macKeys() {
			w.m.closePrefs()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		if !macKeys() {
			w.find()
		}
	})
	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch),
		style.Background(w.pc(func(p *palette) style.Color { return p.editor }))).Children(func() {
		w.sidebar()
		ui.Column().Key("prefs-main").Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			liveOn(w.pageKey, func(k prefsPage) {
				switch {
				case k.section == prefsShortcuts && k.query == "":
					w.keys.view()
				case k.section == settings.CatPlugins && k.query == "" && k.folder == "":
					w.pluginsPane()
				default:
					w.prefsPane()
				}
			})
		})
	})
	w.keys.recordView()
	w.toasts()
}

// prefsPage is what the window's page shows: the section, what the search
// finds, and whose preferences, which make the page anew as they change.
type prefsPage struct {
	section, query, folder string
}

// pageKey is the page the window shows now.
func (w *prefsWindow) pageKey() prefsPage {
	k := prefsPage{section: w.section, query: w.query}
	if sc := w.scope(); sc != nil {
		k.folder = sc.dir
	}
	return k
}

// beforeFrame follows the preferences, before each frame: the window's
// theme and zoom, its title, and the keyboard Find asked for.
func (w *prefsWindow) beforeFrame() {
	c := ui.Current()
	m := w.m
	if m.s == nil {
		return
	}
	w.pal = applyTheme(&m.s.Prefs, &w.fade)
	if z := float32(math.Pow(1.2, float64(m.s.ZoomLevel))); c.Zoom() != z {
		c.SetZoom(z)
	}
	if title := locales.PrefsTitle(); w.win != nil && w.win.Title() != title {
		w.win.SetTitle(title)
	}
	// The details of a plugin close as the Plugins page does.
	if pg := &w.plugins; (pg.detail != "" || pg.back) && (w.section != settings.CatPlugins || w.query != "") {
		pg.detail, pg.back, pg.info = "", false, pluginInfo{}
	}
}

// afterFrame applies what was typed in the fields the frame took away,
// and shows the toasts of what failed and what was done.
func (w *prefsWindow) afterFrame() {
	c := ui.Current()
	w.focusSearch()
	for _, msg := range w.errors {
		c.AddToast(ui.Toast{ID: msg, Title: msg, Type: "error"})
	}
	for _, t := range w.notes {
		c.AddToast(t)
	}
	w.errors, w.notes = w.errors[:0], w.notes[:0]
}

// pc is a color of the window's palette, which an element made once
// follows as the theme changes.
func (w *prefsWindow) pc(get func(p *palette) style.Color) func() style.Color {
	return follow(func() style.Color { return get(w.pal) })
}

// find asks for the keyboard to go to the search of what shows, its text
// chosen, once the frame is made.
func (w *prefsWindow) find() {
	w.finding = true
	w.invalidate()
}

// focusSearch gives the keyboard to the search, as find asked: the
// shortcuts' while they show, else the preferences'.
func (w *prefsWindow) focusSearch() {
	if !w.finding {
		return
	}
	w.finding = false
	if w.section == prefsShortcuts && w.query == "" {
		w.keys.byKeys, w.keys.found = false, nil
		selectAllIn(w.keys.searchH)
	} else {
		selectAllIn(w.searchH)
	}
}

// selectAll gives in the keyboard, its text chosen.
func selectAllIn(in *ui.TextInputElement) {
	if in == nil {
		return
	}
	in.SetTextSelection(0, math.MaxInt)
	in.Focus()
}

// focusContent gives the keyboard to what the section shows, from the
// sidebar: the list of the shortcuts, or the first control of the
// preferences.
func (w *prefsWindow) focusContent() {
	if w.section == prefsShortcuts && w.query == "" {
		w.keys.listH.Focus()
	} else {
		w.firstH.Focus()
	}
}

// toSidebar gives the keyboard back to the sidebar from a control of the
// page, as Escape there asks: to the search while it finds, else to the
// sections, on the one chosen, as Left does from the list of the
// shortcuts. Left itself moves a slider or a segmented control.
func (w *prefsWindow) toSidebar() {
	if w.query != "" {
		w.searchH.Focus()
	} else {
		w.sectionsH.Focus()
	}
}

// first keeps e as the first control of the page, while the page makes
// it.
func (w *prefsWindow) first(e ui.Element) ui.Element {
	if w.bindFirst {
		w.bindFirst = false
		e.Ref(&w.firstH)
	}
	return e
}

// sidebar is the window's search and its sections. Down goes from the
// search to the sections, whose Right and Enter go on to the section.
func (w *prefsWindow) sidebar() {
	c := ui.Current()
	ui.Column().Key("prefs-sidebar").Style(style.Width(prefsSidebarW), style.NoShrink(true), style.Padding(14, 10, 10, 10), style.Gap(10),
		style.Background(w.pc(func(p *palette) style.Color { return p.chrome })),
		style.BorderColor(w.pc(func(p *palette) style.Color { return p.border })), style.BorderWidth(0, 1, 0, 0)).Children(func() {
		w.searchH = ui.SearchField(bound(&w.query)).Placeholder(locales.PrefsSearch())
		w.searchH.Key("prefs-search").Label(locales.PrefsSearch()).AutoFocus()
		w.searchH.OnShortcut(0, ui.KeyDown, func() {
			if w.query == "" {
				w.sectionsH.Focus()
			} else {
				w.firstH.Focus()
			}
		})
		// No section is chosen while the search shows what it finds of
		// them all.
		chosenSection := func() string {
			if w.query != "" {
				return ""
			}
			return w.section
		}
		section := ui.NewSignal(chosenSection())
		ui.Effect(func() {
			tick()
			if v := chosenSection(); v != section.Peek() {
				section.Set(v)
			}
		})
		ui.Watch(section.Get, func(v, _ string) {
			if v != "" && (v != w.section || w.query != "") {
				w.section, w.query = v, ""
				requestFrame()
			}
		})
		// The sections sit on the sidebar itself, not on a box of their
		// own, as the app's sidebar lists sit on its chrome. The one chosen
		// sits on a mark that slides to the next chosen, and takes the
		// accent while the sections have the keyboard: the icons are quiet
		// else, that of the one chosen in the text's color.
		theme := func(chosen bool) func() *ui.Theme {
			return func() *ui.Theme {
				tick()
				t := *c.Theme()
				p := w.pal
				if chosen {
					t.Accent, t.AccentText = p.text, p.accent
				} else {
					t.Accent, t.AccentText = p.muted, p.accent
				}
				return &t
			}
		}
		marked := func() bool { tick(); return w.sectionShown(section.Get()) }
		list := ui.Sidebar(section, func() {
			for _, cat := range append(slices.Clone(settings.Categories), prefsShortcuts) {
				chosen := func() bool { return section.Get() == cat && marked() }
				ui.Show(chosen, func() {
					w.sectionItem(cat, theme(true), true)
				}, func() {
					w.sectionItem(cat, theme(false), false)
				})
			}
		}).Key("prefs-sections-list").
			Style(style.Background(style.Transparent), style.Padding(0), style.Gap(1), style.Grow(1), style.MinHeight(0)).Ref(&w.sectionsH)
		list.Draw(w.sectionMark(list, section))
		w.sectionsH.OnShortcut(0, ui.KeyRight, func() { w.focusContent() })
		w.sectionsH.OnShortcut(0, ui.KeyEnter, func() { w.focusContent() })
		ui.Column().Key("prefs-links").Style(style.Gap(1), style.Padding(8, 0, 0, 0),
			style.BorderColor(w.pc(func(p *palette) style.Color { return p.border })), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			w.footLink("json", "settings.json", locales.CmdFileSettingsJSON(), func() { w.inFront(func(a *app) { a.openSettings() }) })
			w.footLink("keys-json", "keybindings.json", locales.CmdFileKeybindingsJSON(), func() { w.inFront(func(a *app) { a.openKeybindings() }) })
		})
	})
}

// sectionItem is the item of the section cat in the sidebar, in theme, on
// the mark when chosen, with how many of its preferences changed.
func (w *prefsWindow) sectionItem(cat string, theme func() *ui.Theme, chosen bool) {
	ui.Themed(theme).Style(style.Background(style.Transparent)).Children(func() {
		item := ui.SidebarItem(cat, prefsIcons[cat], prefSection(cat)).Key("prefs-section-" + cat).Ref(w.sectionHandle(cat))
		if chosen {
			item.Style(style.Background(style.Transparent), style.TextColor(w.pc(func(p *palette) style.Color { return p.text })))
		}
		item.Children(func() {
			live(func() {
				n := w.changedIn(cat, w.scope())
				if n == 0 {
					return
				}
				p := w.pal
				ui.Text(fmt.Sprint(n)).Key("count").Style(style.FontSize(10.5), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(p.muted), style.Padding(0, 6), style.Radius(8), style.MinWidth(18), style.NoShrink(true), style.TextAlign(style.Center), style.Background(p.text.Alpha(0.07))).
					Tooltip(locales.PrefsChangedCount(n))
			})
		})
	})
}

// prefsSidebarW is how wide the sidebar of the window is.
const prefsSidebarW = 220

// sectionHandle is where the item of the section cat is kept.
func (w *prefsWindow) sectionHandle(cat string) *ui.Element {
	if w.sectionH == nil {
		w.sectionH = map[string]*ui.Element{}
	}
	h := w.sectionH[cat]
	if h == nil {
		h = new(ui.Element)
		w.sectionH[cat] = h
	}
	return h
}

// sectionShown reports whether the item of section was laid out, which
// the mark under it needs.
func (w *prefsWindow) sectionShown(section string) bool {
	if section == "" || w.sectionsH.Bounds().W == 0 {
		return false
	}
	h := w.sectionH[section]
	return h != nil && h.Bounds().W > 0
}

// sectionMark paints the mark under the section chosen of list, as the
// sections were laid out: it slides to the one chosen, as its color fades
// to the accent's while the sections have the keyboard. None shows while
// none is chosen, or before the sections were laid out.
func (w *prefsWindow) sectionMark(list ui.Element, section *ui.Signal[string]) func(*ui.Painter, ui.Rect) {
	at := func() (ui.Rect, bool) {
		sec := section.Peek()
		if !w.sectionShown(sec) {
			return ui.Rect{}, false
		}
		l, it := w.sectionsH.Bounds(), w.sectionH[sec].Bounds()
		return ui.Rect{X: it.X - l.X, Y: it.Y - l.Y, W: it.W, H: it.H}, true
	}
	y := ui.AnimateTo(func() float32 { tick(); r, _ := at(); return r.Y }, ui.Animation{Duration: motionShow, Ease: ui.EaseOut})
	fill := ui.AnimateColorTo(func() style.Color {
		tick()
		if list.FocusWithin() {
			return w.pal.accent.Alpha(0.16)
		}
		return w.pal.active
	}, ui.Animation{Duration: motionHover})
	edge := ui.AnimateColorTo(func() style.Color {
		tick()
		if list.FocusWithin() {
			return w.pal.accent.Alpha(0.5)
		}
		return style.Transparent
	}, ui.Animation{Duration: motionHover})
	ui.Effect(func() {
		tick()
		y.Get()
		fill.Get()
		edge.Get()
		list.Repaint()
	})
	return func(pt *ui.Painter, r ui.Rect) {
		at, ok := at()
		if !ok {
			return
		}
		box := ui.Rect{X: r.X + at.X, Y: r.Y + y.Peek(), W: at.W, H: at.H}
		pt.Fill(box, fill.Peek(), 6)
		if e := edge.Peek(); e.A > 0 {
			pt.Border(box, e, 1, 6)
		}
	}
}

// changedIn is how many of the person's preferences of the category are
// not as a first launch has them, or the folder chooses while its own
// show, or of the shortcuts how many commands have keys of the person's.
func (w *prefsWindow) changedIn(cat string, scope *prefFolder) int {
	n := 0
	if cat == prefsShortcuts {
		if km := w.m.keys; km != nil {
			seen := map[string]bool{}
			for _, b := range km.Bindings {
				name := strings.TrimPrefix(b.Command, "-")
				if b.When == nil && len(b.Args) == 0 && !seen[name] {
					seen[name] = true
					n++
				}
			}
		}
		return n
	}
	user := w.m.s.Prefs
	for _, f := range settings.Schema {
		if f.Category != cat || f.Memory {
			continue
		}
		if scope != nil && f.Folder && scope.f.Has(f.Key) || scope == nil && !user.IsDefaultKey(f.Key) {
			n++
		}
	}
	return n
}

// footLink is a link of the foot of the sidebar to the file name, which
// label says what opening does.
func (w *prefsWindow) footLink(key, name, label string, fn func()) {
	b := ui.ButtonBase().Key("prefs-link-"+key).Style(style.Padding(6, 8), style.Gap(8), style.Radius(6), style.Align(style.Center),
		frameStyle(func() style.Attr { return style.Hover(style.Background(w.pal.hover)) }), hoverFade).
		Label(label).Tooltip(label).Group()
	col := frameStyle(func() style.Attr {
		return style.Of(style.TextColor(w.pal.muted), style.GroupHover(style.TextColor(w.pal.text)))
	})
	b.Children(func() {
		ui.Icon(iconFileJSON).Style(style.FontSize(13), col, style.NoShrink(true))
		ui.Text(name).Style(style.Font(follow(w.monoFont)), style.FontSize(11.5), col, style.SingleLine(true), style.Grow(1), style.Shrink(1))
		ui.Icon(iconExternal).Style(style.FontSize(11), style.TextColor(w.pc(func(p *palette) style.Color { return p.faint })), style.NoShrink(true))
	})
	b.OnClick(fn)
}

// inFront runs fn on the window in front, which comes forward.
func (w *prefsWindow) inFront(fn func(a *app)) {
	if len(w.m.wins) == 0 {
		return
	}
	h := w.m.wins[0]
	h.do(func() { fn(h.a) })
	h.show()
}

// prefsPane is the preferences of the section, or those the search
// finds, with the choice of whose they are. It is made anew as they
// change (pageKey).
func (w *prefsWindow) prefsPane() {
	scope := w.scope()
	fields := w.shown(scope != nil)
	query := w.query
	title, icon := prefSection(w.section), prefsIcons[w.section]
	if query != "" {
		title, icon = locales.PrefsFound(len(fields)), iconSearch
	}
	w.head("prefs-head", icon, title, func() { w.scopePicker() })
	if scope != nil {
		dir := scope.dir
		live(func() {
			p := w.pal
			ui.Row().Key("prefs-folder-note").Style(style.Padding(10, 24), style.Gap(8), style.Align(style.Center), style.Background(p.accent.Alpha(0.08)), style.BorderColor(p.border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Icon(iconFolder).Style(style.FontSize(13), style.TextColor(p.accent), style.NoShrink(true))
				ui.Text(locales.PrefsFolderNote(settings.FolderDir+"/"+settings.FolderFile)).Style(style.FontSize(12), style.TextColor(p.text), style.Grow(1), style.Shrink(1))
				ui.Button(locales.PrefsOpenFile()).Key("prefs-folder-open").Style(style.FontSize(12), style.Padding(3, 10)).OnClick(func() {
					for _, f := range w.prefFolders() {
						if f.dir == dir {
							f.h.do(f.h.a.openFolderSettings)
							f.h.show()
						}
					}
				})
			})
		})
	}
	page := w.section
	if query != "" {
		page = "search"
	}
	ui.ScrollView().Key("prefs-rows-"+page).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		fadePage(ui.Column().Key("prefs-page-"+page).Style(style.Padding(20, 28, 32, 28), style.Gap(8), style.AlignSelf(style.Center), style.Width(style.Percent(
			100)), style.MaxWidth(prefsPageWidth))).OnShortcut(0, ui.KeyEscape, func() { w.toSidebar() }).Children(func() {
			if len(fields) == 0 {
				w.noneFound(locales.PrefsNoneFound(), func() {
					w.query = ""
					w.find()
				})
				return
			}
			w.bindFirst = true
			defer func() { w.bindFirst = false }()
			if query == "" && w.section == settings.CatFonts && scope == nil {
				w.fontPreview()
			}
			for len(fields) > 0 {
				// The search finds them by category, each under its name.
				n := 1
				for n < len(fields) && fields[n].Category == fields[0].Category {
					n++
				}
				if query == "" {
					n = len(fields)
				} else {
					cat := fields[0].Category
					ui.Row().Key("prefs-cat-"+cat).Style(style.Gap(6), style.Align(style.Center), style.Padding(10, 4, 0, 4)).Children(func() {
						faint := style.TextColor(w.pc(func(p *palette) style.Color { return p.faint }))
						ui.Icon(prefsIcons[cat]).Style(style.FontSize(11.5), faint)
						ui.Text(strings.ToUpper(prefSection(cat))).Style(style.FontSize(10.5), style.FontWeight(600), style.LetterSpacing(0.7), faint, style.SingleLine(true))
					})
				}
				group := fields[:n]
				fields = fields[n:]
				w.card("prefs-card-"+group[0].Category, func() {
					for i, f := range group {
						if i > 0 {
							ui.Row().Key("prefs-rule-"+f.Key).Style(style.Height(1), style.Margin(0, 16), style.NoShrink(true),
								style.Background(w.pc(func(p *palette) style.Color { return p.border })))
						}
						w.row(f, query)
					}
				})
			}
		})
	})
}

// prefsPageWidth is how wide the preferences grow, at most: wider, a line
// of them is too long to read across.
const prefsPageWidth = 760

// head is the head of a pane of the window: its icon and title, and the
// controls fn adds at its end.
func (w *prefsWindow) head(key string, icon *ui.SVG, title string, fn func()) {
	ui.Row().Key(key).Style(style.Height(56), style.Padding(0, 20, 0, 24), style.Gap(10), style.Align(style.Center), style.NoShrink(true),
		style.BorderColor(w.pc(func(p *palette) style.Color { return p.border })), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Box().Key("icon").Style(style.Width(26), style.Height(26), style.Radius(7), style.NoShrink(true), style.Justify(style.Center), style.Align(style.Center),
			style.Background(w.pc(func(p *palette) style.Color { return p.text.Alpha(0.06) }))).Children(func() {
			ui.Icon(icon).Style(style.FontSize(14), style.TextColor(w.pc(func(p *palette) style.Color { return p.muted })))
		})
		ui.Text(title).Key("title").Style(style.FontSize(16), style.FontWeight(600), style.TextColor(w.pc(func(p *palette) style.Color { return p.text })),
			style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		fn()
	})
}

// card is a box of rows of the window, as a group of System Settings.
func (w *prefsWindow) card(key string, fn func()) {
	ui.Column().Key(key).Style(style.Radius(10), style.Overflow(style.Clip), style.BorderWidth(1),
		style.Background(w.pc(func(p *palette) style.Color { return p.text.Alpha(0.025) })),
		style.BorderColor(w.pc(func(p *palette) style.Color { return p.border }))).Children(fn)
}

// noneFound says a search found nothing, and offers to clear it when
// clear is set: the next step, back to all there is.
func (w *prefsWindow) noneFound(text string, clear func()) {
	muted := style.TextColor(w.pc(func(p *palette) style.Color { return p.muted }))
	ui.Column().Key("none-found").Style(style.Padding(48, 16), style.Gap(10), style.Align(style.Center)).Children(func() {
		popUp(ui.Box().Key("badge").Style(style.Width(44), style.Height(44), style.Radius(22), style.Justify(style.Center), style.Align(style.Center),
			style.Background(w.pc(func(p *palette) style.Color { return p.text.Alpha(0.06) })))).Children(func() {
			ui.Icon(iconSearch).Style(style.FontSize(19), muted)
		})
		ui.Text(text).Style(style.FontSize(13), muted, style.TextAlign(style.Center))
		if clear != nil {
			ui.Button(locales.PrefsClearSearch()).Key("clear").Style(style.FontSize(12), style.Padding(3, 10), style.Margin(4, 0, 0, 0)).OnClick(clear)
		}
	})
}

// found is text, with the words query looks for highlighted in it while
// there is one, as VS Code's settings show them, in col.
func (w *prefsWindow) found(key, text, query string, col func(p *palette) style.Color) ui.Element {
	if query == "" {
		return ui.Text(text).Key(key).Style(style.TextColor(w.pc(col)))
	}
	return ui.Spans(func() []ui.Span {
		tick()
		return foundSpans(text, query, col(w.pal), w.pal.accent.Alpha(0.24))
	}).Key(key)
}

// foundSpans is text in spans, the runs of it that a word of query
// matches, whatever their case, on hit. A text whose lower case is not as
// long as it, which the runs could not be found back in, shows plain.
func foundSpans(text, query string, col, hit style.Color) []ui.Span {
	lower := strings.ToLower(text)
	if len(lower) != len(text) {
		return []ui.Span{{Text: text, Style: style.TextColor(col)}}
	}
	on := make([]bool, len(text))
	for _, word := range strings.Fields(strings.ToLower(query)) {
		for at := 0; ; {
			i := strings.Index(lower[at:], word)
			if i < 0 {
				break
			}
			for j := at + i; j < at+i+len(word); j++ {
				on[j] = true
			}
			at += i + len(word)
		}
	}
	var spans []ui.Span
	start := 0
	for i := 1; i <= len(text); i++ {
		if i == len(text) || on[i] != on[start] {
			sp := ui.Span{Text: text[start:i], Style: style.TextColor(col)}
			if on[start] {
				sp.Style = style.Of(style.TextColor(col), style.Background(hit), style.Radius(3))
			}
			spans = append(spans, sp)
			start = i
		}
	}
	return spans
}

// scopePicker chooses whose preferences show: the person's, or a
// folder's own, of the folders open.
func (w *prefsWindow) scopePicker() {
	liveOn(func() string {
		var dirs []string
		for _, f := range w.prefFolders() {
			dirs = append(dirs, f.dir)
		}
		return strings.Join(dirs, "\x00")
	}, func(joined string) {
		if joined == "" {
			return
		}
		dirs := strings.Split(joined, "\x00")
		labels := []string{locales.PrefsUser()}
		for _, d := range dirs {
			labels = append(labels, locales.PrefsFolder(shortenHome(d)))
		}
		labelOf := func(folder string) string {
			if i := slices.Index(dirs, folder); i >= 0 {
				return labels[i+1]
			}
			return labels[0]
		}
		chosen := prefSignal(func() string { return labelOf(w.folder) }, func(label string) {
			w.folder = ""
			if i := slices.Index(labels, label); i > 0 {
				w.folder = dirs[i-1]
			}
			requestFrame()
		})
		ui.Select(chosen, labels).Key("prefs-scope").Label(locales.PrefsScope()).Style(style.Width(260))
	})
}

// prefSignal is a signal of what get reads of Mayoi's state, which it
// follows each frame, and which apply takes as the person changes it.
func prefSignal[T comparable](get func() T, apply func(T)) *ui.Signal[T] {
	sig := ui.NewSignal(get())
	ui.Effect(func() {
		tick()
		if v := get(); v != sig.Peek() {
			sig.Set(v)
		}
	})
	ui.Watch(sig.Get, func(v, _ T) {
		if v != ui.Untrack(get) {
			apply(v)
		}
	})
	return sig
}

// row is a preference: its name and what it does, and its control, with
// a mark while it is not as a first launch has it, or a folder chooses
// it, and the button that takes that back.
func (w *prefsWindow) row(f settings.Field, query string) {
	c := ui.Current()
	m := w.m
	row := ui.Column().Key("prefs-row-"+f.Key).Style(style.Padding(14, 16), style.Gap(10), hoverFade, style.Dynamic(func() style.Attr {
		tick()
		if f.Key != w.jump {
			return style.Attr{}
		}
		// The row a link asked for glows, and fades back as it is seen:
		// a color that fades, so with less motion too.
		since := c.Now().Sub(w.jumpAt)
		if since >= motionGlow {
			return style.Attr{}
		}
		animationFrame()
		return style.Background(w.pal.accent.Alpha(0.14 * (1 - float32(since)/float32(motionGlow))))
	}))
	jumped := false
	ui.Effect(func() {
		tick()
		if f.Key != w.jump {
			jumped = false
			return
		}
		if !jumped {
			jumped = true
			row.ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
		if c.Now().Sub(w.jumpAt) >= motionGlow {
			w.jump = ""
		}
	})
	wide := f.Kind == settings.KindList || f.Kind == settings.KindStyles || f.Key == "theme" || f.Key == "appIcon"
	row.Children(func() {
		ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Gap(3), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
				ui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
					w.found("title", prefTitle(f.Key), query, func(p *palette) style.Color { return p.text }).Style(style.FontSize(13), style.FontWeight(500), style.Shrink(1))
					changed := func() bool {
						tick()
						if sc := w.scope(); sc != nil {
							return sc.f.Has(f.Key)
						}
						return !m.s.Prefs.IsDefaultKey(f.Key)
					}
					ui.Show(changed, func() {
						ui.Box().Key("changed").Style(style.Width(6), style.Height(6), style.Radius(3), style.NoShrink(true),
							style.Background(w.pc(func(p *palette) style.Color { return p.accent })), dotPop)
						w.resetButton(f)
					})
				})
				w.found("desc", prefDesc(f.Key), query, func(p *palette) style.Color { return p.muted }).Style(style.FontSize(12), style.LineHeight(1.4))
				live(func() {
					p := w.pal
					if f.Key == claudeThemeKey && w.scope() == nil {
						if msg, failed := claudeThemeMessage(claudeSync.current()); msg != "" {
							col := p.text
							if failed {
								col = p.dangerFg
							}
							ui.Text(msg).Key("claude-theme-status").Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(col))
						}
					}
					if f.Key == "appIcon" && m.appIconErr != nil {
						ui.Text(locales.FailAppIcon(m.appIconErr.Error())).Key("app-icon-status").Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(p.dangerFg))
					}
				})
				ui.Text(f.Key).Style(style.Font(follow(w.monoFont)), style.FontSize(10.5), style.TextColor(w.pc(func(p *palette) style.Color { return p.faint })),
					style.SingleLine(true), style.Shrink(1))
			})
			if !wide {
				ui.Row().Key("control").Style(style.NoShrink(true)).Children(func() { w.control(f) })
			}
		})
		if wide {
			w.control(f)
		}
	})
}

// monoFont is the code's font, for the keys of the preferences.
func (w *prefsWindow) monoFont() string { return w.m.s.FontFamily }

// resetButton takes the preference back to its default, or the folder's
// choice of it away, by the mark that says it changed. It stands on a
// box of no height, so that its title's line keeps its own, and what the
// row says and its control stay put as it comes and goes.
func (w *prefsWindow) resetButton(f settings.Field) {
	label := locales.PrefsReset()
	if w.scope() != nil {
		label = locales.PrefsInherit()
	}
	ui.Box().Key("reset-slot").Style(style.Width(prefsResetW), style.Height(0), style.NoShrink(true)).Children(func() {
		b := ui.ButtonBase().Key("prefs-reset-"+f.Key).Style(style.Position(style.Absolute), style.Left(0), style.Top(-prefsResetW/2), style.Radius(5), style.Align(style.Center), style.Justify(style.Center),
			style.Width(prefsResetW), style.Height(prefsResetW), revealFade,
			frameStyle(func() style.Attr { return style.Hover(style.Background(w.pal.hover)) })).
			Label(label).Tooltip(label).Group()
		pressPose(b)
		b.Children(func() {
			ui.Icon(iconUndo).Style(style.FontSize(12), frameStyle(func() style.Attr {
				return style.Of(style.TextColor(w.pal.faint), style.GroupHover(style.TextColor(w.pal.text)))
			}))
		})
		b.OnClick(func() {
			w.reset(f.Key, w.scope())
		})
	})
}

// prefsResetW is how wide and high the reset button of a row is.
const prefsResetW = 20

// reset takes the preference of key back to its default, or the folder's
// choice of it away, with a toast that undoes it.
func (w *prefsWindow) reset(key string, scope *prefFolder) {
	name := prefTitle(key)
	if scope != nil {
		dir, was := scope.dir, scope.f.Raw(key)
		w.setFolder(scope, key, nil)
		w.undoable("reset:"+key, locales.PrefsWasInherited(name), func() {
			for _, f := range w.prefFolders() {
				if f.dir == dir {
					w.setFolder(&f, key, was)
				}
			}
		})
		return
	}
	was := w.m.s.Prefs.Raw(key)
	d := settings.Default().Prefs
	w.set(key, d.Raw(key))
	w.undoable("reset:"+key, locales.PrefsWasReset(name), func() { w.set(key, was) })
}

// raw is the value of the preference of key that shows: the folder's, or
// the person's.
func (w *prefsWindow) raw(key string) json.RawMessage {
	user := w.m.s.Prefs
	if sc := w.scope(); sc != nil {
		eff := sc.f.Apply(user)
		return eff.Raw(key)
	}
	return user.Raw(key)
}

// prefValue is the value of the preference of key that shows, as a T.
func prefValue[T any](w *prefsWindow, key string) T {
	var v T
	json.Unmarshal(w.raw(key), &v)
	return v
}

// control is the control that changes a preference.
func (w *prefsWindow) control(f settings.Field) {
	k := "prefs-control-" + f.Key
	apply := func(v any) {
		data, err := json.Marshal(v)
		if err != nil {
			return
		}
		if sc := w.scope(); sc != nil {
			w.setFolder(sc, f.Key, data)
		} else {
			w.set(f.Key, data)
		}
	}
	switch f.Kind {
	case settings.KindBool:
		on := prefSignal(func() bool { return prefValue[bool](w, f.Key) }, func(v bool) { apply(v) })
		w.first(w.toggle(on).Key(k).Label(prefTitle(f.Key)))
	case settings.KindEnum:
		get := func() string { return prefValue[string](w, f.Key) }
		if f.Key == "theme" {
			w.themeTiles(get, apply)
			return
		}
		if f.Key == "appIcon" {
			w.appIconTiles(get, apply)
			return
		}
		labels := make([]string, len(f.Options))
		for i, o := range f.Options {
			labels[i] = prefOption(f.Key, o)
		}
		if v := get(); !slices.Contains(f.Options, v) {
			// A value of the file the window doesn't offer, as "zh".
			labels = append(labels, v)
		}
		labelOf := func(v string) string {
			if i := slices.Index(f.Options, v); i >= 0 {
				return labels[i]
			}
			return v
		}
		disabled := follow(func() bool { return f.Key == "appearance" && alwaysDark(w.m.s.Theme) })
		if segmentedFits(labels) {
			sel := prefSignal(func() int { return slices.Index(labels, labelOf(get())) }, func(i int) {
				if i >= 0 && i < len(f.Options) {
					apply(f.Options[i])
				}
			})
			w.segmented(k, sel, labels, prefTitle(f.Key), disabled)
			return
		}
		chosen := prefSignal(func() string { return labelOf(get()) }, func(label string) {
			if i := slices.Index(labels, label); i >= 0 && i < len(f.Options) {
				apply(f.Options[i])
			}
		})
		w.first(ui.Select(chosen, labels).Key(k).Label(prefTitle(f.Key)).Style(style.MinWidth(180)).Disabled(disabled))
	case settings.KindNumber:
		if prefSliders[f.Key] {
			w.sliderControl(f, apply)
			return
		}
		get := func() float64 { return prefValue[float64](w, f.Key) }
		var in ui.Element
		v := ui.NewSignal(get())
		ui.Effect(func() {
			tick()
			if x := get(); !in.Focused() && x != v.Peek() {
				v.Set(x)
			}
		})
		in = w.first(ui.NumberInput(v, f.Min, f.Max, f.Step).Key(k).Label(prefTitle(f.Key)).Style(style.Width(132)))
		in.OnChange(func() {
			if x := v.Peek(); x != get() {
				apply(x)
			}
		})
	case settings.KindText:
		get := func() string { return prefValue[string](w, f.Key) }
		if f.Key == "iconTheme" {
			w.iconThemeSelect(f, get, apply)
			return
		}
		if prefFonts[f.Key] {
			w.fontPicker(f, get, apply)
			return
		}
		buf := ui.NewSignal(get())
		in := ui.TextInput(buf)
		if ph := prefText("prefHint", f.Key); ph != prefKey("prefHint", f.Key) {
			in.Placeholder(ph)
		}
		w.first(in.Key(k).Label(prefTitle(f.Key)).Style(style.Width(240)))
		in.OnSubmit(w.draft(f.Key, in, buf, get, func(x string) { apply(x) }))
	case settings.KindList:
		get := func() []string { return prefValue[[]string](w, f.Key) }
		tokens := ui.NewSignalFunc(get(), slices.Equal)
		ui.Effect(func() {
			tick()
			if v := get(); !slices.Equal(v, tokens.Peek()) {
				tokens.Set(v)
			}
		})
		ui.WatchFunc(tokens.Get, func(v, _ []string) {
			if !slices.Equal(v, ui.Untrack(get)) {
				if v == nil {
					v = []string{}
				}
				apply(v)
			}
		}, slices.Equal)
		w.first(ui.TokenField(tokens, w.listSuggestions(f.Key)).Key(k).Label(prefTitle(f.Key)))
	case settings.KindStyles:
		w.stylesControl()
	case settings.KindJSON:
		ui.Button(locales.PrefsEditInJSON()).Key(k).Style(style.FontSize(12), style.Padding(3, 10)).OnClick(func() {
			if sc := w.scope(); sc != nil {
				sc.h.do(sc.h.a.openFolderSettings)
				sc.h.show()
			} else {
				w.inFront(func(a *app) { a.openSettings() })
			}
		})
	}
}

// draft keeps the text field in of the preference of key, of what buf
// holds, as the preference get reads while the field doesn't have the
// keyboard, and applies what is typed in it as Enter is pressed or the
// field is left, rather than at each key, which would lay every window out
// anew: a field that goes away with its page applies it as it goes. It
// returns what applies it, for Enter.
func (w *prefsWindow) draft(key string, in *ui.TextInputElement, buf *ui.Signal[string], get func() string, apply func(string)) func() {
	commit := func() {
		delete(w.drafts, key)
		if v := buf.Peek(); v != get() {
			apply(v)
		}
	}
	ui.Effect(func() {
		tick()
		if v := get(); !in.Focused() && v != buf.Peek() {
			buf.Set(v)
		}
	})
	in.OnChange(func() { w.drafts[key] = commit })
	in.OnFocus(func(on bool) {
		if !on {
			commit()
		}
	})
	ui.OnCleanup(func() {
		if w.drafts[key] != nil {
			commit()
		}
	})
	return commit
}

// commitDrafts applies what was typed in the fields the window closes
// with, which no frame takes away.
func (w *prefsWindow) commitDrafts() {
	for key, apply := range w.drafts {
		delete(w.drafts, key)
		apply()
	}
}

// closing applies what was typed in the fields the window closes with,
// and has the window in front show what failed, as this one no longer
// draws.
func (w *prefsWindow) closing() {
	w.commitDrafts()
	if len(w.errors) == 0 || len(w.m.wins) == 0 {
		return
	}
	errs := slices.Clone(w.errors)
	w.errors = w.errors[:0]
	h := w.m.wins[0]
	h.do(func() {
		for _, msg := range errs {
			h.a.fail("%s", msg)
		}
	})
}

// listSuggestions are what a list of a preference offers.
func (w *prefsWindow) listSuggestions(key string) []string {
	switch key {
	case "syncIgnored":
		return append([]string{settings.SyncSettings, settings.SyncKeybindings}, settings.PrefKeys...)
	case "fontFeatures":
		return []string{"calt=0", "liga=0", "zero", "ss01", "ss02", "ss03", "ss04", "ss05", "cv01", "cv02"}
	}
	return nil
}

// stylesControl edits the looks of the projects on the rail: a label and
// a color for each folder that has one, and what takes it away.
func (w *prefsWindow) stylesControl() {
	styles := func() map[string]settings.TabStyle {
		return prefValue[map[string]settings.TabStyle](w, "projectTabStyle")
	}
	ui.Column().Key("prefs-styles").Style(style.Gap(6)).Children(func() {
		liveOn(func() string {
			return strings.Join(slices.Sorted(maps.Keys(styles())), "\x00")
		}, func(joined string) {
			if joined == "" {
				ui.Text(locales.PrefsNoStyles()).Style(style.FontSize(12), style.TextColor(w.pc(func(p *palette) style.Color { return p.faint })))
				return
			}
			colors, colorLabels := []string{""}, []string{locales.PrefsStyleOwnColor()}
			for _, rc := range railColors {
				colors, colorLabels = append(colors, rc.name), append(colorLabels, rc.label())
			}
			for _, dir := range strings.Split(joined, "\x00") {
				w.styleRow(dir, styles, colors, colorLabels)
			}
		})
	})
}

// styleRow edits the look of the project of dir on the rail.
func (w *prefsWindow) styleRow(dir string, styles func() map[string]settings.TabStyle, colors, colorLabels []string) {
	st := func() settings.TabStyle { return styles()[dir] }
	ui.Row().Key("prefs-style-"+dir).Style(style.Gap(8), style.Align(style.Center), style.Padding(6, 10), style.Radius(6),
		style.Background(w.pc(func(p *palette) style.Color { return p.hover }))).Children(func() {
		ui.Text(shortenHome(dir)).Style(style.FontSize(12), style.TextColor(w.pc(func(p *palette) style.Color { return p.text })),
			style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		buf := ui.NewSignal(st().Label)
		in := ui.TextInput(buf).Placeholder(locales.PrefsStyleLabel())
		in.Key("prefs-style-label-" + dir).Label(locales.PrefsStyleLabel()).Style(style.Width(72))
		ui.Effect(func() {
			tick()
			if v := st().Label; !in.Focused() && v != buf.Peek() {
				buf.Set(v)
			}
		})
		in.OnChange(func() {
			s := st()
			s.Label = railLabel(buf.Peek())
			w.setTabStyle(dir, s)
		})
		chosen := prefSignal(func() string {
			if i := slices.Index(colors, st().Color); i >= 0 {
				return colorLabels[i]
			}
			return colorLabels[0]
		}, func(label string) {
			if i := slices.Index(colorLabels, label); i >= 0 {
				s := st()
				s.Color = colors[i]
				w.setTabStyle(dir, s)
			}
		})
		ui.Select(chosen, colorLabels).Key("prefs-style-color-" + dir).Label(locales.PrefsStyleColor()).Style(style.Width(130))
		liveOn(func() string { return st().Icon }, func(icon string) {
			if icon != "" {
				ui.Icon(iconImage).Style(style.FontSize(13), style.TextColor(w.pc(func(p *palette) style.Color { return p.muted }))).Tooltip(icon)
			}
		})
		x := ui.ButtonBase().Key("prefs-style-x-"+dir).Style(style.Width(24), style.Height(24), style.Radius(5), style.Align(style.Center), style.Justify(style.Center),
			frameStyle(func() style.Attr { return style.Hover(style.Background(w.pal.surfaceHover)) })).
			Label(locales.PrefsStyleRemove()).Tooltip(locales.PrefsStyleRemove())
		x.Children(func() {
			ui.Icon(iconX).Style(style.FontSize(12), style.TextColor(w.pc(func(p *palette) style.Color { return p.muted })))
		})
		x.OnClick(func() {
			w.setTabStyle(dir, settings.TabStyle{})
		})
	})
}

// setTabStyle gives the project of dir its look on the rail, letting go
// of the icon it no longer shows.
func (w *prefsWindow) setTabStyle(dir string, st settings.TabStyle) {
	old := w.m.s.ProjectTabStyle[dir].Icon
	w.m.s.SetTabStyle(dir, st)
	if st.Icon != old {
		w.m.forgetIcon(old)
	}
	for _, h := range w.m.wins {
		h.a.invalidate()
	}
}

// set makes raw the person's preference of key, in every window at once.
func (w *prefsWindow) set(key string, raw json.RawMessage) {
	p := w.m.s.Prefs
	if err := p.Set(key, raw); err != nil {
		w.errors = append(w.errors, err.Error())
		return
	}
	w.m.reload(p)
	w.m.s.Changed()
}

// setFolder has the folder choose raw for the preference of key, or no
// longer choose it for nil.
func (w *prefsWindow) setFolder(scope *prefFolder, key string, raw json.RawMessage) {
	if err := scope.f.Set(key, raw); err != nil {
		w.errors = append(w.errors, locales.FailSave(scope.f.Path, err.Error()))
	}
	a := scope.h.a
	a.post(a.folderPrefsChanged)
	w.invalidate()
}

// iconThemeSelect chooses the file icon theme: Mayoi's icons, or one a
// plugin that is on contributes. An id no plugin has shows as it is.
func (w *prefsWindow) iconThemeSelect(f settings.Field, get func() string, apply func(any)) {
	liveOn(func() string {
		ids := []string{""}
		for _, t := range pluginIconThemes() {
			ids = append(ids, t.contrib.ID+"\x01"+t.contrib.Label)
		}
		if v := get(); !slices.ContainsFunc(ids, func(id string) bool { id, _, _ = strings.Cut(id, "\x01"); return id == v }) {
			ids = append(ids, v+"\x01"+v)
		}
		return strings.Join(ids, "\x00")
	}, func(joined string) {
		var ids, labels []string
		for _, it := range strings.Split(joined, "\x00") {
			id, label, _ := strings.Cut(it, "\x01")
			if id == "" {
				label = "Mayoi"
			}
			ids, labels = append(ids, id), append(labels, label)
		}
		chosen := prefSignal(func() string {
			if i := slices.Index(ids, get()); i >= 0 {
				return labels[i]
			}
			return get()
		}, func(label string) {
			if j := slices.Index(labels, label); j >= 0 && ids[j] != get() {
				apply(ids[j])
			}
		})
		w.first(ui.Select(chosen, labels).Key("prefs-control-" + f.Key).Label(prefTitle(f.Key)).Style(style.MinWidth(180)))
	})
}
