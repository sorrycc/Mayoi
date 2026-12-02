package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"mayoi/internal/gitmarks"
	"mayoi/internal/highlight"
	"mayoi/internal/plugin"
	"mayoi/internal/settings"
	"mayoi/internal/vfs"
	"mayoi/locales"
)

// maxOpenBytes is the largest file the editor opens.
const maxOpenBytes = 64 << 20

// maxLineBytes is the longest line the editor opens: a line is laid out
// whole, and one of a minified bundle or source map would take
// gigabytes and the main thread.
const maxLineBytes = 64 << 10

var (
	errBinary   = errors.New("binary file")
	errLongLine = errors.New("line too long")
)

// document is a file open in the editor: its text, and what follows from
// the text alone. Each tab that shows it has an editor of its own.
type document struct {
	outputOwner, outputKey string

	pastedLanguage bool // inferred by paste, cleared when the buffer becomes empty

	language      string // explicit language, reset when saved under a new path
	languageOwner string // retain the selected declaration across plugin reloads
	lexerOwner    *plugin.Plugin
	lenses        []codeLensBatch
	id            int
	path          string // absolute; "" for an untitled document
	title         string // an untitled document's name
	// number is the number of an untitled document's name, and kept the
	// file that keeps its text as the app quits, of version keptVersion.
	number int
	// markdown is set on an untitled document a preview command was run
	// on, which shows it as Markdown until a name it is saved as decides.
	markdown    bool
	kept        string
	keptVersion uint64
	buf         *ui.TextBuffer
	// headings are the outline of a Markdown document's headings, which
	// its breadcrumbs show.
	headings headingOutline
	// live is the document's Live Preview, nil until an editor shows it
	// so.
	live *liveState
	// folds are the callouts that fold, [!faq]- or [!faq]+, folded or
	// opened by a click, by their marker lines, as both Live Preview and
	// the Reading view show them; foldKey is the one folded or opened
	// last, at foldAt, from which its chevron turns, foldNow set until
	// a frame notes when.
	folds map[string]bool
	// foldScan holds the runs of lines the text folds as code.
	foldScan foldScan
	foldKey  string
	foldAt   time.Time
	foldNow  bool
	saved    uint64 // the buffer's version on disk
	// savedSnap is the text on disk, which undoing back to makes the
	// document clean again.
	savedSnap ui.TextSnapshot
	crlf      bool // saved with CRLF line endings
	// encoding is the one the file is written in, nil for UTF-8.
	encoding *textEncoding
	// longLine is the first line, from 1, of the text longer than
	// maxLineBytes, 0 for none. Only a file of JSON Lines has one: its
	// table shows it, and in place of its source the editor says why not.
	longLine int
	// log is the file read in windows, too large to hold whole: the
	// buffer holds a window of it, which the app moves. logProgress is
	// how much of a file too big for the usual read has been read, 0 to
	// 1, 0 when none is being read; the loading view shows it as a bar.
	// logStop stops the read under way, closed as the document closes;
	// logSwap says a read under way keeps the text it has — a reload of
	// a clean whole-file document — rather than show the loading view;
	// logLongLine says the read was asked for by a line too long for the
	// usual read, so a file too small to read whole keeps the editor's
	// guard instead.
	log         *logDoc
	logProgress float32
	logStop     chan struct{}
	logSwap     bool
	// logLongLine says the whole-file read under way was asked for by a
	// line too long for the usual read, so a file too small to read
	// whole keeps the editor's guard instead. logRevert says it was
	// asked for by a revert: the file's text takes the document's
	// changes, so the read installs even over a dirty document, and the
	// view locks until it lands.
	logLongLine bool
	logRevert   bool
	// logWhole says the document was read by the whole-file path, for a
	// file over the log threshold: its text is the whole file.
	logWhole bool
	diskCRLF bool     // the file on disk has CRLF line endings
	trimmed  trimSeen // the text last found without trailing whitespace
	hl       *highlight.Highlighter
	indent   indentStyle
	hist     history
	git      gitmarks.Marks
	// marks are vim mode's marks in the text, which move with its edits:
	// those of m, and ' for where the cursor jumped from. changed is where
	// the last change was, the mark . of vim. tracked are offsets that a
	// command of many steps, as :g, follows the lines of, and navs the
	// places of Go Back's history in the text.
	marks   map[rune]int
	changed int
	tracked []int
	navs    []*navPlace

	// widest is the longest line in columns seen, which sizes the text
	// area's width; widestVersion is the version it was last measured at
	// in full.
	widest        int
	widestVersion uint64
	diskGone      bool // the file was removed from the disk
	diskTold      bool // a toast said the file changed on disk under changes of its own
	autoSave      autoSave

	// sync is where the document is in reading and writing its file, and
	// loadErr why it could not be read. Until it is read the
	// document is read-only, as while offline, while its host is not
	// connected. stamp is what stat said of the file as it was last read
	// or written, and restored is set for a tab of the last session.
	sync              syncState
	loadErr           error
	localQueued       bool
	readingAt         time.Time // when its tab first showed it reading
	readWaits         []func()  // what waits for the read under way to end
	stamp             *fileStamp
	offline, restored bool
	// waiters are the saves the write under way answers, or the question
	// of a conflict; queued those asked for since, which the next write
	// answers.
	waiters, queued []saveWaiter

	// views are the editors that show the document, and typist the one
	// that has the keyboard, or had it last, whose typing its is.
	views  []*editor
	typist *editor
}

// editor is a document as a tab shows it: its selection, its place, and
// what is painted around its text. The editors of a document share its
// text and its undo history, so that a file shows in several columns.
type editor struct {
	*document
	bufferDiff bool // synthetic compare editors do not keep a closed source alive
	// cmds are edits asked for by keys and menus, which the next frame
	// makes, once the editor has its selection.
	cmds []func(d *editor)
	deco decorations
	// closers are the offsets of the closing brackets and quotes the
	// editor put after the caret, which typing them steps over.
	closers []int
	// Numbered ranges must survive edits across frames, separately for each view.
	snippet *snippetSession
	// sticky are the lines stuck at the top of the editor in the last
	// frame, which a click goes to.
	sticky []int
	// defClick is set while a Cmd-click, which goes to a definition as it
	// is let go, is held.
	defClick bool
	// defProbe is where the pointer was when defFound was found: that a
	// name is there, which a Cmd-click goes to the definition of.
	defProbe restProbe
	defFound bool
	scopes   scopeCache
	// folding is the runs of lines the editor folded.
	folding foldView
	// win is the text of the lines around the view, of version winVersion,
	// which the decorations and the scopes read their lines from.
	win        *lineWindow
	winVersion uint64
	colors     colorCache
	// measured is the text and the lines in view whose widths the editor
	// last took into widest.
	measured struct {
		version     uint64
		first, last int
	}
	selShape selectionShape
	stuck    stickyCache
	overview overview

	// landing is whether the jump asked for lights up the line it lands
	// on, which landLine is, from landAt.
	landing  bool
	landLine int
	landAt   time.Time

	vscroll ui.ScrollState // the text area's
	hscroll ui.ScrollState // the container that scrolls it sideways
	// lines is where the text area lays out the lines, while it wraps
	// them.
	lines ui.TextLines
	// wrap is the tab's own choice to wrap its lines or not, made while
	// the settings' WordWrap was of generation wrapGen; nil to follow it.
	wrap    *bool
	wrapGen int
	// rows are where the lines in view wrap, as the last frame laid them
	// out.
	rows wrapRows

	caret int     // the caret's rune offset in the last frame
	textX float32 // where the text starts in the view, in the last frame
	sel   [2]int  // the selection in the last frame
	// logSel is a selection of a log document's text asked for, in runes
	// of the whole text rather than the window: the window moves to it
	// and the frame's own selection takes its place.
	logSel *[2]int64
	// cursors are the selections besides sel, which edit with it, sorted
	// and apart, nil while there is one (multicursor.go). goal is the
	// column moves up and down keep for sel while it is goalSel; column
	// is the rectangle a column selection grows, added the carets Add
	// Cursor Above or Below added in a row, and mdrag a press that adds
	// a caret or selects a column. matchWhole is the text Add Next
	// Occurrence matches as a whole word, as it started from a caret.
	cursors    []cursor
	goal       int
	goalSel    [2]int
	column     *columnSel
	added      *addRun
	mdrag      *multiDrag
	matchWhole string
	// composing is whether an input method composed in the text area in
	// the last frame; held is set while what was typed at sel waits for
	// it, from heldSel, to be typed at the others.
	composing     bool
	held          bool
	heldSel       [2]int
	selecting     bool          // the pointer is dragging a text selection
	reviewSource  *editorReview // source layout while writing an inline review
	releaseReview func()        // keep a draft before any editor release path
	reviewHover   int           // the source line under the pointer, or -1
	caretSeen     bool
	// pending is a selection the app asked for, which the next frame
	// makes, scrolling the editor to it, nearer its top when center is
	// set (selectRange).
	pending *[2]int
	center  bool
	// quiet has the next frame make the pending selection without
	// scrolling to it, as selecting all does.
	quiet bool
	// typedSel has the next frame make the pending selection as typing moves
	// the caret, as closing a bracket typed does: the view follows it as
	// it follows typing, not as it goes to a selection asked for.
	typedSel bool
	// areaInput is whether the text area took input since the frame read
	// its selection, which may have moved it.
	areaInput bool
	// Suggestions wait until the area has updated its caret after observed typing.
	completionTyped bool
	// version is the version of the text the editor showed last.
	version uint64
	// resync has the next frame give the text area the selection, which
	// an edit made in another editor moved, without scrolling to it.
	resync bool
	// parked is where the text area's caret waits, in view, while the
	// selection is out of view and the keyboard elsewhere, -1 otherwise:
	// the area scrolls to its caret when its text changes under it.
	parked int
	// hidden is set while another tab shows in the editor's place, and
	// hiddenY is where it was scrolled then. hiddenAt is the start of the
	// line at the top then, which moves with the edits made since, and
	// hiddenOff where that line showed, which a new text area, whose
	// rows' heights are estimates, puts it back at; hiddenPlaced tells
	// they are known, unlike for a tab restored out of sight.
	hidden       bool
	hiddenY      float32
	hiddenAt     int
	hiddenOff    float32
	hiddenPlaced bool
	// focusNext repeats a focus request after a hidden editor is built again.
	focusNext bool
	// pressing is set while a pointer button pressed on the text is down.
	pressing bool
	// lateLine is the line to keep at the top, at lateY, for the next frame
	// to show the edits made after this one's text was read, -1 for none.
	lateLine int
	lateY    float32
	// areaCol is the column whose last build, areaBuild, made the editor's
	// text area, shown or kept out of sight, and areaKept tells that the
	// area showing is the one that build made, not a new one. seenBuild
	// is the last build that showed it.
	areaCol              *column
	areaBuild, seenBuild int
	areaKept             bool
	// shownFrame is the frame the editor came back in sight, and
	// coverFrame one that covers it as its new text area scrolls to its
	// selection, not knowing where it is.
	shownFrame, coverFrame int
	// lastView is where the editor showed last.
	lastView ui.Rect
	// reloaded is where the file read again last changed the text, which
	// the next frame keeps the line at the top of the view on.
	reloaded *reloadShift
	// pinFrame is the frame that gave the text area a selection the view
	// is not to follow, 0 for none, and pinY where the editor was scrolled
	// then, which the frame after puts back.
	pinFrame int
	pinY     float32
	// preview shows a rendered document in the editor's place,
	// nil while it shows the text.
	preview *viewer
	// live shows a Markdown document's text as Live Preview, styled as it
	// reads, rather than as its source; liveHits are the tasks' boxes the
	// last frame drew, by where they show in the text area, and liveAt
	// where the area showed, and livePane the blocks it drew.
	live     bool
	liveHits []liveHit
	liveAt   ui.Point
	livePane livePane
	// liveBox is the task's box the pointer is over, as its rune plus
	// one, 0 for none.
	liveBox int
	// liveCell is the cell of a table Live Preview edits in place.
	liveCell liveCell
	// liveScroll is how far the next frame scrolls, as Live Preview's
	// last asked.
	liveScroll float32
	// liveMenu is the table and its cell the menu of a cell opened on.
	liveMenu liveTableTarget
	// liveRanges and liveObjects are the ranges and the objects of Live
	// Preview's last frame, kept for the next to fill again.
	liveRanges  []ui.TextRange
	liveObjects map[int]liveDrawn
	// liveLines are the lines the caret's marks showed on in the last
	// frame, liveLinesWas those before, and liveRevealAt when the caret
	// came to them, from which the marks there fade in.
	liveLines, liveLinesWas [2]int
	liveRevealAt            time.Time
	// liveTicked is the rune of the [ of the task whose box was checked
	// or unchecked last, tickNow set until a frame notes when, liveTickAt.
	liveTicked int
	tickNow    bool
	liveTickAt time.Time
	// liveMarker is the bullet whose mark showed first in the last frame,
	// as its rune plus one, 0 for none, liveMarkerWas the one before it,
	// and liveMarkerAt when it changed, from which one fades into the
	// other.
	liveMarker, liveMarkerWas int
	liveMarkerAt              time.Time
	// liveHover is the link the pointer is over, as the rune its text
	// starts at plus one, 0 for none, liveHoverWas the one before it, and
	// liveHoverAt when it changed, from which the underline of one fills
	// in and the other's fades.
	liveHover, liveHoverWas int
	liveHoverAt             time.Time
	// liveLink is the runes of the whole link the pointer is over, its
	// marks with its text, which a click opens while they are hidden, and
	// liveLinkPress the one pressed, which opens as it is let go over it.
	liveLink, liveLinkPress [2]int
	// shownMode is how the editor showed its document in the last frame,
	// as markdownMode says, and modeAt when that last changed, from which
	// the view fades in; modeSeen is set once it showed.
	shownMode string
	modeSeen  bool
	modeAt    time.Time
	// gutterW is how wide the line numbers were in the last frame; peek
	// the first line of the hunk whose box shows under it, -1 for none.
	gutterW float32
	peek    int
	blame   blameState
	vim     vimState
	// vimShown are the matches of vim's search the editor highlighted last.
	vimShown vimShownMatches
	// restoreTab is where a tab of the last session was, which a file
	// takes once it is read.
	restoreTab *settings.Tab
	// loadedTarget belongs to this view, never to whichever tab is active
	// when the read finishes. A later navigation replaces the older target.
	loadedTarget func(*editor)
}

// newEditor makes an editor of doc, its caret at the start.
func newEditor(doc *document) *editor {
	d := &editor{document: doc, parked: -1, peek: -1, lateLine: -1, version: doc.buf.Version()}
	doc.views = append(doc.views, d)
	if doc.typist == nil {
		doc.typist = d
	}
	return d
}

// release takes the editor from its document, as its tab closes.
func (d *editor) release() {
	if d.releaseReview != nil {
		d.releaseReview()
	}
	doc := d.document
	doc.views = slices.DeleteFunc(doc.views, func(o *editor) bool { return o == d })
	if doc.typist == d {
		doc.typist = nil
		if len(doc.views) > 0 {
			doc.typist = doc.views[0]
		}
	}
}

func (d *document) sourceViews() int {
	count := 0
	for _, ed := range d.views {
		if !ed.bufferDiff {
			count++
		}
	}
	return count
}

// main returns the editor that edits of the document as a whole are
// made in, as reloading it from the disk: the one typed in last.
func (d *document) main() *editor {
	if d.typist == nil && len(d.views) > 0 {
		return d.views[0]
	}
	return d.typist
}

func (d *document) name() string {
	if d.path == "" {
		return d.title
	}
	return filepath.Base(d.path)
}

// dirty reports whether the document has changes not on disk. An untitled
// document that started empty is clean whenever it is empty again, however
// it got there, so closing it asks nothing. A log document's edits are the
// replacements it keeps over the file's own text.
func (d *document) dirty() bool {
	if d.log != nil {
		return d.log.hasEdits() || d.crlf != d.diskCRLF
	}
	snap := d.buf.Snapshot()
	if d.path == "" && d.savedSnap.Len() == 0 && snap.Len() == 0 {
		return d.crlf != d.diskCRLF
	}
	return snap.Version() != d.saved || d.crlf != d.diskCRLF
}

// unread reports whether the text of a document is not read yet,
// or could not be. A read that keeps the text it has — a reload — is
// not unread: the text stays until the new one is in.
func (d *document) unread() bool {
	return d.sync == syncLoading && !d.logSwap || d.sync == syncLoadFailed
}

// locked reports whether the document cannot be edited: its file
// is not read, or its host not connected.
func (d *document) locked() bool { return d.unread() || d.offline }

// stopLogLoad stops the whole-file read under way, if there is one.
func (d *document) stopLogLoad() {
	if d.logStop != nil {
		close(d.logStop)
		d.logStop = nil
	}
}

// lspTooBig reports whether a document's text is more than a language
// server is sent: one read in windows, or one whole past the usual cap.
func (d *document) lspTooBig() bool {
	return d.log != nil || d.buf.ByteLen() > maxOpenBytes
}

// readDocument reads a file into a document.
func readDocument(id int, path string, notify func()) (*document, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxOpenBytes {
		return nil, errors.New(locales.ErrTooLarge())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	data, enc, err := decodeFile(data)
	if err != nil {
		return nil, err
	}
	crlf := bytes.Contains(data, []byte("\r\n"))
	if crlf {
		data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	}
	d := newDocument(id, path, string(data), highlight.New(highlight.Lexer(path), notify))
	d.crlf, d.diskCRLF = crlf, crlf
	d.encoding = enc
	return d, nil
}

// newDocument makes a document of text, clean, with the indentation its
// lines use.
func newDocument(id int, path, text string, hl *highlight.Highlighter) *document {
	d := &document{id: id, path: path, buf: ui.NewTextBuffer(text), hl: hl}
	d.markSaved()
	d.indent = detectIndent(d.buf.Snapshot(), path)
	d.measureWidest()
	return d
}

// isBinary reports whether data looks like something other than text: a
// NUL byte, or invalid UTF-8, in its first 8 KB.
func isBinary(data []byte) bool {
	head := data[:min(len(data), 8000)]
	if bytes.IndexByte(head, 0) >= 0 {
		return true
	}
	if len(head) < len(data) && len(head) > 0 {
		// A rune cut at the end of the head is not invalid.
		i := len(head) - 1
		for i > 0 && !utf8.RuneStart(head[i]) && len(head)-i < utf8.UTFMax {
			i--
		}
		if !utf8.FullRune(head[i:]) {
			head = head[:i]
		}
	}
	return !utf8.Valid(head)
}

// longLineOf returns the first line of data, from 1, longer than
// maxLineBytes, 0 for none.
func longLineOf(data []byte) int {
	line := 1
	for len(data) > maxLineBytes {
		i := bytes.IndexByte(data[:maxLineBytes+1], '\n')
		if i < 0 {
			return line
		}
		line++
		data = data[i+1:]
	}
	return 0
}

// hasLongLine reports whether a line of data is longer than maxLineBytes.
func hasLongLine(data []byte) bool { return longLineOf(data) > 0 }

// save writes the document to its path, beside it first and renamed, so
// that a failure keeps the old file.
func (d *document) save() error {
	snap, data, err := d.encode()
	if err != nil {
		return err
	}
	info, err := vfs.WriteFile(d.path, data, 0o644)
	if err != nil {
		return err
	}
	d.stamp = stampOf(info) // the file is as this wrote it: no reload of it
	d.wrote(snap, d.crlf)
	return nil
}

// encode returns the text to save and the bytes of it, with the line
// endings and in the encoding of the document.
func (d *document) encode() (ui.TextSnapshot, []byte, error) {
	snap := d.buf.Snapshot()
	var b bytes.Buffer
	b.Grow(snap.ByteLen())
	snap.WriteTo(&b)
	data := b.Bytes()
	if d.crlf {
		data = bytes.ReplaceAll(data, []byte("\n"), []byte("\r\n"))
	}
	data, err := encodeText(data, d.encoding)
	return snap, data, err
}

// wrote marks the text snap, with line endings crlf, the file's.
func (d *document) wrote(snap ui.TextSnapshot, crlf bool) {
	d.savedSnap, d.saved = snap, snap.Version()
	d.diskTold = false
	d.diskCRLF = crlf
}

// measureWidest measures the longest line of the whole document.
func (d *document) measureWidest() {
	snap := d.buf.Snapshot()
	w := &widthCounter{}
	snap.WriteTo(w)
	d.widest = max(w.widest, w.col)
	d.widestVersion = snap.Version()
}

// widthCounter finds the longest line, in columns, of what is written to
// it.
type widthCounter struct{ col, widest int }

func (w *widthCounter) Write(p []byte) (int, error) {
	for i := 0; i < len(p); {
		c := p[i]
		switch {
		case c == '\n':
			w.widest = max(w.widest, w.col)
			w.col = 0
			i++
		case c == '\t':
			w.col += tabWidth() - w.col%tabWidth()
			i++
		case c < utf8.RuneSelf:
			w.col++
			i++
		default:
			_, n := utf8.DecodeRune(p[i:])
			w.col++
			i += n
		}
	}
	return len(p), nil
}

// columns returns how many columns s takes, with tabs to the next stop.
func columns(s string) int {
	col := 0
	for _, r := range s {
		if r == '\t' {
			col += tabWidth() - col%tabWidth()
		} else {
			col++
		}
	}
	return col
}

// areaShown reports whether the build before this one made the editor's
// text area in col: its state lives on as this build makes it there again.
func (d *editor) areaShown(a *app, col *column) bool {
	return d.areaCol == col && d.areaBuild == a.builds-1 && d.longLine == 0
}

// editedAt returns the line of the caret an edit asked for, if one did.
func (d *editor) editedAt(snap ui.TextSnapshot) (int, bool) {
	if d.pending == nil {
		return 0, false
	}
	return snap.LineAt(min(d.pending[1], snap.Len())), true
}

// selectRange selects runes start up to end in the next frame, and
// scrolls the editor to show them, nearer its top than its bottom when
// center is set or they are out of view.
func (d *editor) selectRange(start, end int, center bool) {
	d.pending, d.center, d.typedSel = &[2]int{start, end}, center, false
}

// landFor is how long the line a jump lands on stays lit.
const landFor = 650 * time.Millisecond

// lightLanding has the line the selection asked for lands on light up,
// and fade, as the editor gets there: a jump from elsewhere, as going to
// a line or to a match of a search, shows where it went.
func (d *editor) lightLanding() { d.landing = true }
