package main

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/bg"
	"mayoi/internal/git"
	"mayoi/internal/remote"
	"mayoi/internal/vfs"
	"mayoi/locales"
)

// scmGroup is a group of the changes the source control view lists.
type scmGroup int

const (
	groupMerge scmGroup = iota // in conflict
	groupStaged
	groupChanges
	groupUntracked
	groupCommits // the last commits of HEAD
	groupCount
)

// groupName names a group of the view, in the language shown.
func groupName(group scmGroup) string {
	switch group {
	case groupMerge:
		return locales.GroupMergeChanges()
	case groupStaged:
		return locales.GroupStagedChanges()
	case groupChanges:
		return locales.GroupChanges()
	case groupUntracked:
		return locales.GroupUntracked()
	}
	return locales.GroupCommits()
}

// scmRow is a row of the source control view: a group's header, or a
// file of it.
type scmRow struct {
	group  scmGroup
	header bool
	count  int // the files of a header's group
	e      git.Entry
	key    string // the list's key of the row
	// commit is the commit of a row of the history, its place in it at;
	// more is set for the row that reads more of it.
	commit *git.Commit
	at     int
	more   bool
	// dir is the folder of a folder's row in the tree, and name what it
	// shows of it; depth is how deep a row of the tree is.
	dir   string
	name  string
	depth int
	panel *scmPanelRow
	// under is the commit of the history a row of its files is under, at
	// at in it: a folder's, a file's, or one with a note, while its files
	// are read or when they could not be.
	under *git.Commit
	note  string
	// scope is the row of the paths whose history the commits are, and
	// empty the row that says no commit changed them.
	scope bool
	empty bool
}

// file reports whether a row is a file's.
func (r *scmRow) file() bool {
	return r.panel == nil && !r.header && r.commit == nil && !r.more && r.dir == "" && r.under == nil &&
		!r.scope && !r.empty
}

// choice is the list of rows a row is chosen with: the files, the commits
// of the history, or those of one panel; "" for a row that is not chosen.
// The rows chosen are all of one list.
func (r *scmRow) choice() string {
	switch {
	case r.file():
		return "file"
	case r.commit != nil:
		return strings.TrimSuffix(r.key, r.commit.Hash)
	}
	return ""
}

// scmState is the source control view's: its list, the row chosen, and
// the groups closed.
type scmState struct {
	section     scmSection
	rowsSection scmSection
	list        listState
	row         int
	selection   keySet[string]
	anchor      string // the file Shift extends the choice from
	collapsed   [groupCount]bool
	rows        []scmRow // as the last frame built them
	// closedDirs are the folders of the tree closed, by their rows' keys;
	// dirsGen counts their changes.
	closedDirs map[string]bool
	dirsGen    int
	// rowsOf is the status, the groups and folders closed, the read of
	// the history and the layout the rows were made for.
	rowsOf        *git.Status
	rowsCollapsed [groupCount]bool
	rowsHistory   int
	rowsDirs      int
	rowsTree      bool
	panels        scmPanels
	rowsPanels    int
	// openCommits are the commits of the history whose files show under
	// them, by hash, and commitFiles what was read of each; commitsGen
	// counts their changes, and rowsCommits is what the rows were made
	// for.
	openCommits map[string]bool
	commitFiles map[string]*commitFilesRead
	// commitStats are how much the commits whose cards showed changed,
	// by hash, each read once.
	commitStats map[string]*commitStatRead
	commitsGen  int
	rowsCommits int
	// rowsGen counts the rows made; appear follows them as they come, as
	// of appearGen, for the section and the layout of appearScope.
	rowsGen     int
	appear      appearing
	appearGen   int
	appearScope [2]int
	// scrolledAt is when the list last scrolled: commits show no tooltip
	// until it has rested for scmScrollQuiet.
	scrolledAt time.Time
	// selectAll is Select All of the Edit menu, which the list takes in
	// its next frame.
	selectAll bool
	// revealScope scrolls the list to the row of the file whose history
	// it shows, once it is there.
	revealScope bool
}

// scmScrollQuiet is how long the list rests after scrolling before its
// commits show their tooltips again, so that none pops up over the rows
// gliding under a still pointer.
const scmScrollQuiet = 300 * time.Millisecond

// groupEntries returns the files of each group, by path. They are worked
// out once for each status read, as the view asks for them every frame.
func (a *gitContext) groupEntries() [groupCount][]git.Entry {
	g := a.git
	if g.groupsOf != g.status || g.status == nil {
		g.groups, g.groupsOf = groupStatus(g.status), g.status
	}
	return g.groups
}

// groupStatus returns the files of a status in each group, by path, each
// group's slice clipped, so that appending to it copies.
func groupStatus(st *git.Status) [groupCount][]git.Entry {
	var out [groupCount][]git.Entry
	if st == nil {
		return out
	}
	for _, e := range st.Entries {
		switch {
		case e.Conflicted():
			out[groupMerge] = append(out[groupMerge], e)
		case e.Untracked():
			out[groupUntracked] = append(out[groupUntracked], e)
		default:
			if e.Staged() {
				out[groupStaged] = append(out[groupStaged], e)
			}
			if e.Unstaged() {
				out[groupChanges] = append(out[groupChanges], e)
			}
		}
	}
	for i, es := range out {
		slices.SortFunc(es, func(x, y git.Entry) int { return strings.Compare(x.Path, y.Path) })
		out[i] = slices.Clip(es)
	}
	return out
}

// scmRows returns the rows of the view: the groups that have files, and
// the files of those open, then the last commits and repository panel. They are made again
// only when the status, the groups closed or the history change.
func (a *gitContext) scmRows() []scmRow {
	s := a.scm
	g := a.git
	tree := a.app.settings.ScmTree
	if s.rows != nil && s.rowsOf == g.status && s.rowsCollapsed == s.collapsed && s.rowsHistory == g.historyGen &&
		s.rowsDirs == s.dirsGen && s.rowsTree == tree && s.rowsPanels == s.panels.gen && s.rowsSection == s.section &&
		s.rowsCommits == s.commitsGen {
		return s.rows
	}
	var rows []scmRow
	groups := a.groupEntries()
	for g, es := range groups {
		if s.section == scmHistory {
			continue
		}
		if len(es) == 0 {
			continue
		}
		rows = append(rows, scmRow{group: scmGroup(g), header: true, count: len(es), key: fmt.Sprintf("group:%d", g)})
		if s.collapsed[g] {
			continue
		}
		if tree && a.git.repo != nil {
			rows = treeRows(rows, scmGroup(g), es, a.git.repo.Root, s.closedDirs)
			continue
		}
		for _, e := range es {
			rows = append(rows, scmRow{group: scmGroup(g), e: e, key: fmt.Sprintf("%d:%s", g, e.Path)})
		}
	}
	if h := g.history; (len(h) > 0 || s.section == scmHistory || len(g.historyPaths) > 0) && s.section != scmChanges {
		rows = append(rows, scmRow{group: groupCommits, header: true, count: len(h), key: "group:commits"})
		if !s.collapsed[groupCommits] {
			// The paths whose history the commits are show under the
			// header, with the button that goes back to the branch's.
			if len(g.historyPaths) > 0 {
				rows = append(rows, scmRow{group: groupCommits, scope: true, key: "scope:" + strings.Join(g.historyPaths, "\x00")})
			}
			for i := range h {
				rows = append(rows, scmRow{group: groupCommits, commit: &h[i], at: i, key: "commit:" + h[i].Hash})
				if s.openCommits[h[i].Hash] {
					rows = a.commitFileRows(rows, &h[i], i)
				}
			}
			// No commit changed the paths, or they could not be read.
			if len(h) == 0 && len(g.historyPaths) > 0 && g.historyOf == a.historyKey() {
				rows = append(rows, scmRow{group: groupCommits, empty: true, key: "commits:empty"})
			}
			if len(h) >= max(g.historyN, historyPage) {
				rows = append(rows, scmRow{group: groupCommits, more: true, key: "commits:more"})
			}
		}
	}
	if s.section != scmChanges {
		rows = a.scmPanelRows(rows)
	}
	s.rowsSection = s.section
	s.rowsPanels = s.panels.gen
	s.rows, s.rowsOf, s.rowsCollapsed, s.rowsHistory = rows, g.status, s.collapsed, g.historyGen
	s.rowsDirs, s.rowsTree, s.rowsCommits = s.dirsGen, tree, s.commitsGen
	s.rowsGen++
	// A refresh or a collapsed folder must not leave invisible files chosen.
	if s.selection.Len() > 0 {
		visible := make(map[string]bool, len(rows))
		for _, r := range rows {
			visible[r.key] = true
		}
		for key := range s.selection.All() {
			if !visible[key] {
				s.selection.Remove(key)
			}
		}
	}
	if s.rows == nil {
		s.rows = []scmRow{}
	}
	return s.rows
}

// scmDir is a folder of the tree of a group's changes: its folders and
// its files.
type scmDir struct {
	name, path string
	dirs       []*scmDir
	files      []git.Entry
}

// treeRow is a row of a tree of files: a folder's, dir its path and name
// what it shows of it, or a file's, e; depth is how deep it is.
type treeRow struct {
	dir, name string
	e         git.Entry
	depth     int
}

// fileTree lays out files, es by path, in a tree of their folders under
// root: a folder's folders first, then its files, and a folder with a
// single folder in it and no files shown as one, as "internal/git". The
// folders closed show without what is in them.
func fileTree(es []git.Entry, root string, closed func(dir string) bool) []treeRow {
	top := &scmDir{path: root}
	at := map[string]*scmDir{root: top}
	var dirOf func(path string) *scmDir
	dirOf = func(path string) *scmDir {
		if d, ok := at[path]; ok {
			return d
		}
		up := remote.Dir(path)
		if up == path {
			// The top of the disk, reached without meeting root, as a
			// root spelled otherwise than Git spells its files, which
			// Windows' long and 8.3 names of a folder may be: the top
			// of the tree, rather than climbing forever.
			return top
		}
		parent := dirOf(up)
		d := &scmDir{name: filepath.Base(path), path: path}
		parent.dirs = append(parent.dirs, d)
		at[path] = d
		return d
	}
	for _, e := range es {
		dir := remote.Dir(e.Path)
		if dir != root && !inFolder(root, dir) {
			dir = root // outside the work tree: shown at its top
		}
		d := dirOf(dir)
		d.files = append(d.files, e)
	}
	var rows []treeRow
	var add func(d *scmDir, depth int)
	add = func(d *scmDir, depth int) {
		slices.SortFunc(d.dirs, func(x, y *scmDir) int { return strings.Compare(x.name, y.name) })
		for _, sub := range d.dirs {
			name := sub.name
			for len(sub.dirs) == 1 && len(sub.files) == 0 {
				sub = sub.dirs[0]
				name += "/" + sub.name
			}
			rows = append(rows, treeRow{dir: sub.path, name: name, depth: depth})
			if closed == nil || !closed(sub.path) {
				add(sub, depth+1)
			}
		}
		for _, e := range d.files {
			rows = append(rows, treeRow{e: e, depth: depth})
		}
	}
	add(top, 0)
	return rows
}

// treeRows adds the rows of a group's files, es by path, to rows, in a
// tree of their folders under root, as fileTree lays them out. The
// folders closed, by their rows' keys, show without what is in them.
func treeRows(rows []scmRow, g scmGroup, es []git.Entry, root string, closed map[string]bool) []scmRow {
	dirKey := func(dir string) string { return fmt.Sprintf("%d:dir:%s", g, dir) }
	for _, t := range fileTree(es, root, func(dir string) bool { return closed[dirKey(dir)] }) {
		if t.dir != "" {
			rows = append(rows, scmRow{group: g, dir: t.dir, name: t.name, depth: t.depth, key: dirKey(t.dir)})
			continue
		}
		rows = append(rows, scmRow{group: g, e: t.e, depth: t.depth, key: fmt.Sprintf("%d:%s", g, t.e.Path)})
	}
	return rows
}

// toggleDir opens a folder of the tree, or closes it.
func (a *gitContext) toggleDir(r scmRow) {
	s := a.scm
	if s.closedDirs == nil {
		s.closedDirs = map[string]bool{}
	}
	if s.closedDirs[r.key] {
		delete(s.closedDirs, r.key)
	} else {
		s.closedDirs[r.key] = true
	}
	s.dirsGen++
}

// dirEntries returns the files of a group in a folder, or in the folders
// in it.
func (a *gitContext) dirEntries(g scmGroup, dir string) []git.Entry {
	var out []git.Entry
	for _, e := range a.groupEntries()[g] {
		if inFolder(dir, e.Path) {
			out = append(out, e)
		}
	}
	return out
}

// inFolder reports whether path is in the folder dir, or in a folder in
// it: also of a dir that ends in a separator, as the top of a disk, C:\ or
// /, does. On Windows the case of the letters does not count, as C:\Proj
// and c:\proj are one folder.
func inFolder(dir, path string) bool {
	if remote.Is(dir) || remote.Is(path) {
		return remote.Contains(dir, path) && remote.Clean(path) != remote.Clean(dir)
	}
	sep := string(filepath.Separator)
	if !strings.HasSuffix(dir, sep) {
		dir += sep
	}
	if len(path) <= len(dir) {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(path[:len(dir)], dir)
	}
	return strings.HasPrefix(path, dir)
}

// changeCount is how many files differ from HEAD, or Git does not track.
func (a *gitContext) changeCount() int {
	if a.git.status == nil {
		return 0
	}
	return len(a.git.status.Entries)
}

// scmView is the sidebar's source control view: the branch, the commit
// message, and the files changed, staged and not.
func (a *gitContext) scmView() {
	g := a.git
	a.scmActivity()
	if g.repo == nil {
		if g.looked {
			a.app.scmNoRepo()
		}
		return
	}
	a.scmBranchRow()
	a.scmCommitControls()
	a.scmList()
}

// scmCommitControls is shared by the single-repository view and the rows of
// the multi-repository list. It always acts on this repository.
func (a *gitContext) scmCommitControls() {
	p, g := a.app.pal, a.git
	ui.Column().Style(style.Width(style.Fill), style.Padding(2, 12, 10, 12), style.Gap(8)).Children(func() {
		if g.amend {
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Padding(4, 4, 4, 8), style.Radius(5), style.Background(p.accent.Alpha(0.12))).Children(func() {
				ui.Icon(iconPencil).Style(style.FontSize(12), style.TextColor(p.accent))
				ui.Text(locales.ScmAmending()).Style(style.FontSize(11.5), style.TextColor(p.text), style.Grow(1), style.SingleLine(true), style.Shrink(1))
				b := ui.ButtonBase().Key("stop-amending").Style(style.Padding(1, 6), style.Radius(4), style.Hover(style.Background(p.hover)), hoverFade).Label(locales.ScmStopAmending())
				b.Children(func() {
					ui.Text(locales.ButtonCancel()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.accent))
				})
				b.OnClick(func() {
					g.amend, g.message = false, ""
					requestFrame()
				})
			})
		}
		if st := g.status; st != nil && st.Op != "" {
			a.scmOpBanner(st.Op)
		}
		ui.Box().Key("commit-box").Children(func() {
			ui.Keep(fmt.Sprintf("commit-message-%p", g), a.commitMessageBox)
			a.writeButton()
		})
		a.subjectLength()
		a.commitButton()
	})
}

// commitHint is what the box of the commit message says while it is
// empty.
func (a *gitContext) commitHint() string {
	g := a.git
	if g.writing != nil {
		return locales.ScmWritingHint()
	}
	enter := keyText("CmdOrCtrl+Enter")
	if branch := a.branch(); branch != "" {
		return locales.ScmMessageHintOn(enter, branch)
	}
	return locales.ScmMessageHint(enter)
}

// commitMessageBox is the box the commit message is typed in, made once.
func (a *gitContext) commitMessageBox() ui.Element {
	g := a.git
	area := ui.TextArea(bound(&g.message)).Placeholder(follow(a.commitHint)).Lines(1, 8).ReadOnly(follow(func() bool { return g.writing != nil }))
	box := a.app.textKeys(area.Element).Key("commit-message").Label(locales.ScmCommitMessage())
	button := func() bool { return a.app.host.ai() != nil || g.writing != nil }
	box.Style(style.FontSize(12.5), style.MaxHeight(160),
		frameStyle(func() style.Attr {
			// Clear of the button at its corner.
			end := float32(8)
			if button() {
				end = 28
			}
			pad := style.Padding(5, end, 5, 8)
			if g.message != "" {
				return style.Of(pad, style.MinHeight(28))
			}
			// The lines are of the text, not the placeholder: the hint, as
			// it wraps, sets the height too, so a long branch name shows
			// whole.
			width := box.Bounds().W
			if width <= 0 {
				width = a.app.window.SidebarWidth - 24
			}
			inset := float32(8 + 8 + 2) // the padding and the border
			if button() {
				inset += 28 - 8
			}
			_, height := measureText(a.commitHint(), style.FontSize(12.5), max(width-inset, 1))
			return style.Of(pad, style.MinHeight(max(28, height+5+5+2)))
		}))
	box.OnShortcut(ui.Cmd, ui.KeyEnter, func() { a.commit(false) })
	return box
}

func (a *gitContext) scmList() {
	p, g := a.app.pal, a.git
	if a.scm.section != scmChanges {
		a.refreshScmPanels()
	}
	rows := a.scmRows()
	s := a.scm
	if a.scm.section != scmHistory && g.status != nil && len(g.status.Entries) == 0 {
		if a.scm.section == scmChanges {
			ui.Text(locales.DiffNoChanges()).Style(style.FontSize(12), style.TextColor(p.muted), style.Padding(6, 14, 12, 14))
		} else {
			a.scmClean()
		}
	}
	if len(rows) == 0 {
		return
	}
	// A file's history shows at once, past the changes above it.
	if s.revealScope {
		s.revealScope = false
		if i := slices.IndexFunc(rows, func(r scmRow) bool { return r.scope }); i >= 0 {
			s.row = i
			s.list.ScrollIntoView(i)
		}
	}
	list := func() ui.Element { return ui.Keep(fmt.Sprintf("scm-list-%p", s), a.scmListView) }
	if s.section == scmChanges {
		ui.Box().Key("change-list").Style(style.Width(style.Fill), style.Height(min(float32(len(rows))*22+8, 360)), style.NoShrink(true)).Children(func() { list() })
	} else {
		list()
	}
}

// scmRowOf is the row of key as the frame shows it, its index, and
// whether there is one.
func (a *gitContext) scmRowOf(key string) (scmRow, int, bool) {
	for i, r := range a.scmRows() {
		if r.key == key {
			return r, i, true
		}
	}
	return scmRow{}, -1, false
}

// scmKey is the key of what the pointer does to the row of key.
func (a *gitContext) scmKey(key string) string {
	return fmt.Sprintf("scm-%p-%s", a.scm, key)
}

// scmListView is the list of the view's rows, made once: each row shows
// what the frame has of it.
func (a *gitContext) scmListView() ui.Element {
	s := a.scm
	sel := ui.NewSignal("")
	ui.Effect(func() {
		tick()
		want := ""
		if rows := a.scmRows(); s.row >= 0 && s.row < len(rows) {
			want = rows[s.row].key
		}
		if want != sel.Peek() {
			sel.Set(want)
		}
	})
	// The keys and a click beside the rows' own choose a row alone.
	ui.Watch(sel.Get, func(key, _ string) {
		_, i, ok := a.scmRowOf(key)
		if !ok || i == s.row {
			return
		}
		s.row = i
		if rows := a.scmRows(); rows[i].choice() != "" {
			a.selectScmRow(i, 0)
		} else {
			s.selection.Clear()
			s.anchor = ""
		}
		requestFrame()
	})
	themed := ui.Themed(func() *ui.Theme {
		tick()
		p := a.app.pal
		t := *ui.Current().Theme()
		t.Accent, t.AccentText, t.SurfaceHover = p.active, p.text, p.hover
		rows := a.scmRows()
		if s.row >= 0 && s.row < len(rows) && rows[s.row].choice() != "" && !s.selection.Has(rows[s.row].key) {
			t.Accent = p.chrome
		}
		return &t
	}).Style(style.Background(style.Transparent), style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Direction(style.Vertical))
	themed.Children(func() {
		list := ui.List(follow(a.scmRows), func(r scmRow) string { return r.key }, func(r scmRow, _ ui.ListRow) {
			live(func() {
				r, i, ok := a.scmRowOf(r.key)
				if !ok {
					return
				}
				var action func()
				switch {
				case r.panel != nil:
					a.scmPanelRowView(r, &action)
				case r.header:
					a.scmHeader(r, &action)
				case r.commit != nil:
					a.scmCommit(r, &action)
				case r.under != nil:
					a.scmCommitFile(i, r, &action)
				case r.scope:
					a.scmScope()
				case r.empty:
					a.scmEmpty()
				case r.more:
					a.scmMore(&action)
				case r.dir != "":
					a.scmFolder(r, &action)
				default:
					a.scmFile(r, &action)
				}
			})
		}).Header(func(r scmRow) bool { return r.header }).
			RowLabel(a.scmRowLabel).
			Select(sel).
			Style(style.Grow(1), style.Padding(0, 6, 8, 6))
		list.Key("scm")
		s.list.bind(list, list.Element)
		list.OnInput(func(ev ui.InputEvent) bool {
			rows := a.scmRows()
			if ev.Kind == ui.InputScroll {
				s.scrolledAt = ev.Time
			}
			if a.scmListKey(ev, rows, s.list.ScrollIntoView) {
				requestFrame()
				return true
			}
			return a.scmInput(ev, rows)
		})
		ui.Effect(func() {
			tick()
			if s.selectAll {
				s.selectAll = false
				a.scmSelectAll(a.scmRows())
			}
		})
	})
	return themed
}

// scmRowLabel is how assistive technology names a row of the list.
func (a *gitContext) scmRowLabel(r scmRow) string {
	switch {
	case r.panel != nil:
		return r.panel.label
	case r.header:
		return ""
	case r.scope:
		return locales.ScmPathHistory(a.historyLabel())
	case r.empty:
		return a.historyEmpty()
	case r.note != "":
		return r.note
	case r.dir != "":
		return r.name
	case r.commit != nil:
		return r.commit.Subject
	case r.more:
		return locales.ScmShowMoreCommits()
	}
	return filepath.Base(r.e.Path)
}

// scmSelectAll chooses every row of the list of the row chosen, or of
// the files, as Select All of the Edit menu does.
func (a *gitContext) scmSelectAll(rows []scmRow) {
	s := a.scm
	list := "file"
	if s.row >= 0 && s.row < len(rows) && rows[s.row].choice() != "" {
		list = rows[s.row].choice()
	}
	if s.row < 0 || s.row >= len(rows) || rows[s.row].choice() != list {
		for i, r := range rows {
			if r.choice() == list {
				s.row, s.anchor = i, r.key
				break
			}
		}
	}
	s.selection.Clear()
	for _, r := range rows {
		if r.choice() == list {
			s.selection.Add(r.key)
		}
	}
}

// scmListKey takes the keys of a repository's rows, whether they have a
// list of their own or share the multi-repository list: Shift with the
// arrows chooses rows of the list of the row chosen, Enter opens it,
// Right and Left show and hide the files of a commit or open and close a
// folder, and Space stages or unstages the file chosen. It reports
// whether it took ev.
func (a *gitContext) scmListKey(ev ui.InputEvent, rows []scmRow, reveal func(int)) bool {
	if ev.Kind != ui.InputKeyDown {
		return false
	}
	s, g := a.scm, a.git
	in := s.row >= 0 && s.row < len(rows)
	switch {
	case ev.Mods == ui.Shift && (ev.Key == ui.KeyUp || ev.Key == ui.KeyDown || ev.Key == ui.KeyHome || ev.Key == ui.KeyEnd):
		// The list of the row chosen, or the files', which Shift chooses
		// in.
		list := "file"
		if in && rows[s.row].choice() != "" {
			list = rows[s.row].choice()
		}
		step, start := 1, s.row+1
		switch ev.Key {
		case ui.KeyUp:
			step, start = -1, s.row-1
		case ui.KeyHome:
			start = 0
		case ui.KeyEnd:
			step, start = -1, len(rows)-1
		}
		for i := start; i >= 0 && i < len(rows); i += step {
			if rows[i].choice() == list {
				a.selectScmRow(i, ui.Shift)
				reveal(i)
				break
			}
		}
		return true
	case !in || ev.Mods != 0:
		return false
	}
	r := rows[s.row]
	switch ev.Key {
	case ui.KeyEnter:
		switch {
		case r.panel != nil:
			a.activateScmPanelRow(r)
		case r.under != nil && r.dir == "" && r.note == "":
			a.showCommitFile(*r.under, r.e.Path, true)
		case r.dir != "":
			a.toggleDir(r)
		case r.commit != nil:
			a.showHistoryCommit(*r.commit, true)
		case r.scope:
			a.clearHistory()
		case r.more:
			g.historyN = max(g.historyN, historyPage) + historyPage
		case r.file():
			a.openChange(r, true)
		default:
			return false
		}
		return true
	case ui.KeyRight, ui.KeyLeft:
		// Right shows the files of the commit chosen, or opens the folder
		// of them; Left hides them, or closes the folder.
		right, left := ev.Key == ui.KeyRight, ev.Key == ui.KeyLeft
		switch {
		case r.commit != nil && r.at >= 0:
			if right && !s.openCommits[r.commit.Hash] || left && s.openCommits[r.commit.Hash] {
				a.toggleCommitOpen(*r.commit)
			}
		case r.under != nil && r.dir != "" && (right && s.closedDirs[r.key] || left && !s.closedDirs[r.key]):
			a.toggleDir(r)
		case r.under != nil && left:
			for k := s.row - 1; k >= 0; k-- {
				if rows[k].commit == r.under {
					s.row = k
					s.list.ScrollIntoView(k)
					break
				}
			}
		default:
			return false
		}
		return true
	case ui.KeySpace:
		if r.file() {
			a.toggleStaged(r)
			return true
		}
	}
	return false
}

// scmOpBanner says which command stopped for conflicts, and how many
// are left, with the buttons that go on with it and undo it.
func (a *gitContext) scmOpBanner(op git.Op) {
	p := a.app.pal
	g := a.git
	conflicts := len(a.groupEntries()[groupMerge])
	label := locales.ScmOpInProgress(opTitle(op))
	if conflicts > 0 {
		label += " · " + locales.ScmConflicts(conflicts)
	}
	tint := p.accent
	if conflicts > 0 {
		tint = p.danger
	}
	ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Padding(4, 4, 4, 8), style.Radius(5), style.Background(tint.Alpha(0.12))).Children(func() {
		ui.Icon(iconBranch).Style(style.FontSize(12), style.TextColor(tint))
		ui.Text(label).Style(style.FontSize(11.5), style.TextColor(p.text), style.Grow(1), style.SingleLine(true), style.Shrink(1))
		button := func(key, text, tip string, fn func()) {
			b := ui.ButtonBase().Key(key).Style(style.Padding(1, 6), style.Radius(4), style.Hover(style.Background(p.hover)), hoverFade).Label(tip).Disabled(g.commanding())
			b.Children(func() {
				ui.Text(text).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.accent))
			})
			b.OnClick(func() { a.app.post(fn) })
		}
		button("op-abort", locales.ButtonAbort(), locales.ScmAbortOp(opTitle(op)), a.abortOp)
		button("op-continue", locales.ScmContinue(), locales.ScmContinueOp(opTitle(op)), a.continueOp)
	})
}

// scmActivity is a thin bar under the view's title, which moves while a
// Git command runs in the background, and is empty room while none does.
func (a *gitContext) scmActivity() {
	g := a.git
	if g.activity() != activityCommand {
		ui.Box().Key("scm-activity").Style(style.Height(2))
		return
	}
	ui.ProgressBar(-1).Key("scm-activity").Style(style.Height(2), style.Radius(0)).Label(locales.ScmRunningGit())
}

// subjectLimit is how long the first line of a commit message should be,
// as Git's tools show it: past it, the view says how long it is.
const (
	subjectHint  = 50
	subjectLimit = 72
)

// subjectLength says how long the first line of the message is once it
// grows past what a summary should be, in a warning's color past what
// Git's tools show.
func (a *gitContext) subjectLength() {
	p := a.app.pal
	subject, _, _ := strings.Cut(a.git.message, "\n")
	n := utf8.RuneCountInString(strings.TrimRight(subject, " \t\r"))
	if n <= subjectHint {
		return
	}
	col, note := p.faint, locales.ScmSummary()
	if n > subjectLimit {
		col, note = p.modifiedFg, locales.ScmSummaryLong()
	}
	ui.Row().Style(style.Margin(-4, 2, 0, 2)).Children(func() {
		ui.Text(note).Style(style.FontSize(11), style.TextColor(col), style.Grow(1), style.SingleLine(true))
		ui.Textf("%d/%d", n, subjectLimit).Style(style.FontSize(11), style.Font(a.app.font.family), style.TextColor(col))
	})
}

// commitButton is the button that commits, which says what it commits,
// joined to one with a menu of the other ways to commit.
func (a *gitContext) commitButton() {
	g := a.git

	groups := a.groupEntries()
	staged := len(groups[groupStaged])
	others := len(groups[groupChanges]) + len(groups[groupUntracked])
	label := locales.CmdGitCommit()
	switch {
	case g.amend:
		label = locales.ScmAmendCommit()
	case staged == 0 && others > 0:
		label = locales.ScmCommitAll()
	}
	tip := locales.ScmCommitTip()
	switch {
	case g.amend:
		tip = locales.ScmAmendTip()
	case staged == 0 && others > 0:
		tip = locales.ScmCommitAllTip()
	}
	tip += " (" + keyText("CmdOrCtrl+Enter") + ")"
	committing := g.label() == locales.BusyCommitting()
	idle := !g.commanding() && (g.amend || staged+others > 0)
	// In the accent color while it commits, or can; gray while there is
	// nothing to commit or another command runs, its menu still there.
	bg, hover, pressed, fg := style.Palette.Accent, style.Palette.AccentHover, style.Palette.AccentPressed, style.Palette.AccentText
	if !idle && !committing {
		p := a.app.pal
		bg, fg = p.text.Alpha(0.06).Over(p.chrome), p.faint
		hover, pressed = p.text.Alpha(0.1).Over(p.chrome), p.text.Alpha(0.13).Over(p.chrome)
	}
	ui.Row().Key("commit").Style(style.Height(28)).Children(func() {
		main := ui.ButtonBase().Key("commit-main").Style(style.Grow(1), style.Height(28), style.Justify(style.Center), style.Align(style.Center), style.Gap(6), style.Background(bg), style.Radius(6, 0, 0, 6)).Label(label).Tooltip(tip).Disabled(!idle)
		if idle {
			main.Style(style.Hover(style.Background(hover)), style.Pressed(style.Background(pressed)))
		}
		main.Style(hoverFade)
		main.Children(func() {
			if committing {
				ui.Spinner().Style(style.Width(12), style.Height(12))
				ui.Text(locales.BusyCommitting()).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(fg), style.SingleLine(true))
				return
			}
			ui.Icon(iconCheck).Style(style.FontSize(14), style.TextColor(fg))
			ui.Text(label).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(fg), style.SingleLine(true))
		})
		main.OnClick(func() {
			if idle {
				a.commit(false)
			}
		})
		ui.Box().Style(style.Width(1), style.Height(28), style.Background(fg.Alpha(0.28).Over(bg)))
		more := ui.ButtonBase().Key("commit-more").Style(style.Width(28), style.Height(28), style.Justify(style.Center), style.Align(style.Center), style.Background(bg), style.Radius(0, 6, 6, 0)).Label(locales.ScmMoreCommitActions()).Tooltip(locales.ScmMoreCommitActions())
		more.Style(style.Hover(style.Background(hover)), style.Pressed(style.Background(pressed)), hoverFade)
		more.Children(func() { ui.Icon(iconChevronDown).Style(style.FontSize(14), style.TextColor(fg)) })
		more.Menu(a.commitMenu)
	})
}

// commitMenu is the menu of the ways to commit.
func (a *gitContext) commitMenu(m *ui.Menu) {
	g := a.git
	st := g.status
	busy, moving := g.commanding(), !g.canMutate()
	none := st == nil || len(st.Entries) == 0 && !g.amend
	m.Item(locales.CmdGitCommit()).Shortcut(ui.Cmd, ui.KeyEnter).Disabled(busy || none).OnClick(func() {
		a.app.post(func() { a.commit(false) })
	})
	m.Item(locales.CmdGitCommitPush()).Disabled(busy || none).OnClick(func() {
		a.app.post(func() { a.commit(true) })
	})
	m.Separator()
	m.Item(locales.CmdGitAmend()).Checked(g.amend).Disabled(moving || st == nil || st.Head == "").OnClick(func() {
		a.app.post(func() {
			if g.amend {
				g.amend, g.message = false, ""
				return
			}
			a.startAmend()
		})
	})
	m.Item(locales.CmdGitUndoCommit()).Disabled(moving || st == nil || st.Head == "").OnClick(func() {
		a.app.post(a.undoCommit)
	})
}

// scmNoRepo is the view of a folder outside a work tree: what that means,
// and a button to make it one.
func (a *app) scmNoRepo() {
	p := a.pal
	ui.Column().Style(style.Padding(28, 20, 16, 20), style.Gap(8), style.Align(style.Center)).Children(func() {
		popUp(ui.Box().Key("badge").Style(style.Width(44), style.Height(44)).Style(style.Radius(22), style.Background(p.text.Alpha(0.06)), style.Justify(style.Center), style.Align(style.Center))).Children(func() {
			ui.Icon(iconBranch).Style(style.FontSize(20), style.TextColor(p.muted))
		})
		ui.Text(locales.ScmNoRepo()).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.text), style.Margin(4, 0, 0, 0))
		ui.Text(locales.ScmNoRepoDetail()).
			Style(style.FontSize(12), style.TextColor(p.muted), style.TextAlign(style.Center), style.LineHeight(1.45))
		ui.Box().Style(style.Height(4))
		ui.PrimaryButton(locales.ScmInitRepo()).Style(style.Width(style.Fill)).OnClick(func() {
			a.initRepo()
		})
	})
}

// scmClean is the view of a work tree with no changes: that it is clean,
// and how its branch stands with its upstream, with buttons to bring them
// level.
func (a *gitContext) scmClean() {
	p := a.app.pal
	g := a.git
	st := g.status
	ui.Column().Style(style.Padding(24, 20, 16, 20), style.Gap(6), style.Align(style.Center)).Children(func() {
		popUp(ui.Box().Key("badge").Style(style.Width(44), style.Height(44)).Style(style.Radius(22), style.Background(p.added.Alpha(0.13)), style.Justify(style.Center), style.Align(style.Center))).Children(func() {
			ui.Icon(iconCheck).Style(style.FontSize(20), style.TextColor(p.added))
		})
		ui.Text(locales.DiffNoChanges()).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.text), style.Margin(6, 0, 0, 0))
		note := locales.ScmTreeClean()
		switch {
		case st.Branch == "":
		case st.Upstream == "" && len(g.remotes) == 0:
			note = locales.ScmBranchClean(st.Branch)
		case st.Upstream == "":
			note = locales.ScmBranchUnpublished(st.Branch)
		case st.Ahead > 0 && st.Behind > 0:
			note = locales.ScmBranchAheadBehind(st.Branch, st.Ahead, st.Upstream, st.Behind)
		case st.Ahead > 0:
			note = locales.ScmBranchAhead(st.Branch, st.Ahead, st.Upstream)
		case st.Behind > 0:
			note = locales.ScmBranchBehind(st.Branch, st.Behind, st.Upstream)
		default:
			note = locales.ScmBranchUpToDate(st.Branch, st.Upstream)
		}
		ui.Text(note).Style(style.FontSize(12), style.TextColor(p.muted), style.TextAlign(style.Center), style.LineHeight(1.45))
		busy := !g.canMutate()
		button := func(icon *ui.SVG, label string, primary bool, fn func()) {
			ui.Box().Style(style.Height(4))
			var b ui.Element
			if primary {
				b = ui.PrimaryButton("").Key(label)
			} else {
				b = ui.Button("").Key(label)
			}
			b.Style(style.Width(style.Fill)).Style(style.Justify(style.Center)).Disabled(busy).Label(label).Children(func() {
				ui.Icon(icon).Style(style.FontSize(14))
				ui.Text(label).Style(style.SingleLine(true))
			})
			b.OnClick(func() {
				fn()
			})
		}
		switch {
		case st.Branch == "":
		case st.Upstream == "" && len(g.remotes) > 0:
			button(iconPush, locales.ScmPublishBranch(), true, a.push)
		case st.Upstream == "":
		case st.Behind > 0:
			button(iconPull, locales.ScmPullCommits(st.Behind), true, a.pull)
			if st.Ahead > 0 {
				button(iconPush, locales.ScmPushCommits(st.Ahead), false, a.push)
			}
		case st.Ahead > 0:
			button(iconPush, locales.ScmPushCommits(st.Ahead), true, a.push)
		}
	})
}

// scmHeader is the row heading a group: a click opens or closes it.
func (a *gitContext) scmHeader(r scmRow, action *func()) {
	p := a.app.pal
	row := ui.Row().Style(style.Grow(1), style.Gap(4), style.Align(style.Center), style.Height(scmRowHeight), style.Background(p.chrome))
	hovered := hovered(row, a.scmKey(r.key))
	row.Children(func() {
		chevron(!a.scm.collapsed[r.group]).Style(style.FontSize(12), style.TextColor(p.muted))
		size, spacing := p.titleLook(11, 0.4)
		ui.Text(p.title(groupName(r.group))).Style(style.FontSize(size), style.FontWeight(600), style.LetterSpacing(spacing), style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1))
		ui.Spacer()
		if r.group == groupCommits && len(a.app.repositories.contexts) > 1 {
			if a.app.repositoryButton(false) {
				a.app.post(func() {})
			}
		}
		if hovered {
			paths := a.groupPaths(r.group)
			switch r.group {
			case groupStaged:
				a.app.smallButton(iconFiles, locales.ScmOpenStaged(), func() {
					a.app.post(func() { a.showChanges(diffTarget{base: diffStaged}, true) })
				})
				a.app.smallButton(iconMinus, locales.ScmUnstageAll(), func() {
					a.app.post(func() { a.unstage(paths...) })
				})
			case groupChanges, groupUntracked:
				a.app.smallButton(iconFiles, locales.CmdGitOpenChanges(), func() {
					a.app.post(func() { a.showChanges(diffTarget{base: diffIndex}, true) })
				})
				a.app.smallButton(iconUndo, locales.ScmDiscardAll(), func() {
					a.app.post(func() { a.discard(a.groupEntries()[r.group]...) })
				})
				a.app.smallButton(iconPlus, locales.CmdGitStageAll(), func() {
					a.app.post(func() { a.stage(paths...) })
				})
			case groupMerge:
				a.app.smallButton(iconPlus, locales.ScmStageAllMerge(), func() {
					a.app.post(func() { a.stage(paths...) })
				})
			}
		}
		// The toggle of every branch stays, in the accent, while it is on.
		if all := a.app.settings.ScmAllBranches; r.group == groupCommits && (hovered || all) {
			tip := locales.ScmShowAllBranches()
			if all {
				tip = locales.ScmShowCurrentBranch()
			}
			b := ui.ButtonBase().Key("commits:all").Style(style.Width(20), style.Height(20)).Style(style.Radius(4), style.Justify(style.Center), style.Align(style.Center)).
				Label(tip).Tooltip(tip)
			col := style.Of(style.TextColor(p.muted), style.GroupHover(style.TextColor(p.text)))
			if all {
				col = style.TextColor(p.accent)
			}
			b.Style(style.Hover(style.Background(p.hover)), hoverFade).Group()
			pressPose(b)
			b.Children(func() {
				ui.Icon(iconBranch).Style(style.FontSize(13), col)
			})
			b.OnClick(func() {
				a.app.post(a.toggleAllBranches)
			})
		}
		ui.Text(fmt.Sprint(r.count)).Style(style.FontSize(10.5), style.TextColor(p.muted), style.Padding(0, 5), style.Radius(8), style.Background(p.hover)).
			ContentTransition(ui.ContentTransition{Numeric: true})
	})
	row.OnClick(func() {
		a.app.post(func() { a.scm.collapsed[r.group] = !a.scm.collapsed[r.group] })
	})
}

// scmFade has the row of key fade in as it comes: in a group or a folder
// just opened, or for a file just changed. The rows shown at first, or
// once the section or the layout changes, show at once.
func (a *gitContext) scmFade(row ui.Element, key string) {
	c := ui.Current()
	s := a.scm
	now := c.Now()
	if s.appearGen != s.rowsGen {
		scope := [2]int{int(s.rowsSection), 0}
		if s.rowsTree {
			scope[1] = 1
		}
		rows := s.rows
		s.appear.note(len(rows), func(i int) string { return rows[i].key }, now, scope != s.appearScope)
		s.appearGen, s.appearScope = s.rowsGen, scope
	}
	if k := s.appear.shown(key, now); k < 1 {
		row.Style(ui.LiveOpacity(k))
		animationFrame()
	}
}

// scmFile is the row of a changed file: a click shows its changes.
func (a *gitContext) scmFile(r scmRow, action *func()) {
	p := a.app.pal
	e := r.e
	indent := float32(14)
	tree := a.app.settings.ScmTree
	if tree {
		indent = treeIndent(r.depth) + 16
	}
	row := ui.Row().Style(style.Grow(1), style.Gap(6), style.Align(style.Center), style.Height(scmRowHeight), style.Padding(0, 0, 0, indent))
	a.scmFade(row, r.key)
	if tree {
		a.app.scmGuides(row, r.depth)
	}
	if a.scm.selection.Has(r.key) {
		row.Style(style.Background(p.active))
	}
	hovered := hovered(row, a.scmKey(r.key))
	row.ContextMenu(func(m *ui.Menu) { a.scmFileMenu(m, r, action) })
	letter := e.Letter()
	if e.Submodule() {
		row.Tooltip(submoduleDescription(e, r.group == groupStaged))
	}
	if r.group == groupStaged {
		letter = e.X
	}
	if letter != 'D' && !e.Submodule() {
		a.app.dragFile(row, &fileDrag{path: e.Path})
	}
	row.Children(func() {
		name := filepath.Base(e.Path)
		icon, col := entryIcon(p, e, name)
		iconElement(icon, 14, col)
		label := ui.Text(name).Style(style.FontSize(13), style.SingleLine(true), style.NoShrink(true), style.TextColor(gitColor(p, letter)))
		if letter == 'D' {
			label.Style(style.Strikethrough(true))
		}
		if e.Link {
			linkMark(p)
		}
		rel := a.git.repo.Rel(e.Path)
		// Rel is a slash path. filepath.Dir on Windows prints src\lib for
		// a remote file, which is not the folder on the host.
		dir := filepath.Dir(rel)
		if remote.Is(e.Path) {
			dir = path.Dir(rel)
		}
		if dir != "." && !tree {
			ui.Text(dir).Style(style.FontSize(11.5), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1))
		}
		if e.Submodule() {
			state := locales.ScmSubmoduleContentLabel()
			if r.group == groupStaged || len(e.Sub) == 4 && e.Sub[1] == 'C' {
				state = locales.ScmSubmoduleCommitLabel()
				if r.group != groupStaged && e.Dirty() {
					state += " · " + locales.ScmSubmoduleContentLabel()
				}
			}
			ui.Text(state).Style(style.FontSize(10.5), style.TextColor(p.muted), style.SingleLine(true), style.Shrink(2))
		}
		ui.Spacer()
		if hovered {
			if letter != 'D' {
				a.app.smallButton(iconOpenFile, openLabel(e), func() {
					a.app.post(func() { a.app.openPath(e.Path, true) })
				})
			}
			switch r.group {
			case groupStaged:
				a.app.smallButton(iconMinus, locales.UnstageChanges(), func() {
					a.app.post(func() { a.toggleStaged(r) })
				})
			case groupMerge:
				a.app.smallButton(iconMerge, locales.MergeSolveConflicts(), func() {
					a.app.post(func() { a.app.openMerge(e.Path, true) })
				})
			default:
				if r.group != groupMerge && !e.Submodule() {
					a.app.smallButton(iconUndo, locales.DiscardChangesEllipsis(), func() {
						a.app.post(func() { a.discardChosen(r) })
					})
				}
				a.app.smallButton(iconPlus, locales.StageChanges(), func() {
					a.app.post(func() { a.toggleStaged(r) })
				})
			}
		}
		ui.Text(string(letter)).Style(style.FontSize(11), style.FontWeight(600), style.Font(a.app.font.family), style.Padding(0, 4, 0, 2), style.TextColor(gitColor(p, letter)), style.NoShrink(true))
	})
	row.OnClick(func() {
		mods := ui.Current().Modifiers()
		a.app.post(func() {
			for i, row := range a.scmRows() {
				if row.key == r.key {
					a.selectScmRow(i, mods)
					break
				}
			}
			if mods == 0 {
				a.openChange(r, true)
			}
		})
	})
}

// selectScmRow keeps a file's or a commit's range anchor independent of
// the diff preview and the list's keyboard cursor. File rows also handle
// dragging, so their pointer clicks do not reach the list's built-in
// selection handler. Rows of another list than row i's are let go.
func (a *gitContext) selectScmRow(i int, mods ui.Modifiers) {
	s := a.scm
	rows := a.scmRows()
	if i < 0 || i >= len(rows) || rows[i].choice() == "" {
		return
	}
	r := rows[i]
	list := r.choice()
	anchor := -1
	for j, row := range rows {
		if row.key == s.anchor && row.choice() == list {
			anchor = j
			break
		}
	}
	for _, row := range rows {
		if row.choice() != list {
			s.selection.Remove(row.key)
		}
	}
	switch {
	case mods&ui.Shift != 0 && anchor >= 0:
		s.selection.Clear()
		for j := min(anchor, i); j <= max(anchor, i); j++ {
			if rows[j].choice() == list {
				s.selection.Add(rows[j].key)
			}
		}
	case mods&ui.Cmd != 0:
		if s.selection.Has(r.key) {
			s.selection.Remove(r.key)
		} else {
			s.selection.Add(r.key)
		}
		s.anchor = r.key
	default:
		s.selection.Clear()
		s.selection.Add(r.key)
		s.anchor = r.key
	}
	s.row = i
	if mods != 0 && list == "commit:" {
		a.previewChosenCommits(rows, i)
	}
}

// previewChosenCommits shows the changes of the commits chosen in the
// history in the preview tab after a click or a key that chooses them: a
// single commit, or a choice that is not a range of them, shows the clicked
// row's commit alone; a range whose commits are each the first parent of the
// one above shows from the parent of its oldest to its newest.
func (a *gitContext) previewChosenCommits(rows []scmRow, clicked int) {
	newestAt, oldestAt := -1, -1
	for i := range rows {
		r := &rows[i]
		if r.commit == nil || !a.scm.selection.Has(r.key) {
			continue
		}
		if newestAt < 0 {
			newestAt = i
		}
		oldestAt = i
	}
	if newestAt < 0 {
		return
	}
	if newestAt == oldestAt {
		a.showHistoryCommit(*rows[newestAt].commit, false)
		return
	}
	// A range is the commits' changes when each is the first parent of the
	// one above; otherwise the diff would miss one chosen and bring in one
	// left out. A history's paths list only the commits that changed them,
	// so the rows cannot show that the commits between two of them are the
	// diff's: a range there opens only for commits that follow one another.
	count, above := 1, *rows[newestAt].commit
	for i := newestAt + 1; i <= oldestAt; i++ {
		r := &rows[i]
		if r.commit == nil {
			continue
		}
		if len(above.Parents) == 0 || r.commit.Hash != above.Parents[0] {
			// Not a range: the commit clicked shows alone, unless the
			// click took it out of the choice.
			alone := newestAt
			if clicked >= newestAt && clicked <= oldestAt && rows[clicked].commit != nil && a.scm.selection.Has(rows[clicked].key) {
				alone = clicked
			}
			a.showHistoryCommit(*rows[alone].commit, false)
			return
		}
		above, count = *r.commit, count+1
	}
	a.previewCommitRange(*rows[oldestAt].commit, *rows[newestAt].commit, count)
}

// previewCommitRange shows the changes of a range of commits in the
// preview tab: from the parent of its oldest, or the empty tree when it has
// none, to its newest.
func (a *gitContext) previewCommitRange(oldest, newest git.Commit, count int) {
	base := git.EmptyTree(oldest.Hash)
	if len(oldest.Parents) > 0 {
		base = oldest.Parents[0]
	}
	cm := git.Commit{Hash: rangeKey(commitRange{count: count, first: oldest.Hash, base: base, last: newest.Hash})}
	paths := slices.Clone(a.git.historyPaths)
	if len(paths) == 0 {
		a.previewCommit(cm)
		return
	}
	at := ""
	if a.git.historyFollow {
		// The file went by another name before a rename; the diff names
		// it by its name in the newest commit.
		at = a.fileOf(newest.Hash)
		paths = []string{at}
	}
	folder := len(paths) == 1 && !a.git.historyFollow
	a.showCommitPaths(cm, paths, at, false, a.app.settings.DiffHistoryOnly, folder)
}

// scmInput takes Copy and Select All of the Edit menu while the list has
// the keyboard: the menu, not the list, gets their keys, ⌘C and ⌘A.
func (a *gitContext) scmInput(ev ui.InputEvent, rows []scmRow) bool {
	if ev.Kind != ui.InputCommand {
		return false
	}
	switch ev.Text {
	case "copy":
		return a.copyChosenCommits(rows)
	case "selectAll":
		a.scm.selectAll = true
		return true
	}
	return false
}

// copyChosenCommits copies the short hashes of the commits chosen, one a
// line in the order of the list, or of the commit of the row the cursor
// is on when none are, and reports whether it copied any.
func (a *gitContext) copyChosenCommits(rows []scmRow) bool {
	s := a.scm
	var hashes []string
	for _, r := range rows {
		if r.commit != nil && s.selection.Has(r.key) {
			hashes = append(hashes, r.commit.Short())
		}
	}
	if len(hashes) == 0 && s.row >= 0 && s.row < len(rows) && rows[s.row].commit != nil {
		hashes = append(hashes, rows[s.row].commit.Short())
	}
	if len(hashes) == 0 {
		return false
	}
	a.app.services.WriteClipboard(strings.Join(hashes, "\n"))
	a.app.tell(note{message: locales.CopiedCommitHashes(len(hashes))})
	return true
}

// scmCommit is the row of a commit of the history: its lanes of the
// graph, who made it, its branches and tags, its subject, and how long
// ago it was made. A click chooses its row and shows the commit's changes
// in the preview tab, which Enter or a double click keeps; Cmd and Shift
// choose more commits with it.
func (a *gitContext) scmCommit(r scmRow, action *func()) {
	c := ui.Current()
	p := a.app.pal
	cm := r.commit
	g := a.git
	unpushed := g.unpushed[cm.Hash]
	head := g.status != nil && g.status.Head == cm.Hash
	badges := refBadges(cm.Refs)
	prs := a.prHeadsAt(cm.Hash)
	// What the card says past its fields, which the row's description
	// says too, for those who do not see the card.
	var extra []string
	if unpushed {
		extra = append(extra, strings.TrimPrefix(locales.ScmNotPushed(), " · "))
	}
	if len(cm.Parents) > 1 {
		extra = append(extra, strings.TrimPrefix(locales.ScmMerge(), " · "))
	}
	for _, pr := range prs {
		extra = append(extra, prHeadTip(pr))
	}
	if st, ok := a.checksOf(cm.Hash); ok {
		extra = append(extra, checksSummary(st))
	}
	tip := fmt.Sprintf("%s\n%s · %s · %s", cm.Subject, cm.Author, ago(cm.Time, time.Now()), cm.Short())
	if len(cm.CoAuthors) > 0 {
		tip += "\n" + locales.ScmCoAuthoredWith(coAuthorNames(cm.CoAuthors))
	}
	if len(badges) > 0 {
		names := make([]string, len(badges))
		for i, b := range badges {
			names[i] = b.label()
		}
		tip += "\n" + strings.Join(names, ", ")
	}
	for _, s := range extra {
		tip += "\n" + s
	}
	indent := float32(6)
	if r.at < 0 {
		indent = scmPanelContentIndent(r.depth)
	}
	row := ui.Row().Style(style.Grow(1), style.Gap(6), style.Align(style.Center), style.Height(scmRowHeight), style.Padding(0, 4, 0, indent))
	if wait := scmScrollQuiet - c.Now().Sub(a.scm.scrolledAt); wait > 0 {
		frameAfter(wait)
	} else {
		a.commitHoverCard(row, cm, extra)
	}
	row.Description(tip)
	a.scmFade(row, r.key)
	if a.scm.selection.Has(r.key) {
		row.Style(style.Background(p.active))
	}
	row.ContextMenu(func(m *ui.Menu) { a.scmCommitMenu(m, cm, head, action) })
	open := a.scm.openCommits[cm.Hash]
	graph := a.historyGraph()
	var gr *graphRow
	if r.at >= 0 && r.at < len(graph) {
		gr = &graph[r.at]
	}
	lanes := min(graphLanes(graph), graphMaxLanes)
	row.Children(func() {
		if r.at >= 0 {
			// The arrow that shows the files of the commit under it.
			label := locales.ScmShowCommitFiles()
			if open {
				label = locales.ScmHideCommitFiles()
			}
			b := ui.ButtonBase().Key("files:"+cm.Hash).Style(style.Width(12), style.Height(22)).Style(style.NoShrink(true), style.Justify(style.Center), style.Align(style.Center)).
				Label(label).Tooltip(label)
			b.Children(func() {
				chevron(open).Style(style.FontSize(12), style.TextColor(p.muted))
			})
			b.OnClick(func() {
				a.app.post(func() { a.toggleCommitOpen(*cm) })
			})
			ui.Box().Style(style.Width(graphLaneW*float32(lanes-1)+12), style.Height(22)).Style(style.NoShrink(true)).Draw(func(pt *ui.Painter, b ui.Rect) {
				if gr != nil {
					a.app.paintGraphRow(pt, b, gr, cm, head)
				}
			})
		}
		ring := p.chrome
		if a.scm.selection.Has(r.key) {
			ring = mix(p.chrome, p.active.Alpha(1), float32(p.active.A)/255)
		}
		a.app.commitAvatar(cm.Author, cm.Email, cm.CoAuthors, 15, ring)
		lane := p.accent
		if gr != nil {
			lane = graphColor(p, gr.color)
		}
		// The row's lead, before its badges: its indent, the graph and
		// the author.
		lead := indent + 15 + 6
		if r.at >= 0 {
			lead += 12 + 6 + graphLaneW*float32(lanes-1) + 12 + 6
		}
		// The pull requests whose head it is go first, then its refs.
		n := len(prs) + len(badges)
		shown, badgeW := a.app.badgeRoom(n, indent-6, lead)
		for i := range n {
			if i == shown && n > shown {
				ui.Textf("+%d", n-i).Style(style.FontSize(10.5), style.TextColor(p.muted), style.Padding(0, 4), style.Height(16), style.Radius(4), style.Background(p.hover), style.NoShrink(true))
				break
			}
			if i < len(prs) {
				a.prHeadChip(cm.Hash, prs[i], lane, badgeW, action)
				continue
			}
			a.app.refBadge(badges[i-len(prs)], lane, badgeW)
		}
		col := p.text
		switch {
		case len(cm.Parents) > 1:
			col = p.muted
		case !unpushed && !head:
			col = mix(p.text, p.muted, 0.35)
		}
		ui.Text(cm.Subject).Style(style.FontSize(12.5), style.TextColor(col), style.SingleLine(true), style.Shrink(1), style.MinWidth(24))
		ui.Spacer()
		if unpushed {
			ui.Icon(iconArrowUp).Style(style.FontSize(11), style.TextColor(p.accent), style.NoShrink(true))
		} else if a.hasCommitChecks() {
			// How its checks went, in room every pushed row keeps.
			a.commitChecksIcon(cm.Hash, action)
		}
		ui.Text(shortAgo(cm.Time, time.Now())).Style(style.FontSize(11), style.TextColor(p.faint), style.NoShrink(true), style.Padding(0, 2, 0, 0))
	})
	row.OnClick(func() {
		mods := ui.Current().Modifiers()
		a.app.post(func() {
			for i, row := range a.scmRows() {
				if row.key == r.key {
					a.selectScmRow(i, mods)
					break
				}
			}
			if mods&(ui.Cmd|ui.Shift) == 0 {
				a.showHistoryCommit(*cm, false)
			}
		})
	})
}

// graphLaneW is how far apart the lanes of the history's graph are, and
// graphMaxLanes how many it shows: those past it run along its edge.
const (
	graphLaneW    = 10
	graphMaxLanes = 6
)

// badgeRoom is how many of n badges a commit's row shows, and how wide
// each is at most: those that fit beside the start of its subject and its
// time, past its lead, sharing the room, none narrower than a few letters.
func (a *app) badgeRoom(n int, indented, lead float32) (shown int, w float32) {
	const gap, more, least, widest = 6, 30, 48, 110
	shown = min(a.badgesShown(indented), n)
	room := a.window.SidebarWidth - lead - 110
	for ; shown > 0; shown-- {
		r := room
		if shown < n {
			r -= more
		}
		if w = r/float32(shown) - gap; w >= least || shown == 1 {
			return shown, min(max(w, 40), widest)
		}
	}
	return 0, widest
}

// badgesShown is how many branches and tags a commit's row shows before
// it counts the rest: more as the sidebar widens, fewer as the row is
// indented past the history's, so its subject and time keep their room.
func (a *app) badgesShown(indented float32) int {
	return min(max(1+int((a.window.SidebarWidth-indented-240)/90), 1), 3)
}

// historyGraph returns the lanes of the history, laid out once for each
// read of it.
func (a *gitContext) historyGraph() []graphRow {
	g := a.git
	if g.graph == nil || g.graphOf != g.historyGen {
		g.graph, g.graphOf = layoutGraph(g.history), g.historyGen
	}
	return g.graph
}

// graphColor is the color of a lane of the graph: the accent, then
// the terminal's yellow, green, red, magenta and cyan.
func graphColor(p *palette, i int) style.Color {
	cols := [...]style.Color{p.accent, p.ansi[3], p.ansi[2], p.ansi[1], p.ansi[5], p.ansi[6]}
	return cols[i%len(cols)]
}

// paintGraphRow paints a row's lanes in b: those that lead to the commit
// down to its dot, those to its parents from it, and the rest straight
// through; then the dot, a ring for HEAD and a hollow one for a merge.
func (a *app) paintGraphRow(pt *ui.Painter, b ui.Rect, gr *graphRow, cm *git.Commit, head bool) {
	p := a.pal
	x := func(i int) float32 { return b.X + 6 + graphLaneW*float32(min(i, graphMaxLanes-1)) }
	top, mid, bottom := b.Y, b.Y+b.H/2, b.Y+b.H
	line := func(x1, y1, x2, y2 float32, col style.Color) {
		var path ui.Path
		path.MoveTo(x1, y1)
		if x1 == x2 {
			path.LineTo(x2, y2)
		} else {
			ym := (y1 + y2) / 2
			path.CubeTo(x1, ym, x2, ym, x2, y2)
		}
		pt.StrokePath(&path, 1.5, col)
	}
	for i, l := range gr.above {
		if l.hash == "" {
			continue
		}
		if l.hash == cm.Hash {
			line(x(i), top, x(gr.lane), mid, graphColor(p, l.color))
		} else {
			line(x(i), top, x(i), mid, graphColor(p, l.color))
		}
	}
	for i, l := range gr.below {
		if l.hash == "" {
			continue
		}
		through := i != gr.lane && i < len(gr.above) && gr.above[i].hash == l.hash
		if through || !gr.from[i] {
			line(x(i), mid, x(i), bottom, graphColor(p, l.color))
		}
		if gr.from[i] {
			line(x(gr.lane), mid, x(i), bottom, graphColor(p, l.color))
		}
	}
	col := graphColor(p, gr.color)
	cx := x(gr.lane)
	switch {
	case head:
		dot := ui.Rect{X: cx - 5, Y: mid - 5, W: 10, H: 10}
		pt.Fill(dot, p.chrome, 5)
		pt.Border(dot, col, 2, 5)
	case gr.merge:
		dot := ui.Rect{X: cx - 3.5, Y: mid - 3.5, W: 7, H: 7}
		pt.Fill(dot, p.chrome, 3.5)
		pt.Border(dot, col, 1.5, 3.5)
	default:
		pt.Fill(ui.Rect{X: cx - 4, Y: mid - 4, W: 8, H: 8}, col, 4)
	}
}

// refBadge is a branch or tag a commit's row shows: a branch of a remote
// at the same commit as the local one of its name goes in the local's,
// its remotes listed.
type refBadge struct {
	git.Ref
	remotes []string
}

// label is what a badge says, as "main ⇄ origin".
func (b refBadge) label() string {
	if len(b.remotes) == 0 {
		return b.Name
	}
	return b.Name + " ⇄ " + strings.Join(b.remotes, ", ")
}

// refBadges returns the badges of a commit's refs: HEAD when detached,
// the branch checked out, the other branches, those of remotes, then
// the tags.
func refBadges(refs []git.Ref) []refBadge {
	local := map[string]int{}
	var out []refBadge
	rank := func(r git.Ref) int {
		switch {
		case r.Kind == git.RefHead:
			return 0
		case r.Head:
			return 1
		case r.Kind == git.RefBranch:
			return 2
		case r.Kind == git.RefRemote:
			return 3
		}
		return 4
	}
	sorted := slices.Clone(refs)
	slices.SortStableFunc(sorted, func(x, y git.Ref) int { return rank(x) - rank(y) })
	for _, r := range sorted {
		if r.Kind == git.RefRemote {
			if remote, name, ok := strings.Cut(r.Name, "/"); ok {
				if i, ok := local[name]; ok {
					out[i].remotes = append(out[i].remotes, remote)
					continue
				}
			}
		}
		if r.Kind == git.RefBranch {
			local[r.Name] = len(out)
		}
		out = append(out, refBadge{Ref: r})
	}
	return out
}

// refBadge shows a branch or tag of a commit's row, in its lane's color:
// a branch of a remote fainter, and a tag in the plain colors.
func (a *app) refBadge(b refBadge, lane style.Color, maxW float32) {
	p := a.pal
	fg, bg, icon := lane, lane.Alpha(0.16), iconBranch
	switch b.Kind {
	case git.RefRemote:
		fg, bg = mix(lane, p.muted, 0.4), lane.Alpha(0.08)
	case git.RefTag:
		fg, bg, icon = p.text, p.hover, iconTag
	case git.RefHead:
		icon = nil
	}
	weight := 500
	if b.Head || b.Kind == git.RefHead {
		weight = 700
	}
	ui.Row().Style(style.Gap(3), style.Align(style.Center), style.Height(16), style.Padding(0, 5, 0, 4), style.Radius(4), style.Background(bg), style.MaxWidth(maxW), style.NoShrink(true)).Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(style.FontSize(10), style.TextColor(fg), style.NoShrink(true))
		}
		ui.Text(b.label()).Style(style.FontSize(11), style.FontWeight(style.Weight(weight)), style.TextColor(fg), style.SingleLine(true), style.Shrink(1))
	})
}

// scmCommitMenu is the menu of a commit of the history, in the order of
// Sourcetree's: checking it out and bringing it into the branch, refs at
// it, moving the branch by it, going on with a command stopped for
// conflicts, then copying.
func (a *gitContext) scmCommitMenu(m *ui.Menu, cm *git.Commit, head bool, action *func()) {
	g := a.git
	busy := g.commanding()
	var op git.Op
	if g.status != nil {
		op = g.status.Op
	}
	// The commands that change the work tree wait for one running or stopped.
	moving := !g.canMutate()
	branch := a.branch()
	in := a.inHead(cm.Hash)
	m.Item(locales.CmdGitOpenChanges()).OnClick(func() {
		a.app.post(func() { a.showCommit(*cm, true) })
	})
	if _, ok := a.checksOf(cm.Hash); ok || a.git.ghOK {
		m.Item(locales.PrShowChecks()).Disabled(!ok).OnClick(func() {
			a.app.post(func() { a.openCommitChecks(cm.Hash) })
		})
	}
	m.Separator()
	m.Item(locales.ScmCheckOutEllipsis()).Disabled(moving || head).OnClick(func() {
		a.app.post(func() { a.checkOutCommit(*cm) })
	})
	m.Item(locales.ScmMergeInto(branch)).Disabled(moving || in).OnClick(func() {
		a.app.post(func() { a.mergeCommit(*cm) })
	})
	m.Item(locales.ScmRebaseOnto(branch)).Disabled(moving || in).OnClick(func() {
		a.app.post(func() { a.rebaseOnto(*cm) })
	})
	m.Separator()
	m.Item(locales.ScmCreateTagHere()).Disabled(moving).OnClick(func() {
		a.app.post(func() { a.askRefAt(*cm, true) })
	})
	m.Item(locales.ScmCreateBranchHere()).Disabled(moving).OnClick(func() {
		a.app.post(func() { a.askRefAt(*cm, false) })
	})
	m.Separator()
	m.Item(locales.ScmResetTo(branch)).Disabled(moving || head).OnClick(func() {
		a.app.post(func() { a.resetTo(*cm) })
	})
	m.Item(locales.ScmRevertCommit()).Disabled(moving).OnClick(func() {
		a.app.post(func() { a.revertCommit(*cm) })
	})
	m.Item(locales.ScmCherryPickCommit()).Disabled(moving || in).OnClick(func() {
		a.app.post(func() { a.cherryPick(*cm) })
	})
	if op != "" {
		m.Separator()
		m.Item(locales.ScmContinueOp(opTitle(op))).Disabled(busy).OnClick(func() {
			a.app.post(a.continueOp)
		})
		m.Item(locales.ScmAbortOp(opTitle(op))).Disabled(busy).OnClick(func() {
			a.app.post(a.abortOp)
		})
	}
	m.Separator()
	m.Item(locales.CopyCommitHash()).OnClick(func() {
		a.app.services.WriteClipboard(cm.Hash)
	})
	m.Item(locales.ScmCopyCommitMessage()).OnClick(func() {
		msg := cm.Subject
		if cm.Body != "" {
			msg += "\n\n" + cm.Body
		}
		a.app.services.WriteClipboard(msg)
	})
	for _, r := range cm.Refs {
		if r.Kind == git.RefHead {
			continue
		}
		name := r.Name
		m.Item(locales.ScmCopyQuoted(name)).OnClick(func() {
			a.app.services.WriteClipboard(name)
		})
	}
	if head {
		m.Separator()
		m.Item(locales.CmdGitUndoCommit()).Disabled(moving).OnClick(func() {
			a.app.post(a.undoCommit)
		})
	}
	a.commitToolsMenu(m, *cm, head, action)
}

// toggleAllBranches has the commits show every branch and tag, or only
// the branch checked out.
func (a *gitContext) toggleAllBranches() {
	a.app.settings.ScmAllBranches = !a.app.settings.ScmAllBranches
	a.app.settings.Changed()
}

// scmMore is the row after the commits of the history, which reads more.
func (a *gitContext) scmMore(action *func()) {
	p := a.app.pal
	row := ui.Row().Style(style.Grow(1), style.Height(scmRowHeight), style.Padding(0, 0, 0, 24), style.Align(style.Center))
	hovered := hovered(row, a.scmKey("more"))
	row.Children(func() {
		col := p.muted
		if hovered {
			col = p.accent
		}
		ui.Text(locales.ScmShowMoreCommits()).Style(style.FontSize(12), style.TextColor(col))
	})
	row.OnClick(func() {
		a.app.post(func() { a.git.historyN = max(a.git.historyN, historyPage) + historyPage })
	})
}

// scmScope is the row of the paths whose history the commits are: the
// file's, the folder's or their count, and the button that shows the
// branch's history again.
func (a *gitContext) scmScope() {
	p := a.app.pal
	row := ui.Row().Style(style.Grow(1), style.Height(scmRowHeight), style.Padding(0, 4, 0, 6), style.Align(style.Center))
	row.Tooltip(a.historyTip())
	row.Children(func() {
		ui.Box().Style(style.Width(12), style.Height(scmRowHeight))
		chip := ui.Row().Style(style.Height(20), style.MaxWidth(style.Percent(100)), style.Gap(4), style.Padding(0, 2, 0, 5), style.Radius(5), style.Align(style.Center), style.Background(p.hover))
		chip.Children(func() {
			ui.Icon(a.historyIcon()).Style(style.FontSize(11), style.NoShrink(true), style.TextColor(p.muted))
			ui.Text(a.historyLabel()).Style(style.FontSize(11.5), style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			a.app.smallButton(iconX, locales.ScmPathHistoryClear(), func() {
				a.app.post(a.clearHistory)
			})
		})
	})
}

// scmEmpty says that no commit changed the paths whose history is read,
// or why their history could not be read.
func (a *gitContext) scmEmpty() {
	p := a.app.pal
	ui.Row().Style(style.Grow(1), style.Height(scmRowHeight), style.Padding(0, 4, 0, 12), style.Align(style.Center)).Tooltip(a.git.historyErr).Children(func() {
		ui.Box().Style(style.Width(12), style.Height(scmRowHeight))
		ui.Text(a.historyEmpty()).Style(style.FontSize(11.5), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1))
	})
}

// historyEmpty is what the row under an empty history's scope says: why
// it could not be read, or that no commit changed its paths.
func (a *gitContext) historyEmpty() string {
	if err := a.git.historyErr; err != "" {
		line, _, _ := strings.Cut(strings.TrimSpace(err), "\n")
		return line
	}
	return locales.ScmPathHistoryNone(a.historyLabel())
}

// shortAgo says how long before now t was, in a few letters.
func shortAgo(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dw", int(d/(7*24*time.Hour)))
	case d < 365*24*time.Hour:
		return fmt.Sprintf("%dmo", int(d/(30*24*time.Hour)))
	}
	return fmt.Sprintf("%dy", int(d/(365*24*time.Hour)))
}

// treeIndent is how far in a row of the tree depth folders deep starts.
func treeIndent(depth int) float32 { return 4 + float32(depth)*treeStep }

// scmGuides paints the indent guides of a row of the tree, depth folders
// deep: a line down from the arrow of each folder above it, as the
// Explorer draws them.
func (a *app) scmGuides(row ui.Element, depth int) {
	if depth == 0 {
		return
	}
	col := a.pal.guide
	row.Draw(func(pt *ui.Painter, r ui.Rect) {
		for k := range depth {
			pt.Fill(ui.Rect{X: r.X + treeIndent(k) + 6, Y: r.Y, W: 1, H: r.H}, col, 0)
		}
	})
}

// scmFolder is the row of a folder of the tree: a click opens or closes
// it, and its buttons stage, unstage or discard every file in it.
func (a *gitContext) scmFolder(r scmRow, action *func()) {
	p := a.app.pal
	closed := a.scm.closedDirs[r.key]
	row := ui.Row().Style(style.Grow(1), style.Gap(4), style.Align(style.Center), style.Height(scmRowHeight), style.Padding(0, 0, 0, treeIndent(r.depth)))
	a.scmFade(row, r.key)
	a.app.scmGuides(row, r.depth)
	hovered := hovered(row, a.scmKey(r.key))
	row.Children(func() {
		folder, tint := folderIcon(p, r.name, !closed)
		chevron(!closed).Style(style.FontSize(12), style.TextColor(p.muted))
		iconElement(folder, 14, tint).Style(style.Margin(0, 2, 0, 0))
		ui.Text(r.name).Style(style.FontSize(13), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1))
		ui.Spacer()
		if !hovered {
			return
		}
		es := a.dirEntries(r.group, r.dir)
		var paths []string
		for _, e := range es {
			paths = append(paths, entryPaths(e, r.group == groupStaged)...)
		}
		switch r.group {
		case groupStaged:
			a.app.smallButton(iconMinus, locales.ScmUnstageFolder(), func() {
				a.app.post(func() { a.unstage(paths...) })
			})
		case groupChanges, groupUntracked:
			a.app.smallButton(iconUndo, locales.ScmDiscardFolder(), func() {
				a.app.post(func() { a.discard(es...) })
			})
			a.app.smallButton(iconPlus, locales.ScmStageFolder(), func() {
				a.app.post(func() { a.stage(paths...) })
			})
		case groupMerge:
			a.app.smallButton(iconPlus, locales.ScmStageFolder(), func() {
				a.app.post(func() { a.stage(paths...) })
			})
		}
	})
	row.OnClick(func() {
		a.app.post(func() { a.toggleDir(r) })
	})
}

// scmFileMenu is the menu of a changed file's row.
func (a *gitContext) scmFileMenu(m *ui.Menu, r scmRow, action *func()) {
	e := r.e
	m.Item(locales.CmdGitOpenChanges()).Disabled(r.group == groupMerge).OnClick(func() {
		a.app.post(func() { a.openChange(r, true) })
	})
	if r.group == groupMerge {
		m.Item(locales.MergeSolveConflicts()).OnClick(func() {
			a.app.post(func() { a.app.openMerge(e.Path, true) })
		})
	}
	m.Item(openLabel(e)).Disabled(e.Letter() == 'D' && r.group != groupStaged).OnClick(func() {
		a.app.post(func() { a.app.openPath(e.Path, true) })
	})
	m.Separator()
	if r.group == groupStaged {
		m.Item(locales.UnstageChanges()).OnClick(func() {
			a.app.post(func() { a.toggleStaged(r) })
		})
	} else {
		m.Item(locales.StageChanges()).OnClick(func() {
			a.app.post(func() { a.toggleStaged(r) })
		})
		if r.group != groupMerge && !e.Submodule() {
			m.Item(locales.DiscardChangesEllipsis()).OnClick(func() {
				a.app.post(func() { a.discardChosen(r) })
			})
		}
	}
	m.Separator()
	m.Item(locales.ScmRevealInExplorer()).OnClick(func() {
		a.app.post(func() { a.app.showExplorer(); a.app.revealInTree(e.Path) })
	})
	m.Item(locales.CopyPath()).OnClick(func() {
		a.app.services.WriteClipboard(e.Path)
	})
}

// scmTitleActions is the button beside the view's title: the menu of the
// view's actions, Refresh among them. A button of its own for Refresh
// would leave the title no room.
func (a *gitContext) scmTitleActions() {
	if a.git.repo == nil {
		return
	}
	a.app.iconButton(iconMore, locales.ScmMoreActions(), false).Menu(a.scmMenu)
}

// scmMenu is the menu of the view's actions.
func (a *gitContext) scmMenu(m *ui.Menu) {
	g := a.git
	st := g.status
	m.Item(locales.CmdGitCommit()).Disabled(g.commanding()).OnClick(func() {
		a.app.post(func() { a.commit(false) })
	})
	m.Item(locales.CmdGitCommitPush()).Disabled(g.commanding()).OnClick(func() {
		a.app.post(func() { a.commit(true) })
	})
	m.Item(locales.CmdGitAmend()).Disabled(st == nil || st.Head == "").OnClick(func() {
		a.app.post(a.startAmend)
	})
	m.Item(locales.CmdGitUndoCommit()).Disabled(!g.canMutate() || st == nil || st.Head == "").OnClick(func() {
		a.app.post(a.undoCommit)
	})
	m.Separator()
	groups := a.groupEntries()
	m.Item(locales.CmdGitOpenAllChanges()).Disabled(len(groups[groupStaged])+len(groups[groupChanges])+len(groups[groupUntracked]) == 0).OnClick(func() {
		a.app.post(func() { a.openChangesTab(true) })
	})
	m.Separator()
	m.Item(locales.CmdGitStageAll()).Disabled(len(groups[groupChanges])+len(groups[groupUntracked])+len(groups[groupMerge]) == 0).OnClick(func() {
		a.app.post(a.stageAll)
	})
	m.Item(locales.ScmUnstageAll()).Disabled(len(groups[groupStaged]) == 0).OnClick(func() {
		a.app.post(func() { a.unstage(a.groupPaths(groupStaged)...) })
	})
	m.Item(locales.ScmDiscardAll()).Disabled(len(groups[groupChanges])+len(groups[groupUntracked]) == 0).OnClick(func() {
		a.app.post(func() { a.discard(append(groups[groupChanges], groups[groupUntracked]...)...) })
	})
	m.Separator()
	m.Item(locales.CmdGitStash()).Disabled(!a.canStash(false)).OnClick(func() {
		a.app.post(func() { a.askStash(false) })
	})
	m.Item(locales.CmdGitStashUntracked()).Disabled(!a.canStash(true)).OnClick(func() {
		a.app.post(func() { a.askStash(true) })
	})
	if len(g.stashes) == 0 {
		m.Item(locales.ScmStashes()).Disabled(true)
	} else {
		m.Submenu(locales.ScmStashes(), a.stashMenu)
	}
	m.Separator()
	if g.ghOK {
		if pr := a.currentPR(); pr != nil {
			m.Item(locales.PrOpenChanges()).OnClick(func() {
				a.app.post(func() { a.openPullRequest(pr.Number, prChanges) })
			})
			m.Item(locales.PrShowChecks()).Disabled(pr.Checks == git.ChecksNone).OnClick(func() {
				a.app.post(a.openChecks)
			})
		}
		m.Item(locales.CmdGitOpenPullRequest()).OnClick(func() {
			a.app.post(a.openPRPicker)
		})
		m.Separator()
	}
	m.Item(locales.CmdGitFetch()).Disabled(!g.canMutate()).OnClick(func() {
		a.app.post(a.fetch)
	})
	m.Item(locales.CmdGitPull()).Disabled(!g.canMutate()).OnClick(func() {
		a.app.post(a.pull)
	})
	m.Item(locales.CmdGitPush()).Disabled(!g.canMutate()).OnClick(func() {
		a.app.post(a.push)
	})
	m.Separator()
	m.Item(locales.ScmViewAsTree()).Checked(a.app.settings.ScmTree).OnClick(func() {
		a.app.post(func() {
			a.app.settings.ScmTree = !a.app.settings.ScmTree
			a.app.settings.Changed()
		})
	})
	m.Item(locales.ScmShowAllBranches()).Checked(a.app.settings.ScmAllBranches).OnClick(func() {
		a.app.post(a.toggleAllBranches)
	})
	m.Item(locales.Refresh()).OnClick(func() {
		a.app.post(func() {
			a.git.refsGen++
			a.gitChanged()
		})
	})
}

// smallButton is a small button of a row, showing an icon, which reports
// whether it was clicked.
func (a *app) smallButton(icon *ui.SVG, label string, fn func()) ui.Element {
	p := a.pal
	b := ui.ButtonBase().Key(label).Style(style.Width(20), style.Height(20), style.Radius(4), style.Justify(style.Center), style.Align(style.Center),
		style.Hover(style.Background(p.hover)), revealFade).Label(label).Tooltip(label).Group()
	pressPose(b)
	b.Children(func() {
		ui.Icon(icon).Style(style.FontSize(13), style.TextColor(p.muted), style.GroupHover(style.TextColor(p.text)))
	})
	return b.OnClick(fn)
}

// groupPaths returns the paths of the files of a group: of a file
// renamed and staged, where it was too, which unstaging puts back.
func (a *gitContext) groupPaths(g scmGroup) []string {
	var out []string
	for _, e := range a.groupEntries()[g] {
		out = append(out, entryPaths(e, g == groupStaged)...)
	}
	return out
}

// entryPaths returns the path of a file, and where it was renamed from
// when staged.
func entryPaths(e git.Entry, staged bool) []string {
	if staged && e.Orig != "" {
		return []string{e.Path, e.Orig}
	}
	return []string{e.Path}
}

// chooseScmFile chooses the row of a file of a diff in the view, as the
// diff scrolls to it.
func (a *gitContext) chooseScmFile(f *diffFile) {
	for i, r := range a.scm.rows {
		if !r.header && r.e.Path == f.path && (r.group == groupStaged) == (f.base == diffStaged) {
			a.scm.row = i
			if a.scm.section == scmChanges {
				a.app.repositories.cursor = a.git.repo.Root + ":" + r.key
			}
			return
		}
	}
}

// openChange shows the changes of a file of the view: those staged, or
// those not, or the three-way merge of one in conflict.
func (a *gitContext) openChange(r scmRow, focus bool) {
	switch r.group {
	case groupMerge:
		a.app.openMerge(r.e.Path, focus)
	case groupStaged:
		a.showChanges(diffTarget{path: r.e.Path, base: diffStaged}, focus)
	default:
		a.showChanges(diffTarget{path: r.e.Path, base: diffIndex}, focus)
	}
}

// openLabel is what opening a changed file is called: a submodule opens
// as a folder.
func openLabel(e git.Entry) string {
	if e.Submodule() {
		return locales.OpenFolder()
	}
	return locales.OpenFile()
}

// entryIcon is the icon of a changed file, or of a submodule, by its
// path, as the icon theme's associations may name its end, else name.
func entryIcon(p *palette, e git.Entry, name string) (*ui.SVG, style.Color) {
	if e.Submodule() {
		return folderIcon(p, cmp.Or(e.Path, name), false)
	}
	return fileIcon(p, cmp.Or(e.Path, name))
}

// scmActionEntries returns the chosen files on the same side of the index
// as r. An action on an unselected row still acts on that file alone.
func (a *gitContext) scmActionEntries(r scmRow) []git.Entry {
	if !a.scm.selection.Has(r.key) {
		return []git.Entry{r.e}
	}
	var es []git.Entry
	for _, row := range a.scmRows() {
		if row.file() && a.scm.selection.Has(row.key) && (row.group == groupStaged) == (r.group == groupStaged) {
			es = append(es, row.e)
		}
	}
	return es
}

// discardChosen discards the changes of the chosen files not staged, or
// of r alone when it is not chosen. Conflicts are left to be resolved.
func (a *gitContext) discardChosen(r scmRow) {
	if !a.scm.selection.Has(r.key) {
		a.discard(r.e)
		return
	}
	var es []git.Entry
	for _, row := range a.scmRows() {
		if row.file() && a.scm.selection.Has(row.key) && row.group != groupStaged && row.group != groupMerge {
			es = append(es, row.e)
		}
	}
	a.discard(es...)
}

// toggleStaged stages the chosen files, or unstages those already staged.
func (a *gitContext) toggleStaged(r scmRow) {
	var paths []string
	seen := map[string]bool{}
	for _, e := range a.scmActionEntries(r) {
		for _, path := range entryPaths(e, r.group == groupStaged) {
			if !seen[path] {
				paths = append(paths, path)
				seen[path] = true
			}
		}
	}
	if r.group == groupStaged {
		a.unstage(paths...)
	} else {
		a.stage(paths...)
	}
}

func (a *gitContext) stage(paths ...string) {
	if len(paths) == 0 {
		return
	}
	a.gitDo("", func(r *git.Repo) error { return r.Stage(paths...) }, nil)
}

func (a *gitContext) unstage(paths ...string) {
	if len(paths) == 0 {
		return
	}
	a.gitDo("", func(r *git.Repo) error { return r.Unstage(paths...) }, nil)
}

// stageAll stages every change, and the files Git does not track.
func (a *gitContext) stageAll() {
	groups := a.groupEntries()
	var paths []string
	for _, g := range []scmGroup{groupMerge, groupChanges, groupUntracked} {
		for _, e := range groups[g] {
			paths = append(paths, e.Path)
		}
	}
	a.stage(paths...)
}

// discard asks, then throws away the changes of files in the work tree
// that the index does not have: a tracked file is as the index has it
// again, and one Git does not track goes to the Trash. Submodules are
// left as they are, as git restore leaves them.
func (a *gitContext) discard(es ...git.Entry) {
	if !a.live() {
		return
	}
	es = slices.DeleteFunc(slices.Clone(es), git.Entry.Submodule)
	if len(es) == 0 {
		return
	}
	var tracked, untracked []string
	for _, e := range es {
		if e.Untracked() {
			untracked = append(untracked, e.Path)
		} else {
			tracked = append(tracked, e.Path)
		}
	}
	title := locales.DiscardFilesQuestion(len(es))
	if len(es) == 1 {
		title = locales.DiscardFileQuestion(filepath.Base(es[0].Path))
		if es[0].Untracked() {
			title = locales.MoveToTrashQuestion(filepath.Base(es[0].Path), trashName())
		}
	}
	msg := locales.CannotBeUndone()
	if len(untracked) > 0 {
		msg = locales.UntrackedGoTo(trashName())
		if a.app.conn != nil {
			msg = locales.UntrackedDeleted()
		}
	}
	a.app.present(&confirm{title: a.repositoryQuestion(title), message: msg, ok: locales.ButtonDiscard(), danger: true, run: func() {
		if !a.live() {
			return
		}
		if a.app.conn != nil && len(untracked) > 0 {
			// On the host, in the background.
			gone := slices.Clone(untracked)
			a.gitDo("", func(*git.Repo) error {
				for _, p := range gone {
					if err := vfs.RemoveAll(p); err != nil {
						return err
					}
				}
				return nil
			}, func() {
				a.app.tree.Refresh()
				a.app.indexRead.Invalidate()
			})
			untracked = nil
		}
		for _, p := range untracked {
			if err := a.app.host.trash(p); err != nil {
				a.app.fail("%s", locales.FailMoveTo(filepath.Base(p), trashName(), err.Error()))
			}
		}
		if a.app.tree != nil && len(untracked) > 0 {
			a.app.tree.Refresh()
			a.app.indexRead.Invalidate()
		}
		if len(tracked) > 0 {
			a.gitDo("", func(r *git.Repo) error { return r.Discard(tracked...) }, func() {
				// Open documents show the files as they are again, unsaved
				// changes too, as a step of undo.
				for _, p := range tracked {
					if i := a.app.docIndex(p); i >= 0 {
						a.app.reloadDoc(a.app.docs[i])
					}
				}
			})
		} else {
			a.gitChanged()
		}
	}})
}

// startAmend has the next commit amend the last, its message the last
// one's unless one is written.
func (a *gitContext) startAmend() {
	if !a.live() {
		return
	}
	g := a.git
	g.amend = true
	if strings.TrimSpace(g.message) != "" || g.repo == nil {
		return
	}
	r := g.repo
	bg.Go(func() {
		msg := r.LastMessage()
		a.app.post(func() {
			if g.repo == r && g.amend && strings.TrimSpace(g.message) == "" {
				g.message = msg
			}
		})
	})
}

// undoCommit takes back the last commit, keeping its changes staged and
// its message in the box, to commit again.
func (a *gitContext) undoCommit() {
	if !a.live() {
		return
	}
	if len(a.app.repositories.contexts) < 2 {
		a.undoCommitOf("")
		return
	}
	a.app.present(&confirm{title: a.repositoryQuestion(locales.CmdGitUndoCommit()), ok: locales.ButtonUndo(),
		run: func() { a.undoCommitOf("") }})
}

// undoCommitOf takes back the last commit when it is hash, or whatever it
// is for "": an Undo offered for a commit undoes it, not one made since.
func (a *gitContext) undoCommitOf(hash string) {
	if !a.live() {
		return
	}
	g := a.git
	if g.repo == nil || g.status == nil || g.status.Head == "" {
		return
	}
	var msg string
	a.gitDo(locales.BusyUndoingCommit(), func(r *git.Repo) error {
		if hash != "" && r.Head() != hash {
			return errors.New(locales.ErrCommitSince())
		}
		msg = r.LastMessage()
		return r.UndoCommit()
	}, func() {
		g.amend = false
		if strings.TrimSpace(g.message) == "" {
			g.message = msg
		}
	})
}

// commit commits what is staged with the message written, then pushes
// when push is set. With nothing staged it offers to stage every change
// first. Changed files are saved before.
func (a *gitContext) commit(push bool) {
	if !a.live() {
		return
	}
	g := a.git
	if g.repo == nil || g.commanding() || g.writing != nil {
		return
	}
	msg := strings.TrimSpace(g.message)
	if msg == "" {
		a.app.fail("%s", locales.WriteMessageFirst())
		return
	}
	for _, d := range a.app.docs {
		if d.path != "" && d.dirty() && a.owns(d.path) {
			a.app.saveDoc(d, nil)
		}
	}
	amend := g.amend
	run := func(stageAll bool) {
		var made string // the commit made
		a.gitDo(locales.BusyCommitting(), func(r *git.Repo) error {
			if stageAll {
				if err := r.Stage(r.Root); err != nil {
					return err
				}
			}
			if err := r.Commit(msg, amend); err != nil {
				return err
			}
			made = r.Head()
			return nil
		}, func() {
			g.message, g.amend = "", false
			switch {
			case push:
				a.push()
			case amend:
				a.app.tell(note{message: locales.AmendedLastCommit()})
			default:
				subject, _, _ := strings.Cut(msg, "\n")
				said := locales.Committed(ellipsize(subject, 48))
				if b := a.branch(); b != "" {
					said = locales.CommittedTo(ellipsize(subject, 48), b)
				}
				a.app.tell(note{message: said, label: locales.ButtonUndo(),
					action: func() { a.undoCommitOf(made) }})
			}
		})
	}
	groups := a.groupEntries()
	switch {
	case amend || len(groups[groupStaged]) > 0:
		run(false)
	case len(groups[groupMerge]) > 0:
		a.app.fail("%s", locales.ResolveMergeFirst())
	case g.status != nil && (g.status.Op == git.OpMerge || g.status.Op == git.OpRevert || g.status.Op == git.OpCherryPick) &&
		len(groups[groupChanges])+len(groups[groupUntracked]) == 0:
		run(false) // ends the merge, though its changes are all HEAD's
	case len(groups[groupChanges])+len(groups[groupUntracked]) > 0:
		a.app.present(&confirm{title: locales.StageAllQuestion(), ok: locales.StageAllCommit(),
			message: locales.NoStagedChanges(), run: func() { run(true) }})
	default:
		a.app.fail("%s", locales.NoChangesToCommit())
	}
}

// ellipsize cuts s to n runes, with an ellipsis where it was cut.
func ellipsize(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// initRepo makes the folder a Git repository.
func (a *app) initRepo() {
	if a.root == "" {
		return
	}
	root := a.root
	bg.Go(func() {
		err := git.Init(root)
		a.post(func() {
			if err != nil {
				a.gitFailed(err)
				return
			}
			if a.root == root {
				a.git = gitState{}
				a.ignoredRead.Invalidate()
			}
		})
	})
}

// showExplorer shows the files in the sidebar.
func (a *app) showExplorer() {
	a.window.SidebarClosed, a.window.SidebarView = false, ""
	a.settings.Changed()
	// The files take the keyboard, as in VS Code: arrows choose, and ⌘V
	// pastes into the folder chosen.
	a.focusFiles = true
}

// showSourceControl shows the changes in the sidebar.
func (a *app) showSourceControl() {
	a.window.SidebarClosed, a.window.SidebarView = false, "git"
	a.settings.Changed()
}

// activePaths returns the file of the tab shown, to stage or unstage.
func (a *app) activePaths() []string {
	if t := a.activeTab(); t != nil && t.path() != "" {
		return []string{t.path()}
	}
	return nil
}

// scmWorktreeMinW and scmBranchMinW are the least widths of the worktree and
// branch buttons: an icon with its padding, and for the branch its chevron and
// the gaps, the names shrinking to nothing. They decide whether the pull
// request badge shows whole, so a long name does not push it to its number.
const (
	scmWorktreeMinW = 30
	scmBranchMinW   = 46
)

// scmRemoteRowW is the narrowest source control row that keeps the fetch, pull
// and push buttons beside the branch when they show no counts: their three
// buttons and the worktree and branch buttons' least widths, with the gaps
// between them, need about 175 DIP.
const scmRemoteRowW = 180

// scmBranchRow is the row at the top of the source control view: the
// branch, which a click switches, and the buttons of its remote, which
// say how far it is ahead and behind.
func (a *gitContext) scmBranchRow() {
	row := ui.Row().Style(style.Height(30), style.Padding(0, 8, 0, 8), style.Gap(2), style.Align(style.Center))
	// The row spans the sidebar, as wide as it is.
	width := a.app.window.SidebarWidth - 1
	row.Children(func() {
		a.scmWorktreeButton(false)
		a.scmBranchButton(false)
		// The badge shows its number alone when the whole badge would leave no
		// room beside the worktree and branch buttons at their least width: a
		// long name shrinks to make room for it, so it does not decide.
		short := false
		if pr := a.currentPR(); pr != nil {
			full, _ := spanSize(ui.Span{Text: prBadgeLabel(pr), Style: style.FontSize(11.5)})
			full += 2*6 + 2
			if pr.Checks != git.ChecksNone {
				full += 12 + 5
			}
			short = width-2*8-scmWorktreeMinW-scmBranchMinW-2*2 < full
		}
		// The badge takes the room of its own, as last frame measured it.
		need := a.remoteRowNeed()
		if badge := a.prBadge(false, short); badge != nil {
			need += badge.Bounds().W + 2
		}
		ui.Spacer()
		// A narrow row keeps fetch, pull and push in the menu of the view's
		// title, which has all three; publish stays, as the menu lacks it.
		st := a.git.status
		if width >= need || st != nil && st.Branch != "" && st.Upstream == "" {
			a.scmActions()
		}
	})
}

// remoteRowNeed is the width the row needs to keep fetch, pull and push
// beside the branch: scmRemoteRowW without counts, and the width of each
// non-zero count with the gap before it.
func (a *gitContext) remoteRowNeed() float32 {
	need := float32(scmRemoteRowW)
	st := a.git.status
	if st == nil {
		return need
	}
	for _, n := range []int{st.Behind, st.Ahead} {
		if n > 0 {
			w, _ := spanSize(ui.Span{Text: fmt.Sprint(n), Style: style.Of(style.FontSize(11.5), style.FontWeight(600))})
			need += w + 3
		}
	}
	return need
}

// scmBranchButton also fits in a multi-repository header.
func (a *gitContext) scmBranchButton(compact bool) {
	p := a.app.pal
	branch := a.branch()
	if branch == "" {
		branch = locales.NoBranch()
	}
	b := ui.ButtonBase().Key("scm-branch").Style(style.Height(24), style.Padding(0, 6), style.Gap(5), style.Radius(5), style.Align(style.Center), style.Shrink(1)).Label(locales.BranchLabel(branch)).Tooltip(locales.CmdGitSwitchBranch()).Disabled(!a.git.canMutate())
	size := float32(12.5)
	if compact {
		b.Style(style.MaxWidth(100)).Style(style.Shrink(2))
		size = 11
	}
	col := p.text
	b.Style(style.Pressed(style.Background(p.hover)), style.Hover(style.Background(p.hover)))
	b.Style(hoverFade)
	b.Children(func() {
		ui.Icon(iconBranch).Style(style.FontSize(13), style.TextColor(p.muted))
		ui.Text(branch).Style(style.FontSize(size), style.FontWeight(500), style.TextColor(col), style.SingleLine(true), style.Shrink(1))
		ui.Icon(iconChevronDown).Style(style.FontSize(11), style.TextColor(p.faint))
	})
	b.OnClick(func() {
		a.openBranchPicker()
	})
}

// scmWorktreeButton is the folder of this repository's work tree, which a click
// opens the box of the worktrees for. It names a linked worktree's folder, and
// shows its icon alone otherwise, or when compact. It belongs to this
// repository, not the selected one, so the box it opens does too.
func (a *gitContext) scmWorktreeButton(compact bool) {
	p := a.app.pal
	name := filepath.Base(a.git.repo.Root)
	tip := locales.WorktreeStatusTip(name)
	b := ui.ButtonBase().Key("scm-worktree").Style(style.Height(24), style.Padding(0, 6), style.Gap(5), style.Radius(5), style.Align(style.Center), style.Shrink(1)).Label(tip).Tooltip(tip).Disabled(!a.git.canMutate())
	b.Style(style.Pressed(style.Background(p.hover)), style.Hover(style.Background(p.hover)))
	b.Style(hoverFade)
	linked := a.git.repo.Dir != a.git.repo.Common
	b.Children(func() {
		ui.Icon(iconFolderGit).Style(style.FontSize(13), style.TextColor(p.muted))
		if linked && !compact {
			ui.Text(name).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		}
	})
	b.OnClick(func() {
		a.openWorktreePicker()
	})
}

// scmActions are the buttons of the branch's remote: fetching, and
// pulling and pushing, which say how many commits they would bring, or
// publishing a branch that has no upstream yet.
func (a *gitContext) scmActions() {
	g := a.git
	st := g.status
	busy := !g.canMutate()
	if len(g.remotes) == 0 {
		return
	}
	a.app.syncButton("fetch", iconFetch, locales.CmdGitFetch(), 0).Disabled(busy).OnClick(func() {
		a.fetch()
	})
	if st != nil && st.Branch != "" && st.Upstream == "" {
		a.app.syncButton("publish", iconPush, locales.ScmPublishBranch(), 0).Disabled(busy).OnClick(func() {
			a.push()
		})
		return
	}
	behind, ahead := 0, 0
	if st != nil {
		behind, ahead = st.Behind, st.Ahead
	}
	pull, push := locales.CmdGitPull(), locales.CmdGitPush()
	if behind > 0 {
		pull = locales.ScmPullCount(behind)
	}
	if ahead > 0 {
		push = locales.ScmPushCount(ahead)
	}
	a.app.syncButton("pull", iconPull, pull, behind).Disabled(busy).OnClick(func() {
		a.pull()
	})
	a.app.syncButton("push", iconPush, push, ahead).Disabled(busy).OnClick(func() {
		a.push()
	})
}

// syncButton is a button of the branch's remote, with the count of the
// commits it would move beside its icon when there are any.
func (a *app) syncButton(key string, icon *ui.SVG, label string, count int) ui.Element {
	p := a.pal
	b := ui.ButtonBase().Key("sync:"+key).Style(style.Height(24), style.MinWidth(26), style.Padding(0, 5), style.Gap(3), style.Radius(5), style.Justify(style.Center), style.Align(style.Center)).Label(label).Tooltip(label)
	col := style.Of(style.TextColor(p.muted), style.GroupHover(style.TextColor(p.text)), style.GroupPressed(style.TextColor(p.text)))
	if count > 0 {
		col = style.TextColor(p.accent)
		b.Style(style.Background(p.accent.Alpha(0.12)), style.Hover(style.Background(p.accent.Alpha(0.2))), style.Pressed(style.Background(p.accent.Alpha(0.2))))
	} else {
		b.Style(style.Hover(style.Background(p.hover)), style.Pressed(style.Background(p.hover)))
	}
	b.Style(hoverFade).Group()
	pressPose(b)
	b.Children(func() {
		ui.Icon(icon).Style(style.FontSize(14), col)
		if count > 0 {
			ui.Text(fmt.Sprint(count)).Style(style.FontSize(11.5), style.FontWeight(600), col)
		}
	})
	return b
}
