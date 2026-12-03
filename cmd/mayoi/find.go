package main

import (
	"fmt"
	"mayoi/internal/bg"
	"mayoi/locales"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// maxMatches is the most matches find counts.
const maxMatches = 20000

// findState is the find and replace widget of the editor.
type findState struct {
	open, replacing bool
	query, with     string
	matchCase, word bool
	regex           bool

	matches [][2]int // rune offsets of the matches in the document
	cur     int      // the current match, -1 for none
	err     string

	// What the matches are of: the query and options, the document and
	// its version.
	key     string
	doc     int
	version uint64
	stale   bool
	re      *regexp.Regexp
	// pending is the version of the document pendingDoc that matches are
	// being found for in the background, 0 for none.
	pending    uint64
	pendingDoc int

	input ui.Handle
	// box is the find widget, whose bounds tell how far down the editor
	// it covers.
	box ui.Handle
	// shook is when Return found no match, which shakes the box.
	shook  time.Time
	reveal bool // select the current match
	// countW is the width of the count of matches in the language
	// countFor: measured again only as it changes.
	countW   float32
	countFor string
	// lineH is the height of a line of the fields, measured once.
	lineH float32
}

func (f *findState) pattern() string {
	return fmt.Sprintf("%v|%v|%v|%s", f.matchCase, f.word, f.regex, f.query)
}

// openFind opens the find widget, with the selection's text as the query
// when it is short enough, on one line or several, and selects the query
// so typing replaces it.
func (a *app) openFind(replace bool) {
	if s := a.findTerminal(); s != nil {
		a.openTermFind(s)
		return
	}
	f := &a.find
	if v := a.activeDiff(); v != nil {
		// A diff finds in the lines it shows, which it cannot replace.
		if text := v.selectedText(); text != "" && !strings.Contains(text, "\n") && len(text) < 200 {
			f.query = text
		}
		f.open, f.replacing = true, false
		f.input.SelectAll()
		return
	}
	if d := a.activeEditor(); d != nil && d.preview != nil && d.preview.jsonl != nil {
		// A table finds the rows that hold the query.
		d.preview.jsonl.input.SelectAll()
		return
	}
	if v := a.activeMarkdown(); v != nil && !replace {
		// A preview finds in its rendered text, which it cannot replace.
		a.findPreview = v.markdown
		f.open, f.replacing = true, false
		f.input.SelectAll()
		return
	}
	if d := a.textEditor(); d != nil {
		snap := d.buf.Snapshot()
		if s, e := d.sel[0], d.sel[1]; s != e {
			s, e = min(s, e), max(s, e)
			// Measured in runes before it is copied, as a selection can be
			// the whole of a large file.
			if e-s < maxFindQuery {
				if text := snap.Slice(s, min(e, snap.Len())); len(text) < maxFindQuery {
					f.query = text
				}
			}
		}
	}
	f.open = true
	f.replacing = replace || f.replacing && f.open
	f.stale = true
	f.input.SelectAll()
}

// maxFindQuery is the longest selection find takes as its query, in bytes.
const maxFindQuery = 2000

// findStep goes to the next match of find, or the previous, opening find:
// in a terminal with the keyboard its output's, in a Markdown preview its
// rendered text's, else the editor's.
func (a *app) findStep(by int) {
	if s := a.findTerminal(); s != nil {
		a.termFindStep(s, by)
		return
	}
	a.find.open = true
	if v := a.activeDiff(); v != nil {
		a.stepDiff(v, by)
		return
	}
	if v := a.activeMarkdown(); v != nil {
		a.findPreview = v.markdown
		a.stepPreview(v.markdown, by)
		return
	}
	if d := a.textEditor(); d != nil {
		a.step(d, by)
	}
}

func (a *app) closeFind() {
	a.find.open = false
	a.focusColumn()
}

// asyncSearchBytes is the size of a document past which find looks for
// its matches in the background as it is edited, keeping typing quick.
const asyncSearchBytes = 256 << 10

// compile makes the regular expression of the query and its options.
func (f *findState) compile() (*regexp.Regexp, error) {
	return compileQuery(f.query, f.matchCase, f.word, f.regex)
}

// compileQuery makes the regular expression of a query of find or
// search and its options.
func compileQuery(query string, matchCase, word, regex bool) (*regexp.Regexp, error) {
	expr := query
	if !regex {
		expr = regexp.QuoteMeta(expr)
	}
	if word {
		expr = `\b` + expr + `\b`
	}
	if !matchCase {
		expr = "(?i)" + expr
	}
	return regexp.Compile("(?m)" + expr)
}

// scanMatches returns the rune offsets of re's matches in a snapshot. It
// may run on any goroutine.
func scanMatches(re *regexp.Regexp, snap ui.TextSnapshot) [][2]int {
	text := snap.String()
	var matches [][2]int
	runes, at := 0, 0 // the rune offset of byte at
	for _, m := range re.FindAllStringIndex(text, maxMatches) {
		if m[0] == m[1] {
			continue // empty matches, as of ^ or a*
		}
		runes += utf8.RuneCountInString(text[at:m[0]])
		start := runes
		runes += utf8.RuneCountInString(text[m[0]:m[1]])
		at = m[1]
		matches = append(matches, [2]int{start, runes})
	}
	return matches
}

// search finds the matches of the query in d, unless they were found for
// its text as it is.
func (a *app) search(d *editor) {
	a.searchIn(d, false)
}

// searchIn is search, which in the background, when async is set and d
// is large, only changes the matches when they are found: until then the
// matches of the text before the edit show.
func (a *app) searchIn(d *editor, async bool) {
	f := &a.find
	snap := d.buf.Snapshot()
	key := f.pattern()
	if !f.stale && f.key == key && f.doc == d.id && f.version == snap.Version() {
		return
	}
	queryChanged := f.key != key || f.doc != d.id
	// Another document shown, as in the column the keyboard moves to,
	// shows its matches and keeps its selection.
	sameQuery := f.key == key
	if async && !queryChanged && f.re != nil && snap.ByteLen() > asyncSearchBytes {
		if f.pending == snap.Version() && f.pendingDoc == d.id {
			return // on its way
		}
		f.pending, f.pendingDoc = snap.Version(), d.id
		re, id := f.re, d.id
		bg.Go(func() {
			defer recoverCrash()
			matches := scanMatches(re, snap)
			a.post(func() {
				if f.pending != snap.Version() || f.pendingDoc != id {
					return // superseded
				}
				f.pending, f.pendingDoc = 0, 0
				if f.key != key || f.doc != id || d.buf.Version() != snap.Version() {
					return // the query or the text changed meanwhile
				}
				a.applyMatches(d, matches, snap.Version(), false)
			})
		})
		return
	}
	f.key, f.doc, f.stale = key, d.id, false
	f.pending, f.pendingDoc = 0, 0
	f.matches, f.err, f.re = f.matches[:0], "", nil
	if f.query == "" {
		f.version, f.cur = snap.Version(), -1
		return
	}
	re, err := f.compile()
	if err != nil {
		f.version, f.err, f.cur = snap.Version(), locales.FindInvalid(), -1
		return
	}
	f.re = re
	a.applyMatches(d, scanMatches(re, snap), snap.Version(), queryChanged)
	if sameQuery {
		f.reveal = false
	}
}

// applyMatches takes the matches found in a version of d's text, keeping
// the current match in place, or choosing the first from the caret when
// the query changed.
func (a *app) applyMatches(d *editor, matches [][2]int, version uint64, queryChanged bool) {
	f := &a.find
	f.matches, f.version = matches, version
	if queryChanged || f.cur >= len(f.matches) {
		// The first match from the caret.
		caret := min(d.sel[0], d.sel[1])
		f.cur = sort.Search(len(f.matches), func(i int) bool { return f.matches[i][1] > caret })
		if f.cur == len(f.matches) {
			f.cur = 0
		}
		if len(f.matches) == 0 {
			f.cur = -1
		}
		f.reveal = queryChanged && f.cur >= 0
	}
}

// step moves to the next match, or the previous, round the ends.
func (a *app) step(d *editor, by int) {
	f := &a.find
	a.search(d)
	if len(f.matches) == 0 {
		return
	}
	if f.cur < 0 {
		f.cur = 0
	} else {
		f.cur = (f.cur + by + len(f.matches)) % len(f.matches)
	}
	f.reveal = true
}

// replaceOne replaces the current match, and goes to the next, or with by
// negative to the one before it.
func (a *app) replaceOne(d *editor, by int) {
	f := &a.find
	a.search(d)
	if f.cur < 0 || f.cur >= len(f.matches) || f.re == nil {
		return
	}
	m := f.matches[f.cur]
	old := d.buf.Slice(m[0], m[1])
	with := f.re.ReplaceAllString(old, a.replacement())
	end := m[0] + utf8.RuneCountInString(with)
	d.edit([2]int{end, end}, textEdit{m[0], m[1], with})
	a.search(d)
	if f.cur >= 0 {
		if by < 0 {
			// The previous match is the last before the text put in.
			f.cur = sort.Search(len(f.matches), func(i int) bool { return f.matches[i][0] >= m[0] }) - 1
			if f.cur < 0 {
				f.cur = len(f.matches) - 1
			}
		} else {
			// The next match is the one after the text put in.
			f.cur = sort.Search(len(f.matches), func(i int) bool { return f.matches[i][0] >= end })
			if f.cur == len(f.matches) {
				f.cur = min(0, len(f.matches)-1)
			}
		}
		f.reveal = f.cur >= 0
	}
}

// replaceAll replaces every match.
func (a *app) replaceAll(d *editor) {
	f := &a.find
	a.search(d)
	if len(f.matches) == 0 || f.re == nil {
		return
	}
	n := len(f.matches)
	with := a.replacement()
	// One step of undo: an edit per match, or of the whole text when
	// there are many.
	if n <= 500 {
		snap := d.buf.Snapshot()
		edits := make([]textEdit, n)
		for i, m := range f.matches {
			edits[i] = textEdit{m[0], m[1], f.re.ReplaceAllString(snap.Slice(m[0], m[1]), with)}
		}
		d.edit(d.sel, edits...)
	} else {
		text := d.buf.String()
		d.edit(d.sel, textEdit{0, d.buf.Len(), f.re.ReplaceAllString(text, with)})
	}
	a.search(d)
	a.fail("%s", locales.FindReplaced(n))
}

// replacement is the text a match is replaced with: as typed, or with
// $1 and the like expanded for a regular expression.
func (a *app) replacement() string { return replaceTemplate(a.find.with, a.find.regex) }

// replaceTemplate is the template a match is replaced by, for
// regexp.Expand and ReplaceAllString: with as typed, or with its $1 and
// the like when it replaces matches of a regular expression, and its
// \n, \t, \r and \\ as a newline, tab, return and backslash.
func replaceTemplate(with string, regex bool) string {
	if regex {
		return regexEscapes.Replace(with)
	}
	return strings.ReplaceAll(with, "$", "$$")
}

// regexEscapes turns the escapes of a regular expression's replacement
// into what they stand for, leaving any other backslash as typed.
var regexEscapes = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\t`, "\t", `\r`, "\r")

// matchRect is a match in view, in the content of the editor: its line,
// and where it starts and ends along it.
type matchRect struct {
	line   int
	x0, x1 float32
	cur    bool
}

// visibleMatches returns the matches on lines first up to last.
func (a *app) visibleMatches(d *editor, first, last int) []matchRect {
	f := &a.find
	if !f.open || f.doc != d.id || len(f.matches) == 0 {
		return nil
	}
	snap := d.buf.Snapshot()
	from, _ := snap.LineRange(first)
	_, to := snap.LineRange(last)
	i := sort.Search(len(f.matches), func(i int) bool { return f.matches[i][1] > from })
	var out []matchRect
	for ; i < len(f.matches) && f.matches[i][0] <= to && len(out) < 500; i++ {
		m := f.matches[i]
		if m[1] > snap.Len() {
			break // found in a longer text, before an edit
		}
		// A match of several lines is a rect on each of the lines in view.
		start := snap.LineAt(m[0])
		for line := max(start, first); line <= last && len(out) < 500; line++ {
			s, e := snap.LineRange(line)
			if line > start && m[1] <= s {
				break // it ends with the line break before
			}
			x0 := a.textWidth(snap.Slice(s, max(m[0], s)))
			x1 := a.textWidth(snap.Slice(s, min(m[1], e)))
			out = append(out, matchRect{line: line, x0: x0, x1: max(x1, x0+2), cur: i == f.cur})
			if m[1] <= e {
				break
			}
		}
	}
	return out
}

// textWidth measures a run of a line as the editor lays it out.
func (a *app) textWidth(s string) float32 { return a.font.width(s) }

// findCountMin is the narrowest find's count of matches is.
const findCountMin = 74

// findCountWidth is the width of find's count of matches: that of the
// widest text it shows in the app's language, so that none is cut short
// and the buttons after it stay put as the count grows.
func (a *app) findCountWidth(c *ui.Context) float32 {
	f := &a.find
	if loc := i18n.Locale(); loc != f.countFor || f.countW == 0 {
		m := locales.In(loc)
		w := float32(findCountMin)
		for _, s := range []string{m.FindCountMore(maxMatches, maxMatches), m.FindInvalid(), m.FindNoResults()} {
			tw, _ := c.MeasureText(0, ui.Span{Text: s, Size: findCountSize, Features: "tnum"})
			w = max(w, tw+4)
		}
		f.countW, f.countFor = w, loc
	}
	return f.countW
}

// findCountSize is the font size of find's count of matches.
const findCountSize = 11.5

// findView is the find widget, over the top right of the editor.
func (a *app) findView(c *ui.Context, d *editor) {
	f := &a.find
	if !f.open {
		return
	}
	if a.findReveal(d) {
		// Asked for after d was built, as by a match typed: the editor
		// goes there in the next frame built, which nothing else may ask
		// for.
		c.Invalidate()
	}
	a.findBoxView(c, findBox{
		n: len(f.matches), cur: f.cur, err: f.err,
		step:       func(by int) { a.step(d, by) },
		replaceOne: func(by int) { a.replaceOne(d, by) },
		replaceAll: func() { a.replaceAll(d) },
	})
}

// findReveal finds the matches of find in d, as it is open, and has d
// select the match find goes to, reporting whether it asked it to. Built
// before d, the pass a find arrow is clicked in ends having d go there.
func (a *app) findReveal(d *editor) bool {
	f := &a.find
	if !f.open {
		return false
	}
	a.searchIn(d, true)
	if !f.reveal || f.cur < 0 {
		return false
	}
	m := f.matches[f.cur]
	d.selectRange(m[0], m[1], true)
	f.reveal = false
	return true
}

// findBox is what the find widget finds in: its n matches, cur the
// current one, err why the query is invalid, step going to the match by
// after, and replaceOne, going on by after, and replaceAll, nil for text
// that cannot be replaced.
type findBox struct {
	n, cur     int
	err        string
	step       func(by int)
	replaceOne func(by int)
	replaceAll func()
}

// findBoxView is the find widget of b, over the top right of the column.
func (a *app) findBoxView(c *ui.Context, b findBox) {
	f, p := &a.find, a.pal
	canReplace := b.replaceOne != nil
	countW := a.findCountWidth(c)
	toggle := func(icon *ui.SVG, label string, on *bool) {
		if a.optionToggle(c, icon, label, on) {
			f.stale = true
		}
	}
	box := a.floating(c, ui.Column(c).Absolute().Top(4).Right(22).Width(430).Padding(5, 6).Gap(4).Radius(8), false).Bind(&f.box)
	shake(c, box, f.shook)
	box.Role(ui.RoleToolbar).Label(locales.FindLabel())
	// The fields grow with their lines, down from their first: what is
	// beside them stays on that line.
	padY := a.findFieldPad(c)
	firstLine := func(gap float32, children func()) {
		ui.Row(c).Height(findFieldH).Gap(gap).AlignItems(ui.Center).Children(children)
	}
	box.Children(func() {
		ui.Row(c).Gap(4).AlignItems(ui.Start).Children(func() {
			if canReplace {
				firstLine(0, func() {
					t := ui.ButtonBase(c).Size(18, 22).Radius(4).Justify(ui.Center).AlignItems(ui.Center).Label(locales.FindToggleReplace())
					if t.Hovered() {
						t.Background(p.hover)
					}
					t.Transition(hoverFade)
					t.Children(func() { chevron(c, f.replacing).FontSize(13).TextColor(p.muted) })
					if t.Clicked() {
						f.replacing = !f.replacing
					}
				})
			}
			field := ui.Row(c).Grow(1).MinHeight(findFieldH).Padding(0, 4, 0, 8).Gap(2).AlignItems(ui.Start).Radius(5).
				Background(p.editor).Border(1, p.border).Transition(fieldFocus)
			field.Children(func() {
				in := a.textKeys(ui.TextAreaBase(c.Key("find-query"), &f.query)).Bind(&f.input).Grow(1).FontSize(findFieldSize).
					Padding(padY, 0).Lines(1, 6).Placeholder(locales.FindLabel()).Label(locales.FindLabel())
				if in.Focused() {
					field.Border(1, p.accentDim)
				}
				if in.Changed() {
					f.stale = true
				}
				// The input keeps Return, Shift or not, so no Shortcut sees
				// it: a text area would break the line, and find steps.
				in.OnTextKey(func(k ui.TextKey) bool {
					if k.Key != ui.KeyEnter {
						return false
					}
					if b.n == 0 && f.query != "" {
						f.shook = c.Now()
					}
					b.step(enterStepMods(k.Mods))
					return true
				})
				ui.Row(c).Height(findFieldH - 2).Gap(2).AlignItems(ui.Center).Children(func() {
					toggle(iconCase, locales.FindMatchCase(), &f.matchCase)
					toggle(iconWord, locales.FindWholeWord(), &f.word)
					toggle(iconRegex, locales.FindRegex(), &f.regex)
				})
			})
			count, none := locales.FindNoResults(), true
			switch {
			case b.err != "":
				count = b.err
			case f.query == "":
				count, none = "", false
			case b.n >= maxMatches:
				count, none = locales.FindCountMore(b.cur+1, maxMatches), false
			case b.n > 0:
				count, none = locales.FindCount(b.cur+1, b.n), false
			}
			col := p.muted
			if none || b.err != "" {
				col = p.dangerFg
			}
			firstLine(4, func() {
				ui.Text(c, count).FontSize(findCountSize).FontFeatures("tnum").TextColor(col).Width(countW).SingleLine().TextAlign(ui.Center)
				if a.iconButton(c, iconArrowUp, locales.FindPrevMatch(keyText("Shift+Enter")), false).Disabled(b.n == 0).Clicked() {
					b.step(-1)
				}
				if a.iconButton(c, iconArrowDown, locales.FindNextMatch(), false).Disabled(b.n == 0).Clicked() {
					b.step(1)
				}
				if a.iconButton(c, iconX, locales.CloseEsc(), false).Clicked() {
					a.closeFind()
				}
			})
		})
		if !f.replacing || !canReplace {
			return
		}
		ui.Row(c).Gap(4).AlignItems(ui.Start).Padding(0, 0, 0, 22).Children(func() {
			field := ui.Row(c).Grow(1).MinHeight(findFieldH).Padding(0, 8).AlignItems(ui.Start).Radius(5).
				Background(p.editor).Border(1, p.border).Transition(fieldFocus)
			field.Children(func() {
				in := a.textKeys(ui.TextAreaBase(c.Key("find-with"), &f.with)).Grow(1).FontSize(findFieldSize).
					Padding(padY, 0).Lines(1, 6).Placeholder(locales.FindReplace()).Label(locales.FindReplace())
				if in.Focused() {
					field.Border(1, p.accentDim)
				}
				// Return replaces the match and goes on, Shift+Return back.
				in.OnTextKey(func(k ui.TextKey) bool {
					if k.Key != ui.KeyEnter {
						return false
					}
					b.replaceOne(enterStepMods(k.Mods))
					return true
				})
			})
			firstLine(4, func() {
				if a.iconButton(c, iconReplace, locales.FindReplaceOne(), false).Disabled(b.n == 0).Clicked() {
					b.replaceOne(1)
				}
				if a.iconButton(c, iconReplaceAll, locales.FindReplaceAll(), false).Disabled(b.n == 0).Clicked() {
					b.replaceAll()
				}
				// Under the count and the buttons after it, so that the
				// fields end alike: what is left of them past these two.
				ui.Box(c).Width(countW + 3*26 + 4*4 - (2*26 + 3*4))
			})
		})
	})
	if box.OverlayShortcut(0, ui.KeyEscape) || box.Shortcut(0, ui.KeyEscape) {
		a.closeFind()
	}
}

// enterStep is which way the Enter submitting in goes: back to the
// previous match with Shift, else on to the next.
func enterStep(in ui.Element) int {
	return enterStepMods(in.SubmittedMods())
}

// findFieldH is the height of a field of find on one line, and of each
// row of the widget.
const findFieldH = 26

// findFieldSize is the font size of the fields of find.
const findFieldSize = 12.5

// findFieldPad is the room above and below the text of a field of find
// that sets its one line in the middle of findFieldH.
func (a *app) findFieldPad(c *ui.Context) float32 {
	f := &a.find
	if f.lineH == 0 {
		_, f.lineH = c.MeasureText(0, ui.Span{Text: "Xg", Size: findFieldSize})
	}
	return max(0, (findFieldH-2-f.lineH)/2)
}

// enterStepMods is enterStep for the keys pressed with mods.
func enterStepMods(mods ui.Modifiers) int {
	if mods&ui.Shift != 0 {
		return -1
	}
	return 1
}

// optionToggle is a button of an option of find or search, as Match
// Case, shown pressed while *on is set. A click flips it, and reports so.
func (a *app) optionToggle(c *ui.Context, icon *ui.SVG, label string, on *bool) bool {
	p := a.pal
	b := ui.ButtonBase(c.Key(label)).Size(22, 20).Radius(4).Justify(ui.Center).AlignItems(ui.Center).Label(label).Tooltip(label)
	col := p.muted
	if *on {
		b.Background(p.active).Border(1, p.accentDim)
		col = p.text
	} else if b.Hovered() {
		b.Background(p.hover)
	}
	b.Transition(hoverFade)
	pressPose(b)
	b.Children(func() { ui.Icon(c, icon).FontSize(13).TextColor(col) })
	if b.Clicked() {
		*on = !*on
		return true
	}
	return false
}
