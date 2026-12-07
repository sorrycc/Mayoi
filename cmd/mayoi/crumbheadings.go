package main

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"

	"mayoi/internal/bg"
	"mayoi/internal/symbols"
	"mayoi/internal/workspace"
	"mayoi/locales"
)

// headingOutline is the outline of a Markdown document's headings, as the
// breadcrumbs show it, kept for the version of the text it was read from.
type headingOutline struct {
	version uint64
	// read is set once the headings were read, and reading while they are
	// read again in the background, for a later version.
	read, reading bool
	heads         []symbols.Symbol
	// labels are the headings' text as a reader sees it, without its
	// marks: a link's label, not its address, by the place of each.
	labels []string
	// parent is the heading each is under, -1 for one at the top, and
	// kids the headings right under each, roots those at the top.
	parent []int
	kids   map[int][]int
	roots  []int
}

// headingsOf returns the outline of the headings of a Markdown document.
// The first is read at once; after an edit, the last one read stands
// while the text is read again in the background, as reading a long note
// at each key would slow typing.
func (a *app) headingsOf(d *document) *headingOutline {
	o := &d.headings
	version := d.buf.Version()
	switch {
	case !o.read:
		*o = readOutline(d.buf.Snapshot())
		o.version, o.read = version, true
	case o.version != version && !o.reading:
		o.reading = true
		snap := d.buf.Snapshot()
		bg.Go(func() {
			defer recoverCrash()
			n := readOutline(snap)
			n.version, n.read = version, true
			a.post(func() {
				*o = n
				a.invalidate()
			})
		})
	}
	return o
}

// readOutline reads the outline of the headings of a Markdown text, with
// the text each shows.
func readOutline(snap ui.TextSnapshot) headingOutline {
	o := outlineOf(symbols.Find(snap, true))
	o.labels = headingLabels(snap, o.heads)
	return o
}

// headingMarks are the characters a heading's Markdown is marked with;
// a heading without any shows as it is written.
const headingMarks = "\\`*_[]<>!&~="

// linkDefinition finds the label of a link reference definition, not a
// footnote's.
var linkDefinition = regexp.MustCompile(`^ {0,3}\[([^\]^][^\]]*)\]:`)

// headingLabels are the texts headings show: their Markdown read as a
// reader sees it, with links by reference resolved against the text's
// definitions. One left with nothing to show shows as it is written.
func headingLabels(snap ui.TextSnapshot, heads []symbols.Symbol) []string {
	labels := make([]string, len(heads))
	var md parser.Parser
	var refs []parser.Reference
	read := false
	for i, h := range heads {
		labels[i] = h.Name
		if !strings.ContainsAny(h.Name, headingMarks) {
			continue
		}
		if md == nil {
			md = markdownParser(false)
		}
		// The definitions read once, for the first heading that may link.
		if !read && strings.Contains(h.Name, "[") {
			refs, read = linkDefinitions(snap), true
		}
		if s := headingLabel(md, refs, h.Name); s != "" {
			labels[i] = s
		}
	}
	return labels
}

// linkDefinitions are the link reference definitions of a Markdown text,
// those with lines short enough to be read.
func linkDefinitions(snap ui.TextSnapshot) []parser.Reference {
	var refs []parser.Reference
	for i := range snap.LineCount() {
		s, e := snap.LineRange(i)
		if e-s > 400 {
			continue
		}
		line := snap.Slice(s, e)
		if !strings.Contains(line, "]:") {
			continue
		}
		if m := linkDefinition.FindStringSubmatch(line); m != nil {
			refs = append(refs, parser.NewReference([]byte(m[1]), nil, nil))
		}
	}
	return refs
}

// headingLabel is the text a heading's Markdown shows, read as a heading
// so that one like "1. Steps" is not read as a list.
func headingLabel(md parser.Parser, refs []parser.Reference, name string) string {
	src := []byte("# " + name)
	pc := parser.NewContext()
	for _, r := range refs {
		pc.AddReference(r)
	}
	tree := md.Parse(text.NewReader(src), parser.WithContext(pc))
	h, ok := tree.FirstChild().(*ast.Heading)
	if !ok {
		return ""
	}
	return strings.TrimSpace(headingSpaces.ReplaceAllString(markdownPlainText(h, src), " "))
}

// headingSpaces are the runs of spaces markup left out of a heading's
// text leaves behind.
var headingSpaces = regexp.MustCompile(`[ \t]{2,}`)

// outlineOf nests headings by their levels: each under the last before it
// of a lower level.
func outlineOf(heads []symbols.Symbol) headingOutline {
	o := headingOutline{heads: heads, parent: make([]int, len(heads)), kids: map[int][]int{}}
	var stack []int
	for i, h := range heads {
		for len(stack) > 0 && len(heads[stack[len(stack)-1]].Detail) >= len(h.Detail) {
			stack = stack[:len(stack)-1]
		}
		o.parent[i] = -1
		if len(stack) > 0 {
			o.parent[i] = stack[len(stack)-1]
			o.kids[o.parent[i]] = append(o.kids[o.parent[i]], i)
		} else {
			o.roots = append(o.roots, i)
		}
		stack = append(stack, i)
	}
	return o
}

// label is the text heading i shows, its source for an outline read
// without them.
func (o *headingOutline) label(i int) string {
	if i < len(o.labels) {
		return o.labels[i]
	}
	return o.heads[i].Name
}

// chain is the headings that hold a line, from the outermost: the last
// heading at or before it, and those it is under. Empty before the first.
func (o *headingOutline) chain(line int) []int {
	var out []int
	for i := o.headingAt(line); i >= 0; i = o.parent[i] {
		out = append(out, i)
	}
	for l, r := 0, len(out)-1; l < r; l, r = l+1, r-1 {
		out[l], out[r] = out[r], out[l]
	}
	return out
}

// headingAt is the last heading at or before a line, -1 for none.
func (o *headingOutline) headingAt(line int) int {
	return sort.Search(len(o.heads), func(i int) bool { return o.heads[i].Line > line }) - 1
}

// placeLine is the line of a place at the top of a preview, the last
// line for its end. A line more than half in view counts, as a heading
// scrolled to sits a hair below the top.
func placeLine(place float32) int {
	if place == markdownEnd {
		return math.MaxInt
	}
	return int(place + 0.5)
}

// headingLevel names a heading's level, as H2, by its marks.
func headingLevel(h symbols.Symbol) string { return fmt.Sprintf("H%d", len(h.Detail)) }

// readingLine is the line of a document's text the reader is at: the
// caret's, or in the Reading view, which has none, the line at the top of
// what shows.
func readingLine(d *editor) int {
	if d.preview != nil {
		if m := d.preview.markdown; m != nil {
			return placeLine(m.sync.top)
		}
		return -1
	}
	snap := d.buf.Snapshot()
	return snap.LineAt(min(d.sel[1], snap.Len()))
}

// headingCrumbs are the headings of a Markdown document the reader is
// in, after the file's name, and nil for another document, one without
// headings, or a place before the first.
func (a *app) headingCrumbs(d *editor) (*headingOutline, []int) {
	if d == nil || !isMarkdown(d.document) || d.preview != nil && d.preview.markdown == nil {
		return nil, nil
	}
	o := a.headingsOf(d.document)
	if len(o.heads) == 0 {
		return nil, nil
	}
	return o, o.chain(readingLine(d))
}

// openHeadingCrumbs opens the box of the headings of the document tab t
// of column col shows, below heading crumb at, or closes it if it is the
// one open.
func (a *app) openHeadingCrumbs(col *column, t *colTab, at int) {
	k := &a.crumbs
	if k.open && k.tab == t && k.heads && k.at == at {
		k.open = false
		return
	}
	*k = crumbsPicker{
		open: true, col: col, tab: t, file: t.path(), heads: true, at: at, gen: k.gen + 1,
		outline: outlineState[int]{Indent: treeStep}, sel: -1, focus: true, reveal: "-",
	}
	k.outline.List.Selected = &k.sel
	// Every heading open, as VS Code's outline opens.
	o := a.headingsOf(t.ed.document)
	for i := range o.kids {
		k.outline.Open.Add(i)
	}
}

// headingFilter is what a query of the box of headings found: the
// headings it matched, with the places of the characters it matched, and
// the headings that show, those matched and those they are under, as the
// tree's roots and kids. Nil hits shows them all.
type headingFilter struct {
	query   string
	version uint64
	hits    map[int][]int
	roots   []int
	kids    map[int][]int
}

// filterHeadings finds the headings the box's query matches, once for
// each query and version of the outline.
func (k *crumbsPicker) filterHeadings(o *headingOutline) *headingFilter {
	q := strings.TrimSpace(k.query)
	f := &k.filter
	if f.query == q && f.version == o.version && (q == "") == (f.hits == nil) {
		return f
	}
	*f = headingFilter{query: q, version: o.version}
	if q == "" {
		return f
	}
	names := make([]string, len(o.heads))
	for i := range o.heads {
		names[i] = o.label(i)
	}
	f.hits = map[int][]int{}
	f.kids = map[int][]int{}
	shown := map[int]bool{}
	for _, m := range workspace.Fuzzy(names, q, len(names)) {
		f.hits[m.Index] = m.Positions
		for i := m.Index; i >= 0 && !shown[i]; i = o.parent[i] {
			shown[i] = true
		}
	}
	// In the outline's order, each under the heading it is under.
	for i := range o.heads {
		switch {
		case !shown[i]:
		case o.parent[i] < 0:
			f.roots = append(f.roots, i)
		default:
			f.kids[o.parent[i]] = append(f.kids[o.parent[i]], i)
		}
	}
	return f
}

// headingsFilterField is the field atop the box of headings that filters
// them as it is typed in. It has the keyboard: Up and Down choose among
// the rows, and Enter goes to the one chosen.
func (a *app) headingsFilterField(o *headingOutline) (submitted bool) {
	p := a.pal
	k := &a.crumbs
	ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Height(explorerRowH+4), style.Padding(0, 8), style.Margin(0, 0, 4, 0), style.BorderColor(p.border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Icon(iconSearch).Style(style.FontSize(12), style.TextColor(p.faint), style.NoShrink(true))
		tin := ui.TextInputBase(bound(&k.query)).Placeholder(locales.CrumbsFilterHeadings())
		in := a.textKeys(tin.Element.Key("crumbs-filter")).Style(style.Grow(1), style.FontSize(12.5)).Label(locales.CrumbsFilterHeadings())
		tin.OnChange(func() {
			k.reveal = "first"
			for i := range o.kids {
				k.outline.Open.Add(i)
			}
		})
		if k.focus {
			k.focus = false
			in.Focus()
		}
		rows := k.outline.Rows()
		move := func(to int) {
			if rows > 0 {
				k.sel = min(max(to, 0), rows-1)
				k.outline.List.ScrollIntoView(k.sel)
			}
		}
		in.OnShortcut(0, ui.KeyDown, func() { move(k.sel + 1) })
		in.OnShortcut(0, ui.KeyUp, func() { move(k.sel - 1) })
		in.OnShortcut(0, ui.KeyPageDown, func() { move(k.sel + crumbsPage) })
		in.OnShortcut(0, ui.KeyPageUp, func() { move(k.sel - crumbsPage) })
		tin.OnSubmit(func() { k.reveal = "submit"; requestFrame() })
	})
	return false
}

// crumbsPage is how many rows Page Up and Page Down move in the box.
const crumbsPage = 10

// headingsTree is the box's tree of the headings, under a field that
// filters them: a click on one, or Enter, goes to it, and its arrow folds
// the headings under it.
func (a *app) headingsTree(d *editor) {
	c := ui.Current()
	p := a.pal
	k := &a.crumbs
	o, chain := a.headingCrumbs(d)
	if o == nil {
		ui.Text(locales.CrumbsNoHeadings()).Style(style.FontSize(12.5), style.TextColor(p.muted), style.Padding(6, 10), style.MaxWidth(style.Percent(100)))
		return
	}
	submitted := a.headingsFilterField(o)
	f := k.filterHeadings(o)
	roots, kids := o.roots, o.kids
	if f.hits != nil {
		roots, kids = f.roots, f.kids
	}
	if len(roots) == 0 {
		ui.Text(locales.CrumbsNoHeadingMatch()).Style(style.FontSize(12.5), style.TextColor(p.muted), style.Padding(6, 10), style.MaxWidth(style.Percent(100)))
		return
	}
	here := -1
	if len(chain) > 0 {
		here = chain[len(chain)-1]
	}
	// The rows the tree shows: the headings, less those under one folded.
	rows := 0
	var count func(items []int)
	count = func(items []int) {
		for _, i := range items {
			rows++
			if k.outline.Open.Has(i) {
				count(kids[i])
			}
		}
	}
	count(roots)
	base := c.Theme()
	quiet := *base
	quiet.Accent, quiet.AccentText, quiet.SurfaceHover = p.active, p.text, p.hover
	c.SetTheme(&quiet)
	children := func(i int) []int {
		if i < 0 || i >= len(o.heads) {
			return nil
		}
		return kids[i]
	}
	k.outline.flatten(roots, children)
	expanded := ui.NewSet[int]()
	for i := range k.outline.Open.All() {
		expanded.Add(i)
	}
	ui.Effect(func() {
		keys := expanded.Keys()
		k.outline.Open.Clear()
		for _, i := range keys {
			k.outline.Open.Add(i)
		}
	})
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
	goHeading := func(i int) {
		if i >= 0 && i < len(o.heads) {
			a.closeCrumbs()
			a.goToHeading(d, o.heads[i].Line)
		}
	}
	out := ui.Tree(roots, func(i int) int { return i }, children, func(i int, r ui.TreeRow) {
		live(func() {
			if i < 0 || i >= len(o.heads) {
				return
			}
			h, name := o.heads[i], o.label(i)
			row := ui.Row().Style(style.Grow(1), style.Gap(6), style.Align(style.Center), style.Height(explorerRowH)).Label(name)
			row.OnClick(func() { a.post(func() { goHeading(i) }) })
			row.Children(func() {
				ui.Text(headingLevel(h)).Style(style.FontSize(10.5), style.FontFeatures("tnum"), style.TextColor(p.faint), style.SingleLine(true), style.Width(18), style.NoShrink(true))
				var label ui.Element
				switch pos, hit := f.hits[i]; {
				case f.hits == nil:
					label = ui.Text(name).Style(style.TextColor(p.text))
				case hit:
					label = ui.Spans(a.matchSpans(name, 0, pos, p.text))
				default:
					label = ui.Text(name).Style(style.TextColor(p.muted))
				}
				label.Style(style.FontSize(13)).Style(style.SingleLine(true)).Style(style.Shrink(1)).Style(style.MinWidth(0))
				if i != here {
					return
				}
				label.Style(style.FontWeight(600))
				ui.Spacer()
				ui.Box().Key("here").Style(style.Width(6), style.Height(6)).Style(style.Radius(3), style.NoShrink(true), style.Background(p.accent), style.Margin(0, 6, 0, 0))
			})
		})
	}).Expanded(expanded).Select(sel)
	out.Key("crumbs-headings").Style(style.Height(crumbsTreeH(rows)), style.Gap(0))
	out.Ref(&k.view)
	k.outline.List.bind(out, out.Element)
	out.OnShortcut(0, ui.KeyEnter, func() {
		if k.sel >= 0 && k.sel < k.outline.Rows() {
			a.post(func() { goHeading(k.outline.Item(k.sel)) })
		}
	})
	c.SetTheme(base)
	switch k.reveal {
	case "":
	case "first":
		k.reveal = ""
		for r := range k.outline.Rows() {
			if i := k.outline.Item(r); f.hits == nil && i == here || f.hits != nil && f.hits[i] != nil {
				k.sel = r
				k.outline.List.ScrollIntoView(r)
				break
			}
		}
	default:
		k.reveal = ""
		for r := range k.outline.Rows() {
			if k.outline.Item(r) == here {
				k.sel = r
				k.outline.List.ScrollIntoView(r)
			}
		}
	}
	if submitted && k.sel >= 0 && k.sel < k.outline.Rows() {
		goHeading(k.outline.Item(k.sel))
	}
	if k.reveal == "submit" {
		k.reveal = ""
		if k.sel >= 0 && k.sel < k.outline.Rows() {
			goHeading(k.outline.Item(k.sel))
		}
	}
}

// goToHeading takes an editor to the heading on a line: in its text, the
// caret to the heading at the top, under the lines that stick; in the
// Reading view, the heading scrolled to the top.
func (a *app) goToHeading(d *editor, line int) {
	if d.preview != nil {
		if m := d.preview.markdown; m != nil {
			m.sync.want, m.sync.placing, m.sync.tries = float32(line), true, 0
			a.invalidate()
		}
		return
	}
	a.queueEdit(d, func(d *editor) { a.jumpToScope(d, line) })
}

// headingCrumbsShown are the places in a chain of headings the
// breadcrumbs show, -1 for an ellipsis in the place of those left out: all
// of a short chain, and of a long one the outermost and the innermost two,
// so that where the reader is keeps room to read.
func headingCrumbsShown(n int) []int {
	if n <= 3 {
		out := make([]int, n)
		for i := range out {
			out[i] = i
		}
		return out
	}
	return []int{0, -1, n - 2, n - 1}
}

// headingCrumbsView shows the headings the reader is in, after the file's
// name, each opening the box of the document's headings, the innermost
// brighter. A heading the reader comes into opens its room as it fades in,
// one left closes it, and those after slide along.
func (a *app) headingCrumbsView(col *column, t *colTab, o *headingOutline, chain []int) {
	p := a.pal
	k := &a.crumbs
	for _, n := range headingCrumbsShown(len(chain)) {
		// The ellipsis stands for the headings left out, and opens the
		// box below the innermost of them.
		key, name, label := "heading-more", "…", locales.CrumbsHeadings()
		at := len(chain) - 3
		if n >= 0 {
			name = o.label(chain[n])
			key, label, at = fmt.Sprintf("heading:%d", chain[n]), locales.CrumbsHeadingTip(name), n
		}
		inner := n == len(chain)-1
		ui.Row().Key(key).Style(style.Gap(4), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Style(crumbIn).Children(func() {
			ui.Icon(iconChevronRight).Style(style.FontSize(11), style.TextColor(p.faint), style.NoShrink(true))
			on := k.open && k.tab == t && k.heads && k.at == at
			b := ui.ButtonBase().Key("crumb").Style(style.Height(crumbsH-6), style.Padding(0, 5), style.Radius(4), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Label(label)
			if n < 0 {
				b.Style(style.NoShrink(true))
			}
			b.Style(style.When(on, style.Of(style.Background(p.hover))), style.Hover(style.Background(p.hover)), hoverFade).Group()
			b.Children(func() {
				fg := p.muted
				if inner || on {
					fg = p.text
				}
				ui.Text(name).Style(style.FontSize(12), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.TextColor(fg), style.GroupHover(style.TextColor(p.text)))
			})
			b.OnClick(func() {
				a.openHeadingCrumbs(col, t, at)
			})
			if on {
				a.crumbsBox(b)
			}
		})
	}
}
