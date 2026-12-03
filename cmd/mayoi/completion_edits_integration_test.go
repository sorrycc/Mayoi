package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"mayoi/internal/lsp"
)

// Uses an installed server and standard-library dependencies only.
func TestCompletionEditsGopls(t *testing.T) {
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
		"languageServers": []any{map[string]any{"id": "go-test.server", "languages": []string{"go"}, "command": gopls,
			"initializationOptions": map[string]any{"completeUnimported": true}}},
	}})
	withPlugins(hs, map[string]map[string]string{"go-test": {"plugin.json": string(manifest)}})
	t.Cleanup(stopServers)
	if err := os.WriteFile(hs.path("server.go"), []byte("package main\n\nimport _ \"net/http\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	source := "package main\n\nfunc main() {\n\t_ = htt\n}\n"
	if err := os.WriteFile(hs.path("main.go"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	hs.a.openFile(hs.path("main.go"), true)
	d := hs.a.activeEditor()
	hs.until("gopls ready", func() bool { return hs.a.lspRunningFor(d.document).live() != nil })
	at := strings.Index(source, "htt\n") + 3
	hs.place(d, at, at)
	item := goplsCompletion(t, hs, d, "http")
	hs.a.queueEdit(d, func(d *editor) { applyCompletion(d, item) })
	hs.settle()
	if !strings.Contains(d.buf.String(), `"net/http"`) || !strings.Contains(d.buf.String(), "_ = http") {
		t.Fatalf("completion: %q", d.buf.String())
	}
	hs.insert(".MethodGet")
	if err := os.WriteFile(d.path, []byte(d.buf.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-run", "^$", ".")
	cmd.Dir = hs.root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("completed package does not compile: %v\n%s", err, output)
	}
}

func goplsCompletion(t *testing.T, hs *harness, d *editor, label string) lsp.CompletionItem {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := hs.a.lspRunningFor(d.document).live()
	uri := serverURI(d.path)
	if _, err := client.OpenContext(ctx, uri, "go", d.buf.String()); err != nil {
		t.Fatal(err)
	}
	// Keep the acceptance fixture tied to the server's wire edits, independently of the suggestions UI.
	raw, err := client.Call(ctx, "textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri}, "position": caretPosition(d),
	})
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Items []lsp.CompletionItem `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	for _, item := range list.Items {
		if item.Label == label {
			wire, _ := json.Marshal(item)
			t.Logf("gopls %s: %s", label, wire)
			if label == "http" && len(item.AdditionalTextEdits) == 0 {
				t.Fatal("http completion omitted its import")
			}
			return item
		}
	}
	t.Fatalf("%s is missing from %s", label, raw)
	return lsp.CompletionItem{}
}
