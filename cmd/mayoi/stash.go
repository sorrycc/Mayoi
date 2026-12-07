package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/git"
	"mayoi/locales"
)

const (
	// stashListN is how many stashes are read with the status, which
	// Stashes… lists; stashMenuN how many the menu of the view lists.
	stashListN = 100
	stashMenuN = 10
)

// stashPicker is the box of the stashes, which applies, pops or drops one.
type stashPicker struct {
	// keys are what the keys of its field do, as the frame shows it.
	keys     func(ui.KeyEvent) bool
	repoRoot string
	open     bool
	query    string
	sel      int
	moved    bool
}

// stashLabel names a stash in a menu: its message, and its branch.
func stashLabel(s git.Stash) string {
	if s.Branch == "" {
		return s.Message
	}
	return s.Message + " · " + s.Branch
}

// canStash reports whether there is something to stash: a tracked file
// changed, or any file when untracked.
func (a *gitContext) canStash(untracked bool) bool {
	groups := a.groupEntries()
	n := len(groups[groupStaged]) + len(groups[groupChanges]) + len(groups[groupMerge])
	if untracked {
		n += len(groups[groupUntracked])
	}
	return a.git.canMutate() && n > 0
}

// askStash asks for the message of a stash of the changes, and of the
// untracked files too when untracked, then makes it. Changed files are
// saved before.
func (a *gitContext) askStash(untracked bool) {
	if !a.live() || !a.canStash(untracked) {
		return
	}
	title := locales.CmdGitStash()
	if untracked {
		title = locales.CmdGitStashUntracked()
	}
	// The repository goes in the hint: the button is named by the title.
	hint := locales.StashMessageHint()
	if repo := strings.TrimPrefix(a.repositoryQuestion(""), " · "); repo != "" {
		hint = repo + " · " + hint
	}
	defer a.bindPanelDialogs(a.git.repo)
	a.app.prompt = &prompt{title: title, hint: hint, optional: true, done: func(msg string) string {
		if busy := a.git.label(); busy != "" {
			return busy
		}
		a.stash(msg, untracked)
		return ""
	}}
}

func (a *gitContext) stash(msg string, untracked bool) {
	for _, d := range a.app.docs {
		if d.path != "" && d.dirty() && a.owns(d.path) {
			a.app.saveDoc(d, nil)
		}
	}
	var hash string
	a.gitDo(locales.BusyStashing(), func(r *git.Repo) error {
		var err error
		hash, err = r.Stash(msg, untracked)
		if errors.Is(err, git.ErrNothingToStash) {
			return errors.New(locales.StashNothing())
		}
		return err
	}, func() {
		a.app.tell(note{message: locales.StashMade(), label: locales.StashPop(), action: func() { a.popStash(hash) }})
	})
}

// applyStash applies the stash hash, keeping it.
func (a *gitContext) applyStash(hash string) {
	a.gitDo(locales.BusyApplyingStash(), func(r *git.Repo) error { return r.StashApply(hash) }, nil)
}

// popStash applies the stash hash and drops it, unless its changes
// conflict, when Git keeps it.
func (a *gitContext) popStash(hash string) {
	a.gitDo(locales.BusyApplyingStash(), func(r *git.Repo) error { return r.StashPop(hash) }, nil)
}

// dropStash deletes the stash s, once asked.
func (a *gitContext) dropStash(s git.Stash) {
	if !a.live() {
		return
	}
	defer a.bindPanelDialogs(a.git.repo)
	a.app.present(&confirm{title: a.repositoryQuestion(locales.StashDropQuestion(s.Message)), message: locales.StashDropDetail(),
		ok: locales.StashDrop(), danger: true, run: func() {
			a.gitDo(locales.BusyDroppingStash(), func(r *git.Repo) error { return r.StashDrop(s.Hash) }, nil)
		}})
}

// stashMenu lists the newest stashes, each with what can be done with it,
// and Stashes… for the rest.
func (a *gitContext) stashMenu(m *ui.Menu) {
	stashes := a.git.stashes
	for _, s := range stashes[:min(len(stashes), stashMenuN)] {
		m.Submenu(stashLabel(s), func(m *ui.Menu) {
			busy := !a.git.canMutate()
			m.Item(locales.StashApply()).Disabled(busy).OnClick(func() {
				a.app.post(func() { a.applyStash(s.Hash) })
			})
			m.Item(locales.StashPop()).Disabled(busy).OnClick(func() {
				a.app.post(func() { a.popStash(s.Hash) })
			})
			m.Separator()
			m.Item(locales.StashDropEllipsis()).Disabled(busy).OnClick(func() {
				a.app.post(func() { a.dropStash(s) })
			})
		})
	}
	m.Separator()
	m.Item(locales.CmdGitStashes()).OnClick(func() {
		a.app.post(a.openStashPicker)
	})
}

// openStashPicker shows the box of the stashes.
func (a *gitContext) openStashPicker() {
	if !a.live() {
		return
	}
	if len(a.git.stashes) == 0 {
		a.app.fail("%s", locales.StashNone())
		return
	}
	a.app.stashes = stashPicker{open: true, repoRoot: a.git.repo.Root}
}

// stashChoices are the stashes whose message, branch or name has the
// words of the query.
func (a *gitContext) stashChoices() []git.Stash {
	words := strings.Fields(strings.ToLower(a.app.stashes.query))
	var out []git.Stash
	for _, s := range a.git.stashes {
		text := strings.ToLower(s.Message + " " + s.Branch + " " + s.Ref())
		ok := true
		for _, w := range words {
			ok = ok && strings.Contains(text, w)
		}
		if ok {
			out = append(out, s)
		}
	}
	return out
}

// stashPickerView is the box of the stashes: ↵ applies the one chosen,
// ⌘↵ pops it and ⌘⌫ drops it, as the buttons of its row do.
func (a *app) stashPickerView() {
	pick := &a.stashes
	a.pickerBox(func() bool { return pick.open }, 560, locales.CmdGitStashes(), func() { pick.open = false }, func(ui.Element) {
		ui.Row().Style(style.Padding(10, 14), style.BorderWidth(0, 0, 1, 0), style.BorderColor(follow(func() style.Color { return a.pal.border }))).Children(func() {
			a.pickerField("stash-input", &pick.query, locales.StashFind(), locales.CmdGitStashes(), &pick.keys, func() { pick.sel = 0 })
		})
		live(a.stashResults)
	})
}

// stashResults are the stashes the box shows for the query, as the frame
// shows them, and the keys of its field.
func (a *app) stashResults() {
	pick := &a.stashes
	g := a.repositoryForRoot(pick.repoRoot)
	if g.git.repo == nil || g.git.repo.Root != pick.repoRoot {
		pick.open = false
		return
	}
	stashes := g.stashChoices()
	pick.sel = min(max(pick.sel, 0), max(len(stashes)-1, 0))
	p := a.pal
	run := func(s git.Stash, do func(git.Stash)) {
		pick.open = false
		a.post(func() { do(s) })
	}
	apply := func(s git.Stash) { g.applyStash(s.Hash) }
	pop := func(s git.Stash) { g.popStash(s.Hash) }
	pick.keys = func(ev ui.KeyEvent) bool {
		switch {
		case ev.Mods == 0 && ev.Key == ui.KeyDown:
			pick.sel, pick.moved = min(pick.sel+1, len(stashes)-1), true
		case ev.Mods == 0 && ev.Key == ui.KeyUp:
			pick.sel, pick.moved = max(pick.sel-1, 0), true
		case pick.sel >= len(stashes) || !g.git.canMutate():
			return false
		case ev.Mods == ui.Cmd && ev.Key == ui.KeyEnter:
			run(stashes[pick.sel], pop)
		case ev.Mods == ui.Cmd && ev.Key == ui.KeyBackspace:
			run(stashes[pick.sel], g.dropStash)
		case ev.Mods == 0 && ev.Key == ui.KeyEnter:
			run(stashes[pick.sel], apply)
		default:
			return false
		}
		return true
	}
	keptScroll(fmt.Sprintf("stash-results-%p", pick), style.Of(style.MaxHeight(380), style.Padding(6)), func() {
		if len(stashes) == 0 {
			ui.Text(locales.StashNoMatch()).Style(style.FontSize(13), style.TextColor(p.muted), style.Padding(7, 10))
		}
		for i, s := range stashes {
			row := ui.ButtonBase().Key("stash:"+s.Hash).Style(style.Width(style.Fill), style.Padding(5, 10), style.Gap(10), style.Radius(6), style.Align(style.Center)).Label(s.Message)
			if i == pick.sel && pick.moved {
				row.ScrollIntoView(ui.ScrollIntoViewOptions{})
			}
			if i != pick.sel {
				row.Style(style.Hover(style.Background(p.hover)))
			}
			row.Style(hoverFade)
			over := hovered(row, fmt.Sprintf("stash-%p-%s", pick, s.Hash))
			row.Children(func() {
				a.pickMark(i == pick.sel)
				ui.Icon(iconBox).Style(style.FontSize(14), style.TextColor(p.muted))
				ui.Text(s.Message).Style(style.FontSize(13), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				ui.Text(s.Branch).Style(style.FontSize(12), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1), style.Grow(1), style.MinWidth(0))
				if !s.When.IsZero() {
					ui.Text(shortAgo(s.When, time.Now())).Style(style.FontSize(11.5), style.TextColor(p.faint), style.SingleLine(true), style.NoShrink(true))
				}
				if !g.git.canMutate() || i != pick.sel && !over {
					return
				}
				a.smallButton(iconCheck, locales.StashApply(), func() {
					run(s, apply)
				})
				a.smallButton(iconArrowUp, locales.StashPop(), func() {
					run(s, pop)
				})
				a.smallButton(iconTrash, locales.StashDropEllipsis(), func() {
					run(s, g.dropStash)
				})
			})
			row.OnClick(func() {
				if g.git.canMutate() {
					pick.sel = i
					a.invalidate()
				}
			})
		}
		pick.moved = false
	})
	a.stashFooter()
}

// stashFooter shows the keys of the box of the stashes.
func (a *app) stashFooter() {
	p := a.pal
	ui.Row().Style(style.Height(30), style.Padding(0, 14), style.Gap(14), style.Align(style.Center), style.Background(p.hover), style.BorderColor(p.border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		hint := func(keys, label string) {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				a.keycaps(keys)
				ui.Text(label).Style(style.FontSize(11.5), style.TextColor(p.muted), style.SingleLine(true))
			})
		}
		hint("⏎", locales.StashApply())
		hint(keyText("CmdOrCtrl+Enter"), locales.StashPop())
		hint(keyText("CmdOrCtrl+Backspace"), locales.StashDrop())
		ui.Spacer()
		hint("esc", locales.QuickClose())
	})
}
