package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

func TestSignatureHelpGopls(t *testing.T) {
	gopls := os.Getenv("MAYOI_GOPLS")
	if gopls == "" {
		t.Skip("set MAYOI_GOPLS to an installed gopls executable")
	}
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOTELEMETRY", "off")
	t.Setenv("GOPLSCACHE", t.TempDir())
	hs := newHarness(t, false)
	manifest, _ := json.Marshal(map[string]any{"name": "go-test", "contributes": map[string]any{
		"languageServers": []any{map[string]any{"id": "go-test.server", "languages": []string{"go"}, "command": gopls}},
	}})
	withPlugins(hs, map[string]map[string]string{"go-test": {"plugin.json": string(manifest)}})
	t.Cleanup(stopServers)
	source := "package main\n\nimport (\"net/http\"; \"fmt\")\n\nfunc main() {\n\t_ = \"中文😀\"; _, _ = http.NewRequest\n}\n"
	path := hs.path("main.go")
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	hs.a.openFile(path, true)
	d := hs.a.activeEditor()
	hs.until("gopls ready", func() bool { return hs.a.lspRunningFor(d.document).live() != nil })
	cl := hs.a.lspRunningFor(d.document).live()
	if !cl.SignatureHelp() {
		t.Fatal("gopls did not offer signature help")
	}
	t.Logf("gopls trigger characters %q, retriggers %q", cl.SignatureTriggers(), cl.SignatureRetriggers())
	at := utf8.RuneCountInString(source[:strings.Index(source, "NewRequest")+len("NewRequest")])
	hs.place(d, at, at)
	hs.insert("(")
	waitSignature(hs, "NewRequest(", 0)
	raw, _ := json.Marshal(hs.a.signature.help)
	t.Logf("raw NewRequest SignatureHelp: %s; UTF-16 position %+v; selection %v", raw, caretPosition(d), d.sel)
	hs.insert(`"GET",`)
	waitSignature(hs, "NewRequest(", 1)
	hs.insert("\nfmt.Sprintf(")
	waitSignature(hs, "Sprintf(", 0)
	hs.insert(`"%s",`)
	waitSignature(hs, "Sprintf(", 1)
	hs.insert(`"https://example.invalid"`)
	hs.insert(")")
	waitSignature(hs, "NewRequest(", 1)
	hs.insert(",\nnil")
	waitSignature(hs, "NewRequest(", 2)
	hs.a.closeCompletion()
	hs.key(0, ui.KeyLeft)
	waitSignature(hs, "NewRequest(", 2)
	hs.key(0, ui.KeyRight)
	hs.key(0, ui.KeyRight)
	hs.until("gopls leaves completed call", func() bool { return hs.a.signature.ed == nil })
	if err := os.WriteFile(path, []byte(d.buf.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-run", "^$", ".")
	cmd.Dir = hs.root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("signature-assisted file does not compile: %v\n%s\n%s", err, output, d.buf.String())
	}
	t.Logf("compiled final text %q; selection %v", d.buf.String(), d.sel)
}
