package main

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

func insertTestSnippet(hs *harness, d *editor, body string) {
	hs.t.Helper()
	hs.a.queueEdit(d, func(d *editor) { expandSnippet(d, body, hs.a.snippetVars(d)) })
	hs.settle()
}

func expectSnippet(t *testing.T, d *editor, number int, selected string) {
	t.Helper()
	s := d.snippet
	if s == nil || s.stops[s.current].number != number {
		t.Fatalf("session %+v, want stop %d", s, number)
	}
	st := s.stops[s.current]
	if d.sel != [2]int{st.from, st.to} || d.buf.Snapshot().Slice(st.from, st.to) != selected {
		t.Fatalf("selection %v, stop %+v, text %q; want %q", d.sel, st, d.buf.String(), selected)
	}
	expectSnippetRanges(t, d)
}

func expectSnippetRanges(t *testing.T, d *editor) {
	t.Helper()
	s := d.snippet
	if s == nil {
		t.Fatal("session ended")
	}
	snap := d.buf.Snapshot()
	values := map[int]string{}
	for _, st := range s.stops {
		if st.from < 0 || st.to < st.from || st.to > snap.Len() {
			t.Fatalf("invalid range %+v in %q", st, d.buf.String())
		}
		value := snap.Slice(st.from, st.to)
		if previous, ok := values[st.number]; ok && previous != value {
			t.Fatalf("mirror %d is %q, want %q; stops %+v", st.number, value, previous, s.stops)
		}
		values[st.number] = value
	}
	if s.version != snap.Version() || !separateSnippetStops(s.stops) {
		t.Fatalf("stale or overlapping session %+v, text %q", s, d.buf.String())
	}
}

func TestSnippetNavigation(t *testing.T) {
	for _, body := range []string{"Call(${1:name}, ${2:value})$0", "Call(${3:name}, ${9:value})$0", "Call(${3:name}, ${9:value})"} {
		t.Run(body, func(t *testing.T) {
			hs, d := editHarness(t, "a.txt", "")
			insertTestSnippet(hs, d, body)
			first, second := 3, 9
			if strings.Contains(body, "${1:") {
				first, second = 1, 2
			}
			expectSnippet(t, d, first, "name")
			hs.key(ui.Shift, ui.KeyTab)
			expectSnippet(t, d, first, "name")
			hs.key(0, ui.KeyTab)
			expectSnippet(t, d, second, "value")
			hs.key(ui.Shift, ui.KeyTab)
			expectSnippet(t, d, first, "name")
			hs.key(0, ui.KeyTab)
			hs.key(0, ui.KeyTab)
			expectSel(t, d, 17, 17)
			if d.snippet != nil {
				t.Fatal("final stop kept the session")
			}
			hs.key(0, ui.KeyTab)
			expectText(t, d, "Call(name, value)   ")
			hs.key(ui.Shift, ui.KeyTab)
			expectText(t, d, "Call(name, value)   ")
		})
	}
}

func TestSnippetMirrorsAndHistory(t *testing.T) {
	hs, d := editHarness(t, "a.txt", "")
	insertTestSnippet(hs, d, "$3 | ${1:中文😀} | $1 | ${3:终}$0")
	expectText(t, d, "终 | 中文😀 | 中文😀 | 终")
	expectSnippet(t, d, 1, "中文😀")
	hs.insert("新😀")
	hs.settle()
	expectText(t, d, "终 | 新😀 | 新😀 | 终")
	expectSnippetRanges(t, d)
	hs.insert("文")
	hs.key(0, ui.KeyBackspace)
	expectText(t, d, "终 | 新😀 | 新😀 | 终")
	expectSnippetRanges(t, d)
	hs.key(0, ui.KeyTab)
	expectSnippet(t, d, 3, "终")
	hs.insert("早😀")
	hs.settle()
	expectText(t, d, "早😀 | 新😀 | 新😀 | 早😀")
	expectSnippetRanges(t, d)
	hs.key(ui.Cmd, ui.KeyZ)
	expectText(t, d, "终 | 新😀 | 新😀 | 终")
	if d.snippet != nil {
		t.Fatal("undo retained a session")
	}
	hs.key(ui.Cmd|ui.Shift, ui.KeyZ)
	expectText(t, d, "早😀 | 新😀 | 新😀 | 早😀")
	if d.snippet != nil {
		t.Fatal("redo resurrected a session")
	}
	hs.insert("!")
	expectText(t, d, "早😀! | 新😀 | 新😀 | 早😀")
	hs.key(ui.Cmd, ui.KeyZ)
	hs.key(ui.Cmd, ui.KeyZ)
	hs.key(ui.Cmd, ui.KeyZ)
	hs.key(ui.Cmd, ui.KeyZ)
	expectText(t, d, "")
}

func TestSnippetMultilineIndent(t *testing.T) {
	hs, d := editHarness(t, "a.txt", "// 中文😀\n  ")
	d.indent = indentStyle{size: 2}
	at := d.buf.Len()
	hs.place(d, at, at)
	insertTestSnippet(hs, d, "${3:中😀}\n\t$3\n${8:尾}$0")
	expectText(t, d, "// 中文😀\n  中😀\n    中😀\n  尾")
	expectSnippet(t, d, 3, "中😀")
	hs.insert("变😀\n中文")
	hs.settle()
	expectText(t, d, "// 中文😀\n  变😀\n中文\n    变😀\n中文\n  尾")
	expectSnippetRanges(t, d)
	hs.key(0, ui.KeyTab)
	expectSnippet(t, d, 8, "尾")
	hs.key(0, ui.KeyTab)
	expectSel(t, d, d.buf.Len(), d.buf.Len())
}

func TestSnippetEmptyAndFinalStops(t *testing.T) {
	for _, body := range []string{"$1$2$0", "$1$1$2$0", "$2$1$0"} {
		t.Run(body, func(t *testing.T) {
			hs, d := editHarness(t, "a.txt", "")
			insertTestSnippet(hs, d, body)
			expectSnippet(t, d, 1, "")
			hs.insert("中😀")
			hs.settle()
			want := "中😀"
			if strings.Count(body, "$1") == 2 {
				want += want
			}
			expectText(t, d, want)
			expectSnippetRanges(t, d)
			hs.key(0, ui.KeyTab)
			expectSnippet(t, d, 2, "")
			hs.insert("尾")
			hs.settle()
			if body == "$2$1$0" {
				expectText(t, d, "尾"+want)
			} else {
				expectText(t, d, want+"尾")
			}
			hs.key(0, ui.KeyTab)
			expectSel(t, d, d.buf.Len(), d.buf.Len())
			if d.snippet != nil {
				t.Fatal("session survived $0")
			}
		})
	}
	for _, body := range []string{"abc$0def", "abcdef"} {
		hs, d := editHarness(t, "b.txt", "")
		insertTestSnippet(hs, d, body)
		at := 6
		if strings.Contains(body, "$0") {
			at = 3
		}
		expectText(t, d, "abcdef")
		expectSel(t, d, at, at)
		if d.snippet != nil {
			t.Fatal("snippet with no positive stops started a session")
		}
	}
}

func TestSnippetComposition(t *testing.T) {
	hs, d := editHarness(t, "a.txt", "")
	insertTestSnippet(hs, d, "${1:name} / $1 / ${2:尾}$0")
	stops := slices.Clone(d.snippet.stops)
	hs.tt.Compose("ni", 2)
	hs.settle()
	hs.tt.Compose("nihao", 5)
	hs.settle()
	before := d.buf.String()
	for _, key := range []ui.Key{ui.KeyTab, ui.KeyEnter, ui.KeyEscape} {
		hs.tt.Key(0, key)
		hs.settle()
		expectText(t, d, before)
	}
	hs.key(ui.Shift, ui.KeyTab)
	if !d.composing || d.snippet == nil || !slices.Equal(stops, d.snippet.stops) {
		t.Fatal("composition changed session ranges")
	}
	if !strings.Contains(d.buf.String(), " / name /") {
		t.Fatal("composition edited a mirror before commit")
	}
	hs.tt.Type("你好😀")
	hs.settle()
	expectText(t, d, "你好😀 / 你好😀 / 尾")
	expectSnippetRanges(t, d)
	hs.key(0, ui.KeyTab)
	expectSnippet(t, d, 2, "尾")
	hs.key(ui.Cmd, ui.KeyZ)
	expectText(t, d, "name / name / 尾")
	hs.key(ui.Cmd|ui.Shift, ui.KeyZ)
	expectText(t, d, "你好😀 / 你好😀 / 尾")
	if d.snippet != nil {
		t.Fatal("redo restored composition session")
	}
}

func TestSnippetSessionEnds(t *testing.T) {
	for _, action := range []string{"escape", "move", "document", "multi", "external", "untracked", "undo"} {
		t.Run(action, func(t *testing.T) {
			hs, d := editHarness(t, "a.txt", "outside ")
			hs.place(d, 8, 8)
			insertTestSnippet(hs, d, "${1:name} $1 ${2:tail}$0")
			switch action {
			case "escape":
				hs.key(0, ui.KeyEscape)
			case "move":
				hs.place(d, 0, 0)
			case "document":
				hs.a.newFile()
				hs.settle()
			case "multi":
				hs.key(ui.Ctrl|multiKey, ui.KeyG)
				if len(d.cursors) != 1 {
					t.Fatal("Add Next Occurrence did not add a cursor")
				}
			case "external":
				hs.a.queueEdit(d, func(d *editor) { d.edit([2]int{}, textEdit{0, 0, "x"}, textEdit{d.buf.Len(), d.buf.Len(), "y"}) })
				hs.settle()
			case "untracked":
				d.buf.Replace(0, 0, "外")
				hs.settle()
			case "undo":
				hs.key(ui.Cmd, ui.KeyZ)
			}
			if d.snippet != nil {
				t.Fatalf("%s kept session %+v", action, d.snippet)
			}
		})
	}
}

func TestSnippetVim(t *testing.T) {
	hs, d := vimHarness(t, "a.txt", "")
	hs.vim("i")
	insertTestSnippet(hs, d, "${1:name} $1 ${2:tail}$0")
	expectSnippet(t, d, 1, "name")
	hs.insert("中😀")
	expectText(t, d, "中😀 中😀 tail")
	hs.key(0, ui.KeyTab)
	expectSnippet(t, d, 2, "tail")
	hs.key(0, ui.KeyEscape)
	if d.snippet != nil || d.vim.mode != vimInsert {
		t.Fatal("first Escape must end only the session")
	}
	hs.key(0, ui.KeyEscape)
	if d.vim.mode != vimNormal {
		t.Fatal("second Escape did not leave insert mode")
	}
	hs.vim("u")
	expectText(t, d, "")
	insertTestSnippet(hs, d, "${1:plain} $1")
	if d.snippet != nil {
		t.Fatal("normal mode retained a session")
	}
}

func TestSnippetSyntaxBoundary(t *testing.T) {
	for _, body := range []string{"${1:outer ${2:inner}}$0", "${1:${2:}}$0", "${1|one,two|} $1$0", `\$literal ${TM_FILENAME_BASE} ${3:x}`} {
		hs, d := editHarness(t, "sample.txt", "")
		insertTestSnippet(hs, d, body)
		switch {
		case strings.Contains(body, "outer"):
			expectText(t, d, "outer inner")
			if d.snippet != nil {
				t.Fatal("nested ranges started a session")
			}
		case body == "${1:${2:}}$0":
			expectText(t, d, "")
			if d.snippet != nil {
				t.Fatal("empty nested ranges started a session")
			}
		case strings.Contains(body, "one"):
			expectText(t, d, "one one")
			expectSnippet(t, d, 1, "one")
		default:
			expectText(t, d, "$literal sample x")
			expectSnippet(t, d, 3, "x")
		}
	}
}

func TestSnippetParserRanges(t *testing.T) {
	text, stops := snippetText("$3 ${1:😀中} $1 ${3:尾}$0", nil)
	if text != "尾 😀中 😀中 尾" {
		t.Fatalf("expanded %q", text)
	}
	for _, st := range stops {
		if !utf8.ValidString(text[st.from:st.to]) {
			t.Fatalf("split a rune: %+v", st)
		}
	}
}

func TestSnippetEditAtMirror(t *testing.T) {
	hs, d := editHarness(t, "a.txt", "")
	insertTestSnippet(hs, d, "$1 / ${1:name} / ${2:tail}$0")
	hs.place(d, 7, 11)
	hs.insert("长😀名字")
	hs.settle()
	expectText(t, d, "长😀名字 / 长😀名字 / tail")
	expectSel(t, d, 11, 11)
	expectSnippetRanges(t, d)
	hs.key(0, ui.KeyTab)
	expectSnippet(t, d, 2, "tail")
}

func TestSnippetAutoPairsAndNewline(t *testing.T) {
	hs, d := editHarness(t, "a.go", "")
	insertTestSnippet(hs, d, "f(${1:}, $1, ${2:x})$0")
	hs.insert("(")
	hs.settle()
	expectText(t, d, "f((), (), x)")
	expectSel(t, d, 3, 3)
	expectSnippetRanges(t, d)
	hs.insert(")")
	hs.settle()
	expectText(t, d, "f((), (), x)")
	expectSel(t, d, 4, 4)
	expectSnippetRanges(t, d)
	hs.key(0, ui.KeyTab)
	expectSnippet(t, d, 2, "x")
	hs.insert("line")
	hs.key(0, ui.KeyEnter)
	expectText(t, d, "f((), (), line\n)")
	expectSnippetRanges(t, d)
	hs.key(ui.Cmd, ui.KeyZ)
	expectText(t, d, "f((), (), line)")
}

func TestSnippetCompositionCancel(t *testing.T) {
	hs, d := editHarness(t, "a.txt", "")
	insertTestSnippet(hs, d, "${1:name} / $1 / ${2:尾}$0")
	hs.tt.Compose("ni", 2)
	hs.settle()
	hs.tt.Compose("", 0)
	hs.settle()
	expectText(t, d, " /  / 尾")
	expectSnippetRanges(t, d)
	hs.key(ui.Cmd, ui.KeyZ)
	expectText(t, d, "name / name / 尾")
}

func TestSnippetInsertCommand(t *testing.T) {
	hs, d := editHarness(t, "a.txt", "")
	withPlugins(hs, map[string]map[string]string{"snippets": {
		"plugin.json":   `{"name":"snippets","contributes":{"snippets":[{"language":"*","path":"snippets.json"}]}}`,
		"snippets.json": `{"Call":{"prefix":"call","body":"Call(${3:name}, $3, ${9:value})$0"}}`,
	}})
	hs.a.run("sel.insertSnippet")
	hs.settle()
	if !hs.a.pluginPick.open {
		t.Fatal("Insert Snippet did not open the picker")
	}
	hs.key(0, ui.KeyEnter)
	expectText(t, d, "Call(name, name, value)")
	expectSnippet(t, d, 3, "name")
	hs.insert("中文😀")
	hs.settle()
	expectText(t, d, "Call(中文😀, 中文😀, value)")
	hs.key(0, ui.KeyTab)
	expectSnippet(t, d, 9, "value")
}

func TestSnippetPasteAndCrossingBoundary(t *testing.T) {
	hs, d := editHarness(t, "a.txt", "")
	insertTestSnippet(hs, d, "Call(${1:name}, $1, ${2:tail})$0")
	hs.tt.SetClipboard("一😀\n二")
	hs.command("paste")
	expectText(t, d, "Call(一😀\n二, 一😀\n二, tail)")
	expectSnippetRanges(t, d)
	hs.key(0, ui.KeyTab)
	expectSnippet(t, d, 2, "tail")
	// Enter trims the preceding separator's space outside this placeholder.
	hs.key(0, ui.KeyEnter)
	expectText(t, d, "Call(一😀\n二, 一😀\n二,\n)")
	if d.snippet != nil {
		t.Fatal("an edit crossing the boundary retained the session")
	}
	hs.key(ui.Cmd, ui.KeyZ)
	expectText(t, d, "Call(一😀\n二, 一😀\n二, tail)")
}

func TestSnippetCompositionDocumentSwitch(t *testing.T) {
	hs, d := editHarness(t, "a.txt", "")
	insertTestSnippet(hs, d, "${1:name} $1 ${2:tail}$0")
	hs.tt.Compose("ni", 2)
	hs.settle()
	if !d.held {
		t.Fatal("composition was not held")
	}
	hs.a.newFile()
	hs.settle()
	if d.snippet != nil || d.held {
		t.Fatal("document switch retained session input")
	}
}

func TestSnippetEscapesAndEarlyFinal(t *testing.T) {
	hs, d := editHarness(t, "a.txt", "")
	insertTestSnippet(hs, d, `${2:b} $0 ${1:a\}} $1 \$0 ${10:z} ${3:c}`)
	expectText(t, d, `b  a} a} $0 z c`)
	expectSnippet(t, d, 1, "a}")
	for _, want := range []struct {
		number int
		text   string
	}{{2, "b"}, {3, "c"}, {10, "z"}} {
		hs.key(0, ui.KeyTab)
		expectSnippet(t, d, want.number, want.text)
	}
	hs.key(0, ui.KeyTab)
	expectSel(t, d, 2, 2)
	if d.snippet != nil {
		t.Fatal("$0 kept the session")
	}
}

func TestSnippetEditFromOtherView(t *testing.T) {
	hs, d := editHarness(t, "a.txt", "")
	insertTestSnippet(hs, d, "${1:name} $1$0")
	hs.a.splitRight()
	hs.settle()
	other := hs.a.activeEditor()
	if other == d || d.snippet != nil {
		t.Fatal("switching to the split kept the first view's session")
	}
	insertTestSnippet(hs, other, "${1:p} $1$0")
	expectSnippet(t, other, 1, "p")
	hs.a.queueEdit(d, func(d *editor) { d.edit([2]int{0, 0}, textEdit{0, 0, "z"}) })
	hs.settle()
	if other.snippet != nil {
		t.Fatalf("an edit in another view kept session %+v", other.snippet)
	}
}
