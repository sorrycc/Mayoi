package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// A folder of projects, each its own work tree, as in #17.
func TestNested(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{
		"a",                // a work tree
		"group/b",          // two deep
		"a/inner",          // inside a: not looked for
		"group/x/c",        // three deep: past the depth
		".hidden/d",        // hidden
		"node_modules/e",   // dependencies
		"plain/not-a-repo", // no .git
	} {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if rel == "plain/not-a-repo" {
			continue
		}
		if out, err := exec.Command("git", "-C", p, "init", "-q").CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", rel, err, out)
		}
	}
	// A .git that is not one is passed over.
	os.MkdirAll(filepath.Join(dir, "broken", ".git"), 0o755)
	repos, err := Nested(dir, NestedDepth)
	if err != nil {
		t.Fatal(err)
	}
	var roots []string
	for _, r := range repos {
		rel, _ := filepath.Rel(dir, r.Root)
		roots = append(roots, filepath.ToSlash(rel))
	}
	if len(roots) != 2 || roots[0] != "a" || roots[1] != "group/b" {
		t.Errorf("roots %q", roots)
	}
}

func TestNestedSkipsDirectoryLinks(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group := filepath.Join(dir, "reference-projects")
	repo := filepath.Join(group, "project-a")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	link := func(target, alias string) {
		t.Helper()
		if runtime.GOOS == "windows" {
			if out, err := exec.Command("cmd", "/c", "mklink", "/J", alias, target).CombinedOutput(); err != nil {
				t.Fatalf("mklink /J: %v: %s", err, out)
			}
		} else if err := os.Symlink(target, alias); err != nil {
			t.Fatal(err)
		}
	}
	link(repo, filepath.Join(dir, "current"))
	link(dir, filepath.Join(group, "loop"))

	repos, err := Nested(dir, 4)
	if err != nil {
		t.Fatal(err)
	}
	var roots []string
	for _, r := range repos {
		roots = append(roots, r.Root)
	}
	if len(roots) != 1 || roots[0] != repo {
		t.Fatalf("roots = %q, want only %q", roots, repo)
	}
}
