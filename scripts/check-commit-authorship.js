#!/usr/bin/env node

/**
 * Rejects commit messages that credit an AI assistant or a robot account.
 *
 * Usage:
 *   node scripts/check-commit-authorship.js --message-file <path>
 *   node scripts/check-commit-authorship.js --range <base>..<head>
 *   node scripts/check-commit-authorship.js --revisions <rev> [<rev> ...]
 *
 * .husky/commit-msg runs the file mode on every local commit. The CLI PR gate
 * runs the range mode over the commits a pull request adds, so a signature that
 * skipped the hook (an API merge, a stale checkout, `--no-verify`) still turns
 * the gate red.
 */

const { execFileSync } = require("child_process");
const fs = require("fs");

const CO_AUTHOR_LINE = /^[ \t]*co-authored-by[ \t]*:[ \t]*(.+)$/i;
const GENERATED_LINE = /^[ \t]*generated[ \t]+with\b/i;

// Keyed on the trailer's name part only, so prose in the body stays free to
// mention a tool. The update bots are the one robot family allowed to
// co-author: they open the dependency PRs this repository merges.
const UPDATE_BOT_CO_AUTHORS = [/dependabot/i, /renovate/i, /github-actions/i];
const AI_CO_AUTHORS = [
  /capy/i,
  /\bai\b/i,
  /anthropic|claude/i,
  /openai|chatgpt|gpt-[0-9]/i,
  /copilot/i,
  /cursor|codeium|windsurf|tabnine|aider|continue/i,
  /codex/i,
  /gemini/i,
  /devin/i,
  /deepseek|qwen|kimi/i,
  /\[bot\]/i,
];

function findSignature(message) {
  for (const line of message.split("\n")) {
    const coAuthor = CO_AUTHOR_LINE.exec(line);
    if (coAuthor) {
      const name = coAuthor[1];
      if (UPDATE_BOT_CO_AUTHORS.some((pattern) => pattern.test(name))) continue;
      if (AI_CO_AUTHORS.some((pattern) => pattern.test(name)))
        return line.trim();
      continue;
    }
    if (GENERATED_LINE.test(line) || /capy-ai/i.test(line)) return line.trim();
  }
  return null;
}

function readCommits(revisions) {
  const format = "--format=%H%x1f%B%x1e";
  const out = execFileSync("git", ["log", "--no-color", format, ...revisions], {
    encoding: "utf-8",
    maxBuffer: 64 * 1024 * 1024,
  });
  return out
    .split("\x1e")
    .filter((entry) => entry.includes("\x1f"))
    .map((entry) => {
      const [sha, body] = entry.replace(/^\n+/, "").split("\x1f");
      return { sha, message: body };
    });
}

function report(offenses) {
  if (offenses.length === 0) {
    console.log("commit messages: no AI or robot signature");
    return 0;
  }
  console.error("A commit message may credit people only. Signature found:");
  for (const offense of offenses) {
    console.error(`  ${offense.where}`);
    console.error(`    ${offense.line}`);
  }
  console.error("Delete the line and commit again. The update bots may stay.");
  return 1;
}

function usage() {
  console.error("usage: check-commit-authorship.js --message-file <path>");
  console.error("       check-commit-authorship.js --range <base>..<head>");
  console.error(
    "       check-commit-authorship.js --revisions <rev> [<rev> ...]",
  );
  return 2;
}

function main() {
  const [mode, ...rest] = process.argv.slice(2);

  if (mode === "--message-file") {
    const path = rest[0];
    if (!path) return usage();
    const line = findSignature(fs.readFileSync(path, "utf-8"));
    return report(line ? [{ where: path, line }] : []);
  }

  if (mode === "--range" || mode === "--revisions") {
    const revisions = rest.filter(Boolean);
    if (revisions.length === 0) return usage();
    let commits;
    try {
      commits = readCommits(mode === "--range" ? [revisions[0]] : revisions);
    } catch (error) {
      console.error(`cannot read commits: ${error.message}`);
      return 2;
    }
    const offenses = [];
    for (const commit of commits) {
      const line = findSignature(commit.message);
      if (!line) continue;
      const subject = commit.message.split("\n")[0];
      offenses.push({ where: `${commit.sha.slice(0, 12)} ${subject}`, line });
    }
    return report(offenses);
  }

  return usage();
}

process.exitCode = main();
