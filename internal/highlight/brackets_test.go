package highlight

import "testing"

func TestBracketPairColorization(t *testing.T) {
	code := `x = foo(a[b({1: "(ignored)"})]) # [ignored]
y = )
`
	lines := Lex(Lexer("test.py"), code)
	if len(lines) < 2 {
		t.Fatalf("expected >=2 lines, got %d", len(lines))
	}
	at := func(ln Line, idx int) Kind {
		ti := 0
		return tokenKindAt(ln.Tokens, idx, &ti)
	}
	want := map[int]Kind{
		7:  Bracket1, // (
		9:  Bracket2, // [
		11: Bracket3, // (
		12: Bracket1, // {
		17: String,   // '(' inside string
		27: Bracket1, // }
		28: Bracket3, // )
		29: Bracket2, // ]
		30: Bracket1, // )
		34: Comment,  // '[' inside comment
	}
	for idx, w := range want {
		if got := at(lines[0], idx); got != w {
			t.Errorf("rune %d: got %v, want %v", idx, got, w)
		}
	}
	if got := at(lines[1], 4); got != BracketUnexpected {
		t.Errorf("unmatched ')': got %v, want BracketUnexpected", got)
	}
}
