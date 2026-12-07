package main

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/symbols"
	"mayoi/locales"
)

// openFileSymbols opens the box of the symbols of the file of tab t of
// column col, below its name in the breadcrumbs, or closes it if it is the
// one open. Its symbols are those go to symbol lists.
func (a *app) openFileSymbols(col *column, t *colTab) {
	k := &a.crumbs
	if k.open && k.tab == t && k.self {
		k.open = false
		return
	}
	*k = crumbsPicker{
		open: true, col: col, tab: t, file: t.path(), self: true, gen: k.gen + 1,
		outline: outlineState[int]{Indent: treeStep}, sel: -1, focus: true, reveal: "sel",
	}
	k.outline.List.Selected = &k.sel
	a.crumbsSymbols(t.ed)
	// The symbol the reader is in, chosen, as the folder on the way to the
	// file is.
	if d := t.ed; d != nil {
		k.sel = symbolRowOf(k.syms, readingLine(d))
	}
}

// crumbsSymbols takes the symbols of a document for the box, from the one
// cache go to symbol reads, which reads them again as the text, the
// document or its language changed since.
func (a *app) crumbsSymbols(d *editor) {
	if d != nil {
		a.crumbs.syms, _ = a.symbolsOf(d)
	}
}

// symbolRowOf is the row of the symbol a line is in, -1 for none: the last
// one declared at or before the line, as a heading holds the text under it.
// The rows are in the order of the document, so the search stops.
func symbolRowOf(syms []symbols.Symbol, line int) int {
	at := -1
	for i, s := range syms {
		if s.Line > line {
			break
		}
		at = i
	}
	return at
}

// fileSymbols is the box of a file's symbols, as a folder's box lists its
// files: a row of an icon and a name, in the order of the document, as go
// to symbol lists them. A click shows the symbol, the keys move among the
// rows, and Enter does what a click does.
func (a *app) fileSymbols(d *editor) {
	c := ui.Current()
	p := a.pal
	k := &a.crumbs
	note := func(s string) {
		ui.Text(s).Style(style.FontSize(12.5), style.TextColor(p.muted), style.Padding(6, 10), style.MaxWidth(style.Percent(100)))
	}
	if d == nil {
		note(locales.SymbolNoFile())
		return
	}
	a.crumbsSymbols(d)
	if len(k.syms) == 0 {
		note(locales.SymbolsNone())
		return
	}
	base := c.Theme()
	quiet := *base
	quiet.Accent, quiet.AccentText, quiet.SurfaceHover = p.active, p.text, p.hover
	c.SetTheme(&quiet)
	roots := make([]int, len(k.syms))
	for i := range roots {
		roots[i] = i
	}
	k.outline.flatten(roots, func(int) []int { return nil })
	sel := ui.NewSignal(-1)
	ui.Effect(func() {
		tick()
		if k.sel != sel.Peek() {
			sel.Set(k.sel)
		}
	})
	ui.Watch(sel.Get, func(i, _ int) {
		if i != k.sel {
			k.sel = i
			requestFrame()
		}
	})
	items := follow(func() []int {
		tick()
		out := make([]int, k.outline.Rows())
		for i := range out {
			out[i] = k.outline.Item(i)
		}
		return out
	})
	out := ui.List(items, func(i int) int { return i }, func(i int, _ ui.ListRow) {
		live(func() {
			if i < 0 || i >= len(k.syms) {
				return
			}
			sym := k.syms[i]
			row := ui.Row().Style(style.Grow(1), style.Gap(6), style.Align(style.Center), style.Height(explorerRowH)).Label(sym.Name)
			row.OnClick(func() {
				a.post(func() {
					a.closeCrumbs()
					a.openSymbolAt(d, sym)
				})
			})
			row.Children(func() {
				icon, col := a.symbolIcon(sym.Kind)
				ui.Icon(icon).Style(style.FontSize(14), style.TextColor(col))
				ui.Text(sym.Name).Style(style.FontSize(13), style.SingleLine(true), style.Shrink(1), style.TextColor(p.text))
			})
		})
	}).Select(sel)
	out.Key("crumbs-symbols").Style(style.Height(crumbsTreeH(len(k.syms))), style.Gap(0))
	out.Ref(&k.view)
	k.outline.List.bind(out, out.Element)
	out.OnShortcut(0, ui.KeyEnter, func() {
		if k.sel >= 0 && k.sel < len(k.syms) {
			a.post(func() {
				sym := k.syms[k.sel]
				a.closeCrumbs()
				a.openSymbolAt(d, sym)
			})
		}
	})
	if k.focus {
		k.focus = false
		k.view.Focus()
	}
	c.SetTheme(base)
	if k.reveal != "" {
		k.reveal = ""
		if k.sel >= 0 && k.sel < len(k.syms) {
			k.outline.List.ScrollIntoView(k.sel)
		}
	}
}

// openSymbolAt goes to a symbol of a document: in its text, as go to symbol
// goes, and in the Reading view of a note, to the heading there.
func (a *app) openSymbolAt(d *editor, sym symbols.Symbol) {
	if d.preview != nil {
		if d.preview.markdown != nil {
			a.goToHeading(d, sym.Line)
			return
		}
		a.setPreview(d, false)
	}
	// This editor, not the one with the keyboard: the box's column may
	// be another.
	a.goToSymbol(d, sym)
}
