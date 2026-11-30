package main

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"mayoi/internal/bg"
	"mayoi/internal/lsp"
	"mayoi/locales"
)

type completionSuggest struct {
	ed                 *editor
	caret, from, asked int
	items              []lsp.CompletionItem
	incomplete         bool
	sel                int
	moved              bool
	list               ui.ListState
	cancel             context.CancelFunc
	current            func() bool
}

func (a *app) closeCompletion() {
	s := &a.completion
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.ed, s.items, s.current = nil, nil, nil
}

func (a *app) completionFollow(c *ui.Context, d *editor) {
	if a.activeEditor() != d {
		return
	}
	s := &a.completion
	typed := d.completionTyped
	d.completionTyped = false
	incomplete := s.ed == d && s.incomplete
	if s.ed != nil && (s.current == nil || !s.current() || !s.ed.vscroll.Focused(c)) {
		a.closeCompletion()
	}
	if !typed || !d.vscroll.Focused(c) || d.composing || d.locked() || d.sel[0] != d.sel[1] ||
		len(d.cursors) > 0 || a.wikiSug.open || a.prefs().Vim && d.vim.mode != vimInsert {
		return
	}
	server := a.lspRunningFor(d.document)
	cl := server.live()
	if cl == nil || !cl.Completion() {
		return
	}
	snap := d.buf.Snapshot()
	caret := min(d.sel[1], snap.Len())
	from, word := completionWord(snap, caret)
	trigger := lsp.CompletionContext{TriggerKind: 1}
	if caret > 0 && slices.Contains(cl.CompletionTriggers(), snap.Slice(caret-1, caret)) {
		trigger.TriggerKind, trigger.TriggerCharacter = 2, snap.Slice(caret-1, caret)
	} else if word == "" {
		return
	} else if incomplete && s.from == from {
		trigger.TriggerKind = 3
	}
	a.askCompletion(d, server, from, trigger, false)
}

func completionWord(snap ui.TextSnapshot, caret int) (int, string) {
	from := caret
	for from > 0 {
		r := runeAt(snap, from-1)
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			break
		}
		from--
	}
	word := snap.Slice(from, caret)
	if word != "" && unicode.IsDigit(runeAt(snap, from)) {
		word = ""
	}
	return from, word
}

func (a *app) askCompletion(d *editor, server *lspServer, from int, trigger lsp.CompletionContext, manual bool) {
	a.closeCompletion()
	s := &a.completion
	s.ed, s.caret, s.from = d, d.sel[1], from
	s.sel, s.moved, s.list = 0, false, ui.ListState{}
	current := a.lspAsked(server, d, &s.asked)
	s.current = current
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	s.cancel = cancel
	uri, language, text, pos := serverURI(d.path), languageOf(d.document), d.buf.String(), caretPosition(d)
	bg.Go(func() {
		defer cancel()
		cl := server.live()
		if manual && cl == nil {
			cl = server.wait(5 * time.Second)
		}
		var list lsp.CompletionList
		var err error
		if cl != nil && cl.Completion() {
			_, err = cl.OpenContext(ctx, uri, language, text)
			if err == nil {
				list, err = cl.CompletionAt(ctx, uri, lsp.Position(pos), &trigger)
			}
		}
		a.post(func() {
			if s.ed != d || !current() {
				return
			}
			s.cancel = nil
			if err != nil || len(list.Items) == 0 {
				a.closeCompletion()
				if manual {
					if server.state() != lspRunning {
						a.lspFailed(server)
					} else {
						a.tell(note{message: locales.CompletionNone()})
					}
				}
				return
			}
			slices.SortStableFunc(list.Items, func(x, y lsp.CompletionItem) int {
				return strings.Compare(sortKey(x), sortKey(y))
			})
			s.items, s.incomplete = list.Items, list.IsIncomplete
		})
	})
}

func (a *app) completionKey(d *editor, ev ui.InputEvent) bool {
	s := &a.completion
	if s.ed != d || s.current == nil || !s.current() {
		return false
	}
	if ev.Key == ui.KeyEscape && ev.Mods == 0 {
		a.closeCompletion()
		return true
	}
	if len(s.items) == 0 {
		return false
	}
	switch {
	case ev.Key == ui.KeyDown && ev.Mods == 0:
		s.sel, s.moved = (s.sel+1)%len(s.items), true
	case ev.Key == ui.KeyUp && ev.Mods == 0:
		s.sel, s.moved = (s.sel+len(s.items)-1)%len(s.items), true
	case (ev.Key == ui.KeyEnter || ev.Key == ui.KeyTab) && ev.Mods == 0:
		a.chooseCompletion(s.sel)
	default:
		return false
	}
	a.invalidate()
	return true
}

func (a *app) chooseCompletion(i int) {
	s := &a.completion
	if i < 0 || i >= len(s.items) || s.current == nil || !s.current() {
		a.closeCompletion()
		return
	}
	d, item, current := s.ed, s.items[i], s.current
	a.closeCompletion()
	a.queueEdit(d, func(d *editor) {
		if current() {
			applyCompletion(d, item)
		}
	})
}

const (
	completionRowH = 30
	completionRows = 8
)

func (a *app) completionView(c *ui.Context, d *editor) {
	a.completionFollow(c, d)
	s := &a.completion
	if s.ed != d || len(s.items) == 0 {
		return
	}
	box := a.completionBox(c, d)
	if box == nil {
		return
	}
	box.Children(func() {
		if s.moved {
			s.list.ScrollIntoView(s.sel)
			s.moved = false
		}
		ui.List(c.Key("completion-items"), &s.list, len(s.items), func(i int) {
			a.completionRow(c, i)
		}).Height(float32(min(len(s.items), completionRows))*completionRowH + 8).Padding(4)
	})
}

func (a *app) completionBox(c *ui.Context, d *editor) *ui.Element {
	s, f, view := &a.completion, a.font, d.lastView
	snap := d.buf.Snapshot()
	g := a.geometry(d, snap.LineCount())
	var x, top, bottom float32
	if cx, cy, ch, ok := d.lines.Caret(s.from); ok && (a.wraps(d) || len(g.runs) > 0) {
		x, top = d.textX+cx-d.hscroll.X, editorPadY+cy-d.vscroll.Y
		bottom = top + ch
	} else {
		line := snap.LineAt(s.from)
		ls, _ := snap.LineRange(line)
		x, top = d.textX+f.width(snap.Slice(ls, s.from))-d.hscroll.X, editorPadY+g.top(line)-d.vscroll.Y
		bottom = top + f.lineH
	}
	if bottom < 0 || top > view.H {
		return nil
	}
	w := min(float32(480), max(view.W-16, 160))
	h := float32(min(len(s.items), completionRows))*completionRowH + 8
	x = max(8, min(x, view.W-w-8))
	box := ui.Column(c.Key("completion")).Absolute().Left(x).Width(w).Radius(8).Clip()
	if bottom+4+h > view.H && top-4-h >= 0 {
		box.Top(top - 4 - h)
	} else {
		box.Top(bottom + 4)
	}
	box = a.floating(c, box, false).KeepFocus().Role(ui.RoleList).Label(locales.CompletionPlaceholder())
	return &box
}

func (a *app) completionRow(c *ui.Context, i int) {
	s, p := &a.completion, a.pal
	it := s.items[i]
	row := ui.ButtonBase(c.Key(i)).Height(completionRowH).Padding(0, 10).Gap(8).Radius(6).
		Justify(ui.Start).AlignItems(ui.Center).Label(it.Label)
	if i != s.sel && row.Hovered() {
		row.Background(p.hover)
	}
	if row.Clicked() {
		a.chooseCompletion(i)
	}
	row.Children(func() {
		a.pickMark(c, i == s.sel)
		ui.Icon(c, namedIcon(completionIcon(it.Kind))).FontSize(14).TextColor(p.muted)
		ui.Text(c, it.Label).FontSize(13).SingleLine().Shrink(0)
		if it.Detail != "" {
			ui.Text(c, it.Detail).FontSize(11.5).TextColor(p.faint).SingleLine().Shrink(1).MinWidth(0)
		}
	})
}
