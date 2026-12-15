// Mayoi is a small, quick code editor: a file tree, tabs of editors and a
// terminal panel, drawn by MyGo's native UI.
package main

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"mayoi/internal/cli"
	"mayoi/internal/keymap"
	"mayoi/internal/remote"
	"mayoi/internal/settings"
	"mayoi/locales"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/plugins/updater/native"
	"github.com/egoist/mygo/ui"
)

// desktop is a project of the app, a folder and what shows of it, in a
// window of its own or, with project tabs, one of a window's: the host of
// its native dialogs, the trash.
type desktop struct {
	m *mayoi
	a *app
	f *frame // the window it is in
	// logoDir is the folder the logo scan is for, logoIcon the icon of
	// its own it tried first, logoSrc its favicon or logo once decoded,
	// logoDone whether it was scanned, logoScannedAt when, and logoGen
	// drops the scans a newer one superseded.
	logoDir       string
	logoIcon      string
	logoSrc       ui.ImageSource
	logoDone      bool
	logoScannedAt time.Time
	logoGen       int
}

// lifecycle is how far the app, or a window, is along closing: open,
// settling the changes of its projects, or closing.
type lifecycle int

const (
	lifeOpen lifecycle = iota
	lifeSettling
	lifeClosing
)

// mayoi is the app's projects, the focused one last first, and its
// windows.
type mayoi struct {
	s      *settings.Settings
	keys   *keymap.Map // the shortcuts of keybindings.json
	wins   []*desktop
	frames []*frame
	// pending are the folders and files the app was asked to open before
	// it was ready, and pendingTargets the files a URL asked for with a
	// line and column.
	ready          bool
	pending        []string
	pendingTargets []cli.Target
	// life is how far the app is along quitting: closing once it quits,
	// so that the windows it closes stay in the settings, to open again
	// at the next start.
	life lifecycle
	// asking is the project whose question about its changes shows while
	// the app, or a window, settles them.
	asking *desktop
	// menuKey is the key (menuKey) of the menu last set, which is set
	// again only when it changes.
	menuKey      string
	menuRevision uint64 // rejects deferred updates superseded by a newer menu
	// cloud syncs the settings with the person's account, nil without a
	// settings file.
	cloud *cloud
	// icons is the folder of the icons chosen for projects on the rail,
	// beside the settings, "" without a settings file.
	icons string
	// appIconErr is why the app icon chosen couldn't show, nil when it
	// shows.
	appIconErr error
	// updateFound is the newest version the last check found, "" when
	// Mayoi is up to date, and update the one shown, "" when skipped.
	updateFound string
	update      string
	// prefs is the settings window, nil while it is closed.
	prefs *prefsWindow
	// claudeThemeOn is whether terminalClaudeTheme was on as the
	// preferences last changed, claudeThemeSeen whether they have, and
	// claudeThemeEpoch the times it was turned on since the app started.
	claudeThemeOn, claudeThemeSeen bool
	claudeThemeEpoch               int
	// sidebar is what of the sidebar every project shares, once one has
	// (sidebarSeen).
	sidebar     sidebarShare
	sidebarSeen bool
	// quitAsking is the window whose question whether to quit shows,
	// quitConfirm, nil while none does.
	quitAsking  *desktop
	quitConfirm *confirm
}

func (h *desktop) openFolder(done func(string)) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: h.f.win, Title: locales.DialogOpenFolder(), ButtonLabel: locales.DialogOpen(), Directory: true, CreateDirectories: true,
		})
		if err != nil {
			h.dialogFailed(err)
		} else if len(paths) > 0 {
			// A folder chosen on a WSL share opens in WSL.
			dir := fromWSLShare(paths[0])
			h.a.post(func() { done(dir) })
		}
	}()
}

func (h *desktop) choosePaths(title, button, dir string, folders bool, done func([]string)) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: h.f.win, Title: title, ButtonLabel: button, DefaultPath: dir,
			Directory: folders, Multiple: !folders, CreateDirectories: folders,
		})
		if err != nil {
			h.dialogFailed(err)
		} else if len(paths) > 0 {
			h.a.post(func() { done(paths) })
		}
	}()
}

// chooseIcon asks for a picture to show for the project of dir on the
// rail, starting in its folder.
func (h *desktop) chooseIcon(dir string, done func(string)) {
	exts := make([]string, len(iconExts))
	for i, e := range iconExts {
		exts[i] = strings.TrimPrefix(e, ".")
	}
	if remote.Is(dir) {
		dir = ""
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: h.f.win, Title: locales.DialogChooseIcon(), ButtonLabel: locales.DialogChoose(), DefaultPath: dir,
			Filters: []mygo.FileFilter{{Name: locales.DialogImages(), Extensions: exts}},
		})
		if err != nil {
			h.dialogFailed(err)
		} else if len(paths) > 0 {
			h.a.post(func() { done(paths[0]) })
		}
	}()
}

func (h *desktop) saveAs(name string, done func(string)) {
	dir := h.a.root
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: h.f.win, Title: locales.DialogSaveAs(), DefaultPath: filepath.Join(dir, name), CreateDirectories: true,
		})
		if err != nil {
			path = ""
			h.dialogFailed(err)
		}
		h.a.post(func() { done(path) })
	}()
}

// dialogFailed tells, from any goroutine, that a file dialog could not
// show, rather than let the click do nothing.
func (h *desktop) dialogFailed(err error) {
	h.a.post(func() { h.a.dialogFailed(err) })
}

func (h *desktop) exportAs(path, ext string, done func(string)) {
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: h.f.win, Title: locales.DialogExport(), DefaultPath: path, CreateDirectories: true,
			Filters: []mygo.FileFilter{{Name: strings.ToUpper(ext), Extensions: []string{ext}}},
		})
		if err == nil && path != "" {
			h.a.post(func() { done(path) })
		}
	}()
}

func (h *desktop) confirmClose(name string, done func(int)) {
	go func() {
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent: h.f.win, Type: mygo.MessageWarning,
			Message: locales.SaveChangesQuestion(name),
			Detail:  locales.SaveChangesDetail(),
			Buttons: []string{locales.ButtonSave(), locales.ButtonDontSave(), locales.ButtonCancel()}, DefaultButton: 0, CancelButton: 2,
		})
		choice := 2
		if err == nil {
			choice = res.Button
		}
		h.a.post(func() { done(choice) })
	}()
}

func (h *desktop) trash(path string) error { return mygo.Shell.TrashItem(path) }
func (h *desktop) nativeDrags() bool       { return true }
func (h *desktop) shown() bool {
	return h.f.active == h && h.f.win.IsVisible() && !h.f.win.IsMinimized()
}
func (h *desktop) focused() bool {
	return h.f.active == h && h.f.win.IsFocused()
}

// notify shows a notification of the system, when the app may show them.
func (h *desktop) notify(title, body string, onClick func()) {
	go func() {
		if !mygo.NotificationsSupported() {
			return
		}
		n := mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: body})
		n.OnClick(func() {
			h.do(func() {
				h.show()
				if onClick != nil {
					onClick()
				}
			})
		})
		n.Show()
	}()
}
func (h *desktop) reveal(path string) {
	if !remote.Is(path) {
		mygo.Shell.ShowItemInFolder(path)
	}
}
func (h *desktop) copyFiles(paths []string) error {
	return mygo.Clipboard.WriteFiles(paths...)
}
func (h *desktop) clipboardFiles() []string {
	paths, _ := mygo.Clipboard.ReadFiles()
	return paths
}
func (h *desktop) clipboardImage() []byte     { return mygo.Clipboard.ReadImage() }
func (h *desktop) copyImage(png []byte) error { return mygo.Clipboard.WriteImage(png) }

// setTitle titles the window, while it shows the project.
func (h *desktop) setTitle(title string) {
	if h.f.active == h {
		h.f.win.SetTitle(title)
	}
}

// closeWindow closes the project, and the window with its last.
func (h *desktop) closeWindow() { h.closeProject() }
func (h *desktop) setTheme(theme, appearance string) {
	mygo.Theme.SetSource(themeSource(theme, appearance))
	// From one theme to another the native appearance may stay, so the
	// other windows would not draw anew.
	for _, w := range h.m.wins {
		w.a.invalidate()
	}
	// The appearances are greyed out under The Matrix.
	h.m.refreshMenu()
}

func (h *desktop) setLocale(tag string) {
	mygo.App.SetLocale(tag)
	// The language may show as it did, as English for the system's
	// English: the menu's choice changes all the same.
	h.m.refreshMenu()
}

func (h *desktop) showFolder(dir string) bool {
	if w := h.m.showing(dir); w != nil && w != h {
		w.show()
		return true
	}
	return false
}

func (h *desktop) newWindow(dir string) {
	h.m.openFolder(remote.Clean(dir), false)
}

func (h *desktop) newBlankWindow() { h.m.openBlankWindow() }

func (h *desktop) quitApp() { h.m.quitApp(h) }

func (h *desktop) openFolders(dirs []string) {
	for _, dir := range dirs {
		h.m.openFolder(dir, true)
	}
}

func (h *desktop) recentChanged() { h.m.refreshMenu() }
func (h *desktop) menuChanged()   { h.m.refreshMenu() }

func (h *desktop) showSettings(section, key string) { h.m.showPrefs(section, key, h) }

func (h *desktop) redrawWindows() {
	for _, w := range h.m.wins {
		w.a.invalidate()
	}
	h.m.prefsChanged()
}

func (h *desktop) installCLI() {
	go func() {
		home, _ := os.UserHomeDir()
		p, err := cli.Install(cli.Dirs(home, cli.LoginPath()), appLocation())
		if err == nil {
			err = cli.AddToUserPath(home)
		}
		switch {
		case errors.Is(err, cli.ErrCanceled):
		case err != nil:
			h.tell(mygo.MessageWarning, locales.CliInstallFailed(), err.Error())
		default:
			// Terminals that were open keep the PATH they started with.
			detail := locales.CliInstalledDetail()
			if runtime.GOOS == "windows" {
				detail = locales.CliInstalledDetailWindows()
			}
			h.tell(mygo.MessageInfo, locales.CliInstalled(shortenHome(filepath.Dir(p))), detail)
		}
	}()
}

func (h *desktop) uninstallCLI() {
	go func() {
		home, _ := os.UserHomeDir()
		// PATH is the login shell's already, as main set it at start.
		removed, err := cli.Uninstall(cli.InstalledDirs(home, filepath.SplitList(os.Getenv("PATH"))))
		if err == nil {
			err = cli.RemoveFromUserPath(home)
		}
		switch {
		case errors.Is(err, cli.ErrCanceled):
		case err != nil:
			h.tell(mygo.MessageWarning, locales.CliUninstallFailed(), err.Error())
		case len(removed) == 0:
			h.tell(mygo.MessageInfo, locales.CliNotInstalled(), "")
		default:
			h.tell(mygo.MessageInfo, locales.CliUninstalled(), locales.CliUninstalledDetail(shortenHome(filepath.Dir(removed[0]))))
		}
	}()
}

func (h *desktop) addContextMenu() {
	go func() {
		if err := cli.AddContextMenu(appLocation(), locales.ContextMenuOpen()); err != nil {
			h.tell(mygo.MessageWarning, locales.ContextMenuAddFailed(), err.Error())
			return
		}
		h.tell(mygo.MessageInfo, locales.ContextMenuAdded(), locales.ContextMenuAddedDetail())
	}()
}

func (h *desktop) removeContextMenu() {
	go func() {
		removed, err := cli.RemoveContextMenu()
		switch {
		case err != nil:
			h.tell(mygo.MessageWarning, locales.ContextMenuRemoveFailed(), err.Error())
		case !removed:
			h.tell(mygo.MessageInfo, locales.ContextMenuNotAdded(), "")
		default:
			h.tell(mygo.MessageInfo, locales.ContextMenuRemoved(), "")
		}
	}()
}

// tell shows a message on the window.
func (h *desktop) tell(kind mygo.MessageType, message, detail string) {
	mygo.Dialog.Message(mygo.MessageOptions{Parent: h.f.win, Type: kind, Message: message, Detail: detail})
}

// show brings the window to the front, showing the project.
func (h *desktop) show() {
	h.f.activate(h)
	h.f.show()
}

// do runs fn on the window's app before its next frame.
func (h *desktop) do(fn func()) {
	h.a.post(fn)
	if h.f.win != nil {
		h.f.win.Invalidate()
	}
}

// settingsPath is where the settings are kept.
func settingsPath() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "settings.json")
}

// shellPathReady is closed once PATH is the user's shell's, which main
// reads in the background; closed from the start where it is not read.
var shellPathReady = func() chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}()

func main() {
	// The bridge is an internal process of this executable. It has to run
	// before the command client and the single-instance lock: those would
	// hand its arguments to the running Mayoi, or leave without bridging.
	// It does not set MAYOI_CLI and it does not open a window.
	remote.HandleBridge(os.Args)
	mygo.App.SetName("Mayoi")
	keyRepeat()
	// MAYOI_DATA_DIR keeps the settings and window state elsewhere, such as
	// scripts/dev.sh's Mayoi-dev, so a development app leaves Mayoi's alone.
	if dir := os.Getenv("MAYOI_DATA_DIR"); dir != "" {
		mygo.App.SetPath(mygo.PathUserData, dir)
	}
	// A development build signed in to the same account keeps its theme,
	// so that trying one leaves the everyday Mayoi's alone.
	if mygo.IsDev() {
		settings.MachineKept = []string{"theme", "appearance"}
	}
	// Started as the mayoi command, Mayoi asks the app that runs, and
	// exits.
	commandLineClient()
	// From a terminal on Linux, Mayoi runs on apart from it; before the
	// lock, which the Mayoi it starts takes.
	if detach() {
		return
	}
	// One Mayoi runs: the folders and files another is started with open
	// in this one.
	if os.Getenv("MAYOI_SNAPSHOT") == "" && !mygo.App.RequestSingleInstanceLock() {
		return
	}
	// After the lock, so that a second Mayoi leaves the first's crash.log
	// alone; a snapshot, which takes no lock, leaves it alone too.
	if dir, err := mygo.App.Path(mygo.PathUserData); err == nil && os.Getenv("MAYOI_SNAPSHOT") == "" {
		keepCrashes(dir)
		keepStderr(dir)
	}
	// Opened from the Finder or the Dock, Mayoi has the system's PATH
	// only; git, its hooks and what else Mayoi runs look for commands
	// where the user's shell does, and ssh signs with the agent of the
	// user's session, whose socket the app does not inherit either. In the
	// background, as a slow shell would hold up the window.
	shellPathReady = make(chan struct{})
	if runtime.GOOS != "windows" && os.Getenv("MAYOI_SNAPSHOT") == "" {
		go func() {
			path, env := cli.ShellEnvironment()
			os.Setenv("PATH", strings.Join(path, string(os.PathListSeparator)))
			for key, value := range env {
				os.Setenv(key, value)
			}
			close(shellPathReady)
		}()
	} else {
		close(shellPathReady)
	}
	// Release builds check for updates every hour (startUpdates) and show
	// them in the window, whose click opens MyGo's update window; the
	// updater never checks by itself. Development builds never check.
	mygo.Use(native.New(updater.Options{DisableAutomaticChecks: true}))
	m := &mayoi{}
	mygo.App.OnSecondInstance(m.secondInstance)
	// The folders and files of `mayoi` and the Finder, also those the app
	// starts with.
	mygo.App.OnOpenFile(func(path string) {
		if !m.ready {
			m.pending = append(m.pending, path)
			return
		}
		m.open([]string{path})
	})
	// A mayoi:// URL, as LocatorJS opens a file, once the windows are
	// ready to show it.
	mygo.App.OnOpenURL(func(rawURL string) {
		t, ok := openURLTarget(rawURL)
		if !ok {
			return
		}
		if !m.ready {
			m.pendingTargets = append(m.pendingTargets, t)
			return
		}
		m.openURL(t)
	})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if !m.beforeQuit() {
			e.PreventDefault()
		}
	})
	mygo.App.OnQuit(func() {
		m.s.Flush()
		// A change made a moment ago, which would sync at the next launch.
		m.cloud.flush()
		// The ssh masters, which would outlive the app.
		remote.Shutdown()
	})
	mygo.App.WhenReady(func() {
		m.s = settings.Load(settingsPath())
		if p := settingsPath(); p != "" {
			m.icons = filepath.Join(filepath.Dir(p), "project-icons")
		}
		mygo.Theme.SetSource(themeSource(m.s.Theme, m.s.Appearance))
		if appIconID(m.s.AppIcon) != "" {
			m.applyAppIcon()
		}
		// The language of the settings, unless MYGO_LOCALE (mygo dev -lang)
		// chose one for the run.
		if os.Getenv("MYGO_LOCALE") == "" {
			applyLocale(m.s.Locale)
		}
		mygo.App.OnLocaleChanged(func(string) { m.localeChanged() })
		// A menu or a button changing a preference shows in the settings
		// window.
		m.s.OnPrefsChanged(m.prefsChanged)
		// Claude Code's theme follows Mayoi's, as the setting asks, the
		// system's light or dark too.
		claudeSync.mu.Lock()
		claudeSync.store = claudeThemeStore(settingsPath())
		claudeSync.changed = func() { mygo.RunOnMain(m.claudeThemeChanged) }
		claudeSync.mu.Unlock()
		mygo.Theme.OnUpdated(func() { mygo.RunOnMain(m.syncClaudeTheme) })
		m.syncClaudeTheme()
		if stop, err := m.s.Watch(func(p settings.Prefs) { mygo.RunOnMain(func() { m.reload(p); m.cloud.changed() }) }); err == nil {
			mygo.App.OnQuit(stop)
		}
		keysPath := keymap.Path(m.s.Path())
		keys, keysErr := keymap.Load(keysPath)
		m.keys = keys
		if stop, err := keymap.Watch(keysPath, func(km *keymap.Map, err error) { mygo.RunOnMain(func() { m.reloadKeys(km, err); m.cloud.changed() }) }); err == nil {
			mygo.App.OnQuit(stop)
		}
		wd, _ := os.Getwd()
		m.ready = true
		m.launch(append(m.pending, argPaths(os.Args[1:], wd)...))
		m.pending = nil
		for _, t := range m.pendingTargets {
			m.openURL(t)
		}
		m.pendingTargets = nil
		m.listenCLI()
		go func() {
			<-shellPathReady
			refreshCLI()
		}()
		m.startPlugins(slices.Contains(os.Args[1:], "--disable-plugins"))
		// A plugin's theme may be dark, which its plugin tells.
		setThemeSource(themeSource(m.s.Theme, m.s.Appearance))
		m.startCloud()
		m.startUpdates()
		m.startUsage()
		if len(m.wins) == 0 {
			return
		}
		first := m.wins[0]
		first.a.keysFailed(keys, keysErr)
		m.setMenu(first.a)
		if os.Getenv("MAYOI_SNAPSHOT") == "" {
			m.offerCrashes(first)
			m.offerNativeBuild(first)
		}
		if out := os.Getenv("MAYOI_SNAPSHOT"); out != "" {
			// For checking the real window: capture it once it settles, and
			// quit.
			a, win := first.a, first.f.win
			go func() {
				// MAYOI_SNAPSHOT_RUN names commands to run first.
				for _, id := range strings.Fields(os.Getenv("MAYOI_SNAPSHOT_RUN")) {
					time.Sleep(600 * time.Millisecond)
					a.post(func() { a.run(id) })
				}
				time.Sleep(2500 * time.Millisecond)
				if png, err := win.CapturePage(); err == nil {
					os.WriteFile(out, png, 0o644)
				}
				mygo.App.Quit()
			}()
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// argPaths are the folders and files of a command line, absolute.
func argPaths(args []string, wd string) []string {
	var paths []string
	for _, arg := range args {
		// A mayoi:// URL, which Windows and Linux start the app with,
		// reaches OnOpenURL.
		if arg == "" || strings.HasPrefix(arg, "-") || isMayoiURL(arg) {
			continue
		}
		// A file:// URL, which Linux file managers pass for %U.
		if u, err := url.Parse(arg); err == nil && u.Scheme == "file" {
			arg = filepath.FromSlash(u.Path)
			if runtime.GOOS == "windows" {
				arg = strings.TrimPrefix(arg, `\`) // file:///C:/x
			}
		}
		if remote.Is(arg) {
			arg = remote.Clean(arg)
		} else if !remote.IsAbs(arg) {
			arg = remote.Join(wd, arg)
		}
		paths = append(paths, arg)
	}
	return paths
}

// launch opens the windows the app starts with: one for each folder it
// was given, or else those of the last session, or the welcome page as
// restoreWindows asks. The files it was given open in them.
func (m *mayoi) launch(paths []string) {
	if m.startsOnWelcome(paths) {
		m.s.LeaveWindows()
	}
	folders, files := splitPaths(paths)
	switch {
	case m.s.ProjectTabs:
		// Every project of the last session, in the rail's order, the one
		// focused last shown, and then the folders it was given.
		var front *settings.Window
		if len(m.s.Windows) > 0 {
			front = m.s.Windows[0]
		}
		for _, w := range m.s.InRail() {
			m.openWindow(w)
		}
		if h := m.of(front); h != nil {
			h.show()
		}
		for _, dir := range folders {
			m.openFolder(dir, true)
		}
	case len(folders) == 0:
		// The one focused last ends up in front.
		for _, w := range slices.Backward(slices.Clone(m.s.Windows)) {
			m.openWindow(w)
		}
	default:
		// A folder of the last session opens as it was left. The other
		// windows of the session are let go, keeping their folders'
		// sessions.
		var keep []*settings.Window
		for _, w := range m.s.Windows {
			if slices.Contains(folders, remote.Clean(w.Folder)) && !slices.ContainsFunc(keep, func(k *settings.Window) bool { return k.Folder == w.Folder }) {
				keep = append(keep, w)
			} else {
				m.s.Stash(w)
			}
		}
		m.s.Windows = keep
		for _, dir := range slices.Backward(folders) {
			m.openFolder(dir, false)
		}
	}
	if len(m.wins) == 0 {
		m.openBlankWindow()
	}
	for _, p := range files {
		m.openFile(p)
	}
}

// startsOnWelcome reports whether a launch given paths, and the links
// waiting, leaves the windows of the last session for the welcome page:
// as restoreWindows asks, when it has nothing to open.
func (m *mayoi) startsOnWelcome(paths []string) bool {
	return m.s.RestoreWindows == "none" && len(paths) == 0 && len(m.pendingTargets) == 0
}

// secondInstance opens the folders and files another Mayoi was started
// with, or brings the first window to the front. Before the app is
// ready, when it has no settings yet, they wait for launch.
func (m *mayoi) secondInstance(args []string, wd string) {
	paths := argPaths(args, wd)
	if !m.ready {
		m.pending = append(m.pending, paths...)
		return
	}
	if len(paths) > 0 {
		m.open(paths)
	} else if len(m.wins) > 0 {
		m.wins[0].show()
	}
}

// open opens folders and files the app is asked to while it runs.
func (m *mayoi) open(paths []string) {
	folders, files := splitPaths(paths)
	for _, dir := range folders {
		m.openFolder(dir, true)
	}
	for _, p := range files {
		m.openFile(p)
	}
}

// splitPaths sorts paths into folders and files, cleaned, without those
// that are neither. A folder on a WSL share is its WSL folder; a file
// there stays on the share, as only a window of its folder reaches it in
// WSL, which openFileIn finds.
func splitPaths(paths []string) (folders, files []string) {
	for _, p := range paths {
		info, err := os.Stat(p)
		switch p = filepath.Clean(p); {
		case err != nil:
		case info.IsDir():
			if p = fromWSLShare(p); !slices.Contains(folders, p) {
				folders = append(folders, p)
			}
		case info.Mode().IsRegular():
			// MyGo also hands the files of its associations to
			// OnOpenFile.
			if !slices.Contains(files, p) {
				files = append(files, p)
			}
		}
	}
	return folders, files
}

// openFolder brings the window that has dir open to the front, or opens
// it in a new window. reuse lets a window that shows nothing take it
// instead, as the one an app opens with.
func (m *mayoi) openFolder(dir string, reuse bool) {
	if w := m.showing(dir); w != nil {
		w.show()
		return
	}
	if reuse {
		for _, w := range m.wins {
			if a := w.a; a.blank() {
				// Its folder at once, so that the next folder looks for
				// another window.
				a.window.Folder = dir
				w.do(func() { a.openSession(dir) })
				w.show()
				return
			}
		}
	}
	for _, w := range m.s.Windows {
		if remote.Clean(w.Folder) == dir && m.of(w) == nil {
			// As the last session left it.
			m.openWindow(w).show()
			return
		}
	}
	// With the tabs it had when a window last closed it.
	w := m.s.NewWindow()
	w.Folder = dir
	if ses := m.s.TakeSession(dir); ses != nil {
		w.Session = *ses
	}
	m.openWindow(w).show()
}

// openFile opens a file in the window whose folder holds it, else in the
// window focused last, else in a new window.
func (m *mayoi) openFile(path string) { m.openFileIn(nil, path, nil) }

// openFileIn opens a file as openFile does, or in win when it is not nil,
// then calls then, if not nil, with its tab shown.
func (m *mayoi) openFileIn(in *desktop, path string, then func(a *app)) {
	win, path := m.fileWindow(in, path)
	if win == nil && len(m.wins) > 0 {
		win = m.wins[0]
	}
	if win == nil {
		win = m.openWindow(m.s.NewWindow())
	}
	a := win.a
	win.do(func() {
		a.openFile(path, true)
		if then != nil {
			then(a)
		}
	})
	win.show()
}

// fileWindow is the window whose folder holds path, the deepest, of all or
// only in when it is not nil, and path as that window spells it. On
// Windows a path given in other letters, c:\proj for C:\Proj, is spelled
// as the window spells its folder, so the file opens once, as the Explorer
// has it. A file on a WSL share is a file of the WSL folder that holds it.
// Other remote paths stay as they are. With no such window it is in, and
// path as it is.
func (m *mayoi) fileWindow(in *desktop, path string) (*desktop, string) {
	wsl := fromWSLShare(path)
	win := in
	deepest := ""
	for _, w := range m.wins {
		if in != nil && w != in {
			continue
		}
		if root := w.a.folder(); root != "" && (inFolder(root, path) || inFolder(root, wsl)) && len(root) > len(deepest) {
			win, deepest = w, root
		}
	}
	switch {
	case remote.Is(deepest):
		path = wsl
	case deepest != "" && !remote.Is(path):
		path = filepath.Join(deepest, path[len(strings.TrimSuffix(deepest, string(filepath.Separator))):])
	}
	return win, path
}

// showing returns the window that has dir open.
func (m *mayoi) showing(dir string) *desktop {
	for _, w := range m.wins {
		if w.a.folder() == dir {
			return w
		}
	}
	return nil
}

// of returns the window whose state is st.
func (m *mayoi) of(st *settings.Window) *desktop {
	for _, w := range m.wins {
		if w.a.window == st {
			return w
		}
	}
	return nil
}

// setThemeSource sets the light or dark appearance of the native windows,
// as the preferences change: the tests, which have none, leave it.
var setThemeSource = func(s mygo.ThemeSource) { mygo.Theme.SetSource(s) }

// reload applies the preferences of the settings file, which a person
// changed as Mayoi runs.
func (m *mayoi) reload(p settings.Prefs) {
	old := m.s.SetPrefs(p)
	setHCConfig(p)
	if p.Appearance != old.Appearance || p.Theme != old.Theme {
		setThemeSource(themeSource(p.Theme, p.Appearance))
	}
	if appIconID(p.AppIcon) != appIconID(old.AppIcon) {
		m.applyAppIcon()
	}
	if p.ProjectTabs != old.ProjectTabs {
		m.projectTabsChanged()
	}
	if p.Locale != old.Locale {
		applyLocale(p.Locale)
	}
	for _, w := range m.wins {
		if p.AutoSave && !old.AutoSave {
			w.a.autoSaveAll()
		}
		w.a.invalidate()
	}
	m.refreshMenu()
	m.prefsChanged()
	if plugins != nil {
		plugins.syncPrefs()
		plugins.toggled(old.Plugins, p.Plugins)
		m.restartServersOf(changedInitOptions(old.LanguageServers, p.LanguageServers))
		if !maps.Equal(p.PluginSources, old.PluginSources) {
			plugins.syncPlugins()
		}
		plugins.reg.Emit("settings.changed", map[string]any{})
		if p.Theme != old.Theme || p.Appearance != old.Appearance {
			plugins.reg.Emit("theme.changed", map[string]any{"theme": p.Theme, "appearance": p.Appearance})
		}
	}
}

// reloadKeys applies the shortcuts of keybindings.json, which a person
// saved as Mayoi runs: those of a file that does not parse stay.
func (m *mayoi) reloadKeys(km *keymap.Map, err error) {
	if len(m.wins) == 0 {
		return
	}
	if err == nil {
		m.keys = km
		for _, w := range m.wins {
			w.a.keys, w.a.chord, w.a.palette, w.a.hints = km, nil, nil, nil
			w.a.invalidate()
		}
		m.refreshMenu()
	}
	front := m.wins[0]
	front.do(func() { front.a.keysFailed(km, err) })
}

// applyLocale shows the app in the language of tag, or of the system's
// languages for "" or a tag that names none.
func applyLocale(tag string) {
	if i18n.Normalize(tag) == "" {
		tag = ""
	}
	mygo.App.SetLocale(tag)
}

// localeChanged says anew what the windows made once in the language they
// showed: the menus and the command palette. The windows draw anew
// themselves.
func (m *mayoi) localeChanged() {
	for _, w := range m.wins {
		w.a.palette, w.a.quick.stale = nil, true
		w.a.invalidate()
	}
	m.menuKey = ""
	m.refreshMenu()
	m.prefsChanged()
}

// refreshMenu builds the menus anew on the window in front, whose folder
// the recent folders of the File menu leave out.
func (m *mayoi) refreshMenu() {
	m.prefsChanged()
	if !m.ready || len(m.wins) == 0 {
		return
	}
	front := m.wins[0]
	front.do(func() { m.setMenu(front.a) })
}

// setMenu sets the app's menu as a's window has it, and the Dock's menu of
// a new window and the recent folders.
func (m *mayoi) setMenu(a *app) {
	if runtime.GOOS != "darwin" {
		return
	}
	// Setting a menu bar on Linux makes it anew, which closes a menu that
	// is open, as when the window has the focus again from a submenu's
	// grab: one that does not change stays.
	menu := a.menu(runtime.GOOS == "darwin" && mygo.App.IsPackaged(), m.run)
	if apply := m.menuUpdate(menu); apply != nil {
		if runtime.GOOS == "linux" {
			// The view drains app.post during GTK's draw/render callback.
			// SetMenu destroys the old menu bar, which GTK may still have
			// in its list of children to draw. Dispatch from another
			// goroutine so RunOnMain queues the update instead of running
			// it inline inside that traversal. Do not wait here.
			go mygo.RunOnMain(apply)
		} else {
			apply()
		}
	}
	mygo.App.Dock.SetMenu(m.dockMenu())
}

// menuUpdate captures the menu on the UI thread. Its returned function
// must also run there, after drawing on Linux. Dispatching goroutines may
// reach the main loop out of order, so only the latest revision applies.
func (m *mayoi) menuUpdate(menu *mygo.Menu) func() {
	key := menuKey(menu.Items())
	if key == m.menuKey {
		return nil
	}
	m.menuKey = key
	m.menuRevision++
	revision := m.menuRevision
	return func() {
		if revision == m.menuRevision && m.life != lifeClosing {
			mygo.App.SetMenu(menu)
		}
	}
}

// dockMenu is the menu of the Dock icon: a window that shows nothing, and
// the recent folders, each in the window in front, which comes forward.
func (m *mayoi) dockMenu() *mygo.Menu {
	items := []*mygo.MenuItem{{Label: locales.CmdFileNewWindow(), Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
		m.openBlankWindow()
	}}}
	recent := m.s.RecentExcept("")
	if len(recent) > 0 {
		items = append(items, mygo.Separator())
	}
	for _, dir := range recent {
		id := recentCommand + dir
		items = append(items, &mygo.MenuItem{Label: shortenHome(dir), Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
			if len(m.wins) > 0 {
				m.wins[0].show()
			}
			m.run(id, nil)
		}})
	}
	return mygo.NewMenu(items)
}

// menuKey writes out what items show of themselves, their submenus'
// too, the same for menus that look and do the same: an item runs the
// command of its label, in the window it is chosen in.
func menuKey(items []*mygo.MenuItem) string {
	var b strings.Builder
	var write func(items []*mygo.MenuItem)
	write = func(items []*mygo.MenuItem) {
		for _, it := range items {
			fmt.Fprintf(&b, "%q %q %v %v %q %t %t %t %q [", it.ID, it.Label, it.Type, it.Role, it.Accelerator,
				it.Disabled, it.Hidden, it.Checked, it.ToolTip)
			write(it.Submenu)
			b.WriteString("]")
		}
	}
	write(items)
	return b.String()
}

// run runs a command of the menu in the window it was chosen in, or the
// one focused last.
func (m *mayoi) run(id string, win *mygo.Window) {
	if len(m.wins) == 0 {
		if id == "file.quit" {
			appQuit()
		}
		return
	}
	// The menu toggled the item chosen, which the command may leave as
	// it was: the menu is set anew as the next one is made.
	m.menuKey = ""
	// The settings window takes the shortcut of a menu as a key pressed
	// while it records keys, closes as a tab would, and finds in its
	// search.
	if w := m.prefs; w != nil && win == w.win {
		switch {
		case w.keys.recordAccel(id):
			return
		case id == "file.close":
			w.win.Close()
			return
		case id == "file.settings":
			return
		case id == "edit.find":
			w.find()
			return
		case strings.HasPrefix(id, "edit.") || strings.HasPrefix(id, "sel."):
			// The editing of the window behind it.
			return
		}
	}
	h := m.wins[0]
	for _, f := range m.frames {
		if f.win == win && f.active != nil {
			h = f.active
		}
	}
	if id == "file.quit" {
		// At once, rather than at the next frame of a window that may be
		// minimized or hidden, and draw none.
		m.quitApp(h)
		return
	}
	a := h.a
	h.do(func() { a.run(id) })
}

// beforeQuit tells whether the app may quit now. With changes to ask
// about, it asks about those of each window first, then quits again.
// Asked again meanwhile, or while a window settles its changes, it
// brings the question shown to the front.
func (m *mayoi) beforeQuit() bool {
	switch {
	case m.life == lifeClosing:
		return true
	case m.settling():
		m.frontAsking()
		return false
	}
	for _, w := range m.wins {
		w.a.keepUntitled()
	}
	if !m.anyUnkept() {
		m.life = lifeClosing
		return true
	}
	m.life = lifeSettling
	m.settle(slices.Clone(m.wins), true, func() {
		m.life = lifeClosing
		mygo.App.Quit()
	}, func() { m.life = lifeOpen })
	return false
}

// appQuit quits the app, which a test replaces.
var appQuit = func() { mygo.App.Quit() }

// quitApp quits as Cmd+Q and Quit Mayoi do. With confirmBeforeQuit on,
// it asks first in h, the window in front, and Quit goes on as quitting
// does (beforeQuit), asking about the changes. Asked again meanwhile, it
// brings the question shown to the front. Quitting otherwise, as to
// update, from the Dock or to log out, does not ask.
func (m *mayoi) quitApp(h *desktop) {
	if w := m.quitAsking; w != nil {
		if slices.Contains(m.wins, w) && (w.a.confirm == m.quitConfirm || slices.Contains(w.a.asks, m.quitConfirm)) {
			w.show()
			return
		}
		// Its window closed meanwhile.
		m.quitAsking, m.quitConfirm = nil, nil
	}
	if h == nil || !m.s.ConfirmBeforeQuit || m.life != lifeOpen || m.settling() {
		appQuit()
		return
	}
	cf := &confirm{title: locales.QuitTitle(), ok: locales.QuitButton(), check: locales.QuitDontAsk()}
	cf.run = func() {
		m.quitAsking, m.quitConfirm = nil, nil
		if cf.checked {
			m.s.ConfirmBeforeQuit = false
			m.s.Changed()
		}
		appQuit()
	}
	cf.cancel = func() { m.quitAsking, m.quitConfirm = nil, nil }
	m.quitAsking, m.quitConfirm = h, cf
	h.show()
	h.a.present(cf)
}

// settling reports whether the app, or a window, is asking about
// changes before it closes.
func (m *mayoi) settling() bool {
	return m.life == lifeSettling || slices.ContainsFunc(m.frames, func(f *frame) bool { return f.life == lifeSettling })
}

// frontAsking brings the window whose question about changes shows to
// the front.
func (m *mayoi) frontAsking() {
	if m.asking != nil {
		m.asking.show()
	}
}

// anyUnkept reports whether quitting loses changes, those of documents
// other than the untitled ones kept.
func (m *mayoi) anyUnkept() bool {
	return slices.ContainsFunc(m.wins, func(w *desktop) bool { return w.a.anyUnkept() })
}

// settle saves the files of wins that save themselves, asks about the
// other changes of each, a window at a time, then calls done, or
// cancelled when a change was kept. As the app quits, the untitled
// documents are kept rather than asked about.
func (m *mayoi) settle(wins []*desktop, quit bool, done, cancelled func()) {
	if len(wins) == 0 {
		m.asking = nil
		done()
		return
	}
	w, a := wins[0], wins[0].a
	if !a.started {
		// Not shown since the app started, it has nothing open.
		m.settle(wins[1:], quit, done, cancelled)
		return
	}
	next := func() { m.settle(wins[1:], quit, done, cancelled) }
	stop := func() {
		m.asking = nil
		cancelled()
	}
	w.do(func() {
		a.autoSaveAll()
		if quit {
			a.keepUntitled()
		}
		if !a.anyDirty() || quit && !a.anyUnkept() {
			next()
			return
		}
		m.asking = w
		w.show()
		if quit {
			a.closeQuitting(next, stop)
		} else {
			a.closeKeeping(next, stop)
		}
	})
}

// openWindow opens a window for st, which restores what st has of it:
// with project tabs, a tab of the window in front, which shows it.
func (m *mayoi) openWindow(st *settings.Window) *desktop {
	h := &desktop{m: m}
	a := newApp(h, m.s, st)
	a.keys = m.keys
	h.a = a
	if m.s.ProjectTabs && len(m.wins) > 0 && m.wins[0].f != nil {
		f := m.wins[0].f
		f.add(h)
		m.wins = append(m.wins, h)
		f.activate(h)
		return h
	}
	m.newFrame(h)
	m.wins = slices.Insert(m.wins, 0, h)
	m.s.Focused(st)
	return h
}

// openBlankWindow opens a window that shows nothing, which the welcome
// page fills with the recent folders and the hosts. It is the window the
// app starts with when it was given nothing to open, and the one the Dock
// icon's and the File menu's New Window open.
func (m *mayoi) openBlankWindow() { m.openWindow(m.s.NewWindow()) }

func (a *app) anyDirty() bool {
	for _, d := range a.docs {
		if d.dirty() {
			return true
		}
	}
	return false
}

// appLocation is the running executable on Windows, else the .app it is
// in on macOS, "" when it is in none.
func appLocation() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if runtime.GOOS == "windows" {
		return exe
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return ""
	}
	if app, _, ok := strings.Cut(exe, ".app/Contents/MacOS/"); ok {
		return app + ".app"
	}
	return ""
}
