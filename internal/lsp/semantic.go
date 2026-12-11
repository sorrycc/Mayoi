package lsp

import (
	"context"
	"encoding/json"
)

// SemanticToken is one decoded LSP semantic token, with Line and Start/Length
// in UTF-16 code units (as LSP specifies).
type SemanticToken struct {
	Line      int
	Start     int
	Length    int
	Type      string
	Modifiers []string
}

type semanticTokensLegend struct {
	TokenTypes     []string `json:"tokenTypes"`
	TokenModifiers []string `json:"tokenModifiers"`
}

type semanticTokensProvider struct {
	Legend semanticTokensLegend `json:"legend"`
	Full   json.RawMessage      `json:"full"`
}

var clientSemanticTokenTypes = []string{
	"namespace", "type", "class", "enum", "interface", "struct",
	"typeParameter", "parameter", "variable", "property", "enumMember",
	"event", "function", "method", "macro", "keyword", "modifier",
	"comment", "string", "number", "regexp", "operator", "decorator",
	"selfParameter", "clsParameter", "magicFunction", "module",
	"builtinConstant", "typeAlias", "referenceType", "genericType",
	"valueType", "templateType", "templateFunction",
}

var clientSemanticTokenModifiers = []string{
	"declaration", "definition", "readonly", "static", "deprecated",
	"abstract", "async", "modification", "documentation", "defaultLibrary",
	"builtin", "callable", "library", "keywordArgument", "globalScope",
	"functionScope", "classScope", "usedAsMutableReference",
}

func semanticTokensClientCapability() map[string]any {
	return map[string]any{
		"dynamicRegistration":     false,
		"requests":                map[string]any{"full": true},
		"tokenTypes":              clientSemanticTokenTypes,
		"tokenModifiers":          clientSemanticTokenModifiers,
		"formats":                 []string{"relative"},
		"overlappingTokenSupport": false,
		"multilineTokenSupport":   false,
	}
}

// HasSemanticTokens reports whether the server advertised full semantic tokens.
func (c *Client) HasSemanticTokens() bool {
	return c != nil && c.caps.SemanticTokens && len(c.caps.SemanticLegend.TokenTypes) > 0
}

// SemanticTokensFull fetches and decodes textDocument/semanticTokens/full for uri.
func (c *Client) SemanticTokensFull(ctx context.Context, uri string) ([]SemanticToken, error) {
	if !c.HasSemanticTokens() {
		return nil, nil
	}
	res, err := c.Call(ctx, "textDocument/semanticTokens/full", map[string]any{
		"textDocument": map[string]string{"uri": uri},
	})
	if err != nil || len(res) == 0 || string(res) == "null" {
		return nil, err
	}
	var body struct {
		Data []uint32 `json:"data"`
	}
	if err := json.Unmarshal(res, &body); err != nil {
		return nil, err
	}
	return decodeSemanticTokens(body.Data, c.caps.SemanticLegend), nil
}

func decodeSemanticTokens(data []uint32, legend semanticTokensLegend) []SemanticToken {
	n := len(data) / 5
	if n == 0 {
		return nil
	}
	out := make([]SemanticToken, 0, n)
	line, char := 0, 0
	for i := 0; i+4 < len(data); i += 5 {
		dLine := int(data[i])
		dStart := int(data[i+1])
		length := int(data[i+2])
		tIdx := int(data[i+3])
		modMask := data[i+4]
		if dLine > 0 {
			line += dLine
			char = dStart
		} else {
			char += dStart
		}
		if length <= 0 || tIdx < 0 || tIdx >= len(legend.TokenTypes) {
			continue
		}
		var mods []string
		if modMask != 0 {
			for bit, name := range legend.TokenModifiers {
				if bit < 32 && (modMask&(1<<uint(bit))) != 0 {
					mods = append(mods, name)
				}
			}
		}
		out = append(out, SemanticToken{
			Line:      line,
			Start:     char,
			Length:    length,
			Type:      legend.TokenTypes[tIdx],
			Modifiers: mods,
		})
	}
	return out
}
