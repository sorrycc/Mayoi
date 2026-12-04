package main

import "testing"

func TestFormatOnSaveOverrides(t *testing.T) {
	for _, tc := range []struct {
		name      string
		settings  map[string]bool
		formatted bool
	}{
		{name: "default"},
		{name: "wildcard", settings: map[string]bool{"*": true}, formatted: true},
		{name: "language", settings: map[string]bool{"markdown": true}, formatted: true},
		{name: "languageOff", settings: map[string]bool{"markdown": false}},
		{name: "languageOffOverridesWildcard", settings: map[string]bool{"*": true, "markdown": false}},
		{name: "languageOnOverridesWildcard", settings: map[string]bool{"*": false, "markdown": true}, formatted: true},
		{name: "otherLanguage", settings: map[string]bool{"*": true, "go": false}, formatted: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hs := newHarness(t, false)
			withPlugins(hs, map[string]map[string]string{"lint": {"plugin.json": lintPlugin, "main.ts": lintMain}})
			a := hs.a
			a.settings.AutoSave = false
			a.settings.FormatOnSave = tc.settings
			a.openFile(hs.path("README.md"), true)
			d := a.activeEditor()
			hs.until("the document to load", func() bool { return !d.unread() })
			d.edit([2]int{}, textEdit{0, d.buf.Snapshot().Len(), "editor note\n"})
			want := "editor note\n"
			if tc.formatted {
				want = "EDITOR note\n"
			}
			if got := saveAndRead(t, hs, d); got != want || d.buf.String() != want || d.dirty() {
				t.Fatalf("saved %q, buffer %q, dirty %v; want %q", got, d.buf.String(), d.dirty(), want)
			}
			if !tc.formatted {
				a.formatActive()
				hs.until("manual formatting with format-on-save disabled", func() bool {
					return d.buf.String() == "EDITOR note\n"
				})
			}
		})
	}
}
