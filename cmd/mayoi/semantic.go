package main

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"mayoi/internal/bg"
	"mayoi/internal/highlight"
	"mayoi/internal/lsp"
)

type semToken struct {
	start, end int
	kind       highlight.Kind
	italic     bool
}

// semanticState caches LSP semantic tokens for one document, keyed by 0-based
// line number with rune offsets. Safe for concurrent access.
type semanticState struct {
	mu      sync.Mutex
	version uint64
	gen     uint64
	reqSeq  uint64
	timer   *time.Timer
	lines   map[int][]semToken
}

func (s *semanticState) Gen() uint64 {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gen
}

func (s *semanticState) Line(line int, version uint64) []semToken {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.version != version || s.lines == nil {
		return nil
	}
	return s.lines[line]
}

func (s *semanticState) clear() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.reqSeq++
	if s.lines != nil {
		s.lines = nil
		s.gen++
	}
	s.mu.Unlock()
}

// mapSemanticKind maps an LSP semantic token type and modifiers to a Mayoi
// highlight.Kind and italic flag.
func mapSemanticKind(lang, text, tokType string, mods []string) (highlight.Kind, bool, bool) {
	lang = strings.ToLower(lang)
	hasMod := func(name string) bool { return slices.Contains(mods, name) }
	defaultLib := hasMod("defaultLibrary") || hasMod("builtin")
	readonly := hasMod("readonly")
	isCpp := lang == "c" || lang == "c++" || lang == "cpp" || lang == "objective-c" || lang == "objective-c++"
	isPy := strings.HasPrefix(lang, "python")

	switch tokType {
	case "selfParameter", "clsParameter":
		return highlight.Self, true, true
	case "parameter":
		if isPy && (text == "self" || text == "cls") {
			return highlight.Self, true, true
		}
		if hasMod("keywordArgument") {
			return highlight.Variable, true, true
		}
		return highlight.Parameter, true, true
	case "class":
		if defaultLib && !isCpp {
			return highlight.BuiltinType, false, true
		}
		return highlight.Type, false, true
	case "type":
		if defaultLib {
			return highlight.BuiltinType, false, true
		}
		return highlight.Type, false, true
	case "struct", "enum", "interface", "namespace", "module", "typeParameter",
		"typeAlias", "referenceType", "genericType", "valueType", "templateType":
		return highlight.Type, false, true
	case "magicFunction":
		return highlight.MagicFunc, false, true
	case "function", "method", "templateFunction":
		if isPy && len(text) > 4 && strings.HasPrefix(text, "__") && strings.HasSuffix(text, "__") {
			return highlight.MagicFunc, false, true
		}
		return highlight.Function, false, true
	case "macro", "enumMember", "builtinConstant":
		return highlight.Constant, false, true
	case "decorator":
		return highlight.Attribute, false, true
	case "variable":
		if hasMod("callable") {
			return highlight.Function, false, true
		}
		if readonly {
			return highlight.Constant, false, true
		}
		return highlight.Variable, false, true
	case "property":
		if readonly {
			return highlight.Constant, false, true
		}
		return highlight.Variable, false, true
	case "keyword", "modifier":
		return highlight.Keyword, false, true
	case "string":
		return highlight.String, false, true
	case "number":
		return highlight.Number, false, true
	case "comment":
		return highlight.Comment, true, true
	case "operator":
		return highlight.Operator, false, true
	}
	return highlight.Plain, false, false
}

// scheduleSemanticTokens requests textDocument/semanticTokens/full for d from
// its active language server. Debounces typing edits while fetching promptly on
// open, save, and server startup.
func (a *app) scheduleSemanticTokens(d *document, immediate bool) {
	if d == nil || d.path == "" || d.buf == nil {
		return
	}
	s := a.lspFor(d, false)
	c := s.live()
	if c == nil || !c.HasSemanticTokens() {
		return
	}
	if d.sem == nil {
		d.sem = &semanticState{}
	}
	st := d.sem
	st.mu.Lock()
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
	st.reqSeq++
	seq := st.reqSeq
	st.mu.Unlock()

	run := func() {
		a.post(func() {
			if d.buf == nil {
				return
			}
			s := a.lspFor(d, false)
			c := s.live()
			if c == nil || !c.HasSemanticTokens() {
				return
			}
			snap := d.buf.Snapshot()
			version := snap.Version()
			uri := serverURI(d.path)
			lang := languageOf(d)
			text := snap.String()
			bg.Go(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				defer cancel()
				c.Open(uri, lang, text)
				raw, err := c.SemanticTokensFull(ctx, uri)
				if err != nil {
					return
				}
				lines := buildSemanticLines(lang, snap, raw)
				st.mu.Lock()
				if st.reqSeq != seq {
					st.mu.Unlock()
					return
				}
				st.version = version
				st.lines = lines
				st.gen++
				st.mu.Unlock()
				a.invalidate()
			})
		})
	}

	if immediate {
		run()
		return
	}
	st.mu.Lock()
	st.timer = time.AfterFunc(180*time.Millisecond, run)
	st.mu.Unlock()
}

func buildSemanticLines(lang string, snap ui.TextSnapshot, raw []lsp.SemanticToken) map[int][]semToken {
	if len(raw) == 0 {
		return nil
	}
	lineCount := snap.LineCount()
	out := make(map[int][]semToken)
	cachedLine := -1
	var cachedText string
	var cachedRunes []rune
	for _, rt := range raw {
		if rt.Line < 0 || rt.Line >= lineCount || rt.Length <= 0 {
			continue
		}
		if rt.Line != cachedLine {
			s, e := snap.LineRange(rt.Line)
			cachedLine = rt.Line
			cachedText = snap.Slice(s, e)
			cachedRunes = []rune(cachedText)
		}
		start := utf16ToRunes(cachedText, rt.Start)
		end := utf16ToRunes(cachedText, rt.Start+rt.Length)
		if start < 0 {
			start = 0
		}
		if end > len(cachedRunes) {
			end = len(cachedRunes)
		}
		if end <= start {
			continue
		}
		tokText := string(cachedRunes[start:end])
		kind, italic, ok := mapSemanticKind(lang, tokText, rt.Type, rt.Modifiers)
		if !ok {
			continue
		}
		out[rt.Line] = append(out[rt.Line], semToken{
			start:  start,
			end:    end,
			kind:   kind,
			italic: italic,
		})
	}
	return out
}

type styledToken struct {
	start, end int
	kind       highlight.Kind
	italic     bool
}

// mergeLineTokens overlays LSP semantic tokens onto lexical tokens on one line,
// keeping lexical strings and comments intact.
func mergeLineTokens(lex []highlight.Token, sem []semToken) []styledToken {
	base := make([]styledToken, 0, len(lex)+len(sem))
	for _, t := range lex {
		base = append(base, styledToken{
			start: t.Start,
			end:   t.End,
			kind:  t.Kind,
		})
	}
	if len(sem) == 0 {
		return base
	}
	var filtered []styledToken
	bi := 0
	for _, st := range sem {
		for bi < len(base) && base[bi].end <= st.start {
			bi++
		}
		protected := false
		for k := bi; k < len(base) && base[k].start < st.end; k++ {
			if base[k].kind == highlight.String || base[k].kind == highlight.Comment {
				protected = true
				break
			}
		}
		if !protected {
			filtered = append(filtered, styledToken(st))
		}
	}
	if len(filtered) == 0 {
		return base
	}
	out := make([]styledToken, 0, len(base)+len(filtered))
	i, j := 0, 0
	var cur styledToken
	hasCur := false
	nextBase := func() bool {
		if hasCur {
			return true
		}
		if i >= len(base) {
			return false
		}
		cur = base[i]
		i++
		hasCur = true
		return true
	}
	for j < len(filtered) {
		ov := filtered[j]
		for nextBase() && cur.end <= ov.start {
			out = append(out, cur)
			hasCur = false
		}
		if nextBase() && cur.start < ov.start {
			out = append(out, styledToken{start: cur.start, end: ov.start, kind: cur.kind, italic: cur.italic})
			cur.start = ov.start
		}
		out = append(out, ov)
		for nextBase() && cur.end <= ov.end {
			hasCur = false
		}
		if hasCur && cur.start < ov.end {
			cur.start = ov.end
		}
		j++
	}
	for nextBase() {
		out = append(out, cur)
		hasCur = false
	}
	return out
}
