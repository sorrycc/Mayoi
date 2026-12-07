package main

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// frameArea is a text area as the views before 1.0 had a frame use it:
// each frame gives it its ranges, gaps, blocks, styles and paints anew,
// which it keeps (reset forgets them) and the area made once follows.
// The area's own methods, as SetTextSelection, are the embedded
// element's.
type frameArea struct {
	*ui.TextAreaElement
	ranges []ui.TextRange
	gaps   []ui.TextGap
	blocks []ui.TextBlock
	attrs  []style.Attr
	// readOnly is whether the area takes no typing this frame.
	readOnly       bool
	draw, drawOver func(p *ui.Painter, r ui.Rect)
	drawBlocks     func(p *ui.Painter, b ui.TextBlock, r ui.Rect)
	drawObjects    func(p *ui.Painter, at int, r ui.Rect)
	// lines is where the area lays its lines out.
	lines ui.Reader[ui.TextLines]
	// ptrX and ptrY are where the pointer is over the area, in its box,
	// while ptrIn.
	ptrX, ptrY float32
	ptrIn      bool
}

// newFrameArea binds the area t made once to what each frame gives it.
func newFrameArea(t *ui.TextAreaElement) *frameArea {
	fa := &frameArea{TextAreaElement: t}
	t.TextRanges(func() []ui.TextRange { tick(); return fa.ranges })
	t.TextGaps(func() []ui.TextGap { tick(); return fa.gaps })
	t.TextBlocks(func() []ui.TextBlock { tick(); return fa.blocks })
	t.ReadOnly(func() bool { tick(); return fa.readOnly })
	t.Element.Style(style.Dynamic(func() style.Attr {
		tick()
		return style.Of(fa.attrs...)
	}))
	t.Element.Draw(func(p *ui.Painter, r ui.Rect) {
		if fa.draw != nil {
			fa.draw(p, r)
		}
	})
	t.Element.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if fa.drawOver != nil {
			fa.drawOver(p, r)
		}
	})
	t.DrawBlocks(func(p *ui.Painter, b ui.TextBlock, r ui.Rect) {
		if fa.drawBlocks != nil {
			fa.drawBlocks(p, b, r)
		}
	})
	t.DrawObjects(func(p *ui.Painter, at int, r ui.Rect) {
		if fa.drawObjects != nil {
			fa.drawObjects(p, at, r)
		}
	})
	t.Element.OnHover(func(in bool) {
		if fa.ptrIn != in {
			fa.ptrIn = in
			requestFrame()
		}
	})
	t.Element.OnPointerMove(func(x, y float32) {
		if fa.ptrX != x || fa.ptrY != y {
			fa.ptrX, fa.ptrY = x, y
			requestFrame()
		}
	})
	fa.lines = t.TrackLines()
	redrawEachFrame(t.Element)
	return fa
}

// reset forgets what the frame before gave the area.
func (fa *frameArea) reset() {
	fa.ranges, fa.gaps, fa.blocks, fa.attrs = fa.ranges[:0], fa.gaps[:0], fa.blocks[:0], fa.attrs[:0]
	fa.draw, fa.drawOver, fa.drawBlocks, fa.drawObjects = nil, nil, nil, nil
	fa.readOnly = false
}

// TextRanges styles runs of the text this frame.
func (fa *frameArea) TextRanges(r ...ui.TextRange) { fa.ranges = append(fa.ranges, r...) }

// TextGaps puts room above paragraphs this frame.
func (fa *frameArea) TextGaps(g ...ui.TextGap) { fa.gaps = append(fa.gaps, g...) }

// TextBlocks shows runs of paragraphs as boxes this frame.
func (fa *frameArea) TextBlocks(b ...ui.TextBlock) { fa.blocks = append(fa.blocks, b...) }

// Style gives the area style attributes this frame.
func (fa *frameArea) Style(attrs ...style.Attr) *frameArea {
	fa.attrs = append(fa.attrs, attrs...)
	return fa
}

// ReadOnly has the area take no typing this frame, while on.
func (fa *frameArea) ReadOnly(on bool) *frameArea {
	fa.readOnly = on
	return fa
}

// Draw paints under the text this frame.
func (fa *frameArea) Draw(fn func(p *ui.Painter, r ui.Rect)) { fa.draw = fn }

// DrawOver paints over the text this frame.
func (fa *frameArea) DrawOver(fn func(p *ui.Painter, r ui.Rect)) { fa.drawOver = fn }

// DrawBlocks paints the blocks this frame.
func (fa *frameArea) DrawBlocks(fn func(p *ui.Painter, b ui.TextBlock, r ui.Rect)) {
	fa.drawBlocks = fn
}

// DrawObjects paints the inline objects this frame.
func (fa *frameArea) DrawObjects(fn func(p *ui.Painter, at int, r ui.Rect)) {
	fa.drawObjects = fn
}

// PointerPosition returns where the pointer is over the area, in its box,
// and whether it is over it.
func (fa *frameArea) PointerPosition() (x, y float32, over bool) {
	return fa.ptrX, fa.ptrY, fa.ptrIn
}

// Lines returns where the area laid its lines out, as the frame before
// left them.
func (fa *frameArea) Lines() ui.TextLines { return ui.Untrack(fa.lines.Get) }

// Hovered reports whether the pointer is over the area.
func (fa *frameArea) Hovered() bool { return fa.ptrIn }
