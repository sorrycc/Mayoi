package main

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"mayoi/locales"
)

// The scroll bar must not take clicks in the lower half of a terminal's
// chip, including after scrolling or resizing the panel.
func TestPanelTerminalChipsStayClickable(t *testing.T) {
	if testing.Short() {
		t.Skip("loads libghostty-vt")
	}
	for _, dark := range []bool{false, true} {
		for _, width := range []int{1000, 640} {
			t.Run(fmt.Sprintf("dark=%v/width=%d", dark, width), func(t *testing.T) {
				hs := newHarness(t, dark)
				a := hs.a
				t.Cleanup(a.closeTerminals)
				for i := range 2 {
					conn, peer := net.Pipe()
					t.Cleanup(func() { peer.Close() })
					term, err := terminal.New(terminal.Options{Conn: conn})
					if err != nil {
						conn.Close()
						t.Fatal(err)
					}
					a.terms = append(a.terms, &session{
						id: i + 1, term: term,
						title: fmt.Sprintf("terminal-session-%d-with-a-long-title", i+1),
					})
				}
				first, second := a.terms[0], a.terms[1]
				a.panelTerm = second
				// Render the real panel with the app's scroll bar width, with
				// no shell output or sidebar affecting the fixture's size.
				var terminalBox ui.Rect
				tt := ui.NewTester(func() {
					a.pal = a.applyTheme()
					a.panel()
					terminalBox = a.panelTerm.view.Bounds()
				}, float32(width), 280)
				tt.SetDark(dark)
				hs.tt = tt
				for range 5 {
					step(tt)
				}
				wantY := float32(panelHeadH + 2)
				if width == 640 {
					wantY += 14
				}
				if terminalBox.Y != wantY {
					t.Errorf("terminal starts at %v, want %v; reserve space only for an overflowing strip", terminalBox.Y, wantY)
				}
				chip := func(s *session) ui.Rect {
					t.Helper()
					box, ok := tt.Find(s.title)
					if !ok {
						t.Fatalf("no chip for %q", s.title)
					}
					return box
				}
				click := func(s, other *session, fraction float32) {
					t.Helper()
					a.panelTerm = other
					step(tt)
					box := chip(s)
					tt.ClickAt(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H*fraction})
					step(tt)
					if a.panelTerm != s {
						t.Errorf("click at %.0f%% of chip height did not select %q", fraction*100, s.title)
					}
				}
				for _, fraction := range []float32{0.1, 0.5, 0.9} {
					click(first, second, fraction)
				}
				before := chip(first)
				secondX := chip(second).X
				x, y := before.X+before.W/2, before.Y+before.H/2
				tt.MoveTo(ui.Point{X: x, Y: y})
				tt.Scroll(ui.Point{X: x, Y: y}, 120, 0)
				step(tt)
				after := chip(first)
				hs.shot(fmt.Sprintf("terminal-chips-%v-%d", dark, width))
				if width == 640 {
					if chip(second).X >= secondX {
						t.Fatal("overflowing chips did not scroll horizontally")
					}
					click(second, first, 0.9)
					// The separate bottom lane still takes scroll bar drags.
					tt.Scroll(ui.Point{X: x, Y: y}, -1000, 0)
					step(tt)
					before = chip(first)
					secondX = chip(second).X
					barY := float32(panelHeadH) + 7
					tt.Press(ui.Point{X: before.X + 30, Y: barY}, 0)
					tt.MoveTo(ui.Point{X: before.X + 90, Y: barY})
					tt.Release(ui.Point{X: before.X + 90, Y: barY})
					step(tt)
					if chip(second).X >= secondX {
						t.Error("the scroll bar no longer drags the chips")
					}
					click(second, first, 0.5)
				} else if after.X != before.X {
					t.Error("chips scrolled when they fit in the header")
				}
				tt.Resize(1000, 280)
				for range 3 {
					step(tt)
				}
				click(first, second, 0.9)
				if terminalBox.Y != panelHeadH+2 {
					t.Errorf("widening the panel left an empty scroll bar lane: terminal starts at %v", terminalBox.Y)
				}
				// Narrowing it again restores the lane before a click; titles
				// becoming shorter remove it without another window resize.
				tt.Resize(640, 280)
				for range 3 {
					step(tt)
				}
				if terminalBox.Y != panelHeadH+14+2 {
					t.Errorf("narrowing the panel did not reserve the scroll bar lane: terminal starts at %v", terminalBox.Y)
				}
				click(first, second, 0.9)
				first.title, second.title = "one", "two"
				for range 3 {
					step(tt)
				}
				if terminalBox.Y != panelHeadH+2 {
					t.Errorf("shorter titles left an empty scroll bar lane: terminal starts at %v", terminalBox.Y)
				}
				click(first, second, 0.9)
			})
		}
	}
}

// A terminal renamed keeps its name over the titles its programs give
// it, and an empty name shows those again.
func TestRenameTerminal(t *testing.T) {
	a := &app{}
	s := &session{title: "zsh"}
	a.askRenameTerminal(s)
	if a.prompt == nil || a.prompt.value != "zsh" {
		t.Fatalf("prompt = %+v", a.prompt)
	}
	if msg := a.prompt.done("  build  "); msg != "" {
		t.Fatal(msg)
	}
	s.title = "vim main.go"
	if got := s.label(); got != "build" {
		t.Fatalf("label = %q, want build", got)
	}
	a.askRenameTerminal(s)
	if msg := a.prompt.done(""); msg != "" {
		t.Fatal(msg)
	}
	if got := s.label(); got != "vim main.go" {
		t.Fatalf("label = %q, want vim main.go", got)
	}
}

// A shell that exits as it starts keeps its terminal, with what it printed
// and why it stopped, and offers to report it, rather than flash and close
// (#87).
func TestTerminalExitedEarlyStays(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a shell")
	}
	sh := filepath.Join(t.TempDir(), "broken-sh")
	os.WriteFile(sh, []byte("#!/bin/sh\necho 'rc: something is wrong'\nexit 3\n"), 0o755)
	t.Setenv("SHELL", sh)
	hs := newHarness(t, true)
	a := hs.a
	a.run("view.terminalTab")
	hs.settle()
	if len(a.terms) != 1 {
		t.Fatalf("%d terminals", len(a.terms))
	}
	s := a.terms[0]
	hs.until("the note of the exit", func() bool { return strings.Contains(s.term.Text(), "code 3") })
	if !strings.Contains(s.term.Text(), "rc: something is wrong") {
		t.Errorf("what the shell printed is gone: %q", s.term.Text())
	}
	if len(a.terms) != 1 || a.column().tab().term != s {
		t.Fatal("the terminal closed")
	}
	if !hs.tt.HasText(locales.NoteTermExitedEarly(shellName(), "3")) || !hs.tt.HasText(locales.ReportProblem()) {
		t.Fatalf("no toast offers to report it: %q", hs.tt.Texts())
	}
}

// A file dialog that cannot open, as on Linux without the MIME database,
// says why in a toast that offers to report it, rather than do nothing.
func TestDialogFailedOffersReport(t *testing.T) {
	hs := newHarness(t, false)
	hs.a.dialogFailed(errors.New("mygo: GTK cannot load its icons"))
	hs.settle()
	if !hs.tt.HasText(locales.NoteDialogFailed("GTK cannot load its icons")) || !hs.tt.HasText(locales.ReportProblem()) {
		t.Fatalf("no toast says why and offers to report it: %q", hs.tt.Texts())
	}
}

func TestReportURL(t *testing.T) {
	u, err := url.Parse(reportURL("zsh exited", "Exit code: 3"))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if !strings.HasPrefix(u.String(), repoURL+"/issues/new?") || q.Get("title") != "zsh exited" ||
		!strings.Contains(q.Get("body"), "Exit code: 3") || !strings.Contains(q.Get("body"), runtime.GOOS) {
		t.Errorf("report URL %s", u)
	}
}
