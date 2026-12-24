package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

type stoppedCall struct {
	name string
	gen  uint64
}

type fakeHost struct {
	mu       sync.Mutex
	calls    []string
	stopped  []stoppedCall
	onCall   func(p *Plugin, gen uint64, method string, args json.RawMessage) (any, error, bool)
	settings map[string]json.RawMessage
	logs     []LogLine
}

func (h *fakeHost) Call(p *Plugin, generation uint64, method string, args json.RawMessage) (any, error) {
	h.mu.Lock()
	h.calls = append(h.calls, method+" "+string(args))
	onCall := h.onCall
	h.mu.Unlock()
	if onCall != nil {
		if res, err, handled := onCall(p, generation, method, args); handled {
			return res, err
		}
	}
	switch method {
	case "editor.active":
		return map[string]any{"id": 1, "selections": []any{}, "document": map[string]any{"id": 7, "path": "/a.txt", "version": 3}}, nil
	case "document.text":
		return "hello world", nil
	}
	return nil, nil
}
func (h *fakeHost) Stopped(p *Plugin, generation uint64) {
	h.mu.Lock()
	h.stopped = append(h.stopped, stoppedCall{name: p.Name, gen: generation})
	h.mu.Unlock()
}
func (h *fakeHost) stoppedCalls() []stoppedCall {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.stopped)
}
func (h *fakeHost) Settings(name string) json.RawMessage { return h.settings[name] }
func (h *fakeHost) MayoiSetting(key string) any          { return nil }
func (h *fakeHost) Folder() string                       { return "/work/folder" }
func (h *fakeHost) Changed()                             {}
func (h *fakeHost) Logged(p *Plugin, line LogLine) {
	h.mu.Lock()
	h.logs = append(h.logs, line)
	h.mu.Unlock()
}

func (h *fakeHost) called(prefix string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.calls {
		if strings.HasPrefix(c, prefix) {
			return c
		}
	}
	return ""
}

func writePlugin(t *testing.T, root, name string, files map[string]string) {
	t.Helper()
	for f, body := range files {
		p := filepath.Join(root, name, f)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func newRegistry(t *testing.T) (*Registry, *fakeHost, Dirs) {
	t.Helper()
	root := t.TempDir()
	dirs := Dirs{Plugins: filepath.Join(root, "plugins"), Scripts: filepath.Join(root, "scripts"), Storage: filepath.Join(root, "storage")}
	os.MkdirAll(dirs.Plugins, 0o755)
	os.MkdirAll(dirs.Scripts, 0o755)
	h := &fakeHost{settings: map[string]json.RawMessage{}}
	r := New(dirs, h)
	r.Version = "0.20.0"
	t.Cleanup(r.Close)
	return r, h, dirs
}

func TestCommandRoundTrip(t *testing.T) {
	r, h, dirs := newRegistry(t)
	writePlugin(t, dirs.Plugins, "word-count", map[string]string{
		"plugin.json": `{
			// comments are fine
			"name": "word-count", "main": "main.ts",
			"contributes": {
				"commands": [{"id": "word-count.count", "title": "Count Words", "title:zh-Hans": "统计字数"}],
				"settings": {"factor": {"type": "number", "default": 2}},
			},
		}`,
		"main.ts": `import { commands, editor, settings, storage } from "mayoi";
import { words } from "./lib/count";
commands.register("word-count.count", async (arg?: string) => {
  const ed = await editor.active();
  const text: string = await ed!.document.text();
  storage.set("last", text.length);
  return { words: words(text) * settings.get("factor"), arg, path: ed!.document.path, stored: storage.get("last") };
});`,
		"lib/count.ts": `export function words(s: string): number { return s.split(/\s+/).filter(Boolean).length; }`,
	})
	r.Load()
	cmds := r.Commands("zh-Hans")
	if len(cmds) != 1 || cmds[0].Title != "统计字数" {
		t.Fatalf("commands = %+v", cmds)
	}
	res, err := r.Run("word-count.count", "x")
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Words  int
		Arg    string
		Path   string
		Stored int
	}
	json.Unmarshal(res, &out)
	if out.Words != 4 || out.Arg != "x" || out.Path != "/a.txt" || out.Stored != 11 {
		t.Fatalf("result = %s", res)
	}
	if h.called("document.text") == "" {
		t.Fatal("document.text was not called")
	}
	// The store is on disk.
	data, _ := os.ReadFile(filepath.Join(dirs.Storage, "word-count", "global.json"))
	if !strings.Contains(string(data), `"last": 11`) {
		t.Fatalf("store = %s", data)
	}
	// Settings override the default.
	h.settings["word-count"] = json.RawMessage(`{"factor": 10}`)
	res, _ = r.Run("word-count.count", nil)
	json.Unmarshal(res, &out)
	if out.Words != 20 {
		t.Fatalf("with settings: %s", res)
	}
	// Disabled, it does not run.
	h.settings["word-count"] = json.RawMessage(`{"enabled": false}`)
	if _, err := r.Run("word-count.count", nil); err == nil {
		t.Fatal("a disabled plugin ran")
	}
}

// A plugin whose manifest says "enabled": false starts off, and its
// settings turn it on.
func TestManifestStartsOff(t *testing.T) {
	r, h, dirs := newRegistry(t)
	writePlugin(t, dirs.Plugins, "quiet", map[string]string{
		"plugin.json": `{"name": "quiet", "main": "main.js", "enabled": false, "contributes": {"commands": [{"id": "quiet.x", "title": "X"}]}}`,
		"main.js":     `import { commands } from "mayoi"; commands.register("quiet.x", () => 1);`,
	})
	r.Load()
	if _, err := r.Run("quiet.x", nil); err == nil {
		t.Fatal("a plugin off by default ran")
	}
	h.settings["quiet"] = json.RawMessage(`{"enabled": true}`)
	if _, err := r.Run("quiet.x", nil); err != nil {
		t.Fatalf("turned on: %v", err)
	}
	delete(h.settings, "quiet")
	if !r.Plugin("quiet").Stats().Disabled {
		t.Fatal("without its setting, the plugin is on")
	}
}

func TestImportsStayInFolder(t *testing.T) {
	r, _, dirs := newRegistry(t)
	writePlugin(t, dirs.Plugins, "bad", map[string]string{
		"plugin.json": `{"name": "bad", "main": "main.js", "contributes": {"commands": [{"id": "bad.x", "title": "X"}]}}`,
		"main.js":     `import fs from "node:fs";`,
	})
	writePlugin(t, dirs.Plugins, "escape", map[string]string{
		"plugin.json": `{"name": "escape", "main": "main.js", "contributes": {"commands": [{"id": "escape.x", "title": "X"}]}}`,
		"main.js":     `import x from "../bad/main.js";`,
	})
	writePlugin(t, dirs.Plugins, "evil", map[string]string{
		"plugin.json": `{"name": "evil", "main": "main.js", "contributes": {"commands": [{"id": "evil.x", "title": "X"}]}}`,
		"main.js":     `import { commands } from "mayoi"; commands.register("evil.x", () => eval("1+1"));`,
	})
	r.Load()
	if _, err := r.Run("bad.x", nil); err == nil || !strings.Contains(err.Error(), "node:fs") {
		t.Fatalf("node: import: %v", err)
	}
	if _, err := r.Run("escape.x", nil); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("escaping import: %v", err)
	}
	if _, err := r.Run("evil.x", nil); err == nil {
		t.Fatal("eval ran")
	}
}

func TestBusyPluginIsStopped(t *testing.T) {
	old := BusyLimit
	BusyLimit = 300 * time.Millisecond
	defer func() { BusyLimit = old }()
	r, _, dirs := newRegistry(t)
	writePlugin(t, dirs.Plugins, "spin", map[string]string{
		"plugin.json": `{"name": "spin", "main": "main.js", "contributes": {"commands": [{"id": "spin.go", "title": "Go"}, {"id": "spin.ok", "title": "OK"}]}}`,
		"main.js":     `import { commands } from "mayoi"; commands.register("spin.go", () => { while (true) {} }); commands.register("spin.ok", () => 1);`,
	})
	r.Load()
	began := time.Now()
	if _, err := r.Run("spin.go", nil); err == nil {
		t.Fatal("the loop returned")
	}
	if d := time.Since(began); d > 3*time.Second {
		t.Fatalf("stopped after %v", d)
	}
	// The stop is noted as the runtime ends, just after the call returns.
	p := r.Plugin("spin")
	st := p.Stats()
	for end := time.Now().Add(time.Second); st.Active && time.Now().Before(end); st = p.Stats() {
		time.Sleep(10 * time.Millisecond)
	}
	if st.Active || st.Crashes != 1 {
		t.Fatalf("stats = %+v", st)
	}
	// It starts again on the next call.
	if res, err := r.Run("spin.ok", nil); err != nil || string(res) != "1" {
		t.Fatalf("after a stop: %s %v", res, err)
	}
}

func TestUserScript(t *testing.T) {
	r, _, dirs := newRegistry(t)
	os.WriteFile(filepath.Join(dirs.Scripts, "text.ts"), []byte(`export function upperCase(s: string) { return s.toUpperCase(); }
export async function sortLines(s: string) { return s.split("\n").sort().join("\n"); }`), 0o644)
	r.Load()
	var ids []string
	for _, c := range r.Commands("") {
		ids = append(ids, c.ID+"="+c.Title)
	}
	if strings.Join(ids, ",") != "script.text.sortLines=Sort Lines,script.text.upperCase=Upper Case" {
		t.Fatalf("commands = %v", ids)
	}
	res, err := r.Run("script.text.upperCase", "abc")
	if err != nil || string(res) != `"ABC"` {
		t.Fatalf("upperCase = %s, %v", res, err)
	}
	res, err = r.Run("script.text.sortLines", "b\na")
	if err != nil || string(res) != `"a\nb"` {
		t.Fatalf("sortLines = %s, %v", res, err)
	}
}

func TestEventsAndConsole(t *testing.T) {
	r, h, dirs := newRegistry(t)
	writePlugin(t, dirs.Plugins, "listen", map[string]string{
		"plugin.json": `{"name": "listen", "main": "main.js", "activation": ["onLanguage:go"]}`,
		"main.js": `import { events, window } from "mayoi";
console.log("loaded", { a: 1 });
events.on("editor.didSave", (e) => window.notify("saved " + e.path));`,
	})
	r.Load()
	r.Activate("onLanguage:markdown")
	time.Sleep(50 * time.Millisecond)
	if r.Plugin("listen").Started() {
		t.Fatal("started for another language")
	}
	r.Activate("onLanguage:go")
	deadline := time.Now().Add(3 * time.Second)
	for !r.Plugin("listen").Subscribed("editor.didSave") {
		if time.Now().After(deadline) {
			t.Fatal("did not subscribe")
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.Emit("editor.didSave", map[string]string{"path": "/x.go"})
	for h.called("window.notify") == "" {
		if time.Now().After(deadline) {
			t.Fatal("no notification")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if c := h.called("window.notify"); !strings.Contains(c, "saved /x.go") {
		t.Fatalf("notify = %s", c)
	}
	logs := r.Plugin("listen").Logs()
	if !slicesContainsMsg(logs, `loaded {"a":1}`) {
		t.Fatalf("logs = %+v", logs)
	}
}

func slicesContainsMsg(lines []LogLine, msg string) bool {
	for _, l := range lines {
		if l.Message == msg {
			return true
		}
	}
	return false
}

func TestManifestChecks(t *testing.T) {
	for _, bad := range []string{
		`{"name": "Bad"}`,
		`{"name": "git"}`,
		`{"name": "x", "contributes": {"commands": [{"id": "y.a", "title": "A"}]}}`,
		`{"name": "x", "contributes": {"commands": [{"id": "x.a"}]}}`,
		`{"name": "x", "main": "../y.js"}`,
		`{"name": "x", "mayoi": "soon"}`,
		`{"name": "x", "contributes": {"previews": [{"id": "x.p", "pattern": "*.d2", "output": "png"}]}}`,
		`{"name": "x", "main": "m.ts", "contributes": {"agents": [{"id": "y.a", "name": "A", "resume": "a {id}"}]}}`,
		`{"name": "x", "main": "m.ts", "contributes": {"agents": [{"id": "x.a", "name": "A"}]}}`,
		`{"name": "x", "main": "m.ts", "contributes": {"agents": [{"id": "x.a", "name": "A", "resume": "a", "tint": "red"}]}}`,
		`{"name": "x", "contributes": {"agents": [{"id": "x.a", "name": "A", "resume": "a"}]}}`,
		`{"name": "x", "contributes": {"agents": [{"id": "x.a", "name": "A", "resume": "a", "sessions": {"glob": "~/*.x", "format": "xml"}}]}}`,
		`{"name": "x", "contributes": {"themes": [{"id": "x.t", "label": "T", "path": "l.json", "darkPath": "d.json", "dark": true}]}}`,
		`{"name": "x", "contributes": {"iconThemes": [{"id": "y.i", "label": "I", "path": "i.json"}]}}`,
		`{"name": "x", "contributes": {"iconThemes": [{"id": "x.i", "label": "I"}]}}`,
		`{"name": "x", "contributes": {"iconThemes": [{"id": "x.i", "label": "I", "path": "../i.json"}]}}`,
		`{"name": "x", "contributes": {"iconThemes": [{"id": "x.i", "label": "I", "path": "/i.json"}]}}`,
	} {
		if _, err := ParseManifest([]byte(bad)); err == nil {
			t.Errorf("%s parsed", bad)
		}
	}
	m, err := ParseManifest([]byte(`{"name": "x", "contributes": {"agents": [{"id": "x.a", "name": "A", "resume": "a {id}",
		"tint": ["#d97757", "#c15f3c"], "sessions": {"glob": "~/.x/**/*.jsonl", "format": "jsonl", "id": "sessionId"}}]}}`))
	if err != nil || m.Contributes.Agents[0].Tint != (Tint{"#d97757", "#c15f3c"}) || m.Contributes.Agents[0].Sessions.ID != "sessionId" {
		t.Errorf("an agent of files: %v %+v", err, m)
	}
	m, err = ParseManifest([]byte(`{"name": "x", "contributes": {"iconThemes": [{"id": "x.i", "label": "I", "path": "dist/i.json"}]}}`))
	if err != nil || m.Contributes.IconThemes[0].Path != "dist/i.json" {
		t.Errorf("an icon theme: %v %+v", err, m)
	}
	if !Satisfies("0.20.1", ">=0.20.0 <1.0.0") || Satisfies("0.19.0", ">=0.20.0") || !Satisfies("dev", ">=9") {
		t.Fatal("Satisfies")
	}
	if !Satisfies("0.20.3", "^0.20.0") || Satisfies("0.21.0", "^0.20.0") {
		t.Fatal("caret")
	}
}

func TestPack(t *testing.T) {
	r, _, dirs := newRegistry(t)
	writePlugin(t, dirs.Plugins, "packed", map[string]string{
		"plugin.json":                         `{"name": "packed", "main": "main.ts", "contributes": {"commands": [{"id": "packed.x", "title": "X"}]}}`,
		"main.ts":                             `import { commands } from "mayoi"; import { shout } from "shouty"; import pad from "@acme/pad/left"; commands.register("packed.x", (s?: string) => pad(shout(s ?? "")));`,
		"node_modules/shouty/package.json":    `{"name": "shouty", "exports": {".": {"import": "./dist/index.mjs", "require": "./dist/index.cjs"}}}`,
		"node_modules/shouty/dist/index.mjs":  `import { bang } from "./bang.mjs"; export function shout(s) { return bang(s.toUpperCase()); }`,
		"node_modules/shouty/dist/bang.mjs":   `export const bang = (s) => s + "!";`,
		"node_modules/@acme/pad/package.json": `{"name": "@acme/pad", "type": "module"}`,
		"node_modules/@acme/pad/left.js":      `export default function pad(s) { return ">" + s; }`,
	})
	res, err := Pack(filepath.Join(dirs.Plugins, "packed"))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rewrote) != 1 || len(res.Files) != 3 {
		t.Fatalf("pack = %+v", res)
	}
	// Without node_modules, it runs from vendor/.
	os.RemoveAll(filepath.Join(dirs.Plugins, "packed", "node_modules"))
	r.Load()
	out, err := r.Run("packed.x", "hi")
	if err != nil || string(out) != `">HI!"` {
		t.Fatalf("run = %s, %v", out, err)
	}
}

// Load notes where each plugin of the folder came from: Git, as
// plugins.json says, or a link, as mayoi plugin dev makes.
func TestOrigin(t *testing.T) {
	r, _, dirs := newRegistry(t)
	writePlugin(t, dirs.Plugins, "from-git", map[string]string{"plugin.json": `{"name": "from-git", "author": "Ann"}`})
	writePlugin(t, dirs.Plugins, "copied", map[string]string{"plugin.json": `{"name": "copied"}`})
	elsewhere := t.TempDir()
	writePlugin(t, elsewhere, "linked", map[string]string{"plugin.json": `{"name": "linked"}`})
	if err := os.Symlink(filepath.Join(elsewhere, "linked"), filepath.Join(dirs.Plugins, "linked")); err != nil {
		t.Skip(err)
	}
	WriteRecords(dirs.Plugins, Records{"from-git": {URL: "https://github.com/ann/from-git", Commit: "abc"}})
	r.Load()
	if o := r.Origin("from-git"); !o.FromGit || o.URL != "https://github.com/ann/from-git" || o.Linked {
		t.Errorf("from-git came from %+v", o)
	}
	if o := r.Origin("linked"); !o.Linked || o.FromGit {
		t.Errorf("linked came from %+v", o)
	}
	if o := r.Origin("copied"); o != (Origin{}) {
		t.Errorf("copied came from %+v", o)
	}
	if p := r.Plugin("from-git"); p == nil || p.Author != "Ann" {
		t.Errorf("the author of from-git is not read: %+v", p)
	}
}

// TestStateIsOneOfALife: a plugin's state is one word at a time, as its
// code starts, is turned off and on, and as it only declares.
func TestStateIsOneOfALife(t *testing.T) {
	r, h, dirs := newRegistry(t)
	writePlugin(t, dirs.Plugins, "life", map[string]string{
		"plugin.json": `{"name": "life", "main": "main.js", "contributes": {"commands": [{"id": "life.x", "title": "X"}]}}`,
		"main.js":     `import { commands } from "mayoi"; commands.register("life.x", () => 1);`,
	})
	writePlugin(t, dirs.Plugins, "look", map[string]string{
		"plugin.json": `{"name": "look", "contributes": {"commands": []}}`,
	})
	r.Load()
	state := func(name string) State { return r.Plugin(name).Stats().State }
	if got := state("life"); got != StateIdle {
		t.Fatalf("before its first call: %v", got)
	}
	if got := state("look"); got != StateStatic {
		t.Fatalf("without code: %v", got)
	}
	if _, err := r.Run("life.x", nil); err != nil {
		t.Fatal(err)
	}
	if got := state("life"); got != StateRunning {
		t.Fatalf("after its first call: %v", got)
	}
	h.settings["life"] = json.RawMessage(`{"enabled": false}`)
	r.Toggled("life")
	if got := state("life"); got != StateOff {
		t.Fatalf("turned off: %v", got)
	}
	h.settings["look"] = json.RawMessage(`{"enabled": false}`)
	if got := state("look"); got != StateOff {
		t.Fatalf("one that declares, turned off: %v", got)
	}
}

// TestInstalledTakesBundledPlace: a plugin installed under a bundled one's
// name runs instead of it, except in safe mode, which runs the bundled.
func TestInstalledTakesBundledPlace(t *testing.T) {
	r, _, dirs := newRegistry(t)
	r.Dirs.Bundled = fstest.MapFS{
		"gopls/plugin.json": {Data: []byte(`{"name": "gopls", "description": "bundled"}`)},
		"todos/plugin.json": {Data: []byte(`{"name": "todos", "description": "bundled"}`)},
	}
	writePlugin(t, dirs.Plugins, "gopls", map[string]string{
		"plugin.json": `{"name": "gopls", "description": "mine"}`,
	})
	r.Load()
	if p := r.Plugin("gopls"); p == nil || p.Bundled || p.Description != "mine" {
		t.Fatalf("the installed gopls does not take the bundled one's place: %+v", p)
	}
	if p := r.Plugin("todos"); p == nil || !p.Bundled {
		t.Fatalf("a bundled plugin alone is lost: %+v", p)
	}
	if n := len(r.Plugins()); n != 2 {
		t.Fatalf("%d plugins, want one to a name", n)
	}
	r.SetSafe(true)
	r.Load()
	if p := r.Plugin("gopls"); p == nil || !p.Bundled {
		t.Fatalf("safe mode does not run the bundled gopls: %+v", p)
	}
}

func TestStoppedHookGenerations(t *testing.T) {
	r, h, dirs := newRegistry(t)
	writePlugin(t, dirs.Plugins, "worker", map[string]string{
		"plugin.json": `{"name": "worker", "main": "main.js", "contributes": {"commands": [{"id": "worker.ping", "title": "Ping"}]}}`,
		"main.js":     `import { commands } from "mayoi"; commands.register("worker.ping", () => 1);`,
	})
	r.Load()
	p := r.Plugin("worker")

	// Disable via Toggled
	if _, err := r.Run("worker.ping", nil); err != nil {
		t.Fatal(err)
	}
	gen1 := p.Generation()
	h.settings["worker"] = json.RawMessage(`{"enabled": false}`)
	r.Toggled("worker")
	if got := h.stoppedCalls(); len(got) != 1 || got[0] != (stoppedCall{name: "worker", gen: gen1}) {
		t.Fatalf("after disable: stopped = %+v, want [{worker %d}]", got, gen1)
	}
	if p.Generation() <= gen1 {
		t.Fatalf("generation did not increment after disable: %d <= %d", p.Generation(), gen1)
	}

	// Reload
	delete(h.settings, "worker")
	if _, err := r.Run("worker.ping", nil); err != nil {
		t.Fatal(err)
	}
	gen2 := p.Generation()
	if gen2 <= gen1 {
		t.Fatalf("gen2 %d <= gen1 %d", gen2, gen1)
	}
	r.Reload("worker")
	if got := h.stoppedCalls(); len(got) != 2 || got[1] != (stoppedCall{name: "worker", gen: gen2}) {
		t.Fatalf("after reload: stopped = %+v, want index 1 = {worker %d}", got, gen2)
	}

	// Close
	p = r.Plugin("worker")
	if _, err := r.Run("worker.ping", nil); err != nil {
		t.Fatal(err)
	}
	gen3 := p.Generation()
	r.Close()
	if got := h.stoppedCalls(); len(got) != 3 || got[2] != (stoppedCall{name: "worker", gen: gen3}) {
		t.Fatalf("after close: stopped = %+v, want index 2 = {worker %d}", got, gen3)
	}
}

func TestStoppedHookOnFailedActivate(t *testing.T) {
	r, h, dirs := newRegistry(t)
	writePlugin(t, dirs.Plugins, "fail-init", map[string]string{
		"plugin.json": `{"name": "fail-init", "main": "main.js", "contributes": {"commands": [{"id": "fail-init.ping", "title": "Ping"}]}}`,
		"main.js":     `export function activate() { throw new Error("boom"); }`,
	})
	r.Load()
	if _, err := r.Run("fail-init.ping", nil); err == nil {
		t.Fatal("expected activate error")
	}
	got := h.stoppedCalls()
	if len(got) != 1 || got[0].name != "fail-init" || got[0].gen == 0 {
		t.Fatalf("after failed activate: stopped = %+v, want one call for fail-init with gen > 0", got)
	}
}

func TestNotifyOrderingAndStaleGeneration(t *testing.T) {
	r, h, dirs := newRegistry(t)
	var spawnArgs json.RawMessage
	h.onCall = func(p *Plugin, gen uint64, method string, args json.RawMessage) (any, error, bool) {
		if method == "process.spawn" {
			spawnArgs = slices.Clone(args)
			return map[string]any{"id": "proc-1"}, nil, true
		}
		return nil, nil, false
	}
	writePlugin(t, dirs.Plugins, "proc", map[string]string{
		"plugin.json": `{"name": "proc", "main": "main.js", "contributes": {"commands": [
			{"id": "proc.start", "title": "Start"},
			{"id": "proc.get", "title": "Get"}
		]}}`,
		"main.js": `import { commands, process } from "mayoi";
const out = [];
const errOut = [];
const dropped = [];
const exits = [];
commands.register("proc.start", async () => {
  const cp = await process.spawn("python3", ["-u"], {
    cwd: "/tmp",
    env: { FOO: "bar" },
    unsetEnv: ["BAZ"],
    mode: "lines",
    scriptAsset: "bridge.py",
  });
  cp.onStdout((s) => out.push(s));
  const sub = cp.onStdout((s) => dropped.push(s));
  sub.dispose();
  cp.onStderr((s) => errOut.push(s));
  cp.onExit((ev) => exits.push(ev));
  return cp.id;
});
commands.register("proc.get", () => ({ out, errOut, dropped, exits }));`,
	})
	r.Load()
	idRaw, err := r.Run("proc.start", nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(idRaw) != `"proc-1"` {
		t.Fatalf("spawn id = %s", idRaw)
	}
	var gotSpawn struct {
		Command     string
		Args        []string
		Cwd         string
		Env         map[string]string
		UnsetEnv    []string
		Mode        string
		ScriptAsset string
	}
	if err := json.Unmarshal(spawnArgs, &gotSpawn); err != nil {
		t.Fatal(err)
	}
	if gotSpawn.Command != "python3" || gotSpawn.Cwd != "/tmp" || gotSpawn.Env["FOO"] != "bar" ||
		!slices.Equal(gotSpawn.UnsetEnv, []string{"BAZ"}) || gotSpawn.Mode != "lines" || gotSpawn.ScriptAsset != "bridge.py" {
		t.Fatalf("spawn args = %+v", gotSpawn)
	}

	p := r.Plugin("proc")
	gen := p.Generation()
	// Stale and future generations must be dropped.
	if p.Notify(gen-1, "process.event", map[string]any{"id": "proc-1", "event": "stdout", "data": "stale"}) {
		t.Fatal("stale generation notify succeeded")
	}
	if p.Notify(gen+10, "process.event", map[string]any{"id": "proc-1", "event": "stdout", "data": "future"}) {
		t.Fatal("future generation notify succeeded")
	}
	// FIFO stdout + stderr + exit + post-exit ignored.
	wantOut := make([]string, 30)
	for i := range wantOut {
		wantOut[i] = string(rune('a'+(i%26))) + "-" + strconv.Itoa(i)
		if !p.Notify(gen, "process.event", map[string]any{"id": "proc-1", "event": "stdout", "data": wantOut[i]}) {
			t.Fatalf("notify %d failed", i)
		}
	}
	p.Notify(gen, "process.event", map[string]any{"id": "proc-1", "event": "stderr", "data": "warn"})
	p.Notify(gen, "process.event", map[string]any{"id": "proc-1", "event": "exit", "code": 0, "signal": "SIGTERM"})
	p.Notify(gen, "process.event", map[string]any{"id": "proc-1", "event": "stdout", "data": "after-exit"})
	p.Notify(gen, "process.event", map[string]any{"id": "proc-1", "event": "exit", "code": 1})

	res, err := r.Run("proc.get", nil)
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Out     []string
		ErrOut  []string
		Dropped []string
		Exits   []struct {
			Code   int
			Signal string
		}
	}
	if err := json.Unmarshal(res, &state); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(state.Out, wantOut) {
		t.Fatalf("out = %v, want %v", state.Out, wantOut)
	}
	if !slices.Equal(state.ErrOut, []string{"warn"}) {
		t.Fatalf("errOut = %v", state.ErrOut)
	}
	if len(state.Dropped) != 0 {
		t.Fatalf("disposed listener received %v", state.Dropped)
	}
	if len(state.Exits) != 1 || state.Exits[0].Code != 0 || state.Exits[0].Signal != "SIGTERM" {
		t.Fatalf("exits = %+v", state.Exits)
	}
}

func TestProcessSpawnBuffersEarlyEvents(t *testing.T) {
	r, h, dirs := newRegistry(t)
	h.onCall = func(p *Plugin, gen uint64, method string, args json.RawMessage) (any, error, bool) {
		if method == "process.spawn" {
			// Emit stdout, stderr, and exit BEFORE process.spawn returns {id}
			// to simulate a fast-exiting command racing JS listener setup.
			p.Notify(gen, "process.event", map[string]any{"id": "proc-early", "event": "stdout", "data": "line-1\n"})
			p.Notify(gen, "process.event", map[string]any{"id": "proc-early", "event": "stderr", "data": "err-1\n"})
			p.Notify(gen, "process.event", map[string]any{"id": "proc-early", "event": "exit", "code": 0})
			return map[string]any{"id": "proc-early"}, nil, true
		}
		return nil, nil, false
	}
	writePlugin(t, dirs.Plugins, "earlyproc", map[string]string{
		"plugin.json": `{"name": "earlyproc", "main": "main.js", "contributes": {"commands": [
			{"id": "earlyproc.run", "title": "Run"}
		]}}`,
		"main.js": `import { commands, process } from "mayoi";
commands.register("earlyproc.run", async () => {
  const events = [];
  const cp = await process.spawn("python3", ["-c", "pass"]);
  return await new Promise((resolve) => {
    cp.onExit((ev) => {
      events.push({ kind: "exit", code: ev.code });
      resolve(events);
    });
    cp.onStderr((s) => events.push({ kind: "stderr", data: s }));
    cp.onStdout((s) => events.push({ kind: "stdout", data: s }));
  });
});`,
	})
	r.Load()
	res, err := r.Run("earlyproc.run", nil)
	if err != nil {
		t.Fatal(err)
	}
	var events []struct {
		Kind string
		Data string
		Code int
	}
	if err := json.Unmarshal(res, &events); err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 ||
		events[0].Kind != "stdout" || events[0].Data != "line-1\n" ||
		events[1].Kind != "stderr" || events[1].Data != "err-1\n" ||
		events[2].Kind != "exit" || events[2].Code != 0 {
		t.Fatalf("events = %+v, want stdout, stderr, exit(0) in order", events)
	}
}
