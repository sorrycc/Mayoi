package main

import "mayoi/internal/git"

// The tests drive the selected repository through the window, as the
// commands of gitcommands.go do; the app itself calls the gitContext.
func (a *app) historyKey() string                      { return a.repository().historyKey() }
func (a *app) refreshHistory()                         { a.repository().refreshHistory() }
func (a *app) setStatus(st *git.Status)                { a.repository().setStatus(st) }
func (a *app) switchBranch(branch string, create bool) { a.repository().switchBranch(branch, create) }
func (a *app) checkOutCommit(cm git.Commit)            { a.repository().checkOutCommit(cm) }
func (a *app) inHead(hash string) bool                 { return a.repository().inHead(hash) }
func (a *app) askRefAt(cm git.Commit, tag bool)        { a.repository().askRefAt(cm, tag) }
func (a *app) scmRows() []scmRow                       { return a.repository().scmRows() }
func (a *app) toggleDir(r scmRow)                      { a.repository().toggleDir(r) }
func (a *app) historyGraph() []graphRow                { return a.repository().historyGraph() }
func (a *app) toggleAllBranches()                      { a.repository().toggleAllBranches() }
func (a *app) scmActionEntries(r scmRow) []git.Entry   { return a.repository().scmActionEntries(r) }
func (a *app) toggleStaged(r scmRow)                   { a.repository().toggleStaged(r) }
func (a *app) stage(paths ...string)                   { a.repository().stage(paths...) }
func (a *app) discard(es ...git.Entry)                 { a.repository().discard(es...) }
func (a *app) undoCommitOf(hash string)                { a.repository().undoCommitOf(hash) }
func (a *app) invalidateScmPanels()                    { a.repository().invalidateScmPanels() }
func (a *app) refreshScmPanels()                       { a.repository().refreshScmPanels() }
func (a *app) activateScmPanelRow(r scmRow)            { a.repository().activateScmPanelRow(r) }
func (a *app) switchScmPanelTab(tab scmPanelTab)       { a.repository().switchScmPanelTab(tab) }
func (a *app) askRenamePanelBranch(b git.Branch)       { a.repository().askRenamePanelBranch(b) }
func (a *app) editPanelRemote(name string, push bool)  { a.repository().editPanelRemote(name, push) }
func (a *app) askPanelRemote(remote *git.Remote, push bool) {
	a.repository().askPanelRemote(remote, push)
}
func (a *app) askPanelNewBranch()                   { a.repository().askPanelNewBranch() }
func (a *app) branchChoices() []branchChoice        { return a.repository().branchChoices() }
func (a *app) commitPatch(cm git.Commit, save bool) { a.repository().commitPatch(cm, save) }
func (a *app) commitRemote(cm git.Commit)           { a.repository().commitRemote(cm) }
func (a *app) gitRead(busy string, fn func(*git.Repo) error, then func()) {
	a.repository().gitRead(busy, fn, then)
}
