import { execFileSync } from "child_process";

import { t } from "core/i18n/index.js";

import { MAX_DIFF_SIZE, type DiffContext } from "./diffContext.js";
import { indexDiffLines, type DiffLineIndex } from "./prDiffMap.js";

export interface PullRequestMeta {
  number: number;
  url: string;
  title: string;
  baseRefName: string;
  headRefName: string;
  headRefOid: string;
  owner: string;
  repo: string;
}

export interface PullRequestReviewTarget {
  meta: PullRequestMeta;
  diffContext: DiffContext;
  /** Every line the diff touches, for deciding where a comment can attach. */
  diffIndex: DiffLineIndex;
}

interface PullRequestView {
  number: number;
  url: string;
  title: string;
  baseRefName: string;
  headRefName: string;
  headRefOid: string;
}

function commandError(error: unknown): string {
  if (error && typeof error === "object") {
    const stderr = (error as { stderr?: Buffer | string }).stderr;
    if (stderr) {
      const text = stderr.toString().trim();
      if (text) return text;
    }
    const message = (error as { message?: string }).message;
    if (message) return message;
  }
  return String(error);
}

function runGh(args: string[]): string {
  try {
    return execFileSync("gh", args, {
      encoding: "utf-8",
      maxBuffer: 50 * 1024 * 1024,
      stdio: ["ignore", "pipe", "pipe"],
    });
  } catch (error) {
    throw new Error(commandError(error));
  }
}

export function parsePullRequestUrl(
  url: string,
): { owner: string; repo: string; number: number } | undefined {
  const match = /^https:\/\/github\.com\/([^/]+)\/([^/]+)\/pull\/(\d+)/.exec(
    url,
  );
  if (!match) return undefined;
  return {
    owner: match[1],
    repo: match[2],
    number: Number(match[3]),
  };
}

function changedFilesFromDiff(diff: string): string[] {
  const files: string[] = [];
  const seen = new Set<string>();
  for (const line of diff.split("\n")) {
    const match = /^diff --git a\/(.+) b\/(.+)$/.exec(line);
    if (!match) continue;
    const path = match[2];
    if (seen.has(path)) continue;
    seen.add(path);
    files.push(path);
  }
  return files;
}

/**
 * Reads one pull request straight from GitHub, so a review of it does not
 * depend on the local checkout having its branch, or on the local branch being
 * up to date. The diff is what GitHub says the PR changes; the changed files
 * and the line index come from that same diff.
 */
export function loadPullRequest(ref: string): PullRequestReviewTarget {
  if (ref.startsWith("-")) {
    throw new Error(t("review.prInvalidReference", { ref }));
  }

  const viewRaw = runGh([
    "pr",
    "view",
    ref,
    "--json",
    "number,url,title,baseRefName,headRefName,headRefOid",
  ]);
  const view = JSON.parse(viewRaw) as PullRequestView;
  const parsed = parsePullRequestUrl(view.url);
  if (!parsed) {
    throw new Error(t("review.prUrlUnparsed", { url: view.url }));
  }

  const meta: PullRequestMeta = {
    number: view.number,
    url: view.url,
    title: view.title,
    baseRefName: view.baseRefName,
    headRefName: view.headRefName,
    headRefOid: view.headRefOid,
    owner: parsed.owner,
    repo: parsed.repo,
  };

  const fullDiff = runGh(["pr", "diff", String(meta.number)]);
  const diffIndex = indexDiffLines(fullDiff);
  const changedFiles = changedFilesFromDiff(fullDiff);
  const truncated = fullDiff.length > MAX_DIFF_SIZE;
  const diff = truncated ? fullDiff.slice(0, MAX_DIFF_SIZE) : fullDiff;

  const diffContext: DiffContext = {
    baseBranch: meta.baseRefName,
    diff,
    changedFiles,
    stat: changedFiles.map((path) => ` ${path}`).join("\n"),
    truncated,
  };

  return { meta, diffContext, diffIndex };
}

/**
 * Brings the PR's head commit into the local object store so the review
 * worktree reads the PR's own tree, not whatever the local branch is on.
 */
export function fetchPullRequestHead(number: number): string {
  try {
    execFileSync(
      "git",
      ["fetch", "--no-tags", "origin", `pull/${number}/head`],
      {
        encoding: "utf-8",
        stdio: ["ignore", "pipe", "pipe"],
      },
    );
    return execFileSync("git", ["rev-parse", "FETCH_HEAD"], {
      encoding: "utf-8",
      stdio: ["ignore", "pipe", "pipe"],
    }).trim();
  } catch (error) {
    throw new Error(commandError(error));
  }
}
