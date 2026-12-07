package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/highlight"
	"mayoi/internal/workspace"
	"mayoi/locales"
)

// themeChoice is a theme of the box of the color themes: its id in the
// settings, its name and what it looks like, in a few words.
type themeChoice struct {
	id    string
	name  func() string
	about func() string
}

var builtinThemes = []themeChoice{
	{"", func() string { return "Mayoi" }, locales.ThemeAboutMayoi},
	{themeMatrix, locales.CmdViewThemeMatrix, locales.ThemeAboutMatrix},
	{themeClaude, func() string { return "Claude" }, locales.ThemeAboutClaude},
	{themeQoder, func() string { return "Qoder" }, locales.ThemeAboutQoder},
	{themeGrokBot, func() string { return "Grok Bot" }, locales.ThemeAboutGrokBot},
	{themeCursor, func() string { return "Cursor" }, locales.ThemeAboutCursor},
	{themePurpleGold, locales.CmdViewThemePurpleGold, locales.ThemeAboutPurpleGold},
	{themePumpkin, locales.CmdViewThemePumpkin, locales.ThemeAboutPumpkin},
	{themeWitchsBrew, locales.CmdViewThemeWitchsBrew, locales.ThemeAboutWitchsBrew},
	{themeBloodMoon, locales.CmdViewThemeBloodMoon, locales.ThemeAboutBloodMoon},
	{themeGTAVI, func() string { return "GTA VI" }, locales.ThemeAboutGTAVI},
}

// themeAppearances are the appearances the box chooses between, as the
// settings name them, in the order of its switch.
var themeAppearances = []string{"", "light", "dark"}

// themePicker is the box of the color themes. The window takes each theme
// as the choice moves to it, and each appearance as it is switched to:
// Return keeps them, and Escape goes back to those the box opened on.
type themePicker struct {
	// keys are what the keys of its field do.
	keys  func(ui.KeyEvent) bool
	open  bool
	query string
	sel   int
	moved bool
	// wasTheme and wasAppearance are the settings' as the box opened.
	wasTheme, wasAppearance string
	results                 []workspace.Match // the themes the query matches
	shown                   string            // the query the results are of
	stale                   bool
}

// openThemePicker shows the box of the color themes, on the window's.
func (a *app) openThemePicker() {
	a.themes = themePicker{open: true, stale: true, wasTheme: a.settings.Theme, wasAppearance: a.settings.Appearance}
}

// closeThemePicker hides the box: keep keeps the theme and the appearance
// it shows, or else the window goes back to those it opened on.
func (a *app) closeThemePicker(keep bool) {
	tp := &a.themes
	if !tp.open {
		return
	}
	tp.open = false
	switch {
	case keep && (a.settings.Theme != tp.wasTheme || a.settings.Appearance != tp.wasAppearance):
		a.themeChanged()
	case !keep:
		a.previewTheme(tp.wasTheme, tp.wasAppearance)
	}
	if a.focus != paneTerminal {
		a.focusColumn()
	}
}

// previewTheme shows the windows in a theme and an appearance without
// saving them in the settings. This window goes to it at once, rather
// than fading, as the keys go through the themes.
func (a *app) previewTheme(theme, appearance string) {
	if a.settings.Theme == theme && a.settings.Appearance == appearance {
		return
	}
	a.fade.snap = true
	a.settings.Theme, a.settings.Appearance = theme, appearance
	a.host.setTheme(theme, appearance)
}

// previewChoice shows the windows in the theme of a row of the results.
func (a *app) previewChoice(i int) {
	tp := &a.themes
	if i < 0 || i >= len(tp.results) {
		return
	}
	a.previewTheme(allThemes()[tp.results[i].Index].id, a.settings.Appearance)
}

// switchAppearance moves the appearance by by along the box's switch.
func (a *app) switchAppearance(by int) {
	i := 0
	for j, ap := range themeAppearances {
		if ap == a.settings.Appearance {
			i = j
		}
	}
	i = min(max(i+by, 0), len(themeAppearances)-1)
	a.previewTheme(a.settings.Theme, themeAppearances[i])
}

// themePickerView shows the box of the color themes while it is open.
func (a *app) themePickerView() {
	tp := &a.themes
	a.pickerBox(func() bool { return tp.open }, 560, locales.ThemeLabel(), func() { a.closeThemePicker(false) }, func(ui.Element) {
		ui.Row().Style(style.Padding(10, 14), style.Gap(10), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(follow(func() style.Color { return a.pal.border }))).Children(func() {
			ui.Icon(iconSparkles).Style(style.FontSize(15), style.TextColor(follow(func() style.Color { return a.pal.muted })))
			tp.keys = func(ev ui.KeyEvent) bool {
				move := func(to int) {
					to = min(max(to, 0), len(tp.results)-1)
					if to >= 0 && to != tp.sel {
						tp.sel, tp.moved = to, true
						a.previewChoice(to)
					}
				}
				switch {
				case ev.Mods == 0 && ev.Key == ui.KeyDown:
					move(tp.sel + 1)
				case ev.Mods == 0 && ev.Key == ui.KeyUp:
					move(tp.sel - 1)
				case ev.Mods == 0 && ev.Key == ui.KeyEnter:
					a.post(func() { a.closeThemePicker(true) })
				default:
					return false
				}
				return true
			}
			in := a.pickerField("theme-input", &tp.query, locales.ThemePlaceholder(), locales.ThemeLabel(), &tp.keys, nil)
			in.ReadOnly(follow(a.chording))
			// ← and → switch the appearance while there is no query for
			// the caret to move in.
			a.takeKeys(in.Element, placeInput, func(ev ui.InputEvent) bool {
				if ev.Kind != ui.InputKeyDown || ev.Mods != 0 || tp.query != "" {
					return false
				}
				switch ev.Key {
				case ui.KeyLeft:
					a.switchAppearance(-1)
				case ui.KeyRight:
					a.switchAppearance(1)
				default:
					return false
				}
				return true
			})
			ui.Keep(fmt.Sprintf("theme-appearance-%p", tp), a.appearanceSwitch)
		})
		live(a.themeResults)
	})
}

// themeResults are the themes the box lists for the query, as the frame
// shows them.
func (a *app) themeResults() {
	tp := &a.themes
	p := a.pal
	if tp.stale || tp.shown != tp.query {
		q := strings.TrimSpace(tp.query)
		names := make([]string, len(allThemes()))
		for i, t := range allThemes() {
			names[i] = t.name()
		}
		tp.results = workspace.Fuzzy(names, q, len(names))
		if q == "" {
			tp.results = tp.results[:0]
			for i := range names {
				tp.results = append(tp.results, workspace.Match{Index: i})
			}
		}
		// The row of the theme shown, or else the first, which the window
		// then shows.
		sel := -1
		for i, m := range tp.results {
			if allThemes()[m.Index].id == a.settings.Theme {
				sel = i
			}
		}
		if tp.sel = max(sel, 0); sel < 0 {
			a.previewChoice(0)
		}
		// The chosen row comes into view, as the box opens or the query changes.
		tp.moved = true
		tp.shown, tp.stale = tp.query, false
	}
	if len(tp.results) > 0 {
		keptScroll(fmt.Sprintf("theme-results-%p", tp), style.Of(style.MaxHeight(420), style.Padding(6)), func() {
			for i := range tp.results {
				a.themeRow(i)
			}
			tp.moved = false
		})
	} else {
		ui.Text(locales.ThemeNoMatches()).Style(style.FontSize(13), style.TextColor(p.muted), style.Padding(12, 16))
		tp.moved = false
	}
	a.themeFooter()
}

// appearanceSwitch is the switch of the appearance in the box's head:
// the system's, light or dark. It greys out under the themes that are
// always dark.
func (a *app) appearanceSwitch() ui.Element {
	sel := prefSignal(func() int {
		for i, ap := range themeAppearances {
			if ap == a.settings.Appearance {
				return i
			}
		}
		return 0
	}, func(i int) { a.previewTheme(a.settings.Theme, themeAppearances[i]) })
	return ui.Segmented(sel,
		locales.CmdViewAppearanceSystem(), locales.CmdViewAppearanceLight(), locales.CmdViewAppearanceDark()).Key("theme-appearance").
		Style(style.FontSize(12), style.NoShrink(true)).Label(locales.ThemeAppearance()).
		Disabled(follow(func() bool { return alwaysDark(a.settings.Theme) })).
		Tooltip(func() string {
			tick()
			if alwaysDark(a.settings.Theme) {
				return locales.ThemeAlwaysDark()
			}
			return ""
		})
}

// themeFooter is the box's foot, with its keys.
func (a *app) themeFooter() {
	p := a.pal
	ui.Row().Style(style.Height(30), style.Padding(0, 14), style.Gap(14), style.Align(style.Center), style.Background(p.hover), style.BorderColor(p.border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		hint := func(keys, label string) {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				a.keycaps(keys)
				ui.Text(label).Style(style.FontSize(11.5), style.TextColor(p.muted), style.SingleLine(true))
			})
		}
		hint("↑↓", locales.QuickNavigate())
		hint("←→", locales.ThemeAppearance())
		hint("⏎", locales.ThemeKeep())
		hint("esc", locales.QuickClose())
	})
}

// themeRow is a row of the box of the color themes: a little window in
// the theme's colors, with its character, its name with the characters
// the query matched in the accent color, what it looks like, and a check
// on the theme the box opened on.
func (a *app) themeRow(i int) {
	tp := &a.themes
	p := a.pal
	m := tp.results[i]
	t := allThemes()[m.Index]
	row := ui.ButtonBase().Key("theme:"+t.id).Style(style.Padding(6, 8), style.Gap(12), style.Radius(8), style.Justify(style.Start), style.Align(style.Center)).
		Label(t.name())
	if i != tp.sel {
		row.Style(style.Hover(style.Background(p.hover)))
	}
	if i == tp.sel && tp.moved {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
	row.OnClick(func() {
		a.post(func() {
			tp.sel = i
			a.previewChoice(i)
			a.closeThemePicker(true)
		})
	})
	row.Style(hoverFade)
	row.Children(func() {
		a.pickMark(i == tp.sel)
		a.themeSwatch(t.id, i == tp.sel)
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
			ui.Spans(a.matchSpans(t.name(), 0, m.Positions, p.text)).Style(style.FontSize(13.5), style.FontWeight(550), style.SingleLine(true))
			ui.Text(t.about()).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1))
		})
		if t.id == tp.wasTheme {
			ui.Icon(iconCheck).Key("theme-check").Style(style.FontSize(14), style.TextColor(p.accent)).Style(dotPop)
		}
	})
}

// Sizes of a theme's little window.
const swatchW, swatchH = 92, 56

// themeSwatch draws a little window in a theme's colors, in the
// appearance the window is in: its sidebar, a few lines of code, the
// caret, and the theme's character at the side. The chosen row's
// character blinks and bobs, as in the status bar.
func (a *app) themeSwatch(theme string, chosen bool) {
	dark := a.pal.dark
	switch a.settings.Appearance {
	case "light":
		dark = false
	case "dark":
		dark = true
	}
	q := paletteFor(theme, dark)
	m := themeMascotOf(theme)
	live := chosen && !a.mascotStill()
	ui.Box().Key("swatch").Style(style.Width(swatchW), style.Height(swatchH)).Style(style.NoShrink(true), style.Radius(7), style.Background(q.editor), style.BorderWidth(1), style.BorderColor(q.border), style.Overflow(style.Clip), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: paletteFadeFor, Ease: ui.EaseOut}, Colors: true})).
		Draw(func(pt *ui.Painter, r ui.Rect) { paintSwatch(pt, r, q, m, 1, live) })
}

// paintSwatch paints a theme's little window in r, of the palette q and
// the character m, nil for none, at k times the size of the box's: live
// has the character blink and bob.
func paintSwatch(pt *ui.Painter, r ui.Rect, q *palette, m *mascot, k float32, live bool) {
	at := func(x, y, w, h float32) ui.Rect { return ui.Rect{X: r.X + x*k, Y: r.Y + y*k, W: w * k, H: h * k} }
	// The sidebar, floating at the side, and the tab strip.
	pt.Fill(ui.Rect{X: r.X + 3*k, Y: r.Y + 3*k, W: 16 * k, H: r.H - 6*k}, q.chrome, 4*k)
	pt.Fill(at(6, 7, 10, 2.5), q.muted.Alpha(0.6), 1.25*k)
	pt.Fill(at(6, 12, 8, 2.5), q.accent, 1.25*k)
	pt.Fill(at(6, 17, 9, 2.5), q.muted.Alpha(0.6), 1.25*k)
	// Code, a run of words to a line in the colors of the syntax.
	s := q.syntax
	lines := [][]struct {
		w   float32
		col style.Color
	}{
		{{9, s[highlight.Keyword]}, {14, s[highlight.Function]}},
		{{6, s[highlight.Keyword]}, {15, s[highlight.String]}},
		{{8, s[highlight.Variable]}, {10, s[highlight.Type]}, {6, s[highlight.Number]}},
		{{18, s[highlight.Comment]}},
	}
	for li, words := range lines {
		x, y := float32(24), 10+float32(li)*9.5
		if li == 1 || li == 2 {
			x += 4
		}
		for _, wd := range words {
			pt.Fill(at(x, y, wd.w, 3), wd.col, 1.5*k)
			x += wd.w + 2.5
		}
		if li == 2 {
			// The caret, after the last word.
			pt.Fill(at(x, y-1.5, 1.2, 6), q.accent, 0)
		}
	}
	if m == nil {
		return
	}
	cell := 1.25 * k
	mw, mh := m.size(cell)
	var pose mascotPose
	if live {
		var hold time.Duration
		pose, hold = poseAt(pt.Now(), false)
		pt.RepaintAfter(hold)
	}
	m.draw(q, pt, ui.Rect{X: r.X + r.W - mw - 5*k, Y: r.Y + r.H - mh - 3*k, W: mw, H: mh}, cell, q.editor, pose)
}
