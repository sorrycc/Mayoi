package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mayoi/locales"
)

// settleIgnored waits for the tree to know that Git ignores paths.
func settleIgnored(t *testing.T, hs *harness, paths ...string) {
	t.Helper()
	deadline := time.Now().Add(settleTimeout)
	for time.Now().Before(deadline) {
		known := len(paths) > 0
		for _, path := range paths {
			known = known && hs.a.isIgnored(path)
		}
		if known && !hs.a.ignoredRead.Running() && !hs.a.ignoredRead.Stale() {
			return
		}
		hs.settle()
	}
	t.Fatalf("ignored files not read: %v, want %q", hs.a.ignored, paths)
}

// settleNested waits for the folder's work trees, which it is not one of,
// to be found and read.
func settleNested(t *testing.T, hs *harness, count int) {
	t.Helper()
	deadline := time.Now().Add(settleTimeout)
	for time.Now().Before(deadline) {
		hs.settle()
		contexts := hs.a.repositories.contexts
		ready := len(contexts) == count+1 && !hs.a.repositories.scan.Running()
		for _, ctx := range contexts[min(1, len(contexts)):] {
			g := ctx.git
			ready = ready && !g.statusRead.Running() && !g.statusRead.Stale() && g.pending == 0 && g.busy == "" && g.status != nil
		}
		if ready {
			return
		}
	}
	t.Fatalf("work trees not found: want %d, got %+v", count, hs.a.repositories.contexts)
}

// A folder of projects, each its own work tree, lists them all in Source
// Control and commits in each (#17).
func TestNestedRepositories(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	hs := newHarness(t, true)
	a := hs.a
	var roots []string
	for _, name := range []string{"project-a", "project-b"} {
		root := hs.path(name)
		os.MkdirAll(root, 0o755)
		gitIn(t, root, "init", "-q", "-b", "main")
		gitIn(t, root, "config", "user.name", "t")
		gitIn(t, root, "config", "user.email", "t@t")
		os.WriteFile(filepath.Join(root, "f.txt"), []byte("one\n"), 0o644)
		os.WriteFile(filepath.Join(root, ".gitignore"), []byte("build/\n"), 0o644)
		gitIn(t, root, "add", ".")
		gitIn(t, root, "commit", "-q", "-m", "first")
		os.MkdirAll(filepath.Join(root, "build"), 0o755)
		os.WriteFile(filepath.Join(root, "build", "out.bin"), []byte("bin"), 0o644)
		roots = append(roots, root)
	}
	a.repositories.scan.Invalidate()
	a.showSourceControl()
	settleNested(t, hs, 2)
	if a.git.repo != nil {
		t.Fatalf("the folder is a work tree: %v", a.git.repo.Root)
	}
	// Each project's ignored files are faint in the Explorer, as a
	// folder that is one work tree's are.
	var builds []string
	for _, root := range roots {
		builds = append(builds, filepath.Join(root, "build"))
	}
	settleIgnored(t, hs, builds...)
	file := filepath.Join(roots[1], "f.txt")
	os.WriteFile(file, []byte("two\n"), 0o644)
	a.gitChanged()
	settleNested(t, hs, 2)
	b := a.repositoryForPath(file)
	if b.git.repo == nil || b.git.repo.Root != roots[1] || b.changeCount() != 1 {
		t.Fatalf("project-b: %+v", b.git.status)
	}
	if a.repository().git.repo == nil {
		t.Fatal("no repository for window commands")
	}
	if hs.tt.HasText(locales.ScmNoRepo()) || !hs.tt.HasText("project-a") || !hs.tt.HasText("project-b") {
		t.Fatalf("source control: %q", hs.tt.Texts())
	}
	hs.shot("nested-repositories")
	b.git.message = "in b"
	b.stage(file)
	settleNested(t, hs, 2)
	b.commit(false)
	settleNested(t, hs, 2)
	if got := strings.TrimSpace(gitIn(t, roots[1], "log", "-1", "--format=%s")); got != "in b" {
		t.Fatalf("project-b log: %q", got)
	}
	if got := strings.TrimSpace(gitIn(t, roots[0], "log", "-1", "--format=%s")); got != "first" {
		t.Fatalf("project-a log: %q", got)
	}
	// Saving a file in a project does not look for work trees again.
	a.diskChanged([]string{file}, nil)
	if a.repositories.scan.Stale() {
		t.Fatal("a file saved in a project rescans")
	}
	// A project cloned later is found: the watcher reports its folder,
	// whose .git it does not watch yet.
	c := hs.path("project-c")
	os.MkdirAll(c, 0o755)
	gitIn(t, c, "init", "-q")
	a.diskChanged([]string{c}, nil)
	if !a.repositories.scan.Stale() {
		t.Fatal("a project cloned does not rescan")
	}
	settleNested(t, hs, 3)
	// One removed is dropped.
	os.RemoveAll(c)
	a.diskChanged(nil, []string{c})
	if !a.repositories.scan.Stale() {
		t.Fatal("a project removed does not rescan")
	}
	settleNested(t, hs, 2)
}

// A folder with no work tree in or under it still offers to make one.
func TestNoNestedRepositories(t *testing.T) {
	hs := newHarness(t, true)
	hs.a.showSourceControl()
	hs.settle()
	if !hs.tt.HasText(locales.ScmNoRepo()) {
		t.Fatalf("source control: %q", hs.tt.Texts())
	}
}

// Discovery alone, with no file change, has the ignored files read again
// when the work trees it finds change, and not when they do not (#17).
func TestNestedIgnoredFollowsDiscovery(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	hs := newHarness(t, true)
	a := hs.a
	project := func(name string) string {
		root := hs.path(name)
		os.MkdirAll(filepath.Join(root, "build"), 0o755)
		gitIn(t, root, "init", "-q")
		os.WriteFile(filepath.Join(root, ".gitignore"), []byte("build/\n"), 0o644)
		os.WriteFile(filepath.Join(root, "build", "out.bin"), []byte("bin"), 0o644)
		return filepath.Join(root, "build")
	}
	aBuild, bBuild := project("project-a"), project("project-b")
	a.repositories.scan.Invalidate()
	a.showSourceControl()
	settleNested(t, hs, 2)
	settleIgnored(t, hs, aBuild, bBuild)
	a.repositories.scan.Invalidate()
	settleNested(t, hs, 2)
	if a.ignoredRead.Stale() || a.ignoredRead.Running() {
		t.Fatal("the same work trees found again read the ignored files again")
	}
	// project-b stops being a work tree: the watcher, which leaves .git
	// out, does not tell, and only discovery finds it gone.
	os.RemoveAll(filepath.Join(filepath.Dir(bBuild), ".git"))
	a.repositories.scan.Invalidate()
	settleNested(t, hs, 1)
	deadline := time.Now().Add(settleTimeout)
	for a.isIgnored(bBuild) && time.Now().Before(deadline) {
		hs.settle()
	}
	if a.isIgnored(bBuild) || !a.isIgnored(aBuild) {
		t.Fatalf("project-b, no work tree now, still dimmed: %v", a.ignored)
	}
}
