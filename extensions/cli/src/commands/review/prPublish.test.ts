import { execFileSync } from "child_process";

import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  INLINE_MARKER,
  postReviewCheckRun,
  publishPullRequestReview,
  SUMMARY_MARKER,
} from "./prComments.js";
import { indexDiffLines } from "./prDiffMap.js";
import type { PullRequestMeta } from "./prTarget.js";
import type { ReviewResult } from "./renderReport.js";

vi.mock("child_process", async (importOriginal) => {
  const actual = await importOriginal<typeof import("child_process")>();
  return { ...actual, execFileSync: vi.fn() };
});

const mockedExec = vi.mocked(execFileSync);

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

const diff = `diff --git a/src/pay.ts b/src/pay.ts
--- a/src/pay.ts
+++ b/src/pay.ts
@@ -10,2 +10,3 @@
 const a = 1;
+const b = 2;
 return a;
`;

const results: ReviewResult[] = [
  {
    agent: "review.md",
    name: "review",
    status: "fail",
    patch: "",
    output: `<tnt-findings>
high|src/pay.ts:11|amount can be negative
low|src/other.ts:3|not in the diff
</tnt-findings>`,
    duration: 1,
  },
];

interface Call {
  args: string[];
  input?: string;
}

function calls(): Call[] {
  return mockedExec.mock.calls.map(([, args, options]) => ({
    args: args as string[],
    input: (options as { input?: string } | undefined)?.input,
  }));
}

interface FixtureComment {
  id: number;
  body: string;
  created_at?: string;
  user?: { login?: string };
}

function routeGithub(input: {
  inlineComments?: FixtureComment[];
  issueComments?: FixtureComment[];
}) {
  mockedExec.mockImplementation(((_file: string, args: string[]) => {
    const call = args.join(" ");
    if (call === "api user") {
      return JSON.stringify({ login: "tester" });
    }
    if (call.includes("--paginate")) {
      if (call.includes("/pulls/42/comments")) {
        return JSON.stringify([input.inlineComments ?? []]);
      }
      if (call.includes("/issues/42/comments")) {
        return JSON.stringify([input.issueComments ?? []]);
      }
    }
    return "{}";
  }) as never);
}

beforeEach(() => {
  mockedExec.mockReset();
});

describe("writing a review back to a pull request", () => {
  it("replaces old inline comments, posts new ones and updates the summary", () => {
    routeGithub({
      inlineComments: [
        {
          id: 55,
          body: `old\n\n${INLINE_MARKER}`,
          created_at: "2026-01-01T00:00:00Z",
          user: { login: "tester" },
        },
        { id: 56, body: "someone else's comment" },
      ],
      issueComments: [
        {
          id: 77,
          body: `${SUMMARY_MARKER}\nold summary`,
          created_at: "2026-01-01T00:00:00Z",
          user: { login: "tester" },
        },
      ],
    });

    const outcome = publishPullRequestReview({
      meta,
      results,
      diffIndex: indexDiffLines(diff),
    });

    expect(outcome).toEqual({
      inlineComments: 1,
      summaryUpdated: true,
      issues: true,
    });

    const written = calls();
    expect(
      written.some(
        (c) =>
          c.args.includes("DELETE") &&
          c.args.includes("repos/acme/app/pulls/comments/55"),
      ),
    ).toBe(true);
    expect(written.some((c) => c.args.includes("pulls/comments/56"))).toBe(
      false,
    );

    const inlinePost = written.find(
      (c) =>
        c.args.includes("POST") &&
        c.args.some((a) => a.includes("/pulls/42/comments")),
    );
    expect(inlinePost).toBeDefined();
    const payload = JSON.parse(inlinePost!.input!);
    expect(payload).toMatchObject({
      commit_id: meta.headRefOid,
      path: "src/pay.ts",
      line: 11,
      side: "RIGHT",
    });
    expect(payload.body).toContain(INLINE_MARKER);

    const summaryPatch = written.find(
      (c) =>
        c.args.includes("PATCH") &&
        c.args.includes("repos/acme/app/issues/comments/77"),
    );
    expect(summaryPatch).toBeDefined();
    const summary = JSON.parse(summaryPatch!.input!);
    expect(summary.body).toContain(SUMMARY_MARKER);
    expect(summary.body).toContain("src/other.ts:3");
  });

  it("creates a summary comment when the pull request has none yet", () => {
    routeGithub({});

    const outcome = publishPullRequestReview({
      meta,
      results,
      diffIndex: indexDiffLines(diff),
    });
    expect(outcome.summaryUpdated).toBe(false);

    const summaryPost = calls().find(
      (c) =>
        c.args.includes("POST") &&
        c.args.some((a) => a.includes("/issues/42/comments")),
    );
    expect(summaryPost).toBeDefined();
    expect(JSON.parse(summaryPost!.input!).body).toContain(SUMMARY_MARKER);
  });

  it("keeps a finding in the summary when GitHub rejects its inline comment", () => {
    mockedExec.mockImplementation(((_file: string, args: string[]) => {
      const call = args.join(" ");
      if (call.includes("--paginate")) return JSON.stringify([[]]);
      if (call.includes("POST") && call.includes("/pulls/42/comments")) {
        throw new Error("Unprocessable Entity");
      }
      return "{}";
    }) as never);

    const outcome = publishPullRequestReview({
      meta,
      results,
      diffIndex: indexDiffLines(diff),
    });
    expect(outcome.inlineComments).toBe(0);
    const summaryPost = calls().find(
      (c) =>
        c.args.includes("POST") &&
        c.args.some((a) => a.includes("/issues/42/comments")),
    );
    expect(JSON.parse(summaryPost!.input!).body).toContain("src/pay.ts:11");
  });

  it("posts a failing check run when issues were found", () => {
    postReviewCheckRun({
      meta,
      results,
      findings: [
        {
          reviewName: "review",
          finding: {
            severity: "high",
            file: "src/pay.ts",
            line: 11,
            message: "amount can be negative",
          },
        },
      ],
    });

    const post = calls().find((c) =>
      c.args.some((a) => a.includes("/check-runs")),
    );
    expect(post).toBeDefined();
    expect(JSON.parse(post!.input!)).toMatchObject({
      name: "tnt review",
      conclusion: "failure",
    });
  });
});
