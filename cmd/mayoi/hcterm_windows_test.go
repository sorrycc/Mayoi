package main

import (
	"path/filepath"
	"testing"

	"mayoi/internal/settings"
)

func TestHCWindowsConfiguredPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "custom hc")
	writeFile(t, path+".exe", nil)
	if got := hcPathAt(path); got != path+".exe" {
		t.Errorf("hc at %q = %q, want %q", path, got, path+".exe")
	}

	// An explicitly configured folder takes precedence over its sibling executable.
	nested := filepath.Join(path, "herdr-core.exe")
	writeFile(t, nested, nil)
	if got := hcPathAt(path); got != nested {
		t.Errorf("hc in %q = %q, want %q", path, got, nested)
	}

	other := filepath.Join(dir, "custom.cmd")
	writeFile(t, other+".exe", nil)
	if got := hcPathAt(other); got != "" {
		t.Errorf("hc at %q = %q, want no match", other, got)
	}
}

// A running Mayoi can find a new Windows installation before PATH is refreshed.
func TestHCWindowsInstallDir(t *testing.T) {
	home, local, bin := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("PATH", bin)
	old := hcConfigNow.Swap(nil)
	t.Cleanup(func() { hcConfigNow.Store(old) })

	userBin := filepath.Join(home, ".local", "bin", "hc.exe")
	writeFile(t, userBin, nil)
	if got := hcPath(); got != userBin {
		t.Fatalf("hc %q with only ~/.local/bin, want %q", got, userBin)
	}
	installed := filepath.Join(local, "Programs", "herdr-core", "herdr-core.exe")
	writeFile(t, installed, nil)
	if got := hcPath(); got != installed {
		t.Fatalf("hc %q after installation, want %q", got, installed)
	}
	writeFile(t, filepath.Join(bin, "hc.exe"), nil)
	if got := hcPath(); got != "hc" {
		t.Fatalf("hc %q with hc on PATH, want hc", got)
	}
	setHCConfig(settings.Prefs{TerminalBackend: "hc", TerminalBackendHcPath: userBin})
	if got := hcPath(); got != userBin {
		t.Errorf("hc %q with a configured path, want %q", got, userBin)
	}
}
