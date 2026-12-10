package main

import (
	"github.com/egoist/mygo/ui"
	"mayoi/internal/git"
)

// Window commands target the selected repository. Repository controls and
// their callbacks call the bound gitContext directly.
func (a *app) branch() string { return a.repository().branch() }
func (a *app) gitChanged() {
	// Editor marks discover Git independently, including repositories created
	// after the window first looked. A global refresh must invalidate them
	// even before source control has discovered a repository.
	for _, d := range a.docs {
		d.git.HeadMoved()
	}
	a.diffsChanged()
	for _, ctx := range a.rootRepositoryList() {
		ctx.gitChanged()
	}
}
func (a *app) gitDo(busy string, fn func(r *git.Repo) error, then func()) {
	a.repository().gitDo(busy, fn, then)
}
func (a *app) fetch()                                { a.repository().fetch() }
func (a *app) pull()                                 { a.repository().pull() }
func (a *app) push()                                 { a.repository().push() }
func (a *app) continueOp()                           { a.repository().continueOp() }
func (a *app) abortOp()                              { a.repository().abortOp() }
func (a *app) askNewBranch()                         { a.repository().askNewBranch() }
func (a *app) askStash(untracked bool)               { a.repository().askStash(untracked) }
func (a *app) openStashPicker()                      { a.repository().openStashPicker() }
func (a *app) openPRPicker()                         { a.repository().openPRPicker() }
func (a *app) openChecks()                           { a.repository().openChecks() }
func (a *app) groupEntries() [groupCount][]git.Entry { return a.repository().groupEntries() }
func (a *app) scmTitleActions(c *ui.Context)         { a.repository().scmTitleActions(c) }
func (a *app) chooseScmFile(f *diffFile) {
	ctx := a.repositoryForPath(f.path)
	if f.repoRoot != "" {
		ctx = a.repositoryForRoot(f.repoRoot)
	}
	ctx.changesContext().chooseScmFile(f)
}
func (a *app) stageAll()           { a.repository().stageAll() }
func (a *app) startAmend()         { a.repository().startAmend() }
func (a *app) undoCommit()         { a.repository().undoCommit() }
func (a *app) commit(push bool)    { a.repository().commit(push) }
func (a *app) writeMessage()       { a.repository().writeMessage() }
func (a *app) openBranchPicker()   { a.repository().openBranchPicker() }
func (a *app) openWorktreePicker() { a.repository().openWorktreePicker() }

func (a *app) gitFailed(err error) { a.repository().gitFailed(err) }
