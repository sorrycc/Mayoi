package main

import (
	"cmp"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mayoi/internal/bg"
	"mayoi/internal/git"
	"mayoi/locales"

	"github.com/egoist/mygo/ui"
)

// The comparisons of a file's text with another text: the clipboard, a
// version of the file Git keeps, or the file on disk. The other text is
// fixed and reads only; the file's own side is its document, edited in
// the diff as in its tab.

// compareWithClipboard compares the clipboard with the selection of the
// editor shown, or with all its text when nothing is selected.
func (a *app) compareWithClipboard() {
	d := a.activeEditor()
	if d == nil {
		return
	}
	clip := strings.ReplaceAll(a.services.ReadClipboard(), "\r\n", "\n")
	if clip == "" {
		a.fail("%s", locales.DiffClipboardEmpty())
		return
	}
	var b bufferComparison
	b.setText(0, locales.DiffClipboardName(), d.path, clip)
	lo, hi := min(d.sel[0], d.sel[1]), max(d.sel[0], d.sel[1])
	if lo != hi {
		b.setText(1, locales.DiffSelectionOf(d.name()), d.path, d.buf.Snapshot().Slice(lo, hi))
	} else {
		b.ids[1] = d.id
	}
	a.openBufferCompare(b, d.path)
}

// compareWithBranch asks for a branch, and compares the file of the
// editor shown as the branch has it with the file as it is.
func (a *app) compareWithBranch() {
	d := a.activeEditor()
	if d == nil || d.path == "" {
		return
	}
	ctx := a.repositoryForPath(d.path)
	if ctx.git.repo == nil {
		a.fail("%s", locales.DiffNotRepo())
		return
	}
	doc := d.document
	var branches []string
	ctx.gitRead(locales.BusyComparing(), func(r *git.Repo) (err error) {
		branches, err = r.Branches()
		return err
	}, func() {
		items := make([]pickItem, len(branches))
		for i, b := range branches {
			items[i] = pickItem{Label: b, current: b == ctx.branch()}
		}
		a.openPluginPicker(items, locales.DiffPickBranch(), func(i int) {
			if i >= 0 {
				a.compareDocWith(doc, branches[i], doc.path, branches[i])
			}
		})
	})
}

// compareWithRevision asks for a commit that changed the file of the
// editor shown, and compares the file as the commit left it with the
// file as it is.
func (a *app) compareWithRevision() {
	d := a.activeEditor()
	if d == nil || d.path == "" {
		return
	}
	ctx := a.repositoryForPath(d.path)
	if ctx.git.repo == nil {
		a.fail("%s", locales.DiffNotRepo())
		return
	}
	doc := d.document
	var commits []git.Commit
	var names map[string]string
	ctx.gitRead(locales.BusyComparing(), func(r *git.Repo) (err error) {
		commits, names, err = r.LogPath(doc.path, revisionsListed, false)
		return err
	}, func() {
		if len(commits) == 0 {
			a.fail("%s", locales.DiffNoRevisions(filepath.Base(doc.path)))
			return
		}
		now := time.Now()
		items := make([]pickItem, len(commits))
		for i, cm := range commits {
			items[i] = pickItem{Label: cm.Subject, Description: git.ShortHash(cm.Hash) + " · " + cm.Author + " · " + ago(cm.Time, now)}
		}
		a.openPluginPicker(items, locales.DiffPickRevision(), func(i int) {
			if i < 0 {
				return
			}
			cm := commits[i]
			at := doc.path
			if name := names[cm.Hash]; name != "" && ctx.git.repo != nil {
				at = ctx.git.repo.Abs(name)
			}
			a.compareDocWith(doc, cm.Hash, at, git.ShortHash(cm.Hash))
		})
	})
}

// revisionsListed is how many of a file's commits Compare with Revision
// offers, newest first.
const revisionsListed = 300

// compareWithLocal compares a file as a commit left it with the file as
// it is, opening the file first.
func (a *gitContext) compareWithLocal(cm git.Commit, path string) {
	at := cmp.Or(a.fileOf(cm.Hash), path)
	a.app.openFileAt(path, 0, true)
	d := a.app.activeEditor()
	if d == nil || !sameDocumentPath(d.path, path) {
		return
	}
	a.app.compareDocWith(d.document, cm.Hash, at, git.ShortHash(cm.Hash))
}

// compareDocWith compares a document with the file at path as revision
// rev has it, named label, once read.
func (a *app) compareDocWith(d *document, rev, path, label string) {
	ctx := a.repositoryForPath(d.path)
	if ctx.git.repo == nil {
		return
	}
	var text string
	var ok bool
	ctx.gitRead(locales.BusyComparing(), func(r *git.Repo) (err error) {
		text, ok, err = r.Show(rev, path)
		return err
	}, func() {
		if !ok {
			a.fail("%s", locales.DiffNoFileAt(filepath.Base(path), label))
			return
		}
		if a.docIndex(d.path) < 0 {
			return // closed meanwhile
		}
		var b bufferComparison
		b.setText(0, locales.DiffNameAt(filepath.Base(path), label), d.path, strings.ReplaceAll(text, "\r\n", "\n"))
		b.ids[1] = d.id
		a.openBufferCompare(b, d.path)
	})
}

// compareWithDisk compares the file on disk with its document, which has
// changes of its own the disk does not.
func (a *app) compareWithDisk(d *document) {
	path := d.path
	bg.Go(func() {
		defer recoverCrash()
		text, _, err := readWork(path)
		a.post(func() {
			if err != nil {
				a.fail("%s", errorLine(err))
				return
			}
			if a.docIndex(path) < 0 {
				return
			}
			var b bufferComparison
			b.setText(0, locales.DiffOnDiskName(filepath.Base(path)), path, text)
			b.ids[1] = d.id
			a.openBufferCompare(b, path)
		})
	})
}

// compareMenu is the Compare With submenu of an editor's menu.
func (a *app) compareMenu(m *ui.Menu, d *editor) {
	m.Separator()
	m.Submenu(locales.DiffCompareWithMenu(), func(m *ui.Menu) {
		m.Item(locales.DiffClipboardName()).OnClick(func() {
			a.post(a.compareWithClipboard)
		})
		inRepo := d.path != "" && a.repositoryForPath(d.path).git.repo != nil
		m.Item(locales.DiffBranchEllipsis()).Disabled(!inRepo).OnClick(func() {
			a.post(a.compareWithBranch)
		})
		m.Item(locales.DiffRevisionEllipsis()).Disabled(!inRepo).OnClick(func() {
			a.post(a.compareWithRevision)
		})
	})
}

// compareItems adds the Explorer's items that compare files to the menu
// of the row of path, of paths chosen, and reports whether it did: two
// files chosen compare with each other, one is chosen to compare, and
// one compares with the one chosen.
func (a *app) compareItems(m *ui.Menu, path string, paths []string) bool {
	if len(paths) == 2 {
		if a.isDir(paths[0]) || a.isDir(paths[1]) {
			return false
		}
		m.Item(locales.ExplorerCompareFiles()).OnClick(func() {
			a.post(func() { a.compareFiles(paths[0], paths[1]) })
		})
		return true
	}
	if len(paths) > 1 {
		return false
	}
	m.Item(locales.CommitSelectForCompare()).OnClick(func() {
		a.post(func() { a.compareSelected = path })
	})
	if sel := a.compareSelected; sel != "" && sel != path {
		m.Item(locales.ExplorerCompareWithSelected(filepath.Base(sel))).OnClick(func() {
			a.post(func() { a.compareFiles(sel, path) })
		})
	}
	return true
}

// isDir reports whether path is a folder, of the tree shown or on disk.
func (a *app) isDir(path string) bool {
	if a.tree != nil && a.tree.IsDir(path) {
		return true
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
