import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const spawned = vi.hoisted(() => ({ calls: [] as unknown[] }));

vi.mock("child_process", () => ({
  execFile: (...args: unknown[]) => {
    spawned.calls.push(args);
    const callback = args[args.length - 1] as (
      error: unknown,
      out: { stdout: string; stderr: string },
    ) => void;
    callback(null, { stdout: "", stderr: "" });
    return {};
  },
}));

import { globFilesTool } from "core/tools/globFiles.js";
import { resetGrepPoolForTests } from "core/tools/nativeSearch/grep.js";
import { searchCodeTool } from "core/tools/searchCode.js";

let dir: string;
const previousCwd = process.cwd();
const previousBackend = process.env.TNT_SEARCH_BACKEND;

function write(relative: string, content = "x"): void {
  const full = path.join(dir, relative);
  fs.mkdirSync(path.dirname(full), { recursive: true });
  fs.writeFileSync(full, content);
}

beforeEach(() => {
  dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "tnt-native-")));
  write(".gitignore", "generated/\n*.log\n");
  process.chdir(dir);
  delete process.env.TNT_SEARCH_BACKEND;
  spawned.calls.length = 0;
});

afterEach(() => {
  process.chdir(previousCwd);
  if (previousBackend === undefined) delete process.env.TNT_SEARCH_BACKEND;
  else process.env.TNT_SEARCH_BACKEND = previousBackend;
  resetGrepPoolForTests();
  fs.rmSync(dir, { recursive: true, force: true });
});

describe("in-process Search", () => {
  it("finds matches in files under the search root", async () => {
    write("src/app.ts", "const needle = 1;\nconst other = 2;\n");
    write("src/readme.md", "needle in markdown\n");

    const result = await searchCodeTool.run({ pattern: "needle", path: "." });

    expect(result).toContain(path.join(dir, "src/app.ts") + ":1:");
    expect(result).toContain(path.join(dir, "src/readme.md") + ":1:");
  });

  it("honours .gitignore in nested directories", async () => {
    write("src/.gitignore", "ignored.ts\n");
    write("src/keep.ts", "needle keep\n");
    write("src/ignored.ts", "needle ignored\n");
    write("generated/out.ts", "needle generated\n");

    const result = await searchCodeTool.run({ pattern: "needle", path: "." });

    expect(result).toContain("keep.ts");
    expect(result).not.toContain("ignored.ts");
    expect(result).not.toContain("generated");
  });

  it("applies ignore negation in order", async () => {
    write(".gitignore", "generated/\n*.log\n!keep.log\n");
    write("src/keep.log", "needle keep\n");
    write("src/drop.log", "needle drop\n");

    const result = await searchCodeTool.run({ pattern: "needle", path: "." });

    expect(result).toContain("keep.log");
    expect(result).not.toContain("drop.log");
  });

  it("skips binary files", async () => {
    write("src/app.ts", "needle text\n");
    fs.writeFileSync(
      path.join(dir, "src/blob.bin"),
      Buffer.from([0, 110, 101, 101, 100, 108, 101, 0]),
    );

    const result = await searchCodeTool.run({ pattern: "needle", path: "." });

    expect(result).toContain("app.ts");
    expect(result).not.toContain("blob.bin");
  });

  it("filters files by file_pattern and keeps regex semantics", async () => {
    write("src/a.ts", "const value = 42;\n");
    write("src/a.js", "const value = 42;\n");

    const result = await searchCodeTool.run({
      pattern: "value = \\d+",
      path: ".",
      file_pattern: "*.ts",
    });

    expect(result).toContain("a.ts");
    expect(result).not.toContain("a.js");
  });

  it("does not spawn a child process", async () => {
    write("src/app.ts", "needle\n");
    const result = await searchCodeTool.run({ pattern: "needle", path: "." });

    expect(result).toContain("app.ts");
    expect(spawned.calls).toHaveLength(0);
  });

  it("reports an invalid pattern instead of answering no matches", async () => {
    write("src/app.ts", "needle\n");

    const result = await searchCodeTool
      .run({ pattern: "hello(", path: "." })
      .catch((error: Error) => error.message);

    expect(result).toContain('Error: search for "hello(" could not run');
    expect(result).not.toContain("No matches found");
  });

  it("sorts matches by path then line", async () => {
    write("src/b.ts", "hit two\n");
    write("src/a.ts", "hit ten\nhit two\n");

    const result = await searchCodeTool.run({ pattern: "hit", path: "." });

    const body = (result as string).split("\n\n")[1];
    expect(body).toBe(
      [
        path.join(dir, "src/a.ts") + ":1:hit ten",
        path.join(dir, "src/a.ts") + ":2:hit two",
        path.join(dir, "src/b.ts") + ":1:hit two",
      ].join("\n"),
    );
  });
});

describe("in-process Glob", () => {
  it("lists matching files honouring ignore files and sorted by mtime", async () => {
    write("src/older.ts");
    write("src/newer.ts");
    write("generated/skip.ts");
    const future = new Date(Date.now() + 60_000);
    fs.utimesSync(path.join(dir, "src/newer.ts"), future, future);

    const output = (await globFilesTool.run({ pattern: "**/*.ts" })) as string;
    const lines = output.split("\n").filter(Boolean);

    expect(lines[0]).toContain("newer.ts");
    expect(output).toContain("older.ts");
    expect(output).not.toContain("generated");
  });

  it("does not spawn ripgrep", async () => {
    write("src/app.ts");
    const output = await globFilesTool.run({ pattern: "**/*.ts" });

    expect(output).toContain("app.ts");
    expect(spawned.calls).toHaveLength(0);
  });
});

describe("in-process search policy refusals", () => {
  it("never returns paths the permission policy denies", async () => {
    write(".secrets/key.txt", "needle secret\n");
    write("src/keep.ts", "needle keep\n");
    const { walkFiles } = await import("core/tools/nativeSearch/walk.js");

    const files = walkFiles({
      root: dir,
      workspaceRoot: dir,
      deniedGlobs: [".secrets/*"],
    });

    expect(files.map((file) => file.relative)).toContain("src/keep.ts");
    expect(files.map((file) => file.relative)).not.toContain(
      ".secrets/key.txt",
    );
  });
});
