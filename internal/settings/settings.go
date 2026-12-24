// Package settings keeps what Mayoi remembers between launches, in JSON
// files: the preferences in one, and the state Mayoi keeps itself in
// another beside it.
package settings

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"mayoi/internal/remote"
)

// Settings are what Mayoi remembers between launches: the preferences,
// in settings.json, and the state Mayoi keeps itself, in state.json
// beside it. A window's frame is its StateKey's.
type Settings struct {
	Prefs
	State
	// WrapGen counts the changes of WordWrap.
	WrapGen int

	path      string
	statePath string
	mu        sync.Mutex
	timer     *time.Timer
	// written is what the settings last wrote to their file, which a
	// change of the file that is not theirs differs from, and
	// stateWritten what they last wrote to the state's.
	written      []byte
	stateWritten []byte
	// prefsWritten is called, on a goroutine of its own, each time the
	// settings write a change of the preferences to their file.
	prefsWritten func()
	// seq counts the encodings of the settings, which wmu writes in turn:
	// wrote is the seq of the last written, before which none lands.
	seq   uint64
	wmu   sync.Mutex
	wrote uint64
	// gen counts the changes of the preferences, as Changed and SetPrefs
	// tell of them, prefsSeen is the preferences as gen last counted, and
	// prefsChanged is called with each change Changed tells of.
	gen          uint64
	prefsSeen    []byte
	prefsChanged func()
	// archiveGen counts the changes of ArchivedSessions, and archived is
	// them by their refs, as of archivedGen.
	archiveGen  uint64
	archived    map[SessionRef]bool
	archivedGen uint64
	// sessionAccountGen counts the changes of SessionAccounts, and
	// sessionAccounts is them by their refs, as of sessionAccountsGen.
	sessionAccountGen  uint64
	sessionAccounts    map[SessionRef]string
	sessionAccountsGen uint64
}

// State is what Mayoi keeps itself, not what a person chooses: the
// recent folders, the windows with the folder, the layout and the files
// open in each, and the sessions of the folders closed.
type State struct {
	Recent []string `json:"recent"`
	// Windows are the windows open, the one focused last first.
	Windows []*Window `json:"windows,omitempty"`
	// Rail is the order of the windows' IDs on the rail of project tabs,
	// as they were last.
	Rail []int `json:"rail,omitempty"`
	// Sessions are the tabs and the layout of the recent folders no
	// window has open, by folder, which the next window to open one gets
	// back.
	Sessions map[string]*Session `json:"sessions,omitempty"`
	// ServerOffers are the languages whose plugin of the index Mayoi
	// offered, and, as "missing:" and the language, those whose server it
	// said was not installed: each is told of once.
	ServerOffers []string `json:"serverOffers,omitempty"`
	// ArchivedSessions are the sessions of the coding agents the Sessions
	// view keeps out of its list, and shows under Archived, the one
	// archived first first. Mayoi keeps them here, never in the agents'
	// own files.
	ArchivedSessions []ArchivedSession `json:"archivedSessions,omitempty"`
	// SessionAccounts remembers which Claude Code config folder a session
	// resumes with when it is not the session's default one.
	SessionAccounts []SessionAccount `json:"sessionAccounts,omitempty"`
	// DiffOneFileFolded remembers whether unchanged lines were folded in
	// One File at a Time mode. New installations show the whole file.
	DiffOneFileFolded bool `json:"diffOneFileFolded,omitempty"`
}

// SessionRef tells a session of a coding agent apart from every other:
// its agent, the config folder of Claude Code it is of, "" for the other
// agents, and its id.
type SessionRef struct {
	Agent string `json:"agent"`
	Root  string `json:"root,omitempty"`
	ID    string `json:"id"`
}

// ArchivedSession is a session archived, and when.
type ArchivedSession struct {
	SessionRef
	At time.Time `json:"at"`
}

// SessionAccount remembers a non-default Claude Code config folder for
// resuming a session.
type SessionAccount struct {
	SessionRef
	Account string `json:"account"`
}

// oldLayout is the layout an older version kept for every window, in the
// state, which the windows and the sessions without one of their own get.
type oldLayout struct {
	SidebarOpen  *bool   `json:"sidebarOpen"`
	SidebarView  string  `json:"sidebarView"`
	SidebarWidth float32 `json:"sidebarWidth"`
	PanelHeight  float32 `json:"panelHeight"`
}

// legacy is what an older version kept in the settings' file besides the
// state: DiffSplit, which DiffLayout "split" is now, MarkdownPreview,
// which MarkdownMode "reading" is now, and the window as a
// version with one window kept it, Folder, Columns, Column, PanelOpen and
// TerminalOpen, with OpenFiles and ActiveFile its tabs as a version
// without columns kept them. Load makes a window of them.
type legacy struct {
	DiffSplit       bool     `json:"diffSplit"`
	MarkdownPreview bool     `json:"markdownPreview"`
	Folder          string   `json:"folder"`
	Columns         []Column `json:"columns"`
	Column          int      `json:"column"`
	PanelOpen       bool     `json:"panelOpen"`
	TerminalOpen    bool     `json:"terminalOpen"`
	OpenFiles       []string `json:"openFiles"`
	ActiveFile      string   `json:"activeFile"`
}

// PluginSource is where a plugin installed from Git came from.
type PluginSource struct {
	URL    string `json:"url"`
	Ref    string `json:"ref,omitempty"`
	Commit string `json:"commit,omitempty"`
}

// Prefs are the settings a person chooses, which an edit of the file
// applies as Mayoi runs: not the windows and the layout it keeps itself.
type Prefs struct {
	// ZoomLevel scales all window content by 1.2 to this power.
	ZoomLevel  float32 `json:"zoomLevel"`
	FontSize   float32 `json:"fontSize"`
	FontFamily string  `json:"fontFamily"`
	// FontWeight is how heavy the code's text is, from 100 to 900.
	FontWeight int `json:"fontWeight"`
	// FontFeatures turn OpenType features of the code's font on and off,
	// as "calt=0" turns off most coding ligatures and "ss01" a stylistic
	// set on.
	FontFeatures []string `json:"fontFeatures,omitempty"`
	// LineHeight is the height of a line of code, a multiple of FontSize.
	LineHeight float32 `json:"lineHeight"`
	// TerminalFontFamily and TerminalFontSize are the terminal's, or
	// those of the code when empty and zero.
	TerminalFontFamily string  `json:"terminalFontFamily,omitempty"`
	TerminalFontSize   float32 `json:"terminalFontSize,omitempty"`
	// TerminalCopyOnSelect copies what is selected in a terminal to the
	// clipboard as the selection ends.
	TerminalCopyOnSelect bool `json:"terminalCopyOnSelect"`
	// AutoSave saves changed files a moment after an edit, and as the
	// keyboard leaves them.
	AutoSave bool `json:"autoSave"`
	// WordWrap wraps long lines at the edge of the editor, rather than
	// scrolling sideways to them. A tab may choose otherwise, until this
	// changes: Settings.WrapGen counts its changes.
	WordWrap bool `json:"wordWrap,omitempty"`
	// TrimTrailingWhitespace removes the spaces and tabs at the ends of
	// lines as a file saves, keeping the hard breaks of Markdown.
	TrimTrailingWhitespace bool `json:"trimTrailingWhitespace,omitempty"`
	// TabSize is how many columns a tab takes in the editor, from 1 to 8.
	TabSize int `json:"tabSize"`
	// ColumnGuides marks column-width boundaries; an empty list hides them.
	ColumnGuides []int `json:"columnGuides,omitempty"`
	// EditorAgentContext offers selection actions in ordinary files to
	// collect code snippets and send them with review comments.
	EditorAgentContext bool `json:"editorAgentContext,omitempty"`
	// EditorHover shows a name's hover card in the editor as the pointer
	// rests on it, as Show Hover does from the keyboard.
	EditorHover bool `json:"editorHover"`
	// SearchFollowSymlinks includes linked directories in local Find in Files.
	SearchFollowSymlinks bool `json:"searchFollowSymlinks"`
	// PreviewMermaid draws the blocks of Mermaid of a Markdown preview as
	// the diagrams they make, rather than their source.
	PreviewMermaid bool `json:"previewMermaid"`
	// PreviewMath draws the TeX math of a Markdown preview, between $ and
	// $, $$ and $$, or in a block of math, as the formulas it makes.
	PreviewMath bool `json:"previewMath"`
	// MarkdownMode is how a Markdown file, .mdx included, opens: "" as
	// its source, "live" as Live Preview, its source styled as it reads,
	// or "reading" rendered.
	MarkdownMode string `json:"markdownMode,omitempty"`
	// JSONLMode is how a file of JSON Lines, .jsonl or .ndjson, opens: ""
	// as a table of its rows, or "source".
	JSONLMode string `json:"jsonlMode,omitempty"`
	// DiffLayout is how diffs show: "split" side by side, "inline" in
	// one column, or "" side by side when they are wide enough to.
	DiffLayout string `json:"diffLayout,omitempty"`
	// DiffCrossFiles is how a diff's change navigation crosses into
	// another file at the first or last change of one: "" says where it
	// is and crosses on one more step that way, "always" crosses at once,
	// and "never" stays in the file.
	DiffCrossFiles string `json:"diffCrossFiles,omitempty"`
	// DiffFiles is how many files a diff shows at once: "" every file
	// changed, one after another, or "one" the file chosen alone.
	DiffFiles string `json:"diffFiles,omitempty"`
	// DiffEditMode is the default edit mode for local Changes and
	// Untracked diffs. It defaults to false; manual toggles affect
	// only the current diff file without changing this preference.
	DiffEditMode bool `json:"diffEditMode,omitempty"`
	// DiffHistoryOnly shows only the files of the history a commit's diff
	// was opened from, when it is true; the diff's Only Selected Paths
	// toggle says so for a tab whatever the setting.
	DiffHistoryOnly bool `json:"diffHistoryOnly"`
	// DiffHighlight is what a diff shows of a line that changed: "line"
	// no more than the line, "char" the characters that changed, "none"
	// not even the line, or "" the words that changed. What it shows is
	// only so: a diff's block
	// actions are for its hunks of lines, whatever it highlights.
	DiffHighlight string `json:"diffHighlight,omitempty"`
	// DiffWhitespace controls the comparison: "eol" ignores line-end
	// whitespace, "all" ignores whitespace, and "blank" also treats
	// whitespace-only lines as empty. Empty is exact comparison.
	DiffWhitespace string `json:"diffWhitespace,omitempty"`
	// DiffContext is how many unchanged lines a diff shows around a
	// change, the rest folded away.
	DiffContext int `json:"diffContext"`
	// DiffSyncScroll has the sides of a side-by-side diff scroll
	// together. Without it, each side scrolls on its own, and scrolls
	// together again from where the right one was.
	DiffAlignedRows bool `json:"diffAlignedRows"`
	DiffSyncScroll  bool `json:"diffSyncScroll"`
	// MergeAutoApply puts the changes of a conflicted file that no
	// conflict holds in its result when the merge view opens. The
	// conflicts stand, for the hand to decide.
	MergeAutoApply bool `json:"mergeAutoApply"`
	// ScmTree lists the changes in source control in a tree of their
	// folders, rather than by path.
	ScmTree bool `json:"scmTree,omitempty"`
	// ScmAllBranches has the commits of source control show every branch
	// and tag, not only the history of the branch checked out.
	ScmAllBranches bool `json:"scmAllBranches,omitempty"`
	// PRDeleteBranch has Merge of a pull request delete its branch on
	// GitHub once it merged.
	PRDeleteBranch bool `json:"prDeleteBranch,omitempty"`
	// ScmRepositoryOpen remembers whether the repository panel is expanded.
	ScmRepositoryOpen bool `json:"scmRepositoryOpen,omitempty"`
	// ScmRemotes selects Remotes instead of Branches in the repository panel.
	ScmRemotes bool `json:"scmRemotes,omitempty"`
	// Blame shows who last changed the caret's line, and when, after it.
	Blame bool `json:"blame"`
	// Vim edits with vim's keys: the editors start in normal mode.
	Vim bool `json:"vim,omitempty"`
	// VimCtrlKeys has vim's normal mode take ⌃F, ⌃B and ⌃R on Windows and
	// Linux, rather than Find, Toggle Sidebar and Open Recent.
	VimCtrlKeys bool `json:"vimCtrlKeys,omitempty"`
	// Appearance is "light", "dark", or "" to follow the system.
	Appearance string `json:"appearance,omitempty"`
	// Theme is "matrix" for The Matrix, "purplegold" for Purple Gold,
	// "pumpkin" for Jack-o'-Lantern, "witchsbrew" for Witch's Brew,
	// "bloodmoon" for Blood Moon or "gtavi" for GTA VI, which are always
	// dark, "claude" for Claude, "qoder" for Qoder,
	// "grokbot" for Grok Bot or "cursor" for Cursor, light or dark as
	// Appearance is, or "" for Mayoi's own.
	Theme string `json:"theme,omitempty"`
	// IconTheme is the id of the file icon theme a plugin contributes, as
	// "material-icon-theme.default", or "" for Mayoi's own icons.
	IconTheme string `json:"iconTheme,omitempty"`
	// IconThemeAssociations give files and folders icons of the icon
	// theme, by the ids of its icons.
	IconThemeAssociations *IconAssociations `json:"iconThemeAssociations,omitempty"`
	// AppIcon is the icon Mayoi shows while it runs, "amber" for Amber, or
	// "" for its own. An icon it doesn't know shows as its own.
	AppIcon string `json:"appIcon,omitempty"`
	// SidebarRight puts the sidebar right of the editors, rather than left.
	SidebarRight bool `json:"sidebarRight,omitempty"`
	// ExplorerCompactFolders shows a chain of single-child folders on one
	// row in the Explorer, with its names separated by slashes.
	ExplorerCompactFolders bool `json:"explorerCompactFolders,omitempty"`
	// PanelPosition is where the terminal panel is: "" or "bottom"
	// below the editors, "left" or "right" at the window's side, past
	// the sidebar.
	PanelPosition string `json:"panelPosition,omitempty"`
	// TerminalLocation is where a new terminal opens: "editor" in a tab
	// of the editor area, or "" in the panel. The file keeps "", as the
	// default is "editor".
	TerminalLocation string `json:"terminalLocation"`
	// TerminalBackend is what runs a terminal's shell: "" Mayoi itself,
	// or "hc" a terminal of herdr-core, which outlives the window.
	TerminalBackend string `json:"terminalBackend,omitempty"`
	// TerminalShell is the program a new local terminal of Mayoi's own
	// runs: a path to it, or a name on the path. "" runs the user's shell,
	// as the terminal picks it. Terminals of a host or of herdr-core run
	// their own.
	TerminalShell string `json:"terminalShell,omitempty"`
	// TerminalShellArgs are the arguments TerminalShell is given, each one
	// as it is, never split or quoted by a shell.
	TerminalShellArgs []string `json:"terminalShellArgs,omitempty"`
	// TerminalBackendHcPath is the hc to run when TerminalBackend is
	// "hc": a path to the program, a folder that has it, or a name on
	// the path. Mayoi finds hc there first, and on the path or in
	// ~/.local/bin without it.
	TerminalBackendHcPath string `json:"terminalBackendHcPath,omitempty"`
	// TerminalBackendHcEnv is the environment of hc's commands when
	// TerminalBackend is "hc", as "KEY=value". A string without "=" or
	// with a NUL is ignored.
	TerminalBackendHcEnv []string `json:"terminalBackendHcEnv,omitempty"`
	// TerminalBackendHcShowInHerdr shows a terminal of herdr-core in the
	// Herdr app, in a space of the window's folder, when TerminalBackend
	// is "hc". Those of a remote folder stay out of it.
	TerminalBackendHcShowInHerdr bool `json:"terminalBackendHcShowInHerdr"`
	// AgentSessionsClaudeDirs are more config folders of Claude Code whose
	// sessions the Sessions view lists, besides ~/.claude, each
	// ~/.claude-* folder and $CLAUDE_CONFIG_DIR. A folder may start with ~.
	AgentSessionsClaudeDirs []string `json:"agentSessionsClaudeDirs,omitempty"`
	// TerminalClaudeTheme has Claude Code of this machine use a theme
	// made of the colors of Mayoi's, in its config folder of
	// $CLAUDE_CONFIG_DIR or ~/.claude.
	TerminalClaudeTheme bool `json:"terminalClaudeTheme,omitempty"`
	// ProjectTabs keeps the folders open in one window, a rail on its left
	// choosing which shows, rather than a window for each.
	ProjectTabs bool `json:"projectTabs,omitempty"`
	// ProjectTabStyle is a project's own label, color and icon on the rail
	// of project tabs, by its folder.
	ProjectTabStyle map[string]TabStyle `json:"projectTabStyle,omitempty"`
	// Locale is the language Mayoi shows, as "en", "zh-Hans" or "ja", or ""
	// for the one the system's languages prefer.
	Locale string `json:"locale,omitempty"`
	// AIModel is the model of Mon's AI gateway that writes commit
	// messages, "" for Mayoi's choice.
	AIModel string `json:"aiModel,omitempty"`
	// AISecretFiles are patterns of files whose lines a commit message's
	// AI never sees, after Mayoi's own: a name, or the end of a path with
	// "/", its start with "/" first, "**" for any folders, "/" last for a
	// folder, and "!" first to send a file that matched before. What looks
	// like a key is left out whatever it says. A folder can't set it, so
	// that a repository can't send what its cloner keeps out.
	AISecretFiles []string `json:"aiSecretFiles,omitempty"`
	// CrashReports is what Mayoi does with the report of a crash at the
	// next launch: "" asks whether to send it to Mon, "always" sends it
	// and "never" doesn't.
	CrashReports string `json:"crashReports,omitempty"`
	// RestoreWindows is what Mayoi opens when it starts with no folder,
	// file or link to open: "" every window of the last session as it
	// was left, and "none" one window on the welcome page, the folders'
	// sessions kept for when they open again. A window with the text of
	// an untitled document kept opens still, as only it has the text.
	RestoreWindows string `json:"restoreWindows,omitempty"`
	// UsageStats sends anonymous counts of Mayoi's use: one a day while
	// it is open, and one as it updates, with its version and system.
	UsageStats bool `json:"usageStats"`
	// ConfirmBeforeQuit asks before Cmd+Q and the menu's Quit quit Mayoi.
	// Quitting otherwise, as to update or to log out, never asks.
	ConfirmBeforeQuit bool `json:"confirmBeforeQuit"`
	// SyncIgnored is what settings sync leaves on this machine: keys of
	// the preferences, "settings.json" for all of them, and
	// "keybindings.json" for the keyboard shortcuts.
	SyncIgnored []string `json:"syncIgnored,omitempty"`
	// Plugins are the plugins' own settings, by plugin name: each an
	// object of the settings its plugin.json declares, and "enabled":
	// false to turn the plugin off.
	Plugins map[string]json.RawMessage `json:"plugins,omitempty"`
	// LanguageServers are the settings of each language server, by its
	// id, as "gopls.server": its "initializationOptions", laid over those
	// of its plugin as it starts.
	LanguageServers map[string]json.RawMessage `json:"languageServers,omitempty"`
	// FormatOnSave formats a document with a plugin's formatter as it
	// saves, by language, as "go", or "*" for every language.
	FormatOnSave map[string]bool `json:"formatOnSave,omitempty"`
	// OrganizeImportsOnSave organizes imports through LSP on manual saves, by language or "*".
	OrganizeImportsOnSave map[string]bool `json:"organizeImportsOnSave,omitempty"`
	// FixAllOnSave applies LSP source fixes on manual saves, by language or "*".
	FixAllOnSave map[string]bool `json:"fixAllOnSave,omitempty"`
	// Formatters chooses the formatter of a language where plugins offer
	// several: the formatter's id, or its plugin's name.
	Formatters map[string]string `json:"formatters,omitempty"`
	// PluginSources are the plugins installed from Git and where each came
	// from, as ~/.mayoi/plugins/plugins.json has them, which Mayoi keeps
	// here for settings sync to bring to the person's other machines.
	PluginSources map[string]PluginSource `json:"pluginSources,omitempty"`
}

// IconAssociations give files and folders the icons of a file icon theme
// by the ids of its icons. A key of Files is a name, as "Jenkinsfile", a
// path's end, as "docs/notes.md", or "*." and an extension, as "*.mdx";
// a key of Folders is a folder's name, or a path's end.
type IconAssociations struct {
	Files   map[string]string `json:"files,omitempty"`
	Folders map[string]string `json:"folders,omitempty"`
}

// TabStyle is a project's own look on the rail: Label, up to two
// characters, in place of its initials or logo, Color, a name of the
// terminal's colors as "red" or "cyan", in place of its own, and Icon, the
// name of a picture in the project-icons folder beside the settings, in
// place of its logo. Each is "" for the project's own.
type TabStyle struct {
	Label string `json:"label,omitempty"`
	Color string `json:"color,omitempty"`
	Icon  string `json:"icon,omitempty"`
}

// SetTabStyle keeps st as the look of the project of folder, forgetting
// it when st is the project's own.
func (s *Settings) SetTabStyle(folder string, st TabStyle) {
	if st == (TabStyle{}) {
		delete(s.ProjectTabStyle, folder)
		if len(s.ProjectTabStyle) == 0 {
			s.ProjectTabStyle = nil
		}
	} else {
		if s.ProjectTabStyle == nil {
			s.ProjectTabStyle = map[string]TabStyle{}
		}
		s.ProjectTabStyle[folder] = st
	}
	s.Changed()
}

// SyncIgnored's names of all the preferences, and of the keyboard
// shortcuts.
const (
	SyncSettings    = "settings.json"
	SyncKeybindings = "keybindings.json"
)

// MachineKept are the keys of the preferences settings sync leaves on
// this machine whatever SyncIgnored says, as a development build's looks,
// which would otherwise change the everyday Mayoi's.
var MachineKept []string

// SyncKept returns the keys of the preferences settings sync leaves on
// this machine, and whether it leaves the keyboard shortcuts.
func (p Prefs) SyncKept() (keys []string, keybindings bool) {
	all := slices.Contains(p.SyncIgnored, SyncSettings)
	for _, k := range PrefKeys {
		if all && !slices.Contains(unsynced, k) || slices.Contains(p.SyncIgnored, k) || slices.Contains(MachineKept, k) {
			keys = append(keys, k)
		}
	}
	return keys, slices.Contains(p.SyncIgnored, SyncKeybindings)
}

// SyncIgnoring returns SyncIgnored with name, a key or SyncSettings or
// SyncKeybindings, in it or out of it.
func (p Prefs) SyncIgnoring(name string, ignore bool) []string {
	out := slices.DeleteFunc(slices.Clone(p.SyncIgnored), func(k string) bool { return k == name })
	if ignore {
		out = append(out, name)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Window is a window as the settings keep it: its folder, and its
// session of it.
type Window struct {
	// ID names the window's frame, which the next start gives it back.
	ID     int    `json:"id"`
	Folder string `json:"folder,omitempty"`
	Session
}

// Session is what a window shows of its folder: the columns of its editor
// area and what their tabs show, Column the one that had the keyboard,
// the panel, the folders open in the explorer, and its layout.
type Session struct {
	Layout
	Columns []Column `json:"columns,omitempty"`
	// Panes is how the columns are laid out when they are not one row,
	// some above others: nil for side by side, which an older version
	// reads as it is.
	Panes        *Pane `json:"panes,omitempty"`
	Column       int   `json:"column,omitempty"`
	FileColumn   int   `json:"fileColumn,omitempty"`
	PanelOpen    bool  `json:"panelOpen,omitempty"`
	TerminalOpen bool  `json:"terminalOpen,omitempty"`
	// PanelTerms are the addresses in herdr-core of the panel's terminals
	// whose shells run there, which the next start attaches to again, and
	// PanelTerm the one of them the panel showed.
	PanelTerms []string `json:"panelTerms,omitempty"`
	PanelTerm  int      `json:"panelTerm,omitempty"`
	// Expanded are the explorer's folders showing their files, relative to
	// the window's folder.
	Expanded []string `json:"expanded,omitempty"`
	// Review is the review comments not sent yet.
	Review []ReviewNote `json:"review,omitempty"`
}

// ReviewNote is a review comment on lines of a file, as the settings keep
// it: Commit is the commit whose changes it is on, "" for the work tree,
// and Staged set for the changes staged. OldSide is set for lines removed,
// From and To the lines of the side, To after the last. Snippet is what
// the comment quotes, a diff when Diff is set, and Lines the lines as they
// were, which the comment finds again as the file changes.
type ReviewNote struct {
	// Context keeps a code snippet even when it has no comment.
	Context bool     `json:"context,omitempty"`
	Path    string   `json:"path"`
	Commit  string   `json:"commit,omitempty"`
	Staged  bool     `json:"staged,omitempty"`
	OldSide bool     `json:"oldSide,omitempty"`
	From    int      `json:"from"`
	To      int      `json:"to"`
	Diff    bool     `json:"diff,omitempty"`
	Snippet []string `json:"snippet,omitempty"`
	Lines   []string `json:"lines,omitempty"`
	Text    string   `json:"text"`
	// Thread is the GitHub review thread the note came from, which it
	// can resolve there, "" for one written here.
	Thread string `json:"thread,omitempty"`
}

// Layout is how a window lays its folder out: what its sidebar shows,
// whether it is closed and how wide it is, and how tall its panel is at
// the bottom, or how wide it is at a side.
type Layout struct {
	// SidebarView is what the sidebar shows: "" the explorer, "search"
	// the search in the files, "git" the changes for source control,
	// "sessions" the agents' sessions and "github" the issues and pull
	// requests of the repository on GitHub.
	SidebarView   string  `json:"sidebarView,omitempty"`
	SidebarClosed bool    `json:"sidebarClosed,omitempty"`
	SidebarWidth  float32 `json:"sidebarWidth,omitempty"`
	PanelHeight   float32 `json:"panelHeight,omitempty"`
	PanelWidth    float32 `json:"panelWidth,omitempty"`
	// CommitFilesOpen shows the panel of the files of a commit's tab, hidden
	// at first, and CommitFilesWidth is how wide it is.
	CommitFilesOpen  bool    `json:"commitFilesOpen,omitempty"`
	CommitFilesWidth float32 `json:"commitFilesWidth,omitempty"`
	// ScmChangesRatio is the share of the multi-repository view for changes.
	// Zero fits the changes to their content, up to half the view.
	ScmChangesRatio float32 `json:"scmChangesRatio,omitempty"`
}

// DefaultLayout is the layout of a first launch.
var DefaultLayout = Layout{SidebarWidth: 248, PanelHeight: 260, PanelWidth: 400, CommitFilesWidth: 240}

// Normalize keeps the layout in its bounds, as base has it where it has
// none, as a session an older version kept.
func (l *Layout) Normalize(base Layout) {
	if l.SidebarWidth == 0 {
		*l = base
	}
	if l.PanelWidth == 0 {
		l.PanelWidth = base.PanelWidth
	}
	if l.CommitFilesWidth == 0 {
		l.CommitFilesWidth = base.CommitFilesWidth
	}
	l.SidebarWidth = clamp(l.SidebarWidth, 160, 600)
	l.PanelWidth = clamp(l.PanelWidth, 160, 2000)
	l.CommitFilesWidth = clamp(l.CommitFilesWidth, 140, 800)
	l.PanelHeight = clamp(l.PanelHeight, 100, 2000)
}

// Column is a column of the editor area, as the settings keep it.
type Column struct {
	Tabs   []Tab   `json:"tabs"`
	Active int     `json:"active"`
	Weight float32 `json:"weight"`
	Locked bool    `json:"locked,omitempty"`
}

// Pane is a place of the editor area's layout: a column, by its place in
// Columns, or a group of panes, with Kids, side by side, or one above
// the other when Down. Weight is a group's share of its parent's room.
type Pane struct {
	Column int     `json:"column"`
	Down   bool    `json:"down,omitempty"`
	Weight float32 `json:"weight,omitempty"`
	Kids   []Pane  `json:"kids,omitempty"`
}

// Tab is a tab: the file it shows, or a terminal, which the next
// start opens anew, or attaches to again while its shell runs in
// herdr-core at HC.
type Tab struct {
	File     string `json:"file,omitempty"`
	Terminal bool   `json:"terminal,omitempty"`
	HC       string `json:"hc,omitempty"`
	// Agent is the agent of a terminal of herdr-core, as its icon shows,
	// and Session the key of the session the Sessions view resumed in it,
	// "" for none.
	Agent   string `json:"agent,omitempty"`
	Session string `json:"session,omitempty"`
	// Preview is set for an SVG shown as a picture rather than as text,
	// or a Markdown file shown rendered, and Live for one shown as Live
	// Preview.
	Preview bool `json:"preview,omitempty"`
	Live    bool `json:"live,omitempty"`
	// Transient is set for the preview tab of its column, which the next
	// file previewed replaces.
	Transient bool `json:"transient,omitempty"`
	// Pinned is set for a tab pinned among the first of its column.
	Pinned bool `json:"pinned,omitempty"`
	// Diff is set for the changes of File rather than the file: "head",
	// "index" or "staged", what they are against. With no File, it is
	// the changes of every file, against that. Layout is the diff's, as
	// the settings' DiffLayout; Split is what an older version kept for
	// "split". "commit:" and a hash is the changes of that commit.
	Diff     string `json:"diff,omitempty"`
	RepoRoot string `json:"repoRoot,omitempty"` // relative to the workspace; empty is its root repository
	Layout   string `json:"layout,omitempty"`
	Split    bool   `json:"split,omitempty"`
	// Full is set for a diff showing every unchanged line.
	Full bool `json:"full,omitempty"`
	// Shown is the file a diff showing one file at a time shows, and
	// ShownStaged is set when it shows the file's changes staged.
	Shown       string `json:"shown,omitempty"`
	ShownStaged bool   `json:"shownStaged,omitempty"`
	// Sel is the selection of a file's editor, its caret at Sel[1], and
	// ScrollX and ScrollY where the tab was scrolled. Wrap is the tab's
	// own choice to wrap its lines, nil to follow WordWrap.
	Sel     [2]int  `json:"sel,omitzero"`
	ScrollX float32 `json:"scrollX,omitempty"`
	ScrollY float32 `json:"scrollY,omitempty"`
	Wrap    *bool   `json:"wrap,omitempty"`
	// Folds are the lines of the runs of lines the tab's editor folded,
	// the lines that show of them.
	Folds []int `json:"folds,omitempty"`
	// Untitled is the file in the untitled folder beside the settings that
	// keeps the text of an untitled document as the app quit, and Number
	// the number of its name.
	Untitled string `json:"untitled,omitempty"`
	Number   int    `json:"number,omitempty"`
	// Language is the language chosen for the tab's document, "" for the
	// one its file name gives, and LanguagePlugin the plugin that declares
	// it, "" for Mayoi's own.
	Language       string `json:"language,omitempty"`
	LanguagePlugin string `json:"languagePlugin,omitempty"`
	// Issue is the number of the issue, or of the pull request whose
	// conversation, the tab shows, of the repository at RepoRoot.
	Issue int `json:"issue,omitempty"`
	// PRPage is the page a pull request's tab showed: "conversation",
	// "changes", "commits" or "checks".
	PRPage string `json:"prPage,omitempty"`
}

// MaxDiffContext is as many unchanged lines around a change as a diff
// shows, the rest folded away.
const MaxDiffContext = 100

// Default is the settings of a first launch.
func Default() *Settings {
	return &Settings{
		Prefs: Prefs{
			FontSize: 13, FontFamily: "monospace", FontWeight: 400, LineHeight: 1.55, TabSize: 4,
			AutoSave: true, Blame: true, EditorHover: true, SearchFollowSymlinks: true, TerminalCopyOnSelect: true, TerminalBackendHcShowInHerdr: true, PreviewMermaid: true, PreviewMath: true,
			DiffAlignedRows: true, DiffContext: 3, DiffSyncScroll: true, MergeAutoApply: true, DiffHistoryOnly: true,
			UsageStats: true, ConfirmBeforeQuit: true, TerminalLocation: "editor",
		},
	}
}

// Load reads the settings at path, and the state in state.json beside
// it, the defaults where they have none. The state an older version kept
// in the settings' file moves to the state's.
func Load(path string) *Settings {
	s := Default()
	s.path = path
	if path != "" {
		s.statePath = filepath.Join(filepath.Dir(path), "state.json")
	}
	var old legacy
	var layout oldLayout
	data, err := os.ReadFile(path)
	if err == nil {
		json.Unmarshal(data, &s.Prefs)
		json.Unmarshal(data, &old)
		// The file as read is no edit of the person's to take again.
		s.written = data
	}
	moved := false
	if state, serr := os.ReadFile(s.statePath); serr == nil {
		json.Unmarshal(state, &s.State)
		json.Unmarshal(state, &layout)
	} else if err == nil {
		json.Unmarshal(data, &s.State)
		json.Unmarshal(data, &layout)
		moved = true
	}
	if old.DiffSplit && s.DiffLayout == "" {
		s.DiffLayout = "split"
	}
	if old.MarkdownPreview && s.MarkdownMode == "" {
		s.MarkdownMode = "reading"
	}
	s.normalize()
	if moved {
		s.migrate(old)
	}
	s.layOut(layout)
	if moved {
		s.Flush()
	}
	return s
}

// layOut gives the windows and the sessions an older version kept the
// layout it kept for them all, and keeps each in its bounds.
func (s *Settings) layOut(old oldLayout) {
	base := DefaultLayout
	if old.SidebarWidth != 0 {
		base.SidebarWidth = old.SidebarWidth
	}
	if old.PanelHeight != 0 {
		base.PanelHeight = old.PanelHeight
	}
	base.SidebarView = old.SidebarView
	if old.SidebarOpen != nil {
		base.SidebarClosed = !*old.SidebarOpen
	}
	for _, w := range s.Windows {
		w.Normalize(base)
	}
	for _, ses := range s.Sessions {
		ses.Normalize(base)
	}
}

// Zoom levels keep the content within the UI's supported scale range.
const MinZoomLevel, MaxZoomLevel = -5, 8

// normalize keeps the preferences in their bounds, the defaults where the
// file leaves them out or makes no sense.
func (s *Settings) normalize() { s.Prefs.normalize() }

func (p *Prefs) normalize() {
	p.ZoomLevel = clamp(p.ZoomLevel, MinZoomLevel, MaxZoomLevel)
	p.FontSize = clamp(p.FontSize, 9, 28)
	if strings.TrimSpace(p.FontFamily) == "" {
		p.FontFamily = "monospace"
	}
	if p.FontWeight == 0 {
		p.FontWeight = 400
	}
	p.FontWeight = min(max(p.FontWeight, 100), 900)
	if p.LineHeight == 0 {
		p.LineHeight = 1.55
	}
	p.LineHeight = clamp(p.LineHeight, 1, 3)
	if p.TabSize == 0 {
		p.TabSize = 4
	}
	p.TabSize = min(max(p.TabSize, 1), 8)
	// Folder preferences copy Prefs by value and can share its slices.
	p.ColumnGuides = slices.DeleteFunc(slices.Clone(p.ColumnGuides), func(n int) bool { return n <= 0 })
	slices.Sort(p.ColumnGuides)
	p.ColumnGuides = slices.Compact(p.ColumnGuides)
	p.FontFeatures = slices.DeleteFunc(p.FontFeatures, func(f string) bool { return strings.TrimSpace(f) == "" })
	p.AISecretFiles = slices.DeleteFunc(p.AISecretFiles, func(f string) bool { return strings.TrimSpace(f) == "" })
	if p.TerminalFontSize != 0 {
		p.TerminalFontSize = clamp(p.TerminalFontSize, 9, 28)
	}
	switch p.DiffHighlight {
	case "line", "char", "none":
	default:
		p.DiffHighlight = ""
	}
	switch p.DiffWhitespace {
	case "eol", "all", "blank":
	default:
		p.DiffWhitespace = ""
	}
	p.DiffContext = min(max(p.DiffContext, 0), MaxDiffContext)

	// "" and "bottom" are the same panel position.
	if p.PanelPosition != "left" && p.PanelPosition != "right" {
		p.PanelPosition = ""
	}
	if p.TerminalLocation != "editor" {
		p.TerminalLocation = ""
	}
	if p.TerminalBackend != "hc" {
		p.TerminalBackend = ""
	}
	if p.MarkdownMode != "live" && p.MarkdownMode != "reading" {
		p.MarkdownMode = ""
	}
	if p.JSONLMode != "source" {
		p.JSONLMode = ""
	}
	if p.RestoreWindows != "none" {
		p.RestoreWindows = ""
	}
	// The themes were appearances once.
	if p.Appearance == "matrix" || p.Appearance == "claude" {
		p.Theme, p.Appearance = p.Appearance, ""
	}
}

// migrate makes a window of the one an older version kept.
func (s *Settings) migrate(old legacy) {
	if len(s.Windows) > 0 || old.Folder == "" && len(old.Columns) == 0 && len(old.OpenFiles) == 0 {
		return
	}
	w := &Window{Folder: old.Folder, Session: Session{
		Columns: old.Columns, Column: old.Column, PanelOpen: old.PanelOpen, TerminalOpen: old.TerminalOpen,
	}}
	if len(w.Columns) == 0 && len(old.OpenFiles) > 0 {
		// The files of one column.
		cs := Column{Active: -1, Weight: 1}
		for _, p := range old.OpenFiles {
			if p == old.ActiveFile {
				cs.Active = len(cs.Tabs)
			}
			cs.Tabs = append(cs.Tabs, Tab{File: p})
		}
		w.Columns, w.Column = []Column{cs}, 0
	}
	s.Windows = []*Window{w}
}

// Path is the file the settings are kept in, "" for none.
func (s *Settings) Path() string { return s.path }

// NewWindow keeps a new window, focused first, and names its frame by
// the first ID no other window has. It is laid out as the window focused
// last is.
func (s *Settings) NewWindow() *Window {
	id := 0
	for slices.ContainsFunc(s.Windows, func(w *Window) bool { return w.ID == id }) {
		id++
	}
	w := &Window{ID: id}
	w.Layout = DefaultLayout
	if len(s.Windows) > 0 {
		w.Layout = s.Windows[0].Layout
	}
	s.Windows = slices.Insert(s.Windows, 0, w)
	s.Changed()
	return w
}

// InRail returns the windows in the order of the rail of project tabs:
// those it has in its order, then the others as the windows are.
func (s *Settings) InRail() []*Window {
	ws := slices.Clone(s.Windows)
	at := func(w *Window) int {
		if i := slices.Index(s.Rail, w.ID); i >= 0 {
			return i
		}
		return len(s.Rail)
	}
	slices.SortStableFunc(ws, func(a, b *Window) int { return at(a) - at(b) })
	return ws
}

// SetRail keeps the order of the windows on the rail of project tabs.
func (s *Settings) SetRail(ws []*Window) {
	ids := make([]int, len(ws))
	for i, w := range ws {
		ids[i] = w.ID
	}
	if !slices.Equal(ids, s.Rail) {
		s.Rail = ids
		s.Changed()
	}
}

// Focused puts w first, as the window Focused last.
func (s *Settings) Focused(w *Window) {
	i := slices.Index(s.Windows, w)
	if i <= 0 {
		return
	}
	s.Windows = slices.Insert(slices.Delete(s.Windows, i, i+1), 0, w)
	s.Changed()
}

// Forget lets go of a window that closed, keeping its session for the
// next window to open its folder.
func (s *Settings) Forget(w *Window) {
	s.Stash(w)
	s.Windows = slices.DeleteFunc(s.Windows, func(o *Window) bool { return o == w })
	s.Changed()
}

// Stash keeps the session of w's folder, which the folder's next window
// gets back, while the folder is a recent one. A session with no tabs
// and no folders open in the explorer lets the folder's go.
func (s *Settings) Stash(w *Window) {
	if w.Folder == "" {
		return
	}
	dir := filepath.Clean(w.Folder)
	if !slices.Contains(s.Recent, dir) {
		return
	}
	empty := len(w.Expanded) == 0 && len(w.Review) == 0
	for _, c := range w.Columns {
		empty = empty && len(c.Tabs) == 0
	}
	if empty {
		delete(s.Sessions, dir)
	} else {
		if s.Sessions == nil {
			s.Sessions = map[string]*Session{}
		}
		ses := w.Session
		s.Sessions[dir] = &ses
	}
	s.Changed()
}

// LeaveWindows lets go of the windows of the last session for a launch
// that starts on the welcome page, keeping their folders' sessions, which
// the folders get back as they open again. A window with the text of an
// untitled document kept beside the settings stays: a folder's session
// keeps none of a window without a folder, and the text would be lost.
func (s *Settings) LeaveWindows() {
	var keep []*Window
	for _, w := range s.Windows {
		if w.keepsUntitled() {
			keep = append(keep, w)
		} else {
			s.Stash(w)
		}
	}
	if len(keep) != len(s.Windows) {
		s.Windows = keep
		s.Changed()
	}
}

// keepsUntitled reports whether a tab of w is an untitled document whose
// text is kept beside the settings.
func (w *Window) keepsUntitled() bool {
	for _, c := range w.Columns {
		for _, t := range c.Tabs {
			if t.Untitled != "" {
				return true
			}
		}
	}
	return false
}

// TakeSession returns the session kept of dir, which is no longer kept
// once a window has it, or nil for none.
func (s *Settings) TakeSession(dir string) *Session {
	dir = filepath.Clean(dir)
	ses := s.Sessions[dir]
	if ses != nil {
		delete(s.Sessions, dir)
		s.Changed()
	}
	return ses
}

// ArchiveGen counts the changes of the sessions archived, which what is
// made of them is made again as.
func (s *Settings) ArchiveGen() uint64 { return s.archiveGen }

// IsArchived reports whether the session of ref is archived.
func (s *Settings) IsArchived(ref SessionRef) bool {
	if s.archived == nil || s.archivedGen != s.archiveGen {
		s.archived = make(map[SessionRef]bool, len(s.ArchivedSessions))
		for _, as := range s.ArchivedSessions {
			s.archived[as.SessionRef] = true
		}
		s.archivedGen = s.archiveGen
	}
	return s.archived[ref]
}

// Archive archives the sessions of ss not archived yet, and returns
// them. It saves the change.
func (s *Settings) Archive(ss []ArchivedSession) []ArchivedSession {
	var added []ArchivedSession
	for _, as := range ss {
		if !s.IsArchived(as.SessionRef) && !slices.ContainsFunc(added, func(o ArchivedSession) bool { return o.SessionRef == as.SessionRef }) {
			added = append(added, as)
		}
	}
	if len(added) == 0 {
		return nil
	}
	s.ArchivedSessions = append(slices.Clone(s.ArchivedSessions), added...)
	s.archiveGen++
	s.Changed()
	return added
}

// Unarchive brings back the sessions of refs that are archived, and
// returns them as they were, to archive again. It saves the change.
func (s *Settings) Unarchive(refs []SessionRef) []ArchivedSession {
	var gone []ArchivedSession
	kept := make([]ArchivedSession, 0, len(s.ArchivedSessions))
	for _, as := range s.ArchivedSessions {
		if slices.Contains(refs, as.SessionRef) {
			gone = append(gone, as)
		} else {
			kept = append(kept, as)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	s.ArchivedSessions = kept
	s.archiveGen++
	s.Changed()
	return gone
}

// SessionAccountGen counts the changes of the sessions' remembered
// accounts, which what is made of them is made again as.
func (s *Settings) SessionAccountGen() uint64 { return s.sessionAccountGen }

// SessionAccount returns the remembered Claude Code config folder for ref,
// or "" when none is remembered.
func (s *Settings) SessionAccount(ref SessionRef) string {
	if s.sessionAccounts == nil || s.sessionAccountsGen != s.sessionAccountGen {
		s.sessionAccounts = make(map[SessionRef]string, len(s.SessionAccounts))
		for _, sa := range s.SessionAccounts {
			if sa.Account != "" {
				s.sessionAccounts[sa.SessionRef] = filepath.Clean(sa.Account)
			}
		}
		s.sessionAccountsGen = s.sessionAccountGen
	}
	return s.sessionAccounts[ref]
}

// SetSessionAccount remembers account as the Claude Code config folder for
// resuming ref, or forgets it when account is "". It saves the change.
func (s *Settings) SetSessionAccount(ref SessionRef, account string) {
	if account != "" {
		account = filepath.Clean(account)
	}
	if s.SessionAccount(ref) == account {
		return
	}
	kept := make([]SessionAccount, 0, len(s.SessionAccounts)+1)
	for _, sa := range s.SessionAccounts {
		if sa.SessionRef != ref {
			kept = append(kept, sa)
		}
	}
	if account != "" {
		kept = append(kept, SessionAccount{SessionRef: ref, Account: account})
	}
	if len(kept) == 0 {
		kept = nil
	}
	s.SessionAccounts = kept
	s.sessionAccountGen++
	s.Changed()
}

func clamp(v, lo, hi float32) float32 { return max(lo, min(v, hi)) }

// Changed saves the settings a moment after the last change.
func (s *Settings) Changed() {
	prefs, state := s.Encode()
	s.mu.Lock()
	var fn func()
	if !bytes.Equal(prefs, s.prefsSeen) {
		s.gen++
		s.prefsSeen = prefs
		fn = s.prefsChanged
	}
	if s.path != "" {
		if s.timer != nil {
			s.timer.Stop()
		}
		s.seq++
		seq := s.seq
		s.timer = time.AfterFunc(400*time.Millisecond, func() { s.write(seq, prefs, state) })
	}
	s.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// Gen counts the changes of the preferences: what is made of them, as
// the preferences of a folder over them, is made again as it changes.
func (s *Settings) Gen() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gen
}

// OnPrefsChanged calls fn each time Changed finds the preferences
// changed, as a menu changes one, on the goroutine of Changed.
func (s *Settings) OnPrefsChanged(fn func()) {
	s.mu.Lock()
	s.prefsChanged = fn
	s.mu.Unlock()
}

// Flush saves the settings now, as the app quits.
func (s *Settings) Flush() {
	if s.path == "" {
		return
	}
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
	}
	prefs, state := s.Encode()
	s.seq++
	seq := s.seq
	s.mu.Unlock()
	s.write(seq, prefs, state)
}

// Encode is the preferences as the settings' file keeps them, and the
// state as the state's does.
func (s *Settings) Encode() (prefs, state []byte) {
	prefs, _ = json.MarshalIndent(s.Prefs, "", "  ")
	state, _ = json.MarshalIndent(s.State, "", "  ")
	return prefs, state
}

// write writes the files that changed since the settings last wrote
// them, as of seq: most changes are of the state only. One of an older
// encoding than the last written, as a timer that fired as Flush ran,
// writes nothing.
func (s *Settings) write(seq uint64, prefs, state []byte) {
	s.wmu.Lock()
	if seq < s.wrote {
		s.wmu.Unlock()
		return
	}
	s.wrote = seq
	s.mu.Lock()
	samePrefs, sameState := bytes.Equal(prefs, s.written), bytes.Equal(state, s.stateWritten)
	s.written, s.stateWritten = prefs, state
	fn := s.prefsWritten
	s.mu.Unlock()
	if !samePrefs {
		WriteFile(s.path, prefs)
	}
	if !sameState && s.statePath != "" {
		WriteFile(s.statePath, state)
	}
	s.wmu.Unlock()
	// Outside wmu, as fn may wait for the main thread, which may wait to
	// write.
	if !samePrefs && fn != nil {
		fn()
	}
}

// WriteFile writes data to path through a file of its own beside it, so
// that a watcher never reads half of it, nor two writers' halves.
func WriteFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	os.MkdirAll(dir, 0o755)
	f, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o644)
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// AddRecent puts dir first of the recent folders, of which it keeps ten,
// and lets go of the sessions of those no longer recent.
func (s *Settings) AddRecent(dir string) {
	s.Recent = slices.DeleteFunc(s.Recent, func(d string) bool { return d == dir })
	s.Recent = slices.Insert(s.Recent, 0, dir)
	if len(s.Recent) > 10 {
		s.Recent = s.Recent[:10]
	}
	for d := range s.Sessions {
		if !slices.Contains(s.Recent, d) {
			delete(s.Sessions, d)
		}
	}
}

// RecentExcept returns the recent folders but dir, and those that are not
// on the disk now, which stay in the list for when they come back, as a
// drive plugged in again.
func (s *Settings) RecentExcept(dir string) []string {
	var out []string
	for _, d := range s.Recent {
		if d == dir {
			continue
		}
		// A remote folder is looked at as it opens.
		if remote.Is(d) {
			out = append(out, d)
		} else if info, err := os.Stat(d); err == nil && info.IsDir() {
			out = append(out, d)
		}
	}
	return out
}

// ClearRecent forgets the recent folders, and the sessions kept of them.
func (s *Settings) ClearRecent() {
	s.Recent, s.Sessions = nil, nil
	s.Changed()
}

// SetPrefs makes p the preferences, as a change of the file has them,
// and returns those it replaces. A change of WordWrap counts in WrapGen.
func (s *Settings) SetPrefs(p Prefs) (old Prefs) {
	old = s.Prefs
	s.Prefs = p
	if p.WordWrap != old.WordWrap {
		s.WrapGen++
	}
	s.mu.Lock()
	s.gen++
	s.mu.Unlock()
	return old
}

// Watch calls changed, on a goroutine of its own, with the preferences
// of the file each time something other than the settings writes it, as
// a person saving it in an editor. A file that does not parse is let be
// until it does. stop stops watching.
func (s *Settings) Watch(changed func(Prefs)) (stop func(), err error) {
	if s.path == "" {
		return func() {}, nil
	}
	dir := filepath.Dir(s.path)
	os.MkdirAll(dir, 0o755)
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	// The folder rather than the file, which saves replace: the settings'
	// own, and most editors'.
	if err := w.Add(dir); err != nil {
		w.Close()
		return nil, err
	}
	go func() {
		var settle <-chan time.Time
		for {
			select {
			case ev, ok := <-w.Events:
				if !ok {
					return
				}
				if filepath.Clean(ev.Name) == filepath.Clean(s.path) && ev.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename) != 0 {
					// Once a save that writes the file in pieces is done.
					settle = time.After(80 * time.Millisecond)
				}
			case _, ok := <-w.Errors:
				if !ok {
					return
				}
			case <-settle:
				settle = nil
				if p, ok := s.edited(); ok {
					changed(p)
				}
			}
		}
	}()
	return func() { w.Close() }, nil
}

// edited reads the preferences of the file, unless the settings wrote it
// as it is or it does not parse.
func (s *Settings) edited() (Prefs, bool) {
	_, p, ok := s.read()
	return p, ok
}

// Edited returns the preferences of the file as a person saved it, which
// Watch may not have told of yet, and takes the file as read: Watch then
// tells of it only as it changes again. ok is false for a file the
// settings wrote as it is, or that does not parse.
func (s *Settings) Edited() (p Prefs, ok bool) {
	if s.path == "" {
		return Prefs{}, false
	}
	// Not as a write lands, whose file this would take for the person's.
	s.wmu.Lock()
	defer s.wmu.Unlock()
	data, p, ok := s.read()
	if ok {
		s.mu.Lock()
		s.written = data
		s.mu.Unlock()
	}
	return p, ok
}

func (s *Settings) read() ([]byte, Prefs, bool) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return nil, Prefs{}, false
	}
	s.mu.Lock()
	ours := bytes.Equal(data, s.written)
	s.mu.Unlock()
	if ours {
		return nil, Prefs{}, false
	}
	f := Default()
	if json.Unmarshal(data, &f.Prefs) != nil {
		return nil, Prefs{}, false
	}
	f.normalize()
	return data, f.Prefs, true
}

// OnPrefsWritten calls fn, on a goroutine of its own, each time the
// settings write a change of the preferences to their file, as a menu
// changing one, though not as the person saves the file: Watch tells of
// that.
func (s *Settings) OnPrefsWritten(fn func()) {
	s.mu.Lock()
	s.prefsWritten = fn
	s.mu.Unlock()
}

// unsynced are the preferences that stay on each machine: what the
// windows remember of source control's panels rather than what a person
// chooses, what the person keeps on the machine, the looks of the
// projects on the rail, by folders of this machine, and the hc to run
// with its environment, which may hold secrets and runs as a terminal
// opens, and the folders of Claude Code of this machine, and whether its
// Claude Code takes Mayoi's theme, which writes the config of this machine.
var unsynced = []string{"scmRepositoryOpen", "scmRemotes", "syncIgnored", "projectTabStyle", "terminalShell", "terminalShellArgs", "terminalBackendHcPath", "terminalBackendHcEnv", "agentSessionsClaudeDirs", "terminalClaudeTheme"}

// PrefKeys are the keys of the preferences in the settings' file.
var PrefKeys = func() []string {
	var keys []string
	t := reflect.TypeFor[Prefs]()
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name != "" && name != "-" {
			keys = append(keys, name)
		}
	}
	return keys
}()

// Synced returns the preferences that sync between machines, by their
// keys in the settings' file. Keys at their zero value with omitempty are
// left out, as the file leaves them out.
func (p Prefs) Synced() map[string]json.RawMessage {
	data, _ := json.Marshal(p)
	var m map[string]json.RawMessage
	json.Unmarshal(data, &m)
	for _, k := range unsynced {
		delete(m, k)
	}
	return m
}

// WithSynced returns the preferences of synced, by their keys in the
// settings' file, the defaults where it has none, and p's of those that
// do not sync or that it leaves on this machine.
func (p Prefs) WithSynced(synced map[string]json.RawMessage) (Prefs, error) {
	keep, _ := p.SyncKept()
	keep = append(keep, unsynced...)
	mine, _ := json.Marshal(p)
	var own map[string]json.RawMessage
	json.Unmarshal(mine, &own)
	m := make(map[string]json.RawMessage, len(synced)+len(keep))
	for k, v := range synced {
		if !slices.Contains(keep, k) {
			m[k] = v
		}
	}
	for _, k := range keep {
		if v, ok := own[k]; ok {
			m[k] = v
		}
	}
	f := Default()
	data, err := json.Marshal(m)
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(data, &f.Prefs); err != nil {
		return p, err
	}
	f.normalize()
	return f.Prefs, nil
}

// IsDefault reports whether the preferences that sync are those of a
// first launch.
func (p Prefs) IsDefault() bool {
	d := Default().Prefs.Synced()
	m := p.Synced()
	if len(d) != len(m) {
		return false
	}
	for k, v := range m {
		if !bytes.Equal(d[k], v) {
			return false
		}
	}
	return true
}
