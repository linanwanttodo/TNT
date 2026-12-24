import * as http from "http";
import type { AddressInfo } from "net";

import {
  matchesDomain,
  parseDuckDuckGoLite,
  parseExaSearchText,
  queryWithDomains,
  webSearchTool,
} from "core/tools/webSearch.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";


// The suite drives a real loopback server, which the guard exists to keep
// production traffic away from; the guard's own behavior is covered in
// urlGuard.test.ts, so here it passes the configured endpoint through.
vi.mock("core/util/urlGuard.js", () => ({
  assertPublicHttpUrl: (raw: string) => Promise.resolve(new URL(raw)),
  fetchPublicUrl: (raw: string | URL, init?: RequestInit) =>
    fetch(raw, { ...init, redirect: "manual" }),
  resolveConfiguredSearchEndpoint: () =>
    Promise.resolve(new URL(process.env.TNT_WEB_SEARCH_URL ?? "")),
  hasConfiguredSearchEndpoint: () => Boolean(process.env.TNT_WEB_SEARCH_URL),
}));

let server: http.Server;
let base: string;
let lastUrl: URL | undefined;
let lastAuthorization: string | undefined;

beforeEach(async () => {
  server = http.createServer((req, res) => {
    lastUrl = new URL(req.url ?? "/", "http://127.0.0.1");
    lastAuthorization = req.headers.authorization;
    if (lastUrl.pathname === "/fail") {
      res.writeHead(500);
      res.end("no");
      return;
    }
    res.writeHead(200, { "Content-Type": "application/json" });
    if (lastUrl.pathname === "/empty") {
      res.end(JSON.stringify({ results: [] }));
      return;
    }
    if (lastUrl.pathname === "/mixed") {
      res.end(
        JSON.stringify({
          results: [
            {
              title: "TS on example",
              url: "https://example.com/ts",
              description: "Not the one asked for.",
            },
            {
              title: "Python typing",
              url: "https://docs.python.org/3/library/typing.html",
              description: "The one asked for.",
            },
          ],
        }),
      );
      return;
    }
    res.end(
      JSON.stringify({
        results: [
          {
            title: "TS handbook",
            url: "https://example.com/ts",
            description: "The language reference.",
          },
          {
            title: "TS release notes",
            url: "https://example.com/releases",
            description: "What changed.",
          },
        ],
      }),
    );
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
});

afterEach(async () => {
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  server.closeAllConnections?.();
  await new Promise<void>((resolve) => server.close(() => resolve()));
});

describe("parseDuckDuckGoLite", () => {
  it("reads titles, resolved links and snippets", () => {
    const html = [
      `<a rel="nofollow" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.com%2Fa&amp;rut=x" class="result-link">Example <b>A</b></a>`,
      `<td class="result-snippet">A &amp; B</td>`,
      `<a rel="nofollow" href="https://example.com/b" class="result-link">Example B</a>`,
      `<td class="result-snippet">Second</td>`,
    ].join("\n");

    expect(parseDuckDuckGoLite(html, 2)).toEqual([
      {
        title: "Example A",
        url: "https://example.com/a",
        snippet: "A & B",
      },
      {
        title: "Example B",
        url: "https://example.com/b",
        snippet: "Second",
      },
    ]);
  });

  it("returns nothing for a page with no result links", () => {
    expect(parseDuckDuckGoLite("<html><body>no results</body></html>")).toEqual(
      [],
    );
  });

  it("keeps a snippet with the result it followed", () => {
    // The lite page emits a `result-snippet` cell only when there is something
    // to show, so a page can carry three links and two snippets. Pairing the
    // two lists by index - which this parser used to do - hands the third
    // result's snippet to the second one and reports the real pair as empty,
    // i.e. a citation the model believes because nothing contradicted it.
    const html = [
      `<a href="https://example.com/a" class="result-link">First</a>`,
      `<td class="result-snippet">One</td>`,
      `<a href="https://example.com/b" class="result-link">Second</a>`,
      `<a href="https://example.com/c" class="result-link">Third</a>`,
      `<td class="result-snippet">Three</td>`,
    ].join("\n");

    expect(parseDuckDuckGoLite(html, 3)).toEqual([
      { title: "First", url: "https://example.com/a", snippet: "One" },
      { title: "Second", url: "https://example.com/b", snippet: "" },
      { title: "Third", url: "https://example.com/c", snippet: "Three" },
    ]);
  });
});

describe("parseExaSearchText", () => {
  it("turns Exa's text blocks into citable results", () => {
    const text = [
      "Title: Node.js proxy support",
      "URL: https://nodejs.org/api/http.html",
      "Published: N/A",
      "Author: N/A",
      "Highlights:",
      "Use the environment proxy settings.",
      "",
      "Title: Enterprise networking",
      "URL: https://nodejs.org/learn/http/enterprise-network-configuration",
      "Highlights: Proxy configuration.",
    ].join("\n");

    expect(parseExaSearchText(text, 2)).toEqual([
      {
        title: "Node.js proxy support",
        url: "https://nodejs.org/api/http.html",
        snippet: "Use the environment proxy settings.",
      },
      {
        title: "Enterprise networking",
        url: "https://nodejs.org/learn/http/enterprise-network-configuration",
        snippet: "Proxy configuration.",
      },
    ]);
  });
});

describe("WebSearch", () => {
  it("uses Exa before DuckDuckGo and falls back when Exa fails", async () => {
    const calls: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        calls.push(url);
        if (url.startsWith("https://mcp.exa.ai/mcp")) {
          throw new TypeError("fetch failed");
        }
        return new Response(
          [
            '<a href="https://example.com/a" class="result-link">Fallback result</a>',
            '<td class="result-snippet">DuckDuckGo answer</td>',
          ].join("\n"),
          { status: 200 },
        );
      }),
    );

    const text = await webSearchTool.run!({ query: "proxy" });

    expect(calls[0]).toContain("https://mcp.exa.ai/mcp");
    expect(calls[1]).toContain("https://html.duckduckgo.com/html/");
    expect(text).toContain("Fallback result");
    expect(text).toContain("https://example.com/a");
  });

  it("surfaces a DuckDuckGo challenge instead of reporting no results", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        if (String(input).startsWith("https://mcp.exa.ai/mcp")) {
          throw new TypeError("fetch failed");
        }
        return new Response(
          "<html><title>DuckDuckGo</title>anomaly challenge</html>",
          {
            status: 202,
          },
        );
      }),
    );

    await expect(webSearchTool.run!({ query: "proxy" })).rejects.toThrow(
      /DuckDuckGo.*challenge/i,
    );
  });

  it("returns Exa results without requiring a configured endpoint", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(
            'data: {"result":{"content":[{"type":"text","text":"Title: Exa result\\nURL: https://example.com/exa\\nHighlights:\\nFound it."}]}}\n\n',
            { status: 200 },
          ),
      ),
    );

    const text = await webSearchTool.run!({ query: "proxy" });

    expect(text).toContain("Exa result");
    expect(text).toContain("https://example.com/exa");
    expect(text).toContain("Found it.");
  });

  it("is read-only", () => {
    expect(webSearchTool.readonly).toBe(true);
  });

  it("ends the search wait on abort and does not fall back", async () => {
    const calls: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        calls.push(String(input));
        return new Promise((_resolve, reject) => {
          init?.signal?.addEventListener(
            "abort",
            () => reject(init.signal?.reason),
            { once: true },
          );
        });
      }),
    );

    const controller = new AbortController();
    const running = webSearchTool.run!(
      { query: "proxy" },
      {
        toolCallId: "call-1",
        parallelToolCallCount: 1,
        signal: controller.signal,
      },
    );
    await vi.waitFor(() => expect(calls).toHaveLength(1));
    controller.abort();

    await expect(running).rejects.toThrow();
    // The fallback endpoint never gets a turn: a stop is not a failure of
    // the first endpoint to route around.
    expect(calls).toHaveLength(1);
  });

  it("uses the configured JSON endpoint and formats its results", async () => {
    vi.stubEnv("TNT_WEB_SEARCH_URL", `${base}/search`);
    vi.stubEnv("TNT_WEB_SEARCH_KEY", "secret");

    const text = await webSearchTool.run!({ query: "typescript", count: 2 });

    expect(text).toContain('Web results for "typescript":');
    expect(text).toContain("1. TS handbook");
    expect(text).toContain("https://example.com/ts");
    expect(text).toContain("The language reference.");
    expect(lastUrl?.searchParams.get("q")).toBe("typescript");
    expect(lastUrl?.searchParams.get("count")).toBe("2");
    expect(lastAuthorization).toBe("Bearer secret");
  });

  it("caps the requested count at ten", async () => {
    vi.stubEnv("TNT_WEB_SEARCH_URL", `${base}/search`);

    await webSearchTool.run!({ query: "typescript", count: 50 });

    expect(lastUrl?.searchParams.get("count")).toBe("10");
  });

  it("says when the endpoint returned nothing", async () => {
    vi.stubEnv("TNT_WEB_SEARCH_URL", `${base}/empty`);

    await expect(webSearchTool.run!({ query: "nothing" })).resolves.toContain(
      'No web results for "nothing"',
    );
  });

  it("reports an endpoint failure", async () => {
    vi.stubEnv("TNT_WEB_SEARCH_URL", `${base}/fail`);

    await expect(webSearchTool.run!({ query: "typescript" })).rejects.toThrow(
      /Web search failed: 500/,
    );
  });

  it("refuses an empty query", async () => {
    await expect(webSearchTool.run!({ query: "  " })).rejects.toThrow(
      /needs a query/,
    );
  });

  it("previews the query", async () => {
    const processed = await webSearchTool.preprocess!({ query: "typescript" });

    expect(JSON.stringify(processed.preview)).toContain("typescript");
  });
});

describe("the domain filter", () => {
  it("treats a host as its domain and the subdomains under it", () => {
    expect(matchesDomain("https://example.com/a", "example.com")).toBe(true);
    expect(matchesDomain("https://docs.example.com/a", "example.com")).toBe(
      true,
    );
    expect(matchesDomain("https://notexample.com/a", "example.com")).toBe(
      false,
    );
    expect(
      matchesDomain("https://example.com.evil.test/a", "example.com"),
    ).toBe(false);
    expect(matchesDomain("not a url", "example.com")).toBe(false);
  });

  it("sends at most three site: terms, and none for an empty list", () => {
    expect(queryWithDomains("ts", ["a.com", "b.com", "c.com", "d.com"])).toBe(
      "ts site:a.com site:b.com site:c.com",
    );
    expect(queryWithDomains("ts", [])).toBe("ts");
  });

  it("keeps only the results from the named domains", async () => {
    vi.stubEnv("TNT_WEB_SEARCH_URL", `${base}/mixed`);

    const text = await webSearchTool.run!({
      query: "ts",
      domains: ["docs.python.org"],
    });

    expect(lastUrl?.searchParams.get("q")).toBe("ts site:docs.python.org");
    expect(text).toContain("docs.python.org");
    expect(text).not.toContain("example.com");
    expect(text).toContain('Web results for "ts" on docs.python.org:');
  });

  it("says when nothing matched the domains", async () => {
    vi.stubEnv("TNT_WEB_SEARCH_URL", `${base}/mixed`);

    const text = await webSearchTool.run!({
      query: "ts",
      domains: ["nowhere.test"],
    });

    expect(text).toBe('No web results for "ts" on nowhere.test.');
  });
});
