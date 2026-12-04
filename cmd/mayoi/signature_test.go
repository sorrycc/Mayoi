package main

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"mayoi/internal/keymap"
	"mayoi/internal/lsp"
	"mayoi/locales"
)

func signatureHarness(t *testing.T, text, options string) (*harness, *editor) {
	t.Helper()
	hs := newHarness(t, false)
	signatureServer(hs, options)
	if err := os.WriteFile(hs.path("signature.fake"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	hs.a.openFile(hs.path("signature.fake"), true)
	serverUp(hs)
	d := hs.a.activeEditor()
	at := utf8.RuneCountInString(text)
	hs.place(d, at, at)
	return hs, d
}

func signatureServer(hs *harness, options string) {
	hs.t.Setenv("MAYOI_FAKE_LSP", "1")
	hs.a.settings.Prefs.LanguageServers = map[string]json.RawMessage{"fake.server": json.RawMessage(`{"initializationOptions":` + options + `}`)}
	manifest, _ := json.Marshal(map[string]any{"name": "fake", "contributes": map[string]any{
		"languages":       []any{map[string]any{"id": "fake", "extensions": []string{".fake"}}},
		"languageServers": []any{map[string]any{"id": "fake.server", "languages": []string{"fake", "go"}, "command": os.Args[0], "args": []string{"-test.run=^$"}}},
	}})
	withPlugins(hs, map[string]map[string]string{"fake": {"plugin.json": string(manifest)}})
	hs.t.Cleanup(stopServers)
}

const signatureOptions = `{"signatureHelpProvider":{"triggerCharacters":["(",","],"retriggerCharacters":[")"]},"completion":[{"label":"value"}]}`

func waitSignature(hs *harness, label string, parameter int) {
	hs.t.Helper()
	hs.until("signature "+label, func() bool {
		s := &hs.a.signature
		return s.cancel == nil && s.card != nil && len(s.help.Signatures) > 0 && strings.HasPrefix(s.help.Signatures[s.help.ActiveSignature].Label, label) && signatureParameter(s.help) == parameter
	})
}

type signatureLog struct {
	SignatureRequests []struct {
		Position lsp.Position
		Context  lsp.SignatureHelpContext
	}
	Cancellations []json.RawMessage
	Document      json.RawMessage
}

func signatureSnapshot(t *testing.T, hs *harness) signatureLog {
	t.Helper()
	c := hs.a.lspRunningFor(hs.a.activeEditor().document).live()
	raw, err := c.Call(context.Background(), "test/snapshot", nil)
	if err != nil {
		t.Fatal(err)
	}
	var log signatureLog
	if err = json.Unmarshal(raw, &log); err != nil {
		t.Fatal(err)
	}
	return log
}

func TestSignatureHelpTyping(t *testing.T) {
	hs, d := signatureHarness(t, "outer", signatureOptions)
	hs.insert("(")
	waitSignature(hs, "outer(", 0)
	if !hs.tt.HasText("The *first* argument.") || !hs.tt.HasText("Returns ") {
		t.Fatalf("documentation missing: %q", hs.tt.Texts())
	}
	hs.insert("1")
	waitSignature(hs, "outer(", 0)
	hs.insert(",")
	waitSignature(hs, "outer(", 1)
	log := signatureSnapshot(t, hs)
	first := log.SignatureRequests[0].Context
	if first.TriggerKind != 2 || first.TriggerCharacter != "(" || first.IsRetrigger || first.ActiveSignatureHelp != nil {
		t.Fatalf("initial context %+v", first)
	}
	if ordinary := log.SignatureRequests[1].Context; ordinary.TriggerKind != 3 || ordinary.TriggerCharacter != "" || !ordinary.IsRetrigger {
		t.Fatalf("content context %+v", ordinary)
	}
	last := log.SignatureRequests[len(log.SignatureRequests)-1]
	if last.Context.TriggerKind != 2 || last.Context.TriggerCharacter != "," || !last.Context.IsRetrigger || last.Context.ActiveSignatureHelp == nil {
		t.Fatalf("comma context %+v", last)
	}
	hs.insert("\ninner(")
	waitSignature(hs, "inner(", 0)
	hs.insert("2")
	waitSignature(hs, "inner(", 0)
	hs.insert(")")
	waitSignature(hs, "outer(", 1)
	retriggerLog := signatureSnapshot(t, hs)
	retrigger := retriggerLog.SignatureRequests[len(retriggerLog.SignatureRequests)-1].Context
	if retrigger.TriggerKind != 2 || retrigger.TriggerCharacter != ")" || !retrigger.IsRetrigger {
		t.Fatalf("nested close context %+v", retrigger)
	}
	hs.insert(",")
	waitSignature(hs, "outer(", 2)
	hs.key(0, ui.KeyLeft)
	waitSignature(hs, "outer(", 1)
	hs.place(d, 6, 6)
	waitSignature(hs, "outer(", 0)
	hs.place(d, 0, 0)
	hs.until("outside call closes signature", func() bool { return hs.a.signature.ed == nil })
	at := utf8.RuneCountInString(d.buf.String()[:strings.LastIndex(d.buf.String(), ",")+1])
	hs.place(d, at, at)
	hs.key(ui.Ctrl|ui.Shift, ui.KeySpace)
	waitSignature(hs, "outer(", 2)
	log = signatureSnapshot(t, hs)
	if log.SignatureRequests[len(log.SignatureRequests)-1].Context.TriggerKind != 1 {
		t.Fatal("manual trigger kind")
	}
	hs.insert(")")
	hs.until("closing outer call", func() bool { return hs.a.signature.ed == nil })
	if !strings.Contains(d.buf.String(), "inner(2)") {
		t.Fatalf("lost input: %q", d.buf.String())
	}
	t.Logf("input result %q selection %v; requests %+v", d.buf.String(), d.sel, log.SignatureRequests)
}

func TestSignatureHelpOverloads(t *testing.T) {
	hs, d := signatureHarness(t, "outer(1, ", signatureOptions)
	hs.a.run("go.signatureHelp")
	waitSignature(hs, "outer(", 1)
	hs.a.run("go.signatureNext")
	hs.settle()
	if hs.a.signature.help.ActiveSignature != 1 || !hs.tt.HasText("2 / 2") {
		t.Fatal("next overload not displayed")
	}
	before := d.sel
	if err := hs.tt.Click(locales.CmdSignaturePrevious()); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if hs.a.signature.help.ActiveSignature != 0 || d.sel != before {
		t.Fatal("overload button moved editor selection")
	}
	hs.insert("x")
	waitSignature(hs, "outer(", 1)
	if !strings.HasSuffix(d.buf.String(), "x") {
		t.Fatal("overload button took input focus")
	}
	hs.a.run("go.signaturePrevious")
	hs.settle()
	hs.insert("y")
	waitSignature(hs, "outer(", 1)
	log := signatureSnapshot(t, hs)
	if got := log.SignatureRequests[len(log.SignatureRequests)-1].Context.ActiveSignatureHelp; got == nil || got.ActiveSignature != 1 {
		t.Fatalf("selection missing from retrigger: %+v", got)
	}
	hs.key(0, ui.KeyEscape) // completion first
	hs.key(0, ui.KeyEscape)
	if hs.a.signature.ed != nil {
		t.Fatal("Escape did not close signature")
	}
}

func TestSignatureHelpParameterLabels(t *testing.T) {
	for _, tc := range []struct {
		label, raw, want string
		active           int
	}{
		{"函数(😀, 名字)", `[{"label":[3,5]},{"label":[7,9]}]`, "😀", 0},
		{"函数(😀, 名字)", `[{"label":[3,5]},{"label":[7,9]}]`, "名字", 1},
		{"f(x int, x int)", `[{"label":"x int"},{"label":"x int"}]`, "x int", 1},
		{"format(format, options)", `[{"label":"format"},{"label":"options"}]`, "format", 0},
		{"format(format, options)", `[{"label":"format"},{"label":"options"}]`, "options", 1},
		{"name: value", `[{"label":"value"}]`, "value", 0},
		{"f(😀)", `[{"label":[3,4]}]`, "", 0},
		{"f(x)", `[{"label":[1,99]}]`, "", 0},
		{"f(x)", `[{"label":[2]}]`, "", 0},
		{"f(x)", `[{"label":"missing"}]`, "", 0},
		{"f(x)", `[{"label":null}]`, "", 0},
		{"f(x)", `[{"label":{}}]`, "", 0},
		{"f(😀, name)", `[{"label":[2,4]},{"label":"name"}]`, "name", 1},
	} {
		t.Run(tc.raw+tc.want, func(t *testing.T) {
			sig := lsp.SignatureInformation{Label: tc.label}
			if err := json.Unmarshal([]byte(tc.raw), &sig.Parameters); err != nil {
				t.Fatal(err)
			}
			from, to := signatureParameterSpan(sig, tc.active)
			if got := sig.Label[from:to]; got != tc.want {
				t.Fatalf("range %d:%d highlights %q want %q", from, to, got, tc.want)
			}
			if tc.active == 1 && tc.label == "f(x int, x int)" && from != 9 {
				t.Fatalf("duplicate label highlighted at %d", from)
			}
			if tc.label == "format(format, options)" && from < 7 {
				t.Fatalf("function name highlighted at %d", from)
			}
		})
	}
	hs, _ := signatureHarness(t, "函数(😀, ", `{"signatureHelpProvider":{},"signatureHelp":{"signatures":[{"label":"函数(😀, 名字)","activeParameter":1,"parameters":[{"label":[3,5]},{"label":[7,9],"documentation":{"kind":"plaintext","value":"*名字*"}}]}],"activeSignature":99,"activeParameter":0}}`)
	hs.a.showSignatureHelp()
	waitSignature(hs, "函数(", 1)
	if hs.a.signature.help.ActiveSignature != 0 || !hs.tt.HasText("*名字*") {
		t.Fatal("per-signature parameter or plaintext docs lost")
	}
	hs.shot("signature-unicode")
}

func TestSignatureHelpLateResponse(t *testing.T) {
	for _, action := range []string{
		"newer", "newcall", "escape", "escape-vim", "escape-snippet",
		"document", "picker", "restart", "project", "stopped",
	} {
		t.Run(action, func(t *testing.T) {
			hs, d := signatureHarness(t, "outer", `{"signatureHelpProvider":{"triggerCharacters":["("]},"signatureMode":"holdFirst"}`)
			switch action {
			case "escape-vim":
				hs.a.settings.Vim = true
				d.vim.mode = vimInsert
			case "escape-snippet":
				hs.place(d, 0, 5)
				insertTestSnippet(hs, d, "${1:outer}$0")
				hs.place(d, 5, 5)
			}
			hs.insert("(")
			holdLate(hs)
			if s := &hs.a.signature; s.ed != d || s.card != nil || !s.waitingAt.IsZero() {
				t.Fatal("expected a pending automatic request without a card")
			}
			if action == "escape-snippet" && d.snippet == nil {
				t.Fatal("typing ended the snippet before Escape")
			}
			old := hs.a.lspRunningFor(d.document).live()
			switch action {
			case "newer":
				hs.insert("1,")
				waitSignature(hs, "outer(", 1)
			case "newcall":
				hs.insert("inner(")
				waitSignature(hs, "inner(", 0)
			case "escape", "escape-vim", "escape-snippet":
				hs.key(0, ui.KeyEscape)
				if action == "escape-vim" && d.vim.mode != vimNormal {
					t.Fatal("pending signature request swallowed Vim Escape")
				}
				if action == "escape-snippet" && d.snippet != nil {
					t.Fatal("pending signature request swallowed snippet Escape")
				}
			case "document":
				hs.a.newFile()
				hs.settle()
			case "picker":
				hs.a.openQuick("")
				hs.settle()
			case "restart":
				hs.a.restartServer(serverKey(hs.a.root, "fake.server"))
				hs.held--
				serverUp(hs)
				hs.settle()
				if hs.a.signature.ed != nil {
					t.Fatal("restart kept signature")
				}
				return
			case "project":
				hs.a.switchFolder(workspaceFixture(t))
				hs.settle()
				hs.held--
				if hs.a.signature.ed != nil {
					t.Fatal("project switch kept signature")
				}
				return
			case "stopped":
				old.Close()
				hs.held--
				hs.settle()
				if hs.a.signature.ed != nil {
					t.Fatal("stopped server kept signature")
				}
				return
			}
			// The fake deliberately ignores cancellation and sends the old response.
			releaseLate(hs)
			if action == "newer" {
				if signatureParameter(hs.a.signature.help) != 1 {
					t.Fatal("old response replaced newer call state")
				}
			} else if action == "newcall" {
				if !strings.HasPrefix(hs.a.signature.help.Signatures[0].Label, "inner(") {
					t.Fatal("old response replaced new call")
				}
			} else if hs.a.signature.ed != nil {
				t.Fatal("old response reopened signature")
			}
			raw, err := old.Call(context.Background(), "test/snapshot", nil)
			if err != nil {
				t.Fatal(err)
			}
			var log signatureLog
			json.Unmarshal(raw, &log)
			if len(log.Cancellations) == 0 {
				t.Fatal("superseded request was not cancelled")
			}
		})
	}
}

func TestSignatureHelpUnsupportedAndEmpty(t *testing.T) {
	for _, opts := range []string{`{}`, `{"signatureHelpProvider":{},"signatureHelp":null}`, `{"signatureHelpProvider":{},"signatureHelp":{"signatures":[]}}`, `{"signatureHelpProvider":{},"signatureHelp":"bad"}`} {
		t.Run(opts, func(t *testing.T) {
			hs, _ := signatureHarness(t, "outer(", opts)
			if strings.Contains(opts, `"signatureHelp":null`) {
				fakeCall(hs, "test/setSignatureHelp")
			}
			hs.a.run("go.signatureHelp")
			hs.until("no signature", func() bool {
				return hs.a.signature.ed == nil && (hs.tt.HasText(locales.SignatureNone()) || hs.tt.HasText(locales.SignatureUnsupported()) || hs.tt.HasText(locales.SignatureFailed()))
			})
			if opts == `{}` && len(signatureSnapshot(t, hs).SignatureRequests) != 0 {
				t.Fatal("unsupported server received request")
			}
		})
	}
}

func TestSignatureHelpKeysAndSnippet(t *testing.T) {
	hs, d := signatureHarness(t, "", signatureOptions)
	insertTestSnippet(hs, d, "outer(${1:name}, ${2:value})$0")
	hs.a.showSignatureHelp()
	waitSignature(hs, "outer(", 0)
	hs.a.complete()
	hs.until("completion with signature", func() bool { return len(hs.a.completion.items) > 0 })
	sel := d.sel
	hs.key(0, ui.KeyDown)
	if d.sel != sel {
		t.Fatal("completion direction moved caret")
	}
	hs.key(0, ui.KeyTab)
	hs.until("accepted completion refresh", func() bool { return hs.a.signature.cancel == nil })
	if d.snippet == nil || !strings.Contains(d.buf.String(), "value") {
		t.Fatal("Tab did not accept completion in snippet")
	}
	hs.a.closeCompletion()
	hs.key(0, ui.KeyTab)
	waitSignature(hs, "outer(", 1)
	if got := d.buf.Snapshot().Slice(d.sel[0], d.sel[1]); got != "value" {
		t.Fatalf("Tab selected %q", got)
	}
	hs.key(ui.Shift, ui.KeyTab)
	waitSignature(hs, "outer(", 0)
	hs.a.complete()
	hs.until("completion reopened", func() bool { return len(hs.a.completion.items) > 0 })
	hs.key(0, ui.KeyEscape)
	if hs.a.signature.ed == nil || d.snippet == nil {
		t.Fatal("first Escape closed signature or snippet")
	}
	hs.key(0, ui.KeyEscape)
	if hs.a.signature.ed != nil || d.snippet == nil {
		t.Fatal("second Escape did not close signature alone")
	}
	hs.key(0, ui.KeyEscape)
	if d.snippet != nil {
		t.Fatal("third Escape kept snippet")
	}
	hs.a.showSignatureHelp()
	waitSignature(hs, "outer(", 0)
	hs.a.showHover()
	hs.until("explicit hover replaces signature", func() bool { return hs.a.hover != nil })
	if hs.a.signature.ed != nil {
		t.Fatal("explicit hover overlapped signature")
	}
}

func TestSignatureHelpShortcutOverride(t *testing.T) {
	hs, d := signatureHarness(t, "outer(", signatureOptions)
	keys, err := keymap.Parse([]byte(`[{"key":"ctrl+shift+space","command":"edit.selectAll"}]`))
	if err != nil {
		t.Fatal(err)
	}
	hs.a.keys = keys
	hs.key(ui.Ctrl|ui.Shift, ui.KeySpace)
	if hs.a.signature.ed != nil || d.sel[0] == d.sel[1] {
		t.Fatal("custom binding did not override signature key")
	}
}

func TestSignatureHelpLayout(t *testing.T) {
	for _, size := range [][2]int{{1200, 760}, {520, 360}} {
		t.Run(strings.Join([]string{strconv.Itoa(size[0]), strconv.Itoa(size[1])}, "x"), func(t *testing.T) {
			hs := newHarness(t, false)
			hs.tt.SetSize(size[0], size[1])
			hs.a.window.SidebarClosed = true
			gallerySignature(hs, true)
			hs.settle()
			s := &hs.a.signature
			if s.card == nil || s.card.rect.W <= 0 || s.card.rect.H < 40 {
				t.Fatalf("signature card not readable: %+v", s.card)
			}
			r, comp := s.card.rect, hs.a.completion.rect
			if comp.H == 0 || r.X < 0 || r.Y < 0 || r.X+r.W > float32(size[0])+1 || r.Y+r.H > float32(size[1])+1 {
				t.Fatalf("card outside viewport: signature %+v completion %+v", r, comp)
			}
			if r.X < comp.X+comp.W && comp.X < r.X+r.W && r.Y < comp.Y+comp.H && comp.Y < r.Y+r.H {
				t.Fatalf("overlapping cards: signature %+v completion %+v", r, comp)
			}
			hs.shot("signature-completion-" + strconv.Itoa(size[0]))
		})
	}
	for _, tc := range []struct{ at, comp ui.Rect }{
		{ui.Rect{X: 20, Y: 50, H: 20}, ui.Rect{Y: 74, H: 240}},
		{ui.Rect{X: 20, Y: 450, H: 20}, ui.Rect{Y: 204, H: 240}},
		{ui.Rect{X: 20, Y: 250, H: 20}, ui.Rect{Y: 274, H: 100}},
	} {
		_, _, edge, maxH, above := signaturePlace(tc.at, ui.Rect{W: 500, H: 520}, 500, 0, tc.comp)
		if maxH <= 0 || above && edge > tc.comp.Y && edge-maxH < tc.comp.Y+tc.comp.H || !above && edge < tc.comp.Y+tc.comp.H && edge+maxH > tc.comp.Y {
			t.Fatalf("placement intersects completion: edge %g maxH %g above %v", edge, maxH, above)
		}
	}
}

func TestSignatureHelpCompositionAndEditing(t *testing.T) {
	hs, d := signatureHarness(t, "", signatureOptions)
	insertTestSnippet(hs, d, "outer(${1:name}, ${2:value})$0")
	hs.a.showSignatureHelp()
	waitSignature(hs, "outer(", 0)
	before := len(signatureSnapshot(t, hs).SignatureRequests)
	hs.tt.Compose("ni", 2)
	hs.settle()
	if hs.a.signature.ed != d || len(signatureSnapshot(t, hs).SignatureRequests) != before {
		t.Fatal("composition closed signature or queried uncommitted input")
	}
	hs.key(0, ui.KeyEscape)
	if hs.a.signature.ed != d || d.snippet == nil {
		t.Fatal("composition Escape escaped its input method")
	}
	hs.tt.Type("你好😀")
	hs.settle()
	waitSignature(hs, "outer(", 0)
	log := signatureSnapshot(t, hs)
	if len(log.SignatureRequests) != before+1 || log.SignatureRequests[len(log.SignatureRequests)-1].Position != lsp.Position(caretPosition(d)) {
		t.Fatalf("committed Unicode request %+v", log)
	}
	hs.settle()
	if len(signatureSnapshot(t, hs).SignatureRequests) != len(log.SignatureRequests) {
		t.Fatal("idle frame repeated request")
	}
	hs.a.closeCompletion()
	hs.key(0, ui.KeyEnter)
	if !strings.Contains(d.buf.String(), "\n") {
		t.Fatal("signature swallowed Enter")
	}
	hs.key(ui.Cmd, ui.KeyZ)
	waitSignature(hs, "outer(", 0)
	hs.a.closeCompletion()
	hs.key(0, ui.KeyEscape)
	hs.key(0, ui.KeyEscape)
	hs.key(0, ui.KeyTab)
	if d.snippet != nil {
		t.Fatal("ordinary Tab recreated snippet")
	}
}

func TestSignatureHelpOnlyInsertedTriggers(t *testing.T) {
	hs, d := signatureHarness(t, "outer(x", signatureOptions)
	hs.key(0, ui.KeyBackspace)
	if hs.a.signature.ed != nil || len(signatureSnapshot(t, hs).SignatureRequests) != 0 {
		t.Fatal("deletion exposing trigger opened signature")
	}
	hs.insert(")")
	if hs.a.signature.ed != nil {
		t.Fatal("inactive retrigger opened signature")
	}
	hs.place(d, 6, 6)
	hs.insert("inner(")
	waitSignature(hs, "inner(", 0)
}

func TestSignatureHelpLoading(t *testing.T) {
	hs, _ := signatureHarness(t, "outer(", `{"signatureHelpProvider":{},"signatureMode":"holdFirst"}`)
	hs.a.showSignatureHelp()
	step(hs.tt)
	if hs.tt.HasText(locales.SignatureLoading()) {
		t.Fatal("loading flashed within one frame")
	}
	holdLate(hs)
	hs.until("delayed manual loading", func() bool { return hs.tt.HasText(locales.SignatureLoading()) })
	releaseLate(hs)
	waitSignature(hs, "outer(", 0)
	if hs.tt.HasText(locales.SignatureLoading()) {
		t.Fatal("loading remained after response")
	}
}

func TestSignatureHelpVimAndMultiCursor(t *testing.T) {
	hs, d := signatureHarness(t, "line\nouter(", signatureOptions)
	hs.a.settings.Vim = true
	d.vim.mode = vimInsert
	hs.a.showSignatureHelp()
	waitSignature(hs, "outer(", 0)
	hs.key(0, ui.KeyEscape)
	if hs.a.signature.ed != nil || d.vim.mode != vimInsert {
		t.Fatal("signature Escape left Vim insert mode")
	}
	hs.key(0, ui.KeyEscape)
	if d.vim.mode != vimNormal {
		t.Fatal("second Escape did not return to normal mode")
	}
	hs.a.settings.Vim = false
	hs.place(d, d.buf.Snapshot().Len(), d.buf.Snapshot().Len())
	hs.a.showSignatureHelp()
	waitSignature(hs, "outer(", 0)
	hs.key(ui.Alt|multiKey, ui.KeyUp)
	hs.settle()
	if hs.a.signature.ed != nil || len(d.cursors) == 0 {
		t.Fatal("multiple-cursor key did not dismiss signature help")
	}
}

func TestSignatureHelpCommands(t *testing.T) {
	hs, _ := signatureHarness(t, "outer(", signatureOptions)
	manual := false
	for _, entry := range hs.a.paletteEntries() {
		if entry.id == "go.signatureHelp" {
			manual = true
		}
		if entry.id == "go.signatureNext" || entry.id == "go.signaturePrevious" {
			t.Fatal("palette offers a signature action whose card it dismisses")
		}
	}
	if !manual {
		t.Fatal("manual signature command missing from palette")
	}
	withKeys(t, hs.a, `[{"key":"ctrl+shift+n","command":"go.signatureNext","when":"editorTextFocus"}]`)
	hs.a.showSignatureHelp()
	waitSignature(hs, "outer(", 0)
	hs.key(ui.Ctrl|ui.Shift, ui.KeyN)
	if hs.a.signature.help.ActiveSignature != 1 {
		t.Fatal("custom signature switching key did not run")
	}
}

func TestSignatureHelpVimManual(t *testing.T) {
	for _, entry := range []string{"command", "shortcut"} {
		t.Run(entry, func(t *testing.T) {
			hs, d := signatureHarness(t, "outer(1,2)", signatureOptions)
			hs.a.settings.Vim = true
			d.vim.mode = vimNormal
			hs.place(d, 6, 6)
			if entry == "command" {
				hs.a.run("go.signatureHelp")
			} else {
				hs.key(ui.Ctrl|ui.Shift, ui.KeySpace)
			}
			waitSignature(hs, "outer(", 0)
			hs.vim("ll")
			waitSignature(hs, "outer(", 1)
			if d.vim.mode != vimNormal || d.buf.String() != "outer(1,2)" {
				t.Fatal("manual signature help changed Vim mode or input")
			}
			hs.key(0, ui.KeyEscape)
			if hs.a.signature.ed != nil || d.vim.mode != vimNormal {
				t.Fatal("Escape did not close manual signature help alone")
			}
		})
	}
}

func TestSignatureHelpVimAutoLeavesInsert(t *testing.T) {
	hs, d := signatureHarness(t, "outer(1", signatureOptions)
	hs.a.settings.Vim = true
	d.vim.mode = vimInsert
	hs.insert(",")
	waitSignature(hs, "outer(", 1)
	hs.key(ui.Ctrl, ui.KeyBracketLeft)
	if d.vim.mode != vimNormal || hs.a.signature.ed != nil {
		t.Fatal("automatic signature help survived leaving Insert mode")
	}
}

func TestSignatureHelpCardRefreshPosition(t *testing.T) {
	hs, d := editHarness(t, "right.txt", strings.Repeat("x", 125)+"(")
	hs.a.window.SidebarClosed = true
	hs.place(d, 126, 126)
	hs.a.signature = signatureSession{ed: d, version: d.buf.Version(), sel: d.sel, valid: func() bool { return true }}
	for refresh, tc := range []struct {
		label string
		docs  string
	}{
		{label: "f(x)"}, {label: "f(x)"},
		{label: "f(first int, second string, third any)"},
		{label: "f(x)", docs: `"A longer description of the current parameter and the function result."`},
		{label: "f(x)"},
	} {
		help := lsp.SignatureHelp{Signatures: []lsp.SignatureInformation{{Label: tc.label, Documentation: json.RawMessage(tc.docs)}}}
		hs.a.receiveSignature(help, nil, false)
		var previous ui.Rect
		for frame := range 4 {
			step(hs.tt)
			r, ok := hs.tt.Find(locales.CmdSignatureHelp())
			anchor, visible := hs.a.hoverAnchor(hs.a.signature.card)
			want := min(anchor.X, 1200-hoverMargin-r.W)
			if !ok || !visible || r.X != want || frame > 0 && r != previous {
				t.Fatalf("refresh %d frame %d: card %+v anchor %+v previous %+v", refresh, frame, r, anchor, previous)
			}
			previous = r
		}
	}
	hs.shot("signature-right-edge")
}

func TestSignatureHelpCompletionResize(t *testing.T) {
	hs, d := editHarness(t, "flip.txt", strings.Repeat("\n", 14)+"outer(")
	hs.tt.SetSize(800, 620)
	hs.a.window.SidebarClosed = true
	hs.place(d, d.buf.Snapshot().Len(), d.buf.Snapshot().Len())
	hs.a.signature = signatureSession{ed: d, version: d.buf.Version(), sel: d.sel, valid: func() bool { return true }}
	hs.a.receiveSignature(lsp.SignatureHelp{Signatures: []lsp.SignatureInformation{{Label: "outer(x)"}}}, nil, false)
	hs.a.completion = completionSuggest{ed: d, from: d.sel[1], caret: d.sel[1], current: func() bool { return true }, items: []lsp.CompletionItem{{Label: "one"}, {Label: "two"}}}
	hs.settle()
	for _, count := range []int{8, 2, 8, 2} {
		hs.a.completion.items = make([]lsp.CompletionItem, count)
		for i := range count {
			hs.a.completion.items[i].Label = "value"
		}
		for frame := range 3 {
			step(hs.tt)
			r, sigOK := hs.tt.Find(locales.CmdSignatureHelp())
			comp, compOK := hs.tt.Find(locales.CompletionPlaceholder())
			if !sigOK || !compOK {
				t.Fatal("resizing completion closed a card")
			}
			if comp != hs.a.completion.rect {
				t.Fatalf("count %d frame %d: predicted completion %+v rendered %+v", count, frame, hs.a.completion.rect, comp)
			}
			if r.X < comp.X+comp.W && comp.X < r.X+r.W && r.Y < comp.Y+comp.H && comp.Y < r.Y+r.H {
				t.Fatalf("count %d frame %d: signature %+v overlaps completion %+v", count, frame, r, comp)
			}
		}
	}
	hs.shot("signature-completion-resized")
}

func TestSignatureHelpRapidTyping(t *testing.T) {
	// A single core keeps large document writes in flight across input frames.
	before := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(before) })
	text := strings.Repeat("// padding\n", 200000) + "outer("
	hs, d := signatureHarness(t, text, `{"signatureHelpProvider":{},"signatureHelp":{"signatures":[{"label":"outer(first int)","parameters":[{"label":"first int"}]}]}}`)
	hs.a.showSignatureHelp()
	waitSignature(hs, "outer(", 0)
	server := hs.a.signature.server
	for range 240 {
		hs.tt.Type("1")
		step(hs.tt)
		if hs.a.signature.ed != d || hs.a.signature.card == nil {
			t.Fatalf("typing closed signature help; server state %v", server.state())
		}
	}
	hs.settle()
	waitSignature(hs, "outer(", 0)
	var doc struct {
		ContentChanges []struct{ Text string }
	}
	log := signatureSnapshot(t, hs)
	if err := json.Unmarshal(log.Document, &doc); err != nil || len(doc.ContentChanges) != 1 || doc.ContentChanges[0].Text != d.buf.String() {
		t.Fatal("server did not receive the final text")
	}
	hs.tt.Type("1")
	step(hs.tt)
	hs.key(0, ui.KeyEscape)
	if hs.a.signature.ed != nil || server.live() == nil {
		t.Fatal("Escape reopened signature help or stopped the server")
	}
	if _, err := server.live().Call(context.Background(), "test/snapshot", nil); err != nil {
		t.Fatal("signature cancellation closed the transport:", err)
	}
}
