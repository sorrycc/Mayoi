package main

import (
	"path/filepath"
	"time"

	"mayoi/internal/remote"
	"mayoi/internal/vfs"
	"mayoi/locales"
)

// editorPaste takes a paste into an editor, and reports whether it took
// it. MyGo's own paste handles text at the primary selection; this takes
// over for a picture on the clipboard and for text at several selections.
func (a *app) editorPaste(d *editor, text string) bool {
	a.detectPastedLanguage(d.document, text)
	// A picture alone on the clipboard has no text. Keep it beside the note
	// and paste the link that shows it. This comes before the selection
	// count: one selection is the common case, and a picture is pasted at
	// every selection just like text is.
	if text == "" {
		if link := a.markdownPasteImage(d.path); link != "" {
			d.cmds = append(d.cmds, func(d *editor) { a.pasteSpans(d, link) })
			a.invalidate()
			return true
		}
	}
	if len(d.cursors) == 0 || text == "" {
		return false
	}
	d.cmds = append(d.cmds, func(d *editor) { a.pasteSpans(d, text) })
	a.invalidate()
	return true
}

// markdownPasteImage keeps the picture on the clipboard in the folder of
// the note at path, and returns the wiki link that embeds it. MyGo calls a
// text area's OnPaste on the main thread, while the clipboard is still the
// one the paste came from, so the clipboard is read here and not on a
// worker. A picture comes either as image bytes (a screenshot) or as an
// image file copied in the Explorer. An empty return leaves the paste
// alone: there was no picture, or this is not a note that can show one.
func (a *app) markdownPasteImage(path string) string {
	if path == "" || !isMarkdownPath(path) {
		return ""
	}
	if png := a.host.clipboardImage(); len(png) > 0 {
		name := markdownPasteImageName(time.Now())
		file := filepath.Join(filepath.Dir(path), name)
		if _, err := vfs.WriteFile(file, png, 0o644); err != nil {
			a.fail("%s", locales.FailPasteImage(err.Error()))
			return ""
		}
		return "![[" + name + "]]"
	}
	for _, src := range a.clipboardSources() {
		if isImage(src) {
			return a.markdownPasteImageFile(path, src)
		}
	}
	return ""
}

// markdownPasteImageFile links an image file copied to the clipboard. One
// already beside the note needs no copy; one from elsewhere is copied in,
// under a name that does not overwrite what is there, as an Explorer paste
// does. Remote files are left to the Explorer's own paste, which transfers
// them in the background.
func (a *app) markdownPasteImageFile(path, src string) string {
	if remote.Is(path) || remote.Is(src) {
		return ""
	}
	to := src
	if filepath.Dir(src) != filepath.Dir(path) {
		var err error
		if to, err = copyInto(src, filepath.Dir(path)); err != nil {
			a.fail("%s", locales.FailPasteImage(err.Error()))
			return ""
		}
	}
	return "![[" + filepath.Base(to) + "]]"
}

// markdownPasteImageName names a pasted picture after the moment it was
// pasted, down to the nanosecond, so that a second paste never overwrites
// a picture already in the folder.
func markdownPasteImageName(at time.Time) string {
	return "image-" + at.Format("20060102-150405.000000000") + ".png"
}
