import { describe, expect, test, vi } from "vitest";

import {
  fetchQuotas,
  resolveQuotaProvider,
  sortQuotaLines,
  type QuotaLine,
} from "./providers";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status });
}

describe("quota provider resolution", () => {
  test("reads the vendor from the endpoint host when the provider is generic", () => {
    expect(resolveQuotaProvider("openai", "https://api.moonshot.cn/v1")).toBe(
      "moonshot",
    );
    expect(
      resolveQuotaProvider("openai", "https://api.siliconflow.cn/v1"),
    ).toBe("siliconflow");
    expect(resolveQuotaProvider("openai", "https://api.deepseek.com/v1")).toBe(
      "deepseek",
    );
    expect(resolveQuotaProvider("opencode", "https://opencode.ai/zen/v1")).toBe(
      "opencode",
    );
    expect(
      resolveQuotaProvider("opencode", "https://opencode.ai/zen/go/v1"),
    ).toBe("opencode-go");
  });
});

describe("quota lookups", () => {
  test("reads the balance endpoints of the vendors that expose one", async () => {
    const fetchMock = vi.fn(async (url: string) => {
      if (url.includes("deepseek.com/user/balance")) {
        return jsonResponse({
          balance_infos: [
            {
              total_balance: "12.50",
              currency: "CNY",
              topped_up_balance: "10.00",
              granted_balance: "2.50",
            },
          ],
        });
      }
      if (url.includes("openrouter.ai/api/v1/credits")) {
        return jsonResponse({
          data: { total_credits: 20, total_usage: 4.5 },
        });
      }
      if (url.includes("api.moonshot.cn/v1/users/me/balance")) {
        return jsonResponse({
          data: {
            available_balance: 8,
            voucher_balance: 2,
            cash_balance: 6,
          },
        });
      }
      if (url.includes("api.siliconflow.cn/v1/user/info")) {
        return jsonResponse({
          data: { balance: "3.5", chargeBalance: "10" },
        });
      }
      return jsonResponse({}, 404);
    });

    const lines = await fetchQuotas(
      [
        { provider: "deepseek", apiKey: "k" },
        { provider: "openrouter", apiKey: "k" },
        {
          provider: "openai",
          apiKey: "k",
          apiBase: "https://api.moonshot.cn/v1",
        },
        {
          provider: "openai",
          apiKey: "k",
          apiBase: "https://api.siliconflow.cn/v1",
        },
      ],
      { fetchImpl: fetchMock as unknown as typeof fetch },
    );

    const byProvider = new Map(lines.map((line) => [line.provider, line]));
    expect(byProvider.get("deepseek")?.status).toBe("ok");
    expect(byProvider.get("deepseek")?.value).toContain("12.50");
    expect(byProvider.get("openrouter")?.value).toBe("$15.50 left");
    expect(byProvider.get("moonshot")?.value).toContain("8 available");
    expect(byProvider.get("siliconflow")?.value).toContain("3.5");
  });

  test("explains vendors without a balance endpoint instead of leaving a blank", async () => {
    const fetchMock = vi.fn(async () => jsonResponse({}, 404));
    const lines = await fetchQuotas([{ provider: "anthropic", apiKey: "k" }], {
      fetchImpl: fetchMock as unknown as typeof fetch,
    });
    expect(lines).toHaveLength(1);
    expect(lines[0]?.provider).toBe("anthropic");
    expect(lines[0]?.status).toBe("unsupported");
    expect(lines[0]?.detail).toContain("console.anthropic.com");
    expect(fetchMock).not.toHaveBeenCalled();
  });

  test("reads OpenCode Go subscription usage and needs a key for it", async () => {
    const fetchMock = vi.fn(async () =>
      jsonResponse({
        usage: {
          rolling: { percent: 25 },
          weekly: { percent: 40 },
          monthly: { percent: 10 },
        },
      }),
    );
    const lines = await fetchQuotas(
      [
        {
          provider: "opencode",
          apiKey: "token",
          apiBase: "https://opencode.ai/zen/go/v1",
        },
        { provider: "opencode", apiBase: "https://opencode.ai/zen/v1" },
      ],
      { fetchImpl: fetchMock as unknown as typeof fetch },
    );
    const go = lines.find((line) => line.provider === "opencode-go");
    expect(go?.value).toContain("rolling 75% left");
    const zen = lines.find((line) => line.provider === "opencode");
    expect(zen?.status).toBe("unsupported");
    expect(zen?.detail).toBeTruthy();

    const noKey = await fetchQuotas(
      [{ provider: "opencode", apiBase: "https://opencode.ai/zen/go/v1" }],
      { fetchImpl: fetchMock as unknown as typeof fetch },
    );
    expect(noKey[0]?.status).toBe("no-key");
    expect(noKey[0]?.detail).toBeTruthy();
  });
});

describe("quota sorting", () => {
  const lines: QuotaLine[] = [
    {
      provider: "openai",
      label: "OpenAI",
      value: "n/a",
      status: "unsupported",
    },
    {
      provider: "openrouter",
      label: "OpenRouter",
      value: "$5.00 left",
      status: "ok",
      remaining: 5,
    },
    {
      provider: "deepseek",
      label: "DeepSeek",
      value: "20 CNY",
      status: "ok",
      remaining: 20,
    },
  ];

  test("default order follows the vendor list", () => {
    expect(sortQuotaLines(lines, "default").map((l) => l.provider)).toEqual([
      "deepseek",
      "openrouter",
      "openai",
    ]);
  });

  test("name order sorts by display label", () => {
    expect(sortQuotaLines(lines, "name").map((l) => l.label)).toEqual([
      "DeepSeek",
      "OpenAI",
      "OpenRouter",
    ]);
  });

  test("balance order puts the largest known balance first", () => {
    expect(sortQuotaLines(lines, "balance").map((l) => l.provider)).toEqual([
      "deepseek",
      "openrouter",
      "openai",
    ]);
  });
});
