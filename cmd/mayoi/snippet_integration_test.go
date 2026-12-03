package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSnippetGopls(t *testing.T) {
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
			"initializationOptions": map[string]any{"completeUnimported": true, "usePlaceholders": true}}},
	}})
	withPlugins(hs, map[string]map[string]string{"go-test": {"plugin.json": string(manifest)}})
	t.Cleanup(stopServers)
	if err := os.WriteFile(hs.path("server.go"), []byte("package main\n\nimport _ \"net/http\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	source := "package main\n\nfunc main() {\n\t_, _ = http.NewR\n}\n"
	if err := os.WriteFile(hs.path("main.go"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	hs.a.openFile(hs.path("main.go"), true)
	d := hs.a.activeEditor()
	hs.until("gopls ready", func() bool { return hs.a.lspRunningFor(d.document).live() != nil })
	at := strings.Index(source, "NewR") + 4
	hs.place(d, at, at)
	item := goplsCompletion(t, hs, d, "NewRequest")
	if item.InsertTextFormat != 2 {
		t.Fatalf("gopls did not return a snippet: %+v", item)
	}
	hs.a.queueEdit(d, func(d *editor) {
		if err := applyCompletion(d, item); err != nil {
			t.Fatal(err)
		}
	})
	hs.settle()
	if !strings.Contains(d.buf.String(), `"net/http"`) {
		t.Fatal("completion omitted import")
	}
	for i, value := range []string{`"GET"`, `"https://example.invalid"`, "nil"} {
		if d.snippet == nil || d.snippet.stops[d.snippet.current].number != i+1 {
			t.Fatalf("missing parameter %d", i+1)
		}
		hs.insert(value)
		hs.settle()
		expectSnippetRanges(t, d)
		if hs.a.completion.ed != nil {
			hs.key(0, ui.KeyEscape)
		}
		hs.key(0, ui.KeyTab)
	}
	if d.snippet != nil {
		t.Fatal("final parameter kept session")
	}
	if !strings.Contains(d.buf.String(), `http.NewRequest("GET", "https://example.invalid", nil)`) {
		t.Fatalf("completed %q", d.buf.String())
	}
	if err := os.WriteFile(d.path, []byte(d.buf.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-run", "^$", ".")
	cmd.Dir = hs.root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("completed snippet does not compile: %v\n%s", err, output)
	}
	for range 4 {
		hs.key(ui.Cmd, ui.KeyZ)
	}
	expectText(t, d, source)
}
