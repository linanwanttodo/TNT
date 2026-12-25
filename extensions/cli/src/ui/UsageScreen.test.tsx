import { setLocale } from "core/i18n/index.js";
import type { QuotaLine } from "core/quota/providers.js";
import { render } from "ink-testing-library";
import React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const quotaLines: QuotaLine[] = [
  {
    provider: "deepseek",
    label: "DeepSeek",
    value: "5 CNY",
    status: "ok",
    remaining: 5,
  },
  {
    provider: "moonshot",
    label: "Moonshot Kimi",
    value: "100 CNY",
    status: "ok",
    remaining: 100,
  },
  {
    provider: "openai",
    label: "OpenAI",
    value: "not available",
    detail: "no balance API",
    status: "unsupported",
  },
];

vi.mock("../services/index.js", () => ({
  services: {
    config: {
      getState: () => ({
        config: {
          models: [
            { provider: "deepseek", apiKey: "k" },
            { provider: "openai", apiBase: "https://api.moonshot.cn/v1" },
          ],
        },
      }),
    },
  },
}));

vi.mock("core/quota/providers.js", async (importOriginal) => {
  const actual =
    await importOriginal<typeof import("core/quota/providers.js")>();
  return {
    ...actual,
    fetchQuotas: vi.fn(async () => quotaLines),
  };
});

vi.mock("core/usage/usageLedger.js", () => ({
  readUsageSummary: () => ({}),
  usageLedgerDir: () => "/tmp/usage",
}));

vi.mock("../usage/usageReport.js", () => ({
  renderUsageTabs: () => ({ overview: ["Overview"], models: [], sessions: [] }),
}));

vi.mock("./commands/handlers/cost.js", () => ({
  handleCost: () => ({ output: "Session" }),
}));

vi.mock("./commands/handlers/management.js", () => ({
  handleContext: () => ({ output: "Context" }),
}));

import { pressUntil } from "../../test-utils/renderPress.js";

import { UsageScreen } from "./UsageScreen.js";

const tick = (ms = 30) => new Promise((resolve) => setTimeout(resolve, ms));
const mounted: Array<{ unmount: () => void }> = [];

async function waitFor(
  tree: ReturnType<typeof render>,
  want: (frame: string) => boolean,
) {
  const deadline = Date.now() + 5000;
  while (Date.now() < deadline) {
    const frame = tree.lastFrame() ?? "";
    if (want(frame)) return frame;
    await tick(15);
  }
  throw new Error(`timed out; last frame:\n${tree.lastFrame() ?? ""}`);
}

beforeEach(() => setLocale("en"));
afterEach(() => {
  for (const tree of mounted) tree.unmount();
  mounted.length = 0;
});

describe("UsageScreen quota tab", () => {
  it("shows every configured vendor and cycles the sort order with s", async () => {
    const tree = render(<UsageScreen onCancel={() => {}} />);
    mounted.push(tree);

    for (const tab of ["Models", "Session", "Context", "Quota"]) {
      await pressUntil(tree, "\u001b[C", (frame) =>
        frame.includes(`[ ${tab} ]`),
      );
    }
    const quota = await waitFor(tree, (frame) =>
      frame.includes("Moonshot Kimi"),
    );
    expect(quota).toContain("DeepSeek");
    expect(quota).toContain("no balance API");
    expect(quota).toContain("vendor order");
    expect(quota.indexOf("DeepSeek")).toBeLessThan(
      quota.indexOf("Moonshot Kimi"),
    );

    const byName = await pressUntil(tree, "s", (frame) =>
      frame.includes("by name"),
    );
    expect(byName.indexOf("DeepSeek")).toBeLessThan(
      byName.indexOf("Moonshot Kimi"),
    );

    const byBalance = await pressUntil(tree, "s", (frame) =>
      frame.includes("by balance"),
    );
    expect(byBalance.indexOf("Moonshot Kimi")).toBeLessThan(
      byBalance.indexOf("DeepSeek"),
    );

    await pressUntil(tree, "s", (frame) => frame.includes("vendor order"));
  });
});
