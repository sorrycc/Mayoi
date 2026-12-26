# Plugins

Plugins add commands, react to the editor, check and format code, draw views and previews, and bring themes, languages,
snippets and language servers. They are folders of JavaScript or TypeScript that Mayoi runs in its own engine,
[moejs](https://github.com/MoeForge/moejs): no Node, no build step, and no webview unless a plugin asks for one.

The API is new and may still change before 1.0. A plugin says which versions of Mayoi it works with in `mayoi`.

## Using plugins

### Installing

```sh
mayoi plugin install me/word-stats                         # owner/repo of GitHub
mayoi plugin install https://git.example.com/me/tool.git@v1.2.0
mayoi plugin install word-stats                            # a name of the index
mayoi plugin list
mayoi plugin update                                        # all, or name...
mayoi plugin remove word-stats
```

Or choose **Plugins → Manage Plugins…**, or the **Plugins** page of the settings window: install from a Git URL or
the index, update, remove, turn each plugin on and off, and change its settings.

The `mayoi plugin` command works on the plugins folder, so it works with Mayoi closed; a Mayoi that runs loads what
changed at once.

Plugins are trusted as settings are: installing one means trusting its code, which runs with your rights. Install
plugins you know.

### Where they are

| Folder                              | What                                                        |
| ----------------------------------- | ----------------------------------------------------------- |
| `~/.mayoi/plugins/<name>/`          | Installed plugins, a folder each                            |
| `~/.mayoi/plugins/plugins.json`     | Where each plugin installed from Git came from, and its commit |
| `~/.mayoi/scripts/`                 | User scripts                                                |
| `~/.mayoi/storage/<name>/`          | What plugins store                                          |

On Windows, `~` is `%USERPROFILE%`. With `MAYOI_DATA_DIR` set, these folders are in that folder instead.

Mayoi comes with plugins of its own: **Word Count** (the words and reading time of a Markdown or text file, in the
status bar), **TODOs** (the folder's TODO, FIXME and HACK comments, in the sidebar), and the language servers of
**Go** (`gopls`), **TypeScript** (`typescript-language-server`, for JavaScript too), **Python** (`basedpyright`),
**Rust** (`rust-analyzer`) and **C/C++** (`clangd`). They start off; turn them on on the **Plugins** page of the
settings window, or with `"enabled": true` in their settings. A file of a language whose server is off offers
**Turn On**, once, when its program is installed, and says how to install it when it is not. Each server's `path`
setting names its program, by name or path, when it is not on the path.

TypeScript's server needs a TypeScript 5 or 6 in the folder's `node_modules`, or its `tsserverPath` setting naming a
`tsserver.js`. TypeScript 7 has no `tsserver.js` but a server of its own: set `path` to `tsc` or `tsrs`, which then run with
`--lsp --stdio` while `args` is left as it is. Mayoi says which applies when the server finds no TypeScript.
Python's server is basedpyright. Set `path` to `ty` to run `ty server` while `args` is left as it is.

A plugin you install under the name of one Mayoi comes with takes its place; removing it brings Mayoi's back.
`mayoi --disable-plugins` runs Mayoi's own.

### Settings sync

Signed in, the plugins installed from Git follow you to your other machines: Mayoi installs them there at the same
commits, and a plugin removed on one machine is removed on the others. A plugin copied in by hand, or linked with
`mayoi plugin dev`, stays on its machine.

A plugin runs as you do, so whoever can write your synced settings could run code on each of your machines. Mayoi asks
before it installs a plugin that sync brings, listing each name and URL. **Cancel** leaves it uninstalled on that
machine and is not asked again until the plugin changes; an update from the URL a plugin came from installs without
asking. Sync installs only from `https://`, `ssh://` and `git@` URLs. To keep plugins off sync altogether, add
`"pluginSources"` and `"plugins"` to `syncIgnored`.

### When something goes wrong

- **Plugins → Show Plugin Log** opens a tab of what plugins logged and the errors they hit, the newest at the bottom.
  Filter it by plugin, by level and by text; it follows new lines while scrolled to the end. **Copy** copies the lines
  shown, and **Clear** empties it. It keeps the last 10,000 lines.
- **Plugins → Show Running Plugins** opens a table of the plugins: state, version, the time their JavaScript ran, the
  memory they keep, when they started, how often they crashed, and their last error. Click a column's head to sort by
  it. It refreshes every second while it shows. Each row can restart its plugin, turn it off, open its details, or
  show its log.
- A command's JavaScript that runs for 10 seconds without a break is stopped, and so is a plugin that keeps more than
  256 MiB. A plugin that stops 3 times in a row is off until **Plugins → Reload Plugins**.
- `mayoi --disable-plugins` starts Mayoi with only the plugins it comes with.

### Settings of plugins

```jsonc
{
  "plugins": {
    "word-count": { "enabled": true, "wordsPerMinute": 200 },
    "prettier": { "enabled": false }
  },
  "formatOnSave": { "typescript": true },
  "formatters": { "typescript": "prettier" }
}
```

See [SETTINGS.md](SETTINGS.md#plugins).

## Writing a plugin

```sh
mayoi plugin new word-stats   # writes ./word-stats
cd word-stats
mayoi plugin dev              # loads it, and again on each save
```

`mayoi plugin new` writes `plugin.json`, `main.ts`, `mayoi.d.ts` (the types of the API, for your editor) and an
`AGENTS.md` that tells a coding agent how plugins work: with no build step and a reload on each save, an agent can
write a plugin and see it work at once.

### A plugin's folder

```
word-stats/
  plugin.json
  main.ts
  mayoi.d.ts
```

### plugin.json

```jsonc
{
  "name": "word-stats",              // lowercase letters, digits and hyphens; the prefix of its ids
  "displayName": "Word Stats",
  "version": "0.1.0",
  "description": "Words of the selection",
  "author": "Ann",                   // optional, shown on the Plugins page
  "mayoi": ">=0.19.0",               // the versions of Mayoi it works with
  "main": "main.ts",                 // .ts, .js or .mjs
  "activation": ["onCommand:word-stats.count"],
  "enabled": true,                   // optional: false starts it off, until its settings turn it on
  "contributes": {
    "commands": [{ "id": "word-stats.count", "title": "Count Words", "title:zh-Hans": "统计字数" }],
    "keybindings": [{ "key": "ctrl+alt+w", "mac": "cmd+alt+w", "command": "word-stats.count" }],
    "menus": { "plugins": [{ "command": "word-stats.count" }] },
    "settings": { "wordsPerMinute": { "type": "number", "default": 230, "description": "Reading speed" } }
  }
}
```

Every id starts with the plugin's name and a dot. A title takes other languages as `title:<tag>`, for
**View → Language**. Mayoi's own prefixes, as `file`, `edit`, `view` and `git`, are reserved.

#### Activation

A plugin starts when something it names happens, and costs nothing before:

| Event                       | When                                                    |
| --------------------------- | ------------------------------------------------------- |
| `onCommand:<id>`            | One of its commands runs. Any command starts its plugin. |
| `onLanguage:<language>`     | A document of a language opens or comes to the front     |
| `workspaceContains:<glob>`  | The folder has a file the glob matches, as `go.mod`     |
| `onView:<id>`               | One of its views shows                                  |
| `onPreview:<id>`            | One of its previews shows                               |
| `onStartup`                 | Mayoi starts                                            |
| `*`                         | Anything above                                          |

Languages are the highlighter's names in lower case: `go`, `typescript`, `markdown`, `python`, `plaintext`, and the
languages plugins declare.

#### Contributions

| Key               | What it adds                                                                                   |
| ----------------- | ---------------------------------------------------------------------------------------------- |
| `commands`        | Commands in the command palette, the shortcuts editor and `mayoi run`. `arg` names what `mayoi run id=arg` gives. |
| `keybindings`     | Shortcuts in keybindings.json's format. A plugin only gets keys that are free; see below.      |
| `menus`           | `plugins` (the Plugins menu), `editor/context`, `explorer/context` and `tab/context`, whose commands get the path |
| `settings`        | Settings under `plugins.<name>` in settings.json, edited on the Plugins page: `type` is `boolean`, `number`, `string` or `array` (of strings, typed as words apart), with `enum` for a choice |
| `statusItems`     | Items of the status bar, `align` `left` or `right`, which the plugin fills                     |
| `views`           | Views in the sidebar, beside Explorer, Search and Source Control, which the plugin renders     |
| `previews`        | Previews beside the source of the files a `pattern` matches, `output` `svg`, `markdown` or `view` |
| `formatters`      | Formatters of `languages`, for **Format Document** and `formatOnSave`                          |
| `webviews`        | Panels of HTML from the plugin's folder, in the sidebar                                        |
| `themes`          | Themes, in Mayoi's format or VS Code's                                                         |
| `iconThemes`      | File icon themes, in VS Code's format                                                          |
| `languages`       | File `extensions` and `filenames`, the Chroma `lexer` that highlights them, and `lineComment`  |
| `snippets`        | Snippets in VS Code's format, for a `language` or `*`                                          |
| `terminalLinks`   | A `pattern` of links clicked in a terminal (URLs and paths), which runs `command` with the match and `context.cwd` |
| `languageServers` | Language servers: a `command`, its `args` and `initializationOptions`, for `languages`         |
| `agents`          | Coding agents whose sessions the **Sessions** view lists and resumes; see below                 |

#### Keyboard shortcuts

A plugin's shortcut takes a key only while no command of Mayoi's has it by default and keybindings.json does not bind
it, so installing a plugin never changes what a key you know does. A shortcut that is taken shows on the Plugins page
of the settings window, where **Use Plugin's Shortcut** writes it to keybindings.json. keybindings.json can bind any
plugin command to any key, as a Mayoi command.

### main.ts

```ts
import { commands, editor, settings, window } from "mayoi";

commands.register("word-stats.count", async () => {
  const ed = await editor.active();
  if (!ed) return;
  const s = ed.selection;
  const text = await ed.document.text({ start: s.anchor, end: s.active });
  const words = text.split(/\s+/).filter(Boolean).length;
  await window.notify(`${words} words, ${Math.ceil(words / settings.get<number>("wordsPerMinute"))} min`);
});
```

A plugin may also export `activate()`, which runs as it starts, after its top level.

What a plugin's code has:

- The `mayoi` module, below. Its types are in `mayoi.d.ts`.
- `console`, whose lines go to the plugin's log.
- `fetch`, `Request`, `Response`, `Headers`, `URL`, `URLSearchParams`, the Streams, `AbortController`, `setTimeout`,
  `setInterval` and `queueMicrotask`.
- Imports of its own files by relative path, with or without their extension.

What it does not have: `require`, `node:` modules, npm packages at run time, `eval` and `new Function`. To use a
package, `npm install` it in the plugin's folder and run `mayoi plugin pack`, which copies the files of the ES module
build it imports into `vendor/` and points the imports at them. A package that is only CommonJS cannot run.

A file larger than 1 MiB is not loaded.

### The mayoi module

Positions are a `line` and a `character` in UTF-16 code units, both from 0, as JavaScript strings and LSP count them.
Every call that reaches the editor returns a promise.

| Namespace                | Calls                                                                                     |
| ------------------------ | ----------------------------------------------------------------------------------------- |
| `commands`               | `register(id, fn, {title})`, `run(id, arg)` (Mayoi's commands too), `list()`              |
| `editor`                 | `active()`, `visible()`; an editor's `document`, `selections`, `edit(edits, {version})`, `insert(text)`, `setSelections`, `reveal(line)` |
| a document               | `path`, `name`, `language`, `version`, `isDirty`, `lineCount`, `text(range?)`, `lineAt(line)`, `save()` |
| `workspace`              | `root()`, `isRemote()`, `open(path, {line})`, `readFile`, `writeFile`, `stat`, `findFiles(glob)`, `documents()` |
| `window`                 | `notify(message, {action})`, `fail`, `pick(items)`, `prompt({title, value})`, `progress(title, fn)`, `openText(text)` |
| `settings`               | `get(key)` of the plugin's settings, `all()`, `mayoi(key)` of Mayoi's own, `onChange(fn)` |
| `storage`                | `get(key)`, `set(key, value)` and `keys()`, global or with `{folder: true}` of the folder |
| `events`                 | `on(name, fn)`; see below                                                                 |
| `process`                | `run(command, args, {cwd, input, timeout})`, on the folder's machine                      |
| `languages`              | `setDiagnostics(path, items)`, `clearDiagnostics(path?)`, `registerFormatter(id, fn)`, `registerHover(language, fn)` |
| `statusItem(id)`         | `set({text, tooltip, icon, command, onClick})`, `hide()`                                  |
| `views`                  | `render(id, tree)`, `onShow(id, fn)`, `reveal(id)`                                        |
| `previews`               | `register(id, fn)`, `refresh(id)`                                                         |
| `webview`                | `open(id)`, then the panel's `post(message)`, `onMessage(fn)`, `close()`                  |
| `agents`                 | `register(id, fn)`, the function that lists the sessions of an agent                      |
| `ai`                     | `complete(prompt, {system})`, with Mon's AI gateway while you are signed in               |
| `log`                    | `info`, `warn`, `error`, `debug`                                                          |

An edit names the version of the document it was worked out from. When the document changed since, as when you typed
meanwhile, `edit` returns `false` and changes nothing. An edit that applies is one step of undo.

#### Events

| Event               | When                                              |
| ------------------- | ------------------------------------------------- |
| `editor.open`       | A document opens                                  |
| `editor.change`     | A document changed, once its edits rest for 0.3 s |
| `editor.focus`      | A document comes to the front                     |
| `editor.didSave`    | A document was saved, by hand or by auto save     |
| `editor.close`      | A document closed                                 |
| `workspace.changed` | The window's folder changed                       |
| `settings.changed`  | The settings changed                              |
| `theme.changed`     | The theme or the appearance changed               |

A document event has the document's `path`, `language`, `version`, and the `document` itself.

### Document identity and command context

Every document has a `ref`, `{windowId, documentId}`, valid while that document remains open.
Paths and names are display information: several untitled documents have the empty path.
Document and editor methods keep targeting their source window even after you switch windows.
`document.snapshot()` reads its current `text`, `version`, `ref`, `path`, `name` and `language`
together. `workspace.document(ref)` returns its current document, or `null` once it or its window closed.
Reopening the same path, or moving its tab to another project, gives a new reference.

`await document.setLanguage("json", {version: snapshot.version})` changes the document's
language and highlighting without editing its text, undo history or saved state. It resolves
`false` for a closed document, a stale text version, or an expired plugin runtime. The version
defaults to that of the `Document` object. A closed explicit window rejects. The language can
be one declared by the calling plugin or a Chroma name/alias; unknown names use plain text.
An `editor.metadata` event reports the new language. Saving under a new path selects its
language from the new filename.

`editor.active`, `editor.visible`, `workspace.documents` and `window.pick` accept an optional
`{windowId}` to keep an operation in its source window. Without it they use the front window.
Closed explicit windows fail rather than redirecting calls to another window.
`editor.close` includes `ref`; `editor.metadata` reports changes to a document's path, name or language.

Commands may receive a second argument, their invocation context:

```ts
commands.register("example.inspect", async (arg, context) => {
  if (!context?.document) return;
  const doc = await workspace.document(context.document);
  if (!doc) return;
  const snapshot = await doc.snapshot();
  console.log(snapshot.name, snapshot.version);
});
```

The context includes `source`, `windowId` and, when known, `document`, `version` and `position`.
Sources are `command`, `editor/context`, `tab/context`, `explorer/context`, `api` and `cli`.
A tab action gets the tab right-clicked, which need not be the active tab. Existing string arguments,
including paths from context menus and values from `mayoi run`, remain the first argument.

A `terminalLinks` command also gets `cwd`: the folder of the clicked terminal's shell, or the folder
it started in when the shell reports none, as Mayoi uses to open a printed path. The match stays the
first argument, so a relative path resolves against `cwd`:

```ts
commands.register("example.openReport", async (match, context) => {
  const cwd = context?.cwd;
  if (!cwd || /^\/(ssh|wsl):/.test(cwd)) return;
  const file = match.startsWith("/") ? match : `${cwd}/${match}`;
  // Hand file to a browser, or workspace.open(file).
});
```

In a terminal of an SSH host or WSL folder, `cwd` is Mayoi's path there, `/ssh:host/path` or
`/wsl:distro/path`, never a path of this machine.

### Files and programs on SSH hosts

Plugins run on this machine. `workspace` and `process` reach the folder's machine, so `readFile("go.mod")` reads it on
the host and `process.run("gofmt", ["-l", "."])` runs there, in the folder, with nothing installed on the host for
the plugin. Each call takes a round trip there.

### Long-lived processes

Use `process.spawn` when a command needs streaming output, ongoing stdin, or cancellation:

```ts
import { process } from "mayoi";

const proc = await process.spawn("go", ["test", "./..."], {
  mode: "lines",
  env: { CGO_ENABLED: "0" },
  unsetEnv: ["DEBUG"],
});

proc.onStdout((line) => console.log(line));
proc.onStderr((line) => console.warn(line));
proc.onExit(({ code, signal, error }) => console.log("exited", code, signal, error));

await proc.write("input\n");
await proc.closeStdin();
await proc.interrupt(); // returns false on Windows and remote hosts
await proc.kill();
```

`process.spawn` runs on the folder's machine through the same transport as `process.run`: local, Windows with hidden
console windows, SSH, or WSL. The default `"lines"` mode delivers newline-delimited lines with no 64 KiB line limit.
The `"chunks"` mode forwards raw read chunks as they arrive, which may split multi-byte UTF-8 sequences across chunks.
Mayoi buffers early stdout, stderr, and exit events until listeners attach so fast commands do not drop output.

Set `scriptAsset` to a relative path inside the plugin folder or bundled files. Mayoi copies that file to a temporary
path, appends that path as the last argument, and removes the file when the process exits or stops. Mayoi tracks each
process by plugin name and runtime generation, and kills it when the plugin stops, reloads, turns off, or crashes.

### Diagnostics

```ts
import { events, languages, process } from "mayoi";

events.on("editor.didSave", async (e) => {
  if (e.language !== "go") return;
  const { stdout } = await process.run("go", ["vet", "./..."]);
  // ... parse it, then:
  languages.setDiagnostics(e.path, [
    { range: { start: { line: 4, character: 1 }, end: { line: 4, character: 9 } }, severity: "warning", message: "…" },
  ]);
});
```

Diagnostics are underlined in the editor, as their severity: error, warning, info or hint. The status bar counts the
errors and warnings, a click shows them all in **Show Problems**, and the message of the one on the caret's line shows
beside it.

### Formatters

```jsonc
"formatters": [{ "id": "prettier.format", "languages": ["typescript", "javascript", "css"] }]
```

```ts
languages.registerFormatter("prettier.format", async (doc, { tabSize, insertSpaces }) => {
  const { stdout, code } = await process.run("npx", ["prettier", "--stdin-filepath", doc.path], { input: await doc.text() });
  return code === 0 ? stdout : null; // the whole new text, or edits, or null
});
```

Return a string to replace the document, including `""` to clear it, or an array of edits.
Return `null` or `undefined` to leave the document unchanged.

**Selection → Format Document** (⇧⌥F) formats with it. With `formatOnSave` on for the language, saving by hand formats
first, for up to 1.5 seconds; past that, the file saves as it is. Auto save does not format.

### Views

A view is a tree of nodes that Mayoi draws in its theme, the zoom and the language, with no webview:

```ts
views.onShow("todo.list", () =>
  views.render("todo.list", {
    type: "list",
    items: todos.map((t) => ({
      key: t.id, label: t.title, description: t.file, icon: "check",
      onClick: () => workspace.open(t.file, { line: t.line }),
      actions: [{ icon: "trash", tooltip: "Remove", onClick: () => remove(t.id) }],
    })),
  })
);
```

Nodes: `stack` and `row` with `children`, `text`, `markdown`, `code`, `svg`, `list`, `tree` (items with `children`,
`open` at first), `input` (`onChange`, `onSubmit`), `select`, `checkbox`, `button`, `progress` (a `value` from 0 to 1,
or a spinner without one), `divider` and `empty` (its `text` under an `icon`). A function in the tree, as `onClick`, is
called back in the plugin.
Icons are Mayoi's: `check`, `x`, `plus`, `file`, `folder`, `search`, `star`, `info`, `warning`, `error`, `trash`,
`refresh`, `settings`, `terminal`, `branch`, `commit`, `tag`, `clock`, `lightbulb`, `sparkles`, `comment`, `copy`,
`external`, `pencil`, `list`, `function`, `hash`, `lock`, `server`, `cloud`, `send`, `keyboard`, `box`, `braces`,
`download` and `image`.

### Previews

```jsonc
"previews": [{ "id": "d2.preview", "pattern": "*.d2", "output": "svg" }]
```

```ts
previews.register("d2.preview", async (text, { path }) => {
  const { stdout } = await process.run("d2", ["-", "-"], { input: text });
  return stdout; // SVG
});
```

**View → Toggle Preview** (⇧⌘V) and **Open Preview to the Side** show it, rendered again a moment after each edit.
Output `markdown` returns Markdown text, and `view` a tree of nodes.

### Webviews

For what nodes cannot draw, a webview shows an HTML file of the plugin's folder in the sidebar:

```jsonc
"webviews": [{ "id": "chart.panel", "title": "Chart", "path": "panel.html" }]
```

```ts
const panel = await webview.open("chart.panel");
panel.onMessage((m) => log.info("from the page", m));
panel.post({ points: [1, 2, 3] });
```

The page has `mayoi.post(message)` and `mayoi.onMessage(fn)`. On Linux, webviews need WebKitGTK.

### Themes

```jsonc
"themes": [{ "id": "night.dark", "label": "Night", "path": "night.json" }]
```

A theme file is Mayoi's format, the colors of one of Mayoi's palettes changed:

```json
{
  "base": "dark",
  "colors": { "editor": "#1e1f29", "chrome": "#191a21", "accent": "#bd93f9", "selection": "#44475a80" },
  "syntax": { "keyword": "#ff79c6", "string": "#f1fa8c", "comment": "#6272a4" },
  "ansi": ["#21222c", "#ff5555", "#50fa7b", "#f1fa8c", "#bd93f9", "#ff79c6", "#8be9fd", "#f8f8f2"]
}
```

or a VS Code color theme as it is, whose `colors` and `tokenColors` Mayoi maps to its own. `base` is `dark`, `light`
or a theme's id, as `claude`. The theme shows in **View → Theme → Color Theme…**, the settings window, and the command
palette.

A theme is always dark when its entry has `"dark": true` or its file says so (`"dark": true`, a VS Code `"type"` other
than `light` or `hcLight`, or `"base": "dark"`); then **Appearance** is greyed out. A file that says neither follows the appearance.

To ship one theme with a light and a dark palette, as Mayoi's own themes are, give its entry `darkPath` too:

```jsonc
"themes": [{ "id": "solarized.theme", "label": "Solarized", "path": "light.json", "darkPath": "dark.json" }]
```

`path` is then the light palette and `darkPath` the dark one, and **Light**, **Dark** and **Follow System** choose
between them while the theme stays chosen; the editor and the terminals change with the system's appearance. Which
file is read decides darkness, whatever the file's `dark`, `type` or `base` says; a `base` that is a theme's id takes
that theme's palette of the same appearance. Such an entry can't also have `"dark": true`. When one of the files is
missing or does not parse, that appearance falls back to Mayoi's own palette. Both paths are inside the plugin's
folder.

### File icon themes

```jsonc
"iconThemes": [{ "id": "material-icon-theme.default", "label": "Material Icon Theme", "path": "dist/material-icons.json" }]
```

The file is a file icon theme of VS Code as it is, so the file and the icons of a VS Code icon theme, in a plugin's
folder with this entry, work in Mayoi: `iconDefinitions`, each an SVG file by its `iconPath` from the file's folder;
`file`, `folder` and `folderExpanded`, the icons of the rest; `fileNames`, `fileExtensions`, `languageIds`,
`folderNames` and `folderNamesExpanded`; and `light`, which changes any of them in light windows.

A file takes the icon of its name, then of its extensions, `spec.ts` before `ts` for `a.spec.ts`, then of its language,
by VS Code's ids of languages. A name may have the end of its path, as `docs/readme.md`, and names are matched in any
case. An open folder the theme has no open icon of keeps its closed one. Icons that are a font's glyphs or PNGs, and
`rootFolderNames` and `highContrast`, are left out: such files and folders take Mayoi's icons, as do those whose SVG
does not parse, which the plugin's log tells.

**View → Theme → File Icon Theme**, the settings window and the command palette choose the theme, which `iconTheme`
keeps, and `iconThemeAssociations` gives files and folders other icons of it; see
[SETTINGS.md](SETTINGS.md#the-rest).

### Languages and snippets

```jsonc
"languages": [{ "id": "d2", "extensions": [".d2"], "lexer": "yaml", "lineComment": "#" }],
"snippets": [{ "language": "d2", "path": "snippets.json" }]
```

`lexer` is a [Chroma](https://github.com/alecthomas/chroma) lexer's name.
A language may instead provide `lexerFile`, a Chroma XML grammar inside the plugin:

```json
{"id":"example","extensions":[".example"],"lexerFile":"syntax/example.xml"}
```

Mayoi compiles and caches the grammar when loading the plugin. XML and regex errors appear
on the Plugins page and keep that plugin from loading. Grammar changes use the normal plugin
reload mechanism; open source and output tabs update their highlighting. Disabling the plugin
removes its grammar from those tabs. The XML's `using` emitters can reuse built-in lexers,
such as JSON; its names and aliases do not replace globally registered lexers.
`window.openText(text, {language:"example"})` and `document.setLanguage("example")` resolve
the calling plugin's language declaration before looking up built-in languages. Old manifests
that only specify `lexer` retain their behavior.

**Selection → Insert Snippet…** inserts a plugin snippet at the primary selection. Numbered tab stops and
placeholders use VS Code's syntax, for example `Call(${3:name}, $3, ${9:value})$0`. Tab visits positive numbers
in ascending order, Shift+Tab goes back, and repeated numbers share their initial value and subsequent edits.
`$0` ends the session at the final position; without it, the final position is the end of the expanded text.
Language server snippets use the same session, including completions that add imports in one undo step.

An open completion list takes Tab and Esc first. Otherwise Esc ends the session, preserving the text; moving
outside the current number's ranges, switching documents, adding cursors, undo/redo, or an edit that cannot be
tracked within a placeholder ends it too. Ordinary indentation then resumes. Input methods update mirrors only
when composition ends; Vim uses the session in Insert mode.

Variables include `TM_FILENAME` and `CURRENT_YEAR`. Choices expand their first option without a picker. Nested
placeholders retain text expansion but do not start a session; transforms are unsupported. This is a subset
of VS Code's snippet syntax.

### Language servers

```jsonc
"languageServers": [{ "id": "gopls.server", "languages": ["go"], "command": "gopls" }]
```

A plugin of a few lines brings a language: Mayoi starts the server as a document of its languages opens, on the
folder's machine, so it runs on the SSH host of a remote folder. Mayoi shows the server's diagnostics, and asks it for
**Go → Go to Definition** (F12, or ⌘-click a name, Ctrl-click on Windows and Linux), **Go → Show Hover**,
**Selection → Complete Word** (⌃Space in the editor), and **Format Document** when no plugin formats the language.
A definition in several places offers them in a list. **Go → Back** (⌃-, Alt+← on Windows and Linux) and
**Go → Forward** (⌃⇧-, Alt+→), or the mouse's back and forward buttons, go between the places jumps left.

A server that stops, or cannot start, is started again a few times as documents of its languages open. One that cannot
start says why (its program is not installed, it quit, or it did not answer) and offers **Restart**. On an SSH host, a
server that ends with status 127 is looked for there, in the folder and with the server's environment, before Mayoi
says it is not installed: a program that is there quit by itself, and when the host cannot tell within 10 seconds, Mayoi
says it could not check. How to install the program is said only when it is missing and the server's `install`, or the
index, names that command. **Plugins → Show
Language Servers** lists the servers of the folder, how each is and where it runs, and restarts the one chosen, after
the old one is gone; the documents open are told of again.

`command` and `args` take `${settings.key}`, the plugin's setting or its default; an argument that is all of a setting
of `type` `array` is its strings, as many arguments. A string of `initializationOptions` that is all of
`${settings.key}` is the setting's value, left out with its key when the setting is empty. A person can lay their own
`initializationOptions` over these by the server's `id`, with `languageServers` in settings.json: see
[SETTINGS.md](SETTINGS.md#language-servers). Keep a server's `id` as it is between versions. A server that answers
`initialize` with an error says it. `programArgs` are the arguments of a program by name, as
`{"tsc": ["--lsp", "--stdio"]}`, in place of `args` when the command starts that program and no setting that `args` takes
is set. `install` is the command that installs the program, said when it is missing:

```jsonc
"settings": { "path": { "type": "string", "default": "gopls" } },
"languageServers": [{ "id": "gopls.server", "languages": ["go"], "command": "${settings.path}",
  "install": "go install golang.org/x/tools/gopls@latest" }]
```

Servers are told a document's language by the protocol's name: `cpp` for C++, `javascriptreact` and
`typescriptreact` for `.jsx` and `.tsx` files.

Mayoi also asks for type definitions, implementations, and references when the server declares support for them.
Set `sourceDefinitionCommand` to offer **Go → Go to Source Definition**. Mayoi sends the advertised command through
`workspace/executeCommand` with arguments `[documentUri, position]` and expects an LSP location list or null.
Mayoi applies path mappings to that command's URI and locations.

For servers that need setup, use `resolve` instead of `command`:

```jsonc
"settings": { "helperPath": { "type": "string", "default": "my-helper" } },
"languageServers": [{
  "id": "example.server", "languages": ["java"],
  "resolve": { "command": "${settings.helperPath}", "args": ["resolve"] }
}]
```

The resolver runs once at server startup, on the workspace's machine. Its stdin
is JSON `{root, settings}`: an absolute host path and the plugin's explicitly
stored settings (without manifest defaults). `${settings.key}` references in the
resolver command and arguments use stored settings with manifest defaults as a
fallback; substitution passes literal arguments and never invokes a shell.
Keep resolution fast and offline; dependency installation belongs in a separate
setup command. Resolution and initialization share a 30-second deadline.

For a plugin that ships its own runtime, `localResolve` takes a `command` and a
`script` relative to the plugin directory. In a local workspace, Mayoi passes
the absolute script path as the first argument, runs it in the workspace, and
uses the same resolver input and output. SSH and other remote workspaces use
the contribution's ordinary `command` or `resolve`.

The resolver must print one JSON object and exit successfully:

```ts
{
  command: string;
  args?: string[];
  env?: Record<string, string>;
  unsetEnv?: string[];
  initializationOptions?: unknown;
  configuration?: Record<string, unknown>;
  workspaceFolders?: { uri: string; name: string }[];
  pathMappings?: { clientURI: string; serverURI: string }[];
  sourceDefinition?: { method: string; capability: string };
}
```

Mayoi starts the returned command directly. `env` overrides inherited variables;
`unsetEnv` removes them on the workspace host. `configuration` answers
`workspace/configuration` requests by dotted section. `workspaceFolders` is used
for initialization and folder requests; the first folder supplies `rootUri`.
Folders and mappings must use absolute `file:` URIs. URI prefix mappings run in
both directions and match whole path components, longest first. Mapping follows
known LSP document, workspace, definition and diagnostic URI fields, including
keys in workspace edits. Source/edit text, hover content, configuration,
`initializationOptions` and unknown extension payloads pass through unchanged.
Plugins prepare server-specific paths inside their own configuration. This lets
a server import canonical paths and the editor keep the workspace's symlink
aliases for definitions and diagnostics. Standard declarations remain valid.

`sourceDefinition` selects a document-position request for **Go to Source
Definition** when the server sets the named `experimental` capability to
`true`. The request and its location results use the same URI mappings as
standard navigation. Otherwise Mayoi uses the declared
`sourceDefinitionCommand` when that command is available.

### Coding agents

The **Sessions** view lists the sessions of Claude Code, Qoder, Codex, Grok and Pi. A plugin adds another agent, whose
sessions show there with its icon and resume in a terminal tab as theirs do:

```jsonc
"agents": [{
  "id": "pi.agent", "name": "Pi",
  "icon": "sparkles",                      // one of the icons of views, or an SVG: "<path d=\"…\"/>" of a 24×24 view
  "tint": ["#e0559b", "#b8326f"],          // optional: one hex color, or one for dark windows and one for light
  "resume": "pi --resume {id}",            // run in the session's folder; {id}, {folder} and {title} are quoted
  "sessions": {                            // optional: a session for each file the glob matches
    "glob": "~/.pi/sessions/**/*.jsonl", "format": "jsonl",
    "id": "sessionId", "title": "title", "folder": "cwd", "updated": "timestamp", "prompt": "message.content"
  }
}]
```

`sessions` reads each file the glob matches (`~` is the home folder, `**` any folders) as `json`, one object, or
`jsonl`, an object a line. Each field is a path of keys by dots, as `meta.cwd` or `messages.0.content`; of a `jsonl`
file each takes the first line that has it, but `title` and `updated` the last. A session's id is the file's name
without its extension unless `id` names one, and its time the file's unless `updated` names one: milliseconds or
seconds since 1970, or ISO 8601 text. A file is read again only once it changes.

An agent without `sessions` lists them with a function, which starts the plugin as the view reads:

```ts
import { agents, workspace } from "mayoi";

agents.register("pi.agent", async () => {
  const index = JSON.parse(await workspace.readFile("/Users/me/.pi/index.json"));
  return index.map((s) => ({ id: s.id, title: s.name, folder: s.cwd, updated: s.mtime, prompt: s.firstPrompt }));
});
```

Mayoi calls it off its main thread each time it reads the sessions, every few seconds while the view shows, and waits
1.5 seconds for it: what comes later shows a moment after, and a function that runs 10 seconds is given up. One that
fails keeps the sessions it gave last, and its error goes to the plugin's log, once until it changes. A plugin turned
off takes its agents and their sessions with it.

### User scripts

A `.ts` or `.js` file in `~/.mayoi/scripts` is a plugin without a manifest: each function it exports is a command,
`script.<file>.<function>`, titled from its name, in the command palette, the shortcuts editor and `mayoi run`. A
function gets what `mayoi run script.text.upperCase=hello` gives, or nothing from the palette.
**Plugins → Open Scripts Folder** makes the folder with an example.

**Plugins → Run Selection as Script** runs the selection, or the whole file, once, as a plugin of its own: its
`console.log` goes to the log, and what its default export returns shows in a toast.

## Sharing a plugin

Push the folder to a Git repository: `mayoi plugin install owner/repo` installs it. To list it in the index, add it to
`index.json` of [mayoi-editor/plugins](https://github.com/mayoi-editor/plugins) by pull request:

```json
{ "name": "word-stats", "description": "Words of the selection", "author": "Ann", "repository": "https://github.com/me/word-stats", "tags": ["text"] }
```

A plugin that brings a language server also lists its `languages`, the program to `detect` and the command that
installs it. As a file of one of those languages opens with no server, Mayoi looks for the program on the folder's
machine: found, it offers to install the plugin, once; not found, it says how to install the program, once, and looks
again as a file of the language opens a minute or more later. A plugin that could not install can be tried again from
the failure, and its server starts for the files open once it is installed.

```json
{ "name": "gopls", "displayName": "Go", "description": "Go with gopls", "repository": "https://github.com/me/mayoi-gopls",
  "languages": ["go"], "detect": "gopls", "install": "go install golang.org/x/tools/gopls@latest" }
```

## Comparing open buffers

`await window.showDiff(left.ref, right.ref, { layout: "auto" })` opens a native
comparison of two different open documents in the same window. Live sources can
be edited directly on either side, sharing text, undo history and saving with
the ordinary source tabs. Buffer comparisons initially show full text. Layout
can also be `"split"` or `"inline"`; omitting it uses the user's Diff setting.
The comparison follows in-memory edits, including unsaved text, without writing
temporary files or requiring a folder or Git repository. Closing the last view
of a source keeps its final snapshot, marks that side closed and makes it
read-only. A new document at the same path does not replace it. Buffer
comparisons are not restored next session. Closed references and cross-window
sources reject the promise.

## Source-line actions and text output

Use `languages.setCodeLenses(doc.ref, items, { version: snapshot.version })`
to replace your plugin's actions above source lines. Each item has a stable
`id`, zero-based `line`, `title`, your own registered `command`, and optional
string `arg`. The promise returns `false` if the version, document, or publishing
runtime has expired. Invalid items reject without replacing the previous batch.
`languages.clearCodeLenses(ref)` removes this plugin's actions in that document.
Actions are shared between views of a document, hidden inside code folds, and
removed on text changes or plugin stop, disable, reload, removal, or crash.
They appear in the source editor; Markdown Live Preview does not display them.
Clicking delivers the original argument and a second `CommandContext` with
`source: "codeLens"`, source document, version and line. Commands can await asynchronous
work while another command cancels it. Recheck the snapshot version before acting
on text captured by a source-line action. Actions do not edit or save source text.

`window.openText(text, { title, language: "json", windowId: doc.ref.windowId })`
opens an untitled output tab in the source window, even after focus moves.
A closed target window rejects; it does not redirect to another window.
Language accepts Chroma names/aliases or `"plaintext"`. Unknown names fall back to
plain text.
Saving the output chooses the language from its new file name. Omitting language
keeps the existing plain-text behavior, and omitting windowId uses the front window.

`window.openText` also accepts `beside: source.ref`, which opens output in the
next unlocked column to that source in its own window, creating a column when
needed. `windowId`, when provided too, must match the source. Closing the source
rejects the output instead of placing it elsewhere.

An optional `key` reuses that plugin's untitled output with the same key in the
window, including after plugin reload. Other plugins cannot replace it. A saved
output becomes an ordinary file; a later call opens a new untitled output.
Unsaved edits in an output reject replacement, so the plugin cannot silently
lose user changes. Omitting `beside` and `key` keeps the existing new-tab behavior.
