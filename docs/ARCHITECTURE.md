# Architecture

Mayoi is a single Go package (`main`) with its internal packages, drawn by [MyGo](https://github.com/egoist/mygo).
Chroma highlights code on a background goroutine, libghostty-vt runs the terminal, and fsnotify keeps the file tree and
the quick-open index current. Undo history, editing commands and decorations belong to the app rather than the text
area, so every column showing a file shares its text and history. This page walks through the source by area.

## Windows and commands

**`main.go`, `ipc.go`, `internal/cli`.** These manage the windows. Folders and files reach the app in three ways. The
`mayoi` command is the app's own executable, which on macOS the installed script runs with `MAYOI_CLI` set, and which
on Linux is the command itself: it reads its options (`cli.Parse`), and sends them as JSON over a Unix socket in the
data folder, which the running app listens on, to `serve` on the main thread. The reply is what to print, or what went
wrong, and with `--wait` it comes once the files are closed. With no app running, the command starts it, and sends what
it asked once the app answers; folders and files alone go to the app as it starts, as the Finder's do. The Finder hands
the app folders and files to open, and a second Mayoi started with paths passes them on and exits. Each folder goes to
the window that already has it, or to a new one. A file goes to the window whose folder contains it, and a command to
the project whose folder contains the directory it ran in. `mayoi settings` is the command's own work instead: it
reads and writes the preferences' file, or a folder's own, and a running app reads it again as it does one a person
saves, so that it works while the app isn't running.

**`projects.go`.** A `frame` is a native window, and a `desktop` a project in it, with its own `app`. A window
holds one project, or with project tabs every one, which a rail on its left chooses among. Only the project shown is
built. The others run what is posted to them as the window draws, and as one goes out of sight its editors note where
they were scrolled, as a hidden tab's do, since their text areas are built anew when it shows again. Each project's
elements are keyed by its window's ID, so that its tabs, numbered as another's are, never take another's state.
Turning project tabs on moves the apps into the window in front, and off gives each a window of its own again.

**`app.go`, `commands.go`.** These hold state and commands. Each project has its own `app`, and the windows share the
settings and the menu bar. A menu item runs the command of the window it was chosen in. Menus, accelerators and tests
all run the same commands. The menu bar is built anew when a window comes to the front or the recent folders change, so
that **Open Recent** leaves out the front window's folder.

**`internal/settings`.** The settings are two JSON files that the app writes a moment after each change: the preferences
a person chooses in `settings.json`, and the windows, tabs, recent folders and layout in `state.json` beside it. It
watches the folder too, and when the file changes into something it did not write, it reads the preferences from it
(`Prefs`, which the settings embed) and `main.go` applies them on the main thread, in every window. The windows and the
layout stay as the app has them. Each frame, a window checks the code's font and the terminals' against the settings and
measures them anew when they differ.

**`locales`.** What Mayoi says is in catalogs of ICU messages, `en.json`, `zh-Hans.json` and `ja.json`, from which
`mygo generate` writes `catalog_gen.go`, a typed function per message, in the language the app shows. The views say
their words each frame, so they follow a change of language as they draw. What is made once, the menus and the command
palette's titles, is made again when `App.OnLocaleChanged` tells of it. The `locale` setting, which **View → Language**
writes, goes to `App.SetLocale`. The commands are labelled by `commandsIn`, in a language given, so that the palette
matches their English titles too. The text sent to agents and Git's own messages stay as they are.

**`internal/keymap`, `keymap.go`.** `keybindings.json` is read in VS Code's format, comments and all, and watched as the
settings are. Every place that takes keys itself, the editor, the terminal (`OnKey`), the Explorer, diffs, pictures and
text fields, asks the keymap first with `takeKeys`, as the key comes, so that a chord's next key never types. Where the
keyboard is in none of them, the window registers the keys of the file as its shortcuts. A binding's command runs with
the next frame, by Mayoi's id or VS Code's name, and `runCommands` steps through its commands one frame at a time, until
the edits and Git commands before each are done.

**`view.go`.** This is the layout. The sidebar, the columns and the panel keep stable keys as panes come and go, so
editors never lose their state. Tabs are dragged as values within the window, and the drop targets a column offers only
show during a drag.

**`frames.go`, `uistate.go`, `scroll.go`, `outline.go`, `framearea.go`.** MyGo 1.0 views run once; Mayoi's state changes
every frame. The bridge is a global frame signal that `requestFrame` raises after each input or posted change.
`live(fn)` wraps a part in `ui.Dynamic` on that signal, remaking it each frame; `liveOn(key, fn)` remakes only when the
key changes. Stateful elements — text inputs, areas, terminals, scroll views, lists — are made once outside `live`, and
their content follows Mayoi's state through signals (`bound(&field)`, `follow(getter)`) or per-frame setters
(`frameArea`). `frameStyle(fn)` is a `style.Dynamic` for an element made once whose look follows state. Pointer state
that would loop frames on remade elements is kept by string key (`hovered(el, key)`, `pressed`, `dragging`). Keyed
tweens (`animate`, `animateColor`, `moveTo`) replace per-element animations. `listState` and `outlineState` keep the old
index-based selection and scroll over 1.0's `ui.List` and `ui.Tree`.

## Documents, editors and columns

**`document.go`, `columns.go`.** A document is a file's text, its undo history and its Git marks. An editor is a
document as one tab shows it, with its own selection, scroll position and paint caches. A column holds tabs, each of
which is an editor or a terminal.

**`tiles.go`.** The columns are laid out in a tree of tiles: the root a row, a group of tiles side by side or one above
the other, and a column at each leaf. A group never holds one tile nor one of its own direction, so a split along a
group adds to it and one across a column makes a group of its own, and `a.cols` is the leaves as they read, which
focus, moves and locks go through. A column moved in the tree gets a new text area, so its editors come back as a
tab shown again does. The settings keep `columns` as a row, which an older version reads, and `panes`, the tree, only
when columns are stacked; a tree that does not name each column once restores as a row.

**`columnlock.go`.** A locked column stays when empty and does not take implicit
file opens or new terminal tabs. `fileColumn` selects the current unlocked column
or the last one used, creating a workspace on the left if all columns are locked.
Explicit drops and session restoration name their target column directly. Removing an empty file
column keeps the last unlocked workspace and transfers width only to other
unlocked columns, so locked columns do not expand as files close. Sessions keep
each column's lock and the last file column along with the existing width weights.

A column has at most one preview tab, marked `transient`. The Explorer and search open files with `previewFile`,
which shows a file in the tab that has it, else in the preview tab's place, dropping the document it showed unless
another tab does, else in a new one. Opening a file the usual way, an edit, a double click on the tab and a drag to
another column keep the tab, and only kept tabs go among quick open's recent files. A commit clicked in source control opens with
`previewCommit` in the same place, through `previewIn`, which both share; `showCommit` keeps it.

Typing is credited to the editor that has the keyboard, and the selections of the document's other editors move with
the text. A text area scrolls to its caret when its text changes. So an editor without the keyboard parks the area's
caret in view, keeps its own selection, and stays where it was scrolled.

**`editor.go`, `wrap.go`.** The editor is a `TextAreaBufferBase` inside a container that scrolls sideways.

- **Unwrapped,** every line has the same height. Line numbers are painted into the area's left padding at paint time, so
  they stay in step while scrolling.
- **Wrapped,** the area is as wide as the view and reports where it laid out each line, using MyGo's `TrackLines`.
  Decorations are placed along a line as if it did not wrap, then split onto its visual rows.

Only the lines in view get `TextRanges` colors. Those colors are kept from frame to frame, and merged into as few ranges
as possible.

## Editing and undo

**`history.go`.** Undo and redo belong to the app, not to the text area. The buffer is a persistent tree, so each step
keeps the text from before an edit at little cost. Typing done by the text area is detected when its frame starts, and
joins the previous step until a pause or a caret move.

**`editing.go`, `autoclose.go`.** Editing commands are functions of a document and its selection. Keys reach them
before the text area does, and they run in the next frame, once the selection is known. Brackets close by following up
the edit that typed them, within the same undo step.

**`vim.go`.** In vim mode, the keys of normal and visual mode reach `editorKey` as key presses and are read as a
command there. The mode the command leaves changes at once, so the keys after it are read the right way. The command
itself runs in the next frame, as the other edits do. Typed text goes to the text area's input method rather than to
`HandleInput`, so normal mode makes the area read-only, which also hides its caret, and paints a block for the cursor.
An insert started by a change joins that change's step of undo: `history.group` keeps the step open until Esc.

## Decorations

**`decorations.go`, `selection.go`, `sticky.go`.** These paint what goes around the text: indent guides, bracket pairs,
other occurrences of a word, and the selection with its whitespace.

- Each decoration is computed for the visible lines only, and recomputed only when the text, the caret or the view
  changes.
- Decorations are placed by measuring the text the way the text area lays it out, with tabs at the platform's stops.
- Sticky lines and breadcrumbs are derived from indentation, so they work in any language.

## Image viewer

**`viewer.go`.** An image tab holds a viewer instead of a document. The bitmap is decoded off the main thread and
painted over a checkerboard, at a scale and offset the viewer keeps.

An SVG preview is a viewer shown in place of its editor. It parses the text shortly after each edit and keeps the last
image that parsed. The text area stays built, out of sight, so the editor keeps its place.

## Markdown

**`markdown.go`, `markdownsync.go`.** The Reading view is a viewer in place of its editor too. goldmark parses the text
in the background, a moment after each edit, into blocks a list shows, each drawn by `markdownRow`, which Live Preview
draws its rendered blocks with as well.

**`markdownlive.go`, `markdownliveview.go`.** Live Preview is the editor itself, its text area styled as the text reads,
as Obsidian's is. A parse, in the background a moment after each edit, finds spans of runes: what styles text, as a
heading's size or bold's weight, the marks of Markdown, which hide unless the caret or the selection touches what they
mark, and objects, the first rune of a bullet, a task's box, a picture or a formula drawn in place, the rest hidden.
They reach the text area as MyGo's `TextRange`s, for the lines about the view only. Until the next parse arrives, the
last one follows the edits made since (`liveDoc.mapTo`): the texts are compared from both ends, what was before the
change stays, what was after moves with it, a style grows with what is typed at its end and a mark does not, so that
typing never lands in a hidden mark. Only the spans, cards and blocks a frame shows move (`liveDoc.visit`, `eachDeco`,
`eachBlock`), so a key costs the same in a long note as in a short one, some 50 µs to follow (`BenchmarkLiveMapTo`); a
task's box checked stays a box. The first frame parses on the main thread, quickly, without pictures, formulas or
blocks. Tables, diagrams and formulas in display style are blocks: `TextBlocks` keeps their lines as high as the block
renders, and the block, drawn by `markdownRow`, covers them, until the caret goes in, which shows their source. A parse
takes the blocks of the same source as the last drew (`markdownCache.blocks`), so only those edited are drawn again: a
parse of a 250 KB note full of them takes some 13 ms and 30 MB (`BenchmarkParseLive`), a span keeping a picture or a
formula behind a pointer. A block keeps the room of its drawing, or of its source when that is higher, as a short
formula's is. As the caret goes into a block or leaves it, its room glides between the two (`liveIn`), from wherever it
is when the caret turns back: the blank line after it takes the difference, or, with text right below, its last line
grows by its last rune drawn as an object, so the text below moves over rather than jumps. A block shows once measured,
fading in. A click on a table's cell edits it in place (`markdownlivecell.go`): one text input, in that cell only,
holds its source, and the editor's caret waits outside the table, which stays drawn. What is typed is written to the
text as typing pauses, or as the cell is left or a shortcut runs, as one edit of the cell's source (`tableCellEdit`,
its pipes escaped), which undoes as typing does: an edit made to the text from outside the text area has the area lay
out all of the text again, too much for each key. The table's view keeps its height and its columns as its source
changes under the cell. Tab after the last cell, Return in the last row and the menu of a cell add and take away
rows and columns (`tableStructure`, which keeps the header first, its line of alignments as wide and one column at
least) as one step of undo; the cell follows its table by a rune of its header, which the edits of every view move,
and a change chosen from a menu of a table whose rows or columns changed since is not made. Until the parse that
follows, the table is drawn from its own source parsed alone, so the new cell shows at once. A table builds only its
rows in view and a view above and below it, and the row of the cell, the others taking the room they were built at
(`markdownlivetable.go`): all of them are built once as it shows and at each new width, to know their heights. Its
lines each keep the room of their row in the text area (`liveTableRooms`), so the lines in view, a caret waiting in
view and the area keeping its place as a row takes its height all find the row where it shows; the caret waits on the
cell's row as the cell writes, as the area takes the lines after an edit for guesses until it measures them again. What
an element's handler leaves goes to no handler around it, so a cell and the cell's input hand a scroll up or down to
the block (`passScroll`), which scrolls the text under it. A bullet and a task's box keep the width of their source, which shows in their room as the caret comes to
them, so the line holds still. A picture of the web on its way is a card (`livePicture`), whose room glides to the
picture's as it arrives and fades in over it. The link under the pointer is found from where the area says the pointer
is (`liveHovered`), and its underline fills in. Blocks of code are cards painted behind their lines, their code alone
colored by the highlighter (`liveState.codeColors`). The Reading view parses a note whole, with the cache of its last
parse, so a parse after a key takes some 13 ms where one without would take 550 (`BenchmarkMarkdownReparse`).

## Git

**`internal/git`.** This package runs the `git` command, never a library. It finds the work tree with `git rev-parse`
and keeps the root spelled as the folder it came from, so paths match the editor's even through a symlink. It reads
`git status --porcelain=v2` and runs stage, unstage, discard, commit, blame, switch, fetch, pull and push. Commands run
with `GIT_TERMINAL_PROMPT=0` and SSH in batch mode, so a login that needs a prompt fails instead of hanging.

**`git.go`, `scm.go`.** The window keeps the status, read in the background when the tree sees a change, after a save
or a Git command, when the window gets focus, and every 5 seconds. A status that reads the same as the last is dropped,
so what is worked out from it is kept: the groups of source control and their rows are made once for each status, and
the diff lists its files again only for a new one. The last commits are read again when HEAD or its upstream moves. Every 1.5 seconds it also checks the times of the
index, `HEAD` and `FETCH_HEAD`. A commit or checkout made in a terminal changes them, and then the documents compare
their lines again. Commands from the source control view run in the background, and the status is read again after
each.

**`internal/gitmarks`, `internal/linediff`.** The text at `HEAD` is read with `git show`, and the lines are compared using
Myers' diff in the background after each edit. Comparing a few edits in a 100,000-line file takes about 0.25 ms. The
diff gives hunks, runs of lines replaced, which the gutter marks, the peek box and the diff tab all use.

**`hunks.go`.** Reverting a hunk is an edit of the document. Staging one cannot apply the HEAD hunk to the index
directly, because the index may already differ from HEAD. So the index text is compared with the editor's again, the
hunks of that comparison that overlap the change are applied, and the result goes in with `git hash-object` and
`git update-index`. There is no patch to build and no fuzz to go wrong.

**`diffview.go`.** A diff tab paints its rows itself in a pane that scrolls both ways, rather than using text areas. A
text area has no way to leave the blank rows that side by side needs across from lines the other side lacks. Only the
rows in view are painted, each side has its own highlighter, and word changes are found for the rows in view. The
sides are read-only but for the working tree's, which the diff edits in
place: its typing, its undo and its save state are the file document's
one history, shared with the file's editor (`diffedit.go`), and the other
sides stay read-only. Double-clicking opens the file to edit.

The one diff tab holds every file the status lists, staged and not, each read and compared on its own, four at a
time, and only those within a view's height of what shows. `diffrows.go` lays the rows out again only when what they
show changes: a file read, a gap opened, the layout, or the width while lines wrap. As a file above the view is read
and grows, the row chosen, or else the row at the top, keeps its place on screen. It folds the unchanged lines into gaps, keyed by the line of the new side they start at so an
open gap stays open as the file is typed in, and puts a header before each run of changes. A row may be several lines
tall as its line wraps, so each row's top is kept, and the row at a point is found by binary search.
`diffpaint.go` paints the rows in view.

`diffhunks.go` stages, unstages and discards a run of changes from the diff as `hunks.go` stages one from the gutter:
it reads the index and the file again, finds the changes again among theirs, and puts the result in with `git
hash-object`. Discarding edits an open document, or else writes the file.

A commit's tab is the same view in another mode. It lists the files the commit changed from its first parent with
`git diff-tree`, reads each side with `git show`, and puts a card of the commit's message before them. Its files never
change, so it reads nothing again as the work tree does.

**`search.go`.** Search in files reads the files of the quick-open index on a few goroutines, and an open document's
text when it has unsaved edits. Each search has a number, and what an older one posts back is dropped, so typing never
shows stale results. Found files come back every 60 ms and are kept sorted by path. A document edited, or a file the
tree reports changed, is searched again alone and its results replaced. The folders of results are watched so a file
changed on disk is noticed even when its folder is closed in the tree. Replacing finds the matches again in the text as
it is, then edits an open document as one step of undo or writes a closed file in the background.
`internal/workspace/glob.go` matches the files to include and to exclude.

**`branchpicker.go`.** Switch Branch is a box like quick open's. It reads the branches, local and of the remotes, with
`git for-each-ref` as it opens, the one committed to last first, and finds them with the same fuzzy matcher as files.

**`recentpicker.go`.** Open Recent's box is the same kind of box over the recent folders the settings keep. ⌃R is a
shortcut of the view rather than of the menu, so that a terminal with the keyboard keeps it.

**`blame.go`.** Once the caret rests on a line for 350 ms, `git blame --contents -` blames that line of the editor's
text, unsaved edits included.

## Internal packages

**`internal/highlight`.** Chroma lexing runs on a background goroutine. It lexes the whole file up to 6,000 lines, and
a window around the view beyond that. A file just opened has the lines around the view lexed first.

- **After an edit,** only the lines around it are lexed again. Lexing starts a little above the edit, at a line outside
  any string or comment over lines, and is kept only if the lines before the edit come out as they did. Below the edit
  it stops once a few lines come out as they did. A keystroke in a 6,000-line Go file costs about 0.7 ms rather than
  170 ms.
- **Once typing pauses,** the whole range is lexed again and any line that came out otherwise is put right, for the
  lexers whose state the tokens around a line do not tell.
- **Until a pass is done,** the lines an edit moved keep their colors, and so does a line edited by one insertion or
  deletion. A line changed otherwise shows plain, so stale colors never land on the wrong text.

**`internal/workspace`.** Directories are read as they are expanded and watched with fsnotify, with bursts of changes
batched together. This package also holds the file index and the fuzzy matcher for quick open. A remote tree has no
fsnotify: it runs `inotifywait` on its host when there is one, and otherwise reads the folders the Explorer shows, and
stats the files open, every 3 seconds, at one round trip, reporting only what differs from what it saw last.

## Remote folders

**`internal/remote`.** A remote file has a path of its own, `/ssh:host/path`, which `filepath` takes as any other, so
documents, the tree, Git and the settings keep it as they keep a local one. The connection to a host is an ssh master
(`ControlMaster`) that every command goes through, with `BatchMode` so that it never asks for a password. A command is a
small POSIX shell script: `sh` on the host reads its length and then the script from what ssh sends, so that nothing of
it goes through the login shell, which may be fish, and the rest of the input is the script's, as a file's text. It
reads a folder with a loop of `[ -d ]`, stats with GNU's or BSD's `stat`, as the host has, reads files with `head -c`
and several at once as a tar stream, and writes a file whole to a temporary one first, then copies it in. `config.go`
lists the hosts of `~/.ssh/config`.

A Windows host has no `sh`: when the probe fails, `windows.go` tries Windows PowerShell, which every Windows since 10
has. Its folders keep slash paths with the drive first, `/ssh:host/C:/Users/me`, and its scripts, PowerShell's, take
them to `C:\Users\me` and back. They write bytes to standard output, never through PowerShell's own output, and files
go both ways as a pack of their own rather than tar. A program runs through `ProcessStartInfo` with its command line
quoted as Windows parts it; a Windows client's workers start a PowerShell per command and pass frames to it.

**`internal/vfs`.** The file system the editor uses: each function takes a local path or a remote one and does what
the `os` function of its name does. `Command` runs a program in a folder, on the machine of the folder, which is how
`internal/git`, `gitmarks` and the index run `git` and `find` on a host. A remote path takes a round trip, so the app
calls these off the main thread for one.

**`remote.go`, `remotesearch.go`.** Each project follows the connection of its folder's host. A remote document opens
at once, empty and read-only, and is read in the background; it saves in the background too, and records what stat
said of the file written, so that the change the watcher then reports costs a stat rather than the file again. While
the host is not connected, the documents are read-only and a banner offers to reconnect; reconnecting reads the tree,
the open files and the status again. Search in files asks `rg`, or else `grep`, on the host for the files that may
match, then reads those and matches them here, as it does local files, so that both find the same.

## Plugins

**`internal/plugin`.** A plugin is a folder with a `plugin.json` and an entry module, in `~/.mayoi/plugins`, in the
app as a bundled one (`plugins/`, embedded), or a user script of `~/.mayoi/scripts`. The `Registry` reads their
manifests, which say what each adds without running it, and starts a plugin only as something it names happens: a
command of its, a document of a language, a view. Each running plugin has a [moejs](https://github.com/MoeForge/moejs)
runtime and an event loop of its own, on a goroutine of its own (`runtime.go`, the only file of the package that
imports moejs). `prelude.js` builds the `mayoi` module over a few host functions, and the app calls the plugin through
a dispatch function the prelude binds, with JSON both ways. A watchdog stops JavaScript that runs 10 s without a break,
moejs's limit stops a plugin that keeps 256 MiB, and a plugin that stops three times in a row stays off until reloaded.
Imports are its own files and "mayoi"; `eval` is off. The folders are watched, and a plugin whose files changed starts
anew as it is next needed. `install.go` clones, updates and removes plugins with `git` and keeps where each came from in
`plugins.json`; `sync.go` agrees that file with settings sync three ways, against the last it agreed on; `pack.go`
copies the npm packages a plugin imports into `vendor/`; `cli.go` is `mayoi plugin`.

**`plugins.go`, `pluginapi.go`.** The app's side is a `pluginHost`, which the registry calls as its `Host`. A call of a
plugin runs on a goroutine and reaches the window in front on the main thread through `a.post`, so a plugin never
holds up a frame, and the main thread never waits for a plugin. A document's text is read as a snapshot, and an edit
names the version it was worked out from: one of a document changed since is refused. Plugin commands join
`commandsIn`, so the menus, the palette, the keymap and `mayoi run` have them; a plugin's shortcut takes a key only
where Mayoi's commands and keybindings.json leave it free. `pluginevents.go` compares the documents with the last frame
to tell plugins of what opened, changed, saved and closed, and to start those whose activation names it.

**`pluginui.go`, `pluginviews.go`, `plugintheme.go`, `pluginsnippets.go`.** What plugins show: status items,
diagnostics as underlines (`editor.go`) and in Show Problems, formatters (`saveDoc` waits for one, 1.5 s at most),
views as trees of nodes drawn with MyGo's widgets in the sidebar, previews in the viewer's place, webviews through
`ui.WebView` with a bridge of messages, themes as palettes over Mayoi's (or VS Code themes mapped to them), languages
through `highlight.LexerName`, and snippets. `prefsplugins.go` is the Plugins page of the settings window.

**`internal/lsp`, `lsp.go`.** A language server a plugin declares starts for a folder as a document of its languages
opens, through `vfs.Command`, so on an SSH host it runs there, and URIs are of the host's paths. The client speaks
JSON-RPC over the server's standard input and output, sends whole texts as documents change, and takes diagnostics,
hovers, definitions, completions and formatting.

## Theme

**`theme.go`.** The palettes for the window, the code and the terminal: Mayoi's own light and
dark, and the other themes that the `theme` setting names: The Matrix, Purple Gold and the Halloween themes, which make the native window dark whatever the
`appearance` setting is, and Claude, Qoder, Grok Bot and Cursor, which have a light and a dark palette and are as the appearance is. A palette with a `card` radius, Qoder's, has `workbench.go` lay the editors and the bottom panel out as a card in a grained shell of chrome, with no lines between the shell's parts and splitters lit around the pointer. `rain.go` paints The Matrix's digital rain behind the welcome page,
worked out from the time alone, a step every 70 ms. `mascot.go` places a theme's character on the welcome page and in
the status bar, its pose also worked out from the time, asking for a frame only when the pose next changes: `clawd.go`
paints Claude's from cells, `qoduck.go` Qoder's duck from vector shapes, with the prop `mascot.go` picks from the work going on for the status bar's, `grokbot.go` Grok Bot's face from them too, and `halloween.go` the Halloween themes' pumpkin, cauldron and bat from cells, `rabbit.go` The Matrix's White Rabbit from them too, `wanted.go` GTA VI's wanted stars from paths, lit by the files that differ from HEAD; Cursor and Purple Gold have none. `clauding.go` draws Claude's welcome page as Claude Code's welcome box, and its spinner in the status bar while Git works, its glyph, the light on its word and its seconds painted from the time, a step every 120 ms. It also styles what floats over
the window, dialogs and the boxes over an editor, and fades them in as they show.

## Performance

These figures come from the tests, run on an M-series Mac:

- A 100,000-line file opens in about 20 ms.
- Scrolling and typing cost under 2 ms per frame, or about 3 ms with find open.
- Highlighting again after a keystroke in a 6,000-line file takes under 1 ms.
- Quick open searches 100,000 paths in about 1.5 ms.
- Opening the command palette and closing it again takes about 13 ms, a frame each.

`TestBudgets` in `budget_test.go` holds the cost of a frame to a budget, a few times these figures to allow for
a slower machine: idle, scrolling and typing, typing with find open, quick open, the palette, the Sessions view of
2,000 sessions scrolled, hovered and filtered, and a terminal printing as fast as it can. CI runs it on macOS for every pull request (`MAYOI_BUDGETS=1`).
