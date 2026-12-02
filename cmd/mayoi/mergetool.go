package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"mayoi/internal/bg"
	"mayoi/internal/git"
	"mayoi/internal/vfs"
)

// mergeSources are the files of a merge a tool hands over: the two
// sides, and the base they both came from.
type mergeSources struct{ local, remote, base string }

// openMergeFiles shows the three-way merge of files outside the
// repository's conflicts, as git mergetool hands them over: local and
// remote the sides, base what both came from, the result written to
// merged. It returns the merge's tab.
func (a *app) openMergeFiles(local, remote, base, merged string) *colTab {
	if t := a.mergeTab(merged); t != nil {
		if c, i := a.locate(t); c != nil {
			a.activate(c, i, true)
		}
		return t
	}
	v := &mergeView{path: merged, files: &mergeSources{local, remote, base}, chosen: -1, current: -1}
	t := &colTab{merge: v}
	col := a.column()
	at := a.addTab(col, min(col.active+1, len(col.tabs)), t)
	a.activate(col, at, true)
	a.refreshMerge(v)
	return t
}

// readMergeFiles reads the versions of a merge of files a tool handed
// over, in the background. A base that is not there is empty, as for a
// file both sides added.
func (a *app) readMergeFiles(v *mergeView) {
	v.loading = true
	src, path := *v.files, v.path
	bg.Go(func() {
		defer recoverCrash()
		read := func(p string) (git.Stage, error) {
			data, err := vfs.ReadFile(p)
			if err != nil {
				return git.Stage{}, err
			}
			return git.Stage{Text: strings.ReplaceAll(string(data), "\r\n", "\n"), Ok: true}, nil
		}
		ours, err := read(src.local)
		theirs, err2 := read(src.remote)
		if err == nil {
			err = err2
		}
		base, err3 := read(src.base)
		if err3 != nil && !os.IsNotExist(err3) && err == nil {
			err = err3
		}
		data, readErr := vfs.ReadFile(path)
		a.post(func() {
			v.loading = false
			a.takeMergeVersions(v, base, ours, theirs,
				git.MergeSide{Name: filepath.Base(src.local)}, git.MergeSide{Name: filepath.Base(src.remote)},
				err, data, readErr)
		})
	})
}

// waitTabClosed answers done once the tab shown closes, as mayoi --wait
// does for a diff or a merge.
func (a *app) waitTabClosed(done func()) {
	t := a.activeTab()
	if t == nil {
		done()
		return
	}
	a.waits = append(a.waits, docWait{tab: t, done: done})
}

// tabClosed answers the waits for a tab that closed.
func (a *app) tabClosed(t *colTab) {
	var done []func()
	a.waits = slices.DeleteFunc(a.waits, func(w docWait) bool {
		if w.tab == t {
			done = append(done, w.done)
			return true
		}
		return false
	})
	for _, d := range done {
		d()
	}
}
