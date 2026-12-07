package main

import (
	"errors"
	"fmt"
	"slices"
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

// How often the GitHub view asks GitHub again: while it shows, and sooner
// while checks of a pull request listed run, or once GitHub did not answer
// in time; seldom while it is hidden, for the count on its switch; and
// seldom once gh could not tell.
const (
	ghShownEvery   = 60 * time.Second
	ghPendingEvery = 30 * time.Second
	ghHiddenEvery  = 5 * time.Minute
	ghOffEvery     = 10 * time.Minute
)

// ghGetCLI is where the GitHub CLI is to be had.
const ghGetCLI = "https://cli.github.com"

// githubState is what a work tree has of GitHub: its remotes there, and
// the issues and pull requests open, as GitHub last told.
type githubState struct {
	// remotes are its remotes on GitHub, read as remotesOf names the
	// remotes read with the status; readingRemotes while they are read.
	remotes        []git.GitHubRemote
	remotesOf      string
	readingRemotes bool
	// overview is what GitHub told of overviewOf, nil until it told;
	// problem and err why it could not tell last, poll asks again, gen
	// counts the refreshes asked for and answered those GitHub answered.
	// loading is set while it is asked; loadingAt is when the view first
	// showed it so, zero until it did.
	overview   *git.GHOverview
	overviewOf *git.Repo
	problem    git.GHProblem
	err        string
	poll       bg.Poller[ghAsked]
	gen        int
	answered   int
	loading    bool
	loadingAt  time.Time
	// failedAgain is when a refresh asked for, as the view showed GitHub
	// had failed, failed again, for its icon to shake its head: the words
	// may say what they said, and the click still answers.
	failedAgain time.Time
}

// refreshing reports whether a refresh the person asked for, by Refresh or
// Retry, is yet to be answered: the view says so, where it keeps quiet as
// it asks again on its own.
func (g *githubState) refreshing() bool { return g.answered < g.gen }

// ghAsked is what GitHub was asked of: a work tree, as of its refs'
// changes and the refreshes asked for.
type ghAsked struct {
	repo      *git.Repo
	refs, gen int
}

// githubPanel is the GitHub view of the sidebar: its query, its list and
// the row chosen, and the sections folded.
type githubPanel struct {
	query string
	input ui.Element
	list  listState
	// frameCtx, frameO and frameRows are the repository, its overview and
	// the rows the frame shows; queryKeys says the query has the
	// keyboard, and foot that a line floats at the list's foot.
	frameCtx  *gitContext
	frameO    *git.GHOverview
	frameRows []ghRow
	queryKeys bool
	foot      bool
	row       int
	collapsed map[string]bool
	// skeleton is set while the shapes of the rows show, for the rows to
	// fade in over them from cameAt.
	skeleton bool
	cameAt   time.Time
	// made are the rows last built, of rowsOf: githubRows builds them
	// again only as the overview, the branch, the query or the sections
	// folded change. rows are those shown, with those that go among them
	// as they close their room, the first of them gone at goneEnd. words
	// are each item's, lowercased, for the query, as of wordsOf.
	made    []ghRow
	rows    []ghRow
	goneEnd time.Time
	rowsOf  ghRowsKey
	built   bool
	words   map[*git.GHItem]string
	wordsOf *git.GHOverview
	// appear opens the rows that come, as a section opens or a refresh
	// brings an item.
	appear appearing
	// rowKey is the key of the row chosen, for the choice to stay on it
	// as a refresh brings rows above it or takes them.
	rowKey string
	// selection are the items Shift and Cmd choose with the choice, by
	// their rows' keys, none for the item chosen alone; anchor is the one
	// Shift chooses from, and cursor the choice they were chosen with,
	// which, moved otherwise, lets them go. As in Sessions.
	selection      keySet[string]
	anchor, cursor string
	// scrolledAt is when the list last scrolled: its rows show no card
	// until it has rested for scmScrollQuiet.
	scrolledAt time.Time
	// glide is the choice's background on its way from the row it was on,
	// as in Sessions; hopAt is when it last went over a section's header,
	// which it does not glide over, and hopBy which way, 1 down, -1 up.
	glide choiceGlide
	hopAt time.Time
	hopBy float32
	// card is the key of the row whose card Space showed, until the choice
	// moves, or Space or Escape hides it.
	card string
	// focusList is set for the list to take the keyboard as it builds.
	focusList bool
	// synced is the number of the issue or pull request whose tab the
	// choice last went to, 0 for none.
	synced int
	// checks are the pull requests whose checks a refresh changed, by
	// number, for their icons to fade from how they were to how they are.
	checks map[int]ghChecksWere
	// firstKey is the key of the first header, which has no room above it.
	// As another header becomes first, the room above gapKey glides from
	// gapAt: shrinks, as the section above it goes, or grows, as one comes.
	firstKey string
	gapKey   string
	gapAt    time.Time
	gapGone  bool
}

// ghChecksWere is how the checks of a pull request were before a refresh
// changed them, at at.
type ghChecksWere struct {
	from git.Checks
	at   time.Time
}

// ghRowsKey is what the rows of the GitHub view are of.
type ghRowsKey struct {
	o      *git.GHOverview
	branch string
	query  string
	folded uint8
}

// ghSectionIDs are the ids of the sections of the GitHub view, in order.
var ghSectionIDs = [...]string{"branch", "review", "mine", "assigned", "issues", "prs"}

// fetchGitHubOverview asks GitHub for the overview of a work tree, which
// the tests replace.
var fetchGitHubOverview = func(r *git.Repo) (*git.GHOverview, error) { return r.GitHubOverview() }

// readGitHubRemotes lists the remotes of a work tree on GitHub, which the
// tests replace.
var readGitHubRemotes = func(r *git.Repo) ([]git.GitHubRemote, error) { return r.GitHubRemotes() }

// refreshGitHubRemotes reads in the background which remotes of the work
// tree are on GitHub, as the remotes change.
func (a *gitContext) refreshGitHubRemotes() {
	g := a.git
	if !a.live() {
		return
	}
	key := fmt.Sprintf("%p\x00%s", g.repo, strings.Join(g.remotes, "\x00"))
	if g.gh.remotesOf == key || g.gh.readingRemotes || !a.app.online() {
		return
	}
	g.gh.readingRemotes = true
	r := g.repo
	bg.Go(func() {
		defer recoverCrash()
		rs, err := readGitHubRemotes(r)
		a.app.post(func() {
			g.gh.readingRemotes = false
			if g.repo != r || errors.Is(err, remote.ErrOffline) {
				return
			}
			g.gh.remotesOf, g.gh.remotes = key, rs
			a.app.invalidate()
		})
	})
}

// githubKnown reports whether it is known yet whether the work tree is on
// GitHub.
func (a *gitContext) githubKnown() bool {
	return a.git.looked && (a.git.repo == nil || a.git.gh.remotesOf != "")
}

// onGitHub reports whether the work tree has a remote on GitHub.
func (a *gitContext) onGitHub() bool { return a.git.repo != nil && len(a.git.gh.remotes) > 0 }

// hasGitHub reports whether the sidebar has the GitHub view: the folder's
// repository is on GitHub.
func (a *app) hasGitHub() bool { return a.root != "" && a.repository().onGitHub() }

// githubShown reports whether the sidebar shows the GitHub view.
func (a *app) githubShown() bool {
	return !a.window.SidebarClosed && a.window.SidebarView == "github"
}

// showGitHub shows the GitHub view in the sidebar, with the keyboard in
// its query.
func (a *app) showGitHub() {
	if a.root == "" {
		return
	}
	a.window.SidebarClosed, a.window.SidebarView = false, "github"
	a.settings.Changed()
	a.github.input.Focus()
	a.repository().git.gh.poll.Expire()
}

// refreshGitHub asks GitHub in the background for the issues and pull
// requests open, once it is known the work tree is on GitHub: as its
// refs change, as a refresh is asked for, or as the last answer gets old;
// only while the window shows the project.
func (a *gitContext) refreshGitHub() {
	g := a.git
	a.refreshGitHubRemotes()
	if !a.live() || !a.onGitHub() || !a.app.online() || !a.app.host.shown() {
		return
	}
	r := g.repo
	key := ghAsked{r, g.refsGen, g.gh.gen}
	if !g.gh.poll.Start(key, a.ghEvery()) {
		return
	}
	if g.gh.overviewOf != r {
		g.gh.overview, g.gh.problem, g.gh.err = nil, git.GHFine, ""
	}
	g.gh.loading, g.gh.loadingAt = true, time.Time{}
	bg.Go(func() {
		defer recoverCrash()
		o, err := fetchGitHubOverview(r)
		a.app.post(func() {
			if !g.gh.poll.Done(key) || g.repo != r {
				return
			}
			asked := key.gen > g.gh.answered
			g.gh.loading, g.gh.answered = false, max(g.gh.answered, key.gen)
			switch {
			case err == nil:
				// An answer that tells what the last did keeps it, so that
				// nothing of the view is built again.
				same := g.gh.overviewOf == r && o.Same(g.gh.overview)
				if same {
					o = g.gh.overview
				}
				// The history marks the heads of the pull requests listed.
				if !same || g.prHeadsRepo != r || g.prHeadsOff {
					g.prHeads, g.prHeadsRepo, g.prHeadsOff = o.PRHeads(), r, false
				}
				g.gh.overview, g.gh.overviewOf, g.gh.problem, g.gh.err = o, r, git.GHFine, ""
				g.ghOK = true
			case errors.Is(err, remote.ErrOffline):
				// The host is away: what was read stays until it is back.
			default:
				if asked && g.gh.overviewOf == r && g.gh.problem != git.GHFine {
					g.gh.failedAgain = a.app.gitNow()
				}
				g.gh.overviewOf, g.gh.problem, g.gh.err = r, git.GitHubProblem(err), ghMessage(err)
			}
			g.gh.poll.Keep(key, a.ghEvery(), a.app.invalidate)
		})
	})
}

// ghMessage is why gh failed, without what all its failures say.
func ghMessage(err error) string {
	return strings.TrimSpace(strings.TrimPrefix(err.Error(), git.ErrNoGH.Error()+":"))
}

// ghShownError is why gh failed as the view says it: in plain words when
// GitHub did not answer in time, else as gh said it.
func (g *githubState) ghShownError() string {
	if g.problem == git.GHBusy {
		return locales.GhBusy()
	}
	return g.err
}

// ghEvery is how long the answer of GitHub is good for.
func (a *gitContext) ghEvery() time.Duration {
	g := a.git
	switch {
	case g.gh.problem == git.GHBusy:
		return ghPendingEvery
	case g.gh.problem != git.GHFine:
		return ghOffEvery
	case !a.app.githubShown():
		return ghHiddenEvery
	}
	if o := a.githubOverview(); o != nil {
		for _, it := range o.PRs {
			if it.Checks == git.ChecksPending && (it.Author == o.Viewer || it.HeadRef == a.branch()) {
				return ghPendingEvery
			}
		}
	}
	return ghShownEvery
}

// githubOverview is what GitHub last told of the work tree, nil for none.
func (a *gitContext) githubOverview() *git.GHOverview {
	g := a.git
	if g.gh.overviewOf != g.repo {
		return nil
	}
	return g.gh.overview
}

// refreshGitHubNow asks GitHub again, at once.
func (a *gitContext) refreshGitHubNow() {
	a.git.gh.gen++
	a.app.invalidate()
}

// githubCount is the count on the GitHub view's switch: the pull requests
// whose review is asked of the signed in user.
func (a *app) githubCount() int {
	o := a.repository().githubOverview()
	if o == nil {
		return 0
	}
	n := 0
	for _, it := range o.PRs {
		if it.ReviewAsked {
			n++
		}
	}
	return n
}

// ghRow is a row of the GitHub view: the header of a section, an issue or
// a pull request in it, or a note.
type ghRow struct {
	key     string
	section string
	header  bool
	first   bool // the first header, with no room above it
	title   string
	count   int
	item    *git.GHItem
	number  string // an item's, as #12
	by      string // an item's author, but the viewer's own
	avatar  string // the link of by's picture
	// again is set for a pull request whose review of the viewer is asked
	// for again; reviewers are the pictures of its reviewers but the
	// viewer, the first ghRowReviewers, moreReviewers how many more, and
	// reviewedBy their names.
	again         bool
	reviewers     []ghFace
	moreReviewers int
	reviewedBy    string
	// checks is set for a pull request's row to keep the room of the icon
	// of its checks, when any pull request listed has checks: one whose
	// checks come then moves nothing.
	checks bool
	note   string
	link   string // a note's, which a click opens
	// gone is when the row went, as a refresh took its item or its
	// section folded, while it closes its room; zero for a row that stays.
	gone time.Time
}

// ghFace is a person of a row: their login and the link of their picture.
type ghFace struct{ login, avatar string }

// ghSection is a section of the GitHub view, and the items in it.
type ghSection struct {
	id, title string
	items     []*git.GHItem
	// always is set for a section that shows with nothing in it, which
	// none says then.
	always bool
	none   string
	more   int    // how many more GitHub has than those listed
	link   string // where they are
}

// githubSections are the sections of the GitHub view: the branch's pull
// request, those whose review is asked, those of the signed in user, the
// issues assigned to them, then every issue and pull request open.
func (a *gitContext) githubSections(o *git.GHOverview) []ghSection {
	branch := a.branch()
	var this, review, mine, assigned, issues, prs []*git.GHItem
	for i := range o.PRs {
		it := &o.PRs[i]
		switch {
		case branch != "" && it.HeadRef == branch:
			this = append(this, it)
		case it.ReviewAsked:
			review = append(review, it)
		case o.Viewer != "" && it.Author == o.Viewer:
			mine = append(mine, it)
		default:
			prs = append(prs, it)
		}
	}
	for i := range o.Issues {
		it := &o.Issues[i]
		if it.AssignedTo(o.Viewer) {
			assigned = append(assigned, it)
		} else {
			issues = append(issues, it)
		}
	}
	issuesNone := locales.GhNoIssues()
	if !o.IssuesOn {
		issuesNone = locales.GhIssuesOff()
	}
	return []ghSection{
		{id: "branch", title: locales.GhThisBranch(), items: this},
		{id: "review", title: locales.GhNeedsReview(), items: review},
		{id: "mine", title: locales.GhYourPRs(), items: mine},
		{id: "assigned", title: locales.GhAssigned(), items: assigned},
		{id: "issues", title: locales.GhIssues(), items: issues, always: true, none: issuesNone,
			more: o.OpenIssues - len(o.Issues), link: o.URL + "/issues"},
		{id: "prs", title: locales.GhPRs(), items: prs, always: true, none: locales.GhNoPRs(),
			more: o.OpenPRs - len(o.PRs), link: o.URL + "/pulls"},
	}
}

// ghWords are the words of an item the query looks in, lowercased: its
// number, title, author, branch, labels and assignees.
func ghWords(it *git.GHItem) string {
	var b strings.Builder
	b.WriteString("#" + strconv.Itoa(it.Number) + " " + it.Title + " " + it.Author + " " + it.HeadRef)
	for _, l := range it.Labels {
		b.WriteString(" " + l.Name)
	}
	for _, as := range it.Assignees {
		b.WriteString(" " + as)
	}
	return strings.ToLower(b.String())
}

// ghMatch reports whether an item's words, s, have every word of the query.
func ghMatch(s string, words []string) bool {
	for _, w := range words {
		if !strings.Contains(s, strings.TrimPrefix(w, "#")) {
			return false
		}
	}
	return true
}

// githubRows are the rows of the GitHub view, of the items that match
// the query, the sections folded showing only their headers. They are
// built again only as what they are of changes, not each frame.
func (a *app) githubRows(ctx *gitContext, o *git.GHOverview, now time.Time) []ghRow {
	gp := &a.github
	key := ghRowsKey{o: o, branch: ctx.branch(), query: gp.query}
	for i, id := range ghSectionIDs {
		if gp.collapsed[id] {
			key.folded |= 1 << i
		}
	}
	if gp.built && key == gp.rowsOf {
		if !gp.goneEnd.IsZero() && !now.Before(gp.goneEnd) {
			gp.rows, gp.goneEnd = ghLeave(gp.rows, gp.made, now)
			gp.keepChoice()
		}
		return gp.rows
	}
	if old := gp.rowsOf.o; gp.built && old != nil && old != o && old.Repo == o.Repo {
		gp.noteChecks(old, o, now)
	}
	if gp.wordsOf != o {
		gp.words, gp.wordsOf = nil, o
	}
	words := strings.Fields(strings.ToLower(strings.TrimSpace(gp.query)))
	if len(words) > 0 && gp.words == nil {
		gp.words = make(map[*git.GHItem]string, len(o.PRs)+len(o.Issues))
		for i := range o.PRs {
			gp.words[&o.PRs[i]] = ghWords(&o.PRs[i])
		}
		for i := range o.Issues {
			gp.words[&o.Issues[i]] = ghWords(&o.Issues[i])
		}
	}
	anyChecks := slices.ContainsFunc(o.PRs, func(it git.GHItem) bool { return it.Checks != git.ChecksNone })
	var rows []ghRow
	for _, s := range ctx.githubSections(o) {
		var shown []*git.GHItem
		for _, it := range s.items {
			if len(words) == 0 || ghMatch(gp.words[it], words) {
				shown = append(shown, it)
			}
		}
		if len(shown) == 0 && (!s.always || len(words) > 0) {
			continue
		}
		rows = append(rows, ghRow{key: "head:" + s.id, section: s.id, header: true, first: len(rows) == 0, title: s.title, count: len(shown)})
		if gp.collapsed[s.id] {
			continue
		}
		for _, it := range shown {
			n := strconv.Itoa(it.Number)
			r := ghRow{key: s.id + ":" + n, section: s.id, item: it, number: "#" + n, checks: it.PR && anyChecks}
			if it.Author != "" && it.Author != o.Viewer {
				r.by, r.avatar = it.Author, o.Avatars[it.Author]
			}
			if it.PR {
				r.again = it.AskedAgain(o.Viewer)
				var names []string
				for _, rv := range it.Reviewers {
					if rv.Login == o.Viewer {
						continue
					}
					names = append(names, rv.Login)
					if len(r.reviewers) == ghRowReviewers {
						r.moreReviewers++
						continue
					}
					r.reviewers = append(r.reviewers, ghFace{rv.Login, o.Avatars[rv.Login]})
				}
				r.reviewedBy = strings.Join(names, ", ")
			}
			rows = append(rows, r)
		}
		switch {
		case len(shown) == 0:
			rows = append(rows, ghRow{key: s.id + ":none", section: s.id, note: s.none})
		case s.more > 0 && len(words) == 0:
			rows = append(rows, ghRow{key: s.id + ":more", section: s.id, note: locales.GhMoreOnGitHub(s.more), link: s.link})
		}
	}
	// The rows that come open their room, and those that go close it:
	// those of a section opened or folded, or an item a refresh brought or
	// took; those of another query or repository show at once.
	fresh := !gp.built || key.query != gp.rowsOf.query || gp.rowsOf.o == nil || o.Repo != gp.rowsOf.o.Repo
	gp.appear.note(len(rows), func(i int) string { return rows[i].key }, now, fresh)
	was := gp.rows
	if fresh {
		was = nil
	}
	// A row that comes back as it goes comes on from where it was.
	for _, r := range was {
		if !r.gone.IsZero() {
			gp.appear.resume(r.key, gp.ghShown(r, now), now)
		}
	}
	gp.noteFirst(gp.made, rows, now, fresh)
	gp.made, gp.rowsOf, gp.built = rows, key, true
	gp.rows, gp.goneEnd = ghLeave(was, rows, now)
	gp.keepChoice()
	return gp.rows
}

// noteFirst notes the first header of rows, which were made before: one
// that was under another becomes first as the section above it goes, and
// gives up its room above as that closes; one that was first, as a section
// comes above it, takes its room as that opens. Fresh rows take theirs at
// once.
func (gp *githubPanel) noteFirst(made, rows []ghRow, now time.Time, fresh bool) {
	first := ""
	if len(rows) > 0 {
		first = rows[0].key
	}
	was := gp.firstKey
	gp.firstKey = first
	if fresh || was == "" || first == "" || first == was {
		return
	}
	had := func(rs []ghRow, key string) bool {
		return slices.ContainsFunc(rs, func(r ghRow) bool { return r.key == key })
	}
	switch {
	case had(made, first):
		gp.gapKey, gp.gapAt, gp.gapGone = first, now, true
	case had(rows, was):
		gp.gapKey, gp.gapAt, gp.gapGone = was, now, false
	}
}

// headerGap is the room above header r at now: none for the first, else
// ghHeaderGap; gliding from one to the other as noteFirst noted, over
// motionLeave as a section goes and motionShow as one comes, while moving.
// With less motion, it is there at once.
func (gp *githubPanel) headerGap(r ghRow, now time.Time, reduce bool) (gap float32, moving bool) {
	gap = ghHeaderGap
	if r.first {
		gap = 0
	}
	if r.key != gp.gapKey || !r.gone.IsZero() || reduce {
		return gap, false
	}
	span := motionShow
	if gp.gapGone {
		span = motionLeave
	}
	since := now.Sub(gp.gapAt)
	if since < 0 || since >= span {
		return gap, false
	}
	k := ui.EaseOut(float32(since) / float32(span))
	if gp.gapGone {
		return ghHeaderGap * (1 - k), true
	}
	return ghHeaderGap * k, true
}

// keepChoice keeps the choice on its row, wherever the rows shown have it
// now; one gone leaves it where it was, for the list to settle it on the
// nearest.
func (gp *githubPanel) keepChoice() {
	if gp.rowKey == "" {
		return
	}
	for i, r := range gp.rows {
		if r.key == gp.rowKey && r.gone.IsZero() {
			gp.row = i
			return
		}
	}
}

// selectGitHubRow chooses row i of rows as a click or a key with mods
// does: with Shift, the items from the anchor to it; with Cmd, it as well
// as those chosen, or no longer; else it alone. Shift and Cmd put the
// choice there at once, rather than gliding over the rows between. Only
// an issue's or a pull request's row is chosen with others.
func (gp *githubPanel) selectGitHubRow(rows []ghRow, i int, mods ui.Modifiers) {
	if i < 0 || i >= len(rows) || rows[i].item == nil || !rows[i].gone.IsZero() {
		return
	}
	k := rows[i].key
	anchor := -1
	if gp.selection.Len() > 0 {
		for j, r := range rows {
			if r.key == gp.anchor && r.item != nil {
				anchor = j
				break
			}
		}
	}
	if anchor < 0 && gp.row >= 0 && gp.row < len(rows) && rows[gp.row].item != nil {
		anchor = gp.row
	}
	switch {
	case mods&ui.Shift != 0 && anchor >= 0:
		gp.selection.Clear()
		for j := min(anchor, i); j <= max(anchor, i); j++ {
			if rows[j].item != nil && rows[j].gone.IsZero() {
				gp.selection.Add(rows[j].key)
			}
		}
		gp.anchor = rows[anchor].key
	case mods&ui.Cmd != 0:
		if gp.selection.Len() == 0 && anchor >= 0 {
			gp.selection.Add(rows[anchor].key)
		}
		if gp.selection.Has(k) {
			gp.selection.Remove(k)
		} else {
			gp.selection.Add(k)
		}
		gp.anchor = k
	default:
		gp.selection.Clear()
		gp.anchor = k
	}
	if mods&(ui.Shift|ui.Cmd) != 0 {
		gp.glide.key = ""
	}
	gp.row, gp.rowKey, gp.cursor = i, k, k
}

// selectAllGitHub chooses every issue and pull request of rows, the
// choice staying where it is.
func (gp *githubPanel) selectAllGitHub(rows []ghRow) {
	gp.selection.Clear()
	for _, r := range rows {
		if r.item != nil && r.gone.IsZero() {
			gp.selection.Add(r.key)
		}
	}
	gp.cursor = gp.rowKey
	if gp.selection.Len() > 0 && gp.anchor == "" {
		gp.anchor = gp.rowKey
	}
}

// keepGitHubSelection lets the items chosen go as the choice moves
// otherwise than with them, and each as its row goes, as a refresh, the
// query or a section folding takes it.
func (gp *githubPanel) keepGitHubSelection(rows []ghRow) {
	if gp.selection.Len() == 0 {
		return
	}
	if gp.rowKey != gp.cursor {
		gp.selection.Clear()
		return
	}
	listed := make(map[string]bool, len(rows))
	for _, r := range rows {
		if r.item != nil && r.gone.IsZero() {
			listed[r.key] = true
		}
	}
	for k := range gp.selection.All() {
		if !listed[k] {
			gp.selection.Remove(k)
		}
	}
}

// pickedGitHubItems are the items of rows chosen with r, in their order,
// when r is one of several chosen, and else r's alone. An item two
// sections list is there once.
func (gp *githubPanel) pickedGitHubItems(rows []ghRow, r ghRow) []*git.GHItem {
	if gp.selection.Len() < 2 || !gp.selection.Has(r.key) {
		return []*git.GHItem{r.item}
	}
	var out []*git.GHItem
	type id struct {
		pr bool
		n  int
	}
	seen := map[id]bool{}
	for _, m := range rows {
		if m.item == nil || !m.gone.IsZero() || !gp.selection.Has(m.key) {
			continue
		}
		if k := (id{m.item.PR, m.item.Number}); !seen[k] {
			seen[k] = true
			out = append(out, m.item)
		}
	}
	return out
}

// ghLinks are the links of items, in their order, those with none left
// out.
func ghLinks(items []*git.GHItem) []string {
	var out []string
	for _, it := range items {
		if it.URL != "" {
			out = append(out, it.URL)
		}
	}
	return out
}

// chooseItem puts the choice on the row of item n, and reports whether
// rows have one.
func (gp *githubPanel) chooseItem(rows []ghRow, n int) bool {
	for i, r := range rows {
		if r.item != nil && r.item.Number == n && r.gone.IsZero() {
			gp.row, gp.rowKey = i, r.key
			gp.list.ScrollIntoView(i)
			return true
		}
	}
	return false
}

// shownGitHubItem is the number of the issue or pull request of ctx whose
// tab shows, 0 for none.
func (a *app) shownGitHubItem(ctx *gitContext) int {
	t := a.activeTab()
	switch {
	case t == nil || ctx.git.repo == nil:
	case t.issue != nil && t.issue.number > 0 && a.issueContext(t.issue) == ctx:
		return t.issue.number
	case t.diff != nil && t.diff.commit != nil && t.diff.commit.pr != nil && a.diffBelongs(t.diff, ctx.git.repo.Root):
		return t.diff.commit.pr.number
	}
	return 0
}

// ghLeave is rows with those of was they don't have among them as they
// go: each after the row before it that stays, gone from now unless it
// went before, and left out once gone for motionLeave. end is when the
// first of those among them is, zero for none.
func ghLeave(was, rows []ghRow, now time.Time) (out []ghRow, end time.Time) {
	if len(was) == 0 {
		return rows, time.Time{}
	}
	has := make(map[string]bool, len(rows))
	for _, r := range rows {
		has[r.key] = true
	}
	var after map[string][]ghRow
	n, prev := 0, ""
	for _, r := range was {
		if has[r.key] {
			prev = r.key
			continue
		}
		if r.gone.IsZero() {
			r.gone = now
		}
		until := r.gone.Add(motionLeave)
		if !now.Before(until) {
			continue
		}
		if end.IsZero() || until.Before(end) {
			end = until
		}
		if after == nil {
			after = map[string][]ghRow{}
		}
		after[prev] = append(after[prev], r)
		n++
	}
	if n == 0 {
		return rows, time.Time{}
	}
	out = make([]ghRow, 0, len(rows)+n)
	out = append(out, after[""]...)
	for _, r := range rows {
		out = append(out, r)
		out = append(out, after[r.key]...)
	}
	return out, end
}

// noteChecks notes the pull requests of o whose checks are other than they
// were in old, the overview before it: only a change a refresh brought,
// not a row that comes into view.
func (gp *githubPanel) noteChecks(old, o *git.GHOverview, now time.Time) {
	for n, w := range gp.checks {
		if now.Sub(w.at) >= motionShow {
			delete(gp.checks, n)
		}
	}
	was := make(map[int]git.Checks, len(old.PRs))
	for _, it := range old.PRs {
		was[it.Number] = it.Checks
	}
	for _, it := range o.PRs {
		if from, ok := was[it.Number]; ok && from != it.Checks {
			if gp.checks == nil {
				gp.checks = map[int]ghChecksWere{}
			}
			gp.checks[it.Number] = ghChecksWere{from, now}
		}
	}
}

// ghShown is how far in row r of the GitHub view is at now: from 0 to 1
// as it comes, and back to 0 as it goes.
func (gp *githubPanel) ghShown(r ghRow, now time.Time) float32 {
	if !r.gone.IsZero() {
		return 1 - ui.EaseOut(min(float32(now.Sub(r.gone))/float32(motionLeave), 1))
	}
	return gp.appear.shown(r.key, now)
}

// ghOpenShut has row r of the GitHub view, h tall, open as far as it
// shows at now: it fades, and grows or shrinks to its height, which moves
// the rows under it along; with less motion, it only fades.
func (a *app) ghOpenShut(row ui.Element, r ghRow, h float32, now time.Time) {
	c := ui.Current()
	k := a.github.ghShown(r, now)
	if k >= 1 {
		return
	}
	row.Style(ui.LiveOpacity(k))
	if !c.Preferences().ReduceMotion {
		row.Style(style.Height(h * k)).Style(style.Overflow(style.ClipY))
	}
	animationFrame()
}

// githubView is the GitHub view: the issues and pull requests open of the
// repository, in sections, with a query that finds them.
func (a *app) githubView() {
	c := ui.Current()
	gp := &a.github
	if gp.collapsed == nil {
		gp.collapsed = map[string]bool{}
	}
	ctx := a.repository()
	g := ctx.git
	o := ctx.githubOverview()
	now := c.Now()
	a.githubActivity(&g.gh, now)
	if o == nil {
		if !a.online() {
			a.githubNote(iconWifiOff, locales.NotConnectedTo(a.conn.Host), "", nil)
		}
		switch {
		case !ctx.githubKnown() || g.gh.problem == git.GHFine:
			// The query keeps its place and what is typed in it, and the
			// keyboard, as the rows are read the first time.
			gp.frameCtx, gp.frameO, gp.frameRows = ctx, nil, nil
			a.githubQuery(ctx, nil, nil)
			a.githubSkeleton()
		default:
			a.githubProblem(ctx)
		}
		return
	}
	rows := a.githubRows(ctx, o, now)
	gp.frameCtx, gp.frameO, gp.frameRows = ctx, o, rows
	// The choice follows the issue or pull request whose tab shows.
	if n := a.shownGitHubItem(ctx); n != gp.synced && (n == 0 || gp.chooseItem(rows, n)) {
		gp.synced = n
	}
	queryKeys := a.githubQuery(ctx, o, rows)
	// What was read stays, with a line at the foot of the view that says
	// why it is not read again: its host is away, or GitHub failed. It
	// floats over the list, which keeps its place as it comes and goes.
	var bar func()
	switch {
	case !a.online():
		bar = func() { a.githubBar(iconWifiOff, locales.NotConnectedTo(a.conn.Host), "", false, time.Time{}, nil) }
	case g.gh.problem != git.GHFine:
		bar = func() {
			a.githubBar(iconTriangleAlert, locales.GhStale(g.gh.ghShownError()), locales.GhRetry(), g.gh.refreshing(), g.gh.failedAgain, ctx.refreshGitHubNow)
		}
	}
	ui.Column().Key("gh-body").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		a.githubList(ctx, o, rows, now, bar != nil, queryKeys)
		if bar != nil {
			bar()
		}
	})
}

// githubActivity is the line at the head of the view that runs while a
// refresh asked for is read, once it took readingShows: one answered
// sooner, as most are, shows nothing that flickers. A refresh the view
// asks for on its own says nothing, as what it read stays meanwhile.
func (a *app) githubActivity(gh *githubState, now time.Time) {
	show := false
	if gh.loading {
		if gh.loadingAt.IsZero() {
			gh.loadingAt = now
		}
		if wait := readingShows - now.Sub(gh.loadingAt); gh.refreshing() && wait > 0 {
			frameAfter(wait)
		} else {
			show = gh.refreshing()
		}
	}
	if show {
		ui.ProgressBar(-1).Key("gh-activity").Style(style.Height(2), style.Radius(0)).Label(locales.GhReading())
	} else {
		ui.Box().Key("gh-activity").Style(style.Height(2))
	}
}

// githubQuery is the query of the view, over its list, and its keys: those
// that move the choice and run the chosen row's actions, while it has the
// keyboard, which it reports. Without rows yet, it takes only what is typed.
func (a *app) githubQuery(ctx *gitContext, o *git.GHOverview, rows []ghRow) (queryKeys bool) {
	gp := &a.github
	ui.Column().Key("gh-query-row").Style(style.Padding(0, 12, 6, 12)).Children(func() {
		in := a.searchField("gh-query", &gp.query, locales.GhFind(), &gp.input, nil, func(in *ui.TextInputElement) {
			// Copy with nothing selected in the query copies the chosen
			// row's link, as from the list.
			a.takeKeys(in.Element, placeInput, func(ev ui.InputEvent) bool {
				rows := gp.frameRows
				return ev.Kind == ui.InputCommand && ev.Text == "copy" && gp.row >= 0 && gp.row < len(rows) && a.copyGitHubRow(rows, rows[gp.row])
			})
			in.OnChange(func() { gp.row = ghFirstItem(gp.frameRows) })
			in.OnKey(func(ev ui.KeyEvent) bool {
				rows := gp.frameRows
				switch {
				case ev.Mods == 0 && ev.Key == ui.KeyEscape && gp.query != "":
					// Escape clears what is typed, as Clear Search does;
					// with nothing typed, it is left to what else takes
					// it.
					gp.query = ""
				case ev.Mods == 0 && ev.Key == ui.KeyDown:
					gp.row = ghStep(rows, gp.row, 1)
					gp.list.ScrollIntoView(gp.row)
				case ev.Mods == 0 && ev.Key == ui.KeyUp:
					gp.row = ghStep(rows, gp.row, -1)
					gp.list.ScrollIntoView(gp.row)
				case ev.Mods == 0 && ev.Key == ui.KeyEnter && gp.row >= 0 && gp.row < len(rows):
					r := rows[gp.row]
					a.post(func() { a.openGitHubRow(gp.frameCtx, r, true) })
				case gp.row >= 0 && gp.row < len(rows) && rows[gp.row].item != nil && gp.frameO != nil:
					// The keys of the chosen row's actions, as from the
					// list.
					do := a.githubKeys(gp.frameCtx, gp.frameO, rows[gp.row].item, keyIs(ev))
					if do == nil {
						return false
					}
					a.post(do)
				default:
					return false
				}
				a.invalidate()
				return true
			})
		})
		queryKeys = in.Focused()
	})
	return queryKeys
}

// keyIs reports whether ev is of the key key with the modifiers mods, as
// an element's Shortcut did.
func keyIs(ev ui.KeyEvent) func(mods ui.Modifiers, key ui.Key) bool {
	return func(mods ui.Modifiers, key ui.Key) bool { return ev.Mods == mods && ev.Key == key }
}

// githubList is the list of the GitHub view, under its query: its
// sections, items and notes, or that the repository has nothing open, or
// that nothing matches. With room kept at its foot for the line over it.
func (a *app) githubList(ctx *gitContext, o *git.GHOverview, rows []ghRow, now time.Time, foot, queryKeys bool) {
	gp := &a.github
	if len(o.PRs) == 0 && len(o.Issues) == 0 && o.OpenPRs == 0 && o.OpenIssues == 0 {
		a.githubEmpty(ctx, o)
		return
	}
	if len(rows) == 0 {
		a.githubNoMatch()
		return
	}
	// The rows that go are left out once gone, though none shows to ask
	// for a frame.
	if !gp.goneEnd.IsZero() {
		frameAfter(max(gp.goneEnd.Sub(now), 0))
	}
	if gp.skeleton {
		gp.skeleton, gp.cameAt = false, now
	}
	gp.row = ghSettle(rows, min(max(gp.row, 0), len(rows)-1), 0)
	gp.queryKeys, gp.foot = queryKeys, foot
	ui.Keep(fmt.Sprintf("gh-list-%p", gp), a.githubListView)
	gp.rowKey = ""
	if gp.row >= 0 && gp.row < len(rows) {
		gp.rowKey = rows[gp.row].key
	}
	if gp.focusList {
		gp.focusList = false
		gp.list.Focus()
	}
	gp.keepGitHubSelection(rows)
	if gp.row >= 0 && gp.row < len(rows) {
		// The list's keys and clicks move the choice after its rows are
		// built: it glides from the next frame on.
		a.ghGlide(rows, gp.row, now, ui.Current().Preferences().ReduceMotion)
	}
	// Escape hides the card first, then lets the items chosen go; the card
	// goes as the choice moves.
	if gp.card != "" && (!gp.list.FocusWithin() || gp.row < 0 || gp.row >= len(rows) || rows[gp.row].key != gp.card) {
		gp.card = ""
	}
}

// githubListView is the list of the GitHub view, made once: each row
// shows what the frame has of it.
func (a *app) githubListView() ui.Element {
	gp := &a.github
	rowOf := func(key string) (ghRow, int, bool) {
		for i, r := range gp.frameRows {
			if r.key == key {
				return r, i, true
			}
		}
		return ghRow{}, -1, false
	}
	sel := ui.NewSignal("")
	ui.Effect(func() {
		tick()
		want := ""
		if rows := gp.frameRows; gp.row >= 0 && gp.row < len(rows) {
			want = rows[gp.row].key
		}
		if want != sel.Peek() {
			sel.Set(want)
		}
	})
	// The list's keys stop at a note that only says: the choice goes on
	// past it.
	ui.Watch(sel.Get, func(key, _ string) {
		if _, i, ok := rowOf(key); ok && i != gp.row {
			was := gp.row
			gp.row = ghSettle(gp.frameRows, i, was)
			requestFrame()
		}
	})
	// The rows paint their hover themselves, as the only one under them,
	// and the choice, to glide it between them.
	themed := ui.Themed(func() *ui.Theme {
		tick()
		t := *ui.Current().Theme()
		t.Accent, t.AccentText, t.SurfaceHover = style.Transparent, a.pal.text, style.Transparent
		return &t
	}).Style(style.Background(style.Transparent), style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Direction(style.Vertical))
	themed.Children(func() {
		list := ui.List(follow(func() []ghRow { return gp.frameRows }), func(r ghRow) string { return r.key }, func(r ghRow, _ ui.ListRow) {
			live(func() {
				r, i, ok := rowOf(r.key)
				if !ok || gp.frameO == nil {
					return
				}
				c := ui.Current()
				now := c.Now()
				rows := gp.frameRows
				var choice *sessionChoice
				if i == gp.row {
					listKeys := gp.list.FocusWithin()
					loose := gp.selection.Len() > 0 && !gp.selection.Has(rows[i].key)
					choice = &sessionChoice{keyed: listKeys, held: listKeys || gp.queryKeys, loose: loose}
					choice.y, choice.there = a.ghGlide(rows, i, now, c.Preferences().ReduceMotion)
					if k, y := gp.ghHop(now); k > 0 {
						choice.y, choice.there, choice.fade = y, 1-k, k
					}
				}
				var action func()
				switch {
				case r.header:
					a.githubHeader(r, now, &action)
				case r.item != nil:
					a.githubItem(gp.frameCtx, gp.frameO, rows, i, choice, now, &action)
				default:
					a.githubNoteRow(r, choice, now, &action)
				}
			})
		}).Header(func(r ghRow) bool { return r.header }).
			RowLabel(func(r ghRow) string {
				switch {
				case r.item != nil:
					return "#" + strconv.Itoa(r.item.Number) + " " + r.item.Title
				case r.header:
					return r.title
				}
				return r.note
			}).
			Select(sel).
			Style(style.Grow(1), frameStyle(func() style.Attr {
				bottom := float32(8)
				if gp.foot {
					bottom += ghBarRoom
				}
				attrs := []style.Attr{style.Padding(0, 6, bottom, 6)}
				// The rows fade in over where the shapes of them were.
				if since := ui.Current().Now().Sub(gp.cameAt); since < motionShow {
					attrs = append(attrs, style.Opacity(ui.EaseOut(float32(since)/float32(motionShow))))
					animationFrame()
				}
				return style.Of(attrs...)
			}))
		list.Key("gh-list").FocusRing(false) // the choice rings itself
		gp.list.bind(list, list.Element)
		list.OnInput(func(ev ui.InputEvent) bool {
			if a.githubListInput(ev) {
				a.invalidate()
				return true
			}
			return false
		})
	})
	return themed
}

// githubListInput takes the input of the list of the GitHub view, and
// reports whether it did: Shift with Up, Down, Home and End choose the
// items from the anchor to the one it moves to; Enter opens the row
// chosen, Space shows its card, or hides it, as Quick Look does, and
// Escape hides it, then lets the items chosen go; the keys of the row's
// actions run them; and Copy and Select All of the Edit menu, which take
// ⌘C and ⌘A, copy the links of the items chosen and choose every item.
func (a *app) githubListInput(ev ui.InputEvent) bool {
	gp := &a.github
	rows := gp.frameRows
	in := gp.row >= 0 && gp.row < len(rows)
	switch ev.Kind {
	case ui.InputScroll:
		gp.scrolledAt = ev.Time
		return false
	case ui.InputCommand:
		switch ev.Text {
		case "selectAll":
			gp.selectAllGitHub(rows)
			return true
		case "copy":
			return in && a.copyGitHubRow(rows, rows[gp.row])
		}
		return false
	case ui.InputKeyDown:
	default:
		return false
	}
	if ev.Mods == ui.Shift && (ev.Key == ui.KeyUp || ev.Key == ui.KeyDown || ev.Key == ui.KeyHome || ev.Key == ui.KeyEnd) {
		to := ghItemStep(rows, gp.row, 1)
		switch ev.Key {
		case ui.KeyUp:
			to = ghItemStep(rows, gp.row, -1)
		case ui.KeyHome:
			to = ghItemStep(rows, -1, 1)
		case ui.KeyEnd:
			to = ghItemStep(rows, len(rows), -1)
		}
		gp.selectGitHubRow(rows, to, ui.Shift)
		gp.list.ScrollIntoView(to)
		return true
	}
	switch {
	case ev.Mods == 0 && ev.Key == ui.KeyEscape && gp.card != "":
		gp.card = ""
	case ev.Mods == 0 && ev.Key == ui.KeyEscape && gp.selection.Len() > 0:
		gp.selection.Clear()
	case !in:
		return false
	case ev.Mods == 0 && ev.Key == ui.KeyEnter:
		r := rows[gp.row]
		a.post(func() { a.openGitHubRow(gp.frameCtx, r, true) })
	case ev.Mods == 0 && ev.Key == ui.KeySpace && rows[gp.row].item != nil:
		if r := rows[gp.row]; gp.card == r.key {
			gp.card = ""
		} else {
			gp.card = r.key
		}
	case rows[gp.row].item != nil && gp.frameO != nil:
		do := a.githubKeys(gp.frameCtx, gp.frameO, rows[gp.row].item, keyIs(ui.KeyEvent{Key: ev.Key, Mods: ev.Mods}))
		if do == nil {
			return false
		}
		a.post(do)
	default:
		return false
	}
	return true
}

// githubNoMatch is the view of a query that finds nothing: what to do
// next is to clear it, which gives the keyboard back to the query.
func (a *app) githubNoMatch() {
	gp := &a.github
	a.githubCard("gh-no-match", iconSearch, locales.GhNoMatch(), "", time.Time{}, func() {
		ghPressed(ui.Button(locales.GhClearSearch()).Key("gh-clear"), func() {
			gp.query, gp.row = "", 0
			gp.input.Focus()
		})
	})
}

// githubKeys is what the keys of the chosen row's actions, as shortcut
// reports them, ask to do with it, nil for none: ⌘Enter checks a pull
// request out, or works on an issue, as the pickers' second action, and
// ⌥Enter opens it on GitHub.
func (a *app) githubKeys(ctx *gitContext, o *git.GHOverview, it *git.GHItem, shortcut func(ui.Modifiers, ui.Key) bool) func() {
	switch {
	case shortcut(ui.Cmd, ui.KeyEnter):
		if do, ok := a.githubFirstAction(ctx, o, it); ok {
			return do
		}
	case shortcut(ui.Alt, ui.KeyEnter) && it.URL != "":
		return func() { a.services.OpenURL(it.URL) }
	}
	return nil
}

// githubFirstAction is the first action of an item, which ⌘Enter runs: a
// pull request's Check Out, but on its own branch, or an issue's Work on
// Issue; false while it cannot run.
func (a *app) githubFirstAction(ctx *gitContext, o *git.GHOverview, it *git.GHItem) (func(), bool) {
	n := it.Number
	switch {
	case it.PR && it.HeadRef != ctx.branch() && ctx.git.canMutate():
		return func() { ctx.checkoutPR(n) }, true
	case !it.PR && ctx.git.canMutate() && o.DefaultBranch != "":
		return func() { a.workOnIssue(ctx, n) }, true
	}
	return nil, false
}

// ghItemStep is the row of the first issue or pull request of rows from
// i by by, i itself for none.
func ghItemStep(rows []ghRow, i, by int) int {
	for k := i + by; k >= 0 && k < len(rows); k += by {
		if rows[k].item != nil && rows[k].gone.IsZero() {
			return k
		}
	}
	return i
}

// ghStepH is how far the top of row r of the view, not a header, is from
// the next one's, for the choice to glide by.
func ghStepH(r ghRow) float32 {
	if r.item != nil {
		return ghItemH
	}
	return ghNoteH
}

// ghGlide is how far from row i the choice's background shows at now, and
// how much of the way there it went, as in Sessions: within a section; to
// another, it shows there at once.
//
// Over a header, which it would cover on its way, it comes in where it
// goes instead, fading in from a little short of it, the way it went.
// Over a row that opens or closes its room, it glides by the room it has.
func (a *app) ghGlide(rows []ghRow, i int, now time.Time, reduce bool) (y, there float32) {
	gp := &a.github
	g := &gp.glide
	from, fromKey, fromAt := g.row, g.key, g.at
	y, there = g.to(len(rows), i, func(j int) string { return rows[j].key }, func(j int) (float32, bool) {
		return ghStepH(rows[j]) * gp.ghShown(rows[j], now), !rows[j].header
	}, now, reduce)
	if fromKey != "" && fromKey != rows[i].key && y == 0 && !reduce && from >= 0 && from < len(rows) &&
		rows[from].key == fromKey && abs(from-i) <= choiceGlideSpan && now.Sub(fromAt) >= motionHover {
		lo, hi := min(from, i), max(from, i)
		if slices.ContainsFunc(rows[lo:hi], func(r ghRow) bool { return r.header }) {
			gp.hopAt, gp.hopBy = now, 1
			if i < from {
				gp.hopBy = -1
			}
		}
	}
	return y, there
}

// ghHopY is how far short of its row the choice comes in from, as it goes
// over a section's header.
const ghHopY = 6

// ghHop is how far the choice still has to come in at now after it went
// over a header, from 1 to 0, and where from.
func (gp *githubPanel) ghHop(now time.Time) (k, y float32) {
	since := now.Sub(gp.hopAt)
	if gp.hopAt.IsZero() || since < 0 || since >= motionHover {
		return 0, 0
	}
	k = 1 - ui.EaseOut(float32(since)/float32(motionHover))
	return k, -gp.hopBy * ghHopY * k
}

// ghChoosable reports whether the choice may stop at row r: an item, or a
// note that opens GitHub; not a header, a note that only says, nor a row
// that goes.
func ghChoosable(r ghRow) bool { return (r.item != nil || r.link != "") && r.gone.IsZero() }

// ghFirstItem is the first row the choice may stop at, 0 for none.
func ghFirstItem(rows []ghRow) int {
	for i, r := range rows {
		if ghChoosable(r) {
			return i
		}
	}
	return 0
}

// ghSettle is where the choice stops that came to row i from row from:
// i if it may stop there, else the next row it may the way it went, or
// the other way, or from.
func ghSettle(rows []ghRow, i, from int) int {
	if i < 0 || i >= len(rows) || ghChoosable(rows[i]) {
		return i
	}
	by := 1
	if i < from {
		by = -1
	}
	for _, d := range [...]int{by, -by} {
		if k := ghStep(rows, i, d); k != i {
			return k
		}
	}
	return from
}

// ghStep is the row by rows after row i the choice may stop at, past the
// headers and the notes that only say, or i when there is none.
func ghStep(rows []ghRow, i, by int) int {
	for k := i + by; k >= 0 && k < len(rows); k += by {
		if ghChoosable(rows[k]) {
			return k
		}
	}
	return min(max(i, 0), max(len(rows)-1, 0))
}

// ghHeaderGap is the room above the header of a section but the first,
// which sets the sections apart.
const ghHeaderGap = 8

// githubHeader is the header of a section, whose click folds it. Under
// the pointer its words darken, and nothing moves.
func (a *app) githubHeader(r ghRow, now time.Time, action *func()) {
	c := ui.Current()
	p := a.pal
	gp := &a.github
	top, moving := gp.headerGap(r, now, c.Preferences().ReduceMotion)
	if moving {
		animationFrame()
	}
	h := scmRowHeight + top
	row := ui.Row().Style(style.Grow(1), style.Gap(4), style.Align(style.Center), style.Height(h), style.Padding(top, 6, 0, 2), style.Background(p.chrome))
	a.ghOpenShut(row, r, h, now)
	going := !r.gone.IsZero()
	col := p.muted
	if hovered(row, a.ghKey(r.key)) && !going {
		col = p.text
	}
	row.Children(func() {
		chevron(!gp.collapsed[r.section]).Style(style.FontSize(12), style.TextColor(col)).Style(hoverFade)
		size, spacing := p.titleLook(10.5, 0.4)
		ui.Text(p.title(r.title)).Style(style.FontSize(size), style.FontWeight(600), style.LetterSpacing(spacing), style.TextColor(col), style.SingleLine(true), style.Shrink(1)).Style(hoverFade)
		ui.Spacer()
		ui.Text(strconv.Itoa(r.count)).Style(style.FontSize(10.5), style.TextColor(p.muted), style.Padding(0, 5), style.Radius(8), style.Background(p.hover), style.FontFeatures("tnum")).ContentTransition(ui.ContentTransition{Numeric: true})
	})
	row.OnClick(func() {
		if !going {
			a.post(func() { gp.collapsed[r.section] = !gp.collapsed[r.section] })
		}
	})
}

// ghKey is the key of what the pointer does to the row of key.
func (a *app) ghKey(key string) string {
	return fmt.Sprintf("gh-%p-%s", &a.github, key)
}

// githubNoteRow is a note of a section: that it has none, or how many
// more GitHub has, which a click shows there. Either is ghNoteH tall, for
// the choice to glide over it.
func (a *app) githubNoteRow(r ghRow, choice *sessionChoice, now time.Time, action *func()) {
	p := a.pal
	if r.link == "" {
		row := ui.Row().Style(style.Height(ghNoteH), style.Align(style.Center), style.Padding(0, 10, 2, ghTitleIndent))
		a.ghOpenShut(row, r, ghNoteH, now)
		row.Children(func() {
			if choice != nil {
				a.choiceMark(choice, ghNoteH)
			}
			ui.Text(r.note).Style(style.FontSize(12), style.TextColor(p.faint), style.SingleLine(true))
		})
		return
	}
	// Under the titles, as a row of the list would be; its arrow says it
	// opens GitHub.
	b := ui.ButtonBase().Key("note").Style(style.Width(style.Fill), style.Height(ghNoteH), style.Justify(style.Start), style.Padding(0, 10, 2, ghTitleIndent), style.Radius(5)).Label(r.note)
	a.ghOpenShut(b, r, ghNoteH, now)
	going := !r.gone.IsZero()
	col := p.muted
	if hovered(b, a.ghKey("note:"+r.key)) && !going {
		col = p.accent
	}
	b.Children(func() {
		if choice != nil {
			a.choiceMark(choice, ghNoteH)
		}
		ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
			ui.Text(r.note).Style(style.FontSize(12), style.TextColor(col), style.SingleLine(true)).Style(hoverFade)
			ui.Icon(iconExternal).Style(style.FontSize(10), style.TextColor(col)).Style(hoverFade)
		})
	})
	b.OnClick(func() {
		if !going {
			a.post(func() { a.services.OpenURL(r.link) })
		}
	})
}

// ghItemH is how tall the row of an issue or a pull request is: its title
// over a line of its number, author, age and labels, and ghNoteH a note's.
// ghTitleIndent is where its title starts, past its icon, and ghChipH how
// tall a label is.
// ghRowAvatar and ghCardAvatar are how wide a person's picture is, in a
// row and in its card.
const (
	ghItemH       = 40
	ghNoteH       = 26
	ghTitleIndent = 25
	ghChipH       = 15
	ghRowAvatar   = 14
	ghCardAvatar  = 16
)

// ghRowReviewers is how many pictures of reviewers a row shows, at most,
// and ghFaceOverlap how far each goes over the edge of the one before.
const (
	ghRowReviewers = 3
	ghFaceOverlap  = 5
)

// githubItem is the row of an issue or a pull request: its state's icon,
// its title, and under it its number, author by their picture and age,
// its labels, and its comments; a pull request's checks and review at the
// end, its checks' room kept. A click
// opens it in the preview tab, a pull request's changes, and a double
// click keeps that tab open; its menu has the rest.
// Under the pointer its actions show at its end, and its card beside it.
//
// The chosen row shows the choice, which glides to it from the row it was
// on, and its actions while the list has the keyboard, as the keys that
// run them do; Space shows its card.
func (a *app) githubItem(ctx *gitContext, o *git.GHOverview, rows []ghRow, i int, choice *sessionChoice, now time.Time, action *func()) {
	p := a.pal
	gp := &a.github
	r := rows[i]
	it := r.item
	chosen := choice != nil
	// Of several chosen, those but the choice show the background of the
	// choice too, without its ring.
	picked := !chosen && gp.selection.Len() > 0 && gp.selection.Has(r.key)
	row := ui.Column().Style(style.Grow(1), style.Height(ghItemH), style.Padding(3, 8, 3, 6), style.Gap(2), style.Justify(style.Center), style.Radius(6))
	a.ghOpenShut(row, r, ghItemH, now)
	// A row that goes shows nothing of the pointer, and does nothing.
	going := !r.gone.IsZero()
	hovered := hovered(row, a.ghKey(r.key)) && !going
	// The row's hover is the only one under it, the list painting none,
	// and the choice shows none over its own.
	switch {
	case picked:
		row.Style(style.Background(p.active))
	case hovered && !chosen:
		row.Style(style.Background(p.hover))
	}
	row.Style(hoverFade)
	switch wait := scmScrollQuiet - now.Sub(a.github.scrolledAt); {
	case going:
	case chosen && a.github.card == r.key:
		a.githubItemCard(o, row, r, true, now)
	case wait > 0:
		frameAfter(wait)
	default:
		a.githubItemCard(o, row, r, false, now)
	}
	icon, col := ghItemIcon(p, it)
	row.Children(func() {
		bg := p.hover.Over(p.chrome)
		if chosen {
			bg = a.choiceMark(choice, ghItemH).Over(p.chrome)
		}
		// What the row shows over, as its hover fades: for the rings of
		// its reviewers' pictures.
		under := p.chrome
		if chosen || hovered {
			under = bg
		}
		// A draft's title is quieter, as its icon is: it is not yet for
		// review.
		title := p.text
		if it.Draft {
			title = p.muted
		}
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Icon(icon).Style(style.FontSize(13), style.TextColor(col), style.NoShrink(true))
			ui.Text(it.Title).Style(style.FontSize(13), style.TextColor(title), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
			if it.PR {
				a.ghChecks(it, r.checks, now)
			}
		})
		age := ""
		if !it.Updated.IsZero() {
			age = " · " + shortAgo(it.Updated, now)
		}
		review, reviewCol := a.ghReview(it)
		if r.again {
			review = locales.GhReReview()
		}
		fit := a.ghMetaFit(r, age, review)
		// As tall as the rings of the reviewers' pictures, with them or not.
		ui.Row().Style(style.Height(ghRowAvatar+2), style.Align(style.Center), style.Padding(0, 0, 0, ghTitleIndent-6)).Children(func() {
			// What does not fit goes in ghMetaFit's order: the labels give
			// their room up first, then the author's name shortens. The
			// viewer's own items name no author.
			ui.Text(r.number).Style(style.FontSize(11.5), style.TextColor(p.faint), style.SingleLine(true), style.NoShrink(true), style.FontFeatures("tnum"))
			if fit.avatar {
				a.ghAvatar(r.by, r.avatar, ghRowAvatar, now).Style(style.Margin(0, 4, 0, 6))
			}
			if fit.name {
				ui.Text(r.by).Style(style.FontSize(11.5), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(0.01), style.MinWidth(fit.nameLeast))
			}
			if fit.age {
				ui.Text(age).Style(style.FontSize(11.5), style.TextColor(p.faint), style.SingleLine(true), style.NoShrink(true), style.FontFeatures("tnum"))
			}
			switch {
			case r.again:
				// In the accent, with its arrow: it is the viewer's turn.
				a.ghStateChip(iconRefresh, review, p.accent).Style(style.Margin(0, 0, 0, 6)).Tooltip(locales.GhReReviewTip())
			case review != "":
				a.ghStateChip(nil, review, reviewCol).Style(style.Margin(0, 0, 0, 6))
			}
			// A label that does not fit goes whole, to a line that does
			// not show, rather than being cut: the first too, after the
			// empty box that holds the line. The card shows them all.
			if len(it.Labels) > 0 {
				ui.Row().Style(style.Wrap(true), style.Gap(4), style.Height(ghChipH), style.Shrink(1), style.MinWidth(0), style.Margin(0, 0, 0, 2), style.Overflow(style.Clip)).Children(func() {
					ui.Box().Style(style.Width(0), style.Height(ghChipH))
					for k, l := range it.Labels {
						if k == 3 {
							break
						}
						a.ghLabel(l, 10.5)
					}
				})
			}
			ui.Spacer()
			if fit.reviewers {
				a.ghReviewerStack(r, under, now)
			}
			if fit.comments {
				ui.Row().Style(style.Gap(3), style.Align(style.Center), style.NoShrink(true), style.Margin(0, 0, 0, 6)).Children(func() {
					ui.Icon(iconComment).Style(style.FontSize(10), style.TextColor(p.faint))
					ui.Text(strconv.Itoa(it.Comments)).Style(style.FontSize(11), style.TextColor(p.faint), style.FontFeatures("tnum"))
				})
			}
		})
		if hovered || chosen && choice.keyed {
			a.githubItemActions(ctx, o, it, bg, action)
		}
	})
	if going {
		return
	}
	row.ContextMenu(func(m *ui.Menu) {
		a.githubItemMenu(m, ctx, o, it, gp.pickedGitHubItems(rows, r), action)
		m.Separator()
		// The card of the row, chosen, as Space shows it.
		m.Item(locales.GhShowDetails()).Shortcut(0, ui.KeySpace).OnClick(func() {
			a.post(func() { a.showGitHubCard(r.key) })
		})
	})
	// It drags its link, and those of the others chosen with it, to a
	// terminal, which types them, or to a column, which opens them.
	a.dragGitHubItems(row, ctx, func() []*git.GHItem { return gp.pickedGitHubItems(rows, r) })
	// The row, not the list's, takes the clicks, and so the double click
	// that keeps its tab open, as a file's row does. Shift and Cmd choose
	// it with others, and open nothing.
	row.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 && !going {
			a.post(func() { a.openGitHubItem(ctx, it, true) })
		}
	})
	row.OnClick(func() {
		if going {
			return
		}
		rows := gp.frameRows
		i := slices.IndexFunc(rows, func(x ghRow) bool { return x.key == r.key })
		if mods := ui.Current().Modifiers(); mods&(ui.Shift|ui.Cmd) != 0 {
			gp.selectGitHubRow(rows, i, mods)
			gp.list.Focus()
			a.invalidate()
			return
		}
		gp.selectGitHubRow(rows, i, 0)
		a.post(func() { a.openGitHubItem(ctx, it, false) })
	})
}

// ghNameLeast is how narrow an author's name shortens to before it goes,
// leaving their picture.
const ghNameLeast = 36

// ghMeta is what of the line under an item's title shows, and how narrow
// the author's name may shorten to, nameLeast.
type ghMeta struct {
	avatar, name, age, reviewers, comments bool
	nameLeast                              float32
}

// ghMetaFit is what of the line under row r's title fits the sidebar's
// width, age and review the words of its age and of its state's chip. The
// number and the chip always show, as the chip says whose turn it is;
// then, as room allows and in this order, its age, the author's picture,
// their name at least ghNameLeast wide, its comments and its reviewers.
// The labels take what is left, then the name the rest of its width.
func (a *app) ghMetaFit(r ghRow, age, review string) ghMeta {
	text := func(s string, size float32, weight int) float32 {
		w, _ := spanSize(ui.Span{Text: s, Style: style.Of(style.FontSize(size), style.FontWeight(style.Weight(weight)), style.FontFeatures("tnum"))})
		return w
	}
	// The sidebar's edge, the list's padding and the row's, then the indent
	// of the line.
	room := a.window.SidebarWidth - 1 - 12 - 14 - (ghTitleIndent - 6) - text(r.number, 11.5, 400)
	if review != "" {
		room -= 6 + 10 + text(review, 10.5, 500)
		if r.again {
			room -= 9 + 2
		}
	}
	take := func(w float32) bool {
		if w > room {
			return false
		}
		room -= w
		return true
	}
	var m ghMeta
	m.age = age != "" && take(text(age, 11.5, 400))
	m.avatar = r.by != "" && take(4+ghRowAvatar+6)
	if m.avatar {
		m.nameLeast = min(text(r.by, 11.5, 400), ghNameLeast)
		m.name = take(m.nameLeast)
	}
	m.comments = r.item.Comments > 0 && take(6+10+3+text(strconv.Itoa(r.item.Comments), 11, 400))
	if n := len(r.reviewers); n > 0 {
		const ring = ghRowAvatar + 2
		w := 6 + ring + float32(n-1)*(ring-ghFaceOverlap)
		if r.moreReviewers > 0 {
			w += 2 + text("+"+strconv.Itoa(r.moreReviewers), 10.5, 400)
		}
		m.reviewers = take(w)
	}
	return m
}

// ghReviewerStack is the pictures of the reviewers of a pull request's
// row, at its end, each over the edge of the one before, ringed in under,
// what the row shows over, so that they read apart; then how many more.
func (a *app) ghReviewerStack(r ghRow, under style.Color, now time.Time) {
	p := a.pal
	const ring = ghRowAvatar + 2
	ui.Row().Key("reviewers").Style(style.Align(style.Center), style.NoShrink(true), style.Margin(0, 0, 0, 6)).Label(locales.GhReviewersLabel(r.reviewedBy)).
		Children(func() {
			for k, f := range r.reviewers {
				b := ui.Box().Key(f.login).Style(style.Width(ring), style.Height(ring)).Style(style.NoShrink(true), style.Radius(ring/2), style.Background(under), style.Justify(style.Center), style.Align(style.Center)).Style(hoverFade)

				if k > 0 {
					b.Style(style.Margin(0, 0, 0, -ghFaceOverlap))
				}
				b.Children(func() { a.ghAvatar(f.login, f.avatar, ghRowAvatar, now) })
			}
			if r.moreReviewers > 0 {
				ui.Text("+"+strconv.Itoa(r.moreReviewers)).Style(style.FontSize(10.5), style.TextColor(p.faint), style.FontFeatures("tnum"), style.SingleLine(true), style.Margin(0, 0, 0, 2))
			}
		})
}

// ghChecks is the icon of a pull request's checks, at the end of its
// title: while they run, a ring that turns. As a refresh changes them, the
// icon of how they are fades in over the one of how they were, which fades
// out sooner, and grows from a little smaller; with less motion, it only
// fades.
func (a *app) ghChecks(it *git.GHItem, room bool, now time.Time) {
	c := ui.Current()
	reduce := c.Preferences().ReduceMotion
	w, changed := a.github.checks[it.Number]
	since := now.Sub(w.at)
	if !changed || since >= motionShow || since < 0 {
		switch {
		case it.Checks != git.ChecksNone:
			a.ghChecksMark("is", it.Checks, reduce)
		case room:
			ui.Box().Style(style.Width(11), style.Height(11)).Style(style.NoShrink(true))
		}
		return
	}
	animationFrame()
	k := ui.EaseOut(float32(since) / float32(motionShow))
	gone := ui.EaseOut(min(float32(since)/float32(motionLeave), 1))
	ui.Box().Key("checks").Style(style.Width(11), style.Height(11)).Style(style.NoShrink(true)).Children(func() {
		if w.from != git.ChecksNone {
			a.ghChecksMark("was", w.from, reduce).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Opacity(1-gone))
		}
		if it.Checks != git.ChecksNone {
			e := a.ghChecksMark("is", it.Checks, reduce).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Opacity(k))
			if !reduce {
				e.Style(style.Scale(0.6 + 0.4*k))
			}
		}
	})
}

// ghChecksMark is the icon of checks that went as state, 11 across: for
// checks that run, a faint ring with an arc of it that turns, once each
// motionSpin, as spinRing paints it: a list with none running asks for no
// frame. With less motion, it is the clock, still.
func (a *app) ghChecksMark(key string, state git.Checks, reduce bool) ui.Element {
	ic, col := prChecksIcon(a.pal, state)
	if state != git.ChecksPending || reduce {
		return ui.Icon(ic).Key(key).Style(style.FontSize(11), style.TextColor(col), style.NoShrink(true), style.Width(11))
	}
	return spinRing(key, 11, col)
}

// ghItemIcon is the icon of an issue or a pull request, in the color of
// its state.
func ghItemIcon(p *palette, it *git.GHItem) (*ui.SVG, style.Color) {
	switch {
	case !it.PR:
		return iconIssue, p.addedFg
	case it.Draft:
		return iconPullRequestDraft, p.muted
	}
	return iconPullRequest, p.addedFg
}

// ghActionW is how wide a button of a row's actions is, and ghActionFade
// how far the row's text fades out before them.
const (
	ghActionW    = 22
	ghActionFade = 18
)

// githubItemActions are the buttons at the end of an item's row under the
// pointer, or chosen while the list has the keyboard: a pull request's
// Check Out, an issue's Work on Issue, then Open on GitHub and Copy Link,
// their tips naming their keys. They float over the row's end, which fades
// out under them into bg, what the row is drawn over, so that nothing of
// the row moves as they come.
func (a *app) githubItemActions(ctx *gitContext, o *git.GHOverview, it *git.GHItem, bg style.Color, action *func()) {
	p := a.pal
	type act struct {
		icon  *ui.SVG
		label string
		keys  string
		off   bool
		do    func()
	}
	n := it.Number
	var acts []act
	first := keyText("CmdOrCtrl+Enter")
	switch {
	case it.PR && it.HeadRef != ctx.branch():
		acts = append(acts, act{iconCheckout, locales.GhCheckOut(), first, !ctx.git.canMutate(), func() { ctx.checkoutPR(n) }})
	case !it.PR:
		acts = append(acts, act{iconAgent, locales.GhWorkOnIssue(), first, !ctx.git.canMutate() || o.DefaultBranch == "", func() { a.workOnIssue(ctx, n) }})
	}
	if it.URL != "" {
		acts = append(acts,
			act{iconExternal, locales.PrOpenOnGitHub(), keyText("Alt+Enter"), false, func() { a.services.OpenURL(it.URL) }},
			act{iconCopy, locales.GhCopyLink(), keyText("CmdOrCtrl+C"), false, func() { a.copyGitHubLinks([]*git.GHItem{it}) }})
	}
	if len(acts) == 0 {
		return
	}
	w := float32(len(acts)*ghActionW + ghActionFade + 4)
	strip := ui.Row().Key("gh-actions").Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Right(0), style.Width(w), style.Padding(0, 4, 0, ghActionFade), style.Align(style.Center), style.Justify(style.End), style.Radius(6), ui.GradientFill(ui.LinearGradient{From: bg.Alpha(0), To: bg, Angle: 90, End: ghActionFade / w})).Style(revealFade)
	strip.Children(func() {
		for _, ac := range acts {
			b := ui.ButtonBase().Key(ac.label).Style(style.Width(ghActionW), style.Height(ghActionW)).Style(style.Radius(5), style.Justify(style.Center), style.Align(style.Center)).
				Label(ac.label).Tooltip(ac.label + " (" + ac.keys + ")").Disabled(ac.off)
			col := style.Of(style.TextColor(p.muted), style.GroupHover(style.TextColor(p.text)))
			if ac.off {
				col = style.TextColor(p.faint)
			} else {
				b.Style(style.Hover(style.Background(p.hover))).Group()
			}
			b.Style(hoverFade)
			pressPose(b)
			b.Children(func() {
				ui.Icon(ac.icon).Style(style.FontSize(13), col, hoverFade)
			})
			b.OnClick(func() {
				if !ac.off {
					a.post(ac.do)
				}
			})
		}
	})
}

// ghCardW is how wide the card of an issue or a pull request is, as wide
// as a commit's, and ghCardNameW the room of the name of its reviewers'
// lines, before their pictures.
const (
	ghCardW     = commitCardW
	ghCardNameW = 64
)

// githubItemCard is the card that shows as the pointer rests on the row of
// an issue or a pull request, beside the sidebar: its whole title and all
// its labels, then who made it and who it is assigned to, by their
// pictures, a pull request's branch, size, checks, review and each of its
// reviewers, and when it was updated. It
// shows only what the view read already.
//
// Space shows it for the chosen row, keyed, at once, as a key opens what
// it opens, and it stays until the choice moves.
func (a *app) githubItemCard(o *git.GHOverview, row ui.Element, r ghRow, keyed bool, now time.Time) {
	if keyed {
		ui.Overlay(func() {
			a.githubCardBox(o, ui.Box().Key("gh-card").Style(style.Position(style.Absolute)).PassThrough(true).Role(ui.RoleTooltip), row, r, false, now)
		})
		return
	}
	ui.TooltipBase(row, r.item.Title, func(tip ui.Element) { a.githubCardBox(o, tip, row, r, true, now) })
}

// githubCardBox builds the card of row r in tip, by row, the side away
// from the sidebar's edge; fading in, or at once.
func (a *app) githubCardBox(o *git.GHOverview, tip, row ui.Element, r ghRow, fade bool, now time.Time) {
	p := a.pal
	it := r.item
	a.besideSidebar(tip, row)
	a.floating(tip, false).Style(style.Radius(10), style.Width(ghCardW))
	if fade {
		fadeIn(tip)
	}
	tip.Children(func() {
		ui.Column().Style(style.Gap(6), style.Padding(12, 14, 10, 14)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				icon, col := ghItemIcon(p, it)
				ui.Icon(icon).Style(style.FontSize(13), style.TextColor(col), style.NoShrink(true))
				ui.Text(r.number).Style(style.FontSize(11.5), style.TextColor(p.muted), style.FontFeatures("tnum"), style.SingleLine(true))
				if it.Draft {
					a.ghStateChip(nil, locales.PrDraft(), p.muted)
				}
			})
			ui.Text(it.Title).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.text), style.LineHeight(1.35), style.MaxLines(4))
			if len(it.Labels) > 0 {
				ui.Row().Style(style.Wrap(true), style.Gap(4), style.Margin(2, 0, 0, 0)).Children(func() {
					for _, l := range it.Labels {
						a.ghLabel(l, 10.5)
					}
				})
			}
		})
		ui.Box().Style(style.Height(1), style.Background(p.border), style.NoShrink(true))
		ui.Column().Style(style.Gap(6), style.Padding(10, 14, 12, 14)).Children(func() {
			field := func(name string, value func()) {
				ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Height(18)).Children(func() {
					ui.Text(name).Style(style.FontSize(11.5), style.TextColor(p.muted), style.NoShrink(true))
					ui.Spacer()
					ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Children(value)
				})
			}
			text := func(s string, col style.Color) {
				ui.Text(s).Style(style.FontSize(11.5), style.TextColor(col), style.FontFeatures("tnum"), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			}
			person := func(login string) {
				a.ghAvatar(login, o.Avatars[login], ghCardAvatar, now)
				text(login, p.text)
			}
			if it.Author != "" {
				field(locales.GhCardAuthor(), func() { person(it.Author) })
			}
			switch len(it.Assignees) {
			case 0:
			case 1:
				field(locales.GhCardAssignees(), func() { person(it.Assignees[0]) })
			default:
				// Their pictures side by side, their names after.
				field(locales.GhCardAssignees(), func() {
					ui.Row().Style(style.Gap(2), style.NoShrink(true)).Children(func() {
						for _, as := range it.Assignees {
							a.ghAvatar(as, o.Avatars[as], ghCardAvatar, now)
						}
					})
					text(strings.Join(it.Assignees, ", "), p.text)
				})
			}
			if it.PR {
				if it.HeadRef != "" {
					field(locales.ScmCardBranch(), func() {
						ui.Text(it.HeadRef).Style(style.Font(a.font.family), style.FontSize(11.5), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
						if it.BaseRef != "" {
							ui.Icon(iconArrowRight).Style(style.FontSize(10), style.TextColor(p.faint), style.NoShrink(true))
							ui.Text(it.BaseRef).Style(style.Font(a.font.family), style.FontSize(11.5), style.TextColor(p.muted), style.SingleLine(true), style.NoShrink(true))
						}
					})
				}
				if it.Files > 0 {
					field(locales.ScmCardChanged(), func() {
						text(locales.ScmCardFiles(it.Files), p.text)
						text("+"+strconv.Itoa(it.Added), p.addedFg)
						text("−"+strconv.Itoa(it.Deleted), p.removedFg)
					})
				}
				if it.Checks != git.ChecksNone {
					field(locales.GhCardChecks(), func() { a.ghCheckCounts(it) })
				}
				if review := prReviewLabel(it.Review); review != "" {
					_, col := a.ghReview(it)
					if it.Draft || it.Review == "REVIEW_REQUIRED" {
						col = p.text
					}
					field(locales.GhCardReview(), func() { text(review, col) })
				}
				// Each reviewer as a line of a table by the field's name: their
				// picture and name, and how their latest review went at the
				// end, so that the pictures line up.
				for k, rv := range it.Reviewers {
					name := ""
					if k == 0 {
						name = locales.GhCardReviewers()
					}
					ui.Row().Key(rv.Login).Style(style.Gap(6), style.Align(style.Center), style.Height(18)).Children(func() {
						ui.Text(name).Style(style.FontSize(11.5), style.TextColor(p.muted), style.NoShrink(true), style.Width(ghCardNameW), style.SingleLine(true))
						a.ghAvatar(rv.Login, o.Avatars[rv.Login], ghCardAvatar, now)
						text(rv.Login, p.text)
						ui.Spacer()
						ic, word, col := a.ghReviewerState(rv)
						ui.Icon(ic).Style(style.FontSize(11), style.TextColor(col), style.NoShrink(true))
						ui.Text(word).Style(style.FontSize(11.5), style.TextColor(col), style.SingleLine(true), style.NoShrink(true), style.Margin(0, 0, 0, -3))
					})
				}
			}
			if it.Comments > 0 {
				field(locales.GhCardComments(), func() { text(strconv.Itoa(it.Comments), p.text) })
			}
			if !it.Updated.IsZero() {
				field(locales.GhCardUpdated(), func() { text(ago(it.Updated, now), p.text) })
			}
		})
	})
}

// ghReviewerState is the icon, word and color of how a reviewer's latest
// review went, as GHReviewer's State says, or that it is asked again.
func (a *app) ghReviewerState(rv git.GHReviewer) (*ui.SVG, string, style.Color) {
	p := a.pal
	if rv.Again {
		return iconRefresh, locales.GhReReview(), p.accent
	}
	switch rv.State {
	case "APPROVED":
		return iconCheck, locales.PrApproved(), p.addedFg
	case "CHANGES_REQUESTED":
		return iconDiff, locales.PrChangesRequested(), p.dangerFg
	case "COMMENTED":
		return iconComment, locales.GhReviewCommented(), p.muted
	}
	return iconClock, locales.GhReviewPending(), p.modifiedFg
}

// ghCheckCounts is how the checks of a pull request went, as the card
// shows them: how many passed, failed and run, each by its icon; or its
// icon alone, for checks GitHub did not count.
func (a *app) ghCheckCounts(it *git.GHItem) {
	c := ui.Current()
	p := a.pal
	st := it.CheckCounts
	reduce := c.Preferences().ReduceMotion
	if st.Passed+st.Failed+st.Pending == 0 {
		if it.Checks != git.ChecksNone {
			a.ghChecksMark("checks", it.Checks, reduce)
		}
		return
	}
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Description(checksSummary(st)).Children(func() {
		for _, n := range []struct {
			count int
			state git.Checks
		}{{st.Passed, git.ChecksPass}, {st.Failed, git.ChecksFail}, {st.Pending, git.ChecksPending}} {
			if n.count == 0 {
				continue
			}
			ui.Row().Style(style.Gap(3), style.Align(style.Center)).Children(func() {
				a.ghChecksMark("mark", n.state, reduce)
				ui.Text(strconv.Itoa(n.count)).Style(style.FontSize(11.5), style.TextColor(p.text), style.FontFeatures("tnum"))
			})
		}
	})
}

// ghLabel is a label, on a chip of its color.
func (a *app) ghLabel(l git.GHLabel, size float32) {
	p := a.pal
	col := p.muted
	if len(l.Color) == 6 {
		col = style.Hex("#" + l.Color)
	}
	// The label's own color as its edge and its tint, its name in text's
	// color, which reads on every theme.
	ui.Text(l.Name).Style(style.FontSize(size), style.TextColor(p.text), style.SingleLine(true), style.NoShrink(true), style.Height(ghChipH), style.Padding(0, 5), style.Radius(ghChipH/2), style.Background(col.Alpha(0.18)), style.BorderWidth(1), style.BorderColor(col.Alpha(0.5)))
}

// ghStateChip is the state of a pull request on a chip as tall as a
// label's, tinted in col, with icon before its word if not nil: filled,
// where a label is ringed, so that the two read apart.
func (a *app) ghStateChip(icon *ui.SVG, word string, col style.Color) ui.Element {
	tint := col.Alpha(0.14)
	if col == a.pal.muted {
		// A draft's is grey, as its icon is.
		tint = a.pal.text.Alpha(0.07)
	}
	return ui.Row().Style(style.Gap(2), style.Align(style.Center), style.Height(ghChipH), style.Padding(0, 5), style.Radius(ghChipH/2), style.Background(tint), style.NoShrink(true)).
		Children(func() {
			if icon != nil {
				ui.Icon(icon).Style(style.FontSize(9), style.TextColor(col))
			}
			ui.Text(word).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(col), style.SingleLine(true))
		})
}

// ghReview is the word of a pull request's state under its title, and its
// color: a draft, or a review that approved or asked for changes. A review
// that is only required says nothing, as most do.
func (a *app) ghReview(it *git.GHItem) (string, style.Color) {
	p := a.pal
	switch {
	case !it.PR:
		return "", p.muted
	case it.Draft:
		return locales.PrDraft(), p.muted
	case it.Review == "APPROVED":
		return locales.PrApproved(), p.addedFg
	case it.Review == "CHANGES_REQUESTED":
		return locales.PrChangesRequested(), p.dangerFg
	}
	return "", p.muted
}

// showGitHubCard chooses the row of key and shows its card, as Space does,
// with the keyboard in the list.
func (a *app) showGitHubCard(key string) {
	gp := &a.github
	for i, r := range gp.rows {
		if r.key == key {
			gp.row, gp.card, gp.focusList = i, key, true
			return
		}
	}
}

// githubItemMenu is the menu of an issue or a pull request of the view,
// with the keys of the chosen row's.
// picked are the items chosen with it, whose links it copies.
func (a *app) githubItemMenu(m *ui.Menu, ctx *gitContext, o *git.GHOverview, it *git.GHItem, picked []*git.GHItem, action *func()) {
	n := it.Number
	do := func(fn func()) { a.post(fn) }
	if it.PR {
		m.Item(locales.PrOpenPR()).Shortcut(0, ui.KeyEnter).OnClick(func() {
			do(func() { ctx.openPullRequestWith(n, prConversation, false, false, it.Title) })
		})
		m.Item(locales.PrOpenChanges()).OnClick(func() {
			do(func() { ctx.openPullRequestWith(n, prChanges, false, false, it.Title) })
		})
		m.Item(locales.PrShowChecks()).Disabled(it.Checks == git.ChecksNone).OnClick(func() {
			do(func() { ctx.openChecksOf(n) })
		})
		m.Separator()
		m.Item(locales.GhCheckOut()).Shortcut(ui.Cmd, ui.KeyEnter).Disabled(!ctx.git.canMutate() || it.HeadRef == ctx.branch()).OnClick(func() {
			do(func() { ctx.checkoutPR(n) })
		})
		m.Item(locales.GhAddressReview()).OnClick(func() {
			do(func() { a.openPRWithThreads(ctx, n) })
		})
	} else {
		m.Item(locales.GhOpenIssue()).Shortcut(0, ui.KeyEnter).OnClick(func() {
			do(func() { a.openIssue(ctx, n, false) })
		})
		m.Separator()
		m.Item(locales.GhWorkOnIssue()).Shortcut(ui.Cmd, ui.KeyEnter).Disabled(!ctx.git.canMutate() || o.DefaultBranch == "").OnClick(func() {
			do(func() { a.workOnIssue(ctx, n) })
		})
		m.Item(locales.GhSendIssue()).OnClick(func() {
			do(func() { a.sendIssue(ctx, n) })
		})
	}
	m.Separator()
	m.Item(locales.PrOpenOnGitHub()).Shortcut(ui.Alt, ui.KeyEnter).Disabled(it.URL == "").OnClick(func() {
		do(func() { a.services.OpenURL(it.URL) })
	})
	// Of several chosen, the menu of one copies their links.
	label := locales.GhCopyLink()
	if links := ghLinks(picked); len(links) > 1 {
		label = locales.GhCopyLinks(len(links))
	}
	m.Item(label).Shortcut(ui.Cmd, ui.KeyC).Disabled(len(ghLinks(picked)) == 0).OnClick(func() {
		do(func() { a.copyGitHubLinks(picked) })
	})
}

// openGitHubRow opens what a row of the view is: its item, or a note's
// link.
func (a *app) openGitHubRow(ctx *gitContext, r ghRow, keep bool) {
	switch {
	case r.item != nil:
		a.openGitHubItem(ctx, r.item, keep)
	case r.link != "":
		a.services.OpenURL(r.link)
	case r.header:
		a.github.collapsed[r.section] = !a.github.collapsed[r.section]
	}
}

// openGitHubItem opens an issue, or a pull request at its conversation, in
// a tab: in the preview tab of the file column, unless keep.
func (a *app) openGitHubItem(ctx *gitContext, it *git.GHItem, keep bool) {
	if it.PR {
		ctx.openPullRequestWith(it.Number, prConversation, false, keep, it.Title)
		return
	}
	a.openIssue(ctx, it.Number, keep)
}

// copyGitHubRow puts the link of row r of rows on the clipboard: its
// issue's or pull request's, with those of the others chosen with it, or
// that of the list its note opens on GitHub. It reports whether r has one
// to copy.
func (a *app) copyGitHubRow(rows []ghRow, r ghRow) bool {
	switch {
	case r.item != nil:
		a.copyGitHubLinks(a.github.pickedGitHubItems(rows, r))
		return true
	case r.link != "" && r.gone.IsZero():
		title := locales.GhPRs()
		if r.section == "issues" {
			title = locales.GhIssues()
		}
		a.services.WriteClipboard(r.link)
		a.tell(note{message: locales.GhLinkCopied(title)})
		return true
	}
	return false
}

// copyGitHubLinks puts the links of issues and pull requests on the
// clipboard, between spaces, as a drag of them types them.
func (a *app) copyGitHubLinks(items []*git.GHItem) {
	links := ghLinks(items)
	switch len(links) {
	case 0:
		return
	case 1:
		a.services.WriteClipboard(links[0])
		for _, it := range items {
			if it.URL != "" {
				a.tell(note{message: locales.GhLinkCopied("#" + strconv.Itoa(it.Number))})
			}
		}
		return
	}
	a.services.WriteClipboard(strings.Join(links, " "))
	a.tell(note{message: locales.GhLinksCopied(len(links))})
}

// openChecksOf shows the checks of pull request n, on the page of its tab.
func (a *gitContext) openChecksOf(n int) { a.openPullRequestWith(n, prChecks, false, true, "") }

// checkoutPR checks the branch of pull request n out, as gh pr checkout
// does.
func (a *gitContext) checkoutPR(n int) {
	a.gitDo(locales.BusyCheckingOutPR("#"+strconv.Itoa(n)), func(r *git.Repo) error { return r.CheckoutPR(n) }, func() {
		a.app.tell(note{message: locales.GhCheckedOut("#" + strconv.Itoa(n))})
	})
}

// githubTitleActions are the buttons of the GitHub view's title, while the
// pointer is over the sidebar: a new issue, the repository on GitHub, and
// a refresh.
func (a *app) githubTitleActions(hovered bool) {
	c := ui.Current()
	if !hovered {
		return
	}
	ctx := a.repository()
	o := ctx.githubOverview()
	a.iconButton(iconPlus, locales.GhNewIssue(), false).Disabled(o == nil || !o.IssuesOn).OnClick(func() {
		a.post(func() { a.newIssue(ctx) })
	})
	a.iconButton(iconExternal, locales.GhOpenRepo(), false).Disabled(o == nil).OnClick(func() {
		a.services.OpenURL(o.URL)
	})
	// Its arrow turns to a ring that turns until GitHub answers, so that
	// the click shows at once however long that takes; with less motion,
	// the arrow only dims.
	refreshing := ctx.git.gh.refreshing() && a.online()
	reduce := c.Preferences().ReduceMotion
	b := a.iconButtonOf(locales.GhRefresh(), false, func(look style.Attr, col func() style.Color) {
		switch {
		case !refreshing:
			ui.Icon(iconRefresh).Key("refresh").Style(style.FontSize(15), look)
		case reduce:
			ui.Icon(iconRefresh).Key("refresh").Style(style.FontSize(15), style.TextColor(a.pal.faint))
		default:
			spinRing("refreshing", 13, col()).Style(revealFade)
		}
	})
	b.OnClick(func() {
		if !refreshing {
			ctx.refreshGitHubNow()
		}
	})
}

// githubSkeleton is the shapes of the view's list, under its query, while
// it reads its rows the first time: a section's header and its rows, each
// where the real one goes, so that nothing moves as they come. A wave runs
// down them while they wait.
func (a *app) githubSkeleton() {
	c := ui.Current()
	p := a.pal
	a.github.skeleton = true
	bar := p.text.Alpha(0.07)
	reduce := c.Preferences().ReduceMotion
	ui.Column().Key("gh-skeleton").Style(style.Grow(1), style.Padding(0, 6, 8, 6)).Label(locales.GhReading()).Children(func() {
		ui.Row().Style(style.Height(scmRowHeight), style.Padding(0, 0, 0, 16), style.Align(style.Center)).Children(func() {
			pulseShape(ui.Box().Style(style.Width(84), style.Height(7)), bar, 3.5, 0, reduce)
		})
		for i, w := range []float32{0.8, 0.62, 0.88, 0.55, 0.72} {
			ui.Column().Key(i).Style(style.Height(ghItemH), style.Padding(3, 8, 3, 6), style.Gap(7), style.Justify(style.Center)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					pulseShape(ui.Box().Style(style.Width(13), style.Height(13)), bar, 6.5, i+1, reduce)
					pulseShape(ui.Box().Style(style.Width(style.Percent(w*90)), style.Height(8)), bar, 4, i+1, reduce)
				})
				pulseShape(ui.Box().Style(style.Width(90), style.Height(6)).Style(style.Margin(0, 0, 0, ghTitleIndent-6)), bar, 3, i+1, reduce)
			})
		}
	})
}

// githubNote is a line over the view: that its host is away, or that
// GitHub could not be read again, with a button that tries again.
func (a *app) githubNote(icon *ui.SVG, text, button string, fn func()) {
	p := a.pal
	ui.Column().Key("gh-note").Style(style.Margin(4, 12, 6, 12), style.Padding(6, 8), style.Gap(6), style.Radius(6), style.Background(p.hover)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Start)).Children(func() {
			ui.Icon(icon).Style(style.FontSize(13), style.TextColor(p.modifiedFg), style.NoShrink(true), style.Margin(1, 0, 0, 0))
			ui.Text(text).Style(style.FontSize(12), style.TextColor(p.muted), style.LineHeight(1.4), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Selectable()
		})
		if button != "" {
			ghPressed(ui.Button(button).Key("gh-note-button").Style(style.AlignSelf(style.End)), func() {
				fn()
			})
		}
	})
}

// ghBarRoom is the room the list keeps at its foot for githubBar, so
// that its last rows scroll out from under it.
const ghBarRoom = 60

// githubBar is the line at the foot of the view, over its list: that its
// host is away, or that GitHub could not be read again, with a button that
// tries again, by its icon so that the words of why keep the room; while
// busy, as it tries, its arrow is a ring that turns, from the click on.
// It rises in as it comes, and the list stays where it is.
//
// Its icon shakes its head from shakeAt, as a retry failed again.
func (a *app) githubBar(icon *ui.SVG, text, button string, busy bool, shakeAt time.Time, fn func()) {
	p := a.pal
	bar := ui.Row().Key("gh-bar").Style(style.Position(style.Absolute), style.Left(8), style.Right(8), style.Bottom(8), style.Padding(6, 6, 6, 10), style.Gap(8), style.Align(style.Center), style.Radius(8)).Style(barIn)
	a.floating(bar, false)
	bar.Children(func() {
		shake(ui.Icon(icon).Key("icon").Style(style.FontSize(13), style.TextColor(p.modifiedFg), style.NoShrink(true)), shakeAt)
		ui.Text(text).Style(style.FontSize(12), style.TextColor(p.muted), style.LineHeight(1.35), style.MaxLines(3), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Tooltip(text)

		switch {
		case button == "":
		case busy:
			ui.Box().Key(button).Style(style.Width(20), style.Height(20)).Style(style.NoShrink(true), style.Justify(style.Center), style.Align(style.Center)).Label(button).Children(func() {
				a.ghBusyMark(13, p.muted)
			})
		default:
			a.smallButton(iconRefresh, button, fn)
		}
	})
}

// ghPressed sinks button b of the view as it is held, as pressPose does,
// and runs fn as it is clicked.
func ghPressed(b ui.Element, fn func()) ui.Element {
	pressPose(b)
	return b.OnClick(fn)
}

// githubCard is a state of the view in its middle: an icon, what it is,
// why, and what to do. Its icon shakes its head from shakeAt, as what was
// tried again failed again; zero for never.
func (a *app) githubCard(key string, icon *ui.SVG, title, detail string, shakeAt time.Time, buttons func()) {
	p := a.pal
	ui.Column().Key(key).Style(style.Padding(28, 20, 8, 20), style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		badge := popUp(ui.Box().Key("badge").Style(style.Width(44), style.Height(44)).Style(style.Radius(22), style.Background(p.text.Alpha(0.06)), style.Justify(style.Center), style.Align(style.Center)))
		shake(badge, shakeAt).Children(func() {
			ui.Icon(icon).Style(style.FontSize(20), style.TextColor(p.muted))
		})
		ui.Text(title).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.text), style.TextAlign(style.Center), style.Margin(4, 0, 0, 0))
		if detail != "" {
			ui.Text(detail).Style(style.FontSize(12), style.TextColor(p.muted), style.TextAlign(style.Center), style.LineHeight(1.45)).Selectable()
		}
		ui.Box().Style(style.Height(4))
		buttons()
	})
}

// githubProblem is why the view has nothing to show: gh is not there, not
// signed in, does not know which repository, or failed; each with what
// to do next.
func (a *app) githubProblem(ctx *gitContext) {
	g := ctx.git
	again := g.gh.failedAgain
	host := ""
	if a.conn != nil {
		host = a.conn.Host
	}
	switch g.gh.problem {
	case git.GHMissing:
		detail := locales.GhMissingDetail()
		if host != "" {
			detail = locales.GhMissingOn(host)
		}
		a.githubCard("gh-missing", iconTerminal, locales.GhMissing(), detail, again, func() {
			ghPressed(ui.PrimaryButton(locales.GhGetCLI()).Style(style.Width(style.Fill)), func() {
				a.services.OpenURL(ghGetCLI)
			})
			a.ghRetryButton(ctx, false)
		})
	case git.GHSignedOut:
		a.githubCard("gh-signed-out", iconLock, locales.GhSignedOut(), locales.GhSignedOutDetail(), again, func() {
			ghPressed(ui.PrimaryButton(locales.GhSignIn()).Style(style.Width(style.Fill)), func() {
				a.post(func() { a.runInTerminal(ctx.git.repo.Root, "gh auth login") })
			})
			a.ghRetryButton(ctx, false)
		})
	case git.GHNoDefault:
		a.githubCard("gh-no-default", iconGitHub, locales.GhNoDefault(), locales.GhNoDefaultDetail(), again, func() {
			seen := map[string]bool{}
			for _, rm := range g.gh.remotes {
				if seen[rm.Path] {
					continue
				}
				seen[rm.Path] = true
				path := rm.Path
				ghPressed(ui.Button(path).Key("gh-default:"+path).Style(style.Width(style.Fill)), func() {
					a.post(func() { ctx.setDefaultRepo(path) })
				})
			}
		})
	default:
		a.githubCard("gh-error", iconTriangleAlert, locales.GhFailed(), g.gh.ghShownError(), again, func() {
			a.ghRetryButton(ctx, true)
			ghPressed(ui.Button(locales.ReportProblem()).Key("gh-report").Style(style.Width(style.Fill)), func() {
				a.reportProblem(locales.GhFailed(), g.gh.err)
			})
		})
	}
}

// ghRetryButton is Try Again on a card of the view, primary or not, which
// asks GitHub again. From the click until GitHub answers it is dimmed,
// with a ring that turns at its start, so that the click shows at once
// however long GitHub takes; its words keep their place.
func (a *app) ghRetryButton(ctx *gitContext, primary bool) {
	busy := ctx.git.gh.refreshing() && a.online()
	ui.Box().Key("gh-retry").Style(style.Width(style.Fill)).Children(func() {
		var b ui.Element
		if primary {
			b = ui.PrimaryButton(locales.GhRetry())
		} else {
			b = ui.Button(locales.GhRetry()).Key("button")
		}
		b.Style(style.Width(style.Fill)).Disabled(busy)
		pressPose(b)
		b.OnClick(func() {
			if !busy {
				ctx.refreshGitHubNow()
			}
		})
		if busy {
			col := a.pal.muted
			if primary {
				col = style.Palette.AccentText
			}
			ui.Row().Key("busy").Style(style.Position(style.Absolute), style.Left(10), style.Top(0), style.Bottom(0), style.Align(style.Center)).PassThrough(true).Style(revealFade).
				Children(func() { a.ghBusyMark(12, col) })
		}
	})
}

// ghBusyMark is the mark of a Try Again that runs, size across: a ring
// that turns, or with less motion, the arrow, still.
func (a *app) ghBusyMark(size float32, col style.Color) {
	c := ui.Current()
	if c.Preferences().ReduceMotion {
		ui.Icon(iconRefresh).Key("busy-mark").Style(style.FontSize(size), style.TextColor(col))
		return
	}
	spinRing("busy-mark", size, col)
}

// githubEmpty is the view of a repository with no issue or pull request
// open.
func (a *app) githubEmpty(ctx *gitContext, o *git.GHOverview) {
	a.githubCard("gh-empty", iconCircleCheck, locales.GhNothingOpen(), o.Repo, time.Time{}, func() {
		if o.IssuesOn {
			ghPressed(ui.PrimaryButton(locales.GhNewIssue()).Style(style.Width(style.Fill)), func() {
				a.post(func() { a.newIssue(ctx) })
			})
		}
	})
}

// setDefaultRepo tells gh which repository, owner/name, the work tree is
// of, and reads it.
func (a *gitContext) setDefaultRepo(path string) {
	a.gitRead(locales.GhSettingDefault(path), func(r *git.Repo) error { return r.SetDefaultRepo(path) }, func() {
		a.git.gh.problem = git.GHFine
		a.refreshGitHubNow()
	})
}

// runInTerminal runs a command in a new terminal in dir, where terminals
// open.
func (a *app) runInTerminal(dir, command string) {
	s := a.startTerminal(dir)
	if s == nil {
		return
	}
	a.placeTerminal(s)
	s.term.Send([]byte(command + "\r"))
}

// placeTerminal shows a terminal started where terminalLocation says: in
// the panel, or in a tab of the file column.
func (a *app) placeTerminal(s *session) {
	if a.settings.TerminalLocation == "editor" {
		col := a.fileColumn()
		a.terminalTab(col, col.active+1, s, true)
		return
	}
	a.panelTerm = s
	a.window.PanelOpen, a.window.TerminalOpen = true, true
	a.rememberTabs()
	a.focusTerminal()
}

// ghSortedLabels is the names of labels, as they read in a prompt.
func ghSortedLabels(ls []git.GHLabel) []string {
	out := make([]string, 0, len(ls))
	for _, l := range ls {
		out = append(out, l.Name)
	}
	slices.Sort(out)
	return out
}
