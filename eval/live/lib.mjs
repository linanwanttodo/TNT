import { spawnSync } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs";
import fsp from "node:fs/promises";
import path from "node:path";

const IGNORED_DIRS = new Set([".git", "node_modules"]);

export function sha256(buffer) {
  return crypto.createHash("sha256").update(buffer).digest("hex");
}

export function hashFile(filePath) {
  return sha256(fs.readFileSync(filePath));
}

export async function listFiles(dir, base = dir, result = []) {
  const entries = await fsp.readdir(dir, { withFileTypes: true });
  for (const entry of entries) {
    if (entry.isDirectory()) {
      if (IGNORED_DIRS.has(entry.name)) continue;
      await listFiles(path.join(dir, entry.name), base, result);
    } else if (entry.isFile()) {
      result.push(path.relative(base, path.join(dir, entry.name)));
    }
  }
  return result.sort();
}

export async function snapshotDir(dir) {
  const files = await listFiles(dir);
  const digest = {};
  for (const file of files) {
    digest[file] = hashFile(path.join(dir, file));
  }
  return digest;
}

export async function copyDir(source, target) {
  await fsp.mkdir(target, { recursive: true });
  const entries = await fsp.readdir(source, { withFileTypes: true });
  for (const entry of entries) {
    if (IGNORED_DIRS.has(entry.name)) continue;
    const from = path.join(source, entry.name);
    const to = path.join(target, entry.name);
    if (entry.isDirectory()) {
      await copyDir(from, to);
    } else if (entry.isFile()) {
      await fsp.copyFile(from, to);
    }
  }
}

export async function readJson(filePath) {
  return JSON.parse(await fsp.readFile(filePath, "utf8"));
}

export async function loadTask(taskDir) {
  const manifest = await readJson(path.join(taskDir, "task.json"));
  return { ...manifest, directory: taskDir };
}

export async function listTaskDirs(tasksRoot = path.join(import.meta.dirname, "tasks")) {
  const entries = await fsp.readdir(tasksRoot, { withFileTypes: true });
  return entries
    .filter((entry) => entry.isDirectory())
    .map((entry) => path.join(tasksRoot, entry.name))
    .sort();
}

export async function applyPatch(patchPath, workdir) {
  const result = spawnSync("git", ["apply", "--whitespace=nowarn", patchPath], {
    cwd: workdir,
    env: { ...process.env, GIT_CEILING_DIRECTORIES: path.dirname(workdir) },
    encoding: "utf8",
  });
  if (result.status !== 0) {
    throw new Error(`git apply failed for ${patchPath}: ${result.stderr || result.stdout}`);
  }
}

export function firstDifference(left, right) {
  const keys = new Set([...Object.keys(left), ...Object.keys(right)]);
  for (const key of [...keys].sort()) {
    if (left[key] === right[key]) continue;
    if (!(key in right)) return `${key} was removed`;
    if (!(key in left)) return `${key} was added`;
    return `${key} was modified`;
  }
  return undefined;
}

export function cleanDiffFiles(
  expected,
  actual,
  ignored = [".git", "node_modules"],
) {
  const normalize = (files) =>
    Object.keys(files)
      .filter((file) => !ignored.some((prefix) => file === prefix || file.startsWith(`${prefix}/`)))
      .sort()
      .map((file) => `${file}:${files[file]}`);
  const left = normalize(expected);
  const right = normalize(actual);
  const added = right.filter((file) => !left.includes(file));
  const removed = left.filter((file) => !right.includes(file));
  return { added, removed };
}
