package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/bg"
	"mayoi/internal/remote"
	"mayoi/internal/symbols"
	"mayoi/internal/vfs"
	"mayoi/internal/workspace"
	"mayoi/locales"
)

// crumb is a part of a file's path as the breadcrumbs show it: its name,
// and the folder it names, "" for the file itself or a name that is no
// folder, as a commit's.
type crumb struct {
	name, dir string
}

// crumbsOf returns the crumbs of a file's path: from the folder open in
// the window when the file is in it, else from the home folder, as ~, the
// host of a remote file, or the root of the file system.
func crumbsOf(path, root, home string) []crumb {
	sep := string(filepath.Separator)
	var out []crumb
	base, rel := "", path
	switch host, rp, ok := remote.Split(path); {
	case root != "" && path != root && remote.Contains(root, path):
		base = root
		rel, _ = remote.Rel(root, path)
	case ok:
		if kind, _ := remote.KindOf(path); kind == remote.KindWSL {
			base = remote.WSLPath(host, "/")
		} else {
			base = remote.Path(host, "/")
		}
		rel = strings.TrimPrefix(rp, "/")
		out = append(out, crumb{host, base})
	case home != "" && strings.HasPrefix(path, home+sep):
		base, rel = home, path[len(home)+1:]
		out = append(out, crumb{"~", base})
	default:
		vol := filepath.VolumeName(path)
		base = vol + sep
		rel = strings.TrimPrefix(path[len(vol):], sep)
		if vol != "" {
			out = append(out, crumb{vol, base})
		}
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	dir := base
	for i, part := range parts {
		if part == "" {
			continue
		}
		dir = remote.Join(dir, part)
		if i == len(parts)-1 {
			out = append(out, crumb{part, ""})
		} else {
			out = append(out, crumb{part, dir})
		}
	}
	return out
}

// crumbsPicker is the box a folder of the breadcrumbs opens, with the
// files in the folder as a tree of its own: what it opens and chooses
// leaves the Explorer as it is, and it reads its folders itself, so that
// it works for files outside the folder open, and on a host.
type crumbsPicker struct {
	open bool
	// col and tab are where the breadcrumbs were clicked, file the path
	// of the tab's file then, and dir the folder clicked.
	col       *column
	tab       *colTab
	file, dir string
	// gen counts the boxes opened: what a read for an earlier one posts
	// back is dropped.
	gen  int
	tree outlineState[string]
	sel  int
	view ui.Element
	// focus gives the tree the keyboard as it shows, and reveal chooses
	// the row of the entry on the way to the file, once it shows.
	focus  bool
	reveal string

	kids    map[string][]string
	dirs    map[string]bool
	loading map[string]bool
	errs    map[string]string
	// readingAt is when a folder's read first showed, by folder: its
	// shapes, or its row's word that it reads.
	readingAt map[string]time.Time

	// heads makes the box the document's headings, as heading crumb at of
	// the breadcrumbs opened it, in outline.
	heads   bool
	at      int
	outline outlineState[int]
	// query filters the headings; filter is what it found, for the
	// version of the outline it was found in.
	query  string
	filter headingFilter

	// self makes the box the symbols of the file itself, as the file's
	// name of the breadcrumbs opened it: every declaration of the
	// document, or its headings, which go to symbol lists too, in the
	// order of the document.
	self bool
	syms []symbols.Symbol
}

// openCrumbs opens the box of the folder dir of the breadcrumbs of tab t
// of column col, or closes it if it is the one open.
func (a *app) openCrumbs(col *column, t *colTab, dir string) {
	k := &a.crumbs
	if k.open && k.tab == t && !k.heads && k.dir == dir {
		k.open = false
		return
	}
	file := t.path()
	reveal := file
	for reveal != "" && remote.Dir(reveal) != dir && remote.Dir(reveal) != reveal {
		reveal = remote.Dir(reveal)
	}
	*k = crumbsPicker{
		open: true, col: col, tab: t, file: file, dir: dir, gen: k.gen + 1,
		tree: outlineState[string]{Indent: treeStep}, sel: -1, focus: true, reveal: reveal,
		kids: map[string][]string{}, dirs: map[string]bool{dir: true}, loading: map[string]bool{}, errs: map[string]string{},
		readingAt: map[string]time.Time{},
	}
	k.tree.List.Selected = &k.sel
	a.crumbsLoad(dir)
}

// crumbsLoad reads a folder of the box in the background, unless it was.
func (a *app) crumbsLoad(dir string) {
	k := &a.crumbs
	if _, ok := k.kids[dir]; ok || k.loading[dir] {
		return
	}
	k.loading[dir] = true
	delete(k.errs, dir)
	gen := k.gen
	bg.Go(func() {
		defer recoverCrash()
		entries, err := vfs.ReadDir(dir)
		a.post(func() {
			if a.crumbs.gen != gen {
				return // another box, or none, since
			}
			delete(k.loading, dir)
			delete(k.readingAt, dir)
			if err != nil {
				k.errs[dir] = err.Error()
				return
			}
			kids, dirs := workspace.SortEntries(dir, entries)
			for d := range dirs {
				k.dirs[d] = true
			}
			k.kids[dir] = kids
		})
	})
}

// crumbsValid reports whether the box still belongs to what shows: its
// tab, shown in its column, with the same file.
func (a *app) crumbsValid() bool {
	k := &a.crumbs
	return slices.Contains(a.cols, k.col) && k.col.tab() == k.tab && k.tab.path() == k.file
}

// closeCrumbs closes the box, dropping what it read.
func (a *app) closeCrumbs() {
	a.crumbs = crumbsPicker{gen: a.crumbs.gen + 1}
}

// crumbsOpen shows a file chosen in the box in the column whose
// breadcrumbs opened it, as a preview, with the keyboard, and closes the
// box.
func (a *app) crumbsOpen(path string) {
	col := a.crumbs.col
	a.closeCrumbs()
	if !slices.Contains(a.cols, col) {
		col = a.fileColumn()
	}
	if i := col.showingFile(path); i >= 0 {
		a.activate(col, i, true)
		return
	}
	a.previewIn(col, func(at int) {
		a.opening = true
		a.openFileIn(col, at, path, true)
		a.opening = false
	})
}

// crumbsBox shows the box below the crumb anchor, while it is open.
func (a *app) crumbsBox(anchor ui.Element) {
	k := &a.crumbs
	if !k.open {
		return
	}
	ui.PopoverBase(anchor, bound(&k.open), func(panel ui.Element) {
		p := a.pal
		label := locales.CrumbsFolderTip(filepath.Base(k.dir))
		switch {
		case k.heads:
			label = locales.CrumbsHeadings()
		case k.self:
			label = locales.CrumbsCurrentFileTip(filepath.Base(k.file))
		}
		dropIn(a.floating(panel.Style(style.Width(300)).Style(style.Radius(8)).Style(style.Padding(4)).Style(style.Gap(0)), false), 4).
			Role(ui.RoleDialog).Label(label)
		panel.Children(func() {
			switch {
			case k.heads:
				a.headingsTree(k.tab.ed)
				return
			case k.self:
				a.fileSymbols(k.tab.ed)
				return
			}
			kids, read := k.kids[k.dir]
			note := func(s string, col style.Color) {
				ui.Text(s).Style(style.FontSize(12.5), style.TextColor(col), style.Padding(6, 10), style.MaxWidth(style.Percent(100)))
			}
			switch {
			case k.errs[k.dir] != "":
				note(locales.RemoteCouldNotRead(filepath.Base(k.dir), k.errs[k.dir]), p.dangerFg)
			case !read:
				a.crumbsShapes()
			case len(kids) == 0:
				note(locales.CrumbsEmpty(), p.muted)
			default:
				a.crumbsTree(kids)
			}
		})
	})
	if !k.open {
		a.closeCrumbs()
	}
}

// crumbsReadingShown reports whether the read of a folder of the box has
// run for readingShows, as readingShown does.
func (a *app) crumbsReadingShown(dir string) bool {
	k := &a.crumbs
	if k.readingAt == nil {
		k.readingAt = map[string]time.Time{}
	}
	at := k.readingAt[dir]
	shown := readingShown(&at, k.loading[dir])
	k.readingAt[dir] = at
	return shown
}

// crumbsShapeRows is how many shapes of rows the box shows while it reads
// its folder.
const crumbsShapeRows = 4

// crumbsShapes are the shapes of the rows of the box's tree while it
// reads its folder: each an arrow's place, an icon and a name, laid out
// and as tall as the outline's rows, so that the rows take their places.
// Blank for readingShows, so a folder read sooner shows nothing more;
// then they pulse until the rows come.
func (a *app) crumbsShapes() {
	c := ui.Current()
	k := &a.crumbs
	shown := a.crumbsReadingShown(k.dir)
	bar := a.pal.text.Alpha(0.07)
	reduce := c.Preferences().ReduceMotion
	t := c.Theme()
	ui.Column().Key("crumbs-shapes").Label(locales.Loading()).Children(func() {
		for i := range crumbsShapeRows {
			pulse := func(e ui.Element, radius float32) {
				if shown {
					pulseShape(e, bar, radius, i, reduce)
				}
			}
			// As an outline lays out a row: its padding, gap and arrow.
			ui.Row().Key(i).Style(style.Align(style.Center), style.Gap(t.Space(1)), style.Padding(t.Space(1), t.Space(2))).Children(func() {
				ui.Box().Style(style.Width(t.Space(4)), style.Height(t.Space(4))).Style(style.NoShrink(true))
				ui.Row().Style(style.Grow(1), style.Gap(6), style.Align(style.Center), style.Height(explorerRowH)).Children(func() {
					pulse(ui.Box().Style(style.Width(14), style.Height(14)).Style(style.NoShrink(true)), 3)
					pulse(ui.Box().Style(style.Width(shapeWidths[i%len(shapeWidths)]*1.2), style.Height(8), style.Shrink(1), style.MinWidth(0)), 4)
				})
			})
		}
	})
}

// crumbsMaxH is the most the box's tree is tall, before it scrolls.
const crumbsMaxH = 360

// crumbsTreeH is how tall the box's tree is for rows: an outline's row
// is its content's height and the outline's padding above and below.
func crumbsTreeH(rows int) float32 {
	c := ui.Current()
	return min(float32(rows)*(explorerRowH+2*c.Theme().Space(1)), crumbsMaxH)
}

// crumbsTree is the tree of the box: a click on a folder opens or closes
// it, on a file shows it; the keys move among the rows, and Enter does
// what a click does.
func (a *app) crumbsTree(kids []string) {
	c := ui.Current()
	p := a.pal
	k := &a.crumbs
	children := func(path string) []string {
		if !k.dirs[path] {
			return nil
		}
		if k.tree.Open.Has(path) {
			a.crumbsLoad(path)
		}
		if kk, ok := k.kids[path]; ok {
			return kk
		}
		return []string{}
	}
	k.tree.flatten(kids, children)
	rows := k.tree.Rows()
	if rows == 0 {
		rows = len(kids)
	}
	base := c.Theme()
	quiet := *base
	quiet.Accent, quiet.AccentText, quiet.SurfaceHover = p.active, p.text, p.hover
	c.SetTheme(&quiet)
	expanded := ui.NewSet[string]()
	for path := range k.tree.Open.All() {
		expanded.Add(path)
	}
	ui.Effect(func() {
		keys := expanded.Keys()
		k.tree.Open.Clear()
		for _, path := range keys {
			k.tree.Open.Add(path)
		}
	})
	sel := ui.NewSignal("")
	ui.Effect(func() {
		tick()
		want := ""
		if k.sel >= 0 && k.sel < k.tree.Rows() {
			want = k.tree.Item(k.sel)
		}
		if want != sel.Peek() {
			sel.Set(want)
		}
	})
	ui.Watch(sel.Get, func(path, _ string) {
		for i := range k.tree.Rows() {
			if k.tree.Item(i) == path {
				if k.sel != i {
					k.sel = i
					requestFrame()
				}
				return
			}
		}
	})
	crumbsChoose := func(path string) {
		if !k.dirs[path] {
			a.crumbsOpen(path)
			return
		}
		for i := range k.tree.Rows() {
			if k.tree.Item(i) == path {
				k.sel = i
			}
		}
		if k.tree.Open.Has(path) {
			k.tree.Open.Remove(path)
		} else {
			k.tree.Open.Add(path)
		}
		requestFrame()
	}
	out := ui.Tree(kids, func(path string) string { return path }, children, func(path string, r ui.TreeRow) {
		live(func() {
			isDir := k.dirs[path]
			name := filepath.Base(path)
			row := ui.Row().Style(style.Grow(1), style.Gap(6), style.Align(style.Center), style.Height(explorerRowH)).Label(name)
			row.OnClick(func() { a.post(func() { crumbsChoose(path) }) })
			row.Children(func() {
				var icon *ui.SVG
				var col style.Color
				if isDir {
					icon, col = folderIcon(p, path, k.tree.Open.Has(path))
				} else {
					icon, col = fileIcon(p, path)
				}
				iconElement(icon, 14, col)
				label := ui.Text(name).Style(style.FontSize(13), style.SingleLine(true), style.Shrink(1), style.TextColor(p.text))
				if path == k.file {
					label.Style(style.FontWeight(600))
				}
				if !isDir || !k.tree.Open.Has(path) {
					return
				}
				_, read := k.kids[path]
				switch {
				case k.errs[path] != "":
					ui.Spacer()
					ui.Icon(iconX).Style(style.FontSize(11), style.TextColor(p.dangerFg), style.Margin(0, 4, 0, 0)).Tooltip(k.errs[path])
				case !read:
					ui.Spacer()
					col := p.faint
					if !a.crumbsReadingShown(path) {
						col = col.Alpha(0)
					}
					ui.Text(locales.Loading()).Style(style.FontSize(11), style.TextColor(col), style.SingleLine(true), style.NoShrink(true), style.Margin(0, 4, 0, 0))
				case len(k.kids[path]) == 0:
					ui.Spacer()
					ui.Text(locales.CrumbsEmpty()).Style(style.FontSize(11), style.TextColor(p.faint), style.SingleLine(true), style.NoShrink(true), style.Margin(0, 4, 0, 0))
				}
			})
		})
	}).Expanded(expanded).Select(sel)
	out.Key("crumbs-tree").Style(style.Height(crumbsTreeH(rows)), style.Gap(0))
	out.Ref(&k.view)
	k.tree.List.bind(out, out.Element)
	out.OnShortcut(0, ui.KeyEnter, func() {
		if k.sel >= 0 && k.sel < k.tree.Rows() {
			a.post(func() { crumbsChoose(k.tree.Item(k.sel)) })
		}
	})
	if k.focus {
		k.focus = false
		k.view.Focus()
	}
	c.SetTheme(base)
	if k.reveal != "" {
		for i := range k.tree.Rows() {
			if k.tree.Item(i) == k.reveal {
				k.sel = i
				k.tree.List.ScrollIntoView(i)
				k.reveal = ""
			}
		}
	}
}

// homeDir is the user's home folder, "" when it is not known.
func homeDir() string {
	home, _ := os.UserHomeDir()
	return home
}
