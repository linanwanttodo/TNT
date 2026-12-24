import { execFileSync } from "child_process";

import { getLocale, setLocale } from "core/i18n/index.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  fetchPullRequestHead,
  loadPullRequest,
  parsePullRequestUrl,
} from "./prTarget.js";

vi.mock("child_process", async (importOriginal) => {
  const actual = await importOriginal<typeof import("child_process")>();
  return { ...actual, execFileSync: vi.fn() };
});

const mockedExec = vi.mocked(execFileSync);

const view = {
  number: 42,
  url: "https://github.com/acme/app/pull/42",
  title: "Add payments",
  baseRefName: "main",
  headRefName: "payments",
  headRefOid: "abcdef1234567890",
};

const diff = `diff --git a/src/pay.ts b/src/pay.ts
--- a/src/pay.ts
+++ b/src/pay.ts
@@ -1,1 +1,2 @@
 const a = 1;
+const b = 2;
`;

let previousLocale: string;
beforeEach(() => {
  previousLocale = getLocale();
  setLocale("en");
  mockedExec.mockReset();
});

afterEach(() => {
  setLocale(previousLocale as never);
});

describe("reading a pull request with gh", () => {
  it("parses owner, repo and number from a pull request URL", () => {
    expect(parsePullRequestUrl("https://github.com/acme/app/pull/42")).toEqual({
      owner: "acme",
      repo: "app",
      number: 42,
    });
    expect(parsePullRequestUrl("https://example.com/x")).toBeUndefined();
  });

  it("loads metadata and diff from gh", () => {
    mockedExec.mockImplementation(((_file: string, args: string[]) => {
      if (args[0] === "pr" && args[1] === "view") return JSON.stringify(view);
      if (args[0] === "pr" && args[1] === "diff") return diff;
      throw new Error(`unexpected ${args.join(" ")}`);
    }) as never);

    const target = loadPullRequest("42");
    expect(target.meta).toEqual({
      number: 42,
      url: view.url,
      title: view.title,
      baseRefName: "main",
      headRefName: "payments",
      headRefOid: "abcdef1234567890",
      owner: "acme",
      repo: "app",
    });
    expect(target.diffContext.changedFiles).toEqual(["src/pay.ts"]);
    expect(target.diffContext.diff).toContain("+const b = 2;");
    expect(target.diffIndex.files.has("src/pay.ts")).toBe(true);
  });

  it("refuses a reference that looks like a flag", () => {
    expect(() => loadPullRequest("--help")).toThrow(
      /Invalid pull request reference/,
    );
  });

  it("surfaces gh's own error text", () => {
    mockedExec.mockImplementation((() => {
      const error = new Error("failed") as Error & { stderr: Buffer };
      error.stderr = Buffer.from("no pull requests found for branch");
      throw error;
    }) as never);

    expect(() => loadPullRequest("42")).toThrow(
      "no pull requests found for branch",
    );
  });
});

describe("fetching the pull request head", () => {
  it("fetches pull/<n>/head and returns the sha", () => {
    mockedExec.mockImplementation(((_file: string, args: string[]) => {
      if (args[0] === "rev-parse") return "deadbeef\n";
      return "";
    }) as never);

    expect(fetchPullRequestHead(42)).toBe("deadbeef");
    const fetch = mockedExec.mock.calls.find(
      ([, args]) => (args as string[])[0] === "fetch",
    );
    expect((fetch![1] as string[]).join(" ")).toContain("pull/42/head");
  });

  it("reports a fetch failure", () => {
    mockedExec.mockImplementation((() => {
      throw new Error("could not connect");
    }) as never);
    expect(() => fetchPullRequestHead(42)).toThrow("could not connect");
  });
});
