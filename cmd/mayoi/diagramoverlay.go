package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/locales"
)

// diagramOverlay is a block of Mermaid of a Markdown preview shown over
// the whole window, where it zooms and moves as a .mmd file's preview.
type diagramOverlay struct {
	// from is the preview the block is in, and line the block's line,
	// which find it again as the preview parses its text again.
	from *viewer
	line int
	// shown is the diagram of the block view shows, a copy of it, so
	// that its labels are shaped for the scale here, not the preview's.
	shown *mermaidDiagram
	view  *viewer
	// focused is set once the overlay took the keyboard.
	focused bool
}

// openDiagram shows a block of Mermaid of a preview over the window.
func (a *app) openDiagram(from *viewer, b markdownBlock) {
	o := &diagramOverlay{from: from, line: b.line, view: &viewer{loaded: true}}
	o.show(b.diagram, a.mermaidStyle())
	a.diagram = o
}

// show has the overlay show d, drawn in st, fitting it again when it is
// another size.
func (o *diagramOverlay) show(d *mermaidDiagram, st mermaidStyle) {
	dg := *d
	dg.shaped, dg.scale = nil, 0
	v := o.view
	if v.src != nil && (v.w != dg.w || v.h != dg.h) {
		v.zoom, v.panX, v.panY = 0, 0, 0
	}
	o.shown = d
	v.diagram, v.src, v.w, v.h, v.style = &dg, dg.svg, dg.w, dg.h, st
}

// diagramBlock is the block the overlay shows, as the preview has it now, nil
// once the preview or the block is gone or the block draws no diagram.
func (a *app) diagramBlock(o *diagramOverlay) *markdownBlock {
	m := o.from.markdown
	if m == nil || !a.viewerShown(o.from) {
		return nil
	}
	for i := range m.blocks {
		if b := &m.blocks[i]; b.line == o.line && b.kind == markdownCodeBlock {
			if b.diagram == nil || b.diagram.err != "" {
				return nil
			}
			return b
		}
	}
	return nil
}

// viewerShown reports whether a tab of the editor area has the viewer:
// as its own, as an editor's Reading view, or as a block an editor's Live
// Preview draws, as in its last frame.
func (a *app) viewerShown(v *viewer) bool {
	for _, col := range a.cols {
		for _, t := range col.tabs {
			if t.view == v || t.ed != nil && t.ed.preview == v {
				return true
			}
			if t.ed == nil {
				continue
			}
			for _, lv := range t.ed.livePane.views {
				if lv.v == v && a.frame-lv.frame <= 1 {
					return true
				}
			}
		}
	}
	return false
}

func (a *app) diagramOverlayView() {
	o := a.diagram
	if o == nil {
		return
	}
	b := a.diagramBlock(o)
	if b == nil {
		a.diagram = nil
		return
	}
	if b.diagram != o.shown {
		// Drawn again, as the theme or the text changed.
		o.show(b.diagram, a.mermaidStyle())
	}
	p, v := a.pal, o.view
	ui.Overlay(func() {
		back := a.dialogBack()
		back.Children(func() {
			box := a.floating(ui.Column().Style(s.Grow(1), s.AlignSelf(s.Stretch), s.Margin(titleBarH+8, 24, 24, 24), s.Radius(10), s.Overflow(s.Clip)), true).
				Role(ui.RoleDialog).Label(b.language)
			box.Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(2), s.Padding(6, 8, 6, 12), s.BorderWidth(1), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.border)).Children(func() {
					ui.Text(b.language).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true), s.Grow(1))
					a.smallButton(iconMinus, locales.CmdViewZoomOut(), func() {
						v.zoomBy(-1)
					})
					zoom := ui.ButtonBase().Key("diagram-zoom").Style(s.Height(20), s.MinWidth(44), s.Padding(0, 6), s.Radius(4), s.Justify(s.Center), s.Align(s.Center), s.Hover(s.Background(p.hover))).
						Label(locales.FitToView()).Tooltip(locales.FitToView()).Group()
					zoom.Children(func() {
						ui.Text(v.zoomPercent()).Style(s.FontSize(12), s.TextColor(p.muted), s.GroupHover(s.TextColor(p.text)), s.SingleLine(true))
					})
					zoom.OnClick(func() {
						v.zoomBy(0)
					})
					a.smallButton(iconPlus, locales.CmdViewZoomIn(), func() {
						v.zoomBy(1)
					})
					a.smallButton(iconCopy, locales.CopyCode(), func() {
						a.services.WriteClipboard(markdownRunsText(b.runs))
						a.tell(note{message: locales.CopiedCode()})
					})
					a.diagramButtons(b.diagram, o.from.doc, a.diagramNumber(o.from, b.line))
					a.smallButton(iconX, locales.CloseDiagram(), func() {
						a.diagram = nil
					})
				})
				ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
					a.viewerView(v, b.language)
				})
			})
			if !o.focused {
				o.focused = true
				v.pane.Focus()
			}
			box.OnPressOutside(func() { a.diagram = nil })
			back.OverlayShortcut(0, ui.KeyEscape, func() { a.diagram = nil })
		})
	})
}
