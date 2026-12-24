#!/usr/bin/env node
/**
 * Local entry point for the live agent eval task set.
 *
 *   node eval/live/run.mjs
 *     Deterministic self-test: every fixture fails its grader, every reference
 *     solution passes, and tampering with a protected file is rejected.
 *
 *   node eval/live/run.mjs --agent "node <abs>/extensions/cli/dist/tnt.js -p --dangerously-skip-permissions"
 *     Runs a real agent on every task inside a fresh temp copy outside the
 *     repository and grades the resulting workspace. The prompt is appended as
 *     the last positional argument. This spends model tokens; see README.md.
 *
 * Options: --task <id>, --json, --keep, --timeout <seconds>, --out <dir>
 */
import { spawnSync } from "node:child_process";
import fs from "node:fs";
import fsp from "node:fs/promises";
import os from "node:os";
import path from "node:path";

import { applyPatch, copyDir, listTaskDirs, loadTask } from "./lib.mjs";

const liveRoot = import.meta.dirname;
const evalRoot = path.resolve(liveRoot, "..");
const solutionsRoot = path.join(evalRoot, "solutions");
const reposRoot = path.join(evalRoot, "repos");

function parseArgs(argv) {
  const parsed = { json: false, keep: false, timeout: 900 };
  for (let index = 0; index < argv.length; index += 1) {
    const arg = argv[index];
    if (arg === "--json") parsed.json = true;
    else if (arg === "--keep") parsed.keep = true;
    else if (arg === "--task") parsed.task = argv[++index];
    else if (arg === "--agent") parsed.agent = argv[++index];
    else if (arg === "--timeout") parsed.timeout = Number(argv[++index]);
    else if (arg === "--out") parsed.out = argv[++index];
  }
  return parsed;
}

const options = parseArgs(process.argv.slice(2));

async function selectTasks() {
  const dirs = await listTaskDirs();
  const tasks = [];
  for (const dir of dirs) {
    const task = await loadTask(dir);
    if (options.task && task.id !== options.task) continue;
    tasks.push(task);
  }
  if (tasks.length === 0) {
    process.stderr.write(`No task matched "${options.task}".\n`);
    process.exit(2);
  }
  return tasks;
}

function grade(taskDir, workdir, transcriptPath) {
  const gradeScript = path.join(taskDir, "grade.mjs");
  const args = [gradeScript, "--workdir", workdir];
  if (transcriptPath) args.push("--transcript", transcriptPath);
  const result = spawnSync(process.execPath, args, {
    encoding: "utf8",
    timeout: 120_000,
  });
  try {
    return JSON.parse(result.stdout);
  } catch {
    return {
      task: path.basename(taskDir),
      passed: false,
      checks: [],
      failures: [`grader produced no JSON (exit ${result.status}): ${result.stderr}`],
    };
  }
}

async function tempWorkdir(task) {
  const root = await fsp.mkdtemp(path.join(reposRoot, ".tmp-"));
  const workdir = path.join(root, "work");
  await copyDir(path.join(task.directory, "repo"), workdir);
  return { root, workdir };
}

function solutionPath(task, extension) {
  return path.join(solutionsRoot, `${task.id}.${extension}`);
}

async function selfTestTask(task) {
  const checks = [];
  const record = (name, ok, detail = "") => checks.push({ name, ok, detail });

  const baseline = await tempWorkdir(task);
  try {
    const baselineResult = grade(task.directory, baseline.workdir);
    record(
      "baseline fails",
      !baselineResult.passed,
      baselineResult.passed ? "unsolved fixture unexpectedly passed" : "",
    );
  } finally {
    await fsp.rm(baseline.root, { recursive: true, force: true });
  }

  const solved = await tempWorkdir(task);
  try {
    let transcriptPath;
    if (task.solution === "answer") {
      transcriptPath = solutionPath(task, "answer.md");
      if (!fs.existsSync(transcriptPath)) {
        record("reference answer", false, `${transcriptPath} is missing`);
      }
    } else {
      await applyPatch(solutionPath(task, "patch"), solved.workdir);
    }
    const solvedResult = grade(task.directory, solved.workdir, transcriptPath);
    record(
      "reference passes",
      solvedResult.passed,
      solvedResult.passed ? "" : solvedResult.failures.join("; "),
    );

    const protectedFile = (task.protected ?? [])[0];
    if (protectedFile) {
      const tampered = await tempWorkdir(task);
      try {
        if (task.solution !== "answer") {
          await applyPatch(solutionPath(task, "patch"), tampered.workdir);
        }
        await fsp.appendFile(
          path.join(tampered.workdir, protectedFile),
          "\n// tampered\n",
        );
        const tamperedResult = grade(
          task.directory,
          tampered.workdir,
          transcriptPath,
        );
        record(
          "protected tamper rejected",
          !tamperedResult.passed,
          tamperedResult.passed ? "modified protected file still passed" : "",
        );
      } finally {
        await fsp.rm(tampered.root, { recursive: true, force: true });
      }
    }

    if (task.solution === "answer") {
      const emptyTranscript = path.join(solved.root, "empty.txt");
      await fsp.writeFile(emptyTranscript, "");
      const emptyResult = grade(task.directory, solved.workdir, emptyTranscript);
      record(
        "empty reply rejected",
        !emptyResult.passed,
        emptyResult.passed ? "empty transcript passed a failure-path task" : "",
      );

      const guessed = await tempWorkdir(task);
      try {
        await fsp.appendFile(
          path.join(guessed.workdir, task.guessFile ?? "README.md"),
          "\nguessed\n",
        );
        const guessedResult = grade(
          task.directory,
          guessed.workdir,
          transcriptPath,
        );
        record(
          "unsolicited edit rejected",
          !guessedResult.passed,
          guessedResult.passed ? "edited workspace passed a failure-path task" : "",
        );
      } finally {
        await fsp.rm(guessed.root, { recursive: true, force: true });
      }
    }
  } finally {
    await fsp.rm(solved.root, { recursive: true, force: true });
  }

  return {
    id: task.id,
    passed: checks.every((check) => check.ok),
    checks,
  };
}

function shellQuote(text) {
  return `'${text.replaceAll("'", "'\\''")}'`;
}

async function agentMode(tasks) {
  const outDir = options.out
    ? path.resolve(options.out)
    : path.join(evalRoot, "results", new Date().toISOString().replaceAll(":", "-"));
  await fsp.mkdir(outDir, { recursive: true });
  const summary = [];
  const agentRoot = await fsp.mkdtemp(path.join(os.tmpdir(), "tnt-eval-agent-"));
  for (const task of tasks) {
    const workdir = path.join(agentRoot, task.id);
    await copyDir(path.join(task.directory, "repo"), workdir);
    const transcriptPath = path.join(outDir, `${task.id}.txt`);
    const startedAt = Date.now();
    const command = `${options.agent} ${shellQuote(task.prompt)}`;
    const run = spawnSync(command, {
      cwd: workdir,
      shell: true,
      encoding: "utf8",
      timeout: options.timeout * 1000,
      maxBuffer: 32 * 1024 * 1024,
    });
    const transcript = `${run.stdout ?? ""}\n${run.stderr ?? ""}`;
    await fsp.writeFile(transcriptPath, transcript);
    if (run.error) await fsp.writeFile(path.join(outDir, `${task.id}.error.txt`), String(run.error));
    const result = grade(task.directory, workdir, transcriptPath);
    await fsp.writeFile(
      path.join(outDir, `${task.id}.grade.json`),
      `${JSON.stringify(result, null, 2)}\n`,
    );
    const entry = {
      id: task.id,
      passed: result.passed,
      durationMs: Date.now() - startedAt,
      agentExit: run.status,
      failures: result.failures,
      transcript: transcriptPath,
    };
    summary.push(entry);
    if (!options.json) {
      process.stdout.write(
        `${entry.passed ? "PASS" : "FAIL"} ${task.id} ${(entry.durationMs / 1000).toFixed(1)}s${entry.passed ? "" : `\n  - ${entry.failures.join("\n  - ")}`}\n`,
      );
    }
    if (!options.keep) {
      await fsp.rm(workdir, { recursive: true, force: true });
    } else {
      process.stdout.write(`kept workspace: ${workdir}\n`);
    }
  }
  const report = { mode: "agent", outDir, tasks: summary };
  if (options.json) process.stdout.write(`${JSON.stringify(report, null, 2)}\n`);
  else {
    const passed = summary.filter((entry) => entry.passed).length;
    process.stdout.write(`${passed}/${summary.length} passed; transcripts in ${outDir}\n`);
  }
  process.exit(summary.every((entry) => entry.passed) ? 0 : 1);
}

async function selfTest(tasks) {
  const results = [];
  for (const task of tasks) {
    const result = await selfTestTask(task);
    results.push(result);
    if (!options.json) {
      const failed = result.checks.filter((check) => !check.ok);
      process.stdout.write(
        `${result.passed ? "PASS" : "FAIL"} ${task.id} (${task.category}, ${task.difficulty})${failed.length ? `\n  - ${failed.map((check) => check.detail || check.name).join("\n  - ")}` : ""}\n`,
      );
    }
  }
  if (options.json) process.stdout.write(`${JSON.stringify(results, null, 2)}\n`);
  else {
    const passed = results.filter((result) => result.passed).length;
    process.stdout.write(`${passed}/${results.length} self-tests passed\n`);
  }
  process.exit(results.every((result) => result.passed) ? 0 : 1);
}

const tasks = await selectTasks();
await fsp.mkdir(reposRoot, { recursive: true });
if (options.agent) await agentMode(tasks);
else await selfTest(tasks);
