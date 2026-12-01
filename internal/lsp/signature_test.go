package lsp

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"
)

func TestSignatureHelpProtocol(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "MAYOI_FAKE_LSP=1")
	c, err := Start(ctx, Options{Cmd: cmd, RootURI: URI(t.TempDir()), InitOptions: json.RawMessage(`{"signatureHelpProvider":{"triggerCharacters":["(",","],"retriggerCharacters":[")"]}}`)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if !c.SignatureHelp() || !slices.Equal(c.SignatureTriggers(), []string{"(", ","}) || !slices.Equal(c.SignatureRetriggers(), []string{")"}) {
		t.Fatal("signature capability negotiation")
	}
	uri := "file:///a.fake"
	c.Open(uri, "fake", "outer(1, ")
	help, err := c.SignatureHelpAt(ctx, uri, Position{Character: 9}, SignatureHelpContext{TriggerKind: 2, TriggerCharacter: ","})
	if err != nil || len(help.Signatures) != 2 || help.ActiveParameter != 1 {
		t.Fatalf("response %+v, %v", help, err)
	}
	help.ActiveSignature = 1
	_, err = c.SignatureHelpAt(ctx, uri, Position{Character: 9}, SignatureHelpContext{TriggerKind: 3, IsRetrigger: true, ActiveSignatureHelp: &help})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := c.Call(ctx, "test/snapshot", nil)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Initialize struct {
			Capabilities struct {
				TextDocument struct {
					SignatureHelp struct {
						ContextSupport       bool
						SignatureInformation struct {
							ActiveParameterSupport bool
							DocumentationFormat    []string
							ParameterInformation   struct{ LabelOffsetSupport bool }
						}
					}
				}
			}
		}
		SignatureRequests []struct {
			Position Position
			Context  SignatureHelpContext
		}
	}
	if err = json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	cap := got.Initialize.Capabilities.TextDocument.SignatureHelp
	if !cap.ContextSupport || !cap.SignatureInformation.ActiveParameterSupport || !cap.SignatureInformation.ParameterInformation.LabelOffsetSupport || !slices.Equal(cap.SignatureInformation.DocumentationFormat, []string{"markdown", "plaintext"}) {
		t.Fatalf("client capabilities %+v", cap)
	}
	if len(got.SignatureRequests) != 2 || got.SignatureRequests[1].Context.ActiveSignatureHelp.ActiveSignature != 1 || !got.SignatureRequests[1].Context.IsRetrigger {
		t.Fatalf("requests %s", raw)
	}
	t.Logf("raw initialization and requests: %s", raw)
}

func TestSignatureHelpResponses(t *testing.T) {
	for _, tc := range []struct {
		name, response string
		count          int
		invalid        bool
	}{
		{"null", "null", 0, false}, {"empty", `{"signatures":[]}`, 0, false}, {"invalid", `"invalid"`, 0, true},
		{"unicode", `{"signatures":[{"label":"函数(😀, 名字)","parameters":[{"label":[3,5]},{"label":"名字"}],"activeParameter":1,"documentation":{"kind":"markdown","value":"**doc**"}}],"activeSignature":0,"activeParameter":0}`, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.Command(os.Args[0])
			cmd.Env = append(os.Environ(), "MAYOI_FAKE_LSP=1")
			c, err := Start(ctx, Options{Cmd: cmd, RootURI: URI(t.TempDir()), InitOptions: json.RawMessage(`{"signatureHelp":` + tc.response + `}`)})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if c.SignatureHelp() {
				t.Fatal("absent capability enabled")
			}
			help, err := c.SignatureHelpAt(ctx, "file:///a.fake", Position{}, SignatureHelpContext{TriggerKind: 1})
			if (err != nil) != tc.invalid || len(help.Signatures) != tc.count {
				t.Fatalf("help %+v error %v", help, err)
			}
			if tc.count > 0 && (*help.Signatures[0].ActiveParameter != 1 || MarkupText(help.Signatures[0].Documentation) != "**doc**") {
				t.Fatalf("lost response fields: %+v", help)
			}
		})
	}
}
