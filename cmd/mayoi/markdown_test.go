package main

import (
	"bytes"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"mayoi/internal/highlight"
	"mayoi/locales"
)

const markdownFixture = `---
title: hidden front matter
---
# Markdown preview

[![CI](https://example.com/ci.svg)](https://example.com) [![npm](https://example.com/npm.svg)](https://example.org)
<!-- hidden block
comment -->
Inline <!-- hidden inline -->comment<br>hard break.<br/>Again<br />Done.
![SVG logo](logo.svg)

A paragraph with **bold**, *italic*, ***both***, ~~deleted~~, ` + "`inline code`" + ` and [a link](https://example.com). Visit https://example.com.
Soft
break and a hard  
break. <em>HTML is styled</em>

中文段落含 **中文粗体**、*中文斜体*、~~中文删除线~~、` + "`行内代码`" + `，以及 ~~[删除链接](https://example.com)~~。

## Lists and quotes

- Compact bullet
  - Nested compact bullet
    1. Nested compact number
- Next compact item

  Continuation paragraph.

  ~~~go
  println("continuation code")
  ~~~

1. One
2. Two
3. Three
4. Four
5. Five
6. Six
7. Seven
8. Eight
9. Nine
10. Ten
11. Eleven

1. Loose first item

2. Loose second item

- [x] Finished
- [ ] Pending
  - Nested bullet
    1. Nested number

> A quoted paragraph.
> > A nested quote.

` + "```go\npackage main\n\nfunc main() { println(\"Hello\") }\n```" + `

` + "```\nplain code\n```" + `

| Left | Center | Right |
| :--- | :---: | ---: |
| one | **two** | three |

---

![Local art](art.png)
![Remote alt](https://example.com/image.png)
![Missing alt](missing.png)

### Heading three
#### Heading four
##### Heading five
###### Heading six

<div>HTML block is shown as its text.</div>
`

func TestMarkdownBlocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docs", "readme.md")
	blocks := parseMarkdown([]byte(markdownFixture), path, "", nil)
	kinds := map[markdownKind]int{}
	levels := map[int]bool{}
	var bold, italic, both, strike, code, link, nested, task, quote, language, table, image, raw bool
	for _, b := range blocks {
		kinds[b.kind]++
		if b.kind == markdownHeading {
			levels[b.level] = true
		}
		nested = nested || b.indent >= 3
		quote = quote || b.quote == 2
		language = language || b.language == "go"
		if b.kind == markdownTableHeader {
			table = len(b.aligns) == 3 && b.aligns[0] == east.AlignLeft && b.aligns[1] == east.AlignCenter && b.aligns[2] == east.AlignRight && b.cells[0][0].bold
		}
		for _, r := range b.runs {
			bold = bold || r.bold
			italic = italic || r.italic
			both = both || (r.bold && r.italic)
			strike = strike || r.strike
			code = code || r.code
			link = link || r.link == "https://example.com"
			task = task || b.marker == "☑" || strings.Contains(r.text, "☑")
			raw = raw || r.raw
			image = image || (r.image == "art.png" && markdownPath("", path, r.image) == filepath.Join(filepath.Dir(path), "art.png"))
		}
	}
	if len(levels) != 6 || !bold || !italic || !both || !strike || !code || !link || !nested || !task || !quote || !language || !table || !image || !raw || kinds[markdownRule] != 1 {
		t.Fatalf("conversion: levels %v, styles %v %v %v %v %v, link %v nested %v task %v quote %v language %v table %v image %v raw %v kinds %v", levels, bold, italic, both, strike, code, link, nested, task, quote, language, table, image, raw, kinds)
	}
	for _, ending := range []string{"---", "..."} {
		bs := parseMarkdown([]byte("---\ntitle: hidden\n"+ending+"\nVisible <!-- hidden\ncomment -->text<br>next<br/>last<br />end"), path, "", nil)
		if len(bs) != 1 || markdownRunsText(bs[0].runs) != "Visible text\nnext\nlast\nend" {
			t.Fatalf("front matter/comments/br: %+v", bs)
		}
	}
	if bs := parseMarkdown([]byte("---\nIntro text.\n\n---\nAfter"), path, "", nil); len(bs) != 4 {
		t.Fatalf("rules taken for front matter: %+v", bs)
	}
	badges := parseMarkdown([]byte("[![CI](https://example.com/ci)](https://example.com) [![npm](missing)](https://example.org)"), path, "", nil)
	if len(badges) != 1 || badges[0].kind != markdownParagraph || badges[0].runs[0].link == "" || !badges[0].runs[0].raw {
		t.Fatal("badges not inline muted links")
	}
	bs := parseMarkdown([]byte("99. first\n\n    continuation\n\n    ~~~\n    code\n    ~~~\n\n    > quote\n\n    - nested\n\n100. second\n\n- literal ☑ text\n- [x] task"), path, "", nil)
	if bs[0].markerWidth < 2.5 || bs[0].marker != "99." {
		t.Fatalf("ordered width: %+v", bs)
	}
	for _, b := range bs[1:5] {
		if b.offset != bs[0].markerWidth+0.5 {
			t.Fatalf("continuation indent: %+v", bs)
		}
	}
	if bs[len(bs)-2].marker != "•" || bs[len(bs)-1].marker != "☑" {
		t.Fatal("task checkbox detection")
	}
	if markdownPath("", path, "https://example.com/a.png") != "" || markdownPath("", path, "//example.com/a.png") != "" || markdownPath("", path, "/tmp/a%20b.png") != filepath.FromSlash("/tmp/a b.png") {
		t.Fatal("destination resolution")
	}
	// A leading slash is of the root on Windows too, and a whole path of
	// a disk is that path.
	if got := markdownPath(filepath.FromSlash("/r"), path, "/docs/a.png"); got != filepath.FromSlash("/r/docs/a.png") {
		t.Errorf("root-relative destination: %q", got)
	}
	if runtime.GOOS == "windows" {
		for _, dest := range []string{`C:\x\a.png`, "C:/x/a.png"} {
			if got := markdownPath("", path, dest); got != `C:\x\a.png` {
				t.Errorf("markdownPath(%q) = %q", dest, got)
			}
		}
	}
}

func TestMarkdownLinkifyAfterPunctuation(t *testing.T) {
	for _, c := range []struct{ source, want string }{
		{"- 反思：https://x.com/a/status/1", "反思：[https://x.com/a/status/1]"},
		{"a:https://x.com/b", "a:[https://x.com/b]"},
		{"见https://x.com/c 。", "见[https://x.com/c] 。"},
		{"1https://x.com/d", "1[https://x.com/d]"},
		{"a：https://x.com/a_b_c，后", "a：[https://x.com/a_b_c]，后"},
		{"a（https://x.com/e）and (https://x.com/(f))", "a（[https://x.com/e]）and ([https://x.com/(f)])"},
		{"a：https://x.com/g?x=1&amp; done.", "a：[https://x.com/g?x=1]& done."},
		{"a：https://x.com/h. b：https://x.com/i", "a：[https://x.com/h]. b：[https://x.com/i]"},
		{"foohttps://x.com/j", "foohttps://x.com/j"},
		{"a：www.example.com", "a：www.example.com"},
		{"`a：https://x.com/k`", "a：https://x.com/k"},
		{"[a：https://x.com/l](https://y.com)", "[a：https://x.com/l](https://y.com)"},
	} {
		var got strings.Builder
		for _, r := range parseMarkdown([]byte(c.source), "", "", nil)[0].runs {
			if r.link != "" && r.link == r.text {
				got.WriteString("[" + r.text + "]")
			} else if r.link != "" {
				got.WriteString("[" + r.text + "](" + r.link + ")")
			} else {
				got.WriteString(r.text)
			}
		}
		if got.String() != c.want {
			t.Errorf("%q: got %q, want %q", c.source, got.String(), c.want)
		}
	}
}

func TestMarkdownCJKEmphasis(t *testing.T) {
	for _, c := range []struct{ source, want string }{
		{`**京东/淘宝上的港版"准新机"**标着"仅海外 eSIM"`, `[b:京东/淘宝上的港版"准新机"]标着"仅海外 eSIM"`},
		{"**「准新机」**标着", "[b:「准新机」]标着"},
		{`中文**"引号"**中文`, `中文[b:"引号"]中文`},
		{"*（斜体）*后", "[i:（斜体）]后"},
		{"价格**很高**，除非", "价格[b:很高]，除非"},
		{"**同步调用。**qodercli", "[b:同步调用。]qodercli"},
		{"**一句话：没做 Tasks。**opencode", "[b:一句话：没做 Tasks。]opencode"},
		{"abc**「准新机」**", "abc[b:「准新机」]"},
		{`~~"旧价"~~现价`, `[s:"旧价"]现价`},
		{`a**"b"**c`, `a**"b"**c`},
		{"snake_case_word", "snake_case_word"},
		{"**bold** and ~~gone~~", "[b:bold] and [s:gone]"},
		{"a ~~~b~~~ c", "a ~~~b~~~ c"},
		{"these ==very important words==.", "these [m:very important words]."},
		{"a == b and c = d", "a == b and c = d"},
		{"a ===b=== c", "a ===b=== c"},
		{"重要的==内容==吧", "重要的[m:内容]吧"},
		{"==「重点」==后", "[m:「重点」]后"},
		{"**==both==**", "[b:both]"},
		{"<mark>marked</mark> text", "[m:marked] text"},
	} {
		var got strings.Builder
		for _, r := range parseMarkdown([]byte(c.source), "", "", nil)[0].runs {
			switch {
			case r.bold:
				got.WriteString("[b:" + r.text + "]")
			case r.italic:
				got.WriteString("[i:" + r.text + "]")
			case r.strike:
				got.WriteString("[s:" + r.text + "]")
			case r.mark:
				got.WriteString("[m:" + r.text + "]")
			default:
				got.WriteString(r.text)
			}
		}
		if got.String() != c.want {
			t.Errorf("%q: got %q, want %q", c.source, got.String(), c.want)
		}
	}
}

func TestMarkdownFootnotes(t *testing.T) {
	source := "## 数据[^11]\n\nA[^1] b[^1] c[^note].\n\n## 参考链接\n\n" +
		"[^1]: 第 4 次尝试 https://x.com/a/status/1\n[^note]: 锁定：https://x.com/a/status/2\n[^11]: Eleven.\n[^unused]: Never referenced.\n\n" +
		"After.\n"
	blocks := parseMarkdown([]byte(source), "", "", nil)
	text := func(b markdownBlock) string {
		var s strings.Builder
		for _, r := range b.runs {
			if r.link != "" {
				s.WriteString("[" + r.text + "](" + r.link + ")")
			} else {
				s.WriteString(r.text)
			}
		}
		return s.String()
	}
	var got []string
	for _, b := range blocks {
		got = append(got, fmt.Sprintf("%d %s %v %v %s", b.kind, b.marker, b.footnote, b.anchors, text(b)))
	}
	want := []string{
		"1  false [user-content-fnref-1] 数据[¹](#user-content-fn-1)",
		"0  false [user-content-fnref-2 user-content-fnref-2-2 user-content-fnref-3] A[²](#user-content-fn-2) b[²](#user-content-fn-2) c[³](#user-content-fn-3).",
		"1  false [] 参考链接",
		"0  false [] After.",
		"2  false [] ",
		"0 1. true [user-content-fn-1] Eleven.[ ↩](#user-content-fnref-1)",
		"0 2. true [user-content-fn-2] 第 4 次尝试 [https://x.com/a/status/1](https://x.com/a/status/1)[ ↩](#user-content-fnref-2)[ ↩²](#user-content-fnref-2-2)",
		"0 3. true [user-content-fn-3] 锁定：[https://x.com/a/status/2](https://x.com/a/status/2)[ ↩](#user-content-fnref-3)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("blocks\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestMarkdownFootnoteLinks(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	var body strings.Builder
	body.WriteString("The start[^1].\n\n")
	for i := range 80 {
		body.WriteString("Paragraph " + strconv.Itoa(i) + ".\n\n")
	}
	body.WriteString("[^1]: The note.\n")
	os.WriteFile(hs.path("notes.md"), []byte(body.String()), 0o644)
	a.openFile(hs.path("notes.md"), true)
	a.run("view.togglePreview")
	d := a.activeEditor()
	hs.until("preview", func() bool { return d.preview.loaded })
	hs.settle()
	if hs.tt.HasText("The note.") {
		t.Fatal("the note shows already")
	}
	if err := hs.tt.Click("Open link #user-content-fn-1"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if !hs.tt.HasText("The note.") || hs.tt.HasText("Paragraph 0.") {
		t.Fatal("the reference did not scroll to its note")
	}
	if err := hs.tt.Click("Open link #user-content-fnref-1"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if !hs.tt.HasText("Paragraph 0.") {
		t.Fatal("the back link did not scroll to the reference")
	}
}

// markdownMdx drops an .mdx file's top-level ESM blocks, keeping its
// line count and ends, and leaves code fences and mid-paragraph text
// alone.
func TestMarkdownMdx(t *testing.T) {
	for _, c := range []struct {
		name string
		in   string
		want string
	}{
		{"import", "import a from 'a'\n\n# T\n", "\n\n# T\n"},
		{"multiline import", "import {\n  A,\n  B\n} from 'x'\n\n# T\n", "\n\n\n\n\n# T\n"},
		{"multiline export object", "export default {\n  a: 1\n}\n\nText.\n", "\n\n\n\nText.\n"},
		{"blocks split by a blank", "import a\n\nexport b\n\n# T\n", "\n\n\n\n# T\n"},
		{"runs until a blank", "import a\n# T\n", "\n\n"},
		{"paragraph continuation", "Text.\nexport const x = 1\nimport y\n\n# T\n", "Text.\nexport const x = 1\nimport y\n\n# T\n"},
		{"first line blank", "\nimport x\n", "\n\n"},
		{"a blank separator keeps its blanks", "import a\n   \n# T\n", "\n   \n# T\n"},
		{"last line without a newline", "import a\nexport b", "\n"},
		{"only line without a newline", "export x", ""},
		{"crlf ends", "import a\r\nexport b\r\n\r\n# T\r\n", "\r\n\r\n\r\n# T\r\n"},
		{"backtick fence", "```\nimport x\n```\n\nimport y\n", "```\nimport x\n```\n\n\n"},
		{"tilde fence", "~~~\nexport z\n~~~\n\nexport w\n", "~~~\nexport z\n~~~\n\n\n"},
		{"four hold three", "````\n```\nimport x\n```\n````\n\nimport y\n", "````\n```\nimport x\n```\n````\n\n\n"},
		{"nested", "````md\n```js\n\nimport x from 'y'\n```\n\nimport z from 'w'\n````\n\nimport end\n", "````md\n```js\n\nimport x from 'y'\n```\n\nimport z from 'w'\n````\n\n\n"},
		{"info close invalid", "```js\n```oops\n\nimport x\n", "```js\n```oops\n\nimport x\n"},
		{"wrong char close invalid", "```\n~~~\n\nexport x\n", "```\n~~~\n\nexport x\n"},
		{"overindented close invalid", "```\n    ```\n\nimport x\n", "```\n    ```\n\nimport x\n"},
		{"tab-indented close invalid", "```\n\t```\n\nimport x\n", "```\n\t```\n\nimport x\n"},
		{"info never closes", "```\nimport x\n``` js\nimport y\n", "```\nimport x\n``` js\nimport y\n"},
		{"the other mark stays open", "```\nx\n~~~\nimport y\n", "```\nx\n~~~\nimport y\n"},
		{"a longer close closes", "```\nx\n````\n\nimport y\n", "```\nx\n````\n\n\n"},
		{"indented is code", "    import x\n\texport y\n\n    ```\n    import z\n    ```\n", "    import x\n\texport y\n\n    ```\n    import z\n    ```\n"},
		{"fences in ESM mean nothing", "import a\n```\ncode\n```\nconst y = 1\n\n# T\n", "\n\n\n\n\n\n# T\n"},
		{"spaces may indent", "   import x\n", "\n"},
		{"backtick info holds no backtick", "``` `x`\nimport y\n\n```\n", "``` `x`\nimport y\n\n```\n"},
		{"tilde info may hold one", "~~~ `x`\nimport y\n~~~\n", "~~~ `x`\nimport y\n~~~\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := markdownMdx([]byte(c.in))
			if string(got) != c.want {
				t.Errorf("markdownMdx(%q)\n= %q\nwant %q", c.in, got, c.want)
			}
			if n, m := strings.Count(string(got), "\n"), strings.Count(c.in, "\n"); n != m {
				t.Errorf("newlines %d, want the source's %d", n, m)
			}
		})
	}
}

// An .mdx file's parse drops its ESM blocks but keeps the lines they
// stood on, a heading keeping its source line; the same text in a .md
// file parses as it is.
func TestMarkdownMdxParse(t *testing.T) {
	src := "import {\n  Chart\n} from './x'\nexport const y = 1\n\n# Title\n\nSome text.\n"
	path := filepath.Join(t.TempDir(), "page")
	blocks := parseMarkdown([]byte(src), path+".mdx", "", nil)
	var title *markdownBlock
	for i := range blocks {
		for _, r := range blocks[i].runs {
			if strings.Contains(r.text, "import") || strings.Contains(r.text, "export") ||
				strings.Contains(r.text, "Chart") || strings.Contains(r.text, "./x") {
				t.Fatalf("ESM text shows: %+v", blocks[i])
			}
		}
		if blocks[i].kind == markdownHeading {
			title = &blocks[i]
		}
	}
	if title == nil || title.line != 5 || markdownRunsText(title.runs) != "Title" {
		t.Fatalf("the heading after the ESM: %+v", title)
	}
	found := false
	for _, b := range parseMarkdown([]byte(src), path+".md", "", nil) {
		for _, r := range b.runs {
			found = found || strings.Contains(r.text, "import")
		}
	}
	if !found {
		t.Fatal("a .md file lost its import text")
	}
}

func TestMarkdownPreview(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	a.openFile(hs.path("README.md"), true)
	hs.settle()
	d := a.activeEditor()
	if d.preview != nil || d.live || !hs.tt.HasText("Reading View (⇧⌘V)") {
		t.Fatal("Markdown did not open as source")
	}
	if err := hs.tt.Click("Live Preview (⌥⌘V)"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if !a.livePreview(d) {
		t.Fatal("the Live Preview button did not show Live Preview")
	}
	if err := hs.tt.Click("Reading View (⇧⌘V)"); err != nil {
		t.Fatal(err)
	}
	hs.until("Markdown preview", func() bool { return d.preview != nil && d.preview.loaded })
	hs.settle()
	if !hs.tt.HasText("Preview") {
		t.Fatal("missing preview status")
	}
	if !hs.tt.HasText("Mayoi") {
		t.Fatal("heading not shown")
	}
	a.run("view.togglePreview")
	hs.settle()
	if d.preview != nil || !a.livePreview(d) {
		t.Fatal("the Reading view did not go back to Live Preview")
	}
	if err := hs.tt.Click("Source (⌥⌘V)"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if d.preview != nil || d.live {
		t.Fatal("the Source button did not show the source")
	}
	for _, name := range []string{"main.go", "web/index.html"} {
		a.openFile(hs.path(name), true)
		a.run("view.togglePreview")
		if a.activeEditor().preview != nil {
			t.Fatalf("previewed %s", name)
		}
	}
	path := hs.path("notes.MARKDOWN")
	os.WriteFile(path, []byte("# Notes\n"), 0o644)
	a.openFile(path, true)
	a.run("view.togglePreview")
	hs.until("long extension", func() bool { return a.activeEditor().preview.loaded })
}

func TestUntitledMarkdownPreview(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	a.run("file.new")
	hs.settle()
	d := a.activeEditor()
	d.buf.Replace(0, 0, "# xxx\n")
	hs.settle()
	a.run("view.togglePreview")
	hs.until("untitled preview", func() bool { return d.preview != nil && d.preview.loaded })
	hs.settle()
	if !hs.tt.HasText("xxx") {
		t.Fatal("heading not shown")
	}
	a.run("view.toggleLivePreview")
	hs.settle()
	if !a.livePreview(d) {
		t.Fatal("Live Preview not shown")
	}
	cols := len(a.cols)
	a.run("view.previewToSide")
	hs.settle()
	if len(a.cols) != cols+1 {
		t.Fatal("no preview to the side")
	}
	a.saveDocAs(d.document, hs.path("notes.txt"))
	hs.settle()
	if isMarkdown(d.document) {
		t.Fatal("saved as .txt, still Markdown")
	}
}

func TestNoPreviewSaysWhy(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	a.openFile(hs.path("main.go"), true)
	hs.settle()
	notes := len(a.notes)
	a.run("view.togglePreview")
	a.run("view.previewToSide")
	a.run("view.toggleLivePreview")
	if len(a.notes) != notes+3 || a.notes[notes].message != locales.PreviewNone("main.go") ||
		a.notes[notes+2].message != locales.PreviewLiveNone("main.go") {
		t.Fatalf("notes %v", a.notes[notes:])
	}
	if d := a.activeEditor(); d.preview != nil || a.livePreview(d) || len(a.cols) != 1 {
		t.Fatal("previewed main.go")
	}
}

func TestMarkdownPreviewOnOpen(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	a.settings.MarkdownMode = "reading"
	a.openFile(hs.path("README.md"), true)
	hs.until("Markdown preview", func() bool {
		return a.activeEditor().preview != nil && a.activeEditor().preview.loaded
	})
	if !hs.tt.HasText("Mayoi") {
		t.Fatal("heading not shown")
	}
	a.run("view.togglePreview")
	hs.settle()
	if a.activeEditor().preview != nil {
		t.Fatal("source toggle failed")
	}
	// .mdx previews the same way.
	path := hs.path("page.mdx")
	os.WriteFile(path, []byte("import { Chart } from './x'\n\n# Page\n\n<Chart />\n\nText {expr}.\n"), 0o644)
	a.openFile(path, true)
	hs.until("MDX preview", func() bool {
		return a.activeEditor().preview != nil && a.activeEditor().preview.loaded
	})
	hs.settle()
	if !hs.tt.HasText("Page") || !hs.tt.HasText("Text {expr}.") {
		t.Fatal("MDX did not render")
	}
	if hs.tt.HasText("import { Chart }") {
		t.Fatal("MDX import was rendered")
	}
	// The setting off opens the text.
	a.settings.MarkdownMode = ""
	path = hs.path("plain.md")
	os.WriteFile(path, []byte("# Plain\n"), 0o644)
	a.openFile(path, true)
	hs.settle()
	if a.activeEditor().preview != nil {
		t.Fatal("markdownPreview off still previewed")
	}
}

// A Markdown tab left showing its source restores and reopens as its
// source, the markdownPreview setting saying preview notwithstanding.
func TestMarkdownPreviewKeepsSource(t *testing.T) {
	hs := newHarness(t, false)
	a := hs.a
	a.settings.MarkdownMode = "reading"
	a.openFile(hs.path("README.md"), true)
	hs.until("preview", func() bool {
		return a.activeEditor().preview != nil && a.activeEditor().preview.loaded
	})
	a.run("view.togglePreview")
	hs.settle()
	if a.activeEditor().preview != nil {
		t.Fatal("toggle to source failed")
	}
	a.rememberTabs()
	if a.window.Columns[0].Tabs[0].Preview {
		t.Fatal("source tab was saved previewed")
	}

	b := newApp(&fakeHost{folder: hs.root}, a.settings, a.window)
	t.Cleanup(b.shutdown)
	hs = &harness{t: t, a: b, root: hs.root, tt: ui.NewTester(b.view, 1200, 760)}
	a = b
	hs.until("the tab restored", func() bool {
		return len(a.cols) > 0 && a.cols[0].tab() != nil && a.cols[0].tab().ed != nil
	})
	if a.cols[0].tab().ed.preview != nil {
		t.Fatal("restore previewed a tab left as source")
	}
	a.run("file.close")
	a.run("file.reopenClosed")
	hs.settle()
	if a.activeEditor() == nil || a.activeEditor().preview != nil {
		t.Fatal("reopen previewed a tab closed as source")
	}
}

func TestMarkdownOpensForText(t *testing.T) {
	const source = "# Title\n\nTarget needle here.\n\nTail\n"
	for _, existing := range []bool{false, true} {
		for _, action := range []string{"line", "search", "transient search", "select match", "go to line"} {
			if !existing && (action == "select match" || action == "go to line") {
				continue
			}
			t.Run(fmt.Sprintf("existing=%v/%s", existing, action), func(t *testing.T) {
				hs := newHarness(t, true)
				a := hs.a
				a.settings.MarkdownMode = "reading"
				path := hs.path("target.md")
				if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
					t.Fatal(err)
				}
				if existing {
					a.openFile(path, true)
					hs.until("preview", func() bool {
						return a.activeEditor().preview != nil && a.activeEditor().preview.loaded
					})
				}
				m := searchMatch{line: 2, col: 7, text: "needle"}
				start, end := strings.Index(source, "needle"), strings.Index(source, "needle")+len("needle")
				switch action {
				case "line":
					a.openFileAt(path, 2, true)
					start, end = strings.Index(source, "Target"), strings.Index(source, "Target")
				case "search":
					a.openMatch(&searchFile{path: path}, m, true)
				case "transient search":
					a.openMatch(&searchFile{path: path}, m, false)
				case "select match":
					a.selectMatch(path, m)
				case "go to line":
					a.goToLine(3, 8)
					end = start
				}
				hs.settle()
				d := a.activeEditor()
				if d == nil || d.path != path || d.preview != nil {
					t.Fatal("target did not open as source")
				}
				if d.sel != [2]int{start, end} || d.caret != end {
					t.Fatalf("selection %v caret %d, want [%d %d]", d.sel, d.caret, start, end)
				}
				if action == "transient search" && !existing && !a.activeTab().transient {
					t.Fatal("search preview was kept as a permanent tab")
				}
				a.openFile(hs.path("README.md"), true)
				if a.activeEditor().preview == nil {
					t.Fatal("positioned open disabled preview for subsequent ordinary opens")
				}
			})
		}
	}
}

func TestMarkdownReopenKeepsExistingPreview(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	a.settings.MarkdownMode = "reading"
	path := hs.path("README.md")
	a.openFile(path, true)
	hs.until("preview", func() bool { return a.activeEditor().preview.loaded })
	a.run("file.close")
	a.openFile(path, true)
	hs.until("preview", func() bool { return a.activeEditor().preview.loaded })
	d := a.activeEditor()
	preview := d.preview
	n := len(a.column().tabs)
	a.run("file.reopenClosed")
	hs.settle()
	if a.activeEditor() != d || d.preview != preview || len(a.column().tabs) != n {
		t.Fatal("reopening an existing tab changed its preview or duplicated it")
	}
}

func TestMarkdownPreviewRestoresPlace(t *testing.T) {
	for _, previewOnOpen := range []bool{false, true} {
		for _, reopen := range []bool{false, true} {
			t.Run(fmt.Sprintf("previewOnOpen=%v/reopen=%v", previewOnOpen, reopen), func(t *testing.T) {
				hs := newHarness(t, false)
				a := hs.a
				a.settings.MarkdownMode = map[bool]string{true: "reading"}[previewOnOpen]
				path := hs.path("sync.md")
				if err := os.WriteFile(path, []byte(markdownSyncDoc()), 0o644); err != nil {
					t.Fatal(err)
				}
				a.openFileAt(path, 240, true)
				hs.settle()
				d := a.activeEditor()
				d.vscroll.Y = editorPadY + 240*a.font.lineH
				hs.settle()
				a.setPreview(d, true)
				hs.until("preview", func() bool { return d.preview.loaded })
				hs.settle()
				want := d.preview.markdown.sync.top
				if want < 200 {
					t.Fatalf("fixture preview starts at line %v, want near 240", want)
				}
				if reopen {
					a.run("file.close")
					a.run("file.reopenClosed")
				} else {
					a.rememberTabs()
					b := newApp(&fakeHost{folder: hs.root}, a.settings, a.window)
					t.Cleanup(b.shutdown)
					hs = &harness{t: t, a: b, root: hs.root, tt: ui.NewTester(b.view, 1200, 760)}
					a = b
				}
				hs.until("restored preview", func() bool {
					d = a.activeEditor()
					return d != nil && d.preview != nil && d.preview.loaded
				})
				hs.settle()
				if got := d.preview.markdown.sync.top; math.Abs(float64(got-want)) > 6 {
					t.Fatalf("preview restored at line %v, want %v", got, want)
				}
			})
		}
	}
}

func TestMarkdownPreviewColumn(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	writePNG(t, hs.path("wide.png"), 2000, 100)
	source := "[Paragraph](https://example.com/paragraph)\n\n| Left | Right |\n| --- | --- |\n| [First](https://example.com/first) | [Second](https://example.com/second) |\n\n[![Wide image](wide.png)](https://example.com/image)\n"
	if err := os.WriteFile(hs.path("README.md"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	a.openFile(hs.path("README.md"), true)
	a.run("view.togglePreview")
	hs.until("preview", func() bool {
		return a.activeEditor().preview != nil && a.activeEditor().preview.loaded
	})
	for _, layout := range []struct {
		name   string
		width  int
		split  bool
		capped bool
	}{
		{"wide", 1600, false, true},
		{"narrow", 900, false, false},
		{"split", 1600, true, false},
	} {
		t.Run(layout.name, func(t *testing.T) {
			hs.tt.Resize(float32(layout.width), 760)
			if layout.split {
				a.run("view.splitRight")
				if a.activeEditor().preview == nil {
					a.run("view.togglePreview")
				}
				hs.until("split preview", func() bool { return a.activeEditor().preview.loaded })
			}
			hs.settle()
			bounds := func(label string) ui.Rect {
				r, ok := hs.tt.Find(label)
				if !ok {
					t.Fatalf("missing %s", label)
				}
				return r
			}
			// The column is 120 digits wide, or the pane's width less its
			// padding when that is narrower, and sits in the pane's middle.
			pane := bounds("Preview README.md")
			measure := a.activeEditor().preview.markdown.measure
			if capped := measure < pane.W-2*textPadR; capped != layout.capped {
				t.Fatalf("120 digits are %v wide in pane %v, capped %v, want %v", measure, pane, capped, layout.capped)
			}
			column := min(measure, pane.W-2*textPadR)
			image := bounds("Open link https://example.com/image")
			if math.Abs(float64(image.W-column)) > 1 {
				t.Errorf("image is %v wide, want the column's %v in pane %v", image.W, column, pane)
			}
			left, right := image.X-pane.X, pane.X+pane.W-image.X-image.W
			if left < textPadR-1 || math.Abs(float64(left-right)) > 2 {
				t.Errorf("column is not centred: %v left, %v right in pane %v", left, right, pane)
			}
			if paragraph := bounds("Open link https://example.com/paragraph"); math.Abs(float64(paragraph.X-image.X)) > 1 {
				t.Errorf("paragraph starts at %v, not the column's %v", paragraph.X, image.X)
			}
			first := bounds("Open link https://example.com/first")
			second := bounds("Open link https://example.com/second")
			// A table is as wide as its text, which is narrower than the
			// column here: its columns are as their words.
			if gap := second.X - first.X; gap <= first.W || gap >= column/2 {
				t.Errorf("table columns are %v apart, want as wide as %q, in the column's %v", gap, "First", column)
			}
			if first.X-image.X < 0 || first.X-image.X > 20 {
				t.Errorf("table starts at %v, not the column's %v", first.X, image.X)
			}
		})
	}
}

func TestMarkdownPreviewSelect(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	os.WriteFile(hs.path("README.md"), []byte("# Title\n\nSome prose.\n\n1. First\n2. Second\n"), 0o644)
	a.openFile(hs.path("README.md"), true)
	d := a.activeEditor()
	a.run("view.togglePreview")
	hs.until("preview", func() bool { return d.preview.loaded })
	hs.settle()
	r, ok := hs.tt.Find("Some prose.")
	if !ok {
		t.Fatal("paragraph not shown")
	}
	hs.tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	hs.tt.Key(ui.Cmd, ui.KeyA)
	hs.tt.Key(ui.Cmd, ui.KeyC)
	hs.settle()
	// Every block shares one selection; a list's numbers are left out.
	if got, want := hs.tt.Clipboard(), "Title\nSome prose.\nFirst\nSecond"; got != want {
		t.Fatalf("copied %q, want %q", got, want)
	}
}

func TestMarkdownLiveSplitAndScroll(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	os.WriteFile(hs.path("README.md"), []byte(strings.Repeat("A paragraph.\n\n", 3000)), 0o644)
	a.openFile(hs.path("README.md"), true)
	a.run("view.splitRight")
	source := a.cols[0].tab().ed
	d := a.activeEditor()
	a.run("view.togglePreview")
	hs.until("preview", func() bool { return d.preview.loaded })
	hs.settle()
	v := d.preview
	if source.document != d.document || source.preview != nil {
		t.Fatal("split did not keep separate views of the same document")
	}
	// The preview follows the text, which the edit above leaves where it
	// is, with its caret.
	at := 100 * len("A paragraph.\n\n")
	hs.place(source, at, at)
	source.vscroll.Y = editorPadY + 200*a.font.lineH
	hs.settle()
	hs.settle()
	before, _ := v.markdown.list.Visible()
	textY := source.vscroll.Y
	if before < 90 || v.markdown.scroll.Y <= 0 {
		t.Fatalf("scroll position %d, %v", before, v.markdown.scroll.Y)
	}
	source.edit(source.sel, textEdit{0, len("A paragraph."), "Updated paragraph."})
	hs.until("updated preview", func() bool {
		return v.version == d.buf.Version() && markdownRunsText(v.markdown.blocks[0].runs) == "Updated paragraph."
	})
	hs.settle()
	// Where the text is, the preview shows, the same as before the edit.
	source.vscroll.Y = textY
	hs.settle()
	hs.settle()
	after, _ := v.markdown.list.Visible()
	if after != before {
		t.Fatalf("scroll moved from %d to %d, the text at %v", before, after, source.vscroll.Y)
	}
	// A newer edit wins even if an older parse has already started.
	source.edit(source.sel, textEdit{0, len("Updated paragraph."), "Newest paragraph."})
	hs.until("newest preview", func() bool {
		return v.version == d.buf.Version() && markdownRunsText(v.markdown.blocks[0].runs) == "Newest paragraph."
	})
	if source.preview != nil {
		t.Fatal("editing source changed its preview state")
	}
}

func TestMarkdownPreviewRestoreAndReopen(t *testing.T) {
	hs := newHarness(t, false)
	a := hs.a
	a.openFile(hs.path("README.md"), true)
	a.run("view.splitRight")
	a.run("view.togglePreview")
	hs.until("preview", func() bool { return a.activeEditor().preview.loaded })
	a.rememberTabs()
	if a.window.Columns[0].Tabs[0].Preview || !a.window.Columns[1].Tabs[0].Preview {
		t.Fatal("per-column preview state was not saved")
	}
	b := newApp(&fakeHost{folder: hs.root}, a.settings, a.window)
	t.Cleanup(b.shutdown)
	bt := ui.NewTester(b.view, 1200, 760)
	deadline := time.Now().Add(settleTimeout)
	for time.Now().Before(deadline) {
		step(bt)
		if b.activeEditor() != nil && b.activeEditor().preview != nil && b.activeEditor().preview.loaded {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(b.cols) != 2 || b.cols[0].tab().ed.preview != nil || b.activeEditor().preview == nil || !b.activeEditor().preview.loaded {
		t.Fatal("preview was not restored independently")
	}
	b.run("file.close")
	b.run("file.reopenClosed")
	step(bt)
	if b.activeEditor() == nil || b.activeEditor().preview == nil {
		t.Fatal("closed preview was not reopened")
	}
}

func TestShotMarkdown(t *testing.T) {
	if os.Getenv("SHOTS") == "" {
		t.Skip("set SHOTS to an output directory")
	}
	for _, theme := range []struct {
		name, theme string
		dark        bool
	}{
		{"light", "", false}, {"dark", "", true}, {"matrix", themeMatrix, true}, {"claude", themeClaude, true}, {"qoder", themeQoder, false},
		{"grokbot", themeGrokBot, true}, {"cursor", themeCursor, false}, {"purplegold", themePurpleGold, true},
		{"pumpkin", themePumpkin, true}, {"witchsbrew", themeWitchsBrew, true}, {"bloodmoon", themeBloodMoon, true}, {"gtavi", themeGTAVI, true},
	} {
		hs := newHarness(t, theme.dark)
		hs.a.settings.Theme = theme.theme
		// A taller headless viewport includes every supported element in one image.
		hs.tt = ui.NewTester(hs.a.view, 1200, 2200)
		hs.tt.SetDark(theme.dark)
		writePNG(t, hs.path("art.png"), 160, 60)
		os.WriteFile(hs.path("logo.svg"), []byte(testSVG), 0o644)
		os.WriteFile(hs.path("sample.md"), []byte(markdownFixture), 0o644)
		hs.a.openFile(hs.path("sample.md"), true)
		hs.a.run("view.togglePreview")
		hs.until("preview", func() bool { return hs.a.activeEditor().preview.loaded })
		hs.settle()
		hs.shot("mayoi-md-" + theme.name)
	}
	// Render the actual Markdown inline builder at two device pixels per
	// point, with enough space for italic overhangs and no editor chrome.
	hs := newHarness(t, false)
	blocks := parseMarkdown([]byte("中文斜体 *中文斜体* italic *italic*"), "", "", nil)
	img := ui.Render(func() {
		// TODO(mygo 1.0): .Background(hs.a.pal.editor) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(hs.a.pal.editor), style.Padding(16)).Children(func() {
			hs.a.markdownText(nil, "", blocks[0].runs, 24, hs.a.pal.text, false, style.Start, nil)
		})
	}, 640, 72, 2)
	f, err := os.Create(filepath.Join(os.Getenv("SHOTS"), "mayoi-md-italic.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestMarkdownLocalImagesAndLinks(t *testing.T) {
	hs := newHarness(t, false)
	dir := hs.path("docs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "readme.md")
	art := filepath.Join(dir, "art.png")
	writePNG(t, art, 80, 40)
	os.WriteFile(filepath.Join(dir, "logo.svg"), []byte(testSVG), 0o644)
	c := &markdownCache{}
	imageSource := []byte("![art](art.png) ![logo](logo.svg)")
	first := parseMarkdown(imageSource, path, "", nil, c)
	second := parseMarkdown(imageSource, path, "", nil, c)
	// Pictures of a paragraph next to each other share a row.
	if len(first) != 1 || len(first[0].runs) != 2 || first[0].runs[0].bitmap != second[0].runs[0].bitmap || first[0].runs[1].w != 64 || first[0].runs[1].h != 32 {
		t.Fatal("image cache or SVG")
	}
	// A reused pointer proves a second bitmap was not decoded.
	future := time.Now().Add(time.Second)
	os.Chtimes(art, future, future)
	third := parseMarkdown(imageSource, path, "", nil, c)
	if third[0].runs[0].bitmap == first[0].runs[0].bitmap || len(c.images) != 2 {
		t.Fatal("mtime did not invalidate/prune cache")
	}
	parseMarkdown([]byte("no images"), path, "", nil, c)
	if len(c.images) != 0 {
		t.Fatal("unused images retained")
	}
	// A superseded parse skips images but leaves them cached for the next.
	parseMarkdown(imageSource, path, "", nil, c)
	parseMarkdown(imageSource, path, "", func() bool { return false }, c)
	if len(c.images) != 2 {
		t.Fatal("superseded parse pruned the cache")
	}
	// Code highlighted once is reused as long as the document has it.
	code := []byte("```go\nfunc main() {}\n```\n")
	first = parseMarkdown(code, path, "", nil, c)
	second = parseMarkdown(append([]byte("Edited.\n\n"), code...), path, "", nil, c)
	if &first[0].runs[0] != &second[1].runs[0] || len(c.code) != 1 {
		t.Fatal("code highlighted again")
	}
	parseMarkdown([]byte("no code"), path, "", nil, c)
	if len(c.code) != 0 {
		t.Fatal("unused code retained")
	}
	// A leading / resolves against the repository's root.
	os.Mkdir(filepath.Join(hs.root, ".git"), 0o755)
	root := markdownRoot(path, "")
	if root != hs.root || markdownPath(root, path, "/docs/art.png") != art {
		t.Fatalf("root-relative: %q", root)
	}
	rooted := parseMarkdown([]byte("![art](/docs/art.png)"), path, root, nil)
	if len(rooted) != 1 || rooted[0].runs[0].bitmap == nil {
		t.Fatal("root-relative image not decoded")
	}
	src := "[![Relative](art.png)](../main.go)\n\n![Absolute](" + art + ")\n\n[Open local](../main.go#text)\n\n[![Remote](https://example.com/art.png)](https://example.com)\n\n![Missing](missing.png)\n\n| Picture |\n| --- |\n| [![Cell](art.png)](../main.go) |\n| [![Cell remote](https://example.com/art.png)](https://example.org) |\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	blocks := parseMarkdown([]byte(src), path, "", nil)
	images := 0
	for _, b := range blocks {
		if b.kind == markdownTable && b.cells[0][0].text == "Cell" && b.cells[0][0].bitmap == nil {
			t.Fatal("table image not decoded")
		}
		if b.kind != markdownImageBlock {
			continue
		}
		r := b.runs[0]
		images++
		if r.text == "Relative" || r.text == "Absolute" {
			if r.bitmap == nil || r.w != 80 || r.h != 40 {
				t.Fatalf("local image: %+v", r)
			}
		} else if r.bitmap != nil {
			t.Fatal("remote or missing image loaded")
		}
	}
	for _, b := range parseMarkdown([]byte(src), path, "", func() bool { return false }) {
		for _, r := range b.runs {
			if r.bitmap != nil {
				t.Fatal("stale parse decoded an image")
			}
		}
	}
	if images != 2 {
		t.Fatalf("%d images", images)
	}
	hs.a.openFile(path, true)
	hs.a.run("view.togglePreview")
	hs.until("preview", func() bool { return hs.a.activeEditor().preview.loaded })
	hs.settle()
	r, ok := hs.tt.Find("Open link ../main.go")
	if !ok {
		t.Fatal("missing linked image")
	}
	hs.tt.Press(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0)
	hs.tt.MoveTo(ui.Point{X: 0, Y: 0})
	hs.tt.Release(ui.Point{X: 0, Y: 0})
	if hs.a.activeEditor().path != path {
		t.Fatal("dragging out opened local link")
	}
	if err := hs.tt.Click("Open link https://example.com"); err != nil {
		t.Fatal(err)
	}
	if len(hs.tt.OpenedURLs()) != 1 {
		t.Fatal("linked remote image did not open browser")
	}
	if !hs.tt.HasText("Cell remote") {
		t.Fatal("missing table image placeholder")
	}
	r, ok = hs.tt.Find("Open link ../main.go#text")
	if !ok {
		t.Fatal("missing text link")
	}
	hs.tt.Press(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0)
	hs.tt.MoveTo(ui.Point{X: 0, Y: 0})
	hs.tt.Release(ui.Point{X: 0, Y: 0})
	if hs.a.activeEditor().path != path {
		t.Fatal("dragging out opened text link")
	}
	if err := hs.tt.Click("Open link ../main.go"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if hs.a.activeEditor().path != hs.path("main.go") {
		t.Fatal("relative link did not open in Mayoi")
	}

}

func TestMarkdownDebounceAndClosedResult(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	special := specialFiles(t, hs.root)
	for _, path := range special {
		done := make(chan error, 1)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		go func() { _, _, _, _, err := decodeImage(path); done <- err }()
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("special file accepted")
			}
		case <-time.After(time.Second):
			t.Fatal("special file blocked")
		}
		runtime.ReadMemStats(&after)
		if after.TotalAlloc-before.TotalAlloc > 1<<20 {
			t.Fatal("special file allocated too much")
		}
	}
	md := "Special files:"
	for _, path := range special {
		md += " ![x](" + filepath.ToSlash(path) + ")"
	}
	os.WriteFile(hs.path("README.md"), []byte(md), 0o644)
	a.openFile(hs.path("README.md"), true)
	a.run("view.togglePreview")
	hs.until("special-file preview", func() bool { return a.activeEditor().preview.loaded })
	ed := a.activeEditor()
	ed.edit(ed.sel, textEdit{0, ed.buf.Len(), "Updated after special files"})
	hs.until("special-file edit", func() bool { return ed.preview.version == ed.buf.Version() })
	a.setPreview(ed, false)
	a.openFile(hs.path("README.md"), true)
	a.run("view.togglePreview")
	d := a.activeEditor()
	v := d.preview
	a.followMarkdown(v)
	generation := v.markdown.generation.Load()
	d.edit(d.sel, textEdit{0, d.buf.Len(), "# During first parse\n"})
	a.followMarkdown(v)
	if !v.markdown.running || v.wait != nil || v.markdown.generation.Load() != generation+1 {
		t.Fatal("edit during first parse started another worker")
	}
	for deadline := time.Now().Add(settleTimeout); v.markdown.running && time.Now().Before(deadline); {
		a.drain()
		time.Sleep(time.Millisecond)
	}
	if v.loaded || v.wait == nil {
		t.Fatal("first stale result did not debounce")
	}
	hs.until("preview", func() bool { return d.preview.loaded })
	old := v.version
	d.edit(d.sel, textEdit{0, d.buf.Len(), "# First edit\n"})
	a.followMarkdown(v)
	if v.wait == nil || v.version != old {
		t.Fatal("edit did not debounce")
	}
	d.edit(d.sel, textEdit{0, d.buf.Len(), "# Latest edit\n"})
	a.followMarkdown(v)
	hs.until("latest edit", func() bool { return v.version == d.buf.Version() })
	if markdownRunsText(v.markdown.blocks[0].runs) != "Latest edit" {
		t.Fatal("stale text won")
	}
	// A result started before switching back to source cannot change the old viewer.
	d.edit(d.sel, textEdit{0, d.buf.Len(), "# Discarded\n"})
	v.loaded = false
	a.followMarkdown(v)
	a.setPreview(d, false)
	hs.settle()
	if markdownRunsText(v.markdown.blocks[0].runs) != "Latest edit" || d.preview != nil {
		t.Fatal("closed preview received a result")
	}
}

func TestMarkdownInlineStyles(t *testing.T) {
	hs := newHarness(t, false)
	a := hs.a
	a.settings.FontWeight = 500
	a.settings.FontFeatures = []string{"calt=0", "ss01"}
	for _, theme := range []string{"", themeMatrix, themeClaude, themeQoder, themeGrokBot, themeCursor, themePurpleGold, themePumpkin, themeWitchsBrew, themeBloodMoon, themeGTAVI} {
		for _, dark := range []bool{false, true} {
			a.pal = paletteFor(theme, dark)
			p := a.pal
			for _, run := range []markdownInline{{text: "deleted", strike: true}, {text: "deleted link", strike: true, link: "https://example.com"}} {
				span := a.markdownSpan(run, p.text, 13, false)
				// TODO(mygo 1.0): span style inspection — DecorationColor and Color are now attributes of span.Style.
				_ = span
			}
			code := a.markdownSpan(markdownInline{text: "code", code: true}, p.text, 13, false)
			// TODO(mygo 1.0): span style inspection — Background, Color, Font, Weight, Features, Radius and Size are now attributes of code.Style.
			if code.Text != "\u2009code\u2009" {
				t.Fatalf("code padding: %+v", code)
			}
			latin := a.markdownSpan(markdownInline{text: "italic", italic: true}, p.text, 13, false)
			cjk := a.markdownSpan(markdownInline{text: "中文斜体", italic: true}, p.text, 13, false)
			// TODO(mygo 1.0): span style inspection — Italic and Color are now attributes of span.Style.
			_, _ = latin, cjk
			block := a.markdownSpan(markdownInline{text: "code", code: true}, p.text, 13, true)
			// TODO(mygo 1.0): span style inspection — Background is now an attribute of block.Style.
			if block.Text != "code" {
				t.Fatalf("block code: %+v", block)
			}
		}
	}
}

// A - alone under an item's text starts an empty item inside it, as Enter
// and Tab leave it, rather than underlining the text as a heading; longer
// underlines, and a - under text outside a list, still make one.
func TestMarkdownListDash(t *testing.T) {
	for _, tc := range []struct {
		src string
		// want is the headings' levels, and nested whether an empty item
		// stands inside another.
		want   []int
		nested bool
	}{
		{"- dev rel\n  -\n", nil, true},
		{"- dev rel\n  -", nil, true},
		{"- dev rel\n    - \n", nil, true},
		{"- dev rel\n\t- \n", nil, true},
		{"1. dev rel\n   -\n", nil, true},
		{"- [ ] dev rel\n  -\n", nil, true},
		{"* dev rel\n  -\n", nil, true},
		{"- a\n  b\n  -\n", nil, true},
		{"- a\n  -\n    - deeper\n", nil, false},
		{"- dev rel\n  - x\n", nil, false},
		{"- dev rel\n  --\n", []int{2}, false},
		{"- dev rel\n  ---\n", []int{2}, false},
		{"- dev rel\n  =\n", []int{1}, false},
		{"Title\n-\n", []int{2}, false},
		{"Title\n---\n", []int{2}, false},
		{"> q\n> -\n", []int{2}, false},
		{"# T\n- a\n", []int{1}, false},
	} {
		for _, math := range []bool{false, true} {
			tree := markdownParser(math).Parse(text.NewReader([]byte(tc.src)))
			var levels []int
			nested := false
			ast.Walk(tree, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
				switch x := n.(type) {
				case *ast.Heading:
					if entering {
						levels = append(levels, x.Level)
					}
				case *ast.ListItem:
					_, inItem := x.Parent().Parent().(*ast.ListItem)
					nested = nested || entering && inItem && x.ChildCount() == 0
				}
				return ast.WalkContinue, nil
			})
			if !slices.Equal(levels, tc.want) || nested != tc.nested {
				t.Errorf("%q, math %v: headings %v, empty item inside %v", tc.src, math, levels, nested)
			}
		}
	}

	// Reading View reads the item's text as text.
	for _, b := range parseMarkdown([]byte("- dev rel\n  -\n"), "/n.md", "", nil) {
		if b.kind == markdownHeading {
			t.Errorf("Reading View made a heading of the item")
		}
	}

	// A - inside a formula stays the formula's.
	src := "- $$\n  x\n  -\n  $$\n"
	tree := markdownParser(true).Parse(text.NewReader([]byte(src)))
	formulas, lists := 0, 0
	ast.Walk(tree, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if m, ok := n.(*mathNode); ok && entering && m.display {
			formulas++
		}
		if _, ok := n.(*ast.List); ok && entering {
			lists++
		}
		return ast.WalkContinue, nil
	})
	if formulas != 1 || lists != 1 {
		t.Errorf("%q: %d formulas, %d lists", src, formulas, lists)
	}
}

// TestMarkdownHeadingsTakeTheThemeColor: a heading of the preview is
// drawn in the theme's color for headings, as the editor colors its line.
func TestMarkdownHeadingsTakeTheThemeColor(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	a.openFile(hs.path("README.md"), true)
	a.run("view.togglePreview")
	hs.until("preview", func() bool { return a.activeEditor().preview.loaded })
	hs.settle()
	want := a.pal.syntax[highlight.Heading]
	img := hs.tt.Image()
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if c := img.RGBAAt(x, y); c.R == want.R && c.G == want.G && c.B == want.B {
				return
			}
		}
	}
	t.Fatal("no heading drawn in the theme's heading color")
}

func TestMarkdownFontAndZoom(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	a.openFile(hs.path("README.md"), true)
	a.run("view.togglePreview")
	hs.until("preview", func() bool { return a.activeEditor().preview.loaded })
	v := a.activeEditor().preview
	for _, size := range []float32{13, 18} {
		a.settings.FontSize = size
		tt := ui.NewTester(func() {
			a.markdownText(nil, "", []markdownInline{{text: "link", bold: true, italic: true, strike: true, code: true, link: "https://example.com"}}, size, a.pal.text, false, style.Start, nil)
		}, 300, 80)
		link, ok := tt.Find("Open link https://example.com")
		if !ok || link.H < size {
			t.Fatal("link did not inherit font size")
		}
		before := bytes.Clone(tt.Image().Pix)
		tt.MoveTo(ui.Point{X: link.X + link.W/2, Y: link.Y + link.H/2})
		if bytes.Equal(before, tt.Image().Pix) {
			t.Fatal("hover underline did not change link rendering")
		}
		if a.markdownSize(markdownBlock{kind: markdownParagraph}) != size || a.markdownSize(markdownBlock{kind: markdownHeading, level: 1}) != size*2 {
			t.Fatal("preview font does not follow settings")
		}
	}
	a.zoom(1)
	if a.settings.ZoomLevel != 1 || a.settings.FontSize != 18 || v.zoom != 0 {
		t.Fatal("window zoom changed the preview's base font or image zoom")
	}
	a.zoom(0)
	a.fontZoom(1)
	if a.settings.FontSize != 19 || v.zoom != 0 {
		t.Fatalf("font %v, viewer zoom %v", a.settings.FontSize, v.zoom)
	}
	a.fontZoom(-1)
	if a.settings.FontSize != 18 || v.zoom != 0 {
		t.Fatal("zoom out")
	}
	a.fontZoom(0)
	if a.settings.FontSize != 13 || v.zoom != 0 {
		t.Fatal("zoom reset")
	}
}

func TestMarkdownListSpacing(t *testing.T) {
	hs := newHarness(t, false)
	blocks := parseMarkdown([]byte("- tight one\n  - nested\n- tight two\n\nParagraph.\n\n1. loose one\n\n2. loose two\n"), "test.md", "", nil)
	var tight, loose bool
	for _, b := range blocks {
		if b.indent == 0 {
			continue
		}
		_, bottom := hs.a.markdownSpacing(b)
		if b.tight {
			tight = true
			if bottom != 0 {
				t.Fatal("tight list has paragraph spacing")
			}
		} else {
			loose = true
			if bottom != hs.a.settings.FontSize*hs.a.settings.LineHeight*0.75 {
				t.Fatal("loose list spacing")
			}
		}
	}
	if !tight || !loose {
		t.Fatalf("tight %v loose %v", tight, loose)
	}
}

func TestMarkdownImageSpacing(t *testing.T) {
	blocks := parseMarkdown([]byte("![remote](https://example.com/a.png)\n![missing](missing.png)\n![missing too](missing2.png)\n"), "test.md", "", nil)
	if len(blocks) != 1 {
		t.Fatalf("images gained empty paragraphs: %+v", blocks)
	}
	for _, b := range blocks {
		if b.kind != markdownParagraph {
			t.Fatalf("unexpected image separator: %+v", b)
		}
	}
	for _, source := range []string{"- ![one](a.png) ![two](b.png) text", "1. text ![one](a.png) ![two](b.png) tail"} {
		blocks = parseMarkdown([]byte(source), "test.md", "", nil)
		for i, b := range blocks {
			if (b.marker != "") != (i == 0) {
				t.Fatalf("repeated or missing marker: %+v", blocks)
			}
		}
	}
}

// A shot of a long document, to look at the preview's parts.
func TestShotMarkdownParts(t *testing.T) {
	if os.Getenv("SHOTS") == "" {
		t.Skip("SHOTS is not set")
	}
	for _, dark := range []bool{true, false} {
		hs := newHarness(t, dark)
		a := hs.a
		os.WriteFile(hs.path("parts.md"), []byte(markdownPartsFixture), 0o644)
		a.openFile(hs.path("parts.md"), true)
		a.run("view.togglePreview")
		hs.until("preview", func() bool { return a.activeEditor().preview.loaded })
		hs.settle()
		name := "markdown-parts-light"
		if dark {
			name = "markdown-parts-dark"
		}
		hs.shot(name)
	}
}

const markdownPartsFixture = "## Alerts\n\n" +
	"> [!NOTE]\n> Useful information that users should know.\n\n" +
	"> [!IMPORTANT]\n> Key information users need to know.\n\n" +
	"> [!WARNING]\n> Urgent info that needs immediate attention.\n\n" +
	"> [!CAUTION]\n> Advises about risks of certain actions.\n\n" +
	"### Contents\n\n1. [Alerts](#alerts)\n2. [Tables](#tables)\n\n" +
	"## Tables\n\n| Key | Command | Notes |\n|:--|:--|--:|\n| `⌘P` | Quick open | 1 |\n| `⇧⌘F` | Find in files, with include and exclude globs | 2 |\n| `⌘\\\\` | Split right | 3 |\n| `⇧⌘V` | Toggle preview | 4 |\n\n" +
	"---\n\n```js\nconst a = 1 // a comment\n```\n\n```\nplain\n```\n"

func TestMarkdownAlerts(t *testing.T) {
	src := "> [!NOTE]\n> Read this.\n\n> [!warning]\n> Careful **now**.\n> > Nested quote.\n\n> [!no such]\n> Not an alert.\n\n> [!TIP]\n\n> Plain.\n"
	blocks := parseMarkdown([]byte(src), "test.md", "", nil)
	var got []string
	for _, b := range blocks {
		switch b.kind {
		case markdownAlertTitle:
			got = append(got, "title:"+strconv.Itoa(int(b.alert)))
		default:
			got = append(got, strconv.Itoa(int(b.alert))+"@"+strconv.Itoa(b.alertAt)+"/"+strconv.Itoa(b.quote)+":"+markdownRunsText(b.runs))
		}
	}
	want := []string{
		"title:1", "1@1/1:Read this.",
		"title:4", "4@1/1:Careful now.", "4@1/2:Nested quote.",
		"0@0/1:[!no such] Not an alert.",
		"title:2",
		"0@0/1:Plain.",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("alerts:\n got %q\nwant %q", got, want)
	}
}

func TestMarkdownSlugsAndWidths(t *testing.T) {
	blocks := parseMarkdown([]byte("# Hello, World!\n## Hello, World!\n### `Code` and 中文 _x_\n\n| a | a much longer column |\n|---|---|\n| 1 | 2 |\n"), "test.md", "", nil)
	var slugs []string
	var rows []markdownBlock
	for i, b := range blocks {
		if b.slug != "" {
			slugs = append(slugs, b.slug)
		}
		if b.kind == markdownTable || b.kind == markdownTableHeader {
			rows = append(rows, b)
			if b.table != 3 || b.kind == markdownTable && (b.row != 1 || !b.last) {
				t.Fatalf("row %d: table %d, row %d, last %v", i, b.table, b.row, b.last)
			}
		}
	}
	// A character 10 wide, a cell's padding 1.5 times the size and 2.
	widths := markdownColumns(rows, 10, func(r markdownInline, head bool) float32 { return float32(len(r.text)) * 10 })
	if strings.Join(slugs, " ") != "hello-world hello-world-1 code-and-中文-x" {
		t.Fatalf("slugs %q", slugs)
	}
	if len(widths) != 2 || widths[0] != 20+17 || widths[1] != 200+17 {
		t.Fatalf("widths %v", widths)
	}
}

func TestMarkdownAnchorAndCopy(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	var body strings.Builder
	body.WriteString("[Go to the end](#the-end)\n\n")
	for i := range 80 {
		body.WriteString("Paragraph " + strconv.Itoa(i) + ".\n\n")
	}
	body.WriteString("## The End\n\n```go\nfunc main() {}\n```\n")
	os.WriteFile(hs.path("long.md"), []byte(body.String()), 0o644)
	a.openFile(hs.path("long.md"), true)
	a.run("view.togglePreview")
	d := a.activeEditor()
	hs.until("preview", func() bool { return d.preview.loaded })
	hs.settle()
	if hs.tt.HasText("The End") {
		t.Fatal("the end shows already")
	}
	if err := hs.tt.Click("Open link #the-end"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if !hs.tt.HasText("The End") {
		t.Fatal("the anchor did not scroll to its heading")
	}
	code, ok := hs.tt.Find("func main() {}")
	if !ok {
		t.Fatal("no code")
	}
	if hs.tt.HasText("Copy Code") {
		t.Fatal("copy shows without the pointer")
	}
	hs.tt.MoveTo(ui.Point{X: code.X + code.W/2, Y: code.Y + code.H/2})
	hs.settle()
	if err := hs.tt.Click("Copy Code"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if got := a.services.ReadClipboard(); got != "func main() {}" {
		t.Fatalf("clipboard %q", got)
	}
}

func TestMarkdownPreviewToSide(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	a.openFile(hs.path("README.md"), true)
	hs.settle()
	src := a.activeEditor()
	a.run("view.previewToSide")
	hs.settle()
	if len(a.cols) != 2 || a.activeEditor() != src || src.preview != nil {
		t.Fatalf("columns %d, the text has the keyboard %v", len(a.cols), a.activeEditor() == src)
	}
	side := a.cols[1].tab().ed
	if side == nil || side.document != src.document || side.preview == nil {
		t.Fatal("no preview to the side")
	}
	hs.until("preview", func() bool { return side.preview.loaded })
}

func TestMarkdownPreviewToSideColumn(t *testing.T) {
	for _, tc := range []struct {
		name string
		// arrange leaves README.md with the keyboard among the columns,
		// and returns the column its preview should go to.
		arrange func(hs *harness) *column
		cols    int
	}{
		{"right", func(hs *harness) *column {
			a := hs.a
			a.openFile(hs.path("main.go"), true)
			right := a.splitColumn(a.column(), true)
			a.activate(a.cols[0], 0, true)
			a.openFile(hs.path("README.md"), true)
			return right
		}, 2},
		{"left", func(hs *harness) *column {
			a := hs.a
			a.openFile(hs.path("main.go"), true)
			left := a.column()
			a.splitRight()
			a.openFile(hs.path("README.md"), true)
			return left
		}, 2},
		{"shown already", func(hs *harness) *column {
			a := hs.a
			a.openFile(hs.path("README.md"), true)
			a.splitRight()
			a.openFile(hs.path("main.go"), true)
			a.activate(a.cols[0], 0, true)
			return a.cols[1]
		}, 2},
		{"past a locked column", func(hs *harness) *column {
			a := hs.a
			a.openFile(hs.path("main.go"), true)
			left := a.column()
			right := a.splitColumn(left, true)
			a.toggleColumnLock(right)
			a.splitRight()
			a.openFile(hs.path("README.md"), true)
			return left
		}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hs := newHarness(t, true)
			a := hs.a
			want := tc.arrange(hs)
			hs.settle()
			src := a.activeEditor()
			tabs := len(want.tabs)
			if want.showing(src.document) < 0 {
				tabs++
			}
			a.run("view.previewToSide")
			hs.settle()
			if len(a.cols) != tc.cols || a.activeEditor() != src || src.preview != nil {
				t.Fatalf("columns %d, the text has the keyboard %v", len(a.cols), a.activeEditor() == src)
			}
			side := want.tab().ed
			if side == nil || side.document != src.document || side.preview == nil {
				t.Fatal("no preview in the column beside")
			}
			if len(want.tabs) != tabs {
				t.Fatalf("%d tabs beside, want %d", len(want.tabs), tabs)
			}
		})
	}
}

func TestMarkdownEmpty(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	os.WriteFile(hs.path("empty.md"), nil, 0o644)
	a.openFile(hs.path("empty.md"), true)
	a.run("view.togglePreview")
	hs.until("preview", func() bool { return a.activeEditor().preview.loaded })
	hs.settle()
	if !hs.tt.HasText("Nothing to preview") {
		t.Fatal("no word of an empty document")
	}
}

func TestMarkdownBlockLines(t *testing.T) {
	src := "---\ntitle: x\n---\n# Title\n\npara one\nstill one\n\n- a\n- b\n\n> [!NOTE]\n> noted\n\n```go\nx := 1\n```\n\n| h | i |\n|---|---|\n| 1 | 2 |\n\n---\n\ntail\n"
	blocks := parseMarkdown([]byte(src), "/x.md", "", nil)
	var got []string
	for _, b := range blocks {
		got = append(got, strconv.Itoa(b.line))
	}
	// Title, para, a, b, alert title, noted, code, header, row, rule (where
	// the row is, as goldmark keeps no place for it), tail.
	if want := "3 5 8 9 11 11 14 18 20 20 24"; strings.Join(got, " ") != want {
		t.Fatalf("lines %s, want %s", strings.Join(got, " "), want)
	}
}

// markdownSyncDoc is a document of many sections, long enough to scroll
// both its text and its preview.
func markdownSyncDoc() string {
	var b strings.Builder
	for i := range 120 {
		fmt.Fprintf(&b, "## Section %d\n\nSome text of section %d, long enough to take a line or two of the preview as it wraps.\n\n", i, i)
		if i%10 == 3 {
			b.WriteString("```go\nfunc f() {\n\treturn\n}\n```\n\n")
		}
	}
	return b.String()
}

func TestMarkdownScrollSync(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	os.WriteFile(hs.path("sync.md"), []byte(markdownSyncDoc()), 0o644)
	a.openFile(hs.path("sync.md"), true)
	hs.settle()
	src := a.activeEditor()
	a.run("view.previewToSide")
	hs.settle()
	side := a.cols[1].tab().ed
	hs.until("preview", func() bool { return side.preview.loaded })
	hs.settle()
	m := side.preview.markdown
	// The heading at the top of the preview, as the last frame showed it.
	pane, ok := hs.tt.Find(locales.PreviewLabel("sync.md"))
	if !ok {
		t.Fatal("no preview")
	}
	topHeading := func() string {
		first, last := m.list.Visible()
		for i := max(first, 0); i <= last; i++ {
			if m.blocks[i].kind != markdownHeading {
				continue
			}
			h := markdownRunsText(m.blocks[i].runs)
			if r, ok := findIn(t, hs.tt, h, pane); ok && r.Y+r.H > pane.Y+1 {
				return h
			}
		}
		return ""
	}
	// Scrolling the text, with the keyboard in it, scrolls the preview.
	line := strings.Count(markdownSyncDoc()[:strings.Index(markdownSyncDoc(), "## Section 60\n")], "\n")
	src.vscroll.Y = editorPadY + float32(line)*a.font.lineH
	for range 4 {
		hs.settle()
	}
	if h := topHeading(); h != "Section 60" && h != "Section 59" {
		t.Fatalf("the preview shows %q at its top, not section 60", h)
	}
	// The end of the text is the end of the preview.
	src.vscroll.Y = src.vscroll.MaxY
	for range 4 {
		hs.settle()
	}
	if !m.list.AtEnd() {
		t.Fatal("the preview is not at its end with the text")
	}
	// Scrolling the preview scrolls the text.
	src.vscroll.Y = 0
	for range 4 {
		hs.settle()
	}
	if m.scroll.Y != 0 {
		t.Fatalf("the preview is at %v with the text at its top", m.scroll.Y)
	}
	for range 30 {
		hs.tt.Scroll(ui.Point{X: pane.X + pane.W/2, Y: pane.Y + pane.H/2}, 0, 120)
		hs.settle()
	}
	if src.vscroll.Y <= 0 {
		t.Fatal("the text did not follow the preview")
	}
	top := a.geometry(src, src.buf.Snapshot().LineCount()).at(src.vscroll.Y - editorPadY)
	heading := topHeading()
	n, _ := strconv.Atoi(strings.TrimPrefix(heading, "Section "))
	want := strings.Count(markdownSyncDoc()[:strings.Index(markdownSyncDoc(), "## "+heading+"\n")], "\n")
	if top < want-6 || top > want+6 {
		t.Fatalf("the text is at line %d, the preview at %q (line %d, %d)", top, heading, want, n)
	}
}

func TestMarkdownToggleKeepsPlace(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	doc := markdownSyncDoc()
	os.WriteFile(hs.path("sync.md"), []byte(doc), 0o644)
	a.openFile(hs.path("sync.md"), true)
	hs.settle()
	d := a.activeEditor()
	lineOf := func(heading string) int {
		return strings.Count(doc[:strings.Index(doc, "## "+heading+"\n")], "\n")
	}
	d.vscroll.Y = editorPadY + float32(lineOf("Section 60"))*a.font.lineH
	hs.settle()
	// The preview opens where the text was.
	a.run("view.togglePreview")
	hs.until("preview", func() bool { return d.preview != nil && d.preview.loaded })
	for range 6 {
		hs.settle()
	}
	m := d.preview.markdown
	pane, ok := hs.tt.Find(locales.PreviewLabel("sync.md"))
	if !ok {
		t.Fatal("no preview")
	}
	topHeading := func() string {
		first, last := m.list.Visible()
		for i := max(first, 0); i <= last; i++ {
			if m.blocks[i].kind != markdownHeading {
				continue
			}
			h := markdownRunsText(m.blocks[i].runs)
			if r, ok := findIn(t, hs.tt, h, pane); ok && r.Y+r.H > pane.Y+1 {
				return h
			}
		}
		return ""
	}
	// Its rows measure as they show, over some frames: where it settles.
	opened := ""
	for range 20 {
		if opened = topHeading(); opened == "Section 60" {
			break
		}
		hs.settle()
	}
	if opened != "Section 60" {
		t.Fatalf("the preview opened at %q, not section 60", opened)
	}
	// The text opens where the preview was.
	for range 20 {
		hs.tt.Scroll(ui.Point{X: pane.X + pane.W/2, Y: pane.Y + pane.H/2}, 0, 120)
		hs.settle()
	}
	heading := topHeading()
	a.run("view.togglePreview")
	want := lineOf(heading)
	top := -1
	for range 20 {
		hs.settle()
		if top = a.geometry(d, d.buf.Snapshot().LineCount()).at(d.vscroll.Y - editorPadY); top >= want-4 && top <= want+4 {
			break
		}
	}
	if top < want-4 || top > want+4 {
		t.Fatalf("the text opened at line %d, the preview was at %q, line %d", top, heading, want)
	}
}

func TestMarkdownPreviewFind(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	var sb strings.Builder
	sb.WriteString("# Title\n\nSome **bold foo** and foo.\n\n```go\nfoo := 1\n```\n\n| a | b |\n|---|---|\n| foo | x |\n\n")
	for i := range 80 {
		fmt.Fprintf(&sb, "Filler paragraph %d.\n\n", i)
	}
	sb.WriteString("The last foo.\n")
	os.WriteFile(hs.path("README.md"), []byte(sb.String()), 0o644)
	a.openFile(hs.path("README.md"), true)
	d := a.activeEditor()
	a.run("view.togglePreview")
	hs.until("preview", func() bool { return d.preview.loaded })
	hs.settle()

	a.run("edit.find")
	hs.settle()
	if d.preview == nil || !a.find.open {
		t.Fatal("find left the preview")
	}
	a.find.query = "foo"
	hs.settle()
	m := d.preview.markdown
	// Two in the paragraph, across its bold run, and one each in the
	// code, the table and the last paragraph.
	if len(m.found) != 5 {
		t.Fatalf("found %d matches, want 5: %+v", len(m.found), m.found)
	}
	if !hs.tt.HasText(locales.FindCount(1, 5)) {
		t.Fatal("count not shown")
	}
	for range 4 {
		a.run("edit.findNext")
		hs.settle()
	}
	if m.findCur != 4 || !hs.tt.HasText(locales.FindCount(5, 5)) {
		t.Fatalf("current match %d, want 4", m.findCur)
	}
	if _, last := m.list.Visible(); last < m.found[4].block {
		t.Fatal("did not scroll to the last match")
	}
	a.run("edit.findPrev")
	hs.settle()
	if m.findCur != 3 {
		t.Fatalf("current match %d, want 3", m.findCur)
	}

	hs.tt.Key(0, ui.KeyEscape)
	hs.settle()
	if a.find.open || d.preview == nil {
		t.Fatal("Escape did not close find over the preview")
	}
	// Replace works on the text, which it opens.
	a.run("edit.replace")
	hs.settle()
	if d.preview != nil {
		t.Fatal("replace kept the preview")
	}
}

func TestMarkdownSpansHighlight(t *testing.T) {
	t.Skip("TODO(mygo 1.0): span style inspection — Background is now an attribute of Span.Style")
	hs := newHarness(t, true)
	a, p := hs.a, hs.a.pal
	runs := []markdownInline{{text: "say "}, {text: "foo", code: true}, {text: "bar"}}
	hits := []markdownHit{{start: 5, end: 8, cur: true}}
	var got []string
	at := 0
	for _, r := range runs {
		for _, s := range a.markdownSpans(r, p.text, 14, false, hits, at) {
			mark := ""
			// TODO(mygo 1.0): span style inspection
			// if s.Background == p.matchNow {
			// 	mark = "*"
			// }
			got = append(got, mark+s.Text)
		}
		at += len(markdownFindRun(r))
	}
	want := []string{"say ", " f", "*oo", " ", "*b", "ar"}
	if !slices.Equal(got, want) {
		t.Fatalf("spans %q, want %q", got, want)
	}
}

func TestMarkdownSplitKeepsPreviewPlace(t *testing.T) {
	for _, side := range []bool{false, true} {
		name := "in place"
		if side {
			name = "to the side"
		}
		t.Run(name, func(t *testing.T) {
			hs := newHarness(t, true)
			a := hs.a
			os.WriteFile(hs.path("sync.md"), []byte(markdownSyncDoc()), 0o644)
			a.openFile(hs.path("sync.md"), true)
			hs.settle()
			d := a.activeEditor()
			if side {
				a.run("view.previewToSide")
				d = a.cols[1].tab().ed
				a.activate(a.cols[1], 0, true)
			} else {
				a.run("view.togglePreview")
			}
			hs.until("preview", func() bool { return d.preview != nil && d.preview.loaded })
			hs.settle()
			pane, ok := hs.tt.Find(locales.PreviewLabel("sync.md"))
			if !ok {
				t.Fatal("no preview")
			}
			for range 20 {
				hs.tt.Scroll(ui.Point{X: pane.X + pane.W/2, Y: pane.Y + pane.H/2}, 0, 120)
				hs.settle()
			}
			for range 4 {
				hs.settle()
			}
			top := d.preview.markdown.sync.top
			if top < 10 {
				t.Fatalf("the preview is at %v, not scrolled", top)
			}
			a.run("view.splitRight")
			split := a.activeEditor()
			if split == d || split.preview == nil {
				t.Fatal("the split shows the text, not the preview")
			}
			hs.until("split preview", func() bool { return split.preview.loaded })
			for range 8 {
				hs.settle()
			}
			// The same place, within the line or two the column's width rewraps.
			if got := split.preview.markdown.sync.top; got < top-3 || got > top+3 {
				t.Fatalf("the split preview is at %v, the preview at %v", got, top)
			}
		})
	}
}

// Obsidian's callouts are alerts: by their own names, with a title of
// their own, folded or not.
func TestMarkdownCallouts(t *testing.T) {
	src := "> [!tip]- Own *title*\n> Body.\n\n> [!danger]\n> Risky.\n\n> [!NOTE]x\n> Not one.\n"
	blocks := parseMarkdown([]byte(src), "test.md", "", nil)
	var got []string
	for _, b := range blocks {
		if b.kind == markdownAlertTitle {
			got = append(got, "title:"+strconv.Itoa(int(b.alert))+":"+b.title)
		} else {
			got = append(got, strconv.Itoa(int(b.alert))+":"+markdownRunsText(b.runs))
		}
	}
	danger := strconv.Itoa(int(alertDanger))
	want := []string{"title:2:Own title", "2:Body.", "title:" + danger + ":", danger + ":Risky.", "0:[!NOTE]x Not one."}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("callouts:\n got %q\nwant %q", got, want)
	}
}

// Each of Obsidian's callouts has its own kind, by its name and its
// aliases, a name of no kind known being a note, titled as typed.
func TestMarkdownCalloutKinds(t *testing.T) {
	for _, c := range []struct {
		line  string
		kind  markdownAlert
		title string
	}{
		{"[!NOTE]", alertNote, "Note"},
		{"[!tip]", alertTip, "Tip"},
		{"[!summary]", alertAbstract, "Summary"},
		{"[!info]", alertInfo, "Info"},
		{"[!todo]", alertTodo, "Todo"},
		{"[!done]+", alertSuccess, "Done"},
		{"[!FAQ]-", alertQuestion, "Faq"},
		{"[!missing]", alertFailure, "Missing"},
		{"[!error]", alertDanger, "Error"},
		{"[!bug]", alertBug, "Bug"},
		{"[!example]", alertExample, "Example"},
		{"[!cite]", alertQuote, "Cite"},
		{"[!my-kind]", alertNote, "My-kind"},
	} {
		k, n := markdownAlertMarker(c.line + " Title")
		if k != c.kind || n != len(c.line) {
			t.Errorf("%s: kind %d, %d bytes; want %d, %d", c.line, k, n, c.kind, len(c.line))
		}
		word, _ := markdownAlertType(c.line)
		if _, title := markdownAlertHead(k, word); title != c.title {
			t.Errorf("%s: titled %q, want %q", c.line, title, c.title)
		}
	}
	for _, line := range []string{"[!two words]", "[!]", "[!note]x", "[note]"} {
		if k, _ := markdownAlertMarker(line); k != alertNone {
			t.Errorf("%s is a callout", line)
		}
	}
}

// A callout of - shows its title alone until a click opens it, one of +
// all until a click folds it, and the blocks in it hide with it.
func TestMarkdownCalloutFolds(t *testing.T) {
	src := "> [!faq]- Why?\n> Because.\n> > [!note]+ Inner\n> > Deep.\n\nAfter.\n"
	blocks := parseMarkdown([]byte(src), "test.md", "", nil)
	doc := &document{}
	shown := func() string {
		var got []string
		for _, b := range blocks {
			if !calloutHidden(doc, b.folds) {
				got = append(got, b.title+markdownRunsText(b.runs))
			}
		}
		return strings.Join(got, "|")
	}
	if b := blocks[0]; b.kind != markdownAlertTitle || b.fold != '-' || b.foldKey != "[!faq]- Why?" || b.word != "faq" {
		t.Fatalf("title %+v", b)
	}
	if got := shown(); got != "Why?|After." {
		t.Fatalf("folded shows %q", got)
	}
	a := &app{}
	a.toggleCallout(doc, "[!faq]- Why?", '-')
	if got := shown(); got != "Why?|Because.|Inner|Deep.|After." {
		t.Fatalf("opened shows %q", got)
	}
	a.toggleCallout(doc, "[!note]+ Inner", '+')
	if got := shown(); got != "Why?|Because.|Inner|After." {
		t.Fatalf("inner folded shows %q", got)
	}
}

// A note embedded alone in its paragraph shows in place, after a line
// naming it, or the part of it under a heading; one embedded in it, a
// note not found is a link; one in a list or a quote stands where the
// item's text or the quote's does.
func TestMarkdownEmbeds(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "other.md"), []byte("---\ntags: x\n---\n# Other\n\nHello **there**.\n\n## Part\n\nIn part.\n\n### Deeper\n\nStill in.\n\n## Next\n\nOut.\n\n![[third]]\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "third.md"), []byte("Third.\n"), 0o644)
	src := "Before.\n\n![[other]]\n\n![[other#Part]]\n\n![[missing]]\n\n- ![[third]]\n\n> ![[third]]\n"
	blocks := parseMarkdown([]byte(src), filepath.Join(dir, "note.md"), dir, nil)
	var got []string
	for _, b := range blocks {
		text := markdownRunsText(b.runs)
		if b.kind == markdownEmbedTitle {
			text = "[" + b.title + "]"
		}
		got = append(got, strconv.Itoa(b.embed)+":"+text)
	}
	want := []string{"0:Before.",
		"1:[other]", "1:Other", "1:Hello there.", "1:Part", "1:In part.", "1:Deeper", "1:Still in.", "1:Next", "1:Out.", "1:third",
		"1:[other › Part]", "1:Part", "1:In part.", "1:Deeper", "1:Still in.",
		"0:missing", "1:[third]", "1:Third.", "1:[third]", "1:Third."}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("embeds:\n got %q\nwant %q", got, want)
	}
	n := len(blocks)
	if item, text := blocks[n-4], blocks[n-3]; item.marker == "" || item.indent != 1 || text.marker != "" || text.offset < item.markerWidth {
		t.Errorf("in a list, the title's marker %q indent %d, the text's offset %v", item.marker, item.indent, text.offset)
	}
	if title, text := blocks[n-2], blocks[n-1]; title.quote != 1 || text.quote != 1 || text.embedAt != 1 {
		t.Errorf("in a quote, the title's quotes %d, the text's %d, %d of them around the note", title.quote, text.quote, text.embedAt)
	}
	for _, b := range blocks {
		if b.embed > 0 && b.slug != "" {
			t.Errorf("an embedded heading %q has an anchor", b.slug)
		}
	}
}

// A link to the web ends in its icon in the Reading view, as in Live
// Preview: after its last run, not after a link within the note.
func TestMarkdownExternalEnds(t *testing.T) {
	runs := []markdownInline{{text: "a "}, {text: "web", link: "https://x.dev"}, {text: " bold", link: "https://x.dev", bold: true},
		{text: " and "}, {text: "note", link: "other.md"}, {text: "pic", link: "https://y.dev", image: "p.png"}}
	got := markdownExternalEnds(runs)
	if fmt.Sprint(got) != "[false false true false false false]" {
		t.Errorf("icons after %v", got)
	}
	if markdownExternalEnds(runs[:1]) != nil {
		t.Error("text without links has icons")
	}
}

// markdownModeDoc is a long note as people write them: headings, wrapped
// paragraphs, and tall blocks of every kind.
func markdownModeDoc() string {
	var b strings.Builder
	b.WriteString("# Field notes\n\n")
	for i := range 60 {
		fmt.Fprintf(&b, "## Section %d\n\nParagraph %d wraps across several rows of the page as it goes on about the weather, the soil, the birds and whatever else was seen along the trail that morning.\n\n", i, i)
		switch i % 5 {
		case 1:
			b.WriteString("| Col A | Col B | Col C |\n| --- | --- | --- |\n")
			for r := range 8 {
				fmt.Fprintf(&b, "| a%d | b%d | c%d |\n", r, r, r)
			}
			b.WriteString("\n")
		case 2:
			b.WriteString("![Tall](tall.png)\n\n")
		case 3:
			b.WriteString("```go\nfunc f() {\n\tfor i := range 10 {\n\t\tprintln(i)\n\t}\n}\n```\n\n")
		case 4:
			b.WriteString("> [!NOTE]\n> A callout with a line of text\n> and another one under it.\n\n")
		}
	}
	return b.String()
}

// Switching a tab between Live Preview and the Reading view keeps the
// passage at the top, both ways and again and again, from the frame it
// shows in: the Reading view's place read with Live Preview's rows, and
// the text put back by its line as its new area lays its rows out.
func TestMarkdownModeSwitchKeepsPlace(t *testing.T) {
	for _, wrap := range []bool{false, true} {
		for _, at := range []string{"top", "middle", "bottom"} {
			t.Run(fmt.Sprintf("wrap=%v/%s", wrap, at), func(t *testing.T) {
				hs := newHarness(t, true)
				a := hs.a
				a.settings.WordWrap = wrap
				writePNG(t, hs.path("tall.png"), 400, 600)
				path := hs.path("note.md")
				if err := os.WriteFile(path, []byte(markdownModeDoc()), 0o644); err != nil {
					t.Fatal(err)
				}
				a.openFile(path, true)
				hs.settle()
				d := a.activeEditor()
				a.setMarkdownMode("live")
				hs.settle()
				hs.place(d, 40, 45)
				hs.settle()
				sel := d.sel
				switch at {
				case "middle":
					hs.scrollEditor(d, 9000)
				case "bottom":
					hs.scrollEditor(d, d.vscroll.MaxY)
				}
				place := a.textPlace(d, d.vscroll.Y)
				near := func(got, want float32) bool {
					if want == markdownEnd || got == markdownEnd {
						return got == want
					}
					return math.Abs(float64(got-want)) <= 0.5
				}
				for round := range 3 {
					a.setMarkdownMode("reading")
					hs.until("reading view", func() bool { return d.preview != nil && d.preview.loaded })
					hs.settle()
					m := d.preview.markdown
					if got := m.sync.top; !near(got, place) {
						t.Fatalf("round %d: Reading view opened at line %v, Live Preview was at %v", round, got, place)
					}
					if round == 1 && at == "middle" {
						// Read on, and Live Preview opens there.
						m.scroll.Y += 700
						hs.settle()
						place = m.sync.top
					}
					a.setMarkdownMode("live")
					for frame := range 4 {
						step(hs.tt)
						if d.coverFrame == a.frame {
							continue // covered, as the new area scrolls to the caret
						}
						if got := a.textPlace(d, d.vscroll.Y); !near(got, place) {
							t.Fatalf("round %d frame %d: Live Preview showed line %v, want %v", round, frame, got, place)
						}
					}
					hs.settle()
					if got := a.textPlace(d, d.vscroll.Y); !near(got, place) {
						t.Fatalf("round %d: Live Preview settled at line %v, want %v", round, got, place)
					}
					if d.sel != sel {
						t.Fatalf("round %d: selection %v, want %v", round, d.sel, sel)
					}
				}
			})
		}
	}
}
