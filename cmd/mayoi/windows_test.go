package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"mayoi/internal/cli"
	"mayoi/internal/remote"
	"mayoi/internal/settings"
	"mayoi/internal/workspace"
	"mayoi/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestSplitPaths(t *testing.T) {
	root := workspaceFixture(t)
	fileURL := (&url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(root, "main.go"))}).String()
	got := argPaths([]string{"-psn_0_1", ".", "main.go", "internal/", root, "gone.go", "", fileURL}, root)
	folders, files := splitPaths(got)
	if !slices.Equal(folders, []string{root, filepath.Join(root, "internal")}) {
		t.Errorf("folders %v", folders)
	}
	if !slices.Equal(files, []string{filepath.Join(root, "main.go")}) {
		t.Errorf("files %v", files)
	}
}

// restoreWindows "none" starts on the welcome page only when the launch
// has nothing of its own to open: a folder, a file or a link.
func TestStartsOnWelcome(t *testing.T) {
	m := &mayoi{s: settings.Default()}
	if m.startsOnWelcome(nil) {
		t.Error("left the windows by default")
	}
	m.s.RestoreWindows = "none"
	if !m.startsOnWelcome(nil) {
		t.Error("restored the windows")
	}
	if m.startsOnWelcome([]string{"/tmp"}) {
		t.Error("left the windows of a launch with a folder")
	}
	m.pendingTargets = []cli.Target{{}}
	if m.startsOnWelcome(nil) {
		t.Error("left the windows of a launch with a link")
	}
}

// A second Mayoi started before the first is ready, with no settings
// or windows yet, leaves its folders and files for launch.
func TestSecondInstanceBeforeReady(t *testing.T) {
	root := workspaceFixture(t)
	m := &mayoi{}
	m.secondInstance([]string{"main.go", "internal"}, root)
	m.secondInstance(nil, root)
	want := []string{filepath.Join(root, "main.go"), filepath.Join(root, "internal")}
	if !slices.Equal(m.pending, want) {
		t.Errorf("pending %v, want %v", m.pending, want)
	}
	if len(m.wins) > 0 {
		t.Errorf("opened %d windows", len(m.wins))
	}
}

// A window that shows nothing takes a folder, also before it starts; one
// with tabs to restore does not.
func TestBlankWindow(t *testing.T) {
	s := settings.Default()
	w := s.NewWindow()
	a := newApp(&fakeHost{}, s, w)
	t.Cleanup(a.shutdown)
	if !a.blank() {
		t.Error("an empty window is not blank")
	}
	w.Columns = []settings.Column{{Tabs: []settings.Tab{{File: "/tmp/a.go"}}}}
	if a.blank() {
		t.Error("a window with tabs to restore is blank")
	}
	// The folder as the system spells it, with backslashes on Windows.
	w.Columns, w.Folder = nil, "/tmp/x/"
	if a.blank() || a.folder() != filepath.FromSlash("/tmp/x") {
		t.Errorf("a window of a folder: blank %v, folder %q", a.blank(), a.folder())
	}
}

// Recent folders open in the window, or with Cmd in a window of their
// own; a folder another window has open brings that one to the front.
func TestRecentFolderOpensInWhichWindow(t *testing.T) {
	root, other := workspaceFixture(t), workspaceFixture(t)
	s := settings.Default()
	s.Recent = []string{root, other}
	h := &fakeHost{others: []string{other}}
	a := newApp(h, s, s.NewWindow())
	t.Cleanup(a.shutdown)
	tt := ui.NewTester(a.view, 1200, 760)
	step(tt)
	if err := tt.ClickWith(ui.Cmd, "Open "+root); err != nil {
		t.Fatal(err)
	}
	step(tt)
	if !slices.Equal(h.windows, []string{root}) || a.root != "" {
		t.Fatalf("Cmd-click: windows %v, folder %q", h.windows, a.root)
	}
	tt.Click("Open " + other)
	step(tt)
	if a.root != "" || len(h.windows) != 1 {
		t.Fatalf("a folder of another window opened here: %q", a.root)
	}
	tt.Click("Open " + root)
	step(tt)
	if a.root != root || a.window.Folder != root {
		t.Fatalf("click: folder %q", a.root)
	}
}

func TestRecentFolderCmdEnter(t *testing.T) {
	root := workspaceFixture(t)
	s := settings.Default()
	s.Recent = []string{root}
	h := &fakeHost{}
	a := newApp(h, s, s.NewWindow())
	t.Cleanup(a.shutdown)
	tt := ui.NewTester(a.view, 1200, 760)
	step(tt)
	label := "Open " + root
	// Past every button of the sidebar and of START, however many it has.
	for range 30 {
		if tt.Focused(label) {
			break
		}
		tt.Key(0, ui.KeyTab)
		step(tt)
	}
	if !tt.Focused(label) {
		t.Fatal("Tab never reached the recent folder")
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	step(tt)
	step(tt)
	if !slices.Equal(h.windows, []string{root}) || a.root != "" {
		t.Fatalf("Cmd+Enter: windows %v, folder %q", h.windows, a.root)
	}
}

// The welcome page lists six recent folders, and More… opens the picker
// of them all.
func TestWelcomeMoreRecent(t *testing.T) {
	s := settings.Default()
	for range 8 {
		s.Recent = append(s.Recent, t.TempDir())
	}
	a := newApp(&fakeHost{}, s, s.NewWindow())
	t.Cleanup(a.shutdown)
	tt := ui.NewTester(a.view, 1200, 760)
	step(tt)
	if _, ok := tt.Find("Open " + s.Recent[6]); ok {
		t.Fatal("the welcome page lists a seventh recent folder")
	}
	if err := tt.Click(locales.MenuOpenRecentMore()); err != nil {
		t.Fatal(err)
	}
	step(tt)
	if !a.recents.open {
		t.Fatal("More… does not open the recent folders")
	}
}

// ⌃R shows the recent folders but the window's: ⏎ opens the one typed in
// the window, ⌘⏎ in a window of its own.
func TestOpenRecentPicker(t *testing.T) {
	root, third := workspaceFixture(t), workspaceFixture(t)
	// A name of its own to type: a temporary folder's, as 002, can be in
	// the random part of the others' paths too.
	other := filepath.Join(t.TempDir(), "elsewhere")
	if err := writeFixture(other); err != nil {
		t.Fatal(err)
	}
	s := settings.Default()
	s.Recent = []string{third, other}
	h := &fakeHost{}
	a := newApp(h, s, s.NewWindow())
	t.Cleanup(a.shutdown)
	a.openFolder(root)
	if h.recentChanges != 1 || s.Recent[0] != root {
		t.Fatalf("opening a folder: %d changes, recent %v", h.recentChanges, s.Recent)
	}
	tt := ui.NewTester(a.view, 1200, 760)
	step(tt)
	tt.Key(ui.Ctrl, ui.KeyR)
	step(tt)
	step(tt)
	if !a.recents.open || !slices.Equal(a.recents.dirs, []string{third, other}) {
		t.Fatalf("⌃R: open %v, folders %v", a.recents.open, a.recents.dirs)
	}
	tt.Type(filepath.Base(other))
	step(tt)
	tt.Key(ui.Cmd, ui.KeyEnter)
	step(tt)
	step(tt)
	if a.recents.open || !slices.Equal(h.windows, []string{other}) || a.root != root {
		t.Fatalf("⌘⏎: open %v, windows %v, folder %q", a.recents.open, h.windows, a.root)
	}
	tt.Key(ui.Ctrl, ui.KeyR)
	step(tt)
	step(tt)
	tt.Key(0, ui.KeyEnter)
	step(tt)
	step(tt)
	if a.recents.open || a.root != third || len(h.windows) != 1 {
		t.Fatalf("⏎: open %v, folder %q, windows %v", a.recents.open, a.root, h.windows)
	}
}

// File → Open Recent lists the recent folders but the window's, and runs
// the command that opens one in the window it was chosen in.
func TestOpenRecentMenu(t *testing.T) {
	root, other := workspaceFixture(t), workspaceFixture(t)
	s := settings.Default()
	s.Recent = []string{other, filepath.Join(t.TempDir(), "gone")}
	h := &fakeHost{}
	a := newApp(h, s, s.NewWindow())
	t.Cleanup(a.shutdown)
	a.openFolder(root)
	var ran []string
	m := a.menu(false, func(id string, _ *mygo.Window) { ran = append(ran, id) })
	var recent []*mygo.MenuItem
	for _, top := range m.Items() {
		for _, it := range top.Submenu {
			if it.Label == "Open Recent" {
				recent = it.Submenu
			}
		}
	}
	var labels []string
	for _, it := range recent {
		labels = append(labels, it.Label)
	}
	want := []string{shortenHome(other), "", "More…", "", "Clear Recently Opened"}
	if !slices.Equal(labels, want) {
		t.Fatalf("Open Recent: %q, want %q", labels, want)
	}
	recent[0].Click(recent[0], nil)
	if !slices.Equal(ran, []string{recentCommand + other}) {
		t.Fatalf("ran %v", ran)
	}
	a.run(ran[0])
	if a.root != other {
		t.Errorf("the recent folder's command opened %q", a.root)
	}
	a.run("file.clearRecent")
	if len(s.Recent) != 0 || h.recentChanges != 3 {
		t.Errorf("clear: recent %v, %d changes", s.Recent, h.recentChanges)
	}
}

// A terminal keeps ⌃R, with which shells search their history.
func TestOpenRecentLeavesTerminalCtrlR(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a shell")
	}
	hs := newHarness(t, true)
	a, tt := hs.a, hs.tt
	a.openFile(hs.path("main.go"), true)
	a.run("view.terminal")
	hs.settle()
	tt.Key(ui.Ctrl, ui.KeyR)
	hs.settle()
	if a.recents.open {
		t.Error("⌃R in the terminal opened the recent folders")
	}
	a.focusColumn()
	hs.settle()
	tt.Key(ui.Ctrl, ui.KeyR)
	hs.settle()
	if !a.recents.open {
		t.Error("⌃R outside the terminal did not open the recent folders")
	}
	a.closeTerminals()
}

// pickerHost is the host of a project of a rail fixture, whose picker of
// the recent folders lists the rail's projects and shows the open ones.
type pickerHost struct {
	*fakeHost
	d *desktop
}

func (h pickerHost) railProjects() []*app       { return h.d.railProjects() }
func (h pickerHost) showFolder(dir string) bool { return h.d.showFolder(dir) }

// With project tabs, ⌃R lists the recent folders, the window's among
// them, then every project of the rail they leave out, in the rail's
// order: past the ten recent ones, once each, without blank tabs, and
// with recent history cleared. ⏎ shows a project's tab, ⌘ a window.
func TestRecentPickerRailProjects(t *testing.T) {
	root := filepath.Join(t.TempDir(), "homebase")
	if err := writeFixture(root); err != nil {
		t.Fatal(err)
	}
	dir := func(name string) string {
		d := filepath.Join(t.TempDir(), name)
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
		return d
	}
	var recentOnly []string
	for i := range 7 {
		recentOnly = append(recentOnly, dir(fmt.Sprintf("old%d", i)))
	}
	both := dir("bothplaces")
	appA, appB := dir("app"), dir("app")
	aged, aged2 := dir("agedout"), dir("agedtoo")
	remoteDir := remote.Path("devbox", "/srv/api")
	rail := []string{root, both, appA, "", remoteDir, appB, aged, aged2}
	for i := range 5 {
		rail = append(rail, dir(fmt.Sprintf("tab%d", i)))
	}
	f, hs, tt := railFixture(t, rail...)
	if len(f.tabs) <= 10 {
		t.Fatalf("%d project tabs", len(f.tabs))
	}
	a := hs[0].a
	fh := a.host.(*fakeHost)
	a.host = pickerHost{fh, hs[0]}
	s := a.settings
	// Ten recent ones: the window's, one of the rail, the remote one as
	// written otherwise, and seven of no project.
	s.Recent = append([]string{both, root, "/ssh:devbox//srv/api/"}, recentOnly...)

	open := func() {
		t.Helper()
		tt.Key(ui.Ctrl, ui.KeyR)
		step(tt)
		step(tt)
		if !a.recents.open {
			t.Fatal("⌃R does not open the recent folders")
		}
	}
	// choose types query, moves to the row of dir among those it
	// matches, which the random part of a temporary path can add to,
	// and presses ⏎ with mods.
	choose := func(query, dir string, mods ui.Modifiers) {
		t.Helper()
		open()
		tt.Type(query)
		step(tt)
		at := slices.IndexFunc(a.recents.results, func(m workspace.Match) bool { return a.recents.dirs[m.Index] == dir })
		if at < 0 {
			t.Fatalf("%q does not match %s", query, dir)
		}
		for range at {
			tt.Key(0, ui.KeyDown)
			step(tt)
		}
		tt.Key(mods, ui.KeyEnter)
		step(tt)
		step(tt)
		if a.recents.open {
			t.Fatal("the picker stays open")
		}
	}

	open()
	want := append(slices.Clone(s.Recent), appA, appB, aged, aged2)
	want = append(want, rail[8:]...)
	if !slices.Equal(a.recents.dirs, want) {
		t.Fatalf("folders\n%v\nwant\n%v", a.recents.dirs, want)
	}
	if len(a.recents.results) != len(want) {
		t.Fatalf("%d rows without a query, want %d", len(a.recents.results), len(want))
	}
	// The two of one name, told apart by the folders they are in.
	if a.recents.names[len(s.Recent)] == a.recents.names[len(s.Recent)+1] {
		t.Fatalf("two projects named app share a row name %q", a.recents.names[len(s.Recent)])
	}
	tt.Key(0, ui.KeyEscape)
	step(tt)

	// ⏎ on the project shown leaves it, opening nothing.
	choose(filepath.Base(root), root, 0)
	if f.active != hs[0] || len(fh.windows) != 0 || len(f.tabs) != len(rail) {
		t.Fatalf("⏎ on the window's: active %v, windows %v", f.active == hs[0], fh.windows)
	}
	// ⌘⏎ and ⌘-click open a window, as they do.
	choose("agedtoo", aged2, ui.Cmd)
	open()
	tt.Type("agedout")
	step(tt)
	if err := tt.ClickWith(ui.Cmd, locales.RecentOpenLabel(aged)); err != nil {
		t.Fatal(err)
	}
	step(tt)
	step(tt)
	if !slices.Equal(fh.windows, []string{aged2, aged}) || f.active != hs[0] {
		t.Fatalf("⌘: windows %v", fh.windows)
	}

	// Cleared, the recent ones leave the rail's projects.
	s.ClearRecent()
	open()
	var live []string
	for _, d := range rail {
		if d != "" {
			live = append(live, d)
		}
	}
	if !slices.Equal(a.recents.dirs, live) {
		t.Fatalf("cleared: folders %v, want %v", a.recents.dirs, live)
	}
	tt.Key(0, ui.KeyEscape)
	step(tt)

	// The remote project, not started, keeps its path, so the window
	// finds its tab, and ⌘⏎ asks for it as Mayoi writes it, on Windows
	// too.
	if got := hs[4].a.folder(); got != remoteDir {
		t.Fatalf("the remote project's folder %q, want %q", got, remoteDir)
	}
	if f.m.showing(remoteDir) != hs[4] {
		t.Fatal("the remote project's tab is not found by its folder")
	}
	choose("devbox", remoteDir, ui.Cmd)
	if !slices.Equal(fh.windows, []string{aged2, aged, remoteDir}) || f.active != hs[0] {
		t.Fatalf("⌘⏎ on the remote one: windows %v", fh.windows)
	}

	// ⏎ on another project shows its tab, as it was.
	choose("tab3", rail[len(rail)-2], 0)
	if f.active != hs[len(hs)-2] || len(f.tabs) != len(rail) || len(fh.windows) != 3 {
		t.Fatalf("⏎ on tab3: shown %q, %d tabs, windows %v", f.active.a.folder(), len(f.tabs), fh.windows)
	}
}

// A folder or file on a WSL share, as WSL's programs and the Explorer give
// them to Windows, is its WSL folder's when wsl can run there: the mayoi
// command opens such a file, and runs commands, in that folder's window.
func TestWSLShareIsTheWSLFolder(t *testing.T) {
	old := hostOS
	t.Cleanup(func() { hostOS = old })
	share := `\\wsl.localhost\Ubuntu\home\me\app`
	hostOS = "linux"
	if got := fromWSLShare(share); got != share {
		t.Errorf("Linux: %q", got)
	}
	hostOS = "windows"
	t.Setenv("PATH", t.TempDir())
	if got := fromWSLShare(share); got != share {
		t.Errorf("Windows without wsl: %q", got)
	}
	installFakeWSL(t)
	if got := fromWSLShare(share); got != "/wsl:Ubuntu/home/me/app" {
		t.Errorf("Windows: %q", got)
	}

	root := workspaceFixture(t)
	s := settings.Default()
	m := &mayoi{s: s}
	for _, dir := range []string{root, "/wsl:Ubuntu/home/me/app"} {
		w := s.NewWindow()
		w.Folder = dir
		h := &desktop{m: m, a: newApp(&fakeHost{}, s, w)}
		t.Cleanup(h.a.shutdown)
		m.wins = append(m.wins, h)
	}
	local, wsl := m.wins[0], m.wins[1]
	if win, p := m.fileWindow(nil, share+`\cmd\main.go`); win != wsl || p != "/wsl:Ubuntu/home/me/app/cmd/main.go" {
		t.Errorf("a file of the WSL folder: in the WSL window %v, as %q", win == wsl, p)
	}
	other := `\\wsl$\Debian\home\me\notes.md`
	if win, p := m.fileWindow(nil, other); win != nil || p != other {
		t.Errorf("a file of no window's folder: in %v, as %q", win, p)
	}
	for _, c := range []struct {
		req  cli.Request
		want *desktop
	}{
		{cli.Request{Cwd: share + `\cmd`}, wsl},
		{cli.Request{Cwd: root}, local},
		{cli.Request{Cwd: root, Window: `\\wsl$\Ubuntu\home\me\app`}, wsl},
	} {
		if got, err := m.target(c.req); err != nil || got != c.want {
			t.Errorf("%+v: in the WSL window %v, %v", c.req, got == wsl, err)
		}
	}
}
