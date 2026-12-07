package main

import (
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mayoi/internal/git"
	"mayoi/locales"
)

type repositoryRowKind int

const (
	repositoryHeader repositoryRowKind = iota
	repositoryCommit
	repositoryClean
	repositoryEntry
)

const (
	repositoryHeaderHeight = float32(28)
	scmRowHeight           = float32(22)
)

// A shared list owns scrolling; each row retains its repository's selection,
// draft and command context. Keys include the root, including for equal paths.
type repositoryChangeRow struct {
	repo *gitContext
	kind repositoryRowKind
	at   int
	key  string
}

func (a *gitContext) changesExpanded() bool {
	if a.expanded != nil {
		return *a.expanded
	}
	return a.hasCommitControls()
}

func (a *app) repositoryChangeRows(contexts []*gitContext) []repositoryChangeRow {
	var rows []repositoryChangeRow
	for _, repo := range contexts {
		root := repo.git.repo.Root
		rows = append(rows, repositoryChangeRow{repo: repo, kind: repositoryHeader, key: root + ":header"})
		if !repo.changesExpanded() {
			continue
		}
		view := repo.changesContext()
		rows = append(rows, repositoryChangeRow{repo: view, kind: repositoryCommit, key: root + ":input"})
		changes := view.scmRows()
		if len(changes) == 0 && repo.git.status != nil {
			rows = append(rows, repositoryChangeRow{repo: view, kind: repositoryClean, key: root + ":clean"})
		}
		for i, r := range changes {
			rows = append(rows, repositoryChangeRow{repo: view, kind: repositoryEntry, at: i, key: root + ":" + r.key})
		}
	}
	return rows
}

func (a *app) scmView() {
	c := ui.Current()
	contexts := a.rootRepositoryList()
	if contexts[0].git.repo == nil && len(contexts) > 1 {
		// The folder is not a work tree; those under it are (#17).
		contexts = contexts[1:]
	}
	if len(contexts) == 1 {
		contexts[0].scm.section = scmFull
		contexts[0].scmView()
		return
	}
	ctx := a.repository()
	ctx.scm.section = scmHistory
	body := ui.Column().Key("repositories").Style(s.Grow(1), s.MinHeight(0))
	body.Children(func() {
		height := body.Bounds().H
		if height <= 0 {
			height = c.Size().Get().Height
			height = max(height-100, 1)
		}
		ratio := a.window.ScmChangesRatio
		// Keep both panes reachable when a saved layout opens in a smaller window.
		minimum := min(float32(100), height/3)
		changes := ui.Column().Key("repository-changes-pane").Style(s.NoShrink(true), s.MinHeight(0))
		if ratio > 0 {
			changes.Style(s.Height(clamp(height*ratio, minimum, height-minimum)))
		} else {
			// Until dragged, fit the list's content, leaving at least half
			// the sidebar to history when most repositories are clean.
			changes.Style(s.MaxHeight(height / 2))
		}
		changes.Children(func() {
			ui.Text(strings.ToUpper(locales.GroupChanges())).Style(s.FontSize(11), s.FontWeight(600), s.LetterSpacing(0.4), s.TextColor(a.pal.muted), s.Height(24), s.Padding(4, 10), s.NoShrink(true))
			a.repositoryChanges(contexts)
		})
		ui.Column().Key("history:"+ctx.git.repo.Root).Style(s.Height(0), s.Grow(1), s.MinHeight(0), s.BorderColor(a.pal.border), s.BorderWidth(1, 0, 0, 0)).Children(func() {
			ctx.scmList()
			// This sits on the history's top edge and does not move with either list.
			a.splitter(edgeTop, func(delta float32) {
				a.window.ScmChangesRatio = clamp((changes.Bounds().H+delta)/height, minimum/height, 1-minimum/height)
			}).Label(locales.ScmResizeChanges())
		})
	})
}

func (a *app) repositoryChanges(contexts []*gitContext) {
	c := ui.Current()
	rows := a.repositoryChangeRows(contexts)
	state := &a.repositories
	if state.cursor != "" {
		state.row = -1
		for i, row := range rows {
			if row.key == state.cursor {
				state.row = i
				break
			}
		}
		state.cursor = ""
	}
	state.changes.Selected = &state.row
	sel := ui.NewSignal("")
	ui.Effect(func() {
		tick()
		want := ""
		if state.row >= 0 && state.row < len(rows) {
			want = rows[state.row].key
		}
		if want != sel.Peek() {
			sel.Set(want)
		}
	})
	ui.Watch(sel.Get, func(key, _ string) {
		for i, r := range rows {
			if r.key == key {
				if state.row != i {
					state.row = i
					requestFrame()
				}
				return
			}
		}
	})
	base := c.Theme()
	quiet := *base
	quiet.Accent, quiet.AccentText, quiet.SurfaceHover = a.pal.chrome, a.pal.text, a.pal.hover
	c.SetTheme(&quiet)
	headers := make(map[int]ui.Rect)
	entries := make(map[int]ui.Rect)
	items := follow(func() []string {
		tick()
		out := make([]string, len(rows))
		for i, r := range rows {
			out[i] = r.key
		}
		return out
	})
	out := ui.List(items, func(key string) string { return key }, func(key string, _ ui.ListRow) {
		live(func() {
			i := -1
			for j, r := range rows {
				if r.key == key {
					i = j
					break
				}
			}
			if i < 0 {
				return
			}
			theme := c.Theme()
			c.SetTheme(base)
			defer c.SetTheme(theme)
			r := rows[i]
			switch r.kind {
			case repositoryHeader:
				head := ui.Box().Style(s.Width(s.Fill), s.Height(repositoryHeaderHeight)).Children(func() { r.repo.repositoryHeader() })
				headers[i] = head.Bounds()
			case repositoryCommit:
				r.repo.scmActivity()
				r.repo.scmCommitControls()
			case repositoryClean:
				ui.Text(locales.DiffNoChanges()).Style(s.FontSize(12), s.TextColor(a.pal.muted), s.Padding(4, 14, 12, 14))
			case repositoryEntry:
				var rowAction func()
				row := r.repo.scmRows()[r.at]
				box := ui.Box().Style(s.Width(s.Fill), s.Height(scmRowHeight), s.Padding(0, 6)).Children(func() {
					switch {
					case row.header:
						r.repo.scmHeader(row, &rowAction)
					case row.dir != "":
						r.repo.scmFolder(row, &rowAction)
					default:
						r.repo.scmFile(row, &rowAction)
					}
				})
				entries[i] = box.Bounds()
				if row.header {
					headers[i] = box.Bounds()
				}
				if rowAction != nil {
					a.post(func() {
						state.row = i
						state.cursor = r.key
						rowAction()
					})
				}
			}
		})
	}).Select(sel).Header(func(key string) bool {
		for _, r := range rows {
			if r.key == key {
				return r.kind == repositoryHeader
			}
		}
		return false
	}).RowLabel(func(key string) string {
		for _, r := range rows {
			if r.key == key {
				if r.kind == repositoryEntry {
					row := r.repo.scmRows()[r.at]
					if row.header {
						return groupName(row.group)
					}
					if row.dir != "" {
						return row.name
					}
					return filepath.Base(row.e.Path)
				}
				return r.repo.label()
			}
		}
		return ""
	})
	out.Key("repository-changes").Style(s.Grow(1), s.MinHeight(0))
	state.changes.bind(out, out.Element)
	c.SetTheme(base)
	a.repositoryGroupHeader(out.Element, rows, headers)
	if state.row < 0 || state.row >= len(rows) {
		return
	}
	r := rows[state.row]
	if r.kind != repositoryEntry {
		// Headers and commit controls have no file cursor. Keep list keys
		// available in their repository, starting a Shift range at its files.
		r.repo = r.repo.changesContext()
		r.at = -1
	}
	// The shared cursor follows its key when a refresh inserts rows above it.
	// Keep the repository cursor in sync even when its choice did not change.
	r.repo.scm.row = r.at
	reveal := func(i int) {
		// The list already accounts for the repository header. Leave one
		// additional row above the choice when the floating group covers it.
		if box := entries[i]; box.H > 0 && box.Y < out.Bounds().Y+repositoryHeaderHeight+scmRowHeight {
			i = max(i-1, 0)
		}
		state.changes.ScrollIntoView(i)
	}
	ui.Watch(sel.Get, func(_, _ string) {
		if state.row >= 0 && state.row < len(rows) && rows[state.row].kind == repositoryEntry && r.at >= 0 && r.repo.scmRows()[r.at].file() {
			if box := entries[state.row]; box.H > 0 && box.Y < out.Bounds().Y+repositoryHeaderHeight+scmRowHeight {
				reveal(state.row)
			}
		}
	})
	out.OnInput(func(ev ui.InputEvent) bool {
		if r.repo.scmListKey(ev, r.repo.scmRows(), func(at int) {
			for i, row := range rows {
				if row.repo.git == r.repo.git && row.kind == repositoryEntry && row.at == at {
					state.row = i
					reveal(i)
					break
				}
			}
		}) {
			requestFrame()
			return true
		}
		return r.repo.scmInput(ev, r.repo.scmRows())
	})
	if at := r.repo.scm.row; at != r.at {
		// Select All can choose the first file without asking to scroll. Mirror
		// that cursor too, so the next key still addresses the same file.
		for i, row := range rows {
			if row.repo.git == r.repo.git && row.kind == repositoryEntry && row.at == at {
				state.row = i
				break
			}
		}
	}
}

// The list pins repositories. A second, clipped layer pins the current change
// group beneath its repository, until the next group or repository pushes it
// away. It reuses the group's controls and repository-bound command context.
func (a *app) repositoryGroupHeader(list ui.Element, rows []repositoryChangeRow, headers map[int]ui.Rect) {
	first, _ := a.repositories.changes.Visible()
	viewport := list.Bounds()
	if first < 0 || first >= len(rows) || viewport.H <= 0 {
		return
	}
	repo := rows[first].repo.git
	group := -1
	for i := first; i >= 0 && rows[i].repo.git == repo; i-- {
		if r := rows[i]; r.kind == repositoryEntry && r.repo.scmRows()[r.at].header {
			group = i
			break
		}
	}
	top := viewport.Y + repositoryHeaderHeight
	// A group can reach the pinned repository while the preceding row is
	// still partially visible behind it. Include headers beneath that row.
	for i, bounds := range headers {
		if i <= first || bounds.H <= 0 || bounds.Y > top || rows[i].repo.git != repo {
			continue
		}
		if r := rows[i]; r.kind == repositoryEntry && r.repo.scmRows()[r.at].header {
			group = max(group, i)
		}
	}
	if group < 0 {
		return
	}
	offset := float32(0)
	for i, bounds := range headers {
		if i > group && bounds.H > 0 {
			offset = min(offset, bounds.Y-top-scmRowHeight)
		}
	}
	if offset <= -scmRowHeight {
		return
	}
	r := rows[group]
	row := r.repo.scmRows()[r.at]
	list.Children(func() {
		ui.Box().Key("pinned-group:"+r.key).Style(s.Position(s.Absolute), s.Top(repositoryHeaderHeight), s.Left(0), s.Right(0), s.Height(scmRowHeight), s.Overflow(s.Clip)).
			Role(ui.RoleGroup).Label(r.repo.label() + " · " + groupName(row.group)).Children(func() {
			var action func()
			ui.Box().Style(s.Position(s.Absolute), s.Top(offset), s.Left(0), s.Right(0), s.Height(scmRowHeight), s.Padding(0, 6)).Children(func() {
				r.repo.scmHeader(row, &action)
			})
			if action != nil {
				a.post(action)
			}
		})
	})
}

// Clicking the name or background toggles changes and selects history. The
// arrow and other controls keep their own actions without a second row click.
func (a *gitContext) repositoryHeader() {
	p := a.app.pal
	root := a.git.repo.Root
	name := a.label()
	selected := a.app.repositories.selected == root
	head := ui.Row().Key("repository-header").Style(s.Width(s.Fill), s.Height(repositoryHeaderHeight), s.Padding(0, 6), s.Gap(2), s.Align(s.Center), s.Background(p.chrome))
	if selected {
		head.Style(s.Background(p.accent.Alpha(0.05).Over(p.chrome)))
	} else {
		head.Style(s.Hover(s.Background(p.hover)))
	}
	head.Style(hoverFade)
	toggle := func() {
		open := !a.changesExpanded()
		a.expanded = &open
	}
	head.OnClick(func() {
		toggle()
		a.app.post(func() { a.app.selectRepository(root) })
	})
	width := head.Bounds().W
	head.Children(func() {
		if selected {
			ui.Box().Key("selected-repository").Style(s.Position(s.Absolute), s.Left(0), s.Top(5), s.Bottom(5), s.Width(2), s.Radius(1), s.Background(p.accent))
		}
		arrow := ui.ButtonBase().Key("expand").Style(s.Width(20), s.Height(24)).Label(locales.ScmToggleRepository(name))
		arrow.Children(func() {
			chevron(a.changesExpanded()).Style(s.FontSize(12), s.TextColor(p.muted))
		})
		arrow.OnClick(func() {
			toggle()
		})
		selectRepo := ui.ButtonBase().Key("select").Style(s.Height(24), s.Grow(1), s.Shrink(1), s.MinWidth(20), s.Gap(4), s.Align(s.Center), s.Justify(s.Start)).Label(locales.ScmSelectRepository(name)).Tooltip(root)
		selectRepo.Children(func() {
			ui.Text(name).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.text), s.SingleLine(true), s.Shrink(1))
			if dir := filepath.Dir(a.relativeRoot()); dir != "." && width >= 300 {
				ui.Text(filepath.ToSlash(dir)).Style(s.FontSize(10.5), s.TextColor(p.faint), s.SingleLine(true), s.Shrink(100))
			}
		})
		selectRepo.OnClick(func() {
			toggle()
			a.app.post(func() { a.app.selectRepository(root) })
		})
		a.scmWorktreeButton(true)
		a.scmBranchButton(true)
		// The menu keeps every remote action available in a narrow sidebar.
		if width >= 360 {
			a.scmActions()
		}
		ui.ButtonBase().Key("more").Style(s.Width(20), s.Height(24)).Label(locales.ScmMoreActions()).
			Children(func() {
				ui.Icon(iconMore).Style(s.FontSize(13), s.TextColor(p.muted))
			}).Menu(a.scmMenu)
	})
}

func submoduleDescription(e git.Entry, staged bool) string {
	var state []string
	if staged || len(e.Sub) == 4 && e.Sub[1] == 'C' {
		state = append(state, locales.ScmSubmoduleCommit())
	}
	if !staged && e.Dirty() {
		state = append(state, locales.ScmSubmoduleDirty())
	}
	return strings.Join(state, " · ")
}
