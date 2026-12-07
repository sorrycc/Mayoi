package main

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The views before 1.0 asked an element, as they made it, whether the
// pointer was over it or held it down: the element of the frame before
// told. The parts made anew each frame (live) have new elements, which
// know nothing of the frame before, so what the pointer does is kept
// here, by a key of the element's own, and a change asks for a frame.

// pointerStates are the elements' states by their keys, on the main
// thread.
var pointerStates = map[string]*pointerState{}

// pointerState is what the pointer does to an element.
type pointerState struct {
	hover, press bool
	// x and y are where the pointer last moved over the element, in its
	// box.
	x, y float32
	// seen is the frame that last made the element.
	seen uint64
	// drag is the value dragged over the element, while over, and at
	// where; dragging tells the element is being dragged, and files that
	// files from another app are over it.
	drag     any
	over     bool
	at       ui.Point
	dragging bool
	files    bool
	// on are the elements given each kind of handler, by the kind: an
	// element made once is given its handler once.
	on map[string]ui.Element
}

// first reports whether el is not given the handler of kind yet, and
// notes that it is.
func (st *pointerState) first(kind string, el ui.Element) bool {
	if st.on == nil {
		st.on = map[string]ui.Element{}
	}
	if st.on[kind] == el {
		return false
	}
	st.on[kind] = el
	return true
}

func ptrStateOf(key string) *pointerState {
	st := pointerStates[key]
	if st == nil {
		st = &pointerState{}
		pointerStates[key] = st
	}
	st.seen = frameTick().Peek()
	return st
}

// hovered reports whether the pointer is over the element of key, made
// with el: as the element of the frame before was.
func hovered(el ui.Element, key string) bool {
	st := ptrStateOf(key)
	if st.first("hover", el) {
		el.OnHover(func(in bool) {
			if st.hover != in {
				st.hover = in
				requestFrame()
			}
		})
	}
	return st.hover
}

// pressed reports whether the element of key, made with el, is held
// down by the pointer's first button.
func pressed(el ui.Element, key string) bool {
	st := ptrStateOf(key)
	if st.first("press", el) {
		el.OnPress(func(down bool) {
			if st.press != down {
				st.press = down
				requestFrame()
			}
		})
	}
	return st.press
}

// pointerAt returns where the pointer is over the element of key, made
// with el, in its box, and whether it is over it.
func pointerAt(el ui.Element, key string) (x, y float32, in bool) {
	st := ptrStateOf(key)
	hovered(el, key)
	if st.first("move", el) {
		el.OnPointerMove(func(x, y float32) {
			if st.x != x || st.y != y {
				st.x, st.y = x, y
				requestFrame()
			}
		})
	}
	return st.x, st.y, st.hover
}

// forgetPointerStates lets go of the states of elements no frame made for
// a while.
func forgetPointerStates() {
	now := frameTick().Peek()
	for k, st := range pointerStates {
		if now-st.seen > 600 {
			delete(pointerStates, k)
		}
	}
}

// animationFrame asks for the next frame, as a part that moves with the
// time is made anew in it.
func animationFrame() {
	ui.Current().After(time.Second/60, requestFrame)
}

// frameAfter asks for a frame after d.
func frameAfter(d time.Duration) {
	ui.Current().After(d, requestFrame)
}

// measureText returns the size of s laid out in the style attrs gives,
// wrapping at width (none for 0).
func measureText(s string, attrs style.Attr, width float32) (w, h float32) {
	l := ui.Current().ShapeText(s, attrs, width)
	return l.Width, l.Height
}

// dragOverAt returns the value of type T dragged over the element of key,
// made with el, and whether one is, as the element of the frame before
// told.
func dragOverAt[T any](el ui.Element, key string) (T, bool) {
	st := ptrStateOf(key)
	if st.first("dragover", el) {
		el.OnDragOver(func(v T, over bool) {
			st.over = over
			if over {
				st.drag = v
			} else {
				st.drag = nil
			}
			requestFrame()
		})
	}
	if st.first("dragmove", el) {
		el.OnDragMove(func(v T, at ui.Point) {
			if st.at != at {
				st.at = at
				requestFrame()
			}
		})
	}
	v, ok := st.drag.(T)
	return v, ok && st.over
}

// dragging reports whether the element of key, made with el, is being
// dragged.
func dragging(el ui.Element, key string) bool {
	st := ptrStateOf(key)
	if st.first("dragging", el) {
		el.OnDragging(func(on bool) {
			if st.dragging != on {
				st.dragging = on
				requestFrame()
			}
		})
	}
	return st.dragging
}

// filesOver reports whether files from another app are dragged over the
// element of key, made with el.
func filesOver(el ui.Element, key string) bool {
	st := ptrStateOf(key)
	if st.first("files", el) {
		el.OnFileDragOver(func(over bool) {
			if st.files != over {
				st.files = over
				requestFrame()
			}
		})
	}
	return st.files
}

// tween is a number moving to its target as the views before 1.0 had an
// element's animations move: from where it was when the target changed,
// over d, along ease. Its color form mixes from one color to another.
type tween struct {
	from, to, now float32
	cFrom, cTo    style.Color
	at            time.Time
	d             time.Duration
	ease          ui.Easing
	set           bool
	seen          uint64
}

// tweens are the moving numbers of the parts made anew each frame, by
// their keys, on the main thread.
var tweens = map[string]*tween{}

// moveTo returns the number of key at now, heading for target over d
// along ease, asking for frames while it moves.
func moveTo(key string, target float32, d time.Duration, ease ui.Easing) float32 {
	c := ui.Current()
	now := c.Now()
	tw := tweens[key]
	if tw == nil {
		tw = &tween{from: target, to: target, now: target, at: now, set: true}
		tweens[key] = tw
	}
	tw.seen = frameTick().Peek()
	if target != tw.to {
		tw.from, tw.to, tw.at, tw.d, tw.ease = tw.now, target, now, d, ease
	}
	if tw.d <= 0 || c.Preferences().ReduceMotion {
		tw.now = tw.to
		return tw.now
	}
	t := min(float32(now.Sub(tw.at))/float32(tw.d), 1)
	if t < 0 {
		t = 0
	}
	e := t
	if tw.ease != nil {
		e = tw.ease(t)
	}
	tw.now = tw.from + (tw.to-tw.from)*e
	if t < 1 {
		animationFrame()
	}
	return tw.now
}

// animate is moveTo easing out, as an element's Animate did.
func animate(key string, target float32, d time.Duration) float32 {
	return moveTo(key, target, d, ui.EaseOut)
}

// animateWith is moveTo as an Animation says.
func animateWith(key string, target float32, a ui.Animation) float32 {
	d := a.Duration
	if d == 0 {
		d = motionShow
	}
	ease := a.Ease
	if ease == nil {
		ease = ui.EaseOut
	}
	return moveTo(key, target, d, ease)
}

// jump puts the number of key at v at once.
func jump(key string, v float32) float32 {
	tweens[key] = &tween{from: v, to: v, now: v, set: true, seen: frameTick().Peek()}
	return v
}

// animateColor returns the color of key at now, fading to target as a
// says.
func animateColor(key string, target style.Color, a ui.Animation) style.Color {
	tw := tweens[key]
	if tw == nil || !tw.set {
		tw = &tween{cFrom: target, cTo: target, set: true}
		tweens[key] = tw
	}
	tw.seen = frameTick().Peek()
	if tw.cTo != target {
		// From where it is now.
		k := float32(1)
		if p := tweens[key+"\x00k"]; p != nil {
			k = p.now
		}
		cur := tw.cFrom.Mix(tw.cTo, k)
		tw.cFrom, tw.cTo = cur, target
		jump(key+"\x00k", 0)
	}
	k := animateWith(key+"\x00k", 1, a)
	return tw.cFrom.Mix(tw.cTo, k)
}

// forgetTweens lets go of the numbers no frame read for a while.
func forgetTweens() {
	now := frameTick().Peek()
	for k, tw := range tweens {
		if now-tw.seen > 600 {
			delete(tweens, k)
		}
	}
}

// spanSize returns the size of spans laid out on a line, as a RichText
// shows them.
func spanSize(spans ...ui.Span) (w, h float32) { return spanSizeIn(0, spans...) }

// spanSizeIn returns the size of spans laid out in width (none for 0).
func spanSizeIn(width float32, spans ...ui.Span) (w, h float32) {
	l := ui.ShapeRichText(spans, style.Of(), width)
	return l.Width, l.Height
}

// richSpan is a span of text as the views before 1.0 made it, attribute by
// attribute, which ui turns into a span of 1.0, its look in a style.
type richSpan struct {
	Text                                     string
	Color, Background, DecorationColor       style.Color
	Font, Features                           string
	Size, Radius, DecorationThickness        float32
	Weight                                   int
	Italic, Strikethrough, Underline         bool
	ObjectWidth, ObjectHeight, ObjectDescent float32
}

// ui returns the span as ui shows it.
func (s richSpan) ui() ui.Span {
	attrs := []style.Attr{}
	if s.Color.A > 0 {
		attrs = append(attrs, style.TextColor(s.Color))
	}
	if s.Background.A > 0 {
		attrs = append(attrs, style.Background(s.Background))
	}
	if s.Radius > 0 {
		attrs = append(attrs, style.Radius(s.Radius))
	}
	if s.Font != "" {
		attrs = append(attrs, style.Font(s.Font))
	}
	if s.Features != "" {
		attrs = append(attrs, style.FontFeatures(s.Features))
	}
	if s.Size > 0 {
		attrs = append(attrs, style.FontSize(s.Size))
	}
	if s.Weight > 0 {
		attrs = append(attrs, style.FontWeight(style.Weight(s.Weight)))
	}
	if s.Italic {
		attrs = append(attrs, style.Italic(true))
	}
	if s.Strikethrough {
		attrs = append(attrs, style.Strikethrough(true))
	}
	if s.Underline {
		attrs = append(attrs, style.Underline(true))
	}
	if s.DecorationColor.A > 0 {
		attrs = append(attrs, style.DecorationColor(s.DecorationColor))
	}
	if s.DecorationThickness > 0 {
		attrs = append(attrs, style.DecorationThickness(s.DecorationThickness))
	}
	return ui.Span{Text: s.Text, Style: style.Of(attrs...), ObjectWidth: s.ObjectWidth, ObjectHeight: s.ObjectHeight, ObjectDescent: s.ObjectDescent}
}

// fontAttrs is a font as style attributes.
func fontAttrs(f ui.Font) style.Attr {
	attrs := []style.Attr{}
	if f.Family != "" {
		attrs = append(attrs, style.Font(f.Family))
	}
	if f.Size > 0 {
		attrs = append(attrs, style.FontSize(f.Size))
	}
	if f.Weight > 0 {
		attrs = append(attrs, style.FontWeight(style.Weight(f.Weight)))
	}
	if f.Italic {
		attrs = append(attrs, style.Italic(true))
	}
	if f.Features != "" {
		attrs = append(attrs, style.FontFeatures(f.Features))
	}
	return style.Of(attrs...)
}

// imageOf is an image source as ui.Image takes one.
func imageOf(src ui.ImageSource) func() ui.ImageSource {
	return func() ui.ImageSource { return src }
}

// bound returns a signal of what ptr holds, for an input of 1.0, which
// takes a signal where the views before 1.0 gave a pointer: what the
// input changes is written to ptr, and asks for a frame; what Mayoi
// writes to ptr, the input shows from the frame after.
func bound[T comparable](ptr *T) *ui.Signal[T] {
	sig := ui.NewSignal(*ptr)
	ui.Watch(sig.Get, func(v, _ T) {
		if *ptr != v {
			*ptr = v
			requestFrame()
		}
	})
	ui.Effect(func() {
		tick()
		if v := *ptr; v != sig.Peek() {
			sig.Set(v)
		}
	})
	return sig
}
