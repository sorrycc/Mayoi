# Changelog

The update window shows the section of the version it offers. Every release
needs a `## <version>` section here, or its build fails.

## Unreleased

- A big file that changed on disk since it was opened asks about its save: overwrite it, or take the file's text again.
- A big file can be saved to a new path, or again after its file was removed from the disk.
- Typing while a big file saves in the background no longer makes its next save fail.
- A file being written to keeps its text in the editor while it is read again, rather than show the loading view.
- Local files past half a gigabyte open in windows of an index of their lines, so their whole text is never held in memory.
- Closing a tab or switching project stops a whole-file read under way.
- A document too large for a language server is no longer sent to it whole on every change.
- Diffs pair each edited line with its old line, so a line inserted mid-change no longer shifts the rest.
- A big change splits into smaller ones that `]` `[`, the arrows and staging each take on their own.
- The diff toolbar names its Layout, Whitespace and Highlight choices, and counts differences when wide.
- **Highlight → Do Not Highlight** leaves changed lines untinted, keeping their marks and numbers.
- **Swap Sides** in the diff toolbar reverses a comparison of two files, buffers or commits.
- `F6` moves the caret to the other side of a comparison of two files while editing in the diff.
- The editor's **Compare With** menu compares the file with the clipboard, a branch or a revision.
- **Compare with Local** on a commit in a file's history compares that version with the file now.
- The Explorer compares two chosen files, or one with a file picked by **Select for Compare**.
- A file that changes on disk while it has unsaved edits shows a toast with **Compare**.
- Changed images show side by side, or swiped or onion-skinned from the toolbar's **Images** menu.
- **Apply → Resolve Simple Conflicts** in a merge merges conflicts whose sides change different words.
- The merge's **Compare Contents** compares Base, Ours, Theirs and the Result with each other.
- `mayoi -m local remote base result` merges files, so Mayoi can be `git mergetool`.
- `mayoi -w -d` waits for the diff to close, so Mayoi can be `git difftool`.
- New untitled documents become unmodified when emptied, so closing them no longer asks to save.
- Pasting JSON, XML, HTML, a shell script or Go into an empty plain-text document sets its language.
- A block of math whose line is just `=` or `-` renders again, as a matrix product's does.
- Math formulas with `\text{...}` outside the math font now render in the window's fonts.
- Snippets support `Tab` / `Shift+Tab` navigation and keep matching placeholders in sync.
- On macOS, custom shortcuts such as `Cmd+D` no longer block typing after they run.

## 0.23.8

- On Windows, `Ctrl+C` copies selected text in Git diffs.
- Code completions appear beside the caret while typing or with `⌃Space`.
- Completing a package or symbol also applies imports supplied by its language server.
- Language servers of a project stop when its last window or project tab closes, or its folder changes.

## 0.23.7

- Plugins can bring file icon themes in VS Code's format, such as Material Icon Theme.
- **View → Theme → File Icon Theme** gives files and folders a plugin's icons, or Mayoi's own.
- File icon themes show in the Explorer, tabs, Quick Open, breadcrumbs, Search and Source Control.
- `iconThemeAssociations` gives files and folders other icons of the file icon theme, by name or extension.
- Turning a plugin on or off in `settings.json` now updates its file icon and terminal themes at once.
- LSP: Enable `organizeImportsOnSave` to organize imports on manual saves.
- LSP: Enable `fixAllOnSave` to apply automatic fixes on manual saves.
- Jupyter notebooks (`.ipynb`) have a notebook icon in the Explorer and editor tabs.
- On Windows, SSH terminals reconnect in the same tab and keep earlier output if only the terminal drops.
- Plugin commands under `editor/context` now show in the editor's right-click menu.
- Fix symbol navigation opening duplicate tabs for Windows file paths with different casing.
- **One File at a Time** diffs remember your last **Show Full Files** choice.
- Fix rows of the GitHub checks popup growing taller and pushing others down on hover.
- Quick open and search in files now find untracked files that only your global git excludes file ignores.
- `terminalLinks` plugin commands get the clicked terminal's folder as `context.cwd` to resolve relative paths.
- The editor and terminal font pickers now show all available font families.
- **Only Show Monospaced Fonts** filters both pickers and keeps the selected family visible.
- Remote Windows hosts show why a folder can't be read instead of PowerShell progress XML.
- With Project Tabs, `Ctrl+R` and **File > Open Recent > More…** also list every open project.
- On Windows, opening a remote folder whose project tab hasn't been shown yet shows that tab, not a new one.
- A terminal's status pill goes away once the program that set it exits back to the shell.
- Fix the find arrows jumping to the previous match until the mouse moved, which felt laggy.

## 0.23.6

- Choose Mayoi's icon in **Settings → Appearance → App Icon**: its own, or the new Amber.
- The icon chosen shows at once and on each launch: in the Dock on macOS, on windows and the taskbar elsewhere.
- Hover over underlined code to read and copy diagnostics alongside symbol documentation.
- Fix typing or pasting into the previous file after switching files in an editable diff.
- Fix staged deletions offering to edit a later file in the diff.
- Fix shortcut chords inserting their keys into editable diff text.
- Fix typing becoming unavailable after selecting or deleting all text in an editable diff.
- Double-clicks select words and triple-clicks select lines in editable diffs; dragging extends by each.
- Fix a bug blocking typing in files after the first with **Layout → One File at a Time**.
- Enable `diffEditMode` to edit local **Changes** and **Untracked** diffs directly.
- The **Edit** button toggles only this diff file; **Edit on Click** means no typing caret is placed yet.
- **Toggle Line Comment** wraps JSX children in `{/* ... */}`, so React leaves them out of the page.
- On Windows, `F12` and `Ctrl`-click now open definitions in WSL folders and on Linux SSH hosts.
- On Windows, language server errors and warnings now show in WSL folders and on Linux SSH hosts.
- Click the language in the status bar, or run `Change Language…`, to pick how a file or untitled tab is highlighted.
- The language box opens on the current choice and offers **Auto Detect** to go back to the file name's language.
- A chosen language moves the file to that language's server and drops the old server's problems.
- A chosen language comes back with its tab after a restart; **Save As** goes back to Auto Detect.
- **Git → Open File History** lists the commits that changed a file, each opening at that file.
- A commit opened from a history shows only the files of its paths; **Only Selected Paths** in the diff shows the rest.
- `diffHistoryOnly` turns that off, so the commit opens with every file of it.
- **Open Folder History** lists the commits that changed anything under a folder.
- **Open History** on several rows chosen in the Explorer lists the commits of any of them.
- The chip of a history of several paths lists them when the pointer rests on it.
- **Remote SSH** connects to Windows hosts running OpenSSH Server, through the PowerShell Windows comes with.
- A Windows host's files, Git, search and language servers work as on Linux, and its terminals open PowerShell.
- On a Windows host, `/` lists its drives and the folder box takes `C:\Users\me` as you type it.
- A host that runs neither `sh` nor PowerShell now says why it can't connect, instead of "not connected".
- Such a host is no longer retried forever; **Reconnect** tries it again.
- A plugin theme can ship light and dark palettes under one entry with `darkPath`, following **Appearance**.
- Set `columnGuides` to show vertical guides at chosen columns in the editor.
- In a folder's settings, **Edit in settings.json** opens that folder's `.mayoi/settings.json`, not yours.

## 0.23.5

- Switching between Live Preview and Reading View keeps the same passage in view, without a jump.
- Language servers that watch files pick up local workspace changes without reopening the folder.
- Rename a file or folder right in its explorer row, as in VS Code, instead of in a dialog.
- On macOS, `Enter` on a chosen file or folder renames it; `F2` does on every system.
- On macOS, `⌘↓` keeps the chosen file open in a tab, as `Enter` did before.
- **Rename…** in the explorer's menu and **Rename File** in the command palette edit the name in place too.
- `Escape` keeps the old name; clicking elsewhere keeps the new one, and a taken name shows why below.
- The title of the Rename, New File and New Folder dialogs no longer wraps beside a long path.
- **Toggle Line Comment** (`⌘/`) now works in JSON, GraphQL, Less and `.gitignore` files.
- In CSS, HTML, XML and Markdown, **Toggle Line Comment** wraps each line in `/* */` or `<!-- -->`.
- In Vue and Svelte files it comments a line as its script, style or markup part expects.

## 0.23.4

- **Settings → Terminal → Match Claude Code to Mayoi Theme** gives Claude Code on this Mac Mayoi's colors.
- Turning it off gives Claude Code back its earlier theme; a theme you pick with `/theme` takes over.
- Symbolic links to files and folders show a link mark after their name in the explorer.
- Changed files that are symbolic links show the same mark in the **Source Control** changes list.
- A tab dragged to another project's square no longer gets lost on its way over that project's files.
- Find in Files follows directory symlinks in local projects.

## 0.23.3

- Opening a folder with `mayoi <folder>` brings its project window to the front.
- Clicking a file's “Could not read” page or **Try Again** now makes that tab the active one.
- In Live Preview, `Up` from a heading now moves to the line above instead of staying on the heading.
- **Sessions** no longer lists Pi subagent sessions such as `general-purpose#3c8c2fa2`; Pi forks still show.
- **Download** and **Upload** of remote files and folders now work on Windows and in WSL.
- Dragging a file in the explorer no longer stops when you scroll with the wheel.
- Plugins can compare two open buffers, including unsaved tabs, in the native Diff view.
- Buffer comparisons follow edits and keep the last text when a source tab closes.
- Edit either live source directly in a buffer comparison, including unsaved tabs.
- Plugins can supply syntax rules for their languages.
- Plugins can change a document's language without editing its text.
- Plugins can open reusable text output beside its source document.
- Plugin output stays to the right of its source when columns are stacked.
- Plugin text output uses plain text when its language is not recognized.
- Plugins can show clickable actions above source lines, with stale actions removed on edits or reload.
- Plugin text output can target its source window and display JSON with syntax highlighting.
- Plugins keep targeting their source documents when you switch windows.
- Plugins can read a document's text and version together and track untitled documents closing.
- Plugin tab actions receive the tab you chose, including unsaved buffers.
- Right-click a local branch in Source Control and choose **Pull Branch** to update it in place.
- Pulling an inactive branch uses its upstream even if another fetch runs at the same time.
- Local branches checked out in another worktree show a worktree icon and a folder tooltip.
- Hover over a worktree branch to open its checkout in a new window.
- Branches behind their upstream are highlighted and show a pull shortcut on hover.
- Branches ahead of their upstream are highlighted and show a push shortcut on hover.
- Branches ahead or behind their upstream show both commit counts, including zero.
- Click the file's name in the breadcrumbs to list the file's symbols, in its own order.
