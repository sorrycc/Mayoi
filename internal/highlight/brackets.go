package highlight

import (
	"strings"

	"github.com/alecthomas/chroma/v2"
)

// IsBracketKind reports whether k is one of the bracket pair colorization kinds.
func IsBracketKind(k Kind) bool {
	return k >= Bracket1 && k <= BracketUnexpected
}

func matchingCloser(open rune) byte {
	switch open {
	case '(':
		return ')'
	case '[':
		return ']'
	case '{':
		return '}'
	}
	return 0
}

func isCloser(r rune) bool {
	return r == ')' || r == ']' || r == '}'
}

func bracketKindForDepth(depth int) Kind {
	switch depth % 3 {
	case 0:
		return Bracket1
	case 1:
		return Bracket2
	default:
		return Bracket3
	}
}

func tokenKindAt(tokens []Token, pos int, ti *int) Kind {
	for *ti < len(tokens) && tokens[*ti].End <= pos {
		*ti++
	}
	if *ti < len(tokens) && tokens[*ti].Start <= pos && pos < tokens[*ti].End {
		return tokens[*ti].Kind
	}
	return Plain
}

func overlayBrackets(base, overrides []Token) []Token {
	out := make([]Token, 0, len(base)+len(overrides))
	bi, oi := 0, 0
	emit := func(t Token) {
		if t.Start >= t.End || t.Kind == Plain {
			return
		}
		out = append(out, t)
	}
	var cur Token
	hasCur := false
	nextBase := func() bool {
		if hasCur {
			return true
		}
		if bi >= len(base) {
			return false
		}
		cur = base[bi]
		bi++
		hasCur = true
		return true
	}
	for oi < len(overrides) {
		ov := overrides[oi]
		for nextBase() && cur.End <= ov.Start {
			emit(cur)
			hasCur = false
		}
		if nextBase() && cur.Start < ov.Start {
			emit(Token{Start: cur.Start, End: ov.Start, Kind: cur.Kind})
			cur.Start = ov.Start
		}
		emit(ov)
		for nextBase() && cur.End <= ov.End {
			hasCur = false
		}
		if hasCur && cur.Start < ov.End {
			cur.Start = ov.End
		}
		oi++
	}
	for nextBase() {
		emit(cur)
		hasCur = false
	}
	return out
}

// colorizeBrackets assigns bracket pair nesting colors across lines outside
// strings and comments, starting from each line's raw Chroma tokens so repeated
// passes are idempotent and never mutate slices shared with readers.
func colorizeBrackets(l chroma.Lexer, lines []Line) {
	if l == nil || len(lines) == 0 {
		return
	}
	lang := strings.ToLower(Name(l))
	if lang == "markdown" || lang == "plaintext" {
		return
	}
	var stack []byte
	for i := range lines {
		ln := &lines[i]
		ln.Tokens = ln.raw
		if len(ln.Text) == 0 || !strings.ContainsAny(ln.Text, "()[]{}") {
			continue
		}
		rs := []rune(ln.Text)
		if len(rs) > MaxLineRunes {
			continue
		}
		var overrides []Token
		ti := 0
		for pos, r := range rs {
			closer := matchingCloser(r)
			if closer == 0 && !isCloser(r) {
				continue
			}
			k := tokenKindAt(ln.raw, pos, &ti)
			if k == String || k == Comment {
				continue
			}
			if closer != 0 {
				overrides = append(overrides, Token{Start: pos, End: pos + 1, Kind: bracketKindForDepth(len(stack))})
				stack = append(stack, closer)
				continue
			}
			want := byte(r)
			found := -1
			for j := len(stack) - 1; j >= 0; j-- {
				if stack[j] == want {
					found = j
					break
				}
			}
			if found >= 0 {
				stack = stack[:found]
				overrides = append(overrides, Token{Start: pos, End: pos + 1, Kind: bracketKindForDepth(len(stack))})
			} else {
				overrides = append(overrides, Token{Start: pos, End: pos + 1, Kind: BracketUnexpected})
			}
		}
		if len(overrides) > 0 {
			ln.Tokens = overlayBrackets(ln.raw, overrides)
		}
	}
}
