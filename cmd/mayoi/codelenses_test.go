package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mayoi/internal/highlight"
	"mayoi/internal/plugin"
)

const lensProbe = `import {commands, editor, languages, workspace, window} from "mayoi";
let seen;
commands.register("lens.publish", async (arg) => {
 const ed = await editor.active(), snap = await ed.document.snapshot();
 return languages.setCodeLenses(ed.document.ref, [{id:"analyze", line:Number(arg ?? 1), title:"Run Analysis", command:"lens.click", arg:"original"}], {version:snap.version});
});
commands.register("lens.update", async arg => {
 const ed = await editor.active(), update = JSON.parse(arg);
 return languages.setCodeLenses(ed.document.ref, update.items, {version:update.version});
});
commands.register("lens.click", (arg, context) => { seen = {arg,context}; });
commands.register("lens.seen", () => seen);
commands.register("lens.crash", () => { while(true) {} });
commands.register("lens.output", async arg => { const ref=JSON.parse(arg); await window.openText('{"ok":true}', {title:"Analysis Result", language:"json", windowId:ref.windowId}); });
`

func lensFiles() map[string]map[string]string {
	return map[string]map[string]string{"lens": {
		"plugin.json": `{"name":"lens","main":"main.ts","contributes":{"commands":[{"id":"lens.publish","title":"Publish"},{"id":"lens.update","title":"Update"},{"id":"lens.click","title":"Click"},{"id":"lens.seen","title":"Seen"},{"id":"lens.output","title":"Output"},{"id":"lens.crash","title":"Crash"}]}}`,
		"main.ts":     lensProbe,
	}}
}

func TestPluginCodeLensesVersionAndRuntime(t *testing.T) {
	hs := newHarness(t, false)
	a := hs.a
	a.newFile()
	d := a.activeEditor().document
	d.buf.Set("Document\nanalyze input\n")
	h := withPlugins(hs, lensFiles())
	if string(pluginRun(t, hs, h, "lens.publish", nil, nil)) != "true" {
		t.Fatal("publish failed")
	}
	hs.settle()
	if len(d.currentLenses()) != 1 {
		t.Fatal("missing actions")
	}
	old := d.lenses[0]
	a.runCodeLens(d, old, old.items[0])
	hs.until("lens click", func() bool { return string(pluginRun(t, hs, h, "lens.seen", nil, nil)) != "null" })
	seen := pluginRun(t, hs, h, "lens.seen", nil, nil)
	var result struct {
		Arg     string
		Context plugin.CommandContext
	}
	if err := json.Unmarshal(seen, &result); err != nil {
		t.Fatal(err)
	}
	if result.Arg != "original" || result.Context.Source != "codeLens" || *result.Context.Document != a.documentRef(d) || result.Context.Position.Line != 1 {
		t.Fatalf("wrong context: %s", seen)
	}
	d.buf.Replace(0, 0, "changed ")
	if len(d.currentLenses()) != 1 {
		t.Fatal("refresh removed the previous actions")
	}
	stale, _ := json.Marshal(map[string]any{"ref": a.documentRef(d), "version": old.version, "items": old.items})
	done := make(chan pluginReply, 1)
	go func() {
		value, err := h.Call(old.owner, old.generation, "languages.setCodeLenses", stale)
		done <- pluginReply{value, err}
	}()
	var reply pluginReply
	hs.until("stale publication", func() bool {
		select {
		case reply = <-done:
			return true
		default:
			return false
		}
	})
	if reply.err != nil || reply.value != false {
		t.Fatalf("stale version accepted: %+v", reply)
	}
	stale, _ = json.Marshal(map[string]any{"ref": a.documentRef(d), "version": d.buf.Version(), "items": old.items})
	h.reg.Reload("lens")
	if old.owner.Generation() == old.generation {
		t.Fatal("reload kept old instance identity")
	}
	go func() {
		value, err := h.Call(old.owner, old.generation, "languages.setCodeLenses", stale)
		done <- pluginReply{value, err}
	}()
	hs.until("old runtime publication", func() bool {
		select {
		case reply = <-done:
			return true
		default:
			return false
		}
	})
	if reply.err != nil || reply.value != false || len(d.currentLenses()) != 0 {
		t.Fatal("old runtime revived actions")
	}
}

func TestPluginOutputWindowAndLanguage(t *testing.T) {
	hs, other := newHarness(t, false), newHarness(t, true)
	a, b := hs.a, other.a
	a.newFile()
	b.newFile()
	ref := a.documentRef(a.activeEditor().document)
	h := withPlugins(hs, lensFiles())
	h.apps = func() []*app { return []*app{b, a} }
	raw, _ := json.Marshal(ref)
	pluginRun(t, hs, h, "lens.output", string(raw), nil)
	d := a.activeEditor().document
	if len(a.docs) != 2 || len(b.docs) != 1 || d.path != "" || languageOf(d) != "json" || highlight.Name(d.hl.Lexer()) != "JSON" {
		t.Fatalf("wrong output: %s/%s/%s", d.path, languageOf(d), highlight.Name(d.hl.Lexer()))
	}
	a.loadsClosed = true
	reply := pluginCall(t, hs, h, "window.openText", map[string]any{"windowId": ref.WindowID, "text": "late"})
	if reply.err == nil || len(b.docs) != 1 {
		t.Fatal("closed window output redirected")
	}
}

func TestPluginCodeLensGeometryAndClick(t *testing.T) {
	for _, wrap := range []bool{false, true} {
		t.Run(fmt.Sprint(wrap), func(t *testing.T) {
			hs := newHarness(t, false)
			a := hs.a
			a.settings.WordWrap = wrap
			a.newFile()
			d := a.activeEditor()
			d.buf.Set("Document\nanalyze input\nlast\n")
			h := withPlugins(hs, lensFiles())
			pluginRun(t, hs, h, "lens.publish", nil, nil)
			hs.settle()
			g := a.geometry(d, d.buf.Snapshot().LineCount())
			if math.Abs(float64(g.top(1)-g.top(0)-2*a.font.lineH)) > 0.1 {
				t.Fatalf("wrong gap geometry: %v %v", g.top(0), g.top(1))
			}
			r, ok := hs.tt.Find("Run Analysis")
			if !ok || r.H <= 0 || r.W <= 0 {
				t.Fatalf("missing button: %+v", r)
			}
			if err := hs.tt.Click("Run Analysis"); err != nil {
				t.Fatal(err)
			}
			hs.until("clicked action", func() bool { return string(pluginRun(t, hs, h, "lens.seen", nil, nil)) != "null" })
			if d.buf.String() != "Document\nanalyze input\nlast\n" {
				t.Fatal("button edited source")
			}
			hs.shot("code-lenses-" + fmt.Sprint(wrap))
		})
	}
}

func TestPluginCodeLensGeometryChanges(t *testing.T) {
	hs, d := foldHarness(t, "lenses.go", "package p\nfunc f() {\n x:=1\n}\n// "+strings.Repeat("wrap ", 120)+"\nvar after=1\n", false)
	a := hs.a
	h := withPlugins(hs, lensFiles())
	pluginRun(t, hs, h, "lens.publish", "5", nil)
	check := func(what string) {
		t.Helper()
		at, _ := d.buf.Snapshot().LineRange(5)
		hs.place(d, at, at)
		hs.settle()
		r, ok := hs.tt.Find("Run Analysis")
		anchor, visible := a.hoverAnchor(&hoverCard{ed: d, at: at})
		if !ok || !visible || math.Abs(float64(r.Y+r.H-anchor.Y)) > 1 {
			t.Fatalf("%s: button %+v, text %+v, visible %v", what, r, anchor, visible)
		}
	}
	check("plain")
	a.toggleFoldAt(d, 1)
	check("folded above")
	a.unfoldAllCmd(d)
	a.settings.WordWrap = true
	a.settings.WrapGen++
	check("wrapped")
	a.settings.FontSize = 20
	check("zoomed")
	a.settings.WordWrap = false
	a.settings.WrapGen++
	check("unwrapped after zoom")
	a.splitRight()
	hs.settle()
	if a.activeEditor().document != d.document {
		t.Fatal("split lost document")
	}
	if len(a.activeEditor().currentLenses()) != 1 {
		t.Fatal("split lost actions")
	}
}

func TestPluginCodeLensStopPaths(t *testing.T) {
	for _, action := range []string{"disable", "remove", "crash"} {
		t.Run(action, func(t *testing.T) {
			hs := newHarness(t, false)
			a := hs.a
			a.newFile()
			d := a.activeEditor().document
			d.buf.Set("Document\nanalyze input\n")
			h := withPlugins(hs, lensFiles())
			pluginRun(t, hs, h, "lens.publish", nil, nil)
			old := d.lenses[0]
			switch action {
			case "disable":
				w := &prefsWindow{m: &mayoi{s: a.settings}}
				w.setPluginSetting("lens", "enabled", false, true)
			case "remove":
				if err := os.RemoveAll(h.reg.Plugin("lens").Dir); err != nil {
					t.Fatal(err)
				}
				h.reg.Load()
			case "crash":
				limit := plugin.BusyLimit
				plugin.BusyLimit = 50 * time.Millisecond
				defer func() { plugin.BusyLimit = limit }()
				done := make(chan error, 1)
				go func() { _, err := h.reg.Run("lens.crash", nil); done <- err }()
				hs.until("crash", func() bool {
					select {
					case err := <-done:
						if err == nil {
							t.Fatal("crash succeeded")
						}
						return true
					default:
						return false
					}
				})
			}
			hs.until("actions cleared", func() bool { return len(d.currentLenses()) == 0 })
			if old.owner.Generation() == old.generation {
				t.Fatal("stop kept generation")
			}
		})
	}
}

func TestPluginCodeLensDuringActivation(t *testing.T) {
	hs := newHarness(t, false)
	a := hs.a
	a.newFile()
	d := a.activeEditor().document
	d.buf.Set("Document\nanalyze input\n")
	files := lensFiles()
	files["lens"]["main.ts"] += `export async function activate() {
const doc=(await editor.active()).document, snap=await doc.snapshot();
await languages.setCodeLenses(doc.ref,[{id:"early",line:1,title:"Early",command:"lens.click"}],{version:snap.version});
await new Promise(resolve=>setTimeout(resolve,400));
}`
	h := withPlugins(hs, files)
	done := make(chan pluginReply, 1)
	go func() { v, err := h.reg.Run("lens.seen", nil); done <- pluginReply{v, err} }()
	hs.until("actions during activation", func() bool { return len(d.currentLenses()) == 1 })
	if h.reg.Plugin("lens").Started() {
		t.Fatal("fixture did not pause activation")
	}
	batch := d.lenses[0]
	a.runCodeLens(d, batch, batch.items[0])
	hs.until("activation ended", func() bool {
		select {
		case result := <-done:
			if result.err != nil {
				t.Fatal(result.err)
			}
			return true
		default:
			return false
		}
	})
	hs.until("early click ran", func() bool { return string(pluginRun(t, hs, h, "lens.seen", nil, nil)) != "null" })
}

func TestPluginCodeLensPointerExpiresOnEdit(t *testing.T) {
	hs := newHarness(t, false)
	a := hs.a
	a.newFile()
	d := a.activeEditor().document
	d.buf.Set("old document\nanalyze old\n")
	h := withPlugins(hs, lensFiles())
	pluginRun(t, hs, h, "lens.publish", nil, nil)
	hs.settle()
	r, ok := hs.tt.Find("Run Analysis")
	if !ok {
		t.Fatal("no button")
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	hs.tt.Press(x, y)
	d.buf.Set("new document\nanalyze new\n")
	d.lenses[0].version = d.buf.Version()
	hs.settle()
	hs.tt.Release(x, y)
	hs.settle()
	for range 10 {
		if got := pluginRun(t, hs, h, "lens.seen", nil, nil); string(got) != "null" {
			t.Fatalf("old pointer press invoked a replaced action: %s", got)
		}
	}
}

func TestCodeLensPositionsFollowEdits(t *testing.T) {
	const text = "header 😀\nanalyze one\nmiddle\nanalyze two\nlast\n"
	for _, tc := range []struct {
		name  string
		edits []textEdit
		want  []int
	}{
		{name: "character above", edits: []textEdit{{0, 0, "字"}}, want: []int{1, 3}},
		{name: "newline at anchor", edits: []textEdit{{9, 9, "\n"}}, want: []int{2, 4}},
		{name: "newline inside anchor", edits: []textEdit{{16, 16, "\n"}}, want: []int{1, 4}},
		{name: "delete above", edits: []textEdit{{0, 9, ""}}, want: []int{0, 2}},
		{name: "delete anchor", edits: []textEdit{{9, 21, ""}}, want: []int{2}},
		{name: "join anchor", edits: []textEdit{{8, 9, ""}}, want: []int{0, 2}},
		{name: "multiple edits", edits: []textEdit{{21, 21, "new\n"}, {0, 0, "new\n"}}, want: []int{2, 5}},
		{name: "replace several lines", edits: []textEdit{{0, 45, strings.ToUpper(text)}}, want: []int{1, 3}},
		{name: "delete document", edits: []textEdit{{0, 45, ""}}, want: []int{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &document{buf: ui.NewTextBuffer(text)}
			d.lenses = []codeLensBatch{{items: []codeLens{{Line: 1}, {Line: 3}}, snap: d.buf.Snapshot()}}
			for _, e := range tc.edits {
				d.buf.Replace(e.start, e.end, e.text)
			}
			d.codeLensesFollow(tc.edits, d.buf.Snapshot())
			items := d.lenses[0].items
			if len(items) != len(tc.want) {
				t.Fatalf("got %+v, want lines %v", items, tc.want)
			}
			for i, line := range tc.want {
				if items[i].Line != line {
					t.Fatalf("got %+v, want lines %v", items, tc.want)
				}
			}
		})
	}
}

func TestPluginCodeLensRefreshKeepsLayout(t *testing.T) {
	for _, wrap := range []bool{false, true} {
		t.Run(fmt.Sprint(wrap), func(t *testing.T) {
			hs, d := editHarness(t, "lenses.txt", "Document\nanalyze one\nmiddle\nanalyze two\nlast\nanalyze three\n")
			a := hs.a
			a.settings.WordWrap = wrap
			a.settings.AutoSave = false
			h := withPlugins(hs, lensFiles())
			items := []codeLens{
				{ID: "one", Line: 1, Title: "Run Analysis", Command: "lens.click"},
				{ID: "two", Line: 3, Title: "Run Second", Command: "lens.click"},
				{ID: "three", Line: 5, Title: "Run Third", Command: "lens.click"},
			}
			publish := func(version uint64, items []codeLens) string {
				t.Helper()
				raw, err := json.Marshal(map[string]any{"version": version, "items": items})
				if err != nil {
					t.Fatal(err)
				}
				return string(pluginRun(t, hs, h, "lens.update", string(raw), nil))
			}
			if publish(d.buf.Version(), items) != "true" {
				t.Fatal("publish failed")
			}
			_, at := d.buf.Snapshot().LineRange(1)
			hs.place(d, at, at)
			positions := map[string]ui.Rect{}
			for _, item := range items {
				r, ok := hs.tt.Find(item.Title)
				if !ok {
					t.Fatalf("missing %s", item.Title)
				}
				positions[item.Title] = r
			}
			textAt, _ := d.buf.Snapshot().LineRange(5)
			before, _ := a.hoverAnchor(&hoverCard{ed: d, at: textAt})
			y, old := d.vscroll.Y, d.lenses[0]
			hs.shot("code-lenses-refresh-before-" + fmt.Sprint(wrap))
			check := func() {
				t.Helper()
				for title, want := range positions {
					if r, ok := hs.tt.Find(title); !ok || r != want {
						t.Fatalf("%s moved or disappeared: %+v, want %+v", title, r, want)
					}
				}
				at, _ := d.buf.Snapshot().LineRange(5)
				after, ok := a.hoverAnchor(&hoverCard{ed: d, at: at})
				if !ok || after.Y != before.Y || d.vscroll.Y != y {
					t.Fatalf("source jumped: before %+v, after %+v, scroll %v -> %v", before, after, y, d.vscroll.Y)
				}
			}
			for range 3 {
				hs.tt.Type("x")
				hs.settle()
				check()
			}
			hs.shot("code-lenses-refresh-pending-" + fmt.Sprint(wrap))
			if err := hs.tt.Click("Run Analysis"); err != nil {
				t.Fatal(err)
			}
			a.runCodeLens(d.document, old, old.items[0])
			if got := pluginRun(t, hs, h, "lens.seen", nil, nil); string(got) != "null" {
				t.Fatalf("stale command ran: %s", got)
			}
			if publish(old.version, nil) != "false" {
				t.Fatal("stale result accepted")
			}
			check()
			if publish(d.buf.Version(), items) != "true" {
				t.Fatal("refresh failed")
			}
			check()
			version := d.buf.Version()
			saveAndRead(t, hs, d)
			saveAndRead(t, hs, d)
			if d.buf.Version() != version {
				t.Fatal("save changed text version")
			}
			check()
			if err := hs.tt.Click("Run Analysis"); err != nil {
				t.Fatal(err)
			}
			hs.until("refreshed action ran", func() bool { return string(pluginRun(t, hs, h, "lens.seen", nil, nil)) != "null" })
			if publish(d.buf.Version(), nil) != "true" || len(d.currentLenses()) != 0 {
				t.Fatal("empty result kept actions")
			}
		})
	}
}

func TestPluginCodeLensFollowsTypingAndUndo(t *testing.T) {
	hs, d := editHarness(t, "lenses.txt", "Document\nanalyze input\nlast\n")
	h := withPlugins(hs, lensFiles())
	pluginRun(t, hs, h, "lens.publish", nil, nil)
	at, _ := d.buf.Snapshot().LineRange(1)
	hs.place(d, at, at)
	hs.tt.Type("\n")
	hs.settle()
	check := func(line int) {
		t.Helper()
		batches := d.currentLenses()
		if len(batches) != 1 || batches[0].items[0].Line != line {
			t.Fatalf("action did not follow line %d: %+v", line, batches)
		}
		at, _ := d.buf.Snapshot().LineRange(line)
		anchor, visible := hs.a.hoverAnchor(&hoverCard{ed: d, at: at})
		r, ok := hs.tt.Find("Run Analysis")
		if !visible || !ok || math.Abs(float64(r.Y+r.H-anchor.Y)) > 1 {
			t.Fatalf("button %+v detached from text %+v", r, anchor)
		}
	}
	check(2)
	d.undo()
	hs.settle()
	check(1)
	d.redo()
	hs.settle()
	check(2)
	_, end := d.buf.Snapshot().LineRange(3)
	d.edit([2]int{}, textEdit{0, 0, "prefix\n"}, textEdit{end, end, "\n"})
	hs.settle()
	check(3)
	d.undo()
	hs.settle()
	check(2)
	d.edit([2]int{}, textEdit{0, 9, ""})
	hs.settle()
	check(1)
	at, end = d.buf.Snapshot().LineRange(1)
	d.edit([2]int{}, textEdit{at, end + 1, ""})
	hs.settle()
	if len(d.currentLenses()) != 0 {
		t.Fatal("deleted anchor kept its action")
	}
}

func TestPluginCodeLensRepeatedMarkers(t *testing.T) {
	for _, native := range []bool{false, true} {
		for _, tc := range []struct {
			name, text string
			anchor     int
			edit       textEdit
			want       int
		}{
			{
				name: "insert request",
				text: "###\nGET /old\n",
				edit: textEdit{0, 0, "###\nGET /new\n"},
				want: 2,
			},
			{
				name:   "delete request",
				text:   "###\nGET /new\n###\nGET /old\n",
				anchor: 2,
				edit:   textEdit{0, 13, ""},
			},
		} {
			t.Run(fmt.Sprint(native)+"/"+tc.name, func(t *testing.T) {
				hs, d := editHarness(t, "requests.txt", tc.text)
				h := withPlugins(hs, lensFiles())
				pluginRun(t, hs, h, "lens.publish", fmt.Sprint(tc.anchor), nil)
				check := func(line int) {
					t.Helper()
					batches := d.currentLenses()
					if len(batches) != 1 || len(batches[0].items) != 1 || batches[0].items[0].Line != line {
						t.Fatalf("request action lost its anchor at line %d: %+v", line, batches)
					}
					if _, ok := hs.tt.Find("Run Analysis"); !ok {
						t.Fatal("request action disappeared")
					}
				}
				if native {
					hs.place(d, tc.edit.start, tc.edit.end)
					if tc.edit.text == "" {
						hs.tt.Key(0, ui.KeyBackspace)
					} else {
						hs.tt.Type(tc.edit.text)
					}
				} else {
					d.edit([2]int{}, tc.edit)
				}
				hs.settle()
				check(tc.want)
				d.undo()
				hs.settle()
				check(tc.anchor)
				d.redo()
				hs.settle()
				check(tc.want)
			})
		}
	}
}

func TestPluginCodeLensMoveLines(t *testing.T) {
	for _, tc := range []struct {
		name  string
		down  bool
		spans [][2]int
		want  []int
	}{
		{name: "down", down: true, spans: [][2]int{{0, 0}}, want: []int{1, 0, 2, 3}},
		{name: "up", spans: [][2]int{{1, 1}}, want: []int{1, 0, 2, 3}},
		{name: "block", down: true, spans: [][2]int{{0, 1}}, want: []int{1, 2, 0, 3}},
		{name: "multiple", down: true, spans: [][2]int{{0, 0}, {2, 2}}, want: []int{1, 0, 3, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hs, d := editHarness(t, "lenses.txt", "func TestA() {}\nfunc TestB() {}\nfunc TestC() {}\nfunc TestD() {}\n")
			h := withPlugins(hs, lensFiles())
			items := make([]codeLens, 4)
			for i := range items {
				items[i] = codeLens{
					ID:      fmt.Sprint(i),
					Line:    i,
					Title:   fmt.Sprint("Run ", i),
					Command: "lens.click",
				}
			}
			raw, err := json.Marshal(map[string]any{"version": d.buf.Version(), "items": items})
			if err != nil {
				t.Fatal(err)
			}
			pluginRun(t, hs, h, "lens.update", string(raw), nil)
			var spans [][2]int
			for _, lines := range tc.spans {
				start, _ := d.buf.Snapshot().LineRange(lines[0])
				_, end := d.buf.Snapshot().LineRange(lines[1])
				spans = append(spans, [2]int{start, end})
			}
			hs.setSpans(d, spans...)
			moveLines(d, tc.down)
			hs.settle()
			check := func(want []int) {
				t.Helper()
				batches := d.currentLenses()
				if len(batches) != 1 || len(batches[0].items) != len(want) {
					t.Fatalf("moving lines removed actions: %+v", batches)
				}
				for i, item := range batches[0].items {
					if item.ID != items[i].ID || item.Line != want[i] {
						t.Fatalf("action %s is at line %d, want %v", item.ID, item.Line, want)
					}
				}
			}
			check(tc.want)
			d.undo()
			hs.settle()
			check([]int{0, 1, 2, 3})
			d.redo()
			hs.settle()
			check(tc.want)
		})
	}
}

func TestPluginCodeLensUndoKeepsCurrentPublication(t *testing.T) {
	hs, d := editHarness(t, "requests.txt", "###\nGET /old\n")
	h := withPlugins(hs, lensFiles())
	pluginRun(t, hs, h, "lens.publish", "0", nil)
	d.edit([2]int{}, textEdit{0, 0, "###\nGET /new\n"})
	update := map[string]any{
		"version": d.buf.Version(),
		"items": []codeLens{{
			ID:      "analyze",
			Line:    2,
			Title:   "Updated Action",
			Command: "lens.click",
			Arg:     "updated",
		}},
	}
	raw, err := json.Marshal(update)
	if err != nil {
		t.Fatal(err)
	}
	pluginRun(t, hs, h, "lens.update", string(raw), nil)
	d.undo()
	hs.settle()
	batches := d.currentLenses()
	if len(batches) != 1 || len(batches[0].items) != 1 {
		t.Fatal("undo lost current publication")
	}
	item := batches[0].items[0]
	if item.Line != 0 || item.Title != "Updated Action" || item.Arg != "updated" {
		t.Fatalf("undo restored more than the position: %+v", item)
	}
	hs.a.runCodeLens(d.document, batches[0], item)
	if got := pluginRun(t, hs, h, "lens.seen", nil, nil); string(got) != "null" {
		t.Fatalf("undo made a stale action executable: %s", got)
	}
	update["version"], update["items"] = d.buf.Version(), []codeLens{}
	raw, err = json.Marshal(update)
	if err != nil {
		t.Fatal(err)
	}
	pluginRun(t, hs, h, "lens.update", string(raw), nil)
	d.redo()
	hs.settle()
	if len(d.currentLenses()) != 0 {
		t.Fatal("redo revived cleared actions")
	}
}

func TestPluginCodeLensRefreshDuringComposition(t *testing.T) {
	for _, refresh := range []bool{false, true} {
		t.Run(fmt.Sprint(refresh), func(t *testing.T) {
			hs, d := editHarness(t, "lenses.txt", "ab\nab\nfunc TestX() {}\n")
			h := withPlugins(hs, lensFiles())
			pluginRun(t, hs, h, "lens.publish", "2", nil)
			hs.setSpans(d, [2]int{3, 5}, [2]int{0, 2})
			hs.tt.Compose("ni", 2)
			hs.settle()
			if !d.composing || !d.held {
				t.Fatal("fixture did not hold mirrored input")
			}
			if refresh && string(pluginRun(t, hs, h, "lens.publish", "2", nil)) != "false" {
				t.Fatal("accepted actions from a pending composition")
			}
			hs.tt.Type("你")
			hs.settle()
			expectText(t, d, "你\n你\nfunc TestX() {}\n")
			batches := d.currentLenses()
			if len(batches) != 1 || len(batches[0].items) != 1 || batches[0].items[0].Line != 2 {
				t.Fatalf("composition moved the function action: %+v", batches)
			}
			if string(pluginRun(t, hs, h, "lens.publish", "2", nil)) != "true" {
				t.Fatal("actions stayed blocked after composition committed")
			}
			if d.lenses[0].version != d.buf.Version() {
				t.Fatal("refresh did not use the committed version")
			}
		})
	}
}
