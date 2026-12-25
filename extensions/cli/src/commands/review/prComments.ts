import { execFileSync } from "child_process";

import { orderFindings, parseFindings, type Finding } from "./findings.js";
import {
  locateFinding,
  type DiffLineIndex,
  type InlineLocation,
} from "./prDiffMap.js";
import type { PullRequestMeta } from "./prTarget.js";
import type { ReviewResult } from "./renderReport.js";

/**
 * Markers make the comments this tool owns findable on a re-run. The summary
 * is one issue comment updated in place; the inline comments are deleted and
 * posted again, because a review comment has no edit that moves it to another
 * line.
 */
export const SUMMARY_MARKER = "<!-- tnt-review-summary -->";
export const INLINE_MARKER = "<!-- tnt-review-inline -->";

export interface ReviewFinding {
  reviewName: string;
  finding: Finding;
}

export interface PublishOutcome {
  inlineComments: number;
  summaryUpdated: boolean;
  issues: boolean;
}

function ghApi(args: string[], input?: unknown): string {
  try {
    return execFileSync("gh", ["api", ...args], {
      encoding: "utf-8",
      input: input === undefined ? undefined : JSON.stringify(input),
      maxBuffer: 50 * 1024 * 1024,
      stdio: ["pipe", "pipe", "pipe"],
    });
  } catch (error) {
    const stderr =
      error && typeof error === "object"
        ? (error as { stderr?: Buffer | string }).stderr
        : undefined;
    const detail = stderr ? stderr.toString().trim() : "";
    throw new Error(detail || (error as Error).message || String(error));
  }
}

function ghApiList<T>(endpoint: string): T[] {
  const raw = ghApi(["--paginate", "--slurp", endpoint]);
  const pages = JSON.parse(raw) as T[][];
  return pages.flat();
}

export function collectReviewFindings(
  results: ReviewResult[],
): ReviewFinding[] {
  const all: ReviewFinding[] = [];
  for (const result of results) {
    const parsed = parseFindings(result.output);
    if (!parsed) continue;
    for (const finding of orderFindings(parsed.findings)) {
      all.push({ reviewName: result.name, finding });
    }
  }
  return all;
}

export function reviewHasIssues(
  results: ReviewResult[],
  findings: ReviewFinding[],
): boolean {
  return results.some((r) => r.status !== "pass") || findings.length > 0;
}

function findingWhere(finding: Finding): string {
  const path = finding.file.startsWith("./")
    ? finding.file.slice(2)
    : finding.file;
  return finding.line ? `${path}:${finding.line}` : path;
}

export function buildInlineBody(item: ReviewFinding): string {
  const { finding, reviewName } = item;
  return `**${finding.severity}** (${reviewName}): ${finding.message}\n\n${INLINE_MARKER}`;
}

export function buildSummaryMarkdown(input: {
  meta: PullRequestMeta;
  results: ReviewResult[];
  findings: ReviewFinding[];
  inlineComments: number;
}): string {
  const { meta, results, findings } = input;
  const issues = reviewHasIssues(results, findings);
  const lines: string[] = [];

  lines.push(
    `## TNT review: ${issues ? "issues found" : "passed"}`,
    "",
    `Commit \`${meta.headRefOid.slice(0, 7)}\` · ${results.length} check${results.length === 1 ? "" : "s"}`,
    "",
    "| Check | Result | Time |",
    "| --- | --- | --- |",
  );

  for (const result of results) {
    let verdict: string;
    if (result.status === "error") {
      verdict = "error";
    } else if (result.status === "pass") {
      verdict = "passed";
    } else {
      const count = collectReviewFindings([result]).length;
      verdict =
        count > 0
          ? `${count} finding${count === 1 ? "" : "s"}`
          : "changes suggested";
    }
    lines.push(
      `| ${result.name} | ${verdict} | ${result.duration.toFixed(1)}s |`,
    );
  }

  if (findings.length > 0) {
    lines.push("", "### Findings", "");
    for (const item of findings) {
      lines.push(
        `- **${item.finding.severity}** \`${findingWhere(item.finding)}\` — ${item.finding.message} _(${item.reviewName})_`,
      );
    }
  }

  const errors = results.filter((r) => r.status === "error");
  if (errors.length > 0) {
    lines.push("", "### Errors", "");
    for (const error of errors) {
      lines.push(`- **${error.name}**: ${error.error || "unknown error"}`);
    }
  }

  if (input.inlineComments > 0) {
    lines.push(
      "",
      `${input.inlineComments} inline comment${input.inlineComments === 1 ? "" : "s"} posted on the diff.`,
    );
  } else if (!issues) {
    lines.push("", "No issues found in the changed lines.");
  }

  return lines.join("\n");
}

interface ReviewComment {
  id: number;
  body?: string;
  created_at?: string;
  user?: { login?: string };
}

let cachedViewerLogin: string | null | undefined;

/** The authenticated GitHub login, so only this tool's own comments are touched. */
function currentViewerLogin(): string | undefined {
  if (cachedViewerLogin === undefined) {
    try {
      const raw = ghApi(["user"]);
      cachedViewerLogin = (JSON.parse(raw) as { login?: string }).login ?? null;
    } catch {
      cachedViewerLogin = null;
    }
  }
  return cachedViewerLogin ?? undefined;
}

function isOwnComment(comment: ReviewComment, login: string): boolean {
  return comment.user?.login === login;
}

function deleteInlineComments(meta: PullRequestMeta): void {
  const login = currentViewerLogin();
  if (!login) return;
  const existing = ghApiList<ReviewComment>(
    `repos/${meta.owner}/${meta.repo}/pulls/${meta.number}/comments?per_page=100`,
  );
  for (const comment of existing) {
    if (!comment.body?.includes(INLINE_MARKER)) continue;
    if (!isOwnComment(comment, login)) continue;
    ghApi([
      "--method",
      "DELETE",
      `repos/${meta.owner}/${meta.repo}/pulls/comments/${comment.id}`,
    ]);
  }
}

function postInlineComment(
  meta: PullRequestMeta,
  location: InlineLocation,
  body: string,
): void {
  ghApi(
    [
      "--method",
      "POST",
      `repos/${meta.owner}/${meta.repo}/pulls/${meta.number}/comments`,
      "--input",
      "-",
    ],
    {
      commit_id: meta.headRefOid,
      path: location.path,
      line: location.line,
      side: location.side,
      body,
    },
  );
}

function upsertSummaryComment(meta: PullRequestMeta, body: string): boolean {
  const existing = ghApiList<ReviewComment>(
    `repos/${meta.owner}/${meta.repo}/issues/${meta.number}/comments?per_page=100`,
  );
  const login = currentViewerLogin();
  const owned = existing
    .filter(
      (comment) =>
        comment.body?.includes(SUMMARY_MARKER) &&
        (login === undefined || isOwnComment(comment, login)),
    )
    .sort(
      (a, b) =>
        new Date(b.created_at ?? 0).getTime() -
        new Date(a.created_at ?? 0).getTime(),
    );

  if (owned.length === 0) {
    ghApi(
      [
        "--method",
        "POST",
        `repos/${meta.owner}/${meta.repo}/issues/${meta.number}/comments`,
        "--input",
        "-",
      ],
      { body },
    );
    return false;
  }

  const [keep, ...extras] = owned;
  ghApi(
    [
      "--method",
      "PATCH",
      `repos/${meta.owner}/${meta.repo}/issues/comments/${keep.id}`,
      "--input",
      "-",
    ],
    { body },
  );
  for (const extra of extras) {
    ghApi([
      "--method",
      "DELETE",
      `repos/${meta.owner}/${meta.repo}/issues/comments/${extra.id}`,
    ]);
  }
  return true;
}

/**
 * Puts one review run onto the pull request: every finding that lands on a
 * diff line becomes an inline comment, the summary is one sticky issue
 * comment, and comments from earlier runs are replaced so a re-run leaves one
 * copy of the review rather than a stack of them.
 */
export function publishPullRequestReview(input: {
  meta: PullRequestMeta;
  results: ReviewResult[];
  diffIndex: DiffLineIndex;
}): PublishOutcome {
  const { meta, results, diffIndex } = input;
  const findings = collectReviewFindings(results);

  deleteInlineComments(meta);

  let inlineComments = 0;
  for (const item of findings) {
    const location = locateFinding(diffIndex, item.finding);
    if (!location) continue;
    try {
      postInlineComment(meta, location, buildInlineBody(item));
      inlineComments++;
    } catch {
      // A comment GitHub refuses (for example a stale position) is still in
      // the summary, which is the list that must be complete.
    }
  }

  const markdown = buildSummaryMarkdown({
    meta,
    results,
    findings,
    inlineComments,
  });
  const summaryUpdated = upsertSummaryComment(
    meta,
    `${SUMMARY_MARKER}\n${markdown}`,
  );

  return {
    inlineComments,
    summaryUpdated,
    issues: reviewHasIssues(results, findings),
  };
}

export function buildCheckRunPayload(input: {
  meta: PullRequestMeta;
  results: ReviewResult[];
  findings: ReviewFinding[];
}): Record<string, unknown> {
  const issues = reviewHasIssues(input.results, input.findings);
  const summary = buildSummaryMarkdown({
    meta: input.meta,
    results: input.results,
    findings: input.findings,
    inlineComments: 0,
  }).slice(0, 60_000);

  return {
    name: "tnt review",
    head_sha: input.meta.headRefOid,
    status: "completed",
    conclusion: issues ? "failure" : "success",
    output: {
      title: issues ? "TNT review found issues" : "TNT review passed",
      summary,
    },
  };
}

export function postReviewCheckRun(input: {
  meta: PullRequestMeta;
  results: ReviewResult[];
  findings: ReviewFinding[];
}): void {
  ghApi(
    [
      "--method",
      "POST",
      `repos/${input.meta.owner}/${input.meta.repo}/check-runs`,
      "--input",
      "-",
    ],
    buildCheckRunPayload(input),
  );
}
