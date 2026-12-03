package main

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

type snippetStop struct {
	number, from, to int
	nested           bool
}

type snippetSession struct {
	stops   []snippetStop
	current int
	version uint64
}

// linkSnippetStops expands mirrors before indentation changes their byte offsets.
func linkSnippetStops(text string, stops []snippetStop) (string, []snippetStop) {
	slices.SortStableFunc(stops, func(a, b snippetStop) int { return cmp.Compare(a.from, b.from) })
	if !separateSnippetStops(stops) {
		return text, stops
	}
	values := map[int]string{}
	for _, st := range stops {
		if values[st.number] == "" {
			values[st.number] = text[st.from:st.to]
		}
	}
	var b strings.Builder
	end := 0
	final := false
	for i, st := range stops {
		b.WriteString(text[end:st.from])
		from := b.Len()
		b.WriteString(values[st.number])
		stops[i].from, stops[i].to = from, b.Len()
		end = st.to
		final = final || st.number == 0
	}
	b.WriteString(text[end:])
	if !final {
		stops = append(stops, snippetStop{number: 0, from: b.Len(), to: b.Len()})
	}
	return b.String(), stops
}

func separateSnippetStops(stops []snippetStop) bool {
	end := 0
	for _, st := range stops {
		if st.nested || st.from < end {
			return false
		}
		end = st.to
	}
	return true
}

func firstSnippetStop(stops []snippetStop) int {
	first := 0
	for i, st := range stops {
		if st.number > 0 && (stops[first].number == 0 || st.number < stops[first].number) {
			first = i
		}
	}
	return first
}

func (d *editor) startSnippet(stops []snippetStop) {
	if d.locked() || !separateSnippetStops(stops) {
		return
	}
	first := firstSnippetStop(stops)
	if stops[first].number > 0 {
		d.snippet = &snippetSession{stops: stops, current: first, version: d.buf.Version()}
	}
}

// Held input belongs to the session's mirrors and must not outlive them.
func (d *editor) endSnippet() {
	if d.snippet != nil {
		d.snippet = nil
		d.held = false
	}
}

func (d *editor) snippetContains(sel [2]int) bool {
	st := d.snippet.stops[d.snippet.current]
	return min(sel[0], sel[1]) >= st.from && max(sel[0], sel[1]) <= st.to
}

func (a *app) snippetFollow(d *editor) {
	if d.snippet == nil {
		return
	}
	if a.activeEditor() != d || len(d.cursors) > 0 || d.locked() || a.prefs().Vim && d.vim.mode != vimInsert {
		d.endSnippet()
		return
	}
	if d.composing || d.held {
		return
	}
	if d.buf.Version() != d.snippet.version {
		d.endSnippet()
		return
	}
	if d.snippetContains(d.sel) {
		return
	}
	s := d.snippet
	number := s.stops[s.current].number
	for i, st := range s.stops {
		if st.number == number && min(d.sel[0], d.sel[1]) >= st.from && max(d.sel[0], d.sel[1]) <= st.to {
			s.current = i
			d.closers = nil
			return
		}
	}
	d.endSnippet()
}

func (a *app) snippetKey(d *editor, ev ui.InputEvent) bool {
	a.snippetFollow(d)
	if d.snippet == nil || d.composing {
		return false
	}
	switch {
	case ev.Key == ui.KeyEscape && ev.Mods == 0:
		d.endSnippet()
	case ev.Key == ui.KeyTab && (ev.Mods == 0 || ev.Mods == ui.Shift):
		back := ev.Mods == ui.Shift
		a.closeCompletion()
		d.cmds = append(d.cmds, func(d *editor) { d.snippetTab(back) })
	default:
		return false
	}
	return true
}

func (d *editor) snippetTab(back bool) {
	s := d.snippet
	if s == nil {
		return
	}
	current, next := s.stops[s.current].number, -1
	for i, st := range s.stops {
		n := st.number
		if back {
			if n > 0 && n < current && (next < 0 || n > s.stops[next].number) {
				next = i
			}
			continue
		}
		if n != 0 && n <= current {
			continue
		}
		if next < 0 || n > 0 && (s.stops[next].number == 0 || n < s.stops[next].number) {
			next = i
		}
	}
	if next < 0 {
		return
	}
	s.current = next
	d.closers = nil
	st := s.stops[next]
	d.hist.typing = false
	d.sel = [2]int{st.from, st.to}
	d.selectRange(st.from, st.to, false)
	if st.number == 0 {
		d.endSnippet()
	}
}

// snippetEdits joins mirrors to the same transaction as the primary edit.
func (d *editor) snippetEdits(sel [2]int, edits []textEdit) ([2]int, []textEdit) {
	s := d.snippet
	if s == nil {
		return sel, edits
	}
	if len(edits) != 1 || len(d.cursors) > 0 || d.composing || d.held || s.version != d.hist.snap.Version() || !d.snippetContains(d.sel) {
		d.endSnippet()
		return sel, edits
	}
	e := edits[0]
	st := s.stops[s.current]
	if e.start < st.from || e.end > st.to {
		d.endSnippet()
		return sel, edits
	}
	left, right := e.start-st.from, e.end-st.from
	delta := utf8.RuneCountInString(e.text) - (e.end - e.start)
	edits = nil
	for i := len(s.stops) - 1; i >= 0; i-- {
		other := s.stops[i]
		if other.number != st.number {
			continue
		}
		change := textEdit{other.from + left, other.from + right, e.text}
		edits = append(edits, change)
		s.stops[i].to += delta
		for j := i + 1; j < len(s.stops); j++ {
			s.stops[j].from += delta
			s.stops[j].to += delta
		}
		if i < s.current {
			sel[0], sel[1] = sel[0]+delta, sel[1]+delta
		}
	}
	return sel, edits
}

// snippetTyping commits the area's edit and its mirrors after IME composition ends.
func (d *editor) snippetTyping(old, now ui.TextSnapshot, sel [2]int) bool {
	if d.snippet == nil {
		return false
	}
	if d.held {
		sel = d.heldSel
	}
	d.held = false
	start, end, text, ok := typedAt(old, now, sel)
	st := d.snippet.stops[d.snippet.current]
	if !ok || start < st.from || end > st.to || d.snippet.version != old.Version() {
		d.endSnippet()
		return false
	}
	at := start + utf8.RuneCountInString(text)
	after := [2]int{at, at}
	if d.typedSel {
		after = d.sel
	}
	closers := slices.Clone(d.closers)
	primary := 0
	for _, other := range d.snippet.stops[d.snippet.current+1:] {
		if other.number == st.number {
			primary++
		}
	}
	beforeSel, nativeCaret := d.sel, after[1]
	d.hist.snap, d.sel = old, sel
	after, edits := d.snippetEdits(after, []textEdit{{start, end, text}})
	if d.snippet == nil {
		d.hist.snap, d.sel = now, beforeSel
		return false
	}
	// The text area already applied the primary, so only its mirrors write now.
	delta := now.Len() - old.Len()
	for i, e := range edits {
		if i == primary {
			continue
		}
		if i < primary {
			e.start, e.end = e.start+delta, e.end+delta
		}
		d.buf.Replace(e.start, e.end, e.text)
	}
	d.appliedEdits(after, edits)
	shift := d.sel[1] - nativeCaret
	for i := range closers {
		closers[i] += shift
	}
	d.closers = closers
	d.hist.typing = true
	d.typedSel = true
	return true
}
