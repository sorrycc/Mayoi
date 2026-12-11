package main

import (
	"testing"

	"mayoi/internal/highlight"
)

func TestMapSemanticKind(t *testing.T) {
	cases := []struct {
		lang   string
		text   string
		typ    string
		mods   []string
		wantK  highlight.Kind
		wantIt bool
	}{
		{"python", "serial", "parameter", nil, highlight.Parameter, true},
		{"python", "self", "selfParameter", nil, highlight.Self, true},
		{"python", "str", "class", []string{"defaultLibrary"}, highlight.BuiltinType, false},
		{"python", "__init__", "method", nil, highlight.MagicFunc, false},
		{"cpp", "vector", "class", []string{"defaultLibrary"}, highlight.Type, false},
		{"cpp", "uint64_t", "type", []string{"defaultLibrary"}, highlight.BuiltinType, false},
		{"cpp", "std", "namespace", nil, highlight.Type, false},
		{"go", "fmt", "namespace", nil, highlight.Type, false},
		{"go", "MAX", "variable", []string{"readonly"}, highlight.Constant, false},
	}
	for _, tc := range cases {
		k, it, ok := mapSemanticKind(tc.lang, tc.text, tc.typ, tc.mods)
		if !ok || k != tc.wantK || it != tc.wantIt {
			t.Errorf("mapSemanticKind(%q, %q, %q, %v) = (%v, %v, %v), want (%v, %v, true)",
				tc.lang, tc.text, tc.typ, tc.mods, k, it, ok, tc.wantK, tc.wantIt)
		}
	}
}

func TestMergeLineTokensPreservesStrings(t *testing.T) {
	lex := []highlight.Token{
		{Start: 0, End: 3, Kind: highlight.Keyword},
		{Start: 4, End: 10, Kind: highlight.Plain},
		{Start: 11, End: 18, Kind: highlight.String},
	}
	sem := []semToken{
		{start: 4, end: 10, kind: highlight.Parameter, italic: true},
		{start: 12, end: 16, kind: highlight.Variable},
	}
	merged := mergeLineTokens(lex, sem)
	if len(merged) != 3 {
		t.Fatalf("len = %d, want 3: %+v", len(merged), merged)
	}
	if merged[1].kind != highlight.Parameter || !merged[1].italic {
		t.Errorf("param = %+v, want Parameter italic", merged[1])
	}
	if merged[2].kind != highlight.String {
		t.Errorf("string overridden: %+v", merged[2])
	}
}
