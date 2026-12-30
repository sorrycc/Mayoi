package main

import (
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"mayoi/internal/bg"
	"mayoi/internal/vfs"
	"mayoi/internal/workspace"
)

// renamedWikiLinks has the notes of a vault follow a file renamed or moved
// from to, as Obsidian updates internal links when a file changes name or
// folder. A link is changed only when it named that file: its target is
// swapped while its heading, label and dimensions stay as they were. Notes
// open are edited in their buffer so the change can be undone; the other
// notes are written where they are on disk. Links in fenced code are left.
func (a *app) renamedWikiLinks(from, to string) {
	if from == "" || to == "" || strings.EqualFold(filepath.Clean(from), filepath.Clean(to)) {
		return
	}
	workspaceRoot := ""
	if a.root != "" || a.window != nil {
		workspaceRoot = a.folder()
	}
	root := markdownRoot(from, workspaceRoot)
	if root == "" {
		return
	}

	open := map[string]bool{}
	for _, doc := range a.docs {
		if doc == nil || !isMarkdownPath(doc.path) {
			continue
		}
		open[pathKey(doc.path)] = true
		d := doc.main()
		if d == nil && len(doc.views) > 0 {
			d = doc.views[0]
		}
		if d == nil {
			continue
		}
		a.queueEdit(d, func(d *editor) {
			edits := wikiRenameEdits(d.buf.Snapshot().String(), root, doc.path, from, to)
			if len(edits) > 0 {
				d.edit(d.sel, edits...)
			}
		})
	}

	bg.Go(func() {
		defer recoverCrash()
		rewriteWikiLinksOnDisk(root, open, from, to)
	})
}

// rewriteWikiLinksOnDisk renames the links of the Markdown files under root
// that are not open, skipping the paths in skip. It runs off the UI thread.
func rewriteWikiLinksOnDisk(root string, skip map[string]bool, from, to string) {
	for _, rel := range workspace.Walk(root) {
		if !isMarkdownPath(rel) {
			continue
		}
		file := filepath.Join(root, filepath.FromSlash(rel))
		if skip[pathKey(file)] {
			continue
		}
		data, err := vfs.ReadFile(file)
		if err != nil {
			continue
		}
		edits := wikiRenameEdits(string(data), root, file, from, to)
		if len(edits) == 0 {
			continue
		}
		mode := os.FileMode(0o644)
		if info, err := vfs.Stat(file); err == nil {
			mode = info.Mode().Perm()
		}
		vfs.WriteFile(file, []byte(applyWikiEdits(string(data), edits)), mode)
	}
}

// pathKey is the form paths are compared by when a note might be open: case
// does not tell files apart on every disk, and cleaning keeps one path.
func pathKey(path string) string {
	return strings.ToLower(filepath.Clean(path))
}

// wikiRenameEdits finds the wiki links of src, the note at path, that named
// the file at from and makes the edits that name the file at to instead.
// Offsets are in runes, as the editor's buffer takes them.
func wikiRenameEdits(src, root, path, from, to string) []textEdit {
	var edits []textEdit
	at := 0
	fence := byte(0)
	for _, line := range strings.SplitAfter(src, "\n") {
		if c, isFence := wikiFenceOf(line); isFence {
			if fence == 0 {
				fence = c
				at += utf8.RuneCountInString(line)
				continue
			}
			if fence == c {
				fence = 0
			}
			at += utf8.RuneCountInString(line)
			continue
		}
		if fence == 0 {
			for i := 0; i < len(line); {
				if line[i] == '[' || line[i] == '!' {
					if l, n := wikiLinkAt(line[i:]); n > 0 {
						if target, ok := wikiRenamedTarget(root, path, l.target, from, to); ok {
							if e := wikiTargetEdit(line[i:i+n], l, target, at+utf8.RuneCountInString(line[:i])); e != nil {
								edits = append(edits, *e)
							}
						}
						i += n
						continue
					}
				}
				_, size := utf8.DecodeRuneInString(line[i:])
				i += size
			}
		}
		at += utf8.RuneCountInString(line)
	}
	return edits
}

// wikiFenceOf reports the delimiter of a line that opens or closes a fenced
// code block, and whether it is one. Only the fence, with up to three spaces
// before or after, counts as a delimiter.
func wikiFenceOf(line string) (byte, bool) {
	trimmed := strings.TrimSpace(strings.TrimRight(line, "\r\n"))
	if len(trimmed) < 3 || (trimmed[0] != '`' && trimmed[0] != '~') {
		return 0, false
	}
	c := trimmed[0]
	n := 0
	for n < len(trimmed) && trimmed[n] == c {
		n++
	}
	if n < 3 {
		return 0, false
	}
	return c, true
}

// wikiRenamedTarget is the target to write in the note at path for a link of
// the old target that named the file at from, once that file is at to. The
// link keeps the shape it had: a name, a path from the note, or a path from
// the vault root. Its extension is kept too. The bool is false when the link
// named some other file.
func wikiRenamedTarget(root, path, target, from, to string) (string, bool) {
	if target == "" || from == "" || to == "" || strings.ContainsAny(target, "[]\r\n") {
		return "", false
	}
	hadExt := filepath.Ext(target) != ""
	names := []string{target + ".md"}
	if hadExt {
		names = []string{target, target + ".md"}
	}
	fromNote, noteErr := filepath.Rel(filepath.Dir(path), from)
	fromRoot, rootErr := filepath.Rel(root, from)
	for _, name := range names {
		want := strings.ToLower(pathpkg.Clean(filepath.ToSlash(name)))
		// A path from the note to the file, or from the vault root.
		if noteErr == nil && want == strings.ToLower(filepath.ToSlash(fromNote)) {
			return wikiRelTarget(filepath.Dir(path), to, hadExt), true
		}
		if rootErr == nil && want == strings.ToLower(filepath.ToSlash(fromRoot)) {
			return wikiRelTarget(root, to, hadExt), true
		}
		// Obsidian also finds a file by a suffix of its path: a short name
		// like old.png finds assets/old.png. Such a link keeps its short
		// name, or gets the new full path if it had directories of its own.
		if noteErr == nil {
			if from := strings.ToLower(filepath.ToSlash(fromNote)); wikiPathSuffix(from, want) {
				return wikiTailTarget(filepath.Dir(path), to, want, hadExt), true
			}
		}
		if rootErr == nil {
			if from := strings.ToLower(filepath.ToSlash(fromRoot)); wikiPathSuffix(from, want) {
				return wikiTailTarget(root, to, want, hadExt), true
			}
		}
		// A path under the file or folder renamed, as folder/note.md when a
		// folder moves: the rest of the path is kept under the new name.
		if noteErr == nil {
			if dir := strings.ToLower(filepath.ToSlash(fromNote)); strings.HasPrefix(want, dir+"/") {
				return wikiUnderTarget(filepath.Dir(path), to, want[len(dir)+1:], hadExt), true
			}
		}
		if rootErr == nil {
			if dir := strings.ToLower(filepath.ToSlash(fromRoot)); strings.HasPrefix(want, dir+"/") {
				return wikiUnderTarget(root, to, want[len(dir)+1:], hadExt), true
			}
		}
	}
	return "", false
}

// wikiPathSuffix reports whether want names from by a suffix of its path,
// as a link of just old.png names the file at assets/old.png.
func wikiPathSuffix(from, want string) bool {
	return from == want || strings.HasSuffix(from, "/"+want)
}

// wikiTailTarget is the new target of a link that found the file by a suffix
// of its path. A bare name stays bare; a longer path becomes the new path
// from base, which resolves without depending on the old directory.
func wikiTailTarget(base, to, want string, hadExt bool) string {
	if pathpkg.Dir(want) == "." {
		return wikiDropMD(filepath.ToSlash(filepath.Base(to)), hadExt)
	}
	return wikiRelTarget(base, to, hadExt)
}

// wikiDropMD drops the .md a link left out of a name without an extension.
func wikiDropMD(name string, hadExt bool) string {
	if hadExt {
		return name
	}
	return strings.TrimSuffix(name, ".md")
}

// wikiRelTarget is the path from base to the file at to, with a .md left off
// when the old link had no extension.
func wikiRelTarget(base, to string, hadExt bool) string {
	rel, err := filepath.Rel(base, to)
	if err != nil {
		rel = filepath.Base(to)
	}
	rel = filepath.ToSlash(rel)
	return wikiDropMD(rel, hadExt)
}

// wikiUnderTarget is the new target of a link that named a path below what
// was renamed: the rest of that path is kept under the new location.
func wikiUnderTarget(base, to, rest string, hadExt bool) string {
	dir := wikiRelTarget(base, to, true)
	if rest == "" {
		return wikiDropMD(dir, hadExt)
	}
	if dir == "." {
		return wikiDropMD(rest, hadExt)
	}
	return wikiDropMD(pathpkg.Join(dir, rest), hadExt)
}

// wikiTargetEdit replaces just the target of the raw wiki link, whose parse
// is l, at the rune offset at of raw in its note. The heading after # and the
// label after |, which may hold a picture's size, are left untouched.
func wikiTargetEdit(raw string, l wikiLink, target string, at int) *textEdit {
	bodyAt := 2
	if strings.HasPrefix(raw, "!") {
		bodyAt = 3
	}
	if l.target == "" || len(raw) <= bodyAt+2 {
		return nil
	}
	body := raw[bodyAt : len(raw)-2]
	i := strings.Index(strings.ToLower(body), strings.ToLower(l.target))
	if i < 0 {
		return nil
	}
	start := at + utf8.RuneCountInString(raw[:bodyAt+i])
	end := start + utf8.RuneCountInString(l.target)
	return &textEdit{start: start, end: end, text: target}
}

// applyWikiEdits makes edits, whose offsets are in runes, in src. It is used
// for notes that are not open, which have no editor to edit them.
func applyWikiEdits(src string, edits []textEdit) string {
	if len(edits) == 0 {
		return src
	}
	sortEdits(edits)
	r := []rune(src)
	for _, e := range edits {
		start := min(max(e.start, 0), len(r))
		end := min(max(e.end, start), len(r))
		next := make([]rune, 0, start+utf8.RuneCountInString(e.text)+len(r)-end)
		next = append(next, r[:start]...)
		next = append(next, []rune(e.text)...)
		next = append(next, r[end:]...)
		r = next
	}
	return string(r)
}
