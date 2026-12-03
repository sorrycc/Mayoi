package main

import (
	"testing"
	"time"
)

const formatterOriginalText = "note 😀\n"

func formatterResultHarness(t *testing.T, expression string) (*harness, *editor) {
	t.Helper()
	hs := newHarness(t, false)
	hs.a.settings.AutoSave = false
	main := `import { languages } from "mayoi";
languages.registerFormatter("lint.shout", async (doc) => ` + expression + `);`
	withPlugins(hs, map[string]map[string]string{"lint": {"plugin.json": lintPlugin, "main.ts": main}})
	hs.a.openFile(hs.path("README.md"), true)
	d := hs.a.activeEditor()
	hs.until("the document to load", func() bool { return !d.unread() })
	d.edit([2]int{}, textEdit{0, d.buf.Snapshot().Len(), formatterOriginalText})
	return hs, d
}

func TestPluginFormatterEmptyText(t *testing.T) {
	hs, d := formatterResultHarness(t, `""`)
	hs.place(d, 1, len([]rune(formatterOriginalText)))
	selection, steps := d.sel, len(d.hist.undo)
	done := false
	hs.a.format(d, time.Second, false, func() { done = true })
	hs.until("the formatter result", func() bool { return done })
	if d.buf.String() != "" || d.sel != [2]int{} || len(d.hist.undo) != steps+1 {
		t.Fatalf("empty result left %q, selection %v, undo steps %d", d.buf.String(), d.sel, len(d.hist.undo)-steps)
	}
	version := d.buf.Version()
	done = false
	hs.a.format(d, time.Second, false, func() { done = true })
	hs.until("formatting an empty document", func() bool { return done })
	if d.buf.Version() != version || len(d.hist.undo) != steps+1 {
		t.Fatal("formatting an empty document added an edit")
	}
	d.undo()
	if d.buf.String() != formatterOriginalText || d.sel != selection {
		t.Fatalf("undo restored %q, selection %v", d.buf.String(), d.sel)
	}
}

func TestPluginFormatterEmptyTextOnSave(t *testing.T) {
	hs, d := formatterResultHarness(t, `""`)
	hs.a.settings.FormatOnSave = map[string]bool{"markdown": true}
	steps := len(d.hist.undo)
	if got := saveAndRead(t, hs, d); got != "" || d.buf.String() != "" || d.dirty() {
		t.Fatalf("empty formatted save left %q, buffer %q, dirty %v", got, d.buf.String(), d.dirty())
	}
	if len(d.hist.undo) != steps+1 {
		t.Fatalf("empty result added %d undo steps", len(d.hist.undo)-steps)
	}
	d.undo()
	if d.buf.String() != formatterOriginalText || !d.dirty() {
		t.Fatalf("undo restored %q, dirty %v", d.buf.String(), d.dirty())
	}
}

func TestPluginFormatterNoChange(t *testing.T) {
	for _, expression := range []string{"null", "undefined", "[]", "await doc.text()"} {
		t.Run(expression, func(t *testing.T) {
			hs, d := formatterResultHarness(t, expression)
			version, steps := d.buf.Version(), len(d.hist.undo)
			done := false
			hs.a.format(d, time.Second, false, func() { done = true })
			hs.until("the no-change formatter result", func() bool { return done })
			hs.a.settings.FormatOnSave = map[string]bool{"markdown": true}
			if got := saveAndRead(t, hs, d); got != formatterOriginalText || d.buf.Version() != version || len(d.hist.undo) != steps {
				t.Fatalf("no-change result saved %q, version %v, undo steps %d", got, d.buf.Version(), len(d.hist.undo)-steps)
			}
		})
	}
}

func TestPluginFormatterEmptyTextViews(t *testing.T) {
	hs, d := formatterResultHarness(t, `""`)
	hs.a.split(false)
	hs.settle()
	o := hs.a.activeEditor()
	hs.place(o, 2, len([]rune(formatterOriginalText)))
	done := false
	hs.a.format(d, time.Second, false, func() { done = true })
	hs.until("the formatter result", func() bool { return done })
	if o == d || d.buf.String() != "" || o.sel != [2]int{} {
		t.Fatalf("empty result left %q, other view's selection %v", d.buf.String(), o.sel)
	}
	d.undo()
	d.redo()
	if d.buf.String() != "" || !d.dirty() {
		t.Fatalf("redo left %q, dirty %v", d.buf.String(), d.dirty())
	}
}

func TestPluginFormatterEmptyTextUntitled(t *testing.T) {
	hs, _ := formatterResultHarness(t, `""`)
	hs.a.newFile()
	hs.settle()
	d := hs.a.activeEditor()
	d.language = "markdown"
	d.edit(d.sel, textEdit{0, 0, "draft"})
	done := false
	hs.a.format(d, time.Second, false, func() { done = true })
	hs.until("the formatter result", func() bool { return done })
	if d.buf.String() != "" || d.dirty() {
		t.Fatalf("empty result left %q, dirty %v", d.buf.String(), d.dirty())
	}
	d.undo()
	if d.buf.String() != "draft" || !d.dirty() {
		t.Fatalf("undo restored %q, dirty %v", d.buf.String(), d.dirty())
	}
}
