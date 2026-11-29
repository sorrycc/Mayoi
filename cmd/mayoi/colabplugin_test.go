package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Exercise the bundled TS with the editor's picker, process and preview APIs.
// A stand-in CLI keeps this test independent of Google accounts and compute.
func TestColabNotebook(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Colab CLI supports Linux and macOS")
	}
	hs := newHarness(t, false)
	h := withPlugins(hs, nil)
	h.reg.Dirs.Bundled = bundledOf(t, "colab")
	cli := filepath.Join(t.TempDir(), "fake colab")
	script := `#!/bin/sh
case "$1" in
sessions) echo '[?] foreign | Hardware: CPU'; echo '[demo] gpu123 | Hardware: T4';;
exec)
  test "$2 $3 $4 $5 $6" = '-s demo --timeout 0 -f' || exit 7
  test "$PWD" = "$MAYOI_TEST_COLAB_ROOT" || exit 8
  if grep -F 'raise ValueError' "$7" >/dev/null; then
    echo '{"cells":[{"outputs":[{"output_type":"stream","text":["before error"]},{"output_type":"error","ename":"ValueError","evalue":"private detail"}]}]}' > "${7%.ipynb}_output.ipynb"
  else
    grep -F 'print(1)' "$7" >/dev/null || exit 9
    echo '{"cells":[{"outputs":[{"output_type":"stream","text":"1"}]}]}' > "${7%.ipynb}_output.ipynb"
  fi
  ;;
*) exit 10;;
esac
`
	t.Setenv("MAYOI_TEST_COLAB_ROOT", hs.a.root)
	if err := os.WriteFile(cli, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg, err := json.Marshal(map[string]any{"enabled": true, "path": cli})
	if err != nil {
		t.Fatal(err)
	}
	a := hs.a
	a.settings.Prefs.Plugins = map[string]json.RawMessage{"colab": cfg}
	h.syncPrefs()
	h.reg.Load()
	path := hs.path("demo.ipynb")
	if err := os.WriteFile(path, []byte(`{"nbformat":4,"cells":[{"cell_type":"markdown","source":"Title"},{"cell_type":"code","source":["print(1)","\n"]},{"cell_type":"code","source":"raise ValueError()"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a.openFile(path, true)
	hs.settle()
	d := a.activeEditor()
	if documentLanguageName(d.document) != "JSON" || languageOf(d.document) != "jupyter-notebook" {
		t.Fatalf("notebook source language = %s (%s)", documentLanguageName(d.document), languageOf(d.document))
	}
	if icon, _ := fileIcon(a.pal, "demo.ipynb"); icon != iconRows {
		t.Fatal("expected the notebook icon")
	}
	hs.until("Colab notebook preview", func() bool {
		return d.preview != nil && d.preview.plugin != nil && d.preview.plugin.tree != nil
	})
	children := d.preview.plugin.tree.Children
	if len(children) != 6 || children[3].Type != "code" || children[3].Text != "print(1)\n" {
		t.Fatalf("unexpected notebook cells: %+v", children)
	}
	a.openText(func() { a.openFile(path, true) })
	if d.preview != nil {
		t.Fatal("source navigation should reveal notebook JSON")
	}
	other := newHarness(t, true).a
	apps := []*app{a, other}
	h.apps = func() []*app { return apps }
	origin := a.pluginContext("command", d.document)
	go func() { _, _ = h.reg.RunWithContext("colab.runCell", nil, origin) }()
	hs.until("Colab session picker", func() bool { return a.pluginPick.open })
	if len(a.pluginPick.items) != 1 || a.pluginPick.items[0].Label != "demo" {
		t.Fatalf("session choices = %+v", a.pluginPick.items)
	}
	apps = []*app{other, a}
	a.closePluginPicker(0)
	hs.until("Colab code cell picker", func() bool { return a.pluginPick.open })
	if len(a.pluginPick.items) != 2 || a.pluginPick.items[0].Label != "Cell 2" {
		t.Fatalf("cell choices = %+v", a.pluginPick.items)
	}
	a.closePluginPicker(0)
	hs.until("the selected cell's output", func() bool {
		e := a.activeEditor()
		return e != nil && e != d && e.buf.String() == "1"
	})
	go func() { _, _ = h.reg.RunWithContext("colab.runCell", nil, origin) }()
	hs.until("pick a second cell on the remembered session", func() bool { return a.pluginPick.open })
	a.closePluginPicker(1)
	hs.until("partial output and sanitized kernel error", func() bool {
		e := a.activeEditor()
		return e != nil && e.buf.String() == "before error\nCell failed: ValueError"
	})
}
