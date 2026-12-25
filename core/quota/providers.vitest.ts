import { describe, expect, it } from "vitest";

import { fetchQuotaLine, fetchQuotas, quotaProviderOrder } from "./providers";

const jsonResponse = (body: unknown, ok = true): Response =>
  ({
    ok,
    status: ok ? 200 : 500,
    json: async () => body,
  }) as unknown as Response;

const failingFetch = (async () => {
  throw new Error("offline");
}) as unknown as typeof fetch;

describe("quota providers", () => {
  it("orders the known providers", () => {
    expect(quotaProviderOrder()).toEqual([
      "deepseek",
      "opencode",
      "openrouter",
    ]);
  });

  it("reads a DeepSeek balance in yuan and cents", async () => {
    const fetchImpl = (async () =>
      jsonResponse({
        is_available: true,
        balance_infos: [
          {
            currency: "CNY",
            total_balance: "42.50",
            granted_balance: "10.00",
            topped_up_balance: "32.50",
          },
        ],
      })) as unknown as typeof fetch;
    const line = await fetchQuotaLine(
      { provider: "deepseek", apiKey: "sk-test" },
      fetchImpl,
    );
    expect(line.provider).toBe("deepseek");
    expect(line.value).toContain("42.50");
  });

  it("reports a missing key instead of querying", async () => {
    const line = await fetchQuotaLine({ provider: "deepseek" }, failingFetch);
    expect(line.detail).toBe("no API key");
    expect(line.value).toBe("-");
  });

  it("reads OpenRouter credits", async () => {
    const fetchImpl = (async () =>
      jsonResponse({
        data: { total_credits: 12, total_usage: 2.5 },
      })) as unknown as typeof fetch;
    const line = await fetchQuotaLine(
      { provider: "openrouter", apiKey: "sk-or" },
      fetchImpl,
    );
    expect(line.provider).toBe("openrouter");
    expect(line.value).toContain("9.50");
  });

  it("reads OpenCode Zen windows by machine id", async () => {
    const calls: string[] = [];
    const fetchImpl = (async (url: string) => {
      calls.push(url);
      return jsonResponse({
        rolling: { percent: 25 },
        weekly: { percent: 50 },
      });
    }) as unknown as typeof fetch;
    const line = await fetchQuotaLine({ provider: "opencode" }, fetchImpl);
    expect(calls[0]).toContain("/usage");
    expect(line.provider).toBe("opencode");
    expect(line.value).toContain("rolling 75% left");
  });

  it("reports providers without a balance endpoint", async () => {
    const line = await fetchQuotaLine(
      { provider: "anthropic", apiKey: "sk" },
      failingFetch,
    );
    expect(line.detail).toBe("no balance endpoint");
  });

  it("survives a failing fetch", async () => {
    const line = await fetchQuotaLine(
      { provider: "deepseek", apiKey: "sk-test" },
      failingFetch,
    );
    expect(line.provider).toBe("deepseek");
    expect(line.value).toBe("-");
  });

  it("queries each provider once and sorts the lines", async () => {
    const fetchImpl = (async () =>
      jsonResponse({
        is_available: true,
        balance_infos: [{ currency: "USD", total_balance: "1.00" }],
      })) as unknown as typeof fetch;
    const lines = await fetchQuotas(
      [
        { provider: "deepseek", apiKey: "a" },
        { provider: "deepseek", apiKey: "b" },
        { provider: "anthropic" },
      ],
      fetchImpl,
    );
    expect(lines.map((line) => line.provider)).toEqual([
      "anthropic",
      "deepseek",
    ]);
  });
});
