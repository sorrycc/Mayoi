package main

import (
	"os"
	"slices"
	"testing"

	"mayoi/locales"

	"github.com/egoist/mygo/ui"
)

// A plugin command in editor/context shows in the editor's right-click
// menu, and the area keeps its own editing items beside it.
func TestPluginEditorContextMenu(t *testing.T) {
	hs, d := editHarness(t, "menu.go", "package main\n")
	withPlugins(hs, map[string]map[string]string{
		"menu": {
			"plugin.json": `{"name":"menu","main":"main.ts","contributes":{
  "commands":[{"id":"menu.editor","title":"Editor Command"}],
  "menus":{"editor/context":[{"command":"menu.editor"}]}
}}`,
			"main.ts": `import { commands, workspace } from "mayoi";
commands.register("menu.editor", () => workspace.writeFile("ran.txt", "yes"));
`,
		},
	})
	hs.settle()

	area, ok := hs.tt.Find(locales.EditorLabel(d.name()))
	if !ok {
		t.Fatal("no editor area")
	}
	hs.tt.RightClickAt(ui.Point{X: area.X + d.gutterW + 60, Y: area.Y + editorPadY + hs.a.font.lineH/2})
	menu := hs.tt.Menu()
	if !slices.Contains(menu, "Editor Command") {
		t.Fatalf("menu %q has no plugin command", menu)
	}
	for _, label := range []string{"Cut", "Copy", "Paste", "Select All"} {
		if !slices.Contains(menu, label) {
			t.Errorf("menu %q has no %s", menu, label)
		}
	}

	if err := hs.tt.ChooseMenuItem("Editor Command"); err != nil {
		t.Fatal(err)
	}
	hs.until("plugin command", func() bool {
		data, err := os.ReadFile(hs.path("ran.txt"))
		return err == nil && string(data) == "yes"
	})
}
