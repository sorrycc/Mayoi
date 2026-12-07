package main

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/agents"
	"mayoi/internal/bg"
	"mayoi/internal/git"
	"mayoi/locales"
)

// coAuthorAgents are the agents co-authors are, by name and email, matched
// once: the rows of the history ask each frame. Only the main thread asks.
var coAuthorAgents = map[git.Person]agents.Harness{}

// coAuthorAgent is the first of a commit's co-authors that is an agent,
// false for none.
func coAuthorAgent(cs []git.Person) (agents.Harness, bool) {
	for _, p := range cs {
		h, ok := coAuthorAgents[p]
		if !ok {
			h, _ = agents.HarnessOfCoAuthor(p.Name, p.Email)
			coAuthorAgents[p] = h
		}
		if h != "" {
			return h, true
		}
	}
	return "", false
}

// coAuthorNames are the names of a commit's co-authors, for people.
func coAuthorNames(cs []git.Person) string {
	names := make([]string, len(cs))
	for i, p := range cs {
		names[i] = p.Name
	}
	return strings.Join(names, ", ")
}

// commitAvatar is the circle of the initials of a commit's author, size
// wide, with the mark of the agent that helped make it, if one did, on
// its lower right, cut out of the avatar by a ring of the color behind
// it, ring.
func (a *app) commitAvatar(author, email string, cos []git.Person, size float32, ring style.Color) {
	p := a.pal
	col := avatarColor(p, email+author)
	box := ui.Box().Style(style.Width(size), style.Height(size)).Style(style.NoShrink(true)).Draw(func(pt *ui.Painter, b ui.Rect) {
		pt.Fill(b, col.Alpha(0.22), b.W/2)
		paintInitials(pt, b, author, size*0.47, col)
	})
	h, ok := coAuthorAgent(cos)
	if !ok {
		return
	}
	icon, tint := agentIcon(p, h)
	// A disc of the agent's color, its mark cut out of it in the color
	// behind, as large as the avatar leaves legible.
	d := float32(int(size*0.64 + 0.5))
	box.Children(func() {
		ui.Box().Style(style.Position(style.Absolute), style.Right(-d/3-1), style.Bottom(-d/3-1), style.Radius((d+2)/2), style.Background(ring), style.Justify(style.Center), style.Align(style.Center)).Style(style.Width(d+2), style.Height(d+2)).
			Children(func() {
				ui.Box().Style(style.Width(d), style.Height(d)).Style(style.Radius(d/2), style.Background(tint), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
					ui.Icon(icon).Style(style.FontSize(d*0.78), style.TextColor(ring))
				})
			})
	})
}

// withoutCoAuthorLines is a commit's message without its Co-authored-by
// lines, which its card says by its author.
func withoutCoAuthorLines(body string) string {
	lines := strings.Split(body, "\n")
	out := lines[:0]
	for _, l := range lines {
		k, _, ok := strings.Cut(strings.TrimSpace(l), ":")
		if ok && strings.EqualFold(strings.TrimSpace(k), "Co-authored-by") {
			continue
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// commitStatRead is how much a commit changed, as it is read.
type commitStatRead struct {
	stat    git.CommitStat
	loading bool
	failed  bool
}

// wantCommitStat has how much a commit changed read, in the background,
// once, and returns it as it is so far.
func (a *gitContext) wantCommitStat(cm git.Commit) *commitStatRead {
	s := a.scm
	if read := s.commitStats[cm.Hash]; read != nil {
		return read
	}
	read := &commitStatRead{loading: true}
	r := a.git.repo
	if r == nil {
		read.loading, read.failed = false, true
		return read
	}
	if s.commitStats == nil {
		s.commitStats = map[string]*commitStatRead{}
	}
	s.commitStats[cm.Hash] = read
	bg.Go(func() {
		defer recoverCrash()
		st, err := r.CommitStat(cm)
		a.app.post(func() {
			read.loading, read.stat, read.failed = false, st, err != nil
		})
	})
	return read
}

// commitCardW is how wide the card of a commit of the history is, the
// same for every commit, so it does not change size as its numbers come.
const commitCardW = 288

// besideSidebar attaches a card to row of the sidebar on the side away from
// the window's edge, over the editor: its right, or its left while the
// sidebar is on the right.
// placement is not yet available.
func (a *app) besideSidebar(tip, row ui.Element) {}

// commitHoverCard is the card that shows as the pointer rests on a
// commit's row: who made it, and with whom, then its hash, how much it
// changed, when, its branches and tags, and what else its row's tip said,
// extra.
func (a *gitContext) commitHoverCard(row ui.Element, cm *git.Commit, extra []string) {
	app := a.app
	p := app.pal
	ui.TooltipBase(row, cm.Subject, func(tip ui.Element) {
		app.besideSidebar(tip, row)
		fadeIn(app.floating(tip, false)).Style(style.Radius(10), style.Width(commitCardW))
		surface := style.Palette.Surface
		stat := a.wantCommitStat(*cm)
		tip.Children(func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Padding(12, 14, 10, 14)).Children(func() {
				app.commitAvatar(cm.Author, cm.Email, cm.CoAuthors, 28, surface)
				ui.Column().Style(style.Gap(2), style.Grow(1), style.MinWidth(0)).Children(func() {
					ui.Text(cm.Author).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.text), style.SingleLine(true))
					if len(cm.CoAuthors) > 0 {
						ui.Text(locales.ScmCoAuthoredWith(coAuthorNames(cm.CoAuthors))).Style(style.FontSize(11.5), style.TextColor(p.muted), style.MaxLines(2))
					}
				})
			})
			ui.Text(cm.Subject).Style(style.FontSize(12), style.TextColor(p.text), style.MaxLines(3), style.Padding(0, 14, 10, 14))
			ui.Box().Style(style.Height(1), style.Background(p.border), style.NoShrink(true))
			ui.Column().Style(style.Gap(6), style.Padding(10, 14, 12, 14)).Children(func() {
				field := func(name string, value func()) {
					ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Height(18)).Children(func() {
						ui.Text(name).Style(style.FontSize(11.5), style.TextColor(p.muted), style.NoShrink(true))
						ui.Spacer()
						ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Children(value)
					})
				}
				num := func(s string, col style.Color) {
					ui.Text(s).Style(style.FontSize(11.5), style.TextColor(col), style.FontFeatures("tnum"), style.SingleLine(true), style.NoShrink(true))
				}
				field(locales.ScmCardCommit(), func() {
					ui.Text(cm.Short()).Style(style.Font(app.font.family), style.FontSize(11.5), style.TextColor(p.text), style.SingleLine(true))
				})
				field(locales.ScmCardChanged(), func() {
					switch {
					case stat.loading:
						ui.Box().Style(style.Width(72), style.Height(8)).Style(style.Radius(4), style.Background(p.hover))
					case stat.failed:
						num("—", p.faint)
					default:
						num(locales.ScmCardFiles(stat.stat.Files), p.text)
						num("+"+strconv.Itoa(stat.stat.Added), p.addedFg)
						num("−"+strconv.Itoa(stat.stat.Deleted), p.removedFg)
					}
				})
				field(locales.ScmCardCommitted(), func() {
					ui.Text(ago(cm.Time, time.Now())).Style(style.FontSize(11.5), style.TextColor(p.text), style.SingleLine(true))
				})
				if badges := refBadges(cm.Refs); len(badges) > 0 {
					names := make([]string, len(badges))
					for i, b := range badges {
						names[i] = b.label()
					}
					field(locales.ScmCardBranch(), func() {
						ui.Text(strings.Join(names, ", ")).Style(style.FontSize(11.5), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
					})
				}
				for _, s := range extra {
					ui.Text(s).Style(style.FontSize(11.5), style.TextColor(p.muted), style.SingleLine(true))
				}
			})
		})
	})
}
