package main

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"

	"mayoi/internal/git"
	"mayoi/internal/remote"
)

// maxClosed is how many closed tabs the window remembers.
const maxClosed = 30

// closedTab is a tab closed, as ⇧⌘T opens it again: a file, an image or a
// terminal, where it was, and where an editor was in its text.
type closedTab struct {
	path string // the file or image; "" for a terminal
	// termDir is the folder a terminal's shell was last in, as it told
	// the terminal or herdr-core told after, termStart the one it started
	// in, termName what the user renamed it to, and termID its id, which
	// herdr-core's answer finds it by.
	termDir, termStart, termName string
	termID                       int
	col, at                      int // the column's id and the tab's place there
	// colAt and weight are the column's place among the columns and its
	// share of their width, to make it again once it is gone.
	colAt   int
	weight  float32
	preview bool // a document showed as a rendered preview
	// diff is set for the tab of the changes, laid out as layout; full is
	// set for every unchanged line shown.
	diff, full bool
	layout     diffLayout
	// commit is the commit whose changes the tab showed, "" for those of
	// the work tree.
	commit  string
	sel     [2]int
	caret   int
	x, y    float32
	wrap    *bool
	wrapGen int
}

// rememberClosed keeps a tab about to close, to open again. An untitled
// document's tab is not kept: its text goes with it.
func (a *app) rememberClosed(t *colTab) {
	col, i := a.locate(t)
	if col == nil {
		return
	}
	c := closedTab{col: col.id, at: i, colAt: slices.Index(a.cols, col), weight: col.weight}
	switch {
	case t.term != nil:
		s := t.term
		c.termDir, c.termStart, c.termName, c.termID = sessionDir(s), s.dir, s.name, s.id
	case t.diff != nil && t.diff.commit.pending():
		return // a pull request still read opens again from GitHub
	case t.diff != nil:
	case t.path() == "":
		return
	default:
		c.path = t.path()
	}
	if v := t.diff; v != nil {
		c.diff, c.layout, c.full = true, v.layout, v.full
		if v.commit != nil {
			c.commit = v.commit.key()
		}
		c.y, c.wrap, c.wrapGen = v.scroll.Y, v.wrap, v.wrapGen
	}
	if ed := t.ed; ed != nil {
		c.preview = ed.preview != nil
		c.sel, c.caret = ed.sel, ed.caret
		c.x, c.y = ed.hscroll.X, ed.vscroll.Y
		c.wrap, c.wrapGen = ed.wrap, ed.wrapGen
	}
	a.closed = append(a.closed, c)
	if len(a.closed) > maxClosed {
		a.closed = slices.Delete(a.closed, 0, len(a.closed)-maxClosed)
	}
}

// closedDir is the folder a closed terminal opens again in: the one its
// shell was last in, or where it started when it told none. Of this
// machine, one gone from the disk gives way to the nearest folder above it
// still there, and none to fallback. A host's is taken as it is, its
// shell going home from a folder gone, as asking the host would wait.
func closedDir(c closedTab, fallback string) string {
	dir := cmp.Or(c.termDir, c.termStart)
	if dir == "" || remote.Is(dir) {
		return cmp.Or(dir, fallback)
	}
	for {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			return fallback
		}
		dir = up
	}
}

// setClosedDir takes the folder herdr-core says the shell of the closed
// terminal id was last in.
func (a *app) setClosedDir(id int, dir string) {
	for i := range a.closed {
		if c := &a.closed[i]; c.termID == id {
			c.termDir = shellDir(c.termStart, dir)
		}
	}
}

// reopenClosed opens the tab closed last again, in its column and place,
// making the column again where it was when its last tab closed. Files
// gone from the disk are passed over.
func (a *app) reopenClosed() {
	for len(a.closed) > 0 {
		c := a.closed[len(a.closed)-1]
		a.closed = a.closed[:len(a.closed)-1]
		col, made := a.closedColumn(c)
		if c.diff {
			other, i := a.changesTab()
			if c.commit != "" {
				other, i = a.commitTab(c.commit)
			}
			if other != nil {
				a.dropColumn(col, made)
				a.activate(other, i, true)
				return
			}
			v := newDiffView(c.layout)
			if c.commit != "" {
				v = newCommitView(c.layout, c.commit, git.Commit{})
			}
			v.scroll.Y, v.full, v.wrap, v.wrapGen = c.y, c.full, c.wrap, c.wrapGen
			at := min(max(c.at, 0), len(col.tabs))
			at = a.addTab(col, at, &colTab{diff: v})
			a.activate(col, at, true)
			return
		}
		if c.path == "" {
			// A new shell, in the folder the old one was last in.
			if s := a.startTerminal(closedDir(c, a.workDir())); a.terminalTab(col, c.at, s, true) {
				s.name = c.termName
				return
			}
			a.dropColumn(col, made)
			continue
		}
		if _, err := os.Stat(c.path); err != nil && !remote.Is(c.path) {
			a.dropColumn(col, made)
			continue
		}
		n := len(col.tabs)
		// A file shown already keeps the preview it has; a fresh open is
		// text first, its saved preview restored below.
		if col.showingFile(c.path) < 0 {
			a.openText(func() { a.openFileIn(col, c.at, c.path, true) })
		} else {
			a.openFileIn(col, c.at, c.path, true)
		}
		if len(col.tabs) == n {
			a.dropColumn(col, made)
			// The column showed it already, or it could not open.
			return
		}
		if ed := col.tab().ed; ed != nil {
			restore := func(ed *editor) {
				ed.sel, ed.caret = c.sel, c.caret
				ed.vscroll.Y, ed.hscroll.X = c.y, c.x
				if ed.hidden {
					ed.hiddenY, ed.hiddenPlaced = c.y, false
				}
				ed.wrap, ed.wrapGen = c.wrap, c.wrapGen
				a.setPreview(ed, c.preview)
			}
			if ed.unread() {
				if c.preview && isHTML(ed.document) {
					// A page's preview takes its file from the disk, not
					// the text, which may be refused, as for a line too
					// long for the editor.
					a.setPreview(ed, true)
				}
				ed.loadedTarget = restore
			} else {
				restore(ed)
			}
			a.focusTab(col.tab())
		}
		return
	}
}

// closedColumn returns the column a closed tab goes back to: its own, or
// one made again in its place when it went with its last tab, which the
// other tabs closed from it go back to too. made reports the latter.
func (a *app) closedColumn(c closedTab) (col *column, made bool) {
	if i := slices.IndexFunc(a.cols, func(k *column) bool { return k.id == c.col }); i >= 0 {
		return a.cols[i], false
	}
	if c.colAt < 0 || len(a.cols) == 1 && len(a.cols[0].tabs) == 0 {
		// The window's only column is empty: it takes the column's place.
		col = a.column()
	} else {
		col = a.newColumn()
		col.weight = c.weight
		// Where it was among the columns as they read: before the one in
		// its place now, or after the last.
		if at := min(c.colAt, len(a.cols)); at < len(a.cols) {
			a.placeColumn(col, a.cols[at], false)
		} else {
			a.placeColumn(col, a.cols[len(a.cols)-1], true)
		}
		made = true
	}
	for i := range a.closed {
		if a.closed[i].col == c.col {
			a.closed[i].col = col.id
		}
	}
	return col, made
}

// dropColumn takes away a column made again for a tab that did not open.
func (a *app) dropColumn(col *column, made bool) {
	if made && len(col.tabs) == 0 {
		a.removeColumn(col)
	}
}
