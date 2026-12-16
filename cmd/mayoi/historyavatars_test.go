package main

import (
	"maps"
	"slices"
	"testing"

	"mayoi/internal/git"
)

func TestHistoryAvatarColorsDisambiguateInitials(t *testing.T) {
	first := git.Person{Name: "林小雨", Email: "author0@example.test"}
	second := git.Person{Name: "林青山", Email: "author5@example.test"}
	other := git.Person{Name: "Chris", Email: "chris@example.test"}
	history := []git.Commit{
		{Author: first.Name, Email: first.Email},
		{Author: second.Name, Email: second.Email},
		{Author: first.Name, Email: first.Email},
		{Author: other.Name, Email: other.Email},
	}
	for _, p := range []*palette{lightPalette(), darkPalette(), cursorLightPalette()} {
		if initials(first.Name) != initials(second.Name) ||
			avatarColor(p, first.Email+first.Name) != avatarColor(p, second.Email+second.Name) {
			t.Fatal("fixture must share an initial and collide in the default color")
		}
		colors := historyAvatarColors(p, history)
		if len(colors) != 3 || colors[first] == colors[second] {
			t.Fatalf("authors sharing initials got the same color: %v", colors)
		}
		if colors[other] != avatarColor(p, other.Email+other.Name) {
			t.Fatal("unrelated author's color changed")
		}
		reversed := slices.Clone(history)
		slices.Reverse(reversed)
		if !maps.Equal(colors, historyAvatarColors(p, reversed)) {
			t.Fatal("reordering history changed author colors")
		}
	}
}
