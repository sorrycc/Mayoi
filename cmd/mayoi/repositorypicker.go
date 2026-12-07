package main

import (
	"fmt"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mayoi/locales"
)

type scmSection int

const (
	scmFull scmSection = iota
	scmChanges
	scmHistory
)

type repositoryPicker struct {
	// keys are what the keys of its field do.
	keys  func(ui.KeyEvent) bool
	open  bool
	query string
	sel   int
	moved bool
}

func (a *app) selectRepository(root string) {
	if root != "" && a.repositoryForRoot(root).git.repo == nil {
		return
	}
	a.repositories.selected = root
	a.repositories.picker.open = false
	a.invalidate()
}

func (a *app) openRepositoryPicker() {
	a.repositories.picker = repositoryPicker{open: true}
}

func (a *app) repositoryLabel() string {
	label := a.repository().label()
	if a.repositories.selected == "" {
		label += " · " + locales.RepositoryAutomatic()
	}
	return label
}

// The picker controls history and window Git commands. Commit boxes in the
// changes sections always retain the repository named by their own header.
func (a *app) repositoryButton(status bool) bool {
	ctx := a.repository()
	if ctx.git.repo == nil || len(a.repositories.contexts) < 2 {
		return false
	}
	label := a.repositoryLabel()
	tip := locales.RepositorySelect()
	b := ui.ButtonBase().Key("repository-picker").Style(s.Height(20), s.Padding(0, 5), s.Gap(4), s.Radius(4), s.Align(s.Center)).Label(tip).Tooltip(tip)
	fg := a.pal.muted
	if status {
		b.Label(tip + " " + ctx.label())
		fg = a.pal.statusFg
	}
	b.Style(s.Hover(s.Background(a.pal.hover)))
	b.Style(hoverFade)
	b.Children(func() {
		ui.Icon(iconFolder).Style(s.FontSize(12), s.TextColor(fg))
		ui.Text(label).Style(s.FontSize(11), s.TextColor(fg), s.SingleLine(true), s.Shrink(1))
	})
	b.OnClick(func() {
		a.post(a.openRepositoryPicker)
	})
	// The button takes its own click, which the row under it then does
	// not.
	return false
}

func (a *app) repositoryChoices() []string {
	// Either slash finds a repository, whichever its root is spelled with.
	query := filepath.ToSlash(strings.ToLower(strings.TrimSpace(a.repositories.picker.query)))
	var roots []string
	if query == "" || strings.Contains(strings.ToLower(locales.RepositoryAutomatic()), query) {
		roots = append(roots, "")
	}
	for _, ctx := range a.rootRepositoryList() {
		if ctx.git.repo != nil && (query == "" || strings.Contains(filepath.ToSlash(strings.ToLower(ctx.git.repo.Root)), query)) {
			roots = append(roots, ctx.git.repo.Root)
		}
	}
	return roots
}

func (a *app) repositoryPickerView() {
	pick := &a.repositories.picker
	a.pickerBox(func() bool { return pick.open }, 560, locales.RepositorySelect(), func() { pick.open = false }, func(ui.Element) {
		ui.Row().Style(s.Padding(10, 14), s.BorderWidth(0, 0, 1, 0), s.BorderColor(follow(func() s.Color { return a.pal.border }))).Children(func() {
			a.pickerField("repository-input", &pick.query, locales.RepositorySelect(), locales.RepositorySelect(), &pick.keys, func() { pick.sel = 0 })
		})
		live(a.repositoryResults)
	})
}

// repositoryResults are the repositories the box lists for the query, as
// the frame shows them.
func (a *app) repositoryResults() {
	pick := &a.repositories.picker
	roots := a.repositoryChoices()
	pick.sel = min(max(pick.sel, 0), max(len(roots)-1, 0))
	p := a.pal
	pick.keys = func(ev ui.KeyEvent) bool {
		switch {
		case ev.Mods == 0 && ev.Key == ui.KeyDown:
			pick.sel, pick.moved = min(pick.sel+1, len(roots)-1), true
		case ev.Mods == 0 && ev.Key == ui.KeyUp:
			pick.sel, pick.moved = max(pick.sel-1, 0), true
		case ev.Mods == 0 && ev.Key == ui.KeyEnter && pick.sel >= 0 && pick.sel < len(roots):
			root := roots[pick.sel]
			a.post(func() { a.selectRepository(root) })
		default:
			return false
		}
		return true
	}
	keptScroll(fmt.Sprintf("repository-results-%p", pick), s.Of(s.MaxHeight(380), s.Padding(6)), func() {
		for i, root := range roots {
			label, detail := locales.RepositoryAutomatic(), locales.RepositoryFollowEditor()
			if root != "" {
				label = filepath.Base(root)
				detail = root
			}
			b := ui.ButtonBase().Key("repository:"+root).Style(s.Width(s.Fill), s.Padding(7, 10), s.Radius(5)).Label(label + " " + detail)
			if i == pick.sel && pick.moved {
				b.ScrollIntoView(ui.ScrollIntoViewOptions{})
			}
			if i == pick.sel {
				b.Style(s.Background(p.hover))
			}
			b.Style(s.Hover(s.Background(p.hover)), hoverFade)
			b.Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Icon(iconFolder).Style(s.FontSize(13), s.TextColor(p.muted))
						ui.Text(label).Style(s.FontSize(13), s.TextColor(p.text), s.SingleLine(true))
						if a.repositories.selected == root {
							ui.Icon(iconCheck).Style(s.FontSize(12), s.TextColor(p.accent))
						}
					})
					ui.Text(detail).Style(s.FontSize(11), s.TextColor(p.muted), s.SingleLine(true), s.Shrink(1))
				})
			})
			b.OnClick(func() {
				a.post(func() { a.selectRepository(root) })
			})
		}
		pick.moved = false
	})
}

// changesContext keeps file selection separate from the history/panel state.
// The canonical scmState is always the one used by panel commands and reads.
func (a *gitContext) changesContext() *gitContext {
	if len(a.app.repositories.contexts) < 2 {
		return a
	}
	if a.changesUI == nil {
		a.changesUI = &scmState{section: scmChanges}
	}
	view := *a
	view.scm = a.changesUI
	return &view
}

func (a *gitContext) hasCommitControls() bool {
	return a.changeCount() > 0 || a.git.amend || a.git.writing != nil || a.git.status != nil && a.git.status.Op != ""
}
