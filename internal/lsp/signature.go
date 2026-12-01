package lsp

import (
	"context"
	"encoding/json"
)

// SignatureHelp is a server's callable signatures at the requested position.
type SignatureHelp struct {
	Signatures      []SignatureInformation `json:"signatures"`
	ActiveSignature int                    `json:"activeSignature,omitempty"`
	ActiveParameter int                    `json:"activeParameter,omitempty"`
}

type SignatureInformation struct {
	Label           string                 `json:"label"`
	Documentation   json.RawMessage        `json:"documentation,omitempty"`
	Parameters      []ParameterInformation `json:"parameters,omitempty"`
	ActiveParameter *int                   `json:"activeParameter,omitempty"`
}

type ParameterInformation struct {
	// Label is a string or a pair of UTF-16 offsets into the signature label.
	Label         json.RawMessage `json:"label"`
	Documentation json.RawMessage `json:"documentation,omitempty"`
}

type SignatureHelpContext struct {
	TriggerKind         int            `json:"triggerKind"`
	TriggerCharacter    string         `json:"triggerCharacter,omitempty"`
	IsRetrigger         bool           `json:"isRetrigger"`
	ActiveSignatureHelp *SignatureHelp `json:"activeSignatureHelp,omitempty"`
}

func (c *Client) SignatureHelpAt(ctx context.Context, uri string, pos Position, trigger SignatureHelpContext) (SignatureHelp, error) {
	params := docPos(uri, pos)
	params["context"] = trigger
	res, err := c.Call(ctx, "textDocument/signatureHelp", params)
	if err != nil || len(res) == 0 || string(res) == "null" {
		return SignatureHelp{}, err
	}
	var help SignatureHelp
	err = json.Unmarshal(res, &help)
	return help, err
}
