package main

import (
	"fmt"
	"mayoi/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// findTerminal is the terminal find is for: the one with the keyboard, of
// the panel or of a tab, nil for none.
func (a *app) findTerminal() *session {
	switch t := a.activeTab(); {
	case a.focus == paneTerminal:
		return a.panelTerm
	case a.focus == paneEditor && t != nil && t.term != nil:
		return t.term
	}
	return nil
}

// openTermFind opens the find bar of a terminal, its query selected so
// typing replaces it.
func (a *app) openTermFind(s *session) {
	s.findOpen, s.findSelectAll = true, true
	a.invalidate()
}

// termFindStep goes to the match of a terminal's search by after, opening
// its find bar: on toward older output, up the screen, as Return does in
// Ghostty's find, and back toward newer output.
func (a *app) termFindStep(s *session, by int) {
	if !s.findOpen {
		a.openTermFind(s)
	}
	if by > 0 {
		s.term.SearchNext()
	} else {
		s.term.SearchPrevious()
	}
}

// closeTermFind closes the find bar of a terminal, ends its search, and
// gives the keyboard back to the terminal.
func (a *app) closeTermFind(s *session) {
	s.findOpen = false
	s.term.EndSearch()
	s.view.Focus()
}

// termFindView is the find bar of a terminal, over its top right. The
// terminal's search matches exactly but for the case of ASCII letters, so
// it has none of the editor's options.
func (a *app) termFindView(s *session) {
	live(func() { a.termFindBar(s) })
}

// termFindBar is the find bar of a terminal as the frame shows it, while
// it is open. Its field is made once.
func (a *app) termFindBar(s *session) {
	if !s.findOpen {
		return
	}
	p, st := a.pal, s.found
	// A terminal that took the place of one that ended searches again.
	if s.term.SearchStatus().Text != s.findQuery {
		s.term.Search(s.findQuery)
	}
	countW := a.findCountWidth()
	box := a.floating(ui.Row().Key("term-find").Style(style.Position(style.Absolute), style.Top(4), style.Right(22), style.Width(330), style.Padding(5, 6), style.Gap(4), style.Align(style.Center), style.Radius(8)), false)
	shake(box, s.findShook)
	box.Role(ui.RoleToolbar).Label(locales.FindLabel())
	count, none := locales.FindNoResults(), true
	switch {
	case s.findQuery == "", st.Text != s.findQuery:
		count, none = "", false
	case st.Total > 0:
		count, none = locales.FindCount(st.Selected, st.Total), false
	case st.Searching:
		count, none = "", false
	}
	s.findNone = none
	box.Children(func() {
		ui.Keep(fmt.Sprintf("term-find-%p", s), func() ui.Element { return a.termFindField(s) })
		col := p.muted
		if none {
			col = p.dangerFg
		}
		ui.Text(count).Style(style.FontSize(findCountSize), style.FontFeatures("tnum"), style.TextColor(col), style.Width(countW), style.SingleLine(true), style.TextAlign(style.Center))
		// Older output is up the screen.
		a.iconButton(iconArrowUp, locales.FindNextMatch(), false).Disabled(st.Total == 0).OnClick(func() {
			a.termFindStep(s, 1)
		})
		a.iconButton(iconArrowDown, locales.FindPrevMatch(keyText("Shift+Enter")), false).Disabled(st.Total == 0).OnClick(func() {
			a.termFindStep(s, -1)
		})
		a.iconButton(iconX, locales.CloseEsc(), false).OnClick(func() {
			a.closeTermFind(s)
		})
	})
	// Only from the bar: Escape in the terminal is the program's.
	box.OnShortcut(0, ui.KeyEscape, func() { a.closeTermFind(s) })
	if s.findSelectAll && s.findField != nil {
		s.findSelectAll = false
		in := s.findField
		ui.Current().Post(func() { selectAllIn(in) })
	}
}

// termFindField is the field of the find bar of a terminal, made once.
func (a *app) termFindField(s *session) ui.Element {
	var in *ui.TextInputElement
	field := ui.Row().Style(style.Grow(1), style.Height(26), style.Padding(0, 8), style.Align(style.Center), style.Radius(5), style.BorderWidth(1),
		frameStyle(func() style.Attr {
			edge := a.pal.border
			if in != nil && in.Focused() {
				edge = a.pal.accentDim
			}
			return style.Of(style.Background(a.pal.editor), style.BorderColor(edge))
		})).Style(fieldFocus)
	field.Children(func() {
		in = ui.TextInputBase(bound(&s.findQuery)).Placeholder(locales.FindLabel())
		s.findField = in
		a.textKeys(in.Element).Key("term-find-query").Ref(&s.findInput).Style(style.Grow(1), style.FontSize(12.5)).Label(locales.FindLabel())
		in.OnChange(func() { s.term.Search(s.findQuery) })
		in.OnSubmit(func() {
			if s.findNone {
				s.findShook = ui.Current().Now()
			}
			a.termFindStep(s, enterStep())
			a.invalidate()
		})
	})
	return field
}
