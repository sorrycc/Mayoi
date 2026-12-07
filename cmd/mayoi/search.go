package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/bg"
	"mayoi/internal/remote"
	"mayoi/internal/vfs"
	"mayoi/internal/workspace"
	"mayoi/locales"
)

const (
	// maxSearchMatches is the most matches search finds in all the files.
	maxSearchMatches = 20000
	// maxSearchBytes is the size of a file past which search passes it by.
	maxSearchBytes = 4 << 20
	// searchPause is how long after typing stops a search starts.
	searchPause = 150 * time.Millisecond
	// previewBytes is how much of its line a match keeps on either side of
	// it, to show.
	previewBytes = 240
)

// searchMatch is a match of search in a file. Its offsets are of the
// file's text with its lines ended by "\n", as a document holds it.
type searchMatch struct {
	start, end int    // byte offsets in the text
	text       string // the text matched
	line, col  int    // where it starts: its line, and runes into it, from 0
	// pre, hit and post are its line before it, the part of it on its
	// line, and the line after it, as far as they show.
	pre, hit, post string
}

// searchFile is a file search found matches in.
type searchFile struct {
	path    string // absolute
	rel     string // relative to the root, with slashes
	matches []searchMatch
}

// searchRow is a row of the results: a file's header when match is -1,
// else a match of it.
type searchRow struct{ file, match int }

// searchState is the search view of the sidebar: its query, options and
// results.
type searchState struct {
	query, with            string
	include, exclude       string
	matchCase, word, regex bool
	replacing, details     bool

	input ui.Element
	list  listState
	row   int
	// toList moves the keyboard to the results once the list is built,
	// which Focus asks of it.
	toList bool

	// key is the query and options the results are of, or that a search
	// waits to start for; typedAt is when they changed, and waiting is set
	// until the search starts.
	key     string
	typedAt time.Time
	waiting bool
	// re finds the matches of the results, nil for none; gen counts the
	// searches, so that what an old one finds is dropped, and cancel stops
	// the one under way.
	re      *regexp.Regexp
	fold    foldQuery
	gen     int
	cancel  *atomic.Bool
	running bool
	err     string
	files   []*searchFile // by rel
	count   int           // the matches of files
	stopped bool          // the search stopped at maxSearchMatches
	// includes and excludes are the globs of the files to include and to
	// exclude the results are of.
	includes, excludes workspace.Globs
	linkRead           bg.Refresher[folderKey]
	directoryLinks     []string // possible links in the current file index
	linkPaths          *workspace.LinkedSearchPaths
	// seen is the version of each open document's text the results are
	// of, which a document edited searches again.
	seen map[string]uint64
	// watched are the folders of results watched for changes, which the
	// tree does not watch unless they are open in it.
	watched map[string]bool

	collapsed map[string]bool // the files folded, by rel
	// unfolded is when each file unfolded last did, by rel, whose matches
	// fade in.
	unfolded map[string]time.Time
	rows     []searchRow
	// version counts the changes of files and collapsed, and rowsOf is the
	// version rows were made for.
	version, rowsOf int
}

func (a *app) searchFollowsSymlinks() bool {
	return !remote.Is(a.root) && a.prefs().SearchFollowSymlinks
}

// searchKey is what a search's results depend on: the query, options and
// files it looks in.
func (s *searchState) searchKey(followSymlinks bool) string {
	return fmt.Sprintf("%v|%v|%v|%v|%s|%s|%s", s.matchCase, s.word, s.regex, followSymlinks, s.include, s.exclude, s.query)
}

// changed says the results changed, so their rows are made again.
func (s *searchState) changed() { s.version++ }

// showSearch shows search in the sidebar, with the keyboard in its query,
// which becomes the selection's text when it is on one line, and selects
// the query so typing or pasting replaces it.
func (a *app) showSearch(replace bool) {
	s := &a.inFiles
	if d := a.activeEditor(); d != nil {
		snap := d.buf.Snapshot()
		if from, to := min(d.sel[0], d.sel[1]), max(d.sel[0], d.sel[1]); from != to {
			if text := snap.Slice(from, min(to, snap.Len())); !strings.Contains(text, "\n") && len(text) < 200 {
				s.query = text
			}
		}
	}
	s.replacing = s.replacing || replace
	a.window.SidebarClosed, a.window.SidebarView = false, "search"
	a.settings.Changed()
	a.post(func() {
		if in := searchFields[fmt.Sprintf("search-query-%p", &s.query)]; in != nil {
			selectAllIn(in)
		}
	})
}

// searchInFolder shows search with its files to include set to a folder,
// rel to the root, and searches it again for the query.
func (a *app) searchInFolder(rel string) {
	s := &a.inFiles
	s.include, s.details = "/"+rel+"/**", true
	a.showSearch(false)
	if s.query != "" {
		a.startSearch()
	}
}

// resetSearch forgets the results, as for another folder, keeping the
// query to search it again.
func (a *app) resetSearch() {
	s := &a.inFiles
	if s.cancel != nil {
		s.cancel.Store(true)
	}
	s.gen++
	s.key, s.re, s.files, s.count, s.running, s.stopped, s.err = "", nil, nil, 0, false, false, ""
	s.seen, s.watched = nil, nil
	s.directoryLinks, s.linkPaths = nil, nil
	s.linkRead.Invalidate()
	s.changed()
}

// startSearch searches the files of the index for the query, in the
// background, dropping the results of the last search.
func (a *app) startSearch() {
	s := &a.inFiles
	followSymlinks := a.searchFollowsSymlinks()
	s.key, s.waiting = s.searchKey(followSymlinks), false
	if s.cancel != nil {
		s.cancel.Store(true)
	}
	s.gen++
	s.re, s.files, s.count, s.running, s.stopped, s.err = nil, nil, 0, false, false, ""
	s.linkPaths = nil
	s.changed()
	if s.query == "" || a.root == "" {
		return
	}
	re, err := compileQuery(s.query, s.matchCase, s.word, s.regex)
	if err != nil {
		s.err = locales.FindInvalid()
		return
	}
	if a.index == nil {
		a.indexRead.Invalidate()
	}
	a.refreshIndex()
	if a.index == nil {
		// Once the files are listed.
		s.waiting, s.running = true, true
		return
	}
	if followSymlinks && (s.linkRead.Stale() || s.linkRead.Running()) {
		a.refreshSearchLinks()
		s.waiting, s.running = true, true
		return
	}
	s.fold = foldQueryOf(s.query, s.matchCase, s.word, s.regex)
	s.includes, s.excludes = workspace.ParseGlobs(s.include), workspace.ParseGlobs(s.exclude)
	cancel := &atomic.Bool{}
	s.cancel, s.running = cancel, true
	if followSymlinks && len(s.directoryLinks) > 0 {
		root, indexed, candidates := a.root, a.index, s.directoryLinks
		gen, includes, excludes := s.gen, s.includes, s.excludes
		bg.Go(func() {
			defer recoverCrash()
			paths := workspace.SearchFollowingDirectoryLinks(root, indexed, candidates, includes, excludes, cancel.Load)
			if cancel.Load() {
				return
			}
			a.post(func() {
				if s.gen == gen && !cancel.Load() {
					s.linkPaths = paths
					a.runFullSearch(re)
				}
			})
		})
		return
	}
	a.runFullSearch(re)
}

// refreshSearchLinks discovers link candidates once for a file index,
// when a search first needs them.
func (a *app) refreshSearchLinks() {
	s := &a.inFiles
	key := a.folderKey()
	if !s.linkRead.Start(key) {
		return
	}
	indexed := a.index
	bg.Go(func() {
		defer recoverCrash()
		links := workspace.DirectoryLinkCandidates(key.root, indexed)
		a.post(func() {
			if s.linkRead.Done(key) && a.folderKey() == key {
				s.directoryLinks = links
			}
		})
	})
}

func (a *app) runFullSearch(re *regexp.Regexp) {
	s := &a.inFiles
	s.re, s.seen = re, make(map[string]uint64)
	for _, d := range a.docs {
		if d.path != "" && !d.unread() {
			s.seen[d.path] = d.buf.Version()
		}
	}
	texts := make(map[string]string)
	for rel, d := range a.searchDocuments() {
		if !d.unread() && d.dirty() {
			texts[rel] = d.buf.String()
		}
	}
	if s.linkPaths != nil {
		a.runSearch(s.gen, re, s.fold, s.linkPaths.Files, texts, s.cancel, false)
		return
	}
	var rels []string
	for _, rel := range a.index {
		if s.wants(rel) {
			rels = append(rels, rel)
		}
	}
	a.runSearch(s.gen, re, s.fold, rels, texts, s.cancel, false)
}

// wants reports whether search looks in a file, by the files to include
// and to exclude.
func (s *searchState) wants(rel string) bool {
	return (len(s.includes) == 0 || s.includes.Match(rel)) && !s.excludes.Match(rel)
}

// relOf returns a path relative to the root, with slashes, false for a
// path outside it.
func (a *app) relOf(path string) (string, bool) {
	if a.root == "" || path == a.root || !remote.Contains(a.root, path) {
		return "", false
	}
	rel, err := remote.Rel(a.root, path)
	if err != nil {
		return "", false
	}
	return rel, true
}

// searchRel uses the relative path chosen for the results, even when an
// editor or a file watch reaches it through another directory path.
func (a *app) searchRel(path string) (string, bool) {
	rel, ok := a.relOf(path)
	if ok && a.inFiles.linkPaths != nil {
		return a.inFiles.linkPaths.ResultPath(rel)
	}
	return rel, ok
}

func (a *app) searchDocuments() map[string]*document {
	docs := make(map[string]*document)
	for _, d := range a.docs {
		rel, ok := a.searchRel(d.path)
		if !ok {
			continue
		}
		// Use the edited buffer first. If both paths have edits,
		// prefer the open buffer at the path shown in the results.
		old := docs[rel]
		switch {
		case old == nil, old.unread() && !d.unread():
			docs[rel] = d
		case old.unread() != d.unread():
		case d.dirty() && !old.dirty(), d.dirty() == old.dirty() && d.path == remote.Join(a.root, rel):
			docs[rel] = d
		}
	}
	return docs
}

// runSearch looks for re in the files rels, of the text in texts for
// those open, several at a time, and hands what it finds to the main
// thread as it goes. A search again of a few files, partial, gives each
// file it looked in, matches or not, which replace those of the results.
func (a *app) runSearch(gen int, re *regexp.Regexp, fold foldQuery, rels []string, texts map[string]string, cancel *atomic.Bool, partial bool) {
	root := a.root
	if remote.Is(root) {
		var pre *grepQuery
		if !partial {
			s := &a.inFiles
			pre = &grepQuery{s.query, s.matchCase, s.regex}
		}
		go a.searchRemote(gen, root, re, fold, rels, texts, cancel, partial, pre)
		return
	}
	bg.Go(func() {
		defer recoverCrash()
		var (
			mu    sync.Mutex
			batch []*searchFile
			found atomic.Int64
			next  atomic.Int64
			wg    sync.WaitGroup
		)
		flush := func(done bool) {
			mu.Lock()
			b := batch
			batch = nil
			mu.Unlock()
			stopped := found.Load() >= maxSearchMatches
			if len(b) > 0 || done {
				a.post(func() { a.takeResults(gen, b, done && !partial, stopped) })
			}
		}
		for range max(1, min(runtime.GOMAXPROCS(0), 8, len(rels))) {
			wg.Go(func() {
				defer recoverCrash()
				for !cancel.Load() {
					i := int(next.Add(1) - 1)
					if i >= len(rels) {
						return
					}
					limit := maxSearchMatches - int(found.Load())
					if limit <= 0 && !partial {
						cancel.Store(true)
						return
					}
					f := searchFileText(root, rels[i], texts, re, fold, max(limit, 1), partial)
					if f == nil {
						continue
					}
					found.Add(int64(len(f.matches)))
					mu.Lock()
					batch = append(batch, f)
					mu.Unlock()
				}
			})
		}
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		tick := time.NewTicker(60 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				flush(false)
				continue
			case <-done:
			}
			break
		}
		flush(true)
	})
}

// searchFileText finds re in a file, or in its text in texts: nil when
// it finds nothing, unless partial, or when it cannot read the file, as
// one too large or binary. fold, when it is of a query, finds its
// matches as re does, quicker. It may run on any goroutine.
func searchFileText(root, rel string, texts map[string]string, re *regexp.Regexp, fold foldQuery, limit int, partial bool) *searchFile {
	path := remote.Join(root, rel)
	f := &searchFile{path: path, rel: rel}
	text, ok := texts[rel]
	if !ok && !remote.Is(path) {
		text, ok = readSearchText(path)
	}
	if ok {
		locs, folded := fold.matches(text, limit)
		if !folded {
			locs = re.FindAllStringIndex(text, limit)
		}
		f.matches = matchesAt(text, locs)
	}
	if len(f.matches) == 0 && !partial {
		return nil
	}
	return f
}

// readSearchText reads a file's text, its lines ended by "\n", false for
// a file too large, binary, or not to be read. It opens the file once and
// asks the open file for its size, which costs half the system calls of
// a stat by path then a read: most of a search's time.
func readSearchText(path string) (string, bool) {
	// Not to wait on a FIFO, which the index may list through a link.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxSearchBytes {
		return "", false
	}
	data := make([]byte, info.Size())
	n, err := io.ReadFull(f, data)
	if err != nil && err != io.ErrUnexpectedEOF {
		return "", false
	}
	data = data[:n]
	if isBinary(data) {
		return "", false
	}
	if bytes.Contains(data, []byte("\r\n")) {
		data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	}
	return string(data), true
}

// foldQuery is a query ignoring case, which finds its matches without
// regular expressions where it can: Go's ignoring case find no text
// quickly, and most of the files hold no match.
type foldQuery struct {
	needle string // in lower case; "" for a query that does not fold
	words  bool   // whole words, which it leaves to the expression
}

// foldQueryOf returns the foldQuery of a query, of none but one ignoring
// case of ASCII text alone, which folds so simply.
func foldQueryOf(query string, matchCase, word, regex bool) foldQuery {
	if matchCase || regex || query == "" {
		return foldQuery{}
	}
	for i := range len(query) {
		if query[i] >= utf8.RuneSelf {
			return foldQuery{}
		}
	}
	return foldQuery{strings.ToLower(query), word}
}

// foldBufs are buffers for texts in lower case, one a goroutine at a time.
var foldBufs = sync.Pool{New: func() any { return new([]byte) }}

// matches finds up to limit matches of q in text, as its expression
// does: true when it found them, false when the expression must, as for
// whole words, or for a text with the runes beyond ASCII that fold to
// ASCII letters. A text without q's needle has no matches.
func (q foldQuery) matches(text string, limit int) ([][]int, bool) {
	fold := q.needle
	if fold == "" {
		return nil, false
	}
	// The Kelvin sign and the long s fold to k and s, as (?i) folds them.
	if strings.ContainsAny(fold, "ks") && strings.ContainsAny(text, "\u212a\u017f") {
		return nil, false
	}
	bp := foldBufs.Get().(*[]byte)
	defer foldBufs.Put(bp)
	lower := append((*bp)[:0], text...)
	for i, b := range lower {
		if 'A' <= b && b <= 'Z' {
			lower[i] = b + 'a' - 'A'
		}
	}
	*bp = lower
	needle := []byte(fold)
	if !bytes.Contains(lower, needle) {
		return nil, true
	}
	if q.words {
		return nil, false
	}
	var locs [][]int
	for at := 0; len(locs) < limit || limit < 0; {
		i := bytes.Index(lower[at:], needle)
		if i < 0 {
			break
		}
		locs = append(locs, []int{at + i, at + i + len(needle)})
		at += i + len(needle)
	}
	return locs, true
}

// matchesAt are the matches of text at locs, the byte offsets of their
// starts and ends, in order, with what shows of their lines.
func matchesAt(text string, locs [][]int) []searchMatch {
	var out []searchMatch
	line, lineStart, at := 0, 0, 0 // the line of byte at, and where it starts
	for _, m := range locs {
		if m[0] == m[1] {
			continue // empty matches, as of ^ or a*
		}
		if n := strings.Count(text[at:m[0]], "\n"); n > 0 {
			line += n
			lineStart = at + strings.LastIndexByte(text[at:m[0]], '\n') + 1
		}
		at = m[0]
		lineEnd := len(text)
		if i := strings.IndexByte(text[m[0]:], '\n'); i >= 0 {
			lineEnd = m[0] + i
		}
		hitEnd := min(m[1], lineEnd)
		from := runeStart(text, max(lineStart, m[0]-previewBytes))
		to := runeStart(text, min(lineEnd, hitEnd+previewBytes))
		out = append(out, searchMatch{
			start: m[0], end: m[1], text: text[m[0]:m[1]],
			line: line, col: utf8.RuneCountInString(text[lineStart:m[0]]),
			pre: text[from:m[0]], hit: text[m[0]:hitEnd], post: text[hitEnd:to],
		})
	}
	return out
}

// runeStart moves i back to the start of the rune it is in.
func runeStart(s string, i int) int {
	for i > 0 && i < len(s) && !utf8.RuneStart(s[i]) {
		i--
	}
	return i
}

// takeResults takes the files a search found in the background, unless
// another search started since.
func (a *app) takeResults(gen int, files []*searchFile, done, stopped bool) {
	s := &a.inFiles
	if gen != s.gen {
		return
	}
	for _, f := range files {
		i, ok := slices.BinarySearchFunc(s.files, f.rel, func(e *searchFile, rel string) int { return strings.Compare(e.rel, rel) })
		if ok {
			s.count -= len(s.files[i].matches)
		}
		// The files searched at once may find more than all may.
		if room := max(maxSearchMatches-s.count, 0); len(f.matches) > room {
			f.matches, stopped = f.matches[:room], true
		}
		switch {
		case ok:
			if len(f.matches) == 0 {
				s.files = slices.Delete(s.files, i, i+1)
			} else {
				s.files[i] = f
			}
		case len(f.matches) > 0:
			s.files = slices.Insert(s.files, i, f)
		}
		if len(f.matches) > 0 {
			a.watchResult(f.path)
		}
		s.count += len(f.matches)
	}
	s.stopped = s.stopped || stopped
	if done {
		s.running = false
	}
	s.changed()
}

// maxSearchWatched is the most folders of results watched for changes:
// each takes a file descriptor or more.
const maxSearchWatched = 256

// watchResult watches the folder of a file of the results, so that the
// results follow it as it changes on disk.
func (a *app) watchResult(path string) {
	s := &a.inFiles
	dir := remote.Dir(path)
	if a.tree == nil || s.watched[dir] || len(s.watched) >= maxSearchWatched {
		return
	}
	if s.watched == nil {
		s.watched = map[string]bool{}
	}
	s.watched[dir] = true
	a.tree.Watch(path)
}

// searchAgain searches a few files again, as they changed on disk or in
// the editor, keeping the rest of the results.
func (a *app) searchAgain(paths []string) {
	s := &a.inFiles
	if len(paths) == 0 || s.re == nil || a.root == "" {
		return
	}
	docs := a.searchDocuments()
	texts := map[string]string{}
	var rels []string
	for _, p := range paths {
		rel, ok := a.searchRel(p)
		if !ok || !s.wants(rel) || slices.Contains(rels, rel) {
			continue
		}
		if s.linkPaths == nil {
			_, shown := slices.BinarySearchFunc(s.files, rel, func(e *searchFile, rel string) int { return strings.Compare(e.rel, rel) })
			if !shown && !slices.Contains(a.index, rel) {
				continue // a file search does not look in
			}
		}
		if d := docs[rel]; d != nil && !d.unread() {
			texts[rel] = d.buf.String()
		}
		rels = append(rels, rel)
	}
	if len(rels) > 0 {
		a.runSearch(s.gen, s.re, s.fold, rels, texts, &atomic.Bool{}, true)
	}
}

// searchTick searches the open documents edited since again, and starts
// a search once typing pauses. It runs once a frame.
func (a *app) searchTick() {
	s := &a.inFiles
	if s.waiting && time.Since(s.typedAt) >= searchPause {
		a.startSearch()
	}
	if s.re == nil || s.running {
		return
	}
	var edited []string
	for _, d := range a.docs {
		if d.path == "" || d.unread() {
			continue
		}
		v := d.buf.Version()
		if old, ok := s.seen[d.path]; !ok || old != v {
			s.seen[d.path] = v
			if ok {
				edited = append(edited, d.path)
			}
		}
	}
	a.searchAgain(edited)
}

// searchRows are the rows of the results: each file's header, and its
// matches unless it is folded.
func (a *app) searchRows() []searchRow {
	s := &a.inFiles
	if s.rowsOf == s.version && s.rows != nil {
		return s.rows
	}
	// Anew rather than over the last: the list's functions of the last
	// frame may still read those.
	var rows []searchRow
	for i, f := range s.files {
		rows = append(rows, searchRow{i, -1})
		if s.collapsed[f.rel] {
			continue
		}
		for j := range f.matches {
			rows = append(rows, searchRow{i, j})
		}
	}
	s.rows, s.rowsOf = rows, s.version
	return rows
}

// openMatch shows a match in the editor, selected: in the column's
// preview tab, the keyboard staying in the results, or with keep in a tab
// of its own with the keyboard.
func (a *app) openMatch(f *searchFile, m searchMatch, keep bool) {
	path := f.path
	if a.inFiles.linkPaths != nil {
		if d := a.searchDocuments()[f.rel]; d != nil {
			path = d.path
		}
	}
	// The match is in the text, whatever markdownPreview says.
	a.openText(func() {
		if keep {
			a.openFile(path, true)
		} else {
			a.previewFile(path)
		}
	})
	a.selectMatch(path, m)
}

// selectMatch selects a match in the editor shown, when it has its file.
func (a *app) selectMatch(path string, m searchMatch) {
	d := a.activeEditor()
	if d == nil || d.path != path {
		return
	}
	if d.preview != nil {
		// The match is in the text.
		a.setPreview(d, false)
	}
	d.selectMatch(m)
}

func (d *editor) selectMatch(m searchMatch) {
	if d.unread() {
		d.loadedTarget = func(ed *editor) { ed.selectMatch(m) }
		return
	}
	snap := d.buf.Snapshot()
	if m.line >= snap.LineCount() {
		return
	}
	s, e := snap.LineRange(m.line)
	start := min(s+m.col, e)
	d.selectRange(start, min(start+utf8.RuneCountInString(m.text), snap.Len()), true)
	d.lightLanding()
}

// replacement is a match of a file's text and what replaces it, by byte
// offsets.
type replacement struct {
	start, end int
	with       string
}

// replacementsIn finds the matches of re in text, and what replaces each
// by the template tmpl: all of them, or with only, the one match that is
// where only was found with its text, if it still is.
func replacementsIn(text string, re *regexp.Regexp, tmpl string, only *searchMatch) []replacement {
	var out []replacement
	for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
		if m[0] == m[1] {
			continue
		}
		if only != nil && (m[0] != only.start || text[m[0]:m[1]] != only.text) {
			continue
		}
		out = append(out, replacement{m[0], m[1], string(re.ExpandString(nil, tmpl, text, m))})
	}
	return out
}

// replaceText makes the replacements in text.
func replaceText(text string, rs []replacement) string {
	var b strings.Builder
	at := 0
	for _, r := range rs {
		b.WriteString(text[at:r.start])
		b.WriteString(r.with)
		at = r.end
	}
	b.WriteString(text[at:])
	return b.String()
}

// replaceInFile makes the replacements of re in a file not open,
// keeping its line endings and its mode, and returns how many it made.
// It may run on any goroutine.
func replaceInFile(path string, re *regexp.Regexp, tmpl string, only *searchMatch) (int, error) {
	data, err := vfs.ReadFile(path)
	if err != nil || isBinary(data) {
		return 0, err
	}
	crlf := bytes.Contains(data, []byte("\r\n"))
	if crlf {
		data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	}
	text := string(data)
	rs := replacementsIn(text, re, tmpl, only)
	if len(rs) == 0 {
		return 0, nil
	}
	text = replaceText(text, rs)
	if crlf {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	_, err = vfs.WriteFile(path, []byte(text), 0o644)
	return len(rs), err
}

// replaceInDoc makes the replacements of re in an open document, as one
// step of its undo, and returns how many it made.
func replaceInDoc(doc *document, re *regexp.Regexp, tmpl string, only *searchMatch) int {
	ed := doc.main()
	if ed == nil {
		return 0
	}
	text := doc.buf.String()
	rs := replacementsIn(text, re, tmpl, only)
	switch {
	case len(rs) == 0:
		return 0
	case len(rs) > 500:
		ed.edit(ed.sel, textEdit{0, doc.buf.Len(), replaceText(text, rs)})
		return len(rs)
	}
	edits := make([]textEdit, len(rs))
	runes, at := 0, 0 // the rune offset of byte at
	for i, r := range rs {
		runes += utf8.RuneCountInString(text[at:r.start])
		start := runes
		runes += utf8.RuneCountInString(text[r.start:r.end])
		at = r.end
		edits[i] = textEdit{start, runes, r.with}
	}
	ed.edit(ed.sel, edits...)
	return len(rs)
}

// replaceMatches replaces the matches of the results in files, or with
// only, that one match of the one file. Open documents change as a step
// of undo; the other files are written in the background.
func (a *app) replaceMatches(files []*searchFile, only *searchMatch) {
	s := &a.inFiles
	re, err := compileQuery(s.query, s.matchCase, s.word, s.regex)
	if err != nil || s.query == "" {
		return
	}
	tmpl := replaceTemplate(s.with, s.regex)
	docs := a.searchDocuments()
	n, changed := 0, 0
	var closed []string
	for _, f := range files {
		if d := docs[f.rel]; d != nil {
			if k := replaceInDoc(d, re, tmpl, only); k > 0 {
				n += k
				changed++
			}
			continue
		}
		closed = append(closed, f.path)
	}
	if len(closed) == 0 {
		a.toldReplaced(n, changed, only != nil)
		return
	}
	bg.Go(func() {
		var failed []string
		for _, path := range closed {
			k, err := replaceInFile(path, re, tmpl, only)
			if err != nil {
				failed = append(failed, fmt.Sprintf("%s: %v", filepath.Base(path), err))
			}
			if k > 0 {
				n += k
				changed++
			}
		}
		a.post(func() {
			for _, msg := range failed {
				a.fail("%s", locales.FailReplaceIn(msg))
			}
			a.searchAgain(closed)
			a.toldReplaced(n, changed, only != nil)
		})
	})
}

// toldReplaced says how many matches a replacement replaced, or that
// the one match asked for is gone.
func (a *app) toldReplaced(n, files int, one bool) {
	switch {
	case one && n == 0:
		a.fail("%s", locales.SearchMatchChanged())
	case one:
	case n == 0:
		a.fail("%s", locales.SearchNothingToReplace())
	default:
		a.tell(note{message: locales.SearchReplacedIn(n, files)})
	}
}

// replaceAllInFiles asks, then replaces every match of the results.
func (a *app) replaceAllInFiles() {
	s := &a.inFiles
	if s.count == 0 || s.running {
		return
	}
	files := slices.Clone(s.files)
	docs := a.searchDocuments()
	closed := 0
	for _, f := range files {
		if docs[f.rel] == nil {
			closed++
		}
	}
	with := s.with
	if with == "" {
		with = locales.SearchWithNothing()
	} else {
		with = "“" + with + "”"
	}
	msg := locales.SearchEachOpenFile()
	if closed > 0 {
		msg = locales.SearchClosedWritten(closed)
	}
	a.present(&confirm{
		title:   locales.SearchReplaceQuestion(s.count, len(files), with),
		message: msg, ok: locales.FindReplaceAll(), danger: closed > 0,
		run: func() { a.replaceMatches(files, nil) },
	})
}

// searchView is the search view of the sidebar: the query and its
// options, and the matches found, under their files.
func (a *app) searchView() {
	p := a.pal
	s := &a.inFiles
	if k := s.searchKey(a.searchFollowsSymlinks()); k != s.key {
		s.key, s.typedAt, s.waiting = k, time.Now(), true
		bg.AfterFunc(searchPause, a.invalidate)
	}
	if s.query != "" && (s.running || s.waiting) {
		ui.ProgressBar(-1).Key("search-activity").Style(style.Height(2), style.Radius(0)).Label(locales.SearchSearching())
	} else {
		ui.Box().Key("search-activity").Style(style.Height(2))
	}
	ui.Column().Style(style.Padding(0, 12, 6, 6), style.Gap(5)).Children(func() {
		ui.Row().Style(style.Gap(2), style.Align(style.Stretch)).Children(func() {
			b := ui.ButtonBase().Key("toggle-replace").Style(style.Width(18), style.Radius(4), style.Justify(style.Center), style.Align(style.Center)).
				Label(locales.SearchToggleReplace()).Tooltip(a.withKey(locales.SearchToggleReplace(), "edit.replaceInFiles"))
			b.Style(style.Hover(style.Background(p.hover)))
			b.Style(hoverFade)
			b.Children(func() {
				chevron(s.replacing).Style(style.FontSize(13), style.TextColor(p.muted))
			})
			b.OnClick(func() {
				s.replacing = !s.replacing
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(5)).Children(func() {
				a.searchField("search-query", &s.query, locales.CmdViewSearch(), &s.input, func() {
					a.optionToggle(iconCase, locales.FindMatchCase(), &s.matchCase, nil)
					a.optionToggle(iconWord, locales.FindWholeWord(), &s.word, nil)
					a.optionToggle(iconRegex, locales.FindRegex(), &s.regex, nil)
				}, func(in *ui.TextInputElement) {
					in.OnSubmit(func() {
						if ui.Current().Modifiers()&ui.Shift != 0 {
							a.searchStepBack()
						} else {
							a.startSearch()
						}
					})
					in.OnShortcut(0, ui.KeyDown, func() {
						if len(s.files) > 0 {
							s.row = min(1, len(a.searchRows())-1)
							s.toList = true
							a.previewRow()
							a.invalidate()
						}
					})
				})
				if !s.replacing {
					return
				}
				a.searchField("search-with", &s.with, locales.FindReplace(), nil, func() {
					a.smallButton(iconReplaceAll, locales.FindReplaceAll(), func() {
						if s.count > 0 {
							a.post(a.replaceAllInFiles)
						}
					})
				}, func(in *ui.TextInputElement) {
					in.OnSubmit(a.replaceAllInFiles)
				})
			})
		})
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Padding(0, 0, 0, 20)).Children(func() {
			a.searchSummary()
			a.iconButton(iconMore, locales.SearchToggleDetails(), s.details).Style(style.Width(22), style.Height(18)).OnClick(func() {
				s.details = !s.details
			})
		})
		if !s.details {
			return
		}
		ui.Column().Style(style.Gap(4), style.Padding(0, 0, 0, 20)).Children(func() {
			ui.Text(locales.SearchFilesInclude()).Style(style.FontSize(11), style.TextColor(p.muted))
			a.searchField("search-include", &s.include, locales.SearchIncludeExample(), nil, nil, func(in *ui.TextInputElement) {
				in.OnSubmit(a.startSearch)
			})
			ui.Text(locales.SearchFilesExclude()).Style(style.FontSize(11), style.TextColor(p.muted), style.Margin(2, 0, 0, 0))
			a.searchField("search-exclude", &s.exclude, locales.SearchExcludeExample(), nil, nil, func(in *ui.TextInputElement) {
				in.OnSubmit(a.startSearch)
			})
		})
	})
	a.searchResults()
}

// searchField is a field of the sidebar that a search types in, of what
// value holds, made once: key, with value's address, names it. bind keeps
// its input, after adds what goes at its end, made anew each frame, and
// setup gives the input its handlers, once. It returns the input.
func (a *app) searchField(key string, value *string, placeholder string, bind *ui.Element, after func(), setup func(in *ui.TextInputElement)) *ui.TextInputElement {
	key = fmt.Sprintf("%s-%p", key, value)
	ui.Keep(key, func() ui.Element {
		var in *ui.TextInputElement
		field := ui.Row().Style(style.Height(26), style.Padding(0, 4, 0, 8), style.Gap(2), style.Align(style.Center), style.Radius(5), style.BorderWidth(1),
			frameStyle(func() style.Attr {
				p := a.pal
				edge := p.border
				if in != nil && in.Focused() {
					edge = p.accentDim
				}
				return style.Of(style.Background(p.editor), style.BorderColor(edge))
			})).Style(fieldFocus)
		field.Children(func() {
			in = ui.TextInputBase(bound(value)).Placeholder(placeholder)
			a.textKeys(in.Element).Key(key).Style(style.Grow(1), style.MinWidth(0), style.FontSize(12.5)).Label(placeholder)
			if bind != nil {
				in.Ref(bind)
			}
			if after != nil {
				live(after)
			}
			if setup != nil {
				setup(in)
			}
		})
		searchFields[key] = in
		ui.OnCleanup(func() { delete(searchFields, key) })
		return field
	})
	return searchFields[key]
}

// searchFields are the inputs of the fields searchField made, by their
// keys.
var searchFields = map[string]*ui.TextInputElement{}

// searchSummary says what the search found.
func (a *app) searchSummary() {
	p := a.pal
	s := &a.inFiles
	col := p.muted
	var msg string
	switch {
	case s.err != "":
		msg, col = s.err, p.dangerFg
	case s.query == "":
	case s.count > 0:
		msg = locales.SearchResultsIn(s.count, len(s.files))
		if s.stopped {
			msg = locales.SearchFirstResults(maxSearchMatches, len(s.files))
		}
		if s.running {
			msg += "…"
		}
	case s.running || s.waiting:
		msg = locales.SearchSearchingEllipsis()
	case s.re != nil:
		msg = locales.SearchNoResults()
		if s.include != "" || s.exclude != "" {
			msg = locales.SearchNoResultsFiltered()
		}
	}
	ui.Text(msg).Style(style.FontSize(11.5), style.TextColor(col), style.Grow(1), style.SingleLine(true), style.Shrink(1))
}

// searchResults lists the matches under their files.
func (a *app) searchResults() {
	s := &a.inFiles
	if len(a.searchRows()) == 0 {
		if s.query == "" {
			a.searchHint()
		}
		return
	}
	ui.Keep(fmt.Sprintf("search-list-%p", s), a.searchList)
	if s.toList {
		s.toList = false
		s.list.Focus()
	}
}

// searchRowKey is the key of a row of the results: its file's, and its
// match's start.
func (a *app) searchRowKey(r searchRow) string {
	f := a.inFiles.files[r.file]
	if r.match < 0 {
		return f.rel
	}
	return f.rel + "\x00" + strconv.Itoa(f.matches[r.match].start)
}

// searchList is the list of the results, made once: each row shows what
// the frame has of it.
func (a *app) searchList() ui.Element {
	s := &a.inFiles
	rowOf := func(key string) (searchRow, int, bool) {
		for i, r := range a.searchRows() {
			if a.searchRowKey(r) == key {
				return r, i, true
			}
		}
		return searchRow{}, -1, false
	}
	sel := ui.NewSignal("")
	ui.Effect(func() {
		tick()
		want := ""
		if rows := a.searchRows(); s.row >= 0 && s.row < len(rows) {
			want = a.searchRowKey(rows[s.row])
		}
		if want != sel.Peek() {
			sel.Set(want)
		}
	})
	// A click, or the arrow keys: the editor follows.
	ui.Watch(sel.Get, func(key, _ string) {
		if r, i, ok := rowOf(key); ok && i != s.row {
			s.row = i
			if r.match >= 0 {
				a.previewRow()
			}
			a.invalidate()
		}
	})
	themed := ui.Themed(func() *ui.Theme {
		tick()
		p := a.pal
		t := *ui.Current().Theme()
		t.Accent, t.AccentText, t.SurfaceHover = p.active, p.text, p.hover
		return &t
	}).Style(style.Background(style.Transparent), style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Direction(style.Vertical))
	themed.Children(func() {
		list := ui.List(follow(a.searchRows), a.searchRowKey, func(r searchRow, _ ui.ListRow) {
			key := a.searchRowKey(r)
			live(func() {
				r, i, ok := rowOf(key)
				if !ok {
					return
				}
				f := s.files[r.file]
				var action func()
				if r.match < 0 {
					a.searchHeader(f, &action)
				} else {
					a.searchMatchRow(i, f, f.matches[r.match], &action)
				}
			})
		}).Header(func(r searchRow) bool { return r.match < 0 }).
			RowLabel(func(r searchRow) string {
				if r.match < 0 {
					return ""
				}
				m := s.files[r.file].matches[r.match]
				return strings.TrimSpace(m.pre + m.hit + m.post)
			}).
			Select(sel).
			Style(style.Grow(1), style.Padding(0, 6, 8, 6))
		list.Key("search")
		s.list.bind(list, list.Element)
		list.OnInput(func(ev ui.InputEvent) bool {
			if ev.Kind != ui.InputKeyDown || ev.Mods != 0 {
				return false
			}
			rows := a.searchRows()
			switch ev.Key {
			case ui.KeyUp:
				// Up from the first match goes back to the query.
				if first := firstMatchRow(rows); first < 0 || s.row != first {
					return false
				}
				s.input.Focus()
			case ui.KeyEscape:
				s.input.Focus()
			case ui.KeyEnter:
				if s.row < 0 || s.row >= len(rows) || rows[s.row].match < 0 {
					return false
				}
				r := rows[s.row]
				a.openMatch(s.files[r.file], s.files[r.file].matches[r.match], true)
			default:
				return false
			}
			a.invalidate()
			return true
		})
	})
	return themed
}

// searchStepBack chooses the match before the one chosen in the results,
// the last from the first or from none, and shows it in the preview tab,
// leaving the keyboard in the query. Results not of the query yet are
// searched for anew instead, as Enter does; a search under way is gone
// back through as far as it has found.
func (a *app) searchStepBack() {
	s := &a.inFiles
	rows := a.searchRows()
	if s.waiting || s.key != s.searchKey(a.searchFollowsSymlinks()) || s.re == nil && !s.running {
		a.startSearch()
		return
	}
	if firstMatchRow(rows) < 0 {
		return
	}
	i := min(s.row, len(rows))
	for {
		if i--; i < 0 {
			i = len(rows) - 1
		}
		if rows[i].match >= 0 {
			break
		}
	}
	s.row = i
	s.list.ScrollIntoView(i)
	a.previewRow()
}

// previewRow shows the match of the row chosen in the results in the
// preview tab.
func (a *app) previewRow() {
	s := &a.inFiles
	rows := a.searchRows()
	if s.row < 0 || s.row >= len(rows) || rows[s.row].match < 0 {
		return
	}
	f := s.files[rows[s.row].file]
	a.openMatch(f, f.matches[rows[s.row].match], false)
}

// searchHint is what the view shows before a query: what it does, and
// its keys.
func (a *app) searchHint() {
	p := a.pal
	ui.Column().Style(style.Padding(10, 14, 0, 26), style.Gap(6)).Children(func() {
		ui.Text(locales.SearchHintFind()).Style(style.FontSize(12), style.TextColor(p.muted))
		for _, k := range [][2]string{{"↓", locales.SearchHintResults()}, {"⏎", locales.SearchHintOpen()}, {"⇧⏎", locales.SearchHintPrev()}, {a.keyHint("edit.replaceInFiles"), locales.FindReplace()}} {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(k[0]).Style(style.FontSize(11), style.TextColor(p.muted), style.Padding(0, 5), style.Radius(4), style.Background(p.hover), style.MinWidth(22), style.TextAlign(style.Center))
				ui.Text(k[1]).Style(style.FontSize(11.5), style.TextColor(p.faint))
			})
		}
	})
}

// firstMatchRow is the row of the first match, -1 for none.
func firstMatchRow(rows []searchRow) int {
	for i, r := range rows {
		if r.match >= 0 {
			return i
		}
	}
	return -1
}

// searchHeader is the row of a file of the results: a click folds it.
func (a *app) searchHeader(f *searchFile, action *func()) {
	c := ui.Current()
	p := a.pal
	s := &a.inFiles
	row := ui.Row().Style(style.Grow(1), style.Gap(6), style.Align(style.Center), style.Height(22), style.Background(p.chrome))
	hovered := hovered(row, fmt.Sprintf("search-%p-%s", s, f.rel))
	a.dragFile(row, &fileDrag{path: f.path})
	row.Children(func() {
		chevron(!s.collapsed[f.rel]).Style(style.FontSize(12), style.TextColor(p.muted))
		name := filepath.Base(f.path)
		fi, col := fileIcon(p, f.path)
		iconElement(fi, 14, col)
		ui.Text(name).Style(style.FontSize(13), style.TextColor(p.text), style.SingleLine(true), style.NoShrink(true))
		if dir := filepath.ToSlash(filepath.Dir(f.rel)); dir != "." {
			ui.Text(dir).Style(style.FontSize(11.5), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1))
		}
		ui.Spacer()
		if hovered && s.replacing {
			a.smallButton(iconReplaceAll, locales.SearchReplaceAllInFile(), func() {
				a.post(func() { a.replaceMatches([]*searchFile{f}, nil) })
			})
		}
		ui.Text(fmt.Sprint(len(f.matches))).Style(style.FontSize(10.5), style.TextColor(p.muted), style.Padding(0, 5), style.Radius(8), style.Background(p.hover))
	})
	row.OnClick(func() {
		now := c.Now()
		a.post(func() {
			if s.collapsed == nil {
				s.collapsed = map[string]bool{}
			}
			s.collapsed[f.rel] = !s.collapsed[f.rel]
			if !s.collapsed[f.rel] {
				if s.unfolded == nil {
					s.unfolded = map[string]time.Time{}
				}
				s.unfolded[f.rel] = now
			}
			s.changed()
		})
	})
}

// searchMatchRow is the row of a match: its line, with the match marked,
// and what replaces it while replacing. A click chooses it in the list,
// which shows it in the editor, and a double click keeps it there. It is
// dragged to a column as its file, the match selected.
func (a *app) searchMatchRow(i int, f *searchFile, m searchMatch, action *func()) {
	c := ui.Current()
	s := &a.inFiles
	row := ui.Row().Style(style.Grow(1), style.Gap(6), style.Align(style.Center), style.Height(22), style.Padding(0, 0, 0, 30))
	// The matches of a file just unfolded fade in.
	if at, ok := s.unfolded[f.rel]; ok {
		if k := ui.EaseOut(min(float32(c.Now().Sub(at))/float32(motionShow), 1)); k < 1 {
			row.Style(style.Opacity(k))
			animationFrame()
		} else {
			delete(s.unfolded, f.rel)
		}
	}
	hovered := hovered(row, fmt.Sprintf("search-%p-%s-%d", s, f.rel, m.start))
	// Taking the drag, the row takes the clicks from the list too.
	a.dragFile(row, &fileDrag{path: f.path, match: &m})
	row.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 {
			a.post(func() { a.openMatch(f, m, true) })
		}
	})
	row.OnClick(func() {
		a.post(func() {
			s.row, s.toList = i, true
			a.previewRow()
		})
	})
	row.Children(func() {
		ui.Spans(a.matchPreview(m)).Style(style.FontSize(12.5), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		if hovered && s.replacing {
			a.smallButton(iconReplace, locales.FindReplace(), func() {
				a.post(func() { a.replaceMatches([]*searchFile{f}, &m) })
			})
		} else {
			// Its line, to tell apart the matches of lines alike.
			ui.Text(strconv.Itoa(m.line+1)).Style(style.FontSize(10.5), style.TextColor(a.pal.faint), style.SingleLine(true), style.NoShrink(true), style.Padding(0, 4, 0, 0))
		}
	})
}

// previewLead is how many characters of its line a match's row shows
// before it, at most, so that the match shows in a narrow sidebar.
const previewLead = 28

// matchPreview is the line of a match as its row shows it: from a little
// before the match, with the match marked, struck out when replacing and
// followed by what replaces it.
func (a *app) matchPreview(m searchMatch) []ui.Span {
	p := a.pal
	s := &a.inFiles
	pre := strings.TrimLeft(m.pre, " \t")
	if n := utf8.RuneCountInString(pre); n > previewLead {
		cut := 0
		for range n - previewLead {
			_, size := utf8.DecodeRuneInString(pre[cut:])
			cut += size
		}
		pre = "…" + pre[cut:]
	}
	oneLine := func(t string) string { return strings.ReplaceAll(strings.ReplaceAll(t, "\t", " "), "\n", "⏎") }
	spans := []ui.Span{{Text: oneLine(pre), Style: style.TextColor(p.text)}}
	if !s.replacing || s.re == nil {
		spans = append(spans, ui.Span{Text: oneLine(m.hit), Style: style.Of(style.TextColor(p.text), style.Background(p.matchNow))})
	} else {
		with := s.re.ReplaceAllString(m.text, replaceTemplate(s.with, s.regex))
		spans = append(spans, ui.Span{Text: oneLine(m.hit), Style: style.Of(style.TextColor(p.text), style.Background(p.removed.Alpha(0.22)), style.Strikethrough(true))})
		if with != "" {
			spans = append(spans, ui.Span{Text: oneLine(with), Style: style.Of(style.TextColor(p.text), style.Background(p.added.Alpha(0.22)))})
		}
	}
	return append(spans, ui.Span{Text: oneLine(m.post), Style: style.TextColor(p.text)})
}

// searchTitleActions are the buttons of the view's title.
func (a *app) searchTitleActions(hovered bool) {
	s := &a.inFiles
	if !hovered {
		return
	}
	a.iconButton(iconRefresh, locales.Refresh(), false).OnClick(func() {
		a.startSearch()
	})
	allFolded := len(s.files) > 0
	for _, f := range s.files {
		allFolded = allFolded && s.collapsed[f.rel]
	}
	label := locales.SearchCollapseAll()
	if allFolded {
		label = locales.SearchExpandAll()
	}
	a.iconButton(iconCollapse, label, false).Disabled(len(s.files) == 0).OnClick(func() {
		s.collapsed = map[string]bool{}
		for _, f := range s.files {
			s.collapsed[f.rel] = !allFolded
		}
		s.changed()
	})
	a.iconButton(iconX, locales.SearchClearResults(), false).Disabled(s.query == "").OnClick(func() {
		s.query = ""
		a.startSearch()
		s.input.Focus()
	})
}
