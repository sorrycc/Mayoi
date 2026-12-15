package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"mayoi/internal/lsp"
)

func TestNavigationReusesPathAlias(t *testing.T) {
	aliases := []string{"clean"}
	if runtime.GOOS == "windows" {
		aliases = append(aliases, "case", "slashes")
	}

	for _, alias := range aliases {
		t.Run(alias, func(t *testing.T) {
			hs := newHarness(t, true)
			a := hs.a
			a.settings.AutoSave = false
			path := hs.path("Target.txt")
			if err := os.WriteFile(path, []byte("one\ntwo target\n"), 0600); err != nil {
				t.Fatal(err)
			}
			a.openFile(path, true)
			hs.settle()
			ed, tab := a.activeEditor(), a.activeTab()
			ed.edit([2]int{}, textEdit{0, 0, "changed "})
			target := filepath.Dir(path) + string(filepath.Separator) + "." + string(filepath.Separator) + filepath.Base(path)
			switch alias {
			case "case":
				target = strings.ToUpper(path)
			case "slashes":
				target = filepath.ToSlash(path)
			}
			loc := lsp.Location{URI: serverURI(target), Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 4}}}
			a.goToLocation(target, loc)
			hs.settle()
			if a.activeTab() != tab || a.activeEditor() != ed || len(a.docs) != 1 {
				t.Fatal("navigation opened a second document or tab")
			}
			if ed.path != path || !strings.HasPrefix(ed.buf.String(), "changed ") {
				t.Fatal("navigation replaced the path or modified buffer")
			}
			if ed.sel != [2]int{16, 16} {
				t.Fatalf("selection = %v, want the target character", ed.sel)
			}
			a.openFileToSide(target)
			if a.activeEditor() == ed || a.activeEditor().document != ed.document {
				t.Fatal("explicit split did not share the existing document")
			}
			a.dropTab(a.activeTab())
			if len(a.docs) != 1 {
				t.Fatal("closing one view removed the shared document")
			}
		})
	}
}

func TestDocumentLookupKeepsCaseSensitiveFilesDistinct(t *testing.T) {
	paths := []string{"/ssh:host/project/Target.cs", "/wsl:Ubuntu/project/Target.cs"}
	if runtime.GOOS == "windows" {
		paths = append(paths, `\\wsl.localhost\Ubuntu\project\Target.cs`, `\\wsl$\Ubuntu\project\Target.cs`)
	} else {
		paths = append(paths, "/project/Target.cs")
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			doc := &document{path: path}
			a := &app{docs: []*document{doc}}
			col := &column{tabs: []*colTab{{ed: &editor{document: doc}}}}
			other := strings.Replace(path, "Target", "target", 1)
			if a.docIndex(other) >= 0 || col.showingFile(other) >= 0 {
				t.Fatal("distinct case-sensitive file reused the existing document")
			}
		})
	}
}

// A path under \\wsl.localhost or \\wsl$, in either slash, names a
// distribution and a path inside it; no other path does.
func TestWSLShare(t *testing.T) {
	for _, c := range []struct{ in, distro, rpath string }{
		{`\\wsl.localhost\Ubuntu\home\me`, "Ubuntu", "/home/me"},
		{`\\wsl$\Ubuntu-26.04\home\me\`, "Ubuntu-26.04", "/home/me"},
		{`\\WSL.LocalHost\My Distro`, "My Distro", "/"},
		{`//wsl.localhost/Ubuntu/home/me/a b.go`, "Ubuntu", "/home/me/a b.go"},
		{`\\?\UNC\wsl.localhost\Ubuntu\srv\..\home`, "Ubuntu", "/home"},
		{`\\wsl.localhost\`, "", ""},
		{`\\wsl.localhost`, "", ""},
		{`\\wsl.localhostx\Ubuntu\home`, "", ""},
		{`\\server\share\home`, "", ""},
		{`C:\Users\me`, "", ""},
		{"/home/me", "", ""},
		{"/wsl:Ubuntu/home/me", "", ""},
	} {
		distro, rpath, ok := wslShare(c.in)
		if distro != c.distro || rpath != c.rpath || ok != (c.distro != "") {
			t.Errorf("wslShare(%q) = %q, %q, %v", c.in, distro, rpath, ok)
		}
	}
}
