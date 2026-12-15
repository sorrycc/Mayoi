package main

import (
	"path"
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
	_, _, ok := wslShare(p)
	return ok
}

// wslShare splits p, a path under \\wsl.localhost or \\wsl$, where Windows
// reaches the files of a WSL distribution, into the distribution and the
// path inside it, with slashes: \\wsl.localhost\Ubuntu\home\me is Ubuntu
// and /home/me. It is false for any other path.
func wslShare(p string) (distro, rpath string, ok bool) {
	s := strings.ReplaceAll(p, "/", `\`)
	if len(s) >= 8 && strings.EqualFold(s[:8], `\\?\UNC\`) {
		s = `\\` + s[8:]
	}
	var rest string
	for _, host := range []string{`\\wsl.localhost\`, `\\wsl$\`} {
		if len(s) > len(host) && strings.EqualFold(s[:len(host)], host) {
			rest = s[len(host):]
			break
		}
	}
	distro, rest, _ = strings.Cut(rest, `\`)
	if distro == "" {
		return "", "", false
	}
	return distro, path.Clean("/" + strings.ReplaceAll(rest, `\`, "/")), true
}

// fromWSLShare is p as Mayoi opens a folder or file it is given: one on a
// WSL share as its WSL folder has it, /wsl:Ubuntu/home/me for
// \\wsl.localhost\Ubuntu\home\me, where git, search, language servers
// and the terminal run in the distribution. Through the share the folder
// would be one of Windows, whose git refuses its repository as owned by
// someone else. Other paths, and all where wsl cannot run, stay as they are.
func fromWSLShare(p string) string {
	if distro, rp, ok := wslShare(p); ok && wslAvailable() {
		return remote.WSLPath(distro, rp)
	}
	return p
}
