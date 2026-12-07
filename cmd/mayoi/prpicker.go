package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mayoi/internal/bg"
	"mayoi/internal/git"
	"mayoi/locales"
)

// prPicker is the box of the pull requests open, whose changes ↵ shows; a
// number typed opens that one, whatever its state.
type prPicker struct {
	// keys are what the keys of its field do.
	keys     func(ui.KeyEvent) bool
	repoRoot string
	open     bool
	query    string
	sel      int
	moved    bool
	// prs are those open as gh listed them, loading set while it runs,
	// and err why it failed.
	prs     []git.PRListed
	loading bool
	err     string
	// readingAt is when the box first showed that it reads.
	readingAt time.Time
}

// prChoice is a row of the box: a pull request listed, or the one of the
// number typed.
type prChoice struct {
	number  int
	title   string
	detail  string
	current bool
	typed   bool // the number typed, which the title names
}

// openPRPicker shows the box of the pull requests, reading those open.
func (a *gitContext) openPRPicker() {
	if !a.live() {
		return
	}
	if !a.app.online() {
		a.app.fail("%s", locales.NotConnectedTo(a.app.conn.Host))
		return
	}
	pick := &a.app.prs
	*pick = prPicker{open: true, repoRoot: a.git.repo.Root, loading: true}
	if o := a.githubOverview(); o != nil {
		// Those the GitHub view read: no need to ask again.
		pick.prs, pick.loading = o.PRList(), false
		return
	}
	r, g := a.git.repo, a.git
	bg.Go(func() {
		defer recoverCrash()
		prs, err := r.PullRequests()
		a.app.post(func() {
			if pick.repoRoot != r.Root {
				return
			}
			pick.loading = false
			switch {
			case err == nil:
				pick.prs, g.ghOK = prs, true
			case errors.Is(err, git.ErrNoGH):
				g.ghOK = false
				pick.err = locales.PrNoGitHub()
			default:
				pick.err = err.Error()
			}
		})
	})
}

// prChoices are the rows of the box: the pull request of the number
// typed, then the branch's, then those open whose number, title, author
// or branch has the words of the query.
func (a *gitContext) prChoices() []prChoice {
	pick := &a.app.prs
	query := strings.TrimSpace(pick.query)
	var out []prChoice
	seen := map[int]bool{}
	if n, err := strconv.Atoi(strings.TrimPrefix(query, "#")); err == nil && n > 0 {
		out = append(out, prChoice{number: n, title: locales.PrPickerNumber("#" + strconv.Itoa(n)), typed: true})
		seen[n] = true
	}
	words := strings.Fields(strings.ToLower(query))
	match := func(s string) bool {
		s = strings.ToLower(s)
		for _, w := range words {
			if !strings.Contains(s, strings.TrimPrefix(w, "#")) {
				return false
			}
		}
		return true
	}
	if pr := a.currentPR(); pr != nil && !seen[pr.Number] {
		title := ""
		for _, l := range pick.prs {
			if l.Number == pr.Number {
				title = l.Title
			}
		}
		if match("#" + strconv.Itoa(pr.Number) + " " + title + " " + a.branch()) {
			out = append(out, prChoice{number: pr.Number, title: title, detail: a.branch(), current: true})
			seen[pr.Number] = true
		}
	}
	for _, l := range pick.prs {
		if seen[l.Number] || !match("#"+strconv.Itoa(l.Number)+" "+l.Title+" "+l.Author+" "+l.HeadRef) {
			continue
		}
		detail := l.HeadRef
		if l.Author != "" {
			detail = l.Author + " · " + detail
		}
		if l.Draft {
			detail = locales.PrDraft() + " · " + detail
		}
		out = append(out, prChoice{number: l.Number, title: l.Title, detail: detail})
	}
	return out
}

// prPickerView is the box of the pull requests: ↵ opens the changes of the
// one chosen in a tab.
func (a *app) prPickerView() {
	pick := &a.prs
	a.pickerBox(func() bool { return pick.open }, 600, locales.CmdGitOpenPullRequest(), func() { pick.open = false }, func(ui.Element) {
		ui.Row().Style(style.Padding(10, 14), style.BorderWidth(0, 0, 1, 0), style.BorderColor(follow(func() style.Color { return a.pal.border }))).Children(func() {
			a.pickerField("pr-input", &pick.query, locales.PrPickerFind(), locales.CmdGitOpenPullRequest(), &pick.keys, func() { pick.sel = 0 })
		})
		live(a.prResults)
	})
}

// prResults are the pull requests the box lists for the query, as the
// frame shows them.
func (a *app) prResults() {
	pick := &a.prs
	g := a.repositoryForRoot(pick.repoRoot)
	if g.git.repo == nil || g.git.repo.Root != pick.repoRoot {
		pick.open = false
		return
	}
	choices := g.prChoices()
	pick.sel = min(max(pick.sel, 0), max(len(choices)-1, 0))
	p := a.pal
	open := func(n int) {
		pick.open = false
		a.post(func() { g.openPullRequest(n, prConversation) })
	}
	pick.keys = func(ev ui.KeyEvent) bool {
		switch {
		case ev.Mods == 0 && ev.Key == ui.KeyDown:
			pick.sel, pick.moved = min(pick.sel+1, len(choices)-1), true
		case ev.Mods == 0 && ev.Key == ui.KeyUp:
			pick.sel, pick.moved = max(pick.sel-1, 0), true
		case ev.Mods == 0 && ev.Key == ui.KeyEnter && pick.sel < len(choices):
			open(choices[pick.sel].number)
		default:
			return false
		}
		return true
	}
	keptScroll(fmt.Sprintf("pr-results-%p", pick), style.Of(style.MaxHeight(380), style.Padding(6)), func() {
		switch {
		case pick.loading:
			// Shapes of the rows to come follow those already
			// there: the branch's pull request, or the number typed.
		case pick.err != "" && len(choices) == 0:
			ui.Text(pick.err).Style(style.FontSize(13), style.TextColor(p.muted), style.Padding(7, 10))
		case len(choices) == 0:
			ui.Text(locales.PrPickerNone()).Style(style.FontSize(13), style.TextColor(p.muted), style.Padding(7, 10))
		}
		for i, ch := range choices {
			number := "#" + strconv.Itoa(ch.number)
			row := ui.ButtonBase().Key("pr:"+number).Style(style.Width(style.Fill), style.Padding(5, 10), style.Gap(10), style.Radius(6), style.Align(style.Center)).Label(number + " " + ch.title)
			if i == pick.sel && pick.moved {
				row.ScrollIntoView(ui.ScrollIntoViewOptions{})
			}
			if i != pick.sel {
				row.Style(style.Hover(style.Background(p.hover)))
			}
			row.Style(hoverFade)
			row.Children(func() {
				a.pickMark(i == pick.sel)
				ui.Icon(iconPullRequest).Style(style.FontSize(14), style.TextColor(p.muted))
				if !ch.typed {
					ui.Text(number).Style(style.FontSize(13), style.TextColor(p.muted), style.SingleLine(true), style.NoShrink(true))
				}
				ui.Text(ch.title).Style(style.FontSize(13), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				ui.Text(ch.detail).Style(style.FontSize(12), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1), style.Grow(1), style.MinWidth(0))
				if ch.current {
					ui.Text(locales.PrPickerCurrent()).Style(style.FontSize(11), style.TextColor(p.accent), style.SingleLine(true), style.NoShrink(true))
				}
			})
			row.OnClick(func() {
				open(ch.number)
			})
		}
		if pick.loading {
			a.pickerShapes("pr-shapes", locales.PrPickerLoading(), max(4-len(choices), 1), shapeDetailAfter, 0, readingShown(&pick.readingAt, true))
		}
		pick.moved = false
	})
}
