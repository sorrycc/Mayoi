package main

import (
	"encoding/json"
	"fmt"
	"mayoi/locales"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// Vim mappings are a user preference, not a workspace setting. The compiled
// rules are immutable and never run during macro or :normal replay.
type vimMappings struct {
	rules   [3][]vimMapping
	insert  rune
	timeout time.Duration
}

type vimMapping struct {
	before, after []rune
	command       string
}

const (
	mapNormal = iota
	mapVisual
	mapOperator
)

type vimMappingConfig struct {
	TimeoutMS       *int            `json:"timeoutMs"`
	Normal          []vimMappingRow `json:"normal"`
	Visual          []vimMappingRow `json:"visual"`
	OperatorPending []vimMappingRow `json:"operatorPending"`
	Insert          []vimMappingRow `json:"insert"`
}

type vimMappingRow struct {
	Before   []string `json:"before"`
	After    []string `json:"after"`
	Commands []string `json:"commands"`
}

func vimMapRunes(keys []string) ([]rune, error) {
	if len(keys) == 0 || len(keys) > 16 {
		return nil, fmt.Errorf("expected 1–16 keys")
	}
	out := make([]rune, 0, len(keys))
	for _, key := range keys {
		switch key {
		case "<Esc>":
			out = append(out, '\x1b')
		case "<Leader>", "<Space>":
			out = append(out, ' ')
		default:
			if len(key) != 1 || key[0] < ' ' || key[0] > '~' {
				return nil, fmt.Errorf("unsupported key %q (use a printable ASCII key, <Leader> or <Esc>)", key)
			}
			out = append(out, rune(key[0]))
		}
	}
	return out, nil
}

func parseVimMappings(raw string, known func(string) bool) (*vimMappings, error) {
	if raw == "" || raw == "null" {
		return nil, nil
	}
	var conf vimMappingConfig
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&conf); err != nil {
		return nil, err
	}
	out := &vimMappings{timeout: 300 * time.Millisecond}
	if conf.TimeoutMS != nil {
		if *conf.TimeoutMS < 50 || *conf.TimeoutMS > 5000 {
			return nil, fmt.Errorf("timeoutMs must be between 50 and 5000")
		}
		out.timeout = time.Duration(*conf.TimeoutMS) * time.Millisecond
	}
	for mode, rows := range [][]vimMappingRow{conf.Normal, conf.Visual, conf.OperatorPending, conf.Insert} {
		name := []string{"normal", "visual", "operatorPending", "insert"}[mode]
		for i, row := range rows {
			bad := func(err any) (*vimMappings, error) { return nil, fmt.Errorf("%s[%d]: %v", name, i+1, err) }
			before, err := vimMapRunes(row.Before)
			if err != nil {
				return bad(err)
			}
			if slices.Contains(before, '\x1b') {
				return bad("Esc is reserved for cancellation")
			}
			var m vimMapping
			m.before = before
			if len(row.Commands) != 0 {
				if len(row.Commands) != 1 || len(row.After) != 0 || (mode != mapNormal && mode != mapVisual) {
					return bad("use one command or one after action; commands are only for normal and visual mode")
				}
				if !known(row.Commands[0]) {
					return bad(fmt.Sprintf("unknown Mayoi command %q", row.Commands[0]))
				}
				m.command = row.Commands[0]
			} else {
				m.after, err = vimMapRunes(row.After)
				if err != nil {
					return bad(err)
				}
			}
			if mode == 3 {
				if out.insert != 0 || len(before) != 2 || before[0] != before[1] ||
					before[0] < 'a' || before[0] > 'z' || string(m.after) != "\x1b" {
					return bad("insert mode supports one repeated lowercase letter mapped to <Esc>")
				}
				out.insert = before[0]
				continue
			}
			if before[0] >= '0' && before[0] <= '9' {
				return bad("a mapping cannot start with a digit; digits are Vim counts")
			}
			if m.command == "" && !validVimMapAction(mode, m.after) {
				return bad("after must be one complete native Vim action (a motion in operator-pending mode)")
			}
			for _, old := range out.rules[mode] {
				if slices.Equal(old.before, before) {
					return bad(fmt.Sprintf("duplicate sequence %q", string(before)))
				}
				if slices.Equal(old.before[:min(len(old.before), len(before))], before[:min(len(old.before), len(before))]) {
					return bad(fmt.Sprintf("prefix conflict with %q", string(old.before)))
				}
			}
			out.rules[mode] = append(out.rules[mode], m)
		}
	}
	return out, nil
}

// A mapping emits one command, not a script. Checking intermediates prevents
// a permissive parseVim command from silently accepting trailing keys.
func validVimMapAction(mode int, action []rune) bool {
	if string(action) == "\x1b" {
		return mode != mapOperator
	}
	var prefix []rune
	vm := vimNormal
	switch mode {
	case mapVisual:
		vm = vimVisual
	case mapOperator:
		prefix = []rune{'d'}
	}
	for i := 1; i <= len(action); i++ {
		c, st := parseVim(append(slices.Clone(prefix), action[:i]...), vm)
		if i < len(action) && st != vimMore || i == len(action) && (st != vimDone || mode == mapOperator && c.key == "line") {
			return false
		}
	}
	return true
}

func (a *app) vimMappings() *vimMappings {
	raw := a.settings.VimMappings // never execute commands from a project file
	if string(raw) != a.vimMapRaw {
		a.vimMapRaw = string(raw)
		conf, err := parseVimMappings(a.vimMapRaw, func(id string) bool { return a.vimMapCommand(id) != nil })
		if err != nil {
			a.fail("%s", locales.VimMappingsInvalid(err.Error()))
		} else {
			a.vimMapConfig = conf
		}
	}
	return a.vimMapConfig
}

// Use the command palette's IDs, but not its argument-taking aliases.
func (a *app) vimMapCommand(id string) func() {
	for _, c := range a.commands() {
		if c.id == id {
			return c.run
		}
	}
	return nil
}

type vimMappingState struct {
	config       *vimMappings
	prefix       []rune
	deadline     time.Time
	mode         int
	insert, edit vimInsertCandidate
	breakInsert  bool
}

type vimInsertCandidate struct {
	at    time.Time
	snap  ui.TextSnapshot
	sel   [2]int
	redo  []histStep
	after uint64
	caret int
	valid bool
}

func (v *vimState) mapState(conf *vimMappings) *vimMappingState {
	if v.mapping.config != conf {
		v.mapping = vimMappingState{config: conf}
	}
	return &v.mapping
}

func vimCountLength(keys []rune) int {
	i := 0
	for i < len(keys) && keys[i] >= '0' && keys[i] <= '9' && (i > 0 || keys[i] != '0') {
		i++
	}
	return i
}

func (a *app) vimMappedKey(d *editor, r rune, now time.Time) bool {
	conf := a.vimMappings()
	v := &d.vim
	s := v.mapState(conf)
	if conf == nil {
		return false
	}
	if now.IsZero() {
		now = time.Now()
	}
	mode := mapNormal
	count := vimCountLength(v.keys)
	inMotion := false
	if v.operatorPending() {
		// An operator awaiting a motion can take mappings, unlike one
		// awaiting the character of f, the object of i, or the end of g_.
		c, st := parseVim(append(slices.Clone(v.keys), 'h'), v.mode)
		inMotion = st == vimDone && c.key == "h"
		mode = mapOperator
	} else if v.mode.visual() {
		mode = mapVisual
	}
	if len(s.prefix) != 0 && (s.mode != mode || !now.Before(s.deadline)) {
		s.prefix = nil
	}
	if len(s.prefix) != 0 && r == '\x1b' {
		s.prefix = nil
		v.keys = v.keys[:0]
		return true
	}
	if len(v.keys) != count && !inMotion {
		return false
	}
	match := append(s.prefix, r)
	for _, m := range conf.rules[mode] {
		if len(match) > len(m.before) || !slices.Equal(m.before[:len(match)], match) {
			continue
		}
		if len(m.before) > len(match) {
			s.prefix, s.deadline, s.mode = match, now.Add(conf.timeout), mode
			return true
		}
		s.prefix = nil
		if m.command != "" {
			v.keys = v.keys[:0]
			a.post(func() {
				if run := a.vimMapCommand(m.command); run != nil {
					run()
				} else {
					a.fail("%s", locales.VimMappingsMissingCommand(m.command))
				}
			})
		} else if string(m.after) == "\x1b" {
			v.keys = v.keys[:0]
			a.vimTake(d, '\x1b')
		} else {
			after := m.after
			start := 0
			if mode == mapOperator {
				start = len(v.keys)
				for start > count && v.keys[start-1] >= '0' && v.keys[start-1] <= '9' {
					start--
				}
			}
			if n := vimCountLength(after); n > 0 && start < len(v.keys) {
				// 2J for J -> 5j is 10j, not 25j. An operator's
				// earlier count is separate from its motion's count.
				left, _ := strconv.Atoi(string(v.keys[start:]))
				right, _ := strconv.Atoi(string(after[:n]))
				after = append([]rune(strconv.Itoa(max(1, min(left, 10000))*max(1, min(right, 10000)))), after[n:]...)
				v.keys = v.keys[:start]
			}
			for _, key := range after {
				a.vimTake(d, key)
			}
		}
		return true
	}
	if len(s.prefix) != 0 {
		// Do not replay an invalid chord as unrelated, possibly editing
		// commands. Native behavior applies to keys that never start one.
		s.prefix = nil
		v.keys = v.keys[:0]
		return true
	}
	return false
}

// breakSequence sees physical navigation, clicks and edit commands before
// the text area. On GTK ordinary text can arrive with no key-down event.
func (s *vimMappingState) breakSequence(ev ui.InputEvent, mode vimMode) {
	switch ev.Kind {
	case ui.InputPointerDown, ui.InputCommand:
		s.prefix = nil
		s.breakInsert = mode == vimInsert
	case ui.InputKeyDown:
		r, ok := vimRune(ev, false)
		if mode == vimInsert && s.config != nil && (!ok || r != s.config.insert || ev.Repeat) {
			s.breakInsert = true
		}
	}
}

// The legacy MyGo area owns native text and IME events. Observe only
// committed, adjacent one-letter edits; do not take printable key-downs or
// emulate text events. Program edits have already advanced hist.snap.
func (a *app) vimBeforeObserve(d *editor, focused bool) {
	v := &d.vim
	s := v.mapState(a.vimMapConfig)
	s.edit = vimInsertCandidate{}
	if !focused || !a.prefs().Vim || v.mode != vimInsert || s.config == nil || s.config.insert == 0 ||
		d.composing || d.held || d.snippet != nil || d.locked() {
		s.insert = vimInsertCandidate{}
		return
	}
	if h := &d.hist; h.seen && h.snap.Version() != d.buf.Version() {
		s.edit = vimInsertCandidate{snap: h.snap, sel: d.sel, valid: true}
		if h.group == groupOpen {
			s.edit.redo = slices.Clone(h.redo)
		}
	}
}

func (a *app) vimObserveInsert(d *editor, anchor, caret int, now time.Time) bool {
	v := &d.vim
	s := &v.mapping
	if s.breakInsert || d.composing || v.mode != vimInsert {
		s.insert = vimInsertCandidate{}
		s.breakInsert = false
		return false
	}
	if s.config == nil || s.config.insert == 0 {
		return false
	}
	edit := s.edit
	prev := s.insert
	snap := d.buf.Snapshot()
	if !edit.valid {
		if prev.valid && (snap.Version() != prev.after || anchor != prev.caret || caret != prev.caret) {
			s.insert = vimInsertCandidate{}
		}
		return false
	}
	s.insert = vimInsertCandidate{}
	lo, hi := min(edit.sel[0], edit.sel[1]), max(edit.sel[0], edit.sel[1])
	n := snap.Version() - edit.snap.Version()
	letter := string(s.config.insert)
	if n < 1 || n > 2 || caret != lo+int(n) || anchor != caret ||
		snap.Len() != edit.snap.Len()-(hi-lo)+int(n) || snap.Slice(lo, caret) != strings.Repeat(letter, int(n)) {
		return false
	}
	var chord vimInsertCandidate
	switch {
	case n == 2:
		// Two native transactions in one frame; a pasted "jj" is one.
		chord = edit
	case prev.valid && prev.after == edit.snap.Version() && lo == hi && lo == prev.caret && now.Sub(prev.at) < s.config.timeout:
		chord = prev
	default:
		edit.at, edit.after, edit.caret = now, snap.Version(), caret
		s.insert = edit
		return false
	}
	start, end := min(chord.sel[0], chord.sel[1]), max(chord.sel[0], chord.sel[1])
	d.sel = [2]int{anchor, caret}
	d.edit(chord.sel, textEdit{start, caret, chord.snap.Slice(start, end)})
	if h := &d.hist; len(h.undo) > 0 && h.undo[len(h.undo)-1].snap.Version() == chord.snap.Version() {
		h.undo = h.undo[:len(h.undo)-1]
		h.redo = chord.redo
	}
	v.mode = vimNormal
	a.vimRecordInsert(d)
	a.vimEndInsert(d)
	return true
}
