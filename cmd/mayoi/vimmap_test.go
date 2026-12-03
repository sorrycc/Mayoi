package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func mappedVimHarness(t *testing.T, text string) (*harness, *editor) {
	t.Helper()
	hs, d := vimHarness(t, "mapped.txt", text)
	raw, err := os.ReadFile("../../docs/vim-mappings.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var example struct{ VimMappings json.RawMessage }
	if err := json.Unmarshal(raw, &example); err != nil {
		t.Fatal(err)
	}
	hs.a.settings.VimMappings = example.VimMappings
	hs.frames()
	if hs.a.vimMapConfig == nil {
		t.Fatal("documented example was rejected")
	}
	return hs, d
}

func TestVimMapNormal(t *testing.T) {
	hs, d := mappedVimHarness(t, strings.Repeat("  abc   \n", 13))
	hs.vim("H")
	expectCursor(t, d, 2)
	hs.vim("L")
	expectCursor(t, d, 4)
	hs.vim("J")
	expectCursor(t, d, 49)
	hs.vim("K")
	expectCursor(t, d, 4)
	hs.vim("2J")
	expectCursor(t, d, 94)
	hs.vim("J")
	expectCursor(t, d, 112)
	hs.vim("9K")
	expectCursor(t, d, 4)
	expectText(t, d, strings.Repeat("  abc   \n", 13))
}

func TestVimMapVisual(t *testing.T) {
	hs, d := mappedVimHarness(t, strings.Repeat("  abc   \n", 8))
	hs.vim("02lvL")
	if d.vim.mode != vimVisual || d.sel != [2]int{2, 5} {
		t.Fatalf("visual L got mode %v and %v", d.vim.mode, d.sel)
	}
	hs.vim("H")
	if d.sel != [2]int{2, 3} {
		t.Fatalf("visual H did not keep anchor: %v", d.sel)
	}
	hs.vim("J")
	if d.sel != [2]int{2, 48} {
		t.Fatalf("visual J did not extend selection: %v", d.sel)
	}
	hs.vim("K")
	if d.sel != [2]int{2, 3} {
		t.Fatalf("visual K did not return to anchor: %v", d.sel)
	}
	hs.vim("<Esc>VJ")
	if d.vim.mode != vimVisualLine || d.sel != [2]int{0, 54} {
		t.Fatalf("visual-line J did not extend by lines: %v %v", d.vim.mode, d.sel)
	}
}

func TestVimMapOperator(t *testing.T) {
	hs, d := mappedVimHarness(t, "  abc   \n  def   \n")
	hs.vim("4ldH")
	expectText(t, d, "  c   \n  def   \n")
	hs.vim("u0dL")
	expectText(t, d, "   \n  def   \n")
	hs.vim("u0d2L")
	expectText(t, d, "")
	hs.vim("u")
	expectText(t, d, "  abc   \n  def   \n")
}

func TestVimMapNativeAndNonRecursive(t *testing.T) {
	hs, d := mappedVimHarness(t, "aHbJc\nsecond\n")
	hs.vim("fH")
	expectCursor(t, d, 1)
	hs.vim("fJ")
	expectCursor(t, d, 3)
	hs.a.settings.VimMappings = json.RawMessage(`{"normal":[{"before":["J"],"after":["j"]},{"before":["j"],"after":["J"]}]}`)
	hs.vim("0j")
	expectText(t, d, "aHbJc second\n")
	hs.vim("uJ")
	expectCursor(t, d, 6)
	hs.a.settings.VimMappings = nil
	hs.vim("ggJ")
	expectText(t, d, "aHbJc second\n")
	hs.vim("ui")
	hs.insert("j")
	hs.insert("j")
	if d.vim.mode != vimInsert {
		t.Fatal("native typing changed with Vim mappings disabled")
	}
	expectText(t, d, "jjaHbJc\nsecond\n")
}

func TestVimMapInsert(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*harness)
		text string
		mode vimMode
	}{
		{"chord", func(h *harness) { h.insert("j"); h.insert("j") }, "base\n", vimNormal},
		{"physical key and text", func(h *harness) {
			h.tt.TypeKey(0, ui.KeyJ, "j")
			h.frames()
			h.tt.TypeKey(0, ui.KeyJ, "j")
			h.frames()
		}, "base\n", vimNormal},
		{"two events before draw", func(h *harness) { h.tt.Type("j"); h.tt.Type("j"); h.frames() }, "base\n", vimNormal},
		{"composition and commit before draw", func(h *harness) {
			h.insert("j")
			h.tt.Compose("j", 1)
			h.tt.Type("j")
			h.frames()
		}, "jjbase\n", vimInsert},
		{"single", func(h *harness) { h.insert("j"); h.tt.Advance(time.Second) }, "jbase\n", vimInsert},
		{"timeout", func(h *harness) { h.insert("j"); h.tt.Advance(time.Second); h.insert("j") }, "jjbase\n", vimInsert},
		{"mismatch", func(h *harness) { h.insert("j"); h.insert("x"); h.insert("j") }, "jxjbase\n", vimInsert},
		{"escape", func(h *harness) { h.insert("j"); h.vim("<Esc>i"); h.insert("j") }, "jjbase\n", vimInsert},
		{"batched mismatch", func(h *harness) { h.tt.Type("j"); h.tt.Type("x"); h.frames() }, "jxbase\n", vimInsert},
		{"moves break the chord", func(h *harness) { h.insert("j"); h.vim("<BS>"); h.insert("j") }, "jbase\n", vimInsert},
		{"paste or multi-rune text", func(h *harness) { h.insert("jj") }, "jjbase\n", vimInsert},
		{"composition", func(h *harness) {
			h.insert("j")
			h.tt.Compose("ji", 2)
			h.frames()
			h.insert("级")
			h.insert("j")
		}, "j级jbase\n", vimInsert},
		{"composition commits plain j", func(h *harness) {
			h.insert("j")
			h.tt.Compose("j", 1)
			h.frames()
			h.insert("j")
		}, "jjbase\n", vimInsert},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hs, d := mappedVimHarness(t, "base\n")
			hs.vim("i")
			tc.run(hs)
			expectText(t, d, tc.text)
			if d.vim.mode != tc.mode {
				t.Fatalf("mode %v, want %v", d.vim.mode, tc.mode)
			}
		})
	}
}

func TestVimMapInsertUndo(t *testing.T) {
	hs, d := mappedVimHarness(t, "base\n")
	hs.vim("x")
	hs.vim("i")
	hs.insert("j")
	hs.insert("j")
	hs.vim("u")
	expectText(t, d, "base\n")
	hs.vim("i")
	hs.insert("j")
	hs.insert("j")
	if !d.redo() {
		t.Fatal("a no-op chord cleared redo")
	}
	hs.frames()
	expectText(t, d, "ase\n")
	hs.vim("u")
	hs.vim("i")
	hs.insert("hi")
	hs.insert("j")
	hs.insert("j")
	expectText(t, d, "hibase\n")
	hs.vim("u")
	expectText(t, d, "base\n")
}

func TestVimMapLeader(t *testing.T) {
	hs, d := mappedVimHarness(t, "base\n")
	hs.vim(" g<Esc>x")
	expectText(t, d, "ase\n")
	hs.vim("u gx")
	expectText(t, d, "base\n")
	hs.vim(" g")
	hs.tt.Advance(time.Second)
	hs.vim("x")
	expectText(t, d, "ase\n")
	hs.vim("u gg")
	if hs.a.window.SidebarView != "git" {
		t.Fatal("Git leader did not open the Source Control view")
	}
	hs.vim(" p")
	if !hs.a.quick.open {
		t.Fatal("file leader did not open Quick Open")
	}
	hs.vim("<Esc> /")
	if hs.a.window.SidebarView != "search" {
		t.Fatal("search leader did not open Find in Files")
	}
}

func TestVimMapConfigErrors(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`{"normal":[{"before":[""],"after":["j"]}]}`, "unsupported key"},
		{`{"normal":[{"before":["H"],"after":["^"]},{"before":["H"],"after":["$"]}]}`, "duplicate"},
		{`{"normal":[{"before":["<Leader>","g"],"after":["j"]},{"before":[" ","g","g"],"after":["k"]}]}`, "prefix conflict"},
		{`{"normal":[{"before":["H"],"commands":["missing"]}]}`, "unknown Mayoi command"},
		{`{"normal":[{"before":["H"],"after":["^","j"]}]}`, "one complete native"},
		{`{"insert":[{"before":["j","k"],"after":["<Esc>"]}]}`, "repeated lowercase"},
		{`{"timeoutMs":0}`, "timeoutMs"},
		{`{"visul":[]}`, "unknown field"},
		{`true`, "cannot unmarshal"},
	} {
		if _, err := parseVimMappings(tc.raw, func(string) bool { return false }); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.raw, err, tc.want)
		}
	}
	hs, d := mappedVimHarness(t, "  abc\n")
	cfg := hs.a.vimMapConfig
	fails := hs.a.fails
	hs.a.settings.VimMappings = json.RawMessage(`{"normal":[{"before":["H"],"commands":["not.a.command"]}]}`)
	hs.vim("H")
	expectCursor(t, d, 2)
	if hs.a.fails != fails+1 || hs.a.vimMapConfig != cfg {
		t.Fatal("invalid reload did not warn once and keep the last valid configuration")
	}
}
