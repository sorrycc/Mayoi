package main

import "github.com/egoist/mygo/ui"

// scrollState is where a scroll container shows its content, kept as the
// views before 1.0 kept it: in fields Mayoi reads, and writes to scroll
// it. Each frame reads where the container is before the projects' work
// (syncScrolls), and scrolls the containers whose fields Mayoi changed
// once the frame's parts were made (applyScrolls).
type scrollState struct {
	X, Y, MaxX, MaxY float32
	st               *ui.ScrollState
	el               ui.Element
	// seen is where the container was as last read or scrolled to: the
	// fields changed from it scroll it. wait counts the frames before the
	// container shows where it was scrolled to.
	seenX, seenY float32
	wait         int
}

// scrolls are the states bound to containers, with how many each is
// bound to, on the main thread.
var scrolls = map[*scrollState]int{}

// bound returns the state to bind a scroll container to (TrackScroll),
// which s follows from now on. Give the container .Ref(&s.el) for s to
// focus it.
func (s *scrollState) bound() *ui.ScrollState {
	if s.st == nil {
		s.st = ui.NewScrollState()
		if s.X != 0 || s.Y != 0 {
			// Where it was, as a page shown again.
			s.st.ScrollTo(s.X, s.Y)
			s.seenX, s.seenY, s.wait = s.X, s.Y, 2
		}
	}
	scrolls[s]++
	ui.OnCleanup(func() {
		if scrolls[s]--; scrolls[s] <= 0 {
			delete(scrolls, s)
		}
	})
	return s.st
}

// ScrollTo scrolls the container to x, y, as an Animation says.
func (s *scrollState) ScrollTo(x, y float32, a ...ui.Animation) {
	s.X, s.Y = x, y
	if s.st != nil {
		s.st.ScrollTo(x, y, a...)
		s.seenX, s.seenY, s.wait = x, y, 2
	}
}

// Focus gives the container the keyboard.
func (s *scrollState) Focus() { s.el.Focus() }

// Focused reports whether the container has the keyboard.
func (s *scrollState) Focused() bool { return s.el.Focused() }

// FocusWithin reports whether the container or an element in it has the
// keyboard.
func (s *scrollState) FocusWithin() bool { return s.el.FocusWithin() }

// syncScrolls reads where the containers are, but for those Mayoi
// scrolled since, which have not got there.
func syncScrolls() {
	for s := range scrolls {
		if s.st == nil {
			continue
		}
		if s.X != s.seenX || s.Y != s.seenY {
			continue // changed since: applyScrolls scrolls it
		}
		if s.wait > 0 {
			s.wait--
			continue
		}
		x, y := ui.Untrack(s.st.X), ui.Untrack(s.st.Y)
		s.MaxX, s.MaxY = ui.Untrack(s.st.MaxX), ui.Untrack(s.st.MaxY)
		s.X, s.Y, s.seenX, s.seenY = x, y, x, y
	}
}

// applyScrolls scrolls the containers whose fields Mayoi changed.
func applyScrolls() {
	for s := range scrolls {
		if s.st != nil && (s.X != s.seenX || s.Y != s.seenY) {
			s.ScrollTo(s.X, s.Y)
		}
	}
}

// Scrolling reports whether an animated ScrollTo is on its way.
func (s *scrollState) Scrolling() bool { return s.st != nil && ui.Untrack(s.st.Scrolling) }

// CancelFocus drops a focus asked for that has not come: a Focus gives it
// at once in 1.0, so there is none.
func (s *scrollState) CancelFocus() {}

// Bounds is where the container is in the window, as the frame before
// laid it out; empty before it is given .Ref(&s.el).
func (s *scrollState) Bounds() ui.Rect { return s.el.Bounds() }
