package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"mayoi/internal/cli"

	"github.com/egoist/mygo"
)

// commandLine reports whether the mayoi script started Mayoi, as the
// command.
func commandLine() bool { return os.Getenv(cliEnv) != "" }

// attachConsole does nothing: the shell script starts a console executable.
func attachConsole() {}

// startApp starts the app the command is in, opening paths, with open, as
// the Finder would; a development build, in no app, runs itself again.
func startApp(paths []string) error {
	app := appLocation()
	if app == "" {
		return startDetached(paths)
	}
	if out, err := exec.Command("open", append([]string{"-a", app}, paths...)...).CombinedOutput(); err != nil {
		return fmt.Errorf("open: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// refreshCLI brings the mayoi command an older Mayoi installed up to
// date, for the options it has now. A development build, which mygo dev
// packages as a bundle too, leaves it to the installed Mayoi: it would
// point the command at itself.
func refreshCLI() {
	app := appLocation()
	if app == "" || !mygo.App.IsPackaged() || mygo.IsDev() {
		return
	}
	home, _ := os.UserHomeDir()
	go func() { cli.Refresh(cli.InstalledDirs(home, filepath.SplitList(os.Getenv("PATH"))), app) }()
}
