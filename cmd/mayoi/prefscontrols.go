package main

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/highlight"
	"mayoi/internal/settings"
	"mayoi/locales"
)

// The controls of the settings window beyond the theme's widgets: the
// themes as little windows, sliders for the numbers, a switch of a few
// options, the code in the fonts chosen, and the toasts that undo.

// The size of a theme's little window in the settings window.
const themeTileW, themeTileH = 116, 70

// themeRing is the identity of the ring around the theme chosen, which
// slides from tile to tile as the choice moves.
type themeRing struct{}

// themeTiles chooses the theme from a little window of each, in the
// appearance the settings window is in: the one chosen ringed, the ring
// sliding to the one clicked as every window fades to it. The arrows move
// the choice while a tile has the keyboard.
func (w *prefsWindow) themeTiles(get func() string, apply func(any)) {
	dark := func(id string) bool {
		d := w.pal.dark
		switch w.m.s.Appearance {
		case "light":
			d = false
		case "dark":
			d = true
		}
		return d || alwaysDark(id)
	}
	liveOn(func() string {
		var ids []string
		for _, t := range allThemes() {
			ids = append(ids, t.id)
		}
		return strings.Join(ids, "\x00")
	}, func(string) {
		themes := allThemes()
		sel := prefSignal(func() int {
			return max(slices.IndexFunc(themes, func(t themeChoice) bool { return t.id == get() }), 0)
		}, func(i int) { apply(themes[i].id) })
		tiles := ui.SegmentedBase(sel)
		tiles.Group.Key("prefs-themes").Style(style.Wrap(true), style.Gap(10)).Label(prefTitle("theme")).Children(func() {
			for i, t := range themes {
				q := func() *palette { return paletteFor(t.id, dark(t.id)) }
				m := themeMascotOf(t.id)
				w.pickTile(tiles, sel, i, t.name(), t.about(), themeTileW, themeTileH, 8, themeRing{}, func(edge func(on bool) style.Attr) {
					sw := ui.Box().Key("swatch").Style(style.Width(themeTileW), style.Height(themeTileH), style.Radius(8), style.BorderWidth(1), style.Overflow(style.Clip), hoverFade,
						style.Background(follow(func() style.Color { return q().editor })),
						frameStyle(func() style.Attr { return edge(sel.Get() == i) }))
					sw.Draw(func(pt *ui.Painter, r ui.Rect) { paintSwatch(pt, r, q(), m, themeTileH/float32(swatchH), false) })
					ui.Effect(func() {
						tick()
						sw.Repaint()
					})
				})
			}
		})
	})
}

// pickTile is the i-th tile of a picker of tiles of width, and of height
// under its name, of radius, whose face makes its face given how its
// edge looks: lifted under the pointer, pressed in as it is pressed, and
// ringed while chosen, the ring matched by match sliding from the tile
// chosen before.
func (w *prefsWindow) pickTile(parts *ui.SegmentedParts, sel *ui.Signal[int], i int, name, about string, width, height, radius float32, match any, face func(edge func(on bool) style.Attr)) {
	on := func() bool { return sel.Get() == i }
	tile := parts.Segment().Style(style.Direction(style.Vertical), style.Width(width), style.Gap(7), style.Align(style.Center)).Label(name).FocusRing(false).Group()
	if about != "" {
		tile.Tooltip(about)
	}
	if sel.Peek() == i {
		w.first(tile)
	}
	edge := func(chosen bool) style.Attr {
		if chosen {
			return style.BorderColor(w.pal.border)
		}
		return style.Of(style.BorderColor(w.pal.border), style.GroupHover(style.BorderColor(w.pal.muted.Alpha(0.6))))
	}
	tile.Children(func() {
		frame := ui.Box().Key("frame").Style(style.Width(width), style.Height(height), style.NoShrink(true),
			style.GroupHover(style.Y(-2)), style.GroupPressed(style.Y(0), style.Scale(0.97)), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}))
		frame.Children(func() {
			face(edge)
			ui.Show(on, func() { w.chosenMarks(tile, radius, match) })
		})
		ui.Text(name).Key("name").Style(style.FontSize(12), style.SingleLine(true), style.MaxWidth(width), frameStyle(func() style.Attr {
			if on() {
				return style.Of(style.TextColor(w.pal.text), style.FontWeight(600))
			}
			return style.Of(style.TextColor(w.pal.muted), style.FontWeight(400))
		}))
	})
}

// chosenMarks marks the tile chosen of a picker, whose frame of radius it
// is in: an accent ring that slides from the tile chosen before, matched
// by match, and a check.
func (w *prefsWindow) chosenMarks(tile ui.Element, radius float32, match any) {
	ui.Box().Key("ring").Style(style.Position(style.Absolute), style.Left(-4), style.Top(-4), style.Right(-4), style.Bottom(-4), style.Radius(radius+3), style.BorderWidth(2),
		style.BorderColor(w.pc(func(p *palette) style.Color { return p.accent })),
		frameStyle(func() style.Attr {
			if tile.FocusVisible() {
				return style.Shadow(style.BoxShadow{Spread: 3, Color: w.pal.accent.Alpha(0.25)})
			}
			return style.Attr{}
		}),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionMove, Ease: ui.EaseInOut}, Position: true, Size: true, Colors: true, Shadow: true, Match: match}))
	ui.Box().Key("check").Style(style.Position(style.Absolute), style.Top(-7), style.Right(-7), style.Width(18), style.Height(18), style.Radius(9), style.BorderWidth(2), style.Justify(style.Center), style.Align(style.Center), dotPop,
		style.Background(w.pc(func(p *palette) style.Color { return p.fill })),
		style.BorderColor(w.pc(func(p *palette) style.Color { return p.editor }))).Children(func() {
		ui.Icon(iconCheck).Style(style.FontSize(10), style.TextColor(w.pc(func(p *palette) style.Color { return p.fillText })))
	})
}

// The size of an app icon's tile in the settings window, and of the icon
// in it.
const appIconTileW, appIconSize = 96, 64

// appIconRing is the identity of the ring around the app icon chosen.
type appIconRing struct{}

// appIconTiles chooses the app icon from a tile of each, the one chosen
// ringed as the themes' are; an icon this version doesn't know shows as
// Mayoi's own. The arrows move the choice while a tile has the keyboard.
func (w *prefsWindow) appIconTiles(get func() string, apply func(any)) {
	f, _ := settings.FieldOf("appIcon")
	sel := prefSignal(func() int { return max(slices.Index(f.Options, appIconID(get())), 0) }, func(i int) { apply(f.Options[i]) })
	tiles := ui.SegmentedBase(sel)
	tiles.Group.Key("prefs-app-icons").Style(style.Wrap(true), style.Gap(10)).Label(prefTitle("appIcon")).Children(func() {
		for i, id := range f.Options {
			w.pickTile(tiles, sel, i, prefOption("appIcon", id), "", appIconTileW, appIconTileW, 12, appIconRing{}, func(edge func(on bool) style.Attr) {
				ui.Box().Key("card").Style(style.Width(appIconTileW), style.Height(appIconTileW), style.Radius(12), style.BorderWidth(1), style.Justify(style.Center), style.Align(style.Center), hoverFade,
					style.Background(w.pc(func(p *palette) style.Color { return p.text.Alpha(0.04) })),
					frameStyle(func() style.Attr { return edge(sel.Get() == i) })).Children(func() {
					if b := appIconBitmaps()[id]; b != nil {
						ui.Image(b).Key("icon").Style(style.Width(appIconSize), style.Height(appIconSize))
					}
				})
			})
		}
	})
}

// toggle is a switch of the window, as the theme's but that answers the
// pointer: its track darkens under it, and its knob stretches toward
// where it goes while held, as UISwitch's does. The knob slides, and the
// track fills with the accent, as it turns on.
func (w *prefsWindow) toggle(on *ui.Signal[bool]) ui.Element {
	c := ui.Current()
	t := c.Theme()
	rtl := c.Direction() == ui.RightToLeft
	sw := ui.SwitchBase(on).Style(style.Width(t.Space(9)), style.Height(t.Space(5)), style.Radius(t.Space(2.5)))
	hovering, holding := ui.NewSignal(false), ui.NewSignal(false)
	sw.OnHover(hovering.Set)
	sw.OnPress(holding.Set)
	pos := ui.AnimateTo(func() float32 { return unit(on.Get()) }, ui.Animation{Duration: motionShow, Ease: ui.EaseOut})
	hover := ui.AnimateTo(func() float32 { return unit(hovering.Get()) }, ui.Animation{Duration: motionHover, Ease: ui.EaseOut})
	hold := ui.AnimateTo(func() float32 { return unit(holding.Get()) }, ui.Animation{Duration: motionTap, Ease: ui.EaseOut})
	sw.Style(style.Background(func() style.Color {
		tick()
		p := w.pal
		off := p.text.Alpha(0.16).Mix(p.text.Alpha(0.26), hover.Get())
		lit := p.fill.Mix(p.fillHover, hover.Get())
		return off.Mix(lit, pos.Get())
	}))
	sw.Draw(func(pt *ui.Painter, r ui.Rect) {
		in := t.Space(0.5)
		d := r.H - 2*in
		// Held, the knob grows by a fifth, from its end on the side it
		// came from: it reaches for the other.
		kw := d * (1 + 0.2*hold.Peek())
		at := pos.Peek()
		if rtl {
			at = 1 - at
		}
		knob := ui.Rect{X: r.X + in + at*(r.W-2*in-kw), Y: r.Y + in, W: kw, H: d}
		pt.Shadow(knob, d/2, 0, 1, 3, 0, w.pal.liftShadow())
		pt.Fill(knob, style.RGB(255, 255, 255), d/2)
	})
	ui.Effect(func() {
		pos.Get()
		hold.Get()
		sw.Repaint()
	})
	return sw
}

// segmentThumb is the identity of the face under the option chosen of a
// switch of options, which slides to the one clicked.
type segmentThumb struct{ key string }

// segmented chooses one of labels, the one sel holds, as a segmented
// control does: the face under the option chosen slides to the one
// clicked.
func (w *prefsWindow) segmented(key string, sel *ui.Signal[int], labels []string, label string, disabled func() bool) {
	parts := ui.SegmentedBase(sel)
	parts.Group.Key(key).Style(style.Align(style.Stretch), style.Padding(2), style.Gap(2), style.Radius(7), style.BorderWidth(1),
		style.Background(w.pc(func(p *palette) style.Color { return p.text.Alpha(0.05) })),
		style.BorderColor(w.pc(func(p *palette) style.Color { return p.border }))).
		Label(label).Children(func() {
		for i, text := range labels {
			on := func() bool { return sel.Get() == i }
			seg := parts.Segment().Style(style.Padding(3, 12), style.Radius(5), hoverFade, frameStyle(func() style.Attr {
				if on() || disabled() {
					return style.Attr{}
				}
				return style.Hover(style.Background(w.pal.hover))
			})).Label(text).Disabled(disabled).Group()
			if sel.Peek() == i {
				w.first(seg)
			}
			seg.Children(func() {
				ui.Show(on, func() {
					face := style.Palette.Surface
					if w.pal.dark {
						face = style.Palette.SurfacePressed
					}
					ui.Box().Key("thumb").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Radius(5), style.BorderWidth(1),
						style.BorderColor(w.pc(func(p *palette) style.Color { return p.border })), style.Background(face),
						frameStyle(func() style.Attr { return style.Shadow(style.BoxShadow{Y: 1, Blur: 2, Color: w.pal.liftShadow()}) }),
						ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionMove, Ease: ui.EaseInOut}, Position: true, Size: true, Colors: true, Shadow: true, Match: segmentThumb{key}}))
				})
				// The label takes the room, and a copy of it shows over the
				// face, as what is placed paints over what is laid out.
				ui.Text(text).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true), style.Opacity(0))
				ui.Row().Key("label").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
					ui.Text(text).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true), frameStyle(func() style.Attr {
						p := w.pal
						col := p.muted
						if on() {
							col = p.text
						}
						if disabled() {
							return style.TextColor(col.Alpha(0.5))
						}
						if on() {
							return style.TextColor(col)
						}
						return style.Of(style.TextColor(col), style.GroupHover(style.TextColor(p.text)))
					}))
				})
			})
		}
	})
}

// segmentedFits reports whether the options of a preference fit in a
// switch of them, rather than a menu: a few, of short names.
func segmentedFits(labels []string) bool {
	n := 0
	for _, l := range labels {
		n += utf8.RuneCountInString(l)
	}
	return len(labels) <= 3 && n <= 28
}

// prefSliders are the numbers the window sets with a slider, which shows
// the value as it moves: those whose range a slider spans well.
var prefSliders = map[string]bool{"zoomLevel": true, "fontSize": true, "fontWeight": true, "lineHeight": true}

// sliderControl sets a number of the preferences with a slider, its
// value beside it and a stepper for a step at a time. Dragging changes
// only what the window shows, the code of the fonts too: the value
// applies as the slider is let go, so the windows lay out once.
func (w *prefsWindow) sliderControl(f settings.Field, apply func(any)) {
	get := func() float64 { return prefValue[float64](w, f.Key) }
	buf := w.numbers[f.Key]
	if buf == nil {
		buf = new(float64)
		w.numbers[f.Key] = buf
	}
	*buf = get()
	v := ui.NewSignal(*buf)
	ui.Effect(func() {
		tick()
		if x := get(); w.held != f.Key && x != v.Peek() {
			v.Set(x)
		}
	})
	ui.Watch(v.Get, func(x, _ float64) {
		*buf = x
		requestFrame()
		if w.held != f.Key && x != get() {
			apply(x)
		}
	})
	ui.Row().Key("prefs-slider-"+f.Key).Style(style.Gap(10), style.Align(style.Center)).Children(func() {
		s := w.first(ui.StepSlider(v, f.Min, f.Max, f.Step).Key("slider").Style(style.Width(168)).Label(prefTitle(f.Key)))
		s.OnPress(func(down bool) {
			if down {
				w.held = f.Key
				return
			}
			w.held = ""
			if x := v.Peek(); x != get() {
				apply(x)
			}
			requestFrame()
		})
		ui.Text(func() string { return prefNumber(f.Key, v.Get()) }).Key("value").Style(style.FontSize(12), style.FontWeight(500), style.FontFeatures("tnum"),
			style.TextColor(w.pc(func(p *palette) style.Color { return p.text })), style.Width(54), style.TextAlign(style.End), style.SingleLine(true)).
			ContentTransition(ui.ContentTransition{Numeric: true})
		ui.Stepper(v, f.Min, f.Max, f.Step).Key("stepper").Label(prefTitle(f.Key))
	})
}

// liveNumber is a number of the preferences as the window shows it: as
// its slider is, while it is dragged.
func (w *prefsWindow) liveNumber(key string, v float64) float64 {
	if w.held == key && w.numbers[key] != nil {
		return *w.numbers[key]
	}
	return v
}

// prefNumber is how the value of a number of the preferences reads
// beside its slider.
func prefNumber(key string, v float64) string {
	switch key {
	case "zoomLevel":
		return fmt.Sprintf("%.0f%%", 100*math.Pow(1.2, v))
	case "fontSize":
		return strconv.FormatFloat(v, 'f', -1, 64) + " pt"
	case "lineHeight":
		return strconv.FormatFloat(v, 'f', 2, 64)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// prefFonts are the text preferences set by the font picker.
var prefFonts = map[string]bool{"fontFamily": true, "terminalFontFamily": true}

// fontFamilies lists the available font families once, off the UI thread.
func (w *prefsWindow) fontFamilies(current string) []string {
	if !w.familiesAsked && w.win != nil {
		w.familiesAsked = true
		win := w.win
		go func() {
			names := visibleFontNames(ui.FontFamilies())
			win.Update(func() {
				w.families = names
				requestFrame()
			})
		}()
	}
	if !w.monospacedFontsOnly {
		return w.families.all
	}
	// Keep the installed family already in use among the choices.
	mono := w.families.monospaced
	current = strings.TrimSpace(current)
	nonMono := w.families.all[len(mono):]
	if i := slices.IndexFunc(nonMono, func(name string) bool { return strings.EqualFold(name, current) }); i >= 0 {
		return append(slices.Clone(mono), nonMono[i])
	}
	return mono
}

type fontFamilyNames struct {
	all, monospaced []string
}

// visibleFontNames puts known monospaced families first. Some coding
// fonts lack the system's monospace trait, so every visible family is offered.
func visibleFontNames(families []ui.FontFamily) fontFamilyNames {
	var mono, other []string
	for _, f := range families {
		if strings.HasPrefix(f.Name, ".") {
			continue
		}
		if f.Monospaced {
			mono = append(mono, f.Name)
		} else {
			other = append(other, f.Name)
		}
	}
	return fontFamilyNames{all: append(mono, other...), monospaced: mono}
}

// fontOptions are the families the picker of the fonts offers for what
// is typed in it, "" for all: the system's monospaced font first, then
// those that start with it, then those that have it.
func fontOptions(families []string, typed string) []string {
	all := append([]string{"monospace"}, families...)
	q := strings.ToLower(strings.TrimSpace(typed))
	if q == "" {
		return all
	}
	var starts, has []string
	for _, f := range all {
		switch l := strings.ToLower(f); {
		case strings.HasPrefix(l, q):
			starts = append(starts, f)
		case strings.Contains(l, q):
			has = append(has, f)
		}
	}
	return append(starts, has...)
}

const (
	fontPickerWidth = 240
	fontRowHeight   = 28
	fontVisibleRows = 9
)

// fontPickerState is what the picker of the fonts keeps while it shows:
// whether it filters by what is typed, the family the arrows or the
// pointer are on (-1 for none), and whether the pointer opened it.
type fontPickerState struct {
	filtering, pointerOpened bool
	highlight                int
	filter                   ui.Element
	list                     *ui.ListElement[string, string]
}

// openPicker starts at the first family; the arrows may then select one.
func (s *fontPickerState) openPicker(open *ui.Signal[bool], pointer bool) {
	s.filtering, s.pointerOpened = false, pointer
	s.highlight = -1
	open.Set(true)
	s.scrollTo(0)
}

// scrollTo brings the i-th family into view.
func (s *fontPickerState) scrollTo(i int) {
	if s.list != nil {
		s.list.ScrollTo(i, 0)
	}
}

// fontPicker previews the family highlighted by the arrows or pointer.
// Enter picks it, or applies the text directly when no family is highlighted.
func (w *prefsWindow) fontPicker(f settings.Field, get func() string, apply func(any)) {
	open := ui.NewSignal(false)
	st := &fontPickerState{highlight: -1}
	buf := ui.NewSignal(get())
	names := func() []string {
		query := ""
		if st.filtering {
			query = buf.Get()
		}
		return fontOptions(w.fontFamilies(get()), query)
	}
	var in *ui.TextInputElement
	field := ui.Box().Key("prefs-control-" + f.Key).Style(style.Width(fontPickerWidth))
	field.Children(func() {
		in = ui.TextInputBase(buf)
		if ph := prefText("prefHint", f.Key); ph != prefKey("prefHint", f.Key) {
			in.Placeholder(ph)
		}
		w.first(in.Key("font").Role(ui.RoleComboBox).
			Style(style.Height(30), style.Padding(0, 30, 0, 10), style.Radius(6), style.Background(style.Palette.Surface), style.BorderWidth(1), style.FontSize(12.5),
				style.Font(follow(func() string { return monoFallback(get()) })),
				style.TextColor(w.pc(func(p *palette) style.Color { return p.text })),
				frameStyle(func() style.Attr {
					if in.Focused() || st.filter.Valid() && st.filter.Focused() {
						return style.BorderColor(w.pal.accent)
					}
					return style.BorderColor(w.pal.border)
				})).Style(fieldFocus).
			Label(prefTitle(f.Key)).Expanded(open))
		arrow := ui.ButtonBase().Key("arrow").Style(style.Position(style.Absolute), style.Right(4), style.Top(4), style.Width(22), style.Height(22), style.Radius(5), style.Align(style.Center), style.Justify(style.Center), hoverFade,
			frameStyle(func() style.Attr { return style.Hover(style.Background(w.pal.hover)) })).
			Label(locales.PrefsFontsShow()).KeepFocus()
		arrow.OnClick(func() {
			if open.Peek() {
				open.Set(false)
			} else {
				st.openPicker(open, !arrow.FocusVisible())
			}
			in.Focus()
		})
		arrow.Children(func() {
			ui.Icon(iconChevronDown).Key("chevron").Style(style.FontSize(12), style.TextColor(w.pc(func(p *palette) style.Color { return p.muted })),
				style.Dynamic(func() style.Attr {
					if open.Get() {
						return style.Rotate(180)
					}
					return style.Rotate(0)
				}), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}))
		})
	})
	choose := func(name string) {
		open.Set(false)
		buf.Set(name)
		delete(w.drafts, f.Key)
		if name != get() {
			apply(name)
		}
	}
	commit := w.draft(f.Key, in, buf, get, func(x string) {
		// The editor requires a family while the terminal can inherit it.
		if f.Key != "fontFamily" || strings.TrimSpace(x) != "" {
			apply(x)
		}
	})
	in.OnChange(func() {
		if !open.Peek() {
			st.openPicker(open, false)
		}
		st.filtering, st.highlight = true, 0
		st.scrollTo(0)
	})
	in.OnClick(func() {
		if !open.Peek() {
			st.openPicker(open, true)
		}
	})
	move := func(direction int) {
		opened := !open.Peek()
		if opened {
			st.openPicker(open, false)
		}
		n := len(ui.Untrack(names))
		if n == 0 {
			return
		}
		if opened && direction < 0 {
			st.highlight = n - 1
		} else {
			st.highlight = max(0, min(st.highlight+direction, n-1))
		}
		st.scrollTo(st.highlight)
		requestFrame()
	}
	in.OnShortcut(0, ui.KeyDown, func() { move(1) })
	in.OnShortcut(0, ui.KeyUp, func() { move(-1) })
	in.OnSubmit(func() {
		if all := ui.Untrack(names); open.Peek() && st.highlight >= 0 && st.highlight < len(all) {
			choose(all[st.highlight])
			return
		}
		commit()
	})
	// The picker closes as the keyboard leaves the field and its filter.
	ui.Effect(func() {
		tick()
		if !in.Focused() && !(st.filter.Valid() && st.filter.Focused()) && open.Peek() {
			open.Set(false)
		}
	})
	// The code of the fonts shows the family highlighted.
	if f.Key == "fontFamily" {
		ui.Effect(func() {
			tick()
			peek := ""
			if all := names(); open.Get() && st.highlight >= 0 && st.highlight < len(all) {
				peek = all[st.highlight]
			}
			if peek != w.peek {
				w.peek = peek
				requestFrame()
			}
		})
	}
	ui.PopoverBase(field, open, func(panel ui.Element) {
		w.pal.floatShadow(panel.Style(style.Width(fontPickerWidth), style.Padding(4), style.Radius(8), style.Background(style.Palette.Surface), style.BorderWidth(1),
			style.BorderColor(w.pc(func(p *palette) style.Color { return p.border }))).KeepFocus(), false)
		if st.pointerOpened {
			dropIn(panel, 4)
		}
		label := locales.PrefsFontsMonospacedOnly()
		filter := ui.Checkbox(bound(&w.monospacedFontsOnly), label).Key("font-filter").Ref(&st.filter).
			Label(label).Style(style.Height(fontRowHeight), style.Padding(0, 8), style.Align(style.Center))
		in.OnShortcut(0, ui.KeyTab, func() { st.filter.Focus() })
		filter.OnShortcut(ui.Shift, ui.KeyTab, func() { in.Focus() })
		filter.OnChange(func() {
			st.highlight = -1
			st.scrollTo(0)
		})
		empty := func() bool { tick(); return len(names()) == 0 }
		ui.Show(empty, func() {
			ui.Text(locales.PrefsFontsNoMatches()).Style(style.Padding(6, 8), style.FontSize(13), style.TextColor(w.pc(func(p *palette) style.Color { return p.muted })))
		}, func() {
			w.fontList(st, in, get, follow(names), choose)
		})
	})
}

// fontList is the list of the families of the picker of the fonts.
func (w *prefsWindow) fontList(st *fontPickerState, in *ui.TextInputElement, get func() string, names func() []string, choose func(string)) {
	st.list = ui.List(names, func(name string) string { return name }, func(name string, r ui.ListRow) {
		item := ui.Row().Style(style.Height(fontRowHeight), style.Padding(0, 8), style.Gap(8), style.Radius(5), style.Align(style.Center), hoverFade,
			frameStyle(func() style.Attr {
				if r.Index() == st.highlight {
					return style.Background(w.pal.active)
				}
				return style.Attr{}
			})).
			Role(ui.RoleListItem).Label(name).Tooltip(name).OnClick(func() { choose(name) })
		item.OnPointerMove(func(x, y float32) {
			if i := r.Index(); st.highlight != i {
				st.highlight = i
				requestFrame()
			}
		})
		ui.Effect(func() {
			tick()
			if r.Index() == st.highlight {
				in.ActiveDescendant(item)
			}
		})
		selected := follow(func() bool { return strings.EqualFold(strings.TrimSpace(get()), name) })
		item.Checked(selected)
		item.Children(func() {
			ui.Text(name).Style(style.Font(monoFallback(name)), style.FontSize(13), style.TextColor(w.pc(func(p *palette) style.Color { return p.text })),
				style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
			ui.Show(selected, func() {
				ui.Icon(iconCheck).Style(style.FontSize(12), style.TextColor(w.pc(func(p *palette) style.Color { return p.accent })), style.NoShrink(true))
			})
		})
	}).Style(style.Height(func() float32 { return fontRowHeight * float32(min(len(names()), fontVisibleRows)) }))
	st.list.Key("fonts")
}

// previewCode is the code the fonts show in, with the pairs that coding
// fonts join and the glyphs they tell apart.
const previewCode = `// The quick brown fox jumps over the lazy dog
func greet(name string) (string, error) {
    if name != "" && len(name) <= 0x20 {
        return "Hello, " + name + "!", nil
    }
    return "", errors.New("-> no name => 0O 1lI")
}
`

// previewLines is the code of the preview, lexed once.
var previewLines = sync.OnceValue(func() []highlight.Line {
	return highlight.Lex(highlight.Lexer("preview.go"), strings.TrimSuffix(previewCode, "\n"))
})

// previewCaret is the line of the preview the caret is on.
const previewCaret = 2

// fontPreview shows code as the editor would in the fonts chosen: their
// family, size, weight, line height and features, as their sliders and
// fields are while they change.
func (w *prefsWindow) fontPreview() {
	// As high as the code in the fonts applied, which a slider dragged
	// leaves be, rather than move the slider away from the pointer: the
	// preview takes its new height as it is let go.
	height := follow(func() float32 {
		s := w.m.s.Prefs
		return 20 + float32(len(previewLines()))*float32(int(s.FontSize*s.LineHeight+0.5))
	})
	ui.Column().Key("prefs-preview").Style(style.Radius(10), style.Overflow(style.Clip), style.BorderWidth(1),
		style.Background(w.pc(func(p *palette) style.Color { return p.editor })),
		style.BorderColor(w.pc(func(p *palette) style.Color { return p.border })),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionShow, Ease: ui.EaseOut}, Size: true})).Children(func() {
		ui.Column().Key("in").Style(style.Height(height)).Children(func() {
			live(w.previewCode)
		})
	})
}

// previewCode is the bar and the code of the preview of the fonts, as the
// frame shows them.
func (w *prefsWindow) previewCode() {
	p := w.pal
	s := w.m.s.Prefs
	size := float32(w.liveNumber("fontSize", float64(s.FontSize)))
	weight := int(w.liveNumber("fontWeight", float64(s.FontWeight)))
	lh := float32(w.liveNumber("lineHeight", float64(s.LineHeight)))
	name := s.FontFamily
	if w.peek != "" {
		name = w.peek
	}
	family, features := monoFallback(name), strings.Join(s.FontFeatures, ",")
	lineH := float32(int(size*lh + 0.5))
	ui.Row().Key("bar").Style(style.Height(30), style.Padding(0, 12), style.Gap(7), style.Align(style.Center), style.Background(p.chrome), style.BorderColor(p.border), style.BorderWidth(0, 0, 1, 0), style.NoShrink(true)).Children(func() {
		ui.Icon(iconFileCode).Style(style.FontSize(12), style.TextColor(p.muted), style.NoShrink(true))
		ui.Text("greet.go").Style(style.FontSize(11.5), style.TextColor(p.muted), style.SingleLine(true))
		ui.Spacer()
		ui.Text(fmt.Sprintf("%s · %s · %d · %s", strings.TrimSpace(name), prefNumber("fontSize", float64(size)), weight, prefNumber("lineHeight", float64(lh)))).Key("about").
			Style(style.Font(family), style.FontSize(11), style.FontFeatures("tnum"), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
	})
	gutterW := size * 2.2
	ui.Column().Key("code").Style(style.Padding(10, 0), style.Grow(1), style.Overflow(style.Clip)).Children(func() {
		for i, line := range previewLines() {
			row := ui.Row().Key(i).Style(style.Height(lineH), style.Align(style.Center), style.NoShrink(true))
			if i == previewCaret {
				row.Style(style.Background(p.line))
			}
			row.Children(func() {
				num := p.gutter
				if i == previewCaret {
					num = p.gutterNow
				}
				ui.Text(strconv.Itoa(i+1)).Style(style.Font(family), style.FontSize(size), style.FontWeight(style.Weight(weight)), style.FontFeatures("tnum"), style.TextColor(num), style.Width(gutterW), style.Padding(0, size*0.9, 0, 0), style.TextAlign(style.End), style.SingleLine(true), style.NoShrink(true))
				ui.Spans(previewSpans(line, p, family, size, weight, features)).Style(style.FixedLineHeight(lineH), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				if i == previewCaret {
					ui.Box().Key("caret").Style(style.Width(2), style.Height(size*1.25), style.Radius(1), style.Background(p.accent), style.NoShrink(true))
				}
			})
		}
	})
}

// previewSpans are a line of the preview in the colors of its syntax.
func previewSpans(line highlight.Line, p *palette, family string, size float32, weight int, features string) []ui.Span {
	runes := []rune(line.Text)
	var out []ui.Span
	add := func(from, to int, col style.Color) {
		if from < to {
			out = append(out, ui.Span{Text: string(runes[from:to]), Style: style.Of(style.Font(family), style.FontSize(size), style.FontWeight(style.Weight(weight)), style.FontFeatures(features), style.TextColor(col))})
		}
	}
	at := 0
	for _, t := range line.Tokens {
		add(at, min(t.Start, len(runes)), p.text)
		col := p.syntax[t.Kind]
		if col == (style.Color{}) {
			col = p.text
		}
		add(min(t.Start, len(runes)), min(t.End, len(runes)), col)
		at = min(t.End, len(runes))
	}
	add(at, len(runes), p.text)
	return out
}

// toastMotion is how a toast of the window comes and goes: it slides up
// as it fades in, and fades out as it sinks back.
var toastMotion = style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionMove}, Colors: true, Opacity: true, Pose: true}))

// toasts makes the window's toasts, in the window's look: a card at the
// foot of the window, a toast that undoes with its button.
func (w *prefsWindow) toasts() {
	ui.ToastViewportBase(func(viewport ui.Element) {
		// Under the preferences, rather than the middle of the window.
		viewport.Style(style.Padding(0, 16, 22, prefsSidebarW+16), style.Align(style.Center), style.Gap(8))
	}, func(t ui.ToastParts) {
		p := w.pal
		box := t.Root.Style(style.Direction(style.Horizontal), style.Gap(10), style.Padding(6, 6, 6, 12), style.Radius(9), style.Align(style.Center), style.MaxWidth(520),
			style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(w.pc(func(p *palette) style.Color { return p.border })))
		p.floatShadow(box, false)
		box.Style(toastMotion)
		box.Children(func() {
			icon, col := iconUndo, func(p *palette) style.Color { return p.accent }
			if t.Type == "error" {
				icon, col = iconTriangleAlert, func(p *palette) style.Color { return p.dangerFg }
			}
			ui.Icon(icon).Style(style.FontSize(13), style.TextColor(w.pc(col)), style.NoShrink(true))
			ui.Text(t.Title).Style(style.FontSize(12.5), style.TextColor(w.pc(func(p *palette) style.Color { return p.text })), style.Shrink(1), style.MinWidth(0), style.Padding(4, 0))
			if t.Action != "" {
				b := t.ActionButton().Style(style.Padding(4, 10), style.Radius(6), style.NoShrink(true), hoverFade,
					frameStyle(func() style.Attr { return style.Hover(style.Background(w.pal.accent.Alpha(0.14))) })).Label(t.Action)
				pressPose(b)
				b.Children(func() {
					ui.Text(t.Action).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(w.pc(func(p *palette) style.Color { return p.accent })), style.SingleLine(true))
				})
			}
			x := t.CloseButton().Style(style.Width(24), style.Height(24), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), hoverFade,
				frameStyle(func() style.Attr { return style.Hover(style.Background(w.pal.hover)) })).Label(locales.PrefsDismiss())
			x.Children(func() {
				ui.Icon(iconX).Style(style.FontSize(11), style.TextColor(w.pc(func(p *palette) style.Color { return p.faint })))
			})
		})
	})
}

// undoable shows a toast of what was just done, with Undo, which runs
// undo.
func (w *prefsWindow) undoable(id, message string, undo func()) {
	w.notes = append(w.notes, ui.Toast{ID: id, Title: message, Timeout: 6 * time.Second, Action: locales.ButtonUndo(), OnAction: undo})
	w.invalidate()
}
