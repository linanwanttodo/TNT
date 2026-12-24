/**
 * Repeatable baseline for the tool layer's fork cost:
 *   npx tsx scripts/bench-native-tools.ts [files=10000]
 *
 * Builds a throwaway tree, then times the Search and Glob tools with the
 * in-process backend and the spawned ripgrep fallback, plus 20 small Bash
 * commands through a one-shot shell versus the persistent session.
 */
import { execFile } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { performance } from "node:perf_hooks";
import { promisify } from "node:util";

import { globFilesTool } from "core/tools/globFiles.js";
import { searchCodeTool } from "core/tools/searchCode.js";
import { ShellSession } from "core/tools/shellSession.js";

const execFileAsync = promisify(execFile);
const totalFiles = Number(process.argv[2] ?? 10_000);
const dirs = Math.max(1, Math.round(Math.sqrt(totalFiles / 4)));
const perDir = Math.max(1, Math.ceil(totalFiles / dirs));

function makeFixture(root: string): void {
  fs.rmSync(root, { recursive: true, force: true });
  fs.mkdirSync(root, { recursive: true });
  fs.mkdirSync(path.join(root, ".git"), { recursive: true });
  fs.writeFileSync(path.join(root, ".gitignore"), "node_modules/\ndist/\n");
  fs.mkdirSync(path.join(root, "node_modules", "pkg"), { recursive: true });
  for (let i = 0; i < 100; i++) {
    fs.writeFileSync(
      path.join(root, "node_modules", "pkg", `n${i}.ts`),
      "needle\n",
    );
  }
  for (let d = 0; d < dirs; d++) {
    const sub = path.join(root, "src", `mod${String(d).padStart(3, "0")}`);
    fs.mkdirSync(sub, { recursive: true });
    for (let i = 0; i < perDir; i++) {
      const ext = ["ts", "js", "md", "json"][i % 4];
      const body = `export const value${i} = ${i};\n// filler line ${i}\n${
        i === 42 ? "const needle = 'target';\n" : ""
      }`;
      fs.writeFileSync(
        path.join(sub, `file${String(i).padStart(3, "0")}.${ext}`),
        body,
      );
    }
  }
}

async function measure(
  label: string,
  runs: number,
  fn: () => Promise<unknown>,
): Promise<number> {
  await fn();
  const samples: number[] = [];
  for (let i = 0; i < runs; i++) {
    const started = performance.now();
    await fn();
    samples.push(performance.now() - started);
  }
  samples.sort((a, b) => a - b);
  const median = samples[Math.floor(samples.length / 2)];
  console.log(
    `${label.padEnd(38)} median ${median.toFixed(1)} ms  (min ${samples[0].toFixed(1)})`,
  );
  return median;
}

async function main(): Promise<void> {
  const root = path.join(os.tmpdir(), "tnt-bench-native-tools");
  makeFixture(root);
  console.log(`fixture: ${root} (${totalFiles} generated files)`);

  const previous = process.env.TNT_SEARCH_BACKEND;
  try {
    delete process.env.TNT_SEARCH_BACKEND;
    await measure("Search in-process", 7, () =>
      searchCodeTool.run({ pattern: "needle", path: root }),
    );
    await measure("Glob in-process", 7, () =>
      globFilesTool.run({ pattern: "**/*.ts", path: root }),
    );

    const hasRipgrep = await execFileAsync("rg", ["--version"])
      .then(() => true)
      .catch(() => false);
    if (hasRipgrep) {
      process.env.TNT_SEARCH_BACKEND = "rg";
      await measure("Search spawned rg fallback", 7, () =>
        searchCodeTool.run({ pattern: "needle", path: root }),
      );
      await measure("Glob spawned rg fallback", 7, () =>
        globFilesTool.run({ pattern: "**/*.ts", path: root }),
      );
    } else {
      console.log(
        "ripgrep not installed; skipped the spawned backend comparison",
      );
    }
  } finally {
    if (previous === undefined) delete process.env.TNT_SEARCH_BACKEND;
    else process.env.TNT_SEARCH_BACKEND = previous;
  }

  const cwd = root;
  const shell = process.env.SHELL || "/bin/bash";
  await measure("Bash 20 cmds, one-shot spawns", 3, async () => {
    for (let i = 0; i < 20; i++) {
      await execFileAsync(shell, ["-l", "-c", "true"], { cwd });
    }
  });
  const session = new ShellSession(cwd);
  try {
    await session.run("true", { timeoutMs: 10_000 });
    await measure("Bash 20 cmds, persistent session", 3, async () => {
      for (let i = 0; i < 20; i++) {
        await session.run("true", { timeoutMs: 10_000 });
      }
    });
  } finally {
    session.dispose();
  }

  fs.rmSync(root, { recursive: true, force: true });
  process.exit(0);
}

main().catch((error) => {
  console.error(error);
  process.exit(1);
});
