package main

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/terminal"

	"mayoi/internal/remote"
	"mayoi/locales"
)

// A terminal of a host ends with the connection: rather than close, it
// stays, with what it showed, says the connection went, and starts again
// once the host is back, in the folder its shell was in when the shell
// said so, with what it showed above.

// lostNote is what a terminal of a host shows once its connection went.
func lostNote(host string) string {
	return "\r\n\x1b[0;2m" + locales.TermLost(host) + "\x1b[0m\r\n"
}

// terminalExited takes the end of a terminal's program: a terminal of a
// host whose connection went waits for it, any other closes.
func (a *app) terminalExited(s *session, t *terminal.Terminal, code int) {
	if s.term != t {
		return // one restarted in its place
	}
	if s.hc != "" {
		a.hcExited(s, t)
		return
	}
	// Attached to a terminal of herdr-core: it closes as hc attach ends,
	// and the shell there runs on. One that ends as it starts, as for an
	// address that runs nothing, stays with what hc printed.
	if s.attach != "" {
		if time.Since(s.started) < exitedEarlyWithin {
			s.attachEnded = true
			t.Feed([]byte("\r\n\x1b[0;2m" + locales.TermAttachEnded(s.attach) + "\x1b[0m\r\n"))
			a.fail("%s", locales.FailAttachHCEnded(s.attach))
			return
		}
		a.removeTerminal(s)
		return
	}
	// ssh exits with 255 when the connection fails, which a shell does
	// only if asked: an explicit exit 255 waits too, and on Windows
	// retries in a fresh shell. Windows OpenSSH can also report a broken
	// transport as the DWORD for -1.
	if c := sessionConn(s); c != nil && c == a.conn && (code == 255 || !c.Connected() || windowsSSH(c) && uint32(code) == 0xffffffff) {
		if windowsSSH(c) && !slices.Contains(a.terms, s) {
			return // closed before its ssh exited
		}
		if !s.lost {
			s.lost = true
			a.beginWait(s)
			t.Feed([]byte(lostNote(c.Host)))
			a.scheduleSSHRetry(s)
		}
		return
	}
	if time.Since(s.started) < exitedEarlyWithin {
		a.exitedEarly(s, t, code)
		return
	}
	a.removeTerminal(s)
}

// Windows runs a terminal's ssh separately from the workspace connection pool.
func windowsSSH(c *remote.Conn) bool {
	return hostOS == "windows" && c != nil && c.Kind() == remote.KindSSH
}

func (a *app) waitingSSH(s *session) bool {
	return s.lost && s.hc == "" && windowsSSH(a.conn) && sessionConn(s) == a.conn
}

func (a *app) scheduleSSHRetry(s *session) {
	if a.link.kind != linkOnline || !a.waitingSSH(s) {
		return // the workspace's reconnect will restart it
	}
	if time.Since(s.sshRetryAt) >= retryDelay(5) {
		s.sshRetries = 0
	}
	delay := retryDelay(s.sshRetries)
	at := time.Now().Add(delay)
	s.sshRetries++
	s.sshRetryAt = at
	old := s.term
	time.AfterFunc(delay, func() {
		a.post(func() {
			if s.sshRetryAt == at && s.term == old && slices.Contains(a.terms, s) && a.link.kind == linkOnline && a.waitingSSH(s) {
				a.restartTerminal(s)
			}
		})
	})
}

// exitedEarlyWithin is how soon after it started a shell that exits
// counts as one that could not start, as for a broken rc file or a
// $SHELL that is not there, rather than one the user ended.
const exitedEarlyWithin = 2 * time.Second

// exitedEarly keeps a terminal whose shell exited as it started, rather
// than have it flash and vanish: it shows what the shell printed and why
// it stopped, and offers to report it.
func (a *app) exitedEarly(s *session, t *terminal.Terminal, code int) {
	shell, c, path := shellName(), strconv.Itoa(code), os.Getenv("SHELL")
	if s.shell != "" {
		shell, path = shellBase(s.shell), s.shell
	}
	t.Feed([]byte("\r\n\x1b[0;2m" + locales.TermExitedEarly(shell, c) + "\x1b[0m\r\n"))
	out := lastLines(t.Text(), 20)
	a.tell(note{message: locales.NoteTermExitedEarly(shell, c), label: locales.ReportProblem(), action: func() {
		a.reportProblem(shell+" exited with code "+c+" as the terminal started",
			"Shell: "+path+"\nExit code: "+c+"\n\nWhat it printed:\n```\n"+out+"\n```")
	}})
}

// lastLines returns the last n lines of s that have text.
func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n "), "\n")
	return strings.Join(lines[max(len(lines)-n, 0):], "\n")
}

// restartTerminals starts again the terminals of the host the connection
// ended, as it comes back.
func (a *app) restartTerminals() {
	for _, s := range a.terms {
		if s.lost {
			a.restartTerminal(s)
		}
	}
}

// restartTerminal starts a terminal of a host again, in the folder its
// shell was last in, showing what it showed before. One whose shell runs
// in herdr-core attaches to it again.
func (a *app) restartTerminal(s *session) {
	if s.hc != "" {
		a.hcReattach(s)
		return
	}
	c := sessionConn(s)
	if c == nil {
		return
	}
	dir := shellDir(s.dir, s.term.Dir())
	old := s.term
	var cols, rows int
	var history []byte
	if windowsSSH(c) {
		cols, rows = old.Size()
		history = append(old.Snapshot(), "\x1b[0m\r\n"...)
		// ConPTY repaints the visible screen when ssh starts. Move the
		// previous screen into scrollback before the new shell draws.
		history = append(history, ("\x1b[r\x1b[" + strconv.Itoa(rows) + "H" + strings.Repeat("\n", rows) + "\x1b[H")...)
	}
	t, err := a.spawnTerminal(s, dir)
	if err != nil {
		a.fail("%s", locales.FailRestartTerminal(err.Error()))
		a.scheduleSSHRetry(s)
		return
	}
	if history != nil {
		t.Resize(cols, rows)
		t.Feed(history)
	} else {
		t.Feed(old.Snapshot())
		t.Feed([]byte("\x1b[0m\r\n"))
	}
	s.term, s.lost = t, false
	// A new shell: what the programs of the old one said is gone.
	s.status = terminal.ProgramStatus{}
	old.Close()
}
