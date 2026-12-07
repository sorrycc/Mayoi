package main

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mayoi/internal/bg"
	"mayoi/internal/lsp"
	"mayoi/internal/workspace"
	"mayoi/locales"
)

type completionSuggest struct {
	ed                 *editor
	server             *lspServer
	caret, from, asked int
	snap               ui.TextSnapshot
	baseCaret          int
	all                []lsp.CompletionItem
	keys               []string
	items              []lsp.CompletionItem
	incomplete         bool
	sel                int
	moved              bool
	list               listState
	cancel             context.CancelFunc
	wait               *bg.Timer
	due                time.Time
	trigger            lsp.CompletionContext
	current            func() bool
	valid              func() bool
}

const completionDelay = 10 * time.Millisecond

func (a *app) stopCompletionRequest() {
	s := &a.completion
	if s.wait != nil {
		s.wait.Stop()
		s.wait = nil
	}
	s.due = time.Time{}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
}

func (a *app) closeCompletion() {
	a.stopCompletionRequest()
	s := &a.completion
	s.ed, s.server, s.all, s.keys, s.items, s.current, s.valid = nil, nil, nil, nil, nil, nil, nil
	s.snap = ui.TextSnapshot{}
}

func (a *app) completionFollow(d *editor) {
	if a.activeEditor() != d {
		return
	}
	s := &a.completion
	typed := d.completionTyped
	d.completionTyped = false
	if s.ed != nil && (s.valid != nil && !s.valid() || !s.ed.vscroll.Focused()) {
		a.closeCompletion()
	}
	if !typed {
		a.followCompletionRequest(d)
		return
	}
	if !d.vscroll.Focused() || d.composing || d.locked() || d.sel[0] != d.sel[1] ||
		len(d.cursors) > 0 || a.wikiSug.open || a.prefs().Vim && d.vim.mode != vimInsert {
		a.closeCompletion()
		return
	}
	server := a.lspRunningFor(d.document)
	cl := server.live()
	if cl == nil || !cl.Completion() {
		a.closeCompletion()
		return
	}
	snap := d.buf.Snapshot()
	caret := min(d.sel[1], snap.Len())
	from, word := completionWord(snap, caret)
	trigger := lsp.CompletionContext{TriggerKind: 1}
	if caret > 0 && slices.Contains(cl.CompletionTriggers(), snap.Slice(caret-1, caret)) {
		trigger.TriggerKind, trigger.TriggerCharacter = 2, snap.Slice(caret-1, caret)
	} else if word == "" {
		a.closeCompletion()
		return
	} else if a.refilterCompletion(d, from, word) {
		if !s.incomplete && strings.HasPrefix(word, s.snap.Slice(from, s.baseCaret)) {
			return
		}
		if s.incomplete {
			trigger.TriggerKind = 3
		}
	} else {
		a.closeCompletion()
	}
	a.askCompletion(d, server, from, trigger, false)
}

func (a *app) followCompletionRequest(d *editor) {
	c := ui.Current()
	s := &a.completion
	if s.ed != d {
		return
	}
	if s.current == nil || !s.current() {
		a.closeCompletion()
		return
	}
	if !s.due.IsZero() && !c.Now().Before(s.due) {
		a.startCompletionRequest(d, s.server, s.trigger, false, s.current)
	}
}

func (a *app) refilterCompletion(d *editor, from int, word string) bool {
	s := &a.completion
	if s.ed != d || s.from != from || len(s.all) == 0 {
		return false
	}
	snap := d.buf.Snapshot()
	start, end, ok := changedRunes(s.snap, snap, s.baseCaret)
	if !ok || start < from || end > s.baseCaret || snap.Len()-s.snap.Len() != d.sel[1]-s.baseCaret {
		return false
	}
	var selected lsp.CompletionItem
	if s.sel < len(s.items) {
		selected = s.items[s.sel]
	}
	var items []lsp.CompletionItem
	sel := 0
	for _, match := range workspace.Fuzzy(s.keys, word, len(s.all)) {
		item, ok := rebaseCompletion(s.all[match.Index], s.snap, snap, from, s.baseCaret, d.sel[1])
		if !ok {
			return false
		}
		if item.Label == selected.Label && item.Detail == selected.Detail && item.Kind == selected.Kind {
			sel = len(items)
		}
		items = append(items, item)
	}
	a.stopCompletionRequest()
	s.items, s.sel, s.moved, s.caret = items, sel, true, d.sel[1]
	s.current = a.lspAsked(s.server, d, &s.asked)
	return true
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
	s := &a.completion
	if s.ed != d || s.server != server || s.from != from || s.current == nil || !s.current() {
		a.closeCompletion()
		s.sel, s.moved, s.list = 0, false, listState{}
	}
	a.stopCompletionRequest()
	s.ed, s.caret, s.from = d, d.sel[1], from
	s.server = server
	root, path, language, picks := a.root, d.path, languageOf(d.document), a.picksOpened
	s.valid = func() bool {
		return a.root == root && a.activeEditor() == d && d.path == path && languageOf(d.document) == language &&
			a.picksOpened == picks && server.current()
	}
	current := a.lspAsked(server, d, &s.asked)
	s.current = current
	if manual || trigger.TriggerKind == 2 {
		a.startCompletionRequest(d, server, trigger, manual, current)
		return
	}
	s.trigger, s.due = trigger, a.frameAt.Add(completionDelay)
	s.wait = bg.AfterFunc(completionDelay, a.invalidate)
}

func (a *app) startCompletionRequest(d *editor, server *lspServer, trigger lsp.CompletionContext, manual bool, current func() bool) {
	a.stopCompletionRequest()
	s := &a.completion
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	s.cancel = cancel
	snap, at := d.buf.Snapshot(), d.sel[1]
	uri, language, pos := serverURI(d.path), languageOf(d.document), caretPosition(d)
	bg.Go(func() {
		defer cancel()
		cl := server.live()
		if manual && cl == nil {
			cl = server.wait(5 * time.Second)
		}
		var list lsp.CompletionList
		var err error
		if cl != nil && cl.Completion() {
			_, err = cl.OpenContext(ctx, uri, language, snap.String())
			if err == nil {
				list, err = cl.CompletionAt(ctx, uri, lsp.Position(pos), &trigger)
			}
		}
		a.post(func() {
			if s.ed != d || !current() {
				return
			}
			a.receiveCompletion(list, snap, at, err, manual)
		})
	})
}

func (a *app) receiveCompletion(list lsp.CompletionList, snap ui.TextSnapshot, at int, err error, manual bool) {
	s := &a.completion
	s.cancel = nil
	if err != nil || len(list.Items) == 0 {
		server := s.server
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
	var selected lsp.CompletionItem
	if s.sel < len(s.items) {
		selected = s.items[s.sel]
	}
	slices.SortStableFunc(list.Items, func(x, y lsp.CompletionItem) int {
		return strings.Compare(sortKey(x), sortKey(y))
	})
	s.all, s.items, s.incomplete, s.snap, s.baseCaret = list.Items, list.Items, list.IsIncomplete, snap, at
	s.keys, s.sel = make([]string, len(list.Items)), 0
	for i, item := range list.Items {
		s.keys[i] = item.FilterText
		if s.keys[i] == "" {
			s.keys[i] = item.Label
		}
		if item.Label == selected.Label && item.Detail == selected.Detail && item.Kind == selected.Kind {
			s.sel = i
		}
	}
	s.moved = true
}

// Cached edits belong to the original query; consuming the new prefix keeps acceptance from duplicating it.
func rebaseCompletion(item lsp.CompletionItem, old, now ui.TextSnapshot, from, before, after int) (lsp.CompletionItem, bool) {
	if old.Version() == now.Version() {
		return item, true
	}
	delta := after - before
	if item.TextEdit != nil {
		edit := *item.TextEdit
		start, end, ok := completionEditRange(old, edit.Range)
		if !ok || start > before || end < before {
			return item, false
		}
		if start > from {
			edit.NewText = old.Slice(from, start) + edit.NewText
			start = from
		}
		edit.Range = lsp.Range{Start: lsp.Position(positionOf(now, start)), End: lsp.Position(positionOf(now, end+delta))}
		item.TextEdit = &edit
	}
	item.AdditionalTextEdits = slices.Clone(item.AdditionalTextEdits)
	for i := range item.AdditionalTextEdits {
		edit := &item.AdditionalTextEdits[i]
		start, end, ok := completionEditRange(old, edit.Range)
		if !ok {
			return item, false
		}
		if end <= from {
			continue
		}
		if start < before {
			return item, false
		}
		edit.Range = lsp.Range{Start: lsp.Position(positionOf(now, start+delta)), End: lsp.Position(positionOf(now, end+delta))}
	}
	return item, true
}

func completionEditRange(snap ui.TextSnapshot, span lsp.Range) (int, int, bool) {
	start, end := posRune(snap, fromLSP(span.Start)), posRune(snap, fromLSP(span.End))
	return start, end, start <= end && positionOf(snap, start) == fromLSP(span.Start) && positionOf(snap, end) == fromLSP(span.End)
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
			if err := applyCompletion(d, item); err != nil {
				a.fail("%s", err)
			}
		}
	})
}

const (
	completionRowH = 30
	completionRows = 8
)

func (a *app) completionView(d *editor) {
	a.completionFollow(d)
	s := &a.completion
	if s.ed != d || len(s.items) == 0 {
		return
	}
	box := a.completionBox(d)
	if box == nil {
		return
	}
	box.Children(func() {
		if s.moved {
			s.list.ScrollIntoView(s.sel)
			s.moved = false
		}
		sel := ui.NewSignal(0)
		ui.Effect(func() {
			tick()
			if s.sel != sel.Peek() {
				sel.Set(s.sel)
			}
		})
		ui.Watch(sel.Get, func(i, _ int) {
			if i != s.sel {
				s.sel = i
				requestFrame()
			}
		})
		items := follow(func() []int {
			tick()
			out := make([]int, len(s.items))
			for i := range out {
				out[i] = i
			}
			return out
		})
		list := ui.List(items, func(i int) int { return i }, func(i int, _ ui.ListRow) {
			live(func() { a.completionRow(i) })
		}).Select(sel)
		list.Key("completion-items").
			Style(style.Height(float32(min(len(s.items), completionRows))*completionRowH+8), style.Padding(4))
		s.list.bind(list, list.Element)
	})
}

func (a *app) completionBox(d *editor) *ui.Element {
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
	box := ui.Column().Key("completion").Style(style.Position(style.Absolute), style.Left(x), style.Width(w), style.Radius(8), style.Overflow(style.Clip))
	if bottom+4+h > view.H && top-4-h >= 0 {
		box.Style(style.Top(top - 4 - h))
	} else {
		box.Style(style.Top(bottom + 4))
	}
	box = a.floating(box, false).KeepFocus().Role(ui.RoleList).Label(locales.CompletionPlaceholder())
	return &box
}

func (a *app) completionRow(i int) {
	s, p := &a.completion, a.pal
	it := s.items[i]
	row := ui.ButtonBase().Key(i).Style(style.Height(completionRowH), style.Padding(0, 10), style.Gap(8), style.Radius(6), style.Justify(style.Start), style.Align(style.Center)).Label(it.Label)
	if i != s.sel {
		row.Style(style.Hover(style.Background(p.hover)))
	}
	row.OnClick(func() {
		a.chooseCompletion(i)
	})
	row.Children(func() {
		a.pickMark(i == s.sel)
		ui.Icon(namedIcon(completionIcon(it.Kind))).Style(style.FontSize(14), style.TextColor(p.muted))
		ui.Text(it.Label).Style(style.FontSize(13), style.SingleLine(true), style.NoShrink(true))
		if it.Detail != "" {
			ui.Text(it.Detail).Style(style.FontSize(11.5), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		}
	})
}
