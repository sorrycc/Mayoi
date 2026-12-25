package git

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPruneMissingWorktree(t *testing.T) {
	r, git := repo(t)
	path := filepath.Join(t.TempDir(), "gone")
	git("worktree", "add", "-b", "topic", path)
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	var occupied *WorktreeInUse
	if err := r.Switch("topic", false); !errors.As(err, &occupied) {
		t.Fatalf("switch to the branch of a missing worktree: %v", err)
	}
	if err := r.PruneWorktrees(); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch("topic", false); err != nil {
		t.Fatalf("switch after pruning: %v", err)
	}
}

// Git before 2.36 lists worktrees a field a line, with no -z, and a path
// with a newline in it over two lines.
func TestNulRecords(t *testing.T) {
	out := "worktree /r\nHEAD 8d66\nbranch refs/heads/main\n\n" +
		"worktree /w/plain\nHEAD 8d66\nbranch refs/heads/plain\n\n" +
		"worktree /w/work tree\nquoted\"name\nHEAD 8d66\nbranch refs/heads/topic\n\n" +
		"worktree /bare\nbare\n\n"
	want := "worktree /r\x00HEAD 8d66\x00branch refs/heads/main\x00\x00" +
		"worktree /w/plain\x00HEAD 8d66\x00branch refs/heads/plain\x00\x00" +
		"worktree /w/work tree\nquoted\"name\x00HEAD 8d66\x00branch refs/heads/topic\x00\x00" +
		"worktree /bare\x00bare\x00\x00"
	got := nulRecords(out)
	if got != want {
		t.Fatalf("nulRecords:\n%q\nwant\n%q", got, want)
	}
	if p := worktreeForBranch(got, "topic"); p != "/w/work tree\nquoted\"name" {
		t.Errorf("topic is in %q", p)
	}
	if p := worktreeForBranch(got, "plain"); p != "/w/plain" {
		t.Errorf("plain is in %q", p)
	}
}

// A worktree record is its fields up to the empty field that ends it, and
// a bare or detached one has no branch.
func TestParseWorktrees(t *testing.T) {
	out := "worktree /r\x00HEAD 8d66\x00branch refs/heads/main\x00\x00" +
		"worktree /w/det\x00HEAD 8d66\x00detached\x00\x00" +
		"worktree /bare\x00bare\x00\x00" +
		"worktree /w/lock\x00HEAD 8d66\x00branch refs/heads/topic\x00locked why\x00\x00" +
		"worktree /w/gone\x00HEAD 8d66\x00branch refs/heads/gone\x00prunable moved\x00\x00"
	got := parseWorktrees(out)
	want := []Worktree{
		{Path: "/r", Head: "8d66", Branch: "main"},
		{Path: "/w/det", Head: "8d66", Detached: true},
		{Path: "/bare", Bare: true},
		{Path: "/w/lock", Head: "8d66", Branch: "topic", Locked: true},
		{Path: "/w/gone", Head: "8d66", Branch: "gone", Prunable: true},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d worktrees, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("worktree %d: %+v, want %+v", i, got[i], want[i])
		}
	}
}

// A worktree's folder is beside the main one, named by the branch with its
// slashes made dashes; a folder on a remote host keeps its posix separators.
func TestWorktreeFolder(t *testing.T) {
	for _, c := range []struct {
		name, main string
		remote     bool
		want       string
	}{
		{"feature/x", filepath.FromSlash("/w/repo"), false, filepath.FromSlash("/w/repo.worktrees/feature-x")},
		{"topic", filepath.FromSlash("/w/main/repo"), false, filepath.FromSlash("/w/main/repo.worktrees/topic")},
		{"a/b/c", "/srv/repo", true, "/srv/repo.worktrees/a-b-c"},
		{"topic", "/srv/repo", true, "/srv/repo.worktrees/topic"},
	} {
		if got := worktreeFolder(c.remote, c.main, c.name); got != c.want {
			t.Errorf("worktreeFolder(%v, %q, %q) = %q, want %q", c.remote, c.main, c.name, got, c.want)
		}
	}
}
