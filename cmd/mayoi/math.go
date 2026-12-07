package main

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"errors"
	"fmt"
	"html"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/MoeForge/moejs"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"

	"mayoi/locales"
)

// mathJS is MathJax, which typesets TeX and draws it as SVG, its glyphs
// paths, bundled by scripts/mathjax.sh into one script that sets the
// global MayoiMath.
//
//go:embed mathjax.js.gz
var mathJS []byte

// mathFormula is a formula drawn, in ems of the text it is in: as wide
// as w, reaching ascent above the baseline and depth below it.
type mathFormula struct {
	svg              *ui.SVG
	w, ascent, depth float32
	display          bool
	// hasText is whether MathJax set text in the formula's SVG for the
	// characters its math font lacks, as the 或 of \text{或}.
	hasText bool
	// source is the SVG of a formula that holds text, and tinted its
	// pictures in the colors it was drawn in, as a quote's or a heading's.
	source string
	tinted map[[4]uint8]*ui.SVG
	// err is why the formula could not be drawn, "" when it was.
	err string
}

// draw draws the formula in r, in color.
//
// An icon is drawn from a mask, which the text system rasterizes without
// fonts: a formula whose SVG holds text would show a gap where the text
// belongs. Those draw as a picture instead, whose text MyGo sets in the
// window's fonts. A picture's currentColor is the window's text color, so
// the picture is of the SVG with color in its place, and a formula in a
// quote or a heading takes their color as the formulas without text do.
func (f *mathFormula) draw(pt *ui.Painter, r ui.Rect, color style.Color) {
	if f.svg == nil || r.W <= 0 {
		return
	}
	if f.hasText {
		pt.Image(f.tint(color), r, ui.FillBox)
		return
	}
	pt.Icon(f.svg, r, color)
}

// mathTints is how many colors a formula that holds text keeps pictures
// of: those of text, quotes and headings, and a few to spare.
const mathTints = 8

// tint returns the formula's SVG with color for its currentColor, as a
// picture draws it in its own colors. A color's alpha is left out: the
// colors text is drawn in are opaque.
func (f *mathFormula) tint(color style.Color) *ui.SVG {
	c := color.SRGB()
	key := [4]uint8{c.R, c.G, c.B}
	if s, ok := f.tinted[key]; ok {
		return s
	}
	hex := fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	s, err := ui.ParseSVG([]byte(strings.ReplaceAll(f.source, "currentColor", hex)))
	if err != nil {
		s = f.svg
	}
	if f.tinted == nil || len(f.tinted) >= mathTints {
		f.tinted = map[[4]uint8]*ui.SVG{}
	}
	f.tinted[key] = s
	return s
}

// mathKey is a formula's TeX and whether it is in display style.
type mathKey struct {
	tex     string
	display bool
}

// mathTimeout is how long MathJax may take with a formula.
const mathTimeout = 5 * time.Second

// mathjax is the JavaScript runtime that runs MathJax, started as the
// first formula is drawn, one formula at a time.
var mathjax struct {
	sync.Mutex
	js     *jsEngine
	render moejs.Value
	err    error
}

func mathStart() error {
	zr, err := gzip.NewReader(bytes.NewReader(mathJS))
	if err != nil {
		return err
	}
	script, err := io.ReadAll(zr)
	if err != nil {
		return err
	}
	js, err := newJSEngine("mathjax.js", string(script), nil)
	if err != nil {
		return err
	}
	fn, err := js.eval("mathjax-render.js", "MayoiMath.render")
	if err != nil {
		return err
	}
	if !fn.IsObject() || !fn.AsObject().IsCallable() {
		return errors.New("mathjax: no render")
	}
	mathjax.js, mathjax.render = js, fn
	return nil
}

// mathSVG draws tex as SVG, in display style or within text.
func mathSVG(tex string, display bool) (string, error) {
	mathjax.Lock()
	defer mathjax.Unlock()
	if mathjax.js == nil && mathjax.err == nil {
		mathjax.err = mathStart()
	}
	if mathjax.err != nil {
		return "", mathjax.err
	}
	out, err := mathjax.js.callString(mathjax.render, mathTimeout, tex, display)
	if err != nil {
		if timedOut(err) {
			return "", errors.New(locales.ErrMathTimeout())
		}
		msg, _ := mathjax.js.thrown(err)
		return "", errors.New(msg)
	}
	return out, nil
}

var (
	mathViewBox = regexp.MustCompile(`viewBox="([^"]*)"`)
	mathError   = regexp.MustCompile(`data-mjx-error="([^"]*)"`)
	mathSize    = regexp.MustCompile(` (width|height)="[^"]*"`)
)

// renderMath draws the formula tex, in display style or within text.
func renderMath(tex string, display bool) *mathFormula {
	svg, err := mathSVG(tex, display)
	if err != nil {
		return &mathFormula{display: display, err: err.Error()}
	}
	if m := mathError.FindStringSubmatch(svg); m != nil {
		return &mathFormula{display: display, err: html.UnescapeString(m[1])}
	}
	// Text MathJax sets is characters its math font lacks, as the 或 of
	// \qquad\text{或}\qquad, which MyGo draws in the window's fonts: the
	// formula draws as a picture, which sets text, rather than as an icon.
	hasText := strings.Contains(svg, "<text")
	m := mathViewBox.FindStringSubmatch(svg)
	if m == nil {
		return &mathFormula{display: display, err: locales.ErrSVGNoSize()}
	}
	box := strings.Fields(m[1])
	var v [4]float64
	for i := range min(len(box), 4) {
		v[i], _ = strconv.ParseFloat(box[i], 64)
	}
	if len(box) != 4 || v[2] <= 0 || v[3] <= 0 {
		return &mathFormula{display: display, err: locales.ErrSVGNoSize()}
	}
	// The root is as large as its view box, in thousandths of an em,
	// rather than in ex, which MyGo does not measure.
	end := strings.IndexByte(svg, '>')
	root := mathSize.ReplaceAllString(svg[:end], "")
	root += ` width="` + box[2] + `" height="` + box[3] + `"`
	s, err := ui.ParseSVG([]byte(root + svg[end:]))
	if err != nil {
		return &mathFormula{display: display, err: err.Error()}
	}
	source := ""
	if hasText {
		source = root + svg[end:]
	}
	// The view box starts its height above the baseline.
	return &mathFormula{svg: s, display: display, hasText: hasText, source: source, w: float32(v[2] / 1000), ascent: float32(-v[1] / 1000), depth: float32((v[1] + v[3]) / 1000)}
}

// mathSpan is the span of a formula within text of size: a box it is
// drawn in, as wide as it and as high as it reaches above the baseline.
func mathSpan(f *mathFormula, size float32) ui.Span {
	return ui.Span{Text: "￼", ObjectWidth: max(f.w*size, 1), ObjectHeight: max(f.ascent*size, 0)}
}

// mathPlaces finds where the formulas of a text drawn as a RichText of
// spans in font, width wide, its lines lineHeight high, stand in it: the
// boxes of the formulas, in their order, below their tops by their
// depths.
//
// The text's own layout is out of reach, so spans are laid out again,
// in the font's own line spacing, and their lines spaced as the text's:
// as high as lineHeight or what is on them, centered in that height,
// and moved along as align, the text's, moves them.
func mathPlaces(spans []ui.Span, font ui.Font, width, lineHeight float32, align style.Alignment) []ui.Rect {
	tl := ui.ShapeRichText(spans, fontAttrs(font), width)
	// The objects are the glyphs marked as such, standing on their line's
	// baseline, as high and as deep as their spans say.
	var objects []ui.Rect
	for _, line := range tl.Lines {
		for _, g := range line.Glyphs {
			if !g.Object {
				continue
			}
			h, d, end := float32(0), float32(0), 0
			for _, s := range spans {
				end += utf8.RuneCountInString(s.Text)
				if g.Cluster < end {
					h, d = s.ObjectHeight, s.ObjectDescent
					break
				}
			}
			objects = append(objects, ui.Rect{X: g.X, Y: line.Baseline - h, W: g.Advance, H: h + d})
		}
	}
	if len(objects) == 0 {
		return nil
	}
	n := 0
	for _, s := range spans {
		n += utf8.RuneCountInString(s.Text)
	}
	// end is how far right a line goes.
	type line struct{ y, h, top, end float32 }
	var lines []line
	top := float32(0)
	for i := 0; i <= n; i++ {
		x, y, h := tl.Caret(i)
		if k := len(lines) - 1; k >= 0 && lines[k].y == y {
			lines[k].end = max(lines[k].end, x)
			continue
		}
		lines = append(lines, line{y, h, top, x})
		top += max(lineHeight, h)
	}
	out := make([]ui.Rect, len(objects))
	for i, o := range objects {
		base := o.Y + o.H
		l := lines[0]
		for _, k := range lines {
			if base >= k.y {
				l = k
			}
		}
		x := o.X
		switch align {
		case style.Center:
			x += max(0, width-l.end) / 2
		case style.End:
			x += max(0, width-l.end)
		}
		out[i] = ui.Rect{X: x, Y: l.top + o.Y - l.y + (max(lineHeight, l.h)-l.h)/2, W: o.W, H: o.H}
	}
	return out
}

// mathNode is a formula of TeX within text, between $ and $, or $$ and
// $$ for one in display style.
type mathNode struct {
	ast.BaseInline
	tex     string
	display bool
	// start and stop are where the formula and its $s are in the source,
	// which Live Preview hides them by.
	start, stop int
}

var kindMath = ast.NewNodeKind("Math")

func (n *mathNode) Kind() ast.NodeKind { return kindMath }

func (n *mathNode) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"TeX": n.tex}, nil)
}

// mathGuardParser is Goldmark's setext heading parser, or its thematic
// break parser, except that it leaves a line of = or - alone while the
// paragraph it would end is a display formula: the = of a matrix product's
// line alone is a heading underline to Goldmark, and three - a rule, and
// either would end the formula it is in.
type mathGuardParser struct {
	parser.BlockParser
}

func (p mathGuardParser) Open(parent ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	if mathFormulaOpen(pc, pc.LastOpenedBlock().Node, parent, reader.Source()) {
		return nil, parser.NoChildren
	}
	return p.BlockParser.Open(parent, reader, pc)
}

// mathOpenKey keeps, while a document parses, how far mathFormulaOpen
// looked through the lines of the paragraph it was last asked of.
var mathOpenKey = parser.NewContextKey()

// mathOpenLines is how far mathFormulaOpen looked through para's lines,
// and whether a $$ among them closed its formula.
type mathOpenLines struct {
	para   *ast.Paragraph
	seen   int
	closed bool
}

// mathFormulaOpen reports whether para is a paragraph whose display formula
// the line about to open would end: it opens with a $$ of its own, and the
// $$ that closes it comes after that line. The line that closes a formula
// ends it, so the parsers work again below it.
//
// It is asked of each line of = or - the paragraph takes, so it looks at
// each of its lines once: a $$ left open over thousands of lines of - would
// otherwise take seconds to parse.
func mathFormulaOpen(pc parser.Context, para ast.Node, parent ast.Node, source []byte) bool {
	p, ok := para.(*ast.Paragraph)
	if !ok || p.Parent() != parent {
		return false
	}
	lines := p.Lines()
	if lines.Len() == 0 || !isMathFenceLine(lines.At(0), source) {
		return false
	}
	// Every line the paragraph has taken so far, the last of them the one
	// to end: a $$ among them closes the formula before it.
	at, _ := pc.Get(mathOpenKey).(*mathOpenLines)
	if at == nil || at.para != p || at.seen > lines.Len() {
		at = &mathOpenLines{para: p, seen: 1}
		pc.Set(mathOpenKey, at)
	}
	for ; !at.closed && at.seen < lines.Len(); at.seen++ {
		at.closed = isMathFenceLine(lines.At(at.seen), source)
	}
	return !at.closed
}

// isMathFenceLine reports whether seg, a line of source, is a $$ of its own,
// which opens or ends a display formula.
func isMathFenceLine(seg text.Segment, source []byte) bool {
	return seg.Len() > 0 && bytes.Equal(bytes.TrimSpace(seg.Value(source)), []byte("$$"))
}

// mathParser parses the formulas of text as GitHub does: $$ to $$, or $
// to a $ that is not after a space nor before a digit, the first not
// before a space, the TeX between them left as it is.
type mathParser struct{}

func (mathParser) Trigger() []byte { return []byte{'$'} }

func (mathParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	l, pos := block.Position()
	line, _ := block.PeekLine()
	start := pos.Start
	fence := 1
	if len(line) > 1 && line[1] == '$' {
		fence = 2
	}
	if len(line) <= fence || fence == 1 && (line[1] == ' ' || line[1] == '\t' || line[1] == '\n') {
		return nil
	}
	block.Advance(fence)
	// The formula may go on over the lines of its paragraph.
	var tex []byte
	for {
		line, _ := block.PeekLine()
		if line == nil {
			// No end: the $ is a dollar.
			block.SetPosition(l, pos)
			return nil
		}
		for i := 0; i < len(line); i++ {
			switch {
			case line[i] == '\\':
				i++
				continue
			case line[i] != '$' || fence == 2 && (i+1 >= len(line) || line[i+1] != '$'):
				continue
			}
			tex = append(tex, line[:i]...)
			ok := len(bytes.TrimSpace(tex)) > 0
			if fence == 1 {
				last := tex[len(tex)-1]
				ok = ok && last != ' ' && last != '\t' && last != '\n' && (i+1 >= len(line) || line[i+1] < '0' || line[i+1] > '9')
			}
			if !ok {
				block.SetPosition(l, pos)
				return nil
			}
			block.Advance(i + fence)
			_, end := block.Position()
			return &mathNode{tex: string(bytes.TrimSpace(tex)), display: fence == 2, start: start, stop: end.Start}
		}
		tex = append(tex, line...)
		block.AdvanceLine()
	}
}
