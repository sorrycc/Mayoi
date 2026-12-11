# Settings

Mayoi's preferences and keyboard shortcuts are two JSON files. You can change them in the
[settings window](#the-settings-window), or edit the files with Mayoi or any other editor. Either way, the change
applies in every window right away. You don't need to restart.

## Where the files are

All of Mayoi's files are in one data folder:

| System  | Folder                                                       |
| ------- | ------------------------------------------------------------ |
| macOS   | `~/Library/Application Support/Mayoi`                        |
| Linux   | `$XDG_CONFIG_HOME/Mayoi`, or `~/.config/Mayoi` if it's unset |
| Windows | `%AppData%\Mayoi`                                            |

| File                | Who writes it | What it holds                                                                     |
| ------------------- | ------------- | --------------------------------------------------------------------------------- |
| `settings.json`     | you and Mayoi | [Preferences](#settingsjson): fonts, theme, auto save, vim and more               |
| `keybindings.json`  | you and Mayoi | [Keyboard shortcuts](#keybindingsjson), in VS Code's format                       |
| `state.json`        | Mayoi         | Windows, tabs, recent folders and layout                                          |
| `window-state.json` | Mayoi         | Each window's position and size                                                   |
| `updater.json`      | Mayoi         | Update choices: automatic downloads, a skipped version, the last check            |
| `sync.json`         | Mayoi         | [Settings sync](#settings-sync): the account, and the settings as last synced     |
| `crash.log`         | Mayoi         | Mayoi's version and system, then what ended it if it crashed, with every stack    |
| `crashes/`          | Mayoi         | The last 10 crash logs, by time; `.sent` or `.unsent` once asked about            |
| `usage.json`        | Mayoi         | [`usageStats`](#the-rest): the day and version of the last count sent             |

Plugins, user scripts and what plugins store are in `~/.mayoi` instead: see [PLUGINS.md](PLUGINS.md#where-they-are).

To keep the files somewhere else, start Mayoi with `MAYOI_DATA_DIR` set to a folder. Mayoi then reads and writes all
of these files there instead, which is a way to try a setup without touching your own. Create the folder first, and
quit Mayoi before, since a Mayoi already running takes over a second one. On macOS:

```sh
mkdir -p ~/mayoi-test
MAYOI_DATA_DIR=~/mayoi-test /Applications/Mayoi.app/Contents/MacOS/Mayoi
```

## The settings window

**Mayoi → Settings…** (⌘,), or **File → Settings…** on Windows and Linux, opens the settings window. It lists every
preference by category, with what it does and its key in `settings.json`:

- **Search** at the top finds preferences in every category, by name, description or key.
- A dot marks a preference that isn't at its default, and the arrow beside it resets it.
- A change applies in every window at once, and is written to `settings.json`.
- **Keyboard Shortcuts** lists every command with its keys. See [Changing shortcuts](#changing-shortcuts).
- With a folder open, the menu at the top right switches between your settings and that folder's own. See
  [Folder settings](#folder-settings).
- `settings.json` and `keybindings.json` at the bottom of the sidebar open the files in the front window.

Some menu items open the window at the preference they're about. For example, the hint under **What syncs** in the
account's panel opens it at `syncIgnored`.

## settings.json

**File → Open Settings (JSON)** opens `settings.json` in a tab. Each key below is optional, and a key you leave out
takes its default.

| Key                     | Default       | Values                                                      | Also set by                                    |
| ----------------------- | ------------- | ----------------------------------------------------------- | ---------------------------------------------- |
| `zoomLevel`             | `0`           | -5 to 8, including decimals                                 | **View → Zoom In / Zoom Out / Reset Zoom**; [shortcuts](#window-zoom) |
| `fontFamily`            | `"monospace"` | Font names, separated by commas                             |                                                |
| `fontSize`              | `13`          | 9 to 28                                                     | **Increase / Decrease / Reset Editor Font Size** in the command palette |
| `fontWeight`            | `400`         | 100 (thin) to 900 (black)                                   |                                                |
| `fontFeatures`          | none          | A list of OpenType features                                 |                                                |
| `lineHeight`            | `1.55`        | 1 to 3, as a multiple of `fontSize`                         |                                                |
| `terminalFontFamily`    | `""`          | Font names, separated by commas                             |                                                |
| `terminalFontSize`      | `0`           | 0, or 9 to 28                                               |                                                |
| `terminalCopyOnSelect`  | `true`        | `true`, `false`                                             |                                                |
| `theme`                 | `""`          | `""` (Mayoi), `"matrix"`, `"claude"`, `"qoder"`, `"grokbot"`, `"cursor"`, `"purplegold"`, `"pumpkin"`, `"witchsbrew"`, `"bloodmoon"`, `"gtavi"` | **View → Theme**, **Color Theme…**             |
| `appearance`            | `""`          | `""` (follow the system), `"light"`, `"dark"`               | **View → Theme**                               |
| `appIcon`               | `""`          | `""` (Mayoi's own), `"amber"`                               | **Settings → Appearance → App Icon**           |
| `iconTheme`             | `""`          | `""` (Mayoi's icons), or the id of a plugin's file icon theme | **View → Theme → File Icon Theme**           |
| `iconThemeAssociations` | none          | Icons of the file icon theme for files and folders          | Only this file                                 |
| `sidebarRight`          | `false`       | `true`, `false`                                             | **View → Sidebar on Right**                    |
| `panelPosition`         | `""`          | `""` (bottom), `"left"`, `"right"`                          | **View → Panel Position**                      |
| `terminalLocation`      | `"editor"`    | `"editor"`, `""` (the panel)                                | **View → New Terminals in Editor Area**        |
| `terminalShell`         | `""`          | `""` (your usual shell), a path to a program, or a name on `PATH` |                                          |
| `terminalShellArgs`     | none          | A list of arguments for `terminalShell`                     |                                                |
| `terminalBackend`       | `""`          | `""` (Mayoi), `"hc"` (herdr-core)                           |                                                |
| `terminalBackendHcPath` | `""`          | A path to `hc`, a folder that has it, or a name on `PATH`   |                                                |
| `terminalBackendHcEnv`  | none          | A list of `KEY=value` environment variables for `hc`        |                                                |
| `terminalBackendHcShowInHerdr` | `true` | `true`, `false`                                      |                                                |
| `terminalClaudeTheme`   | `false`       | `true`, `false`                                             |                                                |
| `agentSessionsClaudeDirs` | none        | A list of more Claude Code config folders                   |                                                |
| `projectTabs`           | `false`       | `true`, `false`                                             | **View → Project Tabs**                        |
| `projectTabStyle`       | none          | A label, color and icon for each folder                     | A square's context menu on the rail            |
| `locale`                | `""`          | `""` (follow the system), `"en"`, `"zh-Hans"`, `"ja"`       | **View → Language**                            |
| `autoSave`              | `true`        | `true`, `false`                                             | **File → Auto Save**                           |
| `wordWrap`              | `false`       | `true`, `false`                                             | **View → Word Wrap**                           |
| `trimTrailingWhitespace` | `false`      | `true`, `false`                                             |                                                |
| `columnGuides`          | `[]`          | Integer column widths, such as `[80, 120]`                  |                                                |
| `tabSize`               | `4`           | `1` to `8`                                                  |                                                |
| `jsonlMode`             | `""`          | `""` (table), `"source"`                                    | **View → Open JSON Lines As**                  |
| `editorAgentContext`    | `false`       | `true`, `false`                                             | Only this file                                 |
| `editorHover`           | `true`        | `true`, `false`                                             | Only this file                                 |
| `editorDiagnostics`     | `""`          | `""` (all), `"errors"`, `"off"`                             | **Settings → Editor**                          |
| `editorLineNumbers`     | `true`        | `true`, `false`                                             | **Settings → Editor**                          |
| `searchFollowSymlinks`  | `true`        | `true`, `false` for local Find in Files                     | **Settings → Editor**                          |
| `previewMermaid`        | `true`        | `true`, `false`                                             | Only this file                                 |
| `previewMath`           | `true`        | `true`, `false`                                             | Only this file                                 |
| `markdownMode`          | `""`          | `""` (source), `"live"`, `"reading"`                        | **View → Open Markdown As**                    |
| `vim`                   | `false`       | `true`, `false`                                             | **View → Vim Mode**                            |
| `vimCtrlKeys`           | `false`       | `true`, `false`                                             | Only this file                                 |
| `blame`                 | `true`        | `true`, `false`                                             | **Git → Inline Blame**                         |
| `diffLayout`            | `""`          | `""` (side by side when wide enough), `"split"`, `"inline"` | A diff's **Layout** button                     |
| `diffFiles`             | `""`          | `""` (every file in one scroll), `"one"` (one file at a time, not in a commit's changes) | A diff's **Layout** menu                   |
| `diffEditMode`          | `false`       | `true`, `false`                                                | **Settings → Diffs and Merges**            |
| `diffHistoryOnly`       | `true`        | `true`, `false`                                                | A diff's **Only Selected Paths** button    |
| `diffCrossFiles`        | `""`          | `""` (say it, and cross on one more step), `"always"`, `"never"` | Only this file                            |
| `diffHighlight`         | `""`          | `""` (changed words), `"line"`, `"char"`, `"none"`             | A diff's **Highlight** menu                |
| `diffWhitespace`        | `""`          | `""` (exact), `"eol"`, `"all"`, `"blank"`                      | A diff's **Whitespace** menu               |
| `diffContext`           | `3`           | `0` to `100` unchanged lines around each change                | A diff's **Context** menu                  |
| `diffSyncScroll`        | `true`        | `true`, `false`                                                | A diff's **Synchronized Scrolling** menu   |
| `diffAlignedRows`       | `true`        | `true`, `false`                                                | A diff's **Layout** menu                   |
| `mergeAutoApply`        | `true`        | `true`, `false`                                                | **Apply Automatically** in a merge's menu  |
| `explorerCompactFolders` | `false`     | `true`, `false`                                                | **View → Compact Folders**                 |
| `scmTree`               | `false`       | `true`, `false`                                             | **View as Tree** in Source Control's menu      |
| `scmAllBranches`        | `false`       | `true`, `false`                                             | **Show All Branches** in Source Control's menu |
| `prDeleteBranch`        | `false`       | `true`, `false`                                             | **Merge** in a pull request's tab             |
| `syncIgnored`           | none          | Keys, `"settings.json"`, `"keybindings.json"`               | The [settings sync](#settings-sync) panel      |
| `aiModel`               | `""`          | `""` (`deepseek-flash`), or a model of the AI gateway       | Only this file                                 |
| `aiSecretFiles`         | none          | Patterns of files AI commit messages send by name only      | Only this file                                 |
| `crashReports`          | `""`          | `""` (ask), `"always"`, `"never"`                           | **Don't ask again** when Mayoi asks           |
| `restoreWindows`        | `""`          | `""` (every window as you left it), `"none"` (the welcome page) | **Settings → General**                    |
| `usageStats`            | `true`        | `true`, `false`                                             | Only this file                                 |
| `confirmBeforeQuit`     | `true`        | `true`, `false`                                             | **Don't ask again** when Mayoi asks to quit   |
| `plugins`               | none          | Each plugin's own settings, and `"enabled": false` to turn it off | The **Plugins** page of the settings window |
| `formatOnSave`          | none          | `true` for each language to format as it saves, or `"*"` for all | Only this file                          |
| `organizeImportsOnSave` | none          | `true` for each language to organize imports through LSP on manual saves, or `"*"` for all | Only this file              |
| `fixAllOnSave`          | none          | `true` for each language to apply LSP fixes on manual saves, or `"*"` for all | Only this file            |
| `formatters`            | none          | The formatter of each language, where plugins offer several | Only this file                                 |
| `languageServers`       | none          | Each language server's `initializationOptions`, by its id   | Only this file                                 |

### Language

- **`locale`** is the language Mayoi shows: English, Simplified Chinese (`"zh-Hans"`) or Japanese (`"ja"`). Left
  empty, Mayoi shows the first of these that the system's preferred languages list, and English otherwise. Another tag
  of the same language works too, as `"zh"` or `"ja-JP"`. The menus, the command palette and every window change at
  once. The command palette also finds commands by their English names. In Japanese, the parts that MyGo draws itself,
  as the editor's own menu and the native dialogs' buttons, stay in English.

### Window zoom

`zoomLevel` scales all window content, including project tabs, the sidebar, icons, buttons, editors and terminals.
The scale is `1.2 ^ zoomLevel`: `0` is 100%, `1` is 120%, and `1.5` is about 131.5%.
Negative levels make the interface smaller. Decimal values such as `0.5` are supported.
Changes apply to every window as you save `settings.json`, and stay after a restart.

| Action | macOS | Windows / Linux |
| ------ | ----- | --------------- |
| Zoom in (level +1) | `⌘=` | `Ctrl+=` |
| Zoom out (level -1) | `⌘-` | `Ctrl+-` |
| Reset (level 0) | `⌘0` | `Ctrl+0` |

These shortcuts zoom the window even when an image has focus.

Image zoom has no default shortcut; use `⌘` (macOS) or `Ctrl` (Windows/Linux) with the scroll wheel, or **Zoom In Image / Zoom Out Image / Reset Image Zoom** in the command palette. Editor font size has its own commands there too: **Increase / Decrease / Reset Editor Font Size**.

To get the old behaviour of `⌘=` / `⌘-` / `⌘0`, bind `editor.fontZoomIn`, `editor.fontZoomOut`, `editor.fontZoomReset`, `image.zoomIn`, `image.zoomOut` or `image.zoomReset` in `keybindings.json`.

`zoomLevel` syncs between machines by default. To keep a different level per machine, add `"zoomLevel"` to `syncIgnored`.

### Fonts

- **`fontFamily`** is the code's font. A list falls back in order, as `"Iosevka, monospace"`.
- **`fontWeight`** picks the closest of the weights the font has.
- **`fontFeatures`** turns OpenType features on and off: `["calt=0"]` turns off most coding ligatures, and `["ss01"]`
  turns a stylistic set on.
- **`terminalFontFamily`** and **`terminalFontSize`** are the terminal's. Left empty, the terminal uses `fontFamily`
  and half a point under `fontSize`. Changing the editor font size leaves an explicit terminal size alone;
  window zoom scales both without changing their base sizes. The terminal also takes
  `fontWeight` and `fontFeatures`.

The editor lines up columns, indent guides and the caret in cells as wide as the font's `0`, so a font whose letters
differ in width lines them up only roughly.

### The rest

- **`theme`** is Mayoi's own theme, The Matrix, Claude, Qoder, Grok Bot, Cursor, Purple Gold, a Halloween theme:
  `"pumpkin"` for Jack-o'-Lantern, `"witchsbrew"` for Witch's Brew and `"bloodmoon"` for Blood Moon, or `"gtavi"` for
  GTA VI. The Matrix, Purple Gold, the Halloween themes and GTA VI are always dark, so they ignore `appearance`.
- **`appIcon`** is the icon Mayoi shows while it runs: `""` for its own or `"amber"` for Amber. It changes at once.
  On macOS it shows in the Dock and the app switcher. The Finder, Launchpad and a Dock icon of Mayoi while it is closed
  keep Mayoi's own, and Mayoi's own shows for a moment as it starts. On Windows and Linux it shows on Mayoi's windows
  and their taskbar buttons, where the desktop takes them from the window: Wayland desktops show the launcher's icon.
  An icon Mayoi doesn't know shows as its own.
- **`iconTheme`** gives files and folders the icons of a file icon theme a plugin brings, by its id, as
  `"material-icon-theme.default"`, in the Explorer, tabs, Quick Open, breadcrumbs, Search and Source Control. The icons
  keep their own colors in every theme. `""`, or the id of a theme whose plugin is off, is Mayoi's own icons. See
  [PLUGINS.md](PLUGINS.md#file-icon-themes).
- **`iconThemeAssociations`** gives files and folders other icons of the icon theme, by the ids of its icons, as
  `material-icon-theme.files.associations` and `folders.associations` do in VS Code. A key of `files` is a file's name,
  the end of its path, as `"docs/notes.md"`, or `*.` and an extension; a key of `folders` is a folder's name or the end
  of its path. An open folder takes the open icon the theme pairs with the one given. An id the theme has no icon of
  is left out. Names are matched in any case.

  ```json
  {
    "iconTheme": "material-icon-theme.default",
    "iconThemeAssociations": {
      "files": { "*.mdx": "markdown", "Jenkinsfile": "groovy" },
      "folders": { "scripts": "folder-tools" }
    }
  }
  ```

- **`panelPosition`** is where the terminal panel is: `""` or `"bottom"` below the editors, `"left"` or `"right"` at a
  side of the window. At a side it sits past the sidebar, so with the sidebar on the same side the panel is the outer
  of the two.
- **`terminalLocation`** is where a new terminal opens: `"editor"`, the default, in a tab of the editor area, in the
  column files open in, as **New Terminal in Editor Area** does, or `""` in the panel. It applies to New Terminal (⌃⇧`)
  and the Explorer's **Open in Terminal**. Toggle Terminal (⌃`), the title bar's terminal button and the panel's **+**
  still open the panel.
- **`terminalShell`** is the program a new local terminal runs, as **Shell** in **Settings → Terminal**: a path to
  it, which may have spaces, or a name found on `PATH`. Empty runs the shell Mayoi picks: `$SHELL` as a login shell,
  and on Windows `pwsh.exe`, then `powershell.exe`, then the command prompt. It applies to terminals opened after
  the change, in the panel or a tab of the editor area, without a restart; those already running keep their program.
  Terminals of a remote folder run their host's shell, and with `terminalBackend` `"hc"` herdr-core starts its own,
  so neither uses it. A program that can't start shows why, as a path that isn't there. Mayoi doesn't install the
  program: it runs the one you have. Elsewhere than Windows, add `-l` to `terminalShellArgs` for a login shell.
- **`terminalShellArgs`** are the arguments `terminalShell` gets, as **Shell Arguments**, one per entry. Each one
  reaches the program as it is written, never split, quoted or expanded by a shell, so `"a b"` is one argument. The
  settings window adds an entry on Enter or a comma, and trims spaces and repeats: write an argument with a comma or
  one given twice in `settings.json`.

  PowerShell 7 Preview, at the path its installer uses, in `settings.json`:

  ```json
  "terminalShell": "C:\\Program Files\\PowerShell\\7-preview\\pwsh.exe",
  "terminalShellArgs": ["-NoLogo"]
  ```

  or in **Settings → Terminal**, **Shell** `C:\Program Files\PowerShell\7-preview\pwsh.exe` and **Shell Arguments**
  `-NoLogo`. A name such as `pwsh.exe` works too, and runs the first one found on `PATH`.

  Git Bash from Git for Windows, as an interactive login shell, so that it reads `~/.bash_profile`:

  ```json
  "terminalShell": "C:\\Program Files\\Git\\bin\\bash.exe",
  "terminalShellArgs": ["--login", "-i"]
  ```

  or **Shell** `C:\Program Files\Git\bin\bash.exe` and **Shell Arguments** `--login` and `-i`. Use the path Git
  for Windows has on your machine.
- **`terminalBackend`** is what runs a terminal's shell: `""` Mayoi, or `"hc"` a terminal of
  [herdr-core](https://herdr.dev/core/), which `hc attach` shows. Its shell keeps running as the window closes or Mayoi
  quits, where `hc ls` and the Herdr app see it, and the next start attaches to it again, in its tab or the panel,
  with its scrollback. Closing the terminal ends it. In a remote folder the shell runs on the host, one of hc's
  machines (`hc machine ls`): the first terminal of a host hc doesn't know asks to add it, which may copy `hc` there,
  and until then, or if you decline, terminals of the host use ssh until Mayoi quits. Mayoi takes `Ctrl+\`, hc's detach key,
  and sends it to the shell. Mayoi finds `hc` at `terminalBackendHcPath` when it is set, then on the path or in
  `~/.local/bin`; without it, terminals run in Mayoi, and the first one asks once whether to install it.
  **View → Install hc…** installs it there with herdr's installer, on macOS and Linux, and new terminals use it without
  a restart.
- **`terminalBackendHcPath`** is the `hc` Mayoi runs when `terminalBackend` is `"hc"`: a path to the program, or a
  folder that has it, which may start with `~`; a bare name, as `"herdr-core"`, is found on the path, and any other
  relative path is the working folder of Mayoi, so give an absolute path. Mayoi looks there first, and quietly falls
  back to the path and `~/.local/bin` when it isn't there, so a path that is wrong still runs another `hc` if there is
  one. With it set, Mayoi doesn't offer to install hc. It has no effect with another backend.
- **`terminalBackendHcEnv`** is the environment of the `hc` commands Mayoi starts when `terminalBackend` is `"hc"`: a
  list of `KEY=value` strings, as `["HC_NO_UPDATE=1"]`. Strings without `=` or with a NUL are ignored. It reaches the
  commands Mayoi starts, not a terminal already attached; a server hc already has running keeps the environment it
  started with.
- **`terminalBackendHcShowInHerdr`** shows Mayoi's terminals in the Herdr app when `terminalBackend` is `"hc"`, in a
  space for each folder, a tab for each terminal. Terminals already running there show up as Mayoi attaches them again.
  Turned off, new terminals stay out of Herdr, and those already there stay until closed. Closing one in either app
  ends its shell, which closes it in the other. Terminals of a remote folder stay out of Herdr.
- **`terminalClaudeTheme`** has Claude Code on this machine use Mayoi's theme. Mayoi writes `themes/mayoi.json` in
  the config folder `CLAUDE_CONFIG_DIR` names, as your shell sets it, or `~/.claude`, and sets `"theme":
  "custom:mayoi"` in its `settings.json`, keeping every other setting. That changes Claude Code started anywhere with
  that folder, not only in Mayoi's terminals; a terminal that sets another `CLAUDE_CONFIG_DIR`, the folders of
  `agentSessionsClaudeDirs` and remote folders are left alone. The theme has the colors of Mayoi's terminal in the
  theme and appearance shown, a plugin's theme too, and Mayoi writes it again as they change, or as the system turns
  light or dark. When the theme it replaces is a colorblind-friendly one, Mayoi's keeps its colors for diffs,
  success, errors and warnings. Turned off, Claude Code gets back the theme it had, or none. A theme chosen with
  `/theme` in Claude Code after that wins: Mayoi stops writing, and the setting's row says so until it is turned off
  and on. Mayoi leaves a `themes/mayoi.json` it didn't write and a `settings.json` that isn't valid JSON as they are,
  and says so. It needs Claude Code 2.1.119 or later on the path. Claude Code sessions already running may keep their
  colors until they start again. It stays on each machine.
- **`agentSessionsClaudeDirs`** lists more Claude Code config folders whose sessions the **Sessions** view shows, as
  `["~/work/claude"]`. Without it the view already reads `~/.claude`, each `~/.claude-*` folder and the folder
  `CLAUDE_CONFIG_DIR` names. It stays on each machine.
- **`projectTabs`** keeps every folder open in one window, as project tabs on a rail on its left, rather than a
  window for each. Changing it gathers the windows into one, or parts them, at once.
- **`projectTabStyle`** gives a project's square on the rail its own label, up to two characters, in place of its
  initials or logo, and its own color, one of `"red"`, `"green"`, `"yellow"`, `"blue"`, `"magenta"` and `"cyan"`, by
  the project's folder: `{"/Users/me/Downloads": {"label": "DL", "color": "cyan"}}`. A remote folder's key is
  `/ssh:host/path`. `"icon"` names a picture in the `project-icons` folder beside `settings.json`, which **Choose
  Icon…** and dropping a picture on the square copy there, shown in place of the project's logo. It doesn't sync,
  as the folders and the pictures are this machine's.
- **`terminalCopyOnSelect`** copies what you select in a terminal to the clipboard as you let go of the pointer,
  and what Select All selects. Changing it applies to the terminals already open.
- **`autoSave`** saves a changed file a moment after you stop typing, and when you leave it.
- **`wordWrap`** wraps long lines at the edge of the editor. **⌥Z** wraps or unwraps one tab only, until this
  setting changes.
- **`columnGuides`** shows vertical guides in ordinary text editors at the chosen column widths, such as
  `[80, 120]`. A guide at 80 follows 80 monospaced cells, each as wide as the font's `0`; tabs and wider characters
  keep their usual layout. Guides follow horizontal scrolling and stay at the same columns with `wordWrap` on,
  without changing where text wraps or how far it scrolls. An empty list hides them. A folder's list replaces your
  list, so `[]` hides inherited guides in that folder. Live Preview, Reading, tables, Diff and Merge use their own
  views and do not show them.
- **`trimTrailingWhitespace`** removes the spaces and tabs at the ends of lines as you save a file, after any
  formatting, in one step that **Undo** takes back. In Markdown, two or more spaces ending a line of text stay, as
  they make a line break. Auto Save leaves the line the caret is on. **Trim Trailing Whitespace** in the command
  palette trims the file now.
- **`tabSize`** is how many columns a tab takes in the editor, the same on every system. It doesn't change
  what a key inserts: a file indented with spaces keeps its own indent size.
- **`jsonlMode`** is how JSON Lines files, .jsonl and .ndjson, open: as a table, a row per line and a column per
  key, with the chosen row whole below it, or as their source. The buttons at the right of a tab's path and **⇧⌘V**
  switch a tab between them. The table reads the text as it is, edits made in the source included.
- **`editorAgentContext`** shows a **+** beside the line under the pointer in ordinary files. Click it
  to comment on that line or the selected lines in an inline review card; an empty comment collects the
  code alone. Collect snippets across files and send them together from the editor toolbar. It is off
  by default; changes apply immediately and do not discard pending items. Closing the draft’s tab,
  starting another comment, or jumping to code keeps its text in the Review queue. **Send** saves the
  current draft before sending the batch.
- **`editorHover`** shows a name's hover card, from its language server or a plugin, once the pointer rests on it
  in the editor for half a second, as **Go → Show Hover** does at the caret. Move into the card to read or scroll
  it; it closes as the pointer leaves, on **Esc**, a click or a key. Turn it off to see hover cards only when asked.
- **`previewMermaid`** draws the `mermaid` code blocks of Markdown as diagrams, in Live Preview and the Reading
  view. Turn it off to show them as code. A `.mmd` or `.mermaid` file's own preview draws its diagram either way.
- **`previewMath`** draws the LaTeX math of Markdown, between `$` and `$`, `$$` and `$$`, or in a `math` code
  block, as formulas: in the Reading view, and in Live Preview but for `math` code blocks, which show as code. Turn
  it off to show the source.
- **`markdownMode`** is how Markdown files, .mdx included, open: as their source, as Live Preview, which you edit
  as it reads, its marks showing only where the caret is, a click on a table's cell editing it in place and its menu adding rows and columns, or rendered
  in the Reading view. The buttons at the right
  of a tab's path, **⌥⌘V** and **⇧⌘V** switch a tab between them, and the choice of a tab is remembered for the
  session. `markdownPreview: true`, which older versions wrote, reads as `"reading"`.
- **`diffHighlight`** chooses whether changed lines show word-level, character-level or line-level tinting, or
  none, which leaves the lines untinted with their marks and numbers. The highlighting changes how a diff looks;
  block actions still use the diff's changes.
- **`diffContext`** keeps that many unchanged lines around each diff hunk visible and folds the rest.
- **`diffEditMode`** sets the default edit mode for local **Changes** and **Untracked** diffs. It is `false` by
  default: **Edit** starts off, and `i` or **Edit** enters editing. When `true`, **Edit on Click** shows until working
  tree text is clicked to place a caret; **Editing** then shows while typing is available. A manual toggle applies only to the current file in that diff. Switching
  to another file and back keeps the choice; this preference and other files stay unchanged. Old versions, staged
  changes and commits stay read-only. Staged and commit diffs have no **Edit** button. In a one-column diff, only
  added and unchanged working tree lines can be edited.
- **`diffAlignedRows`** keeps the rows of a split diff's sides aligned: a line the one side lacks holds a space on the
  other. Turn it off, and each side's lines close up where the other has lines it lacks, the sides reading in streams
  of their own, which scroll on their own whatever `diffSyncScroll` has.
- **`diffSyncScroll`** keeps the two sides of a split diff aligned while scrolling. Turn it off to scroll each side
  independently.
- **`vim`** starts editors in vim's normal mode.
- **`vimCtrlKeys`** gives ⌃F, ⌃B, ⌃R, ⌃A and ⌃X to vim's normal mode on Windows and Linux, rather than to Find,
  Toggle Sidebar, Open Recent, Select All and Cut. On macOS, where those commands use ⌘, vim always has them.
- **`blame`** shows who last changed the caret's line, and when, at the end of the line.
- **`explorerCompactFolders`** shows each chain of folders that contain only one child folder on one Explorer row,
  as `src/main/java/com/example`. The row's actions use the last folder in the chain. Turn it off to show the
  folders separately, including when you want to rename or move an intermediate folder. The Explorer folder
  header's context menu also has **Compact Folders**. Dependency and build folders such as `node_modules`,
  `.venv` and `target` stay separate and are read only when expanded.
- **`scmTree`** lists Source Control's changes in a tree of their folders, rather than by path.
- **`scmAllBranches`** shows the commits of every branch and tag, not only those of the branch checked out.
- **`prDeleteBranch`** has **Merge** in a pull request's tab delete its branch on GitHub once it merged, when the
  branch is of the same repository. The branch of the work tree stays.
- **`aiModel`** is the model of Mon's AI gateway that writes commit messages, `deepseek-flash` when empty. The models
  your account can use are listed at `https://mon.sorrycc.dev/api/v1/ai/v1/models`.
- **`crashReports`** is what Mayoi does at launch with the crash logs of the last runs: `""` asks whether to send them
  to Mon, `"always"` sends them and `"never"` doesn't. A report is anonymous, never sent with your account's token,
  and has your home folder taken out, but not other paths, such as `/Volumes/...` or `/opt/...`. **Show Report** in
  the question opens the logs as they would be sent. Only releases send reports, and builds started with
  `MAYOI_MON_URL`. Enter answers **Don't Send**.
- **`restoreWindows`** is what Mayoi opens when it starts from the Dock, the Start menu or an app launcher, with no
  folder, file or `mayoi://` link: `""` reopens every window as you left it, and `"none"` opens one window on the
  welcome page, with the recent folders. Each folder's tabs and layout are kept, and come back when you open it again.
  A window with an untitled tab whose text Mayoi kept at quit still reopens, so that the text is never lost. Starting
  with a folder or file, as `mayoi <folder>` does, works the same with either value.
- **`usageStats`** sends an anonymous count of Mayoi's use to Umami at `umami.sorrycc.dev`: an `active` event once a
  day while Mayoi is open, and an `update` event on the first launch of a new version. Each holds only Mayoi's
  version (and the one before, for `update`), the system and its architecture, and the language of the menus; never a
  path, a file, a name or your account. Turn it off to send nothing. `DO_NOT_TRACK=1` in Mayoi's environment turns
  it off too. Only releases send, and builds started with `MAYOI_UMAMI_URL`. See [PRIVACY.md](PRIVACY.md).
- **`confirmBeforeQuit`** asks before `Cmd+Q` and **Mayoi → Quit Mayoi** quit, on macOS. Quitting from the Dock, to
  update, to log out or shut down, and closing the last window never ask. **Don't ask again** turns it off once you
  choose **Quit**; **Settings → General → Confirm Before Quit** turns it back on.
- **`aiSecretFiles`** adds patterns of files whose lines **Write Commit Message with AI** never sends, after
  Mayoi's own list of `.env` files, keys and credentials. A name matches in any folder, a path such as
  `config/prod.yml` matches the end of a file's path, and `/config/prod.yml` its start. `**` is any run of folders,
  and `deploy/` is everything in a `deploy` folder. `!` first sends files a pattern before it left out, as in
  `"!.env.local"`. Whatever the patterns say, keys and tokens in any file's lines are left out, line by line. A
  folder's `.mayoi/settings.json` can't set it.

### Plugins

- **`plugins`** holds each plugin's settings under its name, as its `plugin.json` declares them, and `"enabled":
  false` turns a plugin off. A folder can't set it, so that a repository can't turn on a plugin. See
  [PLUGINS.md](PLUGINS.md).
- **`formatOnSave`** formats a document with a plugin's formatter as it saves, by language, as `{"go": true}`, or
  `{"*": true}` for every language that has a formatter. A language-specific value overrides `"*"`, so
  `{"*": true, "typescript": false}` disables save formatting for TypeScript while enabling other languages.
- **`organizeImportsOnSave`** asks the language server through LSP to add missing imports, remove unused imports
  and sort them on manual saves, by language, as `{"go": true}`, or `{"*": true}` for every language whose server
  offers it. It is off by default.
- **`fixAllOnSave`** asks the language server through LSP for automatic source fixes on manual saves, with the same
  language map. It is off by default and independent of import organization and formatting. It uses the server's current
  diagnostics; it does not apply every quick fix.
- **`formatters`** chooses the formatter of a language where plugins offer several, by the formatter's id or its
  plugin's name, as `{"typescript": "prettier"}`.

Both settings use Language Server Protocol (LSP) code actions and require a running language server that supports
the corresponding action. A language named on its own reports a save without one; `"*"` skips it quietly.

When enabled together, imports are organized before automatic fixes, then formatting runs if `formatOnSave` asks
for it. These steps share a 1.5-second save deadline. A failure or timeout leaves the latest text to be saved;
changes already applied can be undone. Auto Save does not run these code actions.

Code actions on save support direct, unannotated text edits in the current file. Actions requiring a command,
resolution, another file or a file operation are reported as unsupported. The server decides which imports and
fixes to offer; for example, gopls chooses imports from the workspace and module cache.

```json
{
  "plugins": { "word-count": { "wordsPerMinute": 200 }, "prettier": { "enabled": false } },
  "formatOnSave": { "typescript": true },
  "organizeImportsOnSave": { "go": true },
  "fixAllOnSave": { "go": true },
  "formatters": { "typescript": "biome" }
}
```

### Language servers

**`languageServers`** gives a language server `initializationOptions` of your own, by the server's id, without changing
its plugin. The ids of the bundled servers are `rust-analyzer.server`, `gopls.server`, `clangd.server`,
`basedpyright.server` and `typescript-language-server.server`. **Plugins → Show Language Servers** and a plugin's
details in the settings window show the id of every server.

```json
{
  "languageServers": {
    "rust-analyzer.server": {
      "initializationOptions": { "check": { "command": "clippy" }, "cargo": { "features": "all" } }
    },
    "gopls.server": { "initializationOptions": { "staticcheck": true, "gofumpt": true } },
    "clangd.server": { "initializationOptions": { "fallbackFlags": ["-std=c++20"] } },
    "typescript-language-server.server": {
      "initializationOptions": { "preferences": { "includeInlayParameterNameHints": "all" } }
    }
  }
}
```

- Your options go over the server's own, those its `plugin.json` gives, with its settings filled in, or its resolver
  returns. An object adds to the object there key by key, at any depth, and keeps the keys you leave out.
- Any other value takes the place of what was there: an array, a string, a number, `true` or `false`.
- `null` takes a key away, as `{"tsserver": {"path": null}}` does `typescript-language-server`'s `tsserver.path`.
  `"initializationOptions": null` sends none at all.
- Values go as you write them: numbers keep every digit, and `${settings.path}` is only text.
- Options that are not an object or `null` are left out, and the plugin's log says so. The log never shows the options.
- An id no server has is ignored, until a plugin brings that server.
- A server reads `initializationOptions` once, as it starts. Saving a change restarts the servers whose options
  changed, in every folder, and no other. A server starts with its plugin's own again once you take yours away.
- Options apply to folders on SSH hosts too, as they are sent with the server's start. A folder's
  `.mayoi/settings.json` can't set them, as they can name programs a server runs.
- Some servers, as basedpyright, read their settings from `workspace/configuration` rather than
  `initializationOptions`; Mayoi doesn't set those yet. Which program a server runs is its plugin's `path` setting.

### Example

```json
{
  "fontFamily": "JetBrains Mono, monospace",
  "fontSize": 14,
  "fontFeatures": ["calt=0"],
  "lineHeight": 1.6,
  "terminalFontSize": 12,
  "theme": "claude",
  "vim": true
}
```

### Good to know

- **It's plain JSON.** Comments and trailing commas don't parse, though `keybindings.json` allows comments.
- **Mayoi rewrites the file** in its own formatting soon after it starts, when you open it with ⌘, and when you
  change a preference from a menu, a button or zoom. It writes every key, defaults included, and drops any key it
  doesn't know.
- **Mayoi ignores a file that doesn't parse,** and says nothing. The preferences stay as they were until you fix it
  and save again.
- **Mayoi quietly corrects values out of range.** A `fontSize` of 40 becomes 28, and an empty `fontFamily` becomes
  `"monospace"`.
- **Older files still work.** Themes used to be appearances, so Mayoi reads `"appearance": "matrix"` or `"claude"`
  as that `theme`.

### From the command line

The `mayoi` command reads and changes the preferences itself, while Mayoi runs or not, as the [`mayoi`
command](FEATURES.md#the-mayoi-command) of the app does:

```sh
mayoi settings                         # every preference, its key and its value
mayoi settings get theme fontSize      # a value a line
mayoi settings set theme=claude fontSize=16
mayoi settings unset theme             # its value of a first launch again
mayoi settings set fontFeatures+=ss01  # one item more of a list
mayoi settings set 'aiSecretFiles-=*.pem'
mayoi settings set projectTabStyle.'<folder>'.label=MG
mayoi settings --folder set vim=true   # the current folder's own file
```

- **A value is JSON when it is JSON,** so `16`, `true` and `["calt=0"]` give a number, a switch and a list, and any
  other text is the text itself, as `theme=claude` and `fontFamily=Fira Code`, `""` being the empty one.
- **A list changes an item at a time with `+=` and `-=`,** so a long list needs no writing out: `fontFeatures+=calt=0`
  appends one that isn't there already, and `fontFeatures-=calt=0` takes one away, the last leaving no list.
- **A project's look on the rail is told a field at a time,** as `projectTabStyle.'<folder>'.label=MG`, or `.<folder>`
  for the whole of it, `{"label": "MG", "color": "cyan"}`. A field is `label` of up to two characters as you see
  them, or `color` of `red`, `green`, `yellow`, `blue`, `magenta` or `cyan`; a field left empty takes it away, and a
  look left with no field is the project's own. A folder with dots of its own needs no quotes, as
  `projectTabStyle.~/src/my.app.label`, and one told from the current folder or from `~` is the folder whole. An icon is no field here: it names a
  picture the app copied into its own folder, which the rail's menu chooses, so a look the command changes keeps the
  icon it has.
- **A value Mayoi has none of changes nothing,** and says what the preference takes instead: an unknown key, a value
  of the wrong type, a number out of its range or a choice that isn't one of its options exits with status 1.
- **Only the preference you change is written,** the others stay as the file has them, a key a line in the order of
  their names, and the folder is made when the file is new.
- **A Mayoi running reads the file again** and applies the change at once, as it does one you save in an editor, so
  the window and every other window change with it.
- **`--folder` (`-f`) acts on the current folder's own `.mayoi/settings.json`,** of the preferences a folder can
  choose, which `mayoi settings --folder` lists, and `get` prints `null` of one it doesn't choose. In a subfolder of a
  project it acts on the nearest `.mayoi/settings.json` up from it, the one the project reads.

### Folder settings

A folder can choose some preferences for itself in `.mayoi/settings.json`, which overrides yours in that folder's
window. **File → Open Folder Settings (JSON)** opens the file, and creates it if there is none. In the settings
window, choose the folder in the menu at the top right: it lists only the preferences a folder can set, and the arrow
beside one returns it to your setting.

A folder can set these: `autoSave`, `wordWrap`, `columnGuides`, `trimTrailingWhitespace`, `jsonlMode`, `editorDiagnostics`, `editorLineNumbers`, `searchFollowSymlinks`, `markdownMode`, `previewMermaid`, `previewMath`,
`terminalCopyOnSelect`, `diffHighlight`, `diffWhitespace`, `diffContext`, `diffCrossFiles`, `mergeAutoApply`,
`blame`, `aiModel`, `vim`, `vimCtrlKeys`, `formatOnSave`, `organizeImportsOnSave`, `fixAllOnSave` and `formatters`.

```json
{
  "vim": true,
  "wordWrap": true
}
```

- **Mayoi ignores the folder's other keys** and leaves them in the file as they are.
- **A change to one of these preferences goes to the folder's file** while the folder sets it. For example, with
  `vim` in the file, **View → Vim Mode** changes the folder's `vim`, not yours.
- **Saving the file applies it** to the folder's window at once, as does a checkout that changes it.
- **Remote folders have no settings of their own.** Folder settings don't sync, since they're part of the folder,
  which you can commit along with it.

## Files Mayoi keeps itself

`state.json`, `window-state.json` and `updater.json` are Mayoi's memory, not settings. Mayoi writes them as it runs,
so it overwrites any change you make to one while it's open. To start fresh, quit Mayoi and delete the file.

- **`state.json`** holds the open windows with their folders, columns and tabs, each tab with its caret, selection,
  scroll position and own word wrap. It also holds the folders open in the Explorer, the recent folders and the sessions
  Mayoi restores when one opens again, and each window's layout: its sidebar's view, whether it is open and its width,
  and its panel's height and, at a side, its width. Deleting it forgets all of that.
- **`window-state.json`** holds each window's position and size.
- **`updater.json`** holds your choices in the update window. See [Updates](FEATURES.md#updates).

Versions before 0.5.1 kept the windows and layout in `settings.json`. Mayoi moves them to `state.json` the first time
it starts.

## Settings sync

**Mayoi → Sign In…** (**Help → Sign In…** on Windows and Linux, or **Account: Sign In…** in the command palette) signs in to your account at [mon.sorrycc.dev](https://mon.sorrycc.dev).
Mayoi shows a code and opens it in the browser: sign in there with GitHub or Google, check that the page shows the same
code and approve it. The dialog counts down until the code expires.

What syncs:

- **`settings.json`**: every preference, except `scmRepositoryOpen` and `scmRemotes`, which remember Source Control's
  panels on each machine, `projectTabStyle`, kept by this machine's folders, `terminalShell`,
  `terminalShellArgs`, `terminalBackendHcPath` and `terminalBackendHcEnv`, which pick the program a terminal runs
  and may hold secrets, and `syncIgnored`. When two
  machines change different preferences, both changes stay. When they change the same one, the machine that syncs last
  wins.
- **`keybindings.json`**, as text, comments and all. When it changed on this machine and on another since they last
  synced, this machine's stays and the other's is saved beside it as `keybindings.sync-conflict.json`. A toast and the
  account's panel offer **Compare**, which opens the two side by side to merge by hand, and **Keep Mine**, which
  deletes the other's.

The windows, tabs and recent folders (`state.json`), window positions and update choices stay on each machine.

Settings and `keybindings.json` are stored on mon.sorrycc.dev as they are, without end-to-end encryption, so keep
tokens and other secrets out of them.

### The account's panel

Signed in, a cloud at the right of the status bar shows how settings sync is going: a check once it is up to date, a
spinner while it syncs, a crossed-out cloud when it couldn't reach the account, and a warning while a
`keybindings.sync-conflict.json` waits to be merged. Click it, or run **Account: Show Settings Sync**, for the
account's panel. The panel shows:

- who you are signed in as;
- when this machine last synced, or why it couldn't and when it tries again, with a button to sync now;
- a switch each for **Settings** and **Keyboard Shortcuts**, to keep them on this machine;
- **Manage Account**, which opens mon.sorrycc.dev, and **Sign Out**.

### Keeping settings on one machine

`syncIgnored` lists what stays on this machine, which the switches of the account's panel set too:

```jsonc
{
  // This laptop keeps its own font size and keyboard shortcuts.
  "syncIgnored": ["fontSize", "keybindings.json"]
}
```

An entry is the key of a preference, `"settings.json"` for every preference, or `"keybindings.json"` for the keyboard
shortcuts. What a machine keeps stays as it has it there, and the account keeps its own for the other machines. Take an
entry out, and the machine's value syncs from its next change. `syncIgnored` itself doesn't sync, so each machine has
its own.

### When it syncs

A change saves to the account about two seconds after you make it, whether from a menu or by saving the file. A change
made just before you quit saves as Mayoi quits, waiting three seconds at most. Mayoi fetches the account's changes as it
starts, as it comes to the front, and with **Sync Settings Now**. Without a connection, nothing is lost: Mayoi tries
again after 10 seconds, then waits longer each time, up to five minutes, and the next sync merges what changed.

The first time a machine signs in, a machine with Mayoi's default settings takes the account's, and an account with
none takes the machine's. When both have settings of their own, Mayoi asks once which to keep.

**Sign Out of Settings Sync…** asks first, then stops syncing and signs the machine out. The settings stay as they are
on the machine and in the account. Each machine signed in shows on your account page at mon.sorrycc.dev, where you can
sign one out or delete the settings saved there.

The sign-in is kept in the system's credential store: the Keychain on macOS, the Credential Manager on Windows, and the
Secret Service on Linux (GNOME Keyring, KWallet and others). On Linux without one, settings sync is not available.
Development builds (`mygo dev`, `go run`) keep it in `mon-token` beside settings.json instead, readable only by you, as
the Keychain would ask again after every rebuild.

## keybindings.json

**File → Open Keyboard Shortcuts (JSON)** opens `keybindings.json`, beside `settings.json`, in VS Code's format,
comments and all, so a VS Code or Cursor file can be pasted in. Saving it applies it in every window at once. A file that does not
parse is left alone until it does, and a key or a condition Mayoi can't read is named in a toast.

- **`key`** is a key, as `"cmd+1"`, or a chord, as `"ctrl+. g c"`. Its modifiers are `cmd`, `ctrl`, `alt` and `shift`.
  While a chord is waiting for its next key, the status bar shows its keys. A key it has no binding of does nothing and
  ends it, and Escape ends it too.
- **`command`** is a command of Mayoi's, by its id as `view.sidebar`, or VS Code's name for it, as
  `workbench.action.toggleSidebarVisibility`. A command named with a `-` first takes the key away from that command.
  `runCommands` runs its `commands` in order, each once the edits and the Git commands of the one before are done, and
  stops at an error. `vscode.open` opens the file of its `args`: an absolute path, one from `~`, or one in the folder.
  `type` types the `text` of its `args` in the editor or the terminal, and `workbench.action.terminal.sendSequence`
  sends it to the terminal. A command that `mayoi run` gives an argument after `=` takes it as its `args`, as
  `{ "key": "ctrl+. g n", "command": "file.openFolder", "args": "~/Projects/notes" }`. Pressing the key of a command
  Mayoi doesn't have says so.
- **`when`** is when it applies: `editorTextFocus`, `editorFocus`, `inputFocus`, `textInputFocus`,
  `filesExplorerFocus`, `terminalFocus`, `terminalHasBeenCreated`, `terminalIsOpen`, `sideBarVisible`,
  `editorHasSelection`, `editorHasMultipleSelections`, `isMac`, `isLinux` and `isWindows`, with `!`, `&&`, `||` and parentheses. Other names don't hold.

The keys of the file take the place of Mayoi's own: the menus drop a key the file binds, ⌘1 to ⌘9 and ⌃R let the file
have theirs, and the command palette shows the file's keys. The shortcuts apply in the editor, the terminal, the
Explorer, diffs, pictures, and the text fields of find, search, quick open and the commit message.

```json
[
  { "key": "ctrl+. s", "command": "editor.action.indentUsingSpaces" },
  { "key": "ctrl+. g p", "command": "git.push" },
  { "key": "d", "command": "deleteFile", "when": "filesExplorerFocus && !inputFocus" },
  { "key": "cmd+1", "command": "workbench.action.toggleSidebarVisibility" }
]
```

### Changing shortcuts

**File → Keyboard Shortcuts…** opens the settings window at its list of commands. Each command shows its keys and
where they come from: **Default** for Mayoi's own, **User** for `keybindings.json`'s, and **Removed** when the file
takes them away. **+1 more** means the file has further keys for the command, with a `when` or `args`.

- **Search** finds commands by name, id or keys. The keyboard button next to it finds them by keys you press.
- **Click a command**, or its pencil, and press its new keys: two for a chord. Enter saves, Escape cancels and
  Backspace starts over. If other commands have those keys, the dialog says which.
- **The minus** removes the command's keys, and **the arrow** gives it back Mayoi's own.

Mayoi writes each change to `keybindings.json` and applies it at once. It changes only the command's entries without
a `when` or `args`, and keeps the file's comments and order. New keys go at the end, with an entry that takes away
Mayoi's own, as VS Code writes them:

```json
{ "key": "cmd+s", "command": "-file.save" },
{ "key": "ctrl+k s", "command": "file.save" }
```

### Windows and Linux shortcuts

The shortcuts are macOS's with Ctrl for ⌘, and the hints show them so, but for those VS Code has others for:

| Command                                  | macOS      | Windows and Linux                                    |
| ---------------------------------------- | ---------- | ---------------------------------------------------- |
| Find Next, Find Previous                 | ⌘G, ⇧⌘G    | F3, Shift+F3                                         |
| Replace                                  | ⌥⌘F        | Ctrl+H                                               |
| Show the tab 1 to 8, the last            | ⌘1 to ⌘9   | Alt+1 to Alt+9                                       |
| Save All, Open Folder in New Window      | ⌥⌘S, ⌥⌘O   | none                                                 |
| Focus Next Column, Focus Previous Column | ⌥⌘→, ⌥⌘←   | none                                                 |
| Split Right, Split Down                  | ⌘\, none   | Ctrl+\, Ctrl+Shift+D                                 |
| New Column Right, New Column Below       | ⌘D, ⇧⌘D    | none                                                 |
| Add Next Occurrence                      | ⌃⌘G        | Ctrl+D                                               |
| Add Cursor Above, Add Cursor Below       | ⌥⌘↑, ⌥⌘↓   | Ctrl+Alt+Up, Ctrl+Alt+Down on Windows; none on Linux |
| Column Select Up, Down, Left, Right      | ⇧⌥⌘ arrows | Ctrl+Shift+Alt arrows on Windows; none on Linux      |

Ctrl with Alt is AltGr there, which types text, so no shortcut takes it: bind those commands in `keybindings.json`,
as `{ "key": "ctrl+k s", "command": "workbench.action.files.saveAll" }`. A file can tell the systems apart with
`isWindows`, `isLinux` and `isMac`. With the arrows, which AltGr types nothing with, Windows takes VS Code's Ctrl+Alt
keys to add cursors and select a column. Linux has none for them, as Xfce and older GNOME switch workspaces with Ctrl+Alt
and the arrows: bind your own, as `{ "key": "ctrl+shift+alt+down", "command": "cursorColumnSelectDown" }`.
### `diffWhitespace`

Controls which whitespace participates in diff comparison: `""` for exact,
`"eol"` to ignore line-end spaces and tabs, `"all"` to ignore whitespace,
or `"blank"` to also treat whitespace-only lines as blank. The filter changes
the diff display and navigation while file text and block actions keep using
the original lines.
