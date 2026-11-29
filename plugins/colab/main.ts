import { commands, editor, previews, process, settings, storage, window, workspace, type ViewNode } from "mayoi";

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

async function cli(args: string[], input?: string, timeout = 60000) {
  const executable = settings.get<string>("path") || "colab";
  const result = await process.run(executable, args, { input, timeout });
  // CLI transport errors can include a proxy token in a request URL.
  if (result.code !== 0) throw new Error("Colab " + args[0] + " failed (exit " + result.code + "). Check the CLI in a terminal.");
  return result.stdout.trim();
}

async function session(choose = false): Promise<Session | undefined> {
  const available: Session[] = [];
  for (const line of (await cli(["sessions"])).split("\n")) {
    const m = /^\[([^\]]+)\] (\S+) \| (.*)$/.exec(line);
    if (m && m[1] !== "?") available.push({ label: m[1], endpoint: m[2], description: m[3] });
  }
  if (!available.length) throw new Error("No named Colab session. Set one up with the Google Colab CLI first.");
  const previous = storage.get<Session>("session", { folder: true });
  const match = available.find(s => s.label === previous?.label && s.endpoint === previous?.endpoint);
  if (match && !choose) return match;
  const picked = await window.pick(available, { placeholder: "Choose an existing Colab session" });
  if (picked) storage.set("session", picked, { folder: true });
  return picked;
}

function command(id: string, run: () => Promise<void>) {
  commands.register("colab." + id, async () => {
    try {
      if (await workspace.isRemote()) throw new Error("Open a local folder to use the local Colab CLI.");
      await run();
    } catch (e) {
      await window.fail(String(e));
    }
  });
}

command("connect", async () => {
  const s = await session(true);
  if (s) await window.notify("Selected Colab session " + s.label);
});

command("usage", async () => {
  await window.openText(await cli(["usage"]), { title: "Colab Compute Units", key: "usage" });
});

const running = new Set<string>();

command("runCell", async () => {
  const ed = await editor.active();
  if (!ed || !ed.document.name.endsWith(".ipynb")) throw new Error("Open a .ipynb notebook first.");
  const options = cells(await ed.document.text()).map((c, i) => ({
    label: "Cell " + (i + 1), description: source(c).trim().split("\n")[0].slice(0, 100),
    code: source(c), kind: c.cell_type,
  })).filter(c => c.kind === "code" && c.code.trim());
  if (!options.length) throw new Error("This notebook has no code cells.");
  const s = await session();
  if (!s) return;
  const cell = await window.pick(options, { placeholder: "Run a code cell on " + s.label });
  if (!cell) return;
  if (running.has(s.endpoint)) throw new Error("A cell is already running on " + s.label);
  running.add(s.endpoint);
  // Registry commands expire after 30 minutes; a remote cell can take hours.
  void window.progress("Running " + cell.label + " on " + s.label, async () => {
    const output = await cli(["exec", "-s", s.label, "--timeout", "0"], cell.code, 86400000);
    await window.openText(output || "Cell finished.", { title: s.label + " · " + cell.label });
  }).catch(e => window.fail(String(e))).finally(() => running.delete(s.endpoint));
});

command("progress", async () => {
  const s = await session();
  if (!s) return;
  const path = await window.prompt({ title: "Remote job log path", value: storage.get<string>("logPath", { folder: true }) || "" });
  if (!path) return;
  storage.set("logPath", path, { folder: true });
  const output = await cli(["ssh", "-s", s.label, "--", "tail", "-c", "8192", "--", path]);
  await window.openText(output.replace(/\r/g, "\n"), { title: s.label + " · Job Log", key: "progress" });
});

command("download", async () => {
  const s = await session();
  if (!s) return;
  const root = await workspace.root();
  if (!root) throw new Error("Open a local folder for the download.");
  const path = await window.prompt({ title: "File to download (Jupyter contents path)" });
  if (!path) return;
  const name = path.split("/").pop();
  if (!name || name === "." || name === "..") throw new Error("Enter a file path.");
  // The CLI overwrites its destination. Isolate each transfer from existing files.
  const temp = await process.run("mktemp", ["-d", root + "/colab-download.XXXXXXXX"]);
  if (temp.code !== 0) throw new Error("Could not create a download folder.");
  const dir = temp.stdout.trim();
  const dest = dir + "/" + name;
  try {
    await window.progress("Downloading " + name, () => cli(["download", "-s", s.label, "--", path, dest], undefined, 1800000));
  } catch (e) {
    await process.run("rm", ["-f", dest]);
    await process.run("rmdir", [dir]);
    throw e;
  }
  await window.notify("Downloaded " + dest);
});
