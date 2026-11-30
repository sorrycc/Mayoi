package main

import (
	"github.com/egoist/mygo/ui"
	"mayoi/internal/lsp"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCompletionAdditionalEdits(t *testing.T) {
	before := "package main\n\nfunc main() {\n\thtt\n}\n"
	hs, d := editHarness(t, "a.go", before)
	at := strings.LastIndex(before, "htt") + 3
	hs.place(d, at, at)
	hs.a.queueEdit(d, func(d *editor) {
		applyCompletion(d, lsp.CompletionItem{
			Label: "http", InsertTextFormat: 2,
			TextEdit:            &lsp.TextEdit{Range: lsp.Range{Start: lsp.Position{Line: 3, Character: 1}, End: lsp.Position{Line: 3, Character: 4}}, NewText: "http"},
			AdditionalTextEdits: []lsp.TextEdit{{Range: lsp.Range{Start: lsp.Position{Line: 1}, End: lsp.Position{Line: 1}}, NewText: "\nimport \"net/http\"\n"}},
		})
	})
	hs.settle()
	want := "package main\n\nimport \"net/http\"\n\nfunc main() {\n\thttp\n}\n"
	if got := d.buf.String(); got != want {
		t.Fatalf("completed %q, want %q", got, want)
	}
	at = strings.LastIndex(want, "http") + 4
	if d.sel != [2]int{at, at} {
		t.Fatalf("caret %v, want %d", d.sel, at)
	}
	hs.key(ui.Cmd, ui.KeyZ)
	if d.buf.String() != before {
		t.Fatalf("undo %q", d.buf.String())
	}
}

func TestCompletionRejectsInvalidEdits(t *testing.T) {
	for name, edits := range map[string][]lsp.TextEdit{
		"out of bounds":  {{Range: lsp.Range{Start: lsp.Position{Line: 4}, End: lsp.Position{Line: 4}}, NewText: "import"}},
		"overlapping":    {{Range: lsp.Range{Start: lsp.Position{Character: 2}, End: lsp.Position{Character: 6}}, NewText: "import"}},
		"same insertion": {{Range: lsp.Range{Start: lsp.Position{Character: 5}, End: lsp.Position{Character: 5}}, NewText: "import"}},
	} {
		t.Run(name, func(t *testing.T) {
			hs, d := editHarness(t, "a.go", "http.G")
			hs.place(d, 6, 6)
			var err error
			hs.a.queueEdit(d, func(d *editor) {
				err = applyCompletion(d, lsp.CompletionItem{InsertText: "Get", AdditionalTextEdits: edits})
			})
			hs.settle()
			if err == nil {
				t.Fatal("invalid edits were not reported")
			}
			if d.buf.String() != "http.G" {
				t.Fatalf("invalid edits changed text to %q", d.buf.String())
			}
		})
	}
}

func TestCompletionUnicodeImport(t *testing.T) {
	before := "// 😀中文\nhttp."
	hs, d := editHarness(t, "a.go", before)
	at := utf8.RuneCountInString(before)
	hs.place(d, at, at)
	prefix := "// import 😀中文\n"
	hs.a.queueEdit(d, func(d *editor) {
		applyCompletion(d, lsp.CompletionItem{InsertText: "Get(${1:})", InsertTextFormat: 2,
			TextEdit:            &lsp.TextEdit{Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 5}, End: lsp.Position{Line: 1, Character: 5}}, NewText: "Get(${1:})"},
			AdditionalTextEdits: []lsp.TextEdit{{Range: lsp.Range{}, NewText: prefix}},
		})
	})
	hs.settle()
	want := prefix + before + "Get()"
	if d.buf.String() != want {
		t.Fatalf("completed %q", d.buf.String())
	}
	at = utf8.RuneCountInString(want) - 1
	if d.sel != [2]int{at, at} {
		t.Fatalf("caret %v, want %d", d.sel, at)
	}
	hs.key(ui.Cmd, ui.KeyZ)
	if d.buf.String() != before {
		t.Fatalf("undo %q", d.buf.String())
	}
}

func TestCompletionEditsAroundCaret(t *testing.T) {
	for name, c := range map[string]struct {
		edits      []lsp.TextEdit
		want, pick string
	}{
		// An edit that ends where the completion starts shifts its placeholder.
		"before on its line": {[]lsp.TextEdit{{Range: lsp.Range{Start: lsp.Position{Line: 1}, End: lsp.Position{Line: 1, Character: 3}}, NewText: "é😀"}}, "x\né😀Get(url) // 中\n", "url"},
		// An edit after the completion leaves its placeholder where it is.
		"after it": {[]lsp.TextEdit{{Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 4}, End: lsp.Position{Line: 1, Character: 9}}, NewText: ""}}, "x\nab.Get(url)\n", "url"},
	} {
		t.Run(name, func(t *testing.T) {
			before := "x\nab.G // 中\n"
			hs, d := editHarness(t, "a.go", before)
			at := strings.Index(before, "G") + 1
			hs.place(d, at, at)
			hs.a.queueEdit(d, func(d *editor) {
				applyCompletion(d, lsp.CompletionItem{Label: "Get", InsertText: "Get(${1:url})", InsertTextFormat: 2, AdditionalTextEdits: c.edits})
			})
			hs.settle()
			if got := d.buf.String(); got != c.want {
				t.Fatalf("completed %q, want %q", got, c.want)
			}
			if got := d.buf.Snapshot().Slice(d.sel[0], d.sel[1]); got != c.pick {
				t.Fatalf("selected %q, want %q", got, c.pick)
			}
			hs.key(ui.Cmd, ui.KeyZ)
			if d.buf.String() != before {
				t.Fatalf("undo %q", d.buf.String())
			}
		})
	}
}
