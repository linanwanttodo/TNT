import type { ContextItem } from "../index.js";
import { ToolAbortError, throwIfAborted } from "./abort.js";
import { fetchUrlContentImpl } from "./implementations/fetchUrlContent.js";
import { Tool, ToolRunContext } from "./types.js";
import { TntError, TntErrorReason } from "../util/errors.js";

import { envOrScaledOutputChars } from "../util/truncateOutput.js";

import { cachedFetch, rememberFetch } from "./fetchCache.js";
import { createGuardedFetch, urlRefusal } from "./fetchUrlGuard.js";
import { formatToolError } from "./toolOutput.js";

const guardedFetch = createGuardedFetch();

// Output truncation defaults
const DEFAULT_FETCH_MAX_CHARS = 20000;

function getFetchMaxChars(contextWindow?: number): number {
  return envOrScaledOutputChars(
    process.env.TNT_FETCH_MAX_OUTPUT_LENGTH,
    DEFAULT_FETCH_MAX_CHARS,
    contextWindow,
  );
}

/**
 * One page of the page: the characters the caller asked for, and - when there
 * are more - the offset that reads the next ones. The full text is what the
 * cache holds, so paging a long document walks one fetch, not one request per
 * chunk.
 */
function pageOf(content: string, offset: number, pageSize: number): string {
  const total = content.length;
  if (offset >= total) {
    return total === 0
      ? ""
      : `[no content at offset ${offset}: the page has ${total} characters]`;
  }
  const end = Math.min(total, offset + pageSize);
  const body = content.slice(offset, end);
  return end < total
    ? `${body}\n\n[characters ${offset}-${end} of ${total}; fetch again with offset ${end} for the rest]`
    : body;
}

export const fetchTool: Tool = {
  name: "Fetch",
  displayName: "Fetch",
  description:
    "Read one URL and return the page as markdown. A non-2xx response reports its status. A long page comes back one part at a time: the result ends with the characters it covered and the offset that reads the rest, so pass that offset to continue instead of fetching the URL again - a page read within the last ten minutes is answered from the cache, which is what makes paging cheap. Scripts do not run, so a page that builds itself in the browser can come back nearly empty - that is not evidence that the page has nothing, so try another source or a deeper link rather than concluding. Fetches one URL per call.",
  parameters: {
    type: "object",
    required: ["url"],
    properties: {
      url: {
        type: "string",
        description: "The URL to fetch content from",
      },
      offset: {
        type: "integer",
        description:
          "Character offset to start reading from, zero or more; use the value the previous result reported",
      },
    },
  },
  readonly: true,
  isBuiltIn: true,
  interruptible: "signal",
  preprocess: async (args) => {
    return {
      preview: [
        {
          type: "text",
          content: `Will fetch: ${args.url}`,
        },
      ],
      args,
    };
  },
  run: async (
    args: { url: string; offset?: number },
    context?: ToolRunContext,
  ): Promise<string> => {
    throwIfAborted(context?.signal);
    const { url } = args;
    const pageSize = getFetchMaxChars(context?.contextWindow);
    const requested = Number.isInteger(args.offset)
      ? (args.offset as number)
      : 0;
    const offset = requested > 0 ? requested : 0;

    try {
      const refusal = urlRefusal(url);
      if (refusal) {
        throw new TntError(TntErrorReason.Unspecified, refusal);
      }

      const cached = cachedFetch(url);
      if (cached !== undefined) {
        return pageOf(cached, offset, pageSize);
      }

      const contextItems = await fetchUrlContentImpl(
        { url },
        { fetch: guardedFetch },
      );
      throwIfAborted(context?.signal);

      if (contextItems.length === 0) {
        throw new TntError(
          TntErrorReason.Unspecified,
          formatToolError({
            what: `Could not fetch content from ${url}`,
            why: "the page returned no readable text",
            nextStep:
              "check that the URL is reachable, or look for another source with WebSearch",
          }),
        );
      }

      // Format the results for CLI display
      const combinedContent = contextItems
        .filter((item: ContextItem) => item.name !== "Truncation warning")
        .map((item: ContextItem) => item.content)
        .join("\n\n");

      // The cache holds the whole page: paging must not depend on how much of
      // it this particular call was asked to show.
      rememberFetch(url, combinedContent);
      return pageOf(combinedContent, offset, pageSize);
    } catch (error) {
      if (error instanceof TntError || error instanceof ToolAbortError) {
        throw error;
      }
      throw new Error(
        formatToolError({
          what: error instanceof Error ? error.message : String(error),
          why: "the URL could not be read",
          nextStep:
            "check the URL and try again; if the site blocks direct reads, use WebSearch to find another source",
        }),
      );
    }
  },
};
