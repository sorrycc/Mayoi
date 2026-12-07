package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/bg"
	"mayoi/internal/git"
	"mayoi/internal/highlight"
	"mayoi/internal/keymap"
	"mayoi/internal/mon"
	"mayoi/internal/remote"
	"mayoi/internal/settings"
	"mayoi/internal/workspace"
	"mayoi/locales"
)

// remoteIndexEvery is the least time between two listings of the files of
// a remote folder.
const remoteIndexEvery = 30 * time.Second

// host is what the app asks of the desktop: native dialogs and the trash.
// Its functions return at once and call back on the main thread.
type host interface {
	openFolder(done func(path string))
	// saveAs asks where to save a file, calling done with "" when the
	// person puts it off.
	saveAs(name string, done func(path string))
	// confirmClose asks whether to save a changed document before closing
	// it: 0 saves, 1 discards the changes, 2 keeps it open.
	confirmClose(name string, done func(choice int))
	trash(path string) error
	reveal(path string)
	// copyFiles puts files on the clipboard, as the Finder copies them,
	// and clipboardFiles are the local files the clipboard has.
	copyFiles(paths []string) error
	clipboardFiles() []string
	// clipboardImage is the image the clipboard has, as PNG, or nil, and
	// copyImage puts a PNG on it.
	clipboardImage() []byte
	copyImage(png []byte) error
	// exportAs asks where to save a file of the type of ext, at path
	// first.
	exportAs(path, ext string, done func(path string))
	// choosePaths asks in the native dialog for files, or for a folder
	// when folders is set, starting in dir.
	choosePaths(title, button, dir string, folders bool, done func(paths []string))
	setTitle(title string)
	closeWindow()
	// setTheme gives the windows a theme and an appearance of the
	// settings.
	setTheme(theme, appearance string)
	// setLocale shows the windows in the language of tag, or of the
	// system for "".
	setLocale(tag string)
	// focused is whether the window is the one the keys go to, of the
	// app in front.
	focused() bool
	// notify shows a notification of the system, which a click brings
	// the window to the front for, then runs onClick on its app.
	notify(title, body string, onClick func())
	// showFolder brings the other window that has dir open to the front,
	// and reports whether there is one.
	showFolder(dir string) bool
	// newWindow opens dir in a window of its own, or brings the one that
	// has it open to the front.
	newWindow(dir string)
	// newBlankWindow opens a window that shows nothing.
	newBlankWindow()
	// openFolders opens folders as `mayoi <dir>` does: a window that
	// shows nothing takes one, as may this one.
	openFolders(dirs []string)
	// recentChanged shows the recent folders anew, in the menus, once
	// they change.
	recentChanged()
	menuChanged()
	// showSettings opens the settings window, or brings it to the front,
	// at section, a category of the preferences or "shortcuts", and at
	// the preference of key when it is not "", for the window's folder.
	showSettings(section, key string)
	// redrawWindows draws every window with the current font and zoom.
	redrawWindows()
	// quitApp quits Mayoi as Cmd+Q does, asking first in this window
	// while confirmBeforeQuit is on.
	quitApp()
	// installCLI and uninstallCLI put the mayoi command on the shell's
	// path, and take it away, saying how it went.
	installCLI()
	uninstallCLI()
	// addContextMenu and removeContextMenu put "Open with Mayoi" in
	// Explorer's right-click menu on Windows, and take it away, saying how
	// it went.
	addContextMenu()
	removeContextMenu()
	// account is the name of the person settings sync syncs for, "" when
	// signed out. signIn signs in, showing the code to approve in the
	// window, signOut signs out, and syncNow syncs at once.
	account() string
	signIn()
	signOut()
	syncNow()
	// syncInfo is how settings sync is, and syncPicture the person's
	// picture, nil until it is fetched. syncConflictResolved says the
	// account's keybindings.json kept beside this machine's may be gone.
	syncInfo() syncInfo
	syncPicture() *ui.Bitmap
	syncConflictResolved()
	// ai is a client of Mon's AI gateway, as the account signed in, nil
	// while signed out. aiSignedOut says Mon refused its token: the
	// account was signed out elsewhere.
	ai() *mon.Client
	aiSignedOut()
	// update is the new version of Mayoi a check found, "" when there is
	// none, and installUpdate opens the update window to install it.
	update() string
	installUpdate()
	// With project tabs, stepProject shows the project by steps along the
	// rail, showProject the one at i, the last for -1, and closeProject
	// closes the window's, as the window closes when it is its only one.
	// projectTabsChanged gathers the windows into one, or parts them, as
	// the settings now have it.
	stepProject(by int)
	showProject(i int)
	closeProject()
	projectTabsChanged()
	// otherProjects are the other projects of the window's rail, which a
	// tab moves to; projectOf is the one of them that has a tab, nil for
	// none; carryTab moves a tab of this project to another, or copies
	// it, and shows that project.
	otherProjects() []*app
	// railProjects are the projects of the window's rail in its order,
	// this one among them.
	railProjects() []*app
	projectOf(t *colTab) *app
	carryTab(t *colTab, to *app, copy bool)
	// everyProject are the projects of every window, this one among
	// them, and showApp shows the project to in its window, in front.
	everyProject() []*app
	showApp(to *app)
	// nativeDrags reports whether a drag can leave the app as a system
	// drag other apps read. The headless test host has no system
	// pasteboard, and says no, which keeps drags in-process value drags
	// there.
	nativeDrags() bool
	// shown reports whether the project is the one its window shows, and
	// the window is on screen, not minimized nor hidden.
	shown() bool
}

// app is the state of a window of Mayoi.
type app struct {
	host     host
	settings *settings.Settings
	// folderPrefs is what the folder chooses of the preferences, nil
	// without a folder.
	folderPrefs *folderPrefs
	// window is what the settings keep of this window.
	window *settings.Window

	pal *palette
	// fade is the window's way from one palette to another, as the
	// theme or the appearance changes.
	fade     paletteFade
	font     codeFont
	services *services
	// keyPlaces are the elements that take keys, by where they are
	// (takeKeys); keyFocusExtra is where they are while none of them has
	// the keyboard, as a cell of Live Preview taking them says.
	keyPlaces     map[ui.Element]keyPlace
	keyFocusExtra keyPlace
	// diffScratch is what painting the lines of a diff fills, kept from
	// line to line.
	diffScratch diffLineScratch
	// vimReg is what vim mode put on the clipboard last, which tells
	// whether a paste of the same text pastes lines.
	vimReg vimRegister
	// vimLine is vim mode's command line, vimSearch the pattern searched
	// last, vimHist the searches and the commands typed, and vimMsg what
	// a command said.
	vimLine   vimLine
	vimSearch vimSearch
	vimHist   [2][]string
	vimMsg    vimMessage
	vimCount  vimCounted
	// vimRegs are vim mode's registers but the unnamed one, which is the
	// clipboard. vimRec is the register recorded into, 0 while none is,
	// and vimRecKeys the keys typed since; vimPlayed is the register played
	// last, which @@ plays again. vimPlaying is set while keys play, as
	// many deep as registers play registers, and vimBudget is how many more
	// they may type. vimFailed is set as a command fails, which ends the
	// keys playing.
	vimRegs    map[rune]vimRegister
	vimRec     rune
	vimRecKeys []rune
	vimPlayed  rune
	vimPlaying int
	vimBudget  int
	vimFailed  bool
	// vimLastEx is the command run last after :, which @: runs again, and
	// vimLastSub what followed :s, which & does again. vimGlobalOn is set
	// while :g runs its command.
	vimLastEx   string
	vimLastSub  string
	vimGlobalOn bool

	// queue holds the functions other goroutines post for the main thread,
	// which the next frame runs.
	mu    sync.Mutex
	queue []func()

	root string
	tree *workspace.Tree
	// conn is the connection to the host of a remote folder, nil for one
	// of this machine, link how it goes as last seen, and connUnsub stops
	// following it.
	conn      *remote.Conn
	link      link
	connUnsub func()
	// indexed is when the files of a remote folder were last listed,
	// which is done again at most every remoteIndexEvery.
	indexed  time.Time
	files    outlineState[string]
	explorer explorerTree
	// crumbs is the box a folder of the breadcrumbs opens.
	crumbs  crumbsPicker
	fileRow int
	// explorerSel are the files and folders Shift and Cmd choose with the
	// row chosen, by their paths, none while it is chosen alone;
	// explorerAnchor is the one Shift chooses from.
	explorerSel    keySet[string]
	explorerAnchor string
	// filesView is the explorer's list, which focusFiles has take the
	// keyboard as it next shows.
	filesView  ui.Element
	focusFiles bool
	// filesMenuBelow is set while the menu of the space below the files
	// shows: chosen, its item runs wherever the pointer went to choose it.
	filesMenuBelow bool
	// treeSynced is the document the tree last followed, selectInTree the
	// file it should choose once its row shows.
	treeSynced, selectInTree string
	// treeRename is the row of the explorer whose name is being edited.
	treeRename   *treeRename
	git          gitState
	gitClock     func() time.Time // nil uses real time; tests use the frame clock
	repositories repositoryState
	commitTools  commitTools
	// compareSelected is the file the Explorer's Select for Compare chose,
	// which Compare with Selected compares another with.
	compareSelected string
	scm             scmState

	// treeOpening follows the folders of the tree as they open.
	treeOpening treeOpening

	// ignored is what Git ignores in the workspace, which the tree shows
	// faint.
	ignored     map[string]bool
	ignoredRead bg.Refresher[folderKey]

	// index is the workspace's files, for quick open, which indexRead
	// lists again when they may have changed.
	index     []string
	recent    []string // the files shown last, latest first
	indexRead bg.Refresher[folderKey]
	// wikiSug is the box of suggestions of a wiki link being typed.
	wikiSug wikiSuggest
	// opening is set while a file opens as a preview tab.
	opening bool
	// openingText is set while a file opens for its text — a search
	// match, a line to go to, an edit to make — so openFileIn does not
	// preview it as markdownPreview says.
	openingText bool

	// docs are the documents open, each in a tab or several; cols the
	// columns of the editor area, and col the one that has the keyboard,
	// or had it last, which commands are for.
	docs        []*document
	localReads  int
	localRead   localReader
	localStuck  time.Duration // 0 is localReadStuck
	loadsClosed bool
	cols        []*column
	// layout is how the columns are laid out, side by side and one above
	// another; cols are its columns as they read.
	layout   *tile
	nextTile int
	col      int
	// keysCol is the column the keyboard was in as the frame before
	// began, -1 when it was in none.
	keysCol int
	// findCol is the column the find widget shows in, the one with the
	// keyboard as the frame's columns began: a click on another's tab as
	// they draw moves col, and the widget's input binds one control.
	findCol *column
	// keptTabs is keepEditors' list of the tabs it keeps, reused.
	keptTabs []*colTab
	// findPreview is the Markdown preview find last looked in, which
	// shows its matches while find is open.
	findPreview *markdownPreview
	// review is the comments on lines of the changes, to send to an agent.
	review review
	// fileCol caches the last unlocked column used for files. Removal clears
	// it; column and activate refresh it. Use fileColumn to resolve a live,
	// unlocked target before opening files, including during restoration.
	fileCol        *column
	nextID         int
	pluginWindowID uint64
	nextPluginCall uint64
	pluginCalls    map[uint64]func()
	nextTab        int
	nextCol        int
	untitled       int
	// closed are the tabs closed, the last last, which ⇧⌘T opens again.
	closed []closedTab
	// shownDoc is the document the column with the keyboard showed last
	// frame, which saves itself once it shows another.
	shownDoc *document

	// terms are the terminals, those of the panel and those in tabs, and
	// panelTerm the one the panel shows.
	terms     []*session
	panelTerm *session
	nextTerm  int
	// panelScroll measures whether the terminal chips need a scroll bar;
	// panelLayout requests a follow-up frame when their available room or
	// titles change, so the header can use the freshly measured overflow.
	panelScroll scrollState
	panelLayout panelHeaderLayout
	// termTheme is the theme of the settings the terminals have the colors
	// of, and termGen the plugins' generation then, as a plugin's theme
	// may change under its name.
	termTheme string
	termGen   uint64
	// termFont is the font the terminals have.
	termFont terminal.Font
	// termCopy is whether the terminals copy what is selected.
	termCopy bool
	// hcListed is what hc ls printed last, and when (hcList).
	hcListed struct {
		out []byte
		at  time.Time
	}
	// transfers are the copies to and from hosts running.
	transfers []*transfer

	panelMax bool        // the panel takes the editor's room
	rain     rainState   // The Matrix's, behind the welcome page
	mascot   mascotState // the theme's character, Claude's or Qoder's
	toldAt   time.Time   // when a toast last told what a command did
	spin     spinState   // Claude's spinner, while Git works
	// blurred is set while the window has not the keyboard.
	blurred bool
	// frame counts the frames, and frameAt is when the last started: a
	// frame may build the view several times.
	frame   int
	frameAt time.Time
	// keyedAt is when a key last ran a binding, for keyedOpen.
	keyedAt time.Time
	// builds counts the builds of the view.
	builds int
	// dragging is set while a tab is dragged, as the frame before found.
	dragging, dragNow bool
	// rootMoveOver is set while a file or a folder of the explorer that
	// would move into the workspace is over the space below its rows;
	// moving holds those moving to a host, until it answers.
	rootMoveOver bool
	// dragEls are the rows being dragged, which a drag going on is told
	// by (dragValue).
	dragEls map[ui.Element]bool
	// explorerAt is the frame the rows of the explorer were worked out
	// for (explorerFrame), and explorerWasCompact whether the rows before
	// had chains; rowClicked is set as a row of it takes a click, which
	// the list then does not.
	explorerAt         uint64
	explorerAtSet      bool
	explorerWasCompact bool
	rowClicked         bool
	moving             map[string]bool
	// carried is a tab of another project dragged in over the rail, until
	// the drag ends: the frame clears it once nothing here sees the drag,
	// dragSeen, any more. copyDrop says Alt is held, which copies a tab
	// dropped from another project rather than moves it.
	carried  *colTab
	dragSeen bool
	copyDrop bool
	// middle is the tab a middle press is on, until it is let go of: the
	// press closes it rather than shows it.
	middle *colTab

	// viewedW is how wide the mark of a pull request's file viewed is in
	// its header, with the gap before the counts, as measured last.
	viewedW float32

	quick      quickOpen
	palette    []paletteEntry    // the commands of the command palette, made as it first opens
	waits      []docWait         // the mayoi --wait commands waiting for documents to close
	hints      map[string]string // the keys of the commands, as tooltips show them
	branches   branchPicker      // the box that switches branches
	stashes    stashPicker       // the box of the stashes
	prs        prPicker          // the box of the pull requests
	checks     checksPicker      // the box of the checks of the pull request
	worktrees  worktreePicker    // the box that switches worktrees
	recents    recentPicker      // the box of the recent folders
	pluginPick pluginPicker      // the box of a plugin's window.pick
	themes     themePicker       // the box of the color themes
	remotePick remotePicker      // the box that connects to a host
	conflicts  conflictsList     // the box of the files in conflict
	// pluginSeen is what the plugins were last told of the documents:
	// each one's version, and the editor in front.
	pluginSeen pluginSeen
	// viewStates are the folders open and the row chosen in each plugin
	// view the sidebar showed, by view id: this window's own.
	viewStates map[string]*pluginView
	hover      *hoverCard   // the card Show Hover shows
	rest       pointerHover // the name the pointer rests on in an editor, for its card
	nav        navHistory   // where Go Back and Go Forward go
	defAsked   int          // the last language server jump, whose answer alone goes
	hoverAsked int          // the Show Hover last asked, as defAsked
	restAsked  int          // the hover the pointer last asked for, apart: it never drops Show Hover's
	find       findState
	inFiles    searchState // search in the files, of the sidebar
	sessions   sessionsState
	github     githubPanel
	prompt     *prompt
	confirm    *confirm
	asks       []*confirm // the questions asked in the background, waiting their turn
	signin     *signin
	diagram    *diagramOverlay // a preview's diagram shown over the window
	completion completionSuggest
	// picksOpened counts the pickers opened, Quick Open's and the plugins':
	// an answer asked for before one opened does not take its place.
	picksOpened int
	// syncOpen shows the account's panel above its part of the status
	// bar, and tickAt is when a countdown shown repaints next.
	syncOpen bool
	tickAt   time.Time

	errors []string // to show as toasts
	// fails counts the errors shown, which stop the commands of
	// runCommands.
	fails   int
	notes   []note // what went well, to show as toasts
	title   string
	focus   pane
	started bool
	// keys are the shortcuts of keybindings.json, nil for none; chord the
	// strokes of a chord of them typed so far. keyFocus is the place the
	// keyboard is in as the view was built, placeNone where the window
	// takes their keys, and keyTerm the terminal that took a key last.
	keys        *keymap.Map
	chord       []keymap.Stroke
	keyFocus    keyPlace
	cutInEditor bool
	// copyAll is whether the editor with the keyboard has several
	// selections, which the Edit menu's Copy copies.
	copyAll bool
	keyTerm *session
	// held is the key the keymap took last, until it is let go of.
	held *ui.Key
	// chain are the commands of runCommands still to run, which stop at
	// an error once fails passes chainFails.
	chain      []chainStep
	chainFails int
	// kept is the session the window had before its documents closed as it
	// closes, which it keeps for its next start, nil until then.
	kept *settings.Session
	// rail builds the rail of project tabs left of the sidebar, nil for
	// none.
	rail func()
	// shared is the sidebar this project last shared with the others,
	// once it has (sharedSeen).
	shared     sidebarShare
	sharedSeen bool
	// alert is what a terminal of the project last asked attention for,
	// by its bell, a notification or work that finished or failed, until
	// the project shows: the rail marks its square, in the color of
	// alertState, the state of that work, StatusIdle for a bell or a
	// notification, and alertAt when work set it, for the flash its dot
	// sends out.
	alert      string
	alertState terminal.StatusState
	alertAt    time.Time
	// workDone is how far along the project's work last said it was, from
	// 0 to 1, or -1, for its square's ring to keep as it fades out.
	workDone float32
}

type pane int

const (
	paneNone pane = iota
	paneFiles
	paneEditor   // a column: its editor, or its terminal
	paneTerminal // the panel
)

func newApp(h host, s *settings.Settings, w *settings.Window) *app {
	a := &app{host: h, settings: s, window: w, fileRow: -1}
	setHCConfig(s.Prefs)
	w.Normalize(settings.DefaultLayout)
	a.scm.row, a.inFiles.row = -1, -1
	a.files.List.Selected = &a.fileRow
	a.cols = []*column{a.newColumn()}
	a.layout = a.rowOf(a.cols)
	return a
}

// post runs fn on the main thread before the next frame. Safe from any
// goroutine.
func (a *app) post(fn func()) {
	a.mu.Lock()
	a.queue = append(a.queue, fn)
	a.mu.Unlock()
	requestFrame()
}

// setServices has the app use the services of the window of c, which
// shows it now.
func (a *app) setServices(c *ui.Context) {
	a.mu.Lock()
	a.services = &services{c}
	a.mu.Unlock()
}

// park keeps the place of the editors shown as the project goes out of
// sight behind another of the window, which it gets back as it shows
// again, as a tab does: their text areas are built anew then.
func (a *app) park() {
	if !a.started {
		return
	}
	for _, col := range a.cols {
		for _, t := range col.tabs {
			if t.ed != nil {
				a.hideEditor(t.ed)
				t.ed.areaCol = nil
			}
		}
	}
	a.rememberTabs()
	a.blurred = true
}

// invalidate draws a new frame, as when the highlighter has new tokens.
// Safe from any goroutine.
func (a *app) invalidate() { requestFrame() }

// drain runs the functions posted since the last frame.
func (a *app) drain() {
	for {
		a.mu.Lock()
		q := a.queue
		a.queue = nil
		a.mu.Unlock()
		if len(q) == 0 {
			return
		}
		for _, fn := range q {
			fn()
		}
	}
}

func (a *app) fail(format string, args ...any) {
	a.errors = append(a.errors, fmt.Sprintf(format, args...))
	a.fails++
}

// note is a toast of what a command did, with a button of label that runs
// action, as Undo, when action is set.
type note struct {
	message, label string
	action         func()
}

// tell shows a toast of what a command did.
func (a *app) tell(n note) { a.notes = append(a.notes, n) }

// start restores the window's last session: its folder and the files it
// had open.
func (a *app) start() {
	w := a.window
	// Restoring the tabs remembers them, and the panel's terminals with
	// them, which are not restored yet: keep those to attach to.
	terms, shown := slices.Clone(w.PanelTerms), w.PanelTerm
	if w.Folder != "" {
		// A remote folder opens at once, as its host connects.
		if remote.Is(w.Folder) {
			a.openFolder(w.Folder)
		} else if info, err := os.Stat(w.Folder); err == nil && info.IsDir() {
			a.openFolder(w.Folder)
		}
	}
	a.restoreTabs()
	if !a.restorePanel(terms, shown) && w.TerminalOpen && w.PanelOpen && a.root != "" {
		a.newTerminal()
	}
}

// openFolder makes dir the workspace.
func (a *app) openFolder(dir string) {
	// remote.Clean keeps /ssh: and /wsl: as slash paths. filepath.Clean
	// on Windows rewrites them with backslashes.
	dir = remote.Clean(dir)
	if a.tree != nil {
		a.tree.Close()
	}
	if a.root != dir {
		a.closed = nil
	}
	a.root = dir
	a.attachRemote(dir)
	a.loadFolderPrefs(dir)
	a.tree = workspace.NewTree(dir, a.post)
	a.tree.OnChange = a.diskChanged
	a.tree.IsOpen = a.explorerDirVisible
	a.tree.Load(dir)
	a.files = outlineState[string]{Indent: treeStep}
	a.explorer = explorerTree{}
	a.fileRow = -1
	a.clearExplorerSelection()
	a.files.List.Selected = &a.fileRow
	a.index, a.ignored = nil, nil
	a.indexRead.Invalidate()
	a.ignoredRead.Invalidate()
	a.resetRepositories()
	a.git = gitState{}
	a.resetSearch()
	a.window.Folder = dir
	a.settings.AddRecent(dir)
	a.host.recentChanged()
	for _, d := range a.docs {
		a.tree.Watch(d.path)
	}
	for _, v := range a.imageViewers() {
		a.tree.Watch(v.path)
	}
	a.settings.Changed()
}

// folder is the window's folder, also before the window starts and
// opens it.
func (a *app) folder() string {
	if a.root != "" || a.window.Folder == "" {
		return a.root
	}
	// As openFolder has it: a remote folder keeps its slashes on Windows.
	return remote.Clean(a.window.Folder)
}

// blank reports whether the window shows nothing: no folder, no tabs and
// no terminal, also before it starts.
func (a *app) blank() bool {
	if a.folder() != "" || len(a.docs) > 0 || len(a.terms) > 0 {
		return false
	}
	for _, cs := range a.window.Columns {
		if len(cs.Tabs) > 0 {
			return false
		}
	}
	return true
}

// closeFolder closes the workspace, once its documents are closed,
// keeping its session for when it opens again.
func (a *app) closeFolder() {
	ses, root := a.session(), a.root
	a.closeAll(func() {
		a.stash(ses)
		a.window.Expanded = nil
		if a.tree != nil {
			a.tree.Close()
		}
		a.detachRemote()
		a.dropFolderPrefs()
		a.resetRepositories()
		a.root, a.tree, a.index, a.git = "", nil, nil, gitState{}
		a.resetSearch()
		a.closed, a.recent = nil, nil
		a.window.Folder = ""
		a.settings.Changed()
		releaseServers(root)
	}, nil)
}

// saveDoc saves a document, asking where an untitled one goes.
func (a *app) saveDoc(d *document, then func()) { a.saveDocElse(d, then, nil) }

// saveDocElse saves a document as saveDoc does, then calls then, or
// cancelled when it was not saved: no path chosen, or the save failed.
func (a *app) saveDocElse(d *document, then, cancelled func()) {
	stop := func() {
		if cancelled != nil {
			cancelled()
		}
	}
	if d.path == "" {
		a.askSavePath(d.name(), func(path string) {
			if path == "" {
				stop()
				return
			}
			a.dropKept(d)
			d.path, d.markdown = path, false
			d.language, d.languageOwner, d.lexerOwner = "", "", nil
			d.hl.Close()
			d.hl = highlight.New(highlight.Lexer(path), a.invalidate)
			a.saveDocElse(d, then, cancelled)
			if a.tree != nil {
				a.tree.Watch(path)
			}
		})
		return
	}
	saved := func() {
		d.diskGone, d.autoSave.failed = false, false
		a.repositoryForPath(d.path).git.statusRead.Invalidate()
		a.rememberTabs()
		if then != nil {
			then()
		}
	}
	failed := func(err error) {
		if !errors.Is(err, errNotSaved) {
			a.fail("%s", locales.FailSave(d.name(), err.Error()))
		}
		stop()
	}
	// Saved by hand, a file that changed on its host asks again, unless
	// its question is still waiting for an answer, as a save waits on it.
	asked := d.sync == syncConflict && len(d.waiters) > 0
	// Save actions and formatting share one bounded preparation before writing.
	a.requestSave(d, saveWaiter{done: saved, failed: failed, format: a.formatsOnSave(d), actions: len(a.saveActions(d)) > 0})
	if d.sync == syncConflict && !asked {
		a.saveConflict(d)
	}
}

// formatOnSaveLimit bounds save actions and formatting before writing the current text.
const formatOnSaveLimit = 1500 * time.Millisecond

// docEditor is an editor of a document, preferring the active view, nil for none.
func (a *app) docEditor(d *document) *editor {
	if ed := a.activeDiffEditor(); ed != nil && ed.document == d {
		return ed
	}
	if t := a.activeTab(); t != nil && t.ed != nil && t.ed.document == d {
		return t.ed
	}
	for _, col := range a.cols {
		for _, t := range col.tabs {
			if t.ed != nil && t.ed.document == d {
				return t.ed
			}
			if t.diff == nil {
				continue
			}
			for _, e := range t.diff.edits {
				if e.doc == d {
					return e.ed
				}
			}
		}
	}
	return nil
}

func (a *app) saveActive() {
	t := a.activeTab()
	if t != nil {
		// Saving keeps a preview tab, changed or not.
		a.keepTab(t)
	}
	if t != nil && t.merge != nil {
		a.saveMerge(t.merge)
		return
	}
	if d := a.activeDiffEditor(); d != nil {
		a.saveDoc(d.document, nil)
		return
	}
	if d := a.activeEditor(); d != nil {
		a.saveDoc(d.document, nil)
	}
}

func (a *app) saveActiveAs() {
	ed := a.activeEditor()
	if ed == nil {
		return
	}
	d := ed.document
	a.askSavePath(d.name(), func(path string) { a.saveDocAs(d, path) })
}

// saveDocAs saves a document to path, which it is the file of from then.
func (a *app) saveDocAs(d *document, path string) {
	if path == "" {
		return
	}
	d.path, d.markdown = path, false
	d.language, d.languageOwner, d.lexerOwner = "", "", nil
	d.hl.Close()
	d.hl = highlight.New(highlight.Lexer(path), a.invalidate)
	a.saveDoc(d, nil)
}

func (a *app) saveAll() {
	for _, d := range a.docs {
		if d.dirty() {
			a.saveDoc(d, nil)
		}
	}
}

// diskChanged follows files changed on disk: an open document without
// changes of its own shows the file's new text.
func (a *app) diskChanged(changed, removed []string) {
	for _, path := range append(slices.Clone(changed), removed...) {
		if filepath.Base(path) == ".gitmodules" || a.git.repo == nil && a.mayHoldWorkTree(path) {
			a.repositories.scan.Invalidate()
		}
	}
	a.indexRead.Invalidate()
	a.ignoredRead.Invalidate()
	// A note made or removed may be one a wiki link names: the previews
	// find their links again.
	if wikiFilesChanged(changed, removed) {
		for _, d := range a.docs {
			if d.live != nil && d.live.cache.arrived != nil {
				d.live.cache.arrived()
			}
		}
		for _, v := range a.imageViewers() {
			if v.markdown != nil && v.markdown.cache.arrived != nil {
				v.markdown.cache.arrived()
			}
		}
	}
	a.diffsOnDisk(append(changed, removed...))
	a.searchAgain(append(changed, removed...))
	// An image shows the file's new picture, or that it is gone.
	for _, v := range a.imageViewers() {
		switch {
		case slices.Contains(changed, v.path):
			v.diskGone = false
			a.loadImage(v)
		case slices.Contains(removed, v.path):
			// A remote tree reports only what it found gone.
			if _, err := os.Stat(v.path); err != nil || remote.Is(v.path) {
				v.diskGone = true
			}
		}
	}
	for _, p := range changed {
		i := a.docIndex(p)
		if i < 0 {
			continue
		}
		d := a.docs[i]
		d.diskGone = false
		if d.dirty() && !d.unread() && !d.diskTold && a.mergeTab(d.path) == nil {
			// Once until it is saved or read again: what changed it may
			// write it again and again.
			d.diskTold = true
			a.tell(note{message: locales.DiffChangedOnDisk(d.name()), label: locales.ButtonCompare(), action: func() { a.compareWithDisk(d) }})
		}
		if d.dirty() || d.unread() {
			continue
		}
		d.diskTold = false
		a.reloadDoc(d)
	}
	for _, p := range removed {
		if i := a.docIndex(p); i >= 0 {
			if _, err := os.Stat(p); err != nil || remote.Is(p) {
				a.docs[i].diskGone = true
			}
		}
	}
	a.gitChanged()
}

// mayHoldWorkTree reports whether a path made or gone under a folder that
// is not a work tree may add or drop one under it: a .git, or a folder
// where one may be, cloned or removed, outside the work trees found.
func (a *app) mayHoldWorkTree(path string) bool {
	if filepath.Base(path) == ".git" {
		return true
	}
	rel, err := filepath.Rel(a.root, path)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || strings.Count(filepath.ToSlash(rel), "/") >= git.NestedDepth {
		return false
	}
	ctx := a.repositoryForPath(path)
	return ctx.git.repo == nil || ctx.git.repo.Root == path
}

// reloadDoc makes a document's text the file's on disk, as a step of
// undo, as in other editors.
func (a *app) reloadDoc(d *document) {
	if remote.Is(d.path) {
		a.reloadRemote(d)
		return
	}
	data, err := os.ReadFile(d.path)
	if err != nil {
		return
	}
	data, enc, long, err := decodeDocument(d.path, data)
	if err != nil {
		return
	}
	d.longLine = long
	d.takeText(data, enc)
}

// takeText makes a document's text data, read from its file in enc, as a
// step of undo, and clean. Only the part that changed is replaced, so that the
// selections stay on their text, and the editors stay where they are
// scrolled, the line at the top of each on its text too.
func (d *document) takeText(data []byte, enc *textEncoding) {
	d.encoding = enc
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	if old := d.buf.String(); string(data) != old {
		if ed := d.main(); ed != nil {
			e, from, to := reloadEdit(old, string(data))
			n := utf8.RuneCountInString(e.text)
			moved := func(x int) int {
				switch {
				case x <= e.start:
					return x
				case x >= e.end:
					return x + n - (e.end - e.start)
				}
				return e.start + min(x-e.start, n) // in what changed
			}
			ed.edit([2]int{moved(ed.sel[0]), moved(ed.sel[1])}, e)
			ed.quiet = true
			delta := strings.Count(e.text, "\n") - (to - from)
			for _, o := range d.views {
				o.reloaded = &reloadShift{from: from, to: to, delta: delta}
			}
		}
		d.measureWidest()
	}
	d.markSaved()
}

// reloadShift is where a reload changed the lines of a document: lines
// from up to to of the text before, which became delta lines more.
type reloadShift struct{ from, to, delta int }

// reloadEdit returns the edit that makes old now: the runes between the
// text the two start and end with, and the lines of old they are on.
func reloadEdit(old, now string) (e textEdit, from, to int) {
	boundary := func(s string, i int) bool { return i >= len(s) || utf8.RuneStart(s[i]) }
	p := 0
	for p < len(old) && p < len(now) && old[p] == now[p] {
		p++
	}
	for p > 0 && !(boundary(old, p) && boundary(now, p)) {
		p--
	}
	k := 0
	for k < len(old)-p && k < len(now)-p && old[len(old)-1-k] == now[len(now)-1-k] {
		k++
	}
	for k > 0 && !(boundary(old, len(old)-k) && boundary(now, len(now)-k)) {
		k--
	}
	e.start = utf8.RuneCountInString(old[:p])
	e.end = e.start + utf8.RuneCountInString(old[p:len(old)-k])
	e.text = now[p : len(now)-k]
	from = strings.Count(old[:p], "\n")
	to = from + strings.Count(old[p:len(old)-k], "\n")
	return e, from, to
}

// imageViewers returns the viewers of the image files open in tabs.
func (a *app) imageViewers() []*viewer {
	var out []*viewer
	for _, col := range a.cols {
		for _, t := range col.tabs {
			if t.view != nil {
				out = append(out, t.view)
			}
		}
	}
	return out
}

// refreshIndex lists the workspace's files again in the background, for
// quick open, when they may have changed.
func (a *app) refreshIndex() {
	if a.root == "" || !a.indexRead.Stale() || !a.online() {
		return
	}
	// A remote folder's files are listed on its host, which a busy folder
	// would keep doing.
	if a.conn != nil && a.index != nil && time.Since(a.indexed) < remoteIndexEvery {
		return
	}
	// A folder opened meanwhile is listed at once: the listing of the one
	// before is dropped as it ends.
	key := a.folderKey()
	if !a.indexRead.Start(key) {
		return
	}
	a.indexed = time.Now()
	bg.Go(func() {
		defer recoverCrash()
		files := workspace.Index(key.root)
		a.post(func() {
			if a.indexRead.Done(key) && a.folderKey() == key {
				a.index = files
				a.inFiles.linkRead.Invalidate()
				a.quick.stale = true
			}
		})
	})
}

// refreshIgnored asks Git again in the background what it ignores, when
// the files may have changed.
func (a *app) refreshIgnored() {
	if a.root == "" || !a.ignoredRead.Stale() || !a.online() {
		return
	}
	if a.conn != nil && a.ignored != nil && time.Since(a.indexed) < remoteIndexEvery {
		return
	}
	key := a.folderKey()
	roots := a.ignoredRoots(key)
	if !a.ignoredRead.Start(key) {
		return
	}
	bg.Go(func() {
		defer recoverCrash()
		ignored := workspace.Ignored(roots...)
		a.post(func() {
			if a.ignoredRead.Done(key) && a.folderKey() == key {
				a.ignored = ignored
			}
		})
	})
}

// ignoredRoots are the work trees whose ignored files the tree dims: the
// folder's own, and those found in a folder that is no work tree itself
// (#17), which source control has discovered by then.
func (a *app) ignoredRoots(key folderKey) []string {
	roots := []string{key.root}
	for _, ctx := range a.repositories.contexts {
		if r := ctx.git.repo; r != nil && !slices.Contains(roots, r.Root) {
			roots = append(roots, r.Root)
		}
	}
	return roots
}

// folderKey names the folder as it was opened: opened again, it is
// another, so what was read of it before is not taken for the new one's.
type folderKey struct {
	root string
	tree *workspace.Tree
}

func (a *app) folderKey() folderKey { return folderKey{a.root, a.tree} }

// isIgnored reports whether Git ignores path, or a folder above it.
func (a *app) isIgnored(path string) bool {
	if len(a.ignored) == 0 {
		return false
	}
	// Ignored stores remote.Join paths. remote.Dir stays on that form;
	// filepath.Dir on Windows rewrites /ssh: and /wsl: with backslashes.
	if remote.Is(path) {
		path = remote.Clean(path)
	}
	for p := path; len(p) > len(a.root); p = remote.Dir(p) {
		if a.ignored[p] {
			return true
		}
		if remote.Dir(p) == p {
			break
		}
	}
	return false
}

// windowTitle is the title the window shows.
func (a *app) windowTitle() string {
	parts := []string{}
	if t := a.activeTab(); t != nil {
		name := t.name()
		if t.ed != nil && t.ed.dirty() {
			name = "● " + name
		}
		parts = append(parts, name)
	}
	if a.root != "" {
		parts = append(parts, filepath.Base(a.root))
		if label, ok := folderTargetLabel(a.root); ok {
			parts[len(parts)-1] = filepath.Base(hostPath(a.root)) + " [" + label + "]"
		}
	}
	if len(parts) == 0 {
		return "Mayoi"
	}
	return strings.Join(parts, " — ")
}

// tick runs once a frame, after the posted functions.
func (a *app) tick() {
	if a.tree != nil {
		a.tree.SetIdle(a.blurred)
	}
	a.markOffline()
	a.refreshIgnored()
	a.refreshGit()
	a.takeIssueHandoff()
	a.searchTick()
	a.keepEdited()
	if t := a.windowTitle(); t != a.title {
		a.title = t
		a.host.setTitle(t)
	}
}
