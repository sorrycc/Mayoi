package main

import (
	"errors"
	"path/filepath"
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

// prPage is a part of a pull request's tab: its conversation, its
// changes, its commits or its checks.
type prPage int

const (
	prConversation prPage = iota
	prChanges
	prCommits
	prChecks
	prPages
)

// key is how the settings keep a page.
func (p prPage) key() string {
	switch p {
	case prChanges:
		return "changes"
	case prCommits:
		return "commits"
	case prChecks:
		return "checks"
	}
	return "conversation"
}

// parsePRPage reads a page the settings kept, the conversation for none.
func parsePRPage(s string) prPage {
	for p := range prPages {
		if p.key() == s {
			return p
		}
	}
	return prConversation
}

// prPageMod is the keys held with 1 to 4 that show a page of a pull
// request's tab: ⌥⌘ on macOS, Ctrl+Shift elsewhere, as ⌘ alone shows the
// column's tabs.
func prPageMod() ui.Modifiers {
	if macKeys() {
		return ui.Super | ui.Alt
	}
	return ui.Ctrl | ui.Shift
}

// prReadEvery is how often a pull request's tab reads it again while it
// shows: sooner while one of its checks runs.
const prReadEvery = 60 * time.Second

// readPRView reads, in the background, what a pull request's tab shows
// besides its changes: the pull request, its checks and its review
// threads, each shown as it comes. quiet keeps a failure from replacing
// what was read.
func (a *app) readPRView(v *diffView) {
	pr := v.commit.pr
	r := a.diffContext(v).git.repo
	if pr.viewing || r == nil || !a.online() {
		return
	}
	pr.viewing, pr.viewAsked = true, time.Now()
	n := pr.number
	type result struct {
		view    *git.PRView
		checks  []git.Check
		threads []git.GHThread
		err     error
		cerr    error
		terr    error
	}
	var res result
	bg.Go(func() {
		defer recoverCrash()
		done := make(chan struct{}, 2)
		bg.Go(func() {
			defer func() { done <- struct{}{} }()
			res.checks, res.cerr = fetchPRChecks(r, n)
		})
		bg.Go(func() {
			defer func() { done <- struct{}{} }()
			res.threads, res.terr = fetchPRThreads(r, n)
		})
		res.view, res.err = fetchPRView(r, n)
		<-done
		<-done
		a.post(func() {
			pr.viewing = false
			pr.viewAt = time.Now()
			switch {
			case res.err == nil:
				pr.view, pr.viewErr = res.view, ""
				if pr.title == "" {
					pr.title = res.view.Title
				}
			case errors.Is(res.err, remote.ErrOffline):
			case errors.Is(res.err, git.ErrNoPR):
				pr.viewErr = locales.PrNotFound("#" + strconv.Itoa(n))
			default:
				pr.viewErr = ghMessage(res.err)
			}
			if res.cerr == nil {
				pr.checks, pr.checksOK = res.checks, true
			}
			if res.terr == nil {
				pr.ghThreads, pr.threadsOK = res.threads, true
				pr.threadGen++
				v.changed()
			}
			if pr.info != nil && pr.view != nil && pr.view.HeadOid != "" && pr.view.HeadOid != v.commit.hash && !v.commit.pending() {
				pr.newer = true
			}
			a.invalidate()
		})
	})
}

// fetchPRView, fetchPRChecks and fetchPRThreads read pull request n of a
// work tree, its checks and its review threads, which the tests replace.
var (
	fetchPRView    = func(r *git.Repo, n int) (*git.PRView, error) { return r.PullRequestView(n) }
	fetchPRChecks  = func(r *git.Repo, n int) ([]git.Check, error) { return r.PRChecks(n) }
	fetchPRThreads = func(r *git.Repo, n int) ([]git.GHThread, error) { return r.ReviewThreads(n) }
)

// pollPRView reads the pull request of a tab that shows again: once at
// first, then every prReadEvery, or checksEvery while a check runs.
func (a *app) pollPRView(v *diffView, now time.Time) {
	pr := v.commit.pr
	if pr.viewing {
		return
	}
	every := prReadEvery
	if prChecksRunning(pr.checks) {
		every = checksEvery
	}
	if pr.viewAsked.IsZero() || now.Sub(pr.viewAt) >= every && now.Sub(pr.viewAsked) >= every {
		a.readPRView(v)
	}
}

// prChecksRunning is whether one of checks still runs.
func prChecksRunning(checks []git.Check) bool {
	for _, c := range checks {
		if c.Bucket == "pending" {
			return true
		}
	}
	return false
}

// prViewUI is the tab of a pull request: its header and the tabs of its
// pages over the page shown.
func (a *app) prViewUI(v *diffView) {
	c := ui.Current()
	p := a.pal
	pr := v.commit.pr
	now := c.Now()
	if v.commit.pending() && !pr.opening && pr.openErr == "" && !pr.fetched {
		// A tab that did not open it, as one of an issue that turned out
		// to be a pull request, reads its changes once it shows.
		pr.fetched = true
		a.post(func() { a.diffContext(v).fetchPR(pr, false) })
	}
	a.pollPRView(v, now)
	a.parsePRView(v)
	if a.showsTabOf(v) {
		for k := ui.Key1; k <= ui.Key4; k++ {
			ui.Shortcut(prPageMod(), k, func() {
				page := prPage(k - ui.Key1)
				a.post(func() { a.setPRPage(v, page) })
			})
		}
	}
	// What the page shown waits on shows in shapes once it took
	// readingShows; a read that ends sooner shows none.
	waiting := pr.viewing && pr.view == nil ||
		pr.page == prChecks && pr.viewing && !pr.checksOK ||
		pr.page == prChanges && v.commit.pending() && pr.opening
	shown := readingShown(&pr.shapesAt, waiting)
	ui.Column().Key("pr-view").Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(p.editor)).Label(v.name()).Children(func() {
		a.prHeader(v, now, shown)
		a.prTabs(v)
		page := ui.Column().Key("pr-page:"+pr.page.key()).Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Width(style.Fill))
		fadePage(page)
		page.Children(func() {
			switch pr.page {
			case prChanges:
				a.prChangesUI(v, shown)
			case prCommits:
				a.prScrollPage("pr-commits", func() { a.prCommitsUI(v, now, shown) })
			case prChecks:
				a.prScrollPage("pr-checks", func() { a.prChecksPageUI(v, shown) })
			default:
				a.prScrollPage("pr-conversation", func() { a.prConversationUI(v, now, shown) })
			}
		})
	})
}

// isPR reports whether a tab is a pull request's.
func (t *colTab) isPR() bool { return t.diff != nil && t.diff.commit != nil && t.diff.commit.pr != nil }

// showsTabOf reports whether diff v is the tab shown of the column with
// the keyboard.
func (a *app) showsTabOf(v *diffView) bool {
	t := a.column().tab()
	return t != nil && t.diff == v
}

// setPRPage shows a page of a pull request's tab, reading its changes
// once they show.
func (a *app) setPRPage(v *diffView, page prPage) {
	pr := v.commit.pr
	if pr.page == page {
		return
	}
	pr.page = page
	if page == prChanges {
		v.pane.Focus()
	}
	a.rememberTabs()
	a.invalidate()
}

// prScrollPage is a page of a pull request's tab that scrolls, its text
// no wider than an issue's.
func (a *app) prScrollPage(key string, fn func()) {
	ui.ScrollView().Key(key).Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(18, 24, 48, 24)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.MaxWidth(issueWidth), style.Gap(14)).Children(fn)
		})
	})
}

// prState is how a pull request's state shows: its word and color.
func (a *app) prState(state string, draft bool) (string, style.Color) {
	p := a.pal
	switch {
	case state == "MERGED":
		return locales.PrMerged(), p.accent
	case state == "CLOSED":
		return locales.PrClosed(), p.dangerFg
	case draft:
		return locales.PrDraft(), p.muted
	}
	return locales.PrOpen(), p.addedFg
}

// prHeader is what a pull request is, over its pages: its state, number
// and branches with what can be done to it, its title, and who opened it
// and how much it changes; until read, the shapes of what is not known,
// shown once the read took readingShows.
func (a *app) prHeader(v *diffView, now time.Time, shown bool) {
	p := a.pal
	pr := v.commit.pr
	pv, in := pr.view, pr.info
	title := pr.title
	switch {
	case pv != nil:
		title = pv.Title
	case in != nil:
		title = in.Title
	}
	ui.Column().Key("pr-header").Style(style.Width(style.Fill), style.Padding(14, 20, 10, 20), style.Gap(8)).Children(func() {
		ui.Row().Style(style.Height(26), style.Gap(8), style.Align(style.Center)).Children(func() {
			switch {
			case pv != nil:
				state, col := a.prState(pv.State, pv.Draft)
				ui.Text(state).Key("pr-state").Style(style.FontSize(12), style.FontWeight(600), style.TextColor(col), style.Padding(2, 9), style.Radius(10), style.Background(col.Alpha(0.14)), style.SingleLine(true), style.NoShrink(true)).Style(hoverFade)
			case in != nil:
				state, col := a.prState(in.State, in.Draft)
				ui.Text(state).Key("pr-state").Style(style.FontSize(12), style.FontWeight(600), style.TextColor(col), style.Padding(2, 9), style.Radius(10), style.Background(col.Alpha(0.14)), style.SingleLine(true), style.NoShrink(true)).Style(hoverFade)
			case pr.viewErr == "":
				a.shapeOf(ui.Box().Key("pr-state").Style(style.Width(52), style.Height(20)).Style(style.NoShrink(true)), 10, 0, shown)
			}
			ui.Text("#"+strconv.Itoa(pr.number)).Style(style.FontSize(13), style.TextColor(p.muted), style.FontFeatures("tnum"), style.SingleLine(true), style.NoShrink(true))
			base, head := "", ""
			switch {
			case pv != nil:
				base, head = pv.BaseRef, pv.HeadRef
			case in != nil:
				base, head = in.BaseRef, in.HeadRef
			}
			if head != "" {
				a.branchPill(base + " ← " + head)
			}
			ui.Spacer()
			if pr.viewing && pr.view != nil || pr.acting != "" {
				spinRing("pr-refreshing", 12, p.muted).Tooltip(locales.GhReading())
			}
			a.prActions(v)
		})
		if title == "" {
			a.shapeText(18, 1.3, 55, 12, 1, shown)
		} else {
			ui.Text(title).Key("pr-title").Style(style.FontSize(18), style.FontWeight(600), style.TextColor(p.text), style.LineHeight(1.3)).Selectable()
		}
		if pv == nil {
			// Who opened it, which keeps its room for the line to come.
			if pr.viewErr == "" {
				ui.Row().Key("pr-meta").Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					a.shapeOf(ui.Box().Style(style.Width(issueMetaAvatar), style.Height(issueMetaAvatar)), issueMetaAvatar/2, 2, shown)
					a.shapeOf(ui.Box().Style(style.Width(260), style.Height(8)), 4, 2, shown)
				})
			}
			return
		}
		ui.Row().Key("pr-meta").Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
			if pv.Author != "" {
				a.ghAvatar(pv.Author, pv.Avatars[pv.Author], issueMetaAvatar, now)
				ui.Text(locales.GhOpenedBy(pv.Author, ago(pv.Created, now))).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true)).
					Tooltip(dateTime(pv.Created.Local()))
			}
			dot := func() {
				ui.Text("·").Style(style.FontSize(12), style.TextColor(p.faint))
			}
			dot()
			ui.Text("+"+strconv.Itoa(pv.Additions)).Style(style.FontSize(12), style.TextColor(p.addedFg), style.FontFeatures("tnum"), style.SingleLine(true))
			ui.Text("−"+strconv.Itoa(pv.Deletions)).Style(style.FontSize(12), style.TextColor(p.dangerFg), style.FontFeatures("tnum"), style.SingleLine(true))
			ui.Text(locales.CardFilesChanged(pv.Files)).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
			if !pv.Updated.IsZero() {
				dot()
				ui.Text(locales.PrUpdatedAgo(ago(pv.Updated, now))).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true)).
					Tooltip(dateTime(pv.Updated.Local()))
			}
		})
	})
}

// branchPill shows a pull request's branches, base ← head, in the font
// of code; a click copies its head's.
func (a *app) branchPill(text string) {
	p := a.pal
	head := text
	if _, h, ok := strings.Cut(text, " ← "); ok {
		head = h
	}
	b := ui.ButtonBase().Key("pr-branches").Style(style.Height(20), style.Padding(0, 7), style.Gap(4), style.Radius(10), style.Align(style.Center), style.Background(p.text.Alpha(0.06)), style.Shrink(1), style.MinWidth(0)).Label(text).Tooltip(locales.PrCopyBranchTip(head))
	b.Style(style.Hover(style.Background(p.text.Alpha(0.1))))
	b.Style(hoverFade)
	b.Children(func() {
		ui.Icon(iconBranch).Style(style.FontSize(11), style.TextColor(p.muted), style.NoShrink(true))
		ui.Text(text).Style(style.Font(a.font.family), style.FontSize(11.5), style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
	})
	b.OnClick(func() {
		a.services.WriteClipboard(head)
		a.tell(note{message: locales.PrBranchCopied(head)})
	})
}

// prActions are the buttons of a pull request's header: check it out,
// review it, merge it, and the rest in a menu.
func (a *app) prActions(v *diffView) {
	pr := v.commit.pr
	pv := pr.view
	ctx := a.diffContext(v)
	busy := pr.acting != ""
	open := pv != nil && pv.State == "OPEN"
	if ctx.branch() != "" && pv != nil && pv.HeadRef == ctx.branch() {
		ui.Text(locales.PrCheckedOut()).Style(style.FontSize(12), style.TextColor(a.pal.muted), style.SingleLine(true), style.NoShrink(true)).Tooltip(locales.PrCheckedOutTip(pv.HeadRef))
	} else {
		ui.Button(locales.GhCheckOut()).Key("pr-checkout").Disabled(pv == nil || !ctx.git.canMutate()).Style(style.NoShrink(true)).OnClick(func() {
			n := pr.number
			a.post(func() { ctx.checkoutPR(n) })
		})
	}
	if open && !pv.ViewerIsIt {
		rb := menuButton(ui.Button("").Key("pr-review"), locales.PrReview()).Disabled(busy)
		rb.Menu(func(m *ui.Menu) {
			m.Item(locales.PrApprove()).OnClick(func() {
				a.post(func() { a.reviewPR(v, "approve", "") })
			})
			m.Item(locales.PrRequestChangesMenu()).OnClick(func() {
				a.post(func() { a.startReview(v, "request-changes") })
			})
			m.Item(locales.PrCommentReview()).OnClick(func() {
				a.post(func() { a.startReview(v, "comment") })
			})
		})
	}
	if open && !pv.Draft && len(pv.Methods) > 0 {
		mb := menuButton(ui.PrimaryButton("").Key("pr-merge"), locales.PrMerge()).Disabled(busy || pv.Mergeable == "CONFLICTING")
		if pv.Mergeable == "CONFLICTING" {
			mb.Tooltip(locales.PrConflicts(pv.BaseRef))
		}
		mb.Menu(func(m *ui.Menu) {
			for _, method := range pv.Methods {
				m.Item(prMethodLabel(method)).OnClick(func() {
					a.post(func() { a.mergePR(v, method) })
				})
			}
			m.Separator()
			m.Item(locales.PrDeleteBranch()).Checked(a.settings.PRDeleteBranch).Disabled(pv.CrossRepo).OnClick(func() {
				a.post(func() {
					a.settings.PRDeleteBranch = !a.settings.PRDeleteBranch
					a.settings.Changed()
				})
			})
		})
	}
	more := a.iconButton(iconMore, locales.PrMore(), false).Disabled(pv == nil || busy)
	more.Menu(func(m *ui.Menu) {
		if pv == nil {
			return
		}
		if pv.State == "OPEN" && pv.CanUpdate {
			if pv.Draft {
				m.Item(locales.PrMarkReady()).OnClick(func() {
					a.post(func() { a.readyPR(v, false) })
				})
			} else {
				m.Item(locales.PrMarkDraft()).OnClick(func() {
					a.post(func() { a.readyPR(v, true) })
				})
			}
			m.Item(locales.PrClosePR()).OnClick(func() {
				a.post(func() { a.closePR(v, false) })
			})
			m.Separator()
		} else if pv.State == "CLOSED" && pv.CanUpdate {
			m.Item(locales.PrReopenPR()).OnClick(func() {
				a.post(func() { a.closePR(v, true) })
			})
			m.Separator()
		}
		n := pr.number
		m.Item(locales.GhAddressReview()).OnClick(func() {
			a.post(func() { a.openPRWithThreads(ctx, n) })
		})
		m.Item(locales.PrReload()).OnClick(func() {
			a.post(func() { a.reloadPR(v) })
		})
		m.Separator()
		m.Item(locales.GhCopyLink()).Disabled(pv.URL == "").OnClick(func() {
			a.services.WriteClipboard(pv.URL)
			a.tell(note{message: locales.GhLinkCopied("#" + strconv.Itoa(n))})
		})
		m.Item(locales.PrCopyBranch()).Disabled(pv.HeadRef == "").OnClick(func() {
			a.services.WriteClipboard(pv.HeadRef)
			a.tell(note{message: locales.PrBranchCopied(pv.HeadRef)})
		})
		m.Item(locales.PrOpenOnGitHub()).Disabled(pv.URL == "").OnClick(func() {
			a.services.OpenURL(pv.URL)
		})
	})
}

// menuButton has button b say label with a chevron after it, as one that
// opens a menu.
func menuButton(b ui.Element, label string) ui.Element {
	return b.Label(label).Style(style.Gap(5)).Style(style.NoShrink(true)).Children(func() {
		ui.Text(label).Style(style.SingleLine(true))
		ui.Icon(iconChevronDown).Style(style.FontSize(11))
	})
}

// prMethodLabel is how a way to merge reads in the menu of Merge.
func prMethodLabel(method string) string {
	switch method {
	case "SQUASH":
		return locales.PrSquashMerge()
	case "REBASE":
		return locales.PrRebaseMerge()
	}
	return locales.PrMergeCommit()
}

// prTabs choose the page of a pull request's tab, each with how many it
// holds once known.
func (a *app) prTabs(v *diffView) {
	p := a.pal
	pr := v.commit.pr
	pv := pr.view
	names := [prPages]string{locales.PrConversation(), locales.PrChanges(), locales.PrCommits(), locales.PrChecks()}
	var counts [prPages]string
	if pv != nil {
		counts[prConversation] = strconv.Itoa(len(pv.Events))
		counts[prCommits] = strconv.Itoa(pv.AllCommits)
		counts[prChanges] = strconv.Itoa(pv.Files)
	}
	if !v.commit.pending() && len(v.files) > 0 {
		counts[prChanges] = strconv.Itoa(len(v.files))
	}
	if pr.checksOK {
		counts[prChecks] = strconv.Itoa(len(pr.checks))
	}
	sel := int(pr.page)
	ui.Row().Key("pr-tabs").Style(style.Width(style.Fill), style.Height(34), style.Padding(0, 14), style.Align(style.End), style.BorderColor(p.border), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).
		Children(func() {
			tabs := ui.TabsBase(bound(&sel))
			tabs.List.Key("pr-tab-list")
			tabs.List.Style(style.Gap(2), style.Height(style.Fill), style.Align(style.End)).Label(locales.PullRequest())
			tabs.List.Children(func() {
				for i, name := range names {
					on := i == int(pr.page)
					tab := tabs.Tab().Style(style.Height(34), style.Padding(0, 10), style.Gap(6), style.Align(style.Center)).Label(name).
						Tooltip(keyText(prPageAccel(i)))
					fg := p.muted
					if on {
						fg = p.text
					}
					tab.Style(hoverFade).Group()
					tab.Children(func() {
						if i == int(prChecks) {
							if icon, col := prChecksSummary(p, pr.checks); icon != nil {
								ui.Icon(icon).Style(style.FontSize(12), style.TextColor(col))
							}
						}
						ui.Text(name).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(fg), style.GroupHover(style.TextColor(p.text)), style.SingleLine(true))
						if counts[i] != "" {
							ui.Text(counts[i]).Style(style.FontSize(11), style.TextColor(p.muted), style.FontFeatures("tnum"), style.Padding(0, 6), style.Radius(8), style.Background(p.text.Alpha(0.07)), style.SingleLine(true))
						}
						// A bar under the chosen one, of the accent.
						bar := ui.Box().Key("bar").Style(style.Position(style.Absolute), style.Left(6), style.Right(6), style.Bottom(0), style.Height(2), style.Radius(1))
						if on {
							bar.Style(style.Background(p.accent))
						} else {
							bar.Style(style.Background(p.accent.Alpha(0)))
						}
						bar.Style(hoverFade)
					})
				}
			})
			ui.Watch(bound(&sel).Get, func(idx, _ int) {
				page := prPage(idx)
				a.post(func() { a.setPRPage(v, page) })
			})
		})
}

// prPageAccel is the accelerator that shows page i of a pull request's
// tab.
func prPageAccel(i int) string {
	n := strconv.Itoa(i + 1)
	if macKeys() {
		return "Alt+CmdOrCtrl+" + n
	}
	return "Ctrl+Shift+" + n
}

// prChecksSummary is the icon and color of how the checks went: one
// failed is a failure, else one running is pending.
func prChecksSummary(p *palette, checks []git.Check) (*ui.SVG, style.Color) {
	pending := false
	for _, ch := range checks {
		switch ch.Bucket {
		case "fail":
			return iconX, p.dangerFg
		case "pending":
			pending = true
		}
	}
	switch {
	case pending:
		return iconClock, p.modifiedFg
	case len(checks) > 0:
		return iconCheck, p.addedFg
	}
	return nil, p.muted
}

// parsePRView parses the description and the conversation of a pull
// request's tab, as they were read or as their pictures arrive.
func (a *app) parsePRView(v *diffView) {
	pr := v.commit.pr
	pv := pr.view
	if pv == nil || pr.parsedOf == pv && !pr.stale {
		return
	}
	pr.parsedOf, pr.stale = pv, false
	pr.cache.arrived = func() {
		a.post(func() {
			pr.stale = true
			a.invalidate()
		})
	}
	pr.cache.allow = func(u string) bool { return ghPictureHost(u, pv.URL) }
	root := v.repoRoot
	if r := a.diffContext(v).git.repo; root == "" && r != nil {
		root = r.Root
	}
	path := filepath.Join(root, "PULL_REQUEST.md")
	pr.texts = pr.texts[:0]
	pr.texts = append(pr.texts, parseMarkdown([]byte(ghPictures(pv.Body)), path, root, nil, &pr.cache))
	for _, e := range pv.Events {
		pr.texts = append(pr.texts, parseMarkdown([]byte(ghPictures(e.Body)), path, root, nil, &pr.cache))
	}
}

// prConversationUI is the page of what a pull request is and what was
// said of it: whether it can merge, its reviewers and the rest of its
// fields, its description, its comments and reviews, and the box to
// comment.
func (a *app) prConversationUI(v *diffView, now time.Time, shown bool) {
	pr := v.commit.pr
	pv := pr.view
	switch {
	case pv == nil && pr.viewErr != "":
		a.ghReadFailed("pr-failed", v.name(), pr.viewErr, v.repoRoot, func() { a.post(func() { a.readPRView(v) }) })
		return
	case pv == nil && !pr.viewing && !a.online():
		a.ghOffline("pr-offline", v.name())
		return
	case pv == nil:
		a.prConversationShapes(v, shown)
		return
	}
	if pv.State == "OPEN" {
		a.prMergeBox(v)
	}
	a.prFields(v, now)
	if len(pr.texts) > 0 {
		a.issueCard("pr-body", pv.Author, pv.Avatars[pv.Author], pv.Created, "", pr.texts[0], now)
	}
	for i, e := range pv.Events {
		if i+1 >= len(pr.texts) {
			break
		}
		key := "pr-event:" + strconv.Itoa(i)
		if e.Review != "" {
			a.prReviewEvent(key, pv, e, pr.texts[i+1], now)
			continue
		}
		a.issueCard(key, e.Author, pv.Avatars[e.Author], e.Created, e.URL, pr.texts[i+1], now)
	}
	if more := pv.AllComments - countComments(pv.Events); more > 0 {
		b := ui.ButtonBase().Key("pr-more-comments").Style(style.Padding(4, 2)).Label(locales.GhMoreComments(more))
		b.Children(func() {
			ui.Text(locales.GhMoreComments(more)).Style(style.FontSize(12), style.TextColor(a.pal.accent))
		})
		b.OnClick(func() {
			a.services.OpenURL(pv.URL)
		})
	}
	a.prComposer(v)
}

// prConversationShapes are the shapes of a pull request's conversation
// while it is read, as prConversationUI lays it out: whether it can merge,
// its reviewers and assignees, and the cards of its description and a
// comment.
func (a *app) prConversationShapes(v *diffView, shown bool) {
	p := a.pal
	border := p.border.Alpha(0)
	if shown {
		border = p.border
	}
	ui.Column().Key("pr-shapes").Style(style.Gap(14)).Label(locales.GhReadingIssue(v.name())).Children(func() {
		ui.Row().Key("pr-merge-box").Style(style.Gap(10), style.Align(style.Center), style.Padding(10, 12), style.Radius(8), style.BorderWidth(1), style.BorderColor(border)).Children(func() {
			a.shapeOf(ui.Box().Style(style.Width(28), style.Height(28)).Style(style.NoShrink(true)), 14, 3, shown)
			ui.Column().Style(style.Gap(2), style.Grow(1)).Children(func() {
				a.shapeText(13, 0, 32, 8, 3, shown)
				a.shapeText(12, 0, 54, 6, 3, shown)
			})
		})
		ui.Column().Key("pr-fields").Style(style.Radius(8), style.BorderWidth(1), style.BorderColor(border), style.Padding(8, 14), style.Gap(2)).Children(func() {
			for i := range 2 {
				ui.Row().Key(i).Style(style.Gap(12), style.Align(style.Center), style.MinHeight(26)).Children(func() {
					a.shapeOf(ui.Box().Style(style.Width(60), style.Height(7)), 3.5, 4, shown).Style(style.Margin(0, 24, 0, 0))
					a.shapeOf(ui.Box().Style(style.Width(issueMetaAvatar), style.Height(issueMetaAvatar)), issueMetaAvatar/2, 4, shown)
					a.shapeOf(ui.Box().Style(style.Width(float32(72-i*20)), style.Height(8)), 4, 4, shown)
				})
			}
		})
		a.issueCardShape("pr-body", []float32{92, 84, 48}, 5, shown)
		a.issueCardShape("pr-comment", []float32{36}, 6, shown)
	})
}

// prRowsShapes are the shapes of n rows of a list of a pull request's
// tab, each height tall, with a mark of size, a line of text and, with
// under, another under it, in the bordered box of the list.
func (a *app) prRowsShapes(v *diffView, key string, n int, height, size float32, under, shown bool) {
	p := a.pal
	border := p.border.Alpha(0)
	if shown {
		border = p.border
	}
	ui.Column().Key(key).Style(style.Radius(8), style.BorderWidth(1), style.BorderColor(border), style.Overflow(style.Clip)).Label(locales.GhReadingIssue(v.name())).Children(func() {
		for i := range n {
			row := ui.Row().Key(i).Style(style.Width(style.Fill), style.Height(height), style.Padding(0, 12), style.Gap(10), style.Align(style.Center))
			if i > 0 {
				row.Style(style.BorderWidth(1, 0, 0, 0)).Style(style.BorderColor(border))
			}
			w := shapeWidths[i%len(shapeWidths)]
			row.Children(func() {
				a.shapeOf(ui.Box().Style(style.Width(size), style.Height(size)).Style(style.NoShrink(true)), size/2, i, shown)
				ui.Column().Style(style.Gap(2), style.Grow(1), style.MinWidth(0)).Children(func() {
					a.shapeText(13, 0, w, 8, i, shown)
					if under {
						a.shapeText(11.5, 0, w*0.6, 6, i, shown)
					}
				})
			})
		}
	})
}

// countComments is how many of events are comments, not reviews.
func countComments(events []git.PREvent) int {
	n := 0
	for _, e := range events {
		if e.Review == "" {
			n++
		}
	}
	return n
}

// prReviewEvent is a review in a pull request's conversation: who
// reviewed it and how, and what they said, if anything.
func (a *app) prReviewEvent(key string, pv *git.PRView, e git.PREvent, blocks []markdownBlock, now time.Time) {
	p := a.pal
	icon, col, word := prReviewLook(p, e.Review)
	ui.Row().Key(key+":line").Style(style.Gap(8), style.Align(style.Center), style.Padding(0, 4)).Children(func() {
		ui.Row().Style(style.Width(24), style.Height(24)).Style(style.Radius(12), style.Justify(style.Center), style.Align(style.Center), style.Background(col.Alpha(0.14)), style.NoShrink(true)).
			Children(func() {
				ui.Icon(icon).Style(style.FontSize(12), style.TextColor(col))
			})
		name := e.Author
		if name == "" {
			name = locales.GhGhost()
		}
		a.ghAvatar(name, pv.Avatars[name], issueMetaAvatar, now)
		ui.Text(locales.PrReviewedBy(name, word)).Style(style.FontSize(12.5), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		ui.Text(ago(e.Created, now)).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.NoShrink(true)).Tooltip(dateTime(e.Created.Local()))
	})
	if strings.TrimSpace(e.Body) != "" {
		a.issueCard(key, e.Author, pv.Avatars[e.Author], e.Created, e.URL, blocks, now)
	}
}

// prReviewLook is the icon, color and word of a review's state.
func prReviewLook(p *palette, state string) (*ui.SVG, style.Color, string) {
	switch state {
	case "APPROVED":
		return iconCheck, p.addedFg, locales.PrReviewApproved()
	case "CHANGES_REQUESTED":
		return iconTriangleAlert, p.dangerFg, locales.PrReviewChanges()
	case "DISMISSED":
		return iconMinus, p.muted, locales.PrReviewDismissed()
	case "REQUESTED":
		return iconClock, p.modifiedFg, locales.PrReviewRequested()
	}
	return iconComment, p.muted, locales.PrReviewCommented()
}

// prMergeBox says, atop an open pull request's conversation, whether it
// can merge and, when not, what it waits for, tinted as that is: green
// once it can, red while it conflicts or a check failed, amber while it
// waits. A failed check's jobs run again from here.
func (a *app) prMergeBox(v *diffView) {
	p := a.pal
	pr := v.commit.pr
	pv := pr.view
	var failed, running []string
	for _, ch := range pr.checks {
		switch ch.Bucket {
		case "fail":
			failed = append(failed, ch.Title())
		case "pending":
			running = append(running, ch.Title())
		}
	}
	key, col, icon := "waiting", p.modifiedFg, iconClock
	title, hint := locales.PrNotReady(), ""
	switch {
	case pv.Draft:
		key, col, icon, title, hint = "draft", p.muted, iconPullRequestDraft, locales.PrIsDraft(), locales.PrIsDraftHint()
	case pv.Mergeable == "CONFLICTING":
		key, col, icon, title, hint = "conflicts", p.dangerFg, iconTriangleAlert, locales.PrConflicts(pv.BaseRef), locales.PrConflictsHint(pv.HeadRef)
	case len(failed) > 0:
		key, col, icon, title, hint = "failed", p.dangerFg, iconX, locales.PrChecksFailed(len(failed)), strings.Join(failed, ", ")
	case pv.Review == "CHANGES_REQUESTED":
		key, col, icon, title, hint = "changes", p.dangerFg, iconTriangleAlert, locales.PrChangesRequested(), ""
	case len(running) > 0:
		key, col, icon, title, hint = "running", p.modifiedFg, iconClock, locales.PrChecksPending(len(running)), strings.Join(running, ", ")
	case pv.Review == "REVIEW_REQUIRED":
		key, col, icon, title, hint = "review", p.modifiedFg, iconClock, locales.PrReviewRequired(), ""
	case pv.MergeState == "BEHIND":
		key, col, icon, title, hint = "behind", p.modifiedFg, iconArrowDown, locales.PrBehind(pv.BaseRef), ""
	case pv.MergeState == "BLOCKED":
		key, col, icon, title, hint = "blocked", p.modifiedFg, iconLock, locales.PrBlocked(), ""
	case pv.Mergeable == "MERGEABLE":
		key, col, icon, title, hint = "ready", p.addedFg, iconCheck, locales.PrReady(), locales.PrReadyHint(pv.BaseRef)
	case pv.Mergeable == "UNKNOWN":
		key, col, icon, title, hint = "checking", p.muted, iconClock, locales.PrCheckingMerge(), ""
	}
	ui.Row().Key("pr-merge-box").Style(style.Gap(10), style.Align(style.Center), style.Padding(10, 12), style.Radius(8), style.Background(col.Alpha(0.08)), style.BorderWidth(1), style.BorderColor(col.Alpha(0.3))).Style(hoverFade).Children(func() {
		ui.Row().Key(key).Style(style.Width(28), style.Height(28)).Style(style.Radius(14), style.Justify(style.Center), style.Align(style.Center), style.Background(col.Alpha(0.16)), style.NoShrink(true)).
			Children(func() {
				ui.Icon(icon).Style(style.FontSize(14), style.TextColor(col))
			})
		ui.Column().Style(style.Gap(2), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
			ui.Text(title).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			if hint != "" {
				ui.Text(hint).Style(style.FontSize(12), style.TextColor(p.muted), style.MaxLines(2)).Tooltip(hint)
			}
		})
		if key == "failed" {
			ui.Button(locales.PrRerunFailed()).Key("pr-rerun").Disabled(pr.acting != "").Style(style.NoShrink(true)).OnClick(func() {
				a.post(func() { a.rerunFailed(v) })
			})
			ui.Button(locales.PrSeeChecks()).Key("pr-see-checks").Style(style.NoShrink(true)).OnClick(func() {
				a.post(func() { a.setPRPage(v, prChecks) })
			})
		}
	})
}

// prFields are the people and the rest of a pull request: its reviewers
// by their reviews, who it is assigned to, its labels and milestone, and
// the issues it closes.
func (a *app) prFields(v *diffView, now time.Time) {
	p := a.pal
	pv := v.commit.pr.view
	row := func(key, label string, fn func()) {
		ui.Row().Key(key).Style(style.Gap(12), style.Align(style.Center), style.MinHeight(26)).Children(func() {
			ui.Text(label).Style(style.FontSize(12), style.TextColor(p.muted), style.Width(84), style.NoShrink(true), style.SingleLine(true))
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Wrap(true), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(fn)
		})
	}
	none := func() {
		ui.Text("—").Style(style.FontSize(12.5), style.TextColor(p.faint))
	}
	ui.Column().Key("pr-fields").Style(style.Radius(8), style.BorderWidth(1), style.BorderColor(p.border), style.Padding(8, 14), style.Gap(2)).Children(func() {
		row("reviewers", locales.PrReviewers(), func() {
			if len(pv.Reviewers) == 0 {
				none()
			}
			for _, r := range pv.Reviewers {
				icon, col, word := prReviewLook(p, r.State)
				ui.Row().Key(r.Login).Style(style.Height(22), style.Gap(5), style.Padding(0, 8, 0, 3), style.Radius(11), style.Align(style.Center), style.Background(p.text.Alpha(0.05))).
					Tooltip(locales.PrReviewerTip(r.Login, word)).Children(func() {
					if r.Team {
						ui.Icon(iconHash).Style(style.FontSize(12), style.TextColor(p.muted))
					} else {
						a.ghAvatar(r.Login, pv.Avatars[r.Login], 16, now)
					}
					ui.Text(r.Login).Style(style.FontSize(12), style.TextColor(p.text), style.SingleLine(true))
					ui.Icon(icon).Style(style.FontSize(11), style.TextColor(col))
				})
			}
		})
		row("assignees", locales.PrAssignees(), func() {
			if len(pv.Assignees) == 0 {
				none()
			}
			for _, as := range pv.Assignees {
				ui.Row().Key(as).Style(style.Gap(5), style.Align(style.Center)).Children(func() {
					a.ghAvatar(as, pv.Avatars[as], 16, now)
					ui.Text(as).Style(style.FontSize(12), style.TextColor(p.text), style.SingleLine(true))
				})
			}
		})
		if len(pv.Labels) > 0 {
			row("labels", locales.PrLabels(), func() {
				for _, l := range pv.Labels {
					a.ghLabel(l, 10.5)
				}
			})
		}
		if pv.Milestone != "" {
			row("milestone", locales.PrMilestone(), func() {
				ui.Text(pv.Milestone).Style(style.FontSize(12.5), style.TextColor(p.text), style.SingleLine(true))
			})
		}
		if len(pv.Linked) > 0 {
			ctx := a.diffContext(v)
			row("linked", locales.PrCloses(), func() {
				for _, l := range pv.Linked {
					n := l.Number
					b := ui.ButtonBase().Key("linked:"+strconv.Itoa(n)).Style(style.Height(22), style.Padding(0, 6), style.Gap(5), style.Radius(5), style.Align(style.Center)).
						Label(l.Title).Tooltip(l.Title)
					b.Style(style.Hover(style.Background(p.hover)))
					b.Style(hoverFade)
					b.Children(func() {
						ui.Icon(iconIssue).Style(style.FontSize(12), style.TextColor(p.addedFg))
						ui.Text("#"+strconv.Itoa(n)+" "+l.Title).Style(style.FontSize(12), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
					})
					b.OnClick(func() {
						a.post(func() { a.openIssue(ctx, n, true) })
					})
				}
			})
		}
	})
}

// prComposer is the box to comment on a pull request, or, while a review
// is being written, to say what the review says: ⌘↵ sends it.
func (a *app) prComposer(v *diffView) {
	p := a.pal
	pr := v.commit.pr
	ui.Column().Key("pr-composer").Style(style.Gap(8), style.Margin(6, 0, 0, 0)).Children(func() {
		placeholder := locales.GhCommentPlaceholder()
		switch pr.reviewing {
		case "request-changes":
			placeholder = locales.PrRequestChangesPlaceholder()
		case "comment":
			placeholder = locales.PrReviewPlaceholder()
		}
		tin := ui.TextArea(bound(&pr.comment)).Lines(3, 14).Placeholder(placeholder)
		in := a.textKeys(tin.Element.Key("pr-composer-text")).Style(style.FontSize(13), style.Padding(8, 10)).Label(locales.GhCommentLabel())
		if pr.focusComposer {
			in.AutoFocus()
			pr.focusComposer = false
		}
		if pr.sending {
			in.ReadOnly(true)
		}
		empty := strings.TrimSpace(pr.comment) == ""
		sendComment := func() {
			if strings.TrimSpace(pr.comment) != "" && !pr.sending {
				if pr.reviewing != "" {
					event, body := pr.reviewing, strings.TrimSpace(pr.comment)
					a.post(func() { a.reviewPR(v, event, body) })
				} else {
					a.post(func() { a.commentPR(v) })
				}
			}
		}
		in.OnShortcut(ui.Cmd, ui.KeyEnter, sendComment)
		in.OnShortcut(0, ui.KeyEscape, func() {
			if pr.reviewing != "" {
				a.post(func() { pr.reviewing = "" })
			}
		})
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(locales.GhMarkdownHint()).Style(style.FontSize(11.5), style.TextColor(p.faint), style.Grow(1), style.Shrink(1), style.MinWidth(0))
			if pr.reviewing != "" {
				ui.Button(locales.ButtonCancel()).Key("pr-review-cancel").OnClick(func() {
					a.post(func() { pr.reviewing = "" })
				})
				label := locales.PrRequestChanges()
				if pr.reviewing == "comment" {
					label = locales.PrSubmitReview()
				}
				ui.PrimaryButton(label).Key("pr-review-send").Disabled(empty || pr.sending).OnClick(sendComment)
				return
			}
			ui.PrimaryButton(locales.GhComment()).Key("pr-comment").Disabled(empty || pr.sending).OnClick(sendComment)
		})
	})
}

// startReview has the box of the conversation write a review that needs
// words: one that requests changes, or comments.
func (a *app) startReview(v *diffView, event string) {
	pr := v.commit.pr
	pr.reviewing, pr.focusComposer = event, true
	a.setPRPage(v, prConversation)
}

// prAct runs an action on the pull request of a tab in the background:
// it shows busy meanwhile, then says it is done, or why it failed, and
// reads the pull request again. then runs once it ends, told how it
// went. It reports whether the action started.
func (a *app) prAct(v *diffView, name, done string, fn func(r *git.Repo) error, then func(err error)) bool {
	pr := v.commit.pr
	ctx := a.diffContext(v)
	r := ctx.git.repo
	if r == nil || pr.acting != "" {
		return false
	}
	if !a.online() {
		a.fail("%s", locales.NotConnectedTo(a.conn.Host))
		return false
	}
	pr.acting = name
	bg.Go(func() {
		defer recoverCrash()
		err := fn(r)
		a.post(func() {
			pr.acting = ""
			if then != nil {
				then(err)
			}
			if err != nil {
				a.fail("%s", locales.PrActionFailed(name, ghMessage(err)))
				return
			}
			if done != "" {
				a.tell(note{message: done})
			}
			a.readPRView(v)
			ctx.git.prPoll.Expire()
			ctx.refreshGitHubNow()
		})
	})
	return true
}

// commentPR sends the comment written in a pull request's conversation.
func (a *app) commentPR(v *diffView) {
	pr := v.commit.pr
	body, n := strings.TrimSpace(pr.comment), pr.number
	if body == "" {
		return
	}
	// What was written stays, to send again, unless it went.
	pr.sending = a.prAct(v, locales.GhComment(), locales.GhCommented("#"+strconv.Itoa(n)), func(r *git.Repo) error {
		return r.CommentPR(n, body)
	}, func(err error) {
		pr.sending = false
		if err == nil {
			pr.comment = ""
		}
	})
}

// reviewPR reviews a pull request: approves it, requests changes or
// comments, with body.
func (a *app) reviewPR(v *diffView, event, body string) {
	pr := v.commit.pr
	n := pr.number
	done := locales.PrApproved()
	switch event {
	case "request-changes":
		done = locales.PrChangesRequested()
	case "comment":
		done = locales.PrReviewSent()
	}
	pr.sending = a.prAct(v, locales.PrReview(), done+" · #"+strconv.Itoa(n), func(r *git.Repo) error {
		return r.ReviewPR(n, event, body)
	}, func(err error) {
		pr.sending = false
		if err != nil {
			return
		}
		if body != "" {
			pr.comment = ""
		}
		pr.reviewing = ""
	}) && body != ""
}

// mergePR merges a pull request by method, deleting its branch on GitHub
// as the settings say.
func (a *app) mergePR(v *diffView, method string) {
	pr := v.commit.pr
	pv := pr.view
	if pv == nil {
		return
	}
	del := a.settings.PRDeleteBranch
	a.prAct(v, locales.PrMerge(), locales.PrMerged()+" · #"+strconv.Itoa(pr.number), func(r *git.Repo) error {
		return r.MergePR(pv, method, del)
	}, nil)
}

// closePR closes a pull request, or opens it again.
func (a *app) closePR(v *diffView, reopen bool) {
	n := v.commit.pr.number
	name, done := locales.PrClosePR(), locales.PrClosed()
	if reopen {
		name, done = locales.PrReopenPR(), locales.PrOpen()
	}
	a.prAct(v, name, done+" · #"+strconv.Itoa(n), func(r *git.Repo) error { return r.ClosePR(n, reopen) }, nil)
}

// readyPR marks a pull request ready for review, or a draft again.
func (a *app) readyPR(v *diffView, draft bool) {
	n := v.commit.pr.number
	name, done := locales.PrMarkReady(), locales.PrMarkedReady()
	if draft {
		name, done = locales.PrMarkDraft(), locales.PrMarkedDraft()
	}
	a.prAct(v, name, done, func(r *git.Repo) error { return r.ReadyPR(n, draft) }, nil)
}

// rerunFailed runs the failed jobs of a pull request's checks again.
func (a *app) rerunFailed(v *diffView) {
	pr := v.commit.pr
	var jobs []git.Check
	for _, ch := range pr.checks {
		if checkFailed(ch) {
			jobs = append(jobs, ch)
		}
	}
	if len(jobs) == 0 {
		return
	}
	a.prAct(v, locales.PrRerunFailed(), locales.PrRerunning(len(jobs)), func(r *git.Repo) error {
		var errs []error
		for _, ch := range jobs {
			errs = append(errs, r.RerunJob(ch))
		}
		return errors.Join(errs...)
	}, nil)
}

// prCommitsUI is the page of a pull request's commits, the oldest first,
// as GitHub lists them; each opens its changes.
func (a *app) prCommitsUI(v *diffView, now time.Time, shown bool) {
	p := a.pal
	pr := v.commit.pr
	pv := pr.view
	switch {
	case pv == nil && pr.viewErr != "":
		ui.Text(pr.viewErr).Style(style.FontSize(13), style.TextColor(p.muted))
		return
	case pv == nil:
		a.prRowsShapes(v, "pr-commits-shapes", 3, 44, 20, true, shown)
		return
	case len(pv.Commits) == 0:
		ui.Text(locales.PrNoCommits()).Style(style.FontSize(13), style.TextColor(p.muted))
		return
	}
	if more := pv.AllCommits - len(pv.Commits); more > 0 {
		ui.Text(locales.PrEarlierCommits(more)).Style(style.FontSize(12), style.TextColor(p.muted))
	}
	ui.Column().Key("pr-commit-list").Style(style.Radius(8), style.BorderWidth(1), style.BorderColor(p.border), style.Overflow(style.Clip)).Children(func() {
		for i, cm := range pv.Commits {
			b := ui.ButtonBase().Key("commit:"+cm.Hash).Style(style.Width(style.Fill), style.Height(44), style.Padding(0, 12), style.Gap(10), style.Align(style.Center)).Label(cm.Subject)
			if i > 0 {
				b.Style(style.BorderWidth(1, 0, 0, 0)).Style(style.BorderColor(p.border))
			}
			b.Style(style.Hover(style.Background(p.hover)))
			b.Style(hoverFade)
			b.Children(func() {
				login := cm.Login
				if login == "" {
					login = cm.Author
				}
				a.ghAvatar(login, pv.Avatars[cm.Login], 20, now)
				ui.Column().Style(style.Gap(2), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
					ui.Text(cm.Subject).Style(style.FontSize(13), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
					ui.Text(locales.PrCommitBy(cm.Author, ago(cm.Date, now))).Style(style.FontSize(11.5), style.TextColor(p.muted), style.SingleLine(true))
				})
				ui.Text(git.ShortHash(cm.Hash)).Style(style.Font(a.font.family), style.FontSize(11.5), style.TextColor(p.accent), style.Padding(1, 6), style.Radius(5), style.Background(p.accent.Alpha(0.1)), style.SingleLine(true), style.NoShrink(true))
			})
			b.ContextMenu(func(m *ui.Menu) {
				m.Item(locales.PrOpenCommit()).OnClick(func() {
					a.post(func() { a.showCommit(git.Commit{Hash: cm.Hash}, true, v.repoRoot) })
				})
				m.Item(locales.CopyCommitHash()).OnClick(func() {
					a.post(func() { a.copyCommitHash(cm.Hash) })
				})
			})
			b.OnClick(func() {
				hash := cm.Hash
				a.post(func() { a.showCommit(git.Commit{Hash: hash}, true, v.repoRoot) })
			})
		}
	})
}

// prChecksPageUI is the page of a pull request's checks: those failed
// first, each with what can be done to it.
func (a *app) prChecksPageUI(v *diffView, shown bool) {
	p := a.pal
	pr := v.commit.pr
	ctx := a.diffContext(v)
	switch {
	case !pr.checksOK && pr.viewing:
		a.prRowsShapes(v, "pr-checks-shapes", 3, 38, 14, false, shown)
		return
	case !pr.checksOK:
		ui.Text(locales.PrChecksUnread()).Style(style.FontSize(13), style.TextColor(p.muted))
		return
	case len(pr.checks) == 0:
		ui.Text(locales.ChecksNone()).Style(style.FontSize(13), style.TextColor(p.muted))
		return
	}
	var passed, failed, running int
	for _, ch := range pr.checks {
		switch ch.Bucket {
		case "pass":
			passed++
		case "fail":
			failed++
		case "pending":
			running++
		}
	}
	ui.Row().Key("pr-checks-sum").Style(style.Gap(12), style.Align(style.Center)).Children(func() {
		count := func(n int, s string, col style.Color) {
			if n > 0 {
				ui.Text(s).Style(style.FontSize(12.5), style.TextColor(col), style.FontFeatures("tnum"), style.SingleLine(true))
			}
		}
		count(failed, locales.PrChecksFailed(failed), p.dangerFg)
		count(running, locales.PrChecksPending(running), p.modifiedFg)
		count(passed, locales.PrChecksPassed(passed), p.addedFg)
		ui.Spacer()
		if failed > 0 {
			ui.Button(locales.PrRerunFailed()).Key("pr-rerun-all").Disabled(pr.acting != "").OnClick(func() {
				a.post(func() { a.rerunFailed(v) })
			})
		}
	})
	where := "pull request #" + strconv.Itoa(pr.number)
	ui.Column().Key("pr-check-list").Style(style.Radius(8), style.BorderWidth(1), style.BorderColor(p.border), style.Overflow(style.Clip)).Children(func() {
		for i, ch := range a.sortedChecks(pr.checks) {
			row := ui.Row().Key("check:"+ch.Link+":"+ch.Name).Style(style.Width(style.Fill), style.Height(38), style.Padding(0, 12), style.Gap(10), style.Align(style.Center)).Label(ch.Title())
			if i > 0 {
				row.Style(style.BorderWidth(1, 0, 0, 0)).Style(style.BorderColor(p.border))
			}
			row.Style(style.Hover(style.Background(p.hover)))
			row.Style(hoverFade)
			row.Children(func() {
				icon, col := checkIcon(p, ch)
				ui.Icon(icon).Style(style.FontSize(14), style.TextColor(col))
				ui.Text(ch.Title()).Style(style.FontSize(13), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				ui.Text(ch.Description).Style(style.FontSize(12), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1), style.Grow(1), style.MinWidth(0))
				if checkFailed(ch) {
					a.smallButton(iconSend, locales.ChecksSend(), func() {
						a.post(func() { ctx.sendCheckLog(ch, where, false) })
					})
					a.smallButton(iconCopy, locales.ChecksCopyLog(), func() {
						a.post(func() { ctx.sendCheckLog(ch, where, true) })
					})
					a.smallButton(iconRefresh, locales.ChecksRerun(), func() {
						a.post(func() { ctx.rerunCheck(ch, ""); a.readPRViewSoon(v) })
					})
				}
				if ch.Link != "" {
					a.smallButton(iconExternal, locales.PrOpenOnGitHub(), func() {
						a.services.OpenURL(ch.Link)
					})
				}
			})
		}
	})
}

// sortedChecks are checks those failed first, then those running, then
// the rest, each kind in the order gh gave.
func (a *app) sortedChecks(checks []git.Check) []git.Check {
	rank := func(ch git.Check) int {
		switch ch.Bucket {
		case "fail":
			return 0
		case "pending":
			return 1
		case "cancel":
			return 2
		}
		return 3
	}
	out := make([]git.Check, 0, len(checks))
	for r := range 4 {
		for _, ch := range checks {
			if rank(ch) == r {
				out = append(out, ch)
			}
		}
	}
	return out
}

// readPRViewSoon reads the pull request of a tab again on its next poll,
// as a job runs again.
func (a *app) readPRViewSoon(v *diffView) {
	v.commit.pr.viewAt = time.Time{}
	v.commit.pr.viewAsked = time.Time{}
}

// prChangesUI is the page of a pull request's changes: its toolbar over
// the diff, or the shapes of it while its commits are read, or why they
// could not be.
func (a *app) prChangesUI(v *diffView, shown bool) {
	pr := v.commit.pr
	if v.commit.pending() {
		ui.ScrollView().Key("pr-scroll").Style(style.Grow(1)).Children(func() {
			if pr.openErr == "" {
				a.prSkeleton(locales.GhReadingIssue(v.name()), shown)
				return
			}
			ui.Column().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(24, 24, 48, 24)).Children(func() {
				a.githubCard("pr-open-failed", iconTriangleAlert, locales.GhIssueFailed(v.name()), pr.openErr, time.Time{}, func() {
					ui.PrimaryButton(locales.GhRetry()).OnClick(func() {
						n, threads := pr.number, pr.threads
						a.post(func() { a.diffContext(v).openPullRequestWith(n, prSamePage, threads, false, "") })
					})
				})
			})
		})
		return
	}
	a.prChangesBar(v)
	ui.Box().Key("pr-diff-body").Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() { a.diffBodyUI(v) })
}

// prChangesBar is the line over a pull request's diff: the commits it
// shows, how much changed, how many files are viewed, its threads, and
// whether its head moved since.
func (a *app) prChangesBar(v *diffView) {
	p := a.pal
	pr := v.commit.pr
	cm := v.commit
	added, removed := 0, 0
	if pv := pr.view; pv != nil && pv.HeadOid == cm.hash {
		added, removed = pv.Additions, pv.Deletions
	}
	ui.Row().Key("pr-changes-bar").Style(style.Width(style.Fill), style.Height(32), style.Padding(0, 16), style.Gap(10), style.Align(style.Center), style.BorderColor(p.border), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		hash := func(h string) {
			b := ui.ButtonBase().Key("bar-hash:"+h).Style(style.Height(18), style.Padding(0, 6), style.Radius(5), style.Align(style.Center), style.Background(p.accent.Alpha(0.1)), style.NoShrink(true)).Label(locales.CopyCommitHash()).Tooltip(locales.CopyCommitHash())
			b.Style(style.Hover(style.Background(p.accent.Alpha(0.2))))
			b.Style(hoverFade)
			b.Children(func() {
				ui.Text(git.ShortHash(h)).Style(style.Font(a.font.family), style.FontSize(11.5), style.TextColor(p.accent), style.SingleLine(true))
			})
			b.OnClick(func() {
				a.post(func() { a.copyCommitHash(h) })
			})
		}
		hash(cm.from)
		ui.Text("→").Style(style.FontSize(12), style.TextColor(p.muted), style.NoShrink(true))
		hash(cm.hash)
		ui.Text(locales.CardFilesChanged(len(v.files))).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.NoShrink(true))
		if added+removed > 0 {
			ui.Text("+"+strconv.Itoa(added)).Style(style.FontSize(12), style.TextColor(p.addedFg), style.FontFeatures("tnum"), style.SingleLine(true), style.NoShrink(true))
			ui.Text("−"+strconv.Itoa(removed)).Style(style.FontSize(12), style.TextColor(p.dangerFg), style.FontFeatures("tnum"), style.SingleLine(true), style.NoShrink(true))
		}
		if pr.err != "" {
			ui.Text(pr.err).Style(style.FontSize(12), style.TextColor(p.dangerFg), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		}
		ui.Spacer()
		if pr.newer {
			ui.Text(locales.PrUpdated()).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(p.modifiedFg), style.SingleLine(true), style.NoShrink(true))
			ui.Button(locales.PrReload()).Key("pr-reload").Style(style.NoShrink(true)).OnClick(func() {
				a.post(func() { a.reloadPR(v) })
			})
		}
		if open, resolved := prThreadCounts(pr.ghThreads); open+resolved > 0 {
			label := locales.PrThreadsOpen(open)
			b := ui.ButtonBase().Key("pr-threads").Style(style.Height(22), style.Padding(0, 8), style.Gap(5), style.Radius(5), style.Align(style.Center), style.NoShrink(true)).
				Label(label).Tooltip(locales.PrThreadsTip(strconv.Itoa(open), strconv.Itoa(resolved)))
			b.Style(style.When(pr.showResolved, style.Of(style.Background(p.hover))), style.Hover(style.Background(p.hover)))
			b.Style(hoverFade)
			b.Children(func() {
				ui.Icon(iconComment).Style(style.FontSize(12), style.TextColor(p.muted))
				ui.Text(label).Style(style.FontSize(12), style.TextColor(p.text), style.SingleLine(true))
			})
			b.Menu(func(m *ui.Menu) {
				m.Item(locales.PrShowResolved()).Checked(pr.showResolved).Disabled(resolved == 0).OnClick(func() {
					a.post(func() { pr.showResolved = !pr.showResolved; pr.threadGen++; v.changed() })
				})
				ctx, n := a.diffContext(v), pr.number
				m.Item(locales.GhAddressReview()).Disabled(open == 0).OnClick(func() {
					a.post(func() { a.openPRWithThreads(ctx, n) })
				})
			})
		}
		if pr.viewedOK && len(v.files) > 0 {
			ui.Text(locales.PrViewedCount(strconv.Itoa(v.viewedCount()), strconv.Itoa(len(v.files)))).Style(style.FontSize(12), style.TextColor(p.muted), style.FontFeatures("tnum"), style.SingleLine(true), style.NoShrink(true))
		}
	})
}

// prThreadCounts counts the review threads not resolved, and those
// resolved.
func prThreadCounts(ths []git.GHThread) (open, resolved int) {
	for _, th := range ths {
		if th.Resolved {
			resolved++
		} else {
			open++
		}
	}
	return open, resolved
}
