package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"mayoi/internal/bg"
	"mayoi/internal/git"
	"mayoi/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// commitTree is the panel of the files of a commit's tab, beside its
// diff: a tree of their folders, or a list by path, as source control
// shows the changes. A file chosen scrolls the diff to it, and the file
// at the top of the diff is the one chosen as it scrolls.
type commitTree struct {
	list listState
	row  int
	// closed are the folders closed, by path; gen counts the changes of
	// the files and of the folders closed, and rowsOf and rowsTree are
	// what the rows were made for.
	closed   map[string]bool
	gen      int
	rows     []commitTreeRow
	rowsOf   int
	rowsTree bool
	built    bool
	// top is the file at the top of the diff, nil for none, and shown
	// the one the list last chose for it.
	top, shown *diffFile
}

// commitTreeRow is a row of the panel: a folder's, or a file of the
// diff's.
type commitTreeRow struct {
	treeRow
	file *diffFile
}

// commitFilesLeast is how narrow the panel of a commit's files may be,
// and diffLeast how narrow the diff beside it: a tab narrower than both
// shows no panel.
const (
	commitFilesLeast = 140
	diffLeast        = 240
)

// showsCommitFiles reports whether a diff shows the panel of its files:
// a commit's, once it has files, when the panel is open and the diff is
// not filtering them to the history's paths.
func (a *app) showsCommitFiles(v *diffView) bool {
	return v.commit != nil && len(v.files) > 0 && !v.only && a.window.CommitFilesOpen
}

// toggleCommitFiles shows the panel of the files of commits' tabs, or
// hides it.
func (a *app) toggleCommitFiles() {
	a.window.CommitFilesOpen = !a.window.CommitFilesOpen
	a.settings.Changed()
}

// diffViewUI shows a diff, with the panel of its files beside it when it
// is a commit's.
func (a *app) diffViewUI(v *diffView) {
	if cm := v.commit; cm != nil && cm.pr != nil {
		a.prViewUI(v)
		return
	}
	a.diffBodyUI(v)
}

// diffBodyUI is a diff with the panel of its files beside it when it is a
// commit's.
func (a *app) diffBodyUI(v *diffView) {
	if !a.showsCommitFiles(v) {
		a.diffPaneUI(v)
		return
	}
	row := ui.Row().Key("diff-files").Style(style.Width(style.Fill), style.Height(style.Fill))
	width := row.Bounds().W
	if width > 0 && width < commitFilesLeast+diffLeast {
		row.Children(func() { a.diffPaneUI(v) })
		return
	}
	row.Children(func() {
		ui.Box().Key("diff-main").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(style.Fill)).Children(func() { a.diffPaneUI(v) })
		a.commitFilesUI(v, width)
	})
}

// commitTreeRows returns the rows of the panel of a diff's files, made
// again only when the files, the folders closed or the layout change.
func (a *app) commitTreeRows(v *diffView) []commitTreeRow {
	t := &v.tree
	tree := a.settings.ScmTree
	if t.built && t.rowsOf == t.gen && t.rowsTree == tree {
		return t.rows
	}
	t.built, t.rowsOf, t.rowsTree = true, t.gen, tree
	t.shown = nil // chosen again by the new rows
	t.rows = t.rows[:0]
	if !tree {
		for _, f := range v.files {
			t.rows = append(t.rows, commitTreeRow{treeRow{e: f.entry}, f})
		}
		return t.rows
	}
	root := v.repoRoot
	if r := a.diffContext(v).git.repo; root == "" && r != nil {
		root = r.Root
	}
	byPath := make(map[string]*diffFile, len(v.files))
	es := make([]git.Entry, len(v.files))
	for i, f := range v.files {
		byPath[f.path] = f
		es[i] = f.entry
	}
	for _, r := range fileTree(es, root, func(dir string) bool { return t.closed[dir] }) {
		t.rows = append(t.rows, commitTreeRow{r, byPath[r.e.Path]})
	}
	return t.rows
}

// toggleFolder opens a folder of the panel, or closes it.
func (t *commitTree) toggleFolder(dir string) {
	if t.closed == nil {
		t.closed = map[string]bool{}
	}
	if t.closed[dir] {
		delete(t.closed, dir)
	} else {
		t.closed[dir] = true
	}
	t.gen++
}

// revealFile scrolls a diff to a file of it, once laid out.
func (v *diffView) revealFile(f *diffFile) {
	v.reveal = &diffTarget{path: f.path, any: true}
	v.changed()
}

// commitFilesUI is the panel of the files of a commit's diff, at its
// right, as wide as the layout keeps it within a tab width wide.
func (a *app) commitFilesUI(v *diffView, width float32) {
	c := ui.Current()
	p := a.pal
	t := &v.tree
	rows := a.commitTreeRows(v)
	w := a.window.CommitFilesWidth
	if width > 0 {
		w = clamp(w, commitFilesLeast, max(width-diffLeast, commitFilesLeast))
	}
	// The file at the top of the diff is the one chosen, while the list
	// does not have the keyboard.
	if t.top != t.shown {
		t.shown = t.top
		if k := t.rowOf(t.top); k >= 0 && !t.list.FocusWithin() {
			t.row = k
			t.list.ScrollIntoView(k)
		}
	}
	t.row = min(t.row, len(rows)-1)
	ui.Column().Key("commit-files").Style(style.Width(w), style.NoShrink(true), style.Height(style.Fill), style.Background(p.chrome), style.BorderColor(p.border), style.BorderWidth(0, 0, 0, 1)).Children(func() {
		ui.Row().Style(style.Height(26), style.NoShrink(true), style.Align(style.Center), style.Gap(6), style.Padding(0, 6, 0, 12)).Children(func() {
			ui.Text(locales.DiffCommitFiles()).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1))
			ui.Text(fmt.Sprint(len(v.files))).Style(style.FontSize(10.5), style.TextColor(p.muted), style.Padding(0, 5), style.Radius(8), style.Background(p.hover))
			ui.Spacer()
			a.smallButton(iconX, locales.DiffHideCommitFiles(), func() {
				a.post(a.toggleCommitFiles)
			})
		})
		base := c.Theme()
		quiet := *base
		quiet.Accent, quiet.AccentText, quiet.SurfaceHover = p.active, p.text, p.hover
		c.SetTheme(&quiet)
		t.list.Selected = &t.row
		sel := ui.NewSignal(0)
		ui.Effect(func() {
			tick()
			if t.row != sel.Peek() {
				sel.Set(t.row)
			}
		})
		ui.Watch(sel.Get, func(i, _ int) {
			if i != t.row {
				t.row = i
				requestFrame()
			}
		})
		items := follow(func() []int {
			tick()
			rs := a.commitTreeRows(v)
			out := make([]int, len(rs))
			for i := range out {
				out[i] = i
			}
			return out
		})
		out := ui.List(items, func(i int) int { return i }, func(i int, _ ui.ListRow) {
			live(func() {
				rs := a.commitTreeRows(v)
				if i >= len(rs) {
					return
				}
				var act func()
				a.commitTreeRowUI(v, i, rs[i], &act)
				if act != nil {
					act()
				}
			})
		}).Select(sel).RowLabel(func(i int) string {
			rs := a.commitTreeRows(v)
			if i >= len(rs) {
				return ""
			}
			if r := rs[i]; r.dir != "" {
				return r.name
			}
			return filepath.Base(rs[i].e.Path)
		})
		out.Key("commit-files-list").
			Style(style.Grow(1), style.Padding(0, 6, 8, 6)).Label(locales.DiffCommitFiles())
		t.list.bind(out, out.Element)
		c.SetTheme(base)
		ui.Watch(sel.Get, func(i, _ int) {
			rs := a.commitTreeRows(v)
			if i >= 0 && i < len(rs) && rs[i].file != nil {
				v.revealFile(rs[i].file)
			}
		})
		out.OnShortcut(0, ui.KeyEnter, func() {
			rs := a.commitTreeRows(v)
			if t.row < 0 || t.row >= len(rs) {
				return
			}
			r := rs[t.row]
			switch {
			case r.dir != "":
				t.toggleFolder(r.dir)
			case r.file != nil:
				v.revealFile(r.file)
				v.pane.Focus()
			}
		})
		out.OnShortcut(0, ui.KeyRight, func() {
			rs := a.commitTreeRows(v)
			if t.row >= 0 && t.row < len(rs) && rs[t.row].dir != "" && t.closed[rs[t.row].dir] {
				t.toggleFolder(rs[t.row].dir)
			}
		})
		out.OnShortcut(0, ui.KeyLeft, func() {
			rs := a.commitTreeRows(v)
			if t.row >= 0 && t.row < len(rs) && rs[t.row].dir != "" && !t.closed[rs[t.row].dir] {
				t.toggleFolder(rs[t.row].dir)
			}
		})
		a.splitter(edgeLeft, func(d float32) {
			a.window.CommitFilesWidth = clamp(w-d, commitFilesLeast, max(width-diffLeast, commitFilesLeast))
		})
	})
}

// rowOf returns the row of a file in the panel, -1 when it shows none,
// as in a folder closed.
func (t *commitTree) rowOf(f *diffFile) int {
	if f == nil {
		return -1
	}
	for i, r := range t.rows {
		if r.file == f {
			return i
		}
	}
	return -1
}

// commitTreeRowUI is a row of the panel of a commit's files: a folder,
// which a click opens or closes, or a file, which a click scrolls the
// diff to.
func (a *app) commitTreeRowUI(v *diffView, i int, r commitTreeRow, action *func()) {
	p := a.pal
	t := &v.tree
	tree := a.settings.ScmTree
	indent := float32(8)
	if tree {
		indent = treeIndent(r.depth)
		if r.dir == "" {
			indent += 16
		}
	}
	row := ui.Row().Style(style.Grow(1), style.Gap(6), style.Align(style.Center), style.Height(22), style.Padding(0, 4, 0, indent))
	if tree {
		a.scmGuides(row, r.depth)
	}
	if r.dir != "" {
		closed := t.closed[r.dir]
		row.Style(style.Gap(4)).Children(func() {
			folder, tint := folderIcon(p, r.name, !closed)
			chevron(!closed).Style(style.FontSize(12), style.TextColor(p.muted))
			iconElement(folder, 14, tint).Style(style.Margin(0, 2, 0, 0))
			ui.Text(r.name).Style(style.FontSize(13), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1))
		})
		row.OnClick(func() {
			a.post(func() {
				t.row = i
				t.toggleFolder(r.dir)
			})
		})
		return
	}
	e, f := r.e, r.file
	row.Tooltip(a.diffRelPath(v, e.Path))
	if f != nil {
		row.ContextMenu(func(m *ui.Menu) {
			m.Item(locales.DiffGoToFile()).OnClick(func() {
				a.post(func() { v.revealFile(f) })
			})
			m.Item(openLabel(e)).Disabled(e.X == 'D').OnClick(func() {
				a.post(func() { a.openPath(e.Path, true) })
			})
		})
	}
	row.Children(func() {
		a.commitFileLabel(e, tree, a.diffRelPath(v, e.Path))
		if f != nil && v.fileViewed(f) {
			ui.Icon(iconCheck).Style(style.FontSize(12), style.TextColor(p.muted), style.NoShrink(true)).Tooltip(locales.PrViewed())
		}
	})
	row.OnClick(func() {
		if f != nil {
			a.post(func() {
				t.row = i
				v.revealFile(f)
			})
		}
	})
}

// diffRelPath is a file of a diff's path in its work tree.
func (a *app) diffRelPath(v *diffView, path string) string {
	if r := a.diffContext(v).git.repo; r != nil {
		return r.Rel(path)
	}
	return path
}

// commitFileLabel shows a file a commit changed: its icon, its name in
// the color of its change, and in a list by path its folder; then the
// letter of its change.
func (a *app) commitFileLabel(e git.Entry, tree bool, rel string) {
	p := a.pal
	name := filepath.Base(e.Path)
	icon, col := entryIcon(p, e, name)
	iconElement(icon, 14, col).Style(style.NoShrink(true))
	label := ui.Text(name).Style(style.FontSize(13), style.SingleLine(true), style.NoShrink(true), style.TextColor(gitColor(p, e.X)))
	if e.X == 'D' {
		label.Style(style.Strikethrough(true))
	}
	if dir := filepath.Dir(rel); dir != "." && !tree {
		ui.Text(dir).Style(style.FontSize(11.5), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1))
	}
	ui.Spacer()
	ui.Text(string(e.X)).Style(style.FontSize(11), style.FontWeight(600), style.Font(a.font.family), style.Padding(0, 4, 0, 2), style.TextColor(gitColor(p, e.X)), style.NoShrink(true))
}

// commitFilesRead is what was read of the files a commit of the history
// changed, for its rows in source control.
type commitFilesRead struct {
	files   []git.CommitFile
	loading bool
	err     string
	// readingAt is when its shapes first showed that it reads.
	readingAt time.Time
}

// toggleCommitOpen shows the files a commit of the history changed under
// its row, read once, or hides them.
func (a *gitContext) toggleCommitOpen(cm git.Commit) {
	s := a.scm
	if s.openCommits == nil {
		s.openCommits = map[string]bool{}
	}
	if s.openCommits[cm.Hash] {
		delete(s.openCommits, cm.Hash)
	} else {
		s.openCommits[cm.Hash] = true
		a.readCommitFiles(cm)
	}
	s.commitsGen++
}

// readCommitFiles reads the files a commit changed, in the background,
// once.
func (a *gitContext) readCommitFiles(cm git.Commit) {
	s := a.scm
	r := a.git.repo
	if r == nil || s.commitFiles[cm.Hash] != nil {
		return
	}
	if s.commitFiles == nil {
		s.commitFiles = map[string]*commitFilesRead{}
	}
	read := &commitFilesRead{loading: true}
	s.commitFiles[cm.Hash] = read
	bg.Go(func() {
		defer recoverCrash()
		files, err := r.CommitFiles(cm)
		a.app.post(func() {
			read.loading, read.files, read.readingAt = false, files, time.Time{}
			if err != nil {
				read.err = errorLine(err)
			}
			s.commitsGen++
		})
	})
}

// commitFileRows adds the rows of the files a commit of the history
// changed, at at in it, under its row: a tree of their folders or a list
// by path, as the changes show; while they are read, shapes of file rows;
// or when they could not be, or there are none, a row that says so.
func (a *gitContext) commitFileRows(rows []scmRow, cm *git.Commit, at int) []scmRow {
	s := a.scm
	prefix := "c:" + cm.Hash + ":"
	read := s.commitFiles[cm.Hash]
	note := func(text string) []scmRow {
		return append(rows, scmRow{group: groupCommits, under: cm, at: at, note: text, key: prefix + "note"})
	}
	switch {
	case read == nil || read.loading:
		// Shapes of file rows while they are read, keyed by their place;
		// their note is what a screen reader says of them.
		for k := range commitFileShapes {
			rows = append(rows, scmRow{group: groupCommits, under: cm, at: at, note: locales.Loading(),
				key: prefix + "loading:" + strconv.Itoa(k)})
		}
		return rows
	case read.err != "":
		return note(read.err)
	case len(read.files) == 0:
		return note(locales.DiffCommitNoFiles())
	}
	es := commitEntries(read.files)
	if !a.app.settings.ScmTree || a.git.repo == nil {
		for _, e := range es {
			rows = append(rows, scmRow{group: groupCommits, under: cm, at: at, e: e, key: prefix + e.Path})
		}
		return rows
	}
	dirKey := func(dir string) string { return prefix + "dir:" + dir }
	for _, t := range fileTree(es, a.git.repo.Root, func(dir string) bool { return s.closedDirs[dirKey(dir)] }) {
		r := scmRow{group: groupCommits, under: cm, at: at, depth: t.depth}
		if t.dir != "" {
			r.dir, r.name, r.key = t.dir, t.name, dirKey(t.dir)
		} else {
			r.e, r.key = t.e, prefix+t.e.Path
		}
		rows = append(rows, r)
	}
	return rows
}

// showCommitFile shows a commit's changes scrolled to a file of it: in
// the preview tab, the keyboard staying where it is, or kept in a tab of
// its own focused. A tab that showed a history's paths alone shows every
// file of the commit.
func (a *gitContext) showCommitFile(cm git.Commit, path string, keep bool) {
	var v *diffView
	if keep {
		v = a.showCommit(cm, true)
	} else {
		v = a.previewCommit(cm)
	}
	if v == nil {
		return
	}
	if v.only {
		a.app.setDiffPaths(v, v.paths, false, v.folder)
	}
	v.reveal = &diffTarget{path: path, any: true}
	v.changed()
}

// showCommitPaths shows a commit as a history opens it: the files of its
// paths alone when only, or every file of it, at the file at when it
// names one.
func (a *gitContext) showCommitPaths(cm git.Commit, paths []string, at string, keep, only, folder bool) {
	var v *diffView
	if keep {
		v = a.showCommit(cm, true)
	} else {
		v = a.previewCommit(cm)
	}
	if v == nil {
		return
	}
	a.app.setDiffPaths(v, paths, only, folder)
	if !only && at != "" {
		v.reveal = &diffTarget{path: at, any: true}
	}
	v.changed()
}

// scmCommitFile is a row under a commit of the history whose files show:
// the lanes of the graph running past it, then a folder of the files, a
// file, which a click shows in the commit's changes, or a note.
func (a *gitContext) scmCommitFile(i int, r scmRow, action *func()) {
	p := a.app.pal
	cm := r.under
	graph := a.historyGraph()
	var gr *graphRow
	if r.at >= 0 && r.at < len(graph) {
		gr = &graph[r.at]
	}
	lanes := min(graphLanes(graph), graphMaxLanes)
	k, shape := commitFileShape(r)
	tree := a.app.settings.ScmTree && (r.note == "" || shape)
	row := ui.Row().Style(style.Grow(1), style.Gap(6), style.Align(style.Center), style.Height(22), style.Padding(0, 4, 0, 6))
	a.scmFade(row, r.key)
	if r.dir == "" && r.note == "" {
		row.Tooltip(a.git.repo.Rel(r.e.Path))
		row.ContextMenu(func(m *ui.Menu) {
			m.Item(locales.CmdGitOpenChanges()).OnClick(func() {
				a.post(func() { a.showCommitFile(*cm, r.e.Path, true) })
			})
			m.Item(openLabel(r.e)).Disabled(r.e.X == 'D').OnClick(func() {
				a.post(func() { a.app.openPath(r.e.Path, true) })
			})
		})
	}
	row.Children(func() {
		ui.Box().Style(style.Width(12), style.Height(22)).Style(style.NoShrink(true)) // under the commit's arrow
		ui.Box().Style(style.Width(graphLaneW*float32(lanes-1)+12), style.Height(22)).Style(style.NoShrink(true)).Draw(func(pt *ui.Painter, b ui.Rect) {
			if gr != nil {
				a.app.paintGraphThrough(pt, b, gr)
			}
		})
		indent := float32(0)
		if tree {
			indent = treeIndent(r.depth) - 4
			if r.dir == "" {
				indent += 16
			}
		}
		inner := ui.Row().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center), style.Height(22), style.Padding(0, 0, 0, indent))
		if tree && r.depth > 0 {
			inner.Draw(func(pt *ui.Painter, b ui.Rect) {
				for k := range r.depth {
					pt.Fill(ui.Rect{X: b.X + treeIndent(k) + 2, Y: b.Y, W: 1, H: b.H}, p.guide, 0)
				}
			})
		}
		inner.Children(func() {
			switch {
			case shape:
				a.commitFileShapeView(cm, k, tree)
			case r.note != "":
				ui.Text(r.note).Style(style.FontSize(12), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1))
			case r.dir != "":
				closed := a.scm.closedDirs[r.key]
				folder, tint := folderIcon(p, r.name, !closed)
				ui.Row().Style(style.Gap(4), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Children(func() {
					chevron(!closed).Style(style.FontSize(12), style.TextColor(p.muted))
					iconElement(folder, 14, tint).Style(style.Margin(0, 2, 0, 0))
					ui.Text(r.name).Style(style.FontSize(13), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1))
				})
			default:
				a.app.commitFileLabel(r.e, tree, a.git.repo.Rel(r.e.Path))
			}
		})
	})
	row.OnClick(func() {
		if r.note == "" {
			a.post(func() {
				a.scm.selection.Clear()
				a.scm.anchor = ""
				a.scm.row = i
				if r.dir != "" {
					a.toggleDir(r)
					return
				}
				a.showCommitFile(*cm, r.e.Path, false)
			})
		}
	})
}

// commitFileShapes is how many shapes of file rows a commit shows while
// its files are read.
const commitFileShapes = 3

// commitFileShape reports whether a row under a commit is a shape of a
// file row, and which.
func commitFileShape(r scmRow) (int, bool) {
	if r.note == "" {
		return 0, false
	}
	_, k, ok := strings.Cut(r.key, ":loading:")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(k)
	return n, err == nil
}

// commitFileShapeView is the k-th shape of a file row of a commit while
// its files are read: its icon, its name, in a list by path its folder,
// and the letter of its change, laid out as commitFileLabel lays them.
// Blank for readingShows, so that a quick read shows nothing; then they
// pulse until the files come.
func (a *gitContext) commitFileShapeView(cm *git.Commit, k int, tree bool) {
	c := ui.Current()
	read := a.scm.commitFiles[cm.Hash]
	shown := read != nil && readingShown(&read.readingAt, read.loading)
	bar := a.app.pal.text.Alpha(0.07)
	reduce := c.Preferences().ReduceMotion
	w := shapeWidths[k%len(shapeWidths)]
	pulse := func(e ui.Element, radius float32) {
		if shown {
			pulseShape(e, bar, radius, k, reduce)
		}
	}
	pulse(ui.Box().Style(style.Width(14), style.Height(14)).Style(style.NoShrink(true)), 3)
	pulse(ui.Box().Style(style.Width(w), style.Height(8), style.NoShrink(true)), 4)
	if !tree {
		pulse(ui.Box().Style(style.Width(w*1.2), style.Height(6), style.Shrink(1), style.MinWidth(0)), 3)
	}
	ui.Spacer()
	pulse(ui.Box().Style(style.Width(8), style.Height(8)).Style(style.Margin(0, 4, 0, 2), style.NoShrink(true)), 2)
}

// paintGraphThrough paints the lanes of the graph that run on below a
// commit's row straight down past a row under it.
func (a *app) paintGraphThrough(pt *ui.Painter, b ui.Rect, gr *graphRow) {
	for i, l := range gr.below {
		if l.hash == "" {
			continue
		}
		x := b.X + 6 + graphLaneW*float32(min(i, graphMaxLanes-1))
		pt.Fill(ui.Rect{X: x - 0.75, Y: b.Y, W: 1.5, H: b.H}, graphColor(a.pal, l.color), 0)
	}
}
