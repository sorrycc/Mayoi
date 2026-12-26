package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"mayoi/internal/plugin"
	"mayoi/internal/settings"
)

func setupProcessPluginHost(t *testing.T, dirs plugin.Dirs) (*app, *pluginHost) {
	t.Helper()
	root := t.TempDir()
	s := &settings.Settings{}
	a := &app{root: root, settings: s}
	host := newPluginHost(
		func() []*app { return []*app{a} },
		func(fn func()) { go fn() },
		func() *settings.Settings { return a.settings },
		func() {},
	)
	host.reg = plugin.New(dirs, host)
	host.reg.Version = "dev"
	oldPlugins := plugins
	plugins = host
	host.syncPrefs()
	host.reg.Load()
	t.Cleanup(func() {
		host.reg.Close()
		plugins = oldPlugins
	})
	return a, host
}

func TestPluginProcessSpawnLongLineOrderingAndCleanup(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}

	dir := filepath.Join(t.TempDir(), "plugins")
	pdir := filepath.Join(dir, "proc-test")
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "name": "proc-test",
  "main": "main.ts",
  "activation": ["onCommand"],
  "contributes": {
    "commands": [
      {"id": "proc-test.longline", "title": "Long line"},
      {"id": "proc-test.script", "title": "Script asset"},
      {"id": "proc-test.kill", "title": "Kill"},
      {"id": "proc-test.linger", "title": "Linger"},
      {"id": "proc-test.stdin", "title": "Stdin"},
      {"id": "proc-test.chunks", "title": "Chunks"}
    ]
  }
}`
	mainTS := `import { commands, process } from "mayoi";

commands.register("proc-test.longline", async () => {
  const proc = await process.spawn("python3", ["-u", "-c",
    "import sys; sys.stdout.write('A' * 1200000 + '\\n'); sys.stdout.flush(); sys.stderr.write('err-line\\n'); sys.stderr.flush()"
  ], { mode: "lines" });
  const events: string[] = [];
  let maxLen = 0;
  let sawErr = false;
  let exitCode = -1;
  await new Promise<void>((resolve) => {
    proc.onStdout((line) => {
      const trimmed = line.replace(/\r?\n$/, "");
      maxLen = Math.max(maxLen, trimmed.length);
      events.push("stdout:" + trimmed.length);
    });
    proc.onStderr((line) => {
      if (line.includes("err-line")) sawErr = true;
      events.push("stderr:" + line.trim());
    });
    proc.onExit((ev) => {
      exitCode = ev.code;
      events.push("exit:" + ev.code);
      resolve();
    });
  });
  return { maxLen, sawErr, exitCode, events };
});

commands.register("proc-test.script", async () => {
  const proc = await process.spawn("python3", ["-u"], {
    scriptAsset: "helper.py",
    env: { MAYOI_TEST_FLAG: "hello-env" },
    mode: "lines",
  });
  let out = "";
  let exitCode = -1;
  await new Promise<void>((resolve) => {
    proc.onStdout((line) => { out += line; });
    proc.onExit((ev) => { exitCode = ev.code; resolve(); });
  });
  const parsed = JSON.parse(out.trim());
  return { exitCode, scriptPath: parsed.scriptPath, flag: parsed.flag };
});

commands.register("proc-test.kill", async () => {
  const proc = await process.spawn("python3", ["-u"], {
    scriptAsset: "sleep.py",
    mode: "lines",
  });
  let scriptPath = "";
  await new Promise<void>((resolve) => {
    proc.onStdout((line) => {
      if (!scriptPath) {
        scriptPath = line.trim();
        resolve();
      }
    });
  });
  const interrupted = await proc.interrupt();
  await proc.kill();
  return { id: proc.id, scriptPath, interrupted };
});

commands.register("proc-test.linger", async () => {
  const proc = await process.spawn("python3", ["-u"], {
    scriptAsset: "sleep.py",
    mode: "lines",
  });
  let scriptPath = "";
  await new Promise<void>((resolve) => {
    proc.onStdout((line) => {
      if (!scriptPath) {
        scriptPath = line.trim();
        resolve();
      }
    });
  });
  return { id: proc.id, scriptPath };
});

commands.register("proc-test.stdin", async () => {
  const proc = await process.spawn("python3", ["-u", "-c",
    "import sys\nfor line in sys.stdin:\n    sys.stdout.write('echo:' + line)\n    sys.stdout.flush()\n"
  ], { mode: "lines" });
  const got: string[] = [];
  const exited = new Promise<number>((resolve) => {
    proc.onStdout((line) => got.push(line.trim()));
    proc.onExit((ev) => resolve(ev.code));
  });
  await proc.write("one\n");
  await proc.write("two\n");
  await proc.closeStdin();
  const code = await exited;
  return { got, code };
});

commands.register("proc-test.chunks", async () => {
  const proc = await process.spawn("python3", ["-u", "-c",
    "import sys; sys.stdout.write('X' * 70000); sys.stdout.flush()"
  ], { mode: "chunks" });
  let total = 0;
  await new Promise<void>((resolve) => {
    proc.onStdout((chunk) => { total += chunk.length; });
    proc.onExit(() => resolve());
  });
  return { total };
});
`
	helperPy := `import json, os, sys
print(json.dumps({"scriptPath": sys.argv[0], "flag": os.environ.get("MAYOI_TEST_FLAG", "")}), flush=True)
`
	sleepPy := `import sys, time
print(sys.argv[0], flush=True)
time.sleep(60)
`
	for name, body := range map[string]string{
		"plugin.json": manifest,
		"main.ts":     mainTS,
		"helper.py":   helperPy,
		"sleep.py":    sleepPy,
	} {
		if err := os.WriteFile(filepath.Join(pdir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	_, h := setupProcessPluginHost(t, plugin.Dirs{
		Plugins: dir,
		Storage: filepath.Join(t.TempDir(), "storage"),
	})

	// >1 MiB single line + stdout/stderr ordered strictly before exit.
	raw, err := h.reg.Run("proc-test.longline", nil)
	if err != nil {
		t.Fatalf("proc.longline failed: %v", err)
	}
	var longRes struct {
		MaxLen   int      `json:"maxLen"`
		SawErr   bool     `json:"sawErr"`
		ExitCode int      `json:"exitCode"`
		Events   []string `json:"events"`
	}
	if err := json.Unmarshal(raw, &longRes); err != nil {
		t.Fatalf("unmarshal longline: %v (%s)", err, raw)
	}
	if longRes.MaxLen != 1200000 || !longRes.SawErr || longRes.ExitCode != 0 {
		t.Fatalf("unexpected longline result: %+v", longRes)
	}
	if len(longRes.Events) < 3 || longRes.Events[len(longRes.Events)-1] != "exit:0" {
		t.Fatalf("expected stdout & stderr strictly before exit, got %v", longRes.Events)
	}

	// scriptAsset materialization, env injection, and cleanup on exit.
	raw, err = h.reg.Run("proc-test.script", nil)
	if err != nil {
		t.Fatalf("proc.script failed: %v", err)
	}
	var scriptRes struct {
		ExitCode   int    `json:"exitCode"`
		ScriptPath string `json:"scriptPath"`
		Flag       string `json:"flag"`
	}
	if err := json.Unmarshal(raw, &scriptRes); err != nil {
		t.Fatalf("unmarshal script: %v (%s)", err, raw)
	}
	if scriptRes.ExitCode != 0 || scriptRes.Flag != "hello-env" || scriptRes.ScriptPath == "" {
		t.Fatalf("unexpected script result: %+v", scriptRes)
	}
	if _, err := os.Stat(scriptRes.ScriptPath); !os.IsNotExist(err) {
		t.Fatalf("expected temp script %q deleted on exit, stat err=%v", scriptRes.ScriptPath, err)
	}

	// write / closeStdin round-trip.
	raw, err = h.reg.Run("proc-test.stdin", nil)
	if err != nil {
		t.Fatalf("proc.stdin failed: %v", err)
	}
	var stdinRes struct {
		Got  []string `json:"got"`
		Code int      `json:"code"`
	}
	if err := json.Unmarshal(raw, &stdinRes); err != nil {
		t.Fatalf("unmarshal stdin: %v (%s)", err, raw)
	}
	if stdinRes.Code != 0 || strings.Join(stdinRes.Got, ",") != "echo:one,echo:two" {
		t.Fatalf("unexpected stdin result: %+v", stdinRes)
	}

	// chunks mode.
	raw, err = h.reg.Run("proc-test.chunks", nil)
	if err != nil {
		t.Fatalf("proc.chunks failed: %v", err)
	}
	var chunksRes struct {
		Total int `json:"total"`
	}
	if err := json.Unmarshal(raw, &chunksRes); err != nil {
		t.Fatalf("unmarshal chunks: %v (%s)", err, raw)
	}
	if chunksRes.Total != 70000 {
		t.Fatalf("expected 70000 bytes in chunks mode, got %d", chunksRes.Total)
	}

	// interrupt + kill cleans up temp script and process table.
	raw, err = h.reg.Run("proc-test.kill", nil)
	if err != nil {
		t.Fatalf("proc.kill failed: %v", err)
	}
	var killRes struct {
		ID          string `json:"id"`
		ScriptPath  string `json:"scriptPath"`
		Interrupted bool   `json:"interrupted"`
	}
	if err := json.Unmarshal(raw, &killRes); err != nil {
		t.Fatalf("unmarshal kill: %v (%s)", err, raw)
	}
	if !killRes.Interrupted {
		t.Fatalf("expected Unix local interrupt to return true")
	}
	if _, err := os.Stat(killRes.ScriptPath); !os.IsNotExist(err) {
		t.Fatalf("expected temp script %q deleted after kill, stat err=%v", killRes.ScriptPath, err)
	}

	// Stale generation rejected on all process.* methods.
	p := h.reg.Plugin("proc-test")
	staleGen := p.Generation()
	h.reg.Restart("proc-test")
	if p.Generation() == staleGen {
		t.Fatalf("expected generation to advance after restart")
	}
	for _, tc := range []struct {
		method string
		args   string
	}{
		{"process.write", `{"id":"` + killRes.ID + `","data":"x"}`},
		{"process.closeStdin", `{"id":"` + killRes.ID + `"}`},
		{"process.interrupt", `{"id":"` + killRes.ID + `"}`},
		{"process.kill", `{"id":"` + killRes.ID + `"}`},
	} {
		if _, err := h.Call(p, staleGen, tc.method, json.RawMessage(tc.args)); err == nil {
			t.Errorf("expected stale generation error for %s", tc.method)
		}
	}

	// Stopping plugin kills lingering processes and cleans up temp script files.
	raw, err = h.reg.Run("proc-test.linger", nil)
	if err != nil {
		t.Fatalf("proc.linger failed: %v", err)
	}
	var lingerRes struct {
		ID         string `json:"id"`
		ScriptPath string `json:"scriptPath"`
	}
	if err := json.Unmarshal(raw, &lingerRes); err != nil {
		t.Fatalf("unmarshal linger: %v (%s)", err, raw)
	}
	h.reg.Reload("proc-test")
	h.mu.Lock()
	_, stillTracked := h.procs[lingerRes.ID]
	h.mu.Unlock()
	if stillTracked {
		t.Fatalf("expected lingering process %s removed on plugin stop", lingerRes.ID)
	}
	if _, err := os.Stat(lingerRes.ScriptPath); !os.IsNotExist(err) {
		t.Fatalf("expected lingering temp script %q deleted on plugin stop, stat err=%v", lingerRes.ScriptPath, err)
	}
}

func TestPluginProcessSpawnIsolationAndValidation(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	t.Setenv("MAYOI_TEST_REMOVE_ME", "inherited-value")

	dir := filepath.Join(t.TempDir(), "plugins")
	dirA := filepath.Join(dir, "owner-a")
	dirB := filepath.Join(dir, "owner-b")
	for _, d := range []string{dirA, dirB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]map[string]string{
		dirA: {
			"plugin.json": `{
  "name": "owner-a",
  "main": "main.ts",
  "activation": ["onCommand"],
  "contributes": {
    "commands": [
      {"id": "owner-a.unset", "title": "Unset env"},
      {"id": "owner-a.spawn", "title": "Spawn sleeper"}
    ]
  }
}`,
			"main.ts": `import { commands, process } from "mayoi";
commands.register("owner-a.unset", async () => {
  const proc = await process.spawn("python3", ["-u", "-c",
    "import os, sys; sys.stdout.write(repr(os.environ.get('MAYOI_TEST_REMOVE_ME')) + '\\n'); sys.stdout.flush()"
  ], { unsetEnv: ["MAYOI_TEST_REMOVE_ME"] });
  let out = "";
  await new Promise<void>((resolve) => {
    proc.onStdout((s) => { out += s; });
    proc.onExit(() => resolve());
  });
  return out.trim();
});
commands.register("owner-a.spawn", async () => {
  const proc = await process.spawn("python3", ["-u", "-c", "import time; time.sleep(60)"]);
  return proc.id;
});
`,
		},
		dirB: {
			"plugin.json": `{
  "name": "owner-b",
  "main": "main.ts",
  "activation": ["onCommand"],
  "contributes": {
    "commands": [
      {"id": "owner-b.ping", "title": "Ping"}
    ]
  }
}`,
			"main.ts": `import { commands } from "mayoi";
commands.register("owner-b.ping", () => "ok");
`,
		},
	}
	for pdir, fset := range files {
		for name, body := range fset {
			if err := os.WriteFile(filepath.Join(pdir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	_, h := setupProcessPluginHost(t, plugin.Dirs{
		Plugins: dir,
		Storage: filepath.Join(t.TempDir(), "storage"),
	})

	// unsetEnv removes an inherited environment variable.
	raw, err := h.reg.Run("owner-a.unset", nil)
	if err != nil {
		t.Fatalf("owner-a.unset failed: %v", err)
	}
	if string(raw) != `"None"` {
		t.Fatalf("expected unsetEnv var to be None, got %s", raw)
	}

	// Cross-plugin ownership isolation.
	idRaw, err := h.reg.Run("owner-a.spawn", nil)
	if err != nil {
		t.Fatalf("owner-a.spawn failed: %v", err)
	}
	var procID string
	if err := json.Unmarshal(idRaw, &procID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.reg.Run("owner-b.ping", nil); err != nil {
		t.Fatalf("owner-b.ping failed: %v", err)
	}
	pluginA := h.reg.Plugin("owner-a")
	pluginB := h.reg.Plugin("owner-b")
	genB := pluginB.Generation()
	for _, tc := range []struct {
		method string
		args   string
	}{
		{"process.write", `{"id":"` + procID + `","data":"hi\n"}`},
		{"process.kill", `{"id":"` + procID + `"}`},
	} {
		if _, err := h.Call(pluginB, genB, tc.method, json.RawMessage(tc.args)); err == nil || !strings.Contains(err.Error(), "unknown process") {
			t.Errorf("expected unknown process error for plugin B %s, got %v", tc.method, err)
		}
	}
	// Owner A can still kill its own process cleanly.
	if _, err := h.Call(pluginA, pluginA.Generation(), "process.kill", json.RawMessage(`{"id":"`+procID+`"}`)); err != nil {
		t.Fatalf("owner A kill failed: %v", err)
	}

	// Invalid scriptAsset paths are rejected.
	for _, badAsset := range []string{"../escape.py", "/etc/passwd", "dir/"} {
		args, _ := json.Marshal(map[string]any{
			"command":     "python3",
			"scriptAsset": badAsset,
		})
		if _, err := h.Call(pluginA, pluginA.Generation(), "process.spawn", args); err == nil || !strings.Contains(err.Error(), "invalid scriptAsset") {
			t.Errorf("expected invalid scriptAsset error for %q, got %v", badAsset, err)
		}
	}
}
