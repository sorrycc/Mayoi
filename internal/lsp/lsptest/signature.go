package lsptest

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf16"
)

// A deliberately small fake: parentheses choose the call, commas its parameter.
// Production code must use the server's answer rather than infer it this way.
func signatureAt(texts map[string]string, raw json.RawMessage) any {
	var p struct {
		TextDocument struct{ URI string }
		Position     struct {
			Line      int
			Character int
		}
		Context struct{ ActiveSignatureHelp struct{ ActiveSignature int } }
	}
	json.Unmarshal(raw, &p)
	lines := strings.Split(texts[p.TextDocument.URI], "\n")
	if p.Position.Line >= len(lines) {
		return nil
	}
	prefix := strings.Join(lines[:p.Position.Line], "\n") + "\n"
	units := utf16.Encode([]rune(lines[p.Position.Line]))
	prefix += string(utf16.Decode(units[:min(len(units), p.Position.Character)]))
	type call struct {
		name      string
		parameter int
	}
	var stack []call
	word := ""
	var quote rune
	escaped := false
	for _, r := range prefix {
		if quote != 0 {
			if escaped {
				escaped = false
			} else if r == '\\' {
				escaped = true
			} else if r == quote {
				quote = 0
			}
			continue
		}
		switch r {
		case '\'', '"', '`':
			quote = r
		case '(':
			stack = append(stack, call{name: word})
			word = ""
		case ')':
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			word = ""
		case ',':
			if len(stack) > 0 {
				stack[len(stack)-1].parameter++
			}
			word = ""
		default:
			if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
				word += string(r)
			} else {
				word = ""
			}
		}
	}
	if len(stack) == 0 {
		return nil
	}
	c := stack[len(stack)-1]
	if c.name == "" {
		return nil
	}
	parameters := []any{map[string]any{"label": "first int", "documentation": map[string]any{"kind": "plaintext", "value": "The *first* argument."}}, map[string]any{"label": "second string"}, map[string]any{"label": "third any"}}
	return map[string]any{"signatures": []any{
		map[string]any{"label": c.name + "(first int, second string, third any)", "parameters": parameters, "documentation": "Returns **a result**."},
		map[string]any{"label": c.name + "(first int, second string, third any) bool", "parameters": parameters, "activeParameter": c.parameter},
	}, "activeParameter": c.parameter, "activeSignature": p.Context.ActiveSignatureHelp.ActiveSignature}
}
