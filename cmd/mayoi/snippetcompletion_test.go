package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSnippetCompletionImport(t *testing.T) {
	hs, d := completionHarness(t, "// 中文😀\nhttp", `{"items":[{"label":"Get","insertTextFormat":2,
 "textEdit":{"range":{"start":{"line":1,"character":5},"end":{"line":1,"character":5}},"newText":"Get(${3:中文😀}, $3, ${9:value})$0"},
 "additionalTextEdits":[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},"newText":"// import 😀中文\n"}]}]}`)
	var snapshot struct {
		Initialize struct {
			Capabilities struct {
				TextDocument struct {
					Completion struct{ CompletionItem struct{ SnippetSupport bool } }
				}
			}
		}
	}
	if err := json.Unmarshal(fakeCall(hs, "test/snapshot"), &snapshot); err != nil {
		t.Fatal(err)
	}
	if !snapshot.Initialize.Capabilities.TextDocument.Completion.CompletionItem.SnippetSupport {
		t.Fatal("client omitted snippetSupport")
	}
	hs.insert(".")
	hs.until("snippet completion", func() bool { return len(hs.a.completion.items) == 1 })
	raw, err := json.Marshal(hs.a.completion.items[0])
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("wire completion: %s", raw)
	hs.key(0, ui.KeyTab)
	want := "// import 😀中文\n// 中文😀\nhttp.Get(中文😀, 中文😀, value)"
	expectText(t, d, want)
	expectSnippet(t, d, 3, "中文😀")
	hs.insert("输入😀")
	hs.settle()
	expectText(t, d, "// import 😀中文\n// 中文😀\nhttp.Get(输入😀, 输入😀, value)")
	expectSnippetRanges(t, d)
	hs.key(0, ui.KeyTab)
	expectSnippet(t, d, 9, "value")
	hs.key(ui.Cmd, ui.KeyZ)
	expectText(t, d, want)
	hs.key(ui.Cmd, ui.KeyZ)
	expectText(t, d, "// 中文😀\nhttp.")
	if d.snippet != nil {
		t.Fatal("undo insertion kept session")
	}
	hs.key(ui.Cmd|ui.Shift, ui.KeyZ)
	expectText(t, d, want)
	if d.snippet != nil {
		t.Fatal("redo insertion resurrected session")
	}
}

func TestSnippetCompletionPriority(t *testing.T) {
	hs, d := completionHarness(t, "", `{"isIncomplete":false,"items":[{"label":"hello"}]}`)
	insertTestSnippet(hs, d, "Call(${1:name}, $1, ${2:tail})$0")
	hs.tt.Type("h")
	hs.tt.Advance(completionDelay - time.Nanosecond)
	hs.tt.Frame()
	if n := len(completionRequests(t, hs)); n != 0 {
		t.Fatalf("early request: %d", n)
	}
	hs.tt.Advance(time.Nanosecond)
	hs.tt.Frame()
	hs.until("completion inside placeholder", func() bool { return len(hs.a.completion.items) == 1 })
	expectText(t, d, "Call(h, h, tail)")
	hs.key(0, ui.KeyEscape)
	if d.snippet == nil || hs.a.completion.ed != nil {
		t.Fatal("Escape did not close only completion")
	}
	hs.key(ui.Ctrl, ui.KeySpace)
	hs.until("manual completion inside placeholder", func() bool { return len(hs.a.completion.items) == 1 })
	hs.key(0, ui.KeyTab)
	expectText(t, d, "Call(hello, hello, tail)")
	expectSnippetRanges(t, d)
	hs.key(0, ui.KeyTab)
	expectSnippet(t, d, 2, "tail")
	hs.insert("h")
	hs.until("completion at second placeholder", func() bool { return len(hs.a.completion.items) == 1 })
	hs.key(ui.Shift, ui.KeyTab)
	expectSnippet(t, d, 1, "hello")
	if hs.a.completion.ed != nil {
		t.Fatal("Shift+Tab left the old completion open")
	}
	hs.key(0, ui.KeyEscape)
	if d.snippet != nil {
		t.Fatal("Escape left session active")
	}
}
