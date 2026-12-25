package main

import (
	"context"
	"encoding/json"
	"github.com/egoist/mygo/ui"
	"mayoi/internal/lsp"
	"mayoi/locales"
	"os"
	"strings"
	"testing"
	"time"
)

func completionHarness(t *testing.T, text, response string) (*harness, *editor) {
	t.Helper()
	t.Setenv("MAYOI_FAKE_LSP", "1")
	hs := newHarness(t, false)
	hs.a.settings.Prefs.LanguageServers = map[string]json.RawMessage{
		"fake.server": json.RawMessage(`{"initializationOptions":{"completion":` + response + `}}`),
	}
	manifest, _ := json.Marshal(map[string]any{"name": "fake", "contributes": map[string]any{
		"languages":       []any{map[string]any{"id": "fake", "extensions": []string{".fake"}}},
		"languageServers": []any{map[string]any{"id": "fake.server", "languages": []string{"fake"}, "command": os.Args[0], "args": []string{"-test.run=^$"}}},
	}})
	withPlugins(hs, map[string]map[string]string{"fake": {"plugin.json": string(manifest)}})
	t.Cleanup(stopServers)
	path := hs.path("completion.fake")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	hs.a.openFile(path, true)
	serverUp(hs)
	d := hs.a.activeEditor()
	at := strings.Index(text, "\n}")
	if at < 0 {
		at = len([]rune(text))
	}
	hs.place(d, at, at)
	return hs, d
}

func TestCompletionTyping(t *testing.T) {
	hs, d := completionHarness(t, "http", `{"isIncomplete":true,"items":[
		{"label":"MethodGet","kind":21,"detail":"string","sortText":"3"},
		{"label":"Client","kind":22,"detail":"struct{…}","sortText":"0"},
		{"label":"Get","kind":3,"detail":"func(url string)","insertText":"Get(${1:})","insertTextFormat":2,"sortText":"2"},
		{"label":"DefaultClient","kind":6,"detail":"*http.Client","sortText":"1"}]}`)
	hs.insert(".")
	hs.until("the member suggestions", func() bool { return len(hs.a.completion.items) == 4 })
	for _, label := range []string{"Client", "DefaultClient", "Get", "MethodGet"} {
		if !hs.tt.HasText(label) {
			t.Errorf("missing %s in %q", label, hs.tt.Texts())
		}
	}
	if hs.a.pluginPick.open {
		t.Fatal("completion took the picker input")
	}
	hs.shot("completion-members")
	hs.key(0, ui.KeyDown)
	hs.key(0, ui.KeyDown)
	hs.key(0, ui.KeyTab)
	if got := d.buf.String(); got != "http.Get()" {
		t.Fatalf("completed %q", got)
	}
	if d.sel != [2]int{9, 9} {
		t.Fatalf("snippet caret %v", d.sel)
	}
	hs.key(ui.Cmd, ui.KeyZ)
	if got := d.buf.String(); got != "http." {
		t.Fatalf("undo %q", got)
	}
}

// A row clicked above others closes the box while the list still builds them.
func TestCompletionClickEarlierRow(t *testing.T) {
	hs, d := completionHarness(t, "http", `{"isIncomplete":true,"items":[
		{"label":"MethodGet","kind":21,"detail":"string","sortText":"3"},
		{"label":"Client","kind":22,"detail":"struct{…}","sortText":"0"},
		{"label":"Get","kind":3,"detail":"func(url string)","sortText":"2"},
		{"label":"DefaultClient","kind":6,"detail":"*http.Client","sortText":"1"}]}`)
	hs.insert(".")
	hs.until("the member suggestions", func() bool { return len(hs.a.completion.items) == 4 })
	if err := hs.tt.Click("Client"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if got := d.buf.String(); got != "http.Client" {
		t.Fatalf("completed %q", got)
	}
	if len(hs.a.completion.items) != 0 {
		t.Fatalf("still showing %d completions", len(hs.a.completion.items))
	}
}

func TestCompletionContinuesTyping(t *testing.T) {
	hs, d := completionHarness(t, "http", `{"isIncomplete":true,"items":[{"label":"Get"}]}`)
	hs.insert(".")
	hs.until("the dot completion", func() bool { return len(hs.a.completion.items) == 1 })
	checkCompletionRequest(t, hs, 2, 5)
	hs.insert("G")
	hs.until("the continued completion", func() bool { return hs.a.completion.caret == 6 && len(hs.a.completion.items) == 1 })
	if d.buf.String() != "http.G" {
		t.Fatalf("typing lost the editor: %q", d.buf.String())
	}
	checkCompletionRequest(t, hs, 3, 6)
	hs.key(0, ui.KeyBackspace)
	hs.until("the backspace completion", func() bool { return hs.a.completion.caret == 5 && len(hs.a.completion.items) == 1 })
	checkCompletionRequest(t, hs, 2, 5)
	hs.key(0, ui.KeyEscape)
	hs.settle()
	if hs.a.completion.ed != nil {
		t.Fatal("Escape left the completion open")
	}
	hs.insert("G")
	hs.until("suggestions after more typing", func() bool { return len(hs.a.completion.items) == 1 })
	hs.key(0, ui.KeyLeft)
	if hs.a.completion.ed != nil {
		t.Fatal("moving the caret left suggestions open")
	}
}

func TestCompletionManualReopensSuggestions(t *testing.T) {
	hs, d := completionHarness(t, "http", `{"isIncomplete":false,"items":[{"label":"Get","insertText":"Get()"}]}`)
	hs.insert(".")
	hs.until("automatic suggestions", func() bool { return len(hs.a.completion.items) == 1 })
	hs.key(0, ui.KeyEscape)
	if hs.a.completion.ed != nil {
		t.Fatal("Escape left suggestions open")
	}
	hs.key(ui.Ctrl, ui.KeySpace)
	hs.until("manually reopened suggestions", func() bool { return len(hs.a.completion.items) == 1 })
	if hs.a.pluginPick.open || d.buf.String() != "http." {
		t.Fatal("manual completion opened another picker or changed the text")
	}
	checkCompletionRequest(t, hs, 1, 5)
	hs.key(0, ui.KeyEscape)
	hs.key(0, ui.KeyLeft)
	hs.key(0, ui.KeyRight)
	if hs.a.completion.ed != nil {
		t.Fatal("moving into existing code opened suggestions")
	}
	hs.a.run("sel.complete")
	hs.until("menu command suggestions", func() bool { return len(hs.a.completion.items) == 1 })
	if hs.a.pluginPick.open {
		t.Fatal("Complete Word used the old picker")
	}
	hs.key(0, ui.KeyEnter)
	if d.buf.String() != "http.Get()" {
		t.Fatalf("manual completion: %q", d.buf.String())
	}
}

func TestCompletionReportsInvalidEdits(t *testing.T) {
	hs, d := completionHarness(t, "http", `{"items":[{"label":"Get","additionalTextEdits":[{
		"range":{"start":{"line":4,"character":0},"end":{"line":4,"character":0}},"newText":"import"}]}]}`)
	hs.insert(".")
	hs.until("invalid completion", func() bool { return len(hs.a.completion.items) == 1 })
	fails := hs.a.fails
	hs.key(0, ui.KeyTab)
	if d.buf.String() != "http." {
		t.Fatalf("invalid completion changed text: %q", d.buf.String())
	}
	if hs.a.fails != fails+1 || !hs.tt.HasText(locales.SaveActionInvalidEdits()) {
		t.Fatal("completion edit failure was not shown")
	}
}

// checkCompletionRequest waits for the last completion request the server
// read to be the one kind, at the character: a typed change asks for it a
// moment after the key, as the pause between completions says.
func checkCompletionRequest(t *testing.T, hs *harness, kind, character int) {
	t.Helper()
	d := hs.a.activeEditor()
	var snapshot struct {
		Completion struct {
			Context  lsp.CompletionContext
			Position lsp.Position
		}
	}
	deadline := time.Now().Add(settleTimeout)
	for {
		raw, err := hs.a.lspRunningFor(d.document).live().Call(context.Background(), "test/snapshot", nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &snapshot); err != nil {
			t.Fatal(err)
		}
		if snapshot.Completion.Context.TriggerKind == kind && snapshot.Completion.Position.Character == character {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("completion request %+v, want kind %d at %d", snapshot.Completion, kind, character)
		}
		hs.settle()
	}
}

func TestCompletionLateResponse(t *testing.T) {
	for _, action := range []string{"move", "type", "picker", "restart"} {
		t.Run(action, func(t *testing.T) {
			hs := withFakeServer(t)
			d := openLate(hs)
			hs.place(d, len(lateText), len(lateText))
			hs.insert("late")
			holdLate(hs)
			switch action {
			case "move":
				hs.key(0, ui.KeyLeft)
			case "type":
				hs.insert("x")
				hs.until("newer suggestions", func() bool { return len(hs.a.completion.items) > 0 })
			case "picker":
				hs.a.openQuick("")
				hs.settle()
			case "restart":
				hs.a.restartServer(serverKey(hs.a.root, "fake.server"))
				hs.held--
				serverUp(hs)
				hs.settle()
				if hs.a.completion.ed != nil {
					t.Fatal("restarted server left suggestions open")
				}
				return
			}
			releaseLate(hs)
			if action == "type" {
				if len(hs.a.completion.items) != 1 || hs.a.completion.caret != len(lateText)+5 {
					t.Fatal("old response replaced the newer suggestions")
				}
			} else if hs.a.completion.ed != nil {
				t.Fatal("old response opened suggestions")
			}
		})
	}
}

// A complete list narrows as the word goes on without asking the server
// again, and the item accepted from it, automatically or by Complete Word,
// brings its import in the same step of undo, its edit ending at the caret.
func TestCompletionNarrowsAndImports(t *testing.T) {
	hs, d := completionHarness(t, "x\nhttp", `{"isIncomplete":false,"items":[
		{"label":"Get","insertTextFormat":2,
			"textEdit":{"range":{"start":{"line":1,"character":5},"end":{"line":1,"character":5}},"newText":"Get(${1:url})"},
			"additionalTextEdits":[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},"newText":"import http\n"}]},
		{"label":"Post"}]}`)
	hs.insert(".")
	hs.until("the suggestions", func() bool { return len(hs.a.completion.items) == 2 })
	hs.insert("G")
	if s := hs.a.completion; s.cancel != nil || len(s.items) != 1 || s.items[0].Label != "Get" {
		t.Fatalf("typing on asked again or did not narrow: %d items, asking %v", len(s.items), s.cancel != nil)
	}
	checkCompletionRequest(t, hs, 2, 5)
	hs.key(0, ui.KeyTab)
	if got := d.buf.String(); got != "import http\nx\nhttp.Get(url)" {
		t.Fatalf("completed %q", got)
	}
	if got := d.buf.Snapshot().Slice(d.sel[0], d.sel[1]); got != "url" {
		t.Fatalf("selected %q", got)
	}
	hs.key(ui.Cmd, ui.KeyZ)
	if got := d.buf.String(); got != "x\nhttp.G" {
		t.Fatalf("undo %q", got)
	}
	hs.key(0, ui.KeyBackspace)
	hs.until("the suggestions again", func() bool { return len(hs.a.completion.items) == 2 })
	hs.key(0, ui.KeyEscape)
	hs.key(ui.Ctrl, ui.KeySpace)
	hs.until("Complete Word", func() bool { return len(hs.a.completion.items) == 2 })
	checkCompletionRequest(t, hs, 1, 5)
	hs.key(0, ui.KeyEnter)
	if got := d.buf.String(); got != "import http\nx\nhttp.Get(url)" {
		t.Fatalf("Complete Word completed %q", got)
	}
	hs.key(ui.Cmd, ui.KeyZ)
	if got := d.buf.String(); got != "x\nhttp." {
		t.Fatalf("undo %q", got)
	}
}
