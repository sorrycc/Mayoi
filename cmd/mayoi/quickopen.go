package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/remote"
	"mayoi/internal/symbols"
	"mayoi/internal/workspace"
	"mayoi/locales"
)

// quickOpen is the state of the quick open box: files by fuzzy name or
// by path, ":n" for a line of the document shown, or "@" for its symbols.
type quickOpen struct {
	syms symbolCache
	// submit is what Enter does, to the side with Cmd, as the frame shows
	// the box.
	submit  func(side bool)
	open    bool
	query   string
	results []workspace.Match
	sel     int
	shown   string // the query the results are of
	path    string // the file the query shown names by its path, if any
	pathAt  [2]int // the line and column after that path, if any
	probe   quickPathProbe
	stale   bool
	moved   bool     // the choice changed, to scroll into view once
	used    []string // the commands the palette ran last, the last first
	// shook is when Return found nothing to open, which shakes the box.
	shook time.Time
}

// resetResults reveals the new Return target after filtering, including
// when the old list was scrolled far below its first row.
func (q *quickOpen) resetResults(query string) {
	q.shown, q.stale, q.sel, q.moved = query, false, 0, true
}

func (a *app) openQuick(query string) {
	q := &a.quick
	q.probe.epoch++
	a.picksOpened++
	q.open, q.query, q.sel, q.stale = true, query, 0, true
	if a.index == nil {
		a.indexRead.Invalidate()
	}
	a.refreshIndex()
}

func (a *app) closeQuick() {
	a.quick.probe.epoch++
	a.quick.open = false
	if a.focus != paneTerminal {
		a.focusColumn()
	}
}

// gotoLine parses ":n" or ":n:c", 1-based.
func gotoLine(query string) (line, col int, ok bool) {
	rest, found := strings.CutPrefix(strings.TrimSpace(query), ":")
	if !found {
		return 0, 0, false
	}
	parts := strings.SplitN(rest, ":", 2)
	n, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil {
		return 0, 0, rest == ""
	}
	if len(parts) == 2 {
		col, _ = strconv.Atoi(strings.TrimSpace(parts[1]))
	}
	return n, col, true
}

// quickPathName is the file of this machine that a query names by an
// absolute or ~/ path, which quick open offers in place of the folder's
// matches once probeQuickPath finds it, with a :line or :line:column
// after it. The path may be quoted or shell-escaped, as pasted from a
// terminal. It is "" for any other query, or a folder on a host, whose
// paths are the host's. It only parses text; it must never touch the
// filesystem.
func quickPathName(root, query string) string {
	if remote.Is(root) {
		return ""
	}
	name := strings.TrimSpace(query)
	if len(name) >= 2 && (name[0] == '\'' || name[0] == '"') && name[len(name)-1] == name[0] {
		name = name[1 : len(name)-1]
	} else if filepath.Separator != '\\' && strings.Contains(name, `\`) {
		var b strings.Builder
		for i := 0; i < len(name); i++ {
			if name[i] == '\\' && i+1 < len(name) {
				i++
			}
			b.WriteByte(name[i])
		}
		name = b.String()
	}
	if rest, ok := strings.CutPrefix(name, "~"); ok && rest != "" && os.IsPathSeparator(rest[0]) {
		home := homeDir()
		if home == "" {
			return ""
		}
		name = filepath.Join(home, rest[1:])
	}
	if !remote.IsAbs(name) {
		return ""
	}
	return remote.Clean(name)
}

// quickMode is what quick open looks for, by what the query starts with:
// files, or a line with ":", symbols with "@", commands with ">".
type quickMode int

const (
	quickFiles quickMode = iota
	quickLine
	quickSymbolsMode
	quickCommandsMode
)

// quickMode is what quick open looks for now.
func (a *app) quickMode() quickMode {
	q := &a.quick
	trimmed := strings.TrimLeft(q.query, " ")
	switch {
	case strings.HasPrefix(trimmed, "@"):
		return quickSymbolsMode
	case strings.HasPrefix(trimmed, ">"):
		return quickCommandsMode
	}
	if _, _, ok := gotoLine(q.query); ok {
		return quickLine
	}
	return quickFiles
}

func (a *app) quickOpenView() {
	q := &a.quick
	live(a.refreshQuickPath)
	ui.Show(follow(func() bool { return q.open }), a.quickBox)
}

// quickBox is the box of quick open, made as it opens: its field and its
// keys are made once, what it lists anew each frame, for what the query
// looks for.
func (a *app) quickBox() {
	q := &a.quick
	ui.Overlay(func() {
		back := a.dialogBack()
		back.Children(func() {
			box := a.floating(ui.Column().Style(style.Width(600), style.MaxWidth(style.Percent(92)), style.Margin(titleBarH+8, 0, 0, 0), style.Radius(10)), true).
				Style(style.Overflow(style.Clip), shaking(&q.shook))
			box.Role(ui.RoleDialog).Label(follow(func() string {
				switch a.quickMode() {
				case quickSymbolsMode:
					return locales.SymbolLabel()
				case quickCommandsMode:
					return locales.PaletteLabel()
				}
				return locales.QuickOpenLabel()
			}))
			box.Children(func() {
				ui.Row().Style(style.Padding(10, 14), style.Gap(10), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(follow(func() style.Color { return a.pal.border }))).Children(func() {
					liveOn(a.quickMode, func(m quickMode) {
						icon := iconSearch
						switch m {
						case quickSymbolsMode:
							icon = iconHash
						case quickCommandsMode:
							icon = iconCommand
						}
						ui.Icon(icon).Style(style.FontSize(15), style.TextColor(follow(func() style.Color { return a.pal.muted })))
					})
					in := ui.TextInputBase(bound(&q.query)).Placeholder(follow(func() string {
						switch a.quickMode() {
						case quickSymbolsMode:
							return locales.SymbolPlaceholder()
						case quickCommandsMode:
							return locales.PalettePlaceholder()
						}
						// With a folder, the footer shows the prefixes that
						// change what is searched.
						if a.root == "" {
							return locales.QuickTypeForCommands()
						}
						return locales.QuickSearchFiles()
					}))
					a.textKeys(in.Element).Key("quick-input").Style(style.Grow(1), style.FontSize(14)).AutoFocus().Label(locales.QuickOpenLabel())
					in.OnShortcut(0, ui.KeyDown, func() {
						q.sel, q.moved = min(q.sel+1, len(q.results)-1), true
						a.invalidate()
					})
					in.OnShortcut(0, ui.KeyUp, func() {
						q.sel, q.moved = max(q.sel-1, 0), true
						a.invalidate()
					})
					in.OnShortcut(ui.Cmd, ui.KeyEnter, func() {
						if q.submit != nil {
							q.submit(true)
						}
					})
					in.OnSubmit(func() {
						if q.submit != nil {
							q.submit(false)
						}
					})
				})
				live(func() {
					switch a.quickMode() {
					case quickSymbolsMode:
						query, _ := strings.CutPrefix(strings.TrimLeft(q.query, " "), "@")
						a.quickSymbols(query)
					case quickCommandsMode:
						query, _ := strings.CutPrefix(strings.TrimLeft(q.query, " "), ">")
						a.quickCommands(query)
					default:
						a.quickFilesBody()
					}
				})
			})
			box.OnPressOutside(a.closeQuick)
			back.OverlayShortcut(0, ui.KeyEscape, a.closeQuick)
		})
	})
}

// quickFilesBody is what quick open lists of the files, or what going to a
// line does, as the frame shows it, and what Enter does (submit).
func (a *app) quickFilesBody() {
	c := ui.Current()
	q := &a.quick
	line, col, isLine := gotoLine(q.query)
	if !isLine && (q.stale || q.shown != q.query) {
		q.path, q.pathAt = q.probe.result.name, q.probe.result.at
		if q.path != "" {
			// The one result is the path, as files below lists it alone.
			q.results = []workspace.Match{{Index: 0}}
		} else {
			// A path not found yet, or not a file, still matches the
			// folder's files, which keep their place while it is checked.
			q.results = workspace.Fuzzy(a.index, q.query, 60)
			if strings.TrimSpace(q.query) == "" {
				q.results = a.recentFirst(q.results)
			}
		}
		q.resetResults(q.query)
	}
	files := a.index
	if q.path != "" {
		files = []string{filepath.ToSlash(shortenIn(q.path, homeDir()))}
	}
	// choose opens a file of the results, to the side with side.
	choose := func(i int, side bool) {
		// Bound input can change during this frame, before the next refresh.
		if q.probe.key != a.quickPathKey() || q.probe.pending {
			return
		}
		if i < 0 || i >= len(q.results) {
			q.shook = c.Now()
			return
		}
		name := q.path
		if name == "" {
			name = inDir(a.root, files[q.results[i].Index])
		}
		q.open = false
		if side {
			a.openFileToSide(name)
		} else {
			a.openFile(name, true)
		}
		if line := q.pathAt[0]; q.path != "" && line > 0 {
			if d := a.activeEditor(); d != nil && d.path == name {
				a.goToLine(line, q.pathAt[1])
			}
		}
	}
	q.submit = func(side bool) {
		switch {
		case !isLine:
			choose(q.sel, side)
		case side:
		case line > 0:
			q.open = false
			a.goToLine(line, col)
		default:
			q.shook = c.Now()
		}
		a.invalidate()
	}
	a.quickBody(files, isLine, line, col, choose)
	// The prefixes are of use before a query, the side after.
	typed := strings.TrimSpace(q.query) != ""
	a.quickFooter(isLine, locales.QuickOpenAction(), "", a.root != "" && !typed, typed && len(q.results) > 0)
}

// quickBody is what quick open lists: the files found, or what going to
// a line does.
func (a *app) quickBody(files []string, isLine bool, line, col int, choose func(int, bool)) {
	q := &a.quick
	p := a.pal
	if isLine {
		var hint string
		if d := a.activeEditor(); d == nil {
			hint = locales.QuickLineNoFile()
		} else if line > 0 {
			hint = locales.QuickGoToLineN(line)
			if col > 0 {
				hint = locales.QuickGoToLineCol(line, col)
			}
		} else {
			hint = locales.QuickLineRange(d.buf.LineCount())
		}
		ui.Text(hint).Style(style.FontSize(13), style.TextColor(p.muted), style.Padding(12, 16))
		return
	}
	if len(q.results) == 0 {
		msg := locales.QuickNoFiles()
		switch {
		case q.probe.pending:
			msg = locales.QuickPathChecking()
		case q.probe.result.err != nil:
			msg = locales.QuickPathError()
		case q.probe.name != "":
			msg = locales.QuickPathMissing()
		case a.root == "":
			msg = locales.QuickNoFolder()
		case a.indexRead.Running() && a.index == nil:
			msg = locales.QuickIndexing()
		}
		ui.Text(msg).Style(style.FontSize(13), style.TextColor(p.muted), style.Padding(12, 16))
		return
	}
	keptScroll(fmt.Sprintf("quick-results-%p", q), style.Of(style.MaxHeight(380), style.Padding(6)), func() {
		for i, m := range q.results {
			rel := files[m.Index]
			row := ui.ButtonBase().Key(rel).Style(style.Padding(5, 10), style.Gap(10), style.Radius(6), style.Justify(style.Start), style.Align(style.Center)).Label(rel)
			if i != q.sel {
				row.Style(style.Hover(style.Background(p.hover)))
			}
			if i == q.sel && q.moved {
				row.ScrollIntoView(ui.ScrollIntoViewOptions{})
			}
			row.OnClick(func() {
				choose(i, false)
			})
			row.Style(hoverFade)
			row.Children(func() { a.pickMark(i == q.sel); a.quickRow(rel, m.Positions) })
		}
		q.moved = false
	})
}

// quickFooter shows the keys of quick open, and at its end a tip, or with
// prefixes the prefixes that make quick open search something else, or
// with side the key that opens a file to the side.
func (a *app) quickFooter(isLine bool, open, tip string, prefixes, side bool) {
	p := a.pal
	ui.Row().Style(style.Height(30), style.Padding(0, 14), style.Gap(14), style.Align(style.Center), style.Background(p.hover), style.BorderColor(p.border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		hint := func(keys, label string) {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				a.keycaps(keys)
				ui.Text(label).Style(style.FontSize(11.5), style.TextColor(p.muted), style.SingleLine(true))
			})
		}
		if isLine {
			hint("⏎", locales.QuickGoToLine())
		} else {
			hint("↑↓", locales.QuickNavigate())
			hint("⏎", open)
		}
		hint("esc", locales.QuickClose())
		ui.Spacer()
		switch {
		case isLine:
		case tip != "":
			ui.Text(tip).Style(style.FontSize(11.5), style.TextColor(p.faint), style.SingleLine(true))
		case side:
			hint(keyText("CmdOrCtrl+Enter"), locales.QuickOpenToSide())
		case prefixes:
			hint(">", locales.QuickCommands())
			hint(":", locales.QuickLine())
			hint("@", locales.QuickSymbol())
		}
	})
}

// quickRow shows a file of the results: its name with the characters the
// query matched in the accent color, and its folder.
func (a *app) quickRow(rel string, positions []int) {
	p := a.pal
	base := strings.LastIndexByte(rel, '/') + 1
	icon, col := fileIcon(p, rel)
	iconElement(icon, 15, col)
	ui.Spans(a.matchSpans(rel[base:], base, positions, p.text)).Style(style.FontSize(13), style.SingleLine(true), style.NoShrink(true))
	if dir := path.Dir(rel); dir != "." {
		ui.Spans(a.matchSpans(dir, 0, positions, p.faint)).Style(style.FontSize(12), style.SingleLine(true), style.Shrink(1))
	}
}

// matchSpans is s, which starts at from of the text matched, with the
// characters at positions in the accent color. The positions are byte
// offsets, in order: walk them along the text.
func (a *app) matchSpans(s string, from int, positions []int, normal style.Color) []ui.Span {
	p := a.pal
	out := make([]ui.Span, 0, 4)
	lastOn := false
	k := 0
	for i, r := range s {
		for k < len(positions) && positions[k] < from+i {
			k++
		}
		on := k < len(positions) && positions[k] == from+i
		if n := len(out); n > 0 && lastOn == on {
			out[n-1].Text += string(r)
			continue
		}
		lastOn = on
		sp := ui.Span{Text: string(r), Style: style.TextColor(normal)}
		if on {
			sp.Style = style.Of(style.TextColor(p.accent), style.FontWeight(650))
		}
		out = append(out, sp)
	}
	return out
}

// goToLine moves the caret to a line (and column) of the document shown,
// 1-based.
func (a *app) goToLine(line, col int) {
	d := a.textEditor()
	if d == nil {
		return
	}
	d.goToLine(line, col)
}

func (d *editor) goToLine(line, col int) {
	if d.unread() {
		// Loading may finish after the user has focused another view.
		d.loadedTarget = func(ed *editor) { ed.selectLine(line, col) }
		return
	}
	d.selectLine(line, col)
	d.vscroll.Focus()
}

// whenRead runs fn on the editor now, or once its file is read, in place
// of a target asked for before.
func (d *editor) whenRead(fn func(*editor)) {
	if d.unread() {
		d.loadedTarget = fn
		return
	}
	fn(d)
}

func (d *editor) selectLine(line, col int) {
	snap := d.buf.Snapshot()
	l := max(0, min(line-1, snap.LineCount()-1))
	s, e := snap.LineRange(l)
	at := min(s+max(col-1, 0), e)
	d.selectRange(at, at, true)
	d.lightLanding()
}

// recentFirst puts the files shown last before the others, as quick open
// lists them before anything is typed, the one shown now after the rest of
// them, as it is the one the user is leaving.
func (a *app) recentFirst(results []workspace.Match) []workspace.Match {
	if a.tree == nil {
		// Without a folder there is no index for recent files to lead.
		return results
	}
	// Find the recent files in the index, without a map of all of it.
	at := make(map[string]int, len(a.recent))
	for _, p := range a.recent {
		at[a.tree.Rel(p)] = -1
	}
	for i, f := range a.index {
		if j, ok := at[f]; ok && j < 0 {
			at[f] = i
		}
	}
	for f, i := range at {
		if i < 0 {
			delete(at, f)
		}
	}
	var out []workspace.Match
	seen := map[int]bool{}
	for n, p := range a.recent {
		if n == 0 && len(a.recent) > 1 {
			continue
		}
		if i, ok := at[a.tree.Rel(p)]; ok && !seen[i] {
			out = append(out, workspace.Match{Index: i})
			seen[i] = true
		}
	}
	if len(a.recent) > 1 {
		if i, ok := at[a.tree.Rel(a.recent[0])]; ok {
			out = append(out, workspace.Match{Index: i})
			seen[i] = true
		}
	}
	for _, m := range results {
		if !seen[m.Index] {
			out = append(out, m)
		}
	}
	return out[:min(len(out), 60)]
}

// quickSymbols is quick open going to a symbol of the document shown: its
// declarations, matched by name, in the order of the document until a name
// is typed.
func (a *app) quickSymbols(query string) {
	c := ui.Current()
	q := &a.quick
	p := a.pal
	syms, names := a.documentSymbols()
	key := "@" + query
	if q.stale || q.shown != key {
		q.results = workspace.Fuzzy(names, query, 200)
		q.resetResults(key)
	}
	choose := func(i int) {
		if i < 0 || i >= len(q.results) {
			q.shook = c.Now()
			return
		}
		q.open = false
		if d := a.activeEditor(); d != nil {
			// To the symbol, with its name selected.
			sym := syms[q.results[i].Index]
			a.editActive(func(d *editor) { a.goToSymbol(d, sym) })()
		}
	}
	q.submit = func(bool) {
		choose(q.sel)
		a.invalidate()
	}
	switch {
	case a.activeEditor() == nil:
		ui.Text(locales.SymbolNoFile()).Style(style.FontSize(13), style.TextColor(p.muted), style.Padding(12, 16))
	case len(q.results) == 0:
		ui.Text(locales.SymbolNoMatches()).Style(style.FontSize(13), style.TextColor(p.muted), style.Padding(12, 16))
	default:
		keptScroll(fmt.Sprintf("quick-symbols-%p", q), style.Of(style.MaxHeight(380), style.Padding(6)), func() {
			for i, m := range q.results {
				if m.Index >= len(syms) {
					continue
				}
				sym := syms[m.Index]
				row := ui.ButtonBase().Key(fmt.Sprint("sym:", sym.Line)).Style(style.Padding(5, 10), style.Gap(10), style.Radius(6), style.Justify(style.Start), style.Align(style.Center)).Label(sym.Name)
				if i != q.sel {
					row.Style(style.Hover(style.Background(p.hover)))
				}
				if i == q.sel && q.moved {
					row.ScrollIntoView(ui.ScrollIntoViewOptions{})
				}
				row.OnClick(func() {
					choose(i)
					a.invalidate()
				})
				row.Style(hoverFade)
				row.Children(func() { a.pickMark(i == q.sel); a.symbolRow(sym, m.Positions, query == "") })
			}
			q.moved = false
		})
	}
	a.quickFooter(false, locales.QuickGoToAction(), "", false, false)
}

// symbolRow shows a symbol of the results: its kind, its name with the
// characters the query matched in the accent color, its declaration and
// its line. Listed in order, symbols are indented as in the document.
func (a *app) symbolRow(sym symbols.Symbol, positions []int, nested bool) {
	p := a.pal
	if nested && sym.Depth > 0 {
		ui.Box().Style(style.Width(float32(min(sym.Depth, 24))*4), style.NoShrink(true))
	}
	icon, col := a.symbolIcon(sym.Kind)
	ui.Icon(icon).Style(style.FontSize(14), style.TextColor(col))
	var spans []ui.Span
	lastOn := false
	k := 0
	for i, r := range sym.Name {
		for k < len(positions) && positions[k] < i {
			k++
		}
		on := k < len(positions) && positions[k] == i
		if n := len(spans); n > 0 && lastOn == on {
			spans[n-1].Text += string(r)
			continue
		}
		lastOn = on
		sp := ui.Span{Text: string(r), Style: style.TextColor(p.text)}
		if on {
			sp.Style = style.Of(style.TextColor(p.accent), style.FontWeight(650))
		}
		spans = append(spans, sp)
	}
	ui.Spans(spans).Style(style.FontSize(13), style.SingleLine(true), style.NoShrink(true))
	ui.Text(sym.Detail).Style(style.FontSize(12), style.Font(a.font.family), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1), style.Grow(1), style.MinWidth(0))
	ui.Text(fmt.Sprint(sym.Line+1)).Style(style.FontSize(11.5), style.TextColor(p.faint), style.SingleLine(true), style.NoShrink(true))
}
