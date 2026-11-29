package main

import (
	"path/filepath"
	"runtime"
	"strings"

	"mayoi/internal/remote"
)

// sameDocumentPath compares spellings without touching the filesystem on
// the UI thread. Remote hosts keep their case-sensitive path identity.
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
	return a == b || runtime.GOOS == "windows" && strings.EqualFold(a, b)
}
