package main

import (
	"bytes"
	"cmp"
	"fmt"
	"html"
	"maps"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"mayoi/internal/bg"
	"mayoi/internal/highlight"
	"mayoi/internal/remote"
	"mayoi/internal/vfs"
	"mayoi/locales"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// markdownPreview keeps parsed blocks and the pane's place between edits.
type markdownPreview struct {
	blocks []markdownBlock
	// slugs are the blocks of the headings, by their anchors, which a
	// link to #slug scrolls to.
	slugs map[string]int
	// tables are the widths of the columns of the tables, by their first
	// rows, as measured in font.
	tables    map[int][]float32
	tableFont ui.Font
	// words are the words of the text, outside its code, and minutes how
	// long it takes to read, which the status bar shows.
	words, minutes int
	// lines are the lines of the text parsed.
	lines    int
	sync     markdownSync
	cache    markdownCache
	root     string
	measure  float32
	measured ui.Font
	list     listState
	scroll   scrollState
	observed uint64
	path     string
	pending  bool
	// refetch is whether a picture of the web arrived since the last
	// parse, for the text to be parsed again to show it.
	refetch bool
	// mermaid is the style the last parse asked for draws diagrams in,
	// nil for none, and sources the blocks of Mermaid shown as their
	// source, by their lines.
	mermaid *mermaidStyle
	sources map[int]bool
	// passInput, when set, takes the input a diagram has no use for, as
	// Live Preview scrolls its text and edits a block's source by it.
	passInput func(ui.InputEvent) bool
	// cellEditing, when set, edits the cells of a table in place, as Live
	// Preview does: it reports whether the cell of row r, 0 its header,
	// and column k is the one being edited, whose input cellInput draws.
	// cellPress takes a press on a cell, reporting whether it did.
	cellEditing func(r, k int) bool
	cellInput   func(align mygostyle.Alignment, size float32)
	cellPress   func(r, k int, ev ui.InputEvent) bool
	// cellMenu fills the menu of a cell, its context menu, as Live
	// Preview's that adds and takes away rows and columns.
	cellMenu func(r, k int, m *ui.Menu)
	// cellWidth is how wide the column of the cell being edited is at
	// least, k, -1 for none, for its source to show, in font.
	cellWidth func(font ui.Font) (k int, w float32)
	// math is whether the last parse drew math, and places where the
	// formulas within the texts it drew stand, by their texts' runs.
	math       bool
	places     map[*markdownInline]mathPlacement
	running    bool
	generation atomic.Uint64
	// found are the matches of find in the text shown, of the query and
	// options findPattern and the blocks findBlocks, findCur the current
	// one, -1 for none, and findErr why the query is invalid. reveal
	// scrolls to the current one.
	found       []markdownMatch
	findPattern string
	findBlocks  string
	findCur     int
	findErr     string
	reveal      bool
}

type markdownInline struct {
	text, link, image                     string
	bold, italic, strike, mark, code, raw bool
	// tag is a #tag, on a pill of the accent, as Live Preview shows it,
	// and missing a wiki link to a note there is not, fainter than a link.
	tag, missing bool
	bitmap       ui.ImageSource
	w, h         float32
	kind         highlight.Kind
	// math is the formula the run draws, its text its source.
	math *mathFormula
	// underline, small and script are of HTML's <u>, <small>, and <sup>
	// as 1 or <sub> as -1 whose text has no characters raised or
	// lowered, which shows smaller.
	underline, small bool
	script           int8
	// dark and light are the pictures of a <picture> for the dark theme
	// and the light one, which show in its place in them.
	dark, light *markdownInline
}

type markdownKind uint8

const (
	markdownParagraph markdownKind = iota
	markdownHeading
	markdownRule
	markdownCodeBlock
	markdownImageBlock
	markdownTable
	markdownTableHeader
	// markdownAlertTitle is the first row of a GitHub alert, its icon and
	// its kind, as "Note".
	markdownAlertTitle
	// markdownMathBlock is a formula in display style, in a block of math
	// or alone in its paragraph between $$ and $$.
	markdownMathBlock
	// markdownEmbedTitle is the line over a note embedded, ![[note]],
	// which names it.
	markdownEmbedTitle
)

// markdownAlert is the kind of a GitHub alert, a quote that opens with
// [!NOTE] or another of them, or of an Obsidian callout, as [!bug]; 0
// for a plain quote.
type markdownAlert uint8

const (
	alertNone markdownAlert = iota
	alertNote
	alertTip
	alertImportant
	alertWarning
	alertCaution
	// Obsidian's callouts beyond GitHub's five, each in its own color,
	// with its own icon.
	alertAbstract
	alertInfo
	alertTodo
	alertSuccess
	alertQuestion
	alertFailure
	alertDanger
	alertBug
	alertExample
	alertQuote
)

// markdownAlerts are the kinds of alerts by their markers: GitHub's five,
// and Obsidian's callouts, as [!info] or [!danger], with their aliases. A
// marker of no kind known is a note, as Obsidian takes one.
var markdownAlerts = map[string]markdownAlert{
	"NOTE": alertNote, "TIP": alertTip, "IMPORTANT": alertImportant, "WARNING": alertWarning, "CAUTION": alertCaution,
	"HINT": alertTip, "ATTENTION": alertWarning,
	"ABSTRACT": alertAbstract, "SUMMARY": alertAbstract, "TLDR": alertAbstract,
	"INFO": alertInfo, "TODO": alertTodo,
	"SUCCESS": alertSuccess, "CHECK": alertSuccess, "DONE": alertSuccess,
	"QUESTION": alertQuestion, "HELP": alertQuestion, "FAQ": alertQuestion,
	"FAILURE": alertFailure, "FAIL": alertFailure, "MISSING": alertFailure,
	"DANGER": alertDanger, "ERROR": alertDanger, "BUG": alertBug, "EXAMPLE": alertExample,
	"QUOTE": alertQuote, "CITE": alertQuote,
}

type markdownImageKey struct {
	path  string
	mtime time.Time
	size  int64
}

// markdownCache keeps the images a parse decoded and the code it
// highlighted, by language and text, for the next parse of the document,
// which drops those it no longer has.
type markdownCache struct {
	images map[markdownImageKey]markdownInline
	code   map[[2]string][]markdownInline
	// mermaid is the style its blocks of Mermaid are drawn in as
	// diagrams, nil to show their source, and diagrams the diagrams of
	// their source drawn in it.
	mermaid  *mermaidStyle
	diagrams map[string]*mermaidDiagram
	// math is whether its math is drawn, and formulas the formulas of its
	// TeX drawn, by their TeX and whether in display style.
	math     bool
	formulas map[mathKey]*mathFormula
	// arrived is called once a picture of the web a parse asked for is
	// fetched or failed, for the preview to parse again; without it, those pictures
	// are not fetched. allow, when set, says which of them may be: those
	// of other hosts show as their alt text.
	arrived func()
	allow   func(url string) bool
	// keep is set while one parse of Live Preview parses each of its
	// blocks, which then let go of nothing the others drew; blocks are
	// those blocks, by their source, which the next parse takes as they
	// are.
	keep   bool
	blocks map[string][]markdownBlock
	// embeds is how deep in notes embedded a parse is, and used the
	// pictures the text's parse used, which those of notes embedded add to.
	embeds int
	used   map[markdownImageKey]bool
	// links are the files of the wiki links a parse found, by the root,
	// the folder of the note and the target, for each to be found once.
	links map[[3]string]string
	// paths are whether the bare paths of a parse's text name files, by
	// the folder of the note and the path, for each to be looked for once.
	paths map[[2]string]bool
	// typing is the target of the wiki link being typed, "" for none.
	typing string
}

// markdownBlock is a paragraph-sized row, including its enclosing lists and quotes.
type markdownBlock struct {
	kind                 markdownKind
	offset, markerWidth  float32
	tight                bool
	level, indent, quote int
	marker, language     string
	runs                 []markdownInline
	cells                [][]markdownInline
	aligns               []east.Alignment
	// table is the first row of the table a row is of, and row the place
	// of a row of its body, from 1; last marks the table's last row,
	// whose corners are round.
	table, row int
	last       bool
	// alert is the kind of the alert the block is in, and alertAt the
	// depth of its quote.
	alert   markdownAlert
	alertAt int
	// title is an alert's own title, as Obsidian's [!NOTE] Title, which
	// stands for the word of its kind, and word the type its marker is
	// of, as typed, "faq" of [!faq].
	title, word string
	// fold is how the callout an alert's title opens folds, '-' or '+', 0
	// for one that does not, and foldKey its marker line, by which its
	// document keeps whether it is folded. folds are the keys of the
	// callouts that fold that the block is in, which hide it while one
	// is folded.
	fold    byte
	foldKey string
	folds   []string
	// embed is how deep in notes embedded the block is, 0 for one of the
	// text itself; file is the note it is of, and heading the heading
	// whose part of it shows, which its title's click opens.
	embed         int
	file, heading string
	// embedAt is how many of the block's quotes are around the note
	// embedded it is of, whose bars stand before the note's.
	embedAt int
	// slug is a heading's anchor, as GitHub makes it, which a link to
	// #slug scrolls to.
	slug string
	// anchors are the other places a link to #anchor scrolls to: the
	// footnote the block starts and the references to footnotes in it.
	anchors []string
	// footnote is whether the block is of a footnote, smaller and muted.
	footnote bool
	// line is the line of the text the block starts on, from 0, which the
	// preview scrolls with as the text scrolls.
	line int
	// align is how the block aligns its text, as <p align="center"> does.
	align mygostyle.Alignment
	// diagram is the diagram a block of Mermaid draws, or why it could not.
	diagram *mermaidDiagram
	// formula is the formula a block of math draws, or why it could not.
	formula *mathFormula
}

func isMarkdown(d *document) bool { return d.markdown || isMarkdownPath(d.path) }

// asMarkdown has an untitled document shown as Markdown, as a preview
// command run on it asks.
func (a *app) asMarkdown(d *document) {
	if d.path != "" || d.markdown {
		return
	}
	d.markdown = true
	d.hl.Close()
	d.hl = highlight.New(highlight.Lexer("untitled.md"), a.invalidate)
	a.invalidate()
}

// previewable reports whether a preview command can preview a document,
// an untitled one taken as Markdown, and says why when it cannot.
func (a *app) previewable(d *document) bool {
	a.asMarkdown(d)
	if canPreview(d) {
		return true
	}
	a.tell(note{message: locales.PreviewNone(d.name())})
	return false
}

func isMarkdownPath(path string) bool {
	ext := filepath.Ext(path)
	return strings.EqualFold(ext, ".md") || strings.EqualFold(ext, ".markdown") || strings.EqualFold(ext, ".mdx")
}

func canPreview(d *document) bool {
	if isSVG(d) || isMarkdown(d) || isMermaid(d) || isJSONL(d) {
		return true
	}
	p, _ := previewOf(d)
	return p != nil
}

// markdownMdx blanks top-level MDX import/export blocks until a blank
// line, preserving line endings and code fences.
func markdownMdx(source []byte) []byte {
	var out strings.Builder
	out.Grow(len(source))
	s := string(source)
	var fence byte // the ` or ~ an open fence is of, 0 when none is
	fenceLen := 0
	inJS := false
	// afterBlank is whether the line before was blank or there is none,
	// blank being of the source's lines, not of what blanking made.
	afterBlank := true
	for len(s) > 0 {
		line := s
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			line, s = s[:i+1], s[i+1:]
		} else {
			s = ""
		}
		// body is the line's text, term its end as the file has it.
		body, term := line, ""
		if strings.HasSuffix(body, "\r\n") {
			body, term = body[:len(body)-2], "\r\n"
		} else if strings.HasSuffix(body, "\n") {
			body, term = body[:len(body)-1], "\n"
		}
		spaces := 0
		for spaces < len(body) && body[spaces] == ' ' {
			spaces++
		}
		indented := spaces > 3 || spaces < len(body) && body[spaces] == '\t'
		rest := body[spaces:]
		wasBlank := strings.TrimSpace(body) == ""
		switch {
		case inJS:
			if wasBlank {
				inJS = false
				out.WriteString(line)
			} else {
				out.WriteString(term)
			}
		case fence != 0:
			out.WriteString(line)
			if !indented && fenceCloses(rest, fence, fenceLen) {
				fence = 0
			}
		case !indented && fenceOpens(rest):
			fence, fenceLen = rest[0], fenceRun(rest)
			out.WriteString(line)
		case !indented && afterBlank &&
			(strings.HasPrefix(rest, "import ") || strings.HasPrefix(rest, "export ")):
			inJS = true
			out.WriteString(term)
		default:
			out.WriteString(line)
		}
		afterBlank = wasBlank
	}
	return []byte(out.String())
}

// fenceRun is how long the run of ` or ~ the text starts with is.
func fenceRun(rest string) int {
	n := 0
	for n < len(rest) && rest[n] == rest[0] {
		n++
	}
	return n
}

// fenceOpens reports whether the text opens a code fence: a run of three
// or more ` or ~. A backtick fence's info may not hold another backtick;
// a tilde fence's may.
func fenceOpens(rest string) bool {
	if len(rest) < 3 || rest[0] != '`' && rest[0] != '~' {
		return false
	}
	n := fenceRun(rest)
	return n >= 3 && (rest[0] != '`' || !strings.ContainsRune(rest[n:], '`'))
}

// fenceCloses reports whether text is a valid closing fence.
func fenceCloses(rest string, ch byte, n int) bool {
	if len(rest) == 0 || rest[0] != ch {
		return false
	}
	run := fenceRun(rest)
	return run >= n && strings.TrimSpace(rest[run:]) == ""
}

// markdownPath resolves local destinations without fetching remote resources.
// A leading / means root, as it means the repository's on GitHub, or the
// filesystem's when there is no root.
func markdownPath(root, path, dest string) string {
	// A whole path of Windows, C:\ or C:/, which a URL would take for one
	// of scheme c. Not a share, as //host/x is a URL without its scheme.
	if len(dest) > 2 && filepath.VolumeName(dest) == dest[:2] && (dest[2] == '\\' || dest[2] == '/') {
		return filepath.Clean(dest)
	}
	u, err := url.Parse(dest)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Path == "" {
		return ""
	}
	// A URL's slash, which Windows does not take for a whole path.
	if strings.HasPrefix(u.Path, "/") {
		return filepath.Join(cmp.Or(root, "/"), filepath.FromSlash(u.Path))
	}
	return filepath.Join(filepath.Dir(path), filepath.FromSlash(u.Path))
}

// markdownRoot is the folder the links of the note at path are found
// from, as Obsidian finds them: the vault holding it, the nearest folder
// with .obsidian; or else the workspace when it holds path; or else its
// Git repository; or "". Of a remote note, only a vault in the workspace
// is looked for, at one round trip kept remoteIndexEvery.
func markdownRoot(path, workspace string) string {
	inside := false
	if rel, err := filepath.Rel(workspace, path); workspace != "" && err == nil && filepath.IsLocal(rel) {
		inside = true
	}
	if remote.Is(path) {
		if !inside {
			return ""
		}
		return markdownRemoteVault(filepath.Dir(path), workspace)
	}
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		if info, err := os.Stat(filepath.Join(dir, ".obsidian")); err == nil && info.IsDir() {
			return dir
		}
		if parent := filepath.Dir(dir); parent == dir {
			break
		}
	}
	if inside {
		return workspace
	}
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		if parent := filepath.Dir(dir); parent == dir {
			break
		}
	}
	return ""
}

// markdownVaults are the roots of the links of remote notes, by their
// folder and workspace, and when each was found.
var markdownVaults struct {
	sync.Mutex
	m map[[2]string]markdownVault
}

type markdownVault struct {
	root string
	at   time.Time
}

// markdownRemoteVault is the nearest folder from dir up to workspace, on
// a host, with .obsidian, or else workspace.
func markdownRemoteVault(dir, workspace string) string {
	key := [2]string{dir, workspace}
	markdownVaults.Lock()
	v, ok := markdownVaults.m[key]
	markdownVaults.Unlock()
	if ok && time.Since(v.at) < remoteIndexEvery {
		return v.root
	}
	var dirs, marks []string
	for d := dir; ; d = filepath.Dir(d) {
		dirs = append(dirs, d)
		marks = append(marks, filepath.Join(d, ".obsidian"))
		if d == workspace || filepath.Dir(d) == d {
			break
		}
	}
	infos, err := vfs.StatMany(marks)
	if err != nil {
		return workspace
	}
	root := workspace
	for i, m := range marks {
		if info, ok := infos[m]; ok && info.IsDir() {
			root = dirs[i]
			break
		}
	}
	markdownVaults.Lock()
	if markdownVaults.m == nil {
		markdownVaults.m = map[[2]string]markdownVault{}
	}
	markdownVaults.m[key] = markdownVault{root: root, at: time.Now()}
	markdownVaults.Unlock()
	return root
}

// markdownSkipFrontMatter is source without its front matter, and the
// lines it took. Front matter is recognized only at the start, with exact
// delimiter lines around what looks like YAML.
func markdownSkipFrontMatter(source []byte) ([]byte, int) {
	lines := strings.SplitAfter(string(source), "\n")
	if strings.TrimSuffix(strings.TrimSuffix(lines[0], "\n"), "\r") != "---" {
		return source, 0
	}
	for i := 1; i < len(lines); i++ {
		line := strings.TrimSuffix(strings.TrimSuffix(lines[i], "\n"), "\r")
		if line == "---" || line == "..." {
			if markdownFrontMatter(lines[1:i]) {
				return []byte(strings.Join(lines[i+1:], "")), i + 1
			}
			break
		}
	}
	return source, 0
}

// markdownFrontMatter reports whether lines, those between front matter's
// delimiters, look like YAML, so a document opening with a rule keeps the
// text up to its next rule.
func markdownFrontMatter(lines []string) bool {
	keys := false
	for _, line := range lines {
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || line == "-" || strings.HasPrefix(line, "- "):
			if !keys {
				return false
			}
		default:
			key, rest, ok := strings.Cut(line, ":")
			if !ok || strings.TrimSpace(key) == "" || rest != "" && rest[0] != ' ' && rest[0] != '\t' {
				return false
			}
			keys = true
		}
	}
	return keys
}

// mathTableTransformer is Goldmark's table paragraph transformer, except
// that it hides the lines of a display formula from it: a line of - alone
// inside $$ ... $$ is a delimiter row to Goldmark, which would turn the
// formula into its first line and a table of the rest. Lines after the
// closing $$ are still handed to the table transformer so a table right
// below the formula parses as usual.
type mathTableTransformer struct {
	parser.ParagraphTransformer
}

func (t mathTableTransformer) Transform(node *ast.Paragraph, reader text.Reader, pc parser.Context) {
	lines := node.Lines()
	source := reader.Source()
	if lines.Len() == 0 || !isMathFenceLine(lines.At(0), source) {
		t.ParagraphTransformer.Transform(node, reader, pc)
		return
	}
	close := -1
	for i := 1; i < lines.Len(); i++ {
		if isMathFenceLine(lines.At(i), source) {
			close = i
			break
		}
	}
	// A $$ no line closes is not a formula, and its table parses as it
	// would without math. But for a line of - alone: without math, the
	// setext heading takes it before a table can, and here that parser
	// left it to the formula, so it is no table's delimiter row either.
	if close < 0 {
		for i := 1; i < lines.Len(); i++ {
			if isDashLine(lines.At(i), source) {
				return
			}
		}
		t.ParagraphTransformer.Transform(node, reader, pc)
		return
	}
	if close+1 >= lines.Len() {
		return
	}
	tail := ast.NewParagraph()
	tail.Lines().AppendAll(lines.Sliced(close+1, lines.Len()))
	parent := node.Parent()
	parent.InsertAfter(parent, node, tail)
	t.ParagraphTransformer.Transform(tail, reader, pc)
	if tail.Parent() == nil {
		// Every line after the closing $$ became a table.
		lines.SetSliced(0, close+1)
		last := lines.At(close)
		if last.Stop > last.Start && source[last.Stop-1] == '\n' {
			last.Stop--
			lines.Set(close, last)
		}
		return
	}
	lines.SetSliced(0, close+1)
	lines.AppendAll(tail.Lines().Sliced(0, tail.Lines().Len()))
	parent.RemoveChild(parent, tail)
}

// isDashLine reports whether seg, a line of source, is of - and spaces
// alone, as a setext heading's underline or a thematic break of - is.
func isDashLine(seg text.Segment, source []byte) bool {
	s := strings.TrimSpace(string(seg.Value(source)))
	return s != "" && strings.Trim(s, "- ") == ""
}

// listDashParser is Goldmark's list parser, opening an empty item on a
// line of a single - alone under the text of an item of a list, as an
// item is started there with Enter and Tab. Goldmark, as CommonMark, lets
// no empty item end a paragraph, and takes the - for a setext heading's
// underline, which made the item's text a heading. A longer line of -, or
// one of =, is still an underline, and a - under text outside a list is.
type listDashParser struct {
	parser.BlockParser
}

func (listDashParser) Trigger() []byte { return []byte{'-'} }

func (p listDashParser) Open(parent ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	if _, ok := parent.(*ast.ListItem); !ok {
		return nil, parser.NoChildren
	}
	if last := pc.LastOpenedBlock().Node; !ast.IsParagraph(last) || last.Parent() != parent {
		return nil, parser.NoChildren
	}
	line, _ := reader.PeekLine()
	if strings.TrimSpace(string(line)) != "-" {
		return nil, parser.NoChildren
	}
	return ast.NewList('-'), parser.HasChildren
}

// mathBlockParsers are Goldmark's block parsers, but for the setext heading
// and the thematic break, which know of a display formula that stays whole:
// a line of = alone is a heading's underline, and a line of --- a rule, and
// either would end the formula it is inside of.
//
// Only those two are wrapped. A list item's marker opens with a - too, and
// wrapping the list parser would fold a list marker under an unclosed $$
// into the paragraph.
func mathBlockParsers() []util.PrioritizedValue {
	out := parser.DefaultBlockParsers()
	for i, v := range out {
		p, ok := v.Value.(parser.BlockParser)
		if !ok || !mathBlockEndsAFormula(p) {
			continue
		}
		out[i] = util.Prioritized(mathGuardParser{p}, v.Priority)
	}
	return out
}

// mathBlockEndsAFormula reports whether p opens on a line of = or -, which
// a display formula may hold alone on a line: Goldmark's setext heading, a
// - or = under its text, and its thematic break, three or more of - in a
// paragraph's stead.
//
// The two are told by what they open on: only the setext heading opens on
// a =, and the thematic break is the parser NewThematicBreakParser returns,
// which the default parsers hold too.
func mathBlockEndsAFormula(p parser.BlockParser) bool {
	return slices.Contains(p.Trigger(), '=') || p == parser.NewThematicBreakParser()
}

// markdownParser parses GitHub's Markdown: goldmark's parser with the
// parts of its GFM and footnote extensions that parse, without their HTML
// renderers, which the preview has no use for and would make Mayoi
// larger, with Obsidian's wiki links, and with its math when math is set.
// Emphasis, strikethrough and ==highlight== use the CJK-friendly flanking
// rule.
func markdownParser(math bool) parser.Parser {
	var inlines []util.PrioritizedValue
	for _, v := range parser.DefaultInlineParsers() {
		if v.Value != parser.NewEmphasisParser() {
			inlines = append(inlines, v)
		}
	}
	inlines = append(inlines,
		util.Prioritized(cjkEmphasisParser{emphasisDelimiters}, 500),
		util.Prioritized(cjkEmphasisParser{strikethroughDelimiters}, 500),
		util.Prioritized(cjkEmphasisParser{highlightDelimiters}, 500),
		util.Prioritized(extension.NewTaskCheckBoxParser(), 0),
		util.Prioritized(extension.NewLinkifyParser(), 999),
		util.Prioritized(extension.NewFootnoteParser(), 101),
		util.Prioritized(wikiLinkParser{}, 199))
	// A formula is only a formula with math on: with it off, the $$ of its
	// first line is text, and the parsers that end a paragraph there as
	// they always did. The table's transformer is there either way; only
	// the one that reads a display formula's lines is not.
	blocks := parser.DefaultBlockParsers()
	table := parser.ParagraphTransformer(extension.NewTableParagraphTransformer())
	if math {
		inlines = append(inlines, util.Prioritized(mathParser{}, 150))
		blocks = mathBlockParsers()
		table = mathTableTransformer{table}
	}
	// Before the setext heading's parser, and as it, leaving a - inside a
	// display formula to the formula.
	dash := parser.BlockParser(listDashParser{parser.NewListParser()})
	if math {
		dash = mathGuardParser{dash}
	}
	blocks = append(blocks, util.Prioritized(dash, 99))
	return parser.NewParser(
		parser.WithBlockParsers(append(
			blocks, util.Prioritized(extension.NewFootnoteBlockParser(), 999))...),
		parser.WithInlineParsers(inlines...),
		parser.WithParagraphTransformers(append(parser.DefaultParagraphTransformers(),
			util.Prioritized(table, 200))...),
		parser.WithASTTransformers(util.Prioritized(extension.NewTableASTTransformer(), 0),
			util.Prioritized(urlLinkifier{}, 100), util.Prioritized(extension.NewFootnoteASTTransformer(), 999)),
	)
}

// linkURL is goldmark's linkify pattern of a URL with its protocol.
var linkURL = regexp.MustCompile(`^(?:http|https|ftp)://[-a-zA-Z0-9@:%._\+~#=]{1,256}\.[a-z]+(?::\d+)?(?:[/#?][-a-zA-Z0-9@:%_+.~#$!?&/=\(\);,'">\^{}\[\]` + "`" + `]*)?`)

// urlLinkifier links the URLs goldmark's linkify leaves as text because
// they follow neither a space nor a delimiter, as after the ： of
// "链接：https://…", which GitHub links after anything but a letter.
type urlLinkifier struct{}

func (urlLinkifier) Transform(doc *ast.Document, reader text.Reader, pc parser.Context) {
	source := reader.Source()
	var texts []*ast.Text
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		switch n := n.(type) {
		case *ast.Link, *ast.AutoLink, *ast.Image, *ast.CodeSpan, *ast.RawHTML, *mathNode:
			return ast.WalkSkipChildren, nil
		case *ast.Text:
			if entering && !n.IsRaw() {
				texts = append(texts, n)
			}
		}
		return ast.WalkContinue, nil
	})
	for _, t := range texts {
		linkifyText(t, source)
	}
}

// linkifyText splits t into its text and the links of its URLs, first
// joining the text after it that a delimiter such as the _ of a URL split
// from it.
func linkifyText(t *ast.Text, source []byte) {
	parent := t.Parent()
	if parent == nil {
		return
	}
	for !t.SoftLineBreak() && !t.HardLineBreak() {
		next, ok := t.NextSibling().(*ast.Text)
		if !ok || next.IsRaw() || next.Segment.Start != t.Segment.Stop {
			break
		}
		t.Segment = t.Segment.WithStop(next.Segment.Stop)
		t.SetSoftLineBreak(next.SoftLineBreak())
		t.SetHardLineBreak(next.HardLineBreak())
		parent.RemoveChild(parent, next)
	}
	for {
		seg := t.Segment
		b := seg.Value(source)
		at, end := -1, 0
		for i := range b {
			if b[i] != 'h' && b[i] != 'f' {
				continue
			}
			if p := seg.Start + i; p > 0 && (source[p-1] >= 'a' && source[p-1] <= 'z' || source[p-1] >= 'A' && source[p-1] <= 'Z') {
				continue
			}
			if m := linkURL.Find(b[i:]); m != nil {
				at, end = i, i+linkEnd(m)
				break
			}
		}
		if at < 0 {
			if seg.Len() == 0 && !t.SoftLineBreak() && !t.HardLineBreak() {
				parent.RemoveChild(parent, t)
			}
			return
		}
		if at > 0 {
			parent.InsertBefore(parent, t, ast.NewTextSegment(seg.WithStop(seg.Start+at)))
		}
		url := ast.NewTextSegment(text.NewSegment(seg.Start+at, seg.Start+end))
		parent.InsertBefore(parent, t, ast.NewAutoLink(ast.AutoLinkURL, url))
		t.Segment = seg.WithStart(seg.Start + end)
	}
}

// linkEnd is where the URL of m ends without the punctuation that ends
// its sentence, a ) it did not open, or an entity such as &amp;, as
// goldmark's linkify ends it.
func linkEnd(m []byte) int {
	end := len(m)
	for end > 0 {
		switch c := m[end-1]; {
		case strings.IndexByte("?!.,:*_~", c) >= 0:
			end--
			continue
		case c == ')' && bytes.Count(m[:end], []byte(")")) > bytes.Count(m[:end], []byte("(")):
			end--
			continue
		case c == ';':
			if i := bytes.LastIndexByte(m[:end-1], '&'); i >= 0 && isAlnum(m[i+1:end-1]) {
				end = i
				continue
			}
		}
		return end
	}
	return end
}

func isAlnum(b []byte) bool {
	for _, c := range b {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return len(b) > 0
}

// parseMarkdown converts the AST once, away from the UI thread.
// A parse that current reports superseded keeps the images it skipped cached.
func parseMarkdown(source []byte, path, root string, current func() bool, caches ...*markdownCache) []markdownBlock {
	c := &markdownCache{}
	if len(caches) > 0 && caches[0] != nil {
		c = caches[0]
	}
	if c.images == nil {
		c.images = map[markdownImageKey]markdownInline{}
	}
	if c.code == nil {
		c.code = map[[2]string][]markdownInline{}
	}
	cache := c.images
	used := map[markdownImageKey]bool{}
	if c.used != nil {
		used = c.used // a note embedded's, which its text's parse keeps
	}
	usedCode := map[[2]string]bool{}
	usedDiagrams := map[string]bool{}
	usedFormulas := map[mathKey]bool{}
	defer func() {
		if c.keep || current != nil && !current() {
			return
		}
		for k := range cache {
			if !used[k] {
				delete(cache, k)
			}
		}
		for k := range c.code {
			if !usedCode[k] {
				delete(c.code, k)
			}
		}
		for k := range c.diagrams {
			if !usedDiagrams[k] {
				delete(c.diagrams, k)
			}
		}
		for k := range c.formulas {
			if !usedFormulas[k] {
				delete(c.formulas, k)
			}
		}
	}()
	// formula draws a formula, as the last parse did if it had it.
	formula := func(tex string, display bool) *mathFormula {
		key := mathKey{tex, display}
		usedFormulas[key] = true
		f, ok := c.formulas[key]
		if !ok {
			f = renderMath(tex, display)
			if c.formulas == nil {
				c.formulas = map[mathKey]*mathFormula{}
			}
			c.formulas[key] = f
		}
		return f
	}
	// diagram draws a block of Mermaid, as the last parse did if it had it.
	diagram := func(text string) *mermaidDiagram {
		usedDiagrams[text] = true
		d, ok := c.diagrams[text]
		if !ok {
			d = renderMermaid(text, *c.mermaid)
			if c.diagrams == nil {
				c.diagrams = map[string]*mermaidDiagram{}
			}
			c.diagrams[text] = d
		}
		return d
	}
	// code highlights a block of code, as the last parse did if it had it.
	code := func(text, language string) []markdownInline {
		key := [2]string{language, text}
		usedCode[key] = true
		runs, ok := c.code[key]
		if !ok {
			runs = markdownCode(text, language)
			runs = runs[:len(runs):len(runs)]
			c.code[key] = runs
		}
		return runs
	}
	source, skip := markdownSkipFrontMatter(source)
	source = markdownStripComments(source)
	// An .mdx file's top-level import and export statements blank out:
	// they are code, not text the preview shows.
	if strings.EqualFold(filepath.Ext(path), ".mdx") {
		source = markdownMdx(source)
	}
	tree := markdownParser(c.math).Parse(text.NewReader(source))
	// starts are where the lines of source start, for the line of a block.
	starts := []int{0}
	for i, ch := range source {
		if ch == '\n' {
			starts = append(starts, i+1)
		}
	}
	lineOf := func(n ast.Node) int {
		at := markdownStart(n)
		if at < 0 {
			return -1
		}
		i, _ := slices.BinarySearch(starts, at+1)
		return skip + i - 1
	}
	var blocks []markdownBlock
	// picture is a run of style of the picture at dest, its bitmap if it
	// is a file or a picture of the web fetched, else its alt text.
	picture := func(s markdownInline, alt, dest string) markdownInline {
		s.text, s.image = alt, dest
		if current == nil || current() {
			image := markdownPicture(c, used, path, root, dest)
			s.bitmap, s.w, s.h = image.bitmap, image.w, image.h
		}
		if s.text == "" {
			s.text = filepath.Base(s.image)
			if s.text == "." || s.text == "" {
				s.text = "image"
			}
		}
		s.raw = s.bitmap == nil
		return s
	}
	// htmlImage is the picture of an <img>, as wide and high as it says.
	htmlImage := func(t markdownTag, style markdownInline) markdownInline {
		s := picture(style, t.attrs["alt"], t.attrs["src"])
		if s.bitmap == nil {
			return s
		}
		w, werr := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(t.attrs["width"]), "px"), 32)
		h, herr := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(t.attrs["height"]), "px"), 32)
		switch ok := werr == nil && w > 0; {
		case ok && herr == nil && h > 0:
			s.w, s.h = float32(w), float32(h)
		case ok:
			s.w, s.h = float32(w), s.h*float32(w)/s.w
		case herr == nil && h > 0:
			s.w, s.h = s.w*float32(h)/s.h, float32(h)
		}
		return s
	}
	// anchors are those of the block being walked, which emit gives it.
	var anchors []string
	var inline func(ast.Node, markdownInline) []markdownInline
	inline = func(n ast.Node, style markdownInline) []markdownInline {
		var out []markdownInline
		// cur is the style of the text, as the tags of HTML before it
		// left it, which open keeps the styles before of.
		cur := style
		var open []markdownOpen
		for ch := n.FirstChild(); ch != nil; ch = ch.NextSibling() {
			s := cur
			switch x := ch.(type) {
			case *ast.Text:
				start, stop := x.Segment.Start, x.Segment.Stop
				if x.NextSibling() == nil && n.Type() == ast.TypeBlock {
					// The id of a block, ^id, at its end, which only links to
					// it, as Obsidian hides it.
					if id := markdownBlockIDIn(source, start, stop); id >= 0 {
						stop = len(bytes.TrimRight(source[:id], " \t"))
						if stop <= start {
							continue
						}
					}
				}
				unescape := func(t []byte) string {
					if !x.IsRaw() && bytes.ContainsAny(t, "\\&") {
						return html.UnescapeString(string(util.UnescapePunctuations(t)))
					}
					return string(t)
				}
				brk := ""
				if x.HardLineBreak() {
					brk = "\n"
				} else if x.SoftLineBreak() {
					brk = " "
				}
				if tags := markdownTagsIn(source, start, stop); len(tags) > 0 && s.link == "" && !s.code && !x.IsRaw() {
					// Its #tags are pills, as Live Preview shows them.
					at := start
					for _, t := range tags {
						if t[0] > at {
							r := s
							r.text = unescape(source[at:t[0]])
							out = append(out, r)
						}
						r := s
						r.text, r.tag = string(source[t[0]:t[1]]), true
						out = append(out, r)
						at = t[1]
					}
					s.text = unescape(source[at:stop]) + brk
					if s.text == "" {
						continue
					}
					break
				}
				s.text = unescape(source[start:stop]) + brk
			case *ast.String:
				s.text = string(x.Value)
			case *ast.Emphasis:
				if x.Level == 2 {
					s.bold = true
				} else {
					s.italic = true
				}
				out = append(out, inline(ch, s)...)
				continue
			case *east.Strikethrough:
				s.strike = true
				out = append(out, inline(ch, s)...)
				continue
			case *markNode:
				s.mark = true
				out = append(out, inline(ch, s)...)
				continue
			case *ast.CodeSpan:
				s.code = true
				out = append(out, inline(ch, s)...)
				continue
			case *ast.Link:
				s.link = string(x.Destination)
				out = append(out, inline(ch, s)...)
				continue
			case *ast.AutoLink:
				s.text, s.link = string(x.Label(source)), string(x.URL(source))
			case *ast.Image:
				//lint:ignore SA1019 the alt text, which is the text of its children
				s = picture(s, string(x.Text(source)), string(x.Destination))
			case *ast.RawHTML:
				// A tag of HTML styles the text up to its end tag, as
				// <a href> does, or is a picture or a break.
				for _, t := range markdownTags(string(x.Segments.Value(source))) {
					r := cur
					switch {
					case t.name == "":
						r.text = t.text
					case t.name == "br" && !t.end:
						r.text = "\n"
					case t.name == "img" && !t.end:
						r = htmlImage(t, cur)
					default:
						markdownStyleTag(t, &cur, &open)
						continue
					}
					out = append(out, r)
				}
				continue
			case *wikiLinkNode:
				s.text = x.text()
				file := ""
				if x.target != "" && (current == nil || current()) {
					file = c.wikiLinkFile(root, path, x.target)
				}
				switch {
				case x.target == "":
					s.link = wikiLinkDest(path, "", x.heading)
				case file == "":
					// A note not found is its text, faint as a link, as Live
					// Preview shows it.
					s.missing = root != "" && (current == nil || current())
				case x.embed && isImage(file):
					// ![[picture|300]] is 300 wide, and |300x200 that high.
					t := markdownTag{name: "img", attrs: map[string]string{"src": wikiLinkDest(path, file, "")}}
					w, h, _ := strings.Cut(x.label, "x")
					_, werr := strconv.Atoi(w)
					_, herr := strconv.Atoi(h)
					if werr == nil && (h == "" || herr == nil) {
						t.attrs["width"], t.attrs["height"] = w, h
					} else {
						t.attrs["alt"] = x.label
					}
					s = htmlImage(t, cur)
				default:
					s.link = wikiLinkDest(path, file, x.heading)
				}
			case *mathNode:
				fence := "$"
				if x.display {
					fence = "$$"
				}
				s.text = fence + x.tex + fence
				if current == nil || current() {
					s.math = formula(x.tex, x.display)
				}
			case *east.FootnoteLink:
				// A reference to a footnote is its number raised, as
				// GitHub's <sup>, linking to it and linked back to.
				n := strconv.Itoa(x.Index)
				s.text, s.link = markdownSuperscript(n), "#user-content-fn-"+n
				anchors = append(anchors, markdownFootnoteRef(x.Index, x.RefIndex))
			case *east.FootnoteBacklink:
				s.text, s.link = " ↩", "#"+markdownFootnoteRef(x.Index, x.RefIndex)
				if x.RefIndex > 0 {
					s.text += markdownSuperscript(strconv.Itoa(x.RefIndex + 1))
				}
			case *east.TaskCheckBox:
				s.text = "☐ "
				if x.IsChecked {
					s.text = "☑ "
				}
			default:
				out = append(out, inline(ch, s)...)
				continue
			}
			out = append(out, s)
		}
		return out
	}
	// alert and alertAt are those of the alert being walked; strip is the
	// length of its marker, which its first paragraph drops, or less that
	// for one with a title of its own, whose first line goes with it.
	alert, alertAt, strip := alertNone, 0, 0
	// folds are the keys of the callouts that fold that the blocks being
	// walked are in.
	var folds []string
	slugs := map[string]int{}
	// anchor gives a heading its slug, numbered after the first of a text.
	anchor := func(b *markdownBlock) {
		b.slug = markdownSlug(markdownRunsText(b.runs))
		if k := slugs[b.slug]; k > 0 {
			slugs[b.slug] = k + 1
			b.slug += "-" + strconv.Itoa(k)
		} else {
			slugs[b.slug] = 1
		}
	}
	// markup is the HTML open, as <div align="center">, which may end in a
	// later block of HTML, the Markdown between them in it.
	markup := &markdownHTML{folds: &folds, anchor: anchor, image: htmlImage, code: func(text string) []markdownInline { return code(text, "") }}
	// emit adds a block, its decoded images on rows of their own, so that
	// paragraphs retain native text wrapping, those next to each other on
	// one, as a row of badges.
	emit := func(b markdownBlock) {
		if markup.take(&b) {
			return
		}
		b.anchors, anchors = anchors, nil
		if b.kind == markdownParagraph || b.kind == markdownHeading {
			b.runs = markdownMerge(b.runs)
			if !markdownHasText(b.runs) && !slices.ContainsFunc(b.runs, func(r markdownInline) bool { return r.bitmap != nil }) {
				return
			}
		}
		if (b.kind == markdownParagraph || b.kind == markdownHeading) && slices.ContainsFunc(b.runs, func(r markdownInline) bool { return r.bitmap != nil }) {
			runs := b.runs
			b.runs = nil
			row := -1
			for _, r := range runs {
				if r.bitmap == nil {
					b.runs = append(b.runs, r)
					continue
				}
				if markdownHasText(b.runs) {
					b.runs = markdownTrimRuns(b.runs, 0)
					blocks = append(blocks, b)
					row = -1
					if b.marker != "" {
						b.offset += b.markerWidth + 0.5
					}
					b.markerWidth = 0
					b.marker = ""
				} else if strings.Contains(markdownRunsText(b.runs), "\n") {
					row = -1
				}
				b.runs = nil
				if row >= 0 {
					blocks[row].runs = append(blocks[row].runs, r)
					continue
				}
				ib := b
				ib.kind = markdownImageBlock
				ib.runs = []markdownInline{r}
				blocks = append(blocks, ib)
				row = len(blocks) - 1
				if b.marker != "" {
					b.offset += b.markerWidth + 0.5
				}
				b.markerWidth = 0
				b.marker = ""
			}
			if !markdownHasText(b.runs) {
				return
			}
			b.runs = markdownTrimRuns(b.runs, 0)
		}
		blocks = append(blocks, b)
	}
	markup.emit = emit
	markup.rows = func(rows []markdownBlock) {
		first := len(blocks)
		rows[0].anchors, anchors = anchors, nil
		for i := range rows {
			rows[i].table = first
		}
		rows[len(rows)-1].last = true
		blocks = append(blocks, rows...)
	}
	// embedded shows the note that paragraph n, a block b of the text
	// itself, embeds alone, ![[note]], in its place, and reports whether
	// it did.
	embedded := func(n ast.Node, b markdownBlock) bool {
		if c.embeds >= markdownEmbedDepth || current != nil && !current() {
			return false
		}
		l, ok := markdownEmbedOf(n, source)
		if !ok {
			return false
		}
		file := markdownEmbedFile(c, root, path, l)
		if file == "" {
			return false
		}
		text, ok := markdownEmbedText(file, l.heading)
		if !ok {
			return false
		}
		// Its pictures and code are kept for the text's parse, which
		// lets go of what it drew no longer.
		keep, was := c.keep, c.used
		c.embeds++
		c.keep, c.used = true, used
		inner := parseMarkdown(text, file, root, current, c)
		c.embeds--
		c.keep, c.used = keep, was
		// In a list or a quote, it stands where the paragraph would: its
		// title after the item's marker, the rest under the item's text,
		// within the quote's bars.
		title := b
		title.kind, title.embed, title.embedAt, title.file, title.heading = markdownEmbedTitle, 1, b.quote, file, l.heading
		title.title, title.runs, title.tight = markdownEmbedName(file, l.heading), nil, false
		blocks = append(blocks, title)
		anchors = nil
		base := len(blocks)
		offset := b.offset
		if b.marker != "" {
			offset += b.markerWidth + 0.5
		}
		for _, ib := range inner {
			ib.embed++
			ib.line, ib.slug, ib.anchors = b.line, "", nil
			ib.indent, ib.offset, ib.embedAt = ib.indent+b.indent, ib.offset+offset, ib.embedAt+b.quote
			ib.quote += b.quote
			if ib.alert != alertNone {
				ib.alertAt += b.quote
			} else {
				ib.alert, ib.alertAt = b.alert, b.alertAt
			}
			if len(b.folds) > 0 {
				ib.folds = append(slices.Clip(b.folds), ib.folds...)
			}
			if ib.kind == markdownTable || ib.kind == markdownTableHeader {
				ib.table += base
			}
			blocks = append(blocks, ib)
		}
		return true
	}
	// footnote is whether the blocks being walked are of a footnote.
	footnote := false
	var walk func(ast.Node, int, int, string, bool, float32, float32)
	walk = func(n ast.Node, indent, quote int, marker string, tight bool, offset, markerWidth float32) {
		base := markdownBlock{indent: indent, quote: quote, marker: marker, tight: tight, offset: offset, markerWidth: markerWidth, alert: alert, alertAt: alertAt, footnote: footnote, folds: folds}
		if _, doc := n.(*ast.Document); !doc {
			base.line = lineOf(n)
		}
		b := markup.adjust(base)
		switch x := n.(type) {
		case *ast.Heading:
			b.kind, b.level = markdownHeading, x.Level
			b.runs = inline(n, markdownInline{bold: true})
			anchor(&b)
		case *ast.Paragraph, *ast.TextBlock:
			b.kind = markdownParagraph
			if embedded(n, b) {
				return
			}
			if strip < 0 {
				// An alert's title, its first line, is its title's row, after
				// its marker, as it reads.
				if t := len(blocks) - 1; t >= 0 && blocks[t].kind == markdownAlertTitle {
					head := ast.NewParagraph()
					markdownDropFirstLine(n, head)
					title := markdownTrimRuns(inline(head, markdownInline{}), -strip)
					if text := strings.TrimSpace(markdownRunsText(title)); text != "" {
						blocks[t].title = text
					}
				}
				strip = 0
			}
			b.runs = inline(n, markdownInline{})
			if strip > 0 {
				b.runs = markdownTrimRuns(b.runs, strip)
				strip = 0
			}
			if _, task := n.FirstChild().(*east.TaskCheckBox); task && marker != "" {
				b.marker = strings.TrimSpace(b.runs[0].text)
				b.runs = b.runs[1:]
			}
			// A formula between $$ and $$ alone in its paragraph is in a
			// block of its own.
			if x, ok := n.FirstChild().(*mathNode); ok && x.display && n.ChildCount() == 1 {
				b.kind, b.formula = markdownMathBlock, b.runs[0].math
				b.runs = []markdownInline{{text: x.tex, code: true}}
			}

		case *ast.ThematicBreak:
			b.kind = markdownRule
		case *ast.FencedCodeBlock:
			b.kind, b.language = markdownCodeBlock, string(x.Language(source))
			text := string(x.Lines().Value(source))
			b.runs = code(text, b.language)
			if c.mermaid != nil && strings.EqualFold(b.language, "mermaid") && (current == nil || current()) {
				b.diagram = diagram(text)
			}
			if c.math && strings.EqualFold(b.language, "math") {
				b.kind, b.runs = markdownMathBlock, []markdownInline{{text: strings.TrimSpace(text), code: true}}
				if current == nil || current() {
					b.formula = formula(strings.TrimSpace(text), true)
				}
			}
		case *ast.CodeBlock:
			b.kind = markdownCodeBlock
			b.runs = code(string(x.Lines().Value(source)), "")
		case *ast.HTMLBlock:
			raw := string(x.Lines().Value(source))
			if x.HasClosure() {
				raw += string(x.ClosureLine.Value(source))
			}
			markup.block(raw, base)
			return
		case *ast.Blockquote:
			outer, outerAt, outerFolds := alert, alertAt, folds
			if k, title, n := markdownAlertOf(x, source); k != alertNone {
				alert, alertAt, strip = k, quote+1, n
				if title != "" {
					// Its first line goes, whatever its marks: -n.
					strip = -n
				}
				line := markdownAlertLine(x, source)
				word, _ := markdownAlertType(line)
				t := markdownBlock{kind: markdownAlertTitle, indent: indent, quote: quote + 1, marker: marker, tight: tight,
					offset: offset, markerWidth: markerWidth, alert: k, alertAt: quote + 1, title: title, word: word, line: b.line,
					fold: markdownAlertFold(line), folds: folds}
				if t.fold != 0 {
					t.foldKey = line
					folds = append(slices.Clip(folds), line)
				}
				blocks = append(blocks, t)
				if marker != "" {
					offset += markerWidth + 0.5
					markerWidth = 0
				}
				marker = ""
			}
			for ch := n.FirstChild(); ch != nil; ch = ch.NextSibling() {
				walk(ch, indent, quote+1, marker, tight, offset, markerWidth)
				if marker != "" {
					offset += markerWidth + 0.5
					markerWidth = 0
				}
				marker = ""
			}
			alert, alertAt, strip, folds = outer, outerAt, 0, outerFolds
			return
		case *ast.List:
			i := x.Start
			width := float32(1.5)
			if x.IsOrdered() {
				width = max(width, float32(len(strconv.Itoa(x.Start+x.ChildCount()-1))+1)*0.65)
			}
			if marker != "" {
				offset += markerWidth + 0.5
			}
			for ch := n.FirstChild(); ch != nil; ch = ch.NextSibling() {
				m := "•"
				if x.IsOrdered() {
					m = strconv.Itoa(i) + "."
					i++
				}
				walk(ch, indent+1, quote, m, x.IsTight, offset, width)
			}
			return
		case *east.FootnoteList:
			footnote = true
			defer func() { footnote = false }()
			// The footnotes are a numbered list at the end, below a rule,
			// as on GitHub.
			blocks = append(blocks, markdownBlock{kind: markdownRule, indent: indent, quote: quote, line: b.line})
			width := max(1.5, float32(len(strconv.Itoa(x.Count))+1)*0.65)
			for ch := n.FirstChild(); ch != nil; ch = ch.NextSibling() {
				fn := ch.(*east.Footnote)
				anchors = append(anchors, "user-content-fn-"+strconv.Itoa(fn.Index))
				walk(ch, indent+1, quote, strconv.Itoa(fn.Index)+".", true, offset, width)
			}
			return
		case *east.Table:
			first, body := len(blocks), 0
			for row := n.FirstChild(); row != nil; row = row.NextSibling() {
				rb := b
				rb.kind = markdownTable
				rb.aligns = x.Alignments
				rb.line = lineOf(row)
				_, head := row.(*east.TableHeader)
				if head {
					rb.kind = markdownTableHeader
				} else {
					body++
					rb.row = body
				}
				for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
					rb.cells = append(rb.cells, markdownMerge(inline(cell, markdownInline{bold: head})))
				}
				rb.anchors, anchors = anchors, nil
				blocks = append(blocks, rb)
			}
			for i := first; i < len(blocks); i++ {
				blocks[i].table = first
			}
			blocks[len(blocks)-1].last = true
			return
		default:
			for ch := n.FirstChild(); ch != nil; ch = ch.NextSibling() {
				walk(ch, indent, quote, marker, tight, offset, markerWidth)
				if marker != "" {
					offset += markerWidth + 0.5
					markerWidth = 0
				}
				marker = ""
			}
			return
		}
		emit(b)
	}
	walk(tree, 0, 0, "", false, 0, 0)
	markup.finish(markdownBlock{folds: folds, line: max(skip, len(starts)-1+skip)})
	// A block without a place in the text, as a rule, is where the one
	// before it is, so that the lines only go down.
	line := skip
	for i := range blocks {
		line = max(line, blocks[i].line)
		blocks[i].line = line
	}
	return blocks
}

// markdownPicture is the picture at dest of the document at path: a file
// decoded, as the cache has it from the parse before when it is the same,
// or a picture of the web fetched, which arrives later. used marks the
// files it took, for the parse to keep in the cache. Its bitmap is nil
// for none.
func markdownPicture(c *markdownCache, used map[markdownImageKey]bool, path, root, dest string) markdownInline {
	if local := markdownPath(root, path, dest); local != "" {
		info, err := vfs.Stat(local)
		if err != nil || !info.Mode().IsRegular() {
			return markdownInline{}
		}
		key := markdownImageKey{local, info.ModTime(), info.Size()}
		used[key] = true
		image, ok := c.images[key]
		if !ok {
			if data, err := readImage(local); err == nil {
				image = markdownDecode(data, strings.EqualFold(filepath.Ext(local), ".svg"))
			}
			c.images[key] = image
		}
		return image
	}
	if u, err := url.Parse(dest); err == nil && (u.Scheme == "http" || u.Scheme == "https") && (c.allow == nil || c.allow(dest)) {
		if image, ok := markdownFetch(dest, c.arrived); ok {
			return image
		}
	}
	return markdownInline{}
}

// markdownSuperscript is the digits of n raised, as ¹².
func markdownSuperscript(n string) string {
	return strings.Map(func(r rune) rune { return []rune("⁰¹²³⁴⁵⁶⁷⁸⁹")[r-'0'] }, n)
}

// markdownFootnoteRef is the anchor of a reference to footnote index,
// the ref-th to it from 0, as GitHub names it.
func markdownFootnoteRef(index, ref int) string {
	a := "user-content-fnref-" + strconv.Itoa(index)
	if ref > 0 {
		a += "-" + strconv.Itoa(ref+1)
	}
	return a
}

// markdownStart is the offset in the source where a node starts, the
// line of a fence for a block of code, or -1 for a node without text.
func markdownStart(n ast.Node) int {
	if f, ok := n.(*ast.FencedCodeBlock); ok && f.Info != nil {
		return f.Info.Segment.Start
	}
	if n.Type() == ast.TypeBlock {
		if l := n.Lines(); l != nil && l.Len() > 0 {
			at := l.At(0).Start
			if _, ok := n.(*ast.FencedCodeBlock); ok {
				// The fence is the line above, as the block has no info.
				at = max(0, at-1)
			}
			return at
		}
	}
	if t, ok := n.(*ast.Text); ok {
		return t.Segment.Start
	}
	for ch := n.FirstChild(); ch != nil; ch = ch.NextSibling() {
		if at := markdownStart(ch); at >= 0 {
			return at
		}
	}
	return -1
}

// markdownAlertOf returns the kind of the alert a quote is, by the marker
// its first line opens with, as [!NOTE], the title after it, as Obsidian's
// callouts have, and the marker's length in runes. A - or + after the
// marker, which folds an Obsidian callout, is part of it.
func markdownAlertOf(q *ast.Blockquote, source []byte) (markdownAlert, string, int) {
	line := markdownAlertLine(q, source)
	k, n := markdownAlertMarker(line)
	if k == alertNone {
		return alertNone, "", 0
	}
	return k, strings.TrimSpace(line[n:]), utf8.RuneCountInString(line[:n])
}

// markdownAlertLine is the first line of a quote's text, trimmed, which
// opens an alert with its marker.
func markdownAlertLine(q *ast.Blockquote, source []byte) string {
	p, ok := q.FirstChild().(*ast.Paragraph)
	if !ok || p.Lines().Len() == 0 {
		return ""
	}
	seg := p.Lines().At(0)
	return strings.TrimSpace(string(seg.Value(source)))
}

// markdownDropFirstLine moves the inline nodes of a paragraph's first
// line from it to head.
func markdownDropFirstLine(p, head ast.Node) {
	if p.Lines().Len() == 0 {
		return
	}
	end := p.Lines().At(0).Stop
	for ch := p.FirstChild(); ch != nil; {
		next := ch.NextSibling()
		if at := markdownNodeStart(ch); at >= end {
			return
		}
		p.RemoveChild(p, ch)
		head.AppendChild(head, ch)
		ch = next
	}
}

// markdownNodeStart is where an inline node's text starts, -1 for unknown.
func markdownNodeStart(n ast.Node) int {
	switch x := n.(type) {
	case *ast.Text:
		return x.Segment.Start
	case *wikiLinkNode:
		return x.start
	case *mathNode:
		return x.start
	}
	for ch := n.FirstChild(); ch != nil; ch = ch.NextSibling() {
		if at := markdownNodeStart(ch); at >= 0 {
			return at
		}
	}
	return -1
}

// markdownAlertMarker is the kind of the alert whose marker line opens
// with, and the marker's length in bytes, with the - or + that folds it.
func markdownAlertMarker(line string) (markdownAlert, int) {
	word, n := markdownAlertType(line)
	if word == "" {
		return alertNone, 0
	}
	k, ok := markdownAlerts[strings.ToUpper(word)]
	if !ok {
		k = alertNote
	}
	return k, n
}

// markdownAlertType is the type a callout's marker line opens with, as
// typed, "faq" of [!faq]-, and the marker's length in bytes, with the -
// or + that folds it; "" for none.
func markdownAlertType(line string) (string, int) {
	if !strings.HasPrefix(line, "[!") {
		return "", 0
	}
	i := strings.IndexByte(line, ']')
	if i < 3 {
		return "", 0
	}
	word := line[2:i]
	for _, r := range word {
		if r != '-' && r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return "", 0
		}
	}
	n := i + 1
	if n < len(line) && (line[n] == '-' || line[n] == '+') {
		n++
	}
	if n < len(line) && line[n] != ' ' && line[n] != '\t' {
		return "", 0
	}
	return word, n
}

// markdownAlertFold is how a callout whose marker line is line folds: '-'
// folded until opened, '+' open until folded, 0 for one that does not.
func markdownAlertFold(line string) byte {
	if _, n := markdownAlertType(line); n > 0 && (line[n-1] == '-' || line[n-1] == '+') {
		return line[n-1]
	}
	return 0
}

// markdownTrimRuns drops the first n runes of the text of runs, and the
// break after them.
func markdownTrimRuns(runs []markdownInline, n int) []markdownInline {
	for len(runs) > 0 && n > 0 {
		rs := []rune(runs[0].text)
		if len(rs) > n {
			runs[0].text = string(rs[n:])
			break
		}
		n -= len(rs)
		runs = runs[1:]
	}
	for len(runs) > 0 {
		runs[0].text = strings.TrimLeft(runs[0].text, " \t\n")
		if runs[0].text != "" || runs[0].bitmap != nil {
			break
		}
		runs = runs[1:]
	}
	return runs
}

// markdownSlug is the anchor GitHub gives a heading: its text in lower
// case, without punctuation, its spaces hyphens.
func markdownSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case r == ' ':
			b.WriteByte('-')
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// markdownColumns are the widths of the columns of the table rows are
// of, in DIPs, as wide as the widest text of each, which measure gives,
// within bounds that keep a short column readable and a long one from
// taking all the room, and with the cells' padding.
func markdownColumns(rows []markdownBlock, size float32, measure func(r markdownInline, head bool) float32) []float32 {
	var cols []float32
	for _, row := range rows {
		for i, cell := range row.cells {
			// w is the widest of its lines, line the one measured.
			w, line := float32(0), float32(0)
			for _, r := range cell {
				if r.bitmap != nil {
					line += min(r.w, size*12)
					continue
				}
				if r.math != nil && r.math.err == "" {
					line += r.math.w * size
					continue
				}
				// A break of a cell of HTML starts a line.
				for k, text := range strings.Split(r.text, "\n") {
					if k > 0 {
						w, line = max(w, line), 0
					}
					r.text = text
					line += measure(r, row.kind == markdownTableHeader)
				}
				if liveExternal(r.link) && r.image == "" {
					line += size * 0.9
				}
			}
			w = max(w, line)
			if i >= len(cols) {
				cols = append(cols, 0)
			}
			cols[i] = max(cols[i], w)
		}
	}
	for i, w := range cols {
		cols[i] = clamp(w, size*2, size*24) + size*1.5 + 2
	}
	return cols
}

// markdownMerge joins the runs of a style that follow each other, as
// goldmark ends a run at each line and at much punctuation, into fewer
// runs for the preview to lay out.
func markdownMerge(runs []markdownInline) []markdownInline {
	out := runs[:0]
	for _, r := range runs {
		markdownScript(&r)
		if n := len(out); n > 0 {
			l := &out[n-1]
			if r.bitmap == nil && l.bitmap == nil && r.math == nil && l.math == nil && r.image == "" && l.image == "" && r.link == l.link && r.kind == l.kind &&
				r.bold == l.bold && r.italic == l.italic && r.strike == l.strike && r.mark == l.mark && r.code == l.code && r.raw == l.raw && r.tag == l.tag && r.missing == l.missing &&
				r.underline == l.underline && r.small == l.small && r.script == l.script {
				l.text += r.text
				continue
			}
		}
		out = append(out, r)
	}
	return out
}

// markdownWords counts the words of the text outside its code, a Chinese
// or Japanese character a word, and the minutes it takes to read them, at
// 230 words a minute, or 500 of those characters.
func markdownWords(blocks []markdownBlock) (words, minutes int) {
	latin, wide := 0, 0
	count := func(runs []markdownInline) {
		for _, r := range runs {
			if r.code || r.raw || r.math != nil {
				continue
			}
			in := false
			for _, ch := range r.text {
				switch {
				case unicode.In(ch, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
					wide++
					in = false
				case unicode.IsLetter(ch) || unicode.IsDigit(ch) || ch == '\'' || ch == '’':
					if !in {
						latin++
					}
					in = true
				default:
					in = false
				}
			}
		}
	}
	for _, b := range blocks {
		if b.kind == markdownCodeBlock || b.kind == markdownMathBlock || b.embed > 0 {
			continue
		}
		count(b.runs)
		for _, cell := range b.cells {
			count(cell)
		}
	}
	words = latin + wide
	if words > 0 {
		minutes = max(1, int(math.Round(float64(latin)/230+float64(wide)/500)))
	}
	return words, minutes
}

// markdownRunsText is the text of runs.
func markdownRunsText(runs []markdownInline) string {
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(r.text)
	}
	return b.String()
}

// Soft breaks between standalone images must not become empty paragraph rows.
func markdownHasText(runs []markdownInline) bool {
	for _, r := range runs {
		if strings.TrimSpace(r.text) != "" {
			return true
		}
	}
	return false
}

func markdownCode(code, language string) []markdownInline {
	var out []markdownInline
	var lines []highlight.Line
	if language != "" {
		lexer := lexers.Get(language)
		if lexer != nil {
			lexer = chroma.Coalesce(lexer)
		}
		lines = highlight.Lex(lexer, strings.TrimSuffix(code, "\n"))
	} else {
		return []markdownInline{{text: strings.TrimSuffix(code, "\n"), code: true}}
	}
	for i, line := range lines {
		rs := []rune(line.Text)
		at := 0
		for _, tok := range line.Tokens {
			if tok.Start > at {
				out = append(out, markdownInline{text: string(rs[at:tok.Start]), code: true})
			}
			out = append(out, markdownInline{text: string(rs[tok.Start:tok.End]), code: true, kind: tok.Kind})
			at = tok.End
		}
		tail := string(rs[at:])
		if i < len(lines)-1 {
			tail += "\n"
		}
		out = append(out, markdownInline{text: tail, code: true})
	}
	return out
}

// followMarkdown debounces edits and drops results superseded or closed while parsing.
func (a *app) followMarkdown(v *viewer) {
	d, m := v.doc, v.markdown
	ver := d.buf.Version()
	var want *mermaidStyle
	if a.prefs().PreviewMermaid {
		st := a.mermaidStyle()
		want = &st
	}
	// The diagrams are drawn anew in another theme, or not drawn.
	same := want == nil && m.mermaid == nil || want != nil && m.mermaid != nil && *want == *m.mermaid
	same = same && m.math == a.prefs().PreviewMath
	// Idle keeps the loaded version; debouncing keeps its timer; running keeps one
	// worker; running+dirty advances the generation and schedules after that worker.
	if (m.pending || v.loaded && v.version == ver && !m.refetch) && m.observed == ver && m.path == d.path && same {
		return
	}
	if m.cache.arrived == nil {
		m.cache.arrived = func() { a.post(func() { m.refetch = true }) }
	}
	first := m.generation.Load() == 0
	generation := m.generation.Add(1)
	m.observed, m.path, m.mermaid, m.math = ver, d.path, want, a.prefs().PreviewMath
	m.pending = true
	if v.wait != nil {
		v.wait.Stop()
		v.wait = nil
	}
	if m.running {
		return
	}
	loading := v.loading
	start := func() {
		if m.generation.Load() != generation || v.loading != loading || !slices.Contains(a.docs, d) {
			return
		}
		v.wait = nil
		m.running, m.refetch = true, false
		source, path, workspace := []byte(d.buf.String()), d.path, a.folder()
		// Give the worker its own cache snapshot; publish it on the UI thread.
		math := m.math
		cache := &markdownCache{images: maps.Clone(m.cache.images), code: maps.Clone(m.cache.code), arrived: m.cache.arrived, mermaid: want,
			math: math, formulas: maps.Clone(m.cache.formulas)}
		if want != nil && m.cache.mermaid != nil && *want == *m.cache.mermaid {
			cache.diagrams = maps.Clone(m.cache.diagrams)
		}
		bg.Go(func() {
			defer recoverCrash()
			root := markdownRoot(path, workspace)
			blocks := parseMarkdown(source, path, root, func() bool { return m.generation.Load() == generation }, cache)
			slugs := map[string]int{}
			for i, b := range blocks {
				if b.slug != "" {
					slugs[b.slug] = i
				}
				for _, anchor := range b.anchors {
					slugs[anchor] = i
				}
			}
			words, minutes := markdownWords(blocks)
			a.post(func() {
				m.running, m.pending = false, false
				m.cache = *cache
				m.root = root
				if v.loading != loading || !slices.Contains(a.docs, d) {
					return
				}
				if m.generation.Load() != generation || d.buf.Version() != ver || d.path != path {
					a.followMarkdown(v)
					return
				}
				m.blocks, m.slugs = blocks, slugs
				clear(m.tables)
				clear(m.places)
				m.words, m.minutes = words, minutes
				m.lines = bytes.Count(source, []byte{'\n'}) + 1
				// The rows moved: the preview takes the text's place again.
				m.sync.resync = true
				v.version = ver
				v.loaded = true
			})
		})
	}
	if first {
		start()
	} else {
		v.wait = time.AfterFunc(svgDelay, func() { a.post(start) })
	}
}

// markdownSpan resolves every inline style before either a span or link is
// built, of text size big.
func (a *app) markdownSpan(r markdownInline, color mygostyle.Color, size float32, blockCode bool) ui.Span {
	p, settings := a.pal, a.settings
	span := richSpan{Text: r.text, Color: color, Italic: r.italic, Strikethrough: r.strike}
	if r.code || blockCode {
		span.Font, span.Weight, span.Features = settings.FontFamily, settings.FontWeight, strings.Join(settings.FontFeatures, ",")
	}
	if r.bold {
		span.Weight = 700
	}
	if r.raw || r.image != "" && r.bitmap == nil {
		span.Color = p.muted
	}
	if r.image != "" && r.bitmap == nil && !blockCode {
		// A picture not shown is its alt text on a chip, as a badge.
		span.Background, span.Radius = p.surfaceHover, 4
		span.Text = "\u2009" + span.Text + "\u2009"
	}
	if r.code {
		if blockCode {
			if col := p.syntax[r.kind]; col.A > 0 {
				span.Color = col
			}
		} else {
			// Code within text is a size smaller, on a chip hugging it.
			span.Background, span.Radius = p.surfaceHover, 4
			span.Size = size * 0.9
			span.Text = "\u2009" + span.Text + "\u2009"
		}
	}
	if r.link != "" && r.image == "" {
		span.Color = p.accent
		if !r.strike && !strings.HasPrefix(r.link, "#user-content-fn") {
			// Underlined, faint, as Live Preview's links are; one struck
			// through, under the pointer alone.
			span.Underline, span.DecorationColor = true, p.accent.Alpha(0.4)
		}
	}
	if r.tag {
		span.Color, span.Background, span.Radius = p.accent, p.accent.Alpha(0.12), size*0.6
	}
	if r.missing && r.link == "" {
		span.Color = p.accent.Alpha(0.65)
		span.Underline, span.DecorationColor = true, p.accent.Alpha(0.2)
	}
	if r.strike {
		span.DecorationColor = span.Color
	}
	if r.underline && r.link == "" {
		span.Underline, span.DecorationColor = true, span.Color
	}
	if r.small || r.script != 0 {
		// Smaller, as <small> is, and <sup> and <sub> of text that has no
		// characters raised or lowered.
		span.Size = size * 0.85
		if r.script != 0 {
			span.Size = size * 0.75
		}
	}
	if r.mark && !r.code {
		// Highlighted text is on a marker's yellow, code keeping its chip.
		span.Background, span.Radius = p.modified.Alpha(0.3), 3
	}
	if f := r.math; f != nil {
		if f.err != "" {
			// A formula not drawn is its source, as code is.
			span.Font, span.Weight, span.Features = settings.FontFamily, settings.FontWeight, strings.Join(settings.FontFeatures, ",")
			span.Color, span.Size = p.dangerFg, size*0.9
			return span.ui()
		}
		object := mathSpan(f, size)
		span.Text, span.ObjectWidth, span.ObjectHeight = object.Text, object.ObjectWidth, object.ObjectHeight
	}
	return span.ui()
}

// toolbarInput is the input of the buttons over a card, a diagram's or a
// block of code's: their own, pressed and released, so that a click on
// one does what it says rather than edit the source of the block Live
// Preview draws the card in, which a press on the card does; a scroll
// over them scrolls the text, as over the card.
func (m *markdownPreview) toolbarInput(ev ui.InputEvent) bool { return m.passScroll(ev) }

// passScroll hands a vertical scroll over an element of a block Live
// Preview draws that takes its own input, as a table's cell, to the block,
// which scrolls the text under it: what an element's handler leaves goes
// to no handler around it. One mostly sideways stays the element's, as
// an input scrolls its text by it.
func (m *markdownPreview) passScroll(ev ui.InputEvent) bool {
	if ev.Kind != ui.InputScroll || m.passInput == nil || ev.DY == 0 || max(ev.DX, -ev.DX) > max(ev.DY, -ev.DY) {
		return false
	}
	return m.passInput(ev)
}

// markdownTableColumns measures the columns of the table whose first row
// is first, once for each parse and font.
func (a *app) markdownTableColumns(m *markdownPreview, first int, font ui.Font) []float32 {
	if m.tableFont != font || m.tables == nil {
		m.tables, m.tableFont = map[int][]float32{}, font
	}
	if cols, ok := m.tables[first]; ok {
		return cols
	}
	// The first rows of a long table tell its columns well enough, for
	// less to shape in the frame it comes into view.
	last := first
	for last+1 < len(m.blocks) && last-first < 200 && m.blocks[last+1].kind == markdownTable && m.blocks[last+1].table == first {
		last++
	}
	cols := markdownColumns(m.blocks[first:last+1], font.Size, func(r markdownInline, head bool) float32 {
		f := font
		if r.bold || head {
			f.Weight = 700
		}
		text := r.text
		if r.code {
			f.Family, f.Weight, f.Size = a.settings.FontFamily, a.settings.FontWeight, font.Size*0.9
			text = "\u2009" + text + "\u2009"
		}
		return ui.ShapeText(text, fontAttrs(f), 0).Width
	})
	m.tables[first] = cols
	return cols
}

// markdownSize is the size of a block's text, the headings' as GitHub
// scales them.
func (a *app) markdownSize(b markdownBlock) float32 {
	size := a.settings.FontSize
	if b.footnote {
		// Footnotes are a size smaller, as GitHub's.
		size *= 0.875
	}
	if b.kind == markdownHeading {
		size *= []float32{2, 1.5, 1.25, 1, 0.875, 0.85}[b.level-1]
	}
	return size
}

// markdownBelow is the room below block i: within its row, and outside
// the bars of the quotes it ends.
func (a *app) markdownBelow(m *markdownPreview, i int) (bottom, outside float32) {
	b, size, lh := m.blocks[i], a.settings.FontSize, a.settings.LineHeight
	_, bottom = a.markdownSpacing(b)
	end := i+1 == len(m.blocks)
	if b.tight && (end || !m.blocks[i+1].tight) || b.kind == markdownTable && (end || m.blocks[i+1].kind != markdownTable) {
		bottom = size * lh * 0.75
	}
	// A quote ends where the text after it is not in it, or where another
	// alert starts.
	if b.quote > 0 && (end || m.blocks[i+1].quote < b.quote || m.blocks[i+1].kind == markdownAlertTitle && m.blocks[i+1].quote <= b.quote) {
		outside, bottom = max(bottom, size*lh*0.75), 0
	}
	return bottom, outside
}

func (a *app) markdownSpacing(b markdownBlock) (top, bottom float32) {
	gap := a.settings.FontSize * a.settings.LineHeight * 0.75
	bottom = gap
	if b.tight || b.kind == markdownTable || b.kind == markdownTableHeader {
		bottom = 0
	}
	switch b.kind {
	case markdownHeading:
		// A heading is nearer the text it heads than the text before it,
		// the room above it taking in the room below that text.
		top, bottom = gap*1.4, gap*0.5
		if b.level <= 2 {
			top = gap * 1.6
		}
	case markdownAlertTitle:
		bottom = gap * 0.3
	case markdownEmbedTitle:
		bottom = gap * 0.2
	}
	return
}

// markdownColor is the color of an alert of a kind: GitHub's for its
// five, Obsidian's for its callouts.
func (a *app) markdownColor(k markdownAlert) mygostyle.Color {
	p := a.pal
	if p.mono {
		return p.accent
	}
	dark := [...]string{"", "#4493f8", "#3fb950", "#ab7df8", "#d29922", "#f85149",
		"#53dfdd", "#4493f8", "#4493f8", "#44cf6e", "#e9973f", "#fb464c", "#fb464c", "#fb464c", "#a882ff", "#9e9e9e"}
	light := [...]string{"", "#0969da", "#1a7f37", "#8250df", "#9a6700", "#d1242f",
		"#00a3a0", "#086ddd", "#086ddd", "#08a345", "#d26a00", "#e93147", "#e93147", "#e93147", "#7852ee", "#7d7d7d"}
	if int(k) >= len(dark) {
		k = alertNote
	}
	if p.dark {
		return mygostyle.Hex(dark[k])
	}
	return mygostyle.Hex(light[k])
}

// alertTint is how strongly an alert's color tints its lines.
const alertTint = 0.08

// markdownAlertHead is the icon and the word that open an alert of kind
// k whose marker is of word: the word of GitHub's five in the language of
// the app, and that of any other as typed, capitalized, as Obsidian
// titles [!faq] "Faq".
func markdownAlertHead(k markdownAlert, word string) (*ui.SVG, string) {
	icon := iconInfo
	switch k {
	case alertTip:
		icon = iconLightbulb
	case alertImportant:
		icon = iconMessageAlert
	case alertWarning:
		icon = iconTriangleAlert
	case alertCaution:
		icon = iconOctagonAlert
	case alertAbstract:
		icon = iconClipboardList
	case alertTodo:
		icon = iconCircleCheck
	case alertSuccess:
		icon = iconCheck
	case alertQuestion:
		icon = iconCircleHelp
	case alertFailure:
		icon = iconX
	case alertDanger:
		icon = iconZap
	case alertBug:
		icon = iconBug
	case alertExample:
		icon = iconList
	case alertQuote:
		icon = iconQuote
	}
	switch strings.ToUpper(word) {
	case "NOTE":
		return icon, locales.AlertNote()
	case "TIP":
		return icon, locales.AlertTip()
	case "IMPORTANT":
		return icon, locales.AlertImportant()
	case "WARNING":
		return icon, locales.AlertWarning()
	case "CAUTION":
		return icon, locales.AlertCaution()
	case "":
		switch k {
		case alertTip:
			return icon, locales.AlertTip()
		case alertImportant:
			return icon, locales.AlertImportant()
		case alertWarning:
			return icon, locales.AlertWarning()
		case alertCaution:
			return icon, locales.AlertCaution()
		}
		return icon, locales.AlertNote()
	}
	r, n := utf8.DecodeRuneInString(word)
	return icon, string(unicode.ToUpper(r)) + strings.ToLower(word[n:])
}

func (a *app) markdownText(m *markdownPreview, path string, runs []markdownInline, size float32, color mygostyle.Color, blockCode bool, align mygostyle.Alignment, hits []markdownHit) {
	c := ui.Current()
	p := a.pal
	text := ui.RichText(func() {}).Style(mygostyle.FontSize(size), mygostyle.LineHeight(a.settings.LineHeight), mygostyle.TextColor(color), mygostyle.DecorationColor(color), mygostyle.Width(mygostyle.Percent(100)))
	font := ui.Font{Family: c.Theme().Font, Size: size}
	if blockCode {
		text.Style(mygostyle.Font(a.settings.FontFamily), mygostyle.FontWeight(mygostyle.Weight(a.settings.FontWeight)), mygostyle.FontFeatures(strings.Join(a.settings.FontFeatures, ",")))
		font = ui.Font{Family: a.settings.FontFamily, Size: size, Weight: a.settings.FontWeight, Features: strings.Join(a.settings.FontFeatures, ",")}
	}
	external := markdownExternalEnds(runs)
	if external != nil || slices.ContainsFunc(runs, func(r markdownInline) bool { return r.math != nil && r.math.err == "" }) {
		a.markdownMath(m, text, runs, external, font, color, blockCode, align)
	}
	text.Children(func() {
		at := 0
		for i, r := range runs {
			spans := a.markdownSpans(r, color, size, blockCode, hits, at)
			at += len(markdownFindRun(r))
			if external != nil && external[i] {
				spans = append(spans, markdownExternalSpan(size))
			}
			if r.link != "" {
				if e := a.markdownLink(m, path, r.link, false); e.Valid() {
					// Its faint underline full under the pointer.
					e.Group()
					for i := range spans {
						spans[i].Style = mygostyle.Of(spans[i].Style, mygostyle.GroupHover(mygostyle.DecorationColor(p.accent)))
					}
					e.Children(func() { ui.Spans(spans) })
					continue
				}
			}
			ui.Spans(spans)
		}
	})
}

// markdownExternalEnds reports which runs end a link to the web, which
// its icon follows, as in Live Preview; nil for none.
func markdownExternalEnds(runs []markdownInline) []bool {
	var ends []bool
	for i, r := range runs {
		if r.image != "" || !liveExternal(r.link) || i+1 < len(runs) && runs[i+1].link == r.link {
			continue
		}
		if ends == nil {
			ends = make([]bool, len(runs))
		}
		ends[i] = true
	}
	return ends
}

// markdownExternalSpan is the room of the icon after a link to the web,
// in text of size: as wide as Live Preview's.
func markdownExternalSpan(size float32) ui.Span {
	return ui.Span{Text: "\uFFFC", ObjectWidth: size * 0.9, ObjectHeight: size * 0.75}
}

// mathPlacement is where the formulas within a text stand, laid out in
// font, width wide.
type mathPlacement struct {
	font   ui.Font
	width  float32
	align  mygostyle.Alignment
	places []ui.Rect
}

// markdownMath draws the formulas of runs, which text shows, in the boxes
// their spans keep for them in it, in color.
func (a *app) markdownMath(m *markdownPreview, text ui.Element, runs []markdownInline, external []bool, font ui.Font, color mygostyle.Color, blockCode bool, align mygostyle.Alignment) {
	var spans []ui.Span
	// formulas are what the objects draw, in their order: a formula, or
	// nil for the icon after a link to the web.
	var formulas []*mathFormula
	for i, r := range runs {
		spans = append(spans, a.markdownSpan(r, color, font.Size, blockCode))
		if r.math != nil && r.math.err == "" {
			formulas = append(formulas, r.math)
		}
		if external != nil && external[i] {
			spans = append(spans, markdownExternalSpan(font.Size))
			formulas = append(formulas, nil)
		}
	}
	accent := a.pal.accent
	lh := font.Size * a.settings.LineHeight
	text.Draw(func(pt *ui.Painter, r ui.Rect) {
		var places []ui.Rect
		if m != nil {
			if pl, ok := m.places[&runs[0]]; ok && pl.font == font && pl.width == r.W && pl.align == align {
				places = pl.places
			}
		}
		if places == nil {
			places = mathPlaces(spans, font, r.W, lh, align)
			if m != nil {
				if m.places == nil {
					m.places = map[*markdownInline]mathPlacement{}
				}
				m.places[&runs[0]] = mathPlacement{font, r.W, align, places}
			}
		}
		for i, at := range places {
			if i >= len(formulas) {
				break
			}
			if f := formulas[i]; f != nil {
				f.draw(pt, ui.Rect{X: r.X + at.X, Y: r.Y + at.Y, W: at.W, H: at.H + f.depth*font.Size}, color)
				continue
			}
			// The icon after a link to the web, as Live Preview draws it.
			is := font.Size * 0.68
			pt.Icon(iconExternal, ui.Rect{X: r.X + at.X + font.Size*0.12, Y: r.Y + at.Y + at.H - font.Size*0.78, W: is, H: is}, accent.Alpha(0.7))
		}
	})
}

// markdownMathBlock is a formula in display style, centered, as large as
// it is or as wide as the column, its source copied on hover.
func (a *app) markdownMathBlock(b markdownBlock, size, width float32) {
	p, f := a.pal, b.formula
	// Display math is a little larger than its text, as on GitHub.
	size *= 1.1
	w := min(f.w*size, max(1, width))
	h := w * (f.ascent + f.depth) / f.w
	block := ui.Column().Key("math").Style(mygostyle.Width(mygostyle.Percent(100)), mygostyle.Align(mygostyle.Center), mygostyle.Padding(size*0.25, 0))
	over := hovered(block, fmt.Sprintf("md-math-%p", f))
	block.Children(func() {
		ui.Box().Style(mygostyle.Width(w), mygostyle.Height(h)).Label(markdownRunsText(b.runs)).Draw(func(pt *ui.Painter, r ui.Rect) { f.draw(pt, r, p.text) })
		if over {
			ui.Row().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Right(0), mygostyle.Background(p.editor), mygostyle.Radius(4)).Children(func() {
				a.smallButton(iconCopy, locales.CopyCode(), func() {
					a.services.WriteClipboard(markdownRunsText(b.runs))
					a.tell(note{message: locales.CopiedCode()})
				})
			})
		}
	})
}

// markdownLink is the element a link opens its destination from: a page
// in the browser, a file in Mayoi, or a heading of the document, which
// the preview scrolls to. Invalid for a destination that is none of them.
func (a *app) markdownLink(m *markdownPreview, path, dest string, image bool) ui.Element {
	c := ui.Current()
	u, err := url.Parse(dest)
	remote := err == nil && (u.Scheme == "http" || u.Scheme == "https")
	local, heading := "", -1
	if m != nil {
		local = markdownPath(m.root, path, dest)
		if anchor, ok := strings.CutPrefix(dest, "#"); ok && anchor != "" {
			if s, err := url.PathUnescape(anchor); err == nil {
				anchor = s
			}
			if i, ok := m.slugs[strings.ToLower(anchor)]; ok {
				heading = i
			}
		}
	} else {
		local = markdownPath("", path, dest)
	}
	if !remote && local == "" && heading < 0 {
		return ui.Element{}
	}
	e := ui.Element{}
	if image {
		e = ui.Box().Style(mygostyle.Cursor(mygostyle.CursorPointer)).Focusable()
	} else {
		e = ui.Link("", "")
	}
	e = e.Label(locales.OpenLink(dest))
	switch {
	case remote:
		return e.OnClick(func() { c.OpenURL(dest) })
	case heading >= 0:
		return e.OnClick(func() {
			a.navLink(a.previewEditor(m), path, func() { m.list.ScrollTo(heading, mygostyle.Start) })
		})
	case err == nil && u.Fragment != "" && isMarkdownPath(local):
		return e.OnClick(func() { a.navLink(a.previewEditor(m), local, func() { a.openMarkdownAt(local, u.Fragment) }) })
	}
	return e.OnClick(func() { a.navLink(a.previewEditor(m), local, func() { a.openFile(local, true) }) })
}

// previewEditor is the editor whose Reading view m is, nil for none: a
// link clicked in it leaves a place there for Go Back.
func (a *app) previewEditor(m *markdownPreview) *editor {
	if m == nil {
		return nil
	}
	for _, col := range a.cols {
		for _, t := range col.tabs {
			if t.ed != nil && t.ed.preview != nil && t.ed.preview.markdown == m {
				return t.ed
			}
		}
	}
	return nil
}

// openMarkdownAt shows a note at a heading, as a link to note#heading
// does: its preview scrolled to it, or its text with the caret on it.
func (a *app) openMarkdownAt(path, heading string) {
	a.openFile(path, true)
	a.landMarkdownAt(path, heading)
}

// openLinkedMarkdownAt is openMarkdownAt for a link of the note in
// editor from, which opens as openLinkedFile does.
func (a *app) openLinkedMarkdownAt(from *editor, path, heading string) {
	a.navLink(from, path, func() {
		a.openLinkedFile(from, path)
		a.landMarkdownAt(path, heading)
	})
}

// landMarkdownAt takes the note just opened at path to a heading.
func (a *app) landMarkdownAt(path, heading string) {
	d := a.activeEditor()
	if d == nil || d.path != path {
		return
	}
	a.markdownAt(d, heading)
}

func (a *app) markdownAt(d *editor, heading string) {
	if d.unread() {
		d.loadedTarget = func(ed *editor) { a.markdownAt(ed, heading) }
		return
	}
	line := markdownHeadingLine([]byte(d.buf.String()), heading)
	if line < 0 {
		return
	}
	if d.preview != nil && d.preview.markdown != nil {
		m := d.preview.markdown
		m.sync.want, m.sync.placing, m.sync.tries = float32(line), true, 0
		a.invalidate()
		return
	}
	s, _ := d.buf.Snapshot().LineRange(line)
	d.selectRange(s, s, true)
	d.lightLanding()
}

// markdownHeadingLine is the line of source, from 0, of the heading
// named, by its text or its anchor, as GitHub numbers the anchors of a
// text's headings after the first; -1 for none. As in Obsidian, A#B is
// heading B under heading A, and ^id the block marked ^id.
func markdownHeadingLine(source []byte, heading string) int {
	if id, ok := strings.CutPrefix(heading, "^"); ok {
		return markdownBlockLine(source, id)
	}
	var want []string
	for _, part := range strings.Split(heading, "#") {
		if part = strings.TrimSpace(part); part != "" {
			want = append(want, markdownSlug(part))
		}
	}
	if len(want) == 0 {
		return -1
	}
	source, skip := markdownSkipFrontMatter(source)
	tree := markdownParser(false).Parse(text.NewReader(source))
	slugs := map[string]int{}
	line := -1
	// How many headings of want are found, and the level of the last.
	found, level := 0, 0
	_ = ast.Walk(tree, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		h, ok := n.(*ast.Heading)
		if !ok || !entering {
			return ast.WalkContinue, nil
		}
		name := markdownSlug(markdownNodeText(h, source))
		slug := name
		if k := slugs[slug]; k > 0 {
			slugs[slug] = k + 1
			slug += "-" + strconv.Itoa(k)
		} else {
			slugs[slug] = 1
		}
		if found > 0 && h.Level <= level {
			// Past the section of the last found: from the first again.
			found, level = 0, 0
		}
		// Under another, a heading goes by its name, whatever its number.
		match := slug == want[found] || found > 0 && name == want[found]
		if at := markdownStart(h); match && at >= 0 {
			if found++; found == len(want) {
				line = skip + bytes.Count(source[:at], []byte{'\n'})
				return ast.WalkStop, nil
			}
			level = h.Level
		}
		return ast.WalkSkipChildren, nil
	})
	return line
}

// markdownBlockLine is the line of source, from 0, that the block marked
// ^id starts on, as a link to note#^id lands; -1 for none.
func markdownBlockLine(source []byte, id string) int {
	if id == "" {
		return -1
	}
	lines := strings.Split(string(source), "\n")
	blank := func(i int) bool { return strings.TrimSpace(lines[i]) == "" }
	for i, line := range lines {
		body := strings.TrimRight(line, "\r")
		at := markdownBlockID([]byte(body))
		if at < 0 || body[at+1:] != id {
			continue
		}
		if strings.TrimSpace(body[:at]) != "" {
			return i
		}
		// ^id alone: the block above it.
		end := i
		for end > 0 && blank(end-1) {
			end--
		}
		start := end
		for start > 0 && !blank(start-1) {
			start--
		}
		if start == end {
			return i
		}
		return start
	}
	return -1
}

// markdownNodeText is the text a node shows, without its markup.
func markdownNodeText(n ast.Node, source []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch x := n.(type) {
		case *ast.Text:
			b.Write(x.Segment.Value(source))
		case *ast.String:
			b.Write(x.Value)
		case *ast.AutoLink:
			b.Write(x.Label(source))
		case *wikiLinkNode:
			b.WriteString(x.text())
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

// markdownPlainText is the text a node of Markdown shows, as a reader
// sees it: markdownNodeText's, with escaped punctuation and entities
// read as the characters they stand for, and code spans as written.
func markdownPlainText(n ast.Node, source []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch x := n.(type) {
		case *ast.CodeSpan:
			for c := x.FirstChild(); c != nil; c = c.NextSibling() {
				if t, ok := c.(*ast.Text); ok {
					b.Write(t.Segment.Value(source))
				}
			}
			return ast.WalkSkipChildren, nil
		case *ast.Text:
			v := x.Segment.Value(source)
			b.Write(util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(v))))
		case *ast.String:
			b.Write(x.Value)
		case *ast.AutoLink:
			b.Write(x.Label(source))
		case *wikiLinkNode:
			b.WriteString(x.text())
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

func (a *app) markdownImage(m *markdownPreview, path string, r markdownInline, width float32) {
	// A <picture>'s for the theme, once it came.
	alt := r.light
	if a.pal.dark {
		alt = r.dark
	}
	if alt != nil && alt.bitmap != nil {
		alt.link = r.link
		r = *alt
	}
	draw := func() {
		w := min(r.w, max(1, width))
		ui.Image(imageOf(r.bitmap)).Fit(ui.Contain).Style(mygostyle.Width(w), mygostyle.Height(w*r.h/r.w))
	}

	if e := a.markdownLink(m, path, r.link, true); e.Valid() {
		e.Children(draw)
	} else {
		draw()
	}
}

// markdownNoImage stands for a picture alone in its paragraph that does
// not show, as a remote one or one missing: a card with its alt text and
// its file's name, which opens its link, or a remote picture itself, at
// the start of its row, or its middle.
func (a *app) markdownNoImage(m *markdownPreview, path string, r markdownInline, size float32, align mygostyle.Alignment) {
	p := a.pal
	card := func() {
		ui.Row().Style(mygostyle.AlignSelf(align), mygostyle.MaxWidth(mygostyle.Percent(100)), mygostyle.Align(mygostyle.Center), mygostyle.Gap(size*0.5), mygostyle.Padding(size*0.45, size*0.8), mygostyle.Radius(6), mygostyle.BorderWidth(1), mygostyle.BorderColor(p.border), mygostyle.Background(p.chrome)).Children(func() {
			ui.Icon(iconImage).Style(mygostyle.FontSize(size), mygostyle.TextColor(p.faint))
			ui.Text(r.text).Style(mygostyle.FontSize(size*0.93), mygostyle.TextColor(p.muted), mygostyle.SingleLine(true), mygostyle.MinWidth(0))
			if name := filepath.Base(r.image); name != r.text && name != "." && name != "/" {
				ui.Text(name).Style(mygostyle.FontSize(size*0.8), mygostyle.TextColor(p.faint), mygostyle.SingleLine(true), mygostyle.MinWidth(0), mygostyle.Shrink(1))
			}
		})
	}
	link := r.link
	if u, err := url.Parse(r.image); link == "" && err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		link = r.image
	}
	if e := a.markdownLink(m, path, link, true); link != "" && e.Valid() {
		e.Style(mygostyle.AlignSelf(align)).Style(mygostyle.MaxWidth(mygostyle.Percent(100))).Children(card)
		return
	}
	card()
}

// markdownCodeCard is a block of code on its own card, its language in the
// corner, where a copy button shows as the pointer comes over it.
func (a *app) markdownCodeCard(m *markdownPreview, path string, b markdownBlock, size float32, hits []markdownHit) {
	p := a.pal
	card := ui.Column().Key("code").Style(mygostyle.Width(mygostyle.Percent(100)), mygostyle.Padding(size*0.85, size), mygostyle.Background(p.chrome), mygostyle.BorderWidth(1), mygostyle.BorderColor(p.border), mygostyle.Radius(8))
	over := hovered(card, fmt.Sprintf("md-code-%p", b.runs))
	card.Children(func() {
		a.markdownText(m, path, b.runs, size*0.93, p.text, true, mygostyle.Start, hits)
		if b.kind != markdownCodeBlock || !over && b.language == "" {
			return
		}
		ui.Row().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(size*0.4), mygostyle.Right(size*0.4), mygostyle.Background(p.chrome), mygostyle.Radius(4)).OnInput(m.toolbarInput).Children(func() {
			if !over {
				ui.Text(b.language).Style(mygostyle.FontSize(size*0.8), mygostyle.TextColor(p.faint), mygostyle.SingleLine(true), mygostyle.Padding(2, 6))
				return
			}
			ui.Row().Style(mygostyle.Gap(2)).Children(func() {
				if d := b.diagram; d != nil && d.err == "" {
					a.smallButton(iconImage, locales.ShowDiagram(), func() {
						delete(m.sources, b.line)
					})
				}
				a.smallButton(iconCopy, locales.CopyCode(), func() {
					a.services.WriteClipboard(markdownRunsText(b.runs))
					a.tell(note{message: locales.CopiedCode()})
				})
			})
		})
	})
}

// markdownDiagram is the diagram a block of Mermaid draws, at its size
// or as wide as the column, with its source and its copy on hover. It
// opens over the window from its button, or by a double click.
func (a *app) markdownDiagram(v *viewer, b markdownBlock, size, width float32) {
	m, p, d := v.markdown, a.pal, b.diagram
	pad := size
	w := min(d.w, max(1, width-2*pad-2))
	h := w * d.h / d.w
	card := ui.Column().Key("diagram").Style(mygostyle.Width(mygostyle.Percent(100)), mygostyle.Padding(pad), mygostyle.Background(p.editor), mygostyle.BorderWidth(1), mygostyle.BorderColor(p.border), mygostyle.Radius(8), mygostyle.Align(mygostyle.Center))
	over := hovered(card, fmt.Sprintf("md-diagram-%p", d))
	card.Children(func() {
		// Unselectable, so that a double click opens it rather than
		// selecting the text around it. It opens as the second click is
		// released, as the overlay would take its press as one outside it.
		ui.Box().Style(mygostyle.Width(w), mygostyle.Height(h)).Label(b.language).Draw(d.draw).Unselectable().OnInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputPointerUp {
				if ev.Button == 0 && ev.Clicks == 2 {
					if ev.Kind == ui.InputPointerUp {
						a.openDiagram(v, b)
					}
					return true // the press, to have the release
				}
			}
			// The rest goes where the block it is in takes it, as its
			// element alone has its input.
			return m.passInput != nil && m.passInput(ev)
		})
		if !over {
			return
		}
		ui.Row().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(size*0.4), mygostyle.Right(size*0.4), mygostyle.Gap(2), mygostyle.Background(p.editor), mygostyle.Radius(4)).OnInput(m.toolbarInput).Children(func() {
			a.smallButton(iconMaximize, locales.OpenDiagram(), func() {
				a.openDiagram(v, b)
			})
			a.smallButton(iconFileCode, locales.ShowSource(), func() {
				if m.sources == nil {
					m.sources = map[int]bool{}
				}
				m.sources[b.line] = true
			})
			a.smallButton(iconCopy, locales.CopyCode(), func() {
				a.services.WriteClipboard(markdownRunsText(b.runs))
				a.tell(note{message: locales.CopiedCode()})
			})
			a.diagramButtons(d, v.doc, a.diagramNumber(v, b.line))
		})
	})
}

// markdownTableRow is a row of a table, its columns as wide as their
// text asks, its body's rows striped.
func (a *app) markdownTableRow(m *markdownPreview, path string, i int, size, width float32, font ui.Font) {
	b := m.blocks[i]
	p := a.pal
	cols := a.markdownTableColumns(m, b.table, font)
	if m.cellWidth != nil {
		if k, w := m.cellWidth(font); k >= 0 && k < len(cols) && w > cols[k] {
			cols = slices.Clone(cols)
			cols[k] = w
		}
	}
	total := float32(0)
	for _, w := range cols {
		total += w
	}
	// As wide as its text asks, as long as there is room.
	width = min(width, total)
	const r = 6
	ui.Row().Style(mygostyle.Width(width), mygostyle.MaxWidth(mygostyle.Percent(100)), mygostyle.Align(mygostyle.Stretch)).Children(func() {
		for k, cell := range b.cells {
			share := 1 / float32(len(b.cells))
			if k < len(cols) && total > 0 {
				share = cols[k] / total
			}
			cellBox := ui.Column().Style(mygostyle.Width(mygostyle.Percent(100*share)), mygostyle.Padding(size*0.4, size*0.75), mygostyle.BorderWidth(1), mygostyle.BorderWidth(0, 1, 1, 0), mygostyle.BorderColor(p.border))
			if k == 0 {
				cellBox.Style(mygostyle.BorderWidth(0, 1, 1, 1))
			}
			// The first row has a border above, as a header does; a table
			// of HTML may have none.
			if i == b.table {
				if k == 0 {
					cellBox.Style(mygostyle.BorderWidth(1))
				} else {
					cellBox.Style(mygostyle.BorderWidth(1, 1, 1, 0))
				}
			}
			switch {
			case b.kind == markdownTableHeader:
				cellBox.Style(mygostyle.Background(p.chrome))
			case b.row%2 == 0:
				cellBox.Style(mygostyle.Background(p.hover))
			}
			// The table's corners are round, as its cells' at them are.
			var tl, tr, br, bl float32
			if i == b.table {
				tl, tr = r, r
			}
			if b.last {
				br, bl = r, r
			}
			if k > 0 {
				tl, bl = 0, 0
			}
			if k < len(b.cells)-1 {
				tr, br = 0, 0
			}
			if tl+tr+br+bl > 0 {
				cellBox.Style(mygostyle.Radius(tl, tr, br, bl))
			}
			row := b.row
			if b.kind == markdownTableHeader {
				row = 0
			}
			if m.cellPress != nil {
				// A cell edits in place: the pointer over it is a text
				// cursor.
				cellBox.Style(mygostyle.Cursor(mygostyle.CursorText)).OnInput(func(ev ui.InputEvent) bool { return m.cellPress(row, k, ev) || m.passScroll(ev) })
			}
			if m.cellMenu != nil {
				cellBox.ContextMenu(func(menu *ui.Menu) { m.cellMenu(row, k, menu) })
			}
			align := mygostyle.Start
			if k < len(b.aligns) {
				switch b.aligns[k] {
				case east.AlignCenter:
					align = mygostyle.Center
				case east.AlignRight:
					align = mygostyle.End
				}
			}
			if m.cellEditing != nil && m.cellEditing(row, k) {
				// The cell being edited: ringed, inside its borders, so
				// that nothing moves.
				ring := max(2, max(tl, tr, br, bl)-1)
				cellBox.DrawOver(func(pt *ui.Painter, at ui.Rect) {
					pt.Border(ui.Rect{X: at.X + 1, Y: at.Y + 1, W: at.W - 2, H: at.H - 2}, p.accent, 1.5, ring)
				})
				cellBox.Children(func() { m.cellInput(align, size) })
				continue
			}
			cellBox.Children(func() {
				ui.Column().Style(mygostyle.TextAlign(align), mygostyle.Align(align), mygostyle.Width(mygostyle.Percent(100))).Children(func() {
					base := 0
					for len(cell) > 0 {
						n := 0
						for n < len(cell) && cell[n].bitmap == nil {
							n++
						}
						if n > 0 {
							a.markdownText(m, path, cell[:n], size, p.text, false, align, a.previewHits(m, i, k, base))
							base += len(markdownFindText(cell[:n]))
						}
						if n < len(cell) {
							a.markdownImage(m, path, cell[n], width*share-size*1.5)
							base += len(markdownFindRun(cell[n]))
							n++
						}
						cell = cell[n:]
					}
				})
			})
		}
	})
}

func (a *app) markdownView(v *viewer, name string) {
	c := ui.Current()
	m := v.markdown
	// Measure the actual body font. The column is 120 digits wide, room
	// for tables and images while a line of prose stays short enough to
	// read.
	font := func() ui.Font { return ui.Font{Family: c.Theme().Font, Size: a.settings.FontSize} }
	liveOn(func() bool {
		a.followMarkdown(v)
		if f := font(); m.measured != f || m.measure == 0 {
			m.measured = f
			m.measure = ui.ShapeText(strings.Repeat("0", 120), fontAttrs(f), 0).Width
		}
		return v.loaded && len(m.blocks) == 0
	}, func(empty bool) {
		if empty {
			live(func() {
				p := a.pal
				ui.Column().Key("markdown-empty").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Background(p.editor)).Label(locales.PreviewLabel(name)).Children(func() {
					ui.Icon(iconFileText).Style(mygostyle.FontSize(28), mygostyle.TextColor(p.faint))
					ui.Text(locales.PreviewEmpty()).Style(mygostyle.FontSize(13), mygostyle.TextColor(p.muted), mygostyle.Margin(10, 0, 0, 0))
				})
			})
			return
		}
		blocks := func() []int {
			tick()
			a.syncMarkdown(v)
			out := make([]int, len(m.blocks))
			for i := range out {
				out[i] = i
			}
			return out
		}
		list := ui.List(blocks, func(i int) int { return i }, func(i int, _ ui.ListRow) {
			live(func() {
				if i >= len(m.blocks) || i >= len(m.sync.rows) {
					return
				}
				width := min(m.measure, max(1, v.pane.Bounds().W-2*textPadR))
				a.markdownRow(v, i, width, font(), &m.sync.rows[i])
			})
		})
		list.Key("markdown").Ref(&v.pane).TrackScroll(m.scroll.bound()).Selectable()
		list.Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Padding(editorPadY*2, textPadR, editorPadY*4, textPadR),
			mygostyle.Background(follow(func() mygostyle.Color { return a.pal.editor }))).Label(locales.PreviewLabel(name))
		m.list.bind(list, list.Element)
		list.OnInput(func(ev ui.InputEvent) bool {
			m.markdownTouched(ev)
			return false
		})
	})
}

// markdownRow shows block i of a preview, as its row of the list, bound to
// bind, or as a block Live Preview shows rendered, with no bind.
func (a *app) markdownRow(v *viewer, i int, width float32, font ui.Font, bind *ui.Element) {
	m, p := v.markdown, a.pal
	size, lh := a.settings.FontSize, a.settings.LineHeight
	path := v.doc.path
	b := m.blocks[i]
	if calloutHidden(v.doc, b.folds) {
		// In a callout folded: no room.
		row := ui.Box().Style(mygostyle.Width(mygostyle.Percent(100)), mygostyle.Height(0))
		if bind != nil {
			row.Ref(bind)
		}
		return
	}
	top, _ := a.markdownSpacing(b)
	bottom, outside := a.markdownBelow(m, i)
	switch {
	case i == 0, m.blocks[i-1].kind == markdownEmbedTitle:
		top = 0
	case b.kind == markdownHeading:
		// The room above a heading takes in the room below the block
		// before it, as CSS's margins collapse.
		below, out := a.markdownBelow(m, i-1)
		top = max(0, top-below-out)
	}
	if b.kind == markdownAlertTitle && calloutFolded(v.doc, b.foldKey, b.fold) {
		// Folded, its title is all of it: the room below it is the room
		// below the callout.
		bottom, outside = size*lh*0.2, max(outside, size*lh*0.75)
	}
	row := ui.Row()
	if bind != nil {
		row.Ref(bind)
	}
	row.Style(mygostyle.Width(mygostyle.Percent(100))).Style(mygostyle.Justify(mygostyle.Center)).Style(mygostyle.Margin(0, 0, outside, 0)).Children(func() {
		inner := ui.Row().Style(mygostyle.Width(mygostyle.Percent(100)), mygostyle.MaxWidth(m.measure), mygostyle.Align(mygostyle.Start), mygostyle.Padding(0, 0, 0, b.offset*size), mygostyle.Gap(size*0.5))
		if b.alert != alertNone && b.quote >= b.alertAt {
			// An alert is tinted its color, as Obsidian's callouts are.
			inner.Style(mygostyle.Background(a.markdownColor(b.alert).Alpha(alertTint)))
		}
		inner.Children(func() {
			// A note embedded stands after a bar of the accent, as in
			// Obsidian.
			// The bars of the quotes it is embedded in stand before it.
			quoteBar := func(i int) {
				bar := p.guideNow
				if b.alert != alertNone && i == b.alertAt-1 {
					bar = a.markdownColor(b.alert)
				}
				ui.Box().Style(mygostyle.Width(3), mygostyle.AlignSelf(mygostyle.Stretch), mygostyle.Background(bar), mygostyle.Margin(0, size*0.25, 0, 0))
			}
			outer := min(b.embedAt, b.quote)
			if b.embed == 0 {
				outer = 0
			}
			for i := range outer {
				quoteBar(i)
			}
			marker := func() {
				if b.marker == "" {
					return
				}
				ms := size
				if b.footnote {
					ms = a.markdownSize(b)
				}
				var toggle func()
				if bind != nil && b.embed == 0 && (b.marker == "☐" || b.marker == "☑") {
					toggle = func() { a.toggleReadingTask(v, i) }
				}
				a.markdownMarker(b, ms, toggle)
			}
			// A note embedded as an item's text stands after its marker.
			title := b.kind == markdownEmbedTitle
			if title {
				marker()
			}
			for range b.embed {
				ui.Box().Style(mygostyle.Width(2), mygostyle.AlignSelf(mygostyle.Stretch), mygostyle.Background(p.accent.Alpha(0.7)), mygostyle.Margin(0, size, 0, 0))
			}
			for i := outer; i < b.quote; i++ {
				quoteBar(i)
			}
			if !title {
				marker()
			}

			align := b.align
			ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Padding(top, 0, bottom, 0), mygostyle.TextAlign(align)).Children(func() {
				switch b.kind {
				case markdownRule:
					ui.Box().Style(mygostyle.Height(2), mygostyle.Width(mygostyle.Percent(100)), mygostyle.Radius(1), mygostyle.Background(p.border), mygostyle.Margin(size*lh*0.375, 0))
				case markdownImageBlock:
					imageWidth := max(1, width-(b.offset+b.markerWidth)*size-float32(b.quote)*size)
					// Pictures next to each other, as badges, wrap
					// as words do.
					images := ui.Row().Style(mygostyle.Width(mygostyle.Percent(100)), mygostyle.Wrap(true), mygostyle.Gap(size*0.25))
					images.Style(mygostyle.Justify(align))
					images.Children(func() {
						for _, r := range b.runs {
							a.markdownImage(m, path, r, imageWidth)
						}
					})
				case markdownCodeBlock:
					if d := b.diagram; d != nil && d.err == "" && !m.sources[b.line] {
						a.markdownDiagram(v, b, size, max(1, width-(b.offset+b.markerWidth)*size-float32(b.quote)*size))
						break
					}
					a.markdownCodeCard(m, path, b, size, a.previewHits(m, i, -1, 0))
					if d := b.diagram; d != nil && d.err != "" {
						ui.Text(locales.MermaidCannotDraw(d.err)).Style(mygostyle.FontSize(size*0.85), mygostyle.TextColor(p.dangerFg), mygostyle.Margin(size*0.4, 0, 0, 0))
					}
				case markdownMathBlock:
					if f := b.formula; f != nil && f.err == "" && f.w > 0 {
						a.markdownMathBlock(b, size, max(1, width-(b.offset+b.markerWidth)*size-float32(b.quote)*size))
						break
					}
					a.markdownCodeCard(m, path, b, size, a.previewHits(m, i, -1, 0))
					if f := b.formula; f != nil {
						ui.Text(locales.MathCannotDraw(f.err)).Style(mygostyle.FontSize(size*0.85), mygostyle.TextColor(p.dangerFg), mygostyle.Margin(size*0.4, 0, 0, 0))
					}
				case markdownTable, markdownTableHeader:
					a.markdownTableRow(m, path, i, size, width, font)
				case markdownEmbedTitle:
					// The note's name, muted, which a click opens.
					file, heading := b.file, b.heading
					ui.Row().Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(size*0.35), mygostyle.Height(size*lh*0.9), mygostyle.Cursor(mygostyle.CursorPointer)).Unselectable().
						OnClick(func() {
							a.navLink(a.previewEditor(m), file, func() {
								if heading != "" {
									a.openMarkdownAt(file, heading)
								} else {
									a.openFile(file, true)
								}
							})
						}).
						Children(func() {
							ui.Icon(iconFileText).Style(mygostyle.FontSize(size*0.85), mygostyle.TextColor(p.faint))
							ui.Text(b.title).Style(mygostyle.FontSize(size*0.85), mygostyle.FontWeight(500), mygostyle.TextColor(p.muted), mygostyle.SingleLine(true))
						})
				case markdownAlertTitle:
					icon, title := markdownAlertHead(b.alert, b.word)
					if b.title != "" {
						title = b.title
					}
					col := a.markdownColor(b.alert)
					head := ui.Row().Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(size*0.45), mygostyle.Height(size*lh))
					if b.fold != 0 {
						// A click on the title of one that folds folds it, or
						// opens it, its chevron turning.
						doc, key, fold := v.doc, b.foldKey, b.fold
						head.Style(mygostyle.Cursor(mygostyle.CursorPointer)).Unselectable().OnClick(func() { a.toggleCallout(doc, key, fold) })
					}
					head.Children(func() {
						ui.Icon(icon).Style(mygostyle.FontSize(size*1.1), mygostyle.TextColor(col))
						ui.Text(title).Style(mygostyle.FontSize(size), mygostyle.FontWeight(600), mygostyle.TextColor(col), mygostyle.SingleLine(true))
						if b.fold != 0 {
							turn, turning := calloutTurn(v.doc, b.foldKey, calloutFolded(v.doc, b.foldKey, b.fold), ui.Current().Now())
							if turning {
								animationFrame()
							}
							ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size)).Style(mygostyle.NoShrink(true)).Draw(func(pt *ui.Painter, r ui.Rect) {
								drawChevron(pt, r, turn, col)
							})
						}
					})
				default:
					// Quotes and the smallest headings are muted, as on
					// GitHub; the text of an alert is not. The other
					// headings take the theme's color for them, as the
					// editor gives their lines.
					color := p.text
					// A note embedded in a quote reads as itself, but for its own.
					if b.quote > max(b.alertAt, outer) || b.kind == markdownHeading && b.level == 6 || b.footnote {
						color = p.muted
					} else if b.kind == markdownHeading {
						color = p.syntax[highlight.Heading]
					}
					if r := b.runs[0]; b.kind == markdownParagraph && len(b.runs) == 1 && r.image != "" && r.bitmap == nil {
						a.markdownNoImage(m, path, r, size, align)
						return
					}
					if b.fold != 0 {
						// A <details>' summary, after a chevron, which a
						// click folds what it sums up by, or opens it.
						doc, key, fold := v.doc, b.foldKey, b.fold
						ui.Row().Style(mygostyle.Width(mygostyle.Percent(100)), mygostyle.Align(mygostyle.Start), mygostyle.Justify(align), mygostyle.Gap(size*0.25), mygostyle.Cursor(mygostyle.CursorPointer)).Unselectable().
							OnClick(func() { a.toggleCallout(doc, key, fold) }).
							Children(func() {
								turn, turning := calloutTurn(doc, key, calloutFolded(doc, key, fold), ui.Current().Now())
								if turning {
									animationFrame()
								}
								ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size*lh)).Style(mygostyle.NoShrink(true)).Draw(func(pt *ui.Painter, r ui.Rect) {
									drawChevron(pt, r, turn, p.muted)
								})
								ui.Column().Style(mygostyle.Shrink(1), mygostyle.MinWidth(0)).Children(func() {
									a.markdownText(m, path, b.runs, a.markdownSize(b), color, false, align, a.previewHits(m, i, -1, 0))
								})
							})
						return
					}
					a.markdownText(m, path, b.runs, a.markdownSize(b), color, false, align, a.previewHits(m, i, -1, 0))
					if b.kind == markdownHeading && b.level <= 2 {
						// A hairline under the largest headings, as GitHub draws it.
						ui.Box().Style(mygostyle.Height(1), mygostyle.Width(mygostyle.Percent(100)), mygostyle.Background(p.border), mygostyle.Margin(size*0.4, 0, 0, 0))
					}
				}
			})
		})
	})
}

// markdownMarker is the marker of a list's item: a dot, a ring for a list
// inside another, a task's box, or a number.
func (a *app) markdownMarker(b markdownBlock, size float32, toggle func()) {
	p, lh := a.pal, a.settings.LineHeight
	switch b.marker {
	case "•":
		// A dot in the middle of the marker's room, a ring for a list
		// inside another, as GitHub draws them.
		d := size * 0.32
		ui.Box().Style(mygostyle.Width(size*b.markerWidth), mygostyle.Height(size*lh), mygostyle.Align(mygostyle.Center)).Children(func() {
			dot := ui.Box().Style(mygostyle.Width(d), mygostyle.Height(d), mygostyle.Radius(d/2), mygostyle.Margin((size*lh-d)/2, 0))
			if b.indent > 1 {
				dot.Style(mygostyle.BorderWidth(1.25), mygostyle.BorderColor(p.muted))
			} else {
				dot.Style(mygostyle.Background(p.muted))
			}
		})
	case "☐", "☑":
		// A task's box, in the middle of the marker's room as a dot is,
		// filled with the accent once done.
		d := size * 0.9
		ui.Box().Style(mygostyle.Width(size*b.markerWidth), mygostyle.Height(size*lh), mygostyle.Align(mygostyle.Center)).Children(func() {
			box := ui.Box().Style(mygostyle.Width(d), mygostyle.Height(d), mygostyle.Radius(3), mygostyle.Margin((size*lh-d)/2, 0), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center))
			if toggle != nil {
				// A click checks it, in the text too.
				box.Style(mygostyle.Cursor(mygostyle.CursorPointer)).Unselectable().OnClick(toggle)
			}
			if b.marker == "☑" {
				box.Style(mygostyle.Background(p.fill)).Children(func() {
					ui.Icon(iconCheck).Style(mygostyle.FontSize(d*0.8), mygostyle.TextColor(p.fillText))
				})
			} else {
				box.Style(mygostyle.BorderWidth(1.25), mygostyle.BorderColor(p.muted))
			}
		})
	default:
		// A list's number stays out of what is selected and copied.
		ui.Text(b.marker).Style(mygostyle.Width(size*b.markerWidth), mygostyle.TextColor(p.muted), mygostyle.FontSize(size), mygostyle.LineHeight(lh), mygostyle.TextAlign(mygostyle.End)).Unselectable()
	}
}
