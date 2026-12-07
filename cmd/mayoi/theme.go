package main

import (
	"math"
	"reflect"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/highlight"
	"mayoi/internal/settings"
)

// palette is Mayoi's look: the colors of its chrome, of the code and of
// the terminal, for a light or a dark window, or for a theme of its own as
// The Matrix. Widgets take theirs from the ui.Theme that applyTheme
// derives from it.
type palette struct {
	dark bool
	// mono draws the icons of files in the palette's own colors rather
	// than their languages', and every alert in the accent.
	mono bool

	editor    style.Color // the editor and the terminal
	chrome    style.Color // the sidebar, the tab strip and the panel's header
	panel     style.Color // the bottom panel
	border    style.Color
	hover     style.Color
	active    style.Color // a chosen row
	text      style.Color
	muted     style.Color
	faint     style.Color
	accent    style.Color
	accentDim style.Color
	// fill is the accent as a button's background, under fillText, and
	// fillHover and fillPressed the button under the pointer and pressed.
	fill, fillHover, fillPressed, fillText style.Color
	// dangerFill is danger as a button's background, under dangerText,
	// for a button that loses something, as Discard; dangerHover and
	// dangerPressed are derived from it.
	dangerFill, dangerHover, dangerPressed, dangerText style.Color
	// The faces of controls, as the theme's Surface, SurfaceHover and
	// SurfacePressed.
	surface, surfaceHover, surfacePressed style.Color
	scrollbar                             style.Color
	// inverse fills tooltips and toasts, under inverseText: zero for the
	// theme's own.
	inverse, inverseText style.Color
	line                 style.Color // the caret's line
	selection            style.Color
	// The selection as the editor paints it, opaque over its background:
	// while it has the keyboard, and fainter while it has not.
	selected, selectedDim style.Color
	gutter                style.Color // line numbers
	gutterNow             style.Color // the caret's line number
	status                style.Color
	statusFg              style.Color
	modified              style.Color
	danger                style.Color
	match                 style.Color // a match of find
	matchNow              style.Color // the current match
	matchRing             style.Color
	guide                 style.Color // indent guides
	guideNow              style.Color // the guide of the caret's block
	bracket               style.Color // the brackets paired at the caret
	word                  style.Color // the other occurrences of the word at the caret
	cursor                style.Color // the block cursor of vim's normal mode
	shadow                style.Color
	added                 style.Color // lines changed since Git's last commit
	changed               style.Color
	removed               style.Color
	// modifiedFg, addedFg, removedFg and dangerFg are those colors as
	// text: the same hues, darker on a light window or lighter on a dark
	// one, as far as they need to read at 4.5:1 on the chrome and the
	// editor. The marks and tints keep the brighter ones.
	modifiedFg, addedFg, removedFg, dangerFg style.Color
	// rule, when set, is the theme's own hairline along the foot of the
	// title bar and the top of the status bar, in place of the border;
	// gilt, when set, is the light of its gold, which runs to the middle
	// of the line along the top of the tab shown, with a gem there.
	rule, gilt style.Color
	// card, when set, is the radius of the card the editors and the panel
	// below them sit in, as Qoder's workbench has: the title bar, the
	// sidebar and the status bar are a shell around it in the chrome, with
	// no lines between them, grained as much as grain says, from 0 to 1.
	card, grain float32
	// strip is the tab strip's background: the chrome, but for a theme
	// whose editors sit in a card, whose own it is.
	strip style.Color
	// sentence titles the sidebar and the panel in sentence case, as
	// Explorer, rather than in capitals.
	sentence bool

	syntax [highlight.Kinds]style.Color
	// ansi is the terminal's 16 colors: black, red, green, yellow, blue,
	// magenta, cyan and white, then their bright kinds.
	ansi [16]style.Color
}

func darkPalette() *palette {
	p := &palette{
		dark:      true,
		editor:    style.Hex("#18181d"),
		chrome:    style.Hex("#131317"),
		panel:     style.Hex("#151519"),
		border:    style.Hex("#26262e"),
		hover:     style.RGBA(255, 255, 255, 0.045),
		active:    style.RGBA(139, 124, 246, 0.16),
		text:      style.Hex("#d6d6de"),
		muted:     style.Hex("#8c8c99"),
		faint:     style.Hex("#666672"),
		accent:    style.Hex("#8b7cf6"),
		accentDim: style.RGBA(139, 124, 246, 0.55),
		line:      style.RGBA(255, 255, 255, 0.035),
		selection: style.RGBA(139, 124, 246, 0.30),
		gutter:    style.Hex("#62626e"),
		gutterNow: style.Hex("#b9b9c6"),
		status:    style.Hex("#131317"),
		statusFg:  style.Hex("#8c8c99"),
		modified:  style.Hex("#e8b86d"),
		danger:    style.Hex("#f0718b"),
		match:     style.RGBA(232, 184, 109, 0.20),
		matchNow:  style.RGBA(232, 184, 109, 0.38),
		matchRing: style.RGBA(232, 184, 109, 0.85),
		guide:     style.RGBA(255, 255, 255, 0.065),
		guideNow:  style.RGBA(255, 255, 255, 0.22),
		bracket:   style.RGBA(255, 255, 255, 0.30),
		word:      style.RGBA(255, 255, 255, 0.075),
		shadow:    style.RGBA(0, 0, 0, 0.35),
		added:     style.Hex("#4fa86d"),
		changed:   style.Hex("#5a8ee0"),
		removed:   style.Hex("#e0607e"),
		// The dark accent is light, for marks on a dark ground: white on
		// it would be hard to read, so buttons take a deeper purple, with
		// white on it at 4.6:1.
		fill:     style.Hex("#7260e3"),
		fillText: style.Hex("#ffffff"),
		// The danger of a dark window is light, as the accent is: white
		// on it would be hard to read.
		dangerFill:     style.Hex("#bb3253"),
		dangerText:     style.Hex("#ffffff"),
		surface:        style.Hex("#202027"),
		surfaceHover:   style.Hex("#272730"),
		surfacePressed: style.Hex("#2e2e38"),
		scrollbar:      style.RGBA(255, 255, 255, 0.16),
		inverse:        style.Hex("#2b2b34"),
		inverseText:    style.Hex("#e6e6ee"),
		ansi: [16]style.Color{
			style.Hex("#2a2a33"), style.Hex("#f0718b"), style.Hex("#a9d48f"), style.Hex("#e8c482"),
			style.Hex("#8fb4ff"), style.Hex("#b99cf7"), style.Hex("#7dcfe0"), style.Hex("#d6d6de"),
			style.Hex("#5a5a66"), style.Hex("#ff8fa5"), style.Hex("#bfe6a5"), style.Hex("#f5d699"),
			style.Hex("#a9c6ff"), style.Hex("#cdb5fa"), style.Hex("#9ee0ee"), style.Hex("#ffffff"),
		},
	}
	p.fillHover, p.fillPressed = p.fill.Mix(white, 0.1), p.fill.Mix(black, 0.15)
	s := &p.syntax
	s[highlight.Plain] = p.text
	s[highlight.Keyword] = style.Hex("#b99cf7")
	s[highlight.Type] = style.Hex("#7dcfe0")
	s[highlight.Function] = style.Hex("#8fb4ff")
	s[highlight.String] = style.Hex("#a9d48f")
	s[highlight.Number] = style.Hex("#f2a679")
	s[highlight.Comment] = style.Hex("#747481")
	s[highlight.Operator] = style.Hex("#a0a5b8")
	s[highlight.Punctuation] = style.Hex("#8a8e9e")
	s[highlight.Constant] = style.Hex("#f2a679")
	s[highlight.Builtin] = style.Hex("#e8c482")
	s[highlight.Tag] = style.Hex("#f590a8")
	s[highlight.Attribute] = style.Hex("#e8c482")
	s[highlight.Variable] = style.Hex("#e2e2ea")
	s[highlight.Heading] = style.Hex("#8fb4ff")
	s[highlight.Deleted] = style.Hex("#f0718b")
	s[highlight.Inserted] = style.Hex("#a9d48f")
	return p
}

func lightPalette() *palette {
	p := &palette{
		editor:         style.Hex("#fcfcfd"),
		chrome:         style.Hex("#f4f4f7"),
		panel:          style.Hex("#f8f8fa"),
		border:         style.Hex("#e4e4ea"),
		hover:          style.RGBA(0, 0, 0, 0.04),
		active:         style.RGBA(109, 91, 208, 0.12),
		text:           style.Hex("#2a2a33"),
		muted:          style.Hex("#6c6c79"),
		faint:          style.Hex("#8e8e9a"),
		accent:         style.Hex("#6d5bd0"),
		accentDim:      style.RGBA(109, 91, 208, 0.5),
		line:           style.RGBA(0, 0, 0, 0.03),
		selection:      style.RGBA(109, 91, 208, 0.20),
		gutter:         style.Hex("#93939f"),
		gutterNow:      style.Hex("#4a4a55"),
		status:         style.Hex("#f4f4f7"),
		statusFg:       style.Hex("#6c6c79"),
		modified:       style.Hex("#c4862a"),
		danger:         style.Hex("#d0365a"),
		match:          style.RGBA(230, 160, 40, 0.22),
		matchNow:       style.RGBA(230, 160, 40, 0.42),
		matchRing:      style.RGBA(196, 120, 20, 0.9),
		guide:          style.RGBA(0, 0, 0, 0.07),
		guideNow:       style.RGBA(0, 0, 0, 0.24),
		bracket:        style.RGBA(0, 0, 0, 0.28),
		word:           style.RGBA(0, 0, 0, 0.065),
		shadow:         style.RGBA(0, 0, 0, 0.12),
		added:          style.Hex("#3fa363"),
		changed:        style.Hex("#4a7fd4"),
		removed:        style.Hex("#d6456a"),
		fill:           style.Hex("#6d5bd0"),
		fillText:       style.Hex("#ffffff"),
		dangerFill:     style.Hex("#d0365a"),
		dangerText:     style.Hex("#ffffff"),
		surface:        style.Hex("#ffffff"),
		surfaceHover:   style.Hex("#f2f2f6"),
		surfacePressed: style.Hex("#eaeaf0"),
		scrollbar:      style.RGBA(0, 0, 0, 0.18),
		ansi: [16]style.Color{
			style.Hex("#2a2a33"), style.Hex("#c8264f"), style.Hex("#3d8a28"), style.Hex("#a86a0c"),
			style.Hex("#2a5bd7"), style.Hex("#7c3bd6"), style.Hex("#0b7c99"), style.Hex("#a3a3ae"),
			style.Hex("#6c6c79"), style.Hex("#e0405f"), style.Hex("#4fa63a"), style.Hex("#c4862a"),
			style.Hex("#4a78e8"), style.Hex("#9558e8"), style.Hex("#1a9cbd"), style.Hex("#d6d6de"),
		},
	}
	p.fillHover, p.fillPressed = p.fill.Mix(black, 0.1), p.fill.Mix(black, 0.22)
	s := &p.syntax
	s[highlight.Plain] = p.text
	s[highlight.Keyword] = style.Hex("#7c3bd6")
	s[highlight.Type] = style.Hex("#0b7c99")
	s[highlight.Function] = style.Hex("#2a5bd7")
	s[highlight.String] = style.Hex("#3d8a28")
	s[highlight.Number] = style.Hex("#c2571a")
	s[highlight.Comment] = style.Hex("#868692")
	s[highlight.Operator] = style.Hex("#555a6b")
	s[highlight.Punctuation] = style.Hex("#6c6f80")
	s[highlight.Constant] = style.Hex("#c2571a")
	s[highlight.Builtin] = style.Hex("#a86a0c")
	s[highlight.Tag] = style.Hex("#c8264f")
	s[highlight.Attribute] = style.Hex("#a86a0c")
	s[highlight.Variable] = style.Hex("#2a2a33")
	s[highlight.Heading] = style.Hex("#2a5bd7")
	s[highlight.Deleted] = style.Hex("#c8264f")
	s[highlight.Inserted] = style.Hex("#3d8a28")
	return p
}

// matrixPalette is The Matrix in its two worlds: the chrome in the
// gunmetal of the real one, and the code in the Matrix's greens, told
// apart by their hues. Comments are people's notes, so they take the
// real world's steel. Primary buttons take the red pill and what is
// chosen the blue; what loses something takes the Sentinels' orange, so
// that it is never taken for the red pill.
func matrixPalette() *palette {
	p := &palette{
		dark:      true,
		mono:      true,
		editor:    style.Hex("#050d08"),
		chrome:    style.Hex("#0e1317"),
		panel:     style.Hex("#0c1215"),
		border:    style.Hex("#1f2930"),
		hover:     style.RGBA(180, 205, 220, 0.06),
		active:    style.RGBA(61, 123, 255, 0.16),
		text:      style.Hex("#cdd7de"),
		muted:     style.Hex("#8a9ba7"),
		faint:     style.Hex("#66767f"),
		accent:    style.Hex("#22e06b"),
		accentDim: style.RGBA(34, 224, 107, 0.5),
		line:      style.RGBA(34, 224, 107, 0.05),
		selection: style.RGBA(34, 224, 107, 0.22),
		gutter:    style.Hex("#3f8a58"),
		gutterNow: style.Hex("#b0f7c5"),
		status:    style.Hex("#0b1013"),
		statusFg:  style.Hex("#8a9ba7"),
		modified:  style.Hex("#e7b85a"),
		danger:    style.Hex("#ff8a3d"),
		match:     style.RGBA(231, 184, 90, 0.22),
		matchNow:  style.RGBA(231, 184, 90, 0.40),
		matchRing: style.RGBA(231, 184, 90, 0.85),
		guide:     style.RGBA(34, 224, 107, 0.07),
		guideNow:  style.RGBA(34, 224, 107, 0.25),
		bracket:   style.RGBA(34, 224, 107, 0.35),
		word:      style.RGBA(34, 224, 107, 0.10),
		shadow:    style.RGBA(0, 0, 0, 0.6),
		added:     style.Hex("#22e06b"),
		changed:   style.Hex("#4c8dff"),
		removed:   style.Hex("#ff5b6b"),
		// The red pill, with white on it at 4.7:1.
		fill:     style.Hex("#d8323f"),
		fillText: style.Hex("#ffffff"),
		// Black on the Sentinels' orange.
		dangerFill:     style.Hex("#ff8a3d"),
		dangerText:     style.Hex("#000000"),
		surface:        style.Hex("#141b20"),
		surfaceHover:   style.Hex("#1a2329"),
		surfacePressed: style.Hex("#212b32"),
		scrollbar:      style.RGBA(180, 205, 220, 0.18),
		inverse:        style.Hex("#1f2930"),
		inverseText:    style.Hex("#e6edf1"),
		ansi: [16]style.Color{
			style.Hex("#1a2228"), style.Hex("#ff5b6b"), style.Hex("#22e06b"), style.Hex("#e7b85a"),
			style.Hex("#4c8dff"), style.Hex("#c78bff"), style.Hex("#4fe0c8"), style.Hex("#cdd7de"),
			style.Hex("#66767f"), style.Hex("#ff8590"), style.Hex("#6dff9a"), style.Hex("#f5d27f"),
			style.Hex("#7aa8ff"), style.Hex("#d9a8ff"), style.Hex("#7df0dc"), style.Hex("#f2f6f8"),
		},
	}
	p.fillHover, p.fillPressed = p.fill.Mix(white, 0.1), p.fill.Mix(black, 0.15)
	s := &p.syntax
	s[highlight.Plain] = style.Hex("#b4ecc4")
	s[highlight.Keyword] = style.Hex("#e9fff0")
	s[highlight.Type] = style.Hex("#4fe0c8")
	s[highlight.Function] = style.Hex("#5cff8a")
	s[highlight.String] = style.Hex("#d2ec6a")
	s[highlight.Number] = style.Hex("#f0cc6a")
	s[highlight.Comment] = p.muted
	s[highlight.Operator] = style.Hex("#62c482")
	s[highlight.Punctuation] = style.Hex("#56996a")
	s[highlight.Constant] = style.Hex("#f0cc6a")
	s[highlight.Builtin] = style.Hex("#8cc4ff")
	s[highlight.Tag] = style.Hex("#4fe0c8")
	s[highlight.Attribute] = style.Hex("#d2ec6a")
	s[highlight.Variable] = style.Hex("#b4ecc4")
	s[highlight.Heading] = style.Hex("#e9fff0")
	s[highlight.Deleted] = p.removed
	s[highlight.Inserted] = p.added
	return p
}

// claudeDarkPalette is Claude in a dark window, as Claude Code draws
// itself in a terminal: warm near-black, Claude's orange for the accent and periwinkle, the CLI's
// color for a suggestion, for what is chosen. Errors and what is removed
// take Claude Code's rose, apart from the orange, so that neither reads
// as a mark.
func claudeDarkPalette() *palette {
	p := &palette{
		dark:      true,
		mono:      true,
		editor:    style.Hex("#1a1917"),
		chrome:    style.Hex("#141312"),
		panel:     style.Hex("#171615"),
		border:    style.Hex("#34322f"),
		hover:     style.RGBA(255, 245, 230, 0.05),
		active:    style.RGBA(177, 185, 249, 0.14),
		text:      style.Hex("#ecebe6"),
		muted:     style.Hex("#9a9893"),
		faint:     style.Hex("#6b6964"),
		accent:    style.Hex("#d77757"),
		accentDim: style.RGBA(215, 119, 87, 0.55),
		line:      style.RGBA(255, 245, 230, 0.035),
		selection: style.RGBA(177, 185, 249, 0.24),
		gutter:    style.Hex("#5c5a55"),
		gutterNow: style.Hex("#d77757"),
		status:    style.Hex("#141312"),
		statusFg:  style.Hex("#9a9893"),
		modified:  style.Hex("#f2c14e"),
		danger:    style.Hex("#ff6b80"),
		match:     style.RGBA(242, 193, 78, 0.20),
		matchNow:  style.RGBA(242, 193, 78, 0.38),
		matchRing: style.RGBA(242, 193, 78, 0.85),
		guide:     style.RGBA(255, 245, 230, 0.065),
		guideNow:  style.RGBA(255, 245, 230, 0.22),
		bracket:   style.RGBA(255, 245, 230, 0.30),
		word:      style.RGBA(255, 245, 230, 0.075),
		shadow:    style.RGBA(0, 0, 0, 0.45),
		added:     style.Hex("#4eba65"),
		changed:   style.Hex("#b1b9f9"),
		removed:   style.Hex("#ff6b80"),
		// Dark labels on the orange and the rose, as the CLI inverts.
		fill:           style.Hex("#d77757"),
		fillText:       style.Hex("#141413"),
		dangerFill:     style.Hex("#ff6b80"),
		dangerText:     style.Hex("#141413"),
		surface:        style.Hex("#201f1d"),
		surfaceHover:   style.Hex("#272523"),
		surfacePressed: style.Hex("#2e2c29"),
		scrollbar:      style.RGBA(255, 245, 230, 0.16),
		inverse:        style.Hex("#2c2a27"),
		inverseText:    style.Hex("#f0eee6"),
		ansi: [16]style.Color{
			style.Hex("#34322f"), style.Hex("#ff6b80"), style.Hex("#4eba65"), style.Hex("#f2c14e"),
			style.Hex("#6a9fe0"), style.Hex("#fd5db1"), style.Hex("#5fb3a6"), style.Hex("#c9c8c3"),
			style.Hex("#62605b"), style.Hex("#ff8a9b"), style.Hex("#6fd685"), style.Hex("#ffd451"),
			style.Hex("#8db8f0"), style.Hex("#ff85c6"), style.Hex("#7fcfc2"), style.Hex("#ffffff"),
		},
	}
	p.fillHover, p.fillPressed = p.fill.Mix(white, 0.1), p.fill.Mix(black, 0.15)
	s := &p.syntax
	s[highlight.Plain] = p.text
	s[highlight.Keyword] = style.Hex("#b1b9f9")
	s[highlight.Type] = style.Hex("#5fb3a6")
	s[highlight.Function] = style.Hex("#f0a585")
	s[highlight.String] = style.Hex("#8fcf8f")
	s[highlight.Number] = style.Hex("#f2c55c")
	s[highlight.Comment] = style.Hex("#7a7873")
	s[highlight.Operator] = style.Hex("#9a9893")
	s[highlight.Punctuation] = style.Hex("#7f7d78")
	s[highlight.Constant] = style.Hex("#f2c55c")
	s[highlight.Builtin] = style.Hex("#af87ff")
	s[highlight.Tag] = style.Hex("#fd5db1")
	s[highlight.Attribute] = style.Hex("#f2c55c")
	s[highlight.Variable] = style.Hex("#ecebe6")
	s[highlight.Heading] = p.accent
	s[highlight.Deleted] = p.removed
	s[highlight.Inserted] = p.added
	return p
}

// claudeLightPalette is Claude in a light window, as Claude Code draws
// itself in a light terminal: off-white, Claude's orange for the accent,
// with near-black on it, and the CLI's blue-violet for what is chosen.
// Its whites are greys that read on the off-white, as text does.
func claudeLightPalette() *palette {
	p := &palette{
		mono:           true,
		editor:         style.Hex("#fdfcfa"),
		chrome:         style.Hex("#f5f4f1"),
		panel:          style.Hex("#f9f8f6"),
		border:         style.Hex("#dcdad4"),
		hover:          style.RGBA(26, 25, 24, 0.045),
		active:         style.RGBA(87, 105, 247, 0.11),
		text:           style.Hex("#1a1918"),
		muted:          style.Hex("#66645f"),
		faint:          style.Hex("#8a8882"),
		accent:         style.Hex("#c4613f"),
		accentDim:      style.RGBA(196, 97, 63, 0.5),
		line:           style.RGBA(26, 25, 24, 0.03),
		selection:      style.RGBA(87, 105, 247, 0.16),
		gutter:         style.Hex("#a9a7a1"),
		gutterNow:      style.Hex("#b65a3c"),
		status:         style.Hex("#f5f4f1"),
		statusFg:       style.Hex("#66645f"),
		modified:       style.Hex("#966c1e"),
		danger:         style.Hex("#ab2b3f"),
		match:          style.RGBA(212, 162, 64, 0.24),
		matchNow:       style.RGBA(212, 162, 64, 0.44),
		matchRing:      style.RGBA(150, 108, 30, 0.9),
		guide:          style.RGBA(26, 25, 24, 0.075),
		guideNow:       style.RGBA(26, 25, 24, 0.24),
		bracket:        style.RGBA(26, 25, 24, 0.28),
		word:           style.RGBA(26, 25, 24, 0.065),
		shadow:         style.RGBA(40, 30, 20, 0.14),
		added:          style.Hex("#2c7a39"),
		changed:        style.Hex("#5769f7"),
		removed:        style.Hex("#c8374f"),
		fill:           style.Hex("#d77757"),
		fillText:       style.Hex("#1a1918"),
		dangerFill:     style.Hex("#ab2b3f"),
		dangerText:     style.Hex("#ffffff"),
		surface:        style.Hex("#ffffff"),
		surfaceHover:   style.Hex("#f4f3ef"),
		surfacePressed: style.Hex("#ebe9e4"),
		scrollbar:      style.RGBA(26, 25, 24, 0.18),
		ansi: [16]style.Color{
			style.Hex("#1a1918"), style.Hex("#ab2b3f"), style.Hex("#2c7a39"), style.Hex("#966c1e"),
			style.Hex("#3a63c8"), style.Hex("#c8207c"), style.Hex("#0f6e6e"), style.Hex("#86847e"),
			style.Hex("#66645f"), style.Hex("#c8374f"), style.Hex("#3c9a4c"), style.Hex("#b08428"),
			style.Hex("#5769f7"), style.Hex("#e0409a"), style.Hex("#1f8a8a"), style.Hex("#4a4843"),
		},
	}
	p.fillHover, p.fillPressed = p.fill.Mix(black, 0.08), p.fill.Mix(black, 0.16)
	s := &p.syntax
	s[highlight.Plain] = p.text
	s[highlight.Keyword] = style.Hex("#4c5ee0")
	s[highlight.Type] = style.Hex("#0f6e6e")
	s[highlight.Function] = style.Hex("#b0532f")
	s[highlight.String] = style.Hex("#2c7a39")
	s[highlight.Number] = style.Hex("#966c1e")
	s[highlight.Comment] = style.Hex("#87857f")
	s[highlight.Operator] = style.Hex("#66645f")
	s[highlight.Punctuation] = style.Hex("#83817b")
	s[highlight.Constant] = style.Hex("#966c1e")
	s[highlight.Builtin] = style.Hex("#7a4fe0")
	s[highlight.Tag] = style.Hex("#c8207c")
	s[highlight.Attribute] = style.Hex("#966c1e")
	s[highlight.Variable] = style.Hex("#1a1918")
	s[highlight.Heading] = p.accent
	s[highlight.Deleted] = p.removed
	s[highlight.Inserted] = p.added
	return p
}

// qoderLightPalette is Qoder in a light window, its Forest Light: white,
// grey with a hint of green, and the forest green of its buttons for the
// accent. As in Qoder's workbench, the editors and the panel are a white
// card in a grained shell. Its code is in Qoder's chart series, the hues
// it tells data apart by in every theme.
func qoderLightPalette() *palette {
	p := &palette{
		editor:    style.Hex("#ffffff"),
		chrome:    style.Hex("#f2f4f2"),
		panel:     style.Hex("#ffffff"),
		strip:     style.Hex("#ffffff"),
		card:      10,
		grain:     0.2,
		sentence:  true,
		border:    style.Hex("#e3e6e3"),
		hover:     style.RGBA(0, 0, 0, 0.04),
		active:    style.RGBA(75, 111, 90, 0.12),
		text:      style.Hex("#141414"),
		muted:     style.Hex("#636261"),
		faint:     style.Hex("#838280"),
		accent:    style.Hex("#4b6f5a"),
		accentDim: style.RGBA(75, 111, 90, 0.5),
		line:      style.RGBA(0, 0, 0, 0.03),
		selection: style.RGBA(75, 111, 90, 0.22),
		gutter:    style.Hex("#949391"),
		gutterNow: style.Hex("#474645"),
		status:    style.Hex("#f2f4f2"),
		statusFg:  style.Hex("#636261"),
		// Forest's warning and error are too light for marks on white, so
		// they take its terminal's deeper yellow and red.
		modified:  style.Hex("#b77a0a"),
		danger:    style.Hex("#c9363e"),
		match:     style.RGBA(239, 176, 65, 0.24),
		matchNow:  style.RGBA(239, 176, 65, 0.44),
		matchRing: style.RGBA(183, 122, 10, 0.9),
		guide:     style.RGBA(0, 0, 0, 0.07),
		guideNow:  style.RGBA(0, 0, 0, 0.24),
		bracket:   style.RGBA(0, 0, 0, 0.28),
		word:      style.RGBA(0, 0, 0, 0.065),
		shadow:    style.RGBA(0, 0, 0, 0.12),
		added:     style.Hex("#579b6e"),
		changed:   style.Hex("#3b81e9"),
		removed:   style.Hex("#ea7485"),
		// Forest's primary button, as it is under the pointer and pressed.
		fill:           style.Hex("#4b6f5a"),
		fillHover:      style.Hex("#436651"),
		fillPressed:    style.Hex("#3a5747"),
		fillText:       style.Hex("#fdfdfd"),
		dangerFill:     style.Hex("#c9363e"),
		dangerText:     style.Hex("#ffffff"),
		surface:        style.Hex("#ffffff"),
		surfaceHover:   style.Hex("#f6f6f6"),
		surfacePressed: style.Hex("#efefef"),
		scrollbar:      style.RGBA(0, 0, 0, 0.18),
		// Forest's terminal, but for its whites, which would not show on
		// a light terminal.
		ansi: [16]style.Color{
			style.Hex("#24262b"), style.Hex("#c9363e"), style.Hex("#2e7d4f"), style.Hex("#8a5a00"),
			style.Hex("#0969a8"), style.Hex("#8e4e8b"), style.Hex("#0b7f78"), style.Hex("#a7ada8"),
			style.Hex("#727a74"), style.Hex("#e04b53"), style.Hex("#3f9a64"), style.Hex("#b77a0a"),
			style.Hex("#2b83c1"), style.Hex("#aa69a7"), style.Hex("#249d94"), style.Hex("#d5dbd8"),
		},
	}
	qoderSyntax(p, [5]string{"#477a61", "#427db5", "#9870b4", "#ba7b37", "#b7647b"})
	s := &p.syntax
	s[highlight.Comment] = style.Hex("#848c86")
	s[highlight.Operator] = style.Hex("#555b57")
	s[highlight.Punctuation] = style.Hex("#6c726d")
	s[highlight.Variable] = p.text
	s[highlight.Deleted] = style.Hex("#c9363e")
	s[highlight.Inserted] = style.Hex("#2e7d4f")
	return p
}

// qoderSyntax colors Qoder's code in its chart series, green, blue,
// violet, amber and rose: keywords, functions, types, strings and
// numbers, each as deep or as light as it must be to read at 4.5:1 on the
// editor.
func qoderSyntax(p *palette, chart [5]string) {
	var c [5]style.Color
	for i, hex := range chart {
		c[i] = legible(style.Hex(hex), p.dark, p.editor)
	}
	s := &p.syntax
	s[highlight.Plain] = p.text
	s[highlight.Keyword], s[highlight.Heading] = c[0], c[0]
	s[highlight.Function] = c[1]
	s[highlight.Type], s[highlight.Builtin], s[highlight.Attribute] = c[2], c[2], c[2]
	s[highlight.String] = c[3]
	s[highlight.Number], s[highlight.Constant], s[highlight.Tag] = c[4], c[4], c[4]
}

// qoderDarkPalette is Qoder in a dark window, its Forest Dark: greys
// with a little green, a deeper green for buttons, with dark labels, and
// a light one for links and marks, the card darker than its shell.
func qoderDarkPalette() *palette {
	p := &palette{
		dark:      true,
		editor:    style.Hex("#191b1a"),
		chrome:    style.Hex("#242624"),
		panel:     style.Hex("#191b1a"),
		strip:     style.Hex("#191b1a"),
		card:      10,
		grain:     0.5,
		sentence:  true,
		border:    style.Hex("#363c37"),
		hover:     style.RGBA(220, 240, 225, 0.05),
		active:    style.RGBA(77, 156, 97, 0.2),
		text:      style.Hex("#d9dcd9"),
		muted:     style.Hex("#949d96"),
		faint:     style.Hex("#6b736d"),
		accent:    style.Hex("#8ee5a1"),
		accentDim: style.RGBA(142, 229, 161, 0.5),
		line:      style.RGBA(220, 240, 225, 0.035),
		selection: style.RGBA(77, 156, 97, 0.32),
		gutter:    style.Hex("#646d66"),
		gutterNow: style.Hex("#b3bab4"),
		status:    style.Hex("#242624"),
		statusFg:  style.Hex("#949d96"),
		modified:  style.Hex("#faad14"),
		danger:    style.Hex("#ff6b70"),
		match:     style.RGBA(250, 173, 20, 0.20),
		matchNow:  style.RGBA(250, 173, 20, 0.38),
		matchRing: style.RGBA(250, 173, 20, 0.85),
		guide:     style.RGBA(220, 240, 225, 0.065),
		guideNow:  style.RGBA(220, 240, 225, 0.22),
		bracket:   style.RGBA(220, 240, 225, 0.30),
		word:      style.RGBA(220, 240, 225, 0.075),
		shadow:    style.RGBA(0, 0, 0, 0.35),
		added:     style.Hex("#73cd94"),
		changed:   style.Hex("#5a9fe0"),
		removed:   style.Hex("#e86a70"),
		// Forest Dark's primary button, as it is under the pointer and
		// pressed, with a near-black label, as Qoder's, at 5.9:1; and its
		// error, a button as bright, with the same.
		fill:           style.Hex("#4d9c61"),
		fillHover:      style.Hex("#62ad78"),
		fillPressed:    style.Hex("#428955"),
		fillText:       style.Hex("#080807"),
		dangerFill:     style.Hex("#ff4d4f"),
		dangerText:     style.Hex("#080807"),
		surface:        style.Hex("#222523"),
		surfaceHover:   style.Hex("#2d332e"),
		surfacePressed: style.Hex("#363d37"),
		scrollbar:      style.RGBA(220, 240, 225, 0.16),
		inverse:        style.Hex("#303632"),
		inverseText:    style.Hex("#eeeeeb"),
		// Forest's terminal, but for its black, which would not show on
		// a dark one.
		ansi: [16]style.Color{
			style.Hex("#2b302c"), style.Hex("#ff6b70"), style.Hex("#73cd94"), style.Hex("#ffd666"),
			style.Hex("#75beff"), style.Hex("#d59bd1"), style.Hex("#79e0d4"), style.Hex("#f4f5f3"),
			style.Hex("#8b918d"), style.Hex("#ff8a8e"), style.Hex("#9be6b3"), style.Hex("#ffe58f"),
			style.Hex("#a3d3ff"), style.Hex("#e6b9e2"), style.Hex("#a2ede5"), style.Hex("#ffffff"),
		},
	}
	// The chart series, lifted to read on the dark editor.
	qoderSyntax(p, [5]string{"#7cb196", "#7fb0e0", "#c4a3dc", "#dcaa72", "#e095aa"})
	s := &p.syntax
	s[highlight.Comment] = style.Hex("#758077")
	s[highlight.Operator] = style.Hex("#a3aba5")
	s[highlight.Punctuation] = style.Hex("#8a948c")
	s[highlight.Variable] = style.Hex("#e4e7e4")
	s[highlight.Deleted] = style.Hex("#ff6b70")
	s[highlight.Inserted] = style.Hex("#73cd94")
	return p
}

// grokBotLightPalette is Grok Bot in a light window, its app's Sand
// Light: white and near-white greys, ink in shades of #1c1c1c, near-black
// buttons, and its blue for the accent. The app has no colors of code, so
// they are drawn from its primitives, the deeper kind of each hue.
func grokBotLightPalette() *palette {
	p := &palette{
		editor:    style.Hex("#ffffff"),
		chrome:    style.Hex("#f5f5f5"),
		panel:     style.Hex("#fcfcfc"),
		border:    style.Hex("#e5e5e5"),
		hover:     style.RGBA(28, 28, 28, 0.06),
		active:    style.RGBA(28, 28, 28, 0.08),
		text:      style.Hex("#1c1c1c"),
		muted:     style.Hex("#656565"),
		faint:     style.Hex("#808080"),
		accent:    style.Hex("#1680f3"),
		accentDim: style.RGBA(22, 128, 243, 0.5),
		line:      style.RGBA(28, 28, 28, 0.03),
		selection: style.RGBA(30, 134, 252, 0.20),
		gutter:    style.Hex("#999999"),
		gutterNow: style.Hex("#3d3d3d"),
		status:    style.Hex("#f5f5f5"),
		statusFg:  style.Hex("#656565"),
		modified:  style.Hex("#da830e"),
		danger:    style.Hex("#e72e3b"),
		match:     style.RGBA(245, 147, 18, 0.24),
		matchNow:  style.RGBA(245, 147, 18, 0.44),
		matchRing: style.RGBA(194, 115, 11, 0.9),
		guide:     style.RGBA(28, 28, 28, 0.07),
		guideNow:  style.RGBA(28, 28, 28, 0.24),
		bracket:   style.RGBA(28, 28, 28, 0.28),
		word:      style.RGBA(28, 28, 28, 0.065),
		shadow:    style.RGBA(28, 28, 28, 0.12),
		added:     style.Hex("#10ab61"),
		changed:   style.Hex("#1680f3"),
		removed:   style.Hex("#e72e3b"),
		// The app's primary button, near-black under white, as it is under
		// the pointer and pressed.
		fill:        style.Hex("#1c1c1c"),
		fillHover:   style.Hex("#363636"),
		fillPressed: style.Hex("#525252"),
		fillText:    style.Hex("#ffffff"),
		// White on the app's red reads at 4.2:1, so buttons take its
		// pressed red, at 5.5:1.
		dangerFill:     style.Hex("#c82532"),
		dangerText:     style.Hex("#ffffff"),
		surface:        style.Hex("#ffffff"),
		surfaceHover:   style.Hex("#f1f1f1"),
		surfacePressed: style.Hex("#e8e8e8"),
		scrollbar:      style.RGBA(28, 28, 28, 0.18),
		ansi: [16]style.Color{
			style.Hex("#1c1c1c"), style.Hex("#cd2834"), style.Hex("#00854a"), style.Hex("#aa6300"),
			style.Hex("#0b6dd3"), style.Hex("#c62378"), style.Hex("#008273"), style.Hex("#a3a3a3"),
			style.Hex("#656565"), style.Hex("#e72e3b"), style.Hex("#10ab61"), style.Hex("#da830e"),
			style.Hex("#1680f3"), style.Hex("#e52f8b"), style.Hex("#10a693"), style.Hex("#d4d4d4"),
		},
	}
	s := &p.syntax
	s[highlight.Plain] = p.text
	s[highlight.Keyword] = style.Hex("#7547d0")
	s[highlight.Type] = style.Hex("#008273")
	s[highlight.Function] = style.Hex("#0b6dd3")
	s[highlight.String] = style.Hex("#00854a")
	s[highlight.Number] = style.Hex("#c14c00")
	s[highlight.Comment] = style.Hex("#878787")
	s[highlight.Operator] = style.Hex("#525252")
	s[highlight.Punctuation] = style.Hex("#6b6b6b")
	s[highlight.Constant] = style.Hex("#c14c00")
	s[highlight.Builtin] = style.Hex("#aa6300")
	s[highlight.Tag] = style.Hex("#cd2834")
	s[highlight.Attribute] = style.Hex("#aa6300")
	s[highlight.Variable] = p.text
	s[highlight.Heading] = style.Hex("#0b6dd3")
	s[highlight.Deleted] = style.Hex("#cd2834")
	s[highlight.Inserted] = style.Hex("#00854a")
	return p
}

// grokBotDarkPalette is Grok Bot in a dark window, its app's Sand Dark:
// near-black greys, light ink, near-white buttons with dark labels, as
// x.ai's, and a lighter blue for the accent. The code and the terminal
// take the warm colors of the terminal on x.ai's page.
func grokBotDarkPalette() *palette {
	p := &palette{
		dark:      true,
		editor:    style.Hex("#161616"),
		chrome:    style.Hex("#0e0e0e"),
		panel:     style.Hex("#121212"),
		border:    style.Hex("#262626"),
		hover:     style.RGBA(255, 255, 255, 0.06),
		active:    style.RGBA(255, 255, 255, 0.09),
		text:      style.Hex("#ededed"),
		muted:     style.Hex("#a9a9a9"),
		faint:     style.Hex("#737373"),
		accent:    style.Hex("#4d9bff"),
		accentDim: style.RGBA(77, 155, 255, 0.55),
		line:      style.RGBA(255, 255, 255, 0.035),
		selection: style.RGBA(24, 132, 252, 0.30),
		gutter:    style.Hex("#5c5c5c"),
		gutterNow: style.Hex("#c1c1c1"),
		status:    style.Hex("#0e0e0e"),
		statusFg:  style.Hex("#a9a9a9"),
		modified:  style.Hex("#e28600"),
		danger:    style.Hex("#ff6463"),
		match:     style.RGBA(251, 149, 0, 0.20),
		matchNow:  style.RGBA(251, 149, 0, 0.38),
		matchRing: style.RGBA(251, 149, 0, 0.85),
		guide:     style.RGBA(255, 255, 255, 0.065),
		guideNow:  style.RGBA(255, 255, 255, 0.22),
		bracket:   style.RGBA(255, 255, 255, 0.30),
		word:      style.RGBA(255, 255, 255, 0.075),
		shadow:    style.RGBA(0, 0, 0, 0.45),
		added:     style.Hex("#00ba69"),
		changed:   style.Hex("#4d9bff"),
		removed:   style.Hex("#ff6463"),
		// The app's primary button, near-white under a near-black label,
		// as x.ai's Download is; and its error, a button as bright, with
		// the same.
		fill:           style.Hex("#f5f5f5"),
		fillHover:      style.Hex("#dbdbdb"),
		fillPressed:    style.Hex("#c1c1c1"),
		fillText:       style.Hex("#161616"),
		dangerFill:     style.Hex("#ff6463"),
		dangerText:     style.Hex("#161616"),
		surface:        style.Hex("#1f1f1f"),
		surfaceHover:   style.Hex("#262626"),
		surfacePressed: style.Hex("#2e2e2e"),
		scrollbar:      style.RGBA(255, 255, 255, 0.16),
		inverse:        style.Hex("#262626"),
		inverseText:    style.Hex("#f5f5f5"),
		ansi: [16]style.Color{
			style.Hex("#2a2825"), style.Hex("#d7766c"), style.Hex("#91c17a"), style.Hex("#cfb47c"),
			style.Hex("#93adff"), style.Hex("#bc97ff"), style.Hex("#29c6be"), style.Hex("#d7d1c9"),
			style.Hex("#8d867e"), style.Hex("#ff908b"), style.Hex("#a4cb92"), style.Hex("#e3cb98"),
			style.Hex("#aec2ff"), style.Hex("#cdb5ff"), style.Hex("#59d6cf"), style.Hex("#f2ede5"),
		},
	}
	s := &p.syntax
	s[highlight.Plain] = style.Hex("#d7d1c9")
	s[highlight.Keyword] = style.Hex("#bc97ff")
	s[highlight.Type] = style.Hex("#29c6be")
	s[highlight.Function] = style.Hex("#93adff")
	s[highlight.String] = style.Hex("#91c17a")
	s[highlight.Number] = style.Hex("#d59556")
	// x.ai's terminal's comments are too dim to read on the editor, so
	// they take its dim text.
	s[highlight.Comment] = style.Hex("#8d867e")
	s[highlight.Operator] = style.Hex("#b3ada5")
	s[highlight.Punctuation] = style.Hex("#9a948c")
	s[highlight.Constant] = style.Hex("#d59556")
	s[highlight.Builtin] = style.Hex("#cfb47c")
	s[highlight.Tag] = style.Hex("#d7766c")
	s[highlight.Attribute] = style.Hex("#cfb47c")
	s[highlight.Variable] = style.Hex("#e6e0d8")
	s[highlight.Heading] = style.Hex("#93adff")
	s[highlight.Deleted] = style.Hex("#f7768e")
	s[highlight.Inserted] = style.Hex("#9ece6a")
	return p
}

// cursorLightPalette is Cursor in a light window, its Cursor Light: near
// white and light greys, ink in shades of #141414, and its blue for the
// accent and the buttons. Its code takes Cursor Light's own colors.
func cursorLightPalette() *palette {
	p := &palette{
		editor: style.Hex("#fcfcfc"),
		chrome: style.Hex("#f3f3f3"),
		panel:  style.Hex("#f3f3f3"),
		border: style.Hex("#e2e2e2"),
		hover:  style.RGBA(20, 20, 20, 0.078),
		// Cursor Light's chosen row is as faint as its hover, so it takes
		// its focused row's, to tell them apart.
		active: style.RGBA(20, 20, 20, 0.141),
		text:   style.Hex("#141414"),
		muted:  style.Hex("#6d6d6d"),
		// Cursor Light's faintest ink is too faint for text, so it is a
		// little darker.
		faint:     style.Hex("#848484"),
		accent:    style.Hex("#2778c1"),
		accentDim: style.RGBA(39, 120, 193, 0.5),
		line:      style.RGBA(20, 20, 20, 0.078),
		// Cursor Light's selection is as faint as its caret's line, so it
		// is a little deeper, to show over it.
		selection: style.RGBA(20, 20, 20, 0.12),
		gutter:    style.Hex("#a8a8a8"),
		gutterNow: style.Hex("#505050"),
		status:    style.Hex("#f3f3f3"),
		statusFg:  style.Hex("#6d6d6d"),
		modified:  style.Hex("#a46700"),
		danger:    style.Hex("#be1744"),
		match:     style.RGBA(59, 126, 132, 0.141),
		matchNow:  style.RGBA(59, 126, 132, 0.239),
		matchRing: style.RGBA(59, 126, 132, 0.9),
		guide:     style.RGBA(20, 20, 20, 0.08),
		guideNow:  style.RGBA(20, 20, 20, 0.2),
		bracket:   style.RGBA(20, 20, 20, 0.28),
		word:      style.RGBA(20, 20, 20, 0.141),
		shadow:    style.RGBA(20, 20, 20, 0.14),
		added:     style.Hex("#007041"),
		changed:   style.Hex("#a46700"),
		removed:   style.Hex("#be1744"),
		// Cursor Light's button, as it is under the pointer.
		fill:           style.Hex("#2778c1"),
		fillHover:      style.Hex("#246aab"),
		fillText:       style.Hex("#fcfcfc"),
		dangerFill:     style.Hex("#be1744"),
		dangerText:     style.Hex("#ffffff"),
		surface:        style.Hex("#fcfcfc"),
		surfaceHover:   style.Hex("#ededed"),
		surfacePressed: style.Hex("#e3e3e3"),
		scrollbar:      style.RGBA(20, 20, 20, 0.16),
		// Cursor Light's terminal, but for its whites, which would not
		// show on a light terminal.
		ansi: [16]style.Color{
			style.Hex("#141414"), style.Hex("#be1744"), style.Hex("#007041"), style.Hex("#8b5700"),
			style.Hex("#0064b0"), style.Hex("#92156a"), style.Hex("#176c74"), style.Hex("#a8a8a8"),
			style.Hex("#505050"), style.Hex("#ce405b"), style.Hex("#00854c"), style.Hex("#a46700"),
			style.Hex("#2778c1"), style.Hex("#b54e90"), style.Hex("#3b7e84"), style.Hex("#d4d4d4"),
		},
	}
	p.fillPressed = p.fill.Mix(black, 0.22)
	s := &p.syntax
	s[highlight.Plain] = p.text
	s[highlight.Keyword] = style.Hex("#a30034")
	s[highlight.Type] = style.Hex("#005293")
	s[highlight.Function] = style.Hex("#cd4500")
	s[highlight.String] = style.Hex("#7565cc")
	s[highlight.Number] = style.Hex("#92156a")
	s[highlight.Comment] = style.Hex("#717171")
	s[highlight.Operator] = p.text
	s[highlight.Punctuation] = style.Hex("#505050")
	s[highlight.Constant] = style.Hex("#005293")
	s[highlight.Builtin] = style.Hex("#3b7e84")
	s[highlight.Tag] = style.Hex("#007041")
	s[highlight.Attribute] = style.Hex("#481b9c")
	s[highlight.Variable] = p.text
	s[highlight.Heading] = style.Hex("#005293")
	s[highlight.Deleted] = style.Hex("#a30034")
	s[highlight.Inserted] = style.Hex("#007041")
	return p
}

// cursorDarkPalette is Cursor in a dark window, its Cursor Dark: near
// black greys, light ink faded for what is less, and its Nord blue for
// the accent, with dark labels on its buttons. Its code takes Cursor
// Dark's own colors.
func cursorDarkPalette() *palette {
	p := &palette{
		dark:      true,
		editor:    style.Hex("#181818"),
		chrome:    style.Hex("#141414"),
		panel:     style.Hex("#141414"),
		border:    style.Hex("#242424"),
		hover:     style.RGBA(240, 240, 240, 0.067),
		active:    style.RGBA(240, 240, 240, 0.118),
		text:      style.Hex("#f0f0f0"),
		muted:     style.Hex("#989898"),
		faint:     style.Hex("#636363"),
		accent:    style.Hex("#81a1c1"),
		accentDim: style.RGBA(129, 161, 193, 0.55),
		line:      style.RGBA(240, 240, 240, 0.065),
		selection: style.RGBA(64, 64, 64, 0.6),
		gutter:    style.Hex("#666666"),
		gutterNow: style.Hex("#f0f0f0"),
		status:    style.Hex("#141414"),
		statusFg:  style.Hex("#989898"),
		modified:  style.Hex("#f1b467"),
		danger:    style.Hex("#e34671"),
		match:     style.RGBA(136, 192, 208, 0.27),
		matchNow:  style.RGBA(136, 192, 208, 0.40),
		matchRing: style.RGBA(136, 192, 208, 0.85),
		guide:     style.RGBA(240, 240, 240, 0.075),
		guideNow:  style.RGBA(240, 240, 240, 0.19),
		bracket:   style.RGBA(240, 240, 240, 0.30),
		word:      style.RGBA(240, 240, 240, 0.118),
		shadow:    style.RGBA(0, 0, 0, 0.4),
		added:     style.Hex("#3fa266"),
		changed:   style.Hex("#d2943e"),
		removed:   style.Hex("#e34671"),
		// Cursor Dark's button, as it is under the pointer, with its dark
		// label; and its red, a button as bright, with the same.
		fill:           style.Hex("#81a1c1"),
		fillHover:      style.Hex("#87a6c4"),
		fillText:       style.Hex("#191c22"),
		dangerFill:     style.Hex("#fc6b83"),
		dangerText:     style.Hex("#191c22"),
		surface:        style.Hex("#1d1d1d"),
		surfaceHover:   style.Hex("#242424"),
		surfacePressed: style.Hex("#2c2c2c"),
		scrollbar:      style.RGBA(240, 240, 240, 0.14),
		inverse:        style.Hex("#2a2a2a"),
		inverseText:    style.Hex("#f0f0f0"),
		ansi: [16]style.Color{
			style.Hex("#242424"), style.Hex("#fc6b83"), style.Hex("#3fa266"), style.Hex("#d2943e"),
			style.Hex("#81a1c1"), style.Hex("#b48ead"), style.Hex("#88c0d0"), style.Hex("#f0f0f0"),
			style.Hex("#9a9a9a"), style.Hex("#fc6b83"), style.Hex("#70b489"), style.Hex("#f1b467"),
			style.Hex("#87a6c4"), style.Hex("#b48ead"), style.Hex("#88c0d0"), style.Hex("#ffffff"),
		},
	}
	p.fillPressed = p.fill.Mix(black, 0.15)
	s := &p.syntax
	s[highlight.Plain] = style.Hex("#d6d6dd")
	s[highlight.Keyword] = style.Hex("#82d2ce")
	s[highlight.Type] = style.Hex("#87c3ff")
	s[highlight.Function] = style.Hex("#efb080")
	s[highlight.String] = style.Hex("#e394dc")
	s[highlight.Number] = style.Hex("#ebc88d")
	s[highlight.Comment] = style.Hex("#9a9a9a")
	s[highlight.Operator] = style.Hex("#d6d6dd")
	s[highlight.Punctuation] = style.Hex("#a4a4a4")
	s[highlight.Constant] = style.Hex("#82d2ce")
	s[highlight.Builtin] = style.Hex("#82d2ce")
	s[highlight.Tag] = style.Hex("#87c3ff")
	s[highlight.Attribute] = style.Hex("#aaa0fa")
	s[highlight.Variable] = style.Hex("#d6d6dd")
	s[highlight.Heading] = style.Hex("#aaa0fa")
	s[highlight.Deleted] = style.Hex("#fc6b83")
	s[highlight.Inserted] = style.Hex("#70b489")
	return p
}

// purpleGoldPalette is Purple Gold, always dark: Porphyry, the emperor's
// purple set in gold mosaic. Tyrian chrome around a deep purple editor, a
// Tyrian status bar lettered in gold, and gold leaf for the accent and the
// buttons, with deep purple labels on them. Gold hairlines run under the
// title bar and over the status bar, and along the tab shown to a gem.
// Its code is in amethyst, gold, rose quartz and jade.
func purpleGoldPalette() *palette {
	p := &palette{
		dark:   true,
		editor: style.Hex("#1b0f26"),
		chrome: style.Hex("#12091a"),
		panel:  style.Hex("#150b1f"),
		border: style.Hex("#33204a"),
		hover:  style.RGBA(227, 184, 74, 0.07),
		// A tint, not a color: the mark of a chosen row is drawn over it.
		active:    style.RGBA(227, 184, 74, 0.15),
		text:      style.Hex("#f1e7d0"),
		muted:     style.Hex("#b6a5c4"),
		faint:     style.Hex("#7d6a93"),
		accent:    style.Hex("#e3b84a"),
		accentDim: style.RGBA(227, 184, 74, 0.5),
		line:      style.RGBA(227, 184, 74, 0.05),
		selection: style.RGBA(156, 72, 214, 0.42),
		gutter:    style.Hex("#5f4c78"),
		gutterNow: style.Hex("#f0cc6a"),
		status:    style.Hex("#3e1058"),
		statusFg:  style.Hex("#f3d47c"),
		modified:  style.Hex("#f0c46a"),
		danger:    style.Hex("#f07a86"),
		match:     style.RGBA(227, 184, 74, 0.24),
		matchNow:  style.RGBA(227, 184, 74, 0.4),
		matchRing: style.RGBA(227, 184, 74, 0.85),
		guide:     style.RGBA(227, 184, 74, 0.08),
		guideNow:  style.RGBA(227, 184, 74, 0.24),
		bracket:   style.RGBA(227, 184, 74, 0.32),
		word:      style.RGBA(227, 184, 74, 0.1),
		shadow:    style.RGBA(0, 0, 0, 0.55),
		added:     style.Hex("#79c79a"),
		changed:   style.Hex("#f0c46a"),
		removed:   style.Hex("#f07a86"),
		// Deep purple on the gold leaf, as the status bar is gold on purple.
		fill:           style.Hex("#e3b84a"),
		fillText:       style.Hex("#2a0a38"),
		dangerFill:     style.Hex("#f07a86"),
		dangerText:     style.Hex("#2a0a38"),
		surface:        style.Hex("#221432"),
		surfaceHover:   style.Hex("#2a1a3d"),
		surfacePressed: style.Hex("#332148"),
		scrollbar:      style.RGBA(227, 184, 74, 0.16),
		inverse:        style.Hex("#4b1468"),
		inverseText:    style.Hex("#f8ecc8"),
		rule:           style.Hex("#8a6a2a"),
		gilt:           style.Hex("#fbe9a6"),
		ansi: [16]style.Color{
			style.Hex("#2c1d3e"), style.Hex("#f07a86"), style.Hex("#8fd3a3"), style.Hex("#f0c46a"),
			style.Hex("#93acf0"), style.Hex("#cf9bf2"), style.Hex("#86cfc6"), style.Hex("#e6dccb"),
			style.Hex("#6a5880"), style.Hex("#ff98a2"), style.Hex("#ade3bd"), style.Hex("#f8d88e"),
			style.Hex("#b3c6f8"), style.Hex("#e2bbf8"), style.Hex("#a6e2da"), style.Hex("#fff8e8"),
		},
	}
	p.fillHover, p.fillPressed = p.fill.Mix(white, 0.12), p.fill.Mix(black, 0.15)
	s := &p.syntax
	s[highlight.Plain] = style.Hex("#e6dccb")
	s[highlight.Keyword] = style.Hex("#d29bf5")
	s[highlight.Type] = style.Hex("#f0c75e")
	s[highlight.Function] = style.Hex("#f6dcae")
	s[highlight.String] = style.Hex("#eaa6c0")
	s[highlight.Number] = p.accent
	s[highlight.Comment] = style.Hex("#857199")
	s[highlight.Operator] = style.Hex("#c2b0d2")
	s[highlight.Punctuation] = style.Hex("#9a82ab")
	s[highlight.Constant] = p.accent
	s[highlight.Builtin] = style.Hex("#8fd6c6")
	s[highlight.Tag] = style.Hex("#d29bf5")
	s[highlight.Attribute] = style.Hex("#f0c75e")
	s[highlight.Variable] = style.Hex("#e6dccb")
	s[highlight.Heading] = p.accent
	s[highlight.Deleted] = p.removed
	s[highlight.Inserted] = p.added
	return p
}

// pumpkinPalette is Jack-o'-Lantern, always dark: candlelight through a
// carved pumpkin. Soot-black chrome around a warm editor, pumpkin orange
// for the accent and the buttons, with near-black labels on them, and a
// status bar that glows as the lantern's face does. Its code is lit in
// candle yellow, ember and vine green, with witch-purple keywords.
func pumpkinPalette() *palette {
	p := &palette{
		dark:      true,
		editor:    style.Hex("#1a1512"),
		chrome:    style.Hex("#130f0d"),
		panel:     style.Hex("#16120f"),
		border:    style.Hex("#2c231d"),
		hover:     style.RGBA(255, 230, 200, 0.05),
		active:    style.RGBA(255, 138, 31, 0.15),
		text:      style.Hex("#efe2cf"),
		muted:     style.Hex("#a8927c"),
		faint:     style.Hex("#73624f"),
		accent:    style.Hex("#ff8a1f"),
		accentDim: style.RGBA(255, 138, 31, 0.5),
		line:      style.RGBA(255, 200, 140, 0.045),
		selection: style.RGBA(255, 138, 31, 0.28),
		gutter:    style.Hex("#6b5a4c"),
		gutterNow: style.Hex("#ffb066"),
		status:    style.Hex("#a04606"),
		statusFg:  style.Hex("#fff1e0"),
		modified:  style.Hex("#ffc247"),
		danger:    style.Hex("#ff5a4a"),
		match:     style.RGBA(255, 194, 71, 0.22),
		matchNow:  style.RGBA(255, 194, 71, 0.40),
		matchRing: style.RGBA(255, 194, 71, 0.85),
		guide:     style.RGBA(255, 230, 200, 0.07),
		guideNow:  style.RGBA(255, 180, 100, 0.28),
		bracket:   style.RGBA(255, 230, 200, 0.32),
		word:      style.RGBA(255, 230, 200, 0.08),
		shadow:    style.RGBA(0, 0, 0, 0.45),
		added:     style.Hex("#8fbf4a"),
		changed:   style.Hex("#ffc247"),
		removed:   style.Hex("#ff5a4a"),
		// Near-black on the pumpkin, as the lantern's carving is dark on
		// its glow.
		fill:           style.Hex("#ff8a1f"),
		fillText:       style.Hex("#1a0d03"),
		dangerFill:     style.Hex("#c8321f"),
		dangerText:     style.Hex("#ffffff"),
		surface:        style.Hex("#221b17"),
		surfaceHover:   style.Hex("#2a221d"),
		surfacePressed: style.Hex("#332923"),
		scrollbar:      style.RGBA(255, 230, 200, 0.16),
		inverse:        style.Hex("#2c211a"),
		inverseText:    style.Hex("#fbeedc"),
		ansi: [16]style.Color{
			style.Hex("#2c231d"), style.Hex("#ff5a4a"), style.Hex("#a8cf6a"), style.Hex("#ffc247"),
			style.Hex("#8aa8e8"), style.Hex("#b88cf0"), style.Hex("#7cc8b8"), style.Hex("#efe2cf"),
			style.Hex("#6f5f51"), style.Hex("#ff7a6a"), style.Hex("#c0e08a"), style.Hex("#ffd77a"),
			style.Hex("#a8c0f5"), style.Hex("#cfaaf8"), style.Hex("#9ee0d0"), style.Hex("#fff8ee"),
		},
	}
	p.fillHover, p.fillPressed = p.fill.Mix(white, 0.12), p.fill.Mix(black, 0.15)
	s := &p.syntax
	s[highlight.Plain] = p.text
	s[highlight.Keyword] = style.Hex("#b88cf0")
	s[highlight.Type] = style.Hex("#ffc247")
	s[highlight.Function] = style.Hex("#ff9e4a")
	s[highlight.String] = style.Hex("#a8cf6a")
	s[highlight.Number] = style.Hex("#ff7a59")
	s[highlight.Comment] = style.Hex("#7d6c5d")
	s[highlight.Operator] = style.Hex("#c9a98a")
	s[highlight.Punctuation] = style.Hex("#9a8470")
	s[highlight.Constant] = style.Hex("#ff7a59")
	s[highlight.Builtin] = style.Hex("#e8b45a")
	s[highlight.Tag] = style.Hex("#ff8a1f")
	s[highlight.Attribute] = style.Hex("#ffc247")
	s[highlight.Variable] = style.Hex("#f2e6d6")
	s[highlight.Heading] = style.Hex("#ff8a1f")
	s[highlight.Deleted] = p.removed
	s[highlight.Inserted] = style.Hex("#a8cf6a")
	return p
}

// witchsBrewPalette is Witch's Brew, always dark: a potion bubbling in a
// plum-dark hut. Plum chrome, a witch-purple status bar, and slime green
// for the accent and the buttons, with plum labels on them. Its code is in
// violets, slime greens, potion teals and lilacs, and its selection is
// purple, so that the green stays the accent's.
func witchsBrewPalette() *palette {
	p := &palette{
		dark:      true,
		editor:    style.Hex("#15111c"),
		chrome:    style.Hex("#0f0b15"),
		panel:     style.Hex("#120e19"),
		border:    style.Hex("#2a2238"),
		hover:     style.RGBA(200, 170, 255, 0.05),
		active:    style.RGBA(142, 240, 79, 0.13),
		text:      style.Hex("#e4dcef"),
		muted:     style.Hex("#9d90b3"),
		faint:     style.Hex("#6c6082"),
		accent:    style.Hex("#8ef04f"),
		accentDim: style.RGBA(142, 240, 79, 0.5),
		line:      style.RGBA(200, 170, 255, 0.045),
		selection: style.RGBA(150, 90, 220, 0.42),
		gutter:    style.Hex("#5c5070"),
		gutterNow: style.Hex("#8ef04f"),
		status:    style.Hex("#3a1d63"),
		statusFg:  style.Hex("#c8ff9a"),
		modified:  style.Hex("#f0c860"),
		danger:    style.Hex("#ff5c8a"),
		match:     style.RGBA(240, 200, 96, 0.22),
		matchNow:  style.RGBA(240, 200, 96, 0.40),
		matchRing: style.RGBA(240, 200, 96, 0.85),
		guide:     style.RGBA(200, 170, 255, 0.07),
		guideNow:  style.RGBA(142, 240, 79, 0.28),
		bracket:   style.RGBA(200, 170, 255, 0.35),
		word:      style.RGBA(200, 170, 255, 0.1),
		shadow:    style.RGBA(0, 0, 0, 0.5),
		// A greener teal than the accent, so that what is added does
		// not read as what is chosen.
		added:          style.Hex("#5fd08a"),
		changed:        style.Hex("#b07ef5"),
		removed:        style.Hex("#ff5c8a"),
		fill:           style.Hex("#8ef04f"),
		fillText:       style.Hex("#0f0b15"),
		dangerFill:     style.Hex("#ff5c8a"),
		dangerText:     style.Hex("#0f0b15"),
		surface:        style.Hex("#1d1726"),
		surfaceHover:   style.Hex("#251e30"),
		surfacePressed: style.Hex("#2d253a"),
		scrollbar:      style.RGBA(200, 170, 255, 0.16),
		inverse:        style.Hex("#3a1d63"),
		inverseText:    style.Hex("#eadcff"),
		ansi: [16]style.Color{
			style.Hex("#2a2238"), style.Hex("#ff5c8a"), style.Hex("#8ef04f"), style.Hex("#f0c860"),
			style.Hex("#8aa0ff"), style.Hex("#c18cff"), style.Hex("#6ef0c8"), style.Hex("#e4dcef"),
			style.Hex("#675b7c"), style.Hex("#ff85a8"), style.Hex("#b4ff85"), style.Hex("#ffdc8a"),
			style.Hex("#aab8ff"), style.Hex("#d8b0ff"), style.Hex("#9ef8dc"), style.Hex("#ffffff"),
		},
	}
	p.fillHover, p.fillPressed = p.fill.Mix(white, 0.15), p.fill.Mix(black, 0.15)
	s := &p.syntax
	s[highlight.Plain] = p.text
	s[highlight.Keyword] = style.Hex("#c18cff")
	s[highlight.Type] = style.Hex("#6ef0c8")
	s[highlight.Function] = style.Hex("#a8ff6a")
	s[highlight.String] = style.Hex("#f0a6d8")
	s[highlight.Number] = style.Hex("#f0c860")
	s[highlight.Comment] = style.Hex("#716588")
	s[highlight.Operator] = style.Hex("#b3a6c8")
	s[highlight.Punctuation] = style.Hex("#8b7fa0")
	s[highlight.Constant] = style.Hex("#f0c860")
	s[highlight.Builtin] = style.Hex("#6ef0c8")
	s[highlight.Tag] = style.Hex("#c18cff")
	s[highlight.Attribute] = style.Hex("#a8ff6a")
	s[highlight.Variable] = style.Hex("#e8e0f2")
	s[highlight.Heading] = style.Hex("#8ef04f")
	s[highlight.Deleted] = p.removed
	s[highlight.Inserted] = p.added
	return p
}

// bloodMoonPalette is Blood Moon, always dark: a vampire's study under a
// red moon. Near-black with a red undertone, crimson for the accent and
// the buttons, with white on them, and a dark-blood status bar. Danger is
// a lighter scarlet with dark labels, so that Discard never looks like the
// crimson of a button that keeps. Its code bleeds red in its keywords, with
// old-gold strings and moonlight blue.
func bloodMoonPalette() *palette {
	p := &palette{
		dark:      true,
		editor:    style.Hex("#140e10"),
		chrome:    style.Hex("#0d090a"),
		panel:     style.Hex("#110c0d"),
		border:    style.Hex("#2e1a1e"),
		hover:     style.RGBA(255, 200, 210, 0.045),
		active:    style.RGBA(240, 67, 90, 0.15),
		text:      style.Hex("#ecdfe0"),
		muted:     style.Hex("#a68d91"),
		faint:     style.Hex("#75595e"),
		accent:    style.Hex("#f0435a"),
		accentDim: style.RGBA(240, 67, 90, 0.5),
		line:      style.RGBA(255, 200, 210, 0.04),
		selection: style.RGBA(196, 30, 58, 0.38),
		gutter:    style.Hex("#6e5559"),
		gutterNow: style.Hex("#ff8a9a"),
		status:    style.Hex("#5c0f1d"),
		statusFg:  style.Hex("#ffd0d6"),
		modified:  style.Hex("#e8b04a"),
		danger:    style.Hex("#ff7a5c"),
		match:     style.RGBA(232, 176, 74, 0.22),
		matchNow:  style.RGBA(232, 176, 74, 0.40),
		matchRing: style.RGBA(232, 176, 74, 0.85),
		guide:     style.RGBA(255, 200, 210, 0.065),
		guideNow:  style.RGBA(240, 67, 90, 0.32),
		bracket:   style.RGBA(255, 200, 210, 0.32),
		word:      style.RGBA(255, 200, 210, 0.08),
		shadow:    style.RGBA(0, 0, 0, 0.5),
		added:     style.Hex("#7fb88a"),
		changed:   style.Hex("#9aa8e8"),
		removed:   style.Hex("#ff5470"),
		// White on the crimson of the accent reads at 3.7:1, so buttons
		// take a deeper one, with white on it at 5.4:1.
		fill:           style.Hex("#c41e3a"),
		fillText:       style.Hex("#fff4f4"),
		dangerFill:     style.Hex("#ff7a5c"),
		dangerText:     style.Hex("#1a0507"),
		surface:        style.Hex("#1c1315"),
		surfaceHover:   style.Hex("#24191c"),
		surfacePressed: style.Hex("#2d1f23"),
		scrollbar:      style.RGBA(255, 200, 210, 0.16),
		inverse:        style.Hex("#5c0f1d"),
		inverseText:    style.Hex("#ffe6ea"),
		ansi: [16]style.Color{
			style.Hex("#2e1a1e"), style.Hex("#ff5470"), style.Hex("#8fc49a"), style.Hex("#e8b04a"),
			style.Hex("#9aa8e8"), style.Hex("#c4a0f0"), style.Hex("#8acfc8"), style.Hex("#ecdfe0"),
			style.Hex("#6e5559"), style.Hex("#ff7a90"), style.Hex("#aedcb6"), style.Hex("#f5cc75"),
			style.Hex("#b8c3f5"), style.Hex("#dbbcff"), style.Hex("#aee6e0"), style.Hex("#ffffff"),
		},
	}
	p.fillHover, p.fillPressed = p.fill.Mix(white, 0.1), p.fill.Mix(black, 0.15)
	s := &p.syntax
	s[highlight.Plain] = p.text
	s[highlight.Keyword] = style.Hex("#ff5470")
	s[highlight.Type] = style.Hex("#c4a0f0")
	s[highlight.Function] = style.Hex("#ffb3a8")
	s[highlight.String] = style.Hex("#e8c48a")
	s[highlight.Number] = style.Hex("#ff8a7a")
	s[highlight.Comment] = style.Hex("#7a5f64")
	s[highlight.Operator] = style.Hex("#c0a5a9")
	s[highlight.Punctuation] = style.Hex("#94797e")
	s[highlight.Constant] = style.Hex("#ff8a7a")
	s[highlight.Builtin] = style.Hex("#9aa8e8")
	s[highlight.Tag] = style.Hex("#ff5470")
	s[highlight.Attribute] = style.Hex("#c4a0f0")
	s[highlight.Variable] = style.Hex("#efe3e4")
	s[highlight.Heading] = style.Hex("#f0435a")
	s[highlight.Deleted] = p.removed
	s[highlight.Inserted] = p.added
	return p
}

// gtaVIPalette is GTA VI, always dark: the game's heads-up display.
// Graphite chrome around a slate editor, with white type, mission gold
// for the accent and the buttons, with navy labels on them, the health
// bar's green for what is added and the armor's blue for what changed and
// for the selection. Danger is the police lights' red.
func gtaVIPalette() *palette {
	p := &palette{
		dark:      true,
		editor:    style.Hex("#111419"),
		chrome:    style.Hex("#0a0c10"),
		panel:     style.Hex("#0d1014"),
		border:    style.Hex("#232832"),
		hover:     style.RGBA(220, 230, 245, 0.05),
		active:    style.RGBA(255, 173, 54, 0.14),
		text:      style.Hex("#eaeef3"),
		muted:     style.Hex("#98a2af"),
		faint:     style.Hex("#626c7a"),
		accent:    style.Hex("#ffad36"),
		accentDim: style.RGBA(255, 173, 54, 0.5),
		line:      style.RGBA(220, 230, 245, 0.04),
		selection: style.RGBA(74, 144, 226, 0.32),
		gutter:    style.Hex("#545e6c"),
		gutterNow: style.Hex("#ffffff"),
		status:    style.Hex("#0a0c10"),
		statusFg:  style.Hex("#eaeef3"),
		modified:  style.Hex("#f2e28a"),
		danger:    style.Hex("#ff4b4b"),
		match:     style.RGBA(255, 173, 54, 0.20),
		matchNow:  style.RGBA(255, 173, 54, 0.40),
		matchRing: style.RGBA(255, 173, 54, 0.9),
		guide:     style.RGBA(220, 230, 245, 0.07),
		guideNow:  style.RGBA(255, 255, 255, 0.26),
		bracket:   style.RGBA(255, 255, 255, 0.34),
		word:      style.RGBA(220, 230, 245, 0.09),
		shadow:    style.RGBA(0, 0, 0, 0.5),
		added:     style.Hex("#6fd46f"),
		changed:   style.Hex("#4a90e2"),
		removed:   style.Hex("#ff4b4b"),
		// Navy on the gold, and white on a deeper red than danger's.
		fill:           style.Hex("#ffad36"),
		fillText:       style.Hex("#0c0d1b"),
		dangerFill:     style.Hex("#d42c36"),
		dangerText:     style.Hex("#ffffff"),
		surface:        style.Hex("#1a1e25"),
		surfaceHover:   style.Hex("#20252d"),
		surfacePressed: style.Hex("#272c35"),
		scrollbar:      style.RGBA(220, 230, 245, 0.16),
		inverse:        style.Hex("#000000"),
		inverseText:    style.Hex("#ffffff"),
		ansi: [16]style.Color{
			style.Hex("#232832"), style.Hex("#ff4b4b"), style.Hex("#6fd46f"), style.Hex("#ffad36"),
			style.Hex("#4a90e2"), style.Hex("#c08cff"), style.Hex("#5fd0d8"), style.Hex("#eaeef3"),
			style.Hex("#545e6c"), style.Hex("#ff7474"), style.Hex("#94e894"), style.Hex("#ffc970"),
			style.Hex("#7ab0f0"), style.Hex("#d4adff"), style.Hex("#8ae4ea"), style.Hex("#ffffff"),
		},
	}
	p.fillHover, p.fillPressed = p.fill.Mix(white, 0.15), p.fill.Mix(black, 0.15)
	s := &p.syntax
	s[highlight.Plain] = p.text
	s[highlight.Keyword] = style.Hex("#ffad36")
	s[highlight.Type] = style.Hex("#6fb8ff")
	s[highlight.Function] = style.Hex("#f2e28a")
	s[highlight.String] = style.Hex("#8fd88f")
	s[highlight.Number] = style.Hex("#ff8a6a")
	s[highlight.Comment] = style.Hex("#5c6676")
	s[highlight.Operator] = style.Hex("#bcc4cf")
	s[highlight.Punctuation] = style.Hex("#808b99")
	s[highlight.Constant] = style.Hex("#ff8a6a")
	s[highlight.Builtin] = style.Hex("#c08cff")
	s[highlight.Tag] = style.Hex("#ffad36")
	s[highlight.Attribute] = style.Hex("#6fb8ff")
	s[highlight.Variable] = style.Hex("#eaeef3")
	s[highlight.Heading] = style.Hex("#ffad36")
	s[highlight.Deleted] = p.removed
	s[highlight.Inserted] = p.added
	return p
}

var (
	black, white = style.Hex("#000000"), style.Hex("#ffffff")

	lightPal  = lightPalette().derive()
	darkPal   = darkPalette().derive()
	matrixPal = matrixPalette().derive()

	claudeLightPal = claudeLightPalette().derive()
	claudeDarkPal  = claudeDarkPalette().derive()

	qoderLightPal = qoderLightPalette().derive()
	qoderDarkPal  = qoderDarkPalette().derive()

	grokBotLightPal = grokBotLightPalette().derive()
	grokBotDarkPal  = grokBotDarkPalette().derive()

	cursorLightPal = cursorLightPalette().derive()
	cursorDarkPal  = cursorDarkPalette().derive()

	purpleGoldPal = purpleGoldPalette().derive()

	pumpkinPal    = pumpkinPalette().derive()
	witchsBrewPal = witchsBrewPalette().derive()
	bloodMoonPal  = bloodMoonPalette().derive()

	gtaVIPal = gtaVIPalette().derive()
)

// The Themes of the settings beside Mayoi's own, "": The Matrix, Purple
// Gold, the Halloween themes Jack-o'-Lantern, Witch's Brew and Blood
// Moon, and GTA VI, which are always dark, and Claude, Qoder, Grok Bot and Cursor,
// light or dark as the Appearance is.
const (
	themeMatrix     = "matrix"
	themeClaude     = "claude"
	themeQoder      = "qoder"
	themeGrokBot    = "grokbot"
	themeCursor     = "cursor"
	themePurpleGold = "purplegold"
	themePumpkin    = "pumpkin"
	themeWitchsBrew = "witchsbrew"
	themeBloodMoon  = "bloodmoon"
	themeGTAVI      = "gtavi"
)

// alwaysDark is whether a theme is dark whatever the Appearance is.
func alwaysDark(theme string) bool {
	if pluginThemeDark(theme) {
		return true
	}
	switch theme {
	case themeMatrix, themePurpleGold, themePumpkin, themeWitchsBrew, themeBloodMoon, themeGTAVI:
		return true
	}
	return false
}

// paletteFor returns the palette of a theme of the settings, in a window
// that is dark or not.
func paletteFor(theme string, dark bool) *palette {
	if p := pluginPalette(theme, dark); p != nil {
		return p
	}
	switch {
	case theme == themeMatrix:
		return matrixPal
	case theme == themeClaude && dark:
		return claudeDarkPal
	case theme == themeClaude:
		return claudeLightPal
	case theme == themeQoder && dark:
		return qoderDarkPal
	case theme == themeQoder:
		return qoderLightPal
	case theme == themeGrokBot && dark:
		return grokBotDarkPal
	case theme == themeGrokBot:
		return grokBotLightPal
	case theme == themeCursor && dark:
		return cursorDarkPal
	case theme == themeCursor:
		return cursorLightPal
	case theme == themePurpleGold:
		return purpleGoldPal
	case theme == themePumpkin:
		return pumpkinPal
	case theme == themeWitchsBrew:
		return witchsBrewPal
	case theme == themeBloodMoon:
		return bloodMoonPal
	case theme == themeGTAVI:
		return gtaVIPal
	case dark:
		return darkPal
	}
	return lightPal
}

// themeSource is the light or dark appearance of the native window for a
// theme and an appearance of the settings: dark for the themes that are
// always dark, and as the appearance is for the others, the system's for
// "".
func themeSource(theme, appearance string) mygo.ThemeSource {
	if alwaysDark(theme) {
		return mygo.ThemeDark
	}
	return mygo.ThemeSource(appearance)
}

// derive fills in the colors made from the others.
func (p *palette) derive() *palette {
	if p.dark {
		p.dangerHover, p.dangerPressed = p.dangerFill.Mix(white, 0.1), p.dangerFill.Mix(black, 0.15)
	} else {
		p.dangerHover, p.dangerPressed = p.dangerFill.Mix(black, 0.1), p.dangerFill.Mix(black, 0.22)
	}
	p.modifiedFg = legible(p.modified, p.dark, p.chrome, p.editor, p.panel)
	p.addedFg = legible(p.added, p.dark, p.chrome, p.editor, p.panel)
	p.removedFg = legible(p.removed, p.dark, p.chrome, p.editor, p.panel)
	p.dangerFg = legible(p.danger, p.dark, p.chrome, p.editor, p.panel)
	p.selected = p.selection.Over(p.editor)
	p.selectedDim = p.selection.Alpha(0.5).Over(p.editor)
	p.cursor = p.accent.Alpha(0.5)
	// Markdown's bold and italic are a keyword's color, and highlighted
	// text the text's, on a box the editor paints.
	p.syntax[highlight.Strong], p.syntax[highlight.Emph] = p.syntax[highlight.Keyword], p.syntax[highlight.Keyword]
	p.syntax[highlight.Mark] = p.text
	if p.strip.A == 0 {
		p.strip = p.chrome
	}
	return p
}

// hairline is the line along the foot of the title bar and the top of the
// status bar: the theme's own rule, or the border, or none around a card.
func (p *palette) hairline() style.Color {
	switch {
	case p.card > 0:
		return style.Color{}
	case p.rule.A == 0:
		return p.border
	}
	return p.rule
}

// title is a title of the sidebar, Source Control or the panel as the
// palette has them: in capitals, or in sentence case.
func (p *palette) title(s string) string {
	if p.sentence {
		return sentenceCase(s)
	}
	return strings.ToUpper(s)
}

// titleLook is the size and the letter spacing of a title whose capitals
// are of size and spacing, as the palette has them: in sentence case, a
// point larger and not spaced.
func (p *palette) titleLook(size, spacing float32) (float32, float32) {
	if p.sentence {
		return size + 1, 0
	}
	return size, spacing
}

// sentenceCase returns s with its first letter alone a capital, as
// Source control for SOURCE CONTROL.
func sentenceCase(s string) string {
	if s == "" {
		return s
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + strings.ToLower(s[n:])
}

// seam is the line between the sidebar or the rail and what is beside
// them: the border, or none in the shell around a card.
func (p *palette) seam() style.Color {
	if p.card > 0 {
		return style.Color{}
	}
	return p.border
}

// legible returns col as text that reads at 4.5:1, WCAG's AA, on each of
// the backgrounds: col itself when it does, or else col mixed toward black
// on a light window, or white on a dark one, no further than it must.
func legible(col style.Color, dark bool, backs ...style.Color) style.Color {
	to := black
	if dark {
		to = white
	}
	reads := func(c style.Color) bool {
		for _, b := range backs {
			if contrast(c, b) < 4.5 {
				return false
			}
		}
		return true
	}
	for i := 0; i <= 40; i++ {
		if c := col.Mix(to, float32(i)/40); reads(c) || i == 40 {
			return c
		}
	}
	return col
}

// contrast is the WCAG contrast ratio of two opaque colors.
func contrast(x, y style.Color) float64 {
	lum := func(c style.Color) float64 {
		ch := func(v uint8) float64 {
			f := float64(v) / 255
			if f <= 0.03928 {
				return f / 12.92
			}
			return math.Pow((f+0.055)/1.055, 2.4)
		}
		return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
	}
	a, b := lum(x)+0.05, lum(y)+0.05
	return max(a, b) / min(a, b)
}

// applyTheme sets the window's theme from the palette of its theme,
// and returns that palette.
func (a *app) applyTheme() *palette { return applyTheme(&a.settings.Prefs, &a.fade) }

// applyTheme sets the theme of a window from the palette of the theme of
// the preferences, on its way there by fade, and returns that palette.
func applyTheme(prefs *settings.Prefs, fade *paletteFade) *palette {
	c := ui.Current()
	t := *c.Theme()
	dark := t.Dark
	switch prefs.Appearance {
	case "light":
		dark = false
	case "dark":
		dark = true
	}
	p := fade.step(paletteFor(prefs.Theme, dark))
	t.Dark = p.dark
	t.Background = p.editor
	// Every state of the accent, or a hovered button would turn the
	// default theme's blue.
	t.Accent, t.AccentText = p.fill, p.fillText
	t.AccentHover, t.AccentPressed = p.fillHover, p.fillPressed
	t.Danger, t.Warning, t.Success = p.dangerFg, p.modifiedFg, p.addedFg
	t.Selection = p.selection
	t.Border = p.border
	t.Text, t.TextMuted = p.text, p.muted
	t.Focus = p.accentDim
	t.Radius = 6
	t.Spacing = 3.5
	t.FontSize = 13
	t.ScrollbarWidth = scrollbarWidth
	t.Surface, t.SurfaceHover, t.SurfacePressed = p.surface, p.surfaceHover, p.surfacePressed
	t.Scrollbar = p.scrollbar
	t.Inverse, t.InverseText = p.inverse, p.inverseText
	c.SetTheme(&t)
	return p
}

// scrollbarWidth is how wide the scroll bars are, in DIPs.
const scrollbarWidth = 8

// paletteFadeFor is how long the window takes from one palette to the
// next.
const paletteFadeFor = motionMove

// paletteFade takes the window from one palette to another: each of its
// colors fades to the new one's, rather than the whole window flashing.
type paletteFade struct {
	from, to *palette
	at       time.Time
	// snap takes the window to the next palette at once, as the keys of
	// the theme picker going from theme to theme want.
	snap bool
}

// step returns the palette to paint with now, on the way to to: to
// itself once there, or at once with less motion or a snap. Each palette on the way
// is new, so that what is cached of a palette is made anew.
func (f *paletteFade) step(to *palette) *palette {
	c := ui.Current()
	now := c.Now()
	if to != f.to {
		if f.to != nil && !f.snap && !c.Preferences().ReduceMotion {
			// From where the window is, as it may be on its way already.
			f.from, f.at = f.paletteAt(now), now
		} else {
			f.from = nil
		}
		f.to, f.snap = to, false
	}
	p := f.paletteAt(now)
	if p == to {
		f.from = nil
	} else {
		animationFrame()
	}
	return p
}

// paletteAt returns the palette at a moment of the fade.
func (f *paletteFade) paletteAt(now time.Time) *palette {
	k := float32(now.Sub(f.at)) / float32(paletteFadeFor)
	if f.from == nil || k >= 1 || k < 0 {
		return f.to
	}
	return mixPalettes(f.from, f.to, ui.EaseInOut(k))
}

// mixPalettes returns a new palette a part k of the way from x to y: its
// colors mixed, and what is not a color y's. A color either leaves zero,
// for the theme's own, is y's.
func mixPalettes(x, y *palette, k float32) *palette {
	p := *y
	v := reflect.ValueOf(&p).Elem()
	mix := func(off uintptr) {
		at := func(q *palette) *style.Color { return (*style.Color)(unsafe.Add(unsafe.Pointer(q), off)) }
		xc, yc := *at(x), *at(y)
		if xc != (style.Color{}) && yc != (style.Color{}) {
			*at(&p) = xc.Mix(yc, k)
		}
	}
	for i := range v.NumField() {
		f := v.Type().Field(i)
		switch {
		case f.Type == colorType:
			mix(f.Offset)
		case f.Type.Kind() == reflect.Array && f.Type.Elem() == colorType:
			for j := range f.Type.Len() {
				mix(f.Offset + uintptr(j)*colorType.Size())
			}
		}
	}
	return &p
}

var colorType = reflect.TypeFor[style.Color]()

// floating styles a box that floats over the window: a dialog, as quick
// open's, a picker's or a prompt's, or a smaller box over an editor, as
// find's. The shadow is lighter on a light window, where a dark one looks
// smudged. A dialog comes in as it opens: it fades in and grows to its
// size from a little smaller, from its top, where it hangs; with less
// motion, it is there at once.
func (a *app) floating(box ui.Element, dialog bool) ui.Element {
	p := a.pal
	if dialog && !a.keyedOpen() {
		// It fades in, growing a little from its top, as it opens; opened
		// by a key, it shows at once.
		box.Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionShow, Ease: ui.EaseOut}, Opacity: true, Pose: true}),
			style.Origin(0.5, 0), style.Enter(style.Opacity(0), style.Scale(0.98)))
	}
	box.Style(style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(p.floatBorder(dialog, a.settings.Theme)))
	return p.floatShadow(box, dialog)
}

// floatBorder is the border of a box that floats over a window of theme:
// on a dialog of Claude's theme, in the accent, as Claude Code boxes
// what it asks.
func (p *palette) floatBorder(dialog bool, theme string) style.Color {
	if dialog && theme == themeClaude {
		return p.accent.Alpha(0.8)
	}
	return p.border
}

// floatShadow gives box the shadow of what floats over a window, as
// floating does: a dialog's deeper than a smaller box's, and lighter on
// a light window, where a dark one looks smudged. Every floating box of
// every window takes its shadow from here.
func (p *palette) floatShadow(box ui.Element, dialog bool) ui.Element {
	switch {
	case dialog && p.dark:
		box.Style(style.Shadow(style.BoxShadow{X: 0, Y: 16, Blur: 40, Spread: 0, Color: style.RGBA(0, 0, 0, 0.40)}))
	case dialog:
		box.Style(style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: style.RGBA(20, 20, 40, 0.16)}))
	case p.dark:
		box.Style(style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: 0, Color: style.RGBA(0, 0, 0, 0.30)}))
	default:
		box.Style(style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Spread: 0, Color: style.RGBA(20, 20, 40, 0.12)}))
	}
	return box
}

// liftShadow is the color of the small shadow, 1 px down and 2 to 3
// across, under what is lifted off its track rather than floating over
// the window: a switch's knob, the face of the option chosen. Lighter on
// a light window, as floatShadow's.
func (p *palette) liftShadow() style.Color {
	if p.dark {
		return style.RGBA(0, 0, 0, 0.3)
	}
	return style.RGBA(20, 20, 40, 0.12)
}

// dialogDim is the color over a window under a dialog that dims it, at
// in of its fade in.
func dialogDim(in float32) style.Color { return style.RGBA(0, 0, 0, 0.28*in) }

// dialogBack is the layer under a dialog, over the whole window, that
// the dialog is in. It shows at once, as the
// keys that open a dialog want it there to type in.
func (a *app) dialogBack() ui.Element {
	return ui.Column().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Align(style.Center)).Modal()
}
