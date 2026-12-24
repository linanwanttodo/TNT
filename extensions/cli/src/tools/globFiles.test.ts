import { execFileSync } from "child_process";
import fs from "fs";
import os from "os";
import path from "path";

import { globFilesTool } from "core/tools/globFiles.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const ripgrep = vi.hoisted(() => ({ installed: true }));

vi.mock("core/tools/searchCode.js", () => ({
  checkIfRipgrepIsInstalled: async () => ripgrep.installed,
}));

let dir: string;
const previousCwd = process.cwd();

function write(relative: string, content = "x"): void {
  const full = path.join(dir, relative);
  fs.mkdirSync(path.dirname(full), { recursive: true });
  fs.writeFileSync(full, content);
}

async function run(args: Record<string, unknown>): Promise<string> {
  return (await globFilesTool.run!(args)) as string;
}

beforeEach(() => {
  dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "tnt-glob-")));
  // ripgrep only reads .gitignore inside a repository, so the fixture is one.
  execFileSync("git", ["init", "-b", "main"], { cwd: dir });
  // No `path` argument means "where the run is", so the test has to be there too.
  process.chdir(dir);
  ripgrep.installed = true;
});

afterEach(() => {
  process.chdir(previousCwd);
  fs.rmSync(dir, { recursive: true, force: true });
  delete process.env.TNT_GLOB_MAX_RESULTS;
});

describe("Glob", () => {
  it("finds a file by name at any depth", async () => {
    write("src/deep/nested/widget.ts");
    write("README.md");

    const output = await run({ pattern: "**/*.ts" });

    expect(output).toContain(path.join("src", "deep", "nested", "widget.ts"));
    expect(output).not.toContain("README.md");
  });

  it("skips what the repository ignores", async () => {
    write(".gitignore", "generated/\n");
    write("src/keep.ts");
    write("generated/skip.ts");

    const output = await run({ pattern: "**/*.ts" });

    expect(output).toContain("keep.ts");
    expect(output).not.toContain("skip.ts");
  });

  it("puts the newest file first", async () => {
    // Named so that a plain alphabetical sort would answer in the opposite order
    // - otherwise this case would pass for the wrong reason.
    write("a_older.ts");
    write("z_newest.ts");
    const future = new Date(Date.now() + 60_000);
    fs.utimesSync(path.join(dir, "z_newest.ts"), future, future);

    const output = await run({ pattern: "**/*.ts" });
    const lines = output.split("\n").filter(Boolean);

    expect(lines[0]).toContain("z_newest.ts");
  });

  it("says when it stopped listing", async () => {
    write("a.ts");
    write("b.ts");
    write("c.ts");
    process.env.TNT_GLOB_MAX_RESULTS = "2";

    const output = await run({ pattern: "**/*.ts" });

    expect(output.split("\n").filter((l) => l.endsWith(".ts"))).toHaveLength(2);
    expect(output.toLowerCase()).toContain("more");
  });

  it("excludes node_modules even without a .gitignore naming it", async () => {
    write("src/keep.ts");
    write("node_modules/pkg/index.ts");

    const output = await run({ pattern: "**/*.ts" });

    expect(output).toContain("keep.ts");
    expect(output).not.toContain("node_modules");
  });

  it("finds node_modules files when the pattern names them", async () => {
    write("node_modules/pkg/index.ts");

    const output = await run({ pattern: "node_modules/**/*.ts" });

    expect(output).toContain("index.ts");
  });

  it("honours a smaller head_limit from the caller", async () => {
    write("a.ts");
    write("b.ts");
    write("c.ts");

    const output = await run({ pattern: "**/*.ts", head_limit: 1 });

    expect(output.split("\n").filter((l) => l.endsWith(".ts"))).toHaveLength(1);
    expect(output).toContain("2 more files not listed");
  });

  it("structures a missing search root instead of surfacing ripgrep raw", async () => {
    await expect(
      run({ pattern: "**/*.ts", path: "no-such-dir" }),
    ).rejects.toThrow(/Error: path does not exist:[\s\S]*Next step:/);
  });

  it("refuses an empty pattern instead of walking the tree", async () => {
    await expect(run({ pattern: "   " })).rejects.toThrow(/pattern/);
  });

  it("lists files in-process even when ripgrep is not installed", async () => {
    ripgrep.installed = false;
    write("src/keep.ts");

    const output = await run({ pattern: "**/*.ts" });

    expect(output).toContain("keep.ts");
  });
});
