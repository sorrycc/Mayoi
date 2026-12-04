package main

import (
	"encoding/json"
	"go/format"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// diffSaveHarness opens a tracked file's unstaged changes in a diff and types a space into it.
func diffSaveHarness(t *testing.T, hs *harness, name, text string) (*diffView, *diffEdit) {
	t.Helper()
	git := hs.gitRepo()
	path := hs.path(name)
	if err := os.WriteFile(path, []byte("original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", name)
	git("commit", "-qm", "original")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	hs.settleGit()
	hs.a.showChanges(diffTarget{path: path, base: diffIndex}, true)
	v := hs.a.activeTab().diff
	hs.settleDiff(v)
	e := diffEditOf(t, hs, v, path, 0)
	hs.settle()
	hs.tt.Type(" ")
	hs.settle()
	return v, e
}

func TestDiffEditPlatformSave(t *testing.T) {
	for _, goos := range []string{"darwin", "windows", "linux"} {
		t.Run(goos, func(t *testing.T) {
			onOS(t, goos)
			previous := ui.Cmd
			ui.Cmd = ui.Ctrl
			if goos == "darwin" {
				ui.Cmd = ui.Super
			}
			t.Cleanup(func() { ui.Cmd = previous })
			for _, save := range []string{"shortcut", "menu", "afterAutoSave"} {
				t.Run(save, func(t *testing.T) {
					hs := withFakeServer(t)
					a := hs.a
					a.settings.AutoSave = save == "afterAutoSave"
					a.settings.FormatOnSave = map[string]bool{"fake": true}
					v, e := diffSaveHarness(t, hs, "save.fake", "changed\n")
					serverUp(hs)
					before, selection := e.doc.buf.String(), e.ed.sel
					if a.settings.AutoSave {
						a.autoSaveDoc(e.doc)
						hs.until("the automatic save", func() bool { return !e.doc.dirty() })
					}
					switch {
					case goos == "darwin":
						// The tester has no native menu bar; Command+S and menu clicks use this callback.
						menu := a.menu(false, func(id string, _ *mygo.Window) { a.run(id) })
						item := barItem(t, menu, "File", "Save")
						if item.Accelerator != "CmdOrCtrl+S" {
							t.Fatalf("Save has accelerator %q", item.Accelerator)
						}
						item.Click(item, nil)
					case save == "menu":
						if err := hs.tt.Click("Menu"); err != nil {
							t.Fatal(err)
						}
						if err := hs.tt.ChooseMenuItem("File", "Save"); err != nil {
							t.Fatal(err)
						}
					default:
						hs.tt.Key(ui.Ctrl, ui.KeyS)
					}
					hs.settle()
					hs.until("the platform save to finish", func() bool { return e.doc.sync == syncIdle })
					want := "// formatted\n" + before
					if data, err := os.ReadFile(e.doc.path); err != nil || string(data) != want || e.doc.buf.String() != want {
						t.Fatalf("saved %q, buffer %q, error %v; want exactly one formatting result %q", data, e.doc.buf.String(), err, want)
					}
					if e.doc.dirty() {
						t.Fatal("the platform's save did not finish")
					}
					hs.settleDiff(v)
					if a.activeTab().diff != v || e.f.new.text != want {
						t.Fatal("saving left the diff or kept stale text")
					}
					e.ed.undo()
					if e.doc.buf.String() != before || e.ed.sel != selection {
						t.Fatal("undo did not restore the text and selection before formatting")
					}
				})
			}
		})
	}
}

func TestDiffEditFormatOnSave(t *testing.T) {
	for _, tc := range []struct {
		name    string
		format  bool
		actions bool
		shared  bool
		saveAll bool
	}{
		{name: "actions", actions: true},
		{name: "both", format: true, actions: true},
		{name: "disabled"},
		{name: "sharedEditor", format: true, shared: true},
		{name: "saveAllAfterLeavingEditMode", format: true, saveAll: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hs := withFakeServer(t)
			a := hs.a
			a.settings.AutoSave = false
			a.settings.FormatOnSave = map[string]bool{"fake": tc.format}
			a.settings.OrganizeImportsOnSave = map[string]bool{"fake": tc.actions}
			a.settings.FixAllOnSave = map[string]bool{"fake": tc.actions}
			a.settings.LanguageServers = map[string]json.RawMessage{
				"fake.server": json.RawMessage(`{"initializationOptions":{"sourceActions":true}}`),
			}
			plugins.syncPrefs()
			v, e := diffSaveHarness(t, hs, "save.fake", actionText)
			serverUp(hs)
			if tc.shared {
				a.openFile(e.doc.path, false)
				hs.settle()
				a.showChanges(diffTarget{path: e.doc.path, base: diffIndex}, true)
				hs.settleDiff(v)
			}
			before, selection := e.doc.buf.String(), e.ed.sel
			if tc.saveAll {
				a.endDiffEdit(v)
				a.newFile()
				hs.settle()
				a.saveAll()
			} else {
				a.saveDoc(e.doc, nil)
			}
			hs.until("the diff document to save", func() bool { return e.doc.sync == syncIdle && !e.doc.dirty() })
			want := before
			if tc.actions {
				want = "// organized\n" + strings.ReplaceAll(want, "bad", "good")
			}
			if tc.format {
				want = "// formatted\n" + want
			}
			if data, err := os.ReadFile(e.doc.path); err != nil || string(data) != want || e.doc.buf.String() != want {
				t.Fatalf("saved %q, buffer %q, error %v; want %q", data, e.doc.buf.String(), err, want)
			}
			if tc.saveAll {
				a.showChanges(diffTarget{path: e.doc.path, base: diffIndex}, true)
			}
			hs.settleDiff(v)
			if e.f.new.text != want {
				t.Fatalf("diff shows stale text: %q", e.f.new.text)
			}
			if tc.format && !tc.actions {
				e.ed.undo()
				if e.doc.buf.String() != before || e.ed.sel != selection {
					t.Fatalf("undo restored %q, selection %v; want %q, %v", e.doc.buf.String(), e.ed.sel, before, selection)
				}
			}
		})
	}
}

func TestDiffEditPluginFormatOnSave(t *testing.T) {
	hs := newHarness(t, false)
	withPlugins(hs, map[string]map[string]string{"lint": {"plugin.json": lintPlugin, "main.ts": lintMain}})
	hs.a.settings.AutoSave = false
	hs.a.settings.FormatOnSave = map[string]bool{"markdown": true}
	_, e := diffSaveHarness(t, hs, "README.md", "editor note\n")
	const want = " EDITOR note\n"
	if got := saveAndRead(t, hs, e.ed); got != want || e.doc.buf.String() != want || e.doc.dirty() {
		t.Fatalf("saved %q, buffer %q, dirty %v; want %q", got, e.doc.buf.String(), e.doc.dirty(), want)
	}
}

func TestDiffEditFormatOnSaveGopls(t *testing.T) {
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
	a := hs.a
	a.settings.AutoSave = false
	a.settings.FormatOnSave = map[string]bool{"go": true}
	manifest, _ := json.Marshal(map[string]any{
		"name": "gopls-test",
		"contributes": map[string]any{
			"languageServers": []any{map[string]any{
				"id":        "gopls-test.server",
				"languages": []string{"go"},
				"command":   gopls,
			}},
		},
	})
	withPlugins(hs, map[string]map[string]string{"gopls-test": {"plugin.json": string(manifest)}})
	t.Cleanup(stopServers)
	if err := os.WriteFile(hs.path("go.mod"), []byte("module example.com/diffformat\n\ngo 1.27.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	v, e := diffSaveHarness(t, hs, "main.go", "package main\n\n\nfunc main()  { println(\"changed\") }\n")
	hs.until("gopls to open the diff document", func() bool {
		s := a.lspRunningFor(e.doc)
		return s.live() != nil && s.live().IsOpen(serverURI(e.doc.path))
	})
	before := e.doc.buf.String()
	want, err := format.Source([]byte(before))
	if err != nil {
		t.Fatal(err)
	}
	if got := saveAndRead(t, hs, e.ed); got != string(want) || e.doc.buf.String() != string(want) || e.doc.dirty() {
		t.Fatalf("saved %q, buffer %q, dirty %v; want %q", got, e.doc.buf.String(), e.doc.dirty(), want)
	}
	hs.settleDiff(v)
	if e.f.new.text != string(want) {
		t.Fatalf("diff shows stale text: %q", e.f.new.text)
	}
	version := e.doc.buf.Version()
	if got := saveAndRead(t, hs, e.ed); got != string(want) || e.doc.buf.Version() != version {
		t.Fatal("repeated save changed formatted text")
	}
	e.ed.undo()
	if e.doc.buf.String() != before {
		t.Fatalf("undo did not restore the unformatted text: %q", e.doc.buf.String())
	}
}
