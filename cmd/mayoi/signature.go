package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/egoist/mygo/ui"
	"mayoi/internal/bg"
	"mayoi/internal/lsp"
	"mayoi/locales"
)

type signatureSession struct {
	ed        *editor
	server    *lspServer
	client    *lsp.Client
	asked     int
	manual    bool
	version   uint64
	waitingAt time.Time
	sel       [2]int
	valid     func() bool
	cancel    context.CancelFunc
	help      lsp.SignatureHelp
	card      *hoverCard
}

func (a *app) closeSignature() {
	s := &a.signature
	if s.ed == nil && s.cancel == nil {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	// Closing invalidates even an answer already posted to the UI queue.
	*s = signatureSession{asked: s.asked + 1}
}

func (a *app) showSignatureHelp() {
	d := a.textEditor()
	if d == nil || d.composing || len(d.cursors) > 0 {
		return
	}
	server := a.lspFor(d.document, false)
	if server == nil {
		a.tell(note{message: locales.LspNone(languageOf(d.document))})
		return
	}
	a.hushRest()
	a.hover, a.hoverAsked = nil, a.hoverAsked+1
	a.askSignature(d, server, lsp.SignatureHelpContext{TriggerKind: 1}, true)
}

func (a *app) signatureFollow(c *ui.Context, d *editor) {
	if a.activeEditor() != d {
		return
	}
	typed := d.signatureTrigger
	d.signatureTrigger = ""
	s := &a.signature
	if s.ed != nil && (s.valid == nil || !s.valid()) {
		a.closeSignature()
	}
	if !d.vscroll.Focused(c) || a.blurred || d.locked() || len(d.cursors) > 0 ||
		a.wikiSug.open || a.prefs().Vim && d.vim.mode != vimInsert && !s.manual {
		a.closeSignature()
		return
	}
	if d.composing {
		if s.cancel != nil {
			s.cancel()
			s.cancel = nil
			s.asked++
			s.sel = [2]int{-1, -1}
		}
		return
	}
	active := s.ed == d
	if !active && typed == "" {
		return
	}
	if active && s.version == d.buf.Version() && s.sel == d.sel {
		return
	}
	server := a.lspRunningFor(d.document)
	cl := server.live()
	if cl == nil || !cl.SignatureHelp() {
		a.closeSignature()
		return
	}
	trigger := lsp.SignatureHelpContext{TriggerKind: 3}
	snap := d.buf.Snapshot()
	at := min(d.sel[1], snap.Len())
	if typed != "" && at > 0 && snap.Slice(at-1, at) == typed {
		ch := typed
		if slices.Contains(cl.SignatureTriggers(), ch) || active && slices.Contains(cl.SignatureRetriggers(), ch) {
			trigger.TriggerKind, trigger.TriggerCharacter = 2, ch
		}
	}
	if !active && trigger.TriggerKind != 2 {
		return
	}
	a.askSignature(d, server, trigger, false)
}

func (a *app) askSignature(d *editor, server *lspServer, trigger lsp.SignatureHelpContext, manual bool) {
	s := &a.signature
	if s.ed != d || s.server != server || s.valid == nil || !s.valid() {
		a.closeSignature()
	}
	if s.cancel != nil {
		s.cancel()
	}
	s.ed, s.server, s.version, s.sel = d, server, d.buf.Version(), d.sel
	s.client = server.live()
	if manual {
		s.manual = true
		s.waitingAt = a.frameAt
	}
	root, path, language, picks := a.root, d.path, languageOf(d.document), a.picksOpened
	// Session validity deliberately excludes the version and selection. Each
	// request below gets its own strict lspAsked check of those two values.
	s.valid = func() bool {
		return a.root == root && a.activeEditor() == d && d.path == path && languageOf(d.document) == language &&
			a.picksOpened == picks && server.current() && (s.client == nil || server.live() == s.client)
	}
	if len(s.help.Signatures) > 0 {
		active := s.help
		trigger.IsRetrigger, trigger.ActiveSignatureHelp = true, &active
	}
	current := a.lspAsked(server, d, &s.asked)
	a.startSignatureRequest(d, server, trigger, manual, current)
}

func (a *app) startSignatureRequest(d *editor, server *lspServer, trigger lsp.SignatureHelpContext, manual bool, current func() bool) {
	s := &a.signature
	language := languageOf(d.document)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	s.cancel = cancel
	snap, pos, uri := d.buf.Snapshot(), caretPosition(d), serverURI(d.path)
	bg.Go(func() {
		defer cancel()
		cl := server.live()
		if manual && cl == nil {
			cl = server.wait(5 * time.Second)
		}
		var help lsp.SignatureHelp
		var err error
		unsupported := cl != nil && !cl.SignatureHelp()
		if cl != nil && cl.SignatureHelp() && ctx.Err() == nil {
			// Retriggering must not cancel a partially written didChange and
			// close the shared server transport. Keep the synchronization bounded.
			syncCtx, synced := context.WithTimeout(context.Background(), 5*time.Second)
			_, err = cl.OpenContext(syncCtx, uri, language, snap.String())
			synced()
			if err == nil && ctx.Err() == nil {
				help, err = cl.SignatureHelpAt(ctx, uri, lsp.Position(pos), trigger)
			}
		}
		a.post(func() {
			if s.ed != d || !current() || !s.valid() {
				return
			}
			if cl != server.live() {
				a.closeSignature()
				if manual {
					a.lspFailed(server)
				}
				return
			}
			s.client, s.cancel, s.waitingAt = cl, nil, time.Time{}
			if unsupported {
				a.closeSignature()
				if manual {
					a.tell(note{message: locales.SignatureUnsupported()})
				}
				return
			}
			a.receiveSignature(help, err, manual)
		})
	})
}

func (a *app) receiveSignature(help lsp.SignatureHelp, err error, manual bool) {
	s := &a.signature
	if err != nil || len(help.Signatures) == 0 {
		server := s.server
		a.closeSignature()
		if manual {
			if server.state() != lspRunning {
				a.lspFailed(server)
			} else if err != nil {
				server.plugin.Log("warn", "signatureHelp: "+err.Error())
				a.tell(note{message: locales.SignatureFailed()})
			} else {
				a.tell(note{message: locales.SignatureNone()})
			}
		}
		return
	}
	if help.ActiveSignature < 0 || help.ActiveSignature >= len(help.Signatures) {
		help.ActiveSignature = 0
	}
	s.help = help
	a.signatureCard()
}

func (a *app) signatureCard() {
	s := &a.signature
	sig := s.help.Signatures[s.help.ActiveSignature]
	parts := []string{}
	active := signatureParameter(s.help)
	if active >= 0 {
		if doc := lsp.MarkupText(sig.Parameters[active].Documentation); doc != "" {
			parts = append(parts, doc)
		}
	}
	if doc := lsp.MarkupText(sig.Documentation); doc != "" {
		parts = append(parts, doc)
	}
	s.card = newHoverCard(s.ed, strings.Join(parts, "\n\n---\n\n"), nil, s.ed.sel[1])
}

func (a *app) stepSignature(delta int) {
	s := &a.signature
	if s.ed == nil || s.valid == nil || !s.valid() || len(s.help.Signatures) < 2 {
		return
	}
	// A pending retrigger must not undo a choice made after it was sent.
	pending := s.cancel != nil
	if pending {
		s.cancel()
		s.cancel = nil
	}
	s.asked++
	s.help.ActiveSignature = (s.help.ActiveSignature + len(s.help.Signatures) + delta) % len(s.help.Signatures)
	a.signatureCard()
	if pending {
		a.askSignature(s.ed, s.server, lsp.SignatureHelpContext{TriggerKind: 3}, false)
	}
	a.invalidate()
}

func signatureParameter(help lsp.SignatureHelp) int {
	sig := help.Signatures[help.ActiveSignature]
	if len(sig.Parameters) == 0 {
		return -1
	}
	active := help.ActiveParameter
	if sig.ActiveParameter != nil {
		active = *sig.ActiveParameter
	}
	if active < 0 || active >= len(sig.Parameters) {
		return 0
	}
	return active
}

// signatureParameterSpan returns byte boundaries, rejecting UTF-16 offsets
// inside a surrogate pair rather than highlighting a different parameter.
func signatureParameterSpan(sig lsp.SignatureInformation, active int) (int, int) {
	if active < 0 || active >= len(sig.Parameters) {
		return 0, 0
	}
	// A string label may also name the function itself.
	from := strings.IndexByte(sig.Label, '(') + 1
	for i := 0; i <= active; i++ {
		var label string
		start, end := 0, 0
		if json.Unmarshal(sig.Parameters[i].Label, &label) == nil {
			if label == "" {
				return 0, 0
			}
			at := strings.Index(sig.Label[from:], label)
			if at < 0 {
				return 0, 0
			}
			start, end = from+at, from+at+len(label)
		} else {
			start, end = signatureOffsetSpan(sig.Label, sig.Parameters[i].Label)
			if end == 0 {
				return 0, 0
			}
		}
		if i == active {
			return start, end
		}
		from = end
	}
	return 0, 0
}

func signatureOffsetSpan(label string, raw json.RawMessage) (int, int) {
	var offsets []int
	if json.Unmarshal(raw, &offsets) != nil || len(offsets) != 2 || offsets[0] < 0 || offsets[1] < offsets[0] {
		return 0, 0
	}
	from, to, units := -1, -1, 0
	for at, r := range label {
		if units == offsets[0] {
			from = at
		}
		if units == offsets[1] {
			to = at
		}
		units += utf16.RuneLen(r)
	}
	if units == offsets[0] {
		from = len(label)
	}
	if units == offsets[1] {
		to = len(label)
	}
	if from >= 0 && to >= from {
		return from, to
	}
	return 0, 0
}

func (a *app) signatureView(c *ui.Context) {
	s := &a.signature
	if s.ed == nil {
		return
	}
	if s.valid == nil || !s.valid() || a.blurred || !s.ed.vscroll.Focused(c) {
		a.closeSignature()
		return
	}
	h := s.card
	if h == nil {
		if s.waitingAt.IsZero() {
			return
		}
		if wait := readingShows - c.Now().Sub(s.waitingAt); wait > 0 {
			c.After(wait)
			return
		}
		h = &hoverCard{ed: s.ed}
		s.card = h
	}
	h.at, h.xKnown = s.ed.sel[1], false
	at, shows := a.hoverAnchor(h)
	if !shows {
		return
	}
	a.signaturePopup(c, h, at)
}

func (a *app) signaturePopup(c *ui.Context, h *hoverCard, at ui.Rect) {
	s := &a.signature
	winW, winH := c.Size()
	comp := ui.Rect{}
	if a.completion.ed == s.ed && len(a.completion.items) > 0 {
		comp = a.completion.rect
	}
	key := [4]any{"signature-help"}
	if len(s.help.Signatures) > 0 {
		key[1], key[2], key[3] = s.help.Signatures[s.help.ActiveSignature].Label, h.tree.Text, signatureParameter(s.help)
	}
	ui.Overlay(c, func() {
		// A new signature or its docs need their own measured width before paint.
		box := ui.Column(c.Key(key)).Absolute().Radius(8).Clip()
		measured := box.Bounds()
		x, w, edge, maxH, above := signaturePlace(at, s.ed.lastView, winW, measured.W, comp)
		if maxH <= 0 {
			return
		}
		box = a.floating(c, box.Left(x).MaxWidth(w).MaxHeight(maxH), false).
			KeepFocus().Role(ui.RoleTooltip).Label(locales.CmdSignatureHelp())
		if above {
			box.Bottom(winH - edge)
		} else {
			box.Top(edge)
		}
		box.Children(func() {
			if len(s.help.Signatures) == 0 {
				ui.Text(c, locales.SignatureLoading()).Padding(8, 12).FontSize(12.5).TextColor(a.pal.muted)
			} else {
				a.signatureContents(c)
			}
		})
		if measured.W == 0 && x < at.X {
			box.Opacity(0)
			a.invalidate()
		}
		h.rect = measured
	})
}

// signaturePlace keeps both cards visible. Near an editor edge the signature
// can sit beyond completion when the opposite side has less usable room.
func signaturePlace(at, view ui.Rect, winW, cardW float32, comp ui.Rect) (x, w, edge, maxH float32, above bool) {
	if comp.H > 0 {
		bottom := view.Y + view.H
		if comp.Y >= at.Y+at.H {
			up := at.Y - hoverGap - view.Y - hoverMargin
			down := bottom - hoverMargin - comp.Y - comp.H - hoverGap
			if up >= hoverAbove || up >= down {
				view.H = at.Y + at.H - view.Y
			} else {
				at.Y, at.H = comp.Y+comp.H, 0
				view.Y, view.H = at.Y, bottom-at.Y
			}
		} else {
			down := bottom - hoverMargin - at.Y - at.H - hoverGap
			up := comp.Y - hoverGap - view.Y - hoverMargin
			if down >= hoverAbove || down >= up {
				view.Y, view.H = at.Y, bottom-at.Y
			} else {
				at.Y, at.H = comp.Y, 0
				view.H = at.Y - view.Y
			}
		}
	}
	return hoverPlace(at, view, winW, cardW)
}

func (a *app) signatureContents(c *ui.Context) {
	s, p, f := &a.signature, a.pal, a.font
	h := s.card
	ui.Scroll(c.Key("signature-scroll")).TrackScroll(&h.scroll).KeepFocus().Children(func() {
		ui.Column(c.Key("signature-label")).Gap(4).Padding(8, 12).Background(p.editor).Children(func() {
			if len(s.help.Signatures) > 1 {
				a.signatureSwitchView(c)
			}
			sig := s.help.Signatures[s.help.ActiveSignature]
			from, to := signatureParameterSpan(sig, signatureParameter(s.help))
			ui.RichText(c.Key("signature-text"),
				ui.Span{Text: sig.Label[:from], Font: f.family, Size: f.size, Color: p.text},
				ui.Span{Text: sig.Label[from:to], Font: f.family, Size: f.size, Color: p.accent, Weight: 600},
				ui.Span{Text: sig.Label[to:], Font: f.family, Size: f.size, Color: p.text}).FontSize(f.size)
		})
		if len(h.sig)+len(h.docs) > 0 {
			ui.Column(c.Key("signature-docs")).Padding(8, 12).Children(func() {
				a.markdownBlocksView(c, "signature-docs", append(slices.Clone(h.sig), h.docs...), a.settings.FontSize)
			})
		}
	})
}

func (a *app) signatureSwitchView(c *ui.Context) {
	s, p := &a.signature, a.pal
	ui.Row(c.Key("signature-switch")).AlignItems(ui.Center).Gap(4).Children(func() {
		if a.iconButton(c.Key("previous"), iconChevronLeft, locales.CmdSignaturePrevious(), false).KeepFocus().Clicked() {
			a.stepSignature(-1)
		}
		ui.Text(c, fmt.Sprintf("%d / %d", s.help.ActiveSignature+1, len(s.help.Signatures))).FontSize(11.5).FontFeatures("tnum").TextColor(p.muted)
		if a.iconButton(c.Key("next"), iconChevronRight, locales.CmdSignatureNext(), false).KeepFocus().Clicked() {
			a.stepSignature(1)
		}
	})
}
