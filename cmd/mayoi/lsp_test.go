package main

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"mayoi/internal/lsp"
	"mayoi/internal/lsp/lsptest"
	"mayoi/locales"
)

// The test binary is a fake language server when asked, for the plugins'
// language servers: one that answers, one that quits as it starts, with
// an error or without, or one that never answers.
func init() {
	switch os.Getenv("MAYOI_FAKE_LSP") {
	case "1":
		lsptest.Serve(os.Stdin, os.Stdout)
		os.Exit(0)
	case "crash":
		os.Exit(3)
	case "quit":
		os.Exit(0)
	case "hang":
		io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
}

func TestLanguageServer(t *testing.T) {
	t.Setenv("MAYOI_FAKE_LSP", "1")
	manifest, _ := json.Marshal(map[string]any{
		"name": "fake",
		"contributes": map[string]any{
			"languages":       []any{map[string]any{"id": "fake", "extensions": []string{".fake"}}},
			"languageServers": []any{map[string]any{"id": "fake.server", "languages": []string{"fake"}, "command": os.Args[0], "args": []string{"-test.run=^$"}}},
		},
	})
	hs := newHarness(t, false)
	h := withPlugins(hs, map[string]map[string]string{"fake": {"plugin.json": string(manifest)}})
	t.Cleanup(stopServers)
	a := hs.a
	path := hs.path("a.fake")
	os.WriteFile(path, []byte("fine\nso bad\n"), 0o644)
	a.openFile(path, true)
	// Started as a process, which a busy machine takes its time with.
	hs.until("the server's diagnostics", func() bool { return len(h.diagnosticsOf(path)) == 1 })
	dg := h.diagnosticsOf(path)[0]
	if dg.Severity != "error" || dg.Message != "bad word" || dg.Range.Start.Line != 1 || dg.Range.Start.Character != 3 {
		t.Fatalf("diagnostic = %+v", dg)
	}
	d := a.activeEditor()
	// An edit goes to the server, which finds nothing bad now.
	a.queueEdit(d, func(d *editor) { d.edit([2]int{0, 0}, textEdit{8, 11, "good"}) })
	hs.until("the edit's diagnostics", func() bool { return len(h.diagnosticsOf(path)) == 0 })

	a.showHover()
	hs.until("the hover", func() bool { return a.hover != nil })
	if !strings.Contains(a.hover.tree.Text, "**hello**") {
		t.Fatalf("hover = %q", a.hover.tree.Text)
	}
	a.hover = nil

	hs.place(d, 2, 2)
	a.complete()
	hs.until("the completions", func() bool { return len(a.completion.items) > 0 })
	if a.completion.items[0].Label != "println" {
		t.Fatalf("completions = %+v", a.completion.items)
	}
	a.chooseCompletion(0)
	hs.settle()
	if got := d.buf.String(); !strings.HasPrefix(got, "println()ne\n") {
		t.Fatalf("after the completion: %q", got)
	}

	// Format Document, with no plugin formatter, asks the server.
	a.formatActive()
	hs.until("the formatting", func() bool { return strings.HasPrefix(d.buf.String(), "// formatted\n") })

	// A server may return a different spelling of an already-open path.
	target := filepath.Dir(path) + string(filepath.Separator) + "." + string(filepath.Separator) + filepath.Base(path)
	if runtime.GOOS == "windows" {
		target = strings.ToUpper(path)
	}
	a.goToLocation(target, lsp.Location{URI: serverURI(target)})
	hs.settle()
	if a.activeEditor() != d || len(a.docs) != 1 {
		t.Fatal("server navigation duplicated the open document")
	}
	c := a.lspRunningFor(d.document).live()
	if !c.IsOpen(serverURI(path)) || c.IsOpen(serverURI(target)) {
		t.Fatal("path alias changed the LSP document identity")
	}
	a.openFileToSide(target)
	hs.settle()
	a.dropTab(a.activeTab())
	hs.settle()
	if !c.IsOpen(serverURI(path)) {
		t.Fatal("closing a shared view closed the LSP document")
	}
	a.dropTab(a.editorTabs()[0])
	hs.settle()
	if c.IsOpen(serverURI(path)) {
		t.Fatal("closing the last view left the LSP document open")
	}
}

// A server whose command is missing starts once it is installed, as a
// document of its language opens a while after; it tries only so often,
// until its plugin is reloaded, and tells of each failure once.
func TestLanguageServerRetry(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("MAYOI_FAKE_LSP", "1")
	old := lspRetryPause
	lspRetryPause = 0
	t.Cleanup(func() { lspRetryPause = old })
	manifest, _ := json.Marshal(map[string]any{
		"name": "fake",
		"contributes": map[string]any{
			"languages":       []any{map[string]any{"id": "fake", "extensions": []string{".fake"}}},
			"languageServers": []any{map[string]any{"id": "fake.server", "languages": []string{"fake"}, "command": "mayoi-fake-lsp.exe", "args": []string{"-test.run=^$"}}},
		},
	})
	hs := newHarness(t, false)
	h := withPlugins(hs, map[string]map[string]string{"fake": {"plugin.json": string(manifest)}})
	t.Cleanup(stopServers)
	a := hs.a
	server := func() *lspServer {
		lspServers.Lock()
		defer lspServers.Unlock()
		return lspServers.m[a.root+"\x00fake.server"]
	}
	failed := func(starts int) {
		t.Helper()
		hs.until("the failed start", func() bool {
			s := server()
			return s != nil && s.starts == starts && s.state() == lspFailed
		})
		hs.settle()
		if a.fails != starts {
			t.Fatalf("after %d failed starts, %d failures told", starts, a.fails)
		}
	}
	open := func(name string) string {
		path := hs.path(name)
		os.WriteFile(path, []byte("so bad\n"), 0o644)
		a.openFile(path, true)
		hs.settle()
		return path
	}
	open("a.fake")
	failed(1)
	// Editing does not start it again, nor does asking it for completions.
	d := a.activeEditor()
	a.queueEdit(d, func(d *editor) { d.edit([2]int{0, 0}, textEdit{0, 0, "x"}) })
	a.complete()
	hs.settle()
	if s := server(); s.starts != 1 {
		t.Fatalf("starts after an edit = %d", s.starts)
	}
	open("b.fake")
	failed(2)
	open("c.fake")
	failed(3)
	// No more, however many open.
	open("d.fake")
	hs.settle()
	if s := server(); s.starts != maxServerStarts || a.fails != maxServerStarts {
		t.Fatalf("past the cap: starts %d, failures told %d", s.starts, a.fails)
	}

	// Installed, then the plugin reloaded: the open documents' server starts.
	// The executable suffix lets Windows find it on PATH too.
	if err := os.Symlink(os.Args[0], filepath.Join(bin, "mayoi-fake-lsp.exe")); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("mayoi-fake-lsp.exe"); err != nil {
		t.Fatal(err)
	}
	h.reloadAll()
	path := hs.path("a.fake")
	hs.until("the server's diagnostics", func() bool { return len(h.diagnosticsOf(path)) == 1 })
	if s := server(); s.starts != 1 || s.state() != lspRunning {
		t.Fatalf("after the reload: starts %d, state %d", s.starts, s.state())
	}
}

// A failed server starts again as a document of its language opens, the
// command installed meanwhile, without a reload.
func TestLanguageServerRetryOnOpen(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("MAYOI_FAKE_LSP", "1")
	old := lspRetryPause
	lspRetryPause = 0
	t.Cleanup(func() { lspRetryPause = old })
	manifest, _ := json.Marshal(map[string]any{
		"name": "fake",
		"contributes": map[string]any{
			"languages":       []any{map[string]any{"id": "fake", "extensions": []string{".fake"}}},
			"languageServers": []any{map[string]any{"id": "fake.server", "languages": []string{"fake"}, "command": "mayoi-fake-lsp.exe", "args": []string{"-test.run=^$"}}},
		},
	})
	hs := newHarness(t, false)
	h := withPlugins(hs, map[string]map[string]string{"fake": {"plugin.json": string(manifest)}})
	t.Cleanup(stopServers)
	a := hs.a
	os.WriteFile(hs.path("a.fake"), []byte("so bad\n"), 0o644)
	a.openFile(hs.path("a.fake"), true)
	hs.until("the failed start", func() bool { return a.fails == 1 })
	if err := os.Symlink(os.Args[0], filepath.Join(bin, "mayoi-fake-lsp.exe")); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("mayoi-fake-lsp.exe"); err != nil {
		t.Fatal(err)
	}
	path := hs.path("b.fake")
	os.WriteFile(path, []byte("so bad\n"), 0o644)
	a.openFile(path, true)
	hs.until("the server's diagnostics", func() bool { return len(h.diagnosticsOf(path)) == 1 })
}

// fakeServerHarness is a harness with the fake server of .fake files.
func fakeServerHarness(t *testing.T) (*harness, *pluginHost) {
	manifest, _ := json.Marshal(map[string]any{
		"name": "fake",
		"contributes": map[string]any{
			"languages":       []any{map[string]any{"id": "fake", "extensions": []string{".fake"}}},
			"languageServers": []any{map[string]any{"id": "fake.server", "languages": []string{"fake"}, "command": os.Args[0], "args": []string{"-test.run=^$"}}},
		},
	})
	hs := newHarness(t, false)
	h := withPlugins(hs, map[string]map[string]string{"fake": {"plugin.json": string(manifest)}})
	t.Cleanup(stopServers)
	return hs, h
}

// fakeServerOf is the fake server of root, nil for none.
func fakeServerOf(root string) *lspServer { return serverOf(serverKey(root, "fake.server")) }

// stopped waits for a server's process to end.
func stopped(t *testing.T, s *lspServer) {
	t.Helper()
	select {
	case <-s.ready:
	case <-time.After(10 * time.Second):
		t.Fatal("the server did not stop starting")
	}
	if s.client == nil {
		return
	}
	select {
	case <-s.client.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the server's process is still running")
	}
}

// A folder's server stops once no project has it open: kept while one
// does, or while closing it is cancelled, and started afresh as it opens
// again.
func TestLanguageServerStopsWithItsFolder(t *testing.T) {
	t.Setenv("MAYOI_FAKE_LSP", "1")
	hs, h := fakeServerHarness(t)
	a := hs.a
	root := a.root
	path := hs.path("a.fake")
	os.WriteFile(path, []byte("so bad\n"), 0o644)
	a.openFile(path, true)
	hs.until("the server's diagnostics", func() bool { return len(h.diagnosticsOf(path)) == 1 })
	s := fakeServerOf(root)

	// A project that still has the folder keeps it.
	releaseServers(root)
	if fakeServerOf(root) != s || s.state() != lspRunning {
		t.Fatal("a folder still open lost its server")
	}

	// Leaving the folder with changes, then keeping them, keeps it.
	a.settings.AutoSave = false // the prompt is for files that do not save themselves
	d := a.activeEditor()
	hs.tt.Type("x")
	hs.settle()
	if !d.dirty() {
		t.Fatal("typing left the document unchanged")
	}
	hs.h.choice = 2 // Cancel
	a.switchTo(t.TempDir())
	hs.settle()
	if len(hs.h.asked) == 0 {
		t.Fatal("leaving unsaved changes did not ask")
	}
	if a.root != root || fakeServerOf(root) != s || s.state() != lspRunning {
		t.Fatal("a cancelled switch stopped the server")
	}
	a.saveDoc(d.document, nil)
	hs.settle()

	a.switchTo(t.TempDir())
	hs.settle()
	stopped(t, s)
	if fakeServerOf(root) != nil || len(h.diagnosticsOf(path)) != 0 {
		t.Fatal("the folder left kept its server or its diagnostics")
	}
	hs.settle()
	stoppedNote := locales.LspStoppedOf("fake.server")
	if a.fails != 0 || slices.ContainsFunc(a.notes, func(n note) bool { return n.message == stoppedNote }) {
		t.Fatalf("stopping the server told of it: %d failures, %+v", a.fails, a.notes)
	}

	// Back again, a server of its own.
	a.switchTo(root)
	hs.settle()
	a.openFile(path, true)
	hs.until("the new server's diagnostics", func() bool { return len(h.diagnosticsOf(path)) == 1 })
	if next := fakeServerOf(root); next == s || next.state() != lspRunning {
		t.Fatal("opening the folder again did not start a new server")
	}

	// Closing the folder stops it too.
	next := fakeServerOf(root)
	a.closeFolder()
	hs.settle()
	stopped(t, next)
	if fakeServerOf(root) != nil {
		t.Fatal("the folder closed kept its server")
	}
}

// A server still starting as its folder closes stops without a failure
// told of.
func TestLanguageServerStopsStarting(t *testing.T) {
	t.Setenv("MAYOI_FAKE_LSP", "hang")
	hs, _ := fakeServerHarness(t)
	a := hs.a
	root := a.root
	os.WriteFile(hs.path("a.fake"), []byte("so bad\n"), 0o644)
	a.openFile(hs.path("a.fake"), true)
	hs.settle()
	s := fakeServerOf(root)
	if s == nil || s.state() != lspStarting {
		t.Fatal("the server is not starting")
	}
	a.closeFolder()
	hs.settle()
	stopped(t, s)
	hs.settle()
	if fakeServerOf(root) != nil || a.fails != 0 {
		t.Fatalf("the server closed starting: kept %v, %d failures told", fakeServerOf(root) != nil, a.fails)
	}
}

func TestServerPathOnRemoteLinux(t *testing.T) {
	for _, root := range []string{"/wsl:Ubuntu", "/ssh:linux"} {
		for _, path := range []string{"/home/oss/project/src/common.h", "/usr/include/stdio.h"} {
			if got := serverPath(root+"/home/oss/project", "file://"+path); got != root+path {
				t.Errorf("serverPath(%q, %q) = %q, want %q", root, path, got, root+path)
			}
		}
	}
	// A Windows host's server spells a drive as it likes.
	for _, uri := range []string{"file:///c:/Users/me/a.go", "file:///C%3A/Users/me/a.go"} {
		if got, want := serverPath("/ssh:win/C:/Users/me", uri), "/ssh:win/C:/Users/me/a.go"; got != want {
			t.Errorf("serverPath(%q) = %q, want %q", uri, got, want)
		}
	}
}
