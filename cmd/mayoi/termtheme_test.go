package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTermThemeOverrides(t *testing.T) {
	p := *darkPal
	p.editor = ui.Hex("#282C34")
	p.selection = ui.Hex("#3E4451")
	p.termBg = ui.Hex("#EFECE4")
	p.termFg = ui.Hex("#383631")
	p.termCursor = ui.Hex("#4B6FD6")
	p.termSelection = ui.Hex("#DDD6C5")

	tt := termTheme(&p)
	if tt.Background != ui.Hex("#EFECE4") {
		t.Errorf("background = %v, want #EFECE4", tt.Background)
	}
	if tt.Foreground != ui.Hex("#383631") {
		t.Errorf("foreground = %v, want #383631", tt.Foreground)
	}
	if tt.Cursor != ui.Hex("#4B6FD6") {
		t.Errorf("cursor = %v, want #4B6FD6", tt.Cursor)
	}
	if tt.Selection != ui.Hex("#DDD6C5") {
		t.Errorf("selection = %v, want #DDD6C5", tt.Selection)
	}

	// Zero overrides fall back to panel/text/accent/selection.
	base := *darkPal
	ft := termTheme(&base)
	if ft.Background != base.panel || ft.Foreground != base.text || ft.Cursor != base.accent || ft.Selection != base.selection {
		t.Errorf("fallback termTheme mismatch: %+v", ft)
	}
}
