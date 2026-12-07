package main

import (
	"iter"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// keySet is a set of keys, as the folders open in the explorer or the
// rows chosen with Shift and Cmd.
type keySet[K comparable] struct {
	keys map[K]bool
}

// Has reports whether k is in the set.
func (s *keySet[K]) Has(k K) bool { return s.keys[k] }

// Len returns how many keys the set holds.
func (s *keySet[K]) Len() int { return len(s.keys) }

// Add puts k in the set.
func (s *keySet[K]) Add(k K) {
	if s.keys == nil {
		s.keys = map[K]bool{}
	}
	s.keys[k] = true
}

// Remove takes k out of the set.
func (s *keySet[K]) Remove(k K) { delete(s.keys, k) }

// Clear empties the set.
func (s *keySet[K]) Clear() { clear(s.keys) }

// All returns the keys of the set, in no order.
func (s *keySet[K]) All() iter.Seq[K] {
	return func(yield func(K) bool) {
		for k := range s.keys {
			if !yield(k) {
				return
			}
		}
	}
}

// scroller is what listState reaches of the list it is bound to.
type scroller interface {
	ScrollTo(i int, align style.Alignment, a ...ui.Animation)
	Visible() (first, last int)
	AtEnd() bool
	ScrollToEnd()
}

// listState is a list's state that Mayoi keeps, as the views before 1.0
// had a List keep it: the row chosen, by its index, and the list it was
// last bound to, which scrolls and takes the focus.
type listState struct {
	// Selected is the row chosen, by its index, nil for a list choosing
	// none.
	Selected *int
	list     scroller
	el       ui.Element
}

// bind makes l the list the state scrolls, and el its element.
func (s *listState) bind(l scroller, el ui.Element) {
	s.list, s.el = l, el
}

// ScrollTo scrolls the list to row i, aligned in its view as align says.
func (s *listState) ScrollTo(i int, align style.Alignment) {
	if s.list != nil {
		s.list.ScrollTo(i, align)
	}
}

// ScrollIntoView scrolls the list as little as shows row i.
func (s *listState) ScrollIntoView(i int) {
	if s.list != nil {
		s.list.ScrollTo(i, style.Alignment(0))
	}
}

// ScrollToEnd scrolls the list to its last row.
func (s *listState) ScrollToEnd() {
	if s.list != nil {
		s.list.ScrollToEnd()
	}
}

// Visible returns the rows in view, as the list last laid them out.
func (s *listState) Visible() (first, last int) {
	if s.list == nil {
		return 0, -1
	}
	return s.list.Visible()
}

// AtEnd reports whether the list shows its last row.
func (s *listState) AtEnd() bool { return s.list == nil || s.list.AtEnd() }

// Focus gives the list the keyboard.
func (s *listState) Focus() { s.el.Focus() }

// Focused reports whether the list has the keyboard.
func (s *listState) Focused() bool { return s.el.Focused() }

// FocusWithin reports whether the list or a row of it has the keyboard.
func (s *listState) FocusWithin() bool { return s.el.FocusWithin() }

// outlineState is an outline's state, as the views before 1.0 had an
// Outline keep it: its rows, of items open showing their children, which
// its list shows.
type outlineState[K comparable] struct {
	List   listState
	Open   keySet[K]
	Indent float32
	rows   []outlineRow[K]
}

// outlineRow is a row of an outline: its item, how deep it is, the row of
// its parent (-1 for the items at the top), and whether it has children.
type outlineRow[K comparable] struct {
	item   K
	depth  int
	parent int
	branch bool
}

// Rows returns how many rows the outline shows.
func (s *outlineState[K]) Rows() int { return len(s.rows) }

// Item returns the item of row i.
func (s *outlineState[K]) Item(i int) K { return s.rows[i].item }

// Depth returns how deep the item of row i is: 0 at the top.
func (s *outlineState[K]) Depth(i int) int { return s.rows[i].depth }

// Branch reports whether the item of row i has children.
func (s *outlineState[K]) Branch(i int) bool { return s.rows[i].branch }

// flatten lists the rows the outline shows: roots, and the children of
// the items open.
func (s *outlineState[K]) flatten(roots []K, children func(K) []K) {
	s.rows = s.rows[:0]
	var walk func(items []K, depth, parent int)
	walk = func(items []K, depth, parent int) {
		for _, item := range items {
			kids := children(item)
			s.rows = append(s.rows, outlineRow[K]{item: item, depth: depth, parent: parent, branch: kids != nil})
			if kids != nil && s.Open.Has(item) {
				walk(kids, depth+1, len(s.rows)-1)
			}
		}
	}
	walk(roots, 0, -1)
}
