package main

import (
	"slices"
	"strings"
	"time"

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
func (a *gitContext) branchPickerView(c *ui.Context) {
	b := &a.app.branches
	if !b.open {
		return
	}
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
	ui.Overlay(c, func() {
		back := a.app.dialogBack(c)
		back.Children(func() {
			box := a.app.floating(c, ui.Column(c).Width(560).MaxWidthPercent(92).Margin(titleBarH+8, 0, 0, 0).Radius(10), true).Clip().
				Role(ui.RoleDialog).Label(locales.BranchSwitchLabel())
			box.Children(func() {
				ui.Row(c).Padding(10, 14).Gap(10).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
					ui.Icon(c, iconBranch).FontSize(15).TextColor(p.muted)
					in := a.app.textKeys(ui.TextInputBase(c.Key("branch-input"), &b.query)).Grow(1).FontSize(14).AutoFocus().Disabled(!a.git.canMutate()).
						Placeholder(locales.BranchPlaceholder()).Label(locales.BranchSwitchLabel())
					if in.Shortcut(0, ui.KeyDown) {
						b.sel, b.moved = max(min(b.sel+1, len(choices)-1), 0), true
					}
					if in.Shortcut(0, ui.KeyUp) {
						b.sel, b.moved = max(b.sel-1, 0), true
					}
					if in.Submitted() && b.sel >= 0 && b.sel < len(choices) {
						a.app.post(func() { a.chooseBranch(choices[b.sel]) })
					}
				})
				switch {
				case len(choices) > 0:
					ui.Scroll(c.Key("branch-results")).MaxHeight(380).Padding(6).Children(func() {
						for i, ch := range choices {
							// Without a query the branches are in two groups, each under
							// a heading that no key reaches.
							if group := b.groupOf(ch); group != "" && (i == 0 || b.groupOf(choices[i-1]) != group) {
								ui.Text(c, group).FontSize(11.5).TextColor(p.faint).Padding(6, 10, 2, 10)
							}
							a.branchRow(c, ch, i)
							if i == 0 && (ch.prompt || ch.create != "") && len(choices) > 1 {
								ui.Box(c).Height(1).Background(p.border).Margin(4, 6)
							}
						}
					})
				case b.loading:
					a.branchShapes(c, readingShown(c, &b.readingAt, true))
				default:
					ui.Text(c, locales.BranchNoMatches()).FontSize(13).TextColor(p.muted).Padding(12, 16)
				}
				b.moved = false
				action := locales.QuickSwitchAction()
				if b.sel < len(choices) && (choices[b.sel].prompt || choices[b.sel].create != "") {
					action = locales.QuickCreateAction()
				}
				a.app.quickFooter(c, false, action, locales.BranchTypeToCreate(), false, false)
			})
			if box.PressedOutside() || back.OverlayShortcut(0, ui.KeyEscape) {
				a.closeBranchPicker()
			}
		})
	})
}

// branchShapes stand for the rows of the box while it reads the branches,
// each where the real one comes: the row that creates a branch, the line
// under it, the heading of the local branches, and a few branches.
func (a *gitContext) branchShapes(c *ui.Context, shown bool) {
	p := a.app.pal
	ui.Column(c.Key("branch-shapes")).Padding(6).Label(locales.BranchReading()).Children(func() {
		a.app.shapeRow(c, 0, shapeDetailAtEnd, shown)
		line := ui.Box(c).Height(1).Margin(4, 6)
		if shown {
			line.Background(p.border)
		}
		a.app.shapeLine(c, 11.5, 18, 6, 1, shown).Padding(6, 10, 2, 10)
		for k := range 4 {
			a.app.shapeRow(c, k+2, shapeDetailUnder, shown)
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
	sp := ui.Span{Text: text, Color: p.text}
	if match {
		sp.Color, sp.Weight = p.accent, 650
	}
	return sp
}

// branchRow is a row of the box of the branches: a branch, with the
// characters the query matched in the accent color, a check by the one
// checked out, and beneath it who made its last commit, how long ago, and
// its subject; or the branch to create.
func (a *gitContext) branchRow(c *ui.Context, ch branchChoice, i int) {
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
	row := ui.ButtonBase(c.Key(key)).Padding(5, 10).Gap(10).Radius(6).Justify(ui.Start).AlignItems(ui.Center).Label(label).Disabled(!a.git.canMutate())
	if i != b.sel && row.Hovered() {
		row.Background(p.hover)
	}
	if i == b.sel && b.moved {
		row.ScrollIntoView()
	}
	if row.Clicked() {
		a.app.post(func() { a.chooseBranch(ch) })
	}
	row.Transition(hoverFade)
	row.Children(func() {
		a.app.pickMark(c, i == b.sel)
		if ch.prompt || ch.create != "" {
			ui.Icon(c, iconPlus).FontSize(14).TextColor(p.accent)
			if ch.prompt {
				ui.Text(c, label).FontSize(13).TextColor(p.text).SingleLine().Shrink(1)
			} else {
				ui.RichText(c, ui.Span{Text: locales.BranchCreatePrefix()}, ui.Span{Text: ch.create, Weight: 650}).FontSize(13).
					TextColor(p.text).SingleLine().Shrink(1)
			}
			ui.Spacer(c)
			if from := a.branch(); from != "" {
				ui.Text(c, locales.BranchFrom(from)).FontSize(12).TextColor(p.faint).SingleLine().Shrink(0)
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
		ui.Icon(c, icon).FontSize(14).TextColor(col)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.RichText(c, matchSpans(br.Name, positions, p)...).FontSize(13).SingleLine()
			info := []string{br.Author, br.Subject}
			if !br.Time.IsZero() {
				info = []string{br.Author, shortAgo(br.Time, time.Now()), br.Subject}
			}
			info = slices.DeleteFunc(info, func(s string) bool { return s == "" })
			ui.Text(c, strings.Join(info, " • ")).FontSize(12).TextColor(p.faint).SingleLine()
		})
	})
}

// readingShown reports whether a read, which reading says runs, has run
// for readingShows: at is when the first frame saw it, and is cleared once
// it ends. Until then the frame that shows it is asked for, so a read that
// ends sooner, as most do, shows nothing that flickers.
func readingShown(c *ui.Context, at *time.Time, reading bool) bool {
	if !reading {
		*at = time.Time{}
		return false
	}
	now := c.Now()
	if at.IsZero() {
		*at = now
	}
	if wait := readingShows - now.Sub(*at); wait > 0 {
		c.After(wait)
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
func (a *app) shapeLine(c *ui.Context, size, width, height float32, k int, shown bool) ui.Element {
	return ui.Row(c).AlignItems(ui.Center).Children(func() {
		// What sets the line's height: a space of the text's size.
		ui.Text(c, " ").FontSize(size).Width(0).Role(ui.RoleNone)
		bar := ui.Box(c).WidthPercent(width).Height(height)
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
func (a *app) shapeRow(c *ui.Context, k int, how shapeLayout, shown bool) ui.Element {
	reduce := c.Preferences().ReduceMotion
	w := shapeWidths[k%len(shapeWidths)]
	row := ui.Row(c.Key(k)).Padding(5, 10).Gap(10).AlignItems(ui.Center)
	row.Children(func() {
		icon := ui.Box(c).Size(14, 14).Shrink(0)
		if shown {
			pulseShape(icon, a.pal.text.Alpha(0.07), 7, k, reduce)
		}
		switch how {
		case shapeDetailUnder:
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				a.shapeLine(c, 13, w, 8, k, shown)
				a.shapeLine(c, 12, w*0.7, 6, k, shown)
			})
		case shapeDetailAtEnd:
			a.shapeLine(c, 13, w, 8, k, shown).Grow(1).MinWidth(0)
			a.shapeLine(c, 12, 70, 6, k, shown).Width(90).Shrink(0)
		default:
			a.shapeLine(c, 13, 100, 8, k, shown).Width(w * 4).Shrink(1).MinWidth(0)
			a.shapeLine(c, 12, 100, 6, k, shown).Width(90 - w/2).Shrink(1).MinWidth(0)
		}
	})
	return row
}

// pickerShapes are the shapes of n rows of a picker, laid out as how and
// at least minHeight tall as its rows are, in place of its list while it
// reads them; label says what it reads, for those who do not see them.
func (a *app) pickerShapes(c *ui.Context, key, label string, n int, how shapeLayout, minHeight float32, shown bool) ui.Element {
	return ui.Column(c.Key(key)).Label(label).Children(func() {
		for k := range n {
			a.shapeRow(c, k, how, shown).MinHeight(minHeight)
		}
	})
}
