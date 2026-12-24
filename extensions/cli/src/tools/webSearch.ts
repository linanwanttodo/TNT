import { throwIfAborted } from "core/tools/abort.js";
import { Tool, ToolRunContext } from "core/tools/types.js";
import { TntError, TntErrorReason } from "core/util/errors.js";
import {
  fetchPublicUrl,
  hasConfiguredSearchEndpoint,
  resolveConfiguredSearchEndpoint,
} from "core/util/urlGuard.js";

import { logger } from "../utils/logger.js";

const DEFAULT_SEARCH_URL = "https://html.duckduckgo.com/html/";
const EXA_SEARCH_URL = "https://mcp.exa.ai/mcp";
const DEFAULT_COUNT = 5;
const MAX_COUNT = 10;
const TIMEOUT_MS = 25_000;
const MAX_BODY_CHARS = 500_000;

export interface SearchResult {
  title: string;
  url: string;
  snippet: string;
}

function decodeEntities(text: string): string {
  return text
    .replace(/&amp;/g, "&")
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&quot;/g, '"')
    .replace(/&#39;|&apos;/g, "'")
    .replace(/&nbsp;/g, " ")
    .replace(/&#(\d+);/g, (_, code: string) =>
      String.fromCharCode(Number(code)),
    )
    .replace(/&#x([0-9a-f]+);/gi, (_, code: string) =>
      String.fromCharCode(parseInt(code, 16)),
    );
}

function cleanText(html: string): string {
  return decodeEntities(html.replace(/<[^>]*>/g, " "))
    .replace(/\s+/g, " ")
    .trim();
}

/** DuckDuckGo wraps result links in a redirect; the target is in `uddg`. */
function resolveResultUrl(href: string): string {
  const decoded = decodeEntities(href);
  try {
    const url = new URL(decoded, DEFAULT_SEARCH_URL);
    const target = url.searchParams.get("uddg");
    return target ? decodeURIComponent(target) : url.toString();
  } catch {
    return decoded;
  }
}

/**
 * The lite HTML page is a table: each result link is followed by its own
 * snippet cell, and a result with nothing to show emits no cell at all. So this
 * is one scan in document order and a snippet can only attach to the link that
 * preceded it. Collecting links and snippets as two lists and pairing them by
 * index shifted every later snippet onto the wrong result the moment one was
 * missing - a citation the model has no way to distrust.
 */
export function parseDuckDuckGoLite(
  html: string,
  count: number = DEFAULT_COUNT,
): SearchResult[] {
  const results: SearchResult[] = [];
  let owed: SearchResult | undefined;
  for (const match of html.matchAll(
    /<a\b[^>]*>[\s\S]*?<\/a>|<td\b[^>]*class=['"]result-snippet['"][^>]*>[\s\S]*?<\/td>/gi,
  )) {
    const tag = match[0];
    if (/^<a\b/i.test(tag)) {
      if (!/class=['"]result-link['"]/i.test(tag)) {
        continue;
      }
      const href = /href=['"]([^'"]+)['"]/i.exec(tag)?.[1];
      if (!href) {
        continue;
      }
      if (results.length >= count) {
        break;
      }
      owed = {
        title: cleanText(
          tag.replace(/^<a\b[^>]*>/i, "").replace(/<\/a>$/i, ""),
        ),
        url: resolveResultUrl(href),
        snippet: "",
      };
      results.push(owed);
      continue;
    }
    // The most recent link that is still owed one - never an earlier one, and
    // never a second cell for a link that already has its snippet.
    if (!owed || owed.snippet !== "") {
      continue;
    }
    owed.snippet = cleanText(
      tag.replace(/^<td\b[^>]*>/i, "").replace(/<\/td>$/i, ""),
    );
  }
  return results;
}

export function parseExaSearchText(
  text: string,
  count: number = DEFAULT_COUNT,
): SearchResult[] {
  const results: SearchResult[] = [];
  const blocks = text.split(/^Title:\s*/m).slice(1);
  for (const block of blocks) {
    const lines = block.split(/\r?\n/);
    const title = lines.shift()?.trim() ?? "";
    const urlLine = lines.findIndex((line) => line.startsWith("URL:"));
    if (!title || urlLine < 0) continue;
    const url = lines[urlLine].slice("URL:".length).trim();
    if (!/^https?:\/\//i.test(url)) continue;
    const snippet = lines
      .slice(urlLine + 1)
      .map((line) => line.replace(/^Highlights:\s*/i, ""))
      .filter((line) => {
        const trimmed = line.trim();
        return trimmed !== "" && !/^(Published|Author):/i.test(trimmed);
      })
      .join("\n")
      .trim();
    results.push({ title, url, snippet });
    if (results.length >= count) break;
  }
  return results;
}

function exaTextFromResponse(body: string): string {
  const texts: string[] = [];
  for (const line of body.split(/\r?\n/)) {
    if (!line.startsWith("data:")) continue;
    const payload = line.slice("data:".length).trim();
    if (!payload || payload === "[DONE]") continue;
    try {
      const parsed = JSON.parse(payload) as {
        result?: { content?: Array<{ type?: string; text?: string }> };
      };
      for (const item of parsed.result?.content ?? []) {
        if (item.type === "text" && item.text) texts.push(item.text);
      }
    } catch {
      // A progress event or keep-alive is not a search result.
    }
  }
  return texts.join("\n\n");
}

/** A result belongs to a domain when its host is that domain or under it. */
export function matchesDomain(url: string, domain: string): boolean {
  try {
    const host = new URL(url).hostname.toLowerCase();
    const wanted = domain.toLowerCase().replace(/^\./, "");
    return host === wanted || host.endsWith(`.${wanted}`);
  } catch {
    return false;
  }
}

/**
 * The search engines behind both endpoints honour `site:`, which is what makes
 * a domain filter actually find results instead of discarding the five the page
 * happened to return. Three terms is the usual ceiling before the query stops
 * being a query.
 */
export function queryWithDomains(query: string, domains: string[]): string {
  return [query, ...domains.slice(0, 3).map((domain) => `site:${domain}`)].join(
    " ",
  );
}

/** The caller's stop alongside the search's own bound, whichever lands first. */
function searchSignal(signal?: AbortSignal): AbortSignal {
  const timeout = AbortSignal.timeout(TIMEOUT_MS);
  return signal ? AbortSignal.any([signal, timeout]) : timeout;
}

function boundedCount(value: unknown): number {
  const parsed = Number(value);
  if (!Number.isFinite(parsed) || parsed <= 0) {
    return DEFAULT_COUNT;
  }
  return Math.min(Math.floor(parsed), MAX_COUNT);
}

async function searchJsonEndpoint(
  query: string,
  count: number,
  signal?: AbortSignal,
): Promise<SearchResult[]> {
  const endpoint = await resolveConfiguredSearchEndpoint();
  endpoint.searchParams.set("q", query);
  endpoint.searchParams.set("count", String(count));

  const headers: Record<string, string> = { Accept: "application/json" };
  const key = process.env.TNT_WEB_SEARCH_KEY;
  if (key) {
    headers.Authorization = `Bearer ${key}`;
  }

  const response = await fetchPublicUrl(endpoint, {
    headers,
    signal: searchSignal(signal),
  });
  if (!response.ok) {
    throw new TntError(
      TntErrorReason.Unspecified,
      `Web search failed: ${response.status} ${response.statusText}`,
    );
  }

  const body = (await response.text()).slice(0, MAX_BODY_CHARS);
  const parsed = JSON.parse(body) as { results?: unknown };
  const raw = Array.isArray(parsed.results) ? parsed.results : [];
  return raw
    .slice(0, count)
    .map((entry) => {
      const item = entry as {
        title?: unknown;
        url?: unknown;
        description?: unknown;
        snippet?: unknown;
      };
      return {
        title: String(item.title ?? ""),
        url: String(item.url ?? ""),
        snippet: String(item.description ?? item.snippet ?? ""),
      };
    })
    .filter((result) => result.url !== "");
}

async function searchExa(
  query: string,
  count: number,
  signal?: AbortSignal,
): Promise<SearchResult[]> {
  const endpoint = new URL(EXA_SEARCH_URL);
  const key = process.env.EXA_API_KEY?.trim();
  if (key) endpoint.searchParams.set("exaApiKey", key);
  const response = await fetchPublicUrl(endpoint, {
    method: "POST",
    headers: {
      Accept: "application/json, text/event-stream",
      "Content-Type": "application/json",
    },
    body: JSON.stringify({
      jsonrpc: "2.0",
      id: 1,
      method: "tools/call",
      params: {
        name: "web_search_exa",
        arguments: { query, numResults: count },
      },
    }),
    signal: searchSignal(signal),
    allowedHosts: [endpoint.hostname],
    resolveWithProxy: true,
  });
  if (!response.ok) {
    const detail = (await response.text()).slice(0, 500).trim();
    throw new TntError(
      TntErrorReason.Unspecified,
      `Exa web search failed: ${response.status} ${response.statusText}${
        detail ? `: ${detail}` : ""
      }`,
    );
  }
  const body = (await response.text()).slice(0, MAX_BODY_CHARS);
  return parseExaSearchText(exaTextFromResponse(body), count);
}

async function searchPublicHtml(
  query: string,
  count: number,
  signal?: AbortSignal,
): Promise<SearchResult[]> {
  const endpoint = new URL(DEFAULT_SEARCH_URL);
  const response = await fetchPublicUrl(endpoint, {
    method: "POST",
    headers: {
      Accept: "text/html",
      "Content-Type": "application/x-www-form-urlencoded",
      "User-Agent":
        "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36",
    },
    body: new URLSearchParams({ q: query }).toString(),
    signal: searchSignal(signal),
    allowedHosts: [endpoint.hostname],
    resolveWithProxy: true,
  });
  if (response.status === 202) {
    await response.body?.cancel();
    throw new TntError(
      TntErrorReason.Unspecified,
      "DuckDuckGo web search returned a challenge page (HTTP 202). Try again later or configure TNT_WEB_SEARCH_URL.",
    );
  }
  if (!response.ok) {
    throw new TntError(
      TntErrorReason.Unspecified,
      `DuckDuckGo web search failed: ${response.status} ${response.statusText}`,
    );
  }
  const html = (await response.text()).slice(0, MAX_BODY_CHARS);
  return parseDuckDuckGoLite(html, count);
}

async function searchBuiltInEndpoints(
  query: string,
  count: number,
  signal?: AbortSignal,
): Promise<SearchResult[]> {
  try {
    const results = await searchExa(query, count, signal);
    if (results.length > 0) return results;
  } catch (error) {
    // A stop is not an endpoint failure: falling back would spend the
    // second endpoint's wait ignoring the stop that ended the first.
    if (signal?.aborted) throw error;
    loggerDebugSearchFailure("Exa", error);
  }
  throwIfAborted(signal);
  try {
    return await searchPublicHtml(query, count, signal);
  } catch (error) {
    loggerDebugSearchFailure("DuckDuckGo", error);
    throw error;
  }
}

function loggerDebugSearchFailure(provider: string, error: unknown): void {
  logger.debug(`WebSearch ${provider} failed`, error);
}

export const webSearchTool: Tool = {
  name: "WebSearch",
  displayName: "Web Search",
  description: `Search the web and return titles, URLs and short snippets. Use it when the answer depends on something outside the workspace: current documentation, a release note, an error message from a project this repository does not contain, or a fact the model may have stale.
Exa is tried first and DuckDuckGo is the keyless fallback. Set EXA_API_KEY to raise Exa's limits. Set TNT_WEB_SEARCH_URL to a JSON endpoint that returns {"results":[{"title","url","description"}]}, and TNT_WEB_SEARCH_KEY if it needs a bearer token. Results are search snippets, not evidence: open a promising page with Fetch before relying on its content. Pass domains to keep the search to a site or two.`,
  parameters: {
    type: "object",
    required: ["query"],
    properties: {
      query: {
        type: "string",
        description: "The search query",
      },
      count: {
        type: "number",
        description: `How many results to return (default ${DEFAULT_COUNT}, maximum ${MAX_COUNT})`,
      },
      domains: {
        type: "array",
        items: { type: "string" },
        description:
          "Only return results from these domains, e.g. docs.python.org; the first three are sent as site: terms",
      },
    },
  },
  readonly: true,
  isBuiltIn: true,
  interruptible: "signal",
  preprocess: async (args) => ({
    args,
    preview: [
      {
        type: "text",
        content: `Will search the web for: "${String(args?.query ?? "")}"`,
      },
    ],
  }),
  run: async (
    args: {
      query: string;
      count?: number;
      domains?: string[];
    },
    context?: ToolRunContext,
  ): Promise<string> => {
    throwIfAborted(context?.signal);
    const query = typeof args.query === "string" ? args.query.trim() : "";
    if (!query) {
      throw new TntError(
        TntErrorReason.Unspecified,
        "WebSearch needs a query.",
      );
    }
    const domains = (Array.isArray(args.domains) ? args.domains : [])
      .filter((domain): domain is string => typeof domain === "string")
      .map((domain) => domain.trim())
      .filter((domain) => domain !== "");
    const count = boundedCount(args.count);
    const searchQuery =
      domains.length > 0 ? queryWithDomains(query, domains) : query;
    const found = hasConfiguredSearchEndpoint()
      ? await searchJsonEndpoint(searchQuery, count, context?.signal)
      : await searchBuiltInEndpoints(searchQuery, count, context?.signal);
    // The site: terms are a request, not a guarantee, so the filter holds.
    const results =
      domains.length > 0
        ? found.filter((result) =>
            domains.some((domain) => matchesDomain(result.url, domain)),
          )
        : found;

    const scope = domains.length > 0 ? ` on ${domains.join(", ")}` : "";
    if (results.length === 0) {
      return `No web results for "${query}"${scope}.`;
    }
    const lines = results.map(
      (result, index) =>
        `${index + 1}. ${result.title}\n   ${result.url}${
          result.snippet ? `\n   ${result.snippet}` : ""
        }`,
    );
    return `Web results for "${query}"${scope}:\n\n${lines.join("\n\n")}`;
  },
};
