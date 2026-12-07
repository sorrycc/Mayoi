package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/bg"
	"mayoi/internal/git"
	"mayoi/internal/workspace"
	"mayoi/locales"
)

// branchPicker is the box that switches branches: the branches, local and
// of the remotes, found by name, the one committed to last first, and
// the name typed, to create a branch of.
type branchPicker struct {
	repoRoot string
	open     bool
	query    string
	sel      int
	moved    bool
	loading  bool
	// readingAt is when the box first showed that it reads.
	readingAt time.Time
	// branches are those read when the box opened, names their names, and
	// results those the query matches.
	branches []git.Branch
	names    branchNames
	results  []workspace.Match
	shown    string // the query the results are of
	stale    bool
}

// branchNames are the names of branches, local and of remotes.
type branchNames []string

// hasBranch reports whether name is a branch's, or a remote's branch's without
// the remote, as "feature" of "origin/feature", which switching to by
// name checks out.
func (b *branchPicker) hasBranch(name string) bool {
	for _, br := range b.branches {
		if br.Name == name {
			return true
		}
		if _, short, ok := strings.Cut(br.Name, "/"); br.Remote && ok && short == name {
			return true
		}
	}
	return false
}

// openBranchPicker shows the box of the branches, reading them in the
// background.
func (a *gitContext) openBranchPicker() {
	if !a.live() || !a.git.canMutate() {
		return
	}
	r := a.git.repo
	if r == nil {
		return
	}
	b := &a.app.branches
	*b = branchPicker{open: true, loading: true, repoRoot: r.Root}
	bg.Go(func() {
		bs, err := r.BranchList()
		a.app.post(func() {
			if !b.open || b.repoRoot != r.Root || a.git.repo != r {
				return
			}
			b.loading = false
			if err != nil {
				a.gitFailed(err)
				return
			}
			// A remote's branch that a local one tracks by its name shows
			// as the local one.
			local := map[string]bool{}
			for _, br := range bs {
				if !br.Remote {
					local[br.Name] = true
				}
			}
			b.branches = slices.DeleteFunc(bs, func(br git.Branch) bool {
				_, name, _ := strings.Cut(br.Name, "/")
				return br.Remote && local[name]
			})
			// The branch checked out comes first, then the local branches, then
			// those of the remotes, each the one committed to last first.
			cur := a.branch()
			rank := func(br git.Branch) int {
				switch {
				case br.Remote:
					return 2
				case br.Name == cur:
					return 0
				}
				return 1
			}
			slices.SortStableFunc(b.branches, func(x, y git.Branch) int { return rank(x) - rank(y) })
			b.names = make(branchNames, len(b.branches))
			for i, br := range b.branches {
				b.names[i] = br.Name
			}
			b.stale = true
		})
	})
}

func (a *gitContext) closeBranchPicker() {
	a.app.branches.open = false
	if a.app.focus != paneTerminal {
		a.app.focusColumn()
	}
}

// branchChoice is a row of the box: a branch, or the name typed, to
// create.
type branchChoice struct {
	prompt bool   // ask for the name of a new branch
	create string // the name of the branch to create, "" for a branch
	at     int    // the result shown, for a branch
}

// branchChoices returns the rows of the box: the branches the query
// matches, preceded by creating a branch when the query is empty or
// names no existing branch, local or of a remote.
func (a *gitContext) branchChoices() []branchChoice {
	b := &a.app.branches
	var out []branchChoice
	if name := strings.TrimSpace(b.query); !b.loading {
		if name == "" {
			out = append(out, branchChoice{prompt: true})
		} else if validBranch(name) && !b.hasBranch(name) {
			out = append(out, branchChoice{create: name})
		}
	}
	for i := range b.results {
		out = append(out, branchChoice{at: i})
	}
	return out
}

// validBranch reports whether a name may be a branch's, as far as the
// box checks before Git does.
func validBranch(name string) bool {
	if name == "" || name == "HEAD" || strings.HasPrefix(name, "-") || strings.HasSuffix(name, ".") ||
		strings.ContainsAny(name, " ~^:?*[\\") || strings.Contains(name, "..") || strings.Contains(name, "@{") {
		return false
	}
	for _, r := range name {
		if r < 32 || r == 127 {
			return false
		}
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

// chooseBranch does what a row of the box does: switches to its branch,
// or creates the branch typed from the one checked out.
func (a *gitContext) chooseBranch(ch branchChoice) {
	b := &a.app.branches
	if !a.live() || !a.git.canMutate() || !b.open || b.repoRoot != a.git.repo.Root {
		return
	}
	if ch.prompt {
		a.closeBranchPicker()
		a.askNewBranch()
		return
	}
	if ch.create != "" {
		a.closeBranchPicker()
		a.switchBranch(ch.create, true)
		return
	}
	if ch.at < 0 || ch.at >= len(b.results) {
		return
	}
	br := b.branches[b.results[ch.at].Index]
	a.closeBranchPicker()
	name := br.Name
	if br.Remote {
		// Git makes the local branch that tracks it, of the same name.
		_, name, _ = strings.Cut(br.Name, "/")
	}
	if name != a.branch() {
		a.switchBranch(name, false)
	}
}

// branchPickerView shows the box of the branches while it is open.
func (a *gitContext) branchPickerView() {
	b := &a.app.branches
	ui.Show(follow(func() bool { return b.open }), a.branchPicker)
}

// branchPicker is the box of the branches, made as it opens: what it lists
// is made anew each frame.
func (a *gitContext) branchPicker() {
	b := &a.app.branches
	var choices []branchChoice
	pal := func() *palette { tick(); return a.app.pal }
	ui.Overlay(func() {
		back := a.app.dialogBack()
		back.Children(func() {
			box := a.app.floating(ui.Column().Style(style.Width(560), style.MaxWidth(style.Percent(92)), style.Margin(titleBarH+8, 0, 0, 0), style.Radius(10)), true).Style(style.Overflow(style.Clip)).
				Role(ui.RoleDialog).Label(locales.BranchSwitchLabel())
			box.Children(func() {
				ui.Row().Style(style.Padding(10, 14), style.Gap(10), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(follow(func() style.Color { return pal().border }))).Children(func() {
					ui.Icon(iconBranch).Style(style.FontSize(15), style.TextColor(follow(func() style.Color { return pal().muted })))
					in := ui.TextInputBase(bound(&b.query))
					a.app.textKeys(in.Element).Key("branch-input").Style(style.Grow(1), style.FontSize(14)).AutoFocus().Disabled(!a.git.canMutate()).
						Label(locales.BranchSwitchLabel())
					in.Placeholder(locales.BranchPlaceholder())
					in.OnShortcut(0, ui.KeyDown, func() {
						b.sel, b.moved = max(min(b.sel+1, len(choices)-1), 0), true
					})
					in.OnShortcut(0, ui.KeyUp, func() {
						b.sel, b.moved = max(b.sel-1, 0), true
					})
					in.OnSubmit(func() {
						if b.sel >= 0 && b.sel < len(choices) {
							ch := choices[b.sel]
							a.app.post(func() { a.chooseBranch(ch) })
						}
					})
				})
				live(func() { choices = a.branchResults() })
			})
			box.OnPressOutside(a.closeBranchPicker)
			back.OverlayShortcut(0, ui.KeyEscape, a.closeBranchPicker)
		})
	})
}

// branchResults is what the box of the branches lists for the query, as
// the frame shows it, and returns the choices.
func (a *gitContext) branchResults() []branchChoice {
	b := &a.app.branches
	p := a.app.pal
	changed := b.stale || b.shown != b.query
	if changed {
		b.results = workspace.Fuzzy(b.names, strings.TrimSpace(b.query), 200)
		if strings.TrimSpace(b.query) == "" {
			// Every branch, the one committed to last first.
			b.results = b.results[:0]
			for i := range b.names {
				b.results = append(b.results, workspace.Match{Index: i})
			}
		}
		b.shown, b.stale, b.sel = b.query, false, 0
	}
	choices := a.branchChoices()
	if changed && len(b.results) > 0 && len(choices) > len(b.results) {
		// Enter keeps switching to the first match; creating is explicit
		// until the query matches no branch.
		b.sel = 1
	}
	switch {
	case len(choices) > 0:
		keptScroll(fmt.Sprintf("branch-results-%p", b), style.Of(style.MaxHeight(380), style.Padding(6)), func() {
			for i, ch := range choices {
				// Without a query the branches are in two groups, each under
				// a heading that no key reaches.
				if group := b.groupOf(ch); group != "" && (i == 0 || b.groupOf(choices[i-1]) != group) {
					ui.Text(group).Style(style.FontSize(11.5), style.TextColor(p.faint), style.Padding(6, 10, 2, 10))
				}
				a.branchRow(ch, i)
				if i == 0 && (ch.prompt || ch.create != "") && len(choices) > 1 {
					ui.Box().Style(style.Height(1), style.Background(p.border), style.Margin(4, 6))
				}
			}
			b.moved = false
		})
	case b.loading:
		a.branchShapes(readingShown(&b.readingAt, true))
		b.moved = false
	default:
		ui.Text(locales.BranchNoMatches()).Style(style.FontSize(13), style.TextColor(p.muted), style.Padding(12, 16))
		b.moved = false
	}
	action := locales.QuickSwitchAction()
	if b.sel < len(choices) && (choices[b.sel].prompt || choices[b.sel].create != "") {
		action = locales.QuickCreateAction()
	}
	a.app.quickFooter(false, action, locales.BranchTypeToCreate(), false, false)
	return choices
}

// branchShapes stand for the rows of the box while it reads the branches,
// each where the real one comes: the row that creates a branch, the line
// under it, the heading of the local branches, and a few branches.
func (a *gitContext) branchShapes(shown bool) {
	p := a.app.pal
	ui.Column().Key("branch-shapes").Style(style.Padding(6)).Label(locales.BranchReading()).Children(func() {
		a.app.shapeRow(0, shapeDetailAtEnd, shown)
		line := ui.Box().Style(style.Height(1), style.Margin(4, 6))
		if shown {
			line.Style(style.Background(p.border))
		}
		a.app.shapeLine(11.5, 18, 6, 1, shown).Style(style.Padding(6, 10, 2, 10))
		for k := range 4 {
			a.app.shapeRow(k+2, shapeDetailUnder, shown)
		}
	})
}

// groupOf is the heading of the group a row of the box is in when the
// query is empty: the local branches, then those of the remotes; "" for
// the rows that are not branches, and for every row with a query.
func (b *branchPicker) groupOf(ch branchChoice) string {
	if ch.prompt || ch.create != "" || strings.TrimSpace(b.query) != "" {
		return ""
	}
	if b.branches[b.results[ch.at].Index].Remote {
		return locales.BranchRemoteGroup()
	}
	return locales.BranchLocalGroup()
}

// matchSpans is name in spans, the runs of it at positions, which the
// query matched, in the accent color. The runs are slices of name, so a
// row costs no copy of its text.
func matchSpans(name string, positions []int, p *palette) []ui.Span {
	var spans []ui.Span
	k, start, on := 0, 0, false
	for at := range name {
		for k < len(positions) && positions[k] < at {
			k++
		}
		if hit := k < len(positions) && positions[k] == at; hit != on {
			if at > start {
				spans = append(spans, matchSpan(name[start:at], on, p))
			}
			start, on = at, hit
		}
	}
	if len(name) > start {
		spans = append(spans, matchSpan(name[start:], on, p))
	}
	return spans
}

// matchSpan is text of a match, or of the rest, in its color.
func matchSpan(text string, match bool, p *palette) ui.Span {
	if match {
		return ui.Span{Text: text, Style: style.Of(style.TextColor(p.accent), style.FontWeight(650))}
	}
	return ui.Span{Text: text, Style: style.TextColor(p.text)}
}

// branchRow is a row of the box of the branches: a branch, with the
// characters the query matched in the accent color, a check by the one
// checked out, and beneath it who made its last commit, how long ago, and
// its subject; or the branch to create.
func (a *gitContext) branchRow(ch branchChoice, i int) {
	b := &a.app.branches
	p := a.app.pal
	var br git.Branch
	var positions []int
	var key, label string
	switch {
	case ch.prompt:
		key, label = "create", locales.CreateBranchEllipsis()
	case ch.create != "":
		key, label = "create", locales.BranchCreateLabel(ch.create)
	default:
		m := b.results[ch.at]
		br, positions = b.branches[m.Index], m.Positions
		key, label = "branch:"+br.Name, br.Name
	}
	row := ui.ButtonBase().Key(key).Style(style.Padding(5, 10), style.Gap(10), style.Radius(6), style.Justify(style.Start), style.Align(style.Center)).Label(label).Disabled(!a.git.canMutate())
	if i != b.sel {
		row.Style(style.Hover(style.Background(p.hover)))
	}
	if i == b.sel && b.moved {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
	row.OnClick(func() {
		a.app.post(func() { a.chooseBranch(ch) })
	})
	row.Style(hoverFade)
	row.Children(func() {
		a.app.pickMark(i == b.sel)
		if ch.prompt || ch.create != "" {
			ui.Icon(iconPlus).Style(style.FontSize(14), style.TextColor(p.accent))
			if ch.prompt {
				ui.Text(label).Style(style.FontSize(13), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1))
			} else {
				ui.RichText(func() { ui.Text(locales.BranchCreatePrefix()); ui.Text(ch.create).Style(style.FontWeight(650)) }).Style(style.FontSize(13), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1))
			}
			ui.Spacer()
			if from := a.branch(); from != "" {
				ui.Text(locales.BranchFrom(from)).Style(style.FontSize(12), style.TextColor(p.faint), style.SingleLine(true), style.NoShrink(true))
			}
			return
		}
		icon, col := iconBranch, p.muted
		if br.Remote {
			icon = iconFetch
		}
		current := !br.Remote && br.Name == a.branch()
		if current {
			icon, col = iconCheck, p.accent
		}
		ui.Icon(icon).Style(style.FontSize(14), style.TextColor(col))
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Spans(matchSpans(br.Name, positions, p)).Style(style.FontSize(13), style.SingleLine(true))
			info := []string{br.Author, br.Subject}
			if !br.Time.IsZero() {
				info = []string{br.Author, shortAgo(br.Time, time.Now()), br.Subject}
			}
			info = slices.DeleteFunc(info, func(s string) bool { return s == "" })
			ui.Text(strings.Join(info, " • ")).Style(style.FontSize(12), style.TextColor(p.faint), style.SingleLine(true))
		})
	})
}

// readingShown reports whether a read, which reading says runs, has run
// for readingShows: at is when the first frame saw it, and is cleared once
// it ends. Until then the frame that shows it is asked for, so a read that
// ends sooner, as most do, shows nothing that flickers.
func readingShown(at *time.Time, reading bool) bool {
	c := ui.Current()
	if !reading {
		*at = time.Time{}
		return false
	}
	now := c.Now()
	if at.IsZero() {
		*at = now
	}
	if wait := readingShows - now.Sub(*at); wait > 0 {
		frameAfter(wait)
		return false
	}
	return true
}

// shapeWidths are how much of its line each shape of a row takes, the
// k-th row's at k, so that the shapes read as rows of text.
var shapeWidths = []float32{62, 48, 74, 40, 56, 68}

// shapeLine is a line of text of size in a row of shapes: as tall as one
// line of that text, with a bar of width, in percent, and height across
// its middle. The bar shows only once shown, and pulses as the k-th.
func (a *app) shapeLine(size, width, height float32, k int, shown bool) ui.Element {
	c := ui.Current()
	return ui.Row().Style(style.Align(style.Center)).Children(func() {
		// What sets the line's height: a space of the text's size.
		ui.Text(" ").Style(style.FontSize(size), style.Width(0)).Role(ui.RoleNone)
		bar := ui.Box().Style(style.Width(style.Percent(width)), style.Height(height))
		if shown {
			pulseShape(bar, a.pal.text.Alpha(0.07), height/2, k, c.Preferences().ReduceMotion)
		}
	})
}

// shapeLayout is how the shape of a row of a picker lays out what it stands
// for: its name with its detail after it, with its detail at its end, or
// with its detail under it.
type shapeLayout int

const (
	shapeDetailAfter shapeLayout = iota
	shapeDetailAtEnd
	shapeDetailUnder
)

// shapeRow is the shape of the k-th row of a picker while it reads its
// rows: its icon, its name and its detail, laid out as how says, at the
// padding of the row that comes in its place. Blank until shown.
func (a *app) shapeRow(k int, how shapeLayout, shown bool) ui.Element {
	c := ui.Current()
	reduce := c.Preferences().ReduceMotion
	w := shapeWidths[k%len(shapeWidths)]
	row := ui.Row().Key(k).Style(style.Padding(5, 10), style.Gap(10), style.Align(style.Center))
	row.Children(func() {
		icon := ui.Box().Style(style.Width(14), style.Height(14)).Style(style.NoShrink(true))
		if shown {
			pulseShape(icon, a.pal.text.Alpha(0.07), 7, k, reduce)
		}
		switch how {
		case shapeDetailUnder:
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				a.shapeLine(13, w, 8, k, shown)
				a.shapeLine(12, w*0.7, 6, k, shown)
			})
		case shapeDetailAtEnd:
			a.shapeLine(13, w, 8, k, shown).Style(style.Grow(1), style.MinWidth(0))
			a.shapeLine(12, 70, 6, k, shown).Style(style.Width(90), style.NoShrink(true))
		default:
			a.shapeLine(13, 100, 8, k, shown).Style(style.Width(w*4), style.Shrink(1), style.MinWidth(0))
			a.shapeLine(12, 100, 6, k, shown).Style(style.Width(90-w/2), style.Shrink(1), style.MinWidth(0))
		}
	})
	return row
}

// pickerShapes are the shapes of n rows of a picker, laid out as how and
// at least minHeight tall as its rows are, in place of its list while it
// reads them; label says what it reads, for those who do not see them.
func (a *app) pickerShapes(key, label string, n int, how shapeLayout, minHeight float32, shown bool) ui.Element {
	return ui.Column().Key(key).Label(label).Children(func() {
		for k := range n {
			a.shapeRow(k, how, shown).Style(style.MinHeight(minHeight))
		}
	})
}

// pickerBox is a picker's box over the window while open reports it, of
// width, named label, made as it opens: build fills it. A press outside
// it or Escape runs close.
func (a *app) pickerBox(open func() bool, width float32, label string, close func(), build func(box ui.Element)) {
	ui.Show(follow(open), func() {
		ui.Overlay(func() {
			back := a.dialogBack()
			back.Children(func() {
				box := a.floating(ui.Column().Style(style.Width(width), style.MaxWidth(style.Percent(92)), style.Margin(titleBarH+8, 0, 0, 0), style.Radius(10)), true).
					Style(style.Overflow(style.Clip)).Role(ui.RoleDialog).Label(label)
				box.Children(func() { build(box) })
				box.OnPressOutside(func() {
					close()
					a.invalidate()
				})
				back.OverlayShortcut(0, ui.KeyEscape, func() {
					close()
					a.invalidate()
				})
			})
		})
	})
}

// pickerField is the field of a picker, made once, of what value holds:
// the keys pressed in it go first to what keys holds, as the frame last
// set it, Enter too, then to the field; a change of its text runs
// changed, when set.
func (a *app) pickerField(key string, value *string, placeholder, label string, keys *func(ui.KeyEvent) bool, changed func()) *ui.TextInputElement {
	in := ui.TextInputBase(bound(value)).Placeholder(placeholder)
	a.textKeys(in.Element).Key(key).Style(style.Grow(1), style.FontSize(14)).AutoFocus().Label(label)
	in.OnKey(func(ev ui.KeyEvent) bool {
		if *keys != nil && (*keys)(ev) {
			a.invalidate()
			return true
		}
		return false
	})
	if changed != nil {
		in.OnChange(func() {
			changed()
			a.invalidate()
		})
	}
	return in
}
