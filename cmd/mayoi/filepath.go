package main

import (
	"path/filepath"
	"runtime"
	"strings"

	"mayoi/internal/remote"
)

// sameDocumentPath compares spellings without touching the filesystem on
// the UI thread. Remote hosts keep their case-sensitive path identity, and
// so do WSL shares, whose Linux files differ by case.
func sameDocumentPath(a, b string) bool {
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return false
	}
	if remote.Is(a) || remote.Is(b) {
		return remote.Clean(a) == remote.Clean(b)
	}
	a, b = filepath.Clean(a), filepath.Clean(b)
	return a == b || runtime.GOOS == "windows" && !onWSLShare(a) && strings.EqualFold(a, b)
}

// onWSLShare reports whether p is under \\wsl$ or \\wsl.localhost.
func onWSLShare(p string) bool {
	v := strings.ToLower(filepath.VolumeName(p))
	v = strings.Replace(v, `\\?\unc\`, `\\`, 1)
	return strings.HasPrefix(v, `\\wsl$\`) || strings.HasPrefix(v, `\\wsl.localhost\`)
}
