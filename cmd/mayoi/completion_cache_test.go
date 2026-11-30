package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mayoi/internal/lsp"
)

func completionRequests(t *testing.T, hs *harness) []json.RawMessage {
	t.Helper()
	d := hs.a.activeEditor()
	raw, err := hs.a.lspRunningFor(d.document).live().Call(context.Background(), "test/snapshot", nil)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot struct{ CompletionRequests []json.RawMessage }
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	return snapshot.CompletionRequests
}

func TestCompletionDebouncesInput(t *testing.T) {
	hs, _ := completionHarness(t, "", `{"isIncomplete":false,"items":[{"label":"http"}]}`)
	hs.tt.Type("h")
	hs.tt.Type("t")
	hs.tt.Type("t")
	if n := len(completionRequests(t, hs)); n != 0 {
		t.Fatalf("requested %d completions before the pause", n)
	}
	hs.tt.Advance(completionDelay - time.Nanosecond)
	hs.tt.Frame()
	if n := len(completionRequests(t, hs)); n != 0 {
		t.Fatalf("requested %d completions before the deadline", n)
	}
	hs.tt.Advance(time.Nanosecond)
	hs.tt.Frame()
	hs.until("the completed burst", func() bool { return len(hs.a.completion.items) == 1 })
	if n := len(completionRequests(t, hs)); n != 1 {
		t.Fatalf("burst sent %d requests", n)
	}
	checkCompletionRequest(t, hs, 1, 3)
}

func TestCompletionCancelsDelayedRequest(t *testing.T) {
	for _, cancel := range []string{"escape", "move", "picker"} {
		t.Run(cancel, func(t *testing.T) {
			hs, _ := completionHarness(t, "", `{"isIncomplete":false,"items":[{"label":"http"}]}`)
			hs.tt.Type("htt")
			switch cancel {
			case "escape":
				hs.tt.Key(0, ui.KeyEscape)
			case "move":
				hs.tt.Key(0, ui.KeyLeft)
			case "picker":
				hs.a.openQuick("")
				hs.tt.Frame()
			}
			hs.settle()
			if n := len(completionRequests(t, hs)); n != 0 {
				t.Fatalf("dismissed request reached the server %d times", n)
			}
			if hs.a.completion.ed != nil {
				t.Fatal("delayed completion reopened after dismissal")
			}
		})
	}
}

func TestCompletionReusesCompleteList(t *testing.T) {
	hs, d := completionHarness(t, "http", `{"isIncomplete":false,"items":[
		{"label":"Fetch URL","filterText":"Get","sortText":"0","insertTextFormat":2,"textEdit":{"range":{"start":{"line":0,"character":5},"end":{"line":0,"character":5}},"newText":"Get(${1:})"}},
		{"label":"GetHeader","sortText":"1"}, {"label":"Glob","sortText":"2"}]}`)
	hs.insert(".")
	hs.until("initial completions", func() bool { return len(hs.a.completion.items) == 3 })
	hs.insert("G")
	hs.insert("e")
	hs.settle()
	if len(hs.a.completion.items) != 2 {
		t.Fatalf("filtered %+v", hs.a.completion.items)
	}
	if n := len(completionRequests(t, hs)); n != 1 {
		t.Fatalf("complete list caused %d requests", n)
	}
	hs.key(0, ui.KeyBackspace)
	if len(hs.a.completion.items) != 3 {
		t.Fatal("backspace did not restore cached candidates")
	}
	hs.insert("e")
	hs.settle()
	if n := len(completionRequests(t, hs)); n != 1 {
		t.Fatalf("cache narrowing/expansion sent %d requests", n)
	}
	if item := hs.a.completion.items[hs.a.completion.sel]; item.Label != "Fetch URL" {
		t.Fatalf("selected %+v", item)
	}
	hs.key(0, ui.KeyTab)
	if got := d.buf.String(); got != "http.Get()" {
		t.Fatalf("cached edit left typed characters: %q", got)
	}
	if d.sel != [2]int{9, 9} {
		t.Fatalf("cached snippet caret %v", d.sel)
	}
	hs.key(ui.Cmd, ui.KeyZ)
	if d.buf.String() != "http.Ge" {
		t.Fatalf("undo %q", d.buf.String())
	}
}

func TestCompletionShorterPrefixRequestsAgain(t *testing.T) {
	hs, d := completionHarness(t, "ht", `{"isIncomplete":false,"items":[{"label":"http"}]}`)
	hs.insert("t")
	hs.until("htt completions", func() bool { return len(hs.a.completion.items) == 1 })
	hs.key(0, ui.KeyBackspace)
	hs.settle()
	if n := len(completionRequests(t, hs)); n != 2 {
		t.Fatalf("shorter prefix sent %d requests", n)
	}
	checkCompletionRequest(t, hs, 1, 2)
	hs.key(0, ui.KeyEnter)
	if d.buf.String() != "http" {
		t.Fatalf("shorter prefix completion %q", d.buf.String())
	}
}

func TestCompletionCachedImport(t *testing.T) {
	hs, d := completionHarness(t, "package main\n\nfunc main() {\n\tht\n}\n", `{"isIncomplete":false,"items":[{"label":"http",
		"textEdit":{"range":{"start":{"line":3,"character":1},"end":{"line":3,"character":4}},"newText":"http"},
		"additionalTextEdits":[{"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":0}},"newText":"\nimport \"net/http\"\n"}]}]}`)
	hs.insert("t")
	hs.until("package completion", func() bool { return len(hs.a.completion.items) == 1 })
	hs.insert("p")
	hs.settle()
	if n := len(completionRequests(t, hs)); n != 1 {
		t.Fatalf("cached package sent %d requests", n)
	}
	before := d.buf.String()
	hs.key(0, ui.KeyTab)
	want := "package main\n\nimport \"net/http\"\n\nfunc main() {\n\thttp\n}\n"
	if d.buf.String() != want {
		t.Fatalf("cached package import: %q", d.buf.String())
	}
	at := len([]rune(want)) - len([]rune("\n}\n"))
	if d.sel != [2]int{at, at} {
		t.Fatalf("cached import caret %v, want %d", d.sel, at)
	}
	hs.key(ui.Cmd, ui.KeyZ)
	if d.buf.String() != before {
		t.Fatalf("cached import undo: %q", d.buf.String())
	}
}

func TestCompletionAcceptsWhileRefreshing(t *testing.T) {
	hs, d := completionHarness(t, "la", `{"isIncomplete":true,"items":[{"label":"later","textEdit":{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":3}},"newText":"later"}}]}`)
	hs.insert("t")
	hs.until("initial partial list", func() bool { return len(hs.a.completion.items) == 1 })
	hs.insert("e")
	holdLate(hs)
	if len(hs.a.completion.items) != 1 || !hs.tt.HasText("later") {
		t.Fatal("refresh cleared the visible list")
	}
	if n := len(completionRequests(t, hs)); n != 2 {
		t.Fatalf("incomplete list sent %d requests", n)
	}
	checkCompletionRequest(t, hs, 3, 4)
	hs.key(0, ui.KeyTab)
	if d.buf.String() != "later" {
		t.Fatalf("pending cached edit: %q", d.buf.String())
	}
	releaseLate(hs)
	if hs.a.completion.ed != nil {
		t.Fatal("late refresh reopened accepted suggestions")
	}
}

func TestCompletionPreservesSelectionOnRefresh(t *testing.T) {
	hs, d := completionHarness(t, "la", `{"isIncomplete":true,"items":[{"label":"later","sortText":"0"},{"label":"latest","sortText":"1"}]}`)
	hs.insert("t")
	hs.until("the initial list", func() bool { return len(hs.a.completion.items) == 2 })
	hs.key(0, ui.KeyDown)
	client := hs.a.lspRunningFor(d.document).live()
	_, err := client.Call(context.Background(), "test/setCompletions", json.RawMessage(`{"isIncomplete":false,"items":[{"label":"latest","sortText":"0"},{"label":"later","sortText":"1"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	hs.insert("e")
	holdLate(hs)
	if s := &hs.a.completion; s.items[s.sel].Label != "latest" {
		t.Fatal("local filtering changed the selection")
	}
	releaseLate(hs)
	if s := &hs.a.completion; s.items[s.sel].Label != "latest" {
		t.Fatal("new server ranking changed the selection")
	}
	hs.key(0, ui.KeyEnter)
	if d.buf.String() != "latest" {
		t.Fatalf("accepted %q", d.buf.String())
	}
}

func TestCompletionRebasesCachedRanges(t *testing.T) {
	buffer := ui.NewTextBuffer("// 😀\nhttp. suffix")
	old := buffer.Snapshot()
	from := 10
	buffer.Replace(from, from, "Ge")
	item := lsp.CompletionItem{
		TextEdit: &lsp.TextEdit{Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 5}, End: lsp.Position{Line: 1, Character: 5}}, NewText: "Get()"},
		AdditionalTextEdits: []lsp.TextEdit{
			{Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 6}, End: lsp.Position{Line: 1, Character: 12}}, NewText: "other"},
			{Range: lsp.Range{}, NewText: "import"},
		},
	}
	rebased, ok := rebaseCompletion(item, old, buffer.Snapshot(), from, from, from+2)
	if !ok || rebased.TextEdit.Range.End.Character != 7 || rebased.AdditionalTextEdits[0].Range.Start.Character != 8 {
		t.Fatalf("rebased %+v, %v", rebased, ok)
	}
	if item.TextEdit.Range.End.Character != 5 || item.AdditionalTextEdits[0].Range.Start.Character != 6 {
		t.Fatal("rebasing mutated the cached response")
	}
	if rebased.AdditionalTextEdits[1].Range != item.AdditionalTextEdits[1].Range {
		t.Fatal("import edit before typing moved")
	}
}

func TestCompletionRebasesSuffixInsertion(t *testing.T) {
	for _, word := range []string{"http", "ht"} {
		t.Run(word, func(t *testing.T) {
			buffer := ui.NewTextBuffer("htt")
			old := buffer.Snapshot()
			buffer.Replace(0, 3, word)
			item := lsp.CompletionItem{TextEdit: &lsp.TextEdit{Range: lsp.Range{Start: lsp.Position{Character: 3}, End: lsp.Position{Character: 3}}, NewText: "p"}}
			rebased, ok := rebaseCompletion(item, old, buffer.Snapshot(), 0, 3, len(word))
			if !ok || rebased.TextEdit.NewText != "http" || rebased.TextEdit.Range.Start.Character != 0 || rebased.TextEdit.Range.End.Character != len(word) {
				t.Fatalf("rebased %+v, %v", rebased, ok)
			}
		})
	}
}
