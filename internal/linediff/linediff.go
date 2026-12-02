// Package linediff compares two texts line by line, for the marks of the
// lines changed since a version of a file and for showing the changes.
package linediff

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// Kind is how a line differs from the base text.
type Kind uint8

const (
	Same Kind = iota
	Added
	Modified
	// Deleted marks a line that base lines were removed above, or below
	// for the last line.
	Deleted
	DeletedBelow
)

// maxEdits is how many lines the diff follows changes of before it gives
// up and marks the whole changed run modified.
const maxEdits = 4000

// Hunk is a run of lines of base a replaced by lines of b: ALen lines
// from line A of a by BLen lines from line B of b. One of the lengths may
// be 0, for lines added or removed.
type Hunk struct{ A, ALen, B, BLen int }

// Hunks returns the runs of lines that differ between base a and b, in
// order.
func Hunks(a, b []string) []Hunk {
	// The lines the texts start and end with in common are the same; the
	// diff runs on the rest, which an edit mostly makes small.
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	a, b = a[pre:len(a)-suf], b[pre:len(b)-suf]
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	ops, ok := myers(a, b)
	if !ok {
		return []Hunk{{pre, len(a), pre, len(b)}}
	}
	// Each run of removals and insertions between equal lines.
	var hunks []Hunk
	i, j := 0, 0 // in a and b
	for k := 0; k < len(ops); {
		if ops[k] == opEqual {
			i, j, k = i+1, j+1, k+1
			continue
		}
		del, ins := 0, 0
		for ; k < len(ops) && ops[k] != opEqual; k++ {
			if ops[k] == opDelete {
				del++
			} else {
				ins++
			}
		}
		hunks = append(hunks, Hunk{pre + i, del, pre + j, ins})
		i, j = i+del, j+ins
	}
	return hunks
}

// maxSplitCells is how many pairs of lines, a hunk's lines of a times its
// lines of b, Split weighs to match the lines of a hunk, past which the
// hunk stays whole.
const maxSplitCells = 40000

// alike is how alike two lines are, from 0 to 1, for Split to match them.
const alike = 0.5

// Split returns hunks of a against b with each hunk that replaces lines
// cut where its lines of a and of b match: a line of a and a line of b
// that share most of their words are a change of their own, across from
// each other, and the lines between such pairs another. So "A\nB" made
// "AX\nBX" is two changes rather than one, and a line inserted among
// lines edited leaves the others across from the lines they were.
func Split(a, b []string, hunks []Hunk) []Hunk {
	var out []Hunk
	for _, h := range hunks {
		if h.ALen == 0 || h.BLen == 0 || h.ALen*h.BLen > maxSplitCells || h.ALen == 1 && h.BLen == 1 {
			out = append(out, h)
			continue
		}
		out = append(out, split(a[h.A:h.A+h.ALen], b[h.B:h.B+h.BLen], h)...)
	}
	return out
}

// split cuts one hunk h, of lines a replaced by lines b, at the pairs of
// its lines that match best, in order.
func split(a, b []string, h Hunk) []Hunk {
	wa, wb := make([]map[string]int, len(a)), make([]map[string]int, len(b))
	for i, l := range a {
		wa[i] = words(l)
	}
	for j, l := range b {
		wb[j] = words(l)
	}
	// best[i][j] is the most the lines of a from i and of b from j match
	// by, in pairs that keep their order.
	n, m := len(a), len(b)
	best := make([]float64, (n+1)*(m+1))
	at := func(i, j int) *float64 { return &best[i*(m+1)+j] }
	sims := make([]float64, n*m)
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			s := similarity(wa[i], wb[j])
			sims[i*m+j] = s
			v := max(*at(i+1, j), *at(i, j+1))
			if s >= alike {
				v = max(v, *at(i+1, j+1)+s)
			}
			*at(i, j) = v
		}
	}
	var out []Hunk
	pi, pj := 0, 0 // where the lines not yet cut start
	cut := func(i, j int) {
		if i > pi || j > pj {
			out = append(out, Hunk{h.A + pi, i - pi, h.B + pj, j - pj})
		}
	}
	for i, j := 0, 0; i < n && j < m; {
		s := sims[i*m+j]
		switch {
		case s >= alike && *at(i, j) == *at(i+1, j+1)+s:
			cut(i, j)
			out = append(out, Hunk{h.A + i, 1, h.B + j, 1})
			i, j = i+1, j+1
			pi, pj = i, j
		case *at(i, j) == *at(i+1, j):
			i++
		default:
			j++
		}
	}
	cut(n, m)
	if len(out) < 2 {
		return []Hunk{h}
	}
	return out
}

// words counts the words and other characters of a line, past blanks.
func words(l string) map[string]int {
	out := map[string]int{}
	for _, t := range tokens(l) {
		if w := l[t.Start:t.End]; w[0] != ' ' && w[0] != '\t' {
			out[w]++
		}
	}
	return out
}

// similarity is how alike two lines are, of their words wa and wb:
// the share of their words they have in common, 1 for lines the same
// past their blanks.
func similarity(wa, wb map[string]int) float64 {
	na, nb := 0, 0
	for _, c := range wa {
		na += c
	}
	for _, c := range wb {
		nb += c
	}
	if na == 0 || nb == 0 {
		if na == nb {
			return 1
		}
		return 0
	}
	common := 0
	for w, c := range wa {
		common += min(c, wb[w])
	}
	return 2 * float64(common) / float64(na+nb)
}

// Lines returns the kind of each line of b, against base a.
func Lines(a, b []string) []Kind { return Marks(Hunks(a, b), len(b)) }

// Marks returns the kind of each of n lines of a text, of the hunks it
// differs from its base by: as many lines of a hunk as both sides have
// are modified, the rest added, or removed.
func Marks(hunks []Hunk, n int) []Kind {
	marks := make([]Kind, n)
	for _, h := range hunks {
		markRun(marks, h.B, h.ALen, h.BLen)
	}
	return marks
}

// Apply returns base a with the hunks of it chosen replaced by their
// lines of b.
func Apply(a, b []string, hunks []Hunk) []string {
	out := make([]string, 0, len(a))
	at := 0
	for _, h := range hunks {
		out = append(out, a[at:h.A]...)
		out = append(out, b[h.B:h.B+h.BLen]...)
		at = h.A + h.ALen
	}
	return append(out, a[at:]...)
}

// Span is a run of bytes of a line, from Start up to End.
type Span struct{ Start, End int }

// maxWordTokens is how long two lines are, in words, for Words to find
// the words that differ, rather than to say the whole lines do.
const maxWordTokens = 600

// Words returns the runs of line a and of line b that differ, word by
// word, of a line modified from a to b.
func Words(a, b string) (as, bs []Span) {
	return spans(a, b, tokens)
}

// Chars returns the runs of line a and of line b that differ, character
// by character, of a line modified from a to b.
func Chars(a, b string) (as, bs []Span) {
	return spans(a, b, runes)
}

// spans returns the runs of line a and of line b that differ, as the
// pieces split says they are made of.
func spans(a, b string, split func(string) []Span) (as, bs []Span) {
	ta, tb := split(a), split(b)
	if len(ta) > maxWordTokens || len(tb) > maxWordTokens {
		return []Span{{0, len(a)}}, []Span{{0, len(b)}}
	}
	sa, sb := make([]string, len(ta)), make([]string, len(tb))
	for i, t := range ta {
		sa[i] = a[t.Start:t.End]
	}
	for i, t := range tb {
		sb[i] = b[t.Start:t.End]
	}
	add := func(spans []Span, s Span) []Span {
		if n := len(spans); n > 0 && spans[n-1].End == s.Start {
			spans[n-1].End = s.End
			return spans
		}
		return append(spans, s)
	}
	for _, h := range Hunks(sa, sb) {
		for _, t := range ta[h.A : h.A+h.ALen] {
			as = add(as, t)
		}
		for _, t := range tb[h.B : h.B+h.BLen] {
			bs = add(bs, t)
		}
	}
	return as, bs
}

// maxMergeTokens is how long, in words, the three texts of a conflict
// are for Merge3 to merge them word by word.
const maxMergeTokens = 20000

// Merge3 merges the changes texts a and b each made to base, word by
// word, and reports whether it could: whether no word of base was
// changed by both, or each changed it the same way. Changes that touch
// count as both changing it, as Git counts lines.
func Merge3(base, a, b string) (string, bool) {
	tb, ta, tc := words3(base), words3(a), words3(b)
	if len(tb) > maxMergeTokens || len(ta) > maxMergeTokens || len(tc) > maxMergeTokens {
		return "", false
	}
	ha, hb := Hunks(tb, ta), Hunks(tb, tc)
	type change struct {
		h    Hunk
		with []string
	}
	var all []change
	i, j := 0, 0
	for i < len(ha) || j < len(hb) {
		var x, y *Hunk
		if i < len(ha) {
			x = &ha[i]
		}
		if j < len(hb) {
			y = &hb[j]
		}
		switch {
		case y == nil || x != nil && x.A+x.ALen < y.A:
			all = append(all, change{*x, ta[x.B : x.B+x.BLen]})
			i++
		case x == nil || y.A+y.ALen < x.A:
			all = append(all, change{*y, tc[y.B : y.B+y.BLen]})
			j++
		case x.A == y.A && x.ALen == y.ALen && slices.Equal(ta[x.B:x.B+x.BLen], tc[y.B:y.B+y.BLen]):
			all = append(all, change{*x, ta[x.B : x.B+x.BLen]})
			i, j = i+1, j+1
		default:
			return "", false
		}
	}
	var out strings.Builder
	at := 0
	for _, c := range all {
		for _, w := range tb[at:c.h.A] {
			out.WriteString(w)
		}
		for _, w := range c.with {
			out.WriteString(w)
		}
		at = c.h.A + c.h.ALen
	}
	for _, w := range tb[at:] {
		out.WriteString(w)
	}
	return out.String(), true
}

// words3 splits a text into the words Merge3 merges.
func words3(s string) []string {
	ts := tokens(s)
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = s[t.Start:t.End]
	}
	return out
}

// tokens splits a line into words, runs of blanks, and other characters
// one each.
func tokens(s string) []Span {
	var out []Span
	class := func(c byte) int {
		switch {
		case c == ' ' || c == '\t':
			return 1
		case c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80:
			return 2
		}
		return 0
	}
	for i := 0; i < len(s); {
		k, j := class(s[i]), i+1
		if k != 0 {
			for j < len(s) && class(s[j]) == k {
				j++
			}
		}
		out = append(out, Span{i, j})
		i = j
	}
	return out
}

// runes splits a line into its characters one each.
func runes(s string) []Span {
	out := make([]Span, 0, len(s))
	for i, r := range s {
		out = append(out, Span{i, i + utf8.RuneLen(r)})
	}
	return out
}

// markRun marks a run of del lines of the base replaced by ins lines at
// line at of the text.
func markRun(marks []Kind, at, del, ins int) {
	mod := min(del, ins)
	for n := range ins {
		if n < mod {
			marks[at+n] = Modified
		} else {
			marks[at+n] = Added
		}
	}
	if del > ins && len(marks) > 0 {
		switch at := at + ins; {
		case at < len(marks):
			if marks[at] == Same {
				marks[at] = Deleted
			}
		default:
			if marks[len(marks)-1] == Same {
				marks[len(marks)-1] = DeletedBelow
			}
		}
	}
}

type op uint8

const (
	opEqual op = iota
	opDelete
	opInsert
)

// myers returns the shortest edit script from a to b, by Myers' greedy
// algorithm, or false when it takes more than maxEdits.
func myers(a, b []string) ([]op, bool) {
	n, m := len(a), len(b)
	maxD := min(n+m, maxEdits)
	off := maxD + 1
	v := make([]int, 2*maxD+3)
	// trace keeps v of each step, the part of it in use, to walk back.
	var trace [][]int
	for d := 0; d <= maxD; d++ {
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || k != d && v[off+k-1] < v[off+k+1] {
				x = v[off+k+1] // down: an insertion
			} else {
				x = v[off+k-1] + 1 // right: a deletion
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x, y = x+1, y+1
			}
			v[off+k] = x
			if x >= n && y >= m {
				trace = append(trace, append([]int(nil), v[off-d-1:off+d+2]...))
				return backtrack(trace, n, m), true
			}
		}
		trace = append(trace, append([]int(nil), v[off-d-1:off+d+2]...))
	}
	return nil, false
}

// backtrack walks the trace of myers back from the end, and returns the
// script from the start.
func backtrack(trace [][]int, n, m int) []op {
	var ops []op
	x, y := n, m
	for d := len(trace) - 1; d > 0; d-- {
		prev := trace[d-1] // v of step d-1, from k = -d to d
		at := func(k int) int { return prev[k+d] }
		k := x - y
		var pk int
		if k == -d || k != d && at(k-1) < at(k+1) {
			pk = k + 1
		} else {
			pk = k - 1
		}
		px := at(pk)
		py := px - pk
		for x > px && y > py {
			ops = append(ops, opEqual)
			x, y = x-1, y-1
		}
		if x == px {
			ops = append(ops, opInsert)
		} else {
			ops = append(ops, opDelete)
		}
		x, y = px, py
	}
	for x > 0 && y > 0 {
		ops = append(ops, opEqual)
		x, y = x-1, y-1
	}
	for i, j := 0, len(ops)-1; i < j; i, j = i+1, j-1 {
		ops[i], ops[j] = ops[j], ops[i]
	}
	return ops
}
