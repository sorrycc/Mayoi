package lsp

import "testing"

func TestDecodeSemanticTokens(t *testing.T) {
	legend := semanticTokensLegend{
		TokenTypes:     []string{"namespace", "type", "parameter", "function", "class"},
		TokenModifiers: []string{"declaration", "defaultLibrary", "readonly"},
	}
	// Line 2, start 4, len 6, type=parameter(2), mod=declaration(1<<0)
	// Line 2, start 12 (+8), len 3, type=class(4), mod=defaultLibrary(1<<1)
	// Line 5 (+3), start 11, len 2, type=namespace(0), mod=0
	data := []uint32{
		2, 4, 6, 2, 1,
		0, 8, 3, 4, 2,
		3, 11, 2, 0, 0,
	}
	got := decodeSemanticTokens(data, legend)
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	if got[0].Line != 2 || got[0].Start != 4 || got[0].Length != 6 || got[0].Type != "parameter" {
		t.Errorf("tok 0 = %+v", got[0])
	}
	if got[1].Line != 2 || got[1].Start != 12 || got[1].Length != 3 || got[1].Type != "class" || len(got[1].Modifiers) != 1 || got[1].Modifiers[0] != "defaultLibrary" {
		t.Errorf("tok 1 = %+v", got[1])
	}
	if got[2].Line != 5 || got[2].Start != 11 || got[2].Length != 2 || got[2].Type != "namespace" {
		t.Errorf("tok 2 = %+v", got[2])
	}
}
