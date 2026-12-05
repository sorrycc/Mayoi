package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mayoi/locales"
)

// viewPlugin is a plugin of a view of id whose plugin does onShow as it
// is asked to render it.
func viewPlugin(id, onShow string) map[string]string {
	return map[string]string{
		"plugin.json": `{"name": "` + id + `", "displayName": "` + id + `", "main": "main.ts", "activation": ["onView:` + id + `.list"],
 "contributes": {"views": [{"id": "` + id + `.list", "title": "` + id + `", "icon": "check"}]}}`,
		"main.ts": `import { views } from "mayoi";
views.onShow("` + id + `.list", ` + onShow + `);
`,
	}
}

// forgetView drops what the plugins rendered of the view of id, which
// the tests' processes share.
func forgetView(t *testing.T, id string) {
	clear := func() {
		viewsMu.Lock()
		delete(pluginViews, id)
		delete(viewErrs, id)
		viewsMu.Unlock()
	}
	clear()
	t.Cleanup(clear)
}

// While its plugin starts and renders it, a view is blank for
// readingShows, then shows pulsing shapes of rows, still under Reduce
// Motion; once rendered, nothing is drawn for them again.
func TestPluginViewWaitsInShapes(t *testing.T) {
	hs := newHarness(t, true)
	h := withPlugins(hs, map[string]map[string]string{"later": viewPlugin("later", "() => {}")})
	forgetView(t, "later.list")
	a := hs.a
	a.showPluginView("later.list")
	step(hs.tt)
	if !hs.tt.HasText(locales.PluginViewLoading()) {
		t.Fatalf("the shapes do not say the view loads: %q", hs.tt.Texts())
	}
	hs.tt.Advance(readingShows)
	step(hs.tt)
	if !hs.tt.FramePending() {
		t.Error("the shapes do not pulse once shown")
	}
	hs.tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if !quiet(hs) {
		t.Error("the shapes move under Reduce Motion")
	}
	hs.tt.SetPreferences(ui.Preferences{})
	step(hs.tt)

	h.renderView(h.reg.Plugin("later"), "later.list", json.RawMessage(`{"type": "list", "items": [{"label": "first row"}]}`))
	hs.settle()
	if !hs.tt.HasText("first row") || hs.tt.HasText(locales.PluginViewLoading()) {
		t.Fatalf("the view did not replace its shapes: %q", hs.tt.Texts())
	}
	if !quiet(hs) {
		t.Error("frames are drawn once the view rendered")
	}
}

// A view shown as the window opens, which nothing showed by its switch,
// asks its plugin to render it.
func TestPluginViewRestoredAsksItsPlugin(t *testing.T) {
	hs := newHarness(t, true)
	withPlugins(hs, map[string]map[string]string{"shows": viewPlugin("shows",
		`() => views.render("shows.list", { type: "list", items: [{ label: "rendered row" }] })`)})
	forgetView(t, "shows.list")
	hs.a.window.SidebarView = "plugin:shows.list"
	hs.until("the view", func() bool { return hs.tt.HasText("rendered row") })
}

// A plugin that could not render its view says why under the view, with
// what to do next; asked again, it waits anew for the plugin, which
// throws only the first time.
func TestPluginViewFailureOffersNextStep(t *testing.T) {
	hs := newHarness(t, true)
	withPlugins(hs, map[string]map[string]string{"fails": viewPlugin("fails", `(() => { let n = 0; return () => { if (n++ === 0) throw new Error("no index"); }; })()`)})
	forgetView(t, "fails.list")
	hs.a.showPluginView("fails.list")
	hs.until("the failure", func() bool { return hs.tt.HasText(locales.PluginsIndexRetry()) })
	found := false
	for _, s := range hs.tt.Texts() {
		found = found || s == "Error: no index"
	}
	if !found || !hs.tt.HasText(locales.RunningShowLog()) {
		t.Fatalf("the failure does not say why, or offer the log: %q", hs.tt.Texts())
	}
	if hs.tt.HasText(locales.PluginViewLoading()) {
		t.Error("the failed view still says it loads")
	}
	if err := hs.tt.Click(locales.PluginsIndexRetry()); err != nil {
		t.Fatal(err)
	}
	step(hs.tt)
	if !hs.tt.HasText(locales.PluginViewLoading()) {
		t.Errorf("asked again, the view does not wait: %q", hs.tt.Texts())
	}
	hs.settle()
	if hs.tt.HasText(locales.PluginsIndexRetry()) || !hs.tt.HasText(locales.PluginViewLoading()) {
		t.Errorf("rendering nothing the second time, the view does not wait: %q", hs.tt.Texts())
	}
}

// The view of a plugin turned off offers to turn it on, which asks the
// plugin to render it.
func TestPluginViewOfPluginTurnedOff(t *testing.T) {
	hs := newHarness(t, true)
	h := withPlugins(hs, map[string]map[string]string{"shows": viewPlugin("shows",
		`() => views.render("shows.list", { type: "list", items: [{ label: "rendered row" }] })`)})
	forgetView(t, "shows.list")
	// As the app sets a preference.
	h.setPrefs = func(key string, raw json.RawMessage) {
		hs.a.settings.Prefs.Set(key, raw)
		h.syncPrefs()
	}
	hs.a.settings.Prefs.Plugins = map[string]json.RawMessage{"shows": json.RawMessage(`{"enabled": false}`)}
	h.syncPrefs()
	h.Changed()
	hs.a.window.SidebarView = "plugin:shows.list"
	hs.settle()
	// It names the plugin, as viewPlugin calls it, and says it is off.
	if !hs.tt.HasText(locales.PluginViewOff("shows")) || !hs.tt.HasText(locales.RunningDetails()) {
		t.Fatalf("no state of the plugin turned off: %q", hs.tt.Texts())
	}
	if err := hs.tt.Click(locales.RunningTurnOn()); err != nil {
		t.Fatal(err)
	}
	hs.until("the view", func() bool { return hs.tt.HasText("rendered row") })
}

// A plugin's spinner of its work shows only once the work took
// readingShows, in a box kept meanwhile: what follows it stays put, and
// it keeps counting from when it first showed as the plugin renders it
// again.
func TestPluginViewProgressWaitsInItsBox(t *testing.T) {
	hs := newHarness(t, true)
	h := withPlugins(hs, map[string]map[string]string{"later": viewPlugin("later", "() => {}")})
	forgetView(t, "later.list")
	hs.a.showPluginView("later.list")
	tree := json.RawMessage(`{"type": "row", "children": [{"type": "progress"}, {"type": "text", "text": "Finding…"}]}`)
	h.renderView(h.reg.Plugin("later"), "later.list", tree)
	progressSince := func() int64 {
		viewsMu.Lock()
		defer viewsMu.Unlock()
		return pluginViews["later.list"].tree.Children[0].since.Load()
	}
	step(hs.tt)
	before, _ := hs.tt.Find("Finding…")
	since := progressSince()
	if since == 0 {
		t.Fatal("the progress does not count from when it showed")
	}
	hs.tt.Advance(readingShows + time.Millisecond)
	step(hs.tt)
	after, _ := hs.tt.Find("Finding…")
	if before.X != after.X || before.X == 0 {
		t.Errorf("the text moved from %v to %v as the spinner showed", before.X, after.X)
	}
	h.renderView(h.reg.Plugin("later"), "later.list", tree)
	if got := progressSince(); got != since {
		t.Errorf("rendered again, the progress counts from %d, not %d", got, since)
	}
}
