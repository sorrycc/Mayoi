package main

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/ui"

	"mayoi/internal/git"
)

func (a *gitContext) historyAvatarColor(cm *git.Commit) ui.Color {
	g, p := a.git, a.app.pal
	if g.historyAvatars == nil || g.historyAvatarGen != g.historyGen || g.historyAvatarPal != p {
		g.historyAvatars = historyAvatarColors(p, g.history)
		g.historyAvatarGen, g.historyAvatarPal = g.historyGen, p
	}
	if col, ok := g.historyAvatars[git.Person{Name: cm.Author, Email: cm.Email}]; ok {
		return col
	}
	return avatarColor(p, cm.Email+cm.Author)
}

// historyAvatarColors keeps the usual hash color when it is free for an
// author's initials. On a collision, it takes the next unused theme color.
// Sorting authors keeps the result independent of commit order.
func historyAvatarColors(p *palette, history []git.Commit) map[git.Person]ui.Color {
	people := make([]git.Person, 0)
	colors := make(map[git.Person]ui.Color)
	for _, cm := range history {
		who := git.Person{Name: cm.Author, Email: cm.Email}
		if _, seen := colors[who]; !seen {
			people = append(people, who)
			colors[who] = ui.Color{}
		}
	}
	slices.SortFunc(people, func(a, b git.Person) int {
		if c := cmp.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return cmp.Compare(a.Email, b.Email)
	})
	pal := avatarColors(p)
	used := make(map[string]map[ui.Color]bool)
	for _, who := range people {
		label := initials(who.Name)
		taken := used[label]
		if taken == nil {
			taken = make(map[ui.Color]bool)
			used[label] = taken
		}
		start := int(avatarColorHash(who.Email+who.Name) % uint32(len(pal)))
		color := pal[start]
		for i := range len(pal) {
			if next := pal[(start+i)%len(pal)]; !taken[next] {
				color = next
				break
			}
		}
		taken[color] = true
		colors[who] = color
	}
	return colors
}
