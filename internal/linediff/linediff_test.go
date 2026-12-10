package linediff

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

// Lines returns the kind of each line of b, against base a.
func Lines(a, b []string) []Kind { return Marks(Hunks(a, b), len(b)) }

func TestMyersRebuildsTheText(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 500 {
		a := make([]string, r.IntN(30))
		for i := range a {
			a[i] = fmt.Sprint(r.IntN(6))
		}
		b := slices.Clone(a)
		for range r.IntN(8) {
			switch at := r.IntN(len(b) + 1); r.IntN(3) {
			case 0:
				b = slices.Insert(b, at, fmt.Sprint(r.IntN(6)))
			case 1:
				if at < len(b) {
					b = slices.Delete(b, at, at+1)
				}
			default:
				if at < len(b) {
					b[at] = "x"
				}
			}
		}
		ops, ok := myers(a, b)
		if !ok {
			t.Fatal("gave up")
		}
		var got []string
		i, j := 0, 0
		for _, o := range ops {
			switch o {
			case opEqual:
				if a[i] != b[j] {
					t.Fatalf("equal of %q and %q", a[i], b[j])
				}
				got = append(got, a[i])
				i, j = i+1, j+1
			case opDelete:
				i++
			case opInsert:
				got = append(got, b[j])
				j++
			}
		}
		if i != len(a) || !slices.Equal(got, b) {
			t.Fatalf("%v → %v: rebuilt %v", a, b, got)
		}
		if marks := Lines(a, b); len(marks) != len(b) {
			t.Fatalf("%d marks of %d lines", len(marks), len(b))
		}
	}
}

func TestLines(t *testing.T) {
	base := []string{"a", "b", "c", "d", "e"}
	for _, tc := range []struct {
		b    []string
		want []Kind
	}{
		{[]string{"a", "b", "c", "d", "e"}, []Kind{0, 0, 0, 0, 0}},
		{[]string{"a", "B", "c", "d", "e"}, []Kind{0, Modified, 0, 0, 0}},
		{[]string{"a", "b", "x", "y", "c", "d", "e"}, []Kind{0, 0, Added, Added, 0, 0, 0}},
		{[]string{"a", "d", "e"}, []Kind{0, Deleted, 0}},
		{[]string{"a", "b", "c"}, []Kind{0, 0, DeletedBelow}},
		{[]string{"a", "X", "Y", "Z", "e"}, []Kind{0, Modified, Modified, Modified, 0}},
	} {
		if got := Lines(base, tc.b); !slices.Equal(got, tc.want) {
			t.Errorf("%v: %v, want %v", tc.b, got, tc.want)
		}
	}
}

func BenchmarkLinesLargeFewEdits(b *testing.B) {
	a := make([]string, 100_000)
	for i := range a {
		a[i] = fmt.Sprintf("line %d", i)
	}
	c := slices.Clone(a)
	c[500], c[50_000] = "x", "y"
	c = slices.Insert(c, 70_000, "new")
	for b.Loop() {
		Lines(a, c)
	}
}

func TestApplyingAllHunksGivesTheText(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 500 {
		a := make([]string, r.IntN(30))
		for i := range a {
			a[i] = fmt.Sprint(r.IntN(6))
		}
		b := slices.Clone(a)
		for range r.IntN(8) {
			switch at := r.IntN(len(b) + 1); r.IntN(3) {
			case 0:
				b = slices.Insert(b, at, fmt.Sprint(r.IntN(6)))
			case 1:
				if at < len(b) {
					b = slices.Delete(b, at, at+1)
				}
			default:
				if at < len(b) {
					b[at] = "x"
				}
			}
		}
		hunks := Hunks(a, b)
		if got := Apply(a, b, hunks); !slices.Equal(got, b) {
			t.Fatalf("a %v b %v: applying %v gave %v", a, b, hunks, got)
		}
		if got := Apply(a, b, nil); !slices.Equal(got, a) {
			t.Fatalf("applying nothing gave %v", got)
		}
	}
}

func TestHunks(t *testing.T) {
	a := []string{"a", "b", "c", "d", "e"}
	b := []string{"a", "B", "c", "e", "f"}
	want := []Hunk{{1, 1, 1, 1}, {3, 1, 3, 0}, {5, 0, 4, 1}}
	if got := Hunks(a, b); !slices.Equal(got, want) {
		t.Fatalf("hunks %v, want %v", got, want)
	}
	// Applying one hunk only.
	if got := Apply(a, b, want[1:2]); !slices.Equal(got, []string{"a", "b", "c", "e"}) {
		t.Fatalf("applying the removal gave %v", got)
	}
}

func TestWords(t *testing.T) {
	a, b := "x := foo(bar, 1)", "x := foo(baz, 1, 2)"
	as, bs := Words(a, b)
	pick := func(s string, spans []Span) []string {
		var out []string
		for _, sp := range spans {
			out = append(out, s[sp.Start:sp.End])
		}
		return out
	}
	if got := pick(a, as); !slices.Equal(got, []string{"bar"}) {
		t.Errorf("removed %q", got)
	}
	if got := pick(b, bs); !slices.Equal(got, []string{"baz", ", 2"}) {
		t.Errorf("added %q", got)
	}
}

func TestChars(t *testing.T) {
	pick := func(s string, spans []Span) []string {
		var out []string
		for _, sp := range spans {
			out = append(out, s[sp.Start:sp.End])
		}
		return out
	}
	// A character changed within a word, where the words say the whole
	// word changed.
	as, bs := Chars("abcd", "abXd")
	if got := pick("abcd", as); !slices.Equal(got, []string{"c"}) {
		t.Errorf("removed %q", got)
	}
	if got := pick("abXd", bs); !slices.Equal(got, []string{"X"}) {
		t.Errorf("added %q", got)
	}
	// A character of its own, as words find it too.
	as, bs = Chars("foo bar", "foo baz")
	if got := pick("foo bar", as); !slices.Equal(got, []string{"r"}) {
		t.Errorf("removed %q", got)
	}
	if got := pick("foo baz", bs); !slices.Equal(got, []string{"z"}) {
		t.Errorf("added %q", got)
	}
	// The end of the line gone, and one added.
	as, bs = Chars("abcd", "abc")
	if got := pick("abcd", as); !slices.Equal(got, []string{"d"}) {
		t.Errorf("removed %q", got)
	}
	if got := pick("abc", bs); got != nil {
		t.Errorf("added %q", got)
	}
	as, bs = Chars("", "x")
	if got := pick("", as); got != nil {
		t.Errorf("removed %q", got)
	}
	if got := pick("x", bs); !slices.Equal(got, []string{"x"}) {
		t.Errorf("added %q", got)
	}
	// Text of another script counts characters, not bytes.
	as, bs = Chars("日本語", "日本")
	if got := pick("日本語", as); !slices.Equal(got, []string{"語"}) {
		t.Errorf("removed %q", got)
	}
	if got := pick("日本", bs); got != nil {
		t.Errorf("added %q", got)
	}
}

func TestSplitCutsAtLinesAlike(t *testing.T) {
	cases := []struct {
		a, b []string
		want []Hunk
	}{
		// Each line edited is a change of its own.
		{[]string{"a := 1", "b := 2"}, []string{"a := 10", "b := 20"},
			[]Hunk{{0, 1, 0, 1}, {1, 1, 1, 1}}},
		// A line inserted among lines edited leaves them across.
		{[]string{"x := one(a)", "y := two(b)"}, []string{"x := one(a, c)", "fmt.Println()", "y := two(b, c)"},
			[]Hunk{{0, 1, 0, 1}, {1, 0, 1, 1}, {1, 1, 2, 1}}},
		// Lines nothing alike stay one change.
		{[]string{"alpha", "beta"}, []string{"gamma", "delta"},
			[]Hunk{{0, 2, 0, 2}}},
	}
	for _, c := range cases {
		got := Split(c.a, c.b, Hunks(c.a, c.b))
		if !slices.Equal(got, c.want) {
			t.Errorf("%q → %q: %v, want %v", c.a, c.b, got, c.want)
		}
		if !slices.Equal(Apply(c.a, c.b, got), c.b) {
			t.Errorf("%q → %q: the pieces do not rebuild b", c.a, c.b)
		}
	}
}

func TestMerge3(t *testing.T) {
	cases := []struct {
		base, a, b, want string
		ok               bool
	}{
		// Different words of a line.
		{"x := f(a, b)", "y := f(a, b)", "x := f(a, c)", "y := f(a, c)", true},
		// Different lines of a run.
		{"one\ntwo\nthree", "ONE\ntwo\nthree", "one\ntwo\nTHREE", "ONE\ntwo\nTHREE", true},
		// The same change on both sides.
		{"a b", "a c", "a c", "a c", true},
		// The same word changed two ways.
		{"a b", "a c", "a d", "", false},
		// Two insertions at one place.
		{"a  b", "a x b", "a y b", "", false},
	}
	for _, c := range cases {
		got, ok := Merge3(c.base, c.a, c.b)
		if ok != c.ok || ok && got != c.want {
			t.Errorf("%q, %q, %q: %q %v, want %q %v", c.base, c.a, c.b, got, ok, c.want, c.ok)
		}
	}
}

func TestSplitRebuildsTheText(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	words := []string{"a", "b", "c", "x y", "x z", "f(a)", "f(b)", ""}
	for range 500 {
		a := make([]string, r.IntN(12))
		for i := range a {
			a[i] = words[r.IntN(len(words))]
		}
		b := make([]string, r.IntN(12))
		for i := range b {
			b[i] = words[r.IntN(len(words))]
		}
		hs := Split(a, b, Hunks(a, b))
		if !slices.Equal(Apply(a, b, hs), b) {
			t.Fatalf("%q → %q: %v does not rebuild b", a, b, hs)
		}
	}
}
