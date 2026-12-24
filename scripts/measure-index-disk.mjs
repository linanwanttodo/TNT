#!/usr/bin/env node
// Measures how the codebase index on disk grows with the number of indexed
// files, and how much the maintenance pass reclaims.
//
// Run: node scripts/measure-index-disk.mjs [--files=50,200,800] [--file-bytes=2048] [--keep]
//
// It creates a throwaway TNT_GLOBAL_DIR (so ~/.tnt/index is untouched), writes
// a config that selects the codebase provider, builds an index for synthetic
// workspaces of each size in turn, and prints one JSON summary. Run from a
// checkout with dependencies installed (tsx from extensions/cli/node_modules).
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const repoRoot = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "..",
);
const tsxPath = path.join(repoRoot, "extensions/cli/node_modules/.bin/tsx");
const probePath = path.join(repoRoot, "scripts/index-disk-probe.ts");

const args = process.argv.slice(2);
const sizesArg =
  args.find((arg) => arg.startsWith("--files="))?.slice("--files=".length) ||
  "50,200,800";
const fileBytes =
  Number(
    args
      .find((arg) => arg.startsWith("--file-bytes="))
      ?.slice("--file-bytes=".length) || "2048",
  ) || 2048;
const keep = args.includes("--keep");

const sizes = sizesArg
  .split(",")
  .map((value) => Number(value.trim()))
  .filter((value) => Number.isFinite(value) && value > 0);

const root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-index-disk-"));
const home = path.join(root, "home");
fs.mkdirSync(home, { recursive: true });
fs.writeFileSync(
  path.join(home, "config.yaml"),
  `name: index-disk-measure
version: 0.0.1
models:
  - name: measure-chat
    provider: openai
    model: gpt-4
    roles:
      - chat
    apiKey: test
context:
  - provider: codebase
`,
);

function syntheticFile(index, bytes) {
  const lines = [`export const marker_${index} = ${index};`];
  let length = lines[0].length;
  let body = 1;
  while (length < bytes) {
    const line = `export function helper_${index}_${body}(value: number): number { return value + ${body}; }`;
    lines.push(line);
    length += line.length + 1;
    body++;
  }
  return `${lines.join("\n")}\n`;
}

function runProbe(args) {
  const result = spawnSync(tsxPath, [probePath, ...args], {
    cwd: repoRoot,
    env: { ...process.env, TNT_GLOBAL_DIR: home },
    encoding: "utf8",
    maxBuffer: 64 * 1024 * 1024,
  });
  if (result.status !== 0) {
    console.error(result.stdout);
    console.error(result.stderr);
    throw new Error(`probe failed: ${args.join(" ")}`);
  }
  const lines = result.stdout.trim().split("\n");
  return JSON.parse(lines[lines.length - 1]);
}

const points = [];
for (const size of sizes) {
  const workspace = path.join(root, `workspace-${size}`);
  fs.mkdirSync(workspace, { recursive: true });
  for (let i = 0; i < size; i++) {
    fs.writeFileSync(
      path.join(workspace, `file_${i}.ts`),
      syntheticFile(i, fileBytes),
    );
  }
  const point = runProbe(["index", workspace]);
  points.push({ ...point, bytesPerFile: Math.round(point.totalBytes / size) });
}

const cleanup = runProbe(["cleanup"]);

console.log(
  JSON.stringify(
    {
      files: sizes,
      fileBytes,
      points,
      cleanup,
      note: "totalBytes is the whole TNT_GLOBAL_DIR/index directory after each build, cumulative across workspaces",
    },
    null,
    2,
  ),
);

if (!keep) {
  fs.rmSync(root, { recursive: true, force: true });
} else {
  console.error(`kept ${root}`);
}
