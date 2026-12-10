package main

import (
	"fmt"
	"net"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mayoi/internal/remote"
)

// saveRemote writes a remote document in the background, then runs done,
// or failed with why it could not. A save asked for while one runs
// follows it.
func (a *app) saveRemote(d *document, done func(), failed func(error)) {
	a.requestSave(d, saveWaiter{done: done, failed: failed})
}

// TestRemotePaste: files of the Finder paste into a remote folder, a
// remote file copied in the explorer pastes on its host and down to this
// machine, and the status bar shows the transfer while it runs.
func TestRemotePaste(t *testing.T) {
	hs, c, dir := remoteHarness(t)
	dir = path.Clean(dir)
	a := hs.a
	read := func(rp string) string {
		b, err := c.ReadFile(rp, 0)
		if err != nil {
			return "error: " + err.Error()
		}
		return string(b)
	}

	// Up from the Finder, into the workspace.
	local := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(local, []byte("from the mac\n"), 0o644)
	hs.h.clipboard = []string{local}
	a.pasteFiles(a.root)
	if !strings.HasPrefix(a.transferText(), "Uploading notes.txt to "+c.Host) {
		t.Errorf("status %q", a.transferText())
	}
	hs.until("the upload", func() bool { return len(a.transfers) == 0 && hs.tt.HasText("notes.txt") })
	if got := read(dir + "/notes.txt"); got != "from the mac\n" {
		t.Fatalf("on the host: %q", got)
	}
	if got := a.files.Item(a.fileRow); got != hs.path("notes.txt") {
		t.Errorf("chosen %q", got)
	}

	// A remote file copied in the explorer: its path on the clipboard, and
	// pasted into a folder of the host, a copy there.
	hs.h.clipboard = nil
	a.copyFiles(hs.path("main.go"))
	if got := hs.tt.Clipboard(); got != dir+"/main.go" {
		t.Errorf("clipboard text %q", got)
	}
	a.pasteFiles(a.root)
	hs.until("the copy on the host", func() bool { return len(a.transfers) == 0 && hs.tt.HasText("main copy.go") })
	if got := read(dir + "/main copy.go"); !strings.HasPrefix(got, "package main") {
		t.Fatalf("copy: %q", got)
	}

	// Down to a folder of this machine.
	down := t.TempDir()
	got, err := transferInto(a.clipboardSources(), down, nil)
	if err != nil || len(got) != 1 || got[0] != filepath.Join(down, "main.go") {
		t.Fatalf("downloaded to %q, %v", got, err)
	}
	if b, _ := os.ReadFile(got[0]); !strings.HasPrefix(string(b), "package main") {
		t.Fatalf("downloaded %q", b)
	}
	// A folder, twice: named as a copy the second time.
	for range 2 {
		if _, err := transferInto([]string{hs.path("src")}, down, nil); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(down, "src copy", "a.txt")); string(b) != "needle here\n" {
		t.Fatalf("folder copy: %q", b)
	}
	if left, _ := filepath.Glob(filepath.Join(down, ".mayoi-paste-*")); len(left) > 0 {
		t.Errorf("left %q", left)
	}

	// Once the clipboard has other text, nothing pastes.
	hs.tt.SetClipboard("something else")
	if srcs := a.clipboardSources(); srcs != nil {
		t.Errorf("sources %q", srcs)
	}

	// Upload… asks for files, and Download… for a folder.
	hs.h.chosen = []string{local}
	a.askUpload(hs.path("src"))
	hs.until("Upload…", func() bool { return len(a.transfers) == 0 && read(dir+"/src/notes.txt") == "from the mac\n" })
	into := t.TempDir()
	hs.h.chosen = []string{into}
	a.askDownload(hs.path("src"))
	hs.until("Download…", func() bool { return len(a.transfers) == 0 })
	if b, _ := os.ReadFile(filepath.Join(into, "src", "notes.txt")); string(b) != "from the mac\n" {
		t.Fatalf("downloaded %q", b)
	}

	// A transfer canceled says so, and leaves nothing.
	a.pasteFiles(a.root) // nothing: the clipboard has other text
	hs.h.clipboard = []string{local}
	a.pasteFiles(hs.path("src"))
	a.transfers[0].progress.Cancel()
	hs.until("the cancel", func() bool { return len(a.transfers) == 0 })
	if got := read(dir + "/src/notes copy.txt"); !strings.HasPrefix(got, "error") {
		t.Errorf("a canceled paste arrived: %q", got)
	}
	hs.h.clipboard = nil

	// For a terminal of the host: copies in a temporary folder of its
	// own, and the host's own files where they are.
	got, err = toHost(c, []string{local, hs.path("main.go")}, "", nil)
	if err != nil || len(got) != 2 || got[1] != dir+"/main.go" || read(got[0]) != "from the mac\n" {
		t.Fatalf("toHost = %q, %v", got, err)
	}
	c.Remove(filepath.Dir(got[0]))
}

func TestTransferLabel(t *testing.T) {
	for _, tc := range []struct {
		srcs []string
		dir  string
		want string
	}{
		{[]string{"/a/x.txt"}, "/ssh:box/srv", "Uploading x.txt to box…"},
		{[]string{"/a/x.txt", "/a/y"}, "/ssh:box/srv", "Uploading 2 items to box…"},
		{[]string{"/ssh:box/srv/x.txt"}, "/ssh:box/srv/b", "Copying x.txt on box…"},
		{[]string{"/ssh:other/x.txt"}, "/ssh:box/srv", "Uploading x.txt to box…"},
		{[]string{"/ssh:box/srv/x.txt"}, "/Users/me", "Downloading x.txt…"},
	} {
		if got := transferLabel(tc.srcs, tc.dir); got != tc.want {
			t.Errorf("transferLabel(%q, %q) = %q", tc.srcs, tc.dir, got)
		}
	}
	if byteSize(999) != "999 B" || byteSize(12_345) != "12 KB" || byteSize(3_400_000) != "3.4 MB" {
		t.Errorf("byteSize: %s %s %s", byteSize(999), byteSize(12_345), byteSize(3_400_000))
	}
}

// TestShotTransfer shoots the status bar of a transfer running.
func TestShotTransfer(t *testing.T) {
	if os.Getenv("SHOTS") == "" {
		t.Skip("SHOTS is not set")
	}
	hs, _, _ := remoteHarness(t)
	a := hs.a
	x := a.startTransfer("Uploading 3 items to fake.invalid…")
	x.progress.Cancel()
	a.startTransfer("Downloading build…")
	hs.settle()
	hs.shot("transfer-status")
}

// TestForwardPorts: a link to a port of the host forwards it, and opens
// at the port of this machine that forwards to it; the status bar shows
// the ports forwarded.
func TestForwardPorts(t *testing.T) {
	hs, c, _ := remoteHarness(t)
	a := hs.a
	// A port in use here, as by the server itself when the host is this
	// machine: the forward takes another.
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	link := fmt.Sprintf("http://0.0.0.0:%d/app?x=1#top", port)
	got, ok := a.localLink(link)
	local := c.LocalPort(port)
	if !ok || local == 0 || local == port || got != fmt.Sprintf("http://localhost:%d/app?x=1#top", local) {
		t.Fatalf("localLink = %q, %v (local %d)", got, ok, local)
	}
	if again, _ := a.localLink(fmt.Sprintf("http://localhost:%d/", port)); again != fmt.Sprintf("http://localhost:%d/", local) {
		t.Errorf("again %q", again)
	}
	if len(c.Forwards()) != 1 {
		t.Errorf("forwards %d", len(c.Forwards()))
	}
	for _, other := range []string{"https://example.com:8080/", "http://localhost/", "file:///x", "http://10.0.0.1:3000/"} {
		if _, ok := a.localLink(other); ok {
			t.Errorf("%q forwarded", other)
		}
	}
	hs.settle()
	if want := fmt.Sprintf("%d → %d", port, local); !hs.tt.HasText(want) {
		t.Errorf("status bar has no %q", want)
	}
	hs.shot("ports-status")
	for _, f := range c.Forwards() {
		f.Close()
	}
	hs.settle()
	if hs.tt.HasText(fmt.Sprintf("%d → %d", port, local)) {
		t.Error("the status bar still shows the port")
	}
}

// TestRemoteReadAhead: the folders of a remote folder are read as it is,
// and open at once, with no round trip to the host.
func TestRemoteReadAhead(t *testing.T) {
	hs, c, dir := remoteHarness(t)
	a := hs.a
	src := hs.path("src")
	hs.until("src read ahead", func() bool { return a.tree.ReadAhead(src) })
	a.tree.Load(src)
	if !a.tree.Loaded(src) || len(a.tree.Children(src)) != 1 {
		t.Fatalf("src did not open at once: %q", a.tree.Children(src))
	}
	// A folder read ahead a while ago shows at once, and is read again.
	if _, err := c.Run(nil, `mkdir -p "$1/src/deeper/x" && : > "$1/src/deeper/x/f"`, dir); err != nil {
		t.Fatal(err)
	}
	a.files.Open.Add(src)
	hs.until("the new folder", func() bool { return hs.tt.HasText("deeper") })
	deeper := hs.path("src/deeper")
	hs.until("deeper read ahead", func() bool { return a.tree.ReadAhead(deeper) })
	a.tree.Load(deeper)
	if got := a.tree.Children(deeper); len(got) != 1 || filepath.Base(got[0]) != "x" {
		t.Fatalf("deeper = %q", got)
	}
}

// TestRemoteTerminalComesBack: a terminal of a host whose connection
// went stays, says so, and starts again with what it showed once the
// host is back.
func TestRemoteTerminalComesBack(t *testing.T) {
	hs, _, _ := remoteHarness(t)
	a := hs.a
	a.newTerminal()
	s := a.panelTerm
	if s == nil || sessionConn(s) == nil {
		t.Fatal("no terminal of the host")
	}
	first := s.term
	if os.Getenv("MAYOI_SSH_TEST_HOST") != "" {
		hs.until("the shell of the host", func() bool { return strings.TrimSpace(first.Text()) != "" })
	}
	first.Feed([]byte("MARKER\r\n"))
	a.disconnect()
	hs.until("the disconnection", func() bool { return a.link.kind == linkStopped })
	// ssh ends as the connection does: on a real host by itself, as its
	// session went through the connection; the fake one's is a shell here.
	if os.Getenv("MAYOI_SSH_TEST_HOST") != "" {
		hs.until("the terminal's ssh to end", func() bool { return s.lost })
	} else {
		a.terminalExited(s, first, 255)
	}
	if !s.lost || !slices.Contains(a.terms, s) || !strings.Contains(first.Text(), "was lost") {
		t.Fatalf("lost %v, kept %v, text %q", s.lost, slices.Contains(a.terms, s), first.Text())
	}
	a.reconnect()
	hs.until("the terminal again", func() bool { return !s.lost })
	if s.term == first || !strings.Contains(s.term.Text(), "MARKER") {
		t.Fatalf("restarted: %v, text %q", s.term != first, s.term.Text())
	}
	// An exit of the shell itself closes it.
	a.terminalExited(s, first, 0)
	if !slices.Contains(a.terms, s) {
		t.Fatal("the old terminal's end closed the new")
	}
	a.terminalExited(s, s.term, 0)
	if slices.Contains(a.terms, s) {
		t.Fatal("an exit kept the terminal")
	}
}

// A terminal-only failure generates no workspace connection event. The
// replacement's real terminal startup must leave the prior output readable.
func TestWindowsSSHRetryInSameTab(t *testing.T) {
	if runtime.GOOS != "windows" || testing.Short() {
		t.Skip("starts Windows terminal processes")
	}
	onOS(t, "windows")
	hs := newHarness(t, true)
	a := hs.a
	bin := t.TempDir()
	shellFixture(t, bin, "ssh")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(shellFixtureEnv, "1")
	a.settings.TerminalShell = "cmd.exe"
	a.settings.TerminalShellArgs = []string{"/d", "/c", "echo before-disconnect & exit -1"}
	a.run("view.terminalTab")
	tab := a.activeTab()
	if tab == nil || tab.term == nil {
		t.Fatal("terminal tab did not open")
	}
	s := tab.term
	first := s.term
	c := remote.For("terminal-retry.invalid")
	a.conn, a.link = c, link{kind: linkOnline}
	defer func() { a.closeTerminals(); a.conn = nil }()
	s.dir = c.Path("/tmp")
	hs.until("automatic reconnect", func() bool {
		return s.term != first && strings.Contains(s.term.Text(), "argv:")
	})
	if a.activeTab() != tab || len(a.terms) != 1 || s.lost {
		t.Fatal("terminal did not reconnect in its original tab")
	}
	output := s.term.Text()
	if uint32(first.ExitCode()) != 0xffffffff {
		t.Fatalf("SSH fixture exited with %d", first.ExitCode())
	}
	for _, want := range []string{"before-disconnect", fmt.Sprintf("[Process exited with code %d]", first.ExitCode())} {
		if !strings.Contains(output, want) {
			t.Errorf("missing %q after reconnect: %q", want, output)
		}
	}
}

func TestTerminalWaitsForWorkspaceReconnect(t *testing.T) {
	for _, tc := range []struct{ os, folder string }{
		{"windows", remote.WSLPath("Ubuntu", "/tmp")},
		{"linux", remote.Path("terminal-retry.invalid", "/tmp")},
		{"darwin", remote.Path("terminal-retry.invalid", "/tmp")},
	} {
		t.Run(tc.os, func(t *testing.T) {
			onOS(t, tc.os)
			s := &session{dir: tc.folder, lost: true}
			a := &app{conn: sessionConn(s), link: link{kind: linkOnline}, terms: []*session{s}}
			if windowsSSH(a.conn) || a.waitingSSH(s) {
				t.Fatalf("%s on %s qualifies for Windows SSH recovery", tc.folder, tc.os)
			}
			a.scheduleSSHRetry(s)
			a.reconnect()
			if !s.sshRetryAt.IsZero() || !s.lost {
				t.Fatal("terminal should still be waiting for the workspace")
			}
		})
	}
}

// TestRemoteSaveConflict: saving a remote file that changed on its host
// since it was read asks first, to overwrite it or to take its text.
func TestRemoteSaveConflict(t *testing.T) {
	hs, c, dir := remoteHarness(t)
	a := hs.a
	a.openFile(hs.path("main.go"), true)
	hs.until("main.go to be read", func() bool {
		d := a.activeEditor()
		return d != nil && d.sync != syncLoading && d.stamp != nil
	})
	d := a.activeEditor()
	change := func(text string) {
		t.Helper()
		if _, err := c.Run(nil, `printf '%s' "$2" > "$1/main.go"`, dir, text); err != nil {
			t.Fatal(err)
		}
	}
	d.edit(d.sel, textEdit{0, 0, "// mine\n"})
	change("theirs, longer than it was\n")
	a.saveDoc(d.document, nil)
	hs.until("the question", func() bool { return a.confirm != nil })
	if !strings.Contains(a.confirm.title, "main.go changed on "+c.Host) {
		t.Fatalf("title %q", a.confirm.title)
	}
	hs.settle()
	hs.shot("save-conflict")
	host, _ := c.ReadFile(dir+"/main.go", 0)
	if string(host) != "theirs, longer than it was\n" {
		t.Fatalf("the save went: %q", host)
	}
	// Revert takes the file's text.
	cf := a.confirm
	a.confirm = nil
	cf.runAlternate()
	hs.until("the revert", func() bool { return d.buf.String() == "theirs, longer than it was\n" })

	// Overwrite writes over a change.
	d.edit(d.sel, textEdit{0, 0, "// mine again\n"})
	change("theirs again, and longer still\n")
	a.saveDoc(d.document, nil)
	hs.until("the question again", func() bool { return a.confirm != nil })
	// An autosave under way, of the file as it was read, does not ask
	// again once the overwrite is chosen.
	a.saveRemote(d.document, nil, func(error) {})
	cf = a.confirm
	a.confirm = nil
	cf.run()
	hs.until("the overwrite", func() bool { return d.sync != syncSaving && !d.dirty() })
	host, _ = c.ReadFile(dir+"/main.go", 0)
	if !strings.HasPrefix(string(host), "// mine again\n") {
		t.Fatalf("on the host: %q", host)
	}
	// Saved since, it saves without asking.
	d.edit(d.sel, textEdit{0, 0, "// once more\n"})
	a.saveDoc(d.document, nil)
	hs.until("a plain save", func() bool { return d.sync != syncSaving && !d.dirty() })
	if a.confirm != nil {
		t.Fatal("asked again")
	}
}

// readRemote opens a file of the remote harness and waits for its text.
func readRemote(hs *harness, name string) *editor {
	hs.t.Helper()
	hs.a.openFile(hs.path(name), true)
	hs.until(name+" to be read", func() bool {
		d := hs.a.activeEditor()
		return d != nil && d.sync != syncLoading && d.stamp != nil
	})
	return hs.a.activeEditor()
}

// TestRemoteSaveQueueKeepsWaiters: every save asked for while one is
// written is answered, as a save and close waits to close.
func TestRemoteSaveQueueKeepsWaiters(t *testing.T) {
	hs, _, _ := remoteHarness(t)
	a := hs.a
	a.settings.AutoSave = false // the saves are the test's own
	d := readRemote(hs, "main.go")
	d.edit(d.sel, textEdit{0, 0, "// one\n"})
	var done []string
	save := func(name string) {
		a.saveRemote(d.document, func() { done = append(done, name) }, func(err error) { t.Errorf("%s failed: %v", name, err) })
	}
	save("first")
	save("second")
	save("third")
	hs.until("the last save", func() bool { return slices.Contains(done, "third") })
	if !slices.Equal(done, []string{"first", "second", "third"}) {
		t.Fatalf("answered %q", done)
	}
}

// TestRemoteSaveConflictKeepsWaiters: the saves waiting on a file that
// changed on its host are answered by the question: written over it, or
// not saved as its text is taken.
func TestRemoteSaveConflictKeepsWaiters(t *testing.T) {
	hs, c, dir := remoteHarness(t)
	a := hs.a
	a.settings.AutoSave = false // the saves are the test's own
	d := readRemote(hs, "main.go")
	change := func(text string) {
		t.Helper()
		if _, err := c.Run(nil, `printf '%s' "$2" > "$1/main.go"`, dir, text); err != nil {
			t.Fatal(err)
		}
	}
	var done, failed []string
	save := func(name string) {
		a.saveRemote(d.document, func() { done = append(done, name) }, func(error) { failed = append(failed, name) })
	}
	d.edit(d.sel, textEdit{0, 0, "// mine\n"})
	change("theirs\n")
	save("first")
	save("second")
	hs.until("the question", func() bool { return a.confirm != nil })
	cf := a.confirm
	a.confirm = nil
	cf.run()
	hs.until("the overwrite", func() bool { return slices.Contains(done, "second") })
	if !slices.Equal(done, []string{"first", "second"}) || failed != nil {
		t.Fatalf("done %q, failed %q", done, failed)
	}

	done = nil
	d.edit(d.sel, textEdit{0, 0, "// mine again\n"})
	change("theirs again\n")
	save("third")
	save("fourth")
	hs.until("the question again", func() bool { return a.confirm != nil })
	cf = a.confirm
	a.confirm = nil
	cf.runAlternate()
	hs.until("the revert", func() bool { return d.buf.String() == "theirs again\n" })
	if !slices.Equal(failed, []string{"third", "fourth"}) || done != nil {
		t.Fatalf("done %q, failed %q", done, failed)
	}
}

// TestRemoteSaveDuringConflict: a save asked for while the question is
// open waits for its answer, and once put off the question is not asked
// again until the file is saved by hand.
func TestRemoteSaveDuringConflict(t *testing.T) {
	hs, c, dir := remoteHarness(t)
	a := hs.a
	a.settings.AutoSave = false // the saves are the test's own
	d := readRemote(hs, "main.go")
	change := func(text string) {
		t.Helper()
		if _, err := c.Run(nil, `printf '%s' "$2" > "$1/main.go"`, dir, text); err != nil {
			t.Fatal(err)
		}
	}
	d.edit(d.sel, textEdit{0, 0, "// mine\n"})
	change("theirs\n")
	a.saveDoc(d.document, nil)
	hs.until("the question", func() bool { return a.confirm != nil })
	answered := ""
	a.saveRemote(d.document, func() { answered = "done" }, func(error) { answered = "failed" })
	hs.settle()
	cf := a.confirm
	a.confirm = nil
	cf.run()
	hs.until("the overwrite", func() bool { return answered != "" })
	if answered != "done" {
		t.Fatalf("the save waiting %s", answered)
	}

	// Put off, it says the save did not happen, and autosave asks no more.
	answered = ""
	d.edit(d.sel, textEdit{0, 0, "// later\n"})
	change("theirs later\n")
	a.saveRemote(d.document, func() { answered = "done" }, func(error) { answered = "failed" })
	hs.until("the question again", func() bool { return a.confirm != nil })
	hs.key(0, ui.KeyEscape)
	if a.confirm != nil || answered != "failed" {
		t.Fatalf("confirm %v, the save %q", a.confirm != nil, answered)
	}
	a.settings.AutoSave = true
	d.edit(d.sel, textEdit{0, 0, "// and more\n"})
	a.autoSaveDoc(d.document)
	for range 20 {
		hs.settle()
	}
	if a.confirm != nil {
		t.Fatal("autosave asked again")
	}
}

// TestShowExplorerFocuses: ⇧⌘E gives the files the keyboard, so that ⌘V
// pastes into the workspace.
func TestShowExplorerFocuses(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	a.openFile(hs.path("main.go"), true)
	hs.settle()
	a.run("view.explorer")
	hs.settle()
	hs.settle()
	if a.keyFocus != placeExplorer {
		t.Fatalf("the keyboard is at %v", a.keyFocus)
	}
	other := filepath.Join(t.TempDir(), "dropped.txt")
	os.WriteFile(other, []byte("x"), 0o644)
	hs.h.clipboard = []string{other}
	a.fileRow = -1
	hs.tt.Command("paste")
	hs.settle()
	if _, err := os.Stat(hs.path("dropped.txt")); err != nil {
		t.Fatal(err)
	}
}
