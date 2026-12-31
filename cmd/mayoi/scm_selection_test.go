package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mayoi/internal/git"
	"mayoi/internal/settings"
)

func scmSelectionFixture(t *testing.T, tree bool) *harness {
	t.Helper()
	hs := newHarness(t, true)
	hs.gitRepo()
	for _, name := range []string{"a.txt", "b.txt", "c.txt", "d.txt"} {
		if err := os.WriteFile(hs.path(name), []byte(name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	hs.a.settings.ScmTree = tree
	hs.a.run("view.scm")
	hs.settleGit()
	return hs
}

func expectScmSelection(t *testing.T, hs *harness, names ...string) {
	t.Helper()
	var got, want []string
	for _, r := range hs.a.scmRows() {
		if r.file() && hs.a.scm.selection.Has(r.key) {
			got = append(got, r.e.Path)
		}
	}
	for _, name := range names {
		want = append(want, hs.path(name))
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("selected %v, want %v", got, want)
	}
}

func TestScmRangeSelectionAndSpace(t *testing.T) {
	for _, tree := range []bool{false, true} {
		name := "list"
		if tree {
			name = "tree"
		}
		t.Run(name, func(t *testing.T) {
			hs := scmSelectionFixture(t, tree)
			if err := hs.tt.Click("d.txt"); err != nil {
				t.Fatal(err)
			}
			hs.settle()
			hs.tt.ClickWith(ui.Shift, "b.txt")
			hs.settle()
			expectScmSelection(t, hs, "b.txt", "c.txt", "d.txt")
			// Moving back towards the anchor shrinks the range.
			hs.key(ui.Shift, ui.KeyDown)
			expectScmSelection(t, hs, "c.txt", "d.txt")
			hs.key(ui.Shift, ui.KeyUp)
			expectScmSelection(t, hs, "b.txt", "c.txt", "d.txt")
			hs.shot("scm-range-" + name)
			hs.key(0, ui.KeySpace)
			hs.settleGit()
			if g := hs.a.groupEntries(); len(g[groupStaged]) != 3 || len(g[groupUntracked]) != 1 || g[groupUntracked][0].Path != hs.path("a.txt") {
				t.Fatalf("stage range: %v", g)
			}
			// Refreshed rows cannot retain keys for files that moved groups.
			if hs.a.scm.selection.Len() != 0 {
				t.Fatalf("stale selection: %v", slices.Collect(hs.a.scm.selection.All()))
			}
			hs.tt.Click("b.txt")
			hs.tt.ClickWith(ui.Shift, "d.txt")
			hs.settle()
			expectScmSelection(t, hs, "b.txt", "c.txt", "d.txt")
			hs.key(0, ui.KeySpace)
			hs.settleGit()
			if g := hs.a.groupEntries(); len(g[groupStaged]) != 0 || len(g[groupUntracked]) != 4 {
				t.Fatalf("unstage range: %v", g)
			}
		})
	}
}

func TestScmLongNameKeepsStageButton(t *testing.T) {
	hs := newHarness(t, true)
	hs.gitRepo()
	const name = "source_control_file_with_a_long_name.go"
	path := hs.path("internal/a/" + name)
	if err := os.WriteFile(path, []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hs.a.window.SidebarWidth = 200
	hs.a.run("view.scm")
	hs.settleGit()
	file, ok := hs.tt.Find(name)
	if !ok {
		t.Fatal("missing file row")
	}
	hs.tt.Move(file.X+4, file.Y+file.H/2)
	hs.settle()
	hs.shot("scm-long-name")
	button, ok := hs.tt.Find("Stage Changes")
	if !ok || button.X+button.W > hs.a.window.SidebarWidth {
		t.Fatalf("stage button %v outside the sidebar", button)
	}
	if err := hs.tt.Click("Stage Changes"); err != nil {
		t.Fatal(err)
	}
	hs.settleGit()
	if staged := hs.a.groupEntries()[groupStaged]; len(staged) != 1 || staged[0].Path != path {
		t.Fatalf("staged %v, want %s", staged, path)
	}
}

func TestScmSelectionButtonsAndMenu(t *testing.T) {
	hs := scmSelectionFixture(t, false)
	hs.tt.Click("d.txt")
	hs.tt.ClickWith(ui.Shift, "b.txt")
	hs.settle()
	// Hovering an unselected row exposes its action without changing the range.
	b, ok := hs.tt.Find("a.txt")
	if !ok {
		t.Fatal("missing a.txt")
	}
	hs.tt.Move(b.X+b.W/2, b.Y+b.H/2)
	hs.settle()
	if err := hs.tt.Click("Stage Changes"); err != nil {
		t.Fatal(err)
	}
	hs.settleGit()
	if g := hs.a.groupEntries(); len(g[groupStaged]) != 1 || g[groupStaged][0].Path != hs.path("a.txt") {
		t.Fatalf("unselected row staged other files: %v", g)
	}
	expectScmSelection(t, hs, "b.txt", "c.txt", "d.txt")
	// A selected row's menu stages the whole selected range.
	hs.tt.RightClick("c.txt")
	hs.settle()
	if err := hs.tt.Click("Stage Changes"); err != nil {
		t.Fatal(err)
	}
	hs.settleGit()
	if g := hs.a.groupEntries(); len(g[groupStaged]) != 4 {
		t.Fatalf("context menu did not stage the selection: %v", g)
	}
	hs.tt.Click("d.txt")
	hs.tt.ClickWith(ui.Shift, "b.txt")
	hs.settle()
	b, _ = hs.tt.Find("c.txt")
	hs.tt.Move(b.X+b.W/2, b.Y+b.H/2)
	hs.settle()
	if err := hs.tt.Click("Unstage Changes"); err != nil {
		t.Fatal(err)
	}
	hs.settleGit()
	if g := hs.a.groupEntries(); len(g[groupStaged]) != 1 || g[groupStaged][0].Path != hs.path("a.txt") {
		t.Fatalf("button did not unstage the selection: %v", g)
	}
}

func TestScmToggleSelectionAndKeyboardNavigation(t *testing.T) {
	hs := scmSelectionFixture(t, false)
	hs.tt.Click("b.txt")
	hs.tt.ClickWith(ui.Cmd, "d.txt")
	hs.settle()
	expectScmSelection(t, hs, "b.txt", "d.txt")
	hs.tt.ClickWith(ui.Cmd, "d.txt")
	hs.settle()
	expectScmSelection(t, hs, "b.txt")
	// A plain click gives the diff the keyboard; a Shift-click keeps it in
	// the list.
	hs.tt.Click("b.txt")
	hs.tt.ClickWith(ui.Shift, "b.txt")
	expectScmSelection(t, hs, "b.txt")
	hs.key(0, ui.KeyDown)
	expectScmSelection(t, hs, "c.txt")
	hs.key(ui.Shift, ui.KeyDown)
	expectScmSelection(t, hs, "c.txt", "d.txt")
	hs.key(ui.Shift, ui.KeyHome)
	expectScmSelection(t, hs, "a.txt", "b.txt", "c.txt")
	hs.command("selectAll")
	expectScmSelection(t, hs, "a.txt", "b.txt", "c.txt", "d.txt")
}

func TestScmSelectionGroupsAndCollapsedFolders(t *testing.T) {
	root := t.TempDir()
	a := &app{settings: settings.Default()}
	a.settings.ScmTree = true
	a.git.repo = &git.Repo{Root: root}
	a.git.status = &git.Status{Entries: []git.Entry{
		{Path: filepath.Join(root, "dir", "both.txt"), X: 'M', Y: 'M'},
		{Path: filepath.Join(root, "dir", "new.txt"), X: '?', Y: '?'},
	}}
	var staged, changed scmRow
	for _, r := range a.scmRows() {
		if r.file() {
			a.scm.selection.Add(r.key)
			if r.group == groupStaged {
				staged = r
			} else if r.group == groupChanges {
				changed = r
			}
		}
	}
	if es := a.scmActionEntries(staged); len(es) != 1 {
		t.Fatalf("unstage includes working tree entries: %v", es)
	}
	if es := a.scmActionEntries(changed); len(es) != 2 {
		t.Fatalf("stage should include changes and untracked files: %v", es)
	}
	for _, r := range a.scmRows() {
		if r.dir != "" {
			a.toggleDir(r)
		}
	}
	a.scmRows()
	if a.scm.selection.Len() != 0 {
		t.Fatal("collapsed files remain selected")
	}
}

func TestScmSelectionUnstagesRenames(t *testing.T) {
	hs := newHarness(t, true)
	git := hs.gitRepo()
	git("mv", "main.go", "renamed.go")
	if err := os.WriteFile(hs.path("README.md"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "README.md")
	hs.a.run("view.scm")
	hs.settleGit()
	hs.tt.Click("README.md")
	hs.tt.ClickWith(ui.Shift, "renamed.go")
	hs.settle()
	hs.key(0, ui.KeySpace)
	hs.settleGit()
	if es := hs.a.groupEntries()[groupStaged]; len(es) != 0 {
		t.Fatalf("renamed file's original path remains staged: %v", es)
	}
}

func TestScmSelectionDiscard(t *testing.T) {
	hs := scmSelectionFixture(t, false)
	hs.tt.Click("d.txt")
	hs.tt.ClickWith(ui.Shift, "b.txt")
	hs.settle()
	hs.tt.RightClick("c.txt")
	hs.settle()
	if err := hs.tt.Click("Discard Changes…"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if hs.a.confirm == nil || hs.a.confirm.title != "Discard the changes of 3 files?" {
		t.Fatalf("discard did not ask about the selection: %+v", hs.a.confirm)
	}
	hs.a.confirm = nil
	// An unselected row's menu discards that file alone.
	hs.tt.RightClick("a.txt")
	hs.settle()
	if err := hs.tt.Click("Discard Changes…"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if hs.a.confirm == nil || hs.a.confirm.title != "Move a.txt to "+trashName()+"?" {
		t.Fatalf("discard of an unselected row: %+v", hs.a.confirm)
	}
}

func TestScmCommitSelectionAndCopy(t *testing.T) {
	hs := newHarness(t, true)
	run := hs.gitRepo()
	for _, msg := range []string{"second", "third", "fourth"} {
		if err := os.WriteFile(hs.path(msg+".txt"), []byte(msg+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", ".")
		run("commit", "-qm", msg)
	}
	if err := os.WriteFile(hs.path("loose.txt"), []byte("loose\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, tt := hs.a, hs.tt
	a.run("view.scm")
	hs.settleGit()
	h := a.git.history
	short := func(subjects ...string) string {
		var hashes []string
		for _, s := range subjects {
			for _, cm := range h {
				if cm.Subject == s {
					hashes = append(hashes, cm.Short())
				}
			}
		}
		return strings.Join(hashes, "\n")
	}
	chosen := func() string {
		var subjects []string
		for _, r := range a.scmRows() {
			if r.commit != nil && a.scm.selection.Has(r.key) {
				subjects = append(subjects, r.commit.Subject)
			}
		}
		return strings.Join(subjects, ",")
	}
	// The rows are found before a preview shows their subjects elsewhere.
	at := map[string]ui.Rect{}
	for _, name := range []string{"loose.txt", "fourth", "third", "second"} {
		b, ok := tt.Find(name)
		if !ok {
			t.Fatalf("missing %s", name)
		}
		at[name] = b
	}
	click := func(mods ui.Modifiers, name string) {
		b := at[name]
		tt.ClickAtWith(mods, b.X+b.W/2, b.Y+b.H/2)
		hs.settle()
	}
	// A file chosen is let go by a commit chosen, and the other way round.
	click(0, "loose.txt")
	click(0, "fourth")
	expectScmSelection(t, hs)
	hs.command("copy")
	if got := tt.Clipboard(); got != short("fourth") {
		t.Fatalf("copied after a click %q", got)
	}
	click(ui.Cmd, "second")
	if got := chosen(); got != "fourth,second" {
		t.Fatalf("Cmd-click chose %q", got)
	}
	hs.command("copy")
	if got := tt.Clipboard(); got != short("fourth", "second") {
		t.Fatalf("copied %q", got)
	}
	click(ui.Cmd, "second")
	if got := chosen(); got != "fourth" {
		t.Fatalf("Cmd-click again chose %q", got)
	}
	click(0, "fourth")
	click(ui.Shift, "second")
	if got := chosen(); got != "fourth,third,second" {
		t.Fatalf("Shift-click chose %q", got)
	}
	hs.key(ui.Shift, ui.KeyDown)
	if got := chosen(); got != "fourth,third,second,first" {
		t.Fatalf("Shift+Down chose %q", got)
	}
	hs.command("copy")
	if got := tt.Clipboard(); got != short("fourth", "third", "second", "first") {
		t.Fatalf("copied range %q", got)
	}
	click(0, "third")
	hs.command("selectAll")
	if got := chosen(); got != "fourth,third,second,first" {
		t.Fatalf("Select All chose %q", got)
	}
	click(0, "loose.txt")
	if got := chosen(); got != "" {
		t.Fatalf("file click kept commits %q", got)
	}
	expectScmSelection(t, hs, "loose.txt")
}

// TestScmCommitRangePreview shows the changes of the commits chosen, more
// than one, in the preview tab: from the parent of the oldest to the
// newest, and from the empty tree when the range starts at the root.
func TestScmCommitRangePreview(t *testing.T) {
	hs := newHarness(t, true)
	runGit := hs.gitRepo()
	for _, msg := range []string{"second", "third"} {
		if err := os.WriteFile(hs.path(msg+".txt"), []byte(msg+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit("add", ".")
		runGit("commit", "-qm", msg)
	}
	a, tt := hs.a, hs.tt
	a.run("view.scm")
	hs.settleGit()
	commitOf := func(subject string) git.Commit {
		t.Helper()
		for _, cm := range a.git.history {
			if cm.Subject == subject {
				return cm
			}
		}
		t.Fatalf("no commit %q", subject)
		return git.Commit{}
	}
	// The rows are found before a preview shows their subjects elsewhere.
	at := map[string]ui.Rect{}
	for _, name := range []string{"third", "second", "first"} {
		b, ok := tt.Find(name)
		if !ok {
			t.Fatalf("missing %s", name)
		}
		at[name] = b
	}
	click := func(mods ui.Modifiers, name string) {
		b := at[name]
		tt.ClickAtWith(mods, b.X+b.W/2, b.Y+b.H/2)
		hs.settle()
	}
	// A range from the second commit to the third shows both their
	// changes, from the second commit's parent, which the first is.
	click(0, "third")
	click(ui.Shift, "second")
	tab := a.activeTab()
	if tab == nil || tab.diff == nil || tab.diff.commit == nil || tab.diff.commit.rng == nil {
		t.Fatalf("the range's preview: %+v", tab)
	}
	v := tab.diff
	second, third, first := commitOf("second"), commitOf("third"), commitOf("first")
	if rng := v.commit.rng; rng.count != 2 || rng.first != second.Hash || rng.last != third.Hash || rng.base != first.Hash {
		t.Fatalf("range %+v", *rng)
	}
	if !tab.transient {
		t.Error("the range's preview is not the preview tab")
	}
	hs.settleDiff(v)
	got := rowFiles(v)
	slices.Sort(got)
	if want := []string{hs.path("second.txt"), hs.path("third.txt")}; !slices.Equal(got, want) {
		t.Fatalf("files %v, want %v", got, want)
	}
	if !tt.HasText("Changes in 2 commits") || v.name() != git.ShortHash(second.Hash)+" → "+git.ShortHash(third.Hash) {
		t.Fatalf("name %q, texts %v", v.name(), tt.Texts())
	}
	hs.shot("scm-range-preview")
	// A range grown to the root reads its changes from the empty tree.
	click(ui.Shift, "first")
	v = a.activeTab().diff
	if v == nil || v.commit == nil || v.commit.rng == nil || v.commit.rng.count != 3 ||
		v.commit.rng.first != first.Hash || v.commit.rng.base != git.EmptyTree(first.Hash) {
		t.Fatalf("range from the root: %+v", v)
	}
	hs.settleDiff(v)
	if got := rowFiles(v); !slices.Contains(got, hs.path("second.txt")) || !slices.Contains(got, hs.path("third.txt")) ||
		!slices.Contains(got, hs.path("main.go")) {
		t.Fatalf("root range files %v", got)
	}
	// A plain click shows the commit alone again.
	click(0, "third")
	v = a.activeTab().diff
	if v == nil || v.commit == nil || v.commit.rng != nil || v.commit.hash != third.Hash {
		t.Fatalf("a commit after a range: %+v", v)
	}
	hs.settleDiff(v)
	if got := rowFiles(v); !slices.Equal(got, []string{hs.path("third.txt")}) {
		t.Fatalf("a commit's files %v", got)
	}
	// Shift+Down extends the range, and the preview with it.
	hs.key(ui.Shift, ui.KeyDown)
	v = a.activeTab().diff
	if v == nil || v.commit == nil || v.commit.rng == nil ||
		v.commit.rng.first != second.Hash || v.commit.rng.last != third.Hash {
		t.Fatalf("the range of the arrows: %+v", v)
	}
	// Shrinking the choice to one commit previews that commit alone.
	hs.key(ui.Shift, ui.KeyUp)
	if v = a.activeTab().diff; v == nil || v.commit == nil || v.commit.rng != nil || v.commit.hash != third.Hash {
		t.Fatalf("one commit after the arrows: %+v", v)
	}
	click(0, "third")
	click(ui.Shift, "second")
	click(ui.Cmd, "second")
	if v = a.activeTab().diff; v == nil || v.commit == nil || v.commit.rng != nil || v.commit.hash != third.Hash {
		t.Fatalf("one commit after a deselection: %+v", v)
	}
}

// TestScmCommitRangePreviewAcrossBranches: a choice whose commits are not
// each the first parent of the one above is not a range — the diff would
// miss a chosen commit or bring in one left out — so the clicked commit
// shows alone. A choice that does follow first parents, a merge among them
// too, stays a range. A history of a folder lists only the commits that
// changed it, so there too a range needs commits that follow one another.
func TestScmCommitRangePreviewAcrossBranches(t *testing.T) {
	hs := newHarness(t, true)
	runGit := hs.gitRepo()
	when := func(minutes int) string {
		return time.Now().Add(time.Duration(minutes) * time.Minute).Format(time.RFC3339)
	}
	runAt := func(minutes int, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", hs.root, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+when(minutes), "GIT_COMMITTER_DATE="+when(minutes))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name string, minutes int, subject string) {
		t.Helper()
		path := hs.path(name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(subject+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runAt(minutes, "add", ".")
		runAt(minutes, "commit", "-qm", subject)
	}
	// A is the fixture's first commit. B and D are on main, C is on feat
	// off A, and M merges feat: date order reads M, D, C, B, A. E and F
	// follow M on main, and all of them change dir/.
	root := strings.TrimSpace(runGit("rev-parse", "HEAD"))
	write("dir/b.txt", 1, "main B")
	runAt(2, "checkout", "-q", "-b", "feat", root)
	write("dir/c.txt", 2, "feat C")
	runAt(3, "checkout", "-q", "main")
	write("dir/d.txt", 3, "main D")
	runAt(4, "merge", "--no-ff", "-m", "merge feat", "feat")
	write("dir/e.txt", 5, "main E")
	write("dir/f.txt", 6, "main F")
	a, tt := hs.a, hs.tt
	a.run("view.scm")
	hs.settleGit()
	commitOf := func(subject string) git.Commit {
		t.Helper()
		for _, cm := range a.git.history {
			if cm.Subject == subject {
				return cm
			}
		}
		t.Fatalf("no commit %q", subject)
		return git.Commit{}
	}
	at := map[string]ui.Rect{}
	for _, name := range []string{"merge feat", "main D", "feat C", "main B", "main E", "main F"} {
		b, ok := tt.Find(name)
		if !ok {
			t.Fatalf("missing %s", name)
		}
		at[name] = b
	}
	click := func(mods ui.Modifiers, name string) {
		b := at[name]
		tt.ClickAtWith(mods, b.X+b.W/2, b.Y+b.H/2)
		hs.settle()
	}
	// D and C are adjacent rows, but C is not D's parent: the diff would
	// hold D and B, and miss C.
	click(0, "main D")
	click(ui.Shift, "feat C")
	if v := a.activeTab().diff; v == nil || v.commit == nil || v.commit.rng != nil || v.commit.hash != commitOf("feat C").Hash {
		t.Fatalf("the preview across the branches: %+v", v)
	}
	// C and B are adjacent too, and neither is the other's parent.
	click(0, "feat C")
	click(ui.Shift, "main B")
	if v := a.activeTab().diff; v == nil || v.commit == nil || v.commit.rng != nil || v.commit.hash != commitOf("main B").Hash {
		t.Fatalf("the preview across the branches: %+v", v)
	}
	// A merge is a commit like another: its first parent is the row above,
	// and its own changes hold the branch it merged.
	click(0, "merge feat")
	click(ui.Shift, "main D")
	v := a.activeTab().diff
	if v == nil || v.commit == nil || v.commit.rng == nil || v.commit.rng.count != 2 {
		t.Fatalf("the range of the merge: %+v", v)
	}
	if rng := v.commit.rng; rng.first != commitOf("main D").Hash || rng.last != commitOf("merge feat").Hash ||
		rng.base != commitOf("main B").Hash {
		t.Fatalf("range %+v", *rng)
	}
	hs.settleDiff(v)
	got := rowFiles(v)
	slices.Sort(got)
	if want := []string{hs.path("dir/c.txt"), hs.path("dir/d.txt")}; !slices.Equal(got, want) {
		t.Fatalf("the merge range's files %v, want %v", got, want)
	}
	// The folder's history lists only the commits that changed dir/, so a
	// choice across the branches is not a range there either.
	a.rootRepository().setHistory([]string{hs.path("dir")}, false)
	hs.settleGit()
	at = map[string]ui.Rect{}
	for _, name := range []string{"main D", "feat C", "main E", "main F"} {
		b, ok := tt.Find(name)
		if !ok {
			t.Fatalf("missing %s in the folder's history", name)
		}
		at[name] = b
	}
	click(0, "main D")
	click(ui.Shift, "feat C")
	if v := a.activeTab().diff; v == nil || v.commit == nil || v.commit.rng != nil || v.commit.hash != commitOf("feat C").Hash {
		t.Fatalf("the preview across the folder's branches: %+v", v)
	}
	// Commits that follow one another are a range, scoped to the folder.
	click(0, "main F")
	click(ui.Shift, "main E")
	v = a.activeTab().diff
	if v == nil || v.commit == nil || v.commit.rng == nil || v.commit.rng.count != 2 {
		t.Fatalf("the folder's range: %+v", v)
	}
	e, f := commitOf("main E"), commitOf("main F")
	if rng := v.commit.rng; rng.first != e.Hash || rng.last != f.Hash || len(e.Parents) == 0 || rng.base != e.Parents[0] {
		t.Fatalf("folder range %+v", *rng)
	}
	hs.settleDiff(v)
	got = rowFiles(v)
	slices.Sort(got)
	if want := []string{hs.path("dir/e.txt"), hs.path("dir/f.txt")}; !slices.Equal(got, want) {
		t.Fatalf("the folder range's files %v, want %v", got, want)
	}
}
