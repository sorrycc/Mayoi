package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/remote"
	"mayoi/internal/vfs"
	"mayoi/locales"
)

// A file or a folder of the explorer is renamed in its row, as in VS Code
// and Finder: Enter on macOS and F2 elsewhere, the row's menu, the
// keybinding and the command show its name in a text field there, the
// name before its extension selected. Enter keeps the name typed, as
// moving the focus away does, and Escape keeps the old one.

// treeRename is the name of a row of the explorer being edited.
type treeRename struct {
	// path is the file or folder renamed, draft the name typed, and err
	// why that name cannot be kept.
	path, draft, err string
	// fresh is set until the field shows, which then takes the focus and
	// selects the name; focused once it has had the focus, which it then
	// leaves only as editing ends.
	fresh, focused bool
	// errOpen keeps the message of err shown below the field.
	errOpen bool
}

// enterRenames is whether Enter renames the row chosen, as in Finder and
// in VS Code on macOS, where ⌘↓ keeps its file open; F2 renames it on
// every system, and Enter elsewhere keeps the file open.
var enterRenames = runtime.GOOS == "darwin"

// explorerShown reports whether the sidebar shows the explorer.
func (a *app) explorerShown() bool {
	return a.tree != nil && a.root != "" && !a.window.SidebarClosed && a.window.SidebarView == ""
}

// renameInTree edits the name of path in its row of the explorer, or asks
// for it in a dialog where the explorer cannot show it.
func (a *app) renameInTree(path string) {
	if !a.explorerShown() || !remote.Contains(a.root, path) || remote.Clean(path) == remote.Clean(a.root) {
		a.askRename(path)
		return
	}
	a.revealInTree(path)
	a.treeRename = &treeRename{path: path, draft: filepath.Base(path), fresh: true}
	a.invalidate()
}

// endTreeRename ends editing the name, keeping what was typed or not, and
// gives the explorer back the keyboard. A name kept that cannot be leaves
// the field open with why, unless the focus went elsewhere.
func (a *app) endTreeRename(keep, focusGone bool) {
	r := a.treeRename
	if r == nil {
		return
	}
	if keep {
		if msg := a.renameEntry(r.path, r.draft, !focusGone); msg != "" && !focusGone {
			r.err, r.errOpen = msg, true
			return
		}
	}
	a.treeRename = nil
	if !focusGone {
		a.focusFiles = true
	}
	a.invalidate()
}

// renameEntry renames path to name in its folder, and has the open
// documents and the explorer follow it; reselect chooses its row. It
// returns why the name cannot be kept, "" once renamed, or for the same
// name.
func (a *app) renameEntry(path, name string, reselect bool) string {
	name = strings.TrimSpace(name)
	if name == "" || hasSlash(name) {
		return locales.EnterNameNoSlashes()
	}
	to := remote.Join(remote.Dir(path), name)
	if to == path {
		return ""
	}
	if remote.Is(path) {
		go func() {
			err := vfs.Rename(path, to)
			a.post(func() {
				if err != nil {
					a.fail("%s", locales.FailRename(filepath.Base(path), err.Error()))
					return
				}
				a.renamed(path, to)
				a.renamedInTree(to, reselect)
			})
		}()
		return ""
	}
	// A name that differs only in case is the same file on a disk that
	// ignores case, which is renamed all the same.
	if fi, err := os.Lstat(to); err == nil {
		if same, err := os.Lstat(path); err != nil || !os.SameFile(fi, same) {
			return locales.NameExists()
		}
	}
	if err := os.Rename(path, to); err != nil {
		return err.Error()
	}
	a.renamed(path, to)
	a.renamedInTree(to, reselect)
	return ""
}

// renamedInTree shows the new name in the explorer at once, rather than
// once the folder's watcher tells, and chooses its row with reselect.
func (a *app) renamedInTree(to string, reselect bool) {
	if a.tree == nil || !remote.Contains(a.root, to) {
		return
	}
	a.tree.Refresh()
	a.indexRead.Invalidate()
	if reselect {
		a.selectInTree = to
	}
}

// treeRenameField shows the name of the row of r being edited, after the
// folders of a compact row that lead to it, in place of the row's label:
// it keeps the row's height and the place of its name. Enter keeps the
// name typed, as the focus leaving does, and Escape, or a press away from
// the message of a name that cannot be, the old one.
func (a *app) treeRenameField(r *treeRename, lead string) {
	p := a.pal
	if lead != "" {
		ui.Text(lead).Style(s.FontSize(13), s.SingleLine(true), s.Shrink(1), s.TextColor(p.muted))
	}
	ui.Keep(fmt.Sprintf("tree-rename-%p", r), func() ui.Element {
		// Where the label was, within the field's padding and border.
		const padY, padX = 2, 4
		draft := bound(&r.draft)
		in := ui.TextInputBase(draft)
		in.SetTextSelection(0, stemLen(r.draft))
		a.textKeys(in.Element).Key("tree-rename").AutoFocus().Style(s.FontSize(13), s.Grow(1), s.Shrink(1), s.MinWidth(40), s.Padding(padY, padX), s.Margin(-padY-1, 0, -padY-1, -padX-1), s.Radius(4), s.BorderWidth(1),
			frameStyle(func() s.Attr {
				p := a.pal
				edge := p.accent
				if r.err != "" {
					edge = p.dangerFg
				}
				return s.Of(s.Background(p.editor), s.BorderColor(edge), s.TextColor(p.text))
			})).
			Label(locales.RenameTitle()).Error(func() string { tick(); return r.err })
		r.fresh = false
		current := func() bool { return a.treeRename == r }
		in.OnFocus(func(on bool) {
			if on {
				r.focused = true
				return
			}
			if r.focused && current() {
				// The focus went elsewhere: the name typed is kept, if it
				// can be.
				a.post(func() { a.endTreeRename(true, true) })
			}
		})
		in.OnChange(func() { r.err, r.errOpen = "", false })
		in.OnSubmit(func() {
			if current() {
				a.post(func() { a.endTreeRename(true, false) })
			}
		})
		in.OnShortcut(0, ui.KeyEscape, func() {
			if current() {
				a.post(func() { a.endTreeRename(false, false) })
			}
		})
		errOpen := bound(&r.errOpen)
		ui.Watch(errOpen.Get, func(open, was bool) {
			if was && !open && r.err != "" && current() {
				// Escape, or a press elsewhere: the old name stays.
				a.post(func() { a.endTreeRename(false, false) })
			}
		})
		ui.PopoverBase(in.Element, errOpen, func(panel ui.Element) {
			panel.Style(s.Margin(2, 0, 0, 0), s.Padding(4, 8), s.Radius(4), s.MaxWidth(320), s.BorderWidth(1),
				frameStyle(func() s.Attr { return s.Of(s.Background(a.pal.editor), s.BorderColor(a.pal.dangerFg)) })).
				Children(func() {
					ui.Text(func() string { tick(); return r.err }).Style(s.FontSize(12), s.TextColor(follow(func() s.Color { return a.pal.dangerFg })))
				})
		})
		return in.Element
	})
}

// stemLen is the length in runes of name before its extension, as Finder
// selects it to rename: all of it for a name with none, or one that
// starts with its dot.
func stemLen(name string) int {
	n := len([]rune(name))
	if ext := filepath.Ext(name); ext != "" && ext != name {
		n -= len([]rune(ext))
	}
	return n
}
