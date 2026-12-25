package main

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/bg"
	"mayoi/internal/remote"
	"mayoi/internal/settings"
	"mayoi/locales"
)

// With terminalBackend "hc", a terminal's shell runs in a terminal of
// herdr-core, and the view runs hc attach on it: the shell outlives the
// window. Closing a terminal ends it there; closing the window or
// quitting only ends the attach, and the shell runs on.

// hcConfig is what terminalBackendHcPath, terminalBackendHcEnv and
// terminalBackendHcShowInHerdr ask of hc's commands, kept from the
// preferences as they change. It is empty while the terminal backend
// isn't "hc", when hc runs as it did before them.
type hcConfig struct {
	path  string
	env   []string
	herdr bool
}

// hcConfigNow is the hc config of the window, which the app sets.
var hcConfigNow atomic.Pointer[hcConfig]

// setHCConfig keeps what the preferences ask of hc's commands.
func setHCConfig(p settings.Prefs) {
	c := &hcConfig{}
	if p.TerminalBackend == "hc" {
		c.path, c.herdr = p.TerminalBackendHcPath, p.TerminalBackendHcShowInHerdr
		for _, kv := range p.TerminalBackendHcEnv {
			if k, _, ok := strings.Cut(kv, "="); ok && k != "" && !strings.Contains(kv, "\x00") {
				c.env = append(c.env, kv)
			}
		}
	}
	hcConfigNow.Store(c)
}

// hcRun runs hc with args and returns what it printed, or the message
// of the error it printed instead. Tests replace it.
var hcRun = func(args ...string) ([]byte, error) {
	var stderr bytes.Buffer
	cmd := exec.Command(cmp.Or(hcPath(), "hc"), args...)
	remote.HideWindow(cmd)
	if env := hcEnv(); len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, hcError(stderr.Bytes(), err)
	}
	return out, nil
}

// hcErr is an error hc printed, of a kind such as "not_found".
type hcErr struct{ kind, message string }

func (e *hcErr) Error() string { return e.message }

// hcError is the error hc printed, {"error": {"kind": ..., "message":
// ...}}, or fallback when it printed none.
func hcError(out []byte, fallback error) error {
	var e struct {
		Error struct{ Kind, Message string } `json:"error"`
	}
	if json.Unmarshal(out, &e) == nil && e.Error.Message != "" {
		return &hcErr{e.Error.Kind, e.Error.Message}
	}
	if msg := strings.TrimSpace(string(out)); msg != "" {
		return errors.New(msg)
	}
	return fallback
}

// hcGone reports whether an error of hc says the terminal is gone, not
// that hc could not tell, as when it can't reach the terminal's machine.
func hcGone(err error) bool {
	var e *hcErr
	return errors.As(err, &e) && (e.kind == "not_found" || e.kind == "finished")
}

// hcLocalBin is the folder herdr's installer puts hc in, which tests
// replace.
var hcLocalBin = func() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "bin")
}

// hcPath is the hc Mayoi runs: terminalBackendHcPath when the terminal
// backend is "hc", else "hc" on the path, else the one herdr's
// installer put in hcLocalBin, which the path of a Mayoi opened from the
// Finder may lack. That is herdr-core when another hc was on the path as
// it installed. "" when there is none.
func hcPath() string {
	if c := hcConfigNow.Load(); c != nil {
		if path := hcPathAt(c.path); path != "" {
			return path
		}
	}
	if _, err := lookPath("hc"); err == nil {
		return "hc"
	}
	dir := hcLocalBin()
	for _, name := range []string{"hc", "herdr-core"} {
		p := filepath.Join(dir, name)
		if hcExecutable(p) {
			return p
		}
	}
	return ""
}

// hcConfiguredPath is terminalBackendHcPath as the preferences set it,
// "" while it isn't set or the terminal backend isn't "hc".
func hcConfiguredPath() string {
	if c := hcConfigNow.Load(); c != nil {
		return c.path
	}
	return ""
}

// hcPathAt is the hc at path, which may be the program itself or a folder
// that has it, and is expanded from ~ when it starts with one. A bare name
// is looked up on the path, as "hc" is. "" when there is no executable
// there.
func hcPathAt(path string) string {
	path = hcExpandPath(path)
	if path == "" {
		return ""
	}
	// A bare name is a program to find on the path, not a file of the
	// process's working folder, which is "/" when the Finder starts Mayoi.
	if !filepath.IsAbs(path) && path != "." && path != ".." && filepath.Base(path) == path {
		if p, err := lookPath(path); err == nil {
			return p
		}
		return ""
	}
	if hcExecutable(path) {
		return path
	}
	if fi, err := os.Stat(path); err == nil && fi.IsDir() {
		for _, name := range []string{"hc", "herdr-core"} {
			p := filepath.Join(path, name)
			if hcExecutable(p) {
				return p
			}
		}
	}
	return ""
}

// hcExecutable reports whether path is an executable file.
func hcExecutable(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0
}

// hcExpandPath makes a path that starts with ~ start with the home folder.
func hcExpandPath(path string) string {
	if path != "~" && !strings.HasPrefix(path, "~/") && !strings.HasPrefix(path, `~\`) {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	if path == "~" {
		return home
	}
	return filepath.Join(home, path[2:])
}

// hcEnv is the environment of hc's commands: terminalBackendHcEnv's
// "KEY=value" strings, without those that have no "=", an empty key or
// a NUL. It is nil unless the terminal backend is "hc".
func hcEnv() []string {
	if c := hcConfigNow.Load(); c != nil {
		return c.env
	}
	return nil
}

// hcHerdr reports whether terminals of herdr-core show in the Herdr app.
func hcHerdr() bool {
	c := hcConfigNow.Load()
	return c != nil && c.herdr
}

// hcHerdrSpace is the id of the space of the Herdr app that shows the
// terminals of the window of folder root. Herdr makes a space of an id it
// doesn't know, called after the folder its first terminal is in.
func hcHerdrSpace(root string) string {
	sum := sha256.Sum256([]byte(root))
	return "sp" + hex.EncodeToString(sum[:16])
}

// hcHerdrLabel is the label that shows a terminal of herdr-core in the
// space of the Herdr app of root: a tab of its own there.
func hcHerdrLabel(root string) string {
	return "herdr.space=" + hcHerdrSpace(root)
}

// hcBackend reports whether new terminals run in herdr-core: the
// settings ask for it, and hc is there.
func (a *app) hcBackend() bool {
	return a.settings.TerminalBackend == "hc" && hcPath() != ""
}

// hcStart starts a shell in dir in a terminal of herdr-core, on machine
// unless it is "", labeled with root, the window's folder, and returns
// its address. One of this machine shows in the Herdr app too, unless
// terminalBackendHcShowInHerdr is off. It is removed once its shell
// exits. It may take a while, as for another machine: run it in the
// background.
func hcStart(root, dir, machine string) (string, error) {
	args := []string{"run", "--bg", "--json", "--no-parent", "--rm", "--cwd", dir, "--label", "mayoi.folder=" + root}
	if machine != "" {
		args = append(args, "--on", machine)
	} else if hcHerdr() {
		args = append(args, "--label", hcHerdrLabel(root))
	}
	out, err := hcRun(args...)
	if err != nil {
		return "", err
	}
	var t struct{ Address string }
	if err := json.Unmarshal(out, &t); err != nil || t.Address == "" {
		return "", errors.New("hc run printed no address")
	}
	if machine != "" && !strings.Contains(t.Address, "/") {
		t.Address = machine + "/" + t.Address
	}
	return t.Address, nil
}

// hcWait is what a terminal shows while its shell starts in herdr-core:
// nothing, until it is closed. What is typed meanwhile goes to the shell
// once the terminal attached to it.
type hcWait struct {
	done  chan struct{}
	once  sync.Once
	mu    sync.Mutex
	typed []byte
}

// hcTypedMax is as much as a terminal keeps of what is typed while its
// shell starts, which the shell gets once attached.
const hcTypedMax = 4 << 10

func newHCWait() *hcWait { return &hcWait{done: make(chan struct{})} }

func (w *hcWait) Read([]byte) (int, error) {
	<-w.done
	return 0, io.EOF
}

func (w *hcWait) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.typed = append(w.typed, p[:min(len(p), hcTypedMax-len(w.typed))]...)
	return len(p), nil
}

// take returns what was typed, once.
func (w *hcWait) take() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	typed := w.typed
	w.typed = nil
	return typed
}

func (w *hcWait) Close() error {
	w.once.Do(func() { close(w.done) })
	return nil
}

// hcBegin starts the shell of a terminal in herdr-core in the
// background, on the host's machine in a remote folder, while the
// terminal shows that it starts, and then attaches to it. A host hc
// doesn't know, or a shell that can't start, leaves the terminal to run
// as it would without.
func (a *app) hcBegin(s *session) {
	dir, host := s.dir, ""
	if c, rdir, ok := remote.Lookup(dir); ok {
		dir, host = rdir, c.Host
	}
	root := a.root
	bg.Go(func() {
		machine, known := "", true
		if host != "" {
			machine, known = hcMachine(host)
		}
		var addr string
		var err error
		if known {
			addr, err = hcStart(root, dir, machine)
		}
		a.post(func() { a.hcBegun(s, host, known, addr, err) })
	})
}

// hcBegun takes the shell hcBegin started at addr, or why it didn't: the
// terminal attaches to it, or runs as it would without. A terminal closed
// meanwhile ends the shell.
func (a *app) hcBegun(s *session, host string, known bool, addr string, err error) {
	if !s.hcStarting || !slices.Contains(a.terms, s) {
		if addr != "" {
			hcKill(addr)
		}
		return
	}
	s.hcStarting = false
	switch {
	case !known:
		a.hcOffer(host)
	case err != nil:
		a.fail("%s", locales.FailStartHC(err.Error()))
	default:
		s.hc, s.hcNew = addr, true
	}
	// Run here instead, it runs the program of terminalShell.
	if s.hc == "" && sessionConn(s) == nil {
		s.title = a.localShellName()
	}
	wait := s.hcWait
	s.hcWait = nil
	a.hcReattach(s)
	if s.hc != "" {
		a.hcGotThere(s)
	}
	if wait != nil && slices.Contains(a.terms, s) {
		if typed := wait.take(); len(typed) > 0 {
			s.term.Send(typed)
		}
	}
	a.rememberTabs()
}

// hcAttach is the command that shows the terminal of herdr-core at addr,
// with what scrolled off its screen when history is set. Tests replace
// it.
var hcAttach = func(addr string, history bool) []string {
	hc := cmp.Or(hcPath(), "hc")
	if history {
		return []string{hc, "attach", "--history", "1000", addr}
	}
	return []string{hc, "attach", addr}
}

// hcKill ends the shell of a terminal of herdr-core, in the background.
func hcKill(addr string) {
	bg.Go(func() { hcRun("kill", "--json", addr) })
}

// hcDetachKey reports whether a key is the one hc attach detaches with,
// Ctrl+\, which Mayoi takes so that a terminal can't come off its shell:
// the shell gets it from hc keys instead.
func hcDetachKey(s *session, mods ui.Modifiers, key ui.Key) bool {
	if s.hc == "" || mods != ui.Ctrl || key != ui.KeyBackslash {
		return false
	}
	addr := s.hc
	bg.Go(func() { hcRun("keys", "--json", addr, `ctrl+\`) })
	return true
}

// killTerminal ends a terminal the user closes: its shell in herdr-core
// too, which closing the window leaves running. One of this machine kept
// to open again asks herdr-core first for the folder its shell is in,
// which the shell doesn't tell the terminal through hc attach. Another
// machine's is not asked: that would wait on the machine.
func (a *app) killTerminal(s *session) {
	if s.hc != "" {
		addr, id := s.hc, s.id
		ask := !strings.Contains(addr, "/") && slices.ContainsFunc(a.closed, func(c closedTab) bool { return c.termID == id })
		bg.Go(func() {
			if ask {
				if dir := hcForegroundDir(addr); dir != "" {
					a.post(func() { a.setClosedDir(id, dir) })
				}
			}
			hcRun("kill", "--json", addr)
		})
	}
	a.removeTerminal(s)
}

// hcForegroundDir returns the folder the program in front in the terminal
// of herdr-core at addr is in, which follows its shell's cd, "" when hc
// doesn't say.
func hcForegroundDir(addr string) string {
	out, err := hcRun("get", "--json", addr)
	if err != nil {
		return ""
	}
	var t struct{ Foreground struct{ Cwd string } }
	if json.Unmarshal(out, &t) != nil {
		return ""
	}
	return t.Foreground.Cwd
}

// hcGet returns the state of the terminal of herdr-core at addr, "live"
// while it runs, and the folder it is in.
func hcGet(addr string) (state, cwd string, err error) {
	out, err := hcRun("get", "--json", addr)
	if err != nil {
		return "", "", err
	}
	var t struct{ State, Cwd string }
	if err := json.Unmarshal(out, &t); err != nil {
		return "", "", err
	}
	return t.State, t.Cwd, nil
}

// hcExited takes the end of hc attach in a terminal: it closes once its
// shell ended, and attaches again while the shell runs on, as after
// herdr-core restarts. One that ends as soon as it attached closes, to
// not attach again and again. One of another machine that hc can't
// reach waits for it, saying so, as a terminal of a host does for its
// connection.
func (a *app) hcExited(s *session, t *terminal.Terminal) {
	if !slices.Contains(a.terms, s) {
		return // closed here, or its window closed
	}
	addr, quick := s.hc, time.Since(s.attached) < time.Second
	bg.Go(func() {
		state, _, err := hcGet(addr)
		a.post(func() {
			if s.term != t || !slices.Contains(a.terms, s) {
				return
			}
			switch {
			case state == "live" && quick:
				a.fail("%s", locales.FailAttachHC(addr))
			case state == "live":
				a.hcReattach(s)
				return
			case err != nil && !hcGone(err) && sessionConn(s) != nil:
				a.hcLost(s, t)
				return
			}
			a.removeTerminal(s)
		})
	})
}

// hcLookFor is how long a start waits for hc to say whether the
// terminals of other machines run, before it attaches to those that did
// not answer anyway.
var hcLookFor = 1500 * time.Millisecond

// hcRetry is how long a terminal of another machine that hc can't reach
// waits before it looks again.
var hcRetry = 5 * time.Second

// hcLost has a terminal of another machine that hc can't reach say so,
// and look again in a while; the connection coming back attaches it
// again sooner, as restartTerminals does.
func (a *app) hcLost(s *session, t *terminal.Terminal) {
	if !s.lost {
		s.lost = true
		a.beginWait(s)
		t.Feed([]byte(hcLostNote(sessionConn(s).Host)))
	}
	bg.AfterFunc(hcRetry, func() {
		a.post(func() {
			if s.lost && s.term == t {
				a.hcExited(s, t)
			}
		})
	})
}

// hcLostNote is what a terminal of another machine that hc can't reach
// shows: its shell runs on there, unlike that of a terminal over ssh.
func hcLostNote(host string) string {
	return "\r\n\x1b[0;2m" + locales.HcLost(host) + "\x1b[0m\r\n"
}

// hcReattach attaches a terminal again to its shell in herdr-core: one
// that waited for its machine says it got there.
func (a *app) hcReattach(s *session) {
	old, waited := s.term, s.lost
	t, err := a.spawnTerminal(s, s.dir)
	if err != nil {
		a.fail("%s", locales.FailRestartTerminal(err.Error()))
		a.removeTerminal(s)
		return
	}
	s.term, s.lost = t, false
	old.Close()
	if waited && s.hc != "" {
		a.hcGotThere(s)
	}
}

// hcGotThere has a terminal say for a moment that its shell in
// herdr-core is attached, having started or waited, and builds the view
// again once it stops saying so.
func (a *app) hcGotThere(s *session) {
	s.hcReady = time.Now()
	bg.AfterFunc(hcReadyFor, func() { a.post(func() {}) })
}

// hcTerms returns those of the terminals of herdr-core at addrs that
// run, by address, with the folder each is in, as a path of the window's
// host for one of another machine: none when hc is not there. Those of
// this machine that the Herdr app doesn't show yet show there, as new ones
// do.
func (a *app) hcTerms(addrs []string) map[string]string {
	if hcPath() == "" {
		return nil
	}
	c, _, isRemote := remote.Lookup(a.root)
	live := map[string]string{}
	if out, err := a.hcList(); err == nil {
		var l struct {
			Terminals []struct{ Address, Cwd, State, Where string }
		}
		if json.Unmarshal(out, &l) == nil {
			var hidden []string
			for _, t := range l.Terminals {
				if t.State == "live" && !strings.Contains(t.Address, "/") {
					live[t.Address] = t.Cwd
					if t.Where == "" && slices.Contains(addrs, t.Address) {
						hidden = append(hidden, t.Address)
					}
				}
			}
			if len(hidden) > 0 && !isRemote && hcHerdr() {
				label := hcHerdrLabel(a.root)
				bg.Go(func() {
					for _, addr := range hidden {
						hcRun("label", "--json", addr, label)
					}
				})
			}
		}
	}
	// Those of other machines, all at once, as hc may wait on each to
	// answer, their folders the host's. One whose machine hc can't reach,
	// or that doesn't answer in hcLookFor, may run on there: it attaches
	// in the window's folder, and waits for its machine.
	type look struct {
		addr, cwd string
		live      bool
	}
	looks := make(chan look, len(addrs))
	pending := map[string]bool{}
	for _, addr := range addrs {
		if _, ok := live[addr]; ok || !strings.Contains(addr, "/") || pending[addr] {
			continue
		}
		pending[addr] = true
		bg.Go(func() {
			state, cwd, err := hcGet(addr)
			switch {
			case err == nil && state == "live":
				if isRemote && cwd != "" {
					cwd = c.Path(cwd)
				}
				looks <- look{addr, cmp.Or(cwd, a.root), true}
			case err != nil && !hcGone(err):
				looks <- look{addr, a.root, true}
			default:
				looks <- look{addr: addr}
			}
		})
	}
	timeout := time.After(hcLookFor)
	for len(pending) > 0 {
		select {
		case l := <-looks:
			delete(pending, l.addr)
			if l.live {
				live[l.addr] = l.cwd
			}
		case <-timeout:
			for addr := range pending {
				live[addr] = a.root
			}
			return live
		}
	}
	return live
}

// hcListFor is how long hcList keeps what hc ls printed: a start
// restores the tabs and then the panel, and asks once.
const hcListFor = 2 * time.Second

// hcList returns what hc ls --json printed, once for every restore that
// follows within hcListFor. The main thread's.
func (a *app) hcList() ([]byte, error) {
	if l := &a.hcListed; l.out != nil && time.Since(l.at) < hcListFor {
		return l.out, nil
	}
	out, err := hcRun("ls", "--json")
	if err == nil {
		a.hcListed.out, a.hcListed.at = out, time.Now()
	}
	return out, err
}

// hcShown reports whether a terminal here shows the shell at addr in
// herdr-core already.
func (a *app) hcShown(addr string) bool {
	return slices.ContainsFunc(a.terms, func(s *session) bool { return s.hc == addr })
}

// attachTerminal shows the shell at addr in herdr-core, in dir, in a
// terminal: one of a window before it closed.
func (a *app) attachTerminal(addr, dir string) *session {
	return a.addTerminal(&session{dir: dir, title: shellName(), hc: addr})
}

// restorePanel attaches the panel again to those of its terminals at
// addrs whose shells run on in herdr-core, showing the one at shown,
// and reports whether there were any. The panel stays as it was, shown
// or hidden.
func (a *app) restorePanel(addrs []string, shown int) bool {
	if len(addrs) == 0 {
		return false
	}
	live := a.hcTerms(addrs)
	var show *session
	for i, addr := range addrs {
		dir, ok := live[addr]
		if !ok || a.hcShown(addr) {
			continue
		}
		if s := a.attachTerminal(addr, dir); s != nil && (show == nil || i == shown) {
			show = s
		}
	}
	if show == nil {
		return false
	}
	a.panelTerm = show
	a.rememberTabs()
	return true
}
