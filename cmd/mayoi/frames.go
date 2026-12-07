package main

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Mayoi keeps its state in plain Go values, which change as the user and
// the app's work go, and asks for a frame (app.invalidate) after each
// change. MyGo 1.0's views run once and follow signals: the frame signal
// stands for all of Mayoi's state. Each frame asked for runs the work of
// the projects that wait for one (beforeFrame), then counts the signal
// up, which runs again the bindings, and makes anew the parts (live),
// that read it. What holds state of its own, as a text area, a terminal
// or a scroll view, is made once, outside those parts, and follows the
// state through bindings.

// frameTick counts the frames asked for. Read it (tick) where a binding
// or a part follows Mayoi's state.
var frameTick = sync.OnceValue(func() *ui.Signal[uint64] { return ui.NewSignal(uint64(0)) })

// tick reads the frame signal, so that what reads it runs again each
// frame.
func tick() uint64 { return frameTick().Get() }

// framePending says a frame was asked for and not run yet: the asks of
// a busy moment make one.
var framePending atomic.Bool

// frameWork are the works of the windows, the projects and the views to
// run before each frame, and after its parts were made, each in the
// window it was given in.
var frameWork struct {
	mu    sync.Mutex
	works map[any]*frameEntry
}

// frameEntry is the work of an owner: in the window of c, before and
// after each frame.
type frameEntry struct {
	c             *ui.Context
	before, after func()
}

// frameCtxs are the windows' contexts, which a frame is posted to.
var frameCtxs struct {
	mu   sync.Mutex
	list []*ui.Context
}

// addFrameCtx lets frames be posted to the window of c, until it goes.
func addFrameCtx(c *ui.Context) {
	frameCtxs.mu.Lock()
	frameCtxs.list = append(frameCtxs.list, c)
	frameCtxs.mu.Unlock()
}

// dropFrameCtx forgets the window of c.
func dropFrameCtx(c *ui.Context) {
	frameCtxs.mu.Lock()
	frameCtxs.list = slices.DeleteFunc(frameCtxs.list, func(o *ui.Context) bool { return o == c })
	frameCtxs.mu.Unlock()
}

// requestFrame asks for a frame, which each window runs on the main
// thread after what runs there now. Safe from any goroutine.
func requestFrame() {
	if framePending.Swap(true) {
		return
	}
	frameCtxs.mu.Lock()
	list := slices.Clone(frameCtxs.list)
	frameCtxs.mu.Unlock()
	if len(list) == 0 {
		// No window yet: the first one's view runs the frame.
		framePending.Store(false)
		return
	}
	for _, c := range list {
		c.Post(func() { runFrame(c) })
	}
}

// runFrame runs the frame of the window of c: the work of its windows,
// projects and views, then the views that follow it.
func runFrame(c *ui.Context) {
	framePending.Store(false)
	syncScrolls()
	for _, w := range frameWorks(c) {
		if w.before != nil {
			w.before()
		}
	}
	sig := frameTick()
	sig.Set(sig.Peek() + 1)
	ui.Flush()
	for _, w := range frameWorks(c) {
		if w.after != nil {
			w.after()
		}
	}
	applyScrolls()
	forgetPointerStates()
	forgetTweens()
}

// frameWorks returns the works of the window of c, for running without
// the lock: those of the window first, then the projects', then the
// rest, as an editor's, which the work of its project goes before.
func frameWorks(c *ui.Context) []*frameEntry {
	frameWork.mu.Lock()
	defer frameWork.mu.Unlock()
	var ordered [3][]*frameEntry
	for owner, w := range frameWork.works {
		if w.c != c {
			continue
		}
		switch owner.(type) {
		case *frame:
			ordered[0] = append(ordered[0], w)
		case *app:
			ordered[1] = append(ordered[1], w)
		default:
			ordered[2] = append(ordered[2], w)
		}
	}
	return append(append(ordered[0], ordered[1]...), ordered[2]...)
}

// onFrame runs before before each frame and after after its parts were
// made, either nil for none, for owner until offFrame, in the window of
// the view that calls it.
func onFrame(owner any, before, after func()) {
	c := ui.Current()
	frameWork.mu.Lock()
	defer frameWork.mu.Unlock()
	if frameWork.works == nil {
		frameWork.works = map[any]*frameEntry{}
	}
	frameWork.works[owner] = &frameEntry{c, before, after}
}

// offFrame lets the works of owner go.
func offFrame(owner any) {
	frameWork.mu.Lock()
	delete(frameWork.works, owner)
	frameWork.mu.Unlock()
}

// live makes what fn makes anew each frame, as the views before 1.0
// did: for the parts that hold no state of their own, which are made
// anew rather than changed.
func live(fn func()) {
	ui.Dynamic(func() {
		tick()
		fn()
	})
}

// liveOn makes what fn makes anew only as key changes, which it reads
// each frame: for the parts whose state a frame keeps, as a list of rows
// that change only as their items do.
func liveOn[K comparable](key func() K, fn func(K)) {
	ui.DynamicOn(func() K {
		tick()
		return key()
	}, fn)
}

// frameStyle is the attributes fn returns as the frame makes them: for
// an element made once whose look follows Mayoi's state, as the states
// of it (s.Hover…) in the palette's colors, whose attributes are
// constants.
func frameStyle(fn func() style.Attr) style.Attr {
	return style.Dynamic(func() style.Attr {
		tick()
		return fn()
	})
}

// follow returns a binding of what get reads of Mayoi's state, which
// changes each frame.
func follow[T any](get func() T) func() T {
	return func() T {
		tick()
		return get()
	}
}

// services are the window's services that the views before 1.0 found in
// ui.Services: its clipboard and the opening of URLs, and frames.
type services struct {
	c *ui.Context
}

func (s *services) ctx() *ui.Context {
	if s == nil || s.c == nil {
		return ui.Current()
	}
	return s.c
}

// OpenURL opens url in the browser.
func (s *services) OpenURL(url string) { s.ctx().OpenURL(url) }

// WriteClipboard copies text to the clipboard.
func (s *services) WriteClipboard(text string) { s.ctx().WriteClipboard(text) }

// ReadClipboard returns the text on the clipboard.
func (s *services) ReadClipboard() string { return s.ctx().Clipboard().Text() }

// Invalidate asks for a frame. Safe from any goroutine.
func (s *services) Invalidate() { requestFrame() }

// Now is the window's time.
func (s *services) Now() time.Time { return s.ctx().Now() }

// keptFills are what the scroll views keptScroll made show, by their
// keys, as the frame last gave them, and the signal that has them shown.
var keptFills = map[string]*keptFill{}

type keptFill struct {
	fill func()
	gen  *ui.Signal[uint64]
}

// keptScroll is a scroll view of key in the style st, made once, so that
// it keeps where it is scrolled to in a part made anew each frame: what
// fill makes in it is made anew as the part is, after it.
func keptScroll(key string, st style.Attr, fill func()) ui.Element {
	kf := keptFills[key]
	if kf == nil {
		kf = &keptFill{gen: ui.NewSignal(uint64(0))}
		keptFills[key] = kf
	}
	kf.fill = fill
	sv := ui.Keep(key, func() ui.Element {
		sv := ui.ScrollView().Key(key).Style(st)
		sv.Children(func() {
			ui.Dynamic(func() {
				kf.gen.Get()
				if kf.fill != nil {
					kf.fill()
				}
			})
		})
		ui.OnCleanup(func() {
			if keptFills[key] == kf {
				delete(keptFills, key)
			}
		})
		return sv
	})
	kf.gen.Set(kf.gen.Peek() + 1)
	return sv
}
