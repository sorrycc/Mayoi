import { commands, editor, previews, process, settings, storage, window, workspace, type CommandContext, type ViewNode } from "mayoi";

interface Cell { cell_type: string; source: string | string[] }
interface Session { label: string; description: string; endpoint: string }

function cells(text: string): Cell[] {
  const nb = JSON.parse(text);
  if (nb.nbformat !== 4 || !Array.isArray(nb.cells)) throw new Error("Expected a version 4 Jupyter notebook.");
  for (const c of nb.cells) {
    if (!c || typeof c.cell_type !== "string" || !(typeof c.source === "string" ||
        (Array.isArray(c.source) && c.source.every((line: unknown) => typeof line === "string")))) {
      throw new Error("Invalid notebook cell.");
    }
  }
  return nb.cells;
}

function source(cell: Cell): string {
  return Array.isArray(cell.source) ? cell.source.join("") : cell.source;
}

previews.register("colab.notebook", (text): ViewNode => {
  try {
    const children: ViewNode[] = [];
    for (const cell of cells(text)) {
      children.push({ type: "text", text: cell.cell_type, muted: true });
      children.push(cell.cell_type === "code" ? { type: "code", text: source(cell) } : { type: "text", text: source(cell) });
    }
    return children.length ? { type: "stack", children } : { type: "empty", text: "Empty notebook" };
  } catch (e) {
    return { type: "empty", text: String(e) };
  }
});

interface Origin { root: string; windowId: number; document?: CommandContext["document"] }

async function cli(origin: Origin, args: string[], timeout = 60000) {
  const executable = settings.get<string>("path") || "colab";
  const result = await process.run(executable, args, { cwd: origin.root, timeout });
  if (result.code !== 0 && args[0] === "download" && result.stdout.includes("File or directory not found:")) {
    throw new Error("File not found. Enter its full runtime path, for example /content/output.png.");
  }
  // CLI transport errors can include a proxy token in a request URL.
  if (result.code !== 0 && (result.stdout + result.stderr).includes("Enter the authorization code")) {
    throw new Error("Sign in first by running colab usage in a local terminal, then retry here.");
  }
  if (result.code !== 0) throw new Error("Colab " + args[0] + " failed (exit " + result.code + "). Check the CLI in a terminal.");
  return result.stdout.trim();
}

async function withTempDir<T>(origin: Origin, files: string[], run: (dir: string) => Promise<T>): Promise<T> {
  const opts = { cwd: origin.root };
  const temp = await process.run("mktemp", ["-d", "/tmp/mayoi-colab.XXXXXXXX"], opts);
  if (temp.code !== 0) throw new Error("Could not create a private temporary folder.");
  const dir = temp.stdout.trim();
  try {
    return await run(dir);
  } finally {
    const removed = await process.run("rm", ["-f", ...files.map(file => dir + "/" + file)], opts);
    const empty = await process.run("rmdir", [dir], opts);
    if (removed.code || empty.code) throw new Error("Could not clean up temporary Colab files in " + dir);
  }
}

async function session(origin: Origin, choose = false): Promise<Session | undefined> {
  const available: Session[] = [];
  let unnamed = false;
  const listing = await window.progress("Finding Colab sessions", () => cli(origin, ["sessions"]));
  for (const line of listing.split("\n")) {
    const m = /^\[([^\]]+)\] (\S+) \| (.*)$/.exec(line);
    if (m?.[1] === "?") unnamed = true;
    if (m && m[1] !== "?") available.push({ label: m[1], endpoint: m[2], description: m[3] });
  }
  const browserHint = "Browser-only sessions cannot be attached. A new CLI session starts a separate runtime.";
  if (!available.length && unnamed) throw new Error(browserHint);
  if (!available.length) throw new Error("No named Colab session. Set one up with the Google Colab CLI first.");
  const previous = storage.get<Session>("session:" + origin.root);
  const match = available.find(s => s.label === previous?.label && s.endpoint === previous?.endpoint);
  if (match && !choose) return match;
  const picked = await window.pick(available, { windowId: origin.windowId, placeholder: unnamed ? "Select a named CLI session. " + browserHint : "Choose an existing Colab session" });
  if (picked) storage.set("session:" + origin.root, picked);
  return picked;
}

function command(id: string, run: (origin: Origin) => Promise<void>) {
  commands.register("colab." + id, async (_, context) => {
    try {
      if (!context?.windowId) throw new Error("Run this command from a Mayoi window.");
      const root = await workspace.root(context);
      if (!root || /^\/(ssh|wsl):/.test(root)) throw new Error("Open a local folder to use Colab.");
      await run({ root, windowId: context.windowId, document: context.document });
    } catch (e) {
      await window.fail(String(e), context);
    }
  });
}

command("connect", async (origin) => {
  const s = await session(origin, true);
  if (s) await window.notify("Selected Colab session " + s.label, origin);
});

command("usage", async (origin) => {
  await window.openText(await cli(origin, ["usage"]), { windowId: origin.windowId, title: "Colab Compute Units", key: "usage" });
});

const running = new Set<string>();

command("runCell", async (origin) => {
  const doc = origin.document ? await workspace.document(origin.document) : (await editor.active(origin))?.document;
  if (!doc || !doc.name.endsWith(".ipynb")) throw new Error("Open a .ipynb notebook first.");
  const options = cells(await doc.text()).map((c, i) => ({
    label: "Cell " + (i + 1), description: source(c).trim().split("\n")[0].slice(0, 100),
    code: source(c), kind: c.cell_type,
  })).filter(c => c.kind === "code" && c.code.trim());
  if (!options.length) throw new Error("This notebook has no code cells.");
  const s = await session(origin);
  if (!s) return;
  const cell = await window.pick(options, { windowId: origin.windowId, placeholder: "Run a code cell on " + s.label });
  if (!cell) return;
  if (running.has(s.endpoint)) throw new Error("A cell is already running on " + s.label);
  running.add(s.endpoint);
  // Registry commands expire after 30 minutes; a remote cell can take hours.
  void window.progress("Running " + cell.label + " on " + s.label, async () => {
    // CLI 0.8.0 can exit zero after a kernel error. Its output notebook retains the Jupyter error record.
    await withTempDir(origin, ["cell.ipynb", "cell_output.ipynb"], async dir => {
      const input = dir + "/cell.ipynb", result = dir + "/cell_output.ipynb";
      const notebookCell = { cell_type: "code", source: cell.code, metadata: {}, execution_count: null, outputs: [] };
      await workspace.writeFile(input, JSON.stringify({ nbformat: 4, nbformat_minor: 4, metadata: {}, cells: [notebookCell] }));
      const exec = await process.run(settings.get<string>("path") || "colab",
        ["exec", "-s", s.label, "--timeout", "0", "-f", input], { cwd: origin.root, timeout: 86400000 });
      if (!(await workspace.stat(result))) throw new Error("No execution result from Colab (exit " + exec.code + "). Check the CLI in a terminal.");
      const outputs = JSON.parse(await workspace.readFile(result)).cells[0].outputs;
      const lines: string[] = [];
      let failed = false;
      for (const out of outputs) {
        if (out.output_type === "error") {
          failed = true;
          lines.push("Cell failed: " + (/^[A-Za-z_][A-Za-z0-9_.]{0,80}$/.test(out.ename) ? out.ename : "kernel error"));
        } else {
          const text = out.text ?? out.data?.["text/plain"];
          if (text) lines.push(Array.isArray(text) ? text.join("") : text);
        }
      }
      if (exec.code !== 0 && !failed) throw new Error("Colab execution failed (exit " + exec.code + "). Check the CLI in a terminal.");
      await window.openText(lines.join("\n").trim() || "Cell finished.", { windowId: origin.windowId, title: s.label + " · " + cell.label });
    });
  }).catch(e => window.fail(String(e), origin)).finally(() => running.delete(s.endpoint));
});

command("progress", async (origin) => {
  const s = await session(origin);
  if (!s) return;
  const path = await window.prompt({ windowId: origin.windowId, title: "Remote job log path", value: storage.get<string>("logPath:" + origin.root) || "" });
  if (!path) return;
  storage.set("logPath:" + origin.root, path);
  const output = await window.progress("Reading Colab job log", () => withTempDir(origin, ["key", "key.pub"], async dir => {
    // Colab registers this public key for the SSH connection. Keep personal keys out of the job.
    const key = dir + "/key";
    const generated = await process.run("ssh-keygen", ["-q", "-t", "ed25519", "-N", "", "-C", "mayoi-colab", "-f", key], { cwd: origin.root });
    if (generated.code !== 0) throw new Error("Could not create a temporary SSH key for this log read.");
    return cli(origin, ["ssh", "-s", s.label, "--identity", key, "--", "tail", "-c", "8192", "--", path]);
  }));
  await window.openText(output.replace(/\r/g, "\n"), { windowId: origin.windowId, title: s.label + " · Job Log", key: "progress" });
});

command("download", async (origin) => {
  const s = await session(origin);
  if (!s) return;
  const root = origin.root;
  const path = await window.prompt({ windowId: origin.windowId, title: "File to download", placeholder: "/content/output.png" });
  if (!path) return;
  const name = path.split("/").pop();
  if (!name || name === "." || name === "..") throw new Error("Enter a file path.");
  // The CLI overwrites its destination. Isolate each transfer from existing files.
  const temp = await process.run("mktemp", ["-d", root + "/colab-download.XXXXXXXX"], { cwd: root });
  if (temp.code !== 0) throw new Error("Could not create a download folder.");
  const dir = temp.stdout.trim();
  const dest = dir + "/" + name;
  try {
    await window.progress("Downloading " + name, () => cli(origin, ["download", "-s", s.label, "--", path, dest], 1800000));
  } catch (e) {
    await process.run("rm", ["-f", dest], { cwd: root });
    await process.run("rmdir", [dir], { cwd: root });
    throw e;
  }
  await window.notify("Downloaded " + dest, origin);
});
