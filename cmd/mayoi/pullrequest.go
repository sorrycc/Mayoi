package main

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mayoi/internal/bg"
	"mayoi/internal/git"
	"mayoi/internal/remote"
	"mayoi/locales"
)

// How often the pull request of the branch is asked for again: sooner
// while its checks run, and seldom once gh could not tell.
const (
	prEvery        = 60 * time.Second
	prPendingEvery = 30 * time.Second
	prOffEvery     = 10 * time.Minute
	prHeadsEvery   = 2 * time.Minute
)

// refreshPR asks gh in the background for the pull request of the branch
// checked out, as the branch or its commit changes, or as the last answer
// gets old; only while the window shows the project.
func (a *gitContext) refreshPR() {
	g := a.git
	st := g.status
	if a.live() && st != nil && st.Branch == "" && !g.ghProbed && a.app.online() && a.app.host.shown() {
		// Detached, there is no pull request to ask for: only whether gh
		// answers, for the pull requests' commands.
		g.ghProbed = true
		r := g.repo
		bg.Go(func() {
			defer recoverCrash()
			err := r.GitHubReady()
			a.app.post(func() {
				if g.repo == r && !errors.Is(err, remote.ErrOffline) {
					g.ghOK = err == nil
				}
			})
		})
	}
	if !a.live() || st == nil || st.Branch == "" || !a.app.online() || !a.app.host.shown() {
		return
	}
	r, branch := g.repo, st.Branch
	key := prAsked{r, st.Branch + "\x00" + st.Head + "\x00" + st.Upstream}
	if !g.prPoll.Start(key, a.prEvery()) {
		return
	}
	bg.Go(func() {
		defer recoverCrash()
		pr, err := r.PullRequest()
		a.app.post(func() {
			if !g.prPoll.Done(key) || g.repo != r {
				return
			}
			if g.status == nil || g.status.Branch != branch {
				// Switched meanwhile: the next frame asks for the new one.
				return
			}
			g.prRepo, g.prBranch = r, branch
			switch {
			case err == nil:
				g.pr, g.prOff, g.ghOK = pr, false, true
			case errors.Is(err, git.ErrNoPR):
				g.pr, g.prOff, g.ghOK = nil, false, true
			case errors.Is(err, remote.ErrOffline):
				// The host is away: what was read stays until it is back.
			default:
				g.pr, g.prOff, g.ghOK = nil, true, false
			}
			g.prPoll.Keep(key, a.prEvery(), a.app.invalidate)
		})
	})
}

// refreshPRHeads asks gh in the background for the pull requests open, by
// the commit at their head, for the history to mark: once it is read, as
// the refs change, or as the last answer gets old; only while the window
// shows the project. The history never waits for it.
func (a *gitContext) refreshPRHeads() {
	g := a.git
	if !a.live() || len(g.history) == 0 || !a.app.online() || !a.app.host.shown() {
		return
	}
	if a.githubOverview() != nil {
		// The GitHub view's reads mark them, as the refs change too.
		return
	}
	r := g.repo
	key := prHeadsAsked{r, g.refsGen}
	if !g.prHeadsPoll.Start(key, a.prHeadsEvery()) {
		return
	}
	if g.prHeadsRepo != r {
		g.prHeads = nil
	}
	bg.Go(func() {
		defer recoverCrash()
		heads, err := r.PullRequestHeads()
		a.app.post(func() {
			// A folder opened meanwhile asks for its own, which this
			// answer does not end.
			if !g.prHeadsPoll.Done(key) || g.repo != r {
				return
			}
			g.prHeadsRepo = r
			switch {
			case err == nil:
				g.prHeads, g.prHeadsOff = heads, false
			case errors.Is(err, remote.ErrOffline):
				// The host is away: what was read stays until it is back.
			default:
				g.prHeads, g.prHeadsOff = nil, true
			}
			g.prHeadsPoll.Keep(key, a.prHeadsEvery(), a.app.invalidate)
		})
	})
}

// prHeadsEvery is how often the open pull requests are asked for again.
func (a *gitContext) prHeadsEvery() time.Duration {
	if a.git.prHeadsOff {
		return prOffEvery
	}
	return prHeadsEvery
}

// prHeadsAt is the pull requests open whose head is commit hash.
func (a *gitContext) prHeadsAt(hash string) []git.PRHead {
	g := a.git
	if g.prHeadsRepo != g.repo {
		return nil
	}
	return g.prHeads[hash]
}

func (a *gitContext) prEvery() time.Duration {
	g := a.git
	switch {
	case g.prOff:
		return prOffEvery
	case g.pr != nil && g.pr.Checks == git.ChecksPending:
		return prPendingEvery
	}
	return prEvery
}

// currentPR is the pull request of the branch checked out, nil while none
// is known.
func (a *gitContext) currentPR() *git.PR {
	g := a.git
	if g.pr == nil || g.prRepo != g.repo || g.status == nil || g.status.Branch != g.prBranch {
		return nil
	}
	return g.pr
}

// prBadge shows the pull request of the branch, its number, how its
// checks went and its review, whose changes a click opens in a tab; a
// click on the icon of the checks lists them. In the status bar, it is in
// the bar's color, and short says only the number. It returns the badge,
// nil without a pull request, for a row to measure.
func (a *gitContext) prBadge(inStatus, short bool) *ui.Element {
	pr := a.currentPR()
	if pr == nil {
		return nil
	}
	p := a.app.pal
	fg, size, key, h := p.muted, float32(11.5), "scm-pr", float32(22)
	if inStatus {
		fg, key, h = p.statusFg, "status:pr", statusBarH-6
	}
	icon, col := prChecksIcon(p, pr.Checks)
	if inStatus {
		col = fg
	}
	b := ui.ButtonBase().Key(key).Style(style.Height(h), style.Padding(0, 6), style.Gap(4), style.Radius(4), style.Align(style.Center), style.NoShrink(true)).Label(prTip(pr)).Tooltip(prTip(pr))
	b.Style(style.Hover(style.Background(p.hover)))
	b.Style(hoverFade)
	b.Children(func() {
		text := func(s string) {
			ui.Text(s).Style(style.FontSize(size), style.TextColor(fg), style.SingleLine(true))
		}
		text("#" + strconv.Itoa(pr.Number))
		if short {
			return
		}
		if icon != nil {
			text("·")
			// The icon of the checks lists them.
			ib := ui.ButtonBase().Key(key+":checks").Style(style.Height(h-4), style.Padding(0, 2), style.Radius(3), style.Align(style.Center)).
				Label(locales.PrShowChecks()).Tooltip(locales.PrShowChecks())
			ib.Style(style.Hover(style.Background(p.hover)))
			ib.Children(func() {
				ui.Icon(icon).Style(style.FontSize(11), style.TextColor(col))
			})
			ib.OnClick(func() {
				a.app.post(a.openChecks)
			})
		}
		if review := prReviewLabel(pr.Review); review != "" {
			text("·")
			text(review)
		}
	})
	b.ContextMenu(func(m *ui.Menu) {
		m.Item(locales.PrOpenChanges()).OnClick(func() {
			a.app.post(func() { a.openPullRequest(pr.Number, prChanges) })
		})
		m.Item(locales.PrShowChecks()).Disabled(pr.Checks == git.ChecksNone).OnClick(func() {
			a.app.post(a.openChecks)
		})
		m.Item(locales.PrOpenOnGitHub()).Disabled(pr.URL == "").OnClick(func() {
			a.app.post(func() { a.app.services.OpenURL(pr.URL) })
		})
	})
	b.OnClick(func() {
		a.app.post(func() { a.openPullRequest(pr.Number, prChanges) })
	})
	return &b
}

// prBadgeLabel is what the badge says, for the status bar to measure.
func prBadgeLabel(pr *git.PR) string {
	s := "#" + strconv.Itoa(pr.Number)
	if pr.Checks != git.ChecksNone {
		s += " · ✓"
	}
	if review := prReviewLabel(pr.Review); review != "" {
		s += " · " + review
	}
	return s
}

func prChecksIcon(p *palette, checks git.Checks) (*ui.SVG, style.Color) {
	switch checks {
	case git.ChecksPass:
		return iconCheck, p.addedFg
	case git.ChecksFail:
		return iconX, p.dangerFg
	case git.ChecksPending:
		return iconClock, p.modifiedFg
	}
	return nil, p.muted
}

func prReviewLabel(review string) string {
	switch review {
	case "APPROVED":
		return locales.PrApproved()
	case "CHANGES_REQUESTED":
		return locales.PrChangesRequested()
	case "REVIEW_REQUIRED":
		return locales.PrReviewRequired()
	}
	return ""
}

// prTip says the state of the pull request, then its checks and review.
func prTip(pr *git.PR) string {
	state := locales.PrOpen()
	switch pr.State {
	case "MERGED":
		state = locales.PrMerged()
	case "CLOSED":
		state = locales.PrClosed()
	}
	parts := []string{locales.PrTip("#"+strconv.Itoa(pr.Number), state)}
	if pr.Passed > 0 {
		parts = append(parts, locales.PrChecksPassed(pr.Passed))
	}
	if pr.Failed > 0 {
		parts = append(parts, locales.PrChecksFailed(pr.Failed))
	}
	if pr.Pending > 0 {
		parts = append(parts, locales.PrChecksPending(pr.Pending))
	}
	if review := prReviewLabel(pr.Review); review != "" {
		parts = append(parts, review)
	}
	return strings.Join(parts, " · ")
}

// prHeadChip shows a pull request open whose head is a commit of the
// history, in its lane's color, a draft's in the plain colors; a click
// opens its changes in a tab.
func (a *gitContext) prHeadChip(hash string, pr git.PRHead, lane style.Color, maxW float32, action *func()) {
	p := a.app.pal
	fg, bg := lane, lane.Alpha(0.16)
	if pr.Draft {
		fg, bg = p.muted, p.hover
	}
	tip := prHeadTip(pr)
	b := ui.ButtonBase().Key("prhead:"+hash+":"+strconv.Itoa(pr.Number)).Style(style.Height(16), style.Padding(0, 5, 0, 4), style.Gap(3), style.Radius(4), style.Align(style.Center), style.MaxWidth(maxW), style.NoShrink(true), style.Background(bg), style.Hover(style.Background(mix(bg, p.hover, 0.5)))).Label(tip).Tooltip(tip)
	b.Children(func() {
		ui.Icon(iconPullRequest).Style(style.FontSize(10), style.TextColor(fg), style.NoShrink(true))
		ui.Text("#"+strconv.Itoa(pr.Number)).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(fg), style.SingleLine(true), style.Shrink(1))
	})
	b.ContextMenu(func(m *ui.Menu) {
		m.Item(locales.PrOpenChanges()).OnClick(func() {
			a.post(func() { a.openPullRequest(pr.Number, prChanges) })
		})
		m.Item(locales.PrOpenOnGitHub()).Disabled(pr.URL == "").OnClick(func() {
			a.post(func() { a.app.services.OpenURL(pr.URL) })
		})
	})
	b.OnClick(func() {
		a.post(func() { a.openPullRequest(pr.Number, prChanges) })
	})
}

// prHeadTip says which pull request a commit is the head of, and its title.
func prHeadTip(pr git.PRHead) string {
	s := locales.PrHeadTip("#"+strconv.Itoa(pr.Number), pr.Title)
	if pr.Draft {
		s += " · " + locales.PrDraft()
	}
	return s
}
