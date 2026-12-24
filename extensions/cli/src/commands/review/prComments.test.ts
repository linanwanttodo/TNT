import { describe, expect, it } from "vitest";

import {
  buildCheckRunPayload,
  buildInlineBody,
  buildSummaryMarkdown,
  collectReviewFindings,
  INLINE_MARKER,
  reviewHasIssues,
  SUMMARY_MARKER,
} from "./prComments.js";
import type { PullRequestMeta } from "./prTarget.js";
import type { ReviewResult } from "./renderReport.js";

const meta: PullRequestMeta = {
  number: 42,
  url: "https://github.com/acme/app/pull/42",
  title: "Add payments",
  baseRefName: "main",
  headRefName: "payments",
  headRefOid: "abcdef1234567890",
  owner: "acme",
  repo: "app",
};

function result(overrides: Partial<ReviewResult> = {}): ReviewResult {
  return {
    agent: ".tnt/agents/review.md",
    name: "review",
    status: "pass",
    patch: "",
    output: "",
    duration: 1.2,
    ...overrides,
  };
}

const findingsOutput = `Looks mostly fine.

<tnt-findings>
high|src/pay.ts:12|amount can be negative
low|src/pay.ts|rename b
</tnt-findings>`;

describe("collecting findings and deciding the verdict", () => {
  it("reads the findings block of every check", () => {
    const found = collectReviewFindings([
      result({ status: "fail", output: findingsOutput }),
      result({ name: "security", output: "no block here" }),
    ]);
    expect(found.map((f) => `${f.reviewName}:${f.finding.severity}`)).toEqual([
      "review:high",
      "review:low",
    ]);
  });

  it("treats findings without a patch as issues", () => {
    const results = [result({ output: findingsOutput })];
    expect(reviewHasIssues(results, collectReviewFindings(results))).toBe(true);
  });

  it("passes when every check passed with no findings", () => {
    const results = [result({ output: "all good" })];
    expect(reviewHasIssues(results, collectReviewFindings(results))).toBe(
      false,
    );
  });

  it("treats an errored check as issues", () => {
    const results = [result({ status: "error", error: "boom" })];
    expect(reviewHasIssues(results, collectReviewFindings(results))).toBe(true);
  });
});

describe("the summary and inline comments", () => {
  it("writes one summary with a table, findings and the verdict", () => {
    const results = [
      result({ status: "fail", output: findingsOutput, duration: 2 }),
      result({ name: "security", duration: 1.5 }),
    ];
    const findings = collectReviewFindings(results);
    const body = buildSummaryMarkdown({
      meta,
      results,
      findings,
      inlineComments: 1,
    });

    expect(body).toContain("## TNT review: issues found");
    expect(body).toContain("| review | 2 findings | 2.0s |");
    expect(body).toContain("| security | passed | 1.5s |");
    expect(body).toContain("**high** `src/pay.ts:12`");
    expect(body).toContain("`src/pay.ts`");
    expect(body).toContain("1 inline comment posted on the diff.");
    expect(body).not.toContain(SUMMARY_MARKER);
  });

  it("says passed when nothing was found", () => {
    const body = buildSummaryMarkdown({
      meta,
      results: [result()],
      findings: [],
      inlineComments: 0,
    });
    expect(body).toContain("## TNT review: passed");
    expect(body).toContain("No issues found in the changed lines.");
  });

  it("marks each inline comment so a re-run can find it", () => {
    const body = buildInlineBody({
      reviewName: "review",
      finding: {
        severity: "high",
        file: "src/pay.ts",
        line: 12,
        message: "amount can be negative",
      },
    });
    expect(body).toContain("**high** (review): amount can be negative");
    expect(body).toContain(INLINE_MARKER);
  });
});

describe("the check run payload", () => {
  it("fails the check when issues were found", () => {
    const results = [result({ status: "fail", output: findingsOutput })];
    const payload = buildCheckRunPayload({
      meta,
      results,
      findings: collectReviewFindings(results),
    });
    expect(payload).toMatchObject({
      name: "tnt review",
      head_sha: meta.headRefOid,
      status: "completed",
      conclusion: "failure",
    });
  });

  it("succeeds the check when the review passed", () => {
    const payload = buildCheckRunPayload({
      meta,
      results: [result()],
      findings: [],
    });
    expect(payload.conclusion).toBe("success");
  });
});
