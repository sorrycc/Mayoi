package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"mayoi/internal/plugin"
	"mayoi/internal/remote"
	"mayoi/internal/vfs"
)

const (
	pluginProcessReadBufSize  = 64 << 10
	pluginProcessChunkBufSize = 32 << 10
	pluginProcessTermWait     = 500 * time.Millisecond
	pluginProcessKillWait     = 2 * time.Second
)

type managedProcess struct {
	id         string
	plugin     *plugin.Plugin
	generation uint64
	cmd        *exec.Cmd
	isRemote   bool

	stdin       io.WriteCloser
	writeMu     sync.Mutex
	stdinClosed bool

	cleanupOnce sync.Once
	cleanupFn   func()

	exitOnce sync.Once
	done     chan struct{}
	host     *pluginHost
}

func (mp *managedProcess) cleanupTemp() {
	mp.cleanupOnce.Do(func() {
		if mp.cleanupFn != nil {
			mp.cleanupFn()
		}
	})
}

func (mp *managedProcess) closeStdin() {
	mp.writeMu.Lock()
	if mp.stdinClosed || mp.stdin == nil {
		mp.writeMu.Unlock()
		return
	}
	mp.stdinClosed = true
	in := mp.stdin
	mp.writeMu.Unlock()
	_ = in.Close()
}

func (mp *managedProcess) write(data string) error {
	mp.writeMu.Lock()
	defer mp.writeMu.Unlock()
	if mp.stdinClosed || mp.stdin == nil {
		return errors.New("process stdin is closed")
	}
	_, err := io.WriteString(mp.stdin, data)
	return err
}

func (mp *managedProcess) interrupt() bool {
	if mp.isRemote || runtime.GOOS == "windows" || mp.cmd == nil || mp.cmd.Process == nil {
		return false
	}
	return mp.cmd.Process.Signal(os.Interrupt) == nil
}

func (mp *managedProcess) kill() {
	mp.closeStdin()
	if mp.cmd != nil && mp.cmd.Process != nil {
		if !mp.isRemote && runtime.GOOS != "windows" {
			_ = mp.cmd.Process.Signal(syscall.SIGTERM)
			select {
			case <-mp.done:
				mp.cleanupTemp()
				return
			case <-time.After(pluginProcessTermWait):
			}
		}
		_ = mp.cmd.Process.Kill()
		select {
		case <-mp.done:
		case <-time.After(pluginProcessKillWait):
		}
	}
	mp.cleanupTemp()
}

func (mp *managedProcess) finish(waitErr error) {
	mp.exitOnce.Do(func() {
		mp.closeStdin()

		mp.host.mu.Lock()
		if cur, ok := mp.host.procs[mp.id]; ok && cur == mp {
			delete(mp.host.procs, mp.id)
		}
		mp.host.mu.Unlock()

		mp.cleanupTemp()

		code := 0
		payload := map[string]any{
			"id":    mp.id,
			"event": "exit",
		}
		if waitErr != nil {
			var ee *exec.ExitError
			if errors.As(waitErr, &ee) {
				code = ee.ExitCode()
				if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
					payload["signal"] = ws.Signal().String()
				}
			} else {
				code = -1
				payload["error"] = waitErr.Error()
			}
		}
		payload["code"] = code

		close(mp.done)
		mp.plugin.Notify(mp.generation, "process.event", payload)
	})
}

func (h *pluginHost) validateProcessGen(p *plugin.Plugin, generation uint64) error {
	if p == nil {
		return errors.New("process call requires a plugin owner")
	}
	if generation == 0 || p.Generation() != generation {
		return errors.New("plugin runtime stopped")
	}
	return nil
}

func (h *pluginHost) ownedProcess(p *plugin.Plugin, generation uint64, id string) (*managedProcess, error) {
	if err := h.validateProcessGen(p, generation); err != nil {
		return nil, err
	}
	if id == "" {
		return nil, errors.New("process id is empty")
	}
	h.mu.Lock()
	mp := h.procs[id]
	h.mu.Unlock()
	if mp == nil || mp.plugin.Name != p.Name || mp.generation != generation {
		return nil, fmt.Errorf("unknown process %s", id)
	}
	return mp, nil
}

func (h *pluginHost) resolveProcessCwd(windowID uint64, rawCwd string) (string, error) {
	v, err := h.inWindow(windowID, func(a *app) (any, error) {
		if rawCwd == "" {
			return a.root, nil
		}
		return pluginPath(a, rawCwd)
	})
	if err != nil {
		return "", err
	}
	return v.(string), nil
}

func (h *pluginHost) materializeScriptAsset(p *plugin.Plugin, cwd, asset string) (string, func(), error) {
	if !fs.ValidPath(asset) || asset == "." || strings.HasSuffix(asset, "/") || strings.ContainsRune(asset, '\\') {
		return "", nil, fmt.Errorf("invalid scriptAsset %q", asset)
	}
	fsys := p.FS()
	if fsys == nil {
		return "", nil, fmt.Errorf("plugin %s has no filesystem for scriptAsset %q", p.Name, asset)
	}
	data, err := fs.ReadFile(fsys, asset)
	if err != nil {
		return "", nil, fmt.Errorf("read scriptAsset %q: %w", asset, err)
	}
	base := path.Base(asset)

	if c, _, ok := remote.Lookup(cwd); ok {
		seq := h.procSeq.Add(1)
		remoteFile := fmt.Sprintf("/tmp/mayoi-plugin-%d-%d-%s", os.Getpid(), seq, base)
		remoteVFSPath := c.Path(remoteFile)
		if _, err := vfs.WriteFile(remoteVFSPath, data, 0o600); err != nil {
			return "", nil, fmt.Errorf("materialize remote scriptAsset %q: %w", asset, err)
		}
		return remoteFile, func() { _ = vfs.RemoveAll(remoteVFSPath) }, nil
	}

	f, err := os.CreateTemp("", "mayoi-plugin-*-"+base)
	if err != nil {
		return "", nil, fmt.Errorf("create temp scriptAsset %q: %w", asset, err)
	}
	tmpPath := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return "", nil, fmt.Errorf("write temp scriptAsset %q: %w", asset, err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", nil, fmt.Errorf("close temp scriptAsset %q: %w", asset, err)
	}
	_ = os.Chmod(tmpPath, 0o600)
	return tmpPath, func() { _ = os.Remove(tmpPath) }, nil
}

func formatProcessEnv(env map[string]string) []string {
	if len(env) == 0 {
		return nil
	}
	out := make([]string, 0, len(env))
	for _, k := range slices.Sorted(maps.Keys(env)) {
		out = append(out, k+"="+env[k])
	}
	return out
}

func (h *pluginHost) processSpawn(p *plugin.Plugin, generation, windowID uint64, raw json.RawMessage) (any, error) {
	if err := h.validateProcessGen(p, generation); err != nil {
		return nil, err
	}
	var args struct {
		Command     string            `json:"command"`
		Args        []string          `json:"args"`
		Cwd         string            `json:"cwd"`
		Env         map[string]string `json:"env"`
		UnsetEnv    []string          `json:"unsetEnv"`
		Mode        string            `json:"mode"`
		ScriptAsset string            `json:"scriptAsset"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, fmt.Errorf("process.spawn: %w", err)
		}
	}
	if args.Command == "" {
		return nil, errors.New("process.spawn: no command")
	}
	mode := args.Mode
	if mode == "" {
		mode = "lines"
	}
	if mode != "lines" && mode != "chunks" {
		return nil, fmt.Errorf("process.spawn: invalid mode %q", mode)
	}

	cwd, err := h.resolveProcessCwd(windowID, args.Cwd)
	if err != nil {
		return nil, err
	}

	cmdArgs := slices.Clone(args.Args)
	var (
		cleanupFn func()
		stdin     io.WriteCloser
		stdout    io.ReadCloser
		stderr    io.ReadCloser
		started   bool
	)
	defer func() {
		if started {
			return
		}
		if stdin != nil {
			_ = stdin.Close()
		}
		if stdout != nil {
			_ = stdout.Close()
		}
		if stderr != nil {
			_ = stderr.Close()
		}
		if cleanupFn != nil {
			cleanupFn()
		}
	}()
	if args.ScriptAsset != "" {
		scriptPath, cleanup, err := h.materializeScriptAsset(p, cwd, args.ScriptAsset)
		if err != nil {
			return nil, err
		}
		cleanupFn = cleanup
		cmdArgs = append(cmdArgs, scriptPath)
	}

	cmd, err := vfs.CommandEnvironment(cwd, formatProcessEnv(args.Env), args.UnsetEnv, nil, args.Command, cmdArgs...)
	if err != nil {
		return nil, err
	}

	stdin, err = cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err = cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err = cmd.StderrPipe()
	if err != nil {
		return nil, err
	}

	if err := h.validateProcessGen(p, generation); err != nil {
		return nil, err
	}

	if err := cmd.Start(); err != nil {
		return nil, err
	}
	started = true

	id := fmt.Sprintf("proc-%d", h.procSeq.Add(1))
	mp := &managedProcess{
		id:         id,
		plugin:     p,
		generation: generation,
		cmd:        cmd,
		isRemote:   vfs.IsRemote(cwd),
		stdin:      stdin,
		cleanupFn:  cleanupFn,
		done:       make(chan struct{}),
		host:       h,
	}

	h.mu.Lock()
	if p.Generation() != generation {
		h.mu.Unlock()
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
		mp.cleanupTemp()
		return nil, errors.New("plugin runtime stopped")
	}
	if h.procs == nil {
		h.procs = map[string]*managedProcess{}
	}
	h.procs[id] = mp
	h.mu.Unlock()

	var stdoutWG, stderrWG sync.WaitGroup
	stdoutWG.Add(1)
	go func() {
		defer stdoutWG.Done()
		streamProcessPipe(mp, "stdout", stdout, mode)
	}()
	stderrWG.Add(1)
	go func() {
		defer stderrWG.Done()
		streamProcessPipe(mp, "stderr", stderr, mode)
	}()
	go func() {
		stdoutWG.Wait()
		stderrWG.Wait()
		mp.finish(cmd.Wait())
	}()

	return map[string]any{"id": id}, nil
}

func streamProcessPipe(mp *managedProcess, stream string, r io.Reader, mode string) {
	if mode == "chunks" {
		buf := make([]byte, pluginProcessChunkBufSize)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				mp.plugin.Notify(mp.generation, "process.event", map[string]any{
					"id":    mp.id,
					"event": stream,
					"data":  string(buf[:n]),
				})
			}
			if err != nil {
				return
			}
		}
	}

	// "lines" mode uses bufio.Reader.ReadBytes('\n') with no 64 KiB line limit.
	br := bufio.NewReaderSize(r, pluginProcessReadBufSize)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			mp.plugin.Notify(mp.generation, "process.event", map[string]any{
				"id":    mp.id,
				"event": stream,
				"data":  string(line),
			})
		}
		if err != nil {
			return
		}
	}
}

func (h *pluginHost) processWrite(p *plugin.Plugin, generation uint64, raw json.RawMessage) (any, error) {
	var args struct {
		ID   string `json:"id"`
		Data string `json:"data"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, fmt.Errorf("process.write: %w", err)
	}
	mp, err := h.ownedProcess(p, generation, args.ID)
	if err != nil {
		return nil, err
	}
	if err := mp.write(args.Data); err != nil {
		return nil, err
	}
	return nil, nil
}

func (h *pluginHost) processCloseStdin(p *plugin.Plugin, generation uint64, id string) (any, error) {
	mp, err := h.ownedProcess(p, generation, id)
	if err != nil {
		return nil, err
	}
	mp.closeStdin()
	return nil, nil
}

func (h *pluginHost) processInterrupt(p *plugin.Plugin, generation uint64, id string) (any, error) {
	mp, err := h.ownedProcess(p, generation, id)
	if err != nil {
		return nil, err
	}
	return mp.interrupt(), nil
}

func (h *pluginHost) processKill(p *plugin.Plugin, generation uint64, id string) (any, error) {
	mp, err := h.ownedProcess(p, generation, id)
	if err != nil {
		return nil, err
	}
	mp.kill()
	return nil, nil
}

// stopPluginProcesses kills subprocesses owned by p at gen and removes temp scripts.
func (h *pluginHost) stopPluginProcesses(p *plugin.Plugin, gen uint64) {
	if p == nil {
		return
	}
	var owned []*managedProcess
	h.mu.Lock()
	for id, mp := range h.procs {
		if mp.plugin.Name == p.Name && mp.generation == gen {
			owned = append(owned, mp)
			delete(h.procs, id)
		}
	}
	h.mu.Unlock()
	for _, mp := range owned {
		mp.kill()
	}
}
