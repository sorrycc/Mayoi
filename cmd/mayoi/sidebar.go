package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/remote"
	"mayoi/internal/vfs"
	"mayoi/locales"
)

// sidebar is the explorer, the workspace's files in a tree, or the
// changes to commit, as the switch at its top chooses.
func (a *app) sidebar() {
	sb := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill),
		style.Background(follow(func() style.Color { return a.pal.chrome })))
	key := fmt.Sprintf("sidebar-%p", a)
	sb.Children(func() {
		live(func() { a.sidebarTitle(hovered(sb, key)) })
		ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			liveOn(a.sidebarView, func(view string) {
				ui.Column().Key("view:"+view).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
					switch {
					case a.root == "":
						live(a.noFolder)
					case view == "git":
						live(a.scmView)
					case view == "search":
						live(a.searchView)
					case view == "sessions":
						live(a.sessionsView)
					case view == "github":
						live(a.githubView)
					case view == "plugin":
						live(a.pluginSidebar)
					default:
						a.explorerView(func() bool { return hovered(sb, key) })
					}
				})
			})
		})
	})
}

// sidebarView is the view the sidebar shows: "git", "search", "sessions",
// "github", "plugin" or "" for the explorer.
func (a *app) sidebarView() string {
	view := a.window.SidebarView
	if a.root == "" || view == "sessions" && !a.hasSessions() {
		view = ""
	}
	if ctx := a.repository(); view == "github" && ctx.githubKnown() && !ctx.onGitHub() {
		// Not on GitHub: the explorer, though the view is kept for a
		// repository that is.
		view = ""
	}
	switch view {
	case "git", "search", "sessions", "github":
		return view
	}
	if a.root != "" && a.pluginSidebarView() != "" {
		return "plugin"
	}
	return ""
}

// sidebarTitle is the row at the top of the sidebar: the switches of its
// views, the title of the view shown, and its actions, some only while
// the pointer is over the sidebar (hovered).
func (a *app) sidebarTitle(hovered bool) {
	p := a.pal
	view := a.sidebarView()
	scm, search, sessions, github, pluginView := view == "git", view == "search", view == "sessions", view == "github", view == "plugin"
	ghSwitch := a.root != "" && (github || a.hasGitHub())
	ui.Row().Style(style.Height(34), style.Padding(0, 6, 0, 8), style.Gap(2), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		if a.root != "" {
			a.sidebarSwitch(iconFiles, a.withKey(locales.SidebarExplorer(), "view.explorer"), view == "", 0, a.showExplorer)
			a.sidebarSwitch(iconSearch, a.withKey(locales.SidebarSearch(), "edit.findInFiles"), search, 0, func() { a.showSearch(false) })
			a.sidebarSwitch(iconBranch, a.withKey(locales.SidebarScm(), "view.scm"), scm, a.changeCount(), a.showSourceControl)
			if ghSwitch {
				a.sidebarSwitch(iconGitHub, a.withKey(locales.SidebarGitHub(), "view.github"), github, a.githubCount(), a.showGitHub)
			}
			if a.hasSessions() {
				a.sidebarSwitch(iconClock, a.withKey(locales.CmdViewSessions(), "view.sessions"), sessions, 0, a.showSessions)
			}
			a.pluginSwitches()
		}
		title, short, actions := locales.SidebarTitleExplorer(), "", 0
		switch {
		case scm:
			title, short = locales.SidebarTitleScm(), locales.SidebarTitleScmShort()
			if a.repository().git.repo != nil {
				actions = 1
			}
		case search:
			title = locales.SidebarTitleSearch()
			if hovered {
				actions = 3
			}
		case sessions:
			title, actions = locales.SidebarTitleSessions(), 1
			if a.sessions.archived {
				title, short = locales.SidebarTitleSessionsArchived(), locales.SidebarTitleSessionsArchivedShort()
			}
		case github:
			title = locales.SidebarTitleGitHub()
			if hovered {
				actions = 3
			}
		case pluginView:
			title = a.pluginSidebarTitle()
		}
		// The switches, the gaps, the paddings and the actions' buttons
		// take the rest of the row.
		room := a.window.SidebarWidth - 1 - 14 - 6 - float32(actions)*28
		if a.root != "" {
			n := float32(3 + len(pluginSlots()))
			if a.hasSessions() {
				n++
			}
			if ghSwitch {
				n++
			}
			room -= n*26 + (n-1)*3
		}
		size, spacing := p.titleLook(11, titleSpacing)
		title = fitTitle(p.title(title), p.title(short), room, size, spacing)
		ui.Text(title).Style(style.FontSize(size), style.FontWeight(600), style.LetterSpacing(spacing), style.TextColor(p.muted), style.Grow(1), style.Padding(0, 0, 0, 6), style.SingleLine(true))
		switch {
		case scm:
			a.scmTitleActions()
		case search:
			a.searchTitleActions(hovered)
		case github:
			a.githubTitleActions(hovered)
		case sessions:
			a.sessionsTitleActions()
		}
	})
}

// explorerView is the explorer: the folder's row, with its actions while
// the pointer is over the sidebar (hovered) or the tree has the keyboard,
// and the files.
func (a *app) explorerView(hovered func() bool) {
	key := fmt.Sprintf("explorer-head-%p", a)
	live(func() {
		p := a.pal
		// On the title's row, the actions would leave the title no room.
		head := ui.Row().Style(style.Height(24), style.Padding(0, 6, 0, 16), style.Gap(2), style.Align(style.Center), style.NoShrink(true)).ContextMenu(func(m *ui.Menu) {
			m.Item(locales.CmdViewCompactFolders()).Checked(a.settings.ExplorerCompactFolders).OnClick(func() {
				a.toggleCompactFolders()
			})
		})
		// A file or a folder of the explorer dropped on it, or below the
		// rows, moves into the workspace's folder.
		if a.treeRootDrop(head, key) || a.rootMoveOver {
			head.Style(style.Background(p.accent.Alpha(0.16)), style.Radius(4))
		}
		head.Children(func() {
			// The folder's own name in sentence case, not recased.
			name, size, spacing := strings.ToUpper(filepath.Base(a.root)), float32(11), float32(0.4)
			if p.sentence {
				name, size, spacing = filepath.Base(a.root), 12, 0
			}
			ui.Text(name).Style(style.FontSize(size), style.FontWeight(700), style.LetterSpacing(spacing), style.TextColor(p.text), style.SingleLine(true), style.Grow(1))
			if !hovered() && !a.files.List.FocusWithin() {
				return
			}
			a.iconButton(iconFilePlus, locales.NewFileEllipsis(), false).OnClick(func() {
				a.askNewEntry(a.targetDir(), false)
			})
			a.iconButton(iconFolderPlus, locales.NewFolderEllipsis(), false).OnClick(func() {
				a.askNewEntry(a.targetDir(), true)
			})
			a.iconButton(iconRefresh, locales.RefreshExplorer(), false).OnClick(func() {
				a.tree.Refresh()
				a.indexRead.Invalidate()
			})
			a.iconButton(iconCollapse, locales.CollapseFolders(), false).OnClick(func() {
				a.files.Open.Clear()
			})
		})
		if t := a.tree; t.Loaded(a.root) && len(t.Children(a.root)) == 0 {
			a.emptyFolder()
		}
		if a.conn != nil && !a.tree.Loaded(a.root) {
			a.remoteTreeWaits()
		}
	})
	ui.Show(follow(func() bool { return a.conn == nil || a.tree.Loaded(a.root) }), a.fileTree)
}

// emptyFolder is what the explorer shows of a folder with no files yet,
// with buttons that make the first, as noFolder is for no folder.
func (a *app) emptyFolder() {
	p := a.pal
	ui.Column().Key("empty-folder").Style(style.Padding(28, 20, 8, 20), style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		popUp(ui.Box().Key("badge").Style(style.Width(44), style.Height(44)).Style(style.Radius(22), style.Background(p.text.Alpha(0.06)), style.Justify(style.Center), style.Align(style.Center))).Children(func() {
			ui.Icon(iconFolderOpen).Style(style.FontSize(20), style.TextColor(p.muted))
		})
		ui.Text(locales.FolderEmpty()).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.text), style.Margin(4, 0, 0, 0))
		ui.Text(locales.FolderEmptyDetail()).
			Style(style.FontSize(12), style.TextColor(p.muted), style.TextAlign(style.Center), style.LineHeight(1.45))
		ui.Box().Style(style.Height(4))
		ui.PrimaryButton(locales.NewFileEllipsis()).Style(style.Width(style.Fill)).OnClick(func() {
			a.askNewEntry(a.root, false)
		})
		ui.Button(locales.NewFolderEllipsis()).Style(style.Width(style.Fill)).OnClick(func() {
			a.askNewEntry(a.root, true)
		})
	})
}

// titleSpacing is the letter spacing of the sidebar's title; treeStep is
// how far each level of a tree indents, the Explorer's and Source
// Control's, as tight as VS Code's.
const (
	titleSpacing = 0.6
	explorerRowH = 21
	treeStep     = 8
)

// fitTitle returns the sidebar's title, or its short form when the title
// would not fit in room, as the sidebar is narrow or the buttons beside it
// are many: cut short, it would read as neither. It is of a size and a
// letter spacing.
func fitTitle(title, short string, room, size, spacing float32) string {
	if short == "" {
		return title
	}
	w, _ := spanSize(ui.Span{Text: title, Style: style.Of(style.FontSize(size), style.FontWeight(600))})
	if w+spacing*float32(len(title)) <= room {
		return title
	}
	return short
}

// sidebarSwitch is a button at the top of the sidebar that shows a view
// of it, with a count of what it has when count is more than 0.
func (a *app) sidebarSwitch(icon *ui.SVG, label string, on bool, count int, show func()) {
	p := a.pal
	// No tooltip: it would show over the title bar, and the title beside
	// the buttons names the view.
	b := ui.ButtonBase().Key(label).Style(style.Width(26), style.Height(24), style.Radius(5), style.Justify(style.Center), style.Align(style.Center)).Label(label)
	col := style.TextColor(p.text)
	if !on {
		b.Style(style.Hover(style.Background(p.hover)))
		col = style.Of(style.TextColor(p.muted), style.GroupHover(style.TextColor(p.text)))
		b.Group()
	}
	pressPose(b)
	b.Children(func() {
		if on {
			// The mark of the view shown.
			ui.Box().Key("on").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Bottom(0), style.Radius(5), style.Background(p.active))
		}
		ui.Icon(icon).Style(style.FontSize(14), col)
		if count > 0 {
			label := fmt.Sprint(count)
			if count > 99 {
				label = "99+"
			}
			ui.Text(label).Key("count").Style(style.Position(style.Absolute), style.Top(-2), style.Right(-3), style.FontSize(9), style.FontWeight(600), style.Padding(0, 3), style.Radius(6), style.MinWidth(13), style.TextAlign(style.Center), style.Background(p.fill), style.TextColor(p.fillText))
		}
	})
	b.OnClick(show)
}

func (a *app) noFolder() {
	p := a.pal
	// As source control shows a folder without a repository.
	ui.Column().Style(style.Padding(28, 20, 16, 20), style.Gap(8), style.Align(style.Center)).Children(func() {
		popUp(ui.Box().Key("badge").Style(style.Width(44), style.Height(44)).Style(style.Radius(22), style.Background(p.text.Alpha(0.06)), style.Justify(style.Center), style.Align(style.Center))).Children(func() {
			ui.Icon(iconFolderOpen).Style(style.FontSize(20), style.TextColor(p.muted))
		})
		ui.Text(locales.NoFolderOpen()).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.text), style.Margin(4, 0, 0, 0))
		ui.Text(locales.NoFolderDetail()).
			Style(style.FontSize(12), style.TextColor(p.muted), style.TextAlign(style.Center), style.LineHeight(1.45))
		ui.Box().Style(style.Height(4))
		ui.PrimaryButton(locales.OpenFolder()).Style(style.Width(style.Fill)).OnClick(func() {
			a.chooseFolder()
		})
		if remoteSupported {
			ui.Button(locales.CmdRemoteConnect()).Key("no-folder-remote").Style(style.Width(style.Fill)).OnClick(a.openRemotePicker)
		}
	})
}

// fileTree shows the files: a click on a folder opens or closes it, on a
// file shows it in the editor. The list is made once; what it shows, as
// the folders open and close, follows each frame.
func (a *app) fileTree() {
	live(a.fileTreeFrame)
	t := a.tree
	sel := ui.NewSignal("")
	ui.Effect(func() {
		tick()
		a.explorerFrame()
		want := ""
		if a.fileRow >= 0 && a.fileRow < a.files.Rows() {
			want = a.files.Item(a.fileRow)
		}
		if want != sel.Peek() {
			sel.Set(want)
		}
	})
	// A file chosen otherwise than by a click on its name, as by the
	// arrows or typing its first letters, shows as well.
	ui.Watch(sel.Get, func(path, _ string) {
		i := a.explorerRowOf(path)
		if path == "" || i == a.fileRow {
			return
		}
		a.clearExplorerSelection()
		a.fileRow = i
		if !t.IsDir(path) && a.treeRename == nil {
			a.previewFile(path)
		}
		requestFrame()
	})
	items := follow(func() []string {
		a.explorerFrame()
		out := make([]string, a.files.Rows())
		for i := range out {
			out[i] = a.files.Item(i)
		}
		return out
	})
	// Rows show chosen in a tint of the accent, not in the accent itself,
	// which would hide the icons.
	themed := ui.Themed(func() *ui.Theme {
		tick()
		t := *ui.Current().Theme()
		t.Accent, t.AccentText, t.SurfaceHover = a.pal.active, a.pal.text, a.pal.hover
		return &t
	}).Style(style.Background(style.Transparent), style.Grow(1), style.MinHeight(0), style.Direction(style.Vertical))
	themed.Children(func() {
		list := ui.List(items, func(path string) string { return path }, func(path string, r ui.ListRow) { a.fileRowView(path) }).
			Select(sel).Style(style.Grow(1), style.Padding(0, 6, 8, 6), style.Gap(0))
		out := list.Element
		out.Key("files")
		a.files.List.bind(list, out)
		a.takeKeys(out, placeExplorer, a.explorerKeys)
		out.Ref(&a.filesView)
		// A shadow under the folder's row, as the files scroll up under
		// it.
		out.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			if first, _ := a.files.List.Visible(); first <= 0 {
				return
			}
			pt.FillGradient(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 6}, ui.LinearGradient{
				From: a.pal.shadow, To: a.pal.shadow.Alpha(0), Angle: 180,
			}, 0)
		})
		ui.Effect(func() {
			tick()
			out.Repaint()
		})
		// Below the rows, into the workspace.
		out.OnFileDrop(func(paths []string) {
			srcs := slices.Clone(paths)
			a.post(func() { a.copyPathsInto(srcs, a.root) })
		})
		key := fmt.Sprintf("files-%p", a)
		ui.Effect(func() {
			tick()
			if over := a.treeRootDrop(out, key); over != a.rootMoveOver {
				// The folder's row shows it in the next frame.
				a.rootMoveOver = over
				a.invalidate()
			}
		})
		// A click below the rows chooses none, so that new files go in the
		// workspace, and its menu is the workspace's.
		out.OnClick(func() {
			if !a.rowClicked {
				a.fileRow = -1
				a.clearExplorerSelection()
				requestFrame()
			}
			a.rowClicked = false
		})
		out.ContextMenu(func(m *ui.Menu) {
			a.fileRow = -1
			m.Item(locales.NewFileEllipsis()).OnClick(func() {
				a.post(func() { a.askNewEntry(a.root, false) })
			})
			m.Item(locales.NewFolderEllipsis()).OnClick(func() {
				a.post(func() { a.askNewEntry(a.root, true) })
			})
			m.Separator()
			if a.conn == nil {
				m.Item(revealLabel()).OnClick(func() {
					a.post(func() { a.host.reveal(a.root) })
				})
			}
			m.Item(locales.OpenInTerminal()).OnClick(func() {
				a.post(func() { a.openTerminal(a.root) })
			})
			m.Separator()
			m.Item(locales.PasteLabel()).Disabled(len(a.clipboardSources()) == 0).OnClick(func() {
				a.post(func() { a.pasteFiles(a.root) })
			})
			if a.conn != nil {
				m.Item(locales.UploadEllipsis()).OnClick(func() {
					a.post(func() { a.askUpload(a.root) })
				})
			}
		})
	})
}

// explorerFrame works out the rows of the explorer for the frame, once in
// it: the folders open and the compact chains.
func (a *app) explorerFrame() {
	if now := frameTick().Peek(); a.explorerAt == now && a.explorerAtSet {
		return
	} else {
		a.explorerAt, a.explorerAtSet = now, true
	}
	a.tree.Load(a.root)
	a.explorerWasCompact = a.explorer.compact
	a.explorer = a.explorerRows()
	a.files.flatten(a.explorer.roots, a.explorer.children)
}

// fileTreeFrame is what the explorer does each frame: it follows the
// document shown, keeps the choice on the row of a chain that changed,
// takes the keyboard as asked, and ends a rename whose row went.
func (a *app) fileTreeFrame() {
	c := ui.Current()
	t := a.tree
	activePath := ""
	if t := a.activeTab(); t != nil {
		activePath = t.path()
	}
	// Follow the document shown: open the folders above it and choose it.
	if activePath != a.treeSynced {
		a.treeSynced = activePath
		// A file outside the folder has no row: none is chosen in its place.
		if activePath != "" && (activePath == a.root || !remote.Contains(a.root, activePath)) {
			a.fileRow, a.selectInTree = -1, ""
		}
		a.revealInTree(activePath)
	}
	chosen := a.explorerChoice()
	a.explorerFrame()
	view := a.explorer
	a.treeOpening.note(&a.files.Open, c.Now())
	// A newly read chain may replace the chosen folder's row with its
	// last folder. Keep the choice on that row, not a neighbor's index.
	selection := ""
	if a.selectInTree != "" {
		selection = view.members[a.selectInTree]
	} else if row, exists := view.rows[chosen]; t.IsDir(chosen) && (a.explorerWasCompact || view.compact) && (!exists || !row.visible) {
		selection = view.selection(chosen)
	}
	if selection != "" {
		if i := a.explorerRowOf(selection); i >= 0 {
			if a.selectInTree != "" && a.fileRow != i {
				// Following the document shown chooses its row alone.
				a.clearExplorerSelection()
			}
			a.fileRow = i
			if a.selectInTree != "" {
				a.selectInTree = ""
				a.files.List.ScrollIntoView(i)
			}
		}
	}
	if a.focusFiles {
		a.focusFiles = false
		// Not from a box open over the window, which keeps the keyboard.
		if !a.quick.open && a.prompt == nil && a.confirm == nil {
			a.filesView.Focus()
		}
	}
	// A rename whose row went from sight keeps the name typed, as the
	// focus leaving does, and one whose file went keeps the old.
	if r := a.treeRename; r != nil && !r.fresh {
		first, last := a.files.List.Visible()
		if i := a.explorerRowOf(r.path); i < 0 {
			a.post(func() { a.endTreeRename(false, true) })
		} else if i < first || i > last {
			a.post(func() { a.endTreeRename(true, true) })
		}
	}
	a.pruneExplorerSelection(view)
}

// explorerKeys are the keys of the explorer beyond the list's own: Enter
// and F2 rename, or Enter opens, Escape chooses none, and Shift with the
// arrows chooses several rows.
func (a *app) explorerKeys(ev ui.InputEvent) bool {
	if ev.Kind != ui.InputKeyDown {
		return a.explorerInput(ev)
	}
	t := a.tree
	open := func() {
		if a.fileRow >= 0 && a.fileRow < a.files.Rows() && a.treeRename == nil {
			if path := a.files.Item(a.fileRow); !t.IsDir(path) {
				a.openFile(path, true)
			}
		}
	}
	rename := func() {
		if path := a.explorerChoice(); a.treeRename == nil && path != "" && !a.explorerMulti(path) {
			a.renameInTree(path)
		}
	}
	switch {
	case ev.Key == ui.KeyEnter && ev.Mods == 0 && enterRenames:
		rename()
	case ev.Key == ui.KeyF2 && ev.Mods == 0:
		rename()
	case ev.Key == ui.KeyEnter && ev.Mods == 0:
		open()
	case ev.Key == ui.KeyDown && ev.Mods == ui.Cmd && enterRenames:
		// Enter keeps the file open with the focus, as ⌘↓ does where
		// Enter renames, on macOS.
		open()
	case ev.Key == ui.KeyEscape && ev.Mods == 0 && a.treeRename == nil:
		a.fileRow = -1
		a.clearExplorerSelection()
	case ev.Mods == ui.Shift && (ev.Key == ui.KeyUp || ev.Key == ui.KeyDown || ev.Key == ui.KeyHome || ev.Key == ui.KeyEnd):
		a.explorerShiftKey(ev.Key)
	default:
		return a.explorerInput(ev)
	}
	requestFrame()
	return true
}

// fileRowView is the row of the explorer of path, made as it scrolls into
// view: what it shows follows each frame.
func (a *app) fileRowView(path string) {
	t := a.tree
	key := fmt.Sprintf("file-row-%p-%s", a, path)
	entry := func() explorerRow { return a.explorer.rows[path] }
	editing := func() bool { return a.treeRename != nil && a.treeRename.path == path }
	into := func() string {
		if t.IsDir(path) {
			return path
		}
		return remote.Dir(path)
	}
	var row ui.Element
	row = ui.Row().Style(style.Grow(1), style.Gap(6), style.Align(style.Center), style.Height(explorerRowH),
		frameStyle(func() style.Attr {
			var attrs []style.Attr
			moveOver := false
			if v, ok := a.treeDragOver(row, key); ok {
				moveOver = a.canMove(treeSource(v), into())
			}
			if filesOver(row, key) || moveOver {
				attrs = append(attrs, style.Background(a.pal.accent.Alpha(0.16)), style.Radius(4))
			}
			// The rows of a folder just opened fade in.
			if e := entry(); e.depth > 0 {
				if k := a.treeOpening.shown(e.parent, ui.Current().Now()); k < 1 {
					attrs = append(attrs, style.Opacity(k))
					animationFrame()
				}
			}
			return style.Of(attrs...)
		})).
		// A long chain is cut off at the sidebar's edge.
		Tooltip(func() string {
			tick()
			if entry().first != path {
				return t.Rel(path)
			}
			return ""
		})
	// A row chosen with the row chosen, which the list paints itself,
	// shows it under its guides.
	row.Draw(func(pt *ui.Painter, r ui.Rect) {
		e := entry()
		if a.explorerSel.Has(path) && path != a.explorerChoice() {
			a.explorerSelectionDraw(pt, r, e.depth)
		}
		if e.depth > 0 {
			activeDir := ""
			if t := a.activeTab(); t != nil && t.path() != "" {
				activeDir = remote.Dir(t.path())
			}
			a.treeGuides(pt, r, path, e.depth, activeDir)
		}
	})
	ui.Effect(func() {
		tick()
		row.Repaint()
	})
	// Shift and Cmd (Ctrl on Linux and Windows) choose the row with
	// others, without opening a file or a folder. The row whose name is
	// edited leaves the clicks and the drags to its field.
	row.OnClick(func() {
		a.rowClicked = true
		if editing() {
			return
		}
		if mods := ui.Current().Modifiers() & (ui.Shift | ui.Cmd); mods != 0 {
			a.selectExplorerRow(a.explorerRowOf(path), mods)
			a.filesView.Focus()
			requestFrame()
			return
		}
		a.filesMenuBelow = false
		a.clearExplorerSelection()
		a.fileRow = a.explorerRowOf(path)
		if t.IsDir(path) {
			if a.files.Open.Has(path) {
				a.files.Open.Remove(path)
			} else {
				a.files.Open.Add(path)
			}
		} else {
			a.previewFile(path)
		}
		requestFrame()
	})
	// The row, not the list's, takes the clicks, and so the double click
	// that keeps a file open.
	row.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 && ev.Mods&(ui.Shift|ui.Cmd) == 0 && !t.IsDir(path) && !editing() {
			a.post(func() { a.openFile(path, true) })
		}
	})
	// A file drags to the columns and to rows of the explorer, a folder
	// to rows alone; both drag out to other apps as a copy.
	src := &treeDrag{path: path, from: a}
	var value any = src
	if !t.IsDir(path) {
		value = dragItem{file: &fileDrag{path: path}, tree: src}
	}
	a.dragValue(row, value, func() []string { return []string{path} })
	row.OnDragging(func(on bool) {
		// A row dragged alone moves, and so is chosen alone.
		if on && a.explorerSel.Len() > 0 {
			a.clearExplorerSelection()
			if i := a.explorerRowOf(path); i >= 0 {
				a.fileRow = i
			}
			requestFrame()
		}
	})
	// Files of the Finder dropped on a row copy into its folder, up to a
	// host for a remote folder.
	row.OnFileDrop(func(paths []string) {
		srcs := slices.Clone(paths)
		a.post(func() { a.copyPathsInto(srcs, into()) })
	})
	// A file or a folder of the explorer moves into it.
	row.OnDrop(func(v treeTake, _ ui.Point) {
		if s := treeSource(v); s != nil {
			a.post(func() { a.dropInTree(s, into()) })
		}
	})
	row.ContextMenu(func(m *ui.Menu) {
		if editing() {
			return
		}
		a.fileRowMenu(m, path)
	})
	row.Children(func() {
		live(func() { a.fileRowContent(path, entry(), editing()) })
	})
}

// fileRowContent is what the row of path shows: its icon, its name, or
// the field that renames it, and what Git has of it.
func (a *app) fileRowContent(path string, entry explorerRow, editing bool) {
	p := a.pal
	t := a.tree
	isDir := t.IsDir(path)
	ignored := a.isIgnored(path)
	var icon *ui.SVG
	var col style.Color
	if isDir {
		icon, col = folderIcon(p, path, a.files.Open.Has(path))
	} else {
		icon, col = fileIcon(p, path)
	}
	glyph := iconElement(icon, 14, col)
	if ignored {
		// Dimmed whole, as an icon theme's colors are its own.
		glyph.Style(style.Opacity(0.5))
	}
	if editing {
		// A compact row edits its last folder, after those that lead to
		// it.
		lead := ""
		if base := filepath.Base(path); entry.name != base && strings.HasSuffix(entry.name, "/"+base) {
			lead = strings.TrimSuffix(entry.name, base)
		}
		a.treeRenameField(a.treeRename, lead)
		return
	}
	activePath := ""
	if t := a.activeTab(); t != nil {
		activePath = t.path()
	}
	label := ui.Text(entry.name).Style(style.FontSize(13), style.SingleLine(true), style.Shrink(1))
	if a.chainLink(path, entry.first) {
		linkMark(p)
	}
	// What Git has of the file: its letter, or a dot by a folder that has
	// changes.
	var letter byte
	if isDir {
		letter = a.chainLetter(path, entry.first)
	} else if e, ok := a.repositoryForPath(path).git.entries[path]; ok {
		letter = e.Letter()
	}
	switch i := a.docIndex(path); {
	case i >= 0 && a.docs[i].dirty():
		label.Style(style.TextColor(p.modifiedFg))
	case ignored:
		label.Style(style.TextColor(p.faint))
	case letter != 0:
		label.Style(style.TextColor(gitColor(p, letter)))
	case path != activePath && !isDir:
		label.Style(style.TextColor(mix(p.text, p.muted, 0.35)))
	default:
		label.Style(style.TextColor(p.text))
	}
	if letter == 0 {
		return
	}
	ui.Spacer()
	if isDir {
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Margin(0, 6, 0, 0), style.Background(gitColor(p, letter).Alpha(0.8)))
		return
	}
	ui.Text(string(letter)).Style(style.FontSize(11), style.FontWeight(600), style.Font(a.font.family), style.Padding(0, 4, 0, 0), style.TextColor(gitColor(p, letter)), style.NoShrink(true))
}

// fileRowMenu is the menu of the row of path. The menu of a row chosen
// with others copies them all, and renames or deletes none; of another
// row, it is that row's alone, which the others stop being chosen with.
func (a *app) fileRowMenu(m *ui.Menu, path string) {
	t := a.tree
	isDir := t.IsDir(path)
	act := func(fn func()) func() { return func() { a.post(fn) } }
	a.filesMenuBelow = false
	multi := a.explorerMulti(path)
	if !multi {
		a.clearExplorerSelection()
	}
	paths := a.explorerPicked(path)
	a.pluginMenuItems(m, "explorer/context", path)
	dir := path
	if !isDir {
		dir = remote.Dir(path)
	}
	m.Item(locales.NewFileEllipsis()).OnClick(act(func() { a.askNewEntry(dir, false) }))
	m.Item(locales.NewFolderEllipsis()).OnClick(act(func() { a.askNewEntry(dir, true) }))
	m.Separator()
	if a.conn == nil {
		m.Item(revealLabel()).OnClick(act(func() { a.host.reveal(path) }))
	}
	if isDir {
		m.Item(locales.OpenInTerminal()).OnClick(act(func() { a.openTerminal(path) }))
		m.Item(locales.FindInFolderEllipsis()).OnClick(act(func() { a.searchInFolder(t.Rel(path)) }))
	} else {
		m.Item(locales.OpenInTerminal()).OnClick(act(func() { a.openTerminal(dir) }))
	}
	m.Separator()
	if _, changed := a.repositoryForPath(path).git.entries[path]; changed && !isDir {
		m.Item(locales.CmdGitOpenChanges()).OnClick(act(func() { a.repositoryForPath(path).showChanges(diffTarget{path: path, any: true}, true) }))
		m.Separator()
	}
	if !isDir && a.compareItems(m, path, paths) {
		m.Separator()
	}
	m.Item(locales.CopyLabel()).OnClick(act(func() { a.copyFiles(paths...) }))
	m.Item(locales.PasteLabel()).Disabled(len(a.clipboardSources()) == 0).OnClick(act(func() { a.pasteFiles(dir) }))
	m.Separator()
	if a.conn != nil {
		m.Item(locales.UploadEllipsis()).OnClick(act(func() { a.askUpload(dir) }))
		m.Item(locales.DownloadEllipsis()).OnClick(act(func() { a.askDownload(path) }))
		m.Separator()
	}
	m.Item(locales.CopyPath()).OnClick(act(func() { a.services.WriteClipboard(joinPaths(paths, hostPath)) }))
	m.Item(locales.CopyRelativePath()).OnClick(act(func() { a.services.WriteClipboard(joinPaths(paths, t.Rel)) }))
	// A file's, a folder's or the rows chosen together's history, of one
	// repository, and a file's links to its remote.
	if ctx := a.repositoryForPath(path); ctx.git.repo != nil {
		m.Separator()
		sameRepo := true
		for _, p := range paths {
			if a.repositoryForPath(p).git != ctx.git {
				sameRepo = false
				break
			}
		}
		switch {
		case multi:
			m.Item(locales.CmdGitPathsHistory()).Disabled(!sameRepo).OnClick(act(func() { a.showPathsHistory(paths) }))
		case isDir:
			m.Item(locales.CmdGitFolderHistory()).OnClick(act(func() { a.showFolderHistory(path) }))
		default:
			m.Item(locales.CmdGitFileHistory()).OnClick(act(func() { a.showFileHistory(path) }))
		}
		if !isDir {
			m.Item(locales.CmdGitOpenFileOnRemote()).OnClick(act(func() { a.fileOnRemote(path, nil, false) }))
			m.Item(locales.CmdGitCopyPermalink()).OnClick(act(func() { a.fileOnRemote(path, nil, true) }))
		}
	}
	m.Separator()
	m.Item(locales.RenameEllipsis()).Disabled(multi).OnClick(act(func() { a.renameInTree(path) }))
	m.Item(a.trashLabel()).Disabled(multi).OnClick(act(func() { a.trash(path) }))
}

// treeOpening follows the folders of the tree as they open, so that
// their rows come in rather than pop: the folders open in the last frame,
// and when each of those that opened since did.
type treeOpening struct {
	open   map[string]bool
	opened map[string]time.Time
}

// note takes the folders open at now: one that was not opens. The first
// frame takes them alone, as the tree shows as it was left.
func (o *treeOpening) note(open *keySet[string], now time.Time) {
	first := o.open == nil
	if first {
		o.open, o.opened = map[string]bool{}, map[string]time.Time{}
	}
	for dir, at := range o.opened {
		if now.Sub(at) >= motionShow {
			delete(o.opened, dir)
		}
	}
	if !first && open.Len() == len(o.open) {
		same := true
		for dir := range open.All() {
			if !o.open[dir] {
				same = false
				break
			}
		}
		if same {
			return
		}
	}
	for dir := range open.All() {
		if !first && !o.open[dir] {
			o.opened[dir] = now
		}
	}
	clear(o.open)
	for dir := range open.All() {
		o.open[dir] = true
	}
}

// shown returns how far in the rows of folder dir are at now, from 0,
// as it opens, to 1.
func (o *treeOpening) shown(dir string, now time.Time) float32 {
	at, ok := o.opened[dir]
	if !ok {
		return 1
	}
	return ui.EaseOut(min(float32(now.Sub(at))/float32(motionShow), 1))
}

// treeGuides paints the indent guides of a row of the tree, depth deep,
// whose content is in r: a line down from the arrow of each folder above
// it, as VS Code draws them, brighter for the folder of the document shown.
func (a *app) treeGuides(pt *ui.Painter, r ui.Rect, path string, depth int, activeDir string) {
	p, th := a.pal, pt.Theme()
	x0 := treeGuideX(r.X, depth, th.Space(4), th.Space(1))
	gap := th.Space(1)
	y, h := r.Y-gap, r.H+2*gap
	dir := a.explorer.rows[path].parent
	for k := depth - 1; k >= 0; k-- {
		x := x0[k]
		col := p.guide
		if dir == a.explorer.members[activeDir] {
			col = p.guideNow
		}
		pt.Fill(ui.Rect{X: x, Y: y, W: 1, H: h}, col, 0)
		dir = a.explorer.rows[dir].parent
	}
}

// treeGuideX returns where the guides of a row depth deep, whose content
// starts at x, go: the middle of the arrow of the folder k levels down, for
// each k under depth. Before the content are the arrow and a gap, and on
// deeper rows their indentation and a gap more.
func treeGuideX(x float32, depth int, arrow, gap float32) []float32 {
	start := x - arrow - gap
	if depth > 0 {
		start -= float32(depth)*treeStep + gap
	}
	xs := make([]float32, depth)
	for k := range xs {
		xs[k] = start + arrow/2
		if k > 0 {
			xs[k] += float32(k)*treeStep + gap
		}
	}
	return xs
}

// targetDir is where new files go: the folder chosen in the tree, or the
// chosen file's, or the workspace's.
func (a *app) targetDir() string {
	if a.fileRow >= 0 && a.fileRow < a.files.Rows() {
		p := a.files.Item(a.fileRow)
		if a.tree.IsDir(p) {
			return p
		}
		return remote.Dir(p)
	}
	return a.root
}

// revealInTree opens the folders above a file, and chooses it and scrolls
// to it once the tree lists it.
func (a *app) revealInTree(path string) {
	if a.tree == nil || !remote.Contains(a.root, path) || remote.Clean(path) == remote.Clean(a.root) {
		return
	}
	a.selectInTree = path
	for d := remote.Dir(path); d != a.root && len(d) > len(a.root); {
		a.files.Open.Add(d)
		a.tree.Load(d)
		next := remote.Dir(d)
		if next == d {
			break
		}
		d = next
	}
}

func (a *app) askNewEntry(dir string, folder bool) {
	title := locales.NewFileTitle()
	if folder {
		title = locales.NewFolderTitle()
	}
	a.prompt = &prompt{title: title, hint: locales.InDir(a.relOrPath(dir)), done: func(name string) string {
		name = strings.TrimSpace(name)
		if name == "" {
			return locales.EnterName()
		}
		path := remote.Join(dir, name)
		if remote.Is(path) {
			a.newRemoteEntry(dir, path, folder)
			return ""
		}
		if _, err := os.Lstat(path); err == nil {
			return locales.NameExists()
		}
		if folder {
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err.Error()
			}
		} else {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err.Error()
			}
			if err := os.WriteFile(path, nil, 0o644); err != nil {
				return err.Error()
			}
		}
		a.files.Open.Add(dir)
		a.tree.Refresh()
		a.indexRead.Invalidate()
		if !folder {
			// A file made anew opens as its source, to edit.
			a.openText(func() { a.openFile(path, true) })
		}
		return ""
	}}
}

// hasSlash reports whether a name has a separator of folders in it: a
// slash, which is one on every system, or Windows' backslash there.
func hasSlash(name string) bool {
	return strings.ContainsAny(name, "/"+string(filepath.Separator))
}

// askRename asks for a new name for path in a dialog, where the explorer
// cannot show it to edit in place.
func (a *app) askRename(path string) {
	a.prompt = &prompt{title: locales.RenameTitle(), hint: a.relOrPath(path), value: filepath.Base(path), done: func(name string) string {
		return a.renameEntry(path, name, false)
	}}
}

// renamed has the open documents follow the files renamed.
func (a *app) renamed(path, to string) {
	for _, d := range a.docs {
		sep := string(filepath.Separator)
		if remote.Is(path) || remote.Is(d.path) {
			sep = "/"
		}
		if d.path == path || strings.HasPrefix(d.path, path+sep) {
			if a.tree != nil {
				a.tree.Unwatch(d.path)
			}
			d.path = to + d.path[len(path):]
			d.diskGone = false
			if a.tree != nil {
				a.tree.Watch(d.path)
			}
		}
	}
	a.explorerSelectionMoved(path, to)
	if a.tree != nil {
		a.tree.Refresh()
	}
	a.indexRead.Invalidate()
	a.indexed = time.Time{}
	a.rememberTabs()
}

// newRemoteEntry makes a file or a folder on a remote folder's host, in
// the background, and opens the file.
func (a *app) newRemoteEntry(dir, path string, folder bool) {
	go func() {
		var err error
		if folder {
			if _, serr := vfs.Lstat(path); serr == nil {
				err = errors.New(locales.ErrNameExists())
			} else {
				err = vfs.MkdirAll(path)
			}
		} else {
			err = vfs.Create(path)
		}
		a.post(func() {
			if err != nil {
				a.fail("%s", locales.FailMake(filepath.Base(path), err.Error()))
				return
			}
			a.files.Open.Add(dir)
			a.tree.Refresh()
			a.indexRead.Invalidate()
			a.indexed = time.Time{}
			if !folder {
				// A file made anew opens as its source, to edit.
				a.openText(func() { a.openFile(path, true) })
			}
		})
	}()
}

// trashLabel is what moving a file to the trash is called, or deleting a
// remote one, which has no trash.
func (a *app) trashLabel() string {
	if a.conn != nil {
		return locales.DeletePermanently()
	}
	return trashLabel()
}

func (a *app) trash(path string) {
	if remote.Is(path) {
		a.present(&confirm{title: locales.DeleteQuestion(filepath.Base(path)),
			message: locales.DeleteRemoteDetail(remote.HostOf(path)),
			ok:      locales.ButtonDelete(), danger: true, run: func() {
				go func() {
					err := vfs.RemoveAll(path)
					a.post(func() {
						if err != nil {
							a.fail("%s", locales.FailDelete(filepath.Base(path), err.Error()))
							return
						}
						a.tree.Refresh()
						a.indexRead.Invalidate()
						a.indexed = time.Time{}
					})
				}()
			}})
		return
	}
	if err := a.host.trash(path); err != nil {
		a.fail("%s", locales.FailMoveTo(filepath.Base(path), trashName(), err.Error()))
		return
	}
	a.tree.Refresh()
	a.indexRead.Invalidate()
}

func (a *app) relOrPath(path string) string {
	if a.root != "" {
		if path == a.root {
			return filepath.Base(a.root)
		}
		if rel, err := remote.Rel(a.root, path); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") && !remote.IsAbs(rel) {
			return rel
		}
	}
	return shortenHome(path)
}

// gitColor is the color of a file of a letter of Git's: changed, added,
// removed or in conflict, as text.
func gitColor(p *palette, letter byte) style.Color {
	switch letter {
	case 'A', 'U':
		return p.addedFg
	case 'D':
		return p.removedFg
	case 'C':
		return p.dangerFg
	}
	return p.modifiedFg
}

// mix blends from toward to by t.
func mix(from, to style.Color, t float32) style.Color { return from.Mix(to, t) }
