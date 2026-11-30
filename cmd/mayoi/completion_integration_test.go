package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Opt in with an installed gopls; this workspace has no external dependencies.
func TestCompletionGopls(t *testing.T) {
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
	if err := os.MkdirAll(hs.path("httpx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hs.path("httpx/httpx.go"), []byte("package httpx\n\nimport _ \"net/http/httptest\"\n\nfunc New() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testCompletionGoplsMembers(t, hs)
	testCompletionGoplsPackages(t, hs)
}

func testCompletionGoplsMembers(t *testing.T, hs *harness) {
	t.Helper()
	source := "package main\n\nimport \"net/http\"\n\nfunc main() {\n\t_ = http\n}\n"
	if err := os.WriteFile(hs.path("main.go"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	hs.a.openFile(hs.path("main.go"), true)
	d := hs.a.activeEditor()
	hs.until("gopls ready", func() bool { return hs.a.lspRunningFor(d.document).live() != nil })
	at := strings.Index(source, "http\n") + 4
	hs.place(d, at, at)
	hs.insert(".")
	hs.until("http members", func() bool { return len(hs.a.completion.items) > 0 })
	for _, name := range []string{"Client", "DefaultClient", "MethodGet", "Get"} {
		found := false
		for _, item := range hs.a.completion.items {
			if item.Label == name {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing http.%s", name)
		}
	}
	t.Logf("http. returned %d members", len(hs.a.completion.items))
	hs.shot("completion-gopls-members")
	for i, item := range hs.a.completion.items {
		if item.Label == "MethodGet" {
			hs.a.completion.sel = i
			break
		}
	}
	hs.key(0, ui.KeyEnter)
	if !strings.Contains(d.buf.String(), "http.MethodGet") {
		t.Fatalf("member completion: %q", d.buf.String())
	}
	if err := os.WriteFile(d.path, []byte(d.buf.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-run", "^$", ".")
	cmd.Dir = hs.root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("completed member does not compile: %v\n%s", err, output)
	}
}

func testCompletionGoplsPackages(t *testing.T, hs *harness) {
	t.Helper()
	testSource := "package main\n\nfunc example() {\n\t_ = \n}\n"
	if err := os.WriteFile(hs.path("main_test.go"), []byte(testSource), 0o644); err != nil {
		t.Fatal(err)
	}
	hs.a.openFile(hs.path("main_test.go"), true)
	d := hs.a.activeEditor()
	at := strings.Index(testSource, "\n}")
	hs.place(d, at, at)
	hs.insert("htt")
	hs.until("package suggestions", func() bool { return len(hs.a.completion.items) > 0 })
	for _, name := range []string{"http", "httpx", "httptest"} {
		found := false
		for _, item := range hs.a.completion.items {
			if item.Label == name {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing package %s: %+v", name, hs.a.completion.items)
		}
	}
	hs.shot("completion-gopls-packages")
	for i, item := range hs.a.completion.items {
		if item.Label == "httptest" {
			hs.a.completion.sel = i
			break
		}
	}
	hs.key(0, ui.KeyEnter)
	if !strings.Contains(d.buf.String(), `"net/http/httptest"`) || !strings.Contains(d.buf.String(), "_ = httptest") {
		t.Fatalf("package completion: %q", d.buf.String())
	}
	hs.insert(".NewRecorder()")
	if err := os.WriteFile(d.path, []byte(d.buf.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-run", "^$", ".")
	cmd.Dir = hs.root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("completed package does not compile: %v\n%s", err, output)
	}
}
