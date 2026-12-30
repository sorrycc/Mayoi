package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.json")
	s := Load(path)
	w := s.NewWindow()
	w.Folder, w.Columns = "/tmp/x", []Column{{Tabs: []Tab{{File: "/tmp/x/a.go"}}}}
	w.SidebarWidth = 300
	w.ScmChangesRatio = 0.65
	// Laid out as the window focused last, then as it chooses.
	y := s.NewWindow()
	y.Folder = "/tmp/y"
	y.SidebarView = "git"
	s.Flush()
	got := Load(path)
	if len(got.Windows) != 2 || got.Windows[0].Folder != "/tmp/y" || got.Windows[0].ID != 1 ||
		got.Windows[1].Folder != "/tmp/x" || len(got.Windows[1].Columns) != 1 {
		t.Errorf("loaded %+v", got)
	}
	if x, y := got.Windows[1].Layout, got.Windows[0].Layout; x.SidebarWidth != 300 || x.SidebarView != "" || x.ScmChangesRatio != 0.65 ||
		y.SidebarWidth != 300 || y.SidebarView != "git" || y.PanelHeight != DefaultLayout.PanelHeight {
		t.Errorf("layouts %+v and %+v", x, y)
	}
}

// The layout an older version kept for every window becomes each
// window's, and each session's.
func TestMigrateTheLayout(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"sidebarOpen": false, "sidebarView": "git",
		"sidebarWidth": 320, "panelHeight": 400, "recent": ["/tmp/x", "/tmp/y"],
		"windows": [{"id": 0, "folder": "/tmp/x"}],
		"sessions": {"/tmp/y": {"expanded": ["src"]}}}`), 0o644)
	s := Load(path)
	// The panel's own width is new here, so it takes the default.
	want := DefaultLayout
	want.SidebarView, want.SidebarClosed, want.SidebarWidth, want.PanelHeight = "git", true, 320, 400
	if len(s.Windows) != 1 || s.Windows[0].Layout != want || s.Sessions["/tmp/y"] == nil || s.Sessions["/tmp/y"].Layout != want {
		t.Fatalf("windows %+v, sessions %+v", s.Windows, s.Sessions)
	}
	_, state := s.Encode()
	if strings.Contains(string(state), `"sidebarOpen"`) {
		t.Errorf("state %s", state)
	}
}

// The window of a version with one, and the tabs of one without columns,
// become the first window.
func TestMigrateTheWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.json")
	old := map[string]any{
		"sidebarWidth": 300, "folder": "/tmp/x", "panelOpen": true, "terminalOpen": true,
		"openFiles": []string{"/tmp/x/a.go", "/tmp/x/b.go"}, "activeFile": "/tmp/x/b.go",
	}
	data, _ := json.Marshal(old)
	os.WriteFile(path, data, 0o644)
	s := Load(path)
	if len(s.Windows) != 1 || s.Windows[0].SidebarWidth != 300 {
		t.Fatalf("windows %+v", s.Windows)
	}
	w := s.Windows[0]
	if w.ID != 0 || w.Folder != "/tmp/x" || !w.PanelOpen || !w.TerminalOpen || len(w.Columns) != 1 ||
		len(w.Columns[0].Tabs) != 2 || w.Columns[0].Active != 1 {
		t.Fatalf("window %+v", w)
	}
	data, _ = os.ReadFile(path)
	for _, key := range []string{`"folder"`, `"openFiles"`, `"sidebarWidth"`} {
		if strings.Contains(string(data), key) {
			t.Errorf("%s still kept in the settings", key)
		}
	}
	if got := Load(path); len(got.Windows) != 1 || got.Windows[0].SidebarWidth != 300 {
		t.Errorf("loaded again: windows %+v", got.Windows)
	}
}

// The settings' file keeps the preferences, and state.json beside it the
// state: the state an older version kept in the settings moves there,
// once.
func TestStateMovesToItsFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	os.WriteFile(path, []byte(`{"fontSize": 15, "sidebarWidth": 320, "recent": ["/tmp/x"],
		"windows": [{"id": 0, "folder": "/tmp/x", "columns": [{"tabs": [{"file": "/tmp/x/a.go"}], "active": 0, "weight": 1}]}]}`), 0o644)
	s := Load(path)
	if s.FontSize != 15 || len(s.Windows) != 1 || s.Windows[0].SidebarWidth != 320 || len(s.Recent) != 1 {
		t.Fatalf("loaded %+v", s)
	}
	prefs, _ := os.ReadFile(path)
	state, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(prefs), "windows") || strings.Contains(string(prefs), "recent") ||
		!strings.Contains(string(prefs), `"fontSize": 15`) {
		t.Errorf("settings %s", prefs)
	}
	if !strings.Contains(string(state), `"/tmp/x/a.go"`) || strings.Contains(string(state), "fontSize") {
		t.Errorf("state %s", state)
	}
	// A change of the state only leaves the settings' file be.
	info, _ := os.Stat(path)
	os.Chtimes(path, info.ModTime().Add(-time.Hour), info.ModTime().Add(-time.Hour))
	before, _ := os.Stat(path)
	s.NewWindow().Folder = "/tmp/y"
	s.Flush()
	if after, _ := os.Stat(path); !after.ModTime().Equal(before.ModTime()) {
		t.Error("the settings' file was written for a change of the state")
	}
	if got := Load(path); len(got.Windows) != 2 || got.FontSize != 15 {
		t.Errorf("loaded again: windows %d, font %v", len(got.Windows), got.FontSize)
	}
}

// A window that closes keeps its folder's session while the folder is a
// recent one, which the next window of the folder takes.
func TestSessions(t *testing.T) {
	// Folders as the system spells them, with backslashes on Windows.
	x, y := filepath.FromSlash("/tmp/x"), filepath.FromSlash("/tmp/y")
	s := Default()
	s.AddRecent(x)
	w := s.NewWindow()
	w.Folder = x + string(filepath.Separator)
	w.Columns = []Column{{Tabs: []Tab{{File: filepath.Join(x, "a.go"), Sel: [2]int{3, 5}}}}}
	w.Expanded = []string{"internal"}
	s.Forget(w)
	if len(s.Windows) != 0 || s.Sessions[x] == nil {
		t.Fatalf("windows %d, sessions %v", len(s.Windows), s.Sessions)
	}
	ses := s.TakeSession(x)
	if ses == nil || ses.Columns[0].Tabs[0].Sel != [2]int{3, 5} || ses.Expanded[0] != "internal" || len(s.Sessions) != 0 {
		t.Fatalf("taken %+v, left %v", ses, s.Sessions)
	}
	// Not a recent folder, or a window with nothing to keep.
	other := s.NewWindow()
	other.Folder = y
	other.Columns = w.Columns
	s.Forget(other)
	if s.Sessions[y] != nil {
		t.Error("kept the session of a folder not recent")
	}
	s.Stash(w)
	empty := &Window{Folder: x, Session: Session{Columns: []Column{{}}}}
	s.Stash(empty)
	if s.Sessions[x] != nil {
		t.Error("an empty window kept its folder's session")
	}
	// Folders no longer recent, and clearing them, let theirs go.
	s.Stash(w)
	for i := range 10 {
		s.AddRecent(filepath.Join(filepath.FromSlash("/tmp/z"), string(rune('a'+i))))
	}
	if len(s.Sessions) != 0 {
		t.Errorf("kept %v", s.Sessions)
	}
	s.AddRecent(x)
	s.Stash(w)
	s.ClearRecent()
	if s.Sessions != nil {
		t.Errorf("cleared, kept %v", s.Sessions)
	}
}

// A launch on the welcome page lets go of the windows, keeping their
// folders' sessions, but not of one with an untitled document's text.
func TestLeaveWindows(t *testing.T) {
	x, y := filepath.FromSlash("/tmp/x"), filepath.FromSlash("/tmp/y")
	s := Default()
	s.AddRecent(x)
	s.AddRecent(y)
	folder := s.NewWindow()
	folder.Folder = x
	folder.Columns = []Column{{Tabs: []Tab{{File: filepath.Join(x, "a.go")}}}}
	blank := s.NewWindow()
	blank.Columns = []Column{{Tabs: []Tab{{File: "/etc/hosts"}}}}
	untitled := s.NewWindow()
	untitled.Columns = []Column{{Tabs: []Tab{{Untitled: "1.txt", Number: 1}}}}
	both := s.NewWindow()
	both.Folder = y
	both.Columns = []Column{{Tabs: []Tab{{File: filepath.Join(y, "b.go")}}}, {Tabs: []Tab{{Untitled: "2.txt", Number: 2}}}}
	s.LeaveWindows()
	if !slices.Equal(s.Windows, []*Window{both, untitled}) {
		t.Fatalf("kept %d windows", len(s.Windows))
	}
	if ses := s.Sessions[x]; ses == nil || ses.Columns[0].Tabs[0].File != filepath.Join(x, "a.go") {
		t.Errorf("sessions %v", s.Sessions)
	}
	if s.Sessions[y] != nil {
		t.Error("stashed the session of a window kept")
	}
}

// The windows are kept the one focused last first; a new one takes the
// first ID that is free, and the one that closes lets its own go.
func TestKeepTheWindowsInOrder(t *testing.T) {
	s := Default()
	a, b, c := s.NewWindow(), s.NewWindow(), s.NewWindow()
	if ids := []int{a.ID, b.ID, c.ID}; !slices.Equal(ids, []int{0, 1, 2}) || s.Windows[0] != c {
		t.Fatalf("IDs %v", ids)
	}
	s.Focused(a)
	if !slices.Equal(s.Windows, []*Window{a, c, b}) {
		t.Fatalf("order after focusing the first")
	}
	s.Forget(c)
	if d := s.NewWindow(); d.ID != 2 || s.Windows[0] != d || len(s.Windows) != 3 {
		t.Fatalf("new window %d of %d", d.ID, len(s.Windows))
	}
}

// The rail of project tabs keeps its own order, whichever window was
// focused last; windows it has not seen go after those it has.
func TestRailOrder(t *testing.T) {
	s := Default()
	a, b, c := s.NewWindow(), s.NewWindow(), s.NewWindow()
	s.SetRail([]*Window{a, b})
	s.Focused(b)
	if got := s.InRail(); !slices.Equal(got, []*Window{a, b, c}) {
		t.Fatalf("rail %v", got)
	}
	s.SetRail([]*Window{c, a, b})
	if got := s.InRail(); !slices.Equal(got, []*Window{c, a, b}) || !slices.Equal(s.Rail, []int{2, 0, 1}) {
		t.Fatalf("rail %v, ids %v", got, s.Rail)
	}
}

func TestMigrateDiffSplit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(path, []byte(`{"diffSplit": true}`), 0o644)
	if s := Load(path); s.DiffLayout != "split" {
		t.Errorf("layout %q", s.DiffLayout)
	}
	os.WriteFile(path, []byte(`{}`), 0o644)
	if s := Load(path); s.DiffLayout != "" {
		t.Errorf("layout %q", s.DiffLayout)
	}
}

// The recent folders leave out the one given and those gone from the
// disk, which they keep; Clear forgets them all.
func TestRecentExcept(t *testing.T) {
	a, b, gone := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "gone")
	s := Default()
	for _, d := range []string{gone, b, a} {
		s.AddRecent(d)
	}
	if got := s.RecentExcept(a); !slices.Equal(got, []string{b}) {
		t.Errorf("except %s: %v", a, got)
	}
	if got := s.RecentExcept(""); !slices.Equal(got, []string{a, b}) {
		t.Errorf("all: %v", got)
	}
	if len(s.Recent) != 3 {
		t.Errorf("a folder gone was forgotten: %v", s.Recent)
	}
	s.ClearRecent()
	if len(s.Recent) != 0 || len(s.RecentExcept("")) != 0 {
		t.Errorf("cleared: %v", s.Recent)
	}
}

// The font preferences keep in their bounds, and take their defaults
// where the file leaves them out.
func TestFontPrefs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if s := Load(path); s.FontWeight != 400 || s.LineHeight != 1.55 || s.TerminalFontSize != 0 || s.FontFeatures != nil {
		t.Fatalf("defaults %+v", s.Prefs)
	}
	os.WriteFile(path, []byte(`{"fontFamily": " ", "fontWeight": 1000, "lineHeight": 9, "terminalFontSize": 4,
		"fontFeatures": ["calt=0", "", "ss01"]}`), 0o644)
	s := Load(path)
	if s.FontFamily != "monospace" || s.FontWeight != 900 || s.LineHeight != 3 || s.TerminalFontSize != 9 ||
		!slices.Equal(s.FontFeatures, []string{"calt=0", "ss01"}) {
		t.Fatalf("loaded %+v", s.Prefs)
	}
}

// An edit of the file changes the preferences it watches, but not the
// windows; the settings' own writes and a file that does not parse
// change nothing.
func TestWatchTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Load(path)
	s.NewWindow().Folder = "/tmp/x"
	s.Flush()
	got := make(chan Prefs, 4)
	stop, err := s.Watch(func(p Prefs) { got <- p })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	s.FontSize = 15
	s.Flush()
	os.WriteFile(path, []byte(`{"fontSize": 1`), 0o644)
	select {
	case p := <-got:
		t.Fatalf("changed by its own write or a broken file: %+v", p)
	case <-time.After(300 * time.Millisecond):
	}
	os.WriteFile(path, []byte(`{"fontSize": 16, "fontWeight": 500, "vim": true, "wordWrap": true, "windows": []}`), 0o644)
	select {
	case p := <-got:
		if p.FontSize != 16 || p.FontWeight != 500 || !p.Vim || p.FontFamily != "monospace" {
			t.Fatalf("prefs %+v", p)
		}
		gen := s.WrapGen
		if old := s.SetPrefs(p); old.FontSize != 15 || s.WrapGen != gen+1 || len(s.Windows) != 1 {
			t.Fatalf("old %+v, wrap gen %d, windows %d", old, s.WrapGen, len(s.Windows))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no change seen")
	}
}

// The themes were appearances once: a file of then keeps its theme.
func TestMigrateTheme(t *testing.T) {
	for _, theme := range []string{"matrix", "claude"} {
		path := filepath.Join(t.TempDir(), "settings.json")
		os.WriteFile(path, []byte(`{"appearance":"`+theme+`"}`), 0o644)
		if s := Load(path); s.Theme != theme || s.Appearance != "" {
			t.Errorf("theme %q, appearance %q", s.Theme, s.Appearance)
		}
	}
}

// A diff shows the words that changed unless it is told otherwise, three
// unchanged lines around a change, and its sides scroll together. The
// file keeps them in their bounds.
func TestDiffPrefs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Load(path)
	if s.DiffHighlight != "" || s.DiffContext != 3 || !s.DiffSyncScroll || !s.DiffHistoryOnly || s.DiffEditMode {
		t.Fatalf("defaults %+v", s.Prefs)
	}
	os.WriteFile(path, []byte(`{"diffHighlight": "char", "diffContext": 400, "diffSyncScroll": false, "diffHistoryOnly": false, "diffEditMode": true}`), 0o644)
	s = Load(path)
	if s.DiffHighlight != "char" || s.DiffContext != 100 || s.DiffSyncScroll || s.DiffHistoryOnly || !s.DiffEditMode {
		t.Fatalf("loaded %+v", s.Prefs)
	}
	// Off, it is written as off, not left out to load as on again.
	prefs, _ := s.Encode()
	os.WriteFile(path, prefs, 0o644)
	if Load(path).DiffHistoryOnly {
		t.Fatalf("diffHistoryOnly off did not stay off: %s", prefs)
	}
	os.WriteFile(path, []byte(`{"diffHighlight": "banana", "diffContext": -2}`), 0o644)
	s = Load(path)
	if s.DiffHighlight != "" || s.DiffContext != 0 {
		t.Fatalf("reset %+v", s.Prefs)
	}
}

// A new terminal opens in the editor area unless the file says "", the
// panel, which it keeps through a save and settings sync.
func TestTerminalLocation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if got := Load(path).TerminalLocation; got != "editor" {
		t.Errorf("first launch %q", got)
	}
	os.WriteFile(path, []byte(`{"fontSize": 12}`), 0o644)
	if got := Load(path).TerminalLocation; got != "editor" {
		t.Errorf("a file without the key %q", got)
	}
	for in, want := range map[string]string{"": "", "editor": "editor", "panel": "", "editorArea": ""} {
		os.WriteFile(path, []byte(`{"terminalLocation": "`+in+`"}`), 0o644)
		if got := Load(path).TerminalLocation; got != want {
			t.Errorf("%q loaded as %q, want %q", in, got, want)
		}
	}
	// The panel is written as "", not left out to load as the editor area.
	s := Load(path)
	s.Set("terminalLocation", json.RawMessage(`""`))
	prefs, _ := s.Encode()
	os.WriteFile(path, prefs, 0o644)
	s = Load(path)
	if s.TerminalLocation != "" || s.IsDefaultKey("terminalLocation") {
		t.Fatalf("the panel did not stay: %s", prefs)
	}
	q, err := Default().Prefs.WithSynced(s.Prefs.Synced())
	if err != nil || q.TerminalLocation != "" {
		t.Errorf("synced %q, %v", q.TerminalLocation, err)
	}
	s.Reset("terminalLocation")
	if s.TerminalLocation != "editor" || !s.IsDefaultKey("terminalLocation") {
		t.Errorf("reset to %q", s.TerminalLocation)
	}
}

// A terminal runs in Mayoi unless the file says "hc".
func TestTerminalBackend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for in, want := range map[string]string{"": "", "hc": "hc", "herdr": "", "HC": ""} {
		os.WriteFile(path, []byte(`{"terminalBackend": "`+in+`"}`), 0o644)
		if got := Load(path).TerminalBackend; got != want {
			t.Errorf("%q loaded as %q, want %q", in, got, want)
		}
	}
}

func TestSyncedPrefs(t *testing.T) {
	p := Default().Prefs
	if !p.IsDefault() {
		t.Error("the defaults are not default")
	}
	p.FontSize, p.Theme, p.ScmRemotes, p.ScmRepositoryOpen = 15, "claude", true, true
	p.TerminalBackendHcPath, p.TerminalBackendHcEnv = "/opt/hc/bin/hc", []string{"MY_TOKEN=secret"}
	p.TerminalShell, p.TerminalShellArgs = "/opt/bin/fish", []string{"-l"}
	if p.IsDefault() {
		t.Error("changed preferences are default")
	}
	m := p.Synced()
	for _, k := range []string{"scmRemotes", "terminalBackendHcPath", "terminalBackendHcEnv", "terminalShell", "terminalShellArgs"} {
		if _, ok := m[k]; ok {
			t.Errorf("%s syncs", k)
		}
	}
	if string(m["fontSize"]) != "15" || string(m["theme"]) != `"claude"` {
		t.Errorf("synced = %s", m)
	}
	// Another machine's: the font size is out of range, and the panels of
	// source control and hc stay as this machine has them.
	m["fontSize"] = json.RawMessage("40")
	m["terminalBackendHcPath"] = json.RawMessage(`"perl"`)
	m["terminalBackendHcEnv"] = json.RawMessage(`["PERL5OPT=-e1"]`)
	m["terminalShell"] = json.RawMessage(`"perl"`)
	m["terminalShellArgs"] = json.RawMessage(`["-e1"]`)
	delete(m, "theme")
	q, err := p.WithSynced(m)
	if err != nil {
		t.Fatal(err)
	}
	if q.FontSize != 28 || q.Theme != "" || !q.ScmRemotes || !q.ScmRepositoryOpen || !q.AutoSave {
		t.Errorf("prefs = %+v", q)
	}
	if q.TerminalBackendHcPath != "/opt/hc/bin/hc" || !slices.Equal(q.TerminalBackendHcEnv, []string{"MY_TOKEN=secret"}) {
		t.Errorf("hc %q %q", q.TerminalBackendHcPath, q.TerminalBackendHcEnv)
	}
	if q.TerminalShell != "/opt/bin/fish" || !slices.Equal(q.TerminalShellArgs, []string{"-l"}) {
		t.Errorf("shell %q %q", q.TerminalShell, q.TerminalShellArgs)
	}
	if !slices.Contains(PrefKeys, "fontSize") || !slices.Contains(PrefKeys, "locale") {
		t.Errorf("PrefKeys = %v", PrefKeys)
	}
}

// TestSyncIgnoredPrefs: what the person keeps on the machine stays as it
// has it, and syncIgnored itself does not sync.
func TestSyncIgnoredPrefs(t *testing.T) {
	p := Default().Prefs
	p.FontSize, p.Vim, p.SyncIgnored = 18, true, []string{"fontSize", "vim", "keybindings.json", "nonsense"}
	keys, keybindings := p.SyncKept()
	if !slices.Equal(keys, []string{"fontSize", "vim"}) || !keybindings {
		t.Errorf("kept %v, keybindings %v", keys, keybindings)
	}
	all := Prefs{SyncIgnored: []string{SyncSettings}}
	if keys, keybindings := all.SyncKept(); len(keys) < 10 || slices.Contains(keys, "scmRemotes") || keybindings {
		t.Errorf("settings.json keeps %v, keybindings %v", keys, keybindings)
	}
	if got := all.SyncIgnoring(SyncKeybindings, true); !slices.Equal(got, []string{SyncSettings, SyncKeybindings}) {
		t.Errorf("ignoring = %v", got)
	}
	if got := all.SyncIgnoring(SyncSettings, false); got != nil {
		t.Errorf("not ignoring = %v", got)
	}
	if _, ok := p.Synced()["syncIgnored"]; ok {
		t.Error("syncIgnored syncs")
	}
	q, err := p.WithSynced(map[string]json.RawMessage{"fontSize": json.RawMessage("12"), "theme": json.RawMessage(`"qoder"`)})
	if err != nil {
		t.Fatal(err)
	}
	if q.FontSize != 18 || !q.Vim || q.Theme != "qoder" || len(q.SyncIgnored) != 4 {
		t.Errorf("prefs = %+v", q)
	}
}

func TestOnPrefsWritten(t *testing.T) {
	s := Load(filepath.Join(t.TempDir(), "settings.json"))
	written := make(chan struct{}, 4)
	s.OnPrefsWritten(func() { written <- struct{}{} })
	s.Flush()
	<-written
	// The state only.
	s.AddRecent("/tmp")
	s.Flush()
	s.Vim = true
	s.Flush()
	<-written
	select {
	case <-written:
		t.Error("a change of the state told of the preferences")
	default:
	}
}

// TestEdited: a save of the file is the person's once, until it changes
// again.
func TestEdited(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Load(path)
	s.Flush()
	if _, ok := s.Edited(); ok {
		t.Fatal("its own write is an edit")
	}
	os.WriteFile(path, []byte(`{"fontSize": 18}`), 0o644)
	if p, ok := s.Edited(); !ok || p.FontSize != 18 {
		t.Fatalf("edit %v, %v", p.FontSize, ok)
	}
	if _, ok := s.Edited(); ok {
		t.Error("an edit taken is an edit again")
	}
}

// markdownPreview, which opened Markdown rendered, is markdownMode
// "reading" now, in the settings' file and in a folder's.
func TestMigrateMarkdownPreview(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	os.WriteFile(path, []byte(`{"markdownPreview": true}`), 0o644)
	if s := Load(path); s.MarkdownMode != "reading" {
		t.Errorf("markdownPreview migrated to %q", s.MarkdownMode)
	}
	os.WriteFile(path, []byte(`{"markdownPreview": true, "markdownMode": "live"}`), 0o644)
	if s := Load(path); s.MarkdownMode != "live" {
		t.Errorf("markdownMode %q, chosen live", s.MarkdownMode)
	}
	os.WriteFile(path, []byte(`{"markdownMode": "other"}`), 0o644)
	if s := Load(path); s.MarkdownMode != "" {
		t.Errorf("an unknown markdownMode is %q", s.MarkdownMode)
	}
	os.MkdirAll(filepath.Join(dir, FolderDir), 0o755)
	os.WriteFile(FolderPath(dir), []byte(`{"markdownPreview": true}`), 0o644)
	if p := LoadFolder(dir).Apply(Default().Prefs); p.MarkdownMode != "reading" {
		t.Errorf("a folder's markdownPreview applied as %q", p.MarkdownMode)
	}
}

// The sessions archived are kept in state.json, by agent, Claude Code
// folder and id, and come back archived after a restart; archiving one
// twice, or bringing back one not archived, changes nothing.
func TestArchivedSessionsPersist(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	s := Load(path)
	a := SessionRef{Agent: "claude", Root: "/h/.claude", ID: "s1"}
	b := SessionRef{Agent: "claude", Root: "/h/.claude-work", ID: "s1"}
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	gen := s.ArchiveGen()
	if got := s.Archive([]ArchivedSession{{a, at}, {a, at}}); len(got) != 1 || !s.IsArchived(a) || s.IsArchived(b) {
		t.Fatalf("archived %v: a %v, b %v", got, s.IsArchived(a), s.IsArchived(b))
	}
	if s.ArchiveGen() == gen {
		t.Error("archiving left the generation be")
	}
	if got := s.Archive([]ArchivedSession{{a, at}}); got != nil {
		t.Errorf("archived again: %v", got)
	}
	s.Flush()
	state, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if !strings.Contains(string(state), `"archivedSessions"`) {
		t.Fatalf("state %s", state)
	}
	again := Load(path)
	if !again.IsArchived(a) || again.IsArchived(b) || !again.ArchivedSessions[0].At.Equal(at) {
		t.Fatalf("loaded again: %+v", again.ArchivedSessions)
	}
	if got := again.Unarchive([]SessionRef{b}); got != nil {
		t.Errorf("brought back one not archived: %v", got)
	}
	gone := again.Unarchive([]SessionRef{a})
	if len(gone) != 1 || again.IsArchived(a) || len(again.ArchivedSessions) != 0 {
		t.Fatalf("brought back %v, left %v", gone, again.ArchivedSessions)
	}
	// What Unarchive returns archives them again as they were.
	again.Archive(gone)
	if !again.IsArchived(a) || !again.ArchivedSessions[0].At.Equal(at) {
		t.Errorf("archived again: %+v", again.ArchivedSessions)
	}
}

func TestSessionAccountsPersist(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	s := Load(path)
	a := SessionRef{Agent: "claude", Root: "/h/.claude", ID: "s1"}
	b := SessionRef{Agent: "claude", Root: "/h/.claude-work", ID: "s1"}
	gen := s.SessionAccountGen()

	s.SetSessionAccount(a, "/h/.claude-jiale")
	if got := s.SessionAccount(a); got != filepath.Clean("/h/.claude-jiale") {
		t.Fatalf("SessionAccount(a) = %q", got)
	}
	if got := s.SessionAccount(b); got != "" {
		t.Fatalf("SessionAccount(b) = %q, want empty", got)
	}
	if s.SessionAccountGen() == gen {
		t.Error("SetSessionAccount left generation unchanged")
	}
	gen2 := s.SessionAccountGen()
	s.SetSessionAccount(a, "/h/.claude-jiale/")
	if s.SessionAccountGen() != gen2 {
		t.Error("setting the same account bumped generation")
	}
	s.Flush()
	state, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if !strings.Contains(string(state), `"sessionAccounts"`) {
		t.Fatalf("state.json missing sessionAccounts: %s", state)
	}
	again := Load(path)
	if got := again.SessionAccount(a); got != filepath.Clean("/h/.claude-jiale") {
		t.Fatalf("reloaded SessionAccount(a) = %q", got)
	}
	again.SetSessionAccount(a, "")
	if got := again.SessionAccount(a); got != "" || len(again.SessionAccounts) != 0 {
		t.Fatalf("cleared account left %q, %+v", got, again.SessionAccounts)
	}
	again.Flush()
	if got := Load(path).SessionAccount(a); got != "" {
		t.Fatalf("reloaded cleared account = %q, want empty", got)
	}
}

// terminalClaudeTheme is off at first, and stays on its machine: another
// machine's neither turns it on nor off.
func TestClaudeThemeStaysOnTheMachine(t *testing.T) {
	p := Default().Prefs
	if p.TerminalClaudeTheme {
		t.Fatal("terminalClaudeTheme is on by default")
	}
	p.TerminalClaudeTheme = true
	if _, ok := p.Synced()["terminalClaudeTheme"]; ok {
		t.Error("terminalClaudeTheme syncs")
	}
	q, err := p.WithSynced(map[string]json.RawMessage{"terminalClaudeTheme": json.RawMessage("false")})
	if err != nil || !q.TerminalClaudeTheme {
		t.Errorf("another machine's turned it off: %v %v", q.TerminalClaudeTheme, err)
	}
	p.TerminalClaudeTheme = false
	q, _ = p.WithSynced(map[string]json.RawMessage{"terminalClaudeTheme": json.RawMessage("true")})
	if q.TerminalClaudeTheme {
		t.Error("another machine's turned it on")
	}
	// Saved and read again.
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Load(path)
	s.Prefs.TerminalClaudeTheme = true
	s.Changed()
	s.Flush()
	if !Load(path).TerminalClaudeTheme {
		t.Error("terminalClaudeTheme was not kept")
	}
}

func TestColumnGuidesPreferences(t *testing.T) {
	p := Default().Prefs
	if len(p.ColumnGuides) != 0 || !p.IsDefaultKey("columnGuides") {
		t.Fatal("column guides are not off by default")
	}
	for _, tc := range []struct {
		raw  string
		want []int
	}{
		{`[120,80,80,0,-1]`, []int{80, 120}},
		{`[]`, nil},
		{`null`, nil},
		{`[null,40]`, []int{40}},
	} {
		if err := p.Set("columnGuides", json.RawMessage(tc.raw)); err != nil || !slices.Equal(p.ColumnGuides, tc.want) {
			t.Fatalf("%s: got %v, %v", tc.raw, p.ColumnGuides, err)
		}
	}
	for _, raw := range []string{`80`, `"80"`, `{}`, `[80,"x"]`, `[80,1.5]`} {
		if err := p.Set("columnGuides", json.RawMessage(raw)); err == nil || !slices.Equal(p.ColumnGuides, []int{40}) {
			t.Fatalf("bad value %s: got %v, %v", raw, p.ColumnGuides, err)
		}
	}
	p.Reset("columnGuides")
	if !p.IsDefaultKey("columnGuides") {
		t.Fatal("reset left column guides on")
	}
}

func TestColumnGuidesWatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Load(path)
	got := make(chan Prefs, 4)
	stop, err := s.Watch(func(p Prefs) { got <- p })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if err := os.WriteFile(path, []byte(`{"columnGuides":[100]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-got:
		if !slices.Equal(p.ColumnGuides, []int{100}) {
			t.Fatalf("watched: %v", p.ColumnGuides)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no column guide update")
	}
}
