import { describe, expect, it, vi } from "vitest";

import DocsCrawler, { MAX_DOCS_PAGES_PER_CRAWL } from "./DocsCrawler";
import GitHubCrawler from "./GitHubCrawler";

describe("docs crawl page cap", () => {
  it("defaults to 500 pages and clamps larger requests", () => {
    const byDefault = new DocsCrawler({} as any, {} as any);
    expect((byDefault as any).maxRequestsPerCrawl).toBe(500);
    expect(MAX_DOCS_PAGES_PER_CRAWL).toBe(500);

    const clamped = new DocsCrawler({} as any, {} as any, 4, 5000);
    expect((clamped as any).maxRequestsPerCrawl).toBe(500);

    const smaller = new DocsCrawler({} as any, {} as any, 4, 25);
    expect((smaller as any).maxRequestsPerCrawl).toBe(25);
  });

  it("GitHub crawler stops at the page cap", async () => {
    const crawler = new GitHubCrawler(
      new URL("https://github.com/owner/repo"),
      undefined,
      500,
    );
    (crawler as any).getGithubRepoDefaultBranch = vi.fn(async () => "main");
    (crawler as any).getGitHubRepoPaths = vi.fn(async () =>
      Array.from({ length: 600 }, (_, i) => `docs/page-${i}.md`),
    );
    (crawler as any).getGithubRepoFileContent = vi.fn(async () => "# hi");

    let count = 0;
    for await (const _page of crawler.crawl()) {
      count++;
    }
    expect(count).toBe(500);
  });
});
