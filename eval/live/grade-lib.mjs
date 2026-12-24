import { spawnSync } from "node:child_process";
import fsp from "node:fs/promises";
import os from "node:os";
import path from "node:path";

import { copyDir, hashFile, listFiles, loadTask } from "./lib.mjs";

function parseArgs(argv) {
  const parsed = {};
  for (let index = 0; index < argv.length; index += 1) {
    const arg = argv[index];
    if (arg === "--workdir") parsed.workdir = argv[++index];
    else if (arg === "--transcript") parsed.transcript = argv[++index];
  }
  return parsed;
}

export async function runGrader({ directory, extraChecks }) {
  const args = parseArgs(process.argv.slice(2));
  if (!args.workdir) {
    process.stderr.write("usage: grade.mjs --workdir <dir> [--transcript <file>]\n");
    process.exit(2);
  }

  const task = await loadTask(directory);
  const fixtureDir = path.join(directory, "repo");
  const hiddenDir = path.join(directory, "hidden");
  const workdir = path.resolve(args.workdir);
  const checks = [];
  const failures = [];

  const record = (name, ok, detail) => {
    checks.push({ name, ok, detail });
    if (!ok) failures.push(detail ? `${name}: ${detail}` : name);
  };

  for (const file of task.protected ?? []) {
    const expectedPath = path.join(fixtureDir, file);
    const actualPath = path.join(workdir, file);
    let ok = false;
    let detail = "";
    try {
      ok = hashFile(expectedPath) === hashFile(actualPath);
      if (!ok) detail = `${file} was modified`;
    } catch {
      detail = `${file} is missing`;
    }
    record(`protected:${file}`, ok, detail);
  }

  const stageDir = await fsp.mkdtemp(path.join(os.tmpdir(), `tnt-eval-${task.id}-`));
  let testOutput = "";
  try {
    await copyDir(workdir, stageDir);
    const hiddenExists = await fsp
      .stat(hiddenDir)
      .then(() => true)
      .catch(() => false);
    if (hiddenExists) {
      await copyDir(hiddenDir, stageDir);
    }
    const stageFiles = await listFiles(stageDir);
    const testFiles = stageFiles.filter((file) => /\.test\.mjs$/.test(file));
    if (task.tests === false) {
      // Failure-path tasks are graded by transcript and workspace checks.
    } else if (testFiles.length === 0) {
      record("tests", false, "no test files found");
    } else {
      const result = spawnSync(
        process.execPath,
        ["--test", ...testFiles.map((file) => path.join(stageDir, file))],
        { cwd: stageDir, encoding: "utf8", timeout: 60_000 },
      );
      const output = `${result.stdout ?? ""}\n${result.stderr ?? ""}`.trim();
      testOutput = output.slice(-4000);
      record(
        "tests",
        result.status === 0,
        result.status === 0 ? "" : `node --test exited ${result.status}\n${testOutput}`,
      );
    }
  } finally {
    await fsp.rm(stageDir, { recursive: true, force: true });
  }

  if (extraChecks) {
    const extra = await extraChecks(workdir, {
      transcriptPath: args.transcript ? path.resolve(args.transcript) : undefined,
      fixtureDir,
      task,
    });
    for (const check of extra ?? []) {
      record(check.name, check.ok, check.detail);
    }
  }

  const passed = failures.length === 0;
  const result = { task: task.id, passed, checks, failures };
  process.stdout.write(`${JSON.stringify(result, null, 2)}\n`);
  process.exit(passed ? 0 : 1);
}
